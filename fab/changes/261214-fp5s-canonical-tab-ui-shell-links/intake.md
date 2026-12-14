# Intake: Canonical Tab Identity — UI Copy Link, Palette Paste-to-Jump & Desktop Shell Deep-Link Routing (T3)

**Change**: 261214-fp5s-canonical-tab-ui-shell-links
**Created**: 2026-12-14

## Origin

> Execute step T3 (UI Copy Link (Top Bar, Flyout, Row Menu, Mobile), ⌘K Copy + Paste-to-Jump, Desktop Shell deep-link routing) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-14-canonical-tab-identity.md. Read the whole plan first (Decisions and Rules bind you), then implement only the T3 Brief.

Initiated via `/fab-new` from step **T3** of the Canonical Tab Identity plan (`fab/plans/sahil/26-12-14-canonical-tab-identity.md`, companion visual study `docs/wiki/canonical-tab-identity-studies.html`). Prerequisites **T1** (`261214-w7ks-canonical-tab-url-cli-targets`, pure `internal/tabaddr` + `xk tab url` + universal CLI target resolution) and **R8** (`261214-ohwg-tsnet-autoswitch-configure-host-default`, `hosts.yaml` sync + `hosts:configure` warm/cold view handoff) are already present on this branch.

### Bound Plan Decisions (Do Not Reopen)

- **Primary tab identity format**: Real canonical HTTPS URL `<canonicalUrl>/{server}/{N}` (emits `/{server}/{N}` without `@`, matching SPA routes; accepts `/{server}/{N}`, `/{server}/@N`, and `/{server}/%40N` on parse), with optional `#%N` pane fragment.
- **Shorthand grammar**: `[host/]{server}/@N[/<surface>[/<n>]]` and `[host/]{server}/%N`, mirroring Go's `app/backend/internal/tabaddr/ref.go`.
- **Top bar surfacing**: Surface a compact Copy-Link button in terminal mode using the shared `TOP_BAR_BUTTON*` sizing tokens (`controlClass({ variant: "icon" })`) and participating in the existing overflow fold ladder, alongside the sidebar row flyout `link` register + action row, `⌘K` palette (Copy + Paste-to-Jump), and mobile coarse-pointer card.
- **Local-only fallback**: Emit `window.location.origin + "/{server}/{N}"` when `canonicalUrl` is empty so every copy affordance always produces a valid, clickable URL even without Tailscale.

## Why

Every HexoKit tab is uniquely addressed by `(host, workspace, @N)` and every Tailscale-enabled host already reports its `canonicalUrl` via `event: tailscale` and `GET /api/health`. However, copying or following tab addresses in the web UI and Desktop Shell remains broken across devices and hosts:

1. **The `127.0.0.1` copy trap**: Copying a URL from the browser address bar or Desktop Shell while connected locally yields `http://127.0.0.1:<port>/{server}/{N}` — dead on phones, broken for peers, and unusable by remote Conductors — even though the SPA already knows the host's live `canonicalUrl`.
2. **No one-click copy from active chrome**: Users have no Copy-Link control in the terminal top bar, sidebar row flyout, or mobile rail card, and no `Tab: Copy Canonical Link` / `Tab: Copy Short Address` actions in `⌘K`.
3. **No Paste-to-Jump or Desktop Shell deep-link routing**: Pasting a tab URL (`https://hk-loom2.tail1234.ts.net/hexokit/12`) or short address (`loom2/hexokit/@12`) from Slack, Linear, or a peer agent into `⌘K` produces zero matches, and clicking a canonical tab URL inside a terminal or SPA link in Desktop Shell kicks out to the OS external browser because `setWindowOpenHandler` and `will-navigate` are currently all-external.

Implementing T3 closes the human-facing loop on top of T1's grammar and R8's `hosts.yaml`/view-handoff plumbing: copying a tab link from any surface produces a globally routable canonical URL, and pasting or clicking one lands directly on the target host and tab without losing live terminal or socket state.

## What Changes

### 1. Pure TypeScript Tab-Ref Module (`app/frontend/src/lib/tab-ref.ts` + `tab-ref.test.ts`)

Create a dependency-free TypeScript twin of Go's `app/backend/internal/tabaddr/ref.go`:

- **Types**:
  ```ts
  export type TabRefKind = "url" | "host-short" | "workspace-short" | "bare";

  export interface TabRef {
    kind: TabRefKind;
    origin: string;    // normalized "https://hk-loom2.tail1234.ts.net" (kind === "url" only)
    host: string;      // hosts.yaml alias (host-short) or lowercased hostname (url)
    server: string;    // validated tmux server name
    windowId: string;  // "@N" or ""
    paneId: string;    // "%N" or ""
    surface: string;   // "web" | "tty" | "code" | "gui" | ""
    index: number;     // 1-based web tab slot; 0 = absent
  }
  ```
- **`normalizeTabOrigin(raw: string): string | null`**: Strict `http:` / `https:` bare origin normalization — trims outer whitespace, rejects embedded whitespace/control characters, userinfo (`@` in authority), non-`http(s)` schemes, missing hostnames, and invalid ports (including `:0`), lowercases scheme and host, omits default ports (`:80`, `:443`), keeps IPv6 bracketed.
- **`parseTabRef(raw: string): TabRef | null`**:
  - Trims outer whitespace (for clipboard paste ergonomics), rejects empty strings or embedded whitespace/control characters.
  - **URL arm** (`http://` or `https://`, case-insensitive):
    - Splits optional `#%N` fragment *before* `new URL()` so literal pane tokens (`#%7`, `#%12`) are not corrupted by URL percent-decoding; rejects empty or non-`^%[0-9]+$` fragments.
    - Rejects query strings (`?`).
    - Requires exactly 2 non-empty path segments `/{server}/{window}`.
    - Decodes and validates `server` against `^[A-Za-z0-9._-]+$` (matching `validate.ValidateServerName`, rejecting `.` / `..` / path traversal).
    - Decodes `{window}` (accepting `12`, `@12`, `%4012`) and normalizes to `@<N>`, validating `^@[0-9]+$`.
  - **Slash-shorthand & bare arm** (`[host/]{server}/(@N|%N)[/<surface>[/<n>]]`):
    - Rejects empty segments and multiple `@N`/`%N` pivot segments.
    - Locates the single pivot segment matching `^@[0-9]+$` or `^%[0-9]+$`.
    - `0` prefix segments → `bare`; `1` prefix segment → `workspace-short` (validated `server`); `2` prefix segments → `host-short` (validated `host` matching `^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$` or valid hostname, plus validated `server`); `>2` prefix segments → invalid (`null`).
    - Pane pivot `%N` forbids any trailing surface suffix.
    - Window pivot `@N` allows optional `/<surface>[/<n>]` (`tty`, `web`, `code`, `gui`; 1-based positive integer `<n>` for `web` only).
- **Formatters**:
  - `buildCanonicalTabUrl({ canonicalUrl, windowOrigin, server, windowId, paneId? }): string | null` — chooses trimmed non-empty `canonicalUrl` first, else `windowOrigin`; normalizes origin; emits `<origin>/<server>/<N>[#<paneId>]` (stripping `@` from `windowId` via `windowIdToUrlSegment`).
  - `buildShortTabAddr({ hostName, server, windowId, paneId? }): string` — emits `[<hostName>/]<server>/<@N|%P>` (omits `<hostName>/` when `hostName` is empty/whitespace).
  - `tabRoutePath(server: string, windowId: string): string` — returns `/${server}/${windowIdToUrlSegment(windowId)}`.
- **Shared Live Canonical-URL & Short-Host Hook** (`useTabLinkContext()` in `app/frontend/src/hooks/use-tab-link-context.ts` or exported alongside):
  - Follows the exact `CanonicalUrlReporter` / `useGlobalPaletteActions` precedence:
    ```ts
    const tailscaleSignal = useTailscale();
    const healthCanonicalUrl = useHealthCanonicalUrl();
    const canonicalUrl =
      tailscaleSignal !== null ? (tailscaleSignal.canonicalUrl || null) : healthCanonicalUrl;
    ```
  - Resolves `shortHostName` from `useInstanceName()` (`instanceName || hostname`, tolerant outside `InstanceNameProvider` for unit tests), so Top Bar, Sidebar Flyout, and Palette derive identical URLs and short addresses from one source.

### 2. Top Bar Copy-Link Button (`app/frontend/src/components/top-bar.tsx`, `top-bar-icons.tsx`, `top-bar-overflow-menu.tsx`)

- Add `LinkGlyph` (14×14 Lucide `link-2` SVG, `data-icon="copy-link"`) and a brief-confirmation `CheckGlyph` (`data-icon="copy-link-check"`) to `app/frontend/src/components/top-bar-icons.tsx`.
- Register a `copy-link` entry in `TopBar`'s right-cluster `RegistryEntry[]`:
  - `modes: ["terminal"]`, `menuGroup: "window"`, `hidden: !(mode === "terminal" && currentWindow && server)`.
  - Placed in the right cluster before `update-chip` / `refresh` (between `layout` and `refresh`) so it stays visible at standard desktop widths and participates in `computeFit` overflow degradation on narrow widths without wrapping or crowding.
  - **`barRender`**: Fixed-size square button using `controlClass({ variant: "icon" })` (`TOP_BAR_BUTTON_BASE` — 28×28 fine / 40×40 coarse), `aria-label="Copy tab link"`, `data-testid="top-bar-copy-link"`, wrapped in `<Tip label={...}>` showing `Copy tab link (${url})`. Clicking copies `buildCanonicalTabUrl(...)` via `copyToClipboard`, flashes the copied checkmark state for ~1500 ms, and toasts `Copied ${url}` (or an error toast if clipboard write returns `false`).
  - **`menuRender`**: `CopyLinkMenuRow` using `controlClass({ variant: "menu-row" })` with `LinkGlyph` + `Copy tab link` under the overflow menu's **Tab** (`menuGroup: "window"`) section when folded on narrow/mobile viewports.

### 3. Sidebar Row Flyout Card & Mobile Coarse Action Card (`app/frontend/src/components/sidebar/row-flyout-card.tsx`, `window-row.tsx`)

In HexoKit's sidebar architecture, `WindowFlyoutContent` (rendered by `useRowFlyout`) is the single unified card for desktop fine-pointer row hover, roving keyboard focus, AND mobile coarse-pointer status-rail tap/scrub — there is no separate right-click window-row context menu or separate mobile bottom sheet. Updating `WindowFlyoutContent` surfaces canonical link copying uniformly across all three:

- **Wire `server` into `WindowFlyoutContent`**: pass `server?: string` from `WindowRow` (already available as `server` / `srv`, omitted on ghost rows).
- **`link` register row** in `WindowFlyoutContent`'s body block (rendered whenever `server` and `win.windowId` are present; updates `hasBody` so cards with no fab/PR registers still render the body cleanly):
  - Aligned with existing registers (`prefix="link"` / `data-testid="row-flyout-link"`).
  - Displays the scannable short address (`loom2/hexokit/@12` via `buildShortTabAddr`) with `title={canonicalUrl}`.
  - Includes an inline **Copy** button (`data-testid="row-flyout-link-copy"`, `aria-label="Copy canonical tab link"`, `onClick` stops propagation so clicking never selects the row) that copies the full canonical URL, briefly flips to `Copied ✓` (~1500 ms), and emits a toast `Copied ${canonicalUrl}`.
- **`Copy tab link` action row** in `WindowFlyoutContent`'s `CardActionList` (rendered whenever `server` and `win.windowId` are present, placed at the top of the action list before `Change color…` or alongside non-destructive tab actions):
  - Uses `CardActionRow` with `LinkGlyph`, `label="Copy tab link"`, `hint="canonical URL"`, `testid="row-flyout-copy-link-action"`.
  - Copies the full canonical URL, toasts `Copied ${canonicalUrl}`, and closes the card — giving mobile users a one-tap coarse-pointer action row matching the visual study's Mobile Action Sheet mock, and desktop keyboard users a Tab-reachable menu action.

### 4. Command Palette — Copy Actions & Paste-to-Jump (`app/frontend/src/components/command-palette.tsx`, `app/frontend/src/lib/palette/tab-link.ts`, `app/frontend/src/app.tsx`)

- **Palette Copy Actions** (pure builder in `app/frontend/src/lib/palette/tab-link.ts`, wired on active terminal routes in `app/frontend/src/app.tsx`):
  - `id: "tab-copy-canonical-link"`, `label: "Tab: Copy Canonical Link"`, `description: canonicalUrl` — copies canonical URL and toasts confirmation.
  - `id: "tab-copy-short-address"`, `label: "Tab: Copy Short Address"`, `description: shortAddr` — copies `[<host>/]{server}/@N` and toasts confirmation.
  - Registered without a default keyboard chord so terminal copy bindings (`⌘⇧C` / `Ctrl+Shift+C`) never collide.
- **Paste-to-Jump** (pure resolver in `app/frontend/src/lib/palette/tab-link.ts`, wired via an optional `resolveQueryAction?: (query: string) => PaletteAction | null` prop on `CommandPalette` from `LayoutCommandPalette` in `app.tsx`):
  - Triggered when `confirming === null && picking === null && subListing === null` and `parseTabRef(query.trim())` returns a `url`, `host-short`, or `workspace-short` ref (bare `@N`/`%N` alone does not hijack normal command filtering).
  - Injects a top-ranked synthetic action at index `0` of `filtered` (ahead of fuzzy matches, never blocked by zero-match `askOperator`):
    - **Label format**: `Jump to ${displayHost} › ${ref.server} › ${targetLabel}` (or `Jump to ${ref.server} › ${targetLabel}` for `workspace-short`).
  - **Pane-only shorthand (`%N` without `@N`)**: on same host, looks up the owning window in `sessionsByServer.get(ref.server)` by scanning `win.panes` for `paneId === ref.paneId`; if found, navigates to that window's `/{server}/{N}`. On remote hosts where pane→window mapping isn't locally cached, renders a clear disabled description (`Pane target requires a window ID (@N) for remote jump`).
  - **Host resolution**:
    - **Same host**: `workspace-short`, OR `url` whose `ref.origin` matches normalized `canonicalUrl` / `window.location.origin` / current shell host's `url` or `canonicalUrl`, OR `host-short` matching self (`instanceName`, `hostname`, current shell host `name`, or hostname of `canonicalUrl`, case-insensitive). Action navigates directly via TanStack Router to `/${ref.server}/${windowIdToUrlSegment(windowId)}`.
    - **Remote host in Desktop Shell (`isShell()`)**: loads the host list via `listShellHosts()` (falling back to `listShellServers()` on older shells) when the palette opens. Matches `url` by normalized `url` or `canonicalUrl`; matches `host-short` by case-insensitive `name`, `machine`, or hostname of `url`/`canonicalUrl`.
      - Registered remote host → calls `openShellHostPath(host.id, tabRoutePath(ref.server, ref.windowId))` (switching host view and navigating in-place).
      - Unregistered remote `url` → opens the canonical URL externally (`window.open(url, "_blank", "noopener,noreferrer")`), with description `External host — opens in browser`.
      - Unrecognized `host-short` alias → renders a disabled row with description `Unknown host "${ref.host}" — add in Settings → Remote`.
    - **Remote host in Browser (`!isShell()`)**: lazily fetches `getHosts()` (`GET /api/hosts`) when the palette opens (caching for the open session). Matches `host-short` by case-insensitive `name` or hostname of `url`/`canonicalUrl`.
      - Matched `host-short` or remote `url` → opens `<targetOrigin>/{server}/{N}[#%P]` in a new browser tab (`window.open(..., "_blank", "noopener,noreferrer")`), preferring `host.canonicalUrl || host.url`.
      - Unrecognized `host-short` alias → renders a disabled row with description `Unknown host "${ref.host}" — add in Settings → Remote`.

### 5. Desktop Shell Deep-Link Routing (`app/desktop/src/{window-open.ts,main.ts,preload.ts}` + `app/frontend/src/lib/shell.ts` + `app/frontend/src/app.tsx`)

- **Pure Electron-Free Policy & Parser (`app/desktop/src/window-open.ts` + `window-open.test.ts`, tested under `node --test`)**:
  - `parseCanonicalTabUrl(rawUrl: string): { origin: string; server: string; windowId: string; path: string } | null` — mirrors `tabaddr.ParseRef` URL arm using `normalizeStrictOrigin` from `hosts-yaml.ts`: strict `http(s)` origin, optional `#%N` fragment stripped before URL parse, no query string, exact 2 path segments `/{server}/{window}`, validated `server` (`^[A-Za-z0-9._-]+$`, not `.`/`..`) and `window` (`^@?[0-9]+$` after percent-decoding), returning normalized `path = "/<server>/<N>"`.
  - `validateOpenPath(rawPath: unknown): string | null` — validates `hosts:open-path` IPC path arguments: non-empty string starting with `/`, not starting with `//` (rejects protocol-relative URLs), no whitespace or control characters, safe relative path.
  - `resolveHostTabDeeplink(url: string, list: HostList): { hostId: string; path: string } | null` — parses `url` via `parseCanonicalTabUrl` and looks up `origin` via `findHostByIdentity(list, origin)` (matching both normalized `url` and `canonicalUrl`, active host wins on tie). Returns `null` for non-tab URLs or unregistered origins.
- **IPC Bridge (`app/desktop/src/preload.ts`, `app/desktop/src/main.ts`, `app/frontend/src/lib/shell.ts`)**:
  - Preload adds to `runkitShell.hosts`:
    - `openPath: (hostId: string, path: string): Promise<unknown> => ipcRenderer.invoke("hosts:open-path", { hostId, path })`
    - `onNavigate: (handler: (payload: unknown) => void): (() => void) => ...` on channel `"hosts:navigate"`.
  - Main registers `ipcMain.handle("hosts:open-path", ...)` gated by `isHostsSender(event)`: validates `{ hostId, path }`, calls `reconcileHostsYaml()`, and dispatches `openHostPath(win, hostId, path)`:
    - Extends `attachHostView(win, host, route, options)` with `options?: { openSettingsTab?: string; navigatePath?: string }`:
      - **Cold view (`created === true`)**: loads `host.url + path` directly (never overwrites with stale `lastPath`).
      - **Warm view (`!created`)**: if `viewLoadFailed.get(viewKey(win.id, host.id))` is true (dead-host recover state), reloads `host.url + path`; otherwise pushes `wc.send("hosts:navigate", { path })` (deferring to `did-finish-load` if `wc.isLoadingMainFrame()`), updating the SPA route via TanStack Router without reloading the page or dropping WebSockets/xterm scrollback.
    - **Popout window preservation**: popout windows remain pinned to their host; if `openHostPath` is invoked from a popout targeting a different host, route to the most recently focused non-popout main window (bringing it to front), or refuse cleanly if no main window exists (for external-link clicks from a popout with no main window, fall back to `shell.openExternal`).
  - Frontend `app/frontend/src/lib/shell.ts`: add structurally narrowed additive helpers `canOpenShellHostPath()`, `openShellHostPath(hostId: string, path: string)`, and `onShellNavigate(handler: (path: string) => void)`.
  - Frontend `app/frontend/src/app.tsx`: subscribe to `onShellNavigate((path) => { void router.navigate({ to: path }); })` in the root layout so warm shell navigations transition smoothly through TanStack Router.
- **External-Link & Navigation Interception (`app/desktop/src/main.ts` `web-contents-created`)**:
  - In `contents.setWindowOpenHandler(({ url }) => ...)`: for non-guest host views (covering terminal `WebLinksAddon` clicks and SPA `<a target="_blank">` links), call `reconcileHostsYaml()` / `resolveHostTabDeeplink(url, loadHosts(userDataDir()))`. On match, route internally via `openHostPath(targetWin, match.hostId, match.path)` and return `{ action: "deny" }` without calling `shell.openExternal`. Unregistered origins and non-tab URLs keep the exact existing `windowOpenAction(url)` behavior.
  - In `guardNavigation` (`will-navigate` / `will-redirect`): for non-guest host views, before falling through to `shell.openExternal` (and also when an in-window navigation targets a registered host's `canonicalUrl` tab URL while viewing via loopback), check `resolveHostTabDeeplink(url, loadHosts(userDataDir()))`; on match, `event.preventDefault()` and route internally via `openHostPath`. Web-tile guests keep their existing `guestNavigationAction` policy untouched.

## Affected Memory

- `run-kit/ui/top-bar`: (modify) Document the terminal-mode Copy-Link button (`LinkGlyph`, `controlClass({ variant: "icon" })`), right-cluster overflow priority, and Tab-section overflow menu row.
- `run-kit/ui/sidebar`: (modify) Document the `link` register row (short address + inline Copy button) and `Copy tab link` action row on `WindowFlyoutContent` across fine and coarse pointers.
- `run-kit/ui/status-signals`: (modify) Document the `link` register line on the row flyout card.
- `run-kit/ui/keyboard-and-palette`: (modify) Document `Tab: Copy Canonical Link`, `Tab: Copy Short Address`, and `⌘K` Paste-to-Jump (`Jump to <host> › <server> › @N`).
- `run-kit/desktop-shell`: (modify) Document `hosts:open-path`, `hosts:navigate` (cold load vs warm router push), `parseCanonicalTabUrl` / `resolveHostTabDeeplink`, and canonical tab URL deep-link interception in `setWindowOpenHandler` / `will-navigate`.

## Impact

- **Frontend**:
  - New: `app/frontend/src/lib/tab-ref.ts`, `app/frontend/src/lib/tab-ref.test.ts`, `app/frontend/src/lib/palette/tab-link.ts`, `app/frontend/src/lib/palette/tab-link.test.ts`, `app/frontend/src/hooks/use-tab-link-context.ts`
  - Modified: `app/frontend/src/lib/shell.ts`, `app/frontend/src/lib/shell.test.ts`, `app/frontend/src/components/top-bar-icons.tsx`, `app/frontend/src/components/top-bar.tsx`, `app/frontend/src/components/top-bar.test.tsx`, `app/frontend/src/components/sidebar/row-flyout-card.tsx`, `app/frontend/src/components/sidebar/row-flyout-card.test.tsx`, `app/frontend/src/components/sidebar/window-row.tsx`, `app/frontend/src/components/command-palette.tsx`, `app/frontend/src/components/command-palette.test.tsx`, `app/frontend/src/app.tsx`
- **Desktop Shell**:
  - Modified: `app/desktop/src/window-open.ts`, `app/desktop/src/window-open.test.ts`, `app/desktop/src/preload.ts`, `app/desktop/src/main.ts`
- **E2E & PR Evidence** (Constitution § Test Intent Comments & § PR Evidence):
  - Web Playwright e2e spec (`app/frontend/tests/e2e/`) with Proves/Steps JSDoc comments covering top-bar copy, flyout copy (desktop + mobile rail), and `⌘K` copy + paste-to-jump.
  - Electron e2e spec (`app/desktop/tests/e2e/`) covering `hosts:open-path` warm/cold host switch + navigation and deep-link click interception (registered origin routes in-shell; unregistered origin does not).
  - `just demo` PR-evidence specs: **both** web recording (`app/frontend/tests/demo/`, desktop + mobile) AND shell recording (`app/desktop/tests/demo/`), required because the diff touches `app/desktop/src/` and the `runkitShell` bridge.

## Open Questions

None — all plan decisions are bound and the two T3 intake items (top-bar cluster placement and keyboard chord collision avoidance) have clear proposed defaults recorded in Assumptions below.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Emit `<canonicalUrl>/{server}/{N}` (falling back to `window.location.origin` when `canonicalUrl` is empty) and mirror Go `internal/tabaddr`'s `ParseRef` grammar in `app/frontend/src/lib/tab-ref.ts` | Bound by Plan § Decisions (`26-12-14-canonical-tab-identity.md`) and T1's shipped `internal/tabaddr/ref.go` | S:95 R:90 A:95 D:95 |
| 2 | Certain | Surface Copy-Link in the terminal-mode top bar using `controlClass({ variant: "icon" })` (`TOP_BAR_BUTTON*` fixed sizing) and the existing `computeFit` overflow ladder alongside Flyout, Palette, and Mobile | Bound by Plan § Decisions and `context.md` § Mobile Responsive Design | S:95 R:90 A:95 D:95 |
| 3 | Certain | Derive live `canonicalUrl` with `event: tailscale` taking precedence over `/api/health` (live non-empty `tailscaleSignal.canonicalUrl` when `tailscaleSignal !== null`, else `healthCanonicalUrl`) | Matches existing `CanonicalUrlReporter` and `useGlobalPaletteActions` so stale health URLs clear immediately when Tailscale turns off | S:90 R:95 A:95 D:95 |
| 4 | Certain | Collect both web (`desktop` + `mobile`) and desktop shell (`app/desktop/tests/demo/`) PR-evidence recordings via `just demo` | Required by Constitution § PR Evidence whenever a diff touches `app/desktop/src/` and `runkitShell` | S:95 R:95 A:100 D:95 |
| 5 | Confident | Place the top-bar Copy-Link button in the right cluster immediately before `update-chip` / `refresh` (folding into the overflow menu's **Tab** section on narrow widths) | Matches Plan § T3 Settle-at-intake #1 proposed default; keeps button visible at standard desktop widths while preserving L3 Refresh/Settings priority | S:75 R:85 A:75 D:65 |
| 6 | Confident | Register `Tab: Copy Canonical Link` and `Tab: Copy Short Address` in `⌘K` without binding a default keyboard chord | Matches Plan § T3 Settle-at-intake #2 proposed default; avoids colliding with terminal copy chords (`⌘⇧C` / `Ctrl+Shift+C`) | S:70 R:85 A:80 D:65 |
| 7 | Confident | Surface both the `link` register row (short address + inline Copy button) and the `Copy tab link` `CardActionRow` inside the unified `WindowFlyoutContent` card rather than inventing a separate right-click context menu or second mobile sheet | Verified from `window-row.tsx` and `row-flyout-card.tsx`: `WindowFlyoutContent` is HexoKit's sole row card for fine-pointer hover, keyboard focus, and coarse-pointer mobile rail tap/scrub | S:65 R:80 A:85 D:65 |
| 8 | Confident | Intercept canonical tab URLs on host views (`setWindowOpenHandler`, `will-navigate`, `will-redirect`) and route warm views via `hosts:navigate` (cold/failed via `loadURL`), while preserving popout host pinning (routing cross-host clicks from a popout to a main window) and keeping web-tile guests and unregistered origins unchanged | Follows R8's `hosts:configure` / `hosts:open-settings` warm-vs-cold seam and `desktop-shell.md` popout/guest containment invariants | S:75 R:80 A:85 D:70 |

8 assumptions (4 certain, 4 confident, 0 tentative, 0 unresolved).
