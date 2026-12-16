import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  getRecoveryOffers,
  restoreRecoveryServer,
  dismissRecoveryServer,
  type RecoveryOffer,
  type RecoveryRestoreReport,
} from "@/api/client";
import { SectionHeading } from "@/components/section-heading";
import { useToast } from "@/components/toast";
import { useSessionContext } from "@/contexts/session-context";
import { useTheme } from "@/contexts/theme-context";
import { colorValueToHex } from "@/themes";
import { formatDuration } from "@/lib/format";

export type RecoveryRestoreOptions = {
  resumeAgents?: boolean;
};

/**
 * Shared state for the Host Overview RECOVERY zone: the pre-shutdown offer
 * list, selection checkboxes, default-on resume-agents toggle, and the
 * restore/dismiss flows. The page owns the hook once and hands the result to
 * both `RecoverySection` and the palette registration (Constitution V).
 *
 * Data flow: one GET on mount + a refetch after the hook's own
 * restore/dismiss mutations. NEVER setInterval+fetch polling; no new SSE
 * kind. A fetch failure resolves to zero offers, so the section stays hidden.
 */
export type RecoveryState = {
  offers: RecoveryOffer[];
  /** True once the initial GET /api/recovery request has settled (success or error). */
  loaded: boolean;
  /** Servers whose restore POST is in flight (per-row "restoring…" state). */
  restoring: ReadonlySet<string>;
  /** Selected servers for bulk Restore/Dismiss (all offers checked by default). */
  selected: ReadonlySet<string>;
  /** Whether to resume captured resumable agent conversations idle at composer (default true). */
  resumeAgents: boolean;
  setResumeAgents: (value: boolean) => void;
  toggleSelect: (server: string) => void;
  restore: (server: string, opts?: RecoveryRestoreOptions) => Promise<void>;
  restoreAll: (opts?: RecoveryRestoreOptions) => Promise<void>;
  restoreSelected: (opts?: RecoveryRestoreOptions) => Promise<void>;
  dismiss: (server: string) => Promise<void>;
  dismissAll: () => Promise<void>;
  dismissSelected: () => Promise<void>;
};

function countOfferResumable(offer: RecoveryOffer): number {
  if (typeof offer.resumableCount === "number") {
    return offer.resumableCount;
  }
  let count = 0;
  for (const sess of offer.sessions) {
    for (const win of sess.windows) {
      if (win.agentSessions) {
        count += win.agentSessions.filter((a) => a.resumable).length;
      }
    }
  }
  return count;
}

function countReportResumedAgents(report: RecoveryRestoreReport): number {
  let total = 0;
  for (const sess of report.sessions ?? []) {
    for (const win of sess.windows) {
      total += win.resumedAgents?.length ?? 0;
    }
  }
  return total;
}

function formatRestoreToast(servers: string[], resumedCount: number): string {
  const names = servers.join(", ");
  if (resumedCount > 0) {
    return `Restored ${names} (${resumedCount} agent${resumedCount !== 1 ? "s" : ""} resumed)`;
  }
  return `Restored ${names}`;
}

export function useRecoveryOffers(): RecoveryState {
  const { addToast } = useToast();
  const { refreshServers } = useSessionContext();
  const [offers, setOffers] = useState<RecoveryOffer[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [restoring, setRestoring] = useState<ReadonlySet<string>>(new Set());
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [resumeAgents, setResumeAgents] = useState(true);

  const offersRef = useRef(offers);
  offersRef.current = offers;
  const selectedRef = useRef(selected);
  selectedRef.current = selected;
  const resumeAgentsRef = useRef(resumeAgents);
  resumeAgentsRef.current = resumeAgents;
  const seenServersRef = useRef<Set<string>>(new Set());

  const syncSelection = useCallback((nextOffers: RecoveryOffer[]) => {
    const present = new Set(nextOffers.map((o) => o.server));
    const newlyAdded = new Set<string>();
    for (const s of present) {
      if (!seenServersRef.current.has(s)) {
        newlyAdded.add(s);
      }
    }
    seenServersRef.current = present;
    setSelected((prev) => {
      const next = new Set<string>();
      for (const s of prev) {
        if (present.has(s)) next.add(s);
      }
      for (const s of newlyAdded) {
        next.add(s);
      }
      return next;
    });
  }, []);

  const refetch = useCallback(async () => {
    try {
      const nextOffers = await getRecoveryOffers();
      setOffers(nextOffers);
      syncSelection(nextOffers);
    } catch {
      setOffers([]);
      syncSelection([]);
    } finally {
      setLoaded(true);
    }
  }, [syncSelection]);

  useEffect(() => {
    void refetch();
  }, [refetch]);

  const toggleSelect = useCallback((server: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(server)) next.delete(server);
      else next.add(server);
      return next;
    });
  }, []);

  const restoreOne = useCallback(
    async (server: string, useResume: boolean): Promise<number | null> => {
      setRestoring((prev) => new Set(prev).add(server));
      try {
        const report = await restoreRecoveryServer(server, { resumeAgents: useResume });
        setOffers((prev) => {
          const next = prev.filter((o) => o.server !== server);
          syncSelection(next);
          return next;
        });
        void refetch();
        // The server list is fetch-on-demand (not SSE-carried): refresh it so
        // the restored server's live tile appears without waiting for SSE.
        refreshServers();
        return countReportResumedAgents(report);
      } catch (err) {
        addToast(err instanceof Error ? err.message : "Restore failed");
        return null;
      } finally {
        setRestoring((prev) => {
          const next = new Set(prev);
          next.delete(server);
          return next;
        });
      }
    },
    [addToast, refreshServers, refetch, syncSelection],
  );

  const restore = useCallback(
    async (server: string, opts?: RecoveryRestoreOptions) => {
      const useResume = opts?.resumeAgents ?? resumeAgentsRef.current;
      const resumedCount = await restoreOne(server, useResume);
      if (resumedCount !== null) {
        addToast(formatRestoreToast([server], resumedCount));
      }
    },
    [addToast, restoreOne],
  );

  const restoreList = useCallback(
    async (targets: RecoveryOffer[], opts?: RecoveryRestoreOptions) => {
      const useResume = opts?.resumeAgents ?? resumeAgentsRef.current;
      const restored: string[] = [];
      let totalResumed = 0;
      for (const offer of targets) {
        const resumedCount = await restoreOne(offer.server, useResume);
        if (resumedCount !== null) {
          restored.push(offer.server);
          totalResumed += resumedCount;
        }
      }
      if (restored.length > 0) {
        addToast(formatRestoreToast(restored, totalResumed));
      }
    },
    [addToast, restoreOne],
  );

  const restoreAll = useCallback(
    async (opts?: RecoveryRestoreOptions) => {
      await restoreList(offersRef.current, opts);
    },
    [restoreList],
  );

  const restoreSelected = useCallback(
    async (opts?: RecoveryRestoreOptions) => {
      const targets = offersRef.current.filter((o) => selectedRef.current.has(o.server));
      await restoreList(targets, opts);
    },
    [restoreList],
  );

  const dismiss = useCallback(
    async (server: string) => {
      try {
        await dismissRecoveryServer(server);
        setOffers((prev) => {
          const next = prev.filter((o) => o.server !== server);
          syncSelection(next);
          return next;
        });
        void refetch();
      } catch (err) {
        addToast(err instanceof Error ? err.message : "Dismiss failed");
      }
    },
    [addToast, refetch, syncSelection],
  );

  const dismissAll = useCallback(async () => {
    for (const offer of offersRef.current) {
      await dismiss(offer.server);
    }
  }, [dismiss]);

  const dismissSelected = useCallback(async () => {
    const targets = offersRef.current.filter((o) => selectedRef.current.has(o.server));
    for (const offer of targets) {
      await dismiss(offer.server);
    }
  }, [dismiss]);

  return useMemo(
    () => ({
      offers,
      loaded,
      restoring,
      selected,
      resumeAgents,
      setResumeAgents,
      toggleSelect,
      restore,
      restoreAll,
      restoreSelected,
      dismiss,
      dismissAll,
      dismissSelected,
    }),
    [
      offers,
      loaded,
      restoring,
      selected,
      resumeAgents,
      toggleSelect,
      restore,
      restoreAll,
      restoreSelected,
      dismiss,
      dismissAll,
      dismissSelected,
    ],
  );
}

/** Relative age from `.last-shutdown.json`'s `shutdownAt` (falling back to
 *  `takenAt`). Computed at render — no ticking clock. */
function ageLabel(ts: string): string {
  const ms = Date.parse(ts);
  if (Number.isNaN(ms)) return "unknown";
  const elapsed = Math.max(0, Math.floor(Date.now() / 1000 - ms / 1000));
  return `${formatDuration(elapsed)} ago`;
}

function RecoveryTree({
  offer,
  resumeAgents,
}: {
  offer: RecoveryOffer;
  resumeAgents: boolean;
}) {
  const { theme } = useTheme();
  return (
    <div className="mt-2 border-t border-border pt-2 flex flex-col gap-2">
      {offer.sessions.map((session) => {
        const hex = session.color
          ? colorValueToHex(session.color, theme.palette)
          : null;
        return (
          <div key={session.name} data-testid={`recovery-session-${session.name}`}>
            <div className="flex items-center gap-1.5 text-xs text-text-primary">
              {hex && (
                <span
                  aria-hidden="true"
                  className="w-[7px] h-[7px] rounded-full shrink-0"
                  style={{ backgroundColor: hex }}
                />
              )}
              {session.name}
            </div>
            <div className="ml-3 flex flex-col gap-0.5">
              {session.windows.map((win) => (
                <div key={win.index} className="text-xs font-mono">
                  <span className="text-text-secondary">
                    {win.index}: <span className="text-text-primary">{win.name}</span>
                    {" · "}
                    {win.paneCount} pane{win.paneCount !== 1 ? "s" : ""}
                    {win.agentSessions && win.agentSessions.length > 0
                      ? win.agentSessions.map((agent) => (
                          <span
                            key={agent.ref}
                            className="ml-1.5 border border-border rounded px-1 text-text-secondary"
                          >
                            {agent.cli} ·{" "}
                            {agent.resumable && resumeAgents ? "resume" : "shell only"}
                          </span>
                        ))
                      : win.resumable && (
                          <span className="ml-1.5 border border-border rounded px-1 text-text-secondary">
                            resumable
                          </span>
                        )}
                  </span>
                  {win.commands.length > 0 && (
                    <div className="ml-4 text-text-secondary truncate">
                      {win.commands.join(", ")}
                    </div>
                  )}
                </div>
              ))}
            </div>
          </div>
        );
      })}
    </div>
  );
}

function RecoveryRow({
  offer,
  isSelected,
  isRestoring,
  isExpanded,
  resumeAgents,
  onToggleSelect,
  onToggleExpand,
  onRestore,
  onDismiss,
}: {
  offer: RecoveryOffer;
  isSelected: boolean;
  isRestoring: boolean;
  isExpanded: boolean;
  resumeAgents: boolean;
  onToggleSelect: () => void;
  onToggleExpand: () => void;
  onRestore: () => void;
  onDismiss: () => void;
}) {
  const resumableCount = countOfferResumable(offer);
  const age = ageLabel(offer.shutdownAt ?? offer.takenAt);
  return (
    <div
      className="bg-bg-card border border-border rounded px-3 py-2"
      data-testid={`recovery-row-${offer.server}`}
    >
      <div className="flex items-center gap-2">
        <input
          type="checkbox"
          checked={isSelected}
          onChange={onToggleSelect}
          disabled={isRestoring}
          aria-label={`Select ${offer.server}`}
          className="shrink-0 accent-accent cursor-pointer"
        />
        <button
          onClick={onToggleExpand}
          aria-expanded={isExpanded}
          aria-label={`${isExpanded ? "Hide" : "Show"} layout for ${offer.server}`}
          className="shrink-0 text-xs text-text-secondary hover:text-text-primary transition-colors"
        >
          {isExpanded ? "▾" : "▸"}
        </button>
        {/* Hollow (non-live) dot: the ring shape of the status-dot ladder's
            at-rest tier — a dead server never reads as solid/live. */}
        <span
          role="img"
          aria-label="not running"
          className="w-[7px] h-[7px] rounded-full shrink-0 text-text-secondary"
          style={{ border: "1.8px solid currentColor", backgroundColor: "transparent" }}
        />
        <span className="text-text-primary font-medium text-sm truncate">{offer.server}</span>
        <div className="ml-auto flex items-center gap-2 shrink-0">
          {isRestoring ? (
            <span className="text-xs text-text-secondary">restoring…</span>
          ) : (
            <>
              <button
                onClick={onRestore}
                aria-label={`Restore ${offer.server}`}
                className="text-xs px-2 py-1 border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors"
              >
                Restore
              </button>
              <button
                onClick={onDismiss}
                aria-label={`Dismiss recovery for ${offer.server}`}
                className="text-xs px-1.5 py-1 text-text-secondary hover:text-text-primary transition-colors"
              >
                ×
              </button>
            </>
          )}
        </div>
      </div>
      <div className="text-xs text-text-secondary font-mono mt-1 ml-9">
        {offer.sessionCount} group{offer.sessionCount !== 1 ? "s" : ""}
        {" · "}
        {offer.windowCount} tab{offer.windowCount !== 1 ? "s" : ""}
        {resumableCount > 0 && (
          <>
            {" · "}
            {resumableCount} agent{resumableCount !== 1 ? "s" : ""}
          </>
        )}
        {" · "}active before shutdown ({age})
      </div>
      {isExpanded && <RecoveryTree offer={offer} resumeAgents={resumeAgents} />}
    </div>
  );
}

/**
 * The Host Overview RECOVERY zone: pre-shutdown cohort workspaces eligible
 * for one-click restore (with idle-at-composer agent resumption enabled by
 * default). Renders ONLY when offers exist — zero footprint otherwise.
 */
export function RecoverySection({ recovery }: { recovery: RecoveryState }) {
  const {
    offers,
    restoring,
    selected,
    resumeAgents,
    setResumeAgents,
    toggleSelect,
    restore,
    restoreSelected,
    dismiss,
    dismissSelected,
  } = recovery;
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());

  if (offers.length === 0) return null;

  const totalResumable = offers.reduce((sum, o) => sum + countOfferResumable(o), 0);
  const selectedCount = offers.filter((o) => selected.has(o.server)).length;
  const allSelected = selectedCount === offers.length;

  const toggleExpand = (server: string) =>
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(server)) next.delete(server);
      else next.add(server);
      return next;
    });

  return (
    <section aria-label="Recovery" className="mb-6 max-w-xl">
      <SectionHeading
        label="Recovery"
        className="mb-2"
        side={
          totalResumable > 0 || offers.length > 1 ? (
            <span className="flex flex-wrap items-center gap-2">
              {totalResumable > 0 && (
                <label className="inline-flex items-center gap-1.5 text-xs text-text-secondary cursor-pointer select-none">
                  <input
                    type="checkbox"
                    checked={resumeAgents}
                    onChange={(e) => setResumeAgents(e.target.checked)}
                    aria-label="Resume agents"
                    className="accent-accent cursor-pointer"
                  />
                  <span>Resume agents ({totalResumable})</span>
                </label>
              )}
              {offers.length > 1 && (
                <>
                  <button
                    onClick={() => void restoreSelected()}
                    disabled={selectedCount === 0}
                    className="text-xs px-2 py-1 border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-40 disabled:pointer-events-none"
                  >
                    {allSelected
                      ? `Restore all (${offers.length})`
                      : `Restore selected (${selectedCount})`}
                  </button>
                  <button
                    onClick={() => void dismissSelected()}
                    disabled={selectedCount === 0}
                    className="text-xs px-2 py-1 border border-border rounded text-text-secondary hover:text-text-primary hover:border-text-secondary transition-colors disabled:opacity-40 disabled:pointer-events-none"
                  >
                    {allSelected ? "Dismiss all" : "Dismiss selected"}
                  </button>
                </>
              )}
            </span>
          ) : undefined
        }
      />
      <div className="flex flex-col gap-1.5">
        {offers.map((offer) => (
          <RecoveryRow
            key={offer.server}
            offer={offer}
            isSelected={selected.has(offer.server)}
            isRestoring={restoring.has(offer.server)}
            isExpanded={expanded.has(offer.server)}
            resumeAgents={resumeAgents}
            onToggleSelect={() => toggleSelect(offer.server)}
            onToggleExpand={() => toggleExpand(offer.server)}
            onRestore={() => void restore(offer.server)}
            onDismiss={() => void dismiss(offer.server)}
          />
        ))}
      </div>
    </section>
  );
}
