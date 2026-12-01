# Delta — the fifteen leads of the 2026-11-30 security audit become hardening tasks

| Field | Value |
|---|---|
| **Status** | `PROPOSED` on 2026-11-30 at the Tech Lead's order ("las 15 pistas de seguridad agrégalas como tareas usando SDD"); the Tech Lead's to ratify |
| **Date** | 2026-11-30 |
| **Task** | T-HRD-24 … T-HRD-38 |
| **REQ** | none reworded yet: REQ-SEC-005, 006, 007, 010, REQ-ACP-004, REQ-CTX-003, REQ-WT-003, REQ-SBX-001, REQ-TERM-011, REQ-RMT-001, REQ-ORC-004 and REQ-TUI-001 as they stand; decisions 4 and 5 may reword REQ-SEC-006 and REQ-TERM-011 |
| **Raised by** | the source-only security audit of commit `666e6d1` (`docs/security/audit-2026-11-30/`) |
| **Depends on** | — |

## Evidence

- The audit read the repository without building or running it. It left no confirmed
  vulnerability and no severity: it left fifteen leads, L01 to L15, each a source trace that an
  independent verifier re-read line by line, and each waiting for one observed result.
  `docs/security/audit-2026-11-30/NEEDS-VALIDATION.md` holds the trace, the evidence, the
  blocker and a bounded local test plan for every lead; `findings.json` holds the records.
- Their common shape: what the policy decides on and what is then run or written are not the
  same object. A line is parsed as bash and read by zsh or fish; a destructive pattern knows
  one spelling of a flag; an approval shows one path and covers several; git reads
  configuration an agent may write; Umbral's own configuration directory and `.git` are
  ordinary writable content for the agent's file tools.
- Four further candidates were refuted by their verifier and are kept as `rejected` in
  `findings.json`. They get no task.

## Decisions

1. **One task per lead, in the audit's priority order**: L01 is T-HRD-24 and L15 is T-HRD-38.
   A lead is not a defect until its test is red, so every task has two halves and the second
   is conditional.
2. **Tests first, and the test decides** (Art. 2). Each task first writes the test of the
   lead's local plan, asserting the secure invariant and named after its REQ as the matrix
   names it. Red confirms the lead; green refutes it, and the task then closes on the test
   alone, with the refutation recorded in the execution log.
3. **A confirmed lead is fixed in the same task**, at the last trusted decision point and with
   the smallest change that enforces the invariant the task states. A fix that needs a
   decision this delta does not hold gets its own delta before any code.
4. **Open, the Tech Lead's (L08, T-HRD-31):** whether REQ-SEC-006 covers the tool descriptions
   and input schemas an untrusted MCP server supplies, as it covers that server's results, or
   whether they are an accepted exception like the skill catalog. The task measures; it does
   not decide.
5. **Open, the Tech Lead's (L11, T-HRD-34):** whether a layout's `env` falls inside the consent
   REQ-TERM-011 describes. REQ-WS-005 asks that a layout's environment be reproduced;
   REQ-TERM-011 says applying a layout is not consent to run.
6. **Severity is assigned when a lead is confirmed**, not before, and with it whether the task
   gates release 0.1. Until then none of the fifteen is a release gate.
7. **Nothing leaves the machine before the Tech Lead says so.** `SECURITY.md` keeps unfixed
   reports out of public view. These tasks, this delta and `docs/security/` describe unfixed
   leads; whether they are committed to the public repository, kept on a private branch or
   moved to a security advisory until fixed is decided before the first push.

## What it does not close

- The fourteen areas the audit's final critic left unreviewed, listed as `deferred` in
  `docs/security/audit-2026-11-30/coverage-ledger.json`: the Windows IPC path, an agent's
  writes to the SQLite store and to `config.toml`, `internal/integrations`, the OpenRouter
  adapter, among others. A second audit run takes them.
- The audit's hardening notes, which no verifier re-read. Each becomes a task only when the
  Tech Lead picks it.
- The halves two leads leave to a person: L12's loopback `sshd` run and L14's two-account
  race. T-HRD-35 and T-HRD-37 cover what a test can hold.
- **Open question for the Tech Lead, raised by T-HRD-29's review (2026-12-01).** Landing runs,
  in the main copy, files the approved diff added or changed when the user's configuration
  names them by a relative path: under `core.hooksPath=.hooks` the cherry-pick runs the
  reviewed `post-index-change` and the commit the reviewed `pre-commit` — a conflicted
  cherry-pick rolled back included — and a relative `core.fsmonitor` is run by the commit.
  That is what the user's `git commit` would do with that content (REQ-WT-004), and the
  content was in the reviewed diff, but no spec says that approving a merge may execute it,
  and a per-hunk reviewer may not see it. Options: flag a reviewed path under a relative
  hooks or fsmonitor path in the review; run landing hooks from the pre-merge `HEAD`'s tree;
  or record it as accepted. T-HRD-29 closes only the run **from the worktree**, before review.
- **Same class, not reproduced.** The landing snapshot keeps the user's filter drivers
  (REQ-WT-004); a driver whose command is a relative path (`filter.x.clean = ./scripts/clean`)
  runs with the agent's worktree as its cwd, before the reviewed revision is checked. Options:
  refuse a filter command that is neither absolute nor a bare `PATH` name on the landing
  snapshot, or record it as accepted. Inferred from how git starts a filter; a test comes with
  whichever answer is chosen.

## Addendum A — T-HRD-24, the destructive floor's flag spellings (2026-12-01)

Approved by the implementing agent under the Tech Lead's standing Hardening instruction
(2026-11-20) and pending the Tech Lead's review; recorded here, per decision 3, because the fix
takes decisions this delta did not hold.

- **A1. Every pattern, a rule bundle's and a local override's included (REQ-SEC-010, DD-016),
  is matched against the canonical string.** A flag reaches a pattern in the spelling its
  program reads it, so a bundle pattern written against a raw spelling — `--auto-approve` for
  terraform, a prefix such as `--recursiv` — never matches. No shipped bundle or example is
  affected. Chosen over matching both the raw and the canonical string because the canonical
  one is what the program runs; a raw match would only add a second spelling to keep in step.
- **A2. Any prefix of a listed long option is read as that option**, not only an unambiguous
  one: the normaliser does not hold each program's full option list, and an ambiguous prefix,
  which the program refuses, then asks once more. That is wrong only towards asking.
- **A3. Go-flag folding (`--x` → `-x`, `-x=true` → `-x`) applies to terraform**, the one
  listed program that parses its flags with Go's `flag` package.
- **A4. Two siblings of the lead, fixed in the same task:** `git push`'s `-f` inside a
  short-option cluster (`-uf`, `-vf`), which git's parser accepts, and the aliases of listed
  commands — helm's `del` and `un` for `uninstall`, docker's and podman's `volume remove` for
  `volume rm`.
- **A5. Not closed, found by T-HRD-24's review, each a lead for a later task:** a recursive
  `chmod`/`chown` of `/` written `//`, `/.` or `/./`, which `recursive_chmod_root`'s `/$`
  misses; and git configuration changing what runs — `git -c alias.x='reset --hard' x`,
  `git -c clean.requireForce=false clean -dx`, or the same settings persisted with
  `git config`.

## Spec changes

- `specs/tasks/umbral-hardening-tasks.md`: T-HRD-24 … T-HRD-38, their matrix rows and an
  execution-log row.
- None to the PRD, the API or the technical design until a lead is confirmed; decisions 4
  and 5 name the two requirements that may be reworded.
- Addendum A (T-HRD-24): Tech 1.112 §5.3 — the canonical spelling a pattern reads, and the
  built-in list's `-f` clusters, helm aliases and `volume remove`.

## Verification

- `python3 tools/sdd_check.py`: no ghost REQ, every task cites a REQ, every matrix row names
  a test that carries its REQ id.
- Per task, its own test, red before the fix and green after, or green from the start and
  recorded as refuted.
