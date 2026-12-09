package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/laic7092/layx/render"
	"github.com/laix/quire/internal/appstate"
	"github.com/laix/quire/internal/icons"
	"github.com/laix/quire/internal/library"
	"github.com/laix/quire/internal/reader"
	"github.com/laix/quire/internal/store"
	"github.com/laix/quire/internal/widgets"
	"github.com/laix/quire/locales"
)

// Window metrics, in DIPs, as the two Books windows have them: a shallow bar
// with the book's name in it, a folio of small type under the text, and a
// library whose sidebar is a source list.
const (
	headerHeight = 46
	footerHeight = 44
	pageMaxWidth = 720
	pagePadding  = 21
	edgeWidth    = 34

	// The title bar's clusters, measured off Books' own toolbar: a 26 DIP
	// capsule around three 27 DIP glyph cells, and the separate round
	// bookmark control after it.
	toolbarHeight = 26
	toolbarCell   = 27

	// The book's name in the bar is centred in the window, but it is cut where
	// the clusters of controls begin, kept a little clear of them, and capped
	// so a long name does not run the width of a wide window. A name the bar
	// had to cut shows whole on its tooltip; one with less room than
	// titleMinWidth left is not worth drawing, and the bar keeps its controls.
	titleMaxWidth = 320
	titleGap      = 16
	titleMinWidth = 48

	// The reading panels float over the page in a card at the left, as Books
	// floats its table of contents: they take their width from the page's
	// margin, never from the text, so opening one does not reflow the book.
	panelWidth  = 300
	panelMargin = 12
	panelTop    = 8

	// The library's rows are a Mac source list's, so they keep their size
	// whatever the window: a 26 DIP pitch, a 24 DIP pill and a 13 DIP label.
	// Everything that follows the window's width is derived in homeMetricsFor.
	libraryRowHeight = 24
	libraryRowPitch  = 26
	// librarySideTop is the strip at the head of the source list: the room the
	// traffic lights take on macOS, and the same room where the desktop draws
	// no title bar, so the rows sit where a Mac's would.
	librarySideTop = 49
	// homeTopHeight is the strip above the title, holding the week's ring.
	homeTopHeight = 44
	// coverAspect is a cover's height over its width, about a trade
	// paperback's.
	coverAspect = 1.5625
)

// homeMetrics are the library page's measures for one window, in DIPs. They are
// ratios of the width clamped to sane ends rather than the numbers of any one
// screenshot: an 818 DIP window (Books' own home, where the prototype was
// measured) lands on the same frame, and a wider window gets a wider source
// list, roomier margins and larger covers — so many more books, not stretched
// ones. The type does not scale: a Mac's source list and headings keep their
// point sizes at every window size.
type homeMetrics struct {
	// side is the source list's width; padding is the page's inset at the left
	// and right.
	side, padding float32
	// coverW, coverH and coverGap size one cover and the space beside it; the
	// row scrolls sideways, so a window shows as many as fit.
	coverW, coverH, coverGap float32
	// firstGap is the space under the title before the first band, bandGap the
	// space between a band's covers and the next band, and goalsGap the space
	// before the reading goals.
	firstGap, bandGap, goalsGap float32
	// ring is the diameter of the year's ring in the goals card.
	ring float32
	// cols is how many covers a phone's grid puts in a row. The desk's shelf
	// scrolls sideways instead, and leaves it zero.
	cols int
}

// homeMetricsFor measures the library for a window w DIPs wide, with or without
// the source list. The ratios come from Books' home; the clamps keep a small
// window usable and a large one from turning the covers into posters.
func homeMetricsFor(w float32, sidebar bool) homeMetrics {
	m := homeMetrics{side: clampf(w*0.196, 160, 224)}
	content := w
	if sidebar {
		content -= m.side
	} else {
		m.side = 0
	}
	m.padding = clampf(content*0.0486, 20, 40)
	usable := content - m.padding
	m.coverW = clampf(usable*0.128, 76, 140)
	m.coverH = m.coverW * coverAspect
	m.coverGap = m.coverW * 0.275
	m.firstGap = m.coverH * 0.19
	m.bandGap = m.coverH * 0.40
	m.goalsGap = m.coverH * 0.26
	m.ring = clampf(m.coverH*0.96, 104, 160)
	return m
}

// clampf keeps v between lo and hi.
func clampf(v, lo, hi float32) float32 { return min(max(v, lo), hi) }

// serifHead is the family the library's own headings are set in: Books prints
// "Home" and the shops' titles in a serif, unlike everything around them. The
// reader registers the face under this name when it opens its fonts, and a
// system without it falls back to the sans.
const serifHead = "book-serif, serif"

// gestureActive reports whether the pointer is captured on the page: the view
// must stay mounted until it is released.
// debugScroll says what the reader is laid out as and what it asked for.
var debugScroll = os.Getenv("QUIRE_DEBUG_SCROLL") != ""

func (a *app) gestureActive() bool {
	return a.selDragging || a.dragScroll || a.swipePage || a.scrollMoving()
}

// view builds the window: the library, or the book being read with its tools at
// the top and its folio at the foot.
//
// MyGo 1.0 keeps a view instead of rebuilding it each frame. This app was
// written for the immediate-mode engine, where the view ran every frame, so
// view keeps that shape while the rest of the UI is moved over: a frame loop
// bumps rev, and the DynamicOn below makes the body again, exactly as the old
// view did. The state that must outlive a run lives on the app or in signals.
// follow makes a binding of what the app's fields say: it is read again
// whenever the app says its state moved (see changed).
func follow[T any](a *app, v func() T) func() T {
	return func() T {
		a.state.Get()
		return v()
	}
}

// viewKey names what makes the window anew: the screen it shows, the size it is
// drawn at, the device it is drawn for, and the look it is drawn in. What else
// the app's state changes follows in bindings, so a message, a shelf, a filter
// or a turned page does not cost the window.
type viewKey struct {
	reading bool
	phone   bool
	compact bool
	sideOff bool
	scroll  bool
	locale  string
	w, h    int32
	look    skinKey
}

func (a *app) viewKey() viewKey {
	c := a.ctx
	if c == nil {
		return viewKey{}
	}
	// Every change is looked at: the key names the few that remake the window,
	// so a message or a book on the shelf costs a build only if it must.
	a.state.Get()
	sz := c.Size().Get()
	look := a.skinKey
	if !a.skinSet {
		// The skin is settled by applyTheme in the frame before the first
		// build; a window made before it takes the key of what it found.
		look = skinKey{paper: a.theme, dark: c.Theme().Dark, library: !a.inBook()}
	}
	return viewKey{
		reading: a.inBook(),
		phone:   a.phone,
		compact: a.compact(),
		sideOff: a.libSideOff,
		scroll:  a.scrolling(),
		locale:  c.Locale(),
		w:       int32(sz.Width),
		h:       int32(sz.Height),
		look:    look,
	}
}

// inBook reports whether the window is a book's rather than the library.
func (a *app) inBook() bool { return a.book != nil || a.bookWindow }

func (a *app) view() {
	a.ctx, a.size = ui.Current(), ui.Current().Size()
	a.state = ui.NewSignal[uint64](0)
	a.look = ui.NewSignal[uint64](0)
	a.tick = ui.NewSignal[uint64](0)
	a.loop = ui.OnFrame(func(ui.Frame) bool {
		// The boxes the input handlers measure against, as the last frame laid
		// them out.
		a.mSurface, a.mArea, a.mBody = a.surface.Bounds(), a.area.Bounds(), a.body.Bounds()
		a.mHeadBar, a.mHeadLeft, a.mHeadRight = a.headBar.Bounds(), a.headLeft.Bounds(), a.headRight.Bounds()
		a.frame()
		switch {
		case a.gestureActive(), a.turning != nil:
			// A gesture and a turn paint the page they already hold: what they
			// show needs no window made, and making one would drop what the
			// pointer holds. The page is what changed, so it is the page that is
			// asked to paint again.
			a.body.Repaint()
		case a.holdsBody():
			// A press is held: what it went to must stay mounted for its
			// release to click it (see watchPress). Nothing is made or read
			// again until it is over.
		default:
			// The app's fields may have moved without saying so — a handler that
			// sets one, a frame's own settle, a worker's publish: what the window
			// shows of them is read again. What was made once reads them through
			// its key, so nothing is made anew by this unless the key moved (see
			// readerKey).
			a.reread()
		}
		// The frames of a book and of an overlay keep coming: they are what reads
		// the reader's key and paints the sheet, and they make nothing unless the
		// key moved (see readerKey).
		return a.inBook() || a.overlaysOpen() || a.compact()
	})
	// The window is made once for its screen, its size and its look: what
	// changes inside it follows the app's state (see follow and changed).
	ui.DynamicOn(a.viewKey, func(k viewKey) {
		a.buildWindow(k)
	})
}

// reread says the frame read the app again: the window's keys and bindings are
// read once more, and nothing is asked for by it — a frame that runs is a frame
// that looks, and a window nobody changed costs no frame of its own.
func (a *app) reread() { a.dirty++ }

// overlaysOpen reports whether one of the window's overlays — a question, the
// settings, a source sheet, the monitor — is up.
func (a *app) overlaysOpen() bool {
	if a.removeOpen || a.aaOpen || a.goalsOpen || a.hud.on {
		return true
	}
	return a.find != nil && (a.find.shown || a.find.settingsOpen)
}

// frame is the app's own work for one frame, before the frame lays out and
// paints: what it changes, the frame shows.
func (a *app) frame() {
	a.builtNow = false
	a.frameStart = time.Now()
	// The performance log measures the pass that changes what the frame shows,
	// from here to the end of it: MyGo's own layout and commit come after, and
	// the draw callback after that.
	perf.frameBegin()
	defer func() {
		// A frame that made nothing — one of a turn, a sheet rising —
		// paints what the last one made: the log names it so (see perf.go). The
		// monitor measures the build where it is made (see flushState).
		if a.builtNow {
			perf.buildDone()
		}
	}()
	// Menu commands run outside the build and still need the clipboard and a
	// way to ask for a frame.
	a.services = uiServices{a: a, c: ui.Current()}
	// Messages queued since the last frame (a book removed, a download done)
	// become the window's toasts, which the toolkit builds after this view.
	a.drainNotices()
	// The draw callback of this frame is the one the box built here keeps: it
	// must not step the column a second time (see drawSheet).
	a.frameBuilt = true
	a.syncMenu()
	// The look the window is drawn in, and what this frame's bindings read.
	a.applyTheme()
	a.settle()
	a.settleSheet()
	if a.turning != nil {
		// The slide is on its way, or it has landed and a key still held asked
		// for the next pages while it was under way. A turn's place is a function
		// of the clock, so the frames that show it ask from the draw callback and
		// need no view built (drawSheet); this pass is where a landed turn is
		// settled and the next one starts, from the spread the last one arrived
		// at, so the run of turns is one page after another and never a restart.
		if _, moving := a.turnProgress(); !moving {
			a.turning = nil
			perf.turnDone()
			if delta := a.turnNext; delta != 0 {
				a.startTurn(delta, true)
			}
		}
	}
	// The page area's measure, and the layout that waits for it: the frame's own
	// work, since a window made once has no build pass to hang it on.
	a.measurePage()
	// A widget that closed itself — a sheet a thumb dragged away — has written
	// the signal its layer keeps, and the field it stands for follows here.
	if syncFields() {
		a.dirty++
	}
	// The column's own motion — a notch on its way, a throw slowing down, an end
	// springing back — moves it here, before the frame lays out and draws what
	// it moved to (see scrollmotion.go).
	a.stepScroll()
	// What the app said changed where there was no window to show it is written
	// here, inside this frame's pass.
	a.flushState()
	perf.frameScene(a.frameScene())
}

// measurePage reads the page area the last frame laid out and asks for the
// layout the book needs at it. The area's width is what says whether the sheet
// holds one page or an open book, so it is read before the layout that depends
// on it is asked for; the box is the committed frame's, one frame older than the
// area, and the first frame of a book has neither, so the layout waits for the
// area and asks for the frame that measures it rather than laying the whole book
// out at a guessed width and then again at the real one.
func (a *app) measurePage() {
	if !a.inBook() || a.book == nil {
		return
	}
	if ab := a.mArea; ab.W > 0 {
		a.areaW = ab.W
	}
	if b := a.mBody; b.W > 0 && b.H > 0 {
		a.boxW, a.boxH = b.W, b.H
		// A layout built for a mode other than the one the reader asked for is
		// not the sheet they asked to see — a setting that arrived after the
		// job started, a mode that landed while it ran: it is laid out again
		// here rather than drawn as it is, so no missed notification leaves the
		// reader on pages they did not choose.
		if a.layout != nil && a.opts.Scroll != a.layScroll && a.optsAt.IsZero() {
			if debugScroll {
				println("scroll: wanted", a.opts.Scroll, "on screen", a.layScroll, "loading", a.loading, "layOpts", a.layOpts.Scroll, "preview", a.preview != nil)
			}
			if a.loading {
				// The job in flight was started for the mode just left: it is
				// dropped, and the one for this mode starts in its place.
				if a.layOpts.Scroll != a.opts.Scroll {
					a.cancelLayout()
				}
			} else if a.preview == nil {
				a.layW, a.layH = 0, 0
			}
		}
		a.ensureLayout(b.W, b.H)
	}
	// A window with no room in it measures nothing, so it is not asked again: a
	// resize builds a frame of its own.
	if sz := a.size.Get(); sz.Width > 0 && sz.Height > 0 && a.layout == nil && !a.loading && (a.boxW <= 0 || a.areaW <= 0) {
		a.invalidate()
	}
	// A window that grew meanwhile leaves less flow below the viewport: keep the
	// column inside the book rather than past its end.
	if a.scrolling() {
		a.scrollY = clampf(a.scrollY, 0, a.maxScroll())
	}
}

// buildWindow makes the window for one key: the library or the reading window,
// and the overlays that float over either.
func (a *app) buildWindow(k viewKey) {
	if a.loop != nil {
		a.loop.Start()
	}
	t := &a.skin
	a.keys()
	ui.Box().ObserveInput(a.watchPress).OnPointerMove(func(x, y float32) {
		// A pointer resting on the window may light a control: the frames that
		// follow the move read where it is.
		if a.loop != nil {
			a.loop.Start()
		}
	}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(t.Background)).Children(func() {
		if k.reading {
			// The reading window is made once for what it shows: a page turned,
			// a panel opened, a book arrived. The frames of a turn or a sheet
			// rising paint what they hold and make nothing (see readerKey).
			ui.DynamicOn(a.readerKey, func(readerKey) { a.readingWindow(t) })
			return
		}
		a.library(t)
	})
	// The overlays float over whatever the window shows, and are made again
	// whenever the app's state moves, which is what closes one.
	// The overlays are made again when the app says something changed, which is
	// what closes one (see setOpen): a frame that only reads the app again does
	// not make them, or a press held in one would lose what it holds.
	ui.DynamicOn(a.look.Get, func(uint64) {
		// The toasts stand on the window's own colours: the library's desk or
		// the paper of the book being read (see phoneToasts).
		a.phoneToasts()
		// The question that comes before a book leaves the shelf lies over
		// whatever the window shows, so it is built beside the page rather than
		// inside it.
		a.removeDialog(t)
		// The book-source search sheet and its settings panel float above the
		// page.
		a.sourceDialog(t)
		a.sourceSheetSettings(t, reader.UIColor(a.chrome.Text), reader.UIColor(a.chrome.Muted))
		// The performance monitor lies over everything, at the right edge of the
		// window: off until it is asked for (see perfhud.go).
		a.perfHUD()
	})
	// The tick keeps a gesture's frames painting without making the view again.
	ui.Text(func() string {
		if a.tick.Get() == 0 {
			return ""
		}
		return "·"
	}).Style(s.Width(0), s.Height(0), s.Opacity(0))
}

// readerKey names what the reading window shows. It is read every frame, and
// the window is made anew when it moves: the page's label, the panel's name,
// the ribbon's state and the message in the folio are part of it, so a change
// that shows is a change the window sees, without making it every frame.
// What moves within a frame — the scrubber's place, a sheet rising, a turn
// sliding — is drawn from the clock and is not here (see folio and drawSheet).
type readerKey struct {
	opening    bool
	loaded     bool
	loading    bool
	failed     bool
	status     string
	title      string
	page       int
	label      string
	left       string
	hint       string
	note       string
	cover      bool
	phone      bool
	compact    bool
	scroll     bool
	spread     int
	focus      bool
	selMenu    bool
	marked     bool
	marks      int
	notes      int
	back       bool
	forward    bool
	chrome     bool
	head       titlePlace
	top        int32
	bottom     int32
	panel      string
	panelOn    bool
	panelSheet bool
	panelTitle string
	aa         bool
	aaMore     bool
	opts       reader.Options
	uiSize     float64
	uiLead     float64
	uiMargin   float64
	goals      bool
	remove     bool
	removeAt   string
	// openingMsg is what a book window shows before its book arrives: what it
	// has to say, and whether it is still working.
	openingMsg string
	spinner    bool
}

func (a *app) readerKey() readerKey {
	// The key is a memo of what the window shows, and the app's state is what
	// moves it: the memo is read again when the app says something changed, and
	// a change that shows nothing of the reader makes nothing (see changed).
	a.state.Get()
	// A gesture owns what it holds until it is released: the window is not made
	// again under it, or the element the pointer went to would be gone (see
	// watchPress, and the same reason for a held press). A turn moves what it
	// shows from the clock, so its frames paint and make nothing (see
	// drawSheet): what it leaves is made when it lands.
	if a.gestureActive() || a.turning != nil {
		return a.made
	}
	a.made = a.readKey()
	return a.made
}

// readKey is the key the reading window shows now.
func (a *app) readKey() readerKey {
	if a.book == nil {
		msg := a.status
		if msg == "" {
			msg = locales.OpeningBook()
		}
		return readerKey{
			opening:    a.bookWindow,
			status:     a.status,
			openingMsg: msg,
			spinner:    a.opening != "",
			failed:     a.failed,
			phone:      a.phone,
			compact:    a.compact(),
			chrome:     a.chromeShown(),
			top:        int32(a.barRoom()),
		}
	}
	top, bottom := a.barRoom(), a.footerRoom()
	if a.compact() && a.opts.Scroll {
		top, bottom = 0, 0
	}
	k := readerKey{
		aa:       a.aaOpen,
		aaMore:   a.aaMore,
		opts:     a.opts,
		uiSize:   a.uiSize,
		uiLead:   a.uiLeading,
		uiMargin: a.uiMargin,
		goals:    a.goalsOpen,
		remove:   a.removeOpen,
		removeAt: a.removeTitle,
		loaded:   a.layout != nil,
		loading:  a.loading,
		failed:   a.failed,
		status:   a.status,
		title:    a.book.Title,
		page:     a.page,
		label:    a.pageLabel(),
		left:     a.chapterPagesLeft(),
		hint:     a.selectionHint(),
		note:     a.transientStatus(),
		cover:    a.showCover,
		phone:    a.phone,
		compact:  a.compact(),
		scroll:   a.scrolling(),
		spread:   a.pagesOnSheet(),
		focus:    a.focusPage,
		selMenu:  a.selMenu,
		marked:   a.bookmarkedAt(),
		back:     a.nav.canBack(),
		forward:  a.nav.canForward(),
		chrome:   a.chromeShown(),
		head:     a.titleRoom(),
		top:      int32(top),
		bottom:   int32(bottom),
	}
	if a.st != nil && a.pan != nil {
		k.marks = len(a.st.BookmarksOf(a.pan.BookKey))
		k.notes = len(a.st.NotesOf(a.pan.BookKey))
	}
	if a.pan != nil {
		k.panel, k.panelOn, k.panelTitle = a.pan.Sidebar, a.pan.Showing(), a.pan.Title()
		k.panelSheet = a.panSheet
	}
	return k
}

// readingWindow is the reading window: the page with its tools at the top and
// its folio at the foot, or the paper of a book still opening.
func (a *app) readingWindow(t *ui.Theme) {
	// The window is made: the monitor's answer for this frame (see perfhud).
	a.builtNow = true
	a.built++
	a.hud.noteBuild(a.frameStart)
	if a.book == nil {
		if a.bookWindow {
			// A book window opens on the paper its book will be printed on,
			// rather than flashing the library while the file is parsed.
			a.openingView(t)
		}
		return
	}
	// The sheet is the window, and the chrome is the layer over it: the paper
	// reaches every edge and the bars and the panels float above it. Nothing
	// of the chrome takes room from the page, so putting the bars away or
	// opening a panel never reflows the book.
	a.reader(t)
	a.header(t)
	if a.compact() {
		// The phone's folio floats its figures over the paper instead of
		// keeping a band for them (see mobilePageLabels).
		a.mobilePageLabels(t)
	}
	a.panels()
}

// openingView is a book window before its book has arrived: the paper it will
// be printed on, and either a spinner or the reason it stayed empty. It keeps
// the reading bar's room for the system's buttons and drags the window, as the
// reader's own bar does, so a book that cannot be read can still be moved and
// closed.
func (a *app) openingView(t *ui.Theme) {
	bar := ui.Current().TitleBar().Get()
	// TODO(mygo 1.0): .Background(a.paperColor()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(a.paperColor())).Children(func() {
		// The bar of a book still opening: the room the system's buttons take,
		// and the drag that moves the window, over the paper the book will be
		// printed on.
		// TODO(mygo 1.0): .Height(a.barRoom()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(8 + bar.Right) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(a.barRoom()), s.Padding(0, 8+bar.Right, 0, 8+bar.Left)).DragWindow()
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(32), s.Gap(10)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.opening != "" {
				ui.Spinner().Style(s.Width(18), s.Height(18))
			}
			message := a.status
			if message == "" {
				message = locales.OpeningBook()
			}
			colour := t.TextMuted
			if a.opening == "" && a.status != "" {
				// The file could not be read: say so, and stay open for the
				// reader to close or try another book.
				colour = t.Danger
			}
			// TODO(mygo 1.0): .TextColor(colour) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(message).Style(s.TextColor(colour), s.TextAlign(s.Center), s.MaxWidth(320))
		})
	})
}

// keys installs the window's shortcuts. They are declared before the widgets
// that could take the same keys, so a focused text field still wins where the
// framework routes keys to it first.
func (a *app) keys() {
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyP, func() {
		// The performance monitor: the one switch a phone needs, where no
		// environment variable reaches (see perfhud.go).
		a.togglePerfHUD()
	})
	ui.Shortcut(ui.Cmd, ui.KeyB, func() {
		a.toggleSidebar()
		a.changed()
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.pan != nil && a.book != nil {
		ui.Shortcut(ui.Cmd, ui.KeyF, func() {
			a.pan.Show(appstate.SidebarSearch)
		})
		ui.Shortcut(ui.Cmd, ui.KeyT, func() {
			a.pan.Show(appstate.SidebarToc)
		})
	}
	// TODO(mygo 1.0): this handler changes a.aaOpen, a.libSearch, a.libQuery, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	ui.Shortcut(0, ui.KeyEscape, func() {
		switch {
		case a.bookWindow && a.book == nil:
			// A book window with no book yet has nothing to close but itself.
			a.leaveBook()
		case a.aaOpen:
			a.setOpen(&a.aaOpen, false)
		case a.showCover:
			a.dismissCover()
		case a.pan != nil && a.pan.Showing():
			a.pan.Show(appstate.SidebarNone)
		case len(a.selQuads) > 0:
			a.clearSelection()
		case a.libSearch:
			a.libSearch = false
			a.libQuery = ""
			a.libQuerySignal().Set("")
		case a.bookWindow || a.desk == nil:
			// Nothing left to close: the way back to the library. A book
			// window closes; the library window has nothing to leave.
			a.leaveBook()
		}
		a.changed()
	})
	ui.Shortcut(ui.Cmd, ui.KeyO, func() {
		a.chooseFile()
	})
	if a.book == nil {
		// The library's own search: ⌘F opens the field, as its row in the
		// source list does. A book window is not the library.
		// TODO(mygo 1.0): c.Shortcut is gone: use ui.Shortcut(mods, key, func() { … })
		if !a.bookWindow {
			ui.Shortcut(ui.Cmd, ui.KeyF, func() { a.libSearch = true; a.changed() })
		}
		return
	}
	ui.Shortcut(ui.Cmd, ui.KeyD, func() {
		a.toggleBookmark()
	})
	ui.Shortcut(ui.Cmd, ui.KeyC, func() {
		// The selection stays after a copy, as in every other reader.
		a.copySelection()
	})
	// The recent jumps are the folio's chevrons, with the brackets a reader
	// already uses to go back and forward elsewhere.
	ui.Shortcut(ui.Cmd, ui.KeyBracketLeft, func() {
		a.navBack()
	})
	ui.Shortcut(ui.Cmd, ui.KeyBracketRight, func() {
		a.navForward()
	})
	ui.Shortcut(0, ui.KeyLeft, func() { a.turn(-1) })
	ui.Shortcut(0, ui.KeyPageUp, func() { a.turn(-1) })
	ui.Shortcut(0, ui.KeyRight, func() { a.turn(1) })
	ui.Shortcut(0, ui.KeyPageDown, func() { a.turn(1) })
	ui.Shortcut(0, ui.KeySpace, func() { a.turn(1) })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.scrolling() {
		// A column moves by lines with the arrows, by a screen with the page
		// keys, and to its ends with Home and End; a turn is a screenful.
		ui.Shortcut(0, ui.KeyDown, func() {
			a.scrollLines(3)
		})
		ui.Shortcut(0, ui.KeyUp, func() {
			a.scrollLines(-3)
		})
		ui.Shortcut(0, ui.KeyHome, func() {
			a.scrollTo(0)
		})
		ui.Shortcut(0, ui.KeyEnd, func() {
			a.scrollTo(a.maxScroll())
		})
	} else {
		ui.Shortcut(0, ui.KeyHome, func() {
			a.gotoPage(0)
		})
		ui.Shortcut(0, ui.KeyEnd, func() {
			if a.layout != nil {
				a.gotoPage(a.layout.PageCount() - 1)
			}
		})
	}
	ui.Shortcut(ui.Cmd, ui.KeyMinus, func() { a.changeFont(-1) })
	ui.Shortcut(0, ui.KeyMinus, func() { a.changeFont(-1) })
	// The larger size is the equal key, which most layouts type "+" with:
	// Shift, and on some desktops Cmd as well, are the same command.
	ui.Shortcut(ui.Cmd, ui.KeyEqual, func() { a.changeFont(1) })
	ui.Shortcut(ui.Shift|ui.Cmd, ui.KeyEqual, func() { a.changeFont(1) })
	ui.Shortcut(0, ui.KeyEqual, func() { a.changeFont(1) })
	ui.Shortcut(ui.Shift, ui.KeyEqual, func() { a.changeFont(1) })
}

// syncMenu keeps the menu bar's state in step with the window the reader is
// looking at. One bar serves every window, so a window that is not focused
// leaves it alone: the focused window's own frame keeps the copy command and
// the reading mode in step. It costs nothing when no menu was installed, as on
// Linux and Windows.
func (a *app) syncMenu() {
	copyItem, noteItem, scrollItem := a.menuCopy, a.menuAddNote, a.menuScroll
	// The items live on the desk when several windows share one bar: whichever
	// window installed it, the focused window writes to the same items.
	if a.desk != nil {
		copyItem, noteItem, scrollItem = a.desk.menuCopy, a.desk.menuAddNote, a.desk.menuScroll
	}
	if copyItem == nil {
		return
	}
	if a.win != nil && !a.win.IsFocused() {
		return
	}
	on := len(a.selQuads) > 0
	changed := false
	if a.desk != nil {
		if on != a.desk.menuCopyOn {
			a.desk.menuCopyOn = on
			changed = true
		}
	} else if on != a.menuCopyOn {
		a.menuCopyOn = on
		changed = true
	}
	if changed {
		copyItem.SetEnabled(on)
		if noteItem != nil {
			noteItem.SetEnabled(on)
		}
	}
	if scrollItem != nil && scrollItem.IsChecked() != a.opts.Scroll {
		scrollItem.SetChecked(a.opts.Scroll)
	}
}

// barHeight is the room the reading bar takes at the head of a book window: its
// own header, or the system's title bar where that one is taller, so the page
// never comes under the window's own buttons. The bar floats over the sheet, so
// the page's band and the panels under it are measured from here.
func barHeight() float32 { return max(headerHeight, ui.Current().TitleBar().Get().Height) }

// header is the reader's bar: the panels and the way back at the left, the
// book's name in the middle, and the display settings at the right, as Books
// lays it out. It has no fill of its own — the paper shows through it.
//
// It is a layer over the page and not a row of it: it takes no room from the
// sheet, it goes away while the reader moves down the column, and the pointer
// where it is brings it back.
//
// In a window with a hidden title bar this bar is the title bar: it leaves the
// system's window buttons their room — traffic lights at the left on macOS,
// caption buttons at the right on Windows, either side on Linux — and drags the
// window, as Books' toolbar does.
func (a *app) header(t *ui.Theme) {
	c := ui.Current()
	if a.compact() {
		a.mobileHeader(t)
		return
	}
	bar := c.TitleBar().Get()
	pal := a.chrome
	// TODO(mygo 1.0): .Height(barHeight()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(8 + bar.Right) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	row := ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(barHeight()), s.Padding(0, 8+bar.Right, 0, 8+bar.Left), s.Align(s.Center)).DragWindow().
		Ref(&a.headBar)
	// The pointer where the bar goes brings it back: the reader reaches for
	// it without knowing a key for it.
	row.OnHover(func(in bool) {
		if in {
			a.chromeAway = false
		}
	})
	row.Style(s.Pose(chromePose(a.chromeTarget())), s.Opacity(chromeOpacity(a.chromeTarget())))
	row.Children(func() {
		a.toolbarCluster(func() {
			a.panelButton(appstate.SidebarToc, icons.ListBullet, locales.PanelContents(), locales.PanelContentsTip())
			a.panelButton(appstate.SidebarBookmarks, icons.BookMarkSquare, locales.PanelBookmarks(), locales.PanelBookmarksTip())
			a.panelButton(appstate.SidebarNotes, icons.NoteCard, locales.PanelNotes(), locales.PanelNotesTip())
		}).Ref(&a.headLeft)

		// The book's name is centred in the window itself, as Books sets
		// it, but only in the room the controls at either end leave it: a
		// long name is cut short of them rather than running under them,
		// and shows whole on its tooltip.
		place := a.titleRoom()
		// TODO(mygo 1.0): .Padding(place.right) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		name := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Padding(0, place.right, 0, place.left), s.Align(s.Center), s.Justify(s.Center)).PassThrough(true)
		name.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if place.w >= titleMinWidth {
				// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .MaxWidth(place.w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.book.Title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.TextMuted), s.SingleLine(true), s.Ellipsis("…"), s.MaxWidth(place.w)).Tooltip(a.book.Title)
			}
		})
		ui.Spacer()

		// Everything right of the name, measured as one: the message about a
		// book that failed to lay out stands in front of the controls, so the
		// name must keep clear of it too.
		end := ui.Row().Style(s.Align(s.Center)).Ref(&a.headRight)
		end.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.failed && a.status != "" {
				// TODO(mygo 1.0): .TextColor(t.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.status).Style(s.FontSize(11), s.TextColor(t.Danger), s.SingleLine(true), s.MaxWidth(180), s.Padding(0, 6, 0, 0))
			}
			a.toolbarCluster(func() {
				a.toolbarButton(icons.Share, locales.Share(), locales.Share(), nil)
				var aa ui.Element
				aa = a.toolbarTextButton("Aa", "Aa", locales.ThemesSettings())
				// TODO(mygo 1.0): this handler changes a.aaOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				aa.OnClick(func() {
					a.setOpen(&a.aaOpen, !a.aaOpen)
					a.syncSettingsFields()
				})
				a.settingsPanel(aa)
				a.toolbarButton(icons.Search, locales.Search(), locales.SearchTip(), func() {
					a.togglePanel(appstate.SidebarSearch)
				})
			})
			ui.Box().Style(s.Width(13))
			// The ribbon: bookmarks the page, and fills with the accent when the
			// page is bookmarked already, so one control turns the mark on and off
			// as Books' own does.
			on := a.bookmarkedAt()
			label, tip := locales.AddBookmark(), locales.AddBookmarkTip()
			fill, ink := pal.Toolbar, pal.OnToolbar
			if on {
				label, tip = locales.RemoveBookmark(), locales.RemoveBookmarkTip()
				fill, ink = pal.Accent, pal.OnAccent
			}
			// TODO(mygo 1.0): .Background(reader.UIColor(fill)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			b := ui.Box().Style(s.Width(27), s.Height(27), s.Radius(13.5), s.Align(s.Center), s.Justify(s.Center), s.Background(reader.UIColor(fill)), s.Cursor(s.CursorPointer)).
				Label(label).Tooltip(tip).OnClick(a.toggleBookmark)
			b.Children(func() {
				// TODO(mygo 1.0): .TextColor(reader.UIColor(ink)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(icons.Bookmark).Style(s.Width(15), s.Height(15), s.TextColor(reader.UIColor(ink)))
			})
		})
	})
}

// titlePlace is where the reading bar puts the book's name: its width, and the
// insets from the bar's ends of the box that centres it.
type titlePlace struct {
	w, left, right float32
}

// titleRoom measures where the name goes: the room the two groups of controls
// leave it, no more than titleMaxWidth, centred in the window while that keeps
// it clear of them, as Books centres it, and centred between them when the
// window is too narrow for both. The groups are the committed frame's, so a
// frame that measures a place other than the one it drew asks for the frame
// that draws it; the first frame of a window knows neither and leaves the name
// its full width until the second.
func (a *app) titleRoom() titlePlace {
	place := titlePlace{w: titleMaxWidth}
	bar, left, right := a.mHeadBar, a.mHeadLeft, a.mHeadRight
	if bar.W > 0 && left.W > 0 && right.W > 0 {
		centre := bar.X + bar.W/2
		from, to := left.X+left.W+titleGap/2, right.X-titleGap/2
		place.w = max(0, min(place.w, to-from))
		if half := place.w / 2; centre-half < from || centre+half > to {
			// Too narrow for both: the name centres between the controls, in
			// the room it has, rather than in the window.
			place.left, place.right = max(0, from-bar.X), max(0, bar.X+bar.W-to)
		}
	}
	// Whole DIPs, so that a subpixel difference between two frames cannot
	// keep asking for frames that change nothing.
	place = titlePlace{float32(int(place.w)), float32(int(place.left)), float32(int(place.right))}
	if place != a.headPlace {
		a.headPlace = place
		a.invalidate()
	}
	return place
}

// panels floats the open reading panel over the page at the left, in a card
// inset from the page's edges, as Books floats its table of contents. It is
// absolute in the window, under the bar and clear of it, so the page keeps
// every DIP of its measure while the panel is open: opening one never reflows
// the book.
func (a *app) panels() {
	if a.pan == nil {
		return
	}
	if a.phone {
		// A finger needs a bigger row than a pointer does, whether the panel is
		// the desk's card or the phone's sheet.
		a.pan.Toc.Touch = true
		a.pan.Bookmarks.Touch = true
		a.pan.Notes.Touch = true
		a.pan.Search.Touch = true
	}
	if !a.pan.Showing() {
		// The sheet's state is the panel's: a panel closed from the toolbar (or
		// by a jump) puts the next opening back at the bottom edge.
		a.panSheet, a.panSheetSide = false, ""
		return
	}
	if a.compact() {
		// A phone floats the panel as a sheet from the bottom edge, full width
		// and as tall as a thumb can drag it, with its name and a way to close it
		// above the list (see mobileSheet). The page keeps its measure either way.
		//
		// The sheet is opened by choosing a panel, not by rebuilding it: a sheet
		// the reader closed clears panSheet, and setting it back here on the next
		// frame would open what they just put away.
		if a.panSheetSide != a.pan.Sidebar {
			a.panSheetSide = a.pan.Sidebar
			a.setOpen(&a.panSheet, true)
		}
		a.mobileSheet(&a.panSheet, a.pan.Title(), []float32{0.55, 0.9}, func() {
			a.pan.View()
		})
		if !a.panSheet {
			a.pan.Show(appstate.SidebarNone)
			a.panSheetSide = ""
		}
		return
	}
	pal := a.chrome
	// The desk floats the panel over the page in a card at the left, clear of
	// the bar at the head and inset from the window's edges: opening one never
	// reflows the book.
	top := a.barRoom() + panelTop
	card := ui.Box().Style(s.Position(s.Absolute), s.Left(panelMargin), s.Top(top), s.Bottom(panelMargin), s.Width(panelWidth), s.Radius(14), s.Background(reader.UIColor(pal.Popover)), s.BorderWidth(1), s.BorderColor(reader.UIColor(pal.Line)), s.Overflow(s.Clip), s.Shadow(s.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: s.RGBA(0, 0, 0, 0.24)})).Label(a.pan.Title())
	card.Children(func() {
		a.pan.View()
	})
}

// toolbarCluster is the capsule that groups the title bar's glyphs, as Books
// draws it: a soft pill one step below the paper, with no divisions inside.
func (a *app) toolbarCluster(build func()) ui.Element {
	// TODO(mygo 1.0): .Background(reader.UIColor(a.chrome.Toolbar)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(s.Height(toolbarHeight), s.Radius(toolbarHeight/2), s.Padding(0, 1), s.Background(reader.UIColor(a.chrome.Toolbar)), s.Align(s.Center)).
		Children(build)
}

// toolbarButton is one glyph cell inside a cluster: 16 DIPs of ink with a soft
// wash under the pointer.
func (a *app) toolbarButton(icon *ui.SVG, label, tip string, onClick func()) ui.Element {
	pal := a.chrome
	b := ui.Box().Style(s.Width(toolbarCell), s.Height(toolbarHeight-2), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(reader.UIColor(pal.Hover)))).Label(label).KeepFocus().Tooltip(tip)
	if onClick != nil {
		b.OnClick(onClick)
	}
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(reader.UIColor(pal.OnToolbar)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(reader.UIColor(pal.OnToolbar)))
	})
	return b
}

// panelButton is one of the three panel controls at the head of the reading
// bar: a glyph that floats its panel over the page, and closes it again when
// the panel is already the open one. The chosen cell keeps a wash, so the panel
// on screen is the one that reads as pressed.
func (a *app) panelButton(side string, icon *ui.SVG, label, tip string) {
	b := a.toolbarButton(icon, label, tip, nil)
	b.OnClick(func() { a.togglePanel(side) })
	if a.pan != nil && a.pan.Sidebar == side {
		b.Style(s.Background(reader.UIColor(a.chrome.Pressed)))
	}
}

// toolbarTextButton is toolbarButton for a control that is its own label, as
// Books writes the display settings.
func (a *app) toolbarTextButton(text, label, tip string) ui.Element {
	pal := a.chrome
	b := ui.Box().Style(s.Width(toolbarCell), s.Height(toolbarHeight-2), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(reader.UIColor(pal.Hover)))).Label(label).KeepFocus().Tooltip(tip)
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(reader.UIColor(pal.OnToolbar)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(reader.UIColor(pal.OnToolbar)))
	})
	return b
}

// library is the window with nothing open: the source list at the left and the
// home page at the right, as Books' own library has it.
func (a *app) library(t *ui.Theme) {
	a.builtNow = true
	a.built++
	a.hud.noteBuild(a.frameStart)
	c := ui.Current()
	if a.compact() {
		// The phone's library has not moved over to signals yet: it is made
		// again whenever the app says something changed, as the immediate-mode
		// view was (see changed).
		ui.DynamicOn(a.look.Get, func(uint64) { a.mobileLibrary(t) })
		return
	}
	w := c.Size().Get().Width
	m := homeMetricsFor(w, !a.libSideOff)
	// TODO(mygo 1.0): .Background(t.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(t.Background)).Children(func() {
		if !a.libSideOff {
			a.sourceList(t, m.side)
		}
		a.home(t, m)
	})
}

// sourceList is the library's sidebar: the search and the way in, then the
// library's own filters under a heading, then the collections, with the reader
// at the foot. It is a Mac source list: rows on a 26 DIP pitch, the chosen one
// filled with ink, and headings in the small muted type Books uses.
func (a *app) sourceList(t *ui.Theme, width float32) {
	c := ui.Current()
	pal := a.chrome
	ui.Column().Style(s.Width(width), s.Height(s.Fill), s.Padding(0, 0, 16, 0), s.Background(reader.UIColor(pal.Side))).Children(func() {
		// The head of the source list is the window's: the traffic lights sit
		// over it, and the strip drags the window.
		ui.Box().Style(s.Width(s.Fill), s.Height(func() float32 {
			top := float32(librarySideTop)
			if bar := c.TitleBar().Get(); bar.Height > top {
				top = bar.Height
			}
			return top
		})).DragWindow()
		ui.Show(follow(a, func() bool { return a.libSearch }), func() {
			ui.Row().Style(s.Padding(0, 8, 2, 8)).Children(func() {
				query := a.libQuerySignal()
				field := ui.SearchField(query)
				field.OnFocus(func(on bool) {
					if on {
						a.focusPage = false
					}
				})
				field.OnChange(func() { a.libQuery = query.Get(); a.changed() })
				field.OnSubmit(func() { field.Focus() })
				field.Placeholder(locales.LibrarySearchPlaceholder()).Label(locales.LibrarySearchLabel())
				field.AutoFocus()
				field.Style(s.Width(s.Fill))
			})
		})
		// A row is chosen by what the library shows: the filter, and for the
		// search, whether its field is open.
		filter := func(n int) func() bool {
			return follow(a, func() bool { return a.libFilter == n && !a.libSearch })
		}
		a.sourceRow(t, width, icons.Search, locales.Search(), follow(a, func() bool { return a.libSearch }), func() {
			a.libSearch = !a.libSearch
			if !a.libSearch {
				a.libQuery = ""
				a.libQuerySignal().Set("")
			}
			a.changed()
		})
		a.sourceRow(t, width, icons.House, locales.SidebarHome(), filter(0), func() {
			a.libFilter, a.libSearch = 0, false
			a.changed()
		})
		a.sourceRow(t, width, icons.Folder, locales.SidebarShelfFolder(), nil, func() { a.chooseDir() })
		a.sourceRow(t, width, icons.FilePlus, locales.MenuOpen(), nil, func() { a.chooseFile() })

		a.sourceHeading(t, locales.SidebarLibraryHeading())
		a.sourceRow(t, width, icons.Grid, locales.SidebarAll(), filter(3), func() { a.libFilter = 3; a.changed() })
		a.sourceRow(t, width, icons.Half, locales.SidebarReading(), filter(1), func() { a.libFilter = 1; a.changed() })
		a.sourceRow(t, width, icons.Check, locales.SidebarFinished(), filter(2), func() { a.libFilter = 2; a.changed() })

		a.sourceHeading(t, locales.SidebarCollections())
		a.sourceRow(t, width, icons.Book, locales.SidebarMyBooks(), nil, func() {
			a.libFilter, a.libSearch = 0, false
			a.changed()
		})
		a.sourceRow(t, width, icons.Clock, locales.SidebarRecent(), nil, func() {
			a.libFilter, a.sortByTitle = 0, false
			a.changed()
		})
		a.sourceRow(t, width, icons.Plus, locales.SidebarNewCollection(), nil, func() {
			a.libFilter, a.libSearch = 0, false
			a.changed()
		})

		a.sourceHeading(t, locales.SidebarSources())
		for _, id := range knownSourceIDs {
			id := id
			a.sourceRow(t, width, sourceSheetIcon(id), sourceName(a, id), nil, func() {
				if a.find == nil {
					a.find = &sourceSheet{}
				}
				a.find.openSheet(id)
				a.changed()
			})
		}

		ui.Spacer()
		a.accountRow(t)
	})
}

// sourceRow is one row of the source list: an icon and a name, filled with the
// ink colour while it is the chosen one, as Books marks the shelf being shown.
// The row is 24 DIPs tall inside a 26 DIP pitch, so the pill reads as a Mac
// sidebar's rather than as a full-width band. chosen is a binding: a row
// chosen by what the library shows follows the filter.
func (a *app) sourceRow(t *ui.Theme, width float32, icon *ui.SVG, label string, chosen func() bool, onClick func()) {
	pal := a.chrome
	chosenNow := func() bool { return chosen != nil && chosen() }
	// A chosen row is filled with ink on light paper and with a lighter grey
	// at night, as a Mac source list does it either way.
	ink := follow(a, func() s.Color {
		if !chosenNow() {
			return t.Text
		}
		if pal.Theme.Dark() {
			return reader.UIColor(pal.Text)
		}
		return reader.UIColor(pal.OnAccent)
	})
	fill := follow(a, func() s.Color {
		switch {
		case !chosenNow():
			return s.Transparent
		case pal.Theme.Dark():
			return reader.UIColor(pal.Pressed)
		}
		return reader.UIColor(pal.Text)
	})
	row := ui.Row().Style(s.Width(width-16), s.Height(libraryRowHeight), s.Margin(1, 8), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Background(fill), s.Hover(s.Background(t.SurfaceHover))).Label(label)
	if onClick != nil {
		row.OnClick(onClick)
	}
	row.Children(func() {
		// The icon is centred in a 30 DIP column, so every label starts at the
		// same place and the glyphs line up under one another.
		ui.Box().Style(s.Width(30), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icon).Style(s.Width(15), s.Height(15), s.TextColor(ink))
		})
		ui.Text(label).Style(s.FontSize(13), s.TextColor(ink), s.SingleLine(true), s.Grow(1))
	})
}

// sourceHeading is a heading of the source list: small, muted, and set apart
// from the rows above it.
func (a *app) sourceHeading(t *ui.Theme, text string) {
	ui.Row().Style(s.Padding(12, 14, 6, 14)).Children(func() {
		// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(t.TextMuted), s.SingleLine(true))
	})
}

// accountRow is the foot of the sidebar: who is reading, as Books shows the
// account.
func (a *app) accountRow(t *ui.Theme) {
	pal := a.chrome
	ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 16, 0, 16), s.Gap(4), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		// TODO(mygo 1.0): .Background(reader.UIColor(pal.Muted)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		avatar := ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.Align(s.Center), s.Justify(s.Center), s.Background(reader.UIColor(pal.Muted)))
		avatar.Children(func() {
			// TODO(mygo 1.0): .TextColor(reader.UIColor(pal.Side)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icons.Person).Style(s.Width(13), s.Height(13), s.TextColor(reader.UIColor(pal.Side)))
		})
		// TODO(mygo 1.0): .TextColor(t.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.LocalReader()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(t.Text), s.SingleLine(true), s.Grow(1))
	})
}

// home is the shelf: the reading goals ring at the top right, the serif title,
// then the bands of covers — what is being read and the whole library — and the
// reading goals card under them, as Books' own home page has it.
func (a *app) home(t *ui.Theme, m homeMetrics) {
	ui.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(t.Background)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 40, 0)).Children(func() {
			a.homeBar(t)
			ui.Column().Style(s.Width(s.Fill), s.Padding(6, m.padding, 0, m.padding)).Children(func() {
				ui.Text(follow(a, a.homeTitle)).Style(s.Font(serifHead), s.FontSize(26), s.FontWeight(700), s.TextColor(t.Text))
				ui.Show(follow(a, func() bool { return a.book == nil && a.failed && a.status != "" }), func() {
					ui.Text(follow(a, func() string { return a.status })).Style(s.FontSize(12), s.TextColor(t.Danger), s.MaxWidth(600), s.Padding(6, 0, 0, 0))
				})
			})
			ui.Show(follow(a, a.shelfEmpty), func() {
				a.homeEmpty(t, m)
			}, func() {
				a.homeShelves(t, m)
			})
		})
	})
}

// shelfEmpty reports whether the shelf has nothing to show: no library at all,
// or one the filter leaves empty.
func (a *app) shelfEmpty() bool {
	return a.pan == nil || a.pan.Library == nil || len(a.shelf()) == 0
}

// homeShelves is the shelf under the title: the books being read, then the
// whole library, then the reading goals, as Books' home page has them.
func (a *app) homeShelves(t *ui.Theme, m homeMetrics) {
	reading := follow(a, a.inProgressShelf)
	ui.Show(follow(a, func() bool { return a.libFilter == 0 && len(a.inProgressShelf()) > 0 }), func() {
		a.shelfBand(t, m, 0, func() float32 { return m.firstGap },
			follow(a, locales.ContinueReading),
			follow(a, func() string { return locales.BooksInProgress(len(a.inProgressShelf())) }),
			reading)
	})
	// The band under the one above it: the gap between bands when there are
	// two, the first band's gap when there is one.
	top := func() float32 {
		if a.libFilter == 0 && len(a.inProgressShelf()) > 0 {
			return m.bandGap
		}
		return m.firstGap
	}
	a.shelfBand(t, m, 1, top, follow(a, locales.AllBooks), follow(a, a.libraryLine), follow(a, a.shelf))
	ui.Show(follow(a, func() bool { return a.libFilter == 0 }), func() {
		a.goalsSection(t, m)
	})
}

// inProgressShelf is the books started and not finished, newest first: the top
// band of the home page.
func (a *app) inProgressShelf() []library.Entry {
	return a.byLastRead(a.inProgress(a.shelf()))
}

// homeBar is the strip above the title: the week's reading ring at the right,
// where Books floats it over the content. With the source list hidden this is
// the library's only title bar, so the empty stretch beside the ring drags the
// window, and the ring keeps clear of the window buttons when the desktop puts
// them at the right.
func (a *app) homeBar(t *ui.Theme) {
	c := ui.Current()
	bar := c.TitleBar().Get()
	// TODO(mygo 1.0): .Padding(12 + bar.Right) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.Height(homeTopHeight), s.Align(s.Center), s.Padding(8, 12+bar.Right, 0, 0)).DragWindow().Children(func() {
		ui.Spacer()
		a.weekRing(t)
	})
}

// weekRing is the small ring at the top right: the days read this week over the
// week's goal, as Books counts a reading streak.
func (a *app) weekRing(t *ui.Theme) {
	st := a.readingStats(a.clock())
	track := t.Accent.Alpha(0.22)
	ring := ui.Box().Style(s.Width(28), s.Height(28)).Label(locales.WeekRing()).
		Tooltip(locales.WeekRingTip(st.DaysThisWeek, st.WeekGoal)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			drawRing(p, r, st.weekProgress(), t.Accent, track, 3)
		})
	ring.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(t.Accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("%d", st.DaysThisWeek).Style(s.FontSize(10), s.FontWeight(600), s.TextColor(t.Accent))
			// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("%d", st.WeekGoal).Style(s.FontSize(8), s.TextColor(t.TextMuted))
		})
	})
}

// homeTitle is the heading of the page: the filter being shown, as Books names
// each of its views.
func (a *app) homeTitle() string {
	switch a.libFilter {
	case 1:
		return locales.SidebarReading()
	case 2:
		return locales.SidebarFinished()
	case 3:
		return locales.SidebarAll()
	}
	return locales.SidebarHome()
}

// homeEmpty is the shelf with nothing on it: what to do, and how.
func (a *app) homeEmpty(t *ui.Theme, m homeMetrics) {
	// TODO(mygo 1.0): .Padding(m.padding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Padding(60, m.padding, 30, m.padding), s.Gap(10), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icons.BookOpen).Style(s.Width(40), s.Height(40), s.TextColor(t.TextMuted))
		ui.Text(locales.HomeEmptyTitle()).Style(s.FontSize(15), s.FontWeight(600))
		// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(locales.HomeEmptyHint()).
			Style(s.FontSize(12), s.TextColor(t.TextMuted), s.TextAlign(s.Center))
		ui.Row().Style(s.Gap(8), s.Padding(6, 0, 0, 0)).Children(func() {
			ui.Button(locales.MenuOpen()).OnClick(func() {
				a.chooseFile()
			})
			ui.Button(locales.ChooseFolder()).OnClick(func() {
				a.chooseDir()
			})
		})
	})
}

// shelfBand is one band of the library: its name and a chevron, a caption, and
// a row of covers that scrolls sideways. Books writes the count into the caption
// and leaves the covers to speak.
func (a *app) shelfBand(t *ui.Theme, m homeMetrics, row int, top func() float32, title, caption func() string, entries func() []library.Entry) {
	ui.Show(follow(a, func() bool { return len(entries()) > 0 }), func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingTop(func() float32 { return top() })).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, m.padding, 0, m.padding)).Children(func() {
				head := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4))
				head.Children(func() {
					group := ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(title())
					group.OnClick(func() { a.libFilter = bandFilter(row); a.changed() })
					group.Children(func() {
						ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(t.Text))
						ui.Icon(icons.ChevronRight).Style(s.Width(12), s.Height(12), s.TextColor(t.TextMuted))
					})
					ui.Spacer()
					// The order is a small control that appears with the pointer, so
					// the band keeps Books' clean line otherwise. A phone has no
					// pointer to rest on it: the library's own row carries the order
					// there.
					widgets.GlyphButton(icons.Sort, locales.Sort(), locales.SortTip()).OnClick(func() {
						a.sortByTitle = !a.sortByTitle
						a.changed()
					})
				})
				ui.Show(follow(a, func() bool { return caption() != "" }), func() {
					ui.Text(caption).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.SingleLine(true))
				})
			})
			if a.shelfScroll[row] == nil {
				a.shelfScroll[row] = ui.NewScrollState()
			}
			ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Padding(m.coverH*0.088, 0, 0, m.padding), s.Gap(m.coverGap)).TrackScroll(a.shelfScroll[row]).
				Children(func() {
					ui.For(entries, func(e library.Entry) string { return e.Path }, func(e library.Entry) {
						a.bookCover(t, m, e)
					})
				})
		})
	})
}

// bandFilter is the filter a band's chevron goes to: the books being read for
// the first band, the whole library for all-books.
func bandFilter(row int) int {
	if row == 0 {
		return 1
	}
	return 3
}

// bookCover is one book on the shelf: the cover alone, as Books shows it, with
// the progress of a part-read book as a thin line on its edge.
func (a *app) bookCover(t *ui.Theme, m homeMetrics, e library.Entry) {
	board := ui.Box().Style(s.Width(m.coverW), s.Height(m.coverH), s.Radius(3), s.Background(t.Surface), s.Overflow(s.Clip), s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 7, Spread: 0, Color: s.RGBA(0, 0, 0, 0.16)}), s.Cursor(s.CursorPointer)).Label(e.Title)
	board.OnClick(func() { a.openPath(e.Path) })
	// The control that takes the book off the shelf shows with the pointer, as a
	// list row's does: removing a book is not what a click on a cover is for. A
	// phone has no pointer, so there the way in is a long press.
	board.OnHover(func(in bool) {
		switch {
		case in && a.coverHover != e.Path:
			a.coverHover = e.Path
			a.changed()
		case !in && a.coverHover == e.Path:
			a.coverHover = ""
			a.changed()
		}
	})
	// The secondary button offers the same removal, so the control that shows
	// with the pointer is a shortcut rather than the only way in.
	board.ContextMenu(func(m *ui.Menu) {
		m.Item(locales.ShelfRemove()).OnClick(func() {
			a.askRemoveBook(e)
		})
	})
	ui.Show(follow(a, func() bool { return a.coverBitmap(e) != nil }), func() {
		board.Children(func() {
			ui.Image(follow(a, func() ui.ImageSource {
				if b := a.coverBitmap(e); b != nil {
					return b
				}
				return nil
			})).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	}, func() {
		board.Style(s.BorderWidth(1), s.BorderColor(t.Border), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icons.Book).Style(s.Width(22), s.Height(22), s.TextColor(t.TextMuted))
		})
	})
	ui.Show(follow(a, func() bool { return a.coverHover == e.Path }), func() {
		board.Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Top(4), s.Right(4), s.Radius(6), s.Background(t.Background.Alpha(0.9))).Children(func() {
				widgets.IconButton(icons.Trash, locales.ShelfRemove(), locales.ShelfRemoveTip(e.Title)).OnClick(func() {
					a.askRemoveBook(e)
				})
			})
		})
	})
	// A finger held on a cover asks the same question the pointer's control
	// does, as a sheet from the bottom edge rather than a menu: there is one
	// answer to give.
	board.OnLongPress(func() { a.askRemoveBook(e) })
	ui.Show(follow(a, func() bool {
		read := a.readProgress(e)
		return read > 0 && read < 1
	}), func() {
		board.Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(2), s.Background(t.Accent)).Label(locales.ProgressLabel(e.Title))
		})
	})
}

// askRemoveBook raises the question that comes before a book leaves the shelf.
// The question names the book, because what leaves with it — the reading
// position, the bookmarks and the notes — does not come back by opening the
// file again.
func (a *app) askRemoveBook(e library.Entry) {
	a.removePath, a.removeTitle = e.Path, e.Title
	a.setOpen(&a.removeOpen, true)
}

// removeBook takes a book off the shelf and says so on the home page. The file
// itself is left where it is: see appstate.RemoveBook.
func (a *app) removeBook(path, title string) {
	if a.pan == nil || !a.pan.RemoveBook(path) {
		return
	}
	a.notify(locales.ShelfRemoved(title))
	if a.desk != nil {
		// The book leaves every shelf, not just the one it was removed from.
		a.desk.refreshShelves(a)
	}
}

// removeDialog is the question askRemoveBook raised. It is an overlay over the
// whole window, and it is built whether or not a book is open: the shelf is
// where a book can be taken off, and a book being read is not on it.
func (a *app) removeDialog(t *ui.Theme) {
	println("removeDialog open=", a.removeOpen)
	if !a.removeOpen {
		return
	}
	title, path := a.removeTitle, a.removePath
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.compact() {
		// A phone asks from the bottom edge, as the system asks: what leaves with
		// the book, one destructive answer and a way back, all a thumb's size.
		a.mobileSheet(&a.removeOpen, locales.ShelfRemove(), []float32{0.5}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(4, 16, 16, 16), s.Gap(10)).Children(func() {
				// TODO(mygo 1.0): .TextColor(t.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.ShelfRemoveTitle(title)).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(t.Text))
				// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.ShelfRemoveHint()).Style(s.FontSize(12), s.TextColor(t.TextMuted))
				// TODO(mygo 1.0): .Background(t.Danger.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Width(s.Fill), s.Height(48), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Background(t.Danger.Alpha(0.14)), s.Cursor(s.CursorPointer)).
					Label(locales.ShelfRemoveConfirm()).
					OnClick(func() {
						a.setOpen(&a.removeOpen, false)
						a.removeBook(path, title)
					}).Children(func() {
					// TODO(mygo 1.0): .TextColor(t.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(locales.ShelfRemoveConfirm()).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(t.Danger))
				})
				// TODO(mygo 1.0): .Background(t.SurfaceHover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Width(s.Fill), s.Height(48), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Background(t.SurfaceHover), s.Cursor(s.CursorPointer)).
					Label(locales.Cancel()).
					OnClick(func() { a.setOpen(&a.removeOpen, false) }).Children(func() {
					// TODO(mygo 1.0): .TextColor(t.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(locales.Cancel()).Style(s.FontSize(15), s.TextColor(t.Text))
				})
			})
		})
		if !a.removeOpen {
			a.removePath, a.removeTitle = "", ""
		}
		return
	}
	ui.Dialog(boolFieldSignal(&a.removeOpen), func(panel ui.Element) {
		panel.ObserveInput(a.watchPress).Children(func() {
			// TODO(mygo 1.0): .TextColor(t.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.ShelfRemoveTitle(title)).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(t.Text))
			// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.ShelfRemoveHint()).Style(s.FontSize(12), s.TextColor(t.TextMuted))
			ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Padding(6, 0, 0, 0)).Children(func() {
				ui.Button(locales.Cancel()).OnClick(func() {
					a.setOpen(&a.removeOpen, false)
				})
				ui.Button(locales.ShelfRemoveConfirm()).OnClick(func() {
					a.setOpen(&a.removeOpen, false)
					a.removeBook(a.removePath, title)
				})
			})
		})
	})
	if !a.removeOpen {
		a.removePath, a.removeTitle = "", ""
	}
}

// goalsSection is the foot of the home page: how the year is going, in the large
// ring Books draws, with the week and the streak beside it.
func (a *app) goalsSection(t *ui.Theme, m homeMetrics) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(m.goalsGap, m.padding, 0, m.padding)).Children(func() {
		ui.Text(locales.GoalsTitle()).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(t.Text))
		ui.Text(locales.GoalsHint()).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.SingleLine(true))
		a.goalCard(t, m)
	})
}

// goalCard is the white card under the heading: the year's ring in the middle,
// the record beside it, and the two controls Books floats at its top right.
// The figures follow the app's state, so a book finished on another screen
// moves them without the window being made again.
func (a *app) goalCard(t *ui.Theme, m homeMetrics) {
	c := ui.Current()
	st := func() readingStats { return a.readingStats(a.clock()) }
	ui.Column().Style(s.Width(s.Fill), s.Padding(20, 0, 0, 0)).Children(func() {
		card := ui.Box().Style(s.Width(s.Fill), s.Radius(10), s.Background(t.Surface), s.BorderWidth(1), s.BorderColor(t.Border.Alpha(0.45)), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: s.RGBA(0, 0, 0, 0.08)}), s.Padding(28, 24, 24, 24))
		card.Children(func() {
			ui.Row().Style(s.Position(s.Absolute), s.Top(10), s.Right(12), s.Gap(2)).Children(func() {
				gear := widgets.GlyphButton(icons.Sliders, locales.GoalsSettings(), locales.GoalsSettingsTip()).OnClick(func() {
					a.setOpen(&a.goalsOpen, !a.goalsOpen)
					a.changed()
				})
				a.goalsPanel(gear)
				widgets.GlyphButton(icons.Share, locales.ShareRecord(), locales.ShareRecordTip()).OnClick(func() {
					a.shareStats(st())
				})
			})
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ring := ui.Box().Style(s.Width(m.ring), s.Height(m.ring)).Label(locales.YearGoalLabel()).
					Draw(func(p *ui.Painter, r ui.Rect) {
						drawRing(p, r, st().yearProgress(), t.Accent, t.SurfaceHover, 9)
					})
				// A Draw does not follow what it reads: the ring is painted
				// again when the year's figure moves (see the 1.0 notes).
				ui.Effect(func() {
					a.state.Get()
					ring.Repaint()
				})
				ring.Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(follow(a, func() string { return fmt.Sprintf("%d", st().BooksThisYear) })).Style(s.FontSize(28), s.FontWeight(600), s.TextColor(t.Text))
						ui.Text(follow(a, func() string { return locales.GoalOfBooks(st().BooksGoal) })).Style(s.FontSize(11), s.TextColor(t.TextMuted))
						ui.Text(locales.FinishedThisYear()).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.Padding(4, 0, 0, 0))
					})
				})
				ui.Row().Style(s.Gap(44), s.Padding(18, 0, 0, 0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					a.goalStat(t, locales.StatDays(), follow(a, func() string { return locales.UnitDays(st().Days) }))
					a.goalStat(t, locales.StatStreak(), follow(a, func() string { return locales.UnitDays(st().Streak) }))
					a.goalStat(t, locales.SidebarFinished(), follow(a, func() string { return locales.UnitBooks(st().Finished) }))
				})
			})
			ui.Show(follow(a, func() bool {
				return !a.goalCopied.IsZero() && a.clock().Sub(a.goalCopied) < 3*time.Second
			}), func() {
				ui.Text(locales.RecordCopied()).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.Width(s.Fill), s.TextAlign(s.Center), s.Padding(10, 0, 0, 0))
				// The note goes by itself: the frame that paints it is asked
				// for once its three seconds are up.
				if wait := 3*time.Second - a.clock().Sub(a.goalCopied); wait > 0 {
					c.After(wait, func() { a.changed() })
				}
			})
		})
	})
}

// goalStat is one of the three figures under the ring: a number and what it
// counts, as the message of the figure writes them.
func (a *app) goalStat(t *ui.Theme, label string, value func() string) {
	ui.Column().Style(s.Align(s.Center)).Children(func() {
		ui.Text(value).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(t.Text))
		ui.Text(label).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.Padding(2, 0, 0, 0))
	})
}

// goalsPanel is the small card behind the card's controls: how many books a
// year and how many days a week the reader means to read. Every choice is
// stored as it is made.
func (a *app) goalsPanel(anchor ui.Element) {
	if !a.goalsOpen {
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.compact() {
		a.mobileSheet(&a.goalsOpen, locales.GoalsTitle(), []float32{0.45}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 16, 16, 16), s.Gap(12)).Children(func() {
				a.goalChoices(locales.GoalBooksLabel(), locales.GoalBooksCell, []int{6, 12, 24, 52}, a.goalBooks,
					func(n int) { a.setGoals(n, a.goalDays) })
				a.goalChoices(locales.GoalDaysLabel(), locales.GoalDaysCell, []int{3, 5, 7}, a.goalDays,
					func(n int) { a.setGoals(a.goalBooks, n) })
			})
		})
		return
	}
	pal := a.chrome
	ui.PopoverBase(anchor, boolFieldSignal(&a.goalsOpen), func(panel ui.Element) {
		panel.ObserveInput(a.watchPress).Style(s.Width(212), s.Padding(10), s.Radius(12), s.Gap(8),
			s.Background(reader.UIColor(pal.Popover)),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(0, 0, 0, 0.24)})).
			Children(func() {
				ui.Text(locales.GoalsTitle()).Style(s.FontSize(11), s.TextColor(mutedOn(pal)), s.Width(s.Fill), s.TextAlign(s.Center))
				a.goalChoices(locales.GoalBooksLabel(), locales.GoalBooksCell, []int{6, 12, 24, 52}, a.goalBooks,
					func(n int) { a.setGoals(n, a.goalDays) })
				a.goalChoices(locales.GoalDaysLabel(), locales.GoalDaysCell, []int{3, 5, 7}, a.goalDays,
					func(n int) { a.setGoals(a.goalBooks, n) })
			})
	})
}

// goalChoices is one goal as a segmented row: the numbers to pick from, with the
// one in force filled. sayCell names one choice for assistive technology, as
// "24 books a year".
func (a *app) goalChoices(label string, sayCell func(int) string, choices []int, chosen int, onPick func(int)) {
	pal := a.chrome
	ui.Column().Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.TextColor(mutedOn(pal)))
		// TODO(mygo 1.0): .Background(reader.UIColor(pal.Pressed)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Radius(6), s.Padding(2), s.Gap(2), s.Background(reader.UIColor(pal.Pressed))).Children(func() {
			for _, n := range choices {
				bg := s.Transparent
				if n == chosen {
					bg = reader.UIColor(pal.Popover)
				}
				cell := ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Background(bg), s.Hover(s.Background(reader.UIColor(pal.Hover)))).Label(sayCell(n))
				cell.OnClick(func() { onPick(n) })
				weight := 400
				if n == chosen {
					weight = 600
				}
				cell.Children(func() {
					// TODO(mygo 1.0): .TextColor(reader.UIColor(pal.Text)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Textf("%d", n).Style(s.FontSize(11), s.FontWeight(s.Weight(weight)), s.TextColor(reader.UIColor(pal.Text)))
				})
			}
		})
	})
}

// tMuted is the caption colour on a panel, which sits on the popover colour
// rather than on the page.
func mutedOn(pal reader.Palette) s.Color {
	return reader.UIColor(pal.Muted)
}

// shareStats puts the reading record on the clipboard and notes it on the card
// for a moment.
func (a *app) shareStats(st readingStats) {
	c := ui.Current()
	c.WriteClipboard(locales.ShareRecordText(
		st.BooksThisYear, st.BooksGoal, st.DaysThisWeek, st.WeekGoal, st.Days, st.Streak))
	a.goalCopied = a.clock()
}

// libraryLine is the caption under the shelf's title: how many books it holds.
// The shelf is the books the reader opened, so there is no folder to name.
func (a *app) libraryLine() string {
	if a.pan == nil || a.pan.Library == nil || len(a.pan.Library.Entries) == 0 {
		return locales.LibraryEmptyLine()
	}
	return locales.LibraryCount(len(a.pan.Library.Entries))
}

// shelf is the whole library as the current filter and query leave it.
func (a *app) shelf() []library.Entry {
	return a.filteredShelf(a.libFilter, a.libQuery)
}

// filteredShelf is the shelf narrowed by filter and query: 0 and 3 show every
// book, 1 the ones being read, 2 the ones finished. The phone's search asks for
// every book, whatever the library's own filter says.
func (a *app) filteredShelf(filter int, query string) []library.Entry {
	if a.pan == nil || a.pan.Library == nil {
		return nil
	}
	entries := a.pan.Library.Filter(strings.TrimSpace(query))
	out := entries[:0:0]
	for _, e := range entries {
		read := a.readProgress(e)
		switch filter {
		case 1:
			if read <= 0 || read >= 1 {
				continue
			}
		case 2:
			if read < 1 {
				continue
			}
		}
		out = append(out, e)
	}
	if a.sortByTitle {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Title < out[j].Title })
		return out
	}
	return a.byLastRead(out)
}

// inProgress keeps the books that have been started and not finished.
func (a *app) inProgress(entries []library.Entry) []library.Entry {
	out := make([]library.Entry, 0, len(entries))
	for _, e := range entries {
		if read := a.readProgress(e); read > 0 && read < 1 {
			out = append(out, e)
		}
	}
	return out
}

// readingCount is how many books are part read; the sidebar shows it as the
// count of what is waiting.
func (a *app) readingCount() int {
	if a.pan == nil || a.pan.Library == nil {
		return 0
	}
	return len(a.inProgress(a.pan.Library.Entries))
}

// byLastRead orders the shelf by when each book was last opened, the newest
// first, and the rest by title: the same order the sidebar's shelf uses.
func (a *app) byLastRead(entries []library.Entry) []library.Entry {
	out := append([]library.Entry(nil), entries...)
	when := func(e library.Entry) time.Time {
		if a.st == nil {
			return e.Modified
		}
		if p, ok := a.st.Position(store.Key(e.Path, e.Size, e.Modified)); ok {
			return p.Updated
		}
		return e.Modified
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, tj := when(out[i]), when(out[j])
		if ti.Equal(tj) {
			return out[i].Title < out[j].Title
		}
		return ti.After(tj)
	})
	return out
}

// readProgress is how far into a book the reader got, from 0 to 1.
func (a *app) readProgress(e library.Entry) float64 {
	if a.st == nil {
		return 0
	}
	p, ok := a.st.Position(store.Key(e.Path, e.Size, e.Modified))
	if !ok {
		return 0
	}
	if p.Completed() {
		return 1
	}
	if p.Progress <= 0 {
		return 0
	}
	return float64(p.Progress)
}

// reader is the reading area: the paper the theme prints on, the page or the
// two pages of the open book set on it without a frame, and the folio under
// them.
//
// The paper covers the whole window, the bars included; the text keeps the band
// they leave it, so the measure the book is laid out at is the same whether the
// bars are showing or away. A phone's scrolling column is the exception: the
// bars are a layer over it rather than a band it keeps clear of, so the column
// takes the whole screen and slides under them (see phoneBars).
func (a *app) reader(t *ui.Theme) {
	top, bottom := a.barRoom(), a.footerRoom()
	if a.compact() && a.opts.Scroll {
		top, bottom = 0, 0
	}
	// TODO(mygo 1.0): .Background(a.paperColor()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(top) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Background(a.paperColor()), s.Padding(top, 0, bottom, 0)).Ref(&a.surface).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Width(s.Fill), s.Align(s.Center), s.Padding(0, pagePadding)).Ref(&a.area).Children(func() {
			wide := pageMaxWidth * float32(a.pagesOnSheet())
			// TODO(mygo 1.0): .MaxWidth(wide) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Cursor(a.linkCursor()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Cursor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			box := ui.Box().Style(s.Width(s.Fill), s.MaxWidth(wide), s.Height(s.Fill), s.Cursor(a.linkCursor())).Ref(&a.body).Label(locales.PageLabel()).Focusable().
				OnPointer(a.handlePagePointer).
				OnScroll(a.handlePageScroll).
				Draw(a.drawSheet)
			if a.focusPage {
				box.AutoFocus()
			}
			// A phone's page takes the finger's moves itself (see takesFinger).
			a.takesFinger(box)
			// Built after the page so it lies over the paper's edge: the strip
			// takes the pointer for its whole width, not only where the page
			// leaves it clear. The paper's own margin is under it, never text.
			a.backEdge(t)
			// Only a page has a selection to act on; the cover has none. A
			// desktop opens these on the secondary button, the menu key or
			// Shift+F10. A phone has none of those, and its long press has to
			// mark text rather than pop a menu over an empty page: there the
			// finished selection asks for the card (see selectionMenu).
			if a.layout != nil && !a.showCover && !a.phone {
				box.ContextMenu(func(m *ui.Menu) { a.pageMenu(m) })
			}
			box.Children(func() {
				if a.layout != nil {
					if a.phone && a.selMenu {
						a.selectionMenu()
					}
					return
				}
				message := a.status
				switch {
				case a.loading:
					message = locales.LayingOut()
				case message == "":
					message = locales.ReaderEmptyHint()
				}
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(32), s.Gap(10)).Children(func() {
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if a.loading {
						ui.Spinner().Style(s.Width(18), s.Height(18))
					}
					colour := t.TextMuted
					if a.failed {
						colour = t.Danger
					}
					// TODO(mygo 1.0): .TextColor(colour) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(message).Style(s.TextColor(colour), s.TextAlign(s.Center), s.MaxWidth(320))
				})
			})
		})
		a.folio(t)
	})
}

// folio is the bar under the text, as Books draws it: the reader's jumps at the
// left, the page in the middle, what is left of the chapter at the right, and
// the small scrubber pill under them at the book's own progress. It floats over
// the foot of the sheet, and goes away with the bar at the head when the reader
// moves down the column.
func (a *app) folio(t *ui.Theme) {
	c := ui.Current()
	if a.compact() {
		a.mobileFolio(t)
		return
	}
	muted := t.TextMuted
	ink := reader.UIColor(a.chrome.Muted)
	w := c.Size().Get().Width
	// TODO(mygo 1.0): .Height(a.footerRoom()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	bar := ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(a.footerRoom()), s.Pose(chromePose(a.chromeTarget())), s.Opacity(chromeOpacity(a.chromeTarget())))
	// The pointer at the foot of the window brings the bars back, as the one
	// at its head does.
	bar.OnHover(func(in bool) {
		if in {
			a.chromeAway = false
		}
	})
	bar.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 48), s.Gap(6), s.Align(s.Center)).Children(func() {
			if a.layout == nil {
				return
			}
			// The left of the folio steps through the places the reader jumped
			// to — a table of contents row, a search hit, a bookmark, a note, a
			// link, a footnote — so a jump can be taken back and followed again.
			a.folioNav(t)
			ui.Spacer()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if left := a.chapterPagesLeft(); left != "" {
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(left).Style(s.FontSize(10), s.TextColor(muted))
			}
		})
		// The page number is centred in the window, not between the two
		// other ends.
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(30), s.Align(s.Center), s.Justify(s.Center)).PassThrough(true).Children(func() {
			if a.layout == nil {
				return
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if hint := a.selectionHint(); hint != "" && !a.showCover {
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(hint).Style(s.FontSize(10), s.TextColor(muted))
				return
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if msg := a.transientStatus(); msg != "" {
				// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(msg).Style(s.FontSize(10), s.TextColor(muted), s.SingleLine(true), s.MaxWidth(320))
				return
			}
			// TODO(mygo 1.0): .TextColor(muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(a.pageLabel()).Style(s.FontSize(10), s.TextColor(muted))
		})
		ui.Spacer()
		// The scrubber: the whole window's width, the pill at the book's
		// progress, as Books shows the place in the book at the foot.
		ui.Box().Style(s.Width(s.Fill), s.Height(12)).Children(func() {
			// TODO(mygo 1.0): .Background(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(19), s.Height(6), s.Radius(3), s.Background(ink), s.Dynamic(func() s.Attr {
				a.state.Get()
				p := float32(a.progress())
				return s.Margin(3, 0, 0, 8+p*(w-16-19))
			}))
		})
	})
}

// folioNav draws the folio's chevrons: back through the jumps the reader made,
// and forward again through the ones taken back, as a browser's arrows do.
// There is nothing to draw while the reader has not jumped, and a step that
// would go nowhere is not drawn either: the controls appear when a jump leaves
// somewhere to go, and only the directions that go somewhere.
func (a *app) folioNav(t *ui.Theme) {
	back, forward := a.nav.canBack(), a.nav.canForward()
	if !back && !forward {
		return
	}
	ui.Row().Style(s.Gap(2)).Children(func() {
		if back {
			a.folioNavButton(t, icons.ChevronLeft, locales.NavBack(), locales.NavBackTip(), a.navBack)
		}
		if forward {
			a.folioNavButton(t, icons.ChevronRight, locales.NavForward(), locales.NavForwardTip(), a.navForward)
		}
	})
}

// folioNavButton is one of the folio's chevrons: a small target in the muted
// ink of the folio, washed under the pointer.
func (a *app) folioNavButton(t *ui.Theme, icon *ui.SVG, label, tip string, onClick func()) {
	b := ui.Box().Style(s.Width(22), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(t.SurfaceHover))).Label(label).Tooltip(tip).
		OnClick(onClick)
	b.Children(func() {
		// TODO(mygo 1.0): .TextColor(reader.UIColor(a.chrome.Muted)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(reader.UIColor(a.chrome.Muted)))
	})
}

// selectionHint is the small note the folio carries while text is selected or
// just copied: "" when there is nothing to say.
func (a *app) selectionHint() string {
	if len(a.selQuads) == 0 {
		return ""
	}
	if a.selCopied > 0 {
		return locales.SelectionCopied(a.selCopied)
	}
	return locales.SelectionSelected()
}

// chapterPagesLeft is how much of the chapter is still to read, as Books counts
// it at the foot of the page: "本章还有 12 页". A scrolling column counts the
// screens it still has to go.
func (a *app) chapterPagesLeft() string {
	if a.book == nil || a.layout == nil {
		return ""
	}
	if a.scrolling() {
		return a.chapterScreensLeft()
	}
	i := reader.ChapterOfPage(a.layout, len(a.book.Chapters), a.page)
	first, ok := a.layout.Locate(render.AnchorID(i + 1))
	if !ok {
		return ""
	}
	if _, ok := a.layout.PageOf(first); !ok {
		return ""
	}
	last := a.layout.PageCount()
	if i+1 < len(a.book.Chapters) {
		if next, ok := a.layout.Locate(render.AnchorID(i + 2)); ok {
			if p, ok := a.layout.PageOf(next); ok {
				last = p
			}
		}
	}
	left := last - (a.page + a.pageStep())
	if left <= 0 {
		return locales.ChapterLastPage()
	}
	if left == 1 {
		return locales.ChapterOnePageLeft()
	}
	return locales.ChapterPagesLeft(left)
}

// backEdge is the way back to the library at the page's left edge: the whole
// margin strip is the control, so the wash that appears under the pointer covers
// the strip itself and every DIP of it answers the click, as Books lights the
// margin its page arrows sit in. It floats over the page so the book keeps its
// measure. It is the only edge control: turning on is the keyboard's and the
// folio's job.
func (a *app) backEdge(t *ui.Theme) {
	if a.compact() {
		// A phone goes back with the bar's chevron: the edge belongs to the
		// left page-turn zone, and a swipe from the screen's edge is the
		// system's.
		return
	}
	strip := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(edgeWidth), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(t.SurfaceHover))).Label(locales.BackToLibrary()).Tooltip(locales.BackToLibraryTip())
	strip.OnClick(a.leaveBook)
	strip.Children(func() {
		ui.Icon(icons.ChevronLeft).Style(s.Width(15), s.Height(15), s.TextColor(t.TextMuted))
	})
}

// closeBook puts the library back in front of the reader. The reading position
// is already in the store, so the book opens where it was left.
func (a *app) closeBook() {
	a.cancelLayout() // drop any layout still in flight
	a.preview = nil
	a.sheetSettled()
	a.failed = false
	a.turning = nil
	a.setOpen(&a.aaOpen, false)
	// The shelf has no sheet to put the bars away over.
	a.chromeAway = false
	a.book = nil
	a.doc = nil
	a.docAt = 0
	a.changed()
	a.layout = nil
	a.page = 0
	a.dismissCover()
	a.file = ""
	a.status = ""
	a.resumeNote = ""
	a.layW, a.layH = 0, 0
	a.boxW, a.boxH, a.areaW = 0, 0, 0
	a.layScroll = false
	a.scrollY, a.tileH, a.scrollChapter = 0, 0, -1
	// A place a mode switch meant to restore names a node of the book being
	// closed, and a hand over a link is the last frame's page: neither belongs
	// to the library or to the next book.
	a.jumpAt = false
	a.hoverLink = false
	a.clearSelection()
	a.hitQuads = nil
	a.noteQuads = nil
	if a.paint != nil {
		a.paint.ClearImages()
	}
	a.dropStrips()
	if a.win != nil {
		a.win.SetTitle(appName)
		a.win.SetRepresentedFile("")
	}
	if a.pan != nil {
		a.pan.Refresh(nil, nil, 0)
		a.pan.Show(appstate.SidebarNone)
	}
	if a.desk != nil {
		// The shelf may have changed while this window read: a book opened or
		// removed in another window belongs here now too. The library is listed
		// again from the store rather than from the list this window remembers.
		a.desk.refreshShelves(nil)
	}
}

// leaveBook is the reader's way back to the library. A book window belongs to
// its book, so it closes; the library window behind it comes forward, and is
// made again when the reader had closed it. A reader built by hand, as the
// tests make, simply clears its book.
//
// Closing and making windows is asked for on the next main-loop turn: this is
// reached from a key press and a click during a build, and a window is not
// destroyed or made under the frame that is still drawing it.
func (a *app) leaveBook() {
	if a.desk == nil {
		a.closeBook()
		return
	}
	if a.win == nil {
		a.closeBook()
		a.desk.showLibrary()
		return
	}
	win := a.win
	win.Update(func() {
		a.closeBook()
		win.Close()
		a.desk.showLibrary()
	})
}

// toggleSidebar hides or shows the library's source list. The reader floats its
// panels over the page instead of narrowing it, so it has no sidebar to toggle.
func (a *app) toggleSidebar() {
	if a.book == nil {
		a.libSideOff = !a.libSideOff
	}
}

// togglePanel opens side over the page, or closes it when it is already the
// open panel, so a second click on the same toolbar button puts the panel away.
func (a *app) togglePanel(side string) {
	if a.pan == nil {
		return
	}
	if a.pan.Sidebar == side {
		a.pan.Show(appstate.SidebarNone)
		return
	}
	a.pan.Show(side)
}
