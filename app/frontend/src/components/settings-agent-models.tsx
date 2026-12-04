import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { getGigModels, refreshGigModels, type GigCliModels, type GigModelsDocument } from "@/api/client";
import { smallButtonClass } from "@/components/settings-agents-shared";
import { onPresetsIntent, takeModelsRefreshIntent } from "@/lib/agent-presets-intent";
import { formatDuration } from "@/lib/format";

export function useAgentModels() {
  const [doc, setDoc] = useState<GigModelsDocument>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const cachedRead = useRef<Promise<GigModelsDocument> | null>(null);
  const refreshing = useRef(false);

  useEffect(() => {
    let active = true;
    // StrictMode replays effects on mount. The cached read belongs to the mount.
    const read = (cachedRead.current ??= getGigModels());
    void read.then((cached) => {
      if (active) setDoc((current) => current ?? cached);
    }).catch(() => {
      // The editor can still offer inherited and custom model values.
    });
    return () => { active = false; };
  }, []);

  const refresh = useCallback(async () => {
    if (refreshing.current) return;
    refreshing.current = true;
    setBusy(true);
    setError("");
    try {
      setDoc(await refreshGigModels());
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to refresh models");
    } finally {
      refreshing.current = false;
      setBusy(false);
    }
  }, []);

  useEffect(() => {
    const take = () => {
      if (takeModelsRefreshIntent()) void refresh();
    };
    take();
    return onPresetsIntent(take);
  }, [refresh]);

  const modelsByCli = useMemo(
    () => new Map(doc?.models.map((entry) => [entry.cli, entry.models])),
    [doc],
  );
  return { doc, modelsByCli, refresh, busy, error };
}

function modelSource(entry: GigCliModels, now: number): string {
  if (entry.from === "definition") return "from its definition";
  const fetched = Date.parse(entry.fetched_at ?? "");
  if (Number.isFinite(fetched)) return `fetched ${formatDuration((now - fetched) / 1000)} ago`;
  return entry.from === "stale-cache" || entry.from === "cache" ? "from cache" : "";
}

export function AgentModels({ doc, refresh, busy, error }: {
  doc?: GigModelsDocument;
  refresh: () => Promise<void>;
  busy: boolean;
  error: string;
}) {
  const now = Date.now();
  return (
    <section aria-label="Models" className="flex flex-col gap-2 rounded border border-border bg-bg-card p-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h4 className="text-[11px] uppercase tracking-wider text-text-secondary">Models</h4>
        <button type="button" className={smallButtonClass} disabled={busy} onClick={() => void refresh()}>
          {busy ? "Refreshing…" : "Refresh models"}
        </button>
      </div>
      {!!doc?.models.length && (
        <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-text-secondary">
          {doc.models.map((entry) => {
            const source = modelSource(entry, now);
            return (
              <li key={entry.cli} title={entry.fetched_at}>
                {source ? `${entry.cli} · ${source}` : entry.cli}
                {entry.from === "stale-cache" && <span className="ml-1.5 text-signal-yellow">refresh due</span>}
              </li>
            );
          })}
        </ul>
      )}
      {error && <p role="alert" className="text-xs text-signal-red break-words">{error}</p>}
      {!error && !!doc?.warnings?.length && (
        <ul aria-label="Model discovery warnings" className="text-xs text-signal-yellow break-words">
          {doc.warnings.map((warning, i) => <li key={i}>{warning}</li>)}
        </ul>
      )}
    </section>
  );
}
