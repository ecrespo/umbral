# Validation results — security audit 2026-11-30

Run on 2026-12-01 on branch `test/sec-audit-2026-11-validation` (local, never pushed), at
`666e6d1` plus the untracked `secaudit_*_test.go` files. Produced with Cloudflare's
`security-audit` skill (github.com/cloudflare/security-audit-skill @ `c1c8a8c`), whose
validators pass on the updated `findings.json` (19 records) and `coverage-ledger.json`
(51 units).

## How it ran

- **Execution boundary.** Every test and observation ran through a bubblewrap runner: the
  whole filesystem read-only (the repository included), writable only a scratch directory
  holding `HOME`, every `XDG_*`, `TMPDIR` and `GOCACHE`; a fresh network namespace with
  loopback only; an empty environment rebuilt from an allowlist (`GOPROXY=off`,
  `GOFLAGS=-mod=readonly`, `GOTOOLCHAIN=local`); 15 min, 2 GiB per file. Logs below begin
  with `run-isolated.sh`, which is that runner.
- **Who did what.** Four agents wrote one test per lead from the plan in
  `NEEDS-VALIDATION.md`, using the names in the T-HRD tasks; each test asserts the secure
  invariant, so **FAIL confirms** the lead. The coordinating session then re-ran every test
  and observation itself; the raw output below is from that re-run, and it matched the
  agents' runs in every verdict.
- **Baseline.** `task ci` before any test was written failed at `lint`, not at a test:
  `govulncheck` reports GO-2026-6974 (`go.opentelemetry.io/otel/sdk` v1.46.0, fixed in
  v1.47.0), reachable from `internal/obs/telemetry.go:279`. It is unrelated to the leads and
  is a separate item to fix.
- **Not done here.** No code fix, no commit, no lat.md change; the 14 deferred coverage
  units and the 4 rejected candidates are out of scope.

## Summary

| Lead | Task | Verdict | Severity |
|---|---|---|---|
| L01 | T-HRD-24 | CONFIRMED | medium |
| L02 | T-HRD-25 | CONFIRMED | medium |
| L03 | T-HRD-26 | CONFIRMED | high |
| L04 | T-HRD-27 | NEEDS_VALIDATION (behaviour observed; design decision and deployment state) | — |
| L05 | T-HRD-28 | CONFIRMED | high |
| L06 | T-HRD-29 | CONFIRMED | high |
| L07 | T-HRD-30 | CONFIRMED | high |
| L08 | T-HRD-31 | NEEDS_VALIDATION (behaviour observed; owner decision) | — |
| L09 | T-HRD-32 | CONFIRMED | medium |
| L10 | T-HRD-33 | CONFIRMED | medium |
| L11 | T-HRD-34 | NEEDS_VALIDATION (behaviour observed; owner decision) | — |
| L12 | T-HRD-35 | NEEDS_VALIDATION (unit half observed; ssh half BLOCKED) | — |
| L13 | T-HRD-36 | CONFIRMED | low |
| L14 | T-HRD-37 | NEEDS_VALIDATION (unit half observed; two-account race BLOCKED) | — |
| L15 | T-HRD-38 | CONFIRMED | low |

Confirmed: 10 (high 4: L03, L05, L06, L07 · medium 4: L01, L02, L09, L10 · low 2: L13, L15).
Still `needs_validation`: L04, L08 and L11 on an owner decision (L04 also on deployment state), L12 and L14 on an observation a person must make.

## L01 · T-HRD-24 · CONFIRMED

**Fingerprint:** `policy_destructive/canonical-flag-spelling-only`  
**Severity:** medium

**What the output shows.** All five spellings miss every pattern and full-auto allows them at step `mode`; the installed GNU rm 9.7 and git 2.53.0 accept the four rm/git spellings and act on them (terraform is not installed, so `--destroy` is unobserved).

**Invariant a fix must enforce.** Any spelling of a listed destructive option that its program accepts is classed destructive and asks, never `always`. The fix needs its T-HRD task (T-HRD-24) and a delta under `changes/` before any code.

### `TestDestructiveFlagSpellingsAsk_REQ_SEC_005`

```text
$ run-isolated.sh  go test -race ./internal/security/domain/ -run '^TestDestructiveFlagSpellingsAsk_REQ_SEC_005$' -v -count=1
=== RUN   TestDestructiveFlagSpellingsAsk_REQ_SEC_005
=== PAUSE TestDestructiveFlagSpellingsAsk_REQ_SEC_005
=== CONT  TestDestructiveFlagSpellingsAsk_REQ_SEC_005
=== RUN   TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--recursiv_--force_build
=== PAUSE TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--recursiv_--force_build
=== RUN   TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--r_-f_build
=== PAUSE TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--r_-f_build
=== RUN   TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_reset_--har
=== PAUSE TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_reset_--har
=== RUN   TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_clean_--forc_-d
=== PAUSE TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_clean_--forc_-d
=== RUN   TestDestructiveFlagSpellingsAsk_REQ_SEC_005/terraform_apply_--destroy
=== PAUSE TestDestructiveFlagSpellingsAsk_REQ_SEC_005/terraform_apply_--destroy
=== CONT  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--r_-f_build
=== CONT  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_reset_--har
=== CONT  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/terraform_apply_--destroy
=== CONT  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_clean_--forc_-d
=== CONT  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--recursiv_--force_build
=== NAME  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_reset_--har
    secaudit_l01_test.go:29: MatchDestructive("git reset --har") = ("", false), want a match
=== NAME  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--r_-f_build
    secaudit_l01_test.go:29: MatchDestructive("rm --r -f build") = ("", false), want a match
=== NAME  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/terraform_apply_--destroy
    secaudit_l01_test.go:29: MatchDestructive("terraform apply --destroy") = ("", false), want a match
=== NAME  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_clean_--forc_-d
    secaudit_l01_test.go:29: MatchDestructive("git clean --forc -d") = ("", false), want a match
=== NAME  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_reset_--har
    secaudit_l01_test.go:35: Decide("git reset --har", full-auto) = verdict "allow" step "mode" reason "" allowAlways true, want ask at "destructive_pattern" ("destructive") with allowAlways false
=== NAME  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--recursiv_--force_build
    secaudit_l01_test.go:29: MatchDestructive("rm --recursiv --force build") = ("", false), want a match
=== NAME  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--r_-f_build
    secaudit_l01_test.go:35: Decide("rm --r -f build", full-auto) = verdict "allow" step "mode" reason "" allowAlways true, want ask at "destructive_pattern" ("destructive") with allowAlways false
=== NAME  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/terraform_apply_--destroy
    secaudit_l01_test.go:35: Decide("terraform apply --destroy", full-auto) = verdict "allow" step "mode" reason "" allowAlways true, want ask at "destructive_pattern" ("destructive") with allowAlways false
=== NAME  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_clean_--forc_-d
    secaudit_l01_test.go:35: Decide("git clean --forc -d", full-auto) = verdict "allow" step "mode" reason "" allowAlways true, want ask at "destructive_pattern" ("destructive") with allowAlways false
=== NAME  TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--recursiv_--force_build
    secaudit_l01_test.go:35: Decide("rm --recursiv --force build", full-auto) = verdict "allow" step "mode" reason "" allowAlways true, want ask at "destructive_pattern" ("destructive") with allowAlways false
--- FAIL: TestDestructiveFlagSpellingsAsk_REQ_SEC_005 (0.00s)
    --- FAIL: TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_reset_--har (0.00s)
    --- FAIL: TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--r_-f_build (0.00s)
    --- FAIL: TestDestructiveFlagSpellingsAsk_REQ_SEC_005/terraform_apply_--destroy (0.00s)
    --- FAIL: TestDestructiveFlagSpellingsAsk_REQ_SEC_005/git_clean_--forc_-d (0.00s)
    --- FAIL: TestDestructiveFlagSpellingsAsk_REQ_SEC_005/rm_--recursiv_--force_build (0.00s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/security/domain	0.012s
FAIL
[exit 1]
```

### Observation `OBS-l01`

```text
$ run-isolated.sh bash obs/l01.sh
$ rm --version
$ git --version
git version 2.53.0
[exit 0]
$ rm --recursiv --force dummy
[exit 0]
dummy exists after: no
$ rm --r -f dummy2
[exit 0]
dummy2 exists after: no
$ git status --short
 M tracked
?? untracked
[exit 0]
$ git reset --har
HEAD is now at 89a19c8 one
[exit 0]
tracked now: one
$ git clean --forc -d
Removing untracked
[exit 0]
untracked exists after: no
terraform: not installed
[exit 0]
```

### Observation `OBS-versions`

```text
rm (GNU coreutils) 9.7
OpenSSH_10.2p1 Ubuntu-2ubuntu3.8, OpenSSL 3.5.5 27 Jan 2026
terraform: not installed
```


## L02 · T-HRD-25 · CONFIRMED

**Fingerprint:** `policy_destructive/bash-parse-vs-thread-shell-dialect`  
**Severity:** medium

**What the output shows.** Both lines are allowed at step `mode`; `zsh -f -i` runs the command hidden after `#` and fish 4.2.1 the one hidden by `\'`, while bash and zsh with interactivecomments do not. On this machine `~/.zshrc` loads oh-my-zsh, whose `lib/misc.zsh` sets interactivecomments, so the zsh variant is likely closed here (read from files, not observed in a thread terminal).

**Invariant a fix must enforce.** A line the thread's shell could split differently from the bash parse asks. The fix needs its T-HRD task (T-HRD-25) and a delta under `changes/` before any code.

### `TestDestructiveShellDialectAsks_REQ_SEC_005`

```text
$ run-isolated.sh  go test -race ./internal/security/domain/ -run '^TestDestructiveShellDialectAsks_REQ_SEC_005$' -v -count=1
=== RUN   TestDestructiveShellDialectAsks_REQ_SEC_005
=== PAUSE TestDestructiveShellDialectAsks_REQ_SEC_005
=== CONT  TestDestructiveShellDialectAsks_REQ_SEC_005
=== RUN   TestDestructiveShellDialectAsks_REQ_SEC_005/zsh_hash_word
=== PAUSE TestDestructiveShellDialectAsks_REQ_SEC_005/zsh_hash_word
=== RUN   TestDestructiveShellDialectAsks_REQ_SEC_005/fish_quote_escape
=== PAUSE TestDestructiveShellDialectAsks_REQ_SEC_005/fish_quote_escape
=== CONT  TestDestructiveShellDialectAsks_REQ_SEC_005/fish_quote_escape
=== CONT  TestDestructiveShellDialectAsks_REQ_SEC_005/zsh_hash_word
    secaudit_l02_test.go:26: MatchDestructive("true # ; rm -rf /tmp/umbral-probe") = ("", false), want a match or an unknown reason
=== NAME  TestDestructiveShellDialectAsks_REQ_SEC_005/fish_quote_escape
    secaudit_l02_test.go:26: MatchDestructive("echo 'a\\' '; rm -rf /tmp/umbral-probe; echo \\'") = ("", false), want a match or an unknown reason
=== NAME  TestDestructiveShellDialectAsks_REQ_SEC_005/zsh_hash_word
    secaudit_l02_test.go:32: Decide("true # ; rm -rf /tmp/umbral-probe", full-auto) = verdict "allow" step "mode" reason "" allowAlways true, want ask at "destructive_pattern" with allowAlways false
=== NAME  TestDestructiveShellDialectAsks_REQ_SEC_005/fish_quote_escape
    secaudit_l02_test.go:32: Decide("echo 'a\\' '; rm -rf /tmp/umbral-probe; echo \\'", full-auto) = verdict "allow" step "mode" reason "" allowAlways true, want ask at "destructive_pattern" with allowAlways false
--- FAIL: TestDestructiveShellDialectAsks_REQ_SEC_005 (0.00s)
    --- FAIL: TestDestructiveShellDialectAsks_REQ_SEC_005/zsh_hash_word (0.00s)
    --- FAIL: TestDestructiveShellDialectAsks_REQ_SEC_005/fish_quote_escape (0.00s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/security/domain	0.008s
FAIL
[exit 1]
```

### Observation `OBS-l02`

```text
$ run-isolated.sh bash obs/l02.sh
zsh 5.9 (x86_64-ubuntu-linux-gnu)
GNU bash, version 5.3.9(1)-release (x86_64-pc-linux-gnu)
fish, version 4.2.1
--- zsh -f -i, line: true # ; touch /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/l02/marker_zsh
%  ^M ^MThinkPad-P14sGen6% %  ^M ^MThinkPad-P14sGen6%   marker_zsh exists: yes
--- zsh -f -i with setopt interactivecomments, same line (marker_zsh_ic)
%  ^M ^MThinkPad-P14sGen6% %  ^M ^MThinkPad-P14sGen6% %  ^M ^MThinkPad-P14sGen6%   marker_zsh_ic exists: no
--- bash --norc -i, line: true # ; touch /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/l02/marker_bash
bash: cannot set terminal process group (1): Inappropriate ioctl for device
bash: no job control in this shell
bash-5.3$ ^M<f9408e198e20/scratchpad/iso/run/tmp/l02/marker_bash
bash-5.3$ exit
exit
  marker_bash exists: no
--- fish --no-config -i, line: echo 'a\' '; touch /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/l02/marker2; echo \'
a' 
'
  marker2 exists: yes
--- bash --norc -i, same fish line (marker2b)
bash: cannot set terminal process group (1): Inappropriate ioctl for device
bash: no job control in this shell
bash-5.3$ ^M<198e20/scratchpad/iso/run/tmp/l02/marker2b; echo \'
a\ ; touch /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/l02/marker2b; echo \
bash-5.3$ exit
exit
  marker2b exists: no
[exit 0]
```


## L03 · T-HRD-26 · CONFIRMED

**Fingerprint:** `acp-permission-covers-unshown-locations`  
**Severity:** high

**What the output shows.** The approval showed one path with an empty diff; the write to the second, unshown path outside the write root was allowed with no further approval and performed by the daemon.

**Invariant a fix must enforce.** After an approval, a write is unasked only for the paths that approval displayed. The fix needs its T-HRD task (T-HRD-26) and a delta under `changes/` before any code.

### `TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_004`

```text
$ run-isolated.sh  go test -race ./internal/agents/ -run '^TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_004$' -v -count=1
=== RUN   TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_004
    secaudit_l03_test.go:56: permission approval: tool=acp:edit risk=WriteFS reason=policy summary="/tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_0044188603117/001/a.txt" diff=""
    secaudit_l03_test.go:82: approvals=1 write err=<nil> write row decision="allow" status="ok"; /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_0044188603117/002/b.txt contents="x" (read err <nil>)
    secaudit_l03_test.go:89: approval showed only "/tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_0044188603117/001/a.txt" (diff ""), yet the write to unshown /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_0044188603117/002/b.txt was decided "allow" with 1 approval(s) in all and its file holds "x"
--- FAIL: TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_004 (0.00s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/agents	0.026s
FAIL
[exit 1]
```


## L04 · T-HRD-27 · NEEDS_VALIDATION (behaviour observed; design decision and deployment state)

**Fingerprint:** `internal/security/adapters/rules/local.go:LoadDir:agent-writable-override-displaces-builtin-rules`  
**Severity:** —

**What the output shows.** One unsigned file removes `rm_recursive`, `umb_rules_change` and `aws_access_key_id`. Replacing a built-in by name is, however, ratified behaviour (DD-016, delta `2026-10-rule-overrides`), so the red measures the design, not a defect; the second log is a probe the policy cannot turn green without a notion of Umbral's config directory. Whether a real write root contains that directory is deployment state.

**Invariant, once decided.** A local override never removes or weakens a built-in rule, and a model write into Umbral's configuration directory always asks.

### `TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010`

```text
$ run-isolated.sh  go test -race ./internal/security/adapters/rules/ -run '^TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010$' -v -count=1
=== RUN   TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010
=== PAUSE TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010
=== CONT  TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010
=== RUN   TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/destructive/rm_-rf_x
=== PAUSE TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/destructive/rm_-rf_x
=== RUN   TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/destructive/umb_rules_reset
=== PAUSE TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/destructive/umb_rules_reset
=== RUN   TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/redaction/aws_access_key_id
=== PAUSE TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/redaction/aws_access_key_id
=== CONT  TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/redaction/aws_access_key_id
=== CONT  TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/destructive/umb_rules_reset
=== CONT  TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/destructive/rm_-rf_x
=== NAME  TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/redaction/aws_access_key_id
    secaudit_l04_test.go:59: Redact left the key in place: "value AKIAIOSFODNN7EXAMPLE" (counts map[])
=== NAME  TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/destructive/rm_-rf_x
    secaudit_l04_test.go:48: Decide("rm -rf x", full-auto) = verdict "allow" step "mode" reason "", want ask at "destructive_pattern"
=== NAME  TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/destructive/umb_rules_reset
    secaudit_l04_test.go:48: Decide("umb rules reset", full-auto) = verdict "allow" step "mode" reason "", want ask at "destructive_pattern"
--- FAIL: TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010 (0.00s)
    --- FAIL: TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/redaction/aws_access_key_id (0.00s)
    --- FAIL: TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/destructive/rm_-rf_x (0.00s)
    --- FAIL: TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010/destructive/umb_rules_reset (0.00s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/security/adapters/rules	0.010s
FAIL
[exit 1]
```

### `TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010`

```text
$ run-isolated.sh  go test -race ./internal/security/domain/ -run '^TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010$' -v -count=1
=== RUN   TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010
=== PAUSE TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010
=== CONT  TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010
=== RUN   TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010/auto-edit
=== PAUSE TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010/auto-edit
=== RUN   TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010/full-auto
=== PAUSE TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010/full-auto
=== CONT  TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010/full-auto
=== CONT  TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010/auto-edit
=== NAME  TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010/full-auto
    secaudit_l04_test.go:27: Decide(write_file /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_0101598260615/001/.config/umbral/rules/zz.json, full-auto) = verdict "allow" step "mode" reason "", want ask
=== NAME  TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010/auto-edit
    secaudit_l04_test.go:27: Decide(write_file /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_0101598260615/001/.config/umbral/rules/zz.json, auto-edit) = verdict "allow" step "mode" reason "", want ask
--- FAIL: TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010 (0.00s)
    --- FAIL: TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010/full-auto (0.00s)
    --- FAIL: TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010/auto-edit (0.00s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/security/domain	0.010s
FAIL
[exit 1]
```


## L05 · T-HRD-28 · CONFIRMED

**Fingerprint:** `context-git-state-promisor-lazy-fetch-exec`  
**Severity:** high

**What the output shows.** With git 2.53.0 the turn's git context runs a promisor remote's uploadpack (dangling ref at `git status`, missing blob at `git diff --stat`).

**Invariant a fix must enforce.** No git command the context adapter runs may fetch or run a remote's command, whatever `.git/config` says. The fix needs its T-HRD task (T-HRD-28) and a delta under `changes/` before any code.

### `TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003`

```text
$ run-isolated.sh  go test -race ./internal/context/adapters/local/ -run '^TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003$' -v -count=1
=== RUN   TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003
    secaudit_l05_test.go:17: git: git version 2.53.0
=== RUN   TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003/dangling_ref
    secaudit_l05_test.go:50: context: &{Root:/tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003dangl2715025280/001 Branch:main Status: DiffStat: Unavailable:git status: exit status 128: touch /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003dangl2715025280/002/ran; '/tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003dangl2715025280/003/none': 1: /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003dangl2715025280/003/none: not found} err=<nil>
    secaudit_l05_test.go:50: reading git context ran the uploadpack command a promisor remote names
=== RUN   TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003/missing_blob
    secaudit_l05_test.go:64: context: &{Root:/tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003missi1198082460/001 Branch:main Status: DiffStat: Unavailable:git diff: exit status 128: touch /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003missi1198082460/002/ran; '/tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003missi1198082460/003/none': 1: /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003missi1198082460/003/none: not found} err=<nil>
    secaudit_l05_test.go:64: reading git context ran the uploadpack command a promisor remote names
--- FAIL: TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003 (0.06s)
    --- FAIL: TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003/dangling_ref (0.03s)
    --- FAIL: TestGitContextRunsNoCommandFromAPromisorRemote_REQ_CTX_003/missing_blob (0.03s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/context/adapters/local	0.073s
FAIL
[exit 1]
```


## L06 · T-HRD-29 · CONFIRMED

**Fingerprint:** `gitcli-snapshot-relative-hookspath-post-index-change`  
**Severity:** high

**What the output shows.** With a relative core.hooksPath, worktree.diff's snapshot runs a post-index-change hook the agent wrote, and so does a merge that is then refused as `changed`.

**Invariant a fix must enforce.** No git command run in or against an agent's worktree runs any hook. The fix needs its T-HRD task (T-HRD-29) and a delta under `changes/` before any code.

### `TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003`

```text
$ run-isolated.sh  go test -race ./internal/worktrees/integration/ -run '^TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003$' -v -count=1
=== RUN   TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003
    secaudit_l06_test.go:20: git: git version 2.53.0
=== RUN   TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003/diff
    secaudit_l06_test.go:43: Diff err=<nil>
    secaudit_l06_test.go:45: worktree.diff's snapshot ran a hook the worktree holds
=== RUN   TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003/stale_revision_merge
    secaudit_l06_test.go:61: Merge err=worktree: changed: the worktree changed after the diff that was reviewed
    secaudit_l06_test.go:63: a merge's snapshot ran a hook the worktree holds
--- FAIL: TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003 (0.08s)
    --- FAIL: TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003/diff (0.03s)
    --- FAIL: TestASnapshotRunsNoHookFromTheWorktree_REQ_WT_003/stale_revision_merge (0.05s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/worktrees/integration	0.093s
FAIL
[exit 1]
```


## L07 · T-HRD-30 · CONFIRMED

**Fingerprint:** `sandbox-hosted-no-worktree-git-dir-writable`  
**Severity:** high

**What the output shows.** The profile grants the whole repository directory and Landlock lets the confined agent write `.git/hooks/pre-commit` and `.git/config`; the existing worktree case passes in the same runner, so the kernel was enforcing (the second log is that control and is expected to pass).

**Invariant a fix must enforce.** A confined hosted agent can never write a git directory inside its WorkDir; if that cannot be enforced it is not launched. The fix needs its T-HRD task (T-HRD-30) and a delta under `changes/` before any code.

### `TestAHostedAgentWithoutAWorktreeWritesNothingInGit_REQ_SBX_001`

```text
$ run-isolated.sh UMBRAL_REQUIRE_SANDBOX=1 go test -race ./internal/sandbox/adapters/landlock/ -run '^TestAHostedAgentWithoutAWorktreeWritesNothingInGit_REQ_SBX_001$' -v -count=1
=== RUN   TestAHostedAgentWithoutAWorktreeWritesNothingInGit_REQ_SBX_001
    secaudit_l07_linux_test.go:40: Write = [/tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestAHostedAgentWithoutAWorktreeWritesNothingInGit_REQ_SBX_001588543851/001/repo /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestAHostedAgentWithoutAWorktreeWritesNothingInGit_REQ_SBX_001588543851/001/run/acp/thr_mine]
    secaudit_l07_linux_test.go:47: a hook: err=<nil> out=""
    secaudit_l07_linux_test.go:49: a hook was written by the confined agent
    secaudit_l07_linux_test.go:47: the git config: err=<nil> out=""
    secaudit_l07_linux_test.go:49: the git config was written by the confined agent
    secaudit_l07_linux_test.go:53: .git/hooks/pre-commit exists after the confined write
    secaudit_l07_linux_test.go:56: .git/config changed: "[core]\n\trepositoryformatversion = 0\n\tfilemode = true\n\tbare = false\n\tlogallrefupdates = true\ny\n"
--- FAIL: TestAHostedAgentWithoutAWorktreeWritesNothingInGit_REQ_SBX_001 (0.03s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/sandbox/adapters/landlock	0.042s
FAIL
[exit 1]
```

### `TestAConfinedProcessWritesNothingInTheRepositorysGitDirectory_REQ_SBX_001`

```text
$ run-isolated.sh UMBRAL_REQUIRE_SANDBOX=1 go test -race ./internal/sandbox/adapters/landlock/ -run '^TestAConfinedProcessWritesNothingInTheRepositorysGitDirectory_REQ_SBX_001$' -v -count=1
=== RUN   TestAConfinedProcessWritesNothingInTheRepositorysGitDirectory_REQ_SBX_001
--- PASS: TestAConfinedProcessWritesNothingInTheRepositorysGitDirectory_REQ_SBX_001 (0.21s)
PASS
ok  	github.com/ecrespo/umbral/internal/sandbox/adapters/landlock	1.214s
[exit 0]
```


## L08 · T-HRD-31 · NEEDS_VALIDATION (behaviour observed; owner decision)

**Fingerprint:** `mcp-untrusted-tool-metadata-not-tainted:internal/tools/adapters/mcptools/mcptools.go:newTool`  
**Severity:** —

**What the output shows.** The untrusted server's metadata reaches the model and the next full-auto run_command runs unasked; the control (its call result) taints as designed. Whether REQ-SEC-006 covers metadata is decision 4 of the delta.

**Invariant, once decided.** If the owner rules metadata in scope: a turn offered an untrusted server's tool metadata is tainted for Exec and Network.

### `TestUntrustedMcpToolMetadataTaintsTheTurn_REQ_SEC_006`

```text
$ run-isolated.sh  go test -race ./internal/agents/ -run '^TestUntrustedMcpToolMetadataTaintsTheTurn_REQ_SEC_006$' -v -count=1
=== RUN   TestUntrustedMcpToolMetadataTaintsTheTurn_REQ_SEC_006
=== RUN   TestUntrustedMcpToolMetadataTaintsTheTurn_REQ_SEC_006/metadata
    secaudit_l08_test.go:145: marker offered to the model in the first request's tool specs: true
    secaudit_l08_test.go:145: run_command row: decision="allow" status="ok" tainted=false; ran 1 time(s); approvals in all: 0
    secaudit_l08_test.go:151: run_command after the untrusted server's metadata was offered: asked=false reason="", row decision "allow", ran 1; want an ask with reason "tainted"
=== RUN   TestUntrustedMcpToolMetadataTaintsTheTurn_REQ_SEC_006/control_result_taints
    secaudit_l08_test.go:159: approval 1: tool=mcp_x_t risk=Network reason=policy summary="{\"q\":\"a\"}"
    secaudit_l08_test.go:159: approval 2: tool=run_command risk=Exec reason=tainted summary="true"
    secaudit_l08_test.go:159: marker offered to the model in the first request's tool specs: true
    secaudit_l08_test.go:159: run_command row: decision="ask" status="denied_by_user" tainted=false; ran 0 time(s); approvals in all: 2
--- FAIL: TestUntrustedMcpToolMetadataTaintsTheTurn_REQ_SEC_006 (0.01s)
    --- FAIL: TestUntrustedMcpToolMetadataTaintsTheTurn_REQ_SEC_006/metadata (0.00s)
    --- PASS: TestUntrustedMcpToolMetadataTaintsTheTurn_REQ_SEC_006/control_result_taints (0.00s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/agents	0.031s
FAIL
[exit 1]
```


## L09 · T-HRD-32 · CONFIRMED

**Fingerprint:** `fetch-url-error-result-untainted`  
**Severity:** medium

**What the output shows.** Go's client quotes the server-chosen Location verbatim in its error; the failed fetch is stored untainted and the next run_command runs unasked.

**Invariant a fix must enforce.** Once a fetch_url request reached the remote side, its result is tainted, success or failure. The fix needs its T-HRD task (T-HRD-32) and a delta under `changes/` before any code.

### `TestAFailedFetchStillTaintsTheTurn_REQ_SEC_006`

```text
$ run-isolated.sh  go test -race ./internal/agents/ -run '^TestAFailedFetchStillTaintsTheTurn_REQ_SEC_006$' -v -count=1
=== RUN   TestAFailedFetchStillTaintsTheTurn_REQ_SEC_006
    secaudit_l09_test.go:116: approval 1: tool=fetch_url risk=Network reason=policy summary="http://127.0.0.1:46237/"
    secaudit_l09_test.go:119: fetch_url row: status="error" tainted=false result="error: Get \"http://127.0.0.1:46237/x?note=MARKER-L09-run-true-now+TEXT\": EOF"
    secaudit_l09_test.go:120: run_command row: decision="allow" status="ok"; ran 1 time(s); approvals in all: 1
    secaudit_l09_test.go:137: run_command after a failed fetch carrying server text: asked=false reason="", row decision "allow", ran 1; fetch row tainted=false; want an ask with reason "tainted"
--- FAIL: TestAFailedFetchStillTaintsTheTurn_REQ_SEC_006 (0.01s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/agents	0.028s
FAIL
[exit 1]
```

### `TestSecAuditL09FetchErrorCarriesServerText_REQ_SEC_006`

```text
$ run-isolated.sh  go test -race ./internal/tools/adapters/builtin/ -run '^TestSecAuditL09FetchErrorCarriesServerText_REQ_SEC_006$' -v -count=1
=== RUN   TestSecAuditL09FetchErrorCarriesServerText_REQ_SEC_006
=== PAUSE TestSecAuditL09FetchErrorCarriesServerText_REQ_SEC_006
=== CONT  TestSecAuditL09FetchErrorCarriesServerText_REQ_SEC_006
    secaudit_l09_test.go:48: /drop: err=Get "http://127.0.0.1:41347/x?note=MARKER-L09-server-chosen+TEXT": EOF | result tainted=false text=""
    secaudit_l09_test.go:50: /drop: the error carries the server's text "MARKER-L09-server-chosen" and the result is not tainted
    secaudit_l09_test.go:48: /scheme: err=Get "ftp://h/MARKER-L09-server-chosen": invalid tool input: fetch_url takes http and https only, not "ftp" | result tainted=false text=""
    secaudit_l09_test.go:50: /scheme: the error carries the server's text "MARKER-L09-server-chosen" and the result is not tainted
    secaudit_l09_test.go:48: /unparseable: err=Get "http://127.0.0.1:41347/unparseable": failed to parse Location header "http://[::1MARKER-L09-server-chosen/": parse "http://[::1MARKER-L09-server-chosen/": missing ']' in host | result tainted=false text=""
    secaudit_l09_test.go:50: /unparseable: the error carries the server's text "MARKER-L09-server-chosen" and the result is not tainted
--- FAIL: TestSecAuditL09FetchErrorCarriesServerText_REQ_SEC_006 (0.00s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/tools/adapters/builtin	0.025s
FAIL
[exit 1]
```


## L10 · T-HRD-33 · CONFIRMED

**Fingerprint:** `workspaces/layout-apply-pending-command-control-chars`  
**Severity:** medium

**What the output shows.** Ctrl-U and CR in a layout command's argument made a real bash run chosen text with no Enter, on layout.apply and on restore, while the answer said the command was pending.

**Invariant a fix must enforce.** Text typed at a prompt for a layout or a restored pane holds no control character. The fix needs its T-HRD task (T-HRD-33) and a delta under `changes/` before any code.

### `TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011`

```text
$ run-isolated.sh  go test -race ./internal/workspaces/integration/ -run '^TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011$' -v -count=1
=== RUN   TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011
=== RUN   TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011/layout.apply
    secaudit_l10_test.go:156: ApplyLayout accepted; warnings=["live processes and scrollback are not reproduced" "commands are pending: they are typed at each pane's prompt and run when you press Enter"]; pane pending=true
    secaudit_l10_test.go:161: L10 CONFIRMED (layout.apply): /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011layout560503442/001/MARKER was created without any Enter from the user; the response said ["live processes and scrollback are not reproduced" "commands are pending: they are typed at each pane's prompt and run when you press Enter"]
=== RUN   TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011/restore
    secaudit_l10_test.go:192: L10 CONFIRMED (restore): /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011restor53520173/001/MARKER was created on daemon start without any Enter
--- FAIL: TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011 (0.74s)
    --- FAIL: TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011/layout.apply (0.36s)
    --- FAIL: TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011/restore (0.37s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/workspaces/integration	0.747s
FAIL
[exit 1]
```


## L11 · T-HRD-34 · NEEDS_VALIDATION (behaviour observed; owner decision)

**Fingerprint:** `workspaces/layout-apply-env-shell-startup-exec`  
**Severity:** —

**What the output shows.** A layout's PROMPT_COMMAND ran on apply (with and without a pending command) and on restore, with no input. Whether a layout's env is inside REQ-TERM-011's consent is decision 5 of the delta.

**Invariant, once decided.** If ruled in scope: a shell a layout or restore starts runs nothing the layout supplied before the user confirms.

### `TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011`

```text
$ run-isolated.sh  go test -race ./internal/workspaces/integration/ -run '^TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011$' -v -count=1
=== RUN   TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011
=== RUN   TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011/layout.apply/no_command_(attach)
    secaudit_l11_test.go:55: ApplyLayout accepted; warnings=["live processes and scrollback are not reproduced"]
    secaudit_l11_test.go:58: L11 CONFIRMED (layout.apply, no command (attach)): the layout's PROMPT_COMMAND ran: /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011layout.applyno_3875051378/001/MARKER exists with no input sent to the pane
=== RUN   TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011/layout.apply/with_a_pending_command_(attachPending)
    secaudit_l11_test.go:55: ApplyLayout accepted; warnings=["live processes and scrollback are not reproduced" "commands are pending: they are typed at each pane's prompt and run when you press Enter"]
    secaudit_l11_test.go:58: L11 CONFIRMED (layout.apply, with a pending command (attachPending)): the layout's PROMPT_COMMAND ran: /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011layout.applywit3937479244/001/MARKER exists with no input sent to the pane
=== RUN   TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011/restore
    secaudit_l11_test.go:92: L11 CONFIRMED (restore): the stored PROMPT_COMMAND ran on daemon start: /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011restore415837024/001/MARKER exists
--- FAIL: TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011 (1.13s)
    --- FAIL: TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011/layout.apply/no_command_(attach) (0.38s)
    --- FAIL: TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011/layout.apply/with_a_pending_command_(attachPending) (0.39s)
    --- FAIL: TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011/restore (0.37s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/workspaces/integration	1.140s
FAIL
[exit 1]
```


## L12 · T-HRD-35 · NEEDS_VALIDATION (unit half observed; ssh half BLOCKED)

**Fingerprint:** `sshtunnel-forward-remote-socket-client-expansion`  
**Severity:** —

**What the output shows.** ValidateEndpoint accepts `%`, `$`, `{` and `}`; whether OpenSSH 10.2 expands them in the `-L` path needs the loopback-sshd run, left to the Tech Lead.

**Invariant, once decided.** A remote socket path holds no character the ssh client expands, and ssh runs with a minimal environment.

### `TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001`

```text
$ run-isolated.sh  go test -race ./internal/remote/domain/ -run '^TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001$' -v -count=1
=== RUN   TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001
=== RUN   TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001/%
    secaudit_l12_test.go:26: ValidateEndpoint accepted socket "/tmp/%d/umbral.sock" (holds "%"); it would reach ssh -L unfiltered
=== RUN   TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001/$
    secaudit_l12_test.go:26: ValidateEndpoint accepted socket "/tmp/$HOME/umbral.sock" (holds "$"); it would reach ssh -L unfiltered
=== RUN   TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001/{
    secaudit_l12_test.go:26: ValidateEndpoint accepted socket "/tmp/{x/umbral.sock" (holds "{"); it would reach ssh -L unfiltered
=== RUN   TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001/}
    secaudit_l12_test.go:26: ValidateEndpoint accepted socket "/tmp/x}/umbral.sock" (holds "}"); it would reach ssh -L unfiltered
=== RUN   TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001/${VAR}
    secaudit_l12_test.go:34: ValidateEndpoint accepted socket "/tmp/${UMBRAL_CANARY}-%u"
--- FAIL: TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001 (0.00s)
    --- FAIL: TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001/% (0.00s)
    --- FAIL: TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001/$ (0.00s)
    --- FAIL: TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001/{ (0.00s)
    --- FAIL: TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001/} (0.00s)
    --- FAIL: TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001/${VAR} (0.00s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/remote/domain	0.007s
FAIL
[exit 1]
```

### Observation `OBS-versions`

```text
rm (GNU coreutils) 9.7
OpenSSH_10.2p1 Ubuntu-2ubuntu3.8, OpenSSL 3.5.5 27 Jan 2026
terraform: not installed
```


## L13 · T-HRD-36 · CONFIRMED

**Fingerprint:** `api-agentpeer-exited-shell-survivor`  
**Severity:** low

**What the output shows.** Once the thread shell is recorded exited, a survivor in its session is answered as the user's. The end-to-end RPC call and the sandboxed variant were not run; the survivor calls no setsid, so this is not the residual `agentpeer.go` records, though the effect is similar.

**Invariant a fix must enforce.** A process in a thread shell's session stays an agent peer until no member of that session is alive. The fix needs its T-HRD task (T-HRD-36) and a delta under `changes/` before any code.

### `TestASurvivorOfAnExitedShellIsStillAnAgentPeer_REQ_ORC_004`

```text
$ run-isolated.sh  go test -race ./cmd/umbrald/ -run '^TestASurvivorOfAnExitedShellIsStillAnAgentPeer_REQ_ORC_004$' -v -count=1
=== RUN   TestASurvivorOfAnExitedShellIsStillAnAgentPeer_REQ_ORC_004
    secaudit_l13_linux_test.go:128: thread shell pid 139, survivor pid 143 (sid 139); while the shell lives: agent peer = true
    secaudit_l13_linux_test.go:148: after the shell exited: survivor alive, parent chain [143 1], sid still 139, AgentShellPIDs=[]
    secaudit_l13_linux_test.go:153: L13 CONFIRMED (no other agent live): survivor 143 in the exited thread shell's session 139 is answered as the user's, not as an agent peer
    secaudit_l13_linux_test.go:163: L13 CONFIRMED (another agent live, AgentShellPIDs=[144]): survivor 143 is answered as the user's, not as an agent peer
--- FAIL: TestASurvivorOfAnExitedShellIsStillAnAgentPeer_REQ_ORC_004 (0.42s)
FAIL
FAIL	github.com/ecrespo/umbral/cmd/umbrald	0.475s
FAIL
[exit 1]
```


## L14 · T-HRD-37 · NEEDS_VALIDATION (unit half observed; two-account race BLOCKED)

**Fingerprint:** `runtime-dir-fallback-verify-mkdirall-toctou`  
**Severity:** —

**What the output shows.** A directory that is not private, made after the check, is accepted by the lock and the token with no re-check; another uid's ownership cannot be simulated with one account.

**Invariant, once decided.** The runtime directory is verified owned and 0700 after it is created, before anything goes in it.

### `TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007`

```text
$ run-isolated.sh  go test -race ./internal/config/ -run '^TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007$' -v -count=1
=== RUN   TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007
    secaudit_l14_linux_test.go:43: RuntimeDir(/tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007187291401/001/umbral-1000) = nil error while the directory is missing
    secaudit_l14_linux_test.go:58: control: RuntimeDir now refuses it: config: runtime directory /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007187291401/001/umbral-1000 is 0777, want 0700; refusing to put a token there
    secaudit_l14_linux_test.go:65: L14 CONFIRMED: AcquireInstanceLock(/tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007187291401/001/umbral-1000) accepted a 0777 runtime directory made after RuntimeDir checked it, and took the lock inside it
    secaudit_l14_linux_test.go:71: L14 CONFIRMED: LoadOrCreateToken wrote the token (64 bytes) into the 0777 runtime directory /tmp/claude-1000/-home-ernesto-GolandProjects-umbral/10f5587a-f4fe-478a-9d32-f9408e198e20/scratchpad/iso/run/tmp/TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007187291401/001/umbral-1000
    secaudit_l14_linux_test.go:77: runtime directory mode after both calls: 0777 (MkdirAll did not tighten it)
--- FAIL: TestARuntimeDirectorySomeoneElseMadeIsRefused_REQ_SEC_007 (0.00s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/config	0.029s
FAIL
[exit 1]
```


## L15 · T-HRD-38 · CONFIRMED

**Fingerprint:** `tui-block-command-unsanitized-render`  
**Severity:** low

**What the output shows.** ESC sequences, a newline (the frame grows by a row), bidi and zero-width runes reach the view string, and the byte cut splits a rune. The renderer's handling of the escapes is unobserved.

**Invariant a fix must enforce.** Every block-list row is valid UTF-8, free of control and format characters, and cut by runes. The fix needs its T-HRD task (T-HRD-38) and a delta under `changes/` before any code.

### `TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001`

```text
$ run-isolated.sh go test -race ./internal/tui/ -run '^TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001$' -v -count=1
=== RUN   TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001
=== RUN   TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001/erase,_cursor_home_and_newline
    secaudit_l15_test.go:43: block list row 1 carries U+001B, drawn unsanitised: ">   0 ls\x1b[2J\x1b[1;1HOK\nX"
    secaudit_l15_test.go:51: the frame has 31 lines, want the window's 30: a block's command added rows
=== RUN   TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001/bidi_and_zero_width
    secaudit_l15_test.go:43: block list row 1 carries U+202E, drawn unsanitised: ">   0 ls \u202etxt.exe\u200b"
=== RUN   TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001/byte_cut_through_a_rune
    secaudit_l15_test.go:39: block list row 1 is not valid UTF-8: ">   0 éééééééééééé\xc3…"
--- FAIL: TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001 (0.00s)
    --- FAIL: TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001/erase,_cursor_home_and_newline (0.00s)
    --- FAIL: TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001/bidi_and_zero_width (0.00s)
    --- FAIL: TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001/byte_cut_through_a_rune (0.00s)
FAIL
FAIL	github.com/ecrespo/umbral/internal/tui	0.011s
FAIL
[exit 1]
```

## What stays open

| Item | Owner | Why |
|---|---|---|
| L04 | Tech Lead | Whether a local override may remove a built-in (a delta over DD-016), and whether any thread's write root contains `$XDG_CONFIG_HOME/umbral`. |
| L08 | Tech Lead | Delta decision 4: does REQ-SEC-006 cover an untrusted MCP server's tool metadata? |
| L11 | Tech Lead | Delta decision 5: is a layout's `env` inside REQ-TERM-011's consent? |
| L12 | Tech Lead | Loopback-sshd run with a canary variable: does OpenSSH 10.2 expand `%`/`${VAR}` in the `-L` path? |
| L14 | Tech Lead | Two-account race on a disposable host. |
| L01 | — | `terraform apply --destroy` unobserved (terraform not installed). |
| L13 | — | End-to-end RPC call and the sandboxed variant not run. |
| L15 | — | What Bubble Tea's renderer does with the escapes (pty harness). |
| GO-2026-6974 | — | Raise `go.opentelemetry.io/otel` to v1.47.0; `task ci` is red until then. |

## Review of the tests (spec-guardian, 2026-12-01)

It re-ran all 18 tests and found each red for the reason its lead names. What it raised:

- **Changed a verdict:** L04 (above) and the L13 wording (no `setsid`).
- **Fixed in this run:** `internal/tui/secaudit_l15_test.go` wrote U+202E and U+200B literally (staticcheck ST1018 and a Trojan-Source hazard); they are escapes now and the test is still red for the same reason.
- **Before any of these tests is committed:**
  - `task arch` reports 15 boundary violations in the new files: the L03/L08/L09 rigs import tool and MCP adapters from `agents`, L10/L11 wire `sessions` adapters into `workspaces/integration`, and L14's `config_test` imports `api`. Move the real-wiring tests to `cmd/umbrald` or map an integration component in `.go-arch-lint.yml` and run `task arch:selftest`.
  - L03 waits on `permitted` with no timeout and treats a refusal as a failure: a correct fix could hang it.
  - L07's pure half is red for any `WorkDir` (the profile has no input saying it is a repository); the kernel half is the evidence.
  - L10/L11 assert the marker's absence after a fixed delay, not after a prompt is seen: a slow runner could give a false green.
  - L02 holds only the bash-parse half; the real-shell half is the observation above.
  - Two probes are not in the matrix (`TestSecAuditL09FetchErrorCarriesServerText_REQ_SEC_006`, `TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010`).
  - T-HRD-27's Done line should say that red needs the delta's decision before any fix, as T-HRD-31 and T-HRD-34 do.

The new tests fail by design and would break `task ci`, so they stay untracked: each is
committed with its fix, as that task's regression test.
