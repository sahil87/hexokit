import { useEffect, useMemo, useState } from "react";
import {
  showGigPreset,
  type GigCli,
  type GigModel,
  type GigPresetBody,
  type GigPresetDefinition,
  type GigPresetRow,
  type GigRole,
} from "@/api/client";
import { RoleTable } from "@/components/settings-agent-roles";
import {
  dangerButtonClass,
  errorMessage,
  roleSelectBase,
  smallButtonClass,
  useRowWrite,
} from "@/components/settings-agents-shared";
import { TextSettingError, textSettingInputClass, useTextSettingDraft } from "@/components/text-setting-core";
import {
  isReadOnlyPreset,
  presetBody,
  roleRows,
  withDescription,
  withExtends,
} from "@/lib/agent-presets-editor";

/** The editor pane of the Presets section: one preset's description, parent and
 *  role table. Every change is one whole-preset write — the definition gig
 *  just reported, with that one field changed; unset fields show what applies,
 *  dimmed with ↳. A shipped (or repo) preset renders every control disabled. */

const SHIPPED_NOTE = "Shipped presets are read-only. Duplicate this one to change it.";
const REPO_NOTE = "Repo presets are read-only. Duplicate this one to change it.";
const EDITABLE_NOTE = "↳ means the field is not set and the value shown is what applies. Each change is saved as you make it.";
const APPLIES_NOTE = "A change applies to the next stage dispatched in every tab launched with this preset.";
const EXTENDS_NONE_LABEL = "(none)";
const SOURCE_SHIPPED = "shipped";

function tagFor(preset: GigPresetRow): string {
  if (!isReadOnlyPreset(preset)) return "yours";
  return preset.source === SOURCE_SHIPPED ? "shipped · read-only" : `${preset.source} · read-only`;
}

/** The definition gig reports for the preset on screen, re-read whenever the
 *  panel's list document changes (an edit anywhere can move what applies).
 *  `ready` is false from a change until the re-read lands, so no write is
 *  built from a definition older than the list. */
function useDefinition(name: string, version: unknown): { definition: GigPresetDefinition | undefined; ready: boolean; error: string } {
  const [state, setState] = useState<{ name: string; version: unknown; definition?: GigPresetDefinition; error: string } | null>(null);
  useEffect(() => {
    let cancelled = false;
    showGigPreset(name)
      .then((definition) => {
        if (!cancelled) setState({ name, version, definition, error: "" });
      })
      .catch((err: unknown) => {
        if (!cancelled) setState({ name, version, error: errorMessage(err) });
      });
    return () => {
      cancelled = true;
    };
  }, [name, version]);
  const current = state !== null && state.name === name ? state : null;
  return {
    definition: current?.definition,
    ready: current !== null && current.version === version && current.definition !== undefined,
    error: current?.error ?? "",
  };
}

function PaneRow({ label, sublabel, children }: { label: string; sublabel: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-wrap items-start gap-x-4 gap-y-1 py-1.5">
      <div className="basis-[150px] shrink-0 min-[480px]:pt-1">
        <p className="text-xs text-text-primary">{label}</p>
        <p className="text-[10px] text-text-secondary mt-0.5 leading-relaxed">{sublabel}</p>
      </div>
      <div className="flex-1 basis-[200px] min-w-0">{children}</div>
    </div>
  );
}

function DescriptionRow({
  value,
  disabled,
  commit,
}: {
  value: string;
  disabled: boolean;
  commit: (text: string) => Promise<void>;
}) {
  const { draft, error, handleCommit, onChange, onKeyDown } = useTextSettingDraft(value, commit);
  return (
    <PaneRow label="Description" sublabel="shown wherever a preset is picked">
      <input
        type="text"
        aria-label="Description"
        value={draft}
        disabled={disabled}
        onChange={onChange}
        onBlur={handleCommit}
        onKeyDown={onKeyDown}
        className={`${textSettingInputClass} max-w-none p-1.5 text-xs`}
      />
      <TextSettingError error={error} />
    </PaneRow>
  );
}

function ExtendsRow({
  name,
  value,
  presets,
  disabled,
  commit,
}: {
  name: string;
  value: string;
  presets: readonly GigPresetRow[];
  disabled: boolean;
  commit: (parent: string) => Promise<void>;
}) {
  const { error, busy, run } = useRowWrite(commit);
  const others = presets.map((p) => p.name).filter((n) => n !== name);
  return (
    <PaneRow label="Extends" sublabel="a preset whose roles this one builds on">
      <select
        aria-label="Extends"
        value={value}
        disabled={disabled || busy}
        onChange={(e) => void run(e.target.value)}
        className={`${roleSelectBase} max-w-[16rem] ${value === "" ? "text-text-secondary" : ""}`}
      >
        <option value="">{EXTENDS_NONE_LABEL}</option>
        {value !== "" && !others.includes(value) && <option value={value}>{value} (unknown)</option>}
        {others.map((n) => (
          <option key={n} value={n}>
            {n}
          </option>
        ))}
      </select>
      <TextSettingError error={error} />
    </PaneRow>
  );
}

export function PresetEditor({
  preset,
  presets,
  roles,
  clis,
  modelsByCli,
  version,
  usedBy,
  write,
  onRename,
  onDuplicate,
  onDelete,
  confirm,
}: {
  preset: GigPresetRow;
  /** Every listed preset — the Extends select's options. */
  presets: readonly GigPresetRow[];
  roles: readonly GigRole[];
  clis: readonly GigCli[];
  modelsByCli: ReadonlyMap<string, readonly GigModel[]>;
  /** Changes whenever the panel's list document is replaced. */
  version: unknown;
  /** Where the preset is used, in words ("the machine default", "group hexokit"). */
  usedBy: string[];
  write: (name: string, body: GigPresetBody) => Promise<void>;
  onRename: () => void;
  onDuplicate: () => void;
  onDelete: () => void;
  /** The delete confirm, shown at the top of the pane while open. */
  confirm?: React.ReactNode;
}) {
  const readOnly = isReadOnlyPreset(preset);
  const { definition, ready, error: showError } = useDefinition(preset.name, version);
  const [writing, setWriting] = useState(false);
  const locked = readOnly || !ready || writing;
  const body = useMemo(() => (definition ? presetBody(definition) : {}), [definition]);
  // One write at a time: a second edit built from the definition before the
  // first one's re-read would send the first back.
  const guardedWrite = async (next: GigPresetBody) => {
    setWriting(true);
    try {
      await write(preset.name, next);
    } finally {
      setWriting(false);
    }
  };
  const note = readOnly ? (preset.source === SOURCE_SHIPPED ? SHIPPED_NOTE : REPO_NOTE) : EDITABLE_NOTE;
  return (
    <div data-testid="preset-editor" className="border border-border rounded min-w-0">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 px-2.5 py-2 bg-bg-card border-b border-border">
        <span className="text-xs text-text-primary">
          Editing <b>{preset.name}</b>
        </span>
        <span className="px-1 py-px border border-border rounded text-[9px] uppercase tracking-wide text-text-secondary">{tagFor(preset)}</span>
        <span className="ml-auto flex flex-wrap gap-1.5">
          <button type="button" disabled={readOnly} onClick={onRename} className={smallButtonClass}>
            Rename
          </button>
          <button type="button" onClick={onDuplicate} className={smallButtonClass}>
            Duplicate
          </button>
          <button type="button" disabled={readOnly} onClick={onDelete} className={dangerButtonClass}>
            Delete
          </button>
        </span>
      </div>
      <div className="px-2.5 py-2 flex flex-col gap-1">
        {confirm}
        <TextSettingError error={showError} />
        <DescriptionRow
          value={definition?.description ?? preset.description ?? ""}
          disabled={locked}
          commit={(text) => guardedWrite(withDescription(body, text))}
        />
        <ExtendsRow
          name={preset.name}
          value={definition?.extends ?? preset.extends ?? ""}
          presets={presets}
          disabled={locked}
          commit={(parent) => guardedWrite(withExtends(body, parent))}
        />
        <RoleTable
          rows={roleRows(roles, definition)}
          clis={clis}
          modelsByCli={modelsByCli}
          body={body}
          write={guardedWrite}
          disabled={locked}
          title="Roles"
          hint="CLI, model and effort per role. Leave a field unset to use what applies."
        />
        <p data-testid="preset-editor-note" className="text-[10px] text-text-secondary leading-relaxed">
          {note}
        </p>
        <p data-testid="preset-usage-note" className="text-[10px] text-text-secondary leading-relaxed">
          {usedBy.length > 0 ? `Used by ${usedBy.join(", ")}.` : "Not used anywhere yet."} {APPLIES_NOTE}
        </p>
      </div>
    </div>
  );
}
