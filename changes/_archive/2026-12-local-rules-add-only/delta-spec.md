# Delta — local rule overrides only add, and Umbral's configuration asks before a write

| Field | Value |
|---|---|
| **Status** | `RATIFIED 2026-12-01 by the Tech Lead ("Los deltas que esperan mi revisión, los apruebo")`, as written, its residuals accepted as stated; archived. Earlier: `APPROVED 2026-12-01` by the implementing agent under the Tech Lead's standing Hardening instruction (2026-11-20: self-approve a new delta and implement it), pending the Tech Lead's review; folded into PRD 1.25 and Tech 1.115 |
| **Date** | 2026-12-01 |
| **Task** | T-HRD-27 |
| **REQ** | REQ-SEC-010 (amended), REQ-SEC-005 |
| **Raised by** | Lead L04 of the 2026-11-30 security audit (delta `2026-11-security-audit`), confirmed on 2026-12-01 |
| **Depends on** | — |

## Evidence

- `TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010`, written first, was red on
  `2050d0c`. One unsigned file in the override directory reused the names `rm_recursive`,
  `umb_rules_change` and `aws_access_key_id`, each with a pattern that never matches. With it
  loaded, `rm -rf x` and `umb rules reset` were decided `allow` at the mode step in
  `full-auto`, and an AWS access key id went through redaction untouched.
- `TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_010`, also written first, was red. A
  `write_file` to `<write root>/.config/umbral/rules/zz.json` was allowed unasked in
  `auto-edit` and `full-auto`. Wherever a thread's write root holds the configuration
  directory, the agent could therefore write that file itself.
- REQ-SEC-010 gave the directory "precedence", and Tech §4 said a local file "can replace a
  rule, even with one that matches nothing". The code did what the spec said, so the fix
  changes the requirement.

## Decisions

1. **A local override only adds.** An entry of the override directory runs before the base,
   which is the built-in rules or a verified bundle. It no longer removes the base's entry of
   the same name: both apply, so a reused name can add a pattern but can no longer disable
   one. Between local files, a later file still replaces an earlier file's entry of the same
   name, because neither is a floor. Only a signed bundle (DD-016) can replace or drop a
   built-in rule.
   - Chosen over refusing a file that reuses a name. A user who wrote one, meaning to widen a
     rule, keeps the wider pattern, and nothing in the file is lost.
   - Chosen over allowing only "tighter" patterns, because whether one RE2 pattern covers
     another cannot be decided.
   - The cost: a false positive of a built-in redaction rule can no longer be silenced
     locally. It takes a bundle, a choice that has to be signed.
2. **A write into Umbral's configuration directory asks in every mode.** The directory is the
   one holding `config.toml`, `models.toml` and the overrides. The ask comes at the
   destructive step, with the reason `destructive` and the detail `umbral_config`, never
   offered as `always`.
   - It is a floor, not a pattern. No rule names it, no override can drop it, and a matching
     `deny` rule still denies.
   - It covers every WriteFS action the policy decides: the built-in `write_file` and
     `edit_file`, and a hosted agent's `fs/write_text_file`, which Umbral performs.
   - The directory is resolved at start, through its nearest existing ancestor when it does
     not exist yet. The target is matched after the turn has resolved it, which every turn
     does (Tech §5.3). A relative target is placed against the action's cwd and never against
     the directory itself: `policy.explain` without a thread takes the target as given, and
     must not report a floor no turn applies (the review's F2). The match ignores case on
     macOS and Windows, whose default filesystems do.
3. **`umbral_config` is reserved.** A rule document may not use the name, as it may not use
   the three `unknown` names.

## Residuals, stated (Art. 9)

- **What a command writes.** The floor covers the file writes the agent asks for: `write_file`,
  `edit_file`, and a hosted agent's `fs/write_text_file` and file permissions, all decided by
  the policy (the ACP path by reading, `requestDecision` deciding the resolved target; no
  test yet). A shell write (`cat > ~/.config/umbral/rules/x.json`) through `run_command` or
  `terminal_interact` is an Exec, decided as a command. It runs unasked in `full-auto` inside a
  worktree, and in any mode under a user's `allow` rule for `run_command`. A hosted agent's own
  process is bounded only by the sandbox, whose protected set holds the data and runtime
  directories and not the configuration directory: a hosted thread whose directory holds
  `~/.config/umbral`, such as one made in `~/.config`, can write the overrides where the
  sandbox enforces. Adding the configuration directory to the sandbox's protected set would
  close the hosted case. It would also refuse such a thread and deny the agent a read of
  `models.toml`, so it is left as a question for the Tech Lead. A concurrent command that
  swaps a directory of the write root for a link between a file tool's decision and its write
  could land that write in the configuration directory; it needs an Exec, so it is this
  residual too.
- **The data directory.** It holds the remembered `allow`/`always` rules and the trust store in
  `umbral.db`, beside `skills/` and `plugins/`. It is not in the protected set, because every
  thread's worktree lives there and a full-auto thread must write its own. A write into
  `umbral.db` through a JSON string is hard in practice (a binary SQLite file and its WAL), but
  it is not refused by this floor. Left for the Tech Lead.
- **Effect stays deferred.** The override directory is read once at start, so anything the
  agent wrote there before this change applies only at the next start.

## Spec changes

- PRD 1.25:
  - REQ-SEC-010: the directory's rules are added to the rules in force and run first, and
    never remove a built-in or bundled rule.
  - REQ-SEC-005: a `WriteFS` action into Umbral's configuration directory is in the floor;
    what a command writes there is the command's decision and the sandbox's.
- API 1.67 §5.36: the destructive step's `detail` may be `umbral_config`.
- Tech 1.115:
  - §4, *Layers*: decision 1.
  - §5.3, the destructive floor: decision 2.
  - DD-016: decision 3.
- `specs/tasks/umbral-hardening-tasks.md`: T-HRD-27 done, with its execution-log row.

## Verification

- `TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010`: red before, green after. It covers
  the built-ins, a signed bundle base, and an override that adds under a reused name.
- `TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_005` (domain, `write_file` and `edit_file`),
  `TestTheConfigurationFloorReadsOnlyAPlacedTarget_REQ_SEC_005` (a relative target with no
  cwd is in no directory; case folded where the filesystem ignores it) and
  `TestAWriteIntoUmbralsConfigurationAsks_REQ_SEC_010` (the active set, an allow rule
  notwithstanding).
- `TestTheRulesInForceProtectTheirConfiguration_REQ_SEC_010`: `cmd/umbrald`'s `loadRules`
  carries the configuration directory beside `config.toml`.
- Mutations: layering by replacement again; no floor for WriteFS; not passing the directory at
  start.
