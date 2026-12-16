import type { Page, Route } from "@playwright/test";
import type { GigCliModels } from "@/api/client";

// Browser-level `/api/gig/*` stub shared by the Agents-tab and agent-preset
// e2e specs and demos. gig owns agent presets, roles, CLIs and models; the SPA
// reaches them only through the daemon's `/api/gig/*` routes, so stubbing those
// at `page.route` guarantees no run can ever read or write a real
// `~/.config/gig/`. The stub is stateful and applies gig's own semantics: a put
// replaces the whole preset, shipped presets refuse put/rename/delete, a put
// naming an effort the CLI does not offer is refused with gig's message.
// Seeded unknown roles are returned by show but omitted from applies and
// options. Put, Duplicate and Rename refuse to save an unknown role.
// A put that omits the stale key can repair the preset.
// Rename and Delete move or clear the machine default like gig does, and
// `applies` is the flattened `extends` chain over the CLI definitions' role
// entries (what `gig who <role> --preset <name>` reports). Every write is
// recorded on `ops`; the window preset route is stubbed too and recorded on
// `windowPosts`. `installed: false` models a host without gig: the list is
// `{installed:false}` and every other route fails with a 503.

export type StubRoleSetting = { cli?: string; model?: string; effort?: string };
export type StubGigPreset = {
  description?: string;
  extends?: string;
  roles?: Record<string, StubRoleSetting>;
};

/** One write the stub saw: the path under `/api/gig/` and its JSON body. */
export type GigOp = { path: string; body: Record<string, unknown> };
/** One `POST /api/windows/<id>/agent-preset` the stub saw. */
export type WindowPresetPost = { windowId: string; server: string | null; body: { agent_preset: string | null } };

export type GigStub = {
  ops: GigOp[];
  windowPosts: WindowPresetPost[];
  modelsRequests: string[];
  failNextRefresh: (message: string) => void;
  /** The machine default right now ("" when none). */
  machineDefault: () => string;
  /** A user preset's current stored definition, or undefined. */
  userPreset: (name: string) => StubGigPreset | undefined;
  /** Makes the next write (put/duplicate/rename/delete/use) fail like a gig
   *  refusal: HTTP 400 `{error: message, field?}`, nothing changed. */
  refuseNextWrite: (message: string, field?: string) => void;
};

type CliDef = { name: string; can: { run: boolean; effort?: string[]; resume: boolean; fork: boolean; export: boolean; import: boolean; native: boolean }; roles: Record<string, { model: string; effort?: string }> };

const OFFERED = {
  claude: ["low", "medium", "high"],
  codex: ["low", "medium", "high", "xhigh"],
};

const CLIS: CliDef[] = [
  {
    name: "claude",
    can: { run: true, effort: OFFERED.claude, resume: true, fork: true, export: true, import: true, native: true },
    roles: {
      session: { model: "opus", effort: "high" },
      worker: { model: "sonnet", effort: "high" },
      review: { model: "opus", effort: "high" },
      fast: { model: "sonnet", effort: "medium" },
    },
  },
  {
    name: "codex",
    can: { run: true, effort: OFFERED.codex, resume: false, fork: true, export: true, import: true, native: false },
    roles: {
      session: { model: "gpt-6-astra", effort: "high" },
      worker: { model: "gpt-6-astra", effort: "high" },
      review: { model: "gpt-5.6-sol", effort: "xhigh" },
      fast: { model: "gpt-5.6-luna", effort: "low" },
    },
  },
  {
    name: "agy",
    can: { run: true, resume: false, fork: false, export: true, import: false, native: false },
    roles: {
      session: { model: "gemini-3.1-pro-high" },
      worker: { model: "gemini-3.1-pro-high" },
      review: { model: "gemini-3.1-pro-high" },
      fast: { model: "gemini-3.6-flash-low" },
    },
  },
  {
    name: "kimi",
    can: { run: true, resume: false, fork: false, export: true, import: false, native: false },
    roles: {
      session: { model: "kimi-3.1-pro" },
      worker: { model: "kimi-3.1-pro" },
      review: { model: "kimi-3.1-pro" },
      fast: { model: "kimi-3.1-pro" },
    },
  },
];

const SHIPPED_ROLES = ["session", "worker", "review", "fast"];

/** Shipped presets in gig's order; read-only. */
const SHIPPED: Array<[string, StubGigPreset]> = [
  ["claude", { description: "Session and workers on Claude", roles: { session: { cli: "claude" }, worker: { cli: "claude" } } }],
  ["claude-codex", { description: "Session on Claude; workers on Codex", extends: "claude", roles: { worker: { cli: "codex" } } }],
  ["claude-kimi", { description: "Session on Claude; workers on Kimi", extends: "claude", roles: { worker: { cli: "kimi" } } }],
  ["codex", { description: "Session and workers on Codex", roles: { session: { cli: "codex" }, worker: { cli: "codex" } } }],
];

/** Models as `gig models --json` reports them. kimi lists enough to exceed the
 *  SPA's searchable-list threshold. */
const MODELS: GigCliModels[] = [
  {
    cli: "claude",
    discovery: "claude",
    from: "cache",
    models: [
      { id: "opus", label: "Opus", efforts: OFFERED.claude, default: false, source: "discovered" },
      { id: "sonnet", label: "Sonnet", efforts: OFFERED.claude, default: true, source: "discovered" },
    ],
  },
  {
    cli: "codex",
    discovery: "codex",
    from: "stale-cache",
    fetched_at: "2026-12-03T08:00:00Z",
    models: [
      { id: "gpt-6-astra", label: "GPT-6 Astra", efforts: OFFERED.codex, default: true, source: "definition" },
      { id: "gpt-5.6-sol", label: "GPT-5.6 Sol", efforts: OFFERED.codex, default: false, source: "definition" },
      { id: "gpt-5.6-luna", label: "GPT-5.6 Luna", efforts: ["low", "medium", "ultra"], default: false, source: "definition" },
    ],
  },
  { cli: "agy", discovery: "none", from: "definition", models: [{ id: "gemini-3.1-pro-high", label: "Gemini 3.1 Pro", default: true, source: "definition" }] },
  {
    cli: "kimi",
    discovery: "none",
    from: "definition",
    models: [
      { id: "kimi-3.1-pro", label: "Kimi 3.1 Pro", default: true, source: "definition" },
      ...Array.from({ length: 40 }, (_, i) => ({ id: `kimi-alias-${i + 1}`, source: "definition" })),
    ],
  },
];

const NOT_INSTALLED = "gig is not installed on this host";

export const unknownRoleRefusal = (role: string, roles: readonly string[] = SHIPPED_ROLES) => ({
  error: `roles.${role}: "${role}" is not a known role (known: ${roles.join(", ")})`,
  field: `roles.${role}`,
});

/** Installs the stub (call before `page.goto`).
 *  - `userPresets` and `repoPresets` seed definitions; `machineDefault` selects a preset.
 *  - `registeredRoles` adds roles registered by a tool after the four shipped.
 *  - `onRename` / `onDelete` let a spec move its mocked tmux options the way the
 *    daemon does after gig accepts the operation.
 *  - `onWindowPreset` lets a spec update its mocked window state when the tab
 *    route is posted. */
export async function stubGig(
  page: Page,
  opts: {
    installed?: boolean;
    // The before recording runs the base SPA, which replaces its entire list from this reply.
    legacyWriteReply?: boolean;
    userPresets?: Record<string, StubGigPreset>;
    repoPresets?: Record<string, StubGigPreset>;
    machineDefault?: string;
    registeredRoles?: string[];
    onRename?: (from: string, to: string) => void;
    onDelete?: (name: string) => void;
    onWindowPreset?: (post: WindowPresetPost) => void;
  } = {},
): Promise<GigStub> {
  const user = new Map<string, StubGigPreset>(
    Object.entries(opts.userPresets ?? {}).map(([name, p]) => [name, structuredClone(p)]),
  );
  let machineDefault = opts.machineDefault ?? "";
  let refusal: { error: string; field?: string } | null = null;
  const roles = [...SHIPPED_ROLES, ...(opts.registeredRoles ?? [])];
  const ops: GigOp[] = [];
  const windowPosts: WindowPresetPost[] = [];
  const modelsRequests: string[] = [];
  let refreshError: string | undefined;
  let models = MODELS.map((entry) => entry.from === "cache"
    ? { ...entry, fetched_at: new Date().toISOString() }
    : entry);

  const shipped = (name: string) => SHIPPED.find(([n]) => n === name)?.[1];
  const repo = new Map(Object.entries(opts.repoPresets ?? {}));
  const definition = (name: string): StubGigPreset | undefined => shipped(name) ?? user.get(name) ?? repo.get(name);
  const isShipped = (name: string) => shipped(name) !== undefined;
  const sourceOf = (name: string) => isShipped(name) ? "shipped" : user.has(name) ? "user" : "repo";
  const unknownRole = (body: StubGigPreset) => Object.keys(body.roles ?? {}).find((role) => !roles.includes(role));

  /** The preset flattened through `extends`, child over parent per field. */
  const flatten = (preset: StubGigPreset): Record<string, StubRoleSetting> => {
    const parent = preset.extends ? definition(preset.extends) : undefined;
    const out: Record<string, StubRoleSetting> = parent ? flatten(parent) : {};
    for (const [role, setting] of Object.entries(preset.roles ?? {})) out[role] = { ...(out[role] ?? {}), ...setting };
    return out;
  };

  const cliDef = (name: string) => CLIS.find((c) => c.name === name);

  const resolve = (role: string, preset: StubGigPreset) => {
    const flat = flatten(preset);
    const own = flat[role] ?? {};
    const cli = own.cli ?? (role !== "session" ? flat.worker?.cli : undefined) ?? "claude";
    const def = cliDef(cli);
    const fallback = def?.roles[role] ?? (role !== "session" ? def?.roles.worker : undefined);
    return { cli, model: own.model ?? fallback?.model ?? "", effort: own.effort ?? fallback?.effort ?? "" };
  };

  const effortsFor = ({ cli, model }: ReturnType<typeof resolve>) => {
    const fromCli = cliDef(cli)?.can.effort;
    if (!fromCli?.length) return [];
    const fromModel = models.find((entry) => entry.cli === cli)?.models.find((entry) => entry.id === model);
    return [...new Set([...fromCli, ...(fromModel?.efforts ?? [])])];
  };

  const presetDocument = (name: string, preset: StubGigPreset) => {
    const resolved = roles.map((role) => [role, resolve(role, preset)] as const).filter(([, value]) => cliDef(value.cli));
    return {
      name,
      source: sourceOf(name),
      default: machineDefault === name,
      editable: sourceOf(name) === "user",
      description: preset.description ?? "",
      ...(preset.extends ? { extends: preset.extends } : {}),
      roles: structuredClone(preset.roles ?? {}),
      applies: Object.fromEntries(resolved),
      options: Object.fromEntries(resolved.map(([role, value]) => [role, { efforts: effortsFor(value) }])),
    };
  };

  const rows = () => [
    ...SHIPPED.map(([name, p]) => ({ name, source: "shipped", builtin: name === "claude", description: p.description ?? "", ...(p.extends ? { extends: p.extends } : {}), default: machineDefault === name, session: resolve("session", p) })),
    ...[...user].map(([name, p]) => ({ name, source: "user", builtin: false, description: p.description ?? "", ...(p.extends ? { extends: p.extends } : {}), default: machineDefault === name, session: resolve("session", p) })),
    ...[...repo].map(([name, p]) => ({ name, source: "repo", builtin: false, description: p.description ?? "", ...(p.extends ? { extends: p.extends } : {}), default: machineDefault === name, session: resolve("session", p) })),
  ];

  const listDocument = (warnings: string[] = []) => ({
    installed: true,
    presets: rows(),
    machine_default: machineDefault,
    roles: roles.map((name) => ({
      name,
      source: SHIPPED_ROLES.includes(name) ? "shipped" : "registered",
      by: SHIPPED_ROLES.includes(name) ? [] : ["e2e"],
      about: "",
    })),
    clis: CLIS.map((c) => ({ name: c.name, source: "shipped", can: c.can })),
    ...(warnings.length > 0 ? { warnings } : {}),
  });

  /** gig's whole-preset validation: the first refusal wins. */
  const validate = (name: string, body: StubGigPreset): { error: string; field?: string } | null => {
    if (isShipped(name)) return { error: `"${name}" is a shipped preset and cannot be overwritten` };
    if (body.extends && !definition(body.extends)) {
      return { error: `extends: preset "${body.extends}" does not exist`, field: "extends" };
    }
    const unknown = unknownRole(body);
    if (unknown !== undefined) return unknownRoleRefusal(unknown, roles);
    for (const [role, setting] of Object.entries(body.roles ?? {})) {
      if (setting.cli && !cliDef(setting.cli)) {
        return { error: `roles.${role}.cli: unknown CLI "${setting.cli}"`, field: `roles.${role}.cli` };
      }
      if (setting.effort) {
        const values = resolve(role, body);
        const offered = effortsFor(values);
        if (!offered.includes(setting.effort)) {
          const field = `roles.${role}.effort`;
          return { error: `${field}: CLI "${values.cli}" does not offer effort "${setting.effort}" (offers: ${offered.join(", ")})`, field };
        }
      }
    }
    return null;
  };

  const fail = (route: Route, status: number, message: string) => route.fulfill({ status, json: { error: message } });

  await page.route(/\/api\/gig\//, async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname.replace(/^.*\/api\/gig\//, "");
    if (opts.installed === false) {
      if (request.method() === "GET" && path === "presets") {
        await route.fulfill({ json: { installed: false } });
        return;
      }
      await fail(route, 503, NOT_INSTALLED);
      return;
    }

    if (request.method() === "GET") {
      if (path === "presets") {
        await route.fulfill({ json: listDocument() });
      } else if (path === "presets/show") {
        const name = url.searchParams.get("name") ?? "";
        const preset = definition(name);
        if (!preset) {
          await fail(route, 400, `preset "${name}" does not exist`);
          return;
        }
        await route.fulfill({ json: presetDocument(name, preset) });
      } else if (path === "models") {
        modelsRequests.push("GET");
        await route.fulfill({ json: { models, warnings: [] } });
      } else {
        await route.fallback();
      }
      return;
    }

    if (request.method() === "POST" && path === "models/refresh") {
      modelsRequests.push("POST");
      if (refreshError !== undefined) {
        const message = refreshError;
        refreshError = undefined;
        await fail(route, 400, message);
        return;
      }
      models = models.map((entry) => entry.cli === "codex"
        ? { ...entry, from: "discovered", fetched_at: new Date().toISOString() }
        : entry);
      await route.fulfill({ json: { models, warnings: ["claude: model discovery failed: service unavailable; using cached models"] } });
      return;
    }

    const body = (request.postDataJSON() ?? {}) as Record<string, unknown>;
    ops.push({ path, body });
    if (refusal !== null) {
      const problem = refusal;
      refusal = null;
      await route.fulfill({ status: 400, json: problem });
      return;
    }
    const warnings: string[] = [];
    let written: ReturnType<typeof presetDocument> | undefined;
    if (path === "presets/put") {
      const name = String(body.name);
      const preset = structuredClone(body.preset ?? {}) as StubGigPreset;
      const problem = validate(name, preset);
      if (problem) {
        await route.fulfill({ status: 400, json: problem });
        return;
      }
      user.set(name, preset);
      written = presetDocument(name, preset);
    } else if (path === "presets/duplicate") {
      const from = String(body.from);
      const to = String(body.to);
      const source = definition(from);
      if (!source) {
        await fail(route, 400, `preset "${from}" does not exist`);
        return;
      }
      if (definition(to)) {
        await fail(route, 400, `preset "${to}" already exists`);
        return;
      }
      const unknown = unknownRole(source);
      if (unknown !== undefined) {
        await route.fulfill({ status: 400, json: unknownRoleRefusal(unknown, roles) });
        return;
      }
      const copy = structuredClone(source);
      if (body.description) copy.description = String(body.description);
      user.set(to, copy);
      written = presetDocument(to, copy);
    } else if (path === "presets/rename") {
      const from = String(body.from);
      const to = String(body.to);
      if (isShipped(from)) {
        await fail(route, 400, `"${from}" is a shipped preset and cannot be renamed`);
        return;
      }
      const moved = user.get(from);
      if (!moved || definition(to)) {
        await fail(route, 400, moved ? `preset "${to}" already exists` : `preset "${from}" does not exist`);
        return;
      }
      const unknown = unknownRole(moved);
      if (unknown !== undefined) {
        await route.fulfill({ status: 400, json: unknownRoleRefusal(unknown, roles) });
        return;
      }
      user.delete(from);
      user.set(to, moved);
      for (const p of user.values()) if (p.extends === from) p.extends = to;
      if (machineDefault === from) {
        machineDefault = to;
        warnings.push(`machine default "${from}" repointed to "${to}"`);
      }
      written = presetDocument(to, moved);
      opts.onRename?.(from, to);
    } else if (path === "presets/delete") {
      const name = String(body.name);
      if (isShipped(name)) {
        await fail(route, 400, `"${name}" is a shipped preset and cannot be removed`);
        return;
      }
      if (!user.delete(name)) {
        await fail(route, 400, `preset "${name}" does not exist`);
        return;
      }
      if (machineDefault === name) {
        machineDefault = "";
        warnings.push(`machine default "${name}" cleared`);
      }
      opts.onDelete?.(name);
    } else if (path === "presets/use") {
      const name = body.name;
      if (name === null) {
        machineDefault = "";
      } else if (typeof name === "string" && definition(name)) {
        machineDefault = name;
      } else {
        await fail(route, 400, `preset "${String(name)}" does not exist`);
        return;
      }
    } else {
      await route.fallback();
      return;
    }
    await route.fulfill({ json: opts.legacyWriteReply ? listDocument(warnings) : {
      presets: rows(),
      machine_default: machineDefault,
      ...(written && { preset: written }),
      ...(warnings.length > 0 && { warnings }),
    } });
  });

  await page.route("**/api/windows/*/agent-preset*", async (route) => {
    const url = new URL(route.request().url());
    const windowId = decodeURIComponent(url.pathname.split("/")[3] ?? "");
    const post: WindowPresetPost = {
      windowId,
      server: url.searchParams.get("server"),
      body: route.request().postDataJSON() as { agent_preset: string | null },
    };
    windowPosts.push(post);
    opts.onWindowPreset?.(post);
    await route.fulfill({ json: { ok: true } });
  });

  return {
    ops,
    windowPosts,
    modelsRequests,
    failNextRefresh: (message) => { refreshError = message; },
    machineDefault: () => machineDefault,
    userPreset: (name) => (user.has(name) ? structuredClone(user.get(name)) : undefined),
    refuseNextWrite: (message, field) => {
      refusal = { error: message, field };
    },
  };
}
