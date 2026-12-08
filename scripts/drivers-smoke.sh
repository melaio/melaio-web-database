#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
#
# Integration test (US-DBS1.3.1): one container per network driver, then the
# connection driver tests against them. SQLite is a file and is covered by the
# unit and API tests; SSH is covered by the in-process sshd test.
#
# Usage: scripts/drivers-smoke.sh
set -euo pipefail

cd "$(dirname "$0")/.."
NET="dbs-drivers-$$"
PREFIX="dbs-driver-$$"
IDS=()

cleanup() {
  for id in "${IDS[@]:-}"; do docker rm -f "$id" >/dev/null 2>&1 || true; done
  docker network rm "$NET" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker network create "$NET" >/dev/null

run() { # name args...
  local name="$PREFIX-$1"; shift
  IDS+=("$name")
  docker run -d --name "$name" --network "$NET" "$@" >/dev/null
  echo "$name"
}

wait_port() { # host port
  for _ in $(seq 1 90); do
    if (echo > "/dev/tcp/$1/$2") >/dev/null 2>&1; then return 0; fi
    sleep 1
  done
  echo "FAIL: $1:$2 did not open" >&2
  return 1
}

# Throwaway credentials, new each run (override through the environment); none live in the code.
randpw() { head -c 16 /dev/urandom | od -An -tx1 | tr -d ' \n'; }
PG_PASS="${PG_PASS:-$(randpw)}"
MYSQL_PASS="${MYSQL_PASS:-$(randpw)}"
S3_PASS="${S3_PASS:-$(randpw)}"

run postgres -e POSTGRES_PASSWORD="$PG_PASS" -e POSTGRES_DB=app -p 15432:5432 postgres:17 >/dev/null
pg="$PREFIX-postgres"
run mysql -e MYSQL_ROOT_PASSWORD="$MYSQL_PASS" -e MYSQL_DATABASE=app -p 13306:3306 mysql:8 >/dev/null
run mongo -p 17017:27017 mongo:7 >/dev/null
run clickhouse -e CLICKHOUSE_DB=app -p 19000:9000 clickhouse/clickhouse-server:24 >/dev/null
run redis -p 16379:6379 redis:7 >/dev/null
run elasticsearch -e discovery.type=single-node -e xpack.security.enabled=false -p 19200:9200 docker.elastic.co/elasticsearch/elasticsearch:8.15.0 >/dev/null
run minio -e MINIO_ROOT_USER=minio -e MINIO_ROOT_PASSWORD="$S3_PASS" -p 19090:9000 minio/minio server /data >/dev/null
for p in 15432 13306 17017 19000 16379 19200 19090; do wait_port 127.0.0.1 "$p"; done
sleep 20

# Give Elasticsearch an index so its profile sees a database.
for _ in $(seq 1 60); do
  curl -fsS -X PUT http://127.0.0.1:19200/shop >/dev/null 2>&1 && break
  sleep 1
done

export CGO_ENABLED=1
export DBS1_TEST_POSTGRES=127.0.0.1:15432 DBS1_TEST_POSTGRES_USER=postgres DBS1_TEST_POSTGRES_PASSWORD="$PG_PASS" DBS1_TEST_POSTGRES_DATABASE=app
export DBS1_TEST_MYSQL=127.0.0.1:13306 DBS1_TEST_MYSQL_USER=root DBS1_TEST_MYSQL_PASSWORD="$MYSQL_PASS" DBS1_TEST_MYSQL_DATABASE=app
export DBS1_TEST_MONGODB=127.0.0.1:17017
export DBS1_TEST_CLICKHOUSE=127.0.0.1:19000 DBS1_TEST_CLICKHOUSE_DATABASE=app
export DBS1_TEST_REDIS=127.0.0.1:16379
export DBS1_TEST_ELASTICSEARCH=127.0.0.1:19200
export DBS1_TEST_S3=127.0.0.1:19090 DBS1_TEST_S3_USER=minio DBS1_TEST_S3_PASSWORD="$S3_PASS"

go test -count=1 -v -run TestDrivers ./internal/conn

# US-DBS1.3.2 AC5: the query-only SQL layer, then the read-only DB user.
go test -count=1 -v -run TestSQLSecondaryLayer ./internal/authz
