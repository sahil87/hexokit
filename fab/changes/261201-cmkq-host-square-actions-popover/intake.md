# Intake: Host Square Actions Popover

**Change**: 261201-cmkq-host-square-actions-popover
**Created**: 2026-12-01

## Origin

Conversational, as a follow-on to `261201-3hio-fixed-host-color-palette` (PR #1211, fixed 52-cell host palette). The user's request, verbatim:

> I want to make it easy for anyone to be able to change the color from the title bar itself. Right now you have to open settings and then change the color. What if, if we click on an already selected host, we get the color picker?
>
> Also - what should happen on right clicking on any host square? (right now the same menu appears, which appears when you left click on +). Should we remove left click completely, and instead replace it with a left click menu instead? That allows you to change colors, also have edit host and delete host buttons? Thoughts?

The agent proposed: keep left-click = switch; click on the selected square opens the color picker; right-click opens a per-host context menu (switch / change color / edit / remove); changing another host's color is out of reach (it lives on that host's backend). The user then clarified:

> Yes, I meant remove right click. ANd yes, there's no need to change another hosts color. The left clickonly exposes options for that host.

Base branch: `261201-3hio-fixed-host-color-palette` — this change reuses its `HostColorGrid`, `HostSwatchPopover`, `usedShellHostCells`, `hostColorOutline`, and `use-popover-dismiss`.

## Why

1. **Pain**: changing the host color — the thing the strip exists to show — takes Settings → Appearance → scroll → pick. With 12+ hosts the user re-tunes colors often (hue = host type, lightness = individual host), and the strip is exactly where they look while doing it.
2. **Consequence of not doing it**: color tuning stays a multi-step detour, and the right-click on a square keeps opening the whole host list (the same menu as `+`), which is redundant and surprising — it doesn't scope to the square that was clicked.
3. **Why this approach**: the selected square's click is currently a no-op ("clicking the active square is a harmless no-op"), so giving it a job takes nothing away. Scoping the popover to *this host only* matches the data model: a host's `instance_color` lives on that host's own backend, and the SPA can only write its own origin. Left-click-to-switch stays one click (it's the most frequent action and mirrors ⌥⌘1–9 / Alt+1–9).

## What Changes

### 1. Square gestures (`app/frontend/src/components/desktop-shell/host-squares.tsx`)

| Gesture | On a NON-selected square | On the SELECTED square (`aria-current="true"`) |
|---|---|---|
| Left click | switch (`onSwitch(id)`) — unchanged | **open the host-actions popover** anchored under this square (a second click toggles it closed) |
| Enter / Space (roving focus) | switch — unchanged (native button click) | **open the popover** (same native click path) |
| Shift+F10 / ContextMenu key | **no-op** (previously opened the full host menu at that row) | **open the popover** |
| Right click (`contextmenu`) | **nothing** — `preventDefault()` only, no menu | **nothing** — `preventDefault()` only, no menu |
| Drag past the 4px threshold | reorder — unchanged; the trailing click stays suppressed (`suppressClickRef`), so a drag of the selected square never opens the popover | same |

The `onOpenMenu({ kind: "host", id })` call sites (the `onContextMenu` handler and the Shift+F10/ContextMenu branch of `onKeyDown`) are removed. `HostMenuFocus`'s `{ kind: "host"; id }` variant stays only if `HOST_MENU_OPEN_EVENT` / other openers still need it; otherwise drop it (apply decides; the `+` opener uses `{ kind: "add" }`).

The selected square's accessible name and hover tooltip advertise the new action, e.g. aria-label `"<host name>, current host — color and host options"` and a tooltip `Color & host options`. Non-selected squares keep their current labels.

### 2. Host-actions popover (new, e.g. `app/frontend/src/components/desktop-shell/host-actions-popover.tsx`)

Anchored under the selected square, positioned like `HostMenu` (`anchorLeft` measured from the strip root's left edge, opening downward over the page). Contents, top to bottom:

- Header: `Host color` label + ✕ close (the `HostSwatchPopover` header).
- The compact 52-cell `HostColorGrid` (`compact`, `autoFocus`) with the exact `HostSwatchPopover` semantics: `selected = resolveHostColor(color)` from `useInstanceAccent()`, picks call `setColor(hostCellValue(cell))` (canonical `{hue}-{step}`), **None** clears (`setColor(null)`), `used = usedShellHostCells(servers)` so other hosts' strip numbers sit on their cells, and the same-cell clash advisory text (`hostCellClashMessage`) shows non-blocking under the grid. Selecting a cell does **not** close the popover (the picker dismissal contract).
- A divider, then two action rows for **this host only**:
  - **Edit host…** — opens the existing `HostFormDialog` in edit mode for the active host (rename + URL, same save/validation/toast behavior as the host menu's F2/pencil path). Shown only when `canRenameShellHost()`.
  - **Remove host…** — the existing remove flow: the themed confirm dialog when `canConfirmedRemoveShellHost()`, else the native `removeShellHost` path. Shown only when `canRemoveShellHost() || canConfirmedRemoveShellHost()`. Removing the active host follows the shell's existing semantics (the first remaining host becomes active; an emptied list goes to the welcome route).
- Dismissal: `usePopoverDismiss` (Escape capture + next-tick outside mousedown); focus returns to the selected square on close. `useOccludes("transient", true)` while open so a native web-tile guest never paints over it.

Reuse, don't duplicate: the edit/remove state machine (edit target, confirm target, `finishRemove`, toasts, refetch) currently lives inside `host-menu.tsx`. Extract it (e.g. a `useHostEditRemove` hook or shared component) so `HostMenu` and the new popover drive the same `HostFormDialog` / confirm `Dialog`, rather than copying it. Likewise, factor the `HostSwatchPopover` body so the popover reuses the grid + header + advisory instead of re-implementing them (e.g. let `HostSwatchPopover` accept an optional footer/children slot).

### 3. Titlebar strip wiring (`app/frontend/src/components/desktop-shell/titlebar-strip.tsx`)

- New state for the popover (open/closed + anchor), mutually exclusive with the `HostMenu`: opening one closes the other; a host switch closes both.
- The `+` square and `HOST_MENU_OPEN_EVENT` keep opening the full `HostMenu` unchanged — that remains the only way to manage *other* hosts (rename/remove/reorder/add).
- Popout / non-interactive / older-shell degradation follows the existing gates (no popover where the strip is non-interactive).

### 4. Command palette (Constitution V)

Shell-only, gated on the non-empty `useShellServers()` list like the existing `Host: Focus Squares` / `Host: Switcher` entries in `app/frontend/src/hooks/use-global-palette-actions.ts`:

- `Host: Change Color…` — opens the host-actions popover at the selected square (a `HOST_ACTIONS_OPEN_EVENT` CustomEvent, mirroring `HOST_MENU_OPEN_EVENT` in `lib/shell-strip.ts`).
- `Host: Edit…` — opens the edit dialog for the current host directly (gated on `canRenameShellHost()`).
- `Host: Remove…` — starts the remove flow for the current host (gated on the remove capabilities).

### 5. Tests and evidence

- `titlebar-strip.test.tsx` (vitest): click on the active square opens the popover and does not call `switchShellServer`; click on another square still switches; right-click on any square opens nothing; Shift+F10/ContextMenu on the active square opens the popover and on others is a no-op; a drag of the active square past the threshold reorders without opening it; picking a cell calls `setColor("blue-2")`-style canonical values; Edit/Remove rows gated on capabilities and driving the shared dialogs; Escape/outside-click close and return focus; the palette events open it. Update the existing "`+`/right-click opening the menu" assertions.
- A new component test for the popover if it is a separate component.
- Electron e2e only if an existing shell e2e asserts right-click behavior (update it).
- PR evidence: shell-lane `just demo` recording under `app/desktop/tests/demo/` (before: clicking the selected square does nothing, right-click opens the full host list; after: click opens the popover, pick a color and watch the square/strip light change, Edit host… dialog, right-click does nothing). Desktop-shell only — the strip does not render in a browser or on mobile.

## Affected Memory

- `run-kit/ui/top-bar`: (modify) § Desktop-Shell Titlebar Strip — square gestures (selected-square click/Enter/Shift+F10 opens the host-actions popover; right-click removed), the host menu now opened only from `+` / palette, the new popover's contents and gating, the updated test inventory
- `run-kit/ui/keyboard-and-palette`: (modify) the new `Host: Change Color…` / `Host: Edit…` / `Host: Remove…` palette entries and the Shift+F10 change
- `run-kit/ui/visual-design`: (modify) Instance Accent picker surfaces — the strip popover joins Settings / HOST panel / All settings as a host-grid mount

## Impact

- Frontend only: `components/desktop-shell/{host-squares,titlebar-strip,host-menu}.tsx`, new popover component, `components/host-swatch-popover.tsx` (slot for footer), `lib/shell-strip.ts` (new event constant), `hooks/use-global-palette-actions.ts`, and their tests.
- No backend, API, or desktop main-process (`app/desktop/src/`) change — the shell bridge capabilities already exist (`rename`, `remove`, `confirmedRemove`, `setUrl`).
- Shell recording required by § PR Evidence (diff touches `components/desktop-shell/`).

## Open Questions

- Should the popover also show the host's name/origin as a header line (context for Edit/Remove), or keep the minimal `Host color` header?

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Left-click on a non-selected square still switches hosts | Discussed — user agreed left-click stays switch | S:95 R:90 A:95 D:95 |
| 2 | Certain | Left-click on the selected square opens a popover with options for this host only: color grid + Edit host… + Remove host… | Discussed — user: "The left click only exposes options for that host" | S:95 R:85 A:90 D:90 |
| 3 | Certain | Right-click on host squares opens nothing (the full host-list menu no longer opens there) | Discussed — user: "I meant remove right click" | S:95 R:85 A:90 D:90 |
| 4 | Certain | No changing another host's color from this host | Discussed — user: "there's no need to change another hosts color"; color lives on each host's backend | S:95 R:90 A:95 D:95 |
| 5 | Certain | The full host-list menu (rename/remove/reorder/add for all hosts) stays on the `+` square and `Host: Switcher` | Discussed — agent proposal accepted; nothing else exposes other hosts' management | S:90 R:85 A:90 D:85 |
| 6 | Certain | The color grid reuses `HostColorGrid` / `HostSwatchPopover` semantics (canonical writes, None, used-cell numbers, same-cell advisory) | Base branch already ships these for the HOST panel; consistency across picker mounts | S:90 R:85 A:90 D:90 |
| 7 | Confident | Enter/Space and Shift+F10/ContextMenu on the selected square open the popover; Shift+F10/ContextMenu on other squares is a no-op | Keyboard parity with the click (Constitution V); right-click removal implies the keyboard context-menu key no longer opens the host list | S:70 R:80 A:75 D:70 |
| 8 | Confident | Palette entries `Host: Change Color…`, `Host: Edit…`, `Host: Remove…` (shell-only, capability-gated) | Constitution V requires every UI action in the palette; mirrors existing `Host:` entries | S:70 R:85 A:80 D:70 |
| 9 | Confident | Extract the host menu's edit/remove state into a shared hook/component used by both `HostMenu` and the popover | Avoids duplicating the dialog/confirm/toast flow (code-quality parsimony; a duplicate dismissal was a must-fix in the base change) | S:60 R:80 A:80 D:70 |
| 10 | Confident | Popover and host menu are mutually exclusive; a host switch closes both; focus returns to the selected square on close | Standard popover behavior; matches HostMenu's opener-refocus | S:60 R:85 A:80 D:75 |
| 11 | Confident | Selected square advertises the action via aria-label and a `Color & host options` tooltip | Discussed — agent proposed a discoverability hint; user did not object | S:65 R:90 A:75 D:65 |
| 12 | Confident | Right-click still calls `preventDefault()` so no native context menu appears | Keeps today's no-native-menu behavior on squares while removing the custom menu | S:55 R:90 A:70 D:70 |
| 13 | Confident | Shell-lane `just demo` before/after recording is the PR evidence; no web/mobile variant | Constitution § PR Evidence; the strip renders only in the desktop shell | S:80 R:90 A:90 D:85 |

13 assumptions (6 certain, 7 confident, 0 tentative, 0 unresolved).
