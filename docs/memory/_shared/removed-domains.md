---
type: memory
description: "Removal ledger: tombstone rows relocated from generated domain indexes when a memory file retires — each row preserves the retired file's scope, cited to the removing change."
---
# Removed Memory Files

Tombstone rows relocated from domain indexes when a memory file is retired (FKF §3.3's sanctioned removal-record exception). Indexes are regenerated from folder contents; this ledger is where a retired file's index-row scope survives.

From `hexokit/ui/index.md` (removed by 260904-39bp-remove-chat-lens):

| [chat-view](chat-view.md) | The ?view=chat lens frontend: TS mirror of the rk-owned chat schema, pure derivation helpers (dedup/turn-group/tool-pair/pending), the useChatSubscription hook (one guarded compose for mount + reconnect), the read-only ChatView renderer (react-markdown + remark-gfm), the ChatSendForm input wired by AppShell, lens-machinery view state, center heading, connection dot = stream health, WaitingBadge deep-link, and the shared Enter-policy classifier. |

From `run-kit/index.md` (removed by 260904-owue-chat-lens-residual-renames):

| [chat](chat.md) | Renamed to [agent-send](/hexokit/agent-send.md) — the file's scope (the shared pane-typed injection engine behind POST /api/windows/{id}/send and the operator-request routes) lives there under its post-rename identifiers; the internal/transcript provider registry it also covered is since removed entirely — gig's chat client (`gigfacts.ChatPath`/`ChatLocator`) owns transcript resolution now (261207-0upn-chats-launch-from-gig). |

From `hexokit/ui/index.md` (removed by 260911-hcon-cron-surface-consolidation):

| [cron-activity](cron-activity.md) | The cron Activity feed — a timeline merging upcoming fires with recent deliveries around a now-divider (muted/orphaned dimmed, never omitted), mounted on the mobile operator route's ?tab=activity segment and as the desktop console drawer's Activity segment via the ConsoleSegments strip; the pinned operator-staleness banner, the entry detail sheet (mute/pin/delete, Deliver row, optimistic toggles, inline variant), the describeSchedule/describeDeliver helpers, and useCronData on the SSE cadence. | (superseded by [cron-console-tabs](/hexokit/ui/cron-console-tabs.md))

From `hexokit/ui/index.md` (removed by 260912-nynf-quake-terminal-rename):

| Quake terminal pre-rename file | Renamed to [quake-terminal](/hexokit/ui/quake-terminal.md) — the file's scope (the operator chat surface: the rk:quake-terminal event seam with segment-carrying opens, the operator-route no-op toast gate's non-terminal bypass, the ⌘J two-state machine, the Operator Terminal|Operator Tasks|Cron List|Cron Log segment strip, mobile ?from= context + draft seeding, the quake launcher + shared compose lanes, file paste, availability) lives there under its post-rename vocabulary. |

From `run-kit/index.md` (removed by 261214-v4qs-retire-ssh-tunnels-hosts-bootstrap):

| [remote-hosts](remote-hosts.md) | SSH-only remote hosts (`rk remote` CLI, `~/.config/rk/remotes.yaml` v1 store, 3100–3199 tunnel ports, `rk-remotes` tmux session, `HostEntry.remote`, SSH tunnel heal). One-shot SSH bootstrap to built-in Tailscale lives in [hosts](/hexokit/hosts.md) (`rk hosts bootstrap`). |
