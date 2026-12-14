# Intake: Canonical Tab URL Skills, Operator Brief, and Addressing Spec (T4)

**Change**: 261214-a5fo-canonical-tab-url-skills-brief
**Created**: 2026-12-14

## Origin

> Execute step T4 (Skill bundle & topics, Operator brief canonical URLs, docs/specs/ui-state.md grammar update) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-14-canonical-tab-identity.md. Read the whole plan first (Decisions and Rules bind you), then implement only the T4 Brief.

One-shot invocation via `/fab-new`, executing step **T4** of `fab/plans/sahil/26-12-14-canonical-tab-identity.md`. Prerequisite steps **T1** (`261214-w7ks-canonical-tab-url-cli-targets`) and **T2** (`261214-845a-canonical-tab-urls-receipts-push`) are already present on this branch (`internal/tabaddr`, `xk tab url`, universal CLI target resolution with `IsSelf`/remote `/mcp`, additive `url` fields on JSON receipts, `tab_url` in `xk context save`, and canonical deep links in Web Push / `xk present --notify`).

All settled decisions from the plan bind this change:
- Primary tab identity is the real canonical HTTPS URL `<canonicalUrl>/{server}/{N}` (with optional `#%P` pane fragment; emit `/{server}/{N}` without `@`, accept `/{server}/{N}`, `/{server}/@N`, and `/{server}/%40N` on parse).
- Slash shorthand is `[<host>/]{server}/(@N|%N)[/<surface>[/<n>]]`.
- Self-identity CLI verb is `xk tab url [@N | <ref>] [--short] [--pane] [-q] [--json]`.
- Local-only fallback is `http://127.0.0.1:<port>/{server}/{N}` (from `resolveOrigin`).
- All non-exempt skill pages MUST stay ≤150 lines per `shll standards skill` and `TestSkillTopicsWithinLineBudget` (`operator` is the sole exempt operating-manual topic).

## Why

T1 and T2 shipped canonical tab URL parsing, `xk tab url`, universal CLI target resolution, additive `url` receipt fields, `tab_url` in `xk context save`, and canonical push links — yet the documentation and runtime prompts that agents actually read still teach the pre-T1 model:

1. **Agent skills are stale.** `docs/site/skill.md` and its topic pages (`messaging`, `mux`, `conductor`, `operator`, `context`, `display`) never mention `xk tab url`, canonical tab URL targets, slash shorthand, `tab_url` handoff frontmatter, canonical push links, or recording/citing operator tab URLs. Agents inside panes therefore fall back to manual `--host` / `-L` flag translation or omit links when handing off work.
2. **Headless operator runs lack direct tab links.** `operator.RenderBrief` (`app/backend/internal/operator/brief.go`) renders tracked pane items with `scope: {pane: "%N", ...}` only — no canonical tab URL or short `{server}/@N` handle — forcing headless runs to escalate and notify without ready-to-cite tab links.
3. **The addressing specification lags implementation.** `docs/specs/ui-state.md` § The Layer Stack and § Addressing Grammar still state that `host` is omitted from the address string (v1) and do not document canonical tab URLs, `[host/]{server}/@N` shorthand, or `xk tab url`.

Updating all three surfaces in one cohesive change ensures ordinary pane agents, the interactive operator chat, headless operator runs, and the machine's Conductor speak canonical tab URLs fluently and conformantly.

## What Changes

### 1. Core Skill Bundle & Topic Pages (`docs/site/skill.md`, `docs/site/skill/*.md`, embedded sync)

Update the canonical skill sources under `docs/site/`, sync them into `app/backend/cmd/rk/skill/` via `scripts/sync-skill.sh`, and keep every non-exempt page within the 150-line budget (`skillLineBudget = 150`):

- **`docs/site/skill.md`** *(currently 125 lines; budget ≤150)*:
  - Under **Where am I**: add `xk tab url` (with `--short`, `--pane`, `-q`) to print the caller's own canonical tab URL (or short address) directly.
  - Under **Capabilities**: add a one-line entry for `xk tab url [@N | <ref>] [--short] [--pane] [-q] [--json]` and state that `xk mux`, `xk tab`, and `xk board` accept canonical tab URLs (`https://…/{server}/{N}[#%P]`) and slash shorthand (`[host/]{server}/@N`, `[host/]{server}/%N`) directly (with `IsSelf` local fast-path and remote `/mcp` dispatch).
  - Under **Output & exit-code contracts**: note that `tab new`, `operator`, `conductor`, and `riff` `--json` receipts include additive `url` fields alongside `tab url`'s stdout/JSON contract.
- **`docs/site/skill/messaging.md`** *(currently 95 lines; budget ≤150)*:
  - Add a **Paste-a-URL handoff pattern** section showing:
    - Passing any canonical tab URL (`https://hk-loom2.tail1234.ts.net/hexokit/12` or `…/12#%7`) or slash shorthand (`loom2/hexokit/@12`, `hexokit/@12`) verbatim to `xk mux capture`, `xk mux send`, and `xk mux await` without manually splitting `--host` / `-L`.
    - Quoting your own `xk tab url` (or `xk tab url --pane` for multi-pane tabs) when messaging a peer or handing work off so the recipient can reply or inspect directly.
    - Noting fail-closed conflict behavior (exit `2` if a host/server-bearing target conflicts with an explicit `--host`/`-L` flag).
- **`docs/site/skill/mux.md`** *(currently 150 lines; budget ≤150 — tighten existing prose in place so line count stays ≤150)*:
  - Update **Targets** (under `xk mux send`), **Run on another machine with `--host`**, and **Gotchas** to document canonical tab URLs (`https://…/{server}/{N}[#%P]`) and slash shorthand (`[host/]{server}/@N`, `[host/]{server}/%N`) alongside `%N`, `@N`, and `=session:window`.
  - Document `IsSelf` local fast-path (no HTTP/MCP hop when targeting self), fail-closed flag conflict checks (exit `2`), `await --any` same-host requirement, and the additive `url` field emitted by `inventory --json` and `panes --json`.
- **`docs/site/skill/conductor.md`** *(currently 140 lines; budget ≤150)*:
  - Update the **Executions** table in `# Conductor note` to include an `Operator` column recording the execution's operator canonical tab URL (from `xk operator -L <slug> --dir <repo> --json`'s `result.url`).
  - Update **Start an execution**, **Inside an execution**, **Plan done**, and **Tell the user** to record and cite the execution's operator canonical tab URL when telling the user which operator needs attention or notifying on start/completion.
  - Preserve **all** invariants pinned by `TestConductorTopicRules` and `TestSkillTopicCommandsResolve` (no `--every`, `--backoff`, `--idle-every`, `--cron`, `xk mux send`, or `rk mux send`; keep every required flag/phrase).
- **`docs/site/skill/operator.md`** *(currently 243 lines; exempt from 150-line budget via `skillTopicsOverBudget["operator"] = true`)*:
  - Teach the operator chat to accept pasted canonical tab URLs and `[host/]{server}/@N` shorthand directly in user instructions (passing them straight to `xk mux capture`, `xk mux send`, `xk tab show`, etc.).
  - Teach the operator chat to cite worker canonical tab URLs (from `xk mux inventory --json`, `xk riff --json`, `xk tab url`, or the brief's `tab_url`) in status answers, escalations, and notifications.
  - Preserve all assertions in `TestOperatorTopicLoadsToolBundles` and `TestOperatorTopicWorktreeCommands`.
- **`docs/site/skill/context.md`** *(currently 71 lines; budget ≤150)*:
  - Document the optional `tab_url` key automatically stamped in the version-1 YAML header by `xk context save` when run inside a tmux pane (canonical `<canonicalUrl>/{server}/{N}` or bind-derived fallback; omitted cleanly outside tmux), and note that a picking-up agent can pass `tab_url` directly to `xk mux capture` / `xk tab show` if the source tab is still live.
  - Keep all fenced `xk context` commands valid for `TestSkillTopicCommandsResolve`.
- **`docs/site/skill/display.md`** *(currently 130 lines; budget ≤150)*:
  - Under `xk present --notify` (and browser-open push notifications): note that when the host has a ready Tailscale `canonicalUrl`, push notifications carry the canonical HTTPS tab URL (`<canonicalUrl>/{server}/{N}`) for phones and tailnet devices, staying relative `/{server}/{N}` on local-only hosts.
  - Under **Follow-up moves — `xk tab`**: mention `xk tab url` and that `xk tab` verbs accept canonical tab URLs and `[host/]{server}/@N` shorthand.

### 2. Operator Brief Canonical Tab URLs (`internal/operator`, `internal/operatorloop`, `cmd/rk`)

Keep `operator.RenderBrief` 100% pure (zero subprocesses, zero network/tmux I/O, deterministic output for identical `BriefInput`):

- **Extend `operator.BriefInput`** (`app/backend/internal/operator/brief.go`):
  ```go
  type BriefInput struct {
      State   *State
      Server  string
      Now     time.Time
      Changed []ChangedItem
      Queue   map[string]QueueEntry
      // CanonicalOrigin is the host's normalized origin (e.g. "https://hk-loom2.tail1234.ts.net"
      // or local bind URL). When empty or invalid, pane items with a resolved window ID fall
      // back to the short `{server}/@N` form.
      CanonicalOrigin string
      // PaneWindows optionally maps pane ID ("%N") -> window ID ("@M") on Server
      // so the renderer stays pure (no tmux calls).
      PaneWindows map[string]string
  }
  ```
- **Render `- tab_url:` on affected `pane` item blocks** in `writeItemBlock`:
  - Resolve the pane item's `windowID` (`@N`):
    1. Look up `paneID := scopeString(it.Scope, "pane")` in `in.PaneWindows`.
    2. If absent, fall back to `scopeString(it.Scope, "window")` or `scopeString(it.Scope, "window_id")` if present on the item's scope.
  - When a valid `windowID` (`validate.ValidateWindowID(windowID, ...) == ""`) is resolved and `server := ServerLabel(in.Server)` is valid:
    - If `in.CanonicalOrigin != ""` and `tabaddr.FormatCanonicalURL(in.CanonicalOrigin, server, windowID, "")` succeeds → emit `- tab_url: <url>` (e.g. `- tab_url: https://hk-loom2.tail1234.ts.net/work/12`).
    - Otherwise → emit short form via `tabaddr.FormatShort("", server, windowID, "")` (`- tab_url: work/@12`).
  - Place `- tab_url:` immediately after `- state:` (or `- probe:`) in the item block.
  - Omit `- tab_url:` cleanly for non-pane items (`github-pr`, `linear`, `slack`, `shell`, `task`, `note`) and for unspawned pane items (`pane: null`, no resolved window ID) so existing unspawned blocks remain concise.
  - Keep `ItemBlock(all, it)` backward-compatible (no breaking signature change; renders `- tab_url:` only if a window ID is present in `it.Scope` with a server, else unchanged).
- **Wire live callers (fail-open so offline `--state` rendering never breaks)**:
  - **`app/backend/cmd/rk/operator_brief.go`**:
    - Add testable package-level seams (`operatorBriefOriginFn`, `operatorBriefPaneWindowsFn`) defaulting to:
      - `resolveCanonicalOrigin(ctx)` for `CanonicalOrigin` (bounded `/api/health` probe with `resolveOrigin` fallback).
      - A best-effort pane→window lookup on `server` (using `tmux.ListSessions` + `tmux.ListWindowsStrict` or a single `tmux -L <server> list-panes -a -F "#{pane_id}\t#{window_id}"` via `internal/tmux`) executed **only** when the state has at least one `pane` item with a non-empty `scope.pane`, returning `nil` silently if tmux is unavailable or the server is not running.
    - Pass both into `operator.BriefInput`.
  - **`app/backend/internal/operatorloop/exec.go` & `app/backend/cmd/rk/operator_run_exec.go`**:
    - Add optional fields on `operatorloop.ExecOptions`:
      - `CanonicalOrigin func(context.Context) string`
      - `PaneWindows func(context.Context) map[string]string`
    - In `cmd/rk/operator_run_exec.go`, populate both callbacks using `resolveCanonicalOrigin` and the best-effort pane→window lookup on `server`.
    - In `mechanicalPhase`, invoke non-nil callbacks when building `operator.BriefInput` (only when `len(judgment) > 0`, right before calling `operator.RenderBrief`).
- **Update `app/backend/internal/operator/brief_rules.md`** (and regenerate `testdata/brief_golden.md` if changed):
  - Add a concise sentence under `### Notifications and escalation` instructing runs to include an affected pane item's `tab_url` (when present in its brief block) in escalation diagnosis notes so the user can jump straight to the worker tab.
  - Preserve every assertion in `TestRenderBrief_EscalationDiagnosis`, `TestRenderBrief_EscalationRulesAreConsistent`, `TestRenderBrief_EveryRkCommandCarriesTheServer`, `TestRenderedBriefCommandShapesAcceptServerFlag`, and `TestBriefTexts_StayWithinBudget`.

### 3. Addressing Grammar Spec Update (`docs/specs/ui-state.md`)

Amend `docs/specs/ui-state.md` to reflect the shipped canonical tab identity contract:
- **§ The Layer Stack**: update the `host` row from implicit/local-only to canonical host origin (`https://<host>` or `hosts.yaml` alias), noting `IsSelf` local fast-path and remote `/mcp` dispatch.
- **§ Addressing Grammar**: add the canonical tab URL and slash shorthand forms above the existing bare/flag forms:
  ```
  <canonicalUrl>/{server}/{N}[#%P]                     canonical tab URL (primary identity)
  [<host>/]{server}/(@N|%N)[/<surface>[/<n>]]          slash shorthand
  [-L <server>] [=<session>:]@N[/<surface>[/<n>]]      local / tmux-native form
  ```
  Document URL normalization rules (`/{server}/{N}` emitted without `@`; `/{server}/{N}`, `/{server}/@N`, `/{server}/%40N` accepted on parse; optional `#%P` fragment targets a specific pane, omitted defaults to agent pane), shorthand pivot rules (`@N`/`%N` pivot; `%N` forbids surface suffixes), fail-closed flag conflict exit `2` against `--host`/`-L`, and that `@rk_win_layout` leaves remain same-server `@N/<kind>`.
- **§ `rk tab` — The CLI Surface**: add `rk tab url [@N | <ref>] [--short] [--pane] [--json]` to the CLI table and state that `rk tab` target arguments accept canonical tab URLs and `[host/]{server}/@N` shorthand.

### 4. Tests & PR Evidence

- **Unit tests**:
  - `app/backend/internal/operator/brief_test.go`: test `- tab_url:` with `CanonicalOrigin` (HTTPS URL), without `CanonicalOrigin` (short `{server}/@N` fallback), with `PaneWindows` lookup and `scope.window` fallback, omitted for unspawned (`pane: null`) and non-pane items, golden determinism, and `rulesBudget`.
  - `app/backend/cmd/rk/operator_brief_test.go`: verify `operator brief` wires origin + pane-window seams and degrades cleanly when daemon/tmux is offline.
  - `app/backend/internal/operatorloop/` & `app/backend/cmd/rk/operator_run_exec_test.go`: verify `CanonicalOrigin` and `PaneWindows` flow through `ExecOptions` into the rendered brief.
  - `app/backend/cmd/rk/skill_test.go`: verify all drift-guard, line-budget (`≤150`), command-resolution (`TestSkillTopicCommandsResolve`), and topic-rule tests pass; add focused assertions covering the new canonical-URL rules (e.g., `xk tab url` in core bundle, `tab_url` in context topic, operator URL column in conductor Executions table, and ensuring fenced commands in `messaging` and `display` also resolve cleanly if added to `TestSkillTopicCommandsResolve`).
- **Verification**: `just lint` and `just test-backend-race` (and `just test-demo` for the CLI demo).
- **PR Evidence**: add a CLI demo command list at `app/backend/tests/demo/<name>.demo` and produce a Before/After transcript via `just demo <name> --before` demonstrating the updated `xk skill` / `xk skill messaging` / `xk skill conductor` / `xk operator brief` output.

## Affected Memory

- `run-kit/operator-brief`: (modify) Document `BriefInput.CanonicalOrigin` and `BriefInput.PaneWindows`, the `- tab_url:` line emitted on pane item blocks (canonical URL with `{server}/@N` short fallback, omitted when unresolvable), caller wiring in `rk operator brief` and `operatorloop`, and the `rk skill operator` pasted-URL/citation additions.
- `run-kit/conductor`: (modify) Document the `Operator` canonical tab URL column in the Conductor note's Executions table and citing the operator's canonical tab URL in handoffs/notifications (`rk skill conductor`).
- `run-kit/agent-messaging`: (modify) Note the canonical tab URL and `[host/]{server}/@N` handoff/target coverage in `rk skill messaging` and `rk skill mux`.
- `run-kit/agent-context`: (modify) Note `tab_url` frontmatter documentation in `rk skill context`.
- `run-kit/toolkit-standards`: (modify) Record updated embedded skill bundle + topic pages staying within the 150-line budget and drift-guard coverage.

## Impact

- **Docs & embedded skill copies**:
  - `docs/site/skill.md`
  - `docs/site/skill/{messaging,mux,conductor,operator,context,display}.md`
  - `app/backend/cmd/rk/skill/{skill,messaging,mux,conductor,operator,context,display}.md` (via `scripts/sync-skill.sh`)
  - `docs/specs/ui-state.md`
- **Go backend**:
  - `app/backend/internal/operator/{brief.go,brief_rules.md,brief_test.go,testdata/brief_golden.md}`
  - `app/backend/internal/operatorloop/{exec.go,exec_test.go}`
  - `app/backend/cmd/rk/{operator_brief.go,operator_brief_test.go,operator_run_exec.go,operator_run_exec_test.go,skill_test.go}`
  - `app/backend/internal/tmux/` (only if a helper for `pane_id -> window_id` map on a server does not already exist; reuse `tmux.ListSessions` + `tmux.ListWindowsStrict` or a thin helper inside `internal/tmux/` per `code-quality.md` — never inline tmux commands outside `internal/tmux/`)
- **Demo**:
  - `app/backend/tests/demo/<name>.demo` (CLI Before/After transcript for Constitution § PR Evidence)

## Open Questions

None — all design choices are settled by `fab/plans/sahil/26-12-14-canonical-tab-identity.md`, `shll standards skill`, and the existing `internal/operator` / `cmd/rk` architecture.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Follow all T4 scope items and canonical URL / shorthand formats from `26-12-14-canonical-tab-identity.md` verbatim (`<canonicalUrl>/{server}/{N}[#%P]`, `[host/]{server}/@N`, `xk tab url`, ≤150-line non-exempt skill topics) | Explicitly settled in the plan's Decisions table and T4 Brief; T1 and T2 are already merged on this branch | S:95 R:95 A:95 D:95 |
| 2 | Certain | Keep `operator.RenderBrief` pure by passing `CanonicalOrigin string` and `PaneWindows map[string]string` on `BriefInput`, with best-effort caller-side resolution in `cmd/rk/operator_brief.go` and `cmd/rk/operator_run_exec.go` → `operatorloop.ExecOptions` | `docs/memory/run-kit/operator-brief.md` requires `RenderBrief` to spawn nothing, write nothing, and be byte-identical for identical input; callers already own tmux/daemon I/O and fail-open offline `--state` rendering | S:80 R:90 A:90 D:85 |
| 3 | Certain | Emit `- tab_url: <canonicalURL>` on affected `pane` item blocks when a window ID resolves, falling back to `- tab_url: {server}/@N` when `CanonicalOrigin` is empty, and omitting `- tab_url:` on non-pane or unspawned (`pane: null`) items | Matches T4 Brief verbatim ("when derivable from server + window ID + host `canonicalUrl`, else short `{server}/@N`") and avoids placeholder clutter on held/non-pane items | S:85 R:90 A:85 D:80 |
| 4 | Certain | Tighten existing prose in `docs/site/skill/mux.md` (currently 150 lines) and `docs/site/skill/conductor.md` (currently 140 lines) in place while adding T4 content so every non-exempt topic page passes `TestSkillTopicsWithinLineBudget` (≤150 lines) and `TestConductorTopicRules` | `shll standards skill` and `skill_test.go` enforce a hard 150-line ceiling on every topic except `operator`, plus strict command-resolution and Conductor rule checks | S:85 R:95 A:90 D:85 |
| 5 | Certain | Add a brief citation instruction for `tab_url` under `### Notifications and escalation` in `brief_rules.md` (updating `testdata/brief_golden.md`) while keeping all existing rule tests and `rulesBudget` green | Closes the loop so headless operator runs actually cite the brief's new `tab_url` field in escalation diagnoses, directly fulfilling T4's stated goal | S:75 R:90 A:80 D:75 |
| 6 | Confident | Keep `operator.ItemBlock(all, it)` signature unchanged for `xk operator track show` rather than breaking callers; wire live `CanonicalOrigin` + `PaneWindows` exclusively into `RenderBrief` (`xk operator brief` and headless `operatorloop`) | T4 specifically targets `internal/operator/brief.go` for headless operator runs and `xk operator brief`; keeping `ItemBlock` backward-compatible avoids unnecessary signature churn | S:70 R:90 A:75 D:70 |

6 assumptions (5 certain, 1 confident, 0 tentative, 0 unresolved).
