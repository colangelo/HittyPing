#!/usr/bin/env python3
"""Emit delivery events (ready -> live) for one hp release, from GitHub's own timings.

Usage: scripts/delivery_event.py vX.Y.Z [vA.B.C ...] [--dry-run]

The events go to a private collector whose emitter script is named by the
DELIVERY_EVENTS_EMIT environment variable (set it in .env). The release workflow runs on
GitHub runners, which cannot reach that collector, so `just delivery <tag>` runs this from
a Mac after the release finishes (docs/release-protocol.md step 7).
"""

import json
import os
import re
import subprocess
import sys
from pathlib import Path
from typing import Any

REPO = "colangelo/HittyPing"
PROJECT = "hittyping"
# A new name whenever the events' meaning or a backfill changes (README: two definitions in one stream count twice).
SOURCE = "hp-release-2"
EMIT = Path(os.path.expanduser(os.environ.get("DELIVERY_EVENTS_EMIT", "/nonexistent")))
# Commits that only get a change through the gate, or bump the release, never move "ready".
NOT_READY = re.compile(
    r"^(style|fixup|format|lint|ci|fix ci|ruff format|chore: prepare v|chore\(release\)|Merge )", re.I
)


def gh(*args: str) -> Any:
    out = subprocess.run(["gh", *args], check=True, capture_output=True, text=True).stdout
    return json.loads(out) if out.strip() else None


def events(tag: str) -> list[dict]:
    sha = gh("api", f"repos/{REPO}/commits/{tag}", "--jq", "{sha: .sha}")["sha"]
    prs = gh("api", f"repos/{REPO}/commits/{sha}/pulls")
    pr = next((p for p in prs if p.get("merged_at") and p["base"]["ref"] == "main"), None)
    if pr is None:
        raise SystemExit(f"no merged PR into main for {tag} ({sha[:7]})")
    commits = gh("api", f"repos/{REPO}/pulls/{pr['number']}/commits", "--paginate")
    code = [c for c in commits if not NOT_READY.match(c["commit"]["message"])] or commits[:1]
    ready = max(c["commit"]["committer"]["date"] for c in code)

    runs = gh("run", "list", "-R", REPO, "--workflow", "release.yml", "--branch", tag,
              "--json", "databaseId,createdAt", "--limit", "1")
    if not runs:
        raise SystemExit(f"no release run for {tag}")
    jobs = gh("run", "view", str(runs[0]["databaseId"]), "-R", REPO, "--json", "jobs")["jobs"]

    def span(pred):
        js = [j for j in jobs if pred(j["name"]) and j.get("startedAt") and j.get("completedAt")]
        if not js:
            return None
        return (min(j["startedAt"] for j in js), max(j["completedAt"] for j in js),
                all(j["conclusion"] == "success" for j in js))

    published = span(lambda n: n == "Create Release")
    if published is None:
        raise SystemExit(f"{tag}: the Create Release job has not finished")
    live = published[1]
    base = {"v": 1, "project": PROJECT, "change": tag, "source": SOURCE}
    out = [
        {**base, "step": "ready", "start": ready, "end": ready, "detail": f"PR #{pr['number']}"},
        {**base, "step": "pr_ci", "start": ready, "end": pr["merged_at"], "detail": f"PR #{pr['number']}"},
        {**base, "step": "release", "start": pr["merged_at"], "end": runs[0]["createdAt"], "detail": "merge to tag push"},
    ]
    for step, pred, detail in (
        ("test", lambda n: n == "Test", "go test + govulncheck"),
        ("build", lambda n: n.startswith("Build "), "6 platform builds"),
        ("deploy", lambda n: n == "Create Release" or "Container" in n or "Homebrew" in n or "Scoop" in n,
         "GitHub release, GHCR, Homebrew, Scoop"),
    ):
        s = span(pred)
        if s:
            out.append({**base, "step": step, "start": s[0], "end": s[1], "ok": s[2], "detail": detail})
    out.append({**base, "step": "live", "start": live, "end": live, "detail": "GitHub release published"})
    out.append({**base, "step": "total", "start": ready, "end": live, "detail": f"PR #{pr['number']}"})
    return sorted(out, key=lambda e: e["end"])


def main() -> None:
    tags = [a for a in sys.argv[1:] if not a.startswith("--")]
    if not tags:
        raise SystemExit(__doc__)
    # One helper call for every event: it sorts them oldest first, as the stream requires.
    body = "".join(json.dumps(e) + "\n" for tag in tags for e in events(tag))
    sys.stdout.write(body)
    if "--dry-run" not in sys.argv[1:]:
        if not EMIT.is_file():
            raise SystemExit("set DELIVERY_EVENTS_EMIT (in .env) to the delivery-events emitter script")
        subprocess.run([sys.executable, str(EMIT), "emit", "--file", "-"], input=body, text=True, check=True)

if __name__ == "__main__":
    main()
