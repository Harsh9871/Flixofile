#!/usr/bin/env bash
set -euo pipefail

# Build (or update) a signed APT repository directory from .deb packages.
# Usage: packaging/apt/build-repo.sh <site_dir> <deb_dir> [gpg_key_id]

SITE_DIR="${1:?site_dir required}"
DEB_DIR="${2:?deb_dir required}"
GPG_KEY_ID="${3:-}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
APT_DIR="${SITE_DIR}/apt"
POOL_DIR="${APT_DIR}/pool/main/f/flixofile"
mkdir -p "${POOL_DIR}"

shopt -s nullglob
DEBS=("${DEB_DIR}"/*.deb)
if [[ ${#DEBS[@]} -eq 0 ]]; then
  echo "No .deb files found in ${DEB_DIR}" >&2
  exit 1
fi
cp -f "${DEBS[@]}" "${POOL_DIR}/"

for arch in amd64 arm64; do
  BIN_DIR="${APT_DIR}/dists/stable/main/binary-${arch}"
  mkdir -p "${BIN_DIR}"
  (cd "${APT_DIR}" && apt-ftparchive --arch "${arch}" packages pool/main) > "${BIN_DIR}/Packages"
  gzip -n -k -f "${BIN_DIR}/Packages"
done

RELEASE_FILE="${APT_DIR}/dists/stable/Release"
(
  cd "${APT_DIR}/dists/stable"
  apt-ftparchive \
    -o APT::FTPArchive::Release::Origin="Flixofile" \
    -o APT::FTPArchive::Release::Label="Flixofile" \
    -o APT::FTPArchive::Release::Suite="stable" \
    -o APT::FTPArchive::Release::Codename="stable" \
    -o APT::FTPArchive::Release::Architectures="amd64 arm64" \
    -o APT::FTPArchive::Release::Components="main" \
    -o APT::FTPArchive::Release::Description="Flixofile APT repository" \
    release . > Release.tmp && mv Release.tmp Release
)

if [[ -n "${GPG_KEY_ID}" ]]; then
  PASS_ARGS=()
  if [[ -n "${APT_GPG_PASSPHRASE:-}" ]]; then
    PASS_ARGS=(--pinentry-mode loopback --passphrase "${APT_GPG_PASSPHRASE}")
  fi

  gpg --batch --yes "${PASS_ARGS[@]}" --default-key "${GPG_KEY_ID}" -abs -o "${APT_DIR}/dists/stable/Release.gpg" "${RELEASE_FILE}"
  gpg --batch --yes "${PASS_ARGS[@]}" --default-key "${GPG_KEY_ID}" --clearsign -o "${APT_DIR}/dists/stable/InRelease" "${RELEASE_FILE}"
  gpg --armor --export "${GPG_KEY_ID}" > "${SITE_DIR}/gpg.key"
fi

cp -f "${SCRIPT_DIR}/install.sh" "${SITE_DIR}/install.sh"
chmod 0644 "${SITE_DIR}/install.sh"

cat > "${SITE_DIR}/index.html" <<'EOF'
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Flixofile APT Repository</title>
  <style>
    body { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; background: #0b0d12; color: #e4e8f0; max-width: 760px; margin: 48px auto; padding: 0 20px; line-height: 1.6; }
    pre { background: #121620; border: 1px solid #272d3d; padding: 14px; border-radius: 8px; overflow-x: auto; }
    a { color: #22d3ee; }
  </style>
</head>
<body>
  <h1>//flixofile</h1>
  <p>One-line install on Debian / Ubuntu (amd64 &amp; arm64):</p>
  <pre>curl -fsSL https://harsh9871.github.io/Flixofile/install.sh | sudo sh</pre>
  <p>Or configure APT manually:</p>
  <pre>curl -fsSL https://harsh9871.github.io/Flixofile/gpg.key | sudo gpg --dearmor -o /usr/share/keyrings/flixofile.gpg
echo "deb [signed-by=/usr/share/keyrings/flixofile.gpg] https://harsh9871.github.io/Flixofile/apt stable main" | sudo tee /etc/apt/sources.list.d/flixofile.list
sudo apt update &amp;&amp; sudo apt install flixofile</pre>
  <p>Source &amp; releases: <a href="https://github.com/Harsh9871/Flixofile">github.com/Harsh9871/Flixofile</a></p>
</body>
</html>
EOF

echo "Generated APT repository in ${APT_DIR}"
