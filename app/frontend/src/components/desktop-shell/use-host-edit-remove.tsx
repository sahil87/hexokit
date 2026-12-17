import { useCallback, useLayoutEffect, useRef, useState } from "react";
import type { Dispatch, SetStateAction } from "react";
import { Dialog } from "@/components/dialog";
import { controlClass } from "@/components/control";
import { HostFormDialog, INVALID_HOST_URL_MESSAGE, reduceOrigin } from "@/components/host-form-dialog";
import { useToast } from "@/components/toast";
import { useOptionalInstanceName } from "@/contexts/instance-name-context";
import { shortHostLabel } from "@/lib/host-label";
import {
  canConfirmedRemoveShellHost,
  canRemoveShellHost,
  canRenameShellHost,
  canSetShellHostUrl,
  confirmedRemoveShellHost,
  removeShellHost,
  renameShellHost,
  setShellHostUrl,
} from "@/lib/shell";
import type { ShellServer } from "@/lib/shell";
import { shellHostMenuRows } from "@/lib/shell-strip";
import type { ShellHostMenuRow } from "@/lib/shell-strip";

export interface HostEditRemoveFlow {
  canRename: boolean;
  canRemove: boolean;
  canEditRow: (row: ShellHostMenuRow) => boolean;
  dialogOpen: boolean;
  editTarget: ShellHostMenuRow | null;
  confirmTarget: ShellHostMenuRow | null;
  canSetUrl: boolean;
  openEdit: (row: ShellHostMenuRow) => void;
  requestRemove: (row: ShellHostMenuRow) => void;
  saveEdit: (values: { name: string; url: string }) => string | null;
  cancelEdit: () => void;
  confirmRemove: () => void;
  cancelRemove: () => void;
}

export function useHostEditRemove({
  servers,
  setServers,
  fetchServers,
  platform,
  refocus,
}: {
  servers: ShellServer[];
  setServers: Dispatch<SetStateAction<ShellServer[] | null>>;
  fetchServers: () => void;
  platform: string;
  refocus: (id: string) => void;
}): HostEditRemoveFlow {
  const { addToast } = useToast();
  const instanceNameCtx = useOptionalInstanceName();
  const rows = shellHostMenuRows(servers, platform);
  const rowsRef = useRef<ShellHostMenuRow[]>([]);
  useLayoutEffect(() => {
    rowsRef.current = rows;
  });

  const [confirmTarget, setConfirmTarget] = useState<ShellHostMenuRow | null>(null);
  const [editTarget, setEditTarget] = useState<ShellHostMenuRow | null>(null);
  const canRemoveConfirmed = canConfirmedRemoveShellHost();
  const canRename = canRenameShellHost();
  const canSetUrl = canSetShellHostUrl();
  const canRemove = canRemoveShellHost() || canRemoveConfirmed;

  const finishRemove = useCallback(
    (id: string, confirmed: boolean) => {
      const invoke = confirmed ? confirmedRemoveShellHost : removeShellHost;
      void invoke(id).then((ok) => {
        if (!ok) addToast("Shell host remove failed", "error");
        fetchServers();
      });
    },
    [addToast, fetchServers],
  );

  const requestRemove = useCallback(
    (row: ShellHostMenuRow) => {
      if (canRemoveConfirmed) setConfirmTarget(row);
      else finishRemove(row.id, false);
    },
    [canRemoveConfirmed, finishRemove],
  );

  const confirmRemove = useCallback(() => {
    const target = confirmTarget;
    setConfirmTarget(null);
    if (target) finishRemove(target.id, true);
  }, [confirmTarget, finishRemove]);

  const cancelRemove = useCallback(() => {
    const target = confirmTarget;
    setConfirmTarget(null);
    if (target) refocus(target.id);
  }, [confirmTarget, refocus]);

  const openEdit = useCallback((row: ShellHostMenuRow) => {
    setEditTarget(row);
  }, []);

  const cancelEdit = useCallback(() => {
    const target = editTarget;
    setEditTarget(null);
    if (target) refocus(target.id);
  }, [editTarget, refocus]);

  const canEditRow = useCallback(
    (row: ShellHostMenuRow) => (row.active ? canRename || canSetUrl : canSetUrl),
    [canRename, canSetUrl],
  );

  // Compare against both the dialog prefill and the live row: untouched URLs
  // are never parsed, and a background refetch cannot cause a stale write.
  const saveEdit = useCallback(
    ({ name: nameValue, url: urlValue }: { name: string; url: string }): string | null => {
      const target = editTarget;
      if (!target) return null;
      const live = rowsRef.current.find((row) => row.id === target.id) ?? target;
      const name = nameValue.trim();
      const urlRaw = urlValue.trim();
      let origin = live.origin;
      if (canSetUrl && urlRaw !== "" && urlRaw !== target.origin) {
        const reduced = reduceOrigin(urlRaw);
        if (reduced === null) return INVALID_HOST_URL_MESSAGE;
        origin = reduced;
      }
      setEditTarget(null);
      refocus(target.id);
      const urlChanged = canSetUrl && origin !== live.origin;
      const ops: Promise<unknown>[] = [];

      if (target.active) {
        if (instanceNameCtx) {
          const prevInstanceName = instanceNameCtx.instanceName ?? "";
          if (name !== prevInstanceName) {
            instanceNameCtx.setInstanceName(name === "" ? null : name);
            const nextLabel = name || shortHostLabel(instanceNameCtx.hostname) || live.name;
            if (nextLabel !== live.name) {
              setServers((prev) =>
                prev
                  ? prev.map((server) => (server.id === target.id ? { ...server, name: nextLabel } : server))
                  : prev,
              );
              if (canRename) {
                ops.push(
                  renameShellHost(target.id, nextLabel).then((ok) => {
                    if (!ok) addToast("Shell host rename failed", "error");
                  }),
                );
              }
            }
          }
        } else {
          const nameChanged = name !== "" && name !== target.name && name !== live.name;
          if (nameChanged) {
            setServers((prev) =>
              prev
                ? prev.map((server) => (server.id === target.id ? { ...server, name } : server))
                : prev,
            );
            ops.push(
              renameShellHost(target.id, name).then((ok) => {
                if (!ok) addToast("Shell host rename failed", "error");
              }),
            );
          }
        }
      }

      if (urlChanged) {
        ops.push(
          setShellHostUrl(target.id, origin).then((ok) => {
            if (!ok) addToast("Shell host URL update failed", "error");
          }),
        );
      }
      if (ops.length > 0) {
        void Promise.all(ops).then(() => fetchServers());
      }
      return null;
    },
    [editTarget, canSetUrl, canRename, instanceNameCtx, setServers, addToast, fetchServers, refocus],
  );

  return {
    canRename,
    canRemove,
    canEditRow,
    dialogOpen: confirmTarget !== null || editTarget !== null,
    editTarget,
    confirmTarget,
    canSetUrl,
    openEdit,
    requestRemove,
    saveEdit,
    cancelEdit,
    confirmRemove,
    cancelRemove,
  };
}

export function HostEditRemoveDialogs({ flow }: { flow: HostEditRemoveFlow }) {
  const instanceNameCtx = useOptionalInstanceName();
  const isSelf = flow.editTarget?.active === true;
  const selfInitialName =
    isSelf && instanceNameCtx ? (instanceNameCtx.instanceName ?? "") : (flow.editTarget?.name ?? "");
  const selfPlaceholder =
    isSelf && instanceNameCtx ? (shortHostLabel(instanceNameCtx.hostname) || flow.editTarget?.name) : undefined;
  return (
    <>
      {flow.confirmTarget !== null && (
        // Lift the modal above the popover in the same stacking context.
        <div className="relative z-[60]">
          <Dialog title="Remove host" onClose={flow.cancelRemove}>
            <p className="mb-3 text-sm text-text-secondary">
              Are you sure you want to remove <strong>{flow.confirmTarget.name}</strong> (
              {flow.confirmTarget.origin})?
            </p>
            <div className="flex gap-2">
              <button
                onClick={flow.cancelRemove}
                className={`flex-1 ${controlClass({ variant: "confirm" })}`}
              >
                Cancel
              </button>
              <button
                onClick={flow.confirmRemove}
                className={`flex-1 ${controlClass({ variant: "confirm", danger: true })}`}
              >
                Remove
              </button>
            </div>
          </Dialog>
        </div>
      )}
      {flow.editTarget !== null && (
        <HostFormDialog
          mode="edit"
          title={isSelf ? "Edit host" : "Edit host URL"}
          initialName={selfInitialName}
          initialUrl={flow.editTarget.origin}
          nameEditable={isSelf ? flow.canRename || instanceNameCtx !== null : false}
          namePlaceholder={selfPlaceholder}
          nameHint={
            isSelf
              ? (instanceNameCtx ? "Empty uses the hostname." : undefined)
              : `Owned by ${flow.editTarget.name} — switch to that host to rename it.`
          }
          urlEnabled={flow.canSetUrl}
          submitLabel="Save"
          onSubmit={flow.saveEdit}
          onCancel={flow.cancelEdit}
        />
      )}
    </>
  );
}
