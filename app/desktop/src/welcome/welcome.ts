/**
 * Welcome-page renderer script. Compiled to dist/welcome/welcome.js and loaded
 * via a plain <script src> — deliberately NO import/export statements, so the
 * emitted JS stays a browser-runnable script (no require/exports references).
 *
 * Remote flow: validate → `welcome:test-host` ping (main process) →
 * `welcome:add-host` (persist + set active; the display name auto-derives
 * from the ping's returned hostname when the optional Name field is blank —
 * post-add corrections live in the SPA dropdown's Edit Host dialog).
 * `?mode=add` shows a cancel link back to the active host.
 *
 * Hosts rung ("Your Hosts" section): a one-shot `servers:list` fetch renders
 * registered hosts above the This Mac section, with the SPA strip dropdown's
 * row anatomy (accent bar, ✓ marker, name, dimmed origin, ⌥⌘n/Alt+n hint).
 * Click/Enter switches via `servers:switch`. The page is already a
 * privileged `servers:*` sender, so no new IPC is added; an absent `servers`
 * bridge group or a failed list answer leaves the section hidden (graceful
 * degradation). ⇧⌘H (⇧Ctrl+H on win/linux) is handled locally: it focuses
 * the list, or the URL field when no hosts are listed.
 *
 * Local flow ("This Mac" section, darwin/linux only — suppressed on win32):
 * polls `daemon:status` every 3s while the page is visible and renders the
 * five states — running (green dot, Connect + Stop), stopped (grey dot,
 * single "Start the daemon"), wedged (amber, Restart), starting/restarting…
 * (amber, buttons disabled), and not-installed (brew-install hint). Start,
 * Connect, and Restart each keep the main-side connect tail; Stop invokes
 * `daemon:stop` (main shows the tmux-sessions-survive confirm).
 *
 * The preload bridge is read via structural narrowing (no Window global
 * augmentation, no `as` casts) — the page degrades to an inline error when
 * opened outside the shell.
 */

const LOCAL_STATUS_POLL_MS = 3000;

interface WelcomeBridge {
  testHost(url: string): Promise<unknown>;
  addHost(name: string, url: string, canonicalUrl?: string): Promise<unknown>;
  cancel(): Promise<unknown>;
}

interface DaemonBridge {
  status(): Promise<unknown>;
  start(): Promise<unknown>;
  restart(): Promise<unknown>;
  stop(): Promise<unknown>;
}

interface RemoteBridge {
  connect(target: string): Promise<unknown>;
  onProgress(handler: (line: string) => void): void;
}

interface ServersBridge {
  list(): Promise<unknown>;
  switch(id: string): Promise<unknown>;
  onChanged?: (handler: () => void) => () => void;
}

interface RecoverBridge {
  state(): Promise<unknown>;
  hostHealth(): Promise<unknown>;
  retry(): Promise<unknown>;
  useLocal(autostart: boolean): Promise<unknown>;
  setUrl(url: string): Promise<unknown>;
  remove(): Promise<unknown>;
}

interface RecoverState {
  host: { name: string; origin: string; shortOrigin: string; remote: boolean; stored: boolean };
  variant: "stopped" | "stale-port" | "wedged" | "not-installed" | "ssh" | "url";
  copy: {
    headline: string;
    detail: string;
    primary: string;
    secondary: string | null;
    installCommand: string | null;
    checking: boolean;
    busy: string | null;
  };
  cycleHint: string;
  canAutostart: boolean;
}

interface WelcomeElements {
  form: HTMLFormElement;
  urlInput: HTMLInputElement;
  nameInput: HTMLInputElement;
  errorEl: HTMLElement;
  connectButton: HTMLButtonElement;
  cancelLink: HTMLAnchorElement;
  hostsSection: HTMLElement;
  hostsList: HTMLElement;
  localSection: HTMLElement;
  localHeading: HTMLElement;
  localStatusRow: HTMLElement;
  localDot: HTMLElement;
  localStatus: HTMLElement;
  localDetail: HTMLElement;
  localHint: HTMLElement;
  localConnect: HTMLButtonElement;
  localStop: HTMLButtonElement;
  localError: HTMLElement;
  sshSection: HTMLElement;
  sshTarget: HTMLInputElement;
  sshConnect: HTMLButtonElement;
  sshProgress: HTMLElement;
  sshError: HTMLElement;
  recover: RecoverElements | null;
}

interface RecoverElements {
  welcomeTitle: HTMLElement;
  tagline: HTMLElement;
  fix: HTMLElement;
  other: HTMLElement;
  otherHeading: HTMLElement;
  otherList: HTMLElement;
  addToggle: HTMLButtonElement;
  thisSection: HTMLElement;
  thisActions: HTMLElement;
  headline: HTMLElement;
  detail: HTMLElement;
  install: HTMLElement;
  primary: HTMLButtonElement;
  secondary: HTMLButtonElement;
  autostart: HTMLElement;
  autostartInput: HTMLInputElement;
  checking: HTMLElement;
  error: HTMLElement;
  cycle: HTMLElement;
  editToggle: HTMLButtonElement;
  editForm: HTMLFormElement;
  editUrl: HTMLInputElement;
  editSave: HTMLButtonElement;
  editCancel: HTMLButtonElement;
  removeToggle: HTMLButtonElement;
  confirmRemove: HTMLElement;
  removeQuestion: HTMLElement;
  removeConfirm: HTMLButtonElement;
  removeCancel: HTMLButtonElement;
}

interface PingOk {
  ok: true;
  origin: string;
  hostname: string;
  instanceName?: string;
  canonicalUrl?: string;
}

/** One row of the Your Hosts list (the servers:list projection, narrowed). */
interface HostRow {
  id: string;
  name: string;
  origin: string;
  active: boolean;
  current: boolean;
  accentColor: string | null;
  hint: string | null;
}

/** Focus handle for the Your Hosts list — the ⇧⌘H chord's target. */
interface HostListHandle {
  /** Focus the roving seat (first row); false when the list is empty. */
  focusFirst(): boolean;
}

/** Mirror of the main process's DaemonStatus (structurally re-narrowed here). */
type LocalDaemonStatus =
  | { installed: false }
  | { installed: true; state: "stopped" | "wedged"; version: string | null; origin: string }
  | {
      installed: true;
      state: "running";
      version: string | null;
      origin: string;
      hostname: string;
      sessions: number | null;
    };

/** Narrow `window.runkitShell.__welcome` to the bridge shape. */
function getWelcomeBridge(): WelcomeBridge | null {
  const shell: unknown = Reflect.get(window, "runkitShell");
  if (typeof shell !== "object" || shell === null || !("__welcome" in shell)) return null;
  const candidate = shell.__welcome;
  if (typeof candidate !== "object" || candidate === null) return null;
  if (!("testHost" in candidate) || !("addHost" in candidate) || !("cancel" in candidate)) {
    return null;
  }
  // Bind narrowed consts — const narrowing (unlike property narrowing) is
  // preserved inside the closures below.
  const { testHost, addHost, cancel } = candidate;
  if (
    typeof testHost !== "function" ||
    typeof addHost !== "function" ||
    typeof cancel !== "function"
  ) {
    return null;
  }
  return {
    testHost: (url: string): Promise<unknown> => Promise.resolve(testHost(url)),
    addHost: (name: string, url: string, canonicalUrl?: string): Promise<unknown> =>
      Promise.resolve(addHost(name, url, canonicalUrl)),
    cancel: (): Promise<unknown> => Promise.resolve(cancel()),
  };
}

/** Narrow `window.runkitShell.__daemon` to the daemon-bridge shape. */
function getDaemonBridge(): DaemonBridge | null {
  const shell: unknown = Reflect.get(window, "runkitShell");
  if (typeof shell !== "object" || shell === null || !("__daemon" in shell)) return null;
  const candidate = shell.__daemon;
  if (typeof candidate !== "object" || candidate === null) return null;
  if (!("status" in candidate) || !("start" in candidate) || !("restart" in candidate) || !("stop" in candidate)) return null;
  const { status, start, restart, stop } = candidate;
  if (typeof status !== "function" || typeof start !== "function" || typeof restart !== "function" || typeof stop !== "function") {
    return null;
  }
  return {
    status: (): Promise<unknown> => Promise.resolve(status()),
    start: (): Promise<unknown> => Promise.resolve(start()),
    restart: (): Promise<unknown> => Promise.resolve(restart()),
    stop: (): Promise<unknown> => Promise.resolve(stop()),
  };
}

/** Narrow `window.runkitShell.__remote` to the remote-bridge shape. */
function getRemoteBridge(): RemoteBridge | null {
  const shell: unknown = Reflect.get(window, "runkitShell");
  if (typeof shell !== "object" || shell === null || !("__remote" in shell)) return null;
  const candidate = shell.__remote;
  if (typeof candidate !== "object" || candidate === null) return null;
  if (!("connect" in candidate) || !("onProgress" in candidate)) return null;
  const { connect, onProgress } = candidate;
  if (typeof connect !== "function" || typeof onProgress !== "function") return null;
  return {
    connect: (target: string): Promise<unknown> => Promise.resolve(connect(target)),
    onProgress: (handler: (line: string) => void): void => {
      onProgress(handler);
    },
  };
}

/** Narrow `window.runkitShell.servers` to the list/switch shape the hosts
 *  rung consumes (the SPA's switcher group — an older preload without it
 *  narrows to null and the section stays hidden). */
function getServersBridge(): ServersBridge | null {
  const shell: unknown = Reflect.get(window, "runkitShell");
  if (typeof shell !== "object" || shell === null || !("servers" in shell)) return null;
  const candidate = shell.servers;
  if (typeof candidate !== "object" || candidate === null) return null;
  if (!("list" in candidate) || !("switch" in candidate)) return null;
  const { list, switch: switchHost } = candidate;
  if (typeof list !== "function" || typeof switchHost !== "function") return null;
  const onChangedCandidate =
    "onChanged" in candidate && typeof candidate.onChanged === "function"
      ? candidate.onChanged
      : null;
  return {
    list: (): Promise<unknown> => Promise.resolve(list()),
    switch: (id: string): Promise<unknown> => Promise.resolve(switchHost(id)),
    ...(onChangedCandidate !== null
      ? {
          onChanged: (handler: () => void): (() => void) => {
            const unsub: unknown = onChangedCandidate(handler);
            return typeof unsub === "function"
              ? () => {
                  Reflect.apply(unsub, undefined, []);
                }
              : () => {};
          },
        }
      : {}),
  };
}

function getRecoverBridge(): RecoverBridge | null {
  const shell: unknown = Reflect.get(window, "runkitShell");
  if (typeof shell !== "object" || shell === null || !("__recover" in shell)) return null;
  const candidate = shell.__recover;
  if (typeof candidate !== "object" || candidate === null) return null;
  if (
    !("state" in candidate) || !("hostHealth" in candidate) || !("retry" in candidate) ||
    !("useLocal" in candidate) || !("setUrl" in candidate) || !("remove" in candidate)
  ) return null;
  const { state, hostHealth, retry, useLocal, setUrl, remove } = candidate;
  if (
    typeof state !== "function" || typeof hostHealth !== "function" ||
    typeof retry !== "function" || typeof useLocal !== "function" ||
    typeof setUrl !== "function" || typeof remove !== "function"
  ) return null;
  return {
    state: (): Promise<unknown> => Promise.resolve(state()),
    hostHealth: (): Promise<unknown> => Promise.resolve(hostHealth()),
    retry: (): Promise<unknown> => Promise.resolve(retry()),
    useLocal: (autostart: boolean): Promise<unknown> => Promise.resolve(useLocal(autostart)),
    setUrl: (url: string): Promise<unknown> => Promise.resolve(setUrl(url)),
    remove: (): Promise<unknown> => Promise.resolve(remove()),
  };
}

/** Narrow `window.runkitShell.platform` (drives the local-section heading). */
function getShellPlatform(): string | null {
  const shell: unknown = Reflect.get(window, "runkitShell");
  if (typeof shell !== "object" || shell === null || !("platform" in shell)) return null;
  return typeof shell.platform === "string" ? shell.platform : null;
}

function getRecoverElements(): RecoverElements | null {
  const html = (id: string): HTMLElement | null => document.getElementById(id);
  const input = (id: string): HTMLInputElement | null => {
    const el = html(id);
    return el instanceof HTMLInputElement ? el : null;
  };
  const button = (id: string): HTMLButtonElement | null => {
    const el = html(id);
    return el instanceof HTMLButtonElement ? el : null;
  };
  const editForm = html("recover-edit-form");
  if (!(editForm instanceof HTMLFormElement)) return null;
  const elements = {
    welcomeTitle: html("welcome-title"),
    tagline: html("tagline"),
    fix: html("recover-fix"),
    other: html("recover-other"),
    otherHeading: html("recover-other-heading"),
    otherList: html("recover-hosts-list"),
    addToggle: button("recover-add-toggle"),
    thisSection: html("recover-this"),
    thisActions: html("recover-this-actions"),
    headline: html("recover-headline"),
    detail: html("recover-detail"),
    install: html("recover-install"),
    primary: button("recover-primary"),
    secondary: button("recover-secondary"),
    autostart: html("recover-autostart"),
    autostartInput: input("recover-autostart-input"),
    checking: html("recover-checking"),
    error: html("recover-error"),
    cycle: html("recover-cycle"),
    editToggle: button("recover-edit-toggle"),
    editUrl: input("recover-edit-url"),
    editSave: button("recover-edit-save"),
    editCancel: button("recover-edit-cancel"),
    removeToggle: button("recover-remove-toggle"),
    confirmRemove: html("recover-confirm-remove"),
    removeQuestion: html("recover-remove-question"),
    removeConfirm: button("recover-remove-confirm"),
    removeCancel: button("recover-remove-cancel"),
  };
  if (
    elements.welcomeTitle === null || elements.tagline === null || elements.fix === null ||
    elements.other === null || elements.otherHeading === null || elements.otherList === null ||
    elements.addToggle === null || elements.thisSection === null || elements.thisActions === null ||
    elements.headline === null || elements.detail === null || elements.install === null ||
    elements.primary === null || elements.secondary === null || elements.autostart === null ||
    elements.autostartInput === null || elements.checking === null || elements.error === null ||
    elements.cycle === null || elements.editToggle === null || elements.editUrl === null ||
    elements.editSave === null || elements.editCancel === null || elements.removeToggle === null ||
    elements.confirmRemove === null || elements.removeQuestion === null ||
    elements.removeConfirm === null || elements.removeCancel === null
  ) return null;
  return {
    welcomeTitle: elements.welcomeTitle,
    tagline: elements.tagline,
    fix: elements.fix,
    other: elements.other,
    otherHeading: elements.otherHeading,
    otherList: elements.otherList,
    addToggle: elements.addToggle,
    thisSection: elements.thisSection,
    thisActions: elements.thisActions,
    headline: elements.headline,
    detail: elements.detail,
    install: elements.install,
    primary: elements.primary,
    secondary: elements.secondary,
    autostart: elements.autostart,
    autostartInput: elements.autostartInput,
    checking: elements.checking,
    error: elements.error,
    cycle: elements.cycle,
    editToggle: elements.editToggle,
    editForm,
    editUrl: elements.editUrl,
    editSave: elements.editSave,
    editCancel: elements.editCancel,
    removeToggle: elements.removeToggle,
    confirmRemove: elements.confirmRemove,
    removeQuestion: elements.removeQuestion,
    removeConfirm: elements.removeConfirm,
    removeCancel: elements.removeCancel,
  };
}

function getWelcomeElements(): WelcomeElements | null {
  const form = document.getElementById("connect-form");
  const urlInput = document.getElementById("url");
  const nameInput = document.getElementById("name");
  const errorEl = document.getElementById("error");
  const connectButton = document.getElementById("connect");
  const cancelLink = document.getElementById("cancel");
  const hostsSection = document.getElementById("hosts");
  const hostsList = document.getElementById("hosts-list");
  const localSection = document.getElementById("local");
  const localHeading = document.getElementById("local-heading");
  const localStatusRow = document.getElementById("local-status-row");
  const localDot = document.getElementById("local-dot");
  const localStatus = document.getElementById("local-status");
  const localDetail = document.getElementById("local-detail");
  const localHint = document.getElementById("local-hint");
  const localConnect = document.getElementById("local-connect");
  const localStop = document.getElementById("local-stop");
  const localError = document.getElementById("local-error");
  const sshSection = document.getElementById("ssh");
  const sshTarget = document.getElementById("ssh-target");
  const sshConnect = document.getElementById("ssh-connect");
  const sshProgress = document.getElementById("ssh-progress");
  const sshError = document.getElementById("ssh-error");
  if (
    !(form instanceof HTMLFormElement) ||
    !(urlInput instanceof HTMLInputElement) ||
    !(nameInput instanceof HTMLInputElement) ||
    !(errorEl instanceof HTMLElement) ||
    !(connectButton instanceof HTMLButtonElement) ||
    !(cancelLink instanceof HTMLAnchorElement) ||
    !(hostsSection instanceof HTMLElement) ||
    !(hostsList instanceof HTMLElement) ||
    !(localSection instanceof HTMLElement) ||
    !(localHeading instanceof HTMLElement) ||
    !(localStatusRow instanceof HTMLElement) ||
    !(localDot instanceof HTMLElement) ||
    !(localStatus instanceof HTMLElement) ||
    !(localDetail instanceof HTMLElement) ||
    !(localHint instanceof HTMLElement) ||
    !(localConnect instanceof HTMLButtonElement) ||
    !(localStop instanceof HTMLButtonElement) ||
    !(localError instanceof HTMLElement) ||
    !(sshSection instanceof HTMLElement) ||
    !(sshTarget instanceof HTMLInputElement) ||
    !(sshConnect instanceof HTMLButtonElement) ||
    !(sshProgress instanceof HTMLElement) ||
    !(sshError instanceof HTMLElement)
  ) {
    return null;
  }
  return {
    form,
    urlInput,
    nameInput,
    errorEl,
    connectButton,
    cancelLink,
    hostsSection,
    hostsList,
    localSection,
    localHeading,
    localStatusRow,
    localDot,
    localStatus,
    localDetail,
    localHint,
    localConnect,
    localStop,
    localError,
    sshSection,
    sshTarget,
    sshConnect,
    sshProgress,
    sshError,
    recover: getRecoverElements(),
  };
}

function recoverStateOf(value: unknown): RecoverState | null {
  if (typeof value !== "object" || value === null || !("ok" in value) || value.ok !== true) return null;
  if (!("state" in value)) return null;
  const state = value.state;
  if (typeof state !== "object" || state === null) return null;
  if (!("host" in state) || !("copy" in state) || !("variant" in state)) return null;
  const { host, copy } = state;
  if (typeof host !== "object" || host === null || typeof copy !== "object" || copy === null) return null;
  if (
    !("name" in host) || typeof host.name !== "string" ||
    !("origin" in host) || typeof host.origin !== "string" ||
    !("shortOrigin" in host) || typeof host.shortOrigin !== "string" ||
    !("remote" in host) || typeof host.remote !== "boolean" ||
    !("stored" in host) || typeof host.stored !== "boolean" ||
    !("headline" in copy) || typeof copy.headline !== "string" ||
    !("detail" in copy) || typeof copy.detail !== "string" ||
    !("primary" in copy) || typeof copy.primary !== "string" ||
    !("secondary" in copy) || !(copy.secondary === null || typeof copy.secondary === "string") ||
    !("installCommand" in copy) || !(copy.installCommand === null || typeof copy.installCommand === "string") ||
    !("checking" in copy) || typeof copy.checking !== "boolean" ||
    !("busy" in copy) || !(copy.busy === null || typeof copy.busy === "string") ||
    !("cycleHint" in state) || typeof state.cycleHint !== "string" ||
    !("canAutostart" in state) || typeof state.canAutostart !== "boolean"
  ) return null;
  const variant = state.variant;
  if (
    variant !== "stopped" && variant !== "stale-port" && variant !== "wedged" &&
    variant !== "not-installed" && variant !== "ssh" && variant !== "url"
  ) return null;
  return {
    host: {
      name: host.name,
      origin: host.origin,
      shortOrigin: host.shortOrigin,
      remote: host.remote,
      stored: host.stored,
    },
    variant,
    copy: {
      headline: copy.headline,
      detail: copy.detail,
      primary: copy.primary,
      secondary: copy.secondary,
      installCommand: copy.installCommand,
      checking: copy.checking,
      busy: copy.busy,
    },
    cycleHint: state.cycleHint,
    canAutostart: state.canAutostart,
  };
}

function recoverHealthOf(value: unknown): Record<string, boolean> | null {
  if (typeof value !== "object" || value === null || !("ok" in value) || value.ok !== true) return null;
  if (!("health" in value) || typeof value.health !== "object" || value.health === null) return null;
  const health: Record<string, boolean> = {};
  for (const [id, answering] of Object.entries(value.health)) {
    if (typeof answering !== "boolean") return null;
    health[id] = answering;
  }
  return health;
}

/** Narrow an IPC result to the ping success shape. */
function isPingOk(value: unknown): value is PingOk {
  if (typeof value !== "object" || value === null) return false;
  if (!("ok" in value) || value.ok !== true) return false;
  if (!("origin" in value) || typeof value.origin !== "string") return false;
  return "hostname" in value && typeof value.hostname === "string";
}

/** Narrow an IPC result to `{ ok: true }`. */
function isAckOk(value: unknown): value is { ok: true } {
  return typeof value === "object" && value !== null && "ok" in value && value.ok === true;
}

type DaemonActionOutcome = "acted" | "declined" | "failed";

function daemonActionOutcome(value: unknown): DaemonActionOutcome {
  if (typeof value !== "object" || value === null || !("ok" in value) || value.ok !== true) {
    return "failed";
  }
  if (!("outcome" in value)) return "acted";
  return value.outcome === "declined" ? "declined" : "failed";
}

/** Extract the error string from a failed IPC result, with a generic fallback. */
function errorOf(value: unknown): string {
  if (typeof value === "object" && value !== null && "error" in value) {
    if (typeof value.error === "string") return value.error;
  }
  return "Something went wrong — check the URL and try again";
}

/** Narrow one daemon status object (the `status` field of a daemon:status ok-envelope). */
function narrowDaemonStatus(value: unknown): LocalDaemonStatus | null {
  if (typeof value !== "object" || value === null) return null;
  if (!("installed" in value) || typeof value.installed !== "boolean") return null;
  if (!value.installed) return { installed: false };
  if (!("state" in value) || typeof value.state !== "string") return null;
  if (!("origin" in value) || typeof value.origin !== "string") return null;
  const version =
    "version" in value && typeof value.version === "string" ? value.version : null;
  if (value.state === "stopped" || value.state === "wedged") {
    return { installed: true, state: value.state, version, origin: value.origin };
  }
  if (value.state !== "running") return null;
  const hostname =
    "hostname" in value && typeof value.hostname === "string" ? value.hostname : "";
  const sessions =
    "sessions" in value && typeof value.sessions === "number" ? value.sessions : null;
  return { installed: true, state: "running", version, origin: value.origin, hostname, sessions };
}

/** Narrow a `daemon:status` result envelope to a status, else null. */
function daemonStatusOf(value: unknown): LocalDaemonStatus | null {
  if (typeof value !== "object" || value === null) return null;
  if (!("ok" in value) || value.ok !== true || !("status" in value)) return null;
  return narrowDaemonStatus(value.status);
}

/** `http://127.0.0.1:6123` → `127.0.0.1:6123` (the mock's `{host}:{port}`). */
function hostPortOf(origin: string): string {
  try {
    return new URL(origin).host;
  } catch {
    return origin;
  }
}

/** Strict hex gate before style interpolation — the SPA row model's
 *  `HOST_ACCENT_HEX` (lib/shell-strip.ts), mirrored by value: this page is a
 *  global script and cannot import SPA modules. */
const HOST_ACCENT_HEX = /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/;

/** Accelerator-hint cap — mirrors the native Hosts menu's binding cap (hosts
 *  beyond the ninth get no binding, so they get no hint either). */
const MAX_SWITCHER_HINTS = 9;

/** Trailing accelerator hint for the host at `index` (list order — the
 *  native Hosts menu binds in the same order): `⌥⌘{n}` on darwin, `Alt+{n}`
 *  elsewhere; null past the cap. Mirrors the SPA's `hostAcceleratorHint`. */
function hostAcceleratorHint(platform: string, index: number): string | null {
  if (index >= MAX_SWITCHER_HINTS) return null;
  return platform === "darwin" ? `⌥⌘${index + 1}` : `Alt+${index + 1}`;
}

/** The entry's origin for display; a malformed url falls back to the raw
 *  string (the SPA's `hostOrigin`). */
function hostOriginOf(url: string): string {
  try {
    return new URL(url).origin;
  } catch {
    return url;
  }
}

/** Narrow one servers:list entry to a row, or null on a malformed projection. */
function hostRowOf(value: unknown, index: number, platform: string): HostRow | null {
  if (typeof value !== "object" || value === null) return null;
  if (!("id" in value) || typeof value.id !== "string") return null;
  if (!("name" in value) || typeof value.name !== "string") return null;
  if (!("url" in value) || typeof value.url !== "string") return null;
  if (!("active" in value) || typeof value.active !== "boolean") return null;
  const accent =
    "accentColor" in value && typeof value.accentColor === "string" ? value.accentColor : null;
  return {
    id: value.id,
    name: value.name,
    origin: hostOriginOf(value.url),
    active: "current" in value && value.current === true ? true : value.active,
    current: "current" in value && value.current === true,
    accentColor: accent !== null && HOST_ACCENT_HEX.test(accent) ? accent : null,
    hint: hostAcceleratorHint(platform, index),
  };
}

/** Narrow a servers:list envelope to rows, or null on failure/garbage. */
function hostRowsOf(value: unknown, platform: string): HostRow[] | null {
  if (typeof value !== "object" || value === null) return null;
  if (!("ok" in value) || value.ok !== true || !("servers" in value)) return null;
  if (!Array.isArray(value.servers)) return null;
  const rows: HostRow[] = [];
  for (const entry of value.servers) {
    const row = hostRowOf(entry, rows.length, platform);
    if (row === null) return null;
    rows.push(row);
  }
  return rows;
}

/** The host-menu chord — mirrors the SPA registry's `host-menu-open` binding
 *  (lib/keybindings.ts, shifted tier): `KeyH`, Shift + the platform primary
 *  modifier (meta on darwin, ctrl otherwise), no other modifiers. */
function isHostMenuChord(event: KeyboardEvent, platform: string): boolean {
  if (event.code !== "KeyH" || !event.shiftKey || event.altKey) return false;
  return platform === "darwin"
    ? event.metaKey && !event.ctrlKey
    : event.ctrlKey && !event.metaKey;
}

/**
 * The "Your Hosts" top rung — a one-shot `servers:list` fetch at wire-up (no
 * poll: the page is short-lived and list mutations from this page navigate
 * away — the SPA dropdown's open-time-snapshot precedent). Click/Enter on a
 * row invokes `servers:switch`; main's switchToHost attaches the view and
 * navigates this window away, so a resolved switch needs no cleanup here.
 * Empty list, absent bridge, or a failed/malformed answer leaves the section
 * hidden (graceful degradation, no error).
 */
function wireHostsSection(
  els: WelcomeElements,
  servers: ServersBridge | null,
  platform: string,
  options: {
    list?: HTMLElement;
    section?: HTMLElement;
    excludeCurrent?: boolean;
    reachability?: boolean;
    onCount?: (count: number) => void;
    onPopulated?: () => void;
  } = {},
): HostListHandle {
  const hostList = options.list ?? els.hostsList;
  const hostSection = options.section ?? els.hostsSection;
  const rows: HostRow[] = [];
  const buttons: HTMLButtonElement[] = [];
  let seat = 0;
  let lastSnapshotKey = "";

  const setSeat = (index: number): void => {
    seat = index;
    buttons.forEach((button, i) => {
      button.tabIndex = i === seat ? 0 : -1;
    });
  };

  const switchTo = (id: string): void => {
    if (servers === null) return;
    void servers.switch(id);
  };

  const buildRow = (row: HostRow): HTMLButtonElement => {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "host-row";
    button.tabIndex = -1;
    if (row.accentColor !== null) {
      // The accentColor passed the strict hex gate in the row model — safe
      // to interpolate into a style.
      const accent = document.createElement("span");
      accent.className = "host-accent";
      accent.setAttribute("aria-hidden", "true");
      accent.style.backgroundColor = row.accentColor;
      button.appendChild(accent);
    }
    const marker = document.createElement("span");
    marker.className = "host-marker";
    marker.setAttribute("aria-hidden", "true");
    marker.textContent = row.active ? "✓" : "";
    button.appendChild(marker);
    const name = document.createElement("span");
    name.className = "host-name";
    name.textContent = row.name;
    button.appendChild(name);
    const origin = document.createElement("span");
    origin.className = "host-origin";
    origin.textContent = row.origin;
    button.appendChild(origin);
    if (options.reachability === true) {
      const dot = document.createElement("span");
      dot.className = "reachability-dot";
      dot.dataset.hostId = row.id;
      dot.setAttribute("aria-label", "checking reachability");
      button.appendChild(dot);
    } else if (row.hint !== null) {
      const hint = document.createElement("span");
      hint.className = "host-hint";
      hint.textContent = row.hint;
      button.appendChild(hint);
    }
    button.addEventListener("click", () => {
      switchTo(row.id);
    });
    return button;
  };

  // Roving focus over the rows: ↓/↑ move the seat without wrapping, Enter
  // selects the focused row (native button activation → click), and
  // unmodified digits 1–9 select the Nth row. The listener lives on the list
  // container, so digits only fire while focus is inside the list — never
  // while typing in the form inputs.
  hostList.addEventListener("keydown", (event) => {
    if (buttons.length === 0) return;
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      const delta = event.key === "ArrowDown" ? 1 : -1;
      const next = Math.min(buttons.length - 1, Math.max(0, seat + delta));
      setSeat(next);
      buttons[next].focus();
      return;
    }
    if (
      /^Digit[1-9]$/.test(event.code) &&
      !event.shiftKey &&
      !event.ctrlKey &&
      !event.metaKey &&
      !event.altKey
    ) {
      const n = Number(event.code.slice("Digit".length));
      if (n <= rows.length) {
        event.preventDefault();
        switchTo(rows[n - 1].id);
      }
    }
  });

  const populate = async (): Promise<void> => {
    if (servers === null) return;
    let result: unknown = null;
    try {
      result = await servers.list();
    } catch {
      return; // a rejected invoke degrades to a hidden section
    }
    const listedRows = hostRowsOf(result, platform);
    const hostRows = listedRows?.filter((row) => options.excludeCurrent !== true || !row.current) ?? null;
    if (hostRows === null) return;
    const snapshotKey = JSON.stringify(
      hostRows.map((r) => [r.id, r.name, r.origin, r.active, r.accentColor, r.hint]),
    );
    if (snapshotKey === lastSnapshotKey) return;
    lastSnapshotKey = snapshotKey;
    options.onCount?.(hostRows.length);
    rows.length = 0;
    buttons.length = 0;
    for (const row of hostRows) {
      rows.push(row);
      buttons.push(buildRow(row));
    }
    setSeat(0);
    hostList.replaceChildren(...buttons);
    hostSection.hidden = options.section === undefined && hostRows.length === 0;
    options.onPopulated?.();
  };

  void populate();
  servers?.onChanged?.(() => {
    void populate();
  });

  return {
    focusFirst: () => {
      if (buttons.length === 0) return false;
      setSeat(0);
      buttons[0].focus();
      return true;
    },
  };
}

/**
 * The "This Mac" local-daemon section — detection-driven state machine.
 * Polls `daemon:status` every 3s while the page is visible (the interval
 * dies with the page); a start/stop flow in flight suspends repainting so
 * the transient starting… state is never clobbered by a poll.
 */
function wireLocalSection(els: WelcomeElements, daemon: DaemonBridge, heading: string): void {
  els.localHeading.textContent = heading;
  els.localSection.hidden = false;

  let lastStatus: LocalDaemonStatus | null = null;
  let busy = false; // a start/stop flow is in flight — polls must not repaint
  let inFlight = false; // a status request is in flight — no request pileup

  const showLocalError = (message: string): void => {
    els.localError.textContent = message;
    els.localError.hidden = false;
  };

  const render = (status: LocalDaemonStatus): void => {
    if (!status.installed) {
      // Not installed: the section collapses to the brew-install hint.
      els.localStatusRow.hidden = true;
      els.localDetail.hidden = true;
      els.localConnect.hidden = true;
      els.localStop.hidden = true;
      els.localHint.hidden = false;
      return;
    }
    els.localHint.hidden = true;
    els.localStatusRow.hidden = false;
    els.localDetail.hidden = false;
    els.localConnect.hidden = false;
    els.localConnect.disabled = false;
    const versionSuffix = status.version !== null ? ` · v${status.version}` : "";
    if (status.state === "running") {
      els.localDot.className = "dot running";
      els.localStatus.textContent = `running${versionSuffix}`;
      const sessionsSuffix =
        status.sessions !== null
          ? ` · ${status.sessions} session${status.sessions === 1 ? "" : "s"}`
          : "";
      els.localDetail.textContent = `${hostPortOf(status.origin)}${sessionsSuffix}`;
      els.localConnect.textContent = "Connect";
      els.localStop.hidden = false;
      els.localStop.disabled = false;
    } else if (status.state === "wedged") {
      els.localDot.className = "dot wedged";
      els.localStatus.textContent = `not responding${versionSuffix}`;
      els.localDetail.textContent = `The HexoKit daemon is running but isn't answering on ${status.origin}`;
      els.localConnect.textContent = "Restart the daemon";
      els.localStop.hidden = true;
    } else {
      els.localDot.className = "dot";
      els.localStatus.textContent = "stopped";
      const installedAs = status.version !== null ? `HexoKit v${status.version}` : "HexoKit";
      els.localDetail.textContent = `${installedAs} installed · runs \`xk daemon start\``;
      els.localConnect.textContent = "Start the daemon";
      els.localStop.hidden = true;
    }
  };

  const renderStarting = (origin: string | null, restarting: boolean): void => {
    els.localDot.className = "dot starting";
    els.localStatus.textContent = restarting ? "restarting…" : "starting…";
    els.localDetail.textContent =
      origin !== null
        ? `waiting for ${hostPortOf(origin)} to answer`
        : "waiting for the daemon to answer";
    els.localConnect.disabled = true;
    els.localStop.disabled = true;
  };

  const refresh = async (): Promise<void> => {
    if (busy || inFlight) return;
    inFlight = true;
    let result: unknown = null;
    try {
      result = await daemon.status();
    } catch {
      // A rejected invoke is transient — fall through to the null-status path.
    } finally {
      inFlight = false; // never leave the flag stuck (polling would stop for good)
    }
    if (busy) return; // a flow started while the request was out
    const status = daemonStatusOf(result);
    // A failed/malformed probe keeps the previous rendering (transient).
    if (status !== null) {
      lastStatus = status;
      render(status);
    }
  };

  // ONE get-in flow for both button states: main starts the daemon when
  // stopped (already-running errors count as started), waits for health,
  // then activates-or-adds the local entry and navigates this window away.
  const connectLocal = async (): Promise<void> => {
    if (busy) return;
    busy = true;
    els.localError.hidden = true;
    const wasRunning = lastStatus !== null && lastStatus.installed && lastStatus.state === "running";
    const restarting = lastStatus !== null && lastStatus.installed && lastStatus.state === "wedged";
    if (wasRunning) {
      els.localConnect.disabled = true;
      els.localConnect.textContent = "Connecting…";
      els.localStop.disabled = true;
    } else {
      renderStarting(lastStatus !== null && lastStatus.installed ? lastStatus.origin : null, restarting);
    }
    let result: unknown = null;
    try {
      result = restarting ? await daemon.restart() : await daemon.start();
    } catch {
      // A rejected invoke surfaces the generic error below — never stay stuck busy.
    }
    const outcome = daemonActionOutcome(result);
    if (outcome === "acted") return;
    busy = false;
    if (lastStatus !== null) render(lastStatus);
    if (outcome === "failed") showLocalError(errorOf(result));
    void refresh();
  };

  const stopLocal = async (): Promise<void> => {
    if (busy) return;
    busy = true;
    els.localError.hidden = true;
    els.localStop.disabled = true;
    let result: unknown = null;
    try {
      result = await daemon.stop(); // main confirms (tmux sessions survive)
    } catch {
      // A rejected invoke surfaces the generic error below — never stay stuck busy.
    }
    const outcome = daemonActionOutcome(result);
    busy = false;
    if (lastStatus !== null) render(lastStatus);
    if (outcome === "failed") showLocalError(errorOf(result));
    void refresh();
  };

  els.localConnect.addEventListener("click", () => {
    void connectLocal();
  });
  els.localStop.addEventListener("click", () => {
    void stopLocal();
  });

  void refresh();
  window.setInterval(() => {
    void refresh();
  }, LOCAL_STATUS_POLL_MS);
}

/**
 * The "or over SSH" middle rung — one input, one button, one amber progress
 * line. The renderer only renders: main runs `rk remote add` + `rk remote
 * connect` (execFile) and streams connect's chatter lines back over the
 * `remote:progress` subscription; each line extends the arrow chain
 * (`connecting to buildbox… → opening tunnel on :3100…`). Success means main
 * is navigating this window away (switchToHost) — the rung stays busy.
 */
function wireSshSection(
  els: WelcomeElements,
  remote: RemoteBridge,
  initiallyVisible: boolean = true,
): void {
  els.sshSection.hidden = !initiallyVisible;

  let busy = false;
  const chain: string[] = [];
  remote.onProgress((line) => {
    if (!busy) return;
    chain.push(line);
    els.sshProgress.textContent = chain.join(" → ");
  });

  const showSshError = (message: string): void => {
    els.sshError.textContent = message;
    els.sshError.hidden = false;
  };

  const connectSsh = async (): Promise<void> => {
    if (busy) return;
    const target = els.sshTarget.value.trim();
    if (target === "") {
      showSshError("Enter an SSH target — user@host or a ~/.ssh/config alias");
      return;
    }
    busy = true;
    els.sshError.hidden = true;
    chain.length = 0;
    els.sshProgress.textContent = `connecting to ${target}…`;
    els.sshProgress.hidden = false;
    els.sshConnect.disabled = true;
    els.sshConnect.textContent = "Connecting…";
    let result: unknown = null;
    try {
      result = await remote.connect(target);
    } catch {
      // A rejected invoke surfaces the generic error below — never stay stuck busy.
    }
    if (isAckOk(result)) return; // success: main is navigating away — stay busy
    showSshError(errorOf(result));
    els.sshProgress.hidden = true;
    els.sshConnect.disabled = false;
    els.sshConnect.textContent = "Connect via SSH";
    busy = false;
  };

  els.sshConnect.addEventListener("click", () => {
    void connectSsh();
  });
  // The input sits outside the URL form — Enter should still connect.
  els.sshTarget.addEventListener("keydown", (event) => {
    if (event.key === "Enter") {
      event.preventDefault();
      void connectSsh();
    }
  });
}

function wireWelcomePage(els: WelcomeElements, bridge: WelcomeBridge): void {
  const params = new URLSearchParams(location.search);
  const mode = params.get("mode");

  const showError = (message: string): void => {
    els.errorEl.textContent = message;
    els.errorEl.hidden = false;
  };
  const setBusy = (label: string | null): void => {
    els.connectButton.disabled = label !== null;
    els.connectButton.textContent = label ?? "Connect";
  };

  // ?mode=add (menu "Add Host…"): a cancel link returns to the active host.
  if (mode === "add") {
    els.cancelLink.hidden = false;
    els.cancelLink.addEventListener("click", (event) => {
      event.preventDefault();
      void bridge.cancel();
    });
  }

  const connect = async (): Promise<void> => {
    els.errorEl.hidden = true;

    // Client-side URL pre-check (the shared host-form contract's copy),
    // before any `welcome:test-host` ping.
    const rawUrl = els.urlInput.value.trim();
    let parsed: URL | null = null;
    try {
      parsed = new URL(rawUrl);
    } catch {
      parsed = null;
    }
    if (parsed === null || (parsed.protocol !== "http:" && parsed.protocol !== "https:")) {
      showError("Enter a full http(s) URL, e.g. http://host:6123");
      return;
    }

    setBusy("Testing…");
    const ping = await bridge.testHost(rawUrl);
    if (!isPingOk(ping)) {
      showError(errorOf(ping));
      setBusy(null);
      return;
    }

    // A blank Name falls back to the ping's instanceName or hostname (store
    // falls back to the origin when both are empty).
    setBusy("Connecting…");
    const pingInstanceName =
      "instanceName" in ping && typeof ping.instanceName === "string" ? ping.instanceName : "";
    const pingCanonicalUrl =
      "canonicalUrl" in ping && typeof ping.canonicalUrl === "string"
        ? ping.canonicalUrl
        : undefined;
    const added = await bridge.addHost(
      els.nameInput.value.trim() || pingInstanceName || ping.hostname,
      ping.origin,
      pingCanonicalUrl,
    );
    if (!isAckOk(added)) {
      showError(errorOf(added));
      setBusy(null);
      return;
    }
    // Success: main persists, sets active, and navigates this window away.
  };

  els.form.addEventListener("submit", (event) => {
    event.preventDefault();
    void connect();
  });
}

function wireRecoverPage(
  els: WelcomeElements,
  recover: RecoverElements,
  bridge: RecoverBridge,
  daemon: DaemonBridge | null,
  state: RecoverState,
): void {
  document.body.classList.add("recover");
  recover.other.append(els.sshSection, els.form);
  recover.welcomeTitle.hidden = true;
  recover.tagline.hidden = true;
  els.hostsSection.hidden = true;
  els.localSection.hidden = true;
  recover.fix.hidden = false;
  recover.other.hidden = false;
  recover.cycle.hidden = false;
  recover.cycle.textContent = state.cycleHint;
  recover.headline.textContent = state.copy.headline;
  recover.detail.textContent = state.copy.detail;
  recover.primary.textContent = state.copy.primary;
  recover.secondary.textContent = state.copy.secondary;
  recover.secondary.hidden = state.copy.secondary === null;
  recover.install.textContent = state.copy.installCommand;
  recover.install.hidden = state.copy.installCommand === null;
  recover.checking.hidden = !state.copy.checking;
  recover.autostart.hidden = !state.canAutostart || state.variant !== "stopped";
  recover.autostartInput.checked = false;
  if (state.variant === "not-installed" && daemon !== null) {
    window.setInterval(() => {
      void daemon.status().then((result) => {
        const status = daemonStatusOf(result);
        if (status?.installed) void bridge.retry();
      });
    }, LOCAL_STATUS_POLL_MS);
  }
  recover.thisSection.hidden = !state.host.stored;
  recover.editToggle.hidden = state.host.remote;
  recover.editUrl.value = state.host.origin;
  recover.removeToggle.textContent = `Remove ${state.host.name}`;
  recover.removeQuestion.textContent = `Remove ${state.host.name}? This removes its saved address from HexoKit.`;

  let busy = false;
  const showError = (message: string): void => {
    recover.error.textContent = message;
    recover.error.hidden = false;
  };
  const setBusy = (active: boolean, label?: string): void => {
    busy = active;
    recover.primary.disabled = active;
    recover.secondary.disabled = active;
    recover.editToggle.disabled = active;
    recover.removeToggle.disabled = active;
    if (typeof label === "string") recover.primary.textContent = label;
    if (!active) recover.primary.textContent = state.copy.primary;
  };
  const finish = (result: unknown, failureLabel?: string): void => {
    if (isAckOk(result)) return;
    setBusy(false);
    showError(failureLabel ?? errorOf(result));
  };
  const runPrimary = async (): Promise<void> => {
    if (busy) return;
    recover.error.hidden = true;
    if (state.variant === "not-installed") {
      if (state.copy.installCommand !== null) {
        try {
          await navigator.clipboard.writeText(state.copy.installCommand);
          recover.primary.textContent = "Copied";
        } catch {
          showError("Select and copy the command above");
        }
      }
      return;
    }
    if (state.variant === "stopped" || state.variant === "stale-port") {
      setBusy(true, state.copy.busy ?? undefined);
      finish(await bridge.useLocal(recover.autostartInput.checked));
      return;
    }
    if (state.variant === "wedged") {
      if (daemon === null) {
        showError("Shell bridge unavailable");
        return;
      }
      setBusy(true, state.copy.busy ?? undefined);
      finish(await daemon.restart());
      return;
    }
    setBusy(true, state.copy.busy ?? undefined);
    finish(await bridge.retry());
  };
  recover.primary.addEventListener("click", () => { void runPrimary(); });
  recover.secondary.addEventListener("click", () => {
    if (busy) return;
    setBusy(true, "Retrying…");
    void bridge.retry().then((result) => finish(result));
  });

  let addOpen = false;
  const setAddOpen = (open: boolean): void => {
    addOpen = open;
    els.sshSection.hidden = getShellPlatform() === "win32" || !open;
    els.form.hidden = !open;
    recover.addToggle.textContent = open ? "− Fold add host" : "+ Add a host…";
    recover.addToggle.setAttribute("aria-expanded", String(open));
    if (open) els.urlInput.focus();
  };
  recover.addToggle.setAttribute("aria-expanded", "false");
  recover.addToggle.addEventListener("click", () => setAddOpen(!addOpen));

  const setEditOpen = (open: boolean): void => {
    recover.editForm.hidden = !open;
    recover.thisActions.hidden = open;
    if (open) {
      recover.editUrl.value = state.host.origin;
      recover.editUrl.focus();
      recover.editUrl.select();
    } else {
      recover.thisActions.hidden = false;
      recover.editToggle.focus();
    }
  };
  recover.editToggle.addEventListener("click", () => setEditOpen(true));
  recover.editCancel.addEventListener("click", () => setEditOpen(false));
  recover.editForm.addEventListener("submit", (event) => {
    event.preventDefault();
    if (busy) return;
    recover.error.hidden = true;
    recover.editSave.disabled = true;
    void bridge.setUrl(recover.editUrl.value.trim()).then((result) => {
      recover.editSave.disabled = false;
      finish(result);
    });
  });

  const setRemoveOpen = (open: boolean): void => {
    recover.confirmRemove.hidden = !open;
    recover.thisActions.hidden = open;
    if (open) recover.removeConfirm.focus();
    else recover.removeToggle.focus();
  };
  recover.removeToggle.addEventListener("click", () => setRemoveOpen(true));
  recover.removeCancel.addEventListener("click", () => setRemoveOpen(false));
  recover.removeConfirm.addEventListener("click", () => {
    recover.removeConfirm.disabled = true;
    void bridge.remove().then((result) => {
      recover.removeConfirm.disabled = false;
      finish(result);
    });
  });

  document.addEventListener("keydown", (event) => {
    if (event.key !== "Escape") return;
    if (!recover.editForm.hidden) {
      event.preventDefault();
      setEditOpen(false);
    } else if (!recover.confirmRemove.hidden) {
      event.preventDefault();
      setRemoveOpen(false);
    } else if (!els.form.hidden) {
      event.preventDefault();
      setAddOpen(false);
      recover.addToggle.focus();
    }
  });
  recover.primary.focus();
}

function wireRecoverHealth(recover: RecoverElements, health: Record<string, boolean>): void {
  for (const dot of recover.otherList.querySelectorAll(".reachability-dot")) {
    if (!(dot instanceof HTMLElement)) continue;
    const answering = dot.dataset.hostId === undefined ? false : health[dot.dataset.hostId] === true;
    dot.classList.add(answering ? "answering" : "unreachable");
    dot.setAttribute("aria-label", answering ? "answering" : "not answering");
  }
}

(() => {
  const els = getWelcomeElements();
  if (!els) return;
  const bridge = getWelcomeBridge();
  if (!bridge) {
    els.errorEl.textContent =
      "Shell bridge unavailable — this page only works inside the HexoKit desktop app";
    els.errorEl.hidden = false;
    els.connectButton.disabled = true;
    return;
  }
  wireWelcomePage(els, bridge);

  const platform = getShellPlatform() ?? "";
  const recovering = new URLSearchParams(location.search).get("recover") === "1";
  if (recovering) {
    els.form.hidden = true;
    const recoverBridge = getRecoverBridge();
    if (els.recover && recoverBridge) {
      void recoverBridge.state().then((result) => {
        const state = recoverStateOf(result);
        if (!state || !els.recover) return;
        wireRecoverPage(els, els.recover, recoverBridge, getDaemonBridge(), state);
        const remoteBridge = getRemoteBridge();
        if ((platform === "darwin" || platform === "linux") && remoteBridge) {
          wireSshSection(els, remoteBridge, false);
        }
        let lastHealth: Record<string, boolean> | null = null;
        wireHostsSection(els, getServersBridge(), platform, {
          list: els.recover.otherList,
          section: els.recover.other,
          excludeCurrent: true,
          reachability: true,
          onCount: (count) => {
            if (count === 0 && els.recover) els.recover.otherHeading.textContent = "Or add a host";
          },
          onPopulated: () => {
            if (lastHealth && els.recover) wireRecoverHealth(els.recover, lastHealth);
          },
        });
        void recoverBridge.hostHealth().then((healthResult) => {
          const health = recoverHealthOf(healthResult);
          if (health && els.recover) {
            lastHealth = health;
            wireRecoverHealth(els.recover, health);
          }
        });
      });
    }
  }

  if (!recovering) {
    // "Your Hosts" top rung: the page is already a privileged servers:* sender,
    // so the existing SPA switcher group covers list + switch.
    const hostsHandle = wireHostsSection(els, getServersBridge(), platform);
    document.addEventListener("keydown", (event) => {
      if (!isHostMenuChord(event, platform)) return;
      event.preventDefault();
      if (!hostsHandle.focusFirst()) els.urlInput.focus();
    });

    const heading =
      platform === "darwin" ? "This Mac" : platform === "linux" ? "This Machine" : null;
    const daemonBridge = getDaemonBridge();
    if (heading !== null && daemonBridge !== null) {
      wireLocalSection(els, daemonBridge, heading);
    }
    const remoteBridge = getRemoteBridge();
    if (heading !== null && remoteBridge !== null) {
      wireSshSection(els, remoteBridge);
    }
  }
})();
