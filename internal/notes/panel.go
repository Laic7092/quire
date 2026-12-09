// Package notes draws the reader's notes panel: one row per passage the reader
// marked, with the words they wrote about it, and an editor for the comment of
// the chosen row.
//
// A note is a selection kept: its two ends, the passage itself and an optional
// comment. The panel draws them but never makes one — only the page knows what
// is selected — and never reads the store: the host resolves each stored note
// against the current layout and fills Entries. View rebuilds every element
// from the fields on each pass and starts no goroutine, so it is safe to call
// any number of times per frame.
package notes

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/laic7092/layx/render"
	"github.com/laix/quire/internal/icons"
	"github.com/laix/quire/internal/widgets"
	"github.com/laix/quire/locales"
)

// Entry is one note as the panel shows it.
type Entry struct {
	// ID is the store's identity for the note. The panel hands it back to
	// OnSave and OnRemove and never parses it.
	ID string
	// Subtitle is the chapter and the place, already worded: "第一章 · Page 9".
	Subtitle string
	// Text is the passage the note was made from, as the reader selected it.
	Text string
	// Comment is the reader's own words, empty for a bare highlight.
	Comment string
	// From and To are the ends of the passage in the current layout, and
	// HasLoc reports whether both could be placed. A note the layout cannot
	// place is drawn muted and does not jump; it can still be edited or
	// removed.
	From, To render.Location
	HasLoc   bool
	// Current marks the note whose passage starts at the reading position, so
	// the panel shows which marks are around the reader.
	Current bool
}

// Panel is the notes panel's state.
type Panel struct {
	Entries  []Entry
	Selected int // the row whose comment the editor is editing, -1 for none
	// Draft is the comment being edited. It is the panel's own field rather
	// than the row's, so a rebuild (a page turn, a save) never eats what the
	// reader has typed: the editor binds to it and OnSave publishes it.
	Draft string

	// OnJump runs with a clicked row. The host turns From into a page or a
	// scroll offset, whichever its layout uses.
	OnJump func(e Entry)
	// OnSave runs when the reader saves the editor, with the comment trimmed.
	OnSave func(e Entry, comment string)
	// OnRemove runs when the reader deletes the chosen note.
	OnRemove func(e Entry)

	// List keeps the panel's scroll position and its rows' identity. Keying it
	// by note ID follows a row when notes above it are removed.
	List  *ui.ListElement[Entry, string]
	draft *ui.Signal[string]

	// Touch gives the rows a finger's padding: the phone shows the panel as a
	// sheet, where a row built for a pointer is a row a thumb misses.
	Touch bool
}

// SelectedID returns the ID of the selected row, or "" when none is selected.
func (p *Panel) SelectedID() string {
	if p.Selected < 0 || p.Selected >= len(p.Entries) {
		return ""
	}
	return p.Entries[p.Selected].ID
}

// Select chooses the row with id and loads its comment into the editor,
// replacing any draft. It reports whether the row exists.
func (p *Panel) Select(id string) bool {
	for i, e := range p.Entries {
		if e.ID != id {
			continue
		}
		p.Selected = i
		p.Draft = e.Comment
		return true
	}
	return false
}

// ScrollToCurrent scrolls the list so that the note at the reading position
// shows. It is meant for the frame that opens the panel: once the reader
// scrolls, the list keeps its own place.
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

// View draws the panel: a line with the count, one row per note, and — while a
// row is chosen — the editor for its comment. It must be called on the UI
// thread, inside a build pass, and may be called any number of times: every
// frame is rebuilt from the panel's fields.
func (p *Panel) View() ui.Element {
	c := ui.Current()
	t := c.Theme()
	if p.Selected >= len(p.Entries) {
		p.Selected = -1
	}
	if p.Selected < -1 {
		p.Selected = -1
	}
	if p.Selected < 0 {
		p.Draft = ""
	}
	draft := p.draft
	if draft == nil {
		draft = ui.NewSignal(p.Draft)
		p.draft = draft
	} else if draft.Peek() != p.Draft {
		draft.Set(p.Draft)
	}

	col := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
	col.Children(func() {
		ui.Row().Style(s.Padding(8, 12, 6, 12)).Children(func() {
			ui.Text(locales.NoteCount(len(p.Entries))).Style(s.FontSize(11), s.TextColor(s.Palette.
				TextMuted), s.SingleLine(true))
		})
		ui.Divider()

		if len(p.Entries) == 0 {
			widgets.Empty(locales.EmptyNotes(), locales.EmptyNotesHint())
			return
		}
		p.List = ui.List(p.Entries, func(e Entry) string { return e.ID }, func(e Entry, r ui.ListRow) {
			p.row(t, e, r.Index())
		}).Style(s.Grow(1), s.Padding(2, 6))

		if e, ok := p.selected(); ok {
			ui.Divider()
			p.editor(e, draft)
		}
	})
	return col
}

// selected returns the chosen row.
func (p *Panel) selected() (Entry, bool) {
	if p.Selected < 0 || p.Selected >= len(p.Entries) {
		return Entry{}, false
	}
	return p.Entries[p.Selected], true
}

// row draws row i: the chapter and place, the passage, and the comment under
// it. A click chooses the row, loads its comment into the editor and jumps to
// the passage.
func (p *Panel) row(t *ui.Theme, e Entry, i int) {
	chosen := i == p.Selected
	pad := float32(3)
	if p.Touch {
		pad = 6
	}
	bg := widgets.RowBackground(false, chosen)
	if e.Current {
		bg = t.Accent.Alpha(0.14)
	}
	row := ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Radius(6), s.Padding(pad, 4), s.Background(bg), s.Hover(s.Background(s.Palette.SurfaceHover)))
	row.Children(func() {
		body := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3), s.Padding(3, 4), s.Cursor(s.CursorPointer))
		if !e.HasLoc {
			body.Style(s.Cursor(s.CursorDefault))
		}
		body.OnClick(func() {
			p.choose(i)
			if e.HasLoc && p.OnJump != nil {
				p.OnJump(e)
			}
		})
		body.Children(func() {
			if e.Subtitle != "" {
				ink := t.TextMuted
				if e.Current {
					ink = t.Accent
				}
				ui.Text(e.Subtitle).Style(s.FontSize(10), s.TextColor(ink), s.SingleLine(true))
			}
			quote := strings.TrimSpace(e.Text)
			if quote != "" {
				ui.Text(quote).Style(s.FontSize(12), s.TextColor(t.Text), s.MaxLines(3))
			}
			if comment := strings.TrimSpace(e.Comment); comment != "" {
				ui.Text(comment).Style(s.FontSize(11), s.TextColor(t.TextMuted), s.MaxLines(2))
			}
		})
	})
}

// choose makes row i the chosen one and loads its comment into the editor.
// Choosing the row already chosen keeps the draft, so a click on the page's
// note does not throw away what the reader has typed.
func (p *Panel) choose(i int) {
	if i < 0 || i >= len(p.Entries) || i == p.Selected {
		return
	}
	p.Selected = i
	p.Draft = p.Entries[i].Comment
}

// editor draws the comment field and the controls of the chosen row. The save
// control is disabled while the draft matches the stored comment, so an
// accidental click cannot rewrite a note with what it already says.
func (p *Panel) editor(e Entry, draft *ui.Signal[string]) {
	// Whether there is something to save is read, not made: a panel is kept while
	// the comment is typed, and a disabled button made once would stay disabled
	// (see view).
	save := func() bool {
		return strings.TrimSpace(draft.Get()) != strings.TrimSpace(e.Comment)
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(8, 10)).Children(func() {
		area := ui.TextArea(draft)
		area.OnChange(func() { p.Draft = draft.Get() })
		area.Placeholder(locales.NoteComment()).Label(locales.NoteComment()).
			Style(s.Height(76))
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			if p.OnRemove != nil {
				// OnClick, not Clicked: deleting republishes the panel's rows, and
				// the build pass that shows them has to be over first.
				widgets.IconButton(icons.Trash, locales.DeleteNote(), locales.DeleteNote()).
					OnClick(func() { p.OnRemove(e) })
			}
			ui.Spacer()
			btn := widgets.SmallButton(locales.NoteSave(), locales.NoteSave()).Disabled(func() bool { return !save() })
			if !save() {
				btn.Style(s.Opacity(0.5))
			}
			if p.OnSave != nil {
				// The draft is read when the click is handled, after this pass, and
				// taken as saved only then.
				btn.OnClick(func() {
					comment := strings.TrimSpace(p.Draft)
					p.OnSave(e, comment)
					p.Draft = comment
				})
			}
		})
	})
}

// Dirty reports whether the draft differs from the chosen note's stored
// comment, which is when there is something to save. It is exported for the
// host and the tests.
func (p *Panel) Dirty() bool {
	e, ok := p.selected()
	if !ok {
		return false
	}
	return strings.TrimSpace(p.Draft) != strings.TrimSpace(e.Comment)
}
