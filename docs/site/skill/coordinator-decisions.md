# Private scheduling decisions

```text
owner grants one choice → dispatcher queues task → first / later → worker acknowledges
                                      └→ question → owner answer or eligible timed fallback
```

The choice changes the order of unacknowledged assignments in the private queue. In `status`, read `queue_order` for live work, `priorities` for the recorded choices and reversals, and `policy_mode` for the current grant’s policy ceiling. The `mode` and `capabilities` fields reflect unresolved work. A fresh assignment can be ordered directly in smart. Auto becomes available for an existing question when both deadlines are reached on the original boot under live authority. A resolved or reversed question offers no further autonomous choice. Follow the deployment steps in `rk skill coordinator`.

## Owner opt-in

1. Set the project’s smart/auto switches, default, timeout, night mode, owner timezone and working hours. Review the exact `coordinator.yaml` file on the trusted owner surface and compute its SHA-256 (e.g. `sha256sum coordinator.yaml` on Linux).
2. Add the following optional object to the **body of a new assignment grant**. Replace every placeholder. Its operation ID must equal the exact assignment ID. To authorize smart choices only, omit `fallback` and `deadline`. An altered config requires a new owner-approved grant.
3. Transfer the grant if a deputy will dispatch. Queue the matching assignment. Every choice and retry verifies the still-live grant, assignment, generation, clock and mode. Acknowledged, expired or revoked assignments cannot receive new decisions.

```json
{"decision":{"operation":"queue-1","config_sha256":"<approved SHA-256>","fallback":"later","deadline":"<UTC instant ending in Z>"}}
```

## Requests

Submit one JSON object to the fixed `rk coordinator act` executor using the OS identity named in the deployment. Substitute the assignment's current generation.

| Who | Request | Effect |
|---|---|---|
| Owner | `{"verb":"set-mode","body":{"id":"shift-mode-1","mode":"ask","expires_at":"<UTC instant>"}}` | Temporarily narrows or selects the mode within current live gates. At expiry the configured default returns, subject to the night policy and live grant. |
| Dispatcher | `{"verb":"choose-priority","body":{"id":"queue-1","generation":2,"choice":"first"}}` | In smart or auto, choose first or later for the named private queue item. Ask requires the owner’s choice. |
| Dispatcher | `{"verb":"open-question","body":{"id":"queue-1","generation":2}}` | Parks the choice and starts its elapsed timer. An owner may answer it directly with choose-priority. |
| Dispatcher | `{"verb":"choose-priority","body":{"id":"queue-1","generation":2,"choice":"fallback"}}` | Auto selects the owner's named fallback only after both the UTC deadline and monotonic timeout have elapsed. A reboot invalidates the elapsed timer. Night auto requires explicit night auto in the approved config. |
| Owner | `{"verb":"undo-decision","body":{"id":"queue-1","generation":2}}` | Returns the item to its ordinary queue position and retains the decision and undo in the journal. |

The only choices are `first` and `later` for one assigned item. The executor accepts no free-form action. Record the choice, its reason (owner answer, queue ordering or timed fallback) and the undo request in the next owner update. Keep other questions parked. An ordering decision grants no permission to publish, spend, send terminal input or retire a session.
