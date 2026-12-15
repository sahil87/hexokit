# Intake: Compact Host Menu & Edit Hosts Action

**Change**: 261215-jk1t-host-menu-compact-edit-hosts
**Created**: 2026-12-15

## Origin

> User shared a screenshot of the desktop-shell host switcher dropdown (`.uploads/261215190237-image.png`) and requested two fixes:
> 1. Add an **"Edit Hosts"** option in the menu that takes you directly to **Settings → Hosts** (`SETTINGS_PLACES.hosts`).
> 2. Tighten the menu's sizing — it looks noticeably oversized compared to every other dropdown menu in HexoKit (`More controls`, `More terminal actions`, breadcrumbs).

## Why

1. **Missing direct jump to Settings → Hosts**: Clicking `+` / `●+N` in `SidebarHead` only offered `+ Add Host…` (which opens Settings → Hosts with the `+ Add host` form auto-expanded). Managing existing hosts (color swatches, URLs, Tailscale, SSH host, Connections) had no direct `"Edit Hosts"` entry in the host menu.
2. **Oversized typography & row padding**: `HostMenu` (`app/frontend/src/components/desktop-shell/host-menu.tsx`) rendered rows at `text-sm` (`14px`) with `py-2 pl-3 pr-12` (`~36px` tall) inside a `min-w-[220px] max-w-[320px] rounded-lg` shell, whereas every other menu in HexoKit (`MENU_ROW_BASE` in `control.tsx`, `TopBarOverflowMenu`, `TtyOverflowMenu`, `BreadcrumbDropdown`) uses `text-xs` (`12px`), `py-1.5` (`min-h-[28px] coarse:min-h-[40px]`), `px-2.5`, and `min-w-[200px] max-w-[280px] rounded-md`.

## What Changes

### 1. Compact `HostMenu` Scale Matching HexoKit Menus (`app/frontend/src/components/desktop-shell/host-menu.tsx`)

- Match the shared `MENU_ROW_BASE` / `POPOVER_SHELL` scale:
  - Menu container: `max-h-72 min-w-[200px] max-w-[280px] overflow-y-auto rounded-md border border-border bg-bg-primary py-1 font-mono shadow-xl` (and clamp fixed `anchorLeft` against `280px` max width).
  - Host rows (`role="menuitemradio"`): `text-xs min-h-[28px] coarse:min-h-[40px] py-1.5 pl-2.5 pr-11 gap-1.5 items-center` (down from `text-sm py-2 pl-3 pr-12`).
  - Dimmed origin & right-aligned accelerator hint (`⌥⌘1`, `Alt+1`) & waiting count: `text-[10.5px]` / `text-[11px]` so the row stays crisp and scannable at 28 px.
  - Footer rows (`role="menuitem"`): `text-xs min-h-[28px] coarse:min-h-[40px] py-1.5 px-2.5 gap-1.5 items-center`.

### 2. Add `"Edit Hosts"` Footer Action (`app/frontend/src/components/desktop-shell/host-menu.tsx`)

- Add an **`Edit Hosts`** `role="menuitem"` row in the footer section (below the `border-t border-border` divider, immediately after `+ Add Host…` when `canAdd` is true, or as the sole footer item when `canAdd` is false):
  - Leading icon/glyph aligned with the fixed `w-3` marker column (pencil `✎` or compact 12 px settings/edit SVG, `aria-hidden="true"`), label `"Edit Hosts"`.
  - Clicking closes the menu (`onClose(false)`) and opens **Settings → Hosts** via `openSettings(SETTINGS_PLACES.hosts)`.
- Wire `Edit Hosts` into the keyboard roving-tabindex cycle:
  - Total roving count = `rows.length + (canAdd ? 1 : 0) + 1`.
  - `ArrowDown` / `ArrowUp` cycles smoothly through host rows → `+ Add Host…` (when `canAdd`) → `Edit Hosts` → wraps to first host row.
  - `⌥↑`/`⌥↓` on either footer row falls through to roving (footer rows are never movable).
  - `Delete`/`Backspace` and `F2` stay scoped to host rows (`idx < hostCountRef.current`).
  - Initial focus keeps existing contract: lands on `+ Add Host…` when `canAdd`, else the active host row.
  - Update `app/frontend/src/components/desktop-shell/titlebar-strip.test.tsx` to cover `Edit Hosts` rendering, click → `openSettings(SETTINGS_PLACES.hosts)`, arrow-key roving, and non-movability.

## Affected Memory

- `hexokit/ui/top-bar`: (modify) Document `HostMenu`'s compact `text-xs` / `28px` (`40px` coarse) row scale matching HexoKit's menu vocabulary and the `Edit Hosts` footer row routing to `SETTINGS_PLACES.hosts`.

## Impact

- `app/frontend/src/components/desktop-shell/host-menu.tsx`
- `app/frontend/src/components/desktop-shell/titlebar-strip.test.tsx`
- `app/frontend/tests/demo/host-menu-compact.demo.ts` (Before/After PR evidence)
- `docs/memory/hexokit/ui/top-bar.md`

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Add `Edit Hosts` footer row in `HostMenu` that closes the menu and calls `openSettings(SETTINGS_PLACES.hosts)` | Directly requested by user ("have an 'Edit Hosts' option also that takes you to the Settings > Hosts page") | S:95 R:95 A:95 D:95 |
| 2 | Certain | Tighten `HostMenu` to HexoKit's shared compact menu scale (`text-xs`, `min-h-[28px] coarse:min-h-[40px]`, `py-1.5`, `min-w-[200px] max-w-[280px]`, `rounded-md`, `font-mono`) | Directly addresses user feedback ("looks a bit off (too large)") by matching `TopBarOverflowMenu` and `TtyOverflowMenu` | S:95 R:95 A:95 D:95 |
| 3 | Confident | Render `Edit Hosts` unconditionally in the `HostMenu` footer (below `+ Add Host…` when `canAdd` is true, or as the lone footer item on older shells) and include it in the roving-tabindex arrow cycle | Opening Settings → Hosts requires no optional shell add invoker; placing it after `+ Add Host…` preserves `+` opener initial focus on `+ Add Host…` | S:85 R:95 A:90 D:90 |

3 assumptions (2 certain, 1 confident, 0 tentative, 0 unresolved).
