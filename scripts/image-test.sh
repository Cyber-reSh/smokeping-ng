#!/usr/bin/env bash
# Checks the container image: it starts without any capability, and with NET_RAW the program switches it on.
# Usage: scripts/image-test.sh <image>
set -euo pipefail
image="$1"
name="spng-image-test"
cleanup() { docker rm -f "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT

effective() { # prints the effective capabilities of the running program as hex
  cleanup
  docker run -d --name "$name" --cap-drop ALL "$@" "$image" >/dev/null
  for _ in $(seq 1 30); do
    docker exec "$name" /usr/local/bin/spng healthcheck >/dev/null 2>&1 && break
    sleep 1
  done
  docker exec "$name" /usr/local/bin/spng healthcheck >/dev/null || { echo "The container did not get healthy." >&2; docker logs "$name" >&2; exit 1; }
  sudo grep CapEff "/proc/$(docker inspect -f '{{.State.Pid}}' "$name")/status" | awk '{print $2}'
}

without="$(effective)"
with="$(effective --cap-add NET_RAW)"
# NET_RAW is capability number 13.
(( (0x$without & 0x2000) == 0 )) || { echo "NET_RAW is on although the container may not have it: $without" >&2; exit 1; }
(( (0x$with & 0x2000) != 0 )) || { echo "NET_RAW is off although the container has it: $with" >&2; exit 1; }
echo "ok: starts without capabilities ($without), uses NET_RAW when given ($with)"
