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
// So it happens where no frame is waiting: a goroutine of the window's own,
// with an offscreen window of its own to draw through, the way a browser bakes
// a page into an OffscreenCanvas. A frame shows what came back and asks for the
// next strip; a frame never waits on this one, and a strip that is late costs
// the frame the replay of the display lists it would have shown, which is a
// millisecond rather than the fifty it takes to bake.
type stripWorker struct {
	fonts *reader.Fonts
	// up draws the strips here, with a painter of its own: the window's painter
	// holds the glyphs and images of the frame it draws, and a second goroutine
	// drawing through it would be two threads in one cache.
	up *reader.UIPainter
	// jobs holds the strips asked for, newest last: at most the viewport's two
	// and the one ahead, so a strip the reader has scrolled past is dropped when
	// the next frame asks for where they are now.
	jobs chan stripJob
	// done holds the strips baked, for the frame to take.
	done   chan stripDone
	closed chan struct{}
	// tt is the offscreen window the strips are drawn in, made once and reused:
	// a runtime of its own costs the font and layout state of one, which is not
	// something to build a screenful of times.
	tt     *ui.Tester
	tw, th int
	// box is the element the band is drawn in, kept so a bake can ask it to
	// paint again: a retained window paints nothing it was not told to.
	box ui.Element
	job stripJob
	// imgs carries the book's images to this painter: they are decoded on the
	// frame's thread and drawn here, and a strip cannot show one it was not
	// given.
	imgs chan stripImg
}

// stripImg is one image of the book, for the worker's own painter.
type stripImg struct {
	id   paint.ImageID
	data []byte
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
		fonts:  fonts,
		up:     reader.NewUIPainter(nil, fonts),
		jobs:   make(chan stripJob, 3),
		done:   make(chan stripDone, 4),
		closed: make(chan struct{}),
		imgs:   make(chan stripImg, 64),
	}
	w.up.ShareGlyphCaches(share)
	go w.run()
	return w
}

// close stops the baker.
func (w *stripWorker) close() {
	if w == nil {
		return
	}
	select {
	case <-w.closed:
	default:
		close(w.closed)
	}
}

// ask hands a strip to the baker, unless its queue is full of the ones the
// reader has already passed: the newest ask is the one worth baking.
func (w *stripWorker) ask(job stripJob) {
	if w == nil {
		return
	}
	select {
	case <-w.closed:
		return
	default:
	}
	select {
	case w.jobs <- job:
		return
	default:
	}
	select {
	case <-w.jobs:
	default:
	}
	select {
	case w.jobs <- job:
	default:
	}
}

// setImage hands the worker's painter one of the book's images.
func (w *stripWorker) setImage(id paint.ImageID, data []byte) {
	if w == nil {
		return
	}
	select {
	case <-w.closed:
		return
	case w.imgs <- stripImg{id: id, data: data}:
	}
}

// drainImages gives the painter the images that came since the last strip.
func (w *stripWorker) drainImages() {
	for {
		select {
		case im := <-w.imgs:
			w.up.SetImage(im.id, im.data)
		default:
			return
		}
	}
}

// take returns the strips baked, without waiting for one.
func (w *stripWorker) take() []stripDone {
	if w == nil {
		return nil
	}
	var out []stripDone
	for {
		select {
		case d := <-w.done:
			out = append(out, d)
		default:
			return out
		}
	}
}

// run bakes the strips it is asked for, one at a time.
func (w *stripWorker) run() {
	for {
		var job stripJob
		select {
		case <-w.closed:
			return
		case job = <-w.jobs:
		}
		w.drainImages()
		// The strip the reader has scrolled past is not worth the pixels: a
		// bake that lands for another place is dropped by the frame that takes
		// it (see pumpStrips), but stopping early keeps the baker on what is
		// coming.
		start := time.Now()
		pix := w.draw(job)
		if pix == nil {
			continue
		}
		perf.event("a strip was baked in %s off the frame", perfSpan(time.Since(start)))
		select {
		case <-w.closed:
			return
		case w.done <- stripDone{key: job.key, index: job.index, pix: pix}:
		default:
			// The frame has not taken the last one: drop the oldest rather than
			// hold the baker, a strip the reader has passed being worth nothing.
			select {
			case <-w.done:
			default:
			}
			select {
			case w.done <- stripDone{key: job.key, index: job.index, pix: pix}:
			case <-w.closed:
				return
			default:
			}
		}
	}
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
	// TODO(mygo 1.0): .Size(float32(w.tw)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
