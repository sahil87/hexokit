# Intake: Desktop Shell `hosts.yaml` Alignment, `runkitShell` Bridge & `canonicalUrl` Dedupe (R5)

**Change**: 261213-sniw-desktop-hosts-yaml-canonical-url
**Created**: 2026-12-13

## Origin

> Execute step R5 (Desktop Shell hosts.yaml alignment, runkitShell bridge & canonicalUrl dedupe) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-12-tsnet-remote-hosts.md. Read the whole plan first (Decisions and Rules bind you), then implement only the R5 Brief.

Initiated directly from **Step R5** (the final step of Phase 1) in `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md`. Dependencies already present on this branch:
- **R1** (`261212-xt9x-embedded-tsnet-substrate`): embedded `tsnet`, `canonicalUrl` on `GET /api/health` and SSE `event: tailscale`.
- **R3** (`261212-8wb6-shared-hosts-store-cli-api`): shared `~/.config/hexokit/hosts.yaml` v1 store (`internal/hosts`), `xk hosts` CLI, `/api/hosts*` HTTP API, and `--host` lookup precedence.
- **R4** (`261212-5gdj-settings-remote-ui-tab`): `Settings → Remote` UI tab (`settings-remote-panel.tsx`, `settings-remote-other-hosts.tsx`, `settings-remote-this-host.tsx`), which currently consumes the legacy `runkitShell.servers` bridge in Desktop Shell mode.

Locked plan Decisions and Core Principles binding this change:
- **One host list per machine, no running-daemon requirement**: `~/.config/hexokit/hosts.yaml` (`version: 1`, Constitution II) is read and written directly on disk from Electron's main process via Node `fs` (atomic tmp-file-then-rename), preserving thin Mac/Windows viewers and Dead-Host Recovery when no local `rk` daemon is running or installed.
- **Zero breakage for existing setups**: `<userData>/hosts.json` stays at schema `version: 1` (all new fields additive and tolerant on read), `remotes.yaml` v1 and `rk url` remain untouched, and existing non-loopback `hosts.json` entries seamlessly seed `hosts.yaml` on first launch after upgrade without losing any entry, window restore record, or `persist:rk-web:<host.id>` cookie jar.
- **Aligned with shipped Settings Scopes**: **Settings → Remote → Other hosts** (`scope="app"` in Desktop Shell) always reflects and mutates THIS computer's host list regardless of which remote host tab is currently active.
- **Explicit hosts only**: no tailnet peer auto-discovery; QR code mode (R7) and SSH bootstrap `--tailscale` (R6) are strictly out of scope.

## Why

1. **Split host lists between Desktop Shell and CLI/Conductors**: Even after R3 introduced `~/.config/hexokit/hosts.yaml` and R4 shipped `Settings → Remote`, `app/desktop` still reads and writes only `<userData>/hosts.json`. Hosts added via `xk hosts add` or the local daemon's Web UI never appear in Desktop Shell, and hosts added or removed in Desktop Shell never appear in `xk hosts list`, `xk --host`, or Conductors.
2. **Incomplete `Settings → Remote → Other hosts` experience in Desktop Shell**: R4 wired Desktop Shell's **Other hosts** section against the older `runkitShell.servers` bridge (`servers:add-direct`, `servers:list`). That bridge lacks main-process health probing (forcing renderer fetches that hit CORS/mixed-content when viewing an `https://` remote host), lacks reachability/drift checks, lacks offline-with-name registration, and forcibly switches the active window away from Settings on `addDirect`.
3. **Missing `canonicalUrl` identity awareness**: When Desktop Shell connects to a local daemon at `http://127.0.0.1:<port>` whose `/api/health` or `event: tailscale` reports `canonicalUrl: "https://hk-macbook.tail1234.ts.net"`, the shell has no knowledge of that canonical identity. As a result, a user can accidentally register their own machine a second time via its Tailscale URL, cannot copy the local host's canonical URL from remote views, and cannot share their local host onto a remote host via **Peers on `{hostName}` → `+ Share from this computer`**.

Aligning `app/desktop/src/hosts.ts` directly with `~/.config/hexokit/hosts.yaml` on disk, adding additive `runkitShell.hosts` and `runkitShell.canonicalUrl` bridge groups, and wiring `canonicalUrl` awareness closes Phase 1 end-to-end across CLI, Web UI, and Desktop Shell without requiring a local daemon.

## What Changes

### 1. New Electron-Free Module `app/desktop/src/hosts-yaml.ts` — Direct `hosts.yaml` Disk Store

Add a pure, electron-free, zero-runtime-dependency module (`app/desktop/package.json` stays at zero runtime `dependencies`) that reads and writes `~/.config/hexokit/hosts.yaml` directly via Node `fs`, matching Go's `app/backend/internal/hosts/` and `app/backend/internal/apphome/` contracts byte-for-byte:

- **Path resolution (`resolveHostsYamlPath`)**:
  ```ts
  export function resolveHostsYamlPath(
    env: NodeJS.ProcessEnv = process.env,
    homeDir: string = os.homedir(),
    exists: (p: string) => boolean = existsSync,
  ): string
  ```
  - If `env.RK_CONFIG_DIR?.trim()` is non-empty → `join(env.RK_CONFIG_DIR.trim(), "hosts.yaml")`.
  - Otherwise resolve `$HOME/.config/<dir>/hosts.yaml` using `apphome.ConfigDir()`'s exact dual-read rule:
    - `newDir = join(homeDir, ".config", "hexokit")`
    - `legacyDir = join(homeDir, ".config", "run-kit")`
    - If `exists(newDir)` → `newDir`; else if `exists(legacyDir)` → `legacyDir`; else `newDir`.
  - NEVER consults `$XDG_CONFIG_HOME` or Electron's `app.getPath("userData")` (matches `shll standards config-home` and `internal/hosts.DefaultPath()`).
- **Schema v1 types**:
  ```ts
  export interface HostsYamlEntry {
    name: string;
    url: string;
    canonical_url?: string;
  }
  export interface HostsYamlFile {
    version: 1;
    hosts: HostsYamlEntry[];
  }
  ```
- **Validation & normalization (parity with `app/backend/internal/hosts/validate.go`)**:
  - `normalizeStrictOrigin(raw: string): { ok: true; origin: string } | { ok: false; error: string }`:
    - Trims whitespace; rejects empty string, embedded whitespace or control characters (`[\s\x00-\x1f\x7f]`), non-`http:`/`https:` schemes, missing hostname, embedded credentials (`url.username !== "" || url.password !== ""`), invalid ports.
    - Lowercases scheme and host, omits default ports (`:80` / `:443`), keeps IPv6 bracketed, strips path/query/fragment to yield a canonical bare origin.
  - `validateYamlHostName(name: string): string`:
    - Returns `""` when valid, or an error message.
    - Mirrors `internal/validate.ValidateRemoteName` + `MaxNameLength` (64): non-empty, `<= 64` chars, no leading `-`, no whitespace/control chars, no `:`, `.`, `/`, `\`, quotes, or tmux-forbidden metacharacters (`^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`).
  - `sanitizeYamlHostName(raw: string, fallbackOrigin: string, existingNames: ReadonlySet<string>): string`:
    - Lowercases and collapses invalid character runs to `-`, trims leading/trailing `-`, caps at 64 chars (re-trimming trailing `-`), falls back to the hostname label from `fallbackOrigin` (or `"host"`) if empty, and appends `-2`, `-3`, … (truncating base to keep `<= 64` chars) until unique against `existingNames`.
- **Zero-dependency strict v1 YAML parser & serializer**:
  - `parseHostsYaml(raw: string): { ok: true; file: HostsYamlFile } | { ok: false; error: string }`:
    - Supports comments (`# ...` outside quotes), blank lines, LF and CRLF line endings, arbitrary 2- or 4-space indentation (exact compatibility with Go `gopkg.in/yaml.v3`'s 4-space sequence indent and hand-edited 2-space YAML), single- and double-quoted scalar values, `hosts: []` empty flow sequence, and `hosts:` with no items.
    - Requires `version: 1` (rejects missing or unsupported version without rewriting).
    - Validates every entry (`validateYamlHostName`, unique `name`, strict normalized `url`, strict normalized `canonical_url` when present) on read (Constitution I).
  - `serializeHostsYaml(file: HostsYamlFile): string`:
    - Validates all entries before emitting; stamps `version: 1`.
    - Emits `version: 1\nhosts: []\n` when empty, or:
      ```yaml
      version: 1
      hosts:
        - name: loom2
          url: https://hk-loom2.tail1234.ts.net
          canonical_url: https://hk-loom2.tail1234.ts.net
      ```
      (omitting `canonical_url` when absent/empty).
- **Atomic file operations (Constitution II)**:
  - `loadHostsYaml(path: string)`: returns `{ ok: true, file: { version: 1, hosts: [] }, missing: true }` on `ENOENT`; returns `{ ok: false, error }` on unreadable/corrupt/invalid files without throwing or modifying the file.
  - `saveHostsYaml(path: string, file: HostsYamlFile)`: validates, `mkdirSync(dirname(path), { recursive: true })`, writes temp file `hosts.yaml.tmp-<pid>-<attempt>` (`O_CREAT|O_EXCL`, mode `0o644`), and atomically `renameSync`s over `path` (unlinking tmp on any failure).
  - `mutateHostsYaml(path: string, fn: (file: HostsYamlFile) => boolean)`: reads fresh from disk (`loadHostsYaml`), aborts without writing if the file is corrupt (never clobbers hand-edited broken files), invokes `fn(file)`, and calls `saveHostsYaml` only when `fn` returns `true`.

### 2. Host-List Store Alignment & `canonicalUrl` Identity (`app/desktop/src/hosts.ts`)

Extend `app/desktop/src/hosts.ts` (remaining electron-free and directory/path-parameterized so existing `node --test` cases stay 100% isolated from `$HOME/.config/hexokit/hosts.yaml`):

- **Schema v1 additive fields (tolerant on read, no v2 bump)**:
  - On `HostEntry`: add optional `canonicalUrl?: string` (tolerant parse: string kept, wrong type dropped).
  - On `HostList`: add optional `hostsYamlSeeded?: boolean` (tolerant parse: boolean kept, wrong type dropped).
  - On `HostInfo`: add optional `canonicalUrl?: string` and `remote?: string` (projected by `hostInfos(list)` when present; omitted when absent).
- **Scope boundary (`isDirectRemoteEntry`)**:
  - `isDirectRemoteEntry(entry: HostEntry): boolean` returns `true` iff `(entry.remote === undefined || entry.remote === "") && !isLoopbackOrigin(entry.url)` (reusing `isLoopbackOrigin` from `src/recover.ts`).
  - Only direct remote (non-loopback, non-SSH-tunnel) entries sync with `hosts.yaml`. Loopback entries (local daemon) and SSH tunnel entries (`entry.remote` set, which belong to `remotes.yaml`) stay in `<userData>/hosts.json` only.
- **Identity & duplicate lookup (`findHostByIdentity`)**:
  - `findHostByIdentity(list: HostList, origin: string, canonicalUrl?: string): HostEntry | null`:
    - Normalizes `origin` and optional `canonicalUrl` (using `normalizeStrictOrigin`).
    - Returns the first existing `HostEntry` (preferring `activeId` on tie) whose normalized `url` OR normalized `canonicalUrl` matches either the candidate `origin` or candidate `canonicalUrl`.
    - Prevents adding a local daemon's `canonicalUrl` (e.g. `https://hk-macbook.tail1234.ts.net`) as a duplicate entry when `http://127.0.0.1:<port>` already carries that `canonicalUrl`, as well as preventing duplicate registrations of any peer origin or canonical URL.
- **Synchronization (`syncHostsWithYaml(dir: string, yamlPath: string): SyncHostsResult`)**:
  - Returns `{ list: HostList; changed: boolean; removedIds: string[]; yamlError?: string }`.
  - **Join key (Plan Settle #2)**: normalized `url` (primary), falling back to normalized `canonical_url` / `canonicalUrl` (secondary).
  - **First launch after upgrade (`!list.hostsYamlSeeded`)**:
    1. Load `hosts.json` and `hosts.yaml`. If `hosts.yaml` is corrupt (`!yamlRes.ok`), fail soft: return `{ list, changed: false, removedIds: [], yamlError: yamlRes.error }` without modifying either file.
    2. Collect local entries' known `canonicalUrl` set (from loopback entries) for self-dedupe.
    3. For every direct remote entry in `hosts.json`:
       - If it matches an existing `hosts.yaml` entry (by origin, falling back to `canonical_url`): merge `canonicalUrl` bidirectionally (filling whichever side lacks it), keep viewer metadata (`id`, `lastPath`, `accentColor`, `activeId`, list order).
       - Else if its `url` / `canonicalUrl` does NOT match a local entry's `canonicalUrl`: append it to `hosts.yaml` using `sanitizeYamlHostName(entry.name, entry.url, usedNames)`.
    4. For every `hosts.yaml` entry not yet matched in `hosts.json`:
       - Skip if its `url` or `canonical_url` matches any local entry's `canonicalUrl` (self-dedupe).
       - Otherwise append a new `HostEntry` (`id: randomUUID()`, `name: y.name`, `url: y.url`, optional `canonicalUrl: y.canonical_url`) to `hosts.json`.
    5. Save `hosts.yaml` if modified, then save `hosts.json` with `hostsYamlSeeded: true`.
  - **Subsequent syncs (`list.hostsYamlSeeded === true`) — external writes win (Constitution II)**:
    1. Load fresh `hosts.yaml`. If corrupt (`!yamlRes.ok`), fail soft without modifying either file. If missing (`ENOENT`), treat as empty `{ version: 1, hosts: [] }`.
    2. Keep all loopback and SSH (`remote`) entries in `hosts.json` untouched in place.
    3. Reconcile direct remote entries in `hosts.json` against `hosts.yaml` using the join key (normalized `url`, falling back to `canonical_url`):
       - Matched entry: preserve `id` (protects `persist:rk-web:<host.id>` cookie jar and `windows.json`), `accentColor`, and list order; update `name` from `y.name`; update `url` from `y.url` (dropping `lastPath` ONLY if `url` actually changed, matching `setHostUrl` semantics); update `canonicalUrl` from `y.canonical_url` (or keep existing if `y.canonical_url` is unset and `url` unchanged).
       - Unmatched direct remote entry (removed externally via `xk hosts remove` or daemon API): remove from `hosts.json` and record its `id` in `removedIds`.
    4. For unmatched `hosts.yaml` entries (added externally via `xk hosts add` or daemon API):
       - Skip if `y.url` or `y.canonical_url` matches any loopback entry's `canonicalUrl` (self-dedupe).
       - Otherwise append a new `HostEntry` with fresh `randomUUID()`.
    5. Recompute `activeId` if the active host was removed (promote first remaining host or `null`).
    6. Write `hosts.json` ONLY when `changed === true` (zero unnecessary disk churn on window focus).
- **Mutators aligned with `hosts.yaml` (optional `yamlPath?: string` / options parameter so existing unit tests without `yamlPath` remain unchanged)**:
  - `addHost(dir, name, urlInput, remote?, opts?: { canonicalUrl?: string; accentColor?: string; setActive?: boolean; yamlPath?: string })`:
    - Uses `normalizeStrictOrigin` (preserving existing error messages for invalid scheme/URL while rejecting embedded credentials).
    - When `opts?.yamlPath` is supplied and the new entry is a direct remote entry: mutates `hosts.yaml` first (durable before acknowledged — Constitution II, deriving a valid unique `hosts.yaml` name via `sanitizeYamlHostName` and writing `url` + optional `canonical_url`) before saving `hosts.json`.
    - Respects `opts?.setActive ?? true` so adding a peer host from Settings → Remote does not hijack `activeId`.
  - `removeHost(dir, id, yamlPath?: string)`:
    - When `yamlPath` is supplied and the removed entry is a direct remote entry: removes the matching entry (by normalized `url`, falling back to `canonical_url`) from `hosts.yaml` before saving `hosts.json`.
  - `setHostName(dir, id, name, yamlPath?: string)`:
    - When `yamlPath` is supplied and the entry is a direct remote entry: updates the matching entry's `name` in `hosts.yaml` (sanitized & unique) before saving `hosts.json`.
  - `setHostUrl(dir, id, origin, yamlPath?: string)`:
    - When `yamlPath` is supplied: updates `url` on the matching `hosts.yaml` entry, removes it from `hosts.yaml` if re-pointed to a loopback origin, or inserts it into `hosts.yaml` if a non-remote loopback entry is re-pointed to a non-loopback origin.
  - `setHostCanonicalUrl(dir, id, canonicalUrl, yamlPath?: string)`:
    - New mutator in the exact `setHostAccentColor` shape: normalizes non-empty `canonicalUrl` (or clears the field when `""`), no-ops on unknown `id` or unchanged value, updates `canonical_url` in `hosts.yaml` for direct remote entries when `yamlPath` is supplied, and saves `hosts.json`.
  - `moveHost`, `setHostLastPath`, `setHostAccentColor`, `setActiveHost`: viewer-only metadata — touch `hosts.json` only.

### 3. Main Process Sync, Refresh-on-Focus & Preload Bridge (`app/desktop/src/main.ts`, `preload.ts`, `welcome/welcome.ts`)

- **Refresh-on-focus & demand sync (Plan Settle #1 — no long-lived `fs.watch`)**:
  - `reconcileHostsYaml()` in `main.ts` invokes `syncHostsWithYaml(userDataDir(), resolveHostsYamlPath())`:
    - Logs any `yamlError` as a warning and leaves views/menus untouched (fail-soft).
    - For each `id` in `removedIds`, calls `closeHostProxyListener(id)` and `destroyHostViews(id)`.
    - When `changed === true`, calls `rebuildMenu()` and `notifyServersChanged()`.
  - Trigger points:
    1. Startup in `app.whenReady()` (immediately after `carryForwardLegacyUserData`/`retireLegacyUserData` and before `restoreOrOpenInitial()`).
    2. Window focus (`win.on("focus")`).
    3. Opening Host Hub (`showWelcome(win)`).
    4. Every `servers:list` and `hosts:list` IPC call (cheap file read on open of Settings → Remote or Host Hub).
- **Extended `/api/health` parsing in `pingServer`**:
  - Extend `parseHealthBody` and `PingResult` to extract optional `instanceName`, `canonicalUrl` (validated via `normalizeStrictOrigin`, dropped if invalid), `instanceColor` (validated via `isHostAccentHex`), `version`, `os`, and `latencyMs`.
- **Duplicate & self-add guard across ALL shell add paths**:
  - Before persisting in `welcome:add-host`, `servers:add-direct`, and `hosts:add`, check `findHostByIdentity(loadHosts(userDataDir()), normalized.origin, canonicalUrl)`. If matched, reject with `{ ok: false, error: \`Already registered as "${existing.name}" (${existing.url})\` }`.
  - In `connectToLocalOrigin`: check `findHostByIdentity` (matching by origin OR `ping.canonicalUrl`); if an existing entry matches, switch to it and record any newly discovered `ping.canonicalUrl` via `setHostCanonicalUrl` rather than creating a duplicate.
- **Additive `runkitShell` preload bridge groups (`app/desktop/src/preload.ts`)**:
  - **`window.runkitShell.canonicalUrl`** (exact sibling of `accent` and `nameplate`):
    - `set(url: string): Promise<unknown>` → `canonical-url:set`:
      - Sender-gated (`isHostsSender`), view-resolved (`findViewByWebContentsId`).
      - Accepts `""` (clears) or a valid `http://`/`https://` origin (normalized via `normalizeStrictOrigin`); rejects anything else with `{ ok: false, error: "Invalid request" }`.
      - Calls `setHostCanonicalUrl(userDataDir(), entry.hostId, normalized, resolveHostsYamlPath())` and `notifyServersChanged()`.
  - **`window.runkitShell.hosts`** (local machine's host-list contract for `Settings → Remote → Other hosts`, `scope="app"`):
    - `list(): Promise<unknown>` → `hosts:list` (`isHostsSender`): calls `reconcileHostsYaml()` and returns `{ ok: true, hosts: HostInfo[] }` (same joined projection as `servers:list`, including `canonicalUrl` and `remote`).
    - `add(payload: { url: string; name?: string; switchToHost?: boolean }): Promise<unknown>` → `hosts:add` (`isHostsSender`):
      - Normalizes `url`; probes `/api/health` (5 s timeout, main-process `net.fetch` — no CORS/mixed-content blockage).
      - Runs `findHostByIdentity` against normalized `url` and probed `canonicalUrl` (returns `{ ok: false, error }` on self/duplicate match).
      - On probe success: resolves display name (`explicitName || ping.instanceName || ping.hostname || origin`), persists to `hosts.yaml` (if direct remote) + `hosts.json` (with `canonicalUrl`, `accentColor`, and `setActive: switchToHost === true`), calls `rebuildMenu()` + `notifyServersChanged()`, optionally switches view if `switchToHost === true`, and returns `{ ok: true, host: HostInfo }`.
      - On probe failure: if `explicitName` is non-empty, persists offline (same `hosts.yaml` + `hosts.json` path) and returns `{ ok: true, host: HostInfo, warning: \`Added offline — ${ping.error}\` }`; if `explicitName` is empty, returns `{ ok: false, error: \`${ping.error} — provide a Name to save while offline\` }`.
    - `remove(id: string): Promise<unknown>` → `hosts:remove` (`isHostsMutationSender`): removes via `removeHostEverywhere(id)` (which now also removes from `hosts.yaml` when direct remote) and returns `{ ok: true }`.
    - `switch(id: string): Promise<unknown>` → `hosts:switch` (`isHostsSender`): switches the sender's window via `switchToHost(win, id)`.
    - `probe(url: string): Promise<unknown>` → `hosts:probe` (`isHostsSender`): normalizes `url` and runs main-process `pingServer(origin)` returning `{ ok: true, origin, hostname, instanceName?, canonicalUrl?, instanceColor?, version?, os? }` or `{ ok: false, error }`.
    - `check(ids?: string[]): Promise<unknown>` → `hosts:check` (`isHostsSender`): concurrently probes `/api/health` (bounded concurrency 8, 5 s timeout) for all (or requested) hosts in `loadHosts(userDataDir())` from main process, returning `{ ok: true, results: [{ id, name, url, reachable, latencyMs?, version?, canonicalUrl?, drift?, error? }] }` where `drift` is `true` when a reachable non-SSH host reports a normalized `canonicalUrl` differing from its stored `canonicalUrl` (or stored `url` for non-loopback entries when `canonicalUrl` is empty).
    - `onChanged(handler: () => void): () => void`: subscribes to `servers:changed` push events and returns the unsubscribe function.
  - Existing `runkitShell.servers.*` channels stay 100% intact and backward-compatible (all mutators pass `resolveHostsYamlPath()` so Titlebar Strip, native `Hosts` menu, Welcome Host Hub, and `Settings → Remote` share one source of truth).
- **Welcome Host Hub (`app/desktop/src/welcome/welcome.ts`)**:
  - `welcome:test-host` returns optional `canonicalUrl` (when reported by `/api/health`), and `welcome:add-host` accepts optional `canonicalUrl` so newly added hosts record their canonical identity immediately.
  - `wireHostsSection` subscribes to `servers.onChanged` (when present) to refresh the "Your Hosts" list if `hosts.yaml` changes on focus while Welcome is visible.

### 4. Frontend SPA Consumer (`app/frontend/src/`)

- **`app/frontend/src/lib/shell.ts`**:
  - Extend `ShellServer` with optional `canonicalUrl?: string` and `remote?: string` (strict-when-present narrowing in `isShellServer`).
  - Add structurally-narrowed, never-throw wrappers for the additive bridge groups (gracefully degrading to `null`/`false` on older shells):
    - `setShellCanonicalUrl(url: string): Promise<boolean>`
    - `canUseShellHosts(): boolean`
    - `listShellHosts(): Promise<ShellServer[] | null>`
    - `addShellHostEntry(input: { url: string; name?: string; switchToHost?: boolean }): Promise<AddShellHostEntryResult>`
    - `removeShellHostEntry(id: string): Promise<boolean>`
    - `switchShellHostEntry(id: string): Promise<boolean>`
    - `probeShellHost(url: string): Promise<HealthResponse | null>`
    - `checkShellHosts(ids?: string[]): Promise<ShellHostCheckResult[] | null>`
    - `onShellHostsChanged(handler: () => void): () => void`
- **New `app/frontend/src/components/desktop-shell/canonical-url-reporter.tsx` (+ `app/frontend/src/app.tsx`)**:
  - Mounted beside `ShellAccentReporter` and `ShellNameplateReporter` under `{isShell() && <ShellCanonicalUrlReporter />}` in `app.tsx`.
  - Computes live `canonicalUrl` using the exact same precedence as `use-global-palette-actions.ts`: `tailscaleSignal !== null ? tailscaleSignal.canonicalUrl : (healthCanonicalUrl ?? "")`.
  - Reports via `setShellCanonicalUrl(url)` on initial resolve and whenever it changes (including clearing to `""` when Tailscale turns off or logs out), ref-guarded against duplicate sends.
- **`app/frontend/src/components/settings-remote-panel.tsx` & `settings-remote-other-hosts.tsx`**:
  - In Desktop Shell (`surface === "shell"`):
    - Prefer `listShellHosts()` / `onShellHostsChanged()` when `canUseShellHosts()` is true, falling back to `listShellServers()` / `onShellServersChanged()` on older shells.
    - When `canUseShellHosts()` is true, run `checkShellHosts()` on mount and expose the **Check reachability** button + live `ReachabilityDot` + `canonicalUrl` drift notice on each row in **Other hosts** (matching browser mode parity).
    - In `AddHostForm`: when `surface === "shell"` and `canUseShellHosts()`, use `probeShellHost(origin)` for the live `/api/health` preview (bypassing browser CORS/mixed-content limits when viewing an `https://` remote host) and `addShellHostEntry({ url: origin, name: trimmedName })` (keeps Settings → Remote open instead of switching views, displays offline warning when saved offline with an explicit Name, and renders self/duplicate `canonicalUrl` errors inline).
    - In `OtherHostRow`: carry optional `canonicalUrl?: string`; when `item.canonicalUrl` is present and differs from `item.url` (e.g. a local loopback entry with a Tailscale `canonicalUrl`), display the canonical URL and provide a `Copy canonical URL` button alongside `Copy URL` so users can copy any host's canonical URL from any view.
    - In `deriveShellTransport`: classify entries with non-empty `server.remote` as `"ssh"` first before URL heuristics.
    - In **Peers on `{hostName}` → `+ Share from this computer`** (`shareCandidates` in `settings-remote-panel.tsx`): allow sharing a local loopback entry when it has a non-empty `canonicalUrl` (posting `server.canonicalUrl` instead of `http://127.0.0.1:<port>`!), and dedupe candidates against existing remote peers by BOTH `url` and `canonicalUrl`.

### 5. Tests & PR Evidence

- **Desktop unit tests (`node --test`)**:
  - `app/desktop/src/hosts-yaml.test.ts` (new): `resolveHostsYamlPath` (`RK_CONFIG_DIR`, `$HOME/.config/hexokit` vs legacy `run-kit`, ignoring `$XDG_CONFIG_HOME`), YAML parser/serializer compatibility with Go `yaml.v3` 4-space output and hand-edited 2-space/quoted/commented YAML, strict name & origin validation, collision suffixing, atomic save, corrupt-file non-clobbering.
  - `app/desktop/src/hosts.test.ts` (extended): `canonicalUrl` persistence & tolerant parsing, `isDirectRemoteEntry`, `findHostByIdentity` self/duplicate matching, first-launch upgrade seed migration (preserving loopback, SSH, `id`, `lastPath`, `accentColor`, `activeId`, order), subsequent reconciliation (`xk hosts add`, `xk hosts remove`, rename matched by origin, URL change matched by `canonical_url` fallback, corrupt `hosts.yaml` fail-soft, no-op avoids rewriting `hosts.json`, self-dedupe skipping local `canonicalUrl` in `hosts.yaml`).
- **Frontend unit tests (Vitest)**:
  - `app/frontend/src/lib/shell.test.ts`: structural narrowing & fallback for `runkitShell.hosts.*`, `runkitShell.canonicalUrl.set`, and `ShellServer.canonicalUrl`/`remote`.
  - `app/frontend/src/components/desktop-shell/canonical-url-reporter.test.tsx` (new): initial health report, live `event: tailscale` update, clear on logout/off, ref dedupe.
  - `app/frontend/src/components/settings-remote-panel.test.tsx`: `runkitShell.hosts` consumption, live reachability & drift in shell mode, non-switching add, duplicate/self error inline, `Copy canonical URL` on local entry from remote view, and sharing local host via `canonicalUrl` under **Peers on `{hostName}`**.
- **Electron e2e spec (`app/desktop/tests/e2e/hosts-yaml-sync.spec.ts`)**:
  - Update `app/desktop/tests/e2e/_shell.ts` `launchShell` to set `RK_CONFIG_DIR: configHome` by default (overridable via `opts.env`) so every Electron e2e test isolates `hosts.yaml` cleanly per test.
  - New spec with `Proves:`/`Steps:` JSDoc comments (Constitution § Test Intent Comments) exercising:
    1. Adding a non-loopback host in Settings → Remote → Other hosts writes `hosts.yaml` on disk without switching views, and removing it removes it from `hosts.yaml`.
    2. External writes/deletions to `hosts.yaml` reconcile into Desktop Shell on window focus / opening Settings → Remote (preserving `id`/`accentColor` metadata on rename matched by origin).
    3. Local loopback host reporting `canonicalUrl` blocks re-adding that `canonicalUrl` as a duplicate and exposes Copy canonical URL from another view.
- **PR Evidence (Constitution § PR Evidence)**:
  - Shell demo recording `app/desktop/tests/demo/desktop-hosts-yaml.demo.ts` run via `just demo desktop-hosts-yaml --before` (required because the diff touches `app/desktop/src/` and `runkitShell`).

## Affected Memory

- `run-kit/desktop-shell`: (modify) Document direct `~/.config/hexokit/hosts.yaml` disk alignment (`src/hosts-yaml.ts`), `hosts.json` ↔ `hosts.yaml` join/sync semantics (first-launch upgrade seed, refresh-on-focus, origin → `canonical_url` join key, fail-soft corrupt handling), additive `canonicalUrl`/`hostsYamlSeeded` v1 fields, `runkitShell.hosts` and `runkitShell.canonicalUrl` preload bridge groups, and `canonicalUrl` self/duplicate dedupe.
- `run-kit/hosts`: (modify) Note Desktop Shell as a direct on-disk reader/writer of `~/.config/hexokit/hosts.yaml` (no running local daemon required) alongside `xk hosts` CLI and `/api/hosts*`.
- `run-kit/ui/dialogs-and-state`: (modify) Document `SettingsRemotePanel`'s Desktop Shell consumption of `runkitShell.hosts` (main-process probe/check, reachability dots, non-switching add, canonical URL copy, sharing local host via `canonicalUrl`) and `ShellCanonicalUrlReporter`.

## Impact

- **Desktop Shell (`app/desktop/`)**:
  - `src/hosts-yaml.ts` (+ `src/hosts-yaml.test.ts`) — new direct `hosts.yaml` reader/writer
  - `src/hosts.ts` (+ `src/hosts.test.ts`) — `canonicalUrl`, `hostsYamlSeeded`, `findHostByIdentity`, `syncHostsWithYaml`, `hosts.yaml`-aligned mutators
  - `src/main.ts` — `reconcileHostsYaml()` on startup/focus/welcome/list, `pingServer` health fields, `canonical-url:set` and `hosts:*` IPC handlers, self/duplicate dedupe across all add paths
  - `src/preload.ts` — additive `window.runkitShell.hosts` and `window.runkitShell.canonicalUrl` bridge groups
  - `src/welcome/welcome.ts` — pass probed `canonicalUrl` to `welcome:add-host`, refresh "Your Hosts" on `servers:changed`
  - `tests/e2e/_shell.ts` — default per-test `RK_CONFIG_DIR: configHome` isolation in `launchShell`
  - `tests/e2e/hosts-yaml-sync.spec.ts` — new Electron e2e spec
  - `tests/demo/desktop-hosts-yaml.demo.ts` — new shell PR-evidence demo spec
- **Frontend SPA (`app/frontend/`)**:
  - `src/lib/shell.ts` (+ `src/lib/shell.test.ts`) — `ShellServer.canonicalUrl`/`remote`, `setShellCanonicalUrl`, `runkitShell.hosts` wrappers
  - `src/components/desktop-shell/canonical-url-reporter.tsx` (+ `.test.tsx`) & `src/app.tsx` — live `canonicalUrl` reporting to shell
  - `src/components/settings-remote-panel.tsx`, `src/components/settings-remote-other-hosts.tsx` (+ `settings-remote-panel.test.tsx`) — `runkitShell.hosts` consumer, reachability/drift in shell mode, canonical URL copy, sharing local host via `canonicalUrl`
- **Untouched by design**: `app/backend/` (`internal/hosts`, `internal/remote`, `cmd/rk/url.go`, `/api/hosts*`), `app/desktop/package.json` runtime dependencies (remains zero runtime deps).
- **Verification**:
  - `cd app/desktop && pnpm run compile && pnpm test` (`node --test`)
  - `just test-frontend` (Vitest unit tests)
  - Electron e2e lane (`hosts-yaml-sync.spec.ts` + existing desktop e2e specs to verify zero regression)
  - `just demo desktop-hosts-yaml --before` (shell recording for PR Evidence)

## Open Questions

None — all design decisions and both R5 "Settle at intake" questions are resolved by `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` and existing repository conventions.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Re-read and reconcile `hosts.yaml` on startup, window focus, opening Host Hub, and `servers:list`/`hosts:list` IPC calls rather than running a long-lived `fs.watch` watcher | Explicitly proposed in plan R5 Settle #1 and fits Constitution II (no background watchers, low overhead, reliable across editors/atomic renames on macOS/Linux/Windows) | S:90 R:90 A:95 D:90 |
| 2 | Certain | Join `hosts.yaml` entries to `hosts.json` viewer metadata (`id`, `lastPath`, `accentColor`, order) by normalized `url`, falling back to normalized `canonical_url` | Explicitly proposed in plan R5 Settle #2; preserves `persist:rk-web:<host.id>` cookie jars and `windows.json` records across external renames and URL updates | S:90 R:85 A:90 D:90 |
| 3 | Confident | Implement a strict, zero-dependency `hosts.yaml` v1 parser and serializer in `app/desktop/src/hosts-yaml.ts` instead of adding a runtime `yaml` npm dependency | `app/desktop/package.json` deliberately carries zero runtime dependencies (mirroring `badge.ts` hand-rolled PNG and electron-free pure modules); `hosts.yaml` v1 has a fixed 3-field schema (`version`, `name`, `url`, `canonical_url`) whose Go `yaml.v3` format and hand-edited variants are small and well-bounded | S:65 R:85 A:80 D:75 |
| 4 | Confident | Track first-launch upgrade seeding with an additive optional `hostsYamlSeeded?: boolean` flag on `HostList` in `hosts.json` (schema stays `version: 1`) | Cleanly distinguishes first-launch upgrade (seed existing non-loopback `hosts.json` entries into `hosts.yaml`) from subsequent syncs where an external `xk hosts remove` deleted an entry (must remove from `hosts.json`, not resurrect into `hosts.yaml`); older shells ignore unknown JSON keys | S:65 R:85 A:85 D:75 |
| 5 | Confident | Expose additive `window.runkitShell.hosts` (`list`/`add`/`remove`/`switch`/`probe`/`check`/`onChanged`) and `window.runkitShell.canonicalUrl.set` alongside the frozen `window.runkitShell.servers` group | Preserves 100% backward compatibility with `servers:add-direct` (which immediately switches views for the titlebar strip's Add Host dialog) while giving Settings → Remote → Other hosts non-switching add, offline-with-name support, main-process `probe`/`check` (no CORS/mixed-content failures), and live `canonicalUrl` sync with graceful fallback on older shells | S:75 R:80 A:85 D:75 |
| 6 | Certain | Reject adding any host whose normalized `url` or probed `canonicalUrl` matches an existing entry's `url` or `canonicalUrl` across `hosts:add`, `servers:add-direct`, and `welcome:add-host` | Directly enforces R5's `canonicalUrl` dedupe requirement ("so users cannot accidentally add their own machine a second time") with a clear inline error naming the existing registration | S:85 R:90 A:90 D:85 |
| 7 | Certain | Default `RK_CONFIG_DIR: configHome` inside `app/desktop/tests/e2e/_shell.ts` `launchShell` (overridable via `opts.env`) | Guarantees every Electron e2e test gets its own isolated `hosts.yaml` and never reads or mutates the developer's `~/.config/hexokit/hosts.yaml` or another test's config | S:85 R:95 A:95 D:95 |

7 assumptions (4 certain, 3 confident, 0 tentative, 0 unresolved).
