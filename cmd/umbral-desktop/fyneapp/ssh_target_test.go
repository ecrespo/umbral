package fyneapp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopExecutionTargetSelectorAndSSHBadge_REQ_DSK_011(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()

	var createdParams map[string]any
	fb := newFakeBridge()
	fb.handlers["thread.create"] = func(params json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(params, &createdParams)
		return json.RawMessage(`{"id":"thr_ssh_1"}`), nil
	}
	fb.handlers["thread.get"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"thread":{"id":"thr_ssh_1","title":"Remote","mode":"normal","cwd":"/srv/api","execution_target":"ssh:prod-api"},"messages":[]}`), nil
	}
	fb.handlers["approval.list"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[]}`), nil
	}
	fb.sshDiscovered = []desktop.SSHHostView{
		{Name: "cfg-host", Hostname: "10.0.0.9", Port: 22, Source: "ssh_config"},
	}

	tv := fyneapp.NewThreadsView(fb, fyneapp.NewStatusBar("0.1.0-test"))
	tr := fyneapp.NewTranslator("en")
	tv.SetTranslator(tr)

	// 1. Default selector shows Antigravity-style options: This Computer + SSH Host > (no Cloud).
	optsEN := tv.TargetSelectorOptions()
	if len(optsEN) != 2 || optsEN[0] != "This Computer" || !strings.HasPrefix(optsEN[1], "SSH Host") {
		t.Fatalf("EN target options = %v", optsEN)
	}
	if tv.ExecutionTarget() != "local" || tv.TargetBadge() != "" {
		t.Fatalf("default target = (%q, %q)", tv.ExecutionTarget(), tv.TargetBadge())
	}

	// 2. Spanish localization updates the selector options and button label.
	tr.SetLanguage("es")
	tv.ApplyLabels(tr)
	optsES := tv.TargetSelectorOptions()
	if len(optsES) != 2 || optsES[0] != "Esta computadora" || !strings.HasPrefix(optsES[1], "Host SSH") {
		t.Fatalf("ES target options = %v", optsES)
	}

	// 3. Add SSH host, verify TOFU prompt, trust fingerprint, and switch target -> [SSH: prod-api] badge!
	if _, err := tv.AddSSHHost(desktop.SSHHostAddParams{
		Name:      "prod-api",
		Hostname:  "10.0.1.5",
		Username:  "deploy",
		RemoteCWD: "/srv/api",
	}); err != nil {
		t.Fatalf("AddSSHHost: %v", err)
	}
	saved, disc, err := tv.RefreshSSHHosts()
	if err != nil || len(saved) != 1 || len(disc) != 1 {
		t.Fatalf("RefreshSSHHosts = (%d, %d, %v)", len(saved), len(disc), err)
	}
	res, err := tv.TestSSHHost("prod-api")
	if err != nil || res.OK || !res.UnknownHostKey || res.Fingerprint == "" {
		t.Fatalf("TestSSHHost initial = (%+v, %v)", res, err)
	}
	if _, err := tv.TrustSSHHostFingerprint("prod-api", res.Fingerprint); err != nil {
		t.Fatalf("TrustSSHHostFingerprint: %v", err)
	}
	res, err = tv.TestSSHHost("prod-api")
	if err != nil || !res.OK {
		t.Fatalf("TestSSHHost after trust = (%+v, %v)", res, err)
	}

	tv.SetExecutionTarget("ssh:prod-api")
	if tv.TargetBadge() != "[SSH: prod-api]" {
		t.Fatalf("TargetBadge = %q, want [SSH: prod-api]", tv.TargetBadge())
	}

	// 4. Creating a thread forwards execution_target and the host's remote CWD.
	if err := tv.CreateThread("", ""); err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	if createdParams["execution_target"] != "ssh:prod-api" || createdParams["cwd"] != "/srv/api" {
		t.Fatalf("thread.create params = %+v", createdParams)
	}
}

func TestDesktopOpenThreadSyncsTargetBadgeAndSwitchingCreatesTargetThread_REQ_DSK_011(t *testing.T) {
	_ = test.NewTempApp(t)

	var created []map[string]any
	fb := newFakeBridge()
	fb.handlers["thread.create"] = func(params json.RawMessage) (json.RawMessage, error) {
		var p map[string]any
		_ = json.Unmarshal(params, &p)
		created = append(created, p)
		return json.RawMessage(`{"id":"thr_ssh_new"}`), nil
	}
	fb.handlers["thread.get"] = func(params json.RawMessage) (json.RawMessage, error) {
		var p struct {
			ThreadID string `json:"thread_id"`
		}
		_ = json.Unmarshal(params, &p)
		if p.ThreadID == "thr_ssh_new" {
			return json.RawMessage(`{"id":"thr_ssh_new","title":"Remote","mode":"normal","state":"idle","cwd":"/srv/api","execution_target":"ssh:prod-api","messages":[]}`), nil
		}
		return json.RawMessage(`{"id":"thr_local","title":"Local","mode":"normal","state":"idle","cwd":"/home/user","execution_target":"local","messages":[]}`), nil
	}
	fb.handlers["thread.focus"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}
	fb.handlers["approval.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[]}`), nil
	}

	tv := fyneapp.NewThreadsView(fb, fyneapp.NewStatusBar("0.1.0-test"))
	if _, err := tv.AddSSHHost(desktop.SSHHostAddParams{
		Name:      "prod-api",
		Hostname:  "10.0.1.5",
		Username:  "deploy",
		RemoteCWD: "/srv/api",
	}); err != nil {
		t.Fatalf("AddSSHHost: %v", err)
	}

	// Pre-select SSH target, then open a local thread -> composer MUST sync back to local.
	tv.SetExecutionTarget("ssh:prod-api")
	if err := tv.OpenThread("thr_local"); err != nil {
		t.Fatalf("OpenThread(thr_local): %v", err)
	}
	if tv.ExecutionTarget() != "local" || tv.TargetBadge() != "" {
		t.Fatalf("after opening local thread: target=%q badge=%q, want local / empty", tv.ExecutionTarget(), tv.TargetBadge())
	}

	// Typing a draft inside the local thread and switching target to ssh:prod-api MUST create
	// and open a fresh SSH thread while carrying over the unsent draft.
	tv.SetPromptText("hostname && uname -a")
	if err := tv.SwitchExecutionTarget("ssh:prod-api"); err != nil {
		t.Fatalf("SwitchExecutionTarget(ssh:prod-api): %v", err)
	}
	if len(created) != 1 || created[0]["execution_target"] != "ssh:prod-api" || created[0]["cwd"] != "/srv/api" {
		t.Fatalf("created threads = %+v, want 1 SSH thread on /srv/api", created)
	}
	if tv.ActiveThreadID() != "thr_ssh_new" {
		t.Fatalf("ActiveThreadID = %q, want thr_ssh_new", tv.ActiveThreadID())
	}
	if tv.ExecutionTarget() != "ssh:prod-api" || tv.TargetBadge() != "[SSH: prod-api]" {
		t.Fatalf("after switch: target=%q badge=%q", tv.ExecutionTarget(), tv.TargetBadge())
	}
	if tv.PromptText() != "hostname && uname -a" {
		t.Fatalf("unsent draft after switch = %q, want preserved draft", tv.PromptText())
	}
}
