import { builtinBoard } from "./builtin-boards";

export type RoleBoardName = "conductors" | "operators";

export type RoleBoardReturnTarget =
  | { to: "/$server/$window"; params: { server: string; window: string } }
  | { to: "/$server"; params: { server: string } }
  | { to: "/board/$name"; params: { name: string } }
  | { to: "/" };

let lastNonRoleBoardRoute: RoleBoardReturnTarget | null = null;

/** Record the current route when it is not a built-in role board (`conductors`
 *  or `operators`), so toggling out of a role board returns to where the user
 *  came from even after hopping between Conductors and Operators. */
export function recordNonRoleBoardRoute(route: RoleBoardReturnTarget): void {
  if (route.to === "/board/$name" && builtinBoard(route.params.name) !== undefined) {
    return;
  }
  lastNonRoleBoardRoute = route;
}

export function getRoleBoardReturnTarget(): RoleBoardReturnTarget | null {
  return lastNonRoleBoardRoute;
}

export function resetRoleBoardReturnTarget(): void {
  lastNonRoleBoardRoute = null;
}

export function resolveRoleBoardExitTarget(
  fallbackWindow?: { server: string; windowId: string } | null,
): RoleBoardReturnTarget {
  if (lastNonRoleBoardRoute) return lastNonRoleBoardRoute;
  if (fallbackWindow) {
    return {
      to: "/$server/$window",
      params: { server: fallbackWindow.server, window: fallbackWindow.windowId },
    };
  }
  return { to: "/" };
}

export function parseActiveBoardPathname(pathname: string): string | null {
  if (!pathname.startsWith("/board/")) return null;
  const tail = pathname.slice("/board/".length);
  const slash = tail.indexOf("/");
  const raw = slash === -1 ? tail : tail.slice(0, slash);
  if (!raw) return null;
  try {
    return decodeURIComponent(raw);
  } catch {
    return raw;
  }
}

/** Compute the destination for a role-board toggle (`⌘D` / `⇧⌘D` or clicking a
 *  `FleetStrip` pill): enters `/board/<target>` when elsewhere, and exits back
 *  to the last non-role-board route (or fallback) when already on `<target>`. */
export function computeRoleBoardToggleTarget(
  target: RoleBoardName,
  activeBoardName: string | null,
  fallbackWindow?: { server: string; windowId: string } | null,
): RoleBoardReturnTarget {
  const locationBoard =
    typeof window !== "undefined" ? parseActiveBoardPathname(window.location.pathname) : null;
  const effectiveBoard = locationBoard ?? activeBoardName;
  const currentBuiltin = effectiveBoard !== null ? builtinBoard(effectiveBoard)?.name : undefined;
  if (currentBuiltin === target) {
    return resolveRoleBoardExitTarget(fallbackWindow);
  }
  return { to: "/board/$name", params: { name: target } };
}
