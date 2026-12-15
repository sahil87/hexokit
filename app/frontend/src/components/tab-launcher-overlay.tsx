import {
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import { useOccludes } from "@/hooks/use-occludes";
import {
  TAB_LAUNCHER_COLUMNS,
  TAB_LAUNCHER_HOLD_MS,
  TAB_LAUNCHER_OPTIONS,
  TAB_LAUNCHER_TAP_GRACE_MS,
  computeSplitPreview,
  disabledReasonForOption,
  initialMatrixSelection,
  moveMatrixSelection,
  optionAt,
  optionByKey,
  radialPiePath,
  subtitleForOption,
  type SplitPreviewResult,
  type TabLauncherActionId,
  type TabLauncherContext,
  type TabLauncherDestination,
  type TabLauncherOption,
  type TabLauncherPhase,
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
  agentProvider?: string;
  agentPaneAvailable?: boolean;
  /** Function returning live layout snapshot at trigger time (keeps hold start synchronous & fresh). */
  getLayoutSnapshot: () => {
    tree: Layout;
    focusedLeafId: string | undefined;
    box: Rect;
    measured: boolean;
    sizes: LayoutSizes | undefined;
    zoomed: boolean;
  };
  onLaunch: (actionId: TabLauncherActionId, destination: TabLauncherDestination) => void;
  onSplitRefused: () => void;
  onPhaseChange?: (phase: TabLauncherPhase) => void;
}

const DIAL_CX = 38;
const DIAL_CY = 38;
const DIAL_R = 30;
const DIAL_CIRCUMFERENCE = 2 * Math.PI * DIAL_R;

export function TabLauncherOverlay({
  controllerRef,
  sessionName,
  inGitRepo,
  canFork,
  agentProvider,
  agentPaneAvailable,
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

  const phaseRef = useRef<TabLauncherPhase>("idle");
  const destinationRef = useRef<TabLauncherDestination>("tab");
  const selectionRef = useRef<{ col: 0 | 1; row: 0 | 1 | 2 }>(initialMatrixSelection());
  const rafRef = useRef<number | null>(null);
  const previousFocusRef = useRef<HTMLElement | null>(null);
  const dialogRef = useRef<HTMLDivElement | null>(null);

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
    setPhase("idle");
    restorePreviousFocus();
  }, [stopRaf, setPhase, restorePreviousFocus]);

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

  const launcherCtx: TabLauncherContext = useMemo(
    () => ({
      inGitRepo,
      canFork,
      splitAvailable: splitPreview.fits,
      agentProvider,
      agentPaneAvailable,
    }),
    [inGitRepo, canFork, splitPreview.fits, agentProvider, agentPaneAvailable],
  );

  const launchOption = useCallback(
    (opt: TabLauncherOption) => {
      if (disabledReasonForOption(opt, launcherCtx) !== null) return;
      stopRaf();
      const dest = destinationRef.current;
      setProgress(0);
      setPhase("idle");
      previousFocusRef.current = null;
      onLaunch(opt.id, dest);
    },
    [launcherCtx, stopRaf, setPhase, onLaunch],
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
    [computeCurrentPreview, onSplitRefused, stopRaf, setDestination, setSelection, setPhase],
  );

  const releaseHold = useCallback(() => {
    const current = phaseRef.current;
    if (current !== "arming" && current !== "holding") return;
    stopRaf();
    const dest = destinationRef.current;
    setProgress(0);
    setPhase("idle");
    previousFocusRef.current = null;
    onLaunch("term-here", dest);
  }, [stopRaf, setPhase, onLaunch]);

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
      setProgress(1);
      setPhase("bloomed");
    },
    [computeCurrentPreview, onSplitRefused, stopRaf, setDestination, setSelection, setPhase],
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

  // Focus the dialog when it blooms so keyboard navigation stays trapped cleanly.
  useEffect(() => {
    if (phase === "bloomed") {
      dialogRef.current?.focus();
    }
  }, [phase]);

  const toggleDestination = useCallback(() => {
    const next: TabLauncherDestination = destinationRef.current === "tab" ? "split" : "tab";
    if (next === "split" && !splitPreview.fits) return;
    setDestination(next);
  }, [splitPreview.fits, setDestination]);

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

      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        dismiss();
        return;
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
  }, [phase, launcherCtx, dismiss, stopRaf, setPhase, setSelection, toggleDestination, launchOption]);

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
            className="rk-launcher-matrix pointer-events-auto w-full max-w-[520px] rounded-md border border-border bg-bg-card p-3 font-mono shadow-xl outline-none"
          >
            {/* Header */}
            <div className="mb-3 flex items-center justify-between gap-2 border-b border-border pb-2">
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

            {/* 2×3 Matrix */}
            <div className="grid grid-cols-2 gap-3">
              {([0, 1] as const).map((col) => (
                <div key={col} className="flex flex-col gap-1.5">
                  <div className="px-1 text-[10px] uppercase tracking-wider text-text-secondary">
                    {TAB_LAUNCHER_COLUMNS[col]}
                  </div>
                  {([0, 1, 2] as const).map((row) => {
                    const opt = optionAt(col, row)!;
                    const reason = disabledReasonForOption(opt, launcherCtx);
                    const disabled = reason !== null;
                    const selected =
                      !disabled && selection.col === col && selection.row === row;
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
                            {opt.title}
                          </span>
                          <span
                            className={`block truncate text-[10px] ${
                              disabled ? "text-signal-red" : "text-text-secondary"
                            }`}
                          >
                            {disabled ? reason : subtitleForOption(opt, launcherCtx)}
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
              <span>Tab tab/split · Esc dismiss</span>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
