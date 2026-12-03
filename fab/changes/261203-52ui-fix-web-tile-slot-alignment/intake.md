# Intake: Fix Web Tile Slot Alignment

**Change**: 261203-52ui-fix-web-tile-slot-alignment
**Created**: 2026-12-03

## Origin

> "There is a flicker that happens when certain URLs are loaded in hexokit" — supplied with a screen recording, and a request for a fix PR. Later addition in the same conversation: other people report a PERMANENT shift of the web tile's render, sometimes 10–20 px, and the user wants it covered if it is the same pattern.

**Interaction mode**: conversational diagnosis followed by a promptless dispatch (`{questioning-mode} = promptless-defer`). The root causes below were established by reading the code during that conversation; the decisions D1–D9 were made there and are NOT to be re-opened. This intake was generated without asking questions; the code references were re-verified against the tree at intake time (line numbers below are from that read).

**Theme of the change**: *the web tile's page stays aligned with its slot.* Two defects break that today:

- **Part 1 — transient jump.** The page inside a web tile jumps down ~2 CSS px for about one display frame and snaps back, on every load start/stop, and — in the desktop shell — on every same-document navigation (hash / History API update) of the displayed page.
- **Part 2 — permanent offset.** In the desktop shell the native guest view is positioned with CSS pixels applied verbatim as DIPs, which is wrong whenever the host view's app zoom factor is not 1. This yields a permanent, position-proportional offset (10–20 px for typical tile positions).

**Evidence (Part 1).** The recording is in `.uploads/` in the worktree — a `.mov` whose filename contains a narrow no-break space, so glob it (`.uploads/*.mov`). `.uploads/` is gitignored (`.gitignore:164`) and the file MUST NOT be committed. It shows a web tile (address kind `present`, a self-contained HTML page "BC Engine Simulator" at `…/bc-engine-simulator.html#scenario=self-wake&…`) auto-playing through steps. On every step change the page content inside the tile jumps DOWN by about 2 CSS px (4 device px on the retina recording) for roughly one display frame, then snaps back. The tile chrome (tile header, tab strip, URL row) does not move; only the page does. No spinner and no green sweep are visible in the shifted frames. Frame analysis: the frames at ~9.667 s and ~10.367 s show the page 4 device px lower than the neighbouring frames, each for one frame, coinciding with "step N of 8" advancing.

**Evidence (Part 2).** Second-hand report only ("other people report a permanent shift, sometimes 10–20 px"). No recording, no reproduction. The mechanism below was found by reading the code and is UNVERIFIED empirically.

## Why

**The pain.** A web tile is a browser pane: the page is expected to sit exactly in the slot the chrome draws for it. Part 1 makes any page that updates its URL fragment or uses `history.pushState`/`replaceState` (simulators, slide decks, SPA routers, anything with deep-linkable state) visibly twitch on every state change — in the desktop shell the whole native guest surface physically moves. It also has functional collateral: each such "load" resets find-in-page and can flash the tab spinner. Part 2 leaves the page permanently mispositioned and mis-sized relative to its slot (covering chrome on one side, exposing a gap on the other) for anyone whose shell is not at 100% app zoom, and because Chromium keeps zoom per origin the state survives restarts — users cannot tell why it is wrong.

**If it is not fixed.** "Certain URLs flicker" stays an unexplained, page-dependent defect; find-in-page is unusable on self-updating pages in the shell; and the permanent-offset reports stay open with no known cause.

**Why this approach.**
- For Part 1 there are two independent causes and both are fixed, because each alone leaves a defect: (i) the load progress line is an in-flow 2px element, so ANY loading edge shifts the frame area — fixing only the relay would leave the 2px shift on genuine loads; (ii) the shell reports same-document navigations as loads — fixing only the layout would leave the find reset and spinner flash. Fixing (i) in the SPA also removes the visible jump for older installed shells that still over-report.
- The tty tile already rejected an in-flow progress strip for the same reason (layout shift → resize churn); the web tile's in-flow form was recorded as "fine over an iframe". That premise is false for the native engine, where a layout shift moves a separate OS-composited view.
- For Part 2 the conversion belongs in main, the only place the host webContents' zoom factor is known authoritatively; SPA-side guessing from `devicePixelRatio` conflates display scale with zoom and is rejected.

## What Changes

### Root cause — Part 1 (verified by reading the code; item 3 is UNVERIFIED empirically)

1. **In-flow progress line.** `app/frontend/src/components/iframe-window.tsx:1521` renders the load progress line as an IN-FLOW flex child of the tile column (`<div ref={wrapperRef} className="flex flex-col flex-1 min-h-0">`), between the URL row / find bar and the frame area:

   ```tsx
   {activeLoading && !onboarding && <div className="rk-web-progress" data-testid="web-load-progress" />}
   ```

   with `activeLoading = activeChrome?.loading ?? !onboarding` (`iframe-window.tsx:359`). Its CSS (`app/frontend/src/globals.css:711–724`):

   ```css
   .rk-web-progress {
     position: relative;
     height: 2px;
     flex-shrink: 0;
     overflow: hidden;
   }
   .rk-web-progress::after {
     content: "";
     position: absolute;
     inset: 0;
     width: 38%;
     background: var(--color-accent-green);
     animation: rk-web-progress-sweep 1.15s ease-in-out infinite;
   }
   ```

   So mounting it takes 2px of layout height: the frame area (`data-testid="web-zoom-frame-wrapper"`, `className="relative flex-1 min-h-0 overflow-hidden"`, `iframe-window.tsx:1645–1649`) shrinks by 2px and moves down 2px; unmounting moves it back. Reduced-motion form: `globals.css:3171` (`.rk-web-progress::after { animation: none; width: 100%; opacity: 0.35; }`).

2. **The native engine turns the shift into a physical move.** `app/frontend/src/components/web-frame-native.tsx` `measure()` (lines 178–206) reads the placeholder's `getBoundingClientRect()` and sends deduped bounds over the bridge (`setShellWebViewBounds`). It runs from a `ResizeObserver` on the placeholder (lines 401–407), from a `useLayoutEffect` after EVERY render of the engine (lines 412–414), on `window` resize, and on activation. A 2px shift therefore moves the guest `WebContentsView`. Two bounds sends in quick succession (shift, un-shift) explain a one-frame jump with no DOM paint of the spinner or sweep in between.

3. **The shell reports same-document navigations as loads.** `app/desktop/src/main.ts` `wireGuestRelay` (lines 1448–1531) relays Electron's loading events unfiltered:

   ```ts
   contents.on("did-start-loading", () => relay("loading", { loading: true }));   // :1473
   contents.on("did-stop-loading", () => relay("loading", { loading: false }));   // :1474
   ```

   The simulator page rewrites its URL fragment on every step (a same-document navigation). UNVERIFIED but strongly expected: Electron emits `did-start-loading` / `did-stop-loading` for same-document navigations (fragment changes, `history.pushState` / `replaceState`), so each step is reported to the SPA as a full load.
   This is the one link in the Part 1 chain not yet observed directly; apply's first shell e2e must demonstrate it before the relay is changed (see D5).

4. **Collateral of (3).** On each `loading: false` the native engine runs `setFind(null)` and `onLoadRef.current(url)` (`web-frame-native.tsx:232–243`), and the chrome's `handleFrameLoad` clears the find query (`iframe-window.tsx:372–375`, `setFindQuery("")`) — so find-in-page is reset by every hash update on such a page. The tab-strip spinner (`const showSpinner = chrome?.loading === true;`, `iframe-window.tsx:1096`, rendered as `data-testid="web-tab-spinner"`) can flash.

"Certain URLs" therefore means: pages that perform same-document navigations while displayed, most visibly in the desktop shell's native engine. Genuine loads also shift the frame 2px at load start and at load end — the same defect, just less noticeable.

### Part 1a — the web tile's load progress line takes no layout height (D1, D2)

**D1 — no layout footprint.** The line's appearing and disappearing MUST NOT change the frame area's position or size, on either engine (browser `<iframe>` and shell native guest). Keep, unchanged:
- the element's presence as the loading state (rendered only while the ACTIVE frame loads, never during onboarding);
- `data-testid="web-load-progress"`;
- the look: a 2px accent-green indeterminate sweep (`rk-web-progress-sweep` keyframes, 38% wide bar, 1.15 s ease-in-out infinite), and the reduced-motion static form (no animation, full width, opacity 0.35).

**D2 — placement.** The line MUST NOT be drawn over the frame area: in the shell the native guest is composited ABOVE the DOM across the whole frame-wrapper rect and would cover it. Paint it on the 2px immediately ABOVE the frame area — the bottom edge of whichever chrome row sits directly above the content:
- the URL row (`iframe-window.tsx` ~line 1340: `relative flex items-center gap-0.5 px-1.5 h-[33px] border-b rk-card-border bg-bg-card shrink-0`), or
- the find bar when it is open (`find-bar.tsx:69`: `flex items-center gap-1.5 px-2 h-[35px] border-b border-border bg-bg-primary shrink-0`, rendered between the URL row and the progress line at `iframe-window.tsx:1502–1516`).

Suggested shape (the plan may refine the CSS, not the outcome): a zero-height in-flow anchor at the current DOM position with an absolutely positioned 2px line growing UPWARD from it, e.g.

```css
.rk-web-progress {            /* zero-height anchor: no layout footprint */
  position: relative;
  height: 0;
  flex-shrink: 0;
  z-index: 10;
  pointer-events: none;
}
.rk-web-progress::before {    /* or an inner element: the 2px track, above the anchor */
  content: "";
  position: absolute;
  left: 0; right: 0;
  bottom: 0;                  /* occupies the 2px ABOVE the frame area */
  height: 2px;
  overflow: hidden;
}
/* the sweeping 38% bar and the reduced-motion rule keep their current form inside the track */
```

Because the DOM position stays "after the find bar, before the content", the same element lands on the URL row's bottom edge when the find bar is closed and on the find bar's bottom edge when it is open, with no branching. One placement for both engines — one chrome, per the existing P3 "one chrome, N frames" rule. The line must stay inside the tile (it paints over the chrome row's bottom border, which is acceptable) and must not intercept pointer events.

**Consistency with the tty tile.** `docs/memory/run-kit/ui/lenses-and-layout.md` (~line 454, Design Decision "Progress line is an absolute overlay, not an in-flow strip") records the tty tile's form: a zero-height `relative` wrapper (`.rk-tty-progress`, `globals.css:767–790`) with an `absolute`, `pointer-events: none` 2px bar. The web tile adopts the same no-footprint principle. One deliberate difference: the tty bar is `top: 0` and OVERLAYS the top of the content (fine over xterm, which is DOM); the web line must sit ABOVE the content because the native guest would cover an overlay. That passage's **Rejected** entry currently reads "The web tile's in-flow `.rk-web-progress` form (fine over an iframe whose element's presence IS the loading state, resize-churn over xterm)" — it describes the web tile's in-flow form as fine and must be corrected at hydrate.

**Not in scope here**: the look of the line, the tab spinner, the tty tile's progress line.

### Part 1b — the shell does not report same-document navigations as loads (D3, D4, D5)

**D3.** For a fragment / History-API (same-document) navigation of a guest, the shell MUST relay neither `loading: true` nor `loading: false`. The `url` relay on `did-navigate-in-page` stays exactly as is (`main.ts:1492`, `contents.on("did-navigate-in-page", (_event, url) => relayUrl(url));` — address-bar tracking and the `canGoBack` / `canGoForward` flags). Consequently a hash update no longer resets find state, flashes the tab spinner, or mounts the progress line.

**D4 — pairing constraint.** From the SPA's point of view `loading` must stay paired:
- a suppressed start MUST suppress its matching stop;
- a real cross-document load MUST always yield `true` then `false` — a progress line that never clears is worse than the flicker;
- the adoption replay in `adoptWebView` (`main.ts:1606`, `send("loading", { loading: contents.isLoading() });`) MUST agree with the same rule: it reports the loading state as the relay would have left it, never a raw `isLoading()` that is true only because of a same-document navigation.

An implication of D4 the plan must cover (derived, not a new requirement): Electron emits ONE `did-start-loading` per idle→loading transition. If a same-document navigation starts a (suppressed) loading period and a real cross-document main-frame navigation begins before `did-stop-loading`, no second `did-start-loading` fires — the relay must then emit `loading: true` at the point it learns the load is real and relay the eventual stop. The reverse order (a same-document navigation during a real load) needs nothing: the start was already relayed and the stop is the real one.

**D5 — mechanism chosen empirically at apply.** How Electron main tells a same-document load apart is NOT decided here; it is chosen at apply and proven by a shell e2e spec. Candidates to evaluate:
- (a) tracking `did-start-navigation` details (`isSameDocument`, `isMainFrame`) — the repo already uses these fields for host views (`main.ts:1155–1156`: `if (!details.isMainFrame || details.isSameDocument) return;`, and the pure `watchesHostLoad(nav)` in `app/desktop/src/views.ts`);
- (b) `contents.isLoadingMainFrame()` sampled at `did-start-loading`.

Do NOT assume event ordering from memory (e.g. whether `did-start-navigation` precedes `did-start-loading` for a renderer-initiated same-document navigation) — the spec must demonstrate it. Subframe cross-document loads SHOULD keep whatever loading behaviour they have today unless the chosen mechanism makes that impossible, in which case the plan says so explicitly.

The repo's pattern for decisions of this kind is an electron-free pure function with `node:test` coverage (`nextLoadFailed` / `watchesHostLoad` in `views.ts` + `views.test.ts`; the guest registry in `web-views.ts`); `main.ts` exports nothing for tests. The pairing rule is a natural fit for the same shape (a small reducer over navigation/loading events that returns "relay true / relay false / relay nothing").

The SPA side needs no change for D3: `web-frame-native.tsx`'s `loading` handler keeps its meaning ("a document load started / finished").

### Root cause — Part 2 (found by reading the code; UNVERIFIED empirically)

This MUST be reproduced in the shell e2e lane at apply BEFORE it is fixed.

- `web-frame-native.tsx` `measure()` sends the placeholder's `getBoundingClientRect()` — CSS pixels of the host SPA, each component `Math.round`ed — through `setShellWebViewBounds(tabKey, rect)` (`app/frontend/src/lib/shell.ts:1087–1098`, `bridge.bounds(tabKey, rect.x, rect.y, rect.width, rect.height)`).
- `app/desktop/src/main.ts` `web:bounds` handler (lines 3332–3350) applies that rect VERBATIM as DIP:

  ```ts
  // web:bounds — DIP coordinates relative to the host view's content, applied
  // verbatim: the host view fills the window content area, so host-view
  // coordinates ARE win.contentView coordinates and no offset is added. …
  const bounds = { x: parsed.x, y: parsed.y, width: parsed.width, height: parsed.height };
  webViews = setWebViewBounds(webViews, guest.hostContentsId, guest.tabKey, bounds);
  if (guest.visible && isGuestHostAttached(guest)) guest.handle.setBounds(bounds);
  ```

  `parseWebBoundsPayload` (`main.ts:2575–2593`) rounds the four numbers. The stored record (`WebViewEntry.bounds`, `app/desktop/src/web-views.ts:87–91`, documented there as "rounded DIPs") is re-applied the same way at three more sites: the host attach plan (`main.ts:1324`, `item.handle.setBounds(item.bounds)`), adoption (`main.ts:1586`, `entry.handle.setBounds(entry.bounds)`), and `web:visible {true}` (`main.ts:3368`, `guest.handle.setBounds(guest.bounds)`).
- `app/desktop/src/menu.ts` gives the shell a View menu with Zoom In / Zoom Out / Actual Size: `zoomBy(±0.5)` → `contents.setZoomLevel(contents.getZoomLevel() + delta)` on `focusedWebContents()` (lines 166–176), bound to ⌘+ / ⌘− / ⌘0 on macOS (lines 295–300) and present as accelerator-less items on Windows/Linux (lines 325–327). When the focused webContents is the host SPA view, its zoom factor is no longer 1. Chromium keeps zoom level per origin, so it is expected to survive restarts and to apply to every view of the same origin (UNVERIFIED for this shell's sessions).
- CSS px equal DIP only at host zoom factor 1 (factor = 1.2^level). At one zoom-in step (level 0.5 ≈ factor 1.095) a frame area whose top-left is ~150 CSS px from the view origin is placed ~14 DIP too far up/left and is ~9.5% too small for its slot; zoomed out it lands too far down/right and oversized. That is a permanent, position-proportional offset in the 10–20 px range for typical tile positions — matching the report.
- Nothing in the SPA or main scales bounds by the host zoom factor: in `app/desktop/src` the only zoom-factor code is the guest CONTENT-zoom path (`web:zoom` → `setZoomFactor(parsed.factor)` at `main.ts:3470`, the `zoomFactor` record in `web-views.ts`, and its re-application on adoption at `main.ts:1592`). Among main's `ipcMain.handle` channels, `web:bounds` is the only one on which the SPA supplies a pixel rect.

**Honest caveat (record in the PR too).** This is ONE mechanism that produces the reported symptom; the reporters' actual cause is not confirmed. If the offset is seen at 100% app zoom, it is a different defect and is NOT claimed fixed by this change.
<!-- assumed: the reported permanent 10–20 px shift is the host-zoom mechanism — matches magnitude and permanence, but no reporter's zoom level or reproduction is available -->

### Part 2 — guest bounds match the placeholder at any host zoom factor (D7, D8)

**D7.** Guest bounds MUST match the placeholder at any host zoom factor. Convert in MAIN, where the sender host webContents' zoom factor is known (`event.sender.getZoomFactor()` or equivalent; for non-IPC apply sites, the entry's host webContents via `webContents.fromId(entry.hostContentsId)`): the SPA keeps sending CSS px — no SPA-side guessing from `devicePixelRatio` — and main scales to DIP (`dip = css × hostZoomFactor`).

The stored bounds record must be kept in a form that stays correct when re-applied later (show, attach, adopt — the four `setBounds` sites listed above) and when the host zoom changes. The plan decides between:
- storing CSS px and scaling at every apply, or
- storing DIP and re-requesting from the SPA;

either way **a host zoom change must end with correctly placed guests without waiting for an unrelated resize**. Points the plan must settle (observations from the code, not extra requirements):
- A programmatic `setZoomLevel` is not known to raise a webContents event main can listen for (Electron's `zoom-changed` is the user ctrl-wheel gesture — already relayed for guests at `main.ts:1530`); the menu handlers in `menu.ts` are where the shell changes host zoom, so they are a natural place to trigger a re-apply. Verify at apply.
- The SPA dedupes bounds on the last-sent CSS rect, so after a zoom change it will not re-send a placeholder rect whose CSS values happen to be unchanged; main must not depend on a re-send.
- Per-origin zoom may change the factor of another window's host view of the same origin, and a shell may start with a persisted non-zero level — reading the factor at each apply covers the startup case; the re-apply should cover every mounted, visible, attached guest whose host factor may have changed.
- Rounding: the SPA rounds CSS px before sending and main rounds again; with scaling the accumulated error must stay within the 1 px tolerance D9 asserts. Round once after scaling in main; whether the SPA's pre-rounding has to go is the plan's call based on what the e2e shows.
- The existing rules stay intact: bounds PARK while a guest is hidden or its host is detached (a `setBounds` on a hidden view re-shows it — Electron 43 / Linux), painting is gated on `isGuestHostAttached`, and the identity mapping (host view fills the window content area, no offset) is unchanged.
- The comments that describe the rect as "DIP … applied verbatim" (`main.ts` `web:bounds`, `web-views.ts` `bounds`, the engine header in `web-frame-native.tsx`) must be brought in line with the new unit contract.

**D8.** Guest CONTENT zoom (the SPA's per-bucket `web:zoom` factor) is a separate axis and is NOT changed. Whether the guest's own content should additionally follow host zoom is out of scope — recorded as a follow-up question only.

### Verification (D6, D9)

All tests run through `just` recipes only (see `fab/project/context.md` § Testing): `just test-frontend` (Vitest), `just test-e2e` / `just pw test <name>` (web-lane Playwright), `just test-desktop-e2e` (shell-lane Playwright Electron, `scripts/test-desktop-e2e.sh`), `just demo <name>` (recordings). Every new or modified Playwright `test()` carries the Constitution's **Proves:** / **Steps:** JSDoc block, and each spec file its shared-setup header.

Expected coverage:

1. **Vitest unit test for the chrome** (`app/frontend/src/components/iframe-window.test.tsx`, existing `describe("load progress line (R11)")` at ~line 502): progress line present while loading, absent after, and structurally out of flow (e.g. the element carries the zero-height anchor form rather than a 2px in-flow box — jsdom does no layout, so assert structure/class, not geometry).
2. **Web-lane Playwright e2e** (`app/frontend/tests/e2e/`, beside `web-tile-chrome.spec.ts` / `web-tile-find.spec.ts`; helpers in `_web-tile.ts`): the frame wrapper's (`web-zoom-frame-wrapper`) bounding box is IDENTICAL with and without `web-load-progress` mounted.
3. **Shell-lane e2e for Part 1** (`app/desktop/tests/e2e/`, alongside `web-native.spec.ts`; helpers `launchShell`, `startGuestStub`, `viewTree` in `_shell.ts` — `viewTree` already returns each view's `getBounds()`): load a page that performs fragment and `pushState` updates and assert
   - no `loading` relay for those updates,
   - no `web-load-progress` element appears,
   - the guest view's bounds are unchanged,
   - an entered find query survives;
   and that a REAL navigation still shows and then clears the progress line. This spec is also where D5's mechanism (event ordering) is demonstrated.
4. **Shell-lane e2e for Part 2 (D9)**: set the host view's zoom level to a non-zero value and assert the guest view's bounds coincide with the placeholder rect converted by the zoom factor (within 1 px rounding), at both a zoomed-IN and a zoomed-OUT level, and again after returning to Actual Size. The reproduction of the defect on the unfixed tree comes first (see Root cause — Part 2).
5. **Pure-function unit tests** for any decision logic extracted into electron-free modules (`app/desktop/src/*.test.ts`, `node:test`), following the existing pattern. Note: no `just` recipe runs the desktop unit tests today — CI runs `cd app/desktop && pnpm run compile && pnpm test` (`.github/workflows/ci.yml:325`).

**PR evidence (Constitution § PR Evidence).** The diff touches `app/desktop/src/` and the behaviour differs by engine, so before/after `just demo` recordings are REQUIRED for the shell lane AND the web lane (web lane: desktop and mobile viewports, the `just demo` default; shell lane has no mobile variant). Part 2 is shell-only and needs a shell recording, before/after. Demo specs live at `app/frontend/tests/demo/<name>.demo.ts` (web) and `app/desktop/tests/demo/<name>.demo.ts` (shell); the same name in both records both lanes in one `just demo <name> --before` invocation. Recordings are attached with `gh pr … --attach`, never committed. The PR body lists scenarios exercised and results, and states the Part 2 caveat.

### Out of scope (decided)

- **Older installed shells** that still relay loading for same-document navigations: D1/D2 remove the visible jump for them; the spinner flash and find reset remain until the shell updates. NO SPA-side heuristic to guess same-document loads.
- **The iframe engine's `navigate()`** (`app/frontend/src/components/web-frame-iframe.tsx:419–430`, back/forward) pre-emptively calls `setLoading(true)` and relies on a `load` event to clear it — a same-document history traversal may never fire `load`. Noticed while diagnosing, not verified, NOT changed here; follow-up only.
- **No redesign** of the progress line's look, the tab spinner, or the tty tile's progress line.
- **Guest content following host zoom** (D8) — follow-up question only.
- **An offset observed at 100% app zoom** — a different defect, not addressed.

## Affected Memory

- `run-kit/ui/lenses-and-layout`: (modify) the **Load progress line** paragraph (~line 69) — the line is no longer "rendered at the content's top edge" in flow; it is a zero-footprint line painted on the 2px above the frame area (bottom edge of the URL row or open find bar), one placement for both engines, and why it must not overlay the frame (native guest composited above the DOM). The Design Decision "Progress line is an absolute overlay, not an in-flow strip" (~line 454) — its **Rejected** entry calls the web tile's in-flow form fine; correct it, and record the web tile's own decision (no layout footprint; above-not-over placement). Also note that in the native engine `loading` means a cross-document load only.
- `run-kit/desktop-shell`: (modify) the guest relay table (~line 193, `did-start-loading` / `did-stop-loading` → `loading`) — same-document navigations are not relayed as loading, the pairing rule, and the adoption replay's agreement with it; the bounds contract (~lines 185 and 213, "Bounds are DIP coordinates relative to the host view, applied verbatim") — `web:bounds` carries CSS px, main scales by the host zoom factor at apply, and guests are re-placed on a host zoom change; add Design Decisions for both (mechanism chosen for same-document detection; where and how bounds are converted), and the two new shell e2e specs in the Testing paragraph (~line 226).

## Impact

**Frontend (`app/frontend/`)**
- `src/components/iframe-window.tsx` — the progress line's markup/placement (~line 1521); comment above it.
- `src/globals.css` — `.rk-web-progress` rules (lines 703–724) and the reduced-motion rule (line 3171). `.rk-tty-progress-indeterminate` reuses the `rk-web-progress-sweep` keyframes — keep the keyframes name.
- `src/components/iframe-window.test.tsx` — the R11 progress-line tests.
- `src/components/web-frame-native.tsx` — no behaviour change expected for Part 1; for Part 2 only the header/unit comments, plus the rounding in `measure()` if the plan moves rounding to main. `web-frame-native.test.tsx` if touched.
- `tests/e2e/` — one new or extended web-tile spec (frame wrapper box stability).
- `tests/demo/` — a web-lane demo spec for the PR recording.

**Desktop shell (`app/desktop/`)**
- `src/main.ts` — `wireGuestRelay` loading relays (1473–1474), `adoptWebView` replay (1606), the `web:bounds` handler (3332–3350) and the three other `setBounds` apply sites (1324, 1586, 3368); `parseWebBoundsPayload` (2575–2593) if rounding moves.
- `src/web-views.ts` (+ `web-views.test.ts`) — the `bounds` record's unit/documentation, possibly per-guest loading-relay state.
- `src/views.ts` (+ `views.test.ts`) or a sibling electron-free module — pure helpers for the loading-pairing rule and the CSS-px→DIP conversion.
- `src/menu.ts` — only if the host-zoom-change re-apply is triggered from the zoom menu handlers.
- `tests/e2e/` — new shell specs for Part 1 (same-document navigation) and Part 2 (host zoom); the guest stub in `_shell.ts` serves a plain titled page today, so the Part 1 spec needs a page that performs fragment and `pushState` updates (spec-owned stub or an extension of `startGuestStub`).
- `tests/demo/` — shell-lane demo spec(s) for the PR recordings.

**IPC / contracts.** The `web:event` `loading` relay keeps its shape (`{ tabKey, kind: "loading", loading }`) but fires less often. The `web:bounds` payload keeps its shape (`{ tabKey, x, y, width, height }`); its unit is stated as CSS px of the sender host view. No preload/bridge API change is expected. An older SPA talking to a newer shell and vice versa both keep working (the SPA already sends CSS px; an older shell simply keeps today's behaviour).

**No backend (Go) change. No new route, setting, palette action, or keyboard shortcut.**

**Docs.** `docs/memory/run-kit/ui/lenses-and-layout.md` and `docs/memory/run-kit/desktop-shell.md` at hydrate (see Affected Memory).

## Open Questions

None of these block apply; they are recorded so they are not lost.

- Does Electron 43 emit `did-start-loading` / `did-stop-loading` for same-document navigations in a `WebContentsView` guest, and in what order relative to `did-start-navigation` / `did-navigate-in-page`? (Answered by apply's first shell e2e — D5.)
- Do the people reporting the permanent shift run the shell at an app zoom other than 100% (does View → Actual Size remove their offset)? Unknown; the fix is correct regardless, but only this confirms it is THEIR defect.
- Follow-up (not this change): should a guest's content additionally follow the host's app zoom? (D8.)
- Follow-up (not this change): the iframe engine's `navigate()` sets `loading` before a history traversal that may be same-document and never fire `load`.
- Follow-up (not this change): the View-menu zoom items act on `focusedWebContents()`, which can be a guest — a guest zoomed that way bypasses the SPA's zoom buckets. Observed while reading `menu.ts`; not verified.
- Housekeeping: there is no `just` recipe for the desktop unit tests (`node --test` over `app/desktop/dist`), while `context.md` asks for tests through `just` only.

## Assumptions

<!-- STATE TRANSFER: This table is the sole continuity mechanism between the intake-stage
     agent and the apply-entry agent (which co-generates plan.md). -->

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | D1 — the web tile's load progress line occupies no layout height on either engine; presence-as-state, `data-testid="web-load-progress"`, the 2px green sweep and the reduced-motion static form are kept | Discussed — decided in the diagnosis conversation; root cause verified at `iframe-window.tsx:1521` and `globals.css:711` | S:95 R:85 A:90 D:90 |
| 2 | Certain | D2 — the line is painted on the 2px immediately above the frame area (bottom edge of the URL row, or of the find bar when open), never over the frame; one placement for both engines | Discussed — decided; the native guest is composited above the DOM across the frame-wrapper rect, and the existing "one chrome, N frames" rule forbids per-engine chrome | S:90 R:85 A:85 D:85 |
| 3 | Certain | CSS shape for D2: `.rk-web-progress` is reworked in place into a zero-height anchor at its current DOM position with an absolutely positioned 2px track growing upward, mirroring `.rk-tty-progress` but above rather than over the content | Discussed — the conversation named this shape as the example, and the tty precedent (`globals.css:767`) is the same form; any equivalent CSS that satisfies D1/D2 is acceptable and trivially changed | S:85 R:95 A:85 D:70 |
| 4 | Certain | D3 — the shell relays neither `loading: true` nor `loading: false` for a same-document (fragment / History-API) navigation; the `url` relay on `did-navigate-in-page` is untouched | Discussed — decided; relay sites verified at `main.ts:1473–1474` and `:1492` | S:90 R:80 A:85 D:85 |
| 5 | Certain | D4 — `loading` stays paired for the SPA: a suppressed start suppresses its stop, a real cross-document load always yields true then false, and the adoption replay (`main.ts:1606`) follows the same rule | Discussed — decided; a never-clearing progress line was explicitly judged worse than the flicker | S:90 R:80 A:85 D:85 |
| 6 | Confident | D4 implication: a real cross-document main-frame navigation that begins while a suppressed same-document loading period is still open must be upgraded to a relayed `true` (and its stop relayed) | Derived from D4 plus Electron firing one did-start-loading per idle-to-loading transition; not stated in the conversation, so recorded as inference for the plan to cover | S:60 R:80 A:75 D:70 |
| 7 | Confident | D5 — the same-document detection mechanism is chosen empirically at apply between (a) `did-start-navigation` details and (b) `isLoadingMainFrame()` at `did-start-loading`, proven by a shell e2e; subframe cross-document loads keep today's behaviour unless impossible | Discussed — the choice was deliberately deferred to apply with named candidates; `isSameDocument` is already used for host views at `main.ts:1156` | S:80 R:75 A:60 D:55 |
| 8 | Confident | Electron emits `did-start-loading` / `did-stop-loading` for same-document navigations of a guest, which is why every simulator step reads as a load | UNVERIFIED — strongly expected from the recording (one jump per step, page rewrites its fragment) but not observed in a spec; only a spec can settle it, and if false D1/D2 still remove the jump and D3 becomes a guard | S:65 R:70 A:45 D:60 |
| 9 | Certain | D6 — verification through `just` recipes only: a Vitest chrome test, a web-lane e2e on the frame wrapper's bounding box, and a shell-lane e2e for fragment and pushState updates plus a real navigation | Discussed — decided; recipes verified in the `justfile` (`test-frontend`, `test-e2e`, `test-desktop-e2e`) | S:90 R:90 A:90 D:85 |
| 10 | Certain | PR evidence: before/after `just demo` recordings for the shell lane and the web lane (web: desktop and mobile); recordings attached, never committed | Constitution § PR Evidence — the diff touches `app/desktop/src/` and behaviour differs by engine | S:90 R:90 A:95 D:90 |
| 11 | Confident | Demo specs use one shared name in `app/frontend/tests/demo/` and `app/desktop/tests/demo/` so a single `just demo <name> --before` records both lanes; a separate shell-only spec may cover Part 2 | Agent inference from `context.md`'s routing rule (a name in both records both); naming is free to change | S:55 R:95 A:80 D:70 |
| 12 | Certain | Out of scope: older shells keep the spinner flash and find reset until updated; no SPA-side heuristic to guess same-document loads | Discussed — decided | S:90 R:85 A:80 D:90 |
| 13 | Certain | Out of scope: the iframe engine's `navigate()` loading behaviour is a follow-up only; no redesign of the line's look, the tab spinner, or the tty progress line | Discussed — decided; `navigate()` verified at `web-frame-iframe.tsx:419` | S:90 R:90 A:85 D:90 |
| 14 | Certain | D7 — guest bounds are converted from CSS px to DIP in main using the host webContents' zoom factor; the SPA keeps sending CSS px and does no `devicePixelRatio` guessing | Discussed — decided; the verbatim application is verified at `main.ts:3346–3348` and the three re-apply sites | S:90 R:75 A:85 D:85 |
| 15 | Confident | Storage form for D7: store CSS px on the registry entry and scale at every apply site, and re-apply mounted, visible, attached guests when main changes a host's zoom | The conversation left "store CSS px vs store DIP and re-request" to the plan; storing CSS px needs no SPA round-trip and covers show, attach and adopt uniformly, but how main learns of a zoom change is unverified | S:65 R:75 A:65 D:55 |
| 16 | Tentative | The reported permanent 10–20 px shift is caused by a host app zoom factor other than 1 | Mechanism found by code reading and matches magnitude and permanence, but there is no reproduction and no reporter's zoom level; the caveat is stated in the intake and must be stated in the PR | S:40 R:80 A:25 D:45 |
| 17 | Confident | Part 2 is reproduced in the shell e2e lane on the unfixed tree before any fix lands; if it does not reproduce, the D7 code change is dropped and the PR says so | Discussed — "must be reproduced at apply before it is fixed"; the no-repro branch is agent inference, cheap to revisit | S:70 R:85 A:65 D:60 |
| 18 | Certain | D8 — guest content zoom (`web:zoom` buckets) is unchanged; whether guest content should follow host zoom is a follow-up question only | Discussed — decided | S:90 R:90 A:85 D:90 |
| 19 | Certain | D9 — a shell e2e sets a non-zero host zoom level and asserts guest bounds equal the placeholder rect times the zoom factor within 1 px, zoomed in, zoomed out, and after returning to Actual Size; shell before/after recording | Discussed — decided | S:90 R:90 A:85 D:85 |
| 20 | Confident | Decision logic (loading pairing, CSS-px-to-DIP conversion) is extracted as electron-free pure functions with `node:test` coverage, run the way CI runs them because no `just` recipe covers desktop unit tests | Agent inference from the repo pattern (`nextLoadFailed`, `watchesHostLoad`, `web-views.ts`); adding a recipe is not part of this change | S:50 R:90 A:75 D:70 |
| 21 | Certain | Change type is `fix`; one change and one PR cover both parts under the theme "the web tile's page stays aligned with its slot" | Discussed — the user asked for the second report to be folded into the same change | S:90 R:85 A:90 D:90 |
| 22 | Confident | Memory to hydrate: `run-kit/ui/lenses-and-layout` (progress line paragraph and the tty Design Decision's Rejected entry) and `run-kit/desktop-shell` (relay table, bounds contract, Testing paragraph) | Verified by grep — these are the only memory files describing the progress line, the loading relay, and the bounds contract; hydrate may find further passages | S:70 R:90 A:80 D:70 |

22 assumptions (13 certain, 8 confident, 1 tentative, 0 unresolved).
