package main

import (
	"context"
	"flag"
	"strconv"
	"strings"

	evaldomain "github.com/ecrespo/umbral/internal/evals/domain"
	evalports "github.com/ecrespo/umbral/internal/evals/ports"
)

type evalDatasetCreateReq struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type evalDatasetResp struct {
	Dataset evaldomain.Dataset `json:"dataset"`
}

type evalDatasetListResp struct {
	Datasets []evaldomain.Dataset `json:"datasets"`
}

type evalFromTraceReq struct {
	Dataset   string   `json:"dataset"`
	TraceID   string   `json:"trace_id"`
	Name      string   `json:"name,omitempty"`
	MatchMode string   `json:"match_mode,omitempty"`
	Tags      []string `json:"tags,omitempty"`
}

type evalCaseResp struct {
	Case evaldomain.Case `json:"case"`
}

type evalRunReq struct {
	Dataset        string   `json:"dataset"`
	Model          string   `json:"model,omitempty"`
	HarnessProfile string   `json:"harness_profile,omitempty"`
	JudgeModel     string   `json:"judge_model,omitempty"`
	GitSHA         string   `json:"git_sha,omitempty"`
	K              int      `json:"k,omitempty"`
	BaselineRunID  string   `json:"baseline_run_id,omitempty"`
	FailUnder      *float64 `json:"fail_under,omitempty"`
}

type evalResultsReq struct {
	RunID string `json:"run_id"`
}

type evalCompareReq struct {
	BaselineRunID  string `json:"baseline_run_id"`
	CandidateRunID string `json:"candidate_run_id"`
}

// cmdEval implements `umb eval dataset|run|results|compare` (REQ-EVL-001…004).
func cmdEval(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb eval: dataset create|list|from-trace ... | run DATASET [--k N] [--model M] [--profile P] [--judge P/M] [--baseline RUN] [--fail-under S] [--json] | results RUN_ID [--json] | compare BASELINE CANDIDATE [--json]"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case "dataset":
		return cmdEvalDataset(ctx, args[1:], stdout, stderr)
	case "run":
		return cmdEvalRun(ctx, args[1:], stdout, stderr)
	case "results":
		return cmdEvalResults(ctx, args[1:], stdout, stderr)
	case "compare":
		return cmdEvalCompare(ctx, args[1:], stdout, stderr)
	default:
		stderr.printf("umb eval: unknown subcommand %q\n%s\n", args[0], usageText)
		return exitFailure
	}
}

func cmdEvalDataset(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb eval dataset: create NAME [--description D] [--json] | list [--json] | from-trace DATASET TRACE_ID [--name N] [--mode strict|unordered|subset|superset] [--json]"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case "create":
		return cmdEvalDatasetCreate(ctx, args[1:], stdout, stderr)
	case pluginList:
		return cmdEvalDatasetList(ctx, args[1:], stdout, stderr)
	case "from-trace":
		return cmdEvalDatasetFromTrace(ctx, args[1:], stdout, stderr)
	default:
		stderr.printf("umb eval dataset: unknown subcommand %q\n%s\n", args[0], usageText)
		return exitFailure
	}
}

func cmdEvalDatasetCreate(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb eval dataset create", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	var desc string
	fs.StringVar(&desc, "description", "", "dataset description")
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 1 {
		stderr.println("umb eval dataset create: expected NAME")
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp evalDatasetResp
	if err := c.Call(callCtx, "eval.dataset.create", evalDatasetCreateReq{Name: pos[0], Description: desc}, &resp); err != nil {
		return callFailed(stderr, "eval.dataset.create", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	stdout.printf("created dataset %s (%s)\n", resp.Dataset.Name, resp.Dataset.ID)
	return exitOK
}

func cmdEvalDatasetList(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb eval dataset list", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	if _, _, err := parseInterleaved(fs, args); err != nil {
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp evalDatasetListResp
	if err := c.Call(callCtx, "eval.dataset.list", struct{}{}, &resp); err != nil {
		return callFailed(stderr, "eval.dataset.list", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	if len(resp.Datasets) == 0 {
		stdout.println("no eval datasets")
		return exitOK
	}
	for _, d := range resp.Datasets {
		stdout.printf("%s\t%s\tcases=%d\t%s\n", d.ID, d.Name, d.CaseCount, d.Description)
	}
	return exitOK
}

func cmdEvalDatasetFromTrace(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb eval dataset from-trace", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	var name, mode, tagsCSV string
	fs.StringVar(&name, "name", "", "case name")
	fs.StringVar(&mode, "mode", "superset", "trajectory match mode (strict|unordered|subset|superset)")
	fs.StringVar(&tagsCSV, "tags", "", "comma-separated tags")
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 2 {
		stderr.println("umb eval dataset from-trace: expected DATASET TRACE_ID")
		return exitFailure
	}
	var tags []string
	if strings.TrimSpace(tagsCSV) != "" {
		for _, tok := range strings.Split(tagsCSV, ",") {
			if s := strings.TrimSpace(tok); s != "" {
				tags = append(tags, s)
			}
		}
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp evalCaseResp
	if err := c.Call(callCtx, "eval.dataset.from_trace", evalFromTraceReq{
		Dataset: pos[0], TraceID: pos[1], Name: name, MatchMode: mode, Tags: tags,
	}, &resp); err != nil {
		return callFailed(stderr, "eval.dataset.from_trace", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	stdout.printf("added case %s (%s) from trace %s\n", resp.Case.Name, resp.Case.ID, resp.Case.SourceTraceID)
	return exitOK
}

func cmdEvalRun(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb eval run", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	var model, profile, judge, gitSHA, baseline, failUnderRaw string
	var k int
	fs.IntVar(&k, "k", 1, "attempts per case")
	fs.StringVar(&model, "model", "", "model id")
	fs.StringVar(&profile, "profile", "default", "harness profile")
	fs.StringVar(&judge, "judge", "", "opt-in LLM judge model (provider/model)")
	fs.StringVar(&gitSHA, "git-sha", "", "git commit SHA label")
	fs.StringVar(&baseline, "baseline", "", "baseline run id to compare against")
	fs.StringVar(&failUnderRaw, "fail-under", "", "minimum pass_rate (0..1) required to exit 0")
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 1 {
		stderr.println("umb eval run: expected DATASET")
		return exitFailure
	}
	var failUnder *float64
	if strings.TrimSpace(failUnderRaw) != "" {
		v, parseErr := strconv.ParseFloat(strings.TrimSpace(failUnderRaw), 64)
		if parseErr != nil {
			stderr.printf("umb eval run: invalid --fail-under %q\n", failUnderRaw)
			return exitFailure
		}
		failUnder = &v
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var outcome evalports.RunOutcome
	if err := c.Call(callCtx, "eval.run", evalRunReq{
		Dataset:        pos[0],
		Model:          model,
		HarnessProfile: profile,
		JudgeModel:     judge,
		GitSHA:         gitSHA,
		K:              k,
		BaselineRunID:  baseline,
		FailUnder:      failUnder,
	}, &outcome); err != nil {
		return callFailed(stderr, "eval.run", err)
	}
	if f.asJSON {
		if code := printJSON(stdout, stderr, outcome); code != exitOK {
			return code
		}
	} else {
		r := outcome.Detail.Run
		stdout.printf("run %s (%s): pass_rate=%.2f pass@%d=%.2f pass^%d=%.2f cost=$%.4f\n",
			r.ID, r.DatasetName, r.PassRate, r.K, r.PassAtK, r.K, r.PassPowK, float64(r.TotalCostMicroUSD)/1_000_000)
		if !outcome.GatePassed {
			stderr.printf("eval gate failed: %s\n", outcome.GateReason)
		}
	}
	if !outcome.GatePassed {
		return exitFailure
	}
	return exitOK
}

func cmdEvalResults(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb eval results", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 1 {
		stderr.println("umb eval results: expected RUN_ID")
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var detail evaldomain.RunDetail
	if err := c.Call(callCtx, "eval.results", evalResultsReq{RunID: pos[0]}, &detail); err != nil {
		return callFailed(stderr, "eval.results", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, detail)
	}
	stdout.printf("Run %s (%s) pass_rate=%.2f pass@%d=%.2f pass^%d=%.2f\n",
		detail.Run.ID, detail.Run.DatasetName, detail.Run.PassRate, detail.Run.K, detail.Run.PassAtK, detail.Run.K, detail.Run.PassPowK)
	for _, res := range detail.Results {
		state := "FAIL"
		if res.Passed {
			state = "PASS"
		}
		stdout.printf("  [%s] %s #%d score=%.2f (%dms)\n", state, res.CaseName, res.Attempt, res.Score, res.DurationMS)
	}
	return exitOK
}

func cmdEvalCompare(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb eval compare", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 2 {
		stderr.println("umb eval compare: expected BASELINE_RUN_ID CANDIDATE_RUN_ID")
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var cmp evaldomain.Comparison
	if err := c.Call(callCtx, "eval.compare", evalCompareReq{BaselineRunID: pos[0], CandidateRunID: pos[1]}, &cmp); err != nil {
		return callFailed(stderr, "eval.compare", err)
	}
	if f.asJSON {
		if code := printJSON(stdout, stderr, cmp); code != exitOK {
			return code
		}
	} else {
		stdout.printf("compare %s -> %s: pass_rate_delta=%+.2f improved=%d regressed=%d unchanged=%d\n",
			cmp.BaselineID, cmp.CandidateID, cmp.PassRateDelta, cmp.Improved, cmp.Regressed, cmp.Unchanged)
	}
	if cmp.HasRegression {
		return exitFailure
	}
	return exitOK
}
