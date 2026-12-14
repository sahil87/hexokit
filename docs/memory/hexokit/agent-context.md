---
type: memory
description: "Private same-host agent handoff notes. Covers xk context save, load, and list, the Markdown and YAML file format, caller identity and transcript pointers, safe publication across state-home migration, and lookup and exit contracts."
---
# Agent Context

**Domain**: run-kit

## Overview

`xk context` saves an agent's working summary and notes so another agent on the
same host can pick up the task in any harness. `xk skill context` provides the
handoff template and instructions, including the optional `tab_url` YAML header
key stamped inside tmux panes. (261214-a5fo) The CLI owns the note store, and the daemon
handles home migration and cleanup as described in [configuration](/hexokit/configuration.md).

## Requirements

### Requirement: Private, immutable notes

`internal/agentcontext` SHALL store one `<id>.md` per save in
`apphome.ContextsDir()` under the resolved state home
(`${XDG_STATE_HOME:-$HOME/.local/state}/hexokit/contexts/` on a fresh or migrated
install). The directory is created at `0700` and files at `0600`, subject to
umask. The ID is `YYMMDD-xxxx`, with the UTC date and four cryptographically
random lowercase alphanumeric characters. Save writes and closes a sibling
temporary file before hard-linking it exclusively to the final path.
`fsatomic.WriteFileExclusive` preserves an existing ID, and save retries with a
fresh ID up to 64 attempts. The store derives listings from files and has no
index, delete verb, or pruning.

`xk context save [--name <name>] [--json]` reads Markdown from redirected stdin
and rejects terminal input. It reads at most 64 KiB plus one byte to detect
oversize input. The input MUST contain nonblank UTF-8 text without NUL. Names
are optional and repeatable, follow `validate.ValidateIdentifier` (up to 64
ASCII letters, digits, underscores or hyphens, starting with a letter, digit
or underscore), and cannot match the ID grammar. A save MUST publish before
acknowledging it. It captures optional metadata before taking the state-home
lock, then resolves the directory and publishes while holding that lock.

#### Scenario: Save at the body limit

- **GIVEN** a valid 64 KiB summary without a final newline
- **WHEN** the CLI saves it
- **THEN** the stored body has one appended newline, the save receipt counts
  only the input bytes, and the resulting file can be listed and loaded

### Requirement: Versioned format and caller metadata

Each note MUST begin with a `---`-delimited YAML header encoded from a struct.
`schema_version: 1`, `id`, and `saved_at` (UTC RFC 3339 at second precision)
are required. Optional keys are `name`, `agent`, `agent_session`,
`transcript`, `tab_url`, `cwd`, `repo`, `branch`, and `head` (`tab_url` uses
`yaml:"tab_url,omitempty" json:"tab_url"`, keeping `schema_version: 1` so v1
notes without `tab_url` continue loading cleanly). (261214-845a) The CLI omits unavailable
values. The body follows the closing fence, preserves input bytes, and ends
with a newline. Any fences inside the body remain Markdown content.

`cwd` comes from `os.Getwd`. The bounded Git probe uses
`gitinfo.MainWorktreeRoot` for the main checkout root and derives the branch
and full HEAD from the caller's checkout. A detached checkout has no branch
field. An unborn branch has no commit field and is resolved with
`git symbolic-ref`.

For a valid `TMUX_PANE` with an absolute socket path from the original
`$TMUX`, `readContextPane` resolves the caller's window ID via
`contextPaneWindowFn` (`ownTabDisplayValue(..., "#{window_id}")`) and stamps
`tab_url` (`formatLocalTabURL(resolveCanonicalOrigin(ctx), server, windowID)`)
whenever inside tmux — independently of whether an agent provider identity
exists (outside tmux `tab_url` is omitted from YAML frontmatter, and a
window-ID lookup error emits an optional stderr diagnostic without failing the
save). `tmux.PaneIdentityAtSocketCtx` queries that exact `-S` socket and uses
the shared liveness parser. It reads identity without the Codex waiting-state
projection. `agent` is the provider, and `agent_session` is
`<provider>:<session-ref>`. `gigfacts.ChatPath` has a one-second
deadline in the CLI. A `kind: file` path is stored as an absolute pointer.
`kind: export` answers (OpenCode) expire in an hour and identity-only
providers resolve nothing, so neither contributes a
transcript pointer. Pane and Git errors, a missing gig, and transcript
timeouts produce
optional stderr diagnostics, and a save can use the facts it has.

### Requirement: Exact lookup and validated records

`xk context load <id-or-name>` SHALL require one explicit selector. An ID
matching `^[0-9]{6}-[a-z0-9]{4}$` selects its own file. A valid name selects
the newest matching note by `saved_at`, with descending ID as the tie-break.
Names match exactly and case-sensitively. The CLI validates selectors before
path lookup. Load writes the complete stored document to stdout and prints
the picked ID to stderr, with the match count when a name is reused.

`xk context list [--name <name>] [--all] [--json]` sorts by the same order,
supports exact filtering, and returns an empty listing for a missing directory.
The table has `ID NAME AGENT BRANCH SAVED` columns, uses `-` for absent values,
and defaults to ten rows with a truncation notice. `--all` removes that display
cap. Listing and name lookup consider only regular files named `<id>.md`.
They skip notes with invalid headers or bodies and report each skipped file
on stderr. Reads enforce size limits and reject blank bodies, NUL, malformed
UTF-8, and missing final newlines. Stored size can exceed the input cap by the
single appended newline. A direct ID lookup of a corrupt file fails.

#### Scenario: The newest note with a repeated name is truncated

- **GIVEN** two notes with the same name and a newer note cut off mid-word
- **WHEN** the CLI lists or loads the name
- **THEN** it diagnoses and skips the truncated note, and name lookup loads
  the older complete note. Loading the truncated note by ID exits 1

### Requirement: Output and exits

Save writes only the ID to stdout by default and reports the path on stderr.
`save --json` returns the shared envelope with `{id, name, path, bytes}`.
`list --json` returns every matching row in the shared envelope, with an
empty array for zero matches and empty strings for optional text fields.
Rows have fixed keys `id`, `name`, `saved_at`, `agent`, `agent_session`,
`transcript`, `tab_url`, `cwd`, `repo`, `branch`, `head`, `bytes`, and `path`.
List counts stored body bytes. Load outputs Markdown and has no JSON flag.
`--quiet` drops chatter while preserving data and errors.

Exit `0` means success, `1` means an operational failure such as an unknown
ID or name, a corrupt file requested by ID, or a failed stdout write, and `2`
means invalid usage, including unknown verbs, bad selectors, or invalid
stdin. A save whose receipt fails to write retains its published note.

## Design Decisions

### Author the summary and stamp its envelope

**Decision**: The outgoing agent writes a Markdown summary. The CLI assigns
the file identity and stamps available metadata.
**Why**: The agent can capture the decisions and next actions a fresh
session needs, while the CLI standardizes storage and discovery.
**Rejected**: Replaying the full conversation ties the handoff to a harness
and consumes its context window. Bundling code or diffs duplicates Git, and
a prompt alone leaves file paths and headers to each caller.
*Introduced by*: 261205-5g9b-rk-context-save-load

### Explicit selectors and repeatable names

**Decision**: A caller supplies an ID or exact name. Multiple saves with one
name resolve by newest timestamp and then ID.
**Why**: IDs support exact handoffs and a name supports a recurring handoff
without overwriting earlier notes.
**Rejected**: Inferring a note from the current branch can select unrelated
work. Enforcing unique names prevents a name from tracking successive saves.
*Introduced by*: 261205-5g9b-rk-context-save-load

### Exclusive publication under the state-home lock

**Decision**: Publish with a same-directory hard link and hold the parent
state-home lock from directory selection through publication.
**Why**: Linking makes the complete note visible in one exclusive operation.
The shared lock orders saves with the daemon's directory copy and publish.
**Rejected**: An overwriting rename can replace a note on ID collision.
Resolving the state home before metadata capture can leave a save targeting
the legacy directory after migration.
*Introduced by*: 261205-5g9b-rk-context-save-load
