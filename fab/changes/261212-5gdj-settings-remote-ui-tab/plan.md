# Plan: Settings → Remote UI Tab (Web + Mobile) & Palette Entries

**Change**: 261212-5gdj-settings-remote-ui-tab
**Intake**: `intake.md`

## Requirements

### Backend: Health Accent Preview

#### R1: Optional `instanceColor` on `GET /api/health`
`GET /api/health` (`app/backend/api/health.go`) SHALL include an optional `"instanceColor"` string field when `settings.Load().InstanceColor != ""` and MUST omit the key when unset.

- **GIVEN** `instance_color` is set to `"blue-2"` in `~/.config/hexokit/config.yaml`
- **WHEN** a client requests `GET /api/health`
- **THEN** the `200 OK` JSON body contains `"instanceColor": "blue-2"` alongside existing fields
- **AND** when `instance_color` is unset, `"instanceColor"` is omitted from the response body

### Frontend: Settings Tab & Addressing

#### R2: `Remote` tab in the singular Settings overlay
`SETTINGS_TABS` (`app/frontend/src/lib/settings-address.ts`) MUST register `"remote"` immediately after `"agents"` (`["general", "appearance", "agents", "remote", "shortcuts", "all"]`), and `SETTINGS_PLACES` MUST expose `remote`, `remoteThisHost`, and `remoteOtherHosts`. `SettingsDialog` (`app/frontend/src/components/settings-dialog.tsx`) MUST render `"Remote"` in the tab rail, mount `<SettingsRemotePanel registry={registry} />` in the `remote` tabpanel (`max-w-3xl`), and keep `?settings=remote` URL-addressable while leaving `Settings → General`'s existing `MCP endpoint` row untouched.

- **GIVEN** a user opens HexoKit with `?settings=remote` or clicks the **Remote** tab in Settings
- **WHEN** the Settings overlay renders
- **THEN** the `Remote` tab is active immediately after `Agents` in the tab rail (vertical on ≥480px, horizontal strip below 480px)
- **AND** `Settings → General` still renders its read-only `MCP endpoint` row unchanged

### Frontend: State Socket & API Client

#### R3: Host-global `event: tailscale` state socket seam
`app/frontend/src/contexts/session-context.tsx` MUST define `TAILSCALE_STATES`, `TailscaleState`, `TailscaleSignal`, `narrowTailscaleSignal(data: unknown)` (narrowing unknown states safely to `state: "off"` with empty/false defaults), a dedicated `TailscaleContext` with raw-JSON-string deduplication in `SessionProvider` for `case "tailscale":`, `useTailscale(): TailscaleSignal | null` (returning `null` outside `SessionProvider`), and an optional `tailscale?: TailscaleSignal | null` prop on `StandaloneSessionContextProvider`.

- **GIVEN** the `/ws/state` socket emits `event: tailscale` with a `ready` payload containing `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`
- **WHEN** `SessionProvider` receives the frame
- **THEN** `useTailscale()` returns the narrowed `TailscaleSignal` without re-rendering when an identical raw payload arrives again
- **AND** a malformed payload with an unrecognized `state` narrows safely to `state: "off"` with `enabled: false` and empty strings

#### R4: Tailscale, Hosts, and Health-Probe API client helpers
`app/frontend/src/api/client.ts` MUST extend `HealthResponse` with optional `canonicalUrl`, `version`, and `instanceColor`, and export typed wrappers for `getTailscaleStatus()`, `postTailscaleLogin(authKey?)`, `postTailscaleLogout()`, `postTailscaleRename(hostname)`, `postTailscaleRetry()`, `getHosts()`, `addHost(req)`, `removeHost(name)`, `checkHosts(req?)`, and `probeRemoteHealth(origin, signal?)` (normalizing the origin, rejecting non-`http`/`https` or credential-bearing URLs, enforcing a 5 s timeout + `AbortSignal`, and requiring HTTP 200 with `status === "ok"`).

- **GIVEN** a caller invokes `addHost({ url: "https://hk-loom2.tail1234.ts.net" })` or `postTailscaleRename("hk-custom")`
- **WHEN** the daemon responds `200 OK` or returns a structured `4xx`/`5xx` JSON error
- **THEN** the wrapper resolves the typed response on `200 OK` and throws an `Error` carrying the server's error message on non-2xx
- **AND** `probeRemoteHealth` rejects invalid origins before issuing any network request

### Frontend: Settings → Remote — Section 1 (`This host`)

#### R5: Built-in Tailscale controls, cert-gated readiness, and error cards
Section 1 of `SettingsRemotePanel` (`app/frontend/src/components/settings-remote-panel.tsx`) MUST render under heading `This host ({hostName})` with `scope="host"` marks and seed once from `GET /api/tailscale/status` when `useTailscale()` is `null` (no polling intervals). It MUST provide:
- Built-in Tailscale switch (`tailscale.enabled`) committing via `registry.commitSetting("tailscale.enabled", on)`.
- Quiet coexistence banner when `!enabled && hostTailscaleServeUrl` displaying the active `tailscale serve` URL.
- Hostname input (`tailscale.hostname`, placeholder `desiredHostname || "hk-<host>"`) committing on Enter/blur via `postTailscaleRename(trimmed || null)` (Escape cancels), showing `fqdn` when known and an inline suffix notice when `hostnameSuffixed` is true.
- 3-step live progress strip (`Signed in → Joined tailnet → HTTPS cert ready`) whenever `enabled || state !== "off"`, reflecting all 8 `TailscaleState` values.
- `needs_login` sign-in external link (`authUrl`) + Copy fallback button.
- Actionable status/error cards for `needs_approval` (with admin machines link), `tailnet_lock` (with `lockCommand` + Copy), and `error` (showing `error`, `hint`, optional `docsUrl` link, and **Retry** button calling `postTailscaleRetry()`).
- Cert-gated **Canonical URL** row + Copy and **MCP endpoint** (`${canonicalUrl}/mcp`) row + Copy rendered ONLY when `canonicalUrl` is non-empty (never showing an unready `tsnet` URL).
- Access control toggle (`Only my Tailscale account` vs `Tailnet members`) committing `tailscale.allow_tailnet_members` (with a note when `tagged` is true).
- Collapsed-by-default **Advanced** disclosure holding the `tailscale.control_url` text setting and a **Sign out** button guarded by an inline two-step confirm calling `postTailscaleLogout()`.

- **GIVEN** `useTailscale()` reports `state: "waiting_cert"`, `enabled: true`, `canonicalUrl: ""`
- **WHEN** `Settings → Remote` renders
- **THEN** the progress strip shows steps 1–2 complete and step 3 active ("HTTPS cert ready")
- **AND** neither the Canonical URL row nor the MCP endpoint row is rendered until `canonicalUrl` becomes non-empty

- **GIVEN** `useTailscale()` reports `state: "tailnet_lock"` with `lockCommand: "tailscale lock sign nodekey:abc"`
- **WHEN** `Settings → Remote` renders
- **THEN** the Tailnet Lock card displays the copyable `tailscale lock sign nodekey:abc` command

#### R6: Desktop Shell remote-host `Peers on {hostName}` subsection
Inside Section 1 (`scope="host"`), `SettingsRemotePanel` MUST render a compact **Peers on `{hostName}`** subsection **ONLY** when `surface === "shell"` AND the currently active Desktop Shell host is remote (`hostReach(current.url).kind !== "local"`). It MUST be omitted in plain browsers/phones and when Desktop Shell views the local host. When shown, it SHALL display the active remote host's `GET /api/hosts` entries (with Remove for non-readOnly entries) and a **`+ Share from this computer`** picker listing eligible non-self, non-local, not-yet-present hosts from `shellServers` that pushes the selected host via `POST /api/hosts/add`.

- **GIVEN** the SPA runs inside Desktop Shell viewing a remote host (`https://hk-loom2.tail1234.ts.net`)
- **WHEN** the user opens `Settings → Remote`
- **THEN** Section 1 renders `Peers on {hostName}` with `+ Share from this computer`
- **AND** when Desktop Shell views a local host (`http://127.0.0.1:6123`) or runs in a plain browser, `Peers on {hostName}` is not rendered

### Frontend: Settings → Remote — Section 2 (`Other hosts`)

#### R7: `+ Add host` inline form with debounced live `/api/health` probe
Section 2 (`Other hosts`) MUST carry `scope="app"` in Desktop Shell and `scope="host"` in plain browser/phone. Its inline `+ Add host` form SHALL accept a pasted `xk whoami` URL and optional custom Name, run a debounced (~300 ms) `probeRemoteHealth` with `AbortController` cleanup, display a live preview of resolved name (`instanceName || hostname`) + host color square (`resolveHostColor(instanceColor)?.hex` when provided, neutral fallback otherwise), and save via `addHost()` (browser) or `addShellHostDirect()` / `addShellHost()` fallback (Desktop Shell), rendering validation/collision/offline errors or warnings inline.

- **GIVEN** a user opens `+ Add host` in browser mode and pastes `https://hk-loom2.tail1234.ts.net`
- **WHEN** `probeRemoteHealth` resolves `{ status: "ok", hostname: "loom2", instanceName: "Loom 2", instanceColor: "teal-2" }`
- **THEN** the inline preview shows the resolved name `Loom 2` and a teal color square before Save
- **AND** clicking Save calls `POST /api/hosts/add`, refreshes the host list, and closes the form

#### R8: Unified `Other hosts` list with reachability, badges, and actions
Section 2 MUST render the unified host list:
- In browser/phone mode: `GET /api/hosts` entries (`hosts.yaml` + read-only `remotes.yaml` SSH entries), running one initial `checkHosts()` on mount plus an explicit **Check** / **Refresh** button (no polling) to populate reachability dots (green reachable, red unreachable, muted unknown/checking) and canonical-URL drift indicators.
- In Desktop Shell mode: non-self `shellServers` from `listShellServers()` kept fresh via `onShellServersChanged()`, displaying each host's cached `accentColor` square and derived transport badge (`tailnet`, `https`, `http`, `ssh`, `local`).
- Each row MUST show color square (with `hostColorOutline` contrast guard), reachability dot (when checked), name + URL, transport badge, **Open** (browser: `window.open(..., "_blank", "noopener,noreferrer")`) or **Switch** (shell: `switchShellServer(id)`), **Copy URL**, and **Remove** (`removeHost` for editable browser entries; inline hint `Remove with: rk remote remove <name>` for read-only SSH entries; `confirmedRemoveShellHost` with inline confirm or `removeShellHost` fallback in Desktop Shell).

- **GIVEN** `GET /api/hosts` returns one `hosts.yaml` tailnet host and one read-only `remotes.yaml` SSH host
- **WHEN** `Settings → Remote` renders in a browser
- **THEN** both rows display with their transport badges (`tailnet`, `ssh`), **Open**, and **Copy URL**
- **AND** the tailnet row offers **Remove** while the SSH row shows the `rk remote remove <name>` guidance instead of deleting

### Frontend: Palette & Mobile Responsiveness

#### R9: Command palette entries for Remote settings and canonical URL copy
`app/frontend/src/lib/palette/remote.ts` MUST provide a pure builder wired into `useGlobalPaletteActions` (`app/frontend/src/hooks/use-global-palette-actions.ts`) registering:
- `Settings: Remote` (`id: "settings-remote"`, always listed, opens `SETTINGS_PLACES.remote`).
- `Remote: Copy canonical URL` (`id: "remote-copy-canonical-url"`, listed ONLY when a non-empty canonical URL is known from `useTailscale()?.canonicalUrl` or `InstanceNameProvider`'s health `canonicalUrl`, copying via `copyToClipboard` with toast feedback).

- **GIVEN** `useTailscale()` has `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`
- **WHEN** the user opens the command palette
- **THEN** both `Settings: Remote` and `Remote: Copy canonical URL` are listed
- **AND** when `canonicalUrl` is empty, only `Settings: Remote` is listed

#### R10: Desktop & mobile responsive layout, e2e coverage, and PR evidence
`Settings → Remote` MUST render cleanly without horizontal overflow or clipped controls at both desktop (`1280×800`) and mobile (`375×812`) viewports using the Settings dialog's `min-[480px]:` breakpoint and `coarse:` touch-target rules. Playwright e2e coverage (`app/frontend/tests/e2e/settings-remote.spec.ts` with Proves/Steps comments) and a web demo recording (`app/frontend/tests/demo/settings-remote.demo.ts`, run via `just demo settings-remote --before`) MUST verify both desktop and mobile viewports.

- **GIVEN** the viewport is `375×812` (mobile)
- **WHEN** the user opens `?settings=remote`
- **THEN** the `Remote` tab is visible/selectable, canonical/MCP URLs wrap without horizontal overflow, and `+ Add host` and host row actions fit within the viewport width

### Non-Goals

- Modifying `app/desktop/src/` to read/write `~/.config/hexokit/hosts.yaml` directly or adding new `runkitShell` preload IPC channels — owned by R5.
- Adding an `Add via SSH` streaming bootstrap flow — owned by R6.
- Adding a QR code button or pairing sheet — deferred to Phase 3 (R7).
- Adding tailnet peer auto-discovery or polling intervals — explicitly prohibited by plan decisions and `code-quality.md`.

### Design Decisions

#### Live `+ Add host` preview probes directly from browser with server-side fallback on Save
**Decision**: Debounce direct `GET <origin>/api/health` calls from the browser for the `+ Add host` preview pill while keeping authoritative registration and offline/self checks on `POST /api/hosts/add` (or `addShellHostDirect` in Desktop Shell).
**Why**: `app/backend/api/router.go` already sets `AllowedOrigins: ["*"]` and `AllowedMethods: [GET, POST, OPTIONS]`, avoiding a new proxy endpoint (Constitution IV) while degrading gracefully when mixed-content or network isolation blocks browser probing.
**Rejected**: Adding a new `POST /api/hosts/probe` backend route just for preview (unnecessary API surface growth for Phase 1).
*Introduced by*: 261212-5gdj-settings-remote-ui-tab

#### Pure `remote` palette builder with dual-source `canonicalUrl`
**Decision**: Implement `buildRemoteActions` in `app/frontend/src/lib/palette/remote.ts` (matching `openai-mcp.ts`) and feed it `tailscale?.canonicalUrl || healthCanonicalUrl`.
**Why**: Guarantees `Remote: Copy canonical URL` is immediately available on initial page load (from `GET /api/health` via `InstanceNameProvider`) as well as live-updating when `tsnet` starts, renames, or stops (`event: tailscale`).
**Rejected**: Reading only `useTailscale()` (misses `canonicalUrl` if the palette opens before `event: tailscale` replays) or fetching `/api/tailscale/status` from the palette hook (extra bootstrap fetch).
*Introduced by*: 261212-5gdj-settings-remote-ui-tab

## Tasks

### Phase 1: Backend & Core Data Seams

- [x] T001 [P] Emit optional `instanceColor` on `GET /api/health` when configured in `app/backend/api/health.go` and add unit tests in `app/backend/api/health_test.go` <!-- R1 -->
- [x] T002 [P] Register `"remote"` tab and `SETTINGS_PLACES` (`remote`, `remoteThisHost`, `remoteOtherHosts`) in `app/frontend/src/lib/settings-address.ts` and update `app/frontend/src/lib/settings-address.test.ts` <!-- R2 -->
- [x] T003 [P] Add `event: tailscale` narrowing (`TailscaleSignal`, `narrowTailscaleSignal`), dedicated `TailscaleContext`, `useTailscale()`, and `StandaloneSessionContextProvider` support in `app/frontend/src/contexts/session-context.tsx`, plus expose `canonicalUrl` from `app/frontend/src/contexts/instance-name-context.tsx`, with unit tests in `app/frontend/src/contexts/session-context.test.tsx` <!-- R3 -->
- [x] T004 [P] Add Tailscale (`/api/tailscale/*`), Hosts (`/api/hosts*`), `HealthResponse` (`canonicalUrl`, `version`, `instanceColor`), and `probeRemoteHealth()` helpers in `app/frontend/src/api/client.ts` with unit tests in `app/frontend/src/api/client.test.ts` <!-- R4 -->

### Phase 2: Core UI Implementation

- [x] T005 Build Section 1 (`This host ({hostName})`, `scope="host"`) subcomponents — Tailscale switch, coexistence banner, hostname live-rename input + suffix notice, 3-step progress strip, sign-in link + copy, actionable state/error cards + Retry, cert-gated Canonical URL & MCP rows, access control toggle, collapsed Advanced (control server URL + confirmed sign out), and Desktop Shell remote-host `Peers on {hostName}` + `+ Share from this computer` — in `app/frontend/src/components/settings-remote-this-host.tsx` <!-- R5 -->
- [x] T006 Build Section 2 (`Other hosts`, `scope="app"` in shell / `scope="host"` in browser) subcomponents — inline `+ Add host` form with debounced `probeRemoteHealth` preview (name + accent swatch) and unified host list (color square, reachability dot, transport badge, Open/Switch, Copy URL, Remove / SSH read-only hint) — in `app/frontend/src/components/settings-remote-other-hosts.tsx` <!-- R7 -->
- [x] T007 Compose `SettingsRemotePanel` in `app/frontend/src/components/settings-remote-panel.tsx` (coordinating `useTailscale()`, seed `getTailscaleStatus()`, `getHosts()`/`checkHosts()`, `listShellServers()` + `onShellServersChanged()`, and `Peers on {hostName}` visibility) and wire the `remote` tab into `app/frontend/src/components/settings-dialog.tsx` <!-- R2 -->

### Phase 3: Palette, Unit Tests & Responsive Wiring

- [x] T008 [P] Implement `buildRemoteActions` in `app/frontend/src/lib/palette/remote.ts` (+ `app/frontend/src/lib/palette/remote.test.ts`), wire `Settings: Remote` and `Remote: Copy canonical URL` into `app/frontend/src/hooks/use-global-palette-actions.ts`, and update `app/frontend/src/hooks/use-global-palette-actions.test.tsx` and any `session-context` mocks (`app/frontend/src/app.test.tsx`, `app/frontend/src/components/settings-dialog.test.tsx`) <!-- R9 -->
- [x] T009 Write comprehensive Vitest unit tests in `app/frontend/src/components/settings-remote-panel.test.tsx` covering every `TailscaleState`, coexistence banner, hostname suffixing, cert-gated URLs, access control, collapsed Advanced + sign-out confirm, `+ Add host` live probe preview + save + errors, unified host list + reachability + SSH read-only hint, Desktop Shell `scope="app"` vs browser `scope="host"`, and remote-host `Peers on {hostName}` + `+ Share from this computer` <!-- R5 -->

### Phase 4: E2E Verification, PR Evidence & Full Gates

- [x] T010 Write Playwright e2e spec `app/frontend/tests/e2e/settings-remote.spec.ts` (with file header and Proves/Steps JSDoc comments per Constitution § Test Intent Comments) verifying desktop & mobile viewports, `?settings=remote`, palette entries, Tailscale states, and host add/list/remove <!-- R10 -->
- [x] T011 Author web demo spec `app/frontend/tests/demo/settings-remote.demo.ts`, run `just demo settings-remote --before` (desktop + mobile recordings), and run full verification gates (`just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-remote"`, `just build`) <!-- R10 -->

## Execution Order

- T001, T002, T003, T004 are independent and parallelizable.
- T005 and T006 depend on T002, T003, T004.
- T007 depends on T002, T005, T006.
- T008 depends on T002, T003.
- T009 depends on T005, T006, T007.
- T010 and T011 depend on T001–T009.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `GET /api/health` emits `"instanceColor"` when `instance_color` is set and omits it when unset
- [x] A-002 R2: `Settings → Remote` appears right after `Agents` in the Settings tab rail, is URL-addressable via `?settings=remote`, and leaves `Settings → General`'s `MCP endpoint` row intact
- [x] A-003 R3: `SessionProvider` handles `event: tailscale` with raw-payload dedup and `useTailscale()` exposes the narrowed `TailscaleSignal` (returning `null` outside the provider)
- [x] A-004 R4: `app/frontend/src/api/client.ts` exports typed Tailscale, Hosts, updated `HealthResponse`, and `probeRemoteHealth` helpers
- [x] A-005 R5: Section 1 (`This host ({hostName})`, `scope="host"`) renders the Tailscale switch, coexistence banner, hostname rename input + suffix note, 3-step live progress strip, sign-in link + copy, actionable state/error cards + Retry, cert-gated Canonical URL & MCP rows, access control toggle, and collapsed Advanced (control URL + confirmed sign out)
- [x] A-006 R6: Compact `Peers on {hostName}` with `+ Share from this computer` renders inside Section 1 ONLY in Desktop Shell when viewing a remote host and is hidden for local host and browser surfaces
- [x] A-007 R7: Section 2 (`Other hosts`) carries `scope="app"` in Desktop Shell and `scope="host"` in browser, with `+ Add host` live `/api/health` probe preview (resolved name + color swatch) and Save wiring
- [x] A-008 R8: Unified host list renders color square, reachability dot, transport badge (`tailnet`/`https`/`http`/`ssh`/`local`), Open/Switch, Copy URL, and Remove (with `rk remote remove <name>` guidance on read-only SSH entries)
- [x] A-009 R9: Command palette registers `Settings: Remote` always and `Remote: Copy canonical URL` only when a non-empty canonical URL is present
- [x] A-010 R10: Desktop (`1280×800`) and mobile (`375×812`) viewports render `Settings → Remote` without horizontal overflow or clipped controls, verified by Playwright e2e and `just demo settings-remote --before`

### Behavioral Correctness

- [x] A-011 R5: Canonical URL and MCP endpoint rows in `Settings → Remote` never display an unready `tsnet` URL before `canonicalUrl` is populated (cert-gated readiness)
- [x] A-012 R6: Desktop Shell viewing a local host (`hostReach(url).kind === "local"`) does not duplicate the host list under Section 1
- [x] A-013 R9: `Remote: Copy canonical URL` copies the active canonical URL via `copyToClipboard` and raises a toast; it disappears immediately when canonical URL clears

### Scenario Coverage

- [x] A-014 R3: Unit tests cover `event: tailscale` replay, raw-payload dedup, and malformed-payload narrowing to safe `off` defaults
- [x] A-015 R5: Unit tests cover all 8 `TailscaleState` values (`off`, `starting`, `needs_login`, `needs_approval`, `tailnet_lock`, `waiting_cert`, `ready`, `error`), coexistence banner, hostname suffixing, and sign-out confirmation
- [x] A-016 R7: Unit tests cover `+ Add host` live probe success, unreachable fallback, save success, and error handling across browser and Desktop Shell surfaces
- [x] A-017 R10: `app/frontend/tests/e2e/settings-remote.spec.ts` carries file-header and per-test Proves/Steps JSDoc comments and passes on the worktree e2e rig

### Edge Cases & Error Handling

- [x] A-018 R4: `probeRemoteHealth` rejects malformed, non-HTTP(S), or credential-bearing URLs client-side and cancels in-flight probes on input edit or unmount
- [x] A-019 R5: Failed Tailscale rename, logout, retry, or settings commits render inline errors without dropping user input or crashing the panel
- [x] A-020 R8: Unreachable peers render a red reachability indicator and failed `GET /api/hosts` or `POST /api/hosts/add` errors surface inline

### Code Quality

- [x] A-021 Pattern consistency: New components, hooks, palette builders, and tests follow existing Settings (`settings-openai-mcp.tsx`, `text-setting-core.tsx`, `settings-scope-mark.tsx`) and palette (`lib/palette/openai-mcp.ts`) conventions
- [x] A-022 No unnecessary duplication: Reuses `BoolToggle`, `CopyValueButton`, `PreferenceRow`, `SettingsTopic`, `useTextSettingDraft`, `controlClass`, `copyToClipboard`, `hostColorOutline`, `resolveHostColor`, and `hostReach`
- [x] A-023 Type narrowing over assertions: Uses structural narrowing guards rather than unsafe `as` casts for wire payloads and shell bridge checks
- [x] A-024 No client polling: Live Tailscale status rides `/ws/state` `event: tailscale` with a one-shot mount seed, and host reachability checks run on mount/explicit action only (no `setInterval`)
- [x] A-025 Focused functions & clean verification gates: Functions stay focused (<50 lines where practical), comments state constraints not narration, and `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, and `just build` pass

### Security

- [x] A-026 R4: External links (`authUrl`, `docsUrl`, browser **Open**) validate `http:`/`https:` scheme and open with `rel="noopener noreferrer"` (no `javascript:` injection)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Place `Remote` right after `Agents` in `SETTINGS_TABS` | Matches plan R4 proposal and intake Assumption #1 | S:85 R:95 A:90 D:85 |
| 2 | Certain | Keep `Settings → General`'s `MCP endpoint` row untouched and also show `${canonicalUrl}/mcp` in `Settings → Remote` | Matches plan R4 proposal and intake Assumption #2 | S:85 R:95 A:90 D:85 |
| 3 | Confident | Emit optional `instanceColor` from `GET /api/health` when set | Enables peer accent color square in live `+ Add host` preview without a second round-trip or new route; backward-compatible | S:65 R:85 A:80 D:70 |
| 4 | Confident | Expose `canonicalUrl` alongside `hostname`/`instanceName` from `InstanceNameProvider` (already fetching `GET /api/health` once at mount) | Gives `useGlobalPaletteActions` immediate initial `canonicalUrl` without adding a duplicate `/api/health` fetch | S:75 R:90 A:85 D:80 |
| 5 | Confident | Use `POST /api/tailscale/rename` for the Hostname field in `Settings → Remote` | Persists `tailscale.hostname` and synchronously returns live rename status/errors | S:65 R:85 A:80 D:75 |

5 assumptions (2 certain, 3 confident, 0 tentative).
