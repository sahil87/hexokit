# Canonical Tab Identity — One Address Across Hosts, Workspaces, UI, CLI, MCP & Skills

> Plan doc, written 2026-12-14 from a `/fab-discuss` session (HEAD at `76fa2d1f8`). Captures the
> design for making a tab's **canonical HTTPS URL** (`https://hk-loom2.tail1234.ts.net/hexokit/12`)
> the single, globally unique, copy-pasteable tab identity across browsers, Desktop Shell, `xk` CLI,
> MCP, Operator, Conductor, and agent skills — built directly on the canonical host URL and shared
> `hosts.yaml` foundation shipped in `26-12-12-tsnet-remote-hosts.md` (R1–R6 merged).
>
> **Companion visual study:** [`docs/wiki/canonical-tab-identity-studies.html`](../../docs/wiki/canonical-tab-identity-studies.html)
> (interactive parser/router simulator, UI mocks, CLI transcripts, skill matrix).
>
> **Status (2026-12-14).** Ready to execute sequentially: **`T1 → T2 → T3 → T4`**. T1 and T2 depend
> only on R1–R5 (already merged on `main`). T3 can run right after T1 (and pairs cleanly with R8
> from `26-12-12-tsnet-remote-hosts.md`; none of T1–T4 are blocked on R9).
> "This repo" is hexokit; every step is here.

---

## Problem

Every HexoKit tab is uniquely identified by `(host, workspace, @N)`, and every host now has a
canonical HTTPS URL (`xk whoami` / `/api/health.canonicalUrl`), yet tab addressing remains fragmented
across every surface:

| Friction | On `main` today |
|---|---|
| Split 3-flag CLI ceremony | Targeting a remote or cross-workspace tab requires transcribing `--host loom2 -L hexokit @12` across three separate flags with different defaults depending on whether the caller is local, in tmux, or over MCP |
| `127.0.0.1` copy trap | Copying a URL from Desktop Shell or a local browser yields `http://127.0.0.1:6123/hexokit/12` — broken on your phone, broken for peers, and meaningless to remote Conductors — even though the daemon already knows its own `canonicalUrl` |
| No tab-level self-identity verb | `xk whoami` prints the host URL and `xk tab show` prints `@rk_win_*` options, but an agent inside a pane has no single command to print its own canonical tab URL |
| Unlinkable receipts & handoffs | `xk mux inventory`, `panes`, `tab new`, `riff`, `operator`, `conductor`, and `xk context save` return `{server, window_id, pane_id}` without a canonical URL, forcing agents and humans to assemble links manually |
| No jump-to-pasted-URL flow | Pasting a tab URL from Slack, Linear, or another agent into `⌘K` or clicking one inside Desktop Shell does not switch to the target host view and tab |

---

## Goal

```bash
# Self-identity inside any managed pane
xk tab url                                     # T1 → https://hk-loom2.tail1234.ts.net/hexokit/12
xk tab url --short                             # T1 → loom2/hexokit/@12
xk tab url --pane                              # T1 → https://hk-loom2.tail1234.ts.net/hexokit/12#%7

# Paste a canonical URL (or short form) verbatim into any mux/tab/board verb
xk mux send    https://hk-loom2.tail1234.ts.net/hexokit/12 "rebase onto main"     # T1
xk mux capture https://hk-loom2.tail1234.ts.net/hexokit/12 -l 60                  # T1
xk mux await   loom2/hexokit/@12 --until idle                                     # T1
xk tab note    hexokit/@12 "CI green, ready for review"                           # T1

# Receipts, context notes & notifications emit canonical tab URLs automatically
xk mux inventory --json                        # T2 → additive "url" per window/pane
xk context save                                # T2 → tab_url: https://…/{server}/{N}
Web Push / xk present --notify                 # T2 → canonical deep link for phones/tailnet

# UI: one-click copy & paste-to-jump everywhere
Top bar Link button · Row flyout · Mobile sheet · ⌘K Copy / Paste-to-Jump         # T3
Desktop Shell deep-link intercept → switches host view + navigates to /{s}/{N}    # T3

# Skills, Operator & Conductor speak canonical tab URLs fluently
xk skill · messaging · mux · conductor · operator · context · operator brief      # T4
```

**Core principles.**

1. **The canonical HTTPS URL *is* the primary tab identity.** `<canonicalUrl>/{server}/{N}` (with
   optional `#%P` pane fragment) requires zero new syntax, works as a real clickable link in
   browsers, Slack, Linear, GitHub, and Desktop Shell, and resolves identically on every tailnet
   device. Shorter slash forms (`[host/]{server}/@N`, `[host/]{server}/%N`) are accepted as typing
   sugar that expands to the same `(origin, server, target)` triple.
2. **`IsSelf` local fast-path.** When a canonical URL points to the caller's own machine
   (`hosts.IsSelf`), `xk` bypasses HTTP/MCP and runs directly against local tmux (`-L <server>`) —
   fast, zero network hop, and works even when pasting your own canonical URL.
3. **Fail closed on conflicts and MCP pivoting.** Combining a host/server-bearing target with a
   conflicting `--host` or `-L` flag exits `2` before any tmux or network call. Inside an MCP tool
   child (`RK_MCP_TOOL_CHILD=1`), any non-self target is rejected with exit `2`, preserving the
   existing no-transitive-hop security boundary.
4. **Zero breakage for local-only hosts and offline CLI.** When neither `tsnet` nor host
   `tailscale serve` is active, canonical URL emission degrades cleanly to
   `http://127.0.0.1:<port>/{server}/{N}` (from `rk url`). Local substrate forms (`@12`, `%7`,
   `hexokit/@12`) continue working with `rk serve` stopped.
5. **Live routable handle, not a historical permalink.** Within a live tmux server, `@N` survives
   tab renames, reorders, group moves, and daemon restarts; across `kill-server` + restore, tmux
   restarts IDs at `@0`. Durable work identity remains fab change IDs, git branches, and PR numbers.

---

## Decisions already taken (do not reopen at intake)

| Decision | Choice | Why |
|---|---|---|
| Primary tab identity format | Real canonical HTTPS URL: `<canonicalUrl>/{server}/{N}` (emit `/{server}/{N}` without `@`, matching SPA routes; accept `/{server}/{N}`, `/{server}/@N`, and `/{server}/%40N` on parse) | Clickable everywhere, zero custom scheme to teach humans or LLMs, directly matches `router.tsx`'s `urlSegmentToWindowId` contract and R1/R8's single `canonicalUrl` per host |
| Pane specificity in URLs | Optional URL fragment `#%N` (e.g. `https://hk-loom2.tail1234.ts.net/hexokit/12#%7`); omitted defaults to the tab's agent pane via existing `ResolveAgentPane` | Fragment is invisible to the SPA router and harmless in browsers, while giving CLI and agents exact split-pane targeting when a tab has multiple panes |
| Shorthand syntax in T1 | Ship both canonical URLs AND slash shorthand (`[host/]{server}/@N[/<surface>[/<n>]]`, `[host/]{server}/%N`) together in T1 | `@N`/`%N` is an unambiguous pivot; parser stays small and pure, and `hexokit/@12` is an immediate ergonomic win even on a single host |
| Unregistered remote HTTPS URLs in CLI target position | Follow `--host <url>` parity — allow any valid `http://` / `https://` origin (rejecting userinfo and malformed segments), whether or not it is listed in `hosts.yaml` | Tailscale `WhoIs` is the actual auth layer; lets a human or agent paste a peer's canonical URL and interact immediately without pre-registering in `hosts.yaml` |
| Top bar surfacing | **Yes — surface in the top bar** via a compact Copy-Link button in terminal mode (using `TOP_BAR_BUTTON*` sizing tokens and overflow degradation), **alongside** the sidebar row flyout `link` register, row context menu, `⌘K` palette (Copy + Paste-to-Jump), and mobile action sheet | Makes copying a tab's canonical URL one click from the active terminal without opening a flyout or palette |
| Package placement | Extend existing pure leaf package **`app/backend/internal/tabaddr`** (`Ref`, `ParseRef`, `FormatCanonicalURL`, `FormatShort`) rather than creating a second address-parser package | Keeps all tab-address grammar in one pure leaf package with zero tmux/I/O imports |
| Self-identity CLI verb | Add **`xk tab url [@N] [--short] [--pane] [-q] [--json]`**; keep `xk whoami` host-level and `rk url` bind-derived | Clean separation of concerns (host identity vs tab identity vs local daemon bind) |
| Local-only fallback for Copy Link | Emit `http://127.0.0.1:<port>/{server}/{N}` (or current `window.location.origin + "/{server}/{N}"` in browser) when `canonicalUrl` is empty | Always produces a valid, clickable URL even without Tailscale |

Everything under each step's **Proposed design** is a proposal: confirm or refine at that step's
intake.

---

## Phase Plan — 4 Sequential Fab Changes (`T1 → T2 → T3 → T4`)

### T1 — Pure `internal/tabaddr` extension, `xk tab url` & Universal CLI Target Resolution

**Goal.** One pure Go parser (`internal/tabaddr`) parses canonical tab URLs and `[host/]{server}/@N`
shorthand; `xk tab url` prints any tab's canonical URL; and every tab/pane CLI verb (`xk mux`,
`xk tab`, `xk board`) accepts canonical tab URLs and shorthand natively with an `IsSelf` local
fast-path, fail-closed flag conflict checks, and the `RK_MCP_TOOL_CHILD=1` no-pivot guard.

**Proposed design.**

1. **Extend pure leaf package `app/backend/internal/tabaddr/`:**
   - Keep `internal/tabaddr` free of tmux/HTTP/settings I/O (imports only stdlib, `internal/hosts`
     for `NormalizeOrigin` — or pure URL origin normalization helper so leaf order stays acyclic —
     `internal/layoutspec`, `internal/tmux` constants if already imported, and `internal/validate`).
   - Add `Ref` struct:
     ```go
     type Ref struct {
         Kind     RefKind // RefURL | RefHostShort | RefWorkspaceShort | RefBare
         Origin   string  // normalized "https://hk-loom2.tail1234.ts.net" (RefURL only)
         Host     string  // hosts.yaml lookup token (RefHostShort) or hostname (RefURL)
         Server   string  // tmux server name (validated via validate.ValidateServerName)
         WindowID string  // "@N" or ""
         PaneID   string  // "%N" or ""
         Surface  string  // "web" | "tty" | "code" | "gui" | ""
         Index    int     // 1-based web tab slot; 0 = absent
     }
     ```
     (`RefKind` as a named closed-set type with constants and `ParseRefKind`, per `code-quality.md`.)
   - `ParseRef(raw string) (Ref, error)`:
     - **URL arm** (`http://` or `https://`, case-insensitive): normalize origin via
       `hosts.NormalizeOrigin` (rejects userinfo, non-http(s), invalid ports, whitespace); require
       exact 2 path segments `/{server}/{window}` (no trailing extra segments, no query injection);
       validate `server` via `validate.ValidateServerName`; decode and validate `{window}` against
       `^@?[0-9]+$` → canonical `"@<N>"`; optional fragment `#%<N>` validated via
       `validate.ValidatePaneID`.
     - **Slash shorthand arm** (`[host/]{server}/(@N|%N)[/<surface>[/<n>]]`): locate the single
       pivot segment matching `^@[0-9]+$` or `^%[0-9]+$`; 0 segments before pivot → `RefBare`
       (delegates suffix to existing `Parse`); 1 segment before pivot → `RefWorkspaceShort`
       (`server`); 2 segments before pivot → `RefHostShort` (`host`, `server`); >2 segments before
       pivot → usage error. Validate `host` with `hosts.ValidateName` (or hostname check), `server`
       with `validate.ValidateServerName`, and any suffix after `@N` with existing `Parse` rules
       (pane `%N` forbids surface suffixes).
     - **Existing bare / exact tmux forms**: `@N[/<surface>[/<n>]]`, `%N`, and `=session:window`
       continue working without regression (`=session:window` handled at the `mux` target boundary
       just as today).
   - Pure formatters:
     - `FormatCanonicalURL(origin, server, windowID, paneID string) (string, error)` →
       `"<normalizedOrigin>/<server>/<N>[#<paneID>]"` (strips `@` from `windowID` in path).
     - `FormatShort(host, server, windowID, paneID string) string` →
       `"[<host>/]<server>/<@N|%N>"`.

2. **Shared CLI target resolver (`app/backend/cmd/rk/target_resolve.go`):**
   - Given `(cmd, rawTarget, explicitHost, explicitServer)`:
     1. Parse `rawTarget` with `tabaddr.ParseRef` (preserve `=session:window` passthrough for `mux`
        verbs). Malformed input → exit `2` (`usageError`) before any tmux or HTTP call.
     2. **Conflict checks (fail closed, exit 2):**
        - If target specifies a host (`RefURL` or `RefHostShort`) AND `--host` was explicitly set to
          a different resolved origin/name → exit `2` naming both.
        - If target specifies a workspace (`Server != ""`) AND `-L/--server` was explicitly set to a
          different server name → exit `2` naming both.
     3. **Host resolution & `IsSelf` fast-path:**
        - For `RefHostShort`, look up `ref.Host` in `hosts.yaml` (and `remotes.yaml` while R9 is
          unmerged), also checking self-name (`instance_name` / short hostname / `canonicalUrl`
          hostname). Unknown alias → exit `2` listing registered hosts (matching `resolveMCPHost`).
        - For `RefURL`, compare `ref.Origin` against local self origins via `hosts.IsSelf` (local
          daemon `/api/health` cached per CLI invocation with short bounded timeout ~1.5 s, plus
          loopback `127.0.0.1:<port>` / `localhost:<port>` / `[::1]:<port>` from `resolveOrigin`).
        - **If `IsSelf` is true:** run **locally** against tmux `-L <ref.Server>` with local target
          `ref.PaneID` (if set) or `ref.WindowID` (zero HTTP/MCP hop).
        - **If `IsSelf` is false:**
          - **MCP child guard:** if `startedAsMCPToolChild` (`RK_MCP_TOOL_CHILD=1`), return exit `2`
            (`"cross-host tab targets are not available inside an MCP tool call"`).
          - Otherwise dispatch through the existing `dispatchHost` / `mcpclient.Client` seam
            targeting `<resolvedOrigin>/mcp` with `-L <ref.Server>` and local target (`@N` or `%N`,
            plus surface/slot for `tab web`).
   - Wire into:
     - `xk mux`: `send`, `await`, `capture`, `kill`, `process` (`mux_send.go`, `mux_await.go`,
       `mux_capture.go`, `mux_kill.go`, `mux_process.go` — note `await --any` handles multiple
       same-host workspace targets cleanly; reject mixed-host `--any` with exit `2`).
     - `xk tab`: `show`, `layout`, `web add|rm|select|mv|ls`, `code set`, `color`, `mark`, `note`,
       `flair`, `owner`, `url` (`tab_*.go`, `owntab.go`).
     - `xk board`: `pin`, `unpin`, `reorder` (`board.go`).

3. **New CLI verb `xk tab url` (`app/backend/cmd/rk/tab_url.go`):**
   - Signature: `xk tab url [@N | <ref>] [-L <server>] [--short] [--pane] [-q] [--json]`
   - Default (no arg): resolves caller's own tab (`@N`), active pane (`$TMUX_PANE` → `%N`), and
     server (`callerContext()` in `owntab.go`).
   - Resolves host origin via bounded `/api/health` probe (`canonicalUrl` if non-empty, else
     `resolveOrigin(ctx)` local bind URL; degrades to `resolveOrigin(ctx)` when daemon is down so
     `xk tab url` never fails solely because `rk serve` is stopped).
   - Output contracts (Toolkit Principle 2 & 9):
     - Default stdout: `<origin>/<server>/<N>` (or `+ #<pane>` with `--pane`, or
       `[<host>/]<server>/@N` with `--short`).
     - `--json`: standard envelope `{"ok":true,"result":{"url":"…","short":"…","host":"…","canonical":bool,"server":"…","window":"@N","pane":"%P"}}`.
     - Exit codes: `0` ok, `1` operational (not in tmux and no target given, or unknown window), `2`
       usage.
   - Add `tab_url` (read-only) to `internal/mcp` `Table`? Keep read-only or note at intake (since
     `tab_show` + `inventory` will carry `url` in T2, `tab_url` over MCP is optional — decide at
     intake).

**Settle at intake.**

1. Whether `xk mux send <url> "msg"` without `--json` prints human-readable remote output when
   routed over `/mcp` (note `host_dispatch.go` currently requires `--json` on JSON-result verbs over
   `--host` — decide whether URL-dispatched remote calls inherit that rule or format the single
   human receipt line `delivered %7` from the MCP JSON envelope so `xk mux send <url> "hi"` works
   with zero extra flags!). **Proposed:** format the verb's standard human receipt line when
   `--json` is omitted, so pasting `xk mux send https://…/hexokit/12 "hi"` just works.
2. Whether `internal/tabaddr` imports `internal/hosts` (both are leaf packages; `internal/hosts` has
   no import on `tabaddr`) for `NormalizeOrigin` and `ValidateName`. **Proposed:** yes, one-way leaf
   dependency `tabaddr → hosts` so origin normalization has a single source of truth.

**Surfaces.**
- `app/backend/internal/tabaddr/{tabaddr.go,ref.go,ref_test.go}`
- `app/backend/cmd/rk/{target_resolve.go,target_resolve_test.go,tab_url.go,tab_url_test.go,host_dispatch.go,owntab.go,mux_send.go,mux_await.go,mux_capture.go,mux_kill.go,mux_process.go,tab_*.go,board.go}`
- `app/backend/cmd/rk/help_dump_test.go` (help-dump fixture updates if needed)

**Tests & evidence.**
- Go unit tests: `internal/tabaddr` (all accepted forms, round-trips, hostile URL rejections,
  pane fragments, surface bounds), `cmd/rk` (`target_resolve_test.go` covering `IsSelf` fast-path,
  remote `/mcp` dispatch against `httptest.Server`, `hosts.yaml` lookup, flag conflicts,
  `RK_MCP_TOOL_CHILD=1` rejection, offline daemon fallback, `xk tab url` plain/--short/--pane/--json).
- `just lint` + `just test-backend-race`.
- PR evidence per Constitution § PR Evidence: **CLI Before/After transcript** via
  `just demo <name> --before` (`app/backend/tests/demo/`).

---

### T2 — Canonical URLs in Receipts, `xk context save` & Push Notifications

**Goal.** Every machine-readable tab receipt, saved handoff context note, and out-of-band push
notification emits the canonical tab URL automatically so agents and humans always receive a
ready-to-use handle without making a second round trip.

**Proposed design.**

1. **Shared host-origin helper for CLI & daemon:**
   - Daemon side: `CanonicalOrigin()` on the API/daemon layer (reads live `tailnet.Manager.Status().CanonicalURL`,
     falling back to bind origin when empty — zero subprocess calls on hot paths, already cached by
     `tailnet.Manager`).
   - CLI side: bounded `resolveCanonicalOrigin(ctx)` helper (cached once per CLI invocation; probes
     local `/api/health` under 1 s timeout for `canonicalUrl`, falls back to `resolveOrigin(ctx)`).
2. **Additive `url` field on JSON receipts (100% backward-compatible):**
   - `xk mux inventory --json` (`cmd/rk/mux_inventory.go`): add `url` on each window/pane row.
   - `xk mux panes --json` (`cmd/rk/mux_panes.go`): add `url` on each pane row (tab URL, or with
     pane? Proposed: tab URL `<origin>/<server>/<N>` matching the tab identity; `pane_id` is already
     a sibling field).
   - `xk tab new --json` (`cmd/rk/tab_new.go`): add `url` to `{session, session_rung, window_id, pane_id, url}`.
   - `xk tab show [@N]` (`cmd/rk/tab_show.go`): include `url` and `short` in both human output and
     `--json`.
   - `xk riff --json` (`cmd/rk/riff.go`): add `url` on each entry in `windows[]`.
   - `xk operator --json` (`cmd/rk/operator.go`) & `xk conductor --json` (`cmd/rk/conductor.go`):
     add `url` to result JSON and emit the canonical URL (when available) on the human receipt's
     second line instead of `127.0.0.1`.
   - Because MCP tools proxy these exact CLI `--json` envelopes (`internal/mcp`), every MCP client
     (ChatGPT, Claude Desktop, peer Conductors) receives `url` automatically with zero schema drift.
3. **`xk context save` frontmatter (`internal/agentcontext/`, `cmd/rk/context_facts.go`):**
   - Add optional `tab_url` key to the version-1 YAML header struct (`TabURL string` with
     `yaml:"tab_url,omitempty"`), derived from caller's `($TMUX, $TMUX_PANE)` +
     `resolveCanonicalOrigin(ctx)` (omitted cleanly when outside tmux).
4. **Canonical deep links in Web Push & `xk present --notify` (`api/`, `internal/push/`, `cmd/rk/present.go`):**
   - Update `waitingPushURL(server, windowID)` and `present --notify` notification URL construction
     to prepend `canonicalUrl` when the daemon has a ready `canonicalUrl` (staying relative
     `/{server}/{N}` when local-only so same-origin browser SW behavior is untouched).
   - Verify Service Worker `notificationclick` handler (`app/frontend/public/sw.js` or equivalent)
     handles both relative `/{server}/{N}` and absolute `https://<canonicalUrl>/{server}/{N}`
     seamlessly (focusing an existing matching client window when origins match, or opening a new
     window otherwise).

**Settle at intake.**

1. On `xk mux inventory --json` / `panes --json`, verify whether `url` should stay omitted when the
   daemon is unreachable and `rk url` is only a heuristic, or always emit `<origin>/<server>/<N>`.
   **Proposed:** emit `<canonicalUrl>/<server>/<N>` when daemon reports `canonicalUrl`, else
   `<resolveOrigin>/<server>/<N>` (consistent with `xk tab url`).
2. Confirm `ServiceWorker` `notificationclick` matching logic when a desktop PWA is open at
   `http://127.0.0.1:6123` vs `https://hk-loom2.tail1234.ts.net`.

**Surfaces.**
- `app/backend/cmd/rk/{origin.go,mux_inventory.go,mux_panes.go,tab_new.go,tab_show.go,riff.go,operator.go,conductor.go,context_facts.go,present.go}`
- `app/backend/internal/agentcontext/`
- `app/backend/api/` (push URL builder) & `app/frontend/public/sw.js` (notification click check)

**Tests & evidence.**
- Go unit tests for every updated receipt schema (`--json` golden/struct assertions),
  `agentcontext` YAML round-trip with `tab_url`, and push URL canonicalization.
- `just lint` + `just test-backend-race`.
- PR evidence: **CLI Before/After transcript** via `just demo <name> --before`.

---

### T3 — UI Surfacing (Top Bar, Flyout, Palette Copy & Paste-to-Jump, Mobile) & Desktop Shell Deep-Link

**Goal.** Users can copy any tab's canonical URL in one click from the **top bar**, **row flyout**,
**row context menu**, **command palette**, or **mobile action sheet** (always emitting
`canonicalUrl` even when viewing `127.0.0.1`), and can **paste or click** any canonical tab URL or
`host/workspace/@N` address to jump straight to that tab — switching hosts in-place inside Desktop
Shell.

**Proposed design.**

1. **Shared pure TS module `app/frontend/src/lib/tab-ref.ts` (+ `tab-ref.test.ts`):**
   - Exact TypeScript twin of `internal/tabaddr`'s `ParseRef` + `FormatCanonicalURL` +
     `FormatShort`.
   - `buildCanonicalTabUrl({ canonicalUrl, windowOrigin, server, windowId })`: prefers
     `canonicalUrl` (from `SessionContext`'s `hello` / `tailscale.canonicalUrl`), falling back to
     `windowOrigin`, emitting `<origin>/{server}/{N}`.
   - `buildShortTabAddr({ hostName, server, windowId })`: emits `[<hostName>/]{server}/@N`.
   - `parseTabRef(input)`: parses canonical URLs (`https://…/{server}/{N}[#%P]`, `/{server}/@N`) and
     slash shorthand (`[host/]{server}/@N`, `[host/]{server}/%N`).
2. **Top Bar Copy-Link Button (`app/frontend/src/components/top-bar.tsx`, `top-bar-overflow-menu.tsx`):**
   - **Per settled user decision:** add a compact Copy-Link button in terminal mode right cluster
     (using the shared `TOP_BAR_BUTTON*` fixed-size token — 28×28 fine / 30×30 coarse — and
     participating in the existing overflow fold ladder so narrow viewports never wrap or crowd).
   - Icon: clean link glyph (`Link2` / `⧉`), tooltip `"Copy tab link (<canonicalUrl>/…)"`, click
     copies canonical URL via `lib/clipboard.ts` and triggers brief copied-checkmark + toast
     feedback (`Copied https://hk-loom2.tail1234.ts.net/hexokit/12`).
   - Also available in the top-bar overflow menu when folded on narrow viewports.
3. **Sidebar Row Flyout, Row Context Menu & Mobile Sheet (`sidebar/row-flyout-card.tsx`, `sidebar/registers.ts`, `sidebar/window-row.tsx`):**
   - Add a `link` register row in the row flyout card displaying the scannable short address
     (`loom2/hexokit/@12`) with an inline **Copy** button that copies the full canonical URL.
   - Add **Copy tab link** to the sidebar window row's right-click / action menu and to the mobile
     window action sheet.
4. **Command Palette (`app/frontend/src/components/command-palette.tsx` + `app.tsx`):**
   - Register two keyboard-first actions (Constitution V):
     - `Tab: Copy Canonical Link` (active terminal route)
     - `Tab: Copy Short Address` (`loom2/hexokit/@12`)
   - **Paste-to-Jump:** when the palette query parses via `parseTabRef(query)` as a URL or
     `[host/]{server}/@N`:
     - Inject a top-ranked synthetic action: **`Jump to <host> › <server> › @N`**.
     - **Same host** (`origin` matches `canonicalUrl` or `window.location.origin`, or no host given):
       navigates directly to `/{server}/{N}` via TanStack Router.
     - **Remote host in Desktop Shell:** resolves the host in `runkitShell.hosts` (matching
       `hosts.yaml` name, `url`, or `canonicalUrl`) and calls a new shell bridge verb
       `runkitShell.hosts.openPath(hostId, "/{server}/{N}")` to switch the window's host view and
       navigate in-place!
     - **Remote host in Browser:** opens `<canonicalUrl>/{server}/{N}` in a new tab (or navigates if
       same origin).
     - Unrecognized remote host alias → shows clear inline sub-label (`Unknown host "<name>" — add
       in Settings → Remote`).
5. **Desktop Shell Deep-Link Interception (`app/desktop/src/main.ts`, `preload.ts`, `window-open.ts`):**
   - Expose `hosts:open-path` (`{ hostId, path }`) on `runkitShell.hosts` (reusing the warm/cold
     view navigation plumbing from R5/R8: cold view loads `host.url + path`; warm view pushes a
     `hosts:navigate` event over preload so the SPA calls TanStack Router `navigate({ to: path })`
     without reloading the page or dropping WebSockets!).
   - In `window-open.ts` / external-link interception (`setWindowOpenHandler` / `will-navigate` on
     host views and terminal web links): when a clicked URL parses as a HexoKit tab URL whose origin
     matches a registered host in `hosts.json` / `hosts.yaml` (by `url` or `canonicalUrl`), route it
     internally via `openPath` instead of opening the OS external browser. Unregistered origins keep
     their existing external-browser behavior.

**Settle at intake.**

1. Exact slot of the top-bar Copy-Link button within the terminal right cluster (`Open · Split ·
   Link · Refresh · ⋯` vs right beside the center `Tab: <name>` heading) and its overflow-ladder
   priority. **Proposed:** in the right cluster beside Refresh (folds into the `⋯` menu on narrow
   widths; stays visible at standard desktop widths).
2. Whether `⌘⇧C` or another chord is bound to `Tab: Copy Canonical Link` (be careful not to clash
   with terminal copy!). **Proposed:** palette-registered without a colliding terminal chord first
   (user can rebind in Settings → Shortcuts).

**Surfaces.**
- Frontend: `app/frontend/src/lib/{tab-ref.ts,tab-ref.test.ts}`, `app/frontend/src/lib/shell.ts`,
  `app/frontend/src/components/{top-bar.tsx,top-bar-overflow-menu.tsx,command-palette.tsx}`,
  `app/frontend/src/components/sidebar/{row-flyout-card.tsx,registers.ts,window-row.tsx}`,
  `app/frontend/src/app.tsx`.
- Desktop Shell: `app/desktop/src/{main.ts,preload.ts,window-open.ts,hosts.ts}`.

**Tests & evidence.**
- Vitest unit tests (`tab-ref.test.ts`, `top-bar.test.tsx`, `row-flyout-card.test.tsx`,
  `command-palette.test.tsx`).
- Desktop `node --test` (`window-open.test.ts`, `hosts.test.ts` — canonical-URL match & route
  handoff).
- Playwright e2e (`app/frontend/tests/e2e/`) with Proves/Steps JSDoc comments + Electron e2e
  (`app/desktop/tests/e2e/`).
- PR evidence per Constitution § PR Evidence: **both** `just demo <name> --before` web recording
  (desktop + mobile) AND shell recording (`app/desktop/tests/demo/`), since the diff touches
  `app/desktop/src/` and `runkitShell`.

---

### T4 — Agent Skills, Operator Brief & Conductor Integration

**Goal.** Teach every agent role (ordinary pane agents, operators, and Conductors) to emit, quote,
and consume canonical tab URLs natively so human-to-agent and agent-to-agent coordination works with
zero manual flag translation.

**Proposed design.**

1. **Skill bundle & topic pages (`docs/site/skill.md`, `docs/site/skill/*.md`):**
   - `docs/site/skill.md` (*Where am I* + *Capabilities*): add `xk tab url` (with `-q` / `--short` /
     `--pane`) and state that canonical tab URLs are accepted directly by `xk mux` / `xk tab` /
     `xk board`.
   - `docs/site/skill/messaging.md`: add the **Paste-a-URL handoff pattern** (pass any canonical
     tab URL verbatim to `xk mux capture|send|await`; quote your own `xk tab url` when messaging a
     peer so they can reply directly).
   - `docs/site/skill/mux.md`: update target grammar section to list canonical tab URLs
     (`https://…/{server}/{N}[#%P]`) and slash shorthand (`[host/]{server}/@N`) alongside `%N`,
     `@N`, and `=session:window`.
   - `docs/site/skill/conductor.md`: update the Executions table convention and notifications to
     record and cite each execution's operator canonical tab URL; keep within the 150-line topic
     budget and pin with `TestSkillTopicCommandsResolve` / `TestConductorTopicRules`.
   - `docs/site/skill/operator.md`: teach the operator chat and headless runs to accept pasted tab
     URLs in user instructions and include worker canonical tab URLs in escalations/notifications.
   - `docs/site/skill/context.md`: document `tab_url` in saved handoff frontmatter.
   - `docs/site/skill/display.md`: note `xk present --notify` emits canonical URLs on tailnet hosts.
2. **Operator brief (`app/backend/internal/operator/brief.go`):**
   - Include each tracked pane item's canonical tab URL (when derivable from server + window ID +
     host `canonicalUrl`, else short `{server}/@N`) in the rendered brief item block so headless
     operator runs have ready-to-cite links for escalations and notifications.

**Settle at intake.**

1. Confirm all updated skill topic pages stay comfortably under the toolkit's topic line-budget
   tests (`skill_test.go`).

**Surfaces.**
- `docs/site/skill.md`, `docs/site/skill/{messaging,mux,conductor,operator,context,display}.md`
- `app/backend/internal/operator/` (brief rendering + tests)
- `app/backend/cmd/rk/skill_test.go` (command resolution & budget checks)
- `docs/specs/ui-state.md` (amend § Addressing Grammar for canonical URL + `[host/]server/@N`)

**Tests & evidence.**
- `go test ./cmd/rk/... ./internal/operator/...` (including `TestSkillTopicCommandsResolve` and
  brief shape snapshot tests) + `just lint`.
- CLI transcript via `just demo <name> --before` showing `xk skill messaging` / `xk operator brief`
  output changes.

---

## Order & Fab Change Count

| # | Step | Depends on | Size | Status |
|---|---|---|---|---|
| **T1** | Pure `internal/tabaddr` extension, `xk tab url` & universal CLI target resolution (`IsSelf`, `/mcp`, no-pivot) | R1–R5 (merged) | M | pending |
| **T2** | Additive `url` on JSON receipts, `tab_url` in `xk context save`, canonical deep links in push notifications | T1 | S–M | pending |
| **T3** | UI Copy Link (Top Bar, Flyout, Row Menu, Mobile), `⌘K` Copy + Paste-to-Jump, Desktop Shell deep-link routing | T1 *(pairs well after R8)* | M | pending |
| **T4** | Skill bundle & topics, Operator brief canonical URLs, `docs/specs/ui-state.md` grammar update | T1, T2 | S | pending |

**Execution order:** **`T1 → T2 → T3 → T4`** (sequential; T2 and T3 are mostly disjoint in files
after T1, so T2 → T3 is smooth with zero merge friction). None of T1–T4 are blocked by R9 (SSH
tunnel retirement); once R9 merges, `target_resolve.go`'s `remotes.yaml` fallback simply drops out
cleanly alongside `--host`'s fallback.

---

## Out of scope

- **Durable cross-restart tab UUIDs** — `@N` remains tmux's live window ID; durable work identity
  stays with fab change IDs, git branches, and PRs.
- **Custom OS URI scheme (`rk://` / `hexokit://`) registration** — real `https://` canonical URLs
  already work in browsers, phones, Slack, Linear, and Desktop Shell interception without OS-level
  protocol handler registration.
- **Outbound `tsnet` dialing from tailscaled-less containers (R3b)** — tracked separately under
  `26-12-12-tsnet-remote-hosts.md` (`docs/memory/run-kit/hosts.md` § Design Decisions); canonical
  URL remote dispatch automatically inherits it once R3b lands.
- **Replacing tmux's `=session:window` exact-match target** — kept intact on `xk mux` for backwards
  compatibility.
