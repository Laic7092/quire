package main

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

// boolFields keeps one signal per boolean field that an element needs a
// signal for, such as a sheet's open state. The field stays the app's own
// state; the signal is the form the retained UI reads and writes.
var boolFields sync.Map // map[*bool]*ui.Signal[bool]

func boolFieldSignal(p *bool) *ui.Signal[bool] {
	if v, ok := boolFields.Load(p); ok {
		sig := v.(*ui.Signal[bool])
		if sig.Peek() != *p {
			sig.Set(*p)
		}
		return sig
	}
	sig := ui.NewSignal(*p)
	// The widget writes the signal; the field follows it on the next frame,
	// which is what the app's own reads see (see syncFields). A watch would be
	// disposed with the element that asked for it, and a sheet's close outlives
	// nobody: the layer it closed.
	fieldSyncs = append(fieldSyncs, func() bool {
		if v := sig.Peek(); v != *p {
			*p = v
			return true
		}
		return false
	})
	boolFields.Store(p, sig)
	return sig
}

// fieldSyncs are the fields behind a widget's signal, in the order they were
// made: syncFields brings the fields up to what the widgets say.
var fieldSyncs []func() bool

// syncFields moves the fields to what the widgets bound to them say, and
// reports whether any moved — a sheet closed, a panel put away — so the window
// can show it.
func syncFields() bool {
	moved := false
	for _, sync := range fieldSyncs {
		if sync() {
			moved = true
		}
	}
	return moved
}

// floatFields keeps one signal per float field a slider binds to.
var floatFields sync.Map // map[*float64]*ui.Signal[float64]

func floatFieldSignal(p *float64) *ui.Signal[float64] {
	if v, ok := floatFields.Load(p); ok {
		sig := v.(*ui.Signal[float64])
		if sig.Peek() != *p {
			sig.Set(*p)
		}
		return sig
	}
	sig := ui.NewSignal(*p)
	fieldSyncs = append(fieldSyncs, func() bool {
		if v := sig.Peek(); v != *p {
			*p = v
			return true
		}
		return false
	})
	floatFields.Store(p, sig)
	return sig
}

// setOpen moves a sheet's or a dialog's open state: the app's field, and the
// signal the layer reads, so the layer closes on the click rather than on the
// next build that happens to look at the field.
func (a *app) setOpen(p *bool, v bool) {
	println("setOpen", v, "was", *p)
	*p = v
	// The signal is the form the layer reads, made the first time the layer is
	// built: before that, and with no window, the field is all there is.
	if sig, ok := boolFields.Load(p); ok && sig.(*ui.Signal[bool]).Peek() != v {
		sig.(*ui.Signal[bool]).Set(v)
	}
	a.changed()
}
