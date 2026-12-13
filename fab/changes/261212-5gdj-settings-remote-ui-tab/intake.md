# Intake: Settings → Remote UI Tab (Web + Mobile) & Palette Entries

**Change**: 261212-5gdj-settings-remote-ui-tab
**Created**: 2026-12-12

## Origin

> Execute step R4 (Settings -> Remote UI tab (web + mobile) + palette entries) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-12-tsnet-remote-hosts.md. Read the whole plan first (Decisions and Rules bind you), then implement only the R4 Brief.

This change implements **Step R4** of Phase 1 in `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` (depends on **R1** `261212-xt9x-embedded-tsnet-substrate` and **R3** `261212-8wb6-shared-hosts-store-cli-api`, both already landed on this branch; **R5** Desktop Shell `hosts.yaml` disk alignment follows in a separate change).

**Binding plan decisions (do not reopen):**
- Off by default; zero breakage for existing `tailscale serve`, `remotes.yaml`, and Desktop `hosts.json` setups.
- Explicit hosts only — no tailnet peer auto-discovery or peer scanning.
- Default `tsnet` hostname `hk-<short-hostname>` when `tailscale.hostname` is unset; customizable to any valid DNS label and renamed live.
- Default `tsnet` access control is owner-only (`tailscale.allow_tailnet_members: false`), opt-in tailnet members.
- Cert-gated readiness: never show `ready` or a Copy URL action for `tsnet` until Let's Encrypt HTTPS cert issuance succeeds (`state === "ready"`).
- Two-section **Settings → Remote** layout aligned with shipped Settings Scopes (`app/frontend/src/lib/settings-scope.ts`): **This host (`{hostName}`)** (`scope="host"`) and **Other hosts** (`scope="app"` in Desktop Shell, `scope="host"` in browser/phone), plus a compact **Peers on `{hostName}`** subsection under Section 1 rendered **only** in Desktop Shell when viewing a remote host.
- QR code pairing is deferred to Phase 3 (R7); SSH bootstrap UI is Phase 2 (R6); Desktop Shell direct `hosts.yaml` file sync is R5.

## Why

1. **No UI for embedded Tailscale or unified remote hosts.** R1 added embedded `tsnet`, settings keys (`tailscale.*`), `/api/tailscale/*`, and `/ws/state` `event: tailscale`; R3 added `~/.config/hexokit/hosts.yaml` and `/api/hosts/*`. Today those capabilities are invisible in the web/mobile UI — users cannot enable Tailscale, follow login/approval/Tailnet Lock/cert steps, copy their canonical HTTPS or MCP URL, or add/check/remove peer hosts from Settings.
2. **Consequence of not shipping this.** Manual mode remains CLI-only (`xk tailscale` / `xk hosts`), mobile/browser users have no way to copy a host's canonical address or add peers, and Desktop Shell users viewing a remote host have no way to share local peer hosts onto that remote host's `hosts.yaml`.
3. **Why this shape.** Mounting **Remote** as a curated tab inside HexoKit's singular registry-driven Settings overlay (`?settings=remote`, Constitution IV) and anchoring its two sections on the existing `host` vs `app` scope marks keeps surface area minimal, prevents duplicating the host list when Desktop Shell views the local host, and reuses the `SettingsRegistry`, `SettingsScopeProvider`, and `event: *` SSE patterns already established by `Settings → General` (`OpenAIMCPSettingsRows`) and `Settings → Agents`.

## What Changes

### 1. Settings Tab Registration & Deep-Link Places

- **`app/frontend/src/lib/settings-address.ts`**:
  - Insert `"remote"` into `SETTINGS_TABS` right after `"agents"`: `["general", "appearance", "agents", "remote", "shortcuts", "all"] as const`.
  - Add `SETTINGS_PLACES` entries:
    - `remote: { tab: "remote" }`
    - `remoteThisHost: { tab: "remote", section: "this-host" }`
    - `remoteOtherHosts: { tab: "remote", section: "other-hosts" }`
- **`app/frontend/src/components/settings-dialog.tsx`**:
  - Add `remote: "Remote"` to `SETTINGS_TAB_LABELS`.
  - Render `<SettingsRemotePanel registry={registry} />` inside the `remote` tabpanel with the `max-w-3xl` container class (matching `general` and `appearance`).
  - Keep `Settings → General`'s existing read-only **MCP endpoint** row (`McpEndpointRow`) unchanged so existing muscle memory and links (`?settings=general/mcp`) stay intact; also surface the canonical MCP endpoint in `Settings → Remote`.

### 2. State Socket (`event: tailscale`) & API Client Seam

- **`app/frontend/src/contexts/session-context.tsx`**:
  - Export `TAILSCALE_STATES = ["off", "starting", "needs_login", "needs_approval", "tailnet_lock", "waiting_cert", "ready", "error"] as const`, `TailscaleState`, and `TailscaleSignal` mirroring `tailnet.Status`:
    ```ts
    export type TailscaleSignal = {
      state: TailscaleState;
      enabled: boolean;
      desiredHostname: string;
      assignedHostname: string;
      hostnameSuffixed: boolean;
      fqdn: string;
      url: string;
      authUrl: string;
      lockCommand: string;
      account: string;
      tailnet: string;
      allowTailnetMembers: boolean;
      tagged: boolean;
      hostTailscaleServeUrl: string;
      canonicalUrl: string;
      error: string;
      hint: string;
      docsUrl: string;
    };
    ```
  - Add field-by-field `narrowTailscaleSignal(data: unknown): TailscaleSignal` (unknown `state` narrows safely to `state: "off"` with empty strings / `false` booleans, matching `narrowOpenAIMCPSignal`).
  - Add a dedicated `TailscaleContext` + raw-JSON-string dedup handler for `case "tailscale":` in `SessionProvider` (avoiding re-renders in unrelated consumers, matching `OpenAIMCPContext`).
  - Export `useTailscale(): TailscaleSignal | null` (tolerant of missing provider → `null`, matching `useOpenAIMCP()`) and add optional `tailscale?: TailscaleSignal | null` to `StandaloneSessionContextProvider`.
- **`app/frontend/src/api/client.ts`**:
  - Extend `HealthResponse` with optional `canonicalUrl?: string`, `version?: string`, and `instanceColor?: string`.
  - Add Tailscale API helpers (all narrowing response via `narrowTailscaleSignal` or typed JSON):
    - `getTailscaleStatus(): Promise<TailscaleSignal>` (`GET /api/tailscale/status`)
    - `postTailscaleLogin(authKey?: string): Promise<TailscaleSignal>` (`POST /api/tailscale/login`)
    - `postTailscaleLogout(): Promise<TailscaleSignal>` (`POST /api/tailscale/logout`)
    - `postTailscaleRename(hostname: string | null): Promise<TailscaleSignal>` (`POST /api/tailscale/rename`)
    - `postTailscaleRetry(): Promise<TailscaleSignal>` (`POST /api/tailscale/retry`)
  - Add Hosts API helpers matching `app/backend/api/hosts.go`:
    - Types: `HostTransport = "tailnet" | "https" | "http" | "ssh"`, `HostSelfInfo`, `HostListEntry`, `HostsListResponse`, `HostAddRequest`, `HostAddResponse`, `HostCheckResult`.
    - `getHosts(): Promise<HostsListResponse>` (`GET /api/hosts`)
    - `addHost(req: HostAddRequest): Promise<HostAddResponse>` (`POST /api/hosts/add`)
    - `removeHost(name: string): Promise<{ removed: boolean; name: string }>` (`POST /api/hosts/remove`)
    - `checkHosts(req?: { name?: string; names?: string[] }): Promise<{ results: HostCheckResult[] }>` (`POST /api/hosts/check`)
    - `probeRemoteHealth(origin: string, signal?: AbortSignal): Promise<HealthResponse>` (normalizes origin client-side, fetches `GET <origin>/api/health` with a 5 s timeout, requires `status === "ok"`).
- **`app/backend/api/health.go`** (additive 3-line enhancement):
  - When `stored.InstanceColor != ""`, include `"instanceColor": stored.InstanceColor` in the `GET /api/health` JSON body so live `+ Add host` probes can preview the target host's configured color square (older daemons omit it and the UI degrades cleanly to a neutral swatch).

### 3. Section 1 — `This host ({hostName})` (`scope="host"`)

Implemented in `app/frontend/src/components/settings-remote-panel.tsx` (with focused subcomponents as needed to keep functions under 50 lines):

- **Data seeding & live updates**: Reads `useTailscale()`; if `null` on mount, performs a single `GET /api/tailscale/status` seed fetch (no client `setInterval` polling per `code-quality.md`). Live mutations update local optimistic state and reconcile with `event: tailscale`.
- **Section heading**: `This host (${hostName})` (`anchor={SETTINGS_PLACES.remoteThisHost}`).
- **Built-in Tailscale switch**: `PreferenceRow` (`scope="host"`, `meta="tailscale.enabled"`) with `BoolToggle` committing `registry.commitSetting("tailscale.enabled", on)`.
- **Quiet coexistence banner**: Rendered when `!status.enabled && status.hostTailscaleServeUrl !== ""` — subtle informational callout showing the active host `tailscale serve` URL (`status.hostTailscaleServeUrl`) and explaining that enabling built-in Tailscale runs a separate `hk-*` node alongside it without modifying system `tailscaled`.
- **Hostname input**: `PreferenceRow` (`scope="host"`, `meta="tailscale.hostname"`) using `useTextSettingDraft` (Enter/blur commits via `postTailscaleRename(trimmed === "" ? null : trimmed)` — keeping live rename + `config.yaml` persistence in sync — Escape cancels). Placeholder shows `status.desiredHostname || "hk-<short-host>"`. Below the input:
  - When `status.fqdn` is non-empty: displays assigned FQDN (`status.fqdn`).
  - When `status.hostnameSuffixed` is true: displays an inline notice explaining Tailscale assigned `status.assignedHostname` because `status.desiredHostname` was already taken on the tailnet.
- **Live progress strip** (rendered when `status.enabled` or `status.state !== "off"`):
  - Three-step visual strip: **1. Signed in** → **2. Joined tailnet** → **3. HTTPS cert ready**, reflecting the closed `TailscaleState` machine:
    - `starting` / `needs_login`: step 1 active/waiting, steps 2–3 pending.
    - `needs_approval` / `tailnet_lock`: step 1 done, step 2 waiting, step 3 pending.
    - `waiting_cert`: steps 1–2 done, step 3 active ("Provisioning HTTPS certificate…").
    - `ready`: all 3 steps complete; displays `account` and `tailnet` metadata when present.
    - `error`: marks current stage as failed alongside the error card below.
- **Sign-in action card** (`status.state === "needs_login"` and `status.authUrl`):
  - Primary external link button (`Sign in to Tailscale ↗`, `href={status.authUrl}`, `target="_blank" rel="noopener noreferrer"`) plus a `CopyValueButton` copying `status.authUrl` as a fallback for headless/remote setups.
- **Actionable state/error cards**:
  - `needs_approval`: explains that the tailnet requires admin device approval, with an external link to `status.docsUrl || "https://login.tailscale.com/admin/machines"`.
  - `tailnet_lock`: explains that Tailnet Lock requires signing this node, displays `status.lockCommand` in a `<code>` block with a `CopyValueButton`, and shows `status.hint` if present.
  - `error`: renders `status.error`, `status.hint` (e.g., MagicDNS/HTTPS disabled guidance), an external link button when `status.docsUrl` is non-empty (e.g., `Open Tailscale DNS settings ↗`), and a **Retry** button calling `postTailscaleRetry()`.
- **Canonical URL row + Copy**:
  - Shown ONLY when `status.canonicalUrl !== ""` (which R1 guarantees is cert-gated for `tsnet` — populated only in `state === "ready"`, or from active host `tailscale serve` fallback). Never displays an unready `tsnet` URL.
  - Renders `<code>` with `break-all` + `CopyValueButton`.
- **MCP endpoint row + Copy**:
  - Shown alongside Canonical URL when `status.canonicalUrl !== ""`: displays `${status.canonicalUrl}/mcp` in `<code>` + `CopyValueButton`.
- **Access control toggle** (`scope="host"`, `meta="tailscale.allow_tailnet_members"`):
  - Two-option `Control` toggle/segmented group (`role="group"` / `aria-pressed`): **Only my Tailscale account** (`false`, default) vs **Tailnet members** (`true`), committing `registry.commitSetting("tailscale.allow_tailnet_members", allow)`.
  - When `status.tagged` is true, renders a short explanatory note that tagged nodes admit tailnet members according to tailnet ACLs.
- **Collapsed Advanced disclosure** (closed by default, toggleable button with `aria-expanded`):
  - **Control server URL** (`scope="host"`, `meta="tailscale.control_url"`): text setting (`useTextSettingDraft`) committing `registry.commitSetting("tailscale.control_url", trimmed === "" ? null : trimmed)` for Headscale / self-hosted control servers.
  - **Sign out**: button shown when Tailscale is enabled or enrolled (`status.enabled || status.account !== "" || status.fqdn !== ""`), guarded by an inline two-step confirm (`Sign out and clear node keys?` → Cancel / Sign out danger arm) calling `postTailscaleLogout()` and updating the registry entry `tailscale.enabled` to `false`.
- **Compact `Peers on {hostName}` subsection** (`scope="host"`, inside Section 1):
  - **Visibility rule**: rendered **ONLY** when `surface === "shell"` AND the currently viewed Desktop Shell host is **remote** (`currentShellServer != null && hostReach(currentShellServer.url).kind !== "local"`). Strictly omitted in plain browsers/phones and when Desktop Shell is viewing the local host so the host list is never duplicated.
  - Displays the remote host's `GET /api/hosts` entries compactly (name, transport badge, URL, and **Remove** for non-readOnly entries via `POST /api/hosts/remove`).
  - Includes a **`+ Share from this computer`** button/picker: lists eligible hosts from `shellServers` (excluding the currently viewed remote host, loopback-only `local` entries without a shareable non-loopback URL, and hosts whose origin already exists in the remote host's list). Selecting one posts `{ url, name }` to `POST /api/hosts/add` on the active remote host and refreshes the subsection, showing any server error/warning inline.

### 4. Section 2 — `Other hosts` (`scope="app"` in Desktop Shell; `scope="host"` in browser/phone)

- **Scope mark**: Uses `scope={surface === "shell" ? "app" : "host"}` (`anchor={SETTINGS_PLACES.remoteOtherHosts}`) so the scope strip spotlighting and left-margin marks match the real backing store.
- **`+ Add host` inline form**:
  - Toggleable inline form (`+ Add host` button opens it; Cancel closes and resets).
  - Fields: **Host URL** (`type="url"`, placeholder `https://hk-box.tail1234.ts.net`) and optional **Name** override (`placeholder` dynamically reflects probed `instanceName || hostname`, or `"optional name"`).
  - **Live `/api/health` probe**: debounced (~300 ms) on valid `http://`/`https://` origin input via `probeRemoteHealth(origin, controller.signal)` (cancelling in-flight requests on edit/unmount). Displays:
    - Probing indicator while in flight.
    - Resolved preview badge when reachable: host color square (`resolveHostColor(health.instanceColor)?.hex` when present, neutral fallback otherwise), resolved name (`health.instanceName || health.hostname`), and optional version/OS.
    - Unreachable notice when probe fails (explaining the user can supply a Name to save offline in browser mode, or check reachability).
  - **Save**:
    - **Browser / phone mode** (`surface === "browser"`): submits `addHost({ url: trimmedUrl, name: trimmedName || undefined })`; on success reloads `getHosts()`, triggers a reachability check for the added host, resets/closes the form, and surfaces any `warning` (e.g., offline save) or API error (`400`/`409`/`502`) inline.
    - **Desktop Shell mode** (`surface === "shell"`): uses `addShellHostDirect(trimmedName, normalizedOrigin)` when `canAddShellHostDirect()` is true (rendering any returned `error` inline and refreshing `listShellServers()` on success), falling back to `addShellHost()` on older shells without `addDirect`.
- **Unified host list**:
  - **Browser / phone mode**: backed by `GET /api/hosts` (merging `hosts.yaml` entries and read-only `remotes.yaml` SSH entries). Runs one initial `checkHosts()` on mount plus an explicit **Check reachability** action button (no polling).
  - **Desktop Shell mode**: backed by `listShellServers()` (subscribing to `onShellServersChanged` so edits from the titlebar strip or other windows stay live), filtering out the currently active host (`!isSelfHost(s)`) so **Other hosts** lists peer hosts. Derives transport badge from `hostReach(s.url)` (`tailnet` for `*.ts.net`, `ssh` for `kind === "tunnel"`, `local` for `kind === "local"`, else `https`/`http` from protocol).
  - **Row anatomy** (desktop single-row, mobile wraps actions cleanly without horizontal overflow):
    - Host color square (14×14px, `hostColorOutline` contrast guard when `accentColor` is known, subtle neutral border square when unknown).
    - Live reachability dot (in browser mode: green = reachable, red = unreachable, muted = unchecked/probing; shows canonicalUrl drift note if `check.drift` is true).
    - Host name + monospace URL subtitle (`break-all` / truncate safely on narrow screens).
    - Transport badge (`tailnet` | `https` | `http` | `ssh` | `local`).
    - Actions:
      - **Open** (browser: `window.open(host.url, "_blank", "noopener,noreferrer")`) or **Switch** (Desktop Shell: `switchShellServer(host.id)`).
      - **Copy URL** (`CopyValueButton`).
      - **Remove**:
        - Browser editable (`!entry.readOnly`): inline confirm or direct remove calling `removeHost(entry.name)` and updating the list.
        - Browser SSH (`entry.readOnly`): disabled/explanatory hint (`Remove with: rk remote remove <name>`).
        - Desktop Shell: inline confirm + `confirmedRemoveShellHost(host.id)` (falling back to `removeShellHost(host.id)` on older shells without `removeConfirmed`).
  - **Empty state**: clear one-line copy when no other hosts are registered.

### 5. Command Palette Entries (Constitution V)

- New pure builder **`app/frontend/src/lib/palette/remote.ts`** (with colocated `remote.test.ts`), wired into **`app/frontend/src/hooks/use-global-palette-actions.ts`**:
  - `Settings: Remote` (`id: "settings-remote"`): always registered; opens `SETTINGS_PLACES.remote`.
  - `Remote: Copy canonical URL` (`id: "remote-copy-canonical-url"`): registered **only** when a non-empty canonical URL is present (derived from `useTailscale()?.canonicalUrl`, falling back to `health.canonicalUrl` from `InstanceNameProvider` or a one-shot health seed so it works even before opening Settings); copies via `copyToClipboard` and raises an info/error toast.

### 6. Mobile & Responsive Behavior

- Uses the Settings overlay's existing `min-[480px]:` breakpoint and `coarse:` touch target floors.
- Verified on both desktop (`1280×800`) and mobile (`375×812`) viewports: no horizontal overflow, readable URL wrapping, reachable `Remote` tab in the horizontal mobile tab strip, and usable inline `+ Add host` form and host-row actions on touch devices.

### 7. Tests & PR Evidence

- **Backend unit test**: `app/backend/api/health_test.go` covering optional `instanceColor` emission on `GET /api/health`.
- **Frontend unit tests (Vitest)**:
  - `app/frontend/src/lib/settings-address.test.ts`
  - `app/frontend/src/contexts/session-context.test.tsx` (`event: tailscale`, `narrowTailscaleSignal`, `useTailscale`)
  - `app/frontend/src/api/client.test.ts` (tailscale + hosts API helpers + `probeRemoteHealth`)
  - `app/frontend/src/lib/palette/remote.test.ts` & `app/frontend/src/hooks/use-global-palette-actions.test.tsx`
  - `app/frontend/src/components/settings-remote-panel.test.tsx` (every `TailscaleState`, coexistence banner, hostname suffix note, access control toggle, collapsed Advanced + sign-out confirm, `+ Add host` live probe preview + save + errors, unified host list + reachability + SSH readOnly hint, Desktop Shell `scope="app"` vs browser `scope="host"`, and `Peers on {hostName}` + `+ Share from this computer`).
- **Playwright e2e**: `app/frontend/tests/e2e/settings-remote.spec.ts` (with file header and per-test Proves/Steps JSDoc comments per Constitution § Test Intent Comments), covering desktop and mobile viewports, `?settings=remote`, palette actions, Tailscale status states, and host add/list/remove.
- **PR Evidence**: Web recording `app/frontend/tests/demo/settings-remote.demo.ts` generated via `just demo settings-remote --before` on both desktop and mobile viewports (Constitution § PR Evidence). Note: this change does NOT touch `app/desktop/src/` or add new `runkitShell` bridge methods (it only consumes existing `runkitShell.servers` helpers), so a web demo recording is the required lane; R5 covers `app/desktop/src/` and carries the shell recording.

## Affected Memory

- `run-kit/ui/dialogs-and-state`: (modify) Document the Settings `Remote` tab (`?settings=remote`), its `This host` (`scope="host"`) and `Other hosts` (`scope="app"` in shell / `scope="host"` in browser) sections, remote-host `Peers on {hostName}` subsection, and `useTailscale()` state-socket seam.
- `run-kit/ui/keyboard-and-palette`: (modify) Document `Settings: Remote` and `Remote: Copy canonical URL` command palette entries.
- `run-kit/api-and-sockets`: (modify) Document optional `instanceColor` field on `GET /api/health`.

## Impact

- **Frontend (primary)**:
  - `app/frontend/src/lib/settings-address.ts` (+ test)
  - `app/frontend/src/contexts/session-context.tsx` (+ test)
  - `app/frontend/src/api/client.ts` (+ test)
  - `app/frontend/src/components/settings-dialog.tsx` (+ test)
  - `app/frontend/src/components/settings-remote-panel.tsx` (+ focused subcomponents & tests)
  - `app/frontend/src/lib/palette/remote.ts` (+ test)
  - `app/frontend/src/hooks/use-global-palette-actions.ts` (+ test)
  - `app/frontend/tests/e2e/settings-remote.spec.ts`
  - `app/frontend/tests/demo/settings-remote.demo.ts`
- **Backend (minimal additive)**:
  - `app/backend/api/health.go` (+ `app/backend/api/health_test.go`) — emit optional `instanceColor` when configured.
- **Out of scope (deferred to R5/R6/R7)**:
  - `app/desktop/src/` (`hosts.yaml` disk alignment & new preload bridge methods — R5)
  - SSH bootstrap UI (`Add via SSH` — R6)
  - QR code button/sheet (R7)

## Open Questions

None — all plan-level architecture decisions are locked in `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md`, and both R4 settle-at-intake items have clear proposed defaults recorded below.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Tab order places `Remote` right after `Agents`: `General · Appearance · Agents · Remote · Shortcuts · All settings` | Plan R4 explicitly proposes right after `Agents`; single array order in `SETTINGS_TABS` is trivially reversible | S:85 R:95 A:90 D:85 |
| 2 | Certain | Keep `Settings → General`'s existing read-only `MCP endpoint` row as-is and also show `${canonicalUrl}/mcp` in `Settings → Remote` when a canonical URL exists | Plan R4 explicitly proposes keeping General's row to avoid breaking muscle memory or `?settings=general/mcp` deep links | S:85 R:95 A:90 D:85 |
| 3 | Confident | Emit optional `instanceColor` on `GET /api/health` when configured so the `+ Add host` live `/api/health` probe can render the peer's accent color square | Plan R4 specifies "live `/api/health` probe shows resolved name + accent color"; `api/health.go` currently omits `instanceColor` while already returning `instanceName`/`canonicalUrl`. Additive field is backward-compatible and falls back to a neutral swatch on older daemons | S:65 R:85 A:80 D:70 |
| 4 | Confident | Live `+ Add host` preview probes `GET <origin>/api/health` directly from the browser (debounced 300 ms, 5 s timeout, AbortController), while Save posts to `POST /api/hosts/add` (browser/remote peers) or `addShellHostDirect` (Desktop Shell) | Backend CORS already sets `AllowedOrigins: ["*"]` and `AllowedMethods: [GET, POST, OPTIONS]`, so direct browser probe works across tailnet/LAN without a new backend proxy route; offline/blocked probes gracefully fall back to manual Name + server-side Save | S:70 R:80 A:80 D:70 |
| 5 | Certain | In Desktop Shell, Section 2 (`Other hosts`, `scope="app"`) consumes the existing `runkitShell.servers` bridge (`listShellServers`, `switchShellServer`, `addShellHostDirect`, `confirmedRemoveShellHost`, `onShellServersChanged`) and detects remote active host via `hostReach(current.url).kind !== "local"` | Keeps R4 strictly inside `app/frontend/` without touching `app/desktop/src/` (which belongs to R5); R5 later backs the same shell bridge with `~/.config/hexokit/hosts.yaml` | S:80 R:85 A:90 D:80 |
| 6 | Confident | Hostname edits in `Settings → Remote` commit through `POST /api/tailscale/rename` rather than raw `POST /api/settings` | `POST /api/tailscale/rename` both validates/persists `tailscale.hostname` in `config.yaml` and returns the updated `tailnet.Status` synchronously (including live rename result/error), matching R1's dedicated endpoint | S:65 R:85 A:80 D:75 |

6 assumptions (3 certain, 3 confident, 0 tentative, 0 unresolved).
