import { HostDetails } from "@/components/host-details";
import { useLayoutEffect, useRef, useState } from "react";
import { HOST_KIND_LABEL, nameplateFields, visibleFieldCount } from "@/lib/shell-strip";
import type { HostKind, NameplateData, NameplateField } from "@/lib/shell-strip";

/**
 * The strip's host nameplate: the host name (bold, never folded — it
 * truncates) followed by `·`-separated fields — user@machine, OS with a kind
 * glyph, link, agent count. Fields fold right-to-left as the band narrows
 * (agents first), measurement-driven: a hidden clone lays every field out at
 * its natural width and a ResizeObserver on the nameplate re-fits them. The
 * nameplate is `flex: 1` after the squares, so folding can never move a
 * square. `peek` renders a hover preview of another host (dimmed, `→ ` before
 * the name — styled in globals.css off `data-peek`).
 */

const KIND_GLYPHS: Record<HostKind, string[]> = {
  local: ['<rect x="3" y="3.5" width="10" height="7" rx="1"/>', '<path d="M1.5 13h13"/>'],
  net: [
    '<rect x="2.5" y="2.5" width="11" height="4.5" rx="1"/>',
    '<rect x="2.5" y="9" width="11" height="4.5" rx="1"/>',
    '<path d="M5 4.75h.01M5 11.25h.01"/>',
  ],
};

/** Monochrome kind glyph (`currentColor`), labelled for assistive tech. */
function KindGlyph({ kind }: { kind: HostKind }) {
  return (
    <svg
      role="img"
      aria-label={HOST_KIND_LABEL[kind]}
      width="12"
      height="12"
      viewBox="0 0 16 16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.4"
      strokeLinecap="round"
      strokeLinejoin="round"
      // Static, build-time path data — never user input.
      dangerouslySetInnerHTML={{ __html: KIND_GLYPHS[kind].join("") }}
    />
  );
}

function FieldContent({ field }: { field: NameplateField }) {
  return (
    <>
      {field.kind !== undefined && <KindGlyph kind={field.kind} />}
      {field.text}
    </>
  );
}

export interface NameplateProps {
  data: NameplateData;
  /** Active host name when `data` holds a hover-peeked host, keeping the
   *  HostDetails popover bound to the active host's metrics. */
  activeName?: string;
  peek?: boolean;
  /** Host accent color swatch shown beside the host name in the desktop shell. */
  color?: string | null;
  /** Show the quick host-switcher strip inside `HostDetails` (when sidebar is closed or on `/`). */
  showQuickHostSwitcher?: boolean;
  /** The terminal toolbar moves the login behind the active host name. */
  connected?: boolean;
  /** Called after each layout pass (fold changes included) so the strip can
   *  re-measure where the light should end. */
  onLayout?: () => void;
}

export function Nameplate({
  data,
  activeName,
  peek = false,
  color,
  showQuickHostSwitcher = false,
  connected,
  onLayout,
}: NameplateProps) {
  const fields = nameplateFields(connected === undefined ? data : { ...data, userMachine: undefined });
  const rootRef = useRef<HTMLDivElement>(null);
  const measureRef = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(fields.length);
  const fieldCount = fields.length;

  useLayoutEffect(() => {
    const root = rootRef.current;
    const measure = measureRef.current;
    if (!root || !measure) return;
    function fit() {
      if (!root || !measure) return;
      const available = root.clientWidth;
      const name = measure.querySelector<HTMLElement>("[data-np-name]");
      const widths = [...measure.querySelectorAll<HTMLElement>("[data-np-field]")].map(
        (el) => el.offsetWidth,
      );
      // In the two-line host, only the 16px glyph and 8px gap share the
      // metadata row. A long host name truncates independently above it.
      const reserved = connected === undefined ? name?.offsetWidth ?? 0 : 24;
      // No layout (jsdom, a hidden strip): nothing to fold against — show all.
      const count =
        available <= 0 ? widths.length : visibleFieldCount(reserved, widths, available);
      setVisible(count);
    }
    fit();
    const observer = new ResizeObserver(fit);
    observer.observe(root);
    return () => observer.disconnect();
    // `data` identity changes every render; its content is what the clone lays out.
  }, [fieldCount, connected, peek, data.name, data.userMachine, data.os, data.kind, data.link, data.agents]);

  useLayoutEffect(() => {
    onLayout?.();
  });

  const shown = fields.slice(0, Math.min(visible, fieldCount));
  const name = (
    <span data-testid="shell-nameplate-name" className="rk-strip-np-name">
      {connected === undefined ? (
        <>
          {color && (
            <span
              aria-hidden="true"
              data-testid="shell-nameplate-swatch"
              className="mr-1.5 inline-block size-[9px] shrink-0 rounded-[2.5px] border border-white/35 align-middle"
              style={{ backgroundColor: color }}
            />
          )}
          {(peek ? "→ " : "") + data.name}
        </>
      ) : (
        <HostDetails
          connected={connected}
          name={activeName ?? data.name}
          peekName={peek ? data.name : undefined}
          machine={data.userMachine}
          color={color}
          showQuickHostSwitcher={showQuickHostSwitcher}
        />
      )}
    </span>
  );
  const metadata = shown.map((field) => (
    <span key={field.key} data-np-shown={field.key} className="rk-strip-np-field">
      <FieldContent field={field} />
    </span>
  ));
  return (
    <div
      ref={rootRef}
      data-testid="shell-nameplate"
      data-peek={peek ? "true" : "false"}
      className={`rk-strip-nameplate rk-shell-drag relative${connected !== undefined ? " rk-terminal-host" : ""}`}
    >
      {name}
      {connected !== undefined ? <span className="flex">{metadata}</span> : metadata}
      {/* Hidden clone at natural widths — the fold measurement source. Absolutely
          positioned so it never takes part in layout. */}
      <div
        ref={measureRef}
        aria-hidden="true"
        className="pointer-events-none invisible absolute left-0 top-0 flex whitespace-nowrap"
      >
        <span data-np-name className="rk-strip-np-name">
          {peek ? "→ " : ""}
          {data.name}
        </span>
        {fields.map((field) => (
          <span key={field.key} data-np-field className="rk-strip-np-field">
            <FieldContent field={field} />
          </span>
        ))}
      </div>
    </div>
  );
}
