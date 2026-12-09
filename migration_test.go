package main

import (
	"os"
	"testing"
)

// The baker draws a strip in an offscreen window of its own, and a test window
// and that window cannot both hold the process-wide signal graph. What these UI
// tests exercise is the fallback — the band's display lists replayed in the
// frame — which is also what a real frame shows before the first strip lands.
func TestMain(m *testing.M) {
	bakeStrips = false
	os.Exit(m.Run())
}
