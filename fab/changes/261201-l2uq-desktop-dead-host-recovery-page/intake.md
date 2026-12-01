# Intake: Desktop Dead-Host Recovery Page

**Change**: 261201-l2uq-desktop-dead-host-recovery-page
**Created**: 2026-12-01

## Origin

Synthesized from a conversational discussion + design review with the user, who approved the design and said "proceed". Dispatched promptless (`/fab-proceed` create-new prefix step, `{questioning-mode} = promptless-defer`): no questions were asked; would-be questions are recorded as deferred Unresolved rows in `## Assumptions`.

> Desktop dead-host recovery page — start the daemon, switch hosts, or fix the address.
>
> In the Electron desktop shell (`app/desktop/`), when a host's main-frame load fails, `main.ts` loads the shell-owned interstitial (`app/desktop/src/interstitial/interstitial.{html,ts}`) into the failed host view. The user reported this as a really bad UX for someone opening HexoKit when the local daemon isn't running: a card "can't reach http://127.0.0.1:3000 · Check that the host is running, then retry. · If the address changed, use Edit Host in the titlebar host switcher. · [Retry]".
>
> Approved design — one recovery page in three parts: (1) Fix it, (2) Or open another host, (3) This host. Merge the recovery page into the welcome page as a "recover" mode, retiring the separate interstitial page.

**Reproduction** (macOS Parallels VM — HexoKit desktop v3.24.0, rk v3.23.10, daemon stopped, two saved hosts "This Mac" + "buildbox"):

- Saved host `http://127.0.0.1:3000` while `rk url` returns `http://127.0.0.1:6123` → identical to the reported screenshot (the "url" variant, Retry only).
- Saved host `:6123` → the correct "local" variant with "Start HexoKit" — but no way to reach `buildbox` from the page.

**Design study**: `/private/tmp/claude-501/-Users-sahil-code-sahil87-hexokit-worktrees-jade-viper/86f1b47e-d421-4029-92d5-f971888e7142/scratchpad/study/dead-host-recovery-studies.html` (self-contained, 189 KB, two embedded screenshots; sections: 1 Today, reproduced · 2 What's wrong · 3 Proposal: one recovery page + Copy per failure · 4 Decisions). `template.html` beside it is the same study with `__IMG_A__`/`__IMG_B__` image placeholders — the built `dead-host-recovery-studies.html` is the one to move. The scratchpad is session-scoped and may be cleared; this change moves the study into `docs/wiki/` (see § Docs) so it survives.

## Why

**The pain**: the first thing a user sees when they open HexoKit with the local daemon down is a dead end. The page names a URL, says "check that the host is running", offers Retry, and points at a control ("Edit Host in the titlebar host switcher") that does not exist on that page. There is no way to start the daemon (for the most common stale-port case), no way to go to another saved host, and no way to fix or remove the broken registration without the SPA — which is exactly what failed to load.

**Root causes found** (verified in code during intake):

1. **BUG — local classification is exact-match only.** `interstitialKindFor` (`app/desktop/src/main.ts` ~L925) returns `"local"` only when `host.url === localDaemonOrigin()` (the `rk url` result, 30 s cached); the loopback fallback (`isLoopbackOrigin`: `localhost` / `127.*` / `[::1]`) applies only when `rk url` is unavailable. A loopback host on a stale port — `:3000` is the pre-rename `portpolicy.DaemonLegacy`; the daemon default is now `6123` — falls through to `"url"`, so the user never sees Start.
2. **BUG — the url variant's hint is unreachable.** `interstitial.ts` ~L239 sets `els.hint.textContent = "If the address changed, use Edit Host in the titlebar host switcher."` — but the titlebar host switcher is drawn by the SPA, the thing that failed to load. The interstitial's titlebar is an empty static draggable band.
3. **GAP — no route to other saved hosts.** The `servers:*` bridge is gated by `isHostsSender` → `isAllowedNavigation` (welcome URL + registered origins), so the interstitial (a different file:// URL) cannot call `servers:list`/`servers:switch`.
4. **GAP — Edit address / Remove unreachable.** `servers:set-url` and `servers:remove` / `servers:remove-confirmed` exist but are reachable only from the SPA strip or the native Hosts menu.
5. **GAP — nothing prevents recurrence.** After a reboot the daemon is down; `rk daemon autostart on` exists (LaunchAgent on macOS / systemd user unit on Linux) but the app never offers it (`docs/memory/run-kit/daemon-autostart.md` L111: "Desktop app: it does not expose the switch").
6. **SIDE FINDING — memory is wrong about the packaged userData dir (verified).** `docs/memory/run-kit/desktop-shell.md` § Startup Routing (L115) says userData keys on `productName` → `HexoKit`, and § Installation (L637) says Linux user data is `~/.config/HexoKit`. In fact Electron's `app.getName()` reads the **packaged app's `package.json`** — electron-builder's `productName: HexoKit` lives only in `app/desktop/electron-builder.yml` and is NOT injected into the asar's `package.json` (no `extraMetadata.productName`). Verified on this Mac: `/Applications/HexoKit.app/Contents/Resources/app.asar` → `package.json` has `"name": "hexokit-desktop"` and no `productName`; `~/Library/Application Support/HexoKit` does not exist; `~/Library/Application Support/hexokit-desktop/hosts.json` does. The e2e harness already knows this (`app/desktop/tests/e2e/_shell.ts` L8–9: userData `<configHome>/hexokit-desktop/`). Consequence — a **latent real bug**: the legacy carry-forward (`main.ts` ~L3446, `join(dirname(userDataDir()), "Run Kit")`) points at a sibling that never existed for packaged installs; the pre-rename packaged userData was `run-kit-desktop` (package `name` before #1067 `fdfec9d4`). So the carry-forward/retire pair has always been a no-op in shipped builds. (On this Mac a `~/Library/Application Support/run-kit-desktop` dir exists without a `hosts.json`.)

**If not fixed**: every user whose daemon is down after a reboot — or whose saved host predates the port rename — hits a dead end on launch, and the only escapes are the native menus. The design also keeps two near-identical shell pages (welcome + interstitial) drifting apart, which is how the interstitial fell behind in the first place.

**Why this approach**: merging into the welcome page (rather than extending the interstitial) reuses what welcome already has — the hosts list, the This Mac start flow, the SSH + URL add forms, and `servers:*` permission — so there is one shell page to maintain. Cost: welcome's state count multiplies, so recover mode keeps the add forms folded until asked.

## What Changes

### 1. Recover mode on the welcome page (retire the interstitial)

- On a main-frame load failure, main loads `welcome.html?recover=…` (exact query shape is an implementation choice — e.g. `?recover=<hostId>`) **into the failed host view** (per-window per-host `WebContentsView`), instead of `interstitial.html?host=…&kind=…`.
- Retire `app/desktop/src/interstitial/interstitial.{html,ts}`, the `INTERSTITIAL_PATH`/`INTERSTITIAL_URL` constants, `isInterstitialUrl`, `isInterstitialSender`, the `interstitial:retry` channel, and the preload `__interstitial` bridge group; update `app/desktop/package.json`'s `compile` script, which copies `['welcome','interstitial']` HTML into `dist/` (drop `interstitial`). These are shell-owned (not the SPA's `servers:*` contract), so renaming/removing channels carries no web-SPA skew.
- Welcome remains the window-owned underlay in its normal mode; recover mode is the same page loaded in a host view. The page branches on the `recover` query param for layout only — **all facts that drive privileged behavior come from main**.

**Invariants that MUST survive the merge** (today's interstitial invariants):

- **Kind is derived main-side** from the registered view entry (`findViewByWebContentsId(views, event.sender.id)` → `hostForView`), never from renderer query input. The query may carry display hints at most; a new main-side query channel (e.g. `recover:state`) returns the host's name/origin/kind/failure variant to the page.
- **Privileged handlers resolve (window, host) from `event.sender`**, never from a renderer-supplied host id, for every "this host" action (retry, start/restart, re-point, edit address, remove).
- **`viewLoadFailed` survives the file:// commit** so `reloadFailedView` still fires after start/heal (`connectLocalHost`'s activate branch relies on it). The `did-navigate` handler currently keys on `isInterstitialUrl(url)` (`applyLoadFlag({ kind: "did-navigate", isInterstitial })`, `stopInterstitialHealthPoll`) — it must key on "is the recover page" instead.
- **`routeForView` / `captureLastPathForView` origin guards** keep the shell page out of window titles, `windows.json`, and `lastPath` (they already guard on expected origin; confirm the welcome URL in a host view is excluded).
- **Main's per-view 3 s `/api/health` poll + heal reload stays** (`startInterstitialHealthPoll`, `INTERSTITIAL_HEALTH_POLL_MS`, today skipped for `"remote"` kind), retargeted at the recover page URL.
- **Sender gates — no privilege widening for host-origin pages.** Because recover mode is served from `WELCOME_URL`, `isWelcomeSender` and `isHostsSender` (via `isAllowedNavigation`'s `WELCOME_URL` prefix) now pass for a page living inside a host view. The implementer MUST audit every `welcome:*`, `daemon:*`, `remote:*`, `servers:*` handler for the window-owned-welcome assumption (e.g. `welcome:cancel` → `showActive(win)`, `welcome:add-host` → `switchToHost(senderWindow)`), and `isDaemonSender` must keep today's rule for the in-view case: daemon actions from a recover page are allowed only when main classifies that view's host as this-machine (the old `isInterstitialSender` + `interstitialKindFor === "local"` check). Host-origin (http) pages gain nothing: they never match `WELCOME_URL`, and the recover page is only ever loaded by main via `loadURL` after a real failure.

### 2. Classification — extract an electron-free decision module

Extract the failure classification and copy/variant selection into a new electron-free module (pattern: `local-daemon.ts`, `strip.ts`, `badge.ts`, `host-cycle.ts`), e.g. `app/desktop/src/recover.ts` + `recover.test.ts` (node `--test` over compiled `dist/`). Inputs: the host (`url`, `remote`), `process.platform`, the `rk url` origin (or null), and the probed daemon status (`{installed:false}` | `stopped` | `wedged` | `running`). Output: the variant.

- **Any loopback origin** (`localhost` / `127.x` / `[::1]`) on **darwin/linux** classifies as **this machine**, regardless of port (decision 2). Remote (`host.remote` non-empty) → SSH. Everything else, and every host on **win32**, → URL.
- Within this-machine: not installed → `not-installed`; saved origin ≠ `rk url` origin → `stale-port` (with `daemonRunning` flag selecting the "Use :6123" label); saved origin == `rk url` and stopped → `stopped`; wedged → `wedged`.
- `interstitialKindFor`'s exact-match rule (root cause 1) is replaced by this module; `isDaemonSender`'s in-view check uses the same classification.

### 3. Page layout — one recovery page in three parts

1. **Fix it** — one primary action for this failure (copy table below).
2. **Or open another host** — the saved hosts **except the failed one**, rows styled like the welcome page's "Your Hosts" rung (accent bar, name, dimmed origin); clicking switches via `switchToHost`. Each row carries a **reachability dot** from ONE main-side `/api/health` ping per host when the page opens — 2 s timeout, done in main like `welcome:test-host` (the renderer is CSP-locked, no fetch): **hollow dot while pending, green answering, dim not answering**. No re-pinging. Then **"+ Add a host…"**, which unfolds the welcome page's SSH and URL add forms (**folded by default**; SSH form suppressed on win32 as today). With no other hosts the heading becomes **"Or add a host"**.
3. **This host** — **"Edit address"** (inline URL field → `servers:set-url`-equivalent, then **"Save and retry"**) and **"Remove <name>"** (confirmed; uses the existing removal tail `removeHostEverywhere`; the window falls to the next host / welcome per the existing per-window fallback). Footer hint: **"⌥⌘← ⌥⌘→ also switch hosts"** on darwin; **"Alt+PageUp Alt+PageDown also switch hosts"** on win32/linux — derived from `host-cycle.ts`'s accelerator table (`Alt+Cmd+Left/Right` mac; `Alt+PageUp/PageDown` win/linux), not hard-coded twice.

Edit-address notes: `servers:set-url` today destroys every view of the host (`destroyHostViews`) — the recover page lives in one of those views, so the recover-mode variant must re-attach/load the new origin in the sender's window after the write (the "Save and retry" semantics), rather than leaving the window on a destroyed view. SSH-tunnel hosts refuse set-url today ("This host's URL is managed by its SSH connection") — Edit address is hidden (or disabled with that reason) for SSH hosts.

### 4. Copy per failure (approved, verbatim)

**Naming decision**: say **"the HexoKit daemon"**, never bare "HexoKit" (the user is looking at HexoKit). "Server" is rejected (it already means a tmux server in HexoKit). "Daemon" matches the app's Daemon menu and `rk daemon start`.

| Variant | Headline | Ident / detail | Primary | Secondary / extras |
|---|---|---|---|---|
| This Mac stopped | "The HexoKit daemon isn't running on this Mac" | ident "This Mac · 127.0.0.1:6123" | "Start the daemon" (busy: "Starting the daemon…" / "Starting…") | unchecked checkbox "Also start at login" |
| This Mac stale port | "Nothing answers at 127.0.0.1:3000" | "The HexoKit daemon on this Mac is set up for 127.0.0.1:6123 and is stopped. This host still points at the old address." | "Start the daemon on :6123 and use it" (daemon already running: "Use :6123") | "Keep :3000 and retry" |
| This Mac not responding (wedged) | "The HexoKit daemon on this Mac isn't responding" | "The daemon is running but doesn't answer. Restarting it keeps your tmux sessions." | "Restart the daemon" | — |
| rk not installed | "The HexoKit daemon isn't installed on this Mac" | "Install it in a terminal. This page picks it up on its own." | `brew install sahil87/tap/hexokit` + "Copy command" | "Checking again every 3 s" |
| SSH host down | "Can't reach <name> over SSH" | "The SSH tunnel is down." | "Reconnect" | — |
| URL host down | "Can't reach <name>" | "Nothing answers at this address." | "Retry now" | "Checking again every 3 s" |

Port/address values are rendered from the real data (`:3000`/`:6123` above are the reproduction's values). On Linux "this Mac" reads "this machine" (welcome already headings the section "This Mac" on darwin / "This Machine" on linux).

**Welcome page wording**: apply the daemon wording to the welcome page's existing "This Mac" rung button — `welcome.ts` ~L609 `els.localConnect.textContent = "Start & connect"` — so the two surfaces match (also the "HexoKit is not installed" strings in `main.ts` L1909/L1945/L2057 that surface on these pages).

### 5. Stale loopback port — one explicit re-point button

- Never rewrite a saved address silently — a `:3000` host may be a deliberate second daemon or a dev rig.
- "Start the daemon on :6123 and use it": start the daemon if stopped (the existing `startAndConnectLocal` flow), then re-point **this** saved host's url to the `rk url` origin (the `servers:set-url` store path: `setHostUrl` + proxy-state reset + view reload) and load it in the sender's window. Note today's `connectLocalHost` would instead ADD a second host for `:6123` (via `findHostByOrigin` miss) — the stale-port action must re-point, not add.
- If another saved host already registers the `rk url` origin, the primary switches to that host instead of re-pointing, leaving the `:3000` entry untouched (no duplicate origins — `connectLocalHost`'s existing never-duplicate rule).
- "Keep :3000 and retry": reload the saved origin unchanged.

### 6. "Also start at login" — user-initiated autostart

- Offered beside Start, **unchecked**, on darwin and linux only (not win32). When checked, after a **successful** start, main runs `rk daemon autostart on` (argument slice via the existing `runRk` with a timeout — Constitution I). launchd/systemd starts the daemon at login, not the app, so the shell's "never auto-start" rule holds (decision 6: the app itself never auto-starts the daemon; Start stays a click).
- Always offered as approved (no `autostart status` probe to hide it): `rk daemon autostart on` is idempotent (it writes the plist / unit only when it differs). A failed `autostart on` is reported on the page and does not undo the successful start/connect.
- Update `docs/memory/run-kit/daemon-autostart.md` L111 ("Desktop app: it does not expose the switch") to describe the checkbox.

### 7. Keyboard-first

Every action reachable by keyboard (Constitution V): primary button focused on load; Tab order Fix-it → host rows → "+ Add a host…" → Edit address → Remove; Enter activates; host rows reuse the welcome "Your Hosts" list's keyboard handling; Escape folds an open add form / cancels inline edit. These are shell-page controls (no SPA palette on this page); the native Hosts menu and host-cycle accelerators remain the menu-level fallback.

### 8. Security wiring (unchanged posture)

Sandboxed preload; locked CSP `default-src 'none'; script-src 'self'; style-src 'unsafe-inline'`; no external fetches (all pings main-side); copied design tokens; `[hidden]{display:none!important}`. win32 suppresses the This Mac and SSH rungs — recover mode there shows the URL-style fix + hosts list + add-URL form only.

### 9. Docs

- **Study**: move the built study to `docs/wiki/dead-host-recovery-studies.html` and add a row to the `## Wiki` table in `docs/specs/index.md`, matching the other self-contained studies (format: `| [Dead-Host Recovery Studies](../wiki/dead-host-recovery-studies.html) | Design study for … Self-contained; open in a browser |`).
- **userData correction** (root cause 6): fix `docs/memory/run-kit/desktop-shell.md` L115 (userData keys on the packaged `package.json` `name` → `hexokit-desktop`, because electron-builder's `productName` is not injected into the asar `package.json`), L637 (Linux user data is `~/.config/hexokit-desktop`, packaged and dev alike), and the "Electron userData carry-forward" Design Decision (L1378) to state that the `Run Kit` sibling never existed for packaged installs. The code bug (the carry-forward's `Run Kit` target) is **flagged, not fixed** here — reported in the PR body as a follow-up (see Assumptions #20); this change does not touch `user-data-migration.ts` or its call site.

### 10. Tests and PR evidence

- `node --test` suite for the new electron-free classification module (all variants × platforms, loopback forms, stale-port with daemon running/stopped, win32 → url, remote → ssh, not-installed).
- Desktop e2e lane (`app/desktop/tests/e2e/`, JSDoc **Proves:/Steps:** intent comments per the constitution) for recover-mode rendering: other-hosts list + switch, add-form fold, edit address, remove.
- Shell recording: `just demo` with a new spec under `app/desktop/tests/demo/` (e.g. `dead-host-recovery.demo.ts`, Linux Xvfb lane), **before/after** (`--before`).
- macOS-specific behavior verified manually in the macOS Parallels VM (HexoKit desktop installed; userData `~/Library/Application Support/hexokit-desktop`): stopped daemon on `:6123`; stale `:3000` host; other hosts listed. Documented in the PR body.

## Affected Memory

- `run-kit/desktop-shell`: (modify) Dead-Host Interstitial section → recover mode of the welcome page (classification, three-part layout, copy, invariants, sender gates); Welcome sections (recover mode, daemon wording on the This Mac rung); Local Daemon Control (stale-port re-point, at-login checkbox → `rk daemon autostart on`); Startup Routing userData note (`hexokit-desktop`, not `HexoKit`) and the Linux `~/.config/…` user-data line; Design Decisions (merge-into-welcome, any-loopback = this machine, explicit re-point, "the HexoKit daemon" naming, reachability dots, at-login checkbox, parked titlebar squares, corrected userData carry-forward entry)
- `run-kit/daemon-autostart`: (modify) the desktop app now exposes the switch as the unchecked "Also start at login" checkbox beside Start (darwin/linux)

## Impact

- **Code**: `app/desktop/src/main.ts` (load-failure handling ~L988–1070, `interstitialKindFor`/`interstitialPageUrl`/health poll ~L868–995, sender gates ~L2270–2305, `daemon:*`/`interstitial:retry` ~L2500–2545, `servers:set-url`/`servers:remove*` ~L2655–2720, `startAndConnectLocal`/`connectLocalHost` ~L1830–1935, new recover-mode channels e.g. state query + per-host ping + re-point), `app/desktop/src/welcome/welcome.{html,ts}` (recover mode, daemon wording), `app/desktop/src/preload.ts` (drop `__interstitial`, add recover invokers), new `app/desktop/src/recover.ts` + `recover.test.ts`, deletion of `app/desktop/src/interstitial/`, `app/desktop/package.json` compile script.
- **Tests**: new node `--test` suite; desktop e2e spec; new demo spec under `app/desktop/tests/demo/`.
- **Docs**: `docs/wiki/dead-host-recovery-studies.html` (new), `docs/specs/index.md` (Wiki row), memory files above.
- **No backend/CLI change** — uses existing `rk url`, `rk daemon start/restart`, `rk daemon autostart on`.
- **Risk**: sender-gate audit (welcome URL now loads inside host views); `viewLoadFailed`/heal-reload continuity across the file:// commit.

## Open Questions

- Follow-up (out of scope here): should the legacy userData carry-forward be repointed at `run-kit-desktop` (which would also retire that stale directory on users' machines) or deleted as dead code? This change only corrects the docs and flags the bug (Assumptions #20).
- Does Electron's Linux WM_CLASS follow `productName` (memory L633: `StartupWMClass=HexoKit`) or the packaged `package.json` `name`, given productName is not in the asar? Unverified; check with `xprop` on the Xvfb lane while correcting the userData lines.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Merge the recovery page into the welcome page as a recover mode (`welcome.html?recover=…`) and retire `interstitial.{html,ts}`, `interstitial:retry`, the `__interstitial` preload group, and the compile-script copy | Discussed — user approved decision 1 (merge over extending the interstitial; two pages are how the interstitial fell behind) | S:95 R:60 A:90 D:90 |
| 2 | Certain | Kind/variant derived main-side from the view registry; privileged handlers resolve (window, host) from `event.sender`; `viewLoadFailed` survives the file:// commit; routeForView/captureLastPathForView guards keep the page out of titles/windows.json/lastPath; main's 3 s health poll + heal reload stays | Discussed — listed as invariants to preserve in decision 1; verified present in main.ts today | S:95 R:70 A:90 D:95 |
| 3 | Confident | No privilege widening: audit every welcome:*/daemon:*/remote:*/servers:* handler for the window-owned-welcome assumption; daemon actions from an in-view recover page allowed only when main classifies the host as this-machine | Discussed — user flagged the gates; the exact audit outcome per handler is an apply-time decision | S:80 R:55 A:70 D:75 |
| 4 | Certain | Any loopback origin (localhost / 127.x / [::1]) on darwin/linux classifies as this machine; differing from `rk url` → stale-port variant with ONE explicit re-point button; never rewrite silently | Discussed — user approved decision 2 | S:95 R:75 A:90 D:90 |
| 5 | Certain | Classification/variant logic extracted into a new electron-free module (e.g. `src/recover.ts`) with a node `--test` suite | Discussed — constraint from the design review; matches local-daemon/strip/badge/host-cycle precedent | S:85 R:85 A:90 D:85 |
| 6 | Certain | Three-part page: Fix it · Or open another host (all saved hosts except the failed one, Your-Hosts row styling, switch via switchToHost, "+ Add a host…" unfolding SSH + URL forms folded by default, "Or add a host" when none) · This host (Edit address → Save and retry; Remove <name> confirmed via removeHostEverywhere) | Discussed — approved design | S:95 R:75 A:90 D:90 |
| 7 | Certain | Reachability dots: ONE main-side `/api/health` ping per other host on page open, 2 s timeout; hollow pending / green answering / dim not answering; no re-ping | Discussed — user approved decision 3 with these specifics | S:95 R:85 A:90 D:90 |
| 8 | Certain | Copy per failure exactly as the approved table; "the HexoKit daemon" naming, never bare "HexoKit", never "server" | Discussed — user approved copy and naming decision 5 | S:95 R:85 A:95 D:90 |
| 9 | Certain | "Also start at login": unchecked checkbox beside Start, darwin/linux only; on checked + successful start run `rk daemon autostart on`; update daemon-autostart.md | Discussed — user approved decision 4 | S:95 R:80 A:90 D:90 |
| 10 | Certain | The app never auto-starts the daemon; Start stays a click | Discussed — decision 6; constitution/shell rule | S:95 R:90 A:95 D:95 |
| 11 | Certain | Static host squares in the recovery page's titlebar are out of scope (parked) | Discussed — decision 7 | S:95 R:90 A:95 D:95 |
| 12 | Certain | Move the built study to `docs/wiki/dead-host-recovery-studies.html` and add a `docs/specs/index.md` Wiki row | Discussed — explicit instruction; matches existing wiki rows | S:95 R:95 A:95 D:95 |
| 13 | Certain | Correct desktop-shell.md userData claims: packaged userData is `hexokit-desktop` (asar package.json has `name: hexokit-desktop`, no productName) | Verified during intake — app.asar package.json, `~/Library/Application Support` listing, `tests/e2e/_shell.ts` | S:90 R:90 A:95 D:90 |
| 14 | Certain | PR evidence: `just demo` shell recording with a new spec under `app/desktop/tests/demo/` (before/after) + desktop e2e spec + manual macOS VM verification of the three scenarios | Constitution § PR Evidence + discussed constraints | S:90 R:85 A:95 D:90 |
| 15 | Confident | Stale-port primary re-points THIS saved host to the `rk url` origin (setHostUrl path) after starting the daemon, instead of today's connectLocalHost add-a-second-host behavior | Discussed "offer re-pointing through ONE explicit button"; connectLocalHost's add branch would register a second host | S:80 R:70 A:75 D:75 |
| 16 | Confident | On Linux the copy reads "this machine" in place of "this Mac" | welcome.ts already headings the section "This Mac" (darwin) / "This Machine" (linux) | S:60 R:90 A:80 D:75 |
| 17 | Certain | Footer host-cycle hint derives from host-cycle.ts's accelerator table (⌥⌘←/→ darwin; Alt+PageUp/PageDown win/linux) | Discussed — "use the platform's actual host-cycle accelerators" | S:80 R:90 A:85 D:80 |
| 18 | Confident | Edit address in recover mode re-loads the new origin in the sender's window after the write (servers:set-url destroys all of the host's views, including the one the page lives in); hidden/disabled for SSH hosts (set-url refuses them) | Read servers:set-url handler; "Save and retry" semantics from the design | S:70 R:75 A:70 D:65 |
| 19 | Confident | Autostart failure after a successful start is reported on the page but does not undo the start/connect | Start is the user's primary intent; autostart is an add-on | S:45 R:90 A:70 D:70 |
| 20 | Confident | Legacy userData carry-forward targets `Run Kit`, which never existed for packaged installs (pre-rename packaged userData was `run-kit-desktop`): correct the docs and FLAG the code bug as a follow-up in the PR body; do not change the migration code in this change | Description: "fix memory (or flag a real bug) accordingly" — flagging is the stated action; a code fix touches users' userData dirs and is reversible as a separate change | S:60 R:85 A:60 D:50 |
| 21 | Confident | Welcome's "Start & connect" becomes "Start the daemon" (matching the recover primary) | Discussed "apply the daemon wording to … Start & connect"; the approved recover primary "Start the daemon" (which also connects) is the direct analog — exact welcome label not spelled out | S:50 R:95 A:60 D:55 |
| 22 | Confident | When another saved host already registers the `rk url` origin, the stale-port primary switches to that host and leaves the `:3000` entry untouched (no duplicate origins) | Edge not discussed; follows connectLocalHost's existing rule "an existing entry for the origin is activated (never duplicated)" | S:35 R:75 A:65 D:60 |
| 23 | Confident | Reachability dots apply to recover mode only; the normal welcome "Your Hosts" rung is unchanged | Design places the dots on the recovery page's other-hosts list, pinged "when the page opens" | S:70 R:90 A:70 D:75 |
| 24 | Confident | The dev sentinel host (`RK_DESKTOP_URL` / DEV_HOST_ID, no stored entry) gets Fix it + other hosts but no "This host" section | Not discussed; the dev host has no hosts.json entry, so set-url/remove have nothing to act on | S:40 R:90 A:75 D:70 |
| 25 | Certain | The wedged-variant copy "Restarting it keeps your tmux sessions" stays as approved | Verified in daemon-lifecycle.md: the recovery path's `restart --full` kills only the rk-daemon tmux server (daemon + rk-jobs/rk-code-server/rk-remotes/rk-gui/_rk-ctl siblings; up tunnels are reconnected) — user sessions live on their own tmux servers | S:90 R:85 A:80 D:80 |

25 assumptions (15 certain, 10 confident, 0 tentative, 0 unresolved).
