package main

import (
	"testing"

	"github.com/laix/quire/internal/reader"
)

// bakeBand bakes the column between content rows from and to through the
// worker's own painter, into a strip of its own.
func bakeBand(t *testing.T, a *app, from, to float32) []byte {
	t.Helper()
	const w = float32(620)
	job := stripJob{
		column: a.layout, top: from, w: w, h: to - from,
		ratio: 1, pal: a.palette(),
	}
	job.key = stripKey{layout: a.layout, scale: 1, width: w, height: job.h, fade: 1, paper: job.pal.Paper}
	b := &stripWorker{fonts: a.fonts, up: reader.NewUIPainter(nil, a.fonts)}
	b.up.ShareGlyphCaches(a.paint)
	pix := b.draw(job)
	if pix == nil {
		t.Fatalf("the band %.0f–%.0f baked nothing", from, to)
	}
	return pix.Pix
}

// A strip is baked as part of the column, not a screen of its own: two strips
// stacked are the same pixels as one band twice as tall, row for row. That is
// what keeps a line that overhangs the strip's edge from being cut there, and
// what makes the viewport a matter of where the strip is sampled rather than
// what was drawn.
func TestStripsStackWithoutASeam(t *testing.T) {
	a := benchScrollApp(t)
	column := a.layout
	if column == nil || column.ContentHeight() < 3000 {
		t.Skip("the sample book is too short for two strips")
	}
	const from, h = float32(512), float32(1308)
	if from+2*h > column.ContentHeight() {
		t.Skip("the sample book ends before the second strip")
	}
	whole := bakeBand(t, a, from, from+2*h)
	first := bakeBand(t, a, from, from+h)
	second := bakeBand(t, a, from+h, from+2*h)
	const w = 620
	rows := int(h)
	if len(whole) != w*2*rows*4 || len(first) != w*rows*4 || len(second) != w*rows*4 {
		t.Fatalf("bands of %d, %d and %d bytes", len(whole), len(first), len(second))
	}
	for i := 0; i < w*rows*4; i++ {
		if first[i] != whole[i] {
			t.Fatalf("row %d of the first strip differs from the whole band at byte %d", i/(w*4), i)
		}
	}
	off := w * rows * 4
	for i := 0; i < w*rows*4; i++ {
		if second[i] != whole[off+i] {
			t.Fatalf("row %d of the second strip differs from the whole band at byte %d", i/(w*4), i)
		}
	}
}

// A strip bakes the paper of the column to its last row and the ink of the lines
// whose top edge it holds: it is opaque, and it is not blank.
func TestBakeStripCoversItsBand(t *testing.T) {
	a := benchScrollApp(t)
	if a.layout == nil {
		t.Fatal("no scrolling column")
	}
	const from, h = float32(512), float32(1308)
	pix := bakeBand(t, a, from, from+h)
	paper := a.palette().Paper
	ink, clear := 0, 0
	for i := 0; i < len(pix); i += 4 {
		if pix[i+3] != 255 {
			clear++
		}
		if pix[i] != paper.R || pix[i+1] != paper.G || pix[i+2] != paper.B {
			ink++
		}
	}
	if clear != 0 {
		t.Fatalf("%d of %d pixels of the strip are transparent", clear, len(pix)/4)
	}
	if ink == 0 {
		t.Fatalf("the strip holds no ink, only the paper %v", paper)
	}
}
