import { Dialog } from "@/components/dialog";
import { controlClass } from "@/components/control";

export type MajorUpdateConfirmDialogProps = {
  current: string;
  latest: string;
  onCancel: () => void;
  onConfirm: () => void;
};

/**
 * Confirmation modal shown before any UI update trigger fires a major HexoKit
 * upgrade that requires cycling all running tmux sessions on the host.
 * Built on `<Dialog>` (which owns focus trap, Escape/backdrop dismissal, and
 * `useOccludes("modal", true)` so Desktop Shell native web guests hide).
 */
export function MajorUpdateConfirmDialog({
  current,
  latest,
  onCancel,
  onConfirm,
}: MajorUpdateConfirmDialogProps) {
  const cleanCurrent = current.replace(/^v/, "");
  const cleanLatest = latest.replace(/^v/, "");

  return (
    <Dialog
      title={`Major update: HexoKit v${cleanCurrent} → v${cleanLatest}`}
      onClose={onCancel}
    >
      <div className="space-y-2 text-text-secondary mb-3">
        <p>
          This major release requires <code className="text-text-primary">tmux &gt;= 3.8</code> and{" "}
          <strong className="text-text-primary">
            will cycle all running tmux sessions and agents on this computer
          </strong>
          .
        </p>
        <p>
          HexoKit will snapshot your workspaces first so you can restore windows afterwards, but all
          live terminal processes and active agent runs on this host will stop.
        </p>
        <p>Only continue when you are ready to cycle every session on this computer.</p>
      </div>
      <div className="flex gap-2">
        <button
          type="button"
          onClick={onCancel}
          className={controlClass({ variant: "confirm", className: "px-3" })}
        >
          Cancel
        </button>
        <button
          type="button"
          onClick={onConfirm}
          className={controlClass({ variant: "confirm", danger: true, className: "flex-1 px-3" })}
        >
          {`Cycle sessions & update to v${cleanLatest}`}
        </button>
      </div>
    </Dialog>
  );
}
