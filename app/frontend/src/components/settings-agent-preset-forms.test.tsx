import { describe, it, expect, afterEach } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { NameForm } from "./settings-agent-preset-forms";

afterEach(cleanup);

const noop = async () => {};

function SettingsWithForm({ palette, showForm = true }: { palette: boolean; showForm?: boolean }) {
  return (
    <div>
      {palette && (
        <div role="dialog" aria-modal="true" aria-label="Command palette">
          <input aria-label="Search actions" data-testid="palette-input" />
        </div>
      )}
      <div role="dialog" aria-modal="true" aria-label="Settings">
        {showForm && (
          <NameForm title="Editing" headerLabel="Rename night-shift" verb="Save" initialName="night-shift" takenNames={[]} onSubmit={noop} onCancel={() => {}} />
        )}
      </div>
    </div>
  );
}

describe("NameForm initial focus", () => {
  it("focuses its name field when mounted inside the focused layer", () => {
    render(<SettingsWithForm palette={false} />);
    expect(screen.getByLabelText("Preset name")).toHaveFocus();
    expect(screen.getByRole("group", { name: "Rename night-shift" })).toHaveAttribute("data-focus-owner");
  });

  it("leaves focus in a higher modal (the command palette) that owns it when the form mounts", () => {
    // The palette holds focus; then the form mounts (a late config response).
    const { rerender } = render(<SettingsWithForm palette showForm={false} />);
    screen.getByTestId("palette-input").focus();
    rerender(<SettingsWithForm palette />);
    expect(screen.getByTestId("palette-input")).toHaveFocus();
    expect(screen.getByLabelText("Preset name")).not.toHaveFocus();
  });
});
