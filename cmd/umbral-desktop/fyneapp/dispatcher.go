package fyneapp

import (
	"sync"

	"fyne.io/fyne/v2"
)

// Event is one daemon or frame event delivered from internal/desktop.Bridge to the Fyne UI.
type Event struct {
	Name string
	Data any
}

// Dispatcher implements internal/desktop/ports.Emitter and marshals every callback onto
// Fyne's main UI thread via fyne.Do (REQ-DSK-004).
type Dispatcher struct {
	mu      sync.RWMutex
	closed  bool
	handler func(Event)
}

// NewDispatcher creates a thread-safe bridge event dispatcher.
func NewDispatcher(handler func(Event)) *Dispatcher {
	return &Dispatcher{handler: handler}
}

// Emit schedules ev for delivery on Fyne's UI thread. Safe to call from any goroutine.
func (d *Dispatcher) Emit(name string, data any) {
	d.mu.RLock()
	closed := d.closed
	h := d.handler
	d.mu.RUnlock()
	if closed || h == nil {
		return
	}
	ev := Event{Name: name, Data: data}
	fyne.Do(func() {
		d.mu.RLock()
		stillOpen := !d.closed
		cb := d.handler
		d.mu.RUnlock()
		if !stillOpen || cb == nil {
			return
		}
		cb(ev)
	})
}

// Close stops further event delivery to the UI handler.
func (d *Dispatcher) Close() {
	d.mu.Lock()
	d.closed = true
	d.handler = nil
	d.mu.Unlock()
}
