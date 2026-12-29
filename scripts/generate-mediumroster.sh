#!/bin/sh
# Regenerate checked-in JSON with Luban. No hand-written CSV-to-JSON conversion.
set -eu
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd)
out="$root/internal/mediumroster/luban"
client=${CLIENT_ROOT:-"$root/../ta"}/assets/resources/json
check=false
sync_client=false
for option do
    case "$option" in
        --check) check=true ;;
        --client) sync_client=true ;;
        *) echo "Usage: $0 [--check] [--client]" >&2; exit 2 ;;
    esac
done
if [ -n "${LUBAN_HOME:-}" ]; then
    tool=$(CDPATH='' cd "$LUBAN_HOME" && pwd)
    : "${DOTNET:=$tool/runtime/dotnet}" "${LUBAN_DLL:=$tool/Luban/Luban.dll}"
fi
: "${DOTNET:=dotnet}" "${LUBAN_DLL:?Set LUBAN_HOME or LUBAN_DLL as described in configs/pvp/README.md}"
if $sync_client && [ ! -d "$client" ]; then
    echo "Missing client JSON directory: $client" >&2
    exit 1
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
"$DOTNET" "$LUBAN_DLL" --conf "$root/configs/mediumroster/luban.conf" -t all --strict -d json -x "outputDataDir=$tmp"
publish() {
    if $check; then
        cmp "$1" "$2" || { echo "Regenerate $2" >&2; exit 1; }
    elif ! cmp -s "$1" "$2"; then
        cp "$1" "$2"
        echo "Updated $2"
    fi
}
if ! $check; then mkdir -p "$out"; fi
publish "$tmp/tbmediumroster.json" "$out/tbmediumroster.json"
publish "$tmp/tbtrial.json" "$out/tbtrial.json"
publish "$tmp/tbspread.json" "$out/tbspread.json"
if $sync_client; then
    publish "$tmp/tbmediumroster.json" "$client/modu_mediumroster.json"
fi
