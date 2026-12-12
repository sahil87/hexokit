# Intake: Use xk and HexoKit in UI and Documentation

**Change**: 261212-mqjx-xk-hexokit-ui-and-docs
**Created**: 2026-12-12

## Origin

> In both the UI and the documentation, at a lot of places we refer to hexokit by "rk". Chane to either xk or hexokit depending on the context.Eg:
> /home/sahil/code/sahil87/hexokit.worktrees/windy-reef/.uploads/261212052332-image.png
> - It should say xk conductor. Also - it should say `xk conductor` in code blocks to indicate its piece of code that needs to be run.

Initiated via `/fab-discuss` followed by `/fab-proceed`. In discussion, we audited every place across the Web SPA (`app/frontend/src/`), the Desktop Shell (`app/desktop/src/`), `README.md`, `docs/site/**`, and the embedded skill bundle (`app/backend/cmd/rk/skill/**`) where `rk` is still surfaced in user-facing UI or documentation, and confirmed the context rule (`xk` for CLI invocations, `HexoKit`/`hexokit` for product/daemon/binary references, and styled inline `<code>` pills for runnable commands in the UI).

## Why

1. **Inconsistent brand and CLI naming across UI and docs**: Even though HexoKit ships `hexokit` as the full binary and `xk` as the short alias aligned with the HexoKit name, many UI empty states, hints, settings rows, desktop welcome/error strings, `README.md`, and `docs/site/` pages still instruct users and agents to run `rk …` or refer to the server as an `rk server`.
2. **Unstyled `<code>` tags in monospace UI look like plain prose**: On the Conductors and Operators boards (`/board/conductors`, `/board/operators`), `app/frontend/src/components/board/board-page.tsx` renders `<code>{definition.command}</code>` with no CSS classes (`No Conductor is running. Run rk conductor in any tab to start it.`). Because the entire HexoKit UI uses a monospace font (`font-mono`), a bare `<code>` element has zero visual distinction from the surrounding text, so users cannot tell where the runnable command starts and ends. The same issue affects other inline commands in UI prose (such as `code-surface.tsx` and `cron-list.tsx`).
3. **Context-appropriate replacement**: CLI command invocations should use `xk` (the two-letter short command for HexoKit) and be visually styled as inline code pills (`bg-bg-inset border border-border rounded px-1.5 py-0.5 text-xs text-text-primary` or the matching dense variant), while prose references to the product, daemon, or server should use `HexoKit` (or `hexokit` when naming the full binary/formula). Substrate internals (`RK_*` env vars, `@rk_*` tmux options, `rk-daemon` and sibling session names, CSS classes `rk-*`, `localStorage` keys, and the `rk` compatibility symlink) remain untouched per Constitution II/IV.

## What Changes

### 1. Web UI (`app/frontend/src/` and `app/frontend/public/`)

- **Built-in Boards (`app/frontend/src/lib/builtin-boards.ts` & `app/frontend/src/components/board/board-page.tsx`)**:
  - Change Conductors `command` from `"rk conductor"` to `"xk conductor"`.
  - Change Operators `command` from `"rk operator"` to `"xk operator"`.
  - Style the `<code>` element in `board-page.tsx` empty state as an inline code pill (`className="bg-bg-inset border border-border rounded px-1.5 py-0.5 text-xs text-text-primary"`) so `xk conductor` and `xk operator` visibly render as runnable code blocks.
- **Quake Terminal (`app/frontend/src/components/quake-terminal.tsx`)**:
  - Update `NO_OPERATOR_HINT` from `"no operator on this workspace — run rk operator"` to `"no operator on this workspace — run xk operator"` and `LAUNCH_UNVERIFIED_ERROR` from `"operator did not appear — check the operator terminal or run rk operator"` to `"operator did not appear — check the operator terminal or run xk operator"`.
- **Web Tile Empty State (`app/frontend/src/components/iframe-window.tsx`)**:
  - Update the two inline `<code>` pills from `rk present ./report.html` and `rk present :3000` to `xk present ./report.html` and `xk present :3000`.
- **Code Surface (`app/frontend/src/components/code-surface.tsx`)**:
  - Update `"code-server not running — check rk doctor"` to render `xk doctor` inside a styled `<code>` pill: `<div>code-server not running — check <code className="bg-bg-inset border border-border rounded px-1.5 py-0.5 text-xs text-text-primary">xk doctor</code></div>`.
  - Update console warning from ``run `rk code-server install` `` to ``run `xk code-server install` ``.
- **Cron UI (`app/frontend/src/components/cron-create-dialog.tsx` & `app/frontend/src/components/cron-list.tsx`)**:
  - In `cron-create-dialog.tsx`, update `placeholder='argv — e.g. "rk operator"'` to `placeholder='argv — e.g. "xk operator"'`.
  - In `cron-list.tsx`, update `Agents can schedule prompts too — rk cron add.` to render `xk cron add` in a styled `<code>` pill (`Agents can schedule prompts too — <code className="bg-bg-inset border border-border rounded px-[5px] py-px text-[10.5px] text-text-primary">xk cron add</code>.`).
- **Settings & System Card (`app/frontend/src/components/settings-autostart-row.tsx`, `app/frontend/src/components/system-card.tsx`, `app/frontend/src/components/settings-dialog.tsx`)**:
  - In `settings-autostart-row.tsx`, update `AUTOSTART_ON_COMMAND` to `"xk daemon autostart on"` and `AUTOSTART_OFF_COMMAND` to `"xk daemon autostart off"`.
  - In `system-card.tsx`, update `${autostart.summary} — rk daemon autostart on` to `${autostart.summary} — xk daemon autostart on`.
  - In `settings-dialog.tsx`, update MCP sublabel from `"For MCP clients on your tailnet (Claude Code). Claude Desktop uses ssh <host> rk mcp instead."` to `"For MCP clients on your tailnet (Claude Code). Claude Desktop uses ssh <host> xk mcp instead."`.
- **Shortcut Macro Preview, Shell Strip, & Update Tool Names (`app/frontend/src/lib/macros.ts`, `app/frontend/src/lib/shell-strip.ts`, `app/frontend/src/contexts/session-context.tsx`)**:
  - In `macros.ts`, update `macroCommandPreview` from `` `rk riff --riff-preset ${target.riff_preset}` `` to `` `xk riff --riff-preset ${target.riff_preset}` ``.
  - In `shell-strip.ts`, update `KIND_LABEL.tunnel` from `"rk remote · SSH tunnel"` to `"xk remote · SSH tunnel"`.
  - In `session-context.tsx`, add `"xk"` to `SELF_TOOL_NAMES` (`new Set(["hexokit", "xk", "rk", "run-kit"])`).
- **Guided Tutorial Page (`app/frontend/public/tutorial/tutorial.html`)**:
  - Update `<b>rk operator</b>` to `<code>xk operator</code>`.

### 2. Desktop Shell (`app/desktop/src/`)

- **Welcome / Recovery Page (`app/desktop/src/welcome/welcome.html` & `app/desktop/src/welcome/welcome.ts`)**:
  - In `welcome.html`, update `<p id="tagline" class="tagline">Connect to a running <span>rk serve</span> instance.</p>` to `<p id="tagline" class="tagline">Connect to a running <span>HexoKit</span> instance.</p>`.
  - In `welcome.ts`, update `installedAs` from ``status.version !== null ? `rk v${status.version}` : "rk"`` to ``status.version !== null ? `HexoKit v${status.version}` : "HexoKit"``, and update `els.localDetail.textContent` from `` `${installedAs} installed · runs \`rk daemon start\`` `` to `` `${installedAs} installed · runs \`xk daemon start\`` ``.
- **Local Daemon & Main Process (`app/desktop/src/local-daemon.ts` & `app/desktop/src/main.ts`)**:
  - In `local-daemon.ts`:
    - Update `userFacingRkCommand` to format `"xk"` / `` `xk ${visibleArgs.join(" ")}` ``.
    - Update `sanitizeRkError` to replace the resolved binary path with `"xk"`.
    - Update the outdated-CLI message to `` `\`${userFacingRkCommand(args)}\` requires a newer HexoKit version; update HexoKit and try again` ``.
  - In `main.ts`:
    - Update health probe error messages from `"Health response was not JSON — is this an rk server?"` and `'Health response missing status "ok" — is this an rk server?'` to `"Health response was not JSON — is this a HexoKit server?"` and `'Health response missing status "ok" — is this a HexoKit server?'`.
    - Update `` `rk url printed "${urlRun.stdout.trim()}" — not a valid URL` `` to `` `xk url printed "${urlRun.stdout.trim()}" — not a valid URL` ``.
    - Update `"Unexpected `rk remote add` output — update HexoKit and retry"` to `"Unexpected `xk remote add` output — update HexoKit and retry"`.

### 3. Documentation & Embedded Skill Bundle (`README.md`, `docs/site/**`, `app/backend/cmd/rk/skill/**`)

- **`README.md` & `docs/site/*.md`**:
  - Replace `rk <subcmd>` CLI invocations in prose, tables, and code blocks with `xk <subcmd>` (`xk daemon start`, `xk riff`, `xk serve`, `xk tutorial`, `xk conductor`, `xk operator`, `xk doctor`, `xk update`, `xk agent setup`, `xk desktop install`, `xk remote …`, `xk cron …`, `xk gui …`, `xk mcp …`, `xk skill …`, etc.).
  - Where the alias set is introduced (e.g. `README.md` § Install and `docs/site/install.md` § Install), state that the formula installs `hexokit` with `xk` as its canonical short name (`rk` and `run-kit` are aliases too).
  - Replace prose references to `rk` meaning the product/server with `HexoKit` (leaving `RK_*`, `@rk_*`, `rk-daemon`, `rk-gui`, `rk-jobs`, `rk-code-server`, `rk-remotes`, `rk-openai-mcp`, `rk-gh-hooks`, `_rk-conductor`, `rk-browser`, `rk-code-bridge`, `~/.rk`, and `~/.local/share/rk/shims` intact as literal substrate identifiers).
- **`docs/site/skill.md` and `docs/site/skill/*.md` + `app/backend/cmd/rk/skill/*.md`**:
  - Update CLI invocations across `docs/site/skill.md` and `docs/site/skill/{change,code,conductor,context,cron,display,gui,messaging,mux,operator,restore,tutorial}.md` from `rk …` to `xk …` (keeping substrate names like `rk-daemon`, `@rk_*`, `RK_*`, `rk-gui`, and `--respawn xk --respawn conductor` consistent), then run `scripts/sync-skill.sh` so `app/backend/cmd/rk/skill/*.md` stays byte-identical.
  - Update `app/backend/cmd/rk/skill_test.go` to match the `xk` command invocations in the skill bundle (`xk skill <topic>`, `xk tab layout`, `skillTopicCommandRe` matching `xk ` / `rk `, `TestOperatorTopicWorktreeCommands`, and `TestConductorTopicRules`).

## Affected Memory

- `run-kit/ui/boards`: (modify) Update built-in Conductors and Operators board start commands to `xk conductor` and `xk operator` and document the styled inline `<code>` pill.
- `run-kit/ui/quake-terminal`: (modify) Update the missing-operator and unverified-launch hint strings to `xk operator`.
- `run-kit/ui/lenses-and-layout`: (modify) Update web tile empty-state commands (`xk present`) and code surface diagnostics (`xk doctor`, `xk code-server install`).
- `run-kit/ui/cron-console-tabs`: (modify) Update cron empty-state and create-dialog placeholder references to `xk cron add` and `xk operator`.
- `run-kit/ui/routes-and-shell`: (modify) Update Host page system card and Settings autostart / MCP command strings to `xk`.
- `run-kit/ui/keyboard-and-palette`: (modify) Update macro command preview to `xk riff --riff-preset <name>`.
- `run-kit/desktop-shell`: (modify) Update welcome/recover copy and local-daemon/health error strings from `rk` to `xk` / `HexoKit`.
- `run-kit/build-and-release`: (modify) Note `xk` as the short CLI name surfaced across UI and documentation alongside `hexokit` and the `rk`/`run-kit` aliases.

## Impact

- **Frontend (`app/frontend/`)**: Component strings, `<code>` pill styling on board/code/cron empty states, unit tests (`*.test.ts`, `*.test.tsx`), e2e tests (`app/frontend/tests/e2e/builtin-boards.spec.ts`), and demo specs (`app/frontend/tests/demo/role-boards.demo.ts`).
- **Desktop (`app/desktop/`)**: `welcome.html`, `welcome.ts`, `local-daemon.ts`, `main.ts`, and their unit/e2e tests (`app/desktop/src/*.test.ts`, `app/desktop/tests/e2e/*.spec.ts`).
- **Backend (`app/backend/cmd/rk/`)**: Embedded skill bundle (`app/backend/cmd/rk/skill/*.md`) synced via `scripts/sync-skill.sh`, and `app/backend/cmd/rk/skill_test.go`.
- **Documentation (`README.md`, `docs/site/**`)**: All user- and agent-facing documentation pages.

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `xk` for CLI command invocations and `HexoKit` / `hexokit` for product/server/binary references | Discussed and explicitly requested by user ("Change to either xk or hexokit depending on the context. Eg: It should say xk conductor"). | S:95 R:90 A:95 D:95 |
| 2 | Certain | Style runnable CLI commands in UI empty states/prose with inline `<code>` pill classes (`bg-bg-inset border border-border rounded ...`) | Discussed — user specifically flagged that `xk conductor` on the Conductors board must appear in a code block/pill to indicate it is code to run, matching `iframe-window.tsx`. | S:95 R:95 A:95 D:95 |
| 3 | Certain | Preserve substrate identifiers (`RK_*` env vars, `@rk_*` tmux options, `rk-daemon` and sibling session names, `rk-*` CSS/localStorage keys, and the `rk` binary alias) | Mandated by Constitution II/IV and `docs/memory/run-kit/architecture/overview.md` so existing hooks, tmux state, and scripts do not break. | S:90 R:85 A:95 D:95 |
| 4 | Confident | Scope Go backend changes to the embedded skill bundle (`app/backend/cmd/rk/skill/**` + `skill_test.go`) and keep internal Go CLI `cmd/rk/*.go` implementation/error prefixes untouched | User asked to update UI and documentation (`README.md`, `docs/site/**`, which includes `docs/site/skill/**` synced into `cmd/rk/skill/**`), avoiding unnecessary churn across 113 backend CLI test files. | S:80 R:85 A:85 D:80 |

4 assumptions (3 certain, 1 confident, 0 tentative, 0 unresolved).
