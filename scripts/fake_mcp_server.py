#!/usr/bin/env python3
"""A minimal MCP server over stdio, for the desktop smoke (scripts/desktop_smoke.sh).

It answers `initialize` with the protocol version the client asked for, lists one tool, and
answers `ping`; every other request gets a method-not-found error. Messages are one JSON-RPC
object per line, as MCP's stdio transport frames them. It reads nothing else and writes only
to stdout, so the daemon's MCP client is all it talks to.
"""
import json
import sys

TOOLS = [{
    "name": "smoke_echo",
    "description": "Echoes its text back. The desktop smoke trusts it from the window.",
    "inputSchema": {"type": "object", "properties": {"text": {"type": "string"}}, "required": ["text"]},
}]


def answer(msg_id, result=None, error=None):
    out = {"jsonrpc": "2.0", "id": msg_id}
    if error is not None:
        out["error"] = error
    else:
        out["result"] = result
    sys.stdout.write(json.dumps(out) + "\n")
    sys.stdout.flush()


for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    try:
        msg = json.loads(line)
    except ValueError:
        continue
    if "id" not in msg:
        continue  # a notification: initialized, cancelled
    method = msg.get("method")
    if method == "initialize":
        version = msg.get("params", {}).get("protocolVersion", "2025-06-18")
        answer(msg["id"], {
            "protocolVersion": version,
            "capabilities": {"tools": {}},
            "serverInfo": {"name": "umbral-smoke", "version": "1"},
        })
    elif method == "tools/list":
        answer(msg["id"], {"tools": TOOLS})
    elif method == "ping":
        answer(msg["id"], {})
    else:
        answer(msg["id"], error={"code": -32601, "message": "method not found"})
