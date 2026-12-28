# Roadmap

Planned features and improvements for hp.

## Planned

### Multi-Target Mode

Monitor multiple hosts simultaneously with independent timing per target.

```sh
hp google.com cloudflare.com 1.1.1.1
```

**Design**: Stacked rows with labels above bars

```txt
HP multi-target (3 hosts)
Legend: ▁▂▃<150ms ▄▅<400ms ▆▇█>=400ms !fail

google.com [142.250.180.14]
▁▁▂▁▄▃▁▂▁▁▂▃▁▁▂▁▁

cloudflare.com [104.16.132.229]
▁▁▁▁▁▁▂▁▁▁▁▁▁▁▁▁▁

1.1.1.1
▁▁▁▁▂▁▁▁▁▁▁▁▂▁▁▁▁
```

**Implementation approach**: Raw ANSI for initial version (keeps it simple). Could migrate to Bubble Tea later if interactive features are added.

---

## Ideas / Under Consideration

### Near-term Enhancements

- [x] Display mode flags (breaking: reorganizes `-q`):
  - [x] `--legend` to show legend (legend now hidden by default)
  - [x] `--noheader` to hide header line
  - [x] `-q/--quiet` to hide header + legend (new meaning for `-q`)
  - [x] `-Q/--silent` to hide header + legend + final stats (pure bar output)
  - [x] `-b/--braille` for braille character visualization (2x density)
- [x] `-j/--jitter` flag to add random variation to interval (anti-fingerprinting)
- [x] DNS resolution timing breakdown (separate from HTTP RTT)
- [x] TCP connection timing vs TLS handshake vs HTTP response
- [x] JSON output mode for scripting
- [ ] Configuration file support (~/.config/hp.toml)

### TUI Evolution (Bubble Tea)

If hp evolves toward interactive features, consider migrating to [Bubble Tea](https://github.com/charmbracelet/bubbletea) TUI framework:

**Benefits**:

- Clean Elm architecture (Model-Update-View)
- Built-in resize handling, input, mouse support
- Composable components via lipgloss styling
- Easier to maintain and test

**Potential features enabled by Bubble Tea**:

- [ ] Interactive mode (pause/resume, keyboard shortcuts)
- [ ] Target selection and drill-down
- [ ] Scrollable history buffer
- [ ] Live dashboard with stats panels
- [ ] Mouse support for target selection
- [ ] Split-pane views (targets + detail)

**Trade-off**: Adds ~2-4MB to binary size. Worth it only if interactive features are desired.

---

## Completed

### v0.9.1 - Red `!` in Braille Mode

- [x] Braille failures are a red `!` again by default, also when one request of a pair fails

### v0.8.12 - Stats Line Wrap Fix

- [x] Stats line stops one column short of the terminal edge (no row drift in narrow panes)

### v0.8.11 - Braille Odd Runs & Sigstore Bundles

- [x] Last request of an odd braille run drawn as a half cell (#37)
- [x] Sigstore bundles on releases; verify with `--bundle` (#39)
- [x] Skill frontmatter is valid YAML for strict loaders (Pi)

### v0.8.10 - go install & Fuzzing

- [x] Module path matches the repository, so `go install github.com/colangelo/HittyPing@latest` works
- [x] Go native fuzz tests (`just fuzz`)
- [x] Replace the retired Go Report Card badge

### v0.8.9 - Security Refresh

- [x] Container image on Go 1.27.4; go directive 1.27.4; x/crypto v0.59.0
- [x] Scorecard action v2.5.0 (gcr.io image pull was failing)
- [x] Verify recipes download into a temp dir

### v0.8.8 - Fixed-Rate Sending & Agent Skill

- [x] Fixed-rate sending like ping: one glyph per interval, also during outages; time-based loss %
- [x] `--fail-style dots|bang` to choose the braille failure marker (purple `⣿` or the pre-0.8.7 red `!`)
- [x] `--skill` prints the embedded agent skill
- [x] Fix `host:port` targets failing the startup DNS check

### v0.8.7 - Braille Failure Cells

- [x] Braille mode: failures render as a full purple cell instead of `!`
- [x] Bump Dockerfile base image to `golang:1.26-alpine`

### v0.8.6 - Toolchain & Dependency Refresh

- [x] Bump Go toolchain to 1.26.2
- [x] Update `golang.org/x/sys`, `x/crypto`, `x/net`, `x/text` to latest patch series

### v0.8.5 - Timeline Date Display

- [x] Include date in timeline when session spans multiple calendar days

### v0.8.4 - Connection Timeline

- [x] Track alternating UP/DOWN periods during monitoring
- [x] Display color-coded timeline in exit summary (green UP, red DOWN)
- [x] Compact duration formatting (7s, 2m13s, 1h02m)
- [x] Truncation for flappy connections (first 5 + last 5 when >20 periods)
- [x] Timeline only shown when failures occurred

### v0.8.3 - Proxy Support & Signed Betas

- [x] Proxy support via `HTTPS_PROXY`/`HTTP_PROXY` env vars (SOCKS5, HTTP)
- [x] Cosign-signed beta releases (OpenSSF Scorecard compliance)

### v0.8.2 - Cursor Fix & Beta Channel

- [x] Fix cursor positioning: replace saveCur/restCur with relative movement (immune to scroll)
- [x] Truncate stats line to terminal width to prevent wrapping
- [x] Beta release channel via `brew install colangelo/tap/hp-beta`
- [x] `just beta` recipe for triggering dev branch builds

### v0.8.1 - Terminal Robustness

- [x] Disable stdin echo and input processing to prevent keypress display corruption
- [x] Proper Ctrl-Z suspend/resume with terminal state restore and bar redraw
- [x] Display mutex to prevent output race during suspend
- [x] Steady block cursor via DECSCUSR (on supported terminals)

### v0.8.0 - Braille Visualization

- [x] `-b/--braille` flag for 2x density braille output
- [x] Packs 2 readings per character (left + right braille columns)

### v0.7.9 - Jitter & Security Hardening

- [x] `-j/--jitter` flag for random interval variation (anti-fingerprinting)
- [x] Pin Docker base images by SHA256 hash
- [x] Job-level workflow permissions (least privilege)

### v0.7.8 - Container Publishing

- [x] Docker container image on GHCR (ghcr.io/colangelo/hp)
- [x] Release procedure documentation

### v0.7.7 - Display Mode Flags

- [x] `--legend` to show legend (legend now hidden by default)
- [x] `--noheader` to hide header line
- [x] `-q/--quiet` to hide header + legend
- [x] `-Q/--silent` to hide header + legend + final stats (pure bar output)
- [x] `just bump` recipe for version management

### v0.7.6 - Signed Releases

- [x] Cosign-signed release binaries (keyless OIDC via GitHub Actions)
- [x] Pin all GitHub Actions to SHA
- [x] Add verification docs to SECURITY.md
- [x] Consolidate security docs into reusable template

### v0.7.5 - Display Improvements

- [x] Silence quic-go UDP buffer warnings on Linux
- [x] Header styling: bold hostname, visible IP
- [x] Remove outdated build tag from `--http3` help
- [x] Add `just uninstall` recipe

### v0.7.4 - Windows Build Fix

- [x] Platform-specific terminal width detection (terminal_unix.go, terminal_windows.go)
- [x] Portable signal handling with os.Interrupt
- [x] Homebrew tap (`brew install colangelo/tap/hp`)
- [x] Scoop bucket for Windows
- [x] govulncheck in CI (local + GHA)
- [x] Automated Homebrew/Scoop manifest updates in release workflow
- [x] Improved downgrade message wording

### v0.7.3 - Release Improvements

- [x] MIT LICENSE file
- [x] Platform support note in README
- [x] Windows builds (amd64, arm64) in release workflow

### v0.7.2 - CI & Testing

- [x] GitHub Actions CI workflow (test on push/PR)
- [x] GitHub Actions release workflow (build on tag)
- [x] Unit tests for core functions
- [x] Linux arm64 builds in release matrix

### v0.7.1 - Downgrade Refinements

- [x] Downgrade only triggers at startup (before first successful ping)
- [x] Pre-tests lower protocols before committing (finds first working protocol)
- [x] Legend no longer reprints after downgrade (cleaner output)

### v0.7.0 - Protocol Downgrade

- [x] `-d/--downgrade` flag for auto-downgrade on 3 consecutive failures (secure only)
- [x] `-D/--downgrade-insecure` flag for full downgrade including plain HTTP
- [x] Fallback chain: HTTP/3 → HTTP/2 → HTTPS → HTTP (with -D)
- [x] Visual downgrade indicator message
- [x] Header reprints with new protocol after downgrade

### v0.6.1 - Display & Validation Improvements

- [x] Show resolved IP in header: `dns.google [8.8.8.8]`
- [x] IPv6 address support
- [x] Early DNS validation (fail if hostname unresolvable)
- [x] Full name and version in header
- [x] `-q` for quiet mode (was `-n`)

### v0.6.0 - Protocol Shortcuts & Count

- [x] `-1` shorthand for `--http` (HTTP/1.1)
- [x] `-2/--http2` flag to force HTTP/2 (fail if not negotiated)
- [x] `-3` shorthand for `--http3` (QUIC)
- [x] `-c/--count` flag to limit number of requests (like `ping -c`)

### v0.5.1 - CLI Polish

- [x] `-v/--version` flag
- [x] Version output includes former name: `hp (hittyping) version X.Y.Z`

### v0.5.0 - HTTP/3 Support

- [x] HTTP/3 (QUIC) support via `--http3` flag
- [x] HTTP/3 always included in standard build (~10MB)

### v0.4.0 - Rename & Protocol Options

- [x] Rename binary: `hittyping` → `hp`
- [x] Rename env vars: `HITTYPING_*` → `HP_*`
- [x] Migrate to `spf13/pflag` for POSIX-style flags
- [x] `-k/--insecure` flag to skip TLS certificate verification
- [x] `--http` flag to use plain HTTP instead of HTTPS
- [x] Header shows protocol in use: `HP host (HTTPS)`
