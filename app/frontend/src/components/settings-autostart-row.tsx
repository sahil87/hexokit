import { useState } from "react";
import { PreferenceRow, SettingsTopic } from "@/components/text-setting-core";
import { CopyValueButton } from "@/components/settings-all-panel";
import {
  SWITCH_KNOB_OFF,
  SWITCH_KNOB_ON,
  SWITCH_TRACK_OFF,
  SWITCH_TRACK_ON,
} from "@/components/controls";
import { notifyDaemonAutostart, useDaemonAutostart } from "@/hooks/use-daemon-autostart";
import { ApiError, setDaemonAutostart, type DaemonAutostartResponse } from "@/api/client";
import { SETTINGS_PLACES } from "@/lib/settings-address";

export const AUTOSTART_ON_COMMAND = "xk daemon autostart on";
export const AUTOSTART_OFF_COMMAND = "xk daemon autostart off";

const AUTOSTART_TOGGLE_ID = "settings-daemon-autostart-toggle";

/** True when the OS service manager has an active autostart registration
 *  (`on (boot)` on Linux; `login only (not boot)` on macOS). Every Linux
 *  `off…` summary (including lingering off / disabled) reads as off so
 *  flipping the toggle on runs `On()` to register or repair it. */
export function isAutostartEnabled(autostart: DaemonAutostartResponse): boolean {
  return autostart.supported && autostart.summary !== "" && !autostart.summary.startsWith("off");
}

function autostartSublabel(platform: string | undefined): string {
  switch (platform) {
    case "linux":
      return "Start the HexoKit daemon automatically at system boot via systemd (enables lingering for your user). Turning off removes the unit and leaves lingering and the running daemon alone.";
    case "darwin":
      return "Start the HexoKit daemon automatically at login via launchd (on macOS, LaunchAgents start at login only, not before login at boot). Turning off removes the registration and leaves the running daemon alone.";
    default:
      return "Start the HexoKit daemon automatically when the system starts. Turning off removes the registration and leaves the running daemon alone.";
  }
}

function autostartValue(autostart: DaemonAutostartResponse): string {
  if (autostart.supported) return autostart.summary;
  return autostart.error ? `unavailable — ${autostart.error}` : "unavailable";
}

function extractSudoLingerCommand(message: string): string | null {
  const match = message.match(/^\s*(sudo loginctl enable-linger \S+)\s*$/m);
  return match ? match[1] : null;
}

function formatAutostartError(err: unknown): string {
  if (err instanceof ApiError && err.status === 405) {
    return "This host's daemon is too old to toggle autostart from Settings. Update HexoKit or run the command below in a terminal on that host.";
  }
  return err instanceof Error && err.message ? err.message : "Failed to update daemon autostart";
}

function CommandLine({ verb, command }: { verb: string; command: string }) {
  return (
    <div className="flex items-start gap-2">
      <span className="shrink-0 w-14 text-xs text-text-secondary pt-1">{verb}</span>
      <code className="min-w-0 break-all text-xs text-text-primary pt-1">{command}</code>
      <CopyValueButton value={command} label={`Copy ${command}`} />
    </div>
  );
}

/** OS-level daemon autostart toggle backed by GET/POST /api/daemon/autostart.
 *  The OS service manager (systemd on Linux, launchd on macOS) remains the
 *  sole source of truth — there is no config.yaml key. When a non-interactive
 *  Linux enable cannot turn on lingering (or an older daemon rejects POST),
 *  the error and copyable CLI remediation render inline. Hidden when the read
 *  fails (an older daemon without the route). */
export function DaemonAutostartRow() {
  const autostart = useDaemonAutostart();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [failedTarget, setFailedTarget] = useState<boolean | null>(null);

  if (!autostart) return null;

  const platform = autostart.status?.platform;
  const enabled = isAutostartEnabled(autostart);
  const stale = enabled && autostart.status?.stale === true;

  const apply = (nextEnabled: boolean) => {
    if (busy) return;
    setBusy(true);
    setError("");
    setFailedTarget(null);
    setDaemonAutostart(nextEnabled)
      .then((res) => {
        notifyDaemonAutostart(res);
      })
      .catch((err: unknown) => {
        setError(formatAutostartError(err));
        setFailedTarget(nextEnabled);
      })
      .finally(() => setBusy(false));
  };

  const sudoCommand = error ? extractSudoLingerCommand(error) : null;
  const fallbackCommand =
    failedTarget === null ? null : failedTarget ? AUTOSTART_ON_COMMAND : AUTOSTART_OFF_COMMAND;

  return (
    <SettingsTopic label="Daemon">
      <PreferenceRow
        label="Daemon autostart"
        sublabel={autostartSublabel(platform)}
        meta={autostart.status?.name}
        scope="host"
        htmlFor={autostart.supported ? AUTOSTART_TOGGLE_ID : undefined}
        anchor={SETTINGS_PLACES.autostart}
      >
        <div data-testid="settings-daemon-autostart" className="flex flex-col gap-1.5 min-[480px]:pt-0.5">
          {autostart.supported ? (
            <div className="flex items-center gap-2 flex-wrap">
              <button
                type="button"
                id={AUTOSTART_TOGGLE_ID}
                role="switch"
                aria-checked={enabled}
                aria-label="Daemon autostart"
                disabled={busy}
                onClick={() => apply(!enabled)}
                className={`relative w-8 h-[18px] rounded-full border transition-colors disabled:opacity-50 ${
                  enabled ? SWITCH_TRACK_ON : SWITCH_TRACK_OFF
                }`}
              >
                <span
                  aria-hidden="true"
                  className={`absolute top-[2px] w-3 h-3 rounded-full transition-all ${
                    enabled ? `left-[16px] ${SWITCH_KNOB_ON}` : `left-[2px] ${SWITCH_KNOB_OFF}`
                  }`}
                />
              </button>
              <span data-testid="settings-daemon-autostart-state" className="text-xs text-text-primary break-words">
                {autostartValue(autostart)}
              </span>
              {stale && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => apply(true)}
                  className="px-2 py-0.5 border border-border rounded text-[10px] text-text-secondary hover:border-text-secondary hover:text-text-primary transition-colors disabled:opacity-50"
                >
                  Refresh
                </button>
              )}
            </div>
          ) : (
            <p data-testid="settings-daemon-autostart-state" className="text-xs text-text-primary break-words pt-1">
              {autostartValue(autostart)}
            </p>
          )}
          {error && (
            <div className="flex flex-col gap-1.5">
              <p className="text-xs text-signal-red whitespace-pre-line break-words" role="alert">
                {error}
              </p>
              {sudoCommand && <CommandLine verb="Run" command={sudoCommand} />}
              {fallbackCommand && (
                <CommandLine verb={failedTarget ? "Turn on" : "Turn off"} command={fallbackCommand} />
              )}
            </div>
          )}
        </div>
      </PreferenceRow>
    </SettingsTopic>
  );
}
