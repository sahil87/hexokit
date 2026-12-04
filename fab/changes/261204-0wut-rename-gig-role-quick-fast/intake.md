# Intake: Rename gig Role `quick` to `fast`

**Change**: 261204-0wut-rename-gig-role-quick-fast
**Created**: 2026-12-04

## Origin

> Coordinated rename across gig, fab-kit and hexokit: gig's shipped role `quick` becomes `fast`. All three repos are released together, so there is NO transition: no alias, no deprecated spelling, no migration code; `quick` simply stops being a role. The role keeps its meaning and description ("who does the small stuff"), its place (fifth, after review) and its fallback (worker); only the name changes. fab's stage mapping becomes ship -> fast. The English word "quick" elsewhere (quick-launch, quick-picks, "a quick summary") is NOT the role; leave it. This is a breaking contract change: say so in the PR body and link the companion PRs in the other two repos (they are being opened in parallel; near the end, find them with `gh pr list --repo sahil87/<repo> --search fast` and cross-link, best effort). Prepare the PR only: never merge, never release. THIS REPO (hexokit): rename the gig role in app/backend/internal/riff/gig.go (RoleQuick), the operator loop's headless runs (internal/operatorloop), `rk tutorial --role` default, tab auto-naming, the agent spawn dialog and Settings > Agents preset editor, frontend fixtures (src/test-utils/gig-fixtures.ts) and every backend/frontend/demo test that names the role, plus docs/memory, docs/site and the skill bundle. Check configs/tmux/poweruser.conf and any persisted state that may hold a role name (tmux options, settings, riff presets, the operator ledger); report what you find. No transition code.

One-shot `/fab-new` invocation. Intake-time research (a `git grep -w -i quick` sweep of the repo, plus reads of the role call sites and the persisted-state owners) is folded into What Changes and the Persisted-State Audit below, so the apply agent does not need to redo the classification.

## Why

1. **Problem**: gig is renaming its shipped role `quick` to `fast`. hexokit hard-codes that role name in three launch paths (the operator loop's headless runs, the `rk tutorial` default, and the exported `riff.RoleQuick` constant) and in the test fixtures and stubs that model gig's `gig role ls` / `gig preset` output. Once the companion gig release lands, `gig who quick` / `gig run quick` / `gig start quick` name a role that no longer exists.
2. **Consequence if not done**: operator loop unattended runs would resolve an unknown role. The headless resolver leaves unregistered-role handling to gig (`docs/memory/run-kit/rk-riff.md` § Operator role fallback), so runs would fail or fall back to the default `claude -p` launcher, silently dropping the user's preset/CLI assignment for that role. `rk tutorial` would do the same for the tour agent. The fixtures would also diverge from gig's real contract, so tests would keep "passing" against a role list gig no longer ships.
3. **Why this approach**: the three repos release together, so a hard rename with no alias, no deprecated spelling, and no migration code is the smallest correct change. An alias or fallback ("try `fast`, else `quick`") would be transition code the user explicitly ruled out, and it would outlive its usefulness the moment the paired releases ship.

## What Changes

**Scope rule**: only the gig *role* named `quick` is renamed. The English word "quick" stays wherever it is not the role. That covers "Quick start" headings, quick-launch / `[quicklaunch]` (LXQt panel), quick-picks (folder input, Send-key chips), "quick-fix", "quick app-switch", "a quick prompt", "quickly", `TestStop_SignalFirstStopsQuickly`, the historical log line "Quick Session/Window Launch", the `poweruser.conf` scratchpad comment, and docs/wiki studies. **No transition code**: no alias constant, no `quick`→`fast` mapping, no fallback lookup, no migration.

The role keeps its meaning, its description "who does the small stuff", its position (fifth in gig's shipped list, after `review`), and its fallback (`worker`). Only the name changes.

### 1. Backend: the role constant

`app/backend/internal/riff/gig.go` (lines ~33-35):

```go
// before
// RoleQuick is the role of unattended and small runs (the operator's
// headless runs, the tutorial tour agent).
RoleQuick = "quick"

// after
// RoleFast is the role of unattended and small runs (the operator's
// headless runs, the tutorial tour agent).
RoleFast = "fast"
```

Rename the Go identifier `RoleQuick` → `RoleFast` (not just the value) so no identifier names a role that does not exist. Callers to update:

- `app/backend/internal/operatorloop/runner.go:26`: `const launcherRole = riff.RoleQuick` → `riff.RoleFast`
- `app/backend/cmd/rk/tutorial.go:100`: the `--role` flag default `riff.RoleQuick` → `riff.RoleFast`

### 2. Backend: `rk tutorial` help text

`app/backend/cmd/rk/tutorial.go` Long help:

- line ~73: "The default quick role keeps the tour's short narration beats snappy." → "The default fast role keeps …"
- line ~88: `run-kit tutorial               # open (or return to) the tour on the quick role` → `… on the fast role`

The flag default renders through cobra as `(default "fast")`. Check `rk tutorial --help` output and the README / docs/site against `shll standards` for the help-output surface (Constitution: Toolkit Standards). A role-name swap should not violate any standard, but the check is required because the help output changes.

### 3. Backend tests that name the role

Replace the role string `quick` with `fast` (keep surrounding structure):

- `app/backend/internal/riff/gig_test.go`: lines ~160, 286, 330, 375, 379-380, 391-392, 396-397, 420, 427, 436-438 (the `RoleLs` stub `{"name":"quick",…}` → `{"name":"fast",…}`, and the expected `[]string{"session","worker","review","quick","triage"}`), 473. Expected strings become e.g. `"gig start fast --"`, `"gig run fast"`, `"gig run fast --preset "…`, argv `{"who","fast","--json"}`, `{"who","fast","--preset","codex-review","--json"}`.
- `app/backend/api/riff_test.go:498,516`: `gigRoleLsShipped` JSON and the expected roles slice.
- `app/backend/internal/gigsettings/gigsettings_test.go:25,33,34,158`: the role entry `{"name":"fast","source":"shipped","by":[],"about":"who does the small stuff"}`, the `roles` map key `"fast":{"cli":"kimi",…}`, the `options` key `"fast":{"efforts":null}`, and `def.Options["fast"]`.
- `app/backend/internal/operatorloop/runner_test.go:234,400-401`: `gotTier != "fast"`; `gotRole != "fast"` / message "want fast". Optionally rename the stale `gotTier`/`tier` locals to `gotRole`/`role` while there; this is cosmetic and not required.
- `app/backend/cmd/rk/tutorial_test.go:89,152,158-159,166,171,290,312,330`: `"gig start fast --"`, the `DefValue != "fast"` assertion and comments, the table row `{"default fast", "fast", "fast"}`, `Flags().Set("role", "fast")`, the expected command string `gig start fast --`, and the help-output check `strings.Contains(out, "fast")`.

**Tab auto-naming**: researched, no change needed. `app/backend/api/auto_name.go` sends its request to the running operator chat (`validate.RoleOperator` window role) and resolves no gig role. `docs/memory/run-kit/rk-riff.md` already states "Tab auto-naming sends its request to the running operator chat." Report this in the PR body as checked.

### 4. Frontend: fixtures, unit tests, stubs, demos

The spawn dialog (`spawn-agent-dialog.tsx`) and the Settings > Agents preset editor (`settings-agent-presets.tsx`) are **data-driven**. They render whatever `gig role ls` / `gig preset` returns, and their source names no role except `DEFAULT_ROLE = "session"`. No production SPA code changes. Only fixtures, tests, stubs and demos change:

- `app/frontend/src/test-utils/gig-fixtures.ts:23`: `{ name: "fast", source: "shipped", by: [], about: "who does the small stuff" }`; line ~93: role key `fast: { cli: "claude", model: "claude-sonnet-5-5", effort: "medium" }`. Keep array/object order (fifth, after review).
- `app/frontend/src/components/settings-agent-presets.test.tsx:292,378,383-384,394-395,401-403,434,436`: role list, `roles: { fast: … }`, `options: { fast: … }`, `getByTestId("role-row-fast")`, accessible names `"fast effort"`, `"fast CLI"`.
- `app/frontend/src/components/spawn-agent-dialog.test.tsx:19`: `GIG_ROLES`.
- `app/frontend/src/lib/agent-presets-editor.test.ts:134`: `withRoleField(…, "fast", "cli", "kimi")` / `{ fast: { cli: "kimi" } }`.
- `app/frontend/src/api/client.test.ts:1284,1287`: roles arrays.
- `app/frontend/tests/e2e/_gig-stub.ts:59,69,79,89,94`: per-preset `fast:` keys and `SHIPPED_ROLES`.
- `app/frontend/tests/e2e/settings-agents.spec.ts:150` and `app/frontend/tests/e2e/spawn-agent.spec.ts:28,64`: role arrays and the intent comment naming gig's shipped roles. Per Constitution § Test Intent Comments, update the JSDoc/header comment in the same commit when it names the role.
- `app/frontend/tests/demo/spawn-agent-role.demo.ts:4,28,49`, `settings-agents-gig.demo.ts:42,111-113` (`"fast CLI"`, `role-row-fast`, `"fast effort"`, and the local `const quick =` → `const fast =`), `agent-preset-dropdown.demo.ts:68`, `group-agent-preset.demo.ts:90`.

Testids and aria labels such as `role-row-<name>` and `"<name> effort"` are derived from the role name in production code. They rename automatically, and only the test selectors change.

### 5. Docs: memory and specs

Hydrate updates memory. This list tells apply/hydrate which present-truth lines name the role:

- `docs/memory/run-kit/rk-riff.md`: Roles-per-launch-site table rows `Operator unattended runs | fast (RoleFast), headless` and `rk tutorial | fast by default (--role)`. In the Design Decisions rationale near line 541, "`quick` is too light for a chat…" → "`fast` is too light…".
- `docs/memory/run-kit/operator-loop.md:215`: `riff.ResolveHeadlessAgent(ctx, <run window cwd>, "fast", <preset>)`, `gig who fast [--preset <name>] --json`, `gig run fast [--preset <name>]`.
- `docs/memory/run-kit/architecture/cli.md:45`: `--role` defaults to `fast`; the report line `Opened tutorial tab (window "tutorial", role "fast").`. Lines 117-120: the Design Decision heading "`rk tutorial` defaults to the `fast` role" and its Decision/Why/Rejected text (the role name only; the rationale stays).
- `docs/memory/run-kit/architecture/overview.md:11`: "(default `fast`)".
- `docs/memory/run-kit/cron.md:133`: "launches unattended runs with gig's `fast` role".
- `docs/specs/cron.md:260`: "`gig who fast --json`'s run command".
- Leave the historical `log.md` / `log.seed.md` lines alone. They use the English word, not the role.

Memory is present-truth. Do not narrate the rename ("formerly `quick`") in memory files (FKF style). The rename's provenance belongs in git history and the hydrate log entry.

### 6. docs/site and the skill bundle

Researched: neither names the role. `docs/site/**` hits are only the "Quick start" / "Quickstart" headings. The skill bundle (`app/backend/cmd/rk/skill/*.md`, mirrored to `docs/site/skill/*.md` by `scripts/sync-skill.sh`) has no `quick` occurrences. `docs/site/workflows.md` mentions only `session` and `orchestrator`. Apply SHALL re-verify with `git grep -n -w quick -- docs/site app/backend/cmd/rk/skill` and change nothing there if the result is still English-only. The PR body reports "checked, nothing to rename".

### 7. Persisted-State Audit (report in PR body)

Intake-time findings: **no persisted state in hexokit holds a gig role name**, so no migration is needed, consistent with "no transition code".

| Store | Holds | Gig role? |
|---|---|---|
| `configs/tmux/poweruser.conf` | Only "Scratchpad — quick vim note in a popup" (line 108) | No. English word, leave it |
| tmux `@rk_win_role` | Window roles `operator` / `operator-run` (cron `--role` targets this) | No. Separate namespace from gig roles |
| tmux `@rk_agent_preset` (tab/group/workspace) | A gig **preset** name | No. Presets, not roles |
| `~/.config/hexokit/config.yaml` (settings registry) | `riff_presets` is a name→skill map (`discuss`, `incognito`, `blank`); no role keys | No |
| Operator ledger / run records (`internal/operator` schema, `operatorloop` run records) | No role or launcher-command field. The launcher string lives only in the transient run window's command | No |
| gig's own preset files (per-role CLI assignments, e.g. a user preset with `roles: {quick: …}`) | Role-keyed assignments | Yes, but owned by gig. Settings > Agents reads/writes them only through `gig preset` (Principle III), so handling a user preset that still keys `quick` is the gig companion PR's concern, not hexokit's |

### 8. PR

- Title along the lines of "feat!: rename gig role quick to fast" (breaking-change marker per the repo's PR title conventions).
- The body states this is a **breaking contract change**: hexokit now resolves `gig … fast` and requires the paired gig release, with no alias, deprecated spelling, or migration.
- The body includes the persisted-state audit (§7), the tab-auto-naming / docs/site / skill-bundle "checked, no change" findings, and the PR-evidence statement (see Open Questions / Assumptions).
- Cross-link the companion PRs best effort near the end: `gh pr list --repo sahil87/gig --search fast` and `gh pr list --repo sahil87/fab-kit --search fast`. If they are not found yet, say so in the body.
- **Prepare only**: never merge, never release.

## Affected Memory

- `run-kit/rk-riff`: (modify) roles-per-launch-site table and the orchestrator-rationale line name `fast` / `RoleFast` instead of `quick` / `RoleQuick`
- `run-kit/operator-loop`: (modify) headless launcher resolution names role `fast` (`gig who fast`, `gig run fast`)
- `run-kit/architecture/cli`: (modify) `rk tutorial --role` default `fast`; tutorial report line; the "defaults to the fast role" design decision
- `run-kit/architecture/overview`: (modify) tutorial default role `fast`
- `run-kit/cron`: (modify) operator-loop entry launches runs with gig's `fast` role

## Impact

- **Backend**: `internal/riff/gig.go` (exported constant rename `RoleQuick` → `RoleFast`), `internal/operatorloop/runner.go`, `cmd/rk/tutorial.go` (flag default and help text, a CLI-surface change), plus five Go test files.
- **Frontend**: no production code. Fixtures (`src/test-utils/gig-fixtures.ts`), five unit test files, the e2e gig stub, two e2e specs, and four demo specs.
- **Docs**: five memory files and `docs/specs/cron.md`. docs/site and the skill bundle are verified-unchanged.
- **External contract**: hexokit now depends on gig shipping a `fast` role (paired release). With an older gig, `gig who fast` names an unknown role. That is accepted, since the three repos release together.
- **Verification**: `just` test recipes (Go tests, frontend unit tests, e2e specs touching settings-agents / spawn-agent). A final `git grep -n -w -i quick` should show only English-word hits.

## Open Questions

- PR evidence: the hexokit SPA code is unchanged (the role label comes verbatim from gig), but demo stubs change. Should the PR carry Before/After `just demo` recordings of the spawn-agent-role and settings-agents-gig demos showing `quick` → `fast`, or state `No recording: role names render verbatim from gig; no SPA code changed`? Assumed below; resolve at apply or via /fab-clarify.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Hard rename with no alias, deprecated spelling, fallback lookup, or migration code | User stated explicitly: "NO transition … No transition code"; three repos release together | S:100 R:85 A:95 D:100 |
| 2 | Certain | Only the gig role is renamed; English "quick" (quick-launch, quick-picks, Quick start, quickly, poweruser.conf comment, log history, wiki) stays | User stated explicitly; intake grep sweep classified every hit | S:100 R:90 A:90 D:95 |
| 3 | Certain | Role keeps description "who does the small stuff", fifth position after review, worker fallback; fixtures preserve order and `about` text | User stated explicitly | S:100 R:90 A:95 D:100 |
| 4 | Certain | Rename the Go identifier `RoleQuick` → `RoleFast`, not just its value | An identifier naming a nonexistent role misleads; it is an internal package with three in-repo references, cheap to change | S:70 R:90 A:85 D:80 |
| 5 | Certain | Tab auto-naming needs no change: it routes to the operator chat and resolves no gig role | Verified in `api/auto_name.go` and stated in rk-riff memory | S:80 R:95 A:95 D:95 |
| 6 | Certain | Spawn dialog and Settings > Agents preset editor need no production change; only tests/fixtures/stubs/demos | Both render gig's role list verbatim; source names only `DEFAULT_ROLE = "session"`; testids/labels derive from role names | S:80 R:95 A:90 D:90 |
| 7 | Certain | docs/site and the skill bundle contain no role mention, so nothing to rename there (re-verify at apply) | Intake grep found only "Quick start" headings; the skill bundle has zero hits | S:75 R:95 A:85 D:85 |
| 8 | Certain | No persisted hexokit state holds a gig role name; no migration needed | Audited poweruser.conf, @rk_win_role, @rk_agent_preset, settings riff_presets, the operator ledger; gig-owned preset files are gig's concern (Principle III) | S:85 R:85 A:90 D:90 |
| 9 | Certain | Memory updates are present-truth only, with no "formerly quick" narration; historical log lines untouched | FKF present-truth style used by docs/memory; log entries are history | S:70 R:90 A:85 D:85 |
| 10 | Certain | Prepare the PR only (breaking-change note, companion PR cross-links best effort); never merge, never release | User stated explicitly | S:100 R:70 A:95 D:100 |
| 11 | Confident | PR evidence: state `No recording` (role names render verbatim from gig; SPA code unchanged) and list the Playwright/demo specs run green, rather than Before/After recordings | Constitution exempts changes with nothing observable from hexokit's own code, but the demo stubs do change. Either reading is defensible | S:40 R:80 A:50 D:45 |
| 12 | Confident | Renaming the stale `gotTier`/`tier` locals in runner_test.go is optional cosmetic cleanup | Not required by the rename; harmless if done | S:50 R:95 A:80 D:70 |

12 assumptions (10 certain, 2 confident, 0 tentative, 0 unresolved).
