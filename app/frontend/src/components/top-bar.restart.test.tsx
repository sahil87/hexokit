import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor, within } from "@testing-library/react";
import { TopBar } from "./top-bar";
import { ChromeProvider } from "@/contexts/chrome-context";
import { ThemeProvider } from "@/contexts/theme-context";
import { ToastProvider } from "@/components/toast";
import { StandaloneSessionContextProvider } from "@/contexts/session-context";
import type { SessionContextType } from "@/contexts/session-context";
import { stubMatchMedia } from "@/test-utils/match-media";

// The top bar is rendered without a RouterProvider: stub the hooks it and the
// restart dialog consume.
const mockNavigate = vi.fn();
vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => mockNavigate,
  useRouter: () => ({ history: { back: vi.fn(), forward: vi.fn() } }),
}));

beforeEach(() => {
  stubMatchMedia((query) => !query.includes("pointer: coarse"));
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

function renderBar(sessionValue: Partial<SessionContextType>) {
  return render(
    <ToastProvider>
      <ThemeProvider>
        <ChromeProvider>
          <StandaloneSessionContextProvider value={sessionValue}>
            <TopBar
              mode="server"
              sessions={[]}
              currentSession={null}
              currentWindow={null}
              sessionName=""
              windowName=""
              sidebarOpen={false}
              server="runkit"
              onNavigate={vi.fn()}
              onToggleSidebar={vi.fn()}
            />
          </StandaloneSessionContextProvider>
        </ChromeProvider>
      </ThemeProvider>
    </ToastProvider>,
  );
}

function openMenu(): HTMLElement {
  fireEvent.click(screen.getByLabelText("More controls"));
  return screen.getByRole("menu");
}

describe("Restart HexoKit… menu row", () => {
  it("renders in the App section after Help and Keyboard shortcuts, above the version row", () => {
    renderBar({ daemonVersion: "0.5.3" });
    const menu = openMenu();
    const labels = within(menu)
      .getAllByRole("menuitem")
      .map((el) => el.textContent ?? "");
    const restart = labels.findIndex((l) => l.includes("Restart HexoKit…"));
    expect(restart).toBeGreaterThan(-1);
    expect(restart).toBeGreaterThan(labels.findIndex((l) => l.includes("Keyboard shortcuts")));
    expect(restart).toBeGreaterThan(labels.findIndex((l) => l.includes("Help")));
    // The version row rides the App section's tail, after the restart row.
    const rows = Array.from(menu.querySelectorAll("button, a"));
    const restartEl = within(menu).getByRole("menuitem", { name: /Restart HexoKit…/ });
    const versionEl = within(menu).getByLabelText(/^HexoKit .*\(copy\)$/);
    expect(rows.indexOf(restartEl)).toBeLessThan(rows.indexOf(versionEl));
  });

  it("is hidden on a dev build", () => {
    renderBar({ daemonVersion: "dev" });
    const menu = openMenu();
    expect(within(menu).queryByRole("menuitem", { name: /Restart HexoKit/ })).not.toBeInTheDocument();
  });

  it("asks for confirmation first, then calls restartNow and watches the job on confirm", async () => {
    const restartNow = vi.fn().mockResolvedValue({
      status: "restarting",
      watch: { server: "rk-daemon", session: "rk-jobs", window: "restart", window_id: "@7" },
    });
    renderBar({ daemonVersion: "0.5.3", restartNow });
    fireEvent.click(within(openMenu()).getByRole("menuitem", { name: /Restart HexoKit…/ }));

    // Nothing fires until the confirm.
    const dialog = screen.getByRole("dialog", { name: "Restart HexoKit?" });
    expect(within(dialog).getByText(/fresh environment from your login shell/)).toBeInTheDocument();
    expect(restartNow).not.toHaveBeenCalled();

    fireEvent.click(within(dialog).getByRole("button", { name: "Restart" }));
    await waitFor(() => expect(restartNow).toHaveBeenCalledTimes(1));
    expect(screen.queryByRole("dialog", { name: "Restart HexoKit?" })).not.toBeInTheDocument();
    expect(await screen.findByText("rk-jobs:restart is running")).toBeInTheDocument();
  });

  it("Cancel closes the confirm without restarting", () => {
    const restartNow = vi.fn();
    renderBar({ daemonVersion: "0.5.3", restartNow });
    fireEvent.click(within(openMenu()).getByRole("menuitem", { name: /Restart HexoKit…/ }));
    fireEvent.click(within(screen.getByRole("dialog", { name: "Restart HexoKit?" })).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog", { name: "Restart HexoKit?" })).not.toBeInTheDocument();
    expect(restartNow).not.toHaveBeenCalled();
  });

  it("toasts the error message when the restart call fails", async () => {
    const restartNow = vi.fn().mockRejectedValue(new Error("daemon is down"));
    renderBar({ daemonVersion: "0.5.3", restartNow });
    fireEvent.click(within(openMenu()).getByRole("menuitem", { name: /Restart HexoKit…/ }));
    fireEvent.click(within(screen.getByRole("dialog", { name: "Restart HexoKit?" })).getByRole("button", { name: "Restart" }));
    expect(await screen.findByText("daemon is down")).toBeInTheDocument();
  });
});
