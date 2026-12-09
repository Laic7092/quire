package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/laix/quire/internal/acquire"
	"github.com/laix/quire/internal/icons"
	"github.com/laix/quire/internal/reader"
	"github.com/laix/quire/internal/source"
	"github.com/laix/quire/internal/source/legado"
	"github.com/laix/quire/internal/source/wenku8"
	"github.com/laix/quire/internal/source/zlib"
	"github.com/laix/quire/internal/sourceconf"
	"github.com/laix/quire/locales"
)

// sourceSheet is the book-source search and download dialog. It is owned by
// *app and built by sourceDialog at the end of the view.
type sourceSheet struct {
	shown bool

	// mu guards the download fields below, which its goroutine writes while
	// the view reads them. Search results are published on the UI thread.
	mu sync.Mutex

	query    string
	querySig *ui.Signal[string]
	filter   source.ID // "" means all sources

	results []sourceRow
	list    *ui.ListElement[sourceRow, string]

	searching bool
	searchID  int
	searchCtx context.Context
	// searchCancel stops the search in flight; it is nil while no search runs.
	searchCancel context.CancelFunc

	statuses map[source.ID]sourceStatus

	// Download state.
	downloading bool
	dlBook      source.Book
	dlProgress  source.Progress
	dlCancel    context.CancelFunc
	dlSaved     acquire.Saved
	dlErr       error

	// Settings state.
	settingsOpen  bool
	settingsFor   source.ID
	settingFields []sourceSettingField
}

type sourceSettingField struct {
	key   string
	value string
	sig   *ui.Signal[string]
}

func (f *sourceSettingField) signal() *ui.Signal[string] {
	if f.sig == nil {
		f.sig = ui.NewSignal(f.value)
		ui.Watch(f.sig.Get, func(v, _ string) { f.value = v })
	} else if f.sig.Peek() != f.value {
		f.sig.Set(f.value)
	}
	return f.sig
}

type sourceRow struct {
	book    source.Book
	elapsed time.Duration
	err     error
}

type sourceStatus struct {
	err     error
	elapsed time.Duration
}

const (
	sheetWidth  = 720
	sheetHeight = 560
	// dialogMargin keeps a sheet off the window edge on windows too small
	// for its preferred size.
	dialogMargin = 24
)

// knownSourceIDs lists the sources the UI knows about, in sidebar order.
var knownSourceIDs = []source.ID{"zlib", "legado", "wenku8"}

// sourceName returns the human name of id: the registered source's Name() if
// available, otherwise a localized fallback.
func (f *sourceSheet) querySignal() *ui.Signal[string] {
	if f.querySig == nil {
		f.querySig = ui.NewSignal(f.query)
	} else if f.querySig.Peek() != f.query {
		f.querySig.Set(f.query)
	}
	return f.querySig
}

func sourceName(a *app, id source.ID) string {
	if a.sources == nil {
		return fallbackSourceName(id)
	}
	if s, ok := a.sources.Get(id); ok {
		return s.Name()
	}
	return fallbackSourceName(id)
}

func fallbackSourceName(id source.ID) string {
	switch id {
	case "zlib":
		return locales.SourceZLibrary()
	case "legado":
		return locales.SourceLegado()
	case "wenku8":
		return locales.SourceWenku8()
	}
	return string(id)
}

// sourceSheetIcon returns the sidebar icon for a source.
func sourceSheetIcon(id source.ID) *ui.SVG {
	switch id {
	case "legado":
		return icons.BookOpen
	case "wenku8":
		return icons.Book
	}
	return icons.Globe
}

// sourceDialog builds the source search sheet over whatever view is showing.
func (a *app) sourceDialog(t *ui.Theme) {
	c := ui.Current()
	if a.find == nil || !a.find.shown {
		return
	}
	pal := a.chrome
	bg := reader.UIColor(pal.Popover)
	text := reader.UIColor(pal.Text)
	muted := reader.UIColor(pal.Muted)
	if a.compact() {
		// A phone shows the shops' search as a sheet from the bottom edge: the
		// results are a list the thumb works through, and the way out is the
		// sheet's own, under it.
		a.mobileSheet(&a.find.shown, locales.SourceSheetTitle(), []float32{0.5, 0.92}, func() {
			a.sourceSheetSearchRow(pal)
			a.sourceSheetFilter(t, text, muted)
			a.sourceSheetStatus(t, muted)
			a.sourceSheetResults(t, text, muted)
		})
		if !a.find.shown {
			a.find.closeSheet()
		}
		return
	}
	// Modal would wrap the card in its own themed panel, adding a second
	// border, background and padding around it. DialogBase gives the sheet a
	// plain backdrop and lets the card below be the only panel on screen.
	ui.DialogBase(boolFieldSignal(&a.find.shown), func(backdrop, panel ui.Element) {
		backdrop.ObserveInput(a.watchPress).Style(style.Background(style.RGBA(0, 0, 0, 0.4)))
		sz := c.Size().Get()
		w, h := sz.Width, sz.Height
		panel.ObserveInput(a.watchPress).Style(style.Width(min(sheetWidth, w-2*dialogMargin)),
			style.Height(min(sheetHeight, h-2*dialogMargin)), style.Radius(14),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(reader.UIColor(pal.Line)),
			style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: style.RGBA(0, 0, 0, 0.32)}), style.Overflow(style.Clip))
		panel.Children(func() {
			a.sourceSheetHeader(t, text, muted)
			a.sourceSheetFilter(t, text, muted)
			a.sourceSheetStatus(t, muted)
			a.sourceSheetResults(t, text, muted)
		})
	})
	if !a.find.shown {
		a.find.closeSheet()
	}
}

func (a *app) sourceSheetHeader(t *ui.Theme, text, muted style.Color) {
	pal := a.chrome
	ui.Row().Style(style.Width(style.Fill), style.Height(54), style.Padding(0, 16), style.Align(style.Center)).Children(func() {
		ui.Text(locales.SourceSheetTitle()).Style(style.FontSize(15), style.FontWeight(700), style.TextColor(text), style.Grow(1))
		closeBtn := ui.Box().Style(style.Width(28), style.Height(28), style.Radius(14), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(t.SurfaceHover))).Label(locales.SourceSheetDone())
		closeBtn.OnClick(func() { a.setOpen(&a.find.shown, false) })
		closeBtn.Children(func() {
			ui.Icon(icons.Close).Style(style.Width(16), style.Height(16), style.TextColor(muted))
		})
	})
	a.sourceSheetSearchRow(pal)
}

// sourceSheetSearchRow is the query and its button, under the title on the
// desktop and under the sheet's own title on a phone.
func (a *app) sourceSheetSearchRow(pal reader.Palette) {
	ui.Row().Style(style.Width(style.Fill), style.Height(38), style.Padding(0, 16, 10, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
		query := a.find.querySignal()
		field := ui.SearchField(query)
		field.OnFocus(func(on bool) {
			if on {
				a.focusPage = false
			}
		})
		field.OnChange(func() { a.find.query = query.Get() })
		field.OnSubmit(func() {
			a.find.query = query.Get()
			a.find.startSearch(a)
		})
		field.Placeholder(locales.SourceSheetSearchPlaceholder()).Label(locales.Search())
		field.Style(style.Width(style.Fill))
		searchBtn := ui.Box().Style(style.Height(32), style.Padding(0, 14), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(reader.UIColor(pal.Accent)), style.Cursor(style.CursorPointer)).
			Label(locales.Search())
		searchBtn.OnClick(func() { a.find.startSearch(a) })
		searchBtn.Children(func() {
			ui.Text(locales.Search()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(reader.UIColor(pal.OnAccent)))
		})
	})
}

func (a *app) sourceSheetFilter(t *ui.Theme, text, muted style.Color) {
	pal := a.chrome
	sources := a.registeredSourceIDs()
	labels := make([]string, 0, len(sources)+1)
	ids := make([]source.ID, 0, len(sources)+1)
	labels = append(labels, locales.SourceSheetAll())
	ids = append(ids, "")
	for _, id := range sources {
		labels = append(labels, sourceName(a, id))
		ids = append(ids, id)
	}

	ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill), style.Height(38), style.Padding(0, 12)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			for i, id := range ids {
				chosen := a.find.filter == id
				bg := t.SurfaceHover
				ink := muted
				if chosen {
					bg = reader.UIColor(pal.Accent)
					ink = reader.UIColor(pal.OnAccent)
				}
				chip := ui.Box().Style(style.Height(28), style.Padding(0, 12), style.Radius(14), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Background(bg), style.Hover(style.Background(t.SurfaceHover))).Label(labels[i])
				chip.OnClick(func() { a.find.filter = id })
				chip.Children(func() {
					ui.Text(labels[i]).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(ink))
				})
				// A settings gear for configurable or importable sources.
				if id != "" && a.sources != nil {
					_, cfg := a.sources.Configurable(id)
					_, imp := a.sources.Importer(id)
					if cfg || imp {
						gear := ui.Box().Style(style.Width(22), style.Height(22), style.Radius(11), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(t.SurfaceHover))).Label(locales.SourceSheetSettings())
						gid := id
						gear.OnClick(func() { a.showSourceSettings(gid) })
						gear.Children(func() {
							ui.Icon(icons.Gear).Style(style.Width(12), style.Height(12), style.TextColor(muted))
						})
					}
				}
			}
		})
	})
}

func (a *app) sourceSheetStatus(t *ui.Theme, muted style.Color) {
	f := a.find
	if !f.searching && len(f.statuses) == 0 && len(f.results) == 0 {
		return
	}
	ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(muted.Alpha(0.15)))
	ui.Row().Style(style.Width(style.Fill), style.Height(28), style.Padding(0, 16), style.Gap(12), style.Align(style.Center)).Children(func() {
		if f.searching {
			ui.Spinner().Style(style.Width(14), style.Height(14))
			ui.Text(locales.SourceSheetSearching()).Style(style.FontSize(11), style.TextColor(muted))
		}
		ui.Spacer()
		// Per-source status chips.
		for _, id := range a.registeredSourceIDs() {
			st, ok := f.statuses[id]
			if !ok && f.filter != "" && f.filter != id {
				continue
			}
			if !ok {
				continue
			}
			name := sourceName(a, id)
			var msg string
			switch {
			case st.err != nil:
				if errors.Is(st.err, source.ErrAuthRequired) {
					msg = locales.SourceSheetNeedsLogin(name)
				} else {
					msg = locales.SourceSheetSourceError(name, st.err.Error())
				}
			case st.elapsed > 0:
				msg = fmt.Sprintf("%s · %s", name, locales.SourceSheetElapsed(int(st.elapsed.Milliseconds())))
			default:
				msg = name
			}
			ui.Text(msg).Style(style.FontSize(10), style.TextColor(muted), style.SingleLine(true))
		}
	})
	ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(muted.Alpha(0.15)))
}

func (a *app) sourceSheetResults(t *ui.Theme, text, muted style.Color) {
	f := a.find
	rows := f.filteredResults()

	if len(rows) == 0 {
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(32), style.Gap(10)).Children(func() {
			if f.searching {
				ui.Spinner().Style(style.Width(24), style.Height(24))
			} else {
				ui.Icon(icons.Search).Style(style.Width(36), style.Height(36), style.TextColor(muted.Alpha(0.5)))
			}
			msg := locales.SourceSheetEmpty()
			switch {
			case f.filter != "" && a.sourceNotConfigured(f.filter):
				msg = locales.SourceSheetNotConfigured(sourceName(a, f.filter))
			case strings.TrimSpace(f.query) != "" && !f.searching:
				msg = locales.SourceSheetNoResults()
			}
			ui.Text(msg).Style(style.FontSize(13), style.TextColor(muted), style.TextAlign(style.Center))
		})
		return
	}

	if f.busy() {
		a.sourceDownloadBar(t, text, muted)
	} else if saved := f.saved(); saved.Path != "" {
		a.sourceDownloadDoneBar(t, text, muted)
	}

	f.list = ui.List(rows, func(r sourceRow) string {
		return string(r.book.Source) + "\x00" + r.book.Key
	}, func(r sourceRow, row ui.ListRow) {
		a.sourceResultRow(row, r, text, muted)
	}).Style(style.Grow(1), style.Padding(0, 8))
	f.list.OnActivate(func(r sourceRow) {
		f.download(a, r.book)
	})
}

func (a *app) sourceResultRow(row ui.ListRow, r sourceRow, text, muted style.Color) {
	pal := a.chrome

	book := r.book

	selected := row.Selected()
	item := ui.Box().Style(style.Width(style.Fill), style.Padding(8, 12), style.Radius(8), style.Cursor(style.CursorPointer)).Label(book.Title)
	if selected {
		item.Style(style.Background(reader.UIColor(pal.Pressed)))
	} else {
		item.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
	}

	item.Children(func() {
		ui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
			// Cover placeholder: first letter of the title.
			cover := ui.Box().Style(style.Width(44), style.Height(64), style.Radius(4), style.Background(style.Palette.Surface), style.Align(style.Center), style.Justify(style.Center))
			cover.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.4)))
			cover.Children(func() {
				label := "?"
				for _, ch := range book.Title {
					label = string(ch)
					break
				}
				ui.Text(label).Style(style.FontSize(18), style.FontWeight(600), style.TextColor(muted))
			})

			ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
				ui.Text(book.Title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(text), style.SingleLine(true))
				if book.Author != "" {
					ui.Text(book.Author).Style(style.FontSize(12), style.TextColor(muted), style.SingleLine(true))
				}
				meta := sourceMeta(a, book)
				if meta != "" {
					ui.Text(meta).Style(style.FontSize(11), style.TextColor(muted), style.SingleLine(true))
				}
				if book.Description != "" {
					desc := book.Description
					if len([]rune(desc)) > 120 {
						desc = string([]rune(desc)[:120]) + "…"
					}
					ui.Text(desc).Style(style.FontSize(11), style.TextColor(muted.Alpha(0.85)), style.MaxWidth(style.Percent(
						100)), style.MaxLines(2))
				}
			})

			if !a.find.busy() {
				dl := ui.Box().Style(style.Height(28), style.Padding(0, 12), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(reader.UIColor(pal.Accent)), style.Cursor(style.CursorPointer)).
					Label(locales.SourceSheetDownload())
				dl.OnClick(func() { a.find.download(a, book) })
				dl.Children(func() {
					// TODO(mygo 1.0): .TextColor(reader.UIColor(pal.OnAccent)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(locales.SourceSheetDownload()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(reader.UIColor(pal.OnAccent)))
				})
			}
		})
	})
}

func (a *app) sourceDownloadBar(t *ui.Theme, text, muted style.Color) {
	pal := a.chrome
	f := a.find
	prog := f.progress()
	// TODO(mygo 1.0): .Background(reader.UIColor(pal.Pressed)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Padding(10, 16), style.Gap(6), style.Background(reader.UIColor(pal.Pressed))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
			ui.Spinner().Style(style.Width(16), style.Height(16))
			ui.Text(locales.SourceSheetDownloading()).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(text), style.Grow(1))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if prog.Total > 0 {
				p := float64(prog.Done) / float64(prog.Total)
				ui.Textf("%d%%", int(p*100)).Style(style.FontSize(11), style.TextColor(muted))
			}
			// TODO(mygo 1.0): .Background(reader.UIColor(pal.Line)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			cancel := ui.Box().Style(style.Height(26), style.Padding(0, 10), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Background(reader.UIColor(pal.Line)), style.Cursor(style.CursorPointer)).Label(locales.SourceSheetCancel())
			cancel.OnClick(func() { f.cancelDownload() })
			cancel.Children(func() {
				ui.Text(locales.SourceSheetCancel()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(text))
			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if prog.Total > 0 {
			ui.ProgressBar(float64(prog.Done)/float64(prog.Total)).Style(style.Width(style.Fill), style.Height(4))
		} else {
			ui.ProgressBar(-1).Style(style.Width(style.Fill), style.Height(4))
		}
	})
}

// sourceNotConfigured reports whether id is configurable and has no saved values.
func (a *app) sourceNotConfigured(id source.ID) bool {
	if a.sources == nil || a.srcConf == nil {
		return false
	}
	cfg, ok := a.sources.Configurable(id)
	if !ok {
		return false
	}
	if len(cfg.Settings()) == 0 {
		return false
	}
	saved := a.srcConf.Get(string(id))
	hasValue := false
	for _, s := range cfg.Settings() {
		if saved[s.Key] != "" {
			hasValue = true
			break
		}
	}
	return !hasValue
}

func (a *app) sourceDownloadDoneBar(t *ui.Theme, text, muted style.Color) {
	pal := a.chrome
	saved := a.find.saved()
	// TODO(mygo 1.0): .Background(reader.UIColor(pal.Pressed)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Width(style.Fill), style.Height(40), style.Padding(0, 16), style.Gap(10), style.Align(style.Center), style.Background(reader.UIColor(pal.Pressed))).Children(func() {
		// TODO(mygo 1.0): .TextColor(reader.UIColor(pal.Accent)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icons.Check).Style(style.Width(16), style.Height(16), style.TextColor(reader.UIColor(pal.Accent)))
		ui.Text(locales.SourceSheetDownloaded(saved.Title)).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(text), style.Grow(1))
		// TODO(mygo 1.0): .Background(reader.UIColor(pal.Accent)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		openBtn := ui.Box().Style(style.Height(26), style.Padding(0, 10), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Background(reader.UIColor(pal.Accent)), style.Cursor(style.CursorPointer)).Label(locales.SourceSheetOpen())
		openBtn.OnClick(func() { a.openPath(saved.Path) })
		openBtn.Children(func() {
			// TODO(mygo 1.0): .TextColor(reader.UIColor(pal.OnAccent)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.SourceSheetOpen()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(reader.UIColor(pal.OnAccent)))
		})
	})
}

// sourceMeta builds the "source · format · size" line for a result.
func sourceMeta(a *app, book source.Book) string {
	parts := []string{locales.SourceSheetFrom(sourceName(a, book.Source))}
	if book.Format != "" {
		parts = append(parts, strings.ToUpper(book.Format))
	}
	if size := source.SizeLabel(book.Size); size != "" {
		parts = append(parts, size)
	}
	return strings.Join(parts, " · ")
}

// registeredSourceIDs returns the registered source IDs in the order the UI lists them.
func (a *app) registeredSourceIDs() []source.ID {
	if a.sources == nil {
		return nil
	}
	ids := a.sources.IDs()
	if len(ids) == 0 {
		return nil
	}
	return ids
}

// filteredResults returns the current results filtered by find.filter.
func (f *sourceSheet) filteredResults() []sourceRow {
	if f.filter == "" {
		return f.results
	}
	out := make([]sourceRow, 0, len(f.results))
	for _, r := range f.results {
		if r.book.Source == f.filter {
			out = append(out, r)
		}
	}
	return out
}

// openSheet shows the sheet and optionally pre-selects a source filter.
func (f *sourceSheet) openSheet(filter source.ID) {
	f.shown = true
	f.filter = filter
	if f.statuses == nil {
		f.statuses = make(map[source.ID]sourceStatus)
	}
}

// closeSheet clears the transient state when the modal closes.
func (f *sourceSheet) closeSheet() {
	if f.searchCancel != nil {
		f.searchCancel()
		f.searchCancel = nil
	}
	f.cancelDownload()
	f.settingsOpen = false
	f.query = ""
	f.filter = ""
	f.results = nil
	f.statuses = nil
	f.searching = false
	f.mu.Lock()
	f.downloading = false
	f.dlSaved = acquire.Saved{}
	f.dlErr = nil
	f.dlProgress = source.Progress{}
	f.mu.Unlock()
}

// busy reports whether a download is in flight.
func (f *sourceSheet) busy() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.downloading
}

// progress is the last progress a download reported.
func (f *sourceSheet) progress() source.Progress {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dlProgress
}

// saved is the book the last successful download wrote.
func (f *sourceSheet) saved() acquire.Saved {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dlSaved
}

// downloadErr is the failure of the last download, or nil.
func (f *sourceSheet) downloadErr() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dlErr
}

// sourceSheetSettings builds the settings panel for the current source.
func (a *app) sourceSheetSettings(t *ui.Theme, text, muted style.Color) {
	c := ui.Current()
	if a.find == nil || !a.find.settingsOpen {
		return
	}
	id := a.find.settingsFor
	name := sourceName(a, id)
	pal := a.chrome
	bg := reader.UIColor(pal.Popover)

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.compact() {
		// A phone shows a shop's settings as a sheet too: the form scrolls under
		// the sheet's own title, and drag or back closes it.
		a.mobileSheet(&a.find.settingsOpen, name, []float32{0.9}, func() {
			ui.ScrollView().Style(style.Width(style.Fill), style.Grow(1)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(12, 16, 16, 16), style.Gap(10)).Children(func() {
					a.sourceSettingsForm(t, text, muted)
				})
			})
		})
		return
	}

	ui.DialogBase(boolFieldSignal(&a.find.settingsOpen), func(backdrop, panel ui.Element) {
		backdrop.ObserveInput(a.watchPress).Style(style.Background(style.RGBA(0, 0, 0, 0.4)))
		sz := c.Size().Get()
		w, h := sz.Width, sz.Height
		panel.ObserveInput(a.watchPress).Style(style.Width(min(420, w-2*dialogMargin)), style.MaxHeight(h-2*dialogMargin),
			style.Radius(14), style.Background(bg),
			style.BorderWidth(1), style.BorderColor(reader.UIColor(pal.Line)), style.Shadow(style.BoxShadow{Y: 16, Blur: 40, Color: style.RGBA(0, 0, 0, 0.32)}))
		panel.Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Height(50), style.Padding(0, 16), style.Align(style.Center)).Children(func() {
				ui.Text(name).Style(style.FontSize(15), style.FontWeight(700), style.TextColor(text), style.Grow(1))
				closeBtn := ui.Box().Style(style.Width(28), style.Height(28), style.Radius(14), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.Hover(style.Background(t.SurfaceHover))).Label(locales.SourceSheetDone())
				closeBtn.OnClick(func() { a.setOpen(&a.find.settingsOpen, false) })
				closeBtn.Children(func() {
					ui.Icon(icons.Close).Style(style.Width(16), style.Height(16), style.TextColor(muted))
				})
			})

			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(muted.Alpha(0.15)))

			ui.Column().Style(style.Width(style.Fill), style.Padding(12, 16, 16, 16), style.Gap(10)).Children(func() {
				a.sourceSettingsForm(t, text, muted)
			})
		})
	})
}

func (a *app) sourceSettingsForm(t *ui.Theme, text, muted style.Color) {
	pal := a.chrome
	id := a.find.settingsFor

	// Configurable fields.
	if cfg, ok := a.sources.Configurable(id); ok {
		settings := cfg.Settings()
		if len(settings) == 0 {
			ui.Text(locales.SourceSheetNotConfigured(sourceName(a, id))).Style(style.FontSize(13), style.TextColor(muted))
		} else {
			for i := range settings {
				s := settings[i]
				ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
					ui.Text(s.Label).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(text))
					if s.Help != "" {
						ui.Text(s.Help).Style(style.FontSize(10), style.TextColor(muted))
					}
					field := ui.TextInput(a.find.settingFields[i].signal()).Placeholder(s.Placeholder).Style(style.Width(style.Fill))
					if s.Secret {
						_ = field // No password field in ui; store as plain in the value map.
					}
					_ = field
				})
				if s.Secret {
					ui.Text(locales.SourceSheetSecretNote()).Style(style.FontSize(10), style.TextColor(muted))
				}
			}
		}
	}

	// Importer buttons.
	if _, ok := a.sources.Importer(id); ok {
		ui.Row().Style(style.Gap(8), style.Padding(6, 0, 0, 0)).Children(func() {
			importBtn := ui.Box().Style(style.Height(32), style.Padding(0, 12), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(reader.UIColor(pal.Accent)), style.Cursor(style.CursorPointer)).
				Label(locales.SourceSheetImport())
			importBtn.OnClick(func() { a.importSourceDefinitions(id) })
			importBtn.Children(func() {
				ui.Text(locales.SourceSheetImport()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(reader.UIColor(pal.OnAccent)))
			})

			exportBtn := ui.Box().Style(style.Height(32), style.Padding(0, 12), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(reader.UIColor(pal.Raised)), style.Cursor(style.CursorPointer)).
				Label(locales.SourceSheetExport())
			exportBtn.OnClick(func() { a.exportSourceDefinitions(id) })
			exportBtn.Children(func() {
				ui.Text(locales.SourceSheetExport()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(text))
			})
		})
	}

	// Save / done.
	ui.Row().Style(style.Gap(8), style.Justify(style.End), style.Padding(10, 0, 0, 0)).Children(func() {
		// TODO(mygo 1.0): this handler changes a.find.settingsOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(locales.SourceSheetDone()).OnClick(func() {
			a.setOpen(&a.find.settingsOpen, false)
		})
		ui.Button(locales.SourceSheetSave()).OnClick(func() {
			a.saveSourceSettings(id)
		})
	})
}

func (a *app) showSourceSettings(id source.ID) {
	if a.find == nil {
		return
	}
	a.setOpen(&a.find.settingsOpen, true)
	a.find.settingsFor = id
	a.find.settingFields = nil
	saved := map[string]string{}
	if s := a.srcConf.Get(string(id)); s != nil {
		saved = s
	}
	if cfg, ok := a.sources.Configurable(id); ok {
		for _, s := range cfg.Settings() {
			val := saved[s.Key]
			if val == "" && s.Value != "" {
				val = s.Value
			}
			a.find.settingFields = append(a.find.settingFields, sourceSettingField{key: s.Key, value: val})
		}
	}
}

func (a *app) saveSourceSettings(id source.ID) {
	if a.find == nil {
		return
	}
	if cfg, ok := a.sources.Configurable(id); ok {
		values := make(map[string]string, len(a.find.settingFields))
		for _, f := range a.find.settingFields {
			values[f.key] = f.value
		}
		if err := cfg.Configure(values); err != nil {
			a.notifyError(locales.SourceSheetSourceError(sourceName(a, id), err.Error()))
			return
		}
		if err := a.srcConf.Set(string(id), values); err != nil {
			a.notifyError(locales.SourceSheetSourceError(sourceName(a, id), err.Error()))
			return
		}
	}
	a.setOpen(&a.find.settingsOpen, false)
}

func (a *app) importSourceDefinitions(id source.ID) {
	win := a.showWindow()
	if win == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   locales.SourceSheetImport(),
			Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			win.Update(func() {
				defer a.refresh(win)
				a.notifyError(locales.SourceSheetImportFailed(err.Error()))
			})
			return
		}
		im, ok := a.sources.Importer(id)
		if !ok {
			return
		}
		added, err := im.Import(data)
		win.Update(func() {
			defer a.refresh(win)
			if err != nil {
				a.notifyError(locales.SourceSheetImportFailed(err.Error()))
				return
			}
			if err := a.srcConf.Set(string(id), map[string]string{"definitions": string(data)}); err != nil {
				a.notifyError(locales.SourceSheetSourceError(sourceName(a, id), err.Error()))
				return
			}
			a.notify(locales.SourceSheetImported(added))
		})
	}()
}

func (a *app) exportSourceDefinitions(id source.ID) {
	win := a.showWindow()
	if win == nil {
		return
	}
	im, ok := a.sources.Importer(id)
	if !ok {
		return
	}
	go func() {
		data, err := im.Export()
		if err != nil {
			win.Update(func() {
				defer a.refresh(win)
				a.notifyError(locales.SourceSheetSourceError(sourceName(a, id), err.Error()))
			})
			return
		}
		paths, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:  win,
			Title:   locales.SourceSheetExport(),
			Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		if err := os.WriteFile(paths, data, 0o600); err != nil {
			win.Update(func() {
				defer a.refresh(win)
				a.notifyError(locales.SourceSheetSourceError(sourceName(a, id), err.Error()))
			})
		}
	}()
}

// buildSources returns the concrete source implementations. Each owns its
// transport and credentials; the registry is the only place they meet.
func buildSources() []source.Source {
	return []source.Source{
		zlib.New(zlib.Options{}),
		legado.New(legado.Options{}),
		wenku8.New(wenku8.Options{}),
	}
}

// initSources loads the source configuration, builds the registry, and
// configures each source from the saved values. Errors are logged but do not
// stop launch.
func (d *desk) initSources(srcPath string) {
	if srcPath == "" {
		if cfgDir, err := os.UserConfigDir(); err == nil {
			srcPath = filepath.Join(cfgDir, "quire", "sources.json")
		}
	}
	downloadDir := ""
	if srcPath != "" {
		downloadDir = filepath.Join(filepath.Dir(srcPath), "books")
	}

	var err error
	d.srcConf, err = sourceconf.Open(srcPath)
	if err != nil {
		log.Printf("sourceconf: %v", err)
		d.srcConf, _ = sourceconf.Open(filepath.Join(os.TempDir(), "quire-sources.json"))
	}
	if d.srcConf == nil {
		d.srcConf, _ = sourceconf.Open(filepath.Join(os.TempDir(), "quire-sources.json"))
	}

	d.sources = source.NewRegistry()
	for _, s := range buildSources() {
		if err := d.sources.Add(s); err != nil {
			log.Printf("source: %v", err)
		}
	}

	d.acq = acquire.New(acquire.Options{Dir: downloadDir, Prefix: "source-"})

	for _, s := range d.sources.All() {
		id := string(s.ID())
		values := d.srcConf.Get(id)
		if values == nil {
			values = map[string]string{}
		}
		if cfg, ok := s.(source.Configurable); ok {
			if err := cfg.Configure(values); err != nil {
				log.Printf("source %s configure: %v", id, err)
			}
		}
		if im, ok := s.(source.Importer); ok && values["definitions"] != "" {
			if _, err := im.Import([]byte(values["definitions"])); err != nil {
				log.Printf("source %s import: %v", id, err)
			}
		}
	}
}
