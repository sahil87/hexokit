import {
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import type {
  FabAgentPreset,
  GigCli,
  WtTargetsResponse,
  WtWorktreeRef,
} from "@/api/client";
import { CliIcon, resolveCliIcon } from "@/components/cli-icons";
import { useOccludes } from "@/hooks/use-occludes";
import { presetGroup } from "@/lib/agent-presets";
import {
  promotePresetMru,
  readPresetMru,
  resolvePresetMru,
  writePresetMru,
} from "@/lib/launcher-preset-mru";
import {
  TAB_LAUNCHER_COLUMNS,
  TAB_LAUNCHER_HOLD_MS,
  TAB_LAUNCHER_OPTIONS,
  TAB_LAUNCHER_TAP_GRACE_MS,
  badgeForOption,
  buildCliCapsMap,
  buildWtLaunchPayload,
  computeSplitPreview,
  disabledReasonForOption,
  formatHeadLabel,
  formatPresetSession,
  initialMatrixSelection,
  initialWtState,
  isPrQueryPrefix,
  moveMatrixSelection,
  optionAt,
  optionByKey,
  parsePrQuery,
  radialPiePath,
  resolveTransferMode,
  sanitizeNewBranchName,
  subtitleForOption,
  titleForOption,
  wtColumn2Header,
  wtPillLabel,
  type SplitPreviewResult,
  type TabLauncherActionId,
  type TabLauncherContext,
  type TabLauncherDestination,
  type TabLauncherOption,
  type TabLauncherPhase,
  type TabLauncherWtPayload,
  type TabLauncherWtState,
  type TransferMode,
  type WtMode,
} from "@/lib/tab-launcher";
import { NOMINAL_BOX, type Layout, type LayoutSizes, type Rect } from "@/lib/surface-layout";

export interface TabLauncherController {
  startHold: (destination: TabLauncherDestination) => void;
  releaseHold: () => void;
  openBloomed: (destination?: TabLauncherDestination) => void;
  dismiss: () => void;
}

export interface TabLauncherOverlayProps {
  controllerRef: React.RefObject<TabLauncherController | null>;
  sessionName: string;
  inGitRepo: boolean;
  canFork: boolean;
  canExport?: boolean;
  agentProvider?: string;
  agentPaneAvailable?: boolean;
  presets?: readonly FabAgentPreset[];
  clis?: readonly GigCli[];
  inheritedPresetName?: string;
  /** Async fetcher for local-only git worktree targets, invoked on launcher bloom. */
  fetchWtTargets?: () => Promise<WtTargetsResponse>;
  /** Function returning live layout snapshot at trigger time (keeps hold start synchronous & fresh). */
  getLayoutSnapshot: () => {
    tree: Layout;
    focusedLeafId: string | undefined;
    box: Rect;
    measured: boolean;
    sizes: LayoutSizes | undefined;
    zoomed: boolean;
  };
  onLaunch: (
    actionId: TabLauncherActionId,
    destination: TabLauncherDestination,
    agentPreset?: string,
    wtPayload?: TabLauncherWtPayload,
  ) => void;
  onSplitRefused: () => void;
  onPhaseChange?: (phase: TabLauncherPhase) => void;
}

const DIAL_CX = 38;
const DIAL_CY = 38;
const DIAL_R = 30;
const DIAL_CIRCUMFERENCE = 2 * Math.PI * DIAL_R;

const TRANSFER_BADGE_CLASSES: Record<TransferMode, string> = {
  native: "border-accent-green/35 bg-accent-green/10 text-accent-green-ink",
  canonical: "border-signal-blue/35 bg-signal-blue/10 text-signal-blue",
  prompt: "border-marker-ink/35 bg-marker-ink/15 text-marker-ink",
};

const POPOVER_GROUP_ORDER = [
  { key: "custom", label: "Custom" },
  { key: "repo", label: "Repo" },
  { key: "built-in", label: "Built-in" },
] as const;

type PopoverItem =
  | { kind: "auto" }
  | { kind: "preset"; groupLabel: string; preset: FabAgentPreset };

type WtPopItem =
  | {
      kind: "base-ref";
      groupLabel: string;
      ref: string;
      label: string;
      sub: string;
      badge?: string;
      isRemote?: boolean;
    }
  | {
      kind: "checkout-branch";
      groupLabel: string;
      branch: string;
      sub: string;
      worktree?: WtWorktreeRef;
      sha?: string;
    }
  | {
      kind: "pr";
      number: string;
      title: string;
      branch: string;
      ci?: string;
      isFork?: boolean;
    }
  | {
      kind: "temp-ref";
      groupLabel: string;
      ref: string;
      sub: string;
      isRemote?: boolean;
    };

const WT_MODE_TABS: ReadonlyArray<{ id: WtMode; label: string }> = [
  { id: "base", label: "New off base" },
  { id: "checkout", label: "Checkout" },
  { id: "pr", label: "PR #" },
  { id: "temp", label: "Temp" },
];

function wtPillClasses(wtState: TabLauncherWtState, wtPopOpen: boolean): string {
  if (wtPopOpen) {
    return "border-signal-blue bg-signal-blue/10 text-text-primary";
  }
  if (wtState.explicit) {
    switch (wtState.mode) {
      case "pr":
        return "border-purple-400/65 bg-purple-400/12 text-text-primary";
      case "temp":
        return "border-amber-400/65 bg-amber-400/12 text-text-primary";
      case "checkout":
        return wtState.checkoutExisting
          ? "border-cyan-400/65 bg-cyan-400/12 text-text-primary"
          : "border-signal-blue/65 bg-signal-blue/10 text-text-primary";
      case "base":
        return "border-signal-blue/65 bg-signal-blue/10 text-text-primary";
    }
  }
  return "border-border bg-bg-inset text-text-secondary hover:border-signal-blue/60 hover:text-text-primary";
}

function TransferBadge({ mode, prefix }: { mode: TransferMode; prefix?: string }) {
  return (
    <span
      className={`shrink-0 rounded border px-1.5 py-0.5 font-mono text-[9.5px] leading-none ${TRANSFER_BADGE_CLASSES[mode]}`}
    >
      {prefix ? `${prefix} · ${mode}` : mode}
    </span>
  );
}

function clampSelectionForContext(
  cur: { col: 0 | 1; row: 0 | 1 | 2 },
  ctx: TabLauncherContext,
): { col: 0 | 1; row: 0 | 1 | 2 } {
  const currentOpt = optionAt(cur.col, cur.row);
  if (currentOpt && disabledReasonForOption(currentOpt, ctx) === null) {
    return cur;
  }
  for (const r of [1, 0, 2] as const) {
    const opt = optionAt(cur.col, r);
    if (opt && disabledReasonForOption(opt, ctx) === null) {
      return { col: cur.col, row: r };
    }
  }
  return initialMatrixSelection();
}

function matchesPresetQuery(preset: FabAgentPreset, query: string): boolean {
  if (!query) return true;
  return (
    preset.name.toLowerCase().includes(query) ||
    (preset.session?.cli.toLowerCase().includes(query) ?? false) ||
    (preset.session?.model.toLowerCase().includes(query) ?? false)
  );
}

export function TabLauncherOverlay({
  controllerRef,
  sessionName,
  inGitRepo,
  canFork,
  canExport,
  agentProvider,
  agentPaneAvailable,
  presets,
  clis,
  inheritedPresetName,
  fetchWtTargets,
  getLayoutSnapshot,
  onLaunch,
  onSplitRefused,
  onPhaseChange,
}: TabLauncherOverlayProps) {
  const [phase, setPhaseState] = useState<TabLauncherPhase>("idle");
  const [destination, setDestinationState] = useState<TabLauncherDestination>("tab");
  const [progress, setProgress] = useState(0);
  const [selection, setSelectionState] = useState<{ col: 0 | 1; row: 0 | 1 | 2 }>(
    initialMatrixSelection,
  );
  const [splitPreview, setSplitPreview] = useState<SplitPreviewResult>({ fits: false });
  const [previewMeasured, setPreviewMeasured] = useState(true);

  const [selectedPresetName, setSelectedPresetNameState] = useState<string | null>(null);
  const [mruNames, setMruNamesState] = useState<string[]>(() =>
    resolvePresetMru(readPresetMru(), presets ?? [], inheritedPresetName),
  );
  const [popoverOpen, setPopoverOpenState] = useState(false);
  const [search, setSearch] = useState("");
  const [popIndex, setPopIndexState] = useState(0);

  const [wtTargets, setWtTargetsState] = useState<WtTargetsResponse | null>(null);
  const [wtState, setWtStateState] = useState<TabLauncherWtState>(() => initialWtState(null));
  const [wtPopOpen, setWtPopOpenState] = useState(false);
  const [wtPopTab, setWtPopTabState] = useState<WtMode>("base");
  const [wtSearch, setWtSearch] = useState("");
  const [wtPopIndex, setWtPopIndexState] = useState(0);

  const phaseRef = useRef<TabLauncherPhase>("idle");
  const destinationRef = useRef<TabLauncherDestination>("tab");
  const selectionRef = useRef<{ col: 0 | 1; row: 0 | 1 | 2 }>(initialMatrixSelection());
  const selectedPresetNameRef = useRef<string | null>(null);
  const mruNamesRef = useRef<string[]>(mruNames);
  const popoverOpenRef = useRef(false);
  const popIndexRef = useRef(0);
  const wtTargetsRef = useRef<WtTargetsResponse | null>(null);
  const wtStateRef = useRef<TabLauncherWtState>(wtState);
  const wtPopOpenRef = useRef(false);
  const wtPopTabRef = useRef<WtMode>("base");
  const wtPopIndexRef = useRef(0);
  const wtPopNavigatedRef = useRef(false);
  const fetchWtTargetsRef = useRef(fetchWtTargets);
  fetchWtTargetsRef.current = fetchWtTargets;
  const wtFetchGenRef = useRef(0);
  const rafRef = useRef<number | null>(null);
  const previousFocusRef = useRef<HTMLElement | null>(null);
  const dialogRef = useRef<HTMLDivElement | null>(null);
  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const wtSearchInputRef = useRef<HTMLInputElement | null>(null);

  const hasPresets = (presets?.length ?? 0) > 0;

  const setSelection = useCallback((next: { col: 0 | 1; row: 0 | 1 | 2 }) => {
    selectionRef.current = next;
    setSelectionState(next);
  }, []);

  const setPhase = useCallback(
    (next: TabLauncherPhase) => {
      phaseRef.current = next;
      setPhaseState(next);
      onPhaseChange?.(next);
    },
    [onPhaseChange],
  );

  const setDestination = useCallback((next: TabLauncherDestination) => {
    destinationRef.current = next;
    setDestinationState(next);
  }, []);

  const setSelectedPresetName = useCallback((next: string | null) => {
    selectedPresetNameRef.current = next;
    setSelectedPresetNameState(next);
  }, []);

  const setMruNames = useCallback((next: string[]) => {
    mruNamesRef.current = next;
    setMruNamesState(next);
  }, []);

  const setPopoverOpen = useCallback((next: boolean) => {
    popoverOpenRef.current = next;
    setPopoverOpenState(next);
  }, []);

  const setPopIndex = useCallback((next: number) => {
    popIndexRef.current = next;
    setPopIndexState(next);
  }, []);

  const setWtTargets = useCallback((next: WtTargetsResponse | null) => {
    wtTargetsRef.current = next;
    setWtTargetsState(next);
  }, []);

  const setWtState = useCallback(
    (next: TabLauncherWtState | ((prev: TabLauncherWtState) => TabLauncherWtState)) => {
      setWtStateState((prev) => {
        const resolved = typeof next === "function" ? next(prev) : next;
        wtStateRef.current = resolved;
        return resolved;
      });
    },
    [],
  );

  const setWtPopOpen = useCallback((next: boolean) => {
    wtPopOpenRef.current = next;
    setWtPopOpenState(next);
  }, []);

  const setWtPopTab = useCallback((next: WtMode) => {
    wtPopTabRef.current = next;
    setWtPopTabState(next);
  }, []);

  const setWtPopIndex = useCallback((next: number) => {
    wtPopIndexRef.current = next;
    setWtPopIndexState(next);
  }, []);

  useEffect(() => {
    setMruNames(resolvePresetMru(readPresetMru(), presets ?? [], inheritedPresetName));
  }, [presets, inheritedPresetName, setMruNames]);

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

  const resetWtPicker = useCallback(() => {
    wtFetchGenRef.current++;
    wtPopNavigatedRef.current = false;
    setWtTargets(null);
    setWtState(initialWtState(null));
    setWtPopOpen(false);
    setWtPopTab("base");
    setWtSearch("");
    setWtPopIndex(0);
  }, [setWtTargets, setWtState, setWtPopOpen, setWtPopTab, setWtPopIndex]);

  const resetPresetPicker = useCallback(() => {
    setSelectedPresetName(null);
    setPopoverOpen(false);
    setSearch("");
    setPopIndex(0);
    setMruNames(resolvePresetMru(readPresetMru(), presets ?? [], inheritedPresetName));
  }, [presets, inheritedPresetName, setSelectedPresetName, setPopoverOpen, setPopIndex, setMruNames]);

  const dismiss = useCallback(() => {
    stopRaf();
    setProgress(0);
    resetPresetPicker();
    resetWtPicker();
    setPhase("idle");
    restorePreviousFocus();
  }, [stopRaf, resetPresetPicker, resetWtPicker, setPhase, restorePreviousFocus]);

  const computeCurrentPreview = useCallback((): {
    preview: SplitPreviewResult;
    measured: boolean;
  } => {
    const snap = getLayoutSnapshot();
    if (snap.zoomed) return { preview: { fits: false }, measured: snap.measured };
    return {
      preview: computeSplitPreview(snap.tree, snap.focusedLeafId, snap.box, snap.sizes),
      measured: snap.measured,
    };
  }, [getLayoutSnapshot]);

  const cliCaps = useMemo(() => buildCliCapsMap(clis), [clis]);

  const inheritedPreset = useMemo(
    () => (inheritedPresetName ? presets?.find((p) => p.name === inheritedPresetName) ?? null : null),
    [presets, inheritedPresetName],
  );

  const selectedPreset = useMemo(
    () => (selectedPresetName ? presets?.find((p) => p.name === selectedPresetName) ?? null : null),
    [presets, selectedPresetName],
  );

  const makeCtx = useCallback(
    (preset: FabAgentPreset | null): TabLauncherContext => {
      const wtActive = Boolean(fetchWtTargets || wtTargets !== null || wtState.explicit);
      return {
        inGitRepo,
        canFork,
        canExport,
        splitAvailable: splitPreview.fits,
        agentProvider,
        agentPaneAvailable,
        selectedPreset: preset,
        inheritedPreset,
        cliCaps,
        ...(wtActive ? { wtState, wtTargets } : {}),
      };
    },
    [
      inGitRepo,
      canFork,
      canExport,
      splitPreview.fits,
      agentProvider,
      agentPaneAvailable,
      inheritedPreset,
      cliCaps,
      fetchWtTargets,
      wtTargets,
      wtState,
    ],
  );

  const launcherCtx: TabLauncherContext = useMemo(
    () => makeCtx(selectedPreset),
    [makeCtx, selectedPreset],
  );

  const choosePreset = useCallback(
    (name: string | null, opts: { persistMru: boolean; closePopover?: boolean }) => {
      setSelectedPresetName(name);
      const nextPreset = name ? presets?.find((p) => p.name === name) ?? null : null;
      setSelection(clampSelectionForContext(selectionRef.current, makeCtx(nextPreset)));
      if (name && opts.persistMru) {
        const nextMru = promotePresetMru(mruNamesRef.current, name);
        setMruNames(nextMru);
        writePresetMru(nextMru);
      }
      if (opts.closePopover) {
        setPopoverOpen(false);
        setSearch("");
        setPopIndex(0);
        dialogRef.current?.focus();
      }
    },
    [presets, makeCtx, setSelectedPresetName, setSelection, setMruNames, setPopoverOpen, setPopIndex],
  );

  const launchOption = useCallback(
    (opt: TabLauncherOption) => {
      if (disabledReasonForOption(opt, launcherCtx) !== null) return;
      stopRaf();
      const dest = destinationRef.current;
      const presetName = selectedPresetNameRef.current ?? undefined;
      const isCol2 = opt.col === 1;
      const curWtState = wtStateRef.current;
      const wtPayload = isCol2 ? buildWtLaunchPayload(curWtState) : undefined;
      const hasWtPayload =
        wtPayload !== undefined &&
        (wtPayload.where === "checkout" || Object.keys(wtPayload.opts).length > 0);
      if (presetName) {
        const nextMru = promotePresetMru(mruNamesRef.current, presetName);
        setMruNames(nextMru);
        writePresetMru(nextMru);
      }
      setProgress(0);
      resetPresetPicker();
      resetWtPicker();
      setPhase("idle");
      previousFocusRef.current = null;
      if (hasWtPayload) {
        onLaunch(opt.id, dest, presetName, wtPayload);
      } else if (presetName) {
        onLaunch(opt.id, dest, presetName);
      } else {
        onLaunch(opt.id, dest);
      }
    },
    [launcherCtx, stopRaf, setMruNames, resetPresetPicker, resetWtPicker, setPhase, onLaunch],
  );

  const startHold = useCallback(
    (dest: TabLauncherDestination) => {
      if (phaseRef.current !== "idle") return;
      const { preview, measured } = computeCurrentPreview();
      if (dest === "split" && !preview.fits) {
        onSplitRefused();
        return;
      }
      stopRaf();
      previousFocusRef.current =
        document.activeElement instanceof HTMLElement ? document.activeElement : null;
      setSplitPreview(preview);
      setPreviewMeasured(measured);
      setDestination(dest);
      setSelection(initialMatrixSelection());
      resetPresetPicker();
      resetWtPicker();
      setProgress(0);
      setPhase("arming");

      const startTime = performance.now();
      const tick = () => {
        if (phaseRef.current !== "arming" && phaseRef.current !== "holding") {
          rafRef.current = null;
          return;
        }
        const elapsed = performance.now() - startTime;
        if (elapsed >= TAB_LAUNCHER_HOLD_MS) {
          rafRef.current = null;
          setProgress(1);
          setPhase("bloomed");
          return;
        }
        if (elapsed >= TAB_LAUNCHER_TAP_GRACE_MS) {
          const frac =
            (elapsed - TAB_LAUNCHER_TAP_GRACE_MS) /
            (TAB_LAUNCHER_HOLD_MS - TAB_LAUNCHER_TAP_GRACE_MS);
          if (phaseRef.current === "arming") {
            setPhase("holding");
          }
          setProgress(Math.max(0, Math.min(1, frac)));
        }
        rafRef.current = requestAnimationFrame(tick);
      };
      rafRef.current = requestAnimationFrame(tick);
    },
    [
      computeCurrentPreview,
      onSplitRefused,
      stopRaf,
      setDestination,
      setSelection,
      resetPresetPicker,
      resetWtPicker,
      setPhase,
    ],
  );

  const releaseHold = useCallback(() => {
    const current = phaseRef.current;
    if (current !== "arming" && current !== "holding") return;
    stopRaf();
    const dest = destinationRef.current;
    setProgress(0);
    resetPresetPicker();
    resetWtPicker();
    setPhase("idle");
    previousFocusRef.current = null;
    onLaunch("term-here", dest);
  }, [stopRaf, resetPresetPicker, resetWtPicker, setPhase, onLaunch]);

  const openBloomed = useCallback(
    (dest: TabLauncherDestination = "tab") => {
      const { preview, measured } = computeCurrentPreview();
      if (dest === "split" && !preview.fits) {
        onSplitRefused();
        return;
      }
      stopRaf();
      previousFocusRef.current =
        document.activeElement instanceof HTMLElement ? document.activeElement : null;
      setSplitPreview(preview);
      setPreviewMeasured(measured);
      setDestination(dest);
      setSelection(initialMatrixSelection());
      resetPresetPicker();
      resetWtPicker();
      setProgress(1);
      setPhase("bloomed");
    },
    [
      computeCurrentPreview,
      onSplitRefused,
      stopRaf,
      setDestination,
      setSelection,
      resetPresetPicker,
      resetWtPicker,
      setPhase,
    ],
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

  // Occlude native Electron web guests while the overlay is visibly painted.
  useOccludes("modal", phase === "holding" || phase === "bloomed");

  // Focus the dialog only when entering the bloomed phase — never re-focus on
  // prop identity changes while already bloomed.
  useEffect(() => {
    if (phase === "bloomed") {
      dialogRef.current?.focus();
    }
  }, [phase]);

  // Fetch local-only git targets once per bloomed open without tying to
  // callback identity.
  useEffect(() => {
    if (phase !== "bloomed" || !inGitRepo) return;
    const fetcher = fetchWtTargetsRef.current;
    if (!fetcher) return;
    const gen = ++wtFetchGenRef.current;
    let active = true;
    void fetcher()
      .then((data) => {
        if (!active || wtFetchGenRef.current !== gen || phaseRef.current !== "bloomed") {
          return;
        }
        setWtTargets(data);
        if (!wtStateRef.current.explicit) {
          setWtState(initialWtState(data));
        }
      })
      .catch(() => {
        // Graceful fallback to HEAD on error without blocking launcher open.
      });
    return () => {
      active = false;
    };
  }, [phase, inGitRepo, setWtTargets, setWtState]);

  // Focus the search input whenever the preset popover opens.
  useEffect(() => {
    if (phase === "bloomed" && popoverOpen) {
      searchInputRef.current?.focus();
    }
  }, [phase, popoverOpen]);

  // Focus the search input whenever the worktree popover opens.
  useEffect(() => {
    if (phase === "bloomed" && wtPopOpen) {
      wtSearchInputRef.current?.focus();
    }
  }, [phase, wtPopOpen]);

  const toggleDestination = useCallback(() => {
    const next: TabLauncherDestination = destinationRef.current === "tab" ? "split" : "tab";
    if (next === "split" && !splitPreview.fits) return;
    setDestination(next);
  }, [splitPreview.fits, setDestination]);

  const popoverItems: PopoverItem[] = useMemo(() => {
    if (!presets || presets.length === 0) return [];
    const q = search.trim().toLowerCase();
    const items: PopoverItem[] = [];
    if (!q || ["auto", "inherited", "default", "same"].some((word) => word.includes(q))) {
      items.push({ kind: "auto" });
    }
    for (const group of POPOVER_GROUP_ORDER) {
      const matching = presets.filter(
        (p) => presetGroup(p.source) === group.key && matchesPresetQuery(p, q),
      );
      for (const preset of matching) {
        items.push({ kind: "preset", groupLabel: group.label, preset });
      }
    }
    return items;
  }, [presets, search]);

  const clampedPopIndex =
    popoverItems.length > 0 ? Math.min(popIndex, popoverItems.length - 1) : 0;

  useEffect(() => {
    popIndexRef.current = clampedPopIndex;
  }, [clampedPopIndex]);

  const wtPopItems: WtPopItem[] = useMemo(() => {
    const q = wtSearch.trim().toLowerCase();
    const rawTrimmed = wtSearch.trim();
    const gitData = wtTargets?.inGitRepo ? wtTargets : null;

    if (wtPopTab === "base") {
      const items: WtPopItem[] = [];
      const headLabel = formatHeadLabel(gitData);
      const abBits = gitData?.head
        ? [
            gitData.head.ahead > 0 ? `↑${gitData.head.ahead}` : "",
            gitData.head.behind > 0 ? `↓${gitData.head.behind}` : "",
          ]
            .filter(Boolean)
            .join(" ")
        : "";
      const headSub = gitData?.head
        ? `Current checkout${abBits ? ` · ${abBits}` : ""}`
        : "Current checkout";

      if (!q || "head".includes(q) || headLabel.toLowerCase().includes(q)) {
        items.push({
          kind: "base-ref",
          groupLabel: "Quick start",
          ref: "HEAD",
          label: headLabel,
          sub: headSub,
        });
      }
      const defBase = gitData?.defaultBase ?? "";
      if (defBase && (!q || defBase.toLowerCase().includes(q) || "default".includes(q))) {
        const defEntry = gitData?.branches.find((b) => b.name === defBase);
        items.push({
          kind: "base-ref",
          groupLabel: "Quick start",
          ref: defBase,
          label: defBase,
          sub: defEntry?.subject || "Remote default branch",
          badge: "default",
          isRemote: true,
        });
      }
      if (gitData) {
        for (const b of gitData.branches) {
          if (b.kind !== "remote" || b.name === defBase) continue;
          if (q && !b.name.toLowerCase().includes(q) && !(b.subject ?? "").toLowerCase().includes(q)) {
            continue;
          }
          items.push({
            kind: "base-ref",
            groupLabel: "Remote branches",
            ref: b.name,
            label: b.name,
            sub: b.subject || b.sha,
            isRemote: true,
          });
        }
        for (const b of gitData.branches) {
          if (b.kind !== "local") continue;
          if (q && !b.name.toLowerCase().includes(q) && !(b.subject ?? "").toLowerCase().includes(q)) {
            continue;
          }
          items.push({
            kind: "base-ref",
            groupLabel: "Local branches",
            ref: b.name,
            label: b.name,
            sub: b.subject || b.sha,
          });
        }
        for (const t of gitData.tags) {
          if (q && !t.name.toLowerCase().includes(q) && !(t.subject ?? "").toLowerCase().includes(q)) {
            continue;
          }
          items.push({
            kind: "base-ref",
            groupLabel: "Tags",
            ref: t.name,
            label: t.name,
            sub: t.subject || t.sha,
            badge: "tag",
          });
        }
      }
      if (
        rawTrimmed &&
        !isPrQueryPrefix(rawTrimmed) &&
        !items.some((it) => it.kind === "base-ref" && it.ref === rawTrimmed)
      ) {
        items.push({
          kind: "base-ref",
          groupLabel: "Custom ref",
          ref: rawTrimmed,
          label: `Use ref "${rawTrimmed}"`,
          sub: "Custom git ref / commit SHA",
          isRemote: rawTrimmed.includes("/"),
        });
      }
      return items;
    }

    if (wtPopTab === "checkout") {
      if (!gitData) return [];
      const items: WtPopItem[] = [];
      for (const b of gitData.branches) {
        if (b.kind !== "local") continue;
        if (
          q &&
          !b.name.toLowerCase().includes(q) &&
          !(b.worktree?.name ?? "").toLowerCase().includes(q)
        ) {
          continue;
        }
        items.push({
          kind: "checkout-branch",
          groupLabel: "Local branches",
          branch: b.name,
          sha: b.sha,
          worktree: b.worktree,
          sub: b.worktree
            ? `Already checked out at ${b.worktree.path} — opens in existing WT`
            : b.subject || b.sha,
        });
      }
      for (const b of gitData.branches) {
        if (b.kind !== "remote") continue;
        if (q && !b.name.toLowerCase().includes(q)) continue;
        items.push({
          kind: "checkout-branch",
          groupLabel: "Remote branches",
          branch: b.name,
          sha: b.sha,
          sub: b.subject || b.sha,
        });
      }
      return items;
    }

    if (wtPopTab === "pr") {
      const items: WtPopItem[] = [];
      const stripped = rawTrimmed.startsWith("#") ? rawTrimmed.slice(1) : rawTrimmed;
      const directNum = parsePrQuery(rawTrimmed) ?? (/^[1-9][0-9]{0,7}$/.test(stripped) ? stripped : null);
      if (gitData) {
        for (const pr of gitData.prs) {
          const numStr = String(pr.number);
          if (
            q &&
            !numStr.includes(stripped) &&
            !(`#${numStr}`).includes(q) &&
            !(pr.title ?? "").toLowerCase().includes(q) &&
            !pr.branch.toLowerCase().includes(q)
          ) {
            continue;
          }
          items.push({
            kind: "pr",
            number: numStr,
            title: pr.title || pr.branch,
            branch: pr.branch,
            ci: pr.ci,
            isFork: pr.isFork,
          });
        }
      }
      if (directNum && !items.some((it) => it.kind === "pr" && it.number === directNum)) {
        items.push({
          kind: "pr",
          number: directNum,
          title: `Use PR #${directNum}`,
          branch: "Fetch head via gh pr view at launch",
        });
      }
      return items;
    }

    // wtPopTab === "temp"
    const items: WtPopItem[] = [];
    for (const quick of [
      { ref: "HEAD~1", sub: "Parent commit of HEAD" },
      { ref: "HEAD~5", sub: "5 commits back from HEAD" },
    ]) {
      if (!q || quick.ref.toLowerCase().includes(q)) {
        items.push({ kind: "temp-ref", groupLabel: "Quick refs", ref: quick.ref, sub: quick.sub, isRemote: false });
      }
    }
    if (gitData) {
      for (const t of gitData.tags) {
        if (q && !t.name.toLowerCase().includes(q)) continue;
        items.push({
          kind: "temp-ref",
          groupLabel: "Tags",
          ref: t.name,
          sub: t.subject || t.sha,
          isRemote: false,
        });
      }
      for (const b of gitData.branches) {
        if (q && !b.name.toLowerCase().includes(q)) continue;
        items.push({
          kind: "temp-ref",
          groupLabel: "Branches",
          ref: b.name,
          sub: b.subject || b.sha,
          isRemote: b.kind === "remote",
        });
      }
    }
    if (rawTrimmed && !items.some((it) => it.kind === "temp-ref" && it.ref === rawTrimmed)) {
      items.push({
        kind: "temp-ref",
        groupLabel: "Custom ref",
        ref: rawTrimmed,
        sub: "Detached temp worktree",
        isRemote: false,
      });
    }
    return items;
  }, [wtTargets, wtPopTab, wtSearch]);

  const clampedWtPopIndex =
    wtPopItems.length > 0 ? Math.min(wtPopIndex, wtPopItems.length - 1) : 0;

  useEffect(() => {
    wtPopIndexRef.current = clampedWtPopIndex;
  }, [clampedWtPopIndex]);

  const closeWtPopover = useCallback(() => {
    wtPopNavigatedRef.current = false;
    setWtPopOpen(false);
    setWtSearch("");
    setWtPopIndex(0);
    dialogRef.current?.focus();
  }, [setWtPopOpen, setWtPopIndex]);

  const applyWtPopItem = useCallback(
    (item: WtPopItem) => {
      if (item.kind === "pr" && item.isFork) return;
      if (item.kind === "base-ref") {
        setWtState((prev) => ({
          ...prev,
          explicit: true,
          mode: "base",
          baseRef: item.ref,
          fetch: Boolean(item.isRemote),
          checkoutExisting: null,
        }));
      } else if (item.kind === "checkout-branch") {
        setWtState((prev) => ({
          ...prev,
          explicit: true,
          mode: "checkout",
          checkoutBranch: item.branch,
          checkoutExisting: item.worktree ?? null,
        }));
      } else if (item.kind === "pr") {
        setWtState((prev) => ({
          ...prev,
          explicit: true,
          mode: "pr",
          prNumber: item.number,
          checkoutExisting: null,
        }));
      } else if (item.kind === "temp-ref") {
        setWtState((prev) => ({
          ...prev,
          explicit: true,
          mode: "temp",
          tempRef: item.ref,
          fetch: Boolean(item.isRemote),
          checkoutExisting: null,
        }));
      }
      closeWtPopover();
    },
    [setWtState, closeWtPopover],
  );

  const commitWtPopover = useCallback(() => {
    const picked = wtPopItems[wtPopIndexRef.current];
    const shouldApplyPicked =
      picked !== undefined &&
      !(picked.kind === "pr" && picked.isFork) &&
      (wtSearch.trim() !== "" ||
        wtStateRef.current.mode !== wtPopTabRef.current ||
        wtPopNavigatedRef.current);
    if (shouldApplyPicked) {
      applyWtPopItem(picked);
      return;
    }
    if (wtPopTabRef.current === "base" && sanitizeNewBranchName(wtStateRef.current.newBranch)) {
      setWtState((prev) => ({ ...prev, explicit: true, mode: "base" }));
    }
    closeWtPopover();
  }, [wtPopItems, wtSearch, applyWtPopItem, setWtState, closeWtPopover]);

  const resetWtToAuto = useCallback(() => {
    setWtState(initialWtState(wtTargetsRef.current));
    setWtPopTab("base");
    closeWtPopover();
  }, [setWtState, setWtPopTab, closeWtPopover]);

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

      if (popoverOpenRef.current) {
        if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          setPopoverOpen(false);
          setSearch("");
          setPopIndex(0);
          dialogRef.current?.focus();
          return;
        }
        if (e.key === "ArrowDown") {
          e.preventDefault();
          e.stopPropagation();
          if (popoverItems.length > 0) {
            setPopIndex((popIndexRef.current + 1) % popoverItems.length);
          }
          return;
        }
        if (e.key === "ArrowUp") {
          e.preventDefault();
          e.stopPropagation();
          if (popoverItems.length > 0) {
            setPopIndex((popIndexRef.current - 1 + popoverItems.length) % popoverItems.length);
          }
          return;
        }
        if (e.key === "Enter") {
          e.preventDefault();
          e.stopPropagation();
          const picked = popoverItems[popIndexRef.current];
          if (picked) {
            choosePreset(picked.kind === "auto" ? null : picked.preset.name, {
              persistMru: picked.kind === "preset",
              closePopover: true,
            });
          }
          return;
        }
        if (e.key === "Tab") {
          e.preventDefault();
          e.stopPropagation();
        }
        // Keep printable typing and left/right caret movement confined to the search input.
        return;
      }

      if (wtPopOpenRef.current) {
        if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          closeWtPopover();
          return;
        }
        if (e.key === "ArrowDown") {
          e.preventDefault();
          e.stopPropagation();
          if (wtPopItems.length > 0) {
            wtPopNavigatedRef.current = true;
            setWtPopIndex((wtPopIndexRef.current + 1) % wtPopItems.length);
          }
          return;
        }
        if (e.key === "ArrowUp") {
          e.preventDefault();
          e.stopPropagation();
          if (wtPopItems.length > 0) {
            wtPopNavigatedRef.current = true;
            setWtPopIndex((wtPopIndexRef.current - 1 + wtPopItems.length) % wtPopItems.length);
          }
          return;
        }
        if (e.key === "Enter") {
          const target = e.target;
          const isBranchInput =
            target instanceof HTMLInputElement &&
            target.dataset.testid === "launcher-wt-new-branch";
          if (isBranchInput) {
            e.preventDefault();
            e.stopPropagation();
            setWtState((prev) => ({ ...prev, explicit: true, mode: "base" }));
            closeWtPopover();
            return;
          }
          if (target instanceof HTMLButtonElement) {
            return;
          }
          if (target instanceof HTMLInputElement || target === dialogRef.current || wtPopItems.length > 0) {
            const picked = wtPopItems[wtPopIndexRef.current];
            if (picked && !(picked.kind === "pr" && picked.isFork)) {
              e.preventDefault();
              e.stopPropagation();
              applyWtPopItem(picked);
              return;
            }
          }
          return;
        }
        if (e.key === "Tab") {
          e.preventDefault();
          e.stopPropagation();
        }
        return;
      }

      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        dismiss();
        return;
      }
      if (
        e.target instanceof HTMLInputElement ||
        e.target instanceof HTMLTextAreaElement
      ) {
        return;
      }
      if (inGitRepo && !e.metaKey && !e.ctrlKey && !e.altKey) {
        if (e.key === "w" || e.key === "W") {
          e.preventDefault();
          e.stopPropagation();
          setPopoverOpen(false);
          setSearch("");
          setPopIndex(0);
          wtPopNavigatedRef.current = false;
          setWtPopTab(wtStateRef.current.mode);
          setWtPopIndex(0);
          setWtPopOpen(true);
          return;
        }
        if (
          (e.key === "f" || e.key === "F") &&
          wtStateRef.current.mode === "base" &&
          (wtStateRef.current.baseRef || "HEAD") !== "HEAD"
        ) {
          e.preventDefault();
          e.stopPropagation();
          setWtState((prev) => ({
            ...prev,
            explicit: true,
            fetch: !prev.fetch,
          }));
          return;
        }
      }
      if (hasPresets && presets && !e.metaKey && !e.ctrlKey && !e.altKey) {
        if (e.key === "[" || e.key === "]") {
          e.preventDefault();
          e.stopPropagation();
          const cycle: Array<string | null> = [null, ...presets.map((p) => p.name)];
          const idx = cycle.indexOf(selectedPresetNameRef.current);
          const delta = e.key === "]" ? 1 : -1;
          const nextName = cycle[(idx + delta + cycle.length) % cycle.length] ?? null;
          choosePreset(nextName, { persistMru: false });
          return;
        }
        if (e.key === "p" || e.key === "P") {
          e.preventDefault();
          e.stopPropagation();
          setWtPopOpen(false);
          setWtSearch("");
          setPopIndex(0);
          setPopoverOpen(true);
          return;
        }
      }
      if (e.key === "ArrowUp") {
        e.preventDefault();
        e.stopPropagation();
        const cur = selectionRef.current;
        setSelection(moveMatrixSelection(cur.col, cur.row, 0, -1, launcherCtx));
        return;
      }
      if (e.key === "ArrowDown") {
        e.preventDefault();
        e.stopPropagation();
        const cur = selectionRef.current;
        setSelection(moveMatrixSelection(cur.col, cur.row, 0, 1, launcherCtx));
        return;
      }
      if (e.key === "ArrowLeft") {
        e.preventDefault();
        e.stopPropagation();
        const cur = selectionRef.current;
        setSelection(moveMatrixSelection(cur.col, cur.row, -1, 0, launcherCtx));
        return;
      }
      if (e.key === "ArrowRight") {
        e.preventDefault();
        e.stopPropagation();
        const cur = selectionRef.current;
        setSelection(moveMatrixSelection(cur.col, cur.row, 1, 0, launcherCtx));
        return;
      }
      if (e.key === "Tab") {
        e.preventDefault();
        e.stopPropagation();
        toggleDestination();
        return;
      }
      if (e.key === "Enter") {
        e.preventDefault();
        e.stopPropagation();
        const cur = selectionRef.current;
        const opt = optionAt(cur.col, cur.row);
        if (opt) launchOption(opt);
        return;
      }
      if (!e.metaKey && !e.ctrlKey && !e.altKey) {
        const opt = optionByKey(e.key);
        if (opt && disabledReasonForOption(opt, launcherCtx) === null) {
          e.preventDefault();
          e.stopPropagation();
          launchOption(opt);
        }
      }
    }

    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [
    phase,
    inGitRepo,
    hasPresets,
    presets,
    popoverItems,
    wtPopItems,
    launcherCtx,
    dismiss,
    stopRaf,
    setPhase,
    setSelection,
    setPopoverOpen,
    setPopIndex,
    setWtPopOpen,
    setWtPopTab,
    setWtPopIndex,
    setWtState,
    closeWtPopover,
    applyWtPopItem,
    choosePreset,
    toggleDestination,
    launchOption,
  ]);

  if (phase === "idle" || phase === "arming") return null;

  const isSplit = destination === "split" && splitPreview.fits;
  const splitDirLabel =
    isSplit && splitPreview.fits ? (splitPreview.dir === "h" ? "Right half" : "Bottom half") : "";

  const targetStyle: React.CSSProperties | undefined =
    isSplit && splitPreview.fits
      ? previewMeasured
        ? {
            left: splitPreview.targetRect.x,
            top: splitPreview.targetRect.y,
            width: splitPreview.targetRect.w,
            height: splitPreview.targetRect.h,
          }
        : {
            left: `${(splitPreview.targetRect.x / NOMINAL_BOX.w) * 100}%`,
            top: `${(splitPreview.targetRect.y / NOMINAL_BOX.h) * 100}%`,
            width: `${(splitPreview.targetRect.w / NOMINAL_BOX.w) * 100}%`,
            height: `${(splitPreview.targetRect.h / NOMINAL_BOX.h) * 100}%`,
          }
      : undefined;

  const targetBadge = isSplit
    ? `Split · ${splitDirLabel}`
    : sessionName
      ? `New Tab · ${sessionName}`
      : "New Tab";

  const piePath = radialPiePath(progress, DIAL_CX, DIAL_CY, DIAL_R);
  const dashOffset = DIAL_CIRCUMFERENCE * (1 - progress);

  const chipPresetNames: string[] = (() => {
    if (!hasPresets || !presets) return [];
    if (selectedPreset && !mruNames.includes(selectedPreset.name)) {
      return [...mruNames.slice(0, 2), selectedPreset.name];
    }
    return mruNames;
  })();

  const subTargetCli = selectedPreset ? selectedPreset.session?.cli : agentProvider;
  const subTransferMode = agentProvider
    ? resolveTransferMode(agentProvider, subTargetCli, cliCaps)
    : null;
  const subTransferPrefix =
    agentProvider && selectedPreset && subTargetCli && subTargetCli !== agentProvider
      ? `${agentProvider} → ${subTargetCli}`
      : agentProvider;

  const selectedBits = selectedPreset ? formatPresetSession(selectedPreset) : "";
  const inheritedBits = inheritedPreset ? formatPresetSession(inheritedPreset) : "";

  return (
    <div
      data-testid="tab-launcher-overlay"
      data-phase={phase}
      data-destination={destination}
      className={`absolute inset-0 z-50 ${phase === "holding" ? "pointer-events-none" : ""}`}
    >
      {/* Backdrop scrim (clickable in bloomed phase to dismiss) */}
      <div
        data-testid="tab-launcher-scrim"
        onClick={phase === "bloomed" ? dismiss : undefined}
        className={`absolute inset-0 ${
          phase === "bloomed" ? "bg-bg-inset/65 pointer-events-auto" : "bg-bg-inset/45 pointer-events-none"
        }`}
      />

      {/* Spatial target zone highlight */}
      <div
        data-testid="tab-launcher-target-zone"
        style={targetStyle}
        className={`pointer-events-none flex flex-col items-center justify-center rounded-md border-2 border-dashed border-accent-green bg-accent-green/10 transition-opacity ${
          isSplit ? "absolute" : "absolute inset-3"
        } ${phase === "bloomed" ? "opacity-45" : "opacity-100"}`}
      >
        <span className="absolute top-2.5 left-3 rounded border border-accent-green/40 bg-bg-card/90 px-2 py-0.5 font-mono text-[11px] text-accent-green">
          {targetBadge}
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
                &gt;_
              </span>
            </div>
            <div className="rounded border border-border bg-bg-card/95 px-2.5 py-1 text-center font-mono">
              <div className="text-[11px] text-text-primary">Release → start new terminal</div>
              <div className="text-[10px] text-text-secondary">
                Hold · ↓ options · Esc cancel · {Math.round(progress * 100)}%
              </div>
            </div>
          </div>
        )}
      </div>

      {/* Phase 2: Bloomed 2×3 choice matrix */}
      {phase === "bloomed" && (
        <div className="relative z-10 flex h-full w-full items-center justify-center p-4 pointer-events-none">
          <div
            ref={dialogRef}
            role="dialog"
            aria-modal="true"
            aria-label={destination === "split" ? "Split View — New Tab" : "New Tab"}
            tabIndex={-1}
            className="rk-launcher-matrix relative pointer-events-auto w-full max-w-[520px] rounded-md border border-border bg-bg-card p-3 font-mono shadow-xl outline-none"
          >
            {/* Header */}
            <div className="mb-2.5 flex items-center justify-between gap-2 border-b border-border pb-2">
              <div className="flex items-center gap-2">
                <span className="text-xs font-semibold text-text-primary">
                  {destination === "split" ? "Split View — New Tab" : "New Tab"}
                </span>
                {sessionName && (
                  <span className="rounded bg-bg-inset px-1.5 py-0.5 text-[10px] text-text-secondary">
                    {sessionName}
                  </span>
                )}
              </div>
              <button
                type="button"
                data-testid="launcher-dest-toggle"
                onClick={toggleDestination}
                disabled={destination === "tab" && !splitPreview.fits}
                title={
                  !splitPreview.fits && destination === "tab"
                    ? "Not enough space to split"
                    : "Toggle New Tab / Split (Tab)"
                }
                className="inline-flex items-center gap-1.5 rounded border border-border bg-bg-inset px-2 py-0.5 text-[11px] text-text-secondary hover:text-text-primary disabled:cursor-not-allowed disabled:opacity-45"
              >
                <kbd className="rounded border border-border bg-bg-card px-1 text-[10px] text-text-secondary">
                  Tab
                </kbd>
                <span className={destination === "tab" ? "text-accent-green" : "text-text-secondary"}>
                  New Tab
                </span>
                <span aria-hidden="true">/</span>
                <span className={destination === "split" ? "text-accent-green" : "text-text-secondary"}>
                  {splitPreview.fits
                    ? `Split (${splitPreview.dir === "h" ? "Right" : "Bottom"})`
                    : "Split"}
                </span>
              </button>
            </div>

            {/* Variant A2 Preset Strip (mounted only when gig provides presets) */}
            {hasPresets && presets && (
              <div className="relative mb-2.5 border-b border-border pb-2">
                <div className="flex items-center gap-1.5">
                  <div
                    data-testid="launcher-preset-chips"
                    className="flex min-w-0 flex-1 items-center gap-1 overflow-hidden"
                  >
                    <button
                      type="button"
                      data-testid="launcher-preset-chip-auto"
                      aria-pressed={selectedPresetName === null}
                      title="Inherited preset for fresh agent, same CLI for fork"
                      onClick={() => choosePreset(null, { persistMru: false })}
                      className={`inline-flex shrink-0 items-center gap-1 rounded border px-1.5 py-1 text-[10.5px] transition-colors ${
                        selectedPresetName === null
                          ? "border-accent-green bg-accent-green/10 font-semibold text-text-primary"
                          : "border-border bg-bg-inset text-text-secondary hover:border-accent-green/55 hover:text-text-primary"
                      }`}
                    >
                      <span
                        aria-hidden="true"
                        className="inline-flex h-3 w-3 items-center justify-center rounded-sm bg-accent-green/15 text-[9px] text-accent-green"
                      >
                        ●
                      </span>
                      <span>Auto</span>
                    </button>

                    {chipPresetNames.map((name) => {
                      const preset = presets.find((p) => p.name === name);
                      if (!preset) return null;
                      const pressed = selectedPresetName === preset.name;
                      const sessionDesc = formatPresetSession(preset);
                      const chipTitle = preset.session?.cli
                        ? `${preset.session.cli}${sessionDesc ? ` · ${sessionDesc}` : ""}`
                        : preset.name;
                      return (
                        <button
                          key={preset.name}
                          type="button"
                          data-testid={`launcher-preset-chip-${preset.name}`}
                          aria-pressed={pressed}
                          title={chipTitle}
                          onClick={() => choosePreset(preset.name, { persistMru: true })}
                          className={`inline-flex min-w-0 max-w-[140px] items-center gap-1 rounded border px-1.5 py-1 text-[10.5px] transition-colors ${
                            pressed
                              ? "border-accent-green bg-accent-green/10 font-semibold text-text-primary"
                              : "border-border bg-bg-inset text-text-secondary hover:border-accent-green/55 hover:text-text-primary"
                          }`}
                        >
                          <CliIcon
                            cli={resolveCliIcon(preset.session?.cli)}
                            size={12}
                            decorative
                          />
                          <span className="truncate">{preset.name}</span>
                        </button>
                      );
                    })}
                  </div>

                  <button
                    type="button"
                    data-testid="launcher-preset-all-btn"
                    aria-expanded={popoverOpen}
                    onClick={() => {
                      if (popoverOpen) {
                        setPopoverOpen(false);
                        setSearch("");
                        setPopIndex(0);
                        dialogRef.current?.focus();
                      } else {
                        setWtPopOpen(false);
                        setWtSearch("");
                        setPopIndex(0);
                        setPopoverOpen(true);
                      }
                    }}
                    className={`inline-flex shrink-0 items-center gap-1 rounded border px-2 py-1 text-[10.5px] transition-colors ${
                      popoverOpen
                        ? "border-accent-green bg-accent-green/10 text-accent-green"
                        : "border-border bg-bg-card text-text-secondary hover:border-accent-green/55 hover:text-text-primary"
                    }`}
                  >
                    <span>All {presets.length} ▾</span>
                    <kbd className="rounded border border-border bg-bg-inset px-1 text-[9.5px] text-text-secondary">
                      P
                    </kbd>
                  </button>
                </div>

                {/* Resolved Subline */}
                <div
                  data-testid="launcher-preset-subline"
                  className="mt-1.5 flex items-center justify-between gap-2 px-0.5 text-[10px] text-text-secondary"
                >
                  <span className="min-w-0 truncate">
                    {selectedPreset ? (
                      selectedPreset.session?.cli ? (
                        <>
                          session:{" "}
                          <strong className="font-semibold text-text-primary">
                            {selectedPreset.session.cli}
                          </strong>
                          {selectedBits ? ` · ${selectedBits}` : ""}
                        </>
                      ) : (
                        <>
                          preset:{" "}
                          <strong className="font-semibold text-text-primary">
                            {selectedPreset.name}
                          </strong>
                        </>
                      )
                    ) : inheritedPreset ? (
                      <>
                        inherited:{" "}
                        <strong className="font-semibold text-text-primary">
                          {inheritedPreset.name}
                        </strong>
                        {inheritedPreset.session?.cli
                          ? ` (${inheritedPreset.session.cli}${inheritedBits ? ` · ${inheritedBits}` : ""})`
                          : ""}
                      </>
                    ) : (
                      "inherited: gig defaults"
                    )}
                  </span>

                  {agentProvider ? (
                    subTransferMode ? (
                      <TransferBadge mode={subTransferMode} prefix={subTransferPrefix} />
                    ) : null
                  ) : (
                    <span className="shrink-0 text-text-secondary/80">fresh agent only</span>
                  )}
                </div>

                {/* Searchable Preset Popover */}
                {popoverOpen && (
                  <div
                    data-testid="launcher-preset-popover"
                    className="absolute left-0 right-0 top-[calc(100%+2px)] z-20 overflow-hidden rounded-md border border-accent-green bg-bg-card shadow-2xl"
                  >
                    <div className="flex items-center gap-2 border-b border-border bg-bg-inset px-2.5 py-1.5">
                      <span aria-hidden="true" className="text-[11px] text-text-secondary">
                        /
                      </span>
                      <input
                        ref={searchInputRef}
                        type="text"
                        data-testid="launcher-preset-search"
                        value={search}
                        onChange={(e) => {
                          setSearch(e.target.value);
                          setPopIndex(0);
                        }}
                        placeholder={`Filter ${presets.length} presets by name, CLI, or model…`}
                        autoComplete="off"
                        className="min-w-0 flex-1 bg-transparent font-mono text-[11px] text-text-primary placeholder:text-text-secondary/70 focus:outline-none"
                      />
                      <kbd className="rounded border border-border bg-bg-card px-1 text-[9.5px] text-text-secondary">
                        Esc
                      </kbd>
                    </div>

                    <div className="max-h-[260px] overflow-y-auto p-1">
                      {popoverItems.length === 0 ? (
                        <div className="px-3 py-3 text-center text-[11px] text-text-secondary">
                          No matching presets
                        </div>
                      ) : (
                        popoverItems.map((item, idx) => {
                          const isHi = idx === clampedPopIndex;
                          if (item.kind === "auto") {
                            const isActive = selectedPresetName === null;
                            const autoFresh = inheritedPreset
                              ? `${inheritedPreset.name}${inheritedPreset.session?.cli ? ` (${inheritedPreset.session.cli})` : ""}`
                              : "gig defaults";
                            const autoFork = agentProvider ? `same (${agentProvider})` : "n/a";
                            return (
                              <button
                                key="__auto__"
                                type="button"
                                data-testid="launcher-popover-item-auto"
                                onMouseEnter={() => setPopIndex(idx)}
                                onClick={() =>
                                  choosePreset(null, { persistMru: false, closePopover: true })
                                }
                                className={`flex w-full items-center gap-2 rounded border px-2 py-1.5 text-left text-[11px] ${
                                  isActive
                                    ? "border-accent-green bg-accent-green/10"
                                    : isHi
                                      ? "border-accent-green/45 bg-bg-inset"
                                      : "border-transparent hover:border-accent-green/45 hover:bg-bg-inset"
                                }`}
                              >
                                <span
                                  aria-hidden="true"
                                  className="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-sm bg-accent-green/15 text-[10px] text-accent-green"
                                >
                                  ●
                                </span>
                                <span className="min-w-0 flex-1">
                                  <span className="block font-semibold text-text-primary">
                                    Auto (inherited / same CLI)
                                  </span>
                                  <span className="block truncate text-[10px] text-text-secondary">
                                    Fresh: {autoFresh} · Fork: {autoFork}
                                  </span>
                                </span>
                              </button>
                            );
                          }

                          const prev = idx > 0 ? popoverItems[idx - 1] : null;
                          const showHdr =
                            !prev ||
                            prev.kind !== "preset" ||
                            prev.groupLabel !== item.groupLabel;
                          const p = item.preset;
                          const isActive = selectedPresetName === p.name;
                          const mode = agentProvider
                            ? resolveTransferMode(agentProvider, p.session?.cli, cliCaps)
                            : null;
                          const bits = formatPresetSession(p);
                          const sub = p.session?.cli
                            ? `${p.session.cli}${bits ? ` · ${bits}` : ""}`
                            : p.description ?? "";

                          return (
                            <div key={p.name}>
                              {showHdr && (
                                <div className="px-2 pt-1.5 pb-0.5 text-[9.5px] uppercase tracking-wider text-text-secondary">
                                  {item.groupLabel}
                                </div>
                              )}
                              <button
                                type="button"
                                data-testid={`launcher-popover-item-${p.name}`}
                                onMouseEnter={() => setPopIndex(idx)}
                                onClick={() =>
                                  choosePreset(p.name, { persistMru: true, closePopover: true })
                                }
                                className={`flex w-full items-center gap-2 rounded border px-2 py-1.5 text-left text-[11px] ${
                                  isActive
                                    ? "border-accent-green bg-accent-green/10"
                                    : isHi
                                      ? "border-accent-green/45 bg-bg-inset"
                                      : "border-transparent hover:border-accent-green/45 hover:bg-bg-inset"
                                }`}
                              >
                                <CliIcon
                                  cli={resolveCliIcon(p.session?.cli)}
                                  size={14}
                                  decorative
                                />
                                <span className="min-w-0 flex-1">
                                  <span className="block font-semibold text-text-primary">
                                    {p.name}
                                  </span>
                                  {sub && (
                                    <span className="block truncate text-[10px] text-text-secondary">
                                      {sub}
                                    </span>
                                  )}
                                </span>
                                {mode && <TransferBadge mode={mode} />}
                              </button>
                            </div>
                          );
                        })
                      )}
                    </div>

                    <div className="flex items-center justify-between border-t border-border bg-bg-inset px-2.5 py-1 text-[9.5px] text-text-secondary">
                      <span>↑↓ navigate · Enter pick</span>
                      <span>{presets.length} gig presets</span>
                    </div>
                  </div>
                )}
              </div>
            )}

            {/* W1 Worktree Popover */}
            {wtPopOpen && inGitRepo && (
              <div
                data-testid="launcher-wt-popover"
                className="absolute left-3 right-3 top-11 z-30 overflow-hidden rounded-md border border-signal-blue bg-bg-card shadow-2xl"
              >
                <div
                  role="tablist"
                  aria-label="Worktree mode"
                  className="grid grid-cols-4 border-b border-border bg-bg-inset"
                >
                  {WT_MODE_TABS.map((tab) => {
                    const active = wtPopTab === tab.id;
                    const tabAccent =
                      tab.id === "pr"
                        ? "border-b-purple-400"
                        : tab.id === "temp"
                          ? "border-b-amber-400"
                          : "border-b-signal-blue";
                    return (
                      <button
                        key={tab.id}
                        type="button"
                        role="tab"
                        aria-selected={active}
                        data-testid={`launcher-wt-tab-${tab.id}`}
                        onClick={() => {
                          wtPopNavigatedRef.current = false;
                          setWtPopTab(tab.id);
                          setWtPopIndex(0);
                          wtSearchInputRef.current?.focus();
                        }}
                        className={`border-b-2 px-1.5 py-1.5 text-[10px] transition-colors ${
                          active
                            ? `${tabAccent} bg-bg-card font-semibold text-text-primary`
                            : "border-b-transparent text-text-secondary hover:bg-bg-primary hover:text-text-primary"
                        }`}
                      >
                        {tab.label}
                      </button>
                    );
                  })}
                </div>

                <div className="flex items-center gap-2 border-b border-border bg-bg-inset px-2.5 py-1.5">
                  <span aria-hidden="true" className="text-[11px] text-text-secondary">
                    /
                  </span>
                  <input
                    ref={wtSearchInputRef}
                    type="text"
                    data-testid="launcher-wt-search"
                    value={wtSearch}
                    onChange={(e) => {
                      const val = e.target.value;
                      setWtSearch(val);
                      setWtPopIndex(0);
                      if (isPrQueryPrefix(val) && wtPopTab !== "pr") {
                        setWtPopTab("pr");
                      }
                    }}
                    placeholder={
                      wtPopTab === "pr"
                        ? "Filter open PRs or type #1421…"
                        : wtPopTab === "checkout"
                          ? "Filter local or remote branches…"
                          : wtPopTab === "temp"
                            ? "Filter tags, branches, or type ref…"
                            : "Filter branches, tags, or type #PR…"
                    }
                    autoComplete="off"
                    className="min-w-0 flex-1 bg-transparent font-mono text-[11px] text-text-primary placeholder:text-text-secondary/70 focus:outline-none"
                  />
                  <kbd className="rounded border border-border bg-bg-card px-1 text-[9.5px] text-text-secondary">
                    Esc
                  </kbd>
                </div>

                <div className="max-h-[210px] overflow-y-auto p-1">
                  {wtPopItems.length === 0 ? (
                    <div className="px-3 py-3 text-center text-[11px] text-text-secondary">
                      {wtPopTab === "pr"
                        ? "Type #1234 to open a PR worktree"
                        : "No matching refs"}
                    </div>
                  ) : (
                    wtPopItems.map((item, idx) => {
                      const isHi = idx === clampedWtPopIndex;
                      const prev = idx > 0 ? wtPopItems[idx - 1] : null;
                      const prevGroup =
                        prev && "groupLabel" in prev ? prev.groupLabel : undefined;
                      const curGroup = "groupLabel" in item ? item.groupLabel : undefined;
                      const showHdr = curGroup && curGroup !== prevGroup;

                      if (item.kind === "base-ref") {
                        const isActive = wtState.mode === "base" && wtState.baseRef === item.ref;
                        return (
                          <div key={`base-${item.groupLabel}-${item.ref}`}>
                            {showHdr && (
                              <div className="px-2 pt-1.5 pb-0.5 text-[9.5px] uppercase tracking-wider text-text-secondary">
                                {item.groupLabel}
                              </div>
                            )}
                            <button
                              type="button"
                              data-testid={`launcher-wt-item-base-${item.ref}`}
                              onMouseEnter={() => setWtPopIndex(idx)}
                              onClick={() => applyWtPopItem(item)}
                              className={`flex w-full items-center gap-2 rounded border px-2 py-1.5 text-left text-[11px] ${
                                isActive
                                  ? "border-signal-blue bg-signal-blue/10"
                                  : isHi
                                    ? "border-signal-blue/45 bg-bg-inset"
                                    : "border-transparent hover:border-signal-blue/45 hover:bg-bg-inset"
                              }`}
                            >
                              <span className="min-w-0 flex-1">
                                <span className="block truncate font-semibold text-text-primary">
                                  {item.label}
                                </span>
                                <span className="block truncate text-[10px] text-text-secondary">
                                  {item.sub}
                                </span>
                              </span>
                              {item.badge && (
                                <span className="shrink-0 rounded border border-signal-blue/35 bg-signal-blue/10 px-1.5 py-0.5 text-[9px] text-signal-blue">
                                  {item.badge}
                                </span>
                              )}
                            </button>
                          </div>
                        );
                      }

                      if (item.kind === "checkout-branch") {
                        const isActive =
                          wtState.mode === "checkout" && wtState.checkoutBranch === item.branch;
                        return (
                          <div key={`co-${item.groupLabel}-${item.branch}`}>
                            {showHdr && (
                              <div className="px-2 pt-1.5 pb-0.5 text-[9.5px] uppercase tracking-wider text-text-secondary">
                                {item.groupLabel}
                              </div>
                            )}
                            <button
                              type="button"
                              data-testid={`launcher-wt-item-co-${item.branch}`}
                              onMouseEnter={() => setWtPopIndex(idx)}
                              onClick={() => applyWtPopItem(item)}
                              className={`flex w-full items-center gap-2 rounded border px-2 py-1.5 text-left text-[11px] ${
                                isActive
                                  ? "border-signal-blue bg-signal-blue/10"
                                  : isHi
                                    ? "border-signal-blue/45 bg-bg-inset"
                                    : "border-transparent hover:border-signal-blue/45 hover:bg-bg-inset"
                              }`}
                            >
                              <span className="min-w-0 flex-1">
                                <span className="block truncate font-semibold text-text-primary">
                                  {item.branch}
                                </span>
                                <span className="block truncate text-[10px] text-text-secondary">
                                  {item.sub}
                                </span>
                              </span>
                              {item.worktree && (
                                <span className="shrink-0 rounded border border-cyan-400/40 bg-cyan-400/12 px-1.5 py-0.5 text-[9px] text-cyan-300">
                                  in {item.worktree.name}
                                </span>
                              )}
                            </button>
                          </div>
                        );
                      }

                      if (item.kind === "pr") {
                        const isActive = wtState.mode === "pr" && wtState.prNumber === item.number;
                        return (
                          <button
                            key={`pr-${item.number}`}
                            type="button"
                            disabled={item.isFork}
                            data-testid={`launcher-wt-item-pr-${item.number}`}
                            onMouseEnter={() => setWtPopIndex(idx)}
                            onClick={() => applyWtPopItem(item)}
                            className={`flex w-full items-center gap-2 rounded border px-2 py-1.5 text-left text-[11px] disabled:cursor-not-allowed disabled:opacity-50 ${
                              isActive
                                ? "border-purple-400 bg-purple-400/12"
                                : isHi
                                  ? "border-purple-400/45 bg-bg-inset"
                                  : "border-transparent hover:border-purple-400/45 hover:bg-bg-inset"
                            }`}
                          >
                            <span className="shrink-0 rounded border border-purple-400/40 bg-purple-400/12 px-1.5 py-0.5 text-[9.5px] font-semibold text-purple-300">
                              #{item.number}
                            </span>
                            <span className="min-w-0 flex-1">
                              <span className="block truncate font-semibold text-text-primary">
                                {item.title}
                              </span>
                              <span className="block truncate text-[10px] text-text-secondary">
                                {item.branch}
                              </span>
                            </span>
                            {item.isFork ? (
                              <span className="shrink-0 rounded border border-signal-red/40 bg-signal-red/10 px-1.5 py-0.5 text-[9px] text-signal-red">
                                fork (use checkout)
                              </span>
                            ) : item.ci ? (
                              <span className="shrink-0 rounded border border-border bg-bg-inset px-1.5 py-0.5 text-[9px] text-text-secondary">
                                {item.ci}
                              </span>
                            ) : null}
                          </button>
                        );
                      }

                      // item.kind === "temp-ref"
                      const isActive = wtState.mode === "temp" && wtState.tempRef === item.ref;
                      return (
                        <div key={`temp-${item.groupLabel}-${item.ref}`}>
                          {showHdr && (
                            <div className="px-2 pt-1.5 pb-0.5 text-[9.5px] uppercase tracking-wider text-text-secondary">
                              {item.groupLabel}
                            </div>
                          )}
                          <button
                            type="button"
                            data-testid={`launcher-wt-item-temp-${item.ref}`}
                            onMouseEnter={() => setWtPopIndex(idx)}
                            onClick={() => applyWtPopItem(item)}
                            className={`flex w-full items-center gap-2 rounded border px-2 py-1.5 text-left text-[11px] ${
                              isActive
                                ? "border-amber-400 bg-amber-400/12"
                                : isHi
                                  ? "border-amber-400/45 bg-bg-inset"
                                  : "border-transparent hover:border-amber-400/45 hover:bg-bg-inset"
                            }`}
                          >
                            <span className="min-w-0 flex-1">
                              <span className="block truncate font-semibold text-text-primary">
                                {item.ref}
                              </span>
                              <span className="block truncate text-[10px] text-text-secondary">
                                {item.sub}
                              </span>
                            </span>
                            <span className="shrink-0 rounded border border-amber-400/40 bg-amber-400/12 px-1.5 py-0.5 text-[9px] text-amber-300">
                              detached
                            </span>
                          </button>
                        </div>
                      );
                    })
                  )}
                </div>

                {/* Mode-specific extras */}
                <div className="flex flex-col gap-1.5 border-t border-border bg-bg-inset px-2.5 py-2">
                  {wtPopTab === "base" && (
                    <input
                      type="text"
                      data-testid="launcher-wt-new-branch"
                      value={wtState.newBranch}
                      onChange={(e) =>
                        setWtState((prev) => ({
                          ...prev,
                          explicit: true,
                          mode: "base",
                          newBranch: e.target.value,
                        }))
                      }
                      placeholder="Optional new branch name (blank = random)…"
                      autoComplete="off"
                      className="w-full rounded border border-border bg-bg-card px-2 py-1 font-mono text-[10.5px] text-text-primary placeholder:text-text-secondary/70 focus:border-signal-blue focus:outline-none"
                    />
                  )}
                  <div className="flex flex-wrap items-center gap-3 text-[10px] text-text-secondary">
                    {(wtPopTab === "base" || wtPopTab === "temp") && (
                      <label className="inline-flex cursor-pointer items-center gap-1.5 select-none">
                        <input
                          type="checkbox"
                          data-testid="launcher-wt-fetch-check"
                          checked={wtState.fetch}
                          onChange={(e) =>
                            setWtState((prev) => ({
                              ...prev,
                              explicit: true,
                              mode: wtPopTab,
                              fetch: e.target.checked,
                            }))
                          }
                        />
                        <span>--fetch remote first</span>
                      </label>
                    )}
                    {wtPopTab === "temp" ? (
                      <label className="inline-flex cursor-pointer items-center gap-1.5 select-none">
                        <input
                          type="checkbox"
                          data-testid="launcher-wt-temp-init-check"
                          checked={wtState.tempInit}
                          onChange={(e) =>
                            setWtState((prev) => ({
                              ...prev,
                              explicit: true,
                              mode: "temp",
                              tempInit: e.target.checked,
                            }))
                          }
                        />
                        <span>--init (run init script)</span>
                      </label>
                    ) : (
                      <label className="inline-flex cursor-pointer items-center gap-1.5 select-none">
                        <input
                          type="checkbox"
                          data-testid="launcher-wt-noinit-check"
                          checked={wtState.noInit}
                          onChange={(e) =>
                            setWtState((prev) => ({
                              ...prev,
                              explicit: true,
                              noInit: e.target.checked,
                            }))
                          }
                        />
                        <span>--no-init</span>
                      </label>
                    )}
                  </div>
                </div>

                <div className="flex items-center justify-between gap-2 border-t border-border bg-bg-card px-2.5 py-1.5 text-[9.5px] text-text-secondary">
                  <span className="min-w-0 truncate">
                    {wtState.explicit
                      ? `Override: ${wtPillLabel(wtState, wtTargets)}`
                      : `Auto: ${wtPillLabel(wtState, wtTargets)}`}
                  </span>
                  <div className="flex shrink-0 items-center gap-1.5">
                    {wtState.explicit && (
                      <button
                        type="button"
                        data-testid="launcher-wt-reset-auto"
                        onClick={resetWtToAuto}
                        className="rounded border border-border bg-bg-inset px-2 py-0.5 text-[10px] text-text-secondary hover:text-text-primary"
                      >
                        Reset Auto
                      </button>
                    )}
                    <button
                      type="button"
                      data-testid="launcher-wt-apply"
                      onClick={commitWtPopover}
                      className="rounded border border-signal-blue bg-signal-blue/15 px-2 py-0.5 text-[10px] font-semibold text-text-primary hover:bg-signal-blue/25"
                    >
                      Apply ↵
                    </button>
                  </div>
                </div>
              </div>
            )}

            {/* 2×3 Matrix */}
            <div className="grid grid-cols-2 gap-3">
              {([0, 1] as const).map((col) => (
                <div key={col} className="flex flex-col gap-1.5">
                  <div className="flex min-h-[20px] items-center justify-between gap-1.5 px-1 text-[10px] uppercase tracking-wider text-text-secondary">
                    <span className="truncate">
                      {col === 1 && inGitRepo ? wtColumn2Header(wtState) : TAB_LAUNCHER_COLUMNS[col]}
                    </span>
                    {col === 1 && inGitRepo && (() => {
                      const pillLabel = wtPillLabel(wtState, wtTargets);
                      return (
                        <button
                          type="button"
                          data-testid="launcher-wt-pill"
                          aria-expanded={wtPopOpen}
                          title={`${pillLabel} — Worktree target options (W)`}
                          onClick={() => {
                            if (wtPopOpen) {
                              closeWtPopover();
                            } else {
                              setPopoverOpen(false);
                              setSearch("");
                              setPopIndex(0);
                              wtPopNavigatedRef.current = false;
                              setWtPopTab(wtState.mode);
                              setWtPopIndex(0);
                              setWtPopOpen(true);
                            }
                          }}
                          className={`inline-flex max-w-[164px] shrink-0 items-center gap-1 rounded border px-1.5 py-0.5 font-mono text-[9.5px] normal-case tracking-normal transition-colors ${wtPillClasses(
                            wtState,
                            wtPopOpen,
                          )}`}
                        >
                          <span aria-hidden="true">⎇</span>
                          <span className="truncate">{pillLabel}</span>
                          <kbd className="rounded border border-border bg-bg-card px-1 text-[9px] text-text-secondary">
                            W
                          </kbd>
                        </button>
                      );
                    })()}
                  </div>
                  {([0, 1, 2] as const).map((row) => {
                    const opt = optionAt(col, row)!;
                    const reason = disabledReasonForOption(opt, launcherCtx);
                    const disabled = reason !== null;
                    const selected =
                      !disabled && selection.col === col && selection.row === row;
                    const badge = badgeForOption(opt, launcherCtx);
                    return (
                      <button
                        key={opt.id}
                        type="button"
                        data-testid={`launcher-option-${opt.id}`}
                        aria-selected={selected}
                        disabled={disabled}
                        onMouseEnter={() => {
                          if (!disabled) setSelection({ col, row });
                        }}
                        onClick={() => launchOption(opt)}
                        className={`flex items-start gap-2 rounded border px-2.5 py-2 text-left transition-colors ${
                          disabled
                            ? "cursor-not-allowed border-border/50 bg-bg-inset/40 opacity-50"
                            : selected
                              ? "border-accent-green bg-accent-green/10 ring-1 ring-accent-green/40"
                              : "border-border bg-bg-primary hover:border-accent-green/60 hover:bg-bg-inset"
                        }`}
                      >
                        <span
                          aria-hidden="true"
                          className={`mt-0.5 w-4 shrink-0 text-center text-xs ${
                            disabled
                              ? "text-text-secondary"
                              : selected
                                ? "text-accent-green"
                                : "text-text-primary"
                          }`}
                        >
                          {opt.glyph}
                        </span>
                        <span className="min-w-0 flex-1">
                          <span className="block truncate text-xs font-medium text-text-primary">
                            {titleForOption(opt, launcherCtx)}
                          </span>
                          <span className="mt-0.5 flex items-center gap-1.5">
                            <span
                              className={`min-w-0 truncate text-[10px] ${
                                disabled ? "text-signal-red" : "text-text-secondary"
                              }`}
                            >
                              {disabled ? reason : subtitleForOption(opt, launcherCtx)}
                            </span>
                            {badge && <TransferBadge mode={badge} />}
                          </span>
                        </span>
                        <kbd className="mt-0.5 shrink-0 rounded border border-border bg-bg-inset px-1 text-[10px] text-text-secondary">
                          {opt.key}
                        </kbd>
                      </button>
                    );
                  })}
                </div>
              ))}
            </div>

            {/* Footer hints */}
            <div className="mt-3 flex items-center justify-between border-t border-border pt-2 text-[10px] text-text-secondary">
              <span>↑↓←→ select · Enter launch · 1–6 quick</span>
              <span>
                {[
                  hasPresets ? "[/] preset · P" : null,
                  inGitRepo
                    ? wtState.mode === "base" && (wtState.baseRef || "HEAD") !== "HEAD"
                      ? "W wt · F fetch"
                      : "W wt"
                    : null,
                  "Tab tab/split · Esc dismiss",
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </span>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
