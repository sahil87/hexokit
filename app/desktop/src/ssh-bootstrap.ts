/**
 * SSH-bootstrap pure logic — parsing of the `rk hosts bootstrap --json` CLI
 * envelope and incremental stderr line splitting for streamed progress.
 *
 * Deliberately electron-free: everything here is a pure function over strings,
 * covered by `ssh-bootstrap.test.ts` under `node --test`.
 */
import { normalizeStrictOrigin } from "./hosts-yaml";

export type BootstrapTransport = "tailnet" | "https" | "http";

export interface HostsBootstrapResult {
  name: string;
  url: string;
  canonicalUrl?: string;
  transport: BootstrapTransport;
  warning?: string;
}

function classifyBootstrapTransport(origin: string): BootstrapTransport {
  try {
    const u = new URL(origin);
    if (u.hostname.toLowerCase().endsWith(".ts.net")) return "tailnet";
    if (u.protocol === "https:") return "https";
  } catch {
    // Fall back to http when unparseable (normalizeStrictOrigin already ran).
  }
  return "http";
}

function isBootstrapTransport(value: unknown): value is BootstrapTransport {
  return value === "tailnet" || value === "https" || value === "http";
}

/**
 * Parse `rk hosts bootstrap <target> --json` stdout into `{ name, url,
 * canonicalUrl, transport, warning }`. Returns `null` on empty, malformed, or
 * `ok: false` envelopes, or when `result.url` is missing/invalid.
 */
export function parseHostsBootstrapJson(stdout: string): HostsBootstrapResult | null {
  const trimmed = stdout.trim();
  if (trimmed === "") return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    return null;
  }
  if (typeof parsed !== "object" || parsed === null) return null;
  if (!("ok" in parsed) || parsed.ok !== true) return null;
  if (!("result" in parsed) || typeof parsed.result !== "object" || parsed.result === null) {
    return null;
  }
  const r = parsed.result as Record<string, unknown>;
  if (typeof r.name !== "string" || r.name.trim() === "") return null;
  if (typeof r.url !== "string") return null;
  const normUrl = normalizeStrictOrigin(r.url);
  if (!normUrl.ok) return null;

  let canonicalUrl: string | undefined;
  if (typeof r.canonicalUrl === "string" && r.canonicalUrl.trim() !== "") {
    const normCanon = normalizeStrictOrigin(r.canonicalUrl);
    if (normCanon.ok) canonicalUrl = normCanon.origin;
  }

  const transport = isBootstrapTransport(r.transport)
    ? r.transport
    : classifyBootstrapTransport(normUrl.origin);

  const warning =
    typeof r.warning === "string" && r.warning.trim() !== "" ? r.warning.trim() : undefined;

  return {
    name: r.name.trim(),
    url: normUrl.origin,
    ...(canonicalUrl !== undefined ? { canonicalUrl } : {}),
    transport,
    ...(warning !== undefined ? { warning } : {}),
  };
}

/**
 * Extract an actionable error message from an `ok: false` JSON envelope emitted
 * by `rk hosts bootstrap --json`, or `null` when stdout is not a failure envelope.
 */
export function parseHostsBootstrapError(stdout: string): string | null {
  const trimmed = stdout.trim();
  if (trimmed === "") return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    return null;
  }
  if (typeof parsed !== "object" || parsed === null) return null;
  if (!("ok" in parsed) || parsed.ok !== false) return null;
  if (!("error" in parsed) || typeof parsed.error !== "object" || parsed.error === null) {
    return null;
  }
  const err = parsed.error as Record<string, unknown>;
  if (typeof err.message !== "string" || err.message.trim() === "") return null;
  return err.message.trim();
}

/**
 * Incremental line splitter for streamed stderr progress from `rk hosts
 * bootstrap`. `push()` returns completed, trimmed, non-empty lines; `flush()`
 * drains any trailing unterminated line at stream end.
 */
export function createLineSplitter(): {
  push: (chunk: string) => string[];
  flush: () => string[];
} {
  let buffer = "";
  const emit = (raw: string[]): string[] =>
    raw.map((l) => l.trim()).filter((l) => l !== "");
  return {
    push(chunk: string): string[] {
      buffer += chunk;
      const parts = buffer.split(/\r?\n/);
      buffer = parts.pop() ?? "";
      return emit(parts);
    },
    flush(): string[] {
      const rest = buffer;
      buffer = "";
      return emit([rest]);
    },
  };
}
