# Plan: Settings as a Full-Stage, URL-Addressable Overlay with Deep Links

**Change**: 261203-3n73-settings-full-stage-deep-links
**Intake**: `intake.md`

## Requirements

### Routing: Typed addresses and history

#### R1: One typed deep-address grammar
The frontend SHALL centralize the `?settings=<tab>[/<section>[/<item>]]` grammar in one typed module with parsing, serialization, tab constants, and unit tests. Unknown tabs MUST normalize to `general`; section and item strings MUST round-trip safely, and unknown anchors MUST degrade to the tab top without an error.

- **GIVEN** a URL carrying a valid, invalid, or partially specified `settings` value
- **WHEN** the pathless `app-layout` route validates search and the address is parsed or serialized
- **THEN** the resulting address is typed, normalized, and deterministic
- **AND** `validateTerminalSearch` preserves the `settings` key alongside all existing terminal keys

#### R2: Router-backed open state and history
`SettingsDialogContext` SHALL remain a stable caller API while adapting `isOpen`, `activeTab`, `openSettings`, `closeSettings`, and `setActiveTab` to the URL. Opening from closed MUST push, in-place address changes MUST replace, and closing MUST remove only `settings` with replace. Tab-less open MUST preserve the current address while open and use `general` when closed. Opening Settings MUST close the quake drawer.

- **GIVEN** any application route and unrelated search parameters
- **WHEN** a user opens, switches within, reloads, navigates Back from, or closes Settings
- **THEN** the overlay and address bar follow those history rules without losing unrelated parameters or adding a route
- **AND** the Shortcuts three-state toggle maps directly onto the URL

### Presentation: Stage overlay and access

#### R3: Full-stage, responsive settings layout
Settings SHALL replace its shared `Dialog size="xl"` host with an absolute stage-filling overlay mounted once inside `AppLayout`'s relative main area. It MUST leave the host strip, top bar, and status bar live; provide the Settings header and close control; preserve the single tablist and roving keyboard behavior; cap General/Appearance content near `max-w-3xl`; use full width for Agents/Shortcuts/All; and lay Presets list and editor side by side above roughly 720px, stacked below it.

- **GIVEN** desktop and phone viewports and any underlying route
- **WHEN** Settings opens on any tab
- **THEN** the overlay covers the stage only and presents the accepted rail, width, and Presets layout
- **AND** each active tab panel owns its own vertical scrolling

#### R4: Overlay accessibility, focus, and stacking
The overlay MUST register `useOccludes("modal", true)`, use `useFocusTrap` for initial focus and Tab wrapping, close on idle Escape, and return focus to its opener or the terminal fallback. Its z-index MUST remain below shared `Dialog`'s `z-40`, and the trap MUST stand down while another modal is open so GUI confirms and preset confirms stack and dismiss correctly.

- **GIVEN** a native web tile or a nested GUI/preset confirmation
- **WHEN** Settings or the nested confirmation opens, receives Tab/Escape, or closes
- **THEN** the native tile hides, focus remains in the topmost layer, and dismissal affects only that layer
- **AND** the top-bar gear exposes `aria-pressed` and the Control latch while Settings is open

#### R5: Declarative anchor arrival
Each tab SHALL expose typed `data-settings-anchor` targets and a shared, panel-scoped resolver SHALL wait for asynchronous content, scroll the resolved row into view, focus its intended first control, and apply a roughly 600ms accent flash. Reduced motion MUST suppress smooth scrolling and the flash. Unresolvable anchors MUST leave the tab top unchanged.

- **GIVEN** an address naming a General, Appearance, Agents, Shortcuts, or All-settings target
- **WHEN** the target tab mounts or its data finishes loading
- **THEN** the target resolves and receives the specified arrival treatment
- **AND** named presets (`agents/preset/<name>`, revised in cycle 2 — see R13) select their editor, `agents/presets/new` opens the form, and `all/<key>` pre-fills registry search only when the full place resolves

### Integration: Openers and cleanup

#### R6: Existing openers use addresses and old intent machinery is retired
Every existing gear, menu, chord, and Settings palette opener SHALL target its intake-assigned address. `focusAgentPresetSelect` MUST be removed. `PresetsIntent` MUST narrow to one-shot `duplicate | rename | delete` requests over `agents/presets/<name>`; list/new/selection/form state MUST be URL-driven, while rename/duplicate/delete themselves MUST NOT become shareable URLs.

- **GIVEN** an existing Settings opener or preset-management palette action
- **WHEN** it opens Settings while closed or already open
- **THEN** it lands on the assigned place with the correct history behavior
- **AND** no DOM-wide preset-focus observer or `focus`/`new` intent remains

#### R7: In-context links close their source surface and land precisely
The chooser, preset card line, spawn preset field, host-color picker, system autostart row, theme selector, terminal-font menu, SSH-host Open affordance, and titlebar current-host actions popover SHALL expose the intake's visible deep links. Opening from a popover/dialog MUST close that surface first. Named-preset links MUST use own then inherited names and fall back to the list when unresolved.

- **GIVEN** a user working beside a setting on one of those surfaces
- **WHEN** they activate its Settings link
- **THEN** the source surface closes and Settings opens at the named row or preset
- **AND** unknown preset names degrade to the Presets list rather than an error

#### R8: New controls have command-palette parity
Every new visible deep-link control SHALL have a palette twin targeting the same place, unless an existing entry already reaches it. Named-preset management SHALL have a preset-selecting palette route; GUI and OpenAI MCP SHALL add `GUI: Settings` and `OpenAI MCP: Settings`; Appearance rows, autostart, terminal font, SSH host, and strip appearance SHALL have direct Settings entries.

- **GIVEN** keyboard-only operation or a browser-reserved chord
- **WHEN** the user searches the command palette
- **THEN** every in-context destination is reachable without the pointer control

#### R9: Consumerless dialog variants are removed
The shared `Dialog` SHALL retain only `sm` and `sheet` size variants and their existing behavior. `lg` and `xl` code, types, styling branches, and assertions MUST be deleted after Settings stops using them.

- **GIVEN** the new stage overlay owns Settings' focus and occlusion
- **WHEN** the shared Dialog and its tests are inspected
- **THEN** no `lg`/`xl` variant or stale Settings-specific sizing contract remains

### Verification and governance

#### R10: Unit and Playwright coverage proves the behavior
The change SHALL add address/history unit tests, update affected component tests, and add or update Settings e2e coverage for initial deep links, Back close, reload persistence, anchor arrival, in-context links, mobile layout, and modal stacking. Every new or changed Playwright `test()` MUST carry the required file-header and per-test Proves/Steps JSDoc.

- **GIVEN** the completed implementation
- **WHEN** the frontend unit suite, type check, and relevant Playwright settings specs run through the sanctioned recipes
- **THEN** they verify the specified behavior and intent-comment contract

#### R11: Web and shell demos cover the required narratives
A web demo SHALL cover gear open, full-stage overlay, chooser Manage-presets to a named preset, Back close, and reload persistence. A shell demo SHALL prove that opening Settings over a native web tile hides that tile.

- **GIVEN** the `just demo` web and Electron evidence lanes
- **WHEN** the new demo specs execute
- **THEN** they exercise the required user-visible workflows using the existing demo fixture patterns

#### R12: Constitution IV permits the overlay explicitly
Constitution IV SHALL clarify that the one settings surface MAY be URL-addressable through `?settings=` on any route while remaining an overlay outside the fixed route set. Governance MUST advance to version 2.4.0 and Last Amended 2026-12-03.

- **GIVEN** the search-param overlay design
- **WHEN** the constitution is read
- **THEN** it permits exactly this behavior without adding a settings route or second settings surface

### Rework cycle 2: hardening (revised requirements)

#### R13: Unambiguous, typed destinations
Named presets SHALL be addressed as `agents/preset/<name>` (singular section); `agents/presets` is the list and `agents/presets/new` the New form, so a preset literally named `new` round-trips unambiguously. Every known destination (each General/Appearance row, `agents/default|presets|presets/new|preset/<name>|dispatch`, `shortcuts/<actionId>`, `all/<key>`) SHALL be built from typed constants/builders in the address module and reused by openers, palette entries, and row anchors; unknown incoming URL segments stay supported. A present `settings` value that is not a valid tab string (e.g. TanStack-parsed `123` or `false`) MUST open on General. A place is acted on only when it resolves in full (e.g. `all/gui.enabled/extra` → All tab top, no prefill).

- **GIVEN** `?settings=agents/preset/new`, `?settings=agents/presets/new`, `?settings=123`, `?settings=false`, `?settings=all/gui.enabled/extra`
- **WHEN** each is loaded through the real router
- **THEN** they open, respectively, the preset named `new`, the New form, General, General, and the All tab top without filtering

#### R14: Location-preserving, history-aware URL adapter
Opening, switching, and closing SHALL preserve the actual current pathname and hash (no relative `'.'` navigation that re-resolves against the matched route template — e.g. the fuzzy Not Found URL `/board/x/y` must stay `/board/x/y`). The closed→open transition MUST close the quake drawer whatever caused it — a control, Back, or Forward. Every automatic navigation that rewrites search (legacy layout translation, the rejection redirect, the kill redirect, the active-window writeback) MUST preserve the layout-level `settings` key. The production provider SHALL use the router contract directly — no try/catch fallback to an in-memory implementation; isolated tests use a memory router or an explicit test provider.

- **GIVEN** Settings open on a terminal route with `?view=web&settings=appearance/theme`, or on a Not Found URL with a hash
- **WHEN** the window snapshot arrives, a redirect fires, Back/Forward crosses an open/close boundary, or Settings opens/closes
- **THEN** pathname, hash, and `settings` survive, and the quake drawer is never left holding a modal registration under an open Settings

#### R15: Overlay bounds and mobile drawer
The overlay SHALL be bounded to the stage: it MUST NOT paint over or intercept clicks on the desktop status bar (which lives inside the Outlet wrapper's statusbar grid row). Entering Settings on a phone MUST close the mobile navigation drawer (from any opener, including the chooser's Manage presets and the gear) so Settings is visible, clickable, and owns focus.

- **GIVEN** a desktop terminal route, and a 375px viewport with the navigation drawer open
- **WHEN** Settings opens
- **THEN** the overlay's bottom edge sits at the status bar's top edge, and on mobile the drawer is closed and Settings holds focus

#### R16: Topmost-layer focus ownership and robust focus return
A nested confirmation inside Settings (the preset delete alertdialog and any similar confirm) SHALL own focus: register as a modal, wrap Tab/Shift+Tab, and consume a single Escape without closing Settings; a pending anchor lookup MUST NOT steal focus from it. On close, when the captured opener is gone or is `document.body` (palette or dismissed source), focus MUST fall back to the route's existing `restoreWindowFocus()`.

- **GIVEN** the palette-driven delete flow, and Settings opened from the palette
- **WHEN** the user presses Tab, Shift+Tab, Escape, then closes Settings
- **THEN** focus cycles within the confirm, one Escape dismisses only it, and closing Settings restores terminal focus

#### R17: Anchor resolver correctness
The resolver SHALL reset scroll once per arrival (never on each retry) and then wait for content without moving the user's scroll; an in-place move to the same tab's top MUST scroll to top. It MUST focus the first enabled, visible control in the target. An unknown preset name MUST resolve the generic `presets` anchor after gig loads, select nothing, and give the list a keyboard entry point (first option tabbable).

- **GIVEN** a stale link, an in-place link to the tab top, a shipped preset whose first button (Rename) is disabled, and `agents/preset/<missing>`
- **WHEN** each arrives
- **THEN** the user can scroll freely during the wait, the tab scrolls to top, Duplicate takes focus, and the Presets list takes keyboard focus with no editor selected

#### R18: Pending preset actions are bound to their target
A pending rename/duplicate/delete SHALL record its target preset and be dismissed when the address moves to another place; it MUST never act on a different preset than the one it was opened for.

- **GIVEN** Delete armed on preset A
- **WHEN** the palette's edit command navigates to preset B
- **THEN** the confirmation is dismissed and no delete is sent for B (verified without sending a delete)

#### R19: Verification hardening
Tests SHALL: drive the AppShell writeback regression inside the matched router route (wait for the initial window, open Settings, publish the switch, close Settings, assert the URL catches up); keep a single mounted harness for the async-anchor test and add the target after the initial lookup; table-test every palette destination's emitted `settings` value against its visible control's address; cover the literal-URL, Not Found, combined deep-link, Back/Forward-quake, delete-confirm focus, palette-opener focus-fallback, preset-named-`new`, and disabled-first-button cases above. The mobile demo SHALL open Navigation and use the touch card affordance, and the demo's `--before` run SHALL work on the base version (new-overlay assertions guarded to the after run).

- **GIVEN** the sanctioned `just` recipes
- **WHEN** `just test-frontend`, the type check, `just test-e2e "settings"`, and `just demo settings-deep-links --before` run
- **THEN** all pass on desktop and mobile, including the before run

### Non-Goals

- No `/settings` route, backend/API/daemon changes, new config keys, or persisted open state beyond the URL.
- No addressable rename, duplicate, or delete actions; those remain one-shot UI intents.
- No `docs/memory/` edits, recordings, git operations, or stage transitions; those belong to later stages or the orchestrator.

### Design Decisions

#### Search-param overlay instead of a settings route
**Decision**: Mount one absolute stage overlay and carry its location in the pathless layout's `settings` search key.
**Why**: It preserves the mounted terminal and live chrome previews, works on every route, and avoids catch-all and route-set costs.
**Rejected**: A `/settings/$tab` route, which unmounts the page, shadows a server name, and adds a top-bar mode.
*Introduced by*: 261203-3n73-settings-full-stage-deep-links

#### Scoped declarative anchors instead of global focus observers
**Decision**: Rows declare anchors and a shared panel-scoped arrival hook resolves them after content loads.
**Why**: The URL names durable places, so loading, selection, focus, and fallback behavior share one mechanism without a body-wide observer.
**Rejected**: Per-opener timers, module-level focus requests, and body-wide `MutationObserver` focus machinery.
*Introduced by*: 261203-3n73-settings-full-stage-deep-links

#### Current-host actions popover owns Strip appearance
**Decision**: Add `Strip appearance…` to the titlebar's current-host actions popover, beside its existing color and host-management actions.
**Why**: That popover is the strip's natural appearance/menu slot; the host-management dropdown is for switching and lifecycle, not preferences.
**Rejected**: Omitting the row or placing it in the unrelated host-management dropdown.
*Introduced by*: 261203-3n73-settings-full-stage-deep-links

#### Named presets use a singular `preset` section
**Decision**: Address a named preset as `agents/preset/<name>`; keep `agents/presets` (list) and `agents/presets/new` (form).
**Why**: `new` is a valid preset name, so `agents/presets/<name>` collided with the advertised form address; a separate section keeps both unambiguous without escaping.
**Rejected**: Escaping/prefixing names (`=new`, `@new`), forbidding a preset named `new`, or moving the form address.
*Introduced by*: 261203-3n73-settings-full-stage-deep-links

### Deprecated Requirements

#### Settings uses Dialog's xl variant and bespoke focus intents
**Reason**: The full-stage overlay owns layout, focus, occlusion, and addresses directly.
**Migration**: `useOccludes` + `useFocusTrap` + typed router addresses replace the Dialog host and `focusAgentPresetSelect`/`focus`/`new` intents.

## Tasks

### Phase 1: Setup

- [x] T001 Add `app/frontend/src/lib/settings-address.ts` and `.test.ts` for typed tabs/addresses, parse/serialize, anchor paths, and search-key constants; wire `validateSearch` in `app/frontend/src/router.tsx` and preserve `settings` in `app/frontend/src/lib/router-url.ts` with tests. <!-- R1 -->
- [x] T002 Rewrite `app/frontend/src/contexts/settings-dialog-context.tsx` as the URL adapter with push/replace semantics and quake closing; update `app/frontend/src/contexts/settings-dialog-context.test.tsx` and `app/frontend/src/lib/quake-terminal.ts` only if its existing request API needs a close arm. <!-- R2 --> <!-- rework: AppShell's active-window writeback (app.tsx ~L894, ~L3081-3107) only reads openSettings, so an external SSE/tmux window switch while Settings is open navigates with search:{} and drops `settings` — include Settings open state in the writeback suppression/preserve the param; add a regression for an external window switch while open -->

### Phase 2: Core Implementation

- [x] T003 Replace the Dialog host in `app/frontend/src/components/settings-dialog.tsx` with the responsive stage overlay, move its mount inside `app/frontend/src/app.tsx`'s relative stage, implement focus return and nested-modal deference, latch the gear in `app/frontend/src/components/top-bar.tsx`, and add `app/frontend/src/globals.css` anchor-flash styling. <!-- R3 -->
- [x] T004 Complete overlay occlusion/focus/nested-modal behavior from `app/frontend/src/hooks/use-focus-trap.ts`, `app/frontend/src/lib/overlay-presence.ts`, and `app/frontend/src/components/settings-dialog.tsx`; add component coverage in `app/frontend/src/components/settings-dialog.test.tsx`. <!-- R4 --> <!-- rework: settings-dialog.tsx ~L434-445 captures the opener in a passive effect AFTER useFocusTrap/useSettingsAnchor moved focus inside, so restoreFocusRef records the overlay's own control — capture the opener before trap/anchor effects run (e.g. useLayoutEffect / at open time) and add a focus-return regression -->
- [x] T005 Add the shared scoped resolver in `app/frontend/src/hooks/use-settings-anchor.ts` with tests, add `anchor` support to `app/frontend/src/components/text-setting-core.tsx`, and declare General/Appearance anchors across `settings-dialog.tsx`, `settings-host-color.tsx`, `settings-strip-prefs.tsx`, `settings-autostart-row.tsx`, and `settings-openai-mcp.tsx`. <!-- R5 --> <!-- rework: use-settings-anchor.ts ~L32-61 — an unresolved anchor never resets an already-scrolled panel to its top; unresolved addresses must leave the panel at its top (cover after a prior valid deep link) -->
- [x] T006 Make `app/frontend/src/components/settings-agents-panel.tsx` and `settings-agent-presets.tsx` URL-driven for default/list/new/named/dispatch, apply the responsive list-editor layout, narrow `app/frontend/src/lib/agent-presets-intent.ts`, and update the associated preset tests. <!-- R5 --> <!-- rework: settings-agent-presets.tsx ~L154-175, ~L294-296 — agents/presets/<unknown> clears `selected` so `current` falls back to presets[0] (unrelated editor) and the resolver looks for the nonexistent presets/<unknown> anchor; resolve unknown names to the generic `presets` list without selecting another preset, and focus the list -->
- [x] T007 Add anchor targets and prefill behavior to `app/frontend/src/components/settings-shortcuts-panel.tsx` and `settings-all-panel.tsx` with their unit tests, including unknown-anchor and reduced-motion handling. <!-- R5 --> <!-- rework: settings-all-panel.tsx ~L393-398 — unknown all/<key> is always copied into the registry search, yielding 'No settings match'; only prefill/filter when the registry key resolves, else land at the tab top; cover unknown keys on initial load and after a valid deep link -->

### Phase 3: Integration & Edge Cases

- [x] T008 Re-point existing Settings chords/menu/palette entries in `app/frontend/src/hooks/use-global-palette-actions.ts`, `app/frontend/src/components/top-bar-overflow-menu.tsx`, `app/frontend/src/app.tsx`, and board key handlers; retire `app/frontend/src/lib/agent-preset-focus.ts` and update `app/frontend/src/lib/palette/agent-presets-settings.ts` plus tests. <!-- R6 -->
- [x] T009 Add chooser and card named-preset links in `app/frontend/src/components/sidebar/agent-preset-chooser.tsx`, `agent-preset-card.tsx`, and their flyout callers, with close-first behavior and tests. <!-- R7 -->
- [x] T010 Add remaining in-context links in `app/frontend/src/components/spawn-agent-dialog.tsx`, `sidebar/host-panel.tsx`, `host-swatch-popover.tsx`, `system-card.tsx`, `theme-selector.tsx`, `top-bar.tsx`, `lib/open-in-app.ts`, and `desktop-shell/host-actions-popover.tsx`; add their palette twins in `app/frontend/src/hooks/use-global-palette-actions.ts`, `lib/palette/gui.ts`, and `lib/palette/openai-mcp.ts` with tests. <!-- R7 -->
- [x] T011 Verify and cover the complete palette-parity inventory, including named-preset management, GUI Settings, OpenAI MCP Settings, Appearance rows, autostart, terminal font, SSH host, and strip appearance in `app/frontend/src/hooks/use-global-palette-actions.ts` and palette tests. <!-- R8 -->
- [x] T012 Remove `lg`/`xl` from `app/frontend/src/components/dialog.tsx` and update `app/frontend/src/components/dialog.test.tsx`; sweep consumers for stale variants. <!-- R9 -->

### Phase 4: Verification & Governance

- [x] T013 Update/add Playwright Settings coverage in `app/frontend/tests/e2e/settings-dialog.spec.ts`, `settings-agents.spec.ts`, and focused new specs as needed for deep links, history, anchors, in-context links, mobile, and modal stacking, with required Proves/Steps comments. <!-- R10 -->
- [x] T014 Add `app/frontend/tests/demo/settings-deep-links.demo.ts` and `app/desktop/tests/demo/settings-deep-links.demo.ts` following existing demo fixtures, without recording videos. <!-- R11 -->
- [x] T015 Amend Principle IV and governance metadata in `fab/project/constitution.md` to the `?settings=` overlay permission, version 2.4.0, Last Amended 2026-12-03. <!-- R12 -->
- [x] T016 Run `just setup` if needed, `just test-frontend`, `cd app/frontend && npx tsc --noEmit`, relevant `just test-e2e`/`just pw` settings specs, inspect generated files, and write `.fab-dispatch/3n73/apply-result.yaml`. <!-- R10 --> <!-- rework: re-run the verification gates after the cycle-1 fixes --> <!-- rework: cycle 3 — re-run gates after T024-T030 -->

### Phase 5: Rework cycle 2 (revised requirements)

- [x] T017 Extend `app/frontend/src/lib/settings-address.ts` (+ tests) with typed destination constants/builders, the `agents/preset/<name>` section, full-place validation, and non-string/invalid present values → General; replace the `readonly string[]` assertion in the tab guard; re-point every opener, palette entry (`use-global-palette-actions.ts`, `lib/palette/*.ts`), and row anchor to the builders. <!-- R13 -->
- [x] T018 Rework `app/frontend/src/contexts/settings-dialog-context.tsx` (+ tests): navigate with the actual pathname and hash, close quake on every closed→open transition including Back/Forward, and drop the try/catch in-memory fallback (tests use a memory router/explicit test provider). Preserve `settings` in `app/frontend/src/app.tsx` legacy layout translation (~L1288), kill redirect (~L2605), rejection redirect (~L2711), and the writeback. <!-- R14 -->
- [x] T019 Bound the overlay to the stage in `app/frontend/src/app.tsx` / `components/settings-dialog.tsx` so it never covers the status bar (`components/shell/shell.tsx` statusbar row), and close the mobile navigation drawer whenever Settings opens (gear, chooser Manage presets, any opener). <!-- R15 -->
- [x] T020 Give the preset delete alertdialog (and similar confirms in `settings-agent-presets.tsx`) modal registration, Tab/Shift+Tab wrap and single-Escape ownership; stop pending anchor lookups from stealing focus from it; fall back to `restoreWindowFocus()` when the captured opener is gone or is `document.body` (`settings-dialog.tsx`). <!-- R16 -->
- [x] T021 Fix `app/frontend/src/hooks/use-settings-anchor.ts` (+ tests): reset scroll once per arrival, scroll to top on in-place tab-top moves, focus the first enabled visible control; in `settings-agent-presets.tsx` resolve unknown names to the generic `presets` anchor after gig loads, select nothing, and make the first list option tabbable. <!-- R17 -->
- [x] T022 Bind pending rename/duplicate/delete to their target preset in `settings-agent-presets.tsx` and dismiss on navigation to another place; regression without sending a delete. <!-- R18 -->
- [x] T023 Verification hardening per R19: fix `app/frontend/src/app.test.tsx` writeback regression inside the router route; single-harness async anchor test; table-driven palette destination tests; literal-URL, Not Found, combined deep link, Back/Forward quake, delete-confirm focus, palette-opener focus fallback, preset named `new`, disabled-first-button tests; fix `app/frontend/tests/demo/settings-deep-links.demo.ts` mobile path (open Navigation, touch card affordance) and make its `--before` run work on base. Run `just test-frontend`, `cd app/frontend && npx tsc --noEmit`, `just test-e2e "settings"`, and `just demo settings-deep-links --before`; write `.fab-dispatch/3n73/apply-result.yaml`. <!-- R19 -->

### Phase 6: Rework cycle 3 (revised plan)

- [x] T024 Scope queued preset intents (`app/frontend/src/lib/agent-presets-intent.ts`, `settings-agent-presets.tsx` ~L194) to the Settings visit that requested them: drop the 10 s TTL carry-over so closing Settings (even while Agents shows Loading) discards the intent; regression: delayed fab config → arm Delete for a preset → close Settings before the panel mounts → Edit the same preset → no Delete confirmation. <!-- R18 -->
- [x] T025 Give an active one-shot form (Rename/Duplicate in `settings-agent-preset-forms.tsx` ~L50) focus priority over anchor resolution (`use-settings-anchor.ts` ~L51); extend the existing palette Rename e2e (`tests/e2e/settings-agents.spec.ts` ~L758) to assert the form input keeps focus after arrival. <!-- R16 -->
- [x] T026 In `settings-all-panel.tsx` (~L400, ~L444) + `use-settings-anchor.ts` (~L55), resolve focus only after the filtered row is stable (the query filter remounts the row via its category key); regression: in-place move from unfiltered All settings to `all/gui.enabled` on a terminal route leaves focus on the GUI switch, never `document.body`. <!-- R17 -->
- [x] T027 Dismiss the mobile navigation drawer on every explicit Settings request — including a tab-less request while Settings is already open and an in-place address change (e.g. Manage presets) — not only on the closed→open boolean (`app.tsx` ~L479, `settings-dialog-context.tsx` ~L58, `shell/shell.tsx` ~L387); extend the 375px touch test with: open Settings → open Navigation from the top bar → tap the gear → drawer closed, Settings visible and focused. <!-- R15 -->
- [x] T028 Replace the fixed 8 s anchor give-up in `use-settings-anchor.ts` (~L15, ~L65) with resolution tied to the active panel's loading completion or target appearance, cancelled on departure (`settings-agents-panel.tsx` ~L579 waits on both fetches); regression: a successful 8.7 s-late fab response still focuses, scrolls and flashes the named preset. <!-- R17 -->
- [x] T029 Exercise the visible in-context controls (Set SSH host in `open-button.tsx` ~L196, Font settings, Strip appearance, Edit presets in `spawn-agent-dialog.tsx` ~L308 incl. the inherited-preset case, More in Settings) and assert each emits the same place as its palette twin and closes its source (`use-global-palette-actions.test.tsx` ~L312 or colocated tests); gate the palette's Strip appearance entry on the same desktop-shell capability as the control (`use-global-palette-actions.ts` ~L261, `settings-strip-prefs.tsx` ~L131). <!-- R7 -->
- [x] T030 Cleanups: remove the unused `data-settings-focus` override from `use-settings-anchor.ts` (~L53); remove the stale `max-w-2xl` absence assertion and the `HTMLElement` cast in `dialog.test.tsx` (~L95, ~L107; use `toHaveClass` directly); fix the OpenAI MCP palette builder comment (`lib/palette/openai-mcp.ts` ~L12). <!-- R9 -->

### Phase 7: Manual rework after exhaustion (fix code, user-directed)

- [x] T031 Focus-trap resume priority: `useFocusTrap` (re)activation focuses a marked `data-focus-owner` (the preset `NameForm`) or keeps focus already inside the layer before falling back to the first stop — a palette Duplicate of the shown preset keeps the name input focused (`hooks/use-focus-trap.ts`, `settings-agent-preset-forms.tsx`, tests). <!-- R16 -->
- [x] T032 `GuiWMPicker` hands focus from the pending free-text fallback to the select that replaces it when the status read resolves (`components/gui-wm-picker.tsx`, tests). <!-- R17 -->
- [x] T033 Starting an inline preset action from another place (e.g. `agents/presets/new`) first moves to `agents/preset/<name>`, so only that form shows; `PresetsSection`/`SettingsAgentsPanel` now require the address and the local `selected`/`localNewForm` fallback state is deleted; preset tests run through an address-holding harness (`settings-agent-presets.tsx`, `settings-agents-panel.tsx`, tests). <!-- R6 -->
- [x] T034 Theme selector modal uses `useFocusTrap`: Tab is contained and Escape from any control cancels the preview and closes (`components/theme-selector.tsx`, tests). <!-- R4 -->
- [x] T035 `agentPresetAddress` maps the reserved opt-out `none` to the Presets list; the palette's final action memo depends on `settingsPlaceEntries` (`lib/settings-address.ts`, `hooks/use-global-palette-actions.ts`, tests). <!-- R7 -->
- [x] T036 The Settings overlay reserves the status bar wherever it mounts: `StatusBar` carries `rk-status-bar` and the stage rule keys on it (Host Overview mounts the bar directly) (`status-bar.tsx`, `globals.css`, Host-route bounds e2e). <!-- R15 -->
- [x] T037 `NameForm` does not take focus while a higher modal (the command palette) owns it; the focus-owner resume hands focus over when that modal closes (`settings-agent-preset-forms.tsx`, tests). <!-- R16 -->
- [x] T038 Inline confirms (`ConfirmBar`) make the rest of the enclosing modal layer `inert` while open, containing pointer as well as keyboard; the palette, outside the layer, stays usable (`hooks/use-inert-outside.ts`, tests). <!-- R16 -->
- [x] T039 Anchor resolver: an explicit request of the place already showing is a new arrival (`arrival` counter in the Settings context), and after focusing, the arrival keeps focus on the place when its control is replaced, until the user focuses or clicks elsewhere (`settings-dialog-context.tsx`, `use-settings-anchor.ts`, tests). <!-- R17 -->
- [x] T040 Visible in-context controls (card preset name incl. `none`, Theme settings footer, System card autostart link) are exercised and compared with their palette places (`settings-deep-link-controls.test.tsx`). <!-- R7 -->

## Execution Order

- T001 blocks T002 and every address consumer.
- T002 blocks T003-T011 and the history specs.
- T003-T005 block T006-T011 and T013-T014.
- T012 follows T003 so Settings no longer consumes `xl`.
- T015 may proceed independently; T016 is last.
- Cycle 2: T017 blocks T018-T023; T023 is last.
- Cycle 3: T024-T030 are independent; T016 re-runs last.

## Acceptance

### Functional Completeness

- [x] A-001 R1: The typed grammar round-trips all intake addresses and normalizes invalid input without a route error; the layout and terminal validators preserve it.
- [x] A-002 R2: URL state implements open=push, update=replace, close=replace, Back close, reload persistence, and quake close without losing other search keys.
- [x] A-003 R3: Settings fills only the stage on desktop and mobile, preserves live chrome and tab keyboard behavior, and uses the specified content and Presets layouts.
- [x] A-004 R4: The overlay hides native tiles, traps and restores focus, latches the gear, and leaves nested dialogs above it with correct Tab/Escape ownership.
- [x] A-005 R5: Every listed anchor resolves with scroll, intended focus, and reduced-motion-aware flash; named presets, new form, and registry search prefill work.
- [x] A-006 R6: Every existing opener lands on its assigned address; the old preset-focus observer and broad intent variants are gone.
- [x] A-007 R7: Every listed in-context control closes its source surface and lands on the correct row or fallback, including own/inherited preset resolution.
- [x] A-008 R8: Every new control has a palette twin reaching the same destination.
- [x] A-009 R9: Shared Dialog exposes only `sm` and `sheet` with unchanged behavior and no stale variant assertions.
- [x] A-010 R10: Unit, type, and relevant Playwright checks cover the new behavior and all changed Playwright tests carry valid intent comments.
- [x] A-011 R11: Both demo specs implement the required web and native-shell workflows and follow their fixture conventions.
- [x] A-012 R12: Constitution IV permits `?settings=` explicitly and governance reads 2.4.0 / 2026-12-03.

### Behavioral Correctness

- [x] A-013 R2: Tab-less open is General when closed and a location-preserving no-op while open; the Shortcuts toggle follows all three URL states.
- [x] A-014 R5: Unknown tabs normalize to General and unknown sections/items leave the tab top without throwing or selecting a different preset.
- [x] A-015 R6: Reloading or sharing `agents/presets/new` opens a form, while no URL can open rename, duplicate, or delete.

### Removal Verification

- [x] A-016 R6: `lib/agent-preset-focus.ts`, its import, and `PresetsIntent` `focus`/`new` variants are absent; one-shot intents survive only for duplicate/rename/delete.
- [x] A-017 R9: No `size="lg"` or `size="xl"` consumer, type member, branch, or test remains.

### Scenario Coverage

- [x] A-018 R2: Opening from each route keeps the underlying page mounted and Back closes to the pre-open history entry.
- [x] A-019 R5: `agents/preset/<name>` (revised by R13) selects the named editor; `all/gui.enabled` filters and focuses that registry row; `shortcuts/quake-terminal` focuses that binding.
- [x] A-020 R7: Chooser Manage presets reaches a named preset, then Back closes Settings and reload restores the same address.

### Edge Cases & Error Handling

- [x] A-021 R4: GUI off/restart and preset confirmations stack above Settings and a single Escape dismisses only the topmost dialog.
- [x] A-022 R5: Reduced motion suppresses smooth scrolling and flash, and missing/failed data sources never produce an anchor error or focus loop.

### Rework Cycle 2

- [x] A-028 R13: `agents/preset/new`, `agents/presets/new`, `?settings=123`, `?settings=false` and `all/gui.enabled/extra` resolve as R13 specifies through the real router; no address literal is duplicated outside the address module.
- [x] A-029 R14: Pathname and hash survive open/switch/close (incl. `/board/x/y`), `settings` survives every automatic terminal navigation, and Back/Forward into an open Settings closes the quake drawer.
- [x] A-030 R15: The overlay never overlaps the desktop status bar, and opening Settings on mobile closes the navigation drawer and gives Settings focus.
- [x] A-031 R16: The delete confirm owns focus (Tab wrap, single Escape) and closing a palette-opened Settings restores terminal focus.
- [x] A-032 R17: Scroll is reset once per arrival, the first enabled control takes focus, and unknown preset names land on a keyboard-reachable list with nothing selected.
- [x] A-033 R18: A pending preset action never applies to a different preset after navigation.
- [x] A-034 R19: The hardened tests and the web demo (desktop, mobile, and `--before`) pass through `just` recipes.

- [x] A-035 R18/R16/R17/R15: An abandoned Delete never resurfaces on a later visit; one-shot forms keep input focus; in-place All-settings jumps keep focus on the target control; every explicit Settings request on mobile dismisses Navigation; slow-but-successful data still resolves the anchor.
- [x] A-036 R7: Each visible in-context control emits the same place as its palette twin and closes its source; Strip appearance is offered in the palette only where the control renders.

### Code Quality

- [x] A-023 Pattern consistency: New modules and components use the repository's typed pure-helper, colocated-test, context-adapter, and Control patterns.
- [x] A-024 No unnecessary duplication: One address module and one anchor resolver own the grammar and arrival behavior; no parallel focus or serializer paths exist.
- [x] A-025 Type safety: New code narrows unknown input without `as` casts and centralizes address literals instead of spreading magic strings.
- [x] A-026 Test strategy: New behavior has colocated unit tests and affected workflows have Playwright coverage through `just` recipes.
- [x] A-027 Comment hygiene: No stale Dialog-size, in-memory Settings state, or observer-based focus comments remain in touched files.

## Notes

- Apply checks tasks only; review owns Acceptance.
- Demo videos are not recorded during apply; ship owns evidence.
- The titlebar current-host actions popover is the confirmed natural slot for `Strip appearance…`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `useSyncExternalStore` over overlay modal counts to deactivate the Settings trap while a higher modal is open | Existing overlay registry is the shared source for modal presence; avoids DOM-global focus observers and preserves nested stacking | S:80 R:85 A:85 D:85 |
| 2 | Confident | `Strip appearance…` belongs in the current-host actions popover | Source inspection found color and host-management actions already grouped there; it is the strip's natural preference slot | S:75 R:85 A:85 D:80 |
| 3 | Confident | Unknown preset names resolve to the generic Presets section anchor, while valid names select and focus the editor | Intake explicitly requires list fallback and never an error | S:85 R:85 A:80 D:80 |
| 4 | Confident | Address updates caused by create/select/rename/delete completion replace the current entry with the resulting place | These are in-place location changes, not new opens; Back must not walk editing steps | S:75 R:85 A:75 D:70 |
| 5 | Confident | Parse ignores path segments beyond section/item rather than surfacing a route error | The grammar has three positions and invalid anchors degrade safely; no error page is wanted | S:65 R:90 A:75 D:70 |
| 6 | Confident | Closing Settings restores the connected opener, with `.xterm textarea` as the terminal fallback | Matches the intake's focus-return contract without introducing a second focus-memory system | S:70 R:85 A:75 D:70 |

6 assumptions (2 certain, 4 confident, 0 tentative).
