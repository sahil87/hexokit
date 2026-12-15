---
type: memory
description: "Agent-send backend: gig's chat client and locator (ChatPath, ChatExport, and ChatExportRender; reference/export-ID floors and error mapping; ChatLocator cache and derive-tick rules) and the pane injection engine for agent-targeted sends, operator requests, and PR nudges. Covers cursor-aware composer detection, draft holds, owned readiness probes, confirmed submission, and per-server paste locking."
---
# Agent Send

**Domain**: run-kit

## Overview

`internal/gigfacts` is the chat client: `ChatPath` resolves a window's
reconciled `@rk_pane_agent_session = <provider>:<session-ref>` (from
[agent-state](/hexokit/agent-state.md) § Agent Session Identity) to the
conversation it names by running gig's `gig chat path <ref> --json`,
`ChatExport` / `ChatExportRender` snapshot and render exportable chats via
`gig chat export`, and the daemon's `ChatLocator` caches what may be cached.
`Can` carries `Export` / `Import` booleans (`Facts.CanExport(name)`), and
`cacheVersion = 4` invalidates pre-v4 seed caches lacking those capability
fields so `Load` / `LoadCache` re-read `gig clis --json --full`. (261207-0upn-chats-launch-from-gig, 261215-rkud-gig-chat-export-transcript) Server consumers include the
operator-request handlers' transcript fact derivation
([operator-actuation](/hexokit/operator-actuation.md)) and the conversation
availability flag on the window payload
([tmux-sessions](/hexokit/tmux-sessions.md)); [agent
context](/hexokit/agent-context.md) stamps a note's transcript pointer from
`ChatPath` under a one-second deadline. gig owns each CLI's chat layout and
capability facts (`can`, `chat`, `start_prompt`): a CLI whose `chat.locate` is
empty (copilot) resolves nothing, an `export` CLI (opencode) materializes a
one-hour export at request time, and a `reader` CLI resolves a conversation
file. The operator facts corpus, auto-name on idle, and agent-targeted send
treat any provider whose chat resolves exactly like `claude`; no
terminal-scrollback fallback exists. Everything resolves at request time
(Constitution II). (261207-0upn-chats-launch-from-gig)

The mutating half — the agent-send path — is the shared `internal/inject`
engine: rk *types into* the pane exactly as a human typist would — the pane
stays the agent's parent process (Constitution VI) — via a sanitized
named-buffer bracketed paste, a composer ownership check, a composer-popup
guard, positive submit verification, and bounded Enter-only recovery. Daemon
callers include `POST /api/windows/{windowId}/send`
(`api/send.go` — the compose strip's delivery door, plus the selection
broadcast's `target:"agent"` mode) and the operator-request routes
(`api/operator.go`, via `injectIntoPane`). The [PR nudge tracker](/hexokit/pr-nudge.md) also uses `injectIntoPane`. The cron deliverer
(`internal/cron`'s `EngineDeliverer`) uses the engine to send
scheduled fires on its own per-client buffer `rk-cron-send` (see
[cron](/hexokit/cron.md) § EngineDeliverer). The generic
`POST /api/windows/{windowId}/keys` endpoint is a distinct contract, untouched
by the injection path.

## Requirements

### Requirement: `ChatPath` — the one chat client (`chat.go`)
`gigfacts.ChatPath(ctx, ref)` SHALL run `gig chat path <ref> --json` through
the shared runner `gigsettings.Exec` (timeout `gigsettings.RefreshTimeout`,
15 s — covers opencode's export) and decode
`ChatLocation{Chat, CLI, ID, Path, Kind}` from the schema-1 result; `Kind` is
a named type (`ChatKindFile`, `ChatKindExport`, `ParseChatKind`). Before any
gig run the reference MUST pass the provider-agnostic floor
`^[a-z][a-z0-9-]*:[A-Za-z0-9_-]{1,128}$` (`ValidChatRef`, exported for the
api/riff/cron gates) — nothing path-, glob- or shell-bearing reaches a gig
argv (Constitution I); gig then enforces each CLI's own `chat.id` grammar.
Error classes: gig missing → `gigsettings.ErrNotInstalled`; exit 2 (malformed
reference, unknown CLI, id failing `chat.id`) → `ErrInvalidChat`; exit 1 →
`ErrChatNotFound` (callers check `Facts.Locates` first so gig's "cannot
locate" exit 1 never reaches this path); a wrong-schema, undecodable,
incomplete, or wrong-identity answer (the result must name the requested
chat, cli, and id) → a plain error.
(261207-0upn-chats-launch-from-gig)

#### Scenario: The floor refuses before any gig run
- **GIVEN** refs `claude:../etc`, `claude:`, or `claude:<200-char id>`
- **WHEN** `ChatPath` is called
- **THEN** each returns `ErrInvalidChat` with no gig run.

### Requirement: `ChatLocator` — the daemon's in-memory chat cache (`locator.go`)
The daemon SHALL hold ONE `ChatLocator`, constructed over a facts getter
(never a copied `Facts` value) and an injected clock:

- `Path(ctx, ref)` (request paths): a cached `kind: file` result answers with
  no gig run; otherwise `ChatPath` runs synchronously. A `file` result is
  cached for the life of the daemon (a chat's file does not move once it
  exists); an `export` result is never cached (gig's export file lives one
  hour).
- `Available(ref)` (the derive tick — never blocks, never runs gig on the
  caller's goroutine): a CLI with no `chat.locate` (copilot) → false; an
  `export` CLI (opencode) → true iff the CLI is installed and the id matches
  its `chat.id` grammar (no export runs on the tick); a `reader` CLI → a
  cached file path is true, otherwise a background `ChatPath` is scheduled
  (single-flight per ref, at most 4 in flight) and false is returned for now.
  A miss is not retried for 30 seconds.
- `FactsRefreshed()` clears misses but never found paths; the facts themselves
  are read through the getter, so a refresh reaches the locator with no second
  wiring.
(261207-0upn-chats-launch-from-gig)

#### Scenario: Availability never runs gig on the tick
- **GIVEN** a reader ref with no cached path
- **WHEN** `Available` is called from the derive tick
- **THEN** it returns false immediately, schedules one background lookup, and
  a repeat call within 30 s schedules nothing more; **AND GIVEN** an
  opencode ref, **THEN** it answers from facts alone (installed + id grammar)
  and never runs the export.

### Requirement: `ChatExport` and `ChatExportRender` — chat export client (`chat.go`)
`gigfacts.ChatExport(ctx, ref, outArchive)` SHALL validate `ValidChatRef(ref)`
before calling `gig chat export <ref> [--out <outArchive>] --json` via
`gigsettings.ReadJSON` with `gigsettings.RefreshTimeout` (15 s, covering
OpenCode's export subprocess), validate the returned `id` with
`ValidExportID` (`^[0-9]{6}-[0-9a-z]{6}$`), and decode
`ChatExportResult{ID, Path, Archive, TurnCount, Digest, Redacted, HasNative, HasSummary, ExportedAt}`.
`gigfacts.ChatExportRender(ctx, exportID)` SHALL validate `ValidExportID(exportID)`
before calling `gig chat export render <exportID> --format md --json` via
`gigsettings.ReadJSON` with `gigsettings.Timeout` (5 s), verify the returned `id`
matches `exportID`, and decode `ChatExportRenderResult{ID, Format, Markdown, Out}`.
Exit classes map through `mapChatError` identically to `ChatPath`: gig missing
→ `gigsettings.ErrNotInstalled`, exit 2 (`UsageError`) → `ErrInvalidChat`, exit 1
(`RefusedError`) → `ErrChatNotFound`. `Can.Export` / `Can.Import` decode on
`CLI.Can`, `(Facts).CanExport(name)` reports `can.export`, and `cacheVersion = 4`
rejects v3 seed caches lacking those fields. (261215-rkud-gig-chat-export-transcript)

#### Scenario: Floors reject invalid refs and export IDs before any gig run
- **GIVEN** an invalid chat ref (`claude:../etc`) or an invalid export ID (`../bad`)
- **WHEN** `ChatExport` or `ChatExportRender` is called
- **THEN** each returns `ErrInvalidChat` without spawning a subprocess.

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
([api-and-sockets](/hexokit/api-and-sockets.md);
[ui/compose-and-bottom-bar](/hexokit/ui/compose-and-bottom-bar.md)) (260830-s7wp,
260904-39bp, 260904-bf1l-agent-session-identity-rename). The operator-request
handlers (`api/operator.go`) deliver rendered
prompts through the SAME engine (`submit:true`) via the shared `injectIntoPane`
adapter into the OPERATOR window's resolved pane — same per-(server,paneID) lock,
shared deadline, sanitize, novelty probe, observation, and recovery — after their
own session resolution and busy gate
([operator-actuation](/hexokit/operator-actuation.md)) (260822-fih1). The
engine's tmux primitives are the pane-targeted `internal/tmux` wrappers (§
Pane-targeted tmux primitives and the injection interface).

**Sender intent.** Dashboard text sends (`target` absent or `append: true`)
and operator chat use interactive policy with `AllowDraft: true` so human
compose appends literally onto pre-existing composer drafts. Selection
broadcast (`target: "agent"` without `append: true`) and CLI `xk mux send` keep
`AllowDraft: false` and refuse any identified draft with `DraftPresent`.
Operator requests and queue drains, auto-name, PR nudges, cron delivery and
session respawn, riff task delivery, and agent kickoff use
`SendOpts{Submit: true, Unattended: true}` (`AllowDraft: false`), refusing an
identified draft and holding on an unrecognized composer. The
[operator queue](/hexokit/operator-actuation.md),
[PR nudge tracker](/hexokit/pr-nudge.md), and [cron](/hexokit/cron.md) own
their hold policies. Riff and kickoff report delivery failure and leave
manual delivery available. (lx0f, 261214-v5x4-compose-enter-append-contract)

**Selection broadcast = a client-side fan-out over `/send`.** The sidebar
selection's bulk prompt broadcast (`Selection: Send prompt to N agents` →
`executeBulkSend` — [ui/sidebar](/hexokit/ui/sidebar.md) § Window-Row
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
([ui/quake-terminal](/hexokit/ui/quake-terminal.md)). Its compose strip
delivers via `sendToWindow(server, operatorWindowId, text, "submit", "agent", { append: true })`
(plus `insert-line` with `append: true` for `Alt+Enter`, and `enter` for bare
Enter on empty compose)
— one POST per action, an in-flight guard against re-send, and `append: true`
so human compose appends onto pre-existing operator-pane drafts. Busy semantics
are this path's Allow + probe: no client-side busy gate
and no operator-queue interaction (a quake terminal message is a human steer —
[operator-actuation](/hexokit/operator-actuation.md)). The quake terminal's error
contract differs from the broadcast's per-recipient accounting: a structured
`409` (see § Injection 409 outcomes) surfaces INLINE in the quake terminal as an error line between
terminal and compose, never as a toast, and the composed text is preserved in
the input for retry or edit. (260904-qa85-operator-chat-console, 261214-v5x4-compose-enter-append-contract)

### Requirement: Send endpoint `POST /api/windows/{windowId}/send`
The backend SHALL expose `POST /api/windows/{windowId}/send?server={server}`
(mutation ⇒ POST, Constitution IX), implemented as `handleWindowSend`
(`api/send.go`). The JSON body is `{"text": "<message>", "mode":
"submit"|"insert-line"|"raw"|"enter", "target"?: "agent", "append"?: bool}`
(`windowSendRequest`). The client names an INTENT, never a mechanism: `mode`
selects the injection strategy (`submit` = paste + probed Enter; `insert-line` =
insert-without-submit — the text is pasted into the pane's input box but the
final gated Enter is skipped, § Pane-targeted injection sequence; `raw` = raw
paste; `enter` = a bare Enter) and the handler picks the tmux mechanics, so a
caller cannot make verification depend on the shape of the text it sends.
For `submit` and `insert-line`, `handleWindowSend` derives
`allowDraft := body.Target == "" || body.Append` and passes `AllowDraft: allowDraft`
into `inject.SendOpts` (`target == ""` or `append: true` allows appending onto
existing composer drafts; `target: "agent"` without `append: true` retains
`DraftPresent`).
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
[tmux-runner](/hexokit/architecture/tmux-runner.md)

1. Take the pane lock and call `ClearPaneMode` to cancel copy mode if present.
2. Capture the attributed pane tail and cursor geometry. Refuse typed input
   with `DraftPresent` unless `opts.AllowDraft` is `true`, and hold unattended
   sends with `ComposerUnrecognized` when the composer is unrecognized. A
   renderer's placeholder counts as empty.
3. Under the server's buffer lock, set the sanitized text with
   `set-buffer -b <name> -- <text>` and paste with
   `paste-buffer -d -p -b <name> -t <paneID>`. The `--` delimiter preserves
   leading dashes. Bracketed paste keeps newlines and key-like text literal.
4. Require a fresh echo against the baseline count. With `Submit: false`, the
   send returns once the probe passes and leaves the text staged.
5. Before the first Enter, require the recognized composer to contain the
   entire staged text or an eligible whole-input paste or image chip — or, when
   `opts.AllowDraft` is `true` and the pre-paste baseline already held non-ghost
   composer text, accept the combined non-ghost composer and pass its text
   (`staged.Text`) into post-Enter submission verification.
   Unexpected input, or an unattended send whose composer disappears, gives
   `ComposerChanged`. Interactive sends can use the novelty gate on an opaque
   pane. Observe the result after Enter and apply the bounded recovery below.

The dashboard has no agent-state gate or server-side queue. Raw paste and
explicit Enter are separate user-directed modes. They share pane serialization
and the mode guard, and raw paste shares the buffer lock.

#### Scenario: Preserve a draft before paste or append when opted in
- **GIVEN** a recognized composer holding typed text
- **WHEN** a probed send with `AllowDraft: false` resolves the pane
- **THEN** it returns `DraftPresent` before setting the buffer or sending Enter.
- **AND WHEN** `SendOpts{AllowDraft: true}` is passed, **THEN** it pastes
  literally, requires a novelty echo against the pre-paste baseline, and (when
  `Submit: true`) verifies submission against the combined composer text.
- **AND GIVEN** an opaque composer and an unattended send, **THEN** it returns
  `ComposerUnrecognized` without staging text.

### Requirement: Locate the composer at the live cursor

`tmux.CapturePaneInputCtx` reads cursor row, cursor column, height and width
with the attributed `capture-pane -e` frame in one tmux invocation. It returns
a `PaneCapture` with the viewport start and cursor row in capture coordinates.
`promptscan.ScanComposerAtCursor` uses those positions together with the
declarative composer layouts and dialog titles installed from gig's
`screen.layouts` and `screen.dialogs` facts (`promptscan.SetScreenLayouts`,
with built-in structural fallback tables for glyph-only unit tests and older
gig definitions) to select the live input region and exclude scrollback and
dialog controls.

- Claude Code and Copilot use glyph-prefixed divider-framed input, Pi uses
  glyph-less divider-framed input (`wrapWidth = width - 1`, including its
  `── <status> ───...` working top border and `─── ↑/↓ N more ───` scroll
  borders), Kimi uses a boxed prompt, and Gemini's recognized forms include a
  `>` row with two side borders. OpenCode uses a heavy left border and bottom
  rule with its mode/model footer outside the input. Copilot and Pi selector
  dialog controls (`↑/↓` or `↑↓` with `select`/`navigate`) do not count as
  input.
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
Kimi's `[paste #1 1426 chars]` and Pi's `[paste #1 +13 lines]` /
`[paste #1 1426 chars]` (`\[paste#\d+(?:\+\d+lines?|chars?)\]`),
OpenCode's `[Pasted ~1 lines]`, and Gemini's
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
constant (see [tmux-sessions](/hexokit/tmux-sessions.md)), plus the pane-mode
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
until they change or the deadline expires. Server-mode `xk operator -L`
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
key and one sentinel in that attempt. [agent-messaging](/hexokit/agent-messaging.md)

## Design Decisions

### gig is the one chat client; transcript adapters are hexokit-free
**Decision**: hexokit holds no per-CLI transcript path code. `gigfacts.ChatPath`
runs gig's `chat path` and validates the answer, and the layouts (claude's
projects tree, codex rollouts, gemini chats, kimi's session index, agy's brain
path, opencode's export) are gig's — a user definition that adds a CLI or
changes a layout needs no hexokit release.
**Why**: the six in-repo adapters were a drifting duplicate of gig's readers;
each CLI's path layout and locate capability are per-CLI facts gig already
publishes.
**Rejected**: keeping adapters as a fallback when gig is missing (the
install-hint error is the actionable answer, and a stale duplicate silently
answers wrong paths after a CLI changes its layout).
*Introduced by*: 261207-0upn-chats-launch-from-gig

### Transcript paths derived, never hook-carried
**Decision**: chat paths resolve through gig from the session ref; codex/gemini
hook payloads carry `transcript_path` but the hook writer ignores it.
**Why**: Constitution X — hooks carry only the underivable; trusting a
client-supplied path is the forbidden direction.
**Rejected**: stamping `transcript_path` into a pane option (contract change;
unavailable on the copilot events hooked).
*Introduced by*: 260908-nnqu-fix-agent-neutral-detection

### The locator reads facts through a getter, not a copy
**Decision**: `ChatLocator` is constructed with a `func() Facts` getter
(production: the facts store's `Get`) and a `FactsRefreshed()` hook that
clears misses only. Found paths are never cleared.
**Why**: a copied `Facts` value would need re-wiring on every refresh and
could go stale between refreshes; a getter is always current, and the one
invariant (paths survive refresh, misses do not) is a single small method.
**Rejected**: passing facts per call (`Available(facts, ref)` — the
derive-tick call site would grow a second input it does not own); embedding
the store (gigfacts' cache.go already owns store concerns).
*Introduced by*: 261207-0upn-chats-launch-from-gig

### The reference floor lives once
**Decision**: the provider-agnostic floor regex and its `ValidChatRef` export
live in `internal/gigfacts`; `ChatPath`, riff's chat seam, and the api/cron
gates all call it.
**Why**: Constitution I needs a local guard before argv composition; one
floor in the one client package cannot drift between the gates that
previously held three private per-site copies of one CLI's id shape.
**Rejected**: per-site regexes "for defense in depth" — they encoded one
CLI's id grammar; gig enforces each CLI's own `chat.id` behind the floor.
*Introduced by*: 261207-0upn-chats-launch-from-gig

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
`[paste #1 1426 chars]` (kimi 2.3.2) and Pi's `[paste #1 +13 lines]` /
`[paste #1 1426 chars]` (pi 1.9.0, `> 10` lines or `> 1000` chars); OpenCode's `[Pasted ~1 lines]`, an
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
`xk mux send`, cron's `EngineDeliverer`, riff, tutorial kickoffs) the same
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
still apply, and a failing probe still 409s. The default body stays
`{ text, mode }` — the optional `target` and `append` fields are serialized only
when set.
**Why**: A closed-set `mode` keeps the caller naming intent while the server owns
mechanism, and reusing the hardened paste path ensures staged text demonstrably
echoed before it is left for a human or a later submit, without running any
submission-only work.
**Rejected**: a separate insert endpoint (a new POST route for a one-step
delta — Constitution IV/IX prefer the additive body field); a parallel
insert-mode state machine on the client (a second lock/clear/error path is the
cross-surface divergence the shared classifier forbids).
*Introduced by*: 260719-mxvw-pointer-aware-enter-insert-mode

### AllowDraft separates human compose-box append from unattended draft_present holds
**Decision**: Add an opt-in `AllowDraft bool` flag on `inject.SendOpts`
(default `false`), enabled on `POST /api/windows/:windowId/send` when
`target == ""` or `append == true`, and kept `false` on
unattended/CLI/daemon/broadcast paths. When `AllowDraft` is true and
`!Unattended` against a plain non-agent pane with neither a recognized composer
nor observable agent-state (`!staged.Found && !canObserveActive`), `submitStaged`
returns `nil` immediately after an echo-probed, acknowledged `SendEnter` rather
than waiting out `SubmitBackoff` to return `SubmitUnverified`; recognized agent
composers and hooked agents retain full post-Enter verification and retry.
**Why**: Human compose-box sends sit directly below a visible pane where the
user deliberately mixes direct terminal typing, `Alt+Enter` staging, and
`Enter` submission. Unattended sends (`operator`, `cron`, `autopilot`,
`pr-nudge`, `xk mux send`, multi-agent broadcast) cannot see or coordinate with a
human's half-typed draft, so keeping `AllowDraft: false` as the default
preserves safety everywhere by construction.
**Rejected**: Removing `DraftPresent` globally (lets background automation
concatenate onto user drafts); routing `Alt+Enter` through unbracketed
`SendRaw` (executes embedded newlines in shells and skips echo probing).
*Introduced by*: 261214-v5x4-compose-enter-append-contract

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
**Decision**: `ReadyOpts.WaitThroughWalls` lets `xk operator -L` wait through a
known login wall or unrecognized composer, paired with the 60 s
`operatorServerDeliverDeadline`.
**Why**: A user can dismiss the wall from the drawer while server-mode kickoff
waits. Interactive entry points and built-in session respawn return their
classification for the caller to handle.
**Rejected**: Probing an opaque pane while waiting on its wall or maintaining
a separate readiness loop for the operator.
*Introduced by*: 260913-t7vy-operator-daemon-launch-root-kickoff
*Introduced by*: 260906-dm30-await-ready-narrow-pane-verdict

### Capability-gated `agentCanExport` without raising `minGigVersion`
**Decision**: Gate UI export actions on server-derived `WindowInfo.agentCanExport`
(`conversationAvailable && gigfacts.CanExport(provider) && ValidChatRef(ref)`),
bumping `gigfacts` `cacheVersion` to `4` while keeping `minGigVersion` at `v0.5.3`.
**Why**: Older `gig` binaries without `can.export` decode as `false` and degrade
cleanly without breaking `xk doctor` or other daemon features, while upgraded
`gig v0.5.16+` hosts automatically invalidate v3 seed caches and light up export
for every CLI `gig` declares exportable (Constitution III).
**Rejected**: Hardcoding provider names in the frontend (violates Constitution
III) or hard-failing `xk doctor` on pre-v0.5.16 `gig` installs.
*Introduced by*: 261215-rkud-gig-chat-export-transcript
