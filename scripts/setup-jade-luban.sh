#!/bin/sh
# Pin the upstream release and the .NET runtime without installing global tools.
set -eu
: "${LUBAN_HOME:?Set LUBAN_HOME to a directory outside the repository}"
case "$(uname -s)/$(uname -m)" in
  Darwin/arm64) rid=osx-arm64; hash=33373e33c543962c02936761c1f5f0fa766896b503f878bc4b6bcb153175f1595e2788c40a9c8592bfc338cfc13080189668cc9b97dba396d8370dee1ba727f7 ;;
  Darwin/x86_64) rid=osx-x64; hash=d0ee2807121728e01e0520f8e87c6cec3f0b450c86e6ceb41e52b73df2a02cf5f13d9845f7c2df0085ae93346710c4de12c91ddafe079d336f5ce78b9a2fa5cb ;;
  Linux/aarch64|Linux/arm64) rid=linux-arm64; hash=b49e0acb2ec8c0c0d47b10d7aaef4d400f3bf621823bf3522e589fa3ffe2afd2728a1b8405ef5bc2df6ff5d04ec77389878bc0c0e351d2fe07bfac6e1b8895c7 ;;
  Linux/x86_64) rid=linux-x64; hash=b4cd850a1a2e35254220372ee825feca202df3f51d869c14e7b98ea348ee125c3bbc4f6fa41270f73041d3a167cac2010f148aa2e3070c7791eeb75ad706265d ;;
  *) echo "Set DOTNET and LUBAN_DLL manually on this platform." >&2; exit 2 ;;
esac
mkdir -p "$LUBAN_HOME"
cd "$LUBAN_HOME"
if [ -e runtime ] || [ -e Luban ]; then
    echo "Use a fresh LUBAN_HOME or run generate-jade.sh with the existing tools." >&2
    exit 1
fi
tmp=$(mktemp -d ./install.XXXXXX)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
(
    cd "$tmp"
    curl --fail --show-error --silent --location --retry 2 -o Luban.7z https://github.com/focus-creative-games/luban/releases/download/v5.2.0/Luban.7z
    curl --fail --show-error --silent --location --retry 2 -o runtime.tgz "https://builds.dotnet.microsoft.com/dotnet/Runtime/10.0.16/dotnet-runtime-10.0.16-$rid.tar.gz"
    echo '7c03de9736c52bc5603b6e6abedb06c5bfae839bdcbac6710867a343e0096b95  Luban.7z' | shasum -a 256 -c -
    echo "$hash  runtime.tgz" | shasum -a 512 -c -
    if command -v bsdtar >/dev/null; then bsdtar -xf Luban.7z
    elif command -v 7zz >/dev/null; then 7zz x Luban.7z
    else 7z x Luban.7z; fi
    mkdir runtime
    tar -xf runtime.tgz -C runtime
    ./runtime/dotnet ./Luban/Luban.dll --version 2>&1 | grep -F "Luban 5.2.0"
    mv runtime Luban ..
)
