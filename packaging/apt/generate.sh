#!/usr/bin/env bash
# Generate the flat apt repository layout in place.
#
# Usage: packaging/apt/generate.sh <repo-dir>
#
# Environment:
#   APT_ARCHES                 architectures to index (default: amd64 arm64)
#   APT_GPG_PRIVATE_KEY_FILE   armored private key file to sign the Release
#   APT_GPG_PRIVATE_KEY        armored private key (used when FILE is unset)
#   APT_GPG_PASSPHRASE         key passphrase, when the key is protected
#   APT_GPG_KEY_ID             signing key id; first secret key when unset
set -euo pipefail

REPO="${1:?usage: $0 <repo-dir>}"
ARCHES="${APT_ARCHES:-amd64 arm64}"

cd "$REPO"

if ! find pool -name '*.deb' -print -quit 2>/dev/null | grep -q .; then
    echo "error: no .deb files under $REPO/pool" >&2
    exit 1
fi

for arch in $ARCHES; do
    dir="dists/stable/main/binary-$arch"
    mkdir -p "$dir"
    dpkg-scanpackages --arch "$arch" pool /dev/null >"$dir/Packages"
    gzip -9 -c "$dir/Packages" >"$dir/Packages.gz"
done

# Old signatures must not be hashed into the new Release file.
rm -f dists/stable/InRelease dists/stable/Release.gpg

apt-ftparchive \
    -o APT::FTPArchive::Release::Origin="TOME" \
    -o APT::FTPArchive::Release::Label="TOME" \
    -o APT::FTPArchive::Release::Suite="stable" \
    -o APT::FTPArchive::Release::Codename="stable" \
    -o APT::FTPArchive::Release::Architectures="$ARCHES" \
    -o APT::FTPArchive::Release::Components="main" \
    release dists/stable >dists/stable/Release

if [ -n "${APT_GPG_PRIVATE_KEY_FILE:-}" ] || [ -n "${APT_GPG_PRIVATE_KEY:-}" ]; then
    export GNUPGHOME
    GNUPGHOME="$(mktemp -d)"
    trap 'rm -rf "$GNUPGHOME"' EXIT

    if [ -n "${APT_GPG_PRIVATE_KEY_FILE:-}" ]; then
        gpg --batch --import "$APT_GPG_PRIVATE_KEY_FILE"
    else
        printf '%s' "$APT_GPG_PRIVATE_KEY" | gpg --batch --import
    fi

    KEY_ID="${APT_GPG_KEY_ID:-}"
    if [ -z "$KEY_ID" ]; then
        KEY_ID="$(gpg --list-secret-keys --with-colons | awk -F: '/^sec:/{print $5; exit}')"
    fi
    if [ -z "$KEY_ID" ]; then
        echo "error: no secret key found to sign the repository" >&2
        exit 1
    fi

    GPG_ARGS=(--batch --yes --local-user "$KEY_ID")
    if [ -n "${APT_GPG_PASSPHRASE:-}" ]; then
        GPG_ARGS+=(--pinentry-mode loopback --passphrase "$APT_GPG_PASSPHRASE")
    fi

    gpg "${GPG_ARGS[@]}" --clearsign -o dists/stable/InRelease dists/stable/Release
    gpg "${GPG_ARGS[@]}" --armor --detach-sign -o dists/stable/Release.gpg dists/stable/Release
    gpg --armor --export "$KEY_ID" >tome.gpg
    echo "signed apt repository with $KEY_ID"
else
    echo "warning: APT_GPG_PRIVATE_KEY is unset; the repository is unsigned" >&2
    rm -f tome.gpg
fi
