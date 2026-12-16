import { describe, it, expect, afterEach, vi } from "vitest";
import { render, screen, fireEvent, cleanup, act, waitFor } from "@testing-library/react";
import { MajorUpdateConfirmDialog } from "./major-update-dialog";
import {
  MajorUpdateConfirmProvider,
  useMajorUpdateConfirm,
} from "@/contexts/major-update-context";

afterEach(cleanup);

describe("MajorUpdateConfirmDialog", () => {
  it("renders title, three warning paragraphs, and actions with initial focus on Cancel", () => {
    const onCancel = vi.fn();
    const onConfirm = vi.fn();
    render(
      <MajorUpdateConfirmDialog
        current="3.44.0"
        latest="4.0.0"
        onCancel={onCancel}
        onConfirm={onConfirm}
      />,
    );

    expect(screen.getByRole("heading", { name: "Major update: HexoKit v3.44.0 → v4.0.0" })).toBeInTheDocument();
    expect(screen.getByText("tmux >= 3.8")).toBeInTheDocument();
    expect(
      screen.getByText(/will cycle all running tmux sessions and agents on this computer/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/HexoKit will snapshot your workspaces first/),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Only continue when you are ready to cycle every session on this computer."),
    ).toBeInTheDocument();

    const cancelBtn = screen.getByRole("button", { name: "Cancel" });
    const confirmBtn = screen.getByRole("button", { name: "Cycle sessions & update to v4.0.0" });
    expect(cancelBtn).toHaveFocus();
    expect(confirmBtn).toBeInTheDocument();
  });

  it("invokes onCancel on Cancel click, Escape key, and backdrop click", () => {
    const onCancel = vi.fn();
    const { container } = render(
      <MajorUpdateConfirmDialog
        current="3.44.0"
        latest="4.0.0"
        onCancel={onCancel}
        onConfirm={vi.fn()}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onCancel).toHaveBeenCalledTimes(1);

    fireEvent.keyDown(document, { key: "Escape" });
    expect(onCancel).toHaveBeenCalledTimes(2);

    const overlay = container.querySelector(".fixed.inset-0.z-40")!;
    fireEvent.click(overlay);
    expect(onCancel).toHaveBeenCalledTimes(3);
  });

  it("invokes onConfirm on confirm button click", () => {
    const onConfirm = vi.fn();
    render(
      <MajorUpdateConfirmDialog
        current="3.44.0"
        latest="4.0.0"
        onCancel={vi.fn()}
        onConfirm={onConfirm}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Cycle sessions & update to v4.0.0" }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });
});

describe("MajorUpdateConfirmProvider", () => {
  function Consumer({ onResult }: { onResult: (v: boolean) => void }) {
    const confirm = useMajorUpdateConfirm();
    return (
      <div>
        <button
          type="button"
          onClick={() => {
            void confirm?.request({ current: "3.44.0", latest: "4.0.0" }).then(onResult);
          }}
        >
          open-4
        </button>
        <button
          type="button"
          onClick={() => {
            void confirm?.request({ current: "3.44.0", latest: "5.0.0" }).then(onResult);
          }}
        >
          open-5
        </button>
      </div>
    );
  }

  it("resolves true on confirm and false on cancel", async () => {
    const results: boolean[] = [];
    render(
      <MajorUpdateConfirmProvider>
        <Consumer onResult={(v) => results.push(v)} />
      </MajorUpdateConfirmProvider>,
    );

    fireEvent.click(screen.getByText("open-4"));
    expect(screen.getByRole("heading", { name: "Major update: HexoKit v3.44.0 → v4.0.0" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cycle sessions & update to v4.0.0" }));
    await waitFor(() => expect(results).toEqual([true]));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

    fireEvent.click(screen.getByText("open-4"));
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(results).toEqual([true, false]));
  });

  it("resolves a superseded promise with false when request is called while already open", async () => {
    const results: boolean[] = [];
    render(
      <MajorUpdateConfirmProvider>
        <Consumer onResult={(v) => results.push(v)} />
      </MajorUpdateConfirmProvider>,
    );

    act(() => {
      fireEvent.click(screen.getByText("open-4"));
    });
    expect(screen.getByRole("heading", { name: "Major update: HexoKit v3.44.0 → v4.0.0" })).toBeInTheDocument();

    act(() => {
      fireEvent.click(screen.getByText("open-5"));
    });
    await waitFor(() => expect(results).toEqual([false]));
    expect(screen.getByRole("heading", { name: "Major update: HexoKit v3.44.0 → v5.0.0" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Cycle sessions & update to v5.0.0" }));
    await waitFor(() => expect(results).toEqual([false, true]));
  });
});
