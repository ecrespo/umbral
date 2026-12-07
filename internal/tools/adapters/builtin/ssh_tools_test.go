package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

type fakeTargetExec struct {
	files    map[string][]byte
	lastCmd  string
	lastCwd  string
	lastHost string
}

func (f *fakeTargetExec) RunCommand(_ context.Context, target, cwd, cmd string, _ int) (ports.TargetCommandResult, error) {
	f.lastHost = target
	f.lastCwd = cwd
	f.lastCmd = cmd
	return ports.TargetCommandResult{ExitCode: 0, Output: "Linux prod-api 6.8\n"}, nil
}

func (f *fakeTargetExec) ReadFile(_ context.Context, target, p string, _ int64) ([]byte, bool, error) {
	f.lastHost = target
	b, ok := f.files[p]
	if !ok {
		return nil, false, errors.New("file not found")
	}
	return b, false, nil
}

func (f *fakeTargetExec) WriteFile(_ context.Context, target, p string, data []byte) error {
	f.lastHost = target
	f.files[p] = append([]byte(nil), data...)
	return nil
}

func (f *fakeTargetExec) ListDir(_ context.Context, target, _ string, _ int) ([]ports.TargetDirEntry, error) {
	f.lastHost = target
	return []ports.TargetDirEntry{{Name: "main.go", IsDir: false, Size: 20}, {Name: "pkg", IsDir: true}}, nil
}

func (f *fakeTargetExec) Grep(_ context.Context, target, _, pattern, _ string, _ int) (string, error) {
	f.lastHost = target
	return "main.go:1:" + pattern + "\n", nil
}

func (f *fakeTargetExec) Glob(_ context.Context, target, _, _ string, _ int) ([]string, error) {
	f.lastHost = target
	return []string{"main.go"}, nil
}

func TestSSHAgentToolsSecurityTaintAndEgress_REQ_RMT_006(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := &fakeTargetExec{files: map[string][]byte{"/srv/api/main.go": []byte("package main\nfunc main(){}\n")}}
	reg, err := registry.New(All(Config{TargetExec: fx})...)
	if err != nil {
		t.Fatalf("registry.New: %v", err)
	}
	policy := secdomain.BuiltinRules().Policy()
	env := domain.Env{
		ThreadID:        "thr_ssh",
		Cwd:             "/srv/api",
		WriteRoot:       "/srv/api",
		ExecutionTarget: "ssh:prod-api",
	}

	invoke := func(tool string, args map[string]any, approve bool) (domain.Result, secdomain.Decision, error) {
		raw, _ := json.Marshal(args)
		call := domain.Call{Tool: tool, Input: raw}
		act, err := reg.Action(env, call)
		if err != nil {
			return domain.Result{}, secdomain.Decision{}, err
		}
		dec := policy.Decide(act, secdomain.ModeNormal, nil, false)
		res, err := reg.Invoke(ctx, env, call, domain.Grant{Action: act, Decision: dec, Approved: approve})
		return res, dec, err
	}

	// 1. Destructive command on SSH MUST ask via security.Decide() and refuse without approval.
	_, dec, err := invoke("run_command", map[string]any{"command": "rm -rf /srv/api"}, false)
	if !errors.Is(err, domain.ErrNotAuthorized) || dec.Verdict != secdomain.VerdictAsk || dec.Reason != secdomain.ReasonDestructive {
		t.Fatalf("destructive SSH command = (dec:%+v, err:%v), want ask/destructive + ErrNotAuthorized", dec, err)
	}

	// 2. Approved run_command executes via TargetExecutor and returns Tainted: true.
	res, dec, err := invoke("run_command", map[string]any{"command": "uname -a"}, true)
	if err != nil || dec.Verdict != secdomain.VerdictAsk || !res.Tainted || !strings.Contains(res.Text, "Linux prod-api") {
		t.Fatalf("approved SSH run_command = (res:%+v, dec:%+v, err:%v)", res, dec, err)
	}
	if fx.lastHost != "ssh:prod-api" || fx.lastCwd != "/srv/api" {
		t.Fatalf("TargetExec saw host=%q cwd=%q", fx.lastHost, fx.lastCwd)
	}

	// 3. sandbox="on" on SSH target fails closed cleanly.
	if _, _, err := invoke("run_command", map[string]any{"command": "id", "sandbox": "on"}, true); err == nil {
		t.Fatal("expected sandbox=on to be refused on remote SSH target")
	}

	// 4. SFTP read_file, write_file, edit_file, list_dir, grep, glob all return Tainted: true.
	readRes, _, err := invoke("read_file", map[string]any{"path": "main.go"}, true)
	if err != nil || !readRes.Tainted || !strings.Contains(readRes.Text, "package main") {
		t.Fatalf("remote read_file = (%+v, %v)", readRes, err)
	}
	editRes, _, err := invoke("edit_file", map[string]any{"path": "main.go", "old_string": "func main(){}", "new_string": "func main(){println(1)}"}, true)
	if err != nil || !editRes.Tainted || !strings.Contains(string(fx.files["/srv/api/main.go"]), "println(1)") {
		t.Fatalf("remote edit_file = (%+v, %v)", editRes, err)
	}
	writeRes, _, err := invoke("write_file", map[string]any{"path": "new.txt", "content": "ok\n"}, true)
	if err != nil || !writeRes.Tainted || string(fx.files["/srv/api/new.txt"]) != "ok\n" {
		t.Fatalf("remote write_file = (%+v, %v)", writeRes, err)
	}
	listRes, _, err := invoke("list_dir", map[string]any{"path": "."}, true)
	if err != nil || !listRes.Tainted || !strings.Contains(listRes.Text, "pkg/") {
		t.Fatalf("remote list_dir = (%+v, %v)", listRes, err)
	}
	grepRes, _, err := invoke("grep", map[string]any{"pattern": "println"}, true)
	if err != nil || !grepRes.Tainted || !strings.Contains(grepRes.Text, "println") {
		t.Fatalf("remote grep = (%+v, %v)", grepRes, err)
	}
	globRes, _, err := invoke("glob", map[string]any{"pattern": "*.go"}, true)
	if err != nil || !globRes.Tainted || !strings.Contains(globRes.Text, "main.go") {
		t.Fatalf("remote glob = (%+v, %v)", globRes, err)
	}
}
