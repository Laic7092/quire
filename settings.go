package main

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/laix/quire/internal/icons"
	"github.com/laix/quire/internal/reader"
	"github.com/laix/quire/locales"
)

// settingsWidth is how wide the display settings panel is, in DIPs, measured
// off Books' own "Themes & Settings" popover: 219 wide, 10 of padding, three
// theme cards a row.
const settingsWidth = 219

// settingsPanel is Apple Books' Aa: the size in a segmented row, the six papers
// as cards with their names inside them, and the rest of the settings behind
// "Customize". Every change is applied as it is made; the page follows a moment
// later, once the reader stops moving a slider.
func (a *app) settingsPanel(anchor ui.Element) {
	if !a.aaOpen {
		return
	}
	if a.compact() {
		// A phone shows the same settings as a sheet from the bottom edge: a
		// popover anchored to a control in the bar is a pointer's shape, and a
		// thumb cannot reach the top of the screen to dismiss it.
		a.mobileSheet(&a.aaOpen, locales.ThemesSettings(), []float32{0.6, 0.9}, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(10, 16, 19, 16)).Children(func() {
					a.settingsControls()
				})
			})
		})
		return
	}
	pal := a.chrome
	ui.PopoverBase(anchor, boolFieldSignal(&a.aaOpen), func(panel ui.Element) {
		// The panel hangs under the Aa, 9 DIPs below the bar, at its centre:
		// the way Books anchors its own popover.
		panel.ObserveInput(a.watchPress).Style(s.Width(settingsWidth), s.Padding(0, 10, 19, 10), s.Radius(18), s.Gap(0),
			s.Background(reader.UIColor(pal.Popover)),
			s.BorderWidth(1), s.BorderColor(reader.UIColor(pal.Line)),
			s.Shadow(s.BoxShadow{Y: 12, Blur: 34, Color: s.RGBA(0, 0, 0, 0.36)})).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(locales.ThemesSettings()).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(a.settingsMuted()))
				})
				a.settingsDivider()
				ui.Box().Style(s.Height(9))
				a.settingsControls()
			})
	}, ui.Placement{Side: ui.SideBottom, Align: s.Center, Offset: 9})
}

// settingsControls is what the panel holds, from the size row down, whether it
// is the desktop's popover or the phone's sheet.
func (a *app) settingsControls() {
	a.sizeRow()
	ui.Box().Style(s.Height(10))
	a.themeGrid()
	ui.Box().Style(s.Height(12))
	a.customRow()
	if a.aaMore {
		ui.Box().Style(s.Height(10))
		a.settingsDetail()
	}
}

// settingsMuted is the caption colour on the panel, which sits on the popover
// colour rather than on the page.
func (a *app) settingsMuted() s.Color {
	return reader.UIColor(a.chrome.Muted)
}

// settingsInk is the ink on the popover's raised controls: white-ish on the
// dark papers, nearly black on the light ones.
func (a *app) settingsInk() s.Color {
	return reader.UIColor(a.chrome.OnToolbar)
}

// sizeRow is the segmented control at the top of the panel: a smaller size and
// a larger one in one capsule, then the appearance control in its own, as
// Books draws it.
func (a *app) sizeRow() {
	pal := a.chrome
	ui.Row().Style(s.Width(s.Fill), s.Height(38), s.Gap(6)).Children(func() {
		group := ui.Row().Style(s.Height(38), s.Radius(19), s.Grow(1), s.Background(reader.UIColor(pal.Raised)), s.Align(s.Center))
		group.Children(func() {
			a.sizeCell(13, locales.SettingsSmallerText(), func() { a.changeFont(-1) })
			ui.Box().Style(s.Width(1), s.Height(20), s.Background(reader.UIColor(pal.OnToolbar).Alpha(0.30)), s.Margin(0, 0))
			a.sizeCell(21, locales.SettingsLargerText(), func() { a.changeFont(1) })
		})
		appearance := ui.Box().Style(s.Width(63), s.Height(38), s.Radius(19), s.Align(s.Center), s.Justify(s.Center), s.Background(reader.UIColor(pal.Raised)), s.Cursor(s.CursorPointer)).
			Label(locales.SettingsAppearance())
		appearance.OnClick(func() { a.aaMore = !a.aaMore })
		appearance.Children(func() {
			ui.Icon(icons.SunHorizon).Style(s.Width(17), s.Height(17), s.TextColor(a.settingsInk()))
		})
	})
}

// sizeCell is one half of the size control: a letter at the size it stands for.
func (a *app) sizeCell(size float32, label string, onClick func()) {
	pal := a.chrome
	cell := ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(reader.UIColor(pal.Hover)))).Label(label)
	cell.OnClick(onClick)
	cell.Children(func() {
		ui.Text("A").Style(s.FontSize(size), s.TextColor(a.settingsInk()))
	})
}

// themeLabel is the name of a paper in the language the app shows. The papers
// are the reader's own, so the reader names them; the catalogs say the names.
func themeLabel(t reader.Theme) string {
	switch t {
	case reader.ThemeQuiet:
		return locales.ThemeQuiet()
	case reader.ThemePaper:
		return locales.ThemePaper()
	case reader.ThemeBold:
		return locales.ThemeBold()
	case reader.ThemeCalm:
		return locales.ThemeCalm()
	case reader.ThemeFocus:
		return locales.ThemeFocus()
	}
	return locales.ThemeOriginal()
}

// themeGrid is the papers: three cards a row, each printed in its own colours,
// with its "Aa" and its name inside, and a ring around the one being read.
func (a *app) themeGrid() {
	ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(7)).Children(func() {
		for _, theme := range reader.ThemeOrder {
			a.themeCard(theme)
		}
	})
}

func (a *app) themeCard(theme reader.Theme) {
	c := ui.Current()
	pal := reader.ForTheme(theme)
	// The theme's own darkness is read once for this card: the settings panel
	// is made again as the paper changes (see a.changed).
	dark := ui.Untrack(func() bool { return c.Theme().Dark })
	chosen := a.paperTheme(dark) == theme
	card := ui.Column().Style(s.Height(55), s.Radius(12), s.Background(reader.UIColor(pal.Paper)), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(themeLabel(theme))
	switch {
	case chosen:
		// The ring is the paper's own ink, so it reads on white and on
		// graphite alike, one step thicker than the card's edge.
		card.Style(s.BorderWidth(1), s.BorderColor(reader.UIColor(pal.Ink)))
	case theme.Dark():
		// A dark card needs an edge of its own to sit on the popover.
		card.Style(s.BorderWidth(1), s.BorderColor(reader.UIColor(pal.OnToolbar).Alpha(0.22)))
	}
	card.OnClick(func() { a.setTheme(theme) })
	card.Children(func() {
		ui.Column().Style(s.Gap(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text("Aa").Style(s.FontSize(24), s.TextColor(reader.UIColor(pal.Ink)))
			ui.Text(themeLabel(theme)).Style(s.FontSize(10), s.TextColor(reader.UIColor(pal.Ink)))
		})
	})
}

// settingsDivider is the hairline under the panel's title, and between the
// settings "Customize" opens.
func (a *app) settingsDivider() {
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(reader.UIColor(a.chrome.Line)))
}

// customRow is the foot of the panel: the way to the sizes, the leading, the
// face and the margins, as Books puts "Customize" under its themes.
func (a *app) customRow() {
	pal := a.chrome
	row := ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Align(s.Center), s.Justify(s.Center), s.Gap(7), s.Radius(12), s.Background(reader.UIColor(pal.Raised)), s.Cursor(s.CursorPointer)).Label(locales.SettingsCustomize())
	row.OnClick(func() { a.aaMore = !a.aaMore })
	row.Children(func() {
		ui.Icon(icons.Gear).Style(s.Width(13), s.Height(13), s.TextColor(a.settingsInk()))
		ui.Text(locales.SettingsCustomize()).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(a.settingsInk()))
	})
}

// settingsDetail is what "Customize" opens: the size, the leading and the
// margins as sliders, the face and the alignment as pairs, and two pages or one.
func (a *app) settingsDetail() {
	a.sliderRow(locales.SettingsSize(), fmt.Sprintf("%.0f", a.opts.FontSize), &a.uiSize,
		reader.MinFontSize, reader.MaxFontSize, func() {
			a.setOptions(withFontSize(a.opts, round(float32(a.uiSize), 1)))
		})
	a.sliderRow(locales.SettingsLeading(), fmt.Sprintf("%.2f", a.opts.LineHeight), &a.uiLeading,
		reader.MinLeading, reader.MaxLeading, func() {
			o := a.opts
			o.LineHeight = round(float32(a.uiLeading), 0.05)
			a.setOptions(o)
		})
	a.sliderRow(locales.SettingsMargins(), fmt.Sprintf("%.0f", a.opts.Margin), &a.uiMargin,
		reader.MinMargin, reader.MaxMargin, func() {
			o := a.opts
			o.Margin = round(float32(a.uiMargin), 1)
			a.setOptions(o)
		})
	face := 0
	if a.opts.Font == reader.FontSans {
		face = 1
	}
	a.choose(locales.SettingsTypeface(), face, func(choice int) {
		o := a.opts
		o.Font = reader.FontSerif
		if choice == 1 {
			o.Font = reader.FontSans
		}
		a.setOptions(o)
	}, locales.SettingsSerif(), locales.SettingsSans())
	align := 0
	if !a.opts.Justify {
		align = 1
	}
	a.choose(locales.SettingsAlignment(), align, func(choice int) {
		o := a.opts
		o.Justify = choice == 0
		a.setOptions(o)
	}, locales.SettingsJustified(), locales.SettingsLeft())
	// The switch writes the setting itself, so the comparison setOptions makes
	// would see no change: save it and lay the sheet out again here.
	// The row is the control, as Books lets the whole line be pressed; the
	// pill at its right shows the state.
	a.switchRow(locales.SettingsTwoPages(), a.opts.Spread, func(on bool) {
		a.opts.Spread = on
		a.savePrefs()
		a.layW, a.layH = 0, 0
	})
	// The turn is a pair like the face and the alignment: sliding pages, or one
	// page fading into the next. It changes no layout, so it is saved as it is
	// picked and the next turn follows it.
	turn := 0
	if a.opts.Turn == reader.TurnFade {
		turn = 1
	}
	a.choose(locales.SettingsTurn(), turn, func(choice int) {
		t := reader.TurnSlide
		if choice == 1 {
			t = reader.TurnFade
		}
		a.setTurn(t)
	}, locales.SettingsTurnSlide(), locales.SettingsTurnFade())
	// Scrolling reads the book as one column. It is a layout mode, so it goes
	// through setOptions like the type settings: the sheet follows once the
	// reader stops pressing.
	a.switchRow(locales.SettingsScrolling(), a.opts.Scroll, func(on bool) {
		o := a.opts
		o.Scroll = on
		a.setOptions(o)
	})
	ui.Button(locales.SettingsReset()).OnClick(func() {
		a.setOptions(reader.DefaultOptions())
		a.syncSettingsFields()
	})
}

// switchRow is a setting that is on or off, drawn as the line Books has: the name
// at the left and a pill at the right, the whole row pressable.
func (a *app) switchRow(label string, on bool, onSet func(bool)) {
	pal := a.chrome
	row := ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Align(s.Center), s.Gap(6), s.Radius(6), s.Cursor(s.CursorPointer), s.Hover(s.Background(reader.UIColor(pal.Hover)))).Label(label)
	row.OnClick(func() { onSet(!on) })
	row.Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.TextColor(a.settingsMuted()))
		ui.Spacer()
		trackBg := reader.UIColor(pal.Line)
		if on {
			trackBg = reader.UIColor(pal.Accent)
		}
		track := ui.Box().Style(s.Width(32), s.Height(18), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.Background(trackBg))
		track.Children(func() {
			knob := ui.Box().Style(s.Width(14), s.Height(14), s.Radius(7), s.Background(reader.UIColor(pal.Popover)))
			if on {
				knob.Style(s.MarginStart(14))
			} else {
				knob.Style(s.MarginEnd(14))
			}
		})
	})
}

// choose is a pair of settings that exclude each other, drawn as the panel's own
// segmented control rather than a button: the chosen half is filled, as Books
// fills the size row at the top. It takes *choice, and reports whether it moved.
func (a *app) choose(label string, chosen int, onPick func(int), labels ...string) {
	pal := a.chrome
	ui.Column().Style(s.Gap(2)).Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.TextColor(a.settingsMuted()))
		ui.Row().Style(s.Width(s.Fill), s.Height(25), s.Radius(7), s.Padding(2), s.Gap(2), s.Background(reader.UIColor(pal.Raised))).Label(label).Children(func() {
			for i, name := range labels {
				i, name := i, name
				cell := ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Label(name)
				ink := a.settingsMuted()
				if i == chosen {
					cell.Style(s.Background(reader.UIColor(pal.Hover)))
					ink = reader.UIColor(pal.Text)
				}
				cell.Children(func() {
					ui.Text(name).Style(s.FontSize(11), s.TextColor(ink))
				})
				cell.OnClick(func() {
					if chosen != i {
						onPick(i)
					}
				})
			}
		})
	})
}

// round is v snapped to the nearest multiple of step, so a slider that reports
// tenths does not leave a size of 18.000001 behind.
func round(v, step float32) float32 {
	if step <= 0 {
		return v
	}
	return float32(int(v/step+0.5)) * step
}

// withFontSize is o with another size, for the size control and the sliders.
func withFontSize(o reader.Options, size float32) reader.Options {
	o.FontSize = size
	return o
}

// syncSettingsFields copies the settings into the sliders' own values. It runs
// when the panel opens and after a change made elsewhere, never every frame: the
// sliders write their value as the reader drags them.
func (a *app) syncSettingsFields() {
	a.uiSize = float64(a.opts.FontSize)
	a.uiLeading = float64(a.opts.LineHeight)
	a.uiMargin = float64(a.opts.Margin)
}

// sliderRow is one labelled slider of the panel: its name, its value, and the
// slider itself, which calls changed when the reader moves it.
func (a *app) sliderRow(label, value string, v *float64, lo, hi float64, changed func()) {
	muted := a.settingsMuted()
	ui.Column().Style(s.Gap(1)).Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.FontSize(11), s.TextColor(muted), s.Grow(1))
			ui.Text(value).Style(s.FontSize(11), s.TextColor(muted))
		})
		sig := floatFieldSignal(v)
		slider := ui.Slider(sig, lo, hi).Label(label)
		slider.OnChange(func() {
			*v = sig.Get()
			changed()
		})
	})
}
