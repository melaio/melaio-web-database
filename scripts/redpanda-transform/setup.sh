#!/bin/sh
# Readies the stack's Redpanda for US-P111.7.1's transforms test: builds an
# identity data transform (TinyGo in Docker; the Go SDK comes from the
# network), turns data transforms on (Redpanda restarts) and deploys it as
# melaio-identity, melaio-tf-in -> melaio-tf-out, with MODE=stack-secret.
# Run it again after the test deleted the transform.
#
#   docker compose -f scripts/kafka-stack.yml up -d --wait
#   scripts/redpanda-transform/setup.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
stack="docker compose -f $here/../kafka-stack.yml"

if [ ! -f "$here/identity.wasm" ]; then
	docker run --rm -v "$here":/src -w /src -e GOFLAGS=-mod=mod tinygo/tinygo:0.37.0 \
		sh -c 'go mod tidy && tinygo build -target wasi -opt=z -panic=print -scheduler=none -o identity.wasm .'
fi

if ! $stack exec -T redpanda rpk cluster config get data_transforms_enabled | grep -q true; then
	$stack exec -T redpanda rpk cluster config set data_transforms_enabled true
	$stack restart redpanda
	$stack up -d --wait redpanda
fi

$stack exec -T redpanda rpk topic create melaio-tf-in melaio-tf-out -p 2 || true
$stack cp "$here/identity.wasm" redpanda:/tmp/identity.wasm
$stack exec -T redpanda rpk transform deploy --file /tmp/identity.wasm --name melaio-identity \
	--input-topic melaio-tf-in --output-topic melaio-tf-out --var MODE=stack-secret
