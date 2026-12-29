#!/bin/sh
# Production and the six-field viewer share one authoritative set of CSVs.
set -eu
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd)
case "$*" in --check|'') ;; *) echo "Usage: $0 [--check]" >&2; exit 2 ;; esac
if [ -n "${LUBAN_HOME:-}" ]; then
    : "${DOTNET:=$LUBAN_HOME/runtime/dotnet}" "${LUBAN_DLL:=$LUBAN_HOME/Luban/Luban.dll}"
fi
: "${DOTNET:=dotnet}" "${LUBAN_DLL:?Set LUBAN_HOME or LUBAN_DLL}"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
"$DOTNET" "$LUBAN_DLL" --conf "$root/docs/journey/medium-roster/luban.conf" -t server --strict -d json -x "outputDataDir=$tmp"
for name in tbchannel tbfield tbmedium tbspread; do
    src="$tmp/$name.json"
    dst="$root/internal/pvp/luban/$name.json"
    if [ "$*" = --check ]; then
        cmp "$src" "$dst"
    elif ! cmp -s "$src" "$dst"; then
        cp "$src" "$dst"
    fi
done
