# Plan: Desktop Shell `hosts.yaml` Alignment, `runkitShell` Bridge & `canonicalUrl` Dedupe (R5)

**Change**: 261213-sniw-desktop-hosts-yaml-canonical-url
**Intake**: `intake.md`

## Requirements

### Desktop Shell: Direct `hosts.yaml` Disk Store

#### R1: Config-root `hosts.yaml` path resolution
`app/desktop/src/hosts-yaml.ts` MUST resolve the shared `hosts.yaml` path identically to Go's `internal/hosts.DefaultPath()` and `internal/apphome.ConfigDir()`: honor a non-whitespace `RK_CONFIG_DIR` environment variable first (`join(rkConfigDir, "hosts.yaml")`), otherwise resolve `$HOME/.config/<dir>/hosts.yaml` where `<dir>` is `hexokit` if `$HOME/.config/hexokit` exists, else `run-kit` if `$HOME/.config/run-kit` exists, else `hexokit`. It MUST NOT consult `$XDG_CONFIG_HOME` or Electron's `userData` directory.

- **GIVEN** `RK_CONFIG_DIR` is unset and `$XDG_CONFIG_HOME` is set to `/tmp/custom-xdg`
- **WHEN** `resolveHostsYamlPath()` runs with a home directory containing no legacy `run-kit` dir
- **THEN** it returns `<home>/.config/hexokit/hosts.yaml` and ignores `$XDG_CONFIG_HOME`

- **GIVEN** `RK_CONFIG_DIR` is set to `/tmp/e2e-config`
- **WHEN** `resolveHostsYamlPath()` runs
- **THEN** it returns `/tmp/e2e-config/hosts.yaml`

#### R2: Zero-dependency strict v1 `hosts.yaml` parsing, validation, and atomic persistence
`app/desktop/src/hosts-yaml.ts` MUST remain electron-free and introduce zero runtime dependencies in `app/desktop/package.json`. It SHALL parse and serialize the `hosts.yaml` schema (`version: 1`, `hosts: [{ name, url, canonical_url? }]`) compatibly with Go's `gopkg.in/yaml.v3` (both 2-space and 4-space indentation, comments, quoted scalars, CRLF, and `hosts: []`), enforce strict read/write validation matching `app/backend/internal/hosts/validate.go` (valid host name `^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`, unique names, normalized `http://`/`https://` bare origin with no credentials/whitespace/control characters/path/query/fragment), write atomically via temp-file-then-rename (`mode 0o644`), and fail soft without modifying corrupt or unsupported-version files.

- **GIVEN** a `hosts.yaml` written by Go `gopkg.in/yaml.v3` with 4-space sequence indentation and `canonical_url`
- **WHEN** `loadHostsYaml(path)` parses it and `saveHostsYaml(path, file)` serializes it back
- **THEN** all entries round-trip accurately with `version: 1` and remain valid for Go's `internal/hosts.Load`

- **GIVEN** a hand-edited `hosts.yaml` containing embedded URL credentials (`https://u:p@box.ts.net`), duplicate host names, or `version: 2`
- **WHEN** `loadHostsYaml(path)` or `mutateHostsYaml(path, fn)` runs
- **THEN** it returns `{ ok: false, error }` and leaves the file on disk completely untouched

### Desktop Shell: `hosts.json` ↔ `hosts.yaml` Sync & `canonicalUrl` Identity

#### R3: Schema v1 additive fields and direct-remote scope boundary
`app/desktop/src/hosts.ts` MUST keep `<userData>/hosts.json` at schema `version: 1` with additive, read-tolerant optional fields: `canonicalUrl?: string` on `HostEntry` and `HostInfo`, `remote?: string` on `HostInfo`, and `hostsYamlSeeded?: boolean` on `HostList`. Only direct remote entries (`isDirectRemoteEntry(entry)`: non-empty `remote` absent AND `!isLoopbackOrigin(entry.url)`) SHALL synchronize with `hosts.yaml`; loopback entries (local daemon) and SSH tunnel entries (`entry.remote` present) MUST remain viewer-local in `hosts.json` and MUST NOT be written to `hosts.yaml`.

- **GIVEN** `hosts.json` contains a local loopback host (`http://127.0.0.1:6123`), an SSH tunnel host (`http://127.0.0.1:3100`, `remote: "buildbox"`), and a direct Tailscale host (`https://hk-loom2.tail1234.ts.net`)
- **WHEN** `syncHostsWithYaml(dir, yamlPath)` runs on first launch after upgrade
- **THEN** only `https://hk-loom2.tail1234.ts.net` is written to `hosts.yaml`
- **AND** all three entries, their UUID `id`s, `lastPath`, `accentColor`, `activeId`, and list order are preserved in `hosts.json`

#### R4: First-launch upgrade seed, external-writes-win reconciliation, and origin → `canonical_url` join key
`syncHostsWithYaml(dir, yamlPath)` MUST distinguish first-launch seeding (`!list.hostsYamlSeeded`) from subsequent syncs (`list.hostsYamlSeeded === true`):
- On first launch, existing non-loopback non-remote `hosts.json` entries seed into `hosts.yaml` (sanitizing names to valid unique `hosts.yaml` identifiers), external `hosts.yaml` entries import into `hosts.json`, `canonicalUrl` merges bidirectionally, and `hostsYamlSeeded: true` is persisted.
- On subsequent syncs, `hosts.yaml` is authoritative for direct remote entries (Constitution II: external writes win): entries join by normalized `url` first and fall back to normalized `canonical_url`; matched entries keep their `id` (protecting `persist:rk-web:<host.id>` cookie jars and `windows.json`), `accentColor`, and list order while updating `name`, `url` (dropping `lastPath` only when `url` changes), and `canonicalUrl`; externally added entries append; externally removed entries are deleted from `hosts.json` and returned in `removedIds`.
- On a corrupt `hosts.yaml`, sync MUST fail soft (return `yamlError`, `changed: false`, `removedIds: []`, touching neither file). On a no-op sync, `hosts.json` MUST NOT be rewritten.

- **GIVEN** `hostsYamlSeeded` is `true` and an entry `{ id: "u1", name: "loom2", url: "https://hk-loom2.tail1234.ts.net", accentColor: "#8b7ff0", lastPath: "/work/@1" }` exists in `hosts.json`
- **WHEN** `hosts.yaml` is edited externally to rename `loom2` to `buildbox` at the same URL and `syncHostsWithYaml` runs
- **THEN** the entry keeps `id: "u1"`, `accentColor: "#8b7ff0"`, and `lastPath: "/work/@1"`, while `name` updates to `"buildbox"`

- **GIVEN** `hostsYamlSeeded` is `true` and an external `xk hosts remove buildbox` deletes `buildbox` from `hosts.yaml`
- **WHEN** `syncHostsWithYaml` runs
- **THEN** `u1` is removed from `hosts.json` and returned in `removedIds`

#### R5: `hosts.yaml`-aligned mutators and `canonicalUrl` self/duplicate dedupe
When given a `yamlPath`, `addHost`, `removeHost`, `setHostName`, `setHostUrl`, and `setHostCanonicalUrl` in `app/desktop/src/hosts.ts` MUST persist direct-remote changes to `hosts.yaml` before updating `hosts.json` (Constitution II: durable before acknowledged), while viewer-only mutators (`moveHost`, `setHostLastPath`, `setHostAccentColor`, `setActiveHost`) touch `hosts.json` only. `findHostByIdentity(list, origin, canonicalUrl?)` MUST match any existing entry whose normalized `url` or `canonicalUrl` equals either the candidate `origin` or `canonicalUrl`. Sync MUST skip importing a `hosts.yaml` entry whose `url` or `canonical_url` matches a local loopback entry's `canonicalUrl`.

- **GIVEN** a local loopback entry `{ id: "local-1", name: "macbook", url: "http://127.0.0.1:6123", canonicalUrl: "https://hk-macbook.tail1234.ts.net" }` exists in `hosts.json`
- **WHEN** `findHostByIdentity(list, "https://hk-macbook.tail1234.ts.net")` runs or `syncHostsWithYaml` encounters `https://hk-macbook.tail1234.ts.net` in `hosts.yaml`
- **THEN** `findHostByIdentity` returns the `local-1` entry and `syncHostsWithYaml` does not append a duplicate entry

### Desktop Shell: Main Process Sync & Preload Bridge

#### R6: Refresh-on-focus and demand reconciliation in `app/desktop/src/main.ts`
`app/desktop/src/main.ts` MUST reconcile `hosts.json` against `resolveHostsYamlPath()` at startup (after legacy userData migration, before `restoreOrOpenInitial()`), on every BrowserWindow `focus` event, when opening Welcome Host Hub (`showWelcome`), and inside `servers:list` and `hosts:list` IPC handlers, without installing a long-lived `fs.watch` watcher. When reconciliation reports `removedIds`, main MUST call `closeHostProxyListener` and `destroyHostViews` for each removed host; when `changed` is `true`, main MUST call `rebuildMenu()` and `notifyServersChanged()`.

- **GIVEN** Desktop Shell is running and a user adds or removes a peer in `hosts.yaml` from a terminal
- **WHEN** the Desktop Shell window regains focus or Settings → Remote / Welcome Host Hub requests the host list
- **THEN** the updated host list is reconciled, views for removed hosts are destroyed, the native menu rebuilds, and `servers:changed` broadcasts to host views

#### R7: Extended `/api/health` parsing, duplicate guard across all add paths, and Welcome sync
`pingServer` in `app/desktop/src/main.ts` MUST parse optional `instanceName`, validated `canonicalUrl`, validated `instanceColor`, `version`, `os`, and `latencyMs` from `/api/health`. All add entry points (`hosts:add`, `servers:add-direct`, `welcome:add-host`) MUST reject duplicates matching `findHostByIdentity(list, origin, canonicalUrl)` with a structured error naming the existing entry (`Already registered as "<name>" (<url>)`). `connectToLocalOrigin` MUST check `findHostByIdentity`, switch to an existing match, and record any newly discovered `canonicalUrl`. `welcome.ts` MUST forward probed `canonicalUrl` to `welcome:add-host` and refresh "Your Hosts" on `servers:changed`.

- **GIVEN** local host `"macbook"` (`http://127.0.0.1:6123`) has recorded `canonicalUrl: "https://hk-macbook.tail1234.ts.net"`
- **WHEN** a user submits `https://hk-macbook.tail1234.ts.net` via `hosts:add`, `servers:add-direct`, or `welcome:add-host`
- **THEN** main refuses the add and returns `{ ok: false, error: 'Already registered as "macbook" (http://127.0.0.1:6123)' }` without modifying `hosts.json` or `hosts.yaml`

#### R8: Additive `runkitShell.hosts` and `runkitShell.canonicalUrl` bridge groups
`app/desktop/src/preload.ts` and `app/desktop/src/main.ts` MUST expose two additive, sender-gated bridge groups alongside the frozen `runkitShell.servers` contract:
- `window.runkitShell.canonicalUrl.set(url: string)` → `canonical-url:set` (`isHostsSender`, view-resolved via `findViewByWebContentsId`): accepts `""` (clear) or a strict `http(s)` bare origin, persists via `setHostCanonicalUrl(..., resolveHostsYamlPath())`, and notifies `servers:changed`.
- `window.runkitShell.hosts` (`list`, `add`, `remove`, `switch`, `probe`, `check`, `onChanged`):
  - `hosts:list` (`isHostsSender`): reconciles `hosts.yaml` and returns `{ ok: true, hosts: HostInfo[] }` with view-registry joins (`waiting`, nameplate, `current`) and `canonicalUrl`/`remote`.
  - `hosts:add` (`isHostsSender`): normalizes URL, probes `/api/health` from main process (5 s timeout), checks `findHostByIdentity`, persists to `hosts.yaml` + `hosts.json` (deriving name from explicit `name` → `instanceName` → `hostname` → origin; allows offline save with warning when explicit `name` is provided), rebuilds menu + broadcasts `servers:changed`, and switches views ONLY when `switchToHost === true` (default `false`).
  - `hosts:remove` (`isHostsMutationSender`): runs `removeHostEverywhere(id)` (which removes from `hosts.yaml` + `hosts.json`).
  - `hosts:switch` (`isHostsSender`): switches the sender's window via `switchToHost(win, id)`.
  - `hosts:probe` (`isHostsSender`): runs main-process `pingServer` for live `/api/health` preview without browser CORS/mixed-content blockage.
  - `hosts:check` (`isHostsSender`): concurrently probes `/api/health` (bounded concurrency 8, 5 s timeout) for all or specified hosts, returning `{ id, name, url, reachable, latencyMs?, version?, canonicalUrl?, drift?, error? }`.
  - `onChanged`: subscribes to `servers:changed` and returns an unsubscribe function.

- **GIVEN** Desktop Shell is currently viewing a remote host tab (`https://hk-loom2.tail1234.ts.net`)
- **WHEN** Settings → Remote invokes `runkitShell.hosts.add({ url: "https://hk-box3.tail1234.ts.net", name: "box3" })`
- **THEN** `box3` is persisted to THIS computer's `hosts.yaml` and `hosts.json` without switching away from `loom2`

### Frontend SPA: Shell Bridge Consumer & `canonicalUrl` Reporting

#### R9: Structurally-narrowed `lib/shell.ts` wrappers and `ShellCanonicalUrlReporter`
`app/frontend/src/lib/shell.ts` MUST extend `ShellServer` with optional `canonicalUrl?: string` and `remote?: string` (strict-when-present narrowing in `isShellServer`) and provide never-throw, structurally-narrowed wrappers (`setShellCanonicalUrl`, `canUseShellHosts`, `listShellHosts`, `addShellHostEntry`, `removeShellHostEntry`, `switchShellHostEntry`, `probeShellHost`, `checkShellHosts`, `onShellHostsChanged`) that degrade cleanly to `null`/`false`/no-op on browsers and older shells. `app/frontend/src/components/desktop-shell/canonical-url-reporter.tsx` MUST mount alongside `ShellAccentReporter` and `ShellNameplateReporter` in `app/frontend/src/app.tsx` under `{isShell() && ...}` and report live `canonicalUrl` (`useTailscale()?.canonicalUrl`, falling back to `useHealthCanonicalUrl() ?? ""`) on initial resolve and every change (including clearing to `""`).

- **GIVEN** the SPA runs inside Desktop Shell and `event: tailscale` transitions from `off` to `ready` with `canonicalUrl: "https://hk-macbook.tail1234.ts.net"`, then later back to `off`
- **WHEN** `ShellCanonicalUrlReporter` renders through those state transitions
- **THEN** it calls `setShellCanonicalUrl("https://hk-macbook.tail1234.ts.net")` once and later calls `setShellCanonicalUrl("")` once

#### R10: `Settings → Remote` Desktop Shell alignment (`Other hosts`, reachability, canonical URL copy, local-host sharing)
`app/frontend/src/components/settings-remote-panel.tsx` and `settings-remote-other-hosts.tsx` MUST consume `runkitShell.hosts` when `surface === "shell"` and `canUseShellHosts()` is true (falling back to `runkitShell.servers` on older shells):
- Display live reachability dots, **Check reachability**, and `canonicalUrl` drift warnings in Desktop Shell mode via `checkShellHosts()`.
- In `AddHostForm`, probe via `probeShellHost(origin)` and save via `addShellHostEntry({ url: origin, name: trimmedName })`, keeping Settings → Remote open, surfacing offline save warnings and self/duplicate `canonicalUrl` errors inline.
- In `OtherHostRow`, when `item.canonicalUrl` is present and differs from `item.url`, display `item.canonicalUrl` and provide a `Copy canonical URL` button alongside `Copy URL`.
- In `deriveShellTransport`, classify entries carrying non-empty `remote` as `"ssh"` before URL heuristics.
- In **Peers on `{hostName}` → `+ Share from this computer`**, include local loopback entries that carry a non-empty `canonicalUrl` (sharing `server.canonicalUrl` instead of `http://127.0.0.1:<port>`) and dedupe candidates against existing remote peers by both `url` and `canonicalUrl`.

- **GIVEN** Desktop Shell is viewing remote host `loom2` while local host `macbook` (`http://127.0.0.1:6123`) has `canonicalUrl: "https://hk-macbook.tail1234.ts.net"`
- **WHEN** the user opens Settings → Remote on `loom2`
- **THEN** **Other hosts** shows `macbook` with its canonical URL and a `Copy canonical URL` button, shows live reachability indicators, and **Peers on `loom2` → `+ Share from this computer`** offers `macbook` sharing `https://hk-macbook.tail1234.ts.net`

### Non-Goals

- Auto-discovery of tailnet peers — explicitly excluded by plan Decisions.
- Outbound `tsnet` dialing inside Electron or SSH bootstrap `--tailscale` (R6) or QR code shortcut (R7) — separate phases.
- Modifying `app/backend/` (`internal/hosts`, `internal/remote`, `rk url`, `/api/hosts*`) — already shipped in R1/R3 and intentionally untouched.
- Adding a runtime `yaml` npm dependency to `app/desktop/package.json` — `app/desktop` keeps zero runtime dependencies.

### Design Decisions

#### Zero-dependency strict v1 YAML store in `app/desktop/src/hosts-yaml.ts`
**Decision**: Implement a dedicated strict parser/serializer for the fixed `hosts.yaml` v1 schema (`version: 1`, `hosts: [{ name, url, canonical_url? }]`) directly in `app/desktop/src/hosts-yaml.ts` rather than adding a runtime `yaml` npm package.
**Why**: Preserves `app/desktop`'s zero-runtime-dependency package shape (`badge.ts` precedent), stays electron-free for `node --test`, and enforces Go's exact `internal/hosts/validate.go` read/write boundaries without YAML gadget surface.
**Rejected**: Adding `yaml` / `js-yaml` as a runtime dependency in `app/desktop/package.json` (expands packaged app dependencies for a 3-field fixed schema).
*Introduced by*: 261213-sniw-desktop-hosts-yaml-canonical-url

#### Additive `hostsYamlSeeded` flag on `HostList` v1 to separate upgrade seed from external removal
**Decision**: Persist an optional, read-tolerant `hostsYamlSeeded?: boolean` field on `HostList` in `<userData>/hosts.json` (keeping schema `version: 1`).
**Why**: On first launch after upgrade, existing non-loopback `hosts.json` entries must seed `hosts.yaml` without data loss; on subsequent launches and window-focus syncs, entries deleted externally via `xk hosts remove` must be removed from `hosts.json` rather than resurrected into `hosts.yaml`.
**Rejected**: Unconditional union sync (resurrects externally deleted hosts) or unconditional `hosts.yaml`-replaces-`hosts.json` on startup (wipes existing users' Desktop Shell hosts on upgrade).
*Introduced by*: 261213-sniw-desktop-hosts-yaml-canonical-url

#### Additive `runkitShell.hosts` and `runkitShell.canonicalUrl` bridge groups alongside frozen `runkitShell.servers`
**Decision**: Expose `window.runkitShell.hosts` (`list`/`add`/`remove`/`switch`/`probe`/`check`/`onChanged`) and `window.runkitShell.canonicalUrl.set` as additive groups rather than changing `servers:add-direct`'s switch-immediately semantics.
**Why**: Keeps the Titlebar Strip's `+ Add Host…` dialog and older-SPA skew contracts intact while giving Settings → Remote → Other hosts non-switching add, offline-with-name support, main-process CORS-free probing/reachability checks, and live `canonicalUrl` identity reporting with graceful older-shell fallback.
**Rejected**: Mutating `servers:add-direct` to stop switching (breaks Titlebar Strip UX) or probing from the renderer (blocked by CORS/mixed-content when viewing an `https://` remote host).
*Introduced by*: 261213-sniw-desktop-hosts-yaml-canonical-url

## Tasks

### Phase 1: Core `hosts.yaml` & Store Alignment

- [x] T001 Create electron-free `app/desktop/src/hosts-yaml.ts` implementing `resolveHostsYamlPath`, `normalizeStrictOrigin`, `validateYamlHostName`, `sanitizeYamlHostName`, `parseHostsYaml`, `serializeHostsYaml`, `loadHostsYaml`, `saveHostsYaml`, and `mutateHostsYaml` <!-- R1 -->
- [x] T002 Create `app/desktop/src/hosts-yaml.test.ts` covering path resolution (`RK_CONFIG_DIR`, `hexokit` vs `run-kit` dual-read, ignoring `$XDG_CONFIG_HOME`), Go `yaml.v3` 4-space & 2-space/quoted/commented round-trip parsing, strict validation, collision suffixing, atomic saves, and non-clobbering corrupt-file rejection <!-- R2 -->
- [x] T003 Update `app/desktop/src/hosts.ts` with additive `canonicalUrl`/`hostsYamlSeeded`/`remote` projection fields, `isDirectRemoteEntry`, `findHostByIdentity`, `setHostCanonicalUrl`, `syncHostsWithYaml` (upgrade seed + external-writes-win reconciliation keyed on normalized `url` → `canonical_url`), and optional `yamlPath` alignment across `addHost`, `removeHost`, `setHostName`, and `setHostUrl` <!-- R3 -->
- [x] T004 Extend `app/desktop/src/hosts.test.ts` with unit tests for `canonicalUrl` persistence/tolerant parsing, `isDirectRemoteEntry`, `findHostByIdentity`, first-launch upgrade seeding, external add/remove/rename/URL-change reconciliation, `canonical_url` fallback join, local `canonicalUrl` self-dedupe, corrupt-YAML fail-soft, and no-op write suppression <!-- R4 -->

### Phase 2: Main Process Sync, Preload Bridge & Welcome Integration

- [x] T005 Update `app/desktop/src/preload.ts` to expose additive `window.runkitShell.canonicalUrl.set` and `window.runkitShell.hosts` (`list`, `add`, `remove`, `switch`, `probe`, `check`, `onChanged`) plus optional `canonicalUrl` on `__welcome.addHost` <!-- R8 -->
- [x] T006 Update `app/desktop/src/main.ts` to wire `reconcileHostsYaml()` on startup, window `focus`, `showWelcome`, `servers:list`, and `hosts:list`; pass `resolveHostsYamlPath()` to host store mutators; extend `pingServer`/`parseHealthBody` with `instanceName`/`canonicalUrl`/`instanceColor`/`version`/`os`/`latencyMs`; enforce `findHostByIdentity` dedupe across `welcome:add-host`, `servers:add-direct`, `hosts:add`, and `connectToLocalOrigin`; and implement `canonical-url:set` and `hosts:{list,add,remove,switch,probe,check}` IPC handlers <!-- R6 -->
- [x] T007 Update `app/desktop/src/welcome/welcome.ts` to pass probed `canonicalUrl` to `welcome:add-host` and refresh "Your Hosts" on `servers:changed` <!-- R7 -->

### Phase 3: Frontend SPA Consumer & `canonicalUrl` Reporter

- [x] T008 Update `app/frontend/src/lib/shell.ts` and `app/frontend/src/lib/shell.test.ts` to narrow optional `canonicalUrl`/`remote` on `ShellServer` and add `setShellCanonicalUrl` and `runkitShell.hosts` wrappers (`canUseShellHosts`, `listShellHosts`, `addShellHostEntry`, `removeShellHostEntry`, `switchShellHostEntry`, `probeShellHost`, `checkShellHosts`, `onShellHostsChanged`) with older-shell fallback tests <!-- R9 -->
- [x] T009 [P] Create `app/frontend/src/components/desktop-shell/canonical-url-reporter.tsx`, mount it under `{isShell() && ...}` in `app/frontend/src/app.tsx`, and add unit tests in `app/frontend/src/components/desktop-shell/canonical-url-reporter.test.tsx` <!-- R9 -->
- [x] T010 Update `app/frontend/src/components/settings-remote-panel.tsx`, `app/frontend/src/components/settings-remote-other-hosts.tsx`, and `app/frontend/src/components/settings-remote-panel.test.tsx` to consume `runkitShell.hosts` in Desktop Shell mode (live reachability & drift via `checkShellHosts`, CORS-free `probeShellHost`, non-switching `addShellHostEntry` with offline-name warning & duplicate errors, `Copy canonical URL` when `canonicalUrl` differs from `url`, `remote`-first SSH transport derivation, and sharing local hosts via `canonicalUrl` in **Peers on `{hostName}`**) <!-- R10 -->

### Phase 4: Electron E2E, Shell Demo Evidence & Verification

- [x] T011 Update `app/desktop/tests/e2e/_shell.ts` (`launchShell` defaults `RK_CONFIG_DIR: configHome`, overridable via `opts.env`) and add `app/desktop/tests/e2e/hosts-yaml-sync.spec.ts` with `Proves:`/`Steps:` JSDoc intent comments verifying `hosts.yaml` write/remove, focus/demand reconciliation of external edits, and `canonicalUrl` self-dedupe + copy <!-- R5 -->
- [x] T012 Create shell demo spec `app/desktop/tests/demo/desktop-hosts-yaml.demo.ts`, run desktop unit tests, frontend typecheck + unit tests, desktop e2e tests, and verify the build <!-- R10 -->

## Execution Order

- T001 blocks T002 and T003; T003 blocks T004 and T006.
- T005 and T006 depend on T003; T007 pairs with T005–T006.
- T008 blocks T009 and T010; T009 can run in parallel with T010 once T008 is done.
- T011 and T012 run after Phases 1–3 compile cleanly.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `resolveHostsYamlPath` resolves `RK_CONFIG_DIR` first, else `$HOME/.config/<hexokit|run-kit>/hosts.yaml` via dual-read, and ignores `$XDG_CONFIG_HOME`
- [x] A-002 R2: `hosts-yaml.ts` parses Go `yaml.v3` 4-space and hand-edited 2-space/quoted/commented YAML, validates names/origins/uniqueness, writes atomically via tmp+rename, keeps zero runtime deps in `app/desktop/package.json`, and never clobbers corrupt files
- [x] A-003 R3: `hosts.ts` preserves schema `version: 1` with tolerant optional `canonicalUrl`, `hostsYamlSeeded`, and `HostInfo.remote`, syncing only non-loopback non-SSH entries to `hosts.yaml`
- [x] A-004 R4: `syncHostsWithYaml` seeds existing non-loopback entries on first launch (`hostsYamlSeeded`), reconciles external additions/removals/renames/URL updates on subsequent syncs keyed on normalized `url` → `canonical_url` while preserving viewer metadata (`id`, `accentColor`, `lastPath`, order), and fails soft on corrupt `hosts.yaml`
- [x] A-005 R5: `addHost`/`removeHost`/`setHostName`/`setHostUrl`/`setHostCanonicalUrl` write direct-remote mutations to `hosts.yaml` before `hosts.json`, while `findHostByIdentity` and sync self-dedupe prevent duplicate/self entries via `origin` or `canonicalUrl`
- [x] A-006 R6: `main.ts` reconciles `hosts.yaml` on startup, window `focus`, `showWelcome`, `servers:list`, and `hosts:list` without `fs.watch`, tearing down views/listeners for externally removed hosts and rebuilding menu + broadcasting `servers:changed`
- [x] A-007 R7: `pingServer` parses `instanceName`/`canonicalUrl`/`instanceColor`/`version`/`os`/`latencyMs`, all shell add paths (`hosts:add`, `servers:add-direct`, `welcome:add-host`) reject identity duplicates with an inline error naming the existing entry, `connectToLocalOrigin` records `canonicalUrl` on match, and `welcome.ts` forwards `canonicalUrl` and refreshes on `servers:changed`
- [x] A-008 R8: `preload.ts` and `main.ts` expose sender-gated `runkitShell.canonicalUrl.set` and `runkitShell.hosts` (`list`/`add`/`remove`/`switch`/`probe`/`check`/`onChanged`) with non-switching default on `hosts:add`, offline-with-name support, and bounded concurrent `hosts:check`
- [x] A-009 R9: `lib/shell.ts` structurally narrows `ShellServer.canonicalUrl`/`remote` and all new `runkitShell.hosts`/`canonicalUrl` helpers with older-shell fallback, and `ShellCanonicalUrlReporter` mounts in `app.tsx` to report live/cleared `canonicalUrl`
- [x] A-010 R10: `SettingsRemotePanel` and `SettingsRemoteOtherHosts` consume `runkitShell.hosts` in Desktop Shell mode with live reachability & drift checks, non-switching add, `Copy canonical URL` when distinct from `url`, `remote`-first SSH transport derivation, and sharing local hosts via `canonicalUrl` under **Peers on `{hostName}`**

### Behavioral Correctness

- [x] A-011 R5: Adding a host via Settings → Remote in Desktop Shell writes `~/.config/hexokit/hosts.yaml` (or `RK_CONFIG_DIR/hosts.yaml`) without switching the active view, and removing it deletes it from both `hosts.yaml` and `hosts.json`
- [x] A-012 R7: Reporting a local loopback host's `canonicalUrl` blocks re-adding that `canonicalUrl` as a duplicate host across all Desktop Shell add flows and exposes its canonical URL for copying from remote views

### Scenario Coverage

- [x] A-013 R2: `node --test` unit tests in `app/desktop/src/hosts-yaml.test.ts` and `app/desktop/src/hosts.test.ts` pass covering all sync, upgrade-seed, validation, and dedupe scenarios
- [x] A-014 R9: Vitest unit tests in `app/frontend/src/lib/shell.test.ts`, `canonical-url-reporter.test.tsx`, and `settings-remote-panel.test.tsx` pass
- [x] A-015 R6: Electron e2e spec `app/desktop/tests/e2e/hosts-yaml-sync.spec.ts` (with `Proves:`/`Steps:` JSDoc intent comments) passes with per-test `RK_CONFIG_DIR` isolation in `_shell.ts`
- [x] A-016 R10: Shell demo spec `app/desktop/tests/demo/desktop-hosts-yaml.demo.ts` exists and runs cleanly via `just demo`

### Edge Cases & Error Handling

- [x] A-017 R4: Corrupt or unsupported-version `hosts.yaml` degrades fail-soft on startup, focus, and list calls without throwing, losing existing `hosts.json` entries, or overwriting `hosts.yaml`
- [x] A-018 R8: Adding an offline peer via `hosts:add` succeeds with a warning when `name` is explicit and fails with an actionable inline error when `name` is omitted
- [x] A-019 R9: Running the updated SPA inside an older Desktop Shell without `runkitShell.hosts` or `runkitShell.canonicalUrl` falls back cleanly to `runkitShell.servers` without throwing

### Code Quality

- [x] A-020 Pattern consistency: New desktop modules are electron-free with pure testable helpers; frontend uses structural type narrowing (no `as` casts) and matches existing `accent-reporter`/`nameplate-reporter` conventions
- [x] A-021 No unnecessary duplication: Reuses `isLoopbackOrigin` from `src/recover.ts`, `isHostAccentHex` from `src/hosts.ts`, `CopyValueButton` and `normalizeRemoteOrigin` on frontend, and `removeHostEverywhere`/`switchToHost`/`pingServer` in `main.ts`
- [x] A-022 Comment hygiene: Comments state invariants and cross-file contracts only (no narration or change-ID/PR citations); Playwright e2e specs follow Constitution § Test Intent Comments
- [x] A-023 Verification gates: `app/desktop` compile + `node --test`, `app/frontend` `tsc --noEmit` + Vitest, and desktop Electron e2e tests pass cleanly

### Security

- [x] A-024 R2: Read/write origin validation rejects embedded credentials, control characters, whitespace, and non-`http(s)` schemes; every new IPC channel (`canonical-url:set`, `hosts:*`) enforces `isHostsSender` / `isHostsMutationSender` and validates payloads in main process

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/desktop/src/hosts.ts:normalizeOrigin` — now a 1-line pass-through wrapper around `hosts-yaml.ts:normalizeStrictOrigin`; callers in `main.ts` and `hosts.test.ts` can import `normalizeStrictOrigin` directly if consolidated.
- `app/desktop/src/hosts.ts:findHostByOrigin` — reduced to a single production caller (`app/desktop/src/main.ts:3092` in `recover:use-local`) after `connectLocalHost` moved to `findHostByIdentity`.

## Deferred Findings

- should-fix — `app/desktop/src/hosts-yaml.ts:410-487` — `parseHostsYaml` (~180 lines) duplicates the 28-line sequence-item (`- ...`) parsing block between `indent > topIndent` (lines 410-437) and `indent === topIndent` (lines 460-487); extract a small helper to remove internal duplication and keep `parseHostsYaml` focused.
- should-fix — `app/frontend/src/components/settings-remote-panel.tsx:91-153` — `runShellReachabilityCheck` references `setChecking` before `const [checking, setChecking] = useState(false)` is declared at line 153 and re-invokes `canUseShellHosts()` instead of reusing `useShellHostsBridge`; hoist `checking` state above `runShellReachabilityCheck`.
- should-fix — `app/desktop/src/hosts.ts:490-550` — `addHost` and `setHostName` write the sanitized `yamlName` to `hosts.yaml` while writing the unsanitized display name to `hosts.json`, so the next `hosts:list` / focus `syncHostsWithYaml` pass overwrites `hosts.json` with `yamlName`; storing the resolved `yamlName` in `hosts.json` for direct-remote entries avoids the transient mismatch and extra write.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Reconcile `hosts.yaml` on startup, window `focus`, `showWelcome`, and `servers:list`/`hosts:list` rather than using `fs.watch` | Plan R5 Settle #1 explicitly selects refresh-on-focus + demand read, matching Constitution II | S:90 R:90 A:95 D:90 |
| 2 | Certain | Join `hosts.yaml` to `hosts.json` by normalized `url` with fallback to normalized `canonical_url` | Plan R5 Settle #2; preserves UUID `id`, `persist:rk-web:<host.id>` cookie jars, `accentColor`, `lastPath`, and window restore records across renames/URL updates | S:90 R:85 A:90 D:90 |
| 3 | Confident | Implement zero-dependency strict v1 YAML parser/serializer in `app/desktop/src/hosts-yaml.ts` | Keeps `app/desktop/package.json` at zero runtime dependencies while matching Go `internal/hosts/validate.go` and `yaml.v3` 2/4-space syntax | S:65 R:85 A:80 D:75 |
| 4 | Confident | Persist additive `hostsYamlSeeded?: boolean` on `HostList` v1 to separate first-launch seeding from external removals | Ensures upgrade preserves existing non-loopback entries while subsequent `xk hosts remove` deletes them from `hosts.json` instead of resurrecting | S:65 R:85 A:85 D:75 |
| 5 | Confident | Add `runkitShell.hosts` and `runkitShell.canonicalUrl` alongside frozen `runkitShell.servers` | Preserves Titlebar Strip `addDirect` switch behavior while enabling non-switching Settings add, offline-with-name, CORS-free main-process `probe`/`check`, and live `canonicalUrl` updates | S:75 R:80 A:85 D:75 |
| 6 | Certain | Default `RK_CONFIG_DIR: configHome` in `app/desktop/tests/e2e/_shell.ts` `launchShell` (overridable via `opts.env`) | Isolates `hosts.yaml` per Electron e2e test so tests never touch the developer's `~/.config/hexokit/hosts.yaml` | S:85 R:95 A:95 D:95 |

6 assumptions (3 certain, 3 confident, 0 tentative).
