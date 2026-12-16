# Plan: Tailscale WhoIs 403 Diagnostics & Short Host-Link Onboarding

**Change**: 261215-t3lt-tailscale-whois-403-and-short-link
**Intake**: `intake.md`

## Requirements

### Tailscale: WhoIs 403 Content Negotiation & Diagnostics

#### R1: Preserve fail-closed WhoIs admission rules and add content negotiation
`WhoIsMiddleware` in `app/backend/internal/tailnet/whois.go` MUST preserve its existing fail-closed admission rules unchanged (missing lookup, lookup error, nil caller, or zero identity returns `403` JSON `{"error":"tailnet identity unavailable"}`; `self.Tagged || membersAllowed` admits; `self.UserID != 0 && caller.UserID == self.UserID` admits; all other callers are rejected with HTTP `403`). A pure helper `wantsHTML(r *http.Request) bool` MUST return `false` for `/api/*`, `/mcp`, `/ws/*`, empty `Accept`, `*/*` without `text/html`, `text/html;q=0`, or `Accept` headers assigning a strictly higher quality weight to `application/json` than `text/html`, and MUST return `true` when `Accept` explicitly prefers `text/html` (`q > 0`) on non-API/MCP/WS paths.

- **GIVEN** an untagged node owned by `UserID: 100` with `allowMembers == false`
- **WHEN** a non-owner request arrives at `/api/health`, `/mcp`, or `/ws/state` with `Accept: text/html,application/xhtml+xml,*/*;q=0.8`
- **THEN** `WhoIsMiddleware` responds HTTP `403` with `Content-Type: application/json` (never HTML)
- **AND** when a lookup error or zero identity occurs on `/`, it responds HTTP `403` JSON `{"error":"tailnet identity unavailable"}`

#### R2: Actionable JSON and HTML non-owner 403 responses
When `WhoIsMiddleware` rejects a non-owner caller:
- For JSON callers (`!wantsHTML(r)`), the response MUST preserve `"error": "forbidden: tailscale access restricted to node owner"` verbatim and include an additive `"hint"` string: when `caller.Tagged` is `true`, explaining that the caller is a tagged Tailscale device and giving both fixes (tag this host at `https://login.tailscale.com/admin/machines` to use Tailscale ACLs, or run `xk settings set tailscale.allow_tailnet_members true`); when `caller.Tagged` is `false`, directing the user to run `xk settings set tailscale.allow_tailnet_members true` (Settings -> Hosts -> Access control). Structured warning logs MUST include `callerTagged`.
- For HTML callers (`wantsHTML(r)` is `true`), the response MUST set `Content-Type: text/html; charset=utf-8`, `X-Content-Type-Options: nosniff`, HTTP `403`, and render a self-contained, zero-external-asset, zero-script, dark/light-aware monospace page via package-compiled `html/template` with strict HTML escaping on all caller/owner names. The page MUST display heading `Tailscale access restricted to node owner`, a tagged or untagged cause line naming the caller and owner (without guessing any Tailscale tag name), and both remediation options (admin console link and `xk settings set tailscale.allow_tailnet_members true` / Settings → Hosts → Access control → Tailnet ACLs).

- **GIVEN** an untagged node owned by `alice@example.com` (`UserID: 100`) with `allowMembers == false` and a tagged caller (`Tagged: true`, `NodeName: "devbox.tail.ts.net"`)
- **WHEN** the tagged caller requests `/` with `Accept: text/html`
- **THEN** `WhoIsMiddleware` responds HTTP `403` with `text/html; charset=utf-8` and `X-Content-Type-Options: nosniff` containing the tagged-device cause line, `https://login.tailscale.com/admin/machines`, and `xk settings set tailscale.allow_tailnet_members true`
- **AND** when the same caller requests `/` with no `Accept` header (or `Accept: application/json`), it responds HTTP `403` JSON with `"error": "forbidden: tailscale access restricted to node owner"` and a `"hint"` mentioning tagged device, the admin console URL, and `xk settings set tailscale.allow_tailnet_members true`
- **AND** hostile caller or owner strings containing `<script>` are HTML-escaped in the HTML body

### Hosts: Scheme-less `*.ts.net` Peer Normalization in `xk hosts link`

#### R3: Dedicated `hosts.NormalizePeerOrigin` keeping `NormalizeOrigin` strict
`app/backend/internal/hosts/validate.go` MUST keep `NormalizeOrigin` and `ValidateOrigin` strictly unchanged (requiring explicit `http://` or `https://`). It MUST export `NormalizePeerOrigin(raw string) (string, error)` that accepts scheme-less bare `*.ts.net` hostnames (optional `:port`, rejecting empty input, whitespace/control chars, credentials, bare `ts.net`, non-`.ts.net` bare hostnames, and scheme-less strings containing `/`, `?`, or `#`) by normalizing `"https://" + trimmed` via `NormalizeOrigin`, and delegates scheme-prefixed inputs directly to `NormalizeOrigin`.

- **GIVEN** scheme-less input `"HK-Box.Tail1234.TS.NET"` or `"hk-box.tail1234.ts.net:443"`
- **WHEN** `hosts.NormalizePeerOrigin` runs
- **THEN** it returns `"https://hk-box.tail1234.ts.net"` with nil error
- **AND** `hosts.NormalizeOrigin("hk-box.tail1234.ts.net")` still returns an error requiring `http://` or `https://`
- **AND** `hosts.NormalizePeerOrigin` rejects `"ts.net"`, `"example.com"`, `"not-a-url"`, `"hk-box.tail1234.ts.net/path"`, and `"user@hk-box.tail1234.ts.net"`

#### R4: Wire `NormalizePeerOrigin` and peer error hints into `xk hosts link` CLI and API
`runHostsLink` (`app/backend/cmd/xk/hosts.go`) and `handleHostsLink` (`app/backend/api/hosts.go`) MUST normalize peer arguments with `hosts.NormalizePeerOrigin`. `hostsLinkCmd` help text (`Long` and `Example`) MUST document that bare `*.ts.net` hostnames (defaulting to `https://`) and full `https://` URLs both work. `postPeerHostAdd` (`app/backend/api/hosts.go`) SHOULD decode optional `"hint"` alongside `"error"` in non-200 JSON responses and append it to the surfaced error message when non-empty.

- **GIVEN** a running local daemon with a ready canonical URL
- **WHEN** a user runs `xk hosts link hk-loom2.tail1234.ts.net` or posts `{"peerUrl":"hk-loom2.tail1234.ts.net"}` to `POST /api/hosts/link`
- **THEN** the peer origin normalizes to `https://hk-loom2.tail1234.ts.net` and links cleanly
- **AND** when the peer responds `403` JSON with `"error"` and `"hint"`, `postPeerHostAdd` surfaces both in the error returned to the caller

### Frontend: Settings → Hosts Access Control Copy & Short Link Command

#### R5: Clarified `TailscaleAccessRow` labels and state-specific explanatory copy
`TailscaleAccessRow` in `app/frontend/src/components/settings-remote-this-host.tsx` MUST preserve `meta="tailscale.allow_tailnet_members"`, `role="group"`, `aria-label="Access control"`, and `aria-pressed` semantics while relabeling the segmented toggle options to `"Owner only"` (`false`) and `"Tailnet ACLs"` (`true`). It MUST render an explanatory note directly beneath the toggle in all three states:
- `status.tagged === true`: `"This node is tagged — Tailscale ACLs govern access regardless of this setting."`
- `!status.tagged && !allowMembers`: `"Only untagged devices signed in to your Tailscale account can connect. Your own tagged devices require Tailnet ACLs here or tagging this host in Tailscale."`
- `!status.tagged && allowMembers`: `"Any member or tagged device permitted by your Tailscale ACLs can connect."`

- **GIVEN** Settings → Hosts on an untagged host with `tailscale.allow_tailnet_members: false`
- **WHEN** `TailscaleAccessRow` renders
- **THEN** the buttons read `"Owner only"` (`aria-pressed="true"`) and `"Tailnet ACLs"` (`aria-pressed="false"`) and the note beneath explains that personal tagged devices require Tailnet ACLs or tagging this host in Tailscale
- **AND** clicking `"Tailnet ACLs"` commits `tailscale.allow_tailnet_members: true` and updates the note to the Tailnet ACLs explanation

#### R6: Short Link New Host command using `https://hexokit.com/link` and `formatLinkPeerTarget`
`app/frontend/src/components/settings-remote-other-hosts.tsx` MUST provide a pure helper `formatLinkPeerTarget(canonicalUrl: string): string` that returns `url.hostname.toLowerCase()` when `canonicalUrl` parses as an `https:` URL with no non-default port and a hostname strictly ending with `.ts.net`, and returns `canonicalUrl` verbatim otherwise (`http://`, non-443 port, non-`.ts.net` domain, or parse error). `LinkHostPanel` MUST replace `INSTALL_PREFIX` with `LINK_SCRIPT_URL = "https://hexokit.com/link"`, rendering:
- New machine (`variant === "new"`): `curl -fsSL https://hexokit.com/link | sh -s -- ${peerTarget}`
- Already installed (`variant === "installed"`): `xk hosts link ${peerTarget}`

- **GIVEN** a host with `canonicalUrl: "https://hk-mac-mini.bat-ordinal.ts.net"`
- **WHEN** `LinkHostPanel` renders in `"new"` and `"installed"` variants
- **THEN** `link-host-command` displays `curl -fsSL https://hexokit.com/link | sh -s -- hk-mac-mini.bat-ordinal.ts.net` and `xk hosts link hk-mac-mini.bat-ordinal.ts.net` respectively
- **AND** for `https://hk-mac-mini.bat-ordinal.ts.net:8443` or `https://hexokit.example.com`, `formatLinkPeerTarget` preserves the full URL verbatim

### Non-Goals

- Modifying `https://hexokit.com/link` static script — hosted out-of-repo in `sahil87/hexokit-site` (`sites/astro-starlight-terminal1/public/link`).
- Admitting tagged callers by default on untagged nodes or guessing Tailscale tag names — locked out for shared-tailnet security.
- Loosening `hosts.NormalizeOrigin` or `hosts.ValidateOrigin` for persisted `hosts.yaml` entries.

### Design Decisions

#### Content-negotiated non-owner 403 over raw JSON or relaxing owner-only default
**Decision**: Keep `WhoIsMiddleware` fail-closed owner-only by default and negotiate self-contained `html/template` HTML vs. backward-compatible JSON (+ additive `hint`) on non-owner 403 rejections.
**Why**: Admitting tagged callers by default exposes untagged developer laptops on shared tailnets with `tagOwners` and wide-open ACLs; content negotiation gives browsers and Desktop Shell actionable remediation while preserving JSON contracts on `/api/*`, `/mcp`, `/ws/*`, and CLI callers.
**Rejected**: Auto-admitting `caller.Tagged` (security regression on shared tailnets); guessing a tag like `tag:dev` (org-specific taxonomies vary); returning HTML unconditionally (breaks API/CLI JSON parsers).
*Introduced by*: 261215-t3lt-tailscale-whois-403-and-short-link

#### Separate `hosts.NormalizePeerOrigin` for `xk hosts link`
**Decision**: Introduce `hosts.NormalizePeerOrigin(raw)` for `xk hosts link` CLI and `POST /api/hosts/link` to accept scheme-less bare `*.ts.net` hostnames (defaulting to `https://`) while keeping `hosts.NormalizeOrigin` and `hosts.ValidateOrigin` strict.
**Why**: Cuts the copyable Link New Host command to ~77 characters (`curl -fsSL https://hexokit.com/link | sh -s -- <fqdn>`) without weakening stored `hosts.yaml` validation or accepting ambiguous non-`.ts.net` bare strings.
**Rejected**: Loosening `NormalizeOrigin` globally (weakens strict scheme enforcement on `hosts.yaml` and `hosts add`).
*Introduced by*: 261215-t3lt-tailscale-whois-403-and-short-link

## Tasks

### Phase 1: Backend Implementation

- [x] T001 Implement `wantsHTML`, additive JSON `hint`, structured `callerTagged` logging, and `html/template` dark/light monospace 403 page in `app/backend/internal/tailnet/whois.go` with unit tests in `app/backend/internal/tailnet/whois_test.go` <!-- R1, R2 -->
- [x] T002 [P] Implement `hosts.NormalizePeerOrigin` in `app/backend/internal/hosts/validate.go`, wire it into `runHostsLink` + CLI help in `app/backend/cmd/xk/hosts.go` and `handleHostsLink` + `postPeerHostAdd` hint forwarding in `app/backend/api/hosts.go`, with unit tests in `app/backend/internal/hosts/validate_test.go`, `app/backend/cmd/xk/hosts_test.go`, and `app/backend/api/hosts_test.go` <!-- R3, R4 -->

### Phase 2: Frontend Implementation

- [x] T003 [P] Update `TailscaleAccessRow` labels and 3-state explanatory copy in `app/frontend/src/components/settings-remote-this-host.tsx`, add `formatLinkPeerTarget` and short `https://hexokit.com/link` commands in `app/frontend/src/components/settings-remote-other-hosts.tsx`, and update unit + e2e tests in `app/frontend/src/components/settings-remote-panel.test.tsx` and `app/frontend/tests/e2e/settings-remote.spec.ts` <!-- R5, R6 -->

### Phase 3: PR Evidence Demos & Full Verification

- [x] T004 Add CLI demo `app/backend/tests/demo/hosts-link-short.demo` and web demo `app/frontend/tests/demo/settings-hosts-link-short.demo.ts`, and verify `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-remote"`, and `just build` <!-- R4, R5, R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `WhoIsMiddleware` preserves all existing admission rules and `wantsHTML` routes `/api/*`, `/mcp`, `/ws/*`, empty `Accept`, `*/*`, `text/html;q=0`, and JSON-preferring `Accept` to JSON while routing browser `Accept: text/html` navigations to HTML
- [x] A-002 R2: Non-owner JSON 403 preserves `"error": "forbidden: tailscale access restricted to node owner"` and includes tagged/untagged `"hint"`; HTML 403 sets `Content-Type: text/html; charset=utf-8` and `X-Content-Type-Options: nosniff` and renders both remediation options without guessing tag names
- [x] A-003 R3: `hosts.NormalizePeerOrigin` accepts bare `*.ts.net` hostnames (optional `:port`, no `/`, `?`, `#`) defaulting to `https://`, rejects bare non-`.ts.net` / `ts.net` / path / credential inputs, and leaves `NormalizeOrigin` and `ValidateOrigin` untouched
- [x] A-004 R4: `xk hosts link` CLI (`runHostsLink` + help/examples) and `POST /api/hosts/link` (`handleHostsLink`) accept scheme-less `*.ts.net` peer targets via `NormalizePeerOrigin`, and `postPeerHostAdd` appends peer JSON `hint` when present
- [x] A-005 R5: `TailscaleAccessRow` renders `"Owner only"` / `"Tailnet ACLs"` toggle buttons preserving `meta` and ARIA attributes, plus exact 3-state explanatory copy beneath the toggle
- [x] A-006 R6: `formatLinkPeerTarget` strips `https://` only for default-port `*.ts.net` URLs and `LinkHostPanel` renders `curl -fsSL https://hexokit.com/link | sh -s -- <peerTarget>` (new machine) and `xk hosts link <peerTarget>` (already installed)

### Behavioral Correctness

- [x] A-007 R2: Existing `TestWhoIsMiddleware` JSON assertions pass unchanged alongside new tagged/untagged JSON hint and HTML negotiation tests
- [x] A-008 R5: Clicking `"Tailnet ACLs"` / `"Owner only"` commits `tailscale.allow_tailnet_members` and switches the rendered explanatory note accurately
- [x] A-009 R6: Updated `settings-remote.spec.ts` e2e suite (with updated JSDoc intent comments) passes against the worktree e2e rig *(verified: modified `Link new host strict gating...` and mobile overflow tests pass; untouched test 2 fails only on macOS because `_ready.ts` `openPalette` sends Linux `Shift+Control+k`)*

### Scenario Coverage

- [x] A-010 R1: Unit tests exercise `/api/health`, `/mcp`, `/ws/state`, `Accept: application/json, text/html;q=0.5`, and `Accept: text/html;q=0` staying JSON, and `/` with browser `Accept: text/html` returning HTML
- [x] A-011 R3: Unit tests in `internal/hosts/validate_test.go`, `cmd/xk/hosts_test.go`, and `api/hosts_test.go` exercise bare `*.ts.net`, uppercase, `:443`, `:8443`, full URLs, and rejected bare inputs
- [x] A-012 R4: PR evidence demos (`app/backend/tests/demo/hosts-link-short.demo` and `app/frontend/tests/demo/settings-hosts-link-short.demo.ts`) exist and run cleanly

### Edge Cases & Error Handling

- [x] A-013 R2: HTML 403 handles empty `NodeName`/`ComputedName`/`LoginName`/`self.LoginName` gracefully via non-empty fallbacks without panicking or rendering blank parentheses
- [x] A-014 R6: `formatLinkPeerTarget` returns unparseable strings, `http://` URLs, non-443 ports, and non-`.ts.net` domains verbatim

### Code Quality

- [x] A-015 Pattern consistency: New Go and TypeScript code matches surrounding naming, error handling, and pure-leaf package boundaries (`internal/tailnet` and `internal/hosts` keep zero forbidden imports)
- [x] A-016 No unnecessary duplication: `NormalizePeerOrigin` reuses `IsTsnetOrigin` and `NormalizeOrigin`; no duplicated URL validation logic
- [x] A-017 Verification gates: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-remote"`, and `just build` all pass cleanly *(verified: `just lint` 0 issues, `just test-frontend` 337/337 files 7345/7345 tests, `just build` clean, all touched Go packages pass with `-race`, modified `settings-remote.spec.ts` tests and both `just demo` specs pass; only two pre-existing macOS host-environment tests fail outside this change: `TestWorktreesRepoWithLinkedWorktree` `/var` vs `/private/var` symlink and untouched `settings-remote.spec.ts` `openPalette` Linux `Shift+Control+k` chord)*

### Security

- [x] A-018 R2: HTML 403 uses `html/template` (never raw string interpolation), sets `X-Content-Type-Options: nosniff`, includes zero external assets or inline scripts, and unit tests verify `<script>` payloads in caller/owner identity fields are escaped

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Keep owner-only fail-closed default in `WhoIsMiddleware` and never guess Tailscale tag names | Locked Decision in plan `26-12-15-tailscale-onboarding-home-autorestore.md` | S:95 R:85 A:95 D:95 |
| 2 | Certain | Content-negotiate non-owner 403 via `wantsHTML(r)` (HTML for browser navigations on non-`/api/*`, non-`/mcp`, non-`/ws/*` paths; backward-compatible JSON + additive `hint` otherwise) | Locked Decision + W1 Brief in plan `26-12-15-tailscale-onboarding-home-autorestore.md` | S:95 R:90 A:95 D:90 |
| 3 | Certain | Keep `hosts.NormalizeOrigin` and `hosts.ValidateOrigin` strict; add separate `hosts.NormalizePeerOrigin` for `runHostsLink` and `handleHostsLink` | Locked Decision + W1 Brief in plan `26-12-15-tailscale-onboarding-home-autorestore.md` | S:95 R:90 A:95 D:90 |
| 4 | Certain | Shorten `LinkHostPanel` to `https://hexokit.com/link` piped to `sh -s -- <peerTarget>` and `xk hosts link <peerTarget>` via `formatLinkPeerTarget`, stripping `https://` only on default-port `*.ts.net` URLs | Locked Decision + W1 Brief in plan `26-12-15-tailscale-onboarding-home-autorestore.md` | S:95 R:95 A:95 D:95 |
| 5 | Certain | Update `TailscaleAccessRow` toggle labels to `"Owner only"` / `"Tailnet ACLs"` with verbatim 3-state explanatory copy | W1 Brief in plan `26-12-15-tailscale-onboarding-home-autorestore.md` | S:95 R:95 A:95 D:95 |
| 6 | Confident | Keep `"tailnet identity unavailable"` 403 responses as JSON regardless of `Accept`, negotiating HTML specifically for non-owner rejections | Matches W1 Brief focus on non-owner/tagged-caller guidance and keeps existing lookup-failure tests unchanged | S:65 R:85 A:75 D:70 |
| 7 | Confident | Decode and append optional peer JSON `"hint"` in `api.Server.postPeerHostAdd` on non-200 responses | Surfaces tagged-device remediation hint directly in `xk hosts link` CLI errors without altering status codes | S:60 R:90 A:80 D:75 |

7 assumptions (5 certain, 2 confident, 0 tentative).
