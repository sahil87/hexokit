/**
 * Pure derivation for Option 4A sidebar split cues (spec / study:
 * docs/wiki/tab-split-view-studies.html § 4).
 *
 * Reads the already-streamed per-window `layout` and `awayIn` fields (plus the
 * active tab's optimistic `currentLayout` when on a terminal route) to produce:
 *  - `hostCountByKey`: `${server}:${windowId}` → tile count for tabs hosting
 *    ≥ 1 foreign leaf (renders the compact `◫N` badge at rest).
 *  - `onScreenPartnerKeys`: `${currentServer}:${homeId}` set for foreign tabs
 *    currently visible inside the active tab's split (soft green wash +
 *    dashed left rail).
 *  - `awayHolderNameByKey`: `${server}:${windowId}` → holder tab's display
 *    name for tabs whose terminal is currently borrowed into another tab's
 *    split (renders the muted `◫` badge at rest and flyout split line).
 */

import {
  isForeignLeaf,
  leafNodes,
  parseLayoutTree,
  type LayoutNode,
} from "./layout-tree";
import { selectionKey } from "./selection";

export interface SplitWindowLike {
  windowId?: string;
  name: string;
  layout?: string;
  awayIn?: Record<string, string>;
}

export interface SplitSessionLike {
  windows: readonly SplitWindowLike[];
}

export interface SidebarSplitState {
  hostCountByKey: ReadonlyMap<string, number>;
  onScreenPartnerKeys: ReadonlySet<string>;
  awayHolderNameByKey: ReadonlyMap<string, string>;
}

export const EMPTY_SIDEBAR_SPLIT_STATE: SidebarSplitState = {
  hostCountByKey: new Map(),
  onScreenPartnerKeys: new Set(),
  awayHolderNameByKey: new Map(),
};

export function deriveSidebarSplitState(
  sessionsByServer: ReadonlyMap<string, readonly SplitSessionLike[]>,
  currentServer: string | null,
  currentWindowId: string | null,
  currentLayout: LayoutNode | null,
): SidebarSplitState {
  const hostCountByKey = new Map<string, number>();
  const onScreenPartnerKeys = new Set<string>();
  const awayHolderNameByKey = new Map<string, string>();

  // Pass 1: build per-server windowId -> name index for holder display labels.
  const nameByKey = new Map<string, string>();
  for (const [srv, sessions] of sessionsByServer) {
    for (const sess of sessions) {
      for (const win of sess.windows) {
        if (!win.windowId) continue;
        nameByKey.set(selectionKey(srv, win.windowId), win.name || win.windowId);
      }
    }
  }

  // Pass 2: collect host tile counts (for layouts containing >= 1 foreign leaf)
  // and SSE-derived away holders.
  for (const [srv, sessions] of sessionsByServer) {
    for (const sess of sessions) {
      for (const win of sess.windows) {
        if (!win.windowId) continue;
        const key = selectionKey(srv, win.windowId);
        const isCurrent =
          currentServer !== null &&
          currentWindowId !== null &&
          srv === currentServer &&
          win.windowId === currentWindowId;
        const tree = isCurrent && currentLayout !== null
          ? currentLayout
          : parseLayoutTree(win.layout);
        if (tree !== null) {
          const nodes = leafNodes(tree);
          if (nodes.some(isForeignLeaf)) {
            hostCountByKey.set(key, nodes.length);
          }
        }
        const holderId = win.awayIn?.tty;
        if (holderId) {
          const holderName = nameByKey.get(selectionKey(srv, holderId)) ?? holderId;
          awayHolderNameByKey.set(key, holderName);
        }
      }
    }
  }

  // Pass 3: collect on-screen split partners from the active tab's rendered
  // (possibly optimistic) layout and reflect optimistic borrows in away map.
  if (currentServer !== null && currentWindowId !== null && currentLayout !== null) {
    const hostKey = selectionKey(currentServer, currentWindowId);
    const hostName = nameByKey.get(hostKey) ?? currentWindowId;
    const nodes = leafNodes(currentLayout);
    if (nodes.some(isForeignLeaf)) {
      hostCountByKey.set(hostKey, nodes.length);
    }
    for (const node of nodes) {
      if (!isForeignLeaf(node)) continue;
      if (node.home === currentWindowId) continue;
      const partnerKey = selectionKey(currentServer, node.home);
      onScreenPartnerKeys.add(partnerKey);
      if (!awayHolderNameByKey.has(partnerKey)) {
        awayHolderNameByKey.set(partnerKey, hostName);
      }
    }
  }

  return { hostCountByKey, onScreenPartnerKeys, awayHolderNameByKey };
}
