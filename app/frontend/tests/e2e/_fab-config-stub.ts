import type { Page } from "@playwright/test";

// Browser-level `/api/fab-config` stub shared by the Agents-tab e2e specs and
// demos. The endpoint carries only fab's `dispatch.*` machine config, so the
// stub models exactly that document: `installed`, `systemPath` and the five
// dispatch fields. Stubbing at `page.route` guarantees no run can ever write the
// developer's real `~/.fab-kit/config.yaml`; the daemon's fab wrapper has its own
// Go tests. The stub is stateful: a POST applies set/unset (null) to an
// in-memory system tier, and every GET/POST response serves the resulting
// document, so set → re-render → reset round-trips through the real SPA.

type Scalar = string | number | boolean;

const DEFAULTS: Record<string, Scalar> = {
  "dispatch.mode": "native",
  "dispatch.column_width": 45,
  "dispatch.min_cols": 50,
  "dispatch.min_rows": 20,
  "dispatch.reap_done": true,
};

type StubField = { value: Scalar; origin: string; originDetail?: string; systemValue?: Scalar };

/** Installs the stub (call before `page.goto`); returns the POST bodies seen.
 *  `system` seeds system-tier values; `env` keys win over system as origin
 *  `env` from `FAB_TEST_ENV`, carrying the shadowed `systemValue`. */
export async function stubFabConfig(
  page: Page,
  opts: {
    installed?: boolean;
    systemPath?: string;
    system?: Record<string, Scalar>;
    env?: Record<string, Scalar>;
  } = {},
): Promise<Array<Record<string, unknown>>> {
  const systemPath = opts.systemPath ?? "/home/e2e/.fab-kit/config.yaml";
  const posts: Array<Record<string, unknown>> = [];
  const system = new Map<string, Scalar>(Object.entries(opts.system ?? {}));
  const env = opts.env ?? {};
  const envDetail = "FAB_TEST_ENV";

  const document = () => {
    const fields: Record<string, StubField> = Object.fromEntries(
      Object.entries(DEFAULTS).map(([key, def]): [string, StubField] => {
        const sys = system.get(key);
        if (key in env) {
          return [key, { value: env[key], origin: "env", originDetail: envDetail, ...(sys !== undefined ? { systemValue: sys } : {}) }];
        }
        if (sys !== undefined) return [key, { value: sys, origin: "system", originDetail: systemPath }];
        return [key, { value: def, origin: "default" }];
      }),
    );
    return { installed: true, systemPath, fields };
  };

  await page.route("**/api/fab-config", async (route) => {
    const request = route.request();
    if (opts.installed === false) {
      await route.fulfill({ json: { installed: false } });
      return;
    }
    if (request.method() === "POST") {
      const patch = request.postDataJSON() as Record<string, Scalar | null>;
      posts.push(patch);
      for (const [key, value] of Object.entries(patch)) {
        if (value === null) system.delete(key);
        else system.set(key, value);
      }
    }
    await route.fulfill({ json: document() });
  });
  return posts;
}
