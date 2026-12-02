# Delta — the fifteen leads of the 2026-11-30 security audit become hardening tasks

| Field | Value |
|---|---|
| **Status** | `RATIFIED 2026-12-01 by the Tech Lead ("Los deltas que esperan mi revisión, los apruebo")`, as written with addenda A … I; decisions 4 and 5 were the Tech Lead's answers. Decision 7 and the open question of T-HRD-29's review were decided by the Tech Lead the same day ("Si ya están todas corregidas, se pueden publicar junto con su corrección"; "Avisarlo en la revisión, aceptarlo como está"); T-HRD-41 (addendum J, 2026-12-02) is implemented and awaits the Tech Lead's review before archiving. Earlier: `PROPOSED` on 2026-11-30 at the Tech Lead's order ("las 15 pistas de seguridad agrégalas como tareas usando SDD"); the Tech Lead's to ratify |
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
4. **Answered by the Tech Lead on 2026-12-01 (L08, T-HRD-31): only trusted MCP servers reach
   the model.** An untrusted server's tools, descriptions and schemas are not offered to any
   turn. The user is alerted and validates the server once, through `umb mcp trust`, the TUI or
   the desktop and never from an agent's terminal, after being shown its tools' descriptions.
   The trust is pinned to the digest of those descriptions and schemas. A server that changes
   them goes back to untrusted, with a new alert. If the test is red, T-HRD-31 implements this,
   with its own delta for the API and PRD text. It was red, and delta `2026-12-mcp-trust-pin`
   implements it (2026-12-01). `umb mcp trust` is the only trust surface so far; the TUI and the
   desktop are a stated residual there.
5. **Answered by the Tech Lead on 2026-12-01 (L11, T-HRD-34): a layout's `env` is inside
   REQ-TERM-011's consent.** `layout.apply` applies a layout's `env` only when asked explicitly
   (`umb layout apply --with-env`, `apply_env: true` in the API). Without that, the `env` is
   dropped and a warning says so. A restart restoring the user's own panes, whose `env` came
   from their own `pane.split`, is unchanged. If the test is red, T-HRD-34 implements this,
   with its own delta for the API and PRD text. Confirmed and implemented on 2026-12-01: delta
   `2026-12-layout-env-consent`.
6. **Severity is assigned when a lead is confirmed**, not before, and with it whether the task
   gates release 0.1. Until then none of the fifteen is a release gate.
7. **Nothing leaves the machine before the Tech Lead says so.** `SECURITY.md` keeps unfixed
   reports out of public view. These tasks, this delta and `docs/security/` describe unfixed
   leads; whether they are committed to the public repository, kept on a private branch or
   moved to a security advisory until fixed is decided before the first push.
   **Decided 2026-12-01 by the Tech Lead** ("Si ya están todas corregidas, se pueden publicar
   junto con su corrección"): every lead is fixed, so this delta, the tasks and
   `docs/security/audit-2026-11-30/` are committed to the repository and pushed with the fixes.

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
  **Decided 2026-12-01 by the Tech Lead** ("Avisarlo en la revisión, aceptarlo como está"):
  landing keeps running what the user's configuration names, as the user's `git commit` would
  (REQ-WT-004), and the review warns when an approved diff adds or changes a file under a
  relative `core.hooksPath` or names the relative `core.fsmonitor`, so a reviewer sees it before
  approving. The warning is `T-HRD-41`.
- **Same class, not reproduced.** The landing snapshot keeps the user's filter drivers
  (REQ-WT-004); a driver whose command is a relative path (`filter.x.clean = ./scripts/clean`)
  runs with the agent's worktree as its cwd, before the reviewed revision is checked. Options:
  refuse a filter command that is neither absolute nor a bare `PATH` name on the landing
  snapshot, or record it as accepted. Inferred from how git starts a filter; a test comes with
  whichever answer is chosen. **Decided with the question above:** accepted as it is; a
  relative filter command is the user's own configuration, run as git runs it.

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

## Addendum B — T-HRD-25, the thread's shell dialect (2026-12-01)

Approved by the implementing agent under the same standing instruction, pending the Tech
Lead's review.

- **B1. Both readings, whatever the thread's shell.** The floor is pure and does not know the
  thread's shell, so every line is read as bash parses it and as the dialects that part from
  it there may: the strictest verdict stands. Observed before the fix: an interactive zsh
  without `interactive_comments` (on stdin and on a PTY) and fish each ran the marker the
  audit's lines hide, and a thread's own zsh session ran `true # ; echo ran-hash`'s second
  command.
- **B2. zsh:** each comment bash finds is read again with its `#` escaped, at the same
  nesting depth. A comment holding an apostrophe then leaves an open quote, and the line asks
  as a word built at run time (`dynamic_word`), as zsh itself would wait for more input; a
  common agent line such as `npm test # it's fine` asks so.
  The thread's zsh session also turns `interactive_comments` on, after the user's rc and in
  `precmd` — not `preexec`, which runs after the line is parsed — as defence in depth.
- **B3. fish:** a single-quoted string whose value ends in a backslash asks as a word built
  at run time (`UnknownDynamicWord`), since fish reads `\'` as an escaped quote and the
  string goes on. No new unknown reason is added, so rule files' reserved names are unchanged.
- **B4. Other shells' keywords bash reads as a program name** are wrappers, so the command
  after them is read: fish's `and`, `or` and `not`, zsh's `-` precommand modifier and
  `repeat N`, whose brace group bash reads as a `{` word. Each ran its marker in a real fish or
  zsh (T-HRD-25's review).
- **B5. Residual, stated:** the rest of fish's and zsh's grammar is read as bash's. A fish-only form
  bash cannot parse (`echo (cmd)`) is unparseable and asks; one both parse but read apart,
  beyond B3, is not known to the floor. `$SHELL` naming a shell outside bash, zsh and fish
  (nushell, xonsh, elvish) is read as bash too.

## Addendum C — T-HRD-30, a hosted agent in its repository's root (2026-12-01)

Approved by the implementing agent under the same standing instruction, pending the Tech
Lead's review.

- **C1. Not launched, rather than confined without `.git`.** Observed before the fix: a hosted
  agent whose thread was made without a worktree in a repository's root wrote `.git/hooks/
  pre-commit` and `.git/config` from inside the sandbox. Landlock grants a whole tree and has
  no exception beneath a rule, so no profile can give the directory and withhold its `.git`;
  the agent is refused confinement and not launched, as one whose directory holds Umbral's
  data is (REQ-SBX-001, PRD F2 0.27). The user makes the thread with a worktree, or in a
  subdirectory, whose `.git` above stays unwritten. `sandbox-exec` could deny a subpath, but
  one rule on both systems was preferred.
- **C2. What counts:** every `.git` entry — a directory, a file naming one, a link — found
  walking up from the thread's directory and from each `[sandbox] write` entry, named where it
  is and never followed or read; a write entry that holds one or lies inside one is refused.
  A `.git` file counts because the agent could point it at a git directory of its own whose
  configuration names a command (`core.fsmonitor`), and the user's next `git status` there —
  or, for a submodule, in the superproject — would run it (spec-guardian's probe, git 2.53).
  The daemon's own worktree's `.git` file is left out while it is a plain file: no git of the
  daemon's believes it (Tech §5.3). No git runs (T-HRD-28). The full-auto shell's confiner
  reads the same entries.
- **C3. Repositories below a write entry (the Tech Lead's choice, 2026-12-01: option a of
  the commit's automated review).** A rule covers every repository beneath its directory, so
  a thread made in `~/code` would write each `~/code/<repo>/.git/hooks`. Each write entry but
  the daemon's own worktree and the isolation root is read down before every launch — a
  hosted agent's and each confined terminal's or full-auto shell's — never following a link:
  a `.git` of any kind, in any case (a case-insensitive filesystem reads `.GIT` as `.git`),
  or a directory git reads as a git directory refuses it. That is a `HEAD`, file or link, with
  `objects` and `refs` (directories or links: a shared object store, git's legacy symbolic
  HEAD) or with a `commondir` (a linked record); matching more only refuses more. A tree past
  100 000 entries, or with a directory that cannot be read, is refused too — what was not
  checked is not confined — and the user makes its thread with a worktree. Weighed and kept:
  a directory the daemon's uid cannot search is one the agent cannot write below either,
  unless it owns it and changes its mode back, so refusing it rather than telling the two
  apart by owner keeps one rule on every system; the message says the tree could not be
  checked for a repository. The daemon's own worktree is not read down: git checks out no
  `.git`, so one there is the agent's own. A `[sandbox] write` entry must hold no repository.
- **C3b. Residual, stated:** the scan sees what exists at launch, and the rule covers what
  appears beneath it afterwards. A repository cloned or moved under a write entry while the
  agent runs — by the agent or by the user — is writable until the next relaunch, and so is
  one made in the moment between the scan and the rule. A `.git` the agent makes is read by a
  git the user runs there by hand, and so is the daemon's worktree's own `.git` file, which
  stays writable (T-HRD-15's design: no git of the daemon's believes it). A directory a
  confined agent writes is untrusted for a git run there by hand.
- **C4. Open for the Tech Lead:** a `[sandbox] write` entry that is some repository's root
  stops every hosted thread and full-auto shell at launch, not the daemon at start. Moving
  that check to start would extend REQ-SBX-004; it is left as it is until decided.

## Addendum D — T-HRD-32, a failed fetch's text (2026-12-01)

Approved by the implementing agent under the same standing instruction, pending the Tech
Lead's review.

- **D1. Confirmed.** A `fetch_url` whose server redirected to a URL of its choosing and then
  dropped the connection, sent a scheme other than `http`/`https`, or sent a `Location` that
  does not parse, failed with an error quoting that URL. The model read the error untainted,
  and a following `run_command` ran unasked in `full-auto`.
- **D2. A tainted error, not a successful result.** The tools domain's `TaintedError` marks a
  failure whose text came from outside. `fetch_url` wraps every error from the moment its
  request is made — the client's and the body's — and the turn records the call as `error`
  and as tainted. The MCP adapter answers such a case with a successful result instead; a
  tainted error keeps the call's failure as it is.
- **D3. Conservative by design.** A failure before contact, such as a refused dial, is tainted
  too, since nothing tells the two apart cheaply and the taint only makes Exec and Network
  ask. A thread's taint is read from every stored row, so such a failure keeps the thread
  tainted for good, as a successful fetch does; the fetch itself was asked for, since Network
  asks in every mode. A URL refused before anything is sent (scheme, a secret in it) is the model's own text
  and is not tainted.
- **D4. Scope.** No other built-in tool's errors carry a remote side's text (the review read
  the registry, every built-in, MCP, the router, repair and ACP). A future tool that does
  should use `Taint`.
- **D5. Bounded.** Go's client quotes a `Location` it cannot parse whole — twice — so a server
  could hand the model megabytes in an error, past the 2 MiB a page is cut to. A failed
  fetch's error text is cut at 4 KiB.
- **D6. Residual, stated:** that a tainted `error` row is read back as tainted after a restart
  holds by the code path ok rows use, not by a test of its own.

## Addendum E — T-HRD-33, a pending command's control characters (2026-12-01)

Approved by the implementing agent under the same standing instruction, pending the Tech
Lead's review.

- **E1. Confirmed.** `TestAPendingCommandCarriesNoControlCharacter_REQ_TERM_011`, against a
  real bash with shell integration, was red: a layout whose pane command was
  `true $'\x15touch MARKER\r'` created the marker with no Enter, both through `layout.apply`
  (whose answer said the command was pending) and through a restart restoring such a pane.
- **E2. One layer, at the rendering.** Every pending line — `layout.apply`'s and a restart's —
  writes an argument holding a control (C0, DEL, C1), format or line-separator character as
  `$'…'`, that character's UTF-8 bytes as `\xHH`, so the pane types printable text only and
  keeps its pending command. Format and line-separator characters act on nothing in readline or
  ZLE, but would disguise the line the user reads before pressing Enter.
- **E3. Not a refusal at `layout.apply`.** A first cut refused such a node, as the agent's
  command is refused. The review found that it breaks REQ-CLI-006's round trip: `pane.split` runs
  its argv directly, where the character is only a byte, and `layout.export` writes it, so the
  exported tree would be refused whole. The rendering alone kept the marker from being created
  with the refusal disabled, so the round trip is kept.
- **E4. Chosen over stripping**, which would silently change what the user runs on Enter. The
  rendering is read as the same argv by bash and zsh under `LC_ALL=C` and `C.UTF-8`
  (`TestAPendingLineIsTheSameArgvInTheShell`); `\uHHHH`, which a shell decodes through the locale,
  is not used. POSIX `sh` before the 2024 edition, fish and Windows PowerShell do not read `$'…'`:
  there the pending line shows a wrong command for the user to read, and still runs nothing.
- **E5. A live handoff** passes the text the previous daemon rendered; a daemon older than this
  change hands over its own rendering, once.
- **E6. Test composition.** The real-bash test composes the sessions module under the workspaces
  service, so `.go-arch-lint.yml` lets `workspaces-integration`, a package of tests only, depend
  on `sessions-service`, `-ports` and `-adapters`.

## Addendum F — T-HRD-37, the runtime directory made after its check (2026-12-01)

Approved by the implementing agent under the same standing instruction, pending the Tech
Lead's review.

- **F1. Confirmed (unit half).** With `XDG_RUNTIME_DIR` unset, `RuntimeDir` accepted the missing
  `<tmp>/umbral-<uid>`; a `0777` directory made there afterwards was then taken by
  `AcquireInstanceLock`, and `LoadOrCreateToken` wrote the token into it.
- **F2. Checked again once it exists.** `config.MakePrivateDir` creates the directory and reads
  it back with `Lstat`: a link, a directory another user owns, or one writable by every user is
  refused. Every place that creates it goes through it: the instance lock, the token, the
  socket's bind (Unix and Windows), the client's autostart before it opens the daemon's log
  there — which spec-guardian's review found still unchecked, so that a planted directory
  would have held the log and the socket the client then dials — and `--takeover` before it
  dials the handoff socket, since that path skips the lock and the bind.
- **F3. Not exactly `0700` there, and group-writable accepted.** `RuntimeDir` keeps asking the
  fallback for exactly `0700`. The check after creation also covers an operator's `--socket`
  directory, which may be `0775`, so it asks what the attack needs: the user's own directory,
  not open to everyone. A group-writable `--socket` directory is the operator's trust in that
  group, whose members could replace the socket and the token. The default directories are
  made `0700`.
- **F4. Residuals, stated.** The two-account race is the Tech Lead's to run; the owner check is
  run against a directory root owns. The fallback relies on `/tmp`'s sticky bit to keep the
  checked directory from being renamed away; a `TMPDIR` that is world-writable without it is
  not checked. A client does not check the peer's uid on the socket it dials, nor
  `handoff.Dial` the old daemon's, so either would trust a socket planted in a directory that
  passed these checks. That needs the directory to be the user's own, so it is left as a
  follow-up for the Tech Lead. On Windows nothing is checked after creation, since the
  directory is under the user's own `LOCALAPPDATA` and its access list is checked as it is
  resolved. `AcquireDatabaseLock`'s directory is the data directory or the operator's `--db`,
  never under a world-writable parent by default, and is not checked.

## Addendum G — T-HRD-35, a remote socket path ssh expands (2026-12-01)

Approved by the implementing agent under the same standing instruction, pending the Tech
Lead's review.

- **G1. Confirmed, with the installed OpenSSH (10.2p1).** `ssh -G` resolves a forward's remote
  path `/tmp/${UMBRAL_CANARY}/%u/x.sock` as `/tmp/leaked/ernesto/x.sock`: `${VAR}` from the
  client's environment and `%` tokens are expanded; a bare `$VAR` is not. The resolved path is
  what ssh asks the remote sshd to open, so a remote daemon printing `/tmp/${OPENAI_API_KEY}`
  would read a variable of the local daemon's environment in its sshd's logs or its own
  socket's path. `ValidateEndpoint` refused only a colon, a line ending and a NUL.
- **G2. Refused whole.** A socket path holding `%`, `$`, `{` or `}` is refused, and so is any
  control or format character, and a backslash, which ssh takes as an escape and strips (the
  review measured `/tmp/a\b` opened as `/tmp/ab`): an accepted path reaches the remote sshd as
  printed. A daemon's socket path has no need of them; an escape (`%%`) would keep
  the path but trust OpenSSH's escaping rules across versions.
- **G3. The environment is not trimmed.** The task proposed starting ssh with a minimal
  environment too. With the expanding characters refused, nothing the remote side chooses
  reaches an expansion, and a trimmed environment would break the `ProxyCommand`, agent and
  `ssh_config` setups that read it. Left as is.
- **G4. Residuals, stated:** the run against a loopback `sshd` with a canary is the Tech Lead's;
  `ssh -G` shows the expansion without connecting. The local side of the forward is expanded
  too, but it is the daemon's own runtime path or the operator's `--socket`, expanded from the
  daemon's own environment, so nothing leaves; a runtime directory holding `%` or `${` would
  only make the forward fail to come up. It is not checked.

## Addendum H — T-HRD-36, a process an exited thread shell left behind (2026-12-01)

Approved by the implementing agent under the same standing instruction, pending the Tech
Lead's review.

- **H1. Confirmed.** `TestASurvivorOfAnExitedShellIsStillAnAgentPeer_REQ_ORC_004` was red:
  a thread shell started `( trap '' HUP; exec sleep 120 ) </dev/null >/dev/null 2>&1 255>&- &`,
  the shell was killed, its session was recorded exited, and the survivor — parent the user's
  subreaper, session id the dead shell's pid — was answered as the user's, with no other agent
  live and with one.
- **H2. Listed while its session lives, not killed.** On Linux `AgentShellPIDs` keeps an exited
  thread shell while `/proc` shows a live process whose session id is the shell's pid; the
  kernel keeps that id allocated while any process is in the session, so the pid cannot be
  reused while a survivor lives. Once the session has emptied it can be: a pid found live again
  is another process's, and the shell stops counting then too (the review's M1). Once seen
  empty the session is not read again, since nothing can join it; `/proc` unreadable keeps the
  shell listed (fail closed). Chosen over ending the session as a
  hosted agent's is: a process the agent started with `nohup` keeps running, as it would after
  any shell's exit, and is still refused what an agent's terminal is.
- **H3. Residuals, stated.** On macOS, which has no `/proc`, a process an exited thread shell
  left behind is still not recognised: listing the shell until its session is closed would let
  its reaped pid, once reused, mark a process of the user's, and an exited thread session is
  never closed while the daemon runs. Windows keeps such a process in the shell's Job Object,
  as before. A process that leaves the session with `setsid` escapes, as API §2 records. The
  `/proc` pass is not atomic: a survivor that forks and exits while it is read can be missed.
  The session is taken as over for good only when two passes agree, so the race has to be won
  twice in a row; it is a deliberate act, and `setsid` escapes more simply.

## Addendum I — T-HRD-38, a block's command in the TUI (2026-12-01)

Approved by the implementing agent under the same standing instruction, pending the Tech
Lead's review.

- **I1. Confirmed at the view string.** `TestTheBlockListDrawsNoControlCharacter_REQ_TUI_001`
  was red on all three cases: `ls\x1b[2J\x1b[1;1HOK\nX` put an ESC in the row and a 31st line in
  a 30-line frame; a right-to-left override and a zero-width space were drawn as given; and the
  byte cut split a rune into invalid UTF-8. What Bubble Tea's renderer does with such bytes was
  not observed, and need not be: none reach it now.
- **I2. Sanitised in the client, as every other untrusted string.** The block list makes the
  command one line through `oneLine` (escape, control and format characters dropped,
  whitespace collapsed) and cuts it by runes. The status line, the weaker instance the lead
  notes (a daemon's error, a plugin's name and command), is made one line too
  (`TestTheStatusLineDrawsNoControlCharacter_REQ_TUI_001`).
- **I2b. `umb block last` too (the review's finding).** It printed the command and cwd raw to
  the user's own terminal, where no emulator stands between the bytes and the host terminal: an
  OSC 52 clipboard write or a title change in a forged command would act. It was red first
  (`TestBlockLastPrintsNoControlCharacter_REQ_CLI_002`); both are now printed through
  `printable`, which writes every control and format rune as a Go escape, as `umb skill`
  already does. `--json` keeps the daemon's text, JSON-encoded.
- **I3. Not changed:** the scanner, the recorder and `block.list` keep the command as the
  shell reported it, since `block.get` and search serve the user's own commands, tabs and
  Unicode included, and the desktop draws with `textContent`. Restricting OSC 633;E at the
  scanner would change what is stored for every client; each client sanitises what it draws:
  the TUI, `umb block last` and the desktop. `umb ai` and `umb thread` print the model's text,
  not the PTY's, as they always have; whether they should escape it is left to the Tech Lead.

## Addendum J — T-HRD-41, landing-execution warnings in worktree review (2026-12-02)

Approved by the implementing agent under the Tech Lead's standing Hardening instruction, pending
the Tech Lead's review.

- **J1. Structured optional `warnings` on `worktree.diff` and `worktree.reject_hunks` (API 1.74
  §5.41).** Each entry carries `{kind, path, setting, value, message}`, with `kind` `"hook"` or
  `"fsmonitor"`. Omitted when empty, so diffs without warnings keep their exact wire shape.
  `worktree.reject_hunks` recomputes the warnings on the refreshed diff, so rejecting the hunks
  that added a hook or fsmonitor clears the warning immediately.
- **J2. What matches.** `git -C <repoRoot> config --null --get` reads `core.hooksPath` and
  `core.fsmonitor` across all git config levels (expanding leading `~` with `--type=path`). Both
  relative paths and absolute paths resolving inside `repoRoot` — including through symlinks
  along existing prefixes inside `repoRoot` — are matched. For `core.hooksPath`, any added or
  modified file (mode-only and binary changes included, deletions excluded) at or under the
  hooks path warns; for `core.fsmonitor`, non-boolean values are checked both as a path and as
  shell tokens with a path separator or absolute path (ignoring git booleans and bare `PATH`
  names), matching the exact target or any ancestor replaced in the diff. Matching folds case on
  macOS and Windows.
- **J3. Clients.** The two clients that review `worktree.diff` show the warnings: `umb worktree
  diff` and `umb worktree merge` print every warning escaped through `printable` right above
  `revision` (and `--json` preserves `warnings`), and the desktop's Worktrees tab draws a
  `.diff-warnings` banner above the diff, marks each offending file header, and repeats the
  warned paths in the Merge confirmation prompt. The TUI has no worktree diff or merge view, so
  `internal/tui/` is untouched.
- **J4. Residuals, stated.** `core.fsmonitor` invoked via shell indirection without a path token
  (e.g. `eval` or a wrapper outside the repository that later sources a file inside it) is not
  parsed; neither are relative filter driver commands, which the Tech Lead accepted as-is on
  2026-12-01.

## Spec changes

- `specs/tasks/umbral-hardening-tasks.md`: T-HRD-24 … T-HRD-38, their matrix rows and an
  execution-log row.
- None to the PRD, the API or the technical design until a lead is confirmed; decisions 4
  and 5 name the two requirements that may be reworded.
- Addendum A (T-HRD-24): Tech 1.112 §5.3 — the canonical spelling a pattern reads, and the
  built-in list's `-f` clusters, helm aliases and `volume remove`.
- Addendum B (T-HRD-25): Tech 1.113 §5.3 — the zsh and fish readings, and the thread's zsh
  `interactive_comments`.
- Addendum C (T-HRD-30): PRD F2 0.27 REQ-SBX-001 and Tech 1.114 §5.3 — an agent whose
  directory or `[sandbox] write` holds or lies inside a `.git` found walking up from it, or
  holds a repository below it, is not launched; `docs/user/full-auto.md` says to make the
  thread with a worktree.
- Addendum D (T-HRD-32): Tech 1.116 §5.3b — a `fetch_url` that fails once its request is made
  is a tainted error.
- Addendum I (T-HRD-38): Tech 1.118 §5.3e — the block list's commands and the status line are
  drawn as one sanitized line; §9.4 — `umb block last` prints a block's command and cwd
  escaped.
- Addendum H (T-HRD-36): API 1.71 §2 *An agent's terminal* and Tech 1.117 §5.3 — a thread's
  exited shell counts while its POSIX session holds a live process, on Linux.
- Addendum G (T-HRD-35): API 1.70 §5.44 — a remote socket path holding a control character,
  `%`, `$`, `{` or `}` is refused.
- Addendum F (T-HRD-37): API 1.69 §2 *Runtime directory* — the directory of the lock, socket and
  token is checked again once it exists.
- Addendum E (T-HRD-33): API 1.68 §5.8 and Data Model 1.30 §6 step 5 — a pending command's
  argument holding a control, format or line-separator character is typed ANSI-C quoted, its
  bytes escaped.
- Addendum J (T-HRD-41): API 1.74 §5.41 and Tech 1.123 §5.2, §5.3h, §9.4 — `worktree.diff` and
  `worktree.reject_hunks` carry optional `warnings` for added or modified files under
  `core.hooksPath` or named by `core.fsmonitor` inside the repository; `umb worktree diff`/`merge`
  and the desktop's Worktrees review display them.

## Verification

- `python3 tools/sdd_check.py`: no ghost REQ, every task cites a REQ, every matrix row names
  a test that carries its REQ id.
- Per task, its own test, red before the fix and green after, or green from the start and
  recorded as refuted.
