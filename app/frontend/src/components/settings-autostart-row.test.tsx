import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, cleanup, waitFor, within } from "@testing-library/react";

const getDaemonAutostartMock = vi.fn();
vi.mock("@/api/client", async (importActual) => ({
  ...(await importActual<typeof import("@/api/client")>()),
  getDaemonAutostart: () => getDaemonAutostartMock(),
}));

import { DaemonAutostartRow, AUTOSTART_ON_COMMAND, AUTOSTART_OFF_COMMAND } from "./settings-autostart-row";

beforeEach(() => {
  vi.clearAllMocks();
});

afterEach(() => {
  cleanup();
});

describe("DaemonAutostartRow", () => {
  it("shows the Linux state with on/off commands and the lingering note", async () => {
    getDaemonAutostartMock.mockResolvedValue({
      supported: true,
      summary: "off (lingering is off)",
      status: { platform: "linux", registered: true, enabled: true, starts_at: "login", stale: false },
    });
    render(<DaemonAutostartRow />);
    const state = await screen.findByTestId("settings-daemon-autostart-state");
    expect(state).toHaveTextContent("off (lingering is off)");
    const row = screen.getByTestId("settings-daemon-autostart");
    expect(within(row).getByText(AUTOSTART_ON_COMMAND)).toBeInTheDocument();
    expect(within(row).getByText(AUTOSTART_OFF_COMMAND)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: `Copy ${AUTOSTART_ON_COMMAND}` })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: `Copy ${AUTOSTART_OFF_COMMAND}` })).toBeInTheDocument();
    expect(screen.getByText(/enables lingering for your user/)).toBeInTheDocument();
  });

  it("says macOS is login only, not boot", async () => {
    getDaemonAutostartMock.mockResolvedValue({
      supported: true,
      summary: "login only (not boot)",
      status: { platform: "darwin", registered: true, enabled: true, starts_at: "login", stale: false },
    });
    render(<DaemonAutostartRow />);
    expect(await screen.findByTestId("settings-daemon-autostart-state")).toHaveTextContent("login only (not boot)");
    expect(screen.getByText(/starts at login only, not at boot/)).toBeInTheDocument();
  });

  it("has no control besides the copy buttons", async () => {
    getDaemonAutostartMock.mockResolvedValue({ supported: true, summary: "on (boot)", status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", stale: false } });
    render(<DaemonAutostartRow />);
    const row = await screen.findByTestId("settings-daemon-autostart");
    for (const button of within(row).getAllByRole("button")) {
      expect(button).toHaveAccessibleName(/^Copy rk daemon autostart (on|off)$/);
    }
    expect(within(row).queryByRole("checkbox")).toBeNull();
    expect(within(row).queryByRole("switch")).toBeNull();
  });

  it("renders unavailable with the reason and no commands when unsupported", async () => {
    getDaemonAutostartMock.mockResolvedValue({ supported: false, summary: "unavailable", error: "systemd not found" });
    render(<DaemonAutostartRow />);
    expect(await screen.findByTestId("settings-daemon-autostart-state")).toHaveTextContent("unavailable — systemd not found");
    expect(screen.queryByText(AUTOSTART_ON_COMMAND)).toBeNull();
  });

  it("renders nothing when the read fails (older daemon)", async () => {
    getDaemonAutostartMock.mockRejectedValue(new Error("404"));
    const { container } = render(<DaemonAutostartRow />);
    await waitFor(() => expect(getDaemonAutostartMock).toHaveBeenCalledTimes(1));
    expect(container).toBeEmptyDOMElement();
  });
});
