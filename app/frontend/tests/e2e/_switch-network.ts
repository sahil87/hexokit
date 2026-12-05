import { expect, type Page, type WebSocketRoute } from "@playwright/test";
import { READY_TIMEOUT, resolveWindow } from "./_ready";
import { TMUX_SERVER, createSession, killSession } from "./_tmux";

type Frame = string | Buffer;

export async function interceptSwitchNetwork(page: Page) {
  let current: { client: WebSocketRoute; frames: Frame[]; mode: "flow" | "hold" | "drop" } | undefined;
  let opened = 0;
  let probes = 0;
  let probeReplies = 0;

  await page.routeWebSocket(/\/ws\/terminals(?:\?|$)/, (client) => {
    const server = client.connectToServer();
    const connection: NonNullable<typeof current> = { client, frames: [], mode: "flow" };
    current = connection;
    opened++;
    client.onMessage((frame) => {
      if (frame === '{"op":"ping"}') probes++;
      server.send(frame);
    });
    server.onMessage((frame) => {
      if (connection.mode === "flow") client.send(frame);
      if (connection.mode === "hold") {
        // A slow redraw can coexist with an answer to the socket probe.
        if (frame === '{"op":"pong"}') {
          probeReplies++;
          client.send(frame);
        } else {
          connection.frames.push(frame);
        }
      }
    });
  });

  function activeSocket() {
    if (!current) throw new Error("The terminals socket has not opened");
    return current;
  }

  return {
    hold() {
      activeSocket().mode = "hold";
    },
    release() {
      const socket = activeSocket();
      socket.mode = "flow";
      for (const frame of socket.frames.splice(0)) socket.client.send(frame);
    },
    blackHole() {
      // The next connection can receive frames normally after the client
      // detects this silent socket and reconnects.
      activeSocket().mode = "drop";
    },
    connections: () => opened,
    pings: () => probes,
    pongs: () => probeReplies,
  };
}

export function switchFixture(prefix: string) {
  const tabs = [
    { group: `${prefix}-one`, name: "build-log", marker: "BUILD LOG" },
    { group: `${prefix}-two`, name: "test-run", marker: "TEST RUN" },
  ];

  return {
    seed() {
      for (const tab of tabs) {
        createSession(tab.group, {
          windows: [{ name: tab.name, command: `printf '\\n  === ${tab.marker} ===\\n\\n'; sleep 600` }],
        });
      }
    },
    clean() {
      for (const tab of tabs) killSession(tab.group);
    },
    async open(page: Page) {
      const resolved = await Promise.all(tabs.map(async (tab) => ({
        ...tab,
        id: (await resolveWindow(page, TMUX_SERVER, tab.group, tab.name)).windowId,
      })));
      const [origin, target] = resolved;
      await page.goto(`/${TMUX_SERVER}/${origin.id.slice(1)}`);
      await expectTabPainted(page, origin);
      return { origin, target };
    },
  };
}

type SwitchTab = { id: string; group: string; name: string; marker: string };

export async function clickSwitchTab(page: Page, tab: SwitchTab, mobile = false) {
  if (mobile) await page.getByRole("button", { name: "Toggle navigation" }).click();
  const nav = page.getByRole("navigation", { name: "Groups" });
  const expand = nav.getByRole("button", { name: `Expand ${tab.group}`, exact: true });
  const row = nav.locator(`[data-window-id="${tab.id}"]`).getByRole("button").first();
  await expect(row.or(expand)).toBeVisible({ timeout: READY_TIMEOUT });
  if (await expand.isVisible()) await expand.click();
  await row.click();
  await expectTabRoute(page, tab);
}

export function expectTabRoute(page: Page, tab: SwitchTab) {
  return expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER}/${tab.id.slice(1)}(?:$|[/?#])`));
}

export function switchMask(page: Page) {
  return page.locator(".rk-window-switch-mask");
}

export function waitingMessage(page: Page, tab: SwitchTab) {
  return switchMask(page).getByText(`${tab.name} — waiting on network`);
}

export async function expectTabPainted(page: Page, tab: SwitchTab, marker = tab.marker) {
  await expect.poll(
    () => page.evaluate(({ id, marker }) => {
      const terminal = window.__rkTerminals?.[id];
      if (!terminal) return false;
      const buffer = terminal.buffer.active;
      for (let i = buffer.viewportY; i < buffer.viewportY + terminal.rows; i++) {
        if (buffer.getLine(i)?.translateToString(true).includes(marker)) return true;
      }
      return false;
    }, { id: tab.id, marker }),
    { timeout: READY_TIMEOUT },
  ).toBe(true);
}
