# Plan: Tailscale docs — already-tagged node path; a runner URL is a shell

**Change**: 261202-1gmy-tailscale-docs-tagged-node-shell-warning
**Intake**: `intake.md`

## Requirements

### Install docs: Tailscale custom hostname

#### R1: Already-tagged node path
`docs/site/install.md` § "Advanced: Custom hostname" MUST tell the reader that a service host only needs
**a** tag (any tag; `tag:server` is just the one these steps create), MUST say how to check whether the
node is already tagged (the machines console, or `tailscale status --json` → `.Self.Tags`), and MUST tell
an already-tagged node to skip the define-tag and re-tag steps and continue with the endpoint/serve/approve
steps while keeping its existing tag. The untagged path's steps SHALL remain intact in substance.

- **GIVEN** a node already tagged `tag:dev`
- **WHEN** the reader follows § Custom hostname
- **THEN** the docs direct them to skip steps 1–2 and start at the endpoint step, keeping `tag:dev`
- **AND** an untagged node still follows steps 1–5 as before

#### R2: Re-tag warning
The docs MUST warn not to run `tailscale up --advertise-tags` on a node that already has a tag: it
replaces the node's tags (grants naming the old tag stop matching), and `tailscale up` treats its flags as
the complete settings set — it errors if an unspecified flag would change a setting, and with `--reset`
reverts unspecified settings to defaults. The existing explanation that `--operator` is restated in the
step-2 command SHALL be kept.

- **GIVEN** a reader on an already-tagged node
- **WHEN** they read the re-tag step
- **THEN** a warning explains the tag replacement and the restate-or-reset behavior of `tailscale up`

#### R3: Operator step kept once
The operator step (`sudo tailscale set --operator=$USER`) MUST stay documented in § Prerequisites and
SHALL NOT be removed or duplicated; the already-tagged path relies on it.

- **GIVEN** an already-tagged node
- **WHEN** the reader skips steps 1–2
- **THEN** the operator prerequisite still applies and is documented exactly once as a standalone step

#### R4: Tag-dependent notes scoped
The "Tagging a node drops its user-identity association" note MUST be scoped to the untagged path, and the
`autoApprovers` tip MUST tell the reader to list the service host's own tag (e.g. `tag:dev` for an
already-tagged node).

- **GIVEN** an already-tagged node using `autoApprovers`
- **WHEN** the reader copies the tip
- **THEN** the text tells them to use their node's tag, not `tag:server`

### Install docs: runner access warning

#### R5: A runner URL is a shell
Next to the existing Funnel warning, the docs MUST state that HexoKit has no login, so anyone who can
reach the dashboard URL gets a terminal on the host as the daemon's user, and MUST recommend granting the
Serve endpoint / `svc:` service only to devices trusted at least as much as the host. The wording SHALL
cover tailnet Serve and Services, not only Funnel. It SHALL NOT link `guides/access-model.md` or the
lifetracker repo (user decision).

- **GIVEN** a reader setting up Serve, a Service, or Funnel
- **WHEN** they reach the Funnel section's warnings
- **THEN** they see that every grant reaching the dashboard is a grant of a shell, and with Funnel that is the whole internet

#### R6: Anchors preserved
The `## Tailscale HTTPS` heading (linked as `#tailscale-https` from `README.md`) MUST NOT be renamed.

- **GIVEN** README.md links `docs/site/install.md#tailscale-https`
- **WHEN** the change lands
- **THEN** the anchor still resolves

### Non-Goals

- `rk tailscale serve` helper — parked by the plan (Constitution IV).
- README.md edits — it already routes custom-hostname / Funnel readers to install.md.
- A public access-model guide — rejected at intake.

## Tasks

### Phase 2: Core Implementation

- [x] T001 Rewrite the lead-in of `docs/site/install.md` § "Advanced: Custom hostname" to branch on tagged vs untagged (how to check; any tag works; already tagged → skip to step 3), add the re-tag warning to step 2, and keep steps 1–5 in substance <!-- R1 --> <!-- R2 --> <!-- R3 -->
- [x] T002 Scope the user-identity Note to the untagged path and make the `autoApprovers` Tip name the host's own tag in `docs/site/install.md` <!-- R4 -->
- [x] T003 Add the "a runner URL is a shell" warning next to the Funnel warning in `docs/site/install.md`, worded for Serve, Services and Funnel, no lifetracker link <!-- R5 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Verify anchors (`#tailscale-https`, any links to the sub-headings), Markdown structure (list continuity, indented fences, blockquote JSON), and check against `shll standards` readme-extraction / install-composition <!-- R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: § Custom hostname states any tag works, how to check the node's tags, and that an already-tagged node skips steps 1–2
- [x] A-002 R2: A warning explains `tailscale up --advertise-tags` replaces existing tags and requires restating settings (or `--reset` reverts them)
- [x] A-003 R3: `sudo tailscale set --operator=$USER` remains in § Prerequisites, once
- [x] A-004 R4: The user-identity Note is scoped to the untagged path; the autoApprovers Tip names the host's own tag
- [x] A-005 R5: A warning beside the Funnel warning says anyone reaching the dashboard gets a terminal as the daemon's user and recommends trusted-device-only grants, covering Serve/Services/Funnel

### Scenario Coverage

- [x] A-006 R1: Following the doc on a `tag:dev` node never instructs running `tailscale up --advertise-tags`

### Edge Cases & Error Handling

- [x] A-007 R6: `## Tailscale HTTPS` heading unchanged; no in-repo link to a renamed sub-heading is broken
- [x] A-008 R5: No link to `guides/access-model.md` or lifetracker appears in the docs

### Code Quality

- [x] A-009 Pattern consistency: New prose follows the section's conventions (bold-lead numbered steps, `sh` fences, `> **Note:**`/`> **Tip:**`/`> **Warning:**` blockquotes, admin-console links)
- [x] A-010 No unnecessary duplication: The operator step and the untagged steps are not duplicated for the tagged path

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | CLI check uses `tailscale status --json` → `.Self.Tags` | Verified locally on tailscale 1.104.7: `Self` carries a `Tags` field | S:80 R:90 A:90 D:85 |
| 2 | Certain | Re-tag warning wording follows `tailscale up --help`: flags are the complete settings set; error unless restated, `--reset` reverts | Quoted from `tailscale up --help` (1.104.7); `tailscale set --help` has no `--advertise-tags` | S:85 R:90 A:90 D:85 |
| 3 | Certain | Shell warning placed directly after the Funnel warning, as a separate `> **Warning:**` block | Brief says "next to the existing Funnel warning"; separate block keeps the Funnel-specific line intact | S:75 R:95 A:75 D:70 |
| 4 | Certain | Light lane (4 tasks) | Task count ≤ 5 | S:90 R:90 A:90 D:90 |

4 assumptions (4 certain, 0 confident, 0 tentative).
