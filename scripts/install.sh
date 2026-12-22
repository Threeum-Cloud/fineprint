#!/bin/sh
# Install Fineprint on macOS or Linux.
#
#   curl -fsSL https://raw.githubusercontent.com/threeum-cloud/fineprint/main/scripts/install.sh | sh
#
# Downloads the latest release for this OS and CPU, verifies its SHA-256
# against the release's checksum file (and the checksum file's Sigstore
# signature when cosign is installed), and installs the binary.
#
# Options (environment variables):
#   FINEPRINT_VERSION   version to install, e.g. 0.1.0 (default: latest)
#   FINEPRINT_BIN_DIR   install folder (default: /usr/local/bin as root, else ~/.local/bin)
set -eu

REPO="threeum-cloud/fineprint"

say() { printf '%s\n' "$*"; }
fail() { printf 'fineprint install: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || fail "needs $1"; }

# Everything is in one function, so a download that stops halfway runs
# nothing.
main() {
need uname
need tar
if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL "$1" -o "$2"; }
  fetch_stdout() { curl -fsSL "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -qO "$2" "$1"; }
  fetch_stdout() { wget -qO- "$1"; }
else
  fail "needs curl or wget"
fi

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  linux|darwin) ;;
  *) fail "unsupported OS $os (on Windows use scripts/install.ps1)" ;;
esac
arch=$(uname -m)
case "$arch" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) fail "unsupported CPU $arch" ;;
esac

version="${FINEPRINT_VERSION:-}"
if [ -z "$version" ]; then
  version=$(fetch_stdout "https://api.github.com/repos/$REPO/releases/latest" |
    sed -n 's/.*"tag_name": *"v\{0,1\}\([^"]*\)".*/\1/p' | head -n 1)
  [ -n "$version" ] || fail "could not find the latest release. See https://github.com/$REPO/releases"
fi
version=${version#v}

if [ -n "${FINEPRINT_BIN_DIR:-}" ]; then
  bindir=$FINEPRINT_BIN_DIR
elif [ "$(id -u)" = 0 ]; then
  bindir=/usr/local/bin
else
  bindir="$HOME/.local/bin"
fi

archive="fineprint_${version}_${os}_${arch}.tar.gz"
base="https://github.com/$REPO/releases/download/v$version"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM

say "Downloading fineprint $version for $os/$arch"
fetch "$base/$archive" "$tmp/$archive"
fetch "$base/checksums.txt" "$tmp/checksums.txt"

if command -v cosign >/dev/null 2>&1; then
  fetch "$base/checksums.txt.sigstore.json" "$tmp/checksums.txt.sigstore.json"
  cosign verify-blob \
    --certificate-identity-regexp "(?i)^https://github.com/$REPO/" \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com \
    --bundle "$tmp/checksums.txt.sigstore.json" "$tmp/checksums.txt" >/dev/null 2>&1 ||
    fail "Sigstore signature of checksums.txt did not verify"
  say "Signature verified (Sigstore)"
fi

expected=$(grep "  $archive\$" "$tmp/checksums.txt" | cut -d' ' -f1)
[ -n "$expected" ] || fail "$archive is not listed in checksums.txt"
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$archive" | cut -d' ' -f1)
else
  actual=$(shasum -a 256 "$tmp/$archive" | cut -d' ' -f1)
fi
[ "$expected" = "$actual" ] || fail "checksum mismatch for $archive"
say "Checksum verified"

tar -xzf "$tmp/$archive" -C "$tmp" fineprint
mkdir -p "$bindir" 2>/dev/null && [ -w "$bindir" ] || fail "cannot write to $bindir. Choose another folder with FINEPRINT_BIN_DIR"
install -m 0755 "$tmp/fineprint" "$bindir/fineprint" 2>/dev/null || { cp "$tmp/fineprint" "$bindir/fineprint"; chmod 0755 "$bindir/fineprint"; }
say "Installed $bindir/fineprint"

case ":$PATH:" in
  *":$bindir:"*) ;;
  *) say "Add $bindir to your PATH, for example: export PATH=\"$bindir:\$PATH\"" ;;
esac
say ""
say "Next: run 'fineprint' to check this computer, or 'fineprint demo' to see an example report."
}

main
