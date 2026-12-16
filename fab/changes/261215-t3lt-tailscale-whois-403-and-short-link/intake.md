# Intake: Tailscale WhoIs 403 Diagnostics & Short Host-Link Onboarding

**Change**: 261215-t3lt-tailscale-whois-403-and-short-link
**Created**: 2026-12-16

## Origin

> Execute step W1 (tailscale-whois-403-and-short-link) of the plan at `/Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-15-tailscale-onboarding-home-autorestore.md`. Read the whole plan first (Locked Decisions and Merge-Order Notes bind you), then implement only the W1 Brief.

Initiated as Worker 1 (`W1`) of a three-worker parallel onboarding-polish plan produced from a `/fab-discuss` session (`26-12-15-tailscale-onboarding-home-autorestore.md`). All key design choices are bound by the plan's **Locked Decisions** and **Merge-Order Notes** (W1 has zero file overlap with W2 or W3; the companion static script at `https://hexokit.com/link` ships out-of-repo in `sahil87/hexokit-site`).

## Why

1. **Opaque 403 on tagged callers**: When a user connects over `tsnet` from one of their own **tagged** Tailscale devices to an untagged `hk-*` HexoKit node, Tailscale classifies the tagged device under `tagged-devices` with a different identity from the personal owner account. `WhoIsMiddleware` currently returns raw JSON `{"error":"forbidden: tailscale access restricted to node owner"}` to every client — including browsers and the Electron Desktop Shell — with no explanation of why a personal tagged device was rejected and no remediation steps.
2. **Misleading Settings → Hosts access-control copy**: `TailscaleAccessRow` labels the `tailscale.allow_tailnet_members` toggle `"Only my Tailscale account"` vs `"Tailnet members"` and hides its explanatory note unless the host itself is already tagged. Solo users assume `"Only my Tailscale account"` covers all of their own devices, unaware that Tailscale treats tagged devices as non-owner callers.
3. **193-character onboarding command**: `LinkHostPanel` currently renders `(command -v xk >/dev/null || curl -fsSL https://hexokit.com/install | sh -s -- hexokit) && PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin" xk hosts link https://hk-...ts.net`. That 193-character command wraps poorly on narrow screens and looks intimidating when a static ~8-line POSIX script at `https://hexokit.com/link` plus scheme-less `*.ts.net` peer parsing cuts it to ~77 characters (`curl -fsSL https://hexokit.com/link | sh -s -- <fqdn>`).

Without these fixes, solo users with tagged Tailscale nodes hit a dead-end raw JSON 403 page with no actionable guidance, misunderstand why the access-control toggle blocked their own device, and copy a fragile multi-line shell string to onboard new machines.

**Why this approach over alternatives**:
- Keeping the owner-only fail-closed default in `WhoIsMiddleware` prevents shared/company tailnets with wide-open ACLs and `tagOwners` from exposing a developer's untagged laptop to org-tagged servers.
- Never guessing a Tailscale tag name (e.g., `tag:dev`) avoids broken instructions across org-specific tag taxonomies; instead, diagnostics explain the exact cause and offer both fixes (tag this host in Tailscale admin console, or set `tailscale.allow_tailnet_members: true`).
- Adding a dedicated `hosts.NormalizePeerOrigin` keeps persisted `hosts.yaml` validation (`NormalizeOrigin` / `ValidateOrigin`) strict while letting `xk hosts link` accept bare `*.ts.net` hostnames.

## What Changes

### 1. Backend: Content-Negotiated Actionable `WhoIsMiddleware` 403

**Files**: `app/backend/internal/tailnet/whois.go`, `app/backend/internal/tailnet/whois_test.go`

- **Keep all admission rules unchanged**:
  - Missing `lookup`, lookup error, `caller == nil`, or `!(caller.UserID != 0 || caller.Tagged)` → HTTP `403` JSON `{"error":"tailnet identity unavailable"}`.
  - `self.Tagged || membersAllowed` → admit.
  - `self.UserID != 0 && caller.UserID == self.UserID` → admit.
  - Otherwise → reject HTTP `403`.
- **Add pure helper `wantsHTML(r *http.Request) bool`**:
  - Return `false` if `r == nil || r.URL == nil`.
  - Return `false` if `strings.HasPrefix(r.URL.Path, "/api/")`, `r.URL.Path == "/mcp"`, or `strings.HasPrefix(r.URL.Path, "/ws/")`.
  - Inspect `r.Header.Get("Accept")`: return `true` when `Accept` explicitly includes `text/html` with a non-zero quality weight (`q > 0`) and does not assign a strictly higher quality weight to `application/json`. Empty `Accept` or `*/*` alone returns `false` (defaults to JSON).
- **JSON rejection response (`!wantsHTML(r)`)**:
  - `Content-Type: application/json`, HTTP `403`.
  - Preserve `"error": "forbidden: tailscale access restricted to node owner"` verbatim for backward compatibility with existing tests and clients.
  - Add additive `"hint"` field:
    - When `caller.Tagged` is `true`:
      ```
      Caller is a tagged Tailscale device. Tag this HexoKit node in the Tailscale admin console (https://login.tailscale.com/admin/machines) to use Tailscale ACLs, or run 'xk settings set tailscale.allow_tailnet_members true' on this host.
      ```
    - When `caller.Tagged` is `false`:
      ```
      Run 'xk settings set tailscale.allow_tailnet_members true' on this host (Settings -> Hosts -> Access control) to allow other tailnet members.
      ```
  - Include `"callerTagged", caller.Tagged` in the `logger.Warn("tailnet whois rejected non-owner caller", ...)` structured log call.
- **HTML rejection response (`wantsHTML(r)` is `true`)**:
  - Headers: `Content-Type: text/html; charset=utf-8`, `X-Content-Type-Options: nosniff`, HTTP `403`.
  - Render a minimal, dark/light-aware (`color-scheme: light dark` / `@media (prefers-color-scheme: dark)`), monospace, zero-external-asset, zero-script HTML page using package-compiled `html/template` (strict HTML escaping on all dynamic fields — never raw string concatenation).
  - Display-name resolution for template data:
    - `CallerName` (for tagged callers): first non-empty of `caller.NodeName`, `caller.ComputedName`, `caller.LoginName`, fallback `"unknown device"`.
    - `CallerLogin` (for untagged callers): `caller.LoginName`, fallback `"unknown account"`.
    - `OwnerAccount`: `self.LoginName`, fallback `"node owner"`.
  - Page content:
    - Heading: `Tailscale access restricted to node owner`
    - Cause line:
      - If `caller.Tagged`: `Connected from tagged device <CallerName> (tagged-devices). Tailscale treats tagged devices as separate from your personal account, and this HexoKit host is restricted to its owner (<OwnerAccount>).`
      - Else: `Connected as <CallerLogin>, but this HexoKit host is restricted to its owner (<OwnerAccount>).`
    - Two concrete fix options (never guessing a specific Tailscale tag name):
      1. **Use Tailscale ACLs for this host (recommended if you use tags):** Tag this host in the [Tailscale admin console](https://login.tailscale.com/admin/machines) (`target="_blank" rel="noopener noreferrer"`) — tagged HexoKit nodes automatically delegate access control to your Tailscale ACLs.
      2. **Allow tailnet members & tagged devices on this host:** Run on the remote machine:
         ```sh
         xk settings set tailscale.allow_tailnet_members true
         ```
         *(or open Settings → Hosts → Access control → Tailnet ACLs).*
- **Leaf package invariant**: `internal/tailnet` remains a pure leaf package with zero imports on `internal/settings` or `internal/tmux`.
- **Unit tests (`whois_test.go`)**:
  - Existing JSON 403 tests pass unchanged (`body["error"] == "forbidden: tailscale access restricted to node owner"`).
  - Tagged caller JSON response includes `"hint"` mentioning tagged device, `https://login.tailscale.com/admin/machines`, and `xk settings set tailscale.allow_tailnet_members true`.
  - Untagged non-owner caller JSON response includes `"hint"` mentioning `xk settings set tailscale.allow_tailnet_members true`.
  - Browser `Accept: text/html,application/xhtml+xml,*/*;q=0.8` on `/` returns `403`, `Content-Type: text/html; charset=utf-8`, `X-Content-Type-Options: nosniff`, both fix instructions, tagged vs untagged cause lines, and properly HTML-escaped hostile caller/owner names (e.g., `<script>alert(1)</script>`).
  - `/api/health`, `/mcp`, and `/ws/state` with `Accept: text/html` still return JSON (never HTML).
  - `Accept: application/json, text/html;q=0.5` and `Accept: text/html;q=0` on `/` return JSON.

### 2. Backend: Scheme-less `*.ts.net` Peer Hostnames in `xk hosts link`

**Files**: `app/backend/internal/hosts/validate.go`, `app/backend/internal/hosts/validate_test.go`, `app/backend/cmd/xk/hosts.go`, `app/backend/cmd/xk/hosts_test.go`, `app/backend/api/hosts.go`, `app/backend/api/hosts_test.go`

- **Keep `hosts.NormalizeOrigin` and `hosts.ValidateOrigin` strict and unchanged**: stored `hosts.yaml` entries and strict origin callers continue requiring explicit `http://` or `https://`.
- **Add `hosts.NormalizePeerOrigin(raw string) (string, error)`** in `app/backend/internal/hosts/validate.go`:
  - Trim whitespace. If empty or containing embedded whitespace/control characters, delegate to `NormalizeOrigin(raw)` for the consistent error message.
  - If `!strings.Contains(trimmed, "://")`:
    - Only accept scheme-less input when `!strings.ContainsAny(trimmed, "/?#")` (bare host with optional `:port` — rejects path/query/fragment typos like `foo.ts.net/bar`) AND `IsTsnetOrigin("https://" + trimmed)` is `true` (strictly `*.ts.net`, excluding bare `ts.net`, valid hostname & port, no credentials).
    - When accepted, return `NormalizeOrigin("https://" + trimmed)` (lowercases hostname, strips default `:443`).
    - Otherwise fall through to `NormalizeOrigin(trimmed)` so bare non-`*.ts.net` inputs (`not-a-url`, `example.com`, `ts.net`, `foo.ts.net/path`) return the standard `"must use http:// or https://"` error.
  - If `strings.Contains(trimmed, "://")`: delegate directly to `NormalizeOrigin(trimmed)`.
- **Wire `NormalizePeerOrigin` into `xk hosts link` CLI & API**:
  - `runHostsLink` in `app/backend/cmd/xk/hosts.go`: replace `hosts.NormalizeOrigin(args[0])` with `hosts.NormalizePeerOrigin(args[0])`.
  - `handleHostsLink` in `app/backend/api/hosts.go`: replace `hosts.NormalizeOrigin(req.PeerURL)` with `hosts.NormalizePeerOrigin(req.PeerURL)`.
  - In `postPeerHostAdd` (`app/backend/api/hosts.go`): decode optional `"hint"` alongside `"error"` on non-200 JSON responses and append it (`fmt.Sprintf("%s — %s", errDoc.Error, errDoc.Hint)`) when present so CLI `xk hosts link` surfaces tagged-caller 403 hints directly.
- **CLI help updates (`app/backend/cmd/xk/hosts.go`)**:
  - Update `hostsLinkCmd.Long` and `hostsLinkCmd.Example` (and `hostsCmd.Example`) to show that bare `*.ts.net` hostnames (defaulting to `https://`, e.g., `hexokit hosts link hk-loom2.tail1234.ts.net`) and full `https://` URLs both work. Check conformance against `shll standards` CLI help rules.
- **Unit tests**:
  - `internal/hosts/validate_test.go`: `NormalizePeerOrigin` accepts bare `hk-box.tail1234.ts.net`, uppercase `HK-Box.Tail1234.TS.NET`, bare with `:443` (stripped), bare with `:8443` (preserved), full `https://` and `http://` origins; rejects bare `ts.net`, `example.com`, `not-a-url`, `hk-box.tail1234.ts.net/path`, `user@hk-box.tail1234.ts.net`, `foo bar.ts.net`, empty string; confirms `NormalizeOrigin` still rejects bare `hk-box.tail1234.ts.net`.
  - `cmd/xk/hosts_test.go`: `xk hosts link hk-loom2.tail1234.ts.net` normalizes to `https://hk-loom2.tail1234.ts.net` and forwards it to `/api/hosts/link`; bare non-`.ts.net` still exits 2 (usage error).
  - `api/hosts_test.go`: `POST /api/hosts/link` accepts `{"peerUrl":"hk-loom2.tail1234.ts.net"}`, normalizes to `https://hk-loom2.tail1234.ts.net`, rejects bare non-`.ts.net` with `400`, and surfaces peer 403 `hint` when present.

### 3. Frontend: Clarified Access Control Copy & Short Link Command

**Files**: `app/frontend/src/components/settings-remote-this-host.tsx`, `app/frontend/src/components/settings-remote-other-hosts.tsx`, `app/frontend/src/components/settings-remote-panel.test.tsx`, `app/frontend/tests/e2e/settings-remote.spec.ts`

- **`TailscaleAccessRow` (`app/frontend/src/components/settings-remote-this-host.tsx`)**:
  - Keep `meta="tailscale.allow_tailnet_members"`, `role="group"`, `aria-label="Access control"`, and `aria-pressed` semantics unchanged.
  - Update segmented toggle button labels:
    - `false`: `"Owner only"` (replaces `"Only my Tailscale account"`)
    - `true`: `"Tailnet ACLs"` (replaces `"Tailnet members"`)
  - Render an explanatory note (`mt-1 text-[10px] text-text-secondary`) directly beneath the toggle in all states:
    - `status.tagged === true`: `"This node is tagged — Tailscale ACLs govern access regardless of this setting."`
    - `!status.tagged && !allowMembers`: `"Only untagged devices signed in to your Tailscale account can connect. Your own tagged devices require Tailnet ACLs here or tagging this host in Tailscale."`
    - `!status.tagged && allowMembers`: `"Any member or tagged device permitted by your Tailscale ACLs can connect."`
- **`LinkHostPanel` (`app/frontend/src/components/settings-remote-other-hosts.tsx`)**:
  - Add pure helper `formatLinkPeerTarget(canonicalUrl: string): string` (exported for direct unit testing):
    - Parse `canonicalUrl` with `new URL(canonicalUrl)`.
    - If `url.protocol === "https:"`, `url.port === ""` (i.e. default HTTPS port), and `url.hostname.toLowerCase().endsWith(".ts.net")` with `url.hostname.length > ".ts.net".length`: return `url.hostname.toLowerCase()` (e.g., `hk-mac-mini.bat-ordinal.ts.net`).
    - Otherwise (`http://`, non-443 port, custom non-`.ts.net` domain, or parse error): return `canonicalUrl` verbatim.
  - Replace the 193-char `INSTALL_PREFIX` constant with `LINK_SCRIPT_URL = "https://hexokit.com/link"`:
    - `const peerTarget = formatLinkPeerTarget(linkTargetCanonicalUrl);`
    - **New machine** (`variant === "new"`): `` `curl -fsSL ${LINK_SCRIPT_URL} | sh -s -- ${peerTarget}` ``
    - **Already installed** (`variant === "installed"`): `` `xk hosts link ${peerTarget}` ``
- **Frontend tests & Playwright e2e**:
  - Update `app/frontend/src/components/settings-remote-panel.test.tsx`: new button names (`"Owner only"`, `"Tailnet ACLs"`), all three access-control explanatory note states, `formatLinkPeerTarget` edge cases, and short `https://hexokit.com/link` / `xk hosts link <fqdn>` command outputs.
  - Update `app/frontend/tests/e2e/settings-remote.spec.ts` (including JSDoc intent comments per Constitution § Test Intent Comments): verify the short `curl -fsSL https://hexokit.com/link | sh -s --` command and updated Access control copy on desktop and mobile.

### 4. PR Evidence & Verification Demos

- **CLI demo**: `app/backend/tests/demo/hosts-link-short.demo` (run via `just demo hosts-link-short --before`) demonstrating `xk hosts link --help`, bare `*.ts.net` acceptance (`xk hosts link hk-loom2.tail1234.ts.net --timeout 100ms`), and bare non-`.ts.net` rejection (`xk hosts link not-a-url`).
- **Web demo**: `app/frontend/tests/demo/settings-hosts-link-short.demo.ts` (run via `just demo settings-hosts-link-short --before`) recording Settings → Hosts on desktop and mobile showing the updated Access control toggle/copy and short Link New Host command.
- **Verification gates**: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-remote"`, `just build`.

## Affected Memory

- `hexokit/tailscale`: (modify) Document content-negotiated HTML vs JSON 403 responses in `WhoIsMiddleware`, the additive JSON `hint` field, and tagged-caller diagnostics.
- `hexokit/hosts`: (modify) Document `hosts.NormalizePeerOrigin` accepting bare `*.ts.net` hostnames (defaulting to `https://`) in `xk hosts link` and `POST /api/hosts/link`, while keeping `NormalizeOrigin`/`ValidateOrigin` strict.
- `hexokit/ui/dialogs-and-state`: (modify) Update Settings → Hosts documentation for `"Owner only"` / `"Tailnet ACLs"` access-control copy and the short `https://hexokit.com/link` / scheme-less `*.ts.net` Link New Host command.

## Impact

- **Backend**:
  - `app/backend/internal/tailnet/whois.go` (+ `whois_test.go`)
  - `app/backend/internal/hosts/validate.go` (+ `validate_test.go`)
  - `app/backend/cmd/xk/hosts.go` (+ `hosts_test.go`)
  - `app/backend/api/hosts.go` (+ `hosts_test.go`)
  - `app/backend/tests/demo/hosts-link-short.demo` (new CLI demo)
- **Frontend**:
  - `app/frontend/src/components/settings-remote-this-host.tsx`
  - `app/frontend/src/components/settings-remote-other-hosts.tsx`
  - `app/frontend/src/components/settings-remote-panel.test.tsx`
  - `app/frontend/tests/e2e/settings-remote.spec.ts`
  - `app/frontend/tests/demo/settings-hosts-link-short.demo.ts` (new web demo)
- **Zero overlap with parallel workers W2 and W3** (disjoint backend and frontend files).
- **External companion dependency**: Static script `https://hexokit.com/link` deployed independently via `sahil87/hexokit-site` (`sites/astro-starlight-terminal1/public/link`).

## Open Questions

None — all behavioral decisions are locked by `/Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-15-tailscale-onboarding-home-autorestore.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Preserve owner-only fail-closed default in `WhoIsMiddleware` and never guess Tailscale tag names | Locked Decision in plan `26-12-15-tailscale-onboarding-home-autorestore.md` — prevents exposing untagged laptops on shared/company tailnets and avoids wrong org-specific tag guesses | S:95 R:85 A:95 D:95 |
| 2 | Certain | Content-negotiate non-owner 403 responses: self-contained `html/template` HTML when `Accept` prefers `text/html` on non-`/api/*`, non-`/mcp`, non-`/ws/*` paths; backward-compatible JSON with additive `hint` otherwise | Locked Decision + W1 Brief in plan `26-12-15-tailscale-onboarding-home-autorestore.md` | S:95 R:90 A:95 D:90 |
| 3 | Certain | Keep `hosts.NormalizeOrigin` and `hosts.ValidateOrigin` strict; add `hosts.NormalizePeerOrigin` accepting bare `*.ts.net` hostnames (optional `:port`, no `/`, `?`, or `#`) for `runHostsLink` and `handleHostsLink` | Locked Decision + W1 Brief in plan `26-12-15-tailscale-onboarding-home-autorestore.md` | S:95 R:90 A:95 D:90 |
| 4 | Certain | Replace the 193-char `INSTALL_PREFIX` in `LinkHostPanel` with `https://hexokit.com/link` piped to `sh -s -- <peerTarget>` (new machine) and `xk hosts link <peerTarget>` (already installed), stripping `https://` only for default-port `*.ts.net` URLs via `formatLinkPeerTarget` | Locked Decision + W1 Brief in plan `26-12-15-tailscale-onboarding-home-autorestore.md`; companion `https://hexokit.com/link` script ships out-of-repo in `sahil87/hexokit-site` | S:95 R:95 A:95 D:95 |
| 5 | Certain | Update `TailscaleAccessRow` toggle labels to `"Owner only"` / `"Tailnet ACLs"` and display state-specific explanatory copy beneath the toggle for tagged, untagged owner-only, and untagged Tailnet ACLs states | Explicitly specified verbatim in W1 Brief of plan `26-12-15-tailscale-onboarding-home-autorestore.md` | S:95 R:95 A:95 D:95 |
| 6 | Confident | Keep `"tailnet identity unavailable"` 403 responses (lookup error or empty identity) as JSON regardless of `Accept`, negotiating HTML specifically for the non-owner restriction response | Matches W1 Brief focus on non-owner/tagged-caller guidance and keeps all existing lookup-failure tests unchanged | S:65 R:85 A:75 D:70 |
| 7 | Confident | Decode and append optional peer JSON `"hint"` in `api.Server.postPeerHostAdd` on non-200 responses | Surfaces the new `WhoIsMiddleware` tagged-device remediation hint directly in `xk hosts link` CLI errors without changing HTTP status codes or breaking existing JSON error parsing | S:60 R:90 A:80 D:75 |

7 assumptions (5 certain, 2 confident, 0 tentative, 0 unresolved).
