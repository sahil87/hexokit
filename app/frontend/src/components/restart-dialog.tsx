import { useNavigate } from "@tanstack/react-router";
import { Dialog } from "@/components/dialog";
import { controlClass } from "@/components/control";
import { useToast } from "@/components/toast";
import { useUpdateNotification } from "@/contexts/session-context";
import { consumeUpdateWatchTarget } from "@/hooks/use-update-click";

/**
 * Confirm for the overflow menu's `Restart HexoKit…` row. Mounted by the top
 * bar (not by the row): menu rows unmount when the menu closes after a click,
 * which would take the dialog with them. Confirm funnels through the same
 * `restartNow()` → `POST /api/restart` path and watch-toast the palette's
 * `HexoKit: Restart` action uses.
 */
export function RestartDialog({ onClose }: { onClose: () => void }) {
  const { restartNow } = useUpdateNotification();
  const navigate = useNavigate();
  const { addToast } = useToast();

  const confirm = () => {
    onClose();
    void restartNow()
      .then((result) => consumeUpdateWatchTarget(result, navigate, addToast))
      .catch((err: unknown) =>
        addToast(err instanceof Error ? err.message : "Restart failed", "error"),
      );
  };

  return (
    <Dialog title="Restart HexoKit?" onClose={onClose}>
      <p className="text-text-secondary mb-2.5">
        The daemon restarts with a fresh environment from your login shell. Open terminals and the
        dashboard reconnect in a few seconds; agents in tmux keep running.
      </p>
      <div className="flex gap-2">
        <button onClick={onClose} className={`flex-1 ${controlClass({ variant: "confirm" })}`}>
          Cancel
        </button>
        <button onClick={confirm} className={`flex-1 ${controlClass({ variant: "wide" })}`}>
          Restart
        </button>
      </div>
    </Dialog>
  );
}
