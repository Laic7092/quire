package main

import (
	"math"
	"os"

	"github.com/egoist/mygo/ui"
	"github.com/laic7092/layx/render"
	"github.com/laic7092/layx/render/paint"
)

// A scrolling frame does one thing: it shows part of pixels that were drawn
// before it ran. The column is baked off the frame's thread into strips — two
// viewports of the column at the screen's own pixel grid — and a frame paints
// the strips its viewport covers with one image each, sampling them at the
// offset the column has reached (see drawScroll). Nothing in a frame depends on
// how much text is on screen: not the quads it submits, not the glyphs it
// looks up, not the pixels the renderer fills.
//
// The alternative — replaying the column's display lists every frame — costs a
// quad a glyph and a glyph atlas lookup a glyph, so a frame's work follows the
// size of the book on screen rather than the distance the reader scrolled. That
// is the shape a scroll stutters in, and no amount of damage tracking helps:
// the whole viewport changed place.
//
// A strip bakes the paper, the ink, the device ratio and the subpixel phase of
// every glyph in it, so it is only good for the layout, paper, width and scale
// it was drawn for: stripKey names that set, and another one means a new cache.

// bakeStrips, cleared by QUIRE_BAKE=0, is the switch a reader flips to feel what
// the baked column is worth: off, every frame replays the display lists of the
// band it shows. The UI tests keep it off, as the baker draws in an offscreen
// window of its own (see TestMain in migration_test.go).
var bakeStrips = os.Getenv("QUIRE_BAKE") != "0"

// stripScreens is how tall one strip is, in viewports: long enough that a fast
// scroll does not outrun the baker (a strip covers about 1.7 s of a 1000 DIP/s
// scroll), short enough to bake in one go and to keep a few of.
const stripScreens = 2

// stripKey is what the strips were drawn for: the layout, the paper and the
// screen they are shown on. The height is part of it because the viewport is.
type stripKey struct {
	layout *render.Layout
	scale  float32
	width  float32 // the column's width in DIPs
	height float32 // a strip's height in DIPs, on the device grid
	fade   float32
	paper  paint.Color
}

// stripImage is one strip kept as pixels. Its row 0 is the strip's first
// content row.
type stripImage struct {
	bmp   *ui.Bitmap
	bytes int
}

// stripCache holds the strips of one key, and where the column stood in the
// frame before, which is the direction the next strip is worth baking in.
type stripCache struct {
	key   stripKey
	entry map[int]*stripImage
	// asked holds the strips the worker has been handed and not delivered:
	// one ask each, so a frame does not queue the same strip again while the
	// baker is on it.
	asked map[int]bool
	// y is the content offset of the frame before, and dir the way the column
	// moved: 1 down, -1 up, 0 still.
	y   float32
	dir int
}

// stripKeyNow is what this frame's strips would be drawn for.
func (a *app) stripKeyNow(column *render.Layout, scale float32, view ui.Rect) stripKey {
	pal := a.palette()
	// A strip is cut on the device grid the column is placed on, so its own
	// rows and the scroll offset are the same grid: the frame samples it at a
	// whole pixel row and the text stays crisp.
	h := roundDevices(stripScreens*view.H, scale)
	return stripKey{layout: column, scale: scale, width: view.W, height: h, fade: a.paint.Fade(), paper: pal.Paper}
}

// syncStrips forgets every strip when what they were drawn for changed, and
// notes which way the column moved since the frame before.
func (a *app) syncStrips(key stripKey, y float32) {
	if a.strips.entry == nil || key != a.strips.key {
		a.dropStrips()
		a.strips = stripCache{key: key, entry: make(map[int]*stripImage), asked: make(map[int]bool)}
	}
	switch {
	case y > a.strips.y+0.5:
		a.strips.dir = 1
	case y < a.strips.y-0.5:
		a.strips.dir = -1
	}
	a.strips.y = y
}

// stripWorkerOf starts the window's baker the first time a strip is wanted: a
// window that never scrolls never starts one.
func (a *app) stripWorkerOf() *stripWorker {
	if !bakeStrips {
		return nil
	}
	if a.stripWork == nil {
		a.stripWork = newStripWorker(a.fonts, a.paint)
		if a.stripWork == nil {
			return nil
		}
		// The book was opened before this worker existed: its painter draws the
		// strips, and a strip that holds an image needs it.
		for id, data := range a.bookImgs {
			a.stripWork.setImage(id, data)
		}
	}
	return a.stripWork
}

// bakeStrip bakes the strip the last frame asked for, if one is waiting, and
// keeps it for the frames that draw it. It runs between frames, on the window's
// own thread, and only while the reader rests: a bake is the one thing a
// scrolling frame cannot afford, so a scroll pays the replay of the display
// lists it already has (see drawBand) and the strips are baked for the place the
// reader stops at.
func (a *app) bakeStrip() {
	if a.strips.entry == nil || a.stripWork == nil {
		return
	}
	if a.gestureActive() || a.turning != nil || a.scrollMoving() {
		return
	}
	d := a.stripWork.bakeOne()
	if d == nil || d.key != a.strips.key || d.pix == nil {
		return
	}
	if _, ok := a.strips.entry[d.index]; ok {
		return
	}
	w, h := d.pix.Bounds().Dx(), d.pix.Bounds().Dy()
	a.strips.entry[d.index] = &stripImage{bmp: ui.NewBitmap(d.pix), bytes: w * h * 4}
	// The strip landed after the frame that asked for it: the next frame shows
	// it in place of the replay.
	a.services.Invalidate()
}

// askStrip hands one strip to the baker. A strip that is here already, or that
// the baker is on, is not asked for again: scoring a miss twice queues the same
// work behind the strip the reader is about to need.
func (a *app) askStrip(key stripKey, column *render.Layout, i int) {
	if column == nil || !(key.scale > 0) || !(key.height > 0) || !(key.width > 0) {
		return
	}
	if _, ok := a.strips.entry[i]; ok {
		return
	}
	if a.strips.asked[i] {
		return
	}
	top := float32(i) * key.height
	if top >= column.ContentHeight() {
		return
	}
	w := a.stripWorkerOf()
	if w == nil {
		return
	}
	a.strips.asked[i] = true
	w.ask(stripJob{
		key: key, index: i, column: column, top: top,
		w: key.width, h: min(key.height, column.ContentHeight()-top),
		ratio: key.scale,
	})
}

// blitStrip shows the part of one baked strip the viewport covers, one device
// pixel of the bitmap to one of the screen. bandTop is the strip's first
// content row, top where content row 0 stands on the screen.
func (a *app) blitStrip(p *ui.Painter, e *stripImage, bandTop, top float32, view ui.Rect, scale float32) bool {
	if p == nil || e == nil || e.bmp == nil || !(scale > 0) {
		return false
	}
	w, h := e.bmp.Size()
	if w <= 0 || h <= 0 {
		return false
	}
	// Where the strip shows: from its own top edge, or where it enters the
	// viewport, to its bottom edge, or where it leaves it.
	bandY := top + bandTop
	y0 := max(bandY, view.Y)
	y1 := min(bandY+float32(h)/scale, view.Y+view.H)
	if y1 <= y0 {
		return true
	}
	srcY := (y0 - bandY) * scale
	if srcY >= float32(h) {
		return true
	}
	srcH := min((y1-y0)*scale, float32(h)-srcY)
	if srcH <= 0 {
		return true
	}
	src := ui.Rect{X: 0, Y: srcY, W: float32(w), H: srcH}
	// The device pixels the bitmap holds, in DIPs: a strip drawn at one DIP a
	// pixel would be resampled, and every glyph in it with it.
	dst := ui.Rect{X: view.X, Y: y0, W: float32(w) / scale, H: srcH / scale}
	p.ImageRegion(e.bmp, src, dst)
	return true
}

// trimStrips drops the strips the viewport has left behind: the one it shows
// and the one on either side of it are the only ones worth their pixels.
func (a *app) trimStrips(first, last int) {
	for i := range a.strips.entry {
		if i >= first-1 && i <= last+1 {
			continue
		}
		delete(a.strips.entry, i)
		delete(a.strips.asked, i)
	}
}

// dropStrips forgets every strip, as another layout, paper or book does.
func (a *app) dropStrips() {
	a.strips = stripCache{}
	if a.stripWork != nil {
		a.stripWork.close()
		a.stripWork = nil
	}
}

// stripIndex is the strip content y falls in.
func stripIndex(y, height float32) int {
	if !(height > 0) {
		return 0
	}
	n := math.Floor(float64(y / height))
	if n < 0 {
		return 0
	}
	return int(n)
}
