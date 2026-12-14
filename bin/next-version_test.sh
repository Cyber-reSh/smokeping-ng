#!/usr/bin/env bash
# Tests for bin/next-version. Run: bin/next-version_test.sh
set -uo pipefail
cd "$(dirname "$0")"

fail=0
check() {
  local want="$1"; shift
  local got
  got="$(./next-version "$@" 2>/dev/null)" || got="ERROR"
  if [[ "$got" != "$want" ]]; then
    echo "FAIL: next-version $* -> '$got', want '$want'"
    fail=1
  fi
}

check "0.1.1" "0.1.0"
check "0.1.1" "0.1.0" ""
check "0.2.0" "0.1.5" "minor"
check "1.0.0" "0.9.9" "major"
check "1.0.0" "0.9.9" "minor,major"
check "0.2.0" "0.1.0" "bug, Minor"
check "0.1.1" "0.1.0" "documentation"
check "ERROR" "1.2"
check "ERROR" ""

if [[ $fail -eq 0 ]]; then echo "OK"; fi
exit $fail
