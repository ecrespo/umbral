# Local Traces & Agent Evals (Phase H3)

Umbral records every agent turn, execution span, and evaluation run **locally in SQLite WAL**
(`turns`, `trace_spans`, `trace_annotations`, `eval_datasets`, `eval_cases`, `eval_runs`,
`eval_results`). No cloud SaaS account or external collector is required (Constitution Art. 4).

## 1. Inspecting and annotating local traces

Every turn automatically captures `turn`, `step`, `llm`, `tool`, `compact`, `policy`, and
`approval` spans along with `cache_read_tokens`, `reasoning_tokens`, and `cost_micro_usd`.

```bash
# List recent turns
umb trace list [--thread THREAD_ID] [--status completed|failed] [--limit 25]

# Inspect full spans and annotations for a trace or turn id
umb trace show <TRACE_OR_TURN_ID>

# Label a trace during review (Loop 4 curation)
umb trace annotate <TRACE_OR_TURN_ID> --label fail --score 0 --comment "oscillated on edit_file"

# Export a redacted trajectory in langchain-ai/agentevals JSON or JSONL format
umb trace export <TRACE_OR_TURN_ID> --format agentevals_json --out trace.json
umb trace export <TRACE_OR_TURN_ID> --format jsonl
```

Every trace read and export passes through Umbral's secret redactor (Art. 5), and all `trace.*`
RPCs are `userOnly` (refused to hosted ACP agents and agent shells).

- **Fyne Desktop:** open the **Traces & Evals** tab in the side panel to inspect spans, click
  **Mark Pass / Mark Fail**, **Save as Eval Case**, and compare eval runs.
- **TUI:** inside agent mode (`ctrl+space`), press `alt+t` to open the **Traces Inspector**
  (`j`/`k` navigate, `enter` inspect spans, `p` mark pass, `f` mark fail, `r` refresh, `esc` close).

## 2. Curating eval datasets from real traces

Any failed or golden trace becomes a reproducible regression test case in one command:

```bash
umb eval dataset create regressions --description "Local regression suite"
umb eval dataset from-trace regressions <TRACE_ID> --name fix-parser --mode superset
```

Declarative baseline datasets for Umbral's own scenarios live in `evals/datasets/`:
- `evals/datasets/us003.yaml`
- `evals/datasets/usf2.yaml`
- `evals/datasets/usf2002.yaml`

## 3. Running offline deterministic evals and opt-in LLM-as-a-Judge

By default, `umb eval run` executes **100% offline with zero LLM cost**, using pure-Go
`agentevals`-style trajectory matchers (`strict`, `unordered`, `subset`, `superset` with
`tool_args_match_mode: exact|ignore|subset|superset` and per-tool regex/path-norm overrides) plus
deterministic workspace/state graders (`exit_code`, `git_diff`, `file_match`, `policy_decision`,
`zero_egress`).

```bash
# Deterministic offline baseline with k=3 attempts (computes pass_rate, pass@3, pass^3)
umb eval run regressions --k 3 --fail-under 0.85

# Compare a new harness/prompt run against a baseline run (exits non-zero on regression)
umb eval run regressions --k 3 --baseline <BASELINE_RUN_ID>
umb eval compare <BASELINE_RUN_ID> <CANDIDATE_RUN_ID>

# Opt-in LLM-as-a-Judge routed strictly through llmgw.Router (local Ollama works offline)
umb eval run regressions --judge ollama/qwen2.5-coder:7b
```
