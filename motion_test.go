package main

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/laic7092/layx/render"
	"github.com/laix/quire/internal/reader"
	"github.com/laix/quire/locales"
)

// A glide paints the column without building the window: the view is built once
// for a gesture — on the frame the ask arrived in — and the frames after it only
// paint. The frame that lands asks for the build that writes the place down,
// tells the panels where the reader is and leaves the folio there.
func TestRepaintPaintsTheSameColumn(t *testing.T) {
	a, tt := newScrollWindow(t)
	a.instant = false
	at := time.Unix(1_000_000, 0)
	a.now = func() time.Time { return at }
	tt.Frame()

	r := sheetRect(t, tt)
	tt.Wheel(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 120, false, 0)
	at = at.Add(17 * time.Millisecond)
	tt.Frame()
	// The frame the glide landed on painted without building; the build after
	// it lays the same window out of the same state. The folio below the sheet is
	// the one thing that changes — that is what the build is for — so the sheet
	// itself is what is compared.
	painted := copyImage(tt.Image())
	tt.Frame()
	built := tt.Image()
	if differs, total := differing(painted, built, crop(r)); differs != 0 {
		t.Errorf("painting the sheet again drew something else: %d of %d bytes differ", differs, total)
	}
}

// crop narrows the comparison to the pixels of r, in device pixels.
func crop(r ui.Rect) image.Rectangle {
	return image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
}

// copyImage copies the last frame, which the next one draws over.
func copyImage(img *image.RGBA) *image.RGBA {
	out := image.NewRGBA(img.Rect)
	copy(out.Pix, img.Pix)
	return out
}

// differing counts the bytes two images do not share inside box, and how many
// bytes box holds.
func differing(a, b *image.RGBA, box image.Rectangle) (n, total int) {
	box = box.Intersect(a.Rect).Intersect(b.Rect)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		row := a.Pix[y*a.Stride:]
		other := b.Pix[y*b.Stride:]
		for x := 4 * box.Min.X; x < 4*box.Max.X; x++ {
			total++
			if row[x] != other[x] {
				n++
			}
		}
	}
	return n, total
}

// A page turn paints the sheet without building the window too: the slide's
// place is a function of the clock, so the frames that show it only paint. The
// build at the end settles the turn, and starts the one a held key asked for
// while it was on its way.
func TestTurnPaintsWithoutBuilding(t *testing.T) {
	a := newWindow(t)
	a.instant = false
	var tt *ui.Tester
	tt = ui.NewTester(a.view, 1180, 800)
	// What the frames cost is the reading window being made again: that is what
	// a moving sheet must not ask (see readerKey).
	built := func() uint64 { return a.built }
	at := time.Unix(1_000_000, 0)
	a.now = func() time.Time { return at }
	tt.Frame()
	builds := built()

	from := a.page
	tt.Key(0, ui.KeyRight)
	if a.turning == nil {
		t.Fatal("the right arrow started no turn")
	}
	if a.page == from {
		t.Fatalf("the turn did not move from page %d", from+1)
	}
	ask := builds

	frames := 0
	builds = built()
	for i := 0; i < 240 && a.turning != nil; i++ {
		before := builds
		at = at.Add(17 * time.Millisecond)
		tt.Advance(17 * time.Millisecond)
		builds = built()
		frames++
		if builds != before && a.turning != nil {
			// The one build the turn is allowed is the one that settles it.
			if _, moving := a.turnProgress(); moving {
				t.Fatalf("frame %d of the turn built the window while the sheet was moving", frames)
			}
		}
	}
	if a.turning != nil {
		t.Fatalf("the turn never landed in %d frames", frames)
	}
	if frames < 3 {
		t.Errorf("the turn took %d frames", frames)
	}
	if builds != ask+1 {
		t.Errorf("the turn built the window %d times after the ask, want one at the end", builds-ask)
	}
	if got := a.pageLabel(); !tt.HasText(got) {
		t.Errorf("the folio does not say %q after the turn: %q", got, tt.Texts())
	}
}

// A turn slides the strip in whole device pixels, as the scrolling column moves,
// so both spreads keep one glyph phase for the whole slide: what a turn costs
// the atlas is the bitmaps of the spread arriving, not a fresh set of them for
// every pixel the strip passes. Measured against the same turn unsnapped — the
// switch LAYX_NO_SNAP sets — it is the difference between a few hundred
// rasterizations a turn and thousands.
func TestTurnKeepsOneGlyphPhase(t *testing.T) {
	rastered, slots := turnGlyphs(t, true)
	unsnapped, unsnappedSlots := turnGlyphs(t, false)
	t.Logf("snapped: %d rasterized, %d slots; unsnapped: %d rasterized, %d slots",
		rastered, slots, unsnapped, unsnappedSlots)
	if rastered*4 > unsnapped {
		t.Errorf("a snapped turn rasterized %d glyphs, want far fewer than the %d of an unsnapped one",
			rastered, unsnapped)
	}
	if slots*4 > unsnappedSlots*3 {
		t.Errorf("a snapped turn left %d glyphs in the atlas, want well under the %d of an unsnapped one",
			slots, unsnappedSlots)
	}
}

// turnGlyphs runs one turn to its end and returns what it rasterized and how
// many glyphs it left in the atlas.
func turnGlyphs(t *testing.T, snap bool) (rastered, slots int) {
	t.Helper()
	old := snapScroll
	snapScroll = snap
	t.Cleanup(func() { snapScroll = old })
	reader.CountGlyphs(true)
	t.Cleanup(func() { reader.CountGlyphs(false) })

	a := newWindow(t)
	a.instant = false
	at := time.Now()
	a.now = func() time.Time { return at }
	tt := ui.NewTester(a.view, 1180, 800)
	tt.SetScale(2)
	tt.Frame()
	a.paint.ResetGlyphStats()
	a.turn(1)
	if a.turning == nil {
		t.Fatal("the turn did not start")
	}
	a.services.Invalidate()
	for i := 0; i < 60 && a.turning != nil; i++ {
		at = at.Add(17 * time.Millisecond)
		tt.Frame()
	}
	if a.turning != nil {
		t.Fatal("the turn never landed")
	}
	s := a.paint.GlyphStats()
	return s.Rasters, s.Slots
}

// A resumed book opens on its cover and then dissolves into the place it was
// left at: the cover rests for a moment, gives way over the page, and the frame
// that lands draws the folio of the place. A reader who asked for no motion
// opens straight at the place.
func TestOpeningCoverDissolvesIntoTheSavedPlace(t *testing.T) {
	a := newWindow(t)
	coverBook(t, a)
	a.instant = false
	a.showCover = true
	tt := ui.NewTester(a.view, 1180, 800)
	tt.Frame()
	// The dissolve is measured on the frames the tester runs: the clock moves
	// with them, so the same frames give the same dissolve on any machine.
	at := time.Unix(1_000_000, 0)
	a.now = func() time.Time { return at }
	advance := func(d time.Duration) {
		at = at.Add(d)
		tt.Advance(d)
	}
	coverFrame := copyImage(tt.Image())

	// What opening a book with a place saved leaves behind: the cover up, the
	// position resumed, and the dissolve armed once the layout has landed. The
	// dissolve the book opened with is dropped, so the one measured here is
	// armed on the clock this test runs.
	a.coverIntro = nil
	a.beginCoverIntro()
	if a.coverIntro == nil || !a.showCover {
		t.Fatal("the cover was not armed to dissolve")
	}
	// The frame that arms the dissolve is the one that asks for the next.
	tt.Frame()
	if alpha, moving := a.coverAlpha(); !moving || alpha != 1 {
		t.Fatalf("the cover starts at %v (moving %v), want it to rest", alpha, moving)
	}

	// The cover holds still before it gives way.
	advance(coverHold / 2)
	if !a.showCover {
		t.Fatal("the cover left before its hold was over")
	}
	if !tt.HasText(locales.PageLabelCover()) {
		t.Fatalf("the folio does not name the cover during the hold: %q", tt.Texts())
	}

	// The dissolve shows the page under a thinning cover.
	advance(coverHold/2 + coverFadeDuration/2)
	if !a.showCover {
		t.Fatal("the dissolve landed early")
	}
	sheet := sheetRect(t, tt)
	if differs, total := differing(coverFrame, tt.Image(), crop(sheet)); differs == 0 {
		t.Errorf("the cover did not fade into the page: %d of %d bytes drew the same", differs, total)
	}

	// The frame that lands puts the cover away and draws the page's folio.
	advance(coverFadeDuration/2 + 50*time.Millisecond)
	if a.showCover || a.coverIntro != nil {
		t.Fatalf("the cover did not give way: showCover %v intro %v", a.showCover, a.coverIntro)
	}
	if want := locales.PageLabelPages(a.page+1, a.layout.PageCount()); !tt.HasText(want) {
		t.Errorf("the folio does not show %q after the cover: %q", want, tt.Texts())
	}
}

func TestReducedMotionOpensAtThePlace(t *testing.T) {
	a := newWindow(t)
	a.instant = true
	a.showCover = true
	a.beginCoverIntro()
	if a.showCover || a.coverIntro != nil {
		t.Error("reduced motion kept the cover on the book")
	}
}

// coverBook gives a a cover bitmap. The sample book the tests open has none of
// its own, and a cover with no bitmap is one no frame can draw.
func coverBook(t *testing.T, a *app) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 12))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	a.cover = render.ImageID(4096)
	if !a.paint.SetImage(a.cover, buf.Bytes()) {
		t.Fatal("the cover bitmap was not decoded")
	}
}
