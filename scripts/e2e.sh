#!/usr/bin/env bash
# End-to-end check of a built program: starts the server, completes the first-run setup, adds an endpoint
# through the API and reads its series. Usage: scripts/e2e.sh [path-to-spng]
set -euo pipefail

bin="${1:-./spng}"
port="${SPNG_E2E_PORT:-18099}"
work="$(mktemp -d)"
jar="$work/cookies"
trap 'kill "$pid" 2>/dev/null || true; rm -rf "$work"' EXIT

export SPNG_DATA_DIR="$work/data" SPNG_SERVER_LISTEN="127.0.0.1:$port"
"$bin" serve >"$work/server.log" 2>&1 &
pid=$!

base="http://127.0.0.1:$port"
for _ in $(seq 1 100); do curl -fs "$base/healthz" >/dev/null 2>&1 && break; sleep 0.1; done
curl -fs "$base/healthz" | jq -e '.status == "ok"' >/dev/null

check() { echo "ok: $1"; }
fail() { echo "FAILED: $1" >&2; sed 's/^/server: /' "$work/server.log" >&2; exit 1; }

# 1. before the setup every page leads to /setup
[ "$(curl -s -o /dev/null -w '%{http_code} %{redirect_url}' "$base/")" = "302 $base/setup" ] || fail "the start page must lead to /setup"
check "setup redirect"

# 2. the setup code from the command and the first administrator
code="$("$bin" setup-code)"
password="$(head -c 24 /dev/urandom | base64 | tr -d '/+=')"
curl -fs -c "$jar" -H 'Content-Type: application/json' \
  -d "{\"code\":\"$code\",\"username\":\"admin\",\"password\":\"$password\"}" "$base/api/v1/setup" >/dev/null || fail "setup"
[ "$(curl -s -o /dev/null -w '%{http_code}' "$base/setup")" = "404" ] || fail "/setup must be closed after the setup"
check "first-run setup closes"

# 3. add a host and read it back
api() { curl -fs -b "$jar" -H 'Content-Type: application/json' "$@"; }
# An address of the documentation range: the default of target.denied_networks refuses loopback.
id="$(api -d '{"kind":"host","address":"192.0.2.1","name":"example"}' "$base/api/v1/targets" | jq -r '.target.id')"
[ "$id" != "null" ] || fail "creating a host"
api "$base/api/v1/targets" | jq -e '.targets | length == 1' >/dev/null || fail "listing targets"
api "$base/api/v1/targets/$id/series?from=-1h" | jq -e '.points | type == "array"' >/dev/null || fail "reading the series"
check "host added, series readable"

# 4. an unknown address gives a readable explanation
curl -s -b "$jar" -H 'Content-Type: application/json' -d '{"input":"does-not-exist.invalid"}' "$base/api/v1/detect" | jq -e '.error.message | length > 20' >/dev/null || fail "detect error message"
check "readable error for an unknown name"

# 5. the interface itself is served
curl -fs "$base/" | grep -q '<div id="app">' || fail "the web interface is not part of the program (build it first: npm --prefix web run build)"
check "web interface served"
echo "all checks passed"
