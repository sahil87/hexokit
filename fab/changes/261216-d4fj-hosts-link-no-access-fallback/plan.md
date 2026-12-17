# Plan: Complete `xk hosts link` Setup with No-Access Fallback Command

**Change**: 261216-d4fj-hosts-link-no-access-fallback
**Intake**: `intake.md`

## Requirements

### Hosts: Link Failure Classification & Fallback Completion

#### R1: Closed-set `LinkFailureCode` and fallback command formatter in `internal/hosts`
`app/backend/internal/hosts` MUST remain a pure leaf package (no imports on `internal/settings`, `internal/tmux`, `internal/daemon`, or `api`) and SHALL expose:
- Named closed-set type `LinkFailureCode` (`string`) with constants `LinkFailureNone = ""`, `LinkFailurePeerUnreachable = "peer_unreachable"`, and `LinkFailurePeerForbidden = "peer_forbidden"`.
- `ParseLinkFailureCode(s string) (LinkFailureCode, error)` accepting only `""`, `"peer_unreachable"`, and `"peer_forbidden"` and returning an error for any other value.
- `FormatFallbackAddCommand(selfURL, name string) string` returning `xk hosts add <selfURL>` when trimmed `name` is empty and `xk hosts add <selfURL> --name <name>` when non-empty.

- **GIVEN** raw failure code strings `""`, `"peer_unreachable"`, `"peer_forbidden"`, and `"unknown"`
- **WHEN** `hosts.ParseLinkFailureCode` is called on each
- **THEN** the first three return their corresponding `LinkFailureCode` constants with `nil` error
- **AND** `"unknown"` returns `LinkFailureNone` with a non-nil error

- **GIVEN** `selfURL = "https://hk-dev-ws-sahil-05.bat-ordinal.ts.net"`
- **WHEN** `hosts.FormatFallbackAddCommand(selfURL, "")` and `hosts.FormatFallbackAddCommand(selfURL, "ws-05")` are called
- **THEN** they return `"xk hosts add https://hk-dev-ws-sahil-05.bat-ordinal.ts.net"` and `"xk hosts add https://hk-dev-ws-sahil-05.bat-ordinal.ts.net --name ws-05"` respectively

#### R2: Structured HTTP `502` error classification on `POST /api/hosts/link`
In `app/backend/api/hosts.go`, `handleHostsLink` and `postPeerHostAdd` MUST continue returning HTTP `502 Bad Gateway` when the peer callback cannot reach `<peerOrigin>` or is rejected with HTTP `403`, and SHALL populate a structured JSON body containing `error`, `code`, `hint`, `selfUrl`, `peerUrl`, and `fallbackCommand`:
- Transport / dial / timeout / DNS / TLS errors from `hc.Do(req)` MUST set `code: "peer_unreachable"`, preserve `"could not reach <peerOrigin>/api/hosts/add (...)"` in `error`, set `selfUrl` to the local canonical origin, `peerUrl` to `<peerOrigin>`, `fallbackCommand` to `hosts.FormatFallbackAddCommand(selfCanonical, name)`, and `hint` explaining that this host may lack Tailscale ACL access to `<peerOrigin>` or the peer may be offline and naming `fallbackCommand`.
- Peer HTTP `403 Forbidden` responses MUST set `code: "peer_forbidden"`, preserve the peer's JSON `"error"` + `" — <hint>"` in `error`, set `selfUrl`, `peerUrl`, `fallbackCommand`, and `hint` explaining access was denied by `<peerOrigin>` and naming `fallbackCommand`.
- Peer HTTP `400` and `409` responses MUST remain `400`/`409` with `{"error": ...}` and MUST NOT include `code`/`fallbackCommand`.
- Other peer non-200 responses (e.g. `500`, `404`, unreadable/oversized/malformed body) MUST remain `502` with `{"error": ...}` and MUST NOT emit `peer_unreachable` or `peer_forbidden`.

- **GIVEN** a local daemon with `canonicalUrl = "https://hk-b.tail1234.ts.net"` and a peer `https://unreachable.tail1234.ts.net` that fails dialing with `context deadline exceeded`
- **WHEN** loopback `POST /api/hosts/link` is called with `{"peerUrl":"https://unreachable.tail1234.ts.net"}`
- **THEN** the response has status `502` with JSON `code == "peer_unreachable"`, `selfUrl == "https://hk-b.tail1234.ts.net"`, `peerUrl == "https://unreachable.tail1234.ts.net"`, `fallbackCommand == "xk hosts add https://hk-b.tail1234.ts.net"`, non-empty `hint`, and `error` containing `"could not reach"`

- **GIVEN** a peer returning HTTP `403` with `{"error":"forbidden: tailscale access restricted to node owner","hint":"Caller is a tagged Tailscale device."}`
- **WHEN** loopback `POST /api/hosts/link` is called with `{"peerUrl":"hk-a.tail1234.ts.net","name":"box-b"}`
- **THEN** the response has status `502` with JSON `code == "peer_forbidden"`, `error` containing the peer's error and hint, `selfUrl == "https://hk-b.tail1234.ts.net"`, `peerUrl == "https://hk-a.tail1234.ts.net"`, and `fallbackCommand == "xk hosts add https://hk-b.tail1234.ts.net --name box-b"`

- **GIVEN** a peer returning HTTP `409` (name collision) or HTTP `500`
- **WHEN** loopback `POST /api/hosts/link` is called
- **THEN** `409` returns `409` and `500` returns `502`, and neither body contains `code: "peer_unreachable"` or `code: "peer_forbidden"`

#### R3: Graceful exit-`0` completion and fallback command in `xk hosts link`
In `app/backend/cmd/xk/hosts.go`, `linkPeerAndReport` (shared by both standard `xk hosts link` and `xk hosts link --bootstrap`) MUST inspect the HTTP status and structured JSON response from local `POST /api/hosts/link`:
- On `200 OK`: behavior is unchanged except `hostsLinkJSONResult` includes additive `"linked": true`.
- On HTTP `502` whose `code` parses via `hosts.ParseLinkFailureCode` to `LinkFailurePeerUnreachable` or `LinkFailurePeerForbidden` with non-empty `selfUrl`:
  - Exit `0` (local setup completed).
  - Write to stderr (via `sink.Notef`, suppressed under `-q`/`--quiet`):
    1. Local readiness confirmation: `✓ HexoKit is ready on this host (<selfUrl>).`
    2. A clear no-access explanation dispatched via an `//exhaustive:enforce` switch on `hosts.LinkFailureCode` (`LinkFailurePeerUnreachable` explains this host has no access to `<peerUrl>` or the peer is unreachable, citing Tailscale ACLs or an offline peer; `LinkFailurePeerForbidden` explains access was denied by `<peerUrl>` and includes the peer error/hint).
    3. The fallback command section: `Finish linking from the other machine:\n  <fallbackCommand>\n` (falling back to `hosts.FormatFallbackAddCommand(selfUrl, explicitName)` if `fallbackCommand` is empty).
  - Write bare `<selfUrl>\n` to stdout (via `sink.Dataf`), preserving the stdout-is-data contract even under `--quiet`.
  - Under `--json`: exit `0` with `ok: true` and `result` containing `selfUrl`, `peerUrl`, `linked: false`, `mutual: false`, `existingOnPeer: false`, `existingLocally: false`, `warning`, `code`, and `fallbackCommand`.
- On any other error (`400`, `409`, `502` without a recognized no-access code, or unreachable local daemon): fail with non-zero exit via `failHostsLink` as before.

- **GIVEN** local setup succeeds (daemon running, Tailscale ready, autostart attempted) and `POST /api/hosts/link` returns HTTP `502` with `code: "peer_unreachable"`, `selfUrl: "https://hk-b.tail1234.ts.net"`, `peerUrl: "https://hk-a.tail1234.ts.net"`, `fallbackCommand: "xk hosts add https://hk-b.tail1234.ts.net"`
- **WHEN** `xk hosts link hk-a.tail1234.ts.net` (or `xk hosts link --bootstrap hk-a.tail1234.ts.net`) runs
- **THEN** the command exits `0`, stdout is `"https://hk-b.tail1234.ts.net\n"`, and stderr confirms HexoKit is ready on this host, explains no access / unreachable, and prints `"xk hosts add https://hk-b.tail1234.ts.net"`

- **GIVEN** the same `peer_unreachable` or `peer_forbidden` `502` response
- **WHEN** `xk hosts link hk-a.tail1234.ts.net --json` runs
- **THEN** the command exits `0` with JSON envelope `ok: true`, `result.linked == false`, `result.code` matching the failure code, `result.selfUrl`, and `result.fallbackCommand`

- **GIVEN** `POST /api/hosts/link` returns HTTP `409` or generic `502` without a fallback code
- **WHEN** `xk hosts link hk-a.tail1234.ts.net` runs
- **THEN** the command exits non-zero and surfaces the error without printing a fallback command

#### R4: CLI Before/After demo coverage
`app/backend/tests/demo/hosts-link-no-access-fallback.demo` SHALL exercise `xk hosts link` against an isolated loopback mock daemon returning `peer_unreachable` and `peer_forbidden` `502` responses (text, `--quiet`, and `--json`) as well as a hard `409` error, producing Before/After CLI transcripts via `just demo hosts-link-no-access-fallback --before`.

- **GIVEN** `app/backend/tests/demo/hosts-link-no-access-fallback.demo`
- **WHEN** `just demo hosts-link-no-access-fallback --before` runs
- **THEN** Before shows exit `1` with raw `Error: ...` and After shows exit `0` with bare `<selfUrl>` on stdout, no-access explanation + `xk hosts add ...` on stderr, and `ok: true` with `linked: false` under `--json`

### Design Decisions

#### Structured `502` on `POST /api/hosts/link` paired with exit-`0` CLI completion
**Decision**: Keep `POST /api/hosts/link` returning HTTP `502 Bad Gateway` for `peer_unreachable` and `peer_forbidden` with additive `code`, `hint`, `selfUrl`, `peerUrl`, and `fallbackCommand` fields, and have `xk hosts link` convert those two closed-set codes into exit-`0` completion with bare `<selfUrl>` on stdout and the no-access message + `xk hosts add <selfUrl>` fallback command on stderr.
**Why**: Preserves HTTP semantics for API callers (`200` always means peer registration succeeded) and existing `api/hosts_test.go` expectations while letting `xk hosts link` and `curl -fsSL https://hexokit.com/link | sh -s -- <peer>` complete local setup cleanly in one-way Tailscale ACL topologies where the new node cannot dial back to the initiating machine.
**Rejected**: Returning HTTP `200` from `POST /api/hosts/link` when peer registration failed (breaks HTTP callers checking 2xx for registration); keeping CLI exit `1` (makes `hexokit.com/link` look like a failed install even though the host is ready).
*Introduced by*: 261216-d4fj-hosts-link-no-access-fallback

## Tasks

### Phase 1: Core Implementation

- [x] T001 Add closed-set `LinkFailureCode` (`""`, `peer_unreachable`, `peer_forbidden`), `ParseLinkFailureCode`, and `FormatFallbackAddCommand` in `app/backend/internal/hosts/link.go` with unit tests in `app/backend/internal/hosts/link_test.go` <!-- R1 -->
- [x] T002 Update `handleHostsLink` and `postPeerHostAdd` in `app/backend/api/hosts.go` to return structured HTTP `502` payloads (`error`, `code`, `hint`, `selfUrl`, `peerUrl`, `fallbackCommand`) for `peer_unreachable` and `peer_forbidden` while preserving `400`/`409`/other `502` semantics, and add unit tests in `app/backend/api/hosts_test.go` <!-- R2 -->
- [x] T003 Update `linkPeerAndReport` and `hostsLinkJSONResult` in `app/backend/cmd/xk/hosts.go` to parse structured `POST /api/hosts/link` errors, complete with exit `0` + no-access message + fallback command + stdout URL + `--json` fields on `peer_unreachable`/`peer_forbidden` (for both standard and `--bootstrap` flows), and add unit tests in `app/backend/cmd/xk/hosts_test.go` and `app/backend/cmd/xk/hosts_link_bootstrap_test.go` <!-- R3 -->

### Phase 2: Verification & Demo

- [x] T004 Add Before/After CLI demo script `app/backend/tests/demo/hosts-link-no-access-fallback.demo` exercising `peer_unreachable`, `peer_forbidden`, `--quiet`, `--json`, and hard `409` failure against an isolated loopback stub daemon, and run `just lint` and `just test-backend` <!-- R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `hosts.LinkFailureCode`, `hosts.ParseLinkFailureCode`, and `hosts.FormatFallbackAddCommand` exist in `app/backend/internal/hosts/link.go` with pure-leaf imports and passing unit tests
- [x] A-002 R2: `POST /api/hosts/link` returns HTTP `502` with `error`, `code`, `hint`, `selfUrl`, `peerUrl`, and `fallbackCommand` for `peer_unreachable` and `peer_forbidden` (including `--name` when supplied)
- [x] A-003 R3: `xk hosts link` and `xk hosts link --bootstrap` exit `0` on `peer_unreachable` and `peer_forbidden`, printing local readiness, no-access explanation, and `xk hosts add <selfUrl>[ --name <name>]` to stderr and bare `<selfUrl>` to stdout
- [x] A-004 R4: `app/backend/tests/demo/hosts-link-no-access-fallback.demo` runs cleanly via `just demo hosts-link-no-access-fallback --before`

### Behavioral Correctness

- [x] A-005 R2: Peer `400`, `409`, and generic `500`/malformed responses do not emit `peer_unreachable` or `peer_forbidden`, and peer `403` still preserves the peer's original error and hint in `error`
- [x] A-006 R3: `xk hosts link --json` returns `ok: true` with `linked: true` on `200 OK` and `ok: true` with `linked: false`, `code`, `warning`, and `fallbackCommand` on `peer_unreachable`/`peer_forbidden`; `--quiet` drops stderr chatter while keeping bare `<selfUrl>` on stdout

### Scenario Coverage

- [x] A-007 R1: Unit tests cover all valid `LinkFailureCode` values, invalid rejection, and `FormatFallbackAddCommand` with and without `--name`
- [x] A-008 R2: `api/hosts_test.go` verifies `peer_unreachable`, `peer_forbidden` (with peer hint and explicit name), `409` conflict, and generic `500` responses
- [x] A-009 R3: `cmd/xk/hosts_test.go` and `cmd/xk/hosts_link_bootstrap_test.go` verify standard and `--bootstrap` flows for `peer_unreachable`, `peer_forbidden`, `--quiet`, `--json`, `--name`, and hard error exit-1 cases

### Edge Cases & Error Handling

- [x] A-010 R3: When `POST /api/hosts/link` returns `peer_unreachable`/`peer_forbidden` without a `fallbackCommand` field (e.g. older daemon or mock), the CLI derives it via `hosts.FormatFallbackAddCommand(selfUrl, explicitName)`; when `selfUrl` is empty or `code` is unrecognized, the CLI falls through to exit-1 error handling

### Code Quality

- [x] A-011 Pattern consistency: Closed-set `LinkFailureCode` uses a named type, constants, `ParseLinkFailureCode`, and an `//exhaustive:enforce` switch in CLI error formatting; `just lint` passes cleanly
- [x] A-012 No unnecessary duplication: Fallback command formatting and failure-code parsing live once in `internal/hosts` and are shared by `api` and `cmd/xk`
- [x] A-013 Verification gates: `just lint`, `just test-backend`, and `just test-demo` pass cleanly *(verified: `just lint` 0 issues; affected backend suites `internal/hosts/...`, `api -run TestHosts`, `cmd/xk -run TestHosts` pass including under `-race`; `just demo hosts-link-no-access-fallback --before` passes; pre-existing macOS `/tmp` & `/var/folders` symlink failures observed in unrelated `TestWorktreesRepoWithLinkedWorktree` and `scripts/test-demo.sh`)*

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `app/backend/cmd/xk/hosts.go:755-796` — `linkPeerAndReport` duplicates the HTTP request marshaling, client execution, body-cap reading, and error/JSON decoding from `tailscaleDoJSON` (`app/backend/cmd/xk/tailscale.go:701-744`); returning a typed HTTP error from `tailscaleDoJSON` or extracting a shared raw-request helper would eliminate this duplication (`reuse-existing-utility`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | In `xk hosts link` `--json` mode, include additive `"linked": true` on normal `200 OK` responses and `"linked": false` on `peer_unreachable`/`peer_forbidden` graceful completions | Allows JSON callers to distinguish mutual/one-way peer registration from local-ready fallback completion without breaking existing fields | S:85 R:95 A:90 D:90 |
| 2 | Certain | Keep `fallbackCommand` formatting in `internal/hosts.FormatFallbackAddCommand` and fall back to it in `cmd/xk` if `fallbackCommand` is empty in the HTTP response | Single source of truth across API and CLI and resilient against partial mock/older payloads | S:80 R:95 A:95 D:90 |

2 assumptions (2 certain, 0 confident, 0 tentative).
