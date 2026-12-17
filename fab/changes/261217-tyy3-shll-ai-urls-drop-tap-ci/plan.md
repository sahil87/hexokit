# Plan: Update HexoKit Install/Link URLs to shll.ai & Retire Homebrew Tap CI

**Change**: 261217-tyy3-shll-ai-urls-drop-tap-ci
**Intake**: `intake.md`

## Requirements

### Frontend: Link New Host URL

#### R1: Link New Host uses `https://shll.ai/link`
`app/frontend/src/components/settings-remote-other-hosts.tsx` SHALL define `LINK_SCRIPT_URL = "https://shll.ai/link"` so the Settings → Hosts `Link new host` `New machine` command renders `curl -fsSL https://shll.ai/link | sh -s -- <peerTarget>`. Colocated unit tests (`settings-remote-panel.test.tsx`), Playwright e2e tests and JSDoc intent comments (`settings-remote.spec.ts`), and demo comments (`settings-hosts-link-short.demo.ts`) MUST reflect `https://shll.ai/link`.

- **GIVEN** Built-in Tailscale is `ready` with `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`
- **WHEN** the user opens Settings → Hosts → `Link new host` (`New machine` tab)
- **THEN** `[data-testid="link-host-command"]` displays `curl -fsSL https://shll.ai/link | sh -s -- hk-loom2.tail1234.ts.net`
- **AND** switching to `Already installed` continues to display `xk hosts link hk-loom2.tail1234.ts.net`

### Backend: Installer Bootstrap, Update Guidance & tmux Remediation URLs

#### R2: Backend install URLs point to `https://shll.ai/install`
All backend default installer URLs and remediation hints SHALL reference `https://shll.ai/install`:
- `bootstrapDefaultInstallURL` in `app/backend/cmd/xk/hosts_link_bootstrap.go` (backing `--install-url` default in `hosts.go`) MUST equal `"https://shll.ai/install"`.
- Unmanaged and missing-`shll` CLI update guidance in `app/backend/cmd/xk/upgrade.go` (`runUpdateCLILeg`) MUST print `  curl -fsSL https://shll.ai/install | sh`.
- `shllInstallScript` in `app/backend/internal/tmux/install_hint.go` MUST equal `"curl -fsSL https://shll.ai/install | sh"`.
- Unit tests in `upgrade_test.go`, `install_hint_test.go`, and `daemon_test.go` MUST assert the `https://shll.ai/install` strings.

- **GIVEN** a dev/unmanaged `hexokit` binary (or shll-managed binary with `shll` absent from `PATH`)
- **WHEN** the user runs `hexokit update`
- **THEN** stdout guidance prints `curl -fsSL https://shll.ai/install | sh` and exits 0
- **AND** when `tmux` is absent or below the floor without `shll` on `PATH`, `tmux.InstallHint` / `tmux.UpgradeHint` and daemon-start precheck errors reference `curl -fsSL https://shll.ai/install | sh`

### Desktop Shell: Not-Installed Recovery & Welcome Hint URLs

#### R3: Desktop shell install prompts point to `https://shll.ai/install`
The Electron viewer shell SHALL reference `curl -fsSL https://shll.ai/install | sh` wherever it instructs a user to install the local HexoKit CLI:
- `app/desktop/src/recover.ts` (`case "not-installed":`) MUST return `installCommand: "curl -fsSL https://shll.ai/install | sh"`.
- `app/desktop/src/recover.test.ts` MUST assert that value.
- `app/desktop/src/welcome/welcome.html` (`#local-hint`) MUST render `Serve from this machine: <code>curl -fsSL https://shll.ai/install | sh</code>`.
- A shell demo spec under `app/desktop/tests/demo/shll-ai-install-url.demo.ts` MUST exercise the desktop welcome/not-installed surface on Linux/Xvfb so `just demo shll-ai-install-url --before` produces Before/After shell PR evidence per Constitution § PR Evidence.

- **GIVEN** a desktop shell host where `rk`/`hexokit` is not installed locally
- **WHEN** the welcome page renders the local-daemon hint or recovery model builds the `not-installed` view
- **THEN** the displayed and copyable install command is `curl -fsSL https://shll.ai/install | sh`

### CI & Release: Retire Homebrew Tap Publishing

#### R4: Release CI drops Homebrew tap push and formula template
`.github/workflows/release.yml` SHALL NOT compute `update_homebrew_tap`, reference `HOMEBREW_TAP_TOKEN`, or push formulas to `sahil87/homebrew-tap`; `Create GitHub Release` MUST be the final step of the `release` job. `.github/formula-template.rb` MUST be deleted. `scripts/release.sh` header comment and completion message MUST reflect that CI cross-compiles and creates the GitHub Release without updating a Homebrew tap.

- **GIVEN** a `v*` tag push or `workflow_dispatch` release run
- **WHEN** `.github/workflows/release.yml` executes the `release` job
- **THEN** it builds all 4 targets + `checksums.txt`, publishes the GitHub Release, and terminates without cloning or pushing to `sahil87/homebrew-tap`
- **AND** `.github/formula-template.rb` does not exist in the repository

### Documentation: User Install Docs

#### R5: Live install documentation uses `https://shll.ai/install`
`README.md` and `docs/site/install.md` SHALL use `curl -fsSL https://shll.ai/install | sh` for all install one-liners while preserving `https://hexokit.com` links for the website and documentation pages.

- **GIVEN** a user reading `README.md` or `docs/site/install.md`
- **WHEN** they copy any install one-liner
- **THEN** the URL is `https://shll.ai/install`
- **AND** website/docs links (`https://hexokit.com`, `https://hexokit.com/docs/...`, `https://hexokit.com/gig/...`) remain intact

### Non-Goals

- Removing runtime Homebrew compatibility/migration paths (`internal/selfpath` Cellar detection, `cmd/xk/upgrade.go` Homebrew fallback when `shll` is absent, `api/update.go`, `app/desktop/src/local-daemon.ts` `/opt/homebrew/bin` lookup) — legacy `hexokit 3.44.0` Homebrew installs remain supported migration sources.
- Modifying website/docs/feed/telemetry URLs (`https://hexokit.com`, `https://hexokit.com/docs/...`, `https://releases.hexokit.com/`, `https://telemetry.hexokit.com`) — `hexokit.com` remains the website domain.
- Editing the already-published historical `docs/whats-new/4.0/index.html` release announcement — `hexokit.com/link` forwards via the frozen shim.
- Revoking the `HOMEBREW_TAP_TOKEN` GitHub Actions repository secret — out-of-repo post-Wave-2 housekeeping per parent plan.

### Deprecated Requirements

#### Automated Homebrew tap push on release
**Reason**: `sahil87/homebrew-tap` is permanently frozen at `shll 0.3.12` + `hexokit 3.44.0` as a legacy migration bridge, and `v4.0.0+` distributes directly from GitHub Releases via `shll`.
**Migration**: Direct GitHub Release binaries + `checksums.txt` consumed by `shll install` / `shll update` via `https://shll.ai/versions.json`.

## Tasks

### Phase 2: Core Implementation

- [x] T001 [P] Update frontend Link New Host URL from `https://hexokit.com/link` to `https://shll.ai/link` in `app/frontend/src/components/settings-remote-other-hosts.tsx`, `app/frontend/src/components/settings-remote-panel.test.tsx`, `app/frontend/tests/e2e/settings-remote.spec.ts` (including JSDoc intent comment), and `app/frontend/tests/demo/settings-hosts-link-short.demo.ts` <!-- R1 -->
- [x] T002 [P] Update backend install URLs and tests from `https://hexokit.com/install` to `https://shll.ai/install` in `app/backend/cmd/xk/hosts_link_bootstrap.go`, `app/backend/cmd/xk/upgrade.go`, `app/backend/cmd/xk/upgrade_test.go`, `app/backend/internal/tmux/install_hint.go`, `app/backend/internal/tmux/install_hint_test.go`, and `app/backend/internal/daemon/daemon_test.go` <!-- R2 -->
- [x] T003 [P] Update desktop shell install URLs in `app/desktop/src/recover.ts`, `app/desktop/src/recover.test.ts`, and `app/desktop/src/welcome/welcome.html`, and add `app/desktop/tests/demo/shll-ai-install-url.demo.ts` to record the `not-installed` welcome/recovery install command on Linux/Xvfb <!-- R3 -->
- [x] T004 [P] Remove `update_homebrew_tap` calculation/output and `Update Homebrew tap` step from `.github/workflows/release.yml`, delete `.github/formula-template.rb`, and update Homebrew tap wording in `scripts/release.sh` <!-- R4 -->

### Phase 4: Polish

- [x] T005 Update `https://hexokit.com/install` → `https://shll.ai/install` in `README.md` and `docs/site/install.md`, and verify all gates (`just lint`, `just test-backend-race`, `just test-release`, `just test-frontend`, `just test-desktop-unit`, `just test-e2e "settings-remote"`, `just build`) <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `LINK_SCRIPT_URL` in `app/frontend/src/components/settings-remote-other-hosts.tsx` equals `"https://shll.ai/link"` and unit/e2e/demo specs match
- [x] A-002 R2: `bootstrapDefaultInstallURL`, `runUpdateCLILeg` guidance, and `tmux.shllInstallScript` all use `https://shll.ai/install` and backend unit tests pass under `-race`
- [x] A-003 R3: `app/desktop/src/recover.ts`, `recover.test.ts`, and `welcome/welcome.html` use `curl -fsSL https://shll.ai/install | sh`, desktop unit tests pass, and `app/desktop/tests/demo/shll-ai-install-url.demo.ts` exists with valid Playwright intent comments
- [x] A-004 R4: `.github/workflows/release.yml` contains no `update_homebrew_tap`, `Update Homebrew tap`, or `HOMEBREW_TAP_TOKEN`, `scripts/release.sh` no longer mentions updating the Homebrew tap, and `just test-release` passes
- [x] A-005 R5: `README.md` and `docs/site/install.md` use `https://shll.ai/install` for all install commands while retaining `https://hexokit.com` website/docs links

### Behavioral Correctness

- [x] A-006 R1: Playwright e2e `settings-remote.spec.ts` passes against the derived rig verifying `curl -fsSL https://shll.ai/link | sh -s -- hk-loom2.tail1234.ts.net`
- [x] A-007 R2: Zero remaining `hexokit.com/{install,link}` references exist in `app/`, `.github/`, `scripts/`, `README.md`, or `docs/site/` *(verified: only remaining `app/` match is the intentional `DEMO_VARIANT === "before"` base-branch comparison in `app/desktop/tests/demo/shll-ai-install-url.demo.ts`)*

### Removal Verification

- [x] A-008 R4: `.github/formula-template.rb` is deleted and no workflow or script references it

### Scenario Coverage

- [x] A-009 R3: Runtime Homebrew compatibility/migration code (`internal/selfpath`, `cmd/xk/upgrade.go` Cellar fallback, `api/update.go`, `app/desktop/src/local-daemon.ts`) remains intact and tested

### Edge Cases & Error Handling

- [x] A-010 R2: `just lint` and `just build` succeed with zero errors or warnings introduced by the changes

### Code Quality

- [x] A-011 Pattern consistency: Changed code, tests, and Playwright JSDoc intent comments follow repository conventions and Constitution § Test Intent Comments
- [x] A-012 No unnecessary duplication: Existing constants (`LINK_SCRIPT_URL`, `bootstrapDefaultInstallURL`, `shllInstallScript`) and desktop test stubs are reused without introducing duplicate URL literals or helper code

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Add `app/desktop/tests/demo/shll-ai-install-url.demo.ts` stubbing `rk` absence so the shell demo records the `welcome.html` / `recover.ts` `not-installed` install command on Linux/Xvfb | Constitution § PR Evidence mandates a shell recording whenever `app/desktop/src/` is touched, and existing `dead-host-recovery.demo.ts` exercises the `stopped` state rather than `not-installed` | S:90 R:90 A:95 D:90 |

1 assumption (1 certain, 0 confident, 0 tentative).
