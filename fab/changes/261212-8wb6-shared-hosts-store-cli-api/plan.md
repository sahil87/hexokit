# Plan: Shared `hosts.yaml` Store, `xk hosts` CLI, HTTP API & `--host` Lookup (R3)

**Change**: 261212-8wb6-shared-hosts-store-cli-api
**Intake**: `intake.md`

## Requirements

### Non-Goals

- Modifying `remotes.yaml` schema v1 (`~/.config/rk/remotes.yaml`) or `rk url` (stays strictly bind-derived so `rk remote connect` and older binaries never break).
- Automatic tailnet peer discovery / scanning (explicit hosts only).
- Outbound `tsnet` dialing proxy for tailscaled-less boxes (deferred to optional follow-on R3b — distinct SSRF/pivot security boundary, cleanly pluggable into `mcpclient.Client.HTTPClient` later).
- Frontend `Settings → Remote` UI (R4) and Desktop Shell `hosts.yaml` sync (R5).

### Design Decisions

#### Leaf `internal/hosts` package with `RK_CONFIG_DIR` + `apphome.ConfigDir()` path resolution
**Decision**: Implement `internal/hosts` as a pure leaf package resolving `$HOME/.config/<resolved>/hosts.yaml` through `apphome.ConfigDir()` with the test-only `RK_CONFIG_DIR` override (mirroring `settings.Dir()`), never consulting `$XDG_CONFIG_HOME` or `os.UserConfigDir()`.
**Why**: Satisfies `shll standards config-home` (daemon, CLI, and pane agents read the exact same path regardless of shell environment) while allowing `just test-backend` and `just test-e2e` to isolate `hosts.yaml` via `RK_CONFIG_DIR` without touching real user config. Keeping `internal/hosts` free of imports on `internal/settings`, `internal/tmux`, or `api` prevents import cycles.
**Rejected**: Using `os.UserConfigDir()` or `$XDG_CONFIG_HOME` (forks config paths across daemon/CLI/panes); importing `internal/settings.Dir()` (unnecessary coupling to the settings registry).
*Introduced by*: 261212-8wb6-shared-hosts-store-cli-api

#### Sidecar file locking around atomic `hosts.yaml` mutations
**Decision**: Serialize `hosts.Update` read-modify-write cycles with `fsatomic.AcquireLock(path+".lock", 5*time.Second, 25*time.Millisecond)` around `Load` → mutate → `Save` (`fsatomic.WriteFile`, mode `0644`).
**Why**: Both `xk hosts` CLI invocations and daemon HTTP handlers (`POST /api/hosts/{add,remove}`) mutate `hosts.yaml` concurrently; locking + fresh load guarantees Constitution II (external writes win, durable before acknowledged, crash-safe atomic publish).
**Rejected**: Bare `Load` + `Save` without a lock (lost updates under concurrent CLI + UI writes).
*Introduced by*: 261212-8wb6-shared-hosts-store-cli-api

#### Deferring outbound `tsnet` dialing to R3b
**Decision**: Defer dialing `*.ts.net` peers through a local daemon's embedded `tsnet` listener (for boxes without system `tailscaled`) out of R3 into an optional follow-on R3b.
**Why**: `internal/tailnet` does not expose `tsnet.Server.Dial`, and exposing a loopback proxy seam requires strict loopback-only enforcement to prevent remote `tsnet` callers from pivoting through the daemon. `mcpclient.Client.HTTPClient` already accepts a custom transport so R3b can layer cleanly without changing `hosts.yaml`, CLI verbs, or `/api/hosts/*`.
**Rejected**: Bundling an outbound CONNECT/proxy server into R3 (inflates scope and security surface).
*Introduced by*: 261212-8wb6-shared-hosts-store-cli-api

### Host Store & Probing (`internal/hosts`)

#### R1: Shared `hosts.yaml` Store, Schema v1 & Strict Validation
`internal/hosts` SHALL manage `~/.config/hexokit/hosts.yaml` (schema `version: 1`) resolved via `RK_CONFIG_DIR` (when non-whitespace) else `apphome.ConfigDir()`. It MUST NEVER honor `$XDG_CONFIG_HOME` or `os.UserConfigDir()`. `Transport` MUST be a named closed-set type (`tailnet`, `https`, `http`, `ssh`) with `ParseTransport(string) (Transport, error)` and `ClassifyTransport(origin string) Transport`. `Load` SHALL treat a missing file as an empty v1 document, reject malformed YAML or unsupported versions without rewriting, and re-validate every entry on the read path (`ValidateName`, `ValidateOrigin` on `url` and non-empty `canonical_url`, and duplicate-name rejection). `Save` SHALL validate entries, ensure parent dir (`0o755`), and write atomically via `fsatomic.WriteFile(..., 0o644)`. `Update` SHALL serialize load-modify-save via `fsatomic.AcquireLock`.

- **GIVEN** `$XDG_CONFIG_HOME` is set to `/tmp/custom-xdg` and `RK_CONFIG_DIR` is unset
- **WHEN** `hosts.DefaultPath()` is called
- **THEN** it returns `$HOME/.config/hexokit/hosts.yaml` (ignoring `$XDG_CONFIG_HOME`)
- **AND GIVEN** a hand-edited `hosts.yaml` containing a host with credentials in `url` (`https://u:p@box.ts.net`) or a leading-hyphen name (`-bad`)
- **WHEN** `hosts.Load` reads the file
- **THEN** `Load` returns a validation error and refuses the file

#### R2: Origin Normalization, Name Derivation & Self-Dedupe
`NormalizeOrigin` SHALL accept an `http` or `https` URL, reject empty hosts, non-HTTP(S) schemes, embedded userinfo, and whitespace/control characters, lowercase scheme and host, omit default ports (`:80`/`:443`), bracket IPv6 literals, and strip path/query/fragment to produce a bare origin. `ValidateOrigin` SHALL require a persisted origin to already be normalized with empty path/query/fragment. `DeriveName(health)` SHALL prefer `instanceName`, then the first DNS label of `hostname`, sanitized to pass `ValidateName`, failing with a `--name` hint if un-derivable. `IsSelf` SHALL compare normalized target `url` and `canonicalUrl` against this host's `canonicalUrl` and local origins.

- **GIVEN** raw input `"HTTPS://HK-Loom2.tail1234.ts.net:443/api/health?x=1"`
- **WHEN** `NormalizeOrigin` runs
- **THEN** it returns `"https://hk-loom2.tail1234.ts.net"`
- **AND GIVEN** target `canonicalUrl` `"https://hk-loom1.tail1234.ts.net"` matching this host's `canonicalUrl`
- **WHEN** `IsSelf` runs
- **THEN** it returns `true`

#### R3: Bounded Health Probing & Concurrent Drift Check
`Probe` SHALL issue `GET <origin>/api/health` under a `5 s` bounded timeout (`ProbeTimeout`), cap response body reads at `64 KiB`, refuse cross-origin/arbitrary redirects, and require HTTP `200` with JSON `status == "ok"`. `CheckAll` SHALL probe targets concurrently with bounded concurrency (default `8`), preserve input order, surface `version`, and mark `Drift: true` when a reachable host reports a normalized `canonicalUrl` differing from its stored `canonical_url` (or stored `url` when `canonical_url` is empty).

- **GIVEN** two registered hosts where host A answers `200 {"status":"ok","version":"v3.25.0","canonicalUrl":"https://hk-a-new.ts.net"}` (stored `https://hk-a.ts.net`) and host B times out / refuses connection
- **WHEN** `CheckAll` runs
- **THEN** result 0 reports `Reachable: true, Version: "v3.25.0", Drift: true` and result 1 reports `Reachable: false` with a non-empty `Error`

### Health Endpoint (`api/health.go`)

#### R4: Additive `version` Field on `GET /api/health`
`GET /api/health` SHALL include `"version": s.version` in its JSON response when `s.version` is non-empty and omit the field when empty, leaving all existing fields (`status`, `hostname`, `tunnel`, `os`, `sshHost`, `sshUser`, `instanceName`, `canonicalUrl`) unchanged.

- **GIVEN** a daemon with `SetVersion("v3.25.0", ...)` wired
- **WHEN** `GET /api/health` is requested
- **THEN** the response is `200` JSON containing `"version": "v3.25.0"`
- **AND GIVEN** an unwired `Server` with empty `version`
- **WHEN** `GET /api/health` is requested
- **THEN** the `"version"` key is omitted from the JSON body

### CLI Surface (`cmd/rk/hosts.go`)

#### R5: `xk hosts` Command Family (`add`, `list`, `remove`, `check`)
`rootCmd` SHALL register `hostsCmd` (`Use: "hosts"`) with four subcommands — `add <url> [--name NAME] [--no-probe] [--json]`, `list [--json]`, `remove <name> [--json]`, and `check [name...] [--json]` — conforming to `shll standards` (`outputSink` data-vs-chatter split honoring `--quiet`, `--json` envelope via `outputSink.Envelope`/`JSONError`, `usageArgs` on children, exit `0`/`1`/`2`, complete `Long` help published by `help-dump`).
- `add`: normalizes URL, validates explicit `--name`, requires `--name` when `--no-probe` is passed (exit `2`), probes `/api/health` unless `--no-probe`, allows offline save with stderr warning when `--name` is explicit (fails exit `1` with `--name` hint when offline and `--name` omitted), refuses self, idempotently re-adds matching URL (updating newly learned `canonical_url`), rejects name collisions with different URLs, and saves atomically.
- `list`: read-only unified table/JSON of `hosts.yaml` entries (`tailnet`/`https`/`http`) followed by `remotes.yaml` SSH entries (`ssh`).
- `remove`: drops from `hosts.yaml`; when `<name>` exists only in `remotes.yaml`, exits `1` pointing to `rk remote remove <name>`; when unknown, exits `1` pointing to `rk hosts list`.
- `check`: with no args probes all `hosts.yaml` entries; with `[name...]` resolves `hosts.yaml` then `remotes.yaml` (local tunnel origin) and exits `2` on unknown names; prints table or verdict-bearing `--json` envelope and exits `1` if any checked host is unreachable (`0` when all reachable).

- **GIVEN** a reachable peer answering `/api/health` with `instanceName: "loom2"` and `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`
- **WHEN** `hexokit hosts add https://hk-loom2.tail1234.ts.net --json` runs
- **THEN** `hosts.yaml` persists the normalized entry named `loom2`, stdout carries `{"ok":true,"result":{...}}`, and exit code is `0`
- **AND GIVEN** an unreachable peer with no `--name`
- **WHEN** `hexokit hosts add https://offline.tail1234.ts.net` runs
- **THEN** it exits `1` with a hint to pass `--name`
- **AND GIVEN** an SSH entry `buildbox` in `remotes.yaml` only
- **WHEN** `hexokit hosts remove buildbox` runs
- **THEN** it exits `1` with hint `rk remote remove buildbox`

### `--host` Resolution & MCP Surface (`cmd/rk/mcp_client.go`, `internal/mcp/policy.go`)

#### R6: `--host` Lookup Order (`hosts.yaml` → `remotes.yaml` → Raw URL) & MCP `neverTools`
`resolveMCPHost` SHALL resolve non-URL `--host <name>` arguments by checking `hosts.yaml` (`hosts.File.FindByName`) first, then `remotes.yaml` (`remote.File.Find`), while continuing to accept raw `http://`/`https://` URLs verbatim (appending `/mcp` on empty/`/` path, rejecting userinfo). On an unknown name, the usage error (exit `2`) SHALL list sorted registered names across both stores (or state none are registered) with an example URL and hint `rk hosts list`. An unreachable `hosts.yaml` host SHALL hint `rk hosts check <name>`, while an unreachable `remotes.yaml` host SHALL preserve `rk remote connect <name>`. `internal/mcp`'s `neverTools` SHALL include `"hosts"` alongside `"remote"`. `docs/specs/mcp.md` SHALL document the updated lookup order and `hosts` never-tool.

- **GIVEN** `loom2` registered in `hosts.yaml` at `https://hk-loom2.tail1234.ts.net` and `buildbox` registered in `remotes.yaml` at local port `3100`
- **WHEN** `resolveMCPHost` runs with `--host loom2`
- **THEN** it resolves to `https://hk-loom2.tail1234.ts.net/mcp`
- **AND WHEN** `resolveMCPHost` runs with `--host buildbox`
- **THEN** it resolves to `http://127.0.0.1:3100/mcp`
- **AND WHEN** a host name exists in both `hosts.yaml` and `remotes.yaml`
- **THEN** `hosts.yaml` wins

### HTTP API (`api/hosts.go`)

#### R7: Uniform-Verb `/api/hosts` Endpoints
The daemon router SHALL mount four routes under Constitution IX (`GET` reads, `POST` mutations) with injectable store/HTTP seams on `Server`:
- `GET /api/hosts`: returns `200` JSON `{"self": {hostname, instanceName?, canonicalUrl?, version?, os}, "hosts": [...]}` merging `hosts.yaml` (`source: "hosts"`, `readOnly: false`) and `remotes.yaml` (`source: "remotes"`, `readOnly: true`, `transport: "ssh"`, `target`).
- `POST /api/hosts/add`: accepts `{"url", "name"?, "noProbe"?}`, validates (`400`), probes `/api/health` unless `noProbe: true` (`502` on probe failure without explicit `name`; `200` with `warning` when `name` is explicit), refuses self (`409`), refuses conflicting name collisions (`409`), handles idempotent re-add (`200`, `existing: true`), and saves durably before acknowledging (`200`).
- `POST /api/hosts/remove`: accepts `{"name"}` (`400` if invalid), removes from `hosts.yaml` (`200`), returns `409` pointing to `rk remote remove <name>` if found only in `remotes.yaml`, and `404` if unknown.
- `POST /api/hosts/check`: accepts optional `{}` / `{"name": "..."}` / `{"names": [...]}` (`400` malformed, `404` unknown name), runs `hosts.CheckAll`, and returns `200 {"results": [...]}`.

- **GIVEN** a daemon with `hosts.yaml` holding `loom2` and `remotes.yaml` holding `buildbox`
- **WHEN** `GET /api/hosts` is requested
- **THEN** `200` JSON contains `self` metadata plus both entries with `readOnly: false` for `loom2` and `readOnly: true` for `buildbox`
- **AND WHEN** `POST /api/hosts/add` is called with this daemon's own `canonicalUrl`
- **THEN** it returns `409 Conflict` and leaves `hosts.yaml` untouched

### Evidence (`app/backend/tests/demo/`)

#### R8: CLI Transcript Demo
`app/backend/tests/demo/hosts-store.demo` SHALL exercise `hosts add`, `hosts list`, `hosts check`, `--host <name>` dispatch via `hosts.yaml`, `hosts remove`, and `--json`/`--quiet` behavior in the isolated CLI demo rig.

- **GIVEN** the committed `app/backend/tests/demo/hosts-store.demo`
- **WHEN** `just demo hosts-store` runs
- **THEN** all demo commands execute cleanly in the isolated rig and produce a readable CLI transcript

## Tasks

### Phase 1: Setup & Leaf Package (`internal/hosts`)

- [x] T001 Create `app/backend/internal/hosts/store.go` and `app/backend/internal/hosts/validate.go` implementing `DefaultPath()` (`RK_CONFIG_DIR` / `apphome.ConfigDir()`), schema v1 types, closed-set `Transport` enum (`ParseTransport`, `ClassifyTransport`), `NormalizeOrigin`, `ValidateOrigin`, `ValidateName`, `DeriveName`, `IsSelf`, `Load`, `Save`, `Update` (`fsatomic.AcquireLock` + `fsatomic.WriteFile`), and `FindByName`/`FindByURL`/`Find`/`Remove`, with unit tests in `store_test.go` and `validate_test.go` <!-- R1, R2 -->
- [x] T002 Implement `/api/health` prober (`Probe`) and bounded concurrent drift/reachability checker (`CheckAll`) in `app/backend/internal/hosts/probe.go` with unit tests in `app/backend/internal/hosts/probe_test.go` <!-- R3 -->

### Phase 2: Core Implementation (API & CLI)

- [x] T003 [P] Add optional `"version"` field (from `Server.version`, omitted when empty) to `GET /api/health` in `app/backend/api/health.go` and add unit tests in `app/backend/api/health_test.go` <!-- R4 -->
- [x] T004 [P] Implement `GET /api/hosts`, `POST /api/hosts/add`, `POST /api/hosts/remove`, and `POST /api/hosts/check` in `app/backend/api/hosts.go`, wire routes and injectable seams in `app/backend/api/router.go`, and add unit tests in `app/backend/api/hosts_test.go` <!-- R7 -->
- [x] T005 [P] Implement `xk hosts` (`add`, `list`, `remove`, `check`) in `app/backend/cmd/rk/hosts.go`, register `hostsCmd` in `app/backend/cmd/rk/root.go`, and add unit tests in `app/backend/cmd/rk/hosts_test.go` <!-- R5 -->

### Phase 3: Integration & Edge Cases

- [x] T006 Update `--host` lookup precedence (`hosts.yaml` → `remotes.yaml` → raw HTTP(S) URL) and diagnostics in `app/backend/cmd/rk/mcp_client.go`, update `--host` flag help text in `app/backend/cmd/rk/root.go`, add `"hosts"` to `neverTools` in `app/backend/internal/mcp/policy.go`, and update tests in `app/backend/cmd/rk/mcp_client_test.go`, `app/backend/cmd/rk/host_dispatch_test.go`, and `app/backend/internal/mcp/policy_test.go` <!-- R6 -->
- [x] T007 [P] Update `docs/specs/mcp.md` to document `--host` resolution order (`hosts.yaml` → `remotes.yaml` → raw HTTP(S) URL) and `hosts` in never-tools <!-- R6 -->

### Phase 4: Polish & Verification

- [x] T008 Add CLI demo command list `app/backend/tests/demo/hosts-store.demo` and run `just lint`, `just test-backend`, `just test-demo`, and `just build` to verify all gates pass <!-- R8 -->

## Execution Order

- T001 blocks T002, T004, T005, and T006
- T002 blocks T004 and T005
- T003, T004, T005 can execute in parallel once T001–T002 are complete
- T006 depends on T001 and T005 (`hostsPathFn` seam)
- T008 runs last after T001–T007

## Acceptance

### Functional Completeness

- [x] A-001 R1: `internal/hosts` resolves `~/.config/hexokit/hosts.yaml` via `apphome.ConfigDir()` + `RK_CONFIG_DIR` (ignoring `$XDG_CONFIG_HOME`), enforces schema `version: 1`, closed-set `Transport` with `ParseTransport`, atomic locked writes (`fsatomic.AcquireLock` + `fsatomic.WriteFile`), and strict read/write validation
- [x] A-002 R2: `NormalizeOrigin`, `ValidateOrigin`, `DeriveName`, and `IsSelf` handle scheme/host casing, default ports, IPv6, path stripping, credential rejection, health-derived naming, and self-dedupe
- [x] A-003 R3: `Probe` (5 s bounded timeout, 64 KiB body cap, `status == "ok"`) and `CheckAll` (bounded concurrency, input order preserved, version extraction, `canonicalUrl` drift detection) pass unit tests
- [x] A-004 R4: `GET /api/health` emits `"version"` when `Server.version` is non-empty and omits it when empty
- [x] A-005 R5: `hexokit hosts add|list|remove|check` subcommands are registered on `rootCmd`, support `--json` envelopes and `--quiet` data-vs-chatter split, wrap child arg validators with `usageArgs`, and appear in `help-dump`
- [x] A-006 R6: `--host` resolves `hosts.yaml` → `remotes.yaml` → raw HTTP(S) URL, `"hosts"` is in `internal/mcp` `neverTools`, and `docs/specs/mcp.md` documents the new lookup precedence
- [x] A-007 R7: `GET /api/hosts`, `POST /api/hosts/add`, `POST /api/hosts/remove`, and `POST /api/hosts/check` are mounted on the chi router (uniform HTTP verb, Constitution IX) and pass unit tests
- [x] A-008 R8: `app/backend/tests/demo/hosts-store.demo` exists and executes cleanly via `just demo hosts-store`

### Behavioral Correctness

- [x] A-009 R6: Existing `--host <ssh-remote>` and `--host <url>` invocations continue working identically; `remotes.yaml` v1 and `rk url` are completely untouched
- [x] A-010 R5: `hosts add` allows offline registration with a stderr warning when `--name` is explicit, fails exit 1 with a `--name` hint when offline without `--name`, requires `--name` with `--no-probe` (exit 2), refuses self, and handles idempotent re-add vs name collision

### Scenario Coverage

- [x] A-011 R1: Unit test pins `hosts.DefaultPath()` against `$XDG_CONFIG_HOME` override and verifies `RK_CONFIG_DIR` isolation
- [x] A-012 R5: Unit tests cover `hosts add` (probed, offline w/ and w/o `--name`, `--no-probe`, self-dedupe, idempotent re-add, collision), `list` (merged `hosts.yaml` + `remotes.yaml`), `remove` (direct, SSH hint, unknown), and `check` (reachable, unreachable exit 1, drift, `--json` verdict envelope)
- [x] A-013 R6: Unit tests verify `--host` precedence (`hosts.yaml` wins over same-named `remotes.yaml`, falls through to `remotes.yaml`, accepts raw URLs, lists both stores on unknown host)

### Edge Cases & Error Handling

- [x] A-014 R1: Hand-edited `hosts.yaml` with invalid URL, embedded credentials, invalid host name, duplicate names, or unsupported version is rejected at `Load` without rewriting the file
- [x] A-015 R7: `POST /api/hosts/add` returns `400` on invalid input/`noProbe` without name, `502` on offline target without name, `409` on self or name collision; `POST /api/hosts/remove` returns `409` for SSH-only remote and `404` for unknown

### Code Quality

- [x] A-016 Pattern consistency: New Go code follows existing codebase conventions (`internal/remote`, `api/tailscale.go`, `cmd/rk/remote.go`, `outputSink`), passes `just lint` (including `exhaustive` on `Transport`), `just test-backend`, and `just build`
- [x] A-017 No unnecessary duplication: Reuses `internal/apphome`, `internal/fsatomic`, `internal/validate.ValidateRemoteName`, and `outputSink` rather than reimplementing them
- [x] A-018 Closed-set & comment hygiene: `Transport` enters through `ParseTransport`/`ClassifyTransport` (no raw conversions outside `internal/hosts`); comments state invariants/"why" without narration or change-ID citations

### Security

- [x] A-019 R1: `hosts.yaml` is validated on both write and read paths (Constitution I input-boundary posture), rejecting embedded URL credentials and invalid names before any value is used
- [x] A-020 R6: `"hosts"` is listed in `internal/mcp` `neverTools` so remote MCP clients cannot mutate a daemon's local host list

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `app/backend/api/hosts.go:230-257`, `app/backend/cmd/rk/hosts.go:258-285` — Idempotent upsert and rename/name-collision checks inside `hosts.Update` (plus `hosts.CheckTarget` assembly at `api/hosts.go:356-393` and `cmd/rk/hosts.go:425-462`) are duplicated between the HTTP API and CLI; extracting a `File.Upsert(entry Host, explicitName string)` helper with typed conflict errors into `internal/hosts/store.go` would keep upsert semantics in one place and trim both `handleHostsAdd` and `runHostsAdd`.
- should-fix — `app/backend/internal/hosts/validate.go:63-79` — `NormalizeOrigin` validates the parsed port integer `n` via `strconv.Atoi(port)` but compares and joins the raw `port` string instead of `strconv.Itoa(n)`, so leading-zero ports such as `:0443` or `:08080` are not stripped or canonicalized.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Store direct/tailnet hosts in `~/.config/hexokit/hosts.yaml` (`version: 1`) via `apphome.ConfigDir()` + `RK_CONFIG_DIR` test isolation, keeping `remotes.yaml` v1 and `rk url` untouched | Locked in plan Decisions table (`fab/plans/sahil/26-12-12-tsnet-remote-hosts.md`) and `shll standards config-home` | S:95 R:80 A:95 D:95 |
| 2 | Certain | Require `--name` with `--no-probe` (exit 2 / 400); allow offline `add` with explicit `--name` + warning; fail offline `add` without `--name` with actionable hint | Matches plan R3 "Settle at intake" #1 proposal and Toolkit Principle 4 | S:80 R:85 A:85 D:80 |
| 3 | Confident | Defer outbound `tsnet` dialing for tailscaled-less boxes to optional follow-on R3b | `tsnet.Server.Dial` is not wired in `internal/tailnet` and a loopback proxy seam introduces an SSRF/pivot boundary; `mcpclient.Client.HTTPClient` preserves clean future extensibility | S:70 R:85 A:80 D:70 |
| 4 | Certain | Add optional `"version"` (omitted when empty) to `GET /api/health` from `Server.version` | Supplies peer version to `hosts check` and `POST /api/hosts/check` with zero extra round-trips | S:80 R:90 A:90 D:90 |
| 5 | Certain | Serialize `hosts.yaml` mutations with `fsatomic.AcquireLock(path+".lock", ...)` around load → mutate → `fsatomic.WriteFile` | Honors Constitution II (external writes win, durable before acknowledged) across concurrent CLI + HTTP writers | S:85 R:90 A:95 D:90 |
| 6 | Certain | Add `"hosts"` to `internal/mcp` `neverTools` alongside `"remote"` | Prevents remote MCP clients from mutating a daemon's local host store | S:80 R:90 A:90 D:90 |
| 7 | Certain | `hosts check` without args probes `hosts.yaml` entries (explicit names also resolve `remotes.yaml`'s local tunnel origin); exits `1` if any checked host is unreachable while emitting full table or verdict-bearing `--json` envelope | Avoids spurious failures for disconnected SSH tunnels on bare `check` while following Toolkit Principle 4 (worst-check-wins) | S:75 R:85 A:85 D:75 |

7 assumptions (6 certain, 1 confident, 0 tentative).
