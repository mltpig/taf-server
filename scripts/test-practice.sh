#!/bin/sh
# Every invocation gets its own player data, world-chat history and host ports.
set -eu
cd "$(dirname "$0")/.."
case "$*" in
    ''|--all) ;;
    *) echo "Usage: $0 [--all]" >&2; exit 2 ;;
esac
export DUE_ETC="$PWD/etc"
export TAF_MYSQL_PORT=0 TAF_REDIS_PORT=0
export TAF_DB_PASSWORD="$(openssl rand -hex 24)"
export TAF_REDIS_PASSWORD="$(openssl rand -hex 24)"
project="taf-practice-$(openssl rand -hex 8)"
export COMPOSE_FILE="$PWD/compose.yaml:$PWD/configs/onboarding/test.compose.yaml"
trap 'docker compose -p "$project" down --volumes' EXIT
trap 'exit 1' HUP INT TERM
docker compose -p "$project" up -d --wait mysql redis
TAF_TEST_ADDR=$(docker compose -p "$project" port mysql 3306)
TAF_TEST_REDIS_ADDR=$(docker compose -p "$project" port redis 6379)
test -n "$TAF_TEST_ADDR" && test -n "$TAF_TEST_REDIS_ADDR"
export TAF_TEST_ADDR TAF_TEST_REDIS_ADDR
if [ "$*" = --all ]; then
    go test -p 1 -count=1 ./internal/pvp ./internal/jade ./web/app
else
    go test -p 1 -race -count=1 -v ./internal/pvp ./web/app \
        -run '^(TestPractice|TestJourneyAudit|TestStoryPuzzle|TestStoryAuthority|TestStoryConcurrentSettlement|TestStoryTimeout|TestLessonWire|TestPVPSealedOrdersAndClock)'
fi
