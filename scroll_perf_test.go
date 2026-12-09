package main

import (
	"context"
	"image"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/laix/quire/internal/appstate"
	"github.com/laix/quire/internal/book"
	"github.com/laix/quire/internal/library"
	"github.com/laix/quire/internal/reader"
	"github.com/laix/quire/internal/store"
)

// benchScrollApp builds a reader showing the sample book as a scrolling
// column, ready for frame benchmarks.
func benchScrollApp(b testing.TB) *app {
	b.Helper()
	fontPath, err := reader.FindFont("")
	if err != nil {
		b.Skipf("no system font: %v", err)
	}
	fonts, err := reader.OpenFont(fontPath)
	if err != nil {
		b.Fatal(err)
	}
	bk, err := book.Open("internal/book/testdata/samples/aq-zhuan.epub")
	if err != nil {
		b.Fatal(err)
	}
	doc, images, err := bk.Build(reader.DefaultFontSize)
	if err != nil {
		b.Fatal(err)
	}
	st, err := store.Open(b.TempDir() + "/state.json")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })
	reader.SetPalette(reader.Quiet)
	b.Cleanup(func() { reader.SetPalette(reader.Quiet) })

	lib := &library.Library{}
	lib.Entries, err = library.Scan("internal/book/testdata/samples")
	if err != nil {
		b.Fatal(err)
	}
	up := reader.NewUIPainter(nil, fonts)
	for id, data := range images {
		up.SetImage(id, data)
	}
	pan := appstate.New(st)
	pan.Library = lib
	pan.Shelf.Lib = lib

	w := float32(pageMaxWidth)
	h := float32(800 - headerHeight - footerHeight - 2*pagePadding)
	col, err := reader.BuildLayout(context.Background(), doc, fonts, w, h,
		reader.Options{FontSize: reader.DefaultFontSize, Scroll: true})
	if err != nil {
		b.Fatal(err)
	}
	a := &app{
		fonts: fonts, paint: up, book: bk, doc: doc, docAt: reader.DefaultFontSize,
		opts:  reader.Options{FontSize: reader.DefaultFontSize, Scroll: true, Spread: false},
		theme: reader.ThemeQuiet, pan: pan, st: st, instant: true,
		layout: col, layW: w, layH: h, layScroll: true, tileH: h,
		covers: map[coverKey]*ui.Bitmap{},
	}
	a.syncSettingsFields()
	b.Cleanup(func() {
		if a.stripWork != nil {
			a.stripWork.close()
		}
	})
	pan.Jump = a.gotoLoc
	pan.Open = func(string) {}
	pan.Cover = a.coverBitmap
	if loc, ok := col.LocationAt(0); ok {
		pan.RefreshAt(bk, col, loc)
	}
	return a
}

// BenchmarkScrollFrame measures one frame of a scrolling column when the band it
// shows has not been baked: the view built anew, the column moved, and the
// band's display lists replayed in the frame. It is the fallback, and the frame
// a new place first shows.
func BenchmarkScrollFrame(b *testing.B) {
	a := benchScrollApp(b)
	tt := ui.NewTester(a.view, 1180, 800)
	tt.Frame()
	a.paint.ResetGlyphStats()
	b.ResetTimer()
	var d scrollDrive
	for i := 0; i < b.N; i++ {
		d.step(a, tt)
	}
	b.StopTimer()
	b.ReportMetric(float64(a.paint.GlyphStats().Lookups)/float64(b.N), "glyphs/frame")
}

// BenchmarkScrollStripFrame measures one frame of a scrolling column whose
// strips are baked: the view built anew, the column moved, and the viewport
// sampled from one image. The pixels are made here rather than baked, since what
// the frame does with them is the same.
func BenchmarkScrollStripFrame(b *testing.B) {
	a := benchScrollApp(b)
	tt := ui.NewTester(a.view, 1180, 800)
	tt.Frame()
	// A strip belongs to the layout and the sheet it was baked for: tell the
	// frame the column it shows is the one this sheet wants, so nothing is laid
	// out over the pixels. Then the pixels of every strip the column can show.
	sw, sh, _ := a.layoutSheet(a.boxW, a.boxH)
	a.layW, a.layH = sw, sh
	a.layOpts, a.layPaper = a.opts, paperOf(a.palette())
	a.invalidate()
	tt.Frame()
	key := a.strips.key
	if key.layout == nil || !(key.scale > 0) || !(key.height > 0) {
		b.Fatalf("no strip key: %+v", key)
	}
	w := int(math.Ceil(float64(key.width) * float64(key.scale)))
	h := int(math.Ceil(float64(key.height) * float64(key.scale)))
	if w <= 0 || h <= 0 {
		b.Fatalf("a strip of %dx%d pixels", w, h)
	}
	pix := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i <= 3; i++ {
		a.strips.entry[i] = &stripImage{bmp: ui.NewBitmap(pix), bytes: w * h * 4}
	}
	a.paint.ResetGlyphStats()
	b.ResetTimer()
	var d scrollDrive
	for i := 0; i < b.N; i++ {
		d.step(a, tt)
	}
	b.StopTimer()
	b.ReportMetric(float64(a.paint.GlyphStats().Lookups)/float64(b.N), "glyphs/frame")
}

// scrollDrive is a reader scrolling a screenful down and back up: the strips it
// shows are the ones the cache keeps, as they are in a book someone is reading.
type scrollDrive struct{ y, dir float32 }

func (d *scrollDrive) step(a *app, tt *ui.Tester) {
	if d.dir == 0 {
		d.dir = 1
	}
	d.y += 6 * d.dir
	if d.y > 600 {
		d.dir, d.y = -1, 600
	}
	if d.y < 0 {
		d.dir, d.y = 1, 0
	}
	a.scrollY = d.y
	a.invalidate()
	tt.Advance(16 * time.Millisecond)
}

// BenchmarkPerfHUDFrame measures what the performance monitor costs a frame:
// composited every frame from its canvas, its figures painted nine times a
// second. It must not allocate a frame's worth of garbage — a monitor that
// triggers the collections it is meant to watch is worse than none.
func BenchmarkPerfHUDFrame(b *testing.B) {
	for _, on := range []bool{false, true} {
		name := "off"
		if on {
			name = "on"
		}
		b.Run(name, func(b *testing.B) {
			a := benchScrollApp(b)
			a.hud.on = on
			tt := ui.NewTester(a.view, 1180, 800)
			tt.Frame()
			tt.Frame()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tt.Advance(16 * time.Millisecond)
			}
		})
	}
}
