# Delta — a layout's env is applied only on the user's explicit consent

| Field | Value |
|---|---|
| **Status** | `RATIFIED 2026-12-01 by the Tech Lead ("Los deltas que esperan mi revisión, los apruebo")`, as written, its residuals accepted as stated; archived. Earlier: `APPROVED 2026-12-01` by the implementing agent under the Tech Lead's standing Hardening instruction, implementing the Tech Lead's answer to decision 5 of delta `2026-11-security-audit` (2026-12-01), pending the Tech Lead's review; folded into PRD 1.26, API 1.72 and Tech 1.119 |
| **Date** | 2026-12-01 |
| **Task** | T-HRD-34 |
| **REQ** | REQ-TERM-011 (amended), REQ-WS-005 (amended) |
| **Raised by** | Lead L11 of the 2026-11-30 security audit (delta `2026-11-security-audit`), confirmed on 2026-12-01 |
| **Depends on** | — |

## Evidence

- `TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011`, written first, was red in all three cases:
  a layout whose pane carried `PROMPT_COMMAND=touch MARKER` created the marker with no input
  sent to the pane, through `layout.apply` with no command, with a pending command, and on the
  restart that restored the applied tab. `PROMPT_COMMAND`, `ENV`, `BASH_ENV` or `LD_PRELOAD`
  run as the shell starts, before any Enter, so REQ-TERM-011's "pending, never launched" was
  bypassed by the env the same layout carried.
- REQ-WS-005 said `layout.apply` reproduces the env, so the code did what the spec said; the
  Tech Lead decided on 2026-12-01 that a layout's env is inside REQ-TERM-011's consent.

## Decisions

1. **`layout.apply` drops every pane's env unless `apply_env: true`.** The dropped env is
   reported with a warning naming the opt-in; the tree the caller sent is not changed, and the
   tab records no env. `umb layout apply --with-env` sends `apply_env: true`.
   - Chosen over refusing a layout that carries an env: a layout exported from the user's own
     panes carries one, and refusing it would break the round trip of REQ-CLI-006 for every
     such pane.
   - Chosen over a list of dangerous names: the set of variables a shell, its rc files or the
     dynamic loader read at start is open-ended.
2. **A restart is unchanged.** It restores the panes the user made, whose env came from their
   own `pane.split` or from a layout they applied with `apply_env`; a layout applied without it
   stored no env, so its restart starts none either.
3. **The opt-in is the user's.** `layout.apply` is already refused to an agent's terminal
   (`userOnly`, REQ-ORC-004), so an agent cannot give the consent for the user.

## Residuals, stated (Art. 9)

- With `apply_env` the env is applied whole, as before: the consent covers what the user was
  shown, and `umb layout apply` prints no preview of the env. A preview is left to the Tech Lead.
- `UMBRAL_*` names are still dropped by the sessions module whatever `apply_env` says.
- **An env stored before this change stays.** A tab an older daemon applied from a layout
  holds that env in its pane rows and starts with it on every restart. No clean-up is made:
  the rows cannot tell a layout's env from the user's own `pane.split`. Left to the Tech Lead.
- **A remote host.** `layout.apply` into a `host/w<n>` workspace is relayed as sent; a remote
  daemon older than this change ignores `apply_env` and applies the env as before.
- No client but `umb` calls `layout.apply`, so neither the TUI nor the desktop offers the
  opt-in.

## Spec changes

- PRD 1.26: REQ-TERM-011 — a layout's env is applied only when the client asks for it;
  REQ-WS-005 — the env is reproduced on that request, and its absence is stated in the response.
- API 1.72 §5.8: `apply_env?: false` and the third warning.
- Tech 1.119 §9.4: `umb layout apply --with-env`.
- `specs/tasks/umbral-hardening-tasks.md`: T-HRD-34 done, with its execution-log row.

## Verification

- `TestApplyingALayoutsEnvRunsNothing_REQ_TERM_011`: red before, green after, with an
  `apply_env` case in which the env is the shell's (the opt-in works).
- `TestLayoutExportApplyRoundTrip_REQ_WS_004`: the round trip applies with `apply_env`.
- `TestALayoutAppliedWithoutConsentDropsItsEnv_REQ_WS_005`: without it the env leaves the
  record and the launch, the response says so, and the caller's tree is unchanged.
- `TestLayoutApplyForwardsApplyEnv_REQ_TERM_011`: `apply_env` crosses the wire to the module,
  and its absence is a no.
- `TestLayoutApplySendsApplyEnvOnlyWithWithEnv_REQ_TERM_011`: `umb layout apply` sends
  `apply_env` only with `--with-env`.
- Mutations: never dropping, always dropping, an API that does not forward the field, and a CLI
  that never sends the flag each redden a test.
