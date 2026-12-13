// Command umbral-desktop is the pure-Go Fyne v2 desktop client: a thin window over
// `umbrald`'s published protocol holding nothing the daemon does not (REQ-DSK-001, REQ-DSK-004,
// DD-001, ADR-0003).
//
// It is a module of its own so Fyne's OpenGL/X11/Wayland cgo dependencies reach neither the
// daemon's build nor its gates; it is built in CI and in `packaging/desktop/Dockerfile` with
// zero WebKitGTK or WebView2 dependency.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/client"
	"github.com/ecrespo/umbral/internal/desktop"
	"github.com/ecrespo/umbral/internal/desktop/adapters/vtframe"
)

// version is set at build time with -ldflags "-X main.version=…".
var version = "0.0.0-dev"

func main() {
	if err := run(desktop.ResolveVersion(version)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ver string) error {
	smokeMarker := os.Getenv("UMBRAL_DESKTOP_SMOKE")
	smokeMCP := os.Getenv("UMBRAL_DESKTOP_SMOKE_MCP")
	if smokeMarker != "" {
		if _, err := fyneapp.ValidateSmokeMarker(smokeMarker); err != nil {
			return err
		}
	}

	a := app.NewWithID(fyneapp.AppID)
	fyneapp.ConfigureApp(a)
	w, shell := fyneapp.NewShellWindow(a, ver)

	var bridge *desktop.Bridge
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
		bridge = desktop.NewReconnecting(stream, redial, dispatcher, vtframe.New)
		homeDir, err := os.UserHomeDir()
		if err != nil {
			homeDir = "/"
		}
		shell.MountWorkspace(w, bridge, homeDir)
		obsCtx, stopObs := context.WithCancel(context.Background())
		shell.WorkspaceView().StartSplitObserver(obsCtx)
		shell.SetStatus("connected")
		_ = shell.WorkspaceView().EnsureInitialWorkspace()
		_ = shell.ThreadsView().Refresh(shell.WorkspaceView().FocusedWorkspaceID())
		_ = shell.ThreadsView().RefreshModels(false)
		_ = shell.ApprovalsView().Refresh()
		_ = shell.MCPView().Refresh()
		_ = shell.SkillsView().Refresh()
		defer func() {
			stopObs()
			if tv := shell.ThreadsView(); tv != nil {
				tv.StopMedia()
				tv.FlushDrafts()
			}
			dispatcher.Close()
			_ = bridge.Close()
		}()
	} else {
		shell.SetStatus("standalone")
	}

	smokeDone := make(chan error, 1)
	// Set X11 WM_CLASS = io.github.ecrespo.Umbral once the native window handle is mapped
	// (REQ-PKG-004); Wayland app_id is already set from AppID by Fyne's GLFW driver.
	a.Lifecycle().SetOnStarted(func() {
		applyWindowClass(w, fyneapp.AppID)
		if smokeMarker != "" && bridge != nil {
			go func() {
				// Allow one beat for the X11 WM_CLASS property to settle for xwininfo.
				time.Sleep(200 * time.Millisecond)
				err := fyneapp.RunSmoke(context.Background(), shell, bridge, fyneapp.SmokeConfig{
					Marker:  smokeMarker,
					MCPName: smokeMCP,
					OnLog:   func(msg string) { log.Print(msg) },
				})
				if err != nil {
					log.Printf("smoke: %v", err)
				}
				smokeDone <- err
				fyne.Do(a.Quit)
			}()
		} else if !fyneapp.ShouldSuppressOnboarding(os.Args[1:], os.Getenv) && bridge != nil {
			go shell.MaybeShowOnboarding()
		}
	})

	w.ShowAndRun()
	select {
	case err := <-smokeDone:
		return err
	default:
		return nil
	}
}
