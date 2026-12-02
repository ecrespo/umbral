#!/usr/bin/env bash
# End-to-end verification of T-HRD-01 against a real `umbrald` binary built with the embedded
# trust seed (`key_01M7NYMYDJTK4FGC17YAJ1G6XG`, `umbral-rules-2026a`):
#   1. Negative check (always runs): a bundle signed with a fresh throwaway key, served over
#      local HTTPS, is refused by the seeded daemon and recorded in `egress_log` as
#      `umbral-rules:rejected:unknown_key`.
#   2. Positive check (when <rules.json> <rules.json.sig> signed offline with the project key
#      are passed): the bundle served over local HTTPS is accepted by the seeded daemon, and
#      `umb rules status --json` reports `active.source == "remote"` and
#      `active.verified_with == "key_01M7NYMYDJTK4FGC17YAJ1G6XG"`.
#
# Hermetic: every XDG_* directory and HOME sit inside a temporary directory cleaned up on exit.
#
# Usage:
#   ./scripts/verify_rule_signing.sh --negative-only
#   ./scripts/verify_rule_signing.sh <rules.json> <rules.json.sig>
set -euo pipefail

cd "$(dirname "$0")/.."

UMBRALD="${UMBRALD:-bin/umbrald}"
UMB="${UMB:-bin/umb}"
PROJECT_KEY_ID="key_01M7NYMYDJTK4FGC17YAJ1G6XG"

for bin in "$UMBRALD" "$UMB"; do
  [ -x "$bin" ] || { echo "verify_rule_signing: $bin is not built (run 'task build')" >&2; exit 1; }
done
for tool in openssl python3 sqlite3 go; do
  command -v "$tool" >/dev/null || { echo "verify_rule_signing: $tool is required" >&2; exit 1; }
done

SIGNED_BUNDLE=""
SIGNED_SIG=""
if [ "${1:-}" = "--negative-only" ]; then
  :
elif [ "$#" -eq 2 ]; then
  SIGNED_BUNDLE="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
  SIGNED_SIG="$(cd "$(dirname "$2")" && pwd)/$(basename "$2")"
  [ -f "$SIGNED_BUNDLE" ] || { echo "verify_rule_signing: missing $SIGNED_BUNDLE" >&2; exit 1; }
  [ -f "$SIGNED_SIG" ] || { echo "verify_rule_signing: missing $SIGNED_SIG" >&2; exit 1; }
else
  echo "usage: $0 --negative-only | $0 <rules.json> <rules.json.sig>" >&2
  exit 2
fi

UMBRALD="$(cd "$(dirname "$UMBRALD")" && pwd)/$(basename "$UMBRALD")"
UMB="$(cd "$(dirname "$UMB")" && pwd)/$(basename "$UMB")"

WORK="$(mktemp -d /tmp/umbral-hrd01.XXXXXX)"
SERVER_PID=""
DAEMON_PID=""
cleanup() {
  for pid in "$DAEMON_PID" "$SERVER_PID"; do
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
      kill -INT "$pid" 2>/dev/null || true
      for _ in $(seq 30); do kill -0 "$pid" 2>/dev/null || break; sleep 0.1; done
      kill -KILL "$pid" 2>/dev/null || true
      wait "$pid" 2>/dev/null || true
    fi
  done
  rm -rf "$WORK"
}
trap cleanup EXIT

# Generate a throwaway TLS certificate valid for 127.0.0.1 so `umbrald` verifies HTTPS through
# SSL_CERT_FILE without modifying any code or skipping TLS verification.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 \
  -keyout "$WORK/key.pem" -out "$WORK/cert.pem" \
  -subj "/CN=127.0.0.1" -addext "subjectAltName=IP:127.0.0.1" >/dev/null 2>&1

mkdir -p "$WORK/www/bad" "$WORK/www/good"

# Build and sign a bundle with a fresh throwaway key (not trusted by the embedded seed).
printf '{"version": 1, "destructive": [{"name": "stranger_probe", "pattern": "^stranger-probe( |$)"}]}\n' >"$WORK/www/bad/rules.json"
go run ./tools/rulesign keygen 2>"$WORK/bad.pub" | go run ./tools/rulesign sign "$WORK/www/bad/rules.json"

if [ -n "$SIGNED_BUNDLE" ]; then
  cp "$SIGNED_BUNDLE" "$WORK/www/good/rules.json"
  cp "$SIGNED_SIG" "$WORK/www/good/rules.json.sig"
fi

# Start a minimal local HTTPS server on an ephemeral loopback port.
python3 - "$WORK/www" "$WORK/cert.pem" "$WORK/key.pem" "$WORK/port" <<'PY' &
import http.server, ssl, sys
root, cert, key, port_file = sys.argv[1:5]
class QuietHandler(http.server.SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=root, **kwargs)
    def log_message(self, *args): pass
srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), QuietHandler)
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain(certfile=cert, keyfile=key)
srv.socket = ctx.wrap_socket(srv.socket, server_side=True)
with open(port_file, "w") as f:
    f.write(str(srv.server_address[1]))
srv.serve_forever()
PY
SERVER_PID=$!
for _ in $(seq 50); do [ -s "$WORK/port" ] && break; sleep 0.1; done
[ -s "$WORK/port" ] || { echo "verify_rule_signing: local HTTPS server did not start" >&2; exit 1; }
PORT="$(cat "$WORK/port")"

run_daemon_case() {
  local name="$1" url_path="$2"
  local box="$WORK/case-$name"
  mkdir -p "$box/run" "$box/data" "$box/config/umbral" "$box/state" "$box/cache" "$box/home"
  chmod 700 "$box/run"
  cat >"$box/config/umbral/config.toml" <<EOF
[update]
rules_check = true
rules_url = "https://127.0.0.1:${PORT}/${url_path}/rules.json"
EOF
  local sock="$box/run/umbral/umbral.sock"
  env -u UMBRAL_SESSION_ID \
    XDG_RUNTIME_DIR="$box/run" XDG_DATA_HOME="$box/data" XDG_CONFIG_HOME="$box/config" \
    XDG_STATE_HOME="$box/state" XDG_CACHE_HOME="$box/cache" HOME="$box/home" \
    SSL_CERT_FILE="$WORK/cert.pem" \
    "$UMBRALD" --socket "$sock" >"$box/daemon.log" 2>&1 &
  DAEMON_PID=$!
  for _ in $(seq 100); do [ -S "$sock" ] && break; sleep 0.1; done
  [ -S "$sock" ] || { cat "$box/daemon.log" >&2; echo "verify_rule_signing: umbrald did not open $sock" >&2; exit 1; }
}

stop_daemon() {
  if [ -n "$DAEMON_PID" ] && kill -0 "$DAEMON_PID" 2>/dev/null; then
    kill -INT "$DAEMON_PID" 2>/dev/null || true
    for _ in $(seq 50); do kill -0 "$DAEMON_PID" 2>/dev/null || break; sleep 0.1; done
    kill -KILL "$DAEMON_PID" 2>/dev/null || true
    wait "$DAEMON_PID" 2>/dev/null || true
  fi
  DAEMON_PID=""
}

# --- 1. Negative check: untrusted key refused and recorded in egress_log ---
run_daemon_case "bad" "bad"
BAD_DB="$WORK/case-bad/data/umbral/umbral.db"
REJ_COUNT=0
for _ in $(seq 50); do
  REJ_COUNT="$(sqlite3 "$BAD_DB" "SELECT count(*) FROM egress_log WHERE provider = 'umbral-rules:rejected:unknown_key';" 2>/dev/null || echo 0)"
  [ "$REJ_COUNT" -ge 1 ] && break
  sleep 0.1
done
[ "$REJ_COUNT" -ge 1 ] || { cat "$WORK/case-bad/daemon.log" >&2; echo "verify_rule_signing: FAIL — untrusted bundle was not recorded in egress_log" >&2; exit 1; }
BAD_STATUS="$(XDG_RUNTIME_DIR="$WORK/case-bad/run" "$UMB" rules status --no-autostart --json)"
python3 - "$BAD_STATUS" "$PROJECT_KEY_ID" <<'PY'
import json, sys
st = json.loads(sys.argv[1])
key_id = sys.argv[2]
assert st["active_bundle"]["source"] == "builtin", f"expected builtin active source, got {st['active_bundle']}"
assert (st.get("last_rejection") or {}).get("reason") == "unknown_key", f"expected unknown_key rejection, got {st.get('last_rejection')}"
ids = [k["id"] for k in st["trust_keys"]]
assert ids == [key_id], f"expected seeded key {key_id}, got {ids}"
PY
stop_daemon
echo "verify_rule_signing: OK (negative) — bundle signed with another key was refused and recorded in egress_log (provider=umbral-rules:rejected:unknown_key)"

# --- 2. Positive check: project-signed bundle accepted by seeded daemon ---
if [ -n "$SIGNED_BUNDLE" ]; then
  run_daemon_case "good" "good"
  GOOD_STATUS=""
  for _ in $(seq 50); do
    GOOD_STATUS="$(XDG_RUNTIME_DIR="$WORK/case-good/run" "$UMB" rules status --no-autostart --json)"
    if python3 -c 'import json,sys; st=json.loads(sys.argv[1]); sys.exit(0 if st["active_bundle"]["source"]=="remote" else 1)' "$GOOD_STATUS"; then
      break
    fi
    sleep 0.1
  done
  python3 - "$GOOD_STATUS" "$PROJECT_KEY_ID" <<'PY'
import json, sys
st = json.loads(sys.argv[1])
key_id = sys.argv[2]
assert st["active_bundle"]["source"] == "remote", f"expected remote active source, got {st['active_bundle']}"
assert st["active_bundle"]["verified_with"] == key_id, f"expected verified_with={key_id}, got {st['active_bundle']}"
print(f"verify_rule_signing: OK (positive) — bundle version {st['active_bundle']['version']} accepted and verified_with={key_id}")
PY
  stop_daemon
else
  echo "verify_rule_signing: positive check skipped (--negative-only); pass <rules.json> <rules.json.sig> signed with umbral-rules-2026a.key.age to verify acceptance"
fi
