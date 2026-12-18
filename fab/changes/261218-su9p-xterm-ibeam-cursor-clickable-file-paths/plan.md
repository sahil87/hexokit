# Plan: xterm I-Beam Cursor & Clickable File Paths

**Change**: 261218-su9p-xterm-ibeam-cursor-clickable-file-paths
**Intake**: `intake.md`

## Requirements

### Terminal Cursor

#### R1: I-beam cursor over xterm output with link and column-select preservation
`app/frontend/src/globals.css` SHALL override xterm.js's `.xterm.enable-mouse-events` rule to render `cursor: text` over terminal output even when tmux `set -g mouse on` enables mouse reporting, while explicitly preserving `cursor: pointer` on hovered links (`.xterm.enable-mouse-events.xterm-cursor-pointer` and `.xterm.enable-mouse-events .xterm-cursor-pointer`) and `cursor: crosshair` on column-select (`.xterm.enable-mouse-events.column-select.focus`).

- **GIVEN** a mounted xterm.js terminal with `.enable-mouse-events` active (tmux `mouse on`)
- **WHEN** the user moves a fine pointer over plain terminal text
- **THEN** the computed CSS `cursor` on `.xterm` is `text` (I-beam)
- **AND** when the user hovers any OSC 8 hyperlink, bare HTTP(S) URL, or clickable file path (`.xterm-cursor-pointer` applied), the computed `cursor` is `pointer`
- **AND** when `.column-select.focus` is active, the computed `cursor` is `crosshair`

### File-Path Link Detection

#### R2: Pure file-path parser and wrapped-line xterm `ILinkProvider`
`app/frontend/src/lib/terminal-file-links.ts` SHALL provide a pure, DOM-free file-path detector and an xterm `ILinkProvider` factory (`createFilePathLinkProvider`) that matches file paths with optional `:line`, `:line:col`, `(line)`, and `(line,col)` suffixes across logical lines stitched over wrapped xterm buffer rows (`line.isWrapped`), while excluding URLs, emails, timestamps, semver strings, IPv4 addresses, and date/ratio slashes.

- **GIVEN** a terminal line containing `app/frontend/src/app.tsx:42:10`, `/etc/hosts`, `~/code/main.go:12`, `./src/globals.css`, `../types.ts:5:2`, `src/app.tsx(42,10)`, `terminal-client.tsx:862`, or `app/backend/Makefile`
- **WHEN** the file-path detector scans the logical line
- **THEN** each match returns exact `text`, `path`, optional 1-based `line` and `col`, and exact character offsets mapped to 1-based xterm `IBufferRange` coordinates (accounting for wide 2-cell glyphs and wrapped rows)
- **AND** surrounding delimiters (quotes, backticks, brackets, parens, trailing prose punctuation) are stripped cleanly without breaking `(line[,col])` suffixes
- **AND** spans overlapping URLs (`http://localhost:3000/app/foo.ts:42`, `https://github.com/org/repo/blob/main/src/app.tsx`, `git@host:org/repo`, `mailto:a@b.com`), emails, timestamps (`12:34:56`), semver (`v1.2.3`), IPv4+port (`127.0.0.1:3000`), date/ratio slashes (`10/20/2026`, `1/2`), or bare extensionless prose/branch names (`feat/my-branch`) produce zero matches

#### R3: Terminal-link pipeline integration, precedence, and hover/mobile surfaces
`app/frontend/src/lib/terminal-links.ts`, `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/components/terminal-link-card.tsx`, and `app/frontend/src/components/terminal-link-bar.tsx` SHALL integrate file-path links into the existing terminal-link pipeline with OSC 8 and bare HTTP(S) URLs retaining overlap precedence.

- **GIVEN** a mounted `TerminalClient`
- **WHEN** `init()` loads addons and link providers
- **THEN** `terminal.registerLinkProvider(createFilePathLinkProvider(...))` MUST be registered after `WebLinksAddon` (and disposed on cleanup) so OSC 8 (`linkHandler`) and bare URLs (`WebLinksAddon`) outrank file-path matches on any overlapping cells
- **AND** hovering a file link populates `hoveredLinkRef` with `kind: "file"` and `fileRef: { path, line?, col? }` and routes through the existing capture-phase left-click swallow (`!shiftKey`, 5 px drag-cancel, 100 ms dedupe, hover timers, keyboard/wheel/window-switch dismissal) so tmux `mouse on` and foreground TUIs never double-handle the click
- **AND** `classifyTerminalLink` classifies file links as `{ kind: "file", path, line?, col?, chip }` (with Option A adaptive header: single-line file paths omit the URI header row, wrapped multi-line file paths display the chip + full path header)
- **AND** desktop `TerminalLinkCard` and coarse-pointer `TerminalLinkBar` render `Open in Code` and `Copy` buttons (omitting external browser `Open ↗`), copying `link.uri` (`path[:line[:col]]`) on `Copy`
- **AND** both plain left-click and `Cmd/Ctrl+Click` on a desktop file link dispatch `TERMINAL_LINK_EVENT` with `{ kind: "file", uri, path, line?, col?, server, windowId }`; an unhandled file event MUST NOT call `window.open`

### Code Bridge File Opening

#### R4: `rk.openFile` bridge command in `rk-code-bridge`
`app/code-bridge/` SHALL register the `rk.openFile` VS Code command unconditionally during `startBridgeForFolder` so the daemon can open any local file in a live code-server editor at a 1-based `:line[:col]` position, backed by a `vscode`-free position-clamping helper covered by `node --test` unit tests.

- **GIVEN** a live `rk-code-bridge` extension host receiving `rk.openFile` with `[{ path: "/abs/file.ts", line: 42, col: 10 }]`
- **WHEN** `rk.openFile` executes
- **THEN** it opens the document via `vscode.workspace.openTextDocument(vscode.Uri.file(path))`, clamps 1-based `line` and `col` to valid 0-based document bounds (defaulting missing/invalid `col` to 0), shows the editor via `showTextDocument(..., { preview: false, preserveFocus: false, selection: range })`, and reveals `range` via `InCenterIfOutsideViewport`
- **AND** if `path` is missing or not a non-empty string, `rk.openFile` rejects with a clear error

### Backend File Resolution & Open Endpoint

#### R5: `POST /api/windows/{windowId}/code-open` path resolution, validation, and bridge delivery
`app/backend/api/codeopen.go` and `app/backend/api/router.go` SHALL expose `POST /api/windows/{windowId}/code-open?server=<server>` resolving relative/home/absolute paths against the window's tmux-derived roots, verifying file existence on disk, delivering `rk.openFile` over `rk-code-bridge` (with automatic `vscode.open` fallback on older VSIX versions), and returning structured error codes on failure.

- **GIVEN** a `POST /api/windows/{windowId}/code-open?server=<server>` request with `{ path, line?, col?, waitMs? }`
- **WHEN** the handler validates and executes the request
- **THEN** invalid `windowId`, invalid `?server=`, empty/overlong (>1024 B)/NUL-containing `path`, or negative `line`/`col` return `400`; `waitMs` is clamped to `0..10000`
- **AND** relative paths resolve in priority order: active pane `cwd` → `@rk_win_code_root` → derived `gitRoot` (with `~/` tilde expansion and `a/`/`b/` git-diff prefix fallback if the verbatim relative path is absent); missing files return `404` (`code: "not_found"`) and directories return `422` (`code: "is_directory"`)
- **AND** unreachable code-server returns `503` (`code: "code_server_unavailable"`) and missing `rk-code-bridge` extension returns `503` (`code: "bridge_not_installed"`) immediately without waiting
- **AND** when no live bridge host matching `(server, windowId)` (or folder fallback) is ready yet and `waitMs > 0`, the handler polls pure filesystem + Unix socket every `250 ms` up to `waitMs` (or request context cancellation) with zero tmux subprocesses inside the poll loop, returning `503` (`code: "editor_not_ready"`) on expiry
- **AND** when a live host answers, the handler invokes `rk.openFile` (5 s timeout) returning `200 { ok: true, resolvedPath, lineSupported: true }`, or falls back to `vscode.open` on `ErrKindUnknownCommand` returning `200 { ok: true, resolvedPath, lineSupported: false }`

### Frontend Code-Lens Routing & Graceful Degradation

#### R6: Frontend `openFileInCode` client and two-phase `code` lens routing
`app/frontend/src/api/client.ts` and `app/frontend/src/app.tsx` SHALL route `kind: "file"` terminal-link events to `POST /api/windows/{windowId}/code-open`, auto-expanding the `code` lens only when the file exists and degrading gracefully across missing files, directories, stopped code-server, uninstalled bridge, cold editor boot, and non-terminal-route mounts.

- **GIVEN** the user clicks a clickable file path on the terminal route (`AppShell`) when the `code` tile is closed
- **WHEN** `openFileInCode(server, windowParam, { path, line, col, waitMs: 0 })` runs first
- **THEN** if the file does not exist (`not_found`), is a directory (`is_directory`), or `code-server` is unavailable (`code_server_unavailable`), the layout MUST NOT change and a toast with a `Copy` action is shown
- **AND** if the backend returns `ok` (LRU-retained hidden code frame), the `code` tile expands into view (`switchToTile("code")` on mobile; `applyLayout(grown)` on desktop, or info toast with `Copy` when desktop layout is full)
- **AND** if the backend returns `editor_not_ready`, the `code` tile expands (when `hasCodeAvailable` and layout has room) and issues a follow-up `openFileInCode(..., { waitMs: 10000 })`, showing an error toast with `Copy` if the editor is still starting on expiry
- **AND** if the backend returns `bridge_not_installed`, the `code` tile expands (when `hasCodeAvailable` and room permits) with an info toast suggesting `xk code-server update` and a `Copy` action
- **AND** on non-terminal-route mounts (`AppLayoutContent` — Boards, Quake drawer, foreign tty tiles), `openFileInCode(..., { waitMs: 0 })` opens the file and ensures `code` is in the backing window's layout on `ok`, raising an info toast with a `Show` action navigating to `/{server}/{windowId}` (or a `Copy` toast on `not_found`/`is_directory`/`code_server_unavailable`)

### Non-Goals

- `rescaleOverlappingGlyphs`, `minimumContrastRatio`, OSC 52 copied pill, custom right-click menu, scroll-to-bottom chip, inline images (`@xterm/addon-image`), and WebGL context budgeting — explicitly excluded from this change.
- Opening files in an external native desktop IDE (VS Code Desktop / Cursor) from terminal clicks — HexoKit's `code` lens is the target editor surface.

### Design Decisions

#### Override `.xterm.enable-mouse-events` with explicit link and column-select preservation
**Decision**: Override `.xterm.enable-mouse-events` in `app/frontend/src/globals.css` to `cursor: text`, paired with `(0,3,0)` `.xterm.enable-mouse-events.xterm-cursor-pointer` / `.xterm.enable-mouse-events .xterm-cursor-pointer` (`cursor: pointer`) and `(0,4,0)` `.xterm.enable-mouse-events.column-select.focus` (`cursor: crosshair`).
**Why**: tmux `set -g mouse on` keeps `.enable-mouse-events` permanently attached to `.xterm`, causing xterm.css to revert `.xterm { cursor: text }` back to `cursor: default`. Explicitly outranking `(0,2,0)` prevents link-hover pointer regression regardless of stylesheet order.
**Rejected**: Turning off `set -g mouse on` in tmux (breaks tmux scroll, pane selection, and drag-select copy); using `!important` (unnecessary and harder to compose with xterm states).
*Introduced by*: 261218-su9p-xterm-ibeam-cursor-clickable-file-paths

#### Route terminal file opens through `POST /api/windows/{windowId}/code-open` over `rk-code-bridge`
**Decision**: Resolve relative paths, verify existence, and dispatch `rk.openFile` via a daemon `POST` endpoint talking to `rk-code-bridge` over its Unix socket, with automatic `vscode.open` fallback on `ErrKindUnknownCommand` and a two-phase frontend check (`waitMs: 0` before expanding a closed `code` tile, then `waitMs: 10000` after expanding on `editor_not_ready`).
**Why**: Preserves `CodeSurface`'s mount-generation and frame-retention LRU invariants (never rewriting an active iframe `src` or discarding unsaved tabs), supports exact `:line[:col]` placement, keeps relative-path resolution server-side per Constitution II, and avoids expanding a closed tile for a false-positive or non-existent path.
**Rejected**: Rewriting the code-server iframe URL with `payload=` (reloads the entire workbench, breaks frame-retention LRU, and loses unsaved editor state); blindly expanding the `code` tile before checking file existence (disrupts layout on typos or deleted paths).
*Introduced by*: 261218-su9p-xterm-ibeam-cursor-clickable-file-paths

#### Register file-path `ILinkProvider` after `WebLinksAddon`
**Decision**: Register `createFilePathLinkProvider` via `terminal.registerLinkProvider(...)` strictly after `WebLinksAddon` inside `TerminalClient`'s `init()` and skip URL/email spans in the detector itself.
**Why**: xterm's `Linkifier2` resolves intersecting ranges by provider registration order, so OSC 8 (`OscLinkProvider`) and bare HTTP(S) URLs (`WebLinksAddon`) always win over file-path matches on overlapping cells, while skipping URLs in the regex scanner keeps false-positive link segments out of adjacent URL tokens.
**Rejected**: Replacing `WebLinksAddon` with a combined URL + file provider (duplicates mature URL linkification logic and diverges from upstream fixes).
*Introduced by*: 261218-su9p-xterm-ibeam-cursor-clickable-file-paths

## Tasks

### Phase 1: Cursor CSS & Pure File-Path Parser

- [x] T001 [P] Add `.xterm.enable-mouse-events` I-beam cursor override preserving `.xterm-cursor-pointer` and `.column-select.focus` in `app/frontend/src/globals.css` <!-- R1 -->
- [x] T002 [P] Create pure file-path detector and wrapped-line xterm `ILinkProvider` factory in `app/frontend/src/lib/terminal-file-links.ts` with comprehensive unit tests in `app/frontend/src/lib/terminal-file-links.test.ts` <!-- R2 -->

### Phase 2: Code Bridge Extension & Backend Endpoint

- [x] T003 [P] Add `vscode`-free line/column clamping helper and `rk.openFile` command registration in `app/code-bridge/src/extension.ts` (and helper module) with `node --test` unit tests in `app/code-bridge/test/` <!-- R4 -->
- [x] T004 Implement `POST /api/windows/{windowId}/code-open` path resolution ladder, existence/type checks, code-server/bridge probes, bounded `waitMs` poll, and `rk.openFile` + `vscode.open` fallback in `app/backend/api/codeopen.go`, wire route in `app/backend/api/router.go`, and add unit tests in `app/backend/api/codeopen_test.go` <!-- R5 -->

### Phase 3: Frontend Terminal-Link Pipeline & Code-Lens Routing

- [x] T005 Extend `app/frontend/src/lib/terminal-links.ts` with `"file"` link kind, `fileRef`, file classification, adaptive header support, and discriminated `TerminalLinkOpenDetail` (safe no-op fallback when unhandled), updating `app/frontend/src/lib/terminal-links.test.ts` <!-- R3 -->
- [x] T006 Wire `createFilePathLinkProvider` (registered after `WebLinksAddon`, disposed on cleanup) and file-link hover/click/mobile state into `app/frontend/src/components/terminal-client.tsx` and update `app/frontend/src/components/terminal-client.test.tsx` <!-- R3 -->
- [x] T007 [P] Update `app/frontend/src/components/terminal-link-card.tsx`, `app/frontend/src/components/terminal-link-bar.tsx`, and their unit tests (`terminal-link-card.test.tsx`, `terminal-link-bar.test.tsx`) to render `Open in Code` and `Copy` (omitting `Open ↗`) for file links <!-- R3 -->
- [x] T008 Add `openFileInCode` client in `app/frontend/src/api/client.ts` and implement two-phase `code` lens routing and graceful degradation toasts in `app/frontend/src/app.tsx` (`AppShell` and `AppLayoutContent`), with unit tests in `app/frontend/src/app.test.tsx` <!-- R6 -->

### Phase 4: Verification & E2E Coverage

- [x] T009 Add Playwright e2e tests (with Constitution-compliant Proves/Steps JSDoc comments) in `app/frontend/tests/e2e/terminal-links.spec.ts` covering `.xterm.enable-mouse-events` `cursor: text`, link-hover `cursor: pointer`, clickable file path detection/hover card/mobile bar, URL non-collision, and `code-open` routing <!-- R1 -->
- [x] T010 Run verification gates (`just lint`, `just test-backend`, code-bridge `tsc --noEmit` + `node --test`, `just test-frontend`, `just test-e2e "terminal-links"`, `just build`) and confirm all pass <!-- R6 -->

## Acceptance

### Functional Completeness
- [x] A-001 R1: `.xterm.enable-mouse-events` resolves to `cursor: text` in `app/frontend/src/globals.css`, while `.xterm-cursor-pointer` resolves to `cursor: pointer` and `.column-select.focus` resolves to `cursor: crosshair`
- [x] A-002 R2: `app/frontend/src/lib/terminal-file-links.ts` detects absolute, `~/`, `./`, `../`, slash-qualified relative paths, known extensionless filenames, and bare `file.ext:line[:col]` across `:line`, `:line:col`, `(line)`, and `(line,col)` formats including wrapped buffer rows
- [x] A-003 R3: `TerminalClient` registers `createFilePathLinkProvider` after `WebLinksAddon`, disposes it on cleanup, and handles file links through capture-phase click ownership, desktop `TerminalLinkCard` (`Open in Code` + `Copy`, no `Open ↗`), and mobile `TerminalLinkBar` (`Open in Code` + `Copy`, no `Open ↗`)
- [x] A-004 R4: `app/code-bridge/` registers `rk.openFile`, opens the document, clamps 1-based `line`/`col` via a pure tested helper, focuses the editor, and reveals the selection range in the viewport
- [x] A-005 R5: `POST /api/windows/{windowId}/code-open` resolves paths via pane `cwd` → `@rk_win_code_root` → `gitRoot` (plus `~/` and `a/`/`b/` git-diff fallback), verifies file existence, checks code-server/bridge availability, polls up to clamped `waitMs` without tmux subprocesses inside the loop, calls `rk.openFile`, and falls back to `vscode.open` on `ErrKindUnknownCommand`
- [x] A-006 R6: `openFileInCode` and `app.tsx` execute the two-phase file-open flow (`waitMs: 0` before expanding a closed `code` tile, then expand + `waitMs: 10000` on `editor_not_ready`), auto-expand on LRU-retained hits, and support non-terminal-route mounts with `Show` toasts

### Behavioral Correctness & Scenario Coverage
- [x] A-007 R2: URLs (`http://localhost:3000/app/foo.ts:42`, `https://github.com/org/repo/blob/main/src/app.tsx`, `git@host:org/repo`), emails, timestamps, semver strings, IPv4+port, date/ratio slashes, and bare extensionless branch tokens never match as file paths
- [x] A-008 R3: Both plain left-click and `Cmd/Ctrl+Click` on a desktop file link dispatch `{ kind: "file", ... }` to open in Code; unhandled file events do not invoke `window.open`
- [x] A-009 R3: Option A adaptive hover-card header omits the URI header row for single-line file paths and displays the chip + full path header for wrapped multi-line file paths

### Edge Cases & Error Handling
- [x] A-010 R5: `POST /api/windows/{windowId}/code-open` rejects invalid `windowId`, invalid `?server=`, empty/overlong/NUL `path`, or invalid `line`/`col` with `400`; returns `404` (`not_found`) for missing files, `422` (`is_directory`) for directories, and `503` (`code_server_unavailable`, `bridge_not_installed`, `editor_not_ready`) for unavailable states
- [x] A-011 R6: Missing files, directories, and unreachable code-server leave a closed `code` tile unexpanded and surface a toast with a `Copy` action; uninstalled bridge expands `code` (when available) with an `xk code-server update` info toast and `Copy` action
- [x] A-012 R4: Out-of-range `line`/`col` values passed to `rk.openFile` clamp safely to document/line bounds without throwing

### Security
- [x] A-013 R5: All backend tmux/subprocess interactions use `exec.CommandContext` with timeouts and explicit argument slices (no shell strings), and `?server=` / `{windowId}` / `path` inputs are validated before use

### Code Quality
- [x] A-014 Pattern consistency: New modules follow HexoKit conventions (pure DOM-free helpers with colocated Vitest tests, `vscode`-free code-bridge helper with `node --test`, `POST` per Constitution IX, type narrowing over `as` casts, Proves/Steps JSDoc on Playwright e2e tests, no comment narration)
- [x] A-015 Verification gates: `just lint`, `just test-backend`, code-bridge `tsc --noEmit` + `node --test`, `just test-frontend`, Playwright e2e for `terminal-links`, and `just build` all pass

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Override `.xterm.enable-mouse-events` with `cursor: text`, preserving `.xterm-cursor-pointer` (`pointer`) and `.column-select.focus` (`crosshair`) | Specified in intake § 1 and user discussion | S:95 R:95 A:95 D:95 |
| 2 | Certain | Register `createFilePathLinkProvider` after `WebLinksAddon` so OSC 8 and bare HTTP(S) URLs retain overlap precedence | Specified in intake § 3; matches xterm `Linkifier2` ordering | S:90 R:90 A:95 D:90 |
| 3 | Certain | Exclude all other brainstormed xterm improvements from this change | Explicitly marked out of scope in intake § 7 | S:100 R:100 A:100 D:100 |
| 4 | Confident | Use `POST /api/windows/{windowId}/code-open` + `rk.openFile` bridge command (with `vscode.open` fallback on `ErrKindUnknownCommand`) | Preserves `CodeSurface` LRU/mount-generation invariants and supports `:line[:col]` | S:70 R:75 A:90 D:80 |
| 5 | Confident | Resolve relative paths across active pane `cwd` → `@rk_win_code_root` → `gitRoot`, with `~/` expansion and `a/`/`b/` git-diff fallback | Covers compiler, agent, and git diff outputs cleanly | S:65 R:85 A:85 D:75 |
| 6 | Confident | Use two-phase frontend check (`waitMs: 0` before expanding closed `code` tile, then expand + `waitMs: 10000` on `editor_not_ready`) | Prevents broken layout splits on non-existent files while making LRU-retained opens instant | S:65 R:80 A:85 D:75 |
| 7 | Confident | Omit external browser `Open ↗` on file links and route both plain click and `Cmd/Ctrl+Click` to `Open in Code` | Local file paths have no external browser URL; matches VS Code / iTerm2 muscle memory | S:60 R:85 A:85 D:70 |
| 8 | Confident | Keep Option A adaptive hover-card header for file links (single-line omits header; wrapped shows chip + path) | Matches existing `shouldShowLinkCardUriHeader` design for bare URLs | S:55 R:90 A:75 D:60 |
| 9 | Confident | Match absolute, `~/`, `./`, `../`, slash-qualified paths with extension or known extensionless names, and bare `file.ext:line[:col]`, excluding URLs/emails/timestamps/semver/IPv4/date ratios | Balances recall across Go/TS/agent output with low false-positive rate | S:65 R:85 A:80 D:65 |
| 10 | Confident | Degrade gracefully for unreachable code-server (error toast + Copy, no dead split) and uninstalled bridge (expand Code + `xk code-server update` info toast + Copy) | Keeps layout clean when code-server is down while remaining helpful when VSIX is missing | S:65 R:80 A:85 D:70 |

10 assumptions (3 certain, 7 confident, 0 tentative).

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `app/backend/api/codeopen.go:352-357` — `findLiveCodeOpenHost` iterates `tabMatches` in reverse `ReadRecords` order (sorted lexicographically by `HostID`), not by `StartedAt`; sorting `tabMatches` by parsed `StartedAt` descending would match `codebridge.TabStartedAt`'s newest-wins semantics when two extension hosts overlap after a code-root change.
- should-fix — `app/backend/api/codeopen.go:254-261` — `containsString` duplicates stdlib `slices.Contains` (`reuse-existing-utility`), which is already used throughout `app/backend/api/` (`servers.go`, `hop.go`, `pr_nudge.go`).
- should-fix — `app/frontend/src/app.tsx:3919-3998` — `case "ok"` duplicates desktop `addSurface`/`applyLayout` from `expandCodeTile()` (and omits the full-layout toast on mobile if `addSurface` returns `null`), and the `retry` switch repeats the same error-toast branches as the first `switch (res.status)`.
