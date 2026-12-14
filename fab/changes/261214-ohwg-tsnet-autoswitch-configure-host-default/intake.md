# Intake: Single-Address *.ts.net Auto-Switch, Configure Host (?settings=remote), and instance_name-First Default (R8)

**Change**: 261214-ohwg-tsnet-autoswitch-configure-host-default
**Created**: 2026-12-14

## Origin

> Execute step R8 (Single-address *.ts.net auto-switch, Configure host (?settings=remote), instance_name-first default) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-12-tsnet-remote-hosts.md. Read the whole plan first (Decisions and Rules bind you), then implement only the R8 Brief.

Initiated as a one-shot `/fab-new` invocation executing step **R8** of the post-rollout Phase 2b polish sequence (`R8 → R9`) from `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` (R1–R6 are merged on `main`; R9 is out of scope for this change and follows sequentially). All binding entries in the plan's **Decisions already taken** table and the **R8** brief govern this change.

## Why

Live dogfooding of R1–R6 surfaced three concrete UX rough edges across `Settings → Remote`, the Desktop Shell, and embedded `tsnet`:

1. **Duplicate unlabeled URLs and duplicate `Copy` buttons on migrated tailnet hosts.** When a user turned on built-in `tsnet` on a host previously registered under its `tailscale serve` URL (or renamed its `tsnet` node), `Settings → Remote → Other hosts` rendered both `item.url` and `item.canonicalUrl` as two unlabeled `<code>` lines with two identical `Copy` buttons (`Copy | Copy`). Worse, the stored `url` stayed pinned to the stale `*.ts.net` address even after the new `*.ts.net` canonical URL was live and reachable.
2. **`Switch` / `Open` kicked users out of Settings → Remote.** Inside `Settings → Remote → Other hosts`, clicking `Switch` (Desktop Shell) or `Open` (browser) dropped the user onto whichever terminal tab that host last visited, forcing them to reopen Settings → Remote on every host while configuring a fleet. The titlebar host strip (`⌥⌘1–9`, `⌥⌘←/→`) already owns workspace switching; hopping host-to-host inside Settings → Remote should stay in Remote settings.
3. **Default `tsnet` hostnames ignored `instance_name`.** `setupTailscale` passed only `os.Hostname()` to `tailnet.DefaultHostname`, producing unwieldy default labels like `hk-dev-ws-sahil-03` on boxes where the user had already set a clean `instance_name` such as `ws-03`.

Fixing all three together keeps `hosts.yaml`, `<userData>/hosts.json`, `xk hosts check`, `/api/hosts/*`, Desktop Shell, and the SPA aligned on one address per host, safe reachability-gated URL migration, `?settings=remote` host-to-host configuration hops, and `instance_name`-first default hostnames without risking silent renames of already-enrolled nodes.

## What Changes

### 1. Reachability-Gated `*.ts.net → *.ts.net` Auto-Switch (Backend + CLI + Desktop Shell)

#### 1.1 Shared Eligibility Rule (Go `internal/hosts` and TS `app/desktop/src/hosts.ts`)

Add a pure eligibility helper with identical semantics in both Go (`app/backend/internal/hosts/probe.go` or `validate.go`, e.g., `IsTsnetOrigin(origin string) bool` + `CanAutoSwitchURL(currentURL, canonicalURL string, isSSH bool) bool`) and TypeScript (`app/desktop/src/hosts.ts`, e.g., `isTsnetOrigin(origin: string): boolean` + `canAutoSwitchHostUrl(entry: HostEntry, canonicalUrl?: string): boolean`):

- Returns `true` **only** when ALL hold:
  1. The entry is **non-SSH** (`transport != TransportSSH` in Go; `entry.remote === undefined || entry.remote === ""` in TS).
  2. `currentURL` is **non-loopback** (`!isLoopbackOrigin(currentURL)` — rejects `127.0.0.1`, `localhost`, `[::1]`).
  3. `currentURL` normalizes to a valid HTTP(S) origin whose lowercased hostname ends with `.ts.net` (strictly `<label>.ts.net`, not bare `ts.net`).
  4. `canonicalURL` normalizes to a valid HTTP(S) origin whose lowercased hostname ends with `.ts.net`.
  5. `normalize(canonicalURL) !== normalize(currentURL)`.
- **Never** auto-switches:
  - `LOCAL` loopback entries (`127.0.0.1` / `localhost` / `[::1]`): local entries keep dialing loopback and retain `canonicalUrl` silently behind the scenes for self-dedupe and the *Share from this computer* picker.
  - SSH tunnel entries (`transport == ssh` / `entry.remote` non-empty).
  - Non-`.ts.net` custom domains (e.g., `https://rk.company.com`, `http://10.0.0.12:6123`): these keep `url` untouched and report `drift: true` so the UI shows the opt-in **Use this URL** control.

#### 1.2 Reachability Gate Before Mutating

Whenever a check/ping observes an eligible `*.ts.net → *.ts.net` change (`CanAutoSwitchURL == true`):

1. **Probe `GET <canonicalUrl>/api/health` from this client first** using the same bounded timeout (`hosts.ProbeTimeout` = 5 s in Go; `HEALTH_TIMEOUT_MS` in Desktop Shell) and validation (`200 OK` with valid health JSON `status == "ok"`).
2. **Only on probe success:**
   - Update the entry's stored `url` to `canonicalUrl` **in place**, setting both `url: <canonicalUrl>` and `canonical_url: <canonicalUrl>` atomically.
   - Check result reports `url: <canonicalUrl>`, `canonicalUrl: <canonicalUrl>`, `drift: false`, and additive `autoSwitched: true` (plus `previousUrl: <oldUrl>` for CLI/logging clarity).
3. **On probe failure:**
   - Leave stored `url` untouched.
   - Check result keeps `url: <oldUrl>`, `canonicalUrl: <reportedCanonicalUrl>`, `drift: true`, `autoSwitched: false`.

#### 1.3 Backend `internal/hosts`, `api/hosts.go`, and `cmd/rk/hosts.go`

- **`app/backend/internal/hosts/store.go`**:
  - Add helper (or `Update` callback pattern) to update a named entry's URL in place (`UpdateURL(path, name, newOrigin, canonicalOrigin string) (Host, error)` or method on `File`):
    - Validates `name` and normalizes `newOrigin` (and optional `canonicalOrigin`; defaults `canonical_url` to `newOrigin` when migrating to a `canonicalUrl`).
    - Rejects duplicate URL collisions with another entry in `hosts.yaml` (preserving existing order and `Name`).
    - Writes atomically under the sidecar flock (`hosts.Update`).
- **`app/backend/internal/hosts/probe.go`**:
  - Add additive fields to `CheckResult`:
    ```go
    AutoSwitched bool   `json:"autoSwitched,omitempty"`
    PreviousURL  string `json:"previousUrl,omitempty"`
    ```
  - Provide a reachability-gated check/auto-switch helper (or extend `CheckAll` / add `CheckAndAutoSwitch` / `TryAutoSwitch` in `internal/hosts` so `api/hosts.go` and `cmd/rk/hosts.go` share one implementation with zero divergence):
    - When `CheckAll` returns a reachable result with `CanAutoSwitchURL(res.URL, res.CanonicalURL, res.Transport == TransportSSH)`:
      - Probes `hosts.Probe(ctx, client, res.CanonicalURL)`.
      - On `200 OK` (`status == "ok"`), records the verified migration; the caller (or shared helper given `hostsPath`) atomically updates `hosts.yaml` via `hosts.Update` (`h.URL = res.CanonicalURL`, `h.CanonicalURL = res.CanonicalURL`), skipping any update that would collide with another entry's URL, and updates the result (`PreviousURL = oldURL`, `URL = res.CanonicalURL`, `StoredCanonicalURL = res.CanonicalURL`, `Drift = false`, `AutoSwitched = true`, `Transport = ClassifyTransport(res.CanonicalURL)`).
      - On probe failure, leaves `hosts.yaml` untouched and keeps `Drift = true` (comparing `info.CanonicalURL != norm(target.URL)` as well as `target.CanonicalURL` — note: in current `CheckAll`, if `target.CanonicalURL` was already stored equal to `info.CanonicalURL` while `target.URL` differed, `drift` would be `false`; verify `Drift` compares `info.CanonicalURL` against `target.URL` for non-loopback non-SSH entries so an unswitched `url != canonicalUrl` is properly surfaced as drift!).
- **`app/backend/api/hosts.go` & `app/backend/api/router.go`**:
  - `POST /api/hosts/check` (`handleHostsCheck`): uses the shared reachability-gated auto-switch helper against `s.hostsPath()` and returns the updated `results` array.
  - **New route `POST /api/hosts/update-url`** (`handleHostsUpdateURL`, uniform `POST` per Constitution IX):
    - Request body: `{ "name": string, "url": string }`.
    - Validates `name` (`hosts.ValidateName`) and normalizes `url` (`hosts.NormalizeOrigin`) → `400` on invalid input.
    - Rejects SSH remotes (in `remotes.yaml`) → `409 Conflict` (`"SSH remote URLs cannot be updated directly"`).
    - Rejects unknown host names → `404 Not Found`.
    - Probes `GET <normalizedUrl>/api/health` (`hosts.Probe` with `s.hostsHTTPClient`); on probe failure → `502 Bad Gateway` with actionable message and no file mutation.
    - Refuses self (`hosts.IsSelf(origin, info.CanonicalURL, selfCanonical, selfOrigins)`) → `409 Conflict`.
    - Rejects URL collisions with another entry in `hosts.yaml` → `409 Conflict`.
    - Updates the entry's `URL` (and `CanonicalURL` from `info.CanonicalURL` if non-empty, else `origin`) atomically via `hosts.Update`, preserving `Name` and list order.
    - Returns `200 OK` `{ "host": hostListEntry }`.
- **`app/backend/cmd/rk/hosts.go`**:
  - `xk hosts check [name...] [--json]` runs the same reachability-gated auto-switch by default (zero divergence from UI/API).
  - In human output: when a host auto-switches, print the updated `URL` in the table (with `DRIFT` = `updated` or `-`) and emit a stderr chatter note via `sink.Notef("%s: updated url -> %s (was %s)\n", res.Name, res.URL, res.PreviousURL)` (suppressed under `-q`/`--quiet`, Principle 9).
  - In `--json` output: `results[]` carries the additive `autoSwitched` and `previousUrl` fields alongside the updated `url`.

#### 1.4 Desktop Shell (`app/desktop/src/hosts.ts`, `main.ts`, `preload.ts`)

- **`app/desktop/src/hosts.ts`**:
  - Add pure helpers `isTsnetOrigin(origin: string): boolean` and `canAutoSwitchHostUrl(entry: HostEntry, canonicalUrl?: string): boolean`.
  - Add `migrateHostUrl(dir: string, id: string, newOrigin: string, yamlPath?: string, canonicalUrl?: string): HostList` (or extend `setHostUrl` with options `{ preserveLastPath?: boolean; canonicalUrl?: string }` while keeping existing `setHostUrl` Edit-Host behavior unchanged):
    - Updates `entry.url = normalizedOrigin` and `entry.canonicalUrl = normalizedCanonical ?? normalizedOrigin` **in place**.
    - **Preserves** `entry.id`, `entry.name`, `entry.lastPath`, `entry.accentColor`, and array index (`⌥⌘1–9` order).
    - Updates `~/.config/hexokit/hosts.yaml` atomically first (`url: <newOrigin>`, `canonical_url: <canonical>`) before saving `<userData>/hosts.json` (Constitution II: durable before acknowledged).
    - Rejects / no-ops if another entry already owns `newOrigin` (or returns structured error for `hosts:set-url`).
  - Update `syncHostsWithYaml`: when an external writer (e.g. `xk hosts check`) migrated an entry's `url` in `hosts.yaml` to its `canonical_url` (`entry.canonicalUrl === y.url` or `y.canonical_url === y.url` matching the same host via secondary join), preserve `entry.lastPath` alongside `id`, `accentColor`, and array order.
- **`app/desktop/src/main.ts`**:
  - Add a shared main-process helper `tryAutoSwitchHostUrl(hostId: string, reportedCanonicalUrl: string): Promise<{ switched: boolean; url: string; previousUrl?: string }>` that:
    1. Loads fresh `host` from `hosts.json`; checks `canAutoSwitchHostUrl(host, reportedCanonicalUrl)`.
    2. Probes `pingServer(normalizedCanonical, HEALTH_TIMEOUT_MS)`.
    3. If `ping.ok`: calls `migrateHostUrl(userDataDir(), host.id, normalizedCanonical, resolveHostsYamlPath(), ping.canonicalUrl ?? normalizedCanonical)`.
    4. **Does NOT yank an open view mid-session:** if any window currently holds a live `WebContentsView` for `host.id`, do **not** call `destroyHostViews(host.id)` or `loadURL` on that view — the stored `url` updates silently and takes effect on next view creation / reload. Call `rebuildMenu()` (which coalesces `notifyServersChanged()`) so Settings → Remote and titlebar metadata refresh immediately. (Clear `hostProxyStates` / close proxy listener only if no live view is attached, or refresh lazily on next view create.)
  - Invoke `tryAutoSwitchHostUrl` from:
    - `hosts:check`: when `ping.ok` and `ping.canonicalUrl` is eligible (`canAutoSwitchHostUrl`), run the reachability gate before building the result; on switch return updated `url`, `canonicalUrl`, `drift: false`, `autoSwitched: true`, `previousUrl`; on failed probe keep `url` unchanged and report `drift: true`. Also note: for non-loopback non-SSH entries, compute `drift` by comparing `ping.canonicalUrl` against `host.url` (not just `host.canonicalUrl`) so any unswitched difference between `url` and `canonicalUrl` surfaces properly.
    - `canonical-url:set`: after persisting `canonicalUrl` on the sender's host view, if `canAutoSwitchHostUrl(entry, normalizedUrl)` holds, fire `void tryAutoSwitchHostUrl(entry.hostId, normalizedUrl)` asynchronously (never yanking the live sender view).
    - `connectRemoteHost` direct-origin ping path: when an existing direct entry pings with an eligible `*.ts.net` `canonicalUrl` differing from `entry.url`, run `tryAutoSwitchHostUrl`.
  - **New IPC handler `hosts:set-url`** (for custom-domain opt-in **Use this URL**, gated by `isHostsMutationSender`):
    - Payload: `{ id: string, url: string }`.
    - Validates `id` and `normalizeOrigin(url)`.
    - Rejects unknown host or SSH remote (`entry.remote` non-empty).
    - Rejects duplicate identity collision with another host entry.
    - Probes `pingServer(normalized.origin, HEALTH_TIMEOUT_MS)` — if `!ping.ok`, returns `{ ok: false, error: ping.error }` without mutating disk.
    - Calls `migrateHostUrl(userDataDir(), entry.id, normalized.origin, resolveHostsYamlPath(), ping.canonicalUrl ?? normalized.origin)` (preserving `id`, `name`, `lastPath`, `accentColor`, order; does not yank open views; calls `rebuildMenu()`).
    - Returns `{ ok: true, url: normalized.origin }`.
- **`app/desktop/src/preload.ts`** & **`app/frontend/src/lib/shell.ts`**:
  - Expose `hosts.setUrl(id: string, url: string)` → `ipcRenderer.invoke("hosts:set-url", { id, url })` and narrow wrapper `setShellHostUrl(id: string, url: string)` + `canSetShellHostUrl()`.

### 2. One Address + One `Copy` Per Row (`settings-remote-other-hosts.tsx`)

Update `OtherHostRow` in `app/frontend/src/components/settings-remote-other-hosts.tsx`:

- **Remove** the second unlabeled `<code data-testid="other-host-canonical-...">` line and the duplicate second `<CopyValueButton value={distinctCanonicalUrl} ... />`.
- Each host row displays **strictly one address** (`item.url`) and **strictly one `Copy` button** (`<CopyValueButton value={item.url} label={`Copy URL for ${item.name}`} />`).
- **Custom-domain opt-in drift notice:** when `item.check?.drift && item.check.canonicalUrl && item.check.canonicalUrl !== item.url` (which occurs for non-`.ts.net` custom domains or if a `*.ts.net` probe failed):
  - Render one compact inline notice (`data-testid={`host-drift-${item.name}`}`):
    `Canonical URL: <code>{item.check.canonicalUrl}</code>` alongside an explicit opt-in **`Use this URL`** button (when the host is mutable: `!item.readOnly` in browser, or `canSetShellHostUrl()` in Desktop Shell).
  - Clicking **`Use this URL`** invokes `updateHostUrl({ name: item.name, url: item.check.canonicalUrl })` (`POST /api/hosts/update-url`, browser) or `setShellHostUrl(item.id, item.check.canonicalUrl)` (`hosts:set-url`, Desktop Shell), disables the button while probing/saving (`Updating…`), displays inline `rowError` if the probe or save fails, and refreshes the host list + reachability state on success.
- **Silent `canonicalUrl` retention on `LOCAL` entries:** do NOT strip `canonicalUrl` from `OtherHostItem` / `ShellServer` data. `SettingsRemotePanel` (`shareCandidates` and `onSharePeer`) continues reading `server.canonicalUrl` on `LOCAL` entries so self-dedupe and *Share from this computer* keep sharing the local host's off-box `canonicalUrl` instead of `http://127.0.0.1:<port>`.

### 3. `Switch` / `Open` → `Configure host` Landing on `?settings=remote`

#### 3.1 Frontend Row Action (`settings-remote-other-hosts.tsx`)

- Rename the row action in `OtherHostRow` from `Open` (browser) / `Switch` (shell) to **`Configure host`** on both surfaces.
- **Browser mode:** construct the link href by setting `settings=remote` on `safeOpenUrl` (`new URL("/?settings=remote", safeOpenUrl).toString()` → `<origin>/?settings=remote`), opening with `target="_blank" rel="noopener noreferrer"`.
- **Desktop Shell mode:** invoke `configureShellHost(item.id)` (backed by `hosts:configure`, falling back to `switchShellHostEntry(item.id)` / `switchShellServer(item.id)` on older shells that lack `hosts:configure` for graceful degradation).

#### 3.2 Desktop Shell Cold + Warm `?settings=remote` Routing (`app/desktop/src/`)

- **Pure route-merge helper** (in `app/desktop/src/hosts.ts` or a small helper tested under `node --test`, e.g., `mergeSettingsTabIntoRoute(lastPath: string | undefined, tab: string): string`):
  - Takes `lastPath` (e.g., `undefined`, `"/"`, `"/work/@3"`, `"/work/@3?layout=split"`, `"/work/@3?settings=general&foo=1"`) and `tab` (`"remote"`).
  - Parses against a dummy origin (`new URL(lastPath && lastPath.startsWith("/") ? lastPath : "/", "http://hexokit.local")`), sets `url.searchParams.set("settings", tab)`, and returns `url.pathname + url.search` (preserving the underlying terminal pathname and other search params, so closing Settings reveals the host's last workspace!).
  - Example outputs:
    - `undefined` → `"/?settings=remote"`
    - `"/"` → `"/?settings=remote"`
    - `"/work/@3"` → `"/work/@3?settings=remote"`
    - `"/work/@3?foo=1&settings=general"` → `"/work/@3?foo=1&settings=remote"`
- **IPC channel `hosts:configure`** (or optional `{ settingsTab?: "remote" }` on `hosts:switch` while adding explicit `hosts:configure(id)` in `preload.ts` + `main.ts`, keeping `hosts:switch(id)` 100% unchanged for existing callers):
  - Gated by `isHostsSender(event)` and refuses popout windows (same as `switchToHost`).
  - Validates `id` is a string and exists in `hosts.json`.
  - Attaches the host view in `win` via `switchToHost(win, id, { settingsTab: "remote" })` → `attachHostView(win, entry, route, { openSettingsTab: "remote" })`:
    - **Cold view (`created === true`):** passes `mergeSettingsTabIntoRoute(host.lastPath, "remote")` to `entry.handle.webContents.loadURL(host.url + targetRoute)`. Note: also handle the case where a view exists in `views` but is currently mid-load or failed — for a brand-new view `loadURL` carries `?settings=remote` directly.
    - **Warm view (`created === false`):** does **NOT** call `loadURL` or drop terminal WebSockets/xterm scrollback. Instead, sends `entry.handle.webContents.send("hosts:open-settings", { tab: "remote" })` to the attached host view.
  - **Titlebar host squares, `⌥⌘1–9`, `⌥⌘←/→`, and Hosts menu radio** continue calling plain `switchToHost(win, id)` with no `settingsTab`, preserving normal workspace `lastPath` restore without opening Settings.
- **Preload + SPA listener:**
  - `app/desktop/src/preload.ts`: add `configure: (id: string) => ipcRenderer.invoke("hosts:configure", id)` and `onOpenSettings: (handler: (payload: unknown) => void) => () => void` listening on `"hosts:open-settings"` under `runkitShell.hosts`.
  - `app/frontend/src/lib/shell.ts`: add `configureShellHost(id: string): Promise<boolean>`, `canConfigureShellHost(): boolean`, and `onShellOpenSettings(handler: (tab: SettingsTab) => void): () => void` (validating payload `{ tab }` against the known `SettingsTab` values, no-op outside the shell).
  - `app/frontend/src/contexts/settings-dialog-context.tsx` (or `AppLayoutContent` in `app/frontend/src/app.tsx`): subscribe to `onShellOpenSettings((tab) => openSettings(tab))` at the every-page layer (`SettingsDialogProvider` mounts above `/`, `/$server`, `/$server/$window`, `/board/$name`, and Not Found) so a warm switch opens `Settings → Remote` in-place (updating `?settings=remote`) on every route!

### 4. `instance_name`-First Default for `tailscale.hostname` (`internal/tailnet/` + `cmd/rk/serve.go` + `api/settings.go`)

- **`app/backend/internal/tailnet/validate.go`**:
  - Add `DefaultHostnameFrom(instanceName, osHostname string) string`:
    - First attempt to derive from `instanceName`: trim whitespace, lowercase, replace any non-`[a-z0-9]` rune (including spaces, dots, punctuation) with `-`, collapse consecutive `-`, trim leading/trailing `-`. If non-empty, prefix `hk-`, truncate to 63 chars (`maxDNSLabelLen`), trim trailing `-`. If valid (not empty and not bare `"hk"`), return it.
    - Otherwise fall back to `DefaultHostname(osHostname)` (which keeps first-label dot-splitting for OS FQDNs like `box.local` → `hk-box`, and falls back to `"hk-host"`).
    - Every return value MUST satisfy `ValidateHostname(s) == ""`.
    - Keep `DefaultHostname(osHostname string) string` exported and unchanged for existing callers/tests.
- **`app/backend/internal/tailnet/manager.go`**:
  - Add `InstanceName string` to `ManagerOptions`.
  - Store `osHostname string` on `Manager` and initialize `defaultHostname: DefaultHostnameFrom(opts.InstanceName, opts.OSHostname)`.
  - Add `SetInstanceName(instanceName string)` on `Manager` (and the `tailnetController` interface in `api/router.go`) enforcing the **Live safety rule**:
    - Serialized under `m.opMu`.
    - Checks whether `tsnet` is **off and pre-enrollment**: `!m.cfg.Enabled && isDoneClosed(m.runDone) && m.status.State == StateOff && !hasEnrolledState(m.stateDir)` (where `hasEnrolledState` checks whether `tailscaled.state` exists and is non-empty in `m.stateDir`).
    - When **off and pre-enrollment**: recomputes `m.defaultHostname = DefaultHostnameFrom(instanceName, m.osHostname)`, commits the updated `offStatusLocked()` (`DesiredHostname`), and emits `onStatusChange` so `Settings → Remote` immediately shows the updated default placeholder before enrollment.
    - When **already running (`Enabled` / supervisor active) OR already enrolled (`hasEnrolledState`)**: strict **no-op** — NEVER calls `backend.SetHostname`, NEVER alters `m.defaultHostname` or live `DesiredHostname`. Explicit renames continue to go strictly through `tailscale.hostname` / `POST /api/tailscale/rename` / `xk tailscale rename`.
- **`app/backend/cmd/rk/serve.go` & `app/backend/api/settings.go`**:
  - In `setupTailscale`: load `stored := settings.Load()` and pass `InstanceName: stored.InstanceName` in `tailnet.ManagerOptions`.
  - In `watchTailscaleSettings`: also call `mgr.SetInstanceName(loaded.InstanceName)` when the config stamp changes (safe no-op if running/enrolled).
  - In `handlePostSettings` (`app/backend/api/settings.go`): when `patch` contains `"instance_name"` and `s.tailnet != nil`, call `s.tailnet.SetInstanceName(current.InstanceName)` (safe no-op if running/enrolled).

## Affected Memory

- `run-kit/hosts`: (modify) Document `IsTsnetOrigin` / `CanAutoSwitchURL` eligibility rules, reachability-gated `*.ts.net → *.ts.net` auto-switch in `CheckAll`/`xk hosts check`, additive `autoSwitched`/`previousUrl` result fields, and `UpdateURL` atomic in-place migration.
- `run-kit/api-and-sockets`: (modify) Document `POST /api/hosts/update-url`, reachability-gated auto-switch persistence on `POST /api/hosts/check`, and pre-enrollment `instance_name` default propagation on `POST /api/settings`.
- `run-kit/tailscale`: (modify) Document `DefaultHostnameFrom(instanceName, osHostname)` (`instance_name`-first derivation) and the live-safety invariant preventing `instance_name` edits from renaming an already-running or enrolled node.
- `run-kit/desktop-shell`: (modify) Document `hosts:configure` (`?settings=remote` cold `lastPath` merge + warm `hosts:open-settings` push event), `hosts:set-url` probe-gated in-place URL migration, `migrateHostUrl` preserving `id`/`name`/`lastPath`/`accentColor`/order without yanking live views, and reachability-gated `*.ts.net → *.ts.net` auto-switch in `hosts:check` / `canonical-url:set` / direct ping paths.
- `run-kit/ui/dialogs-and-state`: (modify) Document `Settings → Remote → Other hosts` single-address + single-Copy row layout, `Configure host` action (`?settings=remote`), custom-domain opt-in **Use this URL** drift control, and `SettingsDialogProvider` handling `hosts:open-settings`.

## Impact

- **Backend (`app/backend/`)**:
  - `internal/tailnet/{validate.go,validate_test.go,manager.go,manager_test.go}`
  - `cmd/rk/{serve.go,serve_tailscale_test.go,hosts.go,hosts_test.go}`
  - `internal/hosts/{validate.go,validate_test.go,store.go,store_test.go,probe.go,probe_test.go}`
  - `api/{router.go,hosts.go,hosts_test.go,settings.go,settings_test.go,tailscale.go,tailscale_test.go}`
  - `docs/site/skill/` & `help-dump` fixtures (if `xk hosts check` help text updates to note auto-switch)
- **Desktop Shell (`app/desktop/`)**:
  - `src/{hosts.ts,hosts.test.ts,main.ts,preload.ts}`
  - `tests/e2e/hosts-yaml-sync.spec.ts` (or new Electron e2e coverage for auto-switch + warm/cold `Configure host`)
  - `tests/demo/` (shell PR evidence recording required by Constitution § PR Evidence because diff touches `app/desktop/src/` and `runkitShell`)
- **Frontend (`app/frontend/`)**:
  - `src/api/client.ts` (`updateHostUrl`, additive `autoSwitched`/`previousUrl` on `HostCheckResult`)
  - `src/lib/shell.ts` (`configureShellHost`, `canConfigureShellHost`, `onShellOpenSettings`, `setShellHostUrl`, `canSetShellHostUrl`, additive `autoSwitched`/`previousUrl` on `ShellHostCheckResult`)
  - `src/contexts/settings-dialog-context.tsx` (subscribe to `onShellOpenSettings`)
  - `src/components/{settings-remote-other-hosts.tsx,settings-remote-panel.tsx,settings-remote-panel.test.tsx}`
  - `tests/e2e/settings-remote.spec.ts` (update `Switch`/`Open` and single-URL/Copy assertions + add custom-domain drift opt-in test with JSDoc Proves/Steps comments)
  - `tests/demo/settings-remote.demo.ts` (web PR evidence recording — desktop + mobile)
- **CLI Demo (`app/backend/tests/demo/`)**:
  - Update or add `.demo` script for `xk hosts check` auto-switch Before/After CLI transcript per Constitution § PR Evidence.
- **No R9 scope creep**: SSH tunnels (`rk remote`, `remotes.yaml`, `HostEntry.remote`, ports `3100–3199`) remain untouched in this change and are retired in the subsequent R9 change.

## Open Questions

None — all design decisions are settled by `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` (Decisions already taken + R8 Brief).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Every row in `Settings → Remote → Other hosts` displays strictly one URL (`item.url`) and one `Copy` button; `canonicalUrl` remains silently in data for `LOCAL` self-dedupe and *Share from this computer* | Binding decision in `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` § Decisions already taken & R8 § 2 | S:95 R:90 A:95 D:95 |
| 2 | Certain | Auto-switch applies strictly to non-loopback, non-SSH `*.ts.net → *.ts.net` changes after a `200 OK` probe to `GET <canonicalUrl>/api/health`, updating `hosts.yaml` + `hosts.json` in place without yanking any live Electron `WebContentsView` | Binding decision in plan § Decisions already taken & R8 § 1; Constitution II durability | S:95 R:85 A:90 D:95 |
| 3 | Certain | Non-`.ts.net` custom-domain drift never auto-switches; it renders an inline drift notice with an opt-in **Use this URL** button backed by `POST /api/hosts/update-url` (browser) and `hosts:set-url` (Desktop Shell), both probing `<url>/api/health` before mutating | Explicitly proposed in R8 § 1 & Settle at intake #1; uniform `POST` per Constitution IX | S:90 R:85 A:90 D:90 |
| 4 | Certain | `xk hosts check` auto-switches eligible `*.ts.net → *.ts.net` entries by default (emitting `updated url -> <canonicalUrl>` on stderr chatter and `autoSwitched: true` in `--json`) | Explicitly proposed in R8 Settle at intake #2 for zero CLI/UI divergence; Principle 9 stdout/stderr split | S:85 R:85 A:85 D:85 |
| 5 | Certain | Rename `Switch` / `Open` to **`Configure host`**, opening `<origin>/?settings=remote` in browser and switching to `?settings=remote` in Desktop Shell (cold view merges into `lastPath ?? "/"`; warm view sends `hosts:open-settings` without reloading; titlebar strip and `⌥⌘1–9` stay workspace-only) | Binding decision in plan § Decisions already taken & R8 § 3 | S:95 R:85 A:90 D:95 |
| 6 | Certain | Derive unset `tailscale.hostname` from `instance_name` first (`hk-<sanitized>`), falling back to `os.Hostname()`, then `hk-host`; editing `instance_name` while `tsnet` is running or enrolled never silently renames the live tailnet node | Binding decision in plan § Decisions already taken & R8 § 4 | S:95 R:85 A:90 D:90 |
| 7 | Certain | Expose additive `hosts:configure` IPC channel (keeping `hosts:switch(id)` unchanged for back-compat) and mount `onShellOpenSettings` inside `SettingsDialogProvider` so warm switches land on `Settings → Remote` from every SPA route | Preserves back-compat on `hosts:switch` and covers `/`, `/$server`, `/$server/$window`, and `/board/$name` in one mount | S:75 R:85 A:85 D:75 |
| 8 | Confident | Also trigger async reachability-gated `*.ts.net → *.ts.net` auto-switch on Desktop Shell's `canonical-url:set` IPC report (without yanking the live view) in addition to `hosts:check` and direct ping paths | Captures the live `tailscale serve` → `tsnet` flip immediately when the viewed host reports its new `canonicalUrl` | S:70 R:85 A:80 D:75 |
| 9 | Confident | In `DefaultHostnameFrom(instanceName, osHostname)`, sanitize `instanceName` without dot-truncation (dots/spaces → `-`) while preserving first-label dot-truncation for `osHostname`, and refresh `Manager.defaultHostname` live on `instance_name` edits only when `StateOff && !Enabled && !hasEnrolledState(stateDir)` | Avoids truncating names like `ws.03` while keeping `.local` stripping on OS FQDNs, and guarantees zero silent renames once enrolled | S:70 R:85 A:85 D:70 |

9 assumptions (7 certain, 2 confident, 0 tentative, 0 unresolved).
