# Delta — an approved ACP permission covers what its approval showed

| Field | Value |
|---|---|
| **Status** | `RATIFIED 2026-12-01 by the Tech Lead ("Los deltas que esperan mi revisión, los apruebo")`, as written, its residuals accepted as stated; archived. Earlier: `APPROVED 2026-12-01` by the implementing agent under the Tech Lead's standing Hardening instruction (2026-11-20: self-approve a new delta and implement it), pending the Tech Lead's review; folded into PRD F2 0.26 and Tech 1.109 |
| **Date** | 2026-12-01 |
| **Task** | T-HRD-26 |
| **REQ** | REQ-ACP-004 (amended) |
| **Raised by** | Lead L03 of the 2026-11-30 security audit (delta `2026-11-security-audit`), confirmed on 2026-12-01 |
| **Depends on** | — |

## Evidence

- `TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_004`, written first, was red on
  `6b81292`: an `edit` permission with two asking locations, the second outside the write
  root, was approved once; its approval showed the first path with an empty diff, and the
  later `fs/write_text_file` to the second path was decided `allow` with no approval and
  performed by the daemon.
- `externalSink.decide` keeps one action, the first with the strictest verdict, and the
  approval is built from it alone; `externalSink.Permission` then marked every location
  covered. The set approved and the set shown were different objects.
- REQ-ACP-004 said every listed location of an allowed permission is covered. That is what
  the code did, so the fix changes the requirement.

## Decisions

1. **An approved permission covers the location its approval showed and the locations the
   policy allowed on their own.** Any other listed location is decided again when its write
   arrives, with its own diff. Chosen over listing every location in the approval because it
   needs no change to the approval's shape (API §4 `Approval`) or to either client, and every
   write **Umbral performs** to a location that asked is then shown, one at a time, with the
   diff of the write itself.
2. **A permission allowed without asking still covers every location**, since each was
   decided `allow` by itself; nothing changes for it.
3. **A deny on any location still denies the whole permission**, unchanged.
4. **Residual, stated (Art. 9).** The agent is still answered `allow_once` for the whole call,
   and the approval still shows one location. What the agent does **itself** to an unshown
   location of an approved `edit`, `delete` or `move` — its own write, delete or rename, not
   an `fs/write_text_file` it asks Umbral to perform — is bounded only by the sandbox
   (REQ-SBX-001, writes outside the thread's directory refused where it enforces) and by
   nothing where it does not. Listing every location in the approval, which would close this
   too, changes the approval's shape and both clients; it is left as a question for the Tech
   Lead.
5. **Existing wording kept.** REQ-ACP-004 says "of the same tool call or, lacking a tool call
   id, of the same turn"; coverage has always been one set per turn, since ACP `fs/*`
   requests carry no tool call id. Unchanged by this delta and noted here.

## Spec changes

- PRD F2 0.26, REQ-ACP-004: the covered set is the shown location and those allowed by their
  own decision.
- Tech 1.109 §5.3f, *Files*: the same.
- `specs/tasks/umbral-hardening-tasks.md`: T-HRD-26 done, its execution-log row.

## Verification

- `TestAnACPPermissionCoversOnlyWhatItShowed_REQ_ACP_004`: red before, green after. It asserts
  unconditionally that the permission's approval came first and showed the first location,
  that the write to the unshown one was decided again, and that the shown one was performed
  unasked.
- `TestAnACPPermissionCoversWhatItsOwnDecisionAllowed_REQ_ACP_004`: a location allowed by the
  thread's remembered `acp:edit` rule is covered, though its write is decided under
  `acp:fs/write_text_file`, which that rule does not match and which would ask.
- Mutations, each reddening a test: covering every location again; dropping the shown
  location; dropping the "allowed on its own" half (the review showed it is not equivalent,
  since rules match on the tool).
