import { useEffect, useState } from "react";
import { createServer, getAllServerColors, setServerColor } from "@/api/client";
import { publishWorkspaceColor, subscribeWorkspaceColor } from "@/lib/sidebar-events";

type WorkspaceColors = Record<string, string>;

function withWorkspaceColor(colors: WorkspaceColors, server: string, color: string | null): WorkspaceColors {
  if (color !== null) return { ...colors, [server]: color };
  const next = { ...colors };
  delete next[server];
  return next;
}

export function useWorkspaceColors(): WorkspaceColors {
  const [colors, setColors] = useState<WorkspaceColors>({});
  useEffect(() => {
    let active = true;
    // A save can land while the initial settings snapshot is in flight.
    const changed = new Map<string, string | null>();
    const unsubscribe = subscribeWorkspaceColor((server, color) => {
      changed.set(server, color);
      setColors((prev) => withWorkspaceColor(prev, server, color));
    });
    void getAllServerColors().then((stored) => {
      if (!active) return;
      for (const [server, color] of changed) stored = withWorkspaceColor(stored, server, color);
      setColors(stored);
    }).catch(() => {});
    return () => {
      active = false;
      unsubscribe();
    };
  }, []);
  return colors;
}

// Keep writes in selection order even when a route change remounts the sidebar.
const pendingSaves = new Map<string, Promise<void>>();

export function saveWorkspaceColor(server: string, color: string | null): Promise<void> {
  const previous = pendingSaves.get(server) ?? Promise.resolve();
  const save = previous.catch(() => {})
    .then(() => setServerColor(server, color))
    .then(() => publishWorkspaceColor(server, color))
    .finally(() => {
      if (pendingSaves.get(server) === save) pendingSaves.delete(server);
    });
  pendingSaves.set(server, save);
  return save;
}

/** Create a workspace and publish the default color the backend assigned to
 *  it, so mounted sidebars tint the new tile without refetching settings. */
export async function createWorkspace(name: string, cwd?: string): ReturnType<typeof createServer> {
  const result = await createServer(name, cwd);
  if (result.color) publishWorkspaceColor(name, result.color);
  return result;
}
