package main

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// pinned is a scrolling window on a clock the test moves: what a throw, a notch
// or a spring does is a function of the time between frames, so the test says
// how far apart they are.
func pinned(t *testing.T) (*app, *ui.Tester, *time.Time) {
	t.Helper()
	a, tt := newScrollWindow(t)
	at := time.Now()
	a.now = func() time.Time { return at }
	tt.Frame()
	return a, tt, &at
}

// frames steps n frames of dt each, and reports whether the column is still on
// its way after them.
func frames(tt *ui.Tester, at *time.Time, n int, dt time.Duration) bool {
	for i := 0; i < n; i++ {
		*at = at.Add(dt)
		tt.Frame()
	}
	return true
}

// A notch of a wheel is a distance asked for, and the column glides there along
// the ease out a wheel scrolls with: the frames on the way show part of the way,
// and the notch lands on the place it named.
func TestWheelNotchGlidesThere(t *testing.T) {
	a, tt, at := pinned(t)
	r := sheetRect(t, tt)
	tt.Wheel(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 240, false, 0)
	g := a.motion.glide
	if g == nil {
		t.Fatal("the notch did not glide")
	}
	ask := g.to
	if ask <= 0 {
		t.Fatalf("the notch asked for %.1f DIPs", ask)
	}
	if a.scrollY != 0 {
		t.Fatalf("the notch landed at once, at %.1f", a.scrollY)
	}
	*at = at.Add(scrollGlideTime / 4)
	tt.Frame()
	if a.scrollY <= 0 || a.scrollY >= ask {
		t.Errorf("a quarter of the way the column is at %.1f, want between 0 and %.1f", a.scrollY, ask)
	}
	*at = at.Add(scrollGlideTime)
	tt.Frame()
	if a.scrollY != ask {
		t.Errorf("the notch landed at %.4f, want the place it asked for, %.4f", a.scrollY, ask)
	}
	if a.motion.glide != nil {
		t.Error("the glide is still on its way after its time")
	}
	// A notch against the way a last one still goes turns at once: it does not
	// wait for the leftover of the first.
	tt.Wheel(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 240, false, 0)
	*at = at.Add(scrollGlideTime / 3)
	tt.Frame()
	tt.Wheel(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, -240, false, 0)
	if g := a.motion.glide; g == nil || g.to >= a.scrollY {
		t.Errorf("a notch back did not turn the glide: %.1f from %.1f", g.to, a.scrollY)
	}
}

// A throw slows by scrollDecay every millisecond: it travels the sum of that
// speed, gives up under twenty DIPs a second, and never moves the column by
// more than the book's length.
func TestAThrowSlowsDownAndStops(t *testing.T) {
	a, tt, at := pinned(t)
	a.throwBy(2)
	if a.motion.vel != 2 {
		t.Fatalf("the throw does not go: vel = %.2f", a.motion.vel)
	}
	travelled := float32(0)
	for i := 0; i < 400; i++ {
		before := a.scrollY
		*at = at.Add(16 * time.Millisecond)
		tt.Frame()
		travelled += a.scrollY - before
		if !a.scrollMoving() {
			break
		}
	}
	if a.scrollMoving() {
		t.Fatal("the throw never stopped")
	}
	// The speed 2 DIPs a millisecond decaying by a fiftieth of a percent each
	// millisecond travels 2/(-ln 0.998) DIPs, less the tail it gave up on.
	want := 2 / -math.Log(scrollDecay)
	if float64(travelled) > want+2 || float64(travelled) < want-20 {
		t.Errorf("a throw of 2 DIPs a millisecond travelled %.0f DIPs, want about %.0f", travelled, want)
	}
}

// A throw that runs into the end of the flow goes a little past it and the
// spring takes it back: the column comes to rest on the end, not beyond it.
func TestAThrowIntoTheEndSpringsBack(t *testing.T) {
	a, tt, at := pinned(t)
	end := a.maxScroll()
	a.scrollNow(end - 200)
	*at = at.Add(16 * time.Millisecond)
	tt.Frame()
	a.throwBy(2)
	past := false
	for i := 0; i < 300; i++ {
		*at = at.Add(16 * time.Millisecond)
		tt.Frame()
		if a.scrollShown() > end+0.5 {
			past = true
		}
		if !a.scrollMoving() {
			break
		}
	}
	if !past {
		t.Error("the column stopped on the end without going past it")
	}
	if a.scrollMoving() {
		t.Fatal("the spring never came to rest")
	}
	if a.scrollY != end || a.scrollShown() != end {
		t.Errorf("the column rests at %.2f of %.2f, showing %.2f", a.scrollY, end, a.scrollShown())
	}
}

// A press on a column on its way stops it where it is, and taps nothing: the
// reader wanted to catch the page, not to act under it.
func TestAPressStopsTheColumn(t *testing.T) {
	a, tt, at := pinned(t)
	r := sheetRect(t, tt)
	mid := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	a.throwBy(2)
	*at = at.Add(16 * time.Millisecond)
	tt.Frame()
	if !a.scrollMoving() {
		t.Fatal("the throw is not going")
	}
	*at = at.Add(16 * time.Millisecond)
	tt.Press(mid, 0)
	if a.scrollMoving() {
		t.Error("a press did not stop the column")
	}
	stopped := a.scrollY
	*at = at.Add(16 * time.Millisecond)
	tt.Frame()
	if a.scrollY != stopped {
		t.Errorf("the column went on after the press, from %.1f to %.1f", stopped, a.scrollY)
	}
	if len(a.selQuads) > 0 {
		t.Error("a press that stopped the column also marked text")
	}
	tt.Release(mid)
}

// A finger that goes past the top of the flow drags a band, not the column: it
// shows less than the finger's distance, and the spring takes it back when the
// finger lifts.
func TestAFingerPastTheTopShowsABand(t *testing.T) {
	a, tt, at := pinned(t)
	a.phone = true
	tt.FingerDown(ui.Point{X: 500, Y: 300})
	*at = at.Add(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 500, Y: 420})
	if a.scrollY != 0 {
		t.Errorf("the finger took the column past its top, to %.1f", a.scrollY)
	}
	shown := a.scrollShown()
	if shown >= 0 {
		t.Fatalf("the column shows %.1f at the top, want a band above it", shown)
	}
	if -shown >= 120 {
		t.Errorf("the band took all of the finger's 120 DIPs: %.1f", -shown)
	}
	tt.FingerUp(ui.Point{X: 500, Y: 420})
	for i := 0; i < 200 && a.scrollMoving(); i++ {
		*at = at.Add(16 * time.Millisecond)
		tt.Frame()
	}
	if a.scrollMoving() {
		t.Fatal("the band never came back")
	}
	if a.scrollShown() != 0 || a.scrollY != 0 {
		t.Errorf("the column rests at %.2f showing %.2f, want the top", a.scrollY, a.scrollShown())
	}
}

// A finger on a phone's column that lifts while it still moves throws the
// column on, and one that stopped before it lifted leaves it where it is.
func TestAFingerThrowsTheColumnOn(t *testing.T) {
	a, tt, at := pinned(t)
	a.phone = true
	tt.FingerDown(ui.Point{X: 500, Y: 600})
	*at = at.Add(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 500, Y: 560})
	*at = at.Add(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 500, Y: 520})
	tt.FingerUp(ui.Point{X: 500, Y: 520})
	if a.motion.vel <= 0 {
		t.Fatalf("the finger did not throw the column: vel = %.2f", a.motion.vel)
	}
	lifted := a.scrollY
	frames(tt, at, 5, 16*time.Millisecond)
	if a.scrollY <= lifted {
		t.Errorf("the column stopped where the finger left it, at %.1f", a.scrollY)
	}
	// A finger that rests before it lifts does not throw.
	a.stopScroll()
	tt.FingerDown(ui.Point{X: 500, Y: 600})
	*at = at.Add(16 * time.Millisecond)
	tt.FingerMove(ui.Point{X: 500, Y: 540})
	for i := 0; i < 8; i++ {
		*at = at.Add(16 * time.Millisecond)
		tt.Frame()
	}
	tt.FingerUp(ui.Point{X: 500, Y: 540})
	if a.scrollMoving() {
		t.Errorf("a finger that rested before it lifted threw the column on: vel = %.2f", a.motion.vel)
	}
}
