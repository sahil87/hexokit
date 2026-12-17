import { useState, useCallback, useMemo, useRef, useEffect } from "react";
import { useNavigate } from "@tanstack/react-router";
import {
  createSession,
  createWindow,
  getHopRepos,
  getSessions,
  isExternalServer,
  isInfraServer,
  scanHopRepos,
  DAEMON_SERVER,
  type HopRepo,
  type HopReposResponse,
} from "@/api/client";
import { CreateWorkspaceDialog } from "@/components/create-workspace-dialog";
import { projectRoots } from "@/components/folder-path-input";
import { controlClass } from "@/components/control";
import { useCreateGroup } from "@/hooks/use-create-group";
import { useCreateTab } from "@/hooks/use-create-tab";
import { useCloneHopWorkspace, useCreateWorkspace } from "@/hooks/use-create-workspace";
import { useWorkspaceColors } from "@/hooks/use-workspace-colors";
import { useToast } from "@/components/toast";
import { useHostMetrics, useHostServices, useSessionContext } from "@/contexts/session-context";
import { useInstanceName } from "@/contexts/instance-name-context";
import { shortHostLabel } from "@/lib/host-label";
import { useChromeState, useChromeDispatch } from "@/contexts/chrome-context";
import { useServerDialogs } from "@/contexts/server-dialogs-context";
import { useTheme } from "@/contexts/theme-context";
import { useRegisterTopBarSlot } from "@/contexts/top-bar-slot-context";
import { WaitingBadge } from "@/components/waiting-badge";
import { countWaitingInSessions } from "@/lib/waiting";
import { HostMetrics } from "@/components/host-metrics";
import { SystemCard } from "@/components/system-card";
import { ExternalGlyph, ShieldGlyph } from "@/components/top-bar-icons";
import { useBoards, useBuiltinBoardSummaries } from "@/hooks/use-boards";
import { useBoardListReorder } from "@/hooks/use-board-list-reorder";
import { useServerReorder } from "@/hooks/use-server-reorder";
import { useSidebarResize } from "@/hooks/use-sidebar-resize";
import { useStatusBarExpanded } from "@/hooks/use-status-bar-expanded";
import { useKeybindings } from "@/hooks/use-keybindings";
import { useIsMobile } from "@/hooks/use-is-mobile";
import { useCoarsePointer } from "@/hooks/use-coarse-pointer";
import { chordHintFor } from "@/lib/keybindings";
import { SectionHeading } from "@/components/section-heading";
import { Shell } from "@/components/shell/shell";
import { Sidebar } from "@/components/sidebar";
import { StatusBar } from "@/components/status-bar";
import { RecoverySection, useRecoveryOffers } from "@/components/recovery-section";
import { buildRecoveryActions } from "@/lib/palette/recovery";
import { useRegisterPaletteActions } from "@/contexts/palette-actions-context";
import { Tip } from "@/components/tip";
import { displayVersion } from "@/lib/palette/version";
import { deriveEffectiveSessionOrder } from "@/lib/palette/move";
import { readLastWindow, resolveServerLandingWindow } from "@/lib/last-window-per-server";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import { colorValueToHex } from "@/themes";
import {
  DEFAULT_HOME_SERVER,
  consumeInitialHomeRedirect,
  isInitialHomeRedirectConsumed,
  isSoleHomeWorkspace,
} from "@/lib/initial-landing";
import { abbreviateHomePath } from "@/lib/format";
import {
  getOpenWorkspacesForRepo,
  nextWorkspaceNameForRepo,
  openWorkspacesByPath,
} from "@/lib/workspace-launcher";
import type { ProjectSession } from "@/types";

/** Well-known / system ports (< 1024, the reserved range) — sshd:22, smtp:25,
 *  etc. De-emphasized like infra servers: grey text, sorted last as a class. */
function isWellKnownPort(port: number): boolean {
  return port < 1024;
}

export function HostOverviewPage() {
  const {
    servers,
    serversLoaded,
    sessionsByServer,
    sessionOrderByServer,
    daemonVersion,
    isConnectedByServer,
    attachServer,
  } = useSessionContext();
  const { sidebarOpen } = useChromeState();
  const { setSidebarOpen, dismissSidebar } = useChromeDispatch();
  const { requestKillServer } = useServerDialogs();
  const { theme } = useTheme();
  const serverColors = useWorkspaceColors();
  const createWorkspace = useCreateWorkspace();
  const cloneHopWorkspace = useCloneHopWorkspace();
  const { createGroup } = useCreateGroup();
  const createTab = useCreateTab();

  // The system card's service rows read the rk-daemon server's sessions —
  // attach it through the existing lazy-attach seam so the rows are live.
  useEffect(() => {
    attachServer(DAEMON_SERVER);
  }, [attachServer]);

  const hostConnected =
    servers.length > 0 && servers.every((s) => isConnectedByServer.get(s.name));

  const [showCreateDialog, setShowCreateDialog] = useState(false);
  const [hopData, setHopData] = useState<HopReposResponse>({ status: "missing", repos: [] });
  const [hopScanOpen, setHopScanOpen] = useState(false);
  const [hopScanDir, setHopScanDir] = useState("~/code");
  const [hopScanning, setHopScanning] = useState(false);
  const [hopScanPreview, setHopScanPreview] = useState<string | null>(null);
  const [hopFilter, setHopFilter] = useState("");
  useEffect(() => {
    let cancelled = false;
    void getHopRepos()
      .then((res) => {
        if (!cancelled) setHopData(res);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);

  const quickPicks = useMemo(
    () => projectRoots([...sessionsByServer.values()].flat()),
    [sessionsByServer],
  );
  const navigate = useNavigate();
  const { addToast } = useToast();

  // Server-tile switch — resolves a landing window for the target server
  // (remembered → live snapshot → defaultWindowId from GET /api/servers),
  // falling back to bare `/$server` only when no window is known.
  const handleSwitchServer = useCallback(
    (name: string) => {
      const targetSessions = sessionsByServer.get(name) ?? [];
      const targetInfo = servers.find((s) => s.name === name);
      const windowId = resolveServerLandingWindow({
        sessions: targetSessions,
        sessionOrder: deriveEffectiveSessionOrder(
          targetSessions.map((s) => s.name),
          sessionOrderByServer.get(name) ?? [],
        ),
        remembered: readLastWindow(name),
        defaultWindowId: targetInfo?.defaultWindowId,
      });
      if (windowId) {
        navigate({
          to: "/$server/$window",
          params: { server: name, window: windowId },
          search: {},
        });
      } else {
        navigate({ to: "/$server", params: { server: name } });
      }
    },
    [navigate, servers, sessionsByServer, sessionOrderByServer],
  );

  const hostMetrics = useHostMetrics();
  const coarsePointer = useCoarsePointer();
  const isMobile = useIsMobile();
  const { bindings: keybindings, host: keybindingHost } = useKeybindings();
  const paletteChord = coarsePointer
    ? undefined
    : chordHintFor("command-palette", keybindings, keybindingHost.platform);
  const { instanceName } = useInstanceName();
  const hostServices = useHostServices();
  const recovery = useRecoveryOffers();
  const { isOpen: settingsOpen } = useSettingsDialog();
  const homeAttachRequestedRef = useRef(false);

  // One-shot per-page-load landing redirect: when opening `/` on a fresh box
  // whose sole non-infra workspace is `home` (with no ?settings= overlay and
  // no recovery offers), jump straight into `/home/<window>`. Subsequent
  // explicit visits to `/` stay on Host Overview.
  useEffect(() => {
    if (isInitialHomeRedirectConsumed()) return;
    if (!serversLoaded || !recovery.loaded) return;
    if (settingsOpen || recovery.offers.length > 0 || !isSoleHomeWorkspace(servers)) {
      consumeInitialHomeRedirect();
      return;
    }
    if (!homeAttachRequestedRef.current) {
      homeAttachRequestedRef.current = true;
      attachServer(DEFAULT_HOME_SERVER);
    }
    const homeSessions = sessionsByServer.get(DEFAULT_HOME_SERVER) ?? [];
    if (homeSessions.length === 0) return;
    const homeInfo = servers.find((s) => s.name === DEFAULT_HOME_SERVER);
    const windowId = resolveServerLandingWindow({
      sessions: homeSessions,
      sessionOrder: deriveEffectiveSessionOrder(
        homeSessions.map((s) => s.name),
        sessionOrderByServer.get(DEFAULT_HOME_SERVER) ?? [],
      ),
      remembered: readLastWindow(DEFAULT_HOME_SERVER),
      defaultWindowId: homeInfo?.defaultWindowId,
    });
    if (!windowId) return;
    consumeInitialHomeRedirect();
    navigate({
      to: "/$server/$window",
      params: { server: DEFAULT_HOME_SERVER, window: windowId },
      search: {},
      replace: true,
    });
  }, [
    attachServer,
    navigate,
    recovery.loaded,
    recovery.offers.length,
    servers,
    serversLoaded,
    sessionOrderByServer,
    sessionsByServer,
    settingsOpen,
  ]);

  const recoveryPaletteActions = useMemo(
    () =>
      buildRecoveryActions(recovery.offers, {
        onRestore: (server) => void recovery.restore(server),
        onRestoreAll: () => void recovery.restoreAll(),
        onRestoreAllShellsOnly: () => void recovery.restoreAll({ resumeAgents: false }),
        onToggleResumeAgents: () => recovery.setResumeAgents(!recovery.resumeAgents),
        resumeAgents: recovery.resumeAgents,
        onDismiss: (server) => void recovery.dismiss(server),
        onDismissAll: () => void recovery.dismissAll(),
      }),
    [recovery],
  );
  useRegisterPaletteActions(recoveryPaletteActions);

  // Publish sidebar toggle + connection state into the persistent RootTopBar
  // slot (mirrors BoardPage so Row 1 + SidebarHead stay continuous on `/`).
  const onToggleSidebar = useCallback(
    () => setSidebarOpen(!sidebarOpen),
    [setSidebarOpen, sidebarOpen],
  );
  const topBarSlot = useMemo(
    () => ({
      connected: hostConnected,
      sessions: [],
      currentSession: null,
      currentWindow: null,
      sessionName: "",
      windowName: "",
      sidebarOpen,
      server: "",
      onNavigate: () => {},
      onToggleSidebar,
    }),
    [sidebarOpen, onToggleSidebar, hostConnected],
  );
  useRegisterTopBarSlot(topBarSlot);

  const orderedServices = useMemo(() => {
    const regular = hostServices.filter((s) => !isWellKnownPort(s.port));
    const wellKnown = hostServices.filter((s) => isWellKnownPort(s.port));
    const byPort = (a: (typeof hostServices)[number], b: (typeof hostServices)[number]) =>
      a.port - b.port;
    return regular.sort(byPort).concat(wellKnown.sort(byPort));
  }, [hostServices]);

  const { boards, isLoading: boardsLoading } = useBoards();
  const builtins = useBuiltinBoardSummaries();
  const openingRef = useRef(false);
  const { orderedServers, getTileProps, isDragging, draggingName } = useServerReorder(servers, addToast);
  const {
    orderedBoards,
    getTileProps: getBoardTileProps,
    isDragging: isBoardDragging,
    draggingName: draggingBoardName,
  } = useBoardListReorder(boards, addToast);

  const serverNames = useMemo(() => servers.map((s) => s.name), [servers]);
  const hopOpenMap = useMemo(() => {
    const rec: Record<string, ProjectSession[] | undefined> = {};
    for (const [srv, list] of sessionsByServer.entries()) {
      rec[srv] = list;
    }
    return openWorkspacesByPath(rec, serverNames);
  }, [sessionsByServer, serverNames]);
  const filteredHopRepos = useMemo(() => {
    const q = hopFilter.trim().toLowerCase();
    if (!q) return hopData.repos;
    return hopData.repos.filter(
      (r) =>
        r.name.toLowerCase().includes(q) ||
        r.group.toLowerCase().includes(q) ||
        r.path.toLowerCase().includes(q),
    );
  }, [hopData.repos, hopFilter]);

  const handleCreate = useCallback(
    (name: string, cwd: string | undefined) => {
      createWorkspace(name, cwd);
      setShowCreateDialog(false);
    },
    [createWorkspace],
  );

  const handleHopLaunch = useCallback(
    (repo: HopRepo) => {
      const targetName = nextWorkspaceNameForRepo(repo, serverNames);
      if (!repo.cloned) {
        cloneHopWorkspace({ server: targetName, name: repo.name });
        return;
      }
      createWorkspace(targetName, repo.path);
    },
    [serverNames, cloneHopWorkspace, createWorkspace],
  );

  const handleHopScan = useCallback(
    (dryRun = false) => {
      if (hopScanning) return;
      const dir = hopScanDir.trim() || "~/code";
      setHopScanning(true);
      if (!dryRun) setHopScanPreview(null);
      void scanHopRepos(dir, dryRun ? { dryRun: true } : undefined)
        .then((res) => {
          setHopScanning(false);
          if (dryRun) {
            setHopScanPreview(res.output || "(no changes)");
            return;
          }
          setHopScanPreview(null);
          setHopScanOpen(false);
          setHopData({ status: res.status, configPath: res.configPath, repos: res.repos });
          addToast(
            res.repos.length > 0
              ? `Registered ${res.repos.length} repos with hop`
              : "hop scan complete — no repositories found",
          );
        })
        .catch((err: unknown) => {
          setHopScanning(false);
          addToast(err instanceof Error ? err.message : "Failed to run hop scan");
        });
    },
    [hopScanning, hopScanDir, addToast],
  );

  const canOpenInTab = useMemo(
    () => servers.some((s) => s.name !== DAEMON_SERVER),
    [servers],
  );

  const handleOpenInWindow = useCallback(
    async (port: number) => {
      if (openingRef.current) return;
      const target = servers.find((s) => s.name !== DAEMON_SERVER);
      if (!target) return;
      openingRef.current = true;
      try {
        const server = target.name;
        let session = (sessionsByServer.get(server) ?? [])[0]?.name;
        if (!session) {
          const fetched = await getSessions(server).catch(() => []);
          session = fetched[0]?.name;
        }
        if (!session) {
          session = "services";
          await createSession(server, session);
        }
        await createWindow(
          server,
          session,
          `port-${port}`,
          undefined,
          `/proxy/${port}/`,
        );
        navigate({ to: "/$server", params: { server } });
      } catch (err) {
        addToast(
          err instanceof Error ? err.message : "Failed to open service in tab",
        );
      } finally {
        openingRef.current = false;
      }
    },
    [servers, sessionsByServer, navigate, addToast],
  );

  // Sidebar callbacks — match BoardPage's stable wiring so `Sidebar` works
  // identically on `/` (desktop grid + mobile drawer).
  const handleSelectWindow = useCallback(
    (srv: string, _sess: string, windowId: string) => {
      navigate({
        to: "/$server/$window",
        params: { server: srv, window: windowId },
      });
      if (isMobile) dismissSidebar();
    },
    [navigate, isMobile, dismissSidebar],
  );
  const handleCreateWindow = useCallback(
    (srv: string, sess: string) => {
      createTab(srv, sess, undefined);
    },
    [createTab],
  );
  const handleCreateSession = useCallback(
    (srv: string) => {
      const existing = (sessionsByServer.get(srv) ?? []).map((s) => s.name);
      let idx = 1;
      while (existing.includes(`group-${idx}`)) idx++;
      createGroup(srv, `group-${idx}`, undefined);
    },
    [sessionsByServer, createGroup],
  );

  const [statusBarExpanded, setStatusBarExpanded] = useStatusBarExpanded();
  const { isDragging: sidebarResizing, handleCornerResizeStart, sidebarResizeHandle } = useSidebarResize();

  const sidebarElement = (
    <Sidebar
      showSectionRail={!statusBarExpanded}
      statusBarExpanded={statusBarExpanded}
      onToggleStatusBar={() => setStatusBarExpanded(!statusBarExpanded)}
      currentServer={null}
      currentSession={null}
      currentWindowId={null}
      isConnected={hostConnected}
      onSelectWindow={handleSelectWindow}
      onCreateWindow={handleCreateWindow}
      onCreateSession={handleCreateSession}
      onKillServer={requestKillServer}
      onSidebarResizeStart={isMobile ? undefined : handleCornerResizeStart}
    />
  );

  return (
    <div className="h-full bg-bg-chrome text-text-primary">
      <Shell
        sidebarChildren={sidebarElement}
        sidebarResizing={sidebarResizing}
        sidebarResizeHandle={sidebarResizeHandle}
        statusBarChildren={
          statusBarExpanded ? (
            <StatusBar
              window={null}
              server={null}
              isConnected={hostConnected}
              showSidebarRail={sidebarOpen}
              onCollapseStatusBar={() => setStatusBarExpanded(false)}
            />
          ) : null
        }
      >
        <div
          className={`flex flex-col h-full min-h-0 ${
            !isMobile
              ? "rounded-md rk-card-border bg-bg-primary overflow-hidden"
              : "bg-bg-chrome"
          }`}
        >
          <div className="flex-1 min-h-0 overflow-y-auto pt-6 px-4 sm:px-6 pb-6">
            <SectionHeading label="Host Overview" className="mb-4" />

            {/* RECOVERY zone (conditional — highest priority when pre-shutdown offers exist) */}
            <RecoverySection recovery={recovery} />

            {/* WORKSPACES zone — primary navigation destination at the top of `/` */}
            <section aria-label="Workspaces" className="mb-6">
              <SectionHeading label="Workspaces" className="mb-2" />
              <div className="text-xs text-text-secondary font-mono mb-2">
                {!serversLoaded
                  ? "loading…"
                  : `${servers.length} workspace${servers.length !== 1 ? "s" : ""}`}
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
                {orderedServers.map((info) => {
                  const {
                    name,
                    sessionCount,
                    windowCount,
                    path,
                    ephemeral,
                    protected: protected_,
                  } = info;
                  const drag = getTileProps(name);
                  const isDragSource = isDragging && draggingName === name;
                  const isProtected = name === DAEMON_SERVER || protected_ === true;
                  const isExternal = isExternalServer(info);
                  const rawColor = serverColors[name];
                  const accentHex = rawColor
                    ? colorValueToHex(rawColor, theme.palette)
                    : null;
                  const tabCount = windowCount;
                  const countsLabel =
                    tabCount != null
                      ? `${sessionCount} group${sessionCount !== 1 ? "s" : ""} · ${tabCount} tab${tabCount !== 1 ? "s" : ""}`
                      : `${sessionCount} group${sessionCount !== 1 ? "s" : ""}`;
                  return (
                    <button
                      key={name}
                      draggable={drag.draggable}
                      onDragStart={drag.onDragStart}
                      onDragOver={drag.onDragOver}
                      onDragEnd={drag.onDragEnd}
                      onDrop={drag.onDrop}
                      onClick={() => handleSwitchServer(name)}
                      className={`relative bg-bg-card border border-border rounded p-4 text-left hover:border-text-secondary transition-colors min-h-[60px] overflow-hidden${isDragSource ? " opacity-50" : ""}`}
                    >
                      {accentHex && (
                        <span
                          aria-hidden="true"
                          data-testid={`workspace-color-${name}`}
                          className="absolute inset-y-0 left-0 w-[3px]"
                          style={{ backgroundColor: accentHex }}
                        />
                      )}
                      <span className="absolute right-2 top-2">
                        <WaitingBadge count={countWaitingInSessions(sessionsByServer.get(name) ?? [])} />
                      </span>
                      <div
                        className={`${
                          isInfraServer(name) || ephemeral || isExternal
                            ? "text-text-secondary"
                            : "text-text-primary"
                        } font-medium text-sm truncate pr-6`}
                      >
                        {isProtected && (
                          <Tip label="Protected workspace — kill requires typing the name">
                            <span
                              role="img"
                              aria-label={`${name} is protected`}
                              className="inline-flex align-[-2px] mr-1"
                              data-testid={`shield-${name}`}
                            >
                              <ShieldGlyph />
                            </span>
                          </Tip>
                        )}
                        {isExternal && (
                          <span
                            role="img"
                            aria-label={`${name} is external`}
                            className="inline-flex align-[-2px] mr-1"
                            data-testid={`external-${name}`}
                          >
                            <ExternalGlyph />
                          </span>
                        )}
                        {name}
                        {ephemeral && (
                          <span className="ml-1.5 border border-border rounded px-1 text-text-secondary text-xs">
                            scratch
                          </span>
                        )}
                      </div>
                      <div className="text-text-secondary text-xs mt-1 font-mono">
                        {countsLabel}
                      </div>
                      {path && (
                        <div
                          data-testid={`workspace-path-${name}`}
                          className="text-text-secondary text-[11px] mt-0.5 font-mono truncate opacity-80"
                        >
                          {abbreviateHomePath(path)}
                        </div>
                      )}
                    </button>
                  );
                })}

                {/* New Workspace button */}
                <button
                  onClick={() => setShowCreateDialog(true)}
                  className="border border-dashed border-border rounded p-4 text-sm text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors min-h-[60px] flex items-center justify-center"
                >
                  + New workspace
                </button>
              </div>
            </section>

            {/* BOARDS zone — cross-server pane boards */}
            <section aria-label="Boards" className="mb-6">
              <SectionHeading label="Boards" className="mb-2" />
              <div className="text-xs text-text-secondary font-mono mb-2">
                {boardsLoading
                  ? "loading…"
                  : `${boards.length} board${boards.length !== 1 ? "s" : ""}`}
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
                {[...builtins, ...orderedBoards].map((board) => {
                  const builtin = "memberCount" in board;
                  const drag = builtin ? undefined : getBoardTileProps(board.name);
                  const isDragSource = isBoardDragging && draggingBoardName === board.name;
                  const count = builtin ? board.memberCount : board.pinCount;
                  const noun = builtin ? "member" : "pin";
                  return (
                    <button
                      key={board.name}
                      {...drag}
                      onClick={() => navigate({ to: "/board/$name", params: { name: board.name } })}
                      className={`bg-bg-card border border-border rounded p-4 text-left hover:border-text-secondary transition-colors min-h-[60px]${isDragSource ? " opacity-50" : ""}`}
                    >
                      <div className="text-text-primary font-medium text-sm">
                        {builtin ? board.label : board.name}
                      </div>
                      <div className="text-text-secondary text-xs mt-1">
                        {count} {noun}{count !== 1 ? "s" : ""}
                      </div>
                    </button>
                  );
                })}
              </div>
              {!boardsLoading && boards.length === 0 && (
                <div className="mt-2 text-xs text-text-secondary">
                  {paletteChord
                    ? `No boards yet — hover a sidebar tab row and click its 📌, or ${paletteChord} → Pin:`
                    : "No boards yet — hover a sidebar tab row and click its 📌"}
                </div>
              )}
            </section>

            {/* REPOS (HOP) zone — shown when `hop` is installed (`ready` or `unconfigured`). */}
            {hopData.status === "unconfigured" && (
              <section aria-label="Repos (hop)" data-testid="host-hop-section" className="mb-6 max-w-xl">
                <SectionHeading label="Repos (hop)" className="mb-2" />
                <div className="rounded border border-dashed border-accent-green/60 bg-accent-green/10 p-4">
                  <div className="text-sm font-medium text-text-primary">
                    Scan repos with hop
                  </div>
                  <p className="mt-1 text-xs text-text-secondary">
                    <code>~/.config/hop/hop.yaml</code> isn&apos;t set up yet. Scan your code
                    folder once to launch any repo as a workspace in 1 click.
                  </p>
                  <div className="mt-3 flex flex-wrap items-center gap-2">
                    <input
                      type="text"
                      value={hopScanDir}
                      onChange={(e) => setHopScanDir(e.target.value)}
                      aria-label="Hop scan directory"
                      className="min-w-[180px] flex-1 rounded border border-border bg-bg-primary px-2.5 py-1.5 font-mono text-xs text-text-primary outline-none focus:border-accent-green"
                    />
                    <button
                      type="button"
                      disabled={hopScanning}
                      onClick={() => handleHopScan(false)}
                      className={controlClass({ variant: "wide" })}
                    >
                      {hopScanning ? "Scanning…" : "Scan with hop"}
                    </button>
                  </div>
                </div>
              </section>
            )}

            {hopData.status === "ready" && (
              <section aria-label="Repos (hop)" data-testid="host-hop-section" className="mb-6">
                <SectionHeading label="Repos (hop)" className="mb-2" />
                <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 text-xs font-mono text-text-secondary">
                    <span>
                      {hopData.repos.length} repo{hopData.repos.length !== 1 ? "s" : ""}
                    </span>
                    <button
                      type="button"
                      data-testid="host-hop-scan-toggle"
                      onClick={() => setHopScanOpen((v) => !v)}
                      className={`rounded border px-2 py-0.5 text-[11px] transition-colors ${
                        hopScanOpen
                          ? "border-accent-green bg-accent-green/15 text-accent-green"
                          : "border-border bg-bg-card text-text-secondary hover:border-accent-green hover:text-text-primary"
                      }`}
                    >
                      ↻ Scan
                    </button>
                  </div>
                  {hopData.repos.length > 6 && (
                    <input
                      type="text"
                      value={hopFilter}
                      onChange={(e) => setHopFilter(e.target.value)}
                      aria-label="Filter hop repos"
                      placeholder="Filter repos…"
                      className="rounded border border-border bg-bg-card px-2 py-1 font-mono text-xs text-text-primary outline-none focus:border-accent-green"
                    />
                  )}
                </div>
                {hopScanOpen && (
                  <div
                    data-testid="host-hop-scan-bar"
                    className="mb-3 flex flex-col gap-2 rounded border border-border bg-bg-card p-3 font-mono text-xs"
                  >
                    <div className="flex flex-wrap items-center gap-2">
                      <input
                        type="text"
                        value={hopScanDir}
                        onChange={(e) => setHopScanDir(e.target.value)}
                        aria-label="Hop scan directory"
                        className="min-w-[180px] flex-1 rounded border border-border bg-bg-primary px-2.5 py-1 text-xs text-text-primary outline-none focus:border-accent-green"
                      />
                      <button
                        type="button"
                        disabled={hopScanning}
                        onClick={() => handleHopScan(true)}
                        className="rounded border border-border bg-bg-inset px-2 py-1 text-[11px] text-text-primary hover:border-accent-green disabled:opacity-60"
                      >
                        Preview (-p)
                      </button>
                      <button
                        type="button"
                        disabled={hopScanning}
                        onClick={() => handleHopScan(false)}
                        className={controlClass({ variant: "wide" })}
                      >
                        {hopScanning ? "Scanning…" : "Scan & Register"}
                      </button>
                    </div>
                    {hopScanPreview !== null && (
                      <div className="flex flex-col gap-1.5 rounded border border-border bg-bg-inset p-2">
                        <pre className="max-h-24 overflow-y-auto whitespace-pre-wrap text-[10px] text-text-secondary">
                          {hopScanPreview}
                        </pre>
                        <div className="flex justify-end gap-2">
                          <button
                            type="button"
                            onClick={() => setHopScanPreview(null)}
                            className="rounded border border-border px-2 py-0.5 text-[10px] text-text-secondary hover:text-text-primary"
                          >
                            Discard
                          </button>
                          <button
                            type="button"
                            disabled={hopScanning}
                            onClick={() => handleHopScan(false)}
                            className="rounded border border-accent-green bg-accent-green/20 px-2 py-0.5 text-[10px] font-semibold text-accent-green hover:bg-accent-green/30"
                          >
                            Apply now
                          </button>
                        </div>
                      </div>
                    )}
                  </div>
                )}
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                  {filteredHopRepos.map((repo) => {
                    const openList = getOpenWorkspacesForRepo(repo, hopOpenMap);
                    return (
                      <div
                        key={`${repo.group}:${repo.name}:${repo.path}`}
                        className="flex flex-col justify-between gap-2 rounded border border-border bg-bg-card p-3"
                      >
                        <div className="min-w-0">
                          <div className="flex items-center justify-between gap-2">
                            <span className="truncate font-mono text-sm font-medium text-text-primary">
                              {repo.name}
                            </span>
                            <span className="shrink-0 rounded border border-border bg-bg-inset px-1.5 py-0.5 font-mono text-[10px] text-text-secondary">
                              {repo.group}
                            </span>
                          </div>
                          <div className="mt-1 truncate font-mono text-[11px] text-text-secondary">
                            {abbreviateHomePath(repo.path)}
                          </div>
                        </div>
                        <div className="flex items-center justify-between gap-2">
                          {openList.length > 0 ? (
                            <span className="rounded border border-accent-green/40 bg-accent-green/10 px-1.5 py-0.5 font-mono text-[10px] text-accent-green">
                              {openList.length} open
                            </span>
                          ) : !repo.cloned ? (
                            <span className="rounded border border-amber-500/40 bg-amber-500/10 px-1.5 py-0.5 font-mono text-[10px] text-amber-400">
                              not cloned
                            </span>
                          ) : (
                            <span />
                          )}
                          <button
                            type="button"
                            onClick={() => handleHopLaunch(repo)}
                            className="rounded border border-border bg-bg-inset px-2 py-1 font-mono text-xs text-text-secondary hover:border-accent-green hover:text-text-primary"
                          >
                            {repo.cloned ? "+ New" : "Clone & new"}
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </section>
            )}

            {/* HOST HEALTH zone — diagnostics placed after primary navigation */}
            <section aria-label="Host health" className="mb-6 max-w-md">
              <SectionHeading label="Host Health" className="mb-2" />
              <SystemCard />
              {hostMetrics && (
                <div className="text-xs text-text-secondary font-mono truncate mb-2">
                  {instanceName ?? shortHostLabel(hostMetrics.hostname)}
                </div>
              )}
              {hostMetrics ? (
                <HostMetrics metrics={hostMetrics} />
              ) : (
                <div className="text-xs text-text-secondary">No metrics — waiting for the host&apos;s first report</div>
              )}
            </section>

            {/* SERVICES zone — host listening TCP ports */}
            <section aria-label="Services" className="mb-6 max-w-md">
              <SectionHeading label="Services" className="mb-2" />
              {orderedServices.length === 0 ? (
                <div className="text-xs text-text-secondary">No services — listening TCP ports appear here automatically</div>
              ) : (
                <div className="flex flex-col gap-1.5">
                  {orderedServices.map((svc) => (
                    <div
                      key={svc.port}
                      className="flex items-center justify-between gap-3 bg-bg-card border border-border rounded px-3 py-2"
                    >
                      <div className="min-w-0">
                        <span
                          className={`font-mono text-sm ${
                            isWellKnownPort(svc.port)
                              ? "text-text-secondary"
                              : "text-text-primary"
                          }`}
                        >
                          :{svc.port}
                        </span>
                        {svc.process && (
                          <span className="text-text-secondary text-xs ml-2 truncate">
                            {svc.process}
                          </span>
                        )}
                      </div>
                      <Tip label={!canOpenInTab ? "Create a workspace first" : undefined}>
                        <button
                          onClick={() => handleOpenInWindow(svc.port)}
                          disabled={!canOpenInTab}
                          className="shrink-0 text-xs px-2 py-1 border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-50 disabled:cursor-not-allowed disabled:hover:text-text-secondary disabled:hover:border-border"
                        >
                          Open in tab
                        </button>
                      </Tip>
                    </div>
                  ))}
                </div>
              )}
            </section>

            {daemonVersion && (
              <div className="mt-2 text-xs text-text-secondary font-mono">
                HexoKit {displayVersion(daemonVersion)}
              </div>
            )}
          </div>
        </div>
      </Shell>

      {showCreateDialog && (
        <CreateWorkspaceDialog
          existingNames={servers.map((s) => s.name)}
          quickPicks={quickPicks}
          onSubmit={handleCreate}
          onClose={() => setShowCreateDialog(false)}
        />
      )}
    </div>
  );
}
