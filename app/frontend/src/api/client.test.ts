import { describe, it, expect, beforeAll, afterAll, afterEach } from "vitest";
import { http, HttpResponse } from "msw";
import { server as mswServer } from "../../tests/msw/server";
import { resetMockSessions } from "../../tests/msw/handlers";
import {
  forkWindow,
  getWtTargets,
  getHealth,
  getOperatorNotes,
  getOpenApps,
  openInApp,
  getSessions,
  setSessionOrder,
  createSession,
  renameSession,
  killSession,
  createWindow,
  killWindow,
  fitWindow,
  renameWindow,
  sendToWindow,
  sendOperatorRequest,
  sendServerOperatorRequest,
  startOperator,
  getHopRepos,
  scanHopRepos,
  addHopRepo,
  cloneHopRepo,
  removeHopRepo,
  cloneHopWorkspace,
  ApiError,
  type GigPresetWrite,
  exportWindowChat,
  fetchCodeWorkspace,
  fetchCodeBridge,
  openFileInCode,
  fetchGuiStatus,
  launchGuiApp,
  resizeGui,
  restartGui,
  saveOpenAIMCPKey,
  restartOpenAIMCP,
  getDirectories,
  getWorktrees,
  uploadFile,
  killServer,
  createServer,
  setServerProtected,
  getThemePreference,
  setThemePreference,
  getServerColor,
  setServerColor,
  getAllServerColors,
  getAllServerFlairs,
  setServerFlair,
  getInstanceColor,
  getSSHHost,
  setSSHHost,
  getInstanceName,
  setInstanceName,
  getSettingsEntries,
  postSettings,
  setWindowColor,
  setWindowRole,
  setWindowFlair,
  setSessionFlair,
  setSessionAgentPreset,
  setServerAgentPreset,
  setWindowAgentPreset,
  getGigPresets,
  showGigPreset,
  getGigModels,
  refreshGigModels,
  putGigPreset,
  duplicateGigPreset,
  renameGigPreset,
  deleteGigPreset,
  setGigMachineDefault,
  getFabConfig,
  postFabConfig,
  spawnRiff,
  getRiffPresets,
  addWebTab,
  removeWebTab,
  selectWebTab,
  borrowLayout,
  returnLayout,
  triggerUpdate,
  triggerForceUpdate,
  triggerRestart,
  refreshStatus,
  checkForUpdates,
  getRecoveryOffers,
  restoreRecoveryServer,
  dismissRecoveryServer,
  DAEMON_SERVER,
  isInfraServer,
  compareServers,
  compareServersRanked,
  muteCron,
  editCron,
  getTailscaleStatus,
  postTailscaleLogin,
  postTailscaleLogout,
  postTailscaleRename,
  postTailscaleRetry,
  getHosts,
  addHost,
  removeHost,
  checkHosts,
  normalizeRemoteOrigin,
  probeRemoteHealth,
} from "./client";
import type { ServerInfo } from "./client";

beforeAll(() => mswServer.listen({ onUnhandledFrame: "error" }));
afterEach(() => {
  mswServer.resetHandlers();
  resetMockSessions();
});
afterAll(() => mswServer.close());

describe("API client", () => {
  it("getHealth fetches GET /api/health with hostname", async () => {
    const health = await getHealth();
    expect(health.status).toBe("ok");
    expect(health.hostname).toBe("test-host");
  });

  it("getHealth surfaces the optional sshHost field when present", async () => {
    mswServer.use(
      http.get("/api/health", () =>
        HttpResponse.json({ status: "ok", hostname: "test-host", sshHost: "devbox" }),
      ),
    );
    const health = await getHealth();
    expect(health.sshHost).toBe("devbox");
  });

  it.each([
    [undefined, "server=work", null],
    ["checkout" as const, "server=work", null],
    ["worktree" as const, "where=worktree&server=work", "worktree"],
  ])("forkWindow(where=%s) POSTs the fork endpoint with the matching query", async (where, wantQuery, wantWhere) => {
    let gotSearch = "";
    mswServer.use(
      http.post("/api/windows/:id/fork", ({ request, params }) => {
        const url = new URL(request.url);
        gotSearch = url.search;
        expect(params.id).toBe("@7");
        return HttpResponse.json({ server: "work", session: "dev", window: "w-fork", windowId: "@9" });
      }),
    );
    const res = await forkWindow("work", "@7", where);
    expect(res.windowId).toBe("@9");
    expect(gotSearch).toBe(`?${wantQuery}`);
    expect(new URLSearchParams(gotSearch).get("where")).toBe(wantWhere);
  });

  it("forkWindow(..., detached=true) appends detached=true query param", async () => {
    let gotSearch = "";
    mswServer.use(
      http.post("/api/windows/:id/fork", ({ request }) => {
        gotSearch = new URL(request.url).search;
        return HttpResponse.json({ server: "work", session: "dev", window: "w-fork", windowId: "@9" });
      }),
    );
    await forkWindow("work", "@7", "worktree", true);
    const params = new URLSearchParams(gotSearch);
    expect(params.get("where")).toBe("worktree");
    expect(params.get("detached")).toBe("true");
    expect(params.get("agent_preset")).toBeNull();
    expect(params.get("server")).toBe("work");
  });

  it("forkWindow(..., agentPreset) appends agent_preset when non-empty and returns transfer metadata", async () => {
    const searches: string[] = [];
    mswServer.use(
      http.post("/api/windows/:id/fork", ({ request }) => {
        searches.push(new URL(request.url).search);
        return HttpResponse.json({
          server: "work",
          session: "dev",
          window: "w-codex",
          windowId: "@10",
          worktreePath: "/tmp/wt",
          mode: "canonical",
          targetCli: "codex",
        });
      }),
    );
    const res = await forkWindow("work", "@7", "worktree", false, "codex");
    expect(res).toEqual({
      server: "work",
      session: "dev",
      window: "w-codex",
      windowId: "@10",
      worktreePath: "/tmp/wt",
      mode: "canonical",
      targetCli: "codex",
    });
    expect(new URLSearchParams(searches[0]).get("agent_preset")).toBe("codex");
    expect(new URLSearchParams(searches[0]).get("where")).toBe("worktree");

    await forkWindow("work", "@7", "checkout", false, "");
    expect(new URLSearchParams(searches[1]).get("agent_preset")).toBeNull();
  });

  it("getOpenApps returns the registry array", async () => {
    mswServer.use(
      http.get("/api/open-apps", () =>
        HttpResponse.json([{ id: "vscode", label: "VS Code", kind: "editor" }]),
      ),
    );
    const apps = await getOpenApps();
    expect(apps).toEqual([{ id: "vscode", label: "VS Code", kind: "editor" }]);
  });

  it("getOpenApps is fail-silent: non-200 resolves to []", async () => {
    mswServer.use(
      http.get("/api/open-apps", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
    );
    await expect(getOpenApps()).resolves.toEqual([]);
  });

  it("getOpenApps is fail-silent: non-array body resolves to []", async () => {
    mswServer.use(
      http.get("/api/open-apps", () => HttpResponse.json({ nope: true })),
    );
    await expect(getOpenApps()).resolves.toEqual([]);
  });

  it("openInApp POSTs path+app to /api/open with the server query", async () => {
    let capturedUrl = "";
    let capturedBody: unknown = null;
    mswServer.use(
      http.post("/api/open", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = await request.json();
        return HttpResponse.json({ ok: true });
      }),
    );
    const res = await openInApp("runkit", "/Users/x/code/proj", "vscode");
    expect(res.ok).toBe(true);
    expect(capturedUrl).toContain("?server=runkit");
    expect(capturedBody).toEqual({ path: "/Users/x/code/proj", app: "vscode" });
  });

  it("openInApp throws the server's error message on failure", async () => {
    mswServer.use(
      http.post("/api/open", () =>
        HttpResponse.json({ error: "unknown app" }, { status: 400 }),
      ),
    );
    await expect(openInApp("runkit", "/x", "nope")).rejects.toThrow("unknown app");
  });

  it("getSessions fetches GET /api/sessions with server query", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.get("/api/sessions", ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json([]);
      }),
    );
    await getSessions("server-B");
    expect(capturedUrl).toContain("?server=server-B");
  });

  it("createSession sends POST /api/sessions with name and cwd", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.post("/api/sessions", async ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json({ ok: true }, { status: 201 });
      }),
    );
    const result = await createSession("runkit", "my-project", "~/code/my-project");
    expect(result.ok).toBe(true);
    expect(capturedUrl).toContain("?server=runkit");
  });

  it("createSession sends POST /api/sessions with name only", async () => {
    const result = await createSession("runkit", "bare");
    expect(result.ok).toBe(true);
  });

  it("createSession sends the captured server in the query string", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.post("/api/sessions", async ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json({ ok: true }, { status: 201 });
      }),
    );
    await createSession("server-B", "foo");
    expect(capturedUrl).toMatch(/\/api\/sessions\?server=server-B$/);
  });

  it("renameSession sends POST /api/sessions/:session/rename with server query", async () => {
    let capturedUrl = "";
    let capturedBody: Record<string, string> = {};
    mswServer.use(
      http.post("/api/sessions/:session/rename", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = (await request.json()) as Record<string, string>;
        return HttpResponse.json({ ok: true });
      }),
    );
    const result = await renameSession("server-B", "foo", "bar");
    expect(result.ok).toBe(true);
    expect(capturedUrl).toMatch(/\/api\/sessions\/foo\/rename\?server=server-B$/);
    expect(capturedBody.name).toBe("bar");
  });

  it("killSession sends POST /api/sessions/:session/kill with server query", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.post("/api/sessions/:session/kill", ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json({ ok: true });
      }),
    );
    const result = await killSession("server-B", "foo");
    expect(result.ok).toBe(true);
    expect(capturedUrl).toMatch(/\/api\/sessions\/foo\/kill\?server=server-B$/);
  });

  it("createWindow posts the route, query, and provided optional fields", async () => {
    let capturedUrl = "";
    let capturedBody: Record<string, string> = {};
    mswServer.use(
      http.post("/api/sessions/:session/windows", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = (await request.json()) as Record<string, string>;
        return HttpResponse.json({ ok: true }, { status: 201 });
      }),
    );

    const result = await createWindow("server-B", "foo", "editor", "/home/user/project");
    expect(result.ok).toBe(true);
    expect(capturedUrl).toMatch(/\/api\/sessions\/foo\/windows\?server=server-B$/);
    expect(capturedBody).toEqual({ name: "editor", cwd: "/home/user/project" });
  });

  it("createWindow forwards detached=true and returns windowId", async () => {
    let capturedBody: Record<string, unknown> = {};
    mswServer.use(
      http.post("/api/sessions/:session/windows", async ({ request }) => {
        capturedBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ ok: true, windowId: "@12" }, { status: 201 });
      }),
    );

    const result = await createWindow("server-B", "foo", undefined, "/tmp", undefined, true);
    expect(result).toEqual({ ok: true, windowId: "@12" });
    expect(capturedBody).toEqual({ cwd: "/tmp", detached: true });
  });

  it.each([
    { label: "cwd", name: "editor", cwd: undefined, omitted: "cwd", kept: ["name", "editor"] },
    { label: "name", name: undefined, cwd: "/home/user/project", omitted: "name", kept: ["cwd", "/home/user/project"] },
  ] as const)("createWindow omits an absent $label", async ({ name, cwd, omitted, kept }) => {
    let capturedBody: Record<string, string> = {};
    mswServer.use(
      http.post("/api/sessions/:session/windows", async ({ request }) => {
        capturedBody = (await request.json()) as Record<string, string>;
        return HttpResponse.json({ ok: true }, { status: 201 });
      }),
    );

    await createWindow("runkit", "run-kit", name, cwd);
    expect(capturedBody[omitted]).toBeUndefined();
    expect(capturedBody[kept[0]]).toBe(kept[1]);
  });

  it("killWindow sends POST /api/windows/:windowId/kill with server query", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.post("/api/windows/:windowId/kill", ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json({ ok: true });
      }),
    );
    const result = await killWindow("server-B", "@3");
    expect(result.ok).toBe(true);
    expect(capturedUrl).toMatch(/\/api\/windows\/%403\/kill\?server=server-B$/);
  });

  it("fitWindow sends a bodyless POST to the encoded window on the selected server", async () => {
    let capturedUrl = "";
    let capturedBody: string | undefined;
    mswServer.use(
      http.post("/api/windows/:windowId/fit", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = await request.text();
        return HttpResponse.json({ ok: true });
      }),
    );
    await expect(fitWindow("server-B", "@3")).resolves.toEqual({ ok: true });
    expect(capturedUrl).toMatch(/\/api\/windows\/%403\/fit\?server=server-B$/);
    expect(capturedBody).toBe("");
  });

  it("renameWindow sends POST /api/windows/:windowId/rename with server query", async () => {
    let capturedUrl = "";
    let capturedBody: Record<string, string> = {};
    mswServer.use(
      http.post("/api/windows/:windowId/rename", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = (await request.json()) as Record<string, string>;
        return HttpResponse.json({ ok: true });
      }),
    );
    const result = await renameWindow("runkit", "@0", "renamed");
    expect(result.ok).toBe(true);
    expect(capturedUrl).toMatch(/\/api\/windows\/%400\/rename\?server=runkit$/);
    expect(capturedBody.name).toBe("renamed");
  });

  it("sendToWindow POSTs /api/windows/:windowId/send with intent and server query", async () => {
    let capturedUrl = "";
    let capturedMethod = "";
    let capturedBody: { text?: string; mode?: string } = {};
    mswServer.use(
      http.post("/api/windows/:windowId/send", async ({ request }) => {
        capturedUrl = request.url;
        capturedMethod = request.method;
        const body: unknown = await request.json();
        if (typeof body === "object" && body !== null) capturedBody = body;
        return HttpResponse.json({ ok: true });
      }),
    );
    const result = await sendToWindow("runkit", "@0", "one\ntwo", "submit");
    expect(result.ok).toBe(true);
    expect(capturedMethod).toBe("POST");
    expect(capturedUrl).toMatch(/\/api\/windows\/%400\/send\?server=runkit$/);
    expect(capturedBody).toEqual({ text: "one\ntwo", mode: "submit" });
  });

  it("sendToWindow serializes target:\"agent\" and append:true only when set", async () => {
    const capturedBodies: unknown[] = [];
    mswServer.use(
      http.post("/api/windows/:windowId/send", async ({ request }) => {
        capturedBodies.push(await request.json());
        return HttpResponse.json({ ok: true });
      }),
    );
    await sendToWindow("runkit", "@0", "hello", "submit", "agent");
    await sendToWindow("runkit", "@0", "hello", "submit", "agent", { append: true });
    await sendToWindow("runkit", "@0", "hello", "insert-line", undefined, { append: true });
    await sendToWindow("runkit", "@0", "hello", "submit");
    expect(capturedBodies).toEqual([
      { text: "hello", mode: "submit", target: "agent" },
      { text: "hello", mode: "submit", target: "agent", append: true },
      { text: "hello", mode: "insert-line", append: true },
      { text: "hello", mode: "submit" },
    ]);
  });

  it("sendToWindow carries raw and enter modes without changing their text", async () => {
    const capturedBodies: unknown[] = [];
    mswServer.use(
      http.post("/api/windows/:windowId/send", async ({ request }) => {
        capturedBodies.push(await request.json());
        return HttpResponse.json({ ok: true });
      }),
    );
    await sendToWindow("runkit", "@0", "one\ntwo", "raw");
    await sendToWindow("runkit", "@0", "", "enter");
    expect(capturedBodies).toEqual([
      { text: "one\ntwo", mode: "raw" },
      { text: "", mode: "enter" },
    ]);
  });

  it("sendToWindow throws ApiError with the server message, status, and code", async () => {
    const probeError = "agent input not ready — message pasted but not echoed; Enter withheld.";
    mswServer.use(
      http.post("/api/windows/:windowId/send", () =>
        HttpResponse.json({ error: probeError, code: "probe_failure" }, { status: 409 }),
      ),
    );
    try {
      await sendToWindow("runkit", "@0", "a\nb", "submit");
      expect.fail("sendToWindow should reject");
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError);
      if (!(err instanceof ApiError)) return;
      expect(err.message).toBe(probeError);
      expect(err.status).toBe(409);
      expect(err.code).toBe("probe_failure");
    }
  });

  it("ApiError tolerates a response without a code", async () => {
    mswServer.use(
      http.post("/api/windows/:windowId/send", () =>
        HttpResponse.json({ error: "plain failure" }, { status: 500 }),
      ),
    );
    try {
      await sendToWindow("runkit", "@0", "hello", "submit");
      expect.fail("sendToWindow should reject");
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError);
      if (!(err instanceof ApiError)) return;
      expect(err.message).toBe("plain failure");
      expect(err.status).toBe(500);
      expect(err.code).toBeUndefined();
    }
  });

  it("getDirectories sends GET /api/directories?prefix=...", async () => {
    const dirs = await getDirectories("~/code/");
    expect(dirs).toHaveLength(2);
    expect(dirs[0]).toContain("project-a");
  });

  it("getWorktrees sends GET /api/worktrees?path=... and returns the payload", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.get("/api/worktrees", ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json({ repo: "proj", worktrees: [{ path: "/home/u/proj", branch: "main" }] });
      }),
    );
    const res = await getWorktrees("~/proj");
    expect(new URL(capturedUrl).searchParams.get("path")).toBe("~/proj");
    expect(res).toEqual({ repo: "proj", worktrees: [{ path: "/home/u/proj", branch: "main" }] });
  });

  it("getWorktrees reads an empty path and a failed request as no worktrees", async () => {
    expect(await getWorktrees("")).toEqual({ repo: "", worktrees: [] });
    mswServer.use(http.get("/api/worktrees", () => new HttpResponse(null, { status: 400 })));
    expect(await getWorktrees("~/bad")).toEqual({ repo: "", worktrees: [] });
  });

  it("uploadFile sends POST /api/sessions/:session/upload with server query", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.post("/api/sessions/:session/upload", ({ request, params }) => {
        capturedUrl = request.url;
        const sess = params.session as string;
        return HttpResponse.json({ ok: true, path: `/tmp/uploads/${sess}/file.txt` });
      }),
    );
    const file = new File(["content"], "test.txt", { type: "text/plain" });
    const result = await uploadFile("runkit", "run-kit", file, "0");
    expect(result.ok).toBe(true);
    expect(result.path).toContain("run-kit");
    expect(capturedUrl).toContain("?server=runkit");
  });

  it("createServer posts only the name when no cwd is given", async () => {
    let capturedBody: Record<string, unknown> = {};
    mswServer.use(
      http.post("/api/servers", async ({ request }) => {
        capturedBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ ok: true, group: "0" }, { status: 201 });
      }),
    );
    const res = await createServer("w");
    expect(capturedBody).toEqual({ name: "w" });
    expect(res.group).toBe("0");
  });

  it("createServer includes cwd only when non-empty", async () => {
    const bodies: Record<string, unknown>[] = [];
    mswServer.use(
      http.post("/api/servers", async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>);
        return HttpResponse.json({ ok: true, group: "hexokit" }, { status: 201 });
      }),
    );
    await createServer("w", "~/code/hexokit");
    await createServer("w", "");
    expect(bodies).toEqual([{ name: "w", cwd: "~/code/hexokit" }, { name: "w" }]);
  });

  it("killServer does NOT carry a server query string", async () => {
    let capturedUrl = "";
    let capturedBody: Record<string, unknown> = {};
    mswServer.use(
      http.post("/api/servers/kill", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ ok: true });
      }),
    );
    await killServer("runkit");
    expect(capturedUrl).toMatch(/\/api\/servers\/kill$/);
    expect(capturedBody.name).toBe("runkit");
    expect(capturedBody.force).toBe(false);
  });

  it("killServer carries force for a protected-target force kill", async () => {
    let capturedBody: Record<string, unknown> = {};
    mswServer.use(
      http.post("/api/servers/kill", async ({ request }) => {
        capturedBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ ok: true });
      }),
    );
    await killServer("rk-daemon", true);
    expect(capturedBody.name).toBe("rk-daemon");
    expect(capturedBody.force).toBe(true);
  });

  it("setServerProtected posts name + protected to the protect endpoint", async () => {
    let capturedUrl = "";
    let capturedBody: Record<string, unknown> = {};
    mswServer.use(
      http.post("/api/servers/protect", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ ok: true });
      }),
    );
    await setServerProtected("vault", true);
    expect(capturedUrl).toMatch(/\/api\/servers\/protect$/);
    expect(capturedBody).toEqual({ name: "vault", protected: true });

    await setServerProtected("vault", false);
    expect(capturedBody).toEqual({ name: "vault", protected: false });
  });

  it("encodes server names with special characters", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.post("/api/sessions/:session/rename", ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json({ ok: true });
      }),
    );
    await renameSession("server with spaces", "foo", "bar");
    expect(capturedUrl).toContain("?server=server%20with%20spaces");
  });
});

describe("operator request outcomes", () => {
  it("distinguishes immediate window delivery from a queued response", async () => {
    let queued = false;
    mswServer.use(
      http.post("/api/windows/:windowId/operator-request", () =>
        queued
          ? HttpResponse.json({ queued: true }, { status: 202 })
          : HttpResponse.json({ ok: true }),
      ),
    );
    await expect(sendOperatorRequest("default", "@1", "fix-tab-name")).resolves.toEqual({
      outcome: "delivered",
    });
    queued = true;
    await expect(sendOperatorRequest("default", "@1", "fix-tab-name")).resolves.toEqual({
      outcome: "queued",
    });
  });

  it("carries the optional text only when non-empty", async () => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.post("/api/windows/:windowId/operator-request", async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ ok: true });
      }),
    );
    await expect(sendOperatorRequest("default", "@1", "user-message", "hello operator")).resolves.toEqual({
      outcome: "delivered",
    });
    await expect(sendOperatorRequest("default", "@1", "fix-tab-name")).resolves.toEqual({
      outcome: "delivered",
    });
    expect(bodies).toEqual([
      { template: "user-message", text: "hello operator" },
      { template: "fix-tab-name" },
    ]);
  });

  it("distinguishes server delivery from queueing and preserves the optional session body", async () => {
    const bodies: unknown[] = [];
    let queued = false;
    mswServer.use(
      http.post("/api/operator-request", async ({ request }) => {
        bodies.push(await request.json());
        return queued
          ? HttpResponse.json({ queued: true }, { status: 202 })
          : HttpResponse.json({ ok: true });
      }),
    );
    await expect(sendServerOperatorRequest("default", "brief-me", "")).resolves.toEqual({
      outcome: "delivered",
    });
    queued = true;
    await expect(
      sendServerOperatorRequest("default", "update-annotations", "", "work"),
    ).resolves.toEqual({ outcome: "queued" });
    expect(bodies).toEqual([
      { template: "brief-me", text: "" },
      { template: "update-annotations", text: "", session: "work" },
    ]);
  });

  it("keeps structured operator errors on the throwing path", async () => {
    mswServer.use(
      http.post("/api/operator-request", () =>
        HttpResponse.json({ error: "operator queue is full" }, { status: 409 }),
      ),
    );
    await expect(sendServerOperatorRequest("default", "brief-me", "")).rejects.toThrow(
      "operator queue is full",
    );
  });
});

describe("startOperator", () => {
  it("posts an empty body to /api/operator/start and resolves the 202 receipt", async () => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.post("/api/operator/start", async ({ request }) => {
        bodies.push(await request.json());
        expect(request.url).toContain("server=default");
        return HttpResponse.json({ windowId: "@7", server: "default" }, { status: 202 });
      }),
    );
    await expect(startOperator("default")).resolves.toEqual({ windowId: "@7", server: "default" });
    expect(bodies).toEqual([{}]);
  });

  it("posts the viewed window in the body when given", async () => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.post("/api/operator/start", async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ windowId: "@7", server: "default" }, { status: 202 });
      }),
    );
    await expect(startOperator("default", "@1")).resolves.toEqual({ windowId: "@7", server: "default" });
    expect(bodies).toEqual([{ window: "@1" }]);
  });

  it("surfaces a 409 operator_exists as an ApiError carrying code and windowId", async () => {
    mswServer.use(
      http.post("/api/operator/start", () =>
        HttpResponse.json(
          { error: "operator already present", code: "operator_exists", windowId: "@3" },
          { status: 409 },
        ),
      ),
    );
    const err = await startOperator("default").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    if (!(err instanceof ApiError)) throw new Error("expected ApiError");
    expect(err.status).toBe(409);
    expect(err.code).toBe("operator_exists");
    expect(err.windowId).toBe("@3");
  });

  it("rejects a 502 with the server's message", async () => {
    mswServer.use(
      http.post("/api/operator/start", () =>
        HttpResponse.json({ error: "run-kit operator: tmux list-windows failed: exit status 1" }, { status: 502 }),
      ),
    );
    await expect(startOperator("default")).rejects.toThrow(
      "run-kit operator: tmux list-windows failed: exit status 1",
    );
  });
});

describe("web tab verb wrappers", () => {
  it("addWebTab POSTs {target} to /api/windows/:windowId/web with server query", async () => {
    let capturedUrl = "";
    let capturedMethod = "";
    let capturedBody: { target?: string } = {};
    mswServer.use(
      http.post("/api/windows/:windowId/web", async ({ request }) => {
        capturedUrl = request.url;
        capturedMethod = request.method;
        capturedBody = (await request.json()) as { target?: string };
        return HttpResponse.json(
          { index: 3, existed: false, url: "/proxy/3003/" },
          { status: 201 },
        );
      }),
    );
    const result = await addWebTab("s", "@5", "/proxy/3003/");
    expect(capturedMethod).toBe("POST");
    expect(capturedUrl).toMatch(/\/api\/windows\/%405\/web\?server=s$/);
    expect(capturedBody).toEqual({ target: "/proxy/3003/" });
    expect(result).toEqual({ index: 3, existed: false, url: "/proxy/3003/" });
  });

  it("removeWebTab POSTs /api/windows/:windowId/web/:n/remove with server query", async () => {
    let capturedUrl = "";
    let capturedMethod = "";
    mswServer.use(
      http.post("/api/windows/:windowId/web/:n/remove", ({ request }) => {
        capturedUrl = request.url;
        capturedMethod = request.method;
        return HttpResponse.json({ ok: true });
      }),
    );
    const result = await removeWebTab("s", "@5", 2);
    expect(result.ok).toBe(true);
    expect(capturedMethod).toBe("POST");
    expect(capturedUrl).toMatch(/\/api\/windows\/%405\/web\/2\/remove\?server=s$/);
  });

  it("selectWebTab POSTs /api/windows/:windowId/web/:n/select with server query", async () => {
    let capturedUrl = "";
    let capturedMethod = "";
    mswServer.use(
      http.post("/api/windows/:windowId/web/:n/select", ({ request }) => {
        capturedUrl = request.url;
        capturedMethod = request.method;
        return HttpResponse.json({ ok: true });
      }),
    );
    const result = await selectWebTab("s", "@5", 3);
    expect(result.ok).toBe(true);
    expect(capturedMethod).toBe("POST");
    expect(capturedUrl).toMatch(/\/api\/windows\/%405\/web\/3\/select\?server=s$/);
  });

  it("a 409 rejects with the server's error text verbatim (family cap)", async () => {
    mswServer.use(
      http.post("/api/windows/:windowId/web", () =>
        HttpResponse.json({ error: "web tabs full (16)" }, { status: 409 }),
      ),
    );
    await expect(addWebTab("s", "@5", "/proxy/3009/")).rejects.toThrow(
      "web tabs full (16)",
    );
  });
});

describe("layout borrow/return verbs", () => {
  it("borrowLayout POSTs {to, leaf, tree} to /api/layout/borrow with server query", async () => {
    let capturedUrl = "";
    let capturedMethod = "";
    let capturedBody: Record<string, string> = {};
    mswServer.use(
      http.post("/api/layout/borrow", async ({ request }) => {
        capturedUrl = request.url;
        capturedMethod = request.method;
        capturedBody = (await request.json()) as Record<string, string>;
        return HttpResponse.json({ ok: true });
      }),
    );
    const result = await borrowLayout("s", {
      to: "@9",
      leaf: "@3/tty",
      tree: "h(tty,@3/tty)",
    });
    expect(result.ok).toBe(true);
    expect(capturedMethod).toBe("POST");
    expect(capturedUrl).toMatch(/\/api\/layout\/borrow\?server=s$/);
    expect(capturedBody).toEqual({ to: "@9", leaf: "@3/tty", tree: "h(tty,@3/tty)" });
  });

  it("returnLayout POSTs {from, leaf} to /api/layout/return with server query", async () => {
    let capturedUrl = "";
    let capturedMethod = "";
    let capturedBody: Record<string, string> = {};
    mswServer.use(
      http.post("/api/layout/return", async ({ request }) => {
        capturedUrl = request.url;
        capturedMethod = request.method;
        capturedBody = (await request.json()) as Record<string, string>;
        return HttpResponse.json({ ok: true });
      }),
    );
    const result = await returnLayout("s", { from: "@7", leaf: "@3/tty" });
    expect(result.ok).toBe(true);
    expect(capturedMethod).toBe("POST");
    expect(capturedUrl).toMatch(/\/api\/layout\/return\?server=s$/);
    expect(capturedBody).toEqual({ from: "@7", leaf: "@3/tty" });
  });

  it("a 409 rejects as an ApiError carrying the status and the server's message", async () => {
    mswServer.use(
      http.post("/api/layout/return", () =>
        HttpResponse.json({ error: "leaf not held by window" }, { status: 409 }),
      ),
    );
    try {
      await returnLayout("s", { from: "@7", leaf: "@3/tty" });
      expect.fail("returnLayout should reject");
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError);
      if (!(err instanceof ApiError)) return;
      expect(err.message).toBe("leaf not held by window");
      expect(err.status).toBe(409);
    }
  });
});

describe("recovery offers client", () => {
  const offer = {
    server: "kit",
    takenAt: "2026-08-20T06:00:00Z",
    sessionCount: 2,
    windowCount: 3,
    sessions: [
      {
        name: "dev",
        color: "4",
        windows: [
          { index: 0, name: "shell", paneCount: 1, commands: ["zsh"], resumable: false },
          { index: 1, name: "agent", paneCount: 2, commands: ["zsh", "claude -c"], resumable: true },
        ],
      },
    ],
  };

  it("getRecoveryOffers fetches GET /api/recovery and returns the offers list", async () => {
    mswServer.use(
      http.get("/api/recovery", () => HttpResponse.json({ offers: [offer] })),
    );
    const offers = await getRecoveryOffers();
    expect(offers).toEqual([offer]);
  });

  it("getRecoveryOffers resolves [] when the offers key is absent", async () => {
    mswServer.use(http.get("/api/recovery", () => HttpResponse.json({})));
    await expect(getRecoveryOffers()).resolves.toEqual([]);
  });


  it("restoreRecoveryServer POSTs {server, resumeAgents} in the body with no query string", async () => {
    let capturedUrl = "";
    let capturedBody: Record<string, unknown> = {};
    mswServer.use(
      http.post("/api/recovery/restore", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ sessionsCreated: 2 });
      }),
    );
    const report = await restoreRecoveryServer("kit");
    expect(capturedUrl).toMatch(/\/api\/recovery\/restore$/);
    expect(capturedBody).toEqual({ server: "kit", resumeAgents: false });
    expect(report).toEqual({ sessionsCreated: 2 });

    await restoreRecoveryServer("kit", { resumeAgents: true });
    expect(capturedBody).toEqual({ server: "kit", resumeAgents: true });
  });


  it("dismissRecoveryServer POSTs {server} in the body and returns ok", async () => {
    let capturedBody: Record<string, string> = {};
    mswServer.use(
      http.post("/api/recovery/dismiss", async ({ request }) => {
        capturedBody = (await request.json()) as Record<string, string>;
        return HttpResponse.json({ ok: true });
      }),
    );
    await expect(dismissRecoveryServer("kit")).resolves.toEqual({ ok: true });
    expect(capturedBody).toEqual({ server: "kit" });
  });

});

describe("API request deduplication", () => {
  it("deduplicates concurrent GET requests to the same endpoint", async () => {
    let callCount = 0;
    mswServer.use(
      http.get("/api/health", () => {
        callCount++;
        return HttpResponse.json({ status: "ok", hostname: "test-host" });
      }),
    );

    const [a, b] = await Promise.all([getHealth(), getHealth()]);
    expect(callCount).toBe(1);
    expect(a.status).toBe("ok");
    expect(b.status).toBe("ok");
  });

  it("does not deduplicate POST requests", async () => {
    let callCount = 0;
    mswServer.use(
      http.post("/api/sessions", async ({ request }) => {
        callCount++;
        await request.json();
        return HttpResponse.json({ ok: true }, { status: 201 });
      }),
    );

    await Promise.all([
      createSession("runkit", "proj-a"),
      createSession("runkit", "proj-b"),
    ]);
    expect(callCount).toBe(2);
  });

  it("cleans up after resolve so sequential calls make fresh requests", async () => {
    let callCount = 0;
    mswServer.use(
      http.get("/api/health", () => {
        callCount++;
        return HttpResponse.json({ status: "ok", hostname: "test-host" });
      }),
    );

    await getHealth();
    expect(callCount).toBe(1);

    await getHealth();
    expect(callCount).toBe(2);
  });

  it("cleans up after reject so subsequent calls make fresh requests", async () => {
    let callCount = 0;
    mswServer.use(
      http.get("/api/health", () => {
        callCount++;
        return HttpResponse.json({ error: "boom" }, { status: 500 });
      }),
    );

    await expect(getHealth()).rejects.toThrow();
    expect(callCount).toBe(1);

    await expect(getHealth()).rejects.toThrow();
    expect(callCount).toBe(2);
  });

  it("concurrent GET calls to different URLs are not deduplicated", async () => {
    let healthCount = 0;
    let sessionsCount = 0;
    mswServer.use(
      http.get("/api/health", () => {
        healthCount++;
        return HttpResponse.json({ status: "ok", hostname: "test-host" });
      }),
      http.get("/api/sessions", () => {
        sessionsCount++;
        return HttpResponse.json([]);
      }),
    );

    await Promise.all([getHealth(), getSessions("runkit")]);
    expect(healthCount).toBe(1);
    expect(sessionsCount).toBe(1);
  });

  it("concurrent callers both receive the same rejection on failure", async () => {
    mswServer.use(
      http.get("/api/health", () => {
        return HttpResponse.json({ error: "server down" }, { status: 500 });
      }),
    );

    const results = await Promise.allSettled([getHealth(), getHealth()]);
    expect(results[0].status).toBe("rejected");
    expect(results[1].status).toBe("rejected");
  });

  it("setSessionOrder sends POST /api/sessions/order with JSON body and server query", async () => {
    let capturedUrl = "";
    let capturedMethod = "";
    let capturedBody: { order?: string[] } = {};
    let capturedContentType = "";
    mswServer.use(
      http.post("/api/sessions/order", async ({ request }) => {
        capturedUrl = request.url;
        capturedMethod = request.method;
        capturedContentType = request.headers.get("content-type") ?? "";
        capturedBody = (await request.json()) as { order?: string[] };
        return HttpResponse.json({ ok: true });
      }),
    );
    await setSessionOrder("default", ["main", "dev"]);
    expect(capturedMethod).toBe("POST");
    expect(capturedUrl).toContain("?server=default");
    expect(capturedContentType).toContain("application/json");
    expect(capturedBody.order).toEqual(["main", "dev"]);
  });

});

// --- Verb migration + unified /options contract (this change) ---

describe("POST verb migration + /options contract", () => {
  it("setWindowColor POSTs /options with @rk_win_color as a single-index string", async () => {
    let capturedUrl = "";
    let capturedMethod = "";
    let capturedBody: { options?: Record<string, string | null> } = {};
    mswServer.use(
      http.post("/api/windows/:windowId/options", async ({ request }) => {
        capturedUrl = request.url;
        capturedMethod = request.method;
        capturedBody = (await request.json()) as typeof capturedBody;
        return HttpResponse.json({ ok: true });
      }),
    );
    await setWindowColor("default", "@2", "5");
    expect(capturedMethod).toBe("POST");
    expect(capturedUrl).toMatch(/\/api\/windows\/%402\/options\?server=default$/);
    expect(capturedBody.options).toEqual({ "@rk_win_color": "5" });
  });

  it("setWindowColor POSTs /options with @rk_win_color as a blend string", async () => {
    let capturedBody: { options?: Record<string, string | null> } = {};
    mswServer.use(
      http.post("/api/windows/:windowId/options", async ({ request }) => {
        capturedBody = (await request.json()) as typeof capturedBody;
        return HttpResponse.json({ ok: true });
      }),
    );
    await setWindowColor("default", "@2", "1+3");
    expect(capturedBody.options).toEqual({ "@rk_win_color": "1+3" });
  });

  it("setWindowColor sends @rk_win_color: null to clear", async () => {
    let capturedBody: { options?: Record<string, string | null> } = {};
    mswServer.use(
      http.post("/api/windows/:windowId/options", async ({ request }) => {
        capturedBody = (await request.json()) as typeof capturedBody;
        return HttpResponse.json({ ok: true });
      }),
    );
    await setWindowColor("default", "@2", null);
    expect(capturedBody.options).toEqual({ "@rk_win_color": null });
  });

  it("setWindowRole POSTs /options with @rk_win_role; null and empty string both clear", async () => {
    const bodies: Array<{ options?: Record<string, string | null> }> = [];
    mswServer.use(
      http.post("/api/windows/:windowId/options", async ({ request }) => {
        bodies.push((await request.json()) as { options?: Record<string, string | null> });
        return HttpResponse.json({ ok: true });
      }),
    );
    await setWindowRole("default", "@2", "operator");
    await setWindowRole("default", "@2", null);
    await setWindowRole("default", "@2", "");
    expect(bodies[0].options).toEqual({ "@rk_win_role": "operator" });
    expect(bodies[1].options).toEqual({ "@rk_win_role": "" });
    expect(bodies[2].options).toEqual({ "@rk_win_role": "" });
  });

  it("setWindowFlair POSTs /options with @rk_win_flair; null and empty string both clear", async () => {
    const bodies: Array<{ options?: Record<string, string | null> }> = [];
    mswServer.use(
      http.post("/api/windows/:windowId/options", async ({ request }) => {
        bodies.push((await request.json()) as { options?: Record<string, string | null> });
        return HttpResponse.json({ ok: true });
      }),
    );
    await setWindowFlair("s", "@1", "nyan");
    await setWindowFlair("s", "@1", null);
    await setWindowFlair("s", "@1", "");
    expect(bodies[0].options).toEqual({ "@rk_win_flair": "nyan" });
    expect(bodies[1].options).toEqual({ "@rk_win_flair": "" });
    expect(bodies[2].options).toEqual({ "@rk_win_flair": "" });
  });

  it("setSessionFlair POSTs /api/sessions/{session}/flair with {flair}; null clears", async () => {
    let capturedUrl = "";
    let capturedMethod = "";
    const bodies: Array<{ flair?: string | null }> = [];
    mswServer.use(
      http.post("/api/sessions/:session/flair", async ({ request }) => {
        capturedUrl = request.url;
        capturedMethod = request.method;
        bodies.push((await request.json()) as { flair?: string | null });
        return HttpResponse.json({ ok: true });
      }),
    );
    await setSessionFlair("default", "alpha", "naruto");
    await setSessionFlair("default", "alpha", null);
    expect(capturedMethod).toBe("POST");
    expect(capturedUrl).toMatch(/\/api\/sessions\/alpha\/flair\?server=default$/);
    expect(bodies).toEqual([{ flair: "naruto" }, { flair: null }]);
  });

  it("setSessionAgentPreset POSTs /api/sessions/{session}/agent-preset with {agent_preset}; null clears", async () => {
    let capturedUrl = "";
    const bodies: Array<{ agent_preset?: string | null }> = [];
    mswServer.use(
      http.post("/api/sessions/:session/agent-preset", async ({ request }) => {
        capturedUrl = request.url;
        bodies.push((await request.json()) as { agent_preset?: string | null });
        return HttpResponse.json({ ok: true });
      }),
    );
    await setSessionAgentPreset("default", "alpha", "codex-review");
    await setSessionAgentPreset("default", "alpha", null);
    expect(capturedUrl).toMatch(/\/api\/sessions\/alpha\/agent-preset\?server=default$/);
    expect(bodies).toEqual([{ agent_preset: "codex-review" }, { agent_preset: null }]);
  });

  it("setServerAgentPreset POSTs /api/servers/agent-preset with {name, agent_preset}; a 400 throws its message", async () => {
    const bodies: Array<Record<string, unknown>> = [];
    mswServer.use(
      http.post("/api/servers/agent-preset", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        bodies.push(body);
        if (body.agent_preset === "nope") {
          return HttpResponse.json({ error: 'unknown agent preset "nope"' }, { status: 400 });
        }
        return HttpResponse.json({ ok: true });
      }),
    );
    await setServerAgentPreset("work", "claude");
    await setServerAgentPreset("work", null);
    expect(bodies).toEqual([
      { name: "work", agent_preset: "claude" },
      { name: "work", agent_preset: null },
    ]);
    await expect(setServerAgentPreset("work", "nope")).rejects.toThrow(/unknown agent preset/);
  });

  it("setWindowAgentPreset POSTs /api/windows/{windowId}/agent-preset?server= with {agent_preset}; null clears; a 400 throws its message", async () => {
    const seen: Array<{ url: string; body: Record<string, unknown> }> = [];
    mswServer.use(
      http.post("/api/windows/:windowId/agent-preset", async ({ request }) => {
        const body = (await request.json()) as Record<string, unknown>;
        seen.push({ url: request.url, body });
        if (body.agent_preset === "nope") {
          return HttpResponse.json({ error: 'unknown agent preset "nope"' }, { status: 400 });
        }
        return HttpResponse.json({ ok: true });
      }),
    );
    await setWindowAgentPreset("work", "@3", "claude-codex");
    await setWindowAgentPreset("work", "@3", "none");
    await setWindowAgentPreset("work", "@3", null);
    expect(seen.map((c) => new URL(c.url).pathname)).toEqual(Array(3).fill("/api/windows/%403/agent-preset"));
    expect(seen.every((c) => new URL(c.url).searchParams.get("server") === "work")).toBe(true);
    expect(seen.map((c) => c.body)).toEqual([{ agent_preset: "claude-codex" }, { agent_preset: "none" }, { agent_preset: null }]);
    await expect(setWindowAgentPreset("work", "@3", "nope")).rejects.toThrow(/unknown agent preset/);
  });

  it("getGigPresets GETs /api/gig/presets and returns the installed and not-installed documents as sent", async () => {
    const installed = {
      installed: true,
      presets: [
        {
          name: "claude",
          source: "shipped",
          description: "d",
          default: true,
          session: { cli: "claude", model: "opus", effort: "high" },
        },
      ],
      machine_default: "claude",
      roles: [{ name: "session", source: "shipped", by: [], about: "" }],
      clis: [
        {
          name: "claude",
          source: "shipped",
          can: { run: true, effort: ["low"], resume: true, fork: true, export: true, import: true, native: true },
        },
      ],
    };
    let installedFlag = true;
    mswServer.use(http.get("/api/gig/presets", () => HttpResponse.json(installedFlag ? installed : { installed: false })));
    expect(await getGigPresets()).toEqual(installed);
    installedFlag = false;
    expect(await getGigPresets()).toEqual({ installed: false });
  });

  it("showGigPreset GETs /api/gig/presets/show?name= with the name URL-encoded", async () => {
    let url = "";
    const def = { name: "my preset", source: "user", default: false, editable: true, roles: {}, applies: { review: { cli: "claude", model: "opus", effort: "high" } }, options: { review: { efforts: ["high"] } } };
    mswServer.use(
      http.get("/api/gig/presets/show", ({ request }) => {
        url = request.url;
        return HttpResponse.json(def);
      }),
    );
    expect(await showGigPreset("my preset")).toEqual(def);
    expect(new URL(url).searchParams.get("name")).toBe("my preset");
  });

  it("getGigModels GETs /api/gig/models", async () => {
    const doc = { models: [{ cli: "claude", models: [{ id: "opus", label: "Opus", efforts: ["low"] }] }], warnings: ["w"] };
    mswServer.use(http.get("/api/gig/models", () => HttpResponse.json(doc)));
    expect(await getGigModels()).toEqual(doc);
  });

  it("refreshGigModels POSTs /api/gig/models/refresh and returns gig's warnings", async () => {
    const doc = { models: [], warnings: ["codex: model discovery failed"] };
    mswServer.use(http.post("/api/gig/models/refresh", () => HttpResponse.json(doc)));
    expect(await refreshGigModels()).toEqual(doc);
  });

  it("the gig write functions POST their documented bodies and resolve to the write result", async () => {
    const list: GigPresetWrite = { presets: [], machine_default: "", warnings: ["w"] };
    const preset = { name: "mine", source: "user", default: false, editable: true, roles: {}, applies: {}, options: {} };
    const fresh: GigPresetWrite = { ...list, preset };
    const calls: Array<{ path: string; method: string; body: unknown }> = [];
    mswServer.use(
      http.post("/api/gig/presets/:op", async ({ request, params }) => {
        calls.push({ path: String(params.op), method: request.method, body: await request.json() });
        return HttpResponse.json(params.op === "delete" || params.op === "use" ? list : fresh);
      }),
    );
    expect(await putGigPreset("mine", { description: "d", extends: "claude", roles: { review: { cli: "codex" } } })).toEqual(fresh);
    expect(await duplicateGigPreset("mine", "mine-copy", "Copy")).toEqual(fresh);
    expect(await renameGigPreset("mine", "yours")).toEqual(fresh);
    expect(await deleteGigPreset("mine")).toEqual(list);
    expect(await setGigMachineDefault("mine")).toEqual(list);
    expect(await setGigMachineDefault(null)).toEqual(list);
    expect(calls.map((c) => c.method)).toEqual(Array(6).fill("POST"));
    expect(calls.map((c) => [c.path, c.body])).toEqual([
      ["put", { name: "mine", preset: { description: "d", extends: "claude", roles: { review: { cli: "codex" } } } }],
      ["duplicate", { from: "mine", to: "mine-copy", description: "Copy" }],
      ["rename", { from: "mine", to: "yours" }],
      ["delete", { name: "mine" }],
      ["use", { name: "mine" }],
      ["use", { name: null }],
    ]);
  });

  it("a refused gig write rejects with gig's message and field", async () => {
    const message = 'roles.review.effort: CLI "codex" does not offer effort "bogus" (offers: low, medium, high, xhigh)';
    mswServer.use(http.post("/api/gig/presets/put", () => HttpResponse.json({ error: message, field: "roles.review.effort" }, { status: 400 })));
    const error = await putGigPreset("mine", { roles: { review: { effort: "bogus" } } }).catch((err: unknown) => err);
    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({ message, field: "roles.review.effort" });
  });

  it("a partial-write 502 from rename rejects with the daemon's message", async () => {
    mswServer.use(
      http.post("/api/gig/presets/rename", () =>
        HttpResponse.json({ error: "repoint group dev failed. Already done: rename preset p to q", landed: ["rename preset p to q"], failed: "repoint group dev" }, { status: 502 }),
      ),
    );
    await expect(renameGigPreset("p", "q")).rejects.toThrow(/Already done: rename preset p to q/);
  });

  it("getFabConfig / postFabConfig keep serving /api/fab-config for Dispatch only", async () => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.get("/api/fab-config", () => HttpResponse.json({ installed: true, systemPath: "/p", fields: {} })),
      http.post("/api/fab-config", async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ installed: true, systemPath: "/p", fields: {} });
      }),
    );
    expect(await getFabConfig()).toEqual({ installed: true, systemPath: "/p", fields: {} });
    await postFabConfig({ "dispatch.mode": "pane", "dispatch.column_width": null });
    expect(bodies).toEqual([{ "dispatch.mode": "pane", "dispatch.column_width": null }]);
  });

  it("spawnRiff sends agent_preset only for an explicit pick", async () => {
    const bodies: Array<Record<string, unknown>> = [];
    mswServer.use(
      http.post("/api/riff", async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>);
        return HttpResponse.json({ server: "s", session: "a", window: "w", windowId: "@1" });
      }),
    );
    await spawnRiff("s", "a", {});
    await spawnRiff("s", "a", { agentPreset: "none" });
    expect(bodies[0]).toEqual({ session: "a" });
    expect(bodies[1]).toEqual({ session: "a", agent_preset: "none" });
  });

  it("spawnRiff sends role for a non-default gig role and omits the default session role", async () => {
    const bodies: Record<string, unknown>[] = [];
    mswServer.use(
      http.post("/api/riff", async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>);
        return HttpResponse.json({ server: "s", session: "a", window: "w", windowId: "@1" });
      }),
    );
    await spawnRiff("s", "a", { role: "review" });
    await spawnRiff("s", "a", { role: "session" });
    expect(bodies[0]).toEqual({ session: "a", role: "review" });
    expect(bodies[1]).toEqual({ session: "a" });
    expect(bodies[0]).not.toHaveProperty("tier");
  });

  it("spawnRiff sends kind='shell' and detached=true when specified, omitting defaults", async () => {
    const bodies: Record<string, unknown>[] = [];
    mswServer.use(
      http.post("/api/riff", async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>);
        return HttpResponse.json({ server: "s", session: "a", window: "w", windowId: "@9" });
      }),
    );
    await spawnRiff("s", "a", { kind: "shell", detached: true });
    await spawnRiff("s", "a", { kind: "agent", detached: false });
    expect(bodies[0]).toEqual({ session: "a", kind: "shell", detached: true });
    expect(bodies[1]).toEqual({ session: "a" });
  });

  it("spawnRiff forwards worktree target options and cwd when set", async () => {
    const bodies: Record<string, unknown>[] = [];
    mswServer.use(
      http.post("/api/riff", async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>);
        return HttpResponse.json({ server: "s", session: "a", window: "w", windowId: "@10" });
      }),
    );
    await spawnRiff("s", "a", {
      windowId: "@4",
      worktreeBase: "origin/main",
      worktreeFetch: true,
      worktreeBranch: "feat/x",
      worktreeNoInit: true,
    });
    await spawnRiff("s", "a", {
      where: "checkout",
      cwd: "/home/u/repo.worktrees/calm-badger",
    });
    expect(bodies[0]).toEqual({
      session: "a",
      windowId: "@4",
      worktreeBase: "origin/main",
      worktreeFetch: true,
      worktreeBranch: "feat/x",
      worktreeNoInit: true,
    });
    expect(bodies[1]).toEqual({
      session: "a",
      where: "checkout",
      cwd: "/home/u/repo.worktrees/calm-badger",
    });
  });

  it("getWtTargets requests /api/git/wt-targets with server, session, and optional windowId", async () => {
    const seen: string[] = [];
    mswServer.use(
      http.get("/api/git/wt-targets", ({ request }) => {
        seen.push(request.url);
        return HttpResponse.json({
          inGitRepo: true,
          repoRoot: "/repo",
          head: { branch: "main", sha: "abc1234", detached: false, ahead: 0, behind: 0 },
          defaultBase: "origin/main",
          branches: [],
          tags: [],
          prs: [],
        });
      }),
    );
    const res = await getWtTargets("work", "main", "@4");
    expect(res.inGitRepo).toBe(true);
    expect(seen[0]).toContain("session=main");
    expect(seen[0]).toContain("windowId=%404");
    expect(seen[0]).toContain("server=work");
  });

  it("forkWindow forwards wtOpts query params when provided", async () => {
    const urls: string[] = [];
    mswServer.use(
      http.post("/api/windows/@7/fork", ({ request }) => {
        urls.push(request.url);
        return HttpResponse.json({ server: "work", session: "s", window: "w", windowId: "@11" });
      }),
    );
    await forkWindow("work", "@7", "worktree", true, undefined, {
      worktreePr: "1421",
      worktreeNoInit: true,
    });
    await forkWindow("work", "@7", "checkout", false, undefined, {
      cwd: "/home/u/calm-badger",
    });
    expect(urls[0]).toContain("where=worktree");
    expect(urls[0]).toContain("detached=true");
    expect(urls[0]).toContain("worktreePr=1421");
    expect(urls[0]).toContain("worktreeNoInit=true");
    expect(urls[1]).toContain("cwd=%2Fhome%2Fu%2Fcalm-badger");
  });

  it("getRiffPresets maps roles from gig, [] when absent", async () => {
    mswServer.use(
      http.get("/api/riff/presets", ({ request }) => {
        const session = new URL(request.url).searchParams.get("session");
        if (session === "none") return HttpResponse.json({ riff_presets: [] });
        return HttpResponse.json({ riff_presets: [], roles: ["session", "worker", "review", "fast"] });
      }),
    );
    expect((await getRiffPresets("s", "gig")).roles).toEqual(["session", "worker", "review", "fast"]);
    expect((await getRiffPresets("s", "none")).roles).toEqual([]);
  });

  it("getRiffPresets maps agent_presets and agent_preset_inherited; both stay absent for an older backend", async () => {
    mswServer.use(
      http.get("/api/riff/presets", ({ request }) => {
        const session = new URL(request.url).searchParams.get("session");
        if (session === "old") return HttpResponse.json({ riff_presets: [], roles: [] });
        return HttpResponse.json({
          riff_presets: [],
          roles: [],
          agent_presets: [{ name: "claude", source: "built-in" }],
          agent_preset_inherited: { name: "claude", from: "workspace" },
        });
      }),
    );
    const modern = await getRiffPresets("s", "new");
    expect(modern.agentPresets).toEqual([{ name: "claude", source: "built-in" }]);
    expect(modern.agentPresetInherited).toEqual({ name: "claude", from: "workspace" });
    const old = await getRiffPresets("s", "old");
    expect(old.agentPresets).toBeUndefined();
    expect(old.agentPresetInherited).toBeUndefined();
  });

  it("setThemePreference issues POST (not PUT) with the changed keys as a patch", async () => {
    let capturedMethod = "";
    let capturedBody: Record<string, unknown> = {};
    mswServer.use(
      http.post("/api/settings", async ({ request }) => {
        capturedMethod = request.method;
        capturedBody = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ status: "ok" });
      }),
    );
    await setThemePreference({ theme: "dark" });
    expect(capturedMethod).toBe("POST");
    expect(capturedBody).toEqual({ theme: "dark" });
  });

  it("setServerColor posts a one-entry server_colors patch (null clears)", async () => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.post("/api/settings", async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ status: "ok" });
      }),
    );
    await setServerColor("default", "7");
    await setServerColor("default", "1+3");
    await setServerColor("default", null);
    expect(bodies).toEqual([
      { server_colors: { default: "7" } },
      { server_colors: { default: "1+3" } },
      { server_colors: { default: null } },
    ]);
  });

  it("getAllServerFlairs reads the server_flairs entry from GET /api/settings", async () => {
    mswServer.use(
      http.get("/api/settings", () =>
        HttpResponse.json({
          settings: [settingsEntry("server_flairs", "map", { default: "nyan", dev: "cube" })],
        }),
      ),
    );
    await expect(getAllServerFlairs()).resolves.toEqual({ default: "nyan", dev: "cube" });
  });

  it("setServerFlair posts a one-entry server_flairs patch; null clears", async () => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.post("/api/settings", async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ status: "ok" });
      }),
    );
    await setServerFlair("default", "cube");
    await setServerFlair("default", null);
    expect(bodies).toEqual([
      { server_flairs: { default: "cube" } },
      { server_flairs: { default: null } },
    ]);
  });

  it("setServerFlair rejects on a non-2xx (e.g. 400 unknown token)", async () => {
    mswServer.use(
      http.post("/api/settings", () =>
        HttpResponse.json({ error: "Flair must be one of: ..." }, { status: 400 }),
      ),
    );
    await expect(setServerFlair("default", "sparkle")).rejects.toThrow();
  });
});

describe("maintenance actions (force update + restart)", () => {
  it("triggerForceUpdate POSTs /api/update with {force:true}", async () => {
    let capturedMethod = "";
    let capturedBody: { force?: boolean; allowMajor?: boolean } = {};
    mswServer.use(
      http.post("/api/update", async ({ request }) => {
        capturedMethod = request.method;
        capturedBody = (await request.json()) as typeof capturedBody;
        return HttpResponse.json({ status: "updating" }, { status: 202 });
      }),
    );
    await triggerForceUpdate();
    expect(capturedMethod).toBe("POST");
    expect(capturedBody).toEqual({ force: true });
  });

  it("triggerUpdate and triggerForceUpdate send allowMajor: true only when requested", async () => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.post("/api/update", async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ status: "updating" }, { status: 202 });
      }),
    );
    await triggerUpdate();
    await triggerUpdate({ allowMajor: false });
    await triggerUpdate({ allowMajor: true });
    await triggerForceUpdate({ allowMajor: false });
    await triggerForceUpdate({ allowMajor: true });
    expect(bodies).toEqual([
      {},
      {},
      { allowMajor: true },
      { force: true },
      { force: true, allowMajor: true },
    ]);
  });

  it("triggerForceUpdate rejects on a non-2xx (e.g. 409 not-brew)", async () => {
    mswServer.use(
      http.post("/api/update", () =>
        HttpResponse.json({ error: "not brew" }, { status: 409 }),
      ),
    );
    await expect(triggerForceUpdate()).rejects.toThrow();
  });

  it("triggerRestart POSTs /api/restart with an empty body", async () => {
    let capturedMethod = "";
    let capturedBody: Record<string, unknown> = {};
    mswServer.use(
      http.post("/api/restart", async ({ request }) => {
        capturedMethod = request.method;
        capturedBody = (await request.json()) as typeof capturedBody;
        return HttpResponse.json({ status: "restarting" }, { status: 202 });
      }),
    );
    await triggerRestart();
    expect(capturedMethod).toBe("POST");
    expect(capturedBody).toEqual({});
  });

  it("triggerRestart rejects on a non-2xx (e.g. 409 on a dev build)", async () => {
    mswServer.use(
      http.post("/api/restart", () =>
        HttpResponse.json({ error: "dev" }, { status: 409 }),
      ),
    );
    await expect(triggerRestart()).rejects.toThrow();
  });
});

describe("update trigger watch-target parse", () => {
  const WATCH = { server: "rk-daemon", session: "rk-jobs", window: "update", window_id: "@5" };

  it("triggerUpdate resolves the status + watch target from a 202", async () => {
    mswServer.use(
      http.post("/api/update", () =>
        HttpResponse.json({ status: "updating", watch: WATCH }, { status: 202 }),
      ),
    );
    const result = await triggerUpdate();
    expect(result).toEqual({ status: "updating", watch: WATCH });
  });

  it("a 200 already-running is a RESOLVED result carrying the existing window", async () => {
    mswServer.use(
      http.post("/api/update", () =>
        HttpResponse.json({ status: "already-running", watch: WATCH }, { status: 200 }),
      ),
    );
    const result = await triggerUpdate();
    expect(result.status).toBe("already-running");
    expect(result.watch).toEqual(WATCH);
  });

  it("an old-daemon body ({status} only) resolves with watch undefined", async () => {
    mswServer.use(
      http.post("/api/update", () => HttpResponse.json({ status: "updating" }, { status: 202 })),
    );
    const result = await triggerUpdate();
    expect(result).toEqual({ status: "updating", watch: undefined });
  });

  it("a malformed watch key resolves with watch undefined", async () => {
    mswServer.use(
      http.post("/api/update", () =>
        HttpResponse.json({ status: "updating", watch: { server: "rk-daemon" } }, { status: 202 }),
      ),
    );
    const result = await triggerUpdate();
    expect(result.status).toBe("updating");
    expect(result.watch).toBeUndefined();
  });

  it("triggerRestart parses the same shape", async () => {
    const restartWatch = { ...WATCH, window: "restart", window_id: "@9" };
    mswServer.use(
      http.post("/api/restart", () =>
        HttpResponse.json({ status: "restarting", watch: restartWatch }, { status: 202 }),
      ),
    );
    const result = await triggerRestart();
    expect(result).toEqual({ status: "restarting", watch: restartWatch });
  });

  it("triggerForceUpdate parses the same shape", async () => {
    mswServer.use(
      http.post("/api/update", () =>
        HttpResponse.json({ status: "updating", watch: WATCH }, { status: 202 }),
      ),
    );
    const result = await triggerForceUpdate();
    expect(result).toEqual({ status: "updating", watch: WATCH });
  });
});

describe("checkForUpdates source wiring", () => {
  function withCheckResponse(body: Record<string, unknown>) {
    let capturedBody: Record<string, unknown> = {};
    mswServer.use(
      http.post("/api/updates/check", async ({ request }) => {
        capturedBody = (await request.json()) as typeof capturedBody;
        return HttpResponse.json(body);
      }),
    );
    return () => capturedBody;
  }

  const githubRow = {
    tool: "run-kit",
    current: "3.8.0",
    latest: "3.9.1",
    updateAvailable: true,
    notable: false,
  };

  it("default check POSTs an empty body and parses the echoed source", async () => {
    const body = withCheckResponse({ tools: [], key: "", source: "released" });
    const result = await checkForUpdates();
    expect(body()).toEqual({});
    expect(result).toEqual({ tools: [], key: "", source: "released" });
  });

  it('checkForUpdates("github") POSTs {"source":"github"} and parses the echoed source', async () => {
    const body = withCheckResponse({ tools: [githubRow], key: "", source: "github" });
    const result = await checkForUpdates("github");
    expect(body()).toEqual({ source: "github" });
    expect(result.source).toBe("github");
    expect(result.tools).toEqual([githubRow]);
  });

  it("defaults source to an empty string when an old daemon omits it", async () => {
    withCheckResponse({ tools: [], key: "" });
    const result = await checkForUpdates();
    expect(result.source).toBe("");
  });
});

describe("refreshStatus tri-state body", () => {
  function withStatusBody(body: { status: string }) {
    mswServer.use(
      http.post("/api/status/refresh", () => HttpResponse.json(body, { status: 202 })),
    );
  }

  it("returns {status:started} for a started 202 body", async () => {
    withStatusBody({ status: "started" });
    expect(await refreshStatus()).toEqual({ status: "started" });
  });

  it("returns {status:coalesced} for a coalesced 202 body", async () => {
    withStatusBody({ status: "coalesced" });
    expect(await refreshStatus()).toEqual({ status: "coalesced" });
  });

  it("returns {status:throttled} for a throttled 202 body", async () => {
    withStatusBody({ status: "throttled" });
    expect(await refreshStatus()).toEqual({ status: "throttled" });
  });

  it("defaults a legacy {status:refreshing} body to started (spin-until-event)", async () => {
    withStatusBody({ status: "refreshing" });
    expect(await refreshStatus()).toEqual({ status: "started" });
  });

  it("defaults an empty/unparseable body to started", async () => {
    mswServer.use(
      http.post("/api/status/refresh", () => new HttpResponse(null, { status: 202 })),
    );
    expect(await refreshStatus()).toEqual({ status: "started" });
  });

  it("rejects on a non-2xx", async () => {
    mswServer.use(
      http.post("/api/status/refresh", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
    );
    await expect(refreshStatus()).rejects.toThrow();
  });
});

describe("infra-server identification", () => {
  const si = (name: string): ServerInfo => ({ name, sessionCount: 0 });

  it("DAEMON_SERVER is the daemon socket name", () => {
    expect(DAEMON_SERVER).toBe("rk-daemon");
  });

  it("isInfraServer matches the exact daemon socket", () => {
    expect(isInfraServer("rk-daemon")).toBe(true);
  });

  it("isInfraServer matches any rk-test- prefixed name", () => {
    expect(isInfraServer("rk-test-e2e")).toBe(true);
    expect(isInfraServer("rk-test-e2e-web-123-456")).toBe(true);
    expect(isInfraServer("rk-test-")).toBe(true);
  });

  it("isInfraServer rejects near-misses", () => {
    expect(isInfraServer("rk-daemon2")).toBe(false);
    expect(isInfraServer("my-rk-daemon")).toBe(false);
    expect(isInfraServer("rktest")).toBe(false);
    expect(isInfraServer("rk-tes")).toBe(false);
    expect(isInfraServer("default")).toBe(false);
    expect(isInfraServer("work")).toBe(false);
  });

  it("compareServers sorts regular servers before infra servers", () => {
    const sorted = [si("rk-daemon"), si("work"), si("default")]
      .sort(compareServers)
      .map((s) => s.name);
    expect(sorted).toEqual(["default", "work", "rk-daemon"]);
  });

  it("compareServers sorts alphabetically within the infra class (byte order)", () => {
    const sorted = [si("rk-test-b"), si("rk-daemon"), si("rk-test-a")]
      .sort(compareServers)
      .map((s) => s.name);
    // "rk-daemon" < "rk-test-a" < "rk-test-b" in byte order.
    expect(sorted).toEqual(["rk-daemon", "rk-test-a", "rk-test-b"]);
  });

  it("compareServers keeps an all-regular list byte-alphabetical (unchanged from backend order)", () => {
    const sorted = [si("charlie"), si("alpha"), si("bravo")]
      .sort(compareServers)
      .map((s) => s.name);
    expect(sorted).toEqual(["alpha", "bravo", "charlie"]);
  });

  it("compareServers interleaves regular and infra correctly from an already-alphabetical input", () => {
    // Mirrors the backend's alphabetical /api/servers response.
    const sorted = [
      si("alpha"),
      si("rk-daemon"),
      si("rk-test-e2e"),
      si("zeta"),
    ]
      .sort(compareServers)
      .map((s) => s.name);
    expect(sorted).toEqual(["alpha", "zeta", "rk-daemon", "rk-test-e2e"]);
  });
});

describe("rank-aware server ordering (compareServersRanked)", () => {
  const sr = (name: string, rank?: number | null): ServerInfo => ({
    name,
    sessionCount: 0,
    rank: rank ?? null,
  });

  it("sorts regular servers by rank ascending", () => {
    const sorted = [sr("b", 1), sr("a", 0), sr("c", 2)]
      .sort(compareServersRanked)
      .map((s) => s.name);
    expect(sorted).toEqual(["a", "b", "c"]);
  });

  it("sorts unranked regular servers after ranked ones (byte-alphabetical among themselves)", () => {
    const sorted = [sr("zebra"), sr("alpha"), sr("mid", 0)]
      .sort(compareServersRanked)
      .map((s) => s.name);
    // "mid" (rank 0) leads; the two unranked follow in byte order.
    expect(sorted).toEqual(["mid", "alpha", "zebra"]);
  });

  it("mixes ranked and unranked correctly", () => {
    // b:1, a:null, a2:0, rk-daemon:null(infra) → a2, b, a, rk-daemon
    const sorted = [sr("b", 1), sr("a"), sr("a2", 0), sr("rk-daemon")]
      .sort(compareServersRanked)
      .map((s) => s.name);
    expect(sorted).toEqual(["a2", "b", "a", "rk-daemon"]);
  });

  it("keeps infra servers pinned last and ignores their rank", () => {
    // Even if an infra server somehow carries a low rank, it stays in the
    // infra class (last), and intra-infra order is byte-alphabetical.
    const sorted = [sr("rk-test-b", 0), sr("work", 5), sr("rk-daemon", 1)]
      .sort(compareServersRanked)
      .map((s) => s.name);
    expect(sorted).toEqual(["work", "rk-daemon", "rk-test-b"]);
  });

  it("keeps an all-regular-unranked list byte-alphabetical (unchanged from compareServers)", () => {
    const input = [sr("charlie"), sr("alpha"), sr("bravo")];
    const ranked = [...input].sort(compareServersRanked).map((s) => s.name);
    const plain = [...input].sort(compareServers).map((s) => s.name);
    expect(ranked).toEqual(["alpha", "bravo", "charlie"]);
    expect(ranked).toEqual(plain);
  });

  it("sinks ephemeral servers among unranked regulars (byte order within each group)", () => {
    const input = [
      { name: "alpha", sessionCount: 0, rank: null, ephemeral: true },
      sr("beta"),
      { name: "zeta", sessionCount: 0, rank: null, ephemeral: true },
      sr("rk-daemon"),
    ];
    const sorted = input.sort(compareServersRanked).map((s) => s.name);
    expect(sorted).toEqual(["beta", "alpha", "zeta", "rk-daemon"]);
  });

  it("rank wins over the ephemeral key", () => {
    const input = [
      sr("plain", 1),
      { name: "scratch", sessionCount: 0, rank: 0, ephemeral: true },
    ];
    const sorted = input.sort(compareServersRanked).map((s) => s.name);
    expect(sorted).toEqual(["scratch", "plain"]);
  });

  it("ignores ephemeral on infra servers (intra-infra order stays byte-alphabetical)", () => {
    const input = [
      { name: "rk-test-b", sessionCount: 0, rank: null, ephemeral: true },
      sr("work"),
      sr("rk-daemon"),
    ];
    const sorted = input.sort(compareServersRanked).map((s) => s.name);
    expect(sorted).toEqual(["work", "rk-daemon", "rk-test-b"]);
  });
});

// settingsEntry builds one GET /api/settings payload row for the msw stubs —
// only the fields the client reads (key, value) need to be meaningful.
function settingsEntry(key: string, kind: string, value: unknown) {
  return { key, kind, default: "", description: "", category: "", ui: true, live: true, value };
}

describe("settings client (registry-driven GET/POST /api/settings)", () => {
  it("getHealth surfaces the optional instanceName field when present", async () => {
    mswServer.use(
      http.get("/api/health", () =>
        HttpResponse.json({ status: "ok", hostname: "test-host", instanceName: "my-box" }),
      ),
    );
    const health = await getHealth();
    expect(health.instanceName).toBe("my-box");
    expect(health.hostname).toBe("test-host");
  });

  it.each([
    { key: "ssh_host", value: "devbox", get: getSSHHost },
    { key: "instance_name", value: "my-box", get: getInstanceName },
  ] as const)("get $key resolves stored and unset values", async ({ key, value, get }) => {
    mswServer.use(
      http.get("/api/settings", () =>
        HttpResponse.json({ settings: [settingsEntry(key, "string", value)] }),
      ),
    );
    await expect(get()).resolves.toBe(value);

    mswServer.use(
      http.get("/api/settings", () =>
        HttpResponse.json({ settings: [settingsEntry(key, "string", null)] }),
      ),
    );
    await expect(get()).resolves.toBeNull();
  });

  it.each([
    {
      key: "ssh_host",
      value: "devbox",
      invalid: "dev box",
      error: "SSH host cannot contain whitespace or control characters",
      set: setSSHHost,
    },
    {
      key: "instance_name",
      value: "my-box",
      invalid: "bad",
      error: "Instance name cannot contain control characters",
      set: setInstanceName,
    },
  ] as const)("set $key patches, clears, and surfaces validation errors", async ({ key, value, invalid, error, set }) => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.post("/api/settings", async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ status: "ok" });
      }),
    );
    await set(value);
    await set(null);
    expect(bodies).toEqual([{ [key]: value }, { [key]: null }]);

    mswServer.use(
      http.post("/api/settings", () => HttpResponse.json({ error }, { status: 400 })),
    );
    await expect(set(invalid)).rejects.toThrow(error);
  });

  it("concurrent getters collapse into one deduplicated GET /api/settings", async () => {
    let getCount = 0;
    mswServer.use(
      http.get("/api/settings", () => {
        getCount++;
        return HttpResponse.json({
          settings: [
            settingsEntry("theme", "enum", "system"),
            settingsEntry("theme_dark", "string", "default-dark"),
            settingsEntry("theme_light", "string", "default-light"),
            settingsEntry("instance_color", "color", "4"),
            settingsEntry("ssh_host", "string", "devbox"),
            settingsEntry("instance_name", "string", "my-box"),
            settingsEntry("server_colors", "map", { dev: "7" }),
            settingsEntry("server_flairs", "map", { dev: "nyan" }),
          ],
        });
      }),
    );
    const [theme, sshHost, name, color, colors, flairs, serverColor] = await Promise.all([
      getThemePreference(),
      getSSHHost(),
      getInstanceName(),
      getInstanceColor(),
      getAllServerColors(),
      getAllServerFlairs(),
      getServerColor("dev"),
    ]);
    expect(getCount).toBe(1);
    expect(theme).toEqual({ theme: "system", themeDark: "default-dark", themeLight: "default-light" });
    expect(sshHost).toBe("devbox");
    expect(name).toBe("my-box");
    expect(color).toBe("4");
    expect(colors).toEqual({ dev: "7" });
    expect(flairs).toEqual({ dev: "nyan" });
    expect(serverColor).toBe("7");
  });

  it("getServerColor resolves null for a server with no entry", async () => {
    mswServer.use(
      http.get("/api/settings", () =>
        HttpResponse.json({ settings: [settingsEntry("server_colors", "map", { dev: "7" })] }),
      ),
    );
    await expect(getServerColor("prod")).resolves.toBeNull();
  });

  it("getSettingsEntries returns the raw registry rows, enum options included", async () => {
    mswServer.use(
      http.get("/api/settings", () =>
        HttpResponse.json({
          settings: [
            {
              key: "log_level",
              kind: "enum",
              default: "info",
              description: "Daemon log verbosity",
              category: "advanced",
              ui: true,
              live: false,
              options: ["info", "debug"],
              value: "debug",
            },
            settingsEntry("ssh_host", "string", null),
          ],
        }),
      ),
    );
    const entries = await getSettingsEntries();
    expect(entries).toHaveLength(2);
    expect(entries[0]).toMatchObject({
      key: "log_level",
      kind: "enum",
      live: false,
      options: ["info", "debug"],
      value: "debug",
    });
    // Non-enum rows carry no options key at all (omitempty on the wire).
    expect(entries[1]).not.toHaveProperty("options");
  });

  it("postSettings POSTs a partial-merge patch; a 400 rejects with the server message", async () => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.post("/api/settings", async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ status: "ok" });
      }),
    );
    await postSettings({ auto_name: true, ssh_host: null });
    expect(bodies).toEqual([{ auto_name: true, ssh_host: null }]);

    mswServer.use(
      http.post("/api/settings", () =>
        HttpResponse.json({ error: "unknown settings key: nope" }, { status: 400 }),
      ),
    );
    await expect(postSettings({ nope: 1 })).rejects.toThrow("unknown settings key: nope");
  });
});

describe("getOperatorNotes", () => {
  it("GETs /api/operator/notes with the server then the url-encoded id and returns the notes", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.get("/api/operator/notes", ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json({
          id: "a b",
          notes: [
            { at: 1700000100, by: "user", text: "first" },
            { at: "bad", by: "run", text: "dropped" },
            { at: 1700000200, by: "run", text: "second" },
          ],
        });
      }),
    );
    const notes = await getOperatorNotes("s", "a b");
    expect(new URL(capturedUrl).search).toBe("?server=s&id=a%20b");
    expect(notes).toEqual([
      { at: 1700000100, by: "user", text: "first" },
      { at: 1700000200, by: "run", text: "second" },
    ]);
  });

  it("rejects with an ApiError on 404", async () => {
    mswServer.use(
      http.get("/api/operator/notes", () => HttpResponse.json({ error: "no tracked item with that id" }, { status: 404 })),
    );
    await expect(getOperatorNotes("s", "nope")).rejects.toBeInstanceOf(ApiError);
  });
});

describe("fetchCodeWorkspace (tab-keyed workspace derivation)", () => {
  it("GETs /api/windows/{id}/code-workspace with the server query and resolves ok with path/root", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.get("/api/windows/:windowId/code-workspace", ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json({
          path: "/home/u/.local/state/hexokit/code/default/@7-3fa1c9.code-workspace",
          root: "/home/u/code/x",
        });
      }),
    );
    const result = await fetchCodeWorkspace("default", "@7");
    expect(capturedUrl).toContain("/api/windows/%407/code-workspace");
    expect(capturedUrl).toContain("server=default");
    expect(result).toEqual({
      status: "ok",
      path: "/home/u/.local/state/hexokit/code/default/@7-3fa1c9.code-workspace",
      root: "/home/u/code/x",
    });
  });

  it("a 409 resolves to { status: \"no-root\" } — a typed status, not a throw", async () => {
    mswServer.use(
      http.get("/api/windows/:windowId/code-workspace", () =>
        HttpResponse.json({ error: "window has no code root" }, { status: 409 }),
      ),
    );
    await expect(fetchCodeWorkspace("default", "@7")).resolves.toEqual({ status: "no-root" });
  });

  it("other non-ok responses throw as usual", async () => {
    mswServer.use(
      http.get("/api/windows/:windowId/code-workspace", () =>
        HttpResponse.json({ error: "ensure failed" }, { status: 500 }),
      ),
    );
    try {
      await fetchCodeWorkspace("default", "@7");
      expect.fail("fetchCodeWorkspace should reject");
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError);
      if (!(err instanceof ApiError)) return;
      expect(err.status).toBe(500);
      expect(err.message).toBe("ensure failed");
    }
  });
});

describe("fetchCodeBridge (first-boot rescue status)", () => {
  it("GETs /api/windows/{id}/code-bridge with the server query and resolves ok with installed/startedAt/emptyBootAt", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.get("/api/windows/:windowId/code-bridge", ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json({
          installed: true,
          startedAt: "2026-09-10T02:45:39.941Z",
          emptyBootAt: "2026-09-10T02:45:40.000Z",
        });
      }),
    );
    const result = await fetchCodeBridge("default", "@7");
    expect(capturedUrl).toContain("/api/windows/%407/code-bridge");
    expect(capturedUrl).toContain("server=default");
    expect(result).toEqual({
      status: "ok",
      installed: true,
      startedAt: "2026-09-10T02:45:39.941Z",
      emptyBootAt: "2026-09-10T02:45:40.000Z",
    });
  });

  it("an older backend without emptyBootAt resolves it as the empty string", async () => {
    mswServer.use(
      http.get("/api/windows/:windowId/code-bridge", () =>
        HttpResponse.json({ installed: true, startedAt: "2026-09-10T02:45:39.941Z" }),
      ),
    );
    await expect(fetchCodeBridge("default", "@7")).resolves.toEqual({
      status: "ok",
      installed: true,
      startedAt: "2026-09-10T02:45:39.941Z",
      emptyBootAt: "",
    });
  });

  it("a non-2xx (an old backend's 404) resolves to unavailable and never throws", async () => {
    mswServer.use(
      http.get("/api/windows/:windowId/code-bridge", () =>
        HttpResponse.json({ error: "not found" }, { status: 404 }),
      ),
    );
    await expect(fetchCodeBridge("default", "@7")).resolves.toEqual({ status: "unavailable" });
  });

  it("a network error resolves to unavailable and never throws", async () => {
    mswServer.use(
      http.get("/api/windows/:windowId/code-bridge", () => HttpResponse.error()),
    );
    await expect(fetchCodeBridge("default", "@7")).resolves.toEqual({ status: "unavailable" });
  });
});

describe("openFileInCode (POST /api/windows/{id}/code-open)", () => {
  it("POSTs path, line, col, and waitMs and maps 200 to ok", async () => {
    let capturedUrl = "";
    let capturedBody: unknown = null;
    mswServer.use(
      http.post("/api/windows/:windowId/code-open", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = await request.json();
        return HttpResponse.json({
          ok: true,
          resolvedPath: "/repo/src/app.tsx",
          lineSupported: true,
        });
      }),
    );

    const res = await openFileInCode("default", "@7", {
      path: "src/app.tsx",
      line: 42,
      col: 10,
      waitMs: 3000,
    });
    expect(capturedUrl).toContain("/api/windows/%407/code-open");
    expect(capturedUrl).toContain("server=default");
    expect(capturedBody).toEqual({ path: "src/app.tsx", line: 42, col: 10, waitMs: 3000 });
    expect(res).toEqual({
      status: "ok",
      resolvedPath: "/repo/src/app.tsx",
      lineSupported: true,
    });
  });

  it("maps structured backend error codes into the discriminated union", async () => {
    const cases: Array<{ status: number; code: string; error: string }> = [
      { status: 404, code: "not_found", error: "File not found: missing.ts" },
      { status: 422, code: "is_directory", error: "Path is a directory: src" },
      { status: 503, code: "code_server_unavailable", error: "code-server is not running" },
      { status: 503, code: "bridge_not_installed", error: "code bridge extension is not installed" },
      { status: 503, code: "editor_not_ready", error: "code editor is not open for this tab" },
    ];
    for (const tc of cases) {
      mswServer.use(
        http.post("/api/windows/:windowId/code-open", () =>
          HttpResponse.json({ code: tc.code, error: tc.error, resolvedPath: "/repo/x" }, { status: tc.status }),
        ),
      );
      const res = await openFileInCode("default", "@7", { path: "x" });
      expect(res.status).toBe(tc.code);
    }
  });

  it("maps generic HTTP errors and network failures to status error without throwing", async () => {
    mswServer.use(
      http.post("/api/windows/:windowId/code-open", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
    );
    await expect(openFileInCode("default", "@7", { path: "x" })).resolves.toEqual({
      status: "error",
      message: "boom",
    });

    mswServer.use(
      http.post("/api/windows/:windowId/code-open", () => HttpResponse.error()),
    );
    const netRes = await openFileInCode("default", "@7", { path: "x" });
    expect(netRes.status).toBe("error");
  });
});

describe("gui client (host-global /api/gui/*)", () => {
  const STATUS = {
    id: "host",
    enabled: true,
    backend: "Xtigervnc",
    reachable: false,
    display: ":10",
    width: 1920,
    height: 1080,
    viewers: 0,
    wm: "",
    geometry: "1920x1080",
    socket: "/run/host.sock",
    session: "rk-gui",
    reason: "no VNC backend: sudo apt install tigervnc-standalone-server openbox",
    apps: [{ name: "chromium", count: 3 }],
    uptime_seconds: 15120,
  };

  it("fetchGuiStatus GETs /api/gui/host and resolves the status document", async () => {
    let capturedUrl = "";
    mswServer.use(
      http.get("/api/gui/:id", ({ request }) => {
        capturedUrl = request.url;
        return HttpResponse.json(STATUS);
      }),
    );
    const result = await fetchGuiStatus();
    expect(capturedUrl).toContain("/api/gui/host");
    expect(result).toEqual(STATUS);
  });

  it("fetchGuiStatus throws on a non-ok response", async () => {
    mswServer.use(
      http.get("/api/gui/:id", () =>
        HttpResponse.json({ error: "invalid gui id" }, { status: 400 }),
      ),
    );
    await expect(fetchGuiStatus("nope")).rejects.toBeInstanceOf(ApiError);
  });

  it("restartGui POSTs and resolves { ok: true } on 200", async () => {
    let method = "";
    mswServer.use(
      http.post("/api/gui/:id/restart", ({ request }) => {
        method = request.method;
        return HttpResponse.json({ status: "ok" });
      }),
    );
    await expect(restartGui()).resolves.toEqual({ ok: true });
    expect(method).toBe("POST");
  });

  it("restartGui maps a 409 (gui disabled) to { ok: false, disabled: true }, never a throw", async () => {
    mswServer.use(
      http.post("/api/gui/:id/restart", () =>
        HttpResponse.json({ error: "gui disabled" }, { status: 409 }),
      ),
    );
    await expect(restartGui()).resolves.toEqual({ ok: false, disabled: true });
  });

  it("restartGui throws on other non-ok responses", async () => {
    mswServer.use(
      http.post("/api/gui/:id/restart", () =>
        HttpResponse.json({ error: "kill failed" }, { status: 500 }),
      ),
    );
    try {
      await restartGui();
      expect.fail("restartGui should reject");
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError);
      if (!(err instanceof ApiError)) return;
      expect(err.status).toBe(500);
      expect(err.message).toBe("kill failed");
    }
  });

  it("launchGuiApp POSTs the app body and resolves the parsed ok:false ladder-miss body (a 200 by design)", async () => {
    let capturedUrl = "";
    let capturedBody: unknown = null;
    const hint = "no browser on the GUI host — sudo apt install chromium-browser";
    mswServer.use(
      http.post("/api/gui/:id/launch", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = await request.json();
        return HttpResponse.json({ ok: false, app: "browser", hint });
      }),
    );
    await expect(launchGuiApp("browser")).resolves.toEqual({ ok: false, app: "browser", hint });
    expect(capturedUrl).toContain("/api/gui/host/launch");
    expect(capturedBody).toEqual({ app: "browser" });
  });

  it("launchGuiApp resolves the parsed ok:true body on 200", async () => {
    mswServer.use(
      http.post("/api/gui/:id/launch", () =>
        HttpResponse.json({ ok: true, app: "terminal", argv0: "xterm", pid: 4321 }),
      ),
    );
    await expect(launchGuiApp("terminal")).resolves.toEqual({
      ok: true,
      app: "terminal",
      argv0: "xterm",
      pid: 4321,
    });
  });

  it("launchGuiApp throws on a 409 (gui disabled) via throwOnError", async () => {
    mswServer.use(
      http.post("/api/gui/:id/launch", () =>
        HttpResponse.json({ error: "gui disabled" }, { status: 409 }),
      ),
    );
    try {
      await launchGuiApp("terminal");
      expect.fail("launchGuiApp should reject");
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError);
      if (!(err instanceof ApiError)) return;
      expect(err.status).toBe(409);
      expect(err.message).toBe("gui disabled");
    }
  });

  it("resizeGui POSTs the geometry body to /api/gui/host/resize and resolves the parsed body", async () => {
    let capturedUrl = "";
    let capturedBody: unknown = null;
    mswServer.use(
      http.post("/api/gui/:id/resize", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = await request.json();
        return HttpResponse.json({ ok: true, geometry: "1600x900", was: "1920x1080" });
      }),
    );
    await expect(resizeGui("1600x900")).resolves.toEqual({
      ok: true,
      geometry: "1600x900",
      was: "1920x1080",
    });
    expect(capturedUrl).toContain("/api/gui/host/resize");
    expect(capturedBody).toEqual({ geometry: "1600x900" });
  });

  it("resizeGui throws on a non-ok response via throwOnError (the server message)", async () => {
    mswServer.use(
      http.post("/api/gui/:id/resize", () =>
        HttpResponse.json(
          { error: "geometry 100x100 out of range (320–7680 per side)" },
          { status: 400 },
        ),
      ),
    );
    try {
      await resizeGui("100x100");
      expect.fail("resizeGui should reject");
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError);
      if (!(err instanceof ApiError)) return;
      expect(err.status).toBe(400);
      expect(err.message).toBe("geometry 100x100 out of range (320–7680 per side)");
    }
  });

  it("muteCron POSTs {id, muted} to /api/cron/mute with the server query", async () => {
    let capturedUrl = "";
    let capturedBody: unknown = null;
    mswServer.use(
      http.post("/api/cron/mute", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = await request.json();
        return HttpResponse.json({ ok: true });
      }),
    );
    await expect(muteCron("runkit", "c_1", true)).resolves.toEqual({ ok: true });
    expect(capturedUrl).toContain("/api/cron/mute?server=runkit");
    expect(capturedBody).toEqual({ id: "c_1", muted: true });
  });

  it("muteCron omits `for` unless a duration is given", async () => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.post("/api/cron/mute", async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ ok: true });
      }),
    );
    await muteCron("runkit", "c_1", true);
    await muteCron("runkit", "c_1", false);
    expect(bodies).toEqual([
      { id: "c_1", muted: true },
      { id: "c_1", muted: false },
    ]);
  });

  it("muteCron includes `for` when a duration is given", async () => {
    let capturedBody: unknown = null;
    mswServer.use(
      http.post("/api/cron/mute", async ({ request }) => {
        capturedBody = await request.json();
        return HttpResponse.json({ ok: true });
      }),
    );
    await muteCron("runkit", "c_1", true, "2h");
    expect(capturedBody).toEqual({ id: "c_1", muted: true, for: "2h" });
  });

  it("editCron POSTs the body to /api/cron/edit with the server query and resolves the entry", async () => {
    let capturedUrl = "";
    let capturedBody: unknown = null;
    const entry = {
      id: "c_1",
      name: "renamed",
      schedule: { kind: "every", interval: "30m" },
      target: { kind: "role", role: "operator" },
      payload: "ping",
      lastFired: 0,
    };
    mswServer.use(
      http.post("/api/cron/edit", async ({ request }) => {
        capturedUrl = request.url;
        capturedBody = await request.json();
        return HttpResponse.json(entry);
      }),
    );
    await expect(
      editCron("runkit", { id: "c_1", name: "renamed" }),
    ).resolves.toEqual(entry);
    expect(capturedUrl).toContain("/api/cron/edit?server=runkit");
    expect(capturedBody).toEqual({ id: "c_1", name: "renamed" });
  });

  it("editCron surfaces the server's 400 error text", async () => {
    mswServer.use(
      http.post("/api/cron/edit", () =>
        HttpResponse.json({ error: "unknown schedule kind" }, { status: 400 }),
      ),
    );
    await expect(
      editCron("runkit", { id: "c_1", schedule: { kind: "nope" } }),
    ).rejects.toThrow("unknown schedule kind");
  });
});

describe("ChatGPT connector client", () => {
  it("saveOpenAIMCPKey POSTs the key and resolves keySet, never the key", async () => {
    let body: unknown = null;
    mswServer.use(
      http.post("/api/openai-mcp/key", async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({ ok: true, keySet: true });
      }),
    );
    await expect(saveOpenAIMCPKey("sk-proj-abcdefghijklmnopqrstuvwxyz")).resolves.toEqual({ keySet: true });
    expect(body).toEqual({ key: "sk-proj-abcdefghijklmnopqrstuvwxyz" });
  });

  it("saveOpenAIMCPKey with an empty key clears it", async () => {
    let body: unknown = null;
    mswServer.use(
      http.post("/api/openai-mcp/key", async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({ ok: true, keySet: false });
      }),
    );
    await expect(saveOpenAIMCPKey("")).resolves.toEqual({ keySet: false });
    expect(body).toEqual({ key: "" });
  });

  it("saveOpenAIMCPKey throws the server's validation message", async () => {
    mswServer.use(
      http.post("/api/openai-mcp/key", () =>
        HttpResponse.json({ error: "API key must look like sk-…" }, { status: 400 }),
      ),
    );
    await expect(saveOpenAIMCPKey("nope")).rejects.toThrow("API key must look like sk-…");
  });

  it("restartOpenAIMCP resolves ok on 200, maps 409 to off, throws otherwise", async () => {
    mswServer.use(http.post("/api/openai-mcp/restart", () => HttpResponse.json({ status: "ok" })));
    await expect(restartOpenAIMCP()).resolves.toEqual({ ok: true });

    mswServer.use(
      http.post("/api/openai-mcp/restart", () =>
        HttpResponse.json({ error: "chatgpt connector is off" }, { status: 409 }),
      ),
    );
    await expect(restartOpenAIMCP()).resolves.toEqual({ ok: false, off: true });

    mswServer.use(
      http.post("/api/openai-mcp/restart", () =>
        HttpResponse.json({ error: "no API key saved" }, { status: 500 }),
      ),
    );
    await expect(restartOpenAIMCP()).rejects.toThrow("no API key saved");
  });
});

describe("Tailscale & Hosts client helpers", () => {
  it("getTailscaleStatus and POST control routes narrow TailscaleSignal and surface errors", async () => {
    mswServer.use(
      http.get("/api/tailscale/status", () =>
        HttpResponse.json({
          state: "waiting_cert",
          enabled: true,
          desiredHostname: "hk-loom2",
          fqdn: "hk-loom2.tail1234.ts.net",
        }),
      ),
      http.post("/api/tailscale/login", async ({ request }) => {
        const body = (await request.json()) as { authKey?: string };
        return HttpResponse.json({ state: "needs_login", enabled: true, authUrl: `https://login.tailscale.com/a/${body.authKey ?? "none"}` });
      }),
      http.post("/api/tailscale/rename", async ({ request }) => {
        const body = (await request.json()) as { hostname: string | null };
        if (body.hostname === "Bad.Host") {
          return HttpResponse.json({ error: "hostname must be lowercase" }, { status: 400 });
        }
        return HttpResponse.json({ state: "ready", enabled: true, desiredHostname: body.hostname ?? "hk-host", canonicalUrl: "https://hk-custom.tail1234.ts.net" });
      }),
      http.post("/api/tailscale/retry", () =>
        HttpResponse.json({ state: "starting", enabled: true }),
      ),
      http.post("/api/tailscale/logout", () =>
        HttpResponse.json({ state: "off", enabled: false }),
      ),
    );

    const status = await getTailscaleStatus();
    expect(status.state).toBe("waiting_cert");
    expect(status.fqdn).toBe("hk-loom2.tail1234.ts.net");

    const login = await postTailscaleLogin("tskey-123");
    expect(login.authUrl).toBe("https://login.tailscale.com/a/tskey-123");

    await expect(postTailscaleRename("Bad.Host")).rejects.toThrow("hostname must be lowercase");
    const renamed = await postTailscaleRename("hk-custom");
    expect(renamed.canonicalUrl).toBe("https://hk-custom.tail1234.ts.net");

    expect((await postTailscaleRetry()).state).toBe("starting");
    expect((await postTailscaleLogout()).state).toBe("off");
  });

  it("getHosts, addHost, removeHost, and checkHosts round-trip structured responses and errors", async () => {
    mswServer.use(
      http.get("/api/hosts", () =>
        HttpResponse.json({
          self: { hostname: "local-box", os: "linux" },
          hosts: [
            { name: "loom2", url: "https://hk-loom2.tail1234.ts.net", transport: "tailnet" },
          ],
        }),
      ),
      http.post("/api/hosts/add", async ({ request }) => {
        const body = (await request.json()) as { url: string; name?: string };
        return HttpResponse.json({
          host: { name: body.name ?? "loom2", url: body.url, transport: "tailnet" },
          probed: true,
          existing: false,
        });
      }),
      http.post("/api/hosts/remove", async ({ request }) => {
        const body = (await request.json()) as { name: string };
        if (body.name === "ghost") {
          return HttpResponse.json({ error: 'unknown host "ghost"' }, { status: 404 });
        }
        return HttpResponse.json({ removed: true, name: body.name });
      }),
      http.post("/api/hosts/check", () =>
        HttpResponse.json({
          results: [{ name: "loom2", url: "https://hk-loom2.tail1234.ts.net", transport: "tailnet", reachable: true, drift: false, latencyMs: 14 }],
        }),
      ),
    );

    const list = await getHosts();
    expect(list.self.hostname).toBe("local-box");
    expect(list.hosts).toHaveLength(1);

    const added = await addHost({ url: "https://hk-loom2.tail1234.ts.net" });
    expect(added.probed).toBe(true);
    expect(added.host.name).toBe("loom2");

    await expect(removeHost("ghost")).rejects.toThrow('unknown host "ghost"');
    await expect(removeHost("loom2")).resolves.toEqual({ removed: true, name: "loom2" });

    const checked = await checkHosts();
    expect(checked.results[0].reachable).toBe(true);
  });

  it("probeRemoteHealth rejects invalid origins before fetching and resolves valid /api/health", async () => {
    await expect(probeRemoteHealth("javascript:alert(1)")).rejects.toThrow("http:// or https://");
    await expect(probeRemoteHealth("https://user:pass@hk-loom2.tail1234.ts.net")).rejects.toThrow("credentials");
    await expect(probeRemoteHealth("not a url")).rejects.toThrow("valid http:// or https://");
    expect(normalizeRemoteOrigin("https://hk-loom2.tail1234.ts.net/foo?bar=1")).toBe("https://hk-loom2.tail1234.ts.net");

    mswServer.use(
      http.get("https://hk-loom2.tail1234.ts.net/api/health", () =>
        HttpResponse.json({
          status: "ok",
          hostname: "loom2",
          instanceName: "Loom 2",
          instanceColor: "teal-2",
          version: "3.26.0",
          os: "linux",
        }),
      ),
    );
    const health = await probeRemoteHealth("https://hk-loom2.tail1234.ts.net/some/path");
    expect(health).toMatchObject({
      status: "ok",
      hostname: "loom2",
      instanceName: "Loom 2",
      instanceColor: "teal-2",
    });

    mswServer.use(
      http.get("https://hk-bad.tail1234.ts.net/api/health", () =>
        HttpResponse.json({ status: "degraded", hostname: "bad" }),
      ),
    );
    await expect(probeRemoteHealth("https://hk-bad.tail1234.ts.net")).rejects.toThrow("Unexpected /api/health");
  });

  it("selectPane posts paneId to /api/windows/{id}/select-pane with server query param", async () => {
    mswServer.use(
      http.post("/api/windows/%4012/select-pane", async ({ request }) => {
        const url = new URL(request.url);
        expect(url.searchParams.get("server")).toBe("hexokit");
        const body = (await request.json()) as { paneId: string };
        expect(body).toEqual({ paneId: "%8" });
        return HttpResponse.json({ ok: true, paneId: "%8" });
      }),
    );

    const { selectPane } = await import("./client");
    await expect(selectPane("hexokit", "@12", "%8")).resolves.toEqual({
      ok: true,
      paneId: "%8",
    });
  });
});

describe("exportWindowChat", () => {
  it("POSTs format and returns the blob plus X-Gig-Export-Id header", async () => {
    mswServer.use(
      http.post("/api/windows/:windowId/chat-export", async ({ request, params }) => {
        expect(params.windowId).toBe("@5");
        const url = new URL(request.url);
        expect(url.searchParams.get("server")).toBe("rk");
        expect(await request.json()).toEqual({ format: "md" });
        return new HttpResponse("# Transcript\n\nHi", {
          status: 200,
          headers: {
            "Content-Type": "text/markdown; charset=utf-8",
            "X-Gig-Export-Id": "261215-k8m2p4",
          },
        });
      }),
    );

    const res = await exportWindowChat("rk", "@5", "md");
    expect(res.exportId).toBe("261215-k8m2p4");
    expect(res.blob.type).toContain("text/markdown");
  });

  it("supports tar.gz bundle format and surfaces server errors", async () => {
    mswServer.use(
      http.post("/api/windows/:windowId/chat-export", async ({ request }) => {
        expect(await request.json()).toEqual({ format: "tar.gz" });
        return new HttpResponse(new Uint8Array([0x1f, 0x8b, 0x08, 0x00]), {
          status: 200,
          headers: {
            "Content-Type": "application/gzip",
            "X-Gig-Export-Id": "261215-b1c2d3",
          },
        });
      }),
    );

    const bundle = await exportWindowChat("rk", "@5", "tar.gz");
    expect(bundle.exportId).toBe("261215-b1c2d3");
    expect(bundle.blob.size).toBe(4);

    mswServer.use(
      http.post("/api/windows/:windowId/chat-export", () =>
        HttpResponse.json({ error: "no agent session for this window" }, { status: 404 }),
      ),
    );
    await expect(exportWindowChat("rk", "@5", "md")).rejects.toThrow(
      "no agent session for this window",
    );
  });
});

describe("startOperator with dir option", () => {
  it("posts { dir } when given an options object with dir", async () => {
    const bodies: unknown[] = [];
    mswServer.use(
      http.post("/api/operator/start", async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json({ windowId: "@7", server: "fab-kit" }, { status: 202 });
      }),
    );
    await expect(startOperator("fab-kit", { dir: "/home/u/code/fab-kit" })).resolves.toEqual({
      windowId: "@7",
      server: "fab-kit",
    });
    expect(bodies).toEqual([{ dir: "/home/u/code/fab-kit" }]);
  });
});

describe("hop API client", () => {
  it("getHopRepos returns parsed repos and degrades to missing on 404/network error", async () => {
    mswServer.use(
      http.get("/api/hop/repos", () =>
        HttpResponse.json({
          status: "ready",
          configPath: "/home/u/.config/hop/hop.yaml",
          repos: [
            { name: "hexokit", path: "/home/u/code/sahil87/hexokit", url: "git@gh:u/h.git", group: "sahil87", cloned: true },
          ],
        }),
      ),
    );
    await expect(getHopRepos()).resolves.toEqual({
      status: "ready",
      configPath: "/home/u/.config/hop/hop.yaml",
      repos: [
        { name: "hexokit", path: "/home/u/code/sahil87/hexokit", url: "git@gh:u/h.git", group: "sahil87", cloned: true },
      ],
    });

    mswServer.use(http.get("/api/hop/repos", () => new HttpResponse(null, { status: 404 })));
    await expect(getHopRepos()).resolves.toEqual({ status: "missing", repos: [] });

    mswServer.use(http.get("/api/hop/repos", () => HttpResponse.error()));
    await expect(getHopRepos()).resolves.toEqual({ status: "missing", repos: [] });
  });

  it("scanHopRepos, addHopRepo, and cloneHopRepo POST expected payloads and throw on error", async () => {
    const calls: Array<{ url: string; body: unknown }> = [];
    mswServer.use(
      http.post("/api/hop/scan", async ({ request }) => {
        calls.push({ url: "/api/hop/scan", body: await request.json() });
        return HttpResponse.json({
          status: "ready",
          repos: [{ name: "hexokit", path: "/u/code/hexokit", url: "", group: "default", cloned: true }],
          output: "registered 1",
        });
      }),
      http.post("/api/hop/add", async ({ request }) => {
        calls.push({ url: "/api/hop/add", body: await request.json() });
        return HttpResponse.json({
          status: "ready",
          repos: [{ name: "proj", path: "/u/code/proj", url: "", group: "tools", cloned: true }],
          output: "added proj",
        });
      }),
      http.post("/api/hop/clone", async ({ request }) => {
        const body = (await request.json()) as { name?: string };
        calls.push({ url: "/api/hop/clone", body });
        if (body.name === "unknown") {
          return HttpResponse.json({ error: "repo not found" }, { status: 400 });
        }
        return HttpResponse.json({
          ok: true,
          repo: { name: "planner", path: "/u/code/planner", url: "git@gh:u/p.git", group: "sahil87", cloned: true },
        });
      }),
    );

    const scanRes = await scanHopRepos("~/code", 3);
    expect(scanRes.status).toBe("ready");
    expect(scanRes.output).toBe("registered 1");

    const addRes = await addHopRepo("/u/code/proj", "tools");
    expect(addRes.repos[0]?.group).toBe("tools");

    const cloneRes = await cloneHopRepo("planner");
    expect(cloneRes.ok).toBe(true);
    expect(cloneRes.repo.cloned).toBe(true);

    await expect(cloneHopRepo("unknown")).rejects.toThrow("repo not found");
    expect(calls).toEqual([
      { url: "/api/hop/scan", body: { dir: "~/code", depth: 3 } },
      { url: "/api/hop/add", body: { dir: "/u/code/proj", group: "tools" } },
      { url: "/api/hop/clone", body: { name: "planner" } },
      { url: "/api/hop/clone", body: { name: "unknown" } },
    ]);
  });

  it("supports ?trees=1, scan group/dryRun, ad-hoc clone url, removeHopRepo, and cloneHopWorkspace", async () => {
    const calls: Array<{ url: string; body?: unknown }> = [];
    mswServer.use(
      http.get("/api/hop/repos", ({ request }) => {
        const url = new URL(request.url);
        if (url.searchParams.get("trees") === "1") {
          return HttpResponse.json({
            status: "ready",
            repos: [
              {
                name: "hexokit",
                path: "/u/code/hexokit",
                url: "git@gh:u/h.git",
                group: "sahil87",
                cloned: true,
                worktrees: [
                  { name: "main", path: "/u/code/hexokit", dirty: false, unpushed: 0 },
                  { name: "feat", path: "/u/code/hexokit.worktrees/feat", dirty: true, unpushed: 1 },
                ],
              },
            ],
          });
        }
        return HttpResponse.json({ status: "ready", repos: [] });
      }),
      http.post("/api/hop/scan", async ({ request }) => {
        calls.push({ url: "/api/hop/scan", body: await request.json() });
        return HttpResponse.json({ status: "unconfigured", repos: [], output: "+ would add rocket", dryRun: true });
      }),
      http.post("/api/hop/clone", async ({ request }) => {
        calls.push({ url: "/api/hop/clone", body: await request.json() });
        return HttpResponse.json({
          ok: true,
          repo: { name: "rocket", path: "/u/code/rocket", url: "git@github.com:acme/rocket.git", group: "work", cloned: true },
        });
      }),
      http.post("/api/hop/rm", async ({ request }) => {
        calls.push({ url: "/api/hop/rm", body: await request.json() });
        return HttpResponse.json({ status: "ready", repos: [] });
      }),
      http.post("/api/hop/clone-workspace", async ({ request }) => {
        calls.push({ url: "/api/hop/clone-workspace", body: await request.json() });
        return HttpResponse.json({ ok: true, group: "rocket", color: "2", windowId: "@0" }, { status: 201 });
      }),
    );

    const treesRes = await getHopRepos({ trees: true });
    expect(treesRes.repos[0]?.worktrees).toHaveLength(2);
    expect(treesRes.repos[0]?.worktrees?.[1]?.dirty).toBe(true);

    const dryScan = await scanHopRepos("~/work", { depth: 2, group: "work", dryRun: true });
    expect(dryScan.dryRun).toBe(true);
    expect(dryScan.output).toBe("+ would add rocket");

    const urlClone = await cloneHopRepo({ url: "git@github.com:acme/rocket.git", group: "work" });
    expect(urlClone.repo.name).toBe("rocket");

    const rmRes = await removeHopRepo("outbox");
    expect(rmRes.repos).toEqual([]);

    const wsRes = await cloneHopWorkspace({ server: "rocket", name: "rocket", bootMode: "agent" });
    expect(wsRes).toEqual({ ok: true, group: "rocket", color: "2", windowId: "@0" });

    expect(calls).toEqual([
      { url: "/api/hop/scan", body: { dir: "~/work", depth: 2, group: "work", dryRun: true } },
      { url: "/api/hop/clone", body: { url: "git@github.com:acme/rocket.git", group: "work" } },
      { url: "/api/hop/rm", body: { name: "outbox" } },
      { url: "/api/hop/clone-workspace", body: { server: "rocket", name: "rocket", bootMode: "agent" } },
    ]);
  });
});
