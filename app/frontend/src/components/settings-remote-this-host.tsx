import { useState } from "react";
import {
  postTailscaleLogout,
  postTailscaleRename,
  postTailscaleRetry,
  safeHttpUrl,
  type HostListEntry,
} from "@/api/client";
import { controlClass } from "@/components/control";
import { INPUT_COARSE, INPUT_FOCUS } from "@/components/controls";
import { SETTINGS_TOGGLE_BASE, settingsButtonClass } from "@/components/settings-controls";
import { BoolToggle, CopyValueButton } from "@/components/settings-all-panel";
import type { SettingsRegistry } from "@/components/settings-registry-seam";
import { ScopeRow } from "@/components/settings-scope-mark";
import {
  PreferenceRow,
  SettingsTopic,
  TextSetting,
  TextSettingError,
  textSettingInputClass,
  useTextSettingDraft,
} from "@/components/text-setting-core";
import { SETTINGS_PLACES } from "@/lib/settings-address";
import { expectShellTailscaleRename, isShell, type ShellServer } from "@/lib/shell";
import { hostReach } from "@/lib/shell-strip";
import type { TailscaleSignal } from "@/lib/tailscale-signal";

const ADMIN_MACHINES_URL = "https://login.tailscale.com/admin/machines";
const chipClass = settingsButtonClass;

export type RemoteRegistrySlice = Pick<SettingsRegistry, "entries" | "settingValue" | "commitSetting"> & {
  syncEntryValue?: (key: string, value: unknown) => void;
};

export interface SettingsRemoteThisHostProps {
  hostName: string;
  rawHostname?: string;
  status: TailscaleSignal;
  registry: RemoteRegistrySlice;
  onStatusUpdate: (next: TailscaleSignal) => void;
  onRequestRenameSelf?: () => void;
  showPeers: boolean;
  remotePeers: HostListEntry[];
  peersLoading: boolean;
  peersError: string;
  shareCandidates: ShellServer[];
  onRemovePeer: (name: string) => Promise<void>;
  onSharePeer: (server: ShellServer) => Promise<void>;
}

type StepPhase = "done" | "active" | "pending" | "error";

function computeStepPhases(status: TailscaleSignal): [StepPhase, StepPhase, StepPhase] {
  switch (status.state) {
    case "off":
      return ["pending", "pending", "pending"];
    case "starting":
    case "needs_login":
      return ["active", "pending", "pending"];
    case "needs_approval":
    case "tailnet_lock":
      return ["done", "active", "pending"];
    case "waiting_cert":
      return ["done", "done", "active"];
    case "ready":
      return ["done", "done", "done"];
    case "error":
      if (status.fqdn || status.tailnet) return ["done", "done", "error"];
      if (status.account) return ["done", "error", "pending"];
      return ["error", "pending", "pending"];
  }
}

const STEP_LABELS = ["1. Signed in", "2. Joined tailnet", "3. HTTPS cert ready"] as const;

function stepDotClass(phase: StepPhase): string {
  switch (phase) {
    case "done":
      return "bg-accent-green";
    case "active":
      return "bg-signal-yellow";
    case "error":
      return "bg-signal-red";
    case "pending":
      return "bg-text-secondary/40";
  }
}

function TailscaleProgressStrip({ status }: { status: TailscaleSignal }) {
  const phases = computeStepPhases(status);
  return (
    <div
      data-testid="tailscale-progress-strip"
      data-state={status.state}
      className="my-2 rounded border border-border bg-bg-card px-3 py-2 space-y-1.5"
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
        {STEP_LABELS.map((label, idx) => (
          <span key={label} className="inline-flex items-center gap-1.5 text-xs text-text-primary">
            <span aria-hidden="true" className={`inline-block h-2 w-2 rounded-full ${stepDotClass(phases[idx])}`} />
            <span>{label}</span>
          </span>
        ))}
      </div>
      {status.state === "waiting_cert" && (
        <p className="text-[10px] text-text-secondary">Provisioning HTTPS certificate…</p>
      )}
      {status.state === "ready" && (status.account || status.tailnet) && (
        <p className="text-[10px] text-text-secondary break-words">
          {[status.account, status.tailnet].filter(Boolean).join(" · ")}
        </p>
      )}
      {status.canonicalUrl !== "" && (
        <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
          <code data-testid="remote-canonical-url" className="min-w-0 break-all text-xs text-text-primary">
            {status.canonicalUrl}
          </code>
          <CopyValueButton value={status.canonicalUrl} label="Copy canonical URL" />
        </div>
      )}
      {status.hostnameSuffixed && status.assignedHostname && (
        <p data-testid="tailscale-strip-suffixed" className="text-[10px] text-signal-yellow">
          Node name collided: assigned <code className="text-text-primary">{status.assignedHostname}</code> (change
          under Advanced Tailscale → Tailnet node name).
        </p>
      )}
    </div>
  );
}

function TailscaleStateActionCard({
  status,
  onStatusUpdate,
}: {
  status: TailscaleSignal;
  onStatusUpdate: (next: TailscaleSignal) => void;
}) {
  const [retrying, setRetrying] = useState(false);
  const [retryError, setRetryError] = useState("");
  const authUrl = safeHttpUrl(status.authUrl);
  const docsUrl = safeHttpUrl(status.docsUrl);

  if (status.state === "needs_login" && authUrl) {
    return (
      <ScopeRow scope="host" className="py-1">
        <div data-testid="tailscale-login-card" className="my-2 rounded border border-border bg-bg-card p-3 space-y-2">
          <p className="text-xs text-text-primary">Sign in to connect this node to your tailnet.</p>
          <div className="flex flex-wrap items-center gap-2">
            <a href={authUrl} target="_blank" rel="noopener noreferrer" className={chipClass}>
              Sign in to Tailscale ↗
            </a>
            <CopyValueButton value={authUrl} label="Copy sign-in URL" />
          </div>
        </div>
      </ScopeRow>
    );
  }

  if (status.state === "needs_approval") {
    return (
      <ScopeRow scope="host" className="py-1">
        <div data-testid="tailscale-approval-card" className="my-2 rounded border border-border bg-bg-card p-3 space-y-2">
          <p className="text-xs text-text-primary">This tailnet requires admin device approval before joining.</p>
          <a href={docsUrl ?? ADMIN_MACHINES_URL} target="_blank" rel="noopener noreferrer" className={chipClass}>
            Open admin machines ↗
          </a>
        </div>
      </ScopeRow>
    );
  }

  if (status.state === "tailnet_lock") {
    return (
      <ScopeRow scope="host" className="py-1">
        <div data-testid="tailscale-lock-card" className="my-2 rounded border border-border bg-bg-card p-3 space-y-2">
          <p className="text-xs text-text-primary">Tailnet Lock requires signing this node from a trusted device.</p>
          {status.lockCommand && (
            <div className="flex flex-wrap items-start gap-2">
              <code data-testid="tailscale-lock-command" className="min-w-0 break-all text-xs text-text-primary pt-1">
                {status.lockCommand}
              </code>
              <CopyValueButton value={status.lockCommand} label="Copy lock command" />
            </div>
          )}
          {status.hint && <p className="text-[10px] text-text-secondary">{status.hint}</p>}
        </div>
      </ScopeRow>
    );
  }

  if (status.state === "error") {
    return (
      <ScopeRow scope="host" className="py-1">
        <div
          role="alert"
          data-testid="tailscale-error-card"
          className="my-2 rounded border border-signal-red bg-bg-card p-3 space-y-2"
        >
          <p className="text-xs text-signal-red break-words">{status.error || "Tailscale encountered an error."}</p>
          {status.hint && <p className="text-[10px] text-text-secondary break-words">{status.hint}</p>}
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              className={chipClass}
              disabled={retrying}
              onClick={() => {
                setRetrying(true);
                setRetryError("");
                void postTailscaleRetry()
                  .then((next) => onStatusUpdate(next))
                  .catch((err: unknown) =>
                    setRetryError(err instanceof Error && err.message ? err.message : "Retry failed"),
                  )
                  .finally(() => setRetrying(false));
              }}
            >
              {retrying ? "Retrying…" : "Retry"}
            </button>
            {docsUrl && (
              <a href={docsUrl} target="_blank" rel="noopener noreferrer" className={chipClass}>
                Open docs ↗
              </a>
            )}
          </div>
          <TextSettingError error={retryError} />
        </div>
      </ScopeRow>
    );
  }

  return null;
}

function TailscaleHostnameRow({
  hostName,
  status,
  registry,
  onStatusUpdate,
}: {
  hostName: string;
  status: TailscaleSignal;
  registry: RemoteRegistrySlice;
  onStatusUpdate: (next: TailscaleSignal) => void;
}) {
  const regHostname = registry.settingValue("tailscale.hostname");
  const value = typeof regHostname === "string" ? regHostname : "";
  const fallbackPlaceholder = hostName ? `hk-${hostName}` : "hk-host";
  const activeNodeName = status.assignedHostname || status.desiredHostname || fallbackPlaceholder;
  const currentEffective = (value || status.desiredHostname || activeNodeName).trim();

  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(currentEffective);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  const inShell = isShell();
  const draftTrim = draft.trim();
  const missingHkPrefix = draftTrim !== "" && !draftTrim.toLowerCase().startsWith("hk-");
  const canSubmit =
    value !== ""
      ? draftTrim !== value.trim()
      : draftTrim !== "" && draftTrim !== currentEffective;

  const openChange = () => {
    setDraft(currentEffective);
    setError("");
    setEditing(true);
  };

  const handleRename = async () => {
    if (!canSubmit || submitting) return;
    const nextValue = draftTrim === "" ? null : draftTrim;
    const targetNode = draftTrim.toLowerCase();
    const matchesCurrent =
      targetNode === status.assignedHostname.trim().toLowerCase() ||
      targetNode === status.desiredHostname.trim().toLowerCase();
    setSubmitting(true);
    setError("");
    try {
      if (inShell && status.tailnet && targetNode !== "" && !matchesCurrent) {
        await expectShellTailscaleRename(`https://${targetNode}.${status.tailnet}`);
      }
      const next = await postTailscaleRename(nextValue);
      onStatusUpdate(next);
      registry.syncEntryValue?.("tailscale.hostname", nextValue);
      setEditing(false);
    } catch (err: unknown) {
      setError(err instanceof Error && err.message ? err.message : "Failed to rename tailnet node");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <PreferenceRow
      label="Tailnet node name"
      sublabel="Changes the *.ts.net URL (not the display name)"
      meta="tailscale.hostname"
      scope="host"
      htmlFor={editing ? "settings-tailscale-hostname" : undefined}
    >
      {!editing ? (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <code data-testid="tailscale-active-node-name" className="text-xs text-text-primary">
              {activeNodeName}
            </code>
            <button type="button" className={chipClass} onClick={openChange}>
              Change…
            </button>
          </div>
          {status.fqdn && (
            <p className="mt-1 text-[10px] text-text-secondary break-all">
              FQDN: <code className="text-text-primary">{status.fqdn}</code>
            </p>
          )}
          {status.hostnameSuffixed && status.assignedHostname && (
            <p data-testid="tailscale-hostname-suffixed" className="mt-1 text-[10px] text-signal-yellow">
              Tailscale assigned <code className="text-text-primary">{status.assignedHostname}</code> because{" "}
              <code>{status.desiredHostname}</code> was already taken on the tailnet.
            </p>
          )}
        </>
      ) : (
        <div
          data-testid="tailscale-rename-panel"
          className="rounded border border-border bg-bg-card p-2.5 space-y-2"
        >
          <input
            id="settings-tailscale-hostname"
            type="text"
            value={draft}
            disabled={submitting}
            onChange={(e) => {
              setDraft(e.target.value);
              setError("");
            }}
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                e.stopPropagation();
                if (!submitting) {
                  setEditing(false);
                  setError("");
                }
              }
            }}
            placeholder={status.desiredHostname || fallbackPlaceholder}
            spellCheck={false}
            autoComplete="off"
            className={`w-full max-w-[420px] bg-bg-inset text-text-primary px-2 py-1 border border-border rounded text-xs ${INPUT_COARSE} ${INPUT_FOCUS} placeholder:text-text-secondary`}
          />
          {missingHkPrefix ? (
            <p data-testid="tailscale-prefix-warning" className="text-[10px] text-signal-yellow">
              <code>{draftTrim}</code> has no <code>hk-</code> prefix — if system <code>tailscaled</code> already uses{" "}
              <code>{draftTrim}</code> on the tailnet, Tailscale will suffix it to <code>{draftTrim}-1</code>.
            </p>
          ) : (
            draftTrim !== "" &&
            status.tailnet && (
              <p className="text-[10px] text-text-secondary break-all">
                New URL will be{" "}
                <code className="text-text-primary">{`https://${draftTrim.toLowerCase()}.${status.tailnet}`}</code>
              </p>
            )
          )}
          <p className="text-[10px] text-text-secondary">
            Changes this host&apos;s HTTPS URL and briefly reconnects active sessions.
            {inShell ? " Desktop Shell will auto-migrate to the new URL." : ""}
          </p>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={!canSubmit || submitting}
              onClick={() => void handleRename()}
              className={controlClass({
                variant: "wide",
                disabled: !canSubmit || submitting,
                className: "px-2.5 text-xs border-accent-green/60 text-accent-green",
              })}
            >
              {submitting ? "Renaming & waiting for cert…" : "Rename & reconnect"}
            </button>
            <button
              type="button"
              disabled={submitting}
              onClick={() => {
                setEditing(false);
                setError("");
              }}
              className={controlClass({
                variant: "confirm",
                className: "px-2.5 text-xs",
              })}
            >
              Cancel
            </button>
          </div>
          <TextSettingError error={error} />
        </div>
      )}
    </PreferenceRow>
  );
}

function TailscaleAccessRow({
  status,
  registry,
}: {
  status: TailscaleSignal;
  registry: RemoteRegistrySlice;
}) {
  const [error, setError] = useState("");
  const regAllow = registry.settingValue("tailscale.allow_tailnet_members");
  const allowMembers = typeof regAllow === "boolean" ? regAllow : status.allowTailnetMembers;

  const pick = (allow: boolean) => {
    setError("");
    void registry.commitSetting("tailscale.allow_tailnet_members", allow).catch((err: unknown) => {
      setError(err instanceof Error && err.message ? err.message : "Failed to save access control");
    });
  };

  const btnClass = (pressed: boolean) =>
    controlClass({
      variant: "toggle",
      base: SETTINGS_TOGGLE_BASE,
      pressed,
    });

  const accessNote = status.tagged
    ? "This node is tagged — Tailscale ACLs govern access regardless of this setting."
    : allowMembers
      ? "Any member or tagged device permitted by your Tailscale ACLs can connect."
      : "Only untagged devices signed in to your Tailscale account can connect. Your own tagged devices require Tailnet ACLs here or tagging this host in Tailscale.";

  return (
    <PreferenceRow
      label="Access control"
      sublabel="Who on your tailnet can open HexoKit"
      meta="tailscale.allow_tailnet_members"
      scope="host"
    >
      <div className="flex flex-wrap gap-1.5" role="group" aria-label="Access control">
        <button type="button" aria-pressed={!allowMembers} className={btnClass(!allowMembers)} onClick={() => pick(false)}>
          Owner only
        </button>
        <button type="button" aria-pressed={allowMembers} className={btnClass(allowMembers)} onClick={() => pick(true)}>
          Tailnet ACLs
        </button>
      </div>
      <p className="mt-1 text-[10px] text-text-secondary">{accessNote}</p>
      <TextSettingError error={error} />
    </PreferenceRow>
  );
}

function TailscaleAdvancedDisclosure({
  hostName,
  enabled,
  status,
  registry,
  onStatusUpdate,
}: {
  hostName: string;
  enabled: boolean;
  status: TailscaleSignal;
  registry: RemoteRegistrySlice;
  onStatusUpdate: (next: TailscaleSignal) => void;
}) {
  const [open, setOpen] = useState(false);
  const [confirmLogout, setConfirmLogout] = useState(false);
  const [logoutBusy, setLogoutBusy] = useState(false);
  const [logoutError, setLogoutError] = useState("");

  const regControlUrl = registry.settingValue("tailscale.control_url");
  const controlUrlValue = typeof regControlUrl === "string" ? regControlUrl : "";
  const { draft, error, handleCommit, onChange, onKeyDown } = useTextSettingDraft(
    controlUrlValue,
    (trimmed) => registry.commitSetting("tailscale.control_url", trimmed === "" ? null : trimmed),
  );
  const canSignOut = enabled || status.account !== "" || status.fqdn !== "";
  const fallbackNode = hostName ? `hk-${hostName}` : "hk-host";
  const activeNodeName = status.assignedHostname || status.desiredHostname || fallbackNode;

  return (
    <>
      <ScopeRow scope="host" className="py-2">
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen((v) => !v)}
          className="text-xs text-text-secondary hover:text-text-primary transition-colors"
        >
          <span>{open ? "▾ Advanced Tailscale" : "▸ Advanced Tailscale"}</span>
          {!open && (
            <span className="ml-2 text-[10px] text-text-secondary">
              (node: {activeNodeName})
            </span>
          )}
        </button>
      </ScopeRow>
      {open && (
        <>
          <TailscaleHostnameRow
            hostName={hostName}
            status={status}
            registry={registry}
            onStatusUpdate={onStatusUpdate}
          />
          <PreferenceRow
            label="Control server URL"
            sublabel="Optional Headscale or self-hosted control plane URL"
            meta="tailscale.control_url"
            scope="host"
            htmlFor="settings-tailscale-control-url"
          >
            <input
              id="settings-tailscale-control-url"
              type="url"
              value={draft}
              onChange={onChange}
              onBlur={handleCommit}
              onKeyDown={onKeyDown}
              placeholder="https://controlplane.tailscale.com"
              spellCheck={false}
              autoComplete="off"
              className={textSettingInputClass}
            />
            <TextSettingError error={error} />
          </PreferenceRow>
          {canSignOut && (
            <PreferenceRow
              label="Sign out"
              sublabel="Disconnect this node and clear stored tsnet keys"
              scope="host"
            >
              {!confirmLogout ? (
                <button type="button" className={chipClass} onClick={() => setConfirmLogout(true)}>
                  Sign out
                </button>
              ) : (
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-xs text-text-primary">Sign out and clear node keys?</span>
                  <button
                    type="button"
                    disabled={logoutBusy}
                    onClick={() => setConfirmLogout(false)}
                    className={controlClass({ variant: "confirm", className: "px-2.5 text-xs" })}
                  >
                    Cancel
                  </button>
                  <button
                    type="button"
                    disabled={logoutBusy}
                    onClick={() => {
                      setLogoutBusy(true);
                      setLogoutError("");
                      void postTailscaleLogout()
                        .then((next) => {
                          onStatusUpdate(next);
                          registry.syncEntryValue?.("tailscale.enabled", false);
                          setConfirmLogout(false);
                        })
                        .catch((err: unknown) =>
                          setLogoutError(err instanceof Error && err.message ? err.message : "Sign out failed"),
                        )
                        .finally(() => setLogoutBusy(false));
                    }}
                    className={controlClass({ variant: "confirm", danger: true, className: "px-2.5 text-xs" })}
                  >
                    {logoutBusy ? "Signing out…" : "Confirm sign out"}
                  </button>
                </div>
              )}
              <TextSettingError error={logoutError} />
            </PreferenceRow>
          )}
        </>
      )}
    </>
  );
}

function RemotePeersSubsection({
  hostName,
  peers,
  loading,
  error,
  shareCandidates,
  onRemovePeer,
  onSharePeer,
}: {
  hostName: string;
  peers: HostListEntry[];
  loading: boolean;
  error: string;
  shareCandidates: ShellServer[];
  onRemovePeer: (name: string) => Promise<void>;
  onSharePeer: (server: ShellServer) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [actionError, setActionError] = useState("");

  const runAction = (key: string, task: () => Promise<void>) => {
    setBusyKey(key);
    setActionError("");
    void task()
      .catch((err: unknown) => setActionError(err instanceof Error && err.message ? err.message : "Action failed"))
      .finally(() => setBusyKey(null));
  };

  return (
    <ScopeRow scope="host" data-testid="remote-host-peers" className="py-2">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="text-xs text-text-secondary hover:text-text-primary transition-colors"
      >
        <span>{open ? `▾ Peer hosts on ${hostName}` : `▸ Peer hosts on ${hostName}`}</span>
        <span className="ml-2 text-[10px] text-text-secondary">({peers.length})</span>
      </button>
      {open && (
        <div className="mt-2 space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-[10px] text-text-secondary">
              Server-to-server MCP peers stored on {hostName}
            </span>
            <button
              type="button"
              className={chipClass}
              aria-expanded={pickerOpen}
              onClick={() => {
                setPickerOpen((v) => !v);
                setActionError("");
              }}
            >
              + Share from this computer
            </button>
          </div>
          {pickerOpen && (
            <div className="rounded border border-border bg-bg-card p-2 space-y-1.5">
              {shareCandidates.length === 0 ? (
                <p className="text-[10px] text-text-secondary">No additional shareable hosts from this computer.</p>
              ) : (
                shareCandidates.map((candidate) => (
                  <div key={candidate.id} className="flex flex-wrap items-center justify-between gap-2 text-xs">
                    <div className="min-w-0">
                      <span className="text-text-primary">{candidate.name}</span>{" "}
                      <code className="text-[10px] text-text-secondary break-all">
                        {hostReach(candidate.url).kind === "local" && candidate.canonicalUrl
                          ? candidate.canonicalUrl
                          : candidate.url}
                      </code>
                    </div>
                    <button
                      type="button"
                      disabled={busyKey === `share:${candidate.id}`}
                      className={chipClass}
                      onClick={() =>
                        runAction(`share:${candidate.id}`, async () => {
                          await onSharePeer(candidate);
                          setPickerOpen(false);
                        })
                      }
                    >
                      {busyKey === `share:${candidate.id}` ? "Sharing…" : "Share"}
                    </button>
                  </div>
                ))
              )}
            </div>
          )}
          {error && <TextSettingError error={error} />}
          {actionError && <TextSettingError error={actionError} />}
          {loading && peers.length === 0 ? (
            <p className="text-[10px] text-text-secondary">Loading peers…</p>
          ) : peers.length === 0 ? (
            <p className="text-[10px] text-text-secondary">No peer hosts configured on {hostName}.</p>
          ) : (
            <ul className="space-y-1">
              {peers.map((peer) => (
                <li
                  key={peer.name}
                  className="flex flex-wrap items-center justify-between gap-2 rounded border border-border/60 px-2.5 py-1.5 text-xs"
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-text-primary">{peer.name}</span>
                      <span className="rounded border border-border px-1 py-px text-[9px] uppercase text-text-secondary">
                        {peer.transport}
                      </span>
                    </div>
                    <code className="block text-[10px] text-text-secondary break-all">{peer.url}</code>
                  </div>
                  <button
                    type="button"
                    disabled={busyKey === `rm:${peer.name}`}
                    className={chipClass}
                    onClick={() => runAction(`rm:${peer.name}`, () => onRemovePeer(peer.name))}
                  >
                    Remove
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </ScopeRow>
  );
}

export function SettingsRemoteThisHost({
  hostName,
  rawHostname,
  status,
  registry,
  onStatusUpdate,
  onRequestRenameSelf,
  showPeers,
  remotePeers,
  peersLoading,
  peersError,
  shareCandidates,
  onRemovePeer,
  onSharePeer,
}: SettingsRemoteThisHostProps) {
  const regEnabled = registry.settingValue("tailscale.enabled");
  const enabled = typeof regEnabled === "boolean" ? regEnabled : status.enabled;
  const showTailscaleControls = enabled || status.state !== "off";
  const sshHostValue = registry.settingValue("ssh_host");
  const sshHost = typeof sshHostValue === "string" ? sshHostValue : "";
  const headingHint = rawHostname && rawHostname !== hostName ? rawHostname : "";
  const offHintNode =
    status.desiredHostname ||
    (hostName ? `hk-${hostName.toLowerCase().replace(/\s+/g, "-")}` : "hk-host");

  return (
    <SettingsTopic
      label={`This host (${hostName})`}
      hint={headingHint}
      anchor={SETTINGS_PLACES.hostsThisHost}
      headerAction={
        onRequestRenameSelf ? (
          <button type="button" onClick={onRequestRenameSelf} className={chipClass}>
            Rename
          </button>
        ) : undefined
      }
    >
      <PreferenceRow
        label="Built-in Tailscale"
        sublabel="Run an embedded Tailscale node inside HexoKit"
        meta="tailscale.enabled"
        scope="host"
        htmlFor="settings-tailscale-enabled"
      >
        <BoolToggle
          id="settings-tailscale-enabled"
          label="Built-in Tailscale"
          on={enabled}
          commit={(on) => registry.commitSetting("tailscale.enabled", on)}
        />
      </PreferenceRow>
      {!enabled && status.hostTailscaleServeUrl !== "" && (
        <ScopeRow scope="host" className="py-2">
          <div
            role="status"
            data-testid="tailscale-coexistence-banner"
            className="rounded border border-border bg-bg-card px-3 py-2 text-xs text-text-secondary"
          >
            Host <code className="text-text-primary">tailscale serve</code> is active at{" "}
            <code className="text-text-primary break-all">{status.hostTailscaleServeUrl}</code>. Enabling built-in
            Tailscale runs a separate <code className="text-text-primary">hk-*</code> node alongside it without modifying
            system <code className="text-text-primary">tailscaled</code>.
          </div>
        </ScopeRow>
      )}
      {!showTailscaleControls && (
        <ScopeRow scope="host" className="py-1">
          <div
            data-testid="tailscale-off-hint"
            className="my-2 rounded border border-border bg-bg-card px-3 py-2 text-[11px] text-text-secondary"
          >
            Built-in Tailscale is off. Turn it on for an automatic HTTPS URL (
            <code className="text-text-primary">{offHintNode}.ts.net</code>) and one-command host linking.
          </div>
        </ScopeRow>
      )}
      {showTailscaleControls && (
        <>
          <ScopeRow scope="host" className="py-1">
            <TailscaleProgressStrip status={status} />
          </ScopeRow>
          <TailscaleStateActionCard status={status} onStatusUpdate={onStatusUpdate} />
          <TailscaleAccessRow status={status} registry={registry} />
          <TailscaleAdvancedDisclosure
            hostName={hostName}
            enabled={enabled}
            status={status}
            registry={registry}
            onStatusUpdate={onStatusUpdate}
          />
        </>
      )}
      {showPeers && (
        <RemotePeersSubsection
          hostName={hostName}
          peers={remotePeers}
          loading={peersLoading}
          error={peersError}
          shareCandidates={shareCandidates}
          onRemovePeer={onRemovePeer}
          onSharePeer={onSharePeer}
        />
      )}
      <TextSetting
        id="settings-ssh-host"
        label="SSH host"
        meta="ssh_host"
        value={sshHost}
        placeholder="alias or user@host"
        hint="Used verbatim in editor deeplinks; empty derives user@hostname"
        anchor={SETTINGS_PLACES.sshHost}
        commit={(trimmed) => registry.commitSetting("ssh_host", trimmed === "" ? null : trimmed)}
      />
    </SettingsTopic>
  );
}
