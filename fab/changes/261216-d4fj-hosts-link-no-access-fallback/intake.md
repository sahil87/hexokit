# Intake: Complete `xk hosts link` Setup with No-Access Fallback Command

**Change**: 261216-d4fj-hosts-link-no-access-fallback
**Created**: 2026-12-17

## Origin

> Waiting for authentication and HTTPS certificate...
> Waiting for Tailscale admin machine approval: https://login.tailscale.com/admin/machines
> Starting embedded Tailscale...
> Waiting for HTTPS certificate...
> ✓ Tailscale ready (https://hk-dev-ws-sahil-05.bat-ordinal.ts.net).
> Starting local HexoKit daemon...
> Starting embedded Tailscale...
> Waiting for HTTPS certificate...
> Error: could not reach https://hk-macbook-pro.bat-ordinal.ts.net/api/hosts/add (Post "https://hk-macbook-pro.bat-ordinal.ts.net/api/hosts/add": context deadline exceeded)
>
> We should do this: make the error mesage talk about no access, and show the fallback command. Today - the setup just stops in its trackes. It should complete, and print the fallback command at the end.

Initiated conversationally while debugging a real `curl -fsSL https://hexokit.com/link | sh -s -- hk-macbook-pro.bat-ordinal.ts.net` run on a dev workstation (`hk-dev-ws-sahil-05`, tagged `tag:dev`) linking against an untagged MacBook Pro (`hk-macbook-pro`, owned by `sahilahuja@`, `allow_tailnet_members: false`).

Key decisions agreed in conversation:
- **CLI exit code `0` on peer no-access / unreachable**: When local setup (install, Tailscale readiness, daemon start, autostart) succeeds and only the reverse callback to `<peer>` fails because this host cannot reach or is denied access by `<peer>`, `xk hosts link` completes cleanly (exit `0`), confirms this host is ready, explains the no-access cause, and prints the fallback `xk hosts add <selfUrl>` command to run on the other machine.
- **Structured HTTP `502` on `POST /api/hosts/link`**: Keep `POST /api/hosts/link` returning HTTP `502 Bad Gateway` when the peer is unreachable or returns `403`, enriched with structured JSON fields (`code`, `hint`, `selfUrl`, `peerUrl`, `fallbackCommand`) so API callers still treat `200` as "registered on peer" while `xk hosts link` can classify the failure and complete gracefully.

## Why

1. **Zero-trust / asymmetric Tailscale ACLs are a normal topology**: Dev VMs and workspaces are often tagged (e.g. `tag:dev`) so user laptops (`sahilahuja@` / `tag:trusted`) can connect *to* them, while `tag:dev` nodes are intentionally blocked from initiating connections back to personal laptops. Similarly, untagged personal hosts default to owner-only `WhoIs` (`tailscale.allow_tailnet_members: false`) and reject tagged callers with HTTP `403`.
2. **Today's failure looks like a broken install**: During `curl -fsSL https://hexokit.com/link | sh -s -- <peer>` (which runs `xk hosts link --bootstrap <peer>`) and `xk hosts link <peer>`, HexoKit finishes installing, enrolling `tsnet`, starting the daemon, obtaining its HTTPS cert, and enabling autostart — and then aborts at the very last step with a raw `Error: could not reach https://.../api/hosts/add (...: context deadline exceeded)` and exit code `1`. Users have no indication that the local host is already fully set up, why the callback failed, or how to finish linking from the other machine (`xk hosts add <selfUrl>`).
3. **Why complete on the CLI while preserving `502` on the API**: Returning HTTP `502` with a closed-set failure code (`peer_unreachable` | `peer_forbidden`) and `selfUrl` / `fallbackCommand` keeps `POST /api/hosts/link`'s existing HTTP semantics intact (`200` still means peer registration succeeded), while letting `xk hosts link` (both standard and `--bootstrap`) turn those two expected one-way-access outcomes into a completed local setup with an actionable fallback command.

## What Changes

### 1. Closed-set link failure codes & fallback command helper (`app/backend/internal/hosts/`)

Add a small closed-set type and helper in `internal/hosts` (keeping `internal/hosts` a pure leaf package with zero new dependencies, per `code-quality.md`):

- `type LinkFailureCode string` with constants:
  - `LinkFailureNone LinkFailureCode = ""`
  - `LinkFailurePeerUnreachable LinkFailureCode = "peer_unreachable"`
  - `LinkFailurePeerForbidden LinkFailureCode = "peer_forbidden"`
- `ParseLinkFailureCode(s string) (LinkFailureCode, error)` accepting `""`, `"peer_unreachable"`, `"peer_forbidden"` (rejecting any other value).
- `FormatFallbackAddCommand(selfURL, name string) string`:
  - Returns `fmt.Sprintf("xk hosts add %s", selfURL)` when `strings.TrimSpace(name) == ""`.
  - Returns `fmt.Sprintf("xk hosts add %s --name %s", selfURL, trimmedName)` when `name` is non-empty (both `selfURL` and `name` are already validated/normalized by `NormalizeOrigin` and `ValidateName`, containing no whitespace or shell metacharacters).

### 2. Structured `502` error classification in `POST /api/hosts/link` (`app/backend/api/hosts.go`)

Extend the error payload returned by `handleHostsLink` when `postPeerHostAdd` fails due to peer transport unreachability or peer `403 Forbidden`:

- Define a structured JSON error payload for `handleHostsLink` peer no-access/unreachable failures:
  ```json
  {
    "error": "<underlying error message>",
    "code": "peer_unreachable | peer_forbidden",
    "hint": "<actionable no-access hint including fallbackCommand>",
    "selfUrl": "https://hk-dev-ws-sahil-05.bat-ordinal.ts.net",
    "peerUrl": "https://hk-macbook-pro.bat-ordinal.ts.net",
    "fallbackCommand": "xk hosts add https://hk-dev-ws-sahil-05.bat-ordinal.ts.net"
  }
  ```
- Classification rules in `postPeerHostAdd`:
  1. **Transport / dial / timeout / DNS / TLS error** (`hc.Do(req)` returns a non-nil `err`):
     - Status: `502 Bad Gateway`
     - `code`: `hosts.LinkFailurePeerUnreachable`
     - `error`: preserves `"could not reach <peerOrigin>/api/hosts/add (<err>)"`
     - `hint`: explains this host may not have access to `<peerOrigin>` (e.g. Tailscale ACLs blocking this direction or peer offline) and names `<fallbackCommand>` to run on the other machine.
  2. **Peer returned HTTP `403 Forbidden`**:
     - Status: `502 Bad Gateway`
     - `code`: `hosts.LinkFailurePeerForbidden`
     - `error`: preserves the peer's JSON `"error"` + `" — <hint>"` (maintaining backward compatibility with existing peer-403 assertions).
     - `hint`: explains access was denied by `<peerOrigin>` and names `<fallbackCommand>` to run on the other machine.
  3. **Peer returned HTTP `400` or `409`** (invalid input, self-link, name collision):
     - Unchanged: returns `400` / `409` with `{"error": msg}` and **no** fallback code (the peer was reachable and rejected the input/name).
  4. **Peer returned other non-200 status (e.g. `500`, `404`, redirect, unreadable/oversized/malformed body)**:
     - Unchanged: returns `502 Bad Gateway` with `{"error": msg}` and **no** `peer_unreachable`/`peer_forbidden` code.
  5. **Local pre-call validation failures** (non-loopback `403`, invalid JSON/URL/name `400`, empty `selfCanonical` `409`, self-link `409`):
     - Unchanged.

### 3. Graceful completion with fallback command in `xk hosts link` (`app/backend/cmd/xk/hosts.go`)

Update `linkPeerAndReport` (used by both standard `xk hosts link` and `xk hosts link --bootstrap` via `finalizeBootstrapHandoff`) to read the raw HTTP status and body from `POST /api/hosts/link` instead of discarding extra JSON fields through `tailscaleDoJSON`:

- **When `POST /api/hosts/link` returns `200 OK`**:
  - Unchanged behavior, plus additive `"linked": true` in `hostsLinkJSONResult`.
- **When `POST /api/hosts/link` returns `502` with `code` parsed via `hosts.ParseLinkFailureCode` as `LinkFailurePeerUnreachable` or `LinkFailurePeerForbidden` AND non-empty `selfUrl`**:
  - Treat local setup as **complete** and exit **`0`**.
  - **Stderr** (via `sink.Notef`, suppressed under `-q`/`--quiet`):
    - Confirm local host readiness:
      ```
      ✓ HexoKit is ready on this host (<selfUrl>).
      ```
    - Explain the no-access reason using an `//exhaustive:enforce` switch on `hosts.LinkFailureCode`:
      - `LinkFailurePeerUnreachable`:
        ```
        Could not link automatically to <peerUrl> — this host has no access to it or the peer is unreachable (Tailscale ACLs may block this direction, or the peer may be offline).
        ```
      - `LinkFailurePeerForbidden`:
        ```
        Could not link automatically to <peerUrl> — access was denied by the peer (<peer error/hint>).
        ```
    - Print the fallback command clearly at the end:
      ```
      Finish linking from the other machine:
        <fallbackCommand>
      ```
      (Falls back to `hosts.FormatFallbackAddCommand(selfUrl, explicitName)` if `fallbackCommand` is ever omitted in a response.)
  - **Stdout** (via `sink.Dataf`): emit `<selfUrl>\n` (bare canonical HTTPS URL, preserving the stdout-is-data contract and `--quiet` behavior).
  - **`--json` envelope**: exit `0` with `ok: true` and `hostsLinkJSONResult`:
    ```json
    {
      "selfUrl": "https://hk-dev-ws-sahil-05.bat-ordinal.ts.net",
      "peerUrl": "https://hk-macbook-pro.bat-ordinal.ts.net",
      "linked": false,
      "mutual": false,
      "existingOnPeer": false,
      "existingLocally": false,
      "warning": "<no-access explanation>",
      "code": "peer_unreachable",
      "fallbackCommand": "xk hosts add https://hk-dev-ws-sahil-05.bat-ordinal.ts.net"
    }
    ```
- **When `POST /api/hosts/link` returns any other non-2xx error** (`400`, `409`, `502` without `peer_unreachable`/`peer_forbidden`, or daemon unreachable):
  - Unchanged: returns an error and exits `1` via `failHostsLink`.

### 4. Tests & PR Evidence

- Unit tests in `app/backend/internal/hosts/`: `ParseLinkFailureCode` (valid + invalid tokens) and `FormatFallbackAddCommand` (with and without `--name`).
- Unit tests in `app/backend/api/hosts_test.go`: verify `POST /api/hosts/link` returns `502` with structured `code`, `hint`, `selfUrl`, `peerUrl`, and `fallbackCommand` for both unreachable peer (`peer_unreachable`) and peer `403` (`peer_forbidden`, preserving peer hint in `error`), with and without explicit `name`; verify `400`/`409`/generic `500` do NOT emit a no-access fallback code.
- Unit tests in `app/backend/cmd/xk/hosts_test.go` and `app/backend/cmd/xk/hosts_link_bootstrap_test.go`: verify both standard `xk hosts link` and `xk hosts link --bootstrap` exit `0` on `peer_unreachable` and `peer_forbidden`, emit bare `selfUrl` on stdout, print ready confirmation + no-access message + `xk hosts add <selfUrl>` (and `--name` variant) on stderr, honor `--quiet`, return `ok: true` with `linked: false` + `fallbackCommand` under `--json`, and still exit `1` on `409` / `400` / generic `502`.
- CLI Before/After demo transcript at `app/backend/tests/demo/hosts-link-no-access-fallback.demo` verified via `just demo hosts-link-no-access-fallback --before` (Constitution § PR Evidence).

## Affected Memory

- `hexokit/hosts`: (modify) Document `hosts.LinkFailureCode` (`peer_unreachable`, `peer_forbidden`), `FormatFallbackAddCommand`, and `xk hosts link` graceful exit-0 completion with no-access explanation, fallback `xk hosts add` command, and additive `linked`/`code`/`fallbackCommand` `--json` fields.
- `hexokit/api-and-sockets`: (modify) Document `POST /api/hosts/link`'s structured `502` error payload (`code`, `hint`, `selfUrl`, `peerUrl`, `fallbackCommand`) for `peer_unreachable` and `peer_forbidden`.

## Impact

- `app/backend/internal/hosts/` — new closed-set `LinkFailureCode` + `FormatFallbackAddCommand` + tests
- `app/backend/api/hosts.go` & `app/backend/api/hosts_test.go` — structured `502` classification and payload on `POST /api/hosts/link`
- `app/backend/cmd/xk/hosts.go`, `app/backend/cmd/xk/hosts_test.go`, `app/backend/cmd/xk/hosts_link_bootstrap_test.go` — graceful completion, stderr output, stdout URL, `--json` fields
- `app/backend/tests/demo/hosts-link-no-access-fallback.demo` — Before/After CLI transcript
- No frontend, Desktop Shell, or external `hexokit.com/link` script changes required (`hexokit.com/link` already delegates straight to `xk hosts link --bootstrap "$@"`, which now completes cleanly with exit `0`).

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `xk hosts link` exits `0` when local setup succeeds and peer callback fails due to no access (`peer_unreachable` or `peer_forbidden`), printing ready status + no-access message + `xk hosts add <selfUrl>` fallback command | Discussed — user explicitly confirmed exit `0` on CLI so setup completes rather than stopping in its tracks | S:95 R:90 A:95 D:95 |
| 2 | Certain | `POST /api/hosts/link` continues returning HTTP `502 Bad Gateway` on `peer_unreachable` and `peer_forbidden`, enriched with structured `code`, `hint`, `selfUrl`, `peerUrl`, and `fallbackCommand` JSON fields | Discussed — user explicitly confirmed structured `502` on `/api/hosts/link` so HTTP `200` keeps meaning peer registration succeeded | S:95 R:90 A:95 D:95 |
| 3 | Confident | Place `LinkFailureCode` closed-set type (`peer_unreachable`, `peer_forbidden`), `ParseLinkFailureCode`, and `FormatFallbackAddCommand` in `internal/hosts` | Both `api` and `cmd/xk` already import pure leaf `internal/hosts`; avoids duplicating magic strings and follows `code-quality.md` closed-set rule | S:80 R:90 A:90 D:85 |
| 4 | Confident | Preserve `--name <name>` in the printed `fallbackCommand` (`xk hosts add <selfUrl> --name <name>`) when the user passed `--name` to `xk hosts link` | Prevents losing the user's requested host name when falling back to adding from the peer | S:75 R:95 A:90 D:90 |
| 5 | Confident | Keep `400`, `409` (e.g. name collision / self-link), and generic `5xx` (e.g. `500` internal error, malformed response) as hard exit-1 errors in `xk hosts link` rather than treating them as no-access fallbacks | On `400`/`409` the peer was reachable and rejected the input; on `500`/malformed response the peer is broken rather than denying access | S:80 R:90 A:90 D:85 |
| 6 | Confident | Keep stdout emitting only the bare `<selfUrl>` on no-access graceful completion (suppressed chatter under `--quiet`) and add `linked: true/false`, `code`, `fallbackCommand` additively to `--json` | Matches `xk hosts link`'s stdout-is-data contract (`toolkit-standards.md`) and gives `--json` callers unambiguous machine-readable state | S:80 R:90 A:90 D:85 |

6 assumptions (2 certain, 4 confident, 0 tentative, 0 unresolved).
