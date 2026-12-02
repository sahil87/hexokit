import type { DaemonStatus } from "./local-daemon";
import { hostCycleMenuItems } from "./host-cycle";

export type RecoverKind = "local" | "remote" | "url";
export type RecoverVariant = "stopped" | "stale-port" | "wedged" | "not-installed" | "ssh" | "url";

export interface RecoverHost {
  name: string;
  url: string;
  remote?: string;
  devSentinel?: boolean;
}

export interface RecoverFacts {
  variant: RecoverVariant;
  kind: RecoverKind;
  machineName: string;
  localOrigin: string | null;
  daemonRunning: boolean;
}

export interface RecoverCopy {
  headline: string;
  detail: string;
  primary: string;
  secondary: string | null;
  installCommand: string | null;
  checking: boolean;
  /** The primary button's in-flight label; null when the primary has no busy state. */
  busy: string | null;
}

/**
 * WHATWG URL canonicalizes every IPv4 spelling (`127.1`, `0x7f.1`) to dotted
 * quad, so the 127/8 check matches the canonical form only — a DNS name that
 * merely starts with `127.` (`127.example.com`) is not loopback.
 */
const IPV4_LOOPBACK = /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/;

export function isLoopbackOrigin(origin: string): boolean {
  try {
    const hostname = new URL(origin).hostname;
    return hostname === "localhost" || IPV4_LOOPBACK.test(hostname) || hostname === "[::1]";
  } catch {
    return false;
  }
}

export function recoverFacts(
  host: RecoverHost,
  platform: string,
  localOrigin: string | null,
  status: DaemonStatus | null,
): RecoverFacts {
  const machineName = platform === "darwin" ? "this Mac" : "this machine";
  if (host.remote !== undefined && host.remote !== "") {
    return { variant: "ssh", kind: "remote", machineName, localOrigin, daemonRunning: false };
  }
  if (host.devSentinel === true || platform === "win32" || !isLoopbackOrigin(host.url)) {
    return { variant: "url", kind: "url", machineName, localOrigin, daemonRunning: false };
  }
  const daemonRunning = status?.installed === true && status.state === "running";
  if (status !== null && !status.installed) {
    return { variant: "not-installed", kind: "local", machineName, localOrigin, daemonRunning };
  }
  if (localOrigin !== null && host.url !== localOrigin) {
    return { variant: "stale-port", kind: "local", machineName, localOrigin, daemonRunning };
  }
  if (status?.installed === true && status.state === "wedged") {
    return { variant: "wedged", kind: "local", machineName, localOrigin, daemonRunning };
  }
  return { variant: "stopped", kind: "local", machineName, localOrigin, daemonRunning };
}

export function shortOrigin(origin: string): string {
  try {
    const url = new URL(origin);
    return url.host + (url.pathname === "/" ? "" : url.pathname);
  } catch {
    return origin;
  }
}

export function canAutostartAtBoot(platform: string): boolean {
  return platform === "linux";
}

export function recoverCycleHint(platform: string): string {
  const items = hostCycleMenuItems(platform === "darwin", 2);
  const display = (accelerator: string): string =>
    platform === "darwin"
      ? accelerator.replace("Alt+Cmd+Left", "⌥⌘←").replace("Alt+Cmd+Right", "⌥⌘→")
      : accelerator;
  return `${items.map((item) => display(item.accelerator)).join(" ")} also switch hosts`;
}

export function recoverCopy(host: RecoverHost, facts: RecoverFacts): RecoverCopy {
  const saved = shortOrigin(host.url);
  const configured = facts.localOrigin === null ? null : shortOrigin(facts.localOrigin);
  switch (facts.variant) {
    case "stopped":
      return {
        headline: `The HexoKit daemon isn't running on ${facts.machineName}`,
        detail: `${host.name} · ${saved}`,
        primary: "Start the daemon",
        secondary: null,
        installCommand: null,
        checking: false,
        busy: "Starting the daemon…",
      };
    case "stale-port": {
      const port = configured?.match(/:(\d+)$/)?.[1];
      const portLabel = port === undefined ? configured : `:${port}`;
      return {
        headline: `Nothing answers at ${saved}`,
        detail: `The HexoKit daemon on ${facts.machineName} is set up for ${configured} and is ${facts.daemonRunning ? "running" : "stopped"}. This host still points at the old address.`,
        primary: facts.daemonRunning ? `Use ${portLabel}` : `Start the daemon on ${portLabel} and use it`,
        secondary: `Keep ${saved.match(/:(\d+)$/)?.[0] ?? saved} and retry`,
        installCommand: null,
        checking: false,
        busy: facts.daemonRunning ? "Connecting…" : "Starting the daemon…",
      };
    }
    case "wedged":
      return {
        headline: `The HexoKit daemon on ${facts.machineName} isn't responding`,
        detail: "The daemon is running but doesn't answer. Restarting it keeps your tmux sessions.",
        primary: "Restart the daemon",
        secondary: null,
        installCommand: null,
        checking: false,
        busy: "Restarting the daemon…",
      };
    case "not-installed":
      return {
        headline: `The HexoKit daemon isn't installed on ${facts.machineName}`,
        detail: "Install it in a terminal. This page picks it up on its own.",
        primary: "Copy command",
        secondary: null,
        installCommand: "curl -fsSL https://hexokit.com/install | sh",
        checking: true,
        busy: null,
      };
    case "ssh":
      return {
        headline: `Can't reach ${host.name} over SSH`,
        detail: "The SSH tunnel is down.",
        primary: "Reconnect",
        secondary: null,
        installCommand: null,
        checking: false,
        busy: "Reconnecting…",
      };
    case "url":
      return {
        headline: `Can't reach ${host.name}`,
        detail: "Nothing answers at this address.",
        primary: "Retry now",
        secondary: null,
        installCommand: null,
        checking: true,
        busy: "Retrying…",
      };
  }
}
