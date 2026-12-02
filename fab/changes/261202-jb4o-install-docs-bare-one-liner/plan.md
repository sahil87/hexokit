# Plan: Install docs and the recover page point to the bare one-liner

**Change**: 261202-jb4o-install-docs-bare-one-liner
**Intake**: `intake.md`

## Requirements

### Docs: Install guide and README

#### R1: The documented install is the bare one-liner
`docs/site/install.md` and `README.md` SHALL document `curl -fsSL https://hexokit.com/install | sh` as the install command and SHALL describe it as installing the whole toolkit. The install docs MUST NOT present a "then run `shll install`" step. `curl -fsSL https://hexokit.com/install | sh -s -- hexokit` SHALL be mentioned exactly once across the install docs, as the minimal option. The `## Install`, `## Desktop app` and `## Prerequisites` headings MUST keep their names (shll.ai extraction keys on them).

- **GIVEN** a reader of `docs/site/install.md` § Install
- **WHEN** they copy the first command block
- **THEN** it is `curl -fsSL https://hexokit.com/install | sh` with no `sh -s --` arguments
- **AND** `grep -c 'sh -s -- hexokit' docs/site/install.md README.md` totals 1

#### R2: The Linux desktop block starts from the bare one-liner
The `docs/site/install.md` § Desktop app Linux block SHALL start with the bare one-liner and keep `rk desktop install` as its second line.

- **GIVEN** a Linux reader in § Desktop app
- **WHEN** they follow the two-line block
- **THEN** line 1 is `curl -fsSL https://hexokit.com/install | sh` and line 2 is `rk desktop install`

#### R3: The `wt` guidance is written for the minimal install
The Prerequisites `wt` bullet SHALL say `wt` comes with the standard one-liner and that a minimal install adds it with `shll install wt`. The README "wt not found" troubleshooting entry SHALL stay, reworded for someone who installed the minimal set: `shll install wt`, or re-run the bare one-liner for the full toolkit. Both SHALL keep a shll.ai or hexokit.com link (Policy B).

- **GIVEN** a user who ran `sh -s -- hexokit` and hits "wt not found"
- **WHEN** they read the README troubleshooting entry
- **THEN** it names the minimal install as the cause and gives `shll install wt` and the bare one-liner as fixes

#### R4: Agent CLI install-order sentence
`docs/site/install.md` § Install and `README.md` SHALL each carry the guidance: install your agent CLI (Claude Code, Codex, …) before HexoKit, or run `rk agent setup` after installing one.

- **GIVEN** a user who installs Claude Code after HexoKit
- **WHEN** they read either install surface
- **THEN** they learn to run `rk agent setup`

### Desktop: install suggestion

#### R5: The recover page suggests the bare one-liner
The recover page's `not-installed` variant (`recoverCopy` in `app/desktop/src/recover.ts`) SHALL set `installCommand` to `curl -fsSL https://hexokit.com/install | sh`. The unit test SHALL assert the new string. The longer command MUST stay readable in the recover layout without horizontal overflow.

- **GIVEN** the local host's daemon isn't installed
- **WHEN** the recover page renders
- **THEN** the command shown, and copied by **Copy command**, is the bare one-liner

#### R6: The welcome page's local hint suggests the bare one-liner
The welcome page's "This Mac" not-installed hint (`app/desktop/src/welcome/welcome.html` `#local-hint`) SHALL show the same one-liner in place of `brew install sahil87/tap/hexokit`.

- **GIVEN** HexoKit isn't installed locally
- **WHEN** the welcome page's local section collapses to its hint
- **THEN** the hint shows `curl -fsSL https://hexokit.com/install | sh`

#### R7: Shell recording evidence — documented limitation
The PR SHALL state `No recording: <reason>` per Constitution § PR Evidence's limitation clause, explaining why the shell recording can't be produced and naming the validation done instead (the `recover.test.ts` assertion on the not-installed `installCommand`). No demo spec is added. The user chose this on 2026-12-02 over adding a test override for the rk binary location plus recorder changes.

- **GIVEN** the PR body
- **WHEN** a reviewer looks for desktop-shell evidence
- **THEN** it finds a `No recording:` line naming the three blockers: the shell lane is Linux/Xvfb-only and this run was on darwin; the plan reserves both VMs; there is no seam to fake a missing `rk`, and the demo recorder starts only from a host page
- **AND** it names the missing evidence (Before/After of the not-installed recover page)

### Non-Goals

- `rk remote`'s bootstrap literal (`curl -fsSL https://shll.ai/install | sh -s -- run-kit`): an intentional minimal remote install, not in the H1 brief
- `rk update`'s Policy-A hint `brew install sahil87/tap/hexokit`: binary output the standard mandates
- The autostart section of `install.md`: H4 owns it
- The served `https://hexokit.com/install` default: S1 (hexokit-site) owns it

## Tasks

### Phase 2: Core Implementation

- [x] T001 [P] `docs/site/install.md`: § Install curl block and lead-in to the bare one-liner (whole toolkit, minimal `sh -s -- hexokit` mentioned once, no `shll install` step, `wt` no longer listed as a separate need), add the agent-CLI sentence; § Desktop app Linux block line 1 to the bare one-liner; § Prerequisites `wt` bullet reworded. Re-grep `docs/site/skill.md docs/site/skill/` for two-step wording <!-- R1 -->
- [x] T002 [P] `README.md`: add the agent-CLI sentence (Install or Quick-start `shll setup agent` bullet); reword the Troubleshooting "wt not found" entry for a minimal install <!-- R3 -->
- [x] T003 [P] `app/desktop/src/recover.ts` not-installed `installCommand` → the one-liner; update `app/desktop/src/recover.test.ts:125`; check recover CSS keeps the longer command readable; run the desktop unit tests <!-- R5 -->
- [x] T004 [P] `app/desktop/src/welcome/welcome.html:460` `#local-hint` → the one-liner <!-- R6 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Record the shell-recording limitation for the PR body (`No recording:` reason + missing evidence + substitute validation); no demo spec <!-- R7 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `docs/site/install.md` § Install shows `curl -fsSL https://hexokit.com/install | sh` and says it installs the whole toolkit; no "then run `shll install`" step remains in `README.md` or `docs/site/`
- [x] A-002 R1: `sh -s -- hexokit` appears exactly once across `README.md` + `docs/site/install.md`, framed as the minimal option
- [x] A-003 R2: the § Desktop app Linux block is the bare one-liner followed by `rk desktop install`
- [x] A-004 R3: the Prerequisites `wt` bullet and README "wt not found" entry address a minimal install and keep a shll.ai/hexokit.com link
- [x] A-005 R4: the agent-CLI / `rk agent setup` sentence is present in both `docs/site/install.md` and `README.md`
- [x] A-006 R5: `recoverCopy` not-installed `installCommand` is `curl -fsSL https://hexokit.com/install | sh` and `recover.test.ts` asserts it
- [x] A-007 R6: `welcome.html` `#local-hint` shows the one-liner
- [x] A-008 R7: the PR body's evidence section states `No recording:` with the three blockers, names the missing Before/After, and cites `recover.test.ts` as the substitute validation; no half-built demo spec is added

### Scenario Coverage

- [x] A-009 R5: desktop unit tests (`recover.test.ts`) pass

### Edge Cases & Error Handling

- [x] A-010 R5: the longer command does not overflow the recover page horizontally (wraps or fits)
- [x] A-011 R1: `## Install`, `## Desktop app`, `## Prerequisites` heading names in `docs/site/install.md` are unchanged

### Code Quality

- [x] A-012 Pattern consistency: doc prose matches the surrounding voice; desktop strings follow existing `recoverCopy` shape
- [x] A-013 No unnecessary duplication: the one-liner literal isn't duplicated across new TS constants beyond the existing single `installCommand` site
- [x] A-014 Toolkit Standards: `grep -rn -iE 'brew install|sahil87/tap' README.md docs/site/` hits only the formula-rename note and the `brew install tmux` lines (install-composition Policy B)
- [x] A-015 Comment discipline: no narration comments or change IDs added in code/specs

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — the change replaces install strings and documentation in place and makes no additional code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The minimal-option mention lives in install.md only; README keeps its bare Install block | Intake row 8; "mention once" | S:60 R:95 A:70 D:65 |
| 2 | Certain | Shell recording replaced by the constitution's limitation path | Asked — user chose "Ship with limitation"; darwin host, VMs reserved by plan rule 3, no seam to fake a missing rk | S:95 R:85 A:90 D:90 |

2 assumptions (1 certain, 1 confident, 0 tentative).
