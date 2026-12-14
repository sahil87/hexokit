---
type: memory
description: "Shared hosts.yaml store (internal/hosts, Desktop Shell src/hosts-yaml.ts), xk hosts CLI (add, list, remove, check), origin normalization and strict read/write validation, sidecar-locked atomic writes, bounded /api/health probing with canonicalUrl drift detection, self-dedupe, and unified hosts+remotes listing."
---
# Shared Hosts Store (`internal/hosts` & `xk hosts`)

**Domain**: run-kit

## Overview

`internal/hosts` owns `~/.config/hexokit/hosts.yaml` (`version: 1`), the machine-wide registry of direct HTTP(S) and Tailscale peer hosts shared by `xk hosts`, `rk remote connect` (direct Tailscale handoff and `--tailscale` auto-add), `--host <name>`, Conductors, the daemon HTTP API (`/api/hosts*`, including loopback-only `POST /api/hosts/connect-ssh`), and the Electron Desktop Shell (`app/desktop/src/hosts-yaml.ts`, reading and writing the file directly on disk without requiring a running local daemon). SSH tunnel hosts remain in `~/.config/rk/remotes.yaml` v1 ([remote-hosts](/run-kit/remote-hosts.md)), while `xk hosts list`, `GET /api/hosts`, and Desktop Shell merge both views for display. (261213-sniw-desktop-hosts-yaml-canonical-url, 261213-y5i5-ssh-bootstrap-tailscale-handoff)

## Requirements

### Requirement: Pure leaf package boundary and config-root path resolution
`internal/hosts` MUST remain a pure leaf package with zero imports on `internal/settings`, `internal/tmux`, or `api` (importing only `internal/apphome`, `internal/fsatomic`, `internal/validate`, stdlib, and `gopkg.in/yaml.v3`). `DefaultPath()` resolves `$HOME/.config/<resolved>/hosts.yaml` via `apphome.ConfigDir()`, honoring the test-only `RK_CONFIG_DIR` override (`ConfigDirEnv`) when non-whitespace and NEVER honoring `$XDG_CONFIG_HOME` or `os.UserConfigDir()`. An unset `$HOME` when `RK_CONFIG_DIR` is unset returns an error. Desktop Shell's electron-free `resolveHostsYamlPath()` (`app/desktop/src/hosts-yaml.ts`) mirrors this exact rule (`RK_CONFIG_DIR` first, else `$HOME/.config/<hexokit|run-kit>/hosts.yaml`, ignoring `$XDG_CONFIG_HOME` and Electron `userData`).

#### Scenario: XDG_CONFIG_HOME does not relocate hosts.yaml
- **GIVEN** `$XDG_CONFIG_HOME` is set and `RK_CONFIG_DIR` is unset
- **WHEN** `hosts.DefaultPath()` runs
- **THEN** it returns `$HOME/.config/hexokit/hosts.yaml` (or the legacy `run-kit` dir per `apphome.ConfigDir()`)

### Requirement: Schema v1 and closed-set Transport enum
`hosts.yaml` uses schema `version: 1` (`StoreVersion = 1`) holding `hosts: [{name, url, canonical_url?}]`. `Transport` is a named closed-set type (`tailnet`, `https`, `http`, `ssh`) with `ParseTransport(string) (Transport, error)` and `ClassifyTransport(origin string) Transport` (`*.ts.net` → `tailnet`, `https` → `https`, else `http`).

### Requirement: Origin normalization, name validation, derivation, and self-dedupe
- `NormalizeOrigin(raw)` trims whitespace, rejects empty strings, embedded whitespace or control characters, non-`http`/`https` schemes, empty hosts, out-of-range ports (`1..65535`), and embedded credentials (`u.User != nil`), lowercases scheme and host, omits default ports (`:80`/`:443`), brackets IPv6 literals, and strips path, query, and fragment to yield a bare origin.
- `ValidateOrigin(raw)` enforces that persisted `url` and non-empty `canonical_url` entries already match `NormalizeOrigin(raw)` with no path, query, fragment, whitespace, or credentials.
- `ValidateName(name)` reuses `validate.ValidateRemoteName` and caps names at `MaxNameLength` (64 chars): non-empty, no spaces, colons, periods, slashes, leading `-`, or tmux-forbidden metacharacters.
- `DeriveName(health)` prefers `InstanceName`, else the short hostname (first DNS label of `Hostname`), lowercases and collapses invalid character runs to `-`, trims leading/trailing `-`, caps at 64 chars, and errors with a `--name` hint if empty or invalid.
- `IsSelf(targetOrigin, targetCanonical, selfCanonical, selfOrigins)` normalizes all inputs and returns `true` when either target origin matches `selfCanonical` or any origin in `selfOrigins`, preventing a host from registering itself.
- `IsLoopbackOrigin(origin)` reports whether `origin` normalizes to an HTTP(S) loopback host (`localhost`, `127.0.0.0/8`, or `::1`).
- `IsTsnetOrigin(origin)` reports whether `origin` normalizes to a valid HTTP(S) origin whose lowercased hostname strictly ends with `.ts.net` (excluding bare `ts.net`).
- `CanAutoSwitchURL(currentURL, canonicalURL, isSSH)` returns `true` if and only if `isSSH` is `false`, `currentURL` is non-loopback, both `currentURL` and `canonicalURL` satisfy `IsTsnetOrigin`, and their normalized origins differ.

#### Scenario: Origin normalization strips path and default port
- **GIVEN** `"HTTPS://HK-Loom2.tail1234.ts.net:443/api/health?x=1"`
- **WHEN** `NormalizeOrigin` runs
- **THEN** it returns `"https://hk-loom2.tail1234.ts.net"`

### Requirement: Locked atomic persistence and read-path validation
`Load(path)` returns an empty version-1 `File` when `hosts.yaml` is absent, rejects malformed YAML or unsupported `version` without rewriting the file, and validates every entry (`ValidateName`, unique name, `ValidateOrigin` on `URL` and non-empty `CanonicalURL`) before returning. `Save(path, f)` validates all entries, stamps `Version = 1`, creates the parent directory (`0o755`), and writes atomically via `fsatomic.WriteFile(path, data, 0o644)`. `Update(path, fn)` acquires an exclusive sidecar flock (`fsatomic.AcquireLock(path+".lock", 5*time.Second, 25*time.Millisecond)`), reloads fresh from disk, invokes `fn(&f)`, and saves only when `changed == true`. `UpdateURL(path, name, newOrigin, canonicalOrigin)` validates `name` and normalizes origins (defaulting `canonical_url` to `newOrigin` when empty), rejects missing entries (`ErrHostNotFound`) and URL collisions with other entries (`ErrURLCollision`), and atomically updates the entry's `URL` and `CanonicalURL` in place under `Update`, preserving entry name and order. `File` exposes `FindByName`, `FindByURL` (matching normalized `URL` or `CanonicalURL`), `Find`, and `Remove`.

#### Scenario: Hostile stored entries are rejected on Load
- **GIVEN** a hand-edited `hosts.yaml` containing embedded URL credentials (`https://u:p@box.ts.net`), a leading-`-` name, or duplicate names
- **WHEN** `hosts.Load` reads the file
- **THEN** it returns a validation error and leaves the file untouched

### Requirement: Bounded health probing, concurrent drift checks, and `*.ts.net` auto-switch
`Probe(ctx, client, origin)` queries `GET <origin>/api/health` under `ProbeTimeout` (5 s), refuses redirects (`http.ErrUseLastResponse`), caps body reads at 64 KiB, requires HTTP `200` with JSON `status == "ok"`, and normalizes `CanonicalURL` (dropping invalid values). `CheckAll(ctx, client, targets, maxConcurrency)` probes targets concurrently (default concurrency `8`), preserves input order, captures `Version` and latency, and sets `Drift: true` for non-SSH targets when a reachable host reports a normalized `CanonicalURL` differing from its normalized `URL` (for non-loopback targets) or stored `CanonicalURL` (for loopback targets, falling back to `URL` when unset).

`CheckAndAutoSwitch(ctx, client, hostsPath, targets, maxConcurrency)` runs `CheckAll` and, for every reachable result satisfying `CanAutoSwitchURL(res.URL, res.CanonicalURL, res.Transport == TransportSSH)`, probes `GET <canonicalUrl>/api/health` first. Only when that probe returns `200 OK` (`status == "ok"`) and `UpdateURL` succeeds without a collision does it update `hosts.yaml` atomically in place (`url` and `canonical_url` set to `canonicalUrl`) and update the `CheckResult` with `URL`, `StoredCanonicalURL`, refreshed `Transport`, `Drift: false`, `AutoSwitched: true`, and `PreviousURL`. Failed probes or collisions leave `hosts.yaml` untouched with `Drift: true` and `AutoSwitched: false`. Non-`.ts.net` custom domains, loopback origins, and SSH tunnels never auto-switch.

### Requirement: `xk hosts` CLI surface
`cmd/rk/hosts.go` registers `hostsCmd` (`add`, `list`, `remove`, `check`) on `rootCmd` with `usageArgs` on all child arg validators, `--json` envelopes via `outputSink`, `--quiet` data-vs-chatter split, and package seams (`hostsPathFn`, `hostsHTTPClientFn`, `selfHealthFn`):

- `hosts add <url> [--name NAME] [--no-probe] [--json]`: normalizes URL and validates `--name` (exit 2 on invalid input or `--no-probe` without `--name`); probes `/api/health` unless `--no-probe`; allows offline registration with a stderr warning when `--name` is explicit and fails exit 1 with a `--name` hint when offline without `--name`; refuses self (comparing against local `canonicalUrl` and `127.0.0.1`/`localhost`/`[::1]` loopback equivalents); re-adds matching URLs idempotently (updating newly learned `canonical_url`); rejects name or conflicting-rename collisions (exit 1).
- `hosts list [--json]`: read-only unified table/JSON listing `hosts.yaml` entries (`tailnet`/`https`/`http`) followed by `remotes.yaml` SSH entries (`ssh`).
- `hosts remove <name> [--json]`: removes `<name>` from `hosts.yaml`; exits 1 with hint `rk remote remove <name>` when `<name>` exists only in `remotes.yaml`, or hint `rk hosts list` when unknown.
- `hosts check [name...] [--json]`: without positional args probes all `hosts.yaml` entries; with `[name...]` resolves `hosts.yaml` then `remotes.yaml` (local tunnel origin, usage exit 2 on unknown names). Runs `CheckAndAutoSwitch` by default so reachable `*.ts.net → *.ts.net` hosts update `hosts.yaml` in place after probing `canonicalUrl`, printing `updated` in the `DRIFT` column, emitting `<name>: updated url -> <new> (was <old>)` to stderr (suppressed under `-q`/`--quiet`), and including additive `autoSwitched` / `previousUrl` fields in the verdict-bearing `--json` envelope (`{results, reachable, unreachable}`). Exits 1 when any checked host is unreachable.

## Design Decisions

### Leaf `internal/hosts` package with `RK_CONFIG_DIR` + `apphome.ConfigDir()` path resolution
**Decision**: Implement `internal/hosts` as a pure leaf package resolving `$HOME/.config/<resolved>/hosts.yaml` through `apphome.ConfigDir()` with the test-only `RK_CONFIG_DIR` override (mirroring `settings.Dir()`), never consulting `$XDG_CONFIG_HOME` or `os.UserConfigDir()`.
**Why**: Satisfies `shll standards config-home` (daemon, CLI, and pane agents read the exact same path regardless of shell environment) while allowing tests and e2e runs to isolate `hosts.yaml` via `RK_CONFIG_DIR` without touching real user config. Keeping `internal/hosts` free of imports on `internal/settings`, `internal/tmux`, or `api` prevents import cycles.
**Rejected**: Using `os.UserConfigDir()` or `$XDG_CONFIG_HOME` (forks config paths across daemon/CLI/panes); importing `internal/settings.Dir()` (unnecessary coupling to the settings registry).
*Introduced by*: 261212-8wb6-shared-hosts-store-cli-api

### Sidecar file locking around atomic `hosts.yaml` mutations
**Decision**: Serialize `hosts.Update` read-modify-write cycles with `fsatomic.AcquireLock(path+".lock", 5*time.Second, 25*time.Millisecond)` around `Load` → mutate → `Save` (`fsatomic.WriteFile`, mode `0644`).
**Why**: Both `xk hosts` / `rk remote connect` CLI invocations and daemon HTTP handlers (`POST /api/hosts/{add,remove}`) mutate `hosts.yaml` concurrently; locking plus a fresh load guarantees Constitution II (external writes win, durable before acknowledged, crash-safe atomic publish).
**Rejected**: Bare `Load` + `Save` without a lock (lost updates under concurrent CLI + UI writes).
*Introduced by*: 261212-8wb6-shared-hosts-store-cli-api

### Deferring outbound `tsnet` dialing to R3b
**Decision**: Defer dialing `*.ts.net` peers through a local daemon's embedded `tsnet` listener (for boxes without system `tailscaled`) into an optional follow-on step rather than bundling a loopback proxy seam here.
**Why**: `internal/tailnet` does not expose `tsnet.Server.Dial`, and exposing a loopback proxy seam requires strict loopback-only enforcement to prevent remote `tsnet` callers from pivoting through the daemon. `mcpclient.Client.HTTPClient` already accepts a custom transport so outbound `tsnet` dialing can layer in without changing `hosts.yaml`, CLI verbs, or `/api/hosts/*`.
**Rejected**: Bundling an outbound CONNECT/proxy server into the host-store change (inflates scope and security surface).
*Introduced by*: 261212-8wb6-shared-hosts-store-cli-api
