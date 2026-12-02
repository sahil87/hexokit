import { useEffect, useId, useRef, useState } from "react";
import type { GigCli, GigModel, GigPresetBody } from "@/api/client";
import { TextSettingError, textSettingInputClass, useTextSettingDraft } from "@/components/text-setting-core";
import { ResetLink, roleSelectBase, useRowWrite } from "@/components/settings-agents-shared";
import { withRoleField, withoutRole, type RoleCell, type RoleRowModel } from "@/lib/agent-presets-editor";

/**
 * The per-role table — role · CLI · model · effort — of one preset. Each
 * control commits one whole-preset body (the editor's current body with that
 * one field changed) through `write`; an unset cell shows what applies, dimmed
 * with ↳. Model choices are the row's effective CLI's, from gig's cached list.
 */

const INHERIT_FALLBACK = "inherit";
const NO_EFFORT_TITLE = "this CLI takes no effort setting";
const MODEL_TEXT_SEPARATOR = " · ";
// Above this many models (kimi lists hundreds) the model cell is a searchable
// list instead of a native select.
const SEARCHABLE_MODEL_THRESHOLD = 30;

const roleSelectClass = `${roleSelectBase} max-w-[9rem]`;
const modelSelectClass = `${roleSelectBase} max-w-[12rem]`;

// The model list's sentinel values. Inherit is "" (an empty model is never a
// pin — gig treats it as unset); custom carries a NUL, which no model id can,
// so neither collides with a real model.
const MODEL_INHERIT = "";
const MODEL_CUSTOM = "\u0000custom";
const CUSTOM_LABEL = "Custom…";

type RoleField = "cli" | "model" | "effort";

const inheritLabel = (cell: RoleCell) => `↳ ${cell.applies || INHERIT_FALLBACK}`;

/** A closed-set select whose first option is "inherit" (→ null). A saved value
 *  the options lack stays selectable so it is never silently dropped. */
function RoleSelect({
  label,
  cell,
  options,
  disabled,
  title,
  onChange,
}: {
  label: string;
  cell: RoleCell;
  options: string[];
  disabled: boolean;
  title?: string;
  onChange: (value: string | null) => void;
}) {
  const withOwn = cell.own !== null && !options.includes(cell.own) ? [...options, cell.own] : options;
  return (
    <select
      aria-label={label}
      value={cell.own ?? ""}
      disabled={disabled}
      title={title}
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
 *  back to the list on a successful commit, an unchanged draft, or Escape. A
 *  failed commit keeps the draft and shows gig's message. */
function CustomModelInput({
  role,
  cell,
  commit,
  onDone,
}: {
  role: string;
  cell: RoleCell;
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
  const { draft, error, handleCommit, onChange } = useTextSettingDraft(value, async (trimmed) => {
    await commit(trimmed === "" ? null : trimmed);
    leave();
  });
  useEffect(() => {
    inputRef.current?.focus();
  }, []);
  const finish = () => {
    if (leaving.current) return;
    if (draft.trim() === value.trim()) leave();
    else handleCommit();
  };
  return (
    <span className="inline-flex flex-col">
      <input
        ref={inputRef}
        type="text"
        aria-label={`${role} model`}
        value={draft}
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
        className={`${textSettingInputClass} max-w-[12rem] p-1 text-xs`}
      />
      <TextSettingError error={error} />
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
    return (
      <button
        ref={triggerRef}
        type="button"
        aria-label={`${role} model`}
        aria-haspopup="listbox"
        aria-expanded={false}
        disabled={busy}
        onClick={openList}
        className={`${modelSelectClass} inline-flex items-center gap-1 text-left disabled:opacity-40 ${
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
      className="flex flex-col max-w-[16rem]"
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
        className={`${textSettingInputClass} p-1 text-xs`}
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
        {visible.map((o, i) => (
          <div
            key={`${o.kind}:${o.value}`}
            id={optionId(i)}
            role="option"
            aria-selected={i === Math.min(active, visible.length - 1)}
            onClick={() => choose(o)}
            onMouseEnter={() => setActive(i)}
            className={`px-1.5 py-1 text-xs cursor-pointer flex items-baseline gap-1.5 ${
              i === Math.min(active, visible.length - 1) ? "bg-bg-card text-text-primary" : "text-text-secondary"
            }`}
          >
            <span className="truncate">{optionName(o)}</span>
            {o.kind === "model" && o.name !== o.value && (
              <span className="text-[10px] text-text-secondary/70 truncate">{o.value}</span>
            )}
          </div>
        ))}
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
  /** List pick — goes through the row's write state. */
  pick: (value: string | null) => void;
  /** Free-text commit — rejects so the input keeps the draft and the error. */
  commit: (value: string | null) => Promise<void>;
}) {
  const [custom, setCustom] = useState(false);
  if (custom) {
    return <CustomModelInput role={role} cell={cell} commit={commit} onDone={() => setCustom(false)} />;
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

/** The efforts a row can pick: the efforts of the model the preset itself pins
 *  (when the CLI's list has them), else the CLI's own. An unknown effective
 *  CLI (its `applies` not read yet) never locks the select. */
function effortChoices(
  effectiveCli: GigCli | undefined,
  models: readonly GigModel[],
  ownModel: string | null,
): { options: string[]; takesEffort: boolean } {
  if (!effectiveCli) return { options: [], takesEffort: true };
  const pinned = ownModel === null ? undefined : models.find((m) => m.id === ownModel);
  if (pinned?.efforts && pinned.efforts.length > 0) return { options: pinned.efforts, takesEffort: true };
  const options = effectiveCli.can.effort ?? [];
  return { options, takesEffort: options.length > 0 };
}

function RoleRow({
  row,
  clis,
  modelsByCli,
  body,
  write,
  disabled,
}: {
  row: RoleRowModel;
  clis: readonly GigCli[];
  modelsByCli: ReadonlyMap<string, readonly GigModel[]>;
  /** The preset's current whole body — what each change edits and re-sends. */
  body: GigPresetBody;
  write: (body: GigPresetBody) => Promise<void>;
  /** Every control disabled, no reset link: a shipped preset or an unloaded definition. */
  disabled: boolean;
}) {
  const { error, run, busy: writing } = useRowWrite(write);
  const busy = writing || disabled;
  const effectiveName = row.cli.own ?? row.cli.applies;
  const effectiveCli = clis.find((c) => c.name === effectiveName);
  const models = modelsByCli.get(effectiveName) ?? [];
  const { options: efforts, takesEffort } = effortChoices(effectiveCli, models, row.model.own);
  const change = (field: RoleField) => (value: string | null) => void run(withRoleField(body, row.role, field, value));
  const overridden = row.cli.own !== null || row.model.own !== null || row.effort.own !== null;
  return (
    <>
      <tr data-testid={`role-row-${row.role}`} className="border-b border-border/40 align-top">
        <td className="py-1.5 pr-2 text-text-primary">{row.role}</td>
        <td className="py-1.5 pr-2">
          <RoleSelect
            label={`${row.role} CLI`}
            cell={row.cli}
            options={clis.map((c) => c.name)}
            disabled={busy}
            onChange={change("cli")}
          />
        </td>
        <td className="py-1.5 pr-2">
          <RoleModelCell
            role={row.role}
            cell={row.model}
            models={models}
            busy={busy}
            pick={change("model")}
            commit={(v) => write(withRoleField(body, row.role, "model", v))}
          />
          {/* In the row itself, so a refusal reads as that role's. */}
          <div className="max-w-[12rem]">
            <TextSettingError error={error} />
          </div>
        </td>
        <td className="py-1.5 pr-2">
          <RoleSelect
            label={`${row.role} effort`}
            cell={row.effort}
            options={efforts}
            disabled={busy || !takesEffort}
            title={takesEffort ? undefined : NO_EFFORT_TITLE}
            onChange={change("effort")}
          />
        </td>
        <td className="py-1.5">
          {overridden && !disabled && (
            <ResetLink label={`Reset ${row.role}`} busy={busy} onReset={() => void run(withoutRole(body, row.role))} />
          )}
        </td>
      </tr>
    </>
  );
}

export function RoleTable({
  rows,
  clis,
  modelsByCli,
  body,
  write,
  disabled,
  title,
  hint,
}: {
  rows: RoleRowModel[];
  clis: readonly GigCli[];
  modelsByCli: ReadonlyMap<string, readonly GigModel[]>;
  body: GigPresetBody;
  write: (body: GigPresetBody) => Promise<void>;
  disabled: boolean;
  title: string;
  hint: React.ReactNode;
}) {
  return (
    <div className="py-2.5">
      <p className="text-xs text-text-primary">{title}</p>
      <p className="text-[10px] text-text-secondary mt-0.5 mb-1.5">{hint}</p>
      {/* The wrapper owns horizontal scroll so the table never widens the page. */}
      <div className="overflow-x-auto" data-testid="role-table-wrap">
        <table className="min-w-[540px] w-full text-xs">
          <thead>
            <tr className="text-left text-[10px] uppercase tracking-wider text-text-secondary border-b border-border">
              <th className="py-1 pr-2 font-medium">Role</th>
              <th className="py-1 pr-2 font-medium">CLI</th>
              <th className="py-1 pr-2 font-medium">Model</th>
              <th className="py-1 pr-2 font-medium">Effort</th>
              <th className="py-1 font-medium">
                <span className="sr-only">Reset</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <RoleRow key={row.role} row={row} clis={clis} modelsByCli={modelsByCli} body={body} write={write} disabled={disabled} />
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
