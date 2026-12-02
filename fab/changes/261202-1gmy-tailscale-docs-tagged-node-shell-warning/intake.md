# Intake: Tailscale docs — already-tagged node path; a runner URL is a shell

**Change**: 261202-1gmy-tailscale-docs-tagged-node-shell-warning
**Created**: 2026-12-02

## Origin

> Execute step H2 (Tailscale docs: already-tagged node path; a runner URL is a shell) of the plan at
> /Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-install-and-autostart-fixes.md. Read the whole
> plan first (Decisions and Rules bind you), then implement only the H2 Brief.

One-shot `/fab-new` dispatch from the install-and-autostart-fixes plan (step H2, size S, no dependencies).
The plan's H2 brief, verbatim:

> ### H2 — Tailscale access docs (hexokit, docs only)
>
> - `docs/site/install.md` § Custom hostname: add the path for a node that already has a tag (for example
>   `tag:dev`). Skip the re-tag steps, since the service host only needs some tag, and warn that
>   `tailscale up --advertise-tags` resets other prefs. Keep the existing operator (`sudo tailscale set
>   --operator=$USER`) step.
> - Next to the existing Funnel warning: anyone who can reach the dashboard gets a terminal as the daemon's
>   user, so grant the service to trusted devices only. Link `guides/access-model.md` rule 7.
> - `No recording: documentation`.

Plan decisions that bind this step: `rk tailscale serve` helper is **parked** (Constitution IV) — items 9
and 11 are docs only. Plan rule 2: hexokit steps are fab changes (so the micro-change backstop does not
apply — the plan is the explicit go-ahead). Plan rule 6: docs describing toolkit behavior are checked against
`shll standards`. Plan rule 7: docs-only steps say `No recording: <reason>`.

**Clarified during intake (user answer):** `guides/access-model.md` lives in the user's **private**
`sahil87/lifetracker` repo (verified: `gh repo view` → `PRIVATE`) and describes the user's personal machine
classes. The user chose **"Inline, no link"**: state rule 7's substance in the public docs, with no
reference to lifetracker. Rejected: linking the private file (a 404 for every other reader) and writing a
new public access-model guide (beyond the brief's scope).

Source todo items (lifetracker `hexokit_todo.md` items 9 and 11): the Custom hostname steps re-tag the node
`tag:server` via `tailscale up`, which is wrong for a node that already has its own tag (`tag:dev` on
ws-01/02/03), and the re-tag would drop other prefs; and the Tailscale section should say a runner URL is a
shell, next to the existing Funnel warning.

## Why

1. **Wrong instructions for tagged nodes.** `docs/site/install.md` § "Advanced: Custom hostname" always
   tells the reader to define `tag:server` and run `sudo tailscale up --advertise-tags=tag:server
   --operator=$USER`. On a node that is already tagged (the user's dev VMs are `tag:dev`), that command
   **replaces** the node's tags — `tag:dev` becomes `tag:server` — so every ACL grant written for `tag:dev`
   stops applying to it, and `tailscale up` re-applies the full pref set (any non-default pref not restated
   makes it error, or with `--reset` reverts to default). A Tailscale Service host only needs *some* tag,
   so the re-tag is unnecessary and harmful on those nodes.
2. **The security consequence is understated.** HexoKit has no login: whoever can reach the dashboard URL
   gets a terminal on the host as the daemon's user. The docs only warn about this for Funnel ("Only use
   this if you understand the security implications"), not for tailnet Serve / Service grants, where the
   same exposure applies to every device the grant admits.
3. **Why docs only:** the plan parks the `rk tailscale serve` helper under Constitution IV (minimal
   surface). Fixing the docs closes both items without new CLI surface.

If unfixed, users with tagged nodes follow the steps and silently break their own ACLs, and users grant
the runner service tailnet-wide without realizing it hands out a shell.

## What Changes

All edits are in **`docs/site/install.md`**, section `## Tailscale HTTPS` (currently lines ~151–237). No
code, no CLI surface, no README change required (README § "Drive it from your phone" already links
`docs/site/install.md#tailscale-https` for the custom hostname / Funnel content; it stays as is).

### 1. § "Advanced: Custom hostname" — add the already-tagged path

Current structure (keep the existing untagged path and its five numbered steps intact in substance):

```
Services need a tagged node. Do these in order:
1. Define the `tag:server` tag. …
2. Re-register the node with the tag. … sudo tailscale up --advertise-tags=tag:server --operator=$USER
3. Add the HTTPS endpoint. … svc:runner1 … tcp:443
4. Serve: tailscale serve --bg --service=svc:runner1 http://localhost:6123
5. Approve the service. …
> Note: Tagging a node drops its user-identity association …
> Tip: autoApprovers … "svc:runner1": ["tag:server"]
```

Required changes:

- Change the lead-in so it branches on whether the node is already tagged. State that a service host
  only needs **a** tag — any tag works, `tag:server` is just the name these steps create. Tell the reader
  how to check: the node's row in the [machines console](https://login.tailscale.com/admin/machines)
  shows its tags (a CLI check such as `tailscale status --json` → `.Self.Tags` may be added if verified to
  exist; otherwise console only).
- **Already tagged (e.g. `tag:dev`)**: skip steps 1–2 and start at step 3. Keep the node's existing tag.
  The operator step from § Prerequisites (`sudo tailscale set --operator=$USER`) still applies and stays
  documented once (in Prerequisites — do not remove or duplicate it).
- **Warning on the re-tag step** (step 2, or adjacent to the branch): do **not** run `tailscale up
  --advertise-tags` on a node that already has a tag. It replaces the node's existing tags (so grants
  that name the old tag stop matching) and `tailscale up` re-applies the whole pref set — any
  non-default pref you don't restate makes it fail, or with `--reset` reverts to its default. Keep the
  existing explanation that `--operator` is restated in step 2's command for that reason.
- **Untagged path**: steps 1–5 unchanged in substance.
- The existing **Note** ("Tagging a node drops its user-identity association …") applies to the untagged
  path only (an already-tagged node has no user identity to lose) — scope it accordingly.
- The **autoApprovers Tip**: say to list the node's own tag (`tag:server` in these steps, or e.g.
  `tag:dev` for an already-tagged node). The JSON example may keep `tag:server` with that sentence, or
  show the tag as the host's tag.

Keep the section's tone and formatting conventions: numbered bold-lead steps, `sh` fenced blocks,
`> **Note:**` / `> **Tip:**` / `> **Warning:**` blockquotes, admin-console links.

### 2. Next to the Funnel warning — a runner URL is a shell

Current end of the section:

```
### Advanced: Public access (Funnel)
…
tailscale funnel --bg http://localhost:6123
> **Warning:** Funnel makes your terminal relay publicly accessible. Only use this if you understand the security implications.
```

Add a warning adjacent to the existing Funnel warning (the Funnel warning itself stays; it may be
sharpened to say Funnel hands the shell to the whole internet). Substance of the new warning — rule 7
stated inline, **no link** (user decision):

- HexoKit has no login. Anyone who can reach the dashboard URL gets a terminal on that host as the
  daemon's user — the same as an SSH session.
- So grant the Serve endpoint / `svc:` service only to devices you trust at least as much as the host,
  never to a less-trusted device or tag. Each Tailscale grant that reaches the service is a grant of a
  shell.
- With Funnel, that set is everyone on the internet.

Wording is authored at apply; it must cover tailnet Serve and Services, not only Funnel.

### 3. Validation

- Docs-only: render-check the Markdown (headings, numbered list continuity, fenced blocks inside list
  items indented as today, blockquote JSON block intact).
- Anchors: `#tailscale-https` (linked from README.md:168) must survive — do not rename the
  `## Tailscale HTTPS` heading. Renaming `### Advanced: Custom hostname` / `### Advanced: Public access
  (Funnel)` is allowed only if nothing links them (`git grep` for the anchors first).
- `shll standards` check (Constitution § Toolkit Standards, plan rule 6): `readme-extraction` (docs/site
  structure) and `install-composition` (install docs centralized on hexokit.com) — confirm the edit
  doesn't conflict; no CLI/help surface changes.
- PR body: `No recording: documentation`.

## Affected Memory

None. No memory or spec file documents `docs/site/install.md`'s Tailscale section (verified by grep over
`docs/memory/` and `docs/specs/` for "Custom hostname", "svc:runner1", "advertise-tags"). The change alters
no system behavior.

## Impact

- **Files**: `docs/site/install.md` only.
- **Downstream**: hexokit-site's scheduled puller copies `docs/site/install.md` to
  `content/hexokit/site/install.md` on hexokit.com — no action needed in hexokit-site.
- **Code / APIs / CLI**: none. The `rk tailscale serve` helper stays parked (plan decision).
- **Evidence**: no recording (documentation).

## Open Questions

None outstanding — the link question was asked and answered (inline, no link).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is docs-only, `docs/site/install.md` § Tailscale HTTPS; no `rk tailscale serve` helper | Plan Decisions table parks the helper (Constitution IV); H2 brief says "docs only" | S:95 R:95 A:95 D:95 |
| 2 | Certain | State rule 7's substance inline; do not link `guides/access-model.md` or lifetracker | Asked — user chose "Inline, no link" after verifying lifetracker is private | S:95 R:90 A:95 D:95 |
| 3 | Certain | Keep the operator step (`sudo tailscale set --operator=$USER`) documented once in § Prerequisites | Brief: "Keep the existing operator step"; it already lives in Prerequisites | S:90 R:95 A:90 D:90 |
| 4 | Certain | Already-tagged path = skip steps 1–2, keep the node's tag, continue at step 3; untagged path unchanged | Brief: "Skip the re-tag steps, since the service host only needs some tag" | S:90 R:90 A:80 D:80 |
| 5 | Confident | Warn that `tailscale up --advertise-tags` replaces existing tags and re-applies the full pref set (error unless restated; `--reset` reverts) | Brief asks to warn it "resets other prefs"; the existing doc already states the restate-or-error behavior; phrasing covers both modes accurately | S:80 R:90 A:70 D:75 |
| 6 | Confident | Scope the "tagging drops user identity" Note to the untagged path and make the autoApprovers Tip use the host's own tag | Both currently assume `tag:server`; leaving them unscoped would contradict the new tagged path | S:65 R:90 A:80 D:75 |
| 7 | Confident | The shell warning sits next to the Funnel warning but is worded to cover tailnet Serve and Services too | Brief places it "next to the existing Funnel warning"; the exposure applies to every grant, not just Funnel | S:80 R:90 A:75 D:70 |
| 8 | Certain | Keep `## Tailscale HTTPS` heading (README links `#tailscale-https`); no README edit | README.md:168 anchor; README already routes custom-hostname/Funnel readers to install.md | S:75 R:90 A:90 D:85 |
| 9 | Certain | No memory or spec updates | grep found no memory/spec covering this docs section; no behavior change | S:80 R:85 A:85 D:85 |

9 assumptions (6 certain, 3 confident, 0 tentative, 0 unresolved).
