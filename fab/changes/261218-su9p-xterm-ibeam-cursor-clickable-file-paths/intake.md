# Intake: xterm I-Beam Cursor & Clickable File Paths

**Change**: 261218-su9p-xterm-ibeam-cursor-clickable-file-paths
**Created**: 2026-12-18

## Origin

Synthesized from conversational design discussion of xterm.js terminal UX improvements in HexoKit (promptless dispatch via `/fab-proceed`):

> We want to implement two xterm.js terminal UX improvements in HexoKit:
> 1. **I-beam (`cursor: text`) over xterm terminal output**: Override `.xterm.enable-mouse-events` in `app/frontend/src/globals.css` to use `cursor: text`, while explicitly preserving `cursor: pointer` on hovered links (`.xterm.enable-mouse-events.xterm-cursor-pointer`, `.xterm.enable-mouse-events .xterm-cursor-pointer`) and `cursor: crosshair` on column-select (`.xterm.enable-mouse-events.column-select.focus`). Accepted tradeoff: I-beam applies across the whole pane under tmux `set -g mouse on`, matching native terminals (iTerm2, Ghostty, Alacritty, Kitty).
> 2. **Clickable file paths (`file.ts:42:10`, etc.) in xterm terminal output via `terminal.registerLinkProvider()`**: Detect repo-relative and absolute file paths (with optional `:line` and `:line:col`) in terminal buffer lines, integrate with HexoKit's existing terminal-link pipeline (`terminal-links.ts`, `terminal-client.tsx`, `TerminalLinkCard`, `TerminalLinkBar`, capture-phase single-open click ownership), and open clicked files in the tab's `code` lens at the specified line/column with graceful degradation and a Copy action — without breaking or colliding with OSC 8 or bare HTTP(S) URL links.
>
> Explicitly out of scope (rejected from this change): `rescaleOverlappingGlyphs`, `minimumContrastRatio`, OSC 52 copied pill, custom right-click menu, scroll-to-bottom chip, inline images, WebGL context budgeting.

## Why

1. **Arrow pointer over terminal text feels broken**: `configs/tmux/default.conf` sets `set -g mouse on`, which causes tmux to enable mouse reporting on every attached xterm.js instance. xterm.js reacts by adding `.enable-mouse-events` onto `.xterm`, whose built-in `@xterm/xterm/css/xterm.css` rule overrides `.xterm { cursor: text }` with `cursor: default` (the arrow pointer). Unlike native terminals (iTerm2, Ghostty, Alacritty, Kitty) that show an I-beam over terminal text inside tmux, HexoKit currently shows an arrow pointer across every terminal pane, weakening the visual affordance that terminal output is selectable text.
2. **Terminal output is full of unclickable file references**: Agent transcripts, `go test`, `tsc`, `rg`, `vitest`, `eslint`, and stack traces emit hundreds of repo-relative and absolute file paths (`app/frontend/src/app.tsx:42:10`, `internal/api/codebridge.go:55`, `./src/globals.css`, `src/app.tsx(42,10)`). Today, only OSC 8 hyperlinks and bare HTTP(S) URLs are clickable in xterm; jumping to a cited file requires manually copying the path, opening the `code` lens, hitting Quick Open (`Cmd+P`), pasting, and typing `:line`.
3. **Why extend the existing terminal-link + `rk-code-bridge` architecture**:
   - HexoKit already has a single-open capture-phase link ownership pipeline (`lib/terminal-links.ts`, `TerminalClient`, `TerminalLinkCard`, `TerminalLinkBar`) that prevents tmux `mouse on` and foreground TUIs from double-handling clicks and keeps hover cards clamped inside the terminal container (never occluding Desktop Shell native `WebContentsView` tiles).
   - HexoKit already has the `rk-code-bridge` VS Code extension (`app/code-bridge/`) and Go Unix-socket client (`app/backend/internal/codebridge/`) keyed directly to `(server, windowId)` via derived `.code-workspace` files. Delivering file opens through `rk-code-bridge` preserves `CodeSurface`'s mount-generation and frame-retention LRU invariants (never rewriting a live iframe's `src` or destroying open editor tabs/unsaved state) while supporting accurate `:line[:col]` cursor placement.

## What Changes

### 1. I-Beam Cursor Over Terminal Output (`app/frontend/src/globals.css`)

Add cursor overrides beside the existing `.xterm .xterm-viewport` rules in `app/frontend/src/globals.css`:

```css
/* Show text I-beam over xterm output even when tmux `set -g mouse on` adds
   `.enable-mouse-events` (which overrides xterm.css's `.xterm { cursor: text }`
   with `cursor: default`). Explicitly preserve pointer on hovered links
   (xterm.css's `.xterm.xterm-cursor-pointer` has the same (0,2,0) specificity
   as `.xterm.enable-mouse-events`) and crosshair on column-select. */
.xterm.enable-mouse-events {
  cursor: text;
}
.xterm.enable-mouse-events.xterm-cursor-pointer,
.xterm.enable-mouse-events .xterm-cursor-pointer {
  cursor: pointer;
}
.xterm.enable-mouse-events.column-select.focus {
  cursor: crosshair;
}
```

- **Specificity contract**:
  - `.xterm.enable-mouse-events` has specificity `(0,2,0)`, overriding xterm.css's `.xterm.enable-mouse-events { cursor: default }`.
  - `.xterm.enable-mouse-events.xterm-cursor-pointer` and `.xterm.enable-mouse-events .xterm-cursor-pointer` have specificity `(0,3,0)`, cleanly outranking `(0,2,0)` regardless of CSS import order so hovering any URL, OSC 8 link, or file-path link always renders `cursor: pointer`.
  - `.xterm.enable-mouse-events.column-select.focus` has specificity `(0,4,0)`, preserving `cursor: crosshair` during column selection.
- **Accepted tradeoff**: Because tmux holds `set -g mouse on` at the outer layer, the I-beam applies across the whole pane (including inner mouse-driven TUIs), matching native terminals (iTerm2, Ghostty, Alacritty, Kitty) inside tmux.

### 2. Pure File-Path Link Detector (`app/frontend/src/lib/terminal-file-links.ts`)

Create a pure, DOM-free detection module (with colocated Vitest suite `app/frontend/src/lib/terminal-file-links.test.ts`) implementing file-path detection and an xterm `ILinkProvider` factory:

- **Parsed match type**:
  ```ts
  export interface ParsedFileLink {
    /** Verbatim matched token displayed/copied (e.g. `src/app.tsx:42:10`). */
    text: string;
    /** File path without `:line[:col]` or `(line[,col])` suffix (e.g. `src/app.tsx`). */
    path: string;
    /** 1-based line number when present. */
    line?: number;
    /** 1-based column number when present. */
    col?: number;
    /** 0-based inclusive start and exclusive end character offsets in the logical line. */
    startIndex: number;
    endIndex: number;
  }
  ```
- **Supported path and location formats**:
  - Absolute paths: `/abs/path/to/file.ts`, `/usr/local/etc/foo.conf:12`
  - Home-relative paths: `~/code/project/main.go:42:8`
  - Dot-relative paths: `./src/app.tsx:42`, `../shared/types.ts:10:5`
  - Repo/cwd-relative paths with `/` separator: `app/frontend/src/app.tsx:42:10`, `configs/tmux/default.conf`, `docs/memory/hexokit/ui/terminal.md`
  - Bare filenames with extension **and** explicit line suffix: `terminal-client.tsx:862`, `router.go:1360:4` (prevents plain prose words like `e.g.`, `v1.2.3`, or `node.js` without a path separator or line suffix from false-positiving)
  - Known extensionless filenames when slash-qualified (e.g. `app/backend/Makefile`, `./Dockerfile`, `scripts/Justfile`) or with `:line` suffix
  - Optional location suffixes:
    - `:line` (1-based positive integer)
    - `:line:col` (1-based positive integers)
    - `(line)` and `(line,col)` (TypeScript `tsc` / MSBuild diagnostic format, e.g. `src/app.tsx(42,10)`)
- **False-positive exclusions & boundary trimming**:
  - Skip any span overlapping a URL scheme (`[a-zA-Z][a-zA-Z0-9+.-]*://...`, `mailto:...`, `git@host:org/repo`) or email address (`user@host.tld`) — HTTP(S) URLs with ports and path segments (e.g. `http://localhost:3000/app/foo.ts:42`, `https://github.com/org/repo/blob/main/src/app.tsx`) MUST never match as file paths.
  - Reject bare timestamps (`12:34:56`, `2026-12-18T10:20:30`), bare version/semver strings (`v1.2.3`, `1.0.0`), IPv4+port (`127.0.0.1:3000`), date/ratio slashes (`10/20/2026`, `1/2`), and bare branch-like tokens without a file extension or `:line` suffix (e.g. `feat/my-branch` unless it carries `:line` or a known filename/extension).
  - Strip surrounding/trailing delimiters (quotes `'`, `"`, `` ` ``, brackets `[`, `]`, `{`, `}`, `<`, `>`, parens `(`/`)` unless part of `(line[,col])`, and trailing prose punctuation `.`, `,`, `;`, `:`).
- **Wrapped-line support (`createFilePathLinkProvider`)**:
  - Walk backward/forward across xterm `buffer.active` rows joined by `line.isWrapped` (matching `WebLinksAddon`'s wrapped-line stitching) to form the logical line text, map character offsets back to 1-based xterm `IBufferRange` `{ start: { x, y }, end: { x, y } }` accounting for wide (2-cell) characters, and return `ILink[]` with `range`, `text`, `activate`, `hover`, and `leave`.
  - When a file path spans multiple wrapped buffer rows, `range.start.y !== range.end.y` sets `wrapped: true` automatically.

### 3. Unified Terminal Link Pipeline (`terminal-links.ts`, `terminal-client.tsx`, `TerminalLinkCard`, `TerminalLinkBar`)

Extend the existing link types and UI components cleanly without duplicating click-ownership logic:

- **`app/frontend/src/lib/terminal-links.ts`**:
  - Extend `TerminalLinkKind = "osc8" | "bare" | "file"`.
  - Add optional `fileRef?: { path: string; line?: number; col?: number }` onto `HoveredTerminalLink`.
  - Extend `TerminalLinkClassification` with a `"file"` variant:
    ```ts
    | {
        kind: "file";
        path: string;
        line?: number;
        col?: number;
        chip: string; // e.g. "file" or "file :42" / "file :42:10"
      }
    ```
  - Update `classifyTerminalLink` (or add file-kind handling before URL parsing) so a link with `kind === "file"` (or a `fileRef`) classifies as `{ kind: "file", path, line, col, chip }` without falling through to `"external"`.
  - Update `shouldShowLinkCardUriHeader`: follow Option A (Adaptive) — return `true` when `link.kind === "osc8" || link.wrapped || classification.kind === "tab"`, and `false` for single-line bare URLs and single-line file paths (whose path + `:line:col` is already legible right underneath the card).
  - Extend `TerminalLinkOpenDetail` as a discriminated union (preserving full compatibility with existing URL dispatches):
    ```ts
    export type TerminalLinkOpenDetail =
      | {
          kind?: "url";
          uri: string;
          mode: TerminalLinkOpenMode;
          server: string;
          windowId: string;
        }
      | {
          kind: "file";
          uri: string; // display/copy form, e.g. "src/app.tsx:42:10"
          path: string;
          line?: number;
          col?: number;
          server: string;
          windowId: string;
        };
    ```
  - Update `isTerminalLinkOpenDetail` type guard accordingly. In `dispatchTerminalLink`, if no listener handles a `kind: "file"` event (isolated test/standalone mount), do NOT call `window.open` with a raw file path (no-op safely).

- **`app/frontend/src/components/terminal-client.tsx`**:
  - Register `terminal.registerLinkProvider(createFilePathLinkProvider(...))` **after** `terminal.loadAddon(new WebLinksAddon(...))` so xterm's `Linkifier2` `_removeIntersectingLinks` gives OSC 8 (`OscLinkProvider`) and bare HTTP(S) URLs (`WebLinksAddon`) strict priority over file-path matches on any overlapping buffer cells. Dispose the returned `IDisposable` on terminal cleanup (disposing `terminal` also disposes providers, and holding the disposable keeps lifecycle explicit).
  - Route the file-path provider's `hover`, `leave`, and `activate` through the existing `handleLinkHoverRef`, `handleLinkLeaveRef`, and `handleLinkActivateRef` (passing `kind: "file"` and `fileRef: { path, line, col }`).
  - Capture-phase left `mousedown` / `mouseup` swallow (`!shiftKey`, 5 px drag-cancel, 100 ms dedupe, hover timers, Escape/wheel/keydown/window-switch dismissal) automatically covers file-path links identically to URLs — tmux `mouse on` and foreground TUIs never see the click.
  - On desktop click of a file link: both plain left-click and `Cmd/Ctrl+Click` dispatch `{ kind: "file", uri, path, line, col, server, windowId }` to open in the tab's `code` lens (matching VS Code / iTerm2 muscle memory while keeping plain click primary in HexoKit).
  - On coarse pointers (mobile, when `!scrollLocked`): tapping a file link opens `TerminalLinkBar` with the hovered file link's `uri` + `fileRef` (store `mobileLink: { uri: string; kind: TerminalLinkKind; fileRef?: ... } | null` instead of a bare `string | null`).

- **`app/frontend/src/components/terminal-link-card.tsx`**:
  - Support `classification.kind === "file"`:
    - Chip styling for `"file"` (e.g., `border-accent-green/50 text-accent-green` or neutral/accent token matching the `code` surface).
    - Primary button label: **`Open in Code`** (calls `onOpenInternal` / file-open callback).
    - Omit the external browser **`Open ↗`** button for `kind === "file"` (a local file path has no browser URL to open externally).
    - Keep **`Copy`** button (copies `link.uri`, i.e., `path` or `path:line[:col]`, flashing `Copied ✓` for 900 ms).

- **`app/frontend/src/components/terminal-link-bar.tsx`**:
  - Support `classification.kind === "file"`:
    - Displays truncated `uri` (`path[:line[:col]]`) and dismiss `×`.
    - Two touch-sized (`min-h-[36px]`) buttons: **`Open in Code`** and **`Copy`** (omitting the non-applicable external browser `Open ↗` button).

### 4. Code Bridge File-Open Command (`app/code-bridge/`)

Add a dedicated `rk.openFile` command inside `app/code-bridge/src/extension.ts` (registered unconditionally in `startBridgeForFolder` alongside the bridge, not gated on menus/palette UI since it is a programmatic bridge command):

- **Arguments**: `(arg: { path: string; line?: number; col?: number })` (or `(uri, options)` — a single plain JSON object `{ path, line?, col? }` is clean, versionable, and avoids `vscode.Range` JSON serialization pitfalls with `vscode.open`).
- **Behavior**:
  1. Validate `typeof arg?.path === "string" && arg.path.length > 0`.
  2. Open the text document via `vscode.workspace.openTextDocument(vscode.Uri.file(arg.path))`.
  3. Compute target `vscode.Range` when `line` is a positive integer:
     - `line0 = Math.min(Math.max(0, Math.floor(arg.line) - 1), Math.max(0, doc.lineCount - 1))`
     - `lineText = doc.lineAt(line0).text`
     - `col0 = typeof arg.col === "number" && arg.col >= 1 ? Math.min(Math.floor(arg.col) - 1, lineText.length) : 0`
     - `pos = new vscode.Position(line0, col0)`
     - `range = new vscode.Range(pos, pos)`
  4. Show the document via `vscode.window.showTextDocument(doc, { preview: false, preserveFocus: false, selection: range })`.
  5. When `range` is present, call `editor.revealRange(range, vscode.TextEditorRevealType.InCenterIfOutsideViewport)` so the target line is immediately visible in the viewport.
- Factor the pure line/column clamping logic into a `vscode`-free helper (e.g. in `app/code-bridge/src/actions.ts` or `open-file.ts`) with `node --test` unit tests matching the rest of `app/code-bridge/`.

### 5. Backend File Resolution & Open Endpoint (`app/backend/api/codeopen.go`)

Add **`POST /api/windows/{windowId}/code-open?server=<server>`** (Constitution § IX: `POST` for action/mutation; Constitution § I: explicit validation and timeouts; Constitution § II: derive-at-request-time from tmux + filesystem + live bridge registry):

- **Request body**:
  ```json
  {
    "path": "app/frontend/src/app.tsx",
    "line": 42,
    "col": 10,
    "waitMs": 0
  }
  ```
  - `path` (required, non-empty, ≤ 1024 bytes, no NUL bytes).
  - `line` (optional, if non-zero must be ≥ 1).
  - `col` (optional, if non-zero must be ≥ 1).
  - `waitMs` (optional, clamped to `0..10000` ms — `0` = immediate check/open with no wait; `> 0` = bounded wait for a freshly-mounted `code` tile's bridge host to register).
- **Input validation**:
  - Validate `{windowId}` via `parseWindowID(r)` (`400` on invalid).
  - Validate `?server=` via `validate.ValidateServerName` when non-empty, defaulting to `"default"` (`400` on invalid — exact `handleCodeWorkspace` / `handleCodeBridge` contract).
- **Path resolution & existence check** (pure testable helper, runs under a 5 s tmux context timeout):
  - Derive the window's ordered candidate base roots from tmux at request time:
    1. **Active pane's `cwd`** (from tmux pane listing — matches tool output relative to the shell's working directory).
    2. **`@rk_win_code_root`** (from `tmux.GetWindowOption` — matches paths relative to the latched code workspace).
    3. **Derived `gitRoot`** (from `config.FindGitRoot(activeCwd)`, falling back to first pane cwd / worktree path — matches repo-root-relative paths printed by agents, `git`, and monorepo tools when the pane cwd is a subdirectory).
  - Resolution rules:
    - Leading `~/` → expand via `validate.ExpandTilde`.
    - Absolute path → `filepath.Clean(p)` and `os.Stat`.
    - Relative path → test `filepath.Join(base, p)` across deduplicated candidate roots in priority order (1 → 2 → 3). If none exists and `p` starts with `a/` or `b/` (git diff prefixes), retry the same ladder with the leading `a/` or `b/` stripped.
  - Existence & type verification:
    - Must exist on disk (`os.Stat` succeeds). If missing → `404` `{"error": "File not found: <path>", "code": "not_found"}`.
    - If `info.IsDir()` → `422` `{"error": "Path is a directory: <path>", "code": "is_directory", "resolvedPath": "<abs>"}`.
- **Bridge delivery & graceful degradation**:
  1. Check code-server reachability (reusing the server's code-server TCP reachability probe) and installed bridge extension (`codeserver.InstalledBridgeVersion(codeserver.ExtensionsDir(home))`):
     - If code-server is unreachable → `503` `{"error": "code-server is not running", "code": "code_server_unavailable", "resolvedPath": "<abs>"}` (fail fast, no wait).
     - If `rk-code-bridge` extension is not installed → `503` `{"error": "code bridge extension is not installed", "code": "bridge_not_installed", "resolvedPath": "<abs>"}` (fail fast, no wait).
  2. Resolve the tab's live bridge host via `codebridge.ReadRecords(hostsDir)` filtered by `PIDAlive` + `codebridge.Resolve(..., Selector{Tab: windowID, Server: server, Folder: codeRoot})` (preferring exact `(server, windowID)` match, then folder fallback) and verify liveness with `codebridge.Ping` / `codebridge.Call`.
     - If no live host is ready yet and `waitMs > 0`, poll every `250 ms` until a live host matching `(server, windowID)` answers or `waitMs` / `r.Context().Done()` expires (no tmux subprocesses inside the poll loop — pure filesystem + Unix socket).
     - If still no live host → `503` `{"error": "code editor is not open for this tab", "code": "editor_not_ready", "resolvedPath": "<abs>"}`.
  3. Execute `rk.openFile` via `codebridge.Call` with `[{"path": absPath, "line": line, "col": col}]` (5 s bridge call timeout).
     - **Backward compatibility with older installed VSIX**: if the bridge returns `ErrKindUnknownCommand`, automatically fall back to `vscode.open` with `[{"$uri": fileURI(absPath)}, {"preview": false}]` and return `200` `{"ok": true, "resolvedPath": absPath, "lineSupported": false}` so users who have not yet run `xk code-server update` still get the file opened.
     - On `rk.openFile` success → return `200` `{"ok": true, "resolvedPath": absPath, "lineSupported": true}`.
- Register route in `app/backend/api/router.go` beside `code-workspace` and `code-bridge`.
- Add client function `openFileInCode(server, windowId, req)` in `app/frontend/src/api/client.ts` returning a typed discriminated union over `ok`, `not_found`, `is_directory`, `code_server_unavailable`, `bridge_not_installed`, `editor_not_ready`, and `error`.

### 6. Frontend End-to-End File Open Routing (`app/frontend/src/app.tsx`)

Handle `kind === "file"` events in both existing `TERMINAL_LINK_EVENT` listeners (mirroring the Web Tile routing architecture):

- **Terminal route (`AppShell`, capture phase — matching `detail.server === server && detail.windowId === windowParam`)**:
  1. Check if `code` tile is currently open in the layout (`const hasCode = leaves(layout).includes("code")`).
  2. Call `openFileInCode(server, windowParam, { path, line, col, waitMs: hasCode ? 3000 : 0 })`:
     - **`ok`**:
       - If `!hasCode` (the file just opened in a retained hidden code frame in the LRU!), expand `code` into view (`switchToTile("code")` on mobile; `applyLayout(grown)` on desktop if `addSurface(layout, "code", ...)` fits). If desktop layout is full (`grown === null`), raise an info toast `"Opened <basename> in Code — close a tile to show Code"` with `Copy` action.
       - If `line && !res.lineSupported`: optional subtle info toast or silent success (file opened).
     - **`not_found`**: Do **not** change layout. Show error toast `"File not found: <path>"` with a **`Copy`** action (`copyToClipboard(detail.uri)`).
     - **`is_directory`**: Do **not** change layout. Show info toast `"Path is a directory: <path>"` with **`Copy`** action.
     - **`code_server_unavailable`**: Do **not** split a closed layout onto a dead tile. Show error toast `"code-server is not running — check xk doctor"` with **`Copy`** action (if `code` tile is already open, its Restart button is already visible).
     - **`bridge_not_installed`**: If `!hasCode && hasCodeAvailable`, expand `code` into view so the user still gets the editor on the workspace; show info toast `"Opened Code — run xk code-server update to jump directly to files"` with **`Copy`** action.
     - **`editor_not_ready`** (file exists on disk, but `code` tile has not booted a live bridge host yet):
       - If `!hasCode`: check `hasCodeAvailable` (`Boolean(codeRootFor(effectiveWindow))`) and `grown = addSurface(layout, "code", ...)`.
         - If `!hasCodeAvailable` or (!isMobile && `grown === null`) → show error toast (unable to open `code` tile) with **`Copy`** action.
         - Otherwise expand `code` (`switchToTile("code")` on mobile; `applyLayout(grown)` on desktop) — which triggers `useCodeWorkspace`, `@rk_win_code_root` seed, and `<CodeSurface>` mount — then issue a follow-up `openFileInCode(server, windowParam, { path, line, col, waitMs: 10000 })`.
         - If the follow-up succeeds → done! If it times out (`editor_not_ready`) → show error toast `"Code editor is still starting — click again once loaded"` with **`Copy`** action.
- **Non-terminal-route mounts (`AppLayoutContent`, bubble phase — Boards, Quake drawer, foreign tty tiles)**:
  - Call `openFileInCode(detail.server, detail.windowId, { path, line, col, waitMs: 0 })`:
    - `not_found` / `is_directory` / `code_server_unavailable` → toast with **`Copy`** action (same copy as above).
    - `ok` → ensure `code` is in the backing window's `@rk_win_layout` if absent, and show info toast `"Opened <basename>[:line] in <tabLabel>"` with a **`Show`** action navigating to `/{server}/{windowId}`.
    - `editor_not_ready` / `bridge_not_installed` → if backing window has a code root, ensure `code` is in `@rk_win_layout` and show info toast `"Open <tabLabel> to view <basename>[:line]"` with a **`Show`** action navigating to `/{server}/{windowId}`.

### 7. Explicitly Out of Scope

The following xterm ideas discussed earlier are explicitly excluded from this change:
- `rescaleOverlappingGlyphs`
- `minimumContrastRatio`
- OSC 52 copied pill
- Custom right-click menu
- Scroll-to-bottom chip
- Inline images
- WebGL context budgeting

## Affected Memory

- `hexokit/ui/terminal`: (modify) Document the `.xterm.enable-mouse-events` I-beam cursor override (preserving pointer on hovered links and crosshair on column-select) and the file-path `ILinkProvider` (`registerLinkProvider`), file-link classification, hover card / mobile bar file actions, and capture-phase click integration.
- `hexokit/api-and-sockets`: (modify) Document `POST /api/windows/{windowId}/code-open`, its request/response contract, path resolution ladder, existence validation, and structured error codes.
- `hexokit/code-bridge`: (modify) Document the `rk.openFile` bridge command in `rk-code-bridge` (opening files at 1-based `:line[:col]` via `showTextDocument` + centered reveal) and the `vscode.open` fallback for older installed VSIX versions.

## Impact

- **Frontend CSS**: `app/frontend/src/globals.css` (I-beam cursor override + link pointer + column-select crosshair rules)
- **Frontend Link Pipeline**:
  - `app/frontend/src/lib/terminal-file-links.ts` + `terminal-file-links.test.ts` (new pure file-path parser, false-positive filters, wrapped-line `ILinkProvider`)
  - `app/frontend/src/lib/terminal-links.ts` + `terminal-links.test.ts` (extend link kinds, classification, `TerminalLinkOpenDetail` discriminated union)
  - `app/frontend/src/components/terminal-client.tsx` + `terminal-client.test.tsx` (`registerLinkProvider` after `WebLinksAddon`, file-link hover/click/mobile state)
  - `app/frontend/src/components/terminal-link-card.tsx` + `terminal-link-card.test.tsx` (`Open in Code` + `Copy` actions for `kind === "file"`)
  - `app/frontend/src/components/terminal-link-bar.tsx` + `terminal-link-bar.test.tsx` (`Open in Code` + `Copy` actions for `kind === "file"`)
  - `app/frontend/src/api/client.ts` (`openFileInCode`)
  - `app/frontend/src/app.tsx` + `app.test.tsx` (file-link routing, code-lens auto-expand, two-phase existence check + bridge wait, graceful degradation toasts)
- **Code Bridge Extension**:
  - `app/code-bridge/src/extension.ts` + helper/tests (`rk.openFile` command + line/col clamping unit tests)
- **Backend API**:
  - `app/backend/api/codeopen.go` + `codeopen_test.go` (`POST /api/windows/{windowId}/code-open`, candidate root resolution, `a/`/`b/` git-diff fallback, existence check, bridge call + `vscode.open` fallback, bounded boot wait)
  - `app/backend/api/router.go` (route registration)
- **Verification & PR Evidence (Constitution § PR Evidence)**:
  - Unit tests across Go (`just test-backend`), code-bridge (`node --test`), and frontend (`just test-frontend`)
  - Playwright e2e tests (`app/frontend/tests/e2e/terminal-links.spec.ts` or dedicated spec) verifying computed `cursor: text` over `.xterm.enable-mouse-events`, `cursor: pointer` on hovered links, clickable file path detection/hover card/mobile bar, URL non-collision, and `code-open` end-to-end flow
  - Desktop & mobile PR evidence via `just demo`

## Open Questions

None — all design decisions are resolved from the user specification and existing HexoKit architecture.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Override `.xterm.enable-mouse-events` with `cursor: text` while explicitly preserving `cursor: pointer` on `.xterm-cursor-pointer` and `cursor: crosshair` on `.column-select.focus`; accept I-beam across the whole pane under tmux `mouse on` | Discussed — user specified exact CSS selectors, specificity tradeoff, and native-terminal parity | S:95 R:95 A:95 D:95 |
| 2 | Certain | Register file-path detector via `terminal.registerLinkProvider()` after `WebLinksAddon` so OSC 8 and bare HTTP(S) URLs retain overlap precedence | Discussed — user specified `registerLinkProvider()` and non-collision with OSC 8 / `WebLinksAddon`; xterm `Linkifier2` resolves overlap by registration order | S:90 R:90 A:95 D:90 |
| 3 | Certain | Exclude other xterm ideas (`rescaleOverlappingGlyphs`, `minimumContrastRatio`, OSC 52 copied pill, custom right-click menu, scroll-to-bottom chip, inline images, WebGL context budgeting) | Discussed — explicitly rejected out of scope by user | S:100 R:100 A:100 D:100 |
| 4 | Confident | Deliver file opens from daemon via `POST /api/windows/{windowId}/code-open` over `rk-code-bridge` Unix socket using a new `rk.openFile` command (with automatic `vscode.open` fallback on older installed VSIX) | Codebase architecture — `rk-code-bridge` is already tab-keyed per `(server, windowId)`, preserves `CodeSurface` mount-generation/LRU invariants, and supports exact `:line[:col]` via `showTextDocument` | S:70 R:75 A:90 D:80 |
| 5 | Confident | Resolve relative file paths in order: active pane `cwd` → `@rk_win_code_root` → derived `gitRoot`, with `~/` expansion and `a/`/`b/` git-diff prefix fallback | Codebase architecture — all three roots are already derived per window; pane cwd matches compiler/rg output, while code root and git root catch repo-relative paths from agents and git | S:65 R:85 A:85 D:75 |
| 6 | Confident | Validate file existence before expanding a closed `code` tile (`waitMs: 0` fast check/retained-frame open first, then expand + `waitMs: 10000` follow-up on `editor_not_ready`) | Prevents false-positive or deleted paths from disrupting tile layout while making opens in LRU-retained hidden code frames instant | S:65 R:80 A:85 D:75 |
| 7 | Confident | Show `Open in Code` and `Copy` buttons on `TerminalLinkCard` and `TerminalLinkBar` for file links (omitting external browser `Open ↗`), and route both plain click and `Cmd/Ctrl+Click` on file links to `Open in Code` | Local file paths have no external browser URL; honoring both plain click and `Cmd/Ctrl+Click` preserves developer muscle memory from VS Code and iTerm2 | S:60 R:85 A:85 D:70 |
| 8 | Confident | Keep Option A adaptive hover-card header rule for file links (omit URI header on single-line file paths; show chip + full path header on wrapped multi-line file paths) | Consistent with existing `shouldShowLinkCardUriHeader` design for single-line bare URLs; easily reversed if visual review prefers an always-visible header | S:55 R:90 A:75 D:60 |
| 9 | Confident | Match absolute, `~/`, `./`, `../`, and slash-separated relative paths with extension or known extensionless filenames plus bare `file.ext:line[:col]` across `:line`, `:line:col`, `(line)`, `(line,col)`, while excluding URLs, emails, timestamps, semver, and IPv4 | Standard terminal file-path linkifier grammar balancing recall on `tsc`/`go test`/`rg`/agent output against low false positives; pure helper easily tuned | S:65 R:85 A:80 D:65 |
| 10 | Confident | Degrade gracefully when code-server is unreachable (error toast with Copy, no dead layout split) or `rk-code-bridge` is absent (expand Code tile + info toast suggesting `xk code-server update` with Copy) | Keeps terminal layout clean when code-server is down while still giving useful editor access when bridge VSIX is absent | S:65 R:80 A:85 D:70 |

10 assumptions (3 certain, 7 confident, 0 tentative, 0 unresolved).
