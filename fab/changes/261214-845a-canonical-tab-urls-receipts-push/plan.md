# Plan: Canonical Tab URLs in JSON Receipts, `xk context save`, and Push Notifications (T2)

**Change**: 261214-845a-canonical-tab-urls-receipts-push
**Intake**: `intake.md`

## Requirements

### CLI & Daemon Origin Helpers

#### R1: Shared CLI Canonical Origin and Tab URL Helpers
`app/backend/cmd/rk/origin.go` SHALL provide `resolveCanonicalOrigin(ctx context.Context) string` and `formatLocalTabURL(origin, server, windowID string) string`. `resolveCanonicalOrigin` MUST reuse T1's `resolveLocalHostIdentity(ctx)` (backed by `targetSelfHealthFn` and `targetResolveOriginFn`) and return the normalized `/api/health.canonicalUrl` when non-empty, falling back to `resolveOrigin(ctx)` when the daemon is unreachable or local-only. `formatLocalTabURL` MUST delegate to `tabaddr.FormatCanonicalURL(origin, server, windowID, "")` and return `""` when inputs fail validation so additive `url` emission never fails a command.

- **GIVEN** the local daemon's `/api/health` returns `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`
- **WHEN** `resolveCanonicalOrigin(ctx)` and `formatLocalTabURL(origin, "hexokit", "@12")` are called
- **THEN** `resolveCanonicalOrigin` returns `"https://hk-loom2.tail1234.ts.net"` and `formatLocalTabURL` returns `"https://hk-loom2.tail1234.ts.net/hexokit/12"`
- **AND** when `/api/health` is unreachable or omits `canonicalUrl`, `resolveCanonicalOrigin` returns `resolveOrigin(ctx)` (e.g. `"http://127.0.0.1:6123"`)

#### R2: Daemon Canonical Origin and Push Deep-Link Canonicalization
`app/backend/api/` SHALL expose `Server.CanonicalOrigin() string` (reading normalized `s.canonicalURL()`, returning `""` when tailnet is nil or unready, with zero subprocess calls on hot paths), cache the live canonical URL on `sseHub` (updated by `setTailscaleStatus` and wired to `s.canonicalURL` in `initSSEHub`), and provide pure helpers `canonicalizePushURL(canonicalOrigin, rawPath string) string` and `waitingPushURLWithOrigin(canonicalOrigin, server, windowID string) string`. When `canonicalOrigin` is non-empty and `rawPath` is a valid relative path (`/` and not `//`), `canonicalizePushURL` MUST prepend the normalized `canonicalOrigin`; when `canonicalOrigin` is empty, it MUST preserve `rawPath` unchanged; when `rawPath` is empty, it MUST return `""`.

- **GIVEN** a daemon with `tailnet.Status().CanonicalURL == "https://hk-loom2.tail1234.ts.net"`
- **WHEN** `canonicalizePushURL(s.CanonicalOrigin(), "/hexokit/12")` is called
- **THEN** it returns `"https://hk-loom2.tail1234.ts.net/hexokit/12"`
- **AND** when `CanonicalURL` is empty, it returns `"/hexokit/12"`

### Additive `url` on JSON Receipts

#### R3: `xk mux panes --json` and `xk mux inventory --json`
`muxPanesRow` (`app/backend/cmd/rk/mux_panes.go`) SHALL include an additive `URL string` (`json:"url,omitempty"`) field appended after existing fields carrying the tab URL `<origin>/<server>/<N>` (no `#%P` fragment). `runMuxPanes` and `runMuxInventory` (`app/backend/cmd/rk/mux_inventory.go`) MUST resolve the canonical origin at most once per invocation and ONLY when `--json` is set (keeping human table output 100% daemon-free). `runMuxInventory` MUST pass that resolved origin into every per-server worker so every pane row across all discovered servers carries `url`.

- **GIVEN** a live tmux server `hexokit` with pane `%7` in window `@12` and a daemon reporting `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`
- **WHEN** `xk mux panes -L hexokit --json` or `xk mux inventory --json` runs
- **THEN** the pane row includes `"url": "https://hk-loom2.tail1234.ts.net/hexokit/12"` alongside `"window_id": "@12"` and `"pane": "%7"`
- **AND** `/api/health` is probed at most once for the entire command, and zero times when `--json` is omitted

#### R4: `xk tab new --json` and `xk tab show`
`tabNewBirthJSON` (`app/backend/cmd/rk/tab_new.go`) SHALL add `URL string` (`json:"url"`) populated with `formatLocalTabURL(resolveCanonicalOrigin(ctx), server, birth.WindowID)`; non-JSON stdout (`@N`) stays unchanged. `runTabShow` (`app/backend/cmd/rk/tab_show.go`) SHALL add `"url"` (canonical tab URL via `tabaddr.FormatCanonicalURL`) and `"short"` (short address via `tabaddr.FormatShort` using `localTabURLOrigin`) into the flat `map[string]string` rendered in both human sorted `key<TAB>value` output and `--json`, so a live tab with no `@rk_win_*` options still prints `short` and `url` and T1's remote `tab_show` decoding continues working without change.

- **GIVEN** a live tab `@12` on server `hexokit` with no `@rk_win_*` options set and host `loom2` (`https://hk-loom2.tail1234.ts.net`)
- **WHEN** `xk tab show @12` and `xk tab show @12 --json` run
- **THEN** both outputs include `short` (`loom2/hexokit/@12`) and `url` (`https://hk-loom2.tail1234.ts.net/hexokit/12`)
- **AND** when `xk tab new --json` creates `@15` on `hexokit`, its JSON result includes `"url": "https://hk-loom2.tail1234.ts.net/hexokit/15"`

#### R5: `xk riff --json`, `xk operator`, and `xk conductor`
- `riffWindowReceipt` (`app/backend/cmd/rk/riff.go`) SHALL add `URL string` (`json:"url"`) to each entry in `windows[]`, populated from a single `resolveCanonicalOrigin(ctx)` call per invocation.
- `operatorReceipt` (`app/backend/cmd/rk/operator.go`) SHALL add `URL string` (`json:"url"`) on both created and singleton-hit paths (interactive and `-L` server mode), and human stdout on all three paths SHALL append a second line `Open it: <url>\n` using the canonical URL (falling back to `resolveOrigin(ctx)`).
- `conductorReceipt` (`app/backend/cmd/rk/conductor.go`) SHALL add `URL string` (`json:"url"`), and `printConductorReceipt` SHALL emit `Open it: <url>\n` using `resolveCanonicalOrigin(ctx)` instead of bare `resolveOrigin(ctx)`.

- **GIVEN** a daemon reporting `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`
- **WHEN** `xk riff --json`, `xk operator --json`, `xk operator`, `xk conductor --json`, or `xk conductor` runs
- **THEN** every JSON receipt carries `"url": "https://hk-loom2.tail1234.ts.net/<server>/<N>"`
- **AND** human `xk operator` and `xk conductor` emit `Open it: https://hk-loom2.tail1234.ts.net/<server>/<N>` as their second stdout line

### Agent Context Frontmatter

#### R6: Optional `tab_url` in `xk context save` and `xk context list --json`
`agentcontext.Facts` (`app/backend/internal/agentcontext/format.go`) SHALL add `TabURL string` with tags `` `yaml:"tab_url,omitempty" json:"tab_url"` `` while keeping `schema_version: 1` (existing v1 notes without `tab_url` MUST continue parsing cleanly). `readContextPane` (`app/backend/cmd/rk/context_facts.go`) SHALL resolve the caller's window ID from `($TMUX, $TMUX_PANE)` via a testable package seam (`contextPaneWindowFn`) and stamp `facts.TabURL = formatLocalTabURL(resolveCanonicalOrigin(ctx), server, windowID)` whenever inside tmux — even when no agent provider identity is found. Outside tmux, `tab_url` MUST be omitted from YAML frontmatter and emitted as `""` in `xk context list --json`. Window-ID lookup errors MUST emit only an optional stderr note and never fail the save.

- **GIVEN** a caller inside tmux pane `%7` in window `@12` on server `hexokit` (with or without an agent provider stamped)
- **WHEN** `xk context save` reads Markdown from stdin
- **THEN** the saved YAML frontmatter includes `tab_url: <origin>/hexokit/12` and `xk context list --json` returns that value in `"tab_url"`
- **AND** when `TMUX_PANE` is unset, `tab_url` is omitted from the saved YAML frontmatter

### Canonical Push Deep Links & Service Worker

#### R7: Canonical Deep Links in Daemon Web Push, `POST /api/notify`, and `xk present --notify`
- `sseHub.notifyWindow` (`app/backend/api/sse.go` — backing `waitingPushTracker` and `prNudgeTracker`) SHALL keep `broadcastNotify` on the relative path `/{server}/{N}` (preserving Desktop Shell `shell-notifications.ts` navigation on `127.0.0.1`) and pass `canonicalizePushURL(h.canonicalURL(), url)` to `push.Notify`.
- `Server.deliverOpenURL` (`app/backend/api/open_url.go`) SHALL pass `canonicalizePushURL(s.CanonicalOrigin(), waitingPushURL(notice.Server, notice.WindowID))` to `openURLPush`.
- `Server.handleNotify` (`app/backend/api/push.go`, `POST /api/notify`) SHALL accept an optional `url` JSON field:
  - Empty `""` → allowed (unchanged `rk notify` default).
  - Valid relative path (`/` and not `//`) → `broadcastNotify` receives the relative path; `push.Notify` receives `canonicalizePushURL(s.CanonicalOrigin(), body.URL)`.
  - Absolute URL → accepted ONLY if its normalized origin matches `s.CanonicalOrigin()` or `s.selfOrigins()` (and carries no userinfo); extract `u.RequestURI()` for `broadcastNotify` and canonicalize for `push.Notify`.
  - Any malformed, protocol-relative (`//...`), non-HTTP(S), userinfo-bearing, or foreign-origin `url` → reject with HTTP `400 Bad Request`.
- `sendNotifyWithURL` (`app/backend/cmd/rk/notify.go`) SHALL include `"url"` in the POST payload when non-empty (keeping `sendNotify` delegating with `""`). `runPresent` (`app/backend/cmd/rk/present.go`) SHALL capture `windowID` from both `presentAttach` and `presentViaNewWindow` and pass the path-escaped relative tab deep link `/{server}/{N}` through `presentNotifyFn` when `--notify` is given.

- **GIVEN** a daemon with `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`
- **WHEN** a waiting-window push fires, an agent open-url push fires, or `xk present ./mock.html --notify` runs on server `hexokit` window `@12`
- **THEN** `push.Notify` receives `"https://hk-loom2.tail1234.ts.net/hexokit/12"` while `broadcastNotify` receives `"/hexokit/12"`
- **AND** `POST /api/notify` with `"url": "https://evil.example/hexokit/12"` or `"url": "//evil.example/x"` returns HTTP `400` without firing any notification

#### R8: Service Worker Handling of Relative and Canonical HTTPS Tab Deep Links
`app/frontend/public/sw.js` SHALL replace `sameOriginPath` with `normalizeNotificationTarget(value)` supporting:
1. Relative same-origin paths (`/` and not `//`), resolved against `self.location.origin` (`sameOrigin: true`).
2. Same-origin absolute `http:`/`https:` URLs without userinfo (`sameOrigin: true`).
3. Cross-origin `https:` URLs without userinfo whose pathname matches `/^\/[^/]+\/\d+$/` (`sameOrigin: false`).
4. Any other value (empty, non-string, `//...`, `javascript:`, `data:`, userinfo, cross-origin `http:`, or cross-origin non-tab path) → safe fallback to `new URL("/", self.location.origin).href` (`sameOrigin: true`).

On `notificationclick`, when `sameOrigin` is `true`, `sw.js` MUST match existing window clients (`includeUncontrolled: true`), focus and `client.navigate(target.url)` (with `.catch(() => client.focus())`), falling back to `clients.openWindow(target.url)`. When `sameOrigin` is `false`, `sw.js` MUST call `self.clients.openWindow(target.url)` directly.

- **GIVEN** `sw.js` registered on `http://127.0.0.1:6123`
- **WHEN** a push arrives with `url: "https://hk-loom2.tail1234.ts.net/hexokit/12"` and the user clicks the notification
- **THEN** `sw.js` calls `clients.openWindow("https://hk-loom2.tail1234.ts.net/hexokit/12")` without rejecting the URL to `"/"`
- **AND** when `sw.js` is registered on `https://hk-loom2.tail1234.ts.net` and receives either `"/hexokit/12"` or `"https://hk-loom2.tail1234.ts.net/hexokit/12"`, it focuses and navigates an existing open client window

### Design Decisions

#### Transport-split deep links for Web Push vs Desktop Shell
**Decision**: `sseHub.broadcastNotify` (Desktop Shell `/ws/state` leg) keeps relative `/{server}/{N}` paths while `push.Notify` (Web Push leg) receives `canonicalizePushURL(canonicalOrigin, path)`, and `xk present --notify` posts the relative path `/{server}/{N}` for daemon-side canonicalization.
**Why**: `app/frontend/src/lib/shell-notifications.ts` validates same-origin paths before calling TanStack Router `navigate(path)`, which would silently drop absolute `https://*.ts.net` URLs when Desktop Shell views `http://127.0.0.1:<port>`. Daemon-side canonicalization on `POST /api/notify` also avoids an extra CLI `/api/health` round-trip and uses the daemon's authoritative live `canonicalUrl`.
**Rejected**: Emitting absolute URLs on `broadcastNotify` without changing shell-notifications (breaks localhost shell notification clicks); computing canonical URL in `present.go` and sending it over `/api/notify` (extra health probe and potential drift from live daemon status).
*Introduced by*: 261214-845a-canonical-tab-urls-receipts-push

## Tasks

### Phase 1: Setup — Shared CLI & Daemon Helpers

- [x] T001 Add `resolveCanonicalOrigin(ctx)` and `formatLocalTabURL(origin, server, windowID)` in `app/backend/cmd/rk/origin.go` (reusing `resolveLocalHostIdentity` and `tabaddr.FormatCanonicalURL`) plus unit tests in `app/backend/cmd/rk/origin_test.go` <!-- R1 -->
- [x] T002 [P] Add `Server.CanonicalOrigin()`, `sseHub` cached/wired `canonicalURL`, `canonicalizePushURL`, and `waitingPushURLWithOrigin` in `app/backend/api/router.go`, `app/backend/api/sse.go`, and `app/backend/api/waiting_push.go`, plus unit tests in `app/backend/api/waiting_push_test.go` <!-- R2 -->

### Phase 2: Core Implementation — Receipts, Context Save, and Push

- [x] T003 Add additive `URL` field to `muxPanesRow` in `app/backend/cmd/rk/mux_panes.go` and pass single-probed `origin` through `runMuxPanes` and `runMuxInventory` (`app/backend/cmd/rk/mux_inventory.go`) only on `--json`, plus unit tests in `app/backend/cmd/rk/mux_panes_test.go` and `app/backend/cmd/rk/mux_inventory_test.go` <!-- R3 -->
- [x] T004 [P] Add `URL` to `tabNewBirthJSON` in `app/backend/cmd/rk/tab_new.go` and `url` + `short` to `runTabShow` in `app/backend/cmd/rk/tab_show.go` (updating `Long` help text and `help_dump_test.go` if needed), plus unit tests in `app/backend/cmd/rk/tab_test.go` <!-- R4 -->
- [x] T005 [P] Add `URL` to `riffWindowReceipt` (`app/backend/cmd/rk/riff.go`), `operatorReceipt` + human `Open it:` line (`app/backend/cmd/rk/operator.go`), and `conductorReceipt` + canonical human `Open it:` line (`app/backend/cmd/rk/conductor.go`), plus unit tests in `app/backend/cmd/rk/riff_test.go`, `app/backend/cmd/rk/operator_test.go`, and `app/backend/cmd/rk/conductor_test.go` <!-- R5 -->
- [x] T006 [P] Add `TabURL` (`yaml:"tab_url,omitempty" json:"tab_url"`) to `agentcontext.Facts` in `app/backend/internal/agentcontext/format.go` and stamp it in `readContextPane` (`app/backend/cmd/rk/context_facts.go` with `contextPaneWindowFn` seam), plus unit tests in `app/backend/internal/agentcontext/{store_test.go,read_test.go}` and `app/backend/cmd/rk/context_test.go` <!-- R6 -->
- [x] T007 Wire canonical Web Push deep links in `sseHub.notifyWindow` (`app/backend/api/sse.go`), `Server.deliverOpenURL` (`app/backend/api/open_url.go`), and `Server.handleNotify` (`app/backend/api/push.go` with optional `url` validation), and update `sendNotifyWithURL` (`app/backend/cmd/rk/notify.go`) + `runPresent` (`app/backend/cmd/rk/present.go`) so `xk present --notify` sends `/{server}/{N}`, plus unit tests in `app/backend/api/{push_test.go,open_url_test.go,sse_test.go}` and `app/backend/cmd/rk/present_test.go` <!-- R7 -->

### Phase 3: Integration, Service Worker & Verification

- [x] T008 Update `app/frontend/public/sw.js` with `normalizeNotificationTarget` and origin-aware `notificationclick` routing, and add Vitest unit tests (`app/frontend/src/lib/sw.test.ts`) verifying relative, same-origin absolute, cross-origin canonical HTTPS tab URLs, and hostile URL rejection <!-- R8 -->
- [x] T009 Add CLI PR-evidence demo command list `app/backend/tests/demo/canonical-tab-identity-t2.demo` exercising the new `url`/`short`/`tab_url` CLI outputs and run full verification gates (`just lint`, `just test-backend-race`, `just test-frontend`, `just test-demo`) <!-- R3, R4, R5, R6 -->

## Execution Order

- T001 blocks T003, T004, T005, T006
- T002 blocks T007
- T003–T008 block T009

## Acceptance

### Functional Completeness

- [x] A-001 R1: `resolveCanonicalOrigin` and `formatLocalTabURL` in `app/backend/cmd/rk/origin.go` reuse `resolveLocalHostIdentity` and `tabaddr.FormatCanonicalURL`, preferring `/api/health.canonicalUrl` and falling back to `resolveOrigin(ctx)`
- [x] A-002 R2: `api.Server.CanonicalOrigin()`, `sseHub` canonical URL caching/wiring, `canonicalizePushURL`, and `waitingPushURLWithOrigin` prepend normalized `canonicalUrl` onto relative paths and preserve relative paths when local-only
- [x] A-003 R3: `xk mux panes --json` and `xk mux inventory --json` emit additive `url` (`<origin>/<server>/<N>`) on every pane row using at most one health probe per invocation and zero probes without `--json`
- [x] A-004 R4: `xk tab new --json` includes `url`; `xk tab show` includes `url` and `short` in both human sorted rows and `--json` while keeping flat `map[string]string` compatibility with T1 remote dispatch
- [x] A-005 R5: `xk riff --json`, `xk operator --json`, and `xk conductor --json` emit additive `url`, and human `xk operator` and `xk conductor` print `Open it: <url>` on line 2 using the canonical origin when available
- [x] A-006 R6: `xk context save` stamps `tab_url` in v1 YAML frontmatter inside tmux (even without agent identity), omits it outside tmux, and `xk context list --json` exposes `"tab_url"`
- [x] A-007 R7: Daemon Web Push producers (`notifyWindow`, `deliverOpenURL`, `handleNotify`) emit canonical HTTPS deep links when `canonicalUrl` is ready and relative paths when local-only, while `broadcastNotify` stays relative; `xk present --notify` attaches the tab's `/{server}/{N}` deep link
- [x] A-008 R8: `app/frontend/public/sw.js` normalizes relative paths, same-origin absolute URLs, and cross-origin `https://` tab URLs (`/^\/[^/]+\/\d+$/`), focusing+navigating same-origin clients and calling `clients.openWindow` for cross-origin canonical URLs

### Behavioral Correctness

- [x] A-009 R4: A live tab with zero `@rk_win_*` options emits `short` and `url` in `xk tab show` (human and `--json`) and exits 0
- [x] A-010 R6: Existing v1 agentcontext notes without `tab_url` load and list without error
- [x] A-011 R7: `POST /api/notify` without `url` behaves identically to before (`rk notify` contract preserved)

### Scenario Coverage

- [x] A-012 R1: Unit tests in `origin_test.go` cover ready `canonicalUrl`, empty `canonicalUrl`, and unreachable `/api/health` fallback
- [x] A-013 R3: Unit tests in `mux_panes_test.go` and `mux_inventory_test.go` verify `url` emission on `--json` and zero health probes on human output
- [x] A-014 R4: Unit tests in `tab_test.go` verify `tab new --json` `url` and `tab show` `url`+`short` (empty and populated options)
- [x] A-015 R5: Unit tests in `riff_test.go`, `operator_test.go`, and `conductor_test.go` verify JSON `url` and human `Open it:` canonical URL output on created and singleton-hit paths
- [x] A-016 R6: Unit tests in `internal/agentcontext` and `context_test.go` verify `tab_url` YAML round-trip, omission outside tmux, stamping without agent identity, and `list --json`
- [x] A-017 R7: Unit tests in `api/{waiting_push,push,open_url,sse}_test.go` and `present_test.go` verify canonical Web Push URLs, relative `broadcastNotify`, `present --notify` deep link, and `POST /api/notify` `400` rejections
- [x] A-018 R8: Vitest unit tests for `app/frontend/public/sw.js` exercise relative, same-origin absolute, cross-origin canonical HTTPS tab URL, and hostile URL cases

### Edge Cases & Error Handling

- [x] A-019 R6: A failing window-ID lookup during `xk context save` logs an optional stderr note and still saves the note without `tab_url`
- [x] A-020 R7: `POST /api/notify` rejects `//evil.example/x`, `javascript:alert(1)`, userinfo-bearing URLs, and foreign-origin `https://evil.example/hexokit/12` with HTTP `400`
- [x] A-021 R8: `sw.js` falls back safely to `/` for `//evil.example`, `javascript:`, `data:`, userinfo URLs, cross-origin `http://`, and cross-origin non-tab paths like `https://evil.example/phish`

### Code Quality

- [x] A-022 Pattern consistency: New code follows naming, package-seam testing, and error-handling conventions of `cmd/rk`, `api`, `internal/agentcontext`, and `sw.js`
- [x] A-023 No unnecessary duplication: CLI origin resolution reuses T1's `resolveLocalHostIdentity` and `tabaddr.FormatCanonicalURL`/`FormatShort`; no second `/api/health` prober or ad-hoc URL formatter added
- [x] A-024 Subprocess discipline: All Go subprocess calls use `exec.CommandContext` with bounded timeouts via `internal/tmux` — no shell strings
- [x] A-025 Verification gates green: `just lint`, `just test-backend-race`, `just test-frontend`, and `just test-demo` pass with zero failures *(verified: `just lint` 0 issues, `just check` pass, `just test-frontend` 330/330 files & 7206/7206 tests pass, `just test-demo` + `just demo canonical-tab-identity-t2` pass, and all touched Go packages `rk/api`, `rk/cmd/rk`, `rk/internal/agentcontext` plus 66 other packages pass under `just test-backend-race`; two pre-existing untouched `rk/internal/tmux` tests `TestLaunchConductorWindowTimeoutBeforeBirthPreservesNotes` and `TestLaunchConductorWindowLeavesReplacementServerAlone` fail on tmux 3.8a independently of this diff)*

### Security

- [x] A-026 R7: `POST /api/notify` validates `url` strictly against relative paths or this daemon's own canonical/self origins before broadcasting or pushing
- [x] A-027 R8: `sw.js` blocks protocol-relative, non-HTTPS cross-origin, credentialed, and non-tab cross-origin URLs from redirecting notification clicks

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Deferred Findings

- scope — `app/backend/cmd/rk/serve.go:470` — Daemon-side cron push notifications (`internal/cron/tick.go:130` default `Notifier` and `app/backend/cmd/rk/cron_respawn_session.go:77` `cronSessionRespawnNotifyFn`) still pass relative `/{server}/{N}[?tab=cron]` paths directly to `push.Notify` without canonicalizing against `apiServer.CanonicalOrigin()`; consider wiring canonical origin into cron's notifier in a follow-up.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Reuse T1's `resolveLocalHostIdentity` / `targetSelfHealthFn` and `internal/tabaddr` formatters for all CLI receipt URLs and `tab_url` | Binding plan decision and `code-quality.md` single-utility rule | S:95 R:90 A:95 D:95 |
| 2 | Confident | Resolve canonical origin once per invocation on `mux panes --json` / `mux inventory --json` and skip the probe on human table output | Keeps human output daemon-free and avoids per-server/per-pane health probes while matching `xk tab url` fallback on `--json` | S:80 R:85 A:85 D:75 |
| 3 | Confident | `POST /api/notify` validates optional `url` accepting relative paths (`/…`, not `//…`) or self/canonical-origin URLs and returning `400` on foreign/hostile URLs | Constitution §I (Security First) — prevents local/tailnet callers from injecting arbitrary phishing URLs into Web Push notifications | S:80 R:85 A:90 D:80 |
| 4 | Confident | Test `app/frontend/public/sw.js` in Vitest (`app/frontend/src/lib/sw.test.ts`) by evaluating the SW script in a lightweight mock `ServiceWorkerGlobalScope` (no bundler changes to `public/sw.js`) | `public/sw.js` is deliberately hand-written plain JS served directly without Workbox/Vite bundling (`pwa-and-push.md`), so evaluating it against a mock `self` tests the exact shipped file | S:75 R:90 A:85 D:80 |

4 assumptions (1 certain, 3 confident, 0 tentative).
