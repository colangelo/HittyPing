# hp - prettyping-style HTTP(S) latency monitor

# Local, untracked settings (MAC_SIGN, DELIVERY_EVENTS_EMIT) come from .env
set dotenv-load

# Default: list available commands
default:
    @just --list

# Build the binary (~10MB, includes HTTP/3)
build:
    go build -o hp .

# Stable code-signing identity: Little Snitch and macOS grants survive rebuilds.
# MAC_SIGN names the signing helper (path or command on PATH); set it in .env.
mac_sign := env_var_or_default("MAC_SIGN", "mac-sign")
sign_id := "dev.colangelo.hp"

# Sign a binary with mac-sign; ad-hoc only where mac-sign is not installed
sign PATH:
    #!/usr/bin/env bash
    set -euo pipefail
    if command -v "{{mac_sign}}" >/dev/null 2>&1; then
      "{{mac_sign}}" "{{PATH}}" "{{sign_id}}"
    else
      echo "mac-sign not found at {{mac_sign}}: ad-hoc signing {{PATH}}"
      codesign --force --sign - "{{PATH}}"
    fi

# Install to /usr/local/bin, signed with the stable identity
install: build
    just sign hp
    sudo cp hp /usr/local/bin/

# Sign the Homebrew-installed hp in place (run after brew installs or upgrades colangelo/tap/hp)
sign-installed:
    just sign "$(realpath "$(brew --prefix hp)/bin/hp")"

# Uninstall from /usr/local/bin
uninstall:
    sudo rm -f /usr/local/bin/hp

# Build and run with default target
run *ARGS: build
    ./hp {{ARGS}}

# Run tests
test:
    go test -v ./...

# Format code
fmt:
    go fmt ./...

# Run golangci-lint
lint:
    go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest run

# Fuzz the input parsers (30s each)
fuzz:
    go test -run '^$' -fuzz '^FuzzTruncateToWidth$' -fuzztime 30s .
    go test -run '^$' -fuzz '^FuzzHostname$' -fuzztime 30s .

# Run vulnerability check
vuln:
    go run golang.org/x/vuln/cmd/govulncheck@latest ./...

# Local CI: lint, vuln, test
ci:
    @echo "Running lint..."
    go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest run
    @echo "Running vulnerability check..."
    go run golang.org/x/vuln/cmd/govulncheck@latest ./...
    @echo "Running tests..."
    go test -v ./...
    @echo "CI passed"

# Clean build artifacts
clean:
    rm -f hp

# Trigger beta build from dev branch (requires gh CLI)
beta:
    command gh workflow run beta.yml --ref dev
    @echo "Beta workflow triggered. Monitor: command gh run watch"

# Download and verify latest release for current platform
verify-release:
    #!/usr/bin/env bash
    set -euo pipefail
    OS=$(uname -s | tr '[:upper:]' '[:lower:]')
    ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
    BIN="hp-${OS}-${ARCH}"
    BASE_URL="https://github.com/colangelo/HittyPing/releases/latest/download"
    # just runs recipes in the repo root: download elsewhere, never into the checkout
    TMP="${TMPDIR:-/tmp}"
    DIR=$(mktemp -d "${TMP%/}/hp-verify-release.XXXXXX")
    cd "$DIR"
    echo "Downloading ${BIN} into ${DIR}..."
    curl -fsSLO "${BASE_URL}/${BIN}"
    ID=(--certificate-oidc-issuer https://token.actions.githubusercontent.com --certificate-identity-regexp 'github.com/colangelo/HittyPing')
    if curl -fsSLO "${BASE_URL}/${BIN}.sigstore.json" 2>/dev/null; then
      echo "Verifying Sigstore bundle..."
      cosign verify-blob --bundle "${BIN}.sigstore.json" "${ID[@]}" "${BIN}"
    else
      echo "No Sigstore bundle (release before v0.8.11): verifying .sig/.pem..."
      curl -fsSLO "${BASE_URL}/${BIN}.sig"
      curl -fsSLO "${BASE_URL}/${BIN}.pem"
      cosign verify-blob --signature "${BIN}.sig" --certificate "${BIN}.pem" "${ID[@]}" "${BIN}"
    fi
    chmod +x "${BIN}"
    echo "Verified! Binary: ${DIR}/${BIN}"

# Send a release's ready-to-live timings to the delivery dashboard (run after the release finishes)
delivery +TAGS:
    python3 -I scripts/delivery_event.py {{TAGS}}

# Bump version (major, minor, or patch)
bump PART="patch":
    #!/usr/bin/env bash
    set -euo pipefail
    CURRENT=$(grep 'const version = ' main.go | sed 's/.*"\(.*\)".*/\1/')
    IFS='.' read -r MAJOR MINOR PATCH <<< "$CURRENT"
    case "{{PART}}" in
        major) MAJOR=$((MAJOR + 1)); MINOR=0; PATCH=0 ;;
        minor) MINOR=$((MINOR + 1)); PATCH=0 ;;
        patch) PATCH=$((PATCH + 1)) ;;
        *) echo "Usage: just bump [major|minor|patch]"; exit 1 ;;
    esac
    NEW="${MAJOR}.${MINOR}.${PATCH}"
    sed -i '' "s/const version = \"$CURRENT\"/const version = \"$NEW\"/" main.go
    echo "Bumped version: $CURRENT → $NEW"

# Verify installed hp binary (from brew/scoop) against release signatures
verify-installed:
    #!/usr/bin/env bash
    set -euo pipefail
    HP_PATH=$(which hp 2>/dev/null || whence hp 2>/dev/null) || { echo "hp not found in PATH"; exit 1; }
    VERSION=$(${HP_PATH} --version | grep -oE '[0-9]+\.[0-9]+\.[0-9]+')
    OS=$(uname -s | tr '[:upper:]' '[:lower:]')
    ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
    BIN="hp-${OS}-${ARCH}"
    BASE_URL="https://github.com/colangelo/HittyPing/releases/download/v${VERSION}"
    echo "Found: ${HP_PATH} (v${VERSION})"
    # Signatures go to a temp dir that is removed even when verification fails
    TMP="${TMPDIR:-/tmp}"
    DIR=$(mktemp -d "${TMP%/}/hp-verify-installed.XXXXXX")
    trap 'rm -rf "$DIR"' EXIT
    echo "Downloading release ${BIN} and its signature..."
    REL="${DIR}/${BIN}"
    curl -fsSL -o "${REL}" "${BASE_URL}/${BIN}"
    ID=(--certificate-oidc-issuer https://token.actions.githubusercontent.com --certificate-identity-regexp 'github.com/colangelo/HittyPing')
    if curl -fsSL -o "${REL}.sigstore.json" "${BASE_URL}/${BIN}.sigstore.json" 2>/dev/null; then
      echo "Verifying Sigstore bundle..."
      cosign verify-blob --bundle "${REL}.sigstore.json" "${ID[@]}" "${REL}"
    else
      echo "No Sigstore bundle (release before v0.8.11): verifying .sig/.pem..."
      curl -fsSL -o "${REL}.sig" "${BASE_URL}/${BIN}.sig"
      curl -fsSL -o "${REL}.pem" "${BASE_URL}/${BIN}.pem"
      cosign verify-blob --signature "${REL}.sig" --certificate "${REL}.pem" "${ID[@]}" "${REL}"
    fi
    if cmp -s "${HP_PATH}" "${REL}"; then
      echo "Verified! ${HP_PATH} matches signed release v${VERSION}"
      exit 0
    fi
    # Re-signed locally (just sign-installed): compare the code under one normalized signature
    command -v codesign >/dev/null || { echo "FAIL: ${HP_PATH} differs from the signed release"; exit 1; }
    for f in "${HP_PATH}:installed" "${REL}:release"; do
      cp "${f%%:*}" "${DIR}/${f##*:}"
      codesign --remove-signature "${DIR}/${f##*:}"
      codesign --force --sign - --identifier hp.verify "${DIR}/${f##*:}" 2>/dev/null
    done
    cmp -s "${DIR}/installed" "${DIR}/release" || { echo "FAIL: ${HP_PATH} code differs from the signed release v${VERSION}"; exit 1; }
    SIGNER=$(codesign -dv "${HP_PATH}" 2>&1 | sed -n 's/^Identifier=//p')
    echo "Verified! ${HP_PATH} has the code of signed release v${VERSION}, re-signed locally as ${SIGNER}"

# Check that verify-release and verify-installed leave the checkout untouched (needs network, cosign, an installed hp)
test-verify:
    #!/usr/bin/env bash
    set -euo pipefail
    before=$(git status --porcelain --ignored)
    out=$(just verify-release 2>&1) || { echo "$out"; echo "FAIL: verify-release exited non-zero"; exit 1; }
    bin=$(printf '%s\n' "$out" | sed -n 's/^Verified! Binary: //p')
    [[ -x "$bin" && "$bin" != "$PWD"/* ]] || { echo "$out"; echo "FAIL: binary '$bin' missing or inside the checkout"; exit 1; }
    "$bin" --skill | grep -q '^name: hp$' || { echo "FAIL: downloaded binary does not print the skill"; exit 1; }
    just verify-installed >/dev/null 2>&1 || { echo "FAIL: verify-installed exited non-zero"; exit 1; }
    after=$(git status --porcelain --ignored)
    [[ "$before" == "$after" ]] || { diff <(echo "$before") <(echo "$after"); echo "FAIL: the checkout changed"; exit 1; }
    echo "PASS: both recipes verified and the checkout is unchanged (binary: $bin)"
