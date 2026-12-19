/**
 * Pure validation and bounded polling helpers for Desktop Shell host-identity
 * reporting (`host-identity:set`) and Tailnet node rename handoff
 * (`tailscale:expect-rename`). Electron-free so `node --test` covers every
 * validation and timeout/abort path directly.
 */
import { type HostEntry, canAutoSwitchHostUrl, isTsnetOrigin } from "./hosts";
import { normalizeStrictOrigin } from "./hosts-yaml";

export const TAILSCALE_RENAME_POLL_MS = 1500;
export const TAILSCALE_RENAME_TIMEOUT_MS = 30_000;
export const HOST_DISPLAY_NAME_MAX_LENGTH = 128;

export interface HostIdentityPayload {
  displayName: string;
  hasInstanceName: boolean;
}

export interface ExpectRenameProbeResult {
  ok: boolean;
  canonicalUrl?: string;
}

export type ExpectRenamePollOutcome =
  | { ok: true; canonicalUrl?: string }
  | { ok: false; reason: "aborted" | "timeout" };

/**
 * Validate `tailscale:expect-rename` input: must be a strict `https://*.ts.net`
 * bare origin. Rejects non-strings, `http:`, loopback, non-ts.net hosts,
 * paths/queries/fragments, and credentials.
 */
export function parseExpectRenameOrigin(value: unknown): string | null {
  if (typeof value !== "string") return null;
  const trimmed = value.trim();
  if (trimmed === "") return null;
  const norm = normalizeStrictOrigin(trimmed);
  if (!norm.ok) return null;
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol !== "https:") return null;
    if (parsed.pathname !== "/" || parsed.search !== "" || parsed.hash !== "") {
      return null;
    }
  } catch {
    return null;
  }
  if (!isTsnetOrigin(norm.origin)) return null;
  return norm.origin;
}

export function shouldStartTailscaleRenameHandoff(
  host: HostEntry | undefined,
  expectedOrigin: string,
): boolean {
  return host !== undefined && canAutoSwitchHostUrl(host, expectedOrigin);
}

/**
 * Validate `host-identity:set` payload: requires a non-empty trimmed
 * `displayName` up to 128 chars with no ASCII control characters, and optional
 * boolean `hasInstanceName` (defaults to `false`).
 */
export function parseHostIdentityPayload(value: unknown): HostIdentityPayload | null {
  if (typeof value !== "object" || value === null) return null;
  if (!("displayName" in value) || typeof value.displayName !== "string") return null;
  const displayName = value.displayName.trim();
  if (displayName.length === 0 || displayName.length > HOST_DISPLAY_NAME_MAX_LENGTH) {
    return null;
  }
  if (/[\x00-\x1f\x7f]/.test(displayName)) return null;

  let hasInstanceName = false;
  if ("hasInstanceName" in value && value.hasInstanceName !== undefined) {
    if (typeof value.hasInstanceName !== "boolean") return null;
    hasInstanceName = value.hasInstanceName;
  }
  return { displayName, hasInstanceName };
}

function defaultAbortableSleep(ms: number, signal: AbortSignal): Promise<void> {
  if (signal.aborted) return Promise.resolve();
  return new Promise((resolve) => {
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = (): void => {
      clearTimeout(timer);
      resolve();
    };
    signal.addEventListener("abort", onAbort, { once: true });
  });
}

/**
 * Poll `probe()` every `intervalMs` up to `timeoutMs` until it returns `ok: true`
 * or `signal` aborts.
 */
export async function runTailscaleRenamePoll(opts: {
  probe: () => Promise<ExpectRenameProbeResult>;
  signal: AbortSignal;
  intervalMs?: number;
  timeoutMs?: number;
  sleep?: (ms: number, signal: AbortSignal) => Promise<void>;
  now?: () => number;
}): Promise<ExpectRenamePollOutcome> {
  const intervalMs = opts.intervalMs ?? TAILSCALE_RENAME_POLL_MS;
  const timeoutMs = opts.timeoutMs ?? TAILSCALE_RENAME_TIMEOUT_MS;
  const sleep = opts.sleep ?? defaultAbortableSleep;
  const now = opts.now ?? Date.now;
  const deadline = now() + timeoutMs;

  while (!opts.signal.aborted) {
    const res = await opts.probe();
    if (opts.signal.aborted) {
      return { ok: false, reason: "aborted" };
    }
    if (res.ok) {
      return {
        ok: true,
        ...(res.canonicalUrl !== undefined ? { canonicalUrl: res.canonicalUrl } : {}),
      };
    }
    const remaining = deadline - now();
    if (remaining <= 0) {
      return { ok: false, reason: "timeout" };
    }
    await sleep(Math.min(intervalMs, remaining), opts.signal);
  }
  return { ok: false, reason: "aborted" };
}
