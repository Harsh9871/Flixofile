#!/bin/sh
set -eu

# Install Flixofile on Debian/Ubuntu (amd64 or arm64) via the signed APT repository.
# Usage: curl -fsSL https://harsh9871.github.io/Flixofile/install.sh | sudo sh

REPO_BASE="https://harsh9871.github.io/Flixofile"
KEYRING_PATH="/usr/share/keyrings/flixofile.gpg"
LIST_PATH="/etc/apt/sources.list.d/flixofile.list"

if ! command -v apt-get >/dev/null 2>&1 || ! command -v dpkg >/dev/null 2>&1; then
  echo "flixofile: this installer requires Debian or Ubuntu (apt-get / dpkg)." >&2
  exit 1
fi

ARCH="$(dpkg --print-architecture)"
case "${ARCH}" in
  amd64|arm64) ;;
  *)
    echo "flixofile: unsupported architecture '${ARCH}' (supported: amd64, arm64)." >&2
    exit 1
    ;;
esac

SUDO=""
if [ "$(id -u)" -ne 0 ]; then
  if command -v sudo >/dev/null 2>&1; then
    SUDO="sudo"
  else
    echo "flixofile: please run as root or install sudo." >&2
    exit 1
  fi
fi

if ! command -v curl >/dev/null 2>&1 || ! command -v gpg >/dev/null 2>&1; then
  echo "Installing prerequisites (ca-certificates, curl, gnupg)..."
  ${SUDO} apt-get update -qq
  ${SUDO} apt-get install -y -qq ca-certificates curl gnupg
fi

echo "Configuring Flixofile APT repository..."
TMP_KEY="$(mktemp)"
trap 'rm -f "${TMP_KEY}"' EXIT
curl -fsSL "${REPO_BASE}/gpg.key" -o "${TMP_KEY}"

${SUDO} install -d -m 0755 /usr/share/keyrings /etc/apt/sources.list.d
${SUDO} gpg --batch --yes --dearmor -o "${KEYRING_PATH}" "${TMP_KEY}"
${SUDO} chmod 0644 "${KEYRING_PATH}"

printf 'deb [signed-by=%s] %s/apt stable main\n' "${KEYRING_PATH}" "${REPO_BASE}" | \
  ${SUDO} tee "${LIST_PATH}" >/dev/null

echo "Installing flixofile (${ARCH})..."
${SUDO} apt-get update -qq \
  -o Dir::Etc::sourcelist="sources.list.d/flixofile.list" \
  -o Dir::Etc::sourceparts="-" \
  -o APT::Get::List-Cleanup="0"
${SUDO} apt-get install -y flixofile

echo ""
flixofile --version
echo "Installed! Run 'flixofile' inside any directory to start."
