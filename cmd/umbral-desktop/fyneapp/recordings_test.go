package fyneapp_test

import (
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

// TestDesktopRecordingToggleAndManager_REQ_REC_004 verifies that the top-bar ● REC button
// toggles recording start/stop and that the Recordings manager dialog opens and lists recordings.
func TestDesktopRecordingToggleAndManager_REQ_REC_004(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	fb := newFakeBridge()
	shell.MountWorkspace(w, fb, t.TempDir())

	recBtn := shell.StatusBar().RecordingButton()
	if recBtn == nil {
		t.Fatal("RecordingButton() is nil")
	}
	test.Tap(recBtn)
	if shell.ActiveRecordingID() == "" {
		t.Fatal("tapping ● REC did not start a recording")
	}

	// Open the Recordings manager dialog.
	listBtn := shell.StatusBar().RecordingsListButton()
	if listBtn == nil {
		t.Fatal("RecordingsListButton() is nil")
	}
	test.Tap(listBtn)
	if !shell.RecordingsDialogOpen() {
		t.Fatal("tapping Recordings did not open manager dialog")
	}
	shell.CloseRecordingsDialog()

	// Tap again to stop the active recording.
	test.Tap(recBtn)
	if shell.ActiveRecordingID() != "" {
		t.Fatalf("second tap did not stop recording; active=%q", shell.ActiveRecordingID())
	}
}
