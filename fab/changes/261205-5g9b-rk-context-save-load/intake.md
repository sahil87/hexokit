# Intake: `rk context` — save and load an agent's context as a note

**Change**: 261205-5g9b-rk-context-save-load
**Created**: 2026-12-05

## Origin

Dispatched by `/fab-proceed` (promptless, defer-and-surface) with a description synthesized from a `/fab-discuss` session on 2026-12-05. The session set out to settle the "Discuss first" questions Q1–Q8 of the plan `fab/plans/sahil/26-12-05-agent-context.md`. During the discussion the user narrowed the scope sharply, so this change is **not** that plan's design.

**The plan doc is stale relative to this change.** Its wider design (context usage numbers, moving contexts across hosts, building on PR #1258) is not built here. The plan also says "machine layer" for what the user now calls the **Conductor** (the machine/fleet layer above the operator). This change adds a short "scope narrowed" note to the top of the plan doc (§ What Changes → Docs).

The user's words, which bind this intake:

> I think we need a standardized location within [rk]'s local state folder, to save and load states from different agents - as .json or .md files […] Context = summary of conversation + notes. NOT the full conversation […] Lets scope this task only to saving and loading context. How to transfer these files across hosts is a problem for later. […] Once we have "rk context ...." this also makes its way to "shll skills rk..." for agents to figure out themselves how to do this. This could also be just a prompt by the way - for the agent to figure out themselves what to write in the context files. […] (Ignore 1258 - as the scope is changing. Ignore the dashboard. Ignore the number - that's a layer on top of this)

and, on how `load` finds a context:

> I'd keep it safe - the agent should always know the name or id.

**Decisions made by the user (not open for reinterpretation):**

1. A context is a summary of the conversation plus notes. It is NOT the full conversation.
2. Scope is saving and loading on one host only. Moving context files across hosts is a later problem.
3. Contexts live in a standard location inside rk's local state folder, as files.
4. The command family is top-level `rk context …`.
5. It is documented in rk's skill bundle so agents discover it themselves (`rk skill …`, reached through `shll skill hexokit`).
6. `load` never guesses: it always takes a name or an id. "With no argument, load the latest context for the current repo and branch" was proposed and rejected by the user as unsafe.
7. Out of scope: PR #1258 and anything built on it, the context-usage number, the dashboard.

**Proposals the user accepted by saying "proceed"** (agreed design, graded below a direct user decision): the state-home location; Markdown with a YAML header; prompt owns the content and a thin command owns the envelope; rk stamps the header; the three verbs `save` / `load` / `list`; `--name` as an optional repeatable label; `save` outside an agent pane still saves; a fixed body size cap; no delete or pruning in v1. Two points inside that set were raised by the assistant and **never answered directly** — the user said "proceed" over both: what `load <name>` does when a name repeats (working default: newest wins), and whether rk stamps the original conversation file's path into the header (working default: yes, as a pointer only). Both are recorded as such in § Assumptions.

**Alternatives rejected in the discussion:**

- The raw harness transcript as the context (same fill level on resume, locked to one harness, holds secrets).
- A mandatory bundle of transcript + note + git state (the earlier recommendation; superseded by decision 1).
- Carrying a dirty diff or any code inside a context: git is the code transport; the header only refers to repo, branch and head.
- "Just a prompt" with no command (path and header would drift between agents).
- Storing contexts in the repository (secrets could be committed; dies with the worktree).
- JSON as the file format (the agent would have to escape its summary into strings).
- No-argument `load` picking the latest for repo + branch (user rejected).

## Why

**Problem.** An agent's working context is locked inside one harness session in one pane. When the window fills up, or the work should continue in another agent (a different pane, a different harness such as Claude to Codex), the only tools today are the harness's own resume and a hand-written note with no agreed place or shape. Resuming a conversation replays its whole history, so the new agent starts exactly as full as the old one ended, and a conversation file only resumes in the harness that wrote it.

**Why a written summary.** A summary is the only carrier that both gives a fresh window and works across harnesses.

**Why rk.** rk should give that summary one standard place, one shape and one small command family, so any agent on the host can save its context and any agent can load it. The operator and the Conductor will build on this later (who tells an agent to save, thresholds, cross-host moves); none of that is built here.

**If not done.** Each agent keeps inventing its own handover file path and layout, a second agent cannot find or trust the first one's note, and every later layer (operator policy, Conductor placement) has nothing stable to build on.

**Why "prompt and command", not one of them.** The prompt (a template in the skill page) owns the content, because only the agent knows what mattered. A thin command owns the envelope (file location, header, id), because a prompt alone leaves every agent to invent the path and header, and they drift apart.

## What Changes

### Verified against the code (corrections to the description)

The discussion did not read the `rk` command tree or the state-home code in depth. Where the code disagrees with the description, the code wins:

1. **`rk context` is a reused name.** A different `rk context` existed until change `260718-icxz-skill-display-topic-url-retire-context` deleted it outright: it printed a capability briefing plus a dynamic Environment block. `docs/memory/run-kit/toolkit-standards.md` § "Static derivation recipes replace `rk context`" records the deletion. Today `rk context` is an unknown command (`hexokit version v3.25.8`), so the name is free in this repo. Two leftovers exist outside it: `shll standards skill` still cites `run-kit context` as the precedent for a dynamic-state command and says the skill command is "not `context`", and an old external caller that still runs bare `rk context` would now get this family's help text instead of an unknown-command error. Decision 4 stands; the reuse is recorded in memory at hydrate and flagged to the user. The shll standard's prose lives in the shll repo and is not edited here.
2. **`rk agent hook` does not resolve the caller's identity — it is the writer.** The harness passes the session id on the hook's stdin and the hook stamps the pane option `@rk_pane_agent_session` (`tmux.AgentSessionOption`, value `<provider>:<session-ref>`). The existing *reader* mechanism in the CLI is: `$TMUX_PANE` (checked with `tmux.ValidPaneID`) + the caller's own server from the original `$TMUX` socket basename (`callerContext()` in `app/backend/cmd/rk/owntab.go`; `internal/tmux` strips `$TMUX` at init and keeps it as `tmux.OriginalTMUX`) + a pane read. `rk cron add` reads the raw option (`tmux.GetPaneOption` + `tmux.ParseAgentSessionRef`, `cmd/rk/cron_add.go` `cronPaneSessionFn`); `rk mux send|capture|process` use `tmux.PaneFactsCtx`, which also applies the liveness reconcile. This change reuses that mechanism (§ Caller identity).
3. **`transcript.Path` covers six providers, but one of them is not a file pointer.** Adapters exist for claude, codex, gemini, kimi, agy and opencode; copilot has none. For opencode, `TranscriptPath` spawns `opencode export` (15 s timeout, up to 32 MiB) and returns a disposable artifact under `<state>/opencode-export/` that is pruned after a one-hour grace and capped at 16 files (`internal/transcript/opencode.go`). That path is not "the original conversation file" and must not be stamped (§ Caller identity).
4. **Constitution II's list of state-home contents is not exhaustive, and a CLI writing there is not new.** `cron/` (entry files written directly by `rk cron add`, dir `0700`, files `0600`), `operator/`, `cb/`, `gui/`, `code/`, `opencode-export/` and `prstatus.json` all live under the state home without a constitution row. What is new about `contexts/` is the owner: content authored by an agent for another agent, which the daemon neither reads nor writes (§ Constitution).
5. **The legacy-home migration would drop `contexts/`.** `internal/homemigrate` copies only `stateCopySet = {"cron", "snapshots"}` from a pre-rename `run-kit` state home and then deletes the legacy home. `apphome.StateDir()` resolves to the legacy dir while the new one is absent, so a context saved on an unmigrated install would be lost at the next release daemon start (§ Home migration).
6. **Skill page direction is the reverse of the description.** The canonical pages are `docs/site/skill.md` and `docs/site/skill/<topic>.md`; `app/backend/cmd/rk/skill/*.md` are the committed copies that `scripts/sync-skill.sh` refreshes and `//go:embed` compiles. Drift-guard tests keep them byte-identical.
7. **Adding a skill topic touches the MCP package even with no new tool.** `internal/mcp/policy.go` mirrors the topic list in `skillTopicIDs`, and `TestSkillTopicEnumMatchesTopics` (`cmd/rk/mcp_test.go`) fails the build when the mirror and `skillTopics` differ.

### The store

- **Location:** `<state home>/contexts/`, where the state home is `apphome.StateDir()` (`${XDG_STATE_HOME:-$HOME/.local/state}/hexokit`, with the existing hexokit/run-kit dual-read rule). Add a leaf resolver `apphome.ContextsDir()` beside `LogsDir()` / `DesktopDir()` so the layout stays in one package.
- **One file per save, never overwritten.** File name `<id>.md`. Nothing else in the directory is a context: `list` and name lookup consider only files whose name is `<id>.md` with a well-formed id, and ignore temp files and anything else.
- **Permissions:** directory `0700`, files `0600` — the `internal/cron` and `internal/operator` constants (`dirMode = 0o700`, `fileMode = 0o600`, "agent payloads are private"). Notes can hold secrets.
- **Publish is atomic and exclusive.** A reader never sees a partial file, and an existing id is never replaced. `fsatomic.WriteFile` alone is atomic but its rename overwrites, so the store needs an exclusive step: for example write the temp file and publish it with `os.Link(tmp, final)` (fails when `final` exists) then remove the temp, retrying with a fresh id on collision. The mechanism is the plan's choice; the two properties are the requirement.
- **No database, no index file.** `list` and name lookup read the directory and each file's header at request time (Constitution II; toolkit Principle 6).
- **No delete, no pruning in v1.** Files accumulate. Each is at most the body cap plus a small header.
- **Package:** a new `app/backend/internal/agentcontext` (not `context`, which would shadow the standard library) owning the directory, id generation, header encode/parse, save, load and list. The cobra layer stays thin.

### The file format

Markdown with a YAML header (frontmatter). rk writes the header; the agent writes the body. Example:

```markdown
---
schema_version: 1
id: 261205-k7q2
name: auth-refactor
saved_at: 2026-12-05T14:02:11Z
agent: claude
agent_session: claude:6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37
transcript: /home/u/.claude/projects/-home-u-code-app/6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37.jsonl
cwd: /home/u/code/app.worktrees/auth
repo: /home/u/code/app
branch: auth-refactor
head: 04f6be4a9c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f
---
# Auth refactor: move session checks into middleware

## Goal
…
```

| Field | Value | Present |
|---|---|---|
| `schema_version` | integer `1` (toolkit Principle 2: machine formats are versioned; new fields are added as optional) | always |
| `id` | the generated id, equal to the file name without `.md` | always |
| `name` | the `--name` label | only when given |
| `saved_at` | RFC 3339 UTC, second precision | always |
| `agent` | the harness provider token (`claude`, `codex`, `gemini`, `kimi`, `agy`, `opencode`, `copilot`) | only inside an agent pane with a live identity |
| `agent_session` | the existing `<provider>:<session-ref>` identity, verbatim | same |
| `transcript` | absolute path of the original conversation file — a pointer; its contents are never copied or read | only when the provider has a file-backed transcript and it resolves |
| `cwd` | the caller's working directory (`os.Getwd()`) | when readable |
| `repo` | the main checkout root (`gitinfo.MainWorktreeRoot`), so every worktree of one repository carries the same value | inside a git repository |
| `branch` | current branch | inside a repository, not detached |
| `head` | full commit SHA of `HEAD` | inside a repository with at least one commit |

Rules:

- **Anything rk cannot derive is left out** (the key is absent, never empty). The agent supplies no header field.
- The header is encoded with `gopkg.in/yaml.v3` from a struct (fixed key order as above), never by string concatenation, so a `cwd` or branch with unusual characters cannot break or inject keys.
- The body follows the closing `---` verbatim, with a single trailing newline ensured. rk does not rewrite it. If the body itself begins with a `---` block, that block is body: rk parses only the first header.
- A context carries no code, no diff and no git objects. `repo`, `branch` and `head` only refer to them.

### `rk context save`

```
rk context save [--name <name>] [--json]      # body on stdin
```

- Reads the body from stdin through a bounded reader (cap + 1 byte), so an oversized input is never loaded whole.
- **Refuses a terminal stdin** with a usage error naming the fix (`rk context save < note.md`, or a heredoc). It never blocks waiting for input (toolkit Principle 1). Use the existing `isTerminal` helper in `cmd/rk/agent_setup.go` (`term.IsTerminal`, not a bare char-device check, so `</dev/null` reads as non-interactive).
- **Body validation**, all usage-class (exit 2) with a message that says what failed, why and what to do:
  - empty or whitespace-only body;
  - body over the cap: **65 536 bytes (64 KiB)**, a named constant. The message states the cap and the size read, and says a context is a summary, not a conversation;
  - body that is not valid UTF-8 or contains a NUL byte.
- **`--name`** is optional and may repeat across saves. It must pass `validate.ValidateIdentifier` (`^[a-zA-Z0-9_][a-zA-Z0-9_-]*$`, at most 64 characters) and must not itself match the id grammar, so ids and names can never be confused. A bad name is a usage error.
- **Id.** `save` always generates the id: `{YYMMDD}-{xxxx}` — the UTC date of `saved_at` plus four random characters from `a-z0-9` (`crypto/rand`, the `internal/cron` `newID` alphabet), for example `261205-k7q2`. Grammar: `^[0-9]{6}-[a-z0-9]{4}$`. A collision retries with a new random part (bounded attempts, then an operational error).
  <!-- clarified: id format {YYMMDD}-{xxxx} in UTC, file name <id>.md with the name kept only in the header — the user chose it on 2026-12-05 over a bare four-character id and a date-time-random id -->
- **Header.** Stamped as in § The file format; identity and git facts as in § Caller identity. `save` outside an agent pane, outside tmux or outside a repository **still saves**, with the underivable fields omitted. A failed tmux or git read never fails the save: the field is skipped and a one-line note goes to stderr (the `rk cron add` "session capture skipped" posture).
- **Output.** stdout carries exactly the new id and a newline (data; survives `--quiet`). One chatter line on stderr names the file written. With `--json`, stdout carries one envelope through `outputSink.Envelope` — `{"ok":true,"result":{"id":"…","name":"…","path":"…","bytes":N}}` (`name` is `""` when not given; `bytes` is the body size) — and a failure at or after `RunE` entry carries the standard `{"ok":false,"error":{…}}` document.
- **Exit codes:** `0` saved; `1` operational (state home unresolvable, directory not creatable, write failure, id space exhausted); `2` usage (bad `--name`, terminal stdin, empty, oversized or non-UTF-8 body, extra arguments).

### `rk context load`

```
rk context load <id-or-name>
```

- Exactly one argument; none or more than one is a usage error (`usageArgs(cobra.ExactArgs(1))`). **There is no no-argument form** (user decision 6).
- **Resolution, with no guessing:**
  1. If the argument matches the id grammar, it is an id: read `<dir>/<id>.md`. The grammar check happens **before any path is built** (the `cron.ValidSlug` posture), and it is the only user input that ever reaches a path, so traversal (`../x`, `a/b`, an absolute path) is impossible by construction.
  2. Otherwise it must pass the name rule (else usage error, exit 2). rk reads the headers in the directory and selects the saves whose `name` equals the argument exactly (case-sensitive).
- **A repeated name loads the newest** save with that name (greatest `saved_at`; ties broken by the greater id), and stderr says which id was picked, for example `loaded 261205-k7q2 (newest of 3 named "auth-refactor"; rk context list --name auth-refactor shows the others)`. With a single match the note is `loaded 261205-k7q2`.
  <!-- clarified: newest-wins for a repeated name — the user chose it on 2026-12-05 over refusing with a list of ids and over unique names enforced at save -->
- **Output.** stdout is the file verbatim, header included: the header tells the loading agent where the context came from and where the original conversation file is. Nothing else is written to stdout.
- **No `--json` on `load` in v1.** The output is a Markdown document for an agent to read, like `rk skill <topic>`; its header is already machine-readable, and `rk context list --json` gives the structured record for any id.
- **Unknown id or name:** exit `1` with `no context with id <id>` or `no context named <name>`, plus the next step (`run rk context list`). This follows `rk cron rm` (`no entry <id>`, exit 1).
- **Exit codes:** `0` printed; `1` not found or unreadable; `2` usage.
- Output is bounded by construction: one file, at most the body cap plus the header (toolkit Principle 9).

### `rk context list`

```
rk context list [--name <name>] [--all] [--json]
```

- Read-only. An absent or empty directory is an empty listing with exit `0`.
- Rows are sorted newest first (`saved_at`, then id, descending).
- **Human table** (tabwriter, the `rk cron list` style): `ID`, `NAME`, `AGENT`, `BRANCH`, `SAVED` (the header's `saved_at`), with `-` for an absent value.
- **Bounded:** the table shows the newest 10 rows by default and then states the cut in the output (`… and N more; pass --all to list all`), exactly as `rk mux snapshot list` and `rk mux reap` do; `--all` prints every row. The cap is display-only.
- **`--name <name>`** keeps only the saves with that name (the same rule and exact match as `load`). It is the one filter v1 needs: it is how an agent sees every save behind a repeated name.
- **`--json`** emits every matching row inside the standard envelope, as an array (`[]` when empty, never `null`), with a fixed snake_case key set where an absent value is `""`:

  ```json
  {"ok": true, "result": [
    {"id": "261205-k7q2", "name": "auth-refactor", "saved_at": "2026-12-05T14:02:11Z",
     "agent": "claude", "agent_session": "claude:6f0d9e2a-…", "transcript": "/home/u/.claude/projects/…/6f0d9e2a-….jsonl",
     "cwd": "/home/u/code/app.worktrees/auth", "repo": "/home/u/code/app", "branch": "auth-refactor",
     "head": "04f6be4a…", "bytes": 3812, "path": "/home/u/.local/state/hexokit/contexts/261205-k7q2.md"}
  ]}
  ```

- **Tolerant load:** a file whose header is missing or does not parse is skipped with a one-line stderr diagnostic and does not fail the listing (the `rk cron list` posture).
- **Exit codes:** `0` listed (including empty); `1` directory unreadable for a reason other than absence; `2` usage.

### Family wiring, help and standards

- New files `app/backend/cmd/rk/context.go` (the family), `context_save.go`, `context_load.go`, `context_list.go` (the `cron*.go` layout); `rootCmd.AddCommand(contextCmd)` in `root.go`. The family is visible (not hidden): agents discover it by name, and `help-dump` picks it up by walking the tree, with no hand-maintained list.
- Each child wraps its own `Args` validator with `usageArgs(...)` at declaration, because `root.go`'s central wrap covers direct children of the root only.
- Help is layered (toolkit Principle 3): a one-line `Short`, a `Long` that says where files live, what is stamped and that a context is a summary, and a cobra `Example:` block per verb.
- `save` is the only writer and its name says so; `load` and `list` are read-only (Principle 5). Nothing is destructive, so there is no `--dry-run` and no confirmation.
- Every subprocess (`tmux` through `internal/tmux`, `git`) uses `exec.CommandContext` with a timeout in the 5 s helper class (Constitution I, § Process Execution). No inline tmux command construction in `cmd/rk`.
- `--quiet` (the root's persistent flag) drops the stderr chatter; ids, documents and errors still print.
- Before the change is complete, the surface is checked against `shll standards principles`, `help-dump`, `skill` and `readme-extraction`, and the result is recorded in `docs/memory/run-kit/toolkit-standards.md` at hydrate.

### Caller identity and git facts

Reuse the existing reader mechanism; do not add a second one.

- **Pane and server:** `os.Getenv("TMUX_PANE")`, accepted only when `tmux.ValidPaneID` passes, and the caller's own server from `callerContext()`. No `$TMUX_PANE` or no usable `$TMUX` means "not in a pane": `agent`, `agent_session` and `transcript` are omitted and no tmux command runs.
- **Identity:** `tmux.PaneFactsCtx(ctx, pane, server)` → `AgentProvider`, `AgentSessionRef`. This is the reconciled read `rk mux send` uses: it returns an identity only when the pane's agent state is known and its recorded process is alive, so a note saved by hand in a pane whose agent has exited is not attributed to that dead session. Reach it through a package-level seam (the `cronPaneSessionFn` pattern) so tests need no live tmux server.
- **Transcript pointer:** `transcript.Path(provider, ref)` for providers whose transcript is a file on disk. An error (`ErrNoAdapter`, `ErrInvalidRef`, `ErrTranscriptNotFound`) omits the field. **`save` must not spawn `opencode export` and must not stamp its disposable artifact path**: providers whose `TranscriptPath` is a request-time materialization are skipped. Express that inside `internal/transcript` (an optional capability or a small exported helper that reports a file-backed locator), not as a provider-name check in `cmd/rk`.
- **Git facts:** one bounded `git -C <cwd> rev-parse …` probe for `branch` and `head`, and `gitinfo.MainWorktreeRoot` for `repo`. A detached `HEAD` omits `branch`; an unborn branch omits `head`; no repository omits all three.
- Per Constitution X, rk derives everything it can; the agent pushes nothing but the body and an optional name.

### Skill bundle

- **New topic page**, canonical at `docs/site/skill/context.md`, served by `rk skill context` (and `shll skill hexokit context`). At most 150 lines, static-only. It follows the existing topic pages: an H1 `# HexoKit skill: context`, a one-paragraph "depth for one job" lead that links the core bundle as `../skill.md`, then the `command -v rk` gate. Content:
  - **What a context is:** a summary of the conversation plus notes, written by the outgoing agent for the next one. Not the conversation. The loading agent starts with a fresh window in any harness.
  - **Save:** write the body from the template below, then pipe it in, e.g.

    ```sh
    rk context save --name auth-refactor <<'EOF'
    # Auth refactor: move session checks into middleware
    …
    EOF
    ```

    stdout is the new id; report the id (and the name) to whoever asked for the handover. rk stamps the header (agent, session, conversation file, cwd, repo, branch, head, time); do not write those yourself.
  - **Load:** `rk context load <id-or-name>` — always pass the id or the name you were given; there is no "latest". A name that was saved more than once loads the newest and stderr says which id; `rk context list --name <name>` shows all of them. After loading: compare the header's `repo`, `branch` and `head` with the checkout you are in and say so if they differ; treat the body as the previous agent's briefing to verify against the repository; the `transcript` path is there to search when the summary missed a detail, not to read whole.
  - **List:** `rk context list [--name <name>] [--all] [--json]`.
  - **Rules for the body:** a summary, not a transcript (the cap is 64 KiB and `save` refuses more); no secrets — the file is private but will be read into another agent's window; no code or diffs — commit or otherwise park the work in git and name the branch, files and any uncommitted paths under "Current state".
  - **Contracts:** stdout/stderr split, the exit codes, where files live (`${XDG_STATE_HOME:-$HOME/.local/state}/hexokit/contexts/`, one file per save, never overwritten, not pruned), same host only, and that the commands need a shell (over MCP only this page is reachable).
  - **The body template**, reproduced on the page as the suggested sections:

    ```markdown
    # <one line: what this work is>

    ## Goal
    What the user wants, in their terms. What "done" looks like.

    ## Current state
    What is finished, what is in progress, what is verified and what is only assumed.
    Name branches, files, PRs and commands.

    ## Decisions and why
    Each decision with its reason, including the options that were rejected.

    ## Next steps
    In order. The first one should be startable without reading anything else.

    ## Things that failed
    Approaches that were tried and did not work, and why, so they are not repeated.

    ## Standing instructions from the user
    Rules the user gave that still apply (scope limits, style, things not to touch), quoted where possible.
    ```

- **Core bundle** (`docs/site/skill.md`, 120 of 150 lines today): one new line in the Topics index, e.g. `- **save your working context for another agent, or load one** (user says "save your context", "hand this over", "pick up from <name>") → `rk skill context``, and `context save` → `{id, name, path, bytes}` added to the existing sentence that lists the `--json` receipt verbs. `TestSkillCoreIndexesEveryTopic` requires the literal `` `rk skill context` ``.
- **Embed and sync:** a `sync` row in `scripts/sync-skill.sh`; the committed copies `app/backend/cmd/rk/skill/context.md` and the refreshed `skill.md`; in `cmd/rk/skill.go` a `//go:embed skill/context.md` variable and a `"context"` entry in `skillTopics` (which feeds the `Topics:` help line and `rk skill topics`); a `context` row in the table of `TestSkillTopicsPrintByteIdentical`.

### MCP

**`rk context` gets no MCP tool in this change.** `docs/specs/mcp.md` Principle 2 is "allowlist, default-excluded — new verbs ship unexposed". There is a second reason to wait: contexts are private notes, and the MCP surface is reachable by remote chat clients, so exposing `load` should be a deliberate later decision with its own policy rows.

The one MCP edit is forced by the new topic page: add `"context"` to `skillTopicIDs` in `app/backend/internal/mcp/policy.go` (kept in the order `skillTopicNames()` returns, i.e. sorted). `docs/specs/mcp.md` needs no row.

### Constitution

Amend Principle II in `fab/project/constitution.md` with one sentence, appended to the paragraph that begins "The line is drawn by *whose* state it is":

> Agent context notes also live in the state home (`contexts/`, written by `rk context save`): each is a note one agent wrote for the next, the CLI creates it and the daemon neither reads nor writes it, and it is never a source of truth for session state — deleting one loses that note and changes nothing else.

Bump the footer to **Version 2.6.0** and set **Last Amended** to the date the change lands (earlier amendments bumped the minor version inside the feature change that needed them: 2.3.0 → 2.4.0 → 2.5.0). The rest of II already holds: plain files, no database, nothing the daemon must rebuild.

### Home migration

Add `"contexts"` to `stateCopySet` in `app/backend/internal/homemigrate/homemigrate.go` and update its comment (cron entries are user intent, snapshots are recovery backups, contexts are agent-written notes). The same set drives `stateHomeDataHold` in `legacyhomes.go`, so a legacy state home that still holds the only copy of `contexts/` is no longer deleted.

### Docs

- `README.md` § Command reference: a row such as ``| `rk context` | Save and load an agent's working context as a note (`save`, `load`, `list`) — a summary another agent can pick up, in any harness. |``. README and `docs/site/**` edits follow `shll standards readme-extraction` (no relative links leaving `docs/site/`, no page named `overview`, `readme` or `commands`).
- `docs/specs/cli-layering.md` § "Stays flat (deliberately)": one bullet naming `context` as a flat root family (three verbs over a state-home store; no daemon dependency).
- `fab/plans/sahil/26-12-05-agent-context.md`: a short note directly under the header blockquote, for example:

  > **Scope narrowed (2026-12-05).** A follow-up `/fab-discuss` session cut this plan down to saving and loading a context note on one host: change `261205-5g9b-rk-context-save-load`. That change does not build on #1258. It settles Q1 (a context is a summary plus notes, never the transcript) and Q4 (top-level `rk context save|load|list`). Usage numbers (Q5, Q6), the dashboard (Q7), #1258 itself (Q8) and cross-host moves (C6) are not part of it, and the step table below is stale. "Machine layer" in this doc is what is now called the Conductor.

  Nothing else in the plan doc changes.

### Tests

New behavior ships with tests (`fab/project/code-quality.md`), run through `just test-backend` and `just lint`:

- **`internal/agentcontext`:** id grammar and generation; header encode/parse round-trip, including a `cwd` and a branch with YAML-significant characters; omitted fields are absent keys; directory `0700` and file `0600`; exclusive publish (an existing id is never replaced; collision retries); body cap boundary (exactly the cap saves, cap + 1 is refused); empty, whitespace-only, non-UTF-8 and NUL bodies refused; name rule, including an id-shaped name refused; load by id; load by name with one match, with several (newest wins, id tie-break) and with none; traversal-shaped arguments (`../x`, `a/b`, `/etc/passwd`) rejected before any filesystem access; list ordering, `--name` filter, a corrupt-header file skipped with a diagnostic, temp and foreign files ignored, an absent directory listing empty.
- **`cmd/rk`:** `save` prints only the id on stdout and the note on stderr; `--json` receipt shape; terminal-stdin refusal; outside a pane the three identity fields are absent and no tmux read happens; inside a pane (seams) `agent`, `agent_session` and `transcript` are stamped; an opencode identity stamps no `transcript` and spawns nothing; a failed pane or git read still saves; `load` stdout is the file byte for byte and the stderr note names the picked id; exit classes through `exitCode()` (usage `2`, not found `1`); `list` cap, truncation notice, `--all`, `--json` (`[]` when empty); the `help-dump` tree contains `context` with exactly `save`, `load`, `list`.
- **Skill:** the existing drift-guard, budget, topic-index and `Topics:` help tests cover the new page once it is registered; `TestSkillTopicEnumMatchesTopics` covers the MCP mirror. Extend the fenced-command drift guard (today `TestSkillRestoreTopicCommandsResolve`, restore page only) so the `rk context …` commands shown on the new page must resolve in the live tree.
- **`internal/apphome`:** `ContextsDir()` under `XDG_STATE_HOME` and under the fallback.
- **`internal/homemigrate`:** a legacy `contexts/` is carried into the new state home, and its presence holds the legacy home.

### PR evidence

CLI only, nothing observable in the web UI or the desktop shell. The PR body states `No recording: CLI only, no UI behavior` and describes the validation: the test gates above, plus a manual round trip on a throwaway `XDG_STATE_HOME` (save from a pipe, list, load by id, load by name, refusal cases with their exit codes).

### Explicitly out of scope

Cross-host transfer; the context-usage number and any threshold policy; who tells an agent to save (operator or Conductor policy); any dashboard or web UI surface; a fallback where a second agent summarizes a dead or full agent's conversation file; delete and prune; MCP tools for `rk context`. PR #1258 and its branch are not touched and its author is not contacted.

## Affected Memory

- `run-kit/agent-context`: (new) the contexts store under the state home, the file format and header fields, the `rk context save|load|list` contracts (ids, names, cap, exit codes), the caller-identity read, and the design decisions with their rejected alternatives
- `run-kit/architecture/cli`: (modify) add the `context` family to the CLI subcommand table
- `run-kit/toolkit-standards`: (modify) record the new-surface check for `rk context` and the `context` skill topic, and that the name `context` is reused after the 260718 deletion
- `run-kit/configuration`: (modify) state-home layout gains `contexts/` (`apphome.ContextsDir()`), and `contexts` joins the migration copy set
- `run-kit/mcp`: (modify) `skill_topic` enum gains `context`; `rk context` is deliberately unexposed in v1
- `run-kit/agent-send`: (modify) only if `internal/transcript` gains the file-backed-locator capability or helper

## Impact

- **New code:** `app/backend/internal/agentcontext/` (store) and `app/backend/cmd/rk/context*.go` (family and three verbs), with tests.
- **Edited code:** `cmd/rk/root.go` (register the family); `cmd/rk/skill.go` and `cmd/rk/skill_test.go` (topic); `internal/apphome/apphome.go` (`ContextsDir`); `internal/homemigrate/homemigrate.go` (`stateCopySet`); `internal/mcp/policy.go` (`skillTopicIDs`); `internal/transcript` (a small file-backed-locator seam); `scripts/sync-skill.sh`.
- **Docs:** `docs/site/skill/context.md` (new), `docs/site/skill.md`, the embedded copies under `app/backend/cmd/rk/skill/`, `README.md`, `docs/specs/cli-layering.md`, `fab/project/constitution.md`, `fab/plans/sahil/26-12-05-agent-context.md`.
- **Reused, not reimplemented:** `internal/tmux` (`PaneFactsCtx`, `ValidPaneID`, `OriginalTMUX`), `cmd/rk/owntab.go` `callerContext()`, `internal/transcript.Path`, `internal/gitinfo.MainWorktreeRoot`, `internal/validate.ValidateIdentifier`, `internal/fsatomic`, `outputSink` / `Envelope`, `usageError` / `usageArgs`, `isTerminal`.
- **No daemon, API, frontend or desktop change.** The daemon never reads `contexts/`. No new dependency (`gopkg.in/yaml.v3` and `golang.org/x/term` are already in `go.mod`).
- **Disk:** files accumulate without pruning; each is at most 64 KiB of body plus a header of a few hundred bytes. `list --json` grows with the directory.
- **External leftovers, not edited here:** the shll repo's `skill` standard prose still describes the old `run-kit context`.

## Open Questions

None. Nothing was deferred, and the two decisions that stood on working defaults (newest-wins for a repeated name, and the `{YYMMDD}-{xxxx}` id format) were confirmed by the user on 2026-12-05; see § Clarifications.

## Clarifications

### Session 2026-12-05

| # | Question | Answer |
|---|----------|--------|
| 13 | For `rk context load <name>`: what should happen when several saved contexts share that name? | Newest wins: load the most recent save with that name and print the picked id on stderr. Rejected: refuse and list the ids; names unique at save. |
| 11 | What should a saved context's id look like? | `{YYMMDD}-{xxxx}`, for example `261205-k3f9`. Rejected: four random characters only; date, time and four random characters. |

### Session 2026-12-05 (bulk confirm)

| # | Action | Detail |
|---|--------|--------|
| 8 | Confirmed | — |
| 10 | Confirmed | — |
| 14 | Confirmed | — |
| 17 | Confirmed | — |
| 21 | Confirmed | — |
| 22 | Confirmed | — |
| 6 | Confirmed | — |
| 7 | Confirmed | — |
| 12 | Confirmed | — |
| 15 | Confirmed | — |
| 16 | Confirmed | — |
| 20 | Confirmed | — |
| 24 | Confirmed | — |
| 25 | Confirmed | — |
| 26 | Confirmed | — |

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | A context is a summary of the conversation plus notes; never the full conversation, never code or a diff | Discussed — user's own words ("Context = summary of conversation + notes. NOT the full conversation"); the transcript and the transcript+note+git bundle were rejected | S:100 R:60 A:95 D:95 |
| 2 | Certain | Scope is saving and loading on one host; cross-host transfer, the usage number, the dashboard and PR #1258 are out | Discussed — user: "Lets scope this task only to saving and loading context… Ignore 1258… Ignore the dashboard. Ignore the number" | S:100 R:90 A:95 D:95 |
| 3 | Certain | The family is top-level `rk context` with `save`, `load`, `list`; the name is reused after the old `rk context` was deleted in 260718-icxz | Discussed — user decision 4 ("Once we have rk context …"). Code check: the name is free today; the reuse and the stale shll standard prose are surfaced, not reinterpreted | S:95 R:65 A:90 D:90 |
| 4 | Certain | `load` always takes an id or a name; there is no no-argument form | Discussed — user rejected "latest for repo + branch" as unsafe: "the agent should always know the name or id" | S:100 R:90 A:95 D:95 |
| 5 | Certain | Files live in `<state home>/contexts/` (new `apphome.ContextsDir()`), one file per save, never overwritten, dir `0700`, files `0600` | Discussed — location accepted with "proceed"; the modes were only suggested, but `internal/cron` and `internal/operator` already use exactly these for private agent payloads | S:80 R:70 A:90 D:85 |
| 6 | Confident | The file is Markdown with a YAML header carrying `schema_version: 1`; JSON was rejected | Clarified — user confirmed | S:95 R:60 A:85 D:85 |
| 7 | Confident | Header field names: `id`, `name`, `saved_at`, `agent`, `agent_session`, `transcript`, `cwd`, `repo`, `branch`, `head`; underivable fields are absent keys | Clarified — user confirmed | S:95 R:60 A:70 D:65 |
| 8 | Confident | `cwd` is the caller's `os.Getwd()`; `repo` is the main checkout root (`gitinfo.MainWorktreeRoot`), so all worktrees of one repository share it | Clarified — user confirmed | S:95 R:70 A:65 D:50 |
| 9 | Certain | The caller's identity comes from `$TMUX_PANE` + `callerContext()` + `tmux.PaneFactsCtx` (the reconciled read), not from a new mechanism | The description asked to reuse the existing one; the code shows `rk agent hook` is the writer and these are the readers (`mux send`, `cron add`) | S:70 R:85 A:90 D:75 |
| 10 | Confident | rk stamps the original conversation file's path as `transcript` (pointer only), for file-backed providers; never for opencode (export artifact) or copilot (no adapter) | Clarified — user confirmed | S:95 R:90 A:55 D:55 |
| 11 | Confident | Id is `{YYMMDD}-{xxxx}` (UTC date, four random `a-z0-9`), file name `<id>.md`, the name kept only in the header | Clarified — user confirmed | S:95 R:50 A:55 D:45 |
| 12 | Certain | `--name` is optional, may repeat, must pass `validate.ValidateIdentifier` (≤ 64 chars) and must not look like an id | Clarified — user confirmed | S:95 R:80 A:80 D:70 |
| 13 | Confident | `load <name>` with a repeated name loads the newest and reports the picked id on stderr | Clarified — user confirmed | S:95 R:85 A:25 D:35 |
| 14 | Confident | The body cap is 64 KiB (65 536 bytes); empty, whitespace-only, non-UTF-8 and NUL bodies are refused | Clarified — user confirmed | S:95 R:95 A:50 D:50 |
| 15 | Certain | `save` reads stdin, refuses a terminal stdin, prints only the id on stdout, and offers `--json` with the receipt `{id, name, path, bytes}` | Clarified — user confirmed | S:95 R:85 A:85 D:75 |
| 16 | Confident | `load` prints the file verbatim (header and body) and has no `--json` in v1 | Clarified — user confirmed | S:95 R:90 A:65 D:60 |
| 17 | Confident | `list`: newest first; table `ID NAME AGENT BRANCH SAVED`; 10-row display cap with a stated cut and `--all`; `--name` filter; `--json` emits every row with a fixed key set | Clarified — user confirmed | S:95 R:85 A:75 D:60 |
| 18 | Certain | Exit codes are `0` / `1` / `2`: input validation is usage (`2`); an unknown id or name is operational (`1`) | Toolkit Principle 4 and the repo's own split (`usageError` for bad values, `rk cron rm` → `no entry <id>` exit 1) | S:60 R:85 A:95 D:85 |
| 19 | Certain | No delete and no pruning in v1; files accumulate | Discussed — accepted with "proceed" | S:85 R:90 A:85 D:90 |
| 20 | Certain | Publishing a context is atomic and exclusive (no partial file, no replaced id); the mechanism is left to the plan | Clarified — user confirmed | S:95 R:85 A:85 D:75 |
| 21 | Confident | Constitution II gains one sentence naming `contexts/` and whose it is; version 2.6.0 | Clarified — user confirmed | S:95 R:85 A:60 D:55 |
| 22 | Certain | No MCP tool for `rk context` in v1; only the `skill_topic` enum mirror gains `context` | Clarified — user confirmed | S:95 R:90 A:85 D:80 |
| 23 | Certain | A new `context` skill topic (canonical `docs/site/skill/context.md`) carries the save/load instructions and the body template; the core bundle indexes it | Discussed — user decision 5; the mechanics are fixed by `shll standards skill` and the repo's drift-guard tests | S:90 R:85 A:90 D:85 |
| 24 | Certain | `contexts` joins `homemigrate`'s `stateCopySet` | Clarified — user confirmed | S:95 R:85 A:85 D:80 |
| 25 | Certain | The store is a new `internal/agentcontext` package with thin `cmd/rk/context*.go` verbs | Clarified — user confirmed | S:95 R:85 A:85 D:70 |
| 26 | Certain | The plan doc gets a short "scope narrowed" note as part of this change; nothing else in it changes | Clarified — user confirmed | S:95 R:95 A:70 D:75 |

26 assumptions (16 certain, 10 confident, 0 tentative, 0 unresolved).
