package main

import (
	"image"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/laic7092/layx/render"
	"github.com/laic7092/layx/render/paint"
	"github.com/laix/quire/internal/reader"
)

// Baking a strip is the only work a scrolling column does off the screen, and
// it is the one thing a frame cannot afford: two viewports of a book's glyphs
// drawn at once cost a phone 20 to 50 ms, more than the refresh the frame has to
// fit in.
//
// MyGo 1.0 keeps one signal graph and one element stack for the whole process,
// so a second window cannot make frames on a goroutine of its own: two threads
// framing at once corrupt the stack the toolkit pushes contexts on. The strip is
// therefore baked on the window's own thread, between frames and only while the
// reader is not moving: the frame that first shows a place replays its display
// lists in the meantime (see drawBand), and a scroll that starts again finds the
// strips it baked while the reader rested.
type stripWorker struct {
	fonts *reader.Fonts
	// up draws the strips here, with a painter of its own: the window's painter
	// holds the glyphs and images of the frame it draws, and the two are then
	// drawn one after the other, in this worker's own window.
	up *reader.UIPainter
	// pending is the strip asked for most recently: a strip the reader has
	// scrolled past is dropped when the frame asks for where they are now.
	pending *stripJob
	// tt is the offscreen window the strips are drawn in, made once and reused:
	// a runtime of its own costs the font and layout state of one, which is not
	// something to build a screenful of times.
	tt     *ui.Tester
	tw, th int
	// box is the element the band is drawn in, kept so a bake can ask it to
	// paint again: a retained window paints nothing it was not told to.
	box ui.Element
	job stripJob
}

// stripJob is one strip to bake: a band of the column, from its first content
// row top, as wide as the column and as tall as the strip.
type stripJob struct {
	key    stripKey
	index  int
	column *render.Layout
	top    float32 // the content row of the strip's first row
	// w and h are the strip's size in DIPs, ratio the device pixels a DIP is
	// drawn at, and pal the ink and paper it is baked with.
	w, h  float32
	ratio float32
	pal   reader.Palette
}

// stripDone is one strip baked: its pixels, and what they were baked for.
type stripDone struct {
	key   stripKey
	index int
	pix   *image.RGBA
}

// newStripWorker starts the baker of one window. A window without faces to read
// with gets none. share is the window's own painter, whose faces, ink
// corrections and glyphs this one draws from: a glyph the two of them need is
// parsed, corrected and rasterized once.
func newStripWorker(fonts *reader.Fonts, share *reader.UIPainter) *stripWorker {
	if fonts == nil {
		return nil
	}
	w := &stripWorker{
		fonts: fonts,
		up:    reader.NewUIPainter(nil, fonts),
	}
	w.up.ShareGlyphCaches(share)
	return w
}

// close drops the offscreen window and what it holds.
func (w *stripWorker) close() {
	if w == nil {
		return
	}
	w.pending = nil
	w.box = ui.Element{}
	w.tt = nil
	w.tw, w.th = 0, 0
}

// ask hands a strip to the baker. The newest ask is the one worth baking: the
// frame asks again for the place the reader is at, and a strip that went with
// the scroll before it is not worth the pixels.
func (w *stripWorker) ask(job stripJob) {
	if w == nil {
		return
	}
	w.pending = &job
}

// setImage hands the worker's painter one of the book's images.
func (w *stripWorker) setImage(id paint.ImageID, data []byte) {
	if w == nil {
		return
	}
	w.up.SetImage(id, data)
}

// bakeOne bakes the strip asked for, if one is waiting, and returns it. It runs
// on the window's own thread, between frames: the caller shows what it returns
// in the frame that follows.
func (w *stripWorker) bakeOne() *stripDone {
	if w == nil || w.pending == nil {
		return nil
	}
	job := *w.pending
	w.pending = nil
	start := time.Now()
	pix := w.draw(job)
	if pix == nil {
		return nil
	}
	perf.event("a strip was baked in %s between frames", perfSpan(time.Since(start)))
	return &stripDone{key: job.key, index: job.index, pix: pix}
}

// draw bakes one strip into pixels of its own: the offscreen window, sized for
// the strip's bitmap, and the column's display lists for that band drawn into
// it at the ratio the screen shows.
func (w *stripWorker) draw(job stripJob) *image.RGBA {
	if job.column == nil || !(job.ratio > 0) || job.w <= 0 || job.h <= 0 {
		return nil
	}
	cw := int(math.Ceil(float64(job.w) * float64(job.ratio)))
	ch := int(math.Ceil(float64(job.h) * float64(job.ratio)))
	if cw <= 0 || ch <= 0 {
		return nil
	}
	w.up.SetPalette(job.pal)
	w.up.SetFade(job.key.fade)
	// The job is set before the window is, because a new window paints its
	// first frame while it is made.
	w.job = job
	if w.tt == nil || w.tw != cw || w.th != ch {
		w.tw, w.th = cw, ch
		w.tt = ui.NewTester(w.frame, float32(cw), float32(ch))
	} else {
		// The window is kept and nothing it holds changed: the band's element is
		// asked to paint again, with this job.
		w.box.Repaint()
		w.tt.Frame()
	}
	return copyOf(w.tt.Image())
}

// frame draws the strip of the job at hand in the offscreen window.
func (w *stripWorker) frame() {
	c := ui.Current()
	job := w.job
	c.Root().Style(s.Background(s.Transparent))
	// The window is made for the strip's size and kept while that holds: a job
	// of another size makes another window, so these measures are the ones it
	// was made at.
	ui.Box().Ref(&w.box).Style(s.Width(float32(w.tw)), s.Height(float32(w.th))).Draw(func(p *ui.Painter, r ui.Rect) {
		view := ui.Rect{W: job.w, H: job.h}
		w.up.DrawBandZoom(p, job.column, job.top, job.top+job.h, view, job.ratio)
	})
}

// copyOf is pixels of their own: the offscreen window hands out its own buffer,
// which the next strip drawn over it, or the window's rendering of it, rewrites
// under whoever kept the last one.
func copyOf(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		from := y * src.Stride
		copy(dst.Pix[y*dst.Stride:(y+1)*dst.Stride], src.Pix[from:from+b.Dx()*4])
	}
	return dst
}
