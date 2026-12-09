package main

import (
	"github.com/egoist/mygo/ui"
)

// uiServices is the small set of window services the app keeps from the last
// frame: the clipboard, the browser and a redraw request. MyGo 1.0 exposes
// these on the window's Context instead of one Services value.
type uiServices struct {
	a *app
	c *ui.Context
}

func (s uiServices) Invalidate() {
	if s.a != nil && s.a.win != nil {
		s.a.win.Invalidate()
	}
}

func (s uiServices) WriteClipboard(text string) {
	if s.c != nil {
		s.c.Clipboard().SetText(text)
	}
}

func (s uiServices) OpenURL(url string) {
	if s.c != nil {
		s.c.OpenURL(url)
	}
}
