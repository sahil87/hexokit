import type { ReactNode } from "react";
import { useHostMetrics, useMetrics } from "@/contexts/session-context";
import { useOptionalInstanceAccent } from "@/contexts/instance-accent-context";
import { DetailsPopover } from "./details-popover";
import { HostMetrics } from "./host-metrics";
import { HostSquares } from "./desktop-shell/host-squares";
import { useOptionalShellHosts } from "./desktop-shell/shell-hosts-context";

/** The active host name opens its login and live metrics. */
export function HostDetails({
  connected,
  name,
  peek = false,
  machine,
  color,
  showQuickHostSwitcher = false,
  quickHostSwitcher,
}: {
  connected: boolean;
  name: string;
  peek?: boolean;
  machine?: string;
  color?: string | null;
  showQuickHostSwitcher?: boolean;
  quickHostSwitcher?: ReactNode;
}) {
  const status = connected ? "Connected" : "Disconnected";
  const shellHosts = useOptionalShellHosts();
  const stripeHex = useOptionalInstanceAccent()?.stripeHex ?? null;
  const switcher =
    quickHostSwitcher ??
    (showQuickHostSwitcher &&
    shellHosts?.interactive &&
    shellHosts.servers &&
    shellHosts.servers.length > 1 ? (
      <div
        data-testid="host-details-quick-switcher"
        className="mb-2.5 border-b border-border pb-2.5"
      >
        <div className="mb-1.5 text-[10px] font-semibold uppercase tracking-wider text-text-secondary">
          Switch Host
        </div>
        <div className="flex flex-wrap items-center gap-1">
          <HostSquares
            servers={shellHosts.servers}
            platform={shellHosts.platform}
            selfColor={stripeHex}
            canReorder={shellHosts.canReorder}
            compactGap
            hintsOn={shellHosts.holdHints}
            onSwitch={shellHosts.selectHost}
            onHover={shellHosts.setHoverId}
            onReorder={shellHosts.reorderHost}
            onOpenMenu={shellHosts.openMenu}
            onOpenActions={shellHosts.openActions}
            onDraggingChange={shellHosts.setDragging}
            onRelease={() => {}}
          />
        </div>
      </div>
    ) : null);

  return (
    <DetailsPopover
      label="Host details"
      name={name}
      trigger={
        <>
          {color && (
            <span
              aria-hidden="true"
              data-testid="shell-nameplate-swatch"
              className="size-[9px] shrink-0 rounded-[2.5px] border border-white/35"
              style={{ backgroundColor: color }}
            />
          )}
          <span className="truncate">{peek ? `→ ${name}` : name}</span>
          <span
            role="img"
            aria-label={status}
            className={`size-1.5 shrink-0 rounded-full ${connected ? "bg-accent-green" : "bg-text-secondary"}`}
          />
        </>
      }
    >
      {switcher}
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
