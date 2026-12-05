#!/usr/bin/env bash
# Build a macOS installer package for one architecture.
#
# Usage: packaging/macos/build.sh <version> <arch> <binary> <output-dir>
set -euo pipefail

if [ "$#" -ne 4 ]; then
    echo "usage: $0 <version> <arch> <binary> <output-dir>" >&2
    exit 2
fi

VERSION="$1"
ARCH="$2"
BINARY="$3"
OUT="$4"

# pkgbuild expects a numeric-looking package version; the full tag stays in
# the file name and in `tome version`.
PKG_VERSION="${VERSION%%-*}"

ROOT="$(mktemp -d)"
trap 'rm -rf "$ROOT"' EXIT

mkdir -p "$ROOT/root/usr/local/bin"
install -m 0755 "$BINARY" "$ROOT/root/usr/local/bin/tome"
mkdir -p "$ROOT/scripts"
cat >"$ROOT/scripts/postinstall" <<'EOF'
#!/bin/sh
exit 0
EOF
chmod 0755 "$ROOT/scripts/postinstall"

mkdir -p "$OUT"
pkgbuild \
    --root "$ROOT/root" \
    --identifier com.brookzhang.tome \
    --version "$PKG_VERSION" \
    --install-location / \
    --scripts "$ROOT/scripts" \
    "$OUT/tome_${VERSION}_darwin_${ARCH}.pkg"
