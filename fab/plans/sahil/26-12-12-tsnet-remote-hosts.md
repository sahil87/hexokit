# Built-in Tailscale (`tsnet`), Canonical Host Identity, and `Settings → Remote`

> Plan doc, written 2026-12-12 from a `/fab-discuss` session (branch `coasting-porpoise`, HEAD at
> `f9fe59c04`), amended 2026-12-14 after live dogfooding of R1–R6 (`HEAD` at `20b8d915a`). Captures
> the design for giving every HexoKit host a stable, self-known canonical HTTPS URL via embedded
> `tsnet`, unifying remote host configuration in **Settings → Remote**, and replacing manual
> `tailscale serve` friction for new installs without breaking existing setups.
> "This repo" is hexokit; every step is here.
>
> **Status (2026-12-14).** **R1–R6 are merged on `main`** (#1363, #1364, #1365, #1366, #1368, #1377).
> **R7** remains deferred for a future mobile app. Two post-rollout changes — **R8** (single-address
> `*.ts.net` auto-switch, `Configure host`, `instance_name`-first default) and **R9** (retire SSH
> tunnels, move one-shot SSH bootstrap to `rk hosts bootstrap`) — are ready to execute sequentially
> (`R8 → R9`).

**Problem.** Connecting HexoKit hosts together (browser/phone access, Desktop Shell, `xk --host`,
and multi-machine Conductors) has been brittle because a HexoKit daemon has no single, stable
off-box address of its own:

| Friction | On main today |
|---|---|
| `tailscale serve` setup & drift | Users wire `tailscale serve` by hand; port changes (`3000` → `6123`), port-443 conflicts, forgotten `--bg`, and MagicDNS/HTTPS toggles break access silently |
| No canonical self-address | `rk url` returns the local bind (`http://127.0.0.1:6123`); `os.Hostname()` is non-routable; `internal/mcp` already probes `tailscale status --json` (`LiveTailnetIdentity`), but discards it everywhere outside `/mcp`'s Origin allowlist |
| Split host lists | Desktop Shell stores `<userData>/hosts.json` (viewer-only, often holding viewer-local `127.0.0.1:3100` tunnel origins), while CLI/Conductors only see SSH-only `~/.config/hexokit/remotes.yaml` |
| No unified remote UI | Tailscale setup has no Settings surface; adding a remote host by URL exists only in the Desktop Shell's welcome/titlebar, not in Settings or for peer Conductors |

---

## Goal

```
# Server (new box)
xk tailscale on                       R1/R2  joins tailnet via embedded tsnet, waits for HTTPS cert
xk whoami                             R2     https://hk-loom2.tail1234.ts.net

# Client (any other machine or Settings → Remote)
xk hosts add https://hk-loom2.tail1234.ts.net   R3  probes /api/health, saves to hosts.yaml
xk mux panes -L work --json --host loom2        R3  resolves hosts.yaml → remotes.yaml → URL
Settings → Remote (This host + Other hosts)     R4/R5  one UI across Desktop Shell & browser

# Follow-ons
rk remote connect user@box --tailscale          R6  SSH bootstrap auto-install + auto-add
xk whoami --qr  /  Show QR in Settings          R7  mobile shortcut (deferred for mobile app)
```

**Core principles.**

1. **Off by default; zero breakage for existing setups.** `tailscale.enabled` defaults to `false`.
   Users already running `tailscale serve`, `RK_HOST`/`RK_PORT`, `remotes.yaml`, Desktop
   `hosts.json`, or custom reverse proxies see zero change on upgrade. `rk url` remains strictly
   bind-derived so `rk remote connect` (`ssh <target> rk url`) never breaks.
2. **Explicit hosts only — no auto-discovery.** HexoKit does not scan tailnet peers to build a group.
   Hosts are connected via three explicit modes: (1) Manual mode (copy `xk whoami` URL into
   Settings → Remote or `xk hosts add`), (2) SSH bootstrap auto-install/auto-add (follow-on), and
   (3) QR code shortcut for mobile (deferred).
3. **One host list per machine, no running-daemon requirement.** Direct/tailnet hosts live in a
   plain file `~/.config/hexokit/hosts.yaml` (Constitution II). CLI, Conductors, Settings → Remote,
   and Desktop Shell all read/write the same file — Desktop Shell reads it directly from disk so
   thin Mac/Windows viewers and Dead-Host Recovery keep working even when no local daemon is running
   or installed.
4. **Aligned with shipped Settings Scopes.** Settings → Remote uses HexoKit's existing `scope="host"`
   and `scope="app"` model (`app/frontend/src/lib/settings-scope.ts`) rather than inventing a new
   "Local Host vs Active Host" nesting.

---

## Decisions already taken (do not reopen at intake)

| Decision | Choice | Why |
|---|---|---|
| Transport mechanism | Embed `tailscale.com/tsnet` in `rk`; binary size increase (~20–35 MB) is accepted | Eliminates `tailscale serve` setup, port-443 conflicts, root/sudo requirements, and works in bare containers/VMs without `tailscaled` |
| Auto-discovery | None (no tailnet peer scanning) | Explicit Manual / SSH-bootstrap / QR modes keep the model simple, predictable, and privacy-respecting |
| Default `tsnet` hostname | `hk-<name>` derived from `instance_name` first, falling back to `os.Hostname()` when `tailscale.hostname` is unset; user can customize to any valid DNS label and rename live | Avoids ugly OS names like `hk-dev-ws-sahil-03` when `instance_name` is `ws-03`, while avoiding collisions with the host's own system `tailscaled` node |
| Default access control on `tsnet` | Owner-only via `lc.WhoIs` (`caller.UserID == self.UserID`), opt-in `tailscale.allow_tailnet_members` | Safe by default even on shared/work tailnets; loopback listener stays untouched |
| Cert-gated readiness | Do not report `ready` or show Copy URL until Let's Encrypt HTTPS cert is provisioned | Prevents first-load TLS timeouts right after login (lesson from Rex) |
| Settings → Remote layout | Two sections: **This host (`{hostName}`)** (`scope="host"`) and **Other hosts** (`scope="app"` in Desktop Shell, `scope="host"` in browser); compact *Peers on `{hostName}`* under Section 1 only when Desktop Shell views a remote host | Matches existing `host` vs `app` scopes; avoids duplicating the host list when active == local; avoids needing a running local daemon |
| One address per host (`*.ts.net` auto-switch) | Every row in `Other hosts` shows strictly one URL and one `Copy` button. When a non-loopback `*.ts.net` host reports a different `*.ts.net` `canonicalUrl` and `GET <canonicalUrl>/api/health` succeeds from this client, auto-switch `url` in place (same `host.id`). Never auto-switch `LOCAL` (`127.0.0.1`) or custom non-`.ts.net` domains | Eliminates confusing dual-URL / dual-Copy rows when migrating `tailscale serve` → `tsnet` or renaming a `tsnet` node, without stranding offline/custom-domain hosts |
| Host row action (`Configure host`) | Replace `Switch` / `Open` in `Settings → Remote → Other hosts` with **`Configure host`**, switching to that host and landing directly on `?settings=remote` (in-place on warm Electron views, merged into `lastPath` on cold views, `<url>/?settings=remote` in browser) | Titlebar strip (`⌥⌘1–9`) already handles workspace switching; inside Settings → Remote, hopping host-to-host should stay in Remote settings |
| SSH connectivity vs bootstrap | **Retire SSH tunnels** (`rk remote`, `remotes.yaml`, `rk-remotes` tmux session, ports `3100–3199`, `HostEntry.remote`, SSH tunnel heal). **Keep one-shot SSH bootstrap → `tsnet`** as `rk hosts bootstrap <ssh-target>` + `Add via SSH` in Settings → Remote | Hosts connect via `tsnet`; SSH tunnels are rarely used and double the host-store/CLI/UI surface, whereas one-shot SSH bootstrap to enroll a new box into `tsnet` remains valuable |
| `rk url` | Remains strictly bind-derived (`http://127.0.0.1:<port>`) | Local daemon scripts and `rk doctor` still rely on it; off-box identity belongs to `xk whoami` |
| QR code mode | Deferred to Phase 3 (when a capable iOS/Android app exists) | QR code is just a mobile input shortcut for Manual mode |

Everything under each step's **Proposed design** is a proposal: confirm or refine at that step's
intake.

---

## Phase 1 — Built-in `tsnet` + Manual Mode (5 fab changes)

### R1 — Embedded `tsnet` substrate, settings keys & `WhoIs` guard

**Proposed design.**

- New package `internal/tailnet/` wrapping `tailscale.com/tsnet`:
  - State directory: `$XDG_STATE_HOME/hexokit/tsnet/` (`0700`, Constitution II asset carve-out beside
    `vapid.json` and `code-server/`).
  - Serves the daemon's existing chi router over `srv.ListenTLS("tcp", ":443")`, wrapped with a
    `WhoIs` middleware applied **only** to the `tsnet` listener (loopback/local listeners untouched).
    Default policy admits only callers matching the enrolled node's `UserID`; when
    `tailscale.allow_tailnet_members` is true (or on a tagged node), admits any tailnet-identified
    caller.
  - Explicit state machine: `off` | `starting` | `needs_login` (`authUrl`) | `needs_approval` |
    `tailnet_lock` (`lockCommand`) | `waiting_cert` | `ready` (`url`, `assignedHostname`, `account`,
    `tailnet`) | `error` (`message`, `hint`, `docsUrl`).
  - Cert-gated readiness: `ready` fires only once TLS cert issuance succeeds. Detects and surfaces
    specific hints for MagicDNS/HTTPS disabled (with Tailscale DNS settings link), Tailnet Lock
    (with exact copyable signing command), admin device approval, and hostname suffixing
    (`hk-box` → `hk-box-1`).
  - Fail-soft startup: if `tsnet` fails or Tailscale is unreachable, the local loopback daemon still
    starts and serves normally.
- Settings registry keys (`config.yaml`, `connectivity` category):
  - `tailscale.enabled` (bool, default `false`, **live** — toggling on `POST /api/settings` starts or
    stops the `tsnet` listener without restarting the daemon or dropping tmux sessions, matching
    `gui.enabled` and `openai_mcp.enabled`).
  - `tailscale.hostname` (string, default `""` → derived `hk-<short-hostname>`, DNS-label validated).
  - `tailscale.allow_tailnet_members` (bool, default `false`, live).
  - `tailscale.control_url` (string, default `""`, Headscale / self-hosted control server).
- Wire & `/mcp` integration:
  - `/ws/state` gains `event: tailscale` slot (same pattern as `event: gui` and `event: openai-mcp`).
  - `POST /api/tailscale/{login,logout,rename,retry}` (uniform POST per Constitution IX).
  - `/mcp` `OriginPolicy` dynamically includes `https://<assigned-fqdn>:443` while `tsnet` is ready
    (existing startup `LiveTailnetIdentity` derivation stays untouched when `tsnet` is off).
  - `GET /api/health` and SSE `hello` gain additive optional `canonicalUrl` (precedence: `tsnet`
    ready URL → detected active host `tailscale serve` URL → omitted when local-only).

**Settle at intake.**

1. Whether `tailscale.hostname` edits apply live via `SetHostname` or require `off` → `on` / rename
   endpoint. Proposed: apply live when already signed in.
2. Whether `rk` should detect active host `tailscale serve` pointing at the daemon's port (via
   `tailscale serve status --json` with bounded timeout) solely for `canonicalUrl` fallback and the
   coexistence status note. Proposed: yes, best-effort and fail-silent.

**Surfaces.** `app/backend/go.mod`, `internal/tailnet/`, `internal/settings/`, `internal/mcp/`
(dynamic origin hook), `api/` (`/api/health`, `/api/tailscale/*`, SSE hub `event: tailscale`),
`cmd/rk/serve.go`.

**Tests & evidence.** Backend-only change: unit tests for state machine, `WhoIs` guard (owner vs
member vs tagged), hostname validation/derivation, dynamic `/mcp` origin allowlist, and `/api/health`
`canonicalUrl` precedence — all seam-injected, no live Tailscale network required.

---

### R2 — `xk tailscale` & `xk whoami` CLI + `xk doctor` row

**Proposed design.**

- `xk tailscale` subcommand tree:
  - `on [--hostname NAME] [--auth-key-file FILE] [--control-url URL] [--allow-tailnet-members] [--json]`
    — enables `tailscale.enabled`, triggers start on the running daemon (or prints actionable hint
    if daemon is stopped), prints the login URL if enrollment is needed, waits for login + HTTPS
    cert, and prints the canonical URL. `--auth-key-file -` reads stdin (never a CLI flag value, so
    keys stay out of `ps`).
  - `off [--json]` — stops serving without signing out.
  - `logout [--json]` — signs out and clears enrolled node state.
  - `status [--json]` — reports current state, assigned FQDN, account, and transport details.
  - `rename <name> [--json]` — updates the tailnet DNS label live.
- `xk whoami [--json]`:
  - Prints this host's canonical URL (ready to copy/paste into another host's Settings → Remote or
    `xk hosts add`), MCP endpoint (`<canonical>/mcp`), display name, and transport
    (`tsnet` | `tailscale-serve` | `local-only`).
  - `rk url` stays **unchanged** (bind-derived) so `rk remote connect` and existing scripts never
    break.
- `xk doctor` row:
  - Verdict-neutral state row `tailscale` (after `mcp route`) summarizing `off` / `ready (<url>)` /
    `needs login` / `tailnet lock` / `host tailscale serve active`.
- Check command surface against `shll standards` (Constitution § Toolkit Standards) and update
  `help-dump` + skill topics.

**Settle at intake.**

1. Whether `xk whoami` should print only the bare canonical URL on stdout under `--quiet` (Principle
   9 data-vs-chatter) so scripts can do `url=$(xk whoami -q)`. Proposed: yes.
2. Whether `xk tailscale` verbs talk to the running daemon over HTTP (like `rk gui`) or mutate
   config + signal. Proposed: HTTP to the running daemon (matching `rk gui` / `openai-mcp` live
   reconciliation), with a clear hint to run `rk daemon start` when stopped.

**Surfaces.** `cmd/rk/tailscale.go`, `cmd/rk/whoami.go`, `cmd/rk/doctor.go`, `docs/site/skill/`,
`help-dump` fixtures.

**Evidence.** Before/After CLI transcripts via `just demo <name> --before`
(`app/backend/tests/demo/`).

---

### R3 — Shared host-list store (`hosts.yaml`), `xk hosts` CLI, HTTP API & `--host`

**Proposed design.**

- New package `internal/hosts/` managing `~/.config/hexokit/hosts.yaml` (schema `version: 1`):
  ```yaml
  version: 1
  hosts:
    - name: loom2
      url: https://hk-loom2.tail1234.ts.net
      canonical_url: https://hk-loom2.tail1234.ts.net
  ```
  - Atomic tmp-file-then-rename writes (`internal/fsatomic.WriteFile`, `0644`).
  - Strict read-path validation on every `Load` (valid `http`/`https` origin, no userinfo, valid
    host name — same input-boundary posture as `remotes.yaml`).
  - `remotes.yaml` v1 is **untouched**.
- CLI: `xk hosts`:
  - `add <url> [--name NAME] [--no-probe] [--json]` — normalizes to bare origin, probes
    `GET <url>/api/health` (5 s timeout) to auto-fill `name` (from `instance_name` / `hostname`) and
    `canonical_url`, refuses adding self when `canonical_url` matches this host, saves atomically.
  - `list [--json]` — unified table showing `hosts.yaml` entries alongside `remotes.yaml` SSH
    entries (labeled by transport: `tailnet` / `https` / `ssh`).
  - `remove <name> [--json]` — drops from `hosts.yaml` (for SSH entries, points to
    `rk remote remove <name>`).
  - `check [name...] [--json]` — concurrent bounded `/api/health` probes reporting reachable /
    unreachable, version, and any `canonicalUrl` drift.
- `--host <name|url>` resolution (`cmd/rk/host_dispatch.go`):
  - Lookup order: `hosts.yaml` → `remotes.yaml` → raw HTTP(S) URL. Existing `--host <ssh-remote>`
    calls keep working identically.
  - **Outbound `tsnet` dialing** (for hosts without system `tailscaled`, e.g. a Conductor inside a
    bare container): when targeting a `*.ts.net` URL and the local machine has `tsnet` active on its
    daemon, evaluate whether `--host` can dial through the local daemon's `tsnet` (or defer to a
    small R3b if not needed for v1).
- HTTP API (uniform POST per Constitution IX):
  - `GET /api/hosts` — returns merged view of `hosts.yaml` + read-only `remotes.yaml` entries +
    this host's `self` metadata.
  - `POST /api/hosts/add`, `POST /api/hosts/remove`, `POST /api/hosts/check` (single-host or all).

**Settle at intake.**

1. Whether `xk hosts add <url>` should still succeed with a warning when `--no-probe` is passed or
   the target is temporarily offline (if `--name` is supplied). Proposed: yes when `--name` is
   explicit; fail with actionable hint when offline and no `--name` was given.
2. Whether outbound `tsnet` dialing for tailscaled-less boxes ships in R3 or as an optional follow-on.
   Proposed: check at intake — if local daemon exposes a loopback-only connect/proxy seam or
   `tsnet` runs only on boxes with tailnet peers, size it explicitly before pulling it in.

**Surfaces.** `internal/hosts/`, `cmd/rk/hosts.go`, `cmd/rk/host_dispatch.go`, `api/hosts.go`,
`docs/specs/mcp.md` (host resolution order).

**Tests & evidence.** Go unit tests (validation, collision, self-dedupe, `--host` precedence, HTTP
handlers) + Before/After CLI transcripts via `just demo <name> --before`.

---

### R4 — `Settings → Remote` UI tab (web + mobile)

**Proposed design.**

- Add `remote: "Remote"` to `SettingsTab` in `app/frontend/src/components/settings-dialog.tsx`
  (single registry-driven Settings overlay, Constitution IV; URL-addressable via
  `?settings=remote`).
- Two sections anchored on HexoKit's shipped scope marks (`app/frontend/src/lib/settings-scope.ts`):
  1. **This host (`{hostName}`)** (`scope="host"`):
     - Built-in Tailscale switch (`tailscale.enabled`), Hostname input (`hk-<short-host>` default,
       shows assigned FQDN + suffix note on collision), live progress strip
       (`Signed in → Joined tailnet → HTTPS cert ready`), Sign-in link button (opens auth URL +
       Copy fallback for headless setups), actionable error cards (MagicDNS/HTTPS DNS settings link,
       Tailnet Lock signing command + Copy, admin approval), Canonical URL row + Copy, MCP endpoint
       row + Copy, Access control toggle (`Only my Tailscale account` / `Tailnet members`),
       collapsed Advanced (Control server URL, Sign out).
     - Quiet coexistence banner when `tsnet` is off and host `tailscale serve` is active.
     - Compact **Peers on `{hostName}`** subsection — rendered **only** inside Desktop Shell when
       viewing a **remote** host (hidden when active == local so the list is never duplicated), with
       a `+ Share from this computer` picker to push a local host onto the remote host's `hosts.yaml`.
  2. **Other hosts** (`scope="app"` in Desktop Shell; `scope="host"` in plain browser / phone):
     - `+ Add host` inline form: paste `xk whoami` URL → live `/api/health` probe shows resolved
       name + accent color → Save.
     - Unified host list (direct/tailnet from `hosts.yaml` + SSH from `remotes.yaml`): host color
       square, live reachability dot, transport badge (`tailnet` / `https` / `ssh` / `local`),
       **Open / Switch**, **Copy URL**, **Remove**.
- Command palette entries (Constitution V): `Settings: Remote`, `Remote: Copy canonical URL`
  (when canonical URL is present).

**Settle at intake.**

1. Tab order in the Settings rail (`General · Appearance · Agents · Remote · Shortcuts · All
   settings` vs right after `General`). Proposed: right after `Agents`.
2. Whether `Settings → General`'s existing read-only *MCP endpoint* row stays as-is or links to
   `Remote`. Proposed: keep it in `General` (no regression for existing muscle memory) and also
   surface the canonical MCP URL beside the canonical URL in `Remote`.

**Surfaces.** `app/frontend/src/components/settings-dialog.tsx`, new
`settings-remote-panel.tsx` (+ subcomponents), `session-context.tsx` (`event: tailscale` state),
`src/api/client.ts`, palette actions.

**Evidence.** `just demo <name> --before` web recording on both desktop and mobile viewports +
Playwright e2e spec (`app/frontend/tests/e2e/`) with Proves/Steps comments.

---

### R5 — Desktop Shell (`app/desktop`) `hosts.yaml` alignment & `canonicalUrl` identity

**Proposed design.**

- Share `~/.config/hexokit/hosts.yaml` directly on disk from `app/desktop/src/hosts.ts`:
  - Desktop Shell reads and writes `~/.config/hexokit/hosts.yaml` directly (Node fs, atomic
    tmp-file-then-rename) — **no running local daemon required**, preserving the thin Mac/Windows
    viewer model and Dead-Host Recovery.
  - `<userData>/hosts.json` retains viewer-only UI metadata (`lastPath`, `accentColor`, `activeId`,
    host order for `⌥⌘1–9`, `remote` linkage) keyed/joined by origin/canonical identity. On first
    launch after upgrade, existing non-loopback `hosts.json` URL entries seamlessly populate
    `hosts.yaml` without losing any existing entry or window state.
- `runkitShell` preload bridge additions:
  - Expose local machine's host list read/add/remove/switch to the SPA so **Settings → Remote →
    Other hosts** (`scope="app"`) always reflects and mutates this computer's host list regardless
    of which remote host tab is currently active.
- `canonicalUrl` awareness:
  - When a view connects to `http://127.0.0.1:<port>` (local daemon) and `/api/health` / `hello`
    reports `canonicalUrl: "https://hk-macbook.tail1234.ts.net"`, the shell associates that
    canonical identity with the local entry so users cannot accidentally add their own machine a
    second time and can copy the canonical URL from any view.

**Settle at intake.**

1. File-watch vs refresh-on-focus for external `xk hosts add` edits made in a terminal while
   Desktop Shell is open. Proposed: re-read `hosts.yaml` on window focus + when opening Settings →
   Remote / Host Hub (no long-lived fs watcher needed, fits Constitution II).
2. Exact join key between `hosts.yaml` and `hosts.json` viewer metadata when a user renames a host
   or changes its URL. Proposed: normalized origin, falling back to `canonical_url`.

**Surfaces.** `app/desktop/src/hosts.ts`, `main.ts`, `preload.ts`, `welcome/welcome.ts`,
`app/frontend/src/components/settings-remote-panel.tsx` (shell bridge consumer).

**Tests & evidence.** `node --test` unit tests in `app/desktop/src/hosts.test.ts`, Electron e2e spec
under `app/desktop/tests/e2e/`, and `just demo <name> --before` **shell recording**
(`app/desktop/tests/demo/`) per Constitution § PR Evidence (diff touches `app/desktop/src/` and
`runkitShell`).

---

## Phase 2 — Follow-on: SSH Bootstrap Auto-Install & Auto-Add (1 fab change)

### R6 — `rk remote` SSH bootstrap → `tsnet` handoff & auto-add

**Proposed design.**

- Extend `rk remote connect <ssh-target>`:
  - After bootstrapping/updating `rk` and starting the remote daemon, probe `ssh <target> xk whoami --json`.
  - If the remote already has a `canonicalUrl` (ready `tsnet` or `tailscale serve`), offer/register
    that direct URL in `hosts.yaml` (no permanent `ssh -L` tunnel needed when direct tailnet access
    succeeds).
  - Add `--tailscale` flag on `rk remote connect <target> --tailscale` to invoke `xk tailscale on`
    on the remote box during bootstrap (relaying the login URL locally, waiting for cert readiness),
    then auto-add the resulting `canonicalUrl` to local `hosts.yaml`.
  - Boxes without Tailscale keep the existing `remotes.yaml` + `ssh -L` tunnel path unchanged.
- Surface an **Add via SSH** option inside **Settings → Remote → Other hosts** (when running in
  Desktop Shell or viewing the local host), streaming progress through the existing `rk remote`
  CLI seam.

**Surfaces.** `internal/remote/`, `cmd/rk/remote.go`, `app/desktop/src/remote-host.ts`,
`settings-remote-panel.tsx`.

**Evidence.** CLI demo transcript (`just demo <name> --before`) + web and shell demo recordings.

---

## Phase 3 — Deferred: QR Code Shortcut (1 fab change, gated on mobile app)

### R7 — QR code pairing shortcut (`xk whoami --qr` + Settings QR sheet)

**Proposed design.**

- `xk whoami --qr` renders a terminal QR code encoding **only** the canonical HTTPS URL (zero
  credentials; auth comes from Tailscale `WhoIs`).
- Settings → Remote adds a **Show QR** button beside the Canonical URL row (and optionally a paged
  carousel of this host + saved hosts once the mobile app consumes it).
- Mobile app camera scanner pre-fills the exact same Manual-mode Add-host flow from Phase 1.

**Gate.** Do not schedule until a capable iOS/Android client exists to scan it.

---

## Phase 2b — Post-Rollout Polish & SSH Tunnel Retirement (2 fab changes: R8 → R9)

Live dogfooding of R1–R6 uncovered three sharp UX roughnesses (turning on `tsnet` on an existing
`tailscale serve` host left two unlabeled URLs + two identical `Copy` buttons on the same row;
clicking `Switch` inside `Settings → Remote` kicked the user out of Settings onto a random terminal;
and default `tsnet` hostnames ignored `instance_name`) plus the decision to retire SSH-tunnel
connectivity now that hosts connect over `tsnet`, while preserving one-shot **Add via SSH**
bootstrap.

### R8 — Single-address `*.ts.net` auto-switch, `Configure host` & `instance_name`-first default

**Goal.** Every host row in `Settings → Remote → Other hosts` shows strictly **one address** and
**one `Copy`** button; migrating a tailnet host from `tailscale serve` to built-in `tsnet` (or
renaming its `tsnet` hostname) auto-updates `url` in place once verified reachable; `Switch` /
`Open` becomes **`Configure host`** landing on `?settings=remote`; and unset `tailscale.hostname`
derives `hk-<name>` from `instance_name` before falling back to `os.Hostname()`.

**Proposed design.**

1. **Reachability-gated `*.ts.net → *.ts.net` auto-switch (Desktop Shell + Backend + CLI):**
   - **Eligibility rule (pure helper, shared semantics in Go `internal/hosts` and TS `app/desktop/src/hosts.ts`):**
     - Applies **only** when the entry is **non-loopback**, **non-SSH** (`remote` empty/absent),
       `url` has a `.ts.net` hostname, reported `canonicalUrl` has a `.ts.net` hostname, and
       `normalize(canonicalUrl) !== normalize(url)`.
     - **Never** auto-switches `LOCAL` (`127.0.0.1` / `localhost` / `[::1]`) — local entries keep
       dialing loopback, retaining `canonicalUrl` silently behind the scenes for self-dedupe and
       the *Share from this computer* picker.
     - **Never** silently switches a non-`.ts.net` custom domain (e.g. `https://rk.company.com`) —
       those keep a quiet inline drift notice (`Canonical URL: <url>`) with an explicit opt-in
       **Use this URL** button (which probes `canonicalUrl/api/health`, then updates `url` in place
       via `hosts:set-url` / `POST /api/hosts/update-url`).
   - **Reachability gate before mutating:**
     - Whenever a check/ping (`hosts:check` in `app/desktop/src/main.ts`, `POST /api/hosts/check` in
       `app/backend/api/hosts.go`, `xk hosts check` in `app/backend/cmd/rk/hosts.go`, or host
       connect/ping in `main.ts`) sees an eligible `*.ts.net → *.ts.net` change, **probe
       `GET <canonicalUrl>/api/health` from this client first** (same bounded `HEALTH_TIMEOUT_MS` /
       5 s timeout).
     - Only if that probe returns `200 OK` (and valid health JSON) does it update the entry's `url`
       to `canonicalUrl` **in place** — preserving the Desktop Shell `host.id`, `name`, `lastPath`,
       `accentColor`, and `⌥⌘1–9` order, and syncing both `<userData>/hosts.json` and
       `~/.config/hexokit/hosts.yaml` atomically (`url: <canonicalUrl>`, `canonical_url: <canonicalUrl>`).
     - **Do not yank an open view mid-session:** if a Desktop Shell window currently has a live
       `WebContentsView` for that `host.id`, update the stored `url` without forcibly reloading the
       active terminal; the new URL takes effect on next view creation / reload.
     - If the reachability probe to `canonicalUrl` fails, leave `url` untouched and report the
       unswitched drift in the check result.

2. **One address + one `Copy` per row (`app/frontend/src/components/settings-remote-other-hosts.tsx`):**
   - Remove the second unlabeled `<code>{distinctCanonicalUrl}</code>` line and the duplicate
     second `<CopyValueButton>` (`Copy | Copy`) on every host row.
   - Each row displays **only `item.url`** and **one `Copy`** button (`Copy URL for ${item.name}`).
   - On non-`.ts.net` custom domains where `check.drift` is true and auto-switch did not apply,
     show one compact inline notice with an explicit **Use this URL** button.
   - Keep `canonicalUrl` on `LOCAL` entries silently in data so self-dedupe and *Share from this
     computer* (`settings-remote-this-host.tsx` / `settings-remote-panel.tsx`) continue to share
     the local host's `canonicalUrl` instead of `127.0.0.1`.

3. **`Switch` / `Open` → `Configure host` landing on `?settings=remote`:**
   - Rename the row action button in `settings-remote-other-hosts.tsx` to **`Configure host`**
     (both Desktop Shell and browser).
   - **Browser mode:** links to `<safeOpenUrl>/?settings=remote` (`target="_blank"`).
   - **Desktop Shell mode:** extend `hosts:switch` (or add `hosts:configure`, keeping `hosts:switch`
     back-compatible) so clicking **`Configure host`** switches the window to that host **and opens
     `Settings → Remote` directly**:
     - **Cold view (`created === true` in `attachHostView`):** build the target route by taking
       `host.lastPath ?? "/"` and setting/merging search param `settings=remote` (preserving the
       underlying terminal pathname so closing Settings reveals the host's last workspace).
     - **Warm view (`created === false` in `attachHostView`):** do **not** reload the SPA or drop
       terminal WebSockets — send a shell→SPA push event (`hosts:open-settings` with
       `{ tab: "remote" }`) via `runkitShell` preload so the target view opens its Settings overlay
       to `Remote` in-place (updating `?settings=remote`).
     - Titlebar host squares and `⌥⌘1–9` / `⌥⌘←/→` remain unchanged (they still restore workspace
       `lastPath` without opening Settings).

4. **`instance_name`-first default for `tailscale.hostname` (`internal/tailnet/` + `cmd/rk/serve.go`):**
   - Add `InstanceName` to `tailnet.ManagerOptions` (or a `DefaultHostnameFrom(instanceName, osHostname string) string` helper) and pass `cfg.InstanceName` from `setupTailscale` in `cmd/rk/serve.go`.
   - When `tailscale.hostname` is empty, derive `hk-<sanitized>` from `instance_name` first if it
     sanitizes to a non-empty DNS label; otherwise fall back to `os.Hostname()`, then `hk-host`.
   - **Live safety rule:** changing `instance_name` in Settings while `tsnet` is **already running /
     enrolled** MUST NOT silently rename an already-enrolled live tailnet node (only applies when
     `tsnet` is off / pre-enrollment, or as the unset default placeholder; explicit rename still
     goes through `tailscale.hostname` / `xk tailscale rename`).

**Settle at intake.**

1. Whether `POST /api/hosts/update-url` (for custom-domain opt-in *Use this URL*) is exposed on both
   browser and Desktop Shell (`hosts:set-url` already exists via `servers:set-url` in `preload.ts`).
   Proposed: yes, wire `POST /api/hosts/update-url` for browser and reuse/expose `hosts:set-url`
   for shell.
2. Whether `xk hosts check` auto-switches eligible `*.ts.net → *.ts.net` entries by default (printing
   `updated url -> <canonicalUrl>` in chatter/JSON) or requires a flag. Proposed: auto-switch by
   default after probing `canonicalUrl` 200 OK (same rule everywhere, zero divergence between CLI
   and UI).

**Surfaces.**
- Backend: `app/backend/internal/tailnet/{validate.go,manager.go}`, `app/backend/cmd/rk/serve.go`,
  `app/backend/internal/hosts/{probe.go,store.go}`, `app/backend/api/hosts.go`,
  `app/backend/cmd/rk/hosts.go`.
- Desktop Shell: `app/desktop/src/{hosts.ts,main.ts,preload.ts}` (warm + cold `?settings=remote`
  navigation, reachability-gated auto-switch in `hosts:check` & ping paths).
- Frontend: `app/frontend/src/components/{settings-remote-other-hosts.tsx,settings-remote-panel.tsx}`,
  `app/frontend/src/lib/shell-bridge.ts` (or equivalent `runkitShell` wrapper),
  `app/frontend/src/app.tsx` (handle `hosts:open-settings` push event).

**Tests & evidence.**
- Go unit tests (`tailnet` `instance_name`-first derivation + no live-rename on `instance_name` edit,
  `hosts` auto-switch eligibility + reachability gate + custom-domain no-auto-switch).
- Vitest (`settings-remote-panel.test.tsx`: single URL + single `Copy`, `Configure host` label and
  invocation, custom-domain opt-in drift button).
- Desktop `node --test` (`hosts.test.ts`: in-place URL update preserving `id`/`lastPath`/`accentColor`
  and order; `lastPath` + `?settings=remote` route merging).
- Playwright e2e + Electron e2e (`app/frontend/tests/e2e/`, `app/desktop/tests/e2e/`).
- PR evidence per Constitution § PR Evidence: **both** `just demo <name> --before` web recording
  (desktop + mobile) AND shell recording (`app/desktop/tests/demo/`), plus CLI transcript if
  `xk hosts check` output changes.

---

### R9 — Retire SSH tunnels & move one-shot SSH bootstrap under `rk hosts`

**Goal.** Remove the SSH tunnel subsystem (`rk remote`, `~/.config/rk/remotes.yaml`, `rk-remotes`
tmux session, local ports `3100–3199`, `HostEntry.remote`, Desktop Shell SSH tunnel heal) so
HexoKit has **one host store (`hosts.yaml`)** and **one host CLI (`rk hosts`)**, while keeping
**one-shot SSH bootstrap → `tsnet`** as `rk hosts bootstrap <ssh-target>` and **Add via SSH** in
`Settings → Remote`.

**Proposed design.**

1. **Move one-shot SSH bootstrap → `tsnet` into `internal/hosts/` + `rk hosts bootstrap <ssh-target>`:**
   - Extract the fixed-literal, `BatchMode=yes`, PATH-prefixed SSH runner and bootstrap steps from
     `internal/remote/{ssh.go,connect.go}` into `internal/hosts/bootstrap.go` (preserving Constitution
     I: `exec.CommandContext` with timeouts, argv slices, `ValidateSSHHost` / leading-`-` guard,
     never string-interpolating user input into remote commands).
   - Flow of `rk hosts bootstrap <ssh-target> [--name NAME] [--json]`:
     1. Validate `<ssh-target>` strictly.
     2. Probe `rk --version` over SSH; install `rk` if missing (`curl -fsSL https://shll.ai/install | sh -s -- run-kit`), or upgrade if remote is older than local (never downgrade; dev builds skip).
     3. Ensure remote daemon is running (`rk daemon start`).
     4. Probe `rk whoami --json` on the remote. If it already has a ready off-box `canonicalUrl`,
        use it directly.
     5. Otherwise invoke `rk tailscale on` on the remote (streaming progress + Tailscale sign-in
        URL to local stderr/progress callback, waiting for login + cert readiness), then read the
        resulting `canonicalUrl`.
     6. Probe `<canonicalUrl>/api/health` locally (best-effort; register with a non-fatal warning if
        this machine isn't currently on the tailnet) and save the entry directly into
        `~/.config/hexokit/hosts.yaml` (refusing self-registration).
     7. **No `remotes.yaml` write, no `ssh -L` tunnel, no `rk-remotes` tmux window, no local port
        allocation.** If Tailscale enrollment fails or is cancelled, fail cleanly with an actionable
        error (no tunnel fallback).
   - Stream progress lines to stderr (dropped under `--quiet`) and emit canonical URL / JSON
     envelope on stdout (`outputSink`, Principle 9).

2. **Rewire Desktop Shell's `Add via SSH` onto `rk hosts bootstrap`:**
   - Update `app/desktop/src/main.ts` (`hosts:connect-ssh`) and a slim `app/desktop/src/ssh-bootstrap.ts`
     (replacing `remote-host.ts`) to invoke `rk hosts bootstrap <target> --json` (or labeled lines),
     stream stderr progress via `hosts:ssh-progress`, and register the resulting direct `.ts.net`
     URL in `hosts.json` + `hosts.yaml` (no `remote` field).
   - In `Settings → Remote → Other hosts`, keep the **`Add via SSH`** button/form — remove the
     `Enable built-in Tailscale` checkbox since `tsnet` enrollment is now the sole mode of SSH
     bootstrap (always-on, zero tunnel option).

3. **Retire the SSH tunnel subsystem cleanly across backend, Desktop Shell, frontend, and docs:**
   - **Backend CLI & packages:**
     - Delete `app/backend/cmd/rk/remote.go` and `remote_test.go` (remove `remoteCmd` from `root.go`
       and `"remote"` from `neverTools` if obsolete — check `internal/mcp` `neverTools` tests!).
     - Delete `app/backend/internal/remote/` (all files — after moving bootstrap helpers into
       `internal/hosts/`).
     - Remove `remotes.yaml` reads/fallback from `cmd/rk/hosts.go`, `api/hosts.go`,
       `cmd/rk/mcp_client.go` / `host_dispatch.go` (`--host` now resolves `hosts.yaml` → raw URL),
       and `cmd/rk/daemon_restart.go` (drop `rk-remotes` tunnel capture/reconnect on `--full`).
     - Remove `PORTPOLICY_TUNNEL_START` / `PORTPOLICY_TUNNEL_END` (`3100–3199`) from
       `app/backend/internal/portpolicy/ports.env` and `portpolicy.go`, and update `rk ports` +
       `help-dump` + `docs/site/skill/` + tests.
     - Remove any dead `rk-remotes` session constants/helpers (`internal/daemon/jobs.go`,
       `internal/validate/validate.go`, `internal/tmux/tmux.go` — keep anything still shared).
   - **Desktop Shell (`app/desktop/`):**
     - Delete `app/desktop/src/remote-host.ts` and `remote-host.test.ts` (keep only the slim
       bootstrap parser if extracted).
     - Remove `ensureRemoteConnected` / SSH tunnel heal from `app/desktop/src/main.ts` and
       `remotes.yaml` merge logic from `app/desktop/src/hosts-yaml.ts`.
     - **Back-compat on existing `<userData>/hosts.json`:** stop writing `remote` on `HostEntry`.
       When loading an older `hosts.json` that still contains legacy `remote`-tagged loopback
       entries (`http://127.0.0.1:3100–3199` with `remote` set), drop/ignore those stale tunnel
       entries cleanly without corrupting or emptying the rest of `hosts.json` (and never crash
       if `~/.config/rk/remotes.yaml` is still sitting on disk — simply ignore the unused file).
     - Update `welcome/welcome.ts` / `welcome.html` if it has a legacy SSH tunnel tab/path (keep
       direct URL + local daemon, and wire any SSH welcome entry through the new bootstrap path or
       remove the tunnel-only path cleanly).
   - **Frontend (`app/frontend/`):**
     - Remove `transport === "ssh"` handling, `readOnly` `rk remote remove <name>` hints, and
       SSH-tunnel copy from `settings-remote-other-hosts.tsx`, `settings-remote-panel.tsx`,
       `settings-remote-this-host.tsx`, and `src/api/client.ts`.
   - **Docs / Memory (during hydrate):**
     - Retire `docs/memory/run-kit/remote-hosts.md` (add tombstone row to
       `docs/memory/_shared/removed-domains.md` per repo convention) and update cross-references in
       `configuration.md`, `desktop-shell.md`, `mcp.md`, `daemon-lifecycle.md`, `toolkit-standards.md`,
       and `fab/project/context.md`.

**Settle at intake.**

1. Exact verb name: `rk hosts bootstrap <ssh-target>` vs `rk hosts add --ssh <ssh-target>`.
   Proposed: `rk hosts bootstrap <ssh-target>` (clearer help, cleaner args/flags than overloading
   `add <url>` with mutually exclusive `--ssh` vs `<url>`).
2. Whether `app/desktop/src/welcome/` keeps an SSH bootstrap option alongside Add URL or directs
   SSH bootstrap exclusively to `Settings → Remote → Add via SSH`. Proposed: check `welcome.ts`
   at intake — if welcome currently has an SSH form, rewire it to `hosts:bootstrap-ssh` or simplify
   to URL-only + Settings → Remote.
3. Verify `internal/mcp` `neverTools` prefix list (`"remote"`) — check whether keeping or removing
   `"remote"` breaks `Resolve` (it should be removed once `remoteCmd` is gone, if `Resolve` checks
   or keeps it as a dead prefix).

**Surfaces.**
- Backend: `app/backend/internal/hosts/bootstrap.go`, `app/backend/cmd/rk/{hosts.go,remote.go(del),root.go,daemon_restart.go,mcp_client.go,host_dispatch.go}`,
  `app/backend/api/hosts.go`, `app/backend/internal/remote/(del)`,
  `app/backend/internal/portpolicy/{ports.env,portpolicy.go}`, `app/backend/internal/daemon/jobs.go`,
  `app/backend/internal/validate/validate.go`, `docs/site/skill/`.
- Desktop Shell: `app/desktop/src/{hosts.ts,hosts-yaml.ts,main.ts,preload.ts,remote-host.ts(del),ssh-bootstrap.ts,welcome/*}`,
  `app/desktop/tests/e2e/ssh-tailscale-handoff.spec.ts`.
- Frontend: `app/frontend/src/components/settings-remote-*.tsx`, `app/frontend/src/api/client.ts`,
  `app/frontend/tests/e2e/settings-remote-ssh.spec.ts`.

**Tests & evidence.**
- Backend: unit tests for `internal/hosts/bootstrap.go` (ssh argv literals, PATH prefix, version
  skew, whoami reuse, `tailscale on` handoff, self-dedupe, failure without tunnel fallback),
  `--host` resolution, `rk ports`, `help-dump`, `just lint`, `just test-backend-race`.
- Desktop: `node --test` (legacy `hosts.json` with `remote` field degrades cleanly; bootstrap
  output parsing), Electron e2e.
- Frontend: Vitest + Playwright e2e (`settings-remote-ssh.spec.ts` updated for bootstrap-only flow).
- PR evidence per Constitution § PR Evidence: **CLI Before/After transcript** (`just demo <name> --before`
  showing `rk hosts bootstrap`, `rk hosts --help`, `rk ports`, absence of `rk remote`), **web
  recording** (desktop + mobile), and **shell recording** (`app/desktop/tests/demo/`).

---

## Order & Fab Change Count

| # | Phase | Change | Depends on | Size | Status |
|---|---|---|---|---|---|
| **R1** | Phase 1 (v1) | Embedded `tsnet` substrate, settings keys, `WhoIs`, SSE + `/mcp` origin + `canonicalUrl` | none | L | **merged** (#1363) |
| **R2** | Phase 1 (v1) | `xk tailscale` & `xk whoami` CLI + `xk doctor` row | R1 | M | **merged** (#1364) |
| **R3** | Phase 1 (v1) | Shared `hosts.yaml` store, `xk hosts` CLI, HTTP API & `--host` lookup | R1 (`canonicalUrl`) | M | **merged** (#1365) |
| **R4** | Phase 1 (v1) | `Settings → Remote` UI tab (web + mobile) + palette entries | R1, R3 | L | **merged** (#1366) |
| **R5** | Phase 1 (v1) | Desktop Shell `hosts.yaml` alignment, `runkitShell` bridge & `canonicalUrl` dedupe | R3, R4 | M | **merged** (#1368) |
| **R6** | Phase 2 | SSH bootstrap auto-install / `--tailscale` handoff / auto-add | R2, R3, R5 | M | **merged** (#1377) |
| **R8** | Phase 2b (polish) | Single-address `*.ts.net` auto-switch, `Configure host` (`?settings=remote`), `instance_name`-first default | R5, R6 | M | **pending** |
| **R9** | Phase 2b (cleanup) | Retire SSH tunnels (`rk remote`, `remotes.yaml`, `3100–3199`) & move one-shot SSH bootstrap to `rk hosts bootstrap` | R8 | L | **pending** |
| **R7** | Phase 3 (deferred) | QR code shortcut (`xk whoami --qr` + Settings QR sheet) | R2, R4 + mobile app | S | deferred |

**Execution order for remaining work:** **R8**, then **R9** (sequential — both touch
`settings-remote-other-hosts.tsx`, `app/desktop/src/hosts.ts`, `app/desktop/src/main.ts`, and
`api/hosts.go`).

---

## Out of scope

- Automatic tailnet peer discovery / scanning (deliberately excluded — explicit modes only).
- Relay-based pairing without Tailscale (a Rex-style `relays.superlogical.com` service).
- Changing `rk url` away from loopback bind derivation.
- In-app outbound `tsnet` inside Electron for laptops without the Tailscale OS client (can be added
  later as a single `scope="app"` toggle in Section 2 if needed).
- Cross-machine Conductor leadership / outbox delivery (covered by `26-12-05-conductor.md`, which
  consumes `hosts.yaml` and `canonicalUrl` from this plan).
