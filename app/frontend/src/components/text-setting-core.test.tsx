import { act, useLayoutEffect, type ChangeEvent } from "react";
import { flushSync } from "react-dom";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";
import { useTextSettingDraft } from "@/components/text-setting-core";

type Draft = ReturnType<typeof useTextSettingDraft>;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
let api: Draft | null = null;

function Probe({ value }: { value: string }) {
  api = useTextSettingDraft(value, async () => {});
  return null;
}

function current(): Draft {
  if (!api) throw new Error("probe not rendered");
  return api;
}

function change(text: string) {
  current().onChange({ target: { value: text } } as ChangeEvent<HTMLInputElement>);
}

// Layout effects run after commit and before the passive mount effects, so
// this edits the draft in the window where a loaded page's mount effects are
// still pending.
function EditBeforeMountEffects({ text }: { text: string }) {
  useLayoutEffect(() => change(text), [text]);
  return null;
}

// Every render keeps the same tree shape, so a new value re-renders the
// probe instead of remounting it.
function tree(value: string, editFirst?: string) {
  return (
    <>
      <Probe value={value} />
      {editFirst !== undefined && <EditBeforeMountEffects text={editFirst} />}
    </>
  );
}

async function renderProbe(value: string, editFirst?: string) {
  host = document.createElement("div");
  const r = createRoot(host);
  root = r;
  await act(async () => r.render(tree(value, editFirst)));
}

async function settle() {
  await act(async () => {});
}

afterEach(async () => {
  await act(async () => root?.unmount());
  root = null;
  host = null;
  api = null;
});

describe("useTextSettingDraft", () => {
  it("keeps an edit made before the mount effects flush", async () => {
    await renderProbe("20", "30");
    expect(current().draft).toBe("30");
  });

  it("follows a new saved value while the draft matches the old one", async () => {
    await renderProbe("20");
    flushSync(() => root?.render(tree("25")));
    await settle();
    expect(current().draft).toBe("25");
  });

  it("keeps a diverged draft when the saved value changes", async () => {
    await renderProbe("20");
    flushSync(() => change("30"));
    flushSync(() => root?.render(tree("25")));
    await settle();
    expect(current().draft).toBe("30");
  });
});
