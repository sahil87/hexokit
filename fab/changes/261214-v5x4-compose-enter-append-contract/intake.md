# Intake: Compose Box Enter-Key & Append Contract

**Change**: 261214-v5x4-compose-enter-append-contract
**Created**: 2026-12-14

## Origin

> "First, I want to lock down the product expectation of how the compose box is supposed to work (save this in specs)
> Enter - append to terminal and send
> Shift+Enter - new line within the componse box
> Alt+Enter - append to terminal, don't send
> Cmd+Enter - append to terminal, send"

Conversational design session (`/fab-discuss`) walked through a 4×4 matrix (4 commands × 4 compose/terminal text states), compared shipped behavior against target behavior, resolved every edge case, and locked the contract in [`docs/specs/compose.md`](../../../docs/specs/compose.md) (linked in `docs/specs/index.md`). The user then confirmed implementation (`proceed`).

Key decisions locked in conversation:
- **Enter** and **Cmd/Ctrl+Enter** both append to terminal and send (on empty compose box, both send bare Enter `\r` in S1 and S2, completing `Alt+Enter` → `Enter` and matching terminal prompt confirmation).
- **Shift+Enter** inserts a local newline `\n` inside the compose box across all states.
- **Alt+Enter** appends to terminal via **bracketed paste** (`paste-buffer -p`) without sending (no-op when empty; desktop-only).
- **Literal append** (State 4 — compose has text, terminal already has text): exact bytes pasted at terminal cursor with no magic space/newline separator.
- **Human compose allows existing drafts; unattended sends keep `draft_present`**: interactive compose-box sends (`POST /api/windows/:windowId/send` with `target:""`) allow existing text in the terminal composer, while automated/unattended sends (`operator`, `cron`, `autopilot`, `pr-nudge`, `rk mux send`, `target:"agent"`) retain `DraftPresent`.
- **Quake drawer (`quake`)** matches the normal compose box (`Enter` / `Cmd+Enter` send, `Shift+Enter` local `\n`, `Alt+Enter` bracketed append to the operator pane without sending; empty `Enter` / `Cmd+Enter` sends bare Enter on the `Terminal` segment and no-ops on `Tasks`/`Activity`/`Cron`).
- **Selection broadcast (`broadcast`)** stays a safe subset: `Cmd/Ctrl+Enter` is the sole send chord, `Enter` and `Shift+Enter` insert local `\n`, and `Alt+Enter` is disabled/no-op.
- **On-screen buttons**: desktop card shows both **Insert** (`Alt+Enter`) and **Send** (`Enter` / `⌘Enter`) with visible keycap hints/pills and tooltips for discoverability; mobile keeps **Send** + **`⏎`** local-newline chip (`Alt+Enter`/Insert stays desktop-only).
- **Ownership**: 100% in `xk` (HexoKit); zero changes in `gig`.

## Why

1. **Broken mental model today**: Plain `Enter` in the main compose strip currently stages text without sending (`insert-line`) while plain `Enter` in the quake drawer sends immediately (`submit`). Users expecting chat/terminal ergonomics press `Enter` and watch their prompt sit unsent; shell users expect `Enter` to run their command.
2. **Broken `Alt+Enter` → `Enter` & mixed-input workflows**: `internal/inject.Engine.Send` unconditionally enforces `DraftPresent` and whole-composer `ComposerChanged` equality. Whenever the terminal composer already holds text (typed in xterm or staged via `Alt+Enter`), pressing `Enter` or `Cmd+Enter` fails with `409 draft_present`.
3. **Unsafe multi-line `Alt+Enter`**: Today `Alt+Enter` sends `mode: "raw"` (unbracketed paste, no echo probe), which executes every line before the last in `bash`/`zsh` when staging a multi-line draft created with `Shift+Enter`, violating "don't send".
4. **Discoverability**: Users need visible keycap hints/pills on the **Insert** and **Send** buttons and accurate placeholder microcopy so the 4-chord contract is immediately obvious.

## What Changes

### 1. Product Spec (`docs/specs/compose.md`, `docs/specs/index.md`, `docs/specs/api.md`)
- `docs/specs/compose.md` (already drafted in working tree) and its link in `docs/specs/index.md` are committed as part of this change.
- Update `docs/specs/api.md` § `POST /api/windows/:windowId/send` to document interactive (`target:""`) append semantics (allowing existing composer drafts) vs. `target:"agent"` retaining `draft_present`.

### 2. Backend Injection Engine (`app/backend/internal/inject/inject.go`, `app/backend/internal/inject/inject_test.go`)
- Add `AllowDraft bool` to `inject.SendOpts` (default `false`, preserving `DraftPresent` for every existing unattended/CLI/daemon caller: `rk mux send`, `operator`, `cron`, `autopilot`, `pr-nudge`, `target:"agent"`).
- In `guardComposer(frame, opts)`: when `opts.AllowDraft` is `true`, skip returning `DraftPresent{}` (still check `opts.Unattended && !c.Found` as before).
- `probeEcho` already verifies novelty (`CountOccurrences > baseCount`) against the pre-paste `baseline`, so appending into a non-empty composer already proves the newly pasted fragment landed.
- In `submitStaged` / `verifyStagedComposer`: capture `baseComposer := scanFrameComposer(baseline)`. When `opts.AllowDraft` is `true` and the baseline already held non-ghost composer text (`baseComposer.Found && baseComposer.Text != "" && !baseComposer.Ghost`):
  - Do NOT reject the combined composer with `ComposerChanged{}` merely because `staged.Text` includes pre-existing text ahead of/around `text`. Instead, accept the staged composer when `staged.Found` (or `!opts.Unattended`), and pass `staged.Text` (the combined buffer) into `verifySubmit` so post-Enter verification confirms the combined buffer submitted/cleared cleanly.
  - Keep `verifyStagedComposer` strict when `opts.AllowDraft` is `false` (or when baseline had no existing draft).
- Unit tests in `inject_test.go`:
  - `AllowDraft: true` + `Submit: true` against a composer holding existing text appends literally, passes novelty probe, sends Enter, verifies submission of the combined buffer.
  - `AllowDraft: true` + `Submit: false` against a composer holding existing text appends literally, passes novelty probe, withholds Enter.
  - `AllowDraft: false` (default) still returns `DraftPresent{}` when composer holds text.
  - `AllowDraft: true` still returns `ProbeFailure{}` if the pasted fragment fails to echo (safety net intact).

### 3. Backend Send Route (`app/backend/api/send.go`, `app/backend/api/send_test.go`)
- In `handleWindowSend`:
  - Derive `allowDraft := body.Target == ""` (interactive human compose pane target allows appending onto existing terminal text; `target:"agent"` keeps `allowDraft = false`).
  - `case "submit"`: `agentSendEngine.Send(ctx, tmuxAdapter, server, paneID, body.Text, inject.SendOpts{Submit: true, AllowDraft: allowDraft})`
  - `case "insert-line"`: `agentSendEngine.Send(ctx, tmuxAdapter, server, paneID, body.Text, inject.SendOpts{Submit: false, AllowDraft: allowDraft})`
  - `case "raw"`: unchanged (`SendRaw`) — retained because `quake-terminal.ts` uses `"raw"` for uploaded file paths.
  - `case "enter"`: unchanged (`PressEnter`).
- Update `api/send_test.go` to cover `target:""` allowing existing draft on `submit` and `insert-line`, while `target:"agent"` still returns `409 draft_present`.

### 4. Shared Enter-Key Classifier (`app/frontend/src/lib/compose-keys.ts`, `app/frontend/src/lib/compose-keys.test.ts`)
- Update `classifyComposeEnter(key, surface)`:
  - Non-Enter or `isComposing === true` → `"default"`
  - `metaKey || ctrlKey`:
    - `shiftKey === true` → `"default"` (unconsumed, bubbles to global `zen-toggle` `⇧⌘⏎` / `⇧Ctrl+⏎`)
    - `shiftKey === false` → `"submit"` (all 3 surfaces: `"strip"`, `"quake"`, `"broadcast"`)
  - `altKey` (without Meta/Ctrl):
    - `"strip"` and `"quake"` → `"insert"`
    - `"broadcast"` → `"default"` (or left ignored at call site; keeping `"broadcast"` returning `"default"` makes the classifier itself declare that broadcast has no insert)
  - `shiftKey` → `"default"` (native local `\n` across all 3 surfaces — removes the old `"quake"` overload of `"insert-line"` for local newline!)
  - Plain `Enter`:
    - `"strip"` and `"quake"` → `"submit"`
    - `"broadcast"` → `"default"` (local `\n`)
- Add `composeInsertKeycap()` helper alongside `composeSubmitKeycap()` returning platform-formatted Alt+Enter keycap (`⌥⏎` on macOS, `Alt+⏎` on Win/Linux — or `⌥Enter` / `Alt+Enter` matching `composeSubmitKeycap`'s `⌘Enter` / `Ctrl+Enter` convention, e.g. `⌥Enter` / `Alt+Enter` for tooltips and compact `⌥⏎` / `Alt+⏎` or consistent helper). Keep `composeSubmitKeycap()` for `⌘Enter` / `Ctrl+Enter`.
- Note: `"insert-line"` can be removed from `ComposeEnterAction` (now `"submit" | "insert" | "default"`) since `"insert"` is the sole append-without-send action! (Backend wire mode `"insert-line"` stays as the wire token in `WindowSendMode` to avoid unnecessary API churn.)

### 5. Docked Compose Strip (`app/frontend/src/components/compose-strip.tsx`, `app/frontend/src/components/compose-strip.test.tsx`)
- Wire mode mapping in `send(mode)`:
  - `mode === "submit"`: `empty ? "enter" : "submit"` (so both `Enter` and `Cmd/Ctrl+Enter` send bare Enter `\r` when compose box is empty, and bracketed append + probe + Enter when non-empty).
  - `mode === "insert"`: no-op when empty (keydown still consumed, no local `\n`); when non-empty, send wire mode `"insert-line"` (bracketed append + echo probe, no Enter).
- Selection broadcast (`isSelectionTarget`):
  - `classifyComposeEnter(…, "broadcast")` returns `"submit"` only for shift-less `Cmd/Ctrl+Enter`, `"default"` for plain `Enter`, `Shift+Enter`, and `Alt+Enter` (non-submit actions are never sent; `Insert` button disabled/hidden or disabled per existing `canInsert` rule).
- On-screen buttons & discoverability (desktop card form):
  - **Insert** button (`data-testid="compose-strip-insert"`, `aria-label="Insert without sending"`): fires `send("insert")`, renders visible keycap pill inside the button (`⌥⏎` on macOS / `Alt+⏎` on Win/Linux) + `Tip` (`label="Append to terminal without sending"`, `kbd={composeInsertKeycap()}`).
  - **Send** button (`data-testid="compose-strip-send"`, `aria-label="Send text"`): fires `send("submit")`, renders visible keycap pill (`⏎` on desktop card) + `Tip` (`label="Append to terminal and send"`, `kbd={`Enter / ${composeSubmitKeycap()}`}`). Remains enabled when empty (neutral secondary face; accented when text present).
  - Mobile (coarse pointer): keeps **Send** + **`⏎`** local-newline chip (`compose-strip-newline`); **Insert** button remains fine-pointer-only.
- Placeholder microcopy (fine pointer):
  - Terminal target: `Compose — Enter sends · ⇧Enter newline · {insertKeycap} inserts · ↑ history · Esc → terminal` (concise, accurate to all chords).
  - Selection broadcast: `Compose prompt — {submitKeycap} sends to all selected` (unchanged).
  - Coarse pointer: `→ {name}…` (unchanged).

### 6. Quake Drawer Docked Compose (`app/frontend/src/components/quake-terminal.tsx`, `app/frontend/src/lib/quake-terminal.ts`, `app/frontend/src/components/quake-terminal.test.tsx`)
- Align `QuakeTerminal` docked compose keydown with `classifyComposeEnter(…, "quake")`:
  - `action === "submit"`:
    - Non-empty text → `sendOperatorMessage(server, target, value)` (existing operator chat lane, clears draft & pushes history on success).
    - Empty/whitespace-only text → when `segment === "terminal"`, send bare Enter to the operator pane (`sendToWindow(server, target.window.windowId, "", "enter")`); when on `Tasks`/`Activity`/`Cron`, no-op (prevents blind Enter into a hidden pane).
  - `action === "insert"` (`Alt+Enter`):
    - Non-empty text → append to operator pane without sending via a shared helper in `lib/quake-terminal.ts` (calling `sendToWindow(server, target.window.windowId, value, "insert-line")`, clearing the draft on success and recording errors in `compose.error` on failure).
    - Empty/whitespace-only text → no-op (consumed).
  - `action === "default"` (`Shift+Enter`, IME, `⇧⌘⏎`): falls through to native textarea (`Shift+Enter` inserts local `\n` natively; `⇧⌘⏎` bubbles).
- Update the quake compose header hint & desktop affordances:
  - Header hint: `Enter sends · ⇧Enter newline · {insertKeycap} inserts · Esc back to terminal` (or visible Insert + Send pills matching the compose strip's discoverability).
  - Add clickable **Insert** (`⌥⏎` / `Alt+⏎`) and **Send** (`⏎`) controls in the quake compose footer/row so mouse users have parity with the normal compose strip.

### 7. Tests & PR Evidence
- Backend unit tests: `app/backend/internal/inject/inject_test.go`, `app/backend/api/send_test.go` (`just lint`, `just test-backend`).
- Frontend unit tests: `app/frontend/src/lib/compose-keys.test.ts`, `app/frontend/src/components/compose-strip.test.tsx`, `app/frontend/src/components/quake-terminal.test.tsx` (`just test-frontend`).
- Playwright e2e: update `app/frontend/tests/e2e/compose-strip.spec.ts` (and any other e2e specs asserting the old `Enter` = `insert-line` behavior) with updated `Proves:`/`Steps:` JSDoc comments per Constitution § Test Intent Comments.
- PR evidence: `app/frontend/tests/demo/compose-enter.demo.ts` via `just demo compose-enter --before` (desktop + mobile) demonstrating `Shift+Enter` multi-line → `Alt+Enter` bracketed append → `Enter` submit, plus direct `Enter` and `Cmd+Enter` sends.

## Affected Memory

- `run-kit/ui/compose-and-bottom-bar`: (modify) Update Enter-key policy (`Enter` & `Cmd/Ctrl+Enter` = append + send, bare Enter on empty; `Alt+Enter` = bracketed append without sending), wire-mode mapping (`insert` → `insert-line`), desktop Insert/Send keycap pills, and placeholder microcopy; record design decision superseding `260802-lj98`'s Enter=insert-line split.
- `run-kit/ui/quake-terminal`: (modify) Document quake docked compose alignment (`Alt+Enter` bracketed append to operator pane, empty `Enter`/`Cmd+Enter` bare Enter on `Terminal` segment, Insert/Send hints).
- `run-kit/agent-send`: (modify) Document `inject.SendOpts.AllowDraft` for interactive human compose-box sends vs. `DraftPresent` retention on unattended/agent-targeted sends.
- `run-kit/api-and-sockets`: (modify) Document `POST /api/windows/{id}/send` interactive `target:""` append semantics vs. `target:"agent"` `draft_present` hold.

## Impact

- **Backend**: `app/backend/internal/inject/inject.go`, `app/backend/api/send.go`, plus colocated `*_test.go`.
- **Frontend**: `app/frontend/src/lib/compose-keys.ts`, `app/frontend/src/components/compose-strip.tsx`, `app/frontend/src/components/quake-terminal.tsx`, `app/frontend/src/lib/quake-terminal.ts`, plus colocated `*.test.ts(x)` and Playwright e2e/demo specs under `app/frontend/tests/`.
- **Docs**: `docs/specs/compose.md`, `docs/specs/index.md`, `docs/specs/api.md`, and the four `docs/memory/run-kit/` files above.
- **No `gig` or `app/desktop/` changes** (purely in `xk` backend + web SPA).

## Open Questions

None — all matrix cells and companion decisions were explicitly resolved in discussion and recorded in `docs/specs/compose.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `Enter` and `Cmd/Ctrl+Enter` both append to terminal and send; on empty compose box (S1 & S2), both send bare Enter (`\r`) | Discussed — user explicitly chose bare Enter for S1 and S2 in the matrix review and approved `docs/specs/compose.md` | S:100 R:90 A:95 D:100 |
| 2 | Certain | `Shift+Enter` inserts a local `\n` inside the compose box across all 4 states; `Shift+Cmd/Ctrl+Enter` remains unconsumed for `zen-toggle` | Discussed — user confirmed `Shift+Enter` behavior; `zen-toggle` carve-out is an existing codebase invariant | S:100 R:95 A:100 D:100 |
| 3 | Certain | `Alt+Enter` uses bracketed paste (`paste-buffer -p`, wire mode `"insert-line"`) without Enter, literal bytes (no magic space/newline), desktop-only | Discussed — user asked about bracketed paste, confirmed literal append (question 2: yes), and confirmed desktop-only `Alt+Enter` | S:100 R:90 A:95 D:100 |
| 4 | Certain | Human compose-box sends (`target:""`) set `AllowDraft: true` in `inject.SendOpts`; unattended sends (`operator`, `cron`, `rk mux send`, `target:"agent"`) keep `DraftPresent` hold | Discussed — user explicitly confirmed question 3 (yes) and ownership fully within `xk` | S:100 R:85 A:95 D:100 |
| 5 | Certain | Selection broadcast (`broadcast`) remains a subset where `Cmd/Ctrl+Enter` is the sole send chord, `Enter`/`Shift+Enter` insert local `\n`, and `Alt+Enter` is disabled/no-op | Discussed — user explicitly confirmed selection drawer as a subset with `Cmd+Enter` as the only send | S:100 R:95 A:100 D:100 |
| 6 | Certain | Quake drawer (`quake`) matches normal compose (`Enter`/`Cmd+Enter` send, `Shift+Enter` local `\n`, `Alt+Enter` bracketed append to operator pane); empty `Enter`/`Cmd+Enter` sends bare Enter only on `Terminal` segment and no-ops on `Tasks`/`Activity`/`Cron` | Discussed — user asked for quake parity with normal compose; non-terminal segment safety guard prevents blind Enter into a hidden pane | S:90 R:90 A:90 D:90 |
| 7 | Confident | Keep existing wire mode token `"insert-line"` on `POST /api/windows/:windowId/send` (already implements bracketed paste without Enter) and retain `"raw"` for `quake-terminal.ts` file-path upload inserts | Codebase inspection confirmed `api/send.go` `"insert-line"` already calls `Send(..., Submit: false)` and `quake-terminal.ts:832` depends on `"raw"`; zero breaking wire changes | S:85 R:90 A:95 D:85 |
| 8 | Confident | Desktop compose card renders visible keycap pills inside both **Insert** (`⌥⏎`/`Alt+⏎`) and **Send** (`⏎`) buttons alongside tooltips and updated placeholder microcopy; mobile keeps **Send** + **`⏎`** | Discussed — user explicitly requested showing both Send and Insert with enough hints/pills for discoverability | S:90 R:95 A:90 D:85 |

8 assumptions (6 certain, 2 confident, 0 tentative, 0 unresolved).
