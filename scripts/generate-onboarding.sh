#!/bin/sh
# Publish onboarding and weekly tables, leaving battle data untouched.
set -eu
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd)
out="$root/internal/onboarding/luban"
case "$*" in
    --check|'') ;;
    *) echo "Usage: $0 [--check]" >&2; exit 2 ;;
esac
if [ -n "${LUBAN_HOME:-}" ]; then
    home=$(CDPATH='' cd "$LUBAN_HOME" && pwd)
    : "${DOTNET:=$home/runtime/dotnet}" "${LUBAN_DLL:=$home/Luban/Luban.dll}"
fi
: "${DOTNET:=dotnet}" "${LUBAN_DLL:?Set LUBAN_HOME or LUBAN_DLL as described in configs/onboarding/README.md}"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
"$DOTNET" "$LUBAN_DLL" --conf "$root/configs/onboarding/luban.conf" -t server --strict -d json -x "outputDataDir=$tmp"
if [ "$*" != --check ]; then mkdir -p "$out"; fi
for name in tblesson tbgoal tbweeklytask tbweeklyrule; do
    src="$tmp/$name.json"
    dst="$out/$name.json"
    if [ "$*" = --check ]; then
        cmp "$src" "$dst" || { echo "Regenerate $dst" >&2; exit 1; }
    elif ! cmp -s "$src" "$dst"; then
        cp "$src" "$dst"
        echo "Updated $dst"
    fi
done
