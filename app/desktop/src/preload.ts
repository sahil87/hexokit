/**
 * Sandboxed preload — the only bridge between renderer pages and the main
 * process. Exposes `window.runkitShell`:
 *
 *   - `version` / `platform`: readable by EVERY page (including pages loaded
 *     from registered rk servers) — this is the SPA's shell-detection seam
 *     (`app/frontend/src/lib/shell.ts`).
 *   - `servers`: list/switch/add/addDirect/reorder/remove/rename invokers for
 *     the SPA command palette and titlebar-strip host switcher. The group
 *     name and its `servers:*` channels are the web SPA's contract and keep
 *     their server naming (the entries are hosts — rk instances — shell-side).
 *     Privileged for registered host origins AND the welcome page — main.ts
 *     gates every `servers:*` handler on the sender frame (the navigation
 *     allowlist), so any other sender gets a rejection.
 *   - `badge`: the SPA's waiting-agent-count report (`badge:set`) driving the
 *     dock/taskbar badge. Gated exactly like `servers:*` (registered host
 *     origins + welcome) main-side; payloads are validated in main.
 *   - `windows`: `newWindow()`/`close()` invokers for `shell:new-window`
 *     (duplicates the sender's window) and `shell:close-window` (closes the
 *     sender's window), plus `popout({route, width?, height?})` for
 *     `shell:popout` (opens the `?pop=` route as a same-host shell window —
 *     the SPA's Pop out verb; additive, so older shells narrow to no-Pop-out
 *     via `canShellPopout`). Gated like `servers:*`.
 *   - `accent`: the SPA's raw instance-accent report (`accent:set`, a strict
 *     hex string) persisted per host for the switcher's edge bars — the
 *     full-strength color the theme-color meta's 35% titlebar blend cannot
 *     carry. Gated and validated exactly like `badge:*` main-side.
 *   - `nameplate`: the SPA's report (`nameplate:set`, `{machine?, os?,
 *     agents?}`, strictly validated main-side) of its host's identity for the
 *     strip's hover preview of a background host; joined into `servers:list`.
 *     Gated and view-resolved exactly like `badge:*`.
 *   - `canonicalUrl`: the SPA's report (`canonical-url:set`, `""` or strict
 *     `http(s)` origin) of its host's live Tailscale canonical URL for
 *     self/duplicate dedupe, `hosts.yaml` sync, and cross-host copy/share.
 *     Gated and view-resolved exactly like `accent:*`.
 *   - `hosts`: local machine's `hosts.yaml`-backed host-list contract
 *     (`hosts:list`, `hosts:add`, `hosts:remove`, `hosts:switch`,
 *     `hosts:configure`, `hosts:open-path`, `hosts:probe`, `hosts:check`,
 *     `hosts:connect-ssh`, `onSshProgress`, `onOpenSettings`, `onNavigate`,
 *     `onChanged`) for Settings → Remote → Other hosts (`scope="app"`),
 *     providing CORS-free main-process probing, non-switching add, offline-with-name
 *     registration, SSH bootstrap/Tailscale handoff, warm/cold route navigation,
 *     and drift checks. Gated like `servers:*`.
 *   - `prefs`: the desktop app's strip and viewer preferences. Main validates
 *     `set(key, value)` and `seed(entries)`, and seeds only absent viewer keys.
 *     `get` and both change subscriptions carry the shared snapshot.
 *     `onViewerChange` signals support for notifications and quake opacity.
 *     Gated like `servers:*`.
 *   - `view`: subscribes to the app zoom level (`onZoomChanged`) and asks the
 *     shell to step it (`change("in" | "out" | "reset")` → `view:zoom-change`,
 *     gated and validated main-side; main keeps the step size and clamping).
 *     Additive: an older shell lacks `change`, and the SPA narrows its presence
 *     before rendering zoom buttons.
 *   - `power`: subscribes to OS sleep / lock-screen transitions (`onChange` on
 *     `power:changed`, carrying `{ suspended: boolean }`) so `RelayMux`
 *     immediately suspends terminal streams before sleep/lock and suppresses
 *     macOS Dark Wake reconnects. Additive: older shells lack the group.
 *   - `web`: the web tile's native engine — create/destroy/park/bounds/
 *     visible/load/reload plus the parity invokers back/forward/find/
 *     stopFind/zoom/chords/devtools for the `web:*` channels, the per-host
 *     load-mode query `mode` (`web:mode` — additive; the SPA narrows it
 *     separately, so older shells without it read as `legacy`), and
 *     `onEvent` on the `web:event` relay. `create` takes an optional
 *     retention identity — an SPA-computed opaque string naming "this web
 *     tab as shown in this desktop window"; main ADOPTS a parked guest whose
 *     identity matches instead of creating a new view — and `park`
 *     (`web:park`) retains the guest hidden on tile unmount instead of
 *     destroying it; both are additive within the group, and an SPA that
 *     never sends an identity simply never parks. Additive: older SPAs never
 *     call it; the SPA narrows the group's presence before use. Privileged
 *     main-side for registered-host views only (isHostsSender + a host view +
 *     tabKey membership under the sender).
 *   - `__welcome`: IPC invokers used by the welcome page only. They are
 *     exposed everywhere but privileged NOWHERE except the welcome page —
 *     every `welcome:*` handler in main.ts verifies `event.senderFrame.url`
 *     against the welcome file:// URL, so host-loaded pages calling these
 *     get a rejection, never a privileged action.
 *   - `__daemon`: local-daemon invokers (status/start/restart/stop) for the
 *     welcome and dead-host pages — exposed everywhere but privileged only
 *     for those shell-owned pages by main-side sender-frame checks. Every
 *     daemon action is explicit; the shell never auto-starts anything.
 *   - `__recover`: recover-mode state, one-shot host health, and this-host
 *     actions. Main resolves the host and kind from the sender view, never
 *     renderer query parameters or a renderer-supplied host id.
 *   - `__remote`: the welcome page's "or over SSH" rung — `connect` invokes
 *     the main-side `rk hosts bootstrap` flow (gated exactly like `__welcome`),
 *     `onProgress` subscribes to the streamed `remote:progress` chatter lines
 *     main relays while bootstrap runs.
 *
 * The shell version arrives via `additionalArguments` (sandboxed preloads
 * read `process.argv`), keeping `app.getVersion()` out of renderer reach.
 */
import { contextBridge, ipcRenderer } from "electron";

const VERSION_ARG_PREFIX = "--runkit-shell-version=";

function shellVersion(): string {
  const arg = process.argv.find((a) => a.startsWith(VERSION_ARG_PREFIX));
  return arg ? arg.slice(VERSION_ARG_PREFIX.length) : "0.0.0";
}

// Buffer the latest main-initiated `hosts:navigate` payload if it arrives
// after main-frame load commits but before the SPA's root layout mounts its
// `onNavigate` listener, then flush on subscription.
const navigateListeners = new Set<(payload: unknown) => void>();
let pendingNavigatePayload: unknown;
let hasPendingNavigate = false;

ipcRenderer.on("hosts:navigate", (_event: unknown, payload: unknown): void => {
  if (navigateListeners.size === 0) {
    pendingNavigatePayload = payload;
    hasPendingNavigate = true;
    return;
  }
  for (const listener of navigateListeners) listener(payload);
});

contextBridge.exposeInMainWorld("runkitShell", {
  version: shellVersion(),
  platform: process.platform,
  servers: {
    list: (): Promise<unknown> => ipcRenderer.invoke("servers:list"),
    switch: (id: string): Promise<unknown> => ipcRenderer.invoke("servers:switch", id),
    add: (): Promise<unknown> => ipcRenderer.invoke("servers:add"),
    // addDirect: the SPA's in-place Add Host dialog — main pings and persists
    // in one invoke and returns the structured error the dialog renders
    // inline. Additive like every sibling: older SPAs never call it.
    addDirect: (name: string, url: string): Promise<unknown> =>
      ipcRenderer.invoke("servers:add-direct", { name, url }),
    reorder: (id: string, toIndex: number): Promise<unknown> =>
      ipcRenderer.invoke("servers:reorder", { id, toIndex }),
    remove: (id: string): Promise<unknown> => ipcRenderer.invoke("servers:remove", id),
    removeConfirmed: (id: string): Promise<unknown> =>
      ipcRenderer.invoke("servers:remove-confirmed", id),
    setUrl: (id: string, url: string): Promise<unknown> =>
      ipcRenderer.invoke("servers:set-url", { id, url }),
    rename: (id: string, name: string): Promise<unknown> =>
      ipcRenderer.invoke("servers:rename", { id, name }),
    // Payload-free push: the host list's projection changed (store mutation,
    // badge/nameplate/accent report, window host switch) — the strip
    // refetches `list`. Returns the unsubscribe.
    onChanged: (handler: () => void): (() => void) => {
      const listener = (): void => handler();
      ipcRenderer.on("servers:changed", listener);
      return () => ipcRenderer.removeListener("servers:changed", listener);
    },
    // This view's host was just attached over another host's view in its
    // window: `{ previousId }` lets the strip slide the light from the
    // previous square. Returns the unsubscribe.
    onAttached: (handler: (payload: unknown) => void): (() => void) => {
      const listener = (_event: unknown, payload: unknown): void => handler(payload);
      ipcRenderer.on("strip:attached", listener);
      return () => ipcRenderer.removeListener("strip:attached", listener);
    },
  },
  badge: {
    set: (count: number): Promise<unknown> => ipcRenderer.invoke("badge:set", count),
  },
  windows: {
    // shell:new-window — duplicates the sender's window (same host, same
    // route, fresh independent view). Consumed by the SPA's ⌘N binding.
    // Gated main-side exactly like `servers:*` (registered host origins +
    // welcome).
    newWindow: (): Promise<unknown> => ipcRenderer.invoke("shell:new-window"),
    // shell:close-window — closes the SENDER's window (the SPA's ⇧⌘W
    // binding; NOT the focused-window seam the menu's Close Window rides).
    // Gated exactly like `shell:new-window`.
    close: (): Promise<unknown> => ipcRenderer.invoke("shell:close-window"),
    // shell:popout — opens a validated `?pop=` route as a same-host shell
    // window and resolves its window id. Gated exactly like
    // `shell:new-window`; the payload shape is validated main-side.
    popout: (payload: { route: string; width?: number; height?: number }): Promise<unknown> =>
      ipcRenderer.invoke("shell:popout", payload),
  },
  accent: {
    set: (hex: string): Promise<unknown> => ipcRenderer.invoke("accent:set", hex),
  },
  nameplate: {
    set: (report: { machine?: string; os?: string; agents?: number }): Promise<unknown> =>
      ipcRenderer.invoke("nameplate:set", report),
  },
  canonicalUrl: {
    set: (url: string): Promise<unknown> => ipcRenderer.invoke("canonical-url:set", url),
  },
  hosts: {
    list: (): Promise<unknown> => ipcRenderer.invoke("hosts:list"),
    add: (payload: { url: string; name?: string; switchToHost?: boolean }): Promise<unknown> =>
      ipcRenderer.invoke("hosts:add", payload),
    remove: (id: string): Promise<unknown> => ipcRenderer.invoke("hosts:remove", id),
    switch: (id: string): Promise<unknown> => ipcRenderer.invoke("hosts:switch", id),
    configure: (id: string): Promise<unknown> => ipcRenderer.invoke("hosts:configure", id),
    openPath: (hostId: string, path: string): Promise<unknown> =>
      ipcRenderer.invoke("hosts:open-path", { hostId, path }),
    setUrl: (id: string, url: string): Promise<unknown> =>
      ipcRenderer.invoke("hosts:set-url", { id, url }),
    probe: (url: string): Promise<unknown> => ipcRenderer.invoke("hosts:probe", url),
    check: (ids?: string[]): Promise<unknown> => ipcRenderer.invoke("hosts:check", ids),
    connectSsh: (payload: {
      target: string;
      switchToHost?: boolean;
    }): Promise<unknown> => ipcRenderer.invoke("hosts:connect-ssh", payload),
    onSshProgress: (handler: (line: string) => void): (() => void) => {
      const listener = (_event: unknown, line: unknown): void => {
        if (typeof line === "string") handler(line);
      };
      ipcRenderer.on("hosts:ssh-progress", listener);
      return () => ipcRenderer.removeListener("hosts:ssh-progress", listener);
    },
    onOpenSettings: (handler: (payload: unknown) => void): (() => void) => {
      const listener = (_event: unknown, payload: unknown): void => handler(payload);
      ipcRenderer.on("hosts:open-settings", listener);
      return () => ipcRenderer.removeListener("hosts:open-settings", listener);
    },
    onNavigate: (handler: (payload: unknown) => void): (() => void) => {
      navigateListeners.add(handler);
      if (hasPendingNavigate) {
        const queued = pendingNavigatePayload;
        pendingNavigatePayload = undefined;
        hasPendingNavigate = false;
        queueMicrotask(() => {
          if (navigateListeners.has(handler)) handler(queued);
        });
      }
      return () => {
        navigateListeners.delete(handler);
      };
    },
    onChanged: (handler: () => void): (() => void) => {
      const listener = (): void => handler();
      ipcRenderer.on("servers:changed", listener);
      return () => ipcRenderer.removeListener("servers:changed", listener);
    },
  },
  prefs: {
    get: (): Promise<unknown> => ipcRenderer.invoke("prefs:get"),
    set: (key: string, value: unknown): Promise<unknown> =>
      ipcRenderer.invoke("prefs:set", { key, value }),
    seed: (entries: unknown): Promise<unknown> => ipcRenderer.invoke("prefs:seed", entries),
    onChange: (handler: (payload: unknown) => void): (() => void) => {
      const listener = (_event: unknown, payload: unknown): void => handler(payload);
      ipcRenderer.on("prefs:changed", listener);
      return () => ipcRenderer.removeListener("prefs:changed", listener);
    },
    onViewerChange: (handler: (payload: unknown) => void): (() => void) => {
      const listener = (_event: unknown, payload: unknown): void => handler(payload);
      ipcRenderer.on("prefs:viewer-changed", listener);
      return () => ipcRenderer.removeListener("prefs:viewer-changed", listener);
    },
  },
  view: {
    onZoomChanged: (handler: (level: unknown) => void): (() => void) => {
      const listener = (_event: unknown, level: unknown): void => handler(level);
      ipcRenderer.on("view:zoom-changed", listener);
      return () => ipcRenderer.removeListener("view:zoom-changed", listener);
    },
    change: (step: "in" | "out" | "reset"): Promise<unknown> =>
      ipcRenderer.invoke("view:zoom-change", step),
  },
  web: {
    // create: `identity` is the optional retention identity (see the group
    // doc above) — undefined is dropped by the IPC clone, so older call
    // shapes stay intact.
    create: (tabKey: string, url: string, identity?: string): Promise<unknown> =>
      ipcRenderer.invoke("web:create", { tabKey, url, identity }),
    destroy: (tabKey: string): Promise<unknown> =>
      ipcRenderer.invoke("web:destroy", { tabKey }),
    park: (tabKey: string): Promise<unknown> => ipcRenderer.invoke("web:park", { tabKey }),
    bounds: (tabKey: string, x: number, y: number, width: number, height: number): Promise<unknown> =>
      ipcRenderer.invoke("web:bounds", { tabKey, x, y, width, height }),
    visible: (tabKey: string, visible: boolean): Promise<unknown> =>
      ipcRenderer.invoke("web:visible", { tabKey, visible }),
    load: (tabKey: string, url: string): Promise<unknown> =>
      ipcRenderer.invoke("web:load", { tabKey, url }),
    reload: (tabKey: string): Promise<unknown> => ipcRenderer.invoke("web:reload", { tabKey }),
    back: (tabKey: string): Promise<unknown> => ipcRenderer.invoke("web:back", { tabKey }),
    forward: (tabKey: string): Promise<unknown> =>
      ipcRenderer.invoke("web:forward", { tabKey }),
    find: (tabKey: string, text: string, forward: boolean, findNext: boolean): Promise<unknown> =>
      ipcRenderer.invoke("web:find", { tabKey, text, forward, findNext }),
    stopFind: (tabKey: string): Promise<unknown> =>
      ipcRenderer.invoke("web:stop-find", { tabKey }),
    zoom: (tabKey: string, factor: number): Promise<unknown> =>
      ipcRenderer.invoke("web:zoom", { tabKey, factor }),
    chords: (tabKey: string, chords: unknown): Promise<unknown> =>
      ipcRenderer.invoke("web:chords", { tabKey, chords }),
    devtools: (tabKey: string): Promise<unknown> =>
      ipcRenderer.invoke("web:devtools", { tabKey }),
    // The host's web-tile load mode (`direct`/`proxy`/`legacy`). Additive:
    // the SPA narrows this invoker's presence separately from the group, so
    // an older shell without it reads as `legacy` — today's behavior.
    mode: (): Promise<unknown> => ipcRenderer.invoke("web:mode"),
    // Returns the unsubscribe — a subscription that cannot be dropped leaks a
    // listener per engine mount, and every relayed event then fires N times.
    onEvent: (handler: (payload: unknown) => void): (() => void) => {
      const listener = (_event: unknown, payload: unknown): void => handler(payload);
      ipcRenderer.on("web:event", listener);
      return () => ipcRenderer.removeListener("web:event", listener);
    },
  },
  power: {
    onChange: (handler: (payload: unknown) => void): (() => void) => {
      const listener = (_event: unknown, payload: unknown): void => handler(payload);
      ipcRenderer.on("power:changed", listener);
      return () => ipcRenderer.removeListener("power:changed", listener);
    },
  },
  __welcome: {
    testHost: (url: string): Promise<unknown> =>
      ipcRenderer.invoke("welcome:test-host", url),
    addHost: (name: string, url: string, canonicalUrl?: string): Promise<unknown> =>
      ipcRenderer.invoke("welcome:add-host", { name, url, canonicalUrl }),
    cancel: (): Promise<unknown> => ipcRenderer.invoke("welcome:cancel"),
  },
  __daemon: {
    status: (): Promise<unknown> => ipcRenderer.invoke("daemon:status"),
    start: (): Promise<unknown> => ipcRenderer.invoke("daemon:start"),
    restart: (): Promise<unknown> => ipcRenderer.invoke("daemon:restart"),
    stop: (): Promise<unknown> => ipcRenderer.invoke("daemon:stop"),
  },
  __recover: {
    state: (): Promise<unknown> => ipcRenderer.invoke("recover:state"),
    hostHealth: (): Promise<unknown> => ipcRenderer.invoke("recover:host-health"),
    retry: (): Promise<unknown> => ipcRenderer.invoke("recover:retry"),
    useLocal: (autostart: boolean): Promise<unknown> =>
      ipcRenderer.invoke("recover:use-local", autostart),
    setUrl: (url: string): Promise<unknown> => ipcRenderer.invoke("recover:set-url", url),
    remove: (): Promise<unknown> => ipcRenderer.invoke("recover:remove"),
  },
  __remote: {
    connect: (target: string): Promise<unknown> =>
      ipcRenderer.invoke("remote:connect", target),
    onProgress: (handler: (line: string) => void): void => {
      ipcRenderer.on("remote:progress", (_event, line: unknown) => {
        if (typeof line === "string") handler(line);
      });
    },
  },
});
