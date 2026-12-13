import { useState, useEffect, useRef } from "react";
import { ICON_CLASS, ICON_CLASS_COMPACT } from "./sidebar/icons";
import { sparkline } from "@/lib/sparkline";
import { gaugeBar, gaugeColor, formatMemory } from "@/lib/gauge";
import { Tip } from "@/components/tip";
import type { MetricsSnapshot } from "@/types";

/** Format uptime seconds as "Nd Nh" or "Nh Nm" if < 1 day. */
export function formatUptime(secs: number): string {
  if (secs <= 0) return "0m";
  const days = Math.floor(secs / 86400);
  const hours = Math.floor((secs % 86400) / 3600);
  const minutes = Math.floor((secs % 3600) / 60);
  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  return `${minutes}m`;
}

/** Format bytes as compact disk display (e.g., "82/250G"). */
export function formatDisk(used: number, total: number): string {
  const GB = 1024 * 1024 * 1024;
  const usedG = used / GB;
  const totalG = total / GB;
  return `${Math.round(usedG)}/${Math.round(totalG)}G`;
}

/**
 * Layout-agnostic presentational component for a host metrics snapshot.
 * Renders CPU sparkline, memory gauge, disk + uptime, and load averages using
 * the shared `lib/sparkline.ts` + `lib/gauge.ts` primitives. Callers own the
 * surrounding layout chrome (sidebar `CollapsiblePanel`, dashboard header) and
 * the `!metrics` empty state — this component always receives a snapshot.
 *
 * Each metric LABEL carries a tier-1 `Tip` naming it in plain words
 * (260723-fm08) — hover-only on the non-focusable span, `placement="right"`
 * (the sidebar register convention; flip() handles the dashboard edge).
 * Because the component is shared, both render surfaces (sidebar HOST panel,
 * Host overview dashboard) gain the tips with no per-surface gating. No
 * TipGroup here: the sidebar instance joins the sidebar-root warm cluster;
 * the dashboard instance runs standalone (a nested group would split the
 * sidebar's cluster). The inline `up` sub-label on the dsk row is not a row
 * prefix and gets no tip.
 */
export function HostMetrics({ metrics, compact = false }: { metrics: MetricsSnapshot; compact?: boolean }) {
  const iconClass = compact ? ICON_CLASS_COMPACT : ICON_CLASS;
  const textClass = compact ? "text-[10.5px] leading-[14px]" : "text-xs";
  return (
    <div className={`flex flex-col gap-0 ${textClass} font-mono`}>
      {/* CPU sparkline — label+pct fixed, sparkline clips oldest (left) data on narrow panels */}
      <div className="flex items-baseline gap-[1ch]">
        <Tip label="CPU usage" placement="right">
          <span className="text-text-secondary shrink-0">cpu</span>
        </Tip>
        <span className={`${iconClass} shrink-0`} aria-hidden="true">{"\uF2DB"}</span>
        <div className="text-accent flex-1 min-w-0 overflow-hidden" dir="rtl">
          <span className="whitespace-nowrap" dir="ltr">{sparkline(metrics.cpu.samples)}</span>
        </div>
        <span className="text-text-primary shrink-0">{Math.round(metrics.cpu.current)}%</span>
      </div>

      {/* Memory gauge */}
      <MemoryLine used={metrics.memory.used} total={metrics.memory.total} iconClass={iconClass} />

      {/* Disk + Uptime */}
      <div className="text-text-secondary truncate">
        <Tip label="Disk usage" placement="right">
          <span>dsk </span>
        </Tip>
        <span className={iconClass} aria-hidden="true">{"\uF0A0"}</span>
        {" "}
        <span>{formatDisk(metrics.disk.used, metrics.disk.total)}</span>
        <span> &middot; up </span>
        <span>{formatUptime(metrics.uptime)}</span>
      </div>

      {/* Load averages */}
      <LoadLine
        avg1={metrics.load.avg1}
        avg5={metrics.load.avg5}
        avg15={metrics.load.avg15}
        cpus={metrics.load.cpus}
        iconClass={iconClass}
      />
    </div>
  );
}

function MemoryLine({ used, total, iconClass }: { used: number; total: number; iconClass: string }) {
  const percent = total > 0 ? (used / total) * 100 : 0;
  const ratio = total > 0 ? used / total : 0;
  const color = gaugeColor(percent);
  const gaugeRef = useRef<HTMLDivElement>(null);
  const [charCount, setCharCount] = useState(10);

  useEffect(() => {
    const el = gaugeRef.current;
    if (!el) return;
    const measure = () => {
      // Measure how many monospace characters fit in the container
      const fontSize = parseFloat(getComputedStyle(el).fontSize);
      const chWidth = fontSize * 0.6; // standard monospace char-width ratio
      if (chWidth > 0) setCharCount(Math.max(4, Math.floor(el.clientWidth / chWidth)));
    };
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  return (
    <div className="flex items-baseline gap-[1ch]">
      <Tip label="Memory usage" placement="right">
        <span className="text-text-secondary shrink-0">mem</span>
      </Tip>
      <span className={`${iconClass} shrink-0`} aria-hidden="true">{"\u{F035B}"}</span>
      <div ref={gaugeRef} className="flex-1 min-w-0 overflow-hidden whitespace-nowrap">
        <span className={color}>{gaugeBar(ratio, charCount)}</span>
      </div>
      <span className="text-text-primary shrink-0">{formatMemory(used, total)}</span>
    </div>
  );
}

/** Normalize one load average to a percentage of the CPU count (the HOST
 *  panel's LoadLine rule) — shared with the status bar's compact `ld`
 *  segment (260814-ldbs) so the two surfaces can never drift. */
export function normalizeLoadPercent(avg: number, cpus: number): number {
  return cpus > 0 ? Math.round((avg / cpus) * 100) : 0;
}

function LoadLine({
  avg1,
  avg5,
  avg15,
  cpus,
  iconClass,
}: {
  avg1: number;
  avg5: number;
  avg15: number;
  cpus: number;
  iconClass: string;
}) {
  const normalize = (v: number) => normalizeLoadPercent(v, cpus);
  const p1 = normalize(avg1);
  const p5 = normalize(avg5);
  const p15 = normalize(avg15);
  const redClass = "text-red-500";

  return (
    <div className="truncate">
      <Tip label="Load average" placement="right">
        <span className="text-text-secondary">ld&nbsp; </span>
      </Tip>
      <span className={iconClass} aria-hidden="true">{"\uF0E4"}</span>
      {" "}
      <span className={p1 > 90 ? redClass : "text-text-primary"}>{p1}%</span>
      <span className="text-text-secondary"> </span>
      <span className={p5 > 90 ? redClass : "text-text-primary"}>{p5}%</span>
      <span className="text-text-secondary"> </span>
      <span className={p15 > 90 ? redClass : "text-text-primary"}>{p15}%</span>
    </div>
  );
}
