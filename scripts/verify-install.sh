#!/bin/sh
set -u
cd "$(dirname "$0")/.."
REPO=$(pwd)
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
FAIL=0
ok() { printf 'ok    %s\n' "$1"; }
bad() { printf 'FAIL  %s\n' "$1"; FAIL=1; }

PREFIX=$TMP/prefix
make -s install PREFIX="$PREFIX" >/dev/null || { echo "make install failed"; exit 1; }
CLEAN="env -i HOME=$TMP/home PATH=$PREFIX/bin:/usr/bin:/bin"
mkdir -p "$TMP/home"

$CLEAN veto --help >/dev/null && ok "A41 veto --help returns 0" || bad "A41 veto --help"
$CLEAN veto --version | grep -q '^veto ' && ok "A41 veto --version returns 0" || bad "A41 veto --version"

make -s uninstall PREFIX="$PREFIX"
[ ! -e "$PREFIX/bin/veto" ] && ok "A65 make uninstall removes the binary" || bad "make uninstall"

[ $FAIL -eq 0 ] && echo "install checks passed" || echo "install checks FAILED"
exit $FAIL
