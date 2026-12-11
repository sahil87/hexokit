import { settingsAnchorPath, type SettingsAddress } from "@/lib/settings-address";
import { useCallback, useState } from "react";
import type { FabConfigDocument, FabOrigin, GigPresetsDocument } from "@/api/client";
import { ScopeRow } from "@/components/settings-scope-mark";
import { INPUT_FOCUS } from "@/components/controls";

/** Pieces the Agents tab's modules share: the fab and gig document types, the
 *  row-scoped write state, and the provenance chip. */

export type FabDocument = Extract<FabConfigDocument, { installed: true }>;
export type GigDocument = Extract<GigPresetsDocument, { installed: true }>;
export type Patch = Record<string, string | number | boolean | null>;
export type Write = (patch: Patch) => Promise<void>;

export const GIG_CONFIG_PATH = "~/.config/gig/";

export const roleSelectBase = `bg-transparent text-text-primary py-1 pl-2 pr-6 border border-border rounded text-xs ${INPUT_FOCUS}`;

export function errorMessage(err: unknown): string {
  return err instanceof Error && err.message ? err.message : "Failed to save";
}

export function stringValue(field: { value: unknown } | undefined): string {
  return typeof field?.value === "string" ? field.value : "";
}

/** Provenance chip: which tier the effective value comes from. `env` renders
 *  amber (it shadows the saved value); `project` is read-only informational. */
export function ProvenanceChip({ origin, detail }: { origin: FabOrigin | ""; detail?: string }) {
  if (origin === "") return null;
  const tone = origin === "env" ? "text-signal-yellow border-signal-yellow" : "text-text-secondary border-border";
  return (
    <span
      data-testid="provenance-chip"
      title={detail || undefined}
      className={`px-1 py-px border rounded text-[9px] uppercase tracking-wide ${tone}`}
    >
      {origin}
    </span>
  );
}

export function ResetLink({ label, onReset, busy }: { label: string; onReset: () => void; busy: boolean }) {
  return (
    <button
      type="button"
      aria-label={label}
      disabled={busy}
      onClick={onReset}
      className="text-[10px] text-accent hover:underline disabled:opacity-40"
    >
      reset
    </button>
  );
}

/** Row-scoped write state: a failed write shows the backend's message on THAT
 *  row; the panel then re-reads rather than trusting the values it showed before. */
export function useRowWrite<T = Patch>(write: (arg: T) => Promise<void>) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const run = useCallback(
    async (arg: T) => {
      setBusy(true);
      setError("");
      try {
        await write(arg);
      } catch (err) {
        setError(errorMessage(err));
      } finally {
        setBusy(false);
      }
    },
    [write],
  );
  return { error, busy, run };
}

/** A boxed section with a header bar stating its job. `action` sits in the
 *  header (the Presets section's "+ New preset"). */
export function SettingsSection({
  title,
  job,
  storagePath,
  testId,
  action,
  sectionRef,
  anchor,
  children,
}: {
  title: string;
  job: string;
  storagePath?: string;
  testId: string;
  action?: React.ReactNode;
  sectionRef?: React.Ref<HTMLElement>;
  anchor?: SettingsAddress;
  children: React.ReactNode;
}) {
  return (
    <ScopeRow scope="host" className="settings-scope-box">
      <section ref={sectionRef} aria-label={title} data-testid={testId} data-settings-anchor={anchor && settingsAnchorPath(anchor)} className="border border-border rounded overflow-hidden">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-2.5 py-2 bg-bg-card border-b border-border">
          <h3 className="text-[11px] uppercase tracking-wider font-medium text-text-primary">{title}</h3>
          <p className="text-[11px] text-text-secondary flex-1 basis-[240px] min-w-0">{job}</p>
          {storagePath && <code className="text-[10px] text-text-secondary break-all">{storagePath}</code>}
          {action}
        </div>
        <div className="px-2.5 py-3 flex flex-col gap-2.5">{children}</div>
      </section>
    </ScopeRow>
  );
}

/** The small bordered button the preset controls share. */
export const smallButtonClass = `px-2 py-1 border border-border rounded text-xs text-text-primary hover:border-accent disabled:opacity-40 disabled:hover:border-border ${INPUT_FOCUS}`;
export const primaryButtonClass = `px-2 py-1 border border-accent rounded text-xs text-accent hover:bg-accent/10 disabled:opacity-40 ${INPUT_FOCUS}`;
export const dangerButtonClass = `px-2 py-1 border border-signal-red rounded text-xs text-signal-red hover:bg-signal-red/10 disabled:opacity-40 ${INPUT_FOCUS}`;
