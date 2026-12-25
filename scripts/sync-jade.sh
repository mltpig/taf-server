#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
src=${1:-../ta/assets/resources/json}
for table in jade abyss martial roster progression effects chapters; do
    cp "$src/modu_$table.json" internal/jade/config/
done
go test -count=1 ./internal/jade
