import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { markAnnouncement } from "@/api/client";
import { AnnouncementDialog, announcementThemeHash } from "@/components/announcement-dialog";
import { useToast } from "@/components/toast";
import { useAnnouncementSlot } from "@/contexts/session-context";
import {
  announcementHistory, announcementKey, firstUnreadNotice, pickAnnouncement, type AnnouncementNotice,
} from "@/lib/announcements";
import { fetchWhatsNew, watchAmbientWhatsNew, type WhatsNewPost } from "@/lib/whats-new";

type Reader = {
  selected: string | null;
  posts: WhatsNewPost[];
  status: "loading" | "ready" | "error";
  themeHash: string;
};

type AnnouncementActions = {
  preview: WhatsNewPost | null;
  unreadCount: number;
  openHelp: () => void;
  readPreview: () => void;
  dismissPreview: () => void;
  older?: () => void;
  newer?: () => void;
  /** The newest undismissed compiled notice, rendered as the notice strip. */
  notice: AnnouncementNotice | null;
  noticeExpanded: boolean;
  toggleNoticeDetails: () => void;
  dismissNotice: () => void;
};

const NO_POSTS: WhatsNewPost[] = [];

const AnnouncementsContext = createContext<AnnouncementActions>({
  preview: null, unreadCount: 0, openHelp: () => {}, readPreview: () => {}, dismissPreview: () => {},
  notice: null, noticeExpanded: false, toggleNoticeDetails: () => {}, dismissNotice: () => {},
});

export function useAnnouncements() {
  return useContext(AnnouncementsContext);
}

export function AnnouncementsProvider({ children }: { children: ReactNode }) {
  const slot = useAnnouncementSlot();
  const { addToast } = useToast();
  const [ambient, setAmbient] = useState<{ minor: string; posts: WhatsNewPost[] } | null>(null);
  const [reader, setReader] = useState<Reader | null>(null);
  const [noticeExpanded, setNoticeExpanded] = useState(false);
  const requestEpoch = useRef(0);
  const enabledMinor = slot?.whats_new ? slot.minor : "";
  const ambientPosts = ambient?.minor === enabledMinor ? ambient.posts : NO_POSTS;
  const candidate = useMemo(() => pickAnnouncement(slot, ambientPosts), [slot, ambientPosts]);
  const preview = reader ? null : candidate;
  const notice = firstUnreadNotice(slot) ?? null;

  useEffect(() => {
    if (!enabledMinor) return;
    return watchAmbientWhatsNew(enabledMinor, (posts) => {
      setAmbient({ minor: enabledMinor, posts: posts ?? NO_POSTS });
    });
  }, [enabledMinor]);

  // A notice opens collapsed; the state resets when the displayed notice changes.
  const noticeID = notice?.id;
  useEffect(() => {
    setNoticeExpanded(false);
  }, [noticeID]);

  const mark = useCallback((id: string, action: "shown" | "dismiss" | "read") => {
    void markAnnouncement(id, action).catch((err: unknown) => {
      addToast(err instanceof Error ? err.message : "Could not save announcement", "error");
    });
  }, [addToast]);

  const toggleNoticeDetails = useCallback(() => setNoticeExpanded((current) => !current), []);
  const dismissNotice = useCallback(() => {
    if (notice) mark(notice.id, "dismiss");
  }, [mark, notice]);

  const history = useMemo(() => {
    if (!reader || reader.status === "loading") return [];
    return announcementHistory(slot, reader.posts);
  }, [reader, slot]);
  const selectedIndex = reader?.selected ? history.findIndex((item) => announcementKey(item) === reader.selected) : -1;
  const index = selectedIndex >= 0 ? selectedIndex : history.length - 1;

  const close = useCallback(() => {
    ++requestEpoch.current;
    setReader(null);
  }, []);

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
    setReader({
      selected: announcementKey(preview),
      posts: ambientPosts,
      status: "ready",
      themeHash: announcementThemeHash(),
    });
    mark(preview.id, "read");
  }, [ambientPosts, mark, preview]);

  const dismissPreview = useCallback(() => {
    if (preview) mark(preview.id, "read");
  }, [mark, preview]);

  const page = useCallback((direction: number) => {
    const item = history[index + direction];
    if (item) setReader((current) => current && { ...current, selected: announcementKey(item) });
  }, [history, index]);
  const older = useCallback(() => page(-1), [page]);
  const newer = useCallback(() => page(1), [page]);
  const unreadCount = candidate ? 1 : 0;
  const actions = useMemo(() => ({
    preview, unreadCount, openHelp, readPreview, dismissPreview,
    older: index > 0 ? older : undefined,
    newer: index >= 0 && index < history.length - 1 ? newer : undefined,
    notice, noticeExpanded, toggleNoticeDetails, dismissNotice,
  }), [
    preview, unreadCount, openHelp, readPreview, dismissPreview, index, history.length, older, newer,
    notice, noticeExpanded, toggleNoticeDetails, dismissNotice,
  ]);

  return (
    <AnnouncementsContext.Provider value={actions}>
      {children}
      {reader && (
        <AnnouncementDialog
          item={history[index]}
          position={index + 1}
          count={history.length}
          status={reader.status === "ready" && !slot ? "waiting-for-version" : reader.status}
          themeHash={reader.themeHash}
          onClose={close}
          onOlder={older}
          onNewer={newer}
        />
      )}
    </AnnouncementsContext.Provider>
  );
}
