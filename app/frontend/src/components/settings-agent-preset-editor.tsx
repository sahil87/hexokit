import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  ApiError,
  showGigPreset,
  type GigCli,
  type GigModel,
  type GigPresetBody,
  type GigPresetDefinition,
  type GigPresetRow,
  type GigPresetWrite,
  type GigRole,
} from "@/api/client";
import { RoleTable } from "@/components/settings-agent-roles";
import {
  dangerButtonClass,
  errorMessage,
  primaryButtonClass,
  roleSelectBase,
  smallButtonClass,
} from "@/components/settings-agents-shared";
import { TextSettingError, textSettingInputClass, useTextSettingDraft } from "@/components/text-setting-core";
import {
  editorField,
  isEditablePresetRow,
  isReadOnlyPreset,
  PRESET_FIELDS,
  presetBody,
  roleRows,
  unknownRoleRows,
  withDescription,
  withExtends,
} from "@/lib/agent-presets-editor";
import { presetKindWord } from "@/lib/agent-presets";
import { settingsAnchorPath, type SettingsAddress } from "@/lib/settings-address";

/** The editor pane of the Presets section: one preset's description, parent and
 *  role table. Every change is one whole-preset write — the definition gig
 *  just reported, with that one field changed; unset fields show what applies,
 *  dimmed with ↳. A built-in (or repo) preset renders every control disabled. */

const BUILT_IN_NOTE = "Built-in presets are read-only.";
const REPO_NOTE = "Repo presets are read-only.";
const READ_ONLY_NOTE = "This preset is read-only.";
const DUPLICATE_NOTE = "Duplicate this one to change it.";
const UNKNOWN_ROLE_DUPLICATE_NOTE = "gig refuses to duplicate this preset while it contains unknown roles.";
const INHERIT_NOTE = "↳ means the field is not set and the value shown is what applies.";
const SAVE_NOTE = "Each change is saved as you make it.";
const DUPLICATE_AS_CUSTOM_LABEL = "Duplicate as custom";
const APPLIES_NOTE = "A change applies to the next stage dispatched in every tab launched with this preset.";
const EXTENDS_NONE_LABEL = "(none)";
const SOURCE_BUILT_IN = "shipped";
const SOURCE_REPO = "repo";

type HeaderForm = {
  action: "rename" | "duplicate";
  render: (details: {
    sourceBadge: React.ReactNode;
    sourceDescription: string | undefined;
    restoreTriggerFocus: () => void;
  }) => React.ReactNode;
};

function useDefinition(name: string, initialDefinition: GigPresetDefinition | undefined) {
  const [needsRead] = useState(initialDefinition === undefined);
  const [definition, setDefinition] = useState(initialDefinition);
  const [error, setError] = useState("");
  const pending = useRef<Promise<GigPresetDefinition> | undefined>(undefined);
  useEffect(() => {
    if (!needsRead) return;
    let cancelled = false;
    // The editor is keyed by preset name, including across effect replay.
    pending.current ??= showGigPreset(name);
    pending.current
      .then((def) => {
        if (!cancelled) setDefinition(def);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(errorMessage(err));
      });
    return () => {
      cancelled = true;
    };
  }, [name, needsRead]);
  return { definition, setDefinition, error };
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
  error,
  commit,
}: {
  value: string;
  disabled: boolean;
  error: string;
  commit: (text: string) => Promise<void>;
}) {
  const { draft, handleCommit, onChange, onKeyDown } = useTextSettingDraft(value, commit, { followSavedValue: true });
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
  error,
  commit,
}: {
  name: string;
  value: string;
  presets: readonly GigPresetRow[];
  disabled: boolean;
  error: string;
  commit: (parent: string) => Promise<void>;
}) {
  const others = presets.map((p) => p.name).filter((n) => n !== name);
  return (
    <PaneRow label="Extends" sublabel="a preset whose roles this one builds on">
      <select
        aria-label="Extends"
        value={value}
        disabled={disabled}
        onChange={(e) => void commit(e.target.value).catch(() => {})}
        className={`${roleSelectBase} w-full max-w-[24rem] ${value === "" ? "text-text-secondary" : ""}`}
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
  anchor,
  presets,
  roles,
  clis,
  modelsByCli,
  initialDefinition,
  usedBy,
  write,
  headerWriting,
  onRename,
  onDuplicate,
  onDelete,
  headerForm,
  confirm,
}: {
  preset: GigPresetRow;
  anchor?: SettingsAddress;
  /** Every listed preset — the Extends select's options. */
  presets: readonly GigPresetRow[];
  roles: readonly GigRole[];
  clis: readonly GigCli[];
  modelsByCli: ReadonlyMap<string, readonly GigModel[]>;
  initialDefinition?: GigPresetDefinition;
  /** Where the preset is used, in words ("the machine default", "group hexokit"). */
  usedBy: string[];
  write: (name: string, body: GigPresetBody) => Promise<GigPresetWrite>;
  headerWriting: boolean;
  onRename: () => void;
  onDuplicate: () => void;
  onDelete: () => void;
  headerForm?: HeaderForm;
  /** The delete confirm, shown at the top of the pane while open. */
  confirm?: React.ReactNode;
}) {
  const { definition, setDefinition, error: showError } = useDefinition(preset.name, initialDefinition);
  const renameRef = useRef<HTMLButtonElement>(null);
  const duplicateRef = useRef<HTMLButtonElement>(null);
  const returnTo = useRef<HeaderForm["action"] | null>(null);
  const formOpen = headerForm !== undefined;
  const readOnly = definition ? isReadOnlyPreset(definition) : false;
  const [writing, setWriting] = useState(false);
  const writeInFlight = useRef(false);
  const [refusal, setRefusal] = useState<{ field: string; message: string }>();
  const errorAt = (field: string) => refusal?.field === field ? refusal.message : "";
  const locked = !definition || readOnly || writing || headerWriting;
  useLayoutEffect(() => {
    if (formOpen || !returnTo.current) return;
    const trigger = returnTo.current === "rename" ? renameRef.current : duplicateRef.current;
    // A palette action can enter and leave Rename before its trigger is enabled.
    if (document.activeElement !== document.body) returnTo.current = null;
    else if (trigger && !trigger.disabled) {
      returnTo.current = null;
      trigger.focus({ preventScroll: true });
    }
  }, [formOpen, headerWriting, locked]);
  const body = useMemo(() => (definition ? presetBody(definition) : {}), [definition]);
  const knownRows = roleRows(roles, definition);
  const unknownRows = unknownRoleRows(roles, definition);
  // Two edits built from the same whole-preset body can overwrite one another.
  const guardedWrite = async (next: GigPresetBody, sendingField: string) => {
    if (writeInFlight.current || headerWriting) return;
    writeInFlight.current = true;
    setWriting(true);
    setRefusal(undefined);
    try {
      const result = await write(preset.name, next);
      if (result.preset) setDefinition(result.preset);
    } catch (err) {
      const field = editorField(err instanceof ApiError ? err.field : undefined, [...knownRows, ...unknownRows].map(({ role }) => role));
      setRefusal({ field: field ?? sendingField, message: errorMessage(err) });
      throw err;
    } finally {
      writeInFlight.current = false;
      setWriting(false);
    }
  };
  const source = definition?.source;
  // The row's own source decides the header until the definition lands, so a
  // read-only preset never flashes an "Editing" title.
  const viewing = definition ? readOnly : !isEditablePresetRow(preset);
  const sourceBadge = definition && (
    <span className="px-1 py-px border border-border rounded text-[9px] uppercase tracking-wide text-text-secondary">
      {readOnly ? `${presetKindWord(definition.source)} · read-only` : presetKindWord(definition.source)}
    </span>
  );
  const readOnlyNote = source === SOURCE_BUILT_IN ? BUILT_IN_NOTE : source === SOURCE_REPO ? REPO_NOTE : READ_ONLY_NOTE;
  const duplicateNote = unknownRows.length > 0 ? UNKNOWN_ROLE_DUPLICATE_NOTE : DUPLICATE_NOTE;
  // Wait for editability before the arrival handler picks the first focusable control.
  const arrivalAnchor = !formOpen && anchor && (definition || showError) ? settingsAnchorPath(anchor) : undefined;
  return (
    <div data-testid="preset-editor" data-settings-anchor={arrivalAnchor} className="border border-border rounded min-w-0">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 px-2.5 py-2 bg-bg-card border-b border-border">
        {headerForm ? headerForm.render({
          sourceBadge,
          sourceDescription: definition ? definition.description : preset.description,
          restoreTriggerFocus: () => { returnTo.current = headerForm.action; },
        }) : (
          <>
            <span className="text-xs text-text-primary">
              {viewing ? "Viewing" : "Editing"} <b>{preset.name}</b>
            </span>
            {sourceBadge}
            <span className="ml-auto flex flex-wrap gap-1.5">
              {viewing ? (
                <button
                  ref={duplicateRef}
                  type="button"
                  disabled={headerWriting}
                  onClick={onDuplicate}
                  className={primaryButtonClass}
                >
                  {DUPLICATE_AS_CUSTOM_LABEL}
                </button>
              ) : (
                <>
                  <button ref={renameRef} type="button" disabled={locked} onClick={onRename} className={smallButtonClass}>
                    Rename
                  </button>
                  <button ref={duplicateRef} type="button" disabled={headerWriting} onClick={onDuplicate} className={smallButtonClass}>
                    Duplicate
                  </button>
                  <button type="button" disabled={locked} onClick={onDelete} className={dangerButtonClass}>
                    Delete
                  </button>
                </>
              )}
            </span>
          </>
        )}
      </div>
      <div className="px-2.5 py-2 flex flex-col gap-1">
        {confirm}
        <TextSettingError error={showError} />
        <DescriptionRow
          value={(definition ? definition.description : preset.description) ?? ""}
          disabled={locked}
          error={errorAt(PRESET_FIELDS.DESCRIPTION)}
          commit={(text) => guardedWrite(withDescription(body, text), PRESET_FIELDS.DESCRIPTION)}
        />
        <ExtendsRow
          name={preset.name}
          value={(definition ? definition.extends : preset.extends) ?? ""}
          presets={presets}
          disabled={locked}
          error={errorAt(PRESET_FIELDS.EXTENDS)}
          commit={(parent) => guardedWrite(withExtends(body, parent), PRESET_FIELDS.EXTENDS)}
        />
        <RoleTable
          rows={knownRows}
          unknownRows={unknownRows}
          options={definition?.options}
          clis={clis}
          modelsByCli={modelsByCli}
          body={body}
          write={guardedWrite}
          errorAt={errorAt}
          disabled={locked}
          readOnly={readOnly}
          title="Roles"
          hint="CLI, model and effort per role. Leave a field unset to use what applies."
        />
        {definition && (
          <p data-testid="preset-editor-note" className="text-[10px] text-text-secondary leading-relaxed">
            {readOnly ? `${readOnlyNote} ${duplicateNote}` : `${INHERIT_NOTE}${unknownRows.length === 0 ? ` ${SAVE_NOTE}` : ""}`}
          </p>
        )}
        <p data-testid="preset-usage-note" className="text-[10px] text-text-secondary leading-relaxed">
          {usedBy.length > 0 ? `Used by ${usedBy.join(", ")}.` : "Not used anywhere yet."} {APPLIES_NOTE}
        </p>
      </div>
    </div>
  );
}
