# Reviewing a change to hp

It covers the Go code, its tests, `skills/hp/SKILL.md` and `README.md`.

## The answer key

| Question | Key |
|---|---|
| What does a flag, an exit code, a field of `--json` or a kind of failure mean? | `skills/hp/SKILL.md`. Tests check that it names every flag and every field |
| What does hp write, byte for byte? | `testdata/golden` |
| What did users see change? | `CHANGELOG.md` |

A comment with an issue number marks a bug that was seen. Read why before you call the code odd.

## A change fails review when

- hp says something that is not true: an answer, a loss, a time or an exit code. This is what hp is for;
- a flag, an exit code or a field of `--json` changes its name or its meaning. New ones are fine, with their row in the
  skill in the same change;
- a golden file changes and the change is not about that;
- a fix has no test that was seen to fail on the old code, for that reason;
- text of a server or a proxy reaches the terminal, `--json` or stderr without being escaped;
- a request goes around a proxy that is set, or the value of a proxy variable is shown: it can hold a password;
- something from the network is read without a limit, or waited for without a timeout;
- the loop waits for something slow. It alone owns the counts and the output, and it serves Ctrl+C. Slow work runs beside it
  and hands its result back;
- something that was opened stays open on one way out: a socket, a goroutine, or the settings of the terminal. The ways out
  are the last request, Ctrl+C, Ctrl-Z, SIGTERM, a closed window, output that is blocked and output that fails;
- a claim about speed or memory comes without both numbers, taken on the same machine in the same way.

## Tests

- No network. A server on 127.0.0.1, a made-up resolver, or a name that fails before any query.
- No test may depend on the speed of the machine. Wait for an event, or use the clock of `testing/synctest`, not a sleep.
- 96 % coverage does not say that a fault is noticed. Break the line and look.
- `go vet` for `GOOS=linux`, `windows` and `darwin`: each has files of its own.

## Which review

| Change | Review |
|---|---|
| Proxy, TLS, `-k`, the downgrade, text from outside in the output, `.github/`, signing | a second reader before it lands |
| Anything else | one reader who did not write it |

## Known traps

- Any HTTP answer is a success, also a 503. hp measures whether the host answers, not its health.
- With `-2` and `-3` each request needs a client of its own. With a shared one, some requests take a connection that is
  already there and look too fast.
- The bar is drawn in the order of sending, so one slow request holds back the ones after it. That is meant.
- macOS throws away what a program wrote to a terminal when it ends before that is read. The helpers of the tests wait for it.
