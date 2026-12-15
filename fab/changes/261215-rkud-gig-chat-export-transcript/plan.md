# Plan: Agent Chat Transcript and Bundle Export via gig

**Change**: 261215-rkud-gig-chat-export-transcript
**Intake**: `intake.md`

## Requirements

### Backend: gigfacts Capabilities, Cache & Chat Export Client

#### R1: `gigfacts` Export/Import Capabilities and Cache Bump
`app/backend/internal/gigfacts` SHALL extend `Can` with `Export bool` (`json:"export"`) and `Import bool` (`json:"import"`), expose `(f Facts) CanExport(name string) bool`, bump `cacheVersion` from `3` to `4` in `cache.go` (so version-3 seed caches refresh on read), update `testdata/clis-full.json` with `export`/`import` booleans without altering existing `locate` facts, and expose `CanExport`/`CanImport` on `gigfactstest.FactCLI`.

- **GIVEN** a `gig clis --json --full` response from `gig v0.5.16`
- **WHEN** decoded through `gigfacts.Parse`
- **THEN** `CanExport` returns `true` for all 7 non-gemini CLIs (`claude`, `codex`, `pi`, `copilot`, `opencode`, `kimi`, `agy`) and `false` for `gemini` and unknown CLIs
- **AND** a version-3 seed cache on disk is rejected by `ReadCache` / `LoadCache` as unusable

#### R2: `gigfacts.ChatExport` and `gigfacts.ChatExportRender` Wrappers
`app/backend/internal/gigfacts/chat.go` SHALL provide:
- `ValidExportID(id string) bool` matching `^[0-9]{6}-[0-9a-z]{6}$`
- `ChatExport(ctx context.Context, ref string, outArchive string) (ChatExportResult, error)` validating `ValidChatRef(ref)` before calling `gig chat export <ref> [--out <outArchive>] --json` via `gigsettings.ReadJSON` with `gigsettings.RefreshTimeout`, validating the returned `id` with `ValidExportID`, and mapping exit 2 → `ErrInvalidChat` and exit 1 → `ErrChatNotFound`
- `ChatExportRender(ctx context.Context, exportID string) (ChatExportRenderResult, error)` validating `ValidExportID(exportID)` before calling `gig chat export render <exportID> --format md --json` via `gigsettings.ReadJSON` with `gigsettings.Timeout`

- **GIVEN** a valid chat reference `claude:<uuid>`
- **WHEN** `gigfacts.ChatExport(ctx, ref, "")` and `gigfacts.ChatExportRender(ctx, res.ID)` run against `gig` (or scripted `testutil.GigStub`)
- **THEN** `ChatExport` returns the minted `YYMMDD-xxxxxx` ID and metadata, and `ChatExportRender` returns the rendered Markdown body
- **AND** invalid chat refs or invalid export IDs fail before any subprocess is spawned

### Backend: Session Capability & HTTP Endpoint

#### R3: Server-Derived `WindowInfo.AgentCanExport`
`app/backend/internal/tmux/tmux.go` SHALL add `AgentCanExport bool` (`json:"agentCanExport,omitempty"`) to `WindowInfo`. `app/backend/internal/sessions/sessions.go` SHALL derive `AgentCanExport` per window via `deriveAgentCanExport(provider, ref, conversationAvailable)` returning `true` iff `conversationAvailable && agentFacts != nil && agentFacts().CanExport(provider) && gigfacts.ValidChatRef(provider+":"+ref)`, without invoking `gig` on the derive tick.

- **GIVEN** a tmux window with a resolved Claude conversation and loaded gig facts
- **WHEN** `sessions.FetchSessions` derives window flags
- **THEN** `WindowInfo.AgentCanExport` is `true`
- **AND** `AgentCanExport` is `false` for non-agent shell tabs, unresolved conversations, unknown providers, or CLIs with `can.export: false` (such as `gemini`)

#### R4: `POST /api/windows/{windowId}/chat-export`
`app/backend/api` SHALL register `POST /api/windows/{windowId}/chat-export` (`app/backend/api/chat_export.go`, `router.go`, Constitution IX):
- Define closed typed enum `ChatExportFormat` (`ChatExportMarkdown = "md"`, `ChatExportBundle = "tar.gz"`) with `ParseChatExportFormat(raw string) (ChatExportFormat, error)` (empty defaults to `ChatExportMarkdown`; invalid values return 400) and an `//exhaustive:enforce` `switch` with no `default`.
- Accept optional JSON body `{"format": "md" | "tar.gz"}` (empty body defaults to `"md"`; malformed JSON returns 400).
- Resolve the window's rolled-up `AgentProvider` and `AgentSessionRef` via `FetchSessions` (404 if window or agent session is absent), verify `ValidChatRef`, check `gigFactsSnapshot` (`snap.Err != nil` → 500/503; `!snap.Facts.CanExport(provider)` → 400/404).
- For `ChatExportMarkdown`: invoke `ChatExport` + `ChatExportRender`, respond `200 OK` with `Content-Type: text/markdown; charset=utf-8` and `X-Gig-Export-Id: <id>`.
- For `ChatExportBundle`: invoke `ChatExport` with a temp `.tar.gz` path inside an `os.MkdirTemp` directory cleaned up via `defer os.RemoveAll`, respond `200 OK` with `Content-Type: application/gzip` and `X-Gig-Export-Id: <id>`.
- Map `gigsettings.ErrNotInstalled` → 503, `gigfacts.ErrInvalidChat` → 400, `gigfacts.ErrChatNotFound` → 404, and other gig failures → 502.

- **GIVEN** an agent window with a locatable exportable Claude chat
- **WHEN** a client sends `POST /api/windows/@5/chat-export?server=rk` with `{"format":"md"}` or `{"format":"tar.gz"}`
- **THEN** the daemon returns HTTP 200 with `X-Gig-Export-Id` and the rendered Markdown or `.tar.gz` bytes
- **AND** invalid format values return 400, non-agent windows return 404, and missing `gig` returns 503

### Frontend: Client, Menus, Command Palette & E2E / PR Evidence

#### R5: Frontend API Client and Export Helpers
`app/frontend/src/types.ts` SHALL add `agentCanExport?: boolean` to `WindowInfo`. `app/frontend/src/api/client.ts` SHALL add `ChatExportFormat = "md" | "tar.gz"` and `exportWindowChat(server, windowId, format)` returning `{ blob: Blob; exportId: string | null }`. `app/frontend/src/lib/terminal-export.ts` SHALL extend `ExportAction` with `"chat-md"` and `"chat-bundle"`, extend `buildExportFilename` to support `"md"` and `"tar.gz"`, and provide `downloadBlobFile(filename, blob)` (with `downloadTextFile` delegating to it).

- **GIVEN** a successful `POST /api/windows/@5/chat-export?server=rk` response with `X-Gig-Export-Id: 261215-k8m2p4`
- **WHEN** `exportWindowChat("rk", "@5", "md")` resolves
- **THEN** it returns `{ blob, exportId: "261215-k8m2p4" }`
- **AND** `buildExportFilename("proj", "claude", date, "md")` and `buildExportFilename("proj", "claude", date, "tar.gz")` produce convention-named filenames

#### R6: Terminal Export Menus and Command Palette Parity
- **`app/frontend/src/components/surface-layout.tsx`**: Handle `"chat-md"` and `"chat-bundle"` in `runExport` and the `EXPORT_EVENT` listener, downloading the file via `downloadBlobFile` and showing a success toast naming the export ID (or an error toast on failure). When `statusWindow?.agentCanExport === true`, render a top `Agent chat — gig export` section in `export-menu` with `Download chat transcript` (`.md · full conversation`) and `Export chat bundle` (`.tar.gz · portable snapshot`), keeping existing sections unchanged.
- **`app/frontend/src/components/minimal-terminal.tsx` & `top-bar.tsx`**: Pass `canExportChat={currentWindow?.agentCanExport === true}` into `TerminalMenuRows` and render `Download chat transcript (.md)` and `Export chat bundle (.tar.gz)` inside `Export terminal output` when `canExportChat` is true, leaving non-agent windows with the exact 4 existing rows.
- **`app/frontend/src/app.tsx`**: When `windowParam && leaves(layout).includes("tty") && currentWindow?.agentCanExport === true`, register command palette actions `Agent: Download chat transcript (Markdown)` (`terminal-export-chat-md`) and `Agent: Export chat bundle (.tar.gz)` (`terminal-export-chat-bundle`) dispatching `EXPORT_EVENT` (Constitution V).

- **GIVEN** an agent tab with `agentCanExport: true`
- **WHEN** the user opens the tty header `⇩` menu, `More controls → Export terminal output`, or the command palette (`Cmd+K`)
- **THEN** both `Download chat transcript` (`.md`) and `Export chat bundle` (`.tar.gz`) are available and trigger real downloads with a toast showing the snapshot ID
- **AND** on a non-agent shell tab (`agentCanExport` absent/false), neither agent chat export row nor palette entry appears and the existing 4 terminal export rows remain unchanged

#### R7: Playwright E2E Spec and PR Evidence Demo
Add Playwright e2e coverage (`app/frontend/tests/e2e/chat-export.spec.ts` with Test Intent JSDoc comments per Constitution § Test Intent Comments) exercising agent tab export (`.md` and `.tar.gz` downloads + palette discovery + non-agent gating) and a PR evidence demo (`app/frontend/tests/demo/chat-export.demo.ts` runnable via `just demo chat-export --before`, covering desktop and mobile viewports against the isolated rig with a real fixture chat exported through `gig v0.5.16`).

- **GIVEN** the isolated e2e/demo rig running against a real local Claude fixture chat on `gig v0.5.16`
- **WHEN** `just test-e2e "chat-export"` and `just demo chat-export --before` run
- **THEN** both pass cleanly on desktop and mobile viewports, proving real `.md` and `.tar.gz` downloads and showing the Before (no agent chat export) vs After comparison

### Design Decisions

#### Mutating `POST /api/windows/{windowId}/chat-export` returning stream + `X-Gig-Export-Id`
**Decision**: Serve agent chat export over `POST /api/windows/{windowId}/chat-export` with closed typed body `{"format": "md" | "tar.gz"}`, streaming the Markdown or `.tar.gz` bytes directly and returning the snapshot ID in `X-Gig-Export-Id`.
**Why**: `gig chat export` creates a durable snapshot under `<state>/gig/exports/<id>/`, so Constitution IX requires `POST`; streaming the bytes directly in one round-trip avoids temp-file lifetime management across two requests while still surfacing the snapshot ID for follow-up `gig chat import` use.
**Rejected**: `GET /api/windows/{windowId}/chat-export` (violates Constitution IX because export mutates disk state); a two-step POST+GET download API (adds server-side temp-file cleanup state violating Constitution II).
*Introduced by*: 261215-rkud-gig-chat-export-transcript

#### Capability-gated `agentCanExport` without raising `minGigVersion`
**Decision**: Gate UI export actions on server-derived `WindowInfo.agentCanExport` (`conversationAvailable && gigfacts.CanExport(provider) && ValidChatRef(ref)`), bumping `gigfacts` `cacheVersion` to `4` while keeping `minGigVersion` at `v0.5.3`.
**Why**: Older `gig` binaries without `can.export` decode as `false` and degrade cleanly without breaking `xk doctor` or other daemon features, while upgraded `gig v0.5.16+` hosts automatically invalidate v3 seed caches and light up export for every CLI `gig` declares exportable (Constitution III).
**Rejected**: Hardcoding provider names in the frontend (violates Constitution III) or hard-failing `xk doctor` on pre-v0.5.16 `gig` installs.
*Introduced by*: 261215-rkud-gig-chat-export-transcript

## Tasks

### Phase 1: Backend gigfacts & Session Capability

- [x] T001 Extend `app/backend/internal/gigfacts/gigfacts.go`, `cache.go`, `testdata/clis-full.json`, `gigfactstest/gigfactstest.go`, and `gigfacts_test.go` with `Can.Export`, `Can.Import`, `Facts.CanExport`, and `cacheVersion = 4` <!-- R1 -->
- [x] T002 Add `ValidExportID`, `ChatExport`, `ChatExportRender`, result structs, and unit tests in `app/backend/internal/gigfacts/chat.go`, `chat_test.go`, and `app/backend/internal/testutil/gig.go` <!-- R2 -->
- [x] T003 Add `WindowInfo.AgentCanExport` in `app/backend/internal/tmux/tmux.go`, derive it via `deriveAgentCanExport` in `app/backend/internal/sessions/sessions.go`, and add unit tests in `app/backend/internal/sessions/sessions_test.go` <!-- R3 -->

### Phase 2: Backend HTTP Endpoint

- [x] T004 Implement `ChatExportFormat`, `ParseChatExportFormat`, `handleWindowChatExport` (`POST /api/windows/{windowId}/chat-export`), route registration, and comprehensive handler tests in `app/backend/api/chat_export.go`, `app/backend/api/chat_export_test.go`, and `app/backend/api/router.go` <!-- R4 -->

### Phase 3: Frontend Client, Menus & Command Palette

- [x] T005 Update `app/frontend/src/types.ts`, `app/frontend/src/api/client.ts`, `app/frontend/src/api/client.test.ts`, `app/frontend/src/lib/terminal-export.ts`, and `app/frontend/src/lib/terminal-export.test.ts` with `agentCanExport`, `exportWindowChat`, `downloadBlobFile`, and extended `ExportAction`/`buildExportFilename` <!-- R5 -->
- [x] T006 Wire `"chat-md"` and `"chat-bundle"` into `app/frontend/src/components/surface-layout.tsx`, `minimal-terminal.tsx`, `top-bar.tsx`, `app/frontend/src/app.tsx`, and unit tests (`surface-layout.test.tsx`, `app.test.tsx`) <!-- R6 -->

### Phase 4: E2E Spec, PR Evidence Demo & Verification

- [x] T007 Add Playwright e2e spec `app/frontend/tests/e2e/chat-export.spec.ts` (with Test Intent comments) and PR evidence demo `app/frontend/tests/demo/chat-export.demo.ts`, then run verification gates (`just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e "chat-export"`, `just test-e2e "terminal-export"`, `just build`) <!-- R7 -->

## Execution Order

- T001 blocks T002 and T003.
- T002 and T003 block T004.
- T004 and T005 block T006.
- T006 blocks T007.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `gigfacts.Can` decodes `export`/`import`, `Facts.CanExport` matches `gig v0.5.16` definitions, and `cacheVersion` is `4` so v3 seed caches are rejected
- [x] A-002 R2: `gigfacts.ChatExport` and `gigfacts.ChatExportRender` validate `ref`/`exportID` before exec, use bounded contexts via `gigsettings.ReadJSON`, and map exit 1/2/missing errors accurately
- [x] A-003 R3: `WindowInfo.AgentCanExport` is derived server-side in `sessions.FetchSessions` from `conversationAvailable && CanExport(provider) && ValidChatRef(ref)` with zero gig execs on the derive tick
- [x] A-004 R4: `POST /api/windows/{windowId}/chat-export` supports `format: "md"` (default, `text/markdown`) and `format: "tar.gz"` (`application/gzip`), sets `X-Gig-Export-Id`, uses closed `ChatExportFormat` + `ParseChatExportFormat` + `//exhaustive:enforce` switch, and cleans up temp tarball dirs
- [x] A-005 R5: Frontend `exportWindowChat`, `buildExportFilename` (`.md`, `.tar.gz`), and `downloadBlobFile` work and pass Vitest unit tests
- [x] A-006 R6: Desktop tty header `⇩` menu (`surface-layout.tsx`), top-bar `More controls → Export terminal output` (`minimal-terminal.tsx`/`top-bar.tsx`), and command palette (`app.tsx`) expose both `Download chat transcript` (`.md`) and `Export chat bundle` (`.tar.gz`) when `agentCanExport` is true, and omit them on non-agent tabs *(verified against `origin/main`'s unified `TtyOverflowMenu` mounted in both `app.tsx` Row 2 and `surface-layout.tsx` split/zen tty headers, plus `app.tsx` command palette)*
- [x] A-007 R7: `app/frontend/tests/e2e/chat-export.spec.ts` (with Test Intent comments) and `app/frontend/tests/demo/chat-export.demo.ts` exist and exercise real `.md` and `.tar.gz` chat exports through the isolated rig

### Behavioral Correctness

- [x] A-008 R6: Existing shell-tab terminal export menu and `terminal-export.spec.ts` remain unchanged and green

### Scenario Coverage

- [x] A-009 R4: Backend integration/handler tests cover both `md` and `tar.gz` formats, including real `gig` subprocess execution or `testutil.GigStub` invocation
- [x] A-010 R7: Playwright tests exercise desktop and mobile viewports and verify real downloaded `.md` and `.tar.gz` filenames and non-empty payloads

### Edge Cases & Error Handling

- [x] A-011 R4: Invalid `windowId`, malformed JSON, unknown `format`, missing agent session, non-exportable CLI (`gemini`), missing `gig`, and `gig` errors return accurate HTTP 400/404/502/503 status codes without leaking internal paths or leaving temp files behind

### Code Quality

- [x] A-012 Pattern consistency: Backend uses `exec.CommandContext` via `gigsettings`, closed typed `ChatExportFormat` with `ParseChatExportFormat` and `//exhaustive:enforce`, and `just lint` passes with zero warnings
- [x] A-013 No unnecessary duplication: `downloadTextFile` delegates to `downloadBlobFile`, and `handleWindowChatExport` reuses existing session/window helpers instead of duplicating tmux lookups
- [x] A-014 No god functions: Functions stay focused (<50 lines where practical) with named constants and zero comment narration
- [x] A-015 Verification gates: `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e "chat-export"`, `just test-e2e "terminal-export"`, and `just build` pass cleanly

### Security

- [x] A-016 R2: `ValidChatRef` and `ValidExportID` reject path-traversal, flag-injection, or malformed tokens before any `gig` argv is constructed; no shell strings are used anywhere

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/gigfacts/chat.go:136-146` (`ChatPath` inline `UsageError`/`RefusedError` switch) — now redundant with `mapChatError(err)` added in the same file.
- `app/backend/internal/gigfacts/testdata/gig:133` (`ref="$3"`) — unused variable assignment in the fixture stub's `chat export` branch.

## Deferred Findings

- should-fix — `app/frontend/tests/e2e/chat-export.spec.ts:122` and `app/frontend/tests/demo/chat-export.demo.ts:134` — pass `{ timeout: 5_000 }` to `execFileSync("tmux", ...)` per `fab/project/code-review.md` (`All execFile calls must include a timeout parameter`).
- should-fix — `app/frontend/tests/e2e/chat-export.spec.ts:21,309,315` and `app/frontend/tests/demo/chat-export.demo.ts:5,8,148` — update stale `More controls -> Export terminal output` references in Test Intent / header comments to `More terminal actions -> Export terminal output` to match the unified `TtyOverflowMenu` button label clicked by the tests.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Stream `.md` and `.tar.gz` bytes directly from `POST /api/windows/{windowId}/chat-export` with `X-Gig-Export-Id` header | Satisfies Constitution IX (`POST` for mutating export) and Constitution II (no daemon temp-file state between requests) | S:95 R:90 A:95 D:95 |
| 2 | Confident | Bound the `.tar.gz` read in `handleWindowChatExport` (e.g., 128 MiB matching gig's archive cap) via `boundedfile.Read` | Prevents unbounded memory allocation on pathological archives while reusing `internal/boundedfile` | S:80 R:95 A:90 D:90 |

2 assumptions (1 certain, 1 confident, 0 tentative).
