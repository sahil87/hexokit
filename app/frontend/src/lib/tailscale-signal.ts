/** Embedded Tailscale (tsnet) lifecycle states, matching `tailnet.State`. */
export const TAILSCALE_STATES = [
  "off",
  "starting",
  "needs_login",
  "needs_approval",
  "tailnet_lock",
  "waiting_cert",
  "ready",
  "error",
] as const;
export type TailscaleState = (typeof TAILSCALE_STATES)[number];

/** Host-global `event: tailscale` / `/api/tailscale/*` wire snapshot mirroring `tailnet.Status`. */
export type TailscaleSignal = {
  state: TailscaleState;
  enabled: boolean;
  desiredHostname: string;
  assignedHostname: string;
  hostnameSuffixed: boolean;
  fqdn: string;
  url: string;
  authUrl: string;
  lockCommand: string;
  account: string;
  tailnet: string;
  allowTailnetMembers: boolean;
  tagged: boolean;
  hostTailscaleServeUrl: string;
  canonicalUrl: string;
  error: string;
  hint: string;
  docsUrl: string;
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function asString(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function isTailscaleState(value: unknown): value is TailscaleState {
  return typeof value === "string" && (TAILSCALE_STATES as readonly string[]).includes(value);
}

/**
 * Field-by-field narrowing of `event: tailscale` / `/api/tailscale/*` payloads.
 * An unrecognized state narrows safely to `state: "off"` with empty/false defaults.
 */
export function narrowTailscaleSignal(data: unknown): TailscaleSignal {
  const d: Record<string, unknown> = isRecord(data) ? data : {};
  if (!isTailscaleState(d.state)) {
    return {
      state: "off",
      enabled: false,
      desiredHostname: "",
      assignedHostname: "",
      hostnameSuffixed: false,
      fqdn: "",
      url: "",
      authUrl: "",
      lockCommand: "",
      account: "",
      tailnet: "",
      allowTailnetMembers: false,
      tagged: false,
      hostTailscaleServeUrl: "",
      canonicalUrl: "",
      error: "",
      hint: "",
      docsUrl: "",
    };
  }
  return {
    state: d.state,
    enabled: d.enabled === true,
    desiredHostname: asString(d.desiredHostname),
    assignedHostname: asString(d.assignedHostname),
    hostnameSuffixed: d.hostnameSuffixed === true,
    fqdn: asString(d.fqdn),
    url: asString(d.url),
    authUrl: asString(d.authUrl),
    lockCommand: asString(d.lockCommand),
    account: asString(d.account),
    tailnet: asString(d.tailnet),
    allowTailnetMembers: d.allowTailnetMembers === true,
    tagged: d.tagged === true,
    hostTailscaleServeUrl: asString(d.hostTailscaleServeUrl),
    canonicalUrl: asString(d.canonicalUrl),
    error: asString(d.error),
    hint: asString(d.hint),
    docsUrl: asString(d.docsUrl),
  };
}
