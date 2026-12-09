# Flixofile

A lightweight, self-hosted, single-binary web file manager for Linux servers.

## Features

- **Zero-config startup:** Run `flixofile` in any directory to serve that directory on `127.0.0.1:8765`.
- **Ephemeral credentials:** Generates random temporary credentials on startup and rotates them every 60 seconds without logging out active sessions.
- **Confined filesystem:** Uses Go `os.Root` to confine all reads, writes, renames, and deletes to the root directory and block symlink escapes and special files.
- **Content-based text detection:** Detects readable UTF-8 text (including `Dockerfile`, `Makefile`, configs, logs, and shebang scripts) from content rather than just file extensions.
- **Monaco Editor & Previews:** Built-in syntax-highlighted editor with atomic saves, inline image & PDF previews, multipart uploads, downloads, and search.
- **Single Linux binary:** Angular + Tailwind CSS + Monaco Editor production assets are embedded directly into the Go executable.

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

## Running Tests

```bash
make test
```
