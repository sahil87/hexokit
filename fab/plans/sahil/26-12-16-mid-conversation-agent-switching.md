# Mid-Conversation Agent Switching — `gig switch` + ⌘T / ⌘D Preset Strip

> Plan doc, written 2026-12-16 from a `/fab-discuss` session in hexokit. Spans two repositories in
> strict sequence: **`gig`** (`/home/sahil/code/sahil87/gig`) first, then **`hexokit`**
> (`/home/sahil/code/sahil87/hexokit`).
>
> **Companion visual study:** [`docs/wiki/cmd-t-agent-switch-studies.html`](../../docs/wiki/cmd-t-agent-switch-studies.html)
> (interactive 520 px `TabLauncherOverlay` sandbox with all 12 real gig presets, Variants A1/A2/A3,
> keyboard loop, and exact API/CLI receipts).
>
> **Status (2026-12-16).** Ready for operator execution: **`G1 → RG → H1 → H2`**.
> Prerequisite: confirm `gig`'s `main` branch includes `261215-5wye-chat-export-import` (`v0.5.16`)
> before starting `G1`.

---

## Problem

`gig v0.5.16` shipped the low-level portability primitives (`gig chat export` across 7/8 CLIs and
`gig chat import` with `native`, `canonical`, and `prompt` modes), and HexoKit already derives
`agentCanExport` per window. Two gaps still block seamless mid-conversation agent switching:

1. **No single unifying switch verb in `gig`.** Moving a live chat (`claude:<id>`) to another
   agent (`codex`, `pi`, `opencode`, `agy`, `copilot`, `kimi`) or another preset/model requires
   manually chaining `gig chat export` → `gig chat import --cli … --cwd …` → `gig start --resume …`
   (or crafting a prompt handoff), and `gig preset ls --json` omits each preset's resolved `session`
   `{cli, model, effort}` triple.
2. **No target-agent / preset picker in HexoKit's `⌘T` / `⌘D` launcher.** Today `TabLauncherOverlay`
   only offers same-CLI native fork (`canFork`: `claude`, `codex`, `pi`), leaving `agy`, `copilot`,
   `opencode`, and `kimi` disabled on Row 2 and offering no way to switch mid-conversation to a
   different gig preset (CLI + model + effort) in a new tab or split, same directory or new worktree.

---

## Goal

```bash
# 1. Standalone CLI handoff in one command (gig: G1)
gig switch claude:6f1c2a9e-... --preset codex --cwd /path/to/wt
gig switch 261215-k8m2p4 --preset pi-gemini
gig switch handoff.tar.gz --cli claude -m opus -e high

# 2. Machine-readable prepare seam for HexoKit (gig: G1)
gig switch claude:6f1c2a9e-... --preset codex --cwd /path/to/wt --prepare --json
# → {mode, export_id, origin, cli, model, effort, chat, path, cwd, argv, env, start_prompt, prompt, ...}

# 3. Single-call preset metadata for the UI (gig: G1)
gig preset ls --json
# → each preset row includes session: {cli, model, effort}

# 4. Additive mid-conversation switching from ⌘T (New Tab) & ⌘D (Split) (hexokit: H1 + H2)
# Hold ⌘T or ⌘D → pick a gig preset in the A2 MRU chip bar (or press P to search all presets)
# → press 3 (This directory) or 6 (New worktree)
# → opens a new tab or split with the switched agent; original session stays untouched
```

---

## Decisions already taken (do not reopen at intake)

| Decision | Choice | Why |
|---|---|---|
| UI placement & variant | **Option A2** inside `TabLauncherOverlay` (`[● Auto]` + up to 3 MRU preset chips + `[All N ▾ P]` searchable popover + resolved session/transfer subline) | Preserves the 2×3 matrix and instant `1`–`6` hotkeys, gives 1-click access to daily presets, and scales cleanly to 12+ presets without wrapping (`docs/wiki/cmd-t-agent-switch-studies.html`) |
| Target vocabulary | **gig presets** (resolving `session` role `{cli, model, effort}` and stamping `@rk_win_agent_preset` on the new tab) | Decides CLI, model, and effort together, and propagates preset inheritance to sub-agents (`worker`, `review`, `fast`) spawned from the new tab |
| Safety / destination model | **100% additive — never kills or replaces the current pane** | All "This directory" actions (`1`, `2`, `3`) open a new tab (`⌘T`) or split (`⌘D`) in the same folder, leaving the source agent running untouched; avoids busy-agent flush races and destructive pane respawns |
| CLI command name | **Top-level `gig switch`** (not `gig resume` / `gig chat resume`) | `resume` carries the in-place `claude --resume` mental model; `gig switch` sits cleanly alongside the other root launch verbs (`gig start`, `gig run`) while `gig chat` holds inspection & portability primitives (`path`, `ls`, `stats`, `export`, `import`) |
| HexoKit ↔ gig execution seam | **`gig switch --prepare --json`** | Lets HexoKit run export + import before spawning (or inside `SpawnPrepared` after `wt create`), surface 4xx/5xx errors cleanly before opening a broken tab, and route `mode == "prompt" && start_prompt == ""` (`kimi`) through `deliverDaemonTask` |
| Repo execution order | **`gig` first (`G1` → `RG`), then `hexokit` (`H1` → `H2`)** | HexoKit depends on `gig switch --prepare --json` and enriched `gig preset ls --json` |
| Row 1 (`2`/`5`) bonus behavior | Choosing a preset in the A2 bar also applies to **Row 1 (`Start <preset>`)** | Keeps the preset strip orthogonal to the whole agent section of the matrix (`2`/`5` fresh agent, `3`/`6` switch/fork chat; `1`/`4` terminal unaffected) |

---

## Execution Plan & Dependencies

Three fab changes across two repos plus one `gig` release gate:

| ID | Repo | Summary | Depends on | Size | Gate |
|---|---|---|---|---|---|
| **G1** | `gig` | Add top-level `gig switch` (incl. `--prepare --json`) + enrich `gig preset ls --json` with resolved `session: {cli, model, effort}` | `main` has `261215-5wye-chat-export-import` (`v0.5.16`) | L | — |
| **RG** | `gig` | Tag & release `gig` (next minor/patch, e.g. `v0.5.17`) and upgrade local `gig` binary | `G1` merged | S | **user action** (release/brew) |
| **H1** | `hexokit` | Backend: `gigsettings` preset/CLI fields, `gigfacts.CanImport`, `riff` `gig switch --prepare --json` seam + `kimi` typed delivery, `POST /api/windows/{id}/fork` `agent_preset` + widened `canExport` gate, stubs | `RG` | L | — |
| **H2** | `hexokit` | Frontend: `TabLauncherOverlay` A2 MRU preset strip + searchable popover, `⌘T`/`⌘D` wiring, widened Row 2 gate, `⌘K` switch actions, unit + e2e + `just demo` PR evidence | `H1` merged | L | — |

```
[G1: gig switch + preset ls session] ──▶ [RG: release gig] ──▶ [H1: hexokit backend] ──▶ [H2: hexokit ⌘T/⌘D A2 UI]
```

---

## Step Specifications (Operator-Ready)

### G1 — `gig`: `gig switch` & Enriched `gig preset ls --json`

**Target repo:** `/home/sahil/code/sahil87/gig` (fresh worktree off `main` after verifying
`261215-5wye-chat-export-import` is merged into `main`).

#### Part 1: `gig switch` root command (`src/cmd/gig/switch.go`, registered on root in `src/cmd/gig/main.go`, `src/internal/chats/`)

1. **Command signature & flags:**
   ```
   gig switch <source> [flags] [-- <args>...]
   ```
   - `<source>` (exact 1 positional arg before `--`):
     - Live chat reference `<cli>:<id>` (recognized by `:` + `chats.CheckToken` / CLI `chat.id` guard)
     - Stored export ID `YYMMDD-xxxxxx` (`chats.ValidExportID`)
     - External bundle directory or `.tar.gz` archive path
   - Target resolution flags (same ergonomics & precedence as `gig start`):
     - `-p, --preset <name>` — resolve target `{cli, model, effort}` from this gig preset for `--role`
     - `--role <role>` — role within the preset/config (default `"session"`)
     - `-c, --cli <target>` — explicit target agent CLI (overrides preset's CLI if both given, or standalone without preset)
     - `-m, --model <model>` — override model for the target launch
     - `-e, --effort <effort>` — override effort for the target launch
     - Default when none of `--preset` / `--cli` is passed:
       - If `<source>` is `<cli>:<id>`, target defaults to that same `<cli>` (using `session` role defaults / overrides).
       - If `<source>` is an export ID or archive, target defaults to `bundle.Manifest.Origin.CLI` (or falls back to resolved `session` role if origin CLI is unknown).
   - Transfer & portability flags:
     - `--cwd <dir>` — working directory for the imported session and launched process (default `os.Getwd()`, resolved to absolute path)
     - `--mode <mode>` — `auto | native | canonical | prompt` (default `"auto"`)
     - `--summary <file|->` — optional Markdown summary passed to `ExportChat` when `<source>` is a live chat ref (usage error exit `2` if passed for an already-exported bundle/archive, or ignored — specify cleanly: exit `2` with clear message so callers never think it was attached to an immutable bundle)
     - `--redact` — pass through to `ExportChat` when `<source>` is a live chat ref (usage error exit `2` on an existing bundle/archive)
   - Seam & output flags:
     - `--prepare` — perform export (if needed) + import + target argv resolution, then emit result and exit `0` **without** exec'ing the target agent CLI.
     - `--json` — emit schema-1 JSON envelope. With `--prepare`, prints the `SwitchResult` JSON document; without `--prepare`, shapes gig's own pre-exec failures only (matching `gig start --json`).
   - Note: registering `switch` on the root command automatically adds `"switch"` to `reservedCommandNames(root)` (so roles/aliases cannot shadow it). Emit launch telemetry only on real exec (not `--prepare`), matching `start` and `run`.

2. **Execution pipeline:**
   - **Step A (Validate before I/O):** validate flags, `--mode`, `--cwd`, target CLI / preset / role resolution (so an unknown preset, unknown CLI, missing binary on PATH, or invalid mode exits `1`/`2` **before** exporting or writing any bundle/session file).
   - **Step B (Export if `<source>` is `<cli>:<id>`):** run `chats.ExportChat` with `OriginDef`, `ID`, optional `Summary`, `Redact`. Non-exportable source CLI (e.g. `gemini`) fails with exit `1` naming the CLI.
   - **Step C (Import for target CLI at `--cwd`):** run `chats.ImportChat` with `Source` (the export ID from Step B, or `<source>` directly), `TargetDef`, `Cwd`, `Mode`.
     - `native` / `canonical` mints a fresh UUIDv4, writes the target session atomically at `--cwd`, and records `.lineage.jsonl` (non-destructive: the source chat is never mutated).
     - `prompt` materializes `<state>/gig/exports/<id>/transcript.md` (`0600`) and produces `Prompt`.
   - **Step D (Build target launch argv & env):** reuse gig's existing start-argv builder (`src/cmd/gig/start.go` / `src/internal/clis/`) with resolved `{cli, model, effort}`:
     - When `ImportResult.Mode` is `"native"` or `"canonical"`: build the CLI's resume argv using `ImportResult.Chat` (`<target>:<new-uuid>`), **preserving the resolved `-m <model>` and `-e <effort>` flags** from `--preset` / `--role` / `-m` / `-e`! (Verify per-CLI resume templates in `src/internal/clis/shipped/*.yaml` so model/effort flags aren't dropped when resuming.) Append any extra `-- <args>...`.
     - When `ImportResult.Mode` is `"prompt"`: build the CLI's normal start argv with resolved `{model, effort}`. If `TargetDef.StartPrompt != ""` (`argument` or `flag:--...`), append the prompt argument/flag per `StartPrompt` (before/with extra `-- <args>...`). If `TargetDef.StartPrompt == ""` (e.g. `kimi`), leave argv bare.
   - **Step E (`--prepare` vs `exec`):**
     - If `--prepare`: return `SwitchResult` (text summary or `--json` envelope) and exit `0`.
     - If interactive `exec`: `os.Chdir(cwd)` if `--cwd` differs from process cwd; if `Mode == "prompt" && StartPrompt == ""`, print a concise stderr notice naming `transcript.md` and the prompt text before exec; then `syscall.Exec` the target binary with resolved env (identical to `gig start`).

3. **Schema-1 JSON result for `gig switch --prepare --json`:**
   ```json
   {
     "schema": 1,
     "result": {
       "mode": "canonical",
       "export_id": "261215-k8m2p4",
       "origin": { "cli": "claude", "id": "6f1c2a9e-...", "cwd": "/repo" },
       "cli": "codex",
       "model": "gpt-6.3-astra",
       "effort": "high",
       "chat": "codex:9a12b3c4-...",
       "path": "/home/user/.codex/sessions/.../rollout-...-9a12b3c4.jsonl",
       "cwd": "/repo-wt",
       "argv": ["codex", "resume", "9a12b3c4-...", "-m", "gpt-6.3-astra", "-c", "model_reasoning_effort=\"high\""],
       "env": {},
       "start_prompt": "argument",
       "prompt": null,
       "transcript_path": "/home/user/.local/state/gig/exports/261215-k8m2p4/transcript.jsonl",
       "summary_path": null
     },
     "warnings": []
   }
   ```
   *(In `prompt` mode: `chat: null`, `path: ".../transcript.md"`, `prompt: "Load and continue from..."`.)*

#### Part 2: Enrich `gig preset ls --json` (`src/cmd/gig/preset.go`)

- Add an additive `session` object (`{"cli": "...", "model": "...", "effort": "..."}`) to each preset
  row in `gig preset ls --json` — computed using the same role-resolution logic `gig preset show`
  uses for `applies.session` (fail-open / `null` only if a malformed preset cannot resolve `session`).
- Keep plain-text `gig preset ls` output **unchanged** so human table width and existing CLI tests
  stay intact.

#### Part 3: Completions, Docs, Tests & PR Evidence (`G1`)

- Shell completions in `src/cmd/gig/complete.go` for `gig switch` (sources, `--preset`, `--role`, `--cli`, `--mode`).
- Update `src/cmd/gig/skill.md`, `docs/site/skill.md`, and `docs/memory/cli/commands.md`, `docs/memory/cli/json-envelope.md`, `docs/memory/resolution/chats.md`.
- Tests covering:
  - Live ref → same CLI (`native` mode, new UUIDv4, remapped `--cwd`, model/effort preserved)
  - Live ref → cross CLI with writer (`claude` → `codex`, `claude` → `pi`, `agy` → `claude` → `canonical`)
  - Live ref → prompt-mode CLI with `start_prompt` (`claude` → `opencode`, `claude` → `agy`) and without `start_prompt` (`claude` → `kimi`, `start_prompt: ""`)
  - Export ID & `.tar.gz` archive → `--preset` & `--cli`
  - Error cases: unknown preset/CLI (exit 1/2 before any export write), non-exportable source (`gemini`, exit 1), invalid `--mode` (exit 2), `--summary`/`--redact` on existing export ID (exit 2)
  - `gig preset ls --json` includes resolved `session: {cli, model, effort}` for shipped + user presets.
- **PR Evidence (`just demo`):** CLI transcript `docs/demos/switch.demo` exercising `gig preset ls --json` and `gig switch --prepare --json` across native, canonical, and prompt modes.

---

### RG — Release & Install `gig`

**Gate (user action):** Merge `G1`, tag & publish the `gig` release (e.g. `v0.5.17`), and upgrade the
machine's `gig` binary (`brew upgrade gig` or local install) so `H1` can run real smoke verification
and pin the version floor in `hexokit`.

---

### H1 — `hexokit` Backend: Preset Metadata, `gig switch` Spawn Seam & Fork Endpoint

**Target repo:** `/home/sahil/code/sahil87/hexokit` (fresh worktree off `main`, after `RG`).

#### 1. `internal/gigsettings` & `internal/gigfacts`

- **`app/backend/internal/gigsettings/types.go`**:
  - Extend `Preset` with `Session *Applied `json:"session,omitempty"`` so `GET /api/gig/presets` passes
    each preset's resolved `{cli, model, effort}` straight to the SPA with zero extra subprocesses.
  - Extend `CLICan` with `Fork bool `json:"fork"``, `Export bool `json:"export"``, `Import bool `json:"import"``
    (already emitted by `gig clis --json`).
- **`app/backend/internal/gigfacts/gigfacts.go`**:
  - Export `CanImport(name string) bool` alongside `CanResume` / `CanFork` / `CanExport`.
- **Doctor floor (`app/backend/cmd/xk/doctor_gig.go`)**:
  - Bump minimum recommended/required gig version floor to the `RG` release tag.

#### 2. `internal/riff` — `gig switch --prepare --json` Spawn Seam

- In `app/backend/internal/riff/gig.go` & `riff.go`:
  - Add `PrepareChatSwitch(ctx, repoRoot, chatRef, agentPreset, fallbackCLI, targetDir) (*PreparedChatSwitch, error)`
    calling `exec.CommandContext` (Constitution I — argv slice, timeout `GigTimeout`, never shell string):
    - `gig switch <chatRef> --preset <agentPreset> --cwd <targetDir> --prepare --json` (when `agentPreset != ""`)
    - or `gig switch <chatRef> --cli <fallbackCLI> --cwd <targetDir> --prepare --json` (when `agentPreset == ""`, used for non-native-fork CLIs like `agy`/`copilot`/`opencode`/`kimi`).
  - Parse schema-1 envelope `{mode, export_id, cli, model, effort, chat, path, cwd, argv, env, start_prompt, prompt}`.
  - Extend `riff.ChatMode` closed set (`ChatResume`, `ChatFork`, **`ChatSwitch`** — update `ParseChatMode` and any `//exhaustive:enforce` switches per Code Quality / Code Review rules!).
  - In `SpawnObserved` when `opts.ChatMode == ChatSwitch`:
    - **Checkout mode (`Where == "checkout"`):** run `PrepareChatSwitch` with `targetDir = opts.RepoRoot` **before** opening any tmux window. Failure maps to `ValidationErr` (400/404) or `SubprocessErr` (500) with zero orphaned windows.
    - **Worktree mode (`Where == "worktree"`):** run `wt create` first so `worktreePath` (plus `WorktreeSubdir` if set) exists, then run `PrepareChatSwitch` inside the post-worktree preparation seam with `targetDir = resolvedTargetDir`. If `PrepareChatSwitch` fails, run `rollbackWorktree` so no orphaned worktree is left behind.
    - Compose pane 0's shell command from the returned `argv` (and any `env` entries) using `shellq.QuoteArgv` + `shellq.Interactive` + `shellq.WithShellFallback` (never interpolating raw strings).
    - Stamp `@rk_win_agent_preset` on the new window when `opts.AgentPreset != ""` (same behavior as fresh `riff.Spawn`).
    - When `prepared.Mode == "prompt" && prepared.StartPrompt == "" && prepared.Prompt != ""` (e.g. `kimi`), schedule `deliverDaemonTask` with `prepared.Prompt` after the window opens (reusing the existing 40 s background typed-delivery path!).
    - Surface `TransferMode` (`"native" | "canonical" | "prompt" | "fork"`) and `TargetCLI` on `riff.Result`.
  - Keep existing `ChatFork` fast path (`gig start session --fork <chat> --`) untouched when
    `agentPreset == ""` and `facts.CanFork(src.Provider)` is true.

#### 3. `POST /api/windows/{windowId}/fork` (`app/backend/api/fork.go`)

- Accept optional `agent_preset` query parameter:
  `POST /api/windows/{windowId}/fork?server=<name>[&where=checkout|worktree][&detached=true][&agent_preset=<name>]`
- Validate `agent_preset` when non-empty via `validate.ValidateAgentPresetName` and
  `CheckPickedPreset` (400 before any subprocess, matching `POST /api/riff`).
- Update capability gate:
  - When `agent_preset != ""`: require `facts.CanExport(src.Provider)` (404 naming the provider if it
    cannot export, e.g. `gemini`); set `opts.ChatMode = riff.ChatSwitch` and `opts.AgentPreset = agentPreset`.
  - When `agent_preset == ""`:
    - If `facts.CanFork(src.Provider)`: keep `opts.ChatMode = riff.ChatFork` (unchanged fast path).
    - Else if `facts.CanExport(src.Provider)`: use `opts.ChatMode = riff.ChatSwitch` (with `AgentPreset: ""`,
      fallback CLI = `src.Provider`), unlocking same-CLI chat branching for `copilot`, `agy`, `opencode`, `kimi`!
    - Else: 404 (`cannot fork or export a %q chat`).
- Window naming base:
  - Same-CLI fork (`agent_preset == ""`): keep `<sourceWindowName>-fork`.
  - Explicit preset switch (`agent_preset != ""`): `<sourceWindowName>-<agentPreset>` (with existing
    `resolveWindowName` `-2`, `-3` collision suffixing; sanitized through existing window-name rules).
- Return additive `"mode"` (`"fork" | "native" | "canonical" | "prompt"`) and `"targetCli"` fields in
  the 200 JSON response body.

#### 4. Stubs, Tests & Verification (`H1`)

- Update `app/backend/internal/testutil/gig.go` and `app/frontend/tests/e2e/_gig-stub.ts` with
  `gig switch --prepare --json` and enriched `gig preset ls --json` (`session` field).
- Go tests for:
  - `gigsettings` decoding `Preset.Session` and `CLICan.{Fork,Export,Import}`
  - `riff.Spawn` with `ChatSwitch` in checkout & worktree modes (including worktree rollback on
    prepare failure, `@rk_win_agent_preset` stamping, and `kimi` `start_prompt == ""` typed delivery)
  - `api/fork_test.go` covering `agent_preset` validation (400), non-exportable source (404),
    cross-preset switch (`claude` → `codex`, `claude` → `opencode-muse`), and `agy` same-CLI switch (`canFork=false, canExport=true`).
- Verification gates: `just lint`, `just test-backend`, `just test-backend-race`, plus one manual
  check against the live `RG` `gig` binary.
- **PR Evidence:** backend-only change (`No evidence: backend API and spawn seam — UI evidence ships in H2`), with Go test + live `gig` verification transcript in PR body.

---

### H2 — `hexokit` Frontend: `TabLauncherOverlay` A2 MRU Preset Strip & `⌘K` Parity

**Target repo:** `/home/sahil/code/sahil87/hexokit` (fresh worktree off `main`, after `H1` merges).
**Visual authority:** `docs/wiki/cmd-t-agent-switch-studies.html` (**Variant A2**).

#### 1. API Client & Preset Data (`api/client.ts`, `lib/agent-presets.ts`, `hooks/use-machine-agent-presets.ts`)

- Extend `FabAgentPreset` with `session?: { cli: string; model: string; effort: string }` and
  `GigCLICan` with `fork?: boolean; export?: boolean; import?: boolean` (populated from `GET /api/gig/presets`).
- Expose a cached `useGigLauncherData()` (or extend `useMachineAgentPresets`) returning `{ presets, clis, machineDefault }` so `TabLauncherOverlay` renders with zero loading flicker when `⌘T` / `⌘D` blooms.
- Update `forkWindow(server, windowId, where, detached, agentPreset?)` in `app/frontend/src/api/client.ts`
  to pass `&agent_preset=<encodeURIComponent(agentPreset)>` and return `{ server, session, window, windowId, worktreePath?, mode?, targetCli? }`.
- Add pure MRU store (`hexokit-launcher-preset-mru` in `localStorage`, max 3 preset names):
  - Filters out deleted/unknown names against the live preset list.
  - Seeds with up to 3 diverse presets (preferring distinct `session.cli` values different from the
    inherited default, e.g. `codex`, `pi-gemini`, `antigravity`) on first use when storage is empty.
  - Selecting any preset from the popover or chips promotes it to index `0`.

#### 2. Pure Launcher Model (`app/frontend/src/lib/tab-launcher.ts` + `tab-launcher.test.ts`)

- Extend `TabLauncherContext`:
  - `canExport: boolean` (from `launcherWindow?.agentCanExport === true`)
  - `selectedPreset: FabAgentPreset | null` (`null` = `Auto`)
  - `inheritedPreset?: FabAgentPreset`
  - `cliCaps?: ReadonlyMap<string, { canExport: boolean; canImport: boolean; canFork: boolean }>`
- Widen Row 2 (`fork-here`, `fork-wt`) availability:
  - When `selectedPreset === null`: enabled if `canFork || canExport` (unlocks `agy`, `copilot`, `opencode`, `kimi`).
  - When `selectedPreset !== null`: enabled if `canExport` (non-exportable source shows `${agentProvider} cannot export`).
  - Blank shell / untracked pane keeps `"no active agent"` / `"session not tracked"`.
- Add pure helpers:
  - `resolveTransferMode(srcCli, targetCli, cliCaps)` → `"native" | "canonical" | "prompt" | null`
  - `titleForOption(option, ctx)` & updated `subtitleForOption(option, ctx)`:
    - Row 1 (`agent-here`, `agent-wt`): `"Start new agent"` (when `Auto`) or `"Start <preset.name>"` with `<cli> · <model> · <effort>` subtitle.
    - Row 2 (`fork-here`, `fork-wt`): `"Fork <srcCli> chat"` (when `Auto`), `"Fork → <preset.name>"` (same CLI override), or `"Switch → <preset.name>"` (cross-CLI), paired with the transfer fidelity badge (`native` / `canonical` / `prompt`).

#### 3. `TabLauncherOverlay` Variant A2 UI (`components/tab-launcher-overlay.tsx` + `tab-launcher-overlay.test.tsx`)

- Mount the **A2 preset bar** between the header (`New Tab / Split`) and the 2×3 matrix whenever
  `presets.length > 0` (gracefully omitted when gig is absent):
  - **Quick row**: `[● Auto]` + up to 3 MRU chips (`[<CliIcon /> <preset.name>]`, reusing HexoKit's
    existing `@lobehub/icons` CLI glyph component) + `[All N ▾ P]` toggle button.
  - **Resolved subline**: left shows `session: <cli> · <model> · <effort>` (or `inherited: <name> (...)`
    when `Auto`), right shows the fidelity badge (`<src> → <target> · canonical`, `native`, or `prompt`).
  - **Searchable popover (`P` or click `All N ▾`)**:
    - Anchored over the card, auto-focuses search input (filters by preset name, CLI, or model).
    - Lists `Auto (inherited / same CLI)` first, then `Custom` group, then `Built-in` group, each row
      showing CLI icon, preset name, `<cli> · <model> · <effort>`, and transfer mode badge.
    - `↑`/`↓` + `Enter` picks and closes popover, returning focus cleanly to the matrix; `Esc` closes
      popover without dismissing the whole `⌘T` overlay!
  - **Keyboard inside bloomed matrix (popover closed)**:
    - `[` / `]` cycle presets (`Auto` + full list)
    - `P` opens the searchable preset popover
    - `Tab` toggles `New Tab / Split`
    - `↑↓←→` + `Enter` and `1`–`6` launch immediately (unchanged)
    - `Esc` dismisses the overlay
- Update `onLaunch(actionId, destination, agentPreset?)` and `executeTabLauncherAction` in `app.tsx`:
  - Row 1 (`agent-here`, `agent-wt`) passes `agentPreset` into `spawnRiff` (both `tab` and `split`).
  - Row 2 (`fork-here`, `fork-wt`) passes `agentPreset` into `forkWindow` (both `tab` and `split`),
    toasting the returned mode (e.g. `"Switched to codex (canonical)"`).
  - Row 0 (`term-here`, `term-wt`) ignores `agentPreset`.

#### 4. Command Palette Parity (Constitution V — `app/frontend/src/lib/palette/fork.ts`, `app.tsx`)

- When `currentWindow.agentCanExport === true` and presets are available, register two `subList`
  palette actions alongside existing fork actions:
  - `Tab: Switch Agent…` (same directory, new tab)
  - `Tab: Switch Agent in New Worktree…` (new worktree, new tab)
- Picking a preset from the sub-list calls `forkWindow(server, windowId, where, false, preset.name)`.
- Also update `canForkWindow` / `row-flyout-card.tsx` (or keep `Fork` gated on `agentCanFork || agentCanExport` so non-native-fork CLIs like `agy`/`copilot`/`opencode`/`kimi` can also branch from the sidebar flyout).

#### 5. Tests, Docs & PR Evidence (`H2`)

- **Unit tests (Vitest):** `tab-launcher.test.ts`, `tab-launcher-overlay.test.tsx` (A2 chips, MRU
  promotion, `[`/`]` cycling, `P` popover search + `Esc` layering, `1`–`6` suppressed while searching,
  no-gig fallback), `palette/fork.test.ts`, `app.test.tsx`.
- **Playwright e2e (`app/frontend/tests/e2e/`):** add spec with `Proves:` / `Steps:` JSDoc comments
  (Constitution § Test Intent Comments) verifying `⌘T` and `⌘D` preset strip, `P` search popover,
  MRU persistence across re-open, switching an active `claude` / `agy` tab to `codex`, and `⌘K`
  `Tab: Switch Agent…`.
- **PR Evidence (`just demo`):** add `app/frontend/tests/demo/cmd-t-agent-switch.demo.ts` and record
  Before/After desktop (1280×800) + mobile (375×812) videos (`just demo cmd-t-agent-switch --before`).
- **Verification gates:** `just lint`, `just test`, `just build`.
- **Memory hydration:** update `docs/memory/hexokit/xk-riff.md`, `docs/memory/hexokit/api-and-sockets.md`,
  `docs/memory/hexokit/ui/dialogs-and-state.md`, and `docs/memory/hexokit/ui/keyboard-and-palette.md`.
