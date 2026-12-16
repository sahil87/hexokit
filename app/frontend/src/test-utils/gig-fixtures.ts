import type {
  FabConfigDocument,
  FabField,
  GigCli,
  GigModelsDocument,
  GigPresetDefinition,
  GigPresetRow,
  GigPresetWrite,
  GigPresetsDocument,
  GigRole,
} from "@/api/client";

/** Canned gig documents for the Settings > Agents tests: the four shipped
 *  roles plus one registered, three CLIs (one without an effort setting), the
 *  shipped and user presets, and fab's dispatch document. */

export type GigDoc = Extract<GigPresetsDocument, { installed: true }>;

export const GIG_ROLES: GigRole[] = [
  { name: "session", source: "shipped", by: [], about: "who you talk to" },
  { name: "worker", source: "shipped", by: [], about: "who does the work" },
  { name: "review", source: "shipped", by: [], about: "who checks the work" },
  { name: "fast", source: "shipped", by: [], about: "who does the small stuff" },
  { name: "triage", source: "registered", by: ["hexokit"], about: "sorts incoming work" },
];

export const GIG_CLIS: GigCli[] = [
  { name: "claude", source: "shipped", can: { run: true, effort: ["low", "medium", "high", "xhigh"], resume: true, fork: true, export: true, import: true, native: true } },
  { name: "codex", source: "shipped", can: { run: true, effort: ["low", "medium", "high", "xhigh"], resume: false, fork: true, export: true, import: true, native: false } },
  { name: "kimi", source: "shipped", can: { run: true, resume: false, fork: false, export: true, import: false, native: false } },
];

export const GIG_MODELS: GigModelsDocument = {
  models: [
    {
      cli: "claude",
      discovery: "claude",
      from: "cache",
      fetched_at: "2026-12-04T10:00:00Z",
      models: [
        { id: "claude-opus-5-5", label: "Opus 5.5", efforts: ["low", "high"], default: true, source: "discovered" },
        { id: "claude-sonnet-5-5", label: "Sonnet 5.5", efforts: ["low", "medium", "high"], source: "discovered" },
      ],
    },
    {
      cli: "codex",
      discovery: "codex",
      from: "stale-cache",
      fetched_at: "2026-12-03T08:00:00Z",
      models: [{ id: "gpt-5.6-sol", label: "GPT 5.6 Sol", efforts: ["high", "xhigh"], default: true, source: "discovered" }],
    },
    { cli: "kimi", from: "definition", models: [{ id: "kimi-3.1-pro", label: "Kimi 3.1 Pro", source: "definition" }] },
  ],
};

export const CLAUDE_ROW: GigPresetRow = { name: "claude", source: "shipped", description: "All roles on Claude", default: false, builtin: true };
export const CLAUDE_CODEX_ROW: GigPresetRow = {
  name: "claude-codex",
  source: "shipped",
  description: "Claude session, Codex workers",
  extends: "claude",
  default: false,
};
export const NIGHT_SHIFT_ROW: GigPresetRow = { name: "night-shift", source: "user", description: "Overnight", extends: "claude", default: false };
export const SOLO_ROW: GigPresetRow = { name: "solo", source: "user", description: "Just a description", default: false };
export const LEGACY_PRESET_ROW: GigPresetRow = {
  name: "legacy-preset",
  source: "user",
  description: "Kimi for small work",
  extends: "claude",
  default: false,
};
export const SAVED_KIMI_MODEL = "openrouter/moonshotai/kimi-k3.1-pro";

/** The list gig answers with `machineDefault` marked, in gig's order. */
export function gigDoc(over: Partial<GigDoc> & { machineDefault?: string } = {}): GigDoc {
  const { machineDefault = "night-shift", presets, ...rest } = over;
  const rows = presets ?? [CLAUDE_ROW, CLAUDE_CODEX_ROW, NIGHT_SHIFT_ROW];
  return {
    installed: true,
    presets: rows.map((p) => ({ ...p, default: p.name === machineDefault })),
    machine_default: machineDefault,
    roles: GIG_ROLES,
    clis: GIG_CLIS,
    ...rest,
  };
}

export function gigWrite(over: Parameters<typeof gigDoc>[0] = {}, preset?: GigPresetDefinition): GigPresetWrite {
  const { presets, machine_default, warnings } = gigDoc(over);
  return { presets, machine_default, ...(preset && { preset }), ...(warnings && { warnings }) };
}

const CLAUDE_OPTIONS = Object.fromEntries(GIG_ROLES.map(({ name }) => [name, { efforts: ["low", "medium", "high", "xhigh"] }]));
const CODEX_OPTIONS = { efforts: ["low", "medium", "high", "xhigh", "ultra"] };

const APPLIES = {
  session: { cli: "claude", model: "claude-opus-5-5", effort: "high" },
  worker: { cli: "claude", model: "claude-sonnet-5-5", effort: "high" },
  review: { cli: "claude", model: "claude-opus-5-5", effort: "high" },
  fast: { cli: "claude", model: "claude-sonnet-5-5", effort: "medium" },
  triage: { cli: "claude", model: "claude-sonnet-5-5", effort: "high" },
};

/** What gig returns in the preset document for each fixture. */
export const DEFINITIONS: Record<string, GigPresetDefinition> = {
  claude: {
    name: "claude",
    source: "shipped",
    editable: false,
    default: false,
    description: "All roles on Claude",
    roles: { session: { cli: "claude" }, worker: { cli: "claude" } },
    applies: APPLIES,
    options: CLAUDE_OPTIONS,
  },
  "claude-codex": {
    name: "claude-codex",
    source: "shipped",
    editable: false,
    default: false,
    description: "Claude session, Codex workers",
    extends: "claude",
    roles: { worker: { cli: "codex" } },
    options: { ...CLAUDE_OPTIONS, worker: CODEX_OPTIONS },
    applies: { ...APPLIES, worker: { cli: "codex", model: "gpt-5.6-sol", effort: "high" } },
  },
  "night-shift": {
    name: "night-shift",
    source: "user",
    editable: true,
    default: true,
    description: "Overnight",
    extends: "claude",
    roles: { review: { cli: "codex", effort: "xhigh" }, worker: { cli: "codex" } },
    options: { ...CLAUDE_OPTIONS, worker: CODEX_OPTIONS, review: CODEX_OPTIONS },
    applies: {
      ...APPLIES,
      worker: { cli: "codex", model: "gpt-5.6-sol", effort: "high" },
      review: { cli: "codex", model: "gpt-5.6-sol", effort: "xhigh" },
    },
  },
  solo: { name: "solo", source: "user", default: false, description: "Just a description", roles: {}, editable: true, applies: APPLIES, options: CLAUDE_OPTIONS },
  [LEGACY_PRESET_ROW.name]: {
    ...LEGACY_PRESET_ROW,
    editable: true,
    roles: { worker: { cli: "codex" }, fast: { cli: "codex", effort: "low" }, quick: { cli: "kimi", model: SAVED_KIMI_MODEL } },
    options: { ...CLAUDE_OPTIONS, worker: CODEX_OPTIONS, fast: CODEX_OPTIONS },
    applies: {
      ...APPLIES,
      worker: { cli: "codex", model: "gpt-5.6-sol", effort: "high" },
      fast: { cli: "codex", model: "gpt-5.6-luna", effort: "low" },
    },
  },
};

export const FAB_SYSTEM_PATH = "/home/u/.fab-kit/config.yaml";

export type FabDoc = Extract<FabConfigDocument, { installed: true }>;

export const fabField = (value: FabField["value"], origin: FabField["origin"], extra: Partial<FabField> = {}): FabField => ({
  value,
  origin,
  ...(origin === "system" ? { originDetail: FAB_SYSTEM_PATH } : {}),
  ...extra,
});

/** fab's dispatch-only document. */
export function fabDoc(over: Partial<FabDoc> = {}): FabDoc {
  return {
    installed: true,
    systemPath: FAB_SYSTEM_PATH,
    fields: {
      "dispatch.mode": fabField("pane", "default"),
      "dispatch.column_width": fabField(45, "default"),
      "dispatch.min_cols": fabField(50, "default"),
      "dispatch.min_rows": fabField(20, "default"),
      "dispatch.reap_done": fabField(true, "default"),
    },
    ...over,
  };
}
