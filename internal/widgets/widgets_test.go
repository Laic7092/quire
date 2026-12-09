package widgets

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/laix/quire/internal/icons"
)

// The row fill is the one thing the shared pieces decide with numbers: a chosen
// row is tinted with the accent, a hovered one with the theme's hover colour, and
// a chosen row keeps its tint while the pointer is over it.
func TestRowBackgroundPicksTheStrongestState(t *testing.T) {
	var (
		hover, accent      s.Color
		plain, over        s.Color
		chosen, chosenOver s.Color
	)
	tt := ui.NewTester(func() {
		hover, accent = s.Palette.SurfaceHover, s.Palette.Accent
		plain = RowBackground(false, false)
		over = RowBackground(true, false)
		chosen = RowBackground(false, true)
		chosenOver = RowBackground(true, true)
	}, 200, 100)
	tt.Frame()

	if plain != s.Transparent {
		t.Errorf("a plain row is filled with %v, want transparent", plain)
	}
	if over != hover {
		t.Errorf("a hovered row is filled with %v, want the theme's hover %v", over, hover)
	}
	if want := accent.Alpha(0.16); chosen != want {
		t.Errorf("a chosen row is filled with %v, want the accent tint %v", chosen, want)
	}
	if chosenOver != chosen {
		t.Errorf("a chosen row under the pointer is filled with %v, want the chosen tint %v", chosenOver, chosen)
	}
}

// The panel pieces build headlessly: an empty list says what it is waiting for,
// a heading carries its label, and a toolbar glyph is named for assistive
// technology and for tests.
func TestPanelPiecesBuild(t *testing.T) {
	built := func() {
		SectionTitle("Chapters")
		Empty("Nothing here", "Open a book first")
		GlyphButton(icons.Search, "Find", "Find in the book")
		TextGlyph("Aa", "Display settings", "Themes & Settings")
		IconButton(icons.Bookmark, "Bookmark", "Bookmark this page")
		SmallButton("Reset", "Reset the settings")
	}
	tt := ui.NewTester(built, 400, 400)
	tt.Frame()
	for _, want := range []string{"Chapters", "Nothing here", "Open a book first", "Aa", "Reset"} {
		if !tt.HasText(want) {
			t.Errorf("%q is not built: %q", want, tt.Texts())
		}
	}
	for _, label := range []string{"Find", "Display settings", "Bookmark"} {
		if _, ok := tt.Find(label); !ok {
			t.Errorf("the control named %q is missing: %q", label, tt.Texts())
		}
	}
}
