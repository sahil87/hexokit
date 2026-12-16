---
type: memory
description: "Shared hosts.yaml store (internal/hosts, Desktop Shell src/hosts-yaml.ts), xk hosts CLI (add, link with --bootstrap parallel install/enroll and best-effort autostart, list, remove, check), loopback-only POST /api/hosts/link with tsnet dialing, origin normalization/validation, atomic writes, and /api/health probing."
---
# Shared Hosts Store (`internal/hosts` & `xk hosts`)

**Domain**: run-kit

## Overview

`internal/hosts` owns `~/.config/hexokit/hosts.yaml` (`version: 1`), the single machine-wide registry of direct HTTP(S) and Tailscale peer hosts shared by `xk hosts` (`add`, `link`, `list`, `remove`, `check`), `--host <name>`, Conductors, the daemon HTTP API (`/api/hosts*`, including loopback-only `POST /api/hosts/link`), and the Electron Desktop Shell (`app/desktop/src/hosts-yaml.ts`, reading and writing the file directly on disk without requiring a running local daemon). (261213-sniw-desktop-hosts-yaml-canonical-url, 261215-f1q3-link-new-host-command, 261216-42we-remove-ssh-host-bootstrap)

## Requirements

### Requirement: Pure leaf package boundary and config-root path resolution
`internal/hosts` MUST remain a pure leaf package with zero imports on `internal/settings`, `internal/tmux`, `internal/daemon`, or `api` (importing only `internal/apphome`, `internal/fsatomic`, `internal/updatecheck`, `internal/validate`, stdlib, and `gopkg.in/yaml.v3`). `DefaultPath()` resolves `$HOME/.config/<resolved>/hosts.yaml` via `apphome.ConfigDir()`, honoring the test-only `RK_CONFIG_DIR` override (`ConfigDirEnv`) when non-whitespace and NEVER honoring `$XDG_CONFIG_HOME` or `os.UserConfigDir()`. An unset `$HOME` when `RK_CONFIG_DIR` is unset returns an error. Desktop Shell's electron-free `resolveHostsYamlPath()` (`app/desktop/src/hosts-yaml.ts`) mirrors this exact rule (`RK_CONFIG_DIR` first, else `$HOME/.config/<hexokit|run-kit>/hosts.yaml`, ignoring `$XDG_CONFIG_HOME` and Electron `userData`).

#### Scenario: XDG_CONFIG_HOME does not relocate hosts.yaml
- **GIVEN** `$XDG_CONFIG_HOME` is set and `RK_CONFIG_DIR` is unset
- **WHEN** `hosts.DefaultPath()` runs
- **THEN** it returns `$HOME/.config/hexokit/hosts.yaml` (or the legacy `run-kit` dir per `apphome.ConfigDir()`)

### Requirement: Schema v1 and closed-set Transport enum
`hosts.yaml` uses schema `version: 1` (`StoreVersion = 1`) holding `hosts: [{name, url, canonical_url?}]`. `Transport` is a named closed-set type (`tailnet`, `https`, `http`) with `ParseTransport(string) (Transport, error)` and `ClassifyTransport(origin string) Transport` (`*.ts.net` → `tailnet`, `https` → `https`, else `http`).

### Requirement: Origin normalization, name validation, derivation, and self-dedupe
- `NormalizeOrigin(raw)` trims whitespace, rejects empty strings, embedded whitespace or control characters, non-`http`/`https` schemes, empty hosts, out-of-range ports (`1..65535`), and embedded credentials (`u.User != nil`), lowercases scheme and host, omits default ports (`:80`/`:443`), brackets IPv6 literals, and strips path, query, and fragment to yield a bare origin.
- `NormalizePeerOrigin(raw)` accepts everything `NormalizeOrigin(raw)` accepts plus a scheme-less bare `*.ts.net` hostname (optional `:port`, no `/`, `?`, `#`, whitespace, or credentials), defaulting it to `https://`; bare `ts.net` and non-`.ts.net` bare strings fall through to `NormalizeOrigin` and fail with the scheme requirement error. (261215-t3lt-tailscale-whois-403-and-short-link)
- `ValidateOrigin(raw)` enforces that persisted `url` and non-empty `canonical_url` entries already match `NormalizeOrigin(raw)` with no path, query, fragment, whitespace, or credentials.
- `ValidateName(name)` reuses `validate.ValidateRemoteName` and caps names at `MaxNameLength` (64 chars): non-empty, no spaces, colons, periods, slashes, leading `-`, or tmux-forbidden metacharacters.
- `DeriveName(health)` prefers `InstanceName`, else the short hostname (first DNS label of `Hostname`), lowercases and collapses invalid character runs to `-`, trims leading/trailing `-`, caps at 64 chars, and errors with a `--name` hint if empty or invalid.
- `IsSelf(targetOrigin, targetCanonical, selfCanonical, selfOrigins)` normalizes all inputs and returns `true` when either target origin matches `selfCanonical` or any origin in `selfOrigins`, preventing a host from registering itself.
- `IsLoopbackOrigin(origin)` reports whether `origin` normalizes to an HTTP(S) loopback host (`localhost`, `127.0.0.0/8`, or `::1`).
- `IsTsnetOrigin(origin)` reports whether `origin` normalizes to a valid HTTP(S) origin whose lowercased hostname strictly ends with `.ts.net` (excluding bare `ts.net`).
- `CanAutoSwitchURL(currentURL, canonicalURL)` returns `true` if and only if `currentURL` is non-loopback, both `currentURL` and `canonicalURL` satisfy `IsTsnetOrigin`, and their normalized origins differ.

#### Scenario: Origin normalization strips path and default port
- **GIVEN** `"HTTPS://HK-Loom2.tail1234.ts.net:443/api/health?x=1"`
- **WHEN** `NormalizeOrigin` runs
- **THEN** it returns `"https://hk-loom2.tail1234.ts.net"`

### Requirement: Locked atomic persistence and read-path validation
`Load(path)` returns an empty version-1 `File` when `hosts.yaml` is absent, rejects malformed YAML or unsupported `version` without rewriting the file, and validates every entry (`ValidateName`, unique name, `ValidateOrigin` on `URL` and non-empty `CanonicalURL`) before returning. `Save(path, f)` validates all entries, stamps `Version = 1`, creates the parent directory (`0o755`), and writes atomically via `fsatomic.WriteFile(path, data, 0o644)`. `Update(path, fn)` acquires an exclusive sidecar flock (`fsatomic.AcquireLock(path+".lock", 5*time.Second, 25*time.Millisecond)`), reloads fresh from disk, invokes `fn(&f)`, and saves only when `changed == true`. `UpdateURL(path, name, newOrigin, canonicalOrigin)` validates `name` and normalizes origins (defaulting `canonical_url` to `newOrigin` when empty), rejects missing entries (`ErrHostNotFound`) and URL collisions with other entries (`ErrURLCollision`), and atomically updates the entry's `URL` and `CanonicalURL` in place under `Update`, preserving entry name and order. `UpdateName(path, currentName, newName)` validates both names, rejects missing entries (`ErrHostNotFound`) and name collisions with other entries (`ErrNameCollision`), and atomically renames the entry in place under `Update` while preserving URL, `CanonicalURL`, and entry order. `File` exposes `FindByName`, `FindByURL` (matching normalized `URL` or `CanonicalURL`), `Find`, and `Remove`.

#### Scenario: Hostile stored entries are rejected on Load
- **GIVEN** a hand-edited `hosts.yaml` containing embedded URL credentials (`https://u:p@box.ts.net`), a leading-`-` name, or duplicate names
- **WHEN** `hosts.Load` reads the file
- **THEN** it returns a validation error and leaves the file untouched

### Requirement: Bounded health probing, concurrent drift checks, and `*.ts.net` auto-switch
`Probe(ctx, client, origin)` queries `GET <origin>/api/health` under `ProbeTimeout` (5 s), refuses redirects (`http.ErrUseLastResponse`), caps body reads at 64 KiB, requires HTTP `200` with JSON `status == "ok"`, and normalizes `CanonicalURL` (dropping invalid values). `CheckAll(ctx, client, targets, maxConcurrency)` probes targets concurrently (default concurrency `8`), preserves input order, captures `Version` and latency, and sets `Drift: true` when a reachable host reports a normalized `CanonicalURL` differing from its normalized `URL` (for non-loopback targets) or stored `CanonicalURL` (for loopback targets, falling back to `URL` when unset).

`CheckAndAutoSwitch(ctx, client, hostsPath, targets, maxConcurrency)` runs `CheckAll`, refreshes cached peer names in `hosts.yaml` via `UpdateName` whenever a reachable entry's `DeriveName(info)` differs from its stored name and has no name collision (preserving existing names on collision), and for every reachable result satisfying `CanAutoSwitchURL(res.URL, res.CanonicalURL)`, probes `GET <canonicalUrl>/api/health` first. Only when that probe returns `200 OK` (`status == "ok"`) and `UpdateURL` succeeds without a collision does it update `hosts.yaml` atomically in place (`url` and `canonical_url` set to `canonicalUrl`) and update the `CheckResult` with `URL`, `StoredCanonicalURL`, refreshed `Transport`, `Drift: false`, `AutoSwitched: true`, and `PreviousURL`. Failed probes or collisions leave `hosts.yaml` untouched with `Drift: true` and `AutoSwitched: false`. Non-`.ts.net` custom domains and loopback origins never auto-switch. (261215-eq86-settings-hosts-self-owned-identity)

### Requirement: `xk hosts` CLI surface
`cmd/xk/hosts.go` registers `hostsCmd` (`add`, `link`, `list`, `remove`, `check`) on `rootCmd` with `Args: usageArgs(cobra.NoArgs)` and help-printing `RunE` on `hostsCmd` (so unknown subcommands such as `xk hosts bootstrap` exit 2), `usageArgs` on all child arg validators, `--json` envelopes via `outputSink`, `--quiet` data-vs-chatter split, and package seams (`hostsPathFn`, `hostsHTTPClientFn`, `selfHealthFn`, `hostsLinkDaemonStartFn`):

- `hosts add <url> [--name NAME] [--no-probe] [--json]`: normalizes URL and validates `--name` (exit 2 on invalid input or `--no-probe` without `--name`); probes `/api/health` unless `--no-probe`; allows offline registration with a stderr warning when `--name` is explicit and fails exit 1 with a `--name` hint when offline without `--name`; refuses self (comparing against local `canonicalUrl` and `127.0.0.1`/`localhost`/`[::1]` loopback equivalents); re-adds matching URLs idempotently (updating newly learned `canonical_url`); rejects name or conflicting-rename collisions (exit 1).
- `hosts link <peer> [--name NAME] [--one-way] [--timeout DURATION] [--bootstrap] [--json]`: normalizes `<peer>` via `hosts.NormalizePeerOrigin` (accepting bare `*.ts.net` hostnames defaulting to `https://` or full `http(s)://` origins), validates optional `--name`, and ensures `--timeout > 0` (exit 2 on usage error); writes progress to stderr (suppressed under `-q`/`--quiet`) and only the bare local canonical HTTPS URL to stdout (or the standard `--json` envelope). `xk tailscale` remains the sole Tailscale command tree (no `tsnet` alias). (261215-t3lt-tailscale-whois-403-and-short-link, 261216-of4v-fast-hosts-link-bootstrap-qr)
  - **Standard path**: probes local `/api/health` and starts `<self-exe> daemon start --if-not-running` via `startLocalDaemonWithBin` (`exec.CommandContext`, 60 s timeout) when unreachable; queries `GET /api/tailscale/status` and, when `canonicalUrl` is empty, enables `tailscale.enabled: true` (if not already enabled) and polls via `tailscale.go`'s `pollTailscaleReady` until `StateReady`; runs best-effort autostart via `hostsLinkAutostartFn` (checks `Status(ctx).IsActive()`, otherwise calls `On(ctx, autostart.OnOptions{Now: false})` under a 15 s timeout, emitting a non-fatal stderr note on failure without failing the link); calls local `POST /api/hosts/link` (25 s timeout; also normalizes `peerUrl` via `NormalizePeerOrigin` and appends peer JSON `"hint"` to non-200 errors) for tokenless bidirectional registration (`--one-way` skips adding `<peer>` locally).
  - **Bootstrap path (`--bootstrap`, hidden `--install-url` defaulting to `https://hexokit.com/install`)** (`cmd/xk/hosts_link_bootstrap.go`): registers `defer cleanupBootstrapTmp()` before preflight validation (removing `HEXOKIT_BOOTSTRAP_TMP` on exit only when it is a non-empty, absolute path containing the running executable), validates `--install-url` (`http`/`https` with non-empty host), wraps `ctx` with `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`, and runs background toolkit installation in parallel with foreground `tailnet.Enroll`. Background install fetches `--install-url` in Go via `http.Client` (30 s timeout, 5 MiB body cap, non-2xx check) and pipes the script via `cmd.Stdin` into `exec.CommandContext(installCtx, "sh")` (`SysProcAttr{Setpgid: true}`, negative-PGID `SIGTERM` cancel, 5 s `WaitDelay`, stdout/stderr redirected to `os.CreateTemp("", "hexokit-install-*.log")`). An early install failure cancels `enrollCtx`, waits for `Enroll` to close `tsnet.Server`, prints the last ~20 log lines and preserved log path to stderr, and exits 1 without starting a daemon or calling `/api/hosts/link`; an `Enroll` failure or signal cancels `installCtx` and tears down the installer process group. Once `Enroll` reaches `StateReady`, `--bootstrap` persists `tailscale.enabled: true` via `settings.Update`, prints `✓ Tailscale ready (<canonicalURL>).`, streams any remaining install log lines live to `sink.chatter` (removing the temp log on success, preserving and printing its path and tail on failure), resolves the newly installed `xk` binary across `$HOME/.local/share/shll/bin`, `$HOME/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`, `/home/linuxbrew/.linuxbrew/bin`, and `PATH` (rejecting any symlink target matching the bootstrap executable or inside `HEXOKIT_BOOTSTRAP_TMP`), starts the daemon via `startLocalDaemonWithBin`, ensures `tailscale.enabled: true` (posting to `/api/settings` if `!st.Enabled`) and `StateReady`, runs best-effort `<installed-xk> daemon autostart on` (non-fatal note on failure), and only then registers via local `POST /api/hosts/link`. (261216-of4v-fast-hosts-link-bootstrap-qr)
- `hosts list [--json]`: read-only table (`NAME`, `TRANSPORT`, `URL`, `CANONICAL`) and JSON listing of `hosts.yaml` entries (`tailnet`/`https`/`http`).
- `hosts remove <name> [--json]`: removes `<name>` from `hosts.yaml`; exits 1 with hint `xk hosts list` when unknown.
- `hosts check [name...] [--json]`: without positional args probes all `hosts.yaml` entries; with `[name...]` resolves each name against `hosts.yaml` (usage exit 2 on unknown names). Runs `CheckAndAutoSwitch` by default so reachable `*.ts.net → *.ts.net` hosts update `hosts.yaml` in place after probing `canonicalUrl`, printing `updated` in the `DRIFT` column, emitting `<name>: updated url -> <new> (was <old>)` to stderr (suppressed under `-q`/`--quiet`), and including additive `autoSwitched` / `previousUrl` fields in the verdict-bearing `--json` envelope (`{results, reachable, unreachable}`). Exits 1 when any checked host is unreachable.

## Design Decisions

### Leaf `internal/hosts` package with `RK_CONFIG_DIR` + `apphome.ConfigDir()` path resolution
**Decision**: Implement `internal/hosts` as a pure leaf package resolving `$HOME/.config/<resolved>/hosts.yaml` through `apphome.ConfigDir()` with the test-only `RK_CONFIG_DIR` override (mirroring `settings.Dir()`), never consulting `$XDG_CONFIG_HOME` or `os.UserConfigDir()`.
**Why**: Satisfies `shll standards config-home` (daemon, CLI, and pane agents read the exact same path regardless of shell environment) while allowing tests and e2e runs to isolate `hosts.yaml` via `RK_CONFIG_DIR` without touching real user config. Keeping `internal/hosts` free of imports on `internal/settings`, `internal/tmux`, `internal/daemon`, or `api` prevents import cycles.
**Rejected**: Using `os.UserConfigDir()` or `$XDG_CONFIG_HOME` (forks config paths across daemon/CLI/panes); importing `internal/settings.Dir()` (unnecessary coupling to the settings registry).
*Introduced by*: 261212-8wb6-shared-hosts-store-cli-api

### Sidecar file locking around atomic `hosts.yaml` mutations
**Decision**: Serialize `hosts.Update` read-modify-write cycles with `fsatomic.AcquireLock(path+".lock", 5*time.Second, 25*time.Millisecond)` around `Load` → mutate → `Save` (`fsatomic.WriteFile`, mode `0644`).
**Why**: Both `xk hosts` CLI invocations and daemon HTTP handlers (`POST /api/hosts/{add,remove,update-url}`) mutate `hosts.yaml` concurrently; locking plus a fresh load guarantees Constitution II (external writes win, durable before acknowledged, crash-safe atomic publish).
**Rejected**: Bare `Load` + `Save` without a lock (lost updates under concurrent CLI + UI writes).
*Introduced by*: 261212-8wb6-shared-hosts-store-cli-api

### Loopback-only `POST /api/hosts/link` and outbound `tsnet` dialing in `hostsClient()`
**Decision**: Route `*.ts.net` dials in `api.Server.hostsClient()` through `tailnet.Manager.DialContext` when `CanDial()` is true, and execute `xk hosts link`'s peer callback through loopback-only `POST /api/hosts/link` (`isLoopbackRemoteAddr` + empty `X-Forwarded-For`).
**Why**: Hosts running embedded `tsnet` without system `tailscaled` cannot reach `*.ts.net` peers over standard OS `net/http`. Running the outbound callback inside the local daemon reuses embedded `tsnet.Server.Dial`, while strict loopback enforcement prevents remote callers from pivoting outbound HTTP requests through the daemon (Constitution I).
**Rejected**: Exposing a general-purpose loopback proxy for `tsnet` (unnecessary attack surface) or requiring system `tailscaled` for `xk hosts link` (breaks container/VM onboarding).
*Introduced by*: 261215-f1q3-link-new-host-command

### Tokenless bidirectional link over `tsnet` `WhoIs`
**Decision**: Authenticate `POST <peer>/api/hosts/add` from `xk hosts link` solely via the peer's existing `tsnet` `WhoIsMiddleware` (owner-only by default), registering both directions by default (`--one-way` opt-out).
**Why**: Keeps the copyable onboarding command short, bookmarkable, and secret-free with zero ephemeral pairing state on the peer (Constitution II), while ensuring symmetric host registries on both machines.
**Rejected**: Short-lived in-memory pairing tokens (adds expiry friction, clipboard secrets, and daemon state without narrowing the `tsnet` threat model).
*Introduced by*: 261215-f1q3-link-new-host-command

### Go `http.Client` script fetch piped to `sh` with `Setpgid` process-group teardown
**Decision**: In `xk hosts link --bootstrap`, fetch the `--install-url` script in Go via `http.Client` and execute `exec.CommandContext(installCtx, "sh")` with `cmd.Stdin` + `SysProcAttr{Setpgid: true}` and negative-PGID `SIGTERM` cancellation rather than spawning `sh -c "curl ... | sh"`.
**Why**: Eliminates shell string interpolation (Constitution I), makes installer execution unit-testable against `httptest.Server` without external `curl`, and guarantees cancellation / `Ctrl-C` reaps the entire installer child process tree.
**Rejected**: `sh -c 'curl -fsSL "$1" | sh'` (shell interpolation risk, requires external `curl` in tests); Bash `&` job orchestration in `hexokit.com/link` (brittle signal/trap/orphan handling).
*Introduced by*: 261216-of4v-fast-hosts-link-bootstrap-qr

### Separate `hosts.NormalizePeerOrigin` for `xk hosts link`
**Decision**: Introduce `hosts.NormalizePeerOrigin(raw)` for `xk hosts link` CLI and `POST /api/hosts/link` to accept scheme-less bare `*.ts.net` hostnames (defaulting to `https://`) while keeping `hosts.NormalizeOrigin` and `hosts.ValidateOrigin` strict.
**Why**: Keeps the copyable Link New Host command concise (`curl -fsSL https://hexokit.com/link | sh -s -- <fqdn>`) without weakening stored `hosts.yaml` validation or accepting ambiguous non-`.ts.net` bare hostnames.
**Rejected**: Loosening `NormalizeOrigin` globally (weakens strict scheme enforcement on `hosts.yaml` and `hosts add`).
*Introduced by*: 261215-t3lt-tailscale-whois-403-and-short-link
