# HexoKit skill: context

Save your working context for another agent or pick up a note on the same host. A context is a summary of the conversation plus working notes. The next agent can start fresh in any harness. For the other workflows, see the [core bundle](../skill.md).

```sh
command -v xk >/dev/null 2>&1 || exit 0
```

## Save a handoff

Use the template below and pass the Markdown body on stdin. HexoKit stamps the id, time, and available agent, session, original transcript path, `tab_url` (canonical `<canonicalUrl>/{server}/{N}` or bind-derived fallback when run inside a tmux pane; omitted outside tmux), cwd, repository, branch and commit in the YAML header.

```sh
xk context save --name auth-refactor <<'EOF_NOTE'
# Move session checks into middleware

## Current state
The middleware is implemented on branch auth-refactor. The auth tests still need to run.
EOF_NOTE
```

Report the id from stdout and the optional name to whoever asked for the handoff. Names can repeat. Use letters, digits, underscores and hyphens, up to 64 characters, starting with a letter, digit or underscore. Reserve the `YYMMDD-xxxx` shape for generated ids.

Write a concise summary in UTF-8. The body must contain text, fit within 64 KiB and contain no NUL bytes. Keep transcripts, secrets, code and diffs out of the body. Keep the actual changes in git and tell the next agent where to find them, including any uncommitted paths.

## Load and list notes

```sh
xk context load 261205-k7q2
xk context load auth-refactor
xk context list
xk context list --name auth-refactor --all
xk context list --json
```

Pass the id or name you were given. When a name has several saves, `load` picks the newest and identifies it on stderr. List by name to see the other saves. The default table shows the newest ten rows. `--all` shows the full table and `--json` includes every matching record.

The file arrives verbatim on stdout. Compare its `repo`, `branch` and `head` with your checkout and surface any differences. Verify the previous agent's briefing against the repository before carrying on. If the summary missed a detail and a `transcript` path is present, search it for that detail; if `tab_url` is present and the source tab is still live, you can pass it straight to `xk mux capture` or `xk tab show`.

## Command contracts

- `save` prints the id on stdout and reports the file path on stderr. `save --json` prints an envelope with `{id, name, path, bytes}`, where `bytes` counts the input body.
- `load` sends the header and body to stdout and the picked id to stderr. `--quiet` suppresses status notes and preserves data and errors.
- Exit `0` means success, `1` means an operational error such as a missing note, and `2` means a usage error.
- Notes are private files under `${XDG_STATE_HOME:-$HOME/.local/state}/hexokit/contexts/`. Each save creates a file with its own id. Notes stay on the host and accumulate until removed by the owner.
- Run these commands from a shell. Over MCP, read this page with `skill_topic` and topic `context`.

## Suggested body

```markdown
# <one line describing the work>

## Goal
What the user wants, in their terms. What done looks like.

## Current state
What is finished, what is in progress, and what still needs verification.
Name branches, files, PRs and commands.

## Decisions and why
Record each decision, its reason and any alternatives ruled out.

## Next steps
List them in order. Make the first one startable from the note.

## Things that failed
Record unsuccessful approaches and why they failed.

## Standing instructions from the user
Quote the user's scope limits, preferences and instructions that still apply.
```
