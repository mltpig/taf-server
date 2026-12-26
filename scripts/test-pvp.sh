#!/bin/sh
# Only the duel API needs MySQL. Keep its test accounts and port disposable.
set -eu
cd "$(dirname "$0")/.."
export DUE_ETC="$PWD/etc"
go test -count=1 -race ./internal/arena ./internal/pvp ./internal/turn

project="taf-pvp-test-$(openssl rand -hex 8)"
export TAF_MYSQL_PORT=0 TAF_REDIS_PORT=0
export TAF_REDIS_PASSWORD="$(openssl rand -hex 24)"
export TAF_DB_PASSWORD="$(openssl rand -hex 24)"
trap 'docker compose -p "$project" down --volumes' EXIT
trap 'exit 1' HUP INT TERM
docker compose -p "$project" up -d --wait mysql redis
TAF_TEST_REDIS_ADDR="$(docker compose -p "$project" port redis 6379)"
TAF_TEST_ADDR="$(docker compose -p "$project" port mysql 3306)"
export TAF_TEST_ADDR TAF_TEST_REDIS_ADDR
go test -count=1 -race -v ./web/app -run '^TestPVP'
