# Intake: Shared `hosts.yaml` Store, `xk hosts` CLI, HTTP API & `--host` Lookup (R3)

**Change**: 261212-8wb6-shared-hosts-store-cli-api
**Created**: 2026-12-12

## Origin

> Execute step R3 (Shared hosts.yaml store, xk hosts CLI, HTTP API & --host lookup) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-12-tsnet-remote-hosts.md. Read the whole plan first (Decisions and Rules bind you), then implement only the R3 Brief.

Initiated from the multi-step plan `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` (derived from a 2026-12-12 `/fab-discuss` session). This change implements **Step R3** exclusively — the shared `~/.config/hexokit/hosts.yaml` store, `xk hosts` (`hexokit hosts` / `rk hosts`) CLI subcommand family, `/api/hosts` HTTP API, and `--host` lookup precedence. Step R1 (`internal/tailnet/`, `canonicalUrl` on `GET /api/health`) is already present on this branch. Steps R2 (`xk tailscale` / `xk whoami` / `xk doctor`), R4 (`Settings → Remote` UI), R5 (Desktop Shell alignment), R6 (SSH bootstrap `--tailscale`), and R7 (QR code) are separate fab changes and strictly out of scope here.

**Binding decisions from the plan (do not reopen):**
- One host list per machine in a plain YAML file `~/.config/hexokit/hosts.yaml` (`version: 1`, Constitution II — no database, no running-daemon requirement so CLI, Conductors, Web UI, and Desktop Shell share the same file).
- Keep `remotes.yaml` at schema v1 (`~/.config/rk/remotes.yaml`) and `rk url` strictly bind-derived — zero breakage for existing `rk remote` SSH tunnels and older binaries.
- Explicit hosts only — no tailnet peer auto-discovery or scanning.
- Uniform HTTP verb (Constitution IX): reads use `GET`, all mutations use `POST` (`GET /api/hosts`, `POST /api/hosts/add`, `POST /api/hosts/remove`, `POST /api/hosts/check`).
- Off by default / zero breakage for existing `--host <ssh-remote>` and `--host <url>` callers.

## Why

Today, HexoKit has two disconnected host registries and no shared way for CLI commands, Conductors, the web dashboard, and the Desktop Shell to agree on direct/tailnet peer hosts:

1. **Split host lists**: The Desktop Shell keeps `<userData>/hosts.json` (viewer-only), while CLI commands and multi-machine Conductors only read SSH-only `~/.config/rk/remotes.yaml`. Adding a Tailscale/HTTPS host for `--host` requires typing its full URL on every command.
2. **No CLI or HTTP management surface for direct/tailnet hosts**: With R1 providing every HexoKit daemon a canonical HTTPS URL (`canonicalUrl` on `GET /api/health`), users and scripts need a first-class way to register (`xk hosts add <url>`), inspect (`xk hosts list`), verify reachability/version/drift (`xk hosts check`), and remove (`xk hosts remove <name>`) direct/tailnet hosts, and R4's `Settings → Remote` UI needs backing HTTP endpoints (`/api/hosts`, `/api/hosts/{add,remove,check}`).
3. **Single-tier `--host` name lookup**: `cmd/rk/mcp_client.go` currently resolves bare `--host <name>` names only against `remotes.yaml`. Extending resolution to `hosts.yaml` → `remotes.yaml` → raw HTTP(S) URL lets `xk mux panes -L work --json --host loom2` work seamlessly for both direct/tailnet hosts and existing SSH tunnel remotes.

Building `internal/hosts/` as a standalone, validated, atomically-written YAML store shared by the CLI, HTTP API, and `--host` resolver (and directly on disk by Desktop Shell in R5) unifies host management without requiring a running local daemon or disturbing `remotes.yaml`.

## What Changes

### 1. New Package `internal/hosts/` — Shared `hosts.yaml` Store & Health Prober

Pure leaf package (must NOT import `internal/settings`, `internal/tmux`, or `api`; may import `internal/apphome`, `internal/fsatomic`, `internal/validate`, stdlib, and `gopkg.in/yaml.v3`).

#### 1a. Path Resolution (`DefaultPath`)

- Resolves `~/.config/hexokit/hosts.yaml` via `apphome.ConfigDir()` (`$HOME/.config/<resolved>/hosts.yaml`), honoring the test-only `RK_CONFIG_DIR` override (`strings.TrimSpace(os.Getenv("RK_CONFIG_DIR"))`) when set — identical to `settings.Dir()`.
- Per `shll standards config-home`: MUST NEVER honor `$XDG_CONFIG_HOME` or `os.UserConfigDir()`. An unset `$HOME` (when `RK_CONFIG_DIR` is unset) returns an actionable error. Unit-tested to pin that `$XDG_CONFIG_HOME` cannot move `DefaultPath()`.

#### 1b. Schema (`version: 1`) & Closed-Set `Transport` Enum

```yaml
version: 1
hosts:
  - name: loom2
    url: https://hk-loom2.tail1234.ts.net
    canonical_url: https://hk-loom2.tail1234.ts.net
```

Go types:

```go
const StoreVersion = 1

type Transport string

const (
	TransportTailnet Transport = "tailnet"
	TransportHTTPS   Transport = "https"
	TransportHTTP    Transport = "http"
	TransportSSH     Transport = "ssh"
)

func ParseTransport(s string) (Transport, error)
func ClassifyTransport(origin string) Transport // *.ts.net -> tailnet, https -> https, http -> http

type Host struct {
	Name         string `yaml:"name" json:"name"`
	URL          string `yaml:"url" json:"url"`
	CanonicalURL string `yaml:"canonical_url,omitempty" json:"canonicalUrl,omitempty"`
}

type File struct {
	Version int    `yaml:"version"`
	Hosts   []Host `yaml:"hosts"`
}
```

#### 1c. Validation, Normalization & Self-Dedupe

- `NormalizeOrigin(raw string) (string, error)`:
  - Trims whitespace; parses via `url.Parse`.
  - Rejects empty strings, schemes other than `http`/`https`, empty `Hostname()`, embedded credentials (`u.User != nil`), or embedded whitespace/control characters.
  - Lowercases scheme and host, omits default ports (`:80` for `http`, `:443` for `https`), brackets IPv6 literals via `net.JoinHostPort` when a non-default port is present (or `[host]` without port), and strips path/query/fragment to yield a canonical bare origin (e.g. `HTTPS://HK-LOOM2.tail1234.ts.net:443/api/health` → `https://hk-loom2.tail1234.ts.net`).
- `ValidateOrigin(raw string) string`:
  - Strict check for persisted `url` and non-empty `canonical_url` values on the read and write paths: must parse cleanly as `http`/`https` with non-empty `Hostname()`, no `User`, no `RawQuery`, no `Fragment`, empty `Path` (`""`), and match `NormalizeOrigin(raw)`. Returns `""` when valid, or an actionable error message string.
- `ValidateName(name string) string`:
  - Reuses `validate.ValidateRemoteName(name)` (non-empty, ≤64 chars, no spaces/colons/periods/forbidden metacharacters, no leading `-`, no `/`) so names match the exact input-boundary posture of `remotes.yaml`.
- `DeriveName(health HealthInfo) (string, error)`:
  - Derives a default host name from `/api/health`: prefers `health.InstanceName` if non-empty, else the short hostname (first label before `.` of `health.Hostname`).
  - Sanitizes to satisfy `ValidateName` (lowercases/trims, maps whitespace/dots/invalid runs to `-`, strips leading/trailing `-`, caps at 64 chars); if still invalid or empty, returns an actionable error pointing to `--name`.
- `IsSelf(targetOrigin, targetCanonical, selfCanonical string, selfOrigins []string) bool`:
  - Compares normalized `targetCanonical` and `targetOrigin` against normalized `selfCanonical` and every normalized origin in `selfOrigins` (e.g. local daemon loopback origins). Returns `true` when any match, preventing a host from adding itself.

#### 1d. Store Operations (`Load`, `Save`, `Update`, Lookups)

- `Load(path string) (File, error)`:
  - Missing file (`os.ErrNotExist`) → empty version-1 `File{Version: 1}`.
  - Malformed YAML or `Version != StoreVersion` → error (never silently rewritten).
  - Strict read-path validation on every entry (`validateEntries`): validates `Name` (`ValidateName`), `URL` (`ValidateOrigin`), optional `CanonicalURL` (`ValidateOrigin` when non-empty), and rejects duplicate `Name` entries before any stored value can be used.
- `Save(path string, f File) error`:
  - Stamps `f.Version = StoreVersion`, validates all entries before writing, creates parent dir (`0o755`), and writes atomically via `fsatomic.WriteFile(path, data, 0o644)`.
- `Update(path string, fn func(*File) (bool, error)) (File, error)`:
  - Ensures parent dir (`0o755`), acquires exclusive sidecar lock via `fsatomic.AcquireLock(path+".lock", 5*time.Second, 25*time.Millisecond)`, loads fresh from disk (Constitution II — external writes win), invokes `fn(&f)`, and saves atomically when `changed == true`.
- File helpers:
  - `FindByName(name string) *Host`
  - `FindByURL(origin string) *Host` (matches normalized origin against `h.URL` or `h.CanonicalURL`)
  - `Find(nameOrURL string) *Host` (exact `Name` first, then `FindByURL`)
  - `Remove(name string) (File, bool)`

#### 1e. Health Probing & Concurrent Check (`Probe`, `CheckAll`)

- `ProbeTimeout = 5 * time.Second`; bounded body cap (`64 KiB`); no credentials; no redirect-following to other origins (`CheckRedirect` returns `http.ErrUseLastResponse` or refuses redirects).
- `HealthInfo`:
  ```go
  type HealthInfo struct {
      Status       string `json:"status"`
      Hostname     string `json:"hostname"`
      InstanceName string `json:"instanceName,omitempty"`
      CanonicalURL string `json:"canonicalUrl,omitempty"`
      OS           string `json:"os,omitempty"`
      Version      string `json:"version,omitempty"`
      Tunnel       int    `json:"tunnel,omitempty"`
  }
  ```
- `Probe(ctx context.Context, client *http.Client, origin string) (HealthInfo, time.Duration, error)`:
  - Sends `GET <origin>/api/health` under a 5 s bounded context, verifies HTTP `200` and `status == "ok"`, normalizes `CanonicalURL` if present (dropping invalid values safely).
- `CheckResult`:
  ```go
  type CheckResult struct {
      Name               string    `json:"name"`
      URL                string    `json:"url"`
      Transport          Transport `json:"transport"`
      Reachable          bool      `json:"reachable"`
      Version            string    `json:"version,omitempty"`
      CanonicalURL       string    `json:"canonicalUrl,omitempty"`
      StoredCanonicalURL string    `json:"storedCanonicalUrl,omitempty"`
      Drift              bool      `json:"drift"`
      LatencyMs          int64     `json:"latencyMs,omitempty"`
      Error              string    `json:"error,omitempty"`
  }
  ```
  - `Drift` is `true` when `Reachable == true`, `health.CanonicalURL != ""`, and normalized `health.CanonicalURL` differs from the stored `CanonicalURL` (or stored `URL` when `StoredCanonicalURL` is empty).
- `CheckAll(ctx context.Context, client *http.Client, targets []CheckTarget, maxConcurrency int) []CheckResult`:
  - Probes targets concurrently with bounded concurrency (default `8`), preserving input order in the returned slice.

---

### 2. Additive `version` Field on `GET /api/health` (`api/health.go`)

- Include `"version": s.version` in `handleHealth` when `s.version != ""` (omitted when empty).
- `s.version` is already seeded once at startup via `Server.SetVersion`. This gives `xk hosts check` and `POST /api/hosts/check` each peer's running version directly from `/api/health` with zero extra round-trips; older daemons that omit `version` decode cleanly as `""`.

---

### 3. CLI: `xk hosts` (`cmd/rk/hosts.go`, wired in `cmd/rk/root.go`)

Registered on `rootCmd` as `hostsCmd` (`Use: "hosts"`), conforming to `shll standards` (`principles`, `help-dump`, `config-home`): non-interactive, `outputSink` data-vs-chatter split (`--quiet`), `--json` envelope (`outputSink.Envelope` / `JSONError`), `usageArgs` on all child commands, exit codes `0` (success), `1` (operational), `2` (usage), and complete `Short`/`Long` help with examples. Package-level seams `hostsPathFn` (`hosts.DefaultPath`), `hostsHTTPClientFn`, and `selfHealthFn` keep unit tests network-free and filesystem-isolated.

#### Subcommands

1. **`hosts add <url> [--name NAME] [--no-probe] [--json]`**:
   - Normalizes `<url>` to bare origin (invalid URL / userinfo → exit 2 usage error).
   - Validates explicit `--name` via `hosts.ValidateName` (invalid → exit 2).
   - If `--no-probe` is set and `--name` is omitted → exit 2 usage error (`--no-probe requires --name <name>`).
   - Best-effort self identity check: probes local daemon `GET <resolveOrigin(ctx)>/api/health` under a short bounded timeout (1 s, fail-silent if local daemon is stopped) to obtain local `canonicalUrl`, plus checks against `resolveOrigin(ctx)` (and `localhost`/`127.0.0.1` loopback equivalence on the same port).
   - Unless `--no-probe`, probes `GET <origin>/api/health` (5 s timeout):
     - **Probe succeeds**: derives `name` from `instanceName` / `hostname` when `--name` was omitted; records normalized `canonical_url` when reported; checks `hosts.IsSelf` against both normalized `url` and `canonical_url` — if self, refuses with exit 1 (`refusing to add this host (<url>) to itself`).
     - **Probe fails**: if `--name` was explicit, emits a clear warning to stderr (`sink.Notef`) and saves with empty `canonical_url` (still refusing if normalized `url` matches self); if `--name` was omitted, fails with exit 1 and actionable hint (`pass --name <name> (or --no-probe --name <name>) to register while offline`).
   - Inside `hosts.Update`:
     - Idempotent re-add: if an entry already exists for the same normalized `url` (or `canonical_url`) and `--name` does not conflict with the existing name, updates `canonical_url` if newly discovered and succeeds (`existing: true`); if `--name` conflicts with the existing entry's name or a different host already owns `name`, fails with exit 1 and actionable hint.
     - Saves atomically before writing output.
   - Output:
     - Text (`sink.Dataf`): `Name:`, `URL:`, `Canonical:` (when set), `Transport:` labeled lines; notes/warnings to `sink.Notef` (suppressed by `--quiet`).
     - `--json`: `{"ok":true,"result":{"name":"...","url":"...","canonicalUrl":"...","transport":"...","probed":true,"existing":false,"warning":"..."}}`.

2. **`hosts list [--json]`**:
   - Reads `hosts.yaml` (`hostsPathFn`) and `remotes.yaml` (`remotesPathFn`); missing files are empty; read-only.
   - Unified view: `hosts.yaml` entries first (`tailnet` / `https` / `http`), followed by `remotes.yaml` SSH entries (`ssh`, URL = `Remote.Origin()`, target = `Remote.Target`).
   - Text output: `tabwriter` table (`NAME  TRANSPORT  URL  CANONICAL / TARGET`). When both stores are empty, prints concise guidance pointing to `hexokit hosts add <url>`.
   - `--json`: `{"ok":true,"result":{"hosts":[{"name":"...","url":"...","canonicalUrl":"...","target":"...","transport":"...","source":"hosts|remotes"}]}}`.

3. **`hosts remove <name> [--json]`**:
   - Removes `<name>` from `hosts.yaml` via `hosts.Update`.
   - If `<name>` is not in `hosts.yaml` but matches an entry in `remotes.yaml` → exit 1 with actionable hint `rk remote remove <name>` (and `hint` in JSON error envelope).
   - If `<name>` is in neither store → exit 1 (`unknown host "<name>"`, hint `rk hosts list`).
   - Output: text confirmation on stdout (`Removed host <name> (<url>)`), or `--json` `{"ok":true,"result":{"name":"...","url":"...","removed":true}}`.

4. **`hosts check [name...] [--json]`**:
   - With no positional args: probes all entries in `hosts.yaml` concurrently (`hosts.CheckAll`, 5 s per-host timeout, bounded concurrency 8). Empty store → exit 0 with empty table / `{"results":[]}`.
   - With `[name...]`: resolves each requested name against `hosts.yaml` first, then `remotes.yaml` (probing the SSH remote's local tunnel origin `http://127.0.0.1:<port>/api/health` with hint to `rk remote connect <name>` if unreachable). Any unknown name → exit 2 usage error naming the unknown host.
   - Output:
     - Text: `tabwriter` table (`NAME  TRANSPORT  STATUS  VERSION  DRIFT  URL`) reporting `reachable` / `unreachable`, version (`-` if absent), drift (`yes → <canonicalUrl>` / `-`), and URL (plus error detail when unreachable).
     - `--json`: verdict-bearing envelope (`sink.Envelope(payload, verdictErr)`) carrying `{"results":[...],"reachable":N,"unreachable":M}`.
   - Exit code: `0` if every checked host is reachable; `1` if any checked host is unreachable (worst check wins per Toolkit Principle 4; drift alone warns without failing reachability).

---

### 4. `--host <name|url>` Resolution Precedence (`cmd/rk/mcp_client.go`, `cmd/rk/root.go`)

- Update `resolveMCPHost` in `cmd/rk/mcp_client.go` to follow exact lookup order:
  1. Flag omitted → local daemon origin + `/mcp` (unchanged).
  2. Empty `--host ""` → usage error exit 2 (unchanged).
  3. Raw HTTP(S) URL (`strings.ContainsAny(raw, "/?#")`) → `parseMCPURL` (unchanged: `http`/`https`, non-empty host, no userinfo; empty or `/` path becomes `/mcp`, custom path preserved).
  4. Bare name lookup:
     - **Step 1 — `hosts.yaml`**: load via `hostsPathFn()` → `FindByName(raw)`. If matched → `mcpHost{kind: mcpHostDirect, hostName: h.Name, endpoint: h.URL + mcp.HTTPRoutePath}`. Unreachable hint: `check that the host is online and reachable (rk hosts check <name>)`.
     - **Step 2 — `remotes.yaml`**: load via `remotesPathFn()` → `Find(raw)`. If matched → `mcpHost{kind: mcpHostRemote, remoteName: r.Name, endpoint: r.Origin() + mcp.HTTPRoutePath}` (unchanged; unreachable hint stays `rk remote connect <name>`).
     - **Not found in either**: usage error (exit 2) listing sorted, deduplicated registered names across both stores (or `"no hosts or remotes are registered"` when both are empty) plus the example URL `mcpExampleURL(raw)`, with hint `rk hosts list`.
- Update `rootCmd`'s persistent `--host` flag help text in `cmd/rk/root.go` to mention host name, remote name, or HTTP(S) URL.
- Add `"hosts"` to `neverTools` in `internal/mcp/policy.go` (alongside `"remote"`) so `hosts` CLI verbs are excluded from MCP tool exposure.
- Update `docs/specs/mcp.md` to document the `hosts.yaml` → `remotes.yaml` → raw HTTP(S) URL lookup order and `hosts` in never-tools.

---

### 5. HTTP API (`api/hosts.go`, wired in `api/router.go`)

Uniform HTTP verb per Constitution IX (`GET` for reads, `POST` for all mutations). Injectable seams on `Server` (`hostsPathFn`, `remotesPathFn`, `hostsHTTPClient`) keep `api/hosts_test.go` completely isolated from `~/.config` and the real network.

- **`GET /api/hosts`**:
  - Returns `200` JSON:
    ```json
    {
      "self": {
        "hostname": "loom1",
        "instanceName": "Loom 1",
        "canonicalUrl": "https://hk-loom1.tail1234.ts.net",
        "version": "v3.25.0",
        "os": "linux"
      },
      "hosts": [
        {
          "name": "loom2",
          "url": "https://hk-loom2.tail1234.ts.net",
          "canonicalUrl": "https://hk-loom2.tail1234.ts.net",
          "transport": "tailnet",
          "source": "hosts",
          "readOnly": false
        },
        {
          "name": "buildbox",
          "url": "http://127.0.0.1:3100",
          "target": "sahil@buildbox",
          "transport": "ssh",
          "source": "remotes",
          "readOnly": true
        }
      ]
    }
    ```
  - `hosts` is always a JSON array (`[]`, never `null`). `self.canonicalUrl` reads `s.canonicalURL()`, `self.instanceName` reads `settings.Load().InstanceName`, `self.version` reads `s.version`, `self.hostname` reads `s.hostname`, `self.os` reads `runtime.GOOS`.
  - If `hosts.yaml` fails to load (corrupt YAML/validation error) → `500`. If `remotes.yaml` is missing → empty; if `remotes.yaml` is unreadable/corrupt, logs WARN and still returns `hosts.yaml` entries so a broken SSH file cannot break direct/tailnet hosts (graceful degradation).

- **`POST /api/hosts/add`**:
  - Request JSON: `{"url": "...", "name": "...", "noProbe": false}`.
  - Malformed JSON, invalid/missing `url`, invalid `name`, or `noProbe: true` with empty `name` → `400`.
  - Probes `GET <origin>/api/health` (5 s timeout) unless `noProbe: true`.
    - Probe failure with empty `name` → `502` with actionable error message (`could not reach <url>/api/health (...); provide a name to add while offline`).
    - Probe failure with explicit `name` → succeeds with `warning` string in response.
  - Self-dedupe against this daemon (`s.canonicalURL()` + loopback origin `http://127.0.0.1:<listenPort>` / `http://localhost:<listenPort>`) → `409 Conflict`.
  - Name collision with a different URL (or conflicting rename of an already-registered URL) → `409 Conflict`.
  - Idempotent re-add of same normalized URL → `200` (`existing: true`, updating `canonicalUrl` if newly probed).
  - Durable atomic save via `hosts.Update` before returning `200` (`{"host": {...}, "probed": bool, "existing": bool, "warning": "..."}`).

- **`POST /api/hosts/remove`**:
  - Request JSON: `{"name": "..."}`.
  - Malformed JSON or empty/invalid `name` → `400`.
  - Removes from `hosts.yaml` via `hosts.Update` → `200 {"removed": true, "name": "..."}`.
  - Found only in `remotes.yaml` → `409 Conflict` pointing to `rk remote remove <name>`.
  - Not found in either → `404 Not Found`.

- **`POST /api/hosts/check`**:
  - Request JSON: optional (empty body or `{}` checks all entries in `hosts.yaml`; `{"name": "loom2"}` or `{"names": ["loom2", "loom3"]}` checks the specified subset, resolving `hosts.yaml` then `remotes.yaml`).
  - Malformed JSON → `400`. Unknown requested name → `404`.
  - Runs `hosts.CheckAll` (5 s per-host timeout, bounded concurrency 8) and returns `200 {"results": [...]}`.

---

### 6. CLI Evidence (`app/backend/tests/demo/`)

Add a CLI demo command list `app/backend/tests/demo/hosts-store.demo` exercising `hosts add`, `hosts list`, `hosts check`, `--host <name>` dispatch via `hosts.yaml`, `hosts remove`, and `--json` / `--quiet` output, run via `just demo hosts-store --before` per Constitution § PR Evidence.

## Affected Memory

- `run-kit/hosts`: (new) Shared `hosts.yaml` store (`internal/hosts`), schema v1, origin normalization and read-path validation, atomic locked writes, `xk hosts` (`add`/`list`/`remove`/`check`) CLI, and self-dedupe/drift checking.
- `run-kit/api-and-sockets`: (modify) Document `GET /api/hosts`, `POST /api/hosts/{add,remove,check}`, and the optional `version` field on `GET /api/health`.
- `run-kit/mcp`: (modify) Document `--host` resolution order (`hosts.yaml` → `remotes.yaml` → raw HTTP(S) URL), `hosts` in `neverTools`, and updated unknown-host / unreachable diagnostics.
- `run-kit/remote-hosts`: (modify) Note cross-reference to `hosts.yaml` unified view in `xk hosts list` / `GET /api/hosts` and that `remotes.yaml` v1 remains untouched.
- `run-kit/configuration`: (modify) Note `~/.config/hexokit/hosts.yaml` alongside `config.yaml` under the fixed config root (`apphome.ConfigDir()` + `RK_CONFIG_DIR` test isolation).

## Impact

- **Packages created**:
  - `app/backend/internal/hosts/` (`store.go`, `probe.go`, `validate.go`, `*_test.go`)
  - `app/backend/cmd/rk/hosts.go` (+ `hosts_test.go`)
  - `app/backend/api/hosts.go` (+ `hosts_test.go`)
  - `app/backend/tests/demo/hosts-store.demo`
- **Packages modified**:
  - `app/backend/api/health.go` (+ `health_test.go`) — additive optional `version` field
  - `app/backend/api/router.go` — wire `GET /api/hosts` and `POST /api/hosts/{add,remove,check}` + test seams
  - `app/backend/cmd/rk/root.go` — register `hostsCmd`, update `--host` flag help text
  - `app/backend/cmd/rk/mcp_client.go` (+ `mcp_client_test.go`, `host_dispatch_test.go`) — `hosts.yaml` → `remotes.yaml` → URL resolution
  - `app/backend/internal/mcp/policy.go` (+ `policy_test.go`) — add `"hosts"` to `neverTools`
  - `docs/specs/mcp.md` — document `--host` lookup precedence and `hosts` never-tool
- **Untouched by design**: `internal/remote/` (`remotes.yaml` v1), `cmd/rk/url.go`, `app/frontend/`, `app/desktop/` (R4 and R5 consume these APIs and `hosts.yaml` in separate changes).
- **Verification**:
  - `just lint` (golangci-lint incl. exhaustive checks on `Transport`)
  - `just test-backend` (Go unit tests covering store validation, atomic/locked writes, `RK_CONFIG_DIR` / `$XDG_CONFIG_HOME` pinning, origin normalization, self-dedupe, collisions, offline `--name` / `--no-probe`, concurrent probes & drift detection, `--host` precedence `hosts.yaml` → `remotes.yaml` → URL, `neverTools`, `help-dump`, and HTTP handlers)
  - `just build`
  - `just demo hosts-store --before` (Before/After CLI transcripts)

## Open Questions

None — all architectural decisions are settled in `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` and both R3 intake items have clear, codebase-verified resolutions recorded in Assumptions below.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Store direct/tailnet hosts in `~/.config/hexokit/hosts.yaml` (`version: 1`) via `apphome.ConfigDir()` + `RK_CONFIG_DIR` test isolation, keeping `remotes.yaml` v1 and `rk url` untouched | Locked in plan Decisions table (`fab/plans/sahil/26-12-12-tsnet-remote-hosts.md`) and `shll standards config-home` (never honor `$XDG_CONFIG_HOME` or `os.UserConfigDir()`) | S:95 R:80 A:95 D:95 |
| 2 | Certain | Allow `xk hosts add <url>` to succeed with a stderr warning when the target is offline if `--name` is explicit, fail with actionable hint when offline and `--name` is omitted, and require `--name` with `--no-probe` | Matches plan R3 "Settle at intake" #1 proposal and Toolkit Principle 4 (fail fast with actionable errors rather than guessing poor names from IPs/URLs) | S:80 R:85 A:85 D:80 |
| 3 | Confident | Defer outbound `tsnet` dialing for tailscaled-less boxes to an optional follow-on (R3b) rather than shipping a loopback proxy seam in R3 | Inspected `internal/tailnet` and `api/`: `tsnet.Server.Dial` is not exposed and adding a loopback outbound proxy introduces a distinct SSRF/pivot security boundary; `mcpclient.Client.HTTPClient` already provides a clean seam to add R3b later with zero schema/CLI/API changes | S:70 R:85 A:80 D:70 |
| 4 | Certain | Add optional `"version"` (omitted when empty, from existing `Server.version`) to `GET /api/health` | Required by R3 `xk hosts check` ("reporting reachable / unreachable, version, and any `canonicalUrl` drift"); strictly additive, zero extra round-trips, backwards-compatible with older daemons | S:80 R:90 A:90 D:90 |
| 5 | Certain | Serialize `hosts.yaml` mutations with `fsatomic.AcquireLock` sidecar lock around load → modify → `fsatomic.WriteFile` | Honors Constitution II (external writes win, durable before acknowledged) across concurrent CLI and HTTP API writers using existing `internal/fsatomic` primitives | S:85 R:90 A:95 D:90 |
| 6 | Certain | Add `"hosts"` to `internal/mcp`'s `neverTools` alongside `"remote"` | Prevents remote MCP callers from mutating a daemon's local host list; matches the existing `"remote"` exclusion in `internal/mcp/policy.go` | S:80 R:90 A:90 D:90 |
| 7 | Certain | `xk hosts check` without args probes all `hosts.yaml` entries (named args resolve `hosts.yaml` then `remotes.yaml`'s local tunnel origin), returning exit 1 when any checked host is unreachable while emitting the full table or verdict-bearing `--json` envelope | Avoids spurious failures for intentionally disconnected SSH tunnels during bare `hosts check` while following Toolkit Principle 4 (worst-check-wins aggregation) and `outputSink.Envelope` precedent | S:75 R:85 A:85 D:75 |

7 assumptions (6 certain, 1 confident, 0 tentative, 0 unresolved).
