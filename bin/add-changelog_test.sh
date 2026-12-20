#!/usr/bin/env bash
# Test of bin/add-changelog.
set -euo pipefail
cd "$(dirname "$0")/.."
file=$(mktemp)
trap 'rm -f "$file"' EXIT
printf '# Changelog\n\nIntro.\n\n## 1.0.0 (2026-01-01)\n\n- Old\n' > "$file"
bash bin/add-changelog 1.0.1 2026-01-02 7 'Fix "quotes" & $signs \ here' "$file"
expected='# Changelog

Intro.

## 1.0.1 (2026-01-02)

- Fix "quotes" & $signs \ here ([#7](https://github.com/brightcolor/spng/pull/7))

## 1.0.0 (2026-01-01)

- Old'
if [ "$(cat "$file")" != "$expected" ]; then
  echo "add-changelog wrote an unexpected file:" >&2
  cat "$file" >&2
  exit 1
fi
echo "add-changelog: ok"
