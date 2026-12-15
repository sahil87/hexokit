# Intake: Settings → Hosts, Self-Owned Host Identity, and Titlebar Popover Retirement

**Change**: 261215-eq86-settings-hosts-self-owned-identity
**Created**: 2026-12-15

## Origin

Initiated from a `/fab-discuss` exploration comparing the current `Settings → Remote` panel against the Desktop Shell titlebar's active-square popover (`HostActionsPopover`), followed by three interactive mock iterations in `docs/wiki/settings-hosts-studies.html` rebased onto `main` (`45ce76eb2`, including `#1399` daemon autostart, `#1400` Connections in Remote, `#1401` Link new host, `#1403` Two-Row Desktop Chrome, and `#1405` PR watch).

> User prompt & settled decisions:
> - **Direction A**: Rename `Settings → Remote` to `Settings → Hosts`; keep visual styling (`Host color` full grid + `Titlebar` strip appearance) in `Settings → Appearance`.
> - **Q1**: Put `Hosts in this app` (all registered hosts, **including self**) FIRST at the top of `Settings → Hosts`, followed by `This host` and `Connections`.
> - **Q2**: Replace `Configure host` on non-self rows with `Switch to Host`. Keep `Edit` on self (`Name` + `URL`) and `Edit URL` on non-self rows.
> - **Q3**: Make the self row's color square inside `Settings → Hosts` clickable to open the quick inline color picker (`HostSwatchPopover`).
> - **Q5**: Remove `Identity` (`Instance name` + `SSH host`) from `Settings → General`. Unify `instance_name` into self's `Edit` action, and move `SSH host` (`ssh_host`) to be the **last** setting under `Hosts → This host`.
> - **Q6**: Keep `This host` and `Connections` inside `Settings → Hosts` (`General` retains `Daemon`, `Behaviour`, and `Notifications`).
> - **Q7a / 7c**: In browser mode, render a leading `THIS HOST` row above peer hosts (clickable swatch, `Edit` for `instance_name` with read-only URL, `Copy`, no `Remove`). Route `HostMenu`'s `+ Add Host…` into `Settings → Hosts` (opening the unified Add host flow).
> - **Q8**: Only the **self** host owns its own `instance_name` (exact parallel to `instance_color`). Other hosts cannot be locally renamed from the UI — host A only edits host B's URL and caches host B's `name` in `hosts.json`/`hosts.yaml` from `/api/health` for offline display and `xk --host <name>` CLI resolution.
> - **Active-square popover**: Retire `HostActionsPopover` completely. Clicking the active square in the titlebar host strip is a **no-op** (squares strictly switch background hosts and drag-to-reorder).
> - **Command palette**: Route `Host: Change Color…` → `Settings → Appearance → Host color`, and `Host: Edit…` / `Host: Remove…` → `Settings → Hosts`.

## Why

1. **Inverted authority between popovers and Settings**: Today, `HostActionsPopover` (the popup on the active host square in the titlebar) and `HostMenu` are the *only* places in the app where you can edit a host's name/URL or remove the active host — `Settings → Remote` hides the active host and has no Edit action at all. Everywhere else in HexoKit (Constitution Principle IV), Settings is the canonical surface.
2. **Wrong abstraction ("Remote" + hiding self)**: `Settings → Remote → Other hosts` displays `Sahils-MacBook-Pro.local LOCAL` under "Remote" and filters out `self` (`shellServers.filter((s) => !isSelfHost(s))`), making an app-scoped list (`hosts.json`/`hosts.yaml`) appear to mutate whenever you switch hosts and preventing you from managing the active host inside Settings.
3. **Split-brain host identity**: A host's name lived in two conflicting places — daemon `instance_name` in `General → Identity` (`config.yaml`) and local registration `name` in `hosts.json`/`hosts.yaml` (edited via the top-bar popover) — while `instance_color` was already self-owned by each host's `config.yaml` and cached by peers. Unifying `instance_name` under the same self-owned model eliminates local-alias drift and clears `Identity` out of `General`.
4. **Redundant titlebar popup**: Once `Settings → Hosts` holds full host CRUD (including self, inline swatch picker, Edit, Remove, Add, Link) and `Appearance` holds full Host Color + Titlebar strip styling, `HostActionsPopover` on the active square becomes redundant clutter.

## What Changes

### 1. Settings Tab Rename (`Remote` → `Hosts`) & Address Compatibility
- Update `app/frontend/src/lib/settings-address.ts`:
  - Replace `"remote"` with `"hosts"` in `SETTINGS_TABS` (`["general", "appearance", "agents", "hosts", "shortcuts", "all"]`).
  - Update `SETTINGS_PLACES`:
    - `hosts: { tab: "hosts" }`
    - `hostsList: { tab: "hosts", section: "list" }` (and `addHost: { tab: "hosts", section: "list", item: "add" }` to open the Add host form directly when routed from `HostMenu`)
    - `hostsThisHost: { tab: "hosts", section: "this-host" }`
    - `sshHost: { tab: "hosts", section: "ssh-host" }` (moved from `general`)
    - `mcp: { tab: "hosts", section: "mcp" }`
    - `openaiMcp: { tab: "hosts", section: "openai-mcp" }`
    - Remove `instanceName` from `SETTINGS_PLACES` (no longer a row in General).
  - Preserve backwards compatibility in `parseSettingsAddress`: map legacy `tab === "remote"` to `tab: "hosts"`, remapping `section === "other-hosts"` → `"list"` and keeping `"this-host"`, `"mcp"`, `"openai-mcp"` intact. Also map legacy `"general/ssh-host"` → `SETTINGS_PLACES.sshHost` and `"general/instance-name"` → `SETTINGS_PLACES.hostsList`.
- Update `app/frontend/src/components/settings-dialog.tsx`:
  - Tab label `"Hosts"` (was `"Remote"`).
  - Update `app/desktop/src/main.ts` `hosts:configure` to pass `{ settingsTab: "hosts" }`.

### 2. Settings → General Cleanup
- In `app/frontend/src/components/settings-dialog.tsx` (`GeneralPanel`):
  - Remove the `Identity` topic (`Instance name` and `SSH host` inputs).
  - Keep `Daemon` (`DaemonAutostartRow`), `Behaviour` (`Auto-name tabs`, `PR watch`, `Easter eggs`, `Anonymous usage telemetry`, `Show What's new announcements`), and `Notifications` (`NotificationsControl`) unchanged.
- Update `app/frontend/src/components/open-button.tsx` (and any other caller of `SETTINGS_PLACES.sshHost`) — since `SETTINGS_PLACES.sshHost` now points to `{ tab: "hosts", section: "ssh-host" }`, links automatically land on `Hosts → This host → SSH host`.

### 3. Settings → Hosts Layout & Full Host Directory (Including Self)
- Reorder sections inside `SettingsRemotePanel` (can stay in `settings-remote-panel.tsx` or rename/re-export cleanly without unnecessary churn):
  1. **Section 1 (top)**: **`Hosts in this app`** (shell, app-scoped hexagon rail) / **`Hosts`** (browser, host-scoped purple rail), anchored at `SETTINGS_PLACES.hostsList`.
  2. **Section 2 (middle)**: **`This host (<displayName>)`** (host-scoped purple rail), anchored at `SETTINGS_PLACES.hostsThisHost`. Use friendly `displayName` (`instanceName || hostName`) in the heading rather than raw FQDN; show raw hostname/FQDN only as subtle context if it differs.
  3. **Section 3 (bottom)**: **`Connections`** (`MCP endpoint` + collapsible `ChatGPT connector`).
- **Include self in the hosts list**:
  - **Desktop shell**: Remove `.filter((s) => !isSelfHost(s))` — list every host in `shellServers`, marking the active entry with `isSelf: true` and rendering a `THIS HOST` badge + subtle accent-tinted card border.
  - **Browser mode**: Prepend a `self` row (`isSelf: true`, `name: displayName`, `url: window.location.origin`, `transport: deriveShellTransport(window.location.origin)`, `accentColor: currentColor`, `reachable: true`) above the `hosts.yaml` peer rows.
- **Row actions**:
  - **Self row**:
    - **Color square** is an interactive button that toggles a compact `HostSwatchPopover` anchored to the square, editing `instance_color` via `useInstanceAccent().setColor`.
    - **`Edit`** button opens the Edit modal with **Host name** (edits `instance_name` on this host's `config.yaml` via `setInstanceName`, and in desktop shell also syncs the shell's cached label via `renameShellHost`) and **URL** (editable in desktop shell via `setShellHostUrl`; read-only with `"Current browser origin"` note in browser mode).
    - **`Copy`** button copies the URL.
    - **`Remove`** button (desktop shell only, when `showRemove` is true) with inline confirmation — removes the active host from the app and switches away. (Omitted on self in browser mode.)
    - No `Switch to Host` button on self.
  - **Non-self row**:
    - Color square is display-only.
    - **`Switch to Host`** button (replaces `Configure host`):
      - In desktop shell: switches directly to that host via `switchShellHostEntry(item.id)` / `switchShellServer(item.id)` (does not force `?settings=remote`).
      - In browser mode: `<a href={safeOpenUrl} target="_blank" rel="noopener noreferrer">Switch to Host</a>`.
    - **`Edit URL`** button opens the Edit modal with **Host name** displayed read-only (`disabled`, helper text: `"Owned by <name> — switch to that host to rename it."`) and **URL** editable:
      - In desktop shell: saves via `setShellHostEntryUrl` (or `setShellHostUrl` fallback).
      - In browser mode: saves via `updateHostUrl({ name: item.name, url: origin })`.
    - **`Copy`** button copies the URL.
    - **`Remove`** button with inline confirm.
    - Existing drift banner (`Canonical URL: …` + `Use this URL`) remains intact.
- **Add / Link forms**:
  - Keep `Check reachability`, `+ Add host` (with `/api/health` probe preview), and `Link new host` (`Run on remote machine` / `Run over SSH`).
  - When Settings opens with `SETTINGS_PLACES.addHost` (`hosts/list/add`), automatically expand the `+ Add host` form (one-shot on arrival, so `HostMenu`'s `+ Add Host…` lands directly in the unified Add flow).
- **`This host` section — move `SSH host` last**:
  - Place the `SSH host` (`ssh_host`) `TextSetting` row (anchor `SETTINGS_PLACES.sshHost`) as the **last** row inside `This host` (after `Advanced` and `Peers on <host>` when shown).

### 4. Self-Owned `instance_name` Sync Across Peers (Backend + Desktop Shell)
- Preserve `name` in `hosts.yaml` / `hosts.json` as a **derived/cached** copy of each host's `instance_name` (or short `hostname` fallback), never a user-editable local alias in the UI:
  - **Desktop Shell (`app/desktop/src/main.ts` + `app/desktop/src/hosts.ts`)**:
    - During `hosts:check` (when `pingServer` succeeds and reports `ping.instanceName || ping.hostname`) and when a host's health/name is observed, refresh the cached `name` in `hosts.json` + `hosts.yaml` if it changed (skipping on collision / preserving uniqueness via `sanitizeYamlHostName`).
    - When `self` is renamed via Settings → Hosts `Edit`, the SPA calls `setInstanceName(trimmed || null)` (updating `config.yaml`) and in desktop shell also calls `renameShellHost(self.id, nextDisplayName)` so `hosts.json` / `hosts.yaml` and the titlebar nameplate update immediately without waiting for the next ping.
  - **Go Backend (`app/backend/internal/hosts/probe.go` & `store.go`)**:
    - Extend `CheckResult` / `CheckAndAutoSwitch` (or a dedicated safe cache-refresh step inside `CheckAndAutoSwitch`) so when a reachable peer reports a derived name (`DeriveName(info)`) differing from its stored `hosts.yaml` name and no name collision exists, `hosts.yaml` refreshes the cached name atomically in place (preserving URL, `canonical_url`, and entry order). On collision, keep the existing name unchanged.

### 5. Titlebar Host Strip & Command Palette Cleanup
- **Retire `HostActionsPopover`**:
  - Delete `app/frontend/src/components/desktop-shell/host-actions-popover.tsx` and its unit test `host-actions-popover.test.tsx`.
  - In `app/frontend/src/components/desktop-shell/host-squares.tsx`:
    - Clicking the active host square is a **no-op** (remove `onOpenActions`, `Shift+F10`/`ContextMenu` actions trigger, and active-square action tooltip copy). Background squares still switch hosts on click, hover still previews in nameplate, and drag/keyboard reorder (`⌥←`/`⌥→`, arrow keys, digits 1–9) still work identically.
  - In `app/frontend/src/components/desktop-shell/shell-hosts-context.tsx` and `app/frontend/src/lib/shell-strip.ts`:
    - Remove `HostActionsPopover` mounting, `ActionsState`, `openActions`, and `HOST_ACTIONS_OPEN_EVENT` / `HOST_EDIT_OPEN_EVENT` / `HOST_REMOVE_OPEN_EVENT` custom events.
- **Keep `HostSwatchPopover`**:
  - Retain `app/frontend/src/components/host-swatch-popover.tsx` for the self row's clickable color square in `Settings → Hosts` and for `SwatchPopover` (`hostColorSet`).
- **Update `HostMenu` (`app/frontend/src/components/desktop-shell/host-menu.tsx`)**:
  - Clicking `+ Add Host…` closes the menu and calls `openSettings(SETTINGS_PLACES.addHost)` (routing into the unified Add/Link host surface in `Settings → Hosts` instead of mounting the bare URL-only `HostFormDialog`).
  - Hover Edit pencil in `HostMenu`: for **self**, edits Name (`instance_name` + shell sync) + URL; for **non-self**, edits URL only (matching Q8).
- **Update Command Palette (`app/frontend/src/hooks/use-global-palette-actions.ts` & `app/frontend/src/lib/palette/remote.ts`)**:
  - `Settings: Remote` → `Settings: Hosts` (`id: "settings-hosts"`, opens `SETTINGS_PLACES.hosts`).
  - `Host: Change Color…` → `openSettings(SETTINGS_PLACES.hostColor)` (works in both shell and browser, or gated consistently — routing to Appearance → Host color).
  - `Host: Edit…` → `openSettings(SETTINGS_PLACES.hostsList)`.
  - `Host: Remove…` → `openSettings(SETTINGS_PLACES.hostsList)`.

### 6. Design Study Documentation
- Keep `docs/wiki/settings-hosts-studies.html` and add a row to `docs/specs/index.md` under `## Wiki`.

## Affected Memory

- `hexokit/ui/dialogs-and-state`: (modify) Settings tab rename `Remote` → `Hosts`, `General` removal of `Identity`, `SSH host` moved last under `Hosts → This host`, self row in hosts list with inline `HostSwatchPopover`, unified self-owned `Edit` vs non-self `Edit URL`, `Switch to Host` action.
- `hexokit/ui/top-bar`: (modify) Retire `HostActionsPopover` on active host square (click becomes no-op); `HostMenu` `+ Add Host…` routes to `Settings → Hosts`; `HostMenu` row edit follows self-owned name rule.
- `hexokit/ui/keyboard-and-palette`: (modify) `Settings: Remote` → `Settings: Hosts`; `Host: Change Color…` routes to `Appearance → Host color`; `Host: Edit…` / `Host: Remove…` route to `Settings → Hosts`.
- `hexokit/desktop-shell`: (modify) `hosts:configure` targets `"hosts"`; `hosts:check` refreshes cached host names from `/api/health` (`instanceName || hostname`).
- `hexokit/hosts`: (modify) `CheckAndAutoSwitch` refreshes cached peer `name` from `/api/health` (`DeriveName`) when unambiguous (no collision).

## Impact

- **Frontend (`app/frontend/src/`)**:
  - `lib/settings-address.ts` + `.test.ts`
  - `lib/shell-strip.ts` + `.test.ts`
  - `lib/palette/remote.ts` + `.test.ts`
  - `hooks/use-global-palette-actions.ts` + `.test.tsx`
  - `components/settings-dialog.tsx` + `.test.tsx`
  - `components/settings-remote-panel.tsx` + `.test.tsx`
  - `components/settings-remote-other-hosts.tsx`
  - `components/settings-remote-this-host.tsx`
  - `components/host-form-dialog.tsx` + `.test.tsx`
  - `components/desktop-shell/host-squares.tsx`
  - `components/desktop-shell/shell-hosts-context.tsx`
  - `components/desktop-shell/host-menu.tsx`
  - `components/desktop-shell/use-host-edit-remove.tsx`
  - `components/desktop-shell/titlebar-strip.tsx` + `.test.tsx`
  - Delete `components/desktop-shell/host-actions-popover.tsx` + `.test.tsx`
  - Playwright e2e & demo specs touching Settings → Remote, General Identity, or active-square popover (`app/frontend/tests/e2e/settings-remote*.spec.ts`, `openai-mcp.spec.ts`, `app/desktop/tests/e2e/`, etc.)
- **Desktop Shell (`app/desktop/src/`)**:
  - `main.ts` (`hosts:configure` `"hosts"`, `hosts:check` cached name sync)
  - `hosts.ts` + `hosts.test.ts` (name sync helper + `mergeSettingsTabIntoRoute` tests)
- **Backend (`app/backend/internal/hosts/`)**:
  - `probe.go`, `store.go` + unit tests (cached name refresh on reachable probe with collision safety)
- **Docs**:
  - `docs/wiki/settings-hosts-studies.html`, `docs/specs/index.md`

## Open Questions

None — all design decisions (Direction A, Q1–Q8, active-square no-op, palette routing) were explicitly resolved with the user in discussion.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Rename Settings tab `Remote` → `Hosts` while preserving `?settings=remote` legacy parsing alias in `parseSettingsAddress` | Explicitly decided (Direction A) and preserves backwards compatibility for existing deep links and desktop shell versions | S:95 R:90 A:95 D:95 |
| 2 | Certain | Order `Settings → Hosts` as: `Hosts in this app` (incl. self) first, `This host` (with `SSH host` last) second, `Connections` third | Explicitly decided by user in Q1, Q5, Q6 and verified against Rev 3 interactive mock | S:95 R:90 A:95 D:95 |
| 3 | Certain | Remove `Identity` (`Instance name` + `SSH host`) from `General`; self owns its own `instance_name` (edited via `Edit` on self row), non-self rows only offer `Edit URL` and `Switch to Host` | Explicitly decided by user in Q2, Q5, Q8; mirrors existing self-owned `instance_color` model | S:95 R:85 A:90 D:95 |
| 4 | Certain | Retire `HostActionsPopover`; clicking the active square in the titlebar host strip is a no-op; keep `HostSwatchPopover` for the self row's clickable color square in `Settings → Hosts` | Explicitly decided by user in Q3 and follow-up confirmation | S:95 R:90 A:95 D:95 |
| 5 | Certain | Route palette `Host: Change Color…` to `Settings → Appearance → Host color`, `Host: Edit…` / `Host: Remove…` to `Settings → Hosts`, and `HostMenu` `+ Add Host…` to `Settings → Hosts` (expanding Add host) | Explicitly confirmed by user ("2 your recommendation", Q7c) | S:90 R:90 A:95 D:90 |
| 6 | Confident | Keep `name` cached in `hosts.yaml` / `hosts.json` and auto-refresh it from `/api/health` (`instanceName || hostname`) on probe/check when unambiguous (no collision) | Required so offline titlebar rendering and `xk --host <name>` CLI resolution continue working with zero extra network hops while maintaining host B as the single authority for its name | S:85 R:80 A:90 D:85 |
| 7 | Confident | In browser mode, `Switch to Host` opens the peer host's origin URL in a new tab (matching prior `Configure host` link behavior, targeting the root origin rather than `/?settings=remote`) | Mirrors desktop shell `switchShellHostEntry` semantics where `Switch to Host` switches to the host rather than forcing Settings open | S:80 R:90 A:85 D:80 |

7 assumptions (5 certain, 2 confident, 0 tentative, 0 unresolved).
