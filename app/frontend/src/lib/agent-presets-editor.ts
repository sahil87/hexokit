import type { GigPresetBody, GigPresetDefinition, GigRole, GigRoleSetting, ServerInfo } from "@/api/client";
import type { ProjectSession } from "@/types";

/** Pure rules behind the Settings > Agents preset editor: name checks, the
 *  whole-preset body every edit re-sends, the role-table rows, and where a
 *  preset is used. */

export const PRESET_NONE = "none";
export const PRESET_NAME_MAX = 64;
const PRESET_NAME_PATTERN = /^[a-zA-Z0-9_][a-zA-Z0-9_-]*$/;
const COPY_SUFFIX = "-copy";
const EDITABLE_SOURCE = "user";

export const MSG_NAME_REQUIRED = "Give the preset a name.";
export const MSG_NAME_CHARS = "Use letters, digits, - and _ only; no spaces.";
export const MSG_NAME_RESERVED = `"${PRESET_NONE}" is reserved; it means no preset.`;
export const MSG_DESCRIPTION_REQUIRED = "Add a one-line description; it is shown wherever the preset is picked.";

export const nameTakenMessage = (name: string) => `A preset named ${name} already exists.`;

/** The reason a name cannot be used, or "" when it can. `taken` is every listed
 *  preset name (built-in, repo or custom). */
export function presetNameError(name: string, taken: readonly string[]): string {
  if (name === "") return MSG_NAME_REQUIRED;
  if (name.length > PRESET_NAME_MAX || !PRESET_NAME_PATTERN.test(name)) return MSG_NAME_CHARS;
  if (name === PRESET_NONE) return MSG_NAME_RESERVED;
  if (taken.includes(name)) return nameTakenMessage(name);
  return "";
}

/** `base`, else `base-2`, `base-3`, … — the first not in `taken`. */
export function uniqueName(base: string, taken: readonly string[]): string {
  if (!taken.includes(base)) return base;
  for (let n = 2; ; n++) {
    const candidate = `${base}-${n}`;
    if (!taken.includes(candidate)) return candidate;
  }
}

export const duplicateName = (source: string, taken: readonly string[]) => uniqueName(`${source}${COPY_SUFFIX}`, taken);

export const isReadOnlyPreset = (preset: { editable: boolean }) => !preset.editable;

// `preset ls` rows carry no `editable` field.
export const isEditablePresetRow = (preset: { source: string }) => preset.source === EDITABLE_SOURCE;

// ---- gig refusal fields ----

export const PRESET_FIELDS = { DESCRIPTION: "description", EXTENDS: "extends" } as const;
export const ROLE_FIELD_PREFIX = "roles.";
export const ROLE_FIELDS = { CLI: "cli", MODEL: "model", EFFORT: "effort" } as const;
export type RoleField = keyof GigRoleSetting;
const ROLE_FIELD_NAMES = Object.values(ROLE_FIELDS);

export function roleFieldPath(role: string, setting?: RoleField): string {
  const row = `${ROLE_FIELD_PREFIX}${role}`;
  return setting ? `${row}.${setting}` : row;
}

/** Resolve to a visible editor field. Other refusals use the sending row. */
export function editorField(field: string | undefined, roleNames: readonly string[]): string | undefined {
  if (field === PRESET_FIELDS.DESCRIPTION || field === PRESET_FIELDS.EXTENDS) return field;
  if (!field?.startsWith(ROLE_FIELD_PREFIX)) return undefined;
  const matchesRole = roleNames.some((name) =>
    field === roleFieldPath(name) || ROLE_FIELD_NAMES.some((setting) => field === roleFieldPath(name, setting)),
  );
  return matchesRole ? field : undefined;
}

// ---- the whole-preset body ----

function nonEmptyRoles(roles: Record<string, GigRoleSetting> | undefined): Record<string, GigRoleSetting> {
  const entries: [string, GigRoleSetting][] = [];
  for (const [role, setting] of Object.entries(roles ?? {})) {
    const kept: GigRoleSetting = {};
    for (const field of ROLE_FIELD_NAMES) {
      const value = setting[field];
      if (value) kept[field] = value;
    }
    if (Object.keys(kept).length > 0) entries.push([role, kept]);
  }
  return Object.fromEntries(entries);
}

/** What `gig preset put` takes for an existing definition: description,
 *  extends and roles only, empties dropped. */
export function presetBody(def: GigPresetDefinition): GigPresetBody {
  const body: GigPresetBody = {};
  if (def.description) body.description = def.description;
  if (def.extends) body.extends = def.extends;
  const roles = nonEmptyRoles(def.roles);
  if (Object.keys(roles).length > 0) body.roles = roles;
  return body;
}

/** The body with a new description; empty text removes the key. */
export function withDescription(body: GigPresetBody, text: string): GigPresetBody {
  const { description: _old, ...rest } = body;
  return text === "" ? rest : { ...rest, description: text };
}

/** The body with a new parent; an empty name removes the key. */
export function withExtends(body: GigPresetBody, parent: string): GigPresetBody {
  const { extends: _old, ...rest } = body;
  return parent === "" ? rest : { ...rest, extends: parent };
}

function withRoles(body: GigPresetBody, roles: Record<string, GigRoleSetting>): GigPresetBody {
  const { roles: _old, ...rest } = body;
  return Object.keys(roles).length > 0 ? { ...rest, roles } : rest;
}

/** The body with one role field set, or (null) removed — a role left with no
 *  field is dropped. Never mutates its input. */
export function withRoleField(body: GigPresetBody, role: string, field: RoleField, value: string | null): GigPresetBody {
  const roles = nonEmptyRoles(body.roles);
  const setting: GigRoleSetting = { ...roles[role] };
  if (value === null || value === "") delete setting[field];
  else setting[field] = value;
  return withRoles(body, nonEmptyRoles({ ...roles, [role]: setting }));
}

/** The body with a whole role removed (the row's reset). */
export function withoutRole(body: GigPresetBody, role: string): GigPresetBody {
  const roles = nonEmptyRoles(body.roles);
  delete roles[role];
  return withRoles(body, roles);
}

export const ROLE_RESOLUTION = { REMOVE: "remove", MOVE: "move" } as const;
export type UnknownRoleResolution =
  | { action: typeof ROLE_RESOLUTION.REMOVE }
  | { action: typeof ROLE_RESOLUTION.MOVE; to: string };

/** Moves read from the original settings, in saved role order. */
export function withUnknownRolesResolved(
  body: GigPresetBody,
  resolutions: ReadonlyMap<string, UnknownRoleResolution>,
): GigPresetBody {
  const entries = Object.entries(nonEmptyRoles(body.roles));
  const roles = new Map(entries.filter(([role]) => !resolutions.has(role)));
  for (const [role, setting] of entries) {
    const resolution = resolutions.get(role);
    if (resolution?.action === ROLE_RESOLUTION.MOVE) roles.set(resolution.to, setting);
  }
  return withRoles(body, Object.fromEntries(roles));
}

// ---- role-table rows ----

/** One cell: the preset's own value (null when unset) and what applies. */
export type RoleCell = { own: string | null; applies: string };
export type RoleRowModel = { role: string; cli: RoleCell; model: RoleCell; effort: RoleCell };
export type UnknownRoleRow = { role: string; cli: string | null; model: string | null; effort: string | null };

/** The preset's own saved, unlisted keys that would be sent in a put. */
export function unknownRoleRows(roles: readonly GigRole[], def: GigPresetDefinition | undefined): UnknownRoleRow[] {
  const known = new Set(roles.map(({ name }) => name));
  return Object.entries(nonEmptyRoles(def?.roles))
    .filter(([name]) => !known.has(name))
    .map(([role, { cli, model, effort }]) => ({ role, cli: cli ?? null, model: model ?? null, effort: effort ?? null }));
}

/** One row per gig role, in gig's order: shipped first, then registered. A
 *  role gig could not resolve has empty `applies`. */
export function roleRows(roles: readonly GigRole[], def: GigPresetDefinition | undefined): RoleRowModel[] {
  const cell = (role: string, field: RoleField): RoleCell => ({
    own: def?.roles[role]?.[field] || null,
    applies: def?.applies[role]?.[field] ?? "",
  });
  return roles.map((r) => ({ role: r.name, cli: cell(r.name, "cli"), model: cell(r.name, "model"), effort: cell(r.name, "effort") }));
}

// ---- usage ----

type Sessions = ReadonlyMap<string, readonly ProjectSession[]>;

export type PresetUsage = {
  machineDefault: boolean;
  workspaces: string[];
  groups: string[];
  /** Window names of the tabs carrying the preset as their own. */
  tabs: string[];
};

/** Where a preset is named: the machine default, workspaces (server option),
 *  groups (session option) and tabs (window option) among the servers the
 *  client knows. */
export function presetUsage(
  name: string,
  machineDefault: string,
  servers: readonly ServerInfo[],
  sessionsByServer: Sessions,
): PresetUsage {
  const groups = new Set<string>();
  const tabs: string[] = [];
  for (const sessions of sessionsByServer.values()) {
    for (const s of sessions) {
      if (s.agent_preset === name) groups.add(s.name);
      for (const w of s.windows ?? []) if (w.agentPreset === name) tabs.push(w.name);
    }
  }
  return {
    machineDefault: machineDefault === name,
    workspaces: servers.filter((s) => s.agent_preset === name).map((s) => s.name),
    groups: [...groups],
    tabs,
  };
}

/** "the machine default", "workspace loom", "group hexokit", "tab main" — in that order. */
export function usageLabels(usage: PresetUsage): string[] {
  return [
    ...(usage.machineDefault ? ["the machine default"] : []),
    ...usage.workspaces.map((w) => `workspace ${w}`),
    ...usage.groups.map((g) => `group ${g}`),
    ...usage.tabs.map((t) => `tab ${t}`),
  ];
}
