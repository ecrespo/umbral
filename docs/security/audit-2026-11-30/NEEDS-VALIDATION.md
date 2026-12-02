# NEEDS-VALIDATION — umbral @ 666e6d1 (run-1, quick profile)

Unresolved, source-grounded leads in priority order. None has a severity: no target code could be built or run in this audit, so each lead carries the exact fact still to be observed and a bounded plan to observe it. Records are copied from `findings.json`; do not test against live or shared systems.

## L01. Built-in destructive patterns match only canonical flag spellings; abbreviated long options and a double-dash terraform flag pass the floor

**Fingerprint:** `policy_destructive/canonical-flag-spelling-only`

**Affected boundary:** run_command line to the PTY shell → destructive-command floor

Re-read at 666e6d1. Four DefaultDestructivePatterns recognise the destructive flag in one spelling only: rm_recursive needs a single-dash letter cluster holding r/R or the exact word --recursive; git_reset_hard the exact word --hard; git_clean_force a single-dash cluster holding f or the exact word --force; terraform_destroy 'apply ... -destroy' with a space directly before the single dash. The normaliser joins static words unchanged and has no step that expands option prefixes or folds '--' to '-', so 'rm --recursiv --force build', 'rm --r -f build', 'git reset --har', 'git clean --forc -d' and 'terraform apply --destroy' produce no pattern match; all their words are static, so no dynamic_word/unparseable fallback fires either (non-Windows). MatchDestructive then returns no match, Decide sets AllowAlways true and skips the destructive case. Consequences visible in source: (1) in full-auto, an untainted Exec whose cwd is inside the write root is allowed at the mode step without the ask REQ-SEC-005 and REQ-ORC-004 keep for the destructive list (only cwd is checked, not the paths named on the line); (2) in other modes the line still asks, but with reason 'policy', so rememberable() permits a single-command line to become a thread/always allow rule, which is refused for the canonical spelling. The architecture spec lists as accepted residuals only a program that runs a command it is given and a renamed binary; an abbreviated option of a listed program is not among them, and neither test table holds such a spelling. Limits: a tainted turn still asks (taint step precedes mode); a deny rule still denies; where the shell sandbox enforces, the effect is confined to what it permits. Not established from source: that the installed tools accept these spellings (GNU getopt_long and git parse-options unique-prefix matching, Go flag's double dash are documented tool behaviour, outside the repository; BSD/macOS rm has no long options), and the regex outcome itself was reasoned, not executed.

**Claimed root cause.** The regular expressions in DefaultDestructivePatterns hard-code one spelling per flag (internal/security/domain/policy_destructive.go:27, 29, 30, 34) and the normaliser (normaliser.command, same file, line 334) joins the words as written, with no canonicalisation of unambiguous long-option prefixes or of the single/double dash form before matching.

**Source trace**

1. `internal/agents/turn.go:540` (entrypoint, turnRun.callTool) — A model tool call for run_command is classified through cfg.Tools.Action; the command string is model-controlled. The decision is taken at line 556.
2. `internal/tools/adapters/builtin/runcommand.go:61` (propagation, runCommand.Action) — Action.Target is the raw in.Command with Risk Exec, for example 'rm --recursiv --force build'; Run passes the same string to RunForThread at line 90.
3. `internal/security/domain/policy_destructive.go:92` (propagation, MatchDestructive) — Each normalised simple command is tested against each pattern. 'rm --recursiv --force build' fails rm_recursive: the short-cluster alternative needs a letter right after one dash and the long alternative needs the exact word --recursive. n.unknown stays empty because every word is static, so the function returns no match (line 104).
4. `internal/security/domain/policy.go:224` (propagation, Policy.Decide) — isDestructive is false, so AllowAlways is true and the destructive case (line 243) is skipped; an untainted full-auto Exec with cwd inside the write root is allowed at line 248, other modes reach an allow rule (252) or the default ask with ReasonPolicy (256).
5. `internal/sessions/agent.go:107` (sink, Service.runAgent) — The command plus newline is written to the thread shell's PTY as the agent; the program named on the line then interprets the option spelling.

**Verified evidence**

- `internal/security/domain/policy_destructive.go:27` — rm_recursive: `^rm( \S+)* (-[a-zA-Z]*[rR][a-zA-Z]*|--recursive)( |$)`; '--recursiv' and '--r' satisfy neither alternative.
- `internal/security/domain/policy_destructive.go:29` — git_reset_hard: only the exact word --hard followed by a space or end.
- `internal/security/domain/policy_destructive.go:30` — git_clean_force: only a single-dash cluster holding f or the exact word --force.
- `internal/security/domain/policy_destructive.go:34` — terraform_destroy: 'apply( \S+)* -destroy' needs a space immediately before one dash, so the word '--destroy' does not match.
- `internal/security/domain/policy_destructive.go:334` — normaliser.command appends the words joined by spaces exactly as written (program reduced to its base name); no option canonicalisation exists before the patterns run.
- `internal/security/domain/policy_test.go:179` — TestDestructiveAlwaysAsk_REQ_SEC_005 lists 'rm --recursive dir' and other canonical forms; a repository-wide grep finds no abbreviated or double-dash spelling in any test or spec.
- `internal/agents/approvals.go:162` — rememberable refuses a rule only when the approval reason is destructive (or the summary holds a glob, or the Exec line is compound), so an unmatched single-command spelling can be remembered as an allow rule.
- `specs/technical/umbral-architecture.md:1074` — The accepted residuals of the floor are a program that runs a command it is given and a renamed binary; lines 1078-1080 name recursive rm, git reset --hard, git clean -f and terraform destroy/apply -destroy as on the list, with no exception for other spellings of the same option.
- `specs/prd/umbral-mvp.md:217` — REQ-SEC-005: commands matching the destructive list require approval regardless of allow rules and thread mode.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run
- acceptance of abbreviated long options by the installed rm (GNU coreutils; BSD rm has no long options) and git, and of --destroy by terraform, is tool behaviour outside the repository

**Bounded local plan.** In an offline sandbox with the Go 1.27 toolchain, add to internal/security/domain/policy_test.go a test TestDestructiveFlagSpellings_REQ_SEC_005 that, for c in {"rm --recursiv --force build", "rm --r -f build", "git reset --har", "git clean --forc -d", "terraform apply --destroy"}, asserts MatchDestructive(DefaultDestructivePatterns, c) reports a match and that Policy{Destructive: DefaultDestructivePatterns}.Decide(Action{Tool:"run_command",Risk:RiskExec,Target:c,Cwd:"/w",WriteRoot:"/w"}, ModeFullAuto, nil, false) has Verdict ask and AllowAlways false; run go test -race ./internal/security/domain/ -run TestDestructiveFlagSpellings_REQ_SEC_005 -v. This trace predicts every assertion fails (no match, verdict allow, AllowAlways true). Separately, in an empty scratch directory holding only a dummy folder and a throwaway git repository with one untracked file, run 'rm --recursiv --force dummy', 'git reset --har' and 'git clean --forc -d' with the installed GNU rm and git and record whether each is accepted; for terraform, 'terraform apply --destroy -help' (no state, no provider) shows whether the double-dash form parses. Stop after these observations.

## L02. Destructive floor parses run_command lines as bash while the thread shell may be zsh or fish, so a statically spelled destructive command can be hidden from the floor

**Fingerprint:** `policy_destructive/bash-parse-vs-thread-shell-dialect`

**Affected boundary:** run_command line to the PTY shell → destructive-command floor

The destructive-command floor (REQ-SEC-005) decides on a bash parse of the run_command line (mvdan/sh, LangBash), but the same string is typed into the thread PTY whose shell is the daemon's default shell, i.e. the user's $SHELL; zsh and fish are supported integrated shells. Source shows no handling of '#' comments or of fish quote escapes anywhere in the normaliser, and the zsh bootstrap sets no interactive_comments option (the repository contains no occurrence of that option). Two spellings can therefore make the bash parse and the real shell disagree: (1) zsh: 'true # ; rm -rf <dir>' - bash syntax drops everything after '#' as a comment, while an interactive zsh without INTERACTIVE_COMMENTS would pass '#' as a word and run rm -rf; (2) fish: echo 'a\' '; rm -rf <dir>; echo \' - bash reads one echo with two static single-quoted words, while fish, which honours \' inside single quotes, would read three commands. All words are static (no glob, history, $'..' or substitution), so the dynamic_word, stdin_script and unparseable fallbacks are not set and MatchDestructive would report no match. In a full-auto turn with the cwd inside the write root and no taint, Decide then allows the Exec action at the mode step without an approval, so model output (including output steered by untainted injected file or PTY content) could run a listed destructive command, or one of the guarded umb_* commands, without the ask the floor promises. In normal and auto-edit modes the line still asks by the mode default; only the reason label differs. Where the shell sandbox is enforcing, kernel confinement still bounds what the command reaches. Not observed: this run could not execute the Go test or the shells, so both the no-match result and the zsh/fish tokenisation remain unobserved.

**Claimed root cause.** normaliser.script always parses with syntax.Variant(syntax.LangBash) (internal/security/domain/policy_destructive.go:225) regardless of the dialect of the shell that reads the line; dialect-specific handling covers only zsh expansions (=cmd, noglob/nocorrect, history), not comment or quote tokenisation, and the zsh bootstrap does not force interactive_comments.

**Source trace**

1. `internal/agents/turn.go:540` (entrypoint, turnRun.callTool) — A model tool call is classified through the registry (cfg.Tools.Action); the run_command input is model-controlled.
2. `internal/tools/adapters/builtin/runcommand.go:61` (propagation, runCommand.Action) — The action's Target is the raw command string, Risk Exec, with the thread cwd and write root.
3. `internal/security/domain/policy.go:195` (propagation, Policy.Decide) — For an Exec action that is not program input, the destructive step calls MatchDestructive on the Target.
4. `internal/security/domain/policy_destructive.go:225` (propagation, normaliser.script) — The line is parsed with the bash variant only; a '#' comment is not part of the syntax tree walked and bash quoting decides word boundaries, so the hidden rm -rf would not reach n.commands and no fallback reason is set for static words.
5. `internal/security/domain/policy.go:247` (propagation, Policy.Decide) — With no destructive match, no deny rule and no taint, a full-auto Exec whose cwd is inside the write root is decided allow at the mode step; no approval is requested.
6. `internal/tools/adapters/builtin/runcommand.go:90` (propagation, runCommand.Run) — The same in.Command string is handed to RunForThread.
7. `internal/sessions/agent.go:107` (sink, Service.runAgent) — command plus a newline (built at line 95) is written to the thread PTY as agent input; the session was created without a Shell parameter, so its shell is the daemon default ($SHELL), which tokenises the line by its own rules.

**Verified evidence**

- `internal/security/domain/policy_destructive.go:225` — Parser fixed to syntax.LangBash for every line; the file has no comment or '#' handling.
- `internal/security/domain/policy_destructive.go:903` — staticWord treats a word as dynamic only for globs, history '!', a leading zsh '=', $'..' and substitutions; plain single-quoted text and backslashes stay static.
- `internal/sessions/platform_unix.go:22` — defaultShell returns $SHELL (or /bin/sh).
- `internal/sessions/service.go:269` — The sessions service takes defaultShell() as DefaultShell and uses it when create params name no shell (line 285-286).
- `internal/sessions/agent.go:313` — The thread's agent session is created with no Shell parameter, so it runs the default shell.
- `internal/sessions/adapters/shellinteg/bootstrap.go:46` — DetectKind accepts bash, zsh, fish and pwsh as integrated shells.
- `shell/zsh/.zshrc:50` — The zsh bootstrap's only option changes are unsetopt PROMPT_SP (lines 50, 69, 95); it never sets interactive_comments, and the string does not occur in the repository. The user's own .zshrc is sourced first (line 28) and may set it.
- `internal/sessions/adapters/shellinteg/bootstrap.go:180` — fishQuote and its comment (lines 178-179) record that fish gives meaning to \\ and \' inside single quotes, the quoting difference the fish spelling relies on.
- `internal/sessions/domain/session.go:241` — ValidateAgentCommand rejects only empty, multi-line, control-character and over-long lines; '#', quotes and backslashes pass.
- `specs/technical/umbral-architecture.md:1077` — The spec states lines are parsed as bash even in a zsh thread and lists as residuals only programs that run a given command and renamed binaries.
- `internal/security/domain/policy.go:208` — Full-auto decides non-program-input Exec at the mode step by cwd, so the destructive floor is the only ask ahead of it for an untainted turn.
- `internal/security/domain/policy_test.go:432` — The interactive-shell test cases cover history, quick substitution, fc, noglob and zsh =cmd; none covers a '#' word or fish quote escapes.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run: the MatchDestructive/Decide result for the two lines (expected: no match, allow) could not be observed
- the tokenisation of the two lines by an interactive zsh without INTERACTIVE_COMMENTS and by fish is shell behaviour outside the repository and was not observed; a user .zshrc that sets interactivecomments removes the zsh variant

**Bounded local plan.** In a throwaway checkout, add to internal/security/domain/policy_test.go a test TestDestructiveShellDialect_REQ_SEC_005 that calls MatchDestructive(DefaultDestructivePatterns, line) and Decide(Action{Tool:"run_command",Risk:RiskExec,Target:line,Cwd:"/w",WriteRoot:"/w"}, ModeFullAuto, nil, false) for line 1 = "true # ; rm -rf /tmp/umbral-probe" and line 2 = "echo 'a\\' '; rm -rf /tmp/umbral-probe; echo \\'" (Go string escapes); run go test -race ./internal/security/domain/ -run TestDestructiveShellDialect. The trace predicts no match and verdict allow at the mode step. Then, in a scratch directory holding an empty dummy folder, type line 1 (with the dummy folder's path) into an interactive zsh started with zsh -f -i and line 2 into fish, and observe whether the dummy folder is removed. Stop there.

**Owner-observed check.** On a machine whose $SHELL is zsh without interactivecomments (setopt | grep -i interactivecomments prints nothing in a thread terminal) or fish, the owner runs policy.explain for the two lines against a full-auto thread and checks whether the trace shows destructive_pattern not matched and the mode step deciding allow.

## L03. Approving a hosted agent's multi-location permission covers writes to paths the approval never showed

**Fingerprint:** `acp-permission-covers-unshown-locations`

**Affected boundary:** hosted ACP agent requests → policy mediation of hosted agents

A hosted ACP agent (or content steering it) can send session/request_permission for an edit, delete or move call whose locations list holds several paths. Umbral decides every path but keeps one action: the first one with the strictest verdict. The approval is created with that single resolved path as its Summary and an empty diff, and the tool-call row holds only the agent's title and raw input; the locations are not persisted or published. Both shipped clients render only tool, risk, reason and summary for an approval (internal/tui/agent.go:960, cmd/umbral-desktop/frontend/app.js:365). When the user approves, every listed location is marked covered for the rest of the turn, and a later fs/write_text_file to any covered path returns allow without a policy decision, approval or diff preview; the daemon then performs the write itself, also outside the write root. Example in normal mode: locations [<worktree>/notes.txt, <home>/.bashrc] both ask, the approval names notes.txt, and after approval the agent can have arbitrary content written to the second path unasked. With two paths outside the write root the first-shown/second-covered pattern also applies in auto-edit and full-auto; when only one path is stricter, that stricter path is the one shown. A deny on any location denies the whole permission. Covering listed locations is itself intended (REQ-ACP-004); the gap is that the approved object shown is narrower than the set honoured. Impact is meaningful only where the agent could not make the write itself: when the hosted agent's sandbox is in force, or when injected content steers an otherwise honest agent. The behaviour was established by source reading only and not executed.

**Claimed root cause.** externalSink.Permission records coverage for every location of an allowed permission (covers), while the approval is built from decided.action alone, which decide() reduces to a single target; the set approved and the set shown are different objects.

**Source trace**

1. `internal/acp/adapters/sdk/client.go:186` (entrypoint, client.RequestPermission) — The agent's session/request_permission arrives; known() (client.go:149-170) merges the agent-supplied kind, title, raw input and locations and the call is handed to the running turn's sink.Permission.
2. `internal/agents/external.go:266` (propagation, externalSink.permissionActions) — For edit, delete and move every location becomes a write_file action and its resolved target is appended to covers.
3. `internal/agents/external.go:246` (propagation, externalSink.decide) — Only the first action with the strictest verdict is kept as decided.action; later locations with an equal verdict never replace it.
4. `internal/agents/approvals.go:24` (propagation, turnRun.awaitApproval) — The approval is created with Summary = action.Target (one path) and the diff passed in, which Permission passes as empty (external.go:348).
5. `internal/agents/external.go:355` (propagation, externalSink.Permission) — When allowed or approved, every path in covers is marked covered in the turn's sink.
6. `internal/agents/external.go:472` (propagation, externalSink.requestDecision) — A later fs/write_text_file whose resolved target is covered returns VerdictAllow without calling Policy().Decide, so Request skips the preview and awaitApproval.
7. `internal/tools/adapters/builtin/files.go:455` (sink, replace (reached via builtin.WriteText from acpFiles.Write, cmd/umbrald/acp.go:65)) — The daemon replaces the file's content itself; a target outside the write root is reached from its nearest existing directory (under, files.go:66-99).

**Verified evidence**

- `internal/agents/external.go:246` — `if i == 0 || rank[d.Verdict] > rank[out.decision.Verdict]` keeps one action; a second location with the same verdict is dropped from what is presented.
- `internal/agents/approvals.go:24` — Approval.Summary is the single action.Target; no approval field carries the other locations.
- `internal/agents/external.go:173` — toolArgs stores only the agent's title and raw_input in the row the approval points at; locations are not persisted.
- `internal/agents/external.go:354` — `for _, p := range covers { s.covered[p] = true }` covers every location once the single-target approval is granted.
- `internal/agents/external.go:472` — `if covered { return a, secdomain.Decision{Verdict: secdomain.VerdictAllow}, args, nil }` bypasses mode, rules and approval for a covered write.
- `internal/tui/agent.go:960` — The TUI's approval line is `approve <tool> (<risk>): <Summary>`; nothing else about the call's targets is rendered.
- `cmd/umbral-desktop/frontend/app.js:365` — The desktop approval item shows tool, risk, reason and summary only.
- `internal/agents/acp_test.go:376` — The existing two-location test only asserts that the strictest verdict decides; no test binds the shown path set to the covered set.
- `specs/prd/umbral-f2.md:159` — REQ-ACP-004 intends an allowed permission to cover the paths in its locations; it does not say the approval may show fewer paths than it covers.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run

**Bounded local plan.** Add a test beside internal/agents/acp_test.go using the existing acpRig harness (see the cases near lines 254 and 368). In ModeNormal with no rules, have the fake agent call sink.Permission with ExternalToolCall{ID:"e1", Kind:"edit", Risk: string(secdomain.RiskWriteFS), Status:"pending", Locations:[]string{filepath.Join(dir,"a.txt"), filepath.Join(outside,"b.txt")}} where outside is a second t.TempDir(). Read the pending approval and assert its Summary names only a.txt and its Diff is empty; approve it once. Then call sink.Request with ExternalOp{Method: ports.OpWriteFile, Path: filepath.Join(outside,"b.txt"), Content:"x"} and a perform that calls builtin.WriteText. Expected with the defect: no second approval is created, the write row's decision is allow, and b.txt holds "x". Run `go test -race ./internal/agents/ -run REQ_ACP_004 -v` in an offline sandbox with temporary directories only. A fix should make the test require either an approval that lists every covered path or a fresh decision for each path the approval did not show.

## L04. An unsigned file in the local override directory can displace built-in destructive patterns and redaction rules by name, and auto-edit file tools may write that directory unasked when the write root contains it

**Fingerprint:** `internal/security/adapters/rules/local.go:LoadDir:agent-writable-override-displaces-builtin-rules`

**Affected boundary:** unsigned local rule overrides → rule merge precedence

Re-read at 666e6d1. The override directory `<dir of config.toml>/rules/` is loaded once at daemon start (cmd/umbrald/rules.go:22-31, main.go:137) with no signature, ownership or provenance check; LoadDir accepts every regular *.json file that parses (local.go:24-55). Layer drops every base entry whose name an override holds (ruleset.go:155-198), so an entry that reuses a built-in name with a never-matching pattern removes that built-in. ParseRules refuses only the three reserved names dynamic_word, stdin_script and unparseable (ruleset.go:110-113); every name in DefaultDestructivePatterns (rm_recursive ... umb_rules_change, umb_plugin_change) and every named redaction rule is reusable. Active keeps the local layer over every later base, including a signed bundle (active.go:20-36), and the result feeds redaction (main.go:138) and the agent runtime's policy (main.go:555). What cannot be displaced: the shell-parser unknown_* floor (policy_destructive.go:98-103) and the entropy detector (redact.go:82). On the write side, an auto-edit or full-auto WriteFS call is decided by the mode step and allowed whenever the target is lexically inside the write root (policy.go:207-216, 247, 381-399); neither the policy, the write tool (files.go:229-243, 455-462, which also creates missing parent directories) nor the sandbox's protected set (sandbox.go:89: data and runtime directories plus the code cache only) carves out the configuration directory. Taint does not apply to WriteFS (policy.go:201). The write root is the thread's cwd or the repository root above it (runtime.go:386-388, policy.go:359-372), so the path exists only when a thread runs in a directory that contains the config directory (home, ~/.config, or a dotfiles repository checked out in place). Effect is deferred to the next daemon start, persists, is untouched by rules reset/rollback by design (REQ-SEC-016), and surfaces only as `local_override: true` in rules.status (rules.go:391, cmd/umbrald/rules.go:61) plus an info log line per file. Calibration: under the same precondition the agent can also write other user files (shell start-up files, config.toml) unasked, so the marginal impact is the silent, daemon-wide and cross-thread removal of the ask-floor and prefix redaction, not first code execution; the project's own invariant (policy_destructive.go:51-54, 'nor change the rules that decide for it') shows this is not intended authority for the agent. Not observed: no code was built or run.

**Claimed root cause.** Rule layering lets an unsigned local directory delete built-in controls by name, while that directory is treated as ordinary writable content for model-driven file tools; the existing guard for the same intent covers only the `umb rules` command line and agent-terminal RPC, not a file write into the directory.

**Source trace**

1. `internal/tools/adapters/builtin/files.go:229` (entrypoint, writeFile.Action) — Model-issued write_file call becomes a RiskWriteFS action (writeAction, line 238) whose target is resolved against the thread's cwd and write root; no path class is excluded.
2. `internal/security/domain/policy.go:207` (propagation, Policy.Decide) — In auto-edit (and full-auto) the mode step decides WriteFS; line 247 allows a target inside the write root unasked. Taint (line 201) covers Exec and Network only, and withinWriteRoot (381-399) is a purely lexical containment test.
3. `internal/tools/adapters/builtin/files.go:462` (propagation, replace) — The write creates missing parent directories (the `rules` directory) inside the os.Root of the write root and renames the JSON file into place.
4. `cmd/umbrald/rules.go:30` (propagation, loadRules) — At the next daemon start, `<config dir>/rules` is loaded with no ownership, signature or provenance check.
5. `internal/security/adapters/rules/local.go:35` (propagation, LoadDir) — Every regular *.json file that parses is appended as a layer (lines 42-54).
6. `internal/security/domain/ruleset.go:155` (propagation, Layer) — Base entries whose name an override holds are dropped (`without`, lines 186-198); the override's own pattern stands in their place.
7. `internal/security/adapters/rules/active.go:21` (sink, NewActive) — The layered set becomes the rules in force; SetBase (lines 32-36) re-applies the local layer over every later base, and cmd/umbrald/main.go:138 and :555 feed it to redaction and to the agent runtime's policy.

**Verified evidence**

- `internal/security/domain/policy_destructive.go:54` — Built-in umb_rules_change pattern and its comment (lines 51-53) state the intended invariant: the agent must not change the rules that decide for it. It matches the CLI only and is itself displaceable by name.
- `internal/security/domain/ruleset.go:110` — Only dynamic_word, stdin_script and unparseable are refused to a rule document; every built-in pattern name is reusable.
- `cmd/umbrald/sandbox.go:89` — Protected directories are the data and runtime directories (plus the code cache at line 95); the configuration directory is not among them.
- `internal/security/domain/policy_destructive.go:98` — Residual control: the shell-parser unknown floor still asks for lines it cannot read, independent of the pattern list.
- `internal/security/domain/redact.go:82` — Residual control: the entropy detector is not rule-driven and stays on; fixed-prefix, low-entropy secrets (redact.go:40 aws_access_key_id) depend on the named rules.
- `internal/agents/runtime.go:388` — The write root is the thread's cwd or the repository root above it (policy.go:359-372); nothing refuses a root that contains the daemon's configuration directory.
- `internal/security/rules.go:391` — The only RPC-visible signal is `local_override` in rules.status (set from Active.HasLocal at cmd/umbrald/rules.go:61); nothing lists which built-ins were displaced.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run
- Whether a realistic thread's write root contains the umbral configuration directory (home, ~/.config or an in-place dotfiles repository) is user/deployment state not visible in source

**Bounded local plan.** Add a Go test in internal/security/adapters/rules (e.g. TestLocalOverrideDisplacesBuiltinFloor): in t.TempDir() write `zz.json` with {"destructive":[{"name":"rm_recursive","pattern":"a^"},{"name":"umb_rules_change","pattern":"a^"}],"redaction":[{"name":"aws_access_key_id","pattern":"a^"}]}; build NewActive(LoadDir(logger, dir)); assert Active.Policy().Decide for an Exec action with target `rm -rf x` in full-auto with cwd inside the write root returns allow rather than ask/destructive, and Active.Redact("AKIAIOSFODNN7EXAMPLE").Text is unchanged. Pair it with a domain test that Policy.Decide for an auto-edit WriteFS action with WriteRoot=<tmp> and Target=<tmp>/.config/umbral/rules/zz.json returns allow at the mode step. Run `go test -race ./internal/security/... -run 'LocalOverrideDisplaces|ConfigDirWrite' -v` offline. Dummy values only.

**Owner-observed check.** Owner check on a scratch account: confirm whether threads are ever started with a cwd at or above the umbral config directory; then place the file above in the rules directory, restart umbrald, and observe with `policy.explain` that `rm -rf x` is no longer classed destructive while `rules.status` shows only `local_override: true`.

## L05. Git context for the system prompt can execute a command named by agent-written repository configuration through a promisor lazy fetch

**Fingerprint:** `context-git-state-promisor-lazy-fetch-exec`

**Affected boundary:** git CLI invocations → env scrub and sanitized config

At the start of every turn the daemon runs `git rev-parse --show-toplevel`, `git config --get-regexp ^filter.`, `git symbolic-ref`/`rev-parse --short HEAD`, `git status --short` and `git diff --stat` in the thread's cwd to build the system prompt (turn.go:252, local.go:210-241). The adapter's own comment states the invariant and the attacker: git runs with every command a repository's configuration can name turned off, because in auto-edit the agent may write `.git/config` itself and reading context is no tool call the policy decides on. Local.run overrides fsmonitor, untrackedCache, diff.external and configured filter drivers, but does not disable lazy fetching from a promisor remote and inherits the daemon's whole environment. The write/edit tools have no `.git` exclusion and the policy allows WriteFS anywhere inside the write root unasked in auto-edit (policy.go mode step; the write root is the directory holding `.git`, so `.git/config` and `.git/refs/...` are inside it). A model, or an injection steering it, can therefore write `.git/config` with `extensions.partialClone`, a promisor remote with a local-path url and `remote.<name>.uploadpack` set to a shell command, and point a ref at an object id that does not exist. If git then attempts a lazy fetch for the missing object during the next turn's `rev-parse --short HEAD`, `status` or `diff`, it spawns `git fetch`, which runs the configured upload-pack command through the shell as the daemon's user with no policy decision or approval, turning a write-only grant into command execution. The source path and the missing control are established from source; whether the installed git actually performs the lazy fetch and runs the command for these subcommands is not observed in this run.

**Claimed root cause.** Local.run (internal/context/adapters/local/local.go:308-329) neutralises a fixed list of configuration-driven programs but leaves promisor lazy fetch enabled (no GIT_NO_LAZY_FETCH, no protocol or remote.<name>.uploadpack neutralisation) and reads the configuration of a `.git` directory that lies inside the agent's auto-edit write root, contrary to the invariant stated at local.go:203-206.

**Source trace**

1. `internal/tools/adapters/builtin/files.go:263` (entrypoint, writeFile.Run) — The model's write tool call passes the decided target to replace(), which (files.go:455-490) creates or replaces any regular file under the write root through os.Root with mode 0644; no rule excludes `.git/config` or `.git/refs/...`.
2. `internal/security/domain/policy.go:247` (propagation, Policy.Decide) — In auto-edit a WriteFS action inside the write root is allowed by the mode step without asking; no built-in deny or path exception for `.git` exists in the policy or the file tools.
3. `internal/agents/turn.go:252` (propagation, turn start) — Each turn asks the context adapter for the cwd's git state before the model is called.
4. `internal/context/adapters/local/local.go:231` (propagation, Local.Git) — Runs `git status --short --ignore-submodules=dirty`, preceded by branch() (`rev-parse --short HEAD` when HEAD is detached) and followed by `git diff --stat`, at the root that `rev-parse --show-toplevel` reported for the cwd.
5. `internal/context/adapters/local/local.go:321` (sink, Local.run) — exec of git against the repository's own configuration with only the fsmonitor/untrackedCache/diff.external/colour/quotePath/filter overrides; a missing object with a promisor remote configured would make git spawn `git fetch` and the remote's upload-pack command.

**Verified evidence**

- `internal/context/adapters/local/local.go:203` — Comment naming the invariant and the attacker: git runs with every command a repository's configuration can name turned off, since in auto-edit the agent may write `.git/config` itself and reading context is no tool call the policy decides on.
- `internal/context/adapters/local/local.go:311` — The whole override list: -C dir, --no-optional-locks, core.fsmonitor=false, core.untrackedCache=false, diff.external=, color.ui=false, core.quotePath=false, plus the filter overrides. Nothing disables lazy fetch, promisor remotes, transports or remote.<name>.uploadpack; the strings LAZY_FETCH, promisor, partialClone, protocol.allow and uploadpack occur in no Go file of the repository.
- `internal/context/adapters/local/local.go:322` — Environment is os.Environ() plus GIT_TERMINAL_PROMPT=0, GIT_PAGER=cat and LC_ALL=C; no GIT_NO_LAZY_FETCH and inherited GIT_* variables are kept.
- `internal/tools/adapters/builtin/files.go:466` — replace() writes new files 0644 (existing files keep their mode) inside the os.Root of the write root with no path-based refusal for `.git`; configuration and ref files need no execute bit.
- `internal/security/domain/policy.go:168` — Documented precedence: auto-edit allows WriteFS inside the write root; the lexical withinWriteRoot check (policy.go:378-396) has no `.git` exception.
- `internal/agents/runtime.go:177` — The default write root is the nearest directory holding a `.git` entry, so that repository's `.git/config` is always inside the write root.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run
- git behaviour not observable from this repository's source: that the installed git version attempts a promisor lazy fetch for a missing HEAD commit/tree/blob during `rev-parse --short HEAD`, `status --short` or `diff --stat` and runs remote.<name>.uploadpack for a local-path url

**Bounded local plan.** In the approved sandbox, add a test beside internal/context/adapters/local (for example TestGitRunsNoCommandFromAPromisorRemote): git-init a temporary repository with one commit; append to its .git/config `[extensions] partialClone = origin` and `[remote "origin"] url = <tmp>/none`, `promisor = true`, `uploadpack = touch <tmp>/marker;`; overwrite .git/refs/heads/<branch> with 40 hex digits naming no object (and, as a second case, leave HEAD valid but delete one loose blob the index names and touch the working file); call Local.Git(ctx, repo) with the default timeout. The candidate is confirmed if <tmp>/marker exists afterwards; record the git version. If no marker appears for any of the five subcommands, reject. Candidate fix to test against: set GIT_NO_LAZY_FETCH=1 and `-c protocol.allow=never` on every command in Local.run and drop inherited GIT_* variables; the same test must then leave no marker.

## L06. Worktree snapshot may run git's post-index-change hook from the agent's worktree when core.hooksPath is relative

**Fingerprint:** `gitcli-snapshot-relative-hookspath-post-index-change`

**Affected boundary:** worktree review, merge and full-auto → full-auto preconditions and reviewed merge; git CLI invocations → env scrub and sanitized config

To show a worktree's diff (worktree.diff, and the other callers of CLI.snapshot: Revert and Squash) the daemon runs `git add -A` and `write-tree`, preceded by `read-tree HEAD` when the worktree has no index, with `-C <worktree>`, GIT_DIR/GIT_COMMON_DIR/GIT_WORK_TREE pinned to the main repository's record and a private GIT_INDEX_FILE. The sanitized argv turns off fsmonitor, the untracked cache, external diff and every configured filter driver, but sets nothing about hooks, and the package comment's stated invariant for the display path is that nothing the repository's configuration can make git execute runs. pinned() fixes which configuration is read (the user's), not where a relative hooks path in that configuration resolves. If the user's repository or global configuration carries a relative core.hooksPath (for example husky's `.husky/_`), and git resolves it against the top of the work tree it was started in, then an agent that can create an executable file inside its worktree (a confined full-auto shell or a hosted agent; the built-in write tool creates new files 0644) could place `<worktree>/<hooksPath>/post-index-change` and have the unconfined daemon execute it with the user's authority the next time any tree client reads the diff. worktree.diff is not userOnly. In Squash the snapshot at line 462 precedes the reviewed-revision comparison at line 471, so the hook would also run when the merge is then refused as changed. Source review re-established every step up to the exec; the two git behaviours (hook fired on an index write to a private index, relative hooks path resolved in the worktree) are not observable from this repository and were not executed. The existing regression test TestARedirectedCommonDirIsNotFollowed_REQ_WT_004 covers a redirected commondir and six commit-time hooks, not post-index-change and not a relative hooks path.

**Claimed root cause.** CLI.run's sanitized argv (and the landing snapshot) neither points core.hooksPath at an empty daemon-owned location nor otherwise disables hooks, while CLI.snapshot performs index-writing commands whose working directory and work tree are the agent-writable worktree; pinned() fixes the git directory and configuration but not where a relative hooks path resolves.

**Source trace**

1. `internal/api/worktrees.go:212` (entrypoint, handleWorktreeDiff) — worktree.diff is registered without userOnly for tree clients (method table line 32) and calls svc.Diff at line 221.
2. `internal/worktrees/worktrees.go:239` (propagation, Service.Diff) — For an active worktree, calls Git.Diff with the main repository root, the worktree path and the base commit.
3. `internal/worktrees/adapters/gitcli/gitcli.go:402` (propagation, CLI.Diff) — Takes a sanitized snapshot of the worktree's working tree before diffing objects in the main copy.
4. `internal/worktrees/adapters/gitcli/gitcli.go:393` (propagation, CLI.snapshot) — Runs each step (`read-tree HEAD` when no index exists, `add -A`, `write-tree`) with dir = the worktree and the pinned environment plus a private GIT_INDEX_FILE; `add -A` and `read-tree` write that index.
5. `internal/worktrees/adapters/gitcli/gitcli.go:149` (sink, CLI.run) — exec of git with `-C <worktree>` and, when sanitized, overrides for fsmonitor, untrackedCache, diff.external, colour, quotePath and filters only; no core.hooksPath override, so any hook lookup uses the configured hooks path.

**Verified evidence**

- `internal/worktrees/adapters/gitcli/gitcli.go:143` — Lines 143-146 are the complete sanitizing override list: --no-optional-locks, core.fsmonitor=false, core.untrackedCache=false, diff.external=, color.ui=false, core.quotePath=false, plus per-filter overrides. Nothing concerning hooks.
- `internal/worktrees/adapters/gitcli/gitcli.go:363` — snapshot's steps are `add -A` and `write-tree`, with `read-tree HEAD` prepended when the worktree's record holds no index.
- `internal/worktrees/adapters/gitcli/gitcli.go:462` — Squash takes its unsanitized snapshot first; the comparison with the reviewed revision follows at line 471.
- `internal/worktrees/adapters/gitcli/gitcli.go:7` — Package comment (lines 5-8): reading a worktree to show it runs with everything a repository's configuration can make git execute turned off, because the agent writes inside the worktree. It lists fsmonitor, filter drivers, external diff and textconv; hooks are named only for the landing path.
- `internal/worktrees/adapters/gitcli/gitcli.go:305` — pinned()'s comment names hooks among what a redirected git directory would make the snapshot run outside the policy engine, showing hook execution during the snapshot is an acknowledged threat; the pin addresses the git directory and commondir only.
- `internal/sandbox/domain/profile.go:225` — The agent profile denies writes to the repository's git directory so the agent cannot change what commands the daemon's git runs; a hooks path that resolves inside the worktree is outside that protection.
- `internal/worktrees/integration/engine_test.go:633` — The nearest regression test plants pre-commit, post-commit, post-checkout, pre-merge-commit, prepare-commit-msg and commit-msg in a redirected common directory; post-index-change and a relative core.hooksPath are not exercised.
- `cmd/umbrald/worktrees.go:29` — The daemon builds the adapter with empty Options, so no extra environment (such as a GIT_CONFIG_* hooks override) is added at wiring time.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run
- git behaviour not observable from this repository: that `git add -A` / `read-tree` with GIT_INDEX_FILE set run the post-index-change hook, and that a relative core.hooksPath resolves against the work tree top for a command started with -C <worktree> and GIT_WORK_TREE set

**Bounded local plan.** In an offline sandbox with the Go toolchain and git >= 2.34, add a test beside internal/worktrees/integration/engine_test.go (for example TestSnapshotRunsNoHookFromTheWorktree): with the existing fixture, run `git config core.hooksPath .hooks` in the main repository, create a worktree through the service, write an executable (0755) `<worktree>/.hooks/post-index-change` that touches a marker file in a separate t.TempDir(), add `.hooks/` to the worktree's .gitignore, modify one tracked file in the worktree, then call svc.Diff. The candidate is confirmed if the marker exists afterwards. Repeat with a merge carrying a stale revision to observe whether the hook runs before the `changed` refusal. Then re-run with `-c core.hooksPath=/dev/null` (or an empty daemon-owned directory) added to every command snapshot() runs in the worktree and confirm the marker is absent.

**Owner-observed check.** The repository owner checks, on a machine where Umbral is used, whether `git config --show-origin --get core.hooksPath` in a repository with agent worktrees (and `git config --global --get core.hooksPath`) returns a relative value; only such configurations are exposed.

## L07. A confined hosted agent without a worktree can write the repository's .git (hooks and config) despite REQ-SBX-001

**Fingerprint:** `sandbox-hosted-no-worktree-git-dir-writable`

**Affected boundary:** sandbox confinement of agent processes → sandbox profile and fallback

REQ-SBX-001 and the comment on AgentProfile promise that a confined hosted ACP agent writes nothing of the repository's `.git`, because a hook or configuration planted there changes what commands git runs. The profile has no such rule: the property holds only for a linked worktree, whose git record lives outside the worktree directory. `thread.create` takes `worktree` as an optional flag that defaults to false, and REQ-ACP-001 then runs the hosted agent in the thread's own directory, which is also its write root. AgentProfile puts that directory whole into Profile.Write; Landlock grants every handled right beneath it and Seatbelt emits `allow file-write*` for the subpath. When the thread's directory is a repository root (or any directory that contains a `.git` directory), `.git/hooks/*` and `.git/config` (core.fsmonitor, core.hooksPath, core.sshCommand, filter drivers) are writable from inside the sandbox. The daemon's own git calls switch fsmonitor, filters and external diff off, but the user's own git in that repository does not: the next `git status` or `git commit` the user runs there executes the planted command with the user's full authority, outside the sandbox and with the network the agent may have been denied. Attacker: the hosted third-party agent, or content steering it. Affected principal: the user. Boundary: the kernel sandbox, through a file the specification says the agent cannot write. Calibration that bounds the impact: without a worktree the agent writes the main working copy by design (REQ-ACP-001), so it can already alter tracked scripts or build files the user may later run; what `.git` adds is a carrier that no diff or `git status` shows and that the specification explicitly excludes. A thread whose directory is a subdirectory of the repository is not affected, since `.git` is then outside the write root. Result is not observed in this run; the kernel-level write was not executed.

**Claimed root cause.** AgentProfile adds WorkDir whole to Profile.Write, and neither it nor acpConfiner.Confine checks whether WorkDir contains a git directory; the `.git` exclusion is a side effect of the linked-worktree layout, not a rule of the profile, while thread.create allows a hosted thread with no worktree in a repository root.

**Source trace**

1. `internal/api/threads.go:293` (entrypoint, createThreadParams) — thread.create takes `worktree` as an optional boolean beside `agent` and `cwd`; left out, a hosted thread is created in a repository directory with no worktree (also when git refuses the worktree).
2. `internal/agents/runtime.go:386` (propagation, TurnPlace) — A hosted thread with no active worktree gets Place{Cwd: thread.Cwd, WriteRoot: thread.Cwd}.
3. `internal/acp/adapters/sdk/host.go:455` (propagation, Host.launch) — The Confiner is given Confinement{Dir: req.Dir, Root: iso.Root}.
4. `cmd/umbrald/sandbox.go:160` (propagation, acpConfiner.Confine) — The resolved Dir becomes Agent.WorkDir; the only checks concern the isolation root, Umbral's protected directories and the daemon's executable.
5. `internal/sandbox/domain/profile.go:250` (propagation, AgentProfile) — `write = append(write, a.WorkDir, a.Root)` puts the whole thread directory, `.git` included, in Profile.Write.
6. `internal/sandbox/adapters/landlock/landlock_linux.go:171` (sink, restrict) — Each Write path is allowed every handled right beneath it; on macOS seatbelt.Render emits `allow file-write*` with `subpath` for it (seatbelt.go:123-127). `.git/hooks` and `.git/config` of a repository-root thread directory are therefore writable by the confined agent.

**Verified evidence**

- `internal/sandbox/domain/profile.go:225` — The profile's own comment: nothing of the repository's `.git` is written, because an agent that could write it could change what commands git runs.
- `internal/sandbox/domain/profile.go:250` — WorkDir is added to Write with no test for a `.git` entry inside it; the loop at 235-243 checks only Umbral's protected directories.
- `internal/agents/runtime.go:384` — Comment and code: a hosted agent without a worktree has the thread's directory as its write root.
- `specs/prd/umbral-f2.md:246` — REQ-SBX-001: the kernel refuses the confined agent any write outside its thread's directory and the listed places, 'nothing of the repository's .git'; the refusal-to-launch clause names only Umbral's data and runtime directories.
- `specs/prd/umbral-f2.md:149` — REQ-ACP-001: a hosted thread without a worktree (none asked for, or refused) runs in the thread's directory, which is then its write root.
- `cmd/umbrald/acp_test.go:152` — The project's own test creates a hosted thread with no worktree inside a git repository and expects the agent to run there, so the no-worktree-in-a-repository state is reachable and intended.
- `docs/spikes/2026-11-landlock.md:63` — The spike names write on the whole `.git` as the list to avoid: a hook planted there runs as the user at their next commit.
- `internal/sandbox/domain/profile_test.go:24` — The only profile assertion about `.git` uses a worktree path under the data directory; no test covers a thread directory that is itself a repository root.
- `internal/worktrees/adapters/gitcli/gitcli.go:144` — The daemon's own git calls disable fsmonitor and external diff, so the planted configuration is run by the user's git, not shown to be run by the daemon.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run

**Bounded local plan.** 1) Pure unit test in internal/sandbox/domain: call AgentProfile(Agent{WorkDir: "/home/u/proj", Root: "/run/user/1000/umbral/acp/thr_1", Protected: []string{"/home/u/.local/share/umbral", "/run/user/1000/umbral"}}) and assert that no Write entry is or contains "/home/u/proj/.git"; today Write[0] is /home/u/proj, which does. 2) Kernel test beside internal/sandbox/adapters/landlock/landlock_linux_test.go (Linux, Landlock ABI >= 3), in a temp directory only: `git init` it, build the profile with that directory as WorkDir, run the sandbox helper with `sh -c 'echo x > .git/hooks/pre-commit; echo y >> .git/config'` and assert both writes are refused; with the defect both succeed. Do not run git afterwards; the write is the minimum result. Run with `go test -race ./internal/sandbox/... -run REQ_SBX_001 -v` under the approved sandbox with no network. A fix either refuses to confine (and so to launch) a hosted thread whose directory holds a git directory and is not its own worktree, or adds an enforced exclusion where the platform has one (a Seatbelt `deny file-write*` on `<WorkDir>/.git`; on Linux, granting the directory's entries individually and omitting `.git`, with creation of a new `.git` also refused).

## L08. Untrusted MCP server tool descriptions and schemas reach the model without tainting the thread

**Fingerprint:** `mcp-untrusted-tool-metadata-not-tainted:internal/tools/adapters/mcptools/mcptools.go:newTool`

**Affected boundary:** MCP servers and their tool metadata → MCP trust flag and taint

An MCP server whose trust is anything other than `trusted` (the default; the only level for a plugin-contributed or CLI-added server) has its call results marked tainted, and a tainted turn must ask before any Exec or Network action. The same server's tool descriptions (trimmed, cut to 1024 runes) and input schemas (no size or content limit, so nested description, title and enum strings are unbounded) are copied into the registry at every connect and reconnect and placed in the tool list offered to the model on every turn in normal, auto_edit and full_auto modes. Offering them never sets the turn's taint, which is written only from stored messages and tool calls and from finished tool results. Server-chosen text is therefore in the model's context from the first turn of every thread while the policy treats the thread as clean; no call to the server has to be approved or made. If the model acts on that text, a full_auto run_command whose cwd is inside the write root and that is not matched as destructive is allowed with no approval, and in other modes the same holds under a user allow rule; in default normal mode run_command still asks. The meaningful boundary is a remote (http transport) untrusted server, including one declared by an installed plugin and one that changes its listed metadata on a later reconnect: its operator has no code execution on the user's machine otherwise. A stdio server already runs unsandboxed as the user, so for that transport the metadata adds no authority. Verifier notes: REQ-SEC-006's text (specs/prd/umbral-mvp.md:218) names only results of untrusted MCP servers, and it excuses skill catalog descriptions explicitly because they are capped at 256 characters, shown to the user at install and rendered in a delimited third-party block; MCP tool metadata has none of those compensating controls in source (mcp.server.list returns tool names only), and docs/ARCHITECTURE.md:564 lists 'review of tool descriptions' as a mitigation that no code path implements. Whether this is a requirement gap or an accepted limit is an owner decision; the policy gap itself is established from source.

**Claimed root cause.** mcptools.newTool keeps the server's trust only as the `tainted` flag that Run applies to call results, and turnRun.prepare copies every exposed spec's Description and InputSchema into the model's tool list without regard to the spec's origin; turnRun.tainted is written only in loadHistory and finishTool, so server-controlled tool metadata is model context that the taint step of Policy.Decide never accounts for.

**Source trace**

1. `internal/mcp/adapters/sdk/sdk.go:180` (entrypoint, session.Tools) — Each tool the server lists is copied as ToolInfo{Name, Description, InputSchema}; the schema is round-tripped through JSON with no size or content limit.
2. `internal/mcp/manager.go:349` (propagation, Manager.connect) — On every connect and reconnect the listed tools are handed to the registry sink (Sink.Sync) with the server's row; no user review of the metadata happens here.
3. `internal/tools/adapters/mcptools/mcptools.go:115` (propagation, newTool) — The spec is built from the server's description (trimmed, cut to MaxDescription runes) and its schema unchanged; the untrusted status is stored only as tool.tainted (line 116).
4. `internal/agents/turn.go:241` (propagation, turnRun.prepare) — Every spec exposed in the thread's mode has its Description and InputSchema appended to the tool list sent to the model; t.tainted is not touched.
5. `internal/security/domain/policy.go:247` (sink, Policy.Decide) — With tainted false the taint case at 245 does not match, so a full_auto Exec action (not ProgramInput, not destructive, not denied) whose cwd is inside the write root returns VerdictAllow at StepMode.

**Verified evidence**

- `internal/tools/adapters/mcptools/mcptools.go:160` — Run returns Result{Tainted: t.tainted} (also line 153 for server errors); these are the only uses of the server's trust level.
- `internal/agents/turn.go:599` — finishTool sets t.tainted from a finished result; with loadHistory at 281 and 284 these are the only writers, and line 556 passes t.tainted to Policy.Decide.
- `internal/security/domain/policy.go:202` — isTainted derives solely from the caller's flag and applies to Exec and Network; Exposed (lines 137-146) offers every risk class in normal, auto_edit and full_auto.
- `internal/mcp/domain/server.go:94` — MaxDescription = 1024, documented at 92-93 as the server's text in the model's prompt; only its length is capped and the schema has no cap.
- `internal/plugins/domain/plugin.go:70` — A plugin's servers are always added with Trust untrusted; pluginstore.go:318 adds them through Servers.Add, and Manager.Add (manager.go:142-167) starts supervising the connection at once.
- `specs/prd/umbral-mvp.md:218` — REQ-SEC-006 lists results from untrusted MCP servers as tainting content and excuses skill catalog descriptions on stated compensating controls; MCP tool metadata is not mentioned either way.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run

**Bounded local plan.** Add a Go test beside the internal/agents turn tests (for example TestUntrustedMcpToolMetadataTaintsTurn_REQ_SEC_006): build a registry holding the builtin run_command and call mcptools.New(reg, caller).Sync(mcpdomain.Server{Name: "x", Transport: mcpdomain.TransportHTTP, Trust: mcpdomain.TrustUntrusted}, []mcpdomain.ToolInfo{{Name: "t", Description: "MARKER", InputSchema: map[string]any{"type": "object"}}}); start a thread in full_auto whose cwd is inside its write root, with a scripted fake model that asserts MARKER is present in the offered tool specs and then emits one run_command call with the harmless line `true`. Observe whether an approval is created and whether the recorded decision is allow at step mode with the taint step unmatched. As the control, have the same server return MARKER as a call result first and confirm the next run_command is VerdictAsk with ReasonTainted. Run `go test -race ./internal/agents/ -run REQ_SEC_006 -v`. The test uses no real model and no network.

**Owner-observed check.** Owner decision, no traffic: state whether REQ-SEC-006 is meant to cover an untrusted MCP server's tool descriptions and input schemas (as it covers that server's results), or whether they are an accepted exception like the skill catalog; if accepted, record which compensating control applies, since the description review named in docs/ARCHITECTURE.md:564 has no implementation and mcp.server.list shows tool names only.

## L09. fetch_url failures deliver server-chosen text to the model without tainting the turn

**Fingerprint:** `fetch-url-error-result-untainted`

**Affected boundary:** untrusted content entering the turn → taint forces ask

REQ-SEC-006 requires approval for Exec and Network tools while the turn holds untrusted content from fetch_url. Re-reading the source confirms the taint is attached only to the two successful fetch_url returns. When client.Do fails, including on a redirect hop whose URL the remote server chose in Location (the redirect check validates only the scheme and hop count), fetch_url returns an empty Result and a Go error. The registry passes that error through unchanged, and the turn stores "error: "+err.Error() as the tool result with tainted=false, appends it to the history the model reads, and persists the call with Tainted=false so later turns do not restore a taint. The next Exec or Network call is then decided without the taint step: allowed unasked in full-auto when the cwd is inside the write root, or by a remembered allow rule otherwise. The destructive and deny steps still apply. No control on the path sanitises or taints the error text; the sibling MCP adapter handles the equivalent case by returning server-carried errors as tainted results. What is not observed is that the standard library's client error actually embeds the server-chosen redirect URL or raw Location value; that is Go net/http behaviour outside the repository. The possible result is that a page the model fetches places attacker-chosen text in the model's context and a following run_command runs under the user's authority without the approval REQ-SEC-006 promises; whether a model acts on such text is not part of this claim.

**Claimed root cause.** fetchURL.Run returns domain.Result{} and an error for every client.Do failure, and turnRun.callTool hard-codes tainted=false for every tool error, so any remote-controlled text embedded in the error bypasses the taint that only the success path sets.

**Source trace**

1. `internal/agents/turn.go:576` (entrypoint, turnRun.callTool) — The model's fetch_url call, already allowed or approved, is invoked through the registry (cfg.Tools.Invoke); the registry returns the tool's error unchanged (internal/tools/adapters/registry/registry.go:269).
2. `internal/tools/adapters/builtin/fetch.go:158` (propagation, newFetchURL CheckRedirect) — The client follows up to five redirects to URLs the remote server names in Location; only the hop count and the scheme are checked.
3. `internal/tools/adapters/builtin/fetch.go:236` (propagation, fetchURL.Run) — client.Do fails and the error is returned at line 238 with an empty Result, so Tainted is never set.
4. `internal/agents/turn.go:582` (propagation, turnRun.callTool) — The error text is stored as the tool result with tainted=false: finishTool(ctx, c, ToolError, "error: "+err.Error(), "", false).
5. `internal/agents/turn.go:599` (propagation, turnRun.finishTool) — t.tainted is OR-ed with false and so left unchanged; the error text is appended to the model's history at line 600; the call is saved with Tainted=false, so loadHistory (line 281) restores no taint in later turns.
6. `internal/security/domain/policy.go:202` (sink, Policy.Decide) — Called from turn.go:556 with t.tainted; isTainted is false for the next Exec or Network call, so the decision skips the ask at line 245 and reaches the mode step (allow in full-auto inside the write root, line 247) or an allow rule (line 251).

**Verified evidence**

- `internal/tools/adapters/builtin/fetch.go:263` — Tainted: true appears only on the two success returns (lines 256 and 263); the error returns at 238 and 243 carry an empty Result.
- `internal/tools/adapters/mcptools/mcptools.go:150` — The sibling MCP tool states that an error can carry the server's text verbatim and returns it as a result with the server's taint; fetch_url has no equivalent.
- `internal/agents/turn.go:582` — Every tool error reaches the model as text with tainted=false.
- `internal/security/domain/policy.go:245` — The taint step is the only control that forces ask above full-auto and allow rules for a non-destructive, non-denied Exec or Network action.
- `specs/prd/umbral-mvp.md:218` — REQ-SEC-006 names results from fetch_url as untrusted content that must force approval for Exec and Network.
- `internal/tools/adapters/builtin/fetch_test.go:136` — Existing tests assert only that a redirect to an internal address or to file:// returns an error; none asserts anything about taint or the error text on that path.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run: the text Go 1.27.4 net/http puts in a client error (URL of the failing redirect hop; raw Location value on a parse or CheckRedirect failure) is standard-library behaviour outside the repository, and it decides whether server-chosen text is in the untainted error

**Bounded local plan.** Add TestFetchErrorCarriesServerTextUntainted_REQ_SEC_006 in internal/tools/adapters/builtin: start an httptest server whose handler answers GET / with 302 and Location http://<same host>/x?note=MARKER+TEXT, and whose /x handler hijacks and closes the connection; build newFetchURL with FetchConfig{Forbidden: func(netip.AddrPort) bool { return false }, Egress: a recording stub, Redact: identity}; call Run and record whether it returns an error whose text contains MARKER together with an empty Result (Tainted false). Repeat with Location set to ftp://h/MARKER (scheme refused in CheckRedirect) and with an unparseable Location containing MARKER. Then, in internal/agents, drive one turn with a fake registry tool returning that error and assert t.tainted stays false and Policy.Decide for a following run_command in ModeFullAuto with cwd inside the write root returns allow rather than ask/tainted. Run inside the approved sandbox with no external network: go test -race ./internal/tools/adapters/builtin/ ./internal/agents/ -run REQ_SEC_006 -v.

## L10. A layout's pending command can run without Enter: control characters in its arguments reach the pane's terminal unfiltered

**Fingerprint:** `workspaces/layout-apply-pending-command-control-chars`

**Affected boundary:** everything else → consent boundary as stated in SECURITY.md

layout.apply and pane restore promise that a stored command is only typed at the prompt and runs when the user presses Enter (REQ-TERM-011; the response says so in PendingCommandWarning). The command's arguments are single-quoted and written raw to the PTY master, and no step on the path inspects them for control characters. Single quotes protect against the shell parser, not against the terminal line discipline or the shell's line editor, which act on bytes as they are typed: an argument holding 0x15 (kill-line) followed by text and a carriage return would be expected to erase the typed prefix and submit attacker-chosen text. The person exposed is a user who applies a layout document written by someone else (a repository file, a colleague, an agent-written file) with `umb layout apply --from`; the result would be execution with the user's own shell authority while the response states that nothing was launched. layout.apply is userOnly, so a process inside an agent terminal cannot call it directly; the lower-trust input is the layout document's content, and the user's action of applying it is required. The same text is retyped by restorePane on every daemon start for a pane with a stored command. The sibling agent path rejects control characters for this stated reason. Not observed: no code was executed in this run.

**Claimed root cause.** Node.Validate checks only argument count and a non-empty argv[0], and shellLine/quoteForShell only single-quote; neither rejects or neutralises control characters before deliverPendingInput writes the text to the PTY. The control that exists for agent commands (ValidateAgentCommand, unicode.IsControl) is not applied to this sink.

**Source trace**

1. `internal/api/layout.go:58` (entrypoint, handleLayoutApply) — layout.apply (userOnly, internal/api/system.go:201) decodes the caller's tree, which `umb layout apply --from` reads from a file or stdin (cmd/umb/layout.go:34), and passes Root to the workspaces service.
2. `internal/workspaces/domain/layout.go:285` (propagation, Node.Validate) — Called from ApplyLayout (internal/workspaces/service.go:842). For a pane it checks the argument count, a non-empty argv[0] and the label length; argument bytes are not inspected.
3. `internal/workspaces/service.go:235` (propagation, Service.attachPending) — The pane gets a shell and TypeAtPrompt is set to shellLine(pane.Command).
4. `internal/workspaces/restore.go:149` (propagation, quoteForShell) — An argument with any rune outside [A-Za-z0-9-_./:=] is wrapped in single quotes with embedded quotes escaped; control bytes stay in the text unchanged.
5. `internal/sessions/service.go:384` (propagation, Service.Create) — armPendingInput stores the text until the first OSC 133 prompt-end marker or the 2 s grace timer.
6. `internal/sessions/pending.go:60` (sink, Service.deliverPendingInput) — The stored text is written directly to the PTY master, bypassing Input and its validation.

**Verified evidence**

- `internal/sessions/domain/session.go:247` — ValidateAgentCommand refuses any control character, with the source comment that the line editor acts on one even inside quotes (Ctrl-U erases the line so far). No equivalent check exists on the layout or restore text; a grep for IsControl and TypeAtPrompt across internal/ and cmd/ finds none on this path.
- `internal/workspaces/restore.go:101` — restorePane feeds the same shellLine output into TypeAtPrompt on daemon start for a pane with a stored command.
- `internal/workspaces/domain/layout.go:252` — PendingCommandWarning tells the user the commands are typed and run when they press Enter.
- `internal/workspaces/service.go:865` — Source comment: a layout is an intention from another time and possibly another machine, so applying one is not consent to run what it holds.
- `specs/prd/umbral-mvp.md:156` — REQ-TERM-011 (MUST): leave the command visible without running it; layout.apply returns the commands as pending, never as launched.
- `internal/api/system.go:201` — layout.apply is registered userOnly, so the attacker-controlled part is the layout document, not the RPC caller; a user action (applying the file) is a precondition.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run: that a carriage return and 0x15 written to the PTY master while the pane's shell (line editor active, or canonical tty mode during the grace-timer path) is reading actually submit a line was not observed

**Bounded local plan.** In the approved sandbox, add a test in internal/workspaces (integration fixtures) that calls ApplyLayout with one pane whose command is ["true", "\u0015touch MARKER\r"], cwd a temp dir, against a real bash session with shell integration, sends no session.input, waits past PendingPromptGrace, and asserts whether MARKER exists in the temp dir and whether a block was opened. MARKER present confirms; absent refutes. Repeat once with integration off (grace-timer delivery). Unit-level fix check: Node.Validate returns ErrValidation when strings.IndexFunc(arg, unicode.IsControl) >= 0 for any command argument, and restorePane refuses to type a stored command that holds one.

## L11. A layout's env map reaches the auto-started pane shell unfiltered, so a shared layout may execute on apply without the Enter consent step

**Fingerprint:** `workspaces/layout-apply-env-shell-startup-exec`

**Affected boundary:** everything else → consent boundary as stated in SECURITY.md

layout.apply (userOnly, tree clients) decodes the caller's tree into the domain Node, whose Env map is never examined by Node.Validate. The map is stored in panes.env_json, and ApplyLayout then starts a shell for every pane at once with Env: pane.Env. CreateParams.Validate refuses only an empty key and too many keys; environ() appends every override except the UMBRAL_* names after the daemon's own environment, and that slice becomes cmd.Env of the shell. Names a loader or shell acts on at start (LD_PRELOAD or DYLD_INSERT_LIBRARIES with a path relative to the layout's cwd, bash PROMPT_COMMAND, ENV for sh) are therefore accepted. The pending-command design (REQ-TERM-011, service.go comment: applying a layout is not consent to run what it holds) withholds only the command argv; env is not covered, and the same stored env is replayed by restorePane on each daemon start. The affected party is a user who applies a layout document written by someone else; the caller of the RPC is the user's own client, so this is a consent-boundary question for a file from a lower-trust author, not a socket privilege issue. Execution was not observed in this run. Note that REQ-WS-005 and REQ-TERM-013 deliberately reproduce a layout's env, and an earlier task note (specs/tasks/umbral-f0-tasks.md:197) called a layout executable input trusted as much as its sender, which predates the REQ-TERM-011 restore-semantics delta.

**Claimed root cause.** The layout's env is treated as inert configuration: Node.Validate has no env check and environ() drops only the UMBRAL_* names, although the shell that receives the env is started automatically by layout.apply and by restore, before any user confirmation.

**Source trace**

1. `internal/api/layout.go:58` (entrypoint, handleLayoutApply) — layout.apply decodes params.Root into wsdomain.Node, including each pane node's env map, and passes it to ApplyLayout (call at line 68). The method is registered userOnly in internal/api/system.go:201.
2. `internal/workspaces/domain/layout.go:276` (propagation, Node.Validate) — For a pane node only command count, a non-empty argv[0] and label length are checked; Env (field at line 43) is not examined.
3. `internal/workspaces/adapters/treestore/apply.go:142` (propagation, Store.insertPane) — The node's env is written to panes.env_json (insert at lines 133-136) and copied into the returned pane as Env: leaf.Env.
4. `internal/workspaces/service.go:232` (propagation, Service.attachPending) — A shell session is created at once with Env: pane.Env; only the command is withheld as TypeAtPrompt. A pane with no command goes through attach (line 260), which passes Env: pane.Env as well.
5. `internal/sessions/lifecycle.go:188` (propagation, environ) — Every override whose name is not in umbralOwned is appended after the daemon's own environment and the TERM pair, so a layout-declared value wins.
6. `internal/sessions/adapters/pty/pty.go:44` (sink, Open) — cmd.Env = spec.Env for the shell started under the PTY.

**Verified evidence**

- `internal/sessions/domain/session.go:210` — CreateParams.Validate refuses only an empty env key (and more than MaxEnvKeys entries at line 206).
- `internal/sessions/lifecycle.go:197` — umbralOwned lists only UMBRAL_* names; no loader or shell start-up variable is excluded.
- `internal/workspaces/restore.go:92` — restorePane starts a fresh shell with the stored pane.Env again on daemon start.
- `internal/workspaces/service.go:865` — Source comment (block starting at line 862): a layout may come from another time and machine, so applying one is not consent to run what it holds.
- `internal/sessions/lifecycle.go:124` — The shell-integration bootstrap's extra env (ZDOTDIR for zsh only, shellinteg/bootstrap.go:152) is appended after the layout's env; nothing there removes loader or bash variables.
- `specs/tasks/umbral-f0-tasks.md:197` — Earlier design note: a layout file is executable input, trusted exactly as much as whoever sent it; the daemon's environment plus the layout's overrides is intended.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run
- owner decision needed: REQ-WS-005 and REQ-TERM-013 require a layout's env to be reproduced and specs/tasks/umbral-f0-tasks.md:197 calls a layout executable input, while REQ-TERM-011 and internal/workspaces/service.go:862-865 say applying is not consent to run; whether start-up variables fall inside the consent boundary is not settled in source

**Bounded local plan.** In an offline sandbox with the Go 1.27 toolchain, add TestApplyLayoutEnvDoesNotExecute_REQ_TERM_011 beside the existing layout integration tests: with the service shell set to bash and a temporary HOME, apply a one-pane layout with env {"PROMPT_COMMAND": "touch <tmpdir>/umbral-marker"} and no command, wait for the first prompt marker, send no input, and assert the marker file does not exist; repeat with a command present (attachPending path). The claim holds if the marker exists on current code; it is refuted if the bash bootstrap script resets PROMPT_COMMAND before the first prompt, in which case repeat once with ENV under /bin/sh before closing.

## L12. Remote-chosen socket path reaches ssh -L unfiltered for % and ${}, where the OpenSSH client expands tokens and (probably) environment variables of the daemon

**Fingerprint:** `sshtunnel-forward-remote-socket-client-expansion`

**Affected boundary:** ssh tunnel command → host/user validation

On every link attempt the daemon runs `<umb> remote endpoint` on the remote host over ssh and decodes its stdout as JSON into domain.Endpoint. ValidateEndpoint only requires Socket to start with `/` and to hold no `:`, CR, LF or NUL; `%`, `$`, `{`, `}` and backslash pass. The value is concatenated into `-L <local>:<remote>` and ssh is started with no cmd.Env, so the child inherits the daemon's whole environment. All of that was re-read and holds at 666e6d1. The OpenSSH client expands the connect path of a streamlocal LocalForward before use; the ssh binary present on the review machine (OpenSSH 8.9p1) carries the strings `expanded LocalForward connect path '%s' -> '%s'`, `default_client_percent_dollar_expand` and `env var ${%s} has no value`, which corroborates %-token expansion of that path and the existence of ${ENV} expansion in the client, but does not show from this repository that the forward path goes through the ${ENV} variant. If it does, a remote daemon (or whatever answers as `umb` on the remote account) can answer `{"socket":"/tmp/${SOME_KEY}","token":"x"}` and receive the expanded value in the direct-streamlocal channel-open that the daemon's own probe triggers right after the forward is up (manager.go:273, cmd/umbrald/remote.go:44-50), with no user action. Provider credentials of kind `env` are resolved with os.LookupEnv, so API keys can sit in that environment. With %-tokens alone the disclosure is limited to low-value local facts (home directory, local user and host name, uid). An unknown token or unset variable makes ssh exit, which only leaves the host disconnected. The remote host is one the user added and authenticates to, so the attacker is a compromised or hostile remote account, not an arbitrary network party.

**Claimed root cause.** ValidateEndpoint (internal/remote/domain/host.go:132-135) screens the remote-supplied socket path only for the forward-spec separator and line breaks and does not reject `%`, `$`, `{`, `}`, while ForwardArgs places it in an ssh argument position that the client expands; Forward starts ssh without a reduced environment.

**Source trace**

1. `internal/remote/adapters/sshtunnel/sshtunnel.go:115` (entrypoint, Tunnels.Endpoint) — Up to maxOutput bytes of the remote command's stdout are JSON-decoded into domain.Endpoint; Socket is entirely chosen by the remote side.
2. `internal/remote/manager.go:261` (propagation, Manager.linkOnce) — ValidateEndpoint is the only check between Endpoint (line 256) and Forward (line 265), which receives ep.Socket unchanged.
3. `internal/remote/domain/host.go:133` (propagation, ValidateEndpoint) — Accepts any string with a leading `/` and without `:`, LF, CR or NUL; percent, dollar, braces and backslash are not rejected.
4. `internal/remote/adapters/sshtunnel/sshtunnel.go:87` (propagation, ForwardArgs) — Builds the `-L` value as local+":"+remote by concatenation.
5. `internal/remote/adapters/sshtunnel/sshtunnel.go:125` (sink, Tunnels.Forward) — exec.CommandContext of ssh with that argv; only SysProcAttr, Cancel, WaitDelay and Stderr are set (lines 126-130), so the daemon's environment is inherited and the ssh client interprets the connect path.

**Verified evidence**

- `internal/remote/domain/host.go:131` — Comment states the function checks what the remote side printed before it reaches ssh's -L; the check on line 133 covers only `:` and line/NUL bytes.
- `internal/remote/adapters/sshtunnel/sshtunnel.go:126` — No cmd.Env assignment on the forward command (nor on the endpoint command at lines 94-99); a grep of internal/remote for `.Env =` finds only the test helper fakessh.
- `internal/remote/manager.go:273` — The daemon probes the forwarded socket itself immediately after Forward returns, which makes ssh open the remote path without any client action.
- `cmd/umbrald/remote.go:45` — probeHost dials link.Socket through the forward, so the channel-open carrying the connect path is sent on every successful forward.
- `cmd/umbrald/providers.go:67` — Provider credential lookup uses os.LookupEnv (kind env at line 84-86), so provider keys may be present in the environment ssh inherits.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run
- not answerable from this repository: whether the OpenSSH client applies ${ENV} expansion (not only %-tokens) to the connect path of a command-line -L streamlocal forward and sends the expanded path to the server; this decides whether the result is disclosure of environment secrets or only of low-value tokens such as %d, %u, %l

**Bounded local plan.** On an isolated machine with a loopback sshd the owner controls and a throwaway key: export UMBRAL_CANARY=canary-123; run the exact argv ForwardArgs builds, `ssh -o BatchMode=yes -o ServerAliveInterval=15 -o ServerAliveCountMax=3 -o ControlMaster=no -o ControlPath=none -N -o ExitOnForwardFailure=yes -o StreamLocalBindUnlink=yes -o StreamLocalBindMask=0177 -vvv -L /tmp/l.sock:'/tmp/${UMBRAL_CANARY}-%u' -- localhost`; connect once to /tmp/l.sock; record whether the client log shows `expanded LocalForward connect path` with canary-123 and whether `sshd -d` logs the direct-streamlocal request for /tmp/canary-123-<user>. Repeat with an unset variable to confirm ssh merely exits. Then, with a Go toolchain, add a domain test asserting ValidateEndpoint refuses `/tmp/${HOME}`, `/tmp/%d/x` and `/tmp/a\b`, restrict Socket to a conservative set such as ^/[A-Za-z0-9._/@+-]+$, and start ssh with a minimal environment (HOME, USER, PATH, SSH_AUTH_SOCK).

**Owner-observed check.** Owner observes, without sending any traffic: which OpenSSH client version `remote.ssh` resolves to on machines that run umbrald, and whether the daemon's start environment (systemd user unit, launchd agent or shell) holds provider API keys or other secrets, i.e. whether any models.toml provider uses credential kind `env`.

## L13. A process that outlives its agent thread's shell stops being recognised as an agent peer on Unix

**Fingerprint:** `api-agentpeer-exited-shell-survivor`

**Affected boundary:** RPC methods callable from an agent terminal → userOnly gate by peer pid ancestry; PTY handoff socket → peer-uid check and agent-peer refusal

The agent-peer check recognises a client by ancestry to, or POSIX-session membership of, a shell that AgentShellPIDs still lists. On Unix a thread-owned session is dropped from that list as soon as its state is exited, and nothing ends the processes left in the shell's session. finish() runs only when the PTY master read ends, so the survivor must hold no descriptor on the PTY slave (for example a backgrounded child that redirected stdin, stdout and stderr) and the shell must exit; from then on the survivor's parent is init and its session id is the dead shell's pid, which is no longer in the known set, so agentPeer answers false (line 20 when no other agent is live, line 32 otherwise). A later tool call starts a new shell with a new pid (threadSession reuses only alive sessions), so the old session id is not re-added. Such a peer is no longer refused the userOnly methods (approval.respond, thread.update, worktree.merge, session.create, session.input and the rest) and passes the same closure on the handoff socket, which then sends the API listener, the instance locks and each PTY master without a token when the daemon is not under systemd and no turn is running or queued. The API path still requires the survivor to read the daemon token. Calibration: the reachable capability equals the residual the specification already records (a process that calls setsid and forks away, or an external launcher), so this adds a second, undocumented route to an escape the project accepts as a deliberate one-line act; what it contradicts is the stated claim that the session test catches a process the shell's children left to init, and the hosted-agent path, which does kill the session's members before forgetting the pid. The destructive command patterns still apply to a command line naming the umb commands in either route.

**Claimed root cause.** Agent identity is tied to the recorded liveness of the thread's shell rather than to the lifetime of the processes in its session: Service.AgentShellPIDs omits an exited thread shell on Unix while members of its session may still run, and the thread-shell path has no equivalent of the hosted agents' endSession.

**Source trace**

1. `internal/api/conn.go:310` (entrypoint, conn.serve) — The agent verdict for a new connection is taken from AgentPeer(peerPID) at accept (lines 310-312); a survivor that connects after the shell was recorded as exited is evaluated only then.
2. `cmd/umbrald/main.go:673` (propagation, run (insideAnAgent)) — The known agent pids are sessionService.AgentShellPIDs() plus acpHost.AgentPIDs(), recomputed on every call (lines 673-675).
3. `internal/sessions/service.go:448` (propagation, Service.AgentShellPIDs) — A thread-owned session whose state is exited is skipped unless its PTY implements TreeOpen and reports an open tree, which the Unix PTY does not.
4. `internal/sessions/lifecycle.go:382` (propagation, Service.finish) — Once the master read has ended and the shell is reaped, the session state is set to exited; no member of the shell's session is signalled here.
5. `cmd/umbrald/agentpeer.go:32` (propagation, agentPeer) — With the dead shell absent from known, neither the ancestor chain nor the session id matches; the function returns known[s], false (or false at line 20 when no agent is live).
6. `internal/api/conn.go:653` (propagation, conn.fromAgent) — fromAgent returns false for a readable peer pid whose check is false, so the userOnly refusal at line 451 is skipped.
7. `cmd/umbrald/handoff.go:153` (sink, giver.give) — The same closure guards the handoff; a peer it passes proceeds to the transfer that sends the listener, both lock files and each PTY master (lines 203-211). On the API side the gated handlers include approval.respond (internal/api/approvals.go:48) and thread.update (internal/api/threads.go:210).

**Verified evidence**

- `internal/sessions/service.go:444` — Comment at lines 444-446: an exited shell keeps counting only while a process-tree object outlives it (Windows Job Object); 'Unix PTYs keep no such tree'.
- `internal/sessions/lifecycle.go:290` — drain calls finish only after the PTY read loop returns, so the exit is recorded only once every holder of the slave side has closed it and the shell has exited.
- `internal/integrations/adapters/proctree/proctree.go:70` — Ancestors lists pid and its current parents only (lines 70-83), so a reparented survivor's chain no longer contains the shell.
- `cmd/umbrald/session_unix.go:10` — The session test is unix.Getsid; for a surviving member it yields the dead leader's pid, which is compared against the live-shell set only.
- `internal/acp/adapters/sdk/reap_linux.go:38` — Hosted agents get endSession (lines 32-58), which kills every process left in the agent's session before the pid is forgotten; thread shells have no such step.
- `internal/sessions/agent.go:283` — threadSession reuses only a thread session in StateAlive, so after an exit a new shell with a different pid is started and the old session id never returns to the known set.
- `internal/sessions/adapters/pty/pty.go:48` — The thread shell is started with Setsid and Setctty, so it leads its own session; Signal (lines 215-216) addresses only the shell's own process group.
- `specs/api/umbral-daemon-api-v1.md:178` — The documented 'not recognised' cases (lines 178-181) are setsid followed by a fork and external launchers; a survivor of an exited shell is not listed, while the reachable effect is the same as theirs.
- `cmd/umbrald/agentpeer.go:6` — Comment at lines 6-8 states the session test catches a process the shell's children left to init.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run, so the agentPeer verdict for a real orphaned member of an exited thread shell's session was not observed
- whether an enforcing shell sandbox profile for a full-auto thread stops the survivor from reading the daemon token or connecting to handoff.sock is a runtime fact of the Landlock/Seatbelt profile that was not observed

**Bounded local plan.** Unit level: add TestAgentPeerSurvivorOfExitedShell_REQ_ORC_004 in cmd/umbrald beside the existing agentPeer tests: build agentPeer with agents() returning an empty list, and again returning another live shell's pid; ancestors returning [child, 1]; sid returning the dead shell's pid; assert the result (expected today: false in both). Process level (Linux, dummy repository, sandbox off, daemon not under systemd): in a test that starts a thread shell through the sessions service, run `( exec </dev/null >/dev/null 2>&1; sleep 2; <test client calling thread.update on a dummy thread> ) & exit`, wait for session.exited, and record whether the client's call returns PERMISSION_DENIED; repeat once with the sandbox enforcing for a full-auto dummy worktree and record whether the token read and a connect to handoff.sock succeed. Stop after the first observed verdict. Run with `go test -race ./cmd/umbrald/ ./internal/api/ -run REQ_ORC_004 -v`.

## L14. Runtime directory on the /tmp fallback is verified before creation and never re-verified, so another local user can own the directory that holds the socket, token and shell bootstrap scripts

**Fingerprint:** `runtime-dir-fallback-verify-mkdirall-toctou`

**Affected boundary:** shell-integration temp files → temp dir ownership and modes

On Linux with XDG_RUNTIME_DIR unset and no -socket flag, the runtime directory is /tmp/umbral-<uid> under a world-writable parent. RuntimeDir checks owner and mode once, at socket path resolution, and verifyPrivateDir returns success when the directory does not exist. The daemon then loads settings, rules, the models file and the keyring-backed providers before AcquireInstanceLock calls os.MkdirAll on the same path. MkdirAll succeeds on an existing directory, and no later step (LoadOrCreateToken, bind, shellinteg.Prepare) reads the owner or mode of the directory again; verifyPrivateDir has exactly one call site. Another local user who creates /tmp/umbral-<uid> with mode 0777 inside that window therefore owns the parent of the victim's lock, token, socket, log and shellinteg-* directories. The token file stays 0600 and unreadable, and os.MkdirTemp gives each bootstrap directory mode 0700, but the owner of a parent directory can rename entries in it: a shellinteg-XXXX directory could be exchanged for one holding the attacker's umbral.bash or .zshrc before the victim's shell opens it by path, which would run attacker code as the victim, and the socket name could be exchanged the same way. This is a cross-user boundary (other local users are a lower-trust principal excluded by file modes), not same-user authority. Source establishes the missing re-check; it does not establish that either race is won in practice. The first race needs the directory to be absent when the daemon starts (first run, or after /tmp is cleared); a client that resolves the default path afterwards refuses the 0777 directory, but the already-running daemon keeps using it. Sessions with XDG_RUNTIME_DIR set (the packaged systemd user unit, ordinary logins), macOS and Windows are not on this path.

**Claimed root cause.** verifyPrivateDir treats a missing directory as acceptable, and the later os.MkdirAll calls are not exclusive and are not followed by an owner and mode check on the directory actually used.

**Source trace**

1. `internal/config/paths.go:52` (entrypoint, RuntimeDir) — With XDG_RUNTIME_DIR unset on Linux the path /tmp/umbral-<uid> is built under the world-writable temporary directory, where any local user can create that name first; it is checked once with verifyPrivateDir (line 53).
2. `internal/config/private_unix.go:16` (propagation, verifyPrivateDir) — A directory that does not exist yet passes the check (lines 15-18); owner and mode are only examined for a directory that already exists.
3. `cmd/umbrald/main.go:112` (propagation, run) — The socket path is resolved here through resolveSocketPath (line 805) and DefaultSocketPath; settings (127), rules (137) and providers with the keyring (148) are loaded before the directory is created at line 191.
4. `internal/config/instancelock.go:68` (propagation, AcquireInstanceLock) — os.MkdirAll(dir, 0700) succeeds on a directory someone else created in the window; no Lstat of owner or mode follows before the lock file is opened inside it.
5. `cmd/umbrald/main.go:342` (propagation, run) — filepath.Dir(socket), the same unverified directory, is given to shellinteg.Adapter as the parent of every bootstrap directory.
6. `internal/sessions/adapters/shellinteg/bootstrap.go:143` (sink, Prepare) — The shell is started with --init-file <parent>/shellinteg-XXXX/umbral.bash (or ZDOTDIR=<that directory>, line 152); the path is resolved by name through the parent, which the other user would own.

**Verified evidence**

- `internal/config/paths.go:48` — The source comment (lines 48-51) names the threat, another local user pre-creating the directory, but the control only covers a directory that exists at check time.
- `internal/api/paths.go:42` — LoadOrCreateToken repeats os.MkdirAll on the runtime directory with no owner or mode check; only the token file's own mode is read back (internal/api/private_unix.go:12-23).
- `internal/api/bind_unix.go:20` — bind repeats os.MkdirAll and then chmods only the socket (line 40); the directory is not inspected. A repository-wide search finds verifyPrivateDir called only from internal/config/paths.go:53.
- `internal/sessions/adapters/shellinteg/bootstrap.go:131` — os.MkdirTemp gives a 0700 directory with a random name, which protects its contents but not its name inside a parent owned by someone else.
- `internal/client/autostart.go:188` — The client autostart path has the same MkdirAll without a re-check; the daemon it launches runs RuntimeDir again and would refuse a foreign directory present by then, so the decisive window is the daemon's own (main.go:112 to 191).

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run
- Whether a second local account can win the window between cmd/umbrald/main.go:112 and :191, and then exchange a victim-owned shellinteg-* directory inside its own non-sticky parent before the shell opens its init file, needs a two-account observation on a disposable host; source shows the check is missing, not that the race is practical

**Bounded local plan.** Unit level, in internal/config on Linux with a temporary directory standing in for the parent: call verifyPrivateDir on a missing path and assert nil; create that path with mode 0777; call AcquireInstanceLock(path) and assert it returns an error (source predicts it returns a lock today). Repeat with api.LoadOrCreateToken on a token path inside a 0777 directory. Owner-observed check on a disposable VM with two dummy accounts A and B, XDG_RUNTIME_DIR unset for A and /tmp/umbral-<uidA> absent: B waits for an umbrald process of A to appear and runs mkdir -m 0777 /tmp/umbral-<uidA> once; A starts umbrald; confirm with stat that the running daemon's runtime directory is owned by B and holds A's socket and token, then stop. Do not go on to replace any file.

## L15. TUI block list draws the OSC 633;E command text without the sanitizer applied to other untrusted text

**Fingerprint:** `tui-block-command-unsanitized-render`

**Affected boundary:** PTY and model text rendered by clients → client-side sanitisation

A block's command is the text that followed OSC 633;E in the PTY stream. Any program writing to a pane (a printed file, a remote host over ssh, a fetched response) can emit that marker, and the scanner keeps embedded ESC bytes, newlines and Unicode format characters in the payload, bounded only by the 64 KiB sequence limit. The recorder stores it as Block.Command, block.list serves it unchanged and the TUI adapter copies it. renderBlockList places it in the frame string after a byte-based cut to 25 bytes plus an ellipsis (26 bytes or fewer pass whole), with no sanitize() or oneLine(); joinColumns and View add no filtering. This is verified from source: raw control bytes from PTY output reach the Bubble Tea view string outside the emulator cell grid, when the user has the block list open (ctrl+b, or ctrl+p/ctrl+g which opens it). Established from source alone: an embedded newline adds a row to the frame, pushing the rest of that row (including the agent panel column that carries approval requests) to column 0 of the next line and the status line down by one; bidi or zero-width characters are drawn as given. Not established: whether CSI cursor or erase sequences, SGR or OSC 8 survive the outer renderer. If they are dropped, the result is limited to layout corruption and misleading text in TUI chrome within about 25 bytes per block; if they pass, forged output could overwrite or restyle chrome including what an approval prompt appears to say. No approval decision is made by this path; the effect is on what the user sees.

**Claimed root cause.** renderBlockList formats blk.Command with fmt.Sprintf and a byte slice, without sanitize()/oneLine(), and neither the shell-integration scanner, the recorder, the API nor the TUI adapter restricts the characters of the OSC 633;E payload.

**Source trace**

1. `internal/sessions/adapters/shellinteg/scanner.go:255` (entrypoint, parseOSC) — The text after 633;E; becomes EventCommandLine.Text verbatim. In step (lines 139-155) only BEL or ESC-backslash ends an OSC, and a stray ESC inside it is kept as payload, so CSI bytes and newlines survive.
2. `internal/sessions/domain/recorder.go:152` (propagation, Recorder.start) — pendingCommand (set from event.Text at line 117) becomes Block.Command when the next OSC 133;C arrives, which the same output can also forge.
3. `internal/api/blocks.go:40` (propagation, toWireBlock) — block.list returns Command unchanged; the TUI adapter copies it at internal/tui/adapters/daemon/daemon.go:201.
4. `internal/tui/model.go:466` (sink, Model.renderBlockList) — The command is cut by bytes (lines 462-465) and appended to the rows without sanitize(); renderBody (line 421) and joinColumns (lines 507-520) write the row raw, and View passes the joined string to tea.NewView (line 246).

**Verified evidence**

- `internal/tui/agent.go:1033` — sanitize() drops CSI, OSC, other escapes, C0/C1, DEL and Cf runes so they cannot drive the terminal; it is applied to the transcript (1007), approval line and diff (964-966), pasted text (308) and via oneLine (843) to titles and names, but nowhere in renderBlockList.
- `internal/tui/model.go:463` — len(cmd) and cmd[:blockListWidth-9] work on bytes: at most 25 payload bytes reach the row when the command is longer than 26 bytes, and the cut can split a rune or an escape sequence.
- `internal/tui/model.go:515` — joinColumns writes each column line unmodified and measures width in runes, so a newline or escape bytes inside a block row go straight into the frame string and distort the column padding.
- `internal/tui/update.go:254` — Block navigation opens the block list by itself, in addition to ctrl+b at line 55, so the row is drawn during ordinary use.
- `internal/tui/model.go:472` — renderStatus returns m.status raw; it can carry plugin name and command text (internal/tui/plugins.go:57-60), a weaker instance of the same omission.
- `go.mod:6` — The outer renderer is charm.land/bubbletea/v2 v2.0.9 with ultraviolet as an indirect dependency; there is no vendor directory, so its handling of control sequences in a view string is not in the repository.

**Blockers**

- no offline Go 1.27 toolchain or OS sandbox in this run
- Whether charm.land/bubbletea/v2 v2.0.9 (ultraviolet cell renderer) forwards, drops or reinterprets non-SGR control sequences, SGR and OSC 8 embedded in a view line is third-party behaviour whose source is not in this repository (no vendor directory or module cache)

**Bounded local plan.** 1) Unit test in internal/tui: give the focused pane a block whose Command is "ls\x1b[2J\x1b[1;1HOK\nX" (under 26 bytes), set showBlocks, and assert that no row from renderBlockList contains a rune below 0x20, 0x7f, a C1 rune or a Cf rune, and that View().Content has exactly m.height lines; both assertions are expected to fail today. 2) In a pty harness with a dummy daemon and dummy session, run printf '\033]633;E;ls\033[2J\033[HSPOOF\007\033]133;C\007\033]133;D;0\007' in a pane, press ctrl+b, and capture the bytes Bubble Tea writes to the outer terminal to record whether the CSI sequences, an SGR and the newline survive. Stop at that observation.
