# Project Context

<!-- Free-form project context: tech stack, conventions, architecture.
     This is the primary way skills understand your codebase without reading every file.
     Write naturally in markdown — no YAML constraints.

     Tips:
       - Be specific about languages, frameworks, and patterns
       - For monorepos, use labeled sections so skills scope to the relevant part:

         ## packages/frontend
         React, TypeScript, Next.js, Tailwind CSS

         ## packages/backend
         Python, FastAPI, SQLAlchemy, PostgreSQL
-->

## Repository Layout

```
app/
  backend/     # Go HTTP server (chi router)
  frontend/    # Vite + React SPA
```

Task runner: `just` (see `justfile`). Frontend deps managed by pnpm (in `app/frontend/`).

## Backend — `app/backend/`

- **Language**: Go 1.22
- **Router**: chi/v5
- **WebSocket**: gorilla/websocket — terminal relay to tmux panes via creack/pty
- **SSE**: custom handler for real-time session state
- **Config**: environment variables (`RK_PORT`, `RK_HOST`) loaded via `.env` / `.env.local`; the daemon port also has a durable `port` key in `~/.config/hexokit/config.yaml` (the `internal/settings` registry), below `RK_PORT` in precedence
- **Structure**: `cmd/xk/` (entrypoint), `api/` (HTTP handlers), `internal/` (config, fab, sessions, tmux, validate)
- **Testing**: `go test ./...`
- **Build**: `go build -o ../../bin/hexokit ./cmd/xk`

## Frontend — `app/frontend/`

- **Language**: TypeScript 7 (native Go compiler)
- **Framework**: Vite 8 + React 19 (SPA, no SSR)
- **Routing**: TanStack Router — routes: `/` (redirect), `/$session/$window`
- **UI**: Tailwind CSS 4
- **Terminal**: xterm.js 6 (`@xterm/xterm`) with FitAddon and WebLinks addon
- **API client**: `src/api/client.ts`
- **Testing**: Vitest 4, Testing Library (React + jest-dom), jsdom, Playwright (e2e)
- **Build**: `tsc --noEmit && vite build`
- **Package manager**: pnpm

## Conventions

- Disposable daemon (Constitution II) — in-memory state is fine for speed, but every daemon-originated write reaches tmux/the filesystem before the request succeeds, and external writers (fab-kit, agent hooks, a user's own `tmux`) win on conflict; no database server
- All Go subprocess calls use `exec.CommandContext` with timeouts — never shell strings
- Three-mode theme (system/light/dark), monospace everywhere
- Hover-animation vocabulary: one treatment per element category — glitch=brand (the logo ring rides it with a JS-driven white glow detach-orbit-land sweep over the border segments — useBrandLogoSweep in logo-spinner.tsx), boot-sweep=top-bar page heading (one inverse-video cursor sweeps the `PageType: name` string: TypedLabel-style typed cursor over the prefix flowing into a decode glyph-churn over the instance name, ~28ms/cell; reuses the `rk-typed-*` cell classes + DECODE_* constants), brackets+caret=section headings (SectionHeading — the label keeps its typed-sweep inside the brackets), typed-sweep=section labels (TypedLabel — an inverse-video cursor types the label out in ~350ms), CRT glint=buttons (green sweep + the hovered chip's border/glyph flip green) — animated elements turn accent-green; `rk-*` utility classes in `globals.css`; under `prefers-reduced-motion` animations are zeroed and JS treatments skip themselves (classes and static hover colors remain)
- Keyboard-first — command palette (`Cmd+K`) is primary discovery mechanism
- SSE for real-time session state, WebSocket for terminal I/O
- tmux user options are named `@rk_<scope>_<name>`, scope ∈ `srv` (`set -s`) · `ses` (bare `-t <session>:`) · `win` (`-w`) · `pane` (`-p`) — every key sits in the `@rk_` namespace and carries its scope in its name, and a name is never reused at another scope. Why: tmux format expansion resolves `#{@foo}` by walking pane → window → session → global, so a same-named option at an outer scope leaks into every inner read and the inner-scope clear (`-wu`) removes nothing (the `fabKit` session's legacy `@color slate` colored every window in it, 2026-08-28). Rules: a new key gets the prefixed form from day one and a row in the registry (`docs/memory/hexokit/tmux-sessions.md` § Server-Scoped User Options); a rename or retirement adds a row to the `MigrateLegacyOptions` table (copy old→new, unset old at its scope, unset the legacy name wherever it appears at a wrong scope) instead of relying on new writes; keys written by anything outside the `hexokit` binary (agent hooks from `xk agent setup`, test scripts, fab-kit) are dual-read for a release before the old name is dropped. The legacy → prefixed rollout is `fab/plans/sahil/26-08-28-tmux-option-scope-naming.md`; until it ships, treat un-prefixed keys (`@color`, `@session_color`, `@rk_role`, …) as legacy names, not a pattern to copy
- Dev workflow: `just dev` (runs Go backend with air live-reload + Vite dev server concurrently)

## Testing

Run `just setup` once before attempting to run test cases — it installs frontend deps, playwright browsers, copies `.env.local`, stages the tmux config for Go embed, and downloads/verifies/caches the pinned `shllai/tmux` binary from `configs/tmux/pinned-version.env` via `scripts/ensure-pinned-tmux.sh`. Re-run when pulling dependency changes. All `just test*`, `just demo`, and `just pw` recipes prepend the cached pinned `tmux` `bin` dir to `PATH` (keeping `PATH` lookup intact for fake-tmux unit tests; set `RK_TEST_STOCK_TMUX=1` to opt out and use ambient `PATH` tmux).

A fresh worktree has no `app/frontend/node_modules`, so Playwright and its Chromium are absent until `just setup` runs there — do not go looking for an install in sibling worktrees. `just setup` is also the way to get a headless browser for anything beyond e2e tests, e.g. a one-off screenshot of a local HTML file (a design study, an artifact preview): after setup, from `app/frontend`, `pnpm exec playwright screenshot --full-page file:///abs/path.html /tmp/out.png` or a short node script that `require("playwright")`s. This is outside the `just pw` rig (no dev server needed), so it is the one Playwright use that does not go through a `just` recipe.

Always run tests through `just` recipes — never invoke `go test`, `pnpm test`, or `playwright test` directly. The `just test-e2e` recipe (via `scripts/test-e2e.sh`, deriving from `scripts/e2e-env.sh`) starts a dev server on this worktree's derived port triple (rig block 21000–21299, from the port policy in `app/backend/internal/portpolicy/ports.env`: Vite / Go backend / code-server stub) with an isolated per-worktree tmux socket family (`rk-test-e2e-<token>-*`) and a per-run temp `XDG_STATE_HOME`, so e2e runs never collide with a running `xk serve` instance or a sibling worktree's run. A per-worktree exclusive flock (`/tmp/rk-e2e-wt-<uid>-<token>.lock`, taken before the stale-kill and held to exit) serializes `just test-e2e` runs started in the SAME worktree — the second waits, up to 30 m, and never kills the first — and a flock throttle (`RK_E2E_SLOTS`, default 2; 1 = strict series) bounds concurrent Playwright phases across worktrees; `just dev` warns (never blocks) when a run owns the rig. Running Playwright directly would fall back to the policy's sentinel port 21999 and connect to nothing (fail-closed).

- `just test` — backend, release, CLI demo, frontend, and e2e tests
- `just test-backend` — Go tests only
- `just test-demo` — CLI transcript, isolation, and comparison tests
- `just test-frontend` — Vitest unit tests only
- `just test-e2e` — Playwright e2e tests (derived per-worktree ports + socket family)
- `just pw` — ad-hoc Playwright commands against the worktree's derived rig (e.g., `just pw test mobile-layout`)
- `just demo <name> [--before [<ref>]]` — generate PR evidence from `app/backend/tests/demo/<name>.demo` (CLI transcript), `app/frontend/tests/demo/<name>.demo.ts` (web recording), or `app/desktop/tests/demo/<name>.demo.ts` (shell recording). Shared names run each matching lane in CLI, web, shell order.
- `just bench-terminal [flags]` — unified terminal-stack benchmark harness (`scripts/bench-terminal.sh`) running isolated browser workloads (`RK_E2E_LANE=bench`, `app/frontend/playwright.bench.config.ts`, `app/frontend/tests/bench/`) plus backend Go microbenchmarks (`./internal/tmux/...` and `./internal/tmuxmux/...`), saving Schema v1 JSON to `.bench/` (gitignored) and printing a paste-ready PR-body Markdown table.

Terminal benchmarks (`just bench-terminal`): browser workloads (`switch`, `echo`, `flood`, `board` scaling for 1/4/9/16 panes) execute on the worktree's isolated throwaway rig via `scripts/test-e2e.sh` (`RK_E2E_LANE=bench`) and never touch a live `xk serve` or user tmux servers. Supported flags: `--before [<ref>]` (detached temporary worktree served via `RK_E2E_APP_ROOT` for `Before | After | Delta` comparison), `--compare <base.json>`, `--save <out.json>`, `--wan` (applies `scripts/gui-perf-link.sh` 100 ms RTT / 20 Mbit/s shaping on the rig backend port with EXIT-trap cleanup, degrading gracefully with a stderr warning and JSON note to localhost-only when passwordless `sudo tc` is unavailable), `--only <switch,echo,flood,board,go>` (`--only go` skips starting the browser rig), `--relay <auto|mux|legacy>`, `--tmux-bin <path>` (overrides `ensure-pinned-tmux.sh` via `RK_TEST_STOCK_TMUX=1` + `PATH` prepend), and `--label <name>`.

PR-evidence recordings (Constitution § PR Evidence — required for user-visible UI changes): `just demo <name>` runs the demo spec on the same throwaway rig via `scripts/demo.sh` (`RK_E2E_LANE=demo` — single rig, never a live `xk serve`), recording human-watchable video (motion on, ~250 ms slowMo) on BOTH the desktop (1280×800) and mobile (375×812) Playwright projects; `--desktop-only` / `--mobile-only` narrow to one. Videos land at `.demo/<name>-<desktop|mobile>.webm` (gitignored). `--before [<ref>]` also records the base (default: merge-base with the change's base branch) via a temporary worktree served through `RK_E2E_APP_ROOT`, producing `<name>-before-*` / `<name>-after-*` pairs; `--mp4` converts via ffmpeg. On completion the script prints each file with size, a ready PR-body Markdown block (each video reference standalone in its own paragraph), and a single `gh pr edit --attach …` line.

Shell demos (desktop-shell PR evidence) live at `app/desktop/tests/demo/<name>.demo.ts`. The shell lane (`RK_E2E_LANE=shell-demo`, `app/desktop/playwright.demo.config.ts`, single `shell` project) launches the compiled Electron shell under its own private Xvfb (`xvfb-run -a -s "-screen 0 1280x800x24"` — always, even when `DISPLAY` is set, so the grab never captures a developer's real desktop) and the demo fixture (`app/desktop/tests/demo/_demo.ts`) records the whole display with ffmpeg x11grab (per-page Playwright video would miss the composited native web-tile guests, popout windows, and native menus), writing `.demo/<name>[-before|-after]-shell.webm` — there is no mobile variant. `--before` also installs and compiles the base tree's `app/desktop` and launches the base shell via `DEMO_SHELL_APP_DIR` (web-only `--before` pays no Electron cost); a failing shell before pass is reported, not fatal. v1 is Linux/Xvfb-only: the lane fails fast on other platforms or missing xvfb-run/Xvfb/ffmpeg-x11grab. For macOS-only shell behavior, state `No evidence: macOS-only shell behavior not recordable by just demo` and document the verification performed. Selection rule (Constitution § PR Evidence): a shell recording is REQUIRED when the diff touches `app/desktop/src/` or shell-only SPA paths (the `runkitShell` bridge, native web-tile engine, popout); when a change behaves differently across engines, record BOTH lanes; `scripts/demo.sh` prints a non-blocking stderr warning when the diff touches shell paths and the selected demo has no shell spec.

CLI demos use a command list at `app/backend/tests/demo/<name>.demo` with one Bash command per line. Blank and comment lines are skipped. The CLI lane needs Go, Git, and tmux. It builds the working tree's `hexokit` (also available as `xk` and `rk`) with no frontend dependencies. With `--before [<ref>]`, it builds the comparison ref in a temporary worktree and runs the same command list. Each pass has a fresh HOME and XDG directories, private tmux sockets in the e2e socket family, stub external CLIs, and the port policy's fail-closed sentinel on loopback. Commands run with a cleared environment and no stdin. The transcript captures each command, stdout, stderr when present, and exit code. Files land at `.demo/<name>-cli.md` or `.demo/<name>-before-cli.md` and `.demo/<name>-after-cli.md` for a comparison. The report includes console blocks under the Before and After headings and gives the reason for any missing Before transcript. Paste the blocks into the PR body as text.

The Playwright fallback port is the policy's fail-closed sentinel 21999 (not 3000) — Playwright reads its base port from `E2E_PORT`, a variable only the harness scripts set, so a direct Playwright run fails to connect rather than hitting a live `xk serve` instance; the ambient `RK_PORT` (direnv-exported on this box) is never consulted by Playwright. Explicit `RK_E2E_PORT` / `E2E_TMUX_SERVER` env vars override the derivation.

## Playwright-Driven Development

When making UI changes — especially mobile/responsive work — use Playwright MCP as the primary verification tool:

1. Start the worktree's dev rig: `just dev` — it serves this worktree's derived e2e port triple (the same identity `just pw` and `just test-e2e` derive)
2. Set viewport size to simulate the target device (e.g., 375×812 for iPhone)
3. Navigate, click, and screenshot to verify layout changes visually
4. Test interactive elements: popups, drawers, toggles — confirm they render within bounds and aren't clipped
5. Resize viewport to verify desktop layout isn't broken
6. Run individual tests with `just pw test <name>` — it derives the same per-worktree identity, so it finds the rig automatically (pass `RK_E2E_PORT` explicitly only against a stepped-forward or overridden rig)

Never run `npx playwright test` directly — always use `just test-e2e` or `just pw` to get the derived per-worktree port/socket identity. This workflow catches overflow issues, clipping, and layout regressions that unit tests miss. Always verify both mobile (375px) and desktop (1024px+) viewports after responsive changes.

## Mobile Responsive Design

- Touch targets use the `coarse:` custom Tailwind variant (`@media (pointer: coarse)`) for touch devices
- Touch targets: bottom-bar chips are 33×35px with a 6px gap on fine pointers and the full `coarse:min-h-[36px] coarse:min-w-[36px]` + 4px gap on touch (375px single-row budget unchanged); top-bar button controls use the shared FIXED-size token (`TOP_BAR_BUTTON*` in `top-bar-overflow-menu.tsx`) — 28×28px on fine pointers, 30×30px on coarse — applied uniformly across the sidebar toggle, history arrows, and the whole right-side cluster so rendered sizes can no longer drift with content (the old `min-*` 24px floors let boxes stretch). Content-width chips/segments (UpdateChip, Open/Split segments) share the same height axis (`TOP_BAR_BUTTON_H`). The centered window heading also carries `coarse:min-h-[30px]` (it is the mobile leaf and the primary rename affordance there)
- Bottom bar toolbar fits all buttons in a single row at 375px — no wrapping, no horizontal scroll
- Top bar is a single-line 3-column grid (`grid-cols-[1fr_auto_1fr]` at `sm+`; below `sm` it is `auto auto minmax(0,1fr)` — the heading left-aligns beside the hamburger and the leftover width goes to the right cluster, since every crumb is breakpoint-hidden there): sidebar toggle + history ◀ ▶ arrows + a breadcrumb ending at the PARENT (left; the arrows sit right of the toggle, macOS-style — before the brand crumb on Host — and hide below `lg` per the cluster's degradation ladder) · a universal `PageType: name` center page heading on EVERY mode (center — `Tab: <window>` editable + ▾ window switcher, `Board: <board>` display + ▾ board switcher, `tmux Server: <server>` display, solo `Host`) · button cluster (right — terminal end state: Open · Split(▾, merged split-button) · Refresh · overflow chevron; fixed-width, terminal-font (Aa), and close-pane/Kill are `menuOnly` chevron-menu rows grouped under View / Window / App section labels). Move-don't-copy: the current-page leaf is the centered heading, never duplicated in the breadcrumb — the root server leaf and board name/▾ live in the center, the left breadcrumb ends at its parent (board mode keeps only the pane/server counts + cycle hint; the `Board ▸` home button is gone). The page-type prefix is a static sibling span (hidden below `sm`; solo `Host` visible at all breakpoints). Creation lives in the `+ New` split button (`NewSplitButton`): in the sidebar head beside the toggle on desktop, an icon-only `+▾` after the hamburger when the head is hidden, a `+ Workspace` button after the brand crumb on Host, and at the right end of the drawer's brand row below `sm`; the `▾` window switcher carries no create actions. Window rename is the heading name itself — click for inline edit (Enter/blur commit, Escape cancels) or the palette's `Window: Rename`; there is no rename dialog (board/server/host names are display-only)
- Mobile sidebar drawer is `absolute` inside the main area (not `fixed inset-0`) so the top bar stays visible and the logo toggle can close the drawer
- The `.app-shell` and terminal column have `overflow: hidden` to prevent horizontal page overflow from xterm.js canvas
- Terminal font: device default is 11px on mobile / 13px on desktop, set in JS via xterm `options.fontSize` (no CSS media query). Users can override via the terminal-font control (`ChromeContext.terminalFontSize`, persisted to `hexokit-terminal-font-size`); the device default applies only when no preference is stored. The mobile/desktop split uses the shared narrow-width-OR-coarse-pointer rule (`isMobileViewport()`), not a width-only query
- tmux has a hard minimum width (~80 cols) that exceeds most phone screens — horizontal overflow in the terminal area is expected and acceptable
