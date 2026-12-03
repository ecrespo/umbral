package fyneapp_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func TestFileTreeReadAndSaveLock_REQ_DSK_003(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	var writeReqs []map[string]any
	writeCount := 0

	fb := newFakeBridge()
	fb.handlers["worktree.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[
			{"id":"wtr_a","branch":"branch-a","state":"active","thread_id":"thr_a"},
			{"id":"wtr_b","branch":"branch-b","state":"active","thread_id":"thr_b"}
		]}`), nil
	}
	fb.handlers["worktree.files"] = func(params json.RawMessage) (json.RawMessage, error) {
		var req struct {
			WorktreeID string `json:"worktree_id"`
		}
		_ = json.Unmarshal(params, &req)
		if req.WorktreeID != "wtr_b" {
			t.Errorf("worktree.files worktree_id = %q, want wtr_b (matching active thread)", req.WorktreeID)
		}
		return json.RawMessage(`{
			"truncated":true,
			"items":[
				{"path":"src/main.go","status":"modified"},
				{"path":"src/deleted.go","status":"deleted"},
				{"path":"README.md","status":""},
				{"path":"assets/logo.bin","status":"added"}
			]
		}`), nil
	}
	fb.handlers["worktree.read_file"] = func(params json.RawMessage) (json.RawMessage, error) {
		var req struct {
			WorktreeID string `json:"worktree_id"`
			Path       string `json:"path"`
		}
		_ = json.Unmarshal(params, &req)
		switch req.Path {
		case "README.md":
			return json.RawMessage(`{"path":"README.md","content":"# Umbral\n","sha256":"sha_ro","size_bytes":9,"editable":false,"binary":false}`), nil
		case "assets/logo.bin":
			return json.RawMessage(`{"path":"assets/logo.bin","content":null,"sha256":"sha_bin","size_bytes":256,"editable":false,"binary":true}`), nil
		case "src/main.go":
			return json.RawMessage(`{"path":"src/main.go","content":"package main\n","sha256":"sha_1","size_bytes":13,"editable":true,"binary":false}`), nil
		default:
			return nil, errors.New("not found")
		}
	}
	fb.handlers["worktree.write_file"] = func(params json.RawMessage) (json.RawMessage, error) {
		var m map[string]any
		_ = json.Unmarshal(params, &m)
		writeReqs = append(writeReqs, m)
		writeCount++
		if writeCount == 1 {
			return json.RawMessage(`{"sha256":"sha_2"}`), nil
		}
		return nil, errors.New("CONFLICT: file changed on disk")
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	fv := fyneapp.NewFilesView(fb, sb)

	if err := fv.Refresh("w1", "thr_b"); err != nil {
		t.Fatalf("FilesView.Refresh() error: %v", err)
	}
	if fv.ActiveWorktreeID() != "wtr_b" {
		t.Fatalf("ActiveWorktreeID() = %q, want wtr_b", fv.ActiveWorktreeID())
	}
	if !fv.Truncated() {
		t.Fatal("Truncated() = false, want true")
	}

	// Verify hierarchical tree structure and changed markers.
	rootChildren := fv.TreeChildren("")
	wantRoot := []string{"assets", "src", "README.md"}
	if strings.Join(rootChildren, ",") != strings.Join(wantRoot, ",") {
		t.Fatalf("root children = %v, want %v", rootChildren, wantRoot)
	}
	srcChildren := fv.TreeChildren("src")
	wantSrc := []string{"src/deleted.go", "src/main.go"}
	if strings.Join(srcChildren, ",") != strings.Join(wantSrc, ",") {
		t.Fatalf("src children = %v, want %v", srcChildren, wantSrc)
	}
	if lbl := fv.FileLabel("src/main.go"); !strings.Contains(lbl, "[M]") || !strings.Contains(lbl, "main.go") {
		t.Fatalf("FileLabel(src/main.go) = %q, want [M] main.go", lbl)
	}
	if lbl := fv.FileLabel("src/deleted.go"); !strings.Contains(lbl, "[D]") {
		t.Fatalf("FileLabel(src/deleted.go) = %q, want [D]", lbl)
	}

	// Deleted file cannot be opened and must not send worktree.read_file.
	if err := fv.OpenFile("src/deleted.go"); err == nil {
		t.Fatal("OpenFile on deleted file should return error")
	}
	if fb.callCount("worktree.read_file") != 0 {
		t.Fatalf("expected 0 worktree.read_file calls for deleted file, got %d", fb.callCount("worktree.read_file"))
	}

	// Read-only file opens non-editable and refuses Save locally.
	if err := fv.OpenFile("README.md"); err != nil {
		t.Fatalf("OpenFile(README.md) error: %v", err)
	}
	if fv.IsEditable() {
		t.Fatal("README.md should be read-only")
	}
	if err := fv.Save(); err == nil {
		t.Fatal("Save() on read-only file should fail locally")
	}
	if len(writeReqs) != 0 {
		t.Fatalf("expected 0 write_file calls for read-only file, got %d", len(writeReqs))
	}

	// Binary file opens non-editable and refuses Save locally.
	if err := fv.OpenFile("assets/logo.bin"); err != nil {
		t.Fatalf("OpenFile(assets/logo.bin) error: %v", err)
	}
	if fv.IsEditable() || fv.Save() == nil {
		t.Fatal("binary file should not be editable or saveable")
	}

	// Editable file inside worktree opens, saves with expected_sha256, updates sha256, and surfaces CONFLICT.
	if err := fv.OpenFile("src/main.go"); err != nil {
		t.Fatalf("OpenFile(src/main.go) error: %v", err)
	}
	if !fv.IsEditable() || fv.CurrentSHA256() != "sha_1" {
		t.Fatalf("editable=%v sha=%q, want true sha_1", fv.IsEditable(), fv.CurrentSHA256())
	}

	fv.SetEditorContent("package main\n// v2\n")
	if err := fv.Save(); err != nil {
		t.Fatalf("first Save() error: %v", err)
	}
	if len(writeReqs) != 1 || writeReqs[0]["expected_sha256"] != "sha_1" || writeReqs[0]["content"] != "package main\n// v2\n" {
		t.Fatalf("first write_file req = %#v", writeReqs)
	}
	if fv.CurrentSHA256() != "sha_2" {
		t.Fatalf("CurrentSHA256() after save = %q, want sha_2", fv.CurrentSHA256())
	}
	if !strings.Contains(sb.StatusText(), "Saved src/main.go") {
		t.Fatalf("StatusText() after save = %q", sb.StatusText())
	}

	// Second Save uses updated sha_2 and surfaces daemon CONFLICT without losing content.
	fv.SetEditorContent("package main\n// v3\n")
	if err := fv.Save(); err == nil {
		t.Fatal("expected CONFLICT error on second Save()")
	}
	if len(writeReqs) != 2 || writeReqs[1]["expected_sha256"] != "sha_2" {
		t.Fatalf("second write_file req = %#v, want expected_sha256=sha_2", writeReqs)
	}
	if fv.EditorContent() != "package main\n// v3\n" {
		t.Fatalf("editor content should be preserved on CONFLICT, got %q", fv.EditorContent())
	}
	if !strings.Contains(sb.StatusText(), "CONFLICT") {
		t.Fatalf("StatusBar should show CONFLICT error, got %q", sb.StatusText())
	}
}
