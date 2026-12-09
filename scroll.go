package main

import (
	"math"
	"os"

	"github.com/egoist/mygo/ui"
	"github.com/laic7092/layx/render"
	"github.com/laic7092/layx/render/paint"
	"github.com/laix/quire/internal/reader"
	"github.com/laix/quire/locales"
)

// The reading page can be turned or scrolled. Scrolling builds the layout with
// render.ModeScroll: the chapters stack into one flow with no page slots, and
// the engine slices that flow into tiles. The reader keeps a content offset —
// scrollY is the flow's y at the top of the column — and shows the band of the
// column the viewport covers, from pixels baked before the frame ran (see
// strips.go). Positions, selection rectangles and search hits live in the same
// content coordinates in both modes, which is why the panels, the store and the
// search index need no second code path.
//
// The column moves the way the system's scroll views do: a notch of a wheel
// glides there, a finger that lifts throws it on, an end it runs into takes what
// is left of its speed and a spring brings it back, and a finger past an end
// drags a rubber band (see scrollmotion.go, which owns that and nothing else).
// The place is still one number, scrollY, and the frame still draws it as one
// image sampled at the row the column reached: the motion moves the number
// between the frames, it does not add work to them.

// scrollInset is the room the column keeps between its text and the bars above
// and below it, in DIPs: the same head the paged sheet gives its first line.
const scrollInset = reader.PageTop

// platformScrollLine is how many DIPs the toolkit gives one of the platform's
// scroll lines: a notch of a wheel arrives as its line count times this, which
// is three lines by default and nine on some machines.
const platformScrollLine = 33

// scrollWheelLinesMax caps what one notch may ask for, in lines of the book: a
// nine-line platform setting would otherwise send the page fifteen lines at a
// time, and no one reads at that.
const scrollWheelLinesMax = 4

// scrolling reports whether the layout on screen is a scrolling column. It
// follows the published layout, not the setting, so the frame between changing
// the setting and the new layout keeps drawing what it has.
func (a *app) scrolling() bool { return a.layScroll }

// scrollViewport is how much of the flow the column shows, in DIPs.
func (a *app) scrollViewport() float32 {
	if a.boxH <= 2*scrollInset {
		return 1
	}
	return a.boxH - 2*scrollInset
}

// maxScroll is the largest content offset the viewport can take: 0 when the
// whole book already fits in the column.
func (a *app) maxScroll() float32 {
	if a.layout == nil {
		return 0
	}
	return max(0, a.layout.ContentHeight()-a.scrollViewport())
}

// scrollTo sends the column to content y, clamped to the book: a place, as the
// table of contents, a search hit, Home or the store names one.
func (a *app) scrollTo(y float32) {
	if a.layout == nil {
		return
	}
	a.scrollNow(y)
}

// scrollNow puts the column at content y in the frame the ask arrived in: a
// place, as the table of contents, a search hit, Home or the store names one.
// What was moving it — a throw, a notch, a bounce — stops here.
func (a *app) scrollNow(y float32) {
	if a.layout == nil {
		return
	}
	moving := a.scrollMoving()
	a.stopScroll()
	a.dismissCover()
	a.jumpAt = false
	y = clampf(y, 0, a.maxScroll())
	if y == a.scrollY && !moving {
		return
	}
	a.placeColumn(y)
	// The column moved where it is drawn: the page is what changed, so it is
	// the page that is asked to paint again (see view).
	a.invalidate()
}

// placeColumn puts the top of the column at content y in this frame: the bars
// follow the reader down the flow and come back when the reader does, and the
// panels and the store hear the place it reached. It is what every movement
// ends at — a jump, a notch, a throw, a finger — and it reports whether it
// moved.
func (a *app) placeColumn(y float32) bool {
	dy := y - a.scrollY
	if dy == 0 {
		return false
	}
	a.scrollY = y
	a.chromeFollow(dy)
	a.afterScroll()
	// The folio and the panels show the place the frame draws, and they read it
	// through the state: without this a throw would move the page under a
	// percentage that stood still until it stopped.
	a.changed()
	return true
}

// scrollBy moves the column by dy DIPs, as an ask that is a distance rather
// than a place: a key's step, a screenful. It lands in the frame it arrives in,
// as the keys do in every scroll view.
func (a *app) scrollBy(dy float32) {
	if a.layout == nil || dy == 0 {
		return
	}
	a.scrollNow(a.scrollY + dy)
}

// scrollLines moves the column by n lines of the page's own type.
func (a *app) scrollLines(n float32) {
	a.scrollBy(n * a.lineHeight())
}

// scrollScreens moves the column by n viewports.
func (a *app) scrollScreens(n int) {
	a.scrollBy(float32(n) * a.scrollViewport())
}

// lineHeight is one line of the page's type, in DIPs.
func (a *app) lineHeight() float32 {
	if a.opts.LineHeight <= 0 {
		return a.opts.FontSize * 1.4
	}
	return a.opts.FontSize * a.opts.LineHeight
}

// wheelDistance is how far a scroll event of dy DIPs asks the column to move:
// the platform's count of lines, measured in the book's own type.
func (a *app) wheelDistance(dy float32) float32 {
	n := max(1, min(absf(dy)/platformScrollLine, scrollWheelLinesMax))
	return float32(math.Copysign(float64(n*a.lineHeight()), float64(dy)))
}

// afterScroll publishes the new place to the panels and the store. The panels
// only care about the chapter, so their rows are rebuilt when it changes rather
// than on every wheel event; the store's write is debounced on its own.
func (a *app) afterScroll() {
	if a.pan == nil || a.layout == nil {
		return
	}
	if perf != nil {
		start := a.clock()
		defer func() { perf.record(a.clock().Sub(start)) }()
	}
	loc, ok := a.currentLoc()
	if !ok {
		return
	}
	if loc.Chapter != a.scrollChapter {
		a.scrollChapter = loc.Chapter
		a.pan.RefreshAt(a.book, a.layout, loc)
	}
	a.recordScroll(a.layout, loc)
}

// atScrollEnd reports whether the column shows the end of the flow. maxScroll
// is the largest offset the column can stand at; a flow shorter than the
// viewport is at its end from the start.
func (a *app) atScrollEnd() bool {
	max := a.maxScroll()
	return max <= 0.5 || a.scrollY >= max-0.5
}

// recordScroll writes the current place down, marking the book finished only
// when the column actually reached the end. Scrolling back clears the mark.
func (a *app) recordScroll(layout *render.Layout, loc render.Location) {
	if a.pan == nil {
		return
	}
	if a.atScrollEnd() {
		a.pan.RecordAtEnd(layout, loc)
		return
	}
	a.pan.RecordAt(layout, loc)
}

// currentLoc is the reading position in the layout's own coordinates: the top
// of the scrolling column, or the first line of the page shown.
func (a *app) currentLoc() (render.Location, bool) {
	if a.layout == nil {
		return render.Location{}, false
	}
	if a.scrolling() {
		return a.layout.LocationAt(clampf(a.scrollY, 0, a.layout.ContentHeight()))
	}
	if loc, ok := a.layout.LocationOfPage(a.page); ok {
		return loc, true
	}
	return render.Location{}, false
}

// currentChapter is the chapter the reader is in, numbered from zero.
func (a *app) currentChapter() int {
	if loc, ok := a.currentLoc(); ok {
		return max(loc.Chapter, 0)
	}
	return 0
}

// scrollProgress is how far down the column the reader is, from 0 to 1: the
// position of the viewport in the whole travel, so it starts at 0 and ends at 1.
func (a *app) scrollProgress() float64 {
	travel := a.maxScroll()
	if travel <= 0 {
		return 0
	}
	return float64(clampf(a.scrollY, 0, travel) / travel)
}

// drawScroll paints the scrolling column. It runs inside the box's Draw
// callback, so it only samples pixels that were baked before it ran: one image
// for each strip the viewport covers, at the device pixel row the column has
// reached. A strip the baker has not delivered yet costs the frame the replay of
// that band's display lists, which is a millisecond, and nothing else.
func (a *app) drawScroll(p *ui.Painter, r ui.Rect) {
	column, y, tileH := a.columnPlan()
	if column == nil || a.paint == nil || tileH <= 0 {
		return
	}
	scale := p.Scale()
	if !(scale > 0) {
		return
	}
	view := ui.Rect{X: r.X, Y: r.Y + scrollInset, W: r.W, H: a.scrollViewport()}
	if view.H < 1 || view.W < 1 {
		return
	}
	content := column.ContentHeight()
	if a.preview != nil {
		// A preview is the layout the settings sheet is trying on: it is
		// replaced in a moment, and it is drawn at the place the published
		// column is showing rather than at a band of its own.
		y = clampf(y, 0, max(content-view.H, 0))
	}
	// The column stands on whole device pixels, and the strips are cut on that
	// same grid: a strip is sampled at a whole pixel row, so a glyph keeps one
	// subpixel phase for as long as it shows. show is the content row that lands
	// on the top of the viewport, and what the strips are indexed by.
	top := snapDevices(view.Y-y, scale)
	show := view.Y - top
	// A preview is the layout the settings sheet is trying on: it is replaced in
	// a moment, so it is never baked.
	preview := a.preview != nil
	key := a.stripKeyNow(column, scale, view)
	if !preview {
		a.syncStrips(key, show)
		a.pumpStrips()
	}
	first := stripIndex(show, key.height)
	last := int(math.Floor(float64((show + view.H) / key.height)))
	if float32(last)*key.height >= show+view.H && last > first {
		last--
	}
	if n := int(math.Ceil(float64(content / key.height))); last >= n {
		last = n - 1
	}
	composed := 0
	p.Clip(view, 0, func() {
		for i := first; i <= last; i++ {
			bandTop := float32(i) * key.height
			if !preview {
				if e := a.strips.entry[i]; e != nil && a.blitStrip(p, e, bandTop, top, view, scale) {
					composed++
					continue
				}
			}
			a.drawBand(p, column, bandTop, min(bandTop+key.height, content), tileH, top, view)
			if !preview {
				a.askStrip(key, column, i)
			}
		}
	})
	if a.hud.on {
		// How many strips this frame composited, which the monitor shows: one
		// or two, whatever the book's size.
		a.hud.strips = composed
	}
	// The strip the reader is heading for is baked before the viewport reaches
	// it: the frame keeps sampling the strip it has meanwhile.
	if !preview && composed == last-first+1 && a.strips.dir != 0 {
		next := last + 1
		if a.strips.dir < 0 {
			next = first - 1
		}
		if next >= 0 {
			a.askStrip(key, column, next)
		}
	}
	if !preview {
		a.trimStrips(first, last)
	}
	// The marks are placed from the same top edge as the strips, so the veils
	// lie on the glyphs they belong to in the frame they are drawn.
	if a.marksOn == column {
		a.drawScrollMarks(p, view, view.Y-top)
	}
}

// drawBand replays the display lists of the column between content rows from
// and to, for a strip the baker has not delivered: the frame that first shows a
// place pays a millisecond for it, not the fifty of baking it.
func (a *app) drawBand(p *ui.Painter, column *render.Layout, from, to, tileH, top float32, view ui.Rect) {
	if column == nil || !(tileH > 0) || to <= from {
		return
	}
	first := max(int(from/tileH)-1, 0)
	last := min(int(to/tileH), column.TileCount()-1)
	if last < first {
		return
	}
	band := ui.Rect{X: view.X, Y: max(top+from, view.Y), W: view.W}
	band.H = min(top+to, view.Y+view.H) - band.Y
	if band.H <= 0 {
		return
	}
	// Bottom up, as the whole column is painted: a tile's own sheet, then the
	// overhang of the tile above it, which belongs on top of that sheet.
	p.Clip(band, 0, func() {
		for i := last; i >= first; i-- {
			tile := column.Tile(i)
			if tile == nil {
				continue
			}
			box := ui.Rect{X: view.X, Y: top + tile.Top(), W: view.W, H: tile.Height()}
			a.paint.DrawTile(p, tile, box, view)
		}
	})
}

// absf is how far v is from zero.
func absf(v float32) float32 { return float32(math.Abs(float64(v))) }

// snapScroll, cleared by LAYX_NO_SNAP, is the switch a reader flips to feel what
// the snapping is worth: off, the column moves in subpixel steps.
var snapScroll = os.Getenv("LAYX_NO_SNAP") == ""

// snapDevices rounds a screen position or a length to the pixels of the screen.
// scale is the device ratio, so a Retina column moves in half DIPs and a plain
// one in whole DIPs.
func snapDevices(v, scale float32) float32 {
	if !snapScroll {
		return v
	}
	return roundDevices(v, scale)
}

// roundDevices rounds v to the pixels of the screen: the grid the column is
// placed on and the one its tiles are cut on have to be the same grid, or the
// tiles stand at phases of their own.
func roundDevices(v, scale float32) float32 {
	if !(scale > 0) {
		return v
	}
	return float32(math.Round(float64(v)*float64(scale))) / scale
}

// drawScrollMarks paints the notes, the search hits and the selection over the
// column. It only fills rectangles it already has: the veils are rebuilt when
// the layout or the results change, never while drawing.
func (a *app) drawScrollMarks(p *ui.Painter, view ui.Rect, y float32) {
	pal := a.palette()
	// The notes sit under what the reader is acting on now, as they do on a
	// page: the hits and the selection are painted over them.
	a.drawScrollNoteMarks(p, view, y)
	on := -1
	if a.pan != nil {
		on = a.pan.Search.Selected
	}
	for i, quads := range a.hitQuads {
		colour := pal.Match
		if i == on {
			colour = pal.MatchOn
		}
		a.paint.FillScrollQuads(p, view, quads, colour, y)
	}
	a.paint.FillScrollQuads(p, view, a.selQuads, pal.Select, y)
}

// scrollLocation maps a point in the column's own coordinates — as the draw
// callback and the pointer events receive them — to a document location. The
// x is measured from the element's left edge, so the page margin comes off; the
// y is below the head inset and the flow has already scrolled by scrollY.
func (a *app) scrollLocation(x, y float32) (render.Location, bool) {
	column, y0, _ := a.columnPlan()
	if column == nil {
		return render.Location{}, false
	}
	m := column.Margins()
	return column.HitTest(paint.Point{X: x - m.Left, Y: y0 + (y - scrollInset)})
}

// scrollSelectAll selects the lines the column is showing, the scroll-mode
// counterpart of selecting the page.
func (a *app) scrollSelectAll() {
	column, y, _ := a.columnPlan()
	if column == nil {
		return
	}
	v := column.Viewport()
	m := column.Margins()
	from, ok1 := column.HitTest(paint.Point{X: 1, Y: y + 1})
	to, ok2 := column.HitTest(paint.Point{
		X: v.Width - m.Left - m.Right - 1,
		Y: y + a.scrollViewport() - 1,
	})
	if !ok1 || !ok2 {
		return
	}
	a.sel.Start(from)
	a.sel.Extend(to)
	a.selQuads = a.sel.Quads(column)
	a.selCopied = 0
}

// scrollLabel is the folio's name for a scroll position: how far through the
// book the column is, as a percentage.
func (a *app) scrollLabel() string {
	if a.layout == nil {
		return "—"
	}
	return locales.ScrollPercent(int(a.scrollProgress()*100 + 0.5))
}

// chapterScreensLeft is how much of the chapter is below the column, counted in
// viewports: the scroll-mode reading of "pages left in chapter".
func (a *app) chapterScreensLeft() string {
	if a.layout == nil {
		return ""
	}
	chapter := a.currentChapter()
	end := a.layout.ContentHeight()
	if top, ok := a.layout.ChapterContentTop(chapter + 1); ok {
		end = top
	}
	view := a.scrollViewport()
	left := end - (a.scrollY + view)
	if left <= 0 {
		return locales.ChapterLastPage()
	}
	screens := int((left + view - 1) / view)
	if screens == 1 {
		return locales.ChapterOnePageLeft()
	}
	return locales.ChapterPagesLeft(screens)
}

// resumeScrollNote is the status line a scroll-mode book opens with: how far
// into the book the saved position is, and which store path found it.
func resumeScrollNote(l *render.Layout, loc render.Location, how string) string {
	if p, ok := l.Progress(loc); ok {
		return locales.ResumeScroll(int(p*100+0.5), resumeHow(how))
	}
	return locales.ResumeScrollHere(resumeHow(how))
}

// resumeHow names the store's degradation path in the language the app shows,
// so the note the reader opens with says where the position came from.
func resumeHow(how string) string {
	switch how {
	case "node":
		return locales.HowNode()
	case "anchor":
		return locales.HowAnchor()
	case "progress":
		return locales.HowProgress()
	}
	return how
}
