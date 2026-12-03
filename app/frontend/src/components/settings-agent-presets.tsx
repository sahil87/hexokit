import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  deleteGigPreset,
  duplicateGigPreset,
  getGigModels,
  putGigPreset,
  renameGigPreset,
  type GigModel,
  type GigPresetRow,
  type GigPresetsDocument,
  type ServerInfo,
} from "@/api/client";
import { DeleteConfirm, NameForm } from "@/components/settings-agent-preset-forms";
import { PresetEditor } from "@/components/settings-agent-preset-editor";
import { SettingsSection, smallButtonClass, type GigDocument } from "@/components/settings-agents-shared";
import {
  duplicateName,
  isReadOnlyPreset,
  presetUsage,
  usageLabels,
} from "@/lib/agent-presets-editor";
import { onPresetsIntent, takePresetsIntent, type PresetsIntent } from "@/lib/agent-presets-intent";
import type { SettingsAddress, SettingsAddressInput } from "@/lib/settings-address";
import type { ProjectSession } from "@/types";

/** The Presets section: the list of every machine-wide preset beside the editor
 *  for the selected one, with the inline name form (New, Duplicate, Rename) and
 *  the delete confirm. Nothing here changes which preset is in use. */

const SECTION_JOB = "Create, edit and delete presets. Nothing here changes which preset is in use.";
const RENAME_IN_USE_NOTE = "they follow the new name.";
const SOURCE_SHIPPED = "shipped";

type FormState = { kind: "new" } | { kind: "duplicate" } | { kind: "rename" } | null;

/** Runs one gig write through the panel's queue; on success the panel shows the
 *  fresh document, on failure it re-reads gig and rethrows. */
export type RunOp = (op: () => Promise<GigPresetsDocument>) => Promise<void>;

function presetTag(preset: GigPresetRow): string {
  if (!isReadOnlyPreset(preset)) return "yours";
  return preset.source === SOURCE_SHIPPED ? SOURCE_SHIPPED : preset.source;
}

/** gig's models grouped by the CLI that offers them. Read once, never
 *  refreshed from here; an unreadable list leaves every model cell on its
 *  inherit / custom options. */
function useModelsByCli(): ReadonlyMap<string, readonly GigModel[]> {
  const [models, setModels] = useState<ReadonlyMap<string, readonly GigModel[]>>(() => new Map());
  useEffect(() => {
    let cancelled = false;
    getGigModels()
      .then((doc) => {
        if (!cancelled) setModels(new Map(doc.models.map((entry) => [entry.cli, entry.models])));
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);
  return models;
}

function PresetList({
  presets,
  selected,
  machineDefault,
  onSelect,
  listRef,
}: {
  presets: GigPresetRow[];
  selected: string;
  machineDefault: string;
  onSelect: (name: string) => void;
  listRef: React.RefObject<HTMLDivElement | null>;
}) {
  const [active, setActive] = useState(selected);
  useEffect(() => setActive(selected), [selected]);
  const move = (from: number, step: number) => {
    const next = presets[(from + step + presets.length) % presets.length];
    setActive(next.name);
    const items = Array.from(listRef.current?.querySelectorAll<HTMLElement>('[role="option"]') ?? []);
    items.find((el) => el.dataset.preset === next.name)?.focus();
  };
  return (
    <div className="border border-border rounded min-w-0">
      <div className="px-2.5 py-2 bg-bg-card border-b border-border text-[11px] uppercase tracking-wider text-text-secondary">
        All presets
      </div>
      <div ref={listRef} role="listbox" aria-label="Presets" className="flex flex-col p-1 gap-0.5">
        {presets.map((p, i) => (
          <button
            key={p.name}
            type="button"
            role="option"
            data-preset={p.name}
            // Spoken as "<name> default shipped": the tags are separate spans.
            aria-label={[p.name, ...(p.name === machineDefault ? ["default"] : []), presetTag(p)].join(" ")}
            aria-selected={p.name === selected}
            data-settings-focus={p.name === selected || (!selected && i === 0) ? true : undefined}
            tabIndex={p.name === active ? 0 : -1}
            onClick={() => onSelect(p.name)}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault();
                move(i, e.key === "ArrowDown" ? 1 : -1);
              }
            }}
            className={`flex items-center gap-2 px-2 py-1.5 rounded text-left text-xs border focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-accent ${
              p.name === selected ? "border-accent text-text-primary bg-bg-card" : "border-transparent text-text-secondary hover:text-text-primary"
            }`}
          >
            <span className="flex-1 min-w-0 truncate">{p.name}</span>
            {p.name === machineDefault && (
              <span className="px-1 py-px border border-accent rounded text-[9px] uppercase tracking-wide text-accent">default</span>
            )}
            <span className="px-1 py-px border border-border rounded text-[9px] uppercase tracking-wide text-text-secondary">
              {presetTag(p)}
            </span>
          </button>
        ))}
      </div>
    </div>
  );
}

export function PresetsSection({
  doc,
  revision,
  runOp,
  servers,
  sessionsByServer,
  address,
  onOpenAddress,
}: {
  doc: GigDocument;
  /** Changes whenever the panel shows a new gig document. */
  revision: number;
  runOp: RunOp;
  servers: readonly ServerInfo[];
  sessionsByServer: ReadonlyMap<string, readonly ProjectSession[]>;
  address?: SettingsAddress;
  onOpenAddress?: (input: SettingsAddressInput) => void;
}) {
  const [selected, setSelected] = useState("");
  const [form, setForm] = useState<FormState>(null);
  const [deleting, setDeleting] = useState(false);
  const sectionRef = useRef<HTMLElement | null>(null);
  const listRef = useRef<HTMLDivElement | null>(null);
  const oneShotRef = useRef(false);

  const modelsByCli = useModelsByCli();
  const presets = doc.presets;
  const unknownNamedPreset = address?.section === "presets" && address.item !== undefined && address.item !== "new" && !presets.some((preset) => preset.name === address.item);
  const current = unknownNamedPreset ? undefined : presets.find((p) => p.name === selected) ?? presets[0];
  const currentName = current?.name ?? "";
  const names = useMemo(() => presets.map((p) => p.name), [presets]);
  const machineDefault = doc.machine_default;
  const usedBy = current ? usageLabels(presetUsage(current.name, machineDefault, servers, sessionsByServer)) : [];

  useLayoutEffect(() => {
    if (address?.section !== "presets") return;
    if (address.item === "new") {
      setForm({ kind: "new" });
      setDeleting(false);
      return;
    }
    if (address.item && presets.some((preset) => preset.name === address.item)) {
      setSelected(address.item);
    } else {
      setSelected("");
    }
    if (!oneShotRef.current) {
      setForm(null);
      setDeleting(false);
    }
  }, [address?.section, address?.item, presets]);

  const choose = (name: string) => {
    oneShotRef.current = false;
    setSelected(name);
    setForm(null);
    setDeleting(false);
    onOpenAddress?.({ tab: "agents", section: "presets", ...(name ? { item: name } : {}) });
  };

  const applyIntent = useCallback(
    (intent: PresetsIntent) => {
      sectionRef.current?.scrollIntoView?.({ block: "start" });
      if (presets.some((p) => p.name === intent.name)) {
        oneShotRef.current = true;
        setSelected(intent.name);
        setForm(intent.action === "delete" ? null : { kind: intent.action });
        setDeleting(intent.action === "delete");
      }
    },
    [presets],
  );
  const applyRef = useRef(applyIntent);
  applyRef.current = applyIntent;
  // A layout effect: the intent must be applied in the commit that mounts the
  // section, so the form it opens is already there when that commit paints.
  useLayoutEffect(() => {
    const take = () => {
      const intent = takePresetsIntent();
      if (intent) applyRef.current(intent);
    };
    take();
    const off = onPresetsIntent(take);
    return off;
  }, []);

  if (!current && !unknownNamedPreset) return null;
  const submitNew = async ({ name, description }: { name: string; description: string }) => {
    await runOp(() => putGigPreset(name, { description }));
    choose(name);
  };
  const submitDuplicate = async ({ name, description }: { name: string; description: string }) => {
    await runOp(() => duplicateGigPreset(currentName, name, description));
    choose(name);
  };
  const submitRename = async ({ name }: { name: string }) => {
    await runOp(() => renameGigPreset(currentName, name));
    choose(name);
  };
  const confirmDelete = async () => {
    await runOp(() => deleteGigPreset(currentName));
    choose("");
  };

  return (
    <SettingsSection
        title="Presets"
        job={SECTION_JOB}
        testId="presets-section"
        sectionRef={sectionRef}
        anchor="presets"
        action={
          <button
            type="button"
            disabled={form !== null}
            onClick={() => {
              oneShotRef.current = false;
              setForm({ kind: "new" });
              setDeleting(false);
              onOpenAddress?.({ tab: "agents", section: "presets", item: "new" });
            }}
            className={smallButtonClass}
          >
            + New preset
          </button>
        }
      >
        {form?.kind === "new" && (
          <div data-settings-anchor="presets/new">
            <NameForm
              title="New preset"
              verb="Create"
              initialName=""
              askDescription
              takenNames={names}
              onSubmit={submitNew}
              onCancel={() => {
                oneShotRef.current = false;
                setForm(null);
                onOpenAddress?.({ tab: "agents", section: "presets" });
              }}
            />
          </div>
        )}
        {form?.kind === "duplicate" && (
          <NameForm
            title={`Duplicate ${currentName} as`}
            verb="Duplicate"
            initialName={duplicateName(currentName, names)}
            initialDescription={current?.description ?? ""}
            askDescription
            takenNames={names}
            onSubmit={submitDuplicate}
            onCancel={() => { oneShotRef.current = false; setForm(null); }}
          />
        )}
        {form?.kind === "rename" && (
          <NameForm
            title={`Rename ${currentName} to`}
            verb="Rename"
            initialName={currentName}
            askDescription={false}
            takenNames={names}
            sameName={currentName}
            note={usedBy.length > 0 ? `Used by ${usedBy.join(", ")}; ${RENAME_IN_USE_NOTE}` : undefined}
            onSubmit={submitRename}
            onCancel={() => { oneShotRef.current = false; setForm(null); }}
          />
        )}
        <div className="grid grid-cols-1 min-[720px]:grid-cols-[240px_minmax(0,1fr)] gap-2.5">
          <PresetList presets={presets} selected={current?.name ?? ""} machineDefault={machineDefault} onSelect={choose} listRef={listRef} />
          {current && <div data-settings-anchor={`presets/${current.name}`} className="min-w-0">
            <PresetEditor
              key={current.name}
              preset={current}
              presets={presets}
              roles={doc.roles}
              clis={doc.clis}
              modelsByCli={modelsByCli}
              version={revision}
              usedBy={usedBy}
              write={(name, body) => runOp(() => putGigPreset(name, body))}
              onRename={() => { oneShotRef.current = true; setForm({ kind: "rename" }); setDeleting(false); }}
              onDuplicate={() => { oneShotRef.current = true; setForm({ kind: "duplicate" }); setDeleting(false); }}
              onDelete={() => { oneShotRef.current = true; setForm(null); setDeleting(true); }}
              confirm={deleting ? <DeleteConfirm name={current.name} usedBy={usedBy} onConfirm={confirmDelete} onCancel={() => { oneShotRef.current = false; setDeleting(false); }} /> : undefined}
            />
          </div>}
        </div>
    </SettingsSection>
  );
}
