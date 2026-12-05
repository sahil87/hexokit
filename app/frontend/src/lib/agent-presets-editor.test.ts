import { describe, it, expect } from "vitest";
import type { GigPresetDefinition, GigRole, ServerInfo } from "@/api/client";
import type { ProjectSession } from "@/types";
import {
  MSG_NAME_CHARS,
  MSG_NAME_REQUIRED,
  MSG_NAME_RESERVED,
  duplicateName,
  editorField,
  roleFieldPath,
  ROLE_FIELDS,
  ROLE_RESOLUTION,
  isReadOnlyPreset,
  isEditablePresetRow,
  presetBody,
  presetNameError,
  presetUsage,
  roleRows,
  unknownRoleRows,
  uniqueName,
  usageLabels,
  withDescription,
  withExtends,
  withRoleField,
  withUnknownRolesResolved,
  type UnknownRoleResolution,
} from "./agent-presets-editor";

const DEFINITION: GigPresetDefinition = {
  name: "night-shift",
  source: "user",
  default: false,
  editable: true,
  options: {},
  description: "Overnight",
  extends: "claude",
  roles: { review: { cli: "codex", effort: "xhigh" }, worker: { model: "gpt-6" } },
  applies: {
    session: { cli: "claude", model: "opus", effort: "high" },
    worker: { cli: "claude", model: "gpt-6", effort: "high" },
    review: { cli: "codex", model: "gpt-5.6-sol", effort: "xhigh" },
  },
};

const ROLES: GigRole[] = [
  { name: "session", source: "shipped", by: [], about: "" },
  { name: "worker", source: "shipped", by: [], about: "" },
  { name: "review", source: "shipped", by: [], about: "" },
  { name: "triage", source: "registered", by: ["hexokit"], about: "" },
];

describe("presetNameError", () => {
  const taken = ["claude", "night-shift"];
  it.each([
    ["", MSG_NAME_REQUIRED],
    ["night shift", MSG_NAME_CHARS],
    ["-x", MSG_NAME_CHARS],
    ["a.b", MSG_NAME_CHARS],
    ["x".repeat(65), MSG_NAME_CHARS],
    ["none", MSG_NAME_RESERVED],
    ["claude", "A preset named claude already exists."],
  ])("%j → %s", (name, want) => {
    expect(presetNameError(name, taken)).toBe(want);
  });
  it("accepts identifiers, mixed case and a leading underscore", () => {
    for (const name of ["late-shift", "Late_Shift2", "_x", "x".repeat(64)]) expect(presetNameError(name, taken)).toBe("");
  });
});

describe("unique names", () => {
  it("returns the base while free, then numbers from 2", () => {
    expect(uniqueName("a", ["b"])).toBe("a");
    expect(uniqueName("a", ["a"])).toBe("a-2");
    expect(uniqueName("a", ["a", "a-2", "a-3"])).toBe("a-4");
  });
  it("makes the duplicate name <name>-copy, then -copy-2", () => {
    expect(duplicateName("claude", ["claude"])).toBe("claude-copy");
    expect(duplicateName("claude", ["claude", "claude-copy"])).toBe("claude-copy-2");
  });
});

describe("usage", () => {
  const servers: ServerInfo[] = [{ name: "default", sessionCount: 1, agent_preset: "night-shift" } as ServerInfo, { name: "work", sessionCount: 0 } as ServerInfo];
  const sessions = new Map<string, ProjectSession[]>([
    [
      "default",
      [
        {
          name: "hexokit",
          agent_preset: "night-shift",
          windows: [
            { windowId: "@1", name: "main", agentPreset: "night-shift" },
            { windowId: "@2", name: "side", agentPreset: "claude" },
            { windowId: "@3", name: "plain" },
          ],
        } as ProjectSession,
        { name: "other", windows: [] } as unknown as ProjectSession,
      ],
    ],
    ["work", [{ name: "api", agent_preset: "claude", windows: [{ windowId: "@9", name: "srv", agentPreset: "claude" }] } as ProjectSession]],
  ]);
  it("lists the machine default, then workspaces, groups and tabs", () => {
    expect(usageLabels(presetUsage("night-shift", "night-shift", servers, sessions))).toEqual([
      "the machine default",
      "workspace default",
      "group hexokit",
      "tab main",
    ]);
    expect(usageLabels(presetUsage("claude", "", servers, sessions))).toEqual(["group api", "tab side", "tab srv"]);
    expect(usageLabels(presetUsage("nobody", "", servers, sessions))).toEqual([]);
  });
  it("counts a tab-only binding as used", () => {
    const tabOnly = new Map<string, ProjectSession[]>([["default", [{ name: "g", windows: [{ windowId: "@1", name: "t", agentPreset: "solo" }] } as ProjectSession]]]);
    expect(usageLabels(presetUsage("solo", "", [], tabOnly))).toEqual(["tab t"]);
  });
});

describe("whole-preset body", () => {
  it("presetBody is the definition's description, extends and roles — nothing else", () => {
    expect(presetBody(DEFINITION)).toEqual({
      description: "Overnight",
      extends: "claude",
      roles: { review: { cli: "codex", effort: "xhigh" }, worker: { model: "gpt-6" } },
    });
    expect(presetBody({ name: "x", source: "user", default: false, editable: true, roles: {}, applies: {}, options: {} })).toEqual({});
  });

  it("withRoleField changes exactly one field and leaves the rest of the preset untouched", () => {
    const next = withRoleField(presetBody(DEFINITION), "review", "effort", "low");
    expect(next).toEqual({
      description: "Overnight",
      extends: "claude",
      roles: { review: { cli: "codex", effort: "low" }, worker: { model: "gpt-6" } },
    });
  });

  it("withRoleField creates the role entry when the role was unset", () => {
    expect(withRoleField(presetBody(DEFINITION), "fast", "cli", "kimi").roles).toMatchObject({ fast: { cli: "kimi" } });
  });

  it("withRoleField null removes the field and drops a role left with none (reset)", () => {
    const body = withRoleField(withRoleField(presetBody(DEFINITION), "review", "effort", null), "review", "cli", null);
    expect(body.roles).toEqual({ worker: { model: "gpt-6" } });
    expect(withRoleField({ description: "d", roles: { worker: { cli: "codex" } } }, "worker", "cli", null)).toEqual({ description: "d" });
  });

  it("withDescription and withExtends replace just that key; an empty extends removes it", () => {
    expect(withDescription(presetBody(DEFINITION), "New text").description).toBe("New text");
    expect(withDescription(presetBody(DEFINITION), "New text").extends).toBe("claude");
    expect(withExtends(presetBody(DEFINITION), "codex").extends).toBe("codex");
    expect("extends" in withExtends(presetBody(DEFINITION), "")).toBe(false);
  });

  it("never mutates its input", () => {
    const body = presetBody(DEFINITION);
    withRoleField(body, "review", "cli", "kimi");
    expect(body.roles?.review).toEqual({ cli: "codex", effort: "xhigh" });
  });
});

describe("roleRows", () => {
  it("follows gig's role order and pairs each field's own value with what applies", () => {
    const rows = roleRows(ROLES, DEFINITION);
    expect(rows.map((r) => r.role)).toEqual(["session", "worker", "review", "triage"]);
    const review = rows.find((r) => r.role === "review")!;
    expect(review.cli).toEqual({ own: "codex", applies: "codex" });
    expect(review.model).toEqual({ own: null, applies: "gpt-5.6-sol" });
    expect(review.effort).toEqual({ own: "xhigh", applies: "xhigh" });
  });
  it("a role gig could not resolve has no applies values", () => {
    const triage = roleRows(ROLES, DEFINITION).find((r) => r.role === "triage")!;
    expect(triage.cli).toEqual({ own: null, applies: "" });
    expect(triage.model).toEqual({ own: null, applies: "" });
  });
  it("lists the roles before the definition arrives with nothing set", () => {
    expect(roleRows(ROLES, undefined).every((r) => r.cli.own === null && r.cli.applies === "")).toBe(true);
  });
});

describe("role field paths", () => {
  it.each([
    [undefined, "roles.review"],
    [ROLE_FIELDS.CLI, "roles.review.cli"],
    [ROLE_FIELDS.MODEL, "roles.review.model"],
    [ROLE_FIELDS.EFFORT, "roles.review.effort"],
  ])("round-trips %s through gig's field path", (setting, path) => {
    const field = roleFieldPath("review", setting);
    expect(field).toBe(path);
    expect(editorField(field, ["review"])).toBe(path);
  });

  it.each([undefined, ...Object.values(ROLE_FIELDS)])("routes an unknown role's %s path only when it has a row", (setting) => {
    const field = roleFieldPath("retired", setting);
    expect(editorField(field, ["retired"])).toBe(field);
    expect(editorField(field, ["review"])).toBeUndefined();
  });
});

describe("unknown saved roles", () => {
  const quick = { cli: "kimi", model: "kimi-3.1-pro" };
  const definition = {
    ...DEFINITION,
    roles: { retired: { effort: "high" }, ...DEFINITION.roles, quick, empty: { model: "" } },
  };

  it("shows non-empty unlisted saved settings in document order", () => {
    expect(unknownRoleRows(ROLES, definition)).toEqual([
      { role: "retired", cli: null, model: null, effort: "high" },
      { role: "quick", ...quick, effort: null },
    ]);
    expect(unknownRoleRows(ROLES, undefined)).toEqual([]);
  });

  it("removes only the chosen key and omits an empty roles map", () => {
    const resolutions = new Map([["quick", { action: ROLE_RESOLUTION.REMOVE }]]);
    expect(withUnknownRolesResolved(presetBody(definition), resolutions)).toEqual({
      ...presetBody(DEFINITION),
      roles: { retired: { effort: "high" }, ...DEFINITION.roles },
    });
    expect(withUnknownRolesResolved({ roles: { quick } }, resolutions)).toEqual({});
  });

  it("resolves several keys in one body and replaces the target without mutating the input", () => {
    const body = presetBody(definition);
    const resolutions = new Map<string, UnknownRoleResolution>([
      ["quick", { action: ROLE_RESOLUTION.MOVE, to: "review" }],
      ["retired", { action: ROLE_RESOLUTION.REMOVE }],
    ]);
    const result = withUnknownRolesResolved(body, resolutions);
    expect(result).toEqual({
      ...presetBody(DEFINITION),
      roles: { review: quick, worker: DEFINITION.roles.worker },
    });
    expect(body).toEqual(presetBody(definition));
    expect(result.roles?.review).not.toBe(body.roles?.quick);
  });

  it("uses saved role order if two choices target the same role", () => {
    const resolutions = new Map<string, UnknownRoleResolution>([
      ["quick", { action: ROLE_RESOLUTION.MOVE, to: "review" }],
      ["retired", { action: ROLE_RESOLUTION.MOVE, to: "review" }],
    ]);
    expect(withUnknownRolesResolved(presetBody(definition), resolutions).roles?.review).toEqual(quick);
  });

  it("preserves a saved role whose name matches an object prototype property", () => {
    const saved = { ...definition, roles: { ["__proto__"]: quick } };
    expect(unknownRoleRows(ROLES, saved)).toEqual([{ role: "__proto__", ...quick, effort: null }]);
    expect(Object.keys(presetBody(saved).roles ?? {})).toEqual(["__proto__"]);
  });
});

describe("preset editability", () => {
  it("honors editable on a definition regardless of its source", () => {
    const editable = { ...DEFINITION, source: "shipped", editable: true };
    const readOnly = { ...DEFINITION, source: "user", editable: false };
    expect(isReadOnlyPreset(editable)).toBe(false);
    expect(isReadOnlyPreset(readOnly)).toBe(true);
  });

  it("only considers user list rows editable", () => {
    expect(isEditablePresetRow({ source: "user" })).toBe(true);
    expect(isEditablePresetRow({ source: "shipped" })).toBe(false);
    expect(isEditablePresetRow({ source: "repo" })).toBe(false);
  });
});
