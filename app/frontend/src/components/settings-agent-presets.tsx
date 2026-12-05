import { Fragment, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  deleteGigPreset,
  duplicateGigPreset,
  putGigPreset,
  renameGigPreset,
  type GigPresetRow,
  type GigPresetDefinition,
  type GigPresetWrite,
  type ServerInfo,
} from "@/api/client";
import { AgentModels, useAgentModels } from "@/components/settings-agent-models";
import { DeleteConfirm, NameForm } from "@/components/settings-agent-preset-forms";
import { PresetEditor } from "@/components/settings-agent-preset-editor";
import { GIG_CONFIG_PATH, SettingsSection, smallButtonClass, type GigDocument } from "@/components/settings-agents-shared";
import type { OpenSettings } from "@/contexts/settings-dialog-context";
import { presetGroup, presetKindWord } from "@/lib/agent-presets";
import {
  duplicateName,
  isEditablePresetRow,
  presetUsage,
  usageLabels,
} from "@/lib/agent-presets-editor";
import { onPresetsIntent, takePresetsIntent, type PresetsIntent } from "@/lib/agent-presets-intent";
import type { ProjectSession } from "@/types";
import { agentPresetAddress, agentPresetName, serializeSettingsAddress, settingsAnchorPath, SETTINGS_PLACES, type SettingsAddress } from "@/lib/settings-address";

/** The Presets section: the list of every machine-wide preset beside the editor
 *  for the selected one, with the inline name form (New, Duplicate, Rename) and
 *  the delete confirm. Nothing here changes which preset is in use. */

const SECTION_JOB = "Create, edit and delete presets. Nothing here changes which preset is in use.";
const RENAME_IN_USE_NOTE = "they follow the new name.";
const RENAME_VERB = "Save";
const DUPLICATE_VERB = "Create copy";
const COPY_DESCRIPTION_PREFIX = "Copy of";

type PendingAction = PresetsIntent & { place: string; fromIntent?: boolean };
const NEW_PRESET_PLACE = serializeSettingsAddress(SETTINGS_PLACES.newAgentPreset);

/** Queues a gig write and returns its reply. The panel updates the preset rows
 *  and machine default, keeps its roles and CLIs, and refreshes the full list
 *  before rethrowing a failed write. */
export type RunOp = (op: () => Promise<GigPresetWrite>) => Promise<GigPresetWrite>;

type ListGroup = { key: "built-in" | "repo" | "custom"; heading: string; readOnly: boolean; rows: GigPresetRow[] };

const GROUP_HEADINGS: Record<ListGroup["key"], { heading: string; readOnly: boolean }> = {
  "built-in": { heading: "Built-in · read-only", readOnly: true },
  repo: { heading: "Repo · read-only", readOnly: true },
  custom: { heading: "Custom", readOnly: false },
};

/** Rows under their kind's heading — Built-in, Repo (when present), Custom —
 *  each in gig's order. */
function groupPresets(presets: readonly GigPresetRow[]): ListGroup[] {
  return (["built-in", "repo", "custom"] as const)
    .map((key) => ({ key, ...GROUP_HEADINGS[key], rows: presets.filter((p) => presetGroup(p.source) === key) }))
    .filter((group) => group.rows.length > 0);
}

function rowAriaLabel(preset: GigPresetRow, machineDefault: string): string {
  const readOnly = !isEditablePresetRow(preset);
  return [
    preset.name,
    ...(preset.name === machineDefault ? ["default"] : []),
    presetKindWord(preset.source),
    ...(readOnly ? ["read-only"] : []),
  ].join(" ");
}

function LockGlyph() {
  return (
    <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" aria-hidden="true">
      <rect x="4" y="11" width="16" height="10" rx="1" />
      <path d="M8 11V7a4 4 0 0 1 8 0v4" />
    </svg>
  );
}

function PresetList({
  presets,
  selected,
  machineDefault,
  onSelect,
  listRef,
  anchor,
}: {
  presets: GigPresetRow[];
  selected: string;
  machineDefault: string;
  onSelect: (name: string) => void;
  listRef: React.RefObject<HTMLDivElement | null>;
  anchor?: SettingsAddress;
}) {
  const groups = useMemo(() => groupPresets(presets), [presets]);
  const displayOrder = useMemo(() => groups.flatMap((group) => group.rows), [groups]);
  const tabStop = selected || displayOrder[0]?.name;
  const [active, setActive] = useState(tabStop);
  useLayoutEffect(() => setActive(tabStop), [tabStop]);
  const move = (from: number, step: number) => {
    const next = displayOrder[(from + step + displayOrder.length) % displayOrder.length];
    setActive(next.name);
    const items = Array.from(listRef.current?.querySelectorAll<HTMLElement>('[role="option"]') ?? []);
    items.find((el) => el.dataset.preset === next.name)?.focus();
  };
  return (
    <div data-settings-anchor={anchor && settingsAnchorPath(anchor)} className="border border-border rounded min-w-0">
      <div className="px-2.5 py-2 bg-bg-card border-b border-border text-[11px] uppercase tracking-wider text-text-secondary">
        Presets
      </div>
      <div ref={listRef} role="listbox" aria-label="Presets" className="flex flex-col p-1 gap-0.5">
        {groups.map((group, groupIndex) => (
          <Fragment key={group.key}>
            <div
              role="presentation"
              className={`flex items-center gap-1.5 px-2 pb-1 text-[10px] uppercase tracking-widest text-text-secondary ${
                groupIndex === 0 ? "pt-1.5" : "mt-1 border-t border-border pt-2.5"
              }`}
            >
              {group.readOnly && <LockGlyph />}
              {group.heading}
            </div>
            {group.rows.map((p) => {
              const i = displayOrder.indexOf(p);
              const dim = group.readOnly;
              return (
                <button
                  key={p.name}
                  type="button"
                  role="option"
                  data-preset={p.name}
                  // Spoken as "<name> default built-in read-only": the default tag is a separate span.
                  aria-label={rowAriaLabel(p, machineDefault)}
                  aria-selected={p.name === selected}
                  tabIndex={p.name === active ? 0 : -1}
                  onClick={(e) => {
                    setActive(p.name);
                    if (document.activeElement !== e.currentTarget) e.currentTarget.focus({ preventScroll: true });
                    onSelect(p.name);
                  }}
                  onKeyDown={(e) => {
                    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                      e.preventDefault();
                      move(i, e.key === "ArrowDown" ? 1 : -1);
                    }
                  }}
                  className={`flex items-center gap-2 px-2 py-1.5 rounded text-left text-xs border focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-accent ${
                    p.name === selected
                      ? `border-accent bg-bg-card ${dim ? "text-text-secondary" : "text-text-primary"}`
                      : `border-transparent hover:text-text-primary ${dim ? "text-text-secondary" : "text-text-primary"}`
                  }`}
                >
                  <span className="flex-1 min-w-0 truncate">{p.name}</span>
                  {p.name === machineDefault && (
                    <span className="px-1 py-px border border-accent rounded text-[9px] uppercase tracking-wide text-accent">default</span>
                  )}
                </button>
              );
            })}
          </Fragment>
        ))}
      </div>
    </div>
  );
}

export function PresetsSection({
  doc,
  runOp,
  servers,
  sessionsByServer,
  address,
  onOpenAddress,
}: {
  doc: GigDocument;
  runOp: RunOp;
  servers: readonly ServerInfo[];
  sessionsByServer: ReadonlyMap<string, readonly ProjectSession[]>;
  address: SettingsAddress;
  onOpenAddress: OpenSettings;
}) {
  const [writtenPreset, setWrittenPreset] = useState<GigPresetDefinition>();
  const [pendingAction, setPendingAction] = useState<PendingAction | null>(null);
  const [headerWrites, setHeaderWrites] = useState<readonly { source: string }[]>([]);
  const sectionRef = useRef<HTMLElement | null>(null);
  const listRef = useRef<HTMLDivElement | null>(null);

  const agentModels = useAgentModels();
  const presets = doc.presets;
  const place = serializeSettingsAddress(address);
  const requestedName = agentPresetName(address);
  const current = requestedName !== undefined
    ? presets.find((preset) => preset.name === requestedName)
    : groupPresets(presets)[0]?.rows[0];
  const names = useMemo(() => presets.map((p) => p.name), [presets]);
  const machineDefault = doc.machine_default;
  const usedBy = current ? usageLabels(presetUsage(current.name, machineDefault, servers, sessionsByServer)) : [];
  const newFormOpen = place === NEW_PRESET_PLACE;
  const action = pendingAction?.place === place && pendingAction?.name === current?.name
    ? pendingAction
    : null;
  const headerAction = action?.action === "duplicate" || action?.action === "rename" ? action.action : undefined;

  // Operation completions can arrive after navigation or after the tab unmounts.
  const arrivalRef = useRef<object | null>(null);
  useLayoutEffect(() => {
    arrivalRef.current = {};
    setPendingAction((pending) => pending?.place === place ? pending : null);
    setWrittenPreset((preset) => preset?.name === requestedName ? preset : undefined);
    return () => { arrivalRef.current = null; };
  }, [place, requestedName]);

  const initialDefinition = current && writtenPreset?.name === requestedName ? writtenPreset : undefined;
  useLayoutEffect(() => {
    // The keyed editor has taken ownership of this document on mount.
    if (initialDefinition) setWrittenPreset((preset) => preset === initialDefinition ? undefined : preset);
  }, [initialDefinition]);

  const choose = (name: string, written?: GigPresetDefinition) => {
    setPendingAction(null);
    setWrittenPreset(written);
    onOpenAddress(agentPresetAddress(name));
  };

  const selectPreset = (name: string) => {
    const next = agentPresetAddress(name);
    if (serializeSettingsAddress(next) !== place) arrivalRef.current = {};
    setPendingAction(null);
    setWrittenPreset(undefined);
    onOpenAddress(next, { quiet: true });
  };

  const applyIntent = (intent: PresetsIntent) => {
    if (!presets.some((preset) => preset.name === intent.name)) return;
    setPendingAction({ ...intent, place: serializeSettingsAddress(agentPresetAddress(intent.name)), fromIntent: true });
    if (intent.action === "delete") sectionRef.current?.scrollIntoView?.({ block: "start" });
  };
  const applyRef = useRef(applyIntent);
  applyRef.current = applyIntent;
  useLayoutEffect(() => {
    if (requestedName === undefined) return;
    const take = () => {
      const intent = takePresetsIntent(requestedName);
      if (intent) applyRef.current(intent);
    };
    take();
    return onPresetsIntent(take);
  }, [place, requestedName]);

  const runAndChoose = async (op: () => Promise<GigPresetWrite>, name: string) => {
    const arrival = arrivalRef.current;
    const { preset } = await runOp(op);
    if (arrivalRef.current === arrival) choose(name, preset);
  };
  const runHeaderWrite = async (op: () => Promise<GigPresetWrite>, source: string, name: string) => {
    const write = { source };
    setHeaderWrites((current) => [...current, write]);
    try {
      await runAndChoose(op, name);
    } finally {
      setHeaderWrites((current) => current.filter((pending) => pending !== write));
    }
  };
  // An inline action belongs to the preset it acts on: from any other place
  // (e.g. the New form at agents/presets/new) it first moves to that preset's
  // address, so only its form shows and a reload lands on the preset, never on
  // the action (actions are not addressable).
  const startAction = (nextAction: PresetsIntent["action"], name: string) => {
    const target = serializeSettingsAddress(agentPresetAddress(name));
    setPendingAction({ action: nextAction, name, place: target });
    if (target !== place) onOpenAddress(agentPresetAddress(name));
  };
  const cancelAction = () => setPendingAction(null);

  return (
    <SettingsSection
      title="Presets"
      storagePath={GIG_CONFIG_PATH}
      job={SECTION_JOB}
      testId="presets-section"
      sectionRef={sectionRef}
      action={
        <button
          type="button"
          disabled={newFormOpen || !!action}
          onClick={() => {
            cancelAction();
            onOpenAddress(SETTINGS_PLACES.newAgentPreset);
          }}
          className={smallButtonClass}
        >
          + New preset
        </button>
      }
    >
      <AgentModels {...agentModels} />
      {newFormOpen && (
        <div data-settings-anchor={settingsAnchorPath(SETTINGS_PLACES.newAgentPreset)}>
          <NameForm
            title="New preset"
            verb="Create"
            initialName=""
            askDescription
            takenNames={names}
            onSubmit={({ name, description }) => runAndChoose(() => putGigPreset(name, { description }), name)}
            onCancel={() => onOpenAddress(SETTINGS_PLACES.agentPresets)}
          />
        </div>
      )}
      <div className="grid grid-cols-1 min-[720px]:grid-cols-[240px_minmax(0,1fr)] gap-2.5">
        <PresetList
          presets={presets}
          selected={current?.name ?? ""}
          machineDefault={machineDefault}
          onSelect={selectPreset}
          listRef={listRef}
          anchor={requestedName && current ? undefined : SETTINGS_PLACES.agentPresets}
        />
        {current && (
          <div className="min-w-0">
            <PresetEditor
              key={current.name}
              preset={current}
              anchor={agentPresetAddress(current.name)}
              presets={presets}
              roles={doc.roles}
              clis={doc.clis}
              modelsByCli={agentModels.modelsByCli}
              initialDefinition={initialDefinition}
              usedBy={usedBy}
              write={(name, body) => runOp(() => putGigPreset(name, body))}
              headerWriting={headerWrites.some(({ source }) => source === current.name)}
              onRename={() => startAction("rename", current.name)}
              onDuplicate={() => startAction("duplicate", current.name)}
              onDelete={() => startAction("delete", current.name)}
              headerForm={action && headerAction ? {
                action: headerAction,
                render: ({ sourceBadge, sourceDescription, restoreTriggerFocus }) => {
                  const rename = headerAction === "rename";
                  const description = sourceDescription?.trim() ? sourceDescription : `${COPY_DESCRIPTION_PREFIX} ${action.name}`;
                  return (
                    <NameForm
                      key={headerAction}
                      anchor={agentPresetAddress(action.name)}
                      title={rename ? "Editing" : `Duplicate ${action.name} as`}
                      headerLabel={`${rename ? "Rename" : "Duplicate"} ${action.name}`}
                      sourceBadge={rename ? sourceBadge : undefined}
                      scrollRequest={action.fromIntent ? action : undefined}
                      verb={rename ? RENAME_VERB : DUPLICATE_VERB}
                      initialName={rename ? action.name : duplicateName(action.name, names)}
                      takenNames={names}
                      sameName={rename ? action.name : undefined}
                      note={rename && usedBy.length > 0 ? `Used by ${usedBy.join(", ")}; ${RENAME_IN_USE_NOTE}` : undefined}
                      onSubmit={({ name }) => {
                        const op = rename
                          ? () => renameGigPreset(action.name, name)
                          : () => duplicateGigPreset(action.name, name, description);
                        return runHeaderWrite(op, action.name, name);
                      }}
                      onCancel={() => {
                        restoreTriggerFocus();
                        cancelAction();
                      }}
                    />
                  );
                },
              } : undefined}
              confirm={action?.action === "delete" ? (
                <DeleteConfirm
                  name={action.name}
                  usedBy={usedBy}
                  onConfirm={() => runAndChoose(() => deleteGigPreset(action.name), "")}
                  onCancel={cancelAction}
                  dismissalRef={listRef}
                />
              ) : undefined}
            />
          </div>
        )}
      </div>
    </SettingsSection>
  );
}
