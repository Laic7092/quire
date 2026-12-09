// Package bookmarks draws the reader's bookmarks panel: one row per place the
// reader kept, with the chapter it falls in and the page or the progress that
// names it, and the controls that jump to one, add the current place and drop
// a row.
//
// The panel owns only plain data. It never reads the store, never builds a
// layout and starts no goroutine: the host resolves each stored bookmark
// against the current layout, fills Entries, and assigns the callbacks. View
// rebuilds every element from the fields on each pass and keeps nothing but
// the widget state of the list, so it is safe to call any number of times per
// frame.
package bookmarks

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	uimobile "github.com/egoist/mygo/ui/mobile"
	"github.com/laic7092/layx/render"
	"github.com/laix/quire/internal/icons"
	"github.com/laix/quire/internal/widgets"
	"github.com/laix/quire/locales"
)

// Entry is one bookmark as the panel shows it.
type Entry struct {
	// ID is the store's identity for the row. The panel only hands it back to
	// OnRemove: it never parses it.
	ID string
	// Title is what names the row: the reader's own label when the bookmark
	// has one, otherwise the chapter it falls in.
	Title string
	// Detail is where it is, already worded: "Page 12" on paper, "43% of the
	// book" in a scrolling column, empty when the layout could not tell.
	Detail string
	// Loc is where the row jumps to, and HasLoc reports whether the current
	// layout could resolve it. A row the layout cannot place is drawn muted
	// and does not jump; its delete control still works.
	Loc    render.Location
	HasLoc bool
	// Current marks the row standing at the reading position, so the panel
	// shows where in the book the reader is now.
	Current bool
}

// Panel is the bookmarks panel's state.
type Panel struct {
	Entries  []Entry
	Selected int // the row last clicked, -1 for none

	// OnJump runs with the row the reader clicked. The host turns Loc into a
	// page or a scroll offset, whichever its layout uses.
	OnJump func(e Entry)
	// OnRemove runs when the reader presses a row's delete control.
	OnRemove func(e Entry)
	// OnAdd runs when the reader presses the panel's add control. A nil OnAdd
	// hides the control: the panel never adds anything itself.
	OnAdd func()

	// List keeps the panel's scroll position and its rows' identity. Keying it
	// by bookmark ID follows a row when bookmarks above it are removed.
	List *ui.ListElement[Entry, string]

	// rev is what the view's bindings read: the host calls Changed when it
	// moves the rows, and the panel's own controls do after they ran.
	rev *ui.Signal[uint64]

	// Touch gives the rows a finger's height and makes the delete control a
	// swipe rather than a pointer's hover: a phone has no pointer to rest on a
	// row, and its long press marks text rather than opening a menu.
	Touch bool
}

// version is the signal the view reads its rows and count by.
func (p *Panel) version() *ui.Signal[uint64] {
	if p.rev == nil {
		p.rev = ui.NewSignal[uint64](0).OwnedWrite()
	}
	return p.rev
}

// Changed says the rows moved: the view reads them again, in the frame that
// follows.
func (p *Panel) Changed() {
	p.version().Update(func(n uint64) uint64 { return n + 1 })
}

// SelectedID returns the ID of the selected row, or "" when none is selected.
func (p *Panel) SelectedID() string {
	if p.Selected < 0 || p.Selected >= len(p.Entries) {
		return ""
	}
	return p.Entries[p.Selected].ID
}

// ScrollToCurrent scrolls the list so that the bookmark at the reading
// position shows. It is meant for the frame that opens the panel: once the
// reader scrolls, the list keeps its own place.
func (p *Panel) ScrollToCurrent() bool {
	for i, e := range p.Entries {
		if e.Current {
			if p.List != nil {
				p.List.ScrollTo(i, s.Center)
			}
			return true
		}
	}
	return false
}

// View draws the panel: a line with the bookmark count and the add control, a
// divider, and one row per bookmark. It must be called on the UI thread,
// inside a build pass, and may be called any number of times: every frame is
// rebuilt from the panel's fields.
func (p *Panel) View() ui.Element {
	if p.Selected >= len(p.Entries) {
		p.Selected = -1
	}
	if p.Selected < -1 {
		p.Selected = -1
	}

	rev := p.version()
	col := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
	col.Children(func() {
		ui.Row().Style(s.Padding(8, 12, 6, 12), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { rev.Get(); return locales.BookmarkCount(len(p.Entries)) }).Style(s.FontSize(11), s.TextColor(s.Palette.
				TextMuted), s.Grow(1), s.SingleLine(true))
			if p.OnAdd != nil {
				// OnClick, not Clicked: a bookmark added while the list below is
				// being built would grow the rows the list is counting.
				widgets.IconButton(icons.Plus, locales.AddBookmark(), locales.AddBookmark()).
					Disabled(func() bool { rev.Get(); return len(p.Entries) > 0 && p.current() }).
					OnClick(func() {
						p.OnAdd()
						p.Changed()
					})
			}
		})
		ui.Divider()

		ui.Show(func() bool { rev.Get(); return len(p.Entries) == 0 }, func() {
			widgets.Empty(locales.EmptyBookmarks(), locales.EmptyBookmarksHint())
		})
		ui.Show(func() bool { rev.Get(); return len(p.Entries) > 0 }, func() {
			p.List = ui.List(func() []Entry { rev.Get(); return p.Entries }, func(e Entry) string { return e.ID }, func(e Entry, r ui.ListRow) {
				p.row(e, r.Index())
			}).Style(s.Grow(1), s.Padding(2, 6))
		})
	})
	return col
}

// current reports whether a row already stands at the reading position, which
// is when there is nothing for the add control to add.
func (p *Panel) current() bool {
	for _, e := range p.Entries {
		if e.Current {
			return true
		}
	}
	return false
}

// row draws row i: the ribbon, the title and the place. A phone swipes the row
// aside to reveal its delete action; a pointer rests on it and gets the same
// control beside the row. Either way a click on the row itself jumps, so one
// gesture never does both.
func (p *Panel) row(e Entry, i int) {
	build := func() { p.rowContent(e, i) }
	if p.Touch && p.OnRemove != nil {
		uimobile.SwipeRow(nil, uimobile.SwipeOptions{
			Trailing: []uimobile.SwipeAction{{
				Label:       locales.DeleteBookmark(),
				Destructive: true,
				OnTap: func() {
					p.OnRemove(e)
					p.Changed()
				},
			}},
		}, build)
		return
	}
	build()
}

// rowContent is the row itself, in the row builder the swipe wraps.
func (p *Panel) rowContent(e Entry, i int) {
	chosen := i == p.Selected
	height := float32(46)
	if p.Touch {
		height = 56
	}
	bg := widgets.RowBackground(false, chosen)
	if e.Current {
		bg = s.Palette.Accent.Alpha(0.14)
	}
	row := ui.Row().Style(s.Width(s.Fill), s.Height(height), s.Align(s.Center), s.Gap(2), s.Radius(6), s.Padding(0, 4), s.Background(bg), s.Hover(s.Background(s.Palette.SurfaceHover)))

	row.Children(func() {
		body := ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 4), s.Cursor(s.CursorPointer))
		if !e.HasLoc {
			body.Style(s.Cursor(s.CursorDefault))
		}
		body.OnClick(func() {
			p.Selected = i
			if e.HasLoc && p.OnJump != nil {
				p.OnJump(e)
			}
		})
		body.Children(func() {
			ink := s.Palette.TextMuted
			if e.Current {
				ink = s.Palette.Accent
			}
			ui.Icon(icons.Bookmark).Style(s.Width(13), s.Height(13), s.TextColor(ink))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				text := s.Palette.Text
				weight := 500
				switch {
				case !e.HasLoc:
					text = s.Palette.TextMuted
					weight = 400
				case e.Current:
					text = s.Palette.Accent
				}
				ui.Text(e.Title).Style(s.FontSize(12), s.FontWeight(s.Weight(weight)), s.TextColor(text), s.SingleLine(true))
				if e.Detail != "" {
					ui.Text(e.Detail).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
		})

		if p.OnRemove != nil && !p.Touch && chosen {
			// OnClick, not Clicked: the delete runs after the build, so the row
			// it takes out of Entries is not one the list is still building.
			widgets.IconButton(icons.Trash, locales.DeleteBookmark(), locales.DeleteBookmark()).
				OnClick(func() { p.OnRemove(e); p.Changed() })
		}
	})
}
