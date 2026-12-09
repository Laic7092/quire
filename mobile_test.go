package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/laix/quire/internal/appstate"
	"github.com/laix/quire/locales"
)

// A tap in the middle of a phone's page shows and hides the bars; the sides
// still turn the page, and the middle is not a page turn.
func TestPhoneMiddleTapTogglesTheBars(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	if !a.chromeShown() {
		t.Fatal("the bars are away before the reader touched the page")
	}
	tt.ClickAt(ui.Point{X: 195, Y: 400})
	if a.chromeShown() {
		t.Error("a tap in the middle left the bars up")
	}
	tt.ClickAt(ui.Point{X: 195, Y: 400})
	if !a.chromeShown() {
		t.Error("a second tap in the middle did not bring the bars back")
	}

	start := a.page
	tt.ClickAt(ui.Point{X: 40, Y: 400})
	if a.page != start-1 {
		t.Errorf("a tap at the left went to page %d, want %d", a.page, start-1)
	}
	tt.ClickAt(ui.Point{X: 350, Y: 400})
	if a.page != start {
		t.Errorf("a tap at the right went to page %d, want %d", a.page, start)
	}
}

// A finger on a scrolling column drags it, rather than marking text: the
// column follows the finger and keeps its speed for a moment.
func TestPhoneFingerDragsTheScrollingColumn(t *testing.T) {
	a, tt := newScrollWindow(t)
	a.phone = true
	before := a.scrollY
	tt.FingerDown(ui.Point{X: 500, Y: 500})
	tt.FingerMove(ui.Point{X: 500, Y: 420})
	tt.FingerMove(ui.Point{X: 500, Y: 340})
	tt.FingerUp(ui.Point{X: 500, Y: 340})
	if a.scrollY <= before {
		t.Errorf("the column stayed at %.1f after a finger moved 160 DIPs down", a.scrollY)
	}
	if len(a.selQuads) > 0 {
		t.Error("dragging the column left a selection behind")
	}
}

// The phone's library is the tabbed one: home, the shelf, the shops and the
// shelf's search at the foot, and the Mac source list is not built beside it.
// The shelf's filters are a row of the shelf, not destinations of their own.
func TestPhoneLibraryUsesTheTabBar(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	a.book = nil
	a.doc = nil
	a.layout = nil
	a.bookWindow = false
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	if a.libTab != mobileTabHome || a.libFilter != 0 {
		t.Fatalf("the library opens on tab %d, filter %d", a.libTab, a.libFilter)
	}
	if err := tt.Click(locales.SidebarLibraryHeading()); err != nil {
		t.Fatalf("the shelf destination is not in the bar: %v", err)
	}
	if a.libTab != mobileTabLibrary || a.libFilter != 3 {
		t.Errorf("the shelf destination chose tab %d, filter %d", a.libTab, a.libFilter)
	}
	tt.Frame()
	// The filters are chips of the shelf's own screen, and they narrow it
	// without changing the destination.
	if err := tt.Click(locales.SidebarReading()); err != nil {
		t.Fatalf("the reading filter is not on the shelf: %v", err)
	}
	if a.libTab != mobileTabLibrary || a.libFilter != 1 {
		t.Errorf("the reading filter chose tab %d, filter %d", a.libTab, a.libFilter)
	}
	// The shops the Mac source list holds are a screen of their own, and its
	// rows are built without a Mac sidebar behind them.
	if err := tt.Click(locales.SidebarSources()); err != nil {
		t.Fatalf("the Sources destination is not in the bar: %v", err)
	}
	if a.libTab != mobileTabSources {
		t.Errorf("the Sources destination chose tab %d", a.libTab)
	}
	tt.Frame()
	if !tt.HasText(locales.MenuOpen()) {
		t.Error("the Sources screen does not offer the way to open a book")
	}
	// Search is its own destination, and it searches the shelf, not the shops.
	if err := tt.Click(locales.Search()); err != nil {
		t.Fatalf("the search destination is not in the bar: %v", err)
	}
	if a.libTab != mobileTabSearch {
		t.Errorf("the search destination chose tab %d", a.libTab)
	}
	tt.Frame()
	if !tt.HasText(locales.LibrarySearchHint()) {
		t.Errorf("the search screen has no hint: %q", tt.Texts())
	}
}

// The phone's grid falls from three covers to two when the screen cannot give
// three a finger's width, and the covers keep their shape either way.
func TestPhoneMetricsFitTheCovers(t *testing.T) {
	m := phoneMetricsFor(390)
	if m.cols != 3 {
		t.Errorf("a 390 DIP phone puts %d covers in a row, want 3", m.cols)
	}
	if want := (float32(390) - 2*m.padding - 2*m.coverGap) / 3; m.coverW != want {
		t.Errorf("a cover is %.1f wide, want %.1f", m.coverW, want)
	}
	if m.coverH != m.coverW*coverAspect {
		t.Errorf("the cover's height %.1f does not keep its %.2f aspect", m.coverH, coverAspect)
	}
	if narrow := phoneMetricsFor(320); narrow.cols != 2 {
		t.Errorf("a 320 DIP phone puts %d covers in a row, want 2", narrow.cols)
	}
}

// pressPoint finds a point on the page that is over text, in the page box's
// own coordinates (which is what handlePageInput is given).
func pressPoint(t *testing.T, a *app) (float32, float32) {
	t.Helper()
	for y := float32(80); y < 700; y += 6 {
		for x := float32(20); x < a.boxW-20; x += 6 {
			if _, ok := a.pageLocation(x, y); ok {
				return x, y
			}
		}
	}
	t.Fatal("the page has no text to press")
	return 0, 0
}

// countHaptics swaps the one road to the motor for a counter.
func countHaptics(t *testing.T) *int {
	t.Helper()
	n := 0
	old := playHaptic
	playHaptic = func() { n++ }
	t.Cleanup(func() { playHaptic = old })
	return &n
}

// The phone's motor plays for one gesture and no other: a finger that stays
// until the hold becomes a selection, and then moves. Taps, page turns, swipes
// and chrome toggles are silent — a reader turning pages must never feel the
// motor.
//
// The events go straight to handlePageInput: the tester's finger is put through
// the window's transform, and this test wants the page box's coordinates.
func TestPhoneOnlyTheLongPressHaptics(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	at := time.Unix(0, 0)
	a.now = func() time.Time { return at }
	plays := countHaptics(t)
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	x, y := pressPoint(t, a)
	down := func(x, y float32) {
		if !a.handlePageInput(pageInput{kind: pagePointerDown, x: x, y: y}) {
			t.Fatalf("the press at %.0f,%.0f was not taken", x, y)
		}
	}
	move := func(x, y float32) {
		// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
		a.handlePageInput(pageInput{kind: pagePointerMove, x: x, y: y})
	}
	up := func(x, y float32) {
		a.handlePageInput(pageInput{kind: pagePointerUp, x: x, y: y})
	}

	// A tap on the right edge turns the page without buzzing.
	start := a.page
	down(0.9*a.boxW, y)
	up(0.9*a.boxW, y)
	if a.page == start {
		t.Fatal("a tap at the right did not turn the page")
	}
	if *plays != 0 {
		t.Fatalf("a page turn played the motor %d times", *plays)
	}

	// A quick sideways drag is a swipe, not a selection: no buzz either.
	start = a.page
	down(0.8*a.boxW, y)
	move(0.4*a.boxW, y)
	up(0.4*a.boxW, y)
	if a.page == start {
		t.Fatal("the swipe did not turn the page")
	}
	if *plays != 0 {
		t.Fatalf("a page swipe played the motor %d times", *plays)
	}

	// A finger that outlasts the hold, then moves, starts selecting: one tick,
	// and one only, however far it then drags.
	down(x, y)
	at = at.Add(touchHold)
	move(x+40, y+40)
	if *plays != 1 {
		t.Fatalf("the long press played the motor %d times, want 1", *plays)
	}
	at = at.Add(time.Second)
	move(x+90, y+90)
	up(x+90, y+90)
	if *plays != 1 {
		t.Errorf("the rest of the drag played the motor again: %d plays", *plays)
	}
}

// A mouse drag on a desktop selects text with the same handler; the motor is
// not asked at all, however long the button is held.
func TestDesktopDragDoesNotHaptic(t *testing.T) {
	a := newWindow(t)
	at := time.Unix(0, 0)
	a.now = func() time.Time { return at }
	plays := countHaptics(t)
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	x, y := pressPoint(t, a)
	a.handlePageInput(pageInput{kind: pagePointerDown, x: x, y: y})
	at = at.Add(2 * touchHold)
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	a.handlePageInput(pageInput{kind: pagePointerMove, x: x + 60, y: y + 60})
	a.handlePageInput(pageInput{kind: pagePointerUp, x: x + 60, y: y + 60})
	if *plays != 0 {
		t.Errorf("a desktop drag played the motor %d times", *plays)
	}
}

// A phone's long press marks text, and the commands come after the selection is
// made: pressed, held, dragged, released — and only then the card with copy, add
// note, select page and clear selection. A press with no drag, or the secondary
// button a desktop has, opens nothing over an empty page.
func TestPhoneSelectionAsksForTheMenu(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	at := time.Unix(0, 0)
	a.now = func() time.Time { return at }
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	x, y := pressPoint(t, a)
	down := func(x, y float32) {
		if !a.handlePageInput(pageInput{kind: pagePointerDown, x: x, y: y}) {
			t.Fatalf("the press at %.0f,%.0f was not taken", x, y)
		}
	}
	move := func(x, y float32) {
		// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
		a.handlePageInput(pageInput{kind: pagePointerMove, x: x, y: y})
	}
	up := func(x, y float32) {
		a.handlePageInput(pageInput{kind: pagePointerUp, x: x, y: y})
	}

	// A tap is a page turn or the bars: no selection, no card.
	down(0.9*a.boxW, y)
	up(0.9*a.boxW, y)
	if a.selMenu || len(a.selQuads) != 0 {
		t.Fatal("a tap left a selection or its card behind")
	}

	// Holding still and then dragging selects; the card waits for the release.
	down(x, y)
	at = at.Add(touchHold)
	move(x+40, y+40)
	if len(a.selQuads) == 0 {
		t.Fatal("the long press selected no text")
	}
	if a.selMenu {
		t.Error("the card opened while the finger was still selecting")
	}
	up(x+40, y+40)
	if !a.selMenu {
		t.Fatal("the finished selection did not ask for the commands")
	}

	tt.Frame()
	for _, label := range []string{
		locales.MenuCopy(), locales.AddNote(), locales.MenuSelectPage(), locales.MenuClearSelection(),
	} {
		if !tt.HasText(label) {
			t.Errorf("the card has no %q", label)
		}
	}
}

// A finger that moves before the hold selects nothing: a quick drag is a
// scroll or a page swipe, or on a paged book a gesture the page does not use.
// Only the hold turns a press into a selection, as the system's own text does.
func TestPhoneQuickDragSelectsNothing(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	at := time.Unix(0, 0)
	a.now = func() time.Time { return at }
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	x, y := pressPoint(t, a)
	down := func(x, y float32) {
		if !a.handlePageInput(pageInput{kind: pagePointerDown, x: x, y: y}) {
			t.Fatalf("the press at %.0f,%.0f was not taken", x, y)
		}
	}
	move := func(x, y float32) {
		// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
		a.handlePageInput(pageInput{kind: pagePointerMove, x: x, y: y})
	}
	up := func(x, y float32) {
		a.handlePageInput(pageInput{kind: pagePointerUp, x: x, y: y})
	}

	// A quick vertical drag on a paged book: no selection, no card, no turn.
	page := a.page
	down(x, y)
	move(x+20, y+60)
	move(x+30, y+120)
	if len(a.selQuads) != 0 {
		t.Fatal("a quick drag marked text without the hold")
	}
	up(x+30, y+120)
	if a.selMenu {
		t.Error("a quick drag asked for the commands")
	}
	if a.page != page {
		t.Errorf("a quick drag turned the page to %d", a.page)
	}

	// A quick sideways drag on a paged book is the swipe: also no selection.
	down(0.8*a.boxW, y)
	move(0.4*a.boxW, y)
	up(0.4*a.boxW, y)
	if len(a.selQuads) != 0 {
		t.Fatal("a swipe marked text")
	}

	// A hold that lifts without moving marks nothing, and does not turn the
	// page it was pressed on either.
	page = a.page
	down(x, y)
	at = at.Add(touchHold + 100*time.Millisecond)
	up(x, y)
	if a.selMenu || len(a.selQuads) != 0 {
		t.Error("a hold alone marked text")
	}
	if a.page != page {
		t.Errorf("a long press without a drag turned the page to %d", a.page)
	}
}

// A quick sideways drag on a phone's scrolling column is not a selection either:
// the column only marks text once the hold is granted.
func TestPhoneQuickDragOnColumnSelectsNothing(t *testing.T) {
	a, tt := newScrollWindow(t)
	a.phone = true
	at := time.Unix(0, 0)
	a.now = func() time.Time { return at }
	tt.Frame()

	x, y := pressPoint(t, a)
	a.handlePageInput(pageInput{kind: pagePointerDown, x: x, y: y})
	at = at.Add(120 * time.Millisecond)
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	a.handlePageInput(pageInput{kind: pagePointerMove, x: x + 60, y: y + 6})
	if len(a.selQuads) != 0 {
		t.Fatal("a quick sideways drag marked text without the hold")
	}
	a.handlePageInput(pageInput{kind: pagePointerUp, x: x + 60, y: y + 6})
	if a.selMenu {
		t.Error("a quick drag asked for the commands")
	}
	if len(a.selQuads) != 0 {
		t.Errorf("the selection survived the release: %d quads", len(a.selQuads))
	}
}

// A drag that goes one way and comes back leaves the column where it began, and
// the lift has nothing to throw: the page must not spring off on its own. A
// one-way flick still flies, as a throw should.
func TestPhonePageHasNoSystemContextMenu(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	x, y := pressPoint(t, a)
	tt.RightClickAt(ui.Point{X: x + 10, Y: y + 10})
	if m := tt.Menu(); m != nil {
		t.Errorf("a long press on the page opened the system menu %q", m)
	}
	if a.selMenu {
		t.Error("the system's press opened the commands' card")
	}
}

// A finger scrolls the column as soon as it lifts: two drags in a row both move
// it. The page takes the finger's moves itself, so nothing of the toolkit's
// fling is left to swallow the next touch.
func TestPhoneScrollsTwiceInARow(t *testing.T) {
	a, tt := newScrollWindow(t)
	a.phone = true
	a.now = time.Now
	tt.Frame()

	drag := func() {
		tt.FingerDown(ui.Point{X: 500, Y: 500})
		tt.FingerMove(ui.Point{X: 500, Y: 470})
		if !a.dragScroll {
			t.Error("the page did not take the finger's moves itself")
		}
		tt.FingerMove(ui.Point{X: 500, Y: 440})
		tt.FingerUp(ui.Point{X: 500, Y: 440})
	}
	first := a.scrollY
	drag()
	one := a.scrollY
	if one <= first {
		t.Fatalf("the first drag left the column at %.1f, from %.1f", one, first)
	}
	drag()
	if a.scrollY <= one {
		t.Fatalf("the second drag left the column at %.1f, from %.1f", a.scrollY, one)
	}
}

// A phone's scrolling column takes the whole screen: the bars are a layer over
// it, not a band the text keeps clear of, so the flow runs under them and there
// is no blank at either end — whether they are shown or away.
func TestPhoneScrollingColumnFillsTheScreen(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	a.opts.Scroll = true
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	if got := a.boxH; got != 844 {
		t.Fatalf("a phone's column is %.0f tall in an 844 DIP screen", got)
	}
	away := a.boxH
	a.chromeAway = true
	tt.Frame()
	if a.boxH != away {
		t.Errorf("hiding the bars re-measured the column: %.0f, was %.0f", a.boxH, away)
	}
	a.chromeAway = false

	// A page still keeps the bars' room: it cannot slide under them.
	a.opts.Scroll = false
	tt.Frame()
	tt.Frame()
	if got, want := a.boxH, float32(844-mobileHeaderHeight-mobileFooterHeight); got != want {
		t.Errorf("a phone's page is %.0f tall, want %.0f between the bars", got, want)
	}
}

// A flick carries the column on at the speed the finger had, decaying over
// flingTau: a hard flick travels as far as it was hard, not a fixed share of it,
// and it stops by itself.
func advanceFrames(tt *ui.Tester, d time.Duration) {
	for range int(d / (16 * time.Millisecond)) {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

// countNamed counts the elements a screen reader sees under name.
func countNamed(tt *ui.Tester, name string) int {
	n := 0
	for _, info := range tt.AccessAll() {
		if info.Name == name {
			n++
		}
	}
	return n
}

// A phone has no pointer to rest on a cover, so the removal control the pointer
// brings is not built: the way in is a finger held on the book, which asks the
// question as the system's action sheet.
func TestPhoneCoverRemovesByLongPress(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	a.book, a.doc, a.layout = nil, nil, nil
	a.bookWindow = false
	// The covers are the library's screen, not home's.
	a.libTab, a.libFilter = mobileTabLibrary, 3
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	if tt.HasText(locales.ShelfRemove()) {
		t.Fatalf("a phone's covers carry the pointer's remove control: %q", tt.Texts())
	}
	if len(a.pan.Library.Entries) == 0 {
		t.Fatal("the sample library is empty")
	}
	title := a.pan.Library.Entries[0].Title
	at, ok := tt.Find(title)
	if !ok {
		t.Fatalf("no cover for %q: %q", title, tt.Texts())
	}
	x, y := at.X+at.W/2, at.Y+at.H/2
	tt.FingerDown(ui.Point{X: x, Y: y})
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(locales.ShelfRemoveTitle(title)) {
		t.Fatalf("a long press on a cover asked nothing: %q", tt.Texts())
	}
	tt.FingerUp(ui.Point{X: x, Y: y})
	tt.Frame()
	if a.book != nil {
		t.Fatal("the long press opened the book")
	}
}

// The reading page keeps one ribbon, in the tools at its foot. The bar at the
// head is the way back, the name and the display settings, as a page has no
// room for the same control twice.
func TestPhoneReadingPageHasOneRibbon(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	name := locales.AddBookmark()
	if !a.bookmarkedAt() {
		if got := countNamed(tt, name); got != 1 {
			t.Errorf("the page shows %d %q controls, want the one in the tools", got, name)
		}
		return
	}
	name = locales.RemoveBookmark()
	if got := countNamed(tt, name); got != 1 {
		t.Errorf("the page shows %d %q controls, want the one in the tools", got, name)
	}
}

// A reading panel is a sheet on a phone: full width from the bottom edge, with
// its name and a close control above the list, and closing it closes the panel
// too, rather than leaving the app with a panel open and no sheet.
func TestPhonePanelOpensAsSheet(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	a.togglePanel(appstate.SidebarToc)
	// The sheet comes up from below the window over a moment, not at once.
	tt.Frame()
	advanceFrames(tt, 2*time.Second)
	if !a.pan.Showing() {
		t.Fatal("the panel did not open")
	}
	if !a.panSheet {
		t.Fatal("the phone opened the panel as anything but a sheet")
	}
	if !tt.HasText(locales.PanelContents()) || !tt.HasText(locales.Close()) {
		t.Fatalf("the sheet has no name or no close control: %q", tt.Texts())
	}
	if err := tt.Click(locales.Close()); err != nil {
		t.Fatalf("close: %v", err)
	}
	tt.Frame()
	if a.pan.Showing() {
		t.Error("closing the sheet left the panel open")
	}
	if a.panSheet {
		t.Error("closing the sheet left its state open")
	}
}

// The display settings are a sheet on a phone too: the Aa opens a panel a thumb
// can dismiss, not a popover under a control at the top of the screen.
func TestPhoneDisplaySettingsOpenAsSheet(t *testing.T) {
	a := newWindow(t)
	a.phone = true
	tt := ui.NewTester(a.view, 390, 844)
	tt.Frame()
	tt.Frame()

	if err := tt.Click(locales.ThemesSettings()); err != nil {
		t.Fatalf("the Aa is not in the bar: %v (%q)", err, tt.Texts())
	}
	tt.Frame()
	advanceFrames(tt, 2*time.Second)
	if !a.aaOpen {
		t.Fatal("the Aa opened no settings")
	}
	if !tt.HasText(locales.Close()) {
		t.Fatalf("the settings have no way to close as a sheet: %q", tt.Texts())
	}
	if err := tt.Click(locales.Close()); err != nil {
		t.Fatalf("close: %v", err)
	}
	tt.Frame()
	if a.aaOpen {
		t.Error("closing the sheet left the settings open")
	}
}
