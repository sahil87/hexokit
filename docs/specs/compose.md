# Compose Box — Input & Enter-Key Contract

> Product contract for HexoKit's compose box (the docked compose strip, the quake
> drawer's docked compose, and selection broadcast). Defines the Enter-key matrix
> across compose and terminal states, literal-append semantics vs. the unattended
> `draft_present` hold, surface divergence, and discoverable on-screen affordances.
>
> Companions: [`agent-messaging.md`](agent-messaging.md) owns the shared
> `internal/inject` delivery engine and unattended send guarantees;
> [`api.md`](api.md) owns `POST /api/windows/:windowId/send`;
> [`cli-layering.md`](cli-layering.md) owns the `xk` / `gig` / `fab` boundary.

## Core Mental Model

The compose box is the human's native text-input surface in front of a terminal
pane (IME, dictation, multi-line editing, large pastes, file uploads). Four Enter
chords cover all composition and delivery intents:

| Chord | Platform form | Intent |
|-------|---------------|--------|
| **Enter** | `Return` / mobile Return | Append to terminal and send |
| **Shift+Enter** | `⇧⏎` (mobile: `⏎` chip) | New line within the compose box |
| **Alt+Enter** | `⌥⏎` (macOS) · `Alt+⏎` (Win/Linux) | Append to terminal, don't send *(desktop-only)* |
| **Cmd+Enter** | `⌘⏎` (macOS) · `Ctrl+⏎` (Win/Linux) | Append to terminal and send *(exact alias of Enter on single-pane surfaces; sole submit in broadcast)* |

## Enter-Key Matrix (Normal Terminal Compose)

Behavior across all four combinations of compose-box text and terminal-composer
text (whitespace-only compose text counts as empty and is never transmitted):

| Command | S1: Compose empty · Terminal empty | S2: Compose empty · Terminal has text | S3: Compose has text · Terminal empty | S4: Compose has text · Terminal has text |
|---------|------------------------------------|---------------------------------------|---------------------------------------|------------------------------------------|
| **Enter** | Send bare Enter (`\r`) to terminal | Send bare Enter (`\r`) — submits existing terminal text | Bracketed paste + echo probe + Enter (send) | Literal bracketed append at cursor + echo probe + Enter (submit combined buffer) |
| **Shift+Enter** | Insert local `\n` in compose box | Insert local `\n` in compose box | Insert local `\n` at caret in compose box | Insert local `\n` at caret in compose box |
| **Alt+Enter** | No-op (consumed; no local `\n`) | No-op (consumed; terminal text untouched) | Bracketed paste + echo probe, no Enter | Literal bracketed append at cursor + echo probe, no Enter |
| **Cmd+Enter** | Send bare Enter (`\r`) to terminal | Send bare Enter (`\r`) — submits existing terminal text | Bracketed paste + echo probe + Enter (send) | Literal bracketed append at cursor + echo probe + Enter (submit combined buffer) |

Key workflows this matrix guarantees:
- **Stage then send (`Alt+Enter` → `Enter`)**: staging text into the terminal with
  `Alt+Enter` and then pressing `Enter` (or `Cmd+Enter`) on an empty compose box
  submits what is in the terminal; adding more text and pressing `Enter` appends
  it literally and submits the combined input.
- **Direct terminal + compose mix**: typing directly in xterm and then dictating,
  pasting, or uploading a file through the compose box appends to the terminal's
  existing input instead of failing with `draft_present`.
- **Safe multi-line append**: `Alt+Enter` uses **bracketed paste** (`paste-buffer -p`),
  not unbracketed raw paste, so embedded newlines from `Shift+Enter` land as
  literal staged lines in shells and agent TUIs instead of executing prior lines.

## Append Semantics & Unattended Hold Split

1. **Literal append (no magic separator).** Appending pastes the compose box's
   exact bytes at the terminal's cursor with no auto-inserted space or newline, so
   finishing partial words, flags, or file paths stays predictable.
2. **Human compose allows existing drafts; unattended sends keep `draft_present`.**
   - Interactive compose-box sends (`POST /api/windows/:windowId/send` for a
     human-targeted pane) allow existing text in the terminal composer, verify
     that the newly pasted fragment echoed (novelty against the pre-paste
     baseline), and on submit verify submission against the **combined** staged
     buffer rather than requiring the composer to equal the newly pasted text
     alone. When the target pane is a plain non-agent shell or program with
     neither a recognized composer nor agent-state telemetry (`!staged.Found &&
     !canObserveActive`), an echo-probed, Enter-acknowledged interactive send
     succeeds immediately without failing `submit_unverified`.
   - Automated / unattended deliveries (`operator`, `cron`, `autopilot`,
     `pr-nudge`, `rk mux send`, and `target:"agent"` sends) retain the
     `draft_present` hold so background automation never concatenates onto a
     human's in-progress draft.

## Surface Contract

One shared classifier (`classifyComposeEnter(key, surface)`) owns the Enter
policy for every compose surface; intentional differences are declared there,
never ad-hoc at call sites:

| Surface | `Enter` | `Shift+Enter` | `Alt+Enter` | `Cmd/Ctrl+Enter` | Empty `Enter` / `Cmd+Enter` |
|---------|---------|---------------|-------------|------------------|-----------------------------|
| **Terminal compose (`strip`)** | Append + send | Local `\n` | Append, don't send | Append + send | Bare Enter (`\r`) |
| **Quake drawer (`quake`)** | Append + send | Local `\n` | Append to operator pane, don't send | Append + send | Bare Enter (`\r`) on `Terminal` tab; no-op on non-terminal tabs (`Tasks`/`Activity`/`Cron`) |
| **Selection broadcast (`broadcast`)** | Local `\n` | Local `\n` | Disabled / no-op | Send to all selected | No-op (text required) |

Why `broadcast` is a subset: a frozen multi-agent selection has no single visible
pane to stage into (so `Alt+Enter` has no meaning), and making `Cmd/Ctrl+Enter`
the sole send chord prevents a reflexive `Enter` from blasting N live agents
mid-sentence.

## On-Screen Affordances & Discoverability

- **Desktop (fine pointer)** shows both **Insert** (`Alt+Enter` — append without
  sending) and **Send** (`Enter` / `⌘Enter` — append and send) in card form,
  carrying visible keycap hints/pills and tooltips plus placeholder microcopy so
  users discover both actions and their chords without guessing.
- **Mobile (coarse pointer)** shows **Send** and the **`⏎`** local-newline chip
  (the mobile equivalent of `Shift+Enter`); soft-keyboard Return sends.
  `Alt+Enter` / **Insert** is desktop-only.
- **Empty Send button**: remains enabled whenever a target exists (the touch path
  to bare Enter `\r` in the pane) and communicates emptiness by visual style
  (neutral secondary face when empty, accented when text is present).

## Invariants

- **Zen-mode carve-out**: `Shift+Cmd+Enter` / `Shift+Ctrl+Enter` is never consumed
  by the compose box so it bubbles to the global `zen-toggle` chord
  (`⇧⌘⏎` / `⇧Ctrl+⏎`).
- **IME safety**: while `isComposing === true`, every Enter chord passes through
  untouched so candidate confirmation never transmits.
- **Draft & sent history**: confirmed delivery clears the target's draft (unless
  edited while in flight) and records non-empty text to per-target sent history
  (`↑` / `↺`). Failed sends preserve the draft and record nothing.
- **Focus & Escape**: focus stays in the compose box after send. `Esc` blurs the
  compose box and hands focus to the terminal without closing the strip.

## Layer Ownership (`xk` vs `gig`)

This contract lives **entirely in `xk` (HexoKit)** — frontend key classification
and chrome, HTTP send route intent, and `internal/inject` draft-append policy.
`gig` owns only static per-CLI screen facts (composer glyphs, paste-chip
patterns, popups, login walls) and needs no changes to support append or the
compose Enter matrix.
