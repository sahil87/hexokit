# Plan: `xk tailscale` & `xk whoami` CLI + `xk doctor` Row (R2)

**Change**: 261212-9ep1-tailscale-whoami-cli-doctor
**Intake**: `intake.md`

## Requirements

### CLI: Root Wiring & Quiet Shorthand

#### R1: Register `tailscale`, `whoami`, and `-q` shorthand unconditionally
`rootCmd` in `app/backend/cmd/rk/root.go` MUST register `tailscaleCmd` and `whoamiCmd` unconditionally (never platform-gated or hidden) so `help-dump` publishes a platform-stable command tree. The root persistent `--quiet` flag MUST also accept the `-q` shorthand via `BoolVarP` so `xk whoami -q` and `--quiet` work identically across all subcommands without altering exit codes. `app/backend/cmd/rk/main_test.go` MUST stub `tailscaleDoctorStatusFn` in `TestMain` so unrelated doctor tests never dial a live daemon.

- **GIVEN** a freshly built `hexokit` binary invoked as `xk` or `rk`
- **WHEN** `xk whoami -q` or `xk help-dump` runs on any platform
- **THEN** `-q` parses as the `--quiet` shorthand with zero shorthand collisions across `rootCmd`'s tree
- **AND** `help-dump` includes `tailscale` (with all five children) and `whoami`

### CLI: `xk tailscale` Command Tree

#### R2: `xk tailscale` lifecycle and inspection verbs
`app/backend/cmd/rk/tailscale.go` MUST expose the `tailscale` parent command with five subcommands — `on`, `off`, `logout`, `status`, and `rename` — each supporting `--json` via `outputSink.Envelope` (`{"ok":true,"result":<tailnet.Status>}` on success, `{"ok":false,"error":...}` on failure) and wrapping its `Args` validator with `usageArgs` in `init()`. Every command MUST carry `Short`, `Long`, and `Example` text with no backticks in flag help strings.

- **HTTP transport**: All verbs talk to the running daemon over `resolveOrigin(ctx)` using `http.NewRequestWithContext` with bounded timeouts via injectable test seams. Mutating verbs (`on`, `off`, `logout`, `rename`) MUST exit `1` on transport error with an actionable hint naming `'rk daemon start'`.
- **`on [--hostname NAME] [--auth-key-file FILE] [--control-url URL] [--allow-tailnet-members] [--no-wait] [--timeout DURATION] [--json]`**:
  - MUST validate `--hostname` (`tailnet.ValidateHostname`), `--control-url` (`tailnet.ValidateControlURL`), and positive `--timeout` client-side (exit `2` on invalid input) before any HTTP call.
  - `--auth-key-file` MUST read from the named file or stdin (`"-"`, capped at 64 KiB), trim whitespace, reject an empty key with exit `2`, never expose an auth-key value flag (Constitution I), and never log or persist the key to `config.yaml`.
  - MUST send `POST /api/settings` with `"tailscale.enabled": true` plus optional keys (`tailscale.hostname`, `tailscale.control_url`, `tailscale.allow_tailnet_members`) ONLY when their flags were explicitly passed (`cmd.Flags().Changed`), preserving existing settings on bare `xk tailscale on`.
  - When `--auth-key-file` was supplied, MUST invoke `POST /api/tailscale/login` with `{"authKey": key}`.
  - Unless `--no-wait` is set, MUST poll `GET /api/tailscale/status` bounded by `--timeout` (default `5m`) using an `//exhaustive:enforce` `switch st.State`, printing deduplicated state transitions (`authUrl`, `lockCommand`, approval URL/hint, `waiting_cert`) to stderr (`sink.Notef`) and emitting `st.URL` on stdout (`sink.Dataf`) or the `--json` envelope ONLY once `tailnet.StateReady` is reached (cert-gated readiness). `StateError` and deadline expiry MUST exit `1` with actionable error details (and include the status in `result` under `--json`).
- **`off [--json]`**: MUST send `POST /api/settings` with `{"tailscale.enabled": false}` (stopping `tsnet` without signing out or deleting `<state>/tsnet`), then fetch `GET /api/tailscale/status`, exiting `0` idempotently.
- **`logout [--json]`**: MUST send `POST /api/tailscale/logout` non-interactively (no TTY prompt) and emit confirmation (`sink.Dataf`) or the `--json` envelope.
- **`status [--json]`**: MUST query `GET /api/tailscale/status` and print structured labeled fields (`sink.Dataf`) or the `--json` envelope. When the daemon is unreachable, MUST degrade gracefully (exit `0`) by reading `settings.Load()` and emitting a fallback `tailnet.Status` with a `'rk daemon start'` hint.
- **`rename <name> [--json]`**: MUST accept `cobra.ExactArgs(1)` (wrapped with `usageArgs`), validate `<name>` via `tailnet.ValidateHostname` (exit `2` if invalid), and send `POST /api/tailscale/rename` with `{"hostname": name}`.

- **GIVEN** a running daemon where `tsnet` transitions `starting` → `needs_login` (`authUrl`) → `waiting_cert` → `ready` (`https://hk-loom2.tail1234.ts.net`)
- **WHEN** `xk tailscale on --hostname hk-loom2` runs
- **THEN** the `POST /api/settings` patch sets `tailscale.enabled: true` and `tailscale.hostname: "hk-loom2"`
- **AND** the login URL and cert wait progress stream to stderr (suppressed under `--quiet`)
- **AND** stdout prints `https://hk-loom2.tail1234.ts.net\n` ONLY after `StateReady` is observed, exiting `0`

- **GIVEN** an invalid DNS label `"Bad.Host"`
- **WHEN** `xk tailscale rename Bad.Host` or `xk tailscale on --hostname Bad.Host` runs
- **THEN** the command fails client-side with exit code `2` before making any HTTP request

- **GIVEN** an auth key piped on stdin
- **WHEN** `printf 'tskey-auth-secret\n' | xk tailscale on --auth-key-file - --no-wait` runs
- **THEN** the command sends `POST /api/tailscale/login` with `{"authKey":"tskey-auth-secret"}` and never echoes the key to stdout or stderr

- **GIVEN** no running daemon
- **WHEN** `xk tailscale off` runs
- **THEN** it exits `1` with an error naming the origin and `'rk daemon start'`
- **AND** when `xk tailscale status` runs with no running daemon, it degrades cleanly with exit `0` and reports the local config state plus the `'rk daemon start'` hint

### CLI: `xk whoami` Canonical Identity

#### R3: `xk whoami` canonical URL, transport, and `--quiet` / `-q` split
`app/backend/cmd/rk/whoami.go` MUST expose `whoamiCmd` (`Args: cobra.NoArgs`, `--json` flag) reporting this host's canonical URL, MCP endpoint (`<canonical>/mcp` when canonical URL exists), display name (`instanceName` → `hostname`), hostname, local bind URL (`resolveOrigin(ctx)`), `daemonRunning`, and closed-set `whoamiTransport` (`tsnet` | `tailscale-serve` | `local-only` with `parseWhoamiTransport`).

- Resolution probes `GET /api/health` and `GET /api/tailscale/status` under a bounded `3 s` timeout via injectable test seams:
  - `tsnet` `StateReady` with non-empty `URL` → `transport: "tsnet"`, `canonicalUrl: ts.URL`.
  - Else non-empty `HostTailscaleServeURL` → `transport: "tailscale-serve"`, `canonicalUrl: ts.HostTailscaleServeURL`.
  - Else non-empty `health.CanonicalURL` → `transport: "tailscale-serve"`, `canonicalUrl: health.CanonicalURL`.
  - Else (including daemon unreachable) → `transport: "local-only"`, `canonicalUrl: ""`.
- Output contract (Principles 2 & 9):
  - `--json`: emits `outputSink.Envelope(info, nil)` on stdout, empty stderr, exit `0`.
  - Non-JSON with `canonicalUrl != ""`: writes `<canonicalUrl>\n` to stdout (`sink.Dataf`) and labeled `MCP`, `Name`, `Transport` lines to stderr (`sink.Notef`, dropped by `--quiet`/`-q`), exit `0`.
  - Non-JSON with `local-only` (`canonicalUrl == ""`): writes nothing to stdout and labeled `local-only` details + hint to stderr (`sink.Notef`), exit `0`.
- `app/backend/cmd/rk/url.go` (`rk url`) MUST remain completely unmodified (strictly bind-derived).

- **GIVEN** a running daemon with `tsnet` ready at `https://hk-loom2.tail1234.ts.net` and `instanceName: "Loom 2"`
- **WHEN** `xk whoami -q` runs
- **THEN** stdout is exactly `https://hk-loom2.tail1234.ts.net\n`, stderr is empty, and exit code is `0`
- **AND** `xk whoami --json` prints `{"ok":true,"result":{"canonicalUrl":"https://hk-loom2.tail1234.ts.net","mcpUrl":"https://hk-loom2.tail1234.ts.net/mcp","name":"Loom 2","hostname":...,"localUrl":...,"transport":"tsnet","daemonRunning":true}}`

- **GIVEN** a local-only host (or stopped daemon)
- **WHEN** `xk whoami` or `xk whoami --json` runs
- **THEN** exit code is `0`, `transport` is `"local-only"`, `canonicalUrl` is omitted from JSON and not printed to stdout, and `rk url` still prints the local bind origin

### Diagnostics: `xk doctor` `tailscale` Row

#### R4: Verdict-neutral `tailscale` row after `mcp route`
`app/backend/cmd/rk/doctor.go` MUST append a verdict-neutral (`OK: true` always) check named `"tailscale"` in `runDoctorChecks()` immediately after `mcp route`. The check MUST read via an injectable seam `tailscaleDoctorStatusFn` (bounded `2 s` HTTP `GET <origin>/api/tailscale/status`) and format through a pure `tailscaleDoctorCheckFrom(enabled bool, st *tailnet.Status, err error) doctorCheck` using an `//exhaustive:enforce` `switch st.State` covering all 8 `tailnet.State` values (`off` with optional host `tailscale serve` note, `starting`, `needs_login`, `needs_approval`, `tailnet_lock` with `lockCommand`, `waiting_cert`, `ready` with URL and optional coexistence note, `error` with message/hint) plus daemon-unreachable disabled (`"off"`) and enabled (`"enabled — daemon not running (rk daemon start)"`) branches.

- **GIVEN** `runDoctorChecks()` executes with any `tailnet.State` or a daemon dial error
- **WHEN** the doctor report is assembled
- **THEN** the `"tailscale"` row appears immediately after `"mcp route"`, always has `OK: true` (never flipping `report.OK`), and carries the state-specific diagnostic note

### Toolkit Standards, Documentation & PR Evidence

#### R5: `help-dump`, skill bundle, README, and CLI demo transcript
The change MUST conform to `shll standards` (`principles`, `help-dump`, `skill`, `readme-extraction`, `pr-evidence`):
- `app/backend/cmd/rk/help_dump_test.go` MUST pin the `tailscale` 5-child subtree (`on`, `off`, `logout`, `status`, `rename`) and `whoami` node (plus `--json` / `--auth-key-file` flags).
- `docs/site/skill.md` MUST add concise capability entries (≤3 lines) for `xk whoami` and `xk tailscale` while staying ≤150 lines, and `scripts/sync-skill.sh` MUST sync `app/backend/cmd/rk/skill/skill.md` so all skill conformance tests pass.
- `README.md` MUST add `xk tailscale` and `xk whoami` rows to `## Command reference`.
- `app/backend/tests/demo/tailscale-cli.demo` MUST exercise the new CLI surface (`--help`, `tailscale status`, `whoami`, `whoami -q`, `whoami --json`, `url`, `doctor`, invalid hostname exit 2, daemon-down operational hint) for `just demo tailscale-cli --before`.

- **GIVEN** the updated CLI, docs, and demo file
- **WHEN** `just lint`, `just test-backend`, `just test-demo`, and `just build` run
- **THEN** every test and linter passes, including `TestSkillTopicsMatchCanonical`, `TestSkillTopicsWithinLineBudget`, `TestSkillTopicCommandsResolve`, and `help_dump_test.go`

### Non-Goals

- `hosts.yaml`, `xk hosts`, or `--host` resolution changes (Step R3).
- `Settings → Remote` frontend tab or palette actions (Step R4).
- Desktop Shell `hosts.yaml` / `runkitShell` changes (Step R5).
- `rk remote connect --tailscale` SSH bootstrap handoff (Step R6).
- `xk whoami --qr` QR code output (Step R7, deferred for mobile app).
- Modifying `rk url` (`app/backend/cmd/rk/url.go`).

### Design Decisions

#### HTTP-to-daemon control for `xk tailscale` with read-only offline fallback
**Decision**: Mutating `xk tailscale` verbs (`on`, `off`, `logout`, `rename`) talk exclusively to the running daemon over HTTP at `resolveOrigin(ctx)` (`POST /api/settings`, `POST /api/tailscale/*`) and fail operationally naming `'rk daemon start'` when unreachable; read-only inspection (`xk tailscale status`, `xk whoami`, `xk doctor` `tailscale` row) degrades cleanly to local config/state when the daemon is stopped.
**Why**: `tsnet` runs in-process inside the daemon, so live enrollment, auth URLs, ACME cert readiness, and `WhoIs` listeners only exist while the daemon is up; meanwhile read-only checks follow Toolkit Principle 8 and match `rk gui status` / `rk telemetry status`.
**Rejected**: Mutating `config.yaml` directly from `xk tailscale on|off` when the daemon is stopped (splits write semantics between live HTTP and offline file writes and cannot surface login URLs or cert readiness).
*Introduced by*: 261212-9ep1-tailscale-whoami-cli-doctor

#### `xk whoami` stdout-data / stderr-metadata split with `-q` root shorthand
**Decision**: `xk whoami` prints only the bare canonical URL to stdout (`Dataf`) and labeled metadata (`MCP`, `Name`, `Transport`, plus `local-only` hint) to stderr (`Notef`), and root's persistent `--quiet` gains `-q` via `BoolVarP`.
**Why**: Both `url=$(xk whoami -q)` and `url=$(xk whoami)` cleanly capture the canonical URL without parsing prose, `--quiet` suppresses metadata without ever changing exit codes (Toolkit Principle 9), and `-q` has zero conflicts across `cmd/rk/`.
**Rejected**: Printing labeled multi-line output on stdout and switching format under `--quiet` (violates Principle 2's stdout-is-data rule and breaks command substitution without `-q`).
*Introduced by*: 261212-9ep1-tailscale-whoami-cli-doctor

## Tasks

### Phase 1: Setup

- [x] T001 Add `-q` shorthand to persistent `--quiet` and register `tailscaleCmd` and `whoamiCmd` in `app/backend/cmd/rk/root.go`; stub `tailscaleDoctorStatusFn` in `app/backend/cmd/rk/main_test.go` <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Implement `xk tailscale` (`on`, `off`, `logout`, `status`, `rename`) with HTTP seams, validation, auth-key file/stdin handling, cert-gated wait loop, `--json` envelope, and unit tests in `app/backend/cmd/rk/tailscale.go` and `app/backend/cmd/rk/tailscale_test.go` <!-- R2 -->
- [x] T003 [P] Implement `xk whoami` with closed-set `whoamiTransport`, daemon `/api/health` + `/api/tailscale/status` resolution, offline fallback, stdout/stderr `--quiet`/`-q` split, `--json` envelope, and unit tests in `app/backend/cmd/rk/whoami.go` and `app/backend/cmd/rk/whoami_test.go` <!-- R3 -->
- [x] T004 [P] Add the verdict-neutral `tailscale` doctor row immediately after `mcp route` in `app/backend/cmd/rk/doctor.go` (`tailscaleDoctorStatusFn`, pure `tailscaleDoctorCheckFrom` with `//exhaustive:enforce`) and unit tests in `app/backend/cmd/rk/doctor_test.go` <!-- R4 -->

### Phase 3: Integration, Standards & Verification

- [x] T005 Update `app/backend/cmd/rk/help_dump_test.go`, `docs/site/skill.md` + `scripts/sync-skill.sh` (`app/backend/cmd/rk/skill/skill.md`), `README.md`, and add `app/backend/tests/demo/tailscale-cli.demo`; verify with `just lint`, `just test-backend`, `just test-demo`, and `just build` <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `rootCmd` registers `tailscaleCmd` and `whoamiCmd` unconditionally and accepts `-q`/`--quiet` as a persistent shorthand with zero collisions; `main_test.go` stubs `tailscaleDoctorStatusFn`
- [x] A-002 R2: `xk tailscale` exposes `on`, `off`, `logout`, `status`, and `rename` with all specified flags, `--json` `outputSink.Envelope` support, `usageArgs`-wrapped arg validators, and HTTP seams
- [x] A-003 R3: `xk whoami` exposes `--json` and `-q`/`--quiet`, resolves `tsnet` → `tailscale-serve` → `local-only` via closed-set `whoamiTransport`, and leaves `app/backend/cmd/rk/url.go` untouched
- [x] A-004 R4: `xk doctor` includes a verdict-neutral (`OK: true`) `"tailscale"` row immediately after `"mcp route"` covering all 8 `tailnet.State` values plus daemon-unreachable disabled/enabled states
- [x] A-005 R5: `help_dump_test.go`, `docs/site/skill.md` (≤150 lines, synced to `app/backend/cmd/rk/skill/skill.md`), `README.md`, and `app/backend/tests/demo/tailscale-cli.demo` are updated and verified

### Behavioral Correctness

- [x] A-006 R2: `xk tailscale on` sends optional settings keys ONLY when their flags were explicitly passed, waits until `tailnet.StateReady` before printing the URL (unless `--no-wait`), and reports `StateError`/timeout with exit `1`
- [x] A-007 R3: `xk whoami -q` prints only the bare canonical URL on stdout with empty stderr and exit `0` when ready, and prints empty stdout with exit `0` when `local-only` (`--quiet` never changes exit codes)

### Scenario Coverage

- [x] A-008 R2: Unit tests in `tailscale_test.go` exercise `on` state progression (`starting` → `needs_login` → `waiting_cert` → `ready`), `--auth-key-file` (file and stdin `-`), `--no-wait`, `StateError`, timeout, `off`, `logout`, `status` (online + offline), and `rename`
- [x] A-009 R3: Unit tests in `whoami_test.go` exercise `tsnet`, `tailscale-serve`, `local-only`, daemon-unreachable fallback, `-q`/`--quiet`, and `--json` envelope output
- [x] A-010 R4: Unit tests in `doctor_test.go` exercise all 8 `tailnet.State` values, host `tailscale serve` coexistence, daemon-down disabled/enabled, placement right after `mcp route`, and verdict neutrality (`OK: true`)

### Edge Cases & Error Handling

- [x] A-011 R2: Invalid hostnames, invalid control URLs, non-positive `--timeout`, empty auth-key files, and bad arg counts exit `2` client-side before any HTTP request; daemon transport failures on mutating verbs exit `1` naming `'rk daemon start'`

### Code Quality

- [x] A-012 Pattern consistency: New Go code follows `cmd/rk/` conventions (seam vars, `newSink`, `usageArgs`, no backticks in flag help text, focused helpers) and passes `just lint` (`golangci-lint`, including `exhaustive`)
- [x] A-013 Closed-set enum discipline: `whoamiTransport` is a named type with constants and `parseWhoamiTransport`, and every `switch` over `tailnet.State` carries `//exhaustive:enforce` with no `default`
- [x] A-014 No unnecessary duplication: Reuses `tailnet.ValidateHostname`, `tailnet.ValidateControlURL`, `tailnet.DefaultHostname`, `resolveOrigin`, `newSink`, `usageArgs`, and `mcp.HTTPRoutePath`
- [x] A-015 Verification gates pass: `just lint`, `just test-backend`, `just test-demo`, and `just build` succeed cleanly

### Security

- [x] A-016 R2: Auth keys enter ONLY via `--auth-key-file <path|->` (never a CLI value flag), stdin reads are size-bounded, and auth keys are never echoed to stdout/stderr, logged, or persisted to `config.yaml`; all HTTP requests carry context timeouts

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/cmd/rk/code.go:263` (`codeContext`), `app/backend/cmd/rk/tab_web.go:213` (`tabContext`), `app/backend/cmd/rk/operator_track.go:437` (`operatorTrackContext`) — identical nil-safe `cmd.Context()` fallback helpers in `package main` that can be consolidated onto a single shared `cmdContext` helper (`app/backend/cmd/rk/tailscale.go:628`).

## Deferred Findings

- should-fix — `app/backend/cmd/rk/tailscale.go:628-633` — `reuse-existing-utility`: `cmdContext` duplicates existing package-local `cmd.Context()` fallback helpers (`codeContext` in `code.go:263`, `tabContext` in `tab_web.go:213`, `operatorTrackContext` in `operator_track.go:437`); reuse one shared helper instead of adding a fourth copy.
- should-fix — `app/backend/cmd/rk/tailscale.go:383-390` — `waitForTailscaleReady` prints `st.DocsURL` for `tailnet.StateNeedsApproval` but omits `st.Hint` (which `internal/tailnet/manager.go:852` populates alongside `DocsURL`); including `st.Hint` gives operators the full approval remediation text during wait.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `xk tailscale` mutating verbs use HTTP (`POST /api/settings`, `POST /api/tailscale/*`) and read-only commands (`tailscale status`, `whoami`, `doctor`) degrade gracefully when daemon is stopped | Inherited from intake #1 and #3; matches R1 HTTP routes and Toolkit Principle 8 | S:90 R:85 A:95 D:90 |
| 2 | Certain | `xk whoami` writes bare canonical URL to stdout (`Dataf`) and metadata to stderr (`Notef`), with `-q` shorthand added to root `--quiet` | Inherited from intake #2; preserves `--quiet` exit-code invariance and clean command substitution | S:90 R:85 A:90 D:85 |
| 3 | Confident | `xk tailscale on` polls `GET /api/tailscale/status` every `500ms` (seam-injectable) up to `--timeout` (default `5m`), with `--no-wait` opt-out; `logout` runs non-interactively | Inherited from intake #5; balances responsiveness and non-interactive scriptability (Principle 1) | S:75 R:80 A:80 D:75 |
| 4 | Certain | `--auth-key-file -` reads stdin capped at 64 KiB and trims surrounding whitespace before sending `POST /api/tailscale/login` | Standard bounded-read security practice for a single Tailscale auth key token (Constitution I) | S:80 R:95 A:95 D:95 |

4 assumptions (3 certain, 1 confident, 0 tentative).
