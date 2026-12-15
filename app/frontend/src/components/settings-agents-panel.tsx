import { useCallback, useEffect, useRef, useState } from "react";
import {
  getFabConfig,
  getGigPresets,
  postFabConfig,
  setGigMachineDefault,
  type FabConfigDocument,
  type FabField,
  type GigPresetsDocument,
  type GigPresetWrite,
  type ServerInfo,
} from "@/api/client";
import { SETTINGS_PLACES, AGENT_PRESET_SELECT_ID, type SettingsAddress } from "@/lib/settings-address";
import type { OpenSettings } from "@/contexts/settings-dialog-context";
import { abbreviateHomePath } from "@/lib/format";
import { invalidateMachineAgentPresets } from "@/lib/agent-presets";
import { controlClass } from "@/components/control";
import { SETTINGS_TOGGLE_BASE } from "@/components/settings-controls";
import { INPUT_FOCUS } from "@/components/controls";
import { BoolToggle } from "@/components/settings-all-panel";
import { PresetsSection, type RunOp } from "@/components/settings-agent-presets";
import {
  ProvenanceChip,
  ResetLink,
  SettingsSection,
  GIG_CONFIG_PATH,
  errorMessage,
  roleSelectBase,
  stringValue,
  useRowWrite,
  type FabDocument,
  type GigDocument,
  type Patch,
  type Write,
} from "@/components/settings-agents-shared";
import {
  PreferenceRow,
  TextSettingError,
  useTextSettingDraft,
} from "@/components/text-setting-core";
import type { ProjectSession } from "@/types";

/**
 * The Agents tab. Both host configuration documents are read and
 * written exclusively through the daemon's wrapper of its CLI and never cached:
 * agent presets (Use a preset, Presets) over gig's machine-wide files via
 * `/api/gig/*`, and Dispatch over fab-kit's machine config via
 * `/api/fab-config`. Each document is fetched on every mount (opening the
 * dialog on Agents, or switching to the tab) and replaced by whatever each POST
 * returns, so an external edit (the user's shell, `gig preset set`, `fab
 * config upgrade`) always wins. A missing gig replaces the two preset sections
 * with its install line; a missing fab replaces Dispatch's rows with its own.
 */

const KEY_MODE = "dispatch.mode";
const KEY_COLUMN_WIDTH = "dispatch.column_width";
const KEY_MIN_COLS = "dispatch.min_cols";
const KEY_MIN_ROWS = "dispatch.min_rows";
const KEY_REAP_DONE = "dispatch.reap_done";
const DISPATCH_MODES = ["pane", "native", "headless"];
const PRESET_UNSET_LABEL = "None — gig's built-in default";

const GIG_NOT_INSTALLED_MESSAGE =
  "gig isn't installed on this host. Install it with `shll install gig` to manage agent presets here.";
const FAB_NOT_INSTALLED_MESSAGE =
  "fab isn't installed on this host. Install fab-kit to manage dispatch settings here.";

function hasSystemOverride(field: FabField | undefined): boolean {
  return field !== undefined && (field.origin === "system" || field.systemValue !== undefined);
}

function ModifiedDot({ modified }: { modified: boolean }) {
  return (
    <span
      data-testid="modified-dot"
      aria-hidden={!modified}
      title={modified ? "set in the system config" : undefined}
      className={`w-1.5 h-1.5 rounded-full flex-none ${modified ? "bg-accent" : "bg-transparent"}`}
    />
  );
}

/** Amber inline warning for an env-shadowed key: the saved system value is
 *  written but does not take effect until the variable is unset. */
function EnvShadowWarning({ detail, systemValue }: { detail?: string; systemValue?: FabField["systemValue"] }) {
  const variable = detail ? `$${detail}` : "An environment variable";
  return (
    <p data-testid="env-shadow-warning" className="text-[10px] text-signal-yellow mt-1.5 leading-relaxed">
      ⚠ {variable} sets this for the daemon
      {systemValue !== undefined && systemValue !== null ? `, so the system value (${String(systemValue)}) is shadowed` : ""}.
      Changes here are saved but don&apos;t take effect until that variable is unset.
    </p>
  );
}

/** Latched segmented chips — one pressed at a time, committing on click. */
function ChipGroup({
  label,
  options,
  value,
  disabled,
  onPick,
}: {
  label: string;
  options: string[];
  value: string;
  disabled: boolean;
  onPick: (value: string) => void;
}) {
  return (
    <div className="flex flex-wrap gap-1.5" role="group" aria-label={label}>
      {options.map((o) => (
        <button
          key={o}
          type="button"
          aria-pressed={value === o}
          disabled={disabled}
          onClick={() => onPick(o)}
          className={controlClass({
            variant: "toggle",
            base: SETTINGS_TOGGLE_BASE,
            pressed: value === o,
            disabled,
          })}
        >
          {o}
        </button>
      ))}
    </div>
  );
}

/** Everything a scalar-key row shares: label, control slot, provenance chip,
 *  modified dot, reset link (only with a system override), env warning, and
 *  the inline write error. */
function FabRow({
  fieldKey,
  label,
  sublabel,
  field,
  busy,
  error,
  onReset,
  children,
}: {
  fieldKey: string;
  label: string;
  sublabel: string;
  field: FabField | undefined;
  busy: boolean;
  error: string;
  onReset: () => void;
  children: React.ReactNode;
}) {
  const modified = hasSystemOverride(field);
  return (
    <div data-testid={`fab-row-${fieldKey}`}>
      <PreferenceRow label={label} sublabel={sublabel} meta={fieldKey}>
        <div className="flex flex-wrap items-center gap-2">
          {children}
          {field && <ProvenanceChip origin={field.origin} detail={field.originDetail} />}
          <ModifiedDot modified={modified} />
          {modified && <ResetLink label={`Reset ${fieldKey}`} onReset={onReset} busy={busy} />}
        </div>
        {field?.origin === "env" && (
          <EnvShadowWarning detail={field.originDetail} systemValue={field.systemValue} />
        )}
        <TextSettingError error={error} />
      </PreferenceRow>
    </div>
  );
}

function ChipRow({
  fieldKey,
  label,
  sublabel,
  options,
  field,
  write,
}: {
  fieldKey: string;
  label: string;
  sublabel: string;
  options: string[];
  field: FabField | undefined;
  write: Write;
}) {
  const { error, busy, run } = useRowWrite(write);
  return (
    <FabRow
      fieldKey={fieldKey}
      label={label}
      sublabel={sublabel}
      field={field}
      busy={busy}
      error={error}
      onReset={() => void run({ [fieldKey]: null })}
    >
      <ChipGroup
        label={label}
        options={options}
        value={stringValue(field)}
        disabled={busy}
        onPick={(v) => void run({ [fieldKey]: v })}
      />
    </FabRow>
  );
}

/** A whole-number input on the shared draft core: Enter/blur commit, Escape
 *  reverts, a server rejection renders inline and keeps the typed value. */
function NumberInput({
  id,
  label,
  value,
  commit,
}: {
  id: string;
  label: string;
  value: number | null;
  commit: (n: number) => Promise<void>;
}) {
  const { draft, error, handleCommit, onChange, onKeyDown } = useTextSettingDraft(
    value === null ? "" : String(value),
    async (trimmed) => {
      if (!/^\d+$/.test(trimmed)) throw new Error("Enter a whole number");
      await commit(Number(trimmed));
    },
  );
  return (
    <span className="inline-flex flex-col">
      <input
        id={id}
        type="text"
        inputMode="numeric"
        aria-label={label}
        value={draft}
        onChange={onChange}
        onBlur={handleCommit}
        onKeyDown={onKeyDown}
        className={`w-16 bg-transparent text-text-primary p-1.5 border border-border rounded text-xs ${INPUT_FOCUS}`}
      />
      <TextSettingError error={error} />
    </span>
  );
}

function numberValue(field: FabField | undefined): number | null {
  return typeof field?.value === "number" ? field.value : null;
}

function ColumnWidthRow({ field, write }: { field: FabField | undefined; write: Write }) {
  const { busy, error, run } = useRowWrite(write);
  return (
    <FabRow
      fieldKey={KEY_COLUMN_WIDTH}
      label="Worker column width"
      sublabel="Pane-worker column, % of window"
      field={field}
      busy={busy}
      error={error}
      onReset={() => void run({ [KEY_COLUMN_WIDTH]: null })}
    >
      <span className="inline-flex items-start gap-1.5 text-xs text-text-secondary">
        <NumberInput
          id="fab-column-width"
          label="Worker column width percent"
          value={numberValue(field)}
          commit={(n) => write({ [KEY_COLUMN_WIDTH]: n })}
        />
        <span className="pt-1.5">%</span>
      </span>
    </FabRow>
  );
}

function SplitFloorRow({
  colsField,
  rowsField,
  write,
}: {
  colsField: FabField | undefined;
  rowsField: FabField | undefined;
  write: Write;
}) {
  const { busy, error, run } = useRowWrite(write);
  const modified = hasSystemOverride(colsField) || hasSystemOverride(rowsField);
  const envField = [colsField, rowsField].find((f) => f?.origin === "env");
  return (
    <div data-testid="fab-row-dispatch.split-floor">
      <PreferenceRow
        label="Split floor"
        sublabel="Below this, the worker opens in its own window"
        meta={`${KEY_MIN_COLS} / ${KEY_MIN_ROWS}`}
      >
        <div className="flex flex-wrap items-start gap-2 text-xs text-text-secondary">
          <NumberInput
            id="fab-min-cols"
            label="Split floor columns"
            value={numberValue(colsField)}
            commit={(n) => write({ [KEY_MIN_COLS]: n })}
          />
          <span className="pt-1.5">cols</span>
          {colsField && <span className="pt-1"><ProvenanceChip origin={colsField.origin} detail={colsField.originDetail} /></span>}
          <span className="pt-1.5">×</span>
          <NumberInput
            id="fab-min-rows"
            label="Split floor rows"
            value={numberValue(rowsField)}
            commit={(n) => write({ [KEY_MIN_ROWS]: n })}
          />
          <span className="pt-1.5">rows</span>
          {rowsField && <span className="pt-1"><ProvenanceChip origin={rowsField.origin} detail={rowsField.originDetail} /></span>}
          <span className="pt-1.5">
            <ModifiedDot modified={modified} />
          </span>
          {modified && (
            <span className="pt-0.5">
              <ResetLink
                label="Reset split floor"
                busy={busy}
                onReset={() => void run({ [KEY_MIN_COLS]: null, [KEY_MIN_ROWS]: null })}
              />
            </span>
          )}
        </div>
        {envField && <EnvShadowWarning detail={envField.originDetail} />}
        <TextSettingError error={error} />
      </PreferenceRow>
    </div>
  );
}

function ReapDoneRow({ field, write }: { field: FabField | undefined; write: Write }) {
  const { busy, error, run } = useRowWrite(write);
  return (
    <FabRow
      fieldKey={KEY_REAP_DONE}
      label="Reap finished panes"
      sublabel="Close a worker's pane when its stage is done"
      field={field}
      busy={busy}
      error={error}
      onReset={() => void run({ [KEY_REAP_DONE]: null })}
    >
      <BoolToggle
        label="Reap finished panes"
        on={field?.value === true}
        commit={(on) => write({ [KEY_REAP_DONE]: on })}
      />
    </FabRow>
  );
}

/** The machine default dropdown. None clears gig's default; a name gig no
 *  longer lists stays visible so it remains clearable. */
function MachineDefaultRow({ doc, run, error, busy }: { doc: GigDocument; run: (name: string | null) => void; error: string; busy: boolean }) {
  const current = doc.machine_default;
  const listed = doc.presets.some((p) => p.name === current);
  const builtin = doc.presets.find((p) => p.builtin)?.name;
  return (
    <PreferenceRow
      label="Machine default"
      meta="preset"
      sublabel="used when a workspace, group or tab does not pick its own"
    >
      <select
        id={AGENT_PRESET_SELECT_ID}
        data-testid="agent-preset-select"
        aria-label="Agent preset"
        value={current}
        disabled={busy}
        onChange={(e) => run(e.target.value === "" ? null : e.target.value)}
        className={`${roleSelectBase} w-full max-w-[32rem] ${current === "" ? "text-text-secondary" : ""}`}
      >
        <option value="">{builtin ? `${PRESET_UNSET_LABEL} (${builtin})` : PRESET_UNSET_LABEL}</option>
        {current !== "" && !listed && <option value={current}>{current} (unknown)</option>}
        {doc.presets.map((p) => (
          <option key={p.name} value={p.name}>
            {p.description ? `${p.name} — ${p.description}` : p.name}
          </option>
        ))}
      </select>
      <TextSettingError error={error} />
    </PreferenceRow>
  );
}

type Context = {
  servers: readonly ServerInfo[];
  sessionsByServer: ReadonlyMap<string, readonly ProjectSession[]>;
};

function UsePresetSection({ doc, runOp }: { doc: GigDocument; runOp: RunOp }) {
  const { error, busy, run } = useRowWrite(async (name: string | null) => { await runOp(() => setGigMachineDefault(name)); });
  return (
    <SettingsSection
      title="Use a preset"
      storagePath={GIG_CONFIG_PATH}
      job="Pick which preset this machine uses. Nothing here changes what a preset contains."
      testId="use-preset-section"
      anchor={SETTINGS_PLACES.agentDefault}
    >
      <MachineDefaultRow doc={doc} run={(name) => void run(name)} error={error} busy={busy} />
      <p className="text-[10px] text-text-secondary leading-relaxed">
        Workspaces, groups and tabs pick theirs from their sidebar card. A single new tab can pick one in the spawn dialog.
      </p>
    </SettingsSection>
  );
}

function DispatchSection({ state, write }: { state: FabState; write: Write }) {
  const body = (() => {
    if (state.status === "error") {
      return (
        <p role="alert" className="text-xs text-signal-red">
          {state.message}
        </p>
      );
    }
    if (state.status === "ready" && !state.doc.installed) {
      return (
        <p data-testid="fab-not-installed" className="text-xs text-text-secondary py-1">
          {FAB_NOT_INSTALLED_MESSAGE}
        </p>
      );
    }
    if (state.status === "ready" && state.doc.installed) return <DispatchRows doc={state.doc} write={write} />;
    return null;
  })();
  const systemPath = state.status === "ready" && state.doc.installed ? state.doc.systemPath : undefined;
  return (
    <SettingsSection title="Dispatch" job="How worker stages are launched." testId="dispatch-section"
      storagePath={systemPath && abbreviateHomePath(systemPath)} anchor={SETTINGS_PLACES.agentDispatch}>
      {body}
    </SettingsSection>
  );
}

function DispatchRows({ doc, write }: { doc: FabDocument; write: Write }) {
  const f = doc.fields;
  return (
    <div className="divide-y divide-border/40">
      <ChipRow
        fieldKey={KEY_MODE}
        label="Dispatch mode"
        sublabel="Preference ceiling: pane → native → headless"
        options={DISPATCH_MODES}
        field={f[KEY_MODE]}
        write={write}
      />
      <ColumnWidthRow field={f[KEY_COLUMN_WIDTH]} write={write} />
      <SplitFloorRow colsField={f[KEY_MIN_COLS]} rowsField={f[KEY_MIN_ROWS]} write={write} />
      <ReapDoneRow field={f[KEY_REAP_DONE]} write={write} />
    </div>
  );
}

/** One document's load state: it arrives, fails to arrive, or is still on its way. */
type LoadState<T> = { status: "loading" } | { status: "error"; message: string } | { status: "ready"; doc: T };
type GigState = LoadState<GigPresetsDocument>;
type FabState = LoadState<FabConfigDocument>;

function warningsOf(doc: { installed: boolean; warnings?: string[] }): string[] {
  return doc.installed ? (doc.warnings ?? []) : [];
}

const NO_SERVERS: readonly ServerInfo[] = [];
const NO_SESSIONS: ReadonlyMap<string, readonly ProjectSession[]> = new Map();

/** `servers` and `sessionsByServer` are the streamed state the usage notes
 *  read; without them (a bare mount) no preset shows as used by a group,
 *  workspace or tab. */
export function SettingsAgentsPanel({
  servers = NO_SERVERS,
  sessionsByServer = NO_SESSIONS,
  address,
  onOpenAddress,
}: {
  servers?: readonly ServerInfo[];
  sessionsByServer?: ReadonlyMap<string, readonly ProjectSession[]>;
  address: SettingsAddress;
  onOpenAddress: OpenSettings;
}) {
  const [gig, setGig] = useState<GigState>({ status: "loading" });
  const [fab, setFab] = useState<FabState>({ status: "loading" });
  const [gigWarnings, setGigWarnings] = useState<string[]>([]);
  const [fabWarnings, setFabWarnings] = useState<string[]>([]);

  // A fresh list invalidates the preset cache shared by the card choosers and palette.
  const showGig = useCallback((doc: GigPresetsDocument) => {
    invalidateMachineAgentPresets();
    setGig({ status: "ready", doc });
    setGigWarnings(warningsOf(doc));
  }, []);
  const showFab = useCallback((doc: FabConfigDocument) => {
    setFab({ status: "ready", doc });
    setFabWarnings(warningsOf(doc));
  }, []);

  // Fetched on every mount — the panel only mounts while the tab is visible,
  // so each visit re-reads gig and fab.
  useEffect(() => {
    let cancelled = false;
    getGigPresets()
      .then((doc) => {
        if (!cancelled) showGig(doc);
      })
      .catch((err: unknown) => {
        if (!cancelled) setGig({ status: "error", message: errorMessage(err) });
      });
    getFabConfig()
      .then((doc) => {
        if (!cancelled) showFab(doc);
      })
      .catch((err: unknown) => {
        if (!cancelled) setFab({ status: "error", message: errorMessage(err) });
      });
    return () => {
      cancelled = true;
    };
  }, [showGig, showFab]);

  // Rename and delete can fail after changing gig, so recover the list before
  // surfacing an error to the caller.
  const applyGig = useCallback(
    async (op: () => Promise<GigPresetWrite>) => {
      setGigWarnings([]);
      let next: GigPresetWrite;
      try {
        next = await op();
      } catch (err) {
        await getGigPresets()
          .then(showGig)
          .catch(() => {});
        throw err;
      }
      invalidateMachineAgentPresets();
      setGig((current) => {
        if (current.status !== "ready" || !current.doc.installed) return current;
        const { presets, machine_default, warnings } = next;
        return { status: "ready", doc: { ...current.doc, presets, machine_default, warnings } };
      });
      setGigWarnings(next.warnings ?? []);
      return next;
    },
    [showGig],
  );
  const applyFab = useCallback(
    async (op: () => Promise<FabConfigDocument>) => {
      setFabWarnings([]);
      let next: FabConfigDocument;
      try {
        next = await op();
      } catch (err) {
        await getFabConfig()
          .then(showFab)
          .catch(() => {});
        throw err;
      }
      showFab(next);
    },
    [showFab],
  );

  // Applying replies in write order keeps an older list from replacing a newer one.
  const gigQueue = useRef<Promise<void>>(Promise.resolve());
  const runGigOp = useCallback<RunOp>(
    (op) => {
      const run = gigQueue.current.then(() => applyGig(op));
      gigQueue.current = run.then(() => {}, () => {});
      return run;
    },
    [applyGig],
  );
  const fabQueue = useRef<Promise<void>>(Promise.resolve());
  const write = useCallback<Write>(
    (patch: Patch) => {
      const run = fabQueue.current.then(() => applyFab(() => postFabConfig(patch)));
      fabQueue.current = run.catch(() => {});
      return run;
    },
    [applyFab],
  );

  if (gig.status === "loading" || fab.status === "loading") {
    return <p className="text-xs text-text-secondary">Loading…</p>;
  }
  return (
    <>
      <div className="flex flex-col gap-3">
        <GigSections gig={gig} runOp={runGigOp} warnings={gigWarnings} context={{ servers, sessionsByServer }} address={address} onOpenAddress={onOpenAddress} />
        <DispatchSection state={fab} write={write} />
      </div>
      {fabWarnings.length > 0 && (
        <div data-testid="fab-warnings" role="status" className="mt-3 text-[10px] text-signal-yellow space-y-0.5">
          {fabWarnings.map((w) => (
            <p key={w}>{w}</p>
          ))}
        </div>
      )}
    </>
  );
}

function GigSections({
  gig,
  runOp,
  warnings,
  context,
  address,
  onOpenAddress,
}: {
  gig: Exclude<GigState, { status: "loading" }>;
  runOp: RunOp;
  warnings: string[];
  context: Context;
  address: SettingsAddress;
  onOpenAddress: OpenSettings;
}) {
  if (gig.status === "error" || !gig.doc.installed) {
    return (
      <SettingsSection title="Presets" job="Manage this host's agent presets." storagePath={GIG_CONFIG_PATH}
        testId="presets-section">
        {gig.status === "error" ? (
          <p role="alert" className="text-xs text-signal-red">{gig.message}</p>
        ) : (
          <p data-testid="gig-not-installed" className="text-xs text-text-secondary">{GIG_NOT_INSTALLED_MESSAGE}</p>
        )}
      </SettingsSection>
    );
  }
  return (
    <>
      <UsePresetSection doc={gig.doc} runOp={runOp} />
      <PresetsSection doc={gig.doc} runOp={runOp} {...context} address={address} onOpenAddress={onOpenAddress} />
      {warnings.length > 0 && (
        <div data-testid="gig-warnings" role="status" className="text-[10px] text-signal-yellow space-y-0.5">
          {warnings.map((w) => (
            <p key={w}>{w}</p>
          ))}
        </div>
      )}
    </>
  );
}
