# Agent hook integrations

HexoKit learns what an agent pane is doing from **harness hooks**: small entries written into each agent CLI's native config, which fire `xk agent hook` on lifecycle events. The hook writes two tmux pane options — `@rk_pane_agent_state` (`active|waiting|idle` with a timestamp) and `@rk_pane_agent_session` (the `agent:session-id` identity). Codex also uses bounded, read-only transcript and runtime observations to distinguish human attention from autonomous work.

**gig owns the per-CLI half.** `xk agent setup` asks `gig events install --by hexokit` to place one command for every lifecycle moment of every installed CLI; it no longer carries a table of agent CLIs, their config formats or their native events. Adding a CLI or a vendor event needs a gig update, not a hexokit release. Which native event a CLI reports, where its config lives, and the version its facts were verified against are on gig's [Supported agent CLIs](https://hexokit.com/gig/clis/#lifecycle-events) page (§ Lifecycle events); `gig events status` shows what is installed, current and runnable on this machine.

Every CLI gets the **same installed command** — `xk agent hook` with that CLI's payload facts as flags — so hook *logic* fixes ship with `xk update`. gig builds each entry in the CLI's native config format: a `/bin/sh -c` wrapper that discards output and always exits 0 (OpenCode is the one exception — gig's plugin there spawns the argv directly, with no shell wrapper). Installs are idempotent, preserve your existing configuration and show a summary before writing. Only CLIs gig considers installed are wired.

**Upgrading xk needs no setup.** The installed line calls the xk binary, so new hook behavior arrives with the upgrade. The line carries `--hook-format=N`, which changes only when the line itself does — re-running `xk agent setup` after an ordinary upgrade writes nothing, so Codex does not ask you to re-trust its hooks and no session needs a restart.

**`xk agent teardown`** removes every hook HexoKit installed: gig's (`gig events rm --by hexokit`) and the ones an older `xk` wrote itself under the run-kit mark. It shows what it will remove first and keeps everything else in each file. Machines set up before hooks moved to gig run it once:

```sh
xk agent teardown && xk agent setup
```

Until then the old hooks keep working beside gig's — both write the same state — and `xk agent setup` and `xk doctor` point at teardown. `xk agent setup --uninstall` removes the hooks the same way, plus everything else setup installed.

## What each hook writes

`xk agent hook` maps gig's moments onto hexokit's two pane options:

| Moment (or legacy token) | Writes |
|--------------------------|--------|
| `turn_start`, `tool_start`, `tool_end`, `active` | `@rk_pane_agent_state = active:<epoch>[:<pid>]` |
| `waiting` | `@rk_pane_agent_state = waiting:<epoch>[:<pid>]` |
| `idle`, `session_end` | `@rk_pane_agent_state = idle:<epoch>[:<pid>]` |
| `session_start`, `stamp` | `@rk_pane_agent_session` stamp **plus** the boot `idle` state, unless the SessionStart source is a mid-turn source |

The per-CLI payload facts (the chat-id field, the mid-turn sources, agy's `fullyIdle` idle gate) are written into the installed line as flags, so a hook fire never runs gig. A line written by an older `xk` reads the same facts from the seed cache gig's install left on disk.

`xk doctor`'s `agent hooks` row reads `gig events status`: a stale or dangling hexokit entry fails with a re-run hint, and hooks an older `xk` installed fail naming their count and path, with `xk agent teardown && xk agent setup` as the fix.

## Codex human attention

Automatic approval review stays **active**, with a solid dot and no attention
halo. `PermissionRequest` becomes **waiting** only when the matching transcript's
effective `approvals_reviewer` is `user`; `auto_review` or unknown reviewer
context does not establish a human wait. A known pending question also requires
waiting. Hooks are telemetry: they never approve or deny a command or change
your approval policy.

Questions have their own completion boundaries:

- An accepted `request_user_input_async` with questions stays waiting across
  unrelated tools, ordinary user messages, and turn completion. Canonical replies
  clear only their matching question IDs; unanswered sibling questions remain.
- A nonempty `request_user_input` in Plan mode stays waiting while its tool call
  is unresolved, including across unrelated tools. Its matching result, turn
  completion, or explicit cancellation clears that blocking request.
- Interrupt/session-end hooks clear attention; transcript turn-abort records
  cancel pending questions. Root startup/resume/clear stamps idle, while
  compaction preserves the in-flight state.

For a waiting Codex pane, existing dashboard and mux reads can detect manual
approval resolution **before the resumed command finishes**. They read
`thread/read` from the managed daemon's local Unix control socket and accept
`active` with an explicit empty flag list, or `idle` with no flags, only when a
matching root transcript proves no question is pending. Pending questions retain
attention even if the runtime reports active or idle. This read does not start
a daemon, resume or subscribe to a thread, or write tmux options. It uses the
existing state update path, with no background watcher or client polling.

The runtime summary has no transition timestamp. A state changed by that read
therefore carries epoch `0` (unknown), so elapsed displays and idle scheduling
cannot reuse the permission-wait age. A later native hook supplies its timestamp.

Compatibility limits for the verified 0.164.0 integration:

- Transcript reads use a 64 KiB metadata head and an 8 MiB tail. Only a complete,
  valid root transcript can prove that no question remains. These fields are
  version-sensitive.
- Runtime lookup uses the **HexoKit process's** `CODEX_HOME` (default `~/.codex`),
  not per-pane overrides. One connection shares a 300 ms batch budget, at most
  32 distinct session IDs, a 2 MiB message limit, and a 64-message response-loop
  cap for intervening notifications.
- Standalone `--no-daemon`, a missing/unresponsive/incompatible socket, unknown
  status/flags, absent or mismatched transcript paths, uncertain/incomplete
  context, files over the projection window, or a session outside the bounded
  batch preserve hook state. Approval can remain waiting until a later hook,
  such as `PostToolUse`, in these cases.
- Confirmed `session_meta.source.subagent` sources and mismatched session IDs
  suppress both lifecycle and identity writes. Independent non-subagent roots
  sharing a pane/process are not disambiguated.
- PostToolUse and Interrupt handling require the corresponding entries from
  `xk agent setup` and Codex's `/hooks` trust review. A binary update alone does
  not add those registrations.

Verification includes real isolated Codex automatic-review and manual-approval
exercises. The manual exercise replays the initial hook from the real approval
request; the answer, execution, and runtime reads are real. Async questions and
child ownership use observed payloads and deterministic regressions, without
a fresh live async-dialog or child-overwrite claim. Browser recordings are
labeled **Codex 0.164.0 event replay**. Full results and limitations are in the
[verification record](https://github.com/sahil87/hexokit/pull/1089).

## Honest gaps

- **Copilot CLI — no transcript-backed actions.** On the verified 1.0.78 install, a session's identity does not determine a conversation file: `transcriptPath` rides only the agentStop/preCompact/subagent payloads, and `~/.copilot/session-state/<id>/` holds workspace metadata (workspace.yaml, checkpoints, files, research) with no observed per-session transcript file. Fix tab name uses the agent pane’s visible output when a transcript is unavailable. Actions that require a transcript, such as Annotate tab, remain unavailable for Copilot panes.
- **OpenCode — transcript via export, not a file path.** Sessions have no on-disk transcript file; the adapter runs the native `opencode export --sanitize -- <sessionID>` and materializes the JSON **at request time only** — never on the dashboard's derive tick (the sidebar advertises the capability from a cheap ref+binary probe, and the POST/queue-drain paths revalidate for real). Artifacts land in the user-private `$XDG_STATE_HOME/hexokit/opencode-export/` (0700, symlink-refusing atomic replace, 32 MiB output cap, 15s timeout). Retention is consumer-aware: every returned path stays valid for a one-hour grace window (past-grace artifacts are pruned; when 16 in-grace artifacts are reached a new export is refused instead of evicting a path already handed out) — disposable request-derived data, never authoritative state. An export adds one bounded subprocess to a user-initiated action; that is the price of the path-based transcript contract here.
- **Antigravity CLI — no waiting signal.** gig deliberately does not hook agy's PreToolUse/PostToolUse: their contract answers permission decisions, and telemetry must never emit allow/deny. Permission prompts therefore never flip an agy pane to `waiting`. Which native events each CLI reports — agy's SessionStart and Stop included — is gig's [lifecycle table](https://hexokit.com/gig/clis/#lifecycle-events); Stop only writes `idle` when the payload reports `fullyIdle` (background tasks may still be running otherwise). Hook config reload timing is not documented; assume a new session is required.
- **Gemini CLI** is a bundled node script; the process walk matches it through gig's `host` rule (a `node` ancestor whose first argument is `gemini`). Its `Notification` hook is observability-only — it cannot answer permission prompts, only signal them.
- **Codex** requires its native trust review: after `xk agent setup` writes `hooks.json`, open `codex`, run `/hooks`, and trust the HexoKit entries. Until then they are installed but inactive — by Codex's design, not a HexoKit limitation.

## The shared contract

All providers write the same two pane options. Shared dashboard consumers use
that contract; available lifecycle signals and transcript-backed actions depend
on what each CLI reports (gig's Supported agent CLIs page) and the gaps above:

```text
@rk_pane_agent_session = <provider>:<session-ref>
@rk_pane_agent_state   = <active|waiting|idle>:<epoch>[:<agent-pid>]
```

State on a pane whose agent process died is reconciled away at read time (PID liveness for pid-carrying values; a plain-shell pane never reports an agent), so a crashed or killed agent never leaves a live-looking row. Distinct subagent events are not hooked. Codex also filters ordinary events with a confirmed subagent transcript source, and OpenCode's plugin resolves every event's session through the SDK and ignores any with a `parentID`. The Codex independent-root limitation is described above. A mid-turn compaction does not stamp idle.

Hooks fire for sessions launched by hand in any shell — the integration does not depend on HexoKit owning the launch (`xk riff`-spawned agents are simply the common case).
