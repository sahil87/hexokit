import { useState, useEffect, useRef, useCallback } from "react";
import { spawnRiff, getRiffPresets, type FabAgentPreset, type RiffPreflight, type RiffPreset, type RiffWhere } from "@/api/client";
import { Dialog } from "@/components/dialog";
import { controlClass } from "@/components/control";
import { INPUT_COARSE, INPUT_FOCUS } from "@/components/controls";
import { LogoSpinner } from "@/components/logo-spinner";
import { finalizeSafeName, toSafeWorktreeName } from "@/lib/names";
import { NO_AGENT_PRESET, rememberRepoAgentPresets } from "@/lib/agent-presets";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";

type SpawnAgentDialogProps = {
  /** The target tmux server — the server that OWNS the target session. Supplied
   *  explicitly (not read from the current route) so the sidebar can spawn into
   *  any listed session on any server (cross-server spawn); the client fns are
   *  per-call server-scoped via `withServer`. */
  server: string;
  /** The target session — the session the user invoked the spawn from. The new
   *  worktree/window is created in this session's repo. */
  session: string;
  /** Navigate to the freshly-spawned window (on the TARGET server). Wired to
   *  app.tsx's cross-server-aware navigation, so it inherits the window-switch
   *  transition when the target IS the current server. */
  onSpawned: (windowId: string) => void;
  onClose: () => void;
};

/** The default gig role — matches the backend's "empty role = session" and the
 *  mockup's `Agent [ session ▾ ]`. Selecting it yields the same launcher as
 *  sending no role at all. */
const DEFAULT_ROLE = "session";

/** The inherit option's label: the group's/workspace's preset when one is set,
 *  else the machine setting. */
function inheritLabel(inherited: RiffPreflight["agentPresetInherited"]): string {
  if (!inherited) return "Default (machine setting)";
  return `${inherited.from === "group" ? "Group" : "Workspace"} default: ${inherited.name}`;
}

function presetOptionLabel(p: FabAgentPreset): string {
  return p.description ? `${p.name} — ${p.description}` : p.name;
}

/**
 * Compact dialog surfacing `rk riff` as a one-action web spawn (260713-sbk1,
 * extended to the full mockup in 260714-q9cg). Fields in mockup order:
 *
 *   Task      — free text, optional (empty = blank agent session)
 *   Riff preset — dropdown, optional (only shown when riff presets are defined)
 *   Where     — radio: new worktree (default) | this checkout
 *   Worktree  — editable name, blank = auto-named; hidden when "this checkout"
 *   Agent     — role dropdown (`gig role ls`), default = "session"; hidden when gig lists none
 *   Agent preset — dropdown: inherit (labelled with the group/workspace default),
 *                  one row per gig preset, `none`; hidden when gig lists none
 *
 * The title carries the target session (`Spawn agent in {session}`). Enter
 * submits from any field. While the synchronous spawn runs it shows an
 * indeterminate worktree → window → agent pipeline label and disables
 * double-submit; a 400/500 renders in-dialog (nothing was created on a 400) and
 * the dialog stays open for correction. On success it closes and navigates to
 * the new window (guarding a falsy best-effort windowId — SSE surfaces the row).
 *
 * Follows the shared dialog patterns (Dialog shell, `text-xs` field
 * labels, disabled-submit styling); the busy state deliberately shows no
 * per-step progression because the endpoint is synchronous and emits no
 * per-step events (intake assumption / plan A-9).
 */
export function SpawnAgentDialog({ server, session, onSpawned, onClose }: SpawnAgentDialogProps) {
  const { openSettings } = useSettingsDialog();
  const [task, setTask] = useState("");
  const [riffPreset, setRiffPreset] = useState("");
  const [riffPresets, setRiffPresets] = useState<RiffPreset[]>([]);
  const [where, setWhere] = useState<RiffWhere>("worktree");
  const [worktreeName, setWorktreeName] = useState("");
  const [role, setRole] = useState(DEFAULT_ROLE);
  const [roles, setRoles] = useState<string[]>([DEFAULT_ROLE]);
  // "" = inherit (nothing sent); any other value is an explicit pick.
  const [agentPreset, setAgentPreset] = useState("");
  const [agentPresets, setAgentPresets] = useState<FabAgentPreset[] | undefined>(undefined);
  const [agentPresetInherited, setAgentPresetInherited] = useState<RiffPreflight["agentPresetInherited"]>(undefined);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const taskRef = useRef<HTMLInputElement>(null);
  // Guards against a stale async setState after unmount (the dialog closes on
  // success/Escape while a fetch or spawn may still be in flight).
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  // Fetch riff presets + roles on open — best-effort.
  //
  // The role list is gig's (`gig role ls`): when gig is missing or fails the
  // backend returns `roles: []`. We mirror the response verbatim so an empty
  // list HIDES the Agent Role field (nothing to choose between).
  //
  // The preflight-FAILURE branch is different: on a rejected fetch gig's
  // availability is unknown, so we keep the default role (field shown) rather
  // than hide it, still allowing a task-only spawn.
  useEffect(() => {
    if (!server || !session) return;
    let cancelled = false;
    getRiffPresets(server, session)
      .then((data) => {
        if (cancelled) return;
        setRiffPresets(data.riffPresets);
        setRoles(data.roles);
        setAgentPresets(data.agentPresets);
        // The group card judges its stored preset against this repo-scoped list.
        rememberRepoAgentPresets(server, session, data.agentPresets);
        setAgentPresetInherited(data.agentPresetInherited);
      })
      .catch(() => {
        if (!cancelled) {
          setRiffPresets([]);
          setRoles([DEFAULT_ROLE]);
          setAgentPresets(undefined);
          setAgentPresetInherited(undefined);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [server, session]);

  useEffect(() => {
    taskRef.current?.focus();
  }, []);

  const handleSubmit = useCallback(() => {
    if (busy) return;
    if (!server || !session) {
      setError("No target group — open a terminal tab first.");
      return;
    }
    setBusy(true);
    setError("");
    spawnRiff(server, session, {
      task: task.trim() || undefined,
      riffPreset: riffPreset || undefined,
      where,
      // Worktree name only applies to worktree mode; the backend rejects it with
      // checkout, so drop it there. Commit-time finalize trims the trailing
      // separator the live transform keeps visible while typing.
      worktreeName: where === "worktree" ? finalizeSafeName(worktreeName.trim()) || undefined : undefined,
      // The role is sent ONLY when the Agent Role field is shown (gig listed
      // roles). When the field is hidden `role` is omitted entirely.
      role: roles.length > 0 ? role : undefined,
      // Only an explicit pick is sent; inherit leaves the ladder to the backend.
      agentPreset: agentPresets && agentPreset ? agentPreset : undefined,
    })
      .then((res) => {
        if (!mountedRef.current) return;
        onClose();
        // windowId is best-effort — the backend returns "" when its
        // display-message window-id resolve fails. Navigating with an empty id
        // would land on a junk /$server/@ URL, so close without navigating and
        // let the SSE stream surface the new row instead.
        if (res.windowId) onSpawned(res.windowId);
      })
      .catch((err: Error) => {
        if (!mountedRef.current) return;
        setBusy(false);
        setError(err.message || "Failed to spawn agent");
      });
  }, [busy, server, session, task, riffPreset, where, worktreeName, role, roles, agentPreset, agentPresets, onClose, onSpawned]);

  function handleKeyDown(e: React.KeyboardEvent) {
    if (e.key === "Enter") {
      e.preventDefault();
      handleSubmit();
    }
  }

  return (
    <Dialog title={`Spawn agent in ${session}`} onClose={onClose}>
      {/* Task */}
      <div className="mb-3">
        <p className="text-xs text-text-secondary mb-1.5">Task (optional):</p>
        <input
          ref={taskRef}
          type="text"
          value={task}
          onChange={(e) => {
            setTask(e.target.value);
            setError("");
          }}
          onKeyDown={handleKeyDown}
          disabled={busy}
          aria-label="Task"
          placeholder="What should the agent do? (blank = plain shell)"
          className={`w-full bg-transparent text-text-primary p-2 border border-border rounded ${INPUT_FOCUS} ${INPUT_COARSE} placeholder:text-text-secondary disabled:opacity-40`}
        />
      </div>

      {/* Riff preset — hidden only when the preflight fetch failed; a live backend
          always returns the riff_presets built-ins. */}
      {riffPresets.length > 0 && (
        <div className="mb-3">
          <p className="text-xs text-text-secondary mb-1.5">Riff preset (optional):</p>
          <select
            value={riffPreset}
            onChange={(e) => setRiffPreset(e.target.value)}
            onKeyDown={handleKeyDown}
            disabled={busy}
            aria-label="Riff preset"
            className="w-full bg-bg-primary text-text-primary p-2 border border-border rounded outline-none disabled:opacity-50"
          >
            <option value="">None</option>
            {riffPresets.map((p) => (
              <option key={p.name} value={p.name}>
                {p.name}
                {p.layout ? ` — ${p.layout}` : ""}
                {p.paneCount > 0 ? ` (${p.paneCount} pane${p.paneCount === 1 ? "" : "s"})` : ""}
              </option>
            ))}
          </select>
        </div>
      )}

      {/* Where — isolation choice (new worktree vs. this checkout). */}
      <div className="mb-3">
        <p className="text-xs text-text-secondary mb-1.5">Where:</p>
        <div role="radiogroup" aria-label="Where" className="flex gap-4">
          <label className="flex items-center gap-1.5 cursor-pointer">
            <input
              type="radio"
              name="riff-where"
              value="worktree"
              checked={where === "worktree"}
              onChange={() => setWhere("worktree")}
              onKeyDown={handleKeyDown}
              disabled={busy}
              className="accent-accent-green disabled:opacity-50"
            />
            <span className="text-text-primary">new worktree</span>
          </label>
          <label className="flex items-center gap-1.5 cursor-pointer">
            <input
              type="radio"
              name="riff-where"
              value="checkout"
              checked={where === "checkout"}
              onChange={() => setWhere("checkout")}
              onKeyDown={handleKeyDown}
              disabled={busy}
              className="accent-accent-green disabled:opacity-50"
            />
            <span className="text-text-primary">this checkout</span>
          </label>
        </div>
      </div>

      {/* Worktree name — worktree mode only (no meaning for "this checkout"). */}
      {where === "worktree" && (
        <div className="mb-3">
          <p className="text-xs text-text-secondary mb-1.5">Worktree Name (optional):</p>
          <input
            type="text"
            value={worktreeName}
            onChange={(e) => {
              // Live safe-name conversion (worktree kind — hyphens kept, no
              // leading hyphen, slash converts).
              setWorktreeName(toSafeWorktreeName(e.target.value));
              setError("");
            }}
            onKeyDown={handleKeyDown}
            disabled={busy}
            aria-label="Worktree name"
            placeholder="auto-named (e.g. swift-fox)"
            className={`w-full bg-transparent text-text-primary p-2 border border-border rounded ${INPUT_FOCUS} ${INPUT_COARSE} placeholder:text-text-secondary disabled:opacity-40`}
          />
        </div>
      )}

      {/* Agent — the gig role the launcher resolves. Shown only when gig lists
          roles; with gig missing the backend returns roles:[] and the field is
          hidden entirely — no label, no hint, no disabled control. */}
      {roles.length > 0 && (
        <div className="mb-3">
          <p className="text-xs text-text-secondary mb-1.5">Agent Role:</p>
          <select
            value={role}
            onChange={(e) => setRole(e.target.value)}
            onKeyDown={handleKeyDown}
            disabled={busy}
            aria-label="Agent role"
            className="w-full bg-bg-primary text-text-primary p-2 border border-border rounded outline-none disabled:opacity-50"
          >
            {roles.map((r) => (
              <option key={r} value={r}>
                {r}
              </option>
            ))}
          </select>
        </div>
      )}

      {/* Agent preset — hidden when no presets are listed (gig missing / failure). */}
      {agentPresets && (
        <div className="mb-3">
          <div className="mb-1.5 flex items-center gap-2">
            <p className="text-xs text-text-secondary">Agent preset:</p>
            <button
              type="button"
              onClick={() => {
                const name = agentPreset && agentPreset !== NO_AGENT_PRESET
                  ? agentPreset
                  : agentPresetInherited?.name;
                onClose();
                openSettings(name
                  ? { tab: "agents", section: "presets", item: name }
                  : { tab: "agents", section: "presets" });
              }}
              className="ml-auto text-[11px] text-accent hover:underline"
            >
              Edit presets
            </button>
          </div>
          <select
            value={agentPreset}
            onChange={(e) => setAgentPreset(e.target.value)}
            onKeyDown={handleKeyDown}
            disabled={busy}
            aria-label="Agent preset"
            className="w-full bg-bg-primary text-text-primary p-2 border border-border rounded outline-none disabled:opacity-50"
          >
            <option value="">{inheritLabel(agentPresetInherited)}</option>
            {agentPresets.map((p) => (
              <option key={p.name} value={p.name}>
                {presetOptionLabel(p)}
              </option>
            ))}
            <option value={NO_AGENT_PRESET}>none — no preset, even the machine default</option>
          </select>
        </div>
      )}

      {/* Busy pipeline label — indeterminate (the endpoint is synchronous). */}
      {busy && (
        <p className="text-xs text-text-secondary mb-2 flex items-center gap-2" role="status" aria-live="polite">
          <LogoSpinner size={14} />
          <span>Spawning: worktree → tab → agent…</span>
        </p>
      )}

      {/* Error — rendered in-dialog; nothing was created on a 400. */}
      {error && !busy && <p className="text-xs text-signal-red mb-2">{error}</p>}

      <button
        onClick={handleSubmit}
        disabled={busy}
        className={`w-full ${controlClass({ variant: "wide", disabled: busy })}`}
      >
        {busy ? "Spawning…" : "Spawn"}
      </button>
    </Dialog>
  );
}
