package fyneapp_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDispatcherMarshalsBridgeEventsOntoFyneMainThread_REQ_DSK_004(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	const workers = 16
	const perWorker = 25
	const total = workers * perWorker

	var received atomic.Int64
	done := make(chan struct{})

	d := fyneapp.NewDispatcher(func(ev fyneapp.Event) {
		if ev.Name != desktop.EventDaemon && ev.Name != desktop.EventFrame {
			t.Errorf("unexpected event name %q", ev.Name)
		}
		if received.Add(1) == total {
			close(done)
		}
	})

	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range perWorker {
				name := desktop.EventDaemon
				if (id+i)%2 == 0 {
					name = desktop.EventFrame
				}
				d.Emit(name, id*1000+i)
			}
		}(w)
	}
	wg.Wait()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for dispatched events: got %d/%d", received.Load(), total)
	}

	// Closing stops subsequent events cleanly without panicking.
	d.Close()
	d.Emit(desktop.EventDisconnected, "after-close")
	if got := received.Load(); got != total {
		t.Fatalf("received %d events after Close, want %d", got, total)
	}
}
