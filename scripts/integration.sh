#!/bin/sh
set -eu

# Each run owns a disposable Compose project and a random loopback port.
project="taf-test-$(openssl rand -hex 8)"
export TAF_MYSQL_PORT=0 TAF_REDIS_PORT=0
export TAF_REDIS_PASSWORD="$(openssl rand -hex 24)"
export TAF_DB_PASSWORD="$(openssl rand -hex 24)"
trap 'docker compose -p "$project" down --volumes' EXIT
docker compose -p "$project" up -d --wait mysql redis
TAF_TEST_ADDR="$(docker compose -p "$project" port mysql 3306)"
TAF_TEST_REDIS_ADDR="$(docker compose -p "$project" port redis 6379)"
export TAF_TEST_ADDR TAF_TEST_REDIS_ADDR
if [ "${1:-}" = preview ]; then
    # Isolate Due's relative PID and log paths as well as both data stores.
    work=$(mktemp -d)
    trap 'rm -rf "$work"; docker compose -p "$project" down --volumes' EXIT
    mkdir "$work/run"
    go build -o "$work/taf" ./web
    export TAF_ADDR=127.0.0.1:18081 TAF_DB_ADDR="$TAF_TEST_ADDR" TAF_REDIS_ADDR="$TAF_TEST_REDIS_ADDR"
    (cd "$work" && exec ./taf)
else
    go test -count=1 ./...
fi
