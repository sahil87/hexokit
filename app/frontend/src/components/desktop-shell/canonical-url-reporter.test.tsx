import { describe, it, expect, afterEach, vi } from "vitest";
import { render, cleanup, waitFor } from "@testing-library/react";
import { ShellCanonicalUrlReporter } from "./canonical-url-reporter";
import { InstanceNameValueProvider } from "@/contexts/instance-name-context";
import { StandaloneSessionContextProvider } from "@/contexts/session-context";
import { narrowTailscaleSignal, type TailscaleSignal } from "@/lib/tailscale-signal";

function bridgeWithCanonicalUrl(): ReturnType<typeof vi.fn> {
  const set = vi.fn().mockResolvedValue({ ok: true });
  window.runkitShell = { version: "1.2.3", platform: "darwin", canonicalUrl: { set } };
  return set;
}

function makeSignal(overrides: Partial<TailscaleSignal> = {}): TailscaleSignal {
  return narrowTailscaleSignal({
    state: "off",
    enabled: false,
    desiredHostname: "hk-macbook",
    allowTailnetMembers: false,
    ...overrides,
  });
}

function renderReporter(tailscale: TailscaleSignal | null, healthCanonicalUrl: string | null = null) {
  return render(
    <InstanceNameValueProvider
      value={{
        hostname: "macbook",
        instanceName: null,
        displayName: "macbook",
        canonicalUrl: healthCanonicalUrl,
        setInstanceName: () => {},
      }}
    >
      <StandaloneSessionContextProvider value={{}} tailscale={tailscale}>
        <ShellCanonicalUrlReporter />
      </StandaloneSessionContextProvider>
    </InstanceNameValueProvider>,
  );
}

afterEach(() => {
  cleanup();
  delete window.runkitShell;
});

describe("ShellCanonicalUrlReporter", () => {
  it("reports nothing while both tailscale signal and health canonicalUrl are unresolved", () => {
    const set = bridgeWithCanonicalUrl();
    renderReporter(null, null);
    expect(set).not.toHaveBeenCalled();
  });

  it("reports health canonicalUrl initially, then tracks event: tailscale ready and clear transitions", async () => {
    const set = bridgeWithCanonicalUrl();
    const { rerender } = renderReporter(null, "https://hk-macbook.tail1234.ts.net");
    await waitFor(() => expect(set).toHaveBeenCalledWith("https://hk-macbook.tail1234.ts.net"));
    expect(set).toHaveBeenCalledTimes(1);

    // SSE arrives with the same canonicalUrl -> ref dedupes without duplicate IPC.
    rerender(
      <InstanceNameValueProvider
        value={{
          hostname: "macbook",
          instanceName: null,
          displayName: "macbook",
          canonicalUrl: "https://hk-macbook.tail1234.ts.net",
          setInstanceName: () => {},
        }}
      >
        <StandaloneSessionContextProvider
          value={{}}
          tailscale={makeSignal({
            state: "ready",
            enabled: true,
            canonicalUrl: "https://hk-macbook.tail1234.ts.net",
          })}
        >
          <ShellCanonicalUrlReporter />
        </StandaloneSessionContextProvider>
      </InstanceNameValueProvider>,
    );
    expect(set).toHaveBeenCalledTimes(1);

    // Tailscale turns off -> clears canonicalUrl to "".
    rerender(
      <InstanceNameValueProvider
        value={{
          hostname: "macbook",
          instanceName: null,
          displayName: "macbook",
          canonicalUrl: "https://hk-macbook.tail1234.ts.net",
          setInstanceName: () => {},
        }}
      >
        <StandaloneSessionContextProvider
          value={{}}
          tailscale={makeSignal({ state: "off", enabled: false, canonicalUrl: "" })}
        >
          <ShellCanonicalUrlReporter />
        </StandaloneSessionContextProvider>
      </InstanceNameValueProvider>,
    );
    await waitFor(() => expect(set).toHaveBeenCalledWith(""));
    expect(set).toHaveBeenCalledTimes(2);
  });

  it("transitions from off to ready to off with ref dedupe", async () => {
    const set = bridgeWithCanonicalUrl();
    const { rerender } = renderReporter(makeSignal({ state: "off", canonicalUrl: "" }), null);
    await waitFor(() => expect(set).toHaveBeenCalledWith(""));
    expect(set).toHaveBeenCalledTimes(1);

    rerender(
      <InstanceNameValueProvider
        value={{
          hostname: "macbook",
          instanceName: null,
          displayName: "macbook",
          canonicalUrl: null,
          setInstanceName: () => {},
        }}
      >
        <StandaloneSessionContextProvider
          value={{}}
          tailscale={makeSignal({
            state: "ready",
            enabled: true,
            canonicalUrl: "https://hk-macbook.tail1234.ts.net",
          })}
        >
          <ShellCanonicalUrlReporter />
        </StandaloneSessionContextProvider>
      </InstanceNameValueProvider>,
    );
    await waitFor(() => expect(set).toHaveBeenCalledWith("https://hk-macbook.tail1234.ts.net"));
    expect(set).toHaveBeenCalledTimes(2);

    rerender(
      <InstanceNameValueProvider
        value={{
          hostname: "macbook",
          instanceName: null,
          displayName: "macbook",
          canonicalUrl: null,
          setInstanceName: () => {},
        }}
      >
        <StandaloneSessionContextProvider
          value={{}}
          tailscale={makeSignal({ state: "off", enabled: false, canonicalUrl: "" })}
        >
          <ShellCanonicalUrlReporter />
        </StandaloneSessionContextProvider>
      </InstanceNameValueProvider>,
    );
    await waitFor(() => expect(set).toHaveBeenLastCalledWith(""));
    expect(set).toHaveBeenCalledTimes(3);
  });

  it("renders nothing and never throws in a plain browser (no bridge)", () => {
    const { container } = renderReporter(
      makeSignal({ state: "ready", canonicalUrl: "https://hk-macbook.tail1234.ts.net" }),
    );
    expect(container.innerHTML).toBe("");
  });

  it("reports resolved displayName via hostIdentity.set, skips empty, and dedupes identical values", async () => {
    const setIdentity = vi.fn().mockResolvedValue({ ok: true });
    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      hostIdentity: { set: setIdentity },
    };

    const { rerender } = render(
      <InstanceNameValueProvider
        value={{
          hostname: "",
          instanceName: null,
          displayName: "",
          canonicalUrl: null,
          setInstanceName: () => {},
        }}
      >
        <StandaloneSessionContextProvider value={{}} tailscale={null}>
          <ShellCanonicalUrlReporter />
        </StandaloneSessionContextProvider>
      </InstanceNameValueProvider>,
    );
    expect(setIdentity).not.toHaveBeenCalled();

    // Resolves OS hostname -> hasInstanceName: false
    rerender(
      <InstanceNameValueProvider
        value={{
          hostname: "aws-02.ec2.internal",
          instanceName: null,
          displayName: "aws-02",
          canonicalUrl: null,
          setInstanceName: () => {},
        }}
      >
        <StandaloneSessionContextProvider value={{}} tailscale={null}>
          <ShellCanonicalUrlReporter />
        </StandaloneSessionContextProvider>
      </InstanceNameValueProvider>,
    );
    await waitFor(() =>
      expect(setIdentity).toHaveBeenCalledWith({ displayName: "aws-02", hasInstanceName: false }),
    );
    expect(setIdentity).toHaveBeenCalledTimes(1);

    // Same displayName + hasInstanceName -> deduped
    rerender(
      <InstanceNameValueProvider
        value={{
          hostname: "aws-02.ec2.internal",
          instanceName: null,
          displayName: "aws-02",
          canonicalUrl: "https://hk-aws-02.tail1234.ts.net",
          setInstanceName: () => {},
        }}
      >
        <StandaloneSessionContextProvider value={{}} tailscale={null}>
          <ShellCanonicalUrlReporter />
        </StandaloneSessionContextProvider>
      </InstanceNameValueProvider>,
    );
    expect(setIdentity).toHaveBeenCalledTimes(1);

    // Explicit instance_name set -> hasInstanceName: true
    rerender(
      <InstanceNameValueProvider
        value={{
          hostname: "aws-02.ec2.internal",
          instanceName: "Build 02",
          displayName: "Build 02",
          canonicalUrl: "https://hk-aws-02.tail1234.ts.net",
          setInstanceName: () => {},
        }}
      >
        <StandaloneSessionContextProvider value={{}} tailscale={null}>
          <ShellCanonicalUrlReporter />
        </StandaloneSessionContextProvider>
      </InstanceNameValueProvider>,
    );
    await waitFor(() =>
      expect(setIdentity).toHaveBeenCalledWith({ displayName: "Build 02", hasInstanceName: true }),
    );
    expect(setIdentity).toHaveBeenCalledTimes(2);
  });
});
