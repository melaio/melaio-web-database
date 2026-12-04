#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
#
# Integration test (US-DBS1.1.1): builds the image, runs it with a volume and
# checks /healthz, an SPA path, /api/does-not-exist, /assets caching, the data file,
# the non-root user, the missing X-Api-Id header, a clean SIGTERM exit and the
# missing-MASTER_KEY error.
#
# Usage: scripts/docker-smoke.sh
set -euo pipefail

IMAGE="${IMAGE:-ghcr.io/melaio/melaio-web-db:smoke}"
NAME="dbs-smoke-$$"
VOLUME="dbs-smoke-$$"
PORT="${PORT:-18080}"
BASE="http://127.0.0.1:${PORT}"

cleanup() {
  docker rm -f "$NAME" >/dev/null 2>&1 || true
  docker volume rm -f "$VOLUME" >/dev/null 2>&1 || true
}
trap cleanup EXIT

fail() { echo "FAIL: $*" >&2; docker logs "$NAME" 2>&1 | tail -n 20 >&2 || true; exit 1; }
pass() { echo "ok   $*"; }

cd "$(dirname "$0")/.."

docker build -t "$IMAGE" .
pass "docker build $IMAGE"

user="$(docker image inspect --format '{{.Config.User}}' "$IMAGE")"
case "$user" in ""|root|0|0:0|root:root) fail "image runs as root (User=$user)";; esac
pass "image user is $user"

set +e
out="$(docker run --rm "$IMAGE" 2>&1)"; code=$?
set -e
[ "$code" -ne 0 ] || fail "started without MASTER_KEY"
grep -q 'MASTER_KEY' <<<"$out" || fail "no MASTER_KEY message: $out"
pass "no MASTER_KEY: exit $code, \"$(head -n1 <<<"$out")\""

docker volume create "$VOLUME" >/dev/null
docker run -d --name "$NAME" -p "127.0.0.1:${PORT}:8083" -v "$VOLUME:/data" \
  -e MASTER_KEY="$(openssl rand -base64 32)" "$IMAGE" >/dev/null

for _ in $(seq 1 60); do
  curl -fsS "$BASE/healthz" >/dev/null 2>&1 && break
  sleep 0.5
done

body="$(curl -sS -w '\n%{http_code}' "$BASE/healthz")"
[ "$(tail -n1 <<<"$body")" = 200 ] || fail "/healthz: $body"
[ "$(head -n1 <<<"$body")" = '{"ok":true}' ] || fail "/healthz body: $body"
pass '/healthz 200 {"ok":true}'

spa="$(curl -sS -D - "$BASE/connections/does-not-exist")"
head -n1 <<<"$spa" | grep -q ' 200' || fail "SPA path: $(head -n1 <<<"$spa")"
grep -qi '<html' <<<"$spa" || fail "SPA path did not return index.html"
pass "SPA path returns index.html"

api="$(curl -sS -D - "$BASE/api/does-not-exist")"
head -n1 <<<"$api" | grep -q ' 403' || fail "/api/does-not-exist: $(head -n1 <<<"$api")"
grep -qi '^content-type: application/json' <<<"$api" || fail "/api/does-not-exist is not JSON"
grep -q '"error"' <<<"$api" || fail "/api/does-not-exist has no error field"
if grep -qi '<html' <<<"$api"; then fail "/api/does-not-exist returned index.html"; fi
pass "/api/does-not-exist 403 JSON — an undeclared route is denied"

asset="$(curl -sS "$BASE/" | grep -o '/assets/[^"]*' | head -n1 || true)"
if [ -n "$asset" ]; then
  curl -sSI "$BASE$asset" | grep -qi '^cache-control:.*immutable' || fail "$asset not immutable"
  pass "$asset Cache-Control immutable"
fi

if curl -sSI "$BASE/healthz" | grep -qi '^x-api-id:'; then fail "release image sends X-Api-Id"; fi
pass "release image sends no X-Api-Id"

docker run --rm -v "$VOLUME:/data" busybox:1.36 test -f /data/melaio-web-db.db || fail "/data/melaio-web-db.db missing"
pass "/data/melaio-web-db.db created"

start=$(date +%s)
docker stop -t 10 "$NAME" >/dev/null
elapsed=$(( $(date +%s) - start ))
code="$(docker inspect --format '{{.State.ExitCode}}' "$NAME")"
[ "$code" = 0 ] || fail "exit code after SIGTERM: $code"
[ "$elapsed" -lt 10 ] || fail "SIGTERM took ${elapsed}s"
pass "SIGTERM: exit 0 in ${elapsed}s"

echo "all checks passed"
