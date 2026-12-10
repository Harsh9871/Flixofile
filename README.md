# Flixofile

A lightweight, self-hosted, single-binary web file manager for Linux servers.

## Features

- **Zero-config startup:** Run `flixofile` in any directory to serve that directory on `127.0.0.1:8765`.
- **Ephemeral credentials:** Generates random temporary credentials on startup and rotates them every 60 seconds without logging out active sessions.
- **Confined filesystem:** Uses Go `os.Root` to confine all reads, writes, renames, and deletes to the root directory and block symlink escapes and special files.
- **Content-based text detection:** Detects readable UTF-8 text (including `Dockerfile`, `Makefile`, configs, logs, and shebang scripts) from content rather than just file extensions.
- **Monaco Editor & Previews:** Built-in syntax-highlighted editor with atomic saves, inline image & PDF previews, multipart uploads, downloads, and search.
- **Single Linux binary:** Angular + Tailwind CSS + Monaco Editor production assets are embedded directly into the Go executable.

## Installation (Ubuntu / Debian)

### Snap (Ubuntu)

```bash
sudo snap install flixofile
```

*(Runs in strict confinement for `$HOME` directories; for system paths like `/var/www` or `/etc`, use the `.deb` / `install.sh` installer below.)*

### One-line `apt` installer (`amd64` & `arm64`)

```bash
curl -fsSL https://harsh9871.github.io/Flixofile/install.sh | sudo sh
```

Or configure the signed APT repository manually:

```bash
curl -fsSL https://harsh9871.github.io/Flixofile/gpg.key | sudo gpg --dearmor -o /usr/share/keyrings/flixofile.gpg
echo "deb [signed-by=/usr/share/keyrings/flixofile.gpg] https://harsh9871.github.io/Flixofile/apt stable main" | sudo tee /etc/apt/sources.list.d/flixofile.list
sudo apt update && sudo apt install flixofile
```

Or install directly from a GitHub Release `.deb`:

```bash
sudo apt install ./flixofile_<version>_amd64.deb
```

## Quick Start

Run Flixofile in the directory you want to manage:

```bash
flixofile
```

Open the printed URL (default `http://127.0.0.1:8765`) in your browser and sign in with the displayed username and password. Press `Ctrl+C` to stop the server and revoke all sessions.

## Remote Server Usage (SSH Tunnel)

Keep Flixofile bound to `127.0.0.1` on the server and forward the port over SSH:

```bash
ssh -L 8765:127.0.0.1:8765 user@your-server
```

Then open `http://127.0.0.1:8765` on your local machine.

## CLI Options

```text
--root string            Root directory to manage (default: current directory)
--mode string            Access mode: localhost, lan, or public (default: localhost)
--host string            Bind address override
--port int               TCP port to listen on (default: 8765)
--read-only              Disable edits, uploads, creation, renaming, and deletion
--tls-cert string        Path to PEM TLS certificate
--tls-key string         Path to PEM TLS private key
--acknowledge-public     Explicitly acknowledge exposing Flixofile publicly
--max-upload-mb int      Maximum upload size per request in MiB (default: 100)
--allow-root             Allow running as UID 0 (not recommended)
```

### Access Modes

- **Localhost (`--mode localhost`, default):** Binds to `127.0.0.1` and accepts loopback requests only.
- **LAN (`--mode lan`):** Binds to `0.0.0.0` and restricts access to private/loopback network clients.
- **Public (`--mode public`):** Requires HTTPS (`--tls-cert` + `--tls-key`) and explicit `--acknowledge-public`.

## Building & Installing from Source

Requirements on the build machine: Go 1.25+ (Go 1.27.5 configured via `go.mod`) and Node.js/npm. The resulting `flixofile` binary has **no runtime dependencies**.

```bash
cd web && npm ci && cd ..
make build
```

Install globally:

```bash
make build && sudo make install
# Or without sudo into ~/.local/bin:
install -d ~/.local/bin && install -m 0755 flixofile ~/.local/bin/flixofile
```

## Publishing `.deb` & APT Releases

Tagging a release (e.g. `git tag v0.1.0 && git push origin v0.1.0`) triggers [release-apt.yml](.github/workflows/release-apt.yml) to build `amd64` and `arm64` `.deb` packages, attach them to a GitHub Release, and publish a signed APT repository to `gh-pages`.

One-time repository setup:
1. Generate a signing GPG key (`gpg --full-generate-key`) and add the exported private key (`gpg --armor --export-secret-keys <KEY_ID>`) as GitHub Actions secret `APT_GPG_PRIVATE_KEY` (and `APT_GPG_PASSPHRASE` if passphrase-protected).
2. Enable **GitHub Pages** in repository Settings → Pages → Deploy from branch `gh-pages` (`/ (root)`).

## Running Tests

```bash
make test
```
