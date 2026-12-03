import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import { render, screen, fireEvent, cleanup, waitFor } from "@testing-library/react";
import type { GuiStatus, SettingsEntry } from "@/api/client";
import { OTHER_WM, DESKTOP_SET_OFF_TOAST } from "@/lib/gui-desktop";

// Confirm seam: the AppLayout-mounted restart dialog's request.
const request = vi.fn();
vi.mock("@/contexts/gui-restart-context", () => ({
  useGuiRestartRequest: () => ({ request }),
}));

// Toast seam: capture the off-GUI info toast without the provider.
const addToast = vi.fn();
vi.mock("@/components/toast", () => ({
  useToast: () => ({ addToast }),
}));

vi.mock("@/api/client", async (importActual) => ({
  ...(await importActual<typeof import("@/api/client")>()),
  fetchGuiStatus: vi.fn(),
  restartGui: vi.fn().mockResolvedValue({ ok: true }),
}));

import { fetchGuiStatus, restartGui } from "@/api/client";
import { GuiWMPicker } from "./gui-wm-picker";

const ENTRY: SettingsEntry = {
  key: "gui.wm",
  kind: "string",
  default: "",
  description: "Window manager",
  category: "behavior",
  ui: true,
  live: false,
  value: "",
};

function status(overrides: Partial<GuiStatus> = {}): GuiStatus {
  return {
    id: "host",
    enabled: true,
    backend: "Xtigervnc",
    reachable: true,
    display: ":10",
    width: 1920,
    height: 1080,
    viewers: 1,
    wm: "icewm-session",
    locked: false,
    geometry: "auto",
    socket: "/run/host.sock",
    session: "rk-gui",
    reason: "",
    apps: [],
    uptime_seconds: 0,
    wm_candidates: [
      { name: "icewm-session", label: "IceWM", kind: "wm", installed: true },
      { name: "startlxqt", label: "LXQt", kind: "session", installed: true },
    ],
    ...overrides,
  };
}

const XFCE_MISSING = {
  name: "startxfce4",
  label: "XFCE",
  kind: "session" as const,
  installed: false,
  hint: "sudo apt install --no-install-recommends xfce4",
};

function renderPicker(value = "", commit = vi.fn().mockResolvedValue(undefined)) {
  return {
    commit,
    ...render(<GuiWMPicker entry={ENTRY} value={value} commit={commit} />),
  };
}

beforeEach(() => {
  request.mockReset().mockResolvedValue(true);
  addToast.mockReset();
  vi.mocked(fetchGuiStatus).mockReset();
  vi.mocked(restartGui).mockClear();
});

afterEach(cleanup);

describe("GuiWMPicker", () => {
  it("renders the free-text control while the status fetch pends", () => {
    vi.mocked(fetchGuiStatus).mockReturnValue(new Promise(() => {}));
    renderPicker();
    expect(document.getElementById("setting-gui.wm")).toBeInstanceOf(HTMLInputElement);
  });

  it("lists Auto (ladder) → candidates → Other… once the document resolves", async () => {
    vi.mocked(fetchGuiStatus).mockResolvedValue(status());
    renderPicker();
    const select = await screen.findByRole("combobox");
    expect(select).toHaveAttribute("id", "setting-gui.wm");
    expect(
      Array.from(select.querySelectorAll("option")).map((o) => [o.value, o.textContent]),
    ).toEqual([
      ["", "Auto (ladder)"],
      ["icewm-session", "IceWM"],
      ["startlxqt", "LXQt"],
      [OTHER_WM, "Other…"],
    ]);
  });

  it("choosing a candidate commits it through the seam and never calls the restart route", async () => {
    vi.mocked(fetchGuiStatus).mockResolvedValue(status());
    const { commit } = renderPicker();
    const select = await screen.findByRole("combobox");
    fireEvent.change(select, { target: { value: "startlxqt" } });
    await waitFor(() => expect(commit).toHaveBeenCalledWith("startlxqt"));
    expect(vi.mocked(restartGui)).not.toHaveBeenCalled();
    // The enabled document sends the flow into the restart confirm.
    await waitFor(() => expect(request).toHaveBeenCalledOnce());
  });

  it("choosing Auto commits the unset convention (null)", async () => {
    vi.mocked(fetchGuiStatus).mockResolvedValue(status());
    const { commit } = renderPicker("icewm-session");
    const select = await screen.findByRole("combobox");
    fireEvent.change(select, { target: { value: "" } });
    await waitFor(() => expect(commit).toHaveBeenCalledWith(null));
  });

  it("Other… reveals the text field without writing anything", async () => {
    vi.mocked(fetchGuiStatus).mockResolvedValue(status());
    const { commit } = renderPicker();
    const select = await screen.findByRole("combobox");
    fireEvent.change(select, { target: { value: OTHER_WM } });
    expect(screen.getByRole("textbox")).toBeInTheDocument();
    expect(commit).not.toHaveBeenCalled();
  });

  it("a typed name commits through the pick flow", async () => {
    vi.mocked(fetchGuiStatus).mockResolvedValue(status());
    const { commit } = renderPicker();
    const select = await screen.findByRole("combobox");
    fireEvent.change(select, { target: { value: OTHER_WM } });
    const input = screen.getByRole("textbox");
    fireEvent.change(input, { target: { value: "xfwm4" } });
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(commit).toHaveBeenCalledWith("xfwm4"));
    await waitFor(() => expect(request).toHaveBeenCalledOnce());
  });

  it("a stored non-candidate pin selects Other… with the field pre-filled", async () => {
    vi.mocked(fetchGuiStatus).mockResolvedValue(status());
    renderPicker("xfwm4");
    const select = await screen.findByRole("combobox");
    expect(select).toHaveValue(OTHER_WM);
    expect(screen.getByRole("textbox")).toHaveValue("xfwm4");
  });

  it("an empty candidate list offers exactly Auto (ladder) and Other…", async () => {
    vi.mocked(fetchGuiStatus).mockResolvedValue(status({ wm_candidates: [] }));
    renderPicker();
    const select = await screen.findByRole("combobox");
    expect(Array.from(select.querySelectorAll("option")).map((o) => o.textContent)).toEqual([
      "Auto (ladder)",
      "Other…",
    ]);
  });

  it("a rejected fetch keeps the free-text control, committing as before", async () => {
    vi.mocked(fetchGuiStatus).mockRejectedValue(new Error("down"));
    const { commit } = renderPicker();
    const input = await screen.findByRole("textbox");
    expect(input.id).toBe("setting-gui.wm");
    fireEvent.change(input, { target: { value: "openbox" } });
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(commit).toHaveBeenCalledWith("openbox"));
    expect(screen.queryByRole("combobox")).toBeNull();
    expect(screen.queryByTestId("gui-wm-install-more")).toBeNull();
    expect(request).not.toHaveBeenCalled();
  });

  it("missing desktops render as disabled options and an 'Install more' disclosure with their install lines", async () => {
    vi.mocked(fetchGuiStatus).mockResolvedValue(
      status({ wm_candidates: [...status().wm_candidates!, XFCE_MISSING] }),
    );
    renderPicker();
    const select = await screen.findByRole("combobox");
    const options = Array.from(select.querySelectorAll("option")).map((o) => [
      o.value,
      o.textContent,
      o.disabled,
    ]);
    expect(options).toEqual([
      ["", "Auto (ladder)", false],
      ["icewm-session", "IceWM", false],
      ["startlxqt", "LXQt", false],
      ["startxfce4", "XFCE — not installed", true],
      [OTHER_WM, "Other…", false],
    ]);

    // The disclosure starts collapsed and expands to one line per desktop.
    const disclosure = screen.getByTestId("gui-wm-install-more");
    expect(disclosure).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByTestId("gui-wm-install-line")).toBeNull();
    fireEvent.click(disclosure);
    expect(disclosure).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("gui-wm-install-line").textContent).toBe(
      "XFCE: sudo apt install --no-install-recommends xfce4",
    );
  });

  it("no disclosure renders when every candidate is installed", async () => {
    vi.mocked(fetchGuiStatus).mockResolvedValue(status());
    renderPicker();
    await screen.findByRole("combobox");
    expect(screen.queryByTestId("gui-wm-install-more")).toBeNull();
  });

  it("the Other… field's placeholder names a starter binary", async () => {
    vi.mocked(fetchGuiStatus).mockResolvedValue(status());
    renderPicker();
    const select = await screen.findByRole("combobox");
    fireEvent.change(select, { target: { value: OTHER_WM } });
    expect(screen.getByRole("textbox")).toHaveAttribute("placeholder", "binary name, e.g. startlxde");
  });

  it("a disabled GUI writes, skips the confirm, and toasts the takes-effect-later line", async () => {
    vi.mocked(fetchGuiStatus)
      .mockResolvedValueOnce(status())
      .mockResolvedValueOnce(status({ enabled: false, reachable: false, display: "" }));
    const { commit } = renderPicker();
    const select = await screen.findByRole("combobox");
    fireEvent.change(select, { target: { value: "startlxqt" } });
    await waitFor(() => expect(commit).toHaveBeenCalledWith("startlxqt"));
    await waitFor(() =>
      expect(addToast).toHaveBeenCalledWith(DESKTOP_SET_OFF_TOAST, "info"),
    );
    expect(request).not.toHaveBeenCalled();
    expect(vi.mocked(restartGui)).not.toHaveBeenCalled();
  });
});

describe("GuiWMPicker focus hand-off", () => {
  it("moves focus from the pending free-text fallback to the select that replaces it", async () => {
    let resolveStatus: (s: GuiStatus) => void = () => {};
    vi.mocked(fetchGuiStatus).mockReturnValue(new Promise<GuiStatus>((r) => { resolveStatus = r; }));
    renderPicker();
    const fallback = screen.getByRole("textbox");
    fallback.focus();
    resolveStatus(status());
    const select = await screen.findByRole("combobox", { name: "gui.wm" });
    expect(document.activeElement).toBe(select);
  });

  it("leaves focus alone when the fallback did not own it", async () => {
    let resolveStatus: (s: GuiStatus) => void = () => {};
    vi.mocked(fetchGuiStatus).mockReturnValue(new Promise<GuiStatus>((r) => { resolveStatus = r; }));
    renderPicker();
    resolveStatus(status());
    await screen.findByRole("combobox", { name: "gui.wm" });
    expect(document.activeElement).toBe(document.body);
  });
});
