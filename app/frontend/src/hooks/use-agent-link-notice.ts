import { useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import type { PaletteAction } from "@/components/command-palette";
import { useToast } from "@/components/toast";
import { SessionContext, type OpenURLNotice } from "@/contexts/session-context";
import type { TopBarSlot } from "@/contexts/top-bar-slot-context";
import { urlSegmentToWindowId } from "@/lib/router-url";

export function useAgentLinkNotice(
  server?: string,
  window?: string | (() => string | undefined),
  slot?: TopBarSlot | (() => TopBarSlot),
): PaletteAction | null {
  const subscribe = useContext(SessionContext)?.subscribeOpenURL;
  const { addToast } = useToast();
  const navigate = useNavigate();
  const [lastLink, setLastLink] = useState<OpenURLNotice | null>(null);
  // A toast can outlive its current route. Read the current tab switcher at
  // click time so the same-server switch aligns tmux before the SSE writeback.
  const slotRef = useRef(slot);
  slotRef.current = slot;
  const windowRef = useRef(window);
  windowRef.current = window;
  const show = useCallback((link: OpenURLNotice) => {
    const raw = slotRef.current;
    const current = typeof raw === "function" ? raw() : raw;
    if (current?.server === link.server) {
      current.onNavigate(link.windowId);
      return;
    }
    void navigate({
      to: "/$server/$window",
      params: { server: link.server, window: link.windowId },
      search: {},
    });
  }, [navigate]);

  useEffect(() => subscribe?.((link) => {
    setLastLink(link);
    const rawWindow = windowRef.current;
    const currentWindow = typeof rawWindow === "function" ? rawWindow() : rawWindow;
    const sameTab = link.server === server && currentWindow !== undefined &&
      link.windowId === urlSegmentToWindowId(currentWindow);
    if (sameTab && !link.fullUrl) return;
    const message = link.fullUrl
      ? `Web strip is full in ${link.tabName}. Agent link: ${link.fullUrl}`
      : `Agent opened ${link.host} in ${link.tabName}`;
    addToast(message, "info", { label: "Show", onSelect: () => show(link) });
  }), [addToast, server, show, subscribe]);

  return useMemo(() => lastLink && ({
    id: "show-last-agent-link",
    label: "Link: Show last agent link",
    onSelect: () => show(lastLink),
  }), [lastLink, show]);
}
