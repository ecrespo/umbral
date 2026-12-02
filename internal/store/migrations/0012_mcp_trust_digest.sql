-- 0012 — an MCP server's trust is pinned to the digest of the tools the user saw (T-HRD-31;
-- REQ-SEC-006, REQ-MCP-004; Data Model §2.13, delta `2026-12-mcp-trust-pin`).
--
-- One column: a server whose tools no longer match it is untrusted again. A server trusted before
-- this migration was trusted without seeing its tools, so it starts untrusted and its tools are
-- held until the user trusts it again.
ALTER TABLE mcp_servers ADD COLUMN trusted_digest TEXT;
UPDATE mcp_servers SET trust = 'untrusted' WHERE trust = 'trusted';
