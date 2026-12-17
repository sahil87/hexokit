import { useCallback, useEffect, useLayoutEffect, useRef } from "react";
import type { Ref } from "react";
import { useInstanceName } from "@/contexts/instance-name-context";
import { shortHostLabel } from "@/lib/host-label";
import { useInstanceAccent } from "@/contexts/instance-accent-context";
import { useTheme } from "@/contexts/theme-context";
import { deriveUIColors } from "@/themes";
import { onShellAttached } from "@/lib/shell";
import {
  hostReach,
  isSelfHost,
  lightAx,
  lightDx,
  previewNameplate,
  SHELL_STRIP_HEIGHT_PX,
  SHELL_STRIP_MARKER_CLASS,
  stripInsets,
  stripLabelColor,
} from "@/lib/shell-strip";
import type { CssVarStyle, NameplateData } from "@/lib/shell-strip";
import { useStripPrefs } from "@/hooks/use-strip-prefs";
import { Nameplate } from "./nameplate";
import { ShellHostsProvider, useOptionalShellHosts, useShellHosts } from "./shell-hosts-context";
import { useHostNameplate } from "./use-host-nameplate";

/**
 * Desktop-shell Row 1 titlebar strip (`32px`): persistent across every
 * non-popout, non-zen desktop route (`ShellTitlebarStrip` in Electron,
 * `BrowserHostStrip` in browser). OS window controls stay strictly as outer
 * corner insets (`stripInsets`), keeping left-to-right control order identical
 * across macOS, Linux/Windows, and Browser:
 *   Left (`leftRef`): `[SidebarToggle]` · `[‹ ›]`
 *   Nameplate: `[■] <name> ●` over `OS · Link · N agents`
 *   Center: flexible drag region
 *   Right (`toolRef`): `[+ Tab ▾]` / `[+ Workspace]` · route tools · `[⋮]`
 */

const HOST_ACCENT_HEX = /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/;

function restartOneShot(el: HTMLElement, className: string): void {
  el.classList.remove(className);
  void el.offsetWidth;
  el.classList.add(className);
}

type StripSlotProps = {
  leftRef?: Ref<HTMLDivElement>;
  toolRef?: Ref<HTMLDivElement>;
};

function LeftSlot({ leftRef }: { leftRef?: Ref<HTMLDivElement> }) {
  if (!leftRef) return null;
  return <div ref={leftRef} className="rk-shell-no-drag rk-strip-left-tools flex items-center gap-1.5 shrink-0 empty:hidden" />;
}

function ToolSlot({ toolRef }: { toolRef?: Ref<HTMLDivElement> }) {
  if (!toolRef) return null;
  return <div ref={toolRef} className="rk-shell-no-drag rk-terminal-tools" />;
}

export function BrowserHostStrip({
  connected,
  leftRef,
  toolRef,
}: StripSlotProps & { connected: boolean }) {
  const facts = useHostNameplate();
  const { displayName } = useInstanceName();
  const data: NameplateData = {
    name: displayName || shortHostLabel(window.location.hostname),
    userMachine: facts.machine,
    os: facts.os,
    agents: facts.agents,
    ...hostReach(window.location.origin),
  };
  return (
    <div
      data-testid="browser-host-strip"
      className="flex h-8 items-center gap-2 border-b border-border bg-bg-chrome px-3"
    >
      <LeftSlot leftRef={leftRef} />
      <Nameplate data={data} connected={connected} />
      <div className="flex-1 min-w-0" />
      <ToolSlot toolRef={toolRef} />
    </div>
  );
}

export interface ShellTitlebarStripProps extends StripSlotProps {
  title?: string;
  connected?: boolean;
  showQuickHostSwitcher?: boolean;
}

export function ShellTitlebarStrip(props: ShellTitlebarStripProps = {}) {
  const existing = useOptionalShellHosts();
  if (existing) return <ShellTitlebarStripInner {...props} />;
  return (
    <ShellHostsProvider>
      <ShellTitlebarStripInner {...props} />
    </ShellHostsProvider>
  );
}

function ShellTitlebarStripInner({
  title,
  connected,
  leftRef,
  toolRef,
  showQuickHostSwitcher = false,
}: ShellTitlebarStripProps) {
  const { stripeHex, titlebarHex } = useInstanceAccent();
  const { theme } = useTheme();
  const prefs = useStripPrefs();
  const selfFacts = useHostNameplate();
  const {
    servers,
    interactive,
    platform,
    self,
    hostLabel,
    hoverId,
    holdHints,
    dragging,
  } = useShellHosts();

  const rootRef = useRef<HTMLDivElement>(null);
  const layerRef = useRef<HTMLDivElement>(null);
  const sweepRef = useRef<HTMLDivElement>(null);
  const flashRef = useRef<HTMLDivElement>(null);

  // Mark <html> so the shell's injected fallback strip disables itself.
  useLayoutEffect(() => {
    document.documentElement.classList.add(SHELL_STRIP_MARKER_CLASS);
    return () => document.documentElement.classList.remove(SHELL_STRIP_MARKER_CLASS);
  }, []);

  const setLight = useCallback((ax: number, dx: number) => {
    const root = rootRef.current;
    if (!root) return;
    root.style.setProperty("--rk-ax", `${ax}px`);
    root.style.setProperty("--rk-dx", `${dx}px`);
  }, []);

  const measureLight = useCallback(() => {
    const root = rootRef.current;
    if (!root || hoverId !== null || dragging) return;
    const anchor =
      root.querySelector<HTMLElement>('[data-testid="shell-nameplate-swatch"]') ??
      root.querySelector<HTMLElement>('[data-testid="shell-nameplate"]');
    if (!anchor) return;
    const rootLeft = root.getBoundingClientRect().left;
    const rect = anchor.getBoundingClientRect();
    const ax = lightAx(rect.left - rootLeft, rect.width > 0 ? rect.width : 18);
    const shown = root.querySelectorAll<HTMLElement>("[data-np-shown]");
    const lastEl =
      shown.length > 0
        ? shown[shown.length - 1]
        : root.querySelector<HTMLElement>('[data-testid="shell-nameplate-name"]');
    setLight(ax, lightDx(lastEl ? lastEl.getBoundingClientRect().right - rootLeft : null, ax));
  }, [hoverId, dragging, setLight]);

  const effect = interactive ? prefs.effect : "flat";
  const lit = stripeHex !== null;

  useLayoutEffect(() => {
    const root = rootRef.current;
    if (!root || stripeHex === null) return;
    root.style.setProperty("--rk-acc", stripeHex);
    measureLight();
  });

  useEffect(() => {
    const root = rootRef.current;
    if (!root) return;
    const observer = new ResizeObserver(measureLight);
    observer.observe(root);
    return () => observer.disconnect();
  }, [measureLight]);

  const appliedMotion = prefs.appliedMotion;
  const appliedGlint = prefs.appliedGlint;

  useEffect(() => {
    const layer = layerRef.current;
    if (layer) {
      if (appliedMotion !== "fade") layer.classList.remove("rk-strip-fade-go");
      if (appliedMotion !== "wipe") layer.classList.remove("rk-strip-wipe-go");
    }
    const flash = flashRef.current;
    if (flash && appliedMotion !== "flash") flash.classList.remove("rk-strip-flash-go");
    const sweep = sweepRef.current;
    if (sweep && !appliedGlint) sweep.classList.remove("rk-strip-sweep-go");
  }, [appliedMotion, appliedGlint]);

  useEffect(() => {
    if (appliedMotion === "cut" && !appliedGlint) return;
    return onShellAttached((previousId) => {
      const root = rootRef.current;
      if (!root) return;
      let previous: HTMLElement | null = null;
      for (const el of document.querySelectorAll<HTMLElement>("[data-host-id]")) {
        if (el.dataset.hostId === previousId) {
          previous = el;
          break;
        }
      }
      const rootLeft = root.getBoundingClientRect().left;
      const rect = previous?.getBoundingClientRect();
      const fromAx = previous && rect ? lightAx(rect.left - rootLeft, rect.width) : null;
      if (appliedMotion === "slide" && fromAx !== null) {
        root.classList.add("rk-strip-notrans");
        root.style.setProperty("--rk-ax", `${fromAx}px`);
        const previousColor = servers?.find((s) => s.id === previousId)?.accentColor;
        if (previousColor !== undefined) root.style.setProperty("--rk-acc", previousColor);
        void root.offsetWidth;
        root.classList.remove("rk-strip-notrans");
      }
      if (stripeHex !== null) root.style.setProperty("--rk-acc", stripeHex);
      measureLight();
      const sweep = sweepRef.current;
      if (appliedGlint && fromAx !== null && sweep) {
        sweep.style.setProperty("--rk-from", `${fromAx}px`);
        restartOneShot(sweep, "rk-strip-sweep-go");
      }
      const layer = layerRef.current;
      if (layer) {
        layer.classList.remove("rk-strip-fade-go", "rk-strip-wipe-go");
        if (appliedMotion === "fade") restartOneShot(layer, "rk-strip-fade-go");
        if (appliedMotion === "wipe") restartOneShot(layer, "rk-strip-wipe-go");
      }
      const flash = flashRef.current;
      if (appliedMotion === "flash" && flash) restartOneShot(flash, "rk-strip-flash-go");
    });
  }, [appliedMotion, appliedGlint, measureLight, servers, stripeHex]);

  const chrome = deriveUIColors(theme.palette, theme.category).bgChrome;
  const insets = stripInsets(platform);
  const reach = hostReach(self?.url ?? window.location.origin);
  const activeData: NameplateData = {
    name: self?.name ?? hostLabel,
    userMachine: selfFacts.machine,
    os: selfFacts.os,
    kind: reach.kind,
    link: reach.link,
    agents: selfFacts.agents,
  };

  const selfAccent = self?.accentColor && HOST_ACCENT_HEX.test(self.accentColor) ? self.accentColor : null;
  const swatchColor = stripeHex ?? selfAccent;

  if (title !== undefined || !interactive || !servers) {
    const bg = titlebarHex ?? chrome;
    return (
      <div
        ref={rootRef}
        data-testid="shell-titlebar-strip"
        className="rk-shell-drag shrink-0 flex items-center gap-2 select-none"
        style={{
          height: `${SHELL_STRIP_HEIGHT_PX}px`,
          backgroundColor: bg,
          color: stripLabelColor(bg),
          paddingLeft: insets.left,
          paddingRight: insets.right,
          ...(title !== undefined ? { justifyContent: "center" } : {}),
        }}
      >
        {title === undefined && connected !== undefined ? (
          <>
            <LeftSlot leftRef={leftRef} />
            <Nameplate data={activeData} connected={connected} color={swatchColor} />
            <div className="rk-shell-drag flex-1 min-w-[12px] h-full" />
            <ToolSlot toolRef={toolRef} />
          </>
        ) : (
          <span
            data-testid={title !== undefined ? "shell-titlebar-popout-title" : "shell-titlebar-host-name"}
            className="min-w-0 truncate text-xs"
          >
            {title ?? hostLabel}
          </span>
        )}
      </div>
    );
  }

  const hovered = hoverId !== null ? servers.find((s) => s.id === hoverId) : undefined;
  const preview = hovered !== undefined && !isSelfHost(hovered);
  const hoveredAccent = hovered?.accentColor && HOST_ACCENT_HEX.test(hovered.accentColor) ? hovered.accentColor : null;
  const displayColor = preview ? hoveredAccent : swatchColor;
  const style: CssVarStyle = {
    height: `${SHELL_STRIP_HEIGHT_PX}px`,
    backgroundColor: chrome,
    color: stripLabelColor(chrome),
    paddingLeft: insets.left,
    paddingRight: insets.right,
    "--rk-strip-bg": chrome,
  };

  return (
    <div
      ref={rootRef}
      data-testid="shell-titlebar-strip"
      data-hints={holdHints ? "on" : "off"}
      data-hold={holdHints ? "true" : "false"}
      data-dragging={dragging ? "true" : "false"}
      className={[
        "rk-strip rk-shell-drag shrink-0 select-none",
        lit ? `rk-strip-fx-${effect}` : "",
        `rk-strip-motion-${appliedMotion}`,
      ]
        .filter(Boolean)
        .join(" ")}
      style={style}
    >
      <div
        ref={layerRef}
        aria-hidden="true"
        className="rk-strip-layer"
        onAnimationEnd={(e) => e.currentTarget.classList.remove("rk-strip-fade-go", "rk-strip-wipe-go")}
      />
      <div
        ref={sweepRef}
        aria-hidden="true"
        className="rk-strip-sweep"
        onAnimationEnd={(e) => e.currentTarget.classList.remove("rk-strip-sweep-go")}
      />
      <div
        ref={flashRef}
        aria-hidden="true"
        className="rk-strip-flash"
        onAnimationEnd={(e) => e.currentTarget.classList.remove("rk-strip-flash-go")}
      />
      <div className="rk-strip-row">
        <LeftSlot leftRef={leftRef} />
        <Nameplate
          data={preview && hovered ? previewNameplate(hovered) : activeData}
          activeName={activeData.name}
          peek={preview}
          color={displayColor}
          showQuickHostSwitcher={showQuickHostSwitcher}
          connected={connected}
          onLayout={measureLight}
        />
        <div className="rk-shell-drag flex-1 min-w-[12px] h-full" />
        <ToolSlot toolRef={toolRef} />
      </div>
    </div>
  );
}
