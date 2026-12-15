# Intake: Agent Chat Transcript and Bundle Export via gig

**Change**: 261215-rkud-gig-chat-export-transcript
**Created**: 2026-12-15

## Origin

> Follow-up to `gig` PR #59 (released in `gig v0.5.16`), which added `gig chat export` (`ls`, `show`, `rm`, `render`) and `gig chat import`. User asked to wire `gig chat export` and `gig chat export render` into HexoKit to fix the broken "Export chat transcript" experience on agent tabs, offering clean Markdown transcript download and portable `.tar.gz` snapshot bundle export.

Key design decisions carried over from our two-part discussion:
1. Keep `gig` as the sole owner of agent CLI chat formats and export/render logic (Constitution III: Wrap, Don't Reinvent); HexoKit calls `gig chat export` and `gig chat export render` through `internal/gigfacts` on the shared `internal/gigsettings` runner.
2. Derive per-window `agentCanExport` server-side from `gig`'s `can.export` capability + `conversationAvailable` (Constitution X), so any CLI `gig` marks exportable works without hardcoding provider names, and older `gig` versions lacking `can.export` degrade gracefully to `false`.
3. Expose a mutating `POST /api/windows/{windowId}/chat-export` endpoint (Constitution IX: Uniform HTTP Verb — `gig chat export` writes a durable snapshot to `<state>/gig/exports/<id>/`) supporting a closed typed format enum (`md` and `tar.gz`).
4. Surface both **"Download chat transcript"** (`.md · full conversation`) and **"Export chat bundle"** (`.tar.gz · portable snapshot`) across all three terminal export surfaces — desktop tty tile header `⇩` menu (`surface-layout.tsx`), top-bar `More controls` → `Export terminal output` (`minimal-terminal.tsx` / `top-bar.tsx`), and the command palette (`app.tsx`, Constitution V: Keyboard-First) — while keeping the existing 4 client-buffer / pane-history rows intact for shell tabs and existing tests.

## Why

Today, HexoKit's terminal export menu (`⇩` / `More controls → Export terminal output` / `Terminal: …` palette actions) only supports xterm client-buffer dumps (`Download snapshot .html`, `Download transcript .txt`, `Copy visible screen`) and tmux `capture-pane -S -` (`Download pane history`, which is disabled on alternate-screen panes because tmux holds no scrollback for alt-screen TUIs).

Because coding agent TUIs (Claude Code, Codex, pi, Copilot, OpenCode, Kimi, agy) run on the alternate screen, clicking **"Download transcript"** on an agent tab produces a truncated/mangled xterm viewport buffer instead of the actual conversation, and **"Download pane history"** is permanently disabled.

With `gig v0.5.16` shipping `gig chat export <cli>:<id> [--out <file.tar.gz>] --json` and `gig chat export render <id> --format md --json`, HexoKit can offer real, full-conversation exports directly from agent tabs:
- **Markdown transcript (`.md`)**: clean, readable full conversation (including tool inputs and outputs) rendered by `gig chat export render`.
- **Portable chat bundle (`.tar.gz`)**: immutable `YYMMDD-xxxxxx` snapshot ready to import on another machine or into another agent CLI via `gig chat import`.

## What Changes

### 1. `internal/gigfacts` — Capabilities, Cache Bump, and Export/Render Wrappers

- **`app/backend/internal/gigfacts/gigfacts.go`**:
  - Extend `Can` struct with `Export bool` (`json:"export"`) and `Import bool` (`json:"import"`).
  - Add `(f Facts) CanExport(name string) bool` (true when CLI exists and `cli.Can.Export`).
- **`app/backend/internal/gigfacts/cache.go`**:
  - Bump `cacheVersion` from `3` → `4` (version 3 seed caches lack `can.export`/`can.import`, so they must be refused and re-read from `gig clis --json --full`).
- **`app/backend/internal/gigfacts/chat.go`**:
  - Add `ValidExportID(id string) bool` enforcing `^[0-9]{6}-[0-9a-z]{6}$` (Constitution I input floor).
  - Add `ErrChatExportUnsupported` / reuse `ErrInvalidChat` and `ErrChatNotFound` sentinel error mapping matching `ChatPath` and `ChatStats`.
  - Add `ChatExportResult` struct matching `gig chat export <ref> --json` schema-1 result (`id`, `path`, `archive`, `turn_count`, `digest`, `redacted`, `has_native`, `has_summary`, `exported_at`).
  - Add `ChatExportRenderResult` struct matching `gig chat export render <id> --format md --json` schema-1 result (`id`, `format`, `markdown`, `out`).
  - Add `ChatExport(ctx context.Context, ref string, outArchive string) (ChatExportResult, error)`:
    - Validates `ValidChatRef(ref)` first.
    - Runs `gig chat export <ref> [--out <outArchive>] --json` through `gigsettings.ReadJSON` with `gigsettings.RefreshTimeout` (15 s — covers OpenCode's export subprocess).
    - Validates non-empty `id` passing `ValidExportID`.
  - Add `ChatExportRender(ctx context.Context, exportID string) (ChatExportRenderResult, error)`:
    - Validates `ValidExportID(exportID)` first.
    - Runs `gig chat export render <exportID> --format md --json` through `gigsettings.ReadJSON` with `gigsettings.Timeout`.
- **Fixtures & Test Stubs**:
  - Update `app/backend/internal/gigfacts/testdata/clis-full.json` to add `export`/`import` booleans under each CLI's `can` object (`claude`, `codex`, `pi`, `copilot`: `export: true, import: true`; `opencode`, `kimi`, `agy`: `export: true, import: false`; `gemini`: `export: false, import: false`) without changing existing `locate` fields that existing tests assert on.
  - Update `app/backend/internal/gigfacts/gigfactstest/gigfactstest.go` to expose `CanExport` / `CanImport` on `FactCLI`.
  - Extend `app/backend/internal/testutil/gig.go` (`GigStub`) so backend tests can script `gig chat export` and `gig chat export render` responses cleanly.

### 2. `internal/tmux` and `internal/sessions` — Server-Derived `agentCanExport`

- **`app/backend/internal/tmux/tmux.go`**:
  - Add `AgentCanExport bool` (`json:"agentCanExport,omitempty"`) to `WindowInfo`, adjacent to `AgentCanFork`.
- **`app/backend/internal/sessions/sessions.go`**:
  - Add `deriveAgentCanExport(provider, ref string, conversationAvailable bool) bool`: returns `true` iff `conversationAvailable && agentFacts != nil && agentFacts().CanExport(provider) && gigfacts.ValidChatRef(provider+":"+ref)`.
  - Wire `sd.windows[j].AgentCanExport = deriveAgentCanExport(sd.windows[j].AgentProvider, sd.windows[j].AgentSessionRef, sd.windows[j].ConversationAvailable)` inside `FetchSessions` right after `ConversationAvailable` and `AgentCanFork`.
  - Never exec `gig` on the derive tick (Constitution III).

### 3. `app/backend/api` — `POST /api/windows/{windowId}/chat-export`

- **New file `app/backend/api/chat_export.go`** (plus `chat_export_test.go`) and route registration in **`app/backend/api/router.go`**:
  - Register `r.Post("/api/windows/{windowId}/chat-export", s.handleWindowChatExport)` (Constitution IX: mutating action because `gig chat export` writes a snapshot under `<state>/gig/exports/<id>/`).
  - Define closed typed enum `ChatExportFormat` (`ChatExportMarkdown = "md"`, `ChatExportBundle = "tar.gz"`) with `ParseChatExportFormat(raw string) (ChatExportFormat, error)` (empty defaults to `ChatExportMarkdown`; any other value returns 400). Use an `//exhaustive:enforce` `switch` with no `default` per `fab/project/code-review.md`.
  - Request body: optional JSON `{"format": "md" | "tar.gz"}` (empty body defaults to `"md"`; malformed JSON returns 400).
  - Handler flow:
    1. Parse and validate `windowId` (`parseWindowID`) and `server` (`serverFromRequest`).
    2. Parse request body and validate `ChatExportFormat`.
    3. Resolve the window's rolled-up agent identity (`AgentProvider`, `AgentSessionRef`) from `s.sessions.FetchSessions` (matching `api/fork.go`'s lookup pattern — 404 when window or agent session is missing).
    4. Validate `gigfacts.ValidChatRef(ref)` and check `s.gigFactsSnapshot`: if facts load failed (`snap.Err != nil`) return 500/503; if `!snap.Facts.CanExport(provider)` return 400/404 with a clear diagnostic naming the provider.
    5. Run through injectable test seams on `Server` (defaulting to `gigfacts.ChatExport` and `gigfacts.ChatExportRender`):
       - For `ChatExportMarkdown`: call `ChatExport(ctx, ref, "")`, then `ChatExportRender(ctx, res.ID)`; respond `200 OK` with `Content-Type: text/markdown; charset=utf-8`, `X-Gig-Export-Id: <res.ID>`, and the rendered Markdown bytes.
       - For `ChatExportBundle`: create a private temp directory (`os.MkdirTemp("", "hexokit-chat-export-*")`, `defer os.RemoveAll`), call `ChatExport(ctx, ref, filepath.Join(tmpDir, resName+".tar.gz"))`, read the archive bytes (bounded), and respond `200 OK` with `Content-Type: application/gzip`, `X-Gig-Export-Id: <res.ID>`, and the `.tar.gz` bytes.
    6. Map `gigsettings.ErrNotInstalled` → 503, `gigfacts.ErrInvalidChat` → 400, `gigfacts.ErrChatNotFound` → 404, timeouts/other gig errors → 502.

### 4. Frontend API Client, Helpers, Export Menus & Command Palette

- **`app/frontend/src/types.ts`**:
  - Add `agentCanExport?: boolean` on `WindowInfo`.
- **`app/frontend/src/api/client.ts`** (+ `client.test.ts`):
  - Add `export type ChatExportFormat = "md" | "tar.gz"`.
  - Add `export interface WindowChatExportResult { blob: Blob; exportId: string | null }`.
  - Add `exportWindowChat(server: string, windowId: string, format: ChatExportFormat): Promise<WindowChatExportResult>` calling `POST /api/windows/${encodeURIComponent(windowId)}/chat-export?server=...` with `{ format }`, returning `{ blob: await res.blob(), exportId: res.headers.get("X-Gig-Export-Id") }`.
- **`app/frontend/src/lib/terminal-export.ts`** (+ `terminal-export.test.ts`):
  - Extend `ExportAction` union: `"snapshot" | "transcript" | "copy-visible" | "history" | "chat-md" | "chat-bundle"`.
  - Extend `buildExportFilename` `ext` parameter to `"html" | "txt" | "md" | "tar.gz"`.
  - Add `downloadBlobFile(filename: string, blob: Blob): void` (and have `downloadTextFile` delegate to it to avoid duplication).
- **`app/frontend/src/components/surface-layout.tsx`** (+ `surface-layout.test.tsx`):
  - Handle `"chat-md"` and `"chat-bundle"` in `runExport` and the `EXPORT_EVENT` listener:
    - Guard against double-click / concurrent in-flight export if appropriate or run cleanly.
    - Call `exportWindowChat(server, windowId, "md" | "tar.gz")`, trigger `downloadBlobFile(buildExportFilename(sessionName, windowName, now, "md" | "tar.gz"), result.blob)`, and show a toast (e.g., `Exported chat ${result.exportId}` on success, or `Chat export failed: ${msg}` on error).
  - In the desktop tty tile header `⇩` menu (`export-menu`):
    - When `statusWindow?.agentCanExport === true`, render a top section labeled **`Agent chat — gig export`** above a hairline divider:
      - `Download chat transcript` (`.md · full conversation`) → `pickExport("chat-md")`
      - `Export chat bundle` (`.tar.gz · portable snapshot`) → `pickExport("chat-bundle")`
    - Keep the existing `This view — client buffer` and `Full history — server capture` sections unchanged so shell tabs and existing tests remain 100% compatible.
- **`app/frontend/src/components/minimal-terminal.tsx`** & **`app/frontend/src/components/top-bar.tsx`**:
  - Update `TerminalMenuRows({ altScreen, canExportChat }: { altScreen: boolean; canExportChat?: boolean })` to prepend `"Download chat transcript (.md)"` (`chat-md`) and `"Export chat bundle (.tar.gz)"` (`chat-bundle`) inside the `Export terminal output` disclosure when `canExportChat` is true.
  - Pass `canExportChat={currentWindow?.agentCanExport === true}` at `top-bar.tsx:1222`.
- **`app/frontend/src/app.tsx`** (+ `app.test.tsx`):
  - Derive `currentCanExportChat = currentWindow?.agentCanExport === true`.
  - When `windowParam && leaves(layout).includes("tty") && currentCanExportChat`, register two command palette entries (Constitution V):
    - `terminal-export-chat-md`: `"Agent: Download chat transcript (Markdown)"` → dispatches `EXPORT_EVENT` with `{ action: "chat-md" }`
    - `terminal-export-chat-bundle`: `"Agent: Export chat bundle (.tar.gz)"` → dispatches `EXPORT_EVENT` with `{ action: "chat-bundle" }`

### 5. Playwright E2E Coverage & PR Evidence Demo

- Update `app/frontend/tests/e2e/terminal-export.spec.ts` (or add a dedicated `app/frontend/tests/e2e/chat-export.spec.ts` with proper Test Intent JSDoc comments per Constitution § Test Intent Comments) exercising:
  - Agent tab (`agentCanExport: true`) showing both `Download chat transcript (.md)` and `Export chat bundle (.tar.gz)` in `More controls → Export terminal output` AND in the command palette (`Agent: Download chat transcript (Markdown)` / `Agent: Export chat bundle (.tar.gz)`), triggering real `.md` and `.tar.gz` downloads with non-empty content and toast confirmation (against a real local `gig v0.5.16` + fixture chat file in an isolated temp home, or stubbed route + real backend unit/integration tests proving real `gig` invocation).
  - Non-agent shell tab (`agentCanExport` absent/false) showing only the existing 4 terminal export rows and omitting the `Agent:` export palette actions.
- Add a Playwright PR-evidence demo at `app/frontend/tests/demo/chat-export.demo.ts` runnable via `just demo chat-export --before` (desktop + mobile recordings) showing the Before (no agent chat export option; `Download pane history` disabled on alt-screen) vs After (`Download chat transcript (.md)` and `Export chat bundle (.tar.gz)` working end-to-end with a real agent session / `gig chat export`!).

## Affected Memory

- `hexokit/agent-send`: (modify) Document `gigfacts.Can.Export`/`Import`, `cacheVersion = 4`, `ChatExport`, `ChatExportRender`, and `ValidExportID`.
- `hexokit/api-and-sockets`: (modify) Document `POST /api/windows/{windowId}/chat-export` (`format: md | tar.gz`, `X-Gig-Export-Id`, status codes) and `WindowInfo.agentCanExport`.
- `hexokit/ui/lenses-and-layout`: (modify) Document the `Agent chat — gig export` section in the tty export menu (`Download chat transcript .md`, `Export chat bundle .tar.gz`) gated on `agentCanExport`.
- `hexokit/ui/keyboard-and-palette`: (modify) Document `Agent: Download chat transcript (Markdown)` and `Agent: Export chat bundle (.tar.gz)` command palette entries.

## Impact

- `app/backend/internal/gigfacts/` (`gigfacts.go`, `cache.go`, `chat.go`, `chat_test.go`, `gigfacts_test.go`, `testdata/clis-full.json`, `gigfactstest/gigfactstest.go`)
- `app/backend/internal/testutil/gig.go`
- `app/backend/internal/tmux/tmux.go`, `app/backend/internal/sessions/sessions.go`, `sessions_test.go`
- `app/backend/api/router.go`, `app/backend/api/chat_export.go`, `app/backend/api/chat_export_test.go`
- `app/frontend/src/types.ts`, `src/api/client.ts`, `src/api/client.test.ts`
- `app/frontend/src/lib/terminal-export.ts`, `src/lib/terminal-export.test.ts`
- `app/frontend/src/components/surface-layout.tsx`, `surface-layout.test.tsx`, `minimal-terminal.tsx`, `top-bar.tsx`, `src/app.tsx`, `src/app.test.tsx`
- `app/frontend/tests/e2e/terminal-export.spec.ts` (or `chat-export.spec.ts`) and `app/frontend/tests/demo/chat-export.demo.ts`

## Open Questions

None — all design decisions were resolved during discussion and verified against `gig v0.5.16` and HexoKit's codebase.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `POST /api/windows/{windowId}/chat-export` with JSON body `{ "format": "md" \| "tar.gz" }` (default `"md"`) | Constitution IX mandates `POST` for mutating endpoints; `gig chat export` writes a durable snapshot under `<state>/gig/exports/<id>/` | S:95 R:85 A:95 D:95 |
| 2 | Certain | Derive `agentCanExport` server-side from `conversationAvailable && gigfacts.CanExport(provider) && ValidChatRef(ref)` and bump `gigfacts` `cacheVersion` from `3` to `4` | Follows `agentCanFork` pattern (Constitution III & X) and ensures stale v3 seed caches refresh cleanly without breaking older `gig` installs | S:95 R:90 A:95 D:95 |
| 3 | Certain | Offer both Markdown transcript (`.md`) and portable snapshot bundle (`.tar.gz`) in the tty export menu, `More controls → Export terminal output`, and command palette when `agentCanExport` is true | Covers both human-readable transcript download and cross-machine/cross-CLI portable export while preserving Constitution V palette parity | S:90 R:90 A:95 D:90 |
| 4 | Certain | Keep the existing 4 client-buffer / pane-history export rows unchanged so shell tabs and existing e2e tests (`terminal-export.spec.ts`) continue passing | Preserves backwards compatibility for non-agent shell tabs | S:90 R:95 A:95 D:95 |
| 5 | Confident | Keep `minGigVersion` in `cmd/xk/doctor_gig.go` unchanged (`v0.5.3`) so older `gig` versions degrade cleanly (`can.export: false`) without breaking `xk doctor` | Graceful capability-driven degradation matches how `can.fork` and `chat stats` already behave | S:80 R:95 A:90 D:90 |
| 6 | Confident | Return `X-Gig-Export-Id` response header from `POST /api/windows/{windowId}/chat-export` so the frontend toast displays the minted `YYMMDD-xxxxxx` snapshot ID | Gives the user the exact snapshot ID for follow-up `gig chat import` / `gig chat export show` commands without complicating the binary/text download body | S:85 R:95 A:90 D:90 |

6 assumptions (4 certain, 2 confident, 0 tentative, 0 unresolved).
