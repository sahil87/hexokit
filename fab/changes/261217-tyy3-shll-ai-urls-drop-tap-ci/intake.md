# Intake: Update HexoKit Install/Link URLs to shll.ai & Retire Homebrew Tap CI

**Change**: 261217-tyy3-shll-ai-urls-drop-tap-ci
**Created**: 2026-12-17

## Origin

> Execute step H1 (Update all hexokit.com/{install,link} URLs to shll.ai/{install,link} across backend, frontend, and app/desktop/src/{recover.ts,welcome/welcome.html} + tests + docs, and remove Update Homebrew tap + .github/formula-template.rb from release.yml) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-17-shll-ai-plumbing-and-tap-retirement.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H1 Brief.

One-shot invocation executing step **H1** (Wave 2, post-G1 cutover) of the cross-repo plan `fab/plans/sahil/26-12-17-shll-ai-plumbing-and-tap-retirement.md`. All design decisions are locked in the plan's **Decisions Already Taken** table and **H1** step specification.

## Why

1. **Ecosystem plumbing has consolidated onto `https://shll.ai` (owned by `sahil87/shll` GitHub Pages).** Previously `hexokit-site` (`https://hexokit.com`) carried both the marketing/docs website and the toolkit's `/install`, `/link`, and `/versions.json` plumbing. Following wave-1 (`P1`) and cutover (`G1`), `https://shll.ai/{install,link,versions.json}` is the canonical plumbing host while `hexokit.com/{install,link}` holds only temporary 4-line forwarding shims.
2. **Stale `hexokit.com/{install,link}` URLs remain across HexoKit's runtime, UI, desktop shell, and docs.** Copyable commands in Settings → Hosts (`Link new host`), backend bootstrap/update/tmux hints, desktop shell welcome/recovery screens, and user docs still point at `hexokit.com/{install,link}`, adding an unnecessary forwarding hop and longer copyable commands (`curl -fsSL https://shll.ai/link | sh -s -- <fqdn>` is shorter and canonical).
3. **Homebrew tap release CI is obsolete and dead weight.** `sahil87/homebrew-tap` is permanently frozen at `shll 0.3.12` + `hexokit 3.44.0` as the stepping stone for legacy Homebrew users (`v4.0.0+` distributes directly from GitHub Releases via `shll`). Keeping the gated `Update Homebrew tap` step, `update_homebrew_tap` version output, `HOMEBREW_TAP_TOKEN` secret reference, and `.github/formula-template.rb` in `.github/workflows/release.yml` preserves dead CI plumbing and secret-management overhead for zero value.

## What Changes

### 1. Frontend — `hexokit.com/link` → `shll.ai/link`

Update the copyable `Link new host` script URL and its unit, e2e, and demo test references:

- **`app/frontend/src/components/settings-remote-other-hosts.tsx`**:
  - Change `const LINK_SCRIPT_URL = "https://hexokit.com/link";` → `const LINK_SCRIPT_URL = "https://shll.ai/link";`
- **`app/frontend/src/components/settings-remote-panel.test.tsx`**:
  - Update both expected `New machine` commands (`hk-loom2.tail1234.ts.net` and `hk-loom.tail1234.ts.net`) from `curl -fsSL https://hexokit.com/link | sh -s -- ...` to `curl -fsSL https://shll.ai/link | sh -s -- ...`.
- **`app/frontend/tests/e2e/settings-remote.spec.ts`**:
  - Update both the Playwright test's JSDoc intent comment (per Constitution § Test Intent Comments) and the `expect(cmd).toHaveText(...)` assertion to `curl -fsSL https://shll.ai/link | sh -s -- hk-loom2.tail1234.ts.net`.
- **`app/frontend/tests/demo/settings-hosts-link-short.demo.ts`**:
  - Update header and JSDoc intent comments referencing `https://hexokit.com/link` → `https://shll.ai/link`.

### 2. Backend — `hexokit.com/install` → `shll.ai/install`

Update all runtime installer URL constants, CLI guidance strings, and backend test assertions:

- **`app/backend/cmd/xk/hosts_link_bootstrap.go`**:
  - Change `bootstrapDefaultInstallURL = "https://hexokit.com/install"` → `bootstrapDefaultInstallURL = "https://shll.ai/install"`. (`app/backend/cmd/xk/hosts.go` binds `--install-url` default to this constant.)
- **`app/backend/cmd/xk/upgrade.go`**:
  - Update both unmanaged and missing-`shll` stdout guidance lines in `runUpdateCLILeg`:
    ```go
    sink.Dataf("  curl -fsSL https://shll.ai/install | sh\n")
    ```
- **`app/backend/cmd/xk/upgrade_test.go`**:
  - Update both `strings.Contains(stdout.String(), "https://hexokit.com/install")` assertions → `"https://shll.ai/install"`.
- **`app/backend/internal/tmux/install_hint.go`**:
  - Change `const shllInstallScript = "curl -fsSL https://hexokit.com/install | sh"` → `const shllInstallScript = "curl -fsSL https://shll.ai/install | sh"`.
- **`app/backend/internal/tmux/install_hint_test.go`**:
  - Update all 5 expected `InstallHint` / `UpgradeHint` strings referencing `https://hexokit.com/install` → `https://shll.ai/install`.
- **`app/backend/internal/daemon/daemon_test.go`**:
  - Update the `shll absent` precheck test assertion:
    `want := "install with: curl -fsSL https://shll.ai/install | sh"`.

### 3. Desktop Shell — `hexokit.com/install` → `shll.ai/install`

Update the Electron viewer shell's not-installed recovery model, test, and welcome page HTML:

- **`app/desktop/src/recover.ts`**:
  - In `case "not-installed":` change `installCommand: "curl -fsSL https://hexokit.com/install | sh",` → `installCommand: "curl -fsSL https://shll.ai/install | sh",`.
- **`app/desktop/src/recover.test.ts`**:
  - Update assertion: `assert.equal(missing.installCommand, "curl -fsSL https://shll.ai/install | sh");`.
- **`app/desktop/src/welcome/welcome.html`**:
  - Change `Serve from this machine: <code>curl -fsSL https://hexokit.com/install | sh</code>` → `Serve from this machine: <code>curl -fsSL https://shll.ai/install | sh</code>`.

### 4. Release CI & Formula Template Retirement

Remove all Homebrew tap pushing from HexoKit's release workflow and delete the formula template:

- **`.github/workflows/release.yml`**:
  - In the `Extract version from tag` (`id: version`) step, remove the `major` / `update_homebrew_tap` calculation and `echo "update_homebrew_tap=$update_homebrew_tap" >> "$GITHUB_OUTPUT"` line (retain `tag` and `version` outputs verbatim).
  - Delete the `# Freeze Formula/hexokit.rb at v3.x ...` comment block and the entire `Update Homebrew tap` step (including `TAP_TOKEN: ${{ secrets.HOMEBREW_TAP_TOKEN }}`). `Create GitHub Release` becomes the final step of the `release` job.
- **Delete `.github/formula-template.rb`**.
- **`scripts/release.sh`**:
  - Update header comment and final status line (`Done — $new_tag pushed. CI will cross-compile and create the GitHub Release.`) so they no longer claim CI updates the Homebrew tap.

### 5. User Documentation (`README.md`, `docs/site/install.md`)

- **`README.md`**:
  - Update both `curl -fsSL https://hexokit.com/install | sh` occurrences (Install section and Troubleshooting `xk riff` bullet) to `curl -fsSL https://shll.ai/install | sh`.
  - Keep `https://hexokit.com` website/docs links (top banner, gig CLIs table, command reference) untouched.
- **`docs/site/install.md`**:
  - Update all 3 `https://hexokit.com/install` occurrences (Install code block, minimal HexoKit-only inline snippet, Linux Desktop app code block) to `https://shll.ai/install`.
- **Unchanged by design**:
  - Website/docs/feed/telemetry URLs (`https://hexokit.com`, `https://hexokit.com/docs/...`, `https://releases.hexokit.com/`, `https://telemetry.hexokit.com`) remain on `hexokit.com` — only `{install,link}` plumbing moved to `shll.ai`.
  - Published historical release announcement `docs/whats-new/4.0/index.html` is left untouched (already released for v4.0; `hexokit.com/link` forwards via the frozen shim).
  - Runtime Homebrew compatibility/migration code (`internal/selfpath` Cellar detection, `cmd/xk/upgrade.go` Homebrew fallback when `shll` is absent, `api/update.go`, `app/desktop/src/local-daemon.ts` `/opt/homebrew/bin` lookup) is preserved unchanged so legacy `v3.44.0` Homebrew installs continue to migrate cleanly.

### 6. Verification & PR Evidence (Constitution § PR Evidence)

- **Automated verification gates**:
  - `just lint`
  - `just test-backend-race`
  - `just test-release`
  - `just test-frontend`
  - `just test-desktop-unit`
  - `just test-e2e "settings-remote"`
  - `just build`
- **PR Evidence (`just demo ... --before`)**:
  - **Web UI**: `just demo settings-hosts-link-short --before` (desktop + mobile recordings of Settings → Hosts → Link new host showing `hexokit.com/link` → `shll.ai/link`).
  - **CLI**: `just demo shll-update-delegate --before` (Before/After CLI transcript of `hexokit update` unmanaged guidance showing `hexokit.com/install` → `shll.ai/install`).
  - **Desktop Shell** (required by Constitution § PR Evidence whenever `app/desktop/src/` is modified): add a dedicated shell demo spec under `app/desktop/tests/demo/` (e.g., `shll-ai-install-url.demo.ts`) that renders the welcome/not-installed state with `rk`/`hexokit` absent (stubbed via the existing `app/desktop/tests/e2e/_recover-xk-stub.cjs` pattern) so the visible `curl -fsSL https://shll.ai/install | sh` command is captured on the Linux/Xvfb shell demo lane (`just demo shll-ai-install-url --before`).

## Affected Memory

- `hexokit/build-and-release`: (modify) remove `Update Homebrew tap` step, `update_homebrew_tap` output, `HOMEBREW_TAP_TOKEN`, and `.github/formula-template.rb` from Release Flow & CI/CD; document that `sahil87/homebrew-tap` is frozen at `v3.44.x` as a read-only migration bridge and no longer pushed from release CI.
- `hexokit/hosts`: (modify) update `--install-url` default (`https://shll.ai/install`) and `curl -fsSL https://shll.ai/link | sh -s -- <peer>` references.
- `hexokit/desktop-shell`: (modify) update the `not-installed` recovery `installCommand` and welcome page `local-hint` snippet to `curl -fsSL https://shll.ai/install | sh`.
- `hexokit/ui/dialogs-and-state`: (modify) update `LinkHostPanel` (`Link new host`) `New machine` command from `https://hexokit.com/link` to `https://shll.ai/link`.
- `hexokit/architecture/cli`: (modify) update `doctor` tmux FAIL hint (`tmux.InstallHint`) and `update` unmanaged/missing-`shll` guidance URLs to `https://shll.ai/install`.
- `hexokit/architecture/tmux-runner`: (modify) update `InstallHint` / `UpgradeHint` `shll`-absent fallback URL to `https://shll.ai/install`.
- `hexokit/architecture/repo-layout`: (modify) remove `.github/formula-template.rb` and Homebrew tap mention from the `.github/` layout entry.

## Impact

- **Backend**: `app/backend/cmd/xk/{hosts_link_bootstrap.go,upgrade.go,upgrade_test.go}`, `app/backend/internal/tmux/{install_hint.go,install_hint_test.go}`, `app/backend/internal/daemon/daemon_test.go`
- **Frontend**: `app/frontend/src/components/{settings-remote-other-hosts.tsx,settings-remote-panel.test.tsx}`, `app/frontend/tests/e2e/settings-remote.spec.ts`, `app/frontend/tests/demo/settings-hosts-link-short.demo.ts`
- **Desktop shell**: `app/desktop/src/{recover.ts,recover.test.ts,welcome/welcome.html}`, plus a new shell demo spec under `app/desktop/tests/demo/` for PR evidence
- **CI / Scripts**: `.github/workflows/release.yml`, `.github/formula-template.rb` (deleted), `scripts/release.sh`
- **Docs**: `README.md`, `docs/site/install.md`
- **Post-merge housekeeping (out of repo)**: revoking the unused `HOMEBREW_TAP_TOKEN` repository secret is tracked in the parent plan's Operator Execution Rules after all 8 tool repos merge.

## Open Questions

None — all design decisions and file scopes are locked by `fab/plans/sahil/26-12-17-shll-ai-plumbing-and-tap-retirement.md` (Decisions Already Taken + H1 Brief).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Switch all `hexokit.com/{install,link}` runtime, test, and doc URLs to `https://shll.ai/{install,link}` while keeping website/docs/feed/telemetry URLs on `hexokit.com` | Locked in plan `26-12-17-shll-ai-plumbing-and-tap-retirement.md` § Goal, § Decisions Already Taken, and § H1 | S:95 R:95 A:95 D:95 |
| 2 | Certain | Remove `Update Homebrew tap` step, `update_homebrew_tap` output, and `.github/formula-template.rb` from `.github/workflows/release.yml`, and update `scripts/release.sh` tap-push copy, while preserving runtime Homebrew compatibility/migration paths (`internal/selfpath`, `upgrade.go` Cellar fallback, `local-daemon.ts`) | Locked in plan § Decisions Already Taken & § H1; frozen `sahil87/homebrew-tap` at `hexokit 3.44.0` remains a live migration bridge for legacy Brew users | S:95 R:90 A:95 D:95 |
| 3 | Certain | Collect web (`settings-hosts-link-short`), CLI (`shll-update-delegate`), and desktop-shell (new `app/desktop/tests/demo/` spec exercising the `not-installed` install command) `just demo --before` evidence | Required by Constitution § PR Evidence (touches web UI, CLI printed output, and `app/desktop/src/`) and explicitly called out in H1 step 4 | S:90 R:90 A:95 D:90 |
| 4 | Confident | Update live install docs (`README.md`, `docs/site/install.md`) to `https://shll.ai/install` and leave the already-published `docs/whats-new/4.0/index.html` release post untouched | Matches plan H1 + prompt (`+ tests + docs`) while treating published What's New archives as historical snapshots; `hexokit.com/link` stays live via the frozen shim | S:70 R:85 A:75 D:70 |

4 assumptions (3 certain, 1 confident, 0 tentative, 0 unresolved).
