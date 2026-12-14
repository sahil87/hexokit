import { test, expect, type Page } from "@playwright/test";

// Recovery section on the Host Overview (`/`) — the zone for
// pre-shutdown cohort workspaces whose layout snapshots survived on disk. It
// renders ONLY when GET /api/recovery returns a non-empty offers list (zero
// footprint otherwise), slotted between the WORKSPACES and SERVICES zones
// with a SectionHeading labelled "Recovery". Each offer renders one row: a
// selection checkbox (checked by default), a chevron expander, a hollow
// (non-live) dot, the server name, a meta line, a Restore button, and an ×
// dismiss button. When >=1 resumable agent exists across offers, a default-on
// `Resume agents (N)` checkbox rides the heading's side slot alongside
// `Restore all (N)` / `Restore selected (K)` and `Dismiss all` / `Dismiss
// selected` when more than one offer exists. The offer list and both mutating
// POSTs are route-mocked (the mutating routes carry the trailing `*` glob);
// everything else rides the real e2e backend.
//
// Shared setup: **/api/recovery (GET) → {"offers": [...]} from a MUTABLE list
// the mutation tests shrink before the component's post-mutation refetch,
// plus a call counter that proves mount-fetch + refetch;
// **/api/recovery/restore* (POST) → 200 with a report body, request body
// captured; **/api/recovery/dismiss* (POST) → 200 {"ok":true}, body captured.
// **/api/servers (GET) → a single server `dev`, so the WORKSPACES zone is
// deterministic. Readiness signal: the `Workspaces` zone heading is visible.

const OFFER_KIT = {
  server: "kit",
  takenAt: new Date(Date.now() - 3600_000).toISOString(),
  shutdownAt: new Date(Date.now() - 3600_000).toISOString(),
  sessionCount: 1,
  windowCount: 2,
  resumableCount: 1,
  sessions: [
    {
      name: "dev",
      color: "4",
      windows: [
        { index: 0, name: "shell", paneCount: 1, commands: ["zsh"], resumable: false },
        {
          index: 1,
          name: "agent",
          paneCount: 2,
          commands: ["zsh", "claude -c"],
          agentSessions: [{ cli: "claude", ref: "claude:abc123", resumable: true }],
          resumable: true,
        },
      ],
    },
  ],
};

const OFFER_WORK = {
  server: "work",
  takenAt: new Date(Date.now() - 120_000).toISOString(),
  shutdownAt: new Date(Date.now() - 120_000).toISOString(),
  sessionCount: 2,
  windowCount: 3,
  resumableCount: 1,
  sessions: [
    {
      name: "ops",
      windows: [
        {
          index: 0,
          name: "codex-tab",
          paneCount: 1,
          commands: ["codex"],
          agentSessions: [{ cli: "codex", ref: "codex:xyz99", resumable: true }],
          resumable: true,
        },
      ],
    },
  ],
};

/** Route-mock the recovery endpoints. `offers` is mutable so a mutation test
 *  can shrink the list the refetch then returns. Returns request loggers. */
async function mockRecovery(page: Page, offers: object[]) {
  const state = { offers };
  const getCount = { n: 0 };
  const restoreBodies: unknown[] = [];
  const dismissBodies: unknown[] = [];

  await page.route("**/api/recovery/restore*", async (route) => {
    const body = route.request().postDataJSON() as { server?: string };
    restoreBodies.push(body);
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        server: body.server,
        sessions: [
          {
            name: "dev",
            windows: [{ index: 1, name: "agent", panes: 2, resumedAgents: ["claude:abc123"] }],
          },
        ],
      }),
    });
  });
  await page.route("**/api/recovery/dismiss*", async (route) => {
    dismissBodies.push(route.request().postDataJSON());
    await route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' });
  });
  await page.route("**/api/recovery", async (route) => {
    getCount.n += 1;
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ offers: state.offers }),
    });
  });

  return { state, getCount, restoreBodies, dismissBodies };
}

/** Deterministic WORKSPACES zone — the section under test sits between it
 *  and SERVICES, and a restore success refetches this list. */
async function mockServers(page: Page) {
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: "dev", sessionCount: 1 }]),
    }),
  );
}

async function gotoHost(page: Page) {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Workspaces" })).toBeVisible({
    timeout: 15_000,
  });
}

test.describe("Recovery section", () => {
  /**
   * Proves: with an empty offers list the section leaves no heading, no
   * region landmark, and no reserved space — the surrounding zones render
   * normally.
   *
   * Steps:
   * 1. Mock /api/recovery with an empty offers list; load `/`.
   * 2. Assert no `region` or `heading` named "Recovery" exists.
   * 3. Assert the neighbouring `Services` zone heading renders.
   */
  test("empty offers render NO Recovery section — zero footprint between WORKSPACES and SERVICES", async ({
    page,
  }) => {
    await mockRecovery(page, []);
    await mockServers(page);
    await gotoHost(page);

    await expect(page.getByRole("region", { name: "Recovery" })).toHaveCount(0);
    await expect(page.getByRole("heading", { name: "Recovery" })).toHaveCount(0);
    await expect(page.getByRole("heading", { name: "Services" })).toBeVisible();
  });

  /**
   * Proves: the section anatomy — heading, default-on `Resume agents` checkbox,
   * one row per offer (selection checkbox, hollow dot, meta line with agent
   * count and shutdown age, Restore + dismiss buttons), and Restore all (2).
   *
   * Steps:
   * 1. Mock two offers (`kit`, `work`); load `/`.
   * 2. Assert the `Recovery` region, heading, checked `Resume agents`
   *    checkbox, and `Restore all (2)` button are visible.
   * 3. On the `kit` row assert the checked selection checkbox, hollow dot
   *    (`not running`), meta line `1 group · 2 tabs · 1 agent · active before
   *    shutdown (1h ago)`, and `Restore kit` / `Dismiss recovery for kit`
   *    buttons; assert the `work` row exists.
   */
  test("populated offers render the heading, Resume agents toggle, per-row checkboxes, and Restore all (2)", async ({
    page,
  }) => {
    await mockRecovery(page, [OFFER_KIT, OFFER_WORK]);
    await mockServers(page);
    await gotoHost(page);

    const region = page.getByRole("region", { name: "Recovery" });
    await expect(region).toBeVisible();
    await expect(page.getByRole("heading", { name: "Recovery" })).toBeVisible();
    await expect(page.getByRole("checkbox", { name: "Resume agents" })).toBeChecked();
    await expect(page.getByRole("button", { name: "Restore all (2)" })).toBeVisible();

    const kitRow = page.getByTestId("recovery-row-kit");
    await expect(kitRow).toBeVisible();
    await expect(kitRow.getByRole("checkbox", { name: "Select kit" })).toBeChecked();
    await expect(kitRow.getByRole("img", { name: "not running" })).toBeVisible();
    await expect(kitRow).toContainText(
      "1 group · 2 tabs · 1 agent · active before shutdown (1h ago)",
    );
    await expect(kitRow.getByRole("button", { name: "Restore kit" })).toBeVisible();
    await expect(kitRow.getByRole("button", { name: "Dismiss recovery for kit" })).toBeVisible();
    await expect(page.getByTestId("recovery-row-work")).toBeVisible();
  });

  /**
   * Proves: expanding a row reveals its inline layout tree with per-agent pills
   * reflecting the `Resume agents` checkbox (`claude · resume` when checked,
   * `claude · shell only` when unchecked), and carries no interactive buttons.
   *
   * Steps:
   * 1. Mock one offer (`kit`); load `/`.
   * 2. Assert the toggle starts aria-expanded="false" and no `claude · resume`
   *    pill is in the DOM.
   * 3. Click `Show layout for kit`; assert the tree shows both tab lines,
   *    former commands, and `claude · resume` with zero buttons inside.
   * 4. Uncheck `Resume agents` and assert the pill switches to
   *    `claude · shell only`.
   */
  test("the chevron expands the read-only session tree and pills reflect the Resume agents toggle", async ({
    page,
  }) => {
    await mockRecovery(page, [OFFER_KIT]);
    await mockServers(page);
    await gotoHost(page);

    const toggle = page.getByRole("button", { name: "Show layout for kit" });
    await expect(toggle).toBeVisible();
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await expect(page.getByText("claude · resume")).toHaveCount(0);

    await toggle.click();
    const expandedToggle = page.getByRole("button", { name: "Hide layout for kit" });
    await expect(expandedToggle).toHaveAttribute("aria-expanded", "true");
    const tree = page.getByTestId("recovery-session-dev");
    await expect(tree).toBeVisible();
    await expect(tree).toContainText("dev");
    await expect(tree).toContainText("0: shell · 1 pane");
    await expect(tree).toContainText("1: agent · 2 panes");
    await expect(tree).toContainText("zsh, claude -c");
    await expect(tree.getByText("claude · resume")).toBeVisible();
    await expect(tree.getByRole("button")).toHaveCount(0);

    await page.getByRole("checkbox", { name: "Resume agents" }).uncheck();
    await expect(tree.getByText("claude · shell only")).toBeVisible();
  });

  /**
   * Proves: the restore flow's default path sends `resumeAgents: true`,
   * removes the row, and refetches the offers list.
   *
   * Steps:
   * 1. Mock two offers; load `/`; assert `kit` and 1 GET so far.
   * 2. Shrink the mocked offers to `work` only, then click `Restore kit`.
   * 3. Assert one restore POST with body {"server": "kit", "resumeAgents": true}.
   * 4. Assert the `kit` row is gone, `work` remains, and GET reaches 2.
   */
  test("restore POSTs {server, resumeAgents:true} by default, removes the row, and refetches", async ({
    page,
  }) => {
    const { state, getCount, restoreBodies } = await mockRecovery(page, [OFFER_KIT, OFFER_WORK]);
    await mockServers(page);
    await gotoHost(page);
    await expect(page.getByTestId("recovery-row-kit")).toBeVisible();
    expect(getCount.n).toBe(1);

    state.offers = [OFFER_WORK];
    await page.getByRole("button", { name: "Restore kit" }).click();

    await expect.poll(() => restoreBodies.length).toBe(1);
    expect(restoreBodies[0]).toEqual({ server: "kit", resumeAgents: true });
    await expect(page.getByTestId("recovery-row-kit")).toHaveCount(0);
    await expect(page.getByTestId("recovery-row-work")).toBeVisible();
    await expect.poll(() => getCount.n).toBe(2);
  });

  /**
   * Proves: unchecking a workspace row narrows bulk restore to the selected
   * subset (`Restore selected (1)`), and unchecking `Resume agents` sends
   * `resumeAgents: false` (shells-only opt-out).
   *
   * Steps:
   * 1. Mock two offers (`kit`, `work`); load `/`.
   * 2. Uncheck `Select work`; assert the bulk button reads `Restore selected (1)`.
   * 3. Uncheck `Resume agents`.
   * 4. Update the mutable offers list to `[OFFER_WORK]` and click
   *    `Restore selected (1)`.
   * 5. Assert only one restore POST landed with `{"server": "kit", "resumeAgents": false}`
   *    and `work` remains in the DOM.
   */
  test("partial checkbox selection and shells-only opt-out send only selected workspaces with resumeAgents:false", async ({
    page,
  }) => {
    const { state, restoreBodies } = await mockRecovery(page, [OFFER_KIT, OFFER_WORK]);
    await mockServers(page);
    await gotoHost(page);

    await expect(page.getByRole("button", { name: "Restore all (2)" })).toBeVisible();
    await page.getByRole("checkbox", { name: "Select work" }).uncheck();
    const restoreSelected = page.getByRole("button", { name: "Restore selected (1)" });
    await expect(restoreSelected).toBeVisible();
    await page.getByRole("checkbox", { name: "Resume agents" }).uncheck();

    state.offers = [OFFER_WORK];
    await restoreSelected.click();

    await expect.poll(() => restoreBodies.length).toBe(1);
    expect(restoreBodies[0]).toEqual({ server: "kit", resumeAgents: false });
    await expect(page.getByTestId("recovery-row-kit")).toHaveCount(0);
    await expect(page.getByTestId("recovery-row-work")).toBeVisible();
  });

  /**
   * Proves: the dismiss flow — POST, then the row leaves the offer list.
   *
   * Steps:
   * 1. Mock two offers; load `/`.
   * 2. Shrink the mocked offers to `work` only, then click
   *    `Dismiss recovery for kit`.
   * 3. Assert one dismiss POST with body {"server": "kit"}.
   * 4. Assert the `kit` row is gone and `work` remains.
   */
  test("dismiss POSTs the server name and removes the row", async ({ page }) => {
    const { state, dismissBodies } = await mockRecovery(page, [OFFER_KIT, OFFER_WORK]);
    await mockServers(page);
    await gotoHost(page);
    await expect(page.getByTestId("recovery-row-kit")).toBeVisible();

    state.offers = [OFFER_WORK];
    await page.getByRole("button", { name: "Dismiss recovery for kit" }).click();

    await expect.poll(() => dismissBodies.length).toBe(1);
    expect(dismissBodies[0]).toEqual({ server: "kit" });
    await expect(page.getByTestId("recovery-row-kit")).toHaveCount(0);
    await expect(page.getByTestId("recovery-row-work")).toBeVisible();
  });

  /**
   * Proves: the heading's Dismiss-all control drives sequential per-server
   * dismisses and collapses the Recovery region when empty.
   *
   * Steps:
   * 1. Mock two offers (`kit`, `work`); load `/`; assert `Dismiss all`.
   * 2. Empty the mocked offers list, then click `Dismiss all`.
   * 3. Assert two dismiss POSTs land: {"server": "kit"} then {"server": "work"}.
   * 4. Assert the `Recovery` region leaves the DOM.
   */
  test("Dismiss all POSTs one dismiss per server and the section leaves the DOM", async ({
    page,
  }) => {
    const { state, dismissBodies } = await mockRecovery(page, [OFFER_KIT, OFFER_WORK]);
    await mockServers(page);
    await gotoHost(page);
    await expect(page.getByRole("button", { name: "Dismiss all" })).toBeVisible();

    state.offers = [];
    await page.getByRole("button", { name: "Dismiss all" }).click();

    await expect.poll(() => dismissBodies.length).toBe(2);
    expect(dismissBodies).toEqual([{ server: "kit" }, { server: "work" }]);
    await expect(page.getByRole("region", { name: "Recovery" })).toHaveCount(0);
  });
});
