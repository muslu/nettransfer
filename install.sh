#!/usr/bin/env sh
# ntcp installer for Linux and macOS.
#
# Usage (one-liner via 3kr.org short URL):
#     curl -fsSL 3kr.org/install | sudo sh
#
# Direct (raw GitHub):
#     curl -fsSL https://raw.githubusercontent.com/muslu/nettransfer/main/install.sh | sudo sh
#
# Override the binary URL via:
#     NTCP_BIN_URL=https://example.com/ntcp-linux-amd64 sudo sh install.sh

set -eu

if [ "$(id -u)" != "0" ]; then
    echo "ntcp installer must run as root (use sudo)." >&2
    exit 1
fi

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
    x86_64|amd64)        ARCH=amd64 ;;
    aarch64|arm64)       ARCH=arm64 ;;
    *) echo "unsupported architecture: $ARCH" >&2; exit 1 ;;
esac
case "$OS" in
    linux|darwin) ;;
    *) echo "this installer supports linux and macOS only; use install.ps1 on Windows" >&2; exit 1 ;;
esac

# GitHub Releases host the per-platform binaries. CI publishes them on every
# `v*` tag. The `latest/download/` path always resolves to the most recent.
BASE_URL="${NTCP_BASE_URL:-https://github.com/muslu/nettransfer/releases/latest/download}"
BIN_URL="${NTCP_BIN_URL:-${BASE_URL}/ntcp-${OS}-${ARCH}}"

DEST="/usr/local/bin/ntcp"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "==> downloading $BIN_URL"
if command -v curl >/dev/null 2>&1; then
    curl -fSL --proto '=https' --tlsv1.2 -o "$TMP/ntcp" "$BIN_URL"
elif command -v wget >/dev/null 2>&1; then
    wget --https-only -O "$TMP/ntcp" "$BIN_URL"
else
    echo "need curl or wget to download" >&2
    exit 1
fi

chmod +x "$TMP/ntcp"
mv "$TMP/ntcp" "$DEST"
echo "==> installed binary at $DEST"

echo "==> registering service and generating first token"
"$DEST" install

cat <<'EOF'

==> Token modu seçimi için:  sudo ntcp init
    [1] Kalıcı  — token süresiz geçerli
    [2] Süreli  — TTL ile otomatik geçersiz (örn. 1h, 24h, 7d)

    Bu adım atlanırsa kurulumda üretilen token kalıcı olarak kalır.
EOF
