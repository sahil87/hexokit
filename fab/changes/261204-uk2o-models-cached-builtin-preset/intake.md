# Intake: Models Without the Wait; the Built-in Preset From gig

**Change**: 261204-uk2o-models-cached-builtin-preset
**Created**: 2026-12-04

## Origin

> Execute step K2 (Models without the wait; the built-in preset from gig) of the plan at
> /home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-04-gig-settings-contract.md. Read the whole plan
> first (Decisions and Rules bind you), then implement only the K2 Brief. The open decision for the
> built-in preset is the user's to make at this intake: stop at intake and ask.
>
> After /fab-new creates the change, run `fab status set-base-branch <new-change> 261204-gaym-preset-editor-new-contract`.

One-shot `/fab-new` driven by the settings-contract plan (gig repo, `fab/plans/sahil/26-12-04-gig-settings-contract.md`,
on gig `main`). The plan's **Decisions** table and **Rules for the operator** bind this change; only the
**K2 Brief** is in scope. This change is **stacked on K1** (`261204-gaym-preset-editor-new-contract`, hexokit
PR #1250, still a draft): its base branch is K1's branch, not `main`.

State of the dependencies at intake (checked 2026-12-04):

- **C1** (gig PR #27, "The preset write contract") — merged on gig `main`.
- **C2** (gig PR #28, "Two reads — cached models and the built-in preset mark") — merged on gig `main` (`d1a1b09`).
  C2's intake chose **option (a)** of the plan's open decision: gig ships `builtin` on `gig preset ls --json` rows
  **and** accepts a context-hook answer `{"builtin": true, "source": "…"}` that names the built-in preset.
  A non-boolean `builtin`, or `builtin` together with a non-empty `preset`, is skipped with a warning.
  `gig who --json` for a `builtin` hook answer is byte-identical to the explicit `{"preset":"claude"}` answer.
- **K1** (hexokit PR #1250) — open draft; K2 builds on its `gigsettings` client and Agents tab.
- **RG** not yet cut: latest gig tag is `v0.4.0`. K1's doctor floor `minGigPresetVersion = "v0.5.0"`
  (`app/backend/cmd/rk/doctor_gig.go:52`) is the release that will carry C1 **and** C2, so K2 needs no new floor.

### Rule 6 — the changed calls, run once against gig built from gig `main` (`ae64e40`)

Built with `go build ./cmd/gig` from `git archive origin/main` into the session scratchpad; run with `$HOME`
pointed at an empty temporary directory (no real config touched).

`gig preset ls --json` (each row gains `builtin`; exactly one is `true`):

```json
{ "schema": 1, "result": [
  { "name": "claude", "source": "shipped", "description": "Claude Code for session and worker; the built-in default", "default": false, "builtin": true },
  { "name": "claude-codex", "source": "shipped", "description": "…", "extends": "claude", "default": false, "builtin": false },
  { "name": "claude-kimi",  "source": "shipped", "description": "…", "extends": "claude", "default": false, "builtin": false },
  { "name": "codex", "source": "shipped", "description": "OpenAI Codex for session and worker", "default": false, "builtin": false }
], "warnings": [] }
```

`gig models --json --cached` (exit 0, no discovery run; on an empty state dir every CLI is `from: definition`):

```json
{ "schema": 1, "result": [
  { "cli": "agy", "discovery": "none", "from": "definition", "models": [ { "id": "gemini-3.1-pro-high", "label": "gemini-3.1-pro-high", "efforts": [], "default": false, "source": "definition" }, … ] },
  { "cli": "claude", "discovery": "claude", "from": "definition", "models": [ { "id": "opus", "efforts": ["low","medium","high","xhigh","max"], … }, … ] },
  { "cli": "codex", "discovery": "codex", "from": "definition", … }, …
] }
```

`gig models --json --cached --refresh` → exit **2**, stderr `gig: --cached cannot be combined with --refresh`,
stdout envelope `{"schema":1,"error":{"code":"usage","message":"--cached cannot be combined with --refresh"}}`.

A context hook printing `{"builtin": true, "source": "tab demo"}` (registered with `gig hook add hk -- <script>`):
`gig who session --json` resolves `preset: "claude"`, warnings `[]`; the human `gig who session` shows
`preset   claude    hook hk (tab demo)`.

`from` values gig can report per CLI (from `src/internal/models/lookup.go`): `cache` (entry < 24 h for the current
`discover` spec, with `fetched_at`), `stale-cache` (older entry, with `fetched_at`; with `--cached` no warning),
`definition` (no entry / no `discover`), and — only on a discovering read such as `--refresh` — `discovered`
(with `fetched_at`). On `--refresh`, a CLI whose discovery fails **keeps its old cache entry**: gig serves it as
`stale-cache` with the warning `<cli>: model discovery failed: <err>; using models cached at <time>`, and writes
nothing; with no prior entry it falls back to `definition` with a warning. `gig models` exits 0 when at least one
CLI answered, 1 when none did.

### Rule 8 — fab-kit check

fab-kit parses `gig who --json` and starts agents through gig. K2 changes no gig command. Its one indirect touch
is the hexokit context hook, which fab-kit's `gig who` calls inside a hexokit pane go through: per C2, a
`{"builtin": true}` hook answer gives a `gig who --json` byte-identical to today's `{"preset":"claude"}` answer, so
fab-kit sees no difference. No fab-kit change; nothing to stop for.

## Why

Two of the seven problems the plan names are K2's:

- **Problem 6 — the models read can stall the page.** `Client.Models` runs `gig models --json`, which runs
  discovery on a cache miss — up to 3 s per CLI — so hexokit bounds it at a special 15 s (`ModelsTimeout`,
  `app/backend/internal/gigsettings/exec.go:24`). Opening the Agents tab on a cold cache waits on every CLI's
  discovery before the model cells fill. With C2, `gig models --json --cached` never discovers and answers from
  disk, so the open is instant and the ordinary 5 s bound applies. Discovery becomes an explicit user action
  (a refresh), which is when its cost is expected.
- **Problem 7 — hexokit hardcodes gig's built-in preset.** `GigBuiltinPreset = "claude"`
  (`app/backend/internal/riff/gig.go:43`) is used in two places to turn hexokit's reserved `none` pick into
  `claude`: the daemon's `whoPreset` (spawn path) and the context hook's `pickGigContextAnswer`
  (`app/backend/cmd/rk/gig_context.go:94`). A third copy is UI text: `PRESET_UNSET_LABEL = "None — gig's built-in
  default (claude)"` (`app/frontend/src/components/settings-agents-panel.tsx:58`). If gig ever changes its
  built-in, hexokit silently answers the wrong preset. Whether and how to remove these is the open decision
  (see Open Questions) — gig now supports option (a).

If not done: the Agents tab keeps its slow cold open, the page keeps a special timeout for one read, there is no
way to refresh models from the page, and gig's built-in stays copied in hexokit.

## What Changes

### Part 1 — Models from the cache, with a refresh action

**Backend (`app/backend/internal/gigsettings`)**

- `Client.Models` calls `gig models --json --cached` under the ordinary `c.Timeout` (5 s). Today:

  ```go
  // client.go:314
  func (c *Client) Models(ctx context.Context) (*ModelsDocument, error) {
      doc := &ModelsDocument{Models: []CLIModels{}}
      args := []string{cmdModels, flagJSON}
      r, err := c.run(ctx, c.ModelsTimeout, nil, args...)
  ```

  After: `args := []string{cmdModels, flagJSON, flagCached}` and `c.run(ctx, c.Timeout, …)`. New consts
  `flagCached = "--cached"`, `flagRefresh = "--refresh"`.
- New `Client.RefreshModels(ctx)` runs `gig models --json --refresh` and decodes the same `ModelsDocument`
  (envelope warnings carried in `Warnings`). Refresh runs discovery, so it keeps a long bound: the existing
  15 s constant is kept **for refresh only** and renamed to say so (`RefreshTimeout`; the `Client` field
  likewise), and its doc comment changes from "a cold discovery can be slow" to the refresh case.
- A refresh that gig fails outright (exit 1: no CLI answered) surfaces as the usual `ExitError`, mapped by the
  existing `writeGigError`; the client never retries.

**API (`app/backend/api`)**

- `GET /api/gig/models` (`handleGetGigModels`) unchanged in shape; it now reads the cache only. Its doc comment
  ("returns gig's cached model discovery … so a slow discovery never delays the list") is updated.
- New `POST /api/gig/models/refresh` (`handleRefreshGigModels`) → `Client.RefreshModels` → `200` with the same
  body as `GET /api/gig/models`: `{"models": [{cli, discovery?, from?, fetched_at?, models: [...]}], "warnings"?}`.
  POST because it runs discovery and writes gig's cache. Registered in `router.go` beside the GET
  (line ~1246). The route is justified by the plan's K2 Brief; `docs/specs/api.md` gets the row.

**Frontend**

- `app/frontend/src/api/client.ts`: `getGigModels()` doc comment updated (cache only, instant);
  new `refreshGigModels(): Promise<GigModelsDocument>` POSTing `/api/gig/models/refresh`. `GigCliModels.from`
  stays `string`.
- `app/frontend/src/components/settings-agent-presets.tsx`: `useModelsByCli()` (read once, "never refreshed
  from here") becomes a hook that also exposes the per-CLI entries (`cli`, `from`, `fetched_at`), a `refresh()`
  action, a busy flag and the last refresh's warnings/error.
- **A refresh action in the Agents tab**: a small "Models" strip in the Agents tab (beside/under the Presets
  section, where the model cells live) listing each CLI with where its list came from:
  - `from: cache` or `discovered` → `fetched <relative time>` (from `fetched_at`)
  - `from: stale-cache` → `fetched <relative time>` **and** a "refresh due" mark
  - `from: definition` → `from its definition` (no `fetched_at`)

  and a **Refresh models** button calling `refreshGigModels()`. While running, the button is disabled and reads
  `Refreshing…`. On success the strip and every model cell redraw from the reply, and gig's `warnings` (e.g.
  `codex: model discovery failed: …; using models cached at …`) are shown under the strip. On a failed request
  (non-2xx), the previous list is kept unchanged and gig's error message is shown.
- UI change ⇒ a `just demo` recording on the PR (Constitution § PR Evidence) and a Playwright e2e spec where
  possible.

**Fakes (Rule 6)**

- `app/backend/internal/testutil/gig.go`: the fake gig answers `models --json --cached` and
  `models --json --refresh` with the shapes above and **records its argv**, so tests can assert `--cached` on
  open and no discovery (`--refresh` absent) until the button is pressed.
- `app/frontend/tests/e2e/_gig-stub.ts`: `MODELS` entries carry realistic `from`/`fetched_at` (one `cache`, one
  `stale-cache`, one `definition`); the stub routes `POST models/refresh`, and can be told to fail it.
- `app/frontend/src/test-utils/gig-fixtures.ts` / demos updated likewise.

**Behavior to test (the Brief's minimum)**

- Opening the tab never runs discovery: the fake gig's recorded argv for the models read is
  `models --json --cached`, and no call carries `--refresh`.
- Refresh passes `--refresh`; a failure shows gig's warning/error and keeps the old list.
- Also: the cached read uses the ordinary timeout (the 15 s bound is used only by refresh); a `stale-cache` CLI is
  marked due for a refresh; `fetched_at` is shown for `cache`/`stale-cache`/`discovered`.

### Part 2 — The built-in preset from gig

**Decided at intake: option (a)** — the user chose "Hook + daemon" (asked 2026-12-04, plan open decision for
C2/K2). Per the plan: `GigBuiltinPreset = "claude"` in `internal/riff/gig.go` and its use in
`cmd/rk/gig_context.go` go. C2's part 2 was not dropped (gig shipped option (a)), so this part is in scope.

The change:

- **Context hook** (`cmd/rk/gig_context.go`): a stored `none` answers `{"builtin": true, "source": "<tab|group|workspace …>"}`
  instead of `{"preset": "claude", …}`. `gigContextAnswer` becomes
  `{ Preset string \`json:"preset,omitempty"\`; Builtin bool \`json:"builtin,omitempty"\`; Source string \`json:"source"\` }`
  — `preset` must be absent when `builtin` is true (gig skips `builtin` + non-empty `preset` with a warning).
  The hook still runs one tmux query and never calls gig or the daemon (300 ms budget).
- **Daemon spawn path** (`internal/riff/gig.go`): `whoPreset("none")` stops returning the constant; the daemon
  learns the built-in name from the `builtin: true` row of `gig preset ls --json` (riff already lists presets for
  `CheckPresetMember`/`CheckPickedPreset`), then calls `gig who … --preset <that name>` /
  `gig start … --preset <that name>` as today. `gigsettings.Preset` gains `Builtin bool \`json:"builtin"\``.
  If the list cannot be read or no row is marked, resolution proceeds **without** `--preset` (gig's own chain),
  with a logged warning — the same floor the existing stale-preset retry uses.
- `GigBuiltinPreset` is deleted.
- **UI label**: `PRESET_UNSET_LABEL` stops naming `claude`; it reads `None — gig's built-in default (<name>)`
  with `<name>` from the `builtin` row of the preset list the panel already reads (`GigPresetRow` gains
  `builtin?: boolean`), or `None — gig's built-in default` when no row is marked.
- Tests: the hook prints `{"builtin":true,"source":"tab w"}` for a tab `none` and never a `preset` key with it;
  a `none` spawn runs `gig preset ls --json` and then `who --preset <builtin row>`; a fake gig whose built-in row is
  named something other than `claude` is followed; no `"claude"` literal remains as the built-in stand-in.

Rejected at intake: **(b)** (only the daemon/UI read the row; the hook keeps the constant — leaves one copy and buys
little, per the plan) and **(c)** (drop Part 2; the constant stays in both places).

## Affected Memory

- `run-kit/configuration`: (modify) the gig settings client — the models read is `--cached` under the ordinary 5 s
  timeout; refresh is its own call under the long bound; the "models picker uses … 15 s timeout" design decision
  is replaced
- `run-kit/api-and-sockets`: (modify) `GET /api/gig/models` reads the cache only; new `POST /api/gig/models/refresh`
- `run-kit/ui/dialogs-and-state`: (modify) Settings > Agents — the Models strip and Refresh action; the machine-default
  "None — gig's built-in default (…)" label (if Part 2 keeps the label change)
- `run-kit/rk-riff`: (modify) `none` no longer passed as the `claude` constant; the built-in
  name comes from gig's `builtin` row; `GigBuiltinPreset` removed from the file inventory
- `run-kit/architecture/cli`: (modify) the `gig-context` hook answers `{"builtin":true,"source":…}` for a stored `none`
- `run-kit/ui/sidebar`: (modify) the inheritance-ladder prose naming gig's built-in as `claude`

## Impact

- Backend: `app/backend/internal/gigsettings/{client.go,exec.go,types.go,gigsettings_test.go}`,
  `app/backend/api/{gig_presets.go,router.go,gig_presets_test.go}`, `app/backend/internal/testutil/gig.go`;
  Part 2: `app/backend/internal/riff/gig.go` (+ tests), `app/backend/cmd/rk/gig_context.go` (+ tests).
- Frontend: `app/frontend/src/api/client.ts` (+ test), `components/settings-agent-presets.tsx`,
  `components/settings-agents-panel.tsx` (Part 2 label), their tests, `test-utils/gig-fixtures.ts`,
  `tests/e2e/_gig-stub.ts`, an e2e spec, the demo spec for the recording.
- Specs: `docs/specs/api.md` (new route row).
- No gig change, no fab-kit change. No new dependency. Requires gig ≥ v0.5.0 (RG) — already the doctor floor.
- Stacked on K1 (PR #1250); rebases onto `main` after K1 merges.

## Open Questions

None blocking. The plan's open decision for the built-in preset was asked and resolved at intake: option (a).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Only the K2 Brief is in scope; the plan's Decisions and Rules bind (tests first in a separate `test:` commit per part; fakes updated; no installs) | User instruction and plan Rules 2–6, 11 | S:95 R:85 A:95 D:95 |
| 2 | Certain | Change is stacked on K1: base branch `261204-gaym-preset-editor-new-contract` | User instruction; K1 PR #1250 still open | S:95 R:80 A:95 D:95 |
| 3 | Certain | `Client.Models` calls `gig models --json --cached` under the ordinary 5 s timeout | K2 Brief, verbatim; C2 merged and verified against gig main | S:95 R:85 A:95 D:95 |
| 4 | Certain | Refresh calls `gig models --json --refresh` and shows each CLI's `fetched_at`; `stale-cache` marked as due | K2 Brief, verbatim | S:90 R:80 A:90 D:85 |
| 5 | Confident | A refresh failure keeps the old list: gig itself serves a failed CLI's old entry as `stale-cache` with a warning; a failed request leaves the page's previous list in place and shows gig's error | Verified in gig `lookup.go` `discoverOne`; Brief says "shows gig's warning and keeps the old list" | S:80 R:80 A:80 D:75 |
| 6 | Confident | Refresh keeps the 15 s bound (renamed for refresh); only the cached read drops to 5 s | Brief drops the limit for `Client.Models` only; discovery is up to 3 s per CLI so 5 s is too short for a refresh | S:55 R:85 A:60 D:55 |
| 7 | Confident | New route `POST /api/gig/models/refresh` returning the models document | Mirrors existing `/api/gig/presets/<verb>` POSTs; route justified by the plan | S:50 R:75 A:60 D:50 |
| 8 | Confident | A compact "Models" strip in the Agents tab with per-CLI source/`fetched_at`, a "refresh due" mark for `stale-cache`, and a Refresh models button | Brief gives behavior, not layout | S:45 R:80 A:45 D:40 |
| 9 | Certain | No doctor floor change: `minGigPresetVersion = v0.5.0` is the release (RG) carrying C1 and C2 | gig's latest tag is v0.4.0; RG is `just release minor` | S:80 R:90 A:90 D:85 |
| 10 | Certain | No fab-kit change; the hook's `builtin` answer gives fab-kit a byte-identical `gig who --json` | Plan Rule 8; C2 PR body states the byte-identity | S:85 R:85 A:90 D:90 |
| 11 | Certain | Built-in preset: option (a) — hook answers `{"builtin": true, "source": …}` for a stored `none`; daemon and Settings label take the name from the `builtin` row of `gig preset ls --json`; `GigBuiltinPreset` deleted | Asked — user chose (a) "Hook + daemon" at intake; matches gig C2 | S:95 R:70 A:95 D:95 |
| 12 | Confident | When the preset list is unreadable or has no `builtin` row, a `none` spawn resolves without `--preset` (gig's own chain) with a logged warning; the label drops the parenthesised name | Reuses the existing stale-preset retry floor instead of a second constant; doctor floor v0.5.0 makes it a degraded path only | S:50 R:80 A:55 D:45 |

12 assumptions (7 certain, 5 confident, 0 tentative, 0 unresolved).
