const IPV4_LITERAL = /^\d+(?:\.\d+){3}$/;

/**
 * Derive a short default display label from a raw OS/DNS hostname by taking
 * the substring before the first dot (e.g.
 * `"dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"` → `"dev-ws-sahil-04"`,
 * `"MacBook-Pro.local"` → `"MacBook-Pro"`).
 *
 * Leaves IPv4 literals (`10.0.0.1`) and leading-dot strings (`.local`) intact
 * so they never truncate to a first octet or empty string. Only apply when
 * falling back to `hostname` — explicit user-set `instanceName` values stay
 * verbatim.
 */
export function shortHostLabel(hostname: string): string {
  const trimmed = hostname.trim();
  if (trimmed === "" || IPV4_LITERAL.test(trimmed)) return trimmed;
  const dot = trimmed.indexOf(".");
  return dot > 0 ? trimmed.slice(0, dot) : trimmed;
}
