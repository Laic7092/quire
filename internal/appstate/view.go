package appstate

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/laix/quire/internal/store"
	"github.com/laix/quire/internal/widgets"
	"github.com/laix/quire/locales"
)

// revision is the signal the panel layer's view reads.
func (a *App) revision() *ui.Signal[uint64] {
	if a.rev == nil {
		a.rev = ui.NewSignal[uint64](0).OwnedWrite()
	}
	return a.rev
}

// changed says the panel layer's state moved: the view makes the open panel
// again, in the frame that follows.
func (a *App) changed() {
	a.revision().Update(func(n uint64) uint64 { return n + 1 })
}

// Showing reports whether a panel is open; the host floats it over the page.
func (a *App) Showing() bool { return a.Sidebar != SidebarNone }

// Title is the name of the open panel, for a window title or a status line.
func (a *App) Title() string {
	switch a.Sidebar {
	case SidebarToc:
		return locales.PanelContents()
	case SidebarBookmarks:
		return locales.PanelBookmarks()
	case SidebarNotes:
		return locales.PanelNotes()
	case SidebarSearch:
		return locales.Search()
	}
	return ""
}

// Show opens side, replacing whatever panel was there. An empty side closes the
// panel and remembers what was open. Showing the panel that is already open only
// scrolls it back to the reading place: there is nothing to remember, so it
// costs no write and no save of the state file.
func (a *App) Show(side string) {
	was := a.Sidebar
	switch side {
	case SidebarToc, SidebarBookmarks, SidebarNotes, SidebarSearch:
		a.Sidebar = side
	default:
		a.Sidebar = SidebarNone
	}
	if a.Sidebar != was {
		a.persistSidebar()
	}
	a.changed()
	switch a.Sidebar {
	case SidebarToc:
		a.Toc.ScrollToCurrent()
	case SidebarBookmarks:
		a.Bookmarks.ScrollToCurrent()
	case SidebarNotes:
		a.Notes.ScrollToCurrent()
	}
}

func (a *App) persistSidebar() {
	if a.Store == nil {
		return
	}
	open := a.Sidebar != SidebarNone
	last := a.Sidebar
	a.Store.Update(func(s *store.State) {
		s.Prefs.SidebarOpen = open
		if open {
			s.Prefs.Sidebar = last
		}
	})
	a.Store.SaveSoon(0)
}

// View draws the open panel. The host floats it over the page in a card of its
// own, so the panel draws no background and takes no part in the page's layout.
// It is rebuilt from the App's fields every pass and keeps nothing but the
// widgets' own state, so it is safe to call any number of times per frame.
func (a *App) View() ui.Element {
	col := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill))
	col.Children(func() {
		// The open panel is made for what it shows: a panel chosen, a book's
		// rows rebuilt, a query answered, all say so (see changed).
		ui.DynamicOn(a.revision().Get, func(uint64) {
			switch a.Sidebar {
			case SidebarToc:
				a.Toc.View()
			case SidebarSearch:
				a.Search.View()
			case SidebarBookmarks:
				a.Bookmarks.View()
			case SidebarNotes:
				a.Notes.View()
			default:
				widgets.Empty(locales.EmptyPanel(), "")
			}
		})
	})
	return col
}
