import { useHostMetrics, useMetrics } from "@/contexts/session-context";
import { DetailsPopover } from "./details-popover";
import { HostMetrics } from "./host-metrics";

/** The active host name opens its login and live metrics. */
export function HostDetails({ connected, name, machine }: {
  connected: boolean;
  name: string;
  machine?: string;
}) {
  const status = connected ? "Connected" : "Disconnected";
  return (
    <DetailsPopover label="Host details" name={name} trigger={
      <>
        <span className="truncate">{name}</span>
        <span
          role="img"
          aria-label={status}
          className={`size-1.5 shrink-0 rounded-full ${connected ? "bg-accent-green" : "bg-text-secondary"}`}
        />
      </>
    }>
      <div className="mb-2 break-all">{name} · {status}</div>
      <HostFacts machine={machine} />
    </DetailsPopover>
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
