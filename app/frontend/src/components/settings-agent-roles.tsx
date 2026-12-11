import { useEffect, useId, useLayoutEffect, useRef, useState, type Ref } from "react";
import type { GigCli, GigModel, GigPresetBody, GigPresetDefinition } from "@/api/client";
import { TextSettingError, textSettingInputClass, useTextSettingDraft } from "@/components/text-setting-core";
import { ResetLink, roleSelectBase, smallButtonClass } from "@/components/settings-agents-shared";
import {
  ROLE_FIELDS,
  ROLE_RESOLUTION,
  roleFieldPath,
  withRoleField,
  withoutRole,
  withUnknownRolesResolved,
  type RoleCell,
  type RoleField,
  type RoleRowModel,
  type UnknownRoleResolution,
  type UnknownRoleRow,
} from "@/lib/agent-presets-editor";

/**
 * The per-role table — role · CLI · model · effort — of one preset. Each
 * known-role edit commits one whole-preset body through `write`. Repairs of
 * unknown roles commit together because gig validates the whole preset.
 */

const INHERIT_FALLBACK = "inherit";
const NO_EFFORT_TITLE = "this CLI takes no effort setting";
const MODEL_TEXT_SEPARATOR = " · ";
const UNKNOWN_ROLES_NOTE = "gig does not know the roles marked (unknown), so their settings are ignored.";
const REPAIR_NOTE = "gig refuses every change to this preset, including rename and duplicate, until each unknown role is moved to a known role or removed. Choose what to do with each, then Apply.";
const REPAIR_FIELD = "resolveUnknownRoles";
const CHOOSE_ROLE_ACTION = "";
// A colon cannot occur in a role name.
const REMOVE_ROLE_ACTION = ":remove";
const UNSET_ROLE_VALUE = "not set";
// Above this many models (kimi lists hundreds) the model cell is a searchable
// list instead of a native select.
const SEARCHABLE_MODEL_THRESHOLD = 30;

const roleSelectClass = `${roleSelectBase} w-full`;
const modelSelectClass = `${roleSelectBase} w-full`;

// The model list's sentinel values. Inherit is "" (an empty model is never a
// pin — gig treats it as unset); custom carries a NUL, which no model id can,
// so neither collides with a real model.
const MODEL_INHERIT = "";
const MODEL_CUSTOM = "\u0000custom";
const CUSTOM_LABEL = "Custom…";

const inheritLabel = (cell: RoleCell) => `↳ ${cell.applies || INHERIT_FALLBACK}`;

/** A closed-set select whose first option is "inherit" (→ null). A saved value
 *  the options lack stays selectable so it is never silently dropped. */
function RoleSelect({
  label,
  cell,
  options,
  disabled,
  onChange,
  selectRef,
}: {
  label: string;
  cell: RoleCell;
  options: string[];
  disabled: boolean;
  onChange: (value: string | null) => void;
  selectRef?: Ref<HTMLSelectElement>;
}) {
  const withOwn = cell.own !== null && !options.includes(cell.own) ? [...options, cell.own] : options;
  return (
    <select
      ref={selectRef}
      aria-label={label}
      value={cell.own ?? ""}
      disabled={disabled}
      onChange={(e) => onChange(e.target.value === "" ? null : e.target.value)}
      className={`${roleSelectClass} ${cell.own === null ? "text-text-secondary" : ""}`}
    >
      <option value="">{inheritLabel(cell)}</option>
      {withOwn.map((o) => (
        <option key={o} value={o}>
          {o}
        </option>
      ))}
    </select>
  );
}

/** The model list in its fixed order — inherit, the CLI's models, the saved
 *  value when the CLI doesn't offer it, then free text. Renderers map over
 *  this, so the order and what each kind commits stay put when the control
 *  changes shape. A model's `value` is its id, `name` its display name, and
 *  `label` the one-line text a native option shows. */
type ModelOption =
  | { kind: "inherit"; value: typeof MODEL_INHERIT; label: string }
  | { kind: "model"; value: string; name: string; label: string }
  | { kind: "stale"; value: string; label: string }
  | { kind: "custom"; value: typeof MODEL_CUSTOM; label: string };

function modelOption(m: GigModel): ModelOption {
  const name = m.label || m.id;
  return { kind: "model", value: m.id, name, label: name === m.id ? m.id : `${name}${MODEL_TEXT_SEPARATOR}${m.id}` };
}

function modelOptions(cell: RoleCell, models: readonly GigModel[]): ModelOption[] {
  const options: ModelOption[] = [
    { kind: "inherit", value: MODEL_INHERIT, label: `↳ inherit${cell.applies ? ` (${cell.applies})` : ""}` },
    ...models.map(modelOption),
  ];
  if (cell.own !== null && !models.some((m) => m.id === cell.own)) {
    // An empty list says nothing about what the CLI offers.
    const label = models.length > 0 ? `${cell.own} (not offered)` : cell.own;
    options.push({ kind: "stale", value: cell.own, label });
  }
  options.push({ kind: "custom", value: MODEL_CUSTOM, label: CUSTOM_LABEL });
  return options;
}

/** The closed searchable control's text: a model's display name, else the
 *  option's own label. */
function optionName(o: ModelOption): string {
  return o.kind === "model" ? o.name : o.label;
}

/** Whether an option survives the filter. Inherit and Custom… always do — they
 *  are the commit paths a filter must never strand. */
function matchesModelFilter(o: ModelOption, query: string): boolean {
  if (o.kind === "inherit" || o.kind === "custom") return true;
  const q = query.trim().toLowerCase();
  return o.value.toLowerCase().includes(q) || optionName(o).toLowerCase().includes(q);
}

/** Free-text model entry: Enter/blur commit (blank unsets), and the cell goes
 *  back to the list on a successful commit, an unchanged draft, or Escape. */
function CustomModelInput({
  role,
  cell,
  busy,
  commit,
  onDone,
}: {
  role: string;
  cell: RoleCell;
  busy: boolean;
  commit: (value: string | null) => Promise<void>;
  onDone: () => void;
}) {
  const value = cell.own ?? "";
  const inputRef = useRef<HTMLInputElement>(null);
  // Unmounting a focused input can fire blur; once leaving, that blur must not
  // commit the discarded draft.
  const leaving = useRef(false);
  const leave = () => {
    leaving.current = true;
    onDone();
  };
  const { draft, handleCommit, onChange } = useTextSettingDraft(value, async (trimmed) => {
    await commit(trimmed === "" ? null : trimmed);
    leave();
  }, { followSavedValue: true });
  useEffect(() => {
    inputRef.current?.focus();
  }, []);
  const finish = () => {
    if (leaving.current || busy) return;
    if (draft.trim() === value.trim()) leave();
    else handleCommit();
  };
  return (
    <span className="inline-flex flex-col w-full">
      <input
        ref={inputRef}
        type="text"
        aria-label={`${role} model`}
        value={draft}
        disabled={busy}
        placeholder={inheritLabel(cell)}
        onChange={onChange}
        onBlur={finish}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            finish();
          } else if (e.key === "Escape") {
            // Back to the list, not out of the dialog.
            e.stopPropagation();
            leave();
          }
        }}
        className={`${textSettingInputClass} max-w-none p-1 text-xs`}
      />
    </span>
  );
}

/** The over-threshold model list: a trigger that opens a filter field above the
 *  same options the native select lists. It opens unfiltered whatever is saved
 *  (a pre-filled filter would hide the rest of the list), and renders inline
 *  rather than as a popover so the table's scroll wrapper cannot clip it. */
function SearchableModelList({
  role,
  cell,
  options,
  busy,
  onChoose,
}: {
  role: string;
  cell: RoleCell;
  options: ModelOption[];
  busy: boolean;
  onChoose: (value: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const refocusTrigger = useRef(false);
  const listId = useId();

  const current = options.find((o) => o.value === (cell.own ?? MODEL_INHERIT));
  const visible = options.filter((o) => matchesModelFilter(o, query));
  const optionId = (i: number) => `${listId}-option-${i}`;

  useEffect(() => {
    if (open) inputRef.current?.focus();
    else if (refocusTrigger.current) {
      refocusTrigger.current = false;
      triggerRef.current?.focus();
    }
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const el = listRef.current?.querySelector('[aria-selected="true"]');
    if (el && typeof el.scrollIntoView === "function") el.scrollIntoView({ block: "nearest" });
  }, [open, active]);

  const openList = () => {
    setQuery("");
    setActive(Math.max(0, options.indexOf(current ?? options[0])));
    setOpen(true);
  };
  const closeList = (refocus: boolean) => {
    refocusTrigger.current = refocus;
    setOpen(false);
  };
  const choose = (o: ModelOption | undefined) => {
    if (!o) return;
    closeList(true);
    onChoose(o.value);
  };
  const changeQuery = (value: string) => {
    setQuery(value);
    // Enter after typing should land on a match, not on the always-present inherit.
    const next = options.filter((o) => matchesModelFilter(o, value));
    setActive(Math.max(0, next.findIndex((o) => o.kind === "model" || o.kind === "stale")));
  };

  if (!open) {
    const triggerTitle = current ? current.label : (cell.own ?? "");
    return (
      <button
        ref={triggerRef}
        type="button"
        aria-label={`${role} model`}
        aria-haspopup="listbox"
        aria-expanded={false}
        disabled={busy}
        title={triggerTitle || undefined}
        onClick={openList}
        className={`${modelSelectClass} px-2 inline-flex items-center gap-1 text-left disabled:opacity-40 ${
          cell.own === null ? "text-text-secondary" : ""
        }`}
      >
        <span className="flex-1 min-w-0 truncate">{current ? optionName(current) : (cell.own ?? "")}</span>
        <span aria-hidden="true">▾</span>
      </button>
    );
  }
  return (
    <div
      className="flex flex-col w-full"
      onBlur={(e) => {
        if (!(e.relatedTarget instanceof Node && e.currentTarget.contains(e.relatedTarget))) closeList(false);
      }}
    >
      <input
        ref={inputRef}
        type="text"
        role="combobox"
        aria-label={`Search ${role} models`}
        aria-autocomplete="list"
        aria-expanded
        aria-controls={listId}
        aria-activedescendant={visible.length > 0 ? optionId(Math.min(active, visible.length - 1)) : undefined}
        value={query}
        onChange={(e) => changeQuery(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            // Close the list, not the dialog.
            e.preventDefault();
            e.stopPropagation();
            closeList(true);
          } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            e.preventDefault();
            if (visible.length === 0) return;
            const step = e.key === "ArrowDown" ? 1 : -1;
            setActive((i) => (Math.min(i, visible.length - 1) + step + visible.length) % visible.length);
          } else if (e.key === "Enter") {
            e.preventDefault();
            choose(visible[Math.min(active, visible.length - 1)]);
          }
        }}
        placeholder="Search models…"
        className={`${textSettingInputClass} max-w-none p-1 text-xs`}
      />
      <div
        id={listId}
        ref={listRef}
        role="listbox"
        aria-label={`${role} models`}
        // Keep focus in the filter while clicking, or the blur would close the
        // list before the click lands.
        onMouseDown={(e) => e.preventDefault()}
        className="max-h-48 overflow-y-auto border border-border rounded mt-1 py-0.5"
      >
        {visible.map((o, i) => {
          const showId = o.kind === "model" && o.name !== o.value;
          return (
            <div
              key={`${o.kind}:${o.value}`}
              id={optionId(i)}
              role="option"
              aria-selected={i === Math.min(active, visible.length - 1)}
              title={o.label}
              onClick={() => choose(o)}
              onMouseEnter={() => setActive(i)}
              className={`px-1.5 py-1 text-xs cursor-pointer flex items-baseline gap-1.5 ${
                i === Math.min(active, visible.length - 1) ? "bg-bg-card text-text-primary" : "text-text-secondary"
              }`}
            >
              <span className={showId ? "shrink-0" : "truncate"}>{optionName(o)}</span>
              {showId && (
                <span className="min-w-0 flex-1 truncate text-[10px] text-text-secondary/70">{o.value}</span>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

function RoleModelCell({
  role,
  cell,
  models,
  busy,
  pick,
  commit,
}: {
  role: string;
  cell: RoleCell;
  models: readonly GigModel[];
  busy: boolean;
  /** List selections commit immediately. */
  pick: (value: string | null) => void;
  /** Free-text commit — rejects so the input stays open. */
  commit: (value: string | null) => Promise<void>;
}) {
  const [custom, setCustom] = useState(false);
  if (custom) {
    return <CustomModelInput role={role} cell={cell} busy={busy} commit={commit} onDone={() => setCustom(false)} />;
  }
  const options = modelOptions(cell, models);
  const choose = (v: string) => {
    if (v === MODEL_CUSTOM) setCustom(true);
    else pick(v === MODEL_INHERIT ? null : v);
  };
  if (models.length > SEARCHABLE_MODEL_THRESHOLD) {
    return <SearchableModelList role={role} cell={cell} options={options} busy={busy} onChoose={choose} />;
  }
  // A native select lists every option whatever is selected — unlike a
  // datalist, which filters by the input's saved text.
  return (
    <select
      aria-label={`${role} model`}
      value={cell.own ?? MODEL_INHERIT}
      disabled={busy}
      onChange={(e) => choose(e.target.value)}
      className={`${modelSelectClass} ${cell.own === null ? "text-text-secondary" : ""}`}
    >
      {options.map((o) => (
        <option key={`${o.kind}:${o.value}`} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

function RoleRow({
  row,
  efforts,
  clis,
  modelsByCli,
  body,
  write,
  errorAt,
  disabled,
  cliRef,
}: {
  row: RoleRowModel;
  efforts?: string[];
  clis: readonly GigCli[];
  modelsByCli: ReadonlyMap<string, readonly GigModel[]>;
  /** The preset's current whole body — what each change edits and re-sends. */
  body: GigPresetBody;
  write: (body: GigPresetBody, sendingField: string) => Promise<void>;
  errorAt: (field: string) => string;
  /** Every control disabled, no reset link: a built-in preset or an unloaded definition. */
  disabled: boolean;
  cliRef?: Ref<HTMLSelectElement>;
}) {
  const rowPath = roleFieldPath(row.role);
  const run = (next: GigPresetBody) => void write(next, rowPath).catch(() => {});
  const effectiveName = row.cli.own ?? row.cli.applies;
  const models = modelsByCli.get(effectiveName) ?? [];
  const showEffort = efforts?.length !== 0 || row.effort.own !== null;
  const change = (field: RoleField) => (value: string | null) => run(withRoleField(body, row.role, field, value));
  const overridden = row.cli.own !== null || row.model.own !== null || row.effort.own !== null;
  return (
    <>
      <tr data-testid={`role-row-${row.role}`} className="border-b border-border/40 align-top">
        <td className="py-1.5 pr-2 text-text-primary whitespace-nowrap">{row.role}</td>
        <td className="py-1.5 pr-2">
          <RoleSelect
            selectRef={cliRef}
            label={`${row.role} CLI`}
            cell={row.cli}
            options={clis.map((c) => c.name)}
            disabled={disabled}
            onChange={change(ROLE_FIELDS.CLI)}
          />
          <div><TextSettingError error={errorAt(roleFieldPath(row.role, ROLE_FIELDS.CLI))} /></div>
        </td>
        <td className="py-1.5 pr-2">
          <RoleModelCell
            role={row.role}
            cell={row.model}
            models={models}
            busy={disabled}
            pick={change(ROLE_FIELDS.MODEL)}
            commit={(v) => write(withRoleField(body, row.role, ROLE_FIELDS.MODEL, v), rowPath)}
          />
          <div>
            <TextSettingError error={errorAt(roleFieldPath(row.role, ROLE_FIELDS.MODEL)) || errorAt(rowPath)} />
          </div>
        </td>
        <td className="py-1.5 pr-2">
          {showEffort ? (
            <RoleSelect
              label={`${row.role} effort`}
              cell={row.effort}
              options={efforts ?? []}
              disabled={disabled}
              onChange={change(ROLE_FIELDS.EFFORT)}
            />
          ) : (
            <span role="img" aria-label={NO_EFFORT_TITLE} title={NO_EFFORT_TITLE} className="text-text-secondary">—</span>
          )}
          <div><TextSettingError error={errorAt(roleFieldPath(row.role, ROLE_FIELDS.EFFORT))} /></div>
        </td>
        <td className="py-1.5 whitespace-nowrap">
          {overridden && !disabled && (
            <ResetLink label={`Reset ${row.role}`} busy={disabled} onReset={() => run(withoutRole(body, row.role))} />
          )}
        </td>
      </tr>
    </>
  );
}

function UnknownRoleChoice({
  role, targets, choices, disabled, onChoose,
}: {
  role: string;
  targets: readonly RoleRowModel[];
  choices: ReadonlyMap<string, UnknownRoleResolution>;
  disabled: boolean;
  onChoose: (role: string, choice: UnknownRoleResolution | undefined) => void;
}) {
  const choice = choices.get(role);
  const claimed = new Set([...choices].flatMap(([name, resolution]) =>
    name !== role && resolution.action === ROLE_RESOLUTION.MOVE ? [resolution.to] : [],
  ));
  const select = (value: string) => {
    if (value === CHOOSE_ROLE_ACTION) onChoose(role, undefined);
    else if (value === REMOVE_ROLE_ACTION) onChoose(role, { action: ROLE_RESOLUTION.REMOVE });
    else onChoose(role, { action: ROLE_RESOLUTION.MOVE, to: value });
  };
  return (
    <select
      aria-label={`What to do with ${role}`}
      value={choice?.action === ROLE_RESOLUTION.MOVE ? choice.to : choice ? REMOVE_ROLE_ACTION : CHOOSE_ROLE_ACTION}
      disabled={disabled}
      onChange={(e) => select(e.target.value)}
      className={`${roleSelectBase} w-36 min-[720px]:w-48 max-w-full disabled:opacity-40`}
    >
      <option value={CHOOSE_ROLE_ACTION}>Choose…</option>
      <option value={REMOVE_ROLE_ACTION}>Remove</option>
      {targets.map(({ role: target, cli, model, effort }) => (
        <option key={target} value={target} disabled={claimed.has(target)}>
          Move to {target}{cli.own || model.own || effort.own ? " (replaces its settings)" : ""}
        </option>
      ))}
    </select>
  );
}

function UnknownRoleRowView({
  row, errorAt, children,
}: {
  row: UnknownRoleRow;
  errorAt: (field: string) => string;
  children: React.ReactNode;
}) {
  const error = [undefined, ...Object.values(ROLE_FIELDS)]
    .map((setting) => errorAt(roleFieldPath(row.role, setting))).find(Boolean) ?? "";
  return (
    <tr data-testid={`unknown-role-row-${row.role}`} className="border-b border-border/40 align-top">
      <th scope="row" className="py-1.5 pr-2 text-left font-normal text-text-primary">
        <div className="max-w-36 min-[720px]:max-w-48 [overflow-wrap:anywhere]">
          <div>{row.role} (unknown)</div>
          {children && <div className="mt-1">{children}</div>}
          <TextSettingError error={error} />
        </div>
      </th>
      {Object.values(ROLE_FIELDS).map((field) => (
        <td key={field} className="py-1.5 pr-2">
          <div className="max-w-48 min-[720px]:max-w-none [overflow-wrap:anywhere]">
            {row[field] ?? <span role="img" aria-label={UNSET_ROLE_VALUE} className="text-text-secondary">—</span>}
          </div>
        </td>
      ))}
      <td />
    </tr>
  );
}

export function RoleTable({
  rows,
  unknownRows,
  options,
  clis,
  modelsByCli,
  body,
  write,
  errorAt,
  disabled,
  readOnly,
  title,
  hint,
}: {
  rows: RoleRowModel[];
  unknownRows: UnknownRoleRow[];
  options?: GigPresetDefinition["options"];
  clis: readonly GigCli[];
  modelsByCli: ReadonlyMap<string, readonly GigModel[]>;
  body: GigPresetBody;
  write: (body: GigPresetBody, sendingField: string) => Promise<void>;
  errorAt: (field: string) => string;
  disabled: boolean;
  readOnly: boolean;
  title: string;
  hint: React.ReactNode;
}) {
  const [choices, setChoices] = useState<ReadonlyMap<string, UnknownRoleResolution>>(() => new Map());
  const [repairFocus, setRepairFocus] = useState<{ role: string | undefined }>();
  const cliRef = useRef<HTMLSelectElement>(null);
  const titleRef = useRef<HTMLParagraphElement>(null);
  const knownRoles = new Set(rows.map(({ role }) => role));
  const activeChoices = new Map<string, UnknownRoleResolution>();
  for (const { role } of unknownRows) {
    const choice = choices.get(role);
    if (choice && (choice.action === ROLE_RESOLUTION.REMOVE || knownRoles.has(choice.to))) {
      activeChoices.set(role, choice);
    }
  }
  // A roster refresh invalidates choices whose source or target has changed.
  if (activeChoices.size !== choices.size) setChoices(activeChoices);
  const canApply = !disabled && unknownRows.length > 0 && activeChoices.size === unknownRows.length;

  const choose = (role: string, resolution: UnknownRoleResolution | undefined) => {
    setChoices((current) => {
      const next = new Map(current);
      if (resolution) next.set(role, resolution);
      else next.delete(role);
      return next;
    });
  };

  useLayoutEffect(() => {
    if (disabled || unknownRows.length > 0 || !repairFocus) return;
    setRepairFocus(undefined);
    (cliRef.current ?? titleRef.current)?.focus();
  }, [disabled, repairFocus, unknownRows.length]);

  const apply = async () => {
    if (!canApply) return;
    const firstMove = [...activeChoices.values()].find((choice) => choice.action === ROLE_RESOLUTION.MOVE);
    setRepairFocus({ role: firstMove?.to ?? rows.at(-1)?.role });
    try {
      await write(withUnknownRolesResolved(body, activeChoices), REPAIR_FIELD);
    } catch {
      setRepairFocus(undefined);
    }
  };

  return (
    <div className="py-2.5">
      <p ref={titleRef} tabIndex={-1} className="text-xs text-text-primary">{title}</p>
      <p className="text-[10px] text-text-secondary mt-0.5 mb-1.5">{hint}</p>
      {/* The wrapper owns horizontal scroll so the table never widens the page. */}
      <div className="@container overflow-x-auto" data-testid="role-table-wrap">
        <table className="min-w-[540px] w-full text-xs">
          <thead>
            <tr className="text-left text-[10px] uppercase tracking-wider text-text-secondary border-b border-border">
              <th className="w-28 py-1 pr-2 font-medium">Role</th>
              <th className="w-36 min-w-[8rem] py-1 pr-2 font-medium">CLI</th>
              <th className="min-w-[16rem] py-1 pr-2 font-medium">Model</th>
              <th className="w-32 min-w-[7rem] py-1 pr-2 font-medium">Effort</th>
              <th className="w-14 py-1 font-medium">
                <span className="sr-only">Reset</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <RoleRow key={row.role} row={row} efforts={options?.[row.role]?.efforts} clis={clis} modelsByCli={modelsByCli} body={body} write={write} errorAt={errorAt} disabled={disabled} cliRef={repairFocus?.role === row.role ? cliRef : undefined} />
            ))}
            {unknownRows.map((row) => (
              <UnknownRoleRowView key={row.role} row={row} errorAt={errorAt}>
                {!readOnly && <UnknownRoleChoice role={row.role} targets={rows} choices={activeChoices} disabled={disabled} onChoose={choose} />}
              </UnknownRoleRowView>
            ))}
            {unknownRows.length > 0 && (
              <tr>
                <td colSpan={5} className="pt-2">
                  <div className="max-w-[100cqi] pr-2">
                    <p data-testid="unknown-roles-note" className="text-[10px] leading-relaxed text-text-secondary">
                      {UNKNOWN_ROLES_NOTE}{!readOnly && ` ${REPAIR_NOTE}`}
                    </p>
                    {!readOnly && (
                      <>
                        <button type="button" disabled={!canApply} onClick={() => void apply()} className={`${smallButtonClass} mt-1.5`}>
                          Apply
                        </button>
                        <TextSettingError error={errorAt(REPAIR_FIELD)} />
                      </>
                    )}
                  </div>
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
