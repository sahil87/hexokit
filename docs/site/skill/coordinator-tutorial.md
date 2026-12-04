# Start a coordinator

```text
Choose a dispatch machine → preview setup → install → open coordinator
                                      └→ private records → seat cards → handovers
```

## Choose where it runs

| Placement | Run setup in the project directory on | Starter |
|---|---|---|
| One machine | The machine where you work | `single` |
| Laptop plus an always-on box | The always-on box. Use the laptop as the owner dashboard or a reachable worker. | `paired` |

Both starters use attended ask mode, a zero paid budget and six disabled unattended features. The paired starter keeps its initial worker seats on the dispatch host so a sleeping laptop does not interrupt them.

## Install from the project directory

```sh
rk agent setup --coordinator single --dry-run
rk agent setup --coordinator single --yes
```

The coordinator dry run checks setup on the dispatch machine and reports the planned destinations, seat count and hook changes. Existing settings, hook commands and shell startup contents stay private. The preview writes nothing.

Use `paired` in both commands for the two-machine placement. Omit `--yes` to review the interactive write prompts. Confirm the config, store and records destinations. The same invocation installs the coordinator skill pointer and hooks for detected harnesses. Restart those sessions after setup and complete the harness's native hook trust review when required.

Inside a Git worktree, setup uses its root even when invoked from a subdirectory. On a new project it writes the selected starter there as `coordinator.yaml`. The generated file is local to that checkout: keep it untracked. To share defaults, commit a neutral starter without a personal records path. If the project config or its fallback `~/.config/hexokit/coordinator.yaml` already exists, setup reads it and keeps its content. Set the owner's timezone and the seats’ names, roles, areas, machines, tmux servers and targets in the config. Replace the neutral harness names with the actual worker executables. Check each target on its own machine. Run the same setup command again to create any new cards. For a worker on another machine, run ordinary `rk agent setup` there for its hooks. The paired starter assumes the dispatch box is local to the coordinator.

## Find the private files

- The state home is `$XDG_STATE_HOME/hexokit`, or `~/.local/state/hexokit` by default. Setup creates empty `coordinator/grants.jsonl` and `coordinator/assignments.jsonl` when missing. Existing streams are preserved.
- The printed records path defaults to `coordinator/records/<project-id>/` under that state home. The ID is the SHA-256 of the canonical worktree root, or the project directory outside Git. Separate worktrees get distinct defaults. For an existing config without a records location, add the printed `records_dir:` line before starting the coordinator. An existing config's custom private records path requires explicit confirmation, e.g. `rk agent setup --coordinator single --coordinator-records "$HOME/private/project-a" --yes` after checking `records_dir`. Choose owner-only storage outside worktrees and synchronized folders.
- Each seat's permanent card lives at `seats/<seat-id>.md` inside the records folder. The ID is the SHA-256 of its exact name in UTF-8. Enter standing rules, lessons and pitfalls. At each handover append the seat’s session number and links to that session's private handover and transcript. Rerunning setup preserves this history.
- The empty local streams grant no authority. For authenticated unattended operation on Linux the administrator must separately provision the protected runtime store, distinct identities and fixed host policy. Follow the deployment prerequisites in `rk skill coordinator`. Keep the laptop and dispatch host’s private records separate.

If setup reports a group- or world-writable ancestor, inspect the named directory. For an owner-controlled directory intended for one account, the diagnostic prints the exact `chmod go-w` command for that path. For shared directories, select a separate private state home or records location. Setup leaves existing permissions untouched.

## Start and answer a question

In a managed tmux session in the project, run `rk coordinator` to open the coordinator seat. For an existing agent, invoke `/coordinator`. In a Fab project startup loads `/fab-discuss` first. Review the effective mode, seat list and next step. Assign a small attended task with an explicit stop rule.

Open the coordinator’s own terminal tab in the HexoKit phone dashboard. On versions offering `coordinator-view` in `rk skill topics`, use `rk skill coordinator-view` for the status and waiting report. When a question appears, read its recommendation and options and enter its ID and choice directly there. Close it only after the coordinator matches your answer to the current question. Use `rk skill coordinator-templates` for the worker brief, seat card and first handover.

To remove managed harness hooks and pointers, use `rk agent setup --uninstall`. Configuration, grants, records and cards stay available to their owner.
