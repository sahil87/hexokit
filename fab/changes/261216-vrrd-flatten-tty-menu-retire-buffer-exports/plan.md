# Plan: Flatten TTY Overflow Menu & Retire Legacy Terminal-Buffer Exports

**Change**: 261216-vrrd-flatten-tty-menu-retire-buffer-exports
**Intake**: `intake.md`

## Requirements

### UI: TTY Overflow Menu & Command Palette

#### R1: Flattened `TtyOverflowMenu`
`TtyOverflowMenu` in `app/frontend/src/components/minimal-terminal.tsx` SHALL remove the nested `Export terminal output` disclosure, the 4 terminal-buffer/history export rows, and the `Copy pane ID` row. When `canFindAndExport` is `false`, `TtyOverflowMenu` SHALL render `null`. When `canFindAndExport` is `true`, the menu SHALL render `Find in terminal` (with `FindGlyph` and effective `terminal-find` shortcut chord) as a top-level item, and when `canExportChat` is `true`, SHALL render a horizontal divider followed by top-level `Download chat transcript (.md)` and `Export chat bundle (.tar.gz)` rows with `ExportGlyph`.

- **GIVEN** a primary TTY tab whose active agent supports chat export (`canExportChat === true`)
- **WHEN** the user opens `More terminal actions` (`▾`)
- **THEN** the menu displays `Find in terminal`, a divider, `Download chat transcript (.md)`, and `Export chat bundle (.tar.gz)` at the top level with no nested disclosure and no `Copy pane ID` or buffer/history rows

- **GIVEN** a plain primary shell tab (`canExportChat === false`)
- **WHEN** the user opens `More terminal actions` (`▾`)
- **THEN** the `▾` button is rendered and the menu displays only `Find in terminal`

- **GIVEN** a non-primary or foreign split TTY tile (`canFindAndExport === false`)
- **WHEN** the tile header renders
- **THEN** `TtyOverflowMenu` renders `null` (no `▾` button)

#### R2: Command Palette Export Actions
The Command Palette in `app/frontend/src/app.tsx` SHALL remove the four `Terminal: …` buffer/history export actions (`terminal-export-snapshot`, `terminal-export-transcript`, `terminal-export-copy`, `terminal-export-history`) and SHALL retain `Agent: Download chat transcript (Markdown)` (`terminal-export-chat-md`) and `Agent: Export chat bundle (.tar.gz)` (`terminal-export-chat-bundle`) gated on `windowParam && leaves(layout).includes("tty") && currentCanExportChat`.

- **GIVEN** a terminal route with a TTY tile
- **WHEN** the user opens the Command Palette
- **THEN** none of the 4 `Terminal: Download … / Copy visible screen` actions appear, and the 2 `Agent: …` chat export actions appear if and only if `currentCanExportChat` is true

### Frontend Architecture: Export Helpers & Terminal Seams

#### R3: Chat-Only `lib/terminal-export.ts` & Removal of `@xterm/addon-serialize`
`app/frontend/src/lib/terminal-export.ts` SHALL narrow `ExportAction` to `"chat-md" | "chat-bundle"`, retain `EXPORT_EVENT`, `buildExportFilename(session, windowName, date, ext: "md" | "tar.gz")`, and `downloadBlobFile`, and remove all client-buffer export helpers (`transcriptFromBuffer`, `visibleScreenText`, `wrapHtmlSnapshot`, `downloadTextFile`, buffer interfaces). `app/frontend/package.json` SHALL remove `@xterm/addon-serialize`, `TerminalClient` SHALL remove `SerializeAddon`, `serializeAddonRef`, and `terminalRef`, and `SurfaceLayout` SHALL handle only `"chat-md"` and `"chat-bundle"` in `runExport` and the `EXPORT_EVENT` listener.

- **GIVEN** an exportable agent tab
- **WHEN** `"chat-md"` or `"chat-bundle"` is triggered via `TtyOverflowMenu` or `EXPORT_EVENT`
- **THEN** `SurfaceLayout` invokes `exportWindowChat` and downloads the file via `downloadBlobFile` + `buildExportFilename` with no dependency on `@xterm/addon-serialize` or `Terminal` buffer seams

### Backend & API: History Endpoint Retirement

#### R4: Retire `GET /api/windows/{windowId}/history` & `CaptureWindowHistoryCtx`
The Go backend and frontend API client SHALL remove `GET /api/windows/{windowId}/history` (`app/backend/api/history.go`, `history_test.go`, route registration, `tmuxOps.CaptureWindowHistory`, `prodTmuxOps.CaptureWindowHistory`, `mockTmuxOps.CaptureWindowHistory`), `tmux.CaptureWindowHistoryCtx` in `app/backend/internal/tmux/tmux.go`, and `fetchWindowHistory` in `app/frontend/src/api/client.ts`. `PaneInfo.AltScreen` and `WindowInfo.AltScreen` SHALL remain intact.

- **GIVEN** the compiled backend router and frontend API client
- **WHEN** inspecting routes, `tmuxOps`, `internal/tmux`, and `src/api/client.ts`
- **THEN** `/api/windows/{windowId}/history`, `CaptureWindowHistoryCtx`, and `fetchWindowHistory` do not exist, and all Go and frontend tests compile and pass

### Deprecated Requirements

#### Client-Buffer & Server-History Terminal Export
**Reason**: Superseded by canonical `gig chat export` (`Download chat transcript (.md)` and `Export chat bundle (.tar.gz)`).
**Migration**: Use `Download chat transcript (.md)` or `Export chat bundle (.tar.gz)` in `TtyOverflowMenu` or Command Palette (`Agent: …`).

#### `Copy pane ID` in `TtyOverflowMenu`
**Reason**: Superseded by canonical tab links (`CopyLinkButton` adjacent to `▾`), with `%N` still copyable from Sidebar `PANE` and Desktop Status Bar (`tmx %N`).
**Migration**: Use `CopyLinkButton` on the TTY bar or `tmx %N` in the Sidebar `PANE` panel / Status Bar.

## Tasks

### Phase 1: Backend & API Retirement

- [x] T001 Delete `app/backend/api/history.go` and `app/backend/api/history_test.go`, remove the `/api/windows/{windowId}/history` route and `CaptureWindowHistory` from `app/backend/api/router.go` and `app/backend/api/sessions_test.go`, remove `CaptureWindowHistoryCtx` (and any dedicated tests) from `app/backend/internal/tmux/tmux.go` / `tmux_test.go`, and update comments referencing `CaptureWindowHistoryCtx` in `app/backend/internal/sessions/sessions.go` and `tmux.go` <!-- R4 -->
- [x] T002 [P] Remove `fetchWindowHistory` from `app/frontend/src/api/client.ts` and its unit test suite from `app/frontend/src/api/client.test.ts` <!-- R4 -->

### Phase 2: Frontend Refactor

- [x] T003 Trim `app/frontend/src/lib/terminal-export.ts` and `app/frontend/src/lib/terminal-export.test.ts` to chat-only export (`ExportAction = "chat-md" | "chat-bundle"`, `EXPORT_EVENT`, `buildExportFilename`, `downloadBlobFile`); remove `@xterm/addon-serialize` from `app/frontend/package.json` and update `pnpm-lock.yaml`; remove `SerializeAddon`, `serializeAddonRef`, and `terminalRef` from `app/frontend/src/components/terminal-client.tsx` and `terminal-client.test.tsx` <!-- R3 -->
- [x] T004 Flatten `TtyOverflowMenu` in `app/frontend/src/components/minimal-terminal.tsx` (remove `MenuDisclosure`, 4 buffer rows, `Copy pane ID`, `altScreen`, `paneId`; keep `Find in terminal` + conditional divider + top-level chat export rows; return `null` when `!canFindAndExport`); update `app/frontend/src/components/surface-layout.tsx` (`runExport`, `EXPORT_EVENT` listener, `<TtyOverflowMenu>` call site, remove `serializeAddonRef`/`ttyTerminalRef`/`fetchWindowHistory`) and `app/frontend/src/app.tsx` (remove the 4 `Terminal: …` palette actions, `currentAltScreen`, and `altScreen`/`paneId` props on `<TtyOverflowMenu>`) <!-- R1 -->

### Phase 3: Tests & Verification

- [x] T005 Update unit tests (`app/frontend/src/components/minimal-terminal.test.tsx`, `surface-layout.test.tsx`, `app.test.tsx`), e2e specs (`app/frontend/tests/e2e/minimal-ui.spec.ts`, `chat-export.spec.ts`, `tty-header-telemetry.spec.ts`), and demo (`app/frontend/tests/demo/chat-export.demo.ts`), delete `app/frontend/tests/e2e/terminal-export.spec.ts`, and run `just lint`, `just test-backend`, `just test-frontend`, targeted Playwright e2e tests, and `just build` <!-- R2 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `TtyOverflowMenu` renders flat `Find in terminal` plus (when `canExportChat` is true) a divider and top-level `Download chat transcript (.md)` and `Export chat bundle (.tar.gz)` rows
- [x] A-002 R1: On plain primary shell tabs (`canExportChat === false`), `TtyOverflowMenu` stays visible with only `Find in terminal`; on non-primary/foreign split TTY tiles (`canFindAndExport === false`), `TtyOverflowMenu` renders `null`
- [x] A-003 R2: Command Palette registers `Agent: Download chat transcript (Markdown)` and `Agent: Export chat bundle (.tar.gz)` when `currentCanExportChat` is true and registers none of the 4 legacy `Terminal: …` export entries

### Removal Verification

- [x] A-004 R1: `Export terminal output` disclosure, the 4 buffer/history rows, and `Copy pane ID` are removed from `TtyOverflowMenu` and no dead imports remain in `minimal-terminal.tsx`
- [x] A-005 R3: `@xterm/addon-serialize` is removed from `app/frontend/package.json` and `pnpm-lock.yaml`; `serializeAddonRef`, `terminalRef`, and client-buffer export functions are removed from `terminal-client.tsx`, `surface-layout.tsx`, and `lib/terminal-export.ts`
- [x] A-006 R4: `api/history.go`, `api/history_test.go`, `/api/windows/{windowId}/history`, `CaptureWindowHistoryCtx`, and `fetchWindowHistory` are completely removed while `AltScreen` remains intact

### Scenario Coverage

- [x] A-007 R1: Unit and e2e tests verify `TtyOverflowMenu` on exportable agent tabs, plain shell tabs, and split TTY headers (including hiding `▾` on foreign/non-primary split TTY tiles)
- [x] A-008 R2: Unit and e2e tests verify Command Palette agent chat export actions and absence of retired `Terminal: …` actions

### Code Quality

- [x] A-009 Pattern consistency: Updated code and tests follow existing HexoKit conventions, including `Proves:`/`Steps:` JSDoc comments on updated Playwright specs
- [x] A-010 Verification gates: `just lint`, `just test-backend`, `just test-frontend`, affected Playwright e2e specs, and `just build` all pass

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | 5 tasks puts this change in the LIGHT lane (≤ 5 tasks) | Straightforward cross-stack retirement and menu flattening | S:95 R:95 A:95 D:95 |

1 assumptions (1 certain, 0 confident, 0 tentative).
