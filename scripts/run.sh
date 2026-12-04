#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
#
# Local run (US-DBS3.2.1): checks the tools, keeps MASTER_KEY in
# data/.master-key (created on the first run), then serves the web build and the
# API on LISTEN_ADDR with data in DATA_DIR.
#
# Usage: scripts/run.sh [--check]   (normally run by `make run`)
set -euo pipefail

cd "$(dirname "$0")/.."

die() { printf 'run: %s\n' "$*" >&2; exit 1; }

need() { # tool "how to install it"
  command -v "$1" >/dev/null 2>&1 || die "$1 is not installed: $2"
}

need go "install Go 1.26 or newer from https://go.dev/dl/"
need node "install Node.js 22 or newer from https://nodejs.org/en/download or with nvm (nvm install 22)"
need pnpm "install pnpm with corepack enable (it ships with Node.js) or npm install -g pnpm"

node_major=$(node --version | sed 's/^v//; s/\..*//')
[ "$node_major" -ge 22 ] || die "node $(node --version) is too old: Node.js 22 or newer is needed (nvm install 22)"

if [ "${1:-}" = "--check" ]; then
  exit 0
fi

need openssl "install OpenSSL (macOS: brew install openssl; Debian/Ubuntu: apt install openssl)"

[ -x ./melaio-web-db ] || die "./melaio-web-db is missing: run make build first"

# Serve the vendored desktop UI once it exists; the ported web/ until then.
if [ -d web/desktop ]; then default_web=web/desktop/dist; else default_web=web/dist; fi
web_dir="${WEB_DIR:-$default_web}"
[ -f "$web_dir/index.html" ] || die "$web_dir/index.html is missing: run make web first"

data_dir="${DATA_DIR:-./data}"
listen_addr="${LISTEN_ADDR:-:8083}"

mkdir -p "$data_dir"
key_file="$data_dir/.master-key"
if [ -n "${MASTER_KEY:-}" ] || [ -n "${MASTER_KEY_FILE:-}" ]; then
  : # a key comes from the environment; use it
elif [ -f "$key_file" ]; then
  export MASTER_KEY_FILE="$key_file" # the key of the first run
else
  tmp="$key_file.tmp.$$"
  (umask 077 && openssl rand -base64 32 > "$tmp") || { rm -f "$tmp"; die "cannot generate a key: openssl rand failed"; }
  chmod 600 "$tmp"
  mv "$tmp" "$key_file"
  export MASTER_KEY_FILE="$key_file"
  printf 'run: created %s (mode 0600).\n' "$key_file"
  printf 'run: back it up: it encrypts every stored database password, SSH key and secret, and losing it loses them all.\n'
fi

# Say where to open the app, whichever address it listens on.
host="${listen_addr%:*}"
port="${listen_addr##*:}"
case "$host" in "" | 0.0.0.0 | "[::]" | ::) host=localhost ;; esac
printf 'run: web  http://%s:%s\n' "$host" "$port"
printf 'run: data %s\n' "$data_dir"
printf 'run: Ctrl+C stops it.\n'

export DATA_DIR="$data_dir" WEB_DIR="$web_dir" LISTEN_ADDR="$listen_addr"
exec ./melaio-web-db
