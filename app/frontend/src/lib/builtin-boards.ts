import { statusDotState } from "@/components/pr-status-model";
import type { BoardEntry } from "@/api/boards";
import type { ProjectSession } from "@/types";

export const BUILTIN_BOARDS = [
  {
    name: "conductors",
    label: "Conductors",
    role: "conductor",
    defaultAutofit: true,
    command: "xk conductor",
    emptyBeforeCommand: "No Conductor is running. Run ",
    emptyAfterCommand: " in any tab to start it.",
  },
  {
    name: "operators",
    label: "Operators",
    role: "operator",
    defaultAutofit: false,
    command: "xk operator",
    emptyBeforeCommand: "No operator is running. Run ",
    emptyAfterCommand: " in any tab to start one for that workspace.",
  },
] as const;

export type BuiltinBoard = (typeof BUILTIN_BOARDS)[number];

export function builtinBoard(name: string): BuiltinBoard | undefined {
  const normalized = name.toLowerCase();
  return BUILTIN_BOARDS.find((board) => board.name === normalized);
}

export function defaultBoardAutofit(name: string): boolean {
  return builtinBoard(name)?.defaultAutofit ?? false;
}

export function boardLabel(name: string): string {
  return builtinBoard(name)?.label ?? name;
}

export function deriveRoleBoardStats(
  servers: readonly { name: string }[],
  sessionsByServer: ReadonlyMap<string, ProjectSession[]>,
  role: BuiltinBoard["role"],
): { memberCount: number; activeCount: number; waitingCount: number } {
  let memberCount = 0;
  let activeCount = 0;
  let waitingCount = 0;
  for (const server of servers) {
    const seen = new Set<string>();
    for (const session of sessionsByServer.get(server.name) ?? []) {
      for (const win of session.windows) {
        if (win.role !== role || !win.windowId || seen.has(win.windowId)) continue;
        seen.add(win.windowId);
        memberCount++;
        const { execution } = statusDotState(win);
        if (execution === "waiting") {
          waitingCount++;
        } else if (execution === "working") {
          activeCount++;
        }
      }
    }
  }
  return { memberCount, activeCount, waitingCount };
}

export function deriveRoleBoardEntries(
  servers: readonly { name: string }[],
  sessionsByServer: ReadonlyMap<string, ProjectSession[]>,
  role: BuiltinBoard["role"],
): BoardEntry[] {
  const entries: BoardEntry[] = [];
  for (const server of servers) {
    const seen = new Set<string>();
    for (const session of sessionsByServer.get(server.name) ?? []) {
      const windows = session.windows
        .filter((win) => win.role === role && win.windowId)
        .sort((a, b) => a.index - b.index);
      for (const win of windows) {
        if (seen.has(win.windowId)) continue;
        seen.add(win.windowId);
        entries.push({
          server: server.name,
          session: session.name,
          windowId: win.windowId,
          windowIndex: win.index,
          windowName: win.name,
          orderKey: String(entries.length).padStart(16, "0"),
          panes: win.panes,
        });
      }
    }
  }
  return entries;
}
