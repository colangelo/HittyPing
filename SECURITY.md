# Security Policy

## Supported Versions

Only the latest release is supported with security fixes.

| Version | Supported          |
| ------- | ------------------ |
| latest  | :white_check_mark: |
| < latest | :x:               |

## Reporting a Vulnerability

**Please DO NOT open a public issue for security reports.**

Use [GitHub Private Vulnerability Reporting](../../security/advisories/new).

Include:
- Version or commit hash
- OS and architecture
- Steps to reproduce
- Expected vs actual behavior

You can expect an initial response within 48 hours. If confirmed, a fix will be prioritized and credited in the release notes (unless you prefer to remain anonymous).

## What This Project Does / Does Not Do

**Does:**
- Perform outbound HTTP/HTTPS/HTTP3 requests to user-specified URLs
- Display latency statistics in the terminal

**Does NOT:**
- Execute shell commands
- Collect telemetry or analytics
- Phone home or make requests to any URL other than the user-specified target
- Store any data persistently
- Require elevated privileges

## Verifying Releases

All release binaries are signed with [Sigstore cosign](https://docs.sigstore.dev/) using GitHub Actions OIDC.

Each release includes:
- `hp-<os>-<arch>` - the binary
- `hp-<os>-<arch>.sigstore.json` - Sigstore bundle: signature and certificate
- `hp-<os>-<arch>.sig` / `.pem` - cosign signature and certificate (kept for older instructions)
- `checksums.txt` - SHA256 checksums
- `checksums.txt.sigstore.json`, `checksums.txt.sig` / `.pem` - signed checksums

The first release here is v0.14.1. Older ones are no longer published: update with your package manager, or download the latest.

### Option 1: Verify before installing (download from releases)

Use this when downloading directly from GitHub releases instead of using a package manager.

```bash
# Requires: cosign (https://docs.sigstore.dev/cosign/system_config/installation/)

OS=$(uname -s | tr '[:upper:]' '[:lower:]') && \
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/') && \
BIN="hp-${OS}-${ARCH}" && \
BASE_URL="https://github.com/colangelo/HittyPing/releases/latest/download" && \
curl -fsSLO "${BASE_URL}/${BIN}" && \
curl -fsSLO "${BASE_URL}/${BIN}.sigstore.json" && \
cosign verify-blob \
  --bundle "${BIN}.sigstore.json" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/colangelo/HittyPing/\.github/workflows/release\.yml@refs/tags/v' \
  "${BIN}"
```

Or if you have the repo cloned: `just verify-release`

### Option 2: Verify after installing (Homebrew/Scoop)

Use this to verify that your installed `hp` binary matches the official signed release.

```bash
# Requires: cosign

HP_PATH=$(which hp) && \
VERSION=$(${HP_PATH} --version | grep -oE '[0-9]+\.[0-9]+\.[0-9]+') && \
OS=$(uname -s | tr '[:upper:]' '[:lower:]') && \
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/') && \
BIN="hp-${OS}-${ARCH}" && \
BASE_URL="https://github.com/colangelo/HittyPing/releases/download/v${VERSION}" && \
curl -fsSLO "${BASE_URL}/${BIN}.sigstore.json" && \
cosign verify-blob \
  --bundle "${BIN}.sigstore.json" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/colangelo/HittyPing/\.github/workflows/release\.yml@refs/tags/v' \
  "${HP_PATH}" && \
rm -f "${BIN}.sigstore.json"
```

Or if you have the repo cloned: `just verify-installed` (it also accepts a binary re-signed locally, by comparing its code with the verified release)

### Verify checksums only (no cosign)

```bash
# Download the binary and checksums
curl -LO https://github.com/colangelo/HittyPing/releases/latest/download/hp-darwin-arm64
curl -LO https://github.com/colangelo/HittyPing/releases/latest/download/checksums.txt

# Verify
sha256sum -c checksums.txt --ignore-missing
# or on macOS:
shasum -a 256 -c checksums.txt --ignore-missing
```

### Why verify?

Cosign verification ensures:
1. The binary was built by GitHub Actions (not a compromised maintainer)
2. The binary hasn't been tampered with since release
3. You're running exactly what was built from the source code
