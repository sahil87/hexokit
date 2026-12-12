# Plan: Use xk and HexoKit in UI and Documentation

**Change**: 261212-mqjx-xk-hexokit-ui-and-docs
**Intake**: `intake.md`

## Requirements

### Web UI: CLI Command Strings & Styled Code Pills

#### R1: Web UI uses `xk` for CLI invocations and renders runnable commands in styled `<code>` pills
The Web SPA (`app/frontend/src/`) and static tutorial (`app/frontend/public/tutorial/tutorial.html`) SHALL use `xk` whenever displaying a HexoKit CLI command to run, include `"xk"` in `SELF_TOOL_NAMES`, and style inline `<code>` elements that display runnable commands in prose as bordered code pills (`bg-bg-inset border border-border rounded ... text-text-primary`).

- **GIVEN** an empty Conductors or Operators board (`/board/conductors` or `/board/operators`)
- **WHEN** the empty state renders
- **THEN** it displays `No Conductor is running. Run xk conductor in any tab to start it.` (or `No operator is running. Run xk operator in any tab to start one for that workspace.`) with `xk conductor` / `xk operator` inside a `<code>` element carrying `bg-bg-inset border border-border rounded px-1.5 py-0.5 text-xs text-text-primary`
- **AND** all other Web UI command hints (`quake-terminal.tsx`, `iframe-window.tsx`, `code-surface.tsx`, `cron-create-dialog.tsx`, `cron-list.tsx`, `settings-autostart-row.tsx`, `system-card.tsx`, `settings-dialog.tsx`, `macros.ts`, `shell-strip.ts`, `tutorial.html`) use `xk`

### Desktop Shell: Welcome, Recovery, and Local Daemon Copy

#### R2: Desktop shell uses `xk` for CLI commands and `HexoKit` for product/server references
The Electron desktop shell (`app/desktop/src/`) SHALL use `xk` when formatting or referencing CLI invocations (`xk daemon start`, `xk url`, `xk remote add`, `userFacingRkCommand`, `sanitizeRkError`) and `HexoKit` when referring to the product, version, or server instance (`Connect to a running <span>HexoKit</span> instance.`, `HexoKit v<version>`, `requires a newer HexoKit version; update HexoKit and try again`, `is this a HexoKit server?`).

- **GIVEN** the desktop welcome page with a detected local binary of version `3.25.0`
- **WHEN** the local detail line renders
- **THEN** it displays ``HexoKit v3.25.0 installed · runs `xk daemon start` `` and the tagline reads `Connect to a running HexoKit instance.`
- **AND** `userFacingRkCommand(["daemon", "start"])` returns `"xk daemon start"` and outdated-CLI errors name `HexoKit`

### Documentation & Skill Bundle: `xk` and `HexoKit` Across Docs

#### R3: `README.md` and `docs/site/*.md` use `xk` for CLI commands and `HexoKit` for product prose
`README.md` and the published documentation pages under `docs/site/*.md` SHALL use `xk` as the primary short CLI command across examples, tables, and prose, introduce `xk` as the short name for `hexokit` (with `rk` and `run-kit` noted as aliases), and use `HexoKit` when referring to the product or daemon while preserving substrate identifiers (`RK_*`, `@rk_*`, `rk-daemon`, `rk-gui`, `rk-jobs`, `rk-code-server`, `rk-remotes`, `rk-openai-mcp`, `rk-gh-hooks`, `_rk-conductor`, `rk-browser`, `rk-code-bridge`, `~/.rk`, `~/.local/share/rk/shims`).

- **GIVEN** `README.md` and `docs/site/*.md`
- **WHEN** a reader views CLI examples or tables (such as Conductors/Operators board start commands, quick-start commands, autostart commands, or riff/serve examples)
- **THEN** the commands use `xk` (e.g. `xk conductor`, `xk operator`, `xk daemon start`, `xk riff`)

#### R4: Skill bundle (`docs/site/skill.md` + `docs/site/skill/*.md`) uses `xk` and stays byte-synced with `app/backend/cmd/rk/skill/`
`docs/site/skill.md` and `docs/site/skill/*.md` SHALL use `xk` for CLI invocations, be synced byte-for-byte into `app/backend/cmd/rk/skill/` via `scripts/sync-skill.sh`, stay within the 150-line budget per topic (except the exempt `operator` manual), and pass `app/backend/cmd/rk/skill_test.go`.

- **GIVEN** the canonical skill bundle and topic pages in `docs/site/skill.md` and `docs/site/skill/*.md`
- **WHEN** `scripts/sync-skill.sh` and `go test ./cmd/rk -run TestSkill` run
- **THEN** every embedded skill file is byte-identical to its canonical `docs/site/` file, all topic index references (`xk skill <topic>`) and fenced `xk` command examples resolve against `rootCmd`, and all skill tests pass

### Non-Goals

- Renaming substrate identifiers (`RK_*` env vars, `@rk_*` tmux options, `rk-daemon` and sibling session names, `rk-*` CSS classes and `localStorage` keys, `rk-browser`, `rk-code-bridge`, `~/.rk`, `~/.local/share/rk/shims`, or Go module/package paths) — these are durable substrate contracts per Constitution II/IV.
- Changing internal Go CLI `cmd/rk/*.go` error prefixes — kept stable to avoid churning internal CLI tests outside the user-requested UI and documentation scope.

## Tasks

### Phase 1: Web UI & Desktop Shell

- [x] T001 [P] Update Web UI CLI command strings to `xk` and add styled `<code>` pill classes in `app/frontend/src/lib/builtin-boards.ts`, `app/frontend/src/components/board/board-page.tsx`, `app/frontend/src/components/quake-terminal.tsx`, `app/frontend/src/components/iframe-window.tsx`, `app/frontend/src/components/code-surface.tsx`, `app/frontend/src/components/cron-create-dialog.tsx`, `app/frontend/src/components/cron-list.tsx`, `app/frontend/src/components/settings-autostart-row.tsx`, `app/frontend/src/components/system-card.tsx`, `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/lib/macros.ts`, `app/frontend/src/lib/shell-strip.ts`, `app/frontend/src/contexts/session-context.tsx`, `app/frontend/public/tutorial/tutorial.html`, and update matching frontend tests/demos (`app/frontend/src/app.test.tsx`, `app/frontend/src/components/quake-terminal.test.tsx`, `app/frontend/src/components/code-surface.test.tsx`, `app/frontend/src/components/settings-autostart-row.test.tsx`, `app/frontend/src/components/system-card.test.tsx`, `app/frontend/src/components/desktop-shell/nameplate.test.tsx`, `app/frontend/src/components/desktop-shell/titlebar-strip.test.tsx`, `app/frontend/src/lib/macros.test.ts`, `app/frontend/tests/e2e/builtin-boards.spec.ts`, `app/frontend/tests/demo/role-boards.demo.ts`) <!-- R1 -->
- [x] T002 [P] Update Desktop Shell copy in `app/desktop/src/welcome/welcome.html`, `app/desktop/src/welcome/welcome.ts`, `app/desktop/src/local-daemon.ts`, and `app/desktop/src/main.ts`, and update matching desktop tests (`app/desktop/src/local-daemon.test.ts`, `app/desktop/tests/e2e/*.spec.ts`) <!-- R2 -->

### Phase 2: Documentation & Skill Bundle

- [x] T003 [P] Update `README.md` and `docs/site/{agent-hooks,boards,cron-schedule-kinds,customizing-tmux,gui,install,notifications,status-dot,telemetry,workflows}.md` to use `xk` for CLI invocations and `HexoKit` for product/daemon references <!-- R3 -->
- [x] T004 Update `docs/site/skill.md` and `docs/site/skill/{change,code,conductor,context,cron,display,gui,messaging,mux,operator,restore,tutorial}.md` to use `xk` for CLI invocations, sync `app/backend/cmd/rk/skill/*.md` via `scripts/sync-skill.sh`, and update `app/backend/cmd/rk/skill_test.go` <!-- R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `BUILTIN_BOARDS` in `app/frontend/src/lib/builtin-boards.ts` uses `xk conductor` and `xk operator`, and `board-page.tsx` renders the command in a styled `<code>` pill (`bg-bg-inset border border-border rounded px-1.5 py-0.5 text-xs text-text-primary`)
- [x] A-002 R1: All Web UI command hints (`quake-terminal.tsx`, `iframe-window.tsx`, `code-surface.tsx`, `cron-create-dialog.tsx`, `cron-list.tsx`, `settings-autostart-row.tsx`, `system-card.tsx`, `settings-dialog.tsx`, `macros.ts`, `shell-strip.ts`, `tutorial.html`) use `xk` and `SELF_TOOL_NAMES` includes `"xk"`
- [x] A-003 R2: Desktop shell `welcome.html`, `welcome.ts`, `local-daemon.ts`, and `main.ts` use `xk` for CLI commands and `HexoKit` for product/server references
- [x] A-004 R3: `README.md` and `docs/site/*.md` use `xk` for CLI invocations and `HexoKit` for product/daemon prose while keeping substrate identifiers intact
- [x] A-005 R4: `docs/site/skill.md` and `docs/site/skill/*.md` use `xk` for CLI invocations, match `app/backend/cmd/rk/skill/*.md` byte-for-byte, and pass `go test ./cmd/rk`

### Behavioral Correctness

- [x] A-006 R1: Inline `<code>` elements for `xk conductor` / `xk operator` (`board-page.tsx`), `xk doctor` (`code-surface.tsx`), and `xk cron add` (`cron-list.tsx`) carry pill border/background classes so they are visually distinct in monospace UI
- [x] A-007 R2: `userFacingRkCommand` and `sanitizeRkError` in `app/desktop/src/local-daemon.ts` format commands with `xk` and outdated-CLI errors reference `HexoKit`

### Scenario Coverage

- [x] A-008 R1: Frontend unit tests (`vitest`) and Playwright e2e tests (`builtin-boards.spec.ts`) verify `xk conductor` / `xk operator` and updated `xk` strings
- [x] A-009 R2: Desktop unit tests (`app/desktop/src/local-daemon.test.ts`) verify `xk` command formatting and `HexoKit` error messages
- [x] A-010 R4: Backend skill tests (`app/backend/cmd/rk/skill_test.go`) verify canonical sync, line budgets, topic indexing (`xk skill <topic>`), and command/flag resolution

### Edge Cases & Error Handling

- [x] A-011 R3: Substrate identifiers (`RK_*`, `@rk_*`, `rk-daemon`, `rk-gui`, `rk-jobs`, `rk-code-server`, `rk-remotes`, `rk-openai-mcp`, `rk-gh-hooks`, `_rk-conductor`, `rk-browser`, `rk-code-bridge`, `~/.rk`, `~/.local/share/rk/shims`) remain unchanged

### Code Quality

- [x] A-012 Pattern consistency: New code follows naming and structural patterns of surrounding code
- [x] A-013 No unnecessary duplication: Existing utilities reused where applicable
- [x] A-014 Readability: Changes are concise, clear, and free of comment narration
- [x] A-015 Type safety: Frontend (`tsc --noEmit`), desktop (`pnpm --dir app/desktop test`), and backend (`go test ./...` and `just lint`) pass cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

0 assumptions.
