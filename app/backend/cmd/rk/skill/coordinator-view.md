# Coordinator owner view

`Waiting → owner's coordinator terminal → recorded answer → refreshed view`

Lead or acting ops prepares a private candidate whenever status, open questions, decisions or seats change. Keep it local by default. In this release, ask the owner directly before each attach or update of the served HTML. Identify the summary, host, audience and destination. An unanswered request leaves the last approved version in place. A file target exposes its parent directory to HexoKit viewers. Use a fresh private staging directory outside every worktree and records folder. Only its `public/` child is served. Put only the reviewed HTML there, no symlinks, private links, archives, records, raw pane text, credentials or grant data. Park publication if audience or authority is uncertain. Remove the web slot with `rk tab web rm <index>` when access ends; also unlink the report.

## Prepare the snapshot

From the last verified check-in, write the measured status and expected next step. Project **all** open WAITING items with IDs, all choices and recommendation. From DECISIONS include recent choices newest first with the seat and undo. Close a question in WAITING only after matching an authenticated direct answer to its current ID and choices. IDs are unique and never recycled. Close a changed question and issue a fresh ID whenever its meaning or choices change. An old snapshot is never evidence of an answer.

Use this JSON shape in the private staging directory. Take generated_at from the real clock after collecting the records, and timezone from owner.timezone. Store UTC instants at whole-second precision. Name each continuing seat once, including seats with no events. For the stated half-open window [start, end), collect distinct decision IDs from DECISIONS for the seat each decision concerns (for a multi-seat decision count it once on each affected card), distinct round IDs from REVIEWS for the reviewing seat, and committed switch IDs from LEDGER for the switching seat. Use the lasting seat from “<seat> session N” and its seat card across resets. Lead, ops and deputy are decision actors. Only configured worker seats get metric cards. A fleet-wide decision with no affected seat remains in the recent list. Repeated entries for one event use the same ID. A missing ledger or incomplete count is `null`; a verified empty collection is `[]`.

From LEDGER collect each seat's nonoverlapping confirmed transport intervals, clipped to the window. Record start, end and tier (1 MCP, 2 CLI, 3 tmux, 4 files). End an interval at loss of evidence, recovery, or the last confirmed observation. A single action timestamp establishes no duration. Uncovered time is unknown. Display totals are measured seconds per seat, across sessions. Use a bounded reporting period and redact event identifiers if they disclose private information.

```json
{"timezone":"America/New_York","generated_at":"2026-01-01T11:01:00Z",
 "start":"2026-01-01T10:00:00Z","end":"2026-01-01T11:00:00Z",
 "status":"One seat is testing the build.","next":"Review the test results.",
 "waiting":[{"id":"Q1","question":"Which check runs next?","options":["Build","Docs"],"recommend":"Build"}],
 "recent":[{"id":"D1","at":"2026-01-01T10:05:00Z","actor":"ops","scope":"builder-a","choice":"Repeated the local check.","undo":"Restore the prior queue order."}],
 "seats":[{"name":"builder-a","decisions":["D1"],"rounds":[],"switches":null,
 "intervals":[["2026-01-01T10:00:00Z","2026-01-01T10:20:00Z",1],["2026-01-01T10:20:00Z","2026-01-01T10:30:00Z",2]]}]}
```

## Present in the coordinator tab

Requires Python 3.9+ with IANA zone data. If unavailable, use the terminal status form. Run the recipe in two steps, preparing the projection at the comment. Record the staging path privately so later calls can reuse it. Run in the trusted coordinator's own tab. Verify this is the intended owner-facing terminal and its layout has room for tty and web. Use a tty+web layout (e.g. `rk tab layout 'v(web,tty)'` after attach) so the phone can reach both. On a phone, tap **Web tile** to read the question, then **Terminal tile** to type its ID and choice. On desktop, focus the adjacent terminal. Verify owner provenance there. The report has no send or approval control.

```sh
set -e
umask 077
stage=$(mktemp -d)
mkdir "$stage/public"
rk skill coordinator-view > "$stage/topic.md"
awk '/^```python$/{copy=1;next} copy && /^```$/{closed=1;exit} copy {print;lines++} END{if (!closed || !lines) exit 1}' "$stage/topic.md" > "$stage/render.py"
# Write the reviewed projection as "$stage/snapshot.json", outside public/.
python3 "$stage/render.py" < "$stage/snapshot.json" > "$stage/next.html" &&
  mv "$stage/next.html" "$stage/public/index.html" &&
  rk present "$stage/public/index.html"
```

For an authorized update, repeat the render and atomic move in the same directory. Reload the existing web tile to pick up the change (or re-present the same file with `rk present "$stage/public/index.html"`, checking the web slots with `rk tab web ls`); keep the terminal available. A failed render leaves the previous, timestamped view intact.

```python
import json
import sys
import re
from datetime import datetime
from html import escape
from zoneinfo import ZoneInfo

def text(value):
    if not isinstance(value, str) or not value.strip():
        raise ValueError("missing text")
    return escape(value)

def instant(value):
    if not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z", value):
        raise ValueError("UTC instant required")
    return datetime.fromisoformat(value[:-1] + "+00:00")

def count(ids):
    if ids is None:
        return "unknown"
    if not isinstance(ids, list) or any(not isinstance(i, str) or not i for i in ids):
        raise ValueError("invalid event IDs")
    return len(set(ids))

def durations(intervals, start, end):
    seconds = [0] * 4
    previous = start
    for a, b, tier in sorted((instant(a), instant(b), tier) for a, b, tier in intervals):
        if not previous <= a < b <= end or type(tier) is not int or not 1 <= tier <= 4:
            raise ValueError("invalid transport interval")
        seconds[tier - 1] += int((b - a).total_seconds())
        previous = b
    return seconds + [int((end - start).total_seconds()) - sum(seconds)]

def duration(seconds):
    hours, rest = divmod(seconds, 3600)
    minutes, seconds = divmod(rest, 60)
    return " ".join(f"{n}{unit}" for n, unit in [(hours,"h"), (minutes,"m"), (seconds,"s")] if n) or "0s"

def render(data):
    start, end = instant(data["start"]), instant(data["end"])
    generated = instant(data["generated_at"])
    zone = ZoneInfo(data["timezone"])
    def local(t):
        return t.astimezone(zone).strftime("%Y-%m-%d %H:%M:%S %z")
    if not start < end <= generated:
        raise ValueError("invalid reporting window")
    parts = ["""<!doctype html><html lang="en"><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>Coordinator status</title>
<style>*{box-sizing:border-box}body{background:#152023;color:#f4f5ea;font:1rem/1.5 system-ui;
max-width:64rem;margin:auto;padding:clamp(1rem,3vw,2rem);overflow-wrap:anywhere}
h1,h2,h3,p{margin:0 0 .4rem}section{margin:1.5rem 0}.grid{display:grid;gap:.8rem;
grid-template-columns:repeat(auto-fit,minmax(min(100%,16rem),1fr))}
article{padding:1rem;background:#203034;border-top:3px solid #93dabc}small{color:#b7ccc7}
details{margin-top:.6rem}summary{cursor:pointer}li{margin-bottom:.35rem}</style><main><h1>Coordinator status</h1>"""]
    parts += [f'<p>As of {local(generated)} · {text(zone.key)}</p>',
              f'<small>Measured window: {local(start)} – {local(end)}</small><section class="grid">',
              f'<article><h2>Measured</h2>{text(data["status"])}</article>',
              f'<article><h2>Expected next</h2>{text(data["next"])}</article></section>',
              '<section><h2>Waiting for you</h2>']
    if not data["waiting"]:
        parts.append("<p>No open questions.</p>")
    question_ids = set()
    for q in data["waiting"]:
        question_id = text(q["id"])
        if not re.fullmatch(r"[A-Za-z0-9_-]+", question_id) or question_id in question_ids:
            raise ValueError("duplicate open question ID")
        question_ids.add(question_id)
        if not isinstance(q["options"], list) or q["recommend"] not in q["options"]:
            raise ValueError("invalid question choices")
        options = " · ".join(text(x) for x in q["options"])
        parts.append(f'<article><h3>{question_id} · {text(q["question"])}</h3><p>{options}</p>'
                     f'<p>Recommended: {text(q["recommend"])}</p>'
                     '<small>Type the ID and choice in this coordinator tab’s terminal.</small></article>')
    parts.append("</section><section><h2>Recent decisions</h2>")
    if not data["recent"]:
        parts.append("<p>No recent decisions.</p>")
    for d in data["recent"]:
        parts.append(f'<details><summary>{text(d["id"])} · {text(d["scope"])} · {text(d["choice"])}</summary>'
                     f'<p>{text(d["actor"])} · {local(instant(d["at"]))} · {text(zone.key)}</p>'
                     f'<p>Undo: {text(d["undo"])}</p></details>')
    parts.append('</section><section><h2>Measured by seat</h2><div class="grid">')
    names = set()
    for seat in data["seats"]:
        name = text(seat["name"])
        if name in names:
            raise ValueError("duplicate seat")
        names.add(name)
        mcp, cli, tmux, files, unknown = map(duration, durations(seat["intervals"], start, end))
        parts.append(f'<article><h3>{name}</h3><p>Decisions: {count(seat["decisions"])} · '
                     f'Review rounds: {count(seat["rounds"])} · Switches: {count(seat["switches"])}</p>'
                     f'<p>Tier 1: {mcp} · Tier 2: {cli} · Tier 3: {tmux} · Tier 4: {files}</p>'
                     f'<small>Unobserved: {unknown}</small></article>')
    return "".join(parts) + "</div></section></main></html>"

print(render(json.load(sys.stdin)))
```
