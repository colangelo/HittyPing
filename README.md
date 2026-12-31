<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="img/header-dark.svg">
    <img src="img/header-light.svg" height="96" alt="hp (HittyPing)">
  </picture>
</h1>

<p align="center">
  <a href="https://github.com/colangelo/HittyPing/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/colangelo/HittyPing/ci.yml?branch=main" alt="CI"></a>
  <a href="https://github.com/colangelo/HittyPing/releases"><img src="https://img.shields.io/github/v/release/colangelo/HittyPing" alt="Release"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/colangelo/HittyPing" alt="Go version"></a>
  <a href="https://scorecard.dev/viewer/?uri=github.com/colangelo/HittyPing"><img src="https://api.scorecard.dev/projects/github.com/colangelo/HittyPing/badge" alt="OpenSSF Scorecard"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-green.svg" alt="License"></a>
</p>

[prettyping](https://github.com/denilsonsa/prettyping) for HTTP: watch the latency of a website or an API in your terminal, one colored
block per request, over HTTP/1.1, HTTP/2 or HTTP/3.

<p align="center">
  <img src="img/bar.png" alt="hp: green, yellow and red blocks for latency, a red ! for each lost request, then the summary with its UP and DOWN times" width="800">
</p>

Slow and offline never look the same: a slow answer is a tall red block, a lost request is a red `!`. When something was lost, the
summary says when the host was down and for how long.

## Install

### Homebrew (macOS, Linux)

```bash
brew install colangelo/tap/hp
```

### Scoop (Windows)

```powershell
scoop bucket add colangelo https://github.com/colangelo/scoop-bucket
scoop install hp
```

### Docker

```bash
docker run --rm -t ghcr.io/colangelo/hp cloudflare.com
```

### From releases

Download the file for your system from [Releases](https://github.com/colangelo/HittyPing/releases): macOS 13 or later, Linux and
Windows, each for Intel/AMD (`amd64`) and ARM (`arm64`). Then, on macOS or Linux:

```bash
chmod +x hp-*
sudo mv hp-* /usr/local/bin/hp
```

Every release is signed with [cosign](https://docs.sigstore.dev/). To check a download, see [SECURITY.md](SECURITY.md).

On Windows hp needs Windows 10 or later. A console in legacy mode gets plain lines, one per request.

### From source

Needs Go 1.27 or later.

```bash
go install github.com/colangelo/HittyPing@latest   # installs the command as HittyPing
```

Or clone and build:

```bash
git clone https://github.com/colangelo/HittyPing.git
cd HittyPing
go build -o hp .
```

## Use

```bash
hp                              # Default: https://1.1.1.1
hp dns.google                   # Custom target (https:// auto-added)
hp example.com/health           # One path, also with a query
hp example.com dns.google       # Several targets, one bar each
hp -c 10 cloudflare.com         # Send 10 requests then exit
hp -i 500ms dns.google          # 500ms interval
hp -j 200ms cloudflare.com      # Add up to 200ms random jitter
hp -t 3s cloudflare.com         # 3 second timeout
hp --legend dns.google          # Show legend (hidden by default)
hp -q dns.google                # Quiet mode (hide header + legend)
hp -Q dns.google                # Silent mode (pure bar output)
hp -k https://self-signed.test  # Skip TLS verification
hp -1 httpbin.org               # Force HTTP/1.1 (plain HTTP)
hp -2 cloudflare.com            # Force HTTP/2 (fail if not negotiated)
hp -3 dns.google                # HTTP/3 (QUIC)
hp -3 -d example.com            # HTTP/3 with auto-downgrade on failures
hp -3 -D example.com            # Auto-downgrade including plain HTTP
hp -b cloudflare.com            # Braille mode (2x density)
hp -b --fail-style dots site    # Braille failures as purple cells
hp --skill                      # Print the agent skill (usage guide for AI agents)
hp -g 50 -y 100 cloudflare.com  # Custom thresholds (ms)
HTTPS_PROXY=socks5://host:1080 hp site  # Via SOCKS5 proxy
HTTP_PROXY=http://proxy:8080 hp -1 site # Via HTTP proxy
```

`ALL_PROXY` is used when the variable of the scheme (`HTTPS_PROXY`, or `HTTP_PROXY` with `-1`) is not set, and hosts in `NO_PROXY` are
reached directly. HTTP/3 cannot go through a proxy, so `-3` is refused for a host that has one.

## Reading the bar

| | Block mode | Braille mode (`-b`) |
|---|---|---|
| Fast, below 150 ms | green `▁▂▃` | green `⡀⡄` |
| Medium, below 400 ms | yellow `▄▅` | yellow `⡆` |
| Slow, 400 ms or more | red `▆▇█` | red `⡇` |
| No answer | red `!` | red `!` |

- hp sends a request every interval, whatever happens to the earlier ones, as ping does. So the bar is also a clock, and the loss is the
  share of time the host did not answer.
- Any HTTP answer counts as up, also a 404 or a 503: hp measures whether the host answers and how fast, not whether the page is right.
- Each request opens a new connection, so the time includes DNS, TCP and TLS. It is higher than a ping.
- `-g` and `-y` move the color limits.

Braille mode puts two requests in each cell, for twice the history in the same width. A cell with a lost request is a red `!`, also when
the other one was answered. `--fail-style dots` draws it as a purple `⣿` instead.

<p align="center">
  <img src="img/braille.png" alt="hp in braille mode, with the legend" width="800">
</p>

## Several targets

Is it that host, or is it my network? Give hp more than one target:

```text
$ hp www.example.com api.example.com example.org
HittyPing (v0.15.0) 3 targets (HTTPS)
www.example.com [192.0.2.10]  3/40 ( 7%) lost; 12/18/62ms; last: 17ms
▁▁▁▁▁▁▂▁▁▁▁▁▁▁▁▁▁▁!!!▁▁▁▁▁▁▁▂▁▁▁▁▁▁▁▁▁▁▁

api.example.com [192.0.2.24]  9/40 (22%) lost; 52/67/212ms; last: 71ms
▂▂▂▂▄▂▂▂▂▂▂▃▂▂▂▂▂▂!!!▂▂▂▂▂▂▂▂!!!!!!▂▂▂▂▂

example.org [203.0.113.5]     3/40 ( 7%) lost; 8/14/31ms; last: 9ms
▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁!!!▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁▁
```

The same column is the same moment in every bar. So the first `!!!` were your own network, and the others were `api.example.com` alone.

- At the edge of the window every bar goes on in a new row below its first. When the window is full, a new block starts below, and the
  old one scrolls up.
- All flags hold for all targets, and `-c 10` is 10 requests to each.
- The window needs two rows per target and one more, and 20 columns. In a smaller one hp writes lines, as into a pipe.
- At the end there is one table, and a timeline for each target that lost something.
- A name that does not resolve is an error at the start; the others run, and hp exits with 1 at the end.

## In scripts and logs

Into a pipe or a file hp writes plain text instead of the bar: one line per request, then the summary, without colors or cursor codes.

```console
$ hp -c 3 cloudflare.com | tee hp.log
HittyPing (v0.10.0) cloudflare.com [104.16.132.229] (HTTPS)
2026-12-28 10:02:23  21 ms
2026-12-28 10:02:24  24 ms
2026-12-28 10:02:25  lost

--- cloudflare.com hp statistics ---
3 requests, 2 ok, 1 failed, 33% loss
round-trip min/avg/max = 21/22/24 ms
timeline:
  10:02:23  UP       2s (2 ok)
  10:02:25  DOWN  ← active
```

`-q` leaves out the header, `-Q` the header and the summary. In Docker, `-t` gives hp a terminal, and so the bar.

For programs, `--json` writes one JSON object per request and a last one with the summary, also after Ctrl+C:

```console
$ hp --json -c 1 cloudflare.com
{"type":"request","target":"cloudflare.com","time":"2026-12-28T10:02:23.120+01:00","protocol":"HTTPS","ms":21.437,"status":200,"dns_ms":0.912,"connect_ms":5.105,"tls_ms":9.87,"first_byte_ms":5.55}
{"type":"summary","target":"cloudflare.com","requests":1,"ok":1,"failed":0,"loss_percent":0,"min_ms":21.437,"avg_ms":21.437,"max_ms":21.437,"periods":[{"state":"up","start":"2026-12-28T10:02:23.120+01:00","requests":1}]}
```

`status` is the HTTP status: any answer counts as ok, also a 503. A lost request has `error` in place of `ms` and `status`: `timeout`, `refused`, `dns`, `tls`, `protocol` or `other`. All fields are in the [agent skill](skills/hp/SKILL.md), which `hp --skill` prints.

A slow host or a slow handshake? `--timing` adds the average of each step to the summary, and `--json` has the steps of every request:

```console
$ hp -c 10 --timing cloudflare.com | tail -2
round-trip min/avg/max = 21/22/24 ms
average dns/connect/tls/first byte = 1.0/5.3/10.5/6.0 ms
```

hp exits with 0 when a run ends, whatever was lost, and with 1 for wrong use or when the output cannot be written (a full disk).
With `--max-loss` it exits with 3 when more than that percentage was lost:

```bash
hp -c 5 --max-loss 20 example.com && ./deploy.sh   # goes on when at most 1 of 5 was lost
```

With several targets each line names its target, `--json` ends with one summary per target, and `--max-loss` looks at each target alone:

```console
$ hp -c 2 cloudflare.com dns.google
HittyPing (v0.15.0) 2 targets (HTTPS)
2026-12-28 10:02:23  dns.google      17 ms
2026-12-28 10:02:23  cloudflare.com  21 ms
2026-12-28 10:02:24  cloudflare.com  24 ms
2026-12-28 10:02:24  dns.google      lost

--- 2 targets, hp statistics ---
                requests  lost  loss  min/avg/max ms
cloudflare.com         2     0    0%  21/22/24
dns.google             2     1   50%  17/17/17

dns.google timeline:
  10:02:23  UP       1s (1 ok)
  10:02:24  DOWN  ← active
```

On a terminal, set [`NO_COLOR`](https://no-color.org) to draw the bar without colors.

## Flags

| Flag | Long | Env Var | Default | Description |
|------|------|---------|---------|-------------|
| `-c` | `--count` | | 0 | Number of requests (0 = unlimited) |
| `-i` | `--interval` | | 1s | Request interval, at least 10ms |
| `-j` | `--jitter` | | 0 | Max random jitter to add to interval (e.g., 200ms, 3s) |
| `-t` | `--timeout` | | 5s | Request timeout, more than 0 |
| `-b` | `--braille` | | false | Use braille visualization (2x density) |
| | `--fail-style` | `HP_FAIL_STYLE` | bang | Braille failure marker: `bang` (red !) or `dots` (purple ⣿) |
| | `--legend` | | false | Show legend (hidden by default) |
| | `--noheader` | | false | Hide header line |
| `-q` | `--quiet` | | false | Hide header and legend |
| `-Q` | `--silent` | | false | Hide header, legend, and final stats |
| `-m` | `--min` | `HP_MIN` | 0 | Min latency baseline (ms) |
| `-g` | `--green` | `HP_GREEN` | 150 | Green threshold (ms) |
| `-y` | `--yellow` | `HP_YELLOW` | 400 | Yellow threshold (ms) |
| `-k` | `--insecure` | | false | Skip TLS certificate verification |
| `-1` | `--http` | | false | Use plain HTTP/1.1 |
| `-2` | `--http2` | | false | Force HTTP/2 (fail if not negotiated) |
| `-3` | `--http3` | | false | Use HTTP/3 (QUIC) |
| `-d` | `--downgrade` | | false | Auto-downgrade on 3 failures (secure only) |
| `-D` | `--downgrade-insecure` | | false | Auto-downgrade including plain HTTP |
| | `--json` | | false | Write JSON Lines: one object per request, then the summary |
| | `--max-loss` | | 100 | Exit with 3 when more than this percentage of the requests was lost |
| | `--timing` | | false | Show in the summary where the time goes: DNS, connect, TLS, first byte |
| `-v` | `--version` | | | Show version |
| | `--skill` | | | Print the agent skill (how an AI agent should run and read hp) |
| `-h` | `--help` | | | Show help |

A number that makes no sense (a negative one, an interval of 0, `HP_GREEN=fast`) is an error: hp says which one and exits with 1.

## With AI agents

`hp --skill` prints a guide that tells an agent how to run hp and read its output.

## Development

```bash
just          # list the recipes
just build
just test
just ci       # lint, vulnerability check, tests
```

The plans are in [ROADMAP.md](ROADMAP.md), the changes in [CHANGELOG.md](CHANGELOG.md).

## Credits

- [prettyping](https://github.com/denilsonsa/prettyping) by Denilson Sá Maia: the idea and the look. hp is a separate program and
  shares no code with it.
- [quic-go](https://github.com/quic-go/quic-go) for HTTP/3 and [pflag](https://github.com/spf13/pflag) for the flags.

## License

[MIT](LICENSE)
