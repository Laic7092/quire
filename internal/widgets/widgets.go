// Package widgets holds the small pieces of chrome the reader's panels share:
// icon buttons, section headers and the empty message every list falls back to.
//
// They are thin wrappers over package ui, so the app keeps one look: a borderless
// button that shows only an icon, a muted line where a list has no rows, and a
// row that reacts to hover and to being chosen.
package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// IconButton is a button showing only an icon. label names it for assistive
// technology and for tests; tip is its tooltip.
func IconButton(icon *ui.SVG, label, tip string) ui.Element {
	b := ui.Button("").Label(label).Style(s.Padding(6), s.Radius(6)).KeepFocus()
	if tip != "" {
		b = b.Tooltip(tip)
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(18), s.Height(18))
	})
	return b
}

// GlyphButton is a toolbar glyph: no button surface, only the icon, with a
// soft wash under the pointer — the way a Mac toolbar behaves. label names it
// for assistive technology and for tests; tip is its tooltip.
func GlyphButton(icon *ui.SVG, label, tip string) ui.Element {
	return glyph(label, tip, func() {
		ui.Icon(icon).Style(s.Width(17), s.Height(17))
	})
}

// TextGlyph is GlyphButton for a toolbar control that is its own label, as
// Books writes the display settings as "Aa".
func TextGlyph(text, label, tip string) ui.Element {
	return glyph(label, tip, func() {
		ui.Text(text).Style(s.FontSize(13), s.FontWeight(600))
	})
}

// glyph builds the hoverable, borderless control both of the above share.
func glyph(label, tip string, fn func()) ui.Element {
	b := ui.Box().Style(s.Padding(5, 7), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Label(label).KeepFocus()
	if tip != "" {
		b.Tooltip(tip)
	}
	b.Children(fn)
	return b
}

// SmallButton is a compact text button for a toolbar: the room of a text button
// without the padding of a dialog's.
func SmallButton(label, tip string) ui.Element {
	b := ui.Button(label).Style(s.Padding(5, 10), s.Radius(6)).KeepFocus()
	if tip != "" {
		b = b.Tooltip(tip)
	}
	return b
}

// Empty is the message a panel shows where it has no rows: centered, muted, and
// a little below the middle so it does not move as rows arrive.
func Empty(message, hint string) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(6)).Children(func() {
		ui.Text(message).Style(s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
		if hint != "" {
			ui.Text(hint).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.MaxWidth(240))
		}
	})
}

// SectionTitle is the small uppercase-looking label above a list of rows.
func SectionTitle(text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.Padding(4, 2))
}

// RowBackground is the fill of a row that the pointer is over or that is
// chosen: the theme's hover colour, or a tint of the accent for the choice.
func RowBackground(hovered, chosen bool) s.Color {
	switch {
	case chosen:
		return s.Palette.Accent.Alpha(0.16)
	case hovered:
		return s.Palette.SurfaceHover
	}
	return s.Transparent
}
