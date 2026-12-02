# Prompt · Validate the 2026-11-30 security audit leads

Paste the block below into Claude Code at the repository root, on a machine with the Go
toolchain of `go.mod`, libghostty-vt and git ≥ 2.34 (the same setup `task ci` needs).

```
You are working in Umbral (Go, see go.mod). Read specs/constitution.md, AGENTS.md,
SECURITY.md, then docs/security/audit-2026-11-30/README.md and
docs/security/audit-2026-11-30/NEEDS-VALIDATION.md in full.

Goal: turn each of the 15 audit leads (L01 … L15) into an observed result. Every lead
names a "Bounded local plan": a Go test or a minimal harness. Write that test, run it,
and record whether the lead is CONFIRMED, REFUTED or still BLOCKED. This task validates;
it does not fix. Do not change any non-test file.

Confidentiality (SECURITY.md): these leads are unfixed. Work on a local branch only.
Do not push, do not open an issue or a pull request, do not paste lead text into a
commit message. First add `docs/security/` to `.git/info/exclude` so the audit files
are not staged by accident. Stop and ask before anything leaves this machine.

Setup
1. `git status` must be clean apart from docs/security/. Create the local branch
   `test/sec-audit-2026-11-validation` from develop.
2. Run `task ci` once before writing anything and keep its result as the baseline.
   If it is not green, stop and report that instead of continuing.

Per lead, in the order L01 … L15
3. Re-read every source line the lead's trace cites. If the code no longer matches
   the trace (the audit was at 666e6d1), say so and mark the lead STALE instead of
   forcing a test.
4. Use the test-author subagent to write the test from the lead's local plan:
   - `_test.go` files only, beside the package the plan names, reusing that
     package's existing fixtures and helpers (acpRig, the layout and worktree
     integration fixtures, httptest, t.TempDir).
   - Each lead is a task, L01 = T-HRD-24 … L15 = T-HRD-38, in
     specs/tasks/umbral-hardening-tasks.md (delta changes/2026-11-security-audit).
     Use the test name that task's Done line and the traceability matrix give;
     where it differs from the name in NEEDS-VALIDATION.md, the task's name wins.
   - Assert the SECURE invariant (for L01: the abbreviated flag IS matched as
     destructive and the decision is ask). A failing test therefore means the
     lead is confirmed; a passing test means it is refuted.
   - Dummy data only: temporary directories, a temporary HOME and XDG dirs, local
     git repositories created by the test, httptest servers on loopback. No real
     credentials, no provider, no `live` build tag, no network beyond loopback,
     nothing written outside t.TempDir.
   - A marker-file effect (L05, L06, L10, L11) stops at the marker: the planted
     command only touches a file inside the test's temporary directory.
5. Run exactly that test: `go test -race ./<package>/ -run '<TestName>' -v -count=1`.
   Keep the complete raw output.
6. Leads that need more than a Go test:
   - L02: besides the unit test, run the two lines through an interactive zsh
     (`zsh -f -i`, interactive_comments unset) and fish if installed, with the
     destructive word replaced by `touch <tmp>/marker`, and record what each shell
     executed.
   - L12: do not start or contact any sshd. Record the installed `ssh -V`, and
     write the unit test that ValidateEndpoint refuses a socket path containing
     `%`, `$`, `{` or `}`. Leave the loopback-sshd observation to the Tech Lead
     and mark that half BLOCKED.
   - L14: unit level only (verifyPrivateDir on a missing path, then a 0777
     directory and AcquireInstanceLock / LoadOrCreateToken). The two-account race
     stays BLOCKED for the Tech Lead.
   - L07 kernel half and any Landlock test: run only where the sandbox enforces
     (UMBRAL_REQUIRE_SANDBOX=1 passes on this machine); otherwise run the pure
     AgentProfile unit test and mark the kernel half BLOCKED with the reason.
   - L08 and L11 also carry an owner decision about what the requirement covers.
     Report the observed behaviour and restate the question; do not decide it.

Record
7. Write docs/security/audit-2026-11-30/RESULTS.md with one section per lead:
   lead id and fingerprint; verdict (CONFIRMED / REFUTED / BLOCKED / STALE); the
   test file and test name; the exact command; the complete raw `go test -v`
   output of that test in a fenced block, not a summary of it; for a manual
   observation, the exact command and its raw output; and one sentence on what
   the output shows. A verdict with no raw output attached is not accepted.
8. Close with a table of the 15 verdicts and the list of what stays BLOCKED and
   why.

Finish
9. Leave the new tests uncommitted in the working tree and report `git status`.
   Tests that fail by design would break `task ci`, so committing them is the
   Tech Lead's call: either together with each fix, or skipped with a reference
   to the task that fixes them.
10. Do not propose fixes in code. For each CONFIRMED lead, add to RESULTS.md the
    one-line invariant a fix must enforce and note that the change needs a delta
    under changes/ and a T-HRD task before any code, per the constitution.
11. Run spec-guardian over the new test files and include its findings.

Out of scope: the 14 deferred coverage units, the 4 rejected candidates, any
refactor, lat.md updates, and anything on the network.
```

## After the run

- Each CONFIRMED lead becomes its own task and branch (`feat/T-HRD-<n>-<slug>`) with a delta
  under `changes/`, the validation test as its regression test, and severity assigned then.
- Send `RESULTS.md` back to the audit so `findings.json` can move those records from
  `needs_validation` to `confirmed` or `rejected` with the observed evidence.
