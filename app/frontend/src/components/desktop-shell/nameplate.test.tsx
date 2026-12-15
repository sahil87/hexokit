import { describe, it, expect, afterEach, vi } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor, within } from "@testing-library/react";
import { Nameplate } from "./nameplate";
import { ShellHostsProvider } from "./shell-hosts-context";
import { ToastProvider } from "@/components/toast";
import { ThemeProvider } from "@/contexts/theme-context";
import { InstanceAccentValueProvider } from "@/contexts/instance-accent-context";
import { HostMetricsProvider, MetricsProvider } from "@/contexts/session-context";

// jsdom has no layout: give the nameplate's measurement reads explicit widths
// so the right-to-left fold is observable. The root reports `rootWidth`; each
// field in the hidden measuring clone reports its natural width from this
// table, keyed by its text.
function stubLayout(rootWidth: number, widths: Record<string, number>, nameWidth = 50) {
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockImplementation(function (this: HTMLElement) {
    return this.getAttribute("data-testid") === "shell-nameplate" ? rootWidth : 0;
  });
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockImplementation(function (this: HTMLElement) {
    if (this.hasAttribute("data-np-name")) return nameWidth;
    if (this.hasAttribute("data-np-field")) {
      const text = this.textContent ?? "";
      const hit = Object.keys(widths).find((k) => text.includes(k));
      return hit ? widths[hit] : 0;
    }
    return 0;
  });
}

const data = {
  name: "ws-01",
  userMachine: "sahil@ws-01",
  os: "linux",
  kind: "net" as const,
  link: "tailscale",
  agents: 11,
};
const widths = { "sahil@ws-01": 100, linux: 60, tailscale: 70, "11 agents": 80 };

const shownKeys = () =>
  [...document.querySelectorAll("[data-np-shown]")].map((el) => el.getAttribute("data-np-shown"));

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("Nameplate", () => {
  it("renders a single-line Row 1 host pill without a second metadata line and surfaces OS, link, and agent count in HostDetails", () => {
    const { rerender } = render(
      <MetricsProvider value={null}>
        <HostMetricsProvider value={null}>
          <Nameplate data={data} connected />
        </HostMetricsProvider>
      </MetricsProvider>,
    );
    expect(shownKeys()).toEqual([]);
    const trigger = screen.getByRole("button", { name: "Host details: ws-01" });
    expect(trigger).toBeVisible();
    expect(screen.getByLabelText("Connected")).toBeVisible();

    fireEvent.click(trigger);
    const meta = screen.getByTestId("host-details-meta");
    expect(meta).toHaveTextContent("Linux · Tailscale · 11 agents");
    expect(meta.querySelector('svg[role="img"]')).toHaveAttribute(
      "aria-label",
      "network host (Tailscale / LAN)",
    );

    rerender(
      <MetricsProvider value={null}>
        <HostMetricsProvider value={null}>
          <Nameplate data={data} connected={false} />
        </HostMetricsProvider>
      </MetricsProvider>,
    );
    expect(screen.getByLabelText("Disconnected")).toBeVisible();
    rerender(
      <MetricsProvider value={null}>
        <HostMetricsProvider value={null}>
          <Nameplate data={data} />
        </HostMetricsProvider>
      </MetricsProvider>,
    );
    expect(shownKeys()).toEqual(["userMachine", "os", "link", "agents"]);
  });

  it("shows the name and every field in order when there is room (and in an unmeasured jsdom)", () => {
    render(<Nameplate data={data} />);
    expect(screen.getByTestId("shell-nameplate-name")).toHaveTextContent("ws-01");
    expect(shownKeys()).toEqual(["userMachine", "os", "link", "agents"]);
  });

  it("folds right-to-left as the band narrows: agents, then link, then OS, then user@machine — never the name", () => {
    // name 50 + 100 + 60 + 70 + 80 = 360 (field widths include their own separator) → all fit at 360.
    stubLayout(360, widths);
    render(<Nameplate data={data} />);
    expect(shownKeys()).toEqual(["userMachine", "os", "link", "agents"]);

    cleanup();
    stubLayout(359, widths);
    render(<Nameplate data={data} />);
    expect(shownKeys()).toEqual(["userMachine", "os", "link"]);

    cleanup();
    stubLayout(50 + 100 + 60 + 5, widths);
    render(<Nameplate data={data} />);
    expect(shownKeys()).toEqual(["userMachine", "os"]);

    cleanup();
    stubLayout(50 + 100 + 5, widths);
    render(<Nameplate data={data} />);
    expect(shownKeys()).toEqual(["userMachine"]);

    cleanup();
    stubLayout(60, widths);
    render(<Nameplate data={data} />);
    expect(shownKeys()).toEqual([]);
    expect(screen.getByTestId("shell-nameplate-name")).toHaveTextContent("ws-01");
  });

  it("labels the kind glyph for assistive tech and draws it before the OS text", () => {
    render(<Nameplate data={{ ...data, kind: "local" }} />);
    const os = document.querySelector('[data-np-shown="os"]');
    expect(os?.querySelector('svg[role="img"]')).toHaveAttribute("aria-label", "this machine");
    expect(os?.textContent).toBe("linux");
  });

  it("marks a hover preview with data-peek and the → prefix", () => {
    render(<Nameplate data={{ name: "lab" }} peek />);
    expect(screen.getByTestId("shell-nameplate")).toHaveAttribute("data-peek", "true");
    expect(screen.getByTestId("shell-nameplate-name").textContent).toBe("→ lab");
  });

  it("renders only the name for a host that reported nothing", () => {
    render(<Nameplate data={{ name: "lab" }} />);
    expect(shownKeys()).toEqual([]);
  });

  it("reports each layout pass so the strip can re-measure the light", () => {
    const onLayout = vi.fn();
    render(<Nameplate data={data} onLayout={onLayout} />);
    expect(onLayout).toHaveBeenCalled();
  });

  it("renders a color swatch when color is supplied and omits it otherwise", () => {
    const { rerender } = render(<Nameplate data={data} connected color="#b78bfa" />);
    const swatch = screen.getByTestId("shell-nameplate-swatch");
    expect(swatch).toHaveStyle({ backgroundColor: "rgb(183, 139, 250)" });

    rerender(<Nameplate data={data} connected color={null} />);
    expect(screen.queryByTestId("shell-nameplate-swatch")).toBeNull();
  });

  it("shows quick host-switcher squares in HostDetails when showQuickHostSwitcher is true in multi-host shell", async () => {
    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      servers: {
        list: vi.fn().mockResolvedValue({
          ok: true,
          servers: [
            { id: "a", name: "ws-01", url: "http://a:3000", active: true, accentColor: "#27b364" },
            { id: "b", name: "ws-02", url: "http://b:3000", active: false, accentColor: "#b78bfa" },
          ],
        }),
        switch: vi.fn().mockResolvedValue({ ok: true }),
      },
    };
    try {
      render(
        <ThemeProvider>
          <ToastProvider>
            <MetricsProvider value={null}>
              <HostMetricsProvider value={null}>
                <InstanceAccentValueProvider
                  value={{ color: null, isExplicit: false, stripeHex: "#27b364", washHex: null, titlebarHex: null, setColor: vi.fn() }}
                >
                  <ShellHostsProvider>
                    <Nameplate data={data} connected showQuickHostSwitcher />
                  </ShellHostsProvider>
                </InstanceAccentValueProvider>
              </HostMetricsProvider>
            </MetricsProvider>
          </ToastProvider>
        </ThemeProvider>,
      );
      fireEvent.click(screen.getByRole("button", { name: "Host details: ws-01" }));
      const switcher = await screen.findByTestId("host-details-quick-switcher");
      expect(within(switcher).getAllByTestId("shell-host-square")).toHaveLength(2);
    } finally {
      delete window.runkitShell;
    }
  });
});
