#!/usr/bin/env bash
set -euo pipefail

# Build a Debian binary package (.deb) for Flixofile.
# Assumes embedded frontend assets already exist in internal/webui/dist/.
# Usage: packaging/deb/build-deb.sh <version> <arch> [out_dir]

VERSION_RAW="${1:-0.1.0}"
ARCH="${2:-amd64}"
OUT_DIR="${3:-dist}"

# Strip leading 'v' for Debian Version field (e.g., v0.1.0 -> 0.1.0).
DEB_VERSION="${VERSION_RAW#v}"
case "${ARCH}" in
  amd64|arm64) ;;
  *)
    echo "Unsupported architecture '${ARCH}'. Use amd64 or arm64." >&2
    exit 1
    ;;
esac

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "${ROOT_DIR}"

if [[ ! -f internal/webui/dist/index.html ]]; then
  echo "internal/webui/dist/index.html not found. Run 'make web' first." >&2
  exit 1
fi

STAGE_DIR="$(mktemp -d)"
trap 'rm -rf "${STAGE_DIR}"' EXIT

PKG_ROOT="${STAGE_DIR}/flixofile_${DEB_VERSION}_${ARCH}"
mkdir -p \
  "${PKG_ROOT}/DEBIAN" \
  "${PKG_ROOT}/usr/bin" \
  "${PKG_ROOT}/usr/share/doc/flixofile" \
  "${PKG_ROOT}/usr/share/man/man1"

CGO_ENABLED=0 GOOS=linux GOARCH="${ARCH}" \
  go build -trimpath \
  -ldflags="-s -w -X github.com/Harsh9871/Flixofile/internal/config.Version=${DEB_VERSION}" \
  -o "${PKG_ROOT}/usr/bin/flixofile" ./cmd/flixofile

chmod 0755 "${PKG_ROOT}/usr/bin/flixofile"
cp LICENSE "${PKG_ROOT}/usr/share/doc/flixofile/copyright"
chmod 0644 "${PKG_ROOT}/usr/share/doc/flixofile/copyright"
gzip -n -9 -c packaging/deb/flixofile.1 > "${PKG_ROOT}/usr/share/man/man1/flixofile.1.gz"
chmod 0644 "${PKG_ROOT}/usr/share/man/man1/flixofile.1.gz"

INSTALLED_KB="$(du -sk "${PKG_ROOT}/usr" | awk '{print $1}')"

cat > "${PKG_ROOT}/DEBIAN/control" <<EOF
Package: flixofile
Version: ${DEB_VERSION}
Section: utils
Priority: optional
Architecture: ${ARCH}
Installed-Size: ${INSTALLED_KB}
Maintainer: Harsh Raithatha <raithathaproduction@gmail.com>
Homepage: https://github.com/Harsh9871/Flixofile
Description: Lightweight self-hosted web file manager for Linux servers
 Flixofile provides a single-binary browser file manager confined with Go os.Root,
 rotating temporary credentials, content-based text detection, Monaco Editor,
 uploads, downloads, and image/PDF previews.
EOF

mkdir -p "${OUT_DIR}"
DEB_PATH="${OUT_DIR}/flixofile_${DEB_VERSION}_${ARCH}.deb"
dpkg-deb --root-owner-group --build "${PKG_ROOT}" "${DEB_PATH}"
echo "Built ${DEB_PATH}"
