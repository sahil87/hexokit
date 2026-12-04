# Coordinator project configuration

Read `./coordinator.yaml` if present, otherwise `~/.config/hexokit/coordinator.yaml`. An absent config starts local ask-mode planning. Treat invalid or ambiguous config as a reason to park the affected operation. Resolve paths relative to the project. Confine records, ledgers, handovers and results to their approved roots, including after symlink resolution. The project file describes intent and can narrow the owner's policy. It cannot designate its own trusted executor, issue grants or name a new trusted authority.

## Startup gates

Observe checks through the owner-provisioned executor on the single dispatch host, independently of the worktree. Record effective features and the reason for each disabled request. Start with every feature false. Keep a feature off unless explicitly requested by the owner, enabled in config and all its gates are verified. Recheck before every effect and retry. The skill can perform local ask-mode planning and prepare private artifacts when no enforcing executor is available.

| Feature | Evidence required in addition to current owner authorization |
|---|---|
| All unattended operations | Live worker-inaccessible grant/revocation store, reliable UTC, single dispatcher, executor and workers checking generations and deduplicating operation IDs, private journal and matching acknowledgment. Verify actual isolation even on a shared host. A writable path outside the repo alone cannot establish trust. |
| smart | Above checks, enumerated reversible choices and append-only decision log. |
| auto | Smart prerequisites, owner-declared eligible choices with named fallback and deadline, elapsed timeout, explicit night policy. |
| deputy | Fenced transfer on the dispatch host, scoped delegation, action-time expiry and revocation, reachable private state, owner escalation and handback. A timer only reminds. |
| automatic_retirement | Journaled handover, verified read-only replacement then single transfer, confirmed first step, identity and positive quiescence including jobs, matching destructive grant. |
| tier3_writes | Verified recipient, guarded literal send and submit at a plain input prompt with no dialog, read-back and matched acknowledgment. Raw tmux alone cannot establish safety through a prompt transition. |
| failover | Per-operation capability probe, exact session identity, refusal persistence, effect reconciliation and an authorized destination for each tier. |
| Paid work (any mode) | Atomic reservation across concurrent consumers, provider-enforced maximum and actual-cost reconciliation. Cap defaults to zero. |

Check worker machine references, unique worker/ledger names, valid IANA zone, real calendar instants and increasing context thresholds. Use percentage of the current context window. Use the owner's zone to display working hours; reject ambiguous conversions. Use explicit UTC expiry for grants and mode switches. The records and `standing_oks` contain only references. Owner-supplied rules can further narrow operations. A suggested ledger enters config only after owner approval.

## Example

```yaml
owner: {name: owner, timezone: Etc/UTC, working_hours: "09:00-17:00"}
autonomy: {default: ask, auto_timeout: 30m, night: ask}
features: {smart: false, auto: false, deputy: false, automatic_retirement: false, tier3_writes: false, failover: false}
machines:
  desk: {reach: local, sleeps: true}
  build-1: {reach: ssh, host: build-1, always_on: true}
workers:
  - {name: builder-a, machine: build-1, server: work, target: "=work:builder-a", agent: builder, role: builder}
  - {name: reviewer-a, machine: build-1, server: work, target: "=work:reviewer-a", agent: reviewer, role: reviewer}
results: {branch: coordination, dir: results/}
records_dir: .coordinator/
ledgers:
  - {file: DEFERRED.md, purpose: "track deferred gaps", fields: [item, reason], writer: lead, closes_when: "follow-up verified", retired: false}
protected_branches: [main]
standing_oks: []
budgets: {usage_priority_at: "80%", paid_cap_usd: 0}
reviews: {round_limit: 3}
context: {handover_at: "70%", stop_new_at: "85%"}
```

## JSON Schema for YAML decoded to JSON

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "owner": {
      "type": "object", "additionalProperties": false, "required": ["name", "timezone", "working_hours"],
      "properties": {
        "name": {"$ref": "#/$defs/text"}, "timezone": {"$ref": "#/$defs/text"},
        "working_hours": {"type": "string", "pattern": "^([01][0-9]|2[0-3]):[0-5][0-9]-([01][0-9]|2[0-3]):[0-5][0-9]$"}
      }
    },
    "autonomy": {
      "type": "object", "additionalProperties": false,
      "properties": {
        "default": {"enum": ["ask", "smart", "auto"], "default": "ask"},
        "night": {"enum": ["ask", "smart", "auto"], "default": "ask"},
        "auto_timeout": {"type": "string", "pattern": "^[1-9][0-9]*(s|m|h)$", "default": "30m"}
      }
    },
    "features": {
      "type": "object", "additionalProperties": false,
      "properties": {
        "smart": {"$ref": "#/$defs/switch"}, "auto": {"$ref": "#/$defs/switch"},
        "deputy": {"$ref": "#/$defs/switch"}, "automatic_retirement": {"$ref": "#/$defs/switch"},
        "tier3_writes": {"$ref": "#/$defs/switch"}, "failover": {"$ref": "#/$defs/switch"}
      }
    },
    "machines": {
      "type": "object", "additionalProperties": {
        "type": "object", "required": ["reach"], "additionalProperties": false,
        "properties": {
          "reach": {"enum": ["local", "ssh"]}, "host": {"$ref": "#/$defs/text"},
          "sleeps": {"type": "boolean"}, "always_on": {"type": "boolean"}
        },
        "if": {"properties": {"reach": {"const": "ssh"}}}, "then": {"required": ["host"]}
      }
    },
    "workers": {
      "type": "array", "items": {
        "type": "object", "additionalProperties": false, "required": ["name", "machine", "target", "agent", "role"],
        "properties": {
          "name": {"$ref": "#/$defs/text"}, "machine": {"$ref": "#/$defs/text"}, "server": {"$ref": "#/$defs/text"},
          "target": {"$ref": "#/$defs/text"}, "agent": {"$ref": "#/$defs/text"}, "role": {"enum": ["builder", "measurer", "reviewer"]}
        }
      }
    },
    "results": {
      "type": "object", "required": ["branch", "dir"], "additionalProperties": false,
      "properties": {"branch": {"$ref": "#/$defs/text"}, "dir": {"$ref": "#/$defs/text"}}
    },
    "records_dir": {"$ref": "#/$defs/text"},
    "ledgers": {
      "type": "array", "items": {
        "type": "object", "additionalProperties": false, "required": ["file", "purpose", "closes_when"],
        "properties": {
          "file": {"type": "string", "pattern": "^[A-Za-z0-9_-]+[.]md$"}, "purpose": {"$ref": "#/$defs/text"},
          "fields": {"$ref": "#/$defs/names"}, "writer": {"$ref": "#/$defs/text"}, "closes_when": {"$ref": "#/$defs/text"}, "retired": {"type": "boolean"}
        }
      }
    },
    "protected_branches": {"$ref": "#/$defs/names"}, "standing_oks": {"$ref": "#/$defs/names"},
    "budgets": {
      "type": "object", "additionalProperties": false,
      "properties": {"usage_priority_at": {"$ref": "#/$defs/pct"}, "paid_cap_usd": {"type": "number", "minimum": 0, "default": 0}}
    },
    "reviews": {
      "type": "object", "additionalProperties": false, "properties": {"round_limit": {"type": "integer", "minimum": 1, "default": 3}}
    },
    "context": {
      "type": "object", "additionalProperties": false,
      "properties": {"handover_at": {"$ref": "#/$defs/pct"}, "stop_new_at": {"$ref": "#/$defs/pct"}}
    }
  },
  "$defs": {
    "text": {"type": "string", "minLength": 1},
    "names": {"type": "array", "uniqueItems": true, "items": {"$ref": "#/$defs/text"}},
    "switch": {"type": "boolean", "default": false},
    "pct": {"type": "string", "pattern": "^([1-9]?[0-9]|100)%$"}
  }
}
```
