import { useAnnouncements } from "@/contexts/announcements-context";
import { buildAnnouncementActions, buildNoticeActions } from "@/lib/palette/announcements";
import { useEffect, useMemo, useState } from "react";
import { useMatches, useNavigate, useRouter } from "@tanstack/react-router";
import { useChromeDispatch, useChromeState } from "@/contexts/chrome-context";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import { useNewSheet } from "@/contexts/new-sheet-context";
import { useCurrentServerFromRoute, useOpenAIMCP, useSessionContext, useTailscale, useUpdateNotification } from "@/contexts/session-context";
import { useMajorUpdateConfirm } from "@/contexts/major-update-context";
import { useHealthCanonicalUrl } from "@/contexts/instance-name-context";
import type { TopBarSlot } from "@/contexts/top-bar-slot-context";
import { useAgentLinkNotice } from "@/hooks/use-agent-link-notice";
import { useWorkspaceFilter, useWorkFilterOpen } from "@/hooks/use-workspace-filter";
import { useIsMobile } from "@/hooks/use-is-mobile";
import { useUpdateCheck } from "@/hooks/use-update-check";
import { consumeUpdateWatchTarget } from "@/hooks/use-update-click";
import { useKeybindings } from "@/hooks/use-keybindings";
import { useShellServers } from "@/hooks/use-shell-servers";
import { useSidebarSectionVisible } from "@/hooks/use-sidebar-sections";
import { useStatusBarExpanded } from "@/hooks/use-status-bar-expanded";
import { buildStatusBarToggleAction } from "@/lib/palette/view";
import { useToast } from "@/components/toast";
import { deleteCron, getCron, getHopRepos, getSettingsEntries, muteCron, postSettings, restartOpenAIMCP, type CronEntry, type HopReposResponse } from "@/api/client";
import { useCloneHopWorkspace, useCreateWorkspace } from "@/hooks/use-create-workspace";
import type { PaletteAction } from "@/components/command-palette";
import { HELP_URL } from "@/components/global-chrome";
import { HELP_TOPICS, helpTopicActionId, helpTopicPaletteLabel, openHelpTopic } from "@/lib/help-topics";
import { withShortcutHints } from "@/lib/keybindings";
import { canChangeShellZoom, canCloseShellWindow, canNewShellWindow, canUseShellPrefs, changeShellZoom, closeShellWindow, isShell, listShellServers, newShellWindow, switchShellServer } from "@/lib/shell";
import { focusSidebarCurrentRow, toggleSidebarServerSection, useSidebarHostAvailable } from "@/lib/sidebar-events";
import { adjacentShellServer, HOST_MENU_OPEN_EVENT, HOST_STRIP_FOCUS_EVENT } from "@/lib/shell-strip";
import { buildNavActions, type NavMode } from "@/lib/palette/nav";
import { buildShellHostCycleActions } from "@/lib/palette/shell";
import { buildOperatorCheckNowAction, buildQuakeTerminalAction, buildQuakeTerminalActivityAction, buildQuakeTerminalCronAction, buildQuakeTerminalOpenOperatorsBoardAction, buildQuakeTerminalPinAction, buildQuakeTerminalResetSizeAction, buildQuakeTerminalTasksAction, buildOperatorStartAction } from "@/lib/palette/quake-terminal";
import { useQuakeDrawerTarget, useQuakeMachineState, useQuakePinned, useQuakeTerminalContext } from "@/lib/quake-terminal";
import { buildUpdateActions, buildMaintenanceActions, buildCheckActions } from "@/lib/palette/update";
import { buildVersionAction, displayVersion } from "@/lib/palette/version";
import { buildEasterEggActions } from "@/lib/palette/easter-eggs";
import { buildTelemetryActions, buildTelemetryDetailsAction, commitTelemetryPreference, onTelemetryPreferenceCommit, TELEMETRY_ENABLED_KEY } from "@/lib/palette/telemetry";
import { fire as fireScreenBreak } from "@/lib/screen-break-store";
import { copyToClipboard } from "@/lib/clipboard";
import { loadMachineAgentPresets } from "@/lib/agent-presets";
import { useMachineAgentPresets } from "@/hooks/use-machine-agent-presets";
import { requestPresetsIntent } from "@/lib/agent-presets-intent";
import { buildPresetSettingsActions } from "@/lib/palette/agent-presets-settings";
import { mcpEndpointUrl } from "@/lib/mcp-endpoint";
import { buildOpenAIMCPActions } from "@/lib/palette/openai-mcp";
import { buildRemoteActions } from "@/lib/palette/remote";
import { SETTINGS_PLACES, type SettingsAddressInput } from "@/lib/settings-address";
import { nextWorkspaceNameForRepo, requestWorkspaceLauncher } from "@/lib/workspace-launcher";

/**
 * Layout-level global palette groups (260811-239r) — built ONCE for the single
 * `CommandPalette` mounted in `AppLayout`, dissolving the seven "duplicated
 * from AppShell (DD-8)" blocks `board-page.tsx` used to carry (nav, terminal
 * font trio, refresh, help, shortcuts-overlay, settings, update/check/
 * maintenance/version). Composes the existing shared `lib/palette/*` builders
 * and decorates the result with `withShortcutHints` so every registered action
 * renders its effective chord (the same decoration AppShell applies to its
 * route list).
 *
 * The nav mode comes from the same deepest-first route-param walk `RootTopBar`
 * does (app.tsx): a `name` param means board, a `window` param terminal,
 * anything else (server route, host, not-found) falls to `"server"`, which
 * emits only the history pair + `Go: Host` — the palette-bearing superset for
 * a route with no board/window context.
 *
 * `Help: Keyboard Shortcuts` (id `shortcuts-overlay`) is the Shortcuts-tab
 * deep-link TOGGLE (260818-bncw): closed → open on Shortcuts; open on
 * Shortcuts → close; open on another tab → switch to Shortcuts. The
 * `shortcuts-overlay` chord resolves this entry's body through the merged
 * list, so chord and palette can never drift.
 */
function extractGlobalPaletteRouteKey(matches: ReadonlyArray<{ params?: unknown }>): string {
  let serverParam = "";
  let hasWindow = false;
  let boardParam = "";
  let hasBoard = false;
  for (let i = matches.length - 1; i >= 0; i--) {
    const p = (matches[i]?.params ?? {}) as { server?: string; window?: string; name?: string };
    if (!serverParam && typeof p.server === "string") serverParam = p.server;
    if (!hasWindow && typeof p.window === "string") hasWindow = true;
    if (!hasBoard && typeof p.name === "string") {
      boardParam = p.name;
      hasBoard = true;
    }
  }
  return `${hasBoard ? "1" : "0"}\0${hasWindow ? "1" : "0"}\0${serverParam}\0${boardParam}`;
}

function extractWindowParamFromMatches(
  matches: ReadonlyArray<{ params?: unknown }> | undefined,
): string | undefined {
  if (!matches) return undefined;
  for (let i = matches.length - 1; i >= 0; i--) {
    const p = (matches[i]?.params ?? {}) as { window?: string };
    if (typeof p.window === "string") return p.window;
  }
  return undefined;
}

export function useGlobalPaletteActions(
  paletteOpen = false,
  slot?: TopBarSlot | (() => TopBarSlot),
  focusedPaneServer?: string,
): PaletteAction[] {
  const {
    openHelp, preview, dismissPreview, older, newer, notice, noticeExpanded, toggleNoticeDetails, dismissNotice,
    noticeSettingsHref, followNoticeLink,
  } = useAnnouncements();
  const announcementActions = useMemo(
    () => buildAnnouncementActions(openHelp, preview ? dismissPreview : undefined, older, newer),
    [openHelp, preview, dismissPreview, older, newer],
  );
  // The notice strip's own controls (Constitution V): listed only while a
  // compiled notice is undismissed, and mirroring the strip's state.
  const noticeActions = useMemo(
    () => buildNoticeActions(
      Boolean(notice),
      noticeExpanded,
      toggleNoticeDetails,
      dismissNotice,
      noticeSettingsHref ? () => followNoticeLink(noticeSettingsHref) : undefined,
    ),
    [notice, noticeExpanded, toggleNoticeDetails, dismissNotice, noticeSettingsHref, followNoticeLink],
  );
  const rawRouteKey = useMatches({
    select: (matches) => extractGlobalPaletteRouteKey(matches),
  });
  const router = useRouter();
  const navigate = useNavigate();
  const { increaseTerminalFont, decreaseTerminalFont, resetTerminalFont, setSidebarOpen } = useChromeDispatch();
  const { sidebarOpen } = useChromeState();
  const {
    isOpen: settingsOpen,
    activeTab: settingsTab,
    openSettings,
    closeSettings,
  } = useSettingsDialog();
  const { addToast } = useToast();
  const { openNewSheet } = useNewSheet();
  const { servers: sessionServers } = useSessionContext();
  const { byAction: bindingByAction, host: bindingHost } = useKeybindings();
  const [hopData, setHopData] = useState<HopReposResponse>({ status: "missing", repos: [] });

  useEffect(() => {
    if (typeof getHopRepos !== "function") return;
    let cancelled = false;
    void getHopRepos()
      .then((res) => {
        if (!cancelled) setHopData(res);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [paletteOpen]);

  // Walk matches deepest-first for route params — the same walk
  // `useTopBarMode` does (param names are unique across the route tree, so
  // their presence determines the mode). Kept separate because the nav arms
  // differ: no not-found override, and the host route (no params) resolves to
  // the `"server"` arm (history pair + `Go: Host` only).
  const routeKey = Array.isArray(rawRouteKey)
    ? extractGlobalPaletteRouteKey(rawRouteKey)
    : rawRouteKey;
  const [hasBoardStr, hasWindowStr, serverStr, boardStr] = routeKey.split("\0");
  const serverParam = serverStr || undefined;
  const hasWindowParam = hasWindowStr === "1";
  const boardParam = hasBoardStr === "1" ? boardStr : undefined;
  const mockedWindowParam = Array.isArray(rawRouteKey)
    ? extractWindowParamFromMatches(rawRouteKey)
    : undefined;
  const getCurrentWindowParam = () =>
    mockedWindowParam ?? extractWindowParamFromMatches(router?.state?.matches);
  const navMode: NavMode =
    boardParam !== undefined ? "board" : hasWindowParam ? "terminal" : "server";
  const navServer = navMode === "terminal" ? (serverParam ?? "") : "";
  const agentLinkEntry = useAgentLinkNotice(serverParam, getCurrentWindowParam, slot);

  // Navigation actions (260714-uco1) — palette parity (Constitution V) for the
  // top-bar history arrows + hierarchy dropdown, from the pure
  // `buildNavActions` (lib/palette/nav.ts). In board mode `server` is "" —
  // board mode never emits `Go: tmux Server` (its gate is
  // `mode === "terminal" && server`), so `onTmuxServer` is an unreachable
  // no-op there.
  const navActions: PaletteAction[] = useMemo(
    () =>
      buildNavActions(navMode, navServer, {
        onBack: () => router.history.back(),
        onForward: () => router.history.forward(),
        onTmuxServer: () => navigate({ to: "/$server", params: { server: navServer } }),
        onHost: () => navigate({ to: "/" }),
      }),
    [navMode, navServer, router, navigate],
  );

  // Terminal font-size actions. The chord hint (⌥⌘= / ⌥⌘− / ⌥⌘0 on mac) comes
  // from the registry through `withShortcutHints`; ⌘= / ⌘− / ⌘0 stay the native
  // whole-app zoom. Global setting → applies to every live terminal (the
  // board's panes are live terminals too).
  const terminalFontActions: PaletteAction[] = useMemo(
    () => [
      { id: "terminal-font-increase", label: "Increase terminal font", onSelect: increaseTerminalFont },
      { id: "terminal-font-decrease", label: "Decrease terminal font", onSelect: decreaseTerminalFont },
      { id: "terminal-font-reset", label: "Reset terminal font", onSelect: resetTerminalFont },
    ],
    [increaseTerminalFont, decreaseTerminalFont, resetTerminalFont],
  );

  // Ungated full-page reload — meaningful on every route (a keyboard-reachable
  // recovery affordance, constitution V; the board is the core degraded-relay
  // recovery scenario). Ex AppShell's `viewActions` / the board's
  // `refreshEntry` (both DD-8).
  const refreshEntry: PaletteAction = useMemo(
    () => ({
      id: "refresh-page",
      label: "View: Refresh Page",
      onSelect: () => window.location.reload(),
    }),
    [],
  );

  // Help docs — route-agnostic (the top-bar overflow menu's Help row shares
  // this URL, 260812-d1at).
  // Shares the HELP_URL exported from `global-chrome.tsx` so the URL can never
  // drift from the footer. Ex AppShell's `configActions` / the board's
  // `helpEntry` (both DD-8).
  const helpEntry: PaletteAction = useMemo(
    () => ({
      id: "help-documentation",
      label: "Help: Documentation",
      onSelect: () => window.open(HELP_URL, "_blank", "noopener,noreferrer"),
    }),
    [],
  );

  // The shortcuts surface (260730-g40a) — the settings dialog's Shortcuts tab
  // since 260818-bncw. The id doubles as the registry actionId, so the
  // effective-chord hint (⌘/ on macOS, ⇧Ctrl+/ on win/linux) renders on this
  // entry AND the chord resolves through this entry's `onSelect` (the
  // fromPalette convention). Per-binding TOGGLE semantics, refined for tabs:
  // closed → open on Shortcuts; open on Shortcuts → close; open on another
  // tab → switch to Shortcuts (never close — the user asked for shortcuts).
  const shortcutsEntry: PaletteAction = useMemo(
    () => ({
      id: "shortcuts-overlay",
      label: "Help: Keyboard Shortcuts",
      onSelect: () => {
        if (settingsOpen && settingsTab === "shortcuts") closeSettings();
        else openSettings(SETTINGS_PLACES.shortcuts);
      },
    }),
    [settingsOpen, settingsTab, openSettings, closeSettings],
  );

  // Help topics — one `Help: <topic>` twin per curated docs page, so the
  // chevron menu's Help topic rows are palette-reachable (Constitution V).
  // Route-agnostic: `openHelpTopic` opens in the current window's web tile
  // when a shell claims the event, else in a browser tab. No chords.
  const helpTopicActions: PaletteAction[] = useMemo(
    () =>
      HELP_TOPICS.map((topic) => ({
        id: helpTopicActionId(topic),
        label: helpTopicPaletteLabel(topic),
        onSelect: () => openHelpTopic(topic),
      })),
    [],
  );

  // Settings dialog (o7q8): the palette is the primary keyboard path. The
  // dialog mounts once in AppLayout; `Settings: Open` is a PURE OPENER —
  // tab-less `openSettings()` lands General when closed and is a
  // tab-preserving no-op when open (260801-mqim: re-fire never closes, never
  // yanks the tab). `Settings: Appearance` (260818-bncw) is the per-tab
  // deep-link; the Shortcuts tab's entry is `Help: Keyboard Shortcuts` above
  // (one action per intent — no duplicate `Settings: Shortcuts`).
  const settingsEntry: PaletteAction = useMemo(
    () => ({ id: "settings-open", label: "Settings: Open", onSelect: () => openSettings() }),
    [openSettings],
  );
  const settingsAppearanceEntry: PaletteAction = useMemo(
    () => ({
      id: "settings-appearance",
      label: "Settings: Appearance",
      onSelect: () => openSettings(SETTINGS_PLACES.appearance),
    }),
    [openSettings],
  );
  const settingsAgentsEntry: PaletteAction = useMemo(
    () => ({
      id: "settings-agents",
      label: "Settings: Agents",
      onSelect: () => openSettings(SETTINGS_PLACES.agents),
    }),
    [openSettings],
  );
  // The preset entries need gig: without it the Agents tab shows only the
  // install line, so there is no select or section to open.
  const gigPresetsAvailable = useMachineAgentPresets() !== undefined;
  // `Settings: Agent preset…` opens the Agents tab and focuses the preset
  // dropdown once the panel has loaded. It fetches nothing itself — the panel's
  // own mount fetch supplies the preset list.
  const settingsAgentPresetEntries: PaletteAction[] = useMemo(
    () =>
      gigPresetsAvailable
        ? [
            {
              id: "settings-agent-preset",
              label: "Settings: Agent preset…",
              onSelect: () => openSettings(SETTINGS_PLACES.agentDefault),
            },
          ]
        : [],
    [openSettings, gigPresetsAvailable],
  );
  // Settings > Agents handles preset actions and the model refresh after navigation.
  const settingsPresetEntries: PaletteAction[] = useMemo(
    () =>
      buildPresetSettingsActions({
        open: (address, intent) => {
          openSettings(address);
          if (intent) requestPresetsIntent(intent);
        },
        load: loadMachineAgentPresets,
        available: gigPresetsAvailable,
      }),
    [openSettings, gigPresetsAvailable],
  );
  const settingsAllEntry: PaletteAction = useMemo(
    () => ({
      id: "settings-all",
      label: "Settings: All",
      onSelect: () => openSettings(SETTINGS_PLACES.all),
    }),
    [openSettings],
  );
  const stripSettingsAvailable = isShell() && canUseShellPrefs();
  const settingsPlaceEntries: PaletteAction[] = useMemo(() => {
    const entries: { id: string; label: string; address: SettingsAddressInput }[] = [
      { id: "settings-theme", label: "Settings: Theme", address: SETTINGS_PLACES.theme },
      { id: "settings-host-color", label: "Settings: Host color", address: SETTINGS_PLACES.hostColor },
      { id: "settings-zoom", label: "Settings: Zoom", address: SETTINGS_PLACES.zoom },
      { id: "settings-terminal-font", label: "Settings: Terminal font", address: SETTINGS_PLACES.terminalFont },
      { id: "settings-autostart", label: "Settings: Daemon autostart", address: SETTINGS_PLACES.autostart },
      { id: "settings-ssh-host", label: "Settings: SSH host", address: SETTINGS_PLACES.sshHost },
    ];
    if (stripSettingsAvailable) {
      entries.push({ id: "settings-strip", label: "Settings: Strip appearance", address: SETTINGS_PLACES.strip });
    }
    return entries.map((entry) => ({
      id: entry.id,
      label: entry.label,
      onSelect: () => openSettings(entry.address),
    }));
  }, [openSettings, stripSettingsAvailable]);

  const tailscaleSignal = useTailscale();
  const healthCanonicalUrl = useHealthCanonicalUrl();
  const remoteCanonicalUrl =
    tailscaleSignal !== null ? (tailscaleSignal.canonicalUrl || null) : healthCanonicalUrl;
  const remoteActions: PaletteAction[] = useMemo(
    () =>
      buildRemoteActions({
        canonicalUrl: remoteCanonicalUrl,
        onOpenSettings: () => openSettings(SETTINGS_PLACES.hosts),
        onCopyCanonicalUrl: (url) => {
          void copyToClipboard(url).then((ok) => {
            addToast(ok ? "Canonical URL copied" : "Copy failed", ok ? "info" : "error");
          });
        },
      }),
    [remoteCanonicalUrl, openSettings, addToast],
  );

  // Sidebar section-visibility toggles (iha5 R6) + WORK filter toggle — the
  // keyboard recovery path for the section rail and WORK header (Constitution V).
  const [boardsVisible, setBoardsVisible] = useSidebarSectionVisible("boards");
  const [workFilterOpen, setWorkFilterOpen] = useWorkFilterOpen();
  const [paneVisible, setPaneVisible] = useSidebarSectionVisible("pane");
  const [hostVisible, setHostVisible] = useSidebarSectionVisible("host");
  const panelActions: PaletteAction[] = useMemo(
    () => [
      { id: "panel-toggle-boards", label: "Panel: Toggle Boards", onSelect: () => setBoardsVisible(!boardsVisible) },
      { id: "work-toggle-filter", label: "Work: Toggle workspace filter", onSelect: () => setWorkFilterOpen(!workFilterOpen) },
      { id: "panel-toggle-pane", label: "Panel: Toggle Pane", onSelect: () => setPaneVisible(!paneVisible) },
      { id: "panel-toggle-host", label: "Panel: Toggle Host", onSelect: () => setHostVisible(!hostVisible) },
    ],
    [boardsVisible, setBoardsVisible, workFilterOpen, setWorkFilterOpen, paneVisible, setPaneVisible, hostVisible, setHostVisible],
  );

  // Cron entry actions (wuiu R14) — the keyboard-first mute/delete path for
  // the current server's cron entries (the Cron segment's entry detail sheet
  // is the pointer path). The entry list is fetched on server change and patched
  // locally from each mutation's own outcome — the hook lives outside the
  // per-server SSE slice plumbing, so it does not re-fetch on ticks. Both
  // actions pick ONE entry through the optionPicker sub-step (the palette's
  // only entity-selection primitive, used here single-select) and render
  // disabled (never hidden) when the server has no entries.
  const routeServer = useCurrentServerFromRoute();
  const [cronEntries, setCronEntries] = useState<CronEntry[]>([]);
  useEffect(() => {
    if (!routeServer) {
      setCronEntries([]);
      return;
    }
    let cancelled = false;
    // Clear before the fetch so a server switch never briefly offers the
    // previous server's entries (their ids would 404 under the new server).
    setCronEntries([]);
    getCron(routeServer)
      .then(({ entries: list }) => {
        if (!cancelled) setCronEntries(list);
      })
      .catch(() => {
        if (!cancelled) setCronEntries([]);
      });
    return () => {
      cancelled = true;
    };
  }, [routeServer]);
  const cronOptions = useMemo(
    () => cronEntries.map((e) => ({ key: e.id, label: e.name ?? e.id })),
    [cronEntries],
  );
  const cronActions: PaletteAction[] = useMemo(
    () => [
      {
        id: "cron-mute-entry",
        label: "Cron: mute…",
        disabled: cronEntries.length === 0,
        optionPicker: {
          options: cronOptions,
          placeholder: "Pick entry to mute — Space toggle · Enter apply",
          onApply: (keys) => {
            const id = keys[0];
            if (!id || !routeServer) return;
            void muteCron(routeServer, id, true)
              .then(() =>
                setCronEntries((prev) => prev.map((e) => (e.id === id ? { ...e, muted: true } : e))),
              )
              .catch((err: unknown) =>
                addToast(err instanceof Error ? err.message : "Mute failed", "error"),
              );
          },
        },
        onSelect: () => {},
      },
      {
        id: "cron-delete-entry",
        label: "Cron: delete…",
        disabled: cronEntries.length === 0,
        optionPicker: {
          options: cronOptions,
          placeholder: "Pick entry to delete — Space toggle · Enter apply",
          onApply: (keys) => {
            const id = keys[0];
            if (!id || !routeServer) return;
            void deleteCron(routeServer, id)
              .then(() => setCronEntries((prev) => prev.filter((e) => e.id !== id)))
              .catch((err: unknown) =>
                addToast(err instanceof Error ? err.message : "Delete failed", "error"),
              );
          },
        },
        onSelect: () => {},
      },
    ],
    [cronEntries.length, cronOptions, routeServer, addToast],
  );

  // Sidebar entries — layout-global because the sidebar exists on every
  // route Shell mounts. `Sidebar: Toggle` is the PLAIN visibility toggle;
  // its id IS the `sidebar-toggle` registry actionId, so `withShortcutHints`
  // decorates it with the effective ⌘B / ⇧Ctrl+B. `Sidebar: Focus` is the
  // show+focus arm: open if hidden, then focus the current row through the
  // `sidebar-events` registry seam (no sidebar mounted → the focuser slot is
  // empty and nothing happens). The hide+return arm stays chord-only — a
  // palette selection has already left the sidebar, so there is no sidebar
  // focus to return from.
  const sidebarActions: PaletteAction[] = useMemo(
    () => [
      {
        id: "sidebar-toggle",
        label: "Sidebar: Toggle",
        onSelect: () => setSidebarOpen(!sidebarOpen),
      },
      {
        id: "sidebar-focus",
        label: "Sidebar: Focus",
        onSelect: () => {
          if (!sidebarOpen) {
            setSidebarOpen(true);
            // The row focuser registers on the sidebar's mount — defer past
            // the commit (the chord handler's rAF precedent).
            requestAnimationFrame(() => focusSidebarCurrentRow());
            return;
          }
          focusSidebarCurrentRow();
        },
      },
    ],
    [sidebarOpen, setSidebarOpen],
  );

  // Quake terminal — the pull-down operator overlay's palette registration
  // (Constitution V: the palette is the action registry of record and the
  // guaranteed fallback where a browser eats the chord). Always listed: a
  // server without an operator window is answered by the quake terminal's own hint
  // line, not by hiding the opener. The id IS the registry actionId, so the
  // effective ⌘J/⇧Ctrl+J hint attaches and the chord resolves this same
  // toggle seam.
  const quakeTerminalEntry: PaletteAction = useMemo(() => buildQuakeTerminalAction(), []);
  // The cron-segment twin — always listed: cron needs no operator, so the
  // desktop drawer renders the segment whenever a server resolves, and on
  // mobile an operator-less server lands on the tmux Server page's Cron
  // section instead of the operator route.
  const quakeTerminalCronEntry: PaletteAction = useMemo(
    () => buildQuakeTerminalCronAction(),
    [],
  );
  // The Tasks twin — same always-listed gating: an operator-less
  // server is answered by the segment's hint line, not by hiding the entry.
  const quakeTerminalTasksEntry: PaletteAction = useMemo(
    () => buildQuakeTerminalTasksAction(),
    [],
  );
  // The Activity twin — same always-listed gating as Tasks.
  const quakeTerminalActivityEntry: PaletteAction = useMemo(
    () => buildQuakeTerminalActivityAction(),
    [],
  );
  // The resize reset — the palette twin of the grips' double-click; a plain
  // store write, always listed (inert where no drawer renders).
  const quakeTerminalResetSizeEntry: PaletteAction = useMemo(
    () => buildQuakeTerminalResetSizeAction(),
    [],
  );
  // The pin — listed only while the desktop machine is `open` (degrade to
  // absent: pinning a closed drawer is meaningless, and the pin slot resets
  // at rest). The label toggles on the pin slot.
  const quakeMachine = useQuakeMachineState();
  const quakePinned = useQuakePinned();
  const quakeTerminalPinEntry: PaletteAction = useMemo(
    () => buildQuakeTerminalPinAction(quakePinned),
    [quakePinned],
  );
  const drawerTarget = useQuakeDrawerTarget();
  const openOperatorsBoardEntry: PaletteAction | null = useMemo(
    () => drawerTarget ? buildQuakeTerminalOpenOperatorsBoardAction(drawerTarget, navigate) : null,
    [drawerTarget, navigate],
  );
  // Start operator — listed only while the resolved server has NO operator
  // window (degrade to absent, never disabled), on both form factors: it is
  // the mobile Start path (no drawer exists there). Success (or a racing
  // 409 carrying the window) navigates to the operator window's route — the
  // palette has no drawer to retarget. The POST carries the viewed window
  // when the Terminal route's server is the one being started, so the
  // operator opens where the user is.
  const quakeCtx = useQuakeTerminalContext();
  const operatorStartEntry: PaletteAction | null = useMemo(
    () =>
      quakeCtx.server && !quakeCtx.target
        ? buildOperatorStartAction(
            quakeCtx.server,
            () =>
              hasWindowParam && serverParam === quakeCtx.server
                ? getCurrentWindowParam()
                : undefined,
            (result) =>
              void navigate({
                to: "/$server/$window",
                params: { server: result.server, window: result.windowId },
              }),
            (message) => addToast(message, "error"),
          )
        : null,
    [quakeCtx.server, quakeCtx.target, serverParam, hasWindowParam, navigate, addToast, router, mockedWindowParam],
  );

  // Check now — the Activity header button's palette twin, listed whenever a
  // server resolves (the operator loop needs no operator window).
  const operatorCheckNowEntry: PaletteAction | null = useMemo(
    () =>
      quakeCtx.server
        ? buildOperatorCheckNowAction(
            quakeCtx.server,
            () => addToast("Check queued", "info"),
            (message) => addToast(message, "error"),
          )
        : null,
    [quakeCtx.server, addToast],
  );

  // Host strip actions — reach the desktop-shell titlebar strip through
  // document CustomEvent seams (the strip mounts in AppLayout, out of this
  // hook's reach). The ids ARE the `host-strip-focus` / `host-menu-open`
  // registry actionIds, so the effective ⇧⌘H/⇧Ctrl+H hint renders on the
  // focus row (the menu is palette-only, keyless by default). Gated on a
  // non-empty bridge list — the same non-empty condition as the strip's own
  // squares (`stripSwitcherEnabled`); `useShellServers` resolves [] in a plain
  // browser and on older shells, so no separate isShell() pre-check.
  const shellServers = useShellServers();
  const hostMenuActions: PaletteAction[] = useMemo(
    () => [
      ...(shellServers.length > 0
        ? [
            {
              id: "host-strip-focus",
              label: "Host: Focus Squares",
              onSelect: () => document.dispatchEvent(new CustomEvent(HOST_STRIP_FOCUS_EVENT)),
            },
            {
              id: "host-menu-open",
              label: "Host: Switcher",
              onSelect: () => document.dispatchEvent(new CustomEvent(HOST_MENU_OPEN_EVENT)),
            },
          ]
        : []),
      {
        id: "host-change-color",
        label: "Host: Change Color…",
        onSelect: () => openSettings(SETTINGS_PLACES.hostColor),
      },
      {
        id: "host-edit",
        label: "Host: Edit…",
        onSelect: () => openSettings(SETTINGS_PLACES.hostsList),
      },
      {
        id: "host-remove",
        label: "Host: Remove…",
        onSelect: () => openSettings(SETTINGS_PLACES.hostsList),
      },
    ],
    [shellServers, openSettings],
  );

  // Host: Previous / Next — palette parity for the shell's cycle accelerators.
  // The target resolves from a FRESH list at select time: `useShellServers` is
  // a mount-time snapshot and the view survives warm switches, while squares
  // can be reordered since — a stale order would step to the wrong neighbour.
  const hostCycleActions: PaletteAction[] = useMemo(
    () =>
      buildShellHostCycleActions(shellServers, bindingHost.platform, (direction) => {
        void listShellServers().then(async (list) => {
          const target = list ? adjacentShellServer(list, direction) : null;
          if (!target) return;
          if (!(await switchShellServer(target.id))) addToast("Host switch failed", "error");
        });
      }),
    [shellServers, bindingHost.platform, addToast],
  );

  // Update actions — keyboard-first parity (Constitution V) for the top-bar
  // update chip. Gated on a qualifying pending update (dev version suppressed).
  // Only the Dismiss action remains here (mirroring the chip's `✕` for
  // keyboard users; it deliberately IGNORES chip dismissal — the palette is
  // deliberate discovery). `HexoKit: Update Now` (maintenanceActions) is THE
  // single update action, and version detail lives in the check-result toasts
  // + chip summary. Below `sm` the top-bar cluster is hidden, so the palette
  // is a phone user's only update surface — layout-level so boards get it too.
  const {
    qualifies: updateQualifies,
    tools: updateTools,
    dismissUpdate,
    daemonVersion,
    brew,
    forceUpdateNow,
    restartNow,
    majorHexokitUpdate,
  } = useUpdateNotification();
  const confirmMajor = useMajorUpdateConfirm();
  const updateActions: PaletteAction[] = useMemo(
    () => buildUpdateActions(updateQualifies, updateTools, dismissUpdate),
    [updateQualifies, updateTools, dismissUpdate],
  );

  // Check actions — the two on-demand check commands (`HexoKit: Check for
  // Updates` / `… (incl. patches)`). One POST /api/updates/check, client-side
  // filtering, single result toast (shared flow: useUpdateCheck). Dev-gated
  // inside buildCheckActions, same pattern as the maintenance entries.
  const { runUpdateCheck } = useUpdateCheck();
  const checkActions: PaletteAction[] = useMemo(
    () =>
      buildCheckActions(
        daemonVersion,
        () => runUpdateCheck(false),
        () => runUpdateCheck(true),
      ),
    [daemonVersion, runUpdateCheck],
  );

  // Maintenance actions — palette-only force-update / restart (Constitution V).
  // Always available (independent of the qualifying-update gate): force update
  // reaches patch releases; restart bounces a wedged daemon without SSH. Both
  // fire immediately (no confirmation) — the SSE drop + boot/version reload IS
  // the feedback; failures land in ~/.local/state/hexokit/logs and a toast.
  // Dev-gated + (for force) brew-gated inside buildMaintenanceActions.
  const maintenanceActions: PaletteAction[] = useMemo(
    () =>
      buildMaintenanceActions(
        brew,
        daemonVersion,
        () => {
          if (majorHexokitUpdate) {
            if (!confirmMajor) return;
            void confirmMajor.request(majorHexokitUpdate).then((confirmed) => {
              if (!confirmed) return;
              void forceUpdateNow({ allowMajor: true })
                .then((result) => consumeUpdateWatchTarget(result, navigate, addToast))
                .catch((err: unknown) =>
                  addToast(err instanceof Error ? err.message : "Update failed", "error"),
                );
            });
            return;
          }
          void forceUpdateNow()
            .then((result) => consumeUpdateWatchTarget(result, navigate, addToast))
            .catch((err: unknown) =>
              addToast(err instanceof Error ? err.message : "Update failed", "error"),
            );
        },
        () => {
          // Restart shares the identical watch affordance (no special-casing):
          // the post-restart reload discards the toast harmlessly.
          void restartNow()
            .then((result) => consumeUpdateWatchTarget(result, navigate, addToast))
            .catch((err: unknown) =>
              addToast(err instanceof Error ? err.message : "Restart failed", "error"),
            );
        },
      ),
    [brew, daemonVersion, majorHexokitUpdate, confirmMajor, forceUpdateNow, restartNow, addToast, navigate],
  );

  // Version palette entry — surfaces the running version and copies it on
  // select (useful for bug reports). Shown whenever `daemonVersion` is known,
  // INCLUDING the `dev` sentinel (pure display, unlike the dev-gated
  // update/restart actions above). What-you-see-is-what-you-copy: the copied
  // string is the displayed form. Success → info toast, failure → error toast.
  const versionActions: PaletteAction[] = useMemo(
    () =>
      buildVersionAction(daemonVersion, () => {
        if (!daemonVersion) return;
        void copyToClipboard(displayVersion(daemonVersion)).then((ok) => {
          addToast(ok ? "Version copied" : "Copy failed", ok ? "info" : "error");
        });
      }),
    [daemonVersion, addToast],
  );

  // MCP endpoint copy — palette parity for the Settings → General row's Copy
  // button. Layout-global because the Settings dialog (and so the button)
  // mounts on every route; the value is the page origin + /mcp.
  const mcpEndpointEntry: PaletteAction = useMemo(
    () => ({
      id: "copy-mcp-endpoint",
      label: "Copy: MCP Endpoint",
      onSelect: () => {
        void copyToClipboard(mcpEndpointUrl()).then((ok) => {
          addToast(ok ? "MCP endpoint copied" : "Copy failed", ok ? "info" : "error");
        });
      },
    }),
    [addToast],
  );

  // ChatGPT connector on/off/restart: palette parity for the Settings →
  // General connector rows (Constitution V). Layout-global like the MCP
  // endpoint copy: the connector is host-wide, not per route.
  const openAIMCP = useOpenAIMCP();
  const openAIMCPActions: PaletteAction[] = useMemo(() => {
    const toastError = (err: unknown, fallback: string) =>
      addToast(err instanceof Error && err.message ? err.message : fallback, "error");
    return buildOpenAIMCPActions({
      signal: openAIMCP,
      onTurnOn: () => {
        void postSettings({ "openai_mcp.enabled": true }).catch((err: unknown) => toastError(err, "Failed to save"));
      },
      onTurnOff: () => {
        void postSettings({ "openai_mcp.enabled": false }).catch((err: unknown) => toastError(err, "Failed to save"));
      },
      onRestart: () => {
        void restartOpenAIMCP()
          .then((res) => {
            if (!res.ok) addToast("The ChatGPT connector is off", "info");
          })
          .catch((err: unknown) => toastError(err, "Restart failed"));
      },
      onSettings: () => openSettings(SETTINGS_PLACES.openaiMcp),
    });
  }, [openAIMCP, addToast, openSettings]);

  // App-window pair (260820-lfla) — the SPA-side claims on ⌘N (new app
  // window) and ⇧⌘W (close app window) inside the mac desktop shell, riding
  // the `windows` bridge group (shell:new-window / shell:close-window). The
  // ids ARE the registry actionIds, so the effective-chord hints attach and
  // the chords resolve through these bodies (the fromPalette convention).
  // Gated on the bridge invokers' presence — the group is absent in a plain
  // browser and on older shells, and `close` is additive on top of
  // `newWindow`, so each entry follows its own capability.
  const appWindowActions: PaletteAction[] = useMemo(
    () => [
      ...(canNewShellWindow()
        ? [
            {
              id: "new-app-window",
              label: "App: New Window",
              onSelect: () => void newShellWindow(),
            },
          ]
        : []),
      ...(canCloseShellWindow()
        ? [
            {
              id: "close-app-window",
              label: "App: Close Window",
              onSelect: () => void closeShellWindow(),
            },
          ]
        : []),
    ],
    [],
  );

  // App zoom (the desktop shell's whole-window zoom) — palette parity for the
  // menu and Settings steppers, gated on `view.change`: a browser owns its own
  // zoom and an older shell lacks the bridge method.
  const appZoomActions: PaletteAction[] = useMemo(
    () =>
      canChangeShellZoom()
        ? [
            { id: "app-zoom-in", label: "App zoom in", onSelect: () => void changeShellZoom("in") },
            { id: "app-zoom-out", label: "App zoom out", onSelect: () => void changeShellZoom("out") },
            { id: "app-zoom-reset", label: "Reset app zoom", onSelect: () => void changeShellZoom("reset") },
          ]
        : [],
    [],
  );

  // Screen-break Easter eggs — the two one-shot eggs, global on every
  // route. Palette fires are `force` (never rate limited, never persisted);
  // the store's environmental gates (reduced motion, < 640 px, in-flight) are
  // the only silent no-ops. No chord — the palette IS the chord.
  const easterEggActions: PaletteAction[] = useMemo(() => buildEasterEggActions(fireScreenBreak), []);

  const [telemetryEnabled, setTelemetryEnabled] = useState<boolean>();
  useEffect(() => {
    if (!paletteOpen) {
      setTelemetryEnabled(undefined);
      return;
    }
    // Read on open so a CLI or Settings write can change the next action.
    let alive = true;
    let committed = false;
    const unsubscribe = onTelemetryPreferenceCommit((enabled) => {
      committed = true;
      setTelemetryEnabled(enabled);
    });
    void getSettingsEntries().then((entries) => {
      const value = entries.find((entry) => entry.key === TELEMETRY_ENABLED_KEY)?.value;
      if (alive && !committed && typeof value === "boolean") setTelemetryEnabled(value);
    }).catch(() => {});
    return () => { alive = false; unsubscribe(); };
  }, [paletteOpen]);
  const telemetryActions = useMemo(
    () => buildTelemetryActions(telemetryEnabled, (enabled) => {
      void commitTelemetryPreference(enabled).catch((error: unknown) => {
        addToast(error instanceof Error ? error.message : "Failed to change telemetry", "error");
      });
    }),
    [telemetryEnabled, addToast],
  );
  const telemetryDetailsAction = useMemo(() => buildTelemetryDetailsAction(), []);

  // Workspace overview + fold entries — global because the GROUPS headers
  // they mirror render on every Shell route (the board included).
  // `Overview` is the header name's path to any server's `/$server`;
  // `Fold/Unfold` is the header chevron's, listed only where workspace headers
  // actually render: the rendered page can host the sidebar and 2+ workspaces
  // are visible (`showWorkspaceHeaders` is true).
  const { servers: workspaceServers } = useSessionContext();
  const resolvedFocusedServer =
    focusedPaneServer ?? (typeof slot === "function" ? undefined : slot?.focusedPane?.server);
  const {
    isAll: isAllWorkspaces,
    showWorkspaceHeaders,
    selectAll: selectAllWorkspaces,
    selectCurrentOnly: selectCurrentWorkspaceOnly,
  } = useWorkspaceFilter({
    servers: workspaceServers,
    currentServer: routeServer,
    focusedServer: resolvedFocusedServer,
  });
  const sidebarCanMount = useSidebarHostAvailable();
  const isMobile = useIsMobile();
  const [statusBarExpanded, setStatusBarExpanded] = useStatusBarExpanded();
  const statusBarToggleEntry: PaletteAction | null = useMemo(
    () =>
      isMobile
        ? null
        : buildStatusBarToggleAction(statusBarExpanded, () => setStatusBarExpanded(!statusBarExpanded)),
    [isMobile, statusBarExpanded, setStatusBarExpanded],
  );
  const sessionsScopeToggleEntry: PaletteAction = useMemo(
    () => ({
      id: "sessions-scope-toggle",
      label: isAllWorkspaces
        ? "Work: Show current workspace only"
        : "Work: Show all workspaces",
      onSelect: () => (isAllWorkspaces ? selectCurrentWorkspaceOnly() : selectAllWorkspaces()),
    }),
    [isAllWorkspaces, selectAllWorkspaces, selectCurrentWorkspaceOnly],
  );
  const workspaceHeaderActions: PaletteAction[] = useMemo(() => {
    const foldable = sidebarCanMount && showWorkspaceHeaders;
    return workspaceServers.flatMap(({ name }) => [
      {
        id: `overview-server-${name}`,
        label: `Workspace: Overview ${name}`,
        onSelect: () => {
          if (name !== serverParam || hasWindowParam) {
            navigate({ to: "/$server", params: { server: name } });
          }
          // The drawer covers the page on mobile; the overview is the point.
          if (isMobile) setSidebarOpen(false);
        },
      },
      ...(foldable
        ? [
            {
              id: `fold-server-${name}`,
              label: `Workspace: Fold/Unfold ${name} groups`,
              onSelect: () => {
                if (toggleSidebarServerSection(name)) return;
                // Sidebar hidden: show it, then toggle once it has mounted.
                setSidebarOpen(true);
                requestAnimationFrame(() => toggleSidebarServerSection(name));
              },
            },
          ]
        : []),
    ]);
  }, [workspaceServers, showWorkspaceHeaders, sidebarCanMount, isMobile, serverParam, hasWindowParam, navigate, setSidebarOpen]);

  // `Workspace: Create` is global, not route-scoped: the Host page and the
  // board have no AppShell to register it, and `+ New ▾`'s `Workspaces & repos…`
  // row and the host `+ Workspace` button resolve it by id on every route.
  // Desktop opens the superpowered WorkspaceLauncherOverlay directly; mobile
  // falls back to NewSheet at Workspace level.
  const createServerEntry: PaletteAction = useMemo(
    () => ({
      id: "create-server",
      label: "Workspace: Create",
      onSelect: () => {
        if (isMobile) openNewSheet({ level: "workspace" });
        else requestWorkspaceLauncher();
      },
    }),
    [isMobile, openNewSheet],
  );

  const workspaceLauncherEntry: PaletteAction = useMemo(
    () => ({
      id: "workspace-launcher-open",
      label: "Workspace: New Launcher",
      description: "hop repos & containers",
      onSelect: () => requestWorkspaceLauncher(),
    }),
    [],
  );

  const createWorkspace = useCreateWorkspace();
  const cloneHopWorkspace = useCloneHopWorkspace();
  const hopActions: PaletteAction[] = useMemo(() => {
    if (hopData.status === "missing") return [];
    const actions: PaletteAction[] = [];
    const existingServerNames = sessionServers.map((s) => s.name);

    if (hopData.status === "ready") {
      actions.push({
        id: "hop-open-repo",
        label: "Hop: Open Repo…",
        subList: {
          placeholder: "Pick a hop repo — Enter creates a new workspace",
          rows: async () => {
            const res = typeof getHopRepos === "function" ? await getHopRepos() : hopData;
            return res.repos.map((repo) => ({
              id: `hop-repo-${repo.name}`,
              label: repo.name,
              description: `${repo.group}${repo.cloned ? "" : " · not cloned"}`,
              onSelect: () => {
                const targetName = nextWorkspaceNameForRepo(repo, existingServerNames);
                if (!repo.cloned) {
                  cloneHopWorkspace({ server: targetName, name: repo.name });
                  return;
                }
                createWorkspace(targetName, repo.path);
              },
            }));
          },
        },
        onSelect: () => {},
      });
    }

    actions.push({
      id: "hop-scan-repos",
      label: "Hop: Scan Repos…",
      description: hopData.status === "unconfigured" ? "set up hop.yaml" : "scan directory",
      onSelect: () => {
        requestWorkspaceLauncher(
          hopData.status === "unconfigured"
            ? { initialRail: "__setup", openDrawer: "scan" }
            : { openDrawer: "scan" },
        );
      },
    });

    return actions;
  }, [hopData, sessionServers, createWorkspace, cloneHopWorkspace]);

  return useMemo(
    () =>
      // Every registered action with a palette entry renders its EFFECTIVE
      // combo as the `shortcut` hint (actionId doubles as the palette id),
      // formatted per platform and reflecting overrides; disabled bindings
      // (user-disabled or browser-reserved) render no hint (260730-g40a).
      withShortcutHints(
        [...navActions, ...terminalFontActions, refreshEntry, helpEntry, shortcutsEntry, ...helpTopicActions, ...announcementActions, ...noticeActions, settingsEntry, settingsAppearanceEntry, settingsAgentsEntry, ...settingsAgentPresetEntries, ...settingsPresetEntries, settingsAllEntry, ...settingsPlaceEntries, ...remoteActions, ...panelActions, ...(statusBarToggleEntry ? [statusBarToggleEntry] : []), ...cronActions, ...sidebarActions, sessionsScopeToggleEntry, quakeTerminalEntry, quakeTerminalTasksEntry, quakeTerminalActivityEntry, quakeTerminalCronEntry, ...(operatorCheckNowEntry ? [operatorCheckNowEntry] : []), quakeTerminalResetSizeEntry, ...(quakeMachine === "open" ? [quakeTerminalPinEntry] : []), ...(quakeMachine === "open" && openOperatorsBoardEntry ? [openOperatorsBoardEntry] : []), ...(operatorStartEntry ? [operatorStartEntry] : []), ...hostMenuActions, ...hostCycleActions, ...appWindowActions, ...appZoomActions, ...updateActions, ...checkActions, ...maintenanceActions, ...versionActions, mcpEndpointEntry, ...openAIMCPActions, ...easterEggActions, ...telemetryActions, telemetryDetailsAction, ...workspaceHeaderActions, createServerEntry, workspaceLauncherEntry, ...hopActions, ...(agentLinkEntry ? [agentLinkEntry] : [])],
        bindingByAction,
        bindingHost.platform,
      ),
    [navActions, terminalFontActions, refreshEntry, helpEntry, shortcutsEntry, helpTopicActions, announcementActions, noticeActions, settingsEntry, settingsAppearanceEntry, settingsAgentsEntry, settingsAgentPresetEntries, settingsPresetEntries, settingsAllEntry, settingsPlaceEntries, remoteActions, panelActions, statusBarToggleEntry, cronActions, sidebarActions, sessionsScopeToggleEntry, quakeTerminalEntry, quakeTerminalTasksEntry, quakeTerminalActivityEntry, quakeTerminalCronEntry, operatorCheckNowEntry, quakeTerminalResetSizeEntry, quakeMachine, quakeTerminalPinEntry, openOperatorsBoardEntry, operatorStartEntry, hostMenuActions, hostCycleActions, appWindowActions, appZoomActions, updateActions, checkActions, maintenanceActions, versionActions, mcpEndpointEntry, openAIMCPActions, easterEggActions, telemetryActions, telemetryDetailsAction, workspaceHeaderActions, createServerEntry, workspaceLauncherEntry, hopActions, agentLinkEntry, bindingByAction, bindingHost],
  );
}
