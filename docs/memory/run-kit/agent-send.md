---
type: memory
description: "Agent-send backend: the transcript registry, adapter guards, Path and FileBackedPath resolution, OpenCode request-time export, and the pane injection engine for agent-targeted sends, operator requests, and PR nudges. Covers cursor-aware composer detection, draft holds, owned readiness probes, confirmed submission, and per-server paste locking."
---
# Agent Send

**Domain**: run-kit

## Overview

`internal/transcript` resolves a window's reconciled `@rk_pane_agent_session =
<provider>:<session-ref>` (from [agent-state](/run-kit/agent-state.md) § Agent
Session Identity) to the conversation it names. Server consumers include the
operator-request handlers (transcript fact pre-derivation via `transcript.Path`,
[operator-actuation](/run-kit/operator-actuation.md)), fork/resume,
closed-resume, and auto-name dispatch. [Agent context](/run-kit/agent-context.md)
uses `FileBackedPath` to attach a local file pointer to a handoff note. The
registry routes on the provider prefix and the transcript read sits behind
the optional `TranscriptLocator`
capability; six providers register adapters (`claude`, `codex`, `gemini`,
`kimi`, `agy`, `opencode` — § per-adapter locators below) while `copilot`
carries identity + lifecycle with NO adapter. A second optional capability,
`ConversationChecker`, gives the derive tick a cheap availability probe where
real resolution is request-priced (`opencode`). The operator facts corpus,
auto-name on idle, and agent-targeted send treat any provider whose transcript
resolves exactly like `claude`; fork/resume stays Claude-gated; no
terminal-scrollback fallback exists. Everything derives from disk at request
time (Constitution II). (nnqu, 260904-bf1l-agent-session-identity-rename)

The mutating half — the agent-send path — is the shared `internal/inject`
engine: rk *types into* the pane exactly as a human typist would — the pane
stays the agent's parent process (Constitution VI) — via a sanitized
named-buffer bracketed paste, a composer ownership check, a composer-popup
guard, positive submit verification, and bounded Enter-only recovery. Daemon
callers include `POST /api/windows/{windowId}/send`
(`api/send.go` — the compose strip's delivery door, plus the selection
broadcast's `target:"agent"` mode) and the operator-request routes
(`api/operator.go`, via `injectIntoPane`). The [PR nudge tracker](/run-kit/pr-nudge.md) also uses `injectIntoPane`. The cron deliverer
(`internal/cron`'s `EngineDeliverer`) uses the engine to send
scheduled fires on its own per-client buffer `rk-cron-send` (see
[cron](/run-kit/cron.md) § EngineDeliverer). The generic
`POST /api/windows/{windowId}/keys` endpoint is a distinct contract, untouched
by the injection path.

## Requirements

### Requirement: Provider registry + `TranscriptLocator` (`adapter.go`)
`adapter.go` SHALL declare one `Adapter` interface — a single `Provider() string`
method (the routing key), with no long-lived per-ref state held between calls —
plus a package-level `map[string]Adapter` registry guarded by a `sync.RWMutex`,
`Register`/`Lookup`, and the `ErrNoAdapter` sentinel. Lookup is by the
`@rk_pane_agent_session` provider prefix; a well-formed but unregistered
provider returns `ErrNoAdapter` (the API layer maps it to a 404-class JSON
error, so presence-gating stays provider-agnostic). Six providers register
adapters, each from its own file's `init()`: `claude`, `codex`, `gemini`,
`kimi`, `agy`, `opencode` (§ per-adapter locators below); `copilot` registers
none — identity + lifecycle only (§ Copilot registers no adapter below). (nnqu)

Beside the core interface, `adapter.go` declares the OPTIONAL `TranscriptLocator`
capability — `TranscriptPath(ref string) (string, error)`, resolving a session
ref to its transcript's absolute on-disk path — plus a package-level
`Path(provider, ref)` convenience that routes through `Lookup` and
type-asserts to the capability, returning `ErrNoAdapter` for an unregistered
provider or one without it. The capability stays OFF the `Adapter` interface so
the interface remains provider-neutral (an identity-only provider — `copilot` —
or a future protocol-based provider has no on-disk transcript), and every
implementing adapter MUST keep its ref-format guard in front of every path
resolution (§ per-adapter locators below). Its consumers are the
operator-request handler's fact pre-derivation
([operator-actuation](/run-kit/operator-actuation.md)), fork/resume,
closed-resume, and auto-name dispatch — the operator facts corpus, auto-name,
and agent-targeted send treat any provider whose transcript resolves exactly
like `claude`, while fork/resume stays Claude-gated and no terminal-scrollback
fallback exists. (260822-fih1, nnqu)

`FileBackedPath(ctx, provider, ref)` shares the registry and ref guards. It
returns `ErrNoAdapter` for locators that materialize an export, including
OpenCode. The caller can stop waiting at its context deadline, even during a
slow filesystem lookup. The `rk context save` caller provides a one-second
deadline. Gemini candidate headers and the Kimi session index use a
nonblocking open and a regular-file check, so a named pipe cannot hold the
lookup waiting for a writer.

A second OPTIONAL capability, `ConversationChecker` —
`ConversationAvailable(ref string) bool` — answers conversation availability
through a CHEAP probe (no subprocess, no unbounded scan) for the derive tick,
where real resolution is request-priced; `opencode` implements it as
well-formed-native-ref + `opencode` binary on PATH, and every provider without
it resolves for real through its bounded lookups. (nnqu)

#### Scenario: Unregistered provider returns the sentinel
- **GIVEN** an agent session ref with an unregistered provider
- **WHEN** the registry is asked for an adapter
- **THEN** `Lookup` returns `ErrNoAdapter`, not a panic or a generic failure.

### Requirement: Claude adapter — locate by UUID glob with a path-traversal guard (`claude.go`)
The Claude adapter SHALL resolve the transcript root as `$CLAUDE_CONFIG_DIR` if
set, else `~/.claude`, and locate the file by glob `{root}/projects/*/<ref>.jsonl`
(the session UUID *is* the filename — no encoded-cwd derivation, robust to
slug-rule drift). **Before ANY filesystem use** the ref MUST match strict UUID
shape (`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`, `uuidRe`)
— this is the path-traversal guard (Constitution I applied to file paths): a value
carrying `/`, `..`, or glob metacharacters can never reach the glob. A non-UUID
ref returns `ErrInvalidRef` before touching disk; a valid UUID with no matching
file returns the distinguishable `ErrTranscriptNotFound`. Multiple matches (a
resumed session copied across cwds) → first match (they name the same session).
The adapter also implements the registry's optional `TranscriptLocator`
capability (§ Provider registry + `TranscriptLocator` above): `TranscriptPath(ref)` delegates to
`locateTranscript`, so the strict UUID guard stays in front of the one path
resolution site reachable through the export (its caller is the
operator-request seam — [operator-actuation](/run-kit/operator-actuation.md)).
(260822-fih1)

#### Scenario: A non-UUID ref is rejected before any filesystem access
- **GIVEN** a ref containing `../`, an absolute path, or glob metacharacters
- **WHEN** the adapter is asked to locate the transcript
- **THEN** it returns `ErrInvalidRef` with no glob/stat/open performed.

### Requirement: Codex adapter — fixed-depth rollout glob, lowercase fold (`codex.go`)
The Codex adapter SHALL resolve the transcript root as `$CODEX_HOME` if set,
else `~/.codex`, guard the ref with a case-insensitive UUID shape check before
any filesystem use, and locate the file by the FIXED-DEPTH glob
`sessions/*/*/*/rollout-*-<ref>.jsonl` with the validated ref folded to
lowercase (Codex writes lowercase-UUID filenames). There is deliberately NO
case-insensitive or whole-history fallback: a miss is bounded and never rescans
all history. (nnqu)

### Requirement: Gemini adapter — prefix-8 glob with full-id verification (`gemini.go`)
The Gemini adapter SHALL use the fixed `~/.gemini` root (no env override), glob
`tmp/*/chats/session-*-<ref[:8]>.jsonl` (the chat filename carries only the
first 8 hex chars of the session id), then verify the full session id against
the candidate file's first record (its `sessionId` field, read under a 1 MiB
bound). A prefix collision without a full-id match returns
`ErrTranscriptNotFound` — never a wrong transcript. (nnqu)

#### Scenario: An 8-char prefix collision never resolves the wrong transcript
- **GIVEN** a candidate chat file whose name matches the ref's first 8 hex
  chars but whose first record carries a different full `sessionId`
- **WHEN** the adapter is asked to locate the transcript
- **THEN** it returns `ErrTranscriptNotFound`.

### Requirement: Kimi adapter — session index honored only under the root (`kimi.go`)
The Kimi adapter SHALL resolve the root as `$KIMI_CODE_HOME` if set, else
`~/.kimi-code`, guard the ref to safe tokens (alphanumerics, `-`, `_` — admits
`session_<uuid>`), and scan `session_index.jsonl` (1 MiB line bound) for the ref's
`sessionDir`, honoring that directory ONLY when it sits under the root's own
`sessions/` tree — a client-influenced path outside the root is never trusted.
The fallback is the bounded glob `sessions/*/<ref>/agents/main/wire.jsonl`.
(nnqu)

### Requirement: agy adapter — deterministic brain-path stat (`agy.go`)
The agy adapter SHALL resolve the deterministic path
`~/.gemini/antigravity-cli/brain/<lowercased-uuid>/.system_generated/logs/transcript.jsonl`
by stat — no scan (verified on the installed 1.1.11). (nnqu)

### Requirement: OpenCode adapter — request-time native export materialization (`opencode.go`)
OpenCode keeps NO on-disk transcript; the adapter SHALL resolve a ref by
running the native `opencode export --sanitize -- <sessionID>` (verified
1.18.25) and materializing the JSON AT REQUEST TIME ONLY — never on the derive
tick. The ref guard `^ses_[0-9a-f]{12}[A-Za-z0-9]{14}$` matches the native
mixed-case id shape, and argv carries the `--` end-of-options separator.
Artifacts land in the user-private `opencode-export/` dir under the `internal/apphome`-resolved state home (`${XDG_STATE_HOME:-~/.local/state}/hexokit/opencode-export/`; dual-read with the legacy `run-kit` home for one release, cold-started by the home migration)
directory (0700; a symlink or foreign-owned dir is refused; too-open perms are
tightened; writes are CreateTemp O_EXCL 0600 siblings committed by atomic
rename — a preplaced symlink target is replaced, never followed; 32 MiB stdout
cap; 15s timeout). Retention is consumer-aware: every returned path stays
valid for a 1-hour grace (exceeding the operator queue's 30-minute TTL, so a
queued request never dangles); past-grace artifacts are pruned on write; and at
the 16-artifact in-grace cap a new materialization is REFUSED with
`errExportCapacity` rather than evicting a path already handed out — the
capacity check counts every in-grace artifact INCLUDING one for the ref being
resolved, so re-resolving an already-exported ref at full capacity is refused
until its grace expires (accepted corner: 16+ distinct sessions within one
hour). The prune-check-write critical section is mutex-serialized. An unknown
session (non-zero export exit or empty output) returns `ErrTranscriptNotFound`;
an oversized export, unsafe directory, or unstartable binary returns a plain
500-class error. The operator facts builder degrades a refusal by omission, so
a rendered prompt never embeds a dangling path. (nnqu)

#### Scenario: A full in-grace cap refuses instead of evicting
- **GIVEN** 16 in-grace export artifacts in `opencode-export/`
- **WHEN** a resolution is requested — including a re-resolution of a ref whose
  artifact is among the 16
- **THEN** it is refused with `errExportCapacity`; no handed-out path is
  evicted, and the facts builder omits the transcript fact.

### Requirement: Copilot registers no adapter — identity + lifecycle only
`copilot` SHALL have no transcript adapter: a session's identity does not
determine a conversation file — `transcriptPath` rides only the
agentStop/preCompact/subagent payloads (none hooked), and
`~/.copilot/session-state/<id>/` holds workspace metadata with no per-session
transcript file (observed evidence on the verified 1.0.78 install). `Lookup`
therefore returns `ErrNoAdapter` for `copilot`, and every presence gate treats
it as identity-only. (nnqu)

## Send Path

The mutating half of the subsystem: one shared injection engine
(`internal/inject`) that types a message into a window's resolved pane, consumed
by daemon endpoints and trackers over the same `agentSendEngine` + `agentSendTmux` adapter pair
(`api/send.go`). The compose strip's `POST /api/windows/{windowId}/send`
(`handleWindowSend`) names an INTENT (`mode`) and resolves the target pane
server-side per request — the client supplies only a windowID + text, never a
pane or session ref. By default the target is the window's **active** pane with
no agent-session requirement; the optional `target:"agent"` body field (the
selection broadcast's and the quake terminal's mode) instead resolves
the window's **agent** pane via the
shared `sessions.ResolveAgentPane` rollup (active-pane-first among
`@rk_pane_agent_session` carriers, else the first carrier) and fails CLOSED with
a `404` ("no agent session for this window") when no pane carries an agent
session — the text is never pasted into a non-agent shell. An unknown `target`
value is a `400`. All four modes use the
engine: `submit`/`insert-line` call `Engine.Send`, `raw` calls `Engine.SendRaw`,
`enter` calls `Engine.PressEnter` — so every send enters the same per-pane
serialization domain and runs the pane-mode guard first (a copy-mode pane would
eat the paste), while probed modes use sanitize → draft guard → paste → probe →
optional Enter → observation/recovery contract and machine-readable 409 mapping
([api-and-sockets](/run-kit/api-and-sockets.md);
[ui/compose-and-bottom-bar](/run-kit/ui/compose-and-bottom-bar.md)) (260830-s7wp,
260904-39bp, 260904-bf1l-agent-session-identity-rename). The operator-request
handlers (`api/operator.go`) deliver rendered
prompts through the SAME engine (`submit:true`) via the shared `injectIntoPane`
adapter into the OPERATOR window's resolved pane — same per-(server,paneID) lock,
shared deadline, sanitize, novelty probe, observation, and recovery — after their
own session resolution and busy gate
([operator-actuation](/run-kit/operator-actuation.md)) (260822-fih1). The
engine's tmux primitives are the pane-targeted `internal/tmux` wrappers (§
Pane-targeted tmux primitives and the injection interface).

**Sender intent.** Dashboard text sends, CLI text sends, and operator chat
use interactive policy. Operator requests and queue drains, auto-name, PR
nudges, cron delivery and session respawn, riff task delivery, and agent
kickoff use `SendOpts{Submit: true, Unattended: true}`. Every probed send
refuses an identified draft. Unattended delivery also holds on an
unrecognized composer. The [operator queue](/run-kit/operator-actuation.md),
[PR nudge tracker](/run-kit/pr-nudge.md), and [cron](/run-kit/cron.md) own
their hold policies. Riff and kickoff report delivery failure and leave
manual delivery available. (lx0f)

**Selection broadcast = a client-side fan-out over `/send`.** The sidebar
selection's bulk prompt broadcast (`Selection: Send prompt to N agents` →
`executeBulkSend` — [ui/sidebar](/run-kit/ui/sidebar.md) § Window-Row
Multi-Select) sends one `sendToWindow(server, windowId, text, "submit", "agent")`
per selected window, **N-sequentially** and continue-on-error, each request
carrying its own `?server=` (a selection may span tmux servers). There is **no
batch endpoint and no batch body**, and every per-request semantic is untouched:
the whole-sequence lock, the shared injection deadline, sanitize pass, novelty
probe, post-Enter observation, and evidence-gated recovery all run per window. A
window with no agent pane returns the fail-closed `404`, which the batch records
as that recipient's failure and steps past rather than aborting the remaining
sends — never a paste+Enter into the window's active shell pane. A probe failure
or submit-unverified outcome surfaces as that window's structured `409` (§
Injection 409 outcomes), recorded the same way. The broadcast's own `200` count
is what the frontend calls **delivered**, and it drives whether the composed
prompt is cleared or retained for a retry. (260808-ebgs, 260904-39bp)

**The quake terminal is the other `target:"agent"` consumer**
([ui/quake-terminal](/run-kit/ui/quake-terminal.md)). Its compose strip
delivers via `sendToWindow(server, operatorWindowId, text, "submit", "agent")`
— one POST per Enter, an in-flight guard against re-send, and a whitespace-trim
floor. Busy semantics are this path's Allow + probe: no client-side busy gate
and no operator-queue interaction (a quake terminal message is a human steer —
[operator-actuation](/run-kit/operator-actuation.md)). The quake terminal's error
contract differs from the broadcast's per-recipient accounting: a structured
`409` (see § Injection 409 outcomes) surfaces INLINE in the quake terminal as an error line between
terminal and compose, never as a toast, and the composed text is preserved in
the input for retry or edit. (260904-qa85-operator-chat-console)

### Requirement: Send endpoint `POST /api/windows/{windowId}/send`
The backend SHALL expose `POST /api/windows/{windowId}/send?server={server}`
(mutation ⇒ POST, Constitution IX), implemented as `handleWindowSend`
(`api/send.go`). The JSON body is `{"text": "<message>", "mode":
"submit"|"insert-line"|"raw"|"enter", "target"?: "agent"}`
(`windowSendRequest`). The client names an INTENT, never a mechanism: `mode`
selects the injection strategy (`submit` = paste + probed Enter; `insert-line` =
insert-without-submit — the text is pasted into the pane's input box but the
final gated Enter is skipped, § Pane-targeted injection sequence; `raw` = raw
paste; `enter` = a bare Enter) and the handler picks the tmux mechanics, so a
caller cannot make verification depend on the shape of the text it sends.
Validation order: `parseWindowID` (`400`) → JSON decode (`400`) → mode allow-list
(`400`) → target allow-list (absent or `"agent"`; anything else `400`) →
`inject.Sanitize(text)` → emptiness check (`400`; `enter` is exempt — it carries
no text). The target pane is then re-resolved server-side (§ Server-resolved
pane) before injecting. Success is `200 {"ok":true}` for every mode. The existing
generic `POST /api/windows/{windowId}/keys` endpoint SHALL be left untouched
(different contract, possible external callers).

#### Scenario: Malformed id or empty text is rejected before any injection
- **GIVEN** a request with a malformed `{windowId}`, an undecodable body, an
  unknown `mode` or `target`, OR a `text` that is empty/whitespace-only (any
  non-`enter` mode)
- **WHEN** `handleWindowSend` runs
- **THEN** it returns `400` with a `writeError` JSON body and performs no tmux
  injection.
- **AND GIVEN** a body carrying no `target` field, **THEN** the default path
  resolves the window's active pane and behavior is mode-for-mode unchanged by
  the field's absence; **AND GIVEN** `target:"agent"` on a window whose panes
  carry no `@rk_pane_agent_session`, **THEN** the response is `404` ("no agent
  session for this window") with zero tmux injection calls.

### Requirement: Send-text sanitization at the handler boundary
`handleWindowSend` SHALL sanitize `body.Text` via the exported pure helper
`inject.Sanitize` (`internal/inject`) immediately after the JSON decode and BEFORE the
whitespace-only emptiness check. `inject.Sanitize` normalizes `\r\n` and lone `\r`
to `\n`, then drops every control rune per `unicode.IsControl` — C0 (U+0000–U+001F),
DEL (U+007F), and the C1 range (U+0080–U+009F, including the single-byte CSI
U+009B) — EXCEPT `\n` and `\t`, which are legitimate message content (multiline
messages and indented code). Ordinary text, non-ASCII runes (accents, emoji), `\n`,
and `\t` pass through unchanged. Because the sanitize runs before the emptiness
check, a message that is entirely control bytes collapses to the empty string and
takes the existing `400` path without touching tmux. Because it runs before pane
resolution and injection, every downstream consumer (`inject.Needle`, the
collapsible-paste detection via `strings.Contains(text, "\n")`, the engine's
set→paste critical section, the echo
probe) operates on the already-sanitized text. The sanitize is caller-side policy
only — the `internal/tmux` wrappers stay byte-faithful (Constitution I).

#### Scenario: ESC and other control bytes stripped; all-control text 400s
- **GIVEN** a send whose text embeds an ESC (`0x1B`) that would form the
  bracketed-paste-end sequence `\x1b[201~`
- **WHEN** `handleWindowSend` sanitizes it
- **THEN** the ESC is stripped (leaving the inert literal `[201~`), so the text
  recorded at `set-buffer` cannot terminate the paste early to inject live
  keystrokes; C0/DEL/C1 controls are likewise removed while `\n`/`\t`/accents/emoji
  survive and `\r\n`/`\r` become `\n`.
- **AND GIVEN** a send whose text is entirely control bytes, **THEN** it collapses
  to empty and the handler returns `400` ("Text cannot be empty") with no
  tmux injection.

### Requirement: Server-resolved pane (never trust a client ref)
The handler SHALL derive the target **pane** server-side from one request-scoped
`FetchSessions` snapshot, per the body's `target`: the default (absent `target`)
resolves the window's ACTIVE pane (`resolveWindowActivePane` via `activePaneID`);
`target:"agent"` resolves the window's AGENT pane (`resolveWindowAgentPane`) via
the shared `sessions.ResolveAgentPane(panes) (provider, ref, paneID)` rollup —
active-pane-first among `@rk_pane_agent_session` carriers, else the first
carrier — the same helper the window-level agent-session-identity rollup
(`rollupAgentSession`) delegates to. Injection targets that `paneID`, NEVER the
window id in the agent case: a window `-t` target routes to the session's
*active* pane, which in a split may not be the agent pane. The client supplies
neither a pane nor a session ref. A `FetchSessions` failure maps to `500`; an
absent window maps to `404` ("window not found") on the default path, and an
absent window OR a window with no agent-session-carrying pane maps to `404`
("no agent session for this window") on the agent path — fail-closed, so a
selection broadcast never lands in a non-agent shell. (260904-39bp,
260904-bf1l-agent-session-identity-rename)

#### Scenario: Injection targets the resolved pane, not the window
- **GIVEN** a window `@N` whose resolved agent pane is `%2` while `%1` is active
- **WHEN** a `target:"agent"` send resolves its target
- **THEN** every injection subprocess targets `%2` (the resolved `PaneID`), never
  `@N`; **AND GIVEN** `FetchSessions` errors → `500`; **AND GIVEN** no
  agent-session-carrying pane → `404` with no injection.

### Requirement: Pane-targeted injection sequence via argv slices

`injectIntoPane` forwards `inject.SendOpts{Submit, Unattended}` to the shared
engine. Each subprocess uses an argv slice against the resolved pane, with
`TMUX` and `TMUX_PANE` removed from the child environment.
[tmux-runner](/run-kit/architecture/tmux-runner.md)

1. Take the pane lock and call `ClearPaneMode` to cancel copy mode if present.
2. Capture the attributed pane tail and cursor geometry. Refuse typed input
   with `DraftPresent` and hold unattended sends with `ComposerUnrecognized`
   when the composer is unrecognized. A renderer's placeholder counts as empty.
3. Under the server's buffer lock, set the sanitized text with
   `set-buffer -b <name> -- <text>` and paste with
   `paste-buffer -d -p -b <name> -t <paneID>`. The `--` delimiter preserves
   leading dashes. Bracketed paste keeps newlines and key-like text literal.
4. Require a fresh echo against the baseline count. With `Submit: false`, the
   send returns once the probe passes and leaves the text staged.
5. Before the first Enter, require the recognized composer to contain the
   entire staged text or an eligible whole-input paste or image chip.
   Unexpected input, or an unattended send whose composer disappears, gives
   `ComposerChanged`. Interactive sends can use the novelty gate on an opaque
   pane. Observe the result after Enter and apply the bounded recovery below.

The dashboard has no agent-state gate or server-side queue. Raw paste and
explicit Enter are separate user-directed modes. They share pane serialization
and the mode guard, and raw paste shares the buffer lock.

#### Scenario: Preserve a draft before paste
- **GIVEN** a recognized composer holding typed text
- **WHEN** a probed send resolves the pane
- **THEN** it returns `DraftPresent` before setting the buffer or sending Enter.
- **AND GIVEN** an opaque composer and an unattended send, **THEN** it returns
  `ComposerUnrecognized` without staging text.

### Requirement: Locate the composer at the live cursor

`tmux.CapturePaneInputCtx` reads cursor row, cursor column, height and width
with the attributed `capture-pane -e` frame in one tmux invocation. It returns
a `PaneCapture` with the viewport start and cursor row in capture coordinates.
`promptscan.ScanComposerAtCursor` uses those positions to select the live
input region and exclude scrollback and dialog controls.

- Claude Code and Copilot use divider-framed input, Kimi uses a boxed prompt,
  and Gemini's recognized forms include a `>` row with two side borders.
  OpenCode uses a heavy left border and bottom rule with its mode/model
  footer outside the input. Copilot dialog controls do not count as input.
- Codex's flush-left `›` can be divider-framed or followed by continuation
  rows. For a filled unframed prompt, the first row without background fill
  ends the input. SGR background state carries across capture rows. The
  input extends through the cursor's editing row within that fill. Without
  a fill, the footer is the trailing nonempty group after the last blank
  row in the indented block. Text above that blank belongs to input. With
  no blank row, all indented continuations belong to input. The cursor can
  extend the input by the adjacent empty editing row above a detected footer.
- A bare `>` with no input or only dim text is opaque. Undimmed text on the
  live bare-`>` cursor row counts as a draft, including a shell continuation.
- The scanner distinguishes dim suggestions and OpenCode's grey placeholder
  from typed text. Matching keeps interior whitespace and compares full input
  across display-cell wrapping and explicit newlines. Readiness keeps the raw
  input rows separately to verify trailing blanks and cursor position.

### Requirement: NOVELTY echo probe (fail-closed), settle + bounded retry
Before Enter the engine SHALL detect a fresh paste echo and, for an identified
composer, verify the full live input. The echo probe counts a short **needle**
(and, when the paste is *collapsible*, the paste-collapse placeholder; and, when
the paste is *imageish*, the image-chip placeholder) in the
pre-paste **baseline** capture, then requires that count to strictly INCREASE in a
post-paste capture. The needle is derived from the LAST non-empty line of the text,
whitespace-stripped (needle and capture share the ONE `stripForProbe`
normalization — ANSI escapes, all whitespace, and every box-drawing /
block-element rune in U+2500–U+259F dropped — so an ~80-col TUI wrap, or a
bordered composer that reflows its own frame around the wrapped text, cannot
split the fragment) and capped to the last
`inject.NeedleMaxLen = 40` runes. `Needle` and `CountOccurrences` share this normalization. Exact composer
checks use the parsed input rows and preserve typed characters. A paste is **collapsible** when it is multiline
OR a single line of at least `inject.CollapseMinRunes = 200` runes — supported
agent TUIs collapse such a paste into a renderer-specific chip in place of echoing
the raw text, so a recognized chip is a valid fresh-echo signal. Recognition is
centralized in `pasteChipRes` — the paste-chip pattern set the facts apply
(`inject.SetScreenPatterns`, from gig's `screen.paste_chips`), one
whitespace-stripped pattern per empirically observed renderer form, each summed
into `CountOccurrences` beside the raw needle: Claude's
`[Pasted text #N +M lines]` (multiline) and suffix-less
`[Pasted text #N]` (long single line) with the `+M lines` suffix optional,
Antigravity's char-count variant `[Pasted text #N 1426 chars]` (the same
pattern's optional digit-run-plus-`chars` alternative), Codex's
`[Pasted Content 1433 chars]` with a ` #K` repeat suffix on an identical repaste,
Kimi's `[paste #1 1426 chars]` (ordinal and count merge into one digit run once
whitespace-stripped), OpenCode's `[Pasted ~1 lines]`, and Gemini's
`[Pasted Text: 1433 chars]` / `[Pasted Text: 20 lines]` with repeats numbered
inside the bracket (gig ports the observed forms verbatim — observed forms and
versions: § Design Decisions; until facts are applied the set is empty, no
fallback). A chip
counts as a successful echo ONLY when the paste is collapsible and ONLY as a
*fresh* occurrence vs baseline — each chip is one occurrence, so identical
character counts on repeats count independently; a short single-line send keeps
exact-needle-only matching, and an unrecognized rendering still fails closed. A paste is **imageish** when the text, whitespace-trimmed, is a single
line ending in an image extension (case-insensitive `.png`/`.jpg`/`.jpeg`/`.gif`/
`.webp` — `isBareImagePath`): the Claude Code TUI renders exactly that paste shape
as an `[Image #N]` chip instead of echoing the path (empirical, CC 2.1.260 — chips
at every length for EXISTING files, beating the paste-collapse chip; `.svg`/`.bmp`,
nonexistent paths, mixed text+path, and multiple newline-separated paths stay raw
text). The image-chip pattern set applied from gig's `screen.image_chips` matches
the whitespace-stripped `[Image #N]` chip, counted
ONLY when the paste is imageish and only as a fresh occurrence vs baseline. The
imageish arm is EITHER-signal — chip-vs-raw depends on filesystem state the engine
cannot see, so a fresh raw-needle echo of an image path also passes; the
attachment-only dashboard send (a bare uploaded-path line) rides this arm.
A short settle (`inject.ProbeSettle = 80ms`)
precedes the first capture, then up to `inject.ProbeAttempts = 8` captures with an
`inject.ProbeGap = 80ms` gap (settle/gap are package **vars** solely so tests can
shrink them). The wall-clock probe ceiling is about 640ms (`80 + 7*80`), shared
with the post-Enter observation tail and bounded recovery under the caller's 4s
deadline; the first successful capture still returns after one settle. The probe
**fails closed**: an empty needle (a last line that strips to empty — e.g. a
pure frame row like `└────┘` — is skipped for the previous non-empty line; a
message made entirely of frame glyphs yields an empty needle and is refused
before touching the buffer). If the count never rises, the engine withholds
Enter and returns `inject.ProbeFailure` (409). Scrolling can move the fresh echo
out of the capture window. A capture or context error after a successful paste
returns `inject.StagedSendFailure` (409). Mode guard, baseline capture,
set-buffer, and paste-buffer command errors use the wrapped-error 500 path.
(260830-s7wp) (ejam)

#### Scenario: A stale chip / common needle already in-frame does not false-pass
- **GIVEN** a baseline capture that ALREADY contains the needle or a paste-collapse
  chip (e.g. a prior send's 409 left its text in the composer, or a short needle
  like `ok`)
- **WHEN** the paste does not add a fresh occurrence (or the pane scrolls)
- **THEN** the count does not strictly increase, so no Enter is sent and the
  response is `409` — the stale occurrence is a floor to beat, not a false positive.
- **AND GIVEN** the text (or, for a collapsible paste, a recognized paste-collapse
  chip) newly appears within the retry budget, **THEN** a submit may proceed
  after the live composer check. A submit returns `200 {"ok":true}` on positive
  submission evidence.


### Requirement: Inspect a newly opened composer popup

On a submit, `popupNewlyOpen` looks below the recognized input for a row that
starts with a popup text from gig's `screen.popups` (codex's
`Press enter to insert`) and requires a strict occurrence increase of the
matched popup text, stripped for the probe, over the baseline. After the first
Enter, the engine waits one `ProbeSettle` and checks a fresh frame. It returns
success on positive submission evidence. A closed popup with the original
staged input still present becomes the baseline for stable-frame
observation. An open popup, foreign input, or a capture failure returns
`SubmitUnverified`. Insert-only leaves the popup available to the human.

### Requirement: Confirm submission with positive evidence

After Enter, the engine observes the pane over `SubmitBackoff`
(`40/80/160/320/640ms`). It confirms delivery when the recognized, occupied
composer becomes empty or shows a placeholder in the same layout, or when
reconciled agent state moves from an observed pre-Enter `idle` or `waiting`
to `active`. A matching echo in the transcript does not affect the composer
check. A different occupied composer stops verification. An unrelated repaint
can be followed by more observations and rules out recovery.

If every frame is identical to the pre-Enter capture and the composer still
contains the exact staged input or observed chip, recovery may send Enter once
more. It uses the first three observation steps for that second Enter. Recovery
never clears or re-pastes. Any remaining ambiguity or fault after the first
acknowledged Enter returns `SubmitUnverified`.

#### Scenario: Repaint without submission evidence
- **GIVEN** an acknowledged Enter and a spinner repaint beside the staged text
- **WHEN** the observation budget ends without affirmative evidence
- **THEN** the engine returns `SubmitUnverified` with no additional Enter.

### Requirement: Injection 409 outcomes remain distinguishable

The HTTP send route maps injection outcomes to structured `409` codes.
The compose strip retains the message on these conflicts.

| Code | Timing and caller guidance |
|---|---|
| `draft_present` | Before paste. Submit or clear the existing draft first. |
| `composer_unrecognized` | Unattended hold before paste. Inspect the pane. |
| `composer_changed` | The pre-Enter composer check fails after paste. Inspect the input before acting. |
| `probe_failure` | The novelty probe cannot establish an echo. The paste may be staged and Enter is withheld. |
| `staged_send_failure` | A post-paste fault precedes the first acknowledged Enter. Inspect the staged text before pressing Enter. |
| `submit_unverified` | Enter was acknowledged and submission could not be confirmed. Inspect the pane before resending. |

`IsComposerHold` recognizes `DraftPresent` and `ComposerUnrecognized`.
Callers can defer those requests without typing on that attempt. The
operator routes expose the same codes for failures that they do not queue.

### Requirement: Per-pane sequence lock and per-server buffer lock

The engine holds a never-evicted mutex for `(server, paneID)` across the
whole sequence, including observation and recovery. `SendRaw` and
`PressEnter` take the same pane lock. Inside that lock, normal and raw pastes
take `lockFor(server, "")` across only set-buffer and paste-buffer. Empty
server labels normalize to `default`. The server lock protects the named
buffer across panes on the same server. Distinct tmux servers proceed
independently. Engines own their own locks and named buffers.

### Requirement: One shared injection deadline (route stays under 5s)
The whole injection sequence — every tmux subprocess plus the probe and submit
backoffs — SHALL run under ONE shared context deadline (`agentSendTotalBudget`,
default `4s`, a package var only so tests can shrink it), derived from the request
context (a client disconnect also cancels the subprocesses). The individual tmux
primitives are the caller's-context `*Ctx` variants that do NOT each impose their
own timeout, keeping the route under the code-review 5s route-blocking rule. The
observation ladder can exit early on affirmative evidence or foreign input.
The second Enter uses the first three steps. `muxCmdTimeout` remains 5s on the CLI path.

#### Scenario: A stalled tmux cannot block the route past the budget
- **GIVEN** a tmux subprocess that stalls
- **WHEN** the shared deadline elapses
- **THEN** the sequence aborts (the ctx cancels every remaining subprocess) rather
  than blocking the route for multiples of 5s.

### Requirement: Pane-targeted tmux primitives and the injection interface
`internal/tmux` SHALL carry the pane-targeted primitives the injection needs:
`SetAgentSendBufferCtx`, bracketed `PasteAgentSendBufferCtx`, raw
`PasteAgentSendBufferRawCtx`, `SendEnterToPaneCtx`, and the `AgentSendBuffer` name
constant (see [tmux-sessions](/run-kit/tmux-sessions.md)), plus the pane-mode
guard trio: `PaneInModeCtx` (reads `#{pane_in_mode}` via `display-message -pt`),
`CancelPaneModeCtx` (`send-keys -t <pane> -X cancel` — `-X` is a send-keys FLAG,
not a key name, so `SendKeysToPane(keys...)` cannot express it and the cancel is
its own primitive), and `ClearPaneModeCtx` — the SINGLE probe-then-cancel
decision site every rk delivery path routes through (a modeless pane issues no
cancel subprocess; one cancel, no re-probe; probe/cancel failures return
wrapped, never fail-open). The generic raw primitive
is `PasteBufferRawCtx(ctx, name, paneID, server)`, issuing
`paste-buffer -d -r -b <name> -t <pane>`: `-r` preserves LF bytes and the absence
of `-p` avoids bracketed-paste markers. `inject.Tmux` SHALL expose the matching
`PasteBufferRaw` method beside `PasteBuffer`, and exactly ONE guard method,
`ClearPaneMode`, which `Engine.Send`, `Engine.SendRaw`, and `Engine.PressEnter`
each invoke as their first pane-touching step. The interface also carries
`PaneSize(ctx, paneID, server)` — a readiness-only geometry read (the readiness
path's once-per-settle floor check, backed by `tmux.PaneSizeCtx`); the engine
never calls it.

`api/router.go`'s `TmuxOps` interface (with `prodTmuxOps` + the test `mockTmuxOps`)
SHALL surface these as `ClearPaneMode` / `SetAgentSendBuffer` / `PasteAgentSendBuffer` /
`PasteAgentSendBufferRaw` / `SendEnterToPane` / `SendKeysToPane` / `CapturePane` so
the handlers are fully testable against the fake. `CapturePane` returns
`tmux.PaneCapture` and `PaneAgentState` supplies reconciled lifecycle state.
`SendKeysToPane` is context-bound. The readiness path uses this primitive for
its owned sentinel cleanup. `SendKeys` remains the separate window-targeted
`/keys` helper. (260830-s7wp)

#### Scenario: The status matrix is exercisable against a fake tmux
- **GIVEN** the handler driven by `mockTmuxOps`
- **WHEN** the test injects capture results / errors per primitive
- **THEN** the full 400/404/409/500/200 matrix, injection order (the pane-mode
  guard ahead of the baseline capture), and
  no-Enter-on-probe-failure are exercisable with no live agent pane.


### Requirement: Readiness protects input ownership

`AwaitReady` reads hook state and the screen. A wall text from gig's
`screen.walls` (claude's login notice) takes precedence. At or above the 80×20 floor, a settled opaque screen can
report `ReadyBySettle` without typing. Unattended `DeliverWhenReady` holds
when it cannot identify the composer. With `ReadyOpts.WaitThroughWalls`,
the wait polls parked or unrecognized unattended frames without typing
until they change or the deadline expires. Server-mode `rk operator -L`
enables this option. A typed draft returns a hold.

Only a recognized empty composer can receive `#rk-ready-probe`. After the
mode guard, a fresh capture must match the settled frame. The probe sends
one Ctrl-U only when the exact sentinel occupies one row and the cursor is
at its display-cell endpoint. Trailing ASCII spaces are renderer padding
only if the pre-paste row demonstrates padding. The post-clear capture
must show the same layout with empty input or a placeholder and the cursor
at the input start. After the paste, a capture that detects a missing pane
returns `ErrGone`. Other capture failures or uncertainty about ownership or
cleanup yield `ErrReadyProbeUnverified`. The wait sends at most one cleanup
key and one sentinel in that attempt. [agent-messaging](/run-kit/agent-messaging.md)

## Design Decisions

### Transcript location is the package's whole surface
**Decision**: `internal/transcript` exposes exactly the provider registry (the
`Provider()`-only `Adapter` interface, `Register`/`Lookup`, `ErrNoAdapter`), the
optional `TranscriptLocator` capability with the package-level
`Path(provider, ref)` and `FileBackedPath(ctx, provider, ref)`, the
`ErrInvalidRef`/`ErrTranscriptNotFound`
sentinels, and the registered adapters' ref guards + bounded locator lookups —
no event schema, conversation type, backfill, or offset tail.
**Why**: the schema/parser/backfill/tail machinery's only consumers were the
chat backfill endpoint and the state-socket chat subscription, both retired with
the chat lens; zero production references remained, and dead code invites drift
while misleading readers of the transcript-resolution path.
**Rejected**: keeping the read machinery against a possible future transcript UI
(unreferenced code misleads; git history preserves it if the need returns).
*Introduced by*: 260904-0mrk-chat-lens-residual-code-trim

### Transcript paths derived, never hook-carried
**Decision**: adapters resolve transcripts from the session ref via bounded
filesystem lookups; codex/gemini hook payloads carry `transcript_path` but the
hook writer ignores it.
**Why**: Constitution X — hooks carry only the underivable; trusting a
client-supplied path is the forbidden direction.
**Rejected**: stamping `transcript_path` into a pane option (contract change;
unavailable on the copilot events hooked).
*Introduced by*: 260908-nnqu-fix-agent-neutral-detection

### OpenCode export refusal over eviction
**Decision**: at the 16-artifact in-grace cap a new materialization is refused
(`errExportCapacity`, degraded by omission in the facts builder) rather than
evicting a path already embedded in a rendered prompt.
**Why**: a handed-out path must stay valid for its full grace (1h > the
operator queue's 30-min TTL).
**Rejected**: newest-N eviction (invalidates handed-out paths); an
authoritative export cache (Constitution II).
*Introduced by*: 260908-nnqu-fix-agent-neutral-detection

### Trim before rename
**Decision**: the Chat Lens residual sweep split into a delete-only trim change
and a separate pure-rename change (the `internal/transcript` package name, the
agent-send cluster, the `"broadcast"` compose surface).
**Why**: each PR stays reviewable against exactly one question — "is everything
deleted consumer-free, and does every stored-layout path still heal?" for the
trim; "is this a pure rename — no behavior change anywhere?" for the renames —
and the renames then operate on the already-shrunken surface.
**Rejected**: one combined trim+rename change (same files, two review questions,
larger diff).
*Introduced by*: 260904-0mrk-chat-lens-residual-code-trim

### Package named for what it resolves; `transcript.Path` de-stutters
**Decision**: the transcript locator lives at `internal/transcript`; the
package-level resolver is `transcript.Path(provider, ref)` while the
`TranscriptLocator` interface keeps its `TranscriptPath(ref)` method.
**Why**: post-trim the package's whole job is "resolve `provider:ref` → the
transcript's on-disk path", and a `chat`-named package kept sending readers to a
removed subsystem; `transcript.TranscriptPath` would stutter (Go naming idiom),
while the interface method reads fine unqualified at its call sites.
**Rejected**: keeping the `chat` package name (names a retired lens);
`TranscriptPath` at package level (stutter); renaming the interface method to
`Path` (`loc.Path(ref)` loses the "transcript path" reading, churns the adapter
for no clarity gain).
*Introduced by*: 260904-owue-chat-lens-residual-renames

### The injection cluster is named agent-send
**Decision**: the injection binding is agent-send end to end —
`tmux.AgentSendBuffer = "rk-agent-send"` with the `*AgentSendBuffer*Ctx`
primitives, the `TmuxOps` seam's `SetAgentSendBuffer`/`PasteAgentSendBuffer`/
`PasteAgentSendBufferRaw`, and `api/send.go`'s `agentSendEngine`/
`agentSendTmux`/`agentSendTotalBudget`.
**Why**: the cluster serves `POST /send`'s `target:"agent"` vocabulary and the
operator-request routes — "chat" described a removed UI, not these mechanics;
the buffer value is transient tmux runtime state (nothing persists it; the CLI
uses per-invocation `rk-send-<pid>` names), so renaming it is contract-free.
**Rejected**: `compose-send` (the operator routes consume the same cluster — it
is not compose-specific); keeping the `rk-chat-send` buffer value under renamed
identifiers (leaves the greppable residue the sweep exists to remove).
*Introduced by*: 260904-owue-chat-lens-residual-renames

### Window-keyed routes, server-resolved ref
**Decision**: The agent-send routes key on `{windowId}` (mirroring every
`/api/windows/{windowId}/*` route, `?server=` query); the backend re-resolves the
reconciled `@rk_pane_agent_session` rollup server-side per request.
**Why**: URLs carry no session UUIDs, and the backend never trusts a
client-supplied ref over the reconciler — the same reconciliation `FetchSessions`
applies.
**Rejected**: Ref-in-URL (stale/spoofable).
*Introduced by*: `260714-pmfh-chat-read-backend`

### Tmux keystroke injection, not an agent SDK/API send
**Decision**: Send types the message *into the resolved pane* — a named-buffer
bracketed paste (`set-buffer -b rk-agent-send -- <text>` → `paste-buffer -d -p`)
plus a probed `send-keys Enter` — rather than hosting the agent's session or
calling a provider send API.
**Why**: The pane stays the agent's parent process (Constitution VI); rk sends
keystrokes exactly as a human typist would — no SDK hosting, no session ownership,
no queue state (Constitution II). Mechanically provider-agnostic (it types into any
TUI), so the injection lives in the shared `internal/inject` engine behind the
`injectIntoPane` adapter seam (`api/send.go`) that a later
protocol-based send (Codex JSON-RPC) can branch on without reshaping the callers;
v1 makes NO provider branch. `set-buffer` (text as a discrete argv element) beats
`load-buffer -` because `tmuxExecServer` has no stdin plumbing; the `--` terminator
is load-bearing for leading-dash text; a NAMED buffer avoids clobbering the user's
anonymous buffer stack; `-p` matches the TUI's bracketed-paste support so multiline
lands as one literal block.
**Rejected**: an agent SDK/protocol send in v1 (session ownership, dependency creep
— deferred to a later change behind the seam); reusing `POST /keys` (window-target
routes to the active pane, key-name interpretation of message text, unconditional
Enter — the stale-prompt trap); `load-buffer -` (no stdin).
*Introduced by*: `260714-jdyg-chat-send`

### Control-byte sanitize at the handler boundary, sanitize-not-reject
**Decision**: Strip terminal control bytes from `body.Text` in `handleWindowSend` via
the exported pure `inject.Sanitize` helper (`internal/inject` — normalize CR/CRLF to
`\n`, then drop every
`unicode.IsControl` rune — C0 + DEL + C1 — except `\n`/`\t`), applied right after the
JSON decode and before the emptiness check — sanitize, never reject-with-400 for the
mere presence of control bytes.
**Why**: Bracketed paste makes ordinary text inert, but control bytes ride through
verbatim; ESC is the sharpest vector — it can embed the bracketed-paste-end sequence
`ESC[201~`, terminating paste mode early so the message tail is interpreted as live
keystrokes (the paste-injection break-out that would sidestep the echo-probe +
withheld-Enter guard). Sanitizing at the handler makes every downstream consumer
(needle, multiline detection, paste, probe) automatically consistent and keeps the
tmux layer byte-faithful (Constitution I — the wrappers store argv verbatim; policy
belongs to the caller). Running before the emptiness check makes an all-control
message collapse to empty and take the existing `400` path. Stripping is strictly
friendlier than rejecting legitimate copy-paste content that merely carries stray
escapes, and CR-normalization (rather than bare stripping) keeps a CRLF-origin
multiline message's line structure so it still counts as multiline.
**Rejected**: sanitizing inside `SetAgentSendBufferCtx` (wrong layer — the tmux
package is a mechanism-only wrapper; future callers may legitimately need raw bytes);
rejecting control-byte requests with a `400` (hostile to legitimate paste content).
*Introduced by*: `260719-t9uk-chat-send-control-byte-sanitize`

### NOVELTY echo probe before Enter, fail-closed
**Decision**: Require a strict increase in needle or eligible chip occurrences
after paste. Require exact staged input before Enter when the composer is
identified. For interactive sends into an opaque pane, the echo probe is the
only pre-Enter evidence. On a probe miss, withhold Enter and return 409.
**Why**: Scrollback can repeat the needle or contain an old paste chip. A
successful echo probe shows new output, and an exact composer match then
establishes ownership of the staged input for Enter.
**Cost / accepted races**: Input can change between capture and Enter. In an
opaque pane, unrelated output can also increase the occurrence count.
**Rejected**: Mere-presence matching, which admits stale echoes, and a blanket
busy-state rejection on dashboard chat, which prevents agents such as Claude
Code from accepting a queued steer.
*Introduced by*: `260714-jdyg-chat-send`

### Confirmed submission and Enter-only recovery
**Decision**: Treat same-layout composer clearance or a reconciled
idle/waiting-to-active transition as positive evidence. Permit one additional
Enter only while an unchanged frame still holds the exact text or chip.
**Why**: A spinner, transcript update, or popup dismissal can repaint without
submitting. Callers commit delivery receipts only after confirmation.
**Rejected**: No-claim success on a repaint and baseline-matched clear and
re-paste (`260830-nyvm-mux-send-submit-verification`). The review reproductions
show that a stale capture, replacement chip, or shorter draft can make
erase-and-repaste touch input the attempt does not own. An unconditional retry
risks submitting twice.
*Introduced by*: 261206-lx0f-inject-delivery-robustness

### Popup controls delimit the first Enter's effect
**Decision**: Look for newly visible controls outside the composer and
verify again after the first Enter. A stable, unchanged staged input after
dismissal permits the same bounded second Enter as other submits.
**Why**: The first Enter can dismiss autocomplete or submit the message.
Control words can also occur in the user's prompt.
**Rejected**: Matching prompt text as popup evidence, issuing an unconditional
second Enter, and appending a space at each call site to suppress autocomplete.
*Introduced by*: 261206-lx0f-inject-delivery-robustness

### Cleanup requires ownership of the live input
**Decision**: Only a recognized empty composer receives a readiness sentinel.
A single erasing key requires exact input and cursor evidence. The wait
classifies opaque panes passively.
**Why**: A shell continuation can execute an unfinished command when it
receives input. A draft can also replace the sentinel or acquire additional
spaces while the screen is changing.
**Rejected**: Best-effort cleanup after a missing capture, repeated clears,
and inferring ownership of a shell suffix or shorter prefix. Review replays
show that redraw lag and missing echoes can erase or leave input behind under
those approaches. Unfilled Codex regions use the positional footer boundary
because footer-like text can also be part of a draft. This fallback assumes
the renderer draws a separator and footer and allows only one blank editing
row beyond the text.
*Introduced by*: 261206-lx0f-inject-delivery-robustness

### Collapse-chip gate at 200 runes, a conservative lower bound
**Decision**: Count a recognized paste-collapse chip whenever the paste is
*collapsible* — multiline OR a single line of at least
`inject.CollapseMinRunes = 200` runes; the recognized set is `pasteChipRes` — the
patterns installed from gig's `screen.paste_chips` (§
Collapsed-paste chip recognition below), whose Claude entry makes the `+M lines`
suffix optional so both the multiline chip (`[Pasted text #N +M lines]`) and the
suffix-less long-single-line chip (`[Pasted text #N]`) match.
**Why**: Claude Code collapses a single-line paste over 800 chars into a suffix-less
chip (empirical, CC 2.1.215, width-independent, observed threshold 801), so its raw
needle never echoes and the probe would 409 for a paste that demonstrably reached
the buffer. Gating chip-counting on `collapsible` (not merely on the presence of a
newline) is what makes the long-single-line chip a valid echo signal. The NOVELTY
strict-increase-over-baseline design is
unchanged and is what keeps chip-counting sound: a stale chip is in the pre-paste
floor, so only THIS paste's fresh occurrence can satisfy the probe — soundness is
independent of whether the text is multiline. 200 is a deliberate conservative lower
bound (vs the observed 801) so an upstream threshold reduction cannot silently
rebreak long-single-line sends, while short interactive sends keep exact-needle-only
matching.
**Rejected**: keying the gate to the exact observed 801 (brittle — an upstream
Claude Code release can lower it silently); counting the chip unconditionally for
ALL sends (needlessly widens the concurrent-fresh-chip false-positive window to
short interactive sends that never collapse).
*Introduced by*: `260719-yxi0-chat-send-single-line-collapse-probe`

### Collapsed-paste chip recognition is a per-renderer observed-form set
**Decision**: `pasteChipRes` is the full recognized set — the patterns gig's
`screen.paste_chips` facts carry (applied through `inject.SetScreenPatterns`),
one whitespace-stripped pattern per empirically observed renderer form, each
summed beside the raw needle in `CountOccurrences` under the unchanged
collapsible gate and strict-increase baseline discipline: Claude's
`[Pasted text #N]` / `[Pasted text #N +M lines]` plus Antigravity's char-count
variant (`[Pasted text #N 1426 chars]`, agy 1.4.7 — the optional
digit-run-plus-`chars` alternative; repeats increment #N exactly like Claude's);
Codex's `[Pasted Content 1433 chars]` (one chip for a long single-line OR
multiline paste; an identical repaste appends ` #K`, codex 0.164.0); Kimi's
`[paste #1 1426 chars]` (kimi 2.3.2); OpenCode's `[Pasted ~1 lines]`, an
approximate line count rendered even for a collapsed long single line (opencode
1.18.25); Gemini's `[Pasted Text: 1433 chars]` / `[Pasted Text: 20 lines]` with
repeats numbered inside the bracket (gemini 0.65.0). gig ports the observed
forms byte-identically. Copilot echoes raw wrapped text at the observed payload
sizes and needs no chip form. Six agents are verified live end-to-end with real replies across
short, 1,433-character, multiline, and successive-delivery cases plus Claude and
Codex operator-role comparisons; Gemini's chip forms are observed on a real
composer and pinned by regression tests, but live reply verification is blocked
by pre-existing invalid API credentials, so Gemini submission compatibility is
recorded as unverified rather than claimed.
**Why**: a paste the TUI renders as a chip never echoes its raw text, so a
raw-needle-only probe withholds Enter from a paste that demonstrably reached the
composer, and repeated deliveries then accumulate as unsubmitted chips. One
shared predicate gives every engine consumer (compose-send, the operator routes,
`rk mux send`, cron's `EngineDeliverer`, riff, tutorial kickoffs) the same
compatibility, and the strict-increase rule keeps a stale chip a floor to beat
whatever its form; identical character counts on repeats count independently
because each chip is one occurrence.
**Rejected**: an unconditional extra Enter or a cron-specific bypass (weakens the
blind-Enter guard every caller relies on); provider-branched delivery logic
outside the engine (the caller or role difference is incidental to the
mechanism); guessed renderer formats (an unverified shape could satisfy the probe
without evidence — fail-closed stays honest).
*Introduced by*: 261026-ejam-fix-shared-agent-paste-submission

### Image chip is a gated third echo signal, either-signal with the raw needle
**Decision**: Count `[Image #N]` chips (the image-chip pattern set applied from
gig's `screen.image_chips`, whitespace-stripped
form) as fresh echo only when the paste is *imageish* — a bare single-line image
path, trimmed, case-insensitive `.png`/`.jpg`/`.jpeg`/`.gif`/`.webp`
(`isBareImagePath`) — and accept EITHER a fresh chip OR a fresh raw-needle echo
for such pastes, under the unchanged strict-increase-over-baseline rule.
**Why**: Claude Code chips only a paste that is exactly one existing image path
(verified CC 2.1.260 — mixed text, multi-path, `.svg`/`.bmp`, and nonexistent
paths all stay raw text; the image chip renders at every paste length, beating
the paste-collapse chip, so the collapsible arm can never catch it), and
chip-vs-raw depends on filesystem state the engine cannot see. Gating mirrors
the collapsible-gate stance: keep the concurrent-fresh-chip false-positive
window off ordinary sends. Without this arm, every attachment-only dashboard
send (a bare uploaded-path line) failed the probe and 409'd despite the paste
demonstrably landing as a chip.
**Rejected**: counting the image chip unconditionally (widens the false-positive
window for all sends); matching Claude Code's exact chip-eligibility rule via
file existence/media sniffing (unknowable from text; either-signal makes it
unnecessary); a frontend workaround wrapping the path in text (changes what the
agent receives).
*Introduced by*: `260904-svfv-inject-image-chip-probe`


### Allow + probe busy policy — no server-side gate, no queue
**Decision**: The dashboard submits without an agent-state busy gate.
The draft guard, echo gate, and positive confirmation apply to each send.
**Why**: Claude Code accepts input typed while it works. Existing drafts still
belong to the user, and a repaint alone gives no submission evidence.
**Rejected**: Rejecting all busy sends, which blocks human steering, and a
dashboard send queue.
*Introduced by*: `260714-jdyg-chat-send`

### Per-pane ordering and per-server buffer atomicity
**Decision**: Hold one pane mutex for the delivery and nest a server-keyed
mutex for the set-and-paste subprocesses.
**Why**: Concurrent sends to one pane can merge into a single composer.
Concurrent set-buffer calls to one tmux server can overwrite each other's
payload. Different servers own separate buffers.
**Rejected**: An engine-wide paste mutex, which couples independent servers,
and a buffer lock alone, which leaves the same-pane merge window open.
*Introduced by*: 261206-lx0f-inject-delivery-robustness

### One shared injection deadline threads all subprocesses
**Decision**: The handler derives ONE `context.WithTimeout(r.Context(),
agentSendTotalBudget)` (default 4s) and threads it through every step via the `*Ctx`
tmux variants, including observation captures and a possible second Enter.
**Why**: The code-review 5s route-blocking rule requires one bounded deadline for
the entire operation. Deriving from the request context also cancels the tmux
subprocesses and backoff sleeps on client disconnect.
**Rejected**: independent per-primitive timeouts (unbounded route block).
*Introduced by*: `260714-jdyg-chat-send`

### Insert-without-submit is a `mode`, not a parallel state machine
**Decision**: Insert-without-submit is the `insert-line` value of `/send`'s
closed-set `mode` field, mapping to `Engine.Send(…, submit:false)` — it skips
Enter, post-Enter observation, and recovery; baseline/set/paste/probe/lock/budget
still apply, and a failing probe still 409s. The default body stays exactly
`{ text, mode }` — the optional `target` field is serialized only when set.
**Why**: A closed-set `mode` keeps the caller naming intent while the server owns
mechanism, and reusing the hardened paste path ensures staged text demonstrably
echoed before it is left for a human or a later submit, without running any
submission-only work.
**Rejected**: a separate insert endpoint (a new POST route for a one-step
delta — Constitution IV/IX prefer the additive body field); a parallel
insert-mode state machine on the client (a second lock/clear/error path is the
cross-surface divergence the shared classifier forbids).
*Introduced by*: 260719-mxvw-pointer-aware-enter-insert-mode

### Agent-pane targeting is an explicit `target:"agent"` mode that fails closed
**Decision**: `POST /api/windows/{windowId}/send` carries an optional `target`
body field: absent means the window's ACTIVE pane (the compose strip's default);
`"agent"` (the selection broadcast's and the quake terminal's mode)
resolves the agent pane via the
shared `sessions.ResolveAgentPane` rollup — active-pane-first among
`@rk_pane_agent_session` carriers, else the first carrier — and returns `404`
("no agent session for this window") when no pane carries an agent session,
performing zero injection. An unknown
`target` value is a `400`.
**Why**: A broadcast aimed at a window with no agent pane must fail loudly and be
counted as that recipient's failure — the alternative (falling back to the active
pane) pastes the prompt into a non-agent shell and presses Enter there,
*executing* it. Sharing `sessions.ResolveAgentPane` keeps one rollup rule
across the window-level agent-session identity, fork, operator actuation, and
agent-targeted sends.
**Rejected**: silently falling back to the active pane (a shell-execution
footgun); a separate broadcast endpoint (Constitution IV/IX — the additive body
field on the existing intent-shaped route).
*Introduced by*: 260904-39bp-remove-chat-lens

### Failure taxonomy splits on the Enter boundary
**Decision**: Post-paste failures classify by whether Enter was sent. Before
Enter (a probe capture error, a context failure mid-probe, or a refused
`send-keys Enter`) → `StagedSendFailure` (`staged_send_failure` 409 — staged
text, a resend duplicates, recovery is a human Enter). After Enter (observation
capture/context faults, recovery failures) → `SubmitUnverified` wrapping the
cause (`submit_unverified` 409). Pre-paste infrastructure failures take the
wrapped-error 500 path. Pre-paste composer holds and post-paste ownership
changes carry their own 409 codes. A clean echo miss remains `ProbeFailure`.
**Why**: The two post-paste states demand opposite resend advice — staged text
wants a recovery Enter and warns that a resend duplicates; a sent Enter may
already have submitted, so a recovery Enter could double-submit. One sentinel
per failure class keeps the handler mapping mechanical and the client toasts
honest about what was delivered.
**Rejected**: One catch-all staged code for everything post-paste (gives "press
Enter in pane" advice after Enter already ran); reusing `probe_failure` for
infrastructure errors (conflates a clean echo miss with a tmux fault — the
memory contract keeps them distinct 409s).
*Introduced by*: 260902-8jco-tmux-pane-env-scrub-send-failures

### One guard interface method backed by one tmux decision site
**Decision**: `inject.Tmux` grows exactly one method for the pane-mode guard
(`ClearPaneMode`); the probe-then-cancel decision lives once in
`tmux.ClearPaneModeCtx`, which every implementation (the CLI adapter, the
daemon's `TmuxOps` chain, riff's adapter, and the CLI `--key` branch's seam)
delegates to.
**Why**: the guard is one decision — "is the pane in a mode? then cancel" — and
the single-engine invariant demands no divergent copies; a one-method seam
keeps every adapter a one-liner and gives the sentinel probe's typing path the
same consumable step.
**Rejected**: two primitive methods (probe + cancel) on `inject.Tmux` with the
decision in the engine — widens the interface and forces every mock/adapter to
carry two passthroughs for no added testability; per-call-site probe+cancel
copies — the drift hazard the invariant exists to prevent.
*Introduced by*: 260904-kppn-mux-send-delivery-hardening

### The pane-mode guard runs inside the per-pane lock, before the baseline capture
**Decision**: the guard is the first step of each engine sequence, after taking
the pane lock and before the baseline `CapturePane`.
**Why**: cancelling copy-mode repaints the pane — a baseline captured first
would be the scrolled copy-mode frame, poisoning the novelty floor and
composer check. Inside the lock a concurrent send cannot
interleave between cancel and paste.
**Rejected**: guarding outside the lock in each caller (reintroduces the
interleave window and per-caller copies); guarding after the baseline (wrong
frame).
*Introduced by*: 260904-kppn-mux-send-delivery-hardening

### Guard failure fails the send; the cancel is unconditional-once
**Decision**: a probe/cancel tmux failure aborts the delivery as a pre-paste
operational error; an in-mode pane gets exactly one cancel, with no re-probe
loop.
**Why**: A transient mode-guard failure leaves delivery safe to retry. Sending
through it could lose keys to a tmux mode. A pane can still re-enter a mode
mid-delivery, just as separate processes can race around the paste buffer.
**Rejected**: warn-and-proceed on probe failure (silent hazard); cancel-verify
loops (the mode re-entry race cannot be closed from outside tmux).
*Introduced by*: 260904-kppn-mux-send-delivery-hardening

### `PaneSize` lives on the `Tmux` interface, not an optional reader
**Decision**: `inject.Tmux` gains `PaneSize`; every adapter implements it
(`cliInjectTmux`, `awaitReadyTmux`, `riffInjectTmux`, `agentSendTmux`, and the
test fake).
**Why**: fail-closed by construction — an optional `ReadyOpts` reader that a
consumer forgets to wire would silently fall open to probing (and
mis-classifying) a below-floor pane.
**Rejected**: `ReadyOpts.Size func(...)` (the `State`/`IsGone` pattern) — those
are optional by design; the readiness floor is not.
*Introduced by*: 260906-dm30-await-ready-narrow-pane-verdict

### The daemon adapter calls `tmux.PaneSizeCtx` directly
**Decision**: `agentSendTmux.PaneSize` calls `tmux.PaneSizeCtx` rather than a
`TmuxOps.PaneSize` seam method.
**Why**: the daemon never reaches `AwaitReady`; the method exists for interface
satisfaction only. A seam method would touch `router.go`, the `TmuxOps`
interface, and every api test fake for a path no daemon route executes.
**Rejected**: `TmuxOps.PaneSize` — seam consistency for dead code is not worth
the churn; if a daemon route ever awaits readiness, lift it to the seam then.

### Wait through walls only where nobody is watching
**Decision**: `ReadyOpts.WaitThroughWalls` lets `rk operator -L` wait through a
known login wall or unrecognized composer, paired with the 60 s
`operatorServerDeliverDeadline`.
**Why**: A user can dismiss the wall from the drawer while server-mode kickoff
waits. Interactive entry points and built-in session respawn return their
classification for the caller to handle.
**Rejected**: Probing an opaque pane while waiting on its wall or maintaining
a separate readiness loop for the operator.
*Introduced by*: 260913-t7vy-operator-daemon-launch-root-kickoff
*Introduced by*: 260906-dm30-await-ready-narrow-pane-verdict
