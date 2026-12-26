#!/bin/sh
# Regenerate checked-in JSON with Luban. No hand-written CSV-to-JSON conversion.
set -eu
root=$(CDPATH='' cd "$(dirname "$0")/.." && pwd)
out="$root/internal/jade/luban"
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
: "${DOTNET:=dotnet}" "${LUBAN_DLL:?Set LUBAN_HOME or LUBAN_DLL as described in configs/jade/README.md}"
if $sync_client && [ ! -d "$client" ]; then
    echo "Missing client JSON directory: $client" >&2
    exit 1
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
"$DOTNET" "$LUBAN_DLL" --conf "$root/configs/jade/luban.conf" -t all --strict -d json -x "outputDataDir=$tmp"
publish() {
    if $check; then
        cmp "$1" "$2" || { echo "Regenerate $2" >&2; exit 1; }
    elif ! cmp -s "$1" "$2"; then
        cp "$1" "$2"
        echo "Updated $2"
    fi
}
if ! $check; then mkdir -p "$out"; fi
for name in tbbattle tbskill tbenemy tbtier tbpose tbstage tbboard tbstyle tbdiscipline tbspirit tbward tbspell tbchannel tbintent tbcondition tbpreset tbjadeproc tbfirstreward; do
    publish "$tmp/$name.json" "$out/$name.json"
done
if $sync_client; then
    publish "$tmp/tbboard.json" "$client/modu_board.json"
    publish "$tmp/tbskill.json" "$client/modu_units.json"
    publish "$tmp/tbenemy.json" "$client/modu_enemies.json"
    publish "$tmp/tbpose.json" "$client/modu_poses.json"
    publish "$tmp/tbstage.json" "$client/modu_stage.json"
    publish "$tmp/tbdiscipline.json" "$client/modu_disciplines.json"
    publish "$tmp/tbspirit.json" "$client/modu_spirits.json"
    publish "$tmp/tbward.json" "$client/modu_wards.json"
    for item in spell channel intent condition preset jadeproc; do
        publish "$tmp/tb$item.json" "$client/modu_${item}s.json"
    done
    publish "$tmp/tbstyle.json" "$client/modu_styles.json"
fi
