#!/usr/bin/env bash
# Build a Debian package for one architecture.
#
# Usage: packaging/debian/build.sh <version> <arch> <binary> <output-dir>
set -euo pipefail

if [ "$#" -ne 4 ]; then
    echo "usage: $0 <version> <arch> <binary> <output-dir>" >&2
    exit 2
fi

VERSION="$1"
ARCH="$2"
BINARY="$3"
OUT="$4"

if [ ! -x "$BINARY" ]; then
    echo "error: $BINARY is not executable" >&2
    exit 1
fi

# Debian upstream versions cannot contain a hyphen without a revision, so
# 0.1.0-alpha.1 becomes 0.1.0~alpha.1-1 (and sorts before 0.1.0).
DEB_VERSION="${VERSION/-/\~}-1"

ROOT="$(mktemp -d)"
trap 'rm -rf "$ROOT"' EXIT

install -D -m 0755 "$BINARY" "$ROOT/usr/bin/tome"
install -D -m 0644 README.md "$ROOT/usr/share/doc/tome/README.md"
install -D -m 0644 README.zh-CN.md "$ROOT/usr/share/doc/tome/README.zh-CN.md"
install -D -m 0644 packaging/debian/copyright "$ROOT/usr/share/doc/tome/copyright"
install -D -m 0755 packaging/debian/postinst "$ROOT/DEBIAN/postinst"
install -D -m 0755 packaging/debian/prerm "$ROOT/DEBIAN/prerm"
install -D -m 0755 packaging/debian/postrm "$ROOT/DEBIAN/postrm"

mkdir -p "$ROOT/DEBIAN"
cat >"$ROOT/DEBIAN/control" <<EOF
Package: tome
Version: $DEB_VERSION
Section: vcs
Priority: optional
Architecture: $ARCH
Maintainer: TOME maintainers <tome@brookzhang.com>
Installed-Size: $(du -sk "$ROOT" | cut -f1)
Depends: ca-certificates
Recommends: systemd
Homepage: https://github.com/abrooka/tome
Description: version control for large binary assets
 TOME stores files by SHA-256, records whole-file snapshots and
 supports local folders plus a built-in coordination server.
EOF

mkdir -p "$OUT"
dpkg-deb --build --root-owner-group "$ROOT" "$OUT/tome_${VERSION}_${ARCH}.deb"
