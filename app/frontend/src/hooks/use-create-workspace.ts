import { useCallback } from "react";
import { useNavigate } from "@tanstack/react-router";
import {
  cloneHopWorkspace,
  spawnRiff,
  startOperator,
  type CloneHopWorkspaceRequest,
} from "@/api/client";
import { useToast } from "@/components/toast";
import { useOptionalOptimisticContext } from "@/contexts/optimistic-context";
import { useSessionContext } from "@/contexts/session-context";
import { createWorkspace } from "@/hooks/use-workspace-colors";
import { publishWorkspaceColor } from "@/lib/sidebar-events";
import type { WorkspaceBootMode } from "@/lib/workspace-launcher";

/**
 * The unified create-workspace lifecycle shared by every opener (NewSheet,
 * ⌘N WorkspaceLauncherOverlay, HostOverviewPage, and palette Hop actions).
 *
 * - `"shell"` (default): awaits `createWorkspace(name, cwd)` (~30ms local tmux
 *   call), marks the server pending, refreshes the server list, and navigates
 *   directly to `/$server/$window` using the returned initial `windowId` (never
 *   flashing Workspace Overview or pushing `/$server` into Back history). A
 *   failed create rolls back the ghost and toasts without leaving the current
 *   route (never stranding on `ServerNotFound`).
 * - `"agent"` / `"operator"`: shows `ServerWaiting` at `/$server` while the
 *   slower spawn runs, then `replace: true` directly into the spawned tab
 *   (falling back to the initial workspace tab on spawn error).
 */
export function useCreateWorkspace(): (
  name: string,
  cwd: string | undefined,
  bootMode?: WorkspaceBootMode,
) => void {
  const { refreshServers, markServerPending } = useSessionContext();
  const optimistic = useOptionalOptimisticContext();
  const { addToast } = useToast();
  const navigate = useNavigate();

  return useCallback(
    (name: string, cwd: string | undefined, bootMode: WorkspaceBootMode = "shell") => {
      const ghostId = optimistic?.addGhostServer(name) ?? null;
      const clearGhost = () => {
        if (ghostId) optimistic?.removeGhost(ghostId);
      };

      if (bootMode === "shell") {
        void createWorkspace(name, cwd)
          .then((res) => {
            clearGhost();
            markServerPending(name);
            refreshServers();
            if (res.windowId) {
              void navigate({
                to: "/$server/$window",
                params: { server: name, window: res.windowId },
                search: {},
              });
            } else {
              void navigate({ to: "/$server", params: { server: name } });
            }
          })
          .catch((err: unknown) => {
            clearGhost();
            addToast(
              err instanceof Error && err.message
                ? err.message
                : "Failed to create workspace",
              "error",
            );
          });
        return;
      }

      markServerPending(name);
      void navigate({ to: "/$server", params: { server: name } });
      void createWorkspace(name, cwd)
        .then((res) => {
          clearGhost();
          const fallbackToInitialTab = () => {
            refreshServers();
            if (res.windowId) {
              void navigate({
                to: "/$server/$window",
                params: { server: name, window: res.windowId },
                search: {},
                replace: true,
              });
            }
          };

          if (bootMode === "agent") {
            if (!res.group) {
              fallbackToInitialTab();
              return;
            }
            return spawnRiff(name, res.group, { where: "checkout", kind: "agent" })
              .then((r) => {
                refreshServers();
                void navigate({
                  to: "/$server/$window",
                  params: { server: name, window: r.windowId },
                  search: {},
                  replace: true,
                });
              })
              .catch((err: unknown) => {
                addToast(
                  err instanceof Error && err.message
                    ? err.message
                    : "Created workspace, failed to start agent",
                );
                fallbackToInitialTab();
              });
          }

          return startOperator(name, cwd ? { dir: cwd } : undefined)
            .then((r) => {
              refreshServers();
              const targetWindow = r.windowId || res.windowId;
              if (targetWindow) {
                void navigate({
                  to: "/$server/$window",
                  params: { server: name, window: targetWindow },
                  search: {},
                  replace: true,
                });
              }
            })
            .catch((err: unknown) => {
              addToast(
                err instanceof Error && err.message
                  ? err.message
                  : "Created workspace, failed to start operator",
              );
              fallbackToInitialTab();
            });
        })
        .catch((err: unknown) => {
          clearGhost();
          markServerPending("");
          addToast(
            err instanceof Error && err.message
              ? err.message
              : "Failed to create workspace",
            "error",
          );
        });
    },
    [optimistic, markServerPending, refreshServers, navigate, addToast],
  );
}

/**
 * C1 terminal-first clone workspace launcher: immediately creates a tmux
 * workspace running `hop clone` visibly in the initial pane and navigates to
 * `/$server/$window` so the user sees live `git clone --progress` and can
 * answer SSH/passphrase prompts natively.
 */
export function useCloneHopWorkspace(): (req: CloneHopWorkspaceRequest) => void {
  const { refreshServers, markServerPending } = useSessionContext();
  const optimistic = useOptionalOptimisticContext();
  const { addToast } = useToast();
  const navigate = useNavigate();

  return useCallback(
    (req: CloneHopWorkspaceRequest) => {
      const ghostId = optimistic?.addGhostServer(req.server) ?? null;
      const clearGhost = () => {
        if (ghostId) optimistic?.removeGhost(ghostId);
      };

      void cloneHopWorkspace(req)
        .then((res) => {
          clearGhost();
          if (res.color) publishWorkspaceColor(req.server, res.color);
          markServerPending(req.server);
          refreshServers();
          if (res.windowId) {
            void navigate({
              to: "/$server/$window",
              params: { server: req.server, window: res.windowId },
              search: {},
            });
          } else {
            void navigate({ to: "/$server", params: { server: req.server } });
          }
        })
        .catch((err: unknown) => {
          clearGhost();
          addToast(
            err instanceof Error && err.message
              ? err.message
              : "Failed to start clone workspace",
            "error",
          );
        });
    },
    [optimistic, markServerPending, refreshServers, navigate, addToast],
  );
}
