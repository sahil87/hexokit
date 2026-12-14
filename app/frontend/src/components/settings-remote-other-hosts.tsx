import { useEffect, useRef, useState } from "react";
import {
  addHost,
  connectSshHost,
  normalizeRemoteOrigin,
  probeRemoteHealth,
  removeHost,
  safeHttpUrl,
  updateHostUrl,
  type HealthResponse,
  type HostCheckResult,
  type HostTransport,
} from "@/api/client";
import { controlClass } from "@/components/control";
import { CopyValueButton } from "@/components/settings-all-panel";
import { ScopeRow } from "@/components/settings-scope-mark";
import {
  SettingsTopic,
  TextSettingError,
  textSettingInputClass,
} from "@/components/text-setting-core";
import { hostColorOutline, normalizeHostHex, resolveHostColor } from "@/lib/host-colors";
import { SETTINGS_PLACES } from "@/lib/settings-address";
import { useTheme } from "@/contexts/theme-context";
import { deriveUIColors } from "@/themes";
import {
  addShellHost,
  addShellHostDirect,
  addShellHostEntry,
  canAddShellHostDirect,
  canConfirmedRemoveShellHost,
  canConfigureShellHost,
  canRemoveShellHost,
  canSetShellHostEntryUrl,
  canUseShellHosts,
  configureShellHost,
  confirmedRemoveShellHost,
  connectShellSsh,
  onShellSshProgress,
  probeShellHost,
  removeShellHost,
  removeShellHostEntry,
  setShellHostEntryUrl,
  switchShellHostEntry,
  switchShellServer,
} from "@/lib/shell";
import { hostReach } from "@/lib/shell-strip";

export type OtherHostTransport = HostTransport | "local";

export interface OtherHostItem {
  id: string;
  name: string;
  url: string;
  canonicalUrl?: string;
  transport: OtherHostTransport;
  readOnly: boolean;
  accentColor?: string;
  check?: HostCheckResult;
}

export interface SettingsRemoteOtherHostsProps {
  scope: "app" | "host";
  surface: "shell" | "browser";
  hosts: OtherHostItem[];
  loading: boolean;
  listError: string;
  checking: boolean;
  canCheckReachability?: boolean;
  canAddViaSsh?: boolean;
  onCheckAll: () => void;
  onAddedBrowserHost: (warning: string) => Promise<void>;
  onUpdatedBrowserHost: () => Promise<void>;
  onRemovedBrowserHost: () => Promise<void>;
  onShellHostsRefresh: () => Promise<void>;
}

const chipClass = controlClass({ variant: "chip" });
const PROBE_DEBOUNCE_MS = 300;

export function deriveShellTransport(url: string, remote?: string): OtherHostTransport {
  if (remote !== undefined && remote.trim() !== "") return "ssh";
  const reach = hostReach(url);
  if (reach.kind === "tunnel") return "ssh";
  if (reach.kind === "local") return "local";
  if (reach.link === "tailscale") return "tailnet";
  try {
    return new URL(url).protocol === "http:" ? "http" : "https";
  } catch {
    return "https";
  }
}

function resolvePreviewHex(value: string | undefined): string | null {
  if (!value) return null;
  return normalizeHostHex(value) ?? resolveHostColor(value)?.hex ?? null;
}

function HostColorSquare({ color, surface = "card" }: { color?: string; surface?: "card" | "primary" }) {
  const { theme } = useTheme();
  const hex = resolvePreviewHex(color);
  if (!hex) {
    return (
      <span
        aria-hidden="true"
        className="inline-block h-[14px] w-[14px] shrink-0 rounded-[3px] border border-border bg-bg-inset"
      />
    );
  }
  const colors = deriveUIColors(theme.palette, theme.category);
  const surfaceBg = surface === "primary" ? colors.bgPrimary : colors.bgCard;
  const outline = hostColorOutline(hex, surfaceBg);
  return (
    <span
      aria-hidden="true"
      style={{ backgroundColor: hex, boxShadow: outline ?? undefined }}
      className="inline-block h-[14px] w-[14px] shrink-0 rounded-[3px]"
    />
  );
}

type ProbeState =
  | { kind: "idle" }
  | { kind: "probing" }
  | { kind: "ok"; health: HealthResponse }
  | { kind: "unreachable"; reason: string };

function AddHostForm({
  surface,
  onCancel,
  onSavedBrowser,
  onSavedShell,
}: {
  surface: "shell" | "browser";
  onCancel: () => void;
  onSavedBrowser: (warning: string) => Promise<void>;
  onSavedShell: (warning: string) => Promise<void>;
}) {
  const [urlDraft, setUrlDraft] = useState("");
  const [nameDraft, setNameDraft] = useState("");
  const [probe, setProbe] = useState<ProbeState>({ kind: "idle" });
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState("");
  const useShellHosts = surface === "shell" && canUseShellHosts();

  useEffect(() => {
    let origin: string;
    try {
      origin = normalizeRemoteOrigin(urlDraft);
    } catch {
      setProbe({ kind: "idle" });
      return;
    }

    let cancelled = false;
    const controller = new AbortController();
    const timer = setTimeout(() => {
      setProbe({ kind: "probing" });
      if (useShellHosts) {
        void probeShellHost(origin).then((health) => {
          if (cancelled) return;
          if (health) {
            setProbe({ kind: "ok", health });
          } else {
            setProbe({ kind: "unreachable", reason: "Host unreachable" });
          }
        });
        return;
      }
      void probeRemoteHealth(origin, controller.signal)
        .then((health) => {
          if (!controller.signal.aborted) setProbe({ kind: "ok", health });
        })
        .catch((err: unknown) => {
          if (controller.signal.aborted) return;
          setProbe({
            kind: "unreachable",
            reason: err instanceof Error && err.message ? err.message : "Host unreachable",
          });
        });
    }, PROBE_DEBOUNCE_MS);

    return () => {
      cancelled = true;
      clearTimeout(timer);
      controller.abort();
    };
  }, [urlDraft, useShellHosts]);

  const probedName =
    probe.kind === "ok" ? probe.health.instanceName || probe.health.hostname : "";

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitError("");

    if (surface === "shell" && !useShellHosts && !canAddShellHostDirect()) {
      setSubmitting(true);
      try {
        await addShellHost();
        onCancel();
      } finally {
        setSubmitting(false);
      }
      return;
    }

    let origin: string;
    try {
      origin = normalizeRemoteOrigin(urlDraft);
    } catch (err: unknown) {
      setSubmitError(err instanceof Error && err.message ? err.message : "Enter a valid http:// or https:// URL");
      return;
    }

    const trimmedName = nameDraft.trim();
    setSubmitting(true);
    try {
      if (surface === "shell") {
        if (useShellHosts) {
          const res = await addShellHostEntry({
            url: origin,
            ...(trimmedName ? { name: trimmedName } : {}),
          });
          if (!res.ok) {
            setSubmitError(res.error);
            return;
          }
          await onSavedShell(res.warning ?? "");
        } else {
          const res = await addShellHostDirect(trimmedName, origin);
          if (!res.ok) {
            setSubmitError(res.error);
            return;
          }
          await onSavedShell("");
        }
      } else {
        const res = await addHost({ url: origin, ...(trimmedName ? { name: trimmedName } : {}) });
        await onSavedBrowser(res.warning ?? "");
      }
      onCancel();
    } catch (err: unknown) {
      setSubmitError(err instanceof Error && err.message ? err.message : "Failed to add host");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form
      data-testid="add-host-form"
      onSubmit={(e) => void handleSubmit(e)}
      className="rounded border border-border bg-bg-card p-3 space-y-2.5"
    >
      <div className="space-y-1">
        <label htmlFor="add-host-url" className="block text-xs text-text-primary">
          Host URL
        </label>
        <input
          id="add-host-url"
          type="url"
          value={urlDraft}
          onChange={(e) => {
            setUrlDraft(e.target.value);
            setSubmitError("");
          }}
          placeholder="https://hk-box.tail1234.ts.net"
          spellCheck={false}
          autoComplete="off"
          className={textSettingInputClass}
        />
      </div>
      <div className="space-y-1">
        <label htmlFor="add-host-name" className="block text-xs text-text-primary">
          Name (optional)
        </label>
        <input
          id="add-host-name"
          type="text"
          value={nameDraft}
          onChange={(e) => {
            setNameDraft(e.target.value);
            setSubmitError("");
          }}
          placeholder={probedName || "optional name"}
          spellCheck={false}
          autoComplete="off"
          className={textSettingInputClass}
        />
      </div>

      {probe.kind === "probing" && (
        <p className="text-[10px] text-text-secondary">Checking /api/health…</p>
      )}
      {probe.kind === "ok" && (
        <div
          data-testid="add-host-probe-preview"
          className="flex flex-wrap items-center gap-2 rounded border border-border/70 bg-bg-primary px-2.5 py-1.5 text-xs"
        >
          <HostColorSquare color={probe.health.instanceColor} surface="primary" />
          <span className="text-text-primary font-medium">{probedName || "Reachable"}</span>
          {(probe.health.version || probe.health.os) && (
            <span className="text-[10px] text-text-secondary">
              {[probe.health.os, probe.health.version].filter(Boolean).join(" · ")}
            </span>
          )}
        </div>
      )}
      {probe.kind === "unreachable" && (
        <p data-testid="add-host-probe-unreachable" className="text-[10px] text-signal-yellow">
          Could not reach /api/health ({probe.reason}).{" "}
          {surface === "browser" || useShellHosts
            ? "Provide a Name to save it while offline."
            : "Check that the host is reachable."}
        </p>
      )}

      <TextSettingError error={submitError} />

      <div className="flex flex-wrap items-center gap-2">
        <button type="submit" disabled={submitting} className={chipClass}>
          {submitting ? "Saving…" : "Save"}
        </button>
        <button type="button" disabled={submitting} onClick={onCancel} className={chipClass}>
          Cancel
        </button>
      </div>
    </form>
  );
}

const PROGRESS_URL_PATTERN = /https?:\/\/[^\s"'<>]+/g;
const LOCK_COMMAND_PATTERN = /tailscale\s+lock\s+sign\s+\S+/;

function SshProgressLine({ line }: { line: string }) {
  const urls: string[] = [];
  for (const match of line.matchAll(PROGRESS_URL_PATTERN)) {
    const cleaned = match[0].replace(/[),.;]+$/, "");
    const safe = safeHttpUrl(cleaned);
    if (safe) urls.push(safe);
  }
  const lockMatch = line.match(LOCK_COMMAND_PATTERN);
  const lockCommand = lockMatch ? lockMatch[0] : null;

  return (
    <li className="space-y-1 text-[11px] font-mono text-text-secondary break-words">
      <div>{line}</div>
      {(urls.length > 0 || lockCommand) && (
        <div className="flex flex-wrap items-center gap-2">
          {urls.map((u) => (
            <span key={u} className="inline-flex flex-wrap items-center gap-1.5">
              <a
                href={u}
                target="_blank"
                rel="noopener noreferrer"
                className="underline text-accent-green break-all"
              >
                {u}
              </a>
              <CopyValueButton value={u} label="Copy URL" />
            </span>
          ))}
          {lockCommand && (
            <CopyValueButton value={lockCommand} label="Copy lock command" />
          )}
        </div>
      )}
    </li>
  );
}

function AddSshHostForm({
  surface,
  onCancel,
  onSavedBrowser,
  onSavedShell,
}: {
  surface: "shell" | "browser";
  onCancel: () => void;
  onSavedBrowser: (warning: string) => Promise<void>;
  onSavedShell: (warning: string) => Promise<void>;
}) {
  const [targetDraft, setTargetDraft] = useState("");
  const [tailscaleEnabled, setTailscaleEnabled] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState("");
  const [progressLines, setProgressLines] = useState<string[]>([]);
  const abortRef = useRef<AbortController | null>(null);
  const unsubRef = useRef<(() => void) | null>(null);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      abortRef.current?.abort();
      abortRef.current = null;
      unsubRef.current?.();
      unsubRef.current = null;
    };
  }, []);

  const handleCancel = () => {
    abortRef.current?.abort();
    abortRef.current = null;
    unsubRef.current?.();
    unsubRef.current = null;
    onCancel();
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (submitting) return;
    const trimmed = targetDraft.trim();
    if (!trimmed) {
      setSubmitError("Enter an SSH target — user@box or ssh-alias");
      return;
    }

    setSubmitError("");
    setProgressLines([]);
    setSubmitting(true);

    const appendLine = (line: string) => {
      if (!mountedRef.current) return;
      setProgressLines((prev) => [...prev, line]);
    };

    try {
      if (surface === "shell") {
        unsubRef.current?.();
        unsubRef.current = onShellSshProgress(appendLine);
        try {
          const res = await connectShellSsh({
            target: trimmed,
            tailscale: tailscaleEnabled,
            switchToHost: false,
          });
          if (!mountedRef.current) return;
          if (!res.ok) {
            setSubmitError(res.error);
            return;
          }
          await onSavedShell(res.warning ?? "");
          if (mountedRef.current) onCancel();
        } finally {
          unsubRef.current?.();
          unsubRef.current = null;
        }
      } else {
        const controller = new AbortController();
        abortRef.current = controller;
        try {
          const res = await connectSshHost(
            { target: trimmed, tailscale: tailscaleEnabled },
            appendLine,
            controller.signal,
          );
          if (!mountedRef.current || controller.signal.aborted) return;
          await onSavedBrowser(res.warning ?? "");
          if (mountedRef.current) onCancel();
        } catch (err: unknown) {
          if (!mountedRef.current || controller.signal.aborted) return;
          setSubmitError(
            err instanceof Error && err.message ? err.message : "SSH bootstrap failed",
          );
        } finally {
          if (abortRef.current === controller) abortRef.current = null;
        }
      }
    } catch (err: unknown) {
      if (!mountedRef.current) return;
      setSubmitError(err instanceof Error && err.message ? err.message : "SSH bootstrap failed");
    } finally {
      if (mountedRef.current) setSubmitting(false);
    }
  };

  return (
    <form
      data-testid="add-ssh-host-form"
      onSubmit={(e) => void handleSubmit(e)}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation();
          handleCancel();
        }
      }}
      className="rounded border border-border bg-bg-card p-3 space-y-2.5"
    >
      <div className="space-y-1">
        <label htmlFor="add-ssh-target" className="block text-xs text-text-primary">
          SSH target
        </label>
        <input
          id="add-ssh-target"
          type="text"
          value={targetDraft}
          disabled={submitting}
          onChange={(e) => {
            setTargetDraft(e.target.value);
            setSubmitError("");
          }}
          placeholder="user@box or ssh-alias"
          spellCheck={false}
          autoComplete="off"
          className={textSettingInputClass}
        />
      </div>

      <div className="space-y-1">
        <label
          htmlFor="add-ssh-tailscale"
          className="flex items-center gap-2 text-xs text-text-primary cursor-pointer"
        >
          <input
            id="add-ssh-tailscale"
            type="checkbox"
            checked={tailscaleEnabled}
            disabled={submitting}
            onChange={(e) => setTailscaleEnabled(e.target.checked)}
            className="h-3.5 w-3.5 accent-accent-green"
          />
          <span>Enable built-in Tailscale (--tailscale)</span>
        </label>
        <p className="text-[10px] text-text-secondary">
          Boxes already running Tailscale use their direct HTTPS URL automatically. Check this to
          enable built-in Tailscale during bootstrap.
        </p>
      </div>

      {progressLines.length > 0 && (
        <ul
          data-testid="add-ssh-progress"
          aria-live="polite"
          className="max-h-48 overflow-y-auto rounded border border-border/70 bg-bg-primary p-2 space-y-1.5"
        >
          {progressLines.map((line, idx) => (
            <SshProgressLine key={idx} line={line} />
          ))}
        </ul>
      )}

      <TextSettingError error={submitError} />

      <div className="flex flex-wrap items-center gap-2">
        <button type="submit" disabled={submitting} className={chipClass}>
          {submitting ? "Connecting…" : "Connect"}
        </button>
        <button type="button" onClick={handleCancel} className={chipClass}>
          Cancel
        </button>
      </div>
    </form>
  );
}

function ReachabilityDot({ check, checking }: { check?: HostCheckResult; checking: boolean }) {
  if (!check && checking) {
    return (
      <span
        aria-label="Checking reachability"
        title="Checking reachability"
        className="inline-block h-2 w-2 shrink-0 rounded-full bg-text-secondary/60"
      />
    );
  }
  if (!check) {
    return (
      <span
        aria-label="Reachability unchecked"
        title="Unchecked"
        className="inline-block h-2 w-2 shrink-0 rounded-full bg-text-secondary/35"
      />
    );
  }
  if (check.reachable) {
    return (
      <span
        aria-label="Reachable"
        title={check.latencyMs !== undefined ? `Reachable (${check.latencyMs} ms)` : "Reachable"}
        className="inline-block h-2 w-2 shrink-0 rounded-full bg-accent-green"
      />
    );
  }
  return (
    <span
      aria-label="Unreachable"
      title={check.error || "Unreachable"}
      className="inline-block h-2 w-2 shrink-0 rounded-full bg-signal-red"
    />
  );
}

function OtherHostRow({
  item,
  surface,
  checking,
  showReachability,
  onUpdatedBrowserHost,
  onRemovedBrowserHost,
  onShellHostsRefresh,
}: {
  item: OtherHostItem;
  surface: "shell" | "browser";
  checking: boolean;
  showReachability: boolean;
  onUpdatedBrowserHost: () => Promise<void>;
  onRemovedBrowserHost: () => Promise<void>;
  onShellHostsRefresh: () => Promise<void>;
}) {
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [busy, setBusy] = useState(false);
  const [updatingUrl, setUpdatingUrl] = useState(false);
  const [rowError, setRowError] = useState("");
  const safeOpenUrl = safeHttpUrl(item.url);

  let configureHref: string | null = null;
  if (safeOpenUrl) {
    try {
      configureHref = new URL("/?settings=remote", safeOpenUrl).toString();
    } catch {
      configureHref = null;
    }
  }

  const useShellHosts = surface === "shell" && canUseShellHosts();
  const canDirectShellRemove =
    surface === "shell" && (useShellHosts || canConfirmedRemoveShellHost());
  const canAnyShellRemove = surface === "shell" && (canDirectShellRemove || canRemoveShellHost());
  const showRemove = surface === "browser" ? !item.readOnly : canAnyShellRemove;
  const driftCanonicalUrl =
    item.check?.drift && item.check.canonicalUrl && item.check.canonicalUrl !== item.url
      ? item.check.canonicalUrl
      : null;
  const canUseDriftUrl =
    item.transport !== "ssh" &&
    (surface === "browser" ? !item.readOnly : !item.readOnly && canSetShellHostEntryUrl());

  const executeRemove = async () => {
    setBusy(true);
    setRowError("");
    try {
      if (surface === "shell") {
        const ok = useShellHosts
          ? await removeShellHostEntry(item.id)
          : canDirectShellRemove
            ? await confirmedRemoveShellHost(item.id)
            : await removeShellHost(item.id);
        if (!ok) {
          setRowError("Could not remove host");
          return;
        }
        await onShellHostsRefresh();
      } else {
        await removeHost(item.name);
        await onRemovedBrowserHost();
      }
      setConfirmRemove(false);
    } catch (err: unknown) {
      setRowError(err instanceof Error && err.message ? err.message : "Remove failed");
    } finally {
      setBusy(false);
    }
  };

  const executeUseDriftUrl = async (nextUrl: string) => {
    setUpdatingUrl(true);
    setRowError("");
    try {
      if (surface === "shell") {
        const res = await setShellHostEntryUrl(item.id, nextUrl);
        if (!res.ok) {
          setRowError(res.error);
          return;
        }
        await onShellHostsRefresh();
      } else {
        await updateHostUrl({ name: item.name, url: nextUrl });
        await onUpdatedBrowserHost();
      }
    } catch (err: unknown) {
      setRowError(err instanceof Error && err.message ? err.message : "Failed to update URL");
    } finally {
      setUpdatingUrl(false);
    }
  };

  return (
    <div
      data-testid={`other-host-row-${item.name}`}
      className="rounded border border-border/70 bg-bg-card px-3 py-2 space-y-1.5"
    >
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
        <div className="flex min-w-0 flex-1 items-start gap-2.5">
          <div className="flex items-center gap-1.5 pt-0.5">
            <HostColorSquare color={item.accentColor} />
            {showReachability && <ReachabilityDot check={item.check} checking={checking} />}
          </div>
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-xs font-medium text-text-primary break-words">{item.name}</span>
              <span className="rounded border border-border px-1.5 py-px text-[9px] uppercase tracking-wide text-text-secondary">
                {item.transport}
              </span>
            </div>
            <code className="block text-[11px] text-text-secondary break-all">{item.url}</code>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-1.5 shrink-0">
          {surface === "browser" ? (
            configureHref && (
              <a
                href={configureHref}
                target="_blank"
                rel="noopener noreferrer"
                className={chipClass}
              >
                Configure host
              </a>
            )
          ) : (
            <button
              type="button"
              className={chipClass}
              onClick={() => {
                setRowError("");
                const configurePromise = canConfigureShellHost()
                  ? configureShellHost(item.id)
                  : useShellHosts
                    ? switchShellHostEntry(item.id)
                    : switchShellServer(item.id);
                void configurePromise.then((ok) => {
                  if (!ok) setRowError("Host switch failed");
                });
              }}
            >
              Configure host
            </button>
          )}
          <CopyValueButton value={item.url} label={`Copy URL for ${item.name}`} />
          {showRemove && !confirmRemove && (
            <button
              type="button"
              disabled={busy || updatingUrl}
              className={chipClass}
              onClick={() => {
                if (surface === "shell" && !canDirectShellRemove) {
                  void executeRemove();
                } else {
                  setConfirmRemove(true);
                }
              }}
            >
              Remove
            </button>
          )}
        </div>
      </div>

      {confirmRemove && (
        <div className="flex flex-wrap items-center gap-2 pt-1 text-xs">
          <span className="text-text-secondary">Remove {item.name}?</span>
          <button
            type="button"
            disabled={busy}
            onClick={() => setConfirmRemove(false)}
            className={controlClass({ variant: "confirm", className: "px-2.5 text-xs" })}
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => void executeRemove()}
            className={controlClass({ variant: "confirm", danger: true, className: "px-2.5 text-xs" })}
          >
            {busy ? "Removing…" : "Confirm remove"}
          </button>
        </div>
      )}

      {driftCanonicalUrl && (
        <div
          data-testid={`host-drift-${item.name}`}
          className="flex flex-wrap items-center gap-2 text-[10px] text-signal-yellow break-all"
        >
          <span>
            Canonical URL: <code>{driftCanonicalUrl}</code>
          </span>
          {canUseDriftUrl && (
            <button
              type="button"
              disabled={updatingUrl || busy}
              onClick={() => void executeUseDriftUrl(driftCanonicalUrl)}
              className={chipClass}
            >
              {updatingUrl ? "Updating…" : "Use this URL"}
            </button>
          )}
        </div>
      )}
      {item.readOnly && (
        <p data-testid={`host-readonly-${item.name}`} className="text-[10px] text-text-secondary">
          Remove with: <code>{`rk remote remove ${item.name}`}</code>
        </p>
      )}
      <TextSettingError error={rowError} />
    </div>
  );
}

export function SettingsRemoteOtherHosts({
  scope,
  surface,
  hosts,
  loading,
  listError,
  checking,
  canCheckReachability,
  canAddViaSsh = false,
  onCheckAll,
  onAddedBrowserHost,
  onUpdatedBrowserHost,
  onRemovedBrowserHost,
  onShellHostsRefresh,
}: SettingsRemoteOtherHostsProps) {
  const [openForm, setOpenForm] = useState<"none" | "url" | "ssh">("none");
  const [addWarning, setAddWarning] = useState("");
  const showReachability = canCheckReachability ?? surface === "browser";

  return (
    <SettingsTopic label="Other hosts" anchor={SETTINGS_PLACES.remoteOtherHosts}>
      <ScopeRow scope={scope} className="py-2.5 space-y-2.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-[10px] text-text-secondary">
            {surface === "shell"
              ? "Peer HexoKit hosts registered in this app"
              : "Peer HexoKit hosts registered on this host"}
          </p>
          <div className="flex flex-wrap items-center gap-1.5">
            {showReachability && hosts.length > 0 && (
              <button
                type="button"
                disabled={checking}
                onClick={onCheckAll}
                className={chipClass}
              >
                {checking ? "Checking…" : "Check reachability"}
              </button>
            )}
            {openForm === "none" && (
              <>
                <button
                  type="button"
                  onClick={() => {
                    setOpenForm("url");
                    setAddWarning("");
                  }}
                  className={chipClass}
                >
                  + Add host
                </button>
                {canAddViaSsh && (
                  <button
                    type="button"
                    onClick={() => {
                      setOpenForm("ssh");
                      setAddWarning("");
                    }}
                    className={chipClass}
                  >
                    Add via SSH
                  </button>
                )}
              </>
            )}
          </div>
        </div>

        {openForm === "url" && (
          <AddHostForm
            surface={surface}
            onCancel={() => setOpenForm("none")}
            onSavedBrowser={async (warning) => {
              setAddWarning(warning);
              await onAddedBrowserHost(warning);
            }}
            onSavedShell={async (warning) => {
              setAddWarning(warning);
              await onShellHostsRefresh();
            }}
          />
        )}

        {openForm === "ssh" && (
          <AddSshHostForm
            surface={surface}
            onCancel={() => setOpenForm("none")}
            onSavedBrowser={async (warning) => {
              setAddWarning(warning);
              await onAddedBrowserHost(warning);
            }}
            onSavedShell={async (warning) => {
              setAddWarning(warning);
              await onShellHostsRefresh();
            }}
          />
        )}

        {addWarning && (
          <p role="status" className="text-[10px] text-signal-yellow">
            {addWarning}
          </p>
        )}

        {listError && <TextSettingError error={listError} />}

        {loading && hosts.length === 0 ? (
          <p className="text-xs text-text-secondary">Loading hosts…</p>
        ) : hosts.length === 0 ? (
          <p className="text-xs text-text-secondary">No other hosts registered yet.</p>
        ) : (
          <div className="space-y-2">
            {hosts.map((item) => (
              <OtherHostRow
                key={item.id}
                item={item}
                surface={surface}
                checking={checking}
                showReachability={showReachability}
                onRemovedBrowserHost={onRemovedBrowserHost}
                onUpdatedBrowserHost={onUpdatedBrowserHost}
                onShellHostsRefresh={onShellHostsRefresh}
              />
            ))}
          </div>
        )}
      </ScopeRow>
    </SettingsTopic>
  );
}
