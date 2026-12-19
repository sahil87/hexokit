import { describe, it, expect, afterEach } from "vitest";
import { render, screen, cleanup, act } from "@testing-library/react";
import { useEffect, useRef } from "react";
import {
  FocusedTerminalProvider,
  useFocusedTerminal,
  useFocusedTerminalDispatch,
} from "./focused-terminal-context";

function FocusedView() {
  const { focused } = useFocusedTerminal();
  return (
    <span data-testid="focused">
      {focused ? `${focused.server}/${focused.session}/${focused.windowId}` : "null"}
    </span>
  );
}

function Producer({
  server,
  session,
  windowId,
}: {
  server: string;
  session: string;
  windowId: string;
}) {
  const wsRef = useRef<WebSocket | null>(null);
  const containerRef = useRef<HTMLElement | null>(null);
  const { setFocused } = useFocusedTerminal();
  useEffect(() => {
    setFocused({ wsRef, containerRef, server, session, windowId });
    return () => setFocused(null);
  }, [setFocused, server, session, windowId]);
  return null;
}

describe("FocusedTerminalContext", () => {
  afterEach(cleanup);

  it("defaults to null", () => {
    render(
      <FocusedTerminalProvider>
        <FocusedView />
      </FocusedTerminalProvider>,
    );
    expect(screen.getByTestId("focused").textContent).toBe("null");
  });

  it("setFocused updates the consumed value", () => {
    render(
      <FocusedTerminalProvider>
        <Producer server="rk" session="dev" windowId="0" />
        <FocusedView />
      </FocusedTerminalProvider>,
    );
    expect(screen.getByTestId("focused").textContent).toBe("rk/dev/0");
  });

  it("useFocusedTerminal throws outside the provider", () => {
    // Render without provider — the hook should throw on read.
    const Bad = () => {
      useFocusedTerminal();
      return null;
    };
    expect(() => render(<Bad />)).toThrow(/FocusedTerminalProvider/);
  });

  it("unmount of producer clears the focused state via setFocused(null)", () => {
    const { rerender } = render(
      <FocusedTerminalProvider>
        <Producer server="rk" session="dev" windowId="0" />
        <FocusedView />
      </FocusedTerminalProvider>,
    );
    expect(screen.getByTestId("focused").textContent).toBe("rk/dev/0");
    act(() => {
      rerender(
        <FocusedTerminalProvider>
          <FocusedView />
        </FocusedTerminalProvider>,
      );
    });
    expect(screen.getByTestId("focused").textContent).toBe("null");
  });

  it("useFocusedTerminalDispatch exposes stable setFocused/getFocused without subscribing callers to state changes", () => {
    let readerRenders = 0;
    const latestGet: { current: (() => ReturnType<typeof useFocusedTerminal>["focused"]) | null } = {
      current: null,
    };

    function ImperativeReader() {
      readerRenders += 1;
      const { getFocused } = useFocusedTerminalDispatch();
      latestGet.current = getFocused;
      return null;
    }

    function DispatchProducer({ windowId }: { windowId: string }) {
      const wsRef = useRef<WebSocket | null>(null);
      const containerRef = useRef<HTMLElement | null>(null);
      const { setFocused } = useFocusedTerminalDispatch();
      useEffect(() => {
        setFocused({ wsRef, containerRef, server: "rk", session: "dev", windowId });
      }, [setFocused, windowId]);
      return null;
    }

    const { rerender } = render(
      <FocusedTerminalProvider>
        <DispatchProducer windowId="@1" />
        <ImperativeReader />
        <FocusedView />
      </FocusedTerminalProvider>,
    );

    expect(readerRenders).toBe(1);
    expect(latestGet.current?.()?.windowId).toBe("@1");
    expect(screen.getByTestId("focused").textContent).toBe("rk/dev/@1");

    act(() => {
      rerender(
        <FocusedTerminalProvider>
          <DispatchProducer windowId="@2" />
          <ImperativeReader />
          <FocusedView />
        </FocusedTerminalProvider>,
      );
    });

    // Provider re-rendered its children only via our explicit rerender call,
    // never from a second cascading context render after setFocused("@2").
    expect(readerRenders).toBe(2);
    expect(latestGet.current?.()?.windowId).toBe("@2");
    expect(screen.getByTestId("focused").textContent).toBe("rk/dev/@2");
  });
});
