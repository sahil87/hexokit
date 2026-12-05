import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { markAnnouncement } from "@/api/client";
import { AnnouncementDialog, announcementThemeHash } from "@/components/announcement-dialog";
import { useToast } from "@/components/toast";
import { useAnnouncementSlot } from "@/contexts/session-context";
import {
  announcementHistory, announcementKey, firstUnreadNotice, pickAnnouncement, type AnnouncementItem,
} from "@/lib/announcements";
import { fetchWhatsNew, loadAmbientWhatsNew, type WhatsNewPost } from "@/lib/whats-new";

type Reader = {
  selected: string | null;
  posts: WhatsNewPost[];
  status: "loading" | "ready" | "error";
  themeHash: string;
  noticeToDismiss?: string;
};

type AnnouncementActions = {
  preview: AnnouncementItem | null;
  unreadCount: number;
  openHelp: () => void;
  readPreview: () => void;
  dismissPreview: () => void;
  older?: () => void;
  newer?: () => void;
};

const NO_POSTS: WhatsNewPost[] = [];

const AnnouncementsContext = createContext<AnnouncementActions>({
  preview: null, unreadCount: 0, openHelp: () => {}, readPreview: () => {}, dismissPreview: () => {},
});

export function useAnnouncements() {
  return useContext(AnnouncementsContext);
}

export function AnnouncementsProvider({ children }: { children: ReactNode }) {
  const slot = useAnnouncementSlot();
  const { addToast } = useToast();
  const [ambient, setAmbient] = useState<{ minor: string; posts: WhatsNewPost[] } | null>(null);
  const [reader, setReader] = useState<Reader | null>(null);
  const requestEpoch = useRef(0);
  const sawInitialSlot = useRef(false);
  const shownOnThisOpen = useRef<string | null>(null);
  const enabledMinor = slot?.whats_new ? slot.minor : "";
  const ambientPosts = ambient?.minor === enabledMinor ? ambient.posts : NO_POSTS;
  const candidate = useMemo(() => pickAnnouncement(slot, ambientPosts), [slot, ambientPosts]);
  const preview = reader ? null : candidate;

  useEffect(() => {
    if (!enabledMinor) return;
    let active = true;
    void loadAmbientWhatsNew(enabledMinor).then((posts) => {
      if (active) setAmbient({ minor: enabledMinor, posts: posts ?? [] });
    });
    return () => { active = false; };
  }, [enabledMinor]);

  const mark = useCallback((id: string, action: "shown" | "dismiss" | "read") => {
    void markAnnouncement(id, action).catch((err: unknown) => {
      addToast(err instanceof Error ? err.message : "Could not save announcement", "error");
    });
  }, [addToast]);

  useLayoutEffect(() => {
    if (!slot || sawInitialSlot.current) return;
    sawInitialSlot.current = true;
    const notice = firstUnreadNotice(slot);
    if (!notice) return;
    const themeHash = announcementThemeHash();
    setReader((current) => current ?? {
      selected: announcementKey({ type: "notice", notice }),
      posts: [], status: "ready", themeHash, noticeToDismiss: notice.id,
    });
  }, [slot]);

  const noticeToDismiss = reader?.noticeToDismiss;
  const dismissedElsewhere = Boolean(noticeToDismiss && slot?.entries.some(
    (notice) => notice.id === noticeToDismiss && notice.dismissed,
  ));
  useEffect(() => {
    if (!noticeToDismiss || dismissedElsewhere || shownOnThisOpen.current === noticeToDismiss) return;
    shownOnThisOpen.current = noticeToDismiss;
    mark(noticeToDismiss, "shown");
  }, [noticeToDismiss, dismissedElsewhere, mark]);
  useEffect(() => {
    if (dismissedElsewhere) setReader(null);
  }, [dismissedElsewhere]);

  const history = useMemo(() => {
    if (!reader || reader.status === "loading") return [];
    // An automatic notice opens before the ambient feed resolves. Add the
    // resulting posts to its pager without moving the selected notice.
    const posts = reader.noticeToDismiss ? ambientPosts : reader.posts;
    return announcementHistory(slot, posts);
  }, [reader, slot, ambientPosts]);
  const selectedIndex = reader?.selected ? history.findIndex((item) => announcementKey(item) === reader.selected) : -1;
  const index = selectedIndex >= 0 ? selectedIndex : history.length - 1;

  const close = useCallback(() => {
    ++requestEpoch.current;
    setReader(null);
    shownOnThisOpen.current = null;
    if (noticeToDismiss) mark(noticeToDismiss, "dismiss");
  }, [mark, noticeToDismiss]);

  const openHelp = useCallback(() => {
    const epoch = ++requestEpoch.current;
    const themeHash = announcementThemeHash();
    setReader({ selected: null, posts: [], status: "loading", themeHash });
    void fetchWhatsNew().then((posts) => {
      if (epoch !== requestEpoch.current) return;
      setReader({ selected: null, posts: posts ?? [], status: posts === null ? "error" : "ready", themeHash });
    });
  }, []);

  const readPreview = useCallback(() => {
    if (!preview) return;
    ++requestEpoch.current;
    shownOnThisOpen.current = null;
    setReader({
      selected: announcementKey(preview),
      posts: ambientPosts,
      status: "ready",
      themeHash: announcementThemeHash(),
      noticeToDismiss: preview.type === "notice" ? preview.notice.id : undefined,
    });
    if (preview.type === "post") mark(preview.post.id, "read");
  }, [ambientPosts, mark, preview]);

  const dismissPreview = useCallback(() => {
    if (preview?.type === "post") mark(preview.post.id, "read");
    if (preview?.type === "notice") mark(preview.notice.id, "dismiss");
  }, [mark, preview]);

  const page = useCallback((direction: number) => {
    const item = history[index + direction];
    if (item) setReader((current) => current && { ...current, selected: announcementKey(item) });
  }, [history, index]);
  const older = useCallback(() => page(-1), [page]);
  const newer = useCallback(() => page(1), [page]);
  const unreadCount = slot?.entries.filter((notice) => !notice.dismissed).length || (candidate?.type === "post" ? 1 : 0);
  const actions = useMemo(() => ({
    preview, unreadCount, openHelp, readPreview, dismissPreview,
    older: index > 0 ? older : undefined,
    newer: index >= 0 && index < history.length - 1 ? newer : undefined,
  }), [preview, unreadCount, openHelp, readPreview, dismissPreview, index, history.length, older, newer]);

  return (
    <AnnouncementsContext.Provider value={actions}>
      {children}
      {reader && !dismissedElsewhere && (
        <AnnouncementDialog
          item={history[index]}
          position={index + 1}
          count={history.length}
          status={reader.status}
          themeHash={reader.themeHash}
          onClose={close}
          onOlder={older}
          onNewer={newer}
        />
      )}
    </AnnouncementsContext.Provider>
  );
}
