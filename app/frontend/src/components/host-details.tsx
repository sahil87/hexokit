import { useState } from "react";
import {
  autoUpdate, FloatingPortal, offset, shift, useClick, useDismiss,
  useFloating, useInteractions, useRole,
} from "@floating-ui/react";
import { useHostMetrics, useMetrics } from "@/contexts/session-context";
import { useOccludes } from "@/hooks/use-occludes";
import { HostMetrics } from "./host-metrics";

/** The desktop strip supplies the host name. In a browser the connection
 * dot alone opens the same details without taking another row. */
export function HostDetails({ connected, name, machine }: {
  connected: boolean;
  name?: string;
  machine?: string;
}) {
  const [open, setOpen] = useState(false);
  const { refs, floatingStyles, context } = useFloating({
    open,
    onOpenChange: setOpen,
    placement: "bottom-start",
    strategy: "fixed",
    middleware: [offset(8), shift({ padding: 8 })],
    whileElementsMounted: autoUpdate,
  });
  const { getReferenceProps, getFloatingProps } = useInteractions([
    useClick(context), useDismiss(context), useRole(context),
  ]);
  useOccludes("transient", open);
  const status = connected ? "Connected" : "Disconnected";
  return (
    <>
      <button
        ref={refs.setReference}
        type="button"
        className="rk-shell-no-drag inline-flex h-6 min-w-6 max-w-full items-center justify-center gap-1.5 rounded hover:bg-bg-card"
        aria-label={`Host details: ${name ?? status}`}
        {...getReferenceProps()}
      >
        <span
          role="img"
          aria-label={status}
          className={`h-2 w-2 shrink-0 rounded-full ${connected ? "bg-accent-green" : "bg-text-secondary"}`}
        />
        {name && <span className="truncate">{name}</span>}
      </button>
      {open && (
        <FloatingPortal>
          <div
            ref={refs.setFloating}
            style={floatingStyles}
            {...getFloatingProps()}
            aria-label="Host details"
            className="rk-shell-no-drag z-50 max-h-[80vh] w-64 overflow-y-auto rounded-md border border-border bg-bg-primary p-3 font-mono text-xs text-text-primary shadow-lg"
          >
            <div className="mb-2 break-all">{name && `${name} · `}{status}</div>
            <HostFacts machine={machine} />
          </div>
        </FloatingPortal>
      )}
    </>
  );
}

function HostFacts({ machine }: { machine?: string }) {
  const serverMetrics = useMetrics();
  const hostMetrics = useHostMetrics();
  const metrics = serverMetrics ?? hostMetrics;
  return (
    <>
      <div className="mb-2 break-all text-text-secondary">{machine ?? metrics?.hostname}</div>
      {metrics && <HostMetrics metrics={metrics} />}
    </>
  );
}
