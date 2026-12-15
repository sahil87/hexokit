import { lazy, Suspense, useCallback, useMemo, useRef } from "react";
import { DAEMON_SERVER, cloneHopRepo } from "@/api/client";
import type { NewSheetSubmit } from "@/components/new-sheet";
import { useOptionalToast } from "@/components/toast";
import { useNewSheet } from "@/contexts/new-sheet-context";
import { useSessionContext } from "@/contexts/session-context";
import { useCreateGroup } from "@/hooks/use-create-group";
import { useCreateTab } from "@/hooks/use-create-tab";
import { useCreateWorkspace } from "@/hooks/use-create-workspace";
import { useRouteWindowId } from "@/hooks/use-route-window-id";
import { readLastWindow } from "@/lib/last-window-per-server";
import { NEW_LEVELS, contextMeta, resolveContextTarget, windowBranch, type NewLevel, type NewSheetRequest } from "@/lib/new-sheet";
import { openWorkspacesByPath } from "@/lib/workspace-launcher";
import type { ProjectSession } from "@/types";

const NewSheet = lazy(() => import("@/components/new-sheet").then((m) => ({ default: m.NewSheet })));

type Target = {
  server: string;
  group: string;
  availableLevels: NewLevel[];
  contextFolder: string;
  contextBranch?: string;
  contextMeta: string;
};

/**
 * The ONE New-sheet mount (like `ServerDialogs`): reads the opener's request
 * from `new-sheet-context`, resolves the target workspace/group and the
 * context folder from the live session data, and runs the create action for
 * the chosen level. The target and the folder prefill are snapshotted per
 * request so SSE ticks never move them under the user; the target
 * workspace's sessions stay live, so name dedupe and folder rows see groups
 * created or renamed elsewhere while the sheet is open.
 */
export function NewSheetHost() {
  const { newSheetRequest, closeNewSheet } = useNewSheet();
  const ctx = useSessionContext();
  const toast = useOptionalToast();
  const routeWindowId = useRouteWindowId();
  const createWorkspace = useCreateWorkspace();

  const createTab = useCreateTab();
  const { createGroup } = useCreateGroup();

  const snapshotRef = useRef<{ request: NewSheetRequest; target: Target } | null>(null);
  if (!newSheetRequest) {
    snapshotRef.current = null;
  } else if (snapshotRef.current?.request !== newSheetRequest) {
    const server = newSheetRequest.server ?? ctx.currentServer ?? "";
    const sessions = server ? (ctx.sessionsByServer.get(server) ?? []) : [];
    const { group, window, source } = resolveContextTarget(sessions, {
      group: newSheetRequest.group,
      windowId: server === ctx.currentServer ? routeWindowId : undefined,
      lastWindowId: server ? readLastWindow(server) : null,
    });
    const isDaemon = server === DAEMON_SERVER;
    const availableLevels = NEW_LEVELS.filter((l) =>
      l === "tab" ? !isDaemon && !!(server && group) : l === "group" ? !isDaemon && !!server : true,
    );
    snapshotRef.current = {
      request: newSheetRequest,
      target: {
        server,
        group: group ?? "",
        availableLevels,
        contextFolder: window?.worktreePath ?? "",
        contextBranch: window ? windowBranch(window) : undefined,
        contextMeta: contextMeta(source),
      },
    };
  }

  const workspaceNames = useMemo(() => ctx.servers.map((s) => s.name), [ctx.servers]);

  const openWorkspacesByRepoPath = useMemo(() => {
    const record: Record<string, ProjectSession[] | undefined> = {};
    for (const [srv, list] of ctx.sessionsByServer.entries()) {
      record[srv] = list;
    }
    return openWorkspacesByPath(record, workspaceNames);
  }, [ctx.sessionsByServer, workspaceNames]);

  const target = snapshotRef.current?.target;
  const liveSessions = target?.server ? ctx.sessionsByServer.get(target.server) : undefined;
  const sessions = useMemo<ProjectSession[]>(() => liveSessions ?? [], [liveSessions]);
  const handleSubmit = useCallback(
    ({ level, folder, name, hopRepoToClone }: NewSheetSubmit) => {
      if (!target) return;
      if (target.server === DAEMON_SERVER && (level === "group" || level === "tab")) return;
      const runCreate = () => {
        if (level === "group" && name && !createGroup(target.server, name, folder)) return false;
        if (level === "tab") createTab(target.server, target.group, folder);
        else if (level === "workspace" && name) createWorkspace(name, folder);
        return true;
      };
      if (hopRepoToClone) {
        closeNewSheet();
        toast?.addToast(`Cloning ${hopRepoToClone} via hop…`);
        void cloneHopRepo(hopRepoToClone)
          .then(() => {
            runCreate();
          })
          .catch((err: unknown) => {
            toast?.addToast(
              err instanceof Error ? err.message : "Failed to clone repository",
              "error",
            );
          });
        return;
      }
      // A refused group create (another is still in flight) keeps the sheet
      // open so the submit isn't lost silently.
      if (level === "group" && name && !createGroup(target.server, name, folder)) return;
      closeNewSheet();
      if (level === "tab") createTab(target.server, target.group, folder);
      else if (level === "workspace" && name) createWorkspace(name, folder);
    },
    [target, closeNewSheet, createTab, createGroup, createWorkspace, toast],
  );

  if (!newSheetRequest || !target) return null;
  return (
    <Suspense fallback={null}>
      <NewSheet
        initialLevel={newSheetRequest.level}
        availableLevels={target.availableLevels}
        server={target.server}
        group={target.group}
        sessions={sessions}
        workspaceNames={workspaceNames}
        openWorkspacesByRepoPath={openWorkspacesByRepoPath}
        contextFolder={target.contextFolder}
        contextBranch={target.contextBranch}
        contextMeta={target.contextMeta}
        onSubmit={handleSubmit}
        onClose={closeNewSheet}
      />
    </Suspense>
  );
}
