package toc

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/laix/quire/internal/widgets"
	"github.com/laix/quire/locales"
)

// indent is how far one level indents a row, in DIPs.
const indent = 14

// maxIndentLevels caps the indentation a row can ask for. A navigation document
// with a pathologically deep tree would otherwise push its titles out of the
// panel; Entry.Level keeps the real depth either way.
const maxIndentLevels = 6

// Panel draws the table of contents: one row per chapter or per navigation
// target, indented by level, with the page the row points at and the row being
// read marked.
//
// The panel owns no goroutine, reads no environment and never touches a Window:
// the host builds Entries with Build, assigns OnJump, and rebuilds Entries after
// a relayout. View redraws from the fields alone, so the panel is safe to keep
// in the app's state.
type Panel struct {
	Entries  []Entry
	Selected int // the row under the pointer last clicked, -1 for none
	// OnJump is called with a clicked row. The row carries the location to
	// jump to (Loc/HasLoc), which is what the host hands to Layout.OffsetOf or
	// PageOf: only it knows which mode the layout is in.
	OnJump func(e Entry)

	// Touch gives the rows a finger's height instead of a pointer's: the phone
	// shows the panel as a sheet, and a row 30 DIPs tall is a miss waiting to
	// happen.
	Touch bool

	// List keeps the scroll position. Call ScrollToCurrent after rebuilding
	// Entries to open the panel at the chapter being read.
	List *ui.ListElement[Entry, string]

	// rev is what the view's bindings read: the host calls Changed when it
	// moves the rows.
	rev *ui.Signal[uint64]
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

// SelectCurrent marks the row of the chapter being read as chosen and reports
// whether there is one.
func (p *Panel) SelectCurrent() bool {
	for i, e := range p.Entries {
		if e.Current {
			p.Selected = i
			p.Changed()
			return true
		}
	}
	return false
}

// ScrollToCurrent scrolls the list so that the chapter being read shows. It is
// meant for the frame that opens the panel: once the user scrolls, the list
// keeps its own place.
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

// View draws the panel. It must be called on the UI thread, inside a build pass,
// and may be called any number of times: every frame is rebuilt from the
// panel's fields.
func (p *Panel) View() ui.Element {
	rev := p.version()
	if p.Selected >= len(p.Entries) {
		p.Selected = -1
	}
	if p.Selected < -1 {
		p.Selected = -1
	}
	col := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
	col.Children(func() {
		ui.Show(func() bool { rev.Get(); return len(p.Entries) == 0 }, func() {
			widgets.Empty(locales.TocEmpty(), locales.TocEmptyHint())
		})
		ui.Show(func() bool { rev.Get(); return len(p.Entries) > 0 }, func() {
			ui.Row().Style(s.Padding(8, 12, 6, 12)).Children(func() {
				ui.Text(func() string { rev.Get(); return locales.TocCount(len(p.Entries)) }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			ui.Divider()
			p.List = ui.List(func() []Entry { rev.Get(); return p.Entries }, func(e Entry) string {
				// One chapter can own several rows, so the chapter alone is not an
				// identity: the anchor is what tells two rows of it apart.
				return strconv.Itoa(e.Chapter) + ":" + strconv.Itoa(int(e.Anchor))
			}, func(e Entry, r ui.ListRow) {
				p.row(e, r.Index())
			}).Style(s.Grow(1), s.Padding(2, 6))
		})
	})
	return col
}

// row draws row i: a level indent, the title and the page. The row darkens as
// the pointer rests on it, and a click jumps to what it names.
func (p *Panel) row(e Entry, i int) {
	// A row jumps when the layout resolved its target. Without a layout only
	// a remembered page is something to jump to.
	disabled := !e.HasLoc && e.Page < 0

	height := float32(30)
	if p.Touch {
		height = 44
	}
	bg := widgets.RowBackground(false, i == p.Selected)
	if e.Current {
		bg = s.Palette.Accent.Alpha(0.14)
	}
	row := ui.Row().Style(s.Width(s.Fill), s.Height(height), s.Align(s.Center), s.Gap(6), s.Radius(6), s.Padding(0, 8, 0, 8+indentOf(e)), s.Background(bg), s.Hover(s.Background(s.Palette.SurfaceHover)))
	row.Disabled(disabled)
	row.OnClick(func() {
		p.Selected = i
		p.Changed()
		p.jump(i)
	})
	row.Children(func() {
		if e.Current {
			ui.Box().Style(s.Width(3), s.Height(14), s.Radius(1.5), s.Background(s.Palette.Accent))
		}
		text := s.Palette.Text
		switch {
		case disabled:
			text = s.Palette.TextMuted
		case e.Current:
			text = s.Palette.Accent
		case e.Group:
			text = s.Palette.TextMuted
		}
		weight := 400
		if e.Group || e.Current {
			weight = 500
		}
		ui.Text(titleOf(e)).Style(s.FontSize(12), s.FontWeight(s.Weight(weight)), s.Grow(1), s.SingleLine(true), s.TextColor(text))
		if e.Page >= 0 {
			ui.Text(pageLabel(e)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
	})
}

// jump reports a click on row i to the host, unless the row has nowhere to go.
func (p *Panel) jump(i int) {
	if i < 0 || i >= len(p.Entries) || p.OnJump == nil {
		return
	}
	e := p.Entries[i]
	if !e.HasLoc && e.Page < 0 {
		return
	}
	p.OnJump(e)
}

// indentOf is the left indent of a row's title, in DIPs.
func indentOf(e Entry) float32 {
	level := e.Level
	if level < 0 {
		level = 0
	}
	if level > maxIndentLevels {
		level = maxIndentLevels
	}
	return float32(level) * indent
}

// titleOf is the text of a row. A title the book left empty still names its
// chapter, so the row is never a blank line the reader cannot place. Any other
// title is drawn as the book wrote it; Build does not rewrite them.
func titleOf(e Entry) string {
	if strings.TrimSpace(e.Title) != "" {
		return e.Title
	}
	return locales.ChapterNumber(e.Chapter + 1)
}

// pageLabel is the page text of a row: the one page it starts on, or the range
// it spans. Entry carries only the first page and the count, so a
// "current page / pages" position has no place here.
func pageLabel(e Entry) string {
	if e.Pages <= 1 {
		return strconv.Itoa(e.Page + 1)
	}
	// first and last page, both 1-based, separated by an en dash.
	return strconv.Itoa(e.Page+1) + "–" + strconv.Itoa(e.Page+e.Pages)
}
