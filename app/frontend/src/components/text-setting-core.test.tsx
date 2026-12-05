import { afterEach, describe, expect, it, vi } from "vitest";
import { createRoot, type Root } from "react-dom/client";
import { useTextSettingDraft } from "@/components/text-setting-core";

const ACT_ENV_KEY = "IS_REACT_ACT_ENVIRONMENT";
const env = globalThis as Record<string, unknown>;

// Added to `performance.now()` so a render can look slow to React's scheduler.
let clockSkewMs = 0;

function Field({ value, commit }: { value: string; commit: (trimmed: string) => void }) {
  // Past the scheduler's frame budget: it yields right after the commit, so the
  // mount's passive effects are still pending when the next event arrives.
  clockSkewMs += 50;
  const { draft, onChange, onKeyDown } = useTextSettingDraft(value, async (trimmed) => commit(trimmed));
  return <input aria-label="field" value={draft} onChange={onChange} onKeyDown={onKeyDown} />;
}

function typeInto(input: HTMLInputElement, text: string) {
  const setValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set;
  setValue?.call(input, text);
  input.dispatchEvent(new Event("input", { bubbles: true }));
}

describe("useTextSettingDraft", () => {
  let root: Root | null = null;
  let container: HTMLElement | null = null;
  const previousActEnv = env[ACT_ENV_KEY];

  afterEach(() => {
    root?.unmount();
    container?.remove();
    root = null;
    container = null;
    env[ACT_ENV_KEY] = previousActEnv;
    clockSkewMs = 0;
    vi.restoreAllMocks();
  });

  it("keeps an edit that lands between the mount commit and its effects", async () => {
    env[ACT_ENV_KEY] = false;
    const realNow = performance.now.bind(performance);
    vi.spyOn(performance, "now").mockImplementation(() => realNow() + clockSkewMs);

    const mounted = document.createElement("div");
    document.body.append(mounted);
    container = mounted;
    const commit = vi.fn();

    // A mutation observer runs as a microtask after the commit, ahead of the
    // scheduler task that would flush the pending effects.
    const edited = new Promise<void>((resolve) => {
      const observer = new MutationObserver(() => {
        const input = mounted.querySelector("input");
        if (!input) return;
        observer.disconnect();
        typeInto(input, "60");
        input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
        resolve();
      });
      observer.observe(mounted, { childList: true, subtree: true });
    });

    root = createRoot(mounted);
    root.render(<Field value="45" commit={commit} />);
    await edited;
    await vi.waitFor(() => expect(commit).toHaveBeenCalledWith("60"));
    expect(mounted.querySelector("input")).toHaveValue("60");
  });
});
