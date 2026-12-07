# Boards — watch many panes at once

A **board** brings live terminal panes from multiple tmux workspaces into one view. On desktop, the panes sit side by side. On mobile, swipe between panes in a carousel.

## Conductors and Operators

The dashboard lists **Conductors** and **Operators** first in the sidebar and on the Host page. They update as windows gain or lose their roles. Open an empty board to see the command that starts its agent, `rk conductor` or `rk operator`.

On desktop, the operator window opens as a regular terminal tab. Use the quake drawer to see Tasks, Activity, and Cron, or use **Open Operators board** in the drawer to focus that workspace's operator alongside the others. On mobile, the operator tab includes the segment strip. Cron notification links select Cron in the desktop drawer or on the mobile operator tab.

## Pinning a window

Use the sidebar pin popover or the command palette's `Pin: Current Tab` actions to add a window to a personal board. You can also drag a tab onto a pinned board in the sidebar. The board's pane headers let you unpin windows.

From the shell, use `rk board pin <name> @N` with the daemon running. `rk board show` lists pin-based boards. `rk board unpin` and `rk board reorder` manage their panes.

The names `conductors` and `operators` are reserved in any letter case. Pinning and reordering under these names is refused. Older pins with either name are hidden from the list. To recover one, pin its window to a different board or remove it with `rk board unpin <original-name> @N`.

## Inside a board

- **`Cmd+]` / `Cmd+[`** cycles pane focus to the next / previous pane (wraps).
- **Click a pane** to focus it; keystrokes route to that pane's terminal.
- **Drag the pane edge** to resize (desktop only; widths persist per-board in `localStorage`).
- **Workspace colors** tint idle pane borders. The green focus and amber waiting indicators take precedence.

## Where pin state lives

Pin state lives in tmux (via the `@rk_ses_pin_board` session option on the window's `_rk-pin-*` pin session) so it follows the window, not the browser — open the same board URL on your phone and you see the same panes. Pane widths are intentionally local to each device.
