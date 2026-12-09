package main

import (
	"context"
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/laix/quire/internal/appstate"
	"github.com/laix/quire/internal/reader"
	"github.com/laix/quire/locales"
)

// newScrollWindow is newWindow with a scrolling column: the sample book laid out
// with render.ModeScroll at the sheet the reader measures, and the app told the
// column is what is on screen.
func newScrollWindow(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	return newScrollWindowView(t, nil)
}

// newScrollWindowView is newScrollWindow whose view wrap wraps, for a test that
// counts the passes the window builds or looks at what each one draws.
func newScrollWindowView(t *testing.T, wrap func(func())) (*app, *ui.Tester) {
	t.Helper()
	a := newWindow(t)
	a.opts.Scroll = true
	view := a.view
	if wrap != nil {
		view = func() { wrap(a.view) }
	}
	tt := ui.NewTester(view, 1000, 760)
	t.Cleanup(func() {
		if a.stripWork != nil {
			a.stripWork.close()
		}
	})
	tt.Frame()

	// A scrolling book has one column, so the sheet is one maximum page wide
	// and as tall as the area the frame measured between the bars.
	layout, err := reader.BuildLayout(context.Background(), a.doc, a.fonts,
		pageMaxWidth, a.boxH, reader.Options{FontSize: reader.DefaultFontSize, Scroll: true})
	if err != nil {
		t.Fatal(err)
	}
	if layout.ContentHeight() <= a.boxH {
		t.Fatalf("the sample book is only %.0f tall; it does not scroll", layout.ContentHeight())
	}
	a.layout = layout
	a.layScroll = true
	a.tileH = layout.Tile(0).Height()
	a.page = 0
	a.scrollY = 0
	a.scrollChapter = -1
	a.clearSelection()
	if a.pan != nil {
		if loc, ok := a.currentLoc(); ok {
			a.pan.RefreshAt(a.book, layout, loc)
		}
	}
	tt.Frame()
	return a, tt
}

// sheetRect is the page box the reader draws into, as the frame laid it out.
func sheetRect(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	r, ok := tt.Find(locales.PageLabel())
	if !ok {
		t.Fatalf("no sheet in the window: %q", tt.Texts())
	}
	return r
}

// The scrolling column draws, moves with the wheel and the keys, and reports
// its place as a percentage instead of a page number.
func TestScrollModeScrollsTheColumn(t *testing.T) {
	a, tt := newScrollWindow(t)
	if !tt.HasText("0%") {
		t.Fatalf("the folio starts at %q", tt.Texts())
	}
	if tt.HasText("1 of ") {
		t.Errorf("a scroll layout printed a page number: %q", tt.Texts())
	}

	r := sheetRect(t, tt)
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Wheel(ui.Point{X: x, Y: y}, 0, 240, false, 0)
	tt.Frame()
	if a.scrollY <= 0 {
		t.Fatalf("the wheel did not move the column: scrollY = %.0f", a.scrollY)
	}
	if got, want := a.pageLabel(), tt.Texts(); !contains(want, got) {
		t.Errorf("the folio does not say %q: %q", got, want)
	}

	// A click on the text is not a page turn, and does not move the column: a
	// scrolling reader clicks to place the caret, not to skip a screen.
	before := a.scrollY
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if a.scrollY != before {
		t.Errorf("a click scrolled from %.0f to %.0f", before, a.scrollY)
	}

	// Page keys move a screenful, the arrows a few lines, Home and End go to
	// the ends.
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if a.scrollY <= before {
		t.Errorf("the right arrow did not scroll: %.0f", a.scrollY)
	}
	step := a.scrollY
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.scrollY <= step {
		t.Errorf("the down arrow did not scroll: %.0f", a.scrollY)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	if a.scrollY != a.maxScroll() {
		t.Errorf("End left the column at %.0f of %.0f", a.scrollY, a.maxScroll())
	}
	if !tt.HasText("100%") {
		t.Errorf("the end of the book is not 100%%: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	if a.scrollY != 0 {
		t.Errorf("Home left the column at %.0f", a.scrollY)
	}
	if !tt.HasText("0%") {
		t.Errorf("the top of the book is not 0%%: %q", tt.Texts())
	}
}

// A scrolling frame composites the column's tiles from bitmaps: the glyphs are
// rastered once into a tile and the frames after that submit one quad a tile,
// not one a glyph. The tiles are drawn off the frame's thread, so the frames in
// between replay the display lists, and the frames after the pixels come back
// draw the column from them alone.
func TestScrollModeSelectsText(t *testing.T) {
	a, tt := newScrollWindow(t)
	r := sheetRect(t, tt)
	x := r.X + r.W/2

	tt.Press(ui.Point{X: x, Y: r.Y + 80}, 0)
	tt.MoveTo(ui.Point{X: x, Y: r.Y + 220})
	tt.Release(ui.Point{X: x, Y: r.Y + 220})
	tt.Frame()

	if len(a.selQuads) == 0 {
		t.Fatalf("the drag selected nothing: %q", tt.Texts())
	}
	for _, q := range a.selQuads {
		if q.Page != -1 {
			t.Errorf("a quad carries page %d, want -1 in scroll mode", q.Page)
		}
		if q.Content.Empty() {
			t.Error("a quad has no content rectangle")
		}
	}
	if text := a.selectedText(); text == "" {
		t.Error("nothing was selected")
	}
	if !tt.HasText(locales.SelectionSelected()) {
		t.Errorf("the folio does not report the selection: %q", tt.Texts())
	}

	// Scrolling keeps the selection: its rectangles are content coordinates,
	// so they move with the text rather than being dropped.
	quads := len(a.selQuads)
	before := a.scrollY
	tt.Wheel(ui.Point{X: x, Y: r.Y + r.H/2}, 0, 120, false, 0)
	tt.Frame()
	if a.scrollY == before {
		t.Fatal("the wheel did not scroll")
	}
	if len(a.selQuads) != quads {
		t.Errorf("scrolling dropped the selection: %d quads, had %d", len(a.selQuads), quads)
	}

	// A jump from the table of contents moves the column to that chapter.
	if a.pan == nil || len(a.pan.Toc.Entries) < 2 {
		t.Fatalf("no second chapter to jump to")
	}
	e := a.pan.Toc.Entries[1]
	if !e.HasLoc {
		t.Fatal("the second chapter has no location")
	}
	top, ok := a.layout.OffsetOf(e.Loc)
	if !ok {
		t.Fatal("the chapter's location does not resolve")
	}
	a.gotoLoc(e.Loc)
	tt.Frame()
	if a.scrollY != clampf(top, 0, a.maxScroll()) {
		t.Errorf("jumped to %.0f, want the chapter top %.0f", a.scrollY, top)
	}
	if loc, ok := a.currentLoc(); !ok || loc.Chapter != e.Chapter {
		t.Errorf("the column is in chapter %d after jumping to %d", loc.Chapter, e.Chapter)
	}
}

// A note marks its passage in the scrolling column too. The veil is a content
// rectangle, so it is painted where the text is and travels with the column
// rather than staying on the screen.
func TestScrollModePaintsNoteMarks(t *testing.T) {
	a, tt := newScrollWindow(t)
	r := sheetRect(t, tt)
	x := r.X + r.W/2

	tt.Press(ui.Point{X: x, Y: r.Y + 80}, 0)
	tt.MoveTo(ui.Point{X: x, Y: r.Y + 220})
	tt.Release(ui.Point{X: x, Y: r.Y + 220})
	tt.Frame()
	if len(a.selQuads) == 0 {
		t.Fatal("the drag selected nothing")
	}
	a.addNoteFromSelection()
	if len(a.pan.Notes.Entries) != 1 {
		t.Fatalf("%d notes after adding one", len(a.pan.Notes.Entries))
	}
	a.pan.Show(appstate.SidebarNone)
	tt.Frame()
	if len(a.noteQuads) == 0 {
		t.Fatal("the note has no rectangles")
	}

	// A point inside the first passage rectangle, in the sheet's own terms.
	q := a.noteQuads[0]
	px := r.X + q.Content.X + q.Content.Width/2
	py := r.Y + scrollInset + q.Content.Y - a.scrollY + q.Content.Height/2
	marked := tt.Image().RGBAAt(int(px), int(py))
	// The same frame without the veil: the pixel is the paper, or the ink of the
	// line under it, so the note is what painted there.
	noteQuads := a.noteQuads
	a.noteQuads = nil
	// The window is kept: what the sheet paints of it is asked for, not rebuilt.
	a.invalidate()
	tt.Frame()
	if plain := tt.Image().RGBAAt(int(px), int(py)); plain == marked {
		t.Errorf("the note paints nothing at (%d, %d): %v", int(px), int(py), marked)
	}

	// The veil follows the text: after a scroll it is over the same passage at
	// the passage's new place, with the same colour it had before.
	a.noteQuads = noteQuads
	a.scrollBy(60)
	tt.Frame()
	py = r.Y + scrollInset + q.Content.Y - a.scrollY + q.Content.Height/2
	if got := tt.Image().RGBAAt(int(px), int(py)); got != marked {
		t.Errorf("the note does not follow the column: %v where it stands, want %v", got, marked)
	}
}

// Switching between pages and scrolling keeps the place: the option change
// remembers where the reader was for the layout that replaces this one.
func TestScrollModeKeepsThePlaceAcrossModes(t *testing.T) {
	a, _ := newScrollWindow(t)
	a.scrollTo(a.maxScroll() / 3)
	loc, ok := a.currentLoc()
	if !ok {
		t.Fatal("no reading location")
	}
	before, ok := a.layout.OffsetOf(loc)
	if !ok {
		t.Fatal("the reading location does not resolve")
	}

	o := a.opts
	o.Scroll = false
	a.setOptions(o)
	if !a.jumpAt {
		t.Fatal("the mode change forgot the reading position")
	}
	if a.jumpLoc.Chapter != loc.Chapter {
		t.Errorf("remembered chapter %d, was %d", a.jumpLoc.Chapter, loc.Chapter)
	}
	if after, ok := a.layout.OffsetOf(a.jumpLoc); !ok || after != before {
		t.Errorf("remembered offset %.0f, was at %.0f", after, before)
	}
	if a.opts.Scroll {
		t.Error("the scroll option is still on after switching to pages")
	}
}

// contains reports whether any of texts has want.
func contains(texts []string, want string) bool {
	for _, s := range texts {
		if s == want {
			return true
		}
	}
	return false
}

// The scroll layout's tiles start where the flow does: the first one is at
// content 0 and the last one covers the end of the book.
func TestScrollTilesCoverTheFlow(t *testing.T) {
	a, _ := newScrollWindow(t)
	layout := a.layout
	if n := layout.TileCount(); n < 2 {
		t.Fatalf("tile count = %d", n)
	}
	if first := layout.Tile(0); first == nil || first.Top() != 0 {
		t.Fatalf("first tile top is not 0")
	}
	last := layout.Tile(layout.TileCount() - 1)
	if last == nil {
		t.Fatal("the last tile is nil")
	}
	if last.Top()+last.Height() < layout.ContentHeight()-1 {
		t.Errorf("the last tile ends at %.0f, the book at %.0f",
			last.Top()+last.Height(), layout.ContentHeight())
	}
	// The renderer numbers pages in a paged layout only.
	if p := layout.Page(0); p != nil {
		t.Error("a scroll layout handed out a page")
	}
}

// The display settings carry the mode switch: the switch turns scrolling off
// again, and the setting is what the next layout is built from.
func TestScrollSwitchInTheDisplaySettings(t *testing.T) {
	a, tt := newScrollWindow(t)
	a.aaOpen, a.aaMore = true, true
	a.syncSettingsFields()
	tt.Frame()
	if !tt.HasText(locales.SettingsScrolling()) {
		t.Fatalf("the display settings have no scrolling switch: %q", tt.Texts())
	}
	if err := tt.Click(locales.SettingsScrolling()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.opts.Scroll {
		t.Error("the scrolling switch did not turn scrolling off")
	}
	if !a.jumpAt {
		t.Error("turning scrolling off forgot the reading position")
	}
}

// A precise delta — a trackpad, a scroll bar — is the movement itself: it lands
// in the frame it arrives in and stacks from where the column stands.
func TestScrollPreciseDeltasLandAtOnce(t *testing.T) {
	a, tt := newScrollWindow(t)
	r := sheetRect(t, tt)
	x, y := r.X+r.W/2, r.Y+r.H/2
	a.instant = false
	at := time.Now()
	a.now = func() time.Time { return at }

	tt.Scroll(ui.Point{X: x, Y: y}, 0, 40)
	if a.scrollY != 40 {
		t.Fatalf("a precise delta of 40 put the column at %.2f, want 40", a.scrollY)
	}
	tt.Scroll(ui.Point{X: x, Y: y}, 0, 12.5)
	if a.scrollY != 52.5 {
		t.Fatalf("a second delta stacked to %.2f, want 52.5", a.scrollY)
	}
	// Nothing is on its way, so the frames after the gesture do not move it.
	at = at.Add(50 * time.Millisecond)
	tt.Frame()
	if a.scrollY != 52.5 {
		t.Errorf("the column drifted to %.2f after the gesture", a.scrollY)
	}
}

// A wheel's notch is a distance asked for, and a stream of them is followed at
// the rate it comes at: no ask is dropped to slow it down, and none piles up
// into a sprint after the release.
func TestScrollDrawsOnWholePixels(t *testing.T) {
	if !snapScroll {
		t.Skip("LAYX_NO_SNAP turned the snapping off")
	}
	a, tt := newScrollWindow(t)
	if a.maxScroll() < 2 {
		t.Skipf("the sample book only scrolls %.0f", a.maxScroll())
	}
	r := sheetRect(t, tt)
	a.instant = false
	at := time.Now()
	a.now = func() time.Time { return at }
	draw := func(y float32) *image.RGBA {
		a.scrollNow(y)
		tt.Frame()
		return tt.Image()
	}
	mid := a.maxScroll() / 2
	first := draw(mid + 0.2)
	second := draw(mid + 0.35)
	differ := 0
	for py := int(r.Y); py < int(r.Y+r.H); py++ {
		for px := int(r.X); px < int(r.X+r.W); px++ {
			if !image.Pt(px, py).In(first.Bounds()) {
				continue
			}
			if first.RGBAAt(px, py) != second.RGBAAt(px, py) {
				differ++
			}
		}
	}
	if differ != 0 {
		t.Errorf("%d pixels changed between two offsets inside one pixel", differ)
	}
}

// A line belongs to the tile that holds its top edge, so a line near a tile
// boundary overhangs into the next tile's area. Drawing the lower tile first
// keeps that overhang on top of the paper instead of letting the next tile's
// opaque sheet cut it in half mid-screen.
func TestScrollDoesNotCutLinesAtTileBoundaries(t *testing.T) {
	a, tt := newScrollWindow(t)
	r := sheetRect(t, tt)

	// Find a tile boundary that falls inside a line of text.
	var boundary float32
	for k := 1; k < a.layout.TileCount(); k++ {
		y := float32(k) * a.tileH
		before, ok1 := a.layout.LocationAt(y - 0.5)
		after, ok2 := a.layout.LocationAt(y + 0.5)
		if ok1 && ok2 && before == after {
			boundary = y
			break
		}
	}
	if boundary == 0 {
		t.Skip("no line straddles a tile boundary in this book")
	}

	// Put the boundary in the middle of the column and draw it.
	y := boundary - a.scrollViewport()/2
	a.scrollTo(y)
	tt.Frame()
	img := tt.Image()
	at := r.Y + scrollInset + (boundary - y)

	x0, x1 := int(r.X+40), int(r.W+r.X-40)
	above := inkPixels(img, x0, int(at)-8, x1, int(at)-1)
	below := inkPixels(img, x0, int(at)+1, x1, int(at)+8)
	if above == 0 {
		t.Skipf("the band above the boundary has no ink to compare")
	}
	if below*3 < above {
		t.Errorf("the line is cut at the tile boundary: %d ink pixels above it, %d below", above, below)
	}
}

// inkPixels counts the pixels in a rectangle that are not the paper: text is
// drawn in the palette's ink, which differs from the sheet around it.
func inkPixels(img *image.RGBA, x0, y0, x1, y1 int) int {
	paper := img.RGBAAt(x0, y0-20)
	n := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			p := img.RGBAAt(x, y)
			diff := absInt(int(p.R)-int(paper.R)) + absInt(int(p.G)-int(paper.G)) +
				absInt(int(p.B)-int(paper.B))
			if diff > 120 {
				n++
			}
		}
	}
	return n
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// The column stands on the grid when it has not moved since the frame before,
// and moves between pixels when it has (see drawScroll).

// A baked strip is what a frame shows: one image for the viewport, sampled at
// the row the column has reached. Nothing of the column's display lists is
// replayed while it is there, so what the frame costs does not follow the
// number of glyphs on the screen.
func TestScrollShowsABakedStrip(t *testing.T) {
	a, tt := newScrollWindow(t)
	// A strip belongs to the layout it was baked for, and a layout the window
	// has not measured yet is laid out again over the test's: tell the frame the
	// column it shows is the one this sheet wants, so nothing replaces it under
	// the pixels.
	if a.loading {
		t.Fatal("a layout is in flight")
	}
	sw, sh, _ := a.layoutSheet(a.boxW, a.boxH)
	a.layW, a.layH = sw, sh
	a.layOpts, a.layPaper = a.opts, paperOf(a.palette())
	tt.Frame()
	if a.strips.key.layout == nil {
		t.Fatal("the frame named no strip key")
	}
	key := a.strips.key
	w := int(math.Ceil(float64(key.width) * float64(key.scale)))
	h := int(math.Ceil(float64(key.height) * float64(key.scale)))
	if w <= 0 || h <= 0 {
		t.Fatalf("a strip of %dx%d pixels", w, h)
	}
	top, bottom := color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, B: 255, A: 255}
	pix := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		c := top
		if y >= h/2 {
			c = bottom
		}
		for x := 0; x < w; x++ {
			pix.SetRGBA(x, y, c)
		}
	}
	// The column's first strips, as the baker would have handed them over.
	for i := 0; i <= 4; i++ {
		a.strips.entry[i] = &stripImage{bmp: ui.NewBitmap(pix), bytes: w * h * 4}
	}
	a.invalidate()
	tt.Frame()
	r := sheetRect(t, tt)
	x := int(r.X + r.W/2)
	y := int(r.Y + scrollInset + a.scrollViewport()/4)
	if got := tt.Image().RGBAAt(x, y); got != top {
		t.Fatalf("the frame shows %v at the head of the column, want the strip's %v", got, top)
	}
	// The strip travels under the viewport: past its middle, its other half is
	// what the head shows.
	a.scrollBy(key.height/2 + 20)
	tt.Frame()
	if got := tt.Image().RGBAAt(x, y); got != bottom {
		t.Fatalf("after half a strip the frame shows %v, want %v", got, bottom)
	}
}

// A strip holds the paper, the ink and the screen scale it was baked for: a new
// key is a new cache, and the strips of the old one go.
func TestStripsGoWhenWhatTheyWereBakedForMoves(t *testing.T) {
	a, _ := newScrollWindow(t)
	key := a.strips.key
	if key.layout == nil {
		t.Fatal("the frame named no strip key")
	}
	a.strips.entry[0] = &stripImage{}
	a.strips.asked[1] = true
	a.syncStrips(key, 0)
	if len(a.strips.entry) != 1 {
		t.Error("the same key dropped the strips it had")
	}
	other := key
	other.scale += 1
	a.syncStrips(other, 0)
	if len(a.strips.entry) != 0 {
		t.Errorf("a new key kept %d strips", len(a.strips.entry))
	}
}

// The cache keeps the strips the viewport shows and one on either side, and
// forgets the rest with what was asked of them.
func TestTrimStripsKeepsTheViewportsNeighbours(t *testing.T) {
	a, _ := newScrollWindow(t)
	a.dropStrips()
	a.strips.entry = make(map[int]*stripImage)
	a.strips.asked = make(map[int]bool)
	for i := 0; i < 8; i++ {
		a.strips.entry[i] = &stripImage{}
		a.strips.asked[i] = true
	}
	a.trimStrips(3, 4)
	for i := 0; i < 8; i++ {
		_, kept := a.strips.entry[i]
		want := i >= 2 && i <= 5
		if kept != want {
			t.Errorf("strip %d kept=%v, want %v", i, kept, want)
		}
		if !kept && a.strips.asked[i] {
			t.Errorf("strip %d was dropped but still counts as asked for", i)
		}
	}
}
