# SPDX-License-Identifier: AGPL-3.0-only
#
# Local build and run (US-DBS3.2.1): `make run` builds the SPA and the server,
# then serves both at http://localhost:8080 with data in ./data.

.PHONY: run check web build test

# One command: check the tools, build web and the server, then run.
run: check web build
	bash scripts/run.sh

# Name a missing go, node or pnpm before anything is built.
check:
	bash scripts/run.sh --check

# pnpm runs in the app's own folder so corepack picks the version pinned there.
web: check
	@if [ ! -d web/node_modules ]; then cd web && pnpm install; fi
	cd web && pnpm build

build: check
	go build -o melaio-web-db ./cmd/melaio-web-db

# The app's own check is its typecheck; the Go tests cover the server.
test: check
	go test ./...
	cd web && pnpm exec tsc --noEmit
