# Intake: Expose Canonical Tab Links Across All Remaining UI Surfaces

**Change**: 261215-4438-tab-link-ui-surfaces
**Created**: 2026-12-15

## Origin

> Following the merge of Canonical Tab Identity (T1–T4: #1387, #1389, #1388, #1391) and Single-Address Remote Hosts (R1–R9), the user asked for a full UI surface audit to see everywhere else canonical tab identity should be exposed (`docs/wiki/tab-identity-ui-surfaces-studies.html`), settled the terminology ("tab link" / `link`, not "block id"), and confirmed all four open decisions:
> 1. Include the Compose Strip inline `@tab` / `Insert tab…` mention picker alongside Drag-to-Compose in this single change.
> 2. Sidebar `PANE` panel uses **Opt A**: a dedicated `link` copyable register row (`loom2/hexokit/@12`, click copies canonical URL) right above `tmx %7`, matching Row Flyout 1:1.
> 3. Desktop Status Bar replaces bare `tmx %7` with a clickable short-address chip (`loom2/hexokit/@12`, click copies canonical URL, tooltip shows full URL + `%7`).
> 4. Simplify the palette label `Tab: Copy Canonical Link` → `Tab: Copy Tab Link` (matching `Copy tab link` everywhere else, plus `Board: Copy Focused Tab Link` on `/board/$name` and `Selection: Copy Tab Links` for multi-select).

## Why

Canonical tab URLs (`https://<canonical-host>/{server}/{N}`, built via `useTabLinkContext()` + `buildCanonicalTabUrl()` / `buildShortTabAddr()`) are already wired into the Top Bar (terminal route), Sidebar Row Flyout, `⌘K` Palette, Terminal Link Hover Card (#1396), and Desktop Shell deep-link routing. However, several of the highest-frequency surfaces where humans monitor or reference multiple agents still lack tab-link access:

1. **Flyout vs `PANE` panel drift**: The hover flyout already exposes a `link` register row, while the persistent sidebar `PANE` panel (`status-panel.tsx`) only exposes `tmx %7` (copying bare `%7`, unusable across workspaces or hosts).
2. **Board view blind spot**: On `/board/conductors`, `/board/operators`, and pinned boards, users monitor cross-workspace agents side-by-side — the exact moment they want to reference one agent to another — yet `BoardHeader` has no Copy-Link button and `/board/$name` has no `Board: Copy Focused Tab Link` palette action.
3. **Split-view foreign tiles**: When 2–4 tabs are split side-by-side (`surface-layout.tsx`), the top-bar Copy-Link button only copies the route's home tab; foreign/split tiles have no per-tile Copy-Link verb.
4. **Status bar `tmx` dead end**: When the `PANE` panel is collapsed, the desktop status bar (`status-bar.tsx`) mirrors `tmx %7` and copies bare `%7` instead of the tab's canonical URL.
5. **High-friction agent-to-agent referencing in Compose Strip**: Referencing Agent B while typing to Agent A in `compose-strip.tsx` requires leaving Compose, finding Agent B, copying its link, returning, and pasting. Sidebar `WindowRow` already carries `WINDOW_DRAG_MIME` + `{server, windowId, keys?}` JSON drag payloads, making drag-to-Compose zero-chrome, and an inline `Insert tab…` / `@tab` mention picker gives keyboard & mobile parity.
6. **Batch & triage friction**: Multi-selected tabs in the sidebar (`SelectionIndicator` / `Selection:` palette group), Workspace Overview preview tiles (`session-tiles.tsx`), and Watched Workers rows (`watched-table.tsx`) lack quick copy-link affordances.

## What Changes

All changes are frontend-only (`app/frontend/src/`) reusing `useTabLinkContext()`, `buildCanonicalTabUrl()`, `buildShortTabAddr()`, `copyToClipboard()`, `useToast()`, and `CopyLinkGlyph` (`top-bar-icons.tsx`). Terminology everywhere is **`tab link`** / **`link`** (never "block id" or internal jargon "Canonical" in UI copy).

### 1. Sidebar `PANE` Panel (`app/frontend/src/components/sidebar/status-panel.tsx`, `sidebar/index.tsx`)
- Pass `server` prop into `WindowPanel`.
- Add `"link"` to `CopyableRowKey` (`"link" | "tmx" | "cwd" | "git" | "mdl" | "ctx" | "fab" | "pr"`).
- Render a `link` `CopyableRow` immediately above `tmx` (Opt A — exact 1:1 parity with `row-flyout-card.tsx`): displays the short address (`loom2/hexokit/@12` or `hexokit/@12`), uses the link icon, tooltip `"Copy tab link (<canonicalUrl>)"`, click copies the canonical URL via `buildCanonicalTabUrl(...)` with copied-checkmark feedback and toast.
- Keep `tmx %7` untouched immediately below it for local tmux pane-id muscle memory.

### 2. Board Pane Headers & Palette (`app/frontend/src/components/board/board-header.tsx`, `board-page.tsx`)
- Add a compact non-draggable `Copy tab link` icon button (`CopyLinkGlyph`) in `BoardHeader` beside the Unpin button (renders on all boards — Conductors, Operators, and pinned boards — even when `onUnpin` is absent on built-in role boards). Stops click propagation so it never refocuses or drags the card; copies canonical URL for `{server: entry.server, windowId: entry.windowId}` and toasts.
- Register `Board: Copy Focused Tab Link` in `BoardPage`'s `boardRouteActions` (Constitution V keyboard parity) copying the currently focused board entry's canonical URL.

### 3. Split-View Tile Headers (`app/frontend/src/components/surface-layout.tsx`)
- In the desktop tile header verb cluster, when `leafCount > 1` (multi-tile split view) or on a foreign leaf (`leafHome !== undefined && leafHome !== windowId`), render a compact `Copy tab link` verb button (`VERB_BUTTON_CLASS`, `CopyLinkGlyph`, `data-no-tile-drag`, `aria-label="Copy tab link"`).
- Copies the canonical URL for *that tile's* owning window (`tileWindowIdOf(leafId)` on `server`) with copied-checkmark feedback and toast. Omitted when `leafCount === 1` on the home tab so it never duplicates the top-bar button.

### 4. Desktop Status Bar (`app/frontend/src/components/status-bar.tsx`)
- Replace bare `tmx %7` segment with a clickable `link` short-address chip (`loom2/hexokit/@12` or `hexokit/@12`) in the same `prio: 3` left-cluster slot (retaining the `tmx` fold slot ID or migrating cleanly to `link` in `status-bar.tsx` + `lib/status-bar-fold.ts`).
- Tooltip displays `Copy tab link (<canonicalUrl> · pane %7)` (or without `· pane %7` when no pane ID).
- Clicking copies the canonical URL with `copied ✓` feedback; folded overflow menu row mirrors the same copy action (`Copy tab link`).
- Preserves the existing `PANE`-expanded yield rule unchanged.

### 5. Compose Strip — Drag-to-Insert & Inline `@tab` / `Insert tab…` Picker (`app/frontend/src/components/compose-strip.tsx`)
- **Drag-to-Compose**: Accept sidebar tab drags (`e.dataTransfer.types.includes(WINDOW_DRAG_MIME)`) on the Compose Strip drop zone with subtle green drop-ring highlight. On drop, parse the `application/json` payload (`{server, windowId, keys?}`):
  - Single-tab drag: resolve canonical URL via `buildCanonicalTabUrl(...)` and insert at the textarea caret via `insertTextAtCaret` (with clean surrounding space padding when needed).
  - Multi-tab drag (`keys` array of `"server:@N"`): resolve all canonical URLs and insert space- or newline-separated at the caret.
- **Inline Tab-Link Picker (`Insert tab…` button + `@tab` caret trigger)**:
  - Add a compact `Insert tab link` button (`CopyLinkGlyph`) in the Compose Strip toolbar (accessible on desktop and mobile) that opens an anchored tab-mention popover.
  - Also trigger the popover when the user types `@tab` (followed by optional filter query, e.g., `@tab back`) at the caret inside the textarea.
  - Lists live tabs across all loaded workspaces (`sessionsByServer`), filterable by tab name, workspace, group, or `@N`, with keyboard navigation (`ArrowUp`, `ArrowDown`, `Enter`, `Tab` to insert; `Escape` to close without closing Compose), mouse/touch click, and `useOccludes` registration so Electron native web-tile guests hide cleanly behind the popover.
  - Selecting an item replaces the `@tab…` trigger (if opened via trigger) or inserts at caret with the tab's canonical URL and focuses the textarea.

### 6. Sidebar Multi-Select `Copy N tab links` (`app/frontend/src/components/sidebar/index.tsx`, `app.tsx`)
- In `SelectionIndicator`, add a compact `Copy links` button when `count >= 2` (or `count >= 1`, positioned beside `◫ Split`), copying one canonical URL per line for all selected `"server:@N"` entries and showing a toast (`Copied N tab links`).
- Register `Selection: Copy Tab Links` in the `Selection:` palette actions group (Constitution V keyboard parity).

### 7. Contextual Hover Copy on Workspace Overview & Watched Workers (`app/frontend/src/components/session-tiles/session-tiles.tsx`, `app/frontend/src/components/watched-table.tsx`)
- **Workspace Overview (`/$server`, `session-tiles.tsx`)**: Render a subtle hover-revealed `Copy tab link` icon button in each non-ghost window preview tile header (`stopPropagation` so clicking copies the canonical URL without navigating).
- **Watched Workers (`watched-table.tsx`)**: Render a subtle hover-revealed `Copy tab link` icon button on each live `worker` row (when `server` is known, or resolved from `win`), copying the worker's canonical URL without navigating.

### 8. Palette Label Polish (`app/frontend/src/lib/palette/tab-link.ts`, `app.tsx`)
- Rename `Tab: Copy Canonical Link` → `Tab: Copy Tab Link` (keeping ID `tab-copy-canonical-link` or updating callers/tests cleanly).
- Keep `Tab: Copy Short Address` unchanged.
- Keep `docs/wiki/tab-identity-ui-surfaces-studies.html` committed and indexed in `docs/specs/index.md` as the companion design study.

## Affected Memory

- `run-kit/ui/sidebar`: (modify) Document the `PANE` panel `link` register row (Opt A) and `SelectionIndicator` / `Selection: Copy Tab Links` multi-select copy affordance.
- `run-kit/ui/boards`: (modify) Document `BoardHeader` Copy-Link button and `Board: Copy Focused Tab Link` palette entry.
- `run-kit/ui/lenses-and-layout`: (modify) Document split-view tile-header `Copy tab link` verb (`leafCount > 1` or foreign leaf).
- `run-kit/ui/top-bar`: (modify) Document desktop `StatusBar` `link` short-address chip replacing bare `tmx %7`.
- `run-kit/ui/compose-and-bottom-bar`: (modify) Document Drag-to-Compose (`WINDOW_DRAG_MIME`) and the inline `Insert tab…` / `@tab` tab-link picker.
- `run-kit/ui/keyboard-and-palette`: (modify) Document `Tab: Copy Tab Link` rename, `Board: Copy Focused Tab Link`, and `Selection: Copy Tab Links`.
- `run-kit/ui/routes-and-shell`: (modify) Document hover-reveal copy-link affordances on Workspace Overview preview tiles (`/$server`) and Watched Workers rows.

## Impact

- **Frontend components**: `sidebar/status-panel.tsx`, `sidebar/index.tsx`, `board/board-header.tsx`, `board/board-page.tsx`, `surface-layout.tsx`, `status-bar.tsx`, `lib/status-bar-fold.ts`, `compose-strip.tsx`, `session-tiles/session-tiles.tsx`, `watched-table.tsx`, `lib/palette/tab-link.ts`, `app.tsx`, plus a new focused component `components/compose-tab-picker.tsx` (and pure filter helper) so `compose-strip.tsx` stays modular.
- **No backend or Desktop Shell changes**: `useTabLinkContext()`, `buildCanonicalTabUrl()`, and `buildShortTabAddr()` already provide canonical URL resolution across browser and Desktop Shell.
- **Tests & PR evidence**: Vitest unit tests for every touched surface + Playwright e2e spec covering desktop and mobile + `just demo` Before/After web recordings (desktop + mobile) per Constitution § PR Evidence.

## Open Questions

None — all four open design decisions were settled by the user before intake.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use "tab link" / `link` terminology everywhere (not "block id") and rename `Tab: Copy Canonical Link` → `Tab: Copy Tab Link` | Discussed — user explicitly agreed to `tab link` / `link` and confirmed Question 4 | S:95 R:95 A:95 D:95 |
| 2 | Certain | Sidebar `PANE` panel uses Opt A: dedicated `link` copyable register row above `tmx %7` | Discussed — user explicitly selected Opt A (Question 2) | S:95 R:95 A:95 D:95 |
| 3 | Certain | Desktop Status Bar replaces bare `tmx %7` with clickable short-address `link` chip copying canonical URL (tooltip includes `%7`) | Discussed — user explicitly confirmed Question 3 | S:95 R:95 A:90 D:90 |
| 4 | Certain | Include Compose Strip inline `@tab` / `Insert tab…` mention picker alongside Drag-to-Compose in this single change | Discussed — user explicitly confirmed Question 1 | S:90 R:85 A:90 D:90 |
| 5 | Confident | Split-view tile header Copy-Link button renders only when `leafCount > 1` or on foreign leaves, avoiding duplication with the top bar at arity 1 | Proposed in design study; preserves Constitution IV minimal chrome in single-pane mode | S:90 R:95 A:90 D:85 |
| 6 | Confident | Compose `@tab` picker triggers on `@tab` (word boundary / start of input) with optional trailing filter text, inserts canonical URL with space padding, and registers with `useOccludes` | Standard caret-trigger pattern avoiding false triggers on email addresses or ordinary `@N` mentions; respects Electron native web-tile guest occlusion rule | S:85 R:90 A:85 D:85 |
| 7 | Confident | `BoardHeader` Copy-Link button renders on all boards (built-in Conductors/Operators as well as pinned boards), regardless of whether `onUnpin` is provided | Built-in role boards are a primary cross-workspace coordination surface; button is non-draggable and stops click propagation | S:90 R:95 A:90 D:90 |
| 8 | Confident | Multi-select `SelectionIndicator` Copy-Links button shows for `count >= 2` (matching `◫ Split`), while `Selection: Copy Tab Links` palette action works for any `count >= 1` | Keeps single-selection indicator compact while giving full keyboard palette coverage | S:85 R:95 A:90 D:85 |

8 assumptions (4 certain, 4 confident, 0 tentative, 0 unresolved).
