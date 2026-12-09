package main

import (
	"math"
	"time"
)

// The column moves the way the system's scroll views do, with the system's own
// numbers: a notch of a wheel glides there over a sixth of a second along an
// ease out, a finger that lifts throws what it dragged and the throw slows by a
// fifth of a percent each millisecond, an end the throw reaches takes what is
// left of its speed and a spring brings the column back from the band it went
// past, and a finger that goes past an end drags a rubber band rather than the
// column.
//
// scrollMotion is all of that, and nothing else: the place itself is still
// scrollY, in content coordinates, and the panels, the store and the selection
// keep reading it as they always did. This is only what moves it between the
// asks, and what the frame steps before it draws (see stepScroll).

// scrollMotion is the column's motion between the asks that move it.
type scrollMotion struct {
	// at is the clock of the last frame that stepped the motion, so a frame's
	// width is how far a throw travels: a frame that took longer moves further,
	// and a throw lands where its decay says whatever the frames were.
	at time.Time
	// vel is how fast a throw goes, in DIPs a millisecond, and the sign of the
	// direction the content moves.
	vel float32
	// glide is a wheel's notch on its way, nil when none is.
	glide *scrollGlide
	// over is how far past an end of the column it shows, in DIPs, and overV
	// how fast that is going: the spring pulls what a band or a throw left
	// there back to the end.
	over  float32
	overV float32
}

// scrollGlide is one notch of a wheel on its way through the column: from the
// place it started at to the place it asked for, over scrollGlideTime, along an
// ease out. A second notch stacks on what the first has left to go, as the
// wheel's notches do in a browser.
type scrollGlide struct {
	at   time.Time
	from float32
	to   float32
}

const (
	// scrollGlideTime is how long a notch of a wheel takes: a short ease out,
	// as browsers scroll one, and what the toolkit's own containers use.
	scrollGlideTime = 150 * time.Millisecond
	// scrollDecay is how much of a throw's speed is left after a millisecond,
	// UIKit's normal deceleration, and scrollStop the speed it gives up at, in
	// DIPs a millisecond: twenty DIPs a second.
	scrollDecay = 0.998
	scrollStop  = 0.02
	// scrollSpring is how fast the column comes back from an end, in radians a
	// millisecond: critically damped, about half a second, as a UIScrollView's
	// bounce.
	scrollSpring = 14.14 / 1000
	// scrollBand is how much of a finger's movement past an end the band takes,
	// UIKit's 0.55 in (1 - 1/(d·c/dim + 1))·dim.
	scrollBand = 0.55
	// scrollThrowGap is how stale the finger's last movement may be at the lift
	// for the lift to throw the column: a finger that stopped before it lifted
	// leaves the column where it is.
	scrollThrowGap = 80 * time.Millisecond
	// scrollSample is how long a finger must have moved for the speed it moved
	// at to be measured, and scrollThrownMax the fastest throw it may ask for,
	// in DIPs a millisecond. The events of a fast finger arrive several to a
	// frame, and a speed measured over a hundredth of a millisecond would throw
	// the column to the end of the book on every flick.
	scrollSample    = 8 * time.Millisecond
	scrollThrownMax = 5
	// scrollStill is how far from an end, and scrollStillSpeed how slowly, the
	// spring comes to rest: a quarter of a DIP is less than a pixel of any
	// screen, and the tail under it would keep the frames coming for nothing.
	scrollStill      = 0.25
	scrollStillSpeed = 5.0 / 1000
)

// moving reports whether the column is on its way: a notch gliding, a throw
// slowing, or a spring coming back from an end.
func (a *app) scrollMoving() bool {
	m := &a.motion
	return m.vel != 0 || m.glide != nil || m.over != 0 || m.overV != 0
}

// stopScroll stops what moves the column: a press on it, a jump to a place, a
// screenful asked for by a key.
func (a *app) stopScroll() {
	m := &a.motion
	m.vel, m.glide, m.over, m.overV = 0, nil, 0, 0
}

// scrollShown is the content row at the top of the viewport, overscroll and
// all: what the frame draws. It is scrollY itself except while a band or a
// spring holds the column past an end of the flow, which is the one time the
// place and what shows of it are not the same.
func (a *app) scrollShown() float32 { return a.scrollY + a.motion.over }

// glideBy asks the column to travel dy DIPs along a notch's ease out, stacking
// on what a notch before it has left to go. A notch that arrives against the
// way the column is already going turns it at once, as the wheel does.
func (a *app) glideBy(dy float32) {
	if a.layout == nil || dy == 0 {
		return
	}
	a.dismissCover()
	a.jumpAt = false
	m := &a.motion
	// What the column has left to go of the notch before it.
	left := float32(0)
	if g := m.glide; g != nil {
		left = g.to - a.scrollY
		if left*dy < 0 {
			left = 0
		}
	}
	m.glide = &scrollGlide{at: a.clock(), from: a.scrollY, to: a.scrollY + left + dy}
	// A throw gives way to the wheel, and the band it left goes with it: the
	// wheel starts from where the column stands, not from what a bounce shows.
	m.vel, m.over, m.overV = 0, 0, 0
}

// throwBy makes the column throw on from a lifted finger at vel DIPs a
// millisecond.
func (a *app) throwBy(vel float32) {
	m := &a.motion
	m.glide, m.vel = nil, clampf(vel, -scrollThrownMax, scrollThrownMax)
	m.at = a.clock()
}

// stepScroll moves the column to this frame: the notch on its way, the throw
// slowing down, the spring taking back what went past an end. It runs before
// the frame lays out and draws, and it reports whether it moved the column,
// which is what the frame's page is asked to paint (see gestureActive).
func (a *app) stepScroll() bool {
	m := &a.motion
	if a.layout == nil || !a.scrolling() {
		a.stopScroll()
		return false
	}
	now := a.clock()
	if m.at.IsZero() || now.Before(m.at) {
		m.at = now
		return false
	}
	dt := float32(now.Sub(m.at).Microseconds()) / 1000
	m.at = now
	if !(dt > 0) {
		return false
	}
	if a.dragScroll {
		// The finger owns the place, band and all: nothing throws or springs
		// under it, and the band it is dragging stands where the finger put it.
		return false
	}
	moved := false
	hi := a.maxScroll()
	// The notch of a wheel on its way, along its ease out. It lands where it
	// asked for, and never past an end: a wheel does not bounce.
	if g := m.glide; g != nil {
		f := float32(1)
		if el := now.Sub(g.at); el < scrollGlideTime {
			f = clampf(float32(el)/float32(scrollGlideTime), 0, 1)
			f = 1 - (1-f)*(1-f)*(1-f)
		}
		to := g.to
		if f >= 1 {
			m.glide = nil
		} else {
			// The ease from where it started; at its end the ask itself, so a
			// notch lands on the place it named and not a rounding away from it.
			to = g.from + (to-g.from)*f
		}
		moved = a.placeColumn(clampf(to, 0, hi)) || moved
	}
	// The throw a lifted finger left: it slows down, and an end it reaches takes
	// what is left of it as the spring's speed.
	if m.glide == nil && m.vel != 0 {
		k := float32(math.Pow(float64(scrollDecay), float64(dt)))
		d := m.vel * (1 - k) / -float32(math.Log(float64(scrollDecay)))
		m.vel *= k
		raw := a.scrollShown() + d
		if raw <= 0 || raw >= hi {
			// It ran into the end of the flow: the column stops there, and the
			// speed it still had goes into the band the spring brings back.
			moved = a.placeColumn(clampf(raw, 0, hi)) || moved
			m.over = raw - a.scrollY
			m.overV, m.vel = m.vel, 0
		} else {
			moved = a.placeColumn(raw) || moved
			m.over = 0
		}
		if absf(m.vel) < scrollStop {
			m.vel = 0
		}
	}
	// The spring from an end: critically damped, so it comes back without
	// swinging past the end it just left.
	if m.over != 0 || m.overV != 0 {
		w := float32(scrollSpring)
		b := m.overV + w*m.over
		k := float32(math.Exp(float64(-w * dt)))
		x := (m.over + b*dt) * k
		m.overV = (b - w*(m.over+b*dt)) * k
		if absf(x) < scrollStill && absf(m.overV) < scrollStillSpeed {
			m.over, m.overV = 0, 0
		} else {
			m.over = x
		}
		moved = true
	}
	return moved
}

// band is how far past an end d DIPs of a finger shows, along a band dim DIPs
// long: less and less far, as a rubber band does, and never past dim.
func band(d, dim float32) float32 {
	if dim <= 0 {
		return 0
	}
	r := (1 - 1/(absf(d)*scrollBand/dim+1)) * dim
	if d < 0 {
		return -r
	}
	return r
}

// dragColumn follows a finger to y DIPs below where its press fell: the column
// keeps up with it, and past an end the band takes only a fraction of what the
// finger does (see band). It also keeps the finger's speed, which the lift
// throws the column on with.
func (a *app) dragColumn(ev pageInput) {
	now := a.clock()
	if now.Sub(a.dragAt) >= scrollSample {
		// The content follows the finger the other way: it goes down as the
		// finger goes up. The last move weighs more than the ones before it, so
		// a finger that settles at the end of a flick is not thrown.
		dt := float32(now.Sub(a.dragAt).Microseconds()) / 1000
		v := clampf(-(ev.y-a.dragY)/dt, -scrollThrownMax, scrollThrownMax)
		a.dragV = 0.7*v + 0.3*a.dragV
		a.dragY, a.dragAt = ev.y, now
	}
	raw := a.dragFrom - (ev.y - a.pressY)
	hi := a.maxScroll()
	switch {
	case raw < 0:
		a.placeColumn(0)
		a.motion.over = band(raw, a.scrollViewport())
	case raw > hi:
		a.placeColumn(hi)
		a.motion.over = band(raw-hi, a.scrollViewport())
	default:
		a.placeColumn(raw)
		a.motion.over = 0
	}
	a.motion.glide, a.motion.vel, a.motion.overV = nil, 0, 0
}
