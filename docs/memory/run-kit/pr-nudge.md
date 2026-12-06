---
type: memory
description: "Daemon PR nudges for idle agents with failing CI or merge conflicts. Covers eligible windows and owner selection, short facts-only messages, delivery through the shared send path, conditional tmux stamps, deduplication and round caps, retries, notifications, and the live setting and dev gate."
---
# PR Nudge Tracker

**Domain**: run-kit

## Overview

The daemon sends a short PR status message to the agent working on an open PR with failing CI or merge conflicts. The [viewer PR collector](/run-kit/architecture/pr-status.md) supplies the conditions and head commit. The [agent send path and its delivery limits](/run-kit/agent-send.md#send-path) apply to the resolved agent pane. (h1vs)

## Requirements

### Requirement: Eligibility and ownership

The tracker evaluates each successful server observation, including headless polls for managed servers. It evaluates failing CI (`ci`, `PrChecks == "fail"`) and merge conflicts (`conflict`, `PrMergeable == "CONFLICTING"`) independently. Each poll considers current conditions, so a PR that is already failing when first observed can receive a nudge. The live viewer status must identify an open PR and its head. Drafts qualify. A window must have a resolvable agent pane, and operator windows and windows with `@rk_win_pr_nudge=off` are excluded.

For each PR URL on each tmux server, the eligible fab-bound window wins over other eligible windows. The lowest numeric window ID breaks ties. A busy owner keeps ownership. The tracker waits for both the owner window and its resolved agent pane to be exactly idle. Delivery re-fetches the server snapshot and checks the current owner, PR, head, condition, opt-out, and idle state. A successful poll reserves one action per window, and delivery runs outside the hub lock. A retired server or a successful observation that omits a window removes its in-memory tracker state.

#### Scenario: The owner becomes idle after a push

- **GIVEN** the owning agent is busy while a PR has failing CI
- **WHEN** the agent becomes idle after the PR head advances
- **THEN** any nudge describes the failure at the newly observed head

### Requirement: Facts-only delivery and retries

The tracker composes the following text as a plain string. `<sha7>` is the first seven characters of the head OID, or the whole OID when shorter.

```text
HexoKit PR watch: CI is failing on PR #<number> at <sha7> (`gh pr checks <number>`).
HexoKit PR watch: PR #<number> has merge conflicts with its base branch at <sha7>.
```

It sanitizes the line with `inject.Sanitize` and invokes `injectIntoPane` with submit enabled. A successful send counts as delivered. An error from that path leaves the delivery unstamped. The tracker waits at least 60 seconds before another attempt for that kind and head. The third failed attempt stops retries and sends one best-effort notice. Failed-attempt counts are in memory and cover up to eight heads per window and PR. A failed stamp write after a successful send leaves a receipt in memory with the PR, kind, and head. The next reconciliation applies the receipt to the fresh stamp without sending the message again.

### Requirement: Durable delivery and cap

The window option `@rk_win_pr_nudge_state` stores one compact JSON object with a PR URL in `pr` and a `kinds` object keyed by `ci` and `conflict`. An entry stores `head`, `rounds`, optional `previousHeads`, and optional `capNotified`. Each kind retains up to eight delivered heads, including the current stamp head. A retained head is deduplicated even after the branch revisits it or the daemon restarts.

A fresh CI pass or `MERGEABLE` observation resets the corresponding round count and cap marker while preserving delivered heads. A different known PR starts a new stamp. A confirmed closed or merged PR clears the stamp. Malformed values are treated as absent. Reconciliation applies recoveries and any unstamped successful delivery before another send and conditionally writes against the option value read from tmux. A concurrent edit takes precedence over a stale write. Both window options round-trip through [layout snapshots](/run-kit/layout-snapshots.md).

The third delivered round persists the cap marker before notifying and stops further automatic nudges of that kind until its recovery. Both the cap and retry-exhaustion notifications use the waiting-push delivery paths, the title `PR #<number> needs attention`, and the window deep link. The [operator run brief](/run-kit/operator-brief.md) uses the stamp to defer its own fix request when the current head is covered below the cap.

### Requirement: Settings and build gate

`pr_nudge` defaults to true and is configurable in YAML or through the settings API. It has no Settings dialog row. API writes reapply it to the running hub. A dev build requires `RK_DEV_ALWAYS_ON=1` at startup to allow actuation, including when the setting is enabled through the API. Disabling the tracker cancels its context and drops its in-memory state. The durable window stamp supplies delivered history when the tracker is enabled again. [Configuration](/run-kit/configuration.md)

## Design Decisions

### Use the existing delivery mechanism as-is

**Decision**: The tracker owns eligibility, facts-only text, retry policy, and stamp reconciliation. It uses the same agent send adapter as the daemon's other callers.  
**Why**: Delivery behavior belongs to the send mechanism shared by every caller. Improvements there benefit interactive and unattended sends.  
**Rejected**: Tracker-specific input validation and submission verification would create separate delivery behavior for PR nudges.  
*Introduced by*: 261205-h1vs-pr-nudge-tracker
