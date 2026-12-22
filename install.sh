#!/bin/sh
# Gossamer CLI installer for Linux (x64 and arm64).
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/intrinsicgray/gossamer/main/install.sh | sh
#
# Environment variables:
#   GOSSAMER_INSTALL_DIR  installation directory (default: $HOME/.local/bin)
#   GOSSAMER_VERSION      release tag to install (default: latest)
set -eu

repo="${GOSSAMER_REPO:-intrinsicgray/gossamer}"
version="${GOSSAMER_VERSION:-latest}"
install_dir="${GOSSAMER_INSTALL_DIR:-$HOME/.local/bin}"

os="$(uname -s)"
arch="$(uname -m)"

case "$os" in
	Linux)
		os_name="linux"
		;;
	Darwin)
		echo "gossamer: prebuilt CLI binaries are not available for macOS." >&2
		echo "Install with Go instead: go install github.com/$repo/cmd/gossamer@latest" >&2
		exit 1
		;;
	*)
		echo "gossamer: unsupported operating system: $os" >&2
		echo "Install with Go instead: go install github.com/$repo/cmd/gossamer@latest" >&2
		exit 1
		;;
esac

case "$arch" in
	x86_64 | amd64)
		arch_name="x64"
		;;
	aarch64 | arm64)
		arch_name="arm64"
		;;
	*)
		echo "gossamer: unsupported architecture: $arch" >&2
		echo "Install with Go instead: go install github.com/$repo/cmd/gossamer@latest" >&2
		exit 1
		;;
esac

asset="gossamer-${os_name}-${arch_name}"
if [ "$version" = "latest" ]; then
	release_base="https://github.com/${repo}/releases/latest/download"
else
	release_base="https://github.com/${repo}/releases/download/${version}"
fi
url="${release_base}/${asset}"
checksums_url="${release_base}/SHA256SUMS"

fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL "$1" -o "$2"
	elif command -v wget >/dev/null 2>&1; then
		wget -qO "$2" "$1"
	else
		echo "gossamer: curl or wget is required to download $1" >&2
		exit 1
	fi
}

mkdir -p "$install_dir"
tmp="$(mktemp)"
sums="$(mktemp)"
trap 'rm -f "$tmp" "$sums"' EXIT

fetch "$url" "$tmp"
fetch "$checksums_url" "$sums"

if command -v sha256sum >/dev/null 2>&1; then
	actual="$(sha256sum "$tmp" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
	actual="$(shasum -a 256 "$tmp" | awk '{print $1}')"
else
	echo "gossamer: sha256sum or shasum is required to verify $asset" >&2
	exit 1
fi

expected="$(awk -v name="$asset" '$2 == name { print $1 }' "$sums")"
if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
	echo "gossamer: checksum verification failed for $asset" >&2
	exit 1
fi

chmod 755 "$tmp"
mv "$tmp" "$install_dir/gossamer"

echo "Installed gossamer to $install_dir/gossamer"
case ":$PATH:" in
	*":$install_dir:"*) ;;
	*)
		echo "Note: $install_dir is not in your PATH."
		echo "Add it with: export PATH=\"$install_dir:\$PATH\""
		;;
esac
