# Changelog

All notable changes to hp (hittyping) will be documented in this file.

## [0.16.0] - 2026-12-31

### Changed

- With several targets the bar of each goes on in a new row below its first, so that everything about one host stands together. Until now a whole new block started at the edge of the window, with the names again. That happens now only when the window is full
- A target that answers no longer waits at the edge of the window for one that does not

## [0.15.1] - 2026-12-31

### Fixed

- The lookup of the names at the start takes 5 s at most, or `-t` when that is longer. With a resolver that did not answer, hp showed nothing for up to 40 s, and one such name held up all targets
- When the output cannot be written, for example on a full disk, hp stops with a line on stderr and exit code 1. It used to go on, and to exit with 0
- When the reader of the output has stopped, for example a program behind the pipe, a second Ctrl+C ends hp, with exit code 130. Nothing but `kill` did
- SIGTERM and SIGHUP (`kill`, a closed window) end hp with its summary, and Ctrl-\ without one. All of them give the terminal back: it used to stay without echo. The exit status still tells the signal
- `-3` tries a second address, IPv6 after IPv4, when the first one does not answer within 300 ms or fails, as the other protocols do. A host with one dead address looked lost

## [0.15.0] - 2026-12-31

### Added

- Several targets at once: `hp a b c`. Each has its bar with the live numbers above it, and all bars share one time axis: a fault of your own network is a column of `!` through all of them, a fault of one host is a row
- With several targets the summary is a table, each line in a pipe names its target, and `--json` ends with one summary per target. `--max-loss` counts each target alone, and a name that does not resolve is an exit code of 1 at the end, while the others run

### Changed

- More than one target is no longer an error, but the same target twice is

### Fixed

- Ctrl+C and Ctrl-Z no longer drop the last piece of the bar when the terminal has not shown it yet

## [0.14.2] - 2026-12-30

### Changed

- Go marks versions up to 0.14.0 as retracted: they are no longer published here. `go get` warns about them, and lists of versions leave them out

### Fixed

- A proxy variable that hp cannot read (`HTTPS_PROXY`, `HTTP_PROXY` or `ALL_PROXY`, for example with a bare `%` in the password) is refused with exit code 1. hp used to go around the proxy without a word
- A server that sends a huge header no longer makes hp use hundreds of MB of memory. An answer with more than 256 KB of header now counts as lost; the limit was 10 MB
- `--json` escapes all control characters in the text that a server or a proxy sent. Some of them (DEL, U+0080 to U+009F) reached the terminal as they were. What a JSON reader gets is the same

### Security

- The commands that verify a download accept only a signature made by the release workflow of this repository, for a version tag. They accepted any signer whose identity had the name of the repository in it

## [0.14.1] - 2026-12-29

### Fixed

- On Windows the latencies are exact. They were off by up to 15 ms, so a fast answer showed as 0 or 15 ms

## [0.14.0] - 2026-12-28

### Added

- `--timing` shows in the summary where the time goes, on average: DNS, connect, TLS and first byte. With `-3` connect and TLS are one step, the QUIC handshake
- `--json` has these parts for each answered request

### Fixed

- On Windows hp asks the console to act on colors and cursor codes, and puts the setting back at the end. Where the console cannot, hp writes lines, as into a pipe

## [0.13.0] - 2026-12-28

### Added

- The target can have a path and a query: `hp example.com/health`. The header, the summary and `--json` show them
- `--json` has the HTTP `status` of each answer

### Changed

- `hp http://host` without `-1` is an error that says what to do. It used to send HTTPS without a word
- A target that cannot be a URL, or that has a user name or a password, is refused before the first request

### Fixed

- A long run no longer keeps the whole bar in memory, only the current row. It took about 20 MB more for each week at one request per second

## [0.12.0] - 2026-12-28

### Added

- `--max-loss N` ends hp with exit code 3 when more than N percent of the requests was lost, for scripts. Without it nothing changes

## [0.11.0] - 2026-12-28

### Added

- `--json` writes JSON Lines, for scripts: one object per request, with the kind of failure of a lost one, and a last one with the summary and the UP/DOWN periods

### Changed

- Bump `github.com/quic-go/quic-go` 0.65.0 → 0.67.0. Among its fixes: a host with a certificate chain over 16 KiB no longer counts as lost with `-3`

### Fixed

- When the window gets narrower than the bar, the bar goes on in a new row. In some terminals an old stats line stayed on the screen

## [0.10.0] - 2026-12-28

### Added

- `NO_COLOR` draws the bar without colors. A lost request is then always a `!`, also with `--fail-style dots`

### Changed

- Into a pipe or a file hp writes plain text: one line per request with its time, then the summary, without colors and cursor codes. It used to write the bar with all its escape codes. On a terminal nothing changes
- The code is split into files by subject, with golden files that hold the output. Nothing changes for users
- The display is tested in a pseudo terminal, on every update: narrow windows, a resize, Ctrl-Z. This too changes nothing for users

## [0.9.4] - 2026-12-28

### Fixed

- `-3` opens a new connection for each request, as the other protocols do. Only the first request was timed with its connection setup, so the numbers of `-3` are higher from now on
- `-3` no longer sends from a UDP port that another program holds on the same machine (seen on macOS): the answer went to that program, and hp showed a lost request
- The timeline of a run with more than 20 periods shows the right length for the fifth row

## [0.9.3] - 2026-12-28

### Changed

- `-3` is refused (exit code 1) when a proxy is set for the host: HTTP/3 cannot go through it, and hp used to go around it without a word. `NO_PROXY` allows a direct connection

### Fixed

- Ctrl+C no longer reads the statistics while a result is being added, so the last summary is always right
- Ctrl-Z suspends hp and `fg` resumes it. It used to freeze the display for good, and Ctrl+C with it. Where no shell could resume hp (`ssh -t host hp`, `docker run -it`), Ctrl-Z does nothing
- `kill -CONT` no longer crashes hp
- Numbers that make no sense are refused before the first request, with exit code 1: a negative count, time or threshold, a timeout of 0, an interval under 10 ms (`-i 0` sent as fast as it could), and an `HP_MIN`, `HP_GREEN` or `HP_YELLOW` that is not a whole number (it was ignored)
- More than one target is an error (exit code 1). hp used to watch the first one and ignore the others without a word
- `ALL_PROXY` works, as the documentation said since 0.8.3. It was ignored, so requests went out directly
- A host in `NO_PROXY` is resolved at the start again, and the header shows its address
- `-2` with an interval shorter than the connection setup (`-i 100ms` to a distant host) showed times near 0 ms: a request could take over the connection of the one before. Each request opens its own now, as in the other modes
- `-1`, `-2` and `-3` together left the terminal without echo after the error

## [0.9.2] - 2026-12-28

### Added

- An icon: a header in the README, for light and dark

## [0.9.1] - 2026-12-27

### Fixed

- The release workflow starts again. 0.9.0 was tagged but never built, so this is the first release with its changes: the red `!` in braille mode, the new README and the `golang.org/x/net` security update

## [0.9.0] - 2026-12-27

### Changed

- Braille mode draws failures as a red `!` again by default, so an offline host does not look like a slow one. A cell shows it when either of its two requests failed (up to 0.8.6 a single failure left a blank half). `--fail-style dots` keeps the purple `⣿` of 0.8.7 to 0.8.12
- `just verify-installed` accepts a binary that was re-signed locally when its code matches the cosign-verified release
- README rewritten, with new screenshots
- Releases update Homebrew and Scoop from their own workflow, which can be rerun for a tag; the updates for v0.8.12 had failed

### Security

- Bump `golang.org/x/net` 0.62.0 → 0.65.0 (GO-2026-7051, excessive CPU use on some host names, fixed in 0.64.0); also `x/crypto` 0.62.0, `x/text` 0.45.0 and `x/sys` 0.51.0

### Removed

- The beta channel (`hp-beta`)
- The e-mail address for security reports: use GitHub's private vulnerability reporting

## [0.8.12] - 2026-11-30

### Fixed

- Live display no longer drifts down a row per update in terminals that wrap at the last column: the stats line now stops one column short of the edge, as the bar does. Seen in a 39-column pane, where every stats line filled the row

## [0.8.11] - 2026-11-18

### Security

- Releases also carry Sigstore bundles (`*.sigstore.json`); `just verify-release`, `just verify-installed` and SECURITY.md verify with `--bundle`, since cosign deprecates `--signature`/`--certificate`. Releases before v0.8.11 fall back to `.sig`/`.pem` (#39)

### Fixed

- Braille mode: the last request of an odd run (`-c 3`, or Ctrl+C after an odd count) is drawn as a half cell; before, it was counted but never shown (#37)
- Agent skill frontmatter: the `description` is a folded block scalar, so strict YAML loaders (Pi, pyyaml) accept it; an unquoted value containing ": " is invalid YAML

## [0.8.10] - 2026-11-15

### Fixed

- `go install github.com/colangelo/HittyPing@latest` works: the module path was `github.com/ac/hp`, which does not match the repository, so the install failed with "module declares its path as". The binary installs as `HittyPing`

### Added

- Go native fuzz tests for the stats-line truncation and the host:port parsing (`just fuzz`)

### Changed

- README: the retired Go Report Card badge is replaced by a Go version badge

## [0.8.9] - 2026-11-15

### Security

- Container image builds with Go 1.27.4 (`golang:1.27-alpine`); the pinned 1.26 image was Go 1.26.3, which lacks stdlib fixes such as GO-2026-5026 and GO-2026-5942 (fixed in 1.26.6). Release binaries were already built with the latest stable Go
- `go` directive 1.26.2 → 1.27.4, so scanners no longer read the stdlib as vulnerable
- Bump `golang.org/x/crypto` 0.58.0 → 0.59.0 (GO-2026-5932, not reachable from hp), `x/sys` 0.50.0, `x/text` 0.44.0
- CI: `ossf/scorecard-action` v2.4.0 → v2.5.0; v2.4.0 pulls its image from gcr.io, which now fails, so Scorecard had not run since before v0.8.7 and showed fixed advisories

### Changed

- `just verify-release` and `just verify-installed` download into a temp dir instead of the checkout; `just test-verify` checks it

## [0.8.8] - 2026-11-15

### Added

- `--skill` prints the agent skill (`skills/hp/SKILL.md`, embedded): how an AI agent should run hp bounded and read its output; a test fails when a flag is missing from it
- `--fail-style dots|bang` (env `HP_FAIL_STYLE`) picks the braille failure marker: `dots` is the purple `⣿` of 0.8.7 (default), `bang` restores the red `!` of 0.8.6 and earlier

### Changed

- Fixed-rate sending, as ping does: a request starts every `--interval` whatever earlier ones are doing, so one glyph is one interval of wall time during outages too. Before, a timed-out request blocked the next, and with the defaults each failure glyph stood for 6 s (12 s per braille cell) against 1 s while up. Loss % is now the share of time the host did not answer. Results are drawn in send order; up to timeout ÷ interval requests can be in flight
- Timeline periods start at the send time of their first request

### Fixed

- `host:port` targets (`hp example.com:8443`, `hp 127.0.0.1:8080`) no longer fail the startup DNS check with "cannot resolve"

## [0.8.7] - 2026-11-08

### Security

- Bump `golang.org/x/text` 0.36.0 → 0.43.0 (GO-2026-5970, fixed in 0.39.0), `golang.org/x/net` 0.53.0 → 0.62.0 (GO-2026-5026, fixed in 0.55.0) and `github.com/quic-go/quic-go` 0.59.0 → 0.65.0 (GO-2026-5676, fixed in 0.59.1); also `x/crypto` 0.58.0 and `x/sys` 0.49.0
- CI: pin golangci-lint v2.15.0 (v2.9.0 panicked on Go 1.27 stdlib)

### Changed

- Braille mode: failures now render as a full purple cell (`⣿`) instead of a literal `!`, making outages visually distinct from latency bars
- Bump Dockerfile base image to `golang:1.26-alpine`

## [0.8.6] - 2026-05-17

### Changed

- Bump Go toolchain: 1.25.6 → 1.26.2
- Bump dependencies: `golang.org/x/sys` 0.38.0 → 0.43.0, `golang.org/x/crypto` 0.45.0 → 0.50.0, `golang.org/x/net` 0.47.0 → 0.53.0, `golang.org/x/text` 0.31.0 → 0.36.0

### Fixed

- Skip local DNS lookup when proxy environment variables are set

## [0.8.5] - 2026-03-04

### Changed

- Timeline includes date (e.g., `Feb 27 10:02:18`) when session spans multiple calendar days

## [0.8.4] - 2026-02-24

### Added

- Connection timeline in exit summary: color-coded UP/DOWN periods with start times, durations, and request counts for diagnosing intermittent outages
- Timeline only appears when failures occurred (no noise for clean sessions)
- Truncation for flappy connections: shows first 5 + last 5 periods when exceeding 20 transitions

## [0.8.3] - 2026-02-23

### Fixed

- Proxy support: HTTP transport now respects `HTTPS_PROXY`/`HTTP_PROXY`/`ALL_PROXY` environment variables (SOCKS5, HTTP proxies)

### Security

- Beta releases are now cosign-signed (fixes OpenSSF Scorecard Signed-Releases warning)

## [0.8.2] - 2026-02-22

### Fixed

- Cursor no longer lands on the stats line in braille mode (replaced absolute save/restore with relative cursor movement)
- Stats line truncated to terminal width to prevent wrapping-induced scroll

### Added

- Beta release channel via Homebrew tap (`brew install colangelo/tap/hp-beta`)
- `just beta` recipe to trigger beta builds from dev branch

## [0.8.1] - 2026-02-12

### Fixed

- Keypresses (Ctrl-O, Ctrl-R, etc.) no longer corrupt the bar display
  - Disabled terminal echo, canonical mode, and extended input processing (VDISCARD/VREPRINT)
  - Ctrl+C still works via ISIG
- Ctrl-Z (suspend) now properly restores terminal state and cursor
  - Bar and stats redraw correctly on `fg` resume
  - Display mutex prevents output race during suspend sequence
  - Only current line blocks are redrawn (no spurious extra line)

### Added

- Steady block cursor via DECSCUSR on terminals that support it (Kitty, Alacritty, WezTerm, GNOME Terminal, Windows Terminal, xterm)

## [0.8.0] - 2026-01-25

### Added

- `-b/--braille` flag for braille character visualization (2x density)
  - Packs 2 readings per character using braille dot patterns
  - Shows more history in the same terminal width

## [0.7.9] - 2026-01-25

### Added

- `-j/--jitter` flag to add random variation to request interval (anti-fingerprinting)

### Security

- Pin Docker base images by SHA256 hash (supply chain security)
- Move workflow permissions to job level (least privilege)

## [0.7.8] - 2026-01-25

### Added

- Docker container image published to GitHub Container Registry (ghcr.io/colangelo/hp)
- Release procedure documentation (docs/release-procedure.md)

## [0.7.7] - 2026-01-25

### Added

- `--noheader` flag to hide header line
- `-q/--quiet` flag to hide header and legend
- `-Q/--silent` flag to hide header, legend, and final stats (pure bar output)

### Changed

- **Breaking**: `-q` now means `--quiet` (hide header + legend), not `--nolegend`
- **Breaking**: Legend hidden by default; use `--legend` to show it (replaces `--nolegend`)

## [0.7.6] - 2026-01-24

### Added

- Cosign-signed release binaries for supply-chain verification
- Release verification documentation in SECURITY.md

### Changed

- Pin all GitHub Actions to commit SHAs (security hardening)
- Add restrictive `permissions: read-all` to CI workflows
- Consolidate security docs into reusable template (`docs/github-security-setup.md`)

### Removed

- `docs/security-checklist.md` (merged into `docs/github-security-setup.md`)

## [0.7.5] - 2026-01-24

### Added

- Uninstall recipe in justfile (`just uninstall`)
- OpenSSF Scorecard workflow and README badge
- CodeQL security scanning workflow
- SECURITY.md with vulnerability reporting policy
- SHA-256 checksums.txt in GitHub releases
- Branch protection ruleset for main branch
- Security checklist documentation (`docs/security-checklist.md`)

### Fixed

- Silence quic-go UDP buffer warnings that corrupted terminal display on Linux
- Remove outdated build tag reference from `--http3` help text

### Changed

- Header styling: hostname now bold, IP address highlighted for better visibility

### Security

- Enable GitHub Advanced Security features (Dependabot, secret scanning, push protection)
- Require status checks and CodeQL scanning for merges to main

## [0.7.4] - 2026-01-19

### Added

- Homebrew tap: `brew install colangelo/tap/hp`
- Scoop bucket for Windows installation
- govulncheck in CI (local justfile + GitHub Actions)
- Automated Homebrew/Scoop manifest updates in release workflow

### Fixed

- Windows build: split terminal width detection into platform-specific files
- Use portable `os.Interrupt` for signal handling

### Changed

- Improved downgrade message wording

## [0.7.3] - 2026-01-19

### Added

- MIT LICENSE file
- Platform support note in README (developed/tested on macOS)
- Windows builds (amd64, arm64) in release workflow

## [0.7.2] - 2026-01-19

### Added

- GitHub Actions CI workflow (test on push/PR)
- GitHub Actions release workflow (build on tag)
- Unit tests for `getEnvInt`, `getURLForProto`, `getBlock`
- Linux arm64 builds in release matrix

## [0.7.1] - 2026-01-19

### Changed

- Downgrade now only triggers at startup (before first successful ping)
- Pre-tests lower protocols before committing to downgrade (finds first working protocol)
- Legend no longer reprints after downgrade (cleaner output)

## [0.7.0] - 2026-01-19

### Added

- `-d/--downgrade` flag for auto-downgrade on 3 consecutive failures (secure only: HTTP/3 → HTTP/2 → HTTPS)
- `-D/--downgrade-insecure` flag for full downgrade including plain HTTP
- Protocol level tracking with dynamic client recreation on downgrade
- Visual downgrade indicator: `↓ Downgrading to HTTP/2 after 3 failures`

### Changed

- Header reprints with new protocol after downgrade
- Refactored client creation into `createClient()` helper function

## [0.6.1] - 2025-01-19

### Added

- Show resolved IP address in header: `dns.google [8.8.8.8]`
- IPv6 address support (wrapped in brackets for valid URLs)
- Early DNS validation - fail immediately if hostname cannot be resolved

### Changed

- Header now shows full name and version: `HittyPing (v0.6.1) dns.google [8.8.8.8] (HTTPS)`
- `-n` changed to `-q` for `--nolegend` (quiet mode)

## [0.6.0] - 2025-01-18

### Added

- `-1` shorthand for `--http` (HTTP/1.1)
- `-2/--http2` flag to force HTTP/2 (fails if not negotiated)
- `-3` shorthand for `--http3` (QUIC)
- `-c/--count` flag to limit number of requests (like `ping -c`)

### Changed

- Protocol flags are now mutually exclusive
- `--http` display changed from "HTTP" to "HTTP/1.1"

## [0.5.1] - 2025-01-18

### Added

- `-v/--version` flag to show version and exit
- `-h/--help` flag (provided by pflag)

### Changed

- Version output now shows former name: `hp (hittyping) version X.Y.Z`

## [0.5.0] - 2025-01-18

### Added

- HTTP/3 (QUIC) support via `--http3` flag (always included in build, ~10MB)

### Changed

- Module renamed to `github.com/ac/hp`

### Notes

- HTTP/3 requires servers that support it (e.g., Cloudflare, Google)
- First HTTP/3 request may be slower due to QUIC handshake

## [0.4.0] - 2025-01-18

### Breaking Changes

- **Renamed binary**: `hittyping` → `hp`
- **Renamed env vars**: `HITTYPING_*` → `HP_*`

### Added

- POSIX-style CLI flags via `spf13/pflag`:
  - `-i/--interval`, `-t/--timeout`, `-n/--nolegend`
  - `-m/--min`, `-g/--green`, `-y/--yellow`
- `-k/--insecure` flag to skip TLS certificate verification
- `--http` flag to use plain HTTP instead of HTTPS
- Header now shows protocol: `HP host (HTTPS)` or `HP host (HTTP)`

### Changed

- All flags now support both short (`-i`) and long (`--interval`) forms

## [0.3.1] - 2025-01-18

### Changed

- Failure symbol changed from gray `×` to red bold `!` (matches prettyping)
- Fixed last block not appearing before line wrap

## [0.3.0] - 2025-01-18

### Added

- Configurable color thresholds via flags (`-green`, `-yellow`) and env vars (`HITTYPING_GREEN`, `HITTYPING_YELLOW`)
- Minimum latency baseline (`-min` / `HITTYPING_MIN`) for smallest block scaling
- Terminal width detection - bar now wraps to next line instead of truncating
- Cursor follows the bar as it grows

### Changed

- Bar height now correlates with color zones:
  - Green zone (< green threshold): ▁▂▃
  - Yellow zone (green to yellow): ▄▅
  - Red zone (>= yellow): ▆▇█
- Legend displays actual threshold values
- Previous bar lines preserved when wrapping to new line

## [0.2.0] - 2025-01-18

### Added

- `--nolegend` flag to hide the legend line for cleaner output
- Ad-hoc code signing on macOS install to prevent Gatekeeper kills
- justfile with `build`, `install`, `run`, and `clean` recipes

### Changed

- Header now displays hostname without `https://` prefix
- Final statistics also show clean hostname

## [0.1.0] - 2025-01-18

### Added

- Initial release
- HTTPS HEAD request latency monitoring
- prettyping-style Unicode block visualization (▁▂▃▄▅▆▇█)
- Color-coded output: green (<150ms), yellow (<400ms), red (>400ms)
- Live statistics: min/avg/max latency, packet loss percentage
- Graceful Ctrl+C handling with final summary
- Configurable interval (`-i`) and timeout (`-t`) flags
- Auto-prepends `https://` to bare hostnames
