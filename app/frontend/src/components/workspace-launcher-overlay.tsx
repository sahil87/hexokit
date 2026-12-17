import {
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import {
  addHopRepo,
  cloneHopRepo,
  cloneHopWorkspace,
  getHopRepos,
  removeHopRepo,
  scanHopRepos,
  type CloneHopWorkspaceRequest,
  type HopRepo,
  type HopReposResponse,
} from "@/api/client";
import { useDirectorySuggestions } from "@/components/folder-path-input";
import { useOptionalToast } from "@/components/toast";
import { useOccludes } from "@/hooks/use-occludes";
import { abbreviateHomePath } from "@/lib/format";
import { prefersReducedMotion } from "@/lib/motion";
import { deriveNameFromPath } from "@/lib/names";
import {
  BOOT_MODE_LABEL,
  LAUNCHER_BOOT_MODES,
  WORKSPACE_CONTAINERS,
  WORKSPACE_LAUNCHER_HOLD_MS,
  WORKSPACE_LAUNCHER_TAP_GRACE_MS,
  cycleBootMode,
  deriveHopGroups,
  deriveRepoNameFromUrl,
  detectLauncherQueryKind,
  filterWorkspaceLauncherItems,
  getOpenWorkspacesForRepo,
  initialRailKey,
  nextWorkspaceNameForRepo,
  openWorkspacesByPath,
  radialPiePath,
  type HopStatusFilter,
  type LauncherBootMode,
  type WorkspaceBootMode,
  type WorkspaceLauncherDrawer,
  type WorkspaceLauncherItem,
  type WorkspaceLauncherRailKey,
  type WorkspaceLauncherRequestOptions,
} from "@/lib/workspace-launcher";
import type { ProjectSession } from "@/types";

export type WorkspaceLauncherPhase = "idle" | "arming" | "holding" | "bloomed";

export interface WorkspaceLauncherController {
  startHold: () => void;
  releaseHold: () => void;
  openBloomed: (optsOrRail?: WorkspaceLauncherRailKey | WorkspaceLauncherRequestOptions) => void;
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
  onCloneWorkspace?: (req: CloneHopWorkspaceRequest) => void;
  onJumpWorkspace: (server: string) => void;
  onPhaseChange?: (phase: WorkspaceLauncherPhase) => void;
}

interface SpatialRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

interface BatchCloneItem {
  repo: HopRepo;
  status: "pending" | "cloning" | "done" | "error";
  error?: string;
}

interface BatchCloneState {
  running: boolean;
  items: BatchCloneItem[];
}

type SpatialTargetMode = "sidebar" | "group" | "app-window";

const DIAL_CX = 38;
const DIAL_CY = 38;
const DIAL_R = 30;
const DIAL_CIRCUMFERENCE = 2 * Math.PI * DIAL_R;

function measureSpatialZone(
  mode: SpatialTargetMode,
  sidebarOpen: boolean,
  activeServer: string,
): SpatialRect | null {
  if (mode === "app-window" || !sidebarOpen) {
    return null;
  }
  const aside = document.querySelector<HTMLElement>('aside[aria-label="Sidebar"]');
  if (!aside) return null;

  if (mode === "group" && activeServer) {
    const escaped =
      typeof CSS !== "undefined" && typeof CSS.escape === "function"
        ? CSS.escape(activeServer)
        : activeServer.replace(/"/g, '\\"');
    const section = aside.querySelector<HTMLElement>(`[data-server="${escaped}"]`);
    if (section) {
      const sr = section.getBoundingClientRect();
      if (sr.width > 0 && sr.height > 0) {
        return { left: sr.left, top: sr.top, width: sr.width, height: sr.height };
      }
    }
  }

  const rect = aside.getBoundingClientRect();
  if (rect.width > 0 && rect.height > 0) {
    return { left: rect.left, top: rect.top, width: rect.width, height: rect.height };
  }
  return null;
}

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
  onCloneWorkspace,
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
  const [bootMode, setBootMode] = useState<LauncherBootMode>("shell");
  const [railKey, setRailKey] = useState<WorkspaceLauncherRailKey>("__containers");
  const [filter, setFilter] = useState("");
  const [statusFilter, setStatusFilter] = useState<HopStatusFilter>("all");
  const [selectedIdx, setSelectedIdx] = useState(0);

  // Header drawers: "scan" or "add"
  const [activeDrawer, setActiveDrawer] = useState<WorkspaceLauncherDrawer | null>(null);
  const [scanDir, setScanDir] = useState("~/code");
  const [scanGroup, setScanGroup] = useState("");
  const [scanDepth, setScanDepth] = useState(3);
  const [scanning, setScanning] = useState(false);
  const [scanPreview, setScanPreview] = useState<string | null>(null);

  const [addTab, setAddTab] = useState<"url" | "dir">("url");
  const [addUrl, setAddUrl] = useState("");
  const [addDir, setAddDir] = useState("");
  const [addGroup, setAddGroup] = useState("");
  const [addingDir, setAddingDir] = useState(false);

  // Lazy worktrees + inline rm + batch C2 state
  const [expandedWorktrees, setExpandedWorktrees] = useState<Record<string, boolean>>({});
  const [confirmRmRepo, setConfirmRmRepo] = useState<string | null>(null);
  const [removingRepo, setRemovingRepo] = useState<string | null>(null);
  const [batchClone, setBatchClone] = useState<BatchCloneState | null>(null);
  const [measuredRect, setMeasuredRect] = useState<SpatialRect | null>(null);

  const {
    suggestions: dirSuggestions,
    loading: dirSuggestionsLoading,
    request: requestDirSuggestions,
    clear: clearDirSuggestions,
  } = useDirectorySuggestions();

  const phaseRef = useRef<WorkspaceLauncherPhase>("idle");
  const rafRef = useRef<number | null>(null);
  const mountedRef = useRef(true);
  const fetchGenRef = useRef(0);
  const batchCancelRef = useRef(false);
  const previousFocusRef = useRef<HTMLElement | null>(null);
  const dialogRef = useRef<HTMLDivElement | null>(null);
  const filterInputRef = useRef<HTMLInputElement | null>(null);
  const scanDrawerRef = useRef<HTMLDivElement | null>(null);
  const addDrawerRef = useRef<HTMLDivElement | null>(null);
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
    fetchGenRef.current += 1;
    batchCancelRef.current = true;
    clearDirSuggestions();
    setProgress(0);
    setFilter("");
    setStatusFilter("all");
    setSelectedIdx(0);
    setActiveDrawer(null);
    setScanPreview(null);
    setExpandedWorktrees({});
    setConfirmRmRepo(null);
    setRemovingRepo(null);
    setBatchClone(null);
    explicitRailRef.current = null;
    setPhase("idle");
    restorePreviousFocus();
  }, [stopRaf, clearDirSuggestions, setPhase, restorePreviousFocus]);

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

        if (res.status === "ready") {
          void getHopRepos({ trees: true })
            .then((treesRes) => {
              if (!mountedRef.current || fetchGenRef.current !== gen) return;
              if (treesRes.status === "ready") {
                setHopData(treesRes);
              }
            })
            .catch(() => {
              // Lazy worktrees degrade silently — initial fast repo list remains intact.
            });
        }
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
    setStatusFilter("all");
    setSelectedIdx(0);
    setActiveDrawer(null);
    setScanPreview(null);
    setConfirmRmRepo(null);
    setBatchClone(null);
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
    fetchGenRef.current += 1;
    setProgress(0);
    setPhase("idle");
    previousFocusRef.current = null;
    onOpenNewSheet();
  }, [stopRaf, setPhase, onOpenNewSheet]);

  const openBloomed = useCallback(
    (optsOrRail?: WorkspaceLauncherRailKey | WorkspaceLauncherRequestOptions) => {
      stopRaf();
      const opts: WorkspaceLauncherRequestOptions =
        typeof optsOrRail === "string"
          ? { initialRail: optsOrRail }
          : (optsOrRail ?? {});
      previousFocusRef.current =
        document.activeElement instanceof HTMLElement ? document.activeElement : null;
      explicitRailRef.current = opts.initialRail ?? null;
      setFilter("");
      setStatusFilter("all");
      setSelectedIdx(0);
      setActiveDrawer(opts.openDrawer ?? null);
      setScanPreview(null);
      setConfirmRmRepo(null);
      setBatchClone(null);
      setProgress(1);
      if (opts.initialRail) setRailKey(opts.initialRail);
      setPhase("bloomed");
      fetchHopSnapshot(opts.initialRail);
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

  // Pure 1-9 quick-launch: focus dialog container on bloom, never auto-focus filter input.
  useEffect(() => {
    if (phase !== "bloomed") return;
    dialogRef.current?.focus();
  }, [phase]);

  const queryKind = useMemo(() => detectLauncherQueryKind(filter), [filter]);
  const trimmedFilter = filter.trim();

  // Smart Filter path autocomplete via /api/directories.
  useEffect(() => {
    if (phase !== "bloomed" || queryKind !== "path") {
      clearDirSuggestions();
      return;
    }
    requestDirSuggestions(trimmedFilter);
  }, [phase, queryKind, trimmedFilter, requestDirSuggestions, clearDirSuggestions]);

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

  const defaultTargetGroup = useMemo(() => {
    if (railKey !== "__containers" && railKey !== "__setup") return railKey;
    return hopGroups[0]?.key ?? "default";
  }, [railKey, hopGroups]);

  const railOrder = useMemo<WorkspaceLauncherRailKey[]>(() => {
    if (hopData.status === "missing") return ["__containers"];
    if (hopData.status === "unconfigured") return ["__containers", "__setup"];
    return ["__containers", ...hopGroups.map((g) => g.key)];
  }, [hopData.status, hopGroups]);

  const activeGroupRepos = useMemo(() => {
    if (railKey === "__containers" || railKey === "__setup") return [];
    return hopData.repos.filter((r) => (r.group || "default") === railKey);
  }, [hopData.repos, railKey]);

  const activeGroupCounts = useMemo(() => {
    let open = 0;
    let uncloned = 0;
    for (const r of activeGroupRepos) {
      if (getOpenWorkspacesForRepo(r, openMap).length > 0) open += 1;
      if (!r.cloned) uncloned += 1;
    }
    return { all: activeGroupRepos.length, open, uncloned };
  }, [activeGroupRepos, openMap]);

  const missingRepos = useMemo(
    () => hopData.repos.filter((r) => !r.cloned),
    [hopData.repos],
  );

  const items = useMemo(
    () =>
      filterWorkspaceLauncherItems(
        railKey,
        queryKind === "url" || queryKind === "path" ? "" : filter,
        hopData.repos,
        WORKSPACE_CONTAINERS,
        hopData.status,
        containerCtx,
        statusFilter,
        openMap,
      ),
    [railKey, queryKind, filter, hopData.repos, hopData.status, containerCtx, statusFilter, openMap],
  );

  const displayItems = useMemo(
    () => (queryKind === "url" || queryKind === "path" ? [] : items),
    [queryKind, items],
  );

  const boundedIdx =
    displayItems.length === 0
      ? 0
      : Math.max(0, Math.min(selectedIdx, displayItems.length - 1));

  const launchC1CloneWorkspace = useCallback(
    (req: CloneHopWorkspaceRequest) => {
      dismiss();
      if (onCloneWorkspace) {
        onCloneWorkspace(req);
        return;
      }
      void cloneHopWorkspace(req).catch((err: unknown) => {
        const msg = err instanceof Error ? err.message : "Failed to start clone workspace";
        toast?.addToast(msg, "error");
      });
    },
    [dismiss, onCloneWorkspace, toast],
  );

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

      if (!repo.cloned) {
        launchC1CloneWorkspace({
          server: targetName,
          name: repo.name,
          bootMode: selectedMode,
        });
        return;
      }

      dismiss();
      onCreateWorkspace(targetName, repo.path, selectedMode);
    },
    [openMap, servers, bootMode, dismiss, onJumpWorkspace, launchC1CloneWorkspace, onCreateWorkspace],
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
          ? { name: deriveNameFromPath(currentPath) || activeServer || "workspace" }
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

  const handleSmartUrlClone = useCallback(
    (rawUrl: string, group?: string) => {
      const repoName = deriveRepoNameFromUrl(rawUrl);
      const targetName = nextWorkspaceNameForRepo({ name: repoName }, servers);
      launchC1CloneWorkspace({
        server: targetName,
        url: rawUrl,
        ...(group ? { group } : {}),
        bootMode,
      });
    },
    [servers, bootMode, launchC1CloneWorkspace],
  );

  const handleAddAndOpenDir = useCallback(
    (dir: string, group?: string) => {
      const cleanDir = dir.trim();
      if (!cleanDir || addingDir) return;
      setAddingDir(true);
      const gen = ++fetchGenRef.current;
      void addHopRepo(cleanDir, group || undefined)
        .then((res) => {
          if (!mountedRef.current) return;
          setAddingDir(false);
          if (fetchGenRef.current === gen) {
            fetchGenRef.current += 1;
            setHopData({ status: res.status, configPath: res.configPath, repos: res.repos });
          }
          const targetName = nextWorkspaceNameForRepo(
            { name: deriveNameFromPath(cleanDir) || "workspace" },
            servers,
          );
          dismiss();
          onCreateWorkspace(targetName, cleanDir, bootMode);
        })
        .catch((err: unknown) => {
          if (!mountedRef.current) return;
          setAddingDir(false);
          const msg = err instanceof Error ? err.message : "Failed to register directory with hop";
          toast?.addToast(msg, "error");
        });
    },
    [addingDir, servers, bootMode, dismiss, onCreateWorkspace, toast],
  );

  const handleOpenUnregisteredDir = useCallback(
    (dir: string) => {
      const cleanDir = dir.trim();
      if (!cleanDir) return;
      const targetName = nextWorkspaceNameForRepo(
        { name: deriveNameFromPath(cleanDir) || "workspace" },
        servers,
      );
      dismiss();
      onCreateWorkspace(targetName, cleanDir, bootMode);
    },
    [servers, bootMode, dismiss, onCreateWorkspace],
  );

  const handleScan = useCallback(
    (dryRun = false) => {
      if (scanning) return;
      const dir = scanDir.trim() || "~/code";
      const group = scanGroup.trim();
      setScanning(true);
      if (!dryRun) setScanPreview(null);
      void scanHopRepos(dir, {
        depth: scanDepth,
        ...(group ? { group } : {}),
        dryRun,
      })
        .then((res) => {
          if (!mountedRef.current) return;
          setScanning(false);
          if (dryRun) {
            setScanPreview(res.output || "(no changes)");
            return;
          }
          fetchGenRef.current += 1;
          setScanPreview(null);
          setActiveDrawer(null);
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
    },
    [scanning, scanDir, scanGroup, scanDepth, currentPath, toast],
  );

  const handleSubmitAddDrawer = useCallback(() => {
    if (addTab === "url") {
      if (detectLauncherQueryKind(addUrl) === "url") {
        handleSmartUrlClone(addUrl.trim(), addGroup.trim() || defaultTargetGroup);
      }
      return;
    }
    if (addDir.trim()) {
      handleAddAndOpenDir(addDir.trim(), addGroup.trim() || defaultTargetGroup);
    }
  }, [addTab, addUrl, addDir, addGroup, defaultTargetGroup, handleSmartUrlClone, handleAddAndOpenDir]);

  const handleRemoveRepo = useCallback(
    (name: string) => {
      if (removingRepo) return;
      setRemovingRepo(name);
      void removeHopRepo(name)
        .then((res) => {
          if (!mountedRef.current) return;
          fetchGenRef.current += 1;
          setRemovingRepo(null);
          setConfirmRmRepo(null);
          setHopData(res);
          const nextGroups = deriveHopGroups(res.repos);
          if (
            railKey !== "__containers" &&
            railKey !== "__setup" &&
            !nextGroups.some((g) => g.key === railKey)
          ) {
            setRailKey(initialRailKey(res.status, res.repos, currentPath));
          }
          setSelectedIdx(0);
          toast?.addToast(`Removed ${name} from hop`);
        })
        .catch((err: unknown) => {
          if (!mountedRef.current) return;
          setRemovingRepo(null);
          const msg = err instanceof Error ? err.message : "Failed to remove repo from hop";
          toast?.addToast(msg, "error");
        });
    },
    [removingRepo, railKey, currentPath, toast],
  );

  const handleBatchCloneMissing = useCallback(async () => {
    if (batchClone?.running || missingRepos.length === 0) return;
    batchCancelRef.current = false;
    const initialItems: BatchCloneItem[] = missingRepos.map((repo) => ({
      repo,
      status: "pending",
    }));
    setBatchClone({ running: true, items: initialItems });

    for (let i = 0; i < initialItems.length; i++) {
      if (batchCancelRef.current || !mountedRef.current || phaseRef.current !== "bloomed") {
        break;
      }
      const target = initialItems[i].repo;
      setBatchClone((prev) =>
        prev
          ? {
              ...prev,
              items: prev.items.map((it, idx) =>
                idx === i ? { ...it, status: "cloning" } : it,
              ),
            }
          : null,
      );
      try {
        const res = await cloneHopRepo(target.name);
        if (!mountedRef.current) return;
        fetchGenRef.current += 1;
        setHopData((prev) => ({
          ...prev,
          repos: prev.repos.map((r) =>
            r.name === target.name ? { ...r, ...res.repo, cloned: true } : r,
          ),
        }));
        setBatchClone((prev) =>
          prev
            ? {
                ...prev,
                items: prev.items.map((it, idx) =>
                  idx === i ? { ...it, status: "done" } : it,
                ),
              }
            : null,
        );
      } catch (err: unknown) {
        if (!mountedRef.current) return;
        const msg = err instanceof Error ? err.message : "Clone failed";
        setBatchClone((prev) =>
          prev
            ? {
                ...prev,
                items: prev.items.map((it, idx) =>
                  idx === i ? { ...it, status: "error", error: msg } : it,
                ),
              }
            : null,
        );
      }
    }

    if (mountedRef.current) {
      setBatchClone((prev) => (prev ? { ...prev, running: false } : null));
    }
  }, [batchClone?.running, missingRepos]);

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
        targetEl instanceof HTMLInputElement ||
        targetEl instanceof HTMLTextAreaElement ||
        targetEl instanceof HTMLSelectElement;

      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        if (confirmRmRepo !== null) {
          setConfirmRmRepo(null);
          return;
        }
        if (activeDrawer !== null) {
          setActiveDrawer(null);
          dialogRef.current?.focus();
          return;
        }
        if (filterInputRef.current && targetEl === filterInputRef.current) {
          if (filter) {
            setFilter("");
            setSelectedIdx(0);
          } else {
            filterInputRef.current.blur();
            dialogRef.current?.focus();
          }
          return;
        }
        if (filter) {
          setFilter("");
          setSelectedIdx(0);
          return;
        }
        dismiss();
        return;
      }

      if (e.key === "Tab" && activeDrawer === null) {
        e.preventDefault();
        e.stopPropagation();
        setBootMode((m) => cycleBootMode(m, e.shiftKey ? -1 : 1));
        return;
      }

      if (
        !inTextInput &&
        activeDrawer === null &&
        e.key === "/" &&
        !e.metaKey &&
        !e.ctrlKey &&
        !e.altKey &&
        hopData.status !== "missing"
      ) {
        e.preventDefault();
        e.stopPropagation();
        filterInputRef.current?.focus();
        return;
      }

      if (e.key === "ArrowDown") {
        if (activeDrawer !== null || targetEl instanceof HTMLSelectElement) return;
        if (displayItems.length === 0) return;
        e.preventDefault();
        e.stopPropagation();
        setSelectedIdx((i) => (i + 1) % displayItems.length);
        return;
      }

      if (e.key === "ArrowUp") {
        if (activeDrawer !== null || targetEl instanceof HTMLSelectElement) return;
        if (displayItems.length === 0) return;
        e.preventDefault();
        e.stopPropagation();
        setSelectedIdx((i) => (i - 1 + displayItems.length) % displayItems.length);
        return;
      }

      if (
        activeDrawer === null &&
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
          setStatusFilter("all");
          setRailKey(next);
          setSelectedIdx(0);
        }
        return;
      }

      if (e.key === "Enter") {
        const insideScanDrawer =
          targetEl instanceof Node && Boolean(scanDrawerRef.current?.contains(targetEl));
        const insideAddDrawer =
          targetEl instanceof Node && Boolean(addDrawerRef.current?.contains(targetEl));

        if (insideScanDrawer) {
          if (targetEl instanceof HTMLInputElement) {
            e.preventDefault();
            e.stopPropagation();
            handleScan(false);
          }
          return;
        }
        if (insideAddDrawer) {
          if (targetEl instanceof HTMLInputElement) {
            e.preventDefault();
            e.stopPropagation();
            handleSubmitAddDrawer();
          }
          return;
        }
        if (activeDrawer !== null) {
          return;
        }
        if (
          targetEl instanceof HTMLButtonElement ||
          targetEl instanceof HTMLSelectElement
        ) {
          return;
        }

        if (queryKind === "url") {
          e.preventDefault();
          e.stopPropagation();
          handleSmartUrlClone(trimmedFilter, defaultTargetGroup);
          return;
        }
        if (queryKind === "path") {
          e.preventDefault();
          e.stopPropagation();
          handleAddAndOpenDir(trimmedFilter, defaultTargetGroup);
          return;
        }
        if (
          railKey === "__setup" &&
          !filter &&
          hopData.status === "unconfigured" &&
          inTextInput &&
          targetEl !== filterInputRef.current
        ) {
          e.preventDefault();
          e.stopPropagation();
          handleScan(false);
          return;
        }
        const selected = displayItems[boundedIdx];
        if (selected) {
          e.preventDefault();
          e.stopPropagation();
          executeItem(selected, e.shiftKey);
        }
        return;
      }

      if (
        !inTextInput &&
        activeDrawer === null &&
        !e.metaKey &&
        !e.ctrlKey &&
        !e.altKey
      ) {
        const codeMatch = /^Digit([1-9])$/.exec(e.code);
        const digit = codeMatch
          ? codeMatch[1]
          : e.key >= "1" && e.key <= "9"
            ? e.key
            : null;
        if (digit) {
          const idx = Number(digit) - 1;
          const chosen = displayItems[idx];
          if (chosen) {
            e.preventDefault();
            e.stopPropagation();
            executeItem(chosen, e.shiftKey);
          }
        }
      }
    }

    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [
    phase,
    filter,
    queryKind,
    trimmedFilter,
    defaultTargetGroup,
    displayItems,
    boundedIdx,
    railOrder,
    railKey,
    hopData.status,
    activeDrawer,
    confirmRmRepo,
    dismiss,
    stopRaf,
    setPhase,
    executeItem,
    handleScan,
    handleSubmitAddDrawer,
    handleSmartUrlClone,
    handleAddAndOpenDir,
  ]);

  const selectedItem = displayItems[boundedIdx];
  let spatialBadge = "New Workspace";
  let spatialMode: SpatialTargetMode = "sidebar";

  if (phase === "holding") {
    spatialBadge = "Workspace · hop";
  } else if (queryKind === "url") {
    const repoName = deriveRepoNameFromUrl(trimmedFilter);
    spatialBadge = `Clone & Create: ${nextWorkspaceNameForRepo({ name: repoName }, servers)}`;
  } else if (queryKind === "path") {
    const base = deriveNameFromPath(trimmedFilter) || "workspace";
    spatialBadge = `+ Workspace: ${nextWorkspaceNameForRepo({ name: base }, servers)}`;
  } else if (railKey === "__setup" && !filter && hopData.status === "unconfigured") {
    spatialBadge = "Setup hop.yaml";
  } else if (selectedItem) {
    if (selectedItem.kind === "container") {
      const c = selectedItem.container;
      if (c.id === "new-group") {
        spatialBadge = activeServer ? `New Group in ${activeServer}` : "New Group";
        spatialMode = "group";
      } else if (c.id === "new-app-win") {
        spatialBadge = "Duplicate App Window";
        spatialMode = "app-window";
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

  useEffect(() => {
    if (phase !== "holding" && phase !== "bloomed") {
      setMeasuredRect(null);
      return;
    }
    const update = () => {
      setMeasuredRect(measureSpatialZone(spatialMode, sidebarOpen, activeServer));
    };
    update();
    window.addEventListener("resize", update);
    return () => window.removeEventListener("resize", update);
  }, [phase, spatialMode, sidebarOpen, activeServer]);

  if (phase === "idle" || phase === "arming") return null;

  const piePath = radialPiePath(progress, DIAL_CX, DIAL_CY, DIAL_R);
  const dashOffset = DIAL_CIRCUMFERENCE * (1 - progress);
  const singlePane = hopData.status === "missing";
  const reducedMotion = prefersReducedMotion();

  const spatialZoneStyle = measuredRect
    ? {
        left: `${measuredRect.left}px`,
        top: `${measuredRect.top}px`,
        width: `${measuredRect.width}px`,
        height: `${measuredRect.height}px`,
      }
    : undefined;
  const spatialZoneFallbackClass = measuredRect
    ? ""
    : spatialMode === "app-window"
      ? "inset-2"
      : "inset-4";
  const badgeTopClass =
    spatialMode === "app-window" || (measuredRect && measuredRect.top < 14)
      ? "top-1.5"
      : "-top-2.5";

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

      {/* Live-measured spatial highlight anchored over sidebar, active workspace section, or viewport */}
      <div
        data-testid="workspace-launcher-target-zone"
        style={spatialZoneStyle}
        className={`pointer-events-none absolute flex flex-col items-center justify-center rounded-md border-2 border-dashed border-accent-green bg-accent-green/10 ${
          reducedMotion ? "" : "transition-opacity"
        } ${spatialZoneFallbackClass} ${phase === "bloomed" ? "opacity-45" : "opacity-100"}`}
      >
        <span
          data-testid="workspace-launcher-spatial-badge"
          className={`absolute ${badgeTopClass} left-1/2 -translate-x-1/2 whitespace-nowrap rounded border border-accent-green/50 bg-bg-card px-2 py-0.5 font-mono text-[11px] font-medium text-accent-green shadow-sm`}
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

      {/* Phase 2: Bloomed two-pane launcher */}
      {phase === "bloomed" && (
        <div className="relative z-10 flex h-full w-full items-center justify-center p-4 pointer-events-none">
          <div
            ref={dialogRef}
            role="dialog"
            aria-modal="true"
            aria-label="New Workspace and Containers"
            tabIndex={-1}
            className={`pointer-events-auto flex w-full flex-col overflow-hidden rounded-md border border-border bg-bg-card font-mono shadow-xl outline-none ${
              singlePane ? "max-w-[540px]" : "max-w-[700px]"
            } max-h-[540px]`}
          >
            {/* Header */}
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-bg-inset px-3 py-2">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="text-xs font-semibold text-text-primary">
                  ◫ New Workspace &amp; Containers
                </span>
                {hopData.status === "ready" && (
                  <span className="rounded border border-accent-green/40 bg-accent-green/10 px-1.5 py-0.5 text-[10px] text-accent-green">
                    hop · {hopData.repos.length} repos
                  </span>
                )}
                {hopData.status !== "missing" && (
                  <>
                    <button
                      type="button"
                      data-testid="launcher-scan-toggle"
                      onClick={() =>
                        setActiveDrawer((d) => (d === "scan" ? null : "scan"))
                      }
                      className={`rounded border px-1.5 py-0.5 text-[10px] transition-colors ${
                        activeDrawer === "scan"
                          ? "border-accent-green bg-accent-green/15 text-accent-green"
                          : "border-border bg-bg-card text-text-secondary hover:border-accent-green hover:text-text-primary"
                      }`}
                    >
                      ↻ Scan
                    </button>
                    <button
                      type="button"
                      data-testid="launcher-add-toggle"
                      onClick={() =>
                        setActiveDrawer((d) => (d === "add" ? null : "add"))
                      }
                      className={`rounded border px-1.5 py-0.5 text-[10px] transition-colors ${
                        activeDrawer === "add"
                          ? "border-accent-green bg-accent-green/15 text-accent-green"
                          : "border-border bg-bg-card text-text-secondary hover:border-accent-green hover:text-text-primary"
                      }`}
                    >
                      + Add / URL
                    </button>
                  </>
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
                {LAUNCHER_BOOT_MODES.map((m, i) => (
                  <span key={m} className="inline-flex items-center gap-1.5">
                    {i > 0 && <span>/</span>}
                    <span className={bootMode === m ? "font-semibold text-accent-green" : ""}>
                      {BOOT_MODE_LABEL[m]}
                    </span>
                  </span>
                ))}
              </button>
            </div>

            {/* Always-on inline Scan drawer */}
            {activeDrawer === "scan" && hopData.status !== "missing" && (
              <div
                ref={scanDrawerRef}
                data-testid="launcher-scan-drawer"
                className="flex flex-col gap-2 border-b border-border bg-bg-primary/90 px-3 py-2.5 text-xs"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <input
                    type="text"
                    value={scanDir}
                    onChange={(e) => setScanDir(e.target.value)}
                    aria-label="Scan directory"
                    placeholder="~/code"
                    className="min-w-[140px] flex-1 rounded border border-border bg-bg-inset px-2 py-1 text-xs text-text-primary outline-none focus:border-accent-green"
                  />
                  <input
                    type="text"
                    value={scanGroup}
                    onChange={(e) => setScanGroup(e.target.value)}
                    aria-label="Scan group"
                    placeholder="group (optional)"
                    className="w-[130px] rounded border border-border bg-bg-inset px-2 py-1 text-xs text-text-primary outline-none focus:border-accent-green"
                  />
                  <select
                    aria-label="Scan depth"
                    value={scanDepth}
                    onChange={(e) => setScanDepth(Number(e.target.value))}
                    className="rounded border border-border bg-bg-inset px-1.5 py-1 text-xs text-text-primary outline-none focus:border-accent-green"
                  >
                    {[1, 2, 3, 4, 5].map((d) => (
                      <option key={d} value={d}>
                        depth {d}
                      </option>
                    ))}
                  </select>
                  <button
                    type="button"
                    disabled={scanning}
                    onClick={() => handleScan(true)}
                    className="rounded border border-border bg-bg-card px-2 py-1 text-[11px] text-text-primary hover:border-accent-green disabled:opacity-60"
                  >
                    Preview (-p)
                  </button>
                  <button
                    type="button"
                    disabled={scanning}
                    onClick={() => handleScan(false)}
                    className="rounded border border-accent-green bg-accent-green px-2.5 py-1 text-[11px] font-semibold text-bg-primary hover:brightness-110 disabled:opacity-60"
                  >
                    {scanning ? "Scanning…" : "Scan & Register"}
                  </button>
                </div>
                {scanPreview !== null && (
                  <div
                    data-testid="launcher-scan-preview"
                    className="flex flex-col gap-1.5 rounded border border-border bg-bg-inset p-2"
                  >
                    <pre className="max-h-24 overflow-y-auto whitespace-pre-wrap text-[10px] text-text-secondary">
                      {scanPreview}
                    </pre>
                    <div className="flex justify-end gap-2">
                      <button
                        type="button"
                        onClick={() => setScanPreview(null)}
                        className="rounded border border-border px-2 py-0.5 text-[10px] text-text-secondary hover:text-text-primary"
                      >
                        Discard
                      </button>
                      <button
                        type="button"
                        disabled={scanning}
                        onClick={() => handleScan(false)}
                        className="rounded border border-accent-green bg-accent-green/20 px-2 py-0.5 text-[10px] font-semibold text-accent-green hover:bg-accent-green/30"
                      >
                        Apply now
                      </button>
                    </div>
                  </div>
                )}
              </div>
            )}

            {/* Always-on inline + Add / URL drawer */}
            {activeDrawer === "add" && hopData.status !== "missing" && (
              <div
                ref={addDrawerRef}
                data-testid="launcher-add-drawer"
                className="flex flex-col gap-2 border-b border-border bg-bg-primary/90 px-3 py-2.5 text-xs"
              >
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => setAddTab("url")}
                    className={`rounded border px-2 py-0.5 text-[11px] ${
                      addTab === "url"
                        ? "border-accent-green bg-accent-green/15 font-semibold text-accent-green"
                        : "border-border bg-bg-card text-text-secondary"
                    }`}
                  >
                    Clone Git URL
                  </button>
                  <button
                    type="button"
                    onClick={() => setAddTab("dir")}
                    className={`rounded border px-2 py-0.5 text-[11px] ${
                      addTab === "dir"
                        ? "border-accent-green bg-accent-green/15 font-semibold text-accent-green"
                        : "border-border bg-bg-card text-text-secondary"
                    }`}
                  >
                    Register Local Dir
                  </button>
                </div>
                {addTab === "url" ? (
                  <div className="flex flex-wrap items-center gap-2">
                    <input
                      type="text"
                      value={addUrl}
                      onChange={(e) => setAddUrl(e.target.value)}
                      aria-label="Git URL to clone"
                      placeholder="git@github.com:org/repo.git or https://…"
                      className="min-w-[180px] flex-1 rounded border border-border bg-bg-inset px-2 py-1 text-xs text-text-primary outline-none focus:border-accent-green"
                    />
                    <input
                      type="text"
                      value={addGroup}
                      onChange={(e) => setAddGroup(e.target.value)}
                      aria-label="Target hop group"
                      placeholder={`group (${defaultTargetGroup})`}
                      className="w-[125px] rounded border border-border bg-bg-inset px-2 py-1 text-xs text-text-primary outline-none focus:border-accent-green"
                    />
                    <button
                      type="button"
                      disabled={detectLauncherQueryKind(addUrl) !== "url"}
                      onClick={() =>
                        handleSmartUrlClone(
                          addUrl.trim(),
                          addGroup.trim() || defaultTargetGroup,
                        )
                      }
                      className="rounded border border-accent-green bg-accent-green px-2.5 py-1 text-[11px] font-semibold text-bg-primary hover:brightness-110 disabled:opacity-50"
                    >
                      Clone in pane
                    </button>
                  </div>
                ) : (
                  <div className="flex flex-wrap items-center gap-2">
                    <input
                      type="text"
                      value={addDir}
                      onChange={(e) => setAddDir(e.target.value)}
                      aria-label="Local directory to register"
                      placeholder="~/code/my-project"
                      className="min-w-[180px] flex-1 rounded border border-border bg-bg-inset px-2 py-1 text-xs text-text-primary outline-none focus:border-accent-green"
                    />
                    <input
                      type="text"
                      value={addGroup}
                      onChange={(e) => setAddGroup(e.target.value)}
                      aria-label="Target hop group"
                      placeholder={`group (${defaultTargetGroup})`}
                      className="w-[125px] rounded border border-border bg-bg-inset px-2 py-1 text-xs text-text-primary outline-none focus:border-accent-green"
                    />
                    <button
                      type="button"
                      disabled={!addDir.trim() || addingDir}
                      onClick={() =>
                        handleAddAndOpenDir(
                          addDir.trim(),
                          addGroup.trim() || defaultTargetGroup,
                        )
                      }
                      className="rounded border border-accent-green bg-accent-green px-2.5 py-1 text-[11px] font-semibold text-bg-primary hover:brightness-110 disabled:opacity-50"
                    >
                      {addingDir ? "Adding…" : "Register & Open"}
                    </button>
                  </div>
                )}
              </div>
            )}

            {/* Smart Filter Bar */}
            {hopData.status !== "missing" && (
              <div className="flex items-center gap-2 border-b border-border bg-bg-primary px-3 py-2">
                <kbd className="rounded border border-border bg-bg-inset px-1 text-[10px] text-text-secondary">
                  /
                </kbd>
                <input
                  ref={filterInputRef}
                  type="text"
                  value={filter}
                  onChange={(e) => {
                    setFilter(e.target.value);
                    setSelectedIdx(0);
                  }}
                  aria-label="Filter workspaces and hop repos"
                  placeholder="Filter repos, paste git URL (https/git@), or type ~/path…"
                  className="flex-1 bg-transparent text-xs text-text-primary outline-none placeholder:text-text-secondary"
                />
                {filter && (
                  <button
                    type="button"
                    onClick={() => {
                      setFilter("");
                      setSelectedIdx(0);
                      dialogRef.current?.focus();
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
                      setStatusFilter("all");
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
                          setStatusFilter("all");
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
                        setStatusFilter("all");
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
              <div className="flex flex-col gap-1.5 overflow-y-auto p-2">
                {/* Right-pane subheader: status filter chips + Clone all missing (N) */}
                {hopData.status === "ready" &&
                  !filter &&
                  ((railKey !== "__containers" && railKey !== "__setup") ||
                    missingRepos.length > 0) && (
                    <div className="flex flex-wrap items-center justify-between gap-1.5 pb-1">
                      {railKey !== "__containers" && railKey !== "__setup" ? (
                        <div className="flex flex-wrap items-center gap-1">
                          {(
                            [
                              ["all", `All (${activeGroupCounts.all})`],
                              ["open", `Open (${activeGroupCounts.open})`],
                              ["uncloned", `Not cloned (${activeGroupCounts.uncloned})`],
                            ] as const
                          ).map(([key, label]) => (
                            <button
                              key={key}
                              type="button"
                              data-testid={`launcher-status-chip-${key}`}
                              onClick={() => {
                                setStatusFilter(key);
                                setSelectedIdx(0);
                              }}
                              className={`rounded border px-1.5 py-0.5 text-[10px] ${
                                statusFilter === key
                                  ? "border-accent-green bg-accent-green/15 font-semibold text-accent-green"
                                  : "border-border bg-bg-inset text-text-secondary hover:text-text-primary"
                              }`}
                            >
                              {label}
                            </button>
                          ))}
                        </div>
                      ) : (
                        <span />
                      )}
                      {missingRepos.length > 0 && (
                        <button
                          type="button"
                          data-testid="launcher-clone-all-missing"
                          disabled={batchClone?.running}
                          onClick={() => void handleBatchCloneMissing()}
                          className="rounded border border-amber-500/40 bg-amber-500/10 px-2 py-0.5 text-[10px] font-semibold text-amber-400 hover:bg-amber-500/20 disabled:opacity-60"
                        >
                          ⇣ Clone all missing ({missingRepos.length})
                        </button>
                      )}
                    </div>
                  )}

                {/* C2 Batch clone progress panel */}
                {batchClone && (
                  <div
                    data-testid="launcher-batch-clone-panel"
                    className="flex flex-col gap-1.5 rounded border border-border bg-bg-inset p-2 text-xs"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[11px] font-semibold text-text-primary">
                        {batchClone.running
                          ? (() => {
                              const idx = batchClone.items.findIndex(
                                (it) => it.status === "cloning",
                              );
                              const current = idx >= 0 ? batchClone.items[idx] : null;
                              return current
                                ? `${idx + 1}/${batchClone.items.length} Cloning ${current.repo.name}…`
                                : "Batch cloning…";
                            })()
                          : "Batch clone finished"}
                      </span>
                      {batchClone.running ? (
                        <button
                          type="button"
                          onClick={() => {
                            batchCancelRef.current = true;
                          }}
                          className="rounded border border-border bg-bg-card px-2 py-0.5 text-[10px] text-text-secondary hover:text-text-primary"
                        >
                          Cancel
                        </button>
                      ) : (
                        <button
                          type="button"
                          onClick={() => setBatchClone(null)}
                          className="rounded border border-border bg-bg-card px-2 py-0.5 text-[10px] text-text-secondary hover:text-text-primary"
                        >
                          Dismiss
                        </button>
                      )}
                    </div>
                    <div className="flex flex-col gap-1">
                      {batchClone.items.map((it) => (
                        <div
                          key={it.repo.name}
                          className="flex items-center justify-between gap-2 text-[11px]"
                        >
                          <span className="truncate text-text-primary">
                            {it.status === "done"
                              ? `✓ ${it.repo.name}`
                              : it.status === "error"
                                ? `✗ ${it.repo.name}${it.error ? `: ${it.error}` : ""}`
                                : it.status === "cloning"
                                  ? `⇣ ${it.repo.name}…`
                                  : `· ${it.repo.name}`}
                          </span>
                          {it.status === "error" && (
                            <button
                              type="button"
                              onClick={() =>
                                launchC1CloneWorkspace({
                                  server: nextWorkspaceNameForRepo(it.repo, servers),
                                  name: it.repo.name,
                                  bootMode,
                                })
                              }
                              className="shrink-0 rounded border border-accent-green/50 bg-accent-green/10 px-1.5 py-0.5 text-[10px] text-accent-green hover:bg-accent-green/20"
                            >
                              Retry in terminal
                            </button>
                          )}
                        </div>
                      ))}
                    </div>
                  </div>
                )}

                {/* Smart Filter: Git URL card */}
                {queryKind === "url" ? (
                  <div className="flex flex-col gap-1.5">
                    <button
                      type="button"
                      data-testid="launcher-smart-url-action"
                      onClick={() => handleSmartUrlClone(trimmedFilter, defaultTargetGroup)}
                      className="flex w-full items-center gap-2 rounded border border-accent-green bg-accent-green/10 px-2.5 py-2.5 text-left text-xs"
                    >
                      <span className="w-4 shrink-0 text-center text-accent-green">⇣</span>
                      <span className="min-w-0 flex-1">
                        <span className="block truncate font-semibold text-text-primary">
                          Clone &amp; register {deriveRepoNameFromUrl(trimmedFilter)} via hop
                        </span>
                        <span className="block truncate text-[10px] text-text-secondary">
                          {trimmedFilter} → group: {defaultTargetGroup}
                        </span>
                      </span>
                      <span className="shrink-0 rounded border border-amber-500/40 bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-400">
                        clone in pane ↵
                      </span>
                    </button>
                  </div>
                ) : queryKind === "path" ? (
                  /* Smart Filter: Local Path actions + directory suggestions */
                  <div className="flex flex-col gap-1.5">
                    <button
                      type="button"
                      data-testid="launcher-smart-path-add"
                      disabled={addingDir}
                      onClick={() => handleAddAndOpenDir(trimmedFilter, defaultTargetGroup)}
                      className="flex w-full items-center gap-2 rounded border border-accent-green bg-accent-green/10 px-2.5 py-2 text-left text-xs disabled:opacity-60"
                    >
                      <span className="w-4 shrink-0 text-center text-accent-green">+</span>
                      <span className="min-w-0 flex-1">
                        <span className="block truncate font-semibold text-text-primary">
                          Add to hop &amp; open workspace
                        </span>
                        <span className="block truncate text-[10px] text-text-secondary">
                          {trimmedFilter} · group: {defaultTargetGroup}
                        </span>
                      </span>
                      <span className="shrink-0 rounded border border-border bg-bg-inset px-1.5 py-0.5 text-[10px] text-text-secondary">
                        + {BOOT_MODE_LABEL[bootMode].toLowerCase()}
                      </span>
                    </button>
                    <button
                      type="button"
                      data-testid="launcher-smart-path-open"
                      onClick={() => handleOpenUnregisteredDir(trimmedFilter)}
                      className="flex w-full items-center gap-2 rounded border border-border bg-bg-primary px-2.5 py-2 text-left text-xs hover:border-accent-green/55"
                    >
                      <span className="w-4 shrink-0 text-center text-accent-green">◫</span>
                      <span className="min-w-0 flex-1">
                        <span className="block truncate font-semibold text-text-primary">
                          Open workspace at {trimmedFilter} (don&apos;t register)
                        </span>
                      </span>
                    </button>
                    {dirSuggestionsLoading && (
                      <div className="px-2 py-1 text-[10px] text-text-secondary">
                        Searching directories…
                      </div>
                    )}
                    {dirSuggestions.map((dir) => (
                      <button
                        key={dir}
                        type="button"
                        data-testid="launcher-dir-suggestion"
                        onClick={() => handleOpenUnregisteredDir(dir)}
                        className="flex w-full items-center justify-between gap-2 rounded border border-border/60 bg-bg-inset px-2.5 py-1.5 text-left text-[11px] text-text-secondary hover:border-accent-green/55 hover:text-text-primary"
                      >
                        <span className="truncate">{abbreviateHomePath(dir)}</span>
                        <span className="shrink-0 text-[10px]">open</span>
                      </button>
                    ))}
                  </div>
                ) : railKey === "__setup" && !filter && hopData.status === "unconfigured" ? (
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
                        onClick={() => handleScan(false)}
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
                ) : displayItems.length === 0 ? (
                  <div className="p-4 text-center text-xs text-text-secondary">
                    {filter ? (
                      <>
                        No matches for &ldquo;{filter}&rdquo;. Press <kbd>Esc</kbd> to clear.
                      </>
                    ) : (
                      "No repositories match this filter."
                    )}
                  </div>
                ) : (
                  displayItems.map((item, idx) => {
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
                    const displayPath = abbreviateHomePath(repo.path);
                    const worktrees = repo.cloned ? repo.worktrees ?? [] : [];
                    const hasExtraWorktrees = worktrees.length > 1;
                    const wtExpanded = Boolean(expandedWorktrees[repo.name]);
                    const confirmingRm = confirmRmRepo === repo.name;

                    return (
                      <div
                        key={`${repo.group}:${repo.name}:${repo.path}`}
                        className="flex flex-col gap-1"
                      >
                        <div
                          role="button"
                          tabIndex={-1}
                          data-testid={`launcher-repo-${repo.name}`}
                          onMouseEnter={() => setSelectedIdx(idx)}
                          onClick={(e) => {
                            if (
                              e.target instanceof Element &&
                              e.target.closest("[data-row-action]")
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
                              {!repo.cloned && repo.url
                                ? `${repo.url} → ${displayPath}`
                                : displayPath}
                            </span>
                          </span>
                          <span className="flex shrink-0 items-center gap-1.5">
                            {filter && (
                              <span className="rounded border border-border bg-bg-inset px-1.5 py-0.5 text-[10px] text-text-secondary">
                                {repo.group}
                              </span>
                            )}
                            {hasExtraWorktrees && (
                              <button
                                type="button"
                                data-row-action="wt"
                                data-testid={`launcher-wt-toggle-${repo.name}`}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  setExpandedWorktrees((prev) => ({
                                    ...prev,
                                    [repo.name]: !prev[repo.name],
                                  }));
                                }}
                                className={`rounded border px-1.5 py-0.5 text-[10px] ${
                                  wtExpanded
                                    ? "border-accent-green bg-accent-green/15 text-accent-green"
                                    : "border-border bg-bg-inset text-text-secondary hover:border-accent-green hover:text-text-primary"
                                }`}
                              >
                                ⑂ {worktrees.length}
                              </button>
                            )}
                            {!repo.cloned ? (
                              <span className="rounded border border-amber-500/40 bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-400">
                                clone in pane ↵
                              </span>
                            ) : openList.length > 0 ? (
                              <>
                                <span className="rounded border border-accent-green/40 bg-accent-green/10 px-1.5 py-0.5 text-[10px] text-accent-green">
                                  {openList.length} open
                                </span>
                                <button
                                  type="button"
                                  data-row-action="jump"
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
                            {confirmingRm ? (
                              <button
                                type="button"
                                data-row-action="rm-confirm"
                                data-testid={`launcher-rm-confirm-${repo.name}`}
                                disabled={removingRepo === repo.name}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  handleRemoveRepo(repo.name);
                                }}
                                className="rounded border border-red-500/60 bg-red-500/20 px-1.5 py-0.5 text-[10px] font-semibold text-red-400 hover:bg-red-500/30 disabled:opacity-60"
                              >
                                {removingRepo === repo.name ? "…" : "Confirm rm"}
                              </button>
                            ) : (
                              <button
                                type="button"
                                data-row-action="rm"
                                data-testid={`launcher-rm-${repo.name}`}
                                aria-label={`Remove ${repo.name} from hop`}
                                title="Remove from hop registry"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  setConfirmRmRepo(repo.name);
                                }}
                                className="rounded border border-transparent px-1 py-0.5 text-[11px] text-text-secondary hover:border-border hover:text-red-400"
                              >
                                ×
                              </button>
                            )}
                            {quickKey}
                          </span>
                        </div>

                        {hasExtraWorktrees && wtExpanded && (
                          <div
                            data-testid={`launcher-wt-list-${repo.name}`}
                            className="ml-5 flex flex-col gap-1 border-l border-border pl-2"
                          >
                            {worktrees.map((wt) => {
                              const wtWorkspaceBase =
                                wt.name === "main" ? repo.name : `${repo.name}-${wt.name}`;
                              return (
                                <button
                                  key={wt.path}
                                  type="button"
                                  data-testid={`launcher-wt-row-${repo.name}-${wt.name}`}
                                  onClick={() => {
                                    const targetName = nextWorkspaceNameForRepo(
                                      { name: wtWorkspaceBase },
                                      servers,
                                    );
                                    dismiss();
                                    onCreateWorkspace(targetName, wt.path, bootMode);
                                  }}
                                  className="flex w-full items-center justify-between gap-2 rounded border border-border/70 bg-bg-inset px-2 py-1 text-left text-[11px] hover:border-accent-green/55"
                                >
                                  <span className="min-w-0 flex-1">
                                    <span className="block truncate font-medium text-text-primary">
                                      ⑂ {repo.name}/{wt.name}
                                    </span>
                                    <span className="block truncate text-[10px] text-text-secondary">
                                      {abbreviateHomePath(wt.path)}
                                    </span>
                                  </span>
                                  <span className="flex shrink-0 items-center gap-1 text-[10px] text-text-secondary">
                                    {wt.dirty && <span className="text-amber-400">dirty</span>}
                                    {wt.unpushed > 0 && <span>↑{wt.unpushed}</span>}
                                    <span>+ {BOOT_MODE_LABEL[bootMode].toLowerCase()}</span>
                                  </span>
                                </button>
                              );
                            })}
                          </div>
                        )}
                      </div>
                    );
                  })
                )}
              </div>
            </div>

            {/* Footer */}
            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border bg-bg-inset px-3 py-1.5 text-[10px] text-text-secondary">
              <span>
                <kbd>1–9</kbd> quick · <kbd>/</kbd> filter · <kbd>↑↓</kbd> pick ·{" "}
                <kbd>←→</kbd> groups · <kbd>Enter</kbd> create · <kbd>⇧Enter</kbd> jump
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
