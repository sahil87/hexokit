import { describe, it, expect, afterEach, vi } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor } from "@testing-library/react";
import { CronCreateDialog } from "./cron-create-dialog";
import type { CronEntry } from "@/api/client";

type RecordedCall = { url: string; body: Record<string, unknown> };

function installFetch() {
  const calls: RecordedCall[] = [];
  const stub = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({
      url: String(input),
      body: init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {},
    });
    return new Response(JSON.stringify({ id: "a1b2" }), {
      status: 201,
      headers: { "Content-Type": "application/json" },
    });
  });
  vi.stubGlobal("fetch", stub);
  return { stub, calls };
}

function renderDialog(onClose = vi.fn()) {
  render(<CronCreateDialog server="srv" onClose={onClose} />);
  return onClose;
}

/** The minimal valid form: a payload and the default `every` interval. */
function fillValidForm() {
  fireEvent.change(screen.getByLabelText("Payload"), { target: { value: "wake up" } });
  fireEvent.change(screen.getByLabelText("Interval"), { target: { value: "5m" } });
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("CronCreateDialog", () => {
  it("default submit posts deliver:immediate with the fixed operator target", async () => {
    const { calls } = installFetch();
    const onClose = renderDialog();
    fillValidForm();
    fireEvent.click(screen.getByRole("button", { name: "Create entry" }));
    await waitFor(() =>
      expect(calls).toEqual([
        {
          url: "/api/cron/create?server=srv",
          body: {
            schedule: { kind: "every", interval: "5m" },
            target: { kind: "role", role: "operator" },
            payload: "wake up",
            deliver: "immediate",
          },
        },
      ]),
    );
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it("selecting Skip if busy posts deliver:skip-if-busy", async () => {
    const { calls } = installFetch();
    renderDialog();
    fillValidForm();
    fireEvent.click(screen.getByRole("button", { name: "Skip if busy" }));
    fireEvent.click(screen.getByRole("button", { name: "Create entry" }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].body.deliver).toBe("skip-if-busy");
  });

  it("the Delivery group is keyboard-reachable and aria-pressed reflects the choice", () => {
    installFetch();
    renderDialog();
    const group = screen.getByRole("group", { name: "Delivery" });
    const immediate = screen.getByRole("button", { name: "Immediate" });
    const whenIdle = screen.getByRole("button", { name: "When idle" });
    const skipIfBusy = screen.getByRole("button", { name: "Skip if busy" });
    expect(group).toContainElement(immediate);
    expect(group).toContainElement(whenIdle);
    expect(group).toContainElement(skipIfBusy);
    expect(immediate).toHaveAttribute("aria-pressed", "true");
    expect(whenIdle).toHaveAttribute("aria-pressed", "false");
    expect(skipIfBusy).toHaveAttribute("aria-pressed", "false");
    skipIfBusy.focus();
    expect(skipIfBusy).toHaveFocus();
    fireEvent.click(skipIfBusy);
    expect(skipIfBusy).toHaveAttribute("aria-pressed", "true");
    expect(immediate).toHaveAttribute("aria-pressed", "false");
  });
});

describe("CronCreateDialog (Once kind)", () => {
  const pressed = (name: string) =>
    screen.getByRole("button", { name }).getAttribute("aria-pressed");

  it("offers Once as the fourth schedule kind with one duration input", () => {
    installFetch();
    renderDialog();
    const group = screen.getByRole("group", { name: "Schedule kind" });
    expect(
      [...group.querySelectorAll("button")].map((button) => button.textContent),
    ).toEqual(["Every", "Backoff", "Cron", "Once"]);
    expect(screen.queryByLabelText("Fire in")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Once" }));
    expect(screen.getByLabelText("Fire in")).toHaveValue("");
    expect(screen.queryByLabelText("Interval")).toBeNull();
    // The stored-time hint belongs to editing a one-shot only.
    expect(screen.queryByTestId("cron-edit-once-at")).toBeNull();
  });

  it("create with Once posts {kind: once, in} and defaults delivery to when-idle", async () => {
    const { calls } = installFetch();
    const onClose = renderDialog();
    fireEvent.change(screen.getByLabelText("Payload"), { target: { value: "re-check" } });
    fireEvent.click(screen.getByRole("button", { name: "Once" }));
    expect(pressed("When idle")).toBe("true");
    expect(pressed("Immediate")).toBe("false");
    fireEvent.change(screen.getByLabelText("Fire in"), { target: { value: " 20m " } });
    fireEvent.click(screen.getByRole("button", { name: "Create entry" }));
    await waitFor(() =>
      expect(calls).toEqual([
        {
          url: "/api/cron/create?server=srv",
          body: {
            schedule: { kind: "once", in: "20m" },
            target: { kind: "role", role: "operator" },
            payload: "re-check",
            deliver: "when-idle",
          },
        },
      ]),
    );
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it("Once needs its duration: the submit stays disabled while it is empty", () => {
    const { calls } = installFetch();
    renderDialog();
    fireEvent.change(screen.getByLabelText("Payload"), { target: { value: "re-check" } });
    fireEvent.click(screen.getByRole("button", { name: "Once" }));
    const submit = screen.getByRole("button", { name: "Create entry" });
    expect(submit).toBeDisabled();
    fireEvent.keyDown(screen.getByLabelText("Fire in"), { key: "Enter" });
    expect(calls).toHaveLength(0);
    fireEvent.change(screen.getByLabelText("Fire in"), { target: { value: "20m" } });
    expect(submit).toBeEnabled();
  });

  it("keeps a delivery the user chose before selecting Once", async () => {
    const { calls } = installFetch();
    renderDialog();
    fireEvent.change(screen.getByLabelText("Payload"), { target: { value: "re-check" } });
    fireEvent.click(screen.getByRole("button", { name: "Skip if busy" }));
    fireEvent.click(screen.getByRole("button", { name: "Once" }));
    expect(pressed("Skip if busy")).toBe("true");
    expect(pressed("When idle")).toBe("false");
    fireEvent.change(screen.getByLabelText("Fire in"), { target: { value: "20m" } });
    fireEvent.click(screen.getByRole("button", { name: "Create entry" }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].body.deliver).toBe("skip-if-busy");
  });

  it("keeps an explicit Immediate even though it matches the starting default", async () => {
    const { calls } = installFetch();
    renderDialog();
    fireEvent.change(screen.getByLabelText("Payload"), { target: { value: "re-check" } });
    fireEvent.click(screen.getByRole("button", { name: "Immediate" }));
    fireEvent.click(screen.getByRole("button", { name: "Once" }));
    expect(pressed("Immediate")).toBe("true");
    fireEvent.change(screen.getByLabelText("Fire in"), { target: { value: "20m" } });
    fireEvent.click(screen.getByRole("button", { name: "Create entry" }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].body.deliver).toBe("immediate");
  });

  it("an untouched delivery returns to immediate when the kind leaves Once", async () => {
    const { calls } = installFetch();
    renderDialog();
    fireEvent.click(screen.getByRole("button", { name: "Once" }));
    expect(pressed("When idle")).toBe("true");
    fireEvent.click(screen.getByRole("button", { name: "Every" }));
    expect(pressed("Immediate")).toBe("true");
    fillValidForm();
    fireEvent.click(screen.getByRole("button", { name: "Create entry" }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].body).toMatchObject({
      schedule: { kind: "every", interval: "5m" },
      deliver: "immediate",
    });
  });
});

describe("CronCreateDialog (edit mode)", () => {
  const ENTRY: CronEntry = {
    id: "a3f9",
    name: "operator tick",
    schedule: { kind: "every", interval: "30m" },
    target: { kind: "role", role: "operator" },
    payload: "check the queue",
    deliver: "when-idle",
    lastFired: 0,
  };

  function renderEdit(entry: CronEntry = ENTRY, onClose = vi.fn()) {
    render(<CronCreateDialog server="srv" entry={entry} onClose={onClose} />);
    return onClose;
  }

  function installEditFetch(status = 200, body: unknown = { id: "a3f9" }) {
    const calls: RecordedCall[] = [];
    const stub = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({
        url: String(input),
        body: init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {},
      });
      return new Response(JSON.stringify(body), {
        status,
        headers: { "Content-Type": "application/json" },
      });
    });
    vi.stubGlobal("fetch", stub);
    return { stub, calls };
  }

  it("keeps the plan subscription when saving a name or delivery change", async () => {
    const { calls } = installEditFetch();
    renderEdit({
      ...ENTRY,
      schedule: { kind: "once" },
      wakeOn: { event: "plan-done", group: "auth" },
    });
    expect(screen.getByText("once, when plan auth is done")).toBeInTheDocument();
    expect(screen.queryByLabelText("Fire in")).not.toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "Schedule kind" })).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "auth PRs" } });
    fireEvent.click(screen.getByRole("button", { name: "Immediate" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(calls).toEqual([
        { url: "/api/cron/edit?server=srv", body: { id: "a3f9", name: "auth PRs", deliver: "immediate" } },
      ]),
    );
  });

  it("shows Edit entry / Save with the entry's fields prefilled", () => {
    installEditFetch();
    renderEdit();
    expect(screen.getByRole("dialog", { name: "Edit entry" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeInTheDocument();
    expect(screen.getByLabelText("Name")).toHaveValue("operator tick");
    expect(screen.getByLabelText("Interval")).toHaveValue("30m");
    expect(screen.getByRole("button", { name: "When idle" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
  });

  it("offers no Once kind for the operator-loop entry, which the server will not store as a one-shot", () => {
    installEditFetch();
    renderEdit({
      ...ENTRY,
      run: "operator-loop",
      schedule: { kind: "backoff", min: "3m", max: "24m" },
    });
    const group = screen.getByRole("group", { name: "Schedule kind" });
    expect(
      [...group.querySelectorAll("button")].map((button) => button.textContent),
    ).toEqual(["Every", "Backoff", "Cron"]);
  });

  it("offers no Once kind for an entry with a wake trigger, which a one-shot cannot carry", () => {
    installEditFetch();
    renderEdit({ ...ENTRY, wakeOn: { event: "agent-state-change", scope: "server", debounce: "1m0s" } });
    const group = screen.getByRole("group", { name: "Schedule kind" });
    expect(
      [...group.querySelectorAll("button")].map((button) => button.textContent),
    ).toEqual(["Every", "Backoff", "Cron"]);
  });

  it("renders target and payload read-only (no editable controls for them)", () => {
    installEditFetch();
    renderEdit();
    expect(screen.getByTestId("cron-edit-target")).toHaveTextContent("role: operator");
    expect(screen.getByTestId("cron-edit-payload")).toHaveTextContent("check the queue");
    expect(screen.queryByLabelText("Payload")).toBeNull();
  });

  it("submits only the changed fields (name only → {id, name})", async () => {
    const { calls } = installEditFetch();
    const onClose = renderEdit();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "renamed" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(calls).toEqual([
        { url: "/api/cron/edit?server=srv", body: { id: "a3f9", name: "renamed" } },
      ]),
    );
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it("a kind change replaces the whole schedule", async () => {
    const { calls } = installEditFetch();
    renderEdit();
    fireEvent.click(screen.getByRole("button", { name: "Cron" }));
    fireEvent.change(screen.getByLabelText("Cron expression"), { target: { value: "0 9 * * *" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].body).toEqual({
      id: "a3f9",
      schedule: { kind: "cron", expr: "0 9 * * *" },
    });
  });

  it("switching a respawn entry's if-absent to Skip sends ifAbsent + respawn: [] (clear)", async () => {
    const { calls } = installEditFetch();
    renderEdit({ ...ENTRY, ifAbsent: "respawn", respawn: ["rk", "operator"] });
    expect(screen.getByLabelText("Respawn argv")).toHaveValue("rk operator");
    fireEvent.click(screen.getByRole("button", { name: "Skip" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].body).toEqual({ id: "a3f9", ifAbsent: "skip", respawn: [] });
  });

  it("a 400 renders the server's error text inline and the dialog stays open", async () => {
    const { calls } = installEditFetch(400, { error: "unknown deliver value" });
    const onClose = renderEdit();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "renamed" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(await screen.findByRole("alert")).toHaveTextContent("unknown deliver value");
    expect(screen.getByRole("dialog", { name: "Edit entry" })).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("a 409 renders a retryable inline error and the dialog stays open", async () => {
    const { calls } = installEditFetch(409, { error: "cron tick in progress" });
    const onClose = renderEdit();
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "renamed" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(await screen.findByRole("alert")).toHaveTextContent("cron tick in progress");
    expect(screen.getByRole("dialog", { name: "Edit entry" })).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
    // Retryable: Save is armed again once the rejection settles.
    await waitFor(() => expect(screen.getByRole("button", { name: "Save" })).toBeEnabled());
  });

  describe("a stored one-shot", () => {
    // Built from LOCAL calendar fields so the hint's text holds in any zone.
    const ONCE_AT = Math.floor(new Date(2026, 11, 6, 9, 25).getTime() / 1000);
    const ONCE_ENTRY: CronEntry = {
      id: "k7q2",
      name: "re-check the deploy",
      schedule: { kind: "once", at: ONCE_AT },
      target: { kind: "role", role: "operator" },
      payload: "re-check the deploy and report",
      deliver: "when-idle",
      lastFired: 0,
      nextFire: ONCE_AT,
    };

    it("opens on the Once kind with an empty duration and the stored time as a hint", () => {
      installEditFetch();
      renderEdit(ONCE_ENTRY);
      expect(screen.getByRole("button", { name: "Once" })).toHaveAttribute("aria-pressed", "true");
      expect(screen.getByRole("button", { name: "Every" })).toHaveAttribute(
        "aria-pressed",
        "false",
      );
      expect(screen.queryByLabelText("Interval")).toBeNull();
      expect(screen.getByLabelText("Fire in")).toHaveValue("");
      expect(screen.getByTestId("cron-edit-once-at")).toHaveTextContent(
        "currently once at 2026-12-06 09:25 — leave empty to keep it",
      );
    });

    it("is submittable with an empty duration and sends no schedule", async () => {
      const { calls } = installEditFetch();
      const onClose = renderEdit(ONCE_ENTRY);
      const save = screen.getByRole("button", { name: "Save" });
      expect(save).toBeEnabled();
      fireEvent.change(screen.getByLabelText("Name"), { target: { value: "renamed" } });
      fireEvent.click(save);
      await waitFor(() =>
        expect(calls).toEqual([
          { url: "/api/cron/edit?server=srv", body: { id: "k7q2", name: "renamed" } },
        ]),
      );
      await waitFor(() => expect(onClose).toHaveBeenCalled());
    });

    it("a filled duration re-arms it: the schedule goes out as {kind: once, in}", async () => {
      const { calls } = installEditFetch();
      renderEdit(ONCE_ENTRY);
      fireEvent.change(screen.getByLabelText("Fire in"), { target: { value: "45m" } });
      fireEvent.click(screen.getByRole("button", { name: "Save" }));
      await waitFor(() => expect(calls).toHaveLength(1));
      expect(calls[0].body).toEqual({ id: "k7q2", schedule: { kind: "once", in: "45m" } });
    });

    it("a missing stored time reads as unknown, never a made-up one", () => {
      installEditFetch();
      renderEdit({ ...ONCE_ENTRY, schedule: { kind: "once" } });
      expect(screen.getByTestId("cron-edit-once-at")).toHaveTextContent(
        "currently once at an unknown time",
      );
    });

    it("changing its kind replaces the schedule and leaves the stored delivery alone", async () => {
      const { calls } = installEditFetch();
      renderEdit(ONCE_ENTRY);
      fireEvent.click(screen.getByRole("button", { name: "Every" }));
      expect(screen.queryByTestId("cron-edit-once-at")).toBeNull();
      expect(screen.getByRole("button", { name: "When idle" })).toHaveAttribute(
        "aria-pressed",
        "true",
      );
      fireEvent.change(screen.getByLabelText("Interval"), { target: { value: "1h" } });
      fireEvent.click(screen.getByRole("button", { name: "Save" }));
      await waitFor(() => expect(calls).toHaveLength(1));
      expect(calls[0].body).toEqual({ id: "k7q2", schedule: { kind: "every", interval: "1h" } });
    });
  });

  it("turning a repeating entry into a one-shot needs a duration and keeps its delivery", async () => {
    const { calls } = installEditFetch();
    renderEdit({ ...ENTRY, deliver: "immediate" });
    fireEvent.click(screen.getByRole("button", { name: "Once" }));
    const save = screen.getByRole("button", { name: "Save" });
    expect(save).toBeDisabled();
    // No stored one-shot time to keep, so no hint.
    expect(screen.queryByTestId("cron-edit-once-at")).toBeNull();
    expect(screen.getByRole("button", { name: "Immediate" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    fireEvent.change(screen.getByLabelText("Fire in"), { target: { value: "20m" } });
    expect(save).toBeEnabled();
    fireEvent.click(save);
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0].body).toEqual({ id: "a3f9", schedule: { kind: "once", in: "20m" } });
  });
});
