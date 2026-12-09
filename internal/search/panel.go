package search

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/laic7092/layx/render"
	"github.com/laix/quire/internal/widgets"
	"github.com/laix/quire/locales"
)

// Panel is the reader's search panel. It owns only plain Go state and rebuilds its
// view every frame from it; callbacks are invoked on the UI thread and the host
// starts goroutines for indexing and searching.
type Panel struct {
	Query    string
	Hits     []Hit
	Selected int
	Status   string

	// OnSearch is called after the query field changes or Enter is pressed.
	// The host runs the search in a goroutine and publishes Hits back through
	// the window.
	OnSearch func(query string)
	// OnJump is called with the location of a clicked hit. The host turns it
	// into a page or a scroll offset, depending on the layout's mode.
	OnJump func(loc render.Location)
	// PageOf maps a hit to a page number. When nil, or when the layout has no
	// pages (a scroll layout), rows show no page.
	PageOf func(h Hit) (int, bool)

	// Touch gives the rows a finger's padding: the phone shows the panel as a
	// sheet, where a row built for a pointer is a row a thumb misses.
	Touch bool

	query *ui.Signal[string]
	list  *ui.ListElement[Hit, string]
	// rev is what the panel's rows and status are read by: the host calls
	// Changed when it moves what the view shows (see View).
	rev *ui.Signal[uint64]
	// shownQuery is the query the list was last positioned for. A new one
	// starts the list at the top again: the rows are a different set, so the
	// old scroll position names nothing in them.
	shownQuery string
}

// View draws the search field, a status line, and one row per hit.
// version is the signal the view's bindings read: it moves when the host says
// the panel's model did.
func (p *Panel) version() *ui.Signal[uint64] {
	if p.rev == nil {
		p.rev = ui.NewSignal[uint64](0).OwnedWrite()
	}
	return p.rev
}

// Changed says the hits or the status moved: the view reads them again, in the
// frame that follows.
func (p *Panel) Changed() {
	p.version().Update(func(n uint64) uint64 { return n + 1 })
	// A query the host moved shows its own results from the top: the rows of
	// the one before name nothing in them.
	p.resetScroll()
}

func (p *Panel) querySignal() *ui.Signal[string] {
	if p.query == nil {
		p.query = ui.NewSignal(p.Query).OwnedWrite()
	} else if p.query.Peek() != p.Query {
		p.query.Set(p.Query)
	}
	return p.query
}

func (p *Panel) View() ui.Element {
	if p.Selected >= len(p.Hits) {
		p.Selected = len(p.Hits) - 1
	}
	if p.Selected < -1 {
		p.Selected = -1
	}

	query := p.querySignal()
	col := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
	col.Children(func() {
		ui.Row().Style(s.Padding(8, 10)).Children(func() {
			field := ui.SearchField(query)
			field.OnChange(func() {
				p.Query = query.Get()
				if p.OnSearch != nil {
					p.OnSearch(p.Query)
				}
			})
			field.OnSubmit(func() {
				p.Query = query.Get()
				if p.OnSearch != nil {
					p.OnSearch(p.Query)
				}
			})
			field.Label(locales.SearchFieldLabel()).Style(s.Grow(1))
		})

		// The field has written what the reader typed back to Query, and the
		// list starts at the top of a query it was not showing.
		p.resetScroll()
		rev := p.version()
		empty := func() bool { return strings.TrimSpace(query.Get()) == "" }
		noHits := func() bool { return !empty() && len(p.Hits) == 0 }
		// A query with no hits words its status as the empty state's title, so
		// the line under the field would say the same thing twice.
		ui.Show(func() bool {
			rev.Get()
			return p.statusText() != "" && !noHits()
		}, func() {
			ui.Row().Style(s.Padding(0, 12, 6, 12)).Children(func() {
				ui.Text(func() string { rev.Get(); return p.statusText() }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
		})
		ui.Divider()

		// The panel shows one of three things, and whichever it is follows the
		// query and the hits.
		ui.Show(func() bool { rev.Get(); return empty() }, func() {
			widgets.Empty(locales.SearchEmptyTitle(), locales.SearchEmptyHint())
		})
		ui.Show(func() bool { rev.Get(); return noHits() }, func() {
			widgets.Empty(p.statusText(), locales.SearchNoHitsHint())
		})
		ui.Show(func() bool { rev.Get(); return !empty() && len(p.Hits) > 0 }, func() {
			// A row belongs to its hit, not to its place in the list, so a
			// re-run of the same query keeps the reader's place among results
			// that are still there.
			p.list = ui.List(func() []Hit { rev.Get(); return p.Hits }, hitKey, func(h Hit, r ui.ListRow) {
				p.row(h, r.Index())
			}).Style(s.Grow(1), s.Padding(2, 6))
		})
	})

	return col
}

// hitKey names a row by the hit it shows: one query can hold two hits at the
// same offset of the same node, and a row that is not the same hit must not be
// the same row.
func hitKey(h Hit) string {
	return fmt.Sprintf("%d:%d:%d", h.Chapter, h.Loc.Node, h.Loc.Offset)
}

// resetScroll starts the list at the top when the query changed: the hits of
// the previous query mean nothing to the new one, and the list would otherwise
// keep the old scroll offset and open the new results in the middle.
func (p *Panel) resetScroll() {
	q := strings.TrimSpace(p.Query)
	if q == p.shownQuery {
		return
	}
	p.shownQuery = q
	if q != "" && p.list != nil {
		p.list.ScrollTo(0, s.Start)
	}
}

// statusText is the line under the field: the host's status, or the count of
// hits, or what to do next.
func (p *Panel) statusText() string {
	if p.Status != "" {
		return p.Status
	}
	switch {
	case strings.TrimSpace(p.Query) == "":
		return ""
	case len(p.Hits) == 0:
		return locales.SearchNotFoundShort()
	default:
		return locales.SearchResults(len(p.Hits))
	}
}

// row draws one hit: the chapter and its page, then the snippet with the match
// marked. The row darkens as the pointer rests on it, and a click jumps there.
func (p *Panel) row(h Hit, i int) {
	label := strings.TrimSpace(h.Title)
	if label == "" {
		label = locales.SearchChapter(h.Chapter + 1)
	}
	page, hasPage := 0, false
	if p.PageOf != nil {
		page, hasPage = p.PageOf(h)
	}

	chosen := i == p.Selected
	pad := float32(6)
	if p.Touch {
		pad = 10
	}
	bg := widgets.RowBackground(false, chosen)
	row := ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(pad, 8), s.Radius(6), s.Background(bg), s.Hover(s.Background(s.Palette.SurfaceHover)))
	row.OnClick(func() {
		p.Selected = i
		if p.OnJump != nil {
			p.OnJump(h.Loc)
		}
	})
	row.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.Grow(1), s.SingleLine(true))
			if hasPage {
				ui.Text(locales.SearchPage(page+1)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
		})
		if snippet := strings.TrimSpace(h.Snippet); snippet != "" {
			ui.Text(snippet).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
		}
	})
}
