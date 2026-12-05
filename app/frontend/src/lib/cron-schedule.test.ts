import { describe, expect, it } from "vitest";
import {
  describeDeliver,
  describeOnceAt,
  describeSchedule,
  humanizeDuration,
} from "./cron-schedule";

// A one-shot's fire time built from LOCAL calendar fields, so the expected
// sentence holds in whatever zone the suite runs.
const ONCE_AT = Math.floor(new Date(2026, 11, 6, 9, 25).getTime() / 1000);
const ONCE_SENTENCE = "once at 2026-12-06 09:25";

describe("humanizeDuration", () => {
  it.each([
    ["60s", "1 minute"],
    ["1s", "1 second"],
    ["45s", "45 seconds"],
    ["30m", "30 minutes"],
    ["1m", "1 minute"],
    ["1h", "1 hour"],
    ["2h", "2 hours"],
    ["90m", "1 hour 30 minutes"],
    ["1h30m", "1 hour 30 minutes"],
    ["90s", "1 minute 30 seconds"],
    ["24h", "24 hours"],
    ["500ms", "less than 1 second"],
    ["250us", "less than 1 second"],
  ])("humanizes %s as %s", (raw, expected) => {
    expect(humanizeDuration(raw)).toBe(expected);
  });

  it("passes unparseable input through verbatim", () => {
    expect(humanizeDuration("hourly")).toBe("hourly");
    expect(humanizeDuration("")).toBe("");
  });
});

describe("describeSchedule", () => {
  it("words the operator-loop ladder around tracked items, not agent activity", () => {
    expect(
      describeSchedule({
        run: "operator-loop",
        schedule: { kind: "backoff", min: "3m", max: "24m" },
        wakeOn: { event: "agent-state-change" },
      }),
    ).toBe(
      "checks tracked items, backing off from 3 minutes up to 24 minutes while nothing changes; wakes on agent-state-change",
    );
  });

  it('describes {kind:"every"} as "every {duration}"', () => {
    expect(describeSchedule({ schedule: { kind: "every", interval: "1h" } })).toBe("every hour");
    expect(describeSchedule({ schedule: { kind: "every", interval: "30m" } })).toBe(
      "every 30 minutes",
    );
    expect(describeSchedule({ schedule: { kind: "every", interval: "60s" } })).toBe(
      "every minute",
    );
  });

  it("describes a backoff schedule as a range since last activity", () => {
    expect(
      describeSchedule({ schedule: { kind: "backoff", min: "60s", max: "30m" } }),
    ).toBe("backs off from 1 minute up to 30 minutes since last activity");
  });

  it("describes a cron-kind entry as the raw expression", () => {
    expect(describeSchedule({ schedule: { kind: "cron", expr: "0 * * * *" } })).toBe(
      "0 * * * *",
    );
    expect(describeSchedule({ schedule: { kind: "cron" } })).toBe("cron expression");
  });

  it("includes wakeOn when present", () => {
    expect(
      describeSchedule({
        schedule: { kind: "every", interval: "1h" },
        wakeOn: { event: "session-change" },
      }),
    ).toBe("every hour; wakes on session-change");
  });

  it("renders an unknown kind without fabricating a phrasing", () => {
    expect(describeSchedule({ schedule: { kind: "weird" } })).toBe("unknown schedule (weird)");
  });

  it("describes a one-shot as once at its local date and time", () => {
    expect(describeSchedule({ schedule: { kind: "once", at: ONCE_AT } })).toBe(ONCE_SENTENCE);
  });

  it("never fabricates a time for a one-shot without a usable at", () => {
    expect(describeSchedule({ schedule: { kind: "once" } })).toBe("once at an unknown time");
    expect(describeSchedule({ schedule: { kind: "once", at: 0 } })).toBe(
      "once at an unknown time",
    );
  });

  it("appends wakeOn to a one-shot like any other kind", () => {
    expect(
      describeSchedule({
        schedule: { kind: "once", at: ONCE_AT },
        wakeOn: { event: "agent-state-change" },
      }),
    ).toBe(`${ONCE_SENTENCE}; wakes on agent-state-change`);
  });
});

it("describes an untimed plan completion without repeating the wake condition", () => {
  expect(
    describeSchedule({
      schedule: { kind: "once" },
      wakeOn: { event: "plan-done", group: "auth" },
    }),
  ).toBe("once, when plan auth is done");
});

describe("describeOnceAt", () => {
  it("is the one-shot sentence describeSchedule renders", () => {
    expect(describeOnceAt(ONCE_AT)).toBe(ONCE_SENTENCE);
    expect(describeOnceAt(undefined)).toBe("once at an unknown time");
  });
});

describe("describeDeliver", () => {
  it("describes absent/empty/immediate as delivered immediately", () => {
    expect(describeDeliver(undefined)).toBe("delivered immediately");
    expect(describeDeliver("")).toBe("delivered immediately");
    expect(describeDeliver("immediate")).toBe("delivered immediately");
  });

  it("describes when-idle as held until idle, bounded by the hold window", () => {
    expect(describeDeliver("when-idle")).toBe("held until the agent is idle (up to 2h)");
  });

  it("drops the hold bound for when-idle on a one-shot, and only there", () => {
    expect(describeDeliver("when-idle", "once")).toBe("held until the agent is idle");
    expect(describeDeliver("when-idle", "every")).toBe(
      "held until the agent is idle (up to 2h)",
    );
  });

  it("words the other policies the same on a one-shot", () => {
    expect(describeDeliver("immediate", "once")).toBe("delivered immediately");
    expect(describeDeliver("", "once")).toBe("delivered immediately");
    expect(describeDeliver("skip-if-busy", "once")).toBe("skipped when the agent is busy");
  });

  it("describes skip-if-busy as skipped when busy", () => {
    expect(describeDeliver("skip-if-busy")).toBe("skipped when the agent is busy");
  });

  it("passes an unknown value through verbatim", () => {
    expect(describeDeliver("weird")).toBe("weird");
  });
});
