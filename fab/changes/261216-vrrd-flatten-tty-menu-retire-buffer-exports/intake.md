# Intake: Flatten TTY Overflow Menu & Retire Legacy Terminal-Buffer Exports

**Change**: 261216-vrrd-flatten-tty-menu-retire-buffer-exports
**Created**: 2026-12-16

## Origin

> Screenshots of the expanded `TtyOverflowMenu` (`▾`) showed `Find in terminal`, `Export terminal output ▸`, and a bottom cluster of 5 legacy rows (`Download snapshot (.html)`, `Download transcript (.txt)`, `Copy visible screen`, `Download pane history (no scrollback on alternate screen)`, and `Copy pane ID`).
>
> User: "A few items from this menu can be removed. Notably this whole bottom part. All of them have been superseded now. Thoughts?"
>
> Follow-up decisions agreed in conversation:
> 1. Flatten the `Export terminal output ▸` disclosure so agent chat export actions (`Download chat transcript (.md)` and `Export chat bundle (.tar.gz)`) are top-level rows in `TtyOverflowMenu` below a divider (only when `canExportChat` is true).
> 2. Keep `▾` on plain (non-agent) primary shell tabs showing `Find in terminal`, and let `▾` return `null` on foreign/non-primary split TTY tiles (where `canFindAndExport === false`).
> 3. Full retirement — remove the 4 legacy terminal-buffer export actions from the menu AND the Command Palette, remove `@xterm/addon-serialize` and the `serializeAddonRef` / `terminalRef` seams from `TerminalClient` and `SurfaceLayout`, trim `lib/terminal-export.ts` down to agent chat export helpers, and retire `GET /api/windows/{windowId}/history`, `fetchWindowHistory`, and `tmux.CaptureWindowHistoryCtx`.

## Why

The 4 terminal-buffer/history export rows (`Download snapshot (.html)`, `Download transcript (.txt)`, `Copy visible screen`, `Download pane history`) were built before `gig chat export` existed. On agent tabs — HexoKit's primary workload — agent TUIs run on tmux's alternate screen, making `Download pane history` permanently disabled and the client-buffer dumps noisy, truncated approximations. Canonical `gig chat export` (`.md` transcript and `.tar.gz` bundle) supersedes all four cleanly.

Similarly, `Copy pane ID` (`%N`) in `TtyOverflowMenu` has been superseded by canonical tab links (`CopyLinkButton`), which sit directly adjacent to `▾` on both Unified Row 2 and every Split TTY tile header. For occasional tmux debugging, `%N` remains one-click copyable in both the Sidebar `PANE` panel and the Desktop Status Bar (`tmx %N`).

Keeping the 5 superseded rows creates unnecessary menu clutter, forces a nested `Export terminal output ▸` disclosure just to hold 2 agent-export items, shows a 1-item `Copy pane ID` chevron on foreign split TTY tiles, and carries dead frontend/backend code (`@xterm/addon-serialize`, buffer-walk serializers, and `GET /api/windows/{windowId}/history`).

## What Changes

### 1. Flatten `TtyOverflowMenu` (`app/frontend/src/components/minimal-terminal.tsx`)
- Remove the `MenuDisclosure` (`Export terminal output ▸`), `exportsByAction` (the 4 buffer/history rows), the `altScreen` prop, the `paneId` prop, and the `Copy pane ID` menu row (and unused `CopyIcon` / `MenuDisclosure` / `copyToClipboard` / `useOptionalToast` if no longer referenced in `TtyOverflowMenu`).
- Render `TtyOverflowMenu` strictly when `canFindAndExport` is true (returns `null` when `canFindAndExport === false`, which cleanly hides `▾` on non-primary/foreign split TTY tiles).
- Inside the menu:
  - Always render `Find in terminal` (with `FindGlyph` and effective `terminal-find` shortcut chord).
  - When `canExportChat === true`, render a divider (`<div aria-hidden="true" className="my-1 h-px bg-border" />`) followed by two top-level rows with `<ExportGlyph />`:
    - `Download chat transcript (.md)` → triggers `"chat-md"`
    - `Export chat bundle (.tar.gz)` → triggers `"chat-bundle"`
- On plain (non-agent) primary shell tabs (`canFindAndExport === true`, `canExportChat === false`), `TtyOverflowMenu` stays mounted and renders `Find in terminal` alone.
- Update call sites in `app/frontend/src/app.tsx` and `app/frontend/src/components/surface-layout.tsx` to stop passing `altScreen` and `paneId` to `<TtyOverflowMenu>`.

### 2. Command Palette Cleanup (`app/frontend/src/app.tsx`)
- Remove the 4 `Terminal: …` export entries (`terminal-export-snapshot`, `terminal-export-transcript`, `terminal-export-copy`, `terminal-export-history`) and the now-unused `currentAltScreen` variable.
- Keep the 2 agent chat export entries (`Agent: Download chat transcript (Markdown)` → `terminal-export-chat-md`, `Agent: Export chat bundle (.tar.gz)` → `terminal-export-chat-bundle`), still gated on `windowParam && leaves(layout).includes("tty") && currentCanExportChat`.

### 3. Trim `lib/terminal-export.ts` & Remove `@xterm/addon-serialize` Seams
- Narrow `ExportAction` in `app/frontend/src/lib/terminal-export.ts` to `"chat-md" | "chat-bundle"`.
- Remove `ExportBufferLine`, `ExportBuffer`, `ExportViewportBuffer`, `transcriptFromBuffer`, `visibleScreenText`, `wrapHtmlSnapshot`, `downloadTextFile`, and the `full` parameter / `"html" | "txt"` extensions from `buildExportFilename` (keep `buildExportFilename(session, windowName, date, ext: "md" | "tar.gz")`, `downloadBlobFile`, and `EXPORT_EVENT`).
- Remove `@xterm/addon-serialize` from `app/frontend/package.json` (and lockfile).
- Remove `SerializeAddon` import/instantiation, `serializeAddonRef`, and `terminalRef` seam props from `app/frontend/src/components/terminal-client.tsx`.
- Remove `serializeAddonRef`, `ttyTerminalRef`, `fetchWindowHistory`, and the `"snapshot" | "transcript" | "copy-visible" | "history"` branches from `runExport` and the `EXPORT_EVENT` listener in `app/frontend/src/components/surface-layout.tsx`.

### 4. Retire `GET /api/windows/{windowId}/history` & `tmux.CaptureWindowHistoryCtx`
- Remove `fetchWindowHistory` from `app/frontend/src/api/client.ts` and its test from `app/frontend/src/api/client.test.ts`.
- Delete `app/backend/api/history.go` and `app/backend/api/history_test.go`.
- Remove `r.Get("/api/windows/{windowId}/history", s.handleWindowHistory)`, `CaptureWindowHistory` from the `tmuxOps` interface and `prodTmuxOps` in `app/backend/api/router.go`, and the `mockTmuxOps.CaptureWindowHistory` stub in `app/backend/api/sessions_test.go`.
- Remove `CaptureWindowHistoryCtx` from `app/backend/internal/tmux/tmux.go` (and any unit tests solely testing it; keep `PaneInfo.AltScreen` / `WindowInfo.AltScreen` intact, updating comments that referenced `CaptureWindowHistoryCtx`).

### 5. Update Unit, E2E, and Demo Tests
- Update `minimal-terminal.test.tsx`, `surface-layout.test.tsx`, `app.test.tsx`, `terminal-client.test.tsx`, and `terminal-export.test.ts`.
- Update `app/frontend/tests/e2e/minimal-ui.spec.ts`, `app/frontend/tests/e2e/chat-export.spec.ts`, `app/frontend/tests/e2e/tty-header-telemetry.spec.ts`, and `app/frontend/tests/demo/chat-export.demo.ts` to match the flattened `TtyOverflowMenu` (no `Export terminal output` disclosure, no `Copy pane ID`, no 4 buffer rows).
- Remove `app/frontend/tests/e2e/terminal-export.spec.ts` (tested solely the 4 retired terminal-buffer export actions).

## Affected Memory

- `hexokit/ui/top-bar`: (modify) Update `TtyOverflowMenu` description — flattened menu (`Find in terminal` + agent chat export rows when exportable, no `Export terminal output` disclosure, no `Copy pane ID`, hidden on non-primary split TTY tiles).
- `hexokit/ui/lenses-and-layout`: (modify) Update TTY tile chrome description of `TtyOverflowMenu` and export handling.
- `hexokit/ui/keyboard-and-palette`: (modify) Remove the 4 retired `Terminal: …` export palette entries; keep the 2 `Agent: …` chat export entries.
- `hexokit/ui/terminal`: (modify) Update § Terminal Export to reflect retirement of client-buffer export, `@xterm/addon-serialize`, and `/api/windows/{windowId}/history`, retaining `lib/terminal-export.ts` for agent chat export.
- `hexokit/api-and-sockets`: (modify) Remove `GET /api/windows/{windowId}/history` and `fetchWindowHistory` rows.

## Impact

- **Frontend**: `minimal-terminal.tsx`, `surface-layout.tsx`, `terminal-client.tsx`, `app.tsx`, `lib/terminal-export.ts`, `api/client.ts`, `package.json` + lockfile, and associated unit/e2e/demo tests.
- **Backend**: `api/history.go` (removed), `api/history_test.go` (removed), `api/router.go`, `api/sessions_test.go`, `internal/tmux/tmux.go` (and comment updates in `internal/sessions/sessions.go`).
- **No breaking CLI/MCP impact**: `/api/windows/{windowId}/history` had no CLI, MCP, or external callers; `xk mux read` uses its own tmux capture path.

## Open Questions

None — all decisions were resolved in discussion.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Flatten `TtyOverflowMenu` to top-level `Find in terminal` + optional divider + `Download chat transcript (.md)` and `Export chat bundle (.tar.gz)` | Discussed — user explicitly agreed to flatten the disclosure and remove the 4 buffer exports and `Copy pane ID` | S:95 R:95 A:95 D:95 |
| 2 | Certain | Keep `▾` (`TtyOverflowMenu`) mounted on plain primary shell tabs (`Find in terminal` only) and return `null` on non-primary/foreign split TTY tiles (`canFindAndExport === false`) | Discussed — user explicitly selected keeping `▾` on plain shells; hiding on foreign tiles follows directly from removing `Copy pane ID` | S:95 R:95 A:95 D:95 |
| 3 | Certain | Full retirement of legacy terminal-buffer exports across palette, `TerminalClient` (`@xterm/addon-serialize`, `serializeAddonRef`, `terminalRef`), `lib/terminal-export.ts`, and backend `GET /api/windows/{windowId}/history` | Discussed — user explicitly chose full retirement over menu-only cleanup | S:95 R:85 A:95 D:95 |
| 4 | Confident | Retain `PaneInfo.AltScreen` / `WindowInfo.AltScreen` on the backend SSE payload and types while removing unused `altScreen` props from `TtyOverflowMenu` and `currentAltScreen` from `app.tsx` | `AltScreen` is a general tmux pane attribute tested in `operator_provider_test.go`, `sessions_test.go`, and `tmux_test.go`; only its export-menu consumer is retired | S:80 R:90 A:90 D:85 |

4 assumptions (3 certain, 1 confident, 0 tentative, 0 unresolved).
