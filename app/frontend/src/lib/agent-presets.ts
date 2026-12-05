import { getGigPresets, getRiffPresets, type FabAgentPreset } from "@/api/client";

/** The reserved agent-preset name: "no preset here, even the machine default". */
export const NO_AGENT_PRESET = "none";

export type MachineAgentPresetInfo = {
  presets?: FabAgentPreset[];
  machineDefault?: string;
};

export type AgentPresetSource = "set here" | "from group" | "from workspace" | "machine default" | "gig's defaults";

export type ResolvedAgentPreset = {
  name: string | undefined;
  source: AgentPresetSource;
};

export type AgentPresetChoice = {
  value: string | null;
  label: string;
  description?: string;
  hint?: string;
  group?: PresetGroup;
  checked: boolean;
};

const PRESET_GROUPS = ["Built-in", "Repo", "Custom"] as const;
type PresetGroup = (typeof PRESET_GROUPS)[number];

export function presetSourceLabel(source: string): PresetGroup {
  if (source === "shipped") return "Built-in";
  if (source === "user") return "Custom";
  return "Repo";
}

export function groupAgentPresets<T extends { source: string }>(presets: readonly T[]) {
  return PRESET_GROUPS.map((label) => ({
    label,
    presets: presets.filter((preset) => presetSourceLabel(preset.source) === label),
  })).filter((group) => group.presets.length > 0);
}

/** How long the machine-wide preset info is reused before the next read. gig's
 *  files only change when gig or the Settings tab writes them, so a short window
 *  keeps a card-open storm to one request without pinning stale values. */
const MACHINE_LIST_TTL_MS = 30_000;

let machineInfo: { at: number; promise: Promise<MachineAgentPresetInfo> } | null = null;

/** The machine-wide presets and default from one `GET /api/gig/presets` read.
 *  Never rejects — a missing gig or an unreadable list reads as no preset
 *  information, which hides every chooser. */
export function loadMachineAgentPresetInfo(): Promise<MachineAgentPresetInfo> {
  const now = Date.now();
  if (machineInfo && now - machineInfo.at < MACHINE_LIST_TTL_MS) return machineInfo.promise;
  const promise = getGigPresets()
    .then((doc): MachineAgentPresetInfo => {
      if (!doc.installed) return {};
      return {
        presets: doc.presets.map((p) => ({ name: p.name, description: p.description, source: p.source })),
        machineDefault: doc.machine_default.length > 0 ? doc.machine_default : undefined,
      };
    })
    .catch((): MachineAgentPresetInfo => ({}));
  machineInfo = { at: now, promise };
  return promise;
}

/** Forget the cached machine-wide read. The Settings editor calls it after any
 *  change so the card choosers and palette lists never serve a stale list. */
export function invalidateMachineAgentPresets(): void {
  machineInfo = null;
}

/** The machine-wide agent presets (`GET /api/gig/presets`); resolves undefined
 *  when gig is absent or cannot list. */
export async function loadMachineAgentPresets(): Promise<FabAgentPreset[] | undefined> {
  return (await loadMachineAgentPresetInfo()).presets;
}

// Repo-scoped lists the spawn dialog already fetched, keyed by `server/session`.
// A group's preset is judged against its own repo's list when one was loaded —
// a repo-defined preset is absent from the machine list.
const repoLists = new Map<string, FabAgentPreset[]>();

const repoKey = (server: string, session: string) => `${server}/${session}`;

/** Remember (or forget, when `list` is undefined) the repo-scoped list a
 *  session's spawn dialog loaded. */
export function rememberRepoAgentPresets(server: string, session: string, list: FabAgentPreset[] | undefined): void {
  if (list) repoLists.set(repoKey(server, session), list);
  else repoLists.delete(repoKey(server, session));
}

export function recallRepoAgentPresets(server: string, session: string): FabAgentPreset[] | undefined {
  return repoLists.get(repoKey(server, session));
}

export async function loadGroupAgentPresets(
  server: string,
  session: string,
): Promise<FabAgentPreset[] | undefined> {
  try {
    const flight = await getRiffPresets(server, session);
    rememberRepoAgentPresets(server, session, flight.agentPresets);
    if (flight.agentPresets) return flight.agentPresets;
  } catch {
    // Fall through to the machine list.
  }
  return loadMachineAgentPresets();
}

/** Test seam: forget every cached list. */
export function resetAgentPresetCache(): void {
  machineInfo = null;
  repoLists.clear();
}

/** How a stored preset name reads on a card. `none` is the reserved opt-out;
 *  a name missing from a known list is "unknown" (stale or hand-set); with no
 *  list to judge against, the raw name shows with no marker. */
export function describeAgentPreset(
  name: string,
  list: readonly FabAgentPreset[] | undefined,
): { label: string; unknown: boolean } {
  if (name === NO_AGENT_PRESET) return { label: "none (no preset)", unknown: false };
  if (!list) return { label: name, unknown: false };
  const unknown = !list.some((p) => p.name === name);
  return { label: unknown ? `${name} (unknown)` : name, unknown };
}

export function displayAgentPresetName(
  name: string | undefined,
  list: readonly FabAgentPreset[] | undefined,
): string {
  return name ? describeAgentPreset(name, list).label : "none";
}

/** The nearest rung that names a preset: own (tab, group or workspace), then the
 *  group's (under a tab), the workspace's, gig's machine default, gig's built-in. */
export function resolveAgentPreset({
  own,
  group,
  workspace,
  machineDefault,
}: {
  own?: string;
  group?: string;
  workspace?: string;
  machineDefault?: string;
}): ResolvedAgentPreset {
  if (own) return { name: own, source: "set here" };
  if (group) return { name: group, source: "from group" };
  if (workspace) return { name: workspace, source: "from workspace" };
  if (machineDefault) return { name: machineDefault, source: "machine default" };
  return { name: undefined, source: "gig's defaults" };
}

export function buildAgentPresetChoices({
  presets,
  own,
  inherited,
}: {
  presets: readonly FabAgentPreset[] | undefined;
  own?: string;
  inherited: ResolvedAgentPreset;
}): AgentPresetChoice[] {
  return [
    {
      value: null,
      label: "inherit",
      hint: `→ ${displayAgentPresetName(inherited.name, presets)} · ${inherited.source.replace(/^from /, "")}`,
      checked: !own,
    },
    ...groupAgentPresets(presets ?? []).flatMap(({ label: group, presets: rows }) => rows.map((preset) => ({
      value: preset.name,
      label: preset.name,
      description: preset.description?.trim() || undefined,
      group,
      checked: own === preset.name,
    }))),
    {
      value: NO_AGENT_PRESET,
      label: NO_AGENT_PRESET,
      hint: "not even the default",
      checked: own === NO_AGENT_PRESET,
    },
  ];
}
