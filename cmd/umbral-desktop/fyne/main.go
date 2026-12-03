// Command fyne is the pure-Go Fyne v2 desktop client entrypoint during the T-FYN-01..07
// transition before replacing cmd/umbral-desktop's Wails v3 entrypoint in T-FYN-08.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"fyne.io/fyne/v2/app"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/client"
	"github.com/ecrespo/umbral/internal/desktop"
	"github.com/ecrespo/umbral/internal/desktop/adapters/vtframe"
)

// version is set at build time with -ldflags "-X main.version=…".
var version = "0.0.0-dev"

func main() {
	if err := run(version); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ver string) error {
	a := app.NewWithID(fyneapp.AppID)
	fyneapp.ConfigureApp(a)
	w, shell := fyneapp.NewShellWindow(a, ver)

	// Set X11 WM_CLASS = io.github.ecrespo.Umbral once the native window handle is mapped
	// (REQ-PKG-004); Wayland app_id is already set from AppID by Fyne's GLFW driver.
	a.Lifecycle().SetOnStarted(func() {
		applyWindowClass(w, fyneapp.AppID)
	})

	if os.Getenv("UMBRAL_FYNE_NO_DAEMON") == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		c, err := client.Connect(ctx, client.Options{ClientKind: client.ClientKindDesktop})
		cancel()
		if err != nil {
			return fmt.Errorf("umbral-desktop: connect to umbrald: %w", err)
		}
		stream := client.NewUnboundedStream(c)
		dispatcher := fyneapp.NewDispatcher(func(ev fyneapp.Event) {
			if ws := shell.WorkspaceView(); ws != nil {
				ws.HandleEvent(ev)
			}
		})
		redial := func(ctx context.Context) (*client.Stream, error) {
			rc, rerr := client.Connect(ctx, client.Options{ClientKind: client.ClientKindDesktop, NoAutostart: true})
			if rerr != nil {
				return nil, rerr
			}
			return client.NewUnboundedStream(rc), nil
		}
		bridge := desktop.NewReconnecting(stream, redial, dispatcher, vtframe.New)
		homeDir, err := os.UserHomeDir()
		if err != nil {
			homeDir = "/"
		}
		shell.MountWorkspace(w, bridge, homeDir)
		shell.SetStatus("connected")
		_ = shell.WorkspaceView().Refresh()
		_ = shell.ApprovalsView().Refresh()
		_ = shell.MCPView().Refresh()
		defer func() {
			dispatcher.Close()
			_ = bridge.Close()
		}()
	} else {
		shell.SetStatus("standalone")
	}

	w.ShowAndRun()
	return nil
}
