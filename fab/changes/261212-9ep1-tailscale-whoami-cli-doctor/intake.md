# Intake: `xk tailscale` & `xk whoami` CLI + `xk doctor` Row (R2)

**Change**: 261212-9ep1-tailscale-whoami-cli-doctor
**Created**: 2026-12-12

## Origin

> Execute step R2 (xk tailscale & xk whoami CLI + xk doctor row) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-12-tsnet-remote-hosts.md. Read the whole plan first (Decisions and Rules bind you), then implement only the R2 Brief.

Initiated from the multi-step plan `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` (written 2026-12-12 from a `/fab-discuss` session). This change implements **Step R2** exclusively — the CLI control surface (`xk tailscale`), canonical identity command (`xk whoami`), and diagnostic row (`xk doctor` `tailscale` row) layered on top of Step R1 (`261212-xt9x-embedded-tsnet-substrate`, already merged onto this branch). Downstream steps R3 (`hosts.yaml` / `xk hosts` / `--host`), R4 (`Settings → Remote` UI), R5 (Desktop Shell alignment), R6 (SSH bootstrap `--tailscale` handoff), and R7 (`xk whoami --qr`, deferred for mobile app) are separate fab changes and strictly out of scope here.

**Binding decisions from the plan (do not reopen):**
- Off by default (`tailscale.enabled: false`); zero breakage for existing `tailscale serve`, `RK_HOST`/`RK_PORT`, `remotes.yaml`, Desktop `hosts.json`, or `rk url`.
- `rk url` stays **strictly unchanged** (bind-derived) so `rk remote connect` (`ssh <target> rk url`) and existing scripts never break.
- Explicit hosts only — no tailnet peer auto-discovery/scanning.
- Default `tsnet` hostname is `hk-<short-hostname>` when `tailscale.hostname` is unset; user can customize to any valid DNS label and rename live.
- Default access control on `tsnet` is owner-only via `WhoIs`; `tailscale.allow_tailnet_members` is opt-in.
- Cert-gated readiness: `xk tailscale on` does not report ready or emit the ready canonical URL until the daemon reaches `tailnet.StateReady` (Let's Encrypt HTTPS certificate provisioned).
- QR code mode (`xk whoami --qr`) is deferred to Phase 3 (R7).

## Why

Step R1 embedded `tailscale.com/tsnet` in the `rk` daemon with live settings keys (`tailscale.*`), HTTP routes (`GET /api/tailscale/status`, `POST /api/tailscale/{login,logout,rename,retry}`), `/ws/state` `event: tailscale`, and `GET /api/health` `canonicalUrl`. Today, however, there is no terminal workflow to drive or inspect it:

1. **No CLI control surface**: headless servers, SSH sessions, setup scripts, and operators cannot turn built-in Tailscale on/off, supply a pre-auth key safely (without leaking it in `ps`), view the interactive login URL or Tailnet Lock signing command, rename the tailnet DNS label, or sign out.
2. **No canonical identity command**: `rk url` intentionally remains bind-derived (`http://127.0.0.1:6123`), so users and downstream tooling (Manual Mode copy/paste into Settings → Remote or `xk hosts add`, plus R6's `ssh <target> xk whoami --json`) lack a single command that returns this host's canonical HTTPS URL, MCP endpoint, display name, and transport.
3. **No doctor visibility**: `xk doctor` reports `mcp route`, `gui`, and `openai-mcp` states, but gives no diagnostic view of embedded `tsnet` or coexisting host `tailscale serve`.

Adding `xk tailscale`, `xk whoami`, and the `tailscale` doctor row completes the terminal UX for Phase 1 while adhering to the shll toolkit CLI standards (`principles`, `help-dump`, `skill`, `readme-extraction`, `pr-evidence`).

## What Changes

### 1. Root `--quiet` `-q` Shorthand (`app/backend/cmd/rk/root.go`)

Update the persistent `--quiet` flag registration on `rootCmd` from `BoolVar` to `BoolVarP(&quiet, "quiet", "q", false, ...)` so `url=$(xk whoami -q)` and `--quiet` work uniformly across all commands. Verified zero `-q` shorthand conflicts across `app/backend/cmd/rk/`. Register `tailscaleCmd` and `whoamiCmd` unconditionally on `rootCmd` (platform-stable `help-dump` contract).

### 2. `xk tailscale` Command Tree (`app/backend/cmd/rk/tailscale.go`)

New Cobra parent `tailscaleCmd` (`Use: "tailscale"`) with five unconditional children (`on`, `off`, `logout`, `status`, `rename`). Every command carries `Short`, `Long`, and `Example` blocks; flag help strings MUST NOT contain backticks (pflag renders backtick spans as metavar names). Nested children re-wrap their `Args` validators with `usageArgs(...)` in `tailscale.go`'s `init()` (because `root.go`'s loop wraps direct children only).

**HTTP transport & seams:**
- All verbs talk to the running daemon over HTTP at `resolveOrigin(ctx)` via injectable package seams (`tailscaleHTTPClient`, `tailscaleOriginFn`, `tailscalePollInterval`, `tailscaleNowFn`, `tailscaleOSHostnameFn`, `tailscaleSettingsLoadFn`) so unit tests run hermetically against `httptest.NewServer` with zero live network or daemon dependencies.
- Requests use `http.NewRequestWithContext` with bounded per-request timeouts (e.g., `10 s` for control mutations, `5 s` for status polls).
- On HTTP transport error for mutating verbs (`on`, `off`, `logout`, `rename`), return an operational error (exit 1) naming the resolved origin and remediation: `hexokit daemon unreachable at <origin> — start it with 'rk daemon start'`.
- On non-2xx HTTP responses, decode `{"error": "..."}` when present and return an operational error (exit 1) carrying that message (fallback `<METHOD> <path> returned <status>`).
- Every subcommand accepts `--json`, emitting exactly one two-space-indented standard envelope via `outputSink.Envelope` (`{"ok":true,"result":<tailnet.Status>}` on success, `{"ok":false,"error":{"code":"usage"|"operational","message":...}}` on failure; central writer in `root.go` handles early `RunE` errors).

#### 2a. `xk tailscale on`
Signature: `on [--hostname NAME] [--auth-key-file FILE] [--control-url URL] [--allow-tailnet-members] [--no-wait] [--timeout DURATION] [--json]` (`Args: cobra.NoArgs`).

1. **Client-side validation (before any HTTP request; invalid → `usageError`, exit 2):**
   - If `--hostname` is passed: validate with `tailnet.ValidateHostname(name)` (non-empty RFC 1123 single DNS label).
   - If `--control-url` is passed: validate with `tailnet.ValidateControlURL(u)`.
   - If `--timeout` ≤ 0: usage error.
   - If `--auth-key-file` is passed:
     - When value is `"-"`, read from `cmd.InOrStdin()` (bounded by a sensible cap, e.g. 64 KiB); otherwise `os.ReadFile(path)` (file read error → exit 1 operational).
     - Trim whitespace; if empty → `usageError` (exit 2, `"auth key file is empty"`).
     - **Security (Constitution I)**: auth keys MUST ONLY enter via file or stdin (never as a CLI flag value, keeping secrets out of `ps`), and MUST NEVER be printed, logged, or persisted to `config.yaml`.
2. **Apply settings (`POST <origin>/api/settings`):**
   - Always include `"tailscale.enabled": true`.
   - Include `"tailscale.hostname"`, `"tailscale.control_url"`, and `"tailscale.allow_tailnet_members"` ONLY when their respective flags were explicitly changed (`cmd.Flags().Changed(...)`), so re-running bare `xk tailscale on` is retry-safe and preserves existing settings (Toolkit Principle 6).
3. **Trigger auth-key login (when `--auth-key-file` supplied):**
   - Send `POST <origin>/api/tailscale/login` with `{"authKey": "<key>"}`.
4. **Return early if `--no-wait`:**
   - Fetch `GET <origin>/api/tailscale/status`, emit `--json` envelope or concise human status (`sink.Dataf`), exit 0.
5. **Cert-gated readiness wait loop (default, bounded by `--timeout`, default `5m`, and `cmd.Context()`):**
   - Poll `GET <origin>/api/tailscale/status` at `tailscalePollInterval` (default `500ms`).
   - Emit deduplicated state-transition messages to `sink.Notef` (stderr chatter — dropped under `--quiet`, never contaminates stdout or `--json`):
     - `tailnet.StateStarting`: `Starting embedded Tailscale...`
     - `tailnet.StateNeedsLogin`: when `st.AuthURL != ""` and changed from last printed URL, print `Sign in to Tailscale:\n  <authUrl>\nWaiting for login and HTTPS certificate...`
     - `tailnet.StateNeedsApproval`: print `Waiting for admin machine approval` plus `st.DocsURL` / `st.Hint`
     - `tailnet.StateTailnetLock`: print `Tailnet Lock signing required: <st.LockCommand>` plus `st.Hint`
     - `tailnet.StateWaitingCert`: print `Waiting for HTTPS certificate...`
     - `tailnet.StateOff`: treat as transient during startup until deadline (or if `st.Enabled == false`, fail operationally that Tailscale was turned off externally).
     - `tailnet.StateReady`:
       - If `st.HostnameSuffixed`, emit a stderr note (`sink.Notef`) stating desired vs assigned hostname.
       - Under `--json`: `return sink.Envelope(st, nil)`.
       - Human output: write `st.URL` (`https://<fqdn>`) to stdout via `sink.Dataf("%s\n", st.URL)`. Exit 0.
     - `tailnet.StateError`:
       - Build actionable error combining `st.Error`, `st.Hint`, and `st.DocsURL`.
       - Under `--json`: `return sink.Envelope(st, err)` (verdict-bearing failure carrying the `tailnet.Status` in `result` plus `error`, exit 1).
       - Human output: return `err` (exit 1).
   - On `--timeout` / context deadline: return operational error (exit 1) naming the last observed state (and `authUrl` / `lockCommand` if present); under `--json`, wrap last observed status via `sink.Envelope(lastStatus, err)`.
   - Use `//exhaustive:enforce` on `switch st.State` (no `default`) per `fab/project/code-review.md`.

#### 2b. `xk tailscale off`
Signature: `off [--json]` (`Args: cobra.NoArgs`).
- Sends `POST <origin>/api/settings` with `{"tailscale.enabled": false}` (stops `tsnet` without signing out or deleting `<state>/tsnet`), then fetches `GET <origin>/api/tailscale/status`.
- `--json`: `sink.Envelope(st, nil)`.
- Human (`sink.Dataf`): `Tailscale is off (enrollment preserved; run 'xk tailscale on' to resume).`
- Idempotent when already off (exit 0).

#### 2c. `xk tailscale logout`
Signature: `logout [--json]` (`Args: cobra.NoArgs`).
- Non-interactive (no TTY prompt; direct invocation is consent, matching plan brief and `tailscale logout`).
- Sends `POST <origin>/api/tailscale/logout` with `{}` (daemon invokes `Manager.Logout`, deletes `<state>/tsnet`, and persists `tailscale.enabled: false`).
- `--json`: `sink.Envelope(st, nil)`.
- Human (`sink.Dataf`): `Signed out of Tailscale and cleared enrolled node state.`

#### 2d. `xk tailscale status`
Signature: `status [--json]` (`Args: cobra.NoArgs`).
- Read-only; queries `GET <origin>/api/tailscale/status` (bounded `5 s` timeout).
- **Graceful degradation when daemon is unreachable (Toolkit Principle 8)**:
  - Read `settings.Load()`.
  - Build fallback `tailnet.Status` with `State: tailnet.StateOff`, `Enabled: cur.TailscaleEnabled`, `DesiredHostname` (configured or `tailnet.DefaultHostname(osHostname)`), `AllowTailnetMembers: cur.TailscaleAllowTailnetMembers`, and `Hint` (`"daemon not running — start it with 'rk daemon start'"`).
  - Emit `--json` envelope or human report and exit 0 (matching `rk gui status` and `rk telemetry status`).
- When daemon responds 200 OK:
  - `--json`: `sink.Envelope(st, nil)` (exact `tailnet.Status` wire shape).
  - Human (`sink.Dataf`, all requested report data): structured labeled lines covering `State`, `URL` (when ready), `Canonical URL` (when present and distinct from `URL`), `Hostname` (desired/assigned + suffix note when `HostnameSuffixed`), `FQDN`, `Account` (`tagged` when `Tagged`), `Tailnet`, `Access` (`tailnet members` vs `owner only`), `Host tailscale serve` (when detected), `Auth URL`, `Lock command`, `Error`, `Hint`, and `Docs` (omitting empty optional lines).

#### 2e. `xk tailscale rename <name>`
Signature: `rename <name> [--json]` (`Args: cobra.ExactArgs(1)`).
- Validates `<name>` client-side via `tailnet.ValidateHostname(name)` before any HTTP request (invalid → `usageError`, exit 2).
- Sends `POST <origin>/api/tailscale/rename` with `{"hostname": name}`.
- `--json`: `sink.Envelope(st, nil)`.
- Human (`sink.Dataf`): prints the updated hostname (and assigned hostname / suffix note / URL when ready).

### 3. `xk whoami` Command (`app/backend/cmd/rk/whoami.go`)

New top-level Cobra command `whoamiCmd` (`Use: "whoami"`, `Args: cobra.NoArgs`) registered on `rootCmd` with `--json` flag and inheriting persistent `--quiet`/`-q`.

**Closed-set transport type** (per `fab/project/code-quality.md`):
```go
type whoamiTransport string

const (
	transportTSNet          whoamiTransport = "tsnet"
	transportTailscaleServe whoamiTransport = "tailscale-serve"
	transportLocalOnly      whoamiTransport = "local-only"
)
```
With `parseWhoamiTransport(string) (whoamiTransport, error)`.

**JSON result schema** (emitted inside `outputSink.Envelope` `{"ok":true,"result":...}`):
```go
type whoamiInfo struct {
	CanonicalURL  string          `json:"canonicalUrl,omitempty"`
	MCPURL        string          `json:"mcpUrl,omitempty"`
	Name          string          `json:"name"`
	Hostname      string          `json:"hostname"`
	LocalURL      string          `json:"localUrl"`
	Transport     whoamiTransport `json:"transport"`
	DaemonRunning bool            `json:"daemonRunning"`
}
```
- `mcpUrl` is `canonicalUrl + mcp.HTTPRoutePath` (`<canonical>/mcp`) when `canonicalUrl != ""`, omitted when `local-only` (matching the plan brief `MCP endpoint (<canonical>/mcp)` without conflating loopback with off-box canonical URLs; `localUrl` is always populated from `resolveOrigin(ctx)`).
- **Resolution order** (via injectable HTTP/settings/hostname seams, bounded `3 s` client timeout):
  1. Probe `GET <origin>/api/health` and `GET <origin>/api/tailscale/status`.
  2. If daemon reachable (`DaemonRunning: true`):
     - `hostname`: `health.Hostname` (fallback `os.Hostname()`).
     - `name`: `health.InstanceName` if non-empty, else `hostname`.
     - `transport` + `canonicalUrl`:
       - `ts.State == tailnet.StateReady && ts.URL != ""` → `transportTSNet`, `ts.URL`
       - else `ts.HostTailscaleServeURL != ""` → `transportTailscaleServe`, `ts.HostTailscaleServeURL`
       - else `health.CanonicalURL != ""` → `transportTailscaleServe`, `health.CanonicalURL`
       - else → `transportLocalOnly`, `""`
  3. If daemon unreachable (`DaemonRunning: false`):
     - Degrade gracefully (exit 0): `hostname` from `os.Hostname()`, `name` from `settings.Load().InstanceName` (fallback `hostname`), `localUrl` from `resolveOrigin(ctx)`, `transport = transportLocalOnly`, `canonicalUrl = ""`.
- **Stream split & `--quiet`/`-q` (Principle 2 & Principle 9 — `--quiet` never alters exit codes):**
  - `--json`: `sink.Envelope(info, nil)` on stdout, empty stderr, exit 0.
  - Non-JSON when `info.CanonicalURL != ""`:
    - stdout (`sink.Dataf`): `<canonicalUrl>\n` (bare URL — survives `--quiet`/`-q`, so `url=$(xk whoami -q)` and `url=$(xk whoami)` both capture the exact URL cleanly).
    - stderr (`sink.Notef`): labeled summary (`MCP:       <mcpUrl>\nName:      <name>\nTransport: <transport>\n`) — dropped under `--quiet`/`-q`.
  - Non-JSON when `info.CanonicalURL == ""` (`local-only`):
    - stdout: empty (never prints a non-routable loopback URL as a canonical URL).
    - stderr (`sink.Notef`): labeled summary (`Canonical URL: (none — local-only)\nLocal URL:     <localUrl>\nName:          <name>\nTransport:     local-only\n` plus hint `run 'xk tailscale on' to enable built-in Tailscale` or `daemon not running — start it with 'rk daemon start'`) — dropped under `--quiet`/`-q`.
  - Exit code is `0` in all normal states (`tsnet`, `tailscale-serve`, `local-only`); `2` on stray positional args or unknown flags.
- **`rk url` untouched**: `app/backend/cmd/rk/url.go` is NOT modified.

### 4. `xk doctor` `tailscale` Row (`app/backend/cmd/rk/doctor.go`)

Insert a verdict-neutral (`OK: true` always) state row named `"tailscale"` in `runDoctorChecks()` immediately after `mcp route`:

- **Seam**: package var `tailscaleDoctorStatusFn = fetchTailscaleDoctorStatus` (bounded `2 s` HTTP `GET <origin>/api/tailscale/status`, decoding `tailnet.Status`), stubbed in `app/backend/cmd/rk/main_test.go`'s `TestMain` (just like `autostartStatusFn` and `eventsStatusFn`) so unrelated doctor tests never dial a live daemon.
- **Pure formatter** `tailscaleDoctorCheckFrom(enabled bool, st *tailnet.Status, err error) doctorCheck`:
  - `Name: "tailscale"`, `OK: true` unconditionally (never flips `report.OK`).
  - When `err == nil && st != nil`, use `//exhaustive:enforce` `switch st.State` (no `default`):
    - `tailnet.StateOff`: if `st.HostTailscaleServeURL != ""` → `"off (host tailscale serve active: " + st.HostTailscaleServeURL + ")"`, else `"off"`.
    - `tailnet.StateStarting`: `"starting"`.
    - `tailnet.StateNeedsLogin`: `"needs login (run 'xk tailscale on' to sign in)"`.
    - `tailnet.StateNeedsApproval`: `"needs admin approval"` (+ `st.DocsURL` in parens when non-empty).
    - `tailnet.StateTailnetLock`: if `st.LockCommand != ""` → `"tailnet lock — sign node with: " + st.LockCommand`, else `"tailnet lock"`.
    - `tailnet.StateWaitingCert`: `"waiting for HTTPS certificate"`.
    - `tailnet.StateReady`: `"ready (" + st.URL + ")"` (appending `"; host tailscale serve also active: " + st.HostTailscaleServeURL` if both are present).
    - `tailnet.StateError`: `"error: " + st.Error` (appending `"; " + st.Hint` if non-empty).
  - When `err != nil || st == nil` (daemon unreachable):
    - If `!enabled` → `"off"`.
    - If `enabled` → `"enabled — daemon not running (rk daemon start)"`.

### 5. Toolkit Standards, `help-dump`, Skill Bundle, README & CLI Demo

- **`help-dump` tests (`app/backend/cmd/rk/help_dump_test.go`)**: pin `tailscale` (exact 5 children: `on`, `off`, `logout`, `status`, `rename`, with key flags like `--auth-key-file`, `--json`) and `whoami` (with `--json`) in the captured tree, plus `-q, --quiet` on root.
- **Skill bundle (`docs/site/skill.md` + `scripts/sync-skill.sh` → `app/backend/cmd/rk/skill/skill.md`)**: add concise capability entries (≤3 lines total, keeping `docs/site/skill.md` well under its 150-line budget) documenting `xk whoami [--json]` (contrasting with `xk url`) and `xk tailscale status|on|off|logout|rename [--json]` (noting read-only `whoami`/`status` are safe for agents while toggling Tailscale is the user's decision). Run `scripts/sync-skill.sh` so embedded and canonical files stay byte-identical and `TestSkillTopics*` / `TestSkillTopicCommandsResolve` pass.
- **README (`README.md`)**: add `xk tailscale` and `xk whoami` rows to the `## Command reference` table (per `shll standards readme-extraction`).
- **CLI demo (`app/backend/tests/demo/tailscale-cli.demo`)**: Before/After CLI transcript via `just demo tailscale-cli --before` covering `--help` trees, `xk tailscale status` (human + `--json`), `xk whoami` (human, `-q`, `--json`), `xk url` (unchanged), `xk doctor` (`tailscale` row), invalid hostname exit 2 (`xk tailscale rename Bad.Host`), and daemon-unreachable operational hint (`xk tailscale off`).

## Affected Memory

- `run-kit/tailscale`: (modify) Document the `xk tailscale` subcommand tree, `xk whoami` command and transport/quiet contract, and the verdict-neutral `xk doctor` `tailscale` row alongside R1's substrate
- `run-kit/architecture/cli`: (modify) Add `tailscale` and `whoami` subcommand rows, note the `-q` shorthand on root `--quiet`, and document the `tailscale` row under `doctor`
- `run-kit/toolkit-standards`: (modify) Record the `help-dump`, Principle 2/4/6/8/9, `readme-extraction`, and `skill` bundle conformance posture for `tailscale` and `whoami`

## Impact

- **New files**:
  - `app/backend/cmd/rk/tailscale.go`
  - `app/backend/cmd/rk/tailscale_test.go`
  - `app/backend/cmd/rk/whoami.go`
  - `app/backend/cmd/rk/whoami_test.go`
  - `app/backend/tests/demo/tailscale-cli.demo`
- **Modified files**:
  - `app/backend/cmd/rk/root.go` (`-q` shorthand on `--quiet`, register `tailscaleCmd` & `whoamiCmd`)
  - `app/backend/cmd/rk/doctor.go` (`tailscale` row after `mcp route` + `tailscaleDoctorStatusFn` seam + pure `tailscaleDoctorCheckFrom`)
  - `app/backend/cmd/rk/doctor_test.go` (table tests for all `tailnet.State` values, host serve coexistence, daemon-down disabled/enabled, placement after `mcp route`, and verdict neutrality)
  - `app/backend/cmd/rk/main_test.go` (stub `tailscaleDoctorStatusFn` in `TestMain`)
  - `app/backend/cmd/rk/help_dump_test.go` (pin `tailscale` 5-child subtree and `whoami` node)
  - `docs/site/skill.md` and synced `app/backend/cmd/rk/skill/skill.md`
  - `README.md` (`## Command reference` rows)
- **Untouched by contract**:
  - `app/backend/cmd/rk/url.go` (`rk url` stays strictly bind-derived)
  - `app/backend/internal/tailnet/` (R1 substrate consumed as-is)
  - `app/frontend/` and `app/desktop/` (no UI/shell changes — R4/R5)
- **Verification**: `just lint`, `just test-backend`, `just test-demo`, `just build`, and `just demo tailscale-cli --before` for PR evidence.

## Open Questions

None — all design decisions are settled by the binding plan (`fab/plans/sahil/26-12-12-tsnet-remote-hosts.md`), R1's shipped HTTP API and `tailnet.Status` contract, and the toolkit CLI standards.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `xk tailscale` verbs talk to the running daemon over HTTP at `resolveOrigin(ctx)` (`POST /api/settings`, `GET /api/tailscale/status`, `POST /api/tailscale/{login,logout,rename}`), failing operationally with a `'rk daemon start'` hint when stopped | Settled by plan R2 Settle-at-intake #2 ("Proposed: HTTP to the running daemon") and R1's shipped live-reconciled HTTP endpoints | S:90 R:85 A:95 D:90 |
| 2 | Certain | `xk whoami` writes only the bare canonical URL to stdout (`Dataf`) and labeled metadata (`MCP`, `Name`, `Transport`) to stderr (`Notef`), with `-q` added as shorthand to root `--quiet` so `url=$(xk whoami -q)` works without changing exit codes | Settled by plan R2 Settle-at-intake #1 ("Proposed: yes"), Toolkit Principles 2 & 9 (`outputSink` data-vs-chatter, `--quiet` never changes exit codes), and verified zero `-q` flag conflicts in `cmd/rk/` | S:90 R:85 A:90 D:85 |
| 3 | Certain | Read-only inspection commands (`xk tailscale status`, `xk whoami`, `xk doctor` `tailscale` row) degrade gracefully when the daemon is unreachable (exit 0 / verdict-neutral `OK: true`), while mutating verbs (`on`, `off`, `logout`, `rename`) fail fast with exit 1 | Matches Toolkit Principle 8 (Graceful degradation), sibling commands (`rk gui status`, `rk telemetry status`, `rk doctor` `openai-mcp`/`mcp route`), and R6's `ssh <target> xk whoami --json` probe | S:75 R:85 A:90 D:80 |
| 4 | Certain | All `--json` outputs on `xk tailscale *` and `xk whoami` use the shared `outputSink.Envelope` (`{"ok":true,"result":...}`), wrapping `tailnet.Status` directly for `tailscale` verbs and `whoamiInfo` for `whoami` | Matches every modern `rk` CLI verb in `cmd/rk/output.go` and `docs/specs/mcp.md` § Envelope, keeping one canonical JSON schema between HTTP API and CLI | S:85 R:90 A:95 D:95 |
| 5 | Confident | `xk tailscale on` polls `GET /api/tailscale/status` (500ms default, bounded by `--timeout` default `5m`, opt-out `--no-wait`), streams deduplicated state transitions (`authUrl`, `lockCommand`, `waiting_cert`) to stderr, and `xk tailscale logout` runs non-interactively without a TTY prompt | Matches plan R2 brief (`on` waits for login + HTTPS cert; `logout [--json]` has no `--yes` flag), Toolkit Principle 1 (non-interactive by default), and `tailscale logout` | S:75 R:80 A:80 D:75 |
| 6 | Certain | `xk tailscale on` only includes `--hostname`, `--control-url`, and `--allow-tailnet-members` in the `POST /api/settings` patch when explicitly passed via `cmd.Flags().Changed`, preserving existing config on bare `xk tailscale on` | Matches Toolkit Principle 6 (Stateless, therefore retry-safe) and `POST /api/settings` partial-merge semantics | S:80 R:90 A:90 D:90 |
| 7 | Certain | Document `xk whoami` and `xk tailscale` via 2–3 concise lines in `docs/site/skill.md` (no new topic page) plus `README.md` command-reference rows, synced via `scripts/sync-skill.sh` | `docs/site/skill.md` is 123 lines (≤150-line budget), avoids topic sprawl per `shll standards skill`, and keeps `readme-extraction` closed over the command tree | S:80 R:90 A:90 D:85 |

7 assumptions (6 certain, 1 confident, 0 tentative, 0 unresolved).
