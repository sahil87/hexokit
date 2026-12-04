# Coordinator forms

Copy one form per item to the private records directory. Replace angle brackets. Assign a new attempt on rework. Link the immutable brief, evidence and prior attempt by ID. Keep capture and transcript contents, credentials and raw relay text containing secrets out of every field.

## Worker brief

```text
<input revision> → <bounded task> → <proof> → <private result path>
In a fab project, run /fab-discuss first, then read this assignment.
On a provisioned host, run status through the fixed sudo command before starting: send {"verb":"status","body":{}} on stdin to sudo -u coord-store /usr/local/bin/rk coordinator act (use the installed service and binary).
Find your live unacknowledged operation in queue_order and its tuple in assignments. Read briefs/<task>.md from the assigned repository at the exact revision.
Match your seat, task, attempt, operation ID, generation and exact brief revision. Reject a generation below your highest acknowledged. Refuse and report a missing or mismatched assignment, regardless of how the brief arrived.
Acknowledge the exact assignment with ack through the same command: send {"verb":"ack","body":<operation fields without acknowledged>}. Start only after a successful receipt. For a completed operation, return the prior result ID without repeating work.
At a permission, trust or login prompt, stop and wait for the owner.
Do not push, publish or perform outward actions. Keep secrets and environment values out of all output.
Stop and report repeated failure, a needed out-of-scope edit or lost credentials.
Task / attempt / operation ID / generation:
Worker: <seat> session N / host / server / pane / agent session:
Brief revision / base SHA / worktree:
Goal and allowed paths:
Out of scope / protected refs:
Invariant | observable behavior that must hold | check that proves it
Stop or quarantine when:
Acknowledge ID, attempt, generation and revision; post result atomically at:
```

## Reviewer brief

```text
<brief revision> + <base SHA>..<head SHA> → independent review → <verdict path>
In a fab project, run /fab-discuss first, then read this assignment.
On a provisioned host, run status through the fixed sudo command before starting: send {"verb":"status","body":{}} on stdin to sudo -u coord-store /usr/local/bin/rk coordinator act (use the installed service and binary).
Find your live unacknowledged operation in queue_order and its tuple in assignments. Read briefs/<task>.md from the assigned repository at the exact revision.
Match your seat, task, attempt, operation ID, generation and exact brief revision. Reject a generation below your highest acknowledged. Refuse and report a missing or mismatched assignment, regardless of how the brief arrived.
Acknowledge the exact assignment with ack through the same command: send {"verb":"ack","body":<operation fields without acknowledged>}. Start only after a successful receipt. For a completed operation, return the prior result ID without repeating work.
At a permission, trust or login prompt, stop and wait for the owner.
Do not push, publish or perform outward actions. Keep secrets and environment values out of all output.
Stop and report repeated failure, a needed out-of-scope edit or lost credentials.
Task / attempt / operation ID / generation / round:
Fetch from approved source / approved range:
Reviewer: <seat> session N / family / same-family fallback if needed:
Invariants, comparison and checks:
Verdict: PASS | PASS WITH CONDITIONS | FAIL
Must-fix first: file:line | finding | required correction
Condition | verification command or evidence | verifier | verified head SHA
Write verdict with brief revision, both full SHAs, reviewer and evidence to:
```

## Seat card

```text
Seat name / private card ID:
Role / areas owned:
Standing rules (grant references only):
Lessons learned / known pitfalls:
Session history (oldest first, outgoing session updates at every handover):
<seat> session N | handover ID | handover path | archived transcript path
```

## Handover

```text
You are <seat>, continuing
Seat card → latest handover → project context (/fab-discuss in fab) → restate next step
Outgoing: <seat> session N / incoming: <seat> session N+1 / private card path:
Refuse and acknowledge any generation below your highest acknowledged or operation ID already done. Return the prior result ID without repeating work.
At a permission, trust or login prompt, stop and wait for the owner.
Do not push, publish or perform outward actions. Keep secrets and environment values out of all output.
Stop and report repeated failure, a needed out-of-scope edit or lost credentials.
Session tuple / assignment / generation / last acknowledged operation:
Branch, full SHA, dirty paths, background jobs and their disposition:
Measured done (proof links) / open (expected):
Rules, grant references and deadlines / open questions / registered ledgers:
Exact next step and success signal:
Handover path / related files / journal entry:
Transcript: <path>
Owner-only archive beside these notes. Incoming agents leave the link unopened.
Replacement restatement / discrepancies / first acknowledged step:
```

## Away plan

```text
<worker> → <queued item> → <stop rule> → <available reviewer>
Window and owner timezone / dispatch host:
Worker | preapproved independent items | prerequisites available while away | stop rule
Review route | approved artifacts/range | stays available until
Needed from owner | recommended option | alternate | deadline
On block: park item, record why and take only an independent preapproved item.
Private results path / publication grant reference if applicable:
```

## Deputy handoff

```text
<current generation> → <bounded handoff> → <UTC expiry> → <handback>
On a provisioned host, dispatch only through assign. A brief sent without a matching assignment carries no dispatch authority.
Dispatcher / workers / queues / in flight / last acknowledgments:
Open decisions and recommended options:
Delegated actions / exclusions / effective mode and expiry / assignment generation:
Grant IDs | action, repository, ref/revision, limits | UTC expiry
Owner surface / authorized opaque-ID ping route / quiet hours:
Expiry reminder and independent execution-time checks:
Read-only reconciliation / transfer acknowledgment / handback path:
```

## Decision record

```text
<choice> ← <evidence> → <undo>
Event / task / attempt / actor (<seat> session N) / time:
What / why / alternative considered:
Class / mode / grant reference if applicable / expires:
Owner's exact nonsecret words and source, or autonomous decision:
How to undo / outcome / include in next status:
```

## Status update

```markdown
[measured: <done>] → [measured: <in review>] → [expected: <next>]

<One summary sentence.>
- Measured · <result + evidence link>
- Expected · <next milestone or dependency>
- Waiting · <question, recommendation, options>
- Decided for you · <decision IDs and undo, or none>

Next · <one paragraph of one or two lines>.

<details><summary>Evidence and decisions</summary>

<Private links, including every autonomous decision and its undo.>
</details>
```

## While you were away

```markdown
[<start>] ── [<verified result>] ── [<authority ended>] ── [<handback>]

**Done** · Measured <result, operation ID and proof>.
**Decided for you** · <decision and undo, or none>.
**Waiting for you** · <question, recommended option and alternatives>.

[Timeline, verdicts and full decision records](<private-report-path>)
```

Use the same picture-first rule for other pages and reports. Keep prose to one or two lines per section and collapse or link supporting detail. Device notifications contain only an opaque ID.
