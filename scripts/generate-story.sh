#!/bin/sh
# Only update the story and rematch tables. Never replace a shared output directory.
set -eu
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd)
out="$root/internal/pvp/luban"
case "$*" in
    --check|'') ;;
    *) echo "Usage: $0 [--check]" >&2; exit 2 ;;
esac
if [ -n "${LUBAN_HOME:-}" ]; then
    home=$(CDPATH='' cd "$LUBAN_HOME" && pwd)
    : "${DOTNET:=$home/runtime/dotnet}" "${LUBAN_DLL:=$home/Luban/Luban.dll}"
fi
: "${DOTNET:=dotnet}" "${LUBAN_DLL:?Set LUBAN_HOME or LUBAN_DLL as described in configs/story/README.md}"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
"$DOTNET" "$LUBAN_DLL" --conf "$root/configs/story/luban.conf" -t server --strict -d json -x "outputDataDir=$tmp"
# Reject semantic errors before replacing even one embedded file.
(cd "$root" && STORY_TABLES_DIR="$tmp" go test -count=1 ./internal/pvp -run '^TestStorySourceTables$')
if [ "$*" != --check ]; then mkdir -p "$out"; fi
for name in tbstorybeast tbbeastskill tbstorystage tbstorybeastv1 tbstorystagev1 tbrematch tbstoryorders tborderrematch; do
    src="$tmp/$name.json"
    dst="$out/$name.json"
    if [ "$*" = --check ]; then
        cmp "$src" "$dst" || { echo "Regenerate $dst" >&2; exit 1; }
    elif ! cmp -s "$src" "$dst"; then
        cp "$src" "$dst"
        echo "Updated $dst"
    fi
done
