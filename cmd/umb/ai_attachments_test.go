package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestUmbAIAttachmentFlags_REQ_LLM_011(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	filePath := filepath.Join(dir, "main.go")
	imgPath := filepath.Join(dir, "ui.png")

	var capturedSend map[string]any
	d := &aiDaemon{
		send: func(params map[string]any, notify func(method string, params any)) (any, map[string]any) {
			capturedSend = params
			notify("thread.delta", map[string]any{"thread_id": "thr_mine", "turn_id": "trn_1", "kind": "text", "text": "looks good"})
			notify("thread.turn_finished", map[string]any{"thread_id": "thr_mine", "turn_id": "trn_1", "stop_reason": "end_turn"})
			return map[string]any{"turn_id": "trn_1", "message_id": "msg_1", "final_state": "done"}, nil
		},
	}
	sock := d.serve(t)

	var stdout, stderr bytes.Buffer
	code := cmdAI(t.Context(), []string{
		"--socket", sock, "--no-autostart",
		"--folder", dir,
		"--file", filePath,
		"--image", imgPath,
		"check this repo and screenshot",
	}, strings.NewReader(""), newPrinter(&stdout), newPrinter(&stderr))
	if code != exitOK {
		t.Fatalf("umb ai exit=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
	rawAtts, ok := capturedSend["attachments"].([]any)
	if !ok || len(rawAtts) != 3 {
		t.Fatalf("captured attachments = %#v, want 3 (dir, file, image)", capturedSend["attachments"])
	}
	kinds := make([]string, 0, len(rawAtts))
	for _, a := range rawAtts {
		m, _ := a.(map[string]any)
		k, _ := m["kind"].(string)
		kinds = append(kinds, k)
	}
	if strings.Join(kinds, ",") != "dir,file,image" {
		t.Fatalf("attachment kinds = %v, want [dir file image]", kinds)
	}
}
