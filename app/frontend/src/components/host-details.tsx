import { useHostMetrics, useMetrics } from "@/contexts/session-context";
import { useOptionalInstanceAccent } from "@/contexts/instance-accent-context";
import { osLabel, type HostKind } from "@/lib/shell-strip";
import { DetailsPopover } from "./details-popover";
import { HostMetrics } from "./host-metrics";
import { HostSquares } from "./desktop-shell/host-squares";
import { KindGlyph } from "./desktop-shell/nameplate";
import { useOptionalShellHosts } from "./desktop-shell/shell-hosts-context";

function formatMetaLabel(value: string): string {
  if (!value) return value;
  if (value === "lan") return "LAN";
  if (value === "macOS") return value;
  return value.charAt(0).toUpperCase() + value.slice(1);
}

/** The active host name opens its login and live metrics. */
export function HostDetails({
  connected,
  name,
  peekName,
  machine,
  os,
  kind,
  link,
  agents,
  color,
  showQuickHostSwitcher = false,
}: {
  connected: boolean;
  name: string;
  peekName?: string;
  machine?: string;
  os?: string;
  kind?: HostKind;
  link?: string;
  agents?: number;
  color?: string | null;
  showQuickHostSwitcher?: boolean;
}) {
  const status = connected ? "Connected" : "Disconnected";
  const shellHosts = useOptionalShellHosts();
  const stripeHex = useOptionalInstanceAccent()?.stripeHex ?? null;
  const metaParts: string[] = [];
  if (os) metaParts.push(formatMetaLabel(osLabel(os)));
  if (link) metaParts.push(formatMetaLabel(link));
  if (agents !== undefined) metaParts.push(`${agents} ${agents === 1 ? "agent" : "agents"}`);
  const showMeta = kind !== undefined || metaParts.length > 0;
  const switcher =
    showQuickHostSwitcher &&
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
            onDraggingChange={shellHosts.setDragging}
            onRelease={() => {}}
          />
        </div>
      </div>
    ) : null;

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
          <span className="truncate">{peekName ? `→ ${peekName}` : name}</span>
          <span
            role="img"
            aria-label={status}
            className={`size-1.5 shrink-0 rounded-full ${connected ? "bg-accent-green" : "bg-text-secondary"}`}
          />
        </>
      }
    >
      {switcher}
      <div className="mb-1.5 break-all font-semibold">{name} <span className="font-normal text-text-secondary">· {status}</span></div>
      <HostFacts machine={machine} kind={kind} metaParts={showMeta ? metaParts : null} />
    </DetailsPopover>
  );
}

function HostFacts({
  machine,
  kind,
  metaParts,
}: {
  machine?: string;
  kind?: HostKind;
  metaParts: string[] | null;
}) {
  const serverMetrics = useMetrics();
  const hostMetrics = useHostMetrics();
  const metrics = serverMetrics ?? hostMetrics;
  const login = machine ?? metrics?.hostname;
  return (
    <>
      {login && <div className="mb-1.5 break-all text-text-secondary">{login}</div>}
      {metaParts && (
        <div
          data-testid="host-details-meta"
          className="mb-2 flex items-center gap-1.5 border-b border-border pb-2 text-[11px] text-text-secondary"
        >
          {kind !== undefined && <KindGlyph kind={kind} />}
          <span>{metaParts.join(" · ")}</span>
        </div>
      )}
      {metrics && <HostMetrics metrics={metrics} />}
    </>
  );
}
