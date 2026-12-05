# Security audit 2026-11-30 (run-1, quick profile)

> **Status, 2026-12-01: every lead is closed.** Ten were confirmed by a test and fixed, the
> other five were fixed on the Tech Lead's decisions, each with its test as the regression
> test (`T-HRD-24` … `T-HRD-38` in `specs/tasks/umbral-hardening-tasks.md`, delta
> `changes/2026-11-security-audit`). The files below are published with those fixes (the
> delta's decision 7); they describe the code as it was at `666e6d1`, not as it is now.
> One edit was made to publish them: a dummy AWS key in the test output and the plan was
> replaced by AWS's documented example key, `AKIAIOSFODNN7EXAMPLE`, which the secret scanner allows.

Source-only security review of this repository at commit `666e6d1` (`develop`), produced with
the `security-audit` skill. Nothing was built or run during the audit, so it has **no confirmed
vulnerability and no severity**: it has 15 source-grounded leads, each re-read by an independent
verifier, and each waiting for one observed result.

| File | What it is |
|---|---|
| `NEEDS-VALIDATION.md` | The 15 leads, L01 to L15 in priority order: trace, evidence, blocker and the bounded local test plan for each. |
| `PROMPT-validation-tests.md` | The prompt for Claude Code that writes and runs those tests. Start here. |
| `findings.json` | The 19 final records (15 `needs_validation`, 4 `rejected`), valid against the skill's schema. |
| `coverage-ledger.json` | The coverage claim: 20 units covered, 17 with candidates, 14 deferred by the final critic. |
| `architecture.md` | The trust-boundary summary the audit worked from. |
| `RESULTS.md` | Written by the validation run: one verdict per lead with its raw test output. |

## Handling

Until the fixes landed, these files described unfixed weaknesses, and `SECURITY.md` asks that such
reports stay out of public view, so they stayed local. On 2026-12-01, with every lead fixed, the
Tech Lead decided they are published in the repository together with their fixes (decision 7 of
`changes/2026-11-security-audit`).

## Limits

A `quick` run is partial coverage. The final critic left 14 areas unreviewed, among them the
Windows IPC path, agent writes to the SQLite store and `config.toml`, `internal/integrations`,
the OpenRouter adapter and what a confined agent can reach on the socket. They are the
`deferred` units of `coverage-ledger.json`.
