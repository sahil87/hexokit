# Built-in Tailscale (`tsnet`), Canonical Host Identity, and `Settings → Remote`

> Plan doc, written 2026-12-12 from a `/fab-discuss` session (branch `coasting-porpoise`, HEAD at
> `f9fe59c04`). Captures the design for giving every HexoKit host a stable, self-known canonical
> HTTPS URL via embedded `tsnet`, unifying remote host configuration in **Settings → Remote**, and
> replacing manual `tailscale serve` friction for new installs without breaking existing setups.
> "This repo" is hexokit; every step is here.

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
| Default `tsnet` hostname | `hk-<short-hostname>` when `tailscale.hostname` is unset; user can customize to any valid DNS label and rename live | Avoids colliding with the machine's own system `tailscaled` node (`loom2` vs `hk-loom2`) while remaining user-editable |
| Default access control on `tsnet` | Owner-only via `lc.WhoIs` (`caller.UserID == self.UserID`), opt-in `tailscale.allow_tailnet_members` | Safe by default even on shared/work tailnets; loopback listener stays untouched |
| Cert-gated readiness | Do not report `ready` or show Copy URL until Let's Encrypt HTTPS cert is provisioned | Prevents first-load TLS timeouts right after login (lesson from Rex) |
| Settings → Remote layout | Two sections: **This host (`{hostName}`)** (`scope="host"`) and **Other hosts** (`scope="app"` in Desktop Shell, `scope="host"` in browser); compact *Peers on `{hostName}`* under Section 1 only when Desktop Shell views a remote host | Matches existing `host` vs `app` scopes; avoids duplicating the host list when active == local; avoids needing a running local daemon |
| `remotes.yaml` & `rk url` | Keep `remotes.yaml` at schema v1 and `rk url` bind-derived; add sibling `~/.config/hexokit/hosts.yaml` v1 | Zero breakage for existing `rk remote` SSH tunnels and older binaries |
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

## Order & Fab Change Count

| # | Phase | Change | Depends on | Size |
|---|---|---|---|---|
| **R1** | Phase 1 (v1) | Embedded `tsnet` substrate, settings keys, `WhoIs`, SSE + `/mcp` origin + `canonicalUrl` | none | L |
| **R2** | Phase 1 (v1) | `xk tailscale` & `xk whoami` CLI + `xk doctor` row | R1 | M |
| **R3** | Phase 1 (v1) | Shared `hosts.yaml` store, `xk hosts` CLI, HTTP API & `--host` lookup | R1 (`canonicalUrl`) | M |
| **R4** | Phase 1 (v1) | `Settings → Remote` UI tab (web + mobile) + palette entries | R1, R3 | L |
| **R5** | Phase 1 (v1) | Desktop Shell `hosts.yaml` alignment, `runkitShell` bridge & `canonicalUrl` dedupe | R3, R4 | M |
| **R6** | Phase 2 (follow-on) | SSH bootstrap auto-install / `--tailscale` handoff / auto-add | R2, R3, R5 | M |
| **R7** | Phase 3 (deferred) | QR code shortcut (`xk whoami --qr` + Settings QR sheet) | R2, R4 + mobile app | S |

**Parallelism:** Once **R1** merges, **R2** and **R3** touch disjoint files and can run in parallel.
**R4** runs after R1 + R3, and **R5** finishes Phase 1.

**Counts:**
- **5 fab changes** to ship the complete Phase 1 (`tsnet` + `xk whoami` + Manual Mode + `Settings → Remote` + Desktop Shell sync).
- **+1 fab change** for Phase 2 (SSH bootstrap auto-add follow-on).
- **+1 fab change** for Phase 3 (deferred QR code shortcut once mobile app lands).

---

## Out of scope

- Automatic tailnet peer discovery / scanning (deliberately excluded — explicit modes only).
- Relay-based pairing without Tailscale (a Rex-style `relays.superlogical.com` service).
- Replacing `remotes.yaml` v1 or changing `rk url` away from loopback bind derivation.
- In-app outbound `tsnet` inside Electron for laptops without the Tailscale OS client (can be added
  later as a single `scope="app"` toggle in Section 2 if needed).
- Cross-machine Conductor leadership / outbox delivery (covered by `26-12-05-conductor.md`, which
  consumes `hosts.yaml` and `canonicalUrl` from this plan).
