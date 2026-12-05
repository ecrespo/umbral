package sources

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/bus"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/triggers"
	"github.com/ecrespo/umbral/internal/triggers/adapters/triggerstore"
	"github.com/ecrespo/umbral/internal/triggers/domain"
	"github.com/ecrespo/umbral/internal/triggers/ports"
)

type recordingLauncher struct {
	mu       sync.Mutex
	requests []ports.LaunchRequest
}

func (l *recordingLauncher) LaunchTriggeredThread(_ context.Context, req ports.LaunchRequest) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.requests = append(l.requests, req)
	// Return empty threadID because test SQLite has no threads row for FK; launcher returns "" or a real thread ID in E2E.
	return "", nil
}

// TestTriggerSourcesFireScopedThreadsAndRecordRuns_REQ_TRG_001 verifies REQ-TRG-001 across all
// local sources (block.closed bus subscriber, local cron, git hook, fs watch) backed by real
// SQLite triggerstore.
func TestTriggerSourcesFireScopedThreadsAndRecordRuns_REQ_TRG_001(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "umbral.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	st, err := triggerstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	launcher := &recordingLauncher{}
	svc, err := triggers.NewService(triggers.Config{
		Store:    st,
		Launcher: launcher,
		NewID:    store.NewID,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Register & enable a failed-block trigger.
	tBlock, err := svc.Add(ctx, domain.CreateParams{
		Name:           "build-fail",
		Kind:           domain.KindBlockFailed,
		Filter:         domain.Filter{CommandRegex: `^go build`},
		PromptTemplate: "Explain why {{command}} exited {{exit_code}}",
		Mode:           secdomain.ModeAsk,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Enable(ctx, tBlock.ID); err != nil {
		t.Fatal(err)
	}

	// 2. Register & enable a cron trigger (every 5 minutes).
	tCron, err := svc.Add(ctx, domain.CreateParams{
		Name:           "five-min-check",
		Kind:           domain.KindCron,
		Filter:         domain.Filter{Schedule: "*/5 * * * *", CWD: "/repo"},
		PromptTemplate: "Run periodic check ({{summary}})",
		Mode:           secdomain.ModeAsk,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Enable(ctx, tCron.ID); err != nil {
		t.Fatal(err)
	}

	// 3. Register & enable git_hook and fs_watch triggers.
	tGit, err := svc.Add(ctx, domain.CreateParams{
		Name:           "main-post-commit",
		Kind:           domain.KindGitHook,
		Filter:         domain.Filter{BranchRegex: `^main$`},
		PromptTemplate: "Review {{hook}} on {{branch}}: {{summary}}",
		Mode:           secdomain.ModeAsk,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Enable(ctx, tGit.ID); err != nil {
		t.Fatal(err)
	}

	tFS, err := svc.Add(ctx, domain.CreateParams{
		Name:           "go-watch",
		Kind:           domain.KindFSWatch,
		Filter:         domain.Filter{PathGlob: "*.go"},
		PromptTemplate: "Inspect changed file {{path}}",
		Mode:           secdomain.ModeAsk,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Enable(ctx, tFS.ID); err != nil {
		t.Fatal(err)
	}

	// Exercise block.closed bus subscriber.
	evBus := bus.New()
	subCtx, cancel := context.WithCancel(ctx)
	bsub := NewBlockSubscriber(evBus, svc)
	done := make(chan struct{})
	go func() {
		defer close(done)
		bsub.Run(subCtx)
	}()

	// Wait briefly for subscription to attach, then publish:
	// - zero exit (ignored)
	// - agent-originated non-zero exit (ignored to prevent recursion)
	// - user-originated non-zero exit matching regex (MUST fire!)
	time.Sleep(20 * time.Millisecond)
	exit0, exit2 := 0, 2
	evBus.Publish(sessports.BlockClosed{Block: sessdomain.Block{ID: "blk_1", Origin: sessdomain.OriginUser, Command: "go build ./...", CWD: "/repo", ExitCode: &exit0}})
	evBus.Publish(sessports.BlockClosed{Block: sessdomain.Block{ID: "blk_2", Origin: sessdomain.OriginAgent, Command: "go build ./...", CWD: "/repo", ExitCode: &exit2}})
	evBus.Publish(sessports.BlockClosed{Block: sessdomain.Block{ID: "blk_3", Origin: sessdomain.OriginUser, Command: "go build ./...", CWD: "/repo", ExitCode: &exit2}})

	// Poll briefly until the failed block triggers a persisted run.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		runs, _ := svc.Runs(ctx, tBlock.ID, 10)
		if len(runs) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	blockRuns, err := svc.Runs(ctx, tBlock.ID, 10)
	if err != nil || len(blockRuns) != 1 || blockRuns[0].Status != domain.RunLaunched {
		t.Fatalf("expected exactly 1 launched block run in SQLite, got %+v err=%v", blockRuns, err)
	}

	// Exercise local cron evaluator.
	cron := NewCronRunner(svc)
	noFire, err := cron.Tick(ctx, time.Date(2026, 12, 5, 10, 3, 0, 0, time.UTC))
	if err != nil || len(noFire) != 0 {
		t.Fatalf("expected cron */5 not to fire at :03, got %+v err=%v", noFire, err)
	}
	firedCron, err := cron.Tick(ctx, time.Date(2026, 12, 5, 10, 5, 0, 0, time.UTC))
	if err != nil || len(firedCron) != 1 || firedCron[0].Status != domain.RunLaunched {
		t.Fatalf("expected cron */5 to fire at :05, got %+v err=%v", firedCron, err)
	}

	// Exercise git_hook and fs_watch dispatchers.
	hooks := NewHookDispatcher(svc)
	gitRuns, err := hooks.FireGitHook(ctx, "/repo", "main", "post-commit", "abc123")
	if err != nil || len(gitRuns) != 1 || gitRuns[0].Status != domain.RunLaunched {
		t.Fatalf("expected 1 launched git_hook run, got %+v err=%v", gitRuns, err)
	}
	fsRuns, err := hooks.FireFSChange(ctx, "/repo", "/repo/main.go")
	if err != nil || len(fsRuns) != 1 || fsRuns[0].Status != domain.RunLaunched {
		t.Fatalf("expected 1 launched fs_watch run, got %+v err=%v", fsRuns, err)
	}

	// Confirm all 4 trigger runs are persisted in SQLite.
	allRuns, err := svc.Runs(ctx, "", 20)
	if err != nil || len(allRuns) != 4 {
		t.Fatalf("expected 4 persisted trigger_runs in SQLite, got %d (%+v) err=%v", len(allRuns), allRuns, err)
	}
	_ = fmt.Sprint(launcher.requests)
}
