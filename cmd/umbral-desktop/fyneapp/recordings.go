package fyneapp

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// ActiveRecordingID returns the currently active recording ID, or "" if idle (REQ-REC-004).
func (s *Shell) ActiveRecordingID() string { return s.activeRecID }

// ToggleRecording starts recording the focused terminal session and/or active thread, or stops
// the active recording when one is running (REQ-REC-004).
func (s *Shell) ToggleRecording() error {
	if s.recBridge == nil {
		return nil
	}
	if s.activeRecID != "" {
		rec, err := s.recBridge.RecordingStop(s.activeRecID)
		if err != nil {
			if s.status != nil {
				s.status.ShowError(err)
			}
			return err
		}
		s.activeRecID = ""
		s.activeRecStart = 0
		s.syncRecordingChrome()
		if s.status != nil {
			s.status.SetStatus(fmt.Sprintf("recording stopped: %s (%.1fs)", SanitizeLine(rec.ID, 40), float64(rec.DurationMS)/1000.0))
		}
		return nil
	}

	var sessionID, threadID, wsID string
	if s.workspace != nil {
		wsID = s.workspace.FocusedWorkspaceID()
		sessionID = s.workspace.FocusedSessionID()
	}
	if s.threads != nil {
		threadID = s.threads.ActiveThreadID()
	}
	title := "Desktop session " + time.Now().Format("2006-01-02 15:04")
	rec, err := s.recBridge.RecordingStart(sessionID, threadID, wsID, title)
	if err != nil {
		if s.status != nil {
			s.status.ShowError(err)
		}
		return err
	}
	s.activeRecID = rec.ID
	s.activeRecStart = rec.StartedAt
	s.syncRecordingChrome()
	if s.status != nil {
		s.status.SetStatus("recording started: " + SanitizeLine(rec.ID, 40))
	}
	return nil
}

// HandleRecordingStateChanged updates top-bar indicator state from `recording.state_changed` events.
func (s *Shell) HandleRecordingStateChanged(raw []byte) {
	var ev struct {
		RecordingID string `json:"recording_id"`
		State       string `json:"state"`
		Deleted     bool   `json:"deleted"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		return
	}
	fyne.Do(func() {
		if ev.Deleted || ev.State == "stopped" {
			if s.activeRecID == ev.RecordingID {
				s.activeRecID = ""
				s.activeRecStart = 0
			}
		} else if ev.State == "recording" {
			s.activeRecID = ev.RecordingID
		}
		s.syncRecordingChrome()
	})
}

func (s *Shell) syncRecordingChrome() {
	if s.status == nil {
		return
	}
	tr := s.i18n
	if tr == nil {
		tr = NewTranslator(langEN)
	}
	if s.activeRecID != "" {
		s.status.SetRecordingState(true, tr.T("rec.stop"), tr.T("rec.manager"))
	} else {
		s.status.SetRecordingState(false, tr.T("rec.start"), tr.T("rec.manager"))
	}
}

// ShowRecordingsDialog opens a localized dialog listing recordings with pause/resume/export/delete actions.
func (s *Shell) ShowRecordingsDialog() {
	if s.window == nil || s.recBridge == nil {
		return
	}
	tr := s.i18n
	if tr == nil {
		tr = NewTranslator(langEN)
	}
	items, err := s.recBridge.RecordingList()
	if err != nil {
		if s.status != nil {
			s.status.ShowError(err)
		}
		return
	}

	listBox := container.NewVBox()
	if len(items) == 0 {
		listBox.Add(widget.NewLabel(tr.T("rec.empty")))
	} else {
		for _, r := range items {
			rec := r
			summary := fmt.Sprintf("%s [%s · %s · %.1fs · %d redactions]",
				SanitizeLine(rec.ID, 36), SanitizeLine(rec.Kind, 12), SanitizeLine(rec.State, 12),
				float64(rec.DurationMS)/1000.0, rec.RedactionCount)
			titleLbl := widget.NewLabelWithStyle(summary, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			btns := []fyne.CanvasObject{}
			switch rec.State {
			case "recording":
				btns = append(btns, widget.NewButton(tr.T("rec.pause"), func() {
					_, _ = s.recBridge.RecordingPause(rec.ID)
				}))
			case progressPaused:
				btns = append(btns, widget.NewButton(tr.T("rec.resume"), func() {
					_, _ = s.recBridge.RecordingResume(rec.ID)
				}))
			}
			exportMD := widget.NewButton(tr.T("rec.export_md"), func() {
				out := filepath.Join(s.recHomeDir, rec.ID+".md")
				res, expErr := s.recBridge.RecordingExport(rec.ID, "markdown", out)
				if expErr != nil && s.status != nil {
					s.status.ShowError(expErr)
					return
				}
				if s.status != nil {
					s.status.SetStatus("exported: " + SanitizeLine(res.OutputPath, 140))
				}
			})
			exportCast := widget.NewButton(tr.T("rec.export_cast"), func() {
				out := filepath.Join(s.recHomeDir, rec.ID+".cast")
				res, expErr := s.recBridge.RecordingExport(rec.ID, "cast", out)
				if expErr != nil && s.status != nil {
					s.status.ShowError(expErr)
					return
				}
				if s.status != nil {
					s.status.SetStatus("exported: " + SanitizeLine(res.OutputPath, 140))
				}
			})
			delBtn := widget.NewButton(tr.T("rec.delete"), func() {
				if err := s.recBridge.RecordingDelete(rec.ID); err != nil && s.status != nil {
					s.status.ShowError(err)
				}
			})
			btns = append(btns, exportMD, exportCast, delBtn)
			listBox.Add(container.NewVBox(titleLbl, container.NewHBox(btns...), widget.NewSeparator()))
		}
	}

	scroll := container.NewVScroll(listBox)
	scroll.SetMinSize(fyne.NewSize(560, 320))
	d := dialog.NewCustom(tr.T("rec.manager"), tr.T("about.close"), scroll, s.window)
	s.recDialog = d
	s.recDialogOpen = true
	d.SetOnClosed(func() {
		s.recDialogOpen = false
		s.recDialog = nil
	})
	d.Show()
}

// RecordingsDialogOpen reports whether the Recordings manager dialog is currently visible.
func (s *Shell) RecordingsDialogOpen() bool { return s.recDialogOpen }

// CloseRecordingsDialog hides the Recordings manager dialog if open.
func (s *Shell) CloseRecordingsDialog() {
	if s.recDialog != nil {
		d := s.recDialog
		s.recDialog = nil
		s.recDialogOpen = false
		d.Hide()
	}
}
