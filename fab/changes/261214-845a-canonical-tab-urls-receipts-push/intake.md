# Intake: Canonical Tab URLs in JSON Receipts, `xk context save`, and Push Notifications (T2)

**Change**: 261214-845a-canonical-tab-urls-receipts-push
**Created**: 2026-12-14

## Origin

> Execute step T2 (Additive url on JSON receipts, tab_url in xk context save, canonical deep links in push notifications) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-14-canonical-tab-identity.md. Read the whole plan first (Decisions and Rules bind you), then implement only the T2 Brief.

Initiated via `/fab-new` from step **T2** of the four-step Canonical Tab Identity plan (`fab/plans/sahil/26-12-14-canonical-tab-identity.md`, companion visual study `docs/wiki/canonical-tab-identity-studies.html`), directly building on step **T1** (`261214-w7ks-canonical-tab-url-cli-targets`, already present on this branch). All binding decisions from the plan's **Decisions already taken** table carry forward verbatim:

- **Primary tab identity format**: `<canonicalUrl>/{server}/{N}` (emitting `/{server}/{N}` without `@`, matching SPA routes and T1's `tabaddr.FormatCanonicalURL`).
- **Local-only / offline-daemon fallback**: emit `http://127.0.0.1:<port>/{server}/{N}` (via `resolveOrigin(ctx)`) in CLI receipts and `xk context save` when `canonicalUrl` is empty or the daemon is unreachable; in Web Push payloads, stay relative `/{server}/{N}` when the daemon has no ready `canonicalUrl` so local-only same-origin browser SW behavior is untouched.
- **Single formatting package**: all CLI tab URL and short-address formatting flows through `app/backend/internal/tabaddr` (`FormatCanonicalURL`, `FormatShort`) rather than ad-hoc string concatenation.
- **Live routable handle**: `@N` remains tmux's live window ID; durable work identity remains fab change IDs, git branches, and PR numbers.

## Why

With T1 shipped, `xk tab url` prints any tab's canonical URL and every `xk mux`, `xk tab`, and `xk board` verb accepts canonical tab URLs directly. However, every command that *produces* a tab reference still returns raw `{server, window_id, pane_id}` tuples or `127.0.0.1` links:

1. **Extra round trips for agents and MCP clients**: an agent or remote Conductor calling `xk mux inventory --json`, `xk mux panes --json`, `xk tab new --json`, `xk tab show`, `xk riff --json`, `xk operator --json`, or `xk conductor --json` receives `@N` and a server name without a copy-pasteable canonical URL, forcing manual URL assembly or a follow-up `xk tab url` call.
2. **Unlinkable handoff notes**: `xk context save` records `agent`, `agent_session`, `transcript`, `cwd`, `repo`, `branch`, and `head`, but does not stamp the calling tab's canonical URL, so the picking-up agent or human cannot jump directly to or message the originating tab.
3. **Broken or root-only push deep links on phones and tailnet devices**: Web Push payloads currently emit relative `/{server}/{N}` paths (or empty URLs for `xk present --notify`), and `app/frontend/public/sw.js` rejects any absolute URL. On a tailnet host with a canonical HTTPS origin, notifications should carry `<canonicalUrl>/{server}/{N}` so phones and tailnet browsers land straight on the target tab, while preserving relative same-origin paths for local-only hosts and connected Desktop Shell renderers.

Adding `url` additively on JSON receipts, `tab_url` in `xk context save` frontmatter, and canonical deep links on Web Push payloads makes canonical tab identity end-to-end across CLI, MCP, handoffs, and notifications with 100% backward compatibility.

## What Changes

### 1. Shared Host-Origin Helpers (CLI & Daemon)

#### CLI side (`app/backend/cmd/rk/origin.go` & `app/backend/cmd/rk/target_resolve.go`)

Reuse T1's `resolveLocalHostIdentity(ctx)` and `targetResolverCache` (backed by existing test seams `targetSelfHealthFn`, `targetResolveOriginFn`, `targetSettingsLoadFn`, `targetOSHostnameFn` — no duplicate `/api/health` client):

- Add `resolveCanonicalOrigin(ctx context.Context) string` in `origin.go`: probes local `/api/health` once via `resolveLocalHostIdentity(ctx)` (bounded by `selfHealthProbeTimeout`), returning `self.canonicalURL` when non-empty, else `self.localOrigin` (`resolveOrigin(ctx)`).
- Add `formatLocalTabURL(origin, server, windowID string) string`: calls `tabaddr.FormatCanonicalURL(origin, server, windowID, "")`, returning `""` if inputs are incomplete or invalid (additive `url` emission never fails a command on unusual substrate state).
- **One probe per CLI invocation, zero probes on non-URL paths**:
  - `xk mux inventory` resolves `origin := resolveCanonicalOrigin(ctx)` **once** before the server fan-out goroutines — and only when `muxInventoryJSONFlag` is true (human table output stays 100% daemon-free).
  - `xk mux panes` resolves `origin := resolveCanonicalOrigin(ctx)` **once** — and only when `muxPanesJSONFlag` is true.
  - `xk riff`, `xk tab new`, and `xk operator` resolve once when emitting `url` (JSON receipts, plus human receipts on `operator` and `conductor`).
  - `xk tab show` resolves `self := resolveLocalHostIdentity(ctx)` once to obtain both `origin` and `hostLabel` (via T1's `localTabURLOrigin(self, "")`).

#### Daemon side (`app/backend/api/`)

- Expose `CanonicalOrigin() string` on `api.Server` (backed by existing `s.canonicalURL()`, which reads `s.tailnet.Status().CanonicalURL` — already cached in memory by `tailnet.Manager`, zero subprocess calls on hot paths — normalized via `hosts.NormalizeOrigin`, falling back to `""` when tailnet is nil or not ready).
- Store `cachedCanonicalURL string` on `sseHub` (updated inside `setTailscaleStatus(st)` under `h.mu`, plus an optional `canonicalURLFn func() string` wired from `Server.canonicalURL` in `initSSEHub` so tests using either `s.SetTailnet(...)` or `hub.setTailscaleStatus(...)` work identically).
- Add pure helper `canonicalizePushURL(canonicalOrigin, rawPath string) string` in `app/backend/api/waiting_push.go`:
  - `""` → `""`.
  - Valid relative path (`strings.HasPrefix(rawPath, "/") && !strings.HasPrefix(rawPath, "//")`): if `canonicalOrigin` normalizes via `hosts.NormalizeOrigin` to a non-empty origin, returns `normOrigin + rawPath` (e.g. `https://hk-loom2.tail1234.ts.net/hexokit/12` or `https://hk-loom2.tail1234.ts.net/hexokit/12?tab=cron`); otherwise returns `rawPath` unchanged (`/{server}/{N}`).
  - Add `waitingPushURLWithOrigin(canonicalOrigin, server, windowID string) string` delegating to `canonicalizePushURL(canonicalOrigin, waitingPushURL(server, windowID))`, keeping `waitingPushURL(server, windowID)` intact for relative paths.

### 2. Additive `url` Field on JSON Receipts (100% Backward-Compatible)

Every updated receipt emits `<canonicalUrl>/<server>/<N>` when the local daemon reports a ready `canonicalUrl`, else `<resolveOrigin>/<server>/<N>` (consistent with `xk tab url`). Because `internal/mcp` proxies these exact CLI `--json` envelopes, every MCP client receives `url` automatically with zero policy-table or schema drift.

1. **`xk mux panes --json` (`app/backend/cmd/rk/mux_panes.go`)**:
   - Add ``URL string `json:"url,omitempty"` `` to `muxPanesRow` (appended after existing fields so prefix decoders remain byte-stable).
   - Populated with `formatLocalTabURL(origin, server, w.WindowID)` — the tab URL `<origin>/<server>/<N>` (no `#%P` fragment; `pane` is already a sibling field on the row).
2. **`xk mux inventory --json` (`app/backend/cmd/rk/mux_inventory.go`)**:
   - Shares `muxPanesRow` via `collectMuxPanesWith`; resolve `origin` once before the worker fan-out when `muxInventoryJSONFlag` is true and pass it into `readInventoryServer` → `collectMuxPanesWith` so every pane row across every discovered server carries `url`.
3. **`xk tab new --json` (`app/backend/cmd/rk/tab_new.go`)**:
   - Add ``URL string `json:"url"` `` to `tabNewBirthJSON`: `{session, session_rung, window_id, pane_id, url, ready?}`.
   - Populated via `formatLocalTabURL(resolveCanonicalOrigin(ctx), server, birth.WindowID)`.
   - Human stdout (`@N`) stays unchanged.
4. **`xk tab show [@N]` (`app/backend/cmd/rk/tab_show.go`)**:
   - Include `"url"` (`tabaddr.FormatCanonicalURL(origin, server, windowID, "")`) and `"short"` (`tabaddr.FormatShort(hostLabel, server, windowID, "")`) in the flat `map[string]string` returned for both human output (`key\tvalue` sorted rows) and `--json`.
   - Because `opts` remains a flat `map[string]string`, `renderTabShowHuman` automatically renders `short` and `url` sorted alongside `@rk_win_*` keys (ASCII `@` sorts before `s`/`u`), and T1's remote `dispatchRemoteTarget` (`case "tab_show": var opts map[string]string`) continues decoding without modification.
   - Update `tabShowCmd.Long` and `TestTabShow` to reflect that a live tab with no `@rk_win_*` options still emits `short` and `url`.
5. **`xk riff --json` (`app/backend/cmd/rk/riff.go`)**:
   - Add ``URL string `json:"url"` `` to `riffWindowReceipt` on each entry in `windows[]`, populated via `formatLocalTabURL(origin, server, r.WindowID)` using one `resolveCanonicalOrigin(ctx)` call for the whole batch.
6. **`xk operator [--json]` (`app/backend/cmd/rk/operator.go`)**:
   - Add ``URL string `json:"url"` `` to `operatorReceipt` (`{window, server, created, url, dir?, dir_rung?}`), populated on both created and singleton-hit paths (interactive and `-L` server mode).
   - On human output (created and singleton-hit paths), print a second line `Open it: <url>\n` using the canonical URL (falling back to `resolveOrigin(ctx)` when local-only), matching `xk conductor`.
   - Resolve the newly created window ID once (reusing the `winID` already resolved inside `createMarkedOperatorWindow` or querying once per run without breaking existing `operatorRunOutputFn` test stubs).
7. **`xk conductor [--json]` (`app/backend/cmd/rk/conductor.go`)**:
   - Add ``URL string `json:"url"` `` to `conductorReceipt` (`{server, window, pane, created, url}`).
   - In `printConductorReceipt`, compute `url := formatLocalTabURL(resolveCanonicalOrigin(ctx), receipt.Server, receipt.Window)` once: populate `receipt.URL` for `--json` and emit `Open it: <url>\n` on the human receipt's second line instead of bare `resolveOrigin(ctx)` (`127.0.0.1`).

### 3. `tab_url` in `xk context save` (`app/backend/internal/agentcontext/`, `app/backend/cmd/rk/context_facts.go`)

- Add ``TabURL string `yaml:"tab_url,omitempty" json:"tab_url"` `` to `agentcontext.Facts` in `app/backend/internal/agentcontext/format.go` (version-1 schema stays `schema_version: 1`; existing notes without `tab_url` continue parsing cleanly).
- Because `Header` embeds `Facts` with `yaml:",inline"` and `Record` embeds `Header`, `tab_url` is omitted from YAML frontmatter when empty (outside tmux) and included in `xk context list --json` rows (`""` when absent, matching the fixed-key contract of `agentcontext.Facts`).
- In `cmd/rk/context_facts.go` (`readContextPane`):
  - Inside a tmux pane (`TMUX_PANE` valid and `callerContext()` succeeds with `(prefix, server, true)`), resolve the pane's window ID (`ownTabDisplayValue(paneCtx, prefix, pane, "#{window_id}")` via a testable package seam `contextPaneWindowFn`) and stamp `facts.TabURL = formatLocalTabURL(resolveCanonicalOrigin(ctx), server, windowID)`.
  - Stamp `tab_url` independently of whether `contextPaneIdentityFn` finds an agent provider (a plain shell or uninstrumented pane inside tmux still has a valid canonical tab URL).
  - Outside tmux (missing/invalid `TMUX_PANE` or `$TMUX`), leave `facts.TabURL` empty (omitted in YAML). Any window-ID lookup failure produces an optional stderr note and never fails the save.

### 4. Canonical Deep Links in Web Push, `POST /api/notify`, `xk present --notify`, and `sw.js`

#### Backend Push Producers (`app/backend/api/`, `app/backend/cmd/rk/notify.go`, `app/backend/cmd/rk/present.go`)

- **Transport split preserves Desktop Shell compatibility**:
  - `sseHub.broadcastNotify` (host-global `event: notify` over `/ws/state` to already-connected Desktop Shell renderers) continues carrying the relative path `/{server}/{N}` (or `""`) so `app/frontend/src/lib/shell-notifications.ts`'s `sameOriginPath` and TanStack Router `navigate(path)` work identically whether the shell is viewing `http://127.0.0.1:<port>` or `https://*.ts.net`.
  - `push.Notify` (Web Push to phones, remote browsers, and Service Workers) receives `canonicalizePushURL(canonicalOrigin, path)`: `<canonicalUrl>/{server}/{N}` when `canonicalUrl` is ready, staying relative `/{server}/{N}` when local-only.
- **Daemon push call sites updated**:
  - `sseHub.notifyWindow` (`app/backend/api/sse.go`) — covers `waitingPushTracker` (`api/waiting_push.go`) and `prNudgeTracker` (`api/pr_nudge.go`).
  - `Server.deliverOpenURL` (`app/backend/api/open_url.go`) — passes `canonicalizePushURL(s.canonicalURL(), waitingPushURL(notice.Server, notice.WindowID))` to `openURLPush`.
  - `Server.handleNotify` (`app/backend/api/push.go`, `POST /api/notify`) — accepts optional `url` string in the JSON body:
    - Empty `""` → allowed (`broadcastNotify` and `push.Notify` receive `""`, preserving `rk notify` default).
    - Relative path (`strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//")` and valid parsed path) → `broadcastNotify` receives the relative path; `push.Notify` receives `canonicalizePushURL(s.canonicalURL(), u)`.
    - Absolute URL → accepted only when `hosts.NormalizeOrigin` matches `s.canonicalURL()` or `s.selfOrigins()` (rejecting userinfo, non-http(s), or foreign origins with `400 Bad Request` per Constitution §I); extract `u.RequestURI()` for `broadcastNotify` and canonicalize for `push.Notify`.
    - Any other malformed/hostile `url` (e.g. `//evil.example`, `javascript:...`, foreign origin) → `400 Bad Request`.
- **`xk present --notify` (`app/backend/cmd/rk/present.go`, `app/backend/cmd/rk/notify.go`)**:
  - Add `sendNotifyWithURL(parent context.Context, title, body, deepLinkURL string) bool` in `notify.go` (marshaling `url` when non-empty); `sendNotify` delegates with `""`.
  - Return `(url, server, windowID, err)` from `presentAttach` and `presentViaNewWindow` in `present.go`.
  - Update `presentNotifyFn` to accept `(ctx, title, body, deepLinkURL)` (default `sendNotifyWithURL`) and pass the tab's relative deep-link path `/{server}/{N}` (with path-escaped segments) so `POST /api/notify` canonicalizes it against the daemon's live `canonicalUrl` for Web Push and forwards the relative path to Desktop Shell renderers.

#### Service Worker (`app/frontend/public/sw.js`)

Update `sw.js` (`push` and `notificationclick` handlers) to handle both relative `/{server}/{N}` paths and absolute `https://<canonicalUrl>/{server}/{N}` deep links safely:

- Replace `sameOriginPath(value)` with `normalizeNotificationTarget(value)` returning `{ url: string, sameOrigin: boolean }`:
  - Empty / non-string → `{ url: new URL("/", self.location.origin).href, sameOrigin: true }`.
  - Relative path (`value.startsWith("/") && !value.startsWith("//")`): resolve against `self.location.origin`, verify `resolved.origin === self.location.origin`, return `{ url: resolved.href, sameOrigin: true }`.
  - Absolute URL: parse with `new URL(value)`:
    - Reject if `resolved.username || resolved.password`.
    - If `resolved.origin === self.location.origin` (`http:` or `https:`): return `{ url: resolved.href, sameOrigin: true }`.
    - If `resolved.protocol === "https:"` AND `resolved.pathname` matches a valid HexoKit tab route (`/^\/[^/]+\/\d+$/`): return `{ url: resolved.href, sameOrigin: false }` (allows a localhost-subscribed desktop PWA to open a canonical `https://<host>.ts.net/{server}/{N}` deep link while still blocking arbitrary off-origin redirect URLs, `javascript:`, `data:`, and non-tab paths).
    - Anything else → fall back to `{ url: new URL("/", self.location.origin).href, sameOrigin: true }`.
- In `notificationclick`:
  - When `target.sameOrigin` is `true`: match existing window clients via `self.clients.matchAll({ type: "window", includeUncontrolled: true })`, focus and `client.navigate(target.url)` (`.catch(() => client.focus())`), else `self.clients.openWindow(target.url)`.
  - When `target.sameOrigin` is `false` (e.g. SW registered on `http://127.0.0.1:6123` receiving `https://hk-loom2.tail1234.ts.net/hexokit/12`): call `self.clients.openWindow(target.url)` directly so the canonical HTTPS origin opens cleanly without attempting a cross-origin `client.navigate` against a localhost client.
- Add unit tests for `sw.js`'s normalization and `notificationclick` routing (both same-origin relative, same-origin absolute, cross-origin canonical HTTPS tab URL, and hostile URL rejection).

## Affected Memory

- `run-kit/agent-messaging`: (modify) Document additive `url` on `xk mux panes --json` and `xk mux inventory --json` pane rows, resolved once per JSON invocation via the shared canonical-origin helper.
- `run-kit/architecture/cli`: (modify) Document `resolveCanonicalOrigin` in `origin.go`, additive `url` on `xk tab new --json` and `xk operator --json` (plus human `Open it:` line), and `url`/`short` on `xk tab show`.
- `run-kit/rk-riff`: (modify) Document additive `url` on each `windows[]` entry in `xk riff --json`.
- `run-kit/conductor`: (modify) Document additive `url` on `xk conductor --json` and canonical URL on the human receipt's `Open it:` line.
- `run-kit/agent-context`: (modify) Document optional `tab_url` key in version-1 YAML frontmatter and `rk context list --json` rows.
- `run-kit/pwa-and-push`: (modify) Document canonical HTTPS Web Push deep links (`<canonicalUrl>/{server}/{N}`) with local-only relative fallback, `rk present --notify` deep linking, and `sw.js` support for both relative paths and absolute `https://` tab URLs.
- `run-kit/api-and-sockets`: (modify) Document optional `url` field and origin/path validation on `POST /api/notify`.

## Impact

- **Backend CLI (`app/backend/cmd/rk/`)**: `origin.go`, `mux_panes.go`, `mux_inventory.go`, `tab_new.go`, `tab_show.go`, `riff.go`, `operator.go`, `conductor.go`, `context_facts.go`, `notify.go`, `present.go`, plus unit tests (`*_test.go`) and `help_dump_test.go` (for updated `tab show` / `tab new` / `conductor` help text if affected).
- **Backend packages**: `app/backend/internal/agentcontext/format.go` (+ `store_test.go`, `read_test.go`), `app/backend/api/{router.go,sse.go,waiting_push.go,open_url.go,push.go}` (+ `waiting_push_test.go`, `push_test.go`, `open_url_test.go`, `sse_test.go`).
- **Frontend Service Worker**: `app/frontend/public/sw.js` (+ Vitest unit tests covering `normalizeNotificationTarget` and `notificationclick`).
- **MCP**: Zero changes in `app/backend/internal/mcp/` — every MCP tool wrapping these verbs inherits the additive `url` field automatically.
- **Verification & PR evidence**: `just lint`, `just test-backend-race`, `just test-frontend`, and CLI Before/After transcript via `just demo <name> --before` (`app/backend/tests/demo/`).

## Open Questions

None — all design points are settled by the T2 brief and existing T1/codebase conventions (see Assumptions below for confidence grades).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Format every receipt `url`, `tab show` `url`/`short`, and `tab_url` through `internal/tabaddr` (`FormatCanonicalURL`, `FormatShort`) and reuse T1's `resolveLocalHostIdentity` / `targetSelfHealthFn` seams | Binding plan decision (extend `internal/tabaddr`, single source of truth) and `code-quality.md` anti-duplication rule | S:95 R:90 A:95 D:95 |
| 2 | Confident | Emit `<canonicalUrl>/<server>/<N>` when the local daemon reports `canonicalUrl`, else `<resolveOrigin>/<server>/<N>` on all JSON receipts (`mux inventory`, `mux panes`, `tab new`, `tab show`, `riff`, `operator`, `conductor`) and `context save` `tab_url`, resolving the origin once per invocation (and skipping the health probe on human `mux panes`/`mux inventory` output) | Explicitly proposed in plan T2 "Settle at intake #1" and matches T1's shipped `xk tab url` offline-fallback contract | S:75 R:80 A:75 D:70 |
| 3 | Confident | `xk mux panes --json` and `xk mux inventory --json` emit the tab URL `<origin>/<server>/<N>` (without `#%P`) in `url` | Explicitly proposed in plan T2 design item 2 ("tab URL `<origin>/<server>/<N>` matching the tab identity; `pane_id` is already a sibling field") | S:75 R:85 A:75 D:75 |
| 4 | Confident | `xk tab show` includes `url` and `short` in its existing flat `map[string]string` (both human sorted key/value rows and `--json`), so a live tab with no `@rk_win_*` options still emits `short` and `url` and remote T1 `tab_show` decoding stays compatible | Plan T2 explicitly specifies `url` and `short` in both human output and `--json`; flat map preserves `target_resolve.go`'s `map[string]string` decoder and ASCII sort order (`@rk_win_*` before `short`/`url`) | S:70 R:75 A:80 D:65 |
| 5 | Certain | `agentcontext.Facts` adds `TabURL string` with `yaml:"tab_url,omitempty" json:"tab_url"` (schema stays v1), stamped in `readContextPane` whenever caller is inside tmux even if no agent provider identity is present | Plan T2 design item 3 specifies `yaml:"tab_url,omitempty"` on v1 header; `json:"tab_url"` matches every other optional `Facts` field's fixed-key contract in `rk context list --json` | S:85 R:85 A:90 D:85 |
| 6 | Confident | Keep `sseHub.broadcastNotify` (Desktop Shell `/ws/state` leg) on relative `/{server}/{N}` paths while canonicalizing `push.Notify` (Web Push leg) via `canonicalizePushURL(canonicalOrigin, path)`, and pass relative `/{server}/{N}` from `xk present --notify` to `POST /api/notify` for daemon-side canonicalization | Preserves `shell-notifications.ts`'s `sameOriginPath` + TanStack Router navigation when Desktop Shell runs on `127.0.0.1`, avoids an extra CLI health probe in `present --notify`, and guarantees the daemon's live `canonicalUrl` is authoritative | S:75 R:80 A:85 D:75 |
| 7 | Confident | In `app/frontend/public/sw.js`, accept relative same-origin paths, same-origin absolute HTTP(S) URLs, and cross-origin `https://` URLs whose pathname matches `/^\/[^/]+\/\d+$/` (no userinfo); focus+navigate existing window clients when origins match and call `clients.openWindow` when cross-origin | Explicitly described in plan T2 design item 4 and "Settle at intake #2"; balances localhost-PWA-to-tailnet deep linking with defense-in-depth against arbitrary off-origin redirects | S:70 R:80 A:80 D:70 |

7 assumptions (2 certain, 5 confident, 0 tentative, 0 unresolved).
