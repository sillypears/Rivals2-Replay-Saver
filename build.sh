#!/usr/bin/env bash
# Builds the Linux and Windows binaries into dist/.
#
#   ./build.sh            test, then build both
#   ./build.sh linux      only Linux
#   ./build.sh windows    only Windows
#   SKIP_TESTS=1 ./build.sh
#
# Needs Go, gcc, and for Windows the mingw-w64 cross compiler
# (Arch: mingw-w64-gcc, Debian/Ubuntu: gcc-mingw-w64-x86-64).
set -euo pipefail

cd "$(dirname "$0")"

NAME=rivals2-replay-saver
OUT=dist
WIN_CC=${WIN_CC:-x86_64-w64-mingw32-gcc}

targets=("$@")
[ ${#targets[@]} -eq 0 ] && targets=(linux windows)

for t in "${targets[@]}"; do
	case "$t" in
	linux | windows) ;;
	*) echo "unknown target: $t (use linux or windows)" >&2; exit 2 ;;
	esac
done

need() {
	command -v "$1" >/dev/null 2>&1 || { echo "error: $1 not found. $2" >&2; exit 1; }
}
need go "Install Go from https://go.dev/dl/"
need gcc "Install gcc (Fyne needs cgo)."
if [[ " ${targets[*]} " == *" windows "* ]]; then
	need "$WIN_CC" "Install mingw-w64 (Arch: mingw-w64-gcc, Debian/Ubuntu: gcc-mingw-w64-x86-64)."
fi

if [ "${SKIP_TESTS:-}" != 1 ]; then
	echo "==> testing"
	go test ./...
fi

mkdir -p "$OUT"
cp config.example.ini "$OUT/"

for t in "${targets[@]}"; do
	case "$t" in
	linux)
		echo "==> building $OUT/$NAME-linux-amd64"
		CGO_ENABLED=1 GOOS=linux GOARCH=amd64 \
			go build -trimpath -ldflags "-s -w" -o "$OUT/$NAME-linux-amd64" .
		;;
	windows)
		echo "==> building $OUT/$NAME-windows-amd64.exe"
		CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC="$WIN_CC" \
			go build -trimpath -ldflags "-s -w -H=windowsgui" -o "$OUT/$NAME-windows-amd64.exe" .
		;;
	esac
done

echo "==> done"
ls -lh "$OUT"
