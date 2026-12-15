import {
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import {
  cloneHopRepo,
  getHopRepos,
  scanHopRepos,
  type HopRepo,
  type HopReposResponse,
} from "@/api/client";
import { useOptionalToast } from "@/components/toast";
import { useOccludes } from "@/hooks/use-occludes";
import { abbreviateHomePath } from "@/lib/format";
import { prefersReducedMotion } from "@/lib/motion";
import {
  BOOT_MODE_LABEL,
  WORKSPACE_CONTAINERS,
  WORKSPACE_LAUNCHER_HOLD_MS,
  WORKSPACE_LAUNCHER_TAP_GRACE_MS,
  cycleBootMode,
  deriveHopGroups,
  filterWorkspaceLauncherItems,
  getOpenWorkspacesForRepo,
  initialRailKey,
  nextWorkspaceNameForRepo,
  openWorkspacesByPath,
  radialPiePath,
  type WorkspaceBootMode,
  type WorkspaceLauncherItem,
  type WorkspaceLauncherRailKey,
} from "@/lib/workspace-launcher";
import type { ProjectSession } from "@/types";

export type WorkspaceLauncherPhase = "idle" | "arming" | "holding" | "bloomed";

export interface WorkspaceLauncherController {
  startHold: () => void;
  releaseHold: () => void;
  openBloomed: (initialRail?: WorkspaceLauncherRailKey) => void;
  dismiss: () => void;
}

export interface WorkspaceLauncherOverlayProps {
  controllerRef: React.RefObject<WorkspaceLauncherController | null>;
  activeServer: string;
  currentPath?: string;
  sidebarOpen?: boolean;
  hasActiveWorkspace: boolean;
  servers: readonly string[];
  sessionsByServer: Record<string, ProjectSession[] | undefined>;
  canNewAppWindow: boolean;
  onOpenNewSheet: () => void;
  onNewGroup: () => void;
  onNewAppWindow: () => void;
  onCreateWorkspace: (
    name: string,
    path: string | undefined,
    bootMode: WorkspaceBootMode,
  ) => void;
  onJumpWorkspace: (server: string) => void;
  onPhaseChange?: (phase: WorkspaceLauncherPhase) => void;
}

const DIAL_CX = 38;
const DIAL_CY = 38;
const DIAL_R = 30;
const DIAL_CIRCUMFERENCE = 2 * Math.PI * DIAL_R;

export function WorkspaceLauncherOverlay({
  controllerRef,
  activeServer,
  currentPath,
  sidebarOpen = true,
  hasActiveWorkspace,
  servers,
  sessionsByServer,
  canNewAppWindow,
  onOpenNewSheet,
  onNewGroup,
  onNewAppWindow,
  onCreateWorkspace,
  onJumpWorkspace,
  onPhaseChange,
}: WorkspaceLauncherOverlayProps) {
  const toast = useOptionalToast();
  const [phase, setPhaseState] = useState<WorkspaceLauncherPhase>("idle");
  const [progress, setProgress] = useState(0);
  const [hopData, setHopData] = useState<HopReposResponse>({
    status: "missing",
    repos: [],
  });
  const [bootMode, setBootMode] = useState<WorkspaceBootMode>("shell");
  const [railKey, setRailKey] = useState<WorkspaceLauncherRailKey>("__containers");
  const [filter, setFilter] = useState("");
  const [selectedIdx, setSelectedIdx] = useState(0);
  const [scanDir, setScanDir] = useState("~/code");
  const [scanning, setScanning] = useState(false);

  const phaseRef = useRef<WorkspaceLauncherPhase>("idle");
  const rafRef = useRef<number | null>(null);
  const mountedRef = useRef(true);
  const fetchGenRef = useRef(0);
  const previousFocusRef = useRef<HTMLElement | null>(null);
  const dialogRef = useRef<HTMLDivElement | null>(null);
  const filterInputRef = useRef<HTMLInputElement | null>(null);
  const explicitRailRef = useRef<WorkspaceLauncherRailKey | null>(null);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const setPhase = useCallback(
    (next: WorkspaceLauncherPhase) => {
      phaseRef.current = next;
      setPhaseState(next);
      onPhaseChange?.(next);
    },
    [onPhaseChange],
  );

  const stopRaf = useCallback(() => {
    if (rafRef.current !== null) {
      cancelAnimationFrame(rafRef.current);
      rafRef.current = null;
    }
  }, []);

  const restorePreviousFocus = useCallback(() => {
    const prev = previousFocusRef.current;
    previousFocusRef.current = null;
    if (prev && prev.isConnected) {
      prev.focus();
    }
  }, []);

  const dismiss = useCallback(() => {
    stopRaf();
    setProgress(0);
    setFilter("");
    setSelectedIdx(0);
    explicitRailRef.current = null;
    setPhase("idle");
    restorePreviousFocus();
  }, [stopRaf, setPhase, restorePreviousFocus]);

  const fetchHopSnapshot = useCallback(
    (overrideRail?: WorkspaceLauncherRailKey) => {
      const gen = ++fetchGenRef.current;
      void getHopRepos().then((res) => {
        if (!mountedRef.current || fetchGenRef.current !== gen) return;
        setHopData(res);
        const preferred =
          overrideRail ??
          explicitRailRef.current ??
          initialRailKey(res.status, res.repos, currentPath);
        setRailKey(preferred);
        setSelectedIdx(0);
      });
    },
    [currentPath],
  );

  const startHold = useCallback(() => {
    if (phaseRef.current !== "idle") return;
    stopRaf();
    previousFocusRef.current =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    explicitRailRef.current = null;
    setFilter("");
    setSelectedIdx(0);
    setProgress(0);
    setPhase("arming");
    fetchHopSnapshot();

    const startTime = performance.now();
    const tick = () => {
      if (phaseRef.current !== "arming" && phaseRef.current !== "holding") {
        rafRef.current = null;
        return;
      }
      const elapsed = performance.now() - startTime;
      if (elapsed >= WORKSPACE_LAUNCHER_HOLD_MS) {
        rafRef.current = null;
        setProgress(1);
        setPhase("bloomed");
        return;
      }
      if (elapsed >= WORKSPACE_LAUNCHER_TAP_GRACE_MS) {
        const frac =
          (elapsed - WORKSPACE_LAUNCHER_TAP_GRACE_MS) /
          (WORKSPACE_LAUNCHER_HOLD_MS - WORKSPACE_LAUNCHER_TAP_GRACE_MS);
        if (phaseRef.current === "arming") {
          setPhase("holding");
        }
        setProgress(Math.max(0, Math.min(1, frac)));
      }
      rafRef.current = requestAnimationFrame(tick);
    };
    rafRef.current = requestAnimationFrame(tick);
  }, [stopRaf, setPhase, fetchHopSnapshot]);

  const releaseHold = useCallback(() => {
    const current = phaseRef.current;
    if (current !== "arming" && current !== "holding") return;
    stopRaf();
    setProgress(0);
    setPhase("idle");
    previousFocusRef.current = null;
    onOpenNewSheet();
  }, [stopRaf, setPhase, onOpenNewSheet]);

  const openBloomed = useCallback(
    (initialRail?: WorkspaceLauncherRailKey) => {
      stopRaf();
      previousFocusRef.current =
        document.activeElement instanceof HTMLElement ? document.activeElement : null;
      explicitRailRef.current = initialRail ?? null;
      setFilter("");
      setSelectedIdx(0);
      setProgress(1);
      if (initialRail) setRailKey(initialRail);
      setPhase("bloomed");
      fetchHopSnapshot(initialRail);
    },
    [stopRaf, setPhase, fetchHopSnapshot],
  );

  useImperativeHandle(
    controllerRef,
    () => ({
      startHold,
      releaseHold,
      openBloomed,
      dismiss,
    }),
    [startHold, releaseHold, openBloomed, dismiss],
  );

  useEffect(() => () => stopRaf(), [stopRaf]);

  useOccludes("modal", phase === "holding" || phase === "bloomed");

  useEffect(() => {
    if (phase !== "bloomed") return;
    if (hopData.status !== "missing" && filterInputRef.current) {
      filterInputRef.current.focus();
    } else {
      dialogRef.current?.focus();
    }
  }, [phase, hopData.status]);

  const containerCtx = useMemo(
    () => ({
      hasActiveWorkspace,
      canNewAppWindow,
    }),
    [hasActiveWorkspace, canNewAppWindow],
  );

  const openMap = useMemo(
    () => openWorkspacesByPath(sessionsByServer, servers),
    [sessionsByServer, servers],
  );

  const hopGroups = useMemo(
    () => deriveHopGroups(hopData.repos),
    [hopData.repos],
  );

  const railOrder = useMemo<WorkspaceLauncherRailKey[]>(() => {
    if (hopData.status === "missing") return ["__containers"];
    if (hopData.status === "unconfigured") return ["__containers", "__setup"];
    return ["__containers", ...hopGroups.map((g) => g.key)];
  }, [hopData.status, hopGroups]);

  const items = useMemo(
    () =>
      filterWorkspaceLauncherItems(
        railKey,
        filter,
        hopData.repos,
        WORKSPACE_CONTAINERS,
        hopData.status,
        containerCtx,
      ),
    [railKey, filter, hopData.repos, hopData.status, containerCtx],
  );

  const boundedIdx =
    items.length === 0 ? 0 : Math.max(0, Math.min(selectedIdx, items.length - 1));

  const launchRepo = useCallback(
    (repo: HopRepo, jumpIfOpen: boolean) => {
      const openList = getOpenWorkspacesForRepo(repo, openMap);
      if (jumpIfOpen && openList.length > 0) {
        dismiss();
        onJumpWorkspace(openList[0]);
        return;
      }

      const targetName = nextWorkspaceNameForRepo(repo, servers);
      const selectedMode = bootMode;
      dismiss();

      if (!repo.cloned) {
        toast?.addToast(`Cloning ${repo.name} via hop…`);
        void cloneHopRepo(repo.name)
          .then(() => {
            onCreateWorkspace(targetName, repo.path, selectedMode);
          })
          .catch((err: unknown) => {
            const msg = err instanceof Error ? err.message : "Failed to clone repository";
            toast?.addToast(msg, "error");
          });
        return;
      }

      onCreateWorkspace(targetName, repo.path, selectedMode);
    },
    [openMap, servers, bootMode, dismiss, onJumpWorkspace, toast, onCreateWorkspace],
  );

  const executeItem = useCallback(
    (item: WorkspaceLauncherItem, shiftKey: boolean) => {
      if (item.kind === "repo") {
        launchRepo(item.repo, shiftKey);
        return;
      }
      if (item.disabledReason !== null) return;
      const { id } = item.container;
      if (id === "open-sheet") {
        dismiss();
        onOpenNewSheet();
        return;
      }
      dismiss();
      if (id === "new-group") {
        onNewGroup();
      } else if (id === "ws-here") {
        const baseName = currentPath
          ? { name: currentPath.split("/").filter(Boolean).pop() || activeServer || "workspace" }
          : { name: activeServer || "workspace" };
        onCreateWorkspace(
          nextWorkspaceNameForRepo(baseName, servers),
          currentPath || undefined,
          "shell",
        );
      } else if (id === "ws-operator") {
        const baseName = activeServer ? { name: `${activeServer}-ops` } : { name: "operator" };
        onCreateWorkspace(
          nextWorkspaceNameForRepo(baseName, servers),
          currentPath || undefined,
          "operator",
        );
      } else if (id === "new-app-win") {
        onNewAppWindow();
      }
    },
    [
      launchRepo,
      dismiss,
      onOpenNewSheet,
      onNewGroup,
      currentPath,
      activeServer,
      servers,
      onCreateWorkspace,
      onNewAppWindow,
    ],
  );

  const handleScan = useCallback(() => {
    if (scanning) return;
    const dir = scanDir.trim() || "~/code";
    setScanning(true);
    void scanHopRepos(dir)
      .then((res) => {
        if (!mountedRef.current) return;
        setScanning(false);
        setHopData({ status: res.status, configPath: res.configPath, repos: res.repos });
        setRailKey(initialRailKey(res.status, res.repos, currentPath));
        setSelectedIdx(0);
        toast?.addToast(
          res.repos.length > 0
            ? `Registered ${res.repos.length} repos with hop`
            : "hop scan complete — no repositories found",
        );
      })
      .catch((err: unknown) => {
        if (!mountedRef.current) return;
        setScanning(false);
        const msg = err instanceof Error ? err.message : "Failed to run hop scan";
        toast?.addToast(msg, "error");
      });
  }, [scanning, scanDir, currentPath, toast]);

  useEffect(() => {
    if (phase !== "holding" && phase !== "bloomed") return;

    function onKeyDown(e: KeyboardEvent) {
      if (phaseRef.current === "holding") {
        if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          dismiss();
          return;
        }
        if (e.key === "ArrowDown" || e.key === "ArrowRight") {
          e.preventDefault();
          e.stopPropagation();
          stopRaf();
          setProgress(1);
          setPhase("bloomed");
        }
        return;
      }

      if (phaseRef.current !== "bloomed") return;

      const targetEl = e.target;
      const inTextInput =
        targetEl instanceof HTMLInputElement || targetEl instanceof HTMLTextAreaElement;

      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        if (filter) {
          setFilter("");
          setSelectedIdx(0);
          return;
        }
        dismiss();
        return;
      }

      if (e.key === "Tab") {
        e.preventDefault();
        e.stopPropagation();
        setBootMode((m) => cycleBootMode(m, e.shiftKey ? -1 : 1));
        return;
      }

      if (e.key === "ArrowDown") {
        if (items.length === 0) return;
        e.preventDefault();
        e.stopPropagation();
        setSelectedIdx((i) => (i + 1) % items.length);
        return;
      }

      if (e.key === "ArrowUp") {
        if (items.length === 0) return;
        e.preventDefault();
        e.stopPropagation();
        setSelectedIdx((i) => (i - 1 + items.length) % items.length);
        return;
      }

      if (
        (e.key === "ArrowLeft" || e.key === "ArrowRight") &&
        (!inTextInput || (targetEl === filterInputRef.current && filter === "")) &&
        railOrder.length > 1
      ) {
        e.preventDefault();
        e.stopPropagation();
        const delta = e.key === "ArrowRight" ? 1 : -1;
        const idx = railOrder.indexOf(railKey);
        const next = railOrder[(idx + delta + railOrder.length) % railOrder.length];
        if (next) {
          setFilter("");
          setRailKey(next);
          setSelectedIdx(0);
        }
        return;
      }

      if (e.key === "Enter") {
        if (
          railKey === "__setup" &&
          !filter &&
          hopData.status === "unconfigured" &&
          inTextInput &&
          targetEl !== filterInputRef.current
        ) {
          e.preventDefault();
          e.stopPropagation();
          handleScan();
          return;
        }
        const selected = items[boundedIdx];
        if (selected) {
          e.preventDefault();
          e.stopPropagation();
          executeItem(selected, e.shiftKey);
        }
        return;
      }

      if (!inTextInput && !e.metaKey && !e.ctrlKey && !e.altKey && e.key >= "1" && e.key <= "9") {
        const idx = Number(e.key) - 1;
        const chosen = items[idx];
        if (chosen) {
          e.preventDefault();
          e.stopPropagation();
          executeItem(chosen, e.shiftKey);
        }
      }
    }

    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [
    phase,
    filter,
    items,
    boundedIdx,
    railOrder,
    railKey,
    hopData.status,
    dismiss,
    stopRaf,
    setPhase,
    executeItem,
    handleScan,
  ]);

  if (phase === "idle" || phase === "arming") return null;

  const selectedItem = items[boundedIdx];
  let spatialBadge = "New Workspace";
  let spatialAppWide = false;

  if (phase === "holding") {
    spatialBadge = "Workspace · hop";
  } else if (railKey === "__setup" && !filter && hopData.status === "unconfigured") {
    spatialBadge = "Setup hop.yaml";
  } else if (selectedItem) {
    if (selectedItem.kind === "container") {
      const c = selectedItem.container;
      if (c.id === "new-group") {
        spatialBadge = activeServer ? `New Group in ${activeServer}` : "New Group";
      } else if (c.id === "new-app-win") {
        spatialBadge = "Duplicate App Window";
        spatialAppWide = true;
      } else if (c.id === "open-sheet") {
        spatialBadge = "Workspace · NewSheet";
      } else {
        spatialBadge = `+ ${c.name}`;
      }
    } else {
      const targetName = nextWorkspaceNameForRepo(selectedItem.repo, servers);
      spatialBadge = !selectedItem.repo.cloned
        ? `Clone & Create: ${targetName}`
        : `+ Workspace: ${targetName} (${BOOT_MODE_LABEL[bootMode]})`;
    }
  }

  const piePath = radialPiePath(progress, DIAL_CX, DIAL_CY, DIAL_R);
  const dashOffset = DIAL_CIRCUMFERENCE * (1 - progress);
  const singlePane = hopData.status === "missing";
  const reducedMotion = prefersReducedMotion();

  const spatialZoneClasses = spatialAppWide
    ? "inset-2"
    : sidebarOpen
      ? "left-2 top-[70px] bottom-7 w-[220px]"
      : "inset-4";

  return (
    <div
      data-testid="workspace-launcher-overlay"
      data-phase={phase}
      data-boot-mode={bootMode}
      className={`fixed inset-0 z-50 ${phase === "holding" ? "pointer-events-none" : ""}`}
    >
      {/* Backdrop scrim */}
      <div
        data-testid="workspace-launcher-scrim"
        onClick={phase === "bloomed" ? dismiss : undefined}
        className={`absolute inset-0 ${
          phase === "bloomed"
            ? "bg-bg-inset/65 pointer-events-auto"
            : "bg-bg-inset/45 pointer-events-none"
        }`}
      />

      {/* Spatial highlight anchored over sidebar workspace rail or frame */}
      <div
        data-testid="workspace-launcher-target-zone"
        className={`pointer-events-none absolute flex flex-col items-center justify-center rounded-md border-2 border-dashed border-accent-green bg-accent-green/10 ${
          reducedMotion ? "" : "transition-opacity"
        } ${spatialZoneClasses} ${phase === "bloomed" ? "opacity-45" : "opacity-100"}`}
      >
        <span
          data-testid="workspace-launcher-spatial-badge"
          className="absolute top-2.5 left-3 rounded border border-accent-green/40 bg-bg-card/90 px-2 py-0.5 font-mono text-[11px] text-accent-green"
        >
          {spatialBadge}
        </span>

        {phase === "holding" && (
          <div className="flex flex-col items-center gap-2">
            <div className="relative h-[76px] w-[76px]">
              <svg
                width="76"
                height="76"
                viewBox="0 0 76 76"
                aria-hidden="true"
                className="block"
              >
                <circle
                  cx={DIAL_CX}
                  cy={DIAL_CY}
                  r={DIAL_R}
                  className="fill-bg-card/90 stroke-border"
                  strokeWidth="2.5"
                />
                {piePath && <path d={piePath} className="fill-accent-green/25" />}
                <circle
                  cx={DIAL_CX}
                  cy={DIAL_CY}
                  r={DIAL_R}
                  fill="none"
                  className="stroke-accent-green"
                  strokeWidth="3"
                  strokeLinecap="round"
                  strokeDasharray={DIAL_CIRCUMFERENCE}
                  strokeDashoffset={dashOffset}
                  transform={`rotate(-90 ${DIAL_CX} ${DIAL_CY})`}
                />
              </svg>
              <span className="absolute inset-0 flex items-center justify-center font-mono text-lg font-bold text-accent-green">
                ◫
              </span>
            </div>
            <div className="rounded border border-border bg-bg-card/95 px-2.5 py-1 text-center font-mono">
              <div className="text-[11px] text-text-primary">
                Release → New Workspace sheet
              </div>
              <div className="text-[10px] text-text-secondary">
                Hold · ↓ launcher · Esc cancel · {Math.round(progress * 100)}%
              </div>
            </div>
          </div>
        )}
      </div>

      {/* Phase 2: Bloomed Design 2 two-pane launcher */}
      {phase === "bloomed" && (
        <div className="relative z-10 flex h-full w-full items-center justify-center p-4 pointer-events-none">
          <div
            ref={dialogRef}
            role="dialog"
            aria-modal="true"
            aria-label="New Workspace and Containers"
            tabIndex={-1}
            className={`pointer-events-auto flex w-full flex-col overflow-hidden rounded-md border border-border bg-bg-card font-mono shadow-xl outline-none ${
              singlePane ? "max-w-[520px]" : "max-w-[680px]"
            } max-h-[480px]`}
          >
            {/* Header */}
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-bg-inset px-3 py-2">
              <div className="flex items-center gap-2">
                <span className="text-xs font-semibold text-text-primary">
                  ◫ New Workspace &amp; Containers
                </span>
                {hopData.status === "ready" && (
                  <span className="rounded border border-accent-green/40 bg-accent-green/10 px-1.5 py-0.5 text-[10px] text-accent-green">
                    hop · {hopData.repos.length} repos
                  </span>
                )}
              </div>
              <button
                type="button"
                data-testid="workspace-boot-mode-toggle"
                onClick={() => setBootMode((m) => cycleBootMode(m, 1))}
                title="Cycle workspace boot mode (Tab)"
                className="inline-flex items-center gap-1.5 rounded border border-border bg-bg-card px-2 py-0.5 text-[11px] text-text-secondary hover:text-text-primary"
              >
                <kbd className="rounded border border-border bg-bg-inset px-1 text-[10px] text-text-secondary">
                  Tab
                </kbd>
                <span className={bootMode === "shell" ? "font-semibold text-accent-green" : ""}>
                  Shell
                </span>
                <span>/</span>
                <span className={bootMode === "agent" ? "font-semibold text-accent-green" : ""}>
                  Agent
                </span>
                <span>/</span>
                <span className={bootMode === "operator" ? "font-semibold text-accent-green" : ""}>
                  Operator
                </span>
              </button>
            </div>

            {/* Filter bar */}
            {hopData.status !== "missing" && (
              <div className="flex items-center gap-2 border-b border-border bg-bg-primary px-3 py-2">
                <span className="text-xs text-text-secondary">/</span>
                <input
                  ref={filterInputRef}
                  type="text"
                  value={filter}
                  onChange={(e) => {
                    setFilter(e.target.value);
                    setSelectedIdx(0);
                  }}
                  aria-label="Filter workspaces and hop repos"
                  placeholder="Filter all hop repos or containers…"
                  className="flex-1 bg-transparent text-xs text-text-primary outline-none placeholder:text-text-secondary"
                />
                {filter && (
                  <button
                    type="button"
                    onClick={() => {
                      setFilter("");
                      setSelectedIdx(0);
                      filterInputRef.current?.focus();
                    }}
                    className="rounded border border-border bg-bg-card px-1.5 py-0.5 text-[10px] text-text-secondary hover:text-text-primary"
                  >
                    Clear
                  </button>
                )}
              </div>
            )}

            {/* Two-pane body (collapses to single pane when hop is missing) */}
            <div
              className={`grid min-h-[260px] flex-1 overflow-hidden ${
                singlePane ? "grid-cols-1" : "grid-cols-[175px_1fr]"
              }`}
            >
              {!singlePane && (
                <div
                  role="tablist"
                  aria-label="Workspace categories"
                  className="flex flex-col gap-0.5 overflow-y-auto border-r border-border bg-bg-inset p-1.5"
                >
                  <button
                    type="button"
                    role="tab"
                    data-testid="rail-__containers"
                    aria-selected={railKey === "__containers" && !filter}
                    onClick={() => {
                      setFilter("");
                      setRailKey("__containers");
                      setSelectedIdx(0);
                    }}
                    className={`flex w-full items-center justify-between gap-1.5 rounded px-2 py-1.5 text-left text-[11.5px] ${
                      railKey === "__containers" && !filter
                        ? "border border-accent-green/45 bg-accent-green/10 font-semibold text-accent-green"
                        : "border border-transparent text-text-secondary hover:bg-bg-card hover:text-text-primary"
                    }`}
                  >
                    <span className="truncate">★ Containers</span>
                    <span className="text-[10px] opacity-75">
                      {WORKSPACE_CONTAINERS.length}
                    </span>
                  </button>
                  <div className="my-1 h-px bg-border" />
                  {hopData.status === "ready" ? (
                    hopGroups.map((g) => (
                      <button
                        key={g.key}
                        type="button"
                        role="tab"
                        data-testid={`rail-${g.key}`}
                        aria-selected={railKey === g.key && !filter}
                        onClick={() => {
                          setFilter("");
                          setRailKey(g.key);
                          setSelectedIdx(0);
                        }}
                        className={`flex w-full items-center justify-between gap-1.5 rounded px-2 py-1.5 text-left text-[11.5px] ${
                          railKey === g.key && !filter
                            ? "border border-accent-green/45 bg-accent-green/10 font-semibold text-accent-green"
                            : "border border-transparent text-text-secondary hover:bg-bg-card hover:text-text-primary"
                        }`}
                      >
                        <span className="truncate">◫ {g.label}</span>
                        <span className="text-[10px] opacity-75">{g.count}</span>
                      </button>
                    ))
                  ) : (
                    <button
                      type="button"
                      role="tab"
                      data-testid="rail-__setup"
                      aria-selected={railKey === "__setup" && !filter}
                      onClick={() => {
                        setFilter("");
                        setRailKey("__setup");
                        setSelectedIdx(0);
                      }}
                      className={`flex w-full items-center justify-between gap-1.5 rounded px-2 py-1.5 text-left text-[11.5px] ${
                        railKey === "__setup" && !filter
                          ? "border border-accent-green/45 bg-accent-green/10 font-semibold text-accent-green"
                          : "border border-transparent text-text-secondary hover:bg-bg-card hover:text-text-primary"
                      }`}
                    >
                      <span className="truncate">⚡ Setup hop</span>
                      <span className="text-[10px] opacity-75">scan</span>
                    </button>
                  )}
                </div>
              )}

              {/* Right pane */}
              <div className="flex flex-col gap-1 overflow-y-auto p-2">
                {railKey === "__setup" &&
                !filter &&
                hopData.status === "unconfigured" ? (
                  <div className="flex flex-col gap-2 rounded border border-dashed border-accent-green bg-accent-green/10 p-3">
                    <div className="text-xs font-semibold text-text-primary">
                      Set up ~/.config/hop/hop.yaml in one click
                    </div>
                    <div className="text-[11px] text-text-secondary">
                      <code>hop</code> is installed, but no repos are registered yet.
                      Scanning runs <code>hop add -r &lt;dir&gt;</code> and fills this
                      launcher immediately.
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <input
                        type="text"
                        value={scanDir}
                        onChange={(e) => setScanDir(e.target.value)}
                        aria-label="Directory to scan"
                        className="min-w-[160px] flex-1 rounded border border-border bg-bg-primary px-2 py-1 text-xs text-text-primary outline-none focus:border-accent-green"
                      />
                      <button
                        type="button"
                        disabled={scanning}
                        onClick={handleScan}
                        className="rounded border border-accent-green bg-accent-green px-3 py-1 text-xs font-semibold text-bg-primary hover:brightness-110 disabled:opacity-60"
                      >
                        {scanning ? "Scanning…" : "Scan with hop"}
                      </button>
                    </div>
                    <div className="text-[10px] text-text-secondary">
                      You can still use <strong>★ Containers</strong> on the left without
                      configuring hop.
                    </div>
                  </div>
                ) : items.length === 0 ? (
                  <div className="p-4 text-center text-xs text-text-secondary">
                    No matches for &ldquo;{filter}&rdquo;. Press <kbd>Esc</kbd> to clear.
                  </div>
                ) : (
                  items.map((item, idx) => {
                    const isSelected = idx === boundedIdx;
                    const quickKey =
                      idx < 9 ? (
                        <kbd className="rounded border border-border bg-bg-inset px-1 text-[10px] text-text-secondary">
                          {idx + 1}
                        </kbd>
                      ) : null;

                    if (item.kind === "container") {
                      const c = item.container;
                      const disabled = item.disabledReason !== null;
                      const subtitle =
                        c.id === "new-group" && activeServer
                          ? `Instant group in current workspace (${activeServer})`
                          : (c.id === "ws-here" || c.id === "ws-operator") && currentPath
                            ? `${c.subtitle} (${abbreviateHomePath(currentPath)})`
                            : c.subtitle;
                      return (
                        <button
                          key={c.id}
                          type="button"
                          disabled={disabled}
                          data-testid={`launcher-container-${c.id}`}
                          onMouseEnter={() => setSelectedIdx(idx)}
                          onClick={(e) => executeItem(item, e.shiftKey)}
                          className={`flex w-full items-center gap-2 rounded border px-2.5 py-2 text-left text-xs ${
                            disabled
                              ? "cursor-not-allowed border-border/50 bg-bg-primary/40 opacity-45"
                              : isSelected
                                ? "border-accent-green bg-accent-green/10"
                                : "border-border bg-bg-primary hover:border-accent-green/55"
                          }`}
                        >
                          <span className="w-4 shrink-0 text-center text-accent-green">
                            {c.glyph}
                          </span>
                          <span className="min-w-0 flex-1">
                            <span className="block truncate font-semibold text-text-primary">
                              {c.name}
                            </span>
                            <span className="block truncate text-[10px] text-text-secondary">
                              {subtitle}
                            </span>
                          </span>
                          <span className="flex shrink-0 items-center gap-1.5">
                            {disabled ? (
                              <span className="text-[10px] text-text-secondary">
                                {item.disabledReason}
                              </span>
                            ) : (
                              quickKey
                            )}
                          </span>
                        </button>
                      );
                    }

                    const repo = item.repo;
                    const openList = getOpenWorkspacesForRepo(repo, openMap);
                    const nextName = nextWorkspaceNameForRepo(repo, servers);
                    const displayPath = abbreviateHomePath(repo.path);
                    return (
                      <div
                        key={`${repo.group}:${repo.name}:${repo.path}`}
                        role="button"
                        tabIndex={-1}
                        data-testid={`launcher-repo-${repo.name}`}
                        onMouseEnter={() => setSelectedIdx(idx)}
                        onClick={(e) => {
                          if (
                            e.target instanceof Element &&
                            e.target.closest("[data-jump-ws]")
                          ) {
                            return;
                          }
                          executeItem(item, e.shiftKey);
                        }}
                        className={`flex w-full cursor-pointer items-center gap-2 rounded border px-2.5 py-2 text-left text-xs ${
                          isSelected
                            ? "border-accent-green bg-accent-green/10"
                            : "border-border bg-bg-primary hover:border-accent-green/55"
                        }`}
                      >
                        <span className="w-4 shrink-0 text-center text-accent-green">
                          {repo.cloned ? "◫" : "⇣"}
                        </span>
                        <span className="min-w-0 flex-1">
                          <span className="block truncate font-semibold text-text-primary">
                            {repo.name}
                          </span>
                          <span className="block truncate text-[10px] text-text-secondary">
                            {displayPath}
                          </span>
                        </span>
                        <span className="flex shrink-0 items-center gap-1.5">
                          {filter && (
                            <span className="rounded border border-border bg-bg-inset px-1.5 py-0.5 text-[10px] text-text-secondary">
                              {repo.group}
                            </span>
                          )}
                          {!repo.cloned ? (
                            <span className="rounded border border-amber-500/40 bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-400">
                              not cloned · clone
                            </span>
                          ) : openList.length > 0 ? (
                            <>
                              <span className="rounded border border-accent-green/40 bg-accent-green/10 px-1.5 py-0.5 text-[10px] text-accent-green">
                                {openList.length} open
                              </span>
                              <span className="rounded border border-border bg-bg-inset px-1.5 py-0.5 text-[10px] text-text-secondary">
                                → {nextName}
                              </span>
                              <button
                                type="button"
                                data-jump-ws={openList[0]}
                                title={`Jump to ${openList[0]} (⇧Enter)`}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  dismiss();
                                  onJumpWorkspace(openList[0]);
                                }}
                                className="rounded border border-border bg-bg-card px-1.5 py-0.5 text-[10px] text-text-secondary hover:border-accent-green hover:text-text-primary"
                              >
                                Jump ↗
                              </button>
                            </>
                          ) : (
                            <span className="rounded border border-border bg-bg-inset px-1.5 py-0.5 text-[10px] text-text-secondary">
                              + {BOOT_MODE_LABEL[bootMode].toLowerCase()}
                            </span>
                          )}
                          {quickKey}
                        </span>
                      </div>
                    );
                  })
                )}
              </div>
            </div>

            {/* Footer */}
            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border bg-bg-inset px-3 py-1.5 text-[10px] text-text-secondary">
              <span>
                <kbd>↑↓</kbd> pick · <kbd>←→</kbd> groups · <kbd>Enter</kbd> create
                workspace · <kbd>⇧Enter</kbd> jump if open · <kbd>1–9</kbd> quick
              </span>
              <span>
                <kbd>Tab</kbd> boot mode · <kbd>Esc</kbd> dismiss
              </span>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
