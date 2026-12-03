export type GuestLoading = "idle" | "unclassified" | "document";

type GuestLoadingEvent =
  | { kind: "start"; isLoadingMainFrame: boolean }
  | { kind: "navigate"; isSameDocument: boolean }
  | { kind: "stop" };

/** Electron opens one loading period at a time. In-page and subframe starts
 *  both report isLoadingMainFrame() === false before navigation details
 *  arrive, so wait for a cross-document start before relaying either edge. */
export function nextGuestLoading(state: GuestLoading, event: GuestLoadingEvent): GuestLoading {
  switch (event.kind) {
    case "start":
      if (state !== "idle") return state;
      return event.isLoadingMainFrame ? "document" : "unclassified";
    case "navigate":
      return state === "unclassified" && !event.isSameDocument ? "document" : state;
    case "stop":
      return "idle";
  }
}

/** Also used when replaying the current state to a newly adopted frame. */
export function guestLoadingForRelay(state: GuestLoading): boolean {
  return state === "document";
}
