import { createContext, useCallback, useContext, useMemo, useRef, useState } from "react";
import { MajorUpdateConfirmDialog } from "@/components/major-update-dialog";
import type { MajorHexokitUpdate } from "@/lib/palette/update";

/**
 * Layout-level confirmation seam for major HexoKit upgrades that cycle all
 * tmux sessions on the host. Mirrors `GuiRestartRequest` / `GuiOffRequest` so
 * transient triggers (top-bar chip, overflow menu, command palette, check toast)
 * hand off to a single dialog that survives menu/palette/toast teardown.
 *
 * Returns `undefined` when no provider is mounted; major-update callers fail
 * closed in that case so an unconfirmed `allowMajor: true` request never fires.
 */
export type MajorUpdateConfirmRequest = {
  request: (info: MajorHexokitUpdate) => Promise<boolean>;
};

const MajorUpdateConfirmContext = createContext<MajorUpdateConfirmRequest | undefined>(undefined);

export function MajorUpdateConfirmProvider({
  value,
  children,
}: {
  value?: MajorUpdateConfirmRequest;
  children: React.ReactNode;
}) {
  const [pending, setPending] = useState<MajorHexokitUpdate | null>(null);
  const resolveRef = useRef<((confirmed: boolean) => void) | null>(null);

  const settle = useCallback((confirmed: boolean) => {
    const resolve = resolveRef.current;
    resolveRef.current = null;
    setPending(null);
    resolve?.(confirmed);
  }, []);

  const request = useCallback((info: MajorHexokitUpdate) => {
    // Resolve any superseded open prompt with false before replacing it.
    if (resolveRef.current) {
      resolveRef.current(false);
      resolveRef.current = null;
    }
    setPending(info);
    return new Promise<boolean>((resolve) => {
      resolveRef.current = resolve;
    });
  }, []);

  const contextValue = useMemo<MajorUpdateConfirmRequest>(
    () => value ?? { request },
    [value, request],
  );

  return (
    <MajorUpdateConfirmContext.Provider value={contextValue}>
      {children}
      {!value && pending && (
        <MajorUpdateConfirmDialog
          current={pending.current}
          latest={pending.latest}
          onCancel={() => settle(false)}
          onConfirm={() => settle(true)}
        />
      )}
    </MajorUpdateConfirmContext.Provider>
  );
}

export function useMajorUpdateConfirm(): MajorUpdateConfirmRequest | undefined {
  return useContext(MajorUpdateConfirmContext);
}
