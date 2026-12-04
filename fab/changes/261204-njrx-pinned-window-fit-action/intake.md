# Intake: Fit Action for Size-Pinned Windows

**Change**: 261204-njrx-pinned-window-fit-action
**Created**: 2026-12-04

## Origin

Conversational. Started in a `/fab-discuss` session from a phone screenshot with the report:

> the top part is cut - this happens only on codex

followed by a second screenshot of a normal window ("this is how it should generally look - the terminal's blue line").

Investigation in that session established the cause (below), three directions were offered (HexoKit adapts / fab changes its fallback / leave it), and the user chose **"HexoKit adapts"**. Within that direction two mechanisms were compared — panning the visible slice vs. a "fit" action — and one open decision was put to the user: tap vs. automatic release. The user answered:

> start one with tap

Key decisions reached in the conversation, all carried into this intake:

- The fix lives in HexoKit, not fab-kit.
- Mechanism is **Fit** (remove the size pin), not panning.
- Fit is an **explicit user tap**, never automatic.

## Why

**The problem.** A tmux window that carries a window-level `window-size manual` option ("pinned") does not follow HexoKit's managed sizing policy (`set -g window-size smallest` + `setw -g aggressive-resize on` in `configs/tmux/default.conf`). When a viewer smaller than the pinned window attaches, tmux shows only a slice of the window around the cursor. On a phone the result is that the top rows — including the `pane-border-status top` header line (the "blue line") — and the right-hand columns are simply not visible, and lines appear cut mid-word instead of wrapping.

Observed live on the user's `fab_kit` tmux server:

```
skill-optimization:7 fab-ycag-apply 200x50 panes=1 window-size=manual
skill-optimization:8 fab-2izi-apply 200x50 panes=1 window-size=manual
skill-optimization:9 fab-76my-apply 200x50 panes=1 window-size=manual
phone client: 57x43 viewing skill-optimization:fab-76my-apply
```

The phone sees a 57×43 slice of a 200×50 window: the top 7 rows and the right 143 columns are off-view.

**Where pinned windows come from.** fab-kit's dispatch opens a stage worker in its own detached window pinned to a constant 200×50 when the planned side-by-side split would fall below its geometry floor (`dispatch.min_cols`/`dispatch.min_rows`, defaults 50/18) — `OpenManualWindow` in `fab-kit/src/go/fab/internal/pane/create.go` runs:

```
tmux new-window -d -P -F '#{pane_id} #{window_id}' -n <name> -c <dir> <cmd>
tmux set-option -w -t <window_id> window-size manual
tmux resize-window -t <window_id> -x 200 -y 50
```

With a phone as the viewer the split is always below the floor (45% of 57 columns ≈ 25), so every pane-dispatched worker lands in a pinned window. That is why the user sees it "only on codex": in their setup codex stages are the ones dispatched as separate tmux workers. A user's own `resize-window` produces the same pinned state (tmux sets `window-size manual` on the window), so the problem is not fab-specific.

**If we don't fix it.** Every pinned window is unreadable from any smaller viewer, with no in-product explanation and no way out short of running tmux commands by hand. It also sits outside the invariant the managed conf exists to guarantee ("a window is never wider than the narrowest client currently viewing it" — `docs/memory/run-kit/configuration.md` § Multi-viewer sizing guard, which explicitly rejected `manual` sizing as "freeze everyone"). The pane-status draw defect that guard protects against needs a pane with a non-zero x-offset, so today's single-pane worker windows do not trigger it — but a split inside a pinned window viewed from a narrower client would.

**Why this approach.** Removing the pin returns the window to the same policy as every other HexoKit window, after which the agent TUI reflows to the viewer's width and the header line is back. It is one tmux command, needs no stored state, and covers any pinned window regardless of who pinned it. Alternatives considered:

- *Panning* (`refresh-client -U/-D/-L/-R`) — rejected. The TUI has laid its text out for the pinned width (200 columns), so reading through a 57-column view means panning sideways on every line; and a vertical swipe on touch already means scrollback (the SGR-wheel handler in `terminal-client.tsx`), so vertical panning would need a new gesture.
- *Automatic release* when a HexoKit viewer opens a pinned window — rejected for now. The pin was set deliberately (by fab, or by the user's own `resize-window`); releasing it silently overrides another writer's explicit choice. The cost of the tap is one tap per pinned window.
- *Changing fab-kit's fallback* — out of scope; the user chose the HexoKit-side fix.

## What Changes

### 1. Backend: derive size and pin state per window

The window snapshot gains three derived fields. All come from tmux in the existing `list-windows` call — no extra subprocess, no stored state (Constitution II, X).

In `app/backend/internal/tmux/tmux.go`, `listWindows` builds a tab-delimited format from a `fields` slice. Add three fields (anywhere before the trailing legacy-note field, which MUST stay last so `parseWindows` can rejoin its tail):

```
#{window_width}
#{window_height}
#{window-size}
```

`#{window-size}` is the tmux option read through format expansion. Verified on a throwaway tmux 3.8 server: it reads `manual` on a window with the window-level override and the server's global value (`smallest` under the managed conf) on every other window.

`WindowInfo` gains (JSON names are the proposed contract):

```go
Width      int  `json:"width,omitempty"`      // window_width
Height     int  `json:"height,omitempty"`     // window_height
SizePinned bool `json:"sizePinned,omitempty"` // effective window-size == manual
```

`parseWindows` parses them; unparsable or empty width/height degrade to 0 and `SizePinned` to false (the notice then simply does not render). If the effective `window-size` value becomes a closed set in Go code, it follows the code-quality rule (named type + constants + `Parse` function, never a bare string).

Frontend `Window` type in `app/frontend/src/types.ts` gains `width?: number; height?: number; sizePinned?: boolean`.

### 2. Backend: the Fit endpoint

New route beside the other window verbs in `app/backend/api/router.go`:

```
POST /api/windows/{windowId}/fit
```

- Server selection follows the existing convention (`serverFromRequest(r)`, the `?server=` query the client adds through `withServer`).
- Window ID validated with the existing `parseWindowID`; invalid → `400 {"error":"Invalid window ID"}`.
- No request body.
- Action: remove the window-level pin — the equivalent of

  ```
  tmux set-option -w -u -t <windowId> window-size
  ```

  through `internal/tmux` (`exec.CommandContext` with the standard tmux timeout — Constitution I, § Process Execution). The existing `UnsetWindowOption(ctx, windowID, server, option)` already issues exactly `set-option -wu -t <id> <option>`; add a named wrapper (e.g. `ReleaseWindowSizePin`) rather than passing the raw option string from the handler.
- Idempotent: unsetting an option that is not set succeeds in tmux, so a Fit on an unpinned window returns success.
- Response: `200 {"ok": true}`; tmux failure → `500` with the error text, matching `handleWindowRename`.

Verified behavior of the unset on a throwaway server (global `window-size smallest`, `aggressive-resize on`, `pane-border-status top`):

```
pinned + 57x43 client attached:  pinned 200x50  opt=manual
after set-option -w -u window-size:  pinned 57x42  opt=smallest
after the client detached:        pinned 57x42  opt=smallest
```

The window resizes immediately on the unset alone — no `resize-window` call is needed (and `resize-window` must not be used: it re-sets `window-size manual` on the window).

Frontend API client (`app/frontend/src/api/client.ts`): `fitWindow(server, windowId): Promise<{ ok: boolean }>` following the `killWindow`/`renameWindow` shape.

No polling after the call (code-quality anti-pattern): the changed `width`/`height`/`sizePinned` arrive on the existing SSE `sessions` stream.

### 3. Frontend: the pinned-size notice

A one-row notice at the top of the tty tile on the Terminal route (the `case "tty"` branch of `surface-layout.tsx`, which wraps `TerminalClient`), on both desktop and mobile.

**When it renders** — both conditions hold:

1. the tile's window has `sizePinned === true`, and
2. the window's size differs from what this view would get unpinned: `width !== cols` or `height !== rows − statusLines`, where `cols`/`rows` are the tile's live xterm grid and `statusLines` is the tmux status line the attach client spends (1 under the managed conf — a client of 57×43 yields a 57×42 window).

Condition 2 covers both directions: a pinned window larger than the view (the phone case — content is clipped) and a pinned window smaller than the view (a desktop tile showing a small pinned window with tmux's margin fill). It must NOT fire for a pinned window that already matches the view. Until the terminal has a measured grid, render nothing.

**Copy** (monospace, one row, never wraps — truncate the middle clause first on a narrow tile):

```
Pinned 200×50 · this view 57×43 · Fit
```

`200×50` is the window's `width×height`; `57×43` is the view's grid. `Fit` is a button built from the shared `Control` primitive (touch target per the `coarse:` sizing conventions), with a tooltip/aria-label that says what it does: "Remove the size pin so this tab follows its viewers".

**Behavior of Fit**: calls `fitWindow(server, windowId)`. While the request is in flight the button is disabled. On success nothing is set locally — the next SSE snapshot reports `sizePinned: false` and the notice unmounts. On failure, a toast with the error (existing toast pattern); the notice stays.

**Layout**: the notice is a `shrink-0` row above the terminal inside the tile's flex column, so the terminal's fit recomputes rows for the remaining height (one row fewer while the notice shows). It is not an overlay — it must not cover terminal content, and it must sit clear of the mobile quake-terminal tongue (the `absolute top-0 h-9 w-16` centered tab; keep the `Fit` button out from under it — left- or right-align the row's interactive part).

Out of this change: Board panes (`board-pane.tsx`) and the quake terminal (`quake-terminal.tsx`) also mount `TerminalClient` but do not get the notice in v1.

### 4. Command palette action

Constitution V: every UI-reachable action is registered in the palette. Add a palette action in the window-scoped action group in `app.tsx` (beside `window-set-color`, `window-set-note`, …):

- id: `window-fit-size`
- label: `Tab: Fit to Viewers` (palette labels use the `Tab:` prefix for window actions)
- listed only when the current window has `sizePinned === true`
- `onSelect`: the same `fitWindow` call and failure toast as the notice button

### 5. Tests and evidence

- **Go unit**: `parseWindows` parses the three new fields (pinned, unpinned, empty/unparsable values); the Fit handler (invalid ID → 400, success → 200, tmux error → 500) using the existing handler-test seam.
- **Go real-tmux test**: a pinned window under a smaller client resizes after the release call, in the style of `internal/tmux/pane_status_wedge_test.go` (private socket, never the user's server).
- **Frontend unit** (Vitest): notice visibility matrix (pinned × matching/larger/smaller × no grid yet), Fit click calls the client and disables in flight, palette action presence gated on `sizePinned`.
- **Playwright e2e** (`app/frontend/tests/e2e/`, run through `just test-e2e` / `just pw` only): on the e2e tmux socket, pin a window (`set-option -w window-size manual` + `resize-window -x 200 -y 50`), open it at the mobile viewport, assert the notice text and that the pane header line is not visible; tap Fit; assert the notice is gone and the header line is visible. Each `test()` carries the **Proves:**/**Steps:** JSDoc block and the file opens with the shared-setup header comment (Constitution § Test Intent Comments).
- **PR evidence** (Constitution § PR Evidence): `just demo <name> --before` recordings on both desktop (1280×800) and mobile (375×812) projects — Before shows the clipped pinned window on the base branch, After shows the notice, the tap, and the reflowed window. Web lane only; no shell-lane recording is required unless the diff touches `app/desktop/src/` or shell-only SPA paths.
- Verification gates per `fab/project/code-quality.md`: `just lint`, backend tests, frontend type check, `just test`, `just build`.

## Affected Memory

- `run-kit/ui/terminal`: (modify) the pinned-size notice — render conditions, the status-line-adjusted comparison, Fit behavior, and the placement relative to the mobile tongue
- `run-kit/api-and-sockets`: (modify) the `POST /api/windows/{windowId}/fit` row and the `fitWindow` client function; the three new window fields on the sessions payload
- `run-kit/tmux-sessions`: (modify) the derived `width`/`height`/`sizePinned` window fields and the `#{window-size}` format read
- `run-kit/configuration`: (modify) § Multi-viewer sizing guard — a window-level `window-size manual` pin escapes the guard; Fit is the user-driven way back under it
- `run-kit/ui/keyboard-and-palette`: (modify) the `Tab: Fit to Viewers` palette action and its `sizePinned` gate

## Impact

- **Backend**: `app/backend/internal/tmux/tmux.go` (`listWindows` fields, `WindowInfo`, `parseWindows`, the release wrapper), `app/backend/api/windows.go` + `router.go` (handler + route), their `_test.go` files.
- **Frontend**: `app/frontend/src/types.ts`, `src/api/client.ts`, `src/components/surface-layout.tsx` (tty tile), a new small notice component, `src/app.tsx` (palette action), `src/components/terminal-client.tsx` only if the tile needs the live grid exposed (it currently reports `cols`/`rows` to the stream via `resize`; the notice needs the same values).
- **Tests/evidence**: new e2e spec under `app/frontend/tests/e2e/`, a demo spec under `app/frontend/tests/demo/`.
- **Specs**: `docs/specs/api.md` lists the HTTP surface and is human-curated — the new route is a candidate row there (not written by hydrate).
- **Other tools**: fab-kit is unchanged. After a Fit, a fab worker window follows its viewers like any other window; a viewer narrower than fab's 50-column floor then puts that worker under the floor fab pinned it to avoid. That is the accepted consequence of an explicit tap.
- **No new dependencies, no new routes in the SPA route set, no settings.**

## Open Questions

- Does the tty tile already have access to the terminal's live `cols`/`rows`, or does `TerminalClient` need a small callback/ref addition to expose them? (Plan-level; either is acceptable.)
- Where does the frontend get `statusLines` — a constant 1 matching the managed conf, or a derived per-server value? (See assumption 9.)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Fit is an explicit user tap; HexoKit never releases a pin automatically | Discussed — user chose "start one with tap" over automatic release | S:95 R:70 A:90 D:95 |
| 2 | Certain | Fit removes the window-level pin (`set-option -w -u window-size`); it does not call `resize-window` | Discussed and verified on a throwaway tmux 3.8 server: the unset alone resized 200x50 → 57x42; `resize-window` would re-pin | S:85 R:80 A:90 D:85 |
| 3 | Certain | Pin state and size are derived in the existing `list-windows` format (`#{window_width}`, `#{window_height}`, `#{window-size}`), with no stored state | Verified `#{window-size}` reads `manual`/`smallest` per window; Constitution II and X require derivation | S:85 R:85 A:90 D:85 |
| 4 | Certain | No panning of the visible slice | Discussed — rejected: text is laid out for the pinned width, and vertical swipe already means scrollback | S:90 R:80 A:85 D:90 |
| 5 | Certain | fab-kit's manual-window fallback is not changed | Discussed — user chose the HexoKit-side fix | S:90 R:85 A:90 D:90 |
| 6 | Confident | The notice is a one-row, non-overlay strip at the top of the Terminal-route tty tile, on desktop and mobile | Proposed in discussion and not contested; the top of the tile is where the missing header is | S:75 R:80 A:70 D:65 |
| 7 | Confident | Notice copy is `Pinned {W}×{H} · this view {cols}×{rows} · Fit` | Proposed in discussion; copy is trivially changed later | S:70 R:95 A:65 D:60 |
| 8 | Confident | Endpoint is `POST /api/windows/{windowId}/fit`, no body, idempotent, `{"ok":true}` | Follows the existing window-verb routes and Constitution IX; name not discussed | S:55 R:80 A:80 D:65 |
| 9 | Confident | "Matches the view" compares against `cols × (rows − statusLines)`, with `statusLines` = 1 (the managed conf's single status line) | Observed: a 57x43 client yields a 57x42 window; a multi-line status on a non-managed server would show the notice on an already-fitting pinned window, which is harmless | S:45 R:85 A:75 D:60 |
| 10 | Confident | JSON field names are `width`, `height`, `sizePinned` on the window object | Matches the payload's camelCase style; not discussed | S:50 R:85 A:80 D:65 |
| 11 | Confident | Palette action is `Tab: Fit to Viewers` (id `window-fit-size`), listed only while the current window is pinned | Constitution V requires the registration; label follows the existing `Tab:` prefix; wording not discussed | S:50 R:90 A:70 D:55 |
| 12 | Confident | Board panes and the quake terminal do not show the notice in v1 | Not discussed; the reported case is the Terminal route, and a row is costly in compact board panes | S:35 R:85 A:60 D:55 |
| 13 | Confident | No `rk` CLI verb or MCP tool for Fit in this change | Not discussed; a CLI surface change would pull in the toolkit standards review, and the raw tmux command already exists for shell users | S:40 R:85 A:60 D:55 |
| 14 | Confident | A server whose GLOBAL `window-size` is `manual` is not handled: `sizePinned` reads true and Fit cannot change it, so the notice persists there | The managed conf is `smallest`; only a hand-edited or external server conf can be global-manual | S:30 R:80 A:55 D:45 |

14 assumptions (5 certain, 9 confident, 0 tentative, 0 unresolved).
