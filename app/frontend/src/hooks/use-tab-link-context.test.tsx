import { describe, it, expect, afterEach } from "vitest";
import { render, screen, cleanup } from "@testing-library/react";
import { InstanceNameValueProvider } from "@/contexts/instance-name-context";
import { useTabLinkContext } from "./use-tab-link-context";

function Probe() {
  const { shortHostName } = useTabLinkContext();
  return <span data-testid="short-host">{shortHostName}</span>;
}

afterEach(cleanup);

describe("useTabLinkContext shortHostName", () => {
  it("shortens a dotted FQDN hostname to the label before the first dot", () => {
    render(
      <InstanceNameValueProvider
        value={{
          hostname: "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal",
          instanceName: null,
          displayName: "dev-ws-sahil-04",
          setInstanceName: () => {},
        }}
      >
        <Probe />
      </InstanceNameValueProvider>,
    );
    expect(screen.getByTestId("short-host").textContent).toBe("dev-ws-sahil-04");
  });

  it("preserves an explicit instanceName verbatim even with dots", () => {
    render(
      <InstanceNameValueProvider
        value={{
          hostname: "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal",
          instanceName: "My Box 2.0",
          displayName: "My Box 2.0",
          setInstanceName: () => {},
        }}
      >
        <Probe />
      </InstanceNameValueProvider>,
    );
    expect(screen.getByTestId("short-host").textContent).toBe("My Box 2.0");
  });
});
