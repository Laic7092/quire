package library

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/laix/quire/internal/icons"
	"github.com/laix/quire/internal/widgets"
	"github.com/laix/quire/locales"
)

// Panel draws the shelf as a sidebar: a field that filters the books, the
// buttons that list the shelf again and import a folder, and one row per book
// with its cover, title and details.
//
// Its state is plain data owned by the caller, and View never touches the disk:
// the caller decides what the shelf lists and describes each file off the UI
// thread. The panel keeps only its own ListState between frames and rebuilds
// every element from the model on each pass.
type Panel struct {
	Lib      *Library
	Query    string
	Selected int
	// Status is a line under the field, such as the error of the last reload.
	// While it is empty the panel shows how many books it has.
	Status string
	// Cover returns the decoded cover of a book, or nil to show a placeholder.
	// The caller caches the bitmaps: the panel never decodes one per frame.
	Cover func(entry Entry) *ui.Bitmap
	// OnOpen runs with the path of the book the user clicked.
	OnOpen func(path string)
	// OnReload runs when the user clicks the refresh button. List the shelf
	// again elsewhere (a goroutine) and set Status when it fails.
	OnReload func()
	// OnPickDir runs when the user asks to import another folder of books.
	OnPickDir func()

	query *ui.Signal[string]
	list  *ui.ListElement[Entry, string]
	// rev is what the panel's rows and status are read by: the host calls
	// Changed when it moves what the view shows (see View).
	rev *ui.Signal[uint64]
}

// version is the signal the view's bindings read: it moves when the host says
// the panel's model did.
func (p *Panel) version() *ui.Signal[uint64] {
	if p.rev == nil {
		p.rev = ui.NewSignal[uint64](0).OwnedWrite()
	}
	return p.rev
}

// Changed says the shelf, its query or its status moved: the view reads them
// again, in the frame that follows.
func (p *Panel) Changed() {
	p.version().Update(func(n uint64) uint64 { return n + 1 })
}

// View builds the shelf panel from the current Library and Query.
func (p *Panel) querySignal() *ui.Signal[string] {
	if p.query == nil {
		p.query = ui.NewSignal(p.Query).OwnedWrite()
	} else if p.query.Peek() != p.Query {
		p.query.Set(p.Query)
	}
	return p.query
}

func (p *Panel) View() ui.Element {
	rows := p.filtered()
	if p.Selected >= len(rows) {
		p.Selected = -1
	}
	if p.Selected < -1 {
		p.Selected = -1
	}
	col := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
	col.Children(func() {
		ui.Row().Style(s.Gap(6), s.Padding(8, 10), s.Align(s.Center)).Children(func() {
			query := p.querySignal()
			field := ui.SearchField(query)
			field.OnChange(func() {
				p.Query = query.Get()
				p.Changed()
			})
			field.Label(locales.ShelfSearchLabel()).Style(s.Grow(1))
			if p.OnReload != nil {
				widgets.IconButton(icons.Refresh, locales.ShelfRefresh(), locales.ShelfRefreshTip()).OnClick(p.OnReload)
			}
			if p.OnPickDir != nil {
				widgets.IconButton(icons.Folder, locales.ChooseFolder(), locales.ShelfChooseFolderTip()).OnClick(p.OnPickDir)
			}
		})

		rev := p.version()
		ui.Row().Style(s.Padding(0, 12, 6, 12)).Children(func() {
			ui.Text(func() string {
				rev.Get()
				if p.Status != "" {
					return p.Status
				}
				return p.countLabel(len(p.filtered()))
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Divider()

		// The panel shows one of three things, and whichever it is follows the
		// shelf and the query: the empty library, a filter that matched
		// nothing, or the rows.
		ui.Show(func() bool { rev.Get(); return p.total() == 0 }, func() {
			widgets.Empty(locales.ShelfEmpty(), locales.ShelfEmptyHint())
		})
		ui.Show(func() bool { rev.Get(); return p.total() > 0 && len(p.filtered()) == 0 }, func() {
			widgets.Empty(locales.ShelfNoMatch(strings.TrimSpace(p.Query)), locales.ShelfNoMatchHint())
		})
		ui.Show(func() bool { rev.Get(); return len(p.filtered()) > 0 }, func() {
			// Keying rows by path keeps the list's place when the filter
			// changes the rows under it.
			p.list = ui.List(func() []Entry { rev.Get(); return p.filtered() }, func(e Entry) string { return e.Path }, func(e Entry, r ui.ListRow) {
				p.row(e, r.Index())
			}).Style(s.Grow(1), s.Padding(2, 6))
		})
	})
	return col
}

// filtered returns the entries the current query matches, without reading the
// disk.
func (p *Panel) filtered() []Entry {
	if p.Lib == nil {
		return nil
	}
	return p.Lib.Filter(p.Query)
}

func (p *Panel) countLabel(matched int) string {
	total := p.total()
	if total == 0 {
		return ""
	}
	if strings.TrimSpace(p.Query) == "" {
		return locales.ShelfCount(matched)
	}
	return locales.ShelfCountFiltered(matched, total)
}

// total is how many books the shelf holds; a nil Library holds none.
func (p *Panel) total() int {
	if p.Lib == nil {
		return 0
	}
	return len(p.Lib.Entries)
}

// row draws one book: its cover or a placeholder, its title and a line of
// details. The row darkens as the pointer rests on it, and a click opens the
// book.
func (p *Panel) row(entry Entry, i int) {
	chosen := i == p.Selected
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Padding(6, 8), s.Radius(6), s.Align(s.Center), s.Background(widgets.RowBackground(false, chosen)), s.Hover(s.Background(s.Palette.SurfaceHover)))
	row.OnClick(func() {
		p.Selected = i
		if p.OnOpen != nil {
			p.OnOpen(entry.Path)
		}
	})
	row.Children(func() {
		cover := (*ui.Bitmap)(nil)
		if p.Cover != nil {
			cover = p.Cover(entry)
		}
		if cover != nil {
			ui.Image(cover).Fit(ui.Cover).Style(s.Width(36), s.Height(50), s.Radius(3))
		} else {
			ui.Box().Style(s.Width(36), s.Height(50), s.Radius(3), s.Background(s.Palette.SurfacePressed), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(icons.Book).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
			})
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(entry.Title).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true))
			ui.Text(detailLabel(entry)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
	})
}

// detailLabel is "Author · EPUB · 1.2 MB", leaving out the author when the book
// has none and the format when it is unknown, so a row can never grow a
// dangling separator.
func detailLabel(entry Entry) string {
	parts := make([]string, 0, 3)
	if entry.Author != "" {
		parts = append(parts, entry.Author)
	}
	if entry.Format != "" {
		parts = append(parts, strings.ToUpper(entry.Format))
	}
	parts = append(parts, humanSize(entry.Size))
	return strings.Join(parts, " · ")
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
