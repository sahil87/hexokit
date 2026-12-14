import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor, within } from "@testing-library/react";
import { ThemeProvider } from "@/contexts/theme-context";
import { ToastProvider } from "@/components/toast";
import { SettingsScopeProvider } from "@/components/settings-scope-mark";
import { TipGroup } from "@/components/tip";
import { StandaloneSessionContextProvider } from "@/contexts/session-context";
import { narrowTailscaleSignal, type TailscaleSignal } from "@/lib/tailscale-signal";
import type { ShellServer } from "@/lib/shell";
import { stubMatchMedia } from "@/test-utils/match-media";
import type { RemoteRegistrySlice } from "./settings-remote-this-host";
import { SettingsRemotePanel } from "./settings-remote-panel";

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return {
    ...actual,
    getTailscaleStatus: vi.fn(),
    postTailscaleLogin: vi.fn(),
    postTailscaleLogout: vi.fn(),
    postTailscaleRename: vi.fn(),
    postTailscaleRetry: vi.fn(),
    getHosts: vi.fn(),
    addHost: vi.fn(),
    removeHost: vi.fn(),
    checkHosts: vi.fn(),
    updateHostUrl: vi.fn(),
    connectSshHost: vi.fn(),
    probeRemoteHealth: vi.fn(),
  };
});

import {
  addHost,
  checkHosts,
  connectSshHost,
  getHosts,
  getTailscaleStatus,
  postTailscaleLogout,
  postTailscaleRename,
  postTailscaleRetry,
  probeRemoteHealth,
  removeHost,
  updateHostUrl,
} from "@/api/client";

vi.mock("@/lib/clipboard", () => ({
  copyToClipboard: vi.fn().mockResolvedValue(true),
}));
import { copyToClipboard } from "@/lib/clipboard";

function makeRegistry(
  initial: Record<string, unknown> = {},
  commitImpl?: (key: string, value: string | boolean | null) => Promise<void>,
): RemoteRegistrySlice & { values: Record<string, unknown> } {
  const values: Record<string, unknown> = {
    "tailscale.enabled": false,
    "tailscale.hostname": "",
    "tailscale.allow_tailnet_members": false,
    "tailscale.control_url": "",
    ...initial,
  };
  return {
    values,
    entries: Object.entries(values).map(([key, value]) => ({
      key,
      kind: typeof value === "boolean" ? "bool" : "string",
      default: typeof value === "boolean" ? "false" : "",
      description: "",
      category: "connectivity",
      ui: true,
      live: true,
      value,
    })),
    settingValue: (key) => values[key] ?? null,
    commitSetting: vi.fn(async (key, value) => {
      if (commitImpl) await commitImpl(key, value);
      values[key] = value;
    }),
    syncEntryValue: vi.fn((key, value) => {
      values[key] = value;
    }),
  };
}

function makeStatus(overrides: Partial<TailscaleSignal> = {}): TailscaleSignal {
  return narrowTailscaleSignal({
    state: "off",
    enabled: false,
    desiredHostname: "hk-loom",
    allowTailnetMembers: false,
    ...overrides,
  });
}

function renderPanel({
  surface = "browser",
  hostName = "loom",
  tailscale = null,
  registry = makeRegistry(),
}: {
  surface?: "browser" | "shell";
  hostName?: string;
  tailscale?: TailscaleSignal | null;
  registry?: RemoteRegistrySlice;
} = {}) {
  return render(
    <ThemeProvider>
      <ToastProvider>
        <TipGroup>
          <StandaloneSessionContextProvider value={{}} tailscale={tailscale}>
            <SettingsScopeProvider surface={surface} hostName={hostName} appAvailable={surface === "shell"}>
              <SettingsRemotePanel registry={registry} />
            </SettingsScopeProvider>
          </StandaloneSessionContextProvider>
        </TipGroup>
      </ToastProvider>
    </ThemeProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  stubMatchMedia();
  localStorage.clear();
  delete window.runkitShell;
  vi.mocked(getTailscaleStatus).mockResolvedValue(makeStatus());
  vi.mocked(getHosts).mockResolvedValue({ self: { hostname: "loom", os: "linux" }, hosts: [] });
  vi.mocked(checkHosts).mockResolvedValue({ results: [] });
  vi.mocked(postTailscaleRename).mockResolvedValue(makeStatus({ desiredHostname: "hk-custom" }));
  vi.mocked(postTailscaleLogout).mockResolvedValue(makeStatus({ state: "off", enabled: false }));
  vi.mocked(postTailscaleRetry).mockResolvedValue(makeStatus({ state: "starting", enabled: true }));
  vi.mocked(addHost).mockResolvedValue({
    host: { name: "box2", url: "https://hk-box2.tail1234.ts.net", transport: "tailnet", source: "hosts", readOnly: false },
    probed: true,
    existing: false,
  });
  vi.mocked(removeHost).mockResolvedValue({ removed: true, name: "box2" });
  vi.mocked(updateHostUrl).mockResolvedValue({
    host: {
      name: "box2",
      url: "https://hk-box2-new.tail1234.ts.net",
      canonicalUrl: "https://hk-box2-new.tail1234.ts.net",
      transport: "tailnet",
      source: "hosts",
      readOnly: false,
    },
  });
  vi.mocked(probeRemoteHealth).mockResolvedValue({
    status: "ok",
    hostname: "box2",
    instanceName: "Box Two",
    instanceColor: "teal-2",
    version: "3.26.0",
    os: "linux",
  });
});

afterEach(() => {
  vi.useRealTimers();
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
  delete window.runkitShell;
});

describe("SettingsRemotePanel — Section 1 (This host)", () => {
  it("seeds once from GET /api/tailscale/status when useTailscale() is null", async () => {
    vi.mocked(getTailscaleStatus).mockResolvedValueOnce(
      makeStatus({
        state: "ready",
        enabled: true,
        fqdn: "hk-loom.tail1234.ts.net",
        canonicalUrl: "https://hk-loom.tail1234.ts.net",
      }),
    );

    renderPanel({ tailscale: null });
    await waitFor(() => expect(getTailscaleStatus).toHaveBeenCalledTimes(1));
    expect(screen.getByTestId("remote-canonical-url")).toHaveTextContent("https://hk-loom.tail1234.ts.net");
  });

  it("renders all 8 TailscaleState variants and keeps Canonical URL cert-gated", () => {
    const states: Array<{ state: TailscaleSignal["state"]; assert: () => void; extra?: Partial<TailscaleSignal> }> = [
      {
        state: "off",
        assert: () => {
          expect(screen.queryByTestId("tailscale-progress-strip")).not.toBeInTheDocument();
          expect(screen.queryByTestId("remote-canonical-url")).not.toBeInTheDocument();
        },
      },
      {
        state: "starting",
        extra: { enabled: true },
        assert: () => {
          expect(screen.getByTestId("tailscale-progress-strip")).toHaveAttribute("data-state", "starting");
          expect(screen.queryByTestId("remote-canonical-url")).not.toBeInTheDocument();
        },
      },
      {
        state: "needs_login",
        extra: { enabled: true, authUrl: "https://login.tailscale.com/a/abc123" },
        assert: () => {
          const link = screen.getByRole("link", { name: /Sign in to Tailscale/ });
          expect(link).toHaveAttribute("href", "https://login.tailscale.com/a/abc123");
          expect(link).toHaveAttribute("rel", "noopener noreferrer");
          expect(screen.getByRole("button", { name: "Copy sign-in URL" })).toBeInTheDocument();
        },
      },
      {
        state: "needs_approval",
        extra: { enabled: true },
        assert: () => {
          expect(screen.getByTestId("tailscale-approval-card")).toBeInTheDocument();
          expect(screen.getByRole("link", { name: /Open admin machines/ })).toHaveAttribute(
            "href",
            "https://login.tailscale.com/admin/machines",
          );
        },
      },
      {
        state: "tailnet_lock",
        extra: { enabled: true, lockCommand: "tailscale lock sign nodekey:abc", hint: "Run on a signing node" },
        assert: () => {
          expect(screen.getByTestId("tailscale-lock-command")).toHaveTextContent("tailscale lock sign nodekey:abc");
          expect(screen.getByText("Run on a signing node")).toBeInTheDocument();
        },
      },
      {
        state: "waiting_cert",
        extra: { enabled: true, fqdn: "hk-loom.tail1234.ts.net", canonicalUrl: "" },
        assert: () => {
          expect(screen.getByText("Provisioning HTTPS certificate…")).toBeInTheDocument();
          expect(screen.queryByTestId("remote-canonical-url")).not.toBeInTheDocument();
          expect(screen.queryByTestId("remote-mcp-endpoint")).not.toBeInTheDocument();
        },
      },
      {
        state: "ready",
        extra: {
          enabled: true,
          fqdn: "hk-loom.tail1234.ts.net",
          canonicalUrl: "https://hk-loom.tail1234.ts.net",
          account: "alice@example.com",
          tailnet: "tail1234.ts.net",
        },
        assert: () => {
          expect(screen.getByTestId("remote-canonical-url")).toHaveTextContent("https://hk-loom.tail1234.ts.net");
          expect(screen.getByTestId("remote-mcp-endpoint")).toHaveTextContent("https://hk-loom.tail1234.ts.net/mcp");
          expect(screen.getByText("alice@example.com · tail1234.ts.net")).toBeInTheDocument();
        },
      },
      {
        state: "error",
        extra: {
          enabled: true,
          error: "HTTPS certificates disabled on tailnet",
          hint: "Enable MagicDNS and HTTPS certificates",
          docsUrl: "https://tailscale.com/kb/1153/enabling-https",
        },
        assert: () => {
          const card = screen.getByTestId("tailscale-error-card");
          expect(card).toHaveTextContent("HTTPS certificates disabled on tailnet");
          expect(card).toHaveTextContent("Enable MagicDNS and HTTPS certificates");
          expect(within(card).getByRole("link", { name: /Open docs/ })).toHaveAttribute(
            "href",
            "https://tailscale.com/kb/1153/enabling-https",
          );
          expect(within(card).getByRole("button", { name: "Retry" })).toBeInTheDocument();
        },
      },
    ];

    for (const item of states) {
      const registry = makeRegistry({ "tailscale.enabled": item.extra?.enabled ?? false });
      renderPanel({ tailscale: makeStatus({ state: item.state, ...item.extra }), registry });
      item.assert();
      cleanup();
    }
  });

  it("shows coexistence banner when disabled and hostTailscaleServeUrl is set", () => {
    renderPanel({
      tailscale: makeStatus({
        state: "off",
        enabled: false,
        hostTailscaleServeUrl: "https://loom.tail1234.ts.net",
      }),
    });
    const banner = screen.getByTestId("tailscale-coexistence-banner");
    expect(banner).toHaveTextContent("https://loom.tail1234.ts.net");
  });

  it("commits hostname via postTailscaleRename, handles Escape/errors, and shows suffix warning", async () => {
    vi.mocked(postTailscaleRename)
      .mockRejectedValueOnce(new Error("invalid DNS label"))
      .mockResolvedValueOnce(
        makeStatus({
          state: "ready",
          enabled: true,
          desiredHostname: "hk-custom",
          assignedHostname: "hk-custom-1",
          hostnameSuffixed: true,
          fqdn: "hk-custom-1.tail1234.ts.net",
          canonicalUrl: "https://hk-custom-1.tail1234.ts.net",
        }),
      );

    const registry = makeRegistry({ "tailscale.enabled": true });
    renderPanel({
      tailscale: makeStatus({
        state: "ready",
        enabled: true,
        desiredHostname: "hk-loom",
        assignedHostname: "hk-loom-1",
        hostnameSuffixed: true,
        fqdn: "hk-loom-1.tail1234.ts.net",
        canonicalUrl: "https://hk-loom-1.tail1234.ts.net",
      }),
      registry,
    });

    expect(screen.getByTestId("tailscale-hostname-suffixed")).toHaveTextContent("hk-loom-1");

    const input = screen.getByLabelText("Hostname");
    fireEvent.change(input, { target: { value: "Bad_Host" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(await screen.findByRole("alert")).toHaveTextContent("invalid DNS label");
    expect(input).toHaveValue("Bad_Host");

    fireEvent.keyDown(input, { key: "Escape" });
    expect(input).toHaveValue("");

    fireEvent.change(input, { target: { value: "hk-custom" } });
    fireEvent.blur(input);
    await waitFor(() => expect(postTailscaleRename).toHaveBeenLastCalledWith("hk-custom"));
    expect(registry.syncEntryValue).toHaveBeenCalledWith("tailscale.hostname", "hk-custom");
  });

  it("retries failed Tailscale state and handles access control + collapsed Advanced + confirmed Sign out", async () => {
    const registry = makeRegistry({ "tailscale.enabled": true, "tailscale.control_url": "" });
    renderPanel({
      tailscale: makeStatus({
        state: "error",
        enabled: true,
        account: "alice@example.com",
        tagged: true,
        error: "transient failure",
      }),
      registry,
    });

    expect(screen.getByText(/Tagged nodes admit tailnet members/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Tailnet members" }));
    await waitFor(() =>
      expect(registry.commitSetting).toHaveBeenCalledWith("tailscale.allow_tailnet_members", true),
    );

    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(postTailscaleRetry).toHaveBeenCalledTimes(1));

    // Advanced disclosure is collapsed by default.
    expect(screen.queryByLabelText("Control server URL")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Advanced/ }));

    const controlInput = screen.getByLabelText("Control server URL");
    // Expanded Advanced rows are siblings, never nested inside another ScopeRow.
    expect(controlInput.closest("[data-setting-scope]")?.parentElement?.closest("[data-setting-scope]")).toBeNull();
    fireEvent.change(controlInput, { target: { value: "https://hs.example.com" } });
    fireEvent.keyDown(controlInput, { key: "Enter" });
    await waitFor(() =>
      expect(registry.commitSetting).toHaveBeenCalledWith("tailscale.control_url", "https://hs.example.com"),
    );

    // Sign out requires inline confirmation.
    fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
    expect(postTailscaleLogout).not.toHaveBeenCalled();
    expect(screen.getByText("Sign out and clear node keys?")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Confirm sign out" }));
    await waitFor(() => expect(postTailscaleLogout).toHaveBeenCalledTimes(1));
    expect(registry.syncEntryValue).toHaveBeenCalledWith("tailscale.enabled", false);
  });

  it("omits empty ScopeRow wrapper when needs_login has no safe http/https authUrl", () => {
    renderPanel({
      tailscale: makeStatus({
        state: "needs_login",
        enabled: true,
        authUrl: "javascript:alert(1)",
      }),
    });
    expect(screen.queryByTestId("tailscale-login-card")).not.toBeInTheDocument();
    const thisHostRegion = screen.getByRole("region", { name: /^This host/ });
    for (const row of thisHostRegion.querySelectorAll("[data-setting-scope]")) {
      expect(row.textContent?.trim() ?? "").not.toBe("");
    }
  });
});

describe("SettingsRemotePanel — Section 2 (Other hosts) & Peers on remote shell host", () => {
  it("runs live probe in + Add host, previews name + color swatch, and saves in browser mode", async () => {
    vi.mocked(getHosts)
      .mockResolvedValueOnce({ self: { hostname: "loom", os: "linux" }, hosts: [] })
      .mockResolvedValueOnce({
        self: { hostname: "loom", os: "linux" },
        hosts: [
          {
            name: "box2",
            url: "https://hk-box2.tail1234.ts.net",
            transport: "tailnet",
            source: "hosts",
            readOnly: false,
          },
        ],
      });

    renderPanel({ surface: "browser", tailscale: makeStatus() });
    await waitFor(() => expect(getHosts).toHaveBeenCalledTimes(1));

    const otherHostsSection = screen.getByRole("region", { name: "Other hosts" });
    expect(within(otherHostsSection).getByRole("img", { name: /Stored on loom/ })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "+ Add host" }));
    fireEvent.change(screen.getByLabelText("Host URL"), {
      target: { value: "https://hk-box2.tail1234.ts.net" },
    });

    await waitFor(() => expect(probeRemoteHealth).toHaveBeenCalledWith("https://hk-box2.tail1234.ts.net", expect.any(AbortSignal)), {
      timeout: 2_000,
    });
    const preview = await screen.findByTestId("add-host-probe-preview");
    expect(preview).toHaveTextContent("Box Two");
    expect(screen.getByLabelText("Name (optional)")).toHaveAttribute("placeholder", "Box Two");

    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(addHost).toHaveBeenCalledWith({ url: "https://hk-box2.tail1234.ts.net" }),
    );
    await waitFor(() => expect(screen.getByTestId("other-host-row-box2")).toBeInTheDocument());
  });

  it("shows unreachable fallback in + Add host and surfaces save error inline", async () => {
    vi.mocked(probeRemoteHealth).mockRejectedValue(new Error("connect ECONNREFUSED"));
    vi.mocked(addHost).mockRejectedValueOnce(new Error("provide a name to add while offline"));

    renderPanel({ surface: "browser", tailscale: makeStatus() });
    fireEvent.click(screen.getByRole("button", { name: "+ Add host" }));
    fireEvent.change(screen.getByLabelText("Host URL"), {
      target: { value: "https://hk-offline.tail1234.ts.net" },
    });

    expect(await screen.findByTestId("add-host-probe-unreachable")).toHaveTextContent("connect ECONNREFUSED");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("provide a name to add while offline");
  });

  it("renders unified browser host list with single URL, single Copy, reachability, opt-in drift Use this URL, Configure host, editable Remove, and SSH read-only hint", async () => {
    vi.mocked(getHosts).mockResolvedValue({
      self: { hostname: "loom", os: "linux" },
      hosts: [
        {
          name: "corp",
          url: "https://rk.company.com",
          canonicalUrl: "https://hk-corp.tail1234.ts.net",
          transport: "https",
          source: "hosts",
          readOnly: false,
        },
        {
          name: "gpu-ssh",
          url: "http://127.0.0.1:3101",
          target: "sahil@gpu",
          transport: "ssh",
          source: "remotes",
          readOnly: true,
        },
      ],
    });
    vi.mocked(checkHosts).mockResolvedValue({
      results: [
        {
          name: "corp",
          url: "https://rk.company.com",
          transport: "https",
          reachable: true,
          canonicalUrl: "https://hk-corp.tail1234.ts.net",
          drift: true,
          latencyMs: 12,
        },
        {
          name: "gpu-ssh",
          url: "http://127.0.0.1:3101",
          transport: "ssh",
          reachable: false,
          drift: false,
          error: "connection refused",
        },
      ],
    });

    renderPanel({ surface: "browser", tailscale: makeStatus() });
    const corpRow = await screen.findByTestId("other-host-row-corp");
    const sshRow = await screen.findByTestId("other-host-row-gpu-ssh");

    expect(within(corpRow).getByLabelText("Reachable")).toBeInTheDocument();
    // Strictly one URL and one Copy button per row (no duplicate canonicalUrl line).
    expect(within(corpRow).queryByTestId("other-host-canonical-corp")).not.toBeInTheDocument();
    expect(within(corpRow).queryByRole("button", { name: "Copy canonical URL for corp" })).not.toBeInTheDocument();
    expect(within(corpRow).getByRole("button", { name: "Copy URL for corp" })).toBeInTheDocument();

    const driftEl = within(corpRow).getByTestId("host-drift-corp");
    expect(driftEl).toHaveTextContent("Canonical URL: https://hk-corp.tail1234.ts.net");
    expect(within(driftEl).getByRole("button", { name: "Use this URL" })).toBeInTheDocument();
    expect(within(corpRow).getByRole("link", { name: "Configure host" })).toHaveAttribute(
      "href",
      "https://rk.company.com/?settings=remote",
    );

    fireEvent.click(within(corpRow).getByRole("button", { name: "Copy URL for corp" }));
    await waitFor(() => expect(copyToClipboard).toHaveBeenCalledWith("https://rk.company.com"));

    // Opt-in Use this URL failure shows inline row error, then retry succeeds and refreshes.
    vi.mocked(updateHostUrl)
      .mockRejectedValueOnce(new Error("could not reach https://hk-corp.tail1234.ts.net/api/health"))
      .mockResolvedValueOnce({
        host: {
          name: "corp",
          url: "https://hk-corp.tail1234.ts.net",
          canonicalUrl: "https://hk-corp.tail1234.ts.net",
          transport: "tailnet",
          source: "hosts",
          readOnly: false,
        },
      });
    fireEvent.click(within(driftEl).getByRole("button", { name: "Use this URL" }));
    expect(await within(corpRow).findByRole("alert")).toHaveTextContent(
      "could not reach https://hk-corp.tail1234.ts.net/api/health",
    );

    vi.mocked(getHosts).mockResolvedValueOnce({
      self: { hostname: "loom", os: "linux" },
      hosts: [
        {
          name: "corp",
          url: "https://hk-corp.tail1234.ts.net",
          canonicalUrl: "https://hk-corp.tail1234.ts.net",
          transport: "tailnet",
          source: "hosts",
          readOnly: false,
        },
        {
          name: "gpu-ssh",
          url: "http://127.0.0.1:3101",
          target: "sahil@gpu",
          transport: "ssh",
          source: "remotes",
          readOnly: true,
        },
      ],
    });
    vi.mocked(checkHosts).mockResolvedValueOnce({
      results: [
        {
          name: "corp",
          url: "https://hk-corp.tail1234.ts.net",
          transport: "tailnet",
          reachable: true,
          canonicalUrl: "https://hk-corp.tail1234.ts.net",
          drift: false,
        },
        {
          name: "gpu-ssh",
          url: "http://127.0.0.1:3101",
          transport: "ssh",
          reachable: false,
          drift: false,
          error: "connection refused",
        },
      ],
    });
    fireEvent.click(within(driftEl).getByRole("button", { name: "Use this URL" }));
    await waitFor(() =>
      expect(updateHostUrl).toHaveBeenLastCalledWith({
        name: "corp",
        url: "https://hk-corp.tail1234.ts.net",
      }),
    );
    await waitFor(() => expect(within(corpRow).queryByTestId("host-drift-corp")).not.toBeInTheDocument());

    expect(within(sshRow).getByLabelText("Unreachable")).toBeInTheDocument();
    expect(within(sshRow).getByTestId("host-readonly-gpu-ssh")).toHaveTextContent("rk remote remove gpu-ssh");
    expect(within(sshRow).queryByRole("button", { name: "Remove" })).not.toBeInTheDocument();

    fireEvent.click(within(corpRow).getByRole("button", { name: "Remove" }));
    fireEvent.click(within(corpRow).getByRole("button", { name: "Confirm remove" }));
    await waitFor(() => expect(removeHost).toHaveBeenCalledWith("corp"));

    // Peers subsection never renders in browser mode.
    expect(screen.queryByTestId("remote-host-peers")).not.toBeInTheDocument();
  });

  it("uses scope=app in Desktop Shell and omits Peers on local host", async () => {
    const switchFn = vi.fn().mockResolvedValue({ ok: true });
    const addDirectFn = vi.fn().mockResolvedValue({ ok: true });
    const removeConfirmedFn = vi.fn().mockResolvedValue({ ok: true });
    window.runkitShell = {
      version: "1.0.0",
      platform: "darwin",
      servers: {
        list: vi.fn().mockResolvedValue({
          ok: true,
          servers: [
            { id: "local-id", name: "MacBook", url: "http://127.0.0.1:6123", active: true, current: true },
            {
              id: "remote-id",
              name: "Loom 2",
              url: "https://hk-loom2.tail1234.ts.net",
              active: false,
              current: false,
              accentColor: "#14b8a6",
            },
          ],
        }),
        switch: switchFn,
        addDirect: addDirectFn,
        removeConfirmed: removeConfirmedFn,
      },
    };

    renderPanel({ surface: "shell", hostName: "MacBook", tailscale: makeStatus() });
    const remoteRow = await screen.findByTestId("other-host-row-Loom 2");
    expect(within(remoteRow).getByText("tailnet")).toBeInTheDocument();

    const otherHostsSection = screen.getByRole("region", { name: "Other hosts" });
    expect(within(otherHostsSection).getByRole("img", { name: /Stored in HexoKit Desktop/ })).toBeInTheDocument();

    // Local shell host must NOT render Peers subsection.
    expect(screen.queryByTestId("remote-host-peers")).not.toBeInTheDocument();

    // Older shell lacking hosts.configure falls back to servers.switch when clicking Configure host.
    fireEvent.click(within(remoteRow).getByRole("button", { name: "Configure host" }));
    await waitFor(() => expect(switchFn).toHaveBeenCalledWith("remote-id"));

    fireEvent.click(within(remoteRow).getByRole("button", { name: "Remove" }));
    fireEvent.click(within(remoteRow).getByRole("button", { name: "Confirm remove" }));
    await waitFor(() => expect(removeConfirmedFn).toHaveBeenCalledWith("remote-id"));
  });

  it("handles Desktop Shell + Add host via addDirect (both error and success)", async () => {
    const serversList = [
      { id: "local-id", name: "MacBook", url: "http://127.0.0.1:6123", active: true, current: true },
    ];
    const listFn = vi.fn().mockImplementation(async () => ({ ok: true, servers: [...serversList] }));
    const addDirectFn = vi
      .fn()
      .mockResolvedValueOnce({ ok: false, error: "Could not reach /api/health" })
      .mockImplementationOnce(async (name: string, url: string) => {
        serversList.push({ id: "box3-id", name: name || "Box 3", url, active: false, current: false });
        return { ok: true };
      });
    window.runkitShell = {
      version: "1.0.0",
      platform: "darwin",
      servers: {
        list: listFn,
        switch: vi.fn().mockResolvedValue({ ok: true }),
        addDirect: addDirectFn,
      },
    };

    renderPanel({ surface: "shell", hostName: "MacBook", tailscale: makeStatus() });
    await waitFor(() => expect(listFn).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole("button", { name: "+ Add host" }));
    fireEvent.change(screen.getByLabelText("Host URL"), {
      target: { value: "https://hk-box3.tail1234.ts.net" },
    });
    fireEvent.change(screen.getByLabelText("Name (optional)"), {
      target: { value: "Box 3" },
    });

    // First attempt fails -> inline error rendered and form stays open with typed inputs.
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not reach /api/health");
    expect(screen.getByTestId("add-host-form")).toBeInTheDocument();
    expect(screen.getByLabelText("Host URL")).toHaveValue("https://hk-box3.tail1234.ts.net");

    // Second attempt succeeds -> refreshes shell servers, renders new row, and closes form.
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(addDirectFn).toHaveBeenLastCalledWith("Box 3", "https://hk-box3.tail1234.ts.net"));
    expect(await screen.findByTestId("other-host-row-Box 3")).toBeInTheDocument();
    expect(screen.queryByTestId("add-host-form")).not.toBeInTheDocument();
  });

  it("renders Peers on {hostName} with + Share from this computer ONLY when Desktop Shell views a remote host", async () => {
    let onChanged: (() => void) | null = null;
    window.runkitShell = {
      version: "1.0.0",
      platform: "darwin",
      servers: {
        list: vi.fn().mockResolvedValue({
          ok: true,
          servers: [
            {
              id: "remote-self",
              name: "Loom 2",
              url: "https://hk-loom2.tail1234.ts.net",
              active: true,
              current: true,
            },
            {
              id: "local-mac",
              name: "MacBook",
              url: "http://127.0.0.1:6123",
              active: false,
              current: false,
            },
            {
              id: "peer-box3",
              name: "Box 3",
              url: "https://hk-box3.tail1234.ts.net",
              active: false,
              current: false,
            },
            {
              id: "already-peer",
              name: "Existing",
              url: "https://hk-existing.tail1234.ts.net",
              active: false,
              current: false,
            },
          ],
        }),
        switch: vi.fn().mockResolvedValue({ ok: true }),
        onChanged: (cb: () => void) => {
          onChanged = cb;
          return () => {};
        },
      },
    };

    vi.mocked(getHosts).mockResolvedValue({
      self: { hostname: "loom2", os: "linux" },
      hosts: [
        {
          name: "Existing",
          url: "https://hk-existing.tail1234.ts.net",
          transport: "tailnet",
          source: "hosts",
          readOnly: false,
        },
      ],
    });

    renderPanel({ surface: "shell", hostName: "Loom 2", tailscale: makeStatus() });
    const peersSection = await screen.findByTestId("remote-host-peers");
    expect(peersSection).toHaveTextContent("Peers on Loom 2");
    expect(peersSection).toHaveTextContent("Existing");

    fireEvent.click(within(peersSection).getByRole("button", { name: "+ Share from this computer" }));
    // Excludes self (Loom 2), loopback local-only (MacBook), and already-present (Existing); keeps Box 3.
    expect(within(peersSection).getByText("Box 3")).toBeInTheDocument();
    expect(within(peersSection).queryByText("MacBook")).not.toBeInTheDocument();

    fireEvent.click(within(peersSection).getByRole("button", { name: "Share" }));
    await waitFor(() =>
      expect(addHost).toHaveBeenCalledWith({
        url: "https://hk-box3.tail1234.ts.net",
        name: "Box 3",
      }),
    );
    expect(onChanged).not.toBeNull();
  });

  it("uses runkitShell.hosts for probe, offline-warning add, duplicate error, reachability/drift, and remote SSH transport", async () => {
    const hostList: ShellServer[] = [
      {
        id: "local-id",
        name: "MacBook",
        url: "http://127.0.0.1:6123",
        canonicalUrl: "https://hk-mac.tail1234.ts.net",
        active: true,
        current: true,
      },
      {
        id: "loom2-id",
        name: "loom2",
        url: "https://hk-loom2.tail1234.ts.net",
        canonicalUrl: "https://hk-loom2.tail1234.ts.net",
        active: false,
        current: false,
      },
      {
        id: "ssh-id",
        name: "gpu-ssh",
        url: "http://127.0.0.1:3100",
        remote: "gpu-ssh",
        active: false,
        current: false,
      },
    ];
    const probeFn = vi.fn().mockResolvedValue({
      ok: true,
      origin: "https://hk-box3.tail1234.ts.net",
      hostname: "box3",
      instanceName: "Box Three",
      version: "3.27.0",
      os: "linux",
      latencyMs: 11,
    });
    const addFn = vi
      .fn()
      .mockResolvedValueOnce({
        ok: false,
        error: 'Already registered as "MacBook" (http://127.0.0.1:6123)',
      })
      .mockImplementationOnce(async ({ url, name }: { url: string; name?: string }) => {
        const entry = { id: "box3-id", name: name || "box3", url, active: false, current: false };
        hostList.push(entry);
        return { ok: true, host: entry, warning: "Added offline — timeout" };
      });
    const checkFn = vi.fn().mockResolvedValue({
      ok: true,
      results: [
        {
          id: "loom2-id",
          name: "loom2",
          url: "https://hk-loom2.tail1234.ts.net",
          reachable: true,
          latencyMs: 15,
          canonicalUrl: "https://hk-loom2-new.tail1234.ts.net",
          drift: true,
        },
        {
          id: "ssh-id",
          name: "gpu-ssh",
          url: "http://127.0.0.1:3100",
          reachable: false,
          error: "connection refused",
        },
      ],
    });
    const removeFn = vi.fn().mockImplementation(async (id: string) => {
      const idx = hostList.findIndex((h) => h.id === id);
      if (idx >= 0) hostList.splice(idx, 1);
      return { ok: true };
    });

    window.runkitShell = {
      version: "1.0.0",
      platform: "darwin",
      hosts: {
        list: vi.fn().mockImplementation(async () => ({ ok: true, hosts: [...hostList] })),
        add: addFn,
        remove: removeFn,
        switch: vi.fn().mockResolvedValue({ ok: true }),
        probe: probeFn,
        check: checkFn,
        onChanged: () => () => {},
      },
    };

    renderPanel({ surface: "shell", hostName: "MacBook", tailscale: makeStatus() });

    const loom2Row = await screen.findByTestId("other-host-row-loom2");
    const sshRow = await screen.findByTestId("other-host-row-gpu-ssh");

    expect(within(loom2Row).getByLabelText("Reachable")).toBeInTheDocument();
    expect(within(loom2Row).getByTestId("host-drift-loom2")).toHaveTextContent(
      "https://hk-loom2-new.tail1234.ts.net",
    );
    expect(within(sshRow).getByText("ssh")).toBeInTheDocument();
    expect(within(sshRow).getByLabelText("Unreachable")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Check reachability" })).toBeInTheDocument();

    // Add host probes through main-process runkitShell.hosts.probe (not fetch probeRemoteHealth).
    fireEvent.click(screen.getByRole("button", { name: "+ Add host" }));
    fireEvent.change(screen.getByLabelText("Host URL"), {
      target: { value: "https://hk-box3.tail1234.ts.net" },
    });
    await waitFor(() => expect(probeFn).toHaveBeenCalledWith("https://hk-box3.tail1234.ts.net"), {
      timeout: 2_000,
    });
    expect(probeRemoteHealth).not.toHaveBeenCalled();
    expect(await screen.findByTestId("add-host-probe-preview")).toHaveTextContent("Box Three");

    // Duplicate/self error surfaces inline.
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      'Already registered as "MacBook" (http://127.0.0.1:6123)',
    );

    // Explicit name + offline warning succeeds and shows status banner.
    fireEvent.change(screen.getByLabelText("Name (optional)"), { target: { value: "box3" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("status")).toHaveTextContent("Added offline — timeout");
    expect(await screen.findByTestId("other-host-row-box3")).toBeInTheDocument();

    // Remove deletes via runkitShell.hosts.remove.
    const box3Row = screen.getByTestId("other-host-row-box3");
    fireEvent.click(within(box3Row).getByRole("button", { name: "Remove" }));
    fireEvent.click(within(box3Row).getByRole("button", { name: "Confirm remove" }));
    await waitFor(() => expect(removeFn).toHaveBeenCalledWith("box3-id"));
  });

  it("retains canonicalUrl silently on local entry for self-dedupe and Share from this computer while keeping one URL + Copy per row", async () => {
    const configureFn = vi.fn().mockResolvedValue({ ok: true });
    const setUrlFn = vi.fn().mockResolvedValue({ ok: true, url: "https://hk-corp.tail1234.ts.net" });
    const hostList: ShellServer[] = [
      {
        id: "remote-self",
        name: "loom2",
        url: "https://hk-loom2.tail1234.ts.net",
        canonicalUrl: "https://hk-loom2.tail1234.ts.net",
        active: true,
        current: true,
      },
      {
        id: "local-mac",
        name: "macbook",
        url: "http://127.0.0.1:6123",
        canonicalUrl: "https://hk-macbook.tail1234.ts.net",
        active: false,
        current: false,
      },
      {
        id: "peer-dup",
        name: "box3",
        url: "http://100.100.1.5:6123",
        canonicalUrl: "https://hk-box3.tail1234.ts.net",
        active: false,
        current: false,
      },
      {
        id: "corp-id",
        name: "corp",
        url: "https://rk.company.com",
        active: false,
        current: false,
      },
    ];
    window.runkitShell = {
      version: "1.0.0",
      platform: "darwin",
      hosts: {
        list: vi.fn().mockImplementation(async () => ({ ok: true, hosts: [...hostList] })),
        add: vi.fn(),
        remove: vi.fn(),
        switch: vi.fn(),
        configure: configureFn,
        setUrl: setUrlFn,
        probe: vi.fn(),
        check: vi.fn().mockResolvedValue({
          ok: true,
          results: [
            {
              id: "corp-id",
              name: "corp",
              url: "https://rk.company.com",
              reachable: true,
              canonicalUrl: "https://hk-corp.tail1234.ts.net",
              drift: true,
            },
          ],
        }),
        onChanged: () => () => {},
      },
    };

    vi.mocked(getHosts).mockResolvedValue({
      self: { hostname: "loom2", os: "linux" },
      hosts: [
        {
          name: "box3",
          url: "https://hk-box3.tail1234.ts.net",
          transport: "tailnet",
          source: "hosts",
          readOnly: false,
        },
      ],
    });

    renderPanel({ surface: "shell", hostName: "loom2", tailscale: makeStatus() });
    const macRow = await screen.findByTestId("other-host-row-macbook");
    // Strictly one URL and one Copy button on macbook row (no duplicate canonicalUrl line).
    expect(within(macRow).queryByTestId("other-host-canonical-macbook")).not.toBeInTheDocument();
    expect(within(macRow).queryByRole("button", { name: "Copy canonical URL for macbook" })).not.toBeInTheDocument();
    expect(within(macRow).getByText("http://127.0.0.1:6123")).toBeInTheDocument();
    fireEvent.click(within(macRow).getByRole("button", { name: "Copy URL for macbook" }));
    await waitFor(() => expect(copyToClipboard).toHaveBeenCalledWith("http://127.0.0.1:6123"));

    // Configure host invokes hosts.configure(id).
    fireEvent.click(within(macRow).getByRole("button", { name: "Configure host" }));
    await waitFor(() => expect(configureFn).toHaveBeenCalledWith("local-mac"));

    // Custom-domain drift in Desktop Shell invokes hosts.setUrl(id, canonicalUrl).
    const corpRow = await screen.findByTestId("other-host-row-corp");
    const driftEl = within(corpRow).getByTestId("host-drift-corp");
    fireEvent.click(within(driftEl).getByRole("button", { name: "Use this URL" }));
    await waitFor(() => expect(setUrlFn).toHaveBeenCalledWith("corp-id", "https://hk-corp.tail1234.ts.net"));

    const peersSection = await screen.findByTestId("remote-host-peers");
    fireEvent.click(within(peersSection).getByRole("button", { name: "+ Share from this computer" }));

    // box3 is deduped by canonicalUrl (appears only once, in the existing peers list, not the share picker);
    // macbook is offered with its canonicalUrl instead of 127.0.0.1.
    expect(within(peersSection).getAllByText("box3")).toHaveLength(1);
    expect(within(peersSection).getByText("macbook")).toBeInTheDocument();
    expect(within(peersSection).getByText("https://hk-macbook.tail1234.ts.net")).toBeInTheDocument();

    fireEvent.click(within(peersSection).getAllByRole("button", { name: "Share" })[0]);
    await waitFor(() =>
      expect(addHost).toHaveBeenCalledWith({
        url: "https://hk-macbook.tail1234.ts.net",
        name: "macbook",
      }),
    );
  });
});

describe("SettingsRemotePanel — Add via SSH", () => {
  it("gates Add via SSH button by surface, bridge capability, local origin, and OS", async () => {
    // 1. Browser on local host + linux -> shown.
    renderPanel({ surface: "browser", tailscale: makeStatus() });
    await waitFor(() => expect(getHosts).toHaveBeenCalledTimes(1));
    expect(screen.getByRole("button", { name: "Add via SSH" })).toBeInTheDocument();
    cleanup();

    // 2. Browser on local host + windows -> hidden.
    vi.mocked(getHosts).mockResolvedValueOnce({ self: { hostname: "winbox", os: "windows" }, hosts: [] });
    renderPanel({ surface: "browser", tailscale: makeStatus() });
    await waitFor(() => expect(getHosts).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole("button", { name: "Add via SSH" })).not.toBeInTheDocument();
    cleanup();

    // 3. Browser on remote Tailscale origin -> hidden.
    const origLocation = window.location;
    vi.stubGlobal("location", { ...origLocation, origin: "https://hk-loom.tail1234.ts.net", hostname: "hk-loom.tail1234.ts.net" });
    renderPanel({ surface: "browser", tailscale: makeStatus() });
    await waitFor(() => expect(getHosts).toHaveBeenCalledTimes(3));
    expect(screen.queryByRole("button", { name: "Add via SSH" })).not.toBeInTheDocument();
    vi.unstubAllGlobals();
    stubMatchMedia();
    cleanup();

    // 4. Desktop Shell on win32 -> hidden even when bridge exists.
    window.runkitShell = {
      version: "1.0.0",
      platform: "win32",
      hosts: {
        list: async () => ({ ok: true, hosts: [] }),
        add: async () => ({ ok: false, error: "unused" }),
        remove: async () => ({ ok: true }),
        switch: async () => ({ ok: true }),
        probe: async () => ({ ok: false, error: "unused" }),
        check: async () => ({ ok: true, results: [] }),
        connectSsh: async () => ({ ok: false, error: "unused" }),
        onSshProgress: () => () => {},
      },
    };
    renderPanel({ surface: "shell", tailscale: makeStatus() });
    expect(screen.queryByRole("button", { name: "Add via SSH" })).not.toBeInTheDocument();
    cleanup();

    // 5. Older Desktop Shell without connectSsh -> hidden.
    window.runkitShell = {
      version: "1.0.0",
      platform: "linux",
      hosts: {
        list: async () => ({ ok: true, hosts: [] }),
        add: async () => ({ ok: false, error: "unused" }),
        remove: async () => ({ ok: true }),
        switch: async () => ({ ok: true }),
        probe: async () => ({ ok: false, error: "unused" }),
        check: async () => ({ ok: true, results: [] }),
      },
    };
    renderPanel({ surface: "shell", tailscale: makeStatus() });
    expect(screen.queryByRole("button", { name: "Add via SSH" })).not.toBeInTheDocument();
  });

  it("streams shell SSH progress with clickable auth URLs & lock commands, handles error, and refreshes on success", async () => {
    let emitProgress: ((line: string) => void) | null = null;
    const hostList: ShellServer[] = [
      { id: "local", name: "macbook", url: "http://127.0.0.1:6123", active: true, current: true },
    ];
    const connectSsh = vi
      .fn()
      .mockImplementationOnce(async () => {
        emitProgress?.("connecting to freshbox…");
        emitProgress?.("Sign in: https://login.tailscale.com/a/abc999");
        emitProgress?.("Run: tailscale lock sign nodekey:1234abcd");
        return { ok: false, error: "timed out waiting for cert" };
      })
      .mockImplementationOnce(async () => {
        emitProgress?.("direct access verified at https://hk-freshbox.tail1234.ts.net");
        hostList.push({
          id: "fresh",
          name: "freshbox",
          url: "https://hk-freshbox.tail1234.ts.net",
          canonicalUrl: "https://hk-freshbox.tail1234.ts.net",
          active: false,
          current: false,
        });
        return {
          ok: true,
          host: hostList[1],
          origin: "https://hk-freshbox.tail1234.ts.net",
          transport: "tailnet",
          warning: "verify tailnet ACLs",
        };
      });

    window.runkitShell = {
      version: "1.0.0",
      platform: "darwin",
      hosts: {
        list: vi.fn().mockImplementation(async () => ({ ok: true, hosts: [...hostList] })),
        add: vi.fn(),
        remove: vi.fn(),
        switch: vi.fn(),
        probe: vi.fn(),
        check: vi.fn().mockResolvedValue({ ok: true, results: [] }),
        connectSsh,
        onSshProgress: (cb: (line: string) => void) => {
          emitProgress = cb;
          return () => {
            emitProgress = null;
          };
        },
      },
    };

    renderPanel({ surface: "shell", hostName: "macbook", tailscale: makeStatus() });
    fireEvent.click(screen.getByRole("button", { name: "Add via SSH" }));

    const form = screen.getByTestId("add-ssh-host-form");
    const targetInput = within(form).getByLabelText("SSH target");
    const tsCheckbox = within(form).getByLabelText(/Enable built-in Tailscale/);
    expect(tsCheckbox).not.toBeChecked();

    fireEvent.change(targetInput, { target: { value: "user@freshbox" } });
    fireEvent.click(tsCheckbox);
    expect(tsCheckbox).toBeChecked();

    // First attempt fails: keeps target & streamed progress with clickable URL + lock copy button.
    fireEvent.click(within(form).getByRole("button", { name: "Connect" }));
    expect(await within(form).findByRole("alert")).toHaveTextContent("timed out waiting for cert");
    expect(targetInput).toHaveValue("user@freshbox");
    const progressEl = within(form).getByTestId("add-ssh-progress");
    const link = within(progressEl).getByRole("link", { name: "https://login.tailscale.com/a/abc999" });
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    expect(within(progressEl).getByRole("button", { name: "Copy lock command" })).toBeInTheDocument();

    // Second attempt succeeds: passes tailscale:true, switchToHost:false, closes form, refreshes list, shows warning.
    fireEvent.click(within(form).getByRole("button", { name: "Connect" }));
    await waitFor(() =>
      expect(connectSsh).toHaveBeenLastCalledWith({
        target: "user@freshbox",
        tailscale: true,
        switchToHost: false,
      }),
    );
    expect(await screen.findByTestId("other-host-row-freshbox")).toBeInTheDocument();
    expect(screen.queryByTestId("add-ssh-host-form")).not.toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("verify tailnet ACLs");
  });

  it("aborts in-flight browser SSH request on Cancel and refreshes browser hosts on success", async () => {
    let capturedSignal: AbortSignal | undefined;
    vi.mocked(connectSshHost).mockImplementationOnce(
      async (_req, onProgress, signal) => {
        capturedSignal = signal;
        onProgress?.("connecting to buildbox…");
        return await new Promise((_resolve, reject) => {
          signal?.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")));
        });
      },
    );

    renderPanel({ surface: "browser", tailscale: makeStatus() });
    await waitFor(() => expect(getHosts).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole("button", { name: "Add via SSH" }));
    fireEvent.change(screen.getByLabelText("SSH target"), { target: { value: "user@buildbox" } });
    fireEvent.click(screen.getByRole("button", { name: "Connect" }));

    expect(await screen.findByTestId("add-ssh-progress")).toHaveTextContent("connecting to buildbox…");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(capturedSignal?.aborted).toBe(true);
    expect(screen.queryByTestId("add-ssh-host-form")).not.toBeInTheDocument();

    // Reopen and succeed.
    vi.mocked(connectSshHost).mockResolvedValueOnce({
      origin: "https://hk-buildbox.tail1234.ts.net",
      name: "buildbox",
      transport: "tailnet",
    });
    vi.mocked(getHosts).mockResolvedValueOnce({
      self: { hostname: "loom", os: "linux" },
      hosts: [
        {
          name: "buildbox",
          url: "https://hk-buildbox.tail1234.ts.net",
          transport: "tailnet",
          source: "hosts",
          readOnly: false,
        },
      ],
    });

    fireEvent.click(screen.getByRole("button", { name: "Add via SSH" }));
    fireEvent.change(screen.getByLabelText("SSH target"), { target: { value: "user@buildbox" } });
    fireEvent.click(screen.getByRole("button", { name: "Connect" }));

    expect(await screen.findByTestId("other-host-row-buildbox")).toBeInTheDocument();
    expect(screen.queryByTestId("add-ssh-host-form")).not.toBeInTheDocument();
  });
});
