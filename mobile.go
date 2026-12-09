package main

// The phone's own shapes of the two windows: a library with a large title, a
// bar of destinations at the foot and covers in a grid rather than a Mac source
// list; and a reading page whose bars are a finger's size, whose middle is the
// way to show the chrome, and whose scrolling column a finger drags.
//
// None of it is a second app. The same view builds the same reader; only where
// the pieces go, and how large their targets are, follows the screen.

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	uimobile "github.com/egoist/mygo/ui/mobile"
	"github.com/laix/quire/internal/appstate"
	"github.com/laix/quire/internal/icons"
	"github.com/laix/quire/internal/library"
	"github.com/laix/quire/internal/reader"
	"github.com/laix/quire/locales"
)

// onPhone reports that the app runs on a phone's system. The layout asks the
// window's width as well, so an iPad keeps the desk-like library and a desktop
// build with a narrow window does not turn into a phone.
//
// QUIRE_MOBILE=1 makes a desktop build take the phone's shape too, so the
// phone layout can be looked at without a simulator or a device: the window
// comes up at 390×844 and the bars, gestures and covers follow the screen.
var onPhone = func() bool {
	if os.Getenv("QUIRE_MOBILE") != "" {
		return true
	}
	return runtime.GOOS == "ios" || runtime.GOOS == "android"
}

const (
	// A phone is a window that is narrow or short: an iPhone in portrait, or
	// the same phone on its side, where the height gives it away.
	phoneMaxWidth  = 700
	phoneMaxHeight = 500

	// The reading bars take a finger's sizes: the bar at the head, the tools
	// at the foot, and one target in either.
	mobileHeaderHeight = 44
	// mobileFooterHeight is the tools' band and the progress pill under them.
	// The folio's page label floats over the page above it, so the band does
	// not keep a row for it.
	mobileFooterHeight = 48
	mobileCell         = 44
	mobileToolHeight   = 40
	mobileLabelHeight  = 18
	mobileScrubHeight  = 8
	mobileTabHeight    = 50
	// mobileSheetTitleHeight is the sheet's own bar: the title in the middle
	// and the close control at the right, under the grabber.
	mobileSheetTitleHeight = 52

	// A bottom inset taller than this is the keyboard rather than the system's
	// bar, and the tab bar goes under it as the system's does.
	mobileKeyboard = 120

	// The library's grid and margins on a phone.
	mobilePadding  = 16
	mobileCoverGap = 14
)

// compact reports that this window is a phone's screen, where the library and
// the reading bars take the phone's shape.
func (a *app) compact() bool {
	if !a.phone || a.size == nil {
		return false
	}
	sz := a.size.Get()
	return sz.Width > 0 && sz.Height > 0 && (sz.Width < phoneMaxWidth || sz.Height < phoneMaxHeight)
}

// barRoom is the reading bar's height: a phone's 44 DIPs, or the desktop bar
// that leaves the system's window buttons their room.
func (a *app) barRoom() float32 {
	if a.compact() {
		return mobileHeaderHeight
	}
	return barHeight()
}

// footerRoom is the tools' height at the foot of the page.
func (a *app) footerRoom() float32 {
	if a.compact() {
		return mobileFooterHeight
	}
	return footerHeight
}

// syncPhoneChrome tells the native window what it cannot know from the view:
// the colour that fills the safe-area edges around the content, and whether the
// system's bar icons must be light or dark over it. Both are set only when they
// change, as each costs the system a call and a repaint.
func (a *app) syncPhoneChrome(t *ui.Theme) {
	if !a.phone {
		return
	}
	style := mygo.BarStyleDark
	if t.Dark {
		style = mygo.BarStyleLight
	}
	if a.sysBar != style {
		a.sysBar = style
		mygo.SystemBars.SetStyle(style)
	}
	if a.win == nil || a.win.IsDestroyed() {
		return
	}
	hex := fmt.Sprintf("#%02x%02x%02x", s.Palette.Background.R, s.Palette.Background.G, s.Palette.Background.B)
	if hex == a.winBG {
		return
	}
	a.winBG = hex
	_ = a.win.SetBackgroundColor(hex)
}

// mobileLibrary is the library on a phone: the title at the head, the shelf in
// the middle, and the destinations at the foot, as every app on the system
// looks. The Mac source list is gone; what it held that a phone needs is under
// Sources, and its filters are the bar's other destinations.
func (a *app) mobileLibrary(t *ui.Theme) {
	m := phoneMetricsFor(widthOf())
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		a.mobileTopBar(t)
		switch a.libTab {
		case mobileTabSources:
			a.mobileSources(t)
		case mobileTabSearch:
			a.mobileSearchScreen(t, m)
		default:
			a.mobileShelf(t, m)
		}
		a.mobileTabs(t)
	})
}

// widthOf is the window's width, or 0 before it is measured.
func widthOf() float32 {
	c := ui.Current()
	return c.Size().Peek().Width
}

// mobileTabTitle is the name of a destination, as the large title says it. The
// library is the whole shelf, and home is what is being read and the year's
// goals, so the two do not carry the same title.
func (a *app) mobileTabTitle(tab int) string {
	switch tab {
	case mobileTabLibrary:
		return locales.SidebarLibraryHeading()
	case mobileTabSources:
		return locales.SidebarSources()
	case mobileTabSearch:
		return locales.Search()
	}
	return locales.SidebarHome()
}

// mobileTopBar is the large title of a phone's library. It is the system's
// shape drawn by the app, so a desktop build with the phone layout sees the
// same thing. Search is a destination of its own in the tab bar, so the bar
// has no trailing button.
func (a *app) mobileTopBar(t *ui.Theme) {
	uimobile.TopBar(uimobile.TopBarOptions{Title: a.mobileTabTitle(a.libTab), Large: true})
}

// mobileSearchScreen is the search destination: the shelf's own field at the
// head and the books it matches under it. Only the shelf is searched: the
// shops are another destination and need the network.
func (a *app) mobileSearchScreen(t *ui.Theme, m homeMetrics) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, mobilePadding, 10, mobilePadding)).Children(func() {
		query := a.libQuerySignal()
		field := ui.SearchField(query)
		field.OnFocus(func(on bool) {
			if on {
				a.focusPage = false
			}
		})
		field.OnChange(func() { a.libQuery = query.Get() })
		field.Placeholder(locales.LibrarySearchPlaceholder()).Label(locales.LibrarySearchLabel())
		if a.searchFocus {
			// The tab was just chosen: the field takes the keys and the keyboard
			// comes up, once, so a tap on the field later still puts it away.
			a.searchFocus = false
		}
		field.AutoFocus()
		field.Style(s.Width(s.Fill))
	})
	query := strings.TrimSpace(a.libQuery)
	if query == "" {
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(32)).Children(func() {
			ui.Text(locales.LibrarySearchHint()).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.MaxWidth(280))
		})
		return
	}
	entries := a.filteredShelf(3, a.libQuery)
	ui.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 28, 0)).Children(func() {
			a.mobileShelfGrid(t, m, "", locales.LibraryCount(len(entries)), entries, 0)
		})
	})
}

// mobileShelf is the middle of the phone: home, which is what is being read
// and the year's goals, or the library, which is the whole shelf with its
// filters. A filter is not a destination of its own: it narrows the library.
func (a *app) mobileShelf(t *ui.Theme, m homeMetrics) {
	ui.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 28, 0)).Children(func() {
			ui.Show(follow(a, func() bool { return a.status != "" && a.failed }), func() {
				ui.Column().Style(s.Width(s.Fill), s.Dynamic(followAttr(a, func() s.Attr {
					return s.Padding(4, m.padding, 0, m.padding)
				}))).Children(func() {
					ui.Text(a.status).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
			})
			ui.Show(follow(a, func() bool {
				return a.pan == nil || a.pan.Library == nil || len(a.pan.Library.Entries) == 0
			}), func() {
				a.homeEmpty(t, m)
			}, func() {
				ui.Show(follow(a, func() bool { return a.libTab == mobileTabHome }), func() {
					ui.Show(follow(a, func() bool {
						return len(a.byLastRead(a.inProgress(a.filteredShelf(0, "")))) > 0
					}), func() {
						recent := a.byLastRead(a.inProgress(a.filteredShelf(0, "")))
						a.shelfBand(t, m, 0, func() float32 { return m.firstGap },
							follow(a, locales.ContinueReading),
							follow(a, func() string { return locales.BooksInProgress(len(recent)) }),
							follow(a, func() []library.Entry { return recent }))
					}, func() {
						ui.Column().Style(s.Width(s.Fill), s.Dynamic(followAttr(a, func() s.Attr {
							return s.Padding(m.firstGap, m.padding, 0, m.padding)
						}))).Children(func() {
							ui.Text(locales.HomeNothingInProgress()).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						})
					})
					a.goalsSection(t, m)
				}, func() {
					entries := a.filteredShelf(a.libFilter, "")
					a.mobileFilterRow(t, m)
					a.mobileShelfGrid(t, m, "", locales.LibraryCount(len(entries)), entries, 0)
				})
			})
		})
	})
}

// mobileFilterRow is the library's own row: which books to show, and the order
// to show them in. Both are always on screen, as a finger has no hover to bring
// them out with.
func (a *app) mobileFilterRow(t *ui.Theme, m homeMetrics) {
	pal := a.chrome
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Dynamic(followAttr(a, func() s.Attr {
		return s.Padding(6, m.padding, 0, m.padding)
	}))).Children(func() {
		for _, f := range []struct {
			filter int
			label  string
		}{{3, locales.SidebarAll()}, {1, locales.SidebarReading()}, {2, locales.SidebarFinished()}} {
			f := f
			chosen := a.libFilter == f.filter
			bg := s.Palette.SurfaceHover
			ink := s.Palette.TextMuted
			if chosen {
				bg = reader.UIColor(pal.Accent)
				ink = reader.UIColor(pal.OnAccent)
			}
			chip := ui.Box().Style(s.Height(32), s.Padding(0, 14), s.Radius(16), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Background(bg)).Label(f.label)
			chip.OnClick(func() { a.libFilter = f.filter })
			chip.Children(func() {
				ui.Text(f.label).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(follow(a, func() s.Color { return ink })))
			})
		}
		ui.Spacer()
		sort := ui.Box().Style(s.Width(36), s.Height(36), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).Label(locales.Sort()).Tooltip(locales.SortTip())
		sort.OnClick(func() { a.sortByTitle = !a.sortByTitle })
		sort.Children(func() {
			ui.Icon(icons.Sort).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.TextMuted))
		})
	})
}

// mobileShelfGrid is one band of the shelf as a grid of covers, as the system's
// library shows a shelf: a heading, the count under it, and the books row by
// row.
func (a *app) mobileShelfGrid(t *ui.Theme, m homeMetrics, title, caption string, entries []library.Entry, top float32) {
	ui.Column().Style(s.Width(s.Fill), s.Dynamic(followAttr(a, func() s.Attr {
		return s.Padding(top, m.padding, 0, m.padding)
	}))).Children(func() {
		if title != "" {
			ui.Text(title).Style(s.FontSize(20), s.FontWeight(700), s.TextColor(s.Palette.Text))
		}
		if caption != "" {
			ui.Text(caption).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Padding(2, 0, 0, 0))
		}
		ui.Box().Style(
			s.Width(s.Fill), s.Padding(14, 0, 0, 0),
			s.Dynamic(followAttr(a, func() s.Attr {
				return s.Columns(s.Repeat(m.cols, s.Fr(1)))
			})),
			s.Dynamic(followAttr(a, func() s.Attr { return s.Gap(m.coverGap) })),
		).
			Children(func() {
				for _, e := range entries {
					a.bookCover(t, m, e)
				}
			})
	})
}

// mobileSources is what the Mac's source list holds, as the rows of a phone's
// settings-like screen: the way in, and the shops.
func (a *app) mobileSources(t *ui.Theme) {
	ui.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 0, 28, 0), s.Gap(22)).Children(func() {
			uimobile.Section(locales.SidebarLibraryHeading(), func() {
				a.mobileRow(t, icons.FilePlus, locales.MenuOpen(), a.chooseFile)
				// The system's picker on a phone hands the app files, not a
				// folder to scan: the desk keeps the folder, and the shop rows
				// below take its place here.
				a.mobileRow(t, icons.Refresh, locales.SidebarRecent(), func() {
					if a.pan != nil {
						a.pan.ReloadShelf()
					}
				})
			})
			uimobile.Section(locales.SidebarSources(), func() {
				for _, id := range knownSourceIDs {
					id := id
					a.mobileRow(t, sourceSheetIcon(id), sourceName(a, id), func() {
						if a.find == nil {
							a.find = &sourceSheet{}
						}
						a.find.openSheet(id)
					})
				}
			})
		})
	})
}

// mobileRow is one row of the sources screen, with the press a finger expects.
func (a *app) mobileRow(t *ui.Theme, icon *ui.SVG, label string, onClick func()) {
	row := uimobile.ListRow(uimobile.RowOptions{
		Title: label,
		Leading: func() {
			ui.Icon(icon).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.TextMuted))
		},
		Disclosure: true,
	})
	row.OnClick(onClick)
}

// The library's destinations on a phone: what to read next, the whole shelf,
// the shops, and the shelf's search. The library's filters narrow the shelf
// instead of taking a destination each.
const (
	mobileTabHome = iota
	mobileTabLibrary
	mobileTabSources
	mobileTabSearch
)

// mobileTab is the name and glyph of one destination.
type mobileTab struct {
	label string
	icon  *ui.SVG
}

func mobileTabItems() []mobileTab {
	return []mobileTab{
		{locales.SidebarHome(), icons.House},
		{locales.SidebarLibraryHeading(), icons.Grid},
		{locales.SidebarSources(), icons.Globe},
		{locales.Search(), icons.Search},
	}
}

// mobileTabs is the bar of destinations across the foot of the library, drawn
// down to the screen's edge under the system's own bar.
func (a *app) mobileTabs(t *ui.Theme) {
	c := ui.Current()
	insets := c.SafeArea()
	// The keyboard covers the bar, as it covers the system's own; the bar
	// reaches down to the screen's edge under the system bar.
	ui.Show(func() bool { return insets.Get().Bottom <= mobileKeyboard }, func() {
		bar := ui.Column().Style(
			s.Width(s.Fill), s.NoShrink(true), s.Background(s.Palette.Surface),
			s.Dynamic(func() s.Attr { return s.Padding(0, 0, insets.Get().Bottom, 0) }),
			s.Dynamic(func() s.Attr { return s.Margin(0, 0, -insets.Get().Bottom, 0) }),
		)
		bar.Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(0.5), s.Background(s.Palette.Border))
			ui.Row().Style(s.Width(s.Fill), s.Height(mobileTabHeight)).Children(func() {
				for i, tab := range mobileTabItems() {
					a.mobileTab(t, i, tab)
				}
			})
		})
	})
}

// mobileTab is one destination: its glyph and name in the accent while it is
// where the library is, and in the muted ink when it is not.
func (a *app) mobileTab(t *ui.Theme, i int, tab mobileTab) {
	on := a.libTab == i
	ink := s.Palette.TextMuted
	if on {
		ink = s.Palette.Accent
	}
	item := ui.Column().Key(i).Style(s.Grow(1), s.Basis(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(2), s.Cursor(s.CursorPointer)).Label(tab.label).Role(ui.RoleTab).Checked(on)
	item.OnClick(func() {
		if a.libTab == i {
			return
		}
		a.libTab = i
		switch i {
		case mobileTabHome:
			a.libFilter = 0
		case mobileTabLibrary:
			if a.libFilter == 0 {
				a.libFilter = 3
			}
		case mobileTabSearch:
			// The tab is a search screen: the field takes the keyboard as it opens.
			a.searchFocus = true
		}
		a.setOpen(&a.goalsOpen, false)
		a.changed()
	})
	item.Children(func() {
		ui.Icon(tab.icon).Style(s.Width(23), s.Height(23), s.TextColor(follow(a, func() s.Color { return ink })))
		ui.Text(tab.label).Style(s.FontSize(10), s.TextColor(follow(a, func() s.Color { return ink })), s.NoWrap(true))
	})
}

// mobileHeader is the reading bar on a phone: back at the start, the book's
// name in the middle, and the display settings and the ribbon at the end. The
// panels and search moved to the foot, where a thumb reaches them.
func (a *app) mobileHeader(t *ui.Theme) {
	// The paper is under it: the column slides beneath this bar, so it is a
	// layer of its own and not a band the text keeps clear of.
	row := ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(mobileHeaderHeight), s.Padding(0, 4), s.Align(s.Center), s.Background(follow(a, a.paperColor)))
	row.Style(s.Opacity(chromeOpacity(a.chromeTarget())))
	row.Children(func() {
		a.mobilePaperButton(icons.ChevronLeft, locales.BackToLibrary(), a.leaveBook)
		ui.Spacer()
		name := ui.Box().Style(s.Position(s.Absolute), s.Left(mobileCell), s.Right(mobileCell+4), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).PassThrough(true)
		name.Children(func() {
			if a.book == nil {
				return
			}
			// The name and what is left of the chapter: the second line is the
			// figure the desk keeps at the foot, and the bar is where a phone has
			// room for it without covering the page.
			ui.Column().Style(s.Gap(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(a.book.Title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
				ui.Show(follow(a, func() bool { return a.chapterPagesLeft() != "" }), func() {
					ui.Text(a.chapterPagesLeft()).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
		})
		var aa ui.Element
		aa = a.mobilePaperTextButton("Aa", locales.ThemesSettings(), func() {
			a.setOpen(&a.aaOpen, !a.aaOpen)
			a.syncSettingsFields()
		})
		a.settingsPanel(aa)
	})
}

// mobilePaperButton is one target on the paper's bar: 44 DIPs, with the wash a
// pressed control takes.
func (a *app) mobilePaperButton(icon *ui.SVG, label string, onClick func()) ui.Element {
	pal := a.chrome
	b := ui.Box().Style(s.Width(mobileCell), s.Height(mobileCell), s.Radius(mobileCell/2), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(reader.UIColor(pal.Hover)))).Label(label).KeepFocus().OnClick(onClick)
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(22), s.Height(22), s.TextColor(follow(a, func() s.Color { return reader.UIColor(pal.OnToolbar) })))
	})
	return b
}

// mobilePaperTextButton is the Aa target, which is its own label.
func (a *app) mobilePaperTextButton(text, label string, onClick func()) ui.Element {
	pal := a.chrome
	b := ui.Box().Style(s.Width(mobileCell), s.Height(mobileCell), s.Radius(mobileCell/2), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(reader.UIColor(pal.Hover)))).Label(label).KeepFocus().Tooltip(label).OnClick(onClick)
	b.Children(func() {
		ui.Text(text).Style(s.FontSize(18), s.FontWeight(600), s.TextColor(follow(a, func() s.Color { return reader.UIColor(pal.OnToolbar) })))
	})
	return b
}

// mobileFolio is the foot of a phone's page: the tools a thumb reaches —
// contents, search, the ribbon and the notes — and the book's progress under
// them. The page and what is left of the chapter are not a band of it: they
// float over the paper above the tools (see mobilePageLabels).
func (a *app) mobileFolio(t *ui.Theme) {
	c := ui.Current()
	pal := a.chrome
	w := c.Size().Peek().Width
	bar := ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(mobileFooterHeight), s.Background(follow(a, a.paperColor)), s.Opacity(chromeOpacity(a.chromeTarget())))
	bar.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(mobileToolHeight)).Children(func() {
			a.mobileTool(icons.ListBullet, locales.PanelContents(), func() {
				a.togglePanel(appstate.SidebarToc)
			}, a.pan != nil && a.pan.Sidebar == appstate.SidebarToc)
			a.mobileTool(icons.Search, locales.Search(), func() {
				a.togglePanel(appstate.SidebarSearch)
			}, a.pan != nil && a.pan.Sidebar == appstate.SidebarSearch)
			on := a.bookmarkedAt()
			label := locales.AddBookmark()
			if on {
				label = locales.RemoveBookmark()
			}
			a.mobileTool(icons.Bookmark, label, a.toggleBookmark, on)
			a.mobileTool(icons.NoteCard, locales.PanelNotes(), func() {
				a.togglePanel(appstate.SidebarNotes)
			}, a.pan != nil && a.pan.Sidebar == appstate.SidebarNotes)
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(mobileScrubHeight)).Children(func() {
			p := float32(a.progress())
			ui.Box().Style(s.Width(19), s.Height(6), s.Radius(3), s.Background(follow(a, func() s.Color { return reader.UIColor(pal.Muted) })), s.Margin(1, 0, 0, 8+p*(w-16-19)))
		})
	})
}

// mobileTool is one tool at the foot of the page, a quarter of its width and a
// finger's height.
func (a *app) mobileTool(icon *ui.SVG, label string, onClick func(), on bool) {
	pal := a.chrome
	ink := reader.UIColor(pal.Muted)
	if on {
		ink = reader.UIColor(pal.Accent)
	}
	b := ui.Box().Style(s.Grow(1), s.Basis(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(reader.UIColor(pal.Hover)))).Label(label).OnClick(onClick)
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(22), s.Height(22), s.TextColor(follow(a, func() s.Color { return ink })))
	})
}

// mobilePageLabels floats the folio's page over the paper, above the tools at
// the foot: it takes no band of the sheet, so the text keeps its measure. What
// is left of the chapter is the bar's second line under the book's name (see
// mobileHeader), which is where a phone has room for it without covering the
// page.
func (a *app) mobilePageLabels(t *ui.Theme) {
	if a.book == nil || a.layout == nil || a.showCover {
		return
	}
	muted := reader.UIColor(a.chrome.Muted)
	label := a.pageLabel()
	if hint := a.selectionHint(); hint != "" {
		label = hint
	} else if msg := a.transientStatus(); msg != "" {
		label = msg
	}
	bottom := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(mobileFooterHeight+2), s.Height(mobileLabelHeight), s.Align(s.Center), s.Justify(s.Center), s.Opacity(chromeOpacity(a.chromeTarget()))).PassThrough(true)
	bottom.Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.TextColor(follow(a, func() s.Color { return muted })), s.SingleLine(true))
	})
	// The jumps stay at the foot's start, where a thumb that scrolls the page
	// is not: they are a way back through the places the reader visited, and
	// stand there while there is anywhere to go back or forward to.
	ui.Show(follow(a, func() bool { return a.nav.canBack() || a.nav.canForward() }), func() {
		nav := ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Bottom(mobileFooterHeight+2), s.Height(mobileLabelHeight), s.Padding(0, 8), s.Align(s.Center), s.Opacity(chromeOpacity(a.chromeTarget())))
		nav.Children(func() { a.folioNav(t) })
	})
}

// mobileSheet is the phone's shape of a panel: a sheet that comes up from the
// bottom edge, as wide as the screen, with the grabber its system draws, the
// panel's name in the middle and a close control at the right.
//
// detents are the heights it rests at, as shares of the screen. Dragging it
// down, a tap outside it, or back closes it, which sets *open to false: the
// caller keeps its own state in step with that.
func (a *app) mobileSheet(open *bool, title string, detents []float32, content func()) {
	uimobile.Sheet(boolFieldSignal(open), uimobile.SheetOptions{
		Detents:    detents,
		Background: s.Palette.Background,
		Label:      title,
	}, func() {
		// A sheet is a layer of its own, not inside the window's view: it keeps
		// its own presses mounted, as the dialogs do (see watchPress).
		ui.Column().Style(s.Width(s.Fill), s.Grow(1)).ObserveInput(a.watchPress).Children(func() {
			a.mobileSheetTitle(title, open)
			content()
		})
	})
}

// mobileSheetTitle is the bar at the head of a sheet: the name in the middle,
// the close control at the right, and a hairline under them.
func (a *app) mobileSheetTitle(title string, open *bool) {
	ui.Row().Style(s.Width(s.Fill), s.Height(mobileSheetTitleHeight), s.Padding(0, 8), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(mobileCell))
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(s.Palette.Text), s.Grow(1), s.Basis(0), s.TextAlign(s.Center), s.SingleLine(true))
		close := ui.Box().Style(s.Width(mobileCell), s.Height(mobileCell), s.Radius(mobileCell/2), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).Label(locales.Close())
		close.OnClick(func() { boolFieldSignal(open).Set(false) })
		close.Children(func() {
			ui.Icon(icons.Close).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.TextMuted))
		})
	})
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
}

// phoneToasts builds the window's notifications where a phone can see them:
// above the bar at the foot of the screen — the tab bar, or the tools under a
// page — and above an open sheet, which covers that place. The desk keeps the
// theme's own viewport, which already sits at the foot.
func (a *app) phoneToasts() {
	c := ui.Current()
	if !a.compact() {
		return
	}

	fill, ink := s.Palette.Inverse, s.Palette.InverseText
	if fill.A == 0 {
		fill, ink = s.Palette.Text, s.Palette.Background
	}
	insets := c.SafeArea().Peek()
	top, bottom := insets.Top, insets.Bottom
	ui.ToastViewportBase(func(viewport ui.Element) {
		viewport.Style(s.Padding(0, mobilePadding), s.Gap(8), s.Align(s.Center))
		switch {
		case a.sheetShowing():
			viewport.Style(s.Justify(s.Start), s.Padding(top+8, mobilePadding, 0, mobilePadding))
		case a.book != nil:
			viewport.Style(s.Bottom(a.footerRoom() + mobileLabelHeight + 6))
		default:
			viewport.Style(s.Bottom(mobileTabHeight + bottom + 10))
		}
	}, func(ts ui.ToastParts) {
		box := ts.Root.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
			s.Padding(10, 16), s.Radius(10), s.MaxWidth(max(widthOf()-2*mobilePadding, 200)),
			s.Background(follow(a, func() s.Color { return fill })), s.TextColor(follow(a, func() s.Color { return ink })), s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.25)}))
		box.Children(func() {
			if ts.Description == "" {
				ui.Text(ts.Title).Style(s.FontSize(13), s.TextColor(follow(a, func() s.Color { return ink })))
				return
			}
			ui.Column().Style(s.Shrink(1), s.Gap(2)).Children(func() {
				ui.Text(ts.Title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(follow(a, func() s.Color { return ink })))
				ui.Text(ts.Description).Style(s.FontSize(12), s.TextColor(ink.Alpha(0.75)))
			})
		})
	})
}

// sheetShowing reports whether a sheet or a dialog is over the window, which is
// where a phone's messages would be hidden.
func (a *app) sheetShowing() bool {
	if a.panSheet || a.aaOpen || a.goalsOpen || a.removeOpen {
		return true
	}
	return a.find != nil && (a.find.shown || a.find.settingsOpen)
}

// phoneMetricsFor measures the library for a W-wide phone: a margin of 16, and
// as many covers side by side as fit at a size a finger can hit, with the
// heading and goals a step smaller than the desk's.
func phoneMetricsFor(w float32) homeMetrics {
	m := homeMetrics{
		padding:  mobilePadding,
		coverGap: mobileCoverGap,
		firstGap: 16,
		bandGap:  24,
		goalsGap: 22,
	}
	usable := w - 2*m.padding
	cols := 3
	if usable < 330 {
		cols = 2
	}
	m.cols = cols
	m.coverW = (usable - float32(cols-1)*m.coverGap) / float32(cols)
	m.coverH = m.coverW * coverAspect
	m.ring = clampf(w*0.30, 104, 150)
	return m
}

// phoneStartColor is the colour the native window fills before the first frame
// paints: the paper of a book window, or the library's own desk.
func (a *app) phoneStartColor() string {
	dark := mygo.Theme.IsDark()
	pal := systemChrome(dark)
	if a.book != nil || a.bookWindow {
		pal = reader.ForTheme(a.paperTheme(dark))
	}
	return fmt.Sprintf("#%02x%02x%02x", pal.Desk.R, pal.Desk.G, pal.Desk.B)
}

// takesFinger gives the page the finger's own moves on a phone, rather than
// letting the toolkit pan the window: a page paints its own text, so dragging
// the scrolling column and dragging out a selection are its gestures, not the
// window's. Without it the toolkit pans, and its fling swallows the touch that
// comes to stop it — a second drag right after the first would do nothing, and
// a long press would pan instead of mark text.
func (a *app) takesFinger(box ui.Element) {
	if !a.phone {
		return
	}
	// Asking where the pointer is is what marks the element as one that follows
	// it (ui's flagTrackPointer); the position itself is of no use here.
	box.OnPointerMove(func(x, y float32) {})
}
