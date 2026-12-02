# Delta — an MCP server's tools reach the model only once the user trusted them, pinned to a digest

| Field | Value |
|---|---|
| **Status** | `APPROVED 2026-12-01` by the implementing agent under the Tech Lead's standing Hardening instruction, implementing the Tech Lead's answer to decision 4 of delta `2026-11-security-audit` (2026-12-01), pending the Tech Lead's review; folded into PRD 1.27, API 1.73, Tech 1.120 and Data Model 1.31 |
| **Date** | 2026-12-01 |
| **Task** | T-HRD-31 |
| **REQ** | REQ-SEC-006 (amended), REQ-MCP-002 (amended), REQ-MCP-004 (amended) |
| **Raised by** | Lead L08 of the 2026-11-30 security audit (delta `2026-11-security-audit`), confirmed on 2026-12-01 |
| **Depends on** | — |

## Evidence

- An untrusted server's results taint the turn (REQ-SEC-006), but its tool names, descriptions
  and input schemas went into every turn's tool list as soon as it connected, untainted. They are
  text the server chose, read by the model in every turn, and nothing asked the user about them.
- The code did what the specs said: `TestAddConnectsAndSyncsTools_REQ_MCP_002` asserted that an
  untrusted server's tools reach the registry once it connects. The new tests, written first, were
  red against that behaviour: the tools were offered, nothing alerted the user, and nothing
  noticed a trusted server whose tools changed.

## Decisions

1. **Only a trusted server's tools are offered, and only while they are the tools the user
   trusted.** The trust is pinned to `trusted_digest`, `sha256:` over the canonical JSON of the
   tools sorted by name: `{name, description, input_schema}`, with map keys sorted, two tools of
   one name ordered by the rest of their encoding, and a nil schema encoded as `null`. The listing
   order does not count, and any text the model would read does. An untrusted server stays
   connected, and its tools are `held`: listed, not registered. A call to one of them is refused
   by the manager too.
2. **A server is always added untrusted**, whatever `trust` the request carries, interactive
   clients included. Trusting is a separate step that follows looking at the tools:
   `mcp.server.tools` shows them with their digest, and `mcp.server.trust {name, digest}` trusts
   that digest. Any other digest is `CONFLICT` and nothing changes, so the user trusts what they
   were shown and not what the server offers a moment later.
3. **One trust decision at a time per server.** Connecting from the listing to the offer, a
   trust, a lost session and a removal take the server's own lock. A trust therefore checks and
   pins the listing of the live session, a reconnection reads the trust as it stands then, and
   no trust offers a removed server's tools again. A call is refused unless the server is
   trusted with the live listing's digest. A changed listing revokes the trust before anything is
   offered: at each connection, a trusted server whose digest no longer matches is stored
   untrusted with its digest cleared, its tools are held, and the user is alerted again.
4. **The user is alerted.** The manager publishes `mcp.trust_required` on the bus.
   `cmd/umbrald` turns it into a notification under `umbral:mcp`, naming the server and
   `umb mcp trust NAME`, and the server's `last_error` says how many tools are held.
5. **The trust is the user's.** `mcp.server.trust` is refused to an agent's terminal (`userOnly`,
   REQ-ORC-004), and `umb mcp trust` is a destructive pattern (`umb_mcp_trust`) for what escapes
   that check. `umb mcp trust` shows every tool escaped and confirms with a `y` typed on a
   terminal, or `--yes`, as `umb skill install` does.
6. **Migration `0012_mcp_trust_digest`** adds the column and makes every server trusted before it
   untrusted: that trust was given without the tools being shown. Such a server's tools are held
   after the upgrade until the user trusts it again.
7. **The TUI and the desktop trust too** (the Tech Lead, 2026-12-01). Each shows a held server's
   tools and their digest as `umb mcp trust` does, and sends `mcp.server.trust` with that digest
   on an explicit act of the user: a control chord in the TUI, a button in the desktop. The
   daemon's side is unchanged, since §2 already serves both methods to `tui` and `desktop`. The
   work is T-HRD-39 (TUI) and T-HRD-40 (desktop). What is trusted is what was shown whole:
   - **The TUI** (T-HRD-39, Tech 1.121 §5.3e): ctrl+w shows, ctrl+v trusts. Neither chord is
     beside an approval's, and a repeat is ignored. Trust goes only for a frame that drew every
     tool within the panel's cells. A cut listing names `umb mcp trust`. After a `CONFLICT` the
     listing is read again but not trustable until ctrl+w shows it afresh. A held server's row
     shows the held count instead of its last error.
   - **The desktop** (T-HRD-40, Tech 1.122 §5.3h): an MCP tab. The bridge records the digest it
     hands the page, and trusts the digest the page drew only when it is that one, once per
     reading. Its generic `Call` gains `mcp.server.list` only. This narrows decision 2 of delta
     `2026-10-desktop-client`, which kept every extension with `umb`: adding and removing
     servers stays there. After a `CONFLICT` the tools are cleared and read again only on the
     user's "Show tools".

## Residuals, stated (Art. 9)

- **The TUI and the desktop had no trust step in T-HRD-31.** Decision 7 made trusting from them
  T-HRD-39 and T-HRD-40, both done.
- **The desktop's MCP tab is not in the xvfb smoke.** `scripts/desktop_smoke.sh` runs no MCP
  server, so the tab is covered by the bridge's test and by `task desktop` building the window,
  not by a window listing a held server against a real daemon.
- **A server whose tools change during a session** is not re-checked until it reconnects: the
  listing is read at connection, as before. MCP's `tools/list_changed` is not followed.
- **The results of a trusted server** are still trusted content, as before: the digest covers
  the tools' metadata, not what they return.
- **A plugin's servers** are added untrusted like any other, so a plugin install no longer
  offers tools until the user trusts each server. `plugin.remove` drops a declared server only
  while it is untrusted, as before, so a server the user trusted stays. A server whose trust
  was revoked — by migration 0012, or by a changed listing — is untrusted again, so
  `plugin.remove` now drops it when its name matches the plugin's declaration, though the user
  had once trusted it.
- **An untrusted server alerts at every connection** that lists tools, so a server that keeps
  reconnecting keeps notifying; `umbral:mcp` is bounded by the per-source window of 5 per 60 s
  (REQ-NTF-002).
- The stashed audit test `secaudit_l08_test.go` (an `agents` test over the tools adapters) is not
  committed, because `task arch` refuses that import. The manager tests below are the regression
  tests.

## Spec changes

- PRD 1.27: REQ-SEC-006 now covers an untrusted server's tool metadata, and REQ-MCP-002 offers a
  server's tools once it is trusted. REQ-MCP-004 is unchanged in its default `ask`, and its text
  names the trust step.
- API 1.73: §5.27 gains `mcp.server.tools` and `mcp.server.trust`, a server added untrusted, the
  pinned digest and the alert, plus `McpServer.held`. §2 opens both methods to `cli` and refuses
  `trust` to an agent's terminal.
- Tech 1.120: §5.3's destructive list gains `umb_mcp_trust`, and §9.4 `umb mcp trust`.
- Data Model 1.31: §2.13 `mcp_servers.trusted_digest` and migration 0012.
- `specs/tasks/umbral-hardening-tasks.md`: T-HRD-31 done, with its Done test renamed (see
  Verification) and an execution-log row.

## Verification

- `TestAnUntrustedServersToolsAreHeldUntilTrusted_REQ_SEC_006` replaces the Done line's
  `TestUntrustedMcpToolMetadataTaintsTheTurn_REQ_SEC_006`. Under decision 4 the tools are not
  offered at all, so there is no turn for them to taint. It checks that nothing is offered, the
  user is alerted, the tools are listed as held, a call is refused, `Tools` shows the digest, a
  wrong digest is a conflict, and the right digest offers the tools and is stored.
- `TestAChangedToolListGoesBackToUntrusted_REQ_SEC_006`,
  `TestATrustedServerWithItsPinnedToolsIsOffered_REQ_SEC_006`,
  `TestTheDigestCoversNamesDescriptionsAndSchemas_REQ_SEC_006` and
  `TestAServerIsAddedUntrustedWhateverItAsks_REQ_SEC_006` cover decisions 1 to 3.
- `TestATrustIsStoredWithItsDigest_REQ_SEC_006` (store), `TestMcpTrustMethodsReachTheWire_REQ_SEC_006`
  (API) and `TestAHeldMcpServerAlertsTheUser_REQ_SEC_006` (the notification) cover the store, the
  wire and the alert. `TestMcpTrustShowsTheToolsAndTrustsTheirDigest_REQ_SEC_006` covers the CLI.
  `TestATrustRacingAReconnectionKeepsOneAnswer_REQ_SEC_006` (run under `-race`) and
  `TestATrustAfterRemoveOffersNothing_REQ_MCP_002` cover decision 3's lock; both were added after
  spec-guardian's review. Without the lock the race test reddened about once in twenty runs.
  `TestAnAgentsTerminalCannotLandItsOwnWork_REQ_ORC_004` and the destructive-pattern test cover
  decision 5. `TestMcpAddMidThread_REQ_MCP_002` walks the flow end to end against a real daemon
  and a real MCP server.
- Mutations: offering untrusted tools, never revoking a changed listing, a trust that skips the
  digest check, an `Add` that keeps the requested trust, a call that skips the trust check, no
  alert, a digest missing the descriptions, the schemas or the sorting, `trust` left open to an
  agent's terminal, a CLI that skips the confirmation or prints the description raw, and a store
  that drops the digest. Each one reddens a test.
