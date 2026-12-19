import { useMatches } from "@tanstack/react-router";
import type { TopBarMode } from "@/components/top-bar";
import { useTopBarNotFound } from "@/contexts/top-bar-slot-context";
import { decodeRouteModeKey, extractRouteModeKey } from "@/lib/route-params";

/**
 * The route-derived inputs of the top bar: its `mode` plus the route params
 * the bar renders synchronously from the URL (before any page registers into
 * the slot). Param NAMES are unique across the route tree (`window` only on
 * the terminal route, `server` on the server layout, `name` on the board
 * route), so their presence fully determines the mode — the deepest-first
 * walk `SessionContext` uses for `currentServer`. The host (`/`) carries no
 * params and resolves to `host`.
 *
 * The not-found page signals its render via context and MUST win over the
 * param walk: TanStack Router's fuzzy not-found handling RETAINS the
 * partially-matched params (`/board/x/y` keeps `name=x`), which alone would
 * derive `board` over the not-found body. `boardName` is therefore withheld
 * while not-found renders.
 *
 * One derivation shared by `RootTopBar` and every other surface that must
 * agree with the bar (the New split button in the mobile drawer).
 */
export function useTopBarMode(): {
  mode: TopBarMode;
  serverParam: string | undefined;
  boardName: string | undefined;
} {
  // Select a primitive key so same-server tab switches keep the same key and
  // avoid extra RootTopBar re-renders on route transitions.
  const key = useMatches({ select: (matches) => extractRouteModeKey(matches) });
  const { serverParam, hasWindow, boardParam } = decodeRouteModeKey(key);
  const notFound = useTopBarNotFound();
  let mode: TopBarMode;
  if (notFound) mode = "host";
  else if (boardParam !== undefined) mode = "board";
  else if (hasWindow) mode = "terminal";
  else if (serverParam !== undefined) mode = "server";
  else mode = "host";
  return { mode, serverParam, boardName: notFound ? undefined : boardParam };
}
