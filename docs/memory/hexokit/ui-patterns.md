---
description: "Map file — the UI patterns moved to the ui/ sub-domain; routes old ui-patterns.md section references (historical logs, code comments) to their new homes."
type: memory
---
# HexoKit UI Patterns (moved)

This file's content was split into the [ui/](/hexokit/ui/index.md) sub-domain. It remains only so
historical references (`log.md` entries, code comments citing `ui-patterns.md § …`) keep resolving.
Do not add content here — write to the topic file instead.

| Old section (§) | New home |
|---|---|
| URL Structure, Session Tiles, Shell Grid Layout, Live Safe-Name Conversion, Session Creation Pattern, Instance Display Name, Session-to-Project Mapping, Activity Status | [ui/routes-and-shell](/hexokit/ui/routes-and-shell.md) |
| PR Status, Status Dot, Row-hover register flyout, Tooltips, Attention Surfacing | [ui/status-signals](/hexokit/ui/status-signals.md) |
| Window Views (Lens Model), Surface Layout, Surface Toggles, Web Tile, Code Surface | [ui/lenses-and-layout](/hexokit/ui/lenses-and-layout.md) |
| Boards View (pinning, board page, palette actions, hooks) | [ui/boards](/hexokit/ui/boards.md) |
| Notifications (Web Push), Update Notification | [ui/updates-and-notifications](/hexokit/ui/updates-and-notifications.md) |
| Chrome (Top Bar), Open split-button, Breadcrumb Dropdowns, Window Heading, Desktop-Shell Titlebar Strip + Waiting Badge Reporter | [ui/top-bar](/hexokit/ui/top-bar.md) |
| Sidebar (rows, Render Performance, Keyboard Navigation, multi-select, panels, zones, kill controls) | [ui/sidebar](/hexokit/ui/sidebar.md) |
| Bottom Bar, Docked Compose Strip, File Upload, iOS Keyboard Support | [ui/compose-and-bottom-bar](/hexokit/ui/compose-and-bottom-bar.md) |
| Keyboard Shortcuts (tiers, bindings, macros, overlay), Command Palette, Tmux Commands Dialog | [ui/keyboard-and-palette](/hexokit/ui/keyboard-and-palette.md) |
| Terminal Relay (frontend), Terminal Write Batching, Window-Switch Slide Transition, Terminal Addons/Font/Unicode, Touch Scroll | [ui/terminal](/hexokit/ui/terminal.md) |
| Visual Design (tokens, borders), Theme System, Hover-Animation Vocabulary, Logo Ring, Color Tinting, Instance Accent, row textures, Mobile Responsive | [ui/visual-design](/hexokit/ui/visual-design.md) |
| Component Conventions, Create Session / Spawn-Agent / Settings Dialogs, Zustand Window Store, Optimistic UI, Clipboard Utility | [ui/dialogs-and-state](/hexokit/ui/dialogs-and-state.md) |
| Design Decisions (173 entries) | distributed into each topic file's `## Design Decisions` section |
