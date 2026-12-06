import { afterEach, describe, expect, it } from "vitest";
import { createElement, useRef } from "react";
import { cleanup, render } from "@testing-library/react";
import {
  COMPOSE_STRIP_CLEARANCE_PROPERTY,
  composeStripClearance,
  useComposeStripClearance,
} from "./compose-strip-clearance";

function rect(el: Element, top: number, bottom: number) {
  el.getBoundingClientRect = () => ({
    top, bottom, height: bottom - top, left: 0, right: 800, width: 800, x: 0, y: top, toJSON: () => ({}),
  });
}

function stageWith({ statusBar }: { statusBar: boolean }) {
  const stage = document.createElement("div");
  stage.className = "rk-app-stage";
  rect(stage, 40, 800);
  if (statusBar) {
    const bar = document.createElement("div");
    bar.className = "rk-status-bar";
    rect(bar, 776, 800);
    stage.append(bar);
  }
  return stage;
}

afterEach(() => {
  cleanup();
  document.documentElement.style.removeProperty(COMPOSE_STRIP_CLEARANCE_PROPERTY);
});

describe("composeStripClearance", () => {
  it("measures from the strip's top to the stage bottom when the strip sits on the status bar", () => {
    const stage = stageWith({ statusBar: true });
    const strip = document.createElement("div");
    rect(strip, 720, 776);
    expect(composeStripClearance(stage, strip)).toBe(80);
  });

  it("measures a strip flush with the stage bottom when there is no status bar", () => {
    const stage = stageWith({ statusBar: false });
    const strip = document.createElement("div");
    rect(strip, 744, 800);
    expect(composeStripClearance(stage, strip)).toBe(56);
  });

  it("allows tile chrome between an in-tile dock and the status bar", () => {
    const stage = stageWith({ statusBar: true });
    const strip = document.createElement("div");
    rect(strip, 726, 769);
    expect(composeStripClearance(stage, strip)).toBe(74);
  });

  it("ignores a strip docked in a tile that ends mid-stage", () => {
    const stage = stageWith({ statusBar: true });
    const strip = document.createElement("div");
    rect(strip, 380, 420);
    expect(composeStripClearance(stage, strip)).toBe(0);
  });
});

describe("useComposeStripClearance", () => {
  function Strip() {
    const ref = useRef<HTMLDivElement>(null);
    useComposeStripClearance(ref);
    return createElement("div", {
      ref: (el: HTMLDivElement | null) => {
        if (el) rect(el, 720, 776);
        ref.current = el;
      },
    });
  }

  it("publishes the clearance while mounted in the stage and clears it on unmount", () => {
    const stage = stageWith({ statusBar: true });
    document.body.append(stage);
    const view = render(createElement(Strip), { container: stage.appendChild(document.createElement("div")) });
    // The wrapper div is the strip's parent; it carries no layout of its own here.
    expect(document.documentElement.style.getPropertyValue(COMPOSE_STRIP_CLEARANCE_PROPERTY)).toBe("80px");
    view.unmount();
    expect(document.documentElement.style.getPropertyValue(COMPOSE_STRIP_CLEARANCE_PROPERTY)).toBe("");
    stage.remove();
  });

  it("publishes nothing outside the app stage", () => {
    render(createElement(Strip));
    expect(document.documentElement.style.getPropertyValue(COMPOSE_STRIP_CLEARANCE_PROPERTY)).toBe("");
  });
});
