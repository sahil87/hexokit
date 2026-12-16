import { useState } from "react";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, cleanup, waitFor, within, fireEvent } from "@testing-library/react";
import { ApiError } from "@/api/client";
import type { SettingsRegistry } from "@/components/settings-registry-seam";

const getDaemonAutostartMock = vi.fn();
const setDaemonAutostartMock = vi.fn();
vi.mock("@/api/client", async (importActual) => ({
  ...(await importActual<typeof import("@/api/client")>()),
  getDaemonAutostart: () => getDaemonAutostartMock(),
  setDaemonAutostart: (enabled: boolean) => setDaemonAutostartMock(enabled),
}));

import {
  DaemonAutostartRow,
  AUTOSTART_ON_COMMAND,
  AUTOSTART_OFF_COMMAND,
  isAutostartEnabled,
} from "./settings-autostart-row";

beforeEach(() => {
  vi.clearAllMocks();
});

afterEach(() => {
  cleanup();
});

describe("isAutostartEnabled", () => {
  it("treats on (boot) and login only (not boot) as enabled and every off* or unsupported state as disabled", () => {
    expect(isAutostartEnabled({ supported: true, summary: "on (boot)" })).toBe(true);
    expect(isAutostartEnabled({ supported: true, summary: "login only (not boot)" })).toBe(true);
    expect(isAutostartEnabled({ supported: true, summary: "off" })).toBe(false);
    expect(isAutostartEnabled({ supported: true, summary: "off (lingering is off)" })).toBe(false);
    expect(isAutostartEnabled({ supported: true, summary: "off (lingering unknown)" })).toBe(false);
    expect(isAutostartEnabled({ supported: true, summary: "off (registered but disabled)" })).toBe(false);
    expect(isAutostartEnabled({ supported: false, summary: "unavailable" })).toBe(false);
  });
});

describe("DaemonAutostartRow", () => {
  it("renders unchecked for Linux off (lingering is off) and flips to on (boot) when toggled", async () => {
    getDaemonAutostartMock.mockResolvedValue({
      supported: true,
      summary: "off (lingering is off)",
      status: { platform: "linux", registered: true, enabled: true, starts_at: "login", stale: false },
    });
    setDaemonAutostartMock.mockResolvedValue({
      supported: true,
      summary: "on (boot)",
      status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", linger: true, stale: false },
    });

    render(<DaemonAutostartRow />);
    const toggle = await screen.findByRole("switch", { name: "Daemon autostart" });
    expect(toggle).toHaveAttribute("aria-checked", "false");
    expect(screen.getByTestId("settings-daemon-autostart-state")).toHaveTextContent("off (lingering is off)");
    expect(screen.getByText(/enables lingering for your user/)).toBeInTheDocument();

    fireEvent.click(toggle);
    await waitFor(() => expect(setDaemonAutostartMock).toHaveBeenCalledWith(true));
    await waitFor(() => expect(toggle).toHaveAttribute("aria-checked", "true"));
    expect(screen.getByTestId("settings-daemon-autostart-state")).toHaveTextContent("on (boot)");
  });

  it("renders checked for macOS login only (not boot) and disables when toggled off", async () => {
    getDaemonAutostartMock.mockResolvedValue({
      supported: true,
      summary: "login only (not boot)",
      status: { platform: "darwin", registered: true, enabled: true, starts_at: "login", stale: false },
    });
    setDaemonAutostartMock.mockResolvedValue({
      supported: true,
      summary: "off",
      status: { platform: "darwin", registered: false, enabled: false, starts_at: "", stale: false },
    });

    render(<DaemonAutostartRow />);
    const toggle = await screen.findByRole("switch", { name: "Daemon autostart" });
    expect(toggle).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("settings-daemon-autostart-state")).toHaveTextContent("login only (not boot)");
    expect(screen.getByText(/start at login only, not before login at boot/)).toBeInTheDocument();

    fireEvent.click(toggle);
    await waitFor(() => expect(setDaemonAutostartMock).toHaveBeenCalledWith(false));
    await waitFor(() => expect(toggle).toHaveAttribute("aria-checked", "false"));
    expect(screen.getByTestId("settings-daemon-autostart-state")).toHaveTextContent("off");
  });

  it("shows a Refresh button when an enabled registration is stale", async () => {
    getDaemonAutostartMock.mockResolvedValue({
      supported: true,
      summary: "on (boot)",
      status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", stale: true },
    });
    setDaemonAutostartMock.mockResolvedValue({
      supported: true,
      summary: "on (boot)",
      status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", stale: false },
    });

    render(<DaemonAutostartRow />);
    const refresh = await screen.findByRole("button", { name: "Refresh" });
    fireEvent.click(refresh);
    await waitFor(() => expect(setDaemonAutostartMock).toHaveBeenCalledWith(true));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Refresh" })).toBeNull());
  });

  it("shows inline error and copyable sudo + CLI remediation when enabling fails", async () => {
    getDaemonAutostartMock.mockResolvedValue({
      supported: true,
      summary: "off",
      status: { platform: "linux", registered: false, enabled: false, starts_at: "", stale: false },
    });
    setDaemonAutostartMock.mockRejectedValue(
      new Error(
        "daemon autostart: could not enable lingering for sahil\nRun this, then re-run 'xk daemon autostart on':\n  sudo loginctl enable-linger sahil",
      ),
    );

    render(<DaemonAutostartRow />);
    const toggle = await screen.findByRole("switch", { name: "Daemon autostart" });
    fireEvent.click(toggle);

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/could not enable lingering for sahil/);
    expect(toggle).toHaveAttribute("aria-checked", "false");
    const row = screen.getByTestId("settings-daemon-autostart");
    expect(within(row).getByRole("button", { name: "Copy sudo loginctl enable-linger sahil" })).toBeInTheDocument();
    expect(within(row).getByRole("button", { name: `Copy ${AUTOSTART_ON_COMMAND}` })).toBeInTheDocument();
  });

  it("shows a helpful message and CLI fallback when an older daemon returns 405", async () => {
    getDaemonAutostartMock.mockResolvedValue({
      supported: true,
      summary: "on (boot)",
      status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", stale: false },
    });
    setDaemonAutostartMock.mockRejectedValue(new ApiError("Method Not Allowed", 405));

    render(<DaemonAutostartRow />);
    fireEvent.click(await screen.findByRole("switch", { name: "Daemon autostart" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/too old to toggle autostart from Settings/);
    expect(screen.getByRole("button", { name: `Copy ${AUTOSTART_OFF_COMMAND}` })).toBeInTheDocument();
  });

  it("renders unavailable with the reason and no switch when unsupported", async () => {
    getDaemonAutostartMock.mockResolvedValue({ supported: false, summary: "unavailable", error: "systemd not found" });
    render(<DaemonAutostartRow />);
    expect(await screen.findByTestId("settings-daemon-autostart-state")).toHaveTextContent("unavailable — systemd not found");
    expect(screen.queryByRole("switch")).toBeNull();
    expect(screen.queryByText(AUTOSTART_ON_COMMAND)).toBeNull();
  });

  it("renders nothing when the read fails (older daemon)", async () => {
    getDaemonAutostartMock.mockRejectedValue(new Error("404"));
    const { container } = render(<DaemonAutostartRow />);
    await waitFor(() => expect(getDaemonAutostartMock).toHaveBeenCalledTimes(1));
    expect(container).toBeEmptyDOMElement();
  });

  describe("Autorestore on system restart", () => {
    function Harness({
      initialAutorestore = false,
      commitError,
    }: {
      initialAutorestore?: boolean;
      commitError?: Error;
    }) {
      const [autorestore, setAutorestore] = useState(initialAutorestore);
      const commitSpy = vi.fn(async (key: string, value: string | boolean | null) => {
        if (commitError) throw commitError;
        if (key === "daemon.autorestore") setAutorestore(value === true);
      });
      const registry: SettingsRegistry = {
        entries: [],
        settingValue: (key) => (key === "daemon.autorestore" ? autorestore : null),
        commitSetting: commitSpy,
        syncEntryValue: vi.fn(),
      };
      return <DaemonAutostartRow registry={registry} />;
    }

    it("is disabled with helper text when autostart is off and ignores clicks", async () => {
      getDaemonAutostartMock.mockResolvedValue({
        supported: true,
        summary: "off",
        status: { platform: "linux", registered: false, enabled: false, starts_at: "", stale: false },
      });

      render(<Harness initialAutorestore={false} />);
      const toggle = await screen.findByTestId("settings-daemon-autorestore-toggle");
      expect(toggle).toBeDisabled();
      expect(toggle).toHaveAttribute("aria-checked", "false");
      expect(screen.getByText("Requires Daemon autostart to be enabled.")).toBeInTheDocument();
      expect(screen.getByText(/when HexoKit starts after a system reboot\./)).toBeInTheDocument();

      fireEvent.click(toggle);
      expect(toggle).toHaveAttribute("aria-checked", "false");
    });

    it("commits daemon.autorestore on Linux on (boot) and macOS login only (not boot)", async () => {
      getDaemonAutostartMock.mockResolvedValue({
        supported: true,
        summary: "on (boot)",
        status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", linger: true, stale: false },
      });

      render(<Harness />);
      const linuxToggle = await screen.findByTestId("settings-daemon-autorestore-toggle");
      expect(linuxToggle).toBeEnabled();
      expect(screen.queryByText("Requires Daemon autostart to be enabled.")).toBeNull();
      fireEvent.click(linuxToggle);
      await waitFor(() => expect(linuxToggle).toHaveAttribute("aria-checked", "true"));

      cleanup();
      getDaemonAutostartMock.mockResolvedValue({
        supported: true,
        summary: "login only (not boot)",
        status: { platform: "darwin", registered: true, enabled: true, starts_at: "login", stale: false },
      });

      render(<Harness />);
      const macToggle = await screen.findByTestId("settings-daemon-autorestore-toggle");
      expect(macToggle).toBeEnabled();
      expect(screen.getByText(/after a reboot and login\./)).toBeInTheDocument();
      fireEvent.click(macToggle);
      await waitFor(() => expect(macToggle).toHaveAttribute("aria-checked", "true"));
    });

    it("disables without clearing stored preference when autostart turns off, and re-enables with it intact", async () => {
      getDaemonAutostartMock.mockResolvedValue({
        supported: true,
        summary: "on (boot)",
        status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", linger: true, stale: false },
      });
      setDaemonAutostartMock
        .mockResolvedValueOnce({
          supported: true,
          summary: "off",
          status: { platform: "linux", registered: false, enabled: false, starts_at: "", stale: false },
        })
        .mockResolvedValueOnce({
          supported: true,
          summary: "on (boot)",
          status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", linger: true, stale: false },
        });

      render(<Harness initialAutorestore={true} />);
      const autostartToggle = await screen.findByRole("switch", { name: "Daemon autostart" });
      const autorestoreToggle = screen.getByTestId("settings-daemon-autorestore-toggle");
      expect(autorestoreToggle).toBeEnabled();
      expect(autorestoreToggle).toHaveAttribute("aria-checked", "true");

      // Turn autostart off — autorestore disables and retains aria-checked="true".
      fireEvent.click(autostartToggle);
      await waitFor(() => expect(autorestoreToggle).toBeDisabled());
      expect(autorestoreToggle).toHaveAttribute("aria-checked", "true");
      expect(screen.getByText("Requires Daemon autostart to be enabled.")).toBeInTheDocument();

      // Turn autostart back on — autorestore re-enables with stored true intact.
      fireEvent.click(autostartToggle);
      await waitFor(() => expect(autorestoreToggle).toBeEnabled());
      expect(autorestoreToggle).toHaveAttribute("aria-checked", "true");
    });

    it("renders an inline error when commitSetting rejects", async () => {
      getDaemonAutostartMock.mockResolvedValue({
        supported: true,
        summary: "on (boot)",
        status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", linger: true, stale: false },
      });

      render(<Harness commitError={new Error("disk full")} />);
      const toggle = await screen.findByTestId("settings-daemon-autorestore-toggle");
      fireEvent.click(toggle);
      expect(await screen.findByRole("alert")).toHaveTextContent("disk full");
      expect(toggle).toHaveAttribute("aria-checked", "false");
    });
  });
});
