# Pending work — security audit 2026-11-30

> **Superseded, 2026-12-06:** Pass 1 leads (`T-HRD-24` … `T-HRD-38`) AND all 14 Pass 2 deferred
> surfaces (`T-HRD-42` … `T-HRD-55`, `REQ-SEC-025` … `REQ-SEC-038`, delta
> `2026-12-security-audit-pass2`) are now fixed, regression-tested, and marked `covered` in
> `coverage-ledger.json` (0 `deferred` entries remaining). Only section 2's manual observations remain.

What the audit left undone. Updated 2026-12-01: the execution part (section 1) is done —
`RESULTS.md` holds the verdicts and raw output, and `findings.json` now carries 10 `confirmed`
records, 5 `needs_validation` and 4 `rejected`. Sections 2 to 5 are still open.

## 1. Validation tests — DONE 2026-12-01 (see `RESULTS.md`; the tests stay untracked)

Each lead is now a task, L01 = T-HRD-24 … L15 = T-HRD-38, in
`specs/tasks/umbral-hardening-tasks.md` (delta `changes/2026-11-security-audit`, proposed). The
task's Done line gives the test name to use; the names below are the audit plan's.

Written and run by `PROMPT-validation-tests.md`. Each asserts the secure invariant, so a failing
test confirms its lead. The plan for each is under the same number in `NEEDS-VALIDATION.md`.

| Lead | Test still to write |
|---|---|
| L01 | `TestDestructiveFlagSpellings_REQ_SEC_005` |
| L02 | `TestDestructiveShellDialect_REQ_SEC_005`, plus the observation in a real zsh and fish |
| L03 | An ACP permission with two locations, on the `acpRig` harness |
| L04 | `TestLocalOverrideDisplacesBuiltinFloor` |
| L05 | A promisor remote whose `uploadpack` creates a marker file |
| L06 | A `post-index-change` hook under a relative `core.hooksPath` |
| L07 | The `AgentProfile` unit test, and the kernel half where Landlock enforces |
| L08 | `TestUntrustedMcpToolMetadataTaintsTurn_REQ_SEC_006` |
| L09 | `TestFetchErrorCarriesServerTextUntainted_REQ_SEC_006` |
| L10 | A layout command carrying Ctrl-U and a carriage return, against a real bash |
| L11 | `TestApplyLayoutEnvDoesNotExecute_REQ_TERM_011` |
| L12 | `ValidateEndpoint` refuses `%`, `$`, `{` and `}` |
| L13 | `TestAgentPeerSurvivorOfExitedShell_REQ_ORC_004` |
| L14 | `verifyPrivateDir` and the instance lock on an existing 0777 directory |
| L15 | A block whose command carries `\x1b[2J` and `\n`, in the TUI block list |

`RESULTS.md` was written by that run. The names above are the plan's; the tests use the task names.

## 2. Manual observations, the Tech Lead's

- **L12:** the loopback-sshd run with a canary environment variable.
- **L14:** the two-account race on a disposable VM.
- **L04:** whether any thread starts with its cwd at `$HOME` or `~/.config`.
- **L06:** the value of `core.hooksPath` in the repositories Umbral is used on.
- **L12:** whether `umbrald` starts with provider keys in its environment.

## 3. Product decisions

- **L08:** whether REQ-SEC-006 covers an untrusted MCP server's tool descriptions and schemas.
- **L11:** whether a layout's `env` falls inside the consent REQ-TERM-011 describes.
- Where the audit files and the validation tests live: a private branch, a security advisory,
  or the repository once the leads are fixed.

## 4. Code fixes (none made)

For each lead the tests confirm: a T-HRD task, a delta under `changes/`, the fix, and the
validation test kept as its regression test. Severity is assigned at that point. The hardening
notes of the audit report are not applied either.

## 5. Closing the audit

- ~~Update `findings.json` from `RESULTS.md`~~ (done 2026-12-01; L04, L08, L11, L12 and L14 stay `needs_validation` on the items of sections 2 and 3).
- ~~Review the 14 areas the final critic deferred (`coverage-ledger.json`, status `deferred`)~~ (done 2026-12-06: all 14 surfaces hardened and regression-tested across `T-HRD-42`…`T-HRD-55` / `REQ-SEC-025`…`038`, 0 `deferred` entries remaining in `coverage-ledger.json`).
- Remove or exclude the `Claude outputs/` directory at the repository root.
