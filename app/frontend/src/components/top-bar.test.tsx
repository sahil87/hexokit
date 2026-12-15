import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { render, screen, cleanup, fireEvent, act, waitFor, within } from "@testing-library/react";
import { CopyLinkButton, TopBar } from "./top-bar";
import { STAGE_COLUMN_GAP_PX, STAGE_PADDING_PX } from "@/components/shell/shell";
import { TopBarOverflowMenu } from "./top-bar-overflow-menu";
import { TIP_OPEN_DELAY_MS } from "@/components/tip";
import { ChromeProvider } from "@/contexts/chrome-context";
import { InstanceNameValueProvider } from "@/contexts/instance-name-context";
import { InstanceAccentValueProvider } from "@/contexts/instance-accent-context";
import { HostMetricsProvider, MetricsProvider, StandaloneSessionContextProvider } from "@/contexts/session-context";
import { ThemeProvider } from "@/contexts/theme-context";
import { ShellHostsProvider } from "@/components/desktop-shell/shell-hosts-context";
import { ShellTitlebarStrip } from "@/components/desktop-shell/titlebar-strip";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import { ToastProvider } from "@/components/toast";
import { FocusedTerminalProvider } from "@/contexts/focused-terminal-context";
import * as clipboard from "@/lib/clipboard";
import { narrowTailscaleSignal } from "@/lib/tailscale-signal";
import type { ProjectSession, WindowInfo } from "@/types";
import type { Layout, SurfaceKind } from "@/lib/surface-layout";
import { buildGuiActions, type GuiPaletteInput } from "@/lib/palette/gui";
import { stubMatchMedia } from "@/test-utils/match-media";
import { TestSettingsDialogProvider } from "@/test-utils/settings-dialog";
import { getQuakeMachineState, setQuakeMachineState } from "@/lib/quake-terminal";

// TopBar is rendered without a RouterProvider here, so stub the two router
// hooks it (and its sub-components: BoardSwitcher, HistoryNav)
// consume — `useNavigate` and `useRouter().history.back()/.forward()` (the
// 260714-uco1 history arrows). Mirrors the sidebar tests' router-mock pattern.
const mockNavigate = vi.fn();
const mockHistoryBack = vi.fn();
const mockHistoryForward = vi.fn();
vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => mockNavigate,
  useRouter: () => ({ history: { back: mockHistoryBack, forward: mockHistoryForward } }),
}));

// The New split button has its own suite (new-split-button.test.tsx) and needs
// the palette/session/router providers; here a stub records WHERE the bar
// places it and in which form.
vi.mock("@/components/new-split-button", () => ({
  NewSplitButton: ({ mode, iconOnly }: { mode: string; iconOnly?: boolean }) => (
    <div data-testid="new-split" data-mode={mode} data-icon-only={String(Boolean(iconOnly))} />
  ),
}));

vi.mock("@/api/client", async () => {
  const actual = await vi.importActual<typeof import("@/api/client")>("@/api/client");
  return {
    ...actual,
    splitWindow: vi.fn().mockResolvedValue({ ok: true, pane_id: "%1" }),
    closePane: vi.fn().mockResolvedValue({ ok: true }),
    renameWindow: vi.fn().mockResolvedValue({ ok: true }),
  };
});

// Drive the Open-in-App entry deterministically: mock the fetch-once hook so
// each test seeds the sshHost/registry context directly (no real fetch). The
// default is the empty context — the common deployment where the entry hides.
const mockOpenCtx: { sshHost: string; hostApps: { id: string; label: string; kind?: string }[] } = {
  sshHost: "",
  hostApps: [],
};
vi.mock("@/hooks/use-open-targets", () => ({
  useOpenTargets: () => ({ sshHost: mockOpenCtx.sshHost, hostApps: mockOpenCtx.hostApps }),
}));


const nowSeconds = Math.floor(Date.now() / 1000);

const fabWindow: WindowInfo = {
  index: 0,
  windowId: "@0",
  name: "main",
  worktreePath: "~/code/run-kit",
  activity: "active",
  isActiveWindow: true,
  paneCommand: "claude",
  activityTimestamp: nowSeconds - 5,
  agentState: "active",
  fabChange: "260313-txna-rich-sidebar-window-status",
  fabStage: "apply",
};

const nonFabIdleWindow: WindowInfo = {
  index: 0,
  windowId: "@1",
  name: "dev",
  worktreePath: "~/code/ao-server",
  activity: "idle",
  isActiveWindow: true,
  paneCommand: "zsh",
  activityTimestamp: nowSeconds - 120,
};

const sessions: ProjectSession[] = [
  {
    name: "run-kit",
    windows: [fabWindow],
  },
  {
    name: "ao-server",
    windows: [nonFabIdleWindow],
  },
];

function renderTopBar(overrides: Partial<React.ComponentProps<typeof TopBar>> = {}) {
  return render(
    <ToastProvider>
      <FocusedTerminalProvider>
      <ThemeProvider>
        {/* SettingsDialogProvider: the top-bar Settings gear (260812-d1at)
            consumes useSettingsDialog(); the dialog itself is not mounted
            here. */}
        <TestSettingsDialogProvider>
          <ChromeProvider>
          <TopBar
            sessions={sessions}
            currentSession={sessions[0]}
            currentWindow={fabWindow}
            sessionName="run-kit"
            windowName="main"
            sidebarOpen={false}
            server="runkit"
            onNavigate={vi.fn()}
            onToggleSidebar={vi.fn()}
            {...overrides}
          />
        </ChromeProvider>
        </TestSettingsDialogProvider>
      </ThemeProvider>
      </FocusedTerminalProvider>
    </ToastProvider>,
  );
}

// The crumb collapse-threshold probe (data-testid="crumb-collapse-probe")
// duplicates the server/session crumb text off-screen (aria-hidden + inert,
// the right-cell probe pattern) — text queries for the VISIBLE crumbs must
// filter it out.
function getVisibleCrumbText(text: string): HTMLElement {
  const matches = screen
    .getAllByText(text)
    .filter((el) => !el.closest('[data-testid="crumb-collapse-probe"]'));
  expect(matches).toHaveLength(1);
  return matches[0];
}

describe("TopBar", () => {
  beforeEach(() => {
    // ThemeProvider needs matchMedia. Query-sensitive on the coarse pointer:
    // everything matches (dark scheme, reduced motion — keeps sweeps skipped)
    // EXCEPT the coarse-pointer queries (both `(pointer: coarse)` and
    // `(any-pointer: coarse)` false), or every Tip suppresses itself
    // (fine-pointer is the test default; tip.test.tsx covers coarse).
    stubMatchMedia((query) => !query.includes("pointer: coarse"));
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("shows the server name as the centered `Workspace:` heading on the Workspace (no window), not 'Dashboard' or a left leaf crumb", () => {
    // server mode, no window \u2192 move-don't-copy: the server name is the CENTERED
    // heading leaf, NOT a left `aria-current` crumb (260704-pr0p).
    renderTopBar({ mode: "server", sessionName: "", windowName: "", currentSession: null, currentWindow: null, server: "runkit" });
    // The literal "Dashboard" label is gone in every mode.
    expect(screen.queryByText("Dashboard")).not.toBeInTheDocument();
    // The server name renders as the centered `Workspace: <server>` heading
    // (display-only \u2014 no rename). Its accessible name carries the type prefix.
    const heading = screen.getByLabelText("Workspace runkit");
    expect(heading).toBeInTheDocument();
    // It is NOT inside the left breadcrumb nav (the left nav ends at the parent).
    const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
    expect(nav).not.toContainElement(heading);
    // And it is not a link and not an aria-current leaf.
    expect(heading.tagName).not.toBe("A");
    expect(heading).not.toHaveAttribute("aria-current");
    // No session/window breadcrumbs.
    expect(screen.queryByLabelText("Switch session")).not.toBeInTheDocument();
  });

  it("shows the server crumb as a link to /$server plus the session crumb on a terminal route (breadcrumb ends at session)", () => {
    renderTopBar();
    // Server crumb is a link back to the Workspace.
    const serverLink = getVisibleCrumbText("runkit").closest("a")!;
    expect(serverLink).toHaveAttribute("href", "/runkit");
    // Session crumb present; no "Dashboard".
    expect(getVisibleCrumbText("run-kit")).toBeInTheDocument();
    expect(screen.queryByText("Dashboard")).not.toBeInTheDocument();
    // The breadcrumb ends at the session — the window name is NOT a trailing
    // breadcrumb crumb anymore (260703-5ilm moved it to the centered heading).
    // It lives in the heading button, not the Breadcrumb nav.
    const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
    expect(nav.textContent).not.toContain("main");
  });

  it("renders the window name once, in the centered editable heading (not duplicated in the breadcrumb)", () => {
    renderTopBar();
    expect(getVisibleCrumbText("run-kit")).toBeInTheDocument();
    // The window name renders as the centered heading — a click-to-rename button.
    const heading = screen.getByRole("button", { name: "Rename tab main" });
    expect(heading).toHaveTextContent("main");
    // Appears exactly once (no breadcrumb + center duplication).
    expect(screen.getAllByText("main")).toHaveLength(1);
  });

  it("the center heading is never hidden by the quake machine — visible with the drawer open", () => {
    renderTopBar();
    act(() => setQuakeMachineState("open"));

    // The launcher collapses to its glyph + chord while the drawer is open;
    // the heading's anchor box keeps its `flex` (no `hidden`) at every width.
    const heading = screen.getByRole("button", { name: "Rename tab main" });
    expect(heading).toBeInTheDocument();
    const anchor = heading.closest('[class*="sm:min-w-"]');
    expect(anchor).not.toBeNull();
    expect(anchor!.className).toContain("flex");
    expect(anchor!.className).not.toContain("hidden");

    act(() => setQuakeMachineState("rest"));
  });

  describe("universal center heading (260704-pr0p)", () => {
    it("renders a static contiguous `Tab:` prefix sibling OUTSIDE the rename button on terminal routes", () => {
      renderTopBar();
      const heading = screen.getByRole("button", { name: "Rename tab main" });
      // The prefix is a static `Tab:` in every lens (260714-uco1 — the
      // lens-following `Terminal:`/`Web:`/`Chat:` prefix was retired; the lens
      // is shown by the switcher's `View:` menu rows, not the heading).
      // 260813-kvk7 removed the hierarchy ▾ that used to split the prefix DOM
      // between the word and its colon (`Window ▾:`), so the prefix is now ONE
      // contiguous swept run with the colon hugging the word.
      const prefix = screen.getByText("Tab:", { exact: true });
      expect(prefix).toBeInTheDocument();
      // No caret element sits between the prefix word and its colon (or
      // anywhere else in the heading).
      expect(screen.queryByLabelText("Switch hierarchy")).not.toBeInTheDocument();
      // …but the prefix is NOT inside the rename button (clicking it must not
      // start an edit — the button binds only to the name).
      expect(heading).not.toContainElement(prefix);
    });

    it("renders `Board: <name>` display heading + a ▾ board switcher in board mode", () => {
      renderTopBar({
        mode: "board",
        currentWindow: null,
        windowName: "",
        boardName: "ops-wall",
        paneCount: 2,
        serverCount: 1,
        boards: [{ name: "ops-wall" }, { name: "review" }],
      });
      // Display-only heading (no rename button); its accessible name carries the
      // `Board` type prefix.
      expect(screen.getByLabelText("Board ops-wall")).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: /Rename/ })).not.toBeInTheDocument();
      // The ▾ board switcher relocated to the center beside the name.
      expect(screen.getByLabelText("Switch board")).toBeInTheDocument();
      // 260813-kvk7: the prefix is one contiguous `Board:` run — the hierarchy
      // caret that used to split it is gone.
      expect(screen.getByText("Board:", { exact: true })).toBeInTheDocument();
      expect(screen.queryByLabelText("Switch hierarchy")).not.toBeInTheDocument();
    });

    it("shows title case for built-in board headings and switch targets", () => {
      renderTopBar({
        mode: "board",
        currentWindow: null,
        boardName: "OPERATORS",
        boards: [{ name: "conductors" }, { name: "operators" }, { name: "review" }],
      });
      expect(screen.getByLabelText("Board Operators")).toBeInTheDocument();
      fireEvent.click(screen.getByLabelText("Switch board"));
      expect(screen.getAllByRole("menuitem").slice(1).map((item) => item.textContent?.replace("✓", "").trim()))
        .toEqual(["Conductors", "Operators", "review"]);
    });

    it("renders `Workspace: <server>` display heading (no rename) in server mode", () => {
      renderTopBar({ mode: "server", currentWindow: null, windowName: "" });
      expect(screen.getByLabelText("Workspace runkit")).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: /Rename/ })).not.toBeInTheDocument();
      // 260813-kvk7: the prefix is one contiguous `Workspace:` run — the
      // hierarchy caret that used to split it is gone.
      expect(screen.getByText("Workspace:", { exact: true })).toBeInTheDocument();
      expect(screen.queryByLabelText("Switch hierarchy")).not.toBeInTheDocument();
    });

    it("renders the solo `Host` word (no prefix, no name) in host mode", () => {
      renderTopBar({
        mode: "host",
        sessions: [],
        currentSession: null,
        currentWindow: null,
        sessionName: "",
        windowName: "",
        server: "",
      });
      const solo = screen.getByLabelText("Host");
      expect(solo).toBeInTheDocument();
      expect(solo).toHaveTextContent("Host");
      // No `Workspace:` / `Board:` / `Tab:` prefix on the solo word.
      expect(screen.queryByText(/Workspace:|Board:|Tab:/)).not.toBeInTheDocument();
    });
  });

  describe("boot sweep hover — single owner for the whole heading", () => {
    beforeEach(() => {
      vi.useFakeTimers();
      // The sweep must actually RUN here: re-stub matchMedia query-sensitively
      // (the suite default stubs `matches: true` for EVERY query, which makes
      // `prefersReducedMotion()` true and skips the sweep entirely). Dark theme
      // still matches; reduced-motion does not.
      stubMatchMedia((query) => query.includes("prefers-color-scheme"));
    });

    afterEach(() => {
      vi.useRealTimers();
    });

    // `Tab: main` = 7 prefix + 1 space + 4 name cells at 28ms/cell; the
    // mount replay (name-effect null seed) must be flushed before hovering.
    const SWEEP_MS = (7 + 1 + 4 + 2) * 28;
    const INTENT_MS = 140;

    function renderAndSettle() {
      renderTopBar();
      act(() => {
        vi.advanceTimersByTime(SWEEP_MS + 100);
      });
      const button = screen.getByRole("button", { name: "Rename tab main" });
      const wrapper = button.parentElement!;
      const prefixWord = screen.getByText("Tab:", { exact: true });
      // Structure: ONE wrapper span owns both the prefix and the name button —
      // it is the single hover owner for the sweep.
      expect(wrapper).toContainElement(prefixWord);
      return { button, wrapper, prefixWord };
    }

    const cursorIn = (wrapper: HTMLElement) => wrapper.querySelector(".rk-typed-cursor");

    it("keeps one sweep across the heading and resolves when the pointer leaves", () => {
      const { button, wrapper, prefixWord } = renderAndSettle();

      fireEvent.mouseOver(prefixWord, { relatedTarget: document.body });
      act(() => {
        vi.advanceTimersByTime(INTENT_MS + 28 * 2);
      });
      expect(cursorIn(wrapper)).not.toBeNull();

      fireEvent.mouseOut(prefixWord, { relatedTarget: button });
      fireEvent.mouseOver(button, { relatedTarget: prefixWord });
      expect(cursorIn(wrapper)).not.toBeNull();

      act(() => {
        vi.advanceTimersByTime(SWEEP_MS + 100);
      });
      expect(cursorIn(wrapper)).toBeNull();
      expect(wrapper.textContent).toContain("Tab");
      expect(wrapper.textContent).toContain("main");

      fireEvent.mouseOver(button, { relatedTarget: document.body });
      act(() => {
        vi.advanceTimersByTime(INTENT_MS + 28);
      });
      expect(cursorIn(wrapper)).not.toBeNull();
      fireEvent.mouseOut(button, { relatedTarget: document.body });
      expect(cursorIn(wrapper)).toBeNull();
      expect(wrapper.textContent).toContain("main");
    });

  });

  describe("history nav arrows (260714-uco1)", () => {
    beforeEach(() => {
      mockNavigate.mockReset();
      mockHistoryBack.mockReset();
      mockHistoryForward.mockReset();
    });

    it("renders ◀ ▶ browser-history arrows on the terminal route and wires them to router.history", () => {
      renderTopBar();
      const back = screen.getByRole("button", { name: "Go back" });
      const forward = screen.getByRole("button", { name: "Go forward" });
      fireEvent.click(back);
      fireEvent.click(forward);
      expect(mockHistoryBack).toHaveBeenCalledTimes(1);
      expect(mockHistoryForward).toHaveBeenCalledTimes(1);
      // 260813-kvk7: the hierarchy ▾ dropdown (ancestor navigation) is gone —
      // it survives only in the palette's `Go:` entries (lib/palette/nav.ts).
      expect(screen.queryByLabelText("Switch hierarchy")).not.toBeInTheDocument();
      expect(screen.queryByLabelText("Navigate up")).not.toBeInTheDocument();
    });

    it("renders the history arrows on the host (solo) heading too — history is global", () => {
      renderTopBar({
        mode: "host",
        sessions: [],
        currentSession: null,
        currentWindow: null,
        sessionName: "",
        windowName: "",
        server: "",
      });
      expect(screen.getByRole("button", { name: "Go back" })).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Go forward" })).toBeInTheDocument();
      // …and NO hierarchy ▾ anywhere (the component was removed by 260813-kvk7).
      expect(screen.queryByLabelText("Switch hierarchy")).not.toBeInTheDocument();
    });
  });

  it("uses \u203A (U+203A) as the breadcrumb separator (not / or the old chevron)", () => {
    renderTopBar();
    // The new separator appears between crumb levels.
    expect(screen.getAllByText("\u203A").length).toBeGreaterThan(0);
    // No `/` text separator and no old \u276F chevron remain.
    expect(screen.queryByText("/")).not.toBeInTheDocument();
    expect(screen.queryByText("\u276F")).not.toBeInTheDocument();
  });

  it("names each crumb's level via a styled Tip — no native title attributes (260722-73al)", () => {
    renderTopBar();
    const brand = screen.getByLabelText("HexoKit home");
    const serverCrumb = getVisibleCrumbText("runkit").closest("a");
    const windowSwitch = screen.getByLabelText("Switch tab");
    // The session crumb is now a NON-interactive static chip (260813-kvk7) — a
    // session has no navigation of its own, so it carries no Tip and no native
    // title either.
    const sessionChip = getVisibleCrumbText("run-kit");
    // Native `title=` is removed wherever Tip lands (never both, or the OS
    // bubble doubles the styled tip). Tooltip behavior itself is pinned once
    // in tip.test.tsx; here we assert the migration contract per crumb.
    for (const el of [brand, serverCrumb, sessionChip, windowSwitch]) {
      expect(el).not.toHaveAttribute("title");
    }
    // Representative behavior check: keyboard focus opens the styled tier-1
    // tip naming the crumb's level.
    act(() => {
      fireEvent.focus(brand);
    });
    expect(screen.getByRole("tooltip")).toHaveTextContent("Host");
  });

  it("carries the Workspace identity on the centered heading in server mode (no window)", () => {
    // The server-name leaf moved to the center heading (260704-pr0p); its
    // accessible name is the `Workspace <server>` heading rather than a
    // left crumb with a `title` tooltip.
    renderTopBar({ mode: "server", sessionName: "", windowName: "", currentSession: null, currentWindow: null });
    expect(screen.getByLabelText("Workspace runkit")).toBeInTheDocument();
  });

  it("renders the brand as the left-most root crumb linking to / (and no right-side HexoKit anchor)", () => {
    const { container } = renderTopBar();
    const brand = screen.getByLabelText("HexoKit home");
    expect(brand.tagName).toBe("A");
    expect(brand).toHaveAttribute("href", "/");
    // The brand sits inside the nav's FIRST element child \u2014 the `hidden
    // sm:contents` breakpoint wrapper that removes the whole crumb on phones
    // (the sidebar brand row is the home affordance there). `contents` keeps
    // the anchor a flex item of the nav at sm+, so root-crumb position holds.
    const nav = container.querySelector('nav[aria-label="Breadcrumb"]')!;
    expect(nav.firstElementChild).toContainElement(brand);
    expect(nav.firstElementChild!.className).toContain("sm:contents");
    // There is exactly ONE anchor to "/" (the left brand) \u2014 the old right-side
    // HexoKit anchor is gone.
    const homeAnchors = Array.from(container.querySelectorAll('a[href="/"]'));
    expect(homeAnchors).toHaveLength(1);
  });

  it("renders the hamburger as the first left-cluster element, before and OUTSIDE the breadcrumb nav (260720-ap63)", () => {
    // Terminal mode \u2192 hasSidebar true \u2192 the hamburger renders. It is a drawer
    // toggle, not a breadcrumb item: it precedes the nav landmark as a sibling
    // and is never a descendant of it.
    const { container } = renderTopBar();
    const hamburger = screen.getByLabelText("Toggle navigation");
    const nav = container.querySelector('nav[aria-label="Breadcrumb"]')!;
    expect(hamburger.closest('nav[aria-label="Breadcrumb"]')).toBeNull();
    // Same left cluster, hamburger first, nav after it in document order.
    const cluster = nav.parentElement!;
    expect(cluster.firstElementChild).toBe(hamburger);
    expect(
      Boolean(hamburger.compareDocumentPosition(nav) & Node.DOCUMENT_POSITION_FOLLOWING),
    ).toBe(true);
    // The toggle carries the shared FIXED-size token: 28px fine /
    // 40px coarse squares — fixed `w/h`, not the old `min-*` floors that let
    // rendered sizes drift with content.
    expect(hamburger.className).toContain("w-[28px]");
    expect(hamburger.className).toContain("h-[28px]");
    expect(hamburger.className).toContain("coarse:w-[40px]");
    expect(hamburger.className).toContain("coarse:h-[40px]");
    expect(hamburger.className).not.toContain("min-w-[24px]");
  });

  it("renders the history ◀ ▶ arrows in the LEFT cluster, between the hamburger and the breadcrumb nav (260731-oiho)", () => {
    // macOS convention: sidebar toggle → back → forward → brand crumb. The
    // arrows are OUTSIDE the anchored center heading box now.
    const { container } = renderTopBar();
    const hamburger = screen.getByLabelText("Toggle navigation");
    const back = screen.getByRole("button", { name: "Go back" });
    const nav = container.querySelector('nav[aria-label="Breadcrumb"]')!;
    const follows = (a: Element, b: Element) =>
      Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
    // Same left cluster as the hamburger; hamburger → arrows → nav order.
    expect(back.closest("div")).toBe(nav.parentElement);
    expect(follows(hamburger, back)).toBe(true);
    expect(follows(back, nav)).toBe(true);
    // No arrow inside the anchored center heading box (its `sm:min-w-[28ch]`
    // container carries only heading furniture now).
    const anchorBox = container.querySelector(".sm\\:min-w-\\[28ch\\]");
    expect(anchorBox).not.toBeNull();
    expect(anchorBox!.querySelector('[aria-label="Go back"]')).toBeNull();
  });

  describe("sidebar head (full-height sidebar)", () => {
    // The head shows only while `!isMobile && hasSidebar && sidebarOpen`. The
    // file-default matchMedia stub matches the max-width query (everything
    // except the coarse-pointer queries), so it reports MOBILE — these desktop
    // cases re-stub it wide (keeping dark scheme + reduced motion for
    // ThemeProvider and the sweep guards). The width key pins the provider's
    // sidebarWidth so the inset math is exact.
    // Desktop, wide: the `(min-width: …)` query the head's room gate asks is
    // matched too — the bar keeps ≥ HEAD_MIN_BAR_PX beside the head.
    const stubDesktop = () =>
      stubMatchMedia(
        (q) =>
          q.includes("prefers-color-scheme: dark") ||
          q.includes("prefers-reduced-motion") ||
          q.includes("min-width"),
      );
    // Desktop, but the bar would keep less than HEAD_MIN_BAR_PX beside the
    // head (the room gate's min-width query does not match).
    const stubDesktopNarrow = () =>
      stubMatchMedia(
        (q) => q.includes("prefers-color-scheme: dark") || q.includes("prefers-reduced-motion"),
      );
    beforeEach(() => {
      stubDesktop();
      localStorage.setItem("hexokit-sidebar-width", "220");
    });
    afterEach(() => {
      localStorage.removeItem("hexokit-sidebar-width");
    });

    /** The head is the header's direct absolutely-positioned child. */
    function headOf(container: HTMLElement) {
      return container.querySelector("header > div.absolute");
    }

    it("paints the head over the bar's left end: brand link + toggle inside it, each exactly once in the document", () => {
      const { container } = renderTopBar({ sidebarOpen: true });
      expect(screen.getAllByLabelText("HexoKit home")).toHaveLength(1);
      expect(screen.getAllByLabelText("Toggle navigation")).toHaveLength(1);
      const head = headOf(container)!;
      expect(head).not.toBeNull();
      expect(head).toContainElement(screen.getByLabelText("HexoKit home"));
      expect(head).toContainElement(screen.getByLabelText("Toggle navigation"));
      // The left cluster carries neither control while the head shows: the
      // history arrows lead it and the nav holds no brand crumb.
      const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
      const cluster = nav.parentElement!;
      expect(cluster).not.toContainElement(screen.getByLabelText("Toggle navigation"));
      expect(within(nav).queryByLabelText("HexoKit home")).not.toBeInTheDocument();
    });

    it("places the New split in the head beside the toggle (full form) and nowhere else", () => {
      const { container } = renderTopBar({ sidebarOpen: true });
      const split = screen.getByTestId("new-split");
      expect(screen.getAllByTestId("new-split")).toHaveLength(1);
      const head = headOf(container)!;
      expect(head).toContainElement(split);
      expect(split).toHaveAttribute("data-mode", "terminal");
      expect(split).toHaveAttribute("data-icon-only", "false");
      // Order inside the head: brand, split, toggle.
      const kids = Array.from(head.children);
      const at = (el: Element) => kids.findIndex((k) => k.contains(el));
      expect(at(screen.getByLabelText("HexoKit home"))).toBeLessThan(at(split));
      expect(at(split)).toBeLessThan(at(screen.getByLabelText("Toggle navigation")));
    });

    it("folds the head from measured widths: wordmark first, then the icon-only split", () => {
      // jsdom has no layout engine, so stub the two measurements the fold
      // reads: every item is 60px wide and the head's client width is set per
      // case (content = 3×60 + 2 gaps = 196px against client − 24px padding).
      const proto = HTMLElement.prototype;
      const offsetWidth = Object.getOwnPropertyDescriptor(proto, "offsetWidth");
      const clientWidth = Object.getOwnPropertyDescriptor(proto, "clientWidth");
      let headClient = 232;
      Object.defineProperty(proto, "offsetWidth", { configurable: true, get: () => 60 });
      Object.defineProperty(proto, "clientWidth", { configurable: true, get: () => headClient });
      try {
        const fits = renderTopBar({ sidebarOpen: true });
        // 232 − 24 = 208 ≥ 196: R1 — wordmark shown, full split.
        expect(screen.getByText("HexoKit")).toBeInTheDocument();
        expect(screen.getByTestId("new-split")).toHaveAttribute("data-icon-only", "false");
        fits.unmount();

        headClient = 150; // 126 < 196: R1 → R2 → R3 (the stubbed widths never shrink)
        renderTopBar({ sidebarOpen: true });
        expect(screen.queryByText("HexoKit")).not.toBeInTheDocument();
        expect(screen.getByLabelText("HexoKit home")).toBeInTheDocument();
        expect(screen.getByTestId("new-split")).toHaveAttribute("data-icon-only", "true");
      } finally {
        if (offsetWidth) Object.defineProperty(proto, "offsetWidth", offsetWidth);
        else delete (proto as unknown as Record<string, unknown>).offsetWidth;
        if (clientWidth) Object.defineProperty(proto, "clientWidth", clientWidth);
        else delete (proto as unknown as Record<string, unknown>).clientWidth;
      }
    });

    it("shows the Toggle sidebar tooltip with the effective sidebar-toggle chord on both head and cluster mounts", () => {
      const openMount = renderTopBar({ sidebarOpen: true });
      fireEvent.focus(screen.getByLabelText("Toggle navigation"));
      const headTip = screen.getByRole("tooltip");
      expect(headTip).toHaveTextContent("Toggle sidebar");
      expect(headTip).toHaveTextContent("Shift+Ctrl+S");
      openMount.unmount();

      renderTopBar({ sidebarOpen: false });
      fireEvent.focus(screen.getByLabelText("Toggle navigation"));
      const clusterTip = screen.getByRole("tooltip");
      expect(clusterTip).toHaveTextContent("Toggle sidebar");
      expect(clusterTip).toHaveTextContent("Shift+Ctrl+S");
    });

    it("falls back to an icon-only split right after the hamburger when the head is not shown", () => {
      const { container } = renderTopBar({ sidebarOpen: false });
      expect(headOf(container)).toBeNull();
      const split = screen.getByTestId("new-split");
      expect(split).toHaveAttribute("data-icon-only", "true");
      const toggle = screen.getByLabelText("Toggle navigation");
      expect(toggle.nextElementSibling).toBe(split);
    });

    it("falls back to the icon-only split when the bar is too narrow for the head", () => {
      stubDesktopNarrow();
      renderTopBar({ sidebarOpen: true });
      expect(screen.getAllByTestId("new-split")).toHaveLength(1);
      expect(screen.getByTestId("new-split")).toHaveAttribute("data-icon-only", "true");
    });

    it("the Host page carries a plain + Workspace after the brand crumb (no hamburger fallback)", () => {
      const { container } = renderTopBar({ mode: "host", sidebarOpen: false });
      expect(headOf(container)).toBeNull();
      const split = screen.getByTestId("new-split");
      expect(split).toHaveAttribute("data-mode", "host");
      const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
      expect(nav).toContainElement(split);
    });

    it("yields the head when the bar would keep less than HEAD_MIN_BAR_PX beside it: classic bar, no inset", () => {
      stubDesktopNarrow();
      const { container } = renderTopBar({ sidebarOpen: true });
      expect(headOf(container)).toBeNull();
      const header = container.querySelector("header")!;
      expect(header.style.paddingLeft).toBe("");
      // The toggle and the brand are back in the left cluster / the nav.
      const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
      const cluster = nav.parentElement!;
      expect(cluster).toContainElement(screen.getByLabelText("Toggle navigation"));
      expect(within(nav).getByLabelText("HexoKit home")).toBeInTheDocument();
      // The nav floor shrinks by the icon-only split's width so the rigid left
      // cluster still fits its `1fr` track.
      expect(nav.className).toContain("sm:min-w-[96px]");
    });

    it("drops the breadcrumb's 150px floor while the head shows, so the crumb collapse absorbs the squeeze instead of spilling into the heading", () => {
      renderTopBar({ sidebarOpen: true });
      const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
      expect(nav.className).toContain("min-w-0");
      expect(nav.className).not.toContain("sm:min-w-[150px]");
    });

    it("keeps the head's brand link and toggle as real Tab stops (anchor to /, button — no tabIndex removal)", () => {
      renderTopBar({ sidebarOpen: true });
      const brand = screen.getByLabelText("HexoKit home");
      const toggle = screen.getByLabelText("Toggle navigation");
      expect(brand.tagName).toBe("A");
      expect(brand).toHaveAttribute("href", "/");
      expect(toggle.tagName).toBe("BUTTON");
      expect(brand).not.toHaveAttribute("tabindex");
      expect(toggle).not.toHaveAttribute("tabindex");
    });

    it("insets the header grid by the head width + 12 while the head shows (lockstep with the stage constants)", () => {
      const { container } = renderTopBar({ sidebarOpen: true });
      const header = container.querySelector("header")!;
      // 220 (seeded provider width) + stage padding + column gap, + 12 = the
      // `px-3` offset relative to the content column's left edge.
      expect(header.style.paddingLeft).toBe(
        `${220 + STAGE_PADDING_PX + STAGE_COLUMN_GAP_PX + 12}px`,
      );
    });

    it("drops the leading › on the server crumb but keeps the session crumb's own (terminal route)", () => {
      renderTopBar({ sidebarOpen: true });
      const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
      // The nav no longer opens with the brand crumb's trailing separator.
      expect(nav.textContent?.startsWith("›")).toBe(false);
      // Server crumb: first child of its wrapper is the crumb itself, no `›`.
      const serverWrapper = getVisibleCrumbText("runkit").closest("span.hidden")!;
      expect(serverWrapper.firstElementChild!.textContent).not.toBe("›");
      // Session crumb: it follows the server crumb, so its separator stays.
      const sessionWrapper = getVisibleCrumbText("run-kit").closest("span.hidden")!;
      expect(sessionWrapper.firstElementChild!.textContent).toBe("›");
    });

    it("drops the leading › on the session crumb when there is no server crumb (server route)", () => {
      renderTopBar({
        mode: "server",
        sessionName: "run-kit",
        windowName: "",
        currentWindow: null,
        sidebarOpen: true,
      });
      const sessionWrapper = getVisibleCrumbText("run-kit").closest("span.hidden")!;
      expect(sessionWrapper.firstElementChild!.textContent).not.toBe("›");
    });

    it("renders no head with the sidebar closed — hamburger first in the cluster, brand crumb first in the nav, no inline paddingLeft", () => {
      const { container } = renderTopBar({ sidebarOpen: false });
      expect(headOf(container)).toBeNull();
      expect(container.querySelector("header")!.style.paddingLeft).toBe("");
      const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
      expect(nav.parentElement!.firstElementChild).toBe(screen.getByLabelText("Toggle navigation"));
      expect(nav.firstElementChild).toContainElement(screen.getByLabelText("HexoKit home"));
    });

    it("renders no head on the Host page even with the sidebar preference open", () => {
      const { container } = renderTopBar({
        mode: "host",
        sessions: [],
        currentSession: null,
        currentWindow: null,
        sessionName: "",
        windowName: "",
        server: "",
        sidebarOpen: true,
      });
      expect(headOf(container)).toBeNull();
      expect(screen.queryByLabelText("Toggle navigation")).not.toBeInTheDocument();
      expect(container.querySelector("header")!.style.paddingLeft).toBe("");
      // The brand stays in the breadcrumb nav (the bar is exactly today's).
      expect(
        screen.getByLabelText("HexoKit home").closest('nav[aria-label="Breadcrumb"]'),
      ).not.toBeNull();
    });

    it("renders no head on a mobile viewport even with the sidebar open (the drawer keeps the cluster hamburger)", () => {
      stubMatchMedia(
        (q) =>
          q.includes("max-width") ||
          q.includes("prefers-color-scheme: dark") ||
          q.includes("prefers-reduced-motion"),
      );
      const { container } = renderTopBar({ sidebarOpen: true });
      expect(headOf(container)).toBeNull();
      expect(container.querySelector("header")!.style.paddingLeft).toBe("");
      const nav = screen.getByRole("navigation", { name: "Breadcrumb" });
      expect(nav.parentElement!.firstElementChild).toBe(screen.getByLabelText("Toggle navigation"));
    });
  });

  it("fixed-width is MENU-ONLY (260731-oiho): no in-bar/probe toggle, always a menu checkbox row in terminal mode", () => {
    renderTopBar();
    // The in-bar toggle renders NOWHERE — not the bar, not the measurement
    // probe (menuOnly excludes it from both, the n2n4 mechanism).
    expect(screen.queryByLabelText("Toggle fixed terminal width")).not.toBeInTheDocument();
    // Its checkbox row is ALWAYS in the chevron menu.
    act(() => fireEvent.click(screen.getByLabelText("More controls")));
    const menu = screen.getByRole("menu", { name: "More controls" });
    expect(within(menu).getByRole("menuitemcheckbox", { name: /Fixed width/ })).toBeInTheDocument();
  });

  it("does NOT render the fixed-width row outside terminal mode (server/board/host)", () => {
    // 260704-9o7k: fixed-width is terminal-only; the 900px wrapper + palette
    // action live in AppShell and are untouched.
    const noFixedWidthAnywhere = () => {
      expect(screen.queryByLabelText("Toggle fixed terminal width")).not.toBeInTheDocument();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).queryByRole("menuitemcheckbox", { name: /Fixed width/ })).not.toBeInTheDocument();
    };
    renderTopBar({ mode: "server", currentWindow: null, windowName: "" });
    noFixedWidthAnywhere();
    cleanup();
    renderTopBar({ mode: "board", currentWindow: null, boardName: "b", paneCount: 1, serverCount: 1, boards: [{ name: "b" }] });
    noFixedWidthAnywhere();
    cleanup();
    renderTopBar({ mode: "host", sessions: [], currentSession: null, currentWindow: null, sessionName: "", windowName: "", server: "" });
    noFixedWidthAnywhere();
  });

  it("keeps the L3 pyramid order (Refresh → Gear → chevron on mobile so Gear survives at 375px) with the bell still gone from the bar", () => {
    renderTopBar();
    const cluster = screen.getByTestId("top-bar-right");
    const refresh = screen.getByLabelText("Refresh page");
    const gear = screen.getByLabelText("Open settings");
    const chevron = screen.getByLabelText("More controls");
    // DOCUMENT_POSITION_FOLLOWING (4) means the arg comes AFTER the node.
    const follows = (a: Element, b: Element) =>
      Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
    expect(follows(refresh, gear)).toBe(true);
    expect(follows(gear, chevron)).toBe(true);
    // The chevron is the deepest-last element of the trailing exempt block.
    expect(cluster.lastElementChild!.contains(chevron)).toBe(true);
    // The gear is the standard chip idiom (rk-glint + fixed-size border token).
    expect(gear.className).toContain("rk-glint");
    expect(gear.className).toContain("w-[28px]");
    expect(gear.className).toContain("coarse:w-[40px]");
    // Theme/Help render NOWHERE in the bar or probe (menuOnly rows) — and the
    // bell is gone entirely. (The menu itself mounts only when open.)
    expect(screen.queryByLabelText(/Notifications/)).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/theme/i)).not.toBeInTheDocument();
    expect(screen.queryByText("HexoKit docs")).not.toBeInTheDocument();
    expect(cluster.querySelector('[role="status"]')).toBeNull();
  });

  it("renders the hamburger toggle on terminal/server/board but NOT on the host", () => {
    renderTopBar();
    expect(screen.getByLabelText("Toggle navigation")).toBeInTheDocument();
    cleanup();
    // Host has no sidebar, so no hamburger.
    renderTopBar({ mode: "host", sessions: [], currentSession: null, currentWindow: null, sessionName: "", windowName: "", server: "" });
    expect(screen.queryByLabelText("Toggle navigation")).not.toBeInTheDocument();
  });

  it("renders NO connection dot in ANY of the four modes (260724-6j1v: the dot moved to the sidebar footer)", () => {
    // Terminal.
    const { container } = renderTopBar();
    expect(container.querySelector('[role="status"]')).toBeNull();
    cleanup();
    // Server (Workspace).
    renderTopBar({ mode: "server", currentWindow: null, windowName: "" });
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    cleanup();
    // Board.
    renderTopBar({ mode: "board", currentWindow: null, boardName: "b", paneCount: 1, serverCount: 1, boards: [{ name: "b" }] });
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    cleanup();
    // Host — loses its indicator entirely (`/` has no sidebar; intake assumption).
    renderTopBar({ mode: "host", sessions: [], currentSession: null, currentWindow: null, sessionName: "", windowName: "", server: "" });
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });

  describe("host mode (Server List home)", () => {
    /** Host passes tolerant-empty session/server props (board-mode shape). */
    function renderHost() {
      return renderTopBar({
        mode: "host",
        sessions: [],
        currentSession: null,
        currentWindow: null,
        sessionName: "",
        windowName: "",
        server: "",
      });
    }

    it("renders the brand link and the surviving L3 always-block (Refresh), without erroring on empty props", () => {
      renderHost();
      // Brand root crumb links home.
      expect(screen.getByLabelText("HexoKit home")).toHaveAttribute("href", "/");
      // Refresh is the surviving L3 always-block control; theme + help moved to
      // the sidebar footer (260724-6j1v) and never render in the bar.
      expect(screen.getByLabelText("Refresh page")).toBeInTheDocument();
      expect(screen.queryByLabelText(/theme/i)).not.toBeInTheDocument();
      expect(screen.queryByText("HexoKit docs")).not.toBeInTheDocument();
      // The fixed-width BUTTON is terminal-only now (260704-9o7k).
      expect(screen.queryByLabelText("Toggle fixed terminal width")).not.toBeInTheDocument();
    });

    it("renders no hamburger, no terminal-font control, no split/close/fixed-width buttons, and no dot (260724-6j1v)", () => {
      renderHost();
      expect(screen.queryByLabelText("Toggle navigation")).not.toBeInTheDocument();
      // The dot moved to the sidebar footer; the Host page has no sidebar.
      expect(screen.queryByRole("status")).not.toBeInTheDocument();
      expect(screen.queryByLabelText("Terminal font size")).not.toBeInTheDocument();
      expect(screen.queryByLabelText("Split vertically")).not.toBeInTheDocument();
      expect(screen.queryByLabelText("Split horizontally")).not.toBeInTheDocument();
      expect(screen.queryByLabelText("Close pane")).not.toBeInTheDocument();
      expect(screen.queryByLabelText("Toggle fixed terminal width")).not.toBeInTheDocument();
    });
  });

  describe("terminal-font — MENU-ONLY stepper row (260731-oiho)", () => {
    // The terminal-font control is `menuOnly` (260731-oiho) and its in-bar Aa
    // popover form was deleted outright (260814-6b0j — reset lives in the
    // settings dialog and the palette's Increase/Decrease/Reset actions). The
    // chevron menu's stepper row (TerminalFontMenuRow) is the top-bar surface.
    const FONT_KEY = "hexokit-terminal-font-size";

    afterEach(() => {
      localStorage.clear();
    });

    /** Open the chevron menu — the stepper row always renders there. */
    function openMenu() {
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      return screen.getByRole("menu", { name: "More controls" });
    }

    it("renders no in-bar Aa trigger anywhere (bar or probe); the stepper row is in the menu", () => {
      localStorage.setItem(FONT_KEY, "13");
      renderTopBar();
      // The Aa BUTTON renders nowhere — menuOnly excludes bar + probe.
      expect(screen.queryByRole("button", { name: "Terminal font size" })).not.toBeInTheDocument();
      const menu = openMenu();
      expect(within(menu).getByLabelText("Decrease terminal font")).toBeInTheDocument();
      expect(within(menu).getByLabelText("Increase terminal font")).toBeInTheDocument();
      expect(within(menu).getByLabelText("Terminal font size 13 pixels")).toHaveTextContent("13px");
    });

    it("steps and persists on increase / decrease — without closing the menu (plain buttons, no menuitem role)", () => {
      localStorage.setItem(FONT_KEY, "13");
      renderTopBar();
      const menu = openMenu();
      act(() => fireEvent.click(within(menu).getByLabelText("Increase terminal font")));
      expect(within(menu).getByLabelText("Terminal font size 14 pixels")).toBeInTheDocument();
      expect(localStorage.getItem(FONT_KEY)).toBe("14");
      act(() => fireEvent.click(within(menu).getByLabelText("Decrease terminal font")));
      expect(within(menu).getByLabelText("Terminal font size 13 pixels")).toBeInTheDocument();
      expect(localStorage.getItem(FONT_KEY)).toBe("13");
      // The menu stayed open across repeated steps (role-keyed close skips the
      // stepper's plain buttons).
      expect(screen.getByRole("menu", { name: "More controls" })).toBeInTheDocument();
    });

    it("disables the decrease button at the min bound (8)", () => {
      localStorage.setItem(FONT_KEY, "8");
      renderTopBar();
      const menu = openMenu();
      expect(within(menu).getByLabelText("Decrease terminal font")).toBeDisabled();
      expect(within(menu).getByLabelText("Increase terminal font")).not.toBeDisabled();
    });

    it("disables the increase button at the max bound (24)", () => {
      localStorage.setItem(FONT_KEY, "24");
      renderTopBar();
      const menu = openMenu();
      expect(within(menu).getByLabelText("Increase terminal font")).toBeDisabled();
      expect(within(menu).getByLabelText("Decrease terminal font")).not.toBeDisabled();
    });

    it("is shown in terminal mode (a terminal surface to size)", () => {
      renderTopBar({ mode: "terminal" });
      const menu = openMenu();
      expect(within(menu).getByLabelText("Increase terminal font")).toBeInTheDocument();
    });

    it("is shown in board mode (board panes are terminals)", () => {
      renderTopBar({ mode: "board", boardName: "b", paneCount: 1, serverCount: 1, boards: [{ name: "b" }] });
      const menu = openMenu();
      expect(within(menu).getByLabelText("Increase terminal font")).toBeInTheDocument();
    });

    it("is hidden in server mode (dashboard has no terminal)", () => {
      renderTopBar({ mode: "server", currentWindow: null });
      const menu = openMenu();
      expect(within(menu).queryByLabelText("Increase terminal font")).not.toBeInTheDocument();
    });
  });

  it("renders hamburger icon (not logo img) as navigation toggle", () => {
    renderTopBar();
    const toggleBtn = screen.getByLabelText("Toggle navigation");
    expect(toggleBtn).toBeInTheDocument();
    // Should contain an SVG, not an img
    expect(toggleBtn.querySelector("svg")).toBeTruthy();
    expect(toggleBtn.querySelector("img")).toBeNull();
  });

  it("fills the sidebar-slot pictogram when the sidebar is open", () => {
    // The nav toggle is a Notion-style panel pictogram: a rounded-rect outline
    // plus a left-column "slot" rect whose fill-opacity tracks sidebarOpen.
    // The slot is the only rect carrying an explicit fill — the outer panel
    // inherits the svg's fill="none".
    const slotFillOpacity = () =>
      screen
        .getByLabelText("Toggle navigation")
        .querySelector("svg rect[fill='currentColor']")!
        .getAttribute("fill-opacity");

    renderTopBar({ sidebarOpen: true });
    expect(slotFillOpacity()).toBe("0.5");

    cleanup();

    renderTopBar({ sidebarOpen: false });
    expect(slotFillOpacity()).toBe("0");
  });

  it("renders 'HexoKit' branding text", () => {
    renderTopBar();
    expect(screen.getByText("HexoKit")).toBeInTheDocument();
  });

  it("does not render Line 2 elements", () => {
    renderTopBar();
    expect(screen.queryByTestId("line2-status")).not.toBeInTheDocument();
    expect(screen.queryByText("+ Session")).not.toBeInTheDocument();
    expect(screen.queryByText("Rename")).not.toBeInTheDocument();
    expect(screen.queryByText("Kill")).not.toBeInTheDocument();
  });

  it("renders the session crumb as a static boxed chip — no caret, no menu (260813-kvk7)", () => {
    renderTopBar();

    // The session BreadcrumbDropdown (switcher + "+ New group") is gone:
    // session switching lives in the sidebar rows and the palette, creation in
    // the palette / sidebar server-header `+`. The crumb is a static chip.
    // The chip is the box around the truncating name span (CRUMB_BOX_CLASS).
    const chip = getVisibleCrumbText("run-kit").parentElement!;
    // Boxed chip styling (CRUMB_BOX_CLASS), matching the sibling crumbs' box —
    // including the shared control min-height that keeps every crumb on the
    // buttons' horizontal axis (28px fine / 40px coarse, same as the sidebar
    // toggle and history arrows sharing this row).
    expect(chip).toHaveClass("rounded", "border", "border-border", "min-h-[28px]");
    expect(chip.className).toContain("coarse:min-h-[40px]");
    // Non-interactive: a plain span — not a button, not a link, no ▾ caret.
    expect(chip.tagName).toBe("SPAN");
    expect(chip.closest("button, a")).toBeNull();
    expect(chip).not.toHaveTextContent("▾");
    expect(screen.queryByLabelText("Switch session")).not.toBeInTheDocument();
    // Clicking it opens nothing.
    fireEvent.click(chip);
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("the window switcher carries no create footer (creation lives in the New split button)", () => {
    renderTopBar();
    fireEvent.click(screen.getByLabelText("Switch tab"));
    expect(screen.queryByText("+ New Tab")).not.toBeInTheDocument();
    expect(screen.queryByText("+ New Agent")).not.toBeInTheDocument();
  });

  it("close-pane is MENU-ONLY (260731-oiho): no in-bar ✕, a Close pane menu row when a window is selected", () => {
    renderTopBar();
    // The ✕ BUTTON renders nowhere (menuOnly excludes bar + probe) — it was a
    // destructive control one slot from Refresh (misclick trap).
    expect(screen.queryByLabelText("Close pane")).not.toBeInTheDocument();
    act(() => fireEvent.click(screen.getByLabelText("More controls")));
    const menu = screen.getByRole("menu", { name: "More controls" });
    expect(within(menu).getByRole("menuitem", { name: "Close pane" })).toBeInTheDocument();
  });

  it("does not render the Close pane row on dashboard (no window)", () => {
    renderTopBar({ currentWindow: null, windowName: "" });
    act(() => fireEvent.click(screen.getByLabelText("More controls")));
    const menu = screen.getByRole("menu", { name: "More controls" });
    expect(within(menu).queryByRole("menuitem", { name: "Close pane" })).not.toBeInTheDocument();
  });

  it("calls closePane API when the Close pane menu row is clicked", async () => {
    const { closePane } = await import("@/api/client");
    renderTopBar();
    act(() => fireEvent.click(screen.getByLabelText("More controls")));
    const menu = screen.getByRole("menu", { name: "More controls" });
    await act(async () => {
      fireEvent.click(within(menu).getByRole("menuitem", { name: "Close pane" }));
    });
    expect(closePane).toHaveBeenCalledWith("runkit", "@0");
  });

  describe("board-mode ✕ = consequence-gated Kill (co9z)", () => {
    /** Board mode passes tolerant-empty session props plus the focused-tile
     *  split/kill target (`focusedPane`) the top bar keys on, and `onRequestKill`
     *  (co9z) which routes the ✕ to BoardPage's confirm dialog. */
    function renderBoard(overrides: Partial<React.ComponentProps<typeof TopBar>> = {}) {
      return renderTopBar({
        mode: "board",
        sessions: [],
        currentSession: null,
        currentWindow: null,
        sessionName: "",
        windowName: "",
        server: "",
        boardName: "b",
        paneCount: 1,
        serverCount: 1,
        boards: [{ name: "b" }],
        focusedPane: { server: "runkit", windowId: "@7", cwd: "~/code/x" },
        onRequestKill: vi.fn(),
        ...overrides,
      });
    }

    /** Open the chevron menu — the Kill/Close rows live there (menuOnly). */
    function openMenu() {
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      return screen.getByRole("menu", { name: "More controls" });
    }

    it("the menu row reads 'Kill' and calls onRequestKill (NOT closePane) — the board Kill is consequence-gated", async () => {
      const { closePane } = await import("@/api/client");
      vi.mocked(closePane).mockClear();
      const onRequestKill = vi.fn();
      renderBoard({ onRequestKill });
      // menuOnly (260731-oiho): no in-bar ✕ at all; and the row reads "Kill"
      // (verb discipline) — no old "Close pane"/"Unpin pane from board".
      expect(screen.queryByLabelText("Kill")).not.toBeInTheDocument();
      const menu = openMenu();
      expect(within(menu).queryByRole("menuitem", { name: "Close pane" })).not.toBeInTheDocument();
      expect(within(menu).queryByRole("menuitem", { name: "Unpin pane from board" })).not.toBeInTheDocument();
      const kill = within(menu).getByRole("menuitem", { name: "Kill" });
      await act(async () => {
        fireEvent.click(kill);
      });
      // Routes to the confirm dialog opener, does NOT fire an immediate close-pane.
      expect(onRequestKill).toHaveBeenCalledTimes(1);
      expect(closePane).not.toHaveBeenCalled();
    });

    it("disables the Kill row when there is no focused tile (empty board)", async () => {
      const onRequestKill = vi.fn();
      renderBoard({ focusedPane: null, paneCount: 0, onRequestKill });
      const menu = openMenu();
      const kill = within(menu).getByRole("menuitem", { name: "Kill" });
      expect(kill).toBeDisabled();
      await act(async () => {
        fireEvent.click(kill);
      });
      expect(onRequestKill).not.toHaveBeenCalled();
    });

    it("renders the merged split control on board mode, wired to the focused tile", async () => {
      const { splitWindow } = await import("@/api/client");
      renderBoard();
      // ONE merged control (260731-oiho): primary = split horizontal; the ▾
      // opens the direction menu carrying the vertical action.
      const hsplit = screen.getByLabelText("Split horizontally");
      expect(hsplit).toBeInTheDocument();
      expect(screen.queryByLabelText("Split vertically")).not.toBeInTheDocument();
      await act(async () => {
        fireEvent.click(hsplit);
      });
      expect(splitWindow).toHaveBeenCalledWith("runkit", "@7", true, "~/code/x");
      // ▾ → Split vertical fires the vertical split on the same target.
      // (Attribute query: jsdom keeps the control in the aria-hidden probe.)
      act(() => fireEvent.click(screen.getByLabelText("Split… (choose direction)")));
      const dirMenu = document.querySelector<HTMLElement>('[role="menu"][aria-label="Split direction"]');
      await act(async () => {
        fireEvent.click(within(dirMenu!).getByText("Split vertical"));
      });
      expect(splitWindow).toHaveBeenCalledWith("runkit", "@7", false, "~/code/x");
    });

    it("renders no split control on an empty board (no focused tile)", () => {
      renderBoard({ focusedPane: null, paneCount: 0 });
      expect(screen.queryByLabelText("Split horizontally")).not.toBeInTheDocument();
      expect(screen.queryByLabelText("Split… (choose direction)")).not.toBeInTheDocument();
    });

    it("does NOT render the fixed-width row on board mode (terminal-only)", () => {
      renderBoard();
      expect(screen.queryByLabelText("Toggle fixed terminal width")).not.toBeInTheDocument();
      const menu = openMenu();
      expect(within(menu).queryByRole("menuitemcheckbox", { name: /Fixed width/ })).not.toBeInTheDocument();
    });

    it("terminal-mode Close pane row still calls closePane with the current window", async () => {
      const { closePane } = await import("@/api/client");
      renderTopBar(); // terminal mode default
      const menu = openMenu();
      await act(async () => {
        fireEvent.click(within(menu).getByRole("menuitem", { name: "Close pane" }));
      });
      expect(closePane).toHaveBeenCalledWith("runkit", "@0");
    });
  });

  describe("RefreshButton", () => {
    // jsdom's window.location.reload is a non-configurable own property, so
    // vi.spyOn(window.location, "reload") throws "Cannot redefine property".
    // Instead replace window.location wholesale with a plain object exposing a
    // mock reload. The original location is restored in afterEach.
    let originalLocation: Location;
    let reloadMock: ReturnType<typeof vi.fn>;
    let fetchMock: ReturnType<typeof vi.fn>;

    beforeEach(() => {
      originalLocation = window.location;
      reloadMock = vi.fn();
      Object.defineProperty(window, "location", {
        configurable: true,
        writable: true,
        value: { ...originalLocation, reload: reloadMock },
      });
      // forceReload's cache-busting fetch; jsdom has no fetch, so stub it.
      // (Safe alongside the suite's matchMedia stub: that one is re-stubbed in
      // the outer beforeEach on every test, so unstubAllGlobals below cannot
      // strand a later test without it.)
      fetchMock = vi.fn(() => Promise.resolve());
      vi.stubGlobal("fetch", fetchMock);
    });

    afterEach(() => {
      vi.unstubAllGlobals();
      Object.defineProperty(window, "location", {
        configurable: true,
        writable: true,
        value: originalLocation,
      });
    });

    it("renders the refresh button when a window is selected", () => {
      renderTopBar();
      expect(screen.getByLabelText("Refresh page")).toBeInTheDocument();
    });

    it("still renders the refresh button on the Workspace (no window) — it moved to the always block (260704-9o7k)", () => {
      renderTopBar({ mode: "server", currentWindow: null, windowName: "" });
      expect(screen.getByLabelText("Refresh page")).toBeInTheDocument();
    });

    it("has no disabled state and no spinner (synchronous, non-destructive action)", () => {
      renderTopBar();
      const btn = screen.getByLabelText("Refresh page");
      expect(btn).not.toBeDisabled();
      // No LogoSpinner (its viewBox is the tell used by the Split/Close tests).
      expect(btn.querySelector("svg[viewBox='7 10 50 44']")).toBeFalsy();
    });

    // The stub also sees unrelated app fetches (e.g. ThemeProvider's
    // /api/settings on mount), so assertions filter to forceReload's
    // signature call — second arg { cache: "reload" } — not total counts.
    const forceCalls = () =>
      fetchMock.mock.calls.filter((c) => c[1]?.cache === "reload");

    it("calls window.location.reload() when clicked (no cache-busting fetch)", () => {
      renderTopBar();
      fireEvent.click(screen.getByLabelText("Refresh page"));
      expect(reloadMock).toHaveBeenCalledTimes(1);
      expect(forceCalls()).toHaveLength(0);
    });

    it("Shift+click force-reloads: cache-busting fetch settles, then reload", async () => {
      renderTopBar();
      fireEvent.click(screen.getByLabelText("Refresh page"), { shiftKey: true });
      expect(forceCalls()).toHaveLength(1);
      // The reload rides the fetch promise's .finally — not yet fired…
      expect(reloadMock).not.toHaveBeenCalled();
      await act(async () => {});
      expect(reloadMock).toHaveBeenCalledTimes(1);
    });

    it("Shift+click still reloads when the cache-busting fetch rejects", async () => {
      fetchMock.mockReturnValueOnce(Promise.reject(new Error("offline")));
      renderTopBar();
      fireEvent.click(screen.getByLabelText("Refresh page"), { shiftKey: true });
      await act(async () => {});
      expect(reloadMock).toHaveBeenCalledTimes(1);
    });

    it("Shift+click still reloads when the fetch hangs (timeout wins the race)", async () => {
      // A stalled socket: the fetch promise never resolves nor rejects. The
      // reload must still fire — via forceReload's timeout branch — exactly
      // once, honoring the "never blocked by a failing network" contract.
      vi.useFakeTimers();
      try {
        fetchMock.mockReturnValueOnce(new Promise(() => {})); // never settles
        renderTopBar();
        fireEvent.click(screen.getByLabelText("Refresh page"), {
          shiftKey: true,
        });
        expect(reloadMock).not.toHaveBeenCalled();
        await act(async () => {
          await vi.advanceTimersByTimeAsync(3000);
        });
        expect(reloadMock).toHaveBeenCalledTimes(1);
      } finally {
        vi.useRealTimers();
      }
    });
  });

  describe("merged SplitControl (260731-oiho; terminal menuOnly 260813-w1lf)", () => {
    /** The direction menu by attribute — jsdom keeps the control inside the
     *  aria-hidden probe, which `getByRole` excludes. */
    const splitDirectionMenu = () =>
      document.querySelector<HTMLElement>('[role="menu"][aria-label="Split direction"]');

    /** The SplitControl's IN-BAR form survives on board mode only — terminal
     *  demoted the `split` entry to `menuOnly` (260813-w1lf: pane verbs moved
     *  to the tty tile header's pane segment). The behavior tests below render
     *  the board surface; the terminal-side contract is the first test. */
    function renderBoardSplit(overrides: Partial<React.ComponentProps<typeof TopBar>> = {}) {
      return renderTopBar({
        mode: "board",
        sessions: [],
        currentSession: null,
        currentWindow: null,
        sessionName: "",
        windowName: "",
        server: "",
        boardName: "b",
        paneCount: 1,
        serverCount: 1,
        boards: [{ name: "b" }],
        focusedPane: { server: "runkit", windowId: "@7", cwd: "~/code/x" },
        ...overrides,
      });
    }

    it("terminal mode renders NO in-bar split control (menuOnly); the chevron menu carries both direction rows (260813-w1lf)", () => {
      renderTopBar();
      // Not in the bar, and not in the hidden measurement probe either — a
      // menuOnly entry contributes zero width to the fit budget.
      expect(screen.queryByLabelText("Split horizontally")).not.toBeInTheDocument();
      expect(screen.queryByLabelText("Split… (choose direction)")).not.toBeInTheDocument();
      expect(document.querySelector('[data-icon="split-horizontal"]')).toBeNull();
      // The menu rows always render (mobile path + muscle-memory fallback).
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).getByRole("menuitem", { name: "Split horizontal" })).toBeInTheDocument();
      expect(within(menu).getByRole("menuitem", { name: "Split vertical" })).toBeInTheDocument();
    });

    it("renders ONE split control on board mode: primary = horizontal, ▾ = direction menu", () => {
      renderBoardSplit();
      // Primary segment + ▾ segment; no second per-direction button.
      expect(screen.getByLabelText("Split horizontally")).toBeInTheDocument();
      expect(screen.getByLabelText("Split… (choose direction)")).toBeInTheDocument();
      expect(screen.queryByLabelText("Split vertically")).not.toBeInTheDocument();
      // The ▾ carries menu-trigger a11y and opens the direction menu with BOTH
      // actions (the complete option set, split-button convention).
      const chevron = screen.getByLabelText("Split… (choose direction)");
      expect(chevron).toHaveAttribute("aria-haspopup", "menu");
      expect(chevron).toHaveAttribute("aria-expanded", "false");
      act(() => fireEvent.click(chevron));
      expect(chevron).toHaveAttribute("aria-expanded", "true");
      // jsdom renders the control only in the aria-hidden measurement probe
      // (zero widths → nothing in-bar), which role queries exclude — locate
      // the direction menu by attribute instead.
      const menu = splitDirectionMenu();
      expect(menu).not.toBeNull();
      // Horizontal first (the default), then vertical (260806-2x2h).
      // querySelectorAll — jsdom keeps the control in the aria-hidden probe,
      // which role queries exclude (the existing direction-menu test pattern).
      const rows = Array.from(menu!.querySelectorAll('[role="menuitem"]'));
      expect(rows).toHaveLength(2);
      expect(rows[0]).toHaveTextContent("Split horizontal");
      expect(rows[1]).toHaveTextContent("Split vertical");
    });

    it("does not render the split control on dashboard (no window)", () => {
      renderTopBar({ currentWindow: null, windowName: "" });
      expect(screen.queryByLabelText("Split horizontally")).not.toBeInTheDocument();
      expect(screen.queryByLabelText("Split… (choose direction)")).not.toBeInTheDocument();
    });

    it("primary click fires a HORIZONTAL split with the focused tile's coordinates (board)", async () => {
      const { splitWindow } = await import("@/api/client");
      renderBoardSplit();
      await act(async () => {
        fireEvent.click(screen.getByLabelText("Split horizontally"));
      });
      expect(splitWindow).toHaveBeenCalledWith("runkit", "@7", true, "~/code/x");
    });

    it("▾ → Split vertical fires a VERTICAL split and closes the direction menu (board)", async () => {
      const { splitWindow } = await import("@/api/client");
      renderBoardSplit();
      act(() => fireEvent.click(screen.getByLabelText("Split… (choose direction)")));
      await act(async () => {
        fireEvent.click(within(splitDirectionMenu()!).getByText("Split vertical"));
      });
      expect(splitWindow).toHaveBeenCalledWith("runkit", "@7", false, "~/code/x");
      expect(splitDirectionMenu()).toBeNull();
    });

    it("Escape closes the direction menu and refocuses the ▾ (board)", () => {
      renderBoardSplit();
      const chevron = screen.getByLabelText("Split… (choose direction)");
      act(() => fireEvent.click(chevron));
      expect(splitDirectionMenu()).not.toBeNull();
      act(() => fireEvent.keyDown(document, { key: "Escape" }));
      expect(splitDirectionMenu()).toBeNull();
      expect(chevron).toHaveFocus();
    });

    it("the chevron menu carries BOTH split actions as one-action rows", () => {
      renderTopBar();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).getByRole("menuitem", { name: "Split vertical" })).toBeInTheDocument();
      expect(within(menu).getByRole("menuitem", { name: "Split horizontal" })).toBeInTheDocument();
    });

    describe("keycaps (260811-0f3d)", () => {
      afterEach(() => {
        localStorage.clear();
      });

      it("the primary segment's tip carries the registry-resolved split-horizontal keycap (board)", () => {
        vi.useFakeTimers();
        try {
          renderBoardSplit();
          const primary = screen.getByLabelText("Split horizontally");
          act(() => {
            fireEvent.mouseEnter(primary);
            vi.advanceTimersByTime(TIP_OPEN_DELAY_MS);
          });
          // jsdom's platform is "other", so the chord renders in the Ctrl
          // spelling.
          const tooltip = screen.getByRole("tooltip");
          expect(tooltip).toHaveTextContent("Split horizontally");
          expect(tooltip!.querySelector("kbd")).toHaveTextContent("Shift+Ctrl+\\");
        } finally {
          vi.useRealTimers();
        }
      });

      it("direction-menu rows carry right-aligned keycaps with their per-direction chords (board)", () => {
        renderBoardSplit();
        act(() => fireEvent.click(screen.getByLabelText("Split… (choose direction)")));
        const rows = Array.from(splitDirectionMenu()!.querySelectorAll('[role="menuitem"]'));
        for (const [row, chord] of [[rows[0], "Shift+Ctrl+\\"], [rows[1], "Shift+Ctrl+-"]] as const) {
          const kbd = row.querySelector("kbd");
          expect(kbd).toHaveTextContent(chord);
          expect(kbd!.className).toContain("ml-auto");
          // Visual education only — the chord stays out of the accessible name.
          expect(kbd).toHaveAttribute("aria-hidden", "true");
        }
      });

      it("omits a row's keycap when its binding is disabled — a dead chord would lie (board)", () => {
        localStorage.setItem("hexokit-keybindings", JSON.stringify({ "split-vertical": null }));
        renderBoardSplit();
        act(() => fireEvent.click(screen.getByLabelText("Split… (choose direction)")));
        const rows = Array.from(splitDirectionMenu()!.querySelectorAll('[role="menuitem"]'));
        expect(rows[0].querySelector("kbd")).toHaveTextContent("Shift+Ctrl+\\");
        expect(rows[1].querySelector("kbd")).toBeNull();
      });

      it("the overflow menu's split rows carry the same keycap treatment", () => {
        renderTopBar();
        act(() => fireEvent.click(screen.getByLabelText("More controls")));
        const menu = screen.getByRole("menu", { name: "More controls" });
        const hRow = within(menu).getByRole("menuitem", { name: "Split horizontal" });
        const vRow = within(menu).getByRole("menuitem", { name: "Split vertical" });
        expect(hRow.querySelector("kbd")).toHaveTextContent("Shift+Ctrl+\\");
        expect(vRow.querySelector("kbd")).toHaveTextContent("Shift+Ctrl+-");
        // Rows with no matching registry binding stay keycap-free.
        const closeRow = within(menu).getByRole("menuitem", { name: "Close pane" });
        expect(closeRow.querySelector("kbd")).toBeNull();
      });
    });

    it("shows spinner and disables the primary segment while pending (board)", async () => {
      const { splitWindow } = await import("@/api/client");
      let resolveAction!: () => void;
      vi.mocked(splitWindow).mockImplementation(() => new Promise((r) => { resolveAction = () => r({ ok: true, pane_id: "%1" }); }));

      renderBoardSplit();
      const btn = screen.getByLabelText("Split horizontally");
      await act(async () => {
        fireEvent.click(btn);
        await Promise.resolve();
      });

      // Both segments disable and the primary shows the spinner.
      expect(btn).toBeDisabled();
      expect(screen.getByLabelText("Split… (choose direction)")).toBeDisabled();
      expect(btn.querySelector("svg[viewBox='7 10 50 44']")).toBeTruthy();

      // Resolve the action
      await act(async () => {
        resolveAction();
      });
      expect(btn).not.toBeDisabled();
      expect(btn.querySelector("svg[viewBox='7 10 50 44']")).toBeFalsy();
    });
  });

  // (The old "in-bar close-pane spinner while pending" test retired with the
  // ✕'s menuOnly demotion — the in-bar form is deleted now (260814-6b0j): the
  // menu row unmounts on the role-keyed close, so its per-instance pending
  // state is not observable across a reopen. The pending discipline is covered
  // by the SplitControl pending test above — the same useOptimisticAction
  // pattern.)

  describe("Open-in-App entry (260722-6d0f)", () => {
    afterEach(() => {
      mockOpenCtx.sshHost = "";
      mockOpenCtx.hostApps = [];
      localStorage.clear();
    });

    // jsdom overflows every candidate into the chevron menu (zero widths), so
    // the entry's rendered form here is its OpenMenuRows representation — the
    // deterministic assertion surface, same as the overflow describe below.
    it("renders Open: rows when host targets are available (terminal mode)", () => {
      mockOpenCtx.hostApps = [{ id: "vscode", label: "VS Code", kind: "editor" }];
      renderTopBar();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      // jsdom's hostname is localhost → local view → host section only, no
      // "(on host)" suffix (single-kind list).
      expect(within(menu).getByRole("menuitem", { name: "Open: VS Code" })).toBeInTheDocument();
    });

    it("renders nothing with zero targets (empty registry, no sshHost — the default deployment)", () => {
      renderTopBar();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).queryByRole("menuitem", { name: /^Open:/ })).not.toBeInTheDocument();
      // Nor an in-bar/probe split-button.
      expect(screen.queryByTitle("Open in app")).not.toBeInTheDocument();
    });

    it("is local-gated: sshHost alone yields no targets on a localhost client", () => {
      // Deeplinks are remote-only; jsdom's localhost hostname means the
      // deeplink section stays hidden even with sshHost configured.
      mockOpenCtx.sshHost = "devbox";
      renderTopBar();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).queryByRole("menuitem", { name: /^Open:/ })).not.toBeInTheDocument();
    });

    it("does not render on the board route (terminal-only v1)", () => {
      mockOpenCtx.hostApps = [{ id: "vscode", label: "VS Code" }];
      renderTopBar({ mode: "board", currentWindow: null, boardName: "b", paneCount: 1, serverCount: 1, boards: [{ name: "b" }] });
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).queryByRole("menuitem", { name: /^Open:/ })).not.toBeInTheDocument();
    });
  });

  describe("overflow chevron + menu (260715-h1ck)", () => {
    // jsdom reports zero element widths, so the fit math overflows EVERYTHING
    // into the menu — convenient for asserting menu contents deterministically.
    it("renders the always-visible chevron in all four page modes", () => {
      renderTopBar();
      expect(screen.getByLabelText("More controls")).toBeInTheDocument();
      cleanup();
      renderTopBar({ mode: "server", currentWindow: null, windowName: "" });
      expect(screen.getByLabelText("More controls")).toBeInTheDocument();
      cleanup();
      renderTopBar({ mode: "board", currentWindow: null, boardName: "b", paneCount: 1, serverCount: 1, boards: [{ name: "b" }] });
      expect(screen.getByLabelText("More controls")).toBeInTheDocument();
      cleanup();
      renderTopBar({ mode: "host", sessions: [], currentSession: null, currentWindow: null, sessionName: "", windowName: "", server: "" });
      expect(screen.getByLabelText("More controls")).toBeInTheDocument();
    });

    it("places the chevron as the right-most element of the cluster (no dot after it, 260724-6j1v)", () => {
      renderTopBar();
      const cluster = screen.getByTestId("top-bar-right");
      const chevron = screen.getByLabelText("More controls");
      // The trailing exempt block is the cluster's last child and holds ONLY
      // the chevron — the connection dot moved to the sidebar footer.
      expect(cluster.lastElementChild!.contains(chevron)).toBe(true);
      expect(cluster.querySelector('[role="status"]')).toBeNull();
    });

    it("carries menu-button a11y (aria-haspopup / aria-expanded) and toggles expanded on open", () => {
      renderTopBar();
      const chevron = screen.getByLabelText("More controls");
      expect(chevron).toHaveAttribute("aria-haspopup", "true");
      expect(chevron).toHaveAttribute("aria-expanded", "false");
      act(() => fireEvent.click(chevron));
      expect(chevron).toHaveAttribute("aria-expanded", "true");
      expect(screen.getByRole("menu", { name: "More controls" })).toBeInTheDocument();
    });

    it("opens a menu listing overflowed controls plus the always-present version row", () => {
      renderTopBar();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      // Everything overflows in jsdom → the terminal-tier rows are present.
      // The merged split entry emits horizontal FIRST (the default,
      // 260806-2x2h), then vertical.
      const hRow = within(menu).getByText("Split horizontal");
      const vRow = within(menu).getByText("Split vertical");
      expect(
        Boolean(hRow.compareDocumentPosition(vRow) & Node.DOCUMENT_POSITION_FOLLOWING),
      ).toBe(true);
      expect(within(menu).getByRole("menuitemcheckbox", { name: /Fixed width/ })).toBeInTheDocument();
      expect(within(menu).getByText("Refresh page")).toBeInTheDocument();
      // The App section's relocated chrome rows (260812-d1at): Settings (the
      // gear's overflow fallback — everything overflows in jsdom), Help (the
      // docs link + topics disclosure), Keyboard shortcuts. Notifications stay GONE (folded into the settings
      // dialog, 260724-6j1v); Theme… is gone too — theme switching lives in
      // the settings dialog's inline picker and the palette (260819-qkow).
      expect(within(menu).getByRole("menuitem", { name: "Settings" })).toBeInTheDocument();
      expect(within(menu).getByRole("menuitem", { name: "Help" })).toBeInTheDocument();
      expect(within(menu).getByRole("menuitem", { name: /Keyboard shortcuts/ })).toBeInTheDocument();
      expect(within(menu).queryByRole("menuitem", { name: /Theme…/ })).not.toBeInTheDocument();
      expect(within(menu).queryByText("Enable notifications")).not.toBeInTheDocument();
      // The fixed version row is always present (last).
      expect(within(menu).getByText("HexoKit")).toBeInTheDocument();
    });

    it("groups menu rows under View / Window / App uppercase section labels (260731-oiho)", () => {
      renderTopBar();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      // The three section labels render (aria-hidden decoration — uppercase via
      // CSS, so the text content is the plain word).
      const viewLabel = within(menu).getByText("View", { exact: true });
      const windowLabel = within(menu).getByText("Tab", { exact: true });
      const appLabel = within(menu).getByText("App", { exact: true });
      expect(viewLabel).toHaveAttribute("aria-hidden", "true");
      // Membership + fixed section order: a known View row (Fixed width) sits
      // between the View and Tab labels; a Tab row (Split vertical)
      // between Tab and App; the App section carries Refresh + the relocated
      // chrome rows (260812-d1at: Settings · Help · Keyboard) + the version
      // row.
      const follows = (a: Element, b: Element) =>
        Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
      const fixedWidthRow = within(menu).getByRole("menuitemcheckbox", { name: /Fixed width/ });
      const splitRow = within(menu).getByRole("menuitem", { name: "Split vertical" });
      const refreshRow = within(menu).getByRole("menuitem", { name: "Refresh page" });
      const settingsRow = within(menu).getByRole("menuitem", { name: "Settings" });
      const helpRow = within(menu).getByRole("menuitem", { name: "Help" });
      const keyboardRow = within(menu).getByRole("menuitem", { name: /Keyboard shortcuts/ });
      expect(follows(viewLabel, fixedWidthRow)).toBe(true);
      expect(follows(fixedWidthRow, windowLabel)).toBe(true);
      expect(follows(windowLabel, splitRow)).toBe(true);
      expect(follows(splitRow, appLabel)).toBe(true);
      expect(follows(appLabel, refreshRow)).toBe(true);
      expect(follows(refreshRow, settingsRow)).toBe(true);
      expect(follows(settingsRow, helpRow)).toBe(true);
      expect(follows(helpRow, keyboardRow)).toBe(true);
      // The fixed version row rides the App section's tail.
      expect(follows(keyboardRow, within(menu).getByText("HexoKit"))).toBe(true);
    });

    it("renders NO section labels when the menu holds only the version row", () => {
      // Direct render with zero rows — the server/host wide-width shape (in
      // jsdom the full TopBar always overflows at least Refresh, so the
      // version-row-only state is only reachable component-level).
      render(
        <ToastProvider>
          <FocusedTerminalProvider>
          <ThemeProvider>
            <ChromeProvider>
              <TopBarOverflowMenu rows={[]} updateOverflowed={false} />
            </ChromeProvider>
          </ThemeProvider>
          </FocusedTerminalProvider>
        </ToastProvider>,
      );
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).getByText("HexoKit")).toBeInTheDocument();
      expect(within(menu).queryByText("View", { exact: true })).not.toBeInTheDocument();
      expect(within(menu).queryByText("Tab", { exact: true })).not.toBeInTheDocument();
      expect(within(menu).queryByText("App", { exact: true })).not.toBeInTheDocument();
    });

    it("closes on Escape and returns focus to the chevron", () => {
      renderTopBar();
      const chevron = screen.getByLabelText("More controls");
      act(() => fireEvent.click(chevron));
      expect(screen.getByRole("menu", { name: "More controls" })).toBeInTheDocument();
      act(() => fireEvent.keyDown(document, { key: "Escape" }));
      expect(screen.queryByRole("menu", { name: "More controls" })).not.toBeInTheDocument();
      expect(chevron).toHaveFocus();
    });

    it("runs a menu action (fixed-width toggle) from the menu", () => {
      // The theme row left the menu (260724-6j1v) — the fixed-width checkbox
      // row is the representative stateful menu action now.
      renderTopBar();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      const row = within(menu).getByRole("menuitemcheckbox", { name: /Fixed width/ });
      expect(row).toHaveAttribute("aria-checked", "false");
      act(() => fireEvent.click(row));
      // The checkbox toggle closes the menu (role-keyed close); reopen to
      // observe the flipped state.
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu2 = screen.getByRole("menu", { name: "More controls" });
      expect(
        within(menu2).getByRole("menuitemcheckbox", { name: /Fixed width/ }),
      ).toHaveAttribute("aria-checked", "true");
    });

    it("Refresh page row reloads the page", () => {
      const originalLocation = window.location;
      const reloadMock = vi.fn();
      Object.defineProperty(window, "location", {
        configurable: true,
        writable: true,
        value: { ...originalLocation, reload: reloadMock },
      });
      try {
        renderTopBar();
        act(() => fireEvent.click(screen.getByLabelText("More controls")));
        const menu = screen.getByRole("menu", { name: "More controls" });
        act(() => fireEvent.click(within(menu).getByText("Refresh page")));
        expect(reloadMock).toHaveBeenCalledTimes(1);
      } finally {
        Object.defineProperty(window, "location", {
          configurable: true,
          writable: true,
          value: originalLocation,
        });
      }
    });

    it("renders no `View:` lens rows and no `view-toggle` anywhere; the VIEW section still carries Fixed width + Terminal font (260812-0c6o)", () => {
      // The view-switcher registry entry is retired: lens switching is the
      // palette's job (plus the top-bar surface-toggle group). No `view-toggle`
      // testid exists anywhere in the DOM (bar, menu, or probe).
      renderTopBar();
      expect(screen.queryByTestId("view-toggle")).not.toBeInTheDocument();
      expect(screen.queryAllByRole("group", { name: "Window view" })).toHaveLength(0);
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).queryByRole("menuitemradio", { name: /^View:/ })).not.toBeInTheDocument();
      // The VIEW section survives via the sticky device-preference rows.
      const viewLabel = within(menu).getByText("View", { exact: true });
      const fixedWidthRow = within(menu).getByRole("menuitemcheckbox", { name: /Fixed width/ });
      const terminalFontRow = within(menu).getByRole("group", { name: /Terminal font/ });
      expect(
        Boolean(viewLabel.compareDocumentPosition(fixedWidthRow) & Node.DOCUMENT_POSITION_FOLLOWING),
      ).toBe(true);
      expect(
        Boolean(viewLabel.compareDocumentPosition(terminalFontRow) & Node.DOCUMENT_POSITION_FOLLOWING),
      ).toBe(true);
    });
  });

  describe("overflow menu version row (260715-h1ck)", () => {
    it("shows plain `HexoKit` when the daemon version is unknown (no vundefined)", () => {
      renderTopBar(); // no SessionProvider → daemonVersion null
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      const versionRow = within(menu).getByText("HexoKit");
      expect(versionRow).toBeInTheDocument();
      expect(within(menu).queryByText(/vundefined/)).not.toBeInTheDocument();
    });
  });

  describe("menu-row leading icons (260801-3q1z)", () => {
    /** Open the chevron menu and return its panel. */
    function openMenu() {
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      return screen.getByRole("menu", { name: "More controls" });
    }

    it("every terminal-mode menu row leads with its data-icon glyph, and row accessible names are unchanged", () => {
      renderTopBar();
      const menu = openMenu();
      // Role+name queries double as the aria-hidden proof: the glyphs must not
      // enter the rows' accessible names.
      expect(
        within(menu)
          .getByRole("menuitem", { name: "Split vertical" })
          .querySelector('[data-icon="split-vertical"]'),
      ).not.toBeNull();
      expect(
        within(menu)
          .getByRole("menuitem", { name: "Split horizontal" })
          .querySelector('[data-icon="split-horizontal"]'),
      ).not.toBeNull();
      expect(
        within(menu)
          .getByRole("menuitem", { name: "Close pane" })
          .querySelector('[data-icon="close-pane"]'),
      ).not.toBeNull();
      expect(
        within(menu)
          .getByRole("menuitem", { name: "Refresh page" })
          .querySelector('[data-icon="refresh"]'),
      ).not.toBeNull();
      expect(
        within(menu)
          .getByRole("menuitemcheckbox", { name: /Fixed width/ })
          .querySelector('[data-icon="fixed-width"]'),
      ).not.toBeNull();
      // The terminal-font glyph is the "Aa" TEXT span (assumption #6), not an SVG.
      const fontGlyph = within(menu)
        .getByRole("group", { name: "Terminal font size" })
        .querySelector('[data-icon="terminal-font"]');
      expect(fontGlyph).not.toBeNull();
      expect(fontGlyph!.tagName).toBe("SPAN");
      expect(fontGlyph).toHaveTextContent("Aa");
      expect(fontGlyph).toHaveAttribute("aria-hidden", "true");
    });

    it("SplitControl popover rows lead with direction glyphs; the primary segment shares the split-horizontal definition", () => {
      // Board mode — the SplitControl's only surviving in-bar surface
      // (terminal demoted the split entry to menuOnly in 260813-w1lf).
      renderTopBar({
        mode: "board",
        sessions: [],
        currentSession: null,
        currentWindow: null,
        sessionName: "",
        windowName: "",
        server: "",
        boardName: "b",
        paneCount: 1,
        serverCount: 1,
        boards: [{ name: "b" }],
        focusedPane: { server: "runkit", windowId: "@7", cwd: "~/code/x" },
      });
      // In-bar primary segment renders the SAME shared glyph (one definition).
      expect(
        screen.getByLabelText("Split horizontally").querySelector('[data-icon="split-horizontal"]'),
      ).not.toBeNull();
      act(() => fireEvent.click(screen.getByLabelText("Split… (choose direction)")));
      const dirMenu = document.querySelector<HTMLElement>(
        '[role="menu"][aria-label="Split direction"]',
      );
      expect(dirMenu).not.toBeNull();
      // Text queries: jsdom keeps the control in the aria-hidden probe, which
      // role queries exclude (the existing direction-menu test pattern).
      const vRow = within(dirMenu!).getByText("Split vertical");
      const hRow = within(dirMenu!).getByText("Split horizontal");
      expect(vRow.querySelector('[data-icon="split-vertical"]')).not.toBeNull();
      expect(hRow.querySelector('[data-icon="split-horizontal"]')).not.toBeNull();
    });

    it("in-bar Refresh renders the shared refresh glyph (probe copy carries data-icon)", () => {
      renderTopBar();
      const cluster = screen.getByTestId("top-bar-right");
      const probe = cluster.querySelector('[aria-hidden="true"][inert]');
      expect(probe).not.toBeNull();
      expect(probe!.querySelector('[data-icon="refresh"]')).not.toBeNull();
      // menuOnly entries are excluded from the probe (zero fit-budget width) —
      // terminal mode's split chip joined that set in 260813-w1lf.
      expect(probe!.querySelector('[data-icon="split-horizontal"]')).toBeNull();
    });

    it("Fixed width row keeps a STATIC identity glyph across toggle states — the trailing ✓ is the sole state marker (R5)", () => {
      // ChromeContext persists fixedWidth to localStorage; an earlier menu-action
      // test leaves it ON. Clear so this test starts from the known OFF default.
      window.localStorage.clear();
      renderTopBar();
      const menu = openMenu();
      const row = within(menu).getByRole("menuitemcheckbox", { name: /Fixed width/ });
      expect(row).toHaveAttribute("aria-checked", "false");
      const offMarkup = row.querySelector('[data-icon="fixed-width"]')!.innerHTML;
      expect(within(row).queryByText("✓")).not.toBeInTheDocument();
      // Toggle ON (the checkbox click closes the menu; reopen to observe).
      act(() => fireEvent.click(row));
      const menu2 = openMenu();
      const row2 = within(menu2).getByRole("menuitemcheckbox", { name: /Fixed width/ });
      expect(row2).toHaveAttribute("aria-checked", "true");
      // Leading glyph identical in both states (static identity, never flips)…
      expect(row2.querySelector('[data-icon="fixed-width"]')!.innerHTML).toBe(offMarkup);
      // …while the state moved to the trailing ✓.
      expect(within(row2).getByText("✓")).toBeInTheDocument();
    });

    it("board rows: Autofit panes leads with the UNFILLED identity glyph even when autofit is ON; Kill leads with the close glyph", () => {
      renderTopBar({
        mode: "board",
        sessions: [],
        currentSession: null,
        currentWindow: null,
        sessionName: "",
        windowName: "",
        server: "",
        boardName: "b",
        paneCount: 1,
        serverCount: 1,
        boards: [{ name: "b" }],
        focusedPane: { server: "runkit", windowId: "@7", cwd: "~/code/x" },
        onRequestKill: vi.fn(),
        autofit: true,
        onToggleAutofit: vi.fn(),
      });
      const menu = openMenu();
      const autofitRow = within(menu).getByRole("menuitemcheckbox", { name: /Autofit panes/ });
      const glyph = autofitRow.querySelector('[data-icon="autofit"]');
      expect(glyph).not.toBeNull();
      // Static identity: the menu glyph never shows the in-bar filled-panes
      // ON variant — state is the trailing ✓ alone.
      expect(glyph!.querySelector('rect[fill="currentColor"]')).toBeNull();
      expect(within(autofitRow).getByText("✓")).toBeInTheDocument();
      expect(
        within(menu).getByRole("menuitem", { name: "Kill" }).querySelector('[data-icon="close-pane"]'),
      ).not.toBeNull();
    });
  });

  describe("safe-area top padding gated on isShell() (260805-9hn1)", () => {
    // isShell() is driven through its REAL seam — window.runkitShell injection/
    // deletion (the shell.test.ts pattern) — not vi.mock, so the structural
    // narrowing in @/lib/shell is exercised too.
    afterEach(() => {
      delete window.runkitShell;
    });

    it("keeps pt-[env(safe-area-inset-top)] on the header in browsers/PWA (bridge absent)", () => {
      renderTopBar();
      expect(screen.getByRole("banner").className).toContain("pt-[env(safe-area-inset-top)]");
    });

    it("drops pt-[env(safe-area-inset-top)] inside the desktop shell (the titlebar strip already reserves the band)", () => {
      window.runkitShell = { version: "1.2.3", platform: "darwin" };
      renderTopBar();
      expect(screen.getByRole("banner").className).not.toContain("pt-[env(safe-area-inset-top)]");
    });
  });

  describe("surface-toggle group (the retired right rail's toggles, relocated)", () => {
    const toggles = (overrides: Partial<{
      available: SurfaceKind[];
      open: SurfaceKind[];
      onToggle: (surface: SurfaceKind) => void;
      canAdd: boolean;
      away: (surface: SurfaceKind) => boolean;
      popped: (surface: SurfaceKind) => boolean;
    }> = {}) => ({
      mode: "toggle" as const,
      available: overrides.available ?? ["tty", "web", "code"],
      open: overrides.open ?? ["tty"],
      onToggle: overrides.onToggle ?? vi.fn(),
      canAdd: overrides.canAdd ?? true,
      ...(overrides.away ? { away: overrides.away } : {}),
      ...(overrides.popped ? { popped: overrides.popped } : {}),
    });

    it("renders no toggle group anywhere when surfaceToggles is absent (board/host/unregistered)", () => {
      renderTopBar();
      expect(screen.queryByTestId("surface-toggles")).toBeNull();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).queryByRole("menuitemcheckbox", { name: /tile/ })).toBeNull();
    });

    it("renders the group only on the terminal mode with a current window", () => {
      // Server mode (no window): no group.
      renderTopBar({ mode: "server", currentWindow: null, windowName: "", surfaceToggles: toggles() });
      expect(screen.queryByTestId("surface-toggles")).toBeNull();
      cleanup();
      // Board mode: no group even with slot data present.
      renderTopBar({ mode: "board", currentWindow: null, boardName: "b", paneCount: 1, serverCount: 1, boards: [{ name: "b" }], surfaceToggles: toggles() });
      expect(screen.queryByTestId("surface-toggles")).toBeNull();
      cleanup();
      // Terminal mode WITHOUT a current window: no group.
      renderTopBar({ currentWindow: null, surfaceToggles: toggles() });
      expect(screen.queryByTestId("surface-toggles")).toBeNull();
    });

    it("overflows into a Tiles menu section with one checkbox row per shown surface (checked = open tile, leading glyph)", () => {
      // Everything overflows in jsdom, so the group's menuRender rows are the
      // observable surface here; e2e covers the in-bar form.
      renderTopBar({ surfaceToggles: toggles({ open: ["tty", "code"] }) });
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      // The Tiles section leads the menu (first section label).
      expect(within(menu).getByText("Tiles", { exact: true })).toBeInTheDocument();
      const tty = within(menu).getByRole("menuitemcheckbox", { name: "Terminal tile" });
      const web = within(menu).getByRole("menuitemcheckbox", { name: "Web tile" });
      const code = within(menu).getByRole("menuitemcheckbox", { name: "Code tile" });
      expect(tty.getAttribute("aria-checked")).toBe("true");
      expect(code.getAttribute("aria-checked")).toBe("true");
      expect(web.getAttribute("aria-checked")).toBe("false");
      // Leading glyphs from the shared SURFACE_GLYPH map.
      expect(tty.textContent).toContain(">_");
      expect(web.textContent).toContain("://");
      expect(code.textContent).toContain("{}");
      // The section sits ahead of the View section.
      const viewLabel = within(menu).getByText("View", { exact: true });
      expect(
        Boolean(within(menu).getByText("Tiles", { exact: true }).compareDocumentPosition(viewLabel) & Node.DOCUMENT_POSITION_FOLLOWING),
      ).toBe(true);
    });

    it("clicking a row routes the surface through the shared toggle callback (add or close)", () => {
      const onToggle = vi.fn();
      renderTopBar({ surfaceToggles: toggles({ available: ["tty", "web"], open: ["tty"], onToggle }) });
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      fireEvent.click(within(menu).getByRole("menuitemcheckbox", { name: "Web tile" }));
      expect(onToggle).toHaveBeenCalledWith("web");
    });

    it("the disable follows the floor-derived canAdd, not the open-tile count", () => {
      const onToggle = vi.fn();
      // canAdd false with a single open tile: the floor, not a count, gates.
      renderTopBar({ surfaceToggles: toggles({ open: ["tty"], canAdd: false, onToggle }) });
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      const web = within(menu).getByRole("menuitemcheckbox", { name: "Web tile" });
      expect(web).toHaveProperty("disabled", true);
      // A lit row stays enabled (closing is always allowed).
      expect(within(menu).getByRole("menuitemcheckbox", { name: "Terminal tile" })).toHaveProperty("disabled", false);
      // A disabled row never fires the toggle.
      fireEvent.click(web);
      expect(onToggle).not.toHaveBeenCalled();
      cleanup();

      // Three open tiles with canAdd still true: adds stay enabled.
      renderTopBar({ surfaceToggles: toggles({ open: ["tty", "tty", "code"], canAdd: true }) });
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu2 = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu2).getByRole("menuitemcheckbox", { name: "Web tile" })).toHaveProperty("disabled", false);
    });

    it("marks away surfaces (the slot is live in another tab) on the bar button and the menu row", () => {
      renderTopBar({
        surfaceToggles: toggles({ away: (surface) => surface === "tty" }),
      });
      const group = screen.getAllByTestId("surface-toggles")[0];
      expect(within(group).getByTestId("surface-away-tty")).toBeTruthy();
      expect(within(group).queryByTestId("surface-away-web")).toBeNull();
      expect(within(group).queryByTestId("surface-away-code")).toBeNull();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      const tty = within(menu).getByRole("menuitemcheckbox", { name: "Terminal tile" });
      expect(within(tty).getByTestId("surface-away-tty").textContent).toBe("away");
      expect(within(within(menu).getByRole("menuitemcheckbox", { name: "Web tile" })).queryByTestId("surface-away-web")).toBeNull();
    });

    it("marks popped surfaces (the close-target leaf is popped out for this viewer) on the bar button and the menu row", () => {
      renderTopBar({
        surfaceToggles: toggles({
          open: ["web", "code"],
          popped: (surface) => surface === "tty",
        }),
      });
      const group = screen.getAllByTestId("surface-toggles")[0];
      expect(within(group).getByTestId("surface-popped-tty")).toBeTruthy();
      expect(within(group).queryByTestId("surface-popped-web")).toBeNull();
      expect(within(group).queryByTestId("surface-popped-code")).toBeNull();
      // A popped, unrevealed kind is not pressed (open reads revealed-only).
      expect(within(group).getByLabelText("Terminal tile").getAttribute("aria-pressed")).toBe("false");
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      const tty = within(menu).getByRole("menuitemcheckbox", { name: "Terminal tile" });
      expect(within(tty).getByTestId("surface-popped-tty").textContent).toBe("popped");
      expect(tty.getAttribute("aria-checked")).toBe("false");
      expect(within(within(menu).getByRole("menuitemcheckbox", { name: "Web tile" })).queryByTestId("surface-popped-web")).toBeNull();
    });

    it("exempts a popped surface from the full-layout disable — its toggle reveals the placeholder, never an add", () => {
      const onToggle = vi.fn();
      renderTopBar({
        surfaceToggles: toggles({
          open: ["web"],
          canAdd: false,
          popped: (surface) => surface === "tty",
          onToggle,
        }),
      });
      // Bar form: the popped button stays actionable at the floor; a plain
      // unlit surface (code) is still disabled.
      const group = screen.getAllByTestId("surface-toggles")[0];
      const ttyButton = within(group).getByLabelText("Terminal tile");
      expect(ttyButton).toHaveProperty("disabled", false);
      expect(within(group).getByLabelText("Code tile")).toHaveProperty("disabled", true);
      fireEvent.click(ttyButton);
      expect(onToggle).toHaveBeenCalledWith("tty");
      cleanup();
      onToggle.mockClear();

      // Menu-row form: same exemption.
      renderTopBar({
        surfaceToggles: toggles({
          open: ["web"],
          canAdd: false,
          popped: (surface) => surface === "tty",
          onToggle,
        }),
      });
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      const tty = within(menu).getByRole("menuitemcheckbox", { name: "Terminal tile" });
      expect(tty).toHaveProperty("disabled", false);
      expect(within(menu).getByRole("menuitemcheckbox", { name: "Code tile" })).toHaveProperty("disabled", true);
      fireEvent.click(tty);
      expect(onToggle).toHaveBeenCalledWith("tty");
    });

    // Corner-dot predicate (260821-zqlq): the web button always renders, so
    // its dot is what signals "has content"; the caller threads one
    // per-surface predicate (web = hasWebUrl, others always-on).
    const dotOf = (label: string) =>
      screen.getAllByLabelText(label).map((b) => b.querySelector("span.rounded-full"));

    it("drives each button's corner dot through the per-surface showDot predicate", () => {
      renderTopBar({
        surfaceToggles: {
          ...toggles({ available: ["tty", "web", "code"] }),
          showDot: (surface) => surface !== "web",
        },
      });
      expect(dotOf("Terminal tile").every((d) => d !== null)).toBe(true);
      expect(dotOf("Code tile").every((d) => d !== null)).toBe(true);
      expect(dotOf("Web tile").every((d) => d === null)).toBe(true);
    });

    it("without showDot every button renders the dot unconditionally (legacy shape)", () => {
      renderTopBar({ surfaceToggles: toggles() });
      for (const label of ["Terminal tile", "Web tile", "Code tile"]) {
        expect(dotOf(label).every((d) => d !== null)).toBe(true);
      }
    });

    it("the gui surface renders as a 4th registry-driven button (glyph [], GUI tile) — and not when unavailable", () => {
      renderTopBar({
        surfaceToggles: toggles({ available: ["tty", "code", "web", "gui"], open: ["tty"] }),
      });
      const group = screen.getAllByTestId("surface-toggles")[0];
      const guiButton = within(group).getByLabelText("GUI tile");
      expect(guiButton.textContent).toContain("[]");
      expect(group.querySelectorAll("button")).toHaveLength(4);
      // No gui-specific branch: the row rides the same Tiles menu grammar.
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      const row = within(menu).getByRole("menuitemcheckbox", { name: "GUI tile" });
      expect(row.getAttribute("aria-checked")).toBe("false");
      expect(row.textContent).toContain("[]");
      cleanup();

      renderTopBar({ surfaceToggles: toggles({ available: ["tty", "code", "web"] }) });
      expect(screen.queryByLabelText("GUI tile")).toBeNull();
    });

    it("switch mode shares the same dot derivation", () => {
      renderTopBar({
        surfaceToggles: {
          mode: "switch",
          available: ["tty", "web"],
          active: "tty",
          onSwitch: vi.fn(),
          showDot: (surface) => surface !== "web",
        },
      });
      expect(dotOf("Terminal tile").every((d) => d !== null)).toBe(true);
      expect(dotOf("Web tile").every((d) => d === null)).toBe(true);
    });

    it.each([
      ["toggle", toggles({ open: ["tty"] })],
      [
        "switch",
        {
          mode: "switch" as const,
          available: ["tty", "web", "code"] as ("tty" | "web" | "code")[],
          active: "tty" as const,
          onSwitch: vi.fn(),
        },
      ],
    ])("renders %s mode as one flush segmented control", (_mode, surfaceToggles) => {
      renderTopBar({ surfaceToggles });
      const group = screen.getAllByTestId("surface-toggles")[0];
      const outline = group.firstElementChild as HTMLElement;
      const buttons = Array.from(outline.querySelectorAll("button"));

      expect(outline.className).toContain("rounded border border-border");
      expect(outline.className).not.toContain("overflow-hidden");
      expect(buttons).toHaveLength(3);

      expect(buttons[0].className).toContain("rounded-l-[3px]");
      expect(buttons[0].className).not.toContain("border-l");
      expect(buttons[1].className).toContain("border-l border-border");
      expect(buttons[1].className).not.toContain("rounded-");
      expect(buttons[2].className).toContain("border-l border-border");
      expect(buttons[2].className).toContain("rounded-r-[3px]");

      for (const button of buttons) {
        expect(button.className.split(" ")).not.toContain("border");
        expect(button.className).not.toContain("border-transparent");
        expect(button.className).not.toContain("border-border-pressed");
      }
      expect(buttons[0].className).toContain("rk-latch-well");
      expect(buttons[0].className).toContain("bg-bg-well");
      expect(buttons[0].className).toContain("text-accent-green-ink");
      expect(buttons[1].className).not.toContain("bg-bg-well");
    });
  });

  describe("gui mobile ⚙ block (the fold's bottom rung)", () => {
    const guiPaletteInput = (overrides: Partial<GuiPaletteInput> = {}): GuiPaletteInput => ({
      enabled: true,
      reachable: true,
      backend: "Xtigervnc",
      tileOpen: true,
      connected: true,
      coarsePointer: true,
      zoom: 100,
      pointerMode: "trackpad",
      resizeLocked: false,
      locked: false,
      quality: "balanced",
      statsVisible: false,
      hidpi: false,
      keyBarVisible: true,
      toolbarVisible: false,
      geometry: "auto",
      supervisorAvailable: true,
      onTurnOn: vi.fn(),
      onTurnOff: vi.fn(),
      loadDesktopRows: vi.fn().mockResolvedValue([]),
      onLaunch: vi.fn(),
      onResize: vi.fn(),
      onResizeCustom: vi.fn(),
      onMatchTile: vi.fn(),
      onFullscreen: vi.fn(),
      onPaste: vi.fn(),
      onZoom: vi.fn(),
      onPointerMode: vi.fn(),
      onLockChange: vi.fn(),
      onQuality: vi.fn(),
      onStatsVisible: vi.fn(),
      onHidpiChange: vi.fn(),
      onKeyBarVisibleChange: vi.fn(),
      onToolbarVisibleChange: vi.fn(),
      onSendKey: vi.fn(),
      onOpenLogs: vi.fn(),
      onReconnect: vi.fn(),
      capture: false,
      onCaptureChange: vi.fn(),
      ...overrides,
    });
    const switchToggles = (active: SurfaceKind) => ({
      mode: "switch" as const,
      available: ["tty", "gui"] as SurfaceKind[],
      active,
      onSwitch: vi.fn(),
    });
    const guiToolbar = (overrides: Partial<{ visible: boolean; onVisibleChange: (v: boolean) => void }> = {}) => ({
      actions: buildGuiActions(guiPaletteInput({ geometry: "1920x1080" })),
      quality: "balanced" as const,
      visible: overrides.visible ?? false,
      onVisibleChange: overrides.onVisibleChange ?? vi.fn(),
    });

    it("renders the ⚙ block beside the switch group only when the visible mobile surface is gui", () => {
      renderTopBar({ surfaceToggles: switchToggles("gui"), guiToolbar: guiToolbar() });
      expect(screen.getByTestId("gui-toolbar-overflow")).toBeInTheDocument();
      cleanup();
      // Switch mode showing another surface: no block.
      renderTopBar({ surfaceToggles: switchToggles("tty"), guiToolbar: guiToolbar() });
      expect(screen.queryByTestId("gui-toolbar-overflow")).toBeNull();
      cleanup();
      // Desktop toggle mode: no block either.
      renderTopBar({
        surfaceToggles: { mode: "toggle", available: ["tty", "gui"], open: ["tty", "gui"], onToggle: vi.fn(), canAdd: true },
        guiToolbar: guiToolbar(),
      });
      expect(screen.queryByTestId("gui-toolbar-overflow")).toBeNull();
    });

    it("the panel carries every ladder row plus Fullscreen and the coarse ⌖/⌨ rows", () => {
      renderTopBar({ surfaceToggles: switchToggles("gui"), guiToolbar: guiToolbar({ visible: true }) });
      const menu = screen.getByTestId("gui-toolbar-menu");
      expect(menu.getAttribute("data-menu")).toBe("overflow");
      const texts = within(menu).getAllByRole("menuitem").map((el) => el.textContent);
      for (const expected of [
        "Fullscreen",
        "1280×720",
        "Zoom in",
        "Quality → Balanced",
        "Paste clipboard",
        "Send key…",
        "Open terminal",
        "Open browser",
        "Show stats",
        "Pointer → Touch — tap where you touch",
        "Hide key bar",
      ]) {
        expect(texts).toContain(expected);
      }
    });

    it("the ⚙ button routes the open state to the caller", () => {
      const onVisibleChange = vi.fn();
      renderTopBar({ surfaceToggles: switchToggles("gui"), guiToolbar: guiToolbar({ onVisibleChange }) });
      fireEvent.click(screen.getByTestId("gui-toolbar-overflow"));
      expect(onVisibleChange).toHaveBeenCalledWith(true);
    });
  });

  describe("settings gear + App-section chrome rows (260812-d1at)", () => {
    /** Probe rendering the layout-level settings-dialog state, so a gear/menu
     *  click has an observable effect without mounting the dialog itself. */
    function SettingsState() {
      const { isOpen, activeTab } = useSettingsDialog();
      return (
        <span data-testid="settings-open-state">
          {isOpen ? `open:${activeTab}` : "closed"}
        </span>
      );
    }

    function renderTopBarWithSettingsProbe(
      overrides: Partial<React.ComponentProps<typeof TopBar>> = {},
    ) {
      return render(
        <ToastProvider>
          <FocusedTerminalProvider>
          <ThemeProvider>
            <TestSettingsDialogProvider>
              <ChromeProvider>
                <SettingsState />
                <TopBar
                  sessions={sessions}
                  currentSession={sessions[0]}
                  currentWindow={fabWindow}
                  sessionName="run-kit"
                  windowName="main"
                  sidebarOpen={false}
                  server="runkit"
                  onNavigate={vi.fn()}
                  onToggleSidebar={vi.fn()}
                  {...overrides}
                />
              </ChromeProvider>
            </TestSettingsDialogProvider>
          </ThemeProvider>
          </FocusedTerminalProvider>
        </ToastProvider>,
      );
    }

    it("renders the Settings gear on ALL four modes (app-global chrome)", () => {
      // jsdom's zero widths overflow everything, so the gear's only copy is in
      // the (aria-hidden) measurement probe — getByLabelText still resolves it.
      renderTopBar();
      expect(screen.getByLabelText("Open settings")).toBeInTheDocument();
      cleanup();
      renderTopBar({ mode: "server", currentWindow: null, windowName: "" });
      expect(screen.getByLabelText("Open settings")).toBeInTheDocument();
      cleanup();
      renderTopBar({ mode: "board", currentWindow: null, boardName: "b", paneCount: 1, serverCount: 1, boards: [{ name: "b" }] });
      expect(screen.getByLabelText("Open settings")).toBeInTheDocument();
      cleanup();
      renderTopBar({ mode: "host", sessions: [], currentSession: null, currentWindow: null, sessionName: "", windowName: "", server: "" });
      expect(screen.getByLabelText("Open settings")).toBeInTheDocument();
    });

    it("clicking the gear opens the settings dialog via useSettingsDialog()", () => {
      renderTopBarWithSettingsProbe();
      expect(screen.getByTestId("settings-open-state")).toHaveTextContent("closed");
      fireEvent.click(screen.getByLabelText("Open settings"));
      expect(screen.getByTestId("settings-open-state")).toHaveTextContent("open");
    });

    it("clicking the gear again while Settings is open closes it (a toggle, latched while open)", () => {
      renderTopBarWithSettingsProbe();
      const gear = () => screen.getByLabelText("Open settings");
      expect(gear()).toHaveAttribute("aria-pressed", "false");
      fireEvent.click(gear());
      expect(screen.getByTestId("settings-open-state")).toHaveTextContent("open");
      expect(gear()).toHaveAttribute("aria-pressed", "true");
      fireEvent.click(gear());
      expect(screen.getByTestId("settings-open-state")).toHaveTextContent("closed");
      expect(gear()).toHaveAttribute("aria-pressed", "false");
    });

    it("the gear tip carries the registry-resolved settings-open keycap", () => {
      vi.useFakeTimers();
      try {
        renderTopBar();
        const gear = screen.getByLabelText("Open settings");
        expect(gear).not.toHaveAttribute("title");
        act(() => {
          fireEvent.mouseEnter(gear);
          vi.advanceTimersByTime(TIP_OPEN_DELAY_MS);
        });
        const tooltip = screen.getByRole("tooltip");
        expect(tooltip).toHaveTextContent("Settings");
        // jsdom's platform is "other" → the Shift+Ctrl spelling of the
        // `settings-open` browser default (Comma).
        expect(tooltip.querySelector("kbd")).toHaveTextContent("Shift+Ctrl+,");
      } finally {
        vi.useRealTimers();
      }
    });

    it("swaps the L3 slot to What's new while the desktop sidebar head is shown, moving Settings to the menu", () => {
      stubMatchMedia((q) => q.includes("min-width"));
      renderTopBar({ sidebarOpen: true });
      expect(screen.getByLabelText("What's new")).toBeInTheDocument();
      expect(screen.queryByLabelText("Open settings")).not.toBeInTheDocument();

      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = within(screen.getByRole("menu", { name: "More controls" }));
      expect(menu.getByRole("menuitem", { name: "Settings" })).toBeInTheDocument();
    });

    describe("View-section zoom rows", () => {
      afterEach(() => {
        delete window.runkitShell;
      });

      function installZoomShell(change?: (step: string) => Promise<unknown>) {
        window.runkitShell = {
          version: "test",
          platform: "linux",
          prefs: {
            get: async () => ({ ok: true, prefs: { viewer: {}, view: { zoomLevel: 0.5 } } }),
            set: vi.fn(),
          },
          view: { onZoomChanged: () => () => {}, ...(change ? { change } : {}) },
        };
      }

      function openViewMenu() {
        act(() => fireEvent.click(screen.getByLabelText("More controls")));
        return within(screen.getByRole("menu", { name: "More controls" }));
      }

      it("orders Fixed width · Terminal · App zoom, with a one-line Terminal label and no Font settings link", () => {
        renderTopBar();
        const menu = openViewMenu();
        const fixedWidth = menu.getByRole("menuitemcheckbox", { name: /Fixed width/ });
        const terminal = menu.getByRole("group", { name: "Terminal font size" });
        const appZoom = menu.getByRole("group", { name: "App zoom" });
        expect(Boolean(fixedWidth.compareDocumentPosition(terminal) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
        expect(Boolean(terminal.compareDocumentPosition(appZoom) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
        const label = within(terminal).getByText("Terminal");
        expect(label).toHaveClass("whitespace-nowrap");
        expect(menu.queryByText("Terminal font")).not.toBeInTheDocument();
        expect(menu.queryByText("Font settings")).not.toBeInTheDocument();
      });

      it("opens Settings at the Zoom group from each row's icon-only cog and closes the menu", () => {
        renderTopBarWithSettingsProbe();
        const menu = openViewMenu();
        const cogs = menu.getAllByRole("button", { name: "Zoom settings" });
        expect(cogs).toHaveLength(1);
        expect(cogs[0]).toHaveAttribute("data-menuitem");
        expect(cogs[0]).toHaveTextContent("");
        fireEvent.click(cogs[0]);
        expect(screen.getByTestId("settings-open-state")).toHaveTextContent("open:appearance");
        expect(screen.queryByRole("menu", { name: "More controls" })).not.toBeInTheDocument();
      });

      it("names the terminal steppers in tooltips and shows no chord where none is bound", () => {
        vi.useFakeTimers();
        try {
          renderTopBar();
          const menu = openViewMenu();
          const bigger = menu.getByRole("button", { name: "Increase terminal font" });
          act(() => {
            fireEvent.mouseEnter(bigger);
            vi.advanceTimersByTime(TIP_OPEN_DELAY_MS);
          });
          const tooltip = screen.getByRole("tooltip");
          expect(tooltip).toHaveTextContent("Bigger terminal text");
          expect(tooltip.querySelector("kbd")).toBeNull();
        } finally {
          vi.useRealTimers();
        }
      });

      it("shows the browser variant read-only: dim label, the word browser, keycaps, no buttons", () => {
        renderTopBar();
        const appZoom = within(openViewMenu().getByRole("group", { name: "App zoom" }));
        expect(appZoom.getByText("browser")).toBeInTheDocument();
        expect(appZoom.getByText("Ctrl+=")).toBeInTheDocument();
        expect(appZoom.getByText("Ctrl+−")).toBeInTheDocument();
        expect(appZoom.queryByRole("button")).not.toBeInTheDocument();
      });

      it("shows a desktop app without view.change read-only, with no browser word and no buttons", () => {
        installZoomShell();
        renderTopBar();
        const appZoom = within(openViewMenu().getByRole("group", { name: "App zoom" }));
        expect(appZoom.queryByText("browser")).not.toBeInTheDocument();
        expect(appZoom.getByText("Ctrl+=")).toBeInTheDocument();
        expect(appZoom.queryByRole("button")).not.toBeInTheDocument();
      });

      it("steps the shell zoom live from the menu and keeps the menu open", async () => {
        const change = vi.fn((_step: string) => Promise.resolve({ ok: true }));
        installZoomShell(change);
        renderTopBar();
        const menu = openViewMenu();
        const appZoom = within(menu.getByRole("group", { name: "App zoom" }));
        expect(await appZoom.findByText("110%")).toBeInTheDocument();
        fireEvent.click(appZoom.getByRole("button", { name: "Zoom in" }));
        fireEvent.click(appZoom.getByRole("button", { name: "Zoom out" }));
        expect(change.mock.calls.map(([step]) => step)).toEqual(["in", "out"]);
        expect(screen.getByRole("menu", { name: "More controls" })).toBeInTheDocument();
        expect(menu.getAllByRole("button", { name: "Zoom settings" })).toHaveLength(2);
      });
    });

    it("the Help row's first entry is a safe external link to the shared HELP_URL", () => {
      renderTopBar();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      fireEvent.click(within(menu).getByRole("menuitem", { name: "Help" }));
      const help = within(menu).getByRole("menuitem", { name: /HexoKit docs/ });
      expect(help.tagName).toBe("A");
      expect(help).toHaveAttribute("href", "https://hexokit.com/docs/");
      expect(help).toHaveAttribute("target", "_blank");
      const rel = help.getAttribute("rel") ?? "";
      expect(rel).toContain("noopener");
      expect(rel).toContain("noreferrer");
    });

    it("the Keyboard shortcuts row deep-links the dialog's Shortcuts tab and carries the effective chord", () => {
      renderTopBarWithSettingsProbe();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      const row = within(menu).getByRole("menuitem", { name: "Keyboard shortcuts" });
      // The trailing keycap is aria-hidden (visual education, not part of the
      // name) and shows the host-effective chord (jsdom platform "other").
      expect(row.querySelector("kbd")).toHaveTextContent("Shift+Ctrl+/");
      // The retired `shortcuts-overlay:open` event seam is gone — the row
      // calls openSettings("shortcuts") directly.
      const openListener = vi.fn();
      document.addEventListener("shortcuts-overlay:open", openListener);
      try {
        act(() => fireEvent.click(row));
        expect(openListener).not.toHaveBeenCalled();
        expect(screen.getByTestId("settings-open-state")).toHaveTextContent("open:shortcuts");
      } finally {
        document.removeEventListener("shortcuts-overlay:open", openListener);
      }
    });

    it("carries no Theme… row — theme switching lives in the settings dialog and the palette", () => {
      renderTopBar();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).queryByRole("menuitem", { name: /Theme…/ })).not.toBeInTheDocument();
    });

    it("the Settings menu row (the gear's overflow fallback) also opens the dialog", () => {
      renderTopBarWithSettingsProbe();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      act(() => fireEvent.click(within(menu).getByRole("menuitem", { name: "Settings" })));
      expect(screen.getByTestId("settings-open-state")).toHaveTextContent("open");
    });
  });
});

// Centered, highlighted, editable window heading (change 260703-5ilm).
describe("WindowHeading (centered, editable, terminal mode)", () => {
  beforeEach(() => {
    // Clear call history between tests (the renameWindow module mock persists
    // its calls across tests otherwise).
    vi.clearAllMocks();
    // Same query-sensitive stub as the suite root: all-match EXCEPT the
    // coarse-pointer queries (false), or Tips would self-suppress.
    stubMatchMedia((query) => !query.includes("pointer: coarse"));
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("renders the current window name at rest as a click-to-rename button (weight-600, primary color)", () => {
    renderTopBar();
    const heading = screen.getByRole("button", { name: "Rename tab main" });
    expect(heading).toHaveTextContent("main");
    expect(heading).toHaveClass("font-semibold", "text-text-primary");
    expect(screen.queryByTestId("operator-headset-icon")).not.toBeInTheDocument();
  });

  it("renders the operator headset between the Tab prefix and rename button", () => {
    const operatorWindow = { ...fabWindow, role: "operator" };
    renderTopBar({
      currentWindow: operatorWindow,
      currentSession: { ...sessions[0], windows: [operatorWindow] },
    });

    const prefix = screen.getByText("Tab:", { exact: true });
    const icon = screen.getByTestId("operator-headset-icon");
    const heading = screen.getByRole("button", { name: "Rename tab main" });
    expect(icon).toHaveAttribute("width", "14");
    expect(icon).toHaveAttribute("aria-hidden", "true");
    expect(heading).not.toContainElement(icon);
    expect(
      prefix.compareDocumentPosition(icon) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      icon.compareDocumentPosition(heading) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(prefix).toHaveTextContent("Tab:");
  });

  it("renders the operator headset only on the operator item in the tab switcher", () => {
    const operatorWindow = { ...fabWindow, role: "operator" };
    const workerWindow = { ...nonFabIdleWindow, windowId: "@2", name: "worker" };
    renderTopBar({
      currentWindow: operatorWindow,
      currentSession: { ...sessions[0], windows: [operatorWindow, workerWindow] },
    });

    fireEvent.click(screen.getByRole("button", { name: "Switch tab" }));
    const menu = screen.getByRole("menu", { name: "Switch tab" });
    const icon = within(menu).getByTestId("operator-headset-icon");
    expect(icon).toBeInTheDocument();
    // The operator window is the current item — the checked treatment's
    // primary ink rides the row, and the icon slot inherits it (no competing
    // color class of its own).
    const currentRow = within(menu).getByRole("menuitem", { name: "main" });
    expect(currentRow).toHaveClass("text-text-primary");
    expect(currentRow).toContainElement(icon);
    expect(icon.parentElement).not.toHaveClass("text-accent");
    expect(icon.parentElement).not.toHaveClass("text-text-secondary");
    expect(within(menu).getByRole("menuitem", { name: "worker" })).not.toContainElement(
      icon,
    );
  });

  it("renders no editable (click-to-rename) heading outside terminal mode — the center carries a display-only heading instead", () => {
    renderTopBar({ mode: "server", currentWindow: null, windowName: "" });
    expect(screen.queryByRole("button", { name: /Rename tab/ })).not.toBeInTheDocument();
  });

  it("clicking the name swaps to an inline input pre-filled with the name", () => {
    renderTopBar();
    act(() => fireEvent.click(screen.getByRole("button", { name: "Rename tab main" })));
    const input = screen.getByRole("textbox", { name: "Tab name" }) as HTMLInputElement;
    expect(input).toBeInTheDocument();
    expect(input.value).toBe("main");
  });

  it("Enter commits a non-empty trimmed name via renameWindow()", async () => {
    const { renameWindow } = await import("@/api/client");
    renderTopBar();
    act(() => fireEvent.click(screen.getByRole("button", { name: "Rename tab main" })));
    const input = screen.getByRole("textbox", { name: "Tab name" });
    act(() => fireEvent.change(input, { target: { value: "  renamed  " } }));
    act(() => fireEvent.keyDown(input, { key: "Enter" }));
    await waitFor(() => {
      expect(renameWindow).toHaveBeenCalledWith("runkit", "@0", "renamed");
    });
    // Reverts to display state.
    expect(screen.queryByRole("textbox", { name: "Tab name" })).not.toBeInTheDocument();
  });

  it("live-converts typed unsafe chars (space → underscore, hyphen kept)", async () => {
    const { renameWindow } = await import("@/api/client");
    renderTopBar();
    act(() => fireEvent.click(screen.getByRole("button", { name: "Rename tab main" })));
    const input = screen.getByRole("textbox", { name: "Tab name" }) as HTMLInputElement;
    // WYSIWYG (260722-ln4n): the input shows the safe form as the user types —
    // spaces convert to "_", hyphens are KEPT (window-kind rule).
    act(() => fireEvent.change(input, { target: { value: "riff-my problem" } }));
    expect(input.value).toBe("riff-my_problem");
    act(() => fireEvent.keyDown(input, { key: "Enter" }));
    await waitFor(() => {
      expect(renameWindow).toHaveBeenCalledWith("runkit", "@0", "riff-my_problem");
    });
  });

  it("Escape cancels with no API call and restores the original name", async () => {
    const { renameWindow } = await import("@/api/client");
    renderTopBar();
    act(() => fireEvent.click(screen.getByRole("button", { name: "Rename tab main" })));
    const input = screen.getByRole("textbox", { name: "Tab name" });
    act(() => fireEvent.change(input, { target: { value: "abandoned" } }));
    act(() => fireEvent.keyDown(input, { key: "Escape" }));
    expect(renameWindow).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Rename tab main" })).toBeInTheDocument();
  });

  it("commit of an empty / whitespace-only value cancels (no rename call)", async () => {
    const { renameWindow } = await import("@/api/client");
    renderTopBar();
    act(() => fireEvent.click(screen.getByRole("button", { name: "Rename tab main" })));
    const input = screen.getByRole("textbox", { name: "Tab name" });
    act(() => fireEvent.change(input, { target: { value: "   " } }));
    act(() => fireEvent.keyDown(input, { key: "Enter" }));
    expect(renameWindow).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Rename tab main" })).toBeInTheDocument();
  });

  it("blur commits (like Enter)", async () => {
    const { renameWindow } = await import("@/api/client");
    renderTopBar();
    act(() => fireEvent.click(screen.getByRole("button", { name: "Rename tab main" })));
    const input = screen.getByRole("textbox", { name: "Tab name" });
    act(() => fireEvent.change(input, { target: { value: "viaBlur" } }));
    act(() => fireEvent.blur(input));
    await waitFor(() => {
      expect(renameWindow).toHaveBeenCalledWith("runkit", "@0", "viaBlur");
    });
  });

  it("the `window-heading:rename` CustomEvent enters inline edit (command-palette keyboard path)", () => {
    renderTopBar();
    expect(screen.queryByRole("textbox", { name: "Tab name" })).not.toBeInTheDocument();
    act(() => {
      document.dispatchEvent(new CustomEvent("window-heading:rename"));
    });
    expect(screen.getByRole("textbox", { name: "Tab name" })).toBeInTheDocument();
  });
});

/**
 * ▦ Layout chip — the terminal-route L1 registry entry fed by AppShell's
 * `layout`/`onApplyLayout` slot props (templates, not presets: the popover
 * lists `templatesFor(n)` and a pick rides `applyTemplate` → `onApplyLayout`).
 * In jsdom the fit candidates render only in the aria-hidden measurement probe
 * (zero widths → everything overflows), so the chip button is located by
 * `getByLabelText("Layout")` and its popover by attribute — the established
 * SplitControl direction-menu test pattern.
 */
describe("TopBar layout chip", () => {
  beforeEach(() => {
    stubMatchMedia((query) => !query.includes("pointer: coarse"));
  });

  afterEach(() => {
    cleanup();
  });

  const splitLayout: Layout = { dir: "h", children: [{ leaf: "tty" }, { leaf: "code" }] };
  const mainLeftLayout: Layout = {
    dir: "h",
    children: [{ leaf: "tty" }, { dir: "v", children: [{ leaf: "code" }, { leaf: "web" }] }],
  };
  /** `col` applied to the split layout's slot order. */
  const colSplitLayout: Layout = { dir: "v", children: [{ leaf: "tty" }, { leaf: "code" }] };

  /** The chip's template popover — by attribute (jsdom keeps the control inside
   *  the aria-hidden probe, which role queries exclude). */
  const layoutMenu = () =>
    document.querySelector<HTMLElement>('[role="menu"][aria-label="Layout templates"]');

  it("renders the chip on a terminal window route when layout props register; hidden without them", () => {
    renderTopBar({ layout: splitLayout, onApplyLayout: vi.fn() });
    expect(screen.getByLabelText("Layout")).toBeInTheDocument();
    expect(screen.getByLabelText("Layout")).toHaveAttribute("data-testid", "layout-chip");

    cleanup();
    renderTopBar();
    expect(screen.queryByLabelText("Layout")).not.toBeInTheDocument();
  });

  it("popover lists exactly the CURRENT tile count's templates, current template marked", () => {
    renderTopBar({ layout: splitLayout, onApplyLayout: vi.fn() });
    act(() => fireEvent.click(screen.getByLabelText("Layout")));
    const menu = layoutMenu();
    expect(menu).not.toBeNull();
    const rows = Array.from(menu!.querySelectorAll("[data-testid^='layout-template-']"));
    // Two tiles → Row and Column only (never the 3-tile templates).
    expect(rows.map((r) => r.getAttribute("data-testid"))).toEqual([
      "layout-template-row",
      "layout-template-col",
    ]);
    // Current template marked (menuitemradio aria-checked + the trailing ✓).
    expect(rows[0].getAttribute("aria-checked")).toBe("true");
    expect(rows[0].textContent).toContain("✓");
    expect(rows[1].getAttribute("aria-checked")).toBe("false");
  });

  it("a 3-tile layout lists the six 3-tile templates", () => {
    renderTopBar({ layout: mainLeftLayout, onApplyLayout: vi.fn() });
    act(() => fireEvent.click(screen.getByLabelText("Layout")));
    const rows = Array.from(layoutMenu()!.querySelectorAll("[data-testid^='layout-template-']"));
    expect(rows.map((r) => r.getAttribute("data-testid"))).toEqual([
      "layout-template-row",
      "layout-template-col",
      "layout-template-main-left",
      "layout-template-main-right",
      "layout-template-main-top",
      "layout-template-main-bottom",
    ]);
    expect(rows[2].getAttribute("aria-checked")).toBe("true");
  });

  it("clicking a glyph jumps DIRECTLY via applyTemplate → onApplyLayout, and closes the popover", () => {
    const onApplyLayout = vi.fn();
    renderTopBar({ layout: splitLayout, onApplyLayout });
    act(() => fireEvent.click(screen.getByLabelText("Layout")));
    act(() =>
      fireEvent.click(layoutMenu()!.querySelector("[data-testid='layout-template-col']")!),
    );
    // A template jump keeps the slot order; the tile count never changes.
    expect(onApplyLayout).toHaveBeenCalledWith(colSplitLayout);
    expect(layoutMenu()).toBeNull();
  });

  it("a one-tile layout renders its marked `single` state row (no templates exist at one tile)", () => {
    renderTopBar({ layout: { leaf: "tty" }, onApplyLayout: vi.fn() });
    act(() => fireEvent.click(screen.getByLabelText("Layout")));
    const rows = Array.from(layoutMenu()!.querySelectorAll("[data-testid^='layout-template-']"));
    expect(rows.map((r) => r.getAttribute("data-testid"))).toEqual(["layout-template-single"]);
    expect(rows[0].getAttribute("aria-checked")).toBe("true");
    expect(rows[0].textContent).toContain("Single");
  });

  it("Escape closes the popover and refocuses the chip", () => {
    renderTopBar({ layout: splitLayout, onApplyLayout: vi.fn() });
    const chip = screen.getByLabelText("Layout");
    act(() => fireEvent.click(chip));
    expect(layoutMenu()).not.toBeNull();
    act(() => fireEvent.keyDown(document, { key: "Escape" }));
    expect(layoutMenu()).toBeNull();
    expect(chip).toHaveFocus();
  });

  it("the overflow (chevron) menu carries the chip's `Layout: …` radio rows", () => {
    const onApplyLayout = vi.fn();
    renderTopBar({ layout: splitLayout, onApplyLayout });
    act(() => fireEvent.click(screen.getByLabelText("More controls")));
    const menu = screen.getByRole("menu", { name: "More controls" });
    const current = within(menu).getByRole("menuitemradio", { name: "Layout: Row" });
    const other = within(menu).getByRole("menuitemradio", { name: "Layout: Column" });
    expect(current.getAttribute("aria-checked")).toBe("true");
    expect(other.getAttribute("aria-checked")).toBe("false");
    act(() => fireEvent.click(other));
    expect(onApplyLayout).toHaveBeenCalledWith(colSplitLayout);
  });

  it("the chip is terminal-mode only (no chip on the server route)", () => {
    renderTopBar({
      mode: "server",
      sessionName: "",
      windowName: "",
      currentSession: null,
      currentWindow: null,
      layout: { leaf: "tty" },
      onApplyLayout: vi.fn(),
    });
    expect(screen.queryByLabelText("Layout")).not.toBeInTheDocument();
  });
});

describe("TopBar operator launcher", () => {
  // Desktop: the mobile queries (`max-width`, coarse pointer) do not match.
  const stubDesktop = () =>
    stubMatchMedia(
      (q) =>
        q.includes("prefers-color-scheme: dark") ||
        q.includes("prefers-reduced-motion") ||
        q.includes("min-width"),
    );
  const stubMobile = () =>
    stubMatchMedia((q) => !q.includes("pointer: coarse") && !q.includes("min-width"));

  // jsdom has no layout engine, so the fit's two measurements are stubbed: the
  // right cell's client width, and each element's offset width — the full
  // launcher slot 100px, its label slot 70px, its glyph slot and every other
  // slot/block 30px.
  const proto = HTMLElement.prototype;
  const savedOffset = Object.getOwnPropertyDescriptor(proto, "offsetWidth");
  const savedClient = Object.getOwnPropertyDescriptor(proto, "clientWidth");
  const FULL_PX = 100;
  const LABEL_PX = 70;
  const COMPACT_PX = 30;
  const stubWidths = (cellClientWidth: number) => {
    Object.defineProperty(proto, "offsetWidth", {
      configurable: true,
      get(this: HTMLElement) {
        const launcher = this.matches("[data-quake-terminal]") ? this : this.querySelector("[data-quake-terminal]");
        if (launcher) {
          if (!launcher.textContent?.includes("Operator")) return COMPACT_PX;
          return launcher.querySelector("kbd") ? FULL_PX : LABEL_PX;
        }
        return COMPACT_PX;
      },
    });
    Object.defineProperty(proto, "clientWidth", { configurable: true, get: () => cellClientWidth });
  };

  beforeEach(() => {
    stubDesktop();
    setQuakeMachineState("rest");
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    if (savedOffset) Object.defineProperty(proto, "offsetWidth", savedOffset);
    else delete (proto as unknown as Record<string, unknown>).offsetWidth;
    if (savedClient) Object.defineProperty(proto, "clientWidth", savedClient);
    else delete (proto as unknown as Record<string, unknown>).clientWidth;
  });

  const toggles = {
    mode: "toggle" as const,
    available: ["tty", "web", "code"] as SurfaceKind[],
    open: ["tty"] as SurfaceKind[],
    onToggle: vi.fn(),
    canAdd: true,
  };
  const serverBar = { mode: "server" as const, sessionName: "", windowName: "", currentSession: null, currentWindow: null };

  /** The LIVE bar copy of a control — jsdom keeps every fit candidate's
   *  inert probe copy in the document too. */
  const liveByLabel = (label: string) =>
    screen.queryAllByLabelText(label).filter((el) => !el.closest("[inert]"));
  const liveByTestId = (id: string) =>
    screen.queryAllByTestId(id).filter((el) => !el.closest("[inert]"));

  // Slots at the widest (full) form, server mode: launcher 100 + Refresh
  // 30 + Gear 30 + 2 gaps of 12 = 184, plus the reserved chevron block
  // (30) and its gap (12) = 226. The label form is 30 narrower, the glyph form
  // 70 narrower.
  const ROOMY = 226;
  const LABEL_ROW = ROOMY - (FULL_PX - LABEL_PX);
  const GLYPH_ROW = ROOMY - (FULL_PX - COMPACT_PX);

  it("mounts in the right cluster, not the center cell, on every mode", () => {
    stubWidths(2000);
    const modes = [
      {},
      serverBar,
      { mode: "board" as const, currentWindow: null, windowName: "", boardName: "b", paneCount: 1, serverCount: 1, boards: [{ name: "b" }] },
      { mode: "host" as const, sessions: [], currentSession: null, currentWindow: null, sessionName: "", windowName: "", server: "" },
    ];
    for (const overrides of modes) {
      renderTopBar(overrides);
      const launcher = screen.getByTestId("quake-launcher");
      expect(screen.getByTestId("top-bar-right")).toContainElement(launcher);
      expect(launcher).toHaveTextContent("Operator");
      cleanup();
    }
  });

  it("is the leftmost right-cluster item, before the surface toggles, with a divider between", () => {
    stubWidths(2000);
    renderTopBar({ surfaceToggles: toggles });
    const launcher = screen.getByTestId("quake-launcher");
    const group = liveByTestId("surface-toggles")[0];
    const divider = screen.getByTestId("quake-terminal-divider");
    const follows = (a: Element, b: Element) =>
      Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
    expect(follows(launcher, divider)).toBe(true);
    expect(follows(divider, group)).toBe(true);
    // Nothing visible precedes it inside the cluster.
    const cluster = screen.getByTestId("top-bar-right");
    const firstSlot = Array.from(cluster.children).find((c) => !c.hasAttribute("inert"));
    expect(firstSlot).toContainElement(launcher);
  });

  it("omits the divider when nothing else renders after it", () => {
    // Only the launcher's compact form + the chevron fit.
    stubWidths(COMPACT_PX + 12 + COMPACT_PX);
    renderTopBar(serverBar);
    expect(screen.getByTestId("quake-launcher")).toBeInTheDocument();
    expect(screen.queryByTestId("quake-terminal-divider")).toBeNull();
  });

  it("the center cell holds only the heading", () => {
    stubWidths(2000);
    renderTopBar();
    const heading = screen.getByRole("button", { name: "Rename tab main" });
    const center = heading.closest('[class*="sm:justify-center"]')!;
    expect(center).not.toContainElement(screen.getByTestId("quake-launcher"));
  });

  it("renders no launcher in the bar on mobile", () => {
    stubMobile();
    stubWidths(2000);
    renderTopBar();
    expect(screen.queryByTestId("quake-launcher")).toBeNull();
    expect(document.querySelector("[data-quake-terminal]")).toBeNull();
  });

  it("the probe copy carries no launcher test id", () => {
    stubWidths(ROOMY);
    renderTopBar(serverBar);
    const probe = screen.getByTestId("top-bar-right").querySelector("[inert]")!;
    expect(probe.querySelector("[data-quake-terminal]")).not.toBeNull();
    expect(probe.querySelector('[data-testid^="quake-launcher"]')).toBeNull();
    expect(screen.getAllByTestId("quake-launcher")).toHaveLength(1);
  });

  it("folds full → label → glyph before any other control overflows", () => {
    stubWidths(ROOMY);
    renderTopBar(serverBar);
    let launcher = screen.getByTestId("quake-launcher");
    expect(launcher).toHaveTextContent("Operator");
    expect(launcher.querySelector("kbd")).not.toBeNull();
    cleanup();

    // One pixel short of the full row: the keycap drops, the label stays and
    // nothing overflows.
    stubWidths(ROOMY - 1);
    renderTopBar(serverBar);
    launcher = screen.getByTestId("quake-launcher");
    expect(launcher).toHaveTextContent("Operator");
    expect(launcher.querySelector("kbd")).toBeNull();
    expect(launcher).not.toHaveAttribute("aria-label");
    expect(liveByLabel("Refresh page")).toHaveLength(1);
    expect(liveByLabel("Open settings")).toHaveLength(1);
    cleanup();

    // The label row is the last width that keeps the label…
    stubWidths(LABEL_ROW);
    renderTopBar(serverBar);
    expect(screen.getByTestId("quake-launcher")).toHaveTextContent("Operator");
    cleanup();

    // …one pixel short of it the label folds too: glyph-only, accessible name
    // kept, still nothing overflowed.
    stubWidths(LABEL_ROW - 1);
    renderTopBar(serverBar);
    launcher = screen.getByTestId("quake-launcher");
    expect(launcher).toHaveAttribute("aria-label", "Operator");
    expect(launcher).not.toHaveTextContent("Operator");
    expect(liveByLabel("Refresh page")).toHaveLength(1);
    expect(liveByLabel("Open settings")).toHaveLength(1);
    cleanup();

    stubWidths(GLYPH_ROW);
    renderTopBar(serverBar);
    expect(screen.getByTestId("quake-launcher")).toHaveAttribute("aria-label", "Operator");
    expect(liveByLabel("Refresh page")).toHaveLength(1);
  });

  it("overflows after the gear and Refresh: the launcher outlasts them, then its row lands in the App menu section", () => {
    // Compact launcher (30) + Refresh (30) + 1 gap + reserved 42 → Settings gear is out.
    stubWidths(30 + 12 + 30 + 42);
    renderTopBar(serverBar);
    expect(screen.getByTestId("quake-launcher")).toBeInTheDocument();
    expect(liveByLabel("Refresh page")).toHaveLength(1);
    expect(liveByLabel("Open settings")).toHaveLength(0);
    cleanup();

    // Too narrow for even the compact launcher: it overflows into the menu.
    stubWidths(COMPACT_PX + 42 - 1);
    renderTopBar(serverBar);
    expect(screen.queryByTestId("quake-launcher")).toBeNull();
    act(() => fireEvent.click(screen.getByLabelText("More controls")));
    const menu = screen.getByRole("menu", { name: "More controls" });
    const rows = within(menu).getAllByRole("menuitem", { name: /Operator/ });
    expect(rows).toHaveLength(1);
    expect(rows[0].querySelector("kbd")).not.toBeNull();
  });

  it("the overflowed row opens the drawer like the button does", () => {
    stubWidths(COMPACT_PX + 42 - 1);
    renderTopBar(serverBar);
    act(() => fireEvent.click(screen.getByLabelText("More controls")));
    const row = within(screen.getByRole("menu", { name: "More controls" })).getByRole("menuitem", { name: /Operator/ });
    act(() => fireEvent.click(row));
    expect(getQuakeMachineState()).toBe("open");
  });

  it("desktop shows no operator row in the menu while the launcher is in the bar", () => {
    stubWidths(2000);
    renderTopBar();
    act(() => fireEvent.click(screen.getByLabelText("More controls")));
    const menu = screen.getByRole("menu", { name: "More controls" });
    expect(within(menu).queryByRole("menuitem", { name: /Operator/ })).toBeNull();
    expect(within(menu).queryByRole("menuitem", { name: /Quake terminal/ })).toBeNull();
  });

  it("mobile keeps its always-present row, relabelled Operator, that navigates via the quake seam", () => {
    stubMobile();
    renderTopBar();
    act(() => fireEvent.click(screen.getByLabelText("More controls")));
    const menu = screen.getByRole("menu", { name: "More controls" });
    const rows = within(menu).getAllByRole("menuitem", { name: /Operator/ });
    expect(rows).toHaveLength(1);
    expect(within(menu).queryByRole("menuitem", { name: /Quake terminal/ })).toBeNull();
  });
});

describe("TopBar copy-link control", () => {
  const proto = HTMLElement.prototype;
  const savedOffset = Object.getOwnPropertyDescriptor(proto, "offsetWidth");
  const savedClient = Object.getOwnPropertyDescriptor(proto, "clientWidth");

  const stubClusterWidth = (cellClientWidth: number) => {
    Object.defineProperty(proto, "offsetWidth", {
      configurable: true,
      get() {
        return 30;
      },
    });
    Object.defineProperty(proto, "clientWidth", {
      configurable: true,
      get() {
        return cellClientWidth;
      },
    });
  };

  afterEach(() => {
    vi.restoreAllMocks();
    cleanup();
    if (savedOffset) Object.defineProperty(proto, "offsetWidth", savedOffset);
    else delete (proto as { offsetWidth?: unknown }).offsetWidth;
    if (savedClient) Object.defineProperty(proto, "clientWidth", savedClient);
    else delete (proto as { clientWidth?: unknown }).clientWidth;
  });

  function renderWithCanonical(opts: {
    healthCanonicalUrl?: string | null;
    tailscaleCanonicalUrl?: string | null;
    mode?: "terminal" | "board" | "server" | "host";
  } = {}) {
    const tailscale =
      opts.tailscaleCanonicalUrl !== undefined
        ? narrowTailscaleSignal({
            state: opts.tailscaleCanonicalUrl ? "ready" : "off",
            canonicalUrl: opts.tailscaleCanonicalUrl ?? "",
          })
        : null;
    return render(
      <ToastProvider>
        <FocusedTerminalProvider>
          <ThemeProvider>
            <TestSettingsDialogProvider>
              <ChromeProvider>
                <InstanceNameValueProvider
                  value={{
                    hostname: "loom2",
                    instanceName: null,
                    displayName: "loom2",
                    canonicalUrl: opts.healthCanonicalUrl ?? null,
                    setInstanceName: vi.fn(),
                  }}
                >
                  <StandaloneSessionContextProvider value={{}} tailscale={tailscale}>
                    <TopBar
                      mode={opts.mode ?? "terminal"}
                      sessions={sessions}
                      currentSession={opts.mode && opts.mode !== "terminal" ? null : sessions[0]}
                      currentWindow={opts.mode && opts.mode !== "terminal" ? null : fabWindow}
                      sessionName={opts.mode && opts.mode !== "terminal" ? "" : "run-kit"}
                      windowName={opts.mode && opts.mode !== "terminal" ? "" : "main"}
                      sidebarOpen={false}
                      server={opts.mode === "board" || opts.mode === "host" ? "" : "runkit"}
                      boardName={opts.mode === "board" ? "b" : undefined}
                      paneCount={opts.mode === "board" ? 1 : undefined}
                      serverCount={opts.mode === "board" ? 1 : undefined}
                      boards={opts.mode === "board" ? [{ name: "b" }] : undefined}
                      onNavigate={vi.fn()}
                      onToggleSidebar={vi.fn()}
                    />
                  </StandaloneSessionContextProvider>
                </InstanceNameValueProvider>
              </ChromeProvider>
            </TestSettingsDialogProvider>
          </ThemeProvider>
        </FocusedTerminalProvider>
      </ToastProvider>,
    );
  }

  it("renders in terminal mode with fixed icon geometry and copies canonical URL with feedback", async () => {
    stubClusterWidth(2000);
    const copySpy = vi.spyOn(clipboard, "copyToClipboard").mockResolvedValue(true);
    renderWithCanonical({
      healthCanonicalUrl: "https://stale-health.tail1234.ts.net",
      tailscaleCanonicalUrl: "https://hk-loom2.tail1234.ts.net",
    });

    const btn = screen.getByTestId("top-bar-copy-link");
    expect(btn.className).toContain("w-[28px]");
    expect(btn.className).toContain("coarse:w-[40px]");
    expect(btn.querySelector('[data-icon="copy-link"]')).not.toBeNull();

    await act(async () => {
      fireEvent.click(btn);
    });

    expect(copySpy).toHaveBeenCalledWith("https://hk-loom2.tail1234.ts.net/runkit/0");
    await waitFor(() => {
      expect(btn.querySelector('[data-icon="copy-link-check"]')).not.toBeNull();
      expect(screen.getByText("Copied https://hk-loom2.tail1234.ts.net/runkit/0")).toBeInTheDocument();
    });
  });

  it("falls back to window.location.origin when live tailscale signal clears canonicalUrl", async () => {
    stubClusterWidth(2000);
    const copySpy = vi.spyOn(clipboard, "copyToClipboard").mockResolvedValue(true);
    renderWithCanonical({
      healthCanonicalUrl: "https://stale-health.tail1234.ts.net",
      tailscaleCanonicalUrl: "",
    });

    await act(async () => {
      fireEvent.click(screen.getByTestId("top-bar-copy-link"));
    });

    expect(copySpy).toHaveBeenCalledWith(`${window.location.origin}/runkit/0`);
  });

  it("does not render in host, server, or board modes", () => {
    stubClusterWidth(2000);
    for (const mode of ["host", "server", "board"] as const) {
      renderWithCanonical({ mode });
      expect(screen.queryByTestId("top-bar-copy-link")).toBeNull();
      act(() => fireEvent.click(screen.getByLabelText("More controls")));
      const menu = screen.getByRole("menu", { name: "More controls" });
      expect(within(menu).queryByRole("menuitem", { name: "Copy tab link" })).toBeNull();
      cleanup();
    }
  });

  it("renders Copy tab link in the Tab overflow section when overflowed", async () => {
    stubClusterWidth(60);
    const copySpy = vi.spyOn(clipboard, "copyToClipboard").mockResolvedValue(true);
    renderWithCanonical({ tailscaleCanonicalUrl: "https://hk-loom2.tail1234.ts.net" });
    expect(screen.queryByTestId("top-bar-copy-link")).toBeNull();
    act(() => fireEvent.click(screen.getByLabelText("More controls")));
    const menu = screen.getByRole("menu", { name: "More controls" });
    const row = within(menu).getByRole("menuitem", { name: "Copy tab link" });
    expect(row.querySelector('[data-icon="copy-link"]')).not.toBeNull();
    await act(async () => {
      fireEvent.click(row);
    });
    expect(copySpy).toHaveBeenCalledWith("https://hk-loom2.tail1234.ts.net/runkit/0");
  });

  it("supports verb variant for Row 2 solo-terminal action cluster with live copy and origin fallback", async () => {
    const copySpy = vi.spyOn(clipboard, "copyToClipboard").mockResolvedValue(true);
    const tailscaleSignal = narrowTailscaleSignal({
      state: "ready",
      enabled: true,
      canonicalUrl: "https://hk-loom2.tail1234.ts.net",
    });

    const { rerender } = render(
      <ToastProvider>
        <StandaloneSessionContextProvider value={{}} tailscale={tailscaleSignal}>
          <InstanceNameValueProvider
            value={{
              hostname: "loom2",
              instanceName: "loom2",
              displayName: "loom2",
              canonicalUrl: "",
              setInstanceName: vi.fn(),
            }}
          >
            <CopyLinkButton server="runkit" windowId="@0" variant="verb" />
          </InstanceNameValueProvider>
        </StandaloneSessionContextProvider>
      </ToastProvider>,
    );

    const btn = screen.getByTestId("top-bar-copy-link");
    expect(btn.className).toContain("h-[24px]");
    expect(btn.className).toContain("w-[24px]");
    expect(btn.querySelector('[data-icon="copy-link"]')).not.toBeNull();

    await act(async () => {
      fireEvent.click(btn);
    });

    expect(copySpy).toHaveBeenCalledWith("https://hk-loom2.tail1234.ts.net/runkit/0");
    await waitFor(() => {
      expect(btn.className).toContain("text-accent-green");
      expect(btn.querySelector('[data-icon="copy-link-check"]')).not.toBeNull();
      expect(screen.getByText("Copied https://hk-loom2.tail1234.ts.net/runkit/0")).toBeInTheDocument();
    });

    rerender(
      <ToastProvider>
        <StandaloneSessionContextProvider
          value={{}}
          tailscale={narrowTailscaleSignal({ state: "off", enabled: false, canonicalUrl: "" })}
        >
          <InstanceNameValueProvider
            value={{
              hostname: "loom2",
              instanceName: "loom2",
              displayName: "loom2",
              canonicalUrl: "",
              setInstanceName: vi.fn(),
            }}
          >
            <CopyLinkButton server="runkit" windowId="@0" variant="verb" />
          </InstanceNameValueProvider>
        </StandaloneSessionContextProvider>
      </ToastProvider>,
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("top-bar-copy-link"));
    });

    expect(copySpy).toHaveBeenCalledWith(`${window.location.origin}/runkit/0`);
  });
});

describe("TopBar two-row desktop chrome portals (R2, R3, R4, R5)", () => {
  beforeEach(() => {
    stubMatchMedia((q) => q.includes("min-width"));
  });

  afterEach(() => {
    cleanup();
    delete window.runkitShell;
    localStorage.clear();
  });

  function renderTwoRow(opts: {
    mode?: "terminal" | "board" | "server" | "host";
    sidebarOpen?: boolean;
    withTerminalToolbar?: boolean;
  } = {}) {
    const mode = opts.mode ?? "terminal";
    const sidebarOpen = opts.sidebarOpen ?? true;
    const leftDiv = document.createElement("div");
    leftDiv.setAttribute("data-testid", "test-row1-left");
    const toolDiv = document.createElement("div");
    toolDiv.setAttribute("data-testid", "test-row1-right");
    document.body.appendChild(leftDiv);
    document.body.appendChild(toolDiv);

    const utils = render(
      <ToastProvider>
        <FocusedTerminalProvider>
          <ThemeProvider>
            <TestSettingsDialogProvider>
              <ChromeProvider>
                <StandaloneSessionContextProvider value={{}}>
                  <ShellHostsProvider>
                    <TopBar
                      mode={mode}
                      leftSlot={leftDiv}
                      toolSlot={toolDiv}
                      terminalToolbar={
                        opts.withTerminalToolbar && mode === "terminal"
                          ? { connected: true }
                          : undefined
                      }
                      sessions={mode === "host" ? [] : sessions}
                      currentSession={mode === "terminal" ? sessions[0] : null}
                      currentWindow={mode === "terminal" ? fabWindow : null}
                      sessionName={mode === "terminal" ? "run-kit" : ""}
                      windowName={mode === "terminal" ? "main" : ""}
                      sidebarOpen={sidebarOpen}
                      server={mode === "board" || mode === "host" ? "" : "runkit"}
                      boardName={mode === "board" ? "b" : undefined}
                      paneCount={mode === "board" ? 1 : undefined}
                      serverCount={mode === "board" ? 1 : undefined}
                      boards={mode === "board" ? [{ name: "b" }] : undefined}
                      onNavigate={vi.fn()}
                      onToggleSidebar={vi.fn()}
                    />
                  </ShellHostsProvider>
                </StandaloneSessionContextProvider>
              </ChromeProvider>
            </TestSettingsDialogProvider>
          </ThemeProvider>
        </FocusedTerminalProvider>
      </ToastProvider>,
    );
    return {
      ...utils,
      leftDiv,
      toolDiv,
      cleanupPortals: () => {
        utils.unmount();
        leftDiv.remove();
        toolDiv.remove();
      },
    };
  }

  it("portals SidebarToggle + HistoryNav to leftSlot and NewSplitButton + vertical ⋮ to toolSlot across all desktop modes", () => {
    for (const mode of ["terminal", "board", "server", "host"] as const) {
      const { leftDiv, toolDiv, cleanupPortals } = renderTwoRow({ mode, sidebarOpen: mode !== "host" });
      if (mode === "host") {
        expect(within(leftDiv).queryByRole("button", { name: "Toggle navigation" })).toBeNull();
      } else {
        expect(within(leftDiv).getByRole("button", { name: "Toggle navigation" })).toBeInTheDocument();
      }
      const backBtn = within(leftDiv).getByRole("button", { name: "Go back" });
      const forwardBtn = within(leftDiv).getByRole("button", { name: "Go forward" });
      expect(backBtn).toBeInTheDocument();
      expect(forwardBtn).toBeInTheDocument();
      expect(backBtn.className).toContain("text-text-primary");
      expect(forwardBtn.className).toContain("text-text-primary");

      expect(within(toolDiv).getByTestId("new-split")).toHaveAttribute("data-mode", mode);
      const moreBtn = within(toolDiv).getByRole("button", { name: "More controls" });
      expect(moreBtn.querySelector('[data-icon="more-vertical"]')).not.toBeNull();
      cleanupPortals();
    }
  });

  it("renders folded HostSquares in SidebarHead when inside Electron shell and [⬡] fallback when sidebar closed", async () => {
    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      servers: {
        list: vi.fn().mockResolvedValue({
          ok: true,
          servers: [
            { id: "a", name: "ws-01", url: "http://a:3000", active: true, accentColor: "#27b364" },
            { id: "b", name: "ws-02", url: "http://b:3000", active: false, accentColor: "#b78bfa" },
          ],
        }),
        switch: vi.fn().mockResolvedValue({ ok: true }),
      },
    };

    const open = renderTwoRow({ mode: "terminal", sidebarOpen: true, withTerminalToolbar: true });
    await waitFor(() => {
      expect(within(open.getByTestId("sidebar-head")).getAllByTestId("shell-host-square")).toHaveLength(2);
    });
    open.cleanupPortals();

    const closed = renderTwoRow({ mode: "terminal", sidebarOpen: false, withTerminalToolbar: true });
    expect(closed.queryByTestId("sidebar-head")).toBeNull();
    expect(closed.getByRole("link", { name: "HexoKit home" })).toBeInTheDocument();
    closed.cleanupPortals();
  });

  it("promotes Refresh into Row 1, slims the desktop-terminal ⋮ menu, and preserves zero-shift inline rename on TerminalHeading", () => {
    const res = renderTwoRow({ mode: "terminal", sidebarOpen: true, withTerminalToolbar: true });
    const dotBefore = screen.getByTestId("minimal-terminal-status-dot");
    fireEvent.click(screen.getByRole("button", { name: "Rename tab main" }));
    const input = screen.getByRole("textbox", { name: "Tab name" });
    expect(input).toHaveValue("main");
    expect(screen.getByTestId("minimal-terminal-status-dot")).toBe(dotBefore);
    fireEvent.keyDown(input, { key: "Escape" });
    expect(screen.getByRole("button", { name: "Rename tab main" })).toBeInTheDocument();

    // Refresh renders in-bar (probe or live) inside Row 1 toolDiv, immediately before More controls.
    const refreshBtn = within(res.toolDiv).getByLabelText("Refresh page");
    const moreBtn = within(res.toolDiv).getByRole("button", { name: "More controls" });
    expect(Boolean(refreshBtn.compareDocumentPosition(moreBtn) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);

    // Desktop-terminal ⋮ menu omits Expand status bar, TAB duplicates, and per-pane TTY tools.
    fireEvent.click(moreBtn);
    const menu = screen.getByRole("menu", { name: "More controls" });
    expect(within(menu).queryByRole("menuitem", { name: /Expand status bar/ })).toBeNull();
    expect(within(menu).queryByRole("menuitem", { name: /Find in terminal/ })).toBeNull();
    expect(within(menu).queryByRole("menuitem", { name: /Export terminal output/ })).toBeNull();
    expect(within(menu).queryByRole("menuitem", { name: /Copy pane ID/ })).toBeNull();
    expect(within(menu).queryByRole("menuitem", { name: /Split horizontal/ })).toBeNull();
    expect(within(menu).queryByRole("menuitem", { name: /Rename tab/ })).toBeNull();
    expect(within(menu).queryByRole("menuitem", { name: /Copy tab link/ })).toBeNull();
    expect(within(menu).queryByRole("menuitem", { name: /Close pane/ })).toBeNull();
    expect(within(menu).queryByText("Tab", { exact: true })).toBeNull();
    // Keeps VIEW prefs + APP rows.
    expect(within(menu).getByRole("menuitemcheckbox", { name: /Fixed width/ })).toBeInTheDocument();
    expect(within(menu).getByRole("menuitem", { name: /Operator/ })).toBeInTheDocument();
    res.cleanupPortals();
  });

  it("re-folds SidebarHead host squares when sidebar width changes and peeks hovered square in Row 1 Nameplate", async () => {
    const sixHosts = [
      { id: "h1", name: "alpha", url: "http://h1:3000", active: false },
      { id: "h2", name: "bravo", url: "http://h2:3000", active: false },
      { id: "h3", name: "charlie", url: "http://h3:3000", active: false },
      { id: "h4", name: "delta", url: "http://h4:3000", active: true },
      { id: "h5", name: "echo", url: "http://h5:3000", active: false },
      { id: "h6", name: "foxtrot", url: "http://h6:3000", active: false },
    ];
    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      servers: {
        list: vi.fn().mockResolvedValue({ ok: true, servers: sixHosts }),
        switch: vi.fn().mockResolvedValue({ ok: true }),
      },
    };

    const observerCbs = new Set<ResizeObserverCallback>();
    const roStub = class {
      private cb: ResizeObserverCallback;
      constructor(cb: ResizeObserverCallback) {
        this.cb = cb;
        observerCbs.add(cb);
      }
      observe() {}
      unobserve() {}
      disconnect() {
        observerCbs.delete(this.cb);
      }
    };
    vi.stubGlobal("ResizeObserver", roStub);

    let headWidth = 170;
    const origClientWidth = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "clientWidth");
    const origOffsetWidth = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "offsetWidth");
    Object.defineProperty(HTMLElement.prototype, "clientWidth", {
      configurable: true,
      get() {
        if (this.getAttribute("data-testid") === "sidebar-head") return headWidth;
        return origClientWidth?.get ? origClientWidth.get.call(this) : 0;
      },
    });
    Object.defineProperty(HTMLElement.prototype, "offsetWidth", {
      configurable: true,
      get() {
        if (this.getAttribute("aria-label") === "HexoKit home") return 76;
        return origOffsetWidth?.get ? origOffsetWidth.get.call(this) : 0;
      },
    });

    const leftDiv = document.createElement("div");
    const toolDiv = document.createElement("div");
    document.body.append(leftDiv, toolDiv);

    try {
      render(
        <ToastProvider>
          <FocusedTerminalProvider>
            <ThemeProvider>
              <TestSettingsDialogProvider>
                <ChromeProvider>
                  <StandaloneSessionContextProvider value={{}}>
                    <MetricsProvider value={null}>
                      <HostMetricsProvider value={null}>
                        <InstanceAccentValueProvider value={{ color: null, isExplicit: false, stripeHex: null, washHex: null, titlebarHex: null, setColor: vi.fn() }}>
                          <ShellHostsProvider>
                            <ShellTitlebarStrip connected leftRef={() => {}} toolRef={() => {}} />
                            <TopBar
                              mode="terminal"
                              leftSlot={leftDiv}
                              toolSlot={toolDiv}
                              terminalToolbar={{ connected: true }}
                              sessions={sessions}
                              currentSession={sessions[0]}
                              currentWindow={fabWindow}
                              sessionName="run-kit"
                              windowName="main"
                              sidebarOpen
                              server="runkit"
                              onNavigate={vi.fn()}
                              onToggleSidebar={vi.fn()}
                            />
                          </ShellHostsProvider>
                        </InstanceAccentValueProvider>
                      </HostMetricsProvider>
                    </MetricsProvider>
                  </StandaloneSessionContextProvider>
                </ChromeProvider>
              </TestSettingsDialogProvider>
            </ThemeProvider>
          </FocusedTerminalProvider>
        </ToastProvider>,
      );

      const head = screen.getByTestId("sidebar-head");
      // 3A seamless chrome: SidebarHead has no border-r, no overflow-hidden,
      // and aligns `+` flush with the sidebar right edge via pr-[6px].
      expect(head.className).not.toContain("border-r");
      expect(head.className).not.toContain("overflow-hidden");
      expect(head.className).toContain("pr-[6px]");
      // Row 2 header has no border-b in twoRowDesktop mode.
      const header = head.closest("header")!;
      expect(header.className).not.toContain("border-b");

      // Trigger ResizeObserver measure with narrow 170px width:
      // avail = 170 - 12 - 6 - 76 - 8 = 68px -> fits fewer than 6 squares, active h4 pinned.
      await waitFor(() => {
        expect(within(head).getByTestId("shell-host-more")).toBeInTheDocument();
      });
      // 1A host squares carry inline --rk-strip-bg and compact 16px/6px classes.
      const squaresRow = within(head).getByTestId("shell-host-squares");
      expect(squaresRow.style.getPropertyValue("--rk-strip-bg")).toMatch(/^#/);
      expect(squaresRow.className).toContain("rk-host-squares-compact");
      expect(squaresRow.className).toContain("gap-[6px]");
      const narrowSquares = within(head).getAllByTestId("shell-host-square");
      expect(narrowSquares.length).toBeLessThan(6);
      expect(narrowSquares.some((el) => el.getAttribute("data-host-id") === "h4" && el.getAttribute("aria-current") === "true")).toBe(true);

      // Widen sidebar-head to 340px (avail = 232px) -> all 6 squares fit, ●+N disappears.
      headWidth = 340;
      act(() => {
        for (const cb of observerCbs) cb([], {} as ResizeObserver);
      });
      await waitFor(() => {
        expect(within(head).getAllByTestId("shell-host-square")).toHaveLength(6);
      });
      expect(within(head).queryByTestId("shell-host-more")).toBeNull();

      // Hover an inactive square in SidebarHead -> peeks in Row 1 Nameplate.
      const inactive = within(head)
        .getAllByTestId("shell-host-square")
        .find((el) => el.getAttribute("data-host-id") === "h1")!;
      fireEvent.pointerEnter(inactive);
      expect(screen.getByTestId("shell-nameplate-name")).toHaveTextContent("→ alpha");
    } finally {
      if (origClientWidth) Object.defineProperty(HTMLElement.prototype, "clientWidth", origClientWidth);
      if (origOffsetWidth) Object.defineProperty(HTMLElement.prototype, "offsetWidth", origOffsetWidth);
      leftDiv.remove();
      toolDiv.remove();
    }
  });
});
