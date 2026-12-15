---
description: "Component conventions and shared Dialog sizes including the What's new reader, the folder-first New sheet, the URL-addressable Settings stage overlay, storage scopes, live zoom and focus arrival, the gig-backed Agents preset editor, unknown-role repair and model refresh, the sidebar preset chooser, marker pad, GUI confirms, overlay-presence registration, toasts, clipboard, and optimistic window state."
type: memory
---
# HexoKit UI — Dialogs & Client State

## Component Conventions

- **All components are client-side** — pure React SPA, no Server Components. Data fetched via typed API client (`app/frontend/src/api/client.ts`) and SSE context
- **No loading spinners** — SSE keeps data fresh, the view renders with whatever data is available
- **Data fetching via context** — `SessionProvider` at layout level owns the `EventSource` connection and provides session data via `useSessions()` hook
- **SSE via `useSessions` hook** — thin wrapper over `SessionProvider` context. Single `EventSource` at layout level. SSE handler diffs incoming `e.data` JSON string against a `useRef<string>` before parsing — if identical, skips `setSessions()` entirely (eliminates ~90% of redundant re-renders). When data has changed, `setSessions()` is wrapped in `startTransition()` to keep user input responsive. Auto-reconnects via `EventSource` built-in. Server-side SSE uses a module-level goroutine hub that deduplicates polling across browser tabs
- **ChromeProvider context** (`app/frontend/src/contexts/chrome-context.tsx`) — split into state/dispatch contexts. Three hooks: `useChromeState()` (state only), `useChromeDispatch()` (dispatch only), `useChrome()` (convenience alias for both). Components that only read state (e.g., `AppShell`) use `useChromeState()` to avoid subscribing to dispatch identity changes. Manages current session:window selection, sidebar open/collapsed state, drawer state (mobile), `isConnected`, `fixedWidth`, and `terminalFontSize` (the effective global terminal font preference — see § Terminal Font Size). Chrome derives content from the selection — no slot injection
- **SessionProvider context** (`app/frontend/src/contexts/session-context.tsx`) — layout-level provider owning the single state socket. Session data consumed via `useSessions()` hook; embedded Tailscale status (`event: tailscale`) is narrowed via `narrowTailscaleSignal` (`lib/tailscale-signal.ts`) with raw-JSON-string deduplication into a dedicated `TailscaleContext` (`useTailscale(): TailscaleSignal | null`, returning `null` outside the provider; `StandaloneSessionContextProvider` accepts an optional `tailscale` prop); host-list mutations (`event: hosts`) increment `HostsGenContext` (`useHostsGen(): number`, defaulting to `0` outside the provider; `StandaloneSessionContextProvider` accepts an optional `hostsGen` prop). `InstanceNameProvider` (`contexts/instance-name-context.tsx`) also exposes optional health-derived `canonicalUrl` (`useHealthCanonicalUrl()`). Inside Desktop Shell (`isShell()`), `ShellCanonicalUrlReporter` (`components/desktop-shell/canonical-url-reporter.tsx`, mounted in `app.tsx` beside `ShellAccentReporter` and `ShellNameplateReporter`) mirrors live `canonicalUrl` (`useTailscale()?.canonicalUrl`, falling back to `useHealthCanonicalUrl() ?? ""`) to the shell via `setShellCanonicalUrl` on initial resolve and every change (including clearing to `""`), ref-guarded against duplicates. Connection status forwarded to ChromeProvider internally. (261213-sniw-desktop-hosts-yaml-canonical-url, 261215-f1q3-link-new-host-command)
- **Shared `Dialog` component** (`app/frontend/src/components/dialog.tsx`) — reusable modal for surfaces such as create, kill, session rename and spawn, with a title, backdrop, close control and optional `size`. See § Dialog width variant.
- **Dialog control conventions** — every dialog button composes the Control primitive's `wide` variant via `controlClass` (28px fine / 40px coarse floors — the `--ctl-h-bar`/`--ctl-h-bar-coarse` lockstep) and every dialog text input carries `INPUT_COARSE` (40px coarse min-height; fine sizes unchanged) plus `INPUT_FOCUS` (the one live-input focus treatment, `outline-none focus:border-accent-green`) from `components/controls.ts` ([visual-design](/hexokit/ui/visual-design.md) § Global Control-State Rules → Dialog and input constants). Destructive confirms compose the primitive's `confirm` variant pair — the neutral arm (cancel/safe) / the `danger` arm (the destructive arm on the `signal-red` token) — consumed by the sidebar kill dialog (`sidebar/kill-dialog.tsx`), the board kill trio (`board/board-page.tsx` — "Unpin instead"/"Cancel" neutral, "Kill" danger), and the server dialogs (`server-dialogs.tsx` — kill, force-kill, adopt); call sites add only layout (`flex-1`/`w-full`). Dialog/panel button disabled states follow the primitive's unified `disabled` recipe (`opacity-40` + `cursor-not-allowed` + hover neutralized back to the rest arm). `window-note-prompt.tsx`'s submit disables only while a submit is in flight — an empty submit is a valid note-clear, so emptiness never disables (unlike its `session-name-prompt.tsx` twin, whose collision/empty guards block submit). (260906-3i9e)

### Dialog width variant (`size` on `components/dialog.tsx`)

`Dialog` accepts `size?: "sm" | "sheet" | "wide-sheet"`. The default `sm` is a centered card capped at `max-w-sm`, with a viewport-bounded scrolling panel and padded backdrop. From the `sm` breakpoint up, the New sheet uses `sheet` with a 520 px cap and the What's new reader uses `wide-sheet` with a 720 px cap. Below `sm`, both sheet sizes use a full-width bottom sheet with square bottom corners and panel scrolling. [Announcement reader](/hexokit/announcements.md#preview-and-reader)

### Clipboard Utility

`app/frontend/src/lib/clipboard.ts` — shared `copyToClipboard(text: string): Promise<boolean>` function. Primary path uses `navigator.clipboard.writeText()`; fallback uses `document.execCommand('copy')` for non-secure contexts (HTTP). All callers (terminal copy, Pane panel row copy, status-bar copy segments, the `Copy:` palette entries) import from this module (§ Steady-state version surfaces for the boolean success signal). The keyed click-to-copy interaction on register surfaces — selection guard, clipboard call, one 1s `copied ✓` feedback slot per surface — lives once in `hooks/use-copy-feedback.ts` (`useCopyFeedback`), consumed by the Pane panel rows and the status-bar segments/menu rows ([status-signals](/hexokit/ui/status-signals.md) § Status Bar). (3m72)

CWD display (the Pane panel's `cwd` row) renders the active pane's `cwd` (falls back to `worktreePath`) basename-first over two spans (`status-panel.tsx`):
- Home substitution only: `abbreviateHomePath()` maps `/home/<user>/…` → `~/…` (Linux/macOS/`/root` conventions; exact home dir → `~`). No tail truncation — the old `shortenPath()` `…/<second-to-last>/<last>` rule is gone.
- Basename-first split: the abbreviated path splits at its last `/`; the basename span holds `shrink-0` (never clips) while the parent span yields (head-truncates via `dir="rtl"` + `<bdi dir="ltr">`). A root-level or single-segment path renders whole as the basename with no parent span.
- The row's `title` attribute and copy value always carry the original unmodified `activePaneCwd` — hover or copy for the full path. A deleted-on-disk cwd (`cwdMissing`) recolors both spans red and appends a ` (deleted)` tag.
- The status bar's `cwd` segment renders only the basename (`cwdFull.split("/")` last segment), full path as its copy value.

### E2E host-global filesystem state (`~/.config/hexokit/config.yaml` snapshot/restore)

`scripts/test-e2e.sh` isolates the **tmux server** (a per-worktree derived socket family, `rk-test-e2e-<token>-*`), the **ports** (a derived per-worktree triple in the 21000–21299 rig block), and **`$XDG_STATE_HOME`** (a per-run temp dir), but NOT `$HOME` — so any e2e that exercises a feature persisting under `$HOME` (settings, VAPID keys, push subscriptions) POSTs against the **developer's REAL host file**. `board-list-reorder.spec.ts` therefore snapshots the developer's `~/.config/hexokit/config.yaml` and restores it around the suite so a curated board order (or any other setting) is never clobbered by test residue:

- **`beforeAll`** raw-byte-reads `config.yaml` (`readFileSync(path, "utf8")`). Absent detection is **ENOENT-only**: a `code === "ENOENT"` read error means "no file to restore" (afterAll then deletes any residue); ANY other read error (EACCES/EIO — the file EXISTS but couldn't be snapshotted) is **rethrown**, so afterAll never `rmSync`-deletes real settings on a failed snapshot.
- **`afterAll`** (always runs, even on test failure) restores VERBATIM: write the original bytes back if the file existed, else `rmSync({ force: true })` to delete residue — a byte-identical round-trip. Teardown errors are swallowed so they never mask a test failure.

This is the general pattern for **any** host-global filesystem state an e2e touches: explicit save/restore in the spec, because the harness scopes tmux, ports, and `$XDG_STATE_HOME` but not `$HOME`. The spec file's header intent comment documents the save/restore (per the constitution's Test Intent Comments rule).

## Session Name Prompt

`app/frontend/src/components/session-name-prompt.tsx` — the save-as-style prompt behind the `Group: Create` palette action and the `create-session` chord (which resolves through the same palette body): a single name input on the shared `Dialog` shell (`size="sm"`), pre-filled with the auto-derived session name and select-all'd so Enter accepts the default and typing replaces it. Live `toSafeSessionName` conversion, `finalizeSafeName` at submit, inline collision hint blocking submit, empty-submit no-op; Escape/backdrop close via the shell's focus trap. It is the one session-creation surface with a name field — path picking is the New sheet's job (below) — and submits through the existing `executeCreateSessionInstant` optimistic path in `app.tsx` (its open state folds into `dialogOpenRef`). Behavior contract: [routes-and-shell](/hexokit/ui/routes-and-shell.md) § Prompted Creation. (260823-qe3n)

## New Sheet

`app/frontend/src/components/new-sheet.tsx` — the folder-first **New** sheet: one flow that creates a **Tab**, a **Group**, or a **Workspace** at a chosen folder. It replaces the window-only `Tab: Create at Folder` dialog; there is no other create-at-folder surface. It mounts only while open (state resets on close) on the shared `Dialog` shell with `size="sheet"` (§ Dialog width variant), is lazy + `Suspense`-wrapped, and is **presentational**: it takes `initialLevel`, `availableLevels`, `server`, `group`, `sessions`, `workspaceNames`, `contextFolder`/`contextBranch`/`contextMeta`, and reports `onSubmit({level, folder, name})`; the host owns the create actions. Pure logic (level order/labels, `cycleLevel`, `buildFolderSections`, `isListMatch`, `deriveSheetName`, `previewFor`, `countTabsByFolder`, `resolveContextTarget`) lives in `lib/new-sheet.ts`.

**Opener seam and host.** `contexts/new-sheet-context.tsx` (`NewSheetProvider`, mounted in `AppLayout` like `server-dialogs-context`) exposes referentially stable `openNewSheet({level, server?, group?})` / `closeNewSheet` plus `newSheetRequest` / `newSheetOpen`. The level always comes from the opener (no per-opener memory); the optional `server`/`group` pin the target when the caller knows it. The ONE mount is `NewSheetHost` (`components/new-sheet-host.tsx`, rendered in `AppLayout`): it resolves the target workspace, group, and context window from `SessionContext` plus the route (`useRouteWindowId`, the shared route-window reader) with `resolveContextTarget` — precedence: the request's `group` (its active tab) → the tab being viewed → the tab last viewed in this workspace (`readLastWindow`) → the first group's active tab. The target is **snapshotted per request** (a ref keyed by the request object) so SSE ticks never move the field's prefill. `availableLevels` drops levels with no target: Tab needs a resolved group, Group needs a workspace, Workspace is always available — on the host page (no workspace) the sheet falls back to Workspace level. `newSheetOpen` folds into AppShell's modal-gating predicate.

**Layout, top to bottom**:
1. **Level switch** — `Control variant="segment"` buttons (`aria-pressed`) `Tab` · `Group` · `Workspace`, unavailable levels disabled. Tab and Group buttons carry the platform's effective chord keycap via `chordHintFor` (`create-window`, `create-session`; none when unbound, e.g. Group on mac); Workspace has none. Switching level clears any name override.
2. **Folder field** — `role="combobox"` input prefilled with the context folder (`~`-abbreviated), focused with its text selected; empty on the host page. `aria-expanded` tracks whether a list is showing and `aria-activedescendant` the selected row.
3. **Folder list** (`role="listbox"`, grouped, uppercase section headers) — **Current** (the context folder, branch chip, meta `active tab` only when the folder is really an active tab's, else `last tab` / `first group`), **Worktrees · <repo>** (from `GET /api/worktrees` — [api-and-sockets](/hexokit/api-and-sockets.md) — branch chip, `detached` for an empty branch, `N tabs open`), **Open elsewhere** (`tabFolders(sessions)` — every tab folder across the workspace's groups, `projectRoots` widened past each group's first tab — minus rows already listed). A folder repeated across sources lists once, in the first section that has it. A non-repo context folder simply omits the Worktrees section. When the field holds text that is not an exact list match (`isListMatch`), the list is replaced by debounced `getDirectories` autocomplete rows (`useDirectorySuggestions`); after an autocomplete pick the empty state reads `Enter creates at this folder` instead of `No matching folders`.
4. **Preview** (`role="status"`, `bg-inset` box) — exactly what Create will do, with a mini tree marking new nodes green: `New tab in <ws> › <group> at <folder>` / `New group <name> in <ws>, first tab at <folder>` / `New workspace <name> (tmux -L <name>), first group and tab at <folder>`. A blank folder reads `the default folder`.
5. **Name override** (Group and Workspace only; Tab stays unnamed so tmux auto-names it to the folder basename) — a name input prefilled with the derived name and select-all'd, with the live per-kind transform (`toSafeSessionName` / `toSafeServerName`) and `finalizeSafeName` at submit.
6. **Footer** — hints `⇥ level` · `↑↓ folder` (desktop), a **`Name it…`** button (Group/Workspace, hidden while the override is open; visible on mobile, with the platform chord keycap `formatCombo({code:"Enter", tier:"cmd"})` on desktop) that calls the same `openNameOverride` as the chord, so pointer/touch users can name a workspace, and the primary `Create tab|group|workspace ↵`.

**Names.** The derived name is `deriveNameFromPath(folder)` through the level's transform and `uniqueName` (`-2`…`-10`, then `-11`; `lib/names.ts`) against live names — the workspace's groups for Group, `ctx.servers` for Workspace — so the preview always shows a creatable name; the same `deriveSheetName` backs the instant `create-session` paths' derivation (§ [routes-and-shell](/hexokit/ui/routes-and-shell.md) § Instant Creation). A collision can only come from a **typed override**: an already-live name disables Create and shows `A <level> named <name> already exists` (the backend answers `409` for workspaces). Workspace names additionally pass `isValidServerName` (`SERVER_NAME_PATTERN`, `lib/names.ts`), the one rule shared with `CreateWorkspaceDialog`.

**Keyboard map** (focus in the folder field): `Enter` creates with the field's folder and the derived/overridden name — unless an autocomplete row is highlighted, in which case it fills the field without creating; `↑/↓` walk the list (a list row sets the field; an autocomplete row only highlights, resetting when results change, not on keystroke); `Tab`/`Shift+Tab` cycle the available levels (`cycleLevel`, wrapping); `⌘↵`/`Ctrl+↵` opens the name override; `Esc` closes via the shell. Enter in the name input submits.

**Create actions** (run by `NewSheetHost.handleSubmit`; the sheet closes on submit): Tab → `useCreateTab()(server, group, folder)` (no name; optimistic ghost labelled `rawBasename(cwd)`); Group → `useCreateGroup().createGroup(server, name, folder)`; Workspace → `useCreateWorkspace()(name, folder)` (§ New Sheet → Shared create hooks). A group submit refused by the in-flight guard keeps the sheet open (no toast — the in-flight create is visible in the sidebar) rather than closing silently.

**Shared create hooks** (`hooks/use-create-group.ts`, `use-create-tab.ts`, `use-create-workspace.ts`) own each level's optimistic lifecycle once, for every opener — the sheet, the instant sidebar/tile/palette creates (`executeCreateSessionInstant` and the ghost-window path in `app.tsx`), the named prompt, and the board sidebar's group create:
- `useCreateGroup()` → `{createGroup(server, name, cwd) => boolean, isCreatingGroup()}`: add a ghost group, `createSession(server, name, cwd)`, drop the ghost and toast on failure; a success leaves the ghost for the SSE payload to reconcile. **One create is in flight at a time** — `createGroup` returns `false` and does nothing while a previous one is unsettled, so a second submit can never strand a ghost.
- `useCreateTab()` → `(server, group, cwd) => void`: ghost tab labelled `rawBasename(cwd)`, `createWindow(server, group, undefined, cwd)`, rollback + toast on failure. Each call owns its own ghost, so rapid creates never strand one. The board route's tab create stays a plain unghosted `createWindow` (it never had a ghost).
- `useCreateWorkspace()` → `(name, cwd) => void`: ghost server, `createServer(name, cwd)`, `markServerPending(name)` (the route guard shows the waiting state, not "Workspace not found"), navigate to `/$server`; `refreshServers()` on settle and a cleared pending marker on rollback survive the opener closing. `ServerDialogs` and the host page's create reach the same lifecycle (the host page still carries its own local-ghost copy).
All return stable functions.

**Shared folder pieces** (`components/folder-path-input.tsx`): `useDirectorySuggestions()` — the debounced (~300 ms) `getDirectories` state `{suggestions, loading, request, clear}` shared by `FolderPathInput` and the sheet; `tabFolders(sessions)`; `projectRoots(sessions)`; and `FolderPathInput`, a controlled combobox (`value`, `onChange`, optional `onSubmit` on Enter with no highlighted option, `quickPicks`, `ariaLabel`) that the New workspace dialog (§ New Workspace Dialog) mounts. Its highlight index resets when the suggestion results change (not on keystroke). Hidden directories (`.`-prefixed) are excluded server-side. An empty folder is allowed — `cwd` is omitted and the backend picks its default.

## New Workspace Dialog

`app/frontend/src/components/create-workspace-dialog.tsx` — the "New workspace" dialog, mounted ONLY by the host page (`host-overview-page.tsx`, § [routes-and-shell](/hexokit/ui/routes-and-shell.md)). Every in-app workspace-create door — the New split button's `Workspace…` row and host `+ Workspace`, the palette's `Workspace: Create` — opens the New sheet at Workspace level instead (§ New Sheet); there is no layout-mounted create-workspace dialog and no `openCreateServer` trigger. The host page keeps its own local-ghost lifecycle; the dialog only collects `(name, cwd)` and calls `onSubmit(finalizedName, trimmedFolder | undefined)`. Props: `initialFolder?`, `existingNames` (the live server names from `ctx.servers`), `quickPicks`, `onSubmit`, `onClose`. It mounts only while open, so state resets on close.

- **Name** — `toSafeServerName` live transform, validated against `/^[a-zA-Z0-9_-]+$/` after `finalizeSafeName`.
- **Folder (optional)** — the shared `FolderPathInput` (§ New Sheet → Shared folder pieces) below the name; a blank folder submits without `cwd`, and the backend births the legacy `"0"` group at `$HOME`.
- **Name follows the folder until edited** — while the name field is untouched, choosing or typing a folder sets the name to `toSafeServerName(deriveNameFromPath(folder))`. The first keystroke in the name field marks it touched and the folder stops driving it until the dialog is reopened.
- **Already-exists guard** — when the finalized name matches an entry in `existingNames`, Create is disabled and the helper text becomes the red hint `A workspace named <name> already exists`. This matters because the folder-derived prefill makes the current workspace's own name the default; the backend returns `409` for the same case.
- **Prefill** — none on the host page: it has no active tab, so the dialog opens with an empty folder; quick-picks are `projectRoots` over every workspace's groups (`ctx.sessionsByServer`).

## Spawn-Agent Dialog

`app/frontend/src/components/spawn-agent-dialog.tsx` — a compact `Dialog` (the shared dialog styling: `text-xs` field labels, disabled-submit styling) surfacing `xk riff` as a one-action web spawn. It is the frontend of the web-UI agent-spawn flow; the backend is `POST /api/riff` (see [api-and-sockets](/hexokit/api-and-sockets.md) § API Layer and the engine in [rk-riff](/hexokit/xk-riff.md)). **Title** carries the target session: `Spawn agent in {session}` (substring-compatible with the e2e's `getByRole("dialog", { name: "Spawn agent" })`, which does case-insensitive substring matching).

**Fields — in order Task → Riff preset → Where → Worktree → Agent Role → Agent preset**:

1. **Task** — free text, optional, autofocused; empty spawns a blank agent session.
2. **Riff preset** — labelled `Riff preset (optional):` (`aria-label="Riff preset"`), a dropdown fetched on open (see preflight below), populated against any live backend (the response always carries the `riff_presets` built-ins — `discuss`/`incognito`/`blank`); the `riffPresets.length > 0` guard covers only the preflight-failed path. The selection is sent as `riffPreset` (body `riff_preset`). Each option renders `name — layout (N panes)`; riff presets are skill-only, so the backend reports `layout: ""` / `paneCount: 1` on every row (both rendered as optional decoration).
3. **Where** — a `role="radiogroup"` with two options: **new worktree** (default, `where="worktree"`) and **this checkout** (`where="checkout"`, roots the window in the existing checkout — no worktree created). State is the typed `RiffWhere = "worktree" | "checkout"` union (no `as` casts).
4. **Worktree** — a text input, blank by default, placeholder `auto-named (e.g. swift-fox)`; **hidden when `where === "checkout"`** (it has no meaning there). Converts **live** via `toSafeWorktreeName` as the user types (§ Live Safe-Name Conversion) — spaces → `_`, `/` → `_`, a leading `-` dropped (matching `ValidateWorktreeName`), hyphens kept. Blank = wt auto-names; a typed name rides `worktreeName` through to `wt create --name`. No pre-filled suggestion; the placeholder is the honest fallback (§ Design Decisions → The worktree field carries no pre-filled name).
5. **Agent Role** — a native select (`aria-label="Agent role"`, label `Agent Role:`) populated from the preflight's `roles` — the role names `gig role ls` lists, shipped roles first, offered for any repo (fab project or not) — defaulting to the `DEFAULT_ROLE = "session"` constant. It displays role **names only**. The field renders **only when `roles.length > 0`**: with gig missing the backend returns `roles: []` (see [api-and-sockets](/hexokit/api-and-sockets.md) § API Layer `/api/riff/presets`), so an empty list HIDES the field entirely — no label, no hint text, no disabled control. When hidden, `role` is omitted from the spawn body (see § Defaults). The pick resolves the spawned agent's launcher through `gig who <role>` ([rk-riff](/hexokit/xk-riff.md) § Launcher Resolution).
6. **Agent preset** — a native select next to the role (`aria-label="Agent preset"`, label `Agent preset:`) choosing the gig preset the spawned agent resolves under ([rk-riff](/hexokit/xk-riff.md) § Agent Presets). The first option is **inherit** (value `""`), labelled `Group default: <name>` / `Workspace default: <name>` from the preflight's `agentPresetInherited` (`inheritLabel`), else `Default (machine setting)`; then one option per preset from `agentPresets` (`name — description`); then `none — no preset, even the machine default` (`NO_AGENT_PRESET`, the reserved value from `lib/agent-presets.ts`, shared with the cards and palette). **Hidden when `agentPresets` is absent** (the backend omits it when gig is missing or cannot list). The list is gig's `gig preset ls` (`name — description`), and an explicit pick is recorded on the new tab (`@rk_win_agent_preset`) while inherit records nothing. Inherit is the default and sends nothing: `agentPreset` rides the spawn only when the selection is not inherit (`agentPresets && agentPreset ? agentPreset : undefined`), leaving the group → workspace ladder to the backend. The dialog never reads the current tab's own preset: a tab's pick is a one-off for that tab, so inherit stays the default for every new tab. The preflight's repo-scoped list is also remembered per `server/session` (`rememberRepoAgentPresets`) so the session card can judge its stored preset against the same list ([sidebar](/hexokit/ui/sidebar.md) § Row-hover register flyout card).

**Enter submits from any field** (`handleKeyDown` wired on all inputs incl. the radios and both selects). **Preflight fetch** (`getRiffPresets(server, session)`) is **best-effort**, with two branches: (gsmu)

- **Success** — sets `riffPresets` and mirrors the response `roles` **verbatim** (`setRoles(data.roles)`). With gig installed the list is populated (field shown); without it the list is `[]` (field hidden). This verbatim mirror is what makes the frontend gate follow the backend gate.
- **Failure** (e.g. non-repo cwd, network error) — leaves the Riff preset dropdown hidden and **keeps the Agent Role dropdown at the `[DEFAULT_ROLE]` fallback (field SHOWN)** and hides the Agent preset field (`agentPresets`/`agentPresetInherited` reset to undefined). On a rejected fetch whether gig is installed is UNKNOWN, so the conservative status quo is to show the default role rather than hide it — still allowing a task-only spawn.

A `cancelled` ref guards the async setState; a `mountedRef` guards the submit path against a stale setState after the dialog closes.

**Defaults omit unset fields**: `spawnRiff` omits each field when unset/default — `where` when `"worktree"`, `worktreeName` when blank (and always in checkout mode — the client drops it since the backend rejects the pairing), `role` when `"session"` (the backend's own default) and `agentPreset` unless explicitly picked — so leaving the fields untouched sends a two-field body. The submit also drops `role` entirely when the Agent Role field is hidden (`role: roles.length > 0 ? role : undefined`): a machine without gig never sends an inert role, matching the gate. The `roles` array is a submit dependency of the `handleSubmit` `useCallback`.

**Submit → in-flight → outcome**: on submit it sets a `busy` flag (disables all fields + the button, guarding double-submit) and shows an **indeterminate** busy pipeline label — `LogoSpinner` + "Spawning: worktree → window → agent…" — with **no per-step progression**, because the synchronous endpoint emits no per-step events. On success it closes and calls `onSpawned(windowId)` (wired to `app.tsx`'s `navigateToWindow`, inheriting the window-switch slide transition). **Falsy-windowId guard**: the backend `windowId` is best-effort (`""` when its `display-message` window-id resolve fails), so the dialog only navigates when `res.windowId` is truthy — otherwise it closes without navigating and lets the SSE stream surface the new sidebar row (navigating with an empty id would land on a junk `/$server/@` URL). A `400`/`500` renders its message in-dialog (`text-signal-red`; nothing was created on a `400`) and keeps the dialog open for correction.

**Entry points — THREE** (the first two are terminal-route only, the third is the sidebar). The two terminal-route entries (the palette action and the split menu row, one body) open the dialog for the CURRENT window's session; the sidebar entry targets ANY listed session on ANY server (cross-server spawn): (gsmu)

1. **Cmd+K `Agent: Spawn`** — a `PaletteAction` in `app.tsx`'s `agentSpawnActions` block (folded into `paletteActions`), gated on `sessionName` (mirrors `Tab: Create`). Passes the CURRENT `{server, sessionName}` (`onSelect: () => handleOpenSpawnAgent(server, sessionName)`; `server` added to the memo deps). Constitution V palette parity; the shortcut/registration is documented at the registration site per `code-review.md` ("New keyboard shortcuts must be documented in the command palette registration").
2. **New split button `Agent tab…`** — a row of the `+ New` caret menu ([top-bar](/hexokit/ui/top-bar.md) § New split button) that invokes the same `agent-spawn` palette action by id, so it passes the CURRENT `{server, sessionName}`; the row is omitted where the action is not registered (off-terminal routes, the board).
3. **Sidebar session-card `Spawn agent…` row (gsmu)** — an action row on the session row's flyout card (§ Row-hover register flyout card), rendered only when the optional `onSpawnAgent?: (server, session) => void` handler is wired. It passes the ROW's explicit `{server, session}`, so it works from any route the sidebar is mounted on (Host / Workspace / Terminal — NOT the board-route sidebar, which passes no handler) and targets any server → **cross-server spawn**. Wired `app.tsx` → `<Sidebar onSpawnAgent={handleOpenSpawnAgent} />`.

All three entry points call `AppShell`'s `handleOpenSpawnAgent(server, session)`, which sets the explicit target state `spawnAgentTarget: {server, session} | null`. The dialog renders iff `spawnAgentTarget != null` and is lazy-imported + `Suspense`-wrapped (like `NewSheet`), receiving `server={spawnAgentTarget.server}` and `session={spawnAgentTarget.session}` (an explicit target, not the current server from `useSessionContext`). `spawnAgentTarget != null` is folded into `dialogOpenRef` so the active-window effect treats it like every other open dialog. (gsmu)

**Cross-server nav on success** (gsmu): `onSpawned(windowId)` branches on whether the target IS the current route server. Same-server → reuse `navigateToWindow` (inherits the window-switch slide transition). Cross-server → `navigate({ to: "/$server/$window", params: { server: target, window: windowId } })` (+ close the mobile sidebar), mirroring `handleSidebarSelectWindow`. The falsy-`windowId` guard is preserved on both branches. The branch itself lives in the **shared `navigateToSpawnedWindow(srv, windowId)`** helper in `app.tsx`, which the row-flyout fork also calls (§ Row-hover register flyout card → Fork navigation on success) — one routing rule for every riff-shaped result, so the two call sites cannot drift.

## Server Kill Dialog

The single kill-server + adopt-server implementation (`app/frontend/src/components/server-dialogs.tsx`, mounted once in `AppLayout` via `server-dialogs-context`) forks the kill confirm on the target's `protected` payload flag — read from the already-fetched `ctx.servers` list (`?? false`, no new fetch; the flag derives from the `@rk_protected` tmux server option, see [tmux-sessions](/hexokit/tmux-sessions.md)). Kills are reachable from the palette's server actions ([keyboard-and-palette](/hexokit/ui/keyboard-and-palette.md)) and the server-tile surfaces. Both forks navigate away when the killed server is the current one. (260824-xaw2-protected-server-class)

- **Non-protected target** — the plain two-button confirm ("Kill workspace <name> and all its groups? This cannot be undone."), zero drift from the shared confirm path (the `confirm` variant's neutral/`danger` arms — § Component Conventions → Dialog control conventions).
- **Protected target** (`ProtectedKillDialog`, title "Kill protected workspace?") — three behaviors:
  - **Typed-name force unlock** — an auto-focused text input (`placeholder="Type <name> to unlock force kill"`, `aria-label="Type the workspace name to unlock force kill"`); the destructive **Force kill** button stays disabled until the typed value EXACTLY equals the server name, Enter submits only on match, Escape cancels via the Dialog's focus trap. Keyboard-first per Constitution V.
  - **Blast-radius copy** — red (`text-signal-red`) copy derived live from client-held session data (`ctx.sessionsByServer`, no endpoint): for `rk-daemon`, "kills the dashboard, N running job(s), code-server" composed from the `rk-jobs` active-window count and `rk-code-server` presence (each fragment omitted when zero/absent); for other protected servers, "kills N group(s), M tab(s)".
  - **Daemon Restart primary** — for `rk-daemon` only, a "Restart HexoKit" primary button wired to `ctx.restartNow()` (the SessionContext restart path → `POST /api/restart`, failure toasts); non-daemon protected targets get no Restart primary — Cancel is the safe default. The overflow menu's `Restart HexoKit…` row reaches the same restart through its own confirm (§ Restart Confirm Dialog).
- **Force kill path** — Force kill calls `killServer(name, true)`; the client's `force` arg rides `POST /api/servers/kill` as `{name, force}`, and the killServer optimistic action passes it through (`useOptimisticAction<[string, boolean]>`). Without `force` the backend refuses protected targets with `409 {"error", "protected": true}` — see [api-and-sockets](/hexokit/api-and-sockets.md) § API Layer.

## Restart Confirm Dialog

`RestartDialog` (`components/restart-dialog.tsx`) is the confirm behind the overflow menu's `Restart HexoKit…` row ([top-bar](/hexokit/ui/top-bar.md)). It is mounted by `TopBar` (not by the menu row, which unmounts as the menu closes) on the shared `Dialog` primitive: title `Restart HexoKit?`, body `The daemon restarts with a fresh environment from your login shell. Open terminals and the dashboard reconnect in a few seconds; agents in tmux keep running.`, a `confirm` Cancel and a `wide` primary `Restart`. Confirm closes the dialog, calls `restartNow()` from `useUpdateNotification()` (`POST /api/restart`), then `consumeUpdateWatchTarget(result, navigate, addToast)` — the same watch toast the palette's `HexoKit: Restart` action raises; a rejection toasts `err.message`, else `Restart failed`. Cancel, Escape and a backdrop click close it without a request.

## Server Adopt Dialog

The same `server-dialogs.tsx` layout-mounted home carries the **adopt confirm** (`Dialog title="Adopt workspace into HexoKit?"`, opened via the `requestAdoptServer` context trigger beside `requestKillServer` — `server-dialogs-context`), the web entry for converting an external server to rk-managed ([tmux-sessions](/hexokit/tmux-sessions.md) § `@rk_srv_managed`). Reachable from the palette's external-only `Workspace: Adopt <name> into HexoKit` entries ([keyboard-and-palette](/hexokit/ui/keyboard-and-palette.md)). The copy states the semi-irreversibility plainly — HexoKit's tmux config is applied now, and the user's own config returns only on server restart — under **neutral** (not danger-red) styling: adopt is a config mutation, not a destruction, so it forks nothing off the kill dialog's danger idiom and carries no optimistic killed-mark analog. Confirm calls `adoptServer(name)` (`POST /api/servers/adopt`) then `ctx.refreshServers()` — the backend wakes the SSE hub on success, so the repaint rides the stream and the refresh is belt-and-braces; failures toast. (260826-lv87-external-server-provenance-adopt)

## GUI Off-Confirm Dialog

`app/frontend/src/components/gui-off-dialog.tsx` — the GUI off-confirm (spec `docs/specs/gui.md` § The switch), the `server-dialogs.tsx` danger-confirm grammar on the shared confirm shell **`gui-confirm-shell.tsx`** (`useGuiStatusOnOpen` — the one-shot status fetch — plus `GuiConfirmShell`, the body/buttons layout over the shared `Dialog`; the shell is shared with the restart confirm, § GUI Restart-Confirm Dialog) (title `Turn the GUI off?`, **Cancel** / **Turn off** danger pair). ONE mount lives at `AppLayout` in `app.tsx`, shared by two open paths through the **`gui-off-context` seam** (`contexts/gui-off-context.tsx` — `open()` self-posting for the palette's `GUI: Turn off`; `request() → Promise<boolean>` verdict-deferring for the settings seam, which must `updateEntryValue` with the same write; `undefined` outside the provider ⇒ callers fall back to the direct POST). (o2sp) (pp6o)

On open the dialog fetches `GET /api/gui/host` ONCE (never polled — the stream payload carries no `apps`/`reason`/`uptime`, so the copy derives from the status document; a failed GET leaves the confirm with the generic copy, never a throw). The body is the shipped CLI confirm's copy grammar, per status shape (`guiOffBody(status)` + the exported `formatGuiUptime(seconds)` — `4h 12m` / `3m` / `12s`):

| Status shape | Copy |
|---|---|
| `apps` non-empty | `Turning the GUI off kills the rk-gui session and every app on display <display>:` + an indented `<name> ×<count>, …  (up <uptime>)` line |
| `apps` empty | `…kills the rk-gui session.` + `No apps are running on display <display>.` |
| `display` empty (never ran) | `Turning the GUI off kills the rk-gui session.` |
| `backend === "screen-sharing"` | `Turning the GUI off stops the Screen Sharing mirror; nothing on your Mac is closed.` |

Confirm POSTs exactly `{"gui.enabled": false}` (Constitution IX — the settings POST's server-side side effect kills the `rk-gui` session; the dialog never calls a kill route), flipping the stream's `enabled` within one state event so every tab's toggle disappears and open gui tiles degrade with the option untouched. A failed POST toasts and keeps the dialog open for retry.

**The settings-seam interception**: the All-settings tab's registry row renders the `gui.enabled` `BoolToggle` like every other key, but `settings-registry-seam.ts`'s `commitSetting` intercepts the OFF direction — key `gui.enabled`, value `false`, current value `true` — and routes through the injected `requestGuiOff()` seam (the dialog in verdict-deferring mode) before posting: a cancel resolves without the POST so the toggle snaps back to on; a confirm falls through to the shared `postSettings` + `updateEntryValue` write. The on direction and the `null`-unset post directly. (`SettingsDialogBody` injects the seam via `useGuiOffRequest()?.request`; `useSettingsRegistry(options?)` takes it as an optional argument so non-AppLayout mounts keep the direct behavior.)

**Per-viewer gui postures** (`lib/gui-posture.ts`, validated reads / try/catch-noop writes — the untrusted-localStorage discipline; ten keys): `rk-gui-zoom` (`"fit"` | a decimal percentage from `GUI_ZOOM_STEPS` (50/75/100/125/150/200), absent or out-of-table = `"fit"` — the canvas zoom; a one-time migration reads a legacy `rk-gui-view: "1:1"` as `100` when `rk-gui-zoom` is absent, and `writeGuiZoom` removes the legacy key), `rk-gui-pointer` (`"touch"` | `"trackpad"` — the coarse-pointer input mode; absent/invalid resolves the pointer-class default: `trackpad` on coarse, `touch` on fine), `rk-gui-lock` (`"1"` = locked, absent = unlocked — a locked viewer never drives SetDesktopSize; viewer-local by design, a second fine-pointer viewer can still resize — the loop-safe host-wide answer is the host pin `xk gui lock`, streamed as the entry's `locked` and honored by every viewer's tile, [gui](/hexokit/gui.md) § Agent verbs), `rk-gui-quality` (`"sharp"` | `"balanced"` | `"smooth"`, absent/invalid = the pointer-class default — `balanced` on fine, `smooth` on coarse — the RFB quality preset, [lenses-and-layout](/hexokit/ui/lenses-and-layout.md) § GUI Surface), `rk-gui-stats-visible` (`"1"` = shown, absent = hidden — the stats overlay's visibility, the lock's shape), `rk-gui-hidpi` (`"1"` = on, absent/other = off — the HiDPI rendering switch: the percentage-zoom host CSS size divides by `devicePixelRatio`, so a 100% zoom maps one framebuffer pixel to one device pixel; client-side rendering only, never a server-facing size), `rk-gui-keybar` (`"0"` = hidden, absent/other = shown — the key bar's visibility; the default keeps the bar rendering), `rk-gui-toolbar` (`"1"` = open, absent/other = closed — the header fold's `⚙` panel open state; an overflow panel's rest state is closed, and a persisted-open panel whose items have all unfolded renders nothing — the state goes latent, not false), `rk-gui-capture` (`"1"` = captured, absent/other = released — the keyboard-capture latch: while set, the gui chord gate hands every chord but the `gui-capture-toggle` release binding to the guest desktop, [lenses-and-layout](/hexokit/ui/lenses-and-layout.md) § GUI Surface → Chord gate), and `hexokit-gui-wm-strip-dismissed` (`"1"` = dismissed, absent = shown — the bare-WM strip's dismissal, cleared whenever the stream's `wm` turns non-empty so a later bare state shows the strip again; a `reachable` flip never clears it). For the zoom/pointer/lock/quality/stats/hidpi/keybar/toolbar/capture nine `app.tsx` owns the state, seeded from these keys (the pointer mode and the quality seeded with the coarse-pointer flag), written by the palette's destination-only rows (`GUI: Zoom …`/`GUI: 1:1`, `GUI: Pointer → …`, `GUI: Lock/Unlock resolution`, `GUI: Quality → …`, `GUI: Show/Hide stats`, `GUI: HiDPI on/off`, `GUI: Hide/Show key bar`, `GUI: Show/Hide toolbar`), by the tile's zoom chords/Ctrl+wheel/pinch, and by the header fold cluster's chips and `⚙` panel rows — the capture latch by its three equal paths (the `gui-capture-toggle` chord, the pinned header verb, and the state-labelled `GUI: Capture/Release keyboard` row) — ([keyboard-and-palette](/hexokit/ui/keyboard-and-palette.md) § The `GUI:` palette family); the tile consumes them as props (§ [lenses-and-layout](/hexokit/ui/lenses-and-layout.md) § GUI Surface). The strip-dismissal key is owned by the gui tile itself — read on mount, written by the strip's × and by the `wm`-non-empty clearing effect. (0aur) (t2lv) (lut4) (31eg)

## GUI Restart-Confirm Dialog

`app/frontend/src/components/gui-restart-dialog.tsx` — the desktop-pick restart confirm (spec `docs/specs/gui.md` § Switching desktops), built on the shared `gui-confirm-shell.tsx` shell (title `Restart the desktop now?`, **Later** confirm arm / **Restart** danger arm). ONE mount lives at `AppLayout` beside `GuiOffDialog`, behind the **`gui-restart-context` seam** (`contexts/gui-restart-context.tsx` — `request() → Promise<boolean>` resolving the verdict, the `GuiOffRequest` shape; `undefined` outside the provider ⇒ callers skip the confirm, the settings write already standing). The body copy derives from the shell's one-shot status fetch via `guiRestartBody` (`lib/gui-desktop.ts`): `Running apps will close: <name ×count, …>` with apps running; `No apps are running on display <display>.` without; `The desktop is not running — the new desktop starts on the next restart.` when unreachable; a failed GET renders the generic `Couldn't read the desktop status — restarting it closes any running apps.`. **Restart** POSTs `/api/gui/host/restart` itself (`restartGui`) — a `409`-shaped `{ok:false, disabled}` (the GUI flipped off between the check and the POST) resolves as an info toast, not an error, and a thrown error toasts and closes; the written pin stands either way. **Later** (and Escape/backdrop) resolves `false` and calls nothing further. (pp6o)

**The shared pick flow** (`hooks/use-desktop-pick.ts` — the one flow both picker doors run, the Settings `gui.wm` select and the palette's `GUI: Desktop…` sub-list): the caller's settings write first (its rejection propagates and ends the flow), then a fresh one-shot `fetchGuiStatus` decides the ending — `enabled: false` skips the confirm and toasts `Desktop set — takes effect when the GUI turns on` (a restart would 409 `gui disabled`); enabled — or a failed fetch, read as enabled/unknown so the confirm renders its generic line — opens the restart confirm above. (pp6o)

## Settings Overlay

Settings is the single registry-driven settings surface under Constitution IV. The lazy `SettingsDialog` mounts once at `AppLayout` beside the quake drawer. Its `role="dialog" aria-modal="true"` layer covers the stage while the host strip, top bar and status bar remain live. The Settings title bar holds `Close settings` and sits above the storage scope strip, tab rail and active panel. The body mounts only while open and fetches the registry on each visit. `SETTINGS_TABS` defines the rail order. (3n73)

| Tab | Topics and storage |
|-----|--------------------|
| **General** | **Daemon** holds the host's autostart status. **Behaviour** groups the host's `auto_name`, `pr_nudge`, `easter_eggs`, `telemetry.enabled`, and `announcements.whats_new` switches. **Notifications** uses app storage in a capable shell and origin-local opt-in otherwise. |
| **Appearance** | **Theme and colour** contains the host's theme and accent. **Titlebar** holds the app's strip effect, arrival motion and Glint highlight when the shell exposes strip prefs. **Zoom** groups **Terminal text** and **App zoom** (see § Zoom group). **Terminal** holds quake opacity, using the app store when supported and local storage otherwise. |
| **Agents** | **Use a preset**, **Presets** and **Dispatch** are host-marked boxes for gig and fab-kit settings. |
| **Hosts** | **Hosts in this app** (shell, `scope="app"`) / **Hosts** (browser, `scope="host"`) lists all registered hosts including **self** (`THIS HOST` badge, clickable color square opening inline `HostSwatchPopover`, `Edit` / `Edit URL`, `Switch to Host`, `Copy`, `Remove`), `+ Add host` (CLI hint + live `/api/health` probe preview), and `Link new host` (`Run on remote machine` + `Run over SSH`). **This host ({displayName})** (`scope="host"`) holds embedded Tailscale controls, cert-gated Canonical URL & MCP endpoint copy, Desktop Shell remote-host **Peers on {displayName}**, and **SSH host** (`ssh_host`) as the final row. **Connections** groups the unmarked MCP endpoint alongside the collapsible **ChatGPT connector** disclosure. |
| **Shortcuts** | Section headings group the binding rows. Rebindable shortcuts and custom macros carry local marks, tmux bindings carry host marks, and shell-owned accelerators are unmarked. The local rows show `hexokit-keybindings` or `hexokit-macros` beneath their labels. The footer offers **reset all**. [Shortcuts panel](/hexokit/ui/keyboard-and-palette.md#shortcuts-panel) |
| **All settings** | Host-marked registry rows group by category. **Kept elsewhere** reports the sidebar values, and the app zoom only on a desktop app that cannot change it from Settings, with their storage and edit locations. |

**MCP endpoint row** (Hosts → Connections) — display-only, no registry key: `mcpEndpointUrl()` (`lib/mcp-endpoint.ts`, the page origin + `/mcp`) in a `break-all` `<code>` (`data-testid="settings-mcp-endpoint"`) beside a `CopyValueButton`; the `Copy: MCP Endpoint` palette entry is its keyboard parity. Why the page origin: [mcp](/hexokit/mcp.md) § The dashboard surfaces the endpoint from the page origin. (261007-vqkk-mcp-endpoint-tailscale-serve-settings)

**Daemon autostart row** (General → Daemon) — OS-service-manager toggle, no registry key: `DaemonAutostartRow` (`components/settings-autostart-row.tsx`) reads `GET /api/daemon/autostart` through `useDaemonAutostart` (`hooks/use-daemon-autostart.ts`, shared with the system card) and mutates through `POST /api/daemon/autostart` (`setDaemonAutostart(enabled)`), pushing updates to mounted consumers via `notifyDaemonAutostart`. On supported platforms (Linux and macOS), it renders an interactive `role="switch"` (`#settings-daemon-autostart-toggle`, checked for `on (boot)` and `login only (not boot)`, unchecked for every `off…` state so flipping on repairs partial/lingering-off registrations) beside the verbatim summary (`data-testid="settings-daemon-autostart-state"`), plus an inline **Refresh** button when an enabled registration is `stale`. On error (for example, Linux lingering requiring interactive `sudo loginctl enable-linger <user>`, or an older daemon returning `405`), it displays the alert inline with copyable remediation and CLI fallback commands (`CopyValueButton`). Unsupported platforms render `unavailable — <err>` with no switch; a failed initial read hides the row. The row shows `status.name` in `meta` and platform-specific copy (Linux boot + lingering; macOS login only, not boot). See [daemon-autostart](/hexokit/daemon-autostart.md) § Settings autostart toggle keeps the OS service manager as sole source of truth.

**Tabs and scrolling.** The single `role="tablist"` is a 200 px vertical rail from 480 px and a horizontal scrollable strip below it. The active tab is the one Tab stop. Either axis of arrow keys moves focus and activates the tab. Each `role="tabpanel"` owns its vertical scroll and only the active panel mounts its content. General, Appearance and Hosts cap rows at `max-w-3xl`. Agents, Shortcuts and All settings use the available width. The Shortcuts panel reads riff presets and tmux bindings while visible and offers the macro add flow on routes with a server.

**Uniform Settings control scale (`components/settings-controls.ts`).** All Settings action buttons (`settingsButtonClass`, `settingsPrimaryButtonClass`, `settingsDangerButtonClass`), toggles (`SETTINGS_TOGGLE_BASE` passed to `controlClass({ variant: "toggle", ... })`), zoom steppers (`controlClass({ variant: "icon", glint: false })`), and inline inputs/selects (`SETTINGS_CONTROL_H`, `textSettingInputClass`, `roleSelectBase`) share one `28px` fine / `40px` coarse height axis (`h-[28px] coarse:h-[40px]`), matching `--ctl-h-bar`, `variant: "confirm"`, and the dialog close button. Inline action buttons in `cron-list.tsx` (`+ New entry`) and `operator-activity.tsx` (filter toggles + `Check now`) share the same `28px`/`40px` helpers, leaving `controlClass({ variant: "chip" })` strictly for `bottom-bar.tsx` keyboard keycaps. (`261215-yofq`)

**Hosts tab** (`SettingsRemotePanel` in `components/settings-remote-panel.tsx`, `SettingsRemoteOtherHosts` in `components/settings-remote-other-hosts.tsx`, `SettingsRemoteThisHost` in `components/settings-remote-this-host.tsx`, `?settings=hosts`, placed directly after Agents) — three topic sections ordered as **Hosts in this app** / **Hosts** → **This host (`{displayName}`)** → **Connections**: (261212-5gdj, 261213-sniw-desktop-hosts-yaml-canonical-url, 261215-eq86-settings-hosts-self-owned-identity)
- **Hosts in this app / Hosts** (`scope="app"` in Desktop Shell, `scope="host"` in browser/phone, anchor `hosts/list`): header actions consolidate onboarding into **`+ Add host`** and **`Link new host`** as mutually exclusive inline panels (arriving at `SETTINGS_PLACES.addHost` (`hosts/list/add`) auto-expands `+ Add host` once per arrival). `SettingsRemotePanel` subscribes to `useHostsGen()` and refreshes `loadHostEntries()` (plus `runReachabilityCheck()` in browsers) on browser / remote Desktop Shell hosts, or `refreshShellServers()` on local Desktop Shell hosts whenever `hostsGen` advances. `+ Add host` (`AddHostForm`) shows a one-line CLI helper (`xk tailscale on` or `xk whoami` on the other machine), runs a debounced (300 ms) live `/api/health` preview (resolved name + host color square with contrast outline derived from `useTheme()` + `deriveUIColors`) — using `probeShellHost(origin)` in capable Desktop Shells (avoiding browser CORS/mixed-content failures when viewing `https://` remotes) or `probeRemoteHealth(origin, signal)` otherwise — and saves via `addHost()` in browsers, non-switching `addShellHostEntry({ url, name })` (with offline-with-name warning banner and inline duplicate/self `canonicalUrl` errors) when `canUseShellHosts()` is true, or `addShellHostDirect()`/`addShellHost()` on older shells. `Link new host` opens `LinkHostPanel` (`data-testid="link-host-panel"`): when `canAddViaSsh` is true (non-Windows Desktop Shells with `connectShellSsh` or browsers on local non-Windows hosts), it renders **`Run on remote machine`** (`data-testid="link-host-tab-command"`) and **`Run over SSH`** (`data-testid="link-host-tab-ssh"`) tabs; otherwise it renders `Run on remote machine` directly without a tab strip. The default active tab is `Run on remote machine` when `linkTargetCanonicalUrl !== ""`, and `Run over SSH` when `linkTargetCanonicalUrl === ""` and `canAddViaSsh` is true (`linkTargetCanonicalUrl` derives from `status.canonicalUrl` on browser/local Desktop Shell, and from the local host entry's `canonicalUrl` in `shellServers` when Desktop Shell views a remote host). **`Run on remote machine`** strictly gates on `linkTargetCanonicalUrl`: when non-empty, `formatLinkPeerTarget(linkTargetCanonicalUrl)` strips `https://` for default-port `*.ts.net` URLs (keeping custom schemes, non-443 ports, and non-`.ts.net` domains verbatim) and offers a `New machine` | `Already installed` toggle (default `New machine`) displaying `curl -fsSL https://hexokit.com/link | sh -s -- <peerTarget>` or `xk hosts link <peerTarget>` (`data-testid="link-host-command"`) with `CopyValueButton`, `Done`, and a live-arrival note; when empty, it renders a strict gate (`data-testid="link-host-tailscale-gate"`) with no fallback setup command, offering 1-click **`Enable Built-in Tailscale`** (`registry.commitSetting("tailscale.enabled", true)`) when configuring a local/browser host with `tailscale.enabled` false, a finish-setup notice when already enabled, or a switch-to-local-host prompt when Desktop Shell views a remote host. (261215-t3lt-tailscale-whois-403-and-short-link) **`Run over SSH`** renders `AddSshHostForm` (`data-testid="add-ssh-host-form"`) inline: accepts an SSH target (`user@box` or alias), displays helper copy explaining that SSH bootstrap installs/starts HexoKit and enables built-in Tailscale to register the host's direct HTTPS URL, provides Connect/Cancel (Cancel aborts any in-flight `connectSshHost` fetch via `AbortController`; Escape cancels the panel), and streams progress (`data-testid="add-ssh-progress"`) via `connectShellSsh` + `onShellSshProgress` in shell or `connectSshHost` NDJSON in browser — rendering `safeHttpUrl`-validated clickable Tailscale login/admin links + `CopyValueButton` and copyable `tailscale lock sign` commands, refreshing the host list without switching away from Settings, and keeping the entered target + progress visible on error. Below the forms sits the full host list **including self**:
  - **Self row** (`data-testid="self-host-row"`, badged `THIS HOST` with an accent-tinted border): in Desktop Shell, every entry from `shellServers` renders with the active entry marked `isSelf: true`; in browser mode, a leading `self` row (`isSelf: true`, current origin, `displayName`, `instance_color`, reachable) sits above `hosts.yaml` peer rows. Clicking self's color square toggles an inline `HostSwatchPopover` anchored to the square, updating `instance_color` via `useInstanceAccent().setColor`. **`Edit`** opens `HostFormDialog` in edit mode allowing Host name (`instance_name`, empty clears to `null` / hostname; in Desktop Shell also syncs the shell label via `renameShellHost`) and URL (editable in shell via `setShellHostEntryUrl` / `setShellHostUrl`; disabled with `"Current browser origin"` note in browser). **`Copy`** copies the URL; **`Remove`** renders with inline confirmation in Desktop Shell (omitted on self in browser mode); no `Switch to Host` button renders on self.
  - **Non-self rows** (`data-testid="other-host-row-<name>"`): display-only color square; **`Switch to Host`** switches directly via `switchShellHostEntry`/`switchShellServer` in Desktop Shell or opens the peer's root origin URL in a new tab in browser; **`Edit URL`** opens `HostFormDialog` with Name disabled (`"Owned by <name> — switch to that host to rename it."`) and URL editable (`setShellHostEntryUrl`/`setShellHostUrl` in shell, `updateHostUrl` in browser); one **`Copy`** button (`Copy URL for <name>`); inline-confirmed **`Remove`**; and opt-in **Use this URL** on unswitched canonical-URL drift. Each row renders strictly one address (`item.url`) and one `Copy` button, while `LOCAL` entries retain `canonicalUrl` silently in `OtherHostItem` / `ShellServer` for self-dedupe and *Share from this computer*. (261213-y5i5-ssh-bootstrap-tailscale-handoff, 261214-v4qs-retire-ssh-tunnels-hosts-bootstrap, 261215-f1q3-link-new-host-command, 261215-eq86-settings-hosts-self-owned-identity)
- **This host (`{displayName}`)** (`scope="host"`, anchor `hosts/this-host`, showing raw `hostname` as subtle heading hint when distinct from `displayName`): reads `useTailscale()` and performs a single `GET /api/tailscale/status` seed on mount when `null` (no client polling). Controls: `tailscale.enabled` `BoolToggle`; quiet coexistence callout when disabled and `hostTailscaleServeUrl` is non-empty; live-rename `tailscale.hostname` input (Enter/blur commits via `POST /api/tailscale/rename`, Escape cancels, showing assigned FQDN and `hostnameSuffixed` notice); 3-step live progress strip (`Signed in → Joined tailnet → HTTPS cert ready`) covering all 8 `TailscaleState` values (`off`, `starting`, `needs_login`, `needs_approval`, `tailnet_lock`, `waiting_cert`, `ready`, `error`); HTTP(S)-validated external sign-in link + copy fallback (`needs_login`), admin machines link (`needs_approval`), copyable `lockCommand` (`tailnet_lock`), and error/hint/docs + **Retry** (`error`); cert-gated **Canonical URL** and **`${canonicalUrl}/mcp`** rows rendered only when `canonicalUrl` is non-empty; `tailscale.allow_tailnet_members` segmented toggle (`Owner only` / `Tailnet ACLs`) with a 3-state explanatory note beneath covering tagged nodes, untagged owner-only hosts (clarifying that personal tagged devices require Tailnet ACLs or tagging the host in Tailscale), and untagged Tailnet ACLs mode (261215-t3lt-tailscale-whois-403-and-short-link); a collapsed-by-default **Advanced** disclosure containing `tailscale.control_url` and an inline-confirmed **Sign out** (`postTailscaleLogout()`, syncing `tailscale.enabled` to `false`); Desktop Shell remote-host **Peers on `{displayName}`** (`GET /api/hosts`, editable Remove, and `+ Share from this computer` picker pushing eligible non-self shell hosts via `POST /api/hosts/add`, sharing `canonicalUrl` for local loopback entries and deduplicating by both `url` and `canonicalUrl`, omitted in browsers and when Desktop Shell views a local host); and **SSH host** (`ssh_host`, anchored at `hosts/ssh-host`) as the final row.
- **Connections**: unmarked **MCP endpoint** row (`hosts/mcp`) and collapsible **ChatGPT connector** disclosure (`hosts/openai-mcp`).

### Settings addresses and arrival

`lib/settings-address.ts` defines `?settings=<tab>[/<section>[/<item>]]`, the typed address and shared destination builders. A missing key closes Settings. An unknown tab or a non-string value opens General. Legacy addresses map transparently: `remote` → `hosts`, `remote/other-hosts` → `hosts/list`, `remote/this-host` → `hosts/this-host`, `remote/mcp` → `hosts/mcp`, `remote/openai-mcp` → `hosts/openai-mcp`, `general/ssh-host` → `hosts/ssh-host`, and `general/instance-name` → `hosts/list`. Extra or empty trailing segments and unknown places fall back to the tab top. Section and item segments are decoded independently, and the serializer encodes each segment. An unknown named preset falls back to the Presets list with no selection. The address builder sends an absent name or the reserved `none` opt-out straight to the list.

| Tab | Places below the tab top |
|-----|--------------------------|
| `general` | `autostart`, `notifications`, `auto-name`, `pr-watch`, `easter-eggs` |
| `appearance` | `theme`, `host-color`, `strip` (desktop shell with prefs support), `zoom` (the Zoom group), `terminal-font` (the Terminal text row inside it), `quake` |
| `agents` | `default` (Machine default), `presets` (list), `presets/new` (creation form), `preset/<name>` (named editor), `dispatch` |
| `hosts` | `list`, `list/add` (opens `+ Add host` inline), `this-host`, `ssh-host`, `mcp`, `openai-mcp` |
| `shortcuts` | A registered action ID such as `quake-terminal` |
| `all` | A visible registry key such as `gui.enabled`. The search field is prefilled after the full address resolves to a registry entry. |

`SettingsDialogContext` derives `isOpen`, `activeTab`, `address` and `serializedAddress` from the router, and `SettingsDialogProvider` subscribes to `onShellOpenSettings((tab) => openSettings(tab))` (normalizing legacy `"remote"` to `"hosts"` via `parseSettingsTab`) so warm Desktop Shell `hosts:configure` actions open `Settings → Hosts` in place on every fixed route without reloading. `openSettings(address?, { quiet? })` pushes on open and replaces on address changes within the overlay. `setActiveTab(tab)` requests the tab top. A tab-less request opens General when closed and keeps the full address when open. `closeSettings()` removes the key with replace. An explicit ordinary request for the displayed place increments `arrival` and reruns arrival in the current history entry. Back returns to the pre-open entry, and reload restores the address. See [Routes & Shell](/hexokit/ui/routes-and-shell.md#settings-search-state).

A quiet request for a different place while Settings is open replaces the current address and keeps `arrival` unchanged. A quiet request for the displayed place keeps both the URL and `arrival` unchanged. Either quiet request cancels the active arrival immediately. The resolver reads the quiet address from an in-memory ref. Ordinary requests, closing Settings and history traversal clear the record. A quiet request from closed opens Settings with an ordinary arrival, as do reload and a pasted address. (rkqd)

`useSettingsAnchor` resolves `data-settings-anchor` inside the active panel. An ordinary arrival resets the panel to the top when Settings opens, the tab changes, the address names a tab top, or the addressed target is absent. A same-tab arrival with a target already present scrolls from the current position. A missing target can resolve when asynchronous content arrives. The resolver scrolls the target into view, focuses its first enabled visible Tab stop when Settings owns focus, and flashes the target for 600 ms. Reduced motion uses an immediate scroll and suppresses the flash. If the focused control is replaced and focus falls to the document body, the resolver can hand focus to its replacement. Moving focus elsewhere, interacting with the pointer or leaving the place ends that handoff. The All-settings filter and its target rows commit together so arrival focuses the settled row. (3n73) (rkqd)

A quiet selection skips anchor lookup, scrolling, focus handoff and flash. It disconnects any pending target lookup and focus keeper, removes an active flash and stops an in-flight smooth scroll at the panel's current offset. Reading the quiet record is side-effect free and changing it alone does not trigger resolution. (rkqd)

**Modal ownership.** Settings registers `useOccludes("modal", true)` while mounted, hiding native web tiles. It renders at `z-30` below the shared `Dialog` layer at `z-40`. `useFocusTrap` wraps Tab and Shift+Tab and closes Settings on an idle Escape. Active edits and nested confirms handle their own Escape first. Settings suspends its trap while another modal owns focus and resumes it with priority for the marked `data-focus-owner` task. Inline confirms register their own modal, focus Cancel and isolate the enclosing layer through `useInertOutside`. On close, Settings tries the captured opener and uses `restoreWindowFocus()` when focus otherwise falls to the body. See [Focus Ownership](/hexokit/ui/focus-ownership.md#settings-and-modal-focus). (3n73)

### Settings storage scopes

`lib/settings-scope.ts` owns the `SettingScope` values `host`, `app` and `local`, their parser and the display and accessible wording. The dialog-local `SettingsScopeProvider` supplies the surface, instance display name, app capability and active spotlight. The dialog supplies the host's `stripeHex` to the shared styling. `ScopeMark` and `ScopeRow` render the same accessible shapes and rails across panels. [Settings scope marks](/hexokit/ui/visual-design.md#settings-scope-marks)

| Scope | Strip label | Storage |
|-------|-------------|---------|
| Host | **{host} · this host** | Host-owned values are shared by every device opening the host. Registry keys use `~/.config/hexokit/config.yaml`. gig, fab, daemon state and service-manager values use their respective host stores. |
| App | **HexoKit Desktop · this app** | App preferences in `<userData>/prefs.json` follow the viewer across hosts. The strip offers this cell in shells with strip prefs support or a confirmed viewer prefs snapshot. |
| Local | **Only here** in the desktop shell or **This browser** in a browser | Local values belong to this origin in this app or browser. Each desktop host has its own origin. |

With a working desktop subscription for notification and opacity preferences, keybinding overrides and custom macros are the only curated Settings values marked **Only here**. [Desktop App Prefs](/hexokit/desktop-shell.md#desktop-app-prefs-srcprefsts--srcmaints)

The strip is a group of Tab-reachable buttons with `aria-pressed`. Click, Enter or Space selects a scope, and activating it again clears the spotlight. Rows outside the active scope, including unmarked rows, dim while their controls remain interactive. The selection persists across tabs for the open dialog and resets on close. Below 480 px the strip fits on one row and retains its visually hidden hints as accessible descriptions. (5n1y)

**Preference-row layout.** `PreferenceRow` in `text-setting-core.tsx` uses a 190 px label column and a flexible control column from 480 px. At smaller widths the label stacks above the control and the 22 px storage gutter stays in place. The row accepts an optional scope, sublabel and monospace storage key. `htmlFor` binds a real label when the control needs one. An underlined `ScopeHeading` labels the topic or registry category. The topic wrapper applies hairline separators between rows, and text inputs and selects cap at 420 px.

**Controls reuse existing models, never rebuilt** (the second-surface rule):

- **Instance display name** — edited via `Edit` on the `THIS HOST` row in `Settings → Hosts` (`HostFormDialog` in edit mode, backed by `useInstanceName().setInstanceName`, empty clears to `null` and falls back to hostname, syncing the shell registration label via `renameShellHost` in Desktop Shell); non-self rows display Host name read-only (`Edit URL`).
- **SSH host** — a single free-form `TextSetting` (`ssh_host`, anchored at `hosts/ssh-host` as the final row of `Hosts → This host`) used verbatim (alias or `user@host`, never split into username/hostname fields — preserves the `open-in-app.ts` verbatim-alias contract). It reads the stored **setting** through the registry seam (NOT the effective health value, which may be an env fallback), commits via `commitSetting("ssh_host", …)` (empty clears, `invalidateOpenContext()` refreshes the Open control's cached deeplink context on success), and surfaces a backend `400` as an inline `role="alert"` error without clobbering the stored value.
- **Auto-name tabs** (`auto_name`) — a host-marked `BoolToggle` under Behaviour, sublabel from the registry description, reading and committing through the same registry seam as its All-settings table row (`commitSetting("auto_name", on)` → `postSettings`; the backend rewires the hub tracker live — see [configuration](/hexokit/configuration.md) § Settings HTTP API). `log_level`/`tmux_conf` stay table-only (advanced keys).
- **Easter eggs** (`easter_eggs`) — a `BoolToggle` directly after Auto-name tabs, sublabel from the registry description, reading `settingValue("easter_eggs") !== false` (ON before the fetch resolves and when the key is absent — the registry default is on) and committing via `commitSetting("easter_eggs", on)`; the seam's key-specific case POSTs and then mirrors the value into the screen-break store, so the flip applies without a reload (see [screen-break-eggs](/hexokit/ui/screen-break-eggs.md) § The store); a `null` unset mirrors the registry default (on) into both the store and the entry, so this row and the All-settings row agree. No backend side effect. (hn6s)
- **Show what's-new banners (loaded from GitHub Pages)** (`announcements.whats_new`) is a host-marked `BoolToggle` after Easter eggs. It uses the registry label, value and commit path. [Hosted feed](/hexokit/announcements.md#hosted-feed)
- **Host color** (`HostColorControl`, `components/settings-host-color.tsx`) — the host-owned identity color, `instance_color` through `useInstanceAccent().setColor`. `HostColorGrid` (`components/host-color-grid.tsx`) presents all 52 fixed cells as a 13-hue × four-step `role="radiogroup"` plus **None**, with accessible hue/step names, exact alias selection, canonical `{hue}-{step}` writes, roving tabindex, and arrow/Home/End navigation. A real-size whole-strip preview shows every connected host in the shell and this host alone in a browser. In the shell, an exact cell used by another connected host carries that host's strip number; choosing the same cell shows a non-blocking advisory ("Same color as <names>. Pick another so the squares stay distinct."), while another step of the same hue is not a clash. Other hosts' cached hexes classify exact-first then nearest by full OKLab distance after `#RGB`/`#RRGGBBAA` normalization; malformed values are skipped. Cells use fixed fills and `hostColorInk`; below 2:1 contrast with chrome, `hostColorOutline` adds a 1px inset outline that coexists with selection. The grid scrolls inside its own container on narrow screens without page overflow. The HOST-panel popover mounts the compact form through `SwatchPopover`'s host mode, and the All-settings `instance_color` row mounts the same host mode ([visual-design](/hexokit/ui/visual-design.md) § Instance Accent → Fixed host palette).
- **Host strip effect** and **On switch** (`SettingsAppPrefs`, `components/settings-strip-prefs.tsx`, under Titlebar) — app-marked `PreferenceRow`s carrying the `strip.effect` and `strip.motion` meta lines (the Glint control names `strip.glint` in its own help block). Host strip effect is a single-select grid of nine **preview cards** (`repeat(auto-fill, minmax(150px, 1fr))`, `max-width: 600px`), each a mini strip drawn with the real treatment CSS in this host's color and three sample squares, `aria-pressed` on the selected card, roving ←/→/↑/↓ focus with Enter/Space selecting: Glow (default), Livery, Halftone, Hex mesh, Scanlines, Edge light, Harlequin, Rays, Flat. On switch is five chips on the Control primitive's latch (`controlClass({ variant: "toggle", pressed })`, the `ThemePairControl` precedent): Cut, Fade, Slide (default, carrying a small visible "default" tag outside its accessible name), Flash, Wipe; the sublabel notes that reduced motion always uses Cut without the glint. Below the chips sits a native **Glint highlight** checkbox (label exactly "Glint highlight", a "default on" tag outside the label) with the help text "One highlight crosses the band on every switch. Works with any motion; off leaves the light's arrival bare." All three preferences write through `prefs.set` and every host's strip in every window repaints from the shell's change broadcast. `Settings: Strip appearance` lands directly at `appearance/strip`.
- **Theme** (`ThemePairControl`) — a second surface reusing `useTheme()`/`useThemeActions()` (`/api/settings` partial-merge POST): a System/Light/Dark mode control — three bordered chips whose selected mode wears the Control primitive's green latch arm via `controlClass({ variant: "toggle", pressed })` (the REST-swap is structural — the builder emits the arm or the hover-carrying rest classes, never both; `aria-pressed` carried; [visual-design](/hexokit/ui/visual-design.md) § Global Control-State Rules → Latch vocabulary) — plus the shared `ThemePickerList` core rendered inline (search + grouped DARK/LIGHT list with palette swatches, in a bordered `max-w-[420px]` box) — the same core the top-bar `ThemeSelector` modal renders (§ Visual Design → Theme Selector). The control is `collapsible`: at rest a trigger button names the ACTIVE theme (swatch + name + ▾); clicking it swaps in the focused search field with the list in a popover (`absolute top-full z-50` below the field — the same panel-local elevation pattern as the accent `SwatchPopover`), which closes on commit, Escape, or focus leave; keyboard/commit closes refocus the trigger. Both preferred slots show a check at once (`checkedIds={[themeDark, themeLight]}`); click/Enter commits via `setTheme(id)` (slot + mode update, the list closes, the dialog stays); hover/keyboard nav live-previews with `cancelOnLeave` reverting on pointer/focus leave, and an Escape that just cancelled a preview or closed the list is consumed (`stopPropagation`) so only an idle Escape closes the dialog — the `TextSetting` two-stage-Escape vocabulary.
- <a id="zoom-group"></a>**Zoom group** (`SettingsTopic` labelled `Zoom`, anchored `appearance/zoom` through the topic's optional `anchor`) holds two `PreferenceRow`s that share one `ZoomStepper` (`−` / value / `+` / `Reset`, each button named per row because both render in one dialog).
  - **Terminal text** (`TerminalFontControl`, anchor `appearance/terminal-font`) uses `ChromeContext` for the `[−] {size}px [+]` stepper and Reset (`aria-label`s `Decrease terminal font`, `Increase terminal font`, `Reset terminal font`; tooltips `Smaller terminal text` / `Bigger terminal text`). The sublabel is `Terminals only` followed by the effective ⌥⌘ chords from the registry (`useActionChords`), omitted when none is bound. The meta line shows the storage key `viewer.terminalFontSize` with the app mark when the shell confirms viewer prefs, or `hexokit-terminal-font-size` with the local mark for localStorage. [Terminal Font Size](/hexokit/ui/terminal.md#terminal-font-size-user-controllable-global-preference)
  - **App zoom** (`AppZoomControl`, `useAppZoom()`): with the desktop bridge's `view.change` it is a live stepper (`Zoom out`, `Zoom in`, `Reset app zoom`, value `{NNN}%`, both steppers disabled at the shell's level bounds), sublabel `Everything, terminals included · ⌘= ⌘− ⌘0` (`Ctrl+` forms off-mac), meta `view.zoomLevel`, app mark; every press sends a step to the shell, and the percentage repaints from `view:zoom-changed`. In a browser the row reads `Your browser controls this` and in a desktop app without `view.change` it reads `Use the View menu`, each with keycaps for the three native chords and no buttons or scope mark.
- **Quake terminal opacity** (`QuakeOpacityControl`) sits in Terminal. The row shows the app mark and `viewer.quakeOpacity` when the dedicated preference subscription succeeds, or a local mark and `hexokit-quake-terminal-opacity` otherwise. The slider spans 0.50–1.00 in steps of 0.05 with a default of 0.95 and an `aria-live` percentage. `useQuakeOpacity` updates the drawer live. At 100% the backdrop blur is disabled. [Glass background](/hexokit/ui/quake-terminal.md#requirement-glass-background-with-a-per-viewer-opacity-setting-desktop-drawer)
- **Notifications** (`NotificationsControl`) uses `usePushSubscription()` for the same state, enable and test actions as the palette. A capable shell shows the app mark, `viewer.shellNotifications`, and `OS notifications from this app`. The shell fallback shows **Only here**, `hexokit-shell-notifications`, and `OS notifications for {host}`. A plain browser shows **This browser**, `Web Push subscription`, and `Web Push to this browser for {host}`. The `role="status"` line reflects subscription state. **Enable notifications** is offered when unsubscribed, including a denied browser subscription, and **Send test notification** is disabled until subscribed. Its tip explains that a subscription is required or offers a local test. Browsers show the re-allow note when denied and open the shared `NOTIFICATIONS_HELP_URL` from **Setup & troubleshooting guide ↗** in a new tab. An unsupported browser shows `Not supported in this browser` as the row content. (260724-6j1v) (5n1y) (kygj)

**Agents tab — gig presets and fab dispatch** (`settings-agents-panel.tsx`, `SettingsAgentsPanel`). Each mount fetches the preset list, roles and CLIs through `GET /api/gig/presets` and the dispatch config through `GET /api/fab-config`. The preset document and cached model list use their own reads. Each source has a write queue that applies its reply before starting the next write. The launch path receives the tab, group and workspace preset scope through gig's context hook. See [configuration](/hexokit/configuration.md), [API layer and sockets](/hexokit/api-and-sockets.md) and [launcher resolution](/hexokit/xk-riff.md).

- **Host-marked boxes** use `SettingsSection` in `settings-agents-shared.tsx`. The boxed header shows the topic, job, storage path when known and an optional action. **Use a preset** and **Presets** show `~/.config/gig/`. **Dispatch** shows the returned fab `systemPath`, abbreviating a recognized home directory. Preset editing lives in `settings-agent-presets.tsx`, `settings-agent-preset-editor.tsx`, `settings-agent-preset-forms.tsx` and `settings-agent-roles.tsx`, with pure rules in `lib/agent-presets-editor.ts`.
  - **gig unavailable** keeps a host-marked **Presets** box and its gig path visible. An uninstalled gig shows installation guidance (`data-testid="gig-not-installed"`), and a failed read shows the error as an inline `role="alert"`. Dispatch continues to render.
  - **Use a preset** (job: `Pick which preset this machine uses. Nothing here changes what a preset contains.`) — the `Machine default` row plus a one-line hint that workspaces, groups and tabs pick theirs from their sidebar card and a single new tab in the spawn dialog.
  - **Machine default** — a native `<select>` (`id="agent-preset-select"`, `data-testid="agent-preset-select"`, `aria-label="Agent preset"`), label `Machine default`, sublabel `used when a workspace, group or tab does not pick its own`, and the storage key `preset`. The first option reads `None — gig's built-in default (<name>)` using the `builtin: true` row, or `None — gig's built-in default` when gig supplies no mark. Its value is `""` and it is selected when gig reports no machine default. Selecting it POSTs `{"name": null}` for `gig preset use --clear`. The listed presets follow as `name — description` options and POST `{"name": "<name>"}`. An unlisted machine default appears as `<name> (unknown)`. gig reads no environment, so the row carries no provenance chip, modified dot, reset link or env-shadow warning. The dropdown is the arrival target at `agents/default` for **Settings: Agent preset…**.
  - **Presets** (`PresetsSection`, `data-testid="presets-section"`, job `Create, edit and delete presets. Nothing here changes which preset is in use.`) contains the `+ New preset` header button, the Models strip, the New form when open and a grid with the **Presets** list and editor. The grid uses two columns (`240px minmax(0,1fr)`) from 720 px and stacks the list above the editor at narrower widths. A name form or Delete confirm disables `+ New preset`.
    - **Models** (`settings-agent-models.tsx`) reads `GET /api/gig/models` once per mount. Cached and discovered lists show a relative age from `fetched_at`. Stale cache entries also show **refresh due**. Definition lists show **from its definition**. **Refresh models** POSTs `/api/gig/models/refresh` and displays a disabled **Refreshing…** button until it settles. The reply supplies the strip and each role's model choices. The strip shows gig's discovery warnings or, on a failed request, the error alongside the last available list. **Settings: Refresh agent models** opens Agents and invokes the same action through a one-shot `refresh-models` intent.
    - **List** — a roving-tabindex `role="listbox"` labelled `Presets` with `role="option"` rows and `aria-selected`. Rows sit under non-focusable `role="presentation"` headings in display order: **Built-in · read-only** (lock glyph; gig source `shipped`), **Repo · read-only** (shown only when present) and **Custom** (source `user`), each in gig's order. `presetGroup` (`lib/agent-presets.ts`) maps any source other than `shipped` or `user` to the Repo group, so an unrecognized source is read-only like `isEditablePresetRow`. ArrowDown and ArrowUp move focus across every row in display order, skipping headings, and wrap. Click, Enter and Space select the row in place and quietly request `agents/preset/<name>`. At either width the row keeps focus, the panel keeps its scroll position, and the editor changes without an arrival flash. Selection dismisses any open action and clears the write's editor seed. Rows carry no per-row kind tag; the heading names the kind and the machine default gets the `default` tag. Read-only rows use `text-text-secondary` at rest and custom rows `text-text-primary`; the selected row keeps the accent border and its own tone. A row's `aria-label` is `<name> [default] <built-in|repo|custom> [read-only]`. Rows with `source: user` qualify for the palette's Rename and Delete choices through `isEditablePresetRow`. The list and New places display the first preset in display order by default. An unknown named place focuses the list with no selection.
    - **Editor** — `PresetEditor` is keyed by preset name. Opening an existing preset reads its document once with `showGigPreset`. New, Duplicate and Rename seed the resulting editor from the write's `preset`. The section drops the seed after the editor mounts. Ordinary field edits and applied role repairs submit the whole preset built from the current document through `POST /api/gig/presets/put`. A successful put replaces that document with the reply. The editor keeps its document across list updates and refusals. Editable controls, including known-role fields and repair controls, lock while the initial document is pending, during a put, and during a Rename or Duplicate of the same preset. The header reads `Viewing <name>` for a read-only preset (the row's source decides until the document loads) and `Editing <name>` otherwise, with a badge `built-in · read-only`, `repo · read-only` or `custom`. A read-only preset's header carries the primary **Duplicate as custom** button, which opens the ordinary Duplicate form, in place of Rename, Duplicate and Delete; the note reads `Built-in presets are read-only. Duplicate this one to change it.` (`Repo presets are read-only.` for repo). An editable preset keeps Rename, Duplicate and Delete. The regular editor publishes its arrival anchor after the document or a read error arrives. An open header form supplies that anchor immediately.
    - **Fields and usage** — Description commits on blur or Enter. Extends offers `(none)` and the other listed presets. The role table offers whole-role reset for an editable row with saved settings. gig accepts an empty preset. The usage note combines the machine default with the matching workspace, group and tab options in the streamed state. Rename and delete reach every binding the daemon can list. An unsuccessful show read leaves the editor's write controls locked and displays the error. An unavailable models read leaves the model picker with its inherit and custom options.
    - **Refusals** — the editor keeps the last gig message and its optional `ApiError.field`. `description` and `extends` land on their fields. For a known role, `roles.<role>` uses the row's error slot under Model and `roles.<role>.<cli|model|effort>` uses the matching cell. Both field shapes use one inline alert on the row for an unknown saved role. A missing or unrecognized field, including `name` and roles with no displayed row, uses the sending control. For a repair that fallback sits beside Apply. Each message renders once and clears when the next put starts. Name forms display their own errors.
    - **Name form** (`NameForm`, `data-testid="preset-name-form"`) serves all three actions. The name input selects its prefilled text and receives focus when Settings owns focus. It carries `aria-label="Preset name"`, placeholder `name, e.g. night-shift` and `maxlength=64`. The action button or Enter from the input submits. **Cancel** or Escape dismisses the form. The two header forms replace the Rename, Duplicate and Delete buttons and expose a labelled group (`Rename <name>` or `Duplicate <name>`). Header errors and the Rename usage note take full-width lines.
      - **Validation** reports invalid names inline without a write. The name pattern is `^[a-zA-Z0-9_][a-zA-Z0-9_-]*$` with a 64-character limit. `none` is reserved and listed names are taken. Backend refusals display inline (`role="alert"`) and the panel re-reads.
      - **New** appears as a `New preset` bar above the list and editor with an empty name and a required one-line description (`aria-label="Preset description"`). **Create** posts a preset holding only the description. **Cancel** opens the list.
      - **Rename** shows `Editing` beside the current name input and retains the source badge when the definition is available. **Save** requests the rename. Submitting the current name closes the form without a request. When the preset is in use, the note reads `Used by <…>; they follow the new name.`
      - **Duplicate** shows `Duplicate <name> as` beside the prefilled `<name>-copy` input (`-copy-2` and so on when taken). **Create copy** posts the new name and the description from the loaded definition, or from the list row while the definition is unavailable. A blank source description becomes `Copy of <name>`. The form asks only for the name and accepts built-in presets as sources.
    - **Delete confirm** — the pane body's `confirm` slot renders a `ConfirmBar` (`role="alertdialog"`, `aria-label="Delete preset"`) with **Delete** and **Cancel**. Cancel takes initial focus and Escape dismisses the confirm. The text reads `Delete <name>? It is used by <…>. Each is cleared and falls back to what it inherits.`, naming the machine default, workspaces, groups and tabs that use it. For an unused preset the message reads `Delete <name>?`.
    - **One-shot actions** — `PresetsIntent` carries `duplicate`, `rename` or `delete` and the target preset name. The named editor consumes its own queued palette intent on mount or while already open. Rename and Duplicate palette intents scroll the header form into view as soon as it mounts. An inline action first moves to that preset's address when needed. Leaving the place dismisses the form or confirm. Closing Settings or leaving the named place discards a queued intent, including while the panel is loading. The shared anchor resolver handles arrival at the Machine default dropdown and the preset places. (3n73) (rkqd)
    - **Completion** — a successful Create, Duplicate or Rename requests an ordinary arrival at the resulting named editor. Delete and Cancel New request an ordinary arrival at `agents/presets`. A pending write follows its result while the user stays at the originating address, including when they reselect its row. Choosing a different address lets that selection stand when the response arrives. (rkqd)
  - **Writes** — `runOp` queues put, duplicate, rename, delete and use. A successful reply replaces the preset rows, machine default and warnings, and returns the reply to the caller. The panel retains its role and CLI lists. Each applied list invalidates the cached machine preset list used by the choosers and palette. A failure triggers a full list read and rethrows for inline display. A partial rename or delete reports its landed and failed steps.
  - **Role table** — known rows follow the list document's role order. `Role` (`w-28`), `CLI` (`w-36 min-w-[8rem]`), `Effort` (`w-32 min-w-[7rem]`) and `Reset` (`w-14`) use compact column widths while `Model` (`min-w-[16rem]`) takes the remaining flexible width, with full-width (`w-full`) controls in `CLI`, `Model` and `Effort`. The CLI cell uses the listed CLI names. The model cell uses gig's models for the effective CLI. Unset values display the document's `applies` value with a dimmed `↳` prefix. Choosing inherit removes the field, and reset removes the whole role entry. Effort choices come from `options[role].efforts` in the current preset document. An empty array shows a muted dash labelled `this CLI takes no effort setting`. A saved effort on such a role keeps the select available so the value can be cleared. An absent role entry leaves the select available with inherit and any saved value. An unset model follows the CLI definition's role model or fallback. The table's wrapper (`role-table-wrap`) owns horizontal scrolling on phones.
    - **Unknown roles** appear on load after the known rows, in preset document order. Each row corresponds to an unlisted own role with at least one saved setting. It shows `<role> (unknown)` and the saved CLI, model and effort as text, using a dash labelled `not set` for unset values. The note explains that gig ignores these settings. On editable presets it also explains that gig refuses edits, Rename and Duplicate until the keys are resolved. Read-only presets show the rows without repair controls. The editor's read-only note explains that gig refuses to duplicate a preset with unknown roles.
    - **Repair** uses a keyboard-accessible select per unknown role and one **Apply** button. Remove drops that key. Move drops it and replaces the chosen known role's own settings with the saved settings as a unit. The option labels disclose replacement, and a target chosen for another row is disabled. Apply requires a valid choice for every displayed unknown role and puts only those repairs in one whole-preset write. A role-list refresh discards choices for roles that become known or Move targets that leave the list. A refusal preserves choices that remain valid. On success focus goes to the first Move target's CLI in document order, to the last known-role CLI for removals only, or to the Roles heading when the roster is empty. At 375 px the role label, select, note and Apply fit within the wrapper at its initial horizontal position.
  - **Model cell** — `modelOptions(cell, models)` keeps a fixed order in the native select. It offers `↳ inherit (<applies>)` (empty value clears the setting), the effective CLI's offered models, any saved value missing from the list, and `Custom…`. A saved value outside the offered list reads `<value> (not offered)` when the list has entries. A model option displays `<label> · <id>` or just the id when identical. `Custom…` uses a NUL-prefixed sentinel and opens a focused text input without a write. Enter or blur submits the draft (blank clears). Success, an unchanged draft or Escape returns to the list. A refusal leaves the input open at the saved value and displays gig's message. A CLI change preserves the other fields for gig to validate.
  - **Searchable list** — when the effective CLI lists more than `SEARCHABLE_MODEL_THRESHOLD` (30; kimi lists hundreds) models the native `<select>` is replaced by `SearchableModelList`: a full-width trigger button (`aria-label="<role> model"`, showing the current value's display name with the full label as `title`, disabled while the row is busy) that opens an inline full-width filter field and listbox over the same `modelOptions` array in the same order. It always opens unfiltered, whatever is saved. The filter is a case-insensitive substring match on label or id; `↳ inherit` and `Custom…` stay visible whatever is typed. Typing moves the highlight to the first matching model; ArrowUp/ArrowDown move it, Enter commits, Escape closes the list without committing and stops propagation so the Settings dialog stays open, and leaving the control closes it. Each row carries `title` with the full label and shows the display name (`shrink-0` when paired with a distinct id) beside the id as dimmed secondary text (`min-w-0 flex-1 truncate`). `Custom…` swaps to the free-text input exactly as in the native control.
  - **Warnings** — the panel shows gig's warnings verbatim in `gig-warnings`, using the list or write reply it applies.
- **Dispatch** (`SettingsSection`, job `How worker stages are launched.`) — `dispatch.mode` chips (`pane`/`native`/`headless`), `dispatch.column_width` number input with a `%` suffix, `dispatch.min_cols` × `dispatch.min_rows` number inputs on one row (each with its own provenance chip; one reset unsets both), and `dispatch.reap_done` as a `BoolToggle`. Still `GET`/`POST /api/fab-config` (`fab config … --system`), the only thing that endpoint carries. When fab is not installed the section shows `fab isn't installed on this host. Install fab-kit to manage dispatch settings here.` (`data-testid="fab-not-installed"`) and the gig sections still render; a failed fab read shows its message inline in the section.
- **Dispatch row anatomy** — each row is a `PreferenceRow` (label, sublabel, and the config key as a small monospace `meta` line) carrying a **provenance chip** (`system` / `env` / `default`; `project` renders as a read-only chip though the daemon's `$HOME` working directory never produces it), a **modified dot** when a system-tier value exists, and a **`reset` link** (→ `null` POST) only when a system override exists. Chips and the toggle commit on change; number inputs commit on blur/Enter through the `useTextSettingDraft` idiom and Escape reverts. A failed write shows fab's message inline on that row, and the panel re-reads `GET /api/fab-config` (a multi-key patch can fail after earlier keys were written). When a field's origin is `env`, the row shows an inline amber warning naming the variable from `originDetail`: the saved system value does not take effect until it is unset (derived from provenance, so it shows before any write as well as after). fab's `warnings` render in `data-testid="fab-warnings"`.

### All settings

`SettingsAllPanel` (`settings-all-panel.tsx`, `data-testid="settings-all-panel"`) renders every registry entry with `ui: true` as a host-marked row. The registry supplies the control kind, description, category and live/restart status. Curated views and registry rows share the same settings seam. (260823-5r41-settings-pane-live-apply) (5n1y)

- **One dialog-level registry seam** (`settings-registry-seam.ts`, `useSettingsRegistry()`): the `SettingsEntry[]` fetch + state hoist to the dialog body — one mount-gated fetch per open — and every settings row in every tab reads/writes through the returned `{ entries, settingValue, commitSetting }`. The read path is ONE derived list: `entriesWithMirrors` overlays the live values of context-backed keys (`theme`/`theme_dark`/`theme_light`/`instance_name`, plus `instance_color` only while the accent context's setting `isExplicit`) onto the fetched entries, so a row's control and its modified dot derive from the same read path and cannot diverge — per-key mirror logic in consumers is forbidden by construction. Writes route by key: context-backed keys POST through their context's setter (`setTheme` — with the enum mode word mapped to the per-mode slot id, `dark` → `themeDark` / `light` → `themeLight` / else `"system"`; `useInstanceAccent().setColor`; `useInstanceName().setInstanceName`); `gui.enabled`'s OFF direction detours through the injected off-confirm seam before its POST (§ GUI Off-Confirm Dialog → The settings-seam interception); `easter_eggs` POSTs directly and then mirrors the committed value into the screen-break store via `setEasterEggsEnabled(value !== false)` — the trigger hook reads the store, not the fetched list, so a same-browser flip applies without a reload ([screen-break-eggs](/hexokit/ui/screen-break-eggs.md) § The store) (hn6s); context-less keys (`auto_name`, `ssh_host`, `log_level`, `tmux_conf`) POST via the generic `postSettings` and update the shared list optimistically; a backend `400` rejects `commitSetting` so the row surfaces it inline without clobbering the stored value. Committed values are recorded as they land and reapplied over the mount fetch's resolution, so a fetch that was issued before a commit and resolves after it cannot clobber the newer committed value. Client-side, the generic surface is the exported `SettingsEntry` (gaining `options?: string[]`), `getSettingsEntries()`, and `postSettings()` in `api/client.ts`; the 13 per-key wrappers stay untouched.
- **Search and category headers.** The filter matches registry keys, descriptions and categories. Rows keep registry order and group under title-cased `ScopeHeading` category rules. Empty groups are hidden.
- **Kept elsewhere** appends searchable read-only lines with the value when available, storage key, **Stored in** name and **Changed from** location. **Sidebar open** and **Sidebar width** report the viewer's current state, marked app with a confirmed viewer prefs block and local otherwise. They point to the sidebar toggle and resize edge. **Overall zoom** appears only in a desktop app whose preload lacks `view.change` and points to the View menu; where Settings can step the zoom it is the editable [App zoom row](#zoom-group) instead. A successful live subscription enables the percentage, which follows the app's zoom level. [Desktop App Prefs](/hexokit/desktop-shell.md#desktop-app-prefs-srcprefsts--srcmaints)
- **Typed controls per kind, with key overrides**: `bool` → `BoolToggle` (commit-on-flip; its switch composes the shared `SWITCH_TRACK_*`/`SWITCH_KNOB_*` constants from `controls.ts` — ON the `bg-accent-green/30` track + green knob, OFF the `bg-bg-inset` recessed ground — the same recipe the server card's Protect switch consumes, [visual-design](/hexokit/ui/visual-design.md) § Global Control-State Rules); `enum` → a closed select over the entry's `options` (an out-of-list effective value — e.g. `theme` holding a named theme id — renders the registry default WITHOUT committing, never a blank select); `string`/`path` → the `TextEntryControl` on the shared text-setting core; `color` → the `SwatchPopover` descriptor control; `map`/`list` (`server_colors`, `server_flairs`, `board_order`) → read-only rows with a current-value summary (entry count / ordered names) and a hint naming their dedicated editing surface (sidebar pickers, board sidebar reorder) plus the escape hatch. Key overrides: `theme_dark`/`theme_light` render as selects over the client theme registry filtered to the slot's category (never free text — the backend validates only non-empty), with the same no-commit fallback-to-default guard; `gui.wm` renders `GuiWMPicker` (`components/gui-wm-picker.tsx`) — once the one-shot status fetch resolves, a select (`Auto (ladder)` value `""`, one option per installed `wm_candidates` entry — the label as visible text, the name as value — then one DISABLED `<option>` per known-but-missing entry labelled `<Label> — not installed`, then `Other…`, whose reveal alone writes nothing and which shows the shared text-field contract beneath the select — placeholder `binary name, e.g. startlxde` — Enter/blur commits; a stored pin naming no candidate, installed or known-missing, pre-selects `Other…` with the field pre-filled), falling back to the plain `TextEntryControl` while the fetch pends and permanently after a rejection (the dialog never blocks on it), a collapsed `Install more ▾` disclosure below the select (`data-testid="gui-wm-install-more"`, rendered iff `missingWMs(status)` is non-empty) expanding to one monospace, user-selectable `<Label>: <hint>` line per missing desktop (`data-testid="gui-wm-install-line"`), and every commit routed through the shared desktop-pick flow (§ GUI Restart-Confirm Dialog) (pp6o) (91px); `instance_color` binds the accent context so the top-bar stripe repaints optimistically, and mounts `SwatchPopover` with `hostColorSet` so the row uses the fixed host grid and canonical cell writes rather than the theme-adapted label picker. `ThemePairControl` stays the Appearance tab's rich theme surface, untouched.
- **Shared text-setting core** (`text-setting-core.tsx`): `useTextSettingDraft(value, commit)` owns the draft/commit/Escape state machine (Enter/blur commit, Escape cancels the edit only, inline `role="alert"` rejection), with `textSettingInputClass` and `TextSettingError` carrying the shared styling/markup — consumed by both the curated `TextSetting` and the table's `TextEntryControl`, so the commit contract is single-sourced.
- **Modified dot + restart badge**: each row's modified-from-default dot compares the seam-read effective value against the registry `default` per kind (`null`-equals-empty for unset scalars, `{}`/`[]` for nested); every `live: false` row (`tmux_conf`, `log_level`) renders a "requires restart" badge driven by the GET payload's `live` flag — no frontend key list. No per-row reset action (the `null`-unset POST and the escape hatch exist). Known residual: the table-side `instance_color` Clear path leaves a stale modified dot until dialog reopen (the Clear drops the accent mirror's `isExplicit` overlay and the row falls back to the fetched entry) — recorded as a follow-up.
- **Escape-hatch footer**: renders the constant path `~/.config/hexokit/config.yaml` (displayable as a constant by the fixed-config-root decision — no API resolves it) with a copy-to-clipboard button and a one-line hint that map/list keys and comments are edited there; no open-in-editor mechanism.
- **`CopyValueButton`** (exported from `settings-all-panel.tsx`) is the dialog's one copy control — `copyToClipboard` (`lib/clipboard.ts`), a `Tip` + `aria-label` from its `label`, text `Copy` → `Copied` for 1.5 s with the timer cleared on unmount; the escape-hatch footer and General's MCP endpoint and daemon autostart rows use it.

**Openers.** The chevron's **Settings** row and **Settings: Open** issue a tab-less request — pure openers that never close. The top-bar gear and the `settings-open` chord toggle: closed, they issue the same tab-less request; open, they call `closeSettings()` from any tab. The gear exposes `aria-pressed` and uses the Control latch while Settings is open. The chevron's **Keyboard shortcuts** row explicitly requests `shortcuts`. The `shortcuts-overlay` chord and **Help: Keyboard Shortcuts** open there from closed, switch there from another tab, and close from any address on the Shortcuts tab. [Keyboard & Palette](/hexokit/ui/keyboard-and-palette.md)

**In-context links.** The preset chooser's header cog, **Manage presets…** footer and `,` key, a sidebar card's preset name and the spawn dialog's **Edit presets** open a named preset or the list. The chooser and spawn dialog close on selection. Flyout cards close through their dismiss handler. **Edit presets** uses the explicit named choice or the inherited name. The HOST color popover's **More in Settings** opens `appearance/host-color`. The system card's **Settings** button opens `general/autostart`. Theme, the zoom rows' cog, SSH host and the desktop strip have [top-bar entry points](/hexokit/ui/top-bar.md). (3n73)

**Instance display name has THREE display consumers, delivered via a root context** — see § Instance Display Name below.

## Host Form Dialog

`app/frontend/src/components/host-form-dialog.tsx` — the ONE Add/Edit host form of the desktop-shell titlebar strip: a mode-discriminated props union (`mode: "add" | "edit"` — narrowed by check, no `as` casts) on the shared `Dialog` shell inside a `z-[60]` wrapper (the strip's menu-stacking treatment — [top-bar](/hexokit/ui/top-bar.md) § Desktop-Shell Titlebar Strip). Both modes render the same field contract: Name (optional) above URL, same labels, same validation copy (the exported `INVALID_HOST_URL_MESSAGE` — `Enter a full http(s) URL, e.g. http://host:6123`), same inline error slot, same Cancel/primary button row; Enter in either field submits. The exported `reduceOrigin(raw): string | null` (full http(s) URL → origin, `null` when malformed) backs BOTH add mode's local validation and the strip's edit-mode save — one check paired with one copy constant.

- **Edit mode** is a pure rendering extraction: the caller owns the save semantics — prefill (`initialName`/`initialUrl`), the diff-against-prefill-then-live-row commit, `servers:rename` / `servers:set-url`, the optimistic row update, and the row refocus — and its `onSubmit` answers with the inline error to show (the dialog stays open) or `null` once the save proceeds (the caller unmounts). `urlEnabled: false` (a shell without `setUrl`) disables the URL field with a "URL editing needs a newer desktop app." note. No connectivity ping on save — a temporarily-down host stays editable.
- **Add mode** owns its submit: local URL validation first (the shared check + copy), then ONE `addShellHostDirect(name.trim(), origin)` invoke ([desktop-shell](/hexokit/desktop-shell.md) § `window.runkitShell` Bridge) — the main process pings before persisting, so a returned `{ ok: false, error }` renders inline in the same error slot and keeps the dialog open for correction. While the invoke is in flight the form is `busy` (fields + submit disabled — the ping can take up to 5s; the spawn-agent in-flight convention). A blank Name auto-derives from the ping's returned hostname main-side. Success fires `onSuccess` — the shell has already switched the window to the new host, so the caller just closes the dialog.

The strip is the only consumer (the edit pencil / F2 path in edit mode, the `+ Add Host…` footer fork in add mode), rendering both modes inside the switcher container (backdrop clicks never trip the menu's outside-click close) and counting them in its `dialogOpen` key-suspension union. Covered by the colocated `host-form-dialog.test.tsx` (both modes — edit save-diff / disabled-URL / inline-error paths; add validation, busy, inline main-side failure, and success) plus the strip suite's footer-fork tests. (260820-d99v-spa-host-form-dialog)

## Marker Pad Popup

`app/frontend/src/components/sidebar/marker-pad.tsx` is the window row's single marker-editing popup. It has one chrome and does not render inside the row flyout card. Its listbox is a three-mode-row grid with one clear cell (`∅`) spanning the rows and three stage cells per mode. The top-left reads `Marker`; the columns are headed `∅`, `1`, `2`, and `3`, with `early`/`mid`/`done` supplied as the numbered headings' accessible labels. The highlighted cell retains its ring and tints its mode-row label and stage-column heading in the marker ink; selecting `∅` tints only the `∅` heading.

The popup fits the measured sidebar width through `markerPadPopoverLayout`: at the 160px sidebar minimum it uses `{width: 152, cellPx: 22, labelPx: 42}`; with room it caps at `{width: 180, cellPx: 26, labelPx: 54}`. `placeMarkerPad` returns row-relative coordinates, vertically centers when unconstrained, and clamps the popup inside every sidebar edge.

Open state is row-local, with a module-scoped `activeMarkerPad` registry enforcing exactly one open pad across all rows, following the `activeFlyout` idiom. A capture-phase document `pointerdown` listener dismisses outside presses while ignoring the pad and its own strip. Pointer and keyboard movement live-preview cells on the row; Escape previews the committed value before cancelling, so dismissal cannot leave a walked highlight painted.

## Agent-Preset Chooser

`app/frontend/src/components/sidebar/agent-preset-chooser.tsx` — a popover that picks the agent preset (a gig preset name) a tab's, a group's or a workspace's agent launches with. It is opened by the `Agent preset…` card row (the close-then-open idiom of `Change color…`, [sidebar](/hexokit/ui/sidebar.md) § Agent-Preset Controls on Cards and Rows) from four anchors — the tab row, the group row, the Workspaces-panel tile and the GROUPS-pane workspace header — on fine and coarse pointers alike. The entity names the heading `Agent preset · Tab <name>` / `Agent preset · Group <name>` / `Agent preset · Workspace <name>`. Every anchor needs gig: with gig missing or unable to list, no card offers the row and the chooser is unreachable.

**Entries**, built by the pure `buildAgentPresetChoices({ presets, own, inherited })` (`lib/agent-presets.ts`) in display order, each choice carrying a `group` (`inherit` | `built-in` | `repo` | `custom` | `none`): `inherit` first, with the dim inline hint `→ <name> · <source>` from the *inherited* rungs only (tab: group → workspace → machine default → gig's defaults; group: workspace → machine default → gig's defaults; workspace: machine default → gig's defaults; `none` when nothing is set, e.g. `→ none · gig's defaults`); then the presets grouped **Built-in** (gig source `shipped`), **Repo** (`repo` or any other non-`user` source, shown only when present) and **Custom** (`user`), each in gig's order; then `none` with the hint `not even the default` after a divider (`none` selects the built-in preset identified by gig). The hint's source words are `group`, `workspace`, `machine default` and `gig's defaults`. Rows are names only — one line each, with the group labels as non-focusable `role="presentation"` uppercase text inside the radiogroup, so arrow keys cross only choices. The **current choice** is marked — `inherit` when the entity has no own value, the matching preset, or `none` when own is `none`; an own **unknown** name matches no entry, so nothing is marked. Markup is `role="radiogroup"` (`aria-label="Agent preset for <name>"`) of `role="radio"` buttons with `aria-checked` and a `●`/`○` glyph; rows are 32 px, 36 px on coarse. The heading row carries a right-aligned gear button (`aria-label="Manage presets"`). The list scrolls inside a column whose header and a pinned footer stay put; the footer is the **Manage presets…** button with a `,` keycap above the note `Applies to tabs created from now on.`

**Description card.** A preset's `description` is not on its row. A card beside the chooser (`role="tooltip"`, fixed, 240 px, on the right when it fits else the left, none when neither side has room) shows the preset name and description after a 400 ms hover, or at once on keyboard focus (`:focus-visible` — a mouse-opened chooser's programmatic initial focus shows nothing). The focused row's `aria-describedby` names the card; a preset without a description shows no card.

**List source.** A workspace chooser uses the machine list. A group or tab chooser renders any held list immediately (the remembered repo-scoped list, else the machine list), then loads the group's repo-scoped list through `loadGroupAgentPresets(server, session)` (`getRiffPresets` → `rememberRepoAgentPresets` → machine-list fallback) — the one loader the palette's `Group:` and `Tab: Set Agent Preset…` also use — so a project-defined preset appears once the repo list arrives; a tab judges its pick against its group's list. The machine list and the machine default come from one cached `GET /api/gig/presets` read.

**Manage presets…**, the header gear and the `,` key (handled by the chooser's own keydown, ignored with a modifier held) each close the chooser and open the preset address for its own named choice or the inherited name. An absent or reserved `none` destination opens the list.

**Picking** calls `onPick(value)` — `null` for `inherit` (clears the entity's own preset), `"none"` for none, the name otherwise — then closes. The sidebar's set handlers POST `setWindowAgentPreset(server, windowId, value)` / `setSessionAgentPreset(server, session, value)` / `setServerAgentPreset(server, value)` and toast on error; the chooser itself holds no API state.

**Keyboard and dismissal.** The group is a roving-tabindex list: ArrowDown/ArrowUp move focus between entries and wrap, Enter and Space pick the focused entry, Escape closes without a change (a capture-phase document handler that stops propagation), and a `mousedown` outside closes (armed one tick after mount, the color popover's pattern). Initial focus lands on the current choice, falling back to `inherit` when nothing is marked; for an own named preset it waits until the list has settled so focus lands on the right entry, and a later list update moves focus only when the focused entry disappeared. Every close — pick, Escape, outside — returns focus to the anchoring row/tile/header button. The surface registers `useOccludes("transient")` while open ([Overlay Presence](#overlay-presence)). The palette's Set/Clear actions remain the keyboard path that needs no card.

**Viewport fit.** `AnchoredAgentPresetChooser` portals the chooser to `document.body` as a fixed element positioned by the shared `useAnchoredPopoverPos(open, anchorRef, {width: 320, height})` (`sidebar/anchored-popover.tsx`) — below the anchor, right-aligned to its right edge, flipping above when the popover does not fit below, with the horizontal offset clamped so the chooser (wider than a sidebar row) stays at least 4 px inside the viewport. The flip uses the chooser's measured height (a `ResizeObserver` reports it; 380 px before the first measure), and `maxHeight = max(80, innerHeight - top - 4)` with `overflow-y-auto` clamps it inside the viewport; width is `min(320px, 100vw - 8px)`, so it fits a 375×812 viewport.

## Overlay Presence

`app/frontend/src/lib/overlay-presence.ts` is the SPA's single "an occluding overlay is open" signal — a module-level **count** of mounted occluding overlays, per kind, with a synchronous subscription. It exists for a surface that cannot be painted over: the desktop shell's native web view (`WebContentsView`) is composited above the SPA's DOM, so nothing the SPA draws — palette, dialog, drawer, menu, toast, tip — can appear over it, and the view hides itself while an occluding overlay is open. The module imports no React and touches no DOM, `window`, or storage.

**API**: `OverlayKind = "modal" | "transient"`; `acquire(kind): () => void` (the returned release is idempotent — a second call is a no-op, the count never goes negative); `count(kind?)` (per kind, or the sum when omitted); `isModalOpen()` (`count("modal") > 0`); `isOccludingOpen()` (`count("modal") + count("transient") > 0` — the native surface's full hide signal); `subscribe(listener): () => void` (fires synchronously, with no payload, after every acquire and every effective release; listeners are iterated over a snapshot so an unsubscribe mid-notify is safe); `_resetForTests()`. The registration rule: `modal` is the blocking-page class (palette, dialogs, drawers); `transient` is the click-opened menu class — a click-opened menu, dropdown, popover, or context menu registers `transient` while open. Tooltips (`tip.tsx`) and hover-opened flyout cards register NOTHING — hiding the native view on every hover would flicker the page.

**Hook**: `hooks/use-occludes.ts` — `useOccludes(kind, open)` holds a registration while `open` is true and releases on `open → false` and on unmount; called above any early `return null`. A component that only mounts while open passes `true`. StrictMode's effect double-invocation settles at one registration.

**Registering surfaces** (`modal`, the full inventory):

| Surface | Predicate |
|---------|-----------|
| Command palette (`command-palette.tsx`) | `open` |
| `Dialog` primitive (`dialog.tsx`) | `true` while mounted |
| Settings overlay (`settings-dialog.tsx`) | `true` while mounted |
| Preset inline `ConfirmBar` (`settings-agent-preset-forms.tsx`) | `true` while mounted |
| Theme selector (`theme-selector.tsx`) | `open` |
| Cron entry detail sheet (`cron-entry-detail-sheet.tsx`), modal variant only | `!inline` |
| Quake drawer (`quake-terminal.tsx`) | `open` — the mount flag, true through the exit slide, so a hidden surface re-shows once the drawer has left the stage |
| Screen-break egg (`screen-break.tsx` `ScreenBreak`) | `flight !== null` — the whole 12 s flight, heal included |
| Mobile sidebar drawer (`shell/shell.tsx`) | `drawerActive` (`isMobile && sidebarOpen && !!sidebarChildren`) |
| Color picker modal mount (`app.tsx` `AppShell`) | `showColorPicker !== null` — the bespoke shell with a full backdrop around `SwatchPopover` |

**Registering surfaces** (`transient`, the click-opened menu inventory): the top-bar overflow/View menu (`top-bar-overflow-menu.tsx`), the top-bar Split split-button (`top-bar.tsx`), the status-bar menu (`status-bar.tsx`), the bottom-bar function-key menu (`bottom-bar.tsx`), the desktop titlebar-strip menu (`desktop-shell/titlebar-strip.tsx`), the tile-header export menu (`surface-layout.tsx`), the layout chip (`layout-chip.tsx`), the compose-history flyout (`compose-history-flyout.tsx`), the GUI toolbar menu (`gui-toolbar-menu.tsx`), the breadcrumb dropdowns (`breadcrumb-dropdown.tsx` — window/board/session switchers), the marker pad (`sidebar/marker-pad.tsx`), the pin popover (`sidebar/pin-popover.tsx`), the swatch popover (`swatch-popover.tsx`), and the Open split-button (`open-button.tsx`). Mount-only-while-open surfaces pass `true`; open-state surfaces pass their `open`.

**Not registered**: `Tip` tooltips and hover-opened flyout cards (`sidebar/row-flyout-card.tsx`, opened by `useHover` with `safePolygon`) register nothing — both fire on hover, and hiding the native view on hover would flicker the page (§ Design Decisions → Click-opened menus register `transient`; hover surfaces register nothing). The inline cron sheet needs none (it lives inside the registered quake drawer). Toasts are neither: on desktop they sit over the status bar, off the stage (§ Error toast system).

**Consumer seam**: readers call `subscribe` + `isOccludingOpen()` (or `useSyncExternalStore(subscribe, isOccludingOpen)` in React). The subscriber is the web tile's native engine (`components/web-frame-native.tsx` — [lenses-and-layout](/hexokit/ui/lenses-and-layout.md) § Web Tile): it reads `overlayOpen` via `useSyncExternalStore(subscribe, isOccludingOpen, () => false)` and hides its guest (`web:visible {false}`) while an occluding overlay is open, re-showing — after a fresh bounds measure — on release. Covered by `lib/overlay-presence.test.ts`, `hooks/use-occludes.test.tsx`, `components/menu-occludes.test.tsx` (acquire-on-open/release-on-close across the transient inventory), and one acquire/release assertion in each registering component's colocated test. (q2xk, ckpm)

## Zustand Window Store

Window optimistic state is managed by a Zustand store at `app/frontend/src/store/window-store.ts`. This is the single source of truth for what windows are visible and what their display names are during the period between a user action and its SSE confirmation.

**Store location**: `app/frontend/src/store/window-store.ts`

**Store shape:**

```ts
// Flat entry type (not WindowInfo & {...} — stores only the fields needed for display)
type WindowEntry = {
  session: string;
  windowId: string;
  index: number;
  name: string;
  pendingName?: string;    // non-undefined = optimistic rename, pending SSE confirmation
  killed: boolean;         // true = optimistically hidden, pending SSE confirmation
  webOverride?: { webTabs?: string[]; webActive?: number };  // optimistic web-tab family, display only
};

type GhostWindow = {
  optimisticId: string;    // client-generated unique key for React rendering / rollback
  session: string;
  name: string;
  createdAt: number;
  snapshotWindowIds: Set<string>; // windowIds present in session at creation time
};

type WindowStore = {
  entries: ReadonlyMap<string, WindowEntry>;  // keyed by windowId (@N)
  ghosts: GhostWindow[];
  // actions (the only ways to mutate window state):
  setWindowsForSession(session, incoming): void;
  addGhostWindow(session, name, currentWindowIds?: Iterable<string>): string;  // returns optimisticId
  removeGhost(optimisticId): void;
  killWindow(session, windowId): void;
  restoreWindow(session, windowId): void;
  renameWindow(session, windowId, newName): void;
  clearRename(session, windowId): void;
  clearSession(session): void;
};
```

**Key identifier**: `windowId` is the tmux `@N` value (e.g., `"@3"`). It is globally unique per tmux server, assigned at window creation, and never renumbered. It is used as the store key — not the mutable numeric index.

**`MergedWindow` type**: defined in and exported from `app/frontend/src/store/window-store.ts`. Includes `windowId: string` as a required non-optional field.

**Action surface (minimal by design)**:

| Action | Effect |
|--------|--------|
| `setWindowsForSession(session, incoming)` | SSE reconciliation — merges by `windowId`, preserves `killed`/`pendingName`/`webOverride`, removes absent windows, reconciles ghosts |
| `addGhostWindow(session, name, currentWindowIds?)` | Creates a ghost entry; returns `optimisticId` for rollback |
| `removeGhost(optimisticId)` | Removes a ghost by ID (API failure rollback) |
| `killWindow(session, windowId)` | Sets `killed: true` |
| `restoreWindow(session, windowId)` | Sets `killed: false` (API failure rollback or always-settled cleanup) |
| `renameWindow(session, windowId, newName)` | Sets `pendingName` |
| `clearRename(session, windowId)` | Clears `pendingName` (settled or rollback) |
| `setWebOverride(server, session, windowId, override)` | Merges an optimistic web-tab family override (`webTabs?`/`webActive?`) into the entry |
| `clearWebOverride(server, session, windowId)` | Clears the web override (SSE confirmed, rollback, or route change) |
| `swapWindowOrder(session, srcIndex, dstIndex)` | Swaps index values of two entries (optimistic reorder); no-op if either missing |
| `clearSession(session)` | Removes all windows and ghosts for the session |

**SSE sync**: `AppShell` (in `app.tsx`) calls `setWindowsForSession(s.name, s.windows)` for each session in a `useEffect` on `rawSessions`. This keeps the store in sync with the SSE ground truth.

**Ghost reconciliation**: When `setWindowsForSession` is called, it computes `newIds = incomingIds − priorKnownIds`. For each ghost (oldest first) whose `snapshotWindowIds` does not contain any element of `newIds`, the ghost is removed.

**useMergedSessions**: `useMergedSessions` in `optimistic-context.tsx` derives window data from the Zustand store rather than from raw `session.windows`. For each session: filters `killed: true` entries, applies `pendingName ?? name` for display, sorts by `index`, then appends ghosts.

**Consumers use the store via `useWindowStore()` hook**:
```ts
const { killWindow, restoreWindow, renameWindow, clearRename, swapWindowOrder } = useWindowStore();
```

**Session/server state** (ghost sessions, ghost servers, session kill/rename) remains in `OptimisticContext` — these use name-based keys and are not subject to index-collision bugs.

## Optimistic UI & Mutation Feedback

All mutating API calls use the `useOptimisticAction` hook (`app/frontend/src/hooks/use-optimistic-action.ts`) which provides `{ execute, isPending }`. The hook calls `onOptimistic` synchronously before the async API call, tracks `isPending`, and calls `onRollback`/`onError` on failure and `onSettled` on success. An unmount guard (`mountedRef`) prevents state-after-unmount warnings.

**Callback contract** — four optional result callbacks with distinct mount-safety guarantees:

| Callback | Called on | Mount guard | Use for |
|----------|-----------|-------------|---------|
| `onAlwaysSettled` | success | none — always fires | Root-level context cleanup (e.g., `unmarkKilled`) |
| `onAlwaysRollback` | failure | none — always fires | Root-level context cleanup (e.g., `unmarkKilled`) |
| `onSettled` | success | behind `mountedRef` | Local component state updates |
| `onRollback` | failure | behind `mountedRef` | Local component state updates |

`onAlwaysSettled`/`onAlwaysRollback` MUST be safe to call after the initiating component unmounts — i.e., they may only interact with root-level stores/contexts like `OptimisticContext` or the Zustand window store (both always available for the lifetime of the app). Using local component state or `setState` in these callbacks will cause state-after-unmount warnings. Use `onSettled`/`onRollback` for anything that touches local component state.

`onError` is also behind the `mountedRef` guard (safe to call `addToast` — `ToastProvider` is root-level, but error display is only meaningful when the user can see it).

**Three feedback patterns:**

1. **Ghost entries** (CRUD operations): Creating a session/window/server immediately inserts a ghost entry with `opacity-50 animate-pulse` styling. SSE reconciliation auto-clears ghosts when real data arrives. Failure removes the ghost and shows an error toast. Kill operations immediately hide the entry; failure restores it. Rename operations immediately update the displayed name; failure reverts. **Window** ghost/kill/rename state is managed by the Zustand window store (`app/frontend/src/store/window-store.ts`); **session and server** ghost/kill/rename state remains in `OptimisticProvider` context (`app/frontend/src/contexts/optimistic-context.tsx`). Both feed into `useMergedSessions(realSessions, currentServer)` which filters session-level overlays by `currentServer` (so cross-server ghosts/kills/renames don't leak — see "Server Capture Convention" below) and merges with SSE data.

2. **Button loading states** (fire-and-forget): Split pane and close pane top-bar buttons show a spinner SVG (`animate-spin`) and `disabled` attribute during `isPending`. Command palette equivalents use the same hook for error toast feedback (palette closes, so spinner not visible).

4. **Field-overlay state** (single-writer route state): the terminal route's surface layout rides a `pendingLayout { key, value }` overlay in `app.tsx` — the ONE field case that is NOT a Zustand-store ghost/kill/rename row. `applyLayout` sets it before POSTing `@rk_win_layout`; the rendered layout is `effectiveLayout({ ...window, layout: pendingLayout.value })` while `key` matches the current route, and it clears when the SSE payload's `layout` equals the pending value, on POST rejection (revert to the payload value; the failure surfaces through the mutation-feedback path), or on a route change. The overlay lives in `app.tsx` state, not the window store: the layout has exactly one writer surface (the terminal route) and one consumer, and the store's optimistic machinery is ghost-row shaped, not field-override shaped. Degradation still applies to the pending value, so tiles reorder immediately and never flicker back when the tick confirms. (iip5)

5. **Per-window field override in the Zustand store** (the web-tab strip's select/remove verbs): the strip's verbs ride the store's per-entry `webOverride { webTabs?, webActive? }` (`SurfaceLayout`'s `useOptimisticAction` pair — display only): select sets `{ webActive: n }`; remove sets the locally shifted family from the pure `webFamilyAfterRemove(tabs, active, n)` (a display-only mirror of the backend's repoint rule — slots past `n` shift down, the pointer becomes 0 on an emptied family, `min(n, newLen)` when it pointed at `n`, `active-1` when past `n`), compounding on any in-flight override so back-to-back closes shift the family the user is looking at, not the stale payload. The verb POST wakes the SSE hub; a `SurfaceLayout` reconcile effect clears the override once the payload's `webTabs`/`webActive` match it (the `pendingName` discipline), a rejection rolls the override back and toasts the error, and a window switch drops it via the parent's `${server}:${windowId}` key. ADD is NOT optimistic — the slot index is server-assigned, so the new tab renders on the confirming tick. (9kip)

3. **Inline progress** (async data): File upload shows an "Uploading..." badge in the terminal area. Directory autocomplete shows a spinner in the path input trailing slot. Server list refresh shows a spinner on the dropdown trigger.

**Error toast system**: `ToastProvider` + `Toast` component (`app/frontend/src/components/toast.tsx`). The stack (`data-testid="toast-stack"`) anchors `fixed bottom-1 right-2` on desktop — over the status bar's right end, off the stage (a native web view in the desktop shell paints above the SPA and would hide a stage-anchored toast) and off the top bar (whose controls must stay hit-testable) — and `fixed bottom-4 right-4` on mobile (`useIsMobile()`: no status bar and no native view there); toasts auto-dismiss after 4 seconds and stack upward from the anchor. Error variant has `var(--color-ansi-1)` (red) left accent border; info variant uses `var(--color-ansi-4)` (blue). Theme-aware via CSS custom properties. Despite the "error" name it is the general toast surface (the `info` variant carries success/neutral messages). `addToast(message, variant?, action?, onDismiss?)` takes an optional THIRD positional `action?: { label, onSelect }` (260718-gxrq) rendered as a keyboard-focusable `<button>` inside the toast body — selecting it dismisses the toast then runs `onSelect`; an optional FOURTH positional `onDismiss?: () => void` fires ONLY when the toast TIMES OUT (it is not fired when `action` was selected — the action owns its own follow-up); three-arg call sites stay valid. Used for the post-pin "Pinned to <board>" + "View board" toast (§ Post-pin success feedback + toast optional action), and the post-reopen "Resume agent" toast action whose onTimeout dismisses the closed record (§ Recently-closed mirror below).

**Type guard**: `isGhostWindow(win)` exported from `optimistic-context.tsx` — narrows `WindowInfo | MergedWindow` to `MergedWindow & { optimistic: true }`. Used in the sidebar and the `SessionTiles` density view instead of `as` casts. `MergedWindow` type is defined in and exported from `app/frontend/src/store/window-store.ts`; it includes `windowId: string` as a required non-optional field.

### Window Kill: Zustand Store Handles Kill Cleanup

Window kill state is tracked in the Zustand window store by `windowId` (the immutable tmux `@N` identifier), not by mutable index.

**Kill flow** (`useOptimisticAction` pattern):
- `onOptimistic`: calls `windowStore.killWindow(session, windowId)` — sets `killed: true` in the store
- `onAlwaysRollback` (API failure): calls `windowStore.restoreWindow(session, windowId)` — clears `killed`
- `onAlwaysSettled` (API success): calls `windowStore.restoreWindow(session, windowId)` — clears `killed` (SSE absence will remove the entry once tmux confirms)

When the next SSE update arrives without the `windowId`, `setWindowsForSession` removes the entry from the store entirely — regardless of whether `killed` is set. No explicit `confirmKill` action is needed.

**Four `useOptimisticAction` instances** use this pattern, and every window-kill `action` awaits the response and pushes its `closed` record via `pushRecentlyClosed(srv, res.closed)` when present (the `srv` is the per-call captured server — Shape B; a `closed`-less response pushes nothing):

| Instance | File | Kill path |
|----------|------|-----------|
| `executeKillWindow` | `app/frontend/src/components/sidebar/index.tsx` | Ctrl+Click direct kill |
| `executeKillFromDialog` | `app/frontend/src/components/sidebar/index.tsx` | Confirmation dialog kill — the push rides the window arm only (the session arm has no `closed` record) |
| `executeKillWindow` | `app/frontend/src/hooks/use-dialog-state.ts` | Command palette kill |
| `executeKillWindow` (cross-server push) | `app/frontend/src/components/board/board-page.tsx` | Board-row kill — the kill response's `closed` goes onto ITS server's mirror (the route server's mirror is the palette gate) |

### Recently-closed mirror (`useRecentlyClosed`)

The server-side `{server}.closed/` ring ([layout-snapshots](/hexokit/layout-snapshots.md) § Recently-closed window ring) is the AUTHORITY; the frontend keeps only a module-level mirror string-keyed per server (`stacks: Map<string, ClosedWindow[]>` inside `hooks/use-recently-closed.ts`, exported helpers `pushRecentlyClosed(server, rec)`/`popRecentlyClosed(server, id)` plus the `buildReopenWindowAction(stack, onReopen)` palette-entry builder). The mirror exists ONLY to gate the `Tab: Reopen closed` palette entry and render its description — the server record is authoritative. It is seeded by `listClosedWindows(server)` on each `useRecentlyClosed(server)` hook mount (fail-silent — the gate just stays hidden until the next mount), pushed from every window-kill response that carries `closed` — the ⌘W/palette dialog executor (`use-dialog-state.ts`), the sidebar's Ctrl+Click and kill-dialog executors (`components/sidebar/index.tsx`, window arm only; asserted by the "window kills push the recently-closed record" tests in `index.core.test.tsx`) (thxr), bulk close (`app.tsx` `executeBulkClose`), and the board route's `executeKillWindow` — and popped on reopen/dismiss/409. Every subscriber redraws via `useSyncExternalStore` (the same no-React-state-shape as `use-local-storage-enum.ts`). A top-of-stack only entry (`buildReopenWindowAction` returns `[]` on an empty stack) carries id `reopen-window`, description `"<name> — fresh shell in <session>"`, so `withShortcutHints` renders the effective combo on the row. On a `409` session-gone reopen the mirror pops too — the backend already dropped the record, so the entry would be a dead end.

**Session kills are unaffected**: Session names are stable across kills (tmux never renumbers sessions). Session kill/restore remain in `OptimisticContext`.

### Cross-Session Move: Compound Optimistic Update

The `executeMoveToSession` hook in `sidebar/index.tsx` combines two store actions (`killWindow` + `addGhostWindow`) for a single optimistic update. This is the only `useOptimisticAction` instance that performs a compound optimistic mutation (hiding in one session while inserting a ghost in another). The ref-based `lastMoveToSessionRef` stores `{ srcSession, windowId, optimisticId }` so `onAlwaysRollback` can reverse both operations even after the component navigates away.

### Server Capture Convention (Optimistic Actions)

The `server` argument that scopes a mutation to a tmux server is **always captured at user-event time**, never read from an ambient module-level global, never frozen at component mount. This is enforced both by the API client signature (every server-scoped function takes `server: string` as its first arg — see `tmux-sessions.md` → "Frontend Server Routing Contract") and by the React handler shape on every call site.

#### The two compliant capture shapes

**Shape A — explicit capture inside `useCallback`**: read `server` from `useSessionContext()` at component scope, list it in the callback's deps array, and pass it as the first argument to the action when the user-event handler fires:

```tsx
const { server } = useSessionContext();
const handleRenameSession = useCallback(() => {
  if (!renameSessionName.trim() || !sessionName) return;
  executeRenameSession(server, sessionName, renameSessionName.trim());
  setShowRenameSessionDialog(false);
}, [renameSessionName, sessionName, server, executeRenameSession]);
```

**Shape B — `server` threaded through the `useOptimisticAction` argument tuple**: extend the tuple's first slot to `string` and forward it inside `action`. This is the standard shape for hooks like `executeRenameSession`, `executeKillFromDialog`, `executeMoveToSession`, etc.:

```tsx
const { execute: executeRenameSession } = useOptimisticAction<[string, string, string]>({
  action: (srv, oldName, newName) => renameSession(srv, oldName, newName),
  onOptimistic: (srv, oldName, newName) => {
    lastRenameSessionRef.current = { server: srv, name: oldName };
    markRenamed("session", srv, oldName, newName);
  },
  onRollback: () => {
    const last = lastRenameSessionRef.current;
    if (last) unmarkRenamed(last.server, last.name);
  },
  ...
});
```

**Refs that bridge async callbacks** (e.g., `lastKillSessionRef`, `lastRenameSessionRef`, `killDialogServerRef`) snapshot `{ server, name }` together inside `onOptimistic`, so `onAlwaysRollback`/`onAlwaysSettled` can target the originating server even if the user has switched servers by the time the API resolves. Snapshotting the name without the server is a bug — rollback would invalidate the wrong server's overlay.

#### Optimistic overlays carry `server` (session-level)

`OptimisticContext` (`app/frontend/src/contexts/optimistic-context.tsx`) stores session-level entries with their originating `server` and filters by `(server, name)` at render time. The discriminated-union types reflect this:

```ts
type GhostEntry =
  | { optimisticId: string; type: "session"; name: string; server: string }
  | { optimisticId: string; type: "server"; name: string };

type KilledEntry =
  | { type: "session"; identifier: string; server: string }
  | { type: "server"; identifier: string };

type RenamedEntry = { type: "session"; identifier: string; newName: string; server: string };
```

API surface (session-level entries take `server` first; server-level entries are global):

| Method | Signature | Notes |
|--------|-----------|-------|
| `addGhostSession` | `(server, name) => optimisticId` | Session ghost |
| `addGhostServer` | `(name) => optimisticId` | Server ghost — global, no `server` arg |
| `markKilled("session", server, name)` | overload | Session kill |
| `markKilled("server", name)` | overload | Server kill — global |
| `unmarkKilled("session", server, name)` | overload | Mirror of `markKilled` |
| `unmarkKilled("server", name)` | overload | Mirror of `markKilled` |
| `markRenamed("session", server, name, newName)` | required `server` | |
| `unmarkRenamed(server, name)` | required `server` | |
| `useMergedSessions(real, currentServer)` | filter | Drops session-level overlays whose `server !== currentServer` |

`useMergedSessions` filters ghosts/kills/renames by `currentServer` before applying them. SSE reconciliation only inspects ghosts whose `server === currentServer` so the other server's pending state is left intact when the user switches servers and back.

**Window-store entries are NOT keyed by server** — windows cannot migrate across tmux servers (`MoveWindowToSession` operates within a single server, and there is no cross-server move API). The `windowId` (tmux `@N`) is unique per server, and `setWindowsForSession` is only ever called with data for the active server. Adding `server` to the window-store key would be defensive bookkeeping with no failure mode to defend against.

#### General rule: don't introduce ambient state for request parameters

Any value that scopes an HTTP request to a particular backend resource (server, project, account, tenant) MUST be passed as an explicit argument to the API call, captured at user-event time. Module-level mutable getters, refs read at fetch time, or context reads inside the action callback (rather than the handler) all create the same closure-race shape. If a value travels with a mutation, it travels in the call signature — period.

The regression test in `app/frontend/src/hooks/use-dialog-state.test.tsx` flips `SessionProvider`'s `server` prop between `openRenameSessionDialog("foo")` and `handleRenameSession()` and asserts the API call uses the post-flip server (`server-B`), proving the capture point is the handler invocation, not the dialog open.

## Design Decisions

### One folder-first New sheet with a level switch, not per-level dialogs
**Decision**: Tab, Group, and Workspace creation share one sheet whose primary input is the folder; the level is a switch inside it, names derive from the folder, and a live preview states the outcome. Chords and one-click `+` creates stay instant and never open it.
**Why**: names already derive from folders everywhere (tmux auto-names tabs; instant groups use `deriveNameFromPath`), so the folder is the real input and the name is an optional override. One grammar replaces three (name-only workspace dialog, instant group, instant tab) and the window-only at-folder dialog; keeping both pickers would duplicate the folder UI.
**Rejected**: Per-level dialogs (three grammars); a menu without a sheet (cannot pick folders); remembering the last level per opener (the opener names the intent).
*Introduced by*: 261030-6d2o-folder-first-new-sheet

### The sheet is presentational; `NewSheetHost` owns targets and create actions
**Decision**: `NewSheet` receives its target and reports `onSubmit`; a single layout-mounted `NewSheetHost` resolves the workspace/group/context folder, snapshots them per request, and runs the create action, opened through `new-sheet-context`.
**Why**: the opener seam must serve boards, host pages, and later split-button/per-group callers — `AppShell`-owned state would not reach them. Snapshotting keeps SSE ticks from moving the prefill under the user.
**Rejected**: Sheet state inside `AppShell`; reading live sessions inside the sheet.
*Introduced by*: 261030-6d2o-folder-first-new-sheet

### The optimistic create lifecycle lives once per level, in hooks
**Decision**: `useCreateGroup` / `useCreateTab` / `useCreateWorkspace` own ghost → API → rollback + toast for every opener; the group hook carries a one-in-flight guard that returns `false` on a refused call.
**Why**: the group lifecycle had been copied across `app.tsx`, the board page, and the sheet; a copy that could not see the others' ghost state stranded ghosts on a second submit. A boolean return lets the sheet keep itself open instead of dropping the submit.
**Rejected**: Per-opener `useOptimisticAction` copies; a guard that silently swallows (the user sees the sheet close and nothing happen).
*Introduced by*: 261030-6d2o-folder-first-new-sheet

### Name override is a button as well as a chord
**Decision**: The footer carries a visible `Name it…` button for Group/Workspace (mobile included) that opens the same override as `⌘↵`/`Ctrl+↵`.
**Why**: the chord alone left touch and pointer users unable to name a workspace from the palette's `Workspace: Create`.
**Rejected**: A hint-only footer; a permanently visible name field (puts a derived value on the primary path).
*Introduced by*: 261030-6d2o-folder-first-new-sheet

### Single-open registry over event-plumbing dismissal
**Decision**: `marker-pad.tsx` owns a module-scoped `activeMarkerPad` handle; opening any pad closes the currently registered one. A capture-phase document `pointerdown` listener remains alongside it.
**Why**: A strip press stops propagation, so a registry makes the single-open invariant independent of every event handler on the path. The codebase uses the same shape for row flyouts.
**Rejected**: Capture-phase outside dismissal alone, which leaves the invariant coupled to event plumbing; hoisting open state into React context, which would re-render unrelated rows.
*Introduced by*: 260830-imj9-marker-pad-spring-loaded-gesture

### One marker-pad chrome; the coarse entry is the strip
**Decision**: The marker pad has one popup chrome. A coarse-pointer tap on the 36 × 36px marker strip opens that same pad in click-menu mode.
**Why**: One chrome keeps one keyboard model, placement path, and test surface, while the 56px right-edge rail remains the sole coarse flyout trigger.
**Rejected**: A Marker row inside the row flyout card; leaving coarse pointers with only the command-palette path.
*Introduced by*: 260830-imj9-marker-pad-spring-loaded-gesture

### The pad names itself; the labels carry the selection

**Decision**: the pad's top-left reads `Marker`, stage columns are headed `1`/`2`/`3`, and the
highlighted cell tints its mode-row label and stage-column heading in the marker ink. The
`<mode> · <gloss>` header line is deleted.
**Why**: the top-left is where a reader looks for the name of the surface, and spending it on the
current value duplicated what the highlight ring already showed. Tinting the two labels states the
selection on the axes themselves, which also labels the previously unlabelled ordinal axis.
**Rejected**: keeping the value line and adding a separate title row, which costs a second line of a
pad that must fit a 160px sidebar; and labelling columns with the gloss words (`early`/`mid`/`done`),
which does not fit the cell width — the gloss is retained as the headings' accessible label instead.
*Introduced by*: 260830-hbsr-marker-track-and-pad-refinements

### Marker-pad width derives from the measured sidebar
**Decision**: `markerPadPopoverLayout(sidebarWidth)` computes popup width, cell pitch, and label-track width; the label track shrinks before a cell drops below 22px.
**Why**: The sidebar supports a 160px minimum, so a fixed 180px popup cannot remain inside its placement bounds.
**Rejected**: A fixed popup with horizontal scrolling; a portal outside the sidebar, which would separate the relative gesture from its row anchor.
*Introduced by*: 260830-imj9-marker-pad-spring-loaded-gesture

### The server record is the authority; the mirror exists only to gate the palette entry
**Decision**: `useRecentlyClosed(server)` keeps a per-server module-level `Map<string, ClosedWindow[]>` mirror (exported push/pop helpers) seeded from `GET /api/windows/closed` on mount, pushed from kill responses, and popped on reopen/dismiss/409 — a `useSyncExternalStore` React seam — but the server-side `{server}.closed/` ring stays authoritative.
**Why**: A client-only stack loses the record across reloads and cannot capture `@rk_win_web_<n>_root` (omitted from `ListWindows`); the mirror is the cheap way to gate the `Tab: Reopen closed` entry and render its description without a refetch per palette open, while the server keeps the record the toast's resume action must still resolve.
**Rejected**: Zustand slice in `store/window-store.ts` (the ghost/kill/rename overlay is window-shaped, not ring-shaped, and a module-scope map is cheaper); re-fetching the ring on every palette open (the gate would flicker).
*Introduced by*: 260829-11t0-reopen-closed-tab-recently-closed-stack

### Window-switch feedback stays optimistic

**Decision**: The heading and URL follow the intended tab while a bounded selection overlay holds the route. An eligible terminal switch shows a full mask after the threshold and a waiting status for a confirmed switch without a counted receipt at 5 s. The [terminal paint lifecycle](/hexokit/ui/terminal.md#confirmation-gated-motion) governs the mask.

**Why**: The route acknowledges the user's selection immediately, and the mask keeps the outgoing bytes out of view while the destination redraws.

**Rejected**: Pessimistic navigation and a dimmed overlay.

*Introduced by*: 260715-38kg-window-switch-confirmed-motion, 261204-xnz4-switch-mask-byte-lift-socket-probe

### Settings mounts at `AppLayout`
**Decision**: The Settings overlay and its `SettingsDialogContext` mount once at the persistent `AppLayout` layer. Instance display-name delivery lives in a separate root-mounted `InstanceNameProvider` (in `RootWrapper` beside `InstanceAccentProvider`), not in `SettingsDialogContext`.
**Why**: `AppShell` is server-scoped (assumes non-null `currentServer` throughout `app.tsx`), so mounting there would leave the dialog unavailable on `/board/$name`, which renders inside `AppLayout` without `AppShell` — and board coverage is the whole point of the every-page mount. Three display surfaces plus the dialog editor need one live-updating `{hostname, instanceName}` state — the exact fetch-once + optimistic-set + multi-surface-repaint shape `InstanceAccentProvider` already established; keeping it out of the chrome-only `SettingsDialogContext` avoids mixing chrome state with instance data and keeps the provider above the `RootTopBar` consumers anyway.
**Rejected**: mounting at `AppShell` (dead on boards); a module-level name cache (no reactivity path for the dialog's live edit); putting the name pair in `SettingsDialogContext` (mixes chrome and instance data).
*Introduced by*: 260723-o7q8-settings-dialog

### The restart confirm shares the off-confirm's shell
**Decision**: extract the one-shot status fetch + apps-list rendering from `gui-off-dialog.tsx` into a shared shell consumed by both `GuiOffDialog` and the new `GuiRestartDialog`; the restart dialog mounts once at AppLayout behind a `GuiRestartRequest` context.
**Why**: the same destructive-action grammar (list what dies, confirm) for a second consumer; a context-mounted single dialog is how the off-confirm already reaches both the palette and the settings seam.
**Rejected**: parameterizing `GuiOffDialog` with mode props (two unrelated POST paths in one component); a second copy of the fetch/apps rendering.
*Introduced by*: 260910-pp6o-gui-desktop-picker

### Dialog theme control embeds the shared picker core, never dispatches the modal
**Decision**: The dialog's theme surface renders the shared `ThemePickerList` core inline (mode buttons above it, `setTheme()` wiring underneath), rather than dispatching the `"theme-selector:open"` event to reuse the top-bar `ThemeSelector` modal. Checkmark placement is a core prop (`checkedIds`): the dialog checks both preferred slots at once, the modal checks only its open-time active theme.
**Why**: `ThemeSelector` is mounted only inside `AppShell` (`app.tsx`), so the event has no listener on `/board/$name` — the dialog's core every-page-mount promise — and dispatching it would stack a modal on a modal (both `z-50`, Escape-handler interference). The shared core keeps the two surfaces drift-proof while `setTheme(id)` keeps owning slot updates + the partial-merge POST + localStorage sync. The dual-slot check preserves the one thing per-mode controls showed that a single active check would lose; the modal's contract stays unchanged.
**Rejected**: dispatching `theme-selector:open` from the dialog (dead on boards, modal-on-modal stacking); moving the `ThemeSelector` mount to `AppLayout` (a behavior change to an unrelated surface); two plain `<select>`s per mode (no search, swatches, or preview — the picker core provides all three with the same wiring); dual checks in the modal too (an unrequested modal behavior change).
*Introduced by*: 260819-qkow-settings-inline-theme-picker

### Agents is a curated tab over the gig and fab CLIs, not a registry-table extension
**Decision**: Settings > Agents uses `/api/gig/*` for presets, the machine default, roles, CLIs and models. Dispatch uses the `dispatch.*` keys from `/api/fab-config`. All settings uses the `internal/settings` registry for HexoKit's own `config.yaml`. The Agents tab fetches its data on each mount, and Dispatch renders independently of gig availability.
**Why**: the config homes have different owners and write paths (the registry serializer, gig's CLI with its layered preset validation, the `fab config` CLI with its comment-preserving writes) — one tab per surface keeps provenance honest and Constitution IV's single settings surface intact; no cache because gig, fab-kit and the user's shell write the same files (Constitution II, external writes win); the install line is the actionable state, since every preset control needs gig.
**Rejected**: a second settings dialog or page (Constitution IV); merging gig or fab keys into the All-settings table (separate owners, separate sources); keeping the fab-backed agent controls beside the gig ones (they edit config no agent reads); an "Open config in the code tile" footer link (no seam opens an arbitrary absolute path).
*Introduced by*: 261030-wf1x-fab-system-config-agents-tab

### Preset management has one editor
**Decision**: The chooser offers `inherit`, the presets and `none` — one choice per entity (tab, group or workspace) — and links to the editor through the header gear, the pinned **Manage presets…** footer and the `,` key. Role-level and preset management live in Settings > Agents.
**Why**: A card is a quick-action surface; the effective result of a choice is already named by the entry descriptions and the card line, and a second place to edit roles would let the two surfaces drift.
**Rejected**: Showing each preset's per-role resolution in the chooser (duplicates Settings > Agents and makes the popover tall on phones); a free-text name field (invites unknown names the card line then marks `(unknown)`).
*Introduced by*: 261124-hsob-agent-preset-card-controls

### Rename and Duplicate use the preset editor header

**Decision**: Rename and Duplicate render their forms in the editor header in place of the action buttons. The submit buttons read **Save** and **Create copy**. Duplicate carries over the source description.

**Why**: The edit stays at its trigger and the list and editor keep their positions. Rename follows the inline naming pattern used by tab headings.

**Rejected**: Relabeling the submit buttons on a bar above the grid still shifts the content and places the input away from its trigger.

*Introduced by*: 261204-rkqd-preset-editor-quiet-select-header-forms

### One chooser serves all three scopes
**Decision**: the tab chooser is the same `AnchoredAgentPresetChooser` as the group and workspace ones, differing only by `kind` and by the inherit ladder it describes (tab adds the group rung); a tab's own preset is a one-off for that tab and the spawn dialog never preselects it for a new tab.
**Why**: the three scopes behave identically, so a user learns one control; a new tab is a new scope that inherits through group and workspace, so propagating one tab's pick to the next would be a hidden carry-over.
**Rejected**: a tab-specific popover (two shapes for one control); preselecting the current tab's preset in the spawn dialog (a one-off would leak into new tabs).
*Introduced by*: 261202-ey33-settings-choosers-through-gig

### Selecting a preset and defining a preset are separate places
**Decision**: The Machine default dropdown selects through `gig preset use` or `use --clear`. The Presets section owns preset definitions. Built-in presets are read-only and **Duplicate as custom** can create an editable copy when gig accepts the source.
**Why**: one editor per preset keeps every choice a name and every definition inspectable, and the dropdown cannot change what a preset contains.
**Rejected**: Editing built-in presets in place. A form-wide Save button adds a step to ordinary field edits. A confirm adds a step to picking a reversible machine default.
*Introduced by*: 261124-arq5-agent-preset-settings-editor

### The editor writes whole presets and shows gig's refusal inline
**Decision**: Each field edit builds a whole-preset put from the editor document. Editable controls lock while a write is pending. A gig refusal leaves the document intact and displays the original message at the reported field, with the sending control as fallback.
**Why**: Two edits built from the same whole-preset body can overwrite one another. The error location matches gig's validation of the complete document, including effects that extend beyond the sending control.
**Rejected**: per-field `set`/`unset` writes; optimistic edits against a stale definition; HexoKit-side mirrors of gig's validation rules.
*Introduced by*: 261202-ey33-settings-choosers-through-gig

### Unknown saved roles are repaired in one put

**Decision**: The editor preserves unknown settings in ordinary writes and offers explicit Remove or Move choices for each unknown row. Apply commits the repairs together through `gig preset put`. Ordinary field edits commit as they are made.

**Why**: gig validates the complete preset on every write. Staging all repairs together lets users resolve several unknown keys and confirm which saved settings to keep.

**Rejected**: Silently dropping unknown keys discards saved settings. A fixed role mapping covers a single rename and misses unregistered roles. Locking the form based on unknown keys duplicates gig's validation. Immediate per-row writes leave other unknown keys in the body when several rows need repair.

*Introduced by*: 261205-d6w2-preset-editor-unknown-role-rows

### The editor owns its preset document

**Decision**: The editor reads the document once per open and replaces it with each successful put reply. New, Duplicate and Rename seed the resulting editor from their write reply.

**Why**: gig returns the stored document with the resolved values needed to redraw the editor. Reusing it keeps an edit or duplicate to two gig calls, including the preset list refresh.

**Rejected**: Re-reading the preset on list updates or combining the list and editor reads into one screen-shaped endpoint.

*Introduced by*: 261204-gaym-preset-editor-new-contract

### Effort choices come from gig

**Decision**: The effort control uses the open preset document's `options.<role>.efforts`.

**Why**: gig builds the effort list with the same resolver and rules it uses to accept or refuse a write, including the role's inherited model.

**Rejected**: Recomputing effort choices from the pinned model's cached efforts or the CLI capability list in the editor.

*Introduced by*: 261204-gaym-preset-editor-new-contract

### The role model cell is an inherit-first native select
**Decision**: the per-role model cell is a native `<select>` built from a kind-tagged option list — inherit (unset) first, then the models gig lists for the row's effective CLI, a non-offered saved value, and `Custom…` for free text.
**Why**: a `<datalist>` is filtered by its input's text, so once a model was saved only that model was listed; a select always shows everything. Inheriting what gig resolves is the shape that moves with model releases, so inherit is the visible first choice and pins are an explicit act. The builder keeps option order and commit semantics fixed when the renderer changes (a searchable list for CLIs with hundreds of models).
**Rejected**: keeping the datalist and clearing it on focus (still browser-filtered, hides the saved value); a custom combobox before any CLI reports a long list.
*Introduced by*: 261117-f83n-role-model-cell-inherit-list

### Settings uses a search parameter

**Decision**: `?settings=` addresses the overlay on the current route. `SettingsDialogContext` is the shared reader and writer.
**Why**: Settings links, reload and Back work with the current route and live chrome in place. The fixed route set keeps `settings` available as a tmux server name.
**Rejected**: A dedicated `/settings/$tab` route shadows a server name and unmounts the underlying page. Local state cannot provide shareable links or browser history.
*Introduced by*: 261203-3n73-settings-full-stage-deep-links

### Settings fills the stage

**Decision**: The overlay covers the route content and sidebar and reserves space for the host strip, top bar and status bar.
**Why**: The stage fits the wide preset editor and keeps the real chrome visible for theme, font and strip previews.
**Rejected**: A width-capped shared Dialog constrains the preset editor. A viewport overlay covers the chrome used for previews.
*Introduced by*: 261203-3n73-settings-full-stage-deep-links

### Topic groups carry storage marks and rails

**Decision**: Use treatment C from the settings scope study. Keep related settings in topic groups and show storage scope through a mark and rail in the left margin. [Settings scope study](../../../wiki/settings-scope-studies.html)
**Why**: Settings about the same task stay together. Distinct shapes and rails identify where each value lives, including when neighboring settings use different stores.
**Rejected**: Named headings by store split a topic across sections. Per-row tags repeat the same wording down a run.
*Introduced by*: 261205-5n1y-settings-scope-margin-marks

### The Settings scope strip owns its transient filter

**Decision**: The scope strip's native buttons are the sole controls for the spotlight. This is the user's exception to Constitution V for this filter. Its selection lives in the open dialog body.
**Why**: The filter changes row opacity and leaves settings values and controls available. Its lifetime is the open dialog, with no stored state or URL parameter.
**Rejected**: Command-palette entries or a persisted or URL-addressable scope selection.
*Introduced by*: 261205-5n1y-settings-scope-margin-marks

### Settings addresses point to places

**Decision**: Addresses identify tabs, settings, editors or the blank New form. Rename, Duplicate and Delete are one-shot intents owned by the target editor. Model refresh is a one-shot intent consumed by the Agents tab.
**Why**: Shared links and reloads open an inspectable place. Forms and confirms own validation and commit for preset mutations.
**Rejected**: Encoding preset action verbs in the URL couples replayable navigation to transient editing and confirmation state.
*Introduced by*: 261203-3n73-settings-full-stage-deep-links

### Preset list selection updates the address in place

**Decision**: List selection uses an opt-in quiet address update. Explicit opens and write completions use the ordinary arrival path.

**Why**: A named preset stays addressable on reload and through shared links. The quiet option lets the list retain focus and scroll while other callers continue to request arrival behavior.

**Rejected**: Arrival on every row selection pulls focus and scroll into the editor. Component-local selection loses the chosen preset on reload or when sharing the address.

*Introduced by*: 261204-rkqd-preset-editor-quiet-select-header-forms

### Arrival scroll reset depends on tab and target

**Decision**: A tab-top request, an open or tab switch, or an arrival with an absent anchor resets scroll to the panel top. A same-tab arrival with a present target scrolls from the current position.

**Why**: A write completion can reveal the resulting editor directly. The reset gives tab-top requests and missing targets a predictable starting point.

**Rejected**: Resetting on every arrival makes same-tab completions jump to the top first. Resetting only on a tab change breaks tab-top requests and the missing-place fallback.

*Introduced by*: 261204-rkqd-preset-editor-quiet-select-header-forms

### Named presets use the singular section

**Decision**: A preset editor uses `agents/preset/<name>`. The list and creation form use `agents/presets` and `agents/presets/new`. The `agentPresetAddress` builder maps an absent name or the reserved opt-out `none` to the list.
**Why**: The grammar can address a real preset named `new` and gives in-context links a stable fallback.
**Rejected**: Putting both preset names and the New form under `agents/presets/<item>` makes `new` ambiguous.
*Introduced by*: 261203-3n73-settings-full-stage-deep-links

### Chord semantics: settings-open toggles, shortcuts-overlay switches then toggles
**Decision**: `settings-open` is a plain toggle, matching the top-bar gear: closed → open on General; open on any tab → close. `shortcuts-overlay` is three-state (closed→open on Shortcuts; open-on-Shortcuts→close; open-elsewhere→switch to Shortcuts).
**Why**: The same chord that opens Settings should dismiss it, as the gear does. Switch-not-close on the shortcuts chord's third state: a user pressing "show me shortcuts" while looking at Appearance wants shortcuts, not a closed dialog.
**Rejected**: keeping `settings-open` a pure opener per the macOS ⌘, convention (a re-fire did nothing, leaving Escape or the gear as the only ways out); close-on-any-tab for the shortcuts chord (punishes the switch intent).
*Introduced by*: 260818-bncw-tabbed-settings-dialog

### Curated tabs and the full registry list
**Decision**: General, Appearance, Agents and Shortcuts are curated views. All settings exposes the full visible registry. Keys that appear in both views use one dialog-level state seam.
**Why**: the VSCode settings-UI/settings.json model the user chose — palatable curated controls plus an exposes-everything surface that future registry keys join for free; one state seam makes duplication drift-proof.
**Rejected**: replacing General/Appearance with the flat list (loses the curated UX); a yaml view (browser never sees file bytes — a client-side rendering is a second serializer that drifts and drops comments; serving/writing raw bytes is forbidden backend surface; the omit-when-default file is near-empty so it cannot expose the full set of settings).
*Introduced by*: 260823-5r41-settings-pane-live-apply

### Window kill state is keyed by `windowId`, not index
**Decision**: Optimistic window-kill state lives in the Zustand window store keyed by the tmux `@N` `windowId` (immutable, never renumbered), not by the window's numeric index.
**Why**: tmux renumbers window indices when a window is killed, so index-keyed kill state suppresses the *next* window that slides into the killed index — an index-collision bug that is invisible until SSE reconciles.
**Rejected**: tracking kill state by numeric index; an explicit `confirmKill` action (SSE absence already removes the entry).

### `server` is captured at user-event time, never read ambiently
**Decision**: Every server-scoped mutation takes `server` as an explicit first argument, captured when the React handler fires (Shape A or Shape B in § Server Capture Convention); refs that bridge async callbacks snapshot `{ server, name }` together.
**Why**: Dereferencing live state at fetch time retargets the request whenever the user switches servers between intent and dispatch — most commonly via Cmd+K's near-instant server switcher between opening a rename dialog and pressing Enter. The optimistic overlay hides the bug until SSE reconciles (~2–5 s later), so it surfaces as random renames/kills landing on the wrong server with a flicker on rollback.
**Rejected**: a module-level closure (`_getServer`) wired to `serverRef.current`; refs read at fetch time; context reads inside the `action` callback rather than the handler; snapshotting a name without its server.

### The spawn-agent busy label is indeterminate
**Decision**: The spawn-agent dialog shows one indeterminate busy label (`LogoSpinner` + "Spawning: worktree → window → agent…") with no per-step progression.
**Why**: The spawn endpoint is synchronous and emits no per-step events, so there is nothing to drive a stepper.
**Rejected**: streaming per-step progress (needs a new SSE/long-poll seam, out of proportion for the feature).

### Ghost reconciliation is set-difference, not count-based
**Decision**: `setWindowsForSession` reconciles ghosts by set difference — `newIds = incomingIds − priorKnownIds`, removing each ghost (oldest first) whose `snapshotWindowIds` contains none of `newIds`.
**Why**: Concurrent creates and deletes in the same SSE tick keep the counts consistent while the identities differ, so identity comparison is the only one that survives them without false positives.
**Rejected**: count-based ghost reconciliation.

### The worktree field carries no pre-filled name
**Decision**: The spawn-agent dialog's Worktree input is blank by default, carrying only the placeholder `auto-named (e.g. swift-fox)`; a blank value lets `wt` auto-name.
**Why**: `wt` exposes no name-suggest seam, so any pre-filled value would have to be generated locally.
**Rejected**: reimplementing `wt`'s name generator in the frontend (constitution §III).

### Overlay presence is a count, not a focus read
**Decision**: A module-level counter of mounted occluding overlays (per kind) with a synchronous subscription is the single "an overlay is open" signal (§ Overlay Presence); every modal-class surface registers through `useOccludes` while open.
**Why**: Focus is stolen by iframes and native views exactly when the signal is needed, so a focus read lies; nested modals (a create dialog over a detail sheet, a confirm inside the quake drawer) need a count, not a boolean, to stay correct until the last one closes; module state needs no provider above the independently mounted palette, dialog, drawer and toast trees and is readable from non-React bridge code.
**Rejected**: an `activeElement`/focus read (stolen by embedded frames); scraping `[role="dialog"]` from the DOM (misses the screen-break layer and the mobile drawer's backdrop, matches transient popovers that carry the role, double-counts nested dialogs); a React context (needs a provider spanning trees that mount separately).
*Introduced by*: 260916-ter5-overlay-presence-registry

### Click-opened menus register `transient`; hover surfaces register nothing
**Decision**: Every click-opened menu, dropdown, popover, and context menu that can overlap a tile registers `useOccludes("transient", open)` while open, and the native engine's hide signal is `isOccludingOpen()` — modal + transient counts. Tooltips (`tip.tsx`) and hover-opened flyout cards (`sidebar/row-flyout-card.tsx`) register nothing, and the native view is simply HIDDEN while an occluding overlay is open (the modal rule, extended).
**Why**: A native `WebContentsView` is composited above the SPA's DOM, so an open menu over a web tile paints UNDERNEATH the page and is unusable — the same defect class as a dialog, so the same hide rule applies. `modal` keeps its blocking-page semantic and `transient` is the menu class by design; registering menus as `modal` would mislabel them for every future modal-kind consumer. Hover-triggered surfaces are excluded because hiding the native view on every hover would flicker the page — a tooltip or flyout appears and disappears with pointer movement.
**Rejected**: Registering menus as `modal` (semantically wrong — the kind would lie to future consumers); snapshot-swapping the guest for a static `capturePage` image while a menu is open (rejected — hide-and-restore is simpler and already proven by the modal path); hiding on tooltips/hover cards (hover flicker).
*Introduced by*: 260925-ckpm-web-tile-native-retention-fixes

### Toasts live over chrome
**Decision**: On desktop the toast stack anchors bottom-right over the status bar's right end; on mobile it stays at the stage's bottom-right corner; toasts never register as an overlay.
**Why**: A toast is not modal-class — hiding a native web view for 4 s on every notification would be wrong — and clipping the view around a toast reflows the page. Every part of the top bar is interactive, so a toast there blocks the overflow chevron, the gear or the rename heading for its whole life (the `top-bar-overflow.spec` chevron hit-test is the contract). The status bar's right end is the least interactive chrome; the toast straddles a few pixels into the stage there, the cheapest overlap available. Mobile has no status bar and no native view, so the stage corner costs nothing.
**Rejected**: top-right over the top bar (blocks the right cluster); the top bar's center (the rename heading and switcher live there, and the center collapses below `sm`); registering toasts as `modal`; clipping the view around the toast.
*Introduced by*: 260916-ter5-overlay-presence-registry

### Self-owned `instance_name` with cached peer copies
**Decision**: Only a host itself edits its `instance_name` (`config.yaml`); other hosts only edit a peer's URL and cache the peer's `name` in `hosts.yaml`/`hosts.json` from `/api/health`, refreshing it automatically on probe when collision-free.
**Why**: Eliminates the split-brain between daemon `instance_name` and local registration labels, mirrors the existing self-owned `instance_color` model, and keeps offline titlebar rendering and instant `xk --host <name>` CLI resolution fast with zero extra network calls.
**Rejected**: Letting every client maintain its own local alias override for every remote host (creates drift and two competing "Name" settings in the UI); removing `name` from `hosts.yaml` entirely (would break `xk --host <name>` and offline display).
*Introduced by*: 261215-eq86-settings-hosts-self-owned-identity

### Retire `HostActionsPopover` and make Settings → Hosts the single canonical host manager
**Decision**: Delete `HostActionsPopover`, make clicking the active host square in the titlebar a no-op, route `HostMenu`'s `+ Add Host…` and palette host actions into Settings, and expose self + inline `HostSwatchPopover` + unified `Edit` directly in `Settings → Hosts`.
**Why**: Restores Constitution Principle IV (single canonical Settings surface) and eliminates the inverted authority where transient top-bar popovers could perform edits Settings could not.
**Rejected**: Keeping `HostActionsPopover` alongside full CRUD in Settings (duplicates UI and leaves split-brain entry points); moving `This host` networking into `General` (breaks the `Link new host` ↔ `Built-in Tailscale` co-location and bloats `General`).
*Introduced by*: 261215-eq86-settings-hosts-self-owned-identity
