/**
 * Pure builder for the command-palette Remote settings and canonical URL actions
 * (Constitution V). `Settings: Remote` is always listed; `Remote: Copy canonical URL`
 * is listed only when a non-empty canonical HTTPS URL is known.
 */
import type { PaletteAction } from "@/components/command-palette";

export type RemotePaletteInput = {
  canonicalUrl: string | null | undefined;
  onOpenSettings: () => void;
  onCopyCanonicalUrl: (url: string) => void;
};

export function buildRemoteActions(input: RemotePaletteInput): PaletteAction[] {
  const actions: PaletteAction[] = [
    {
      id: "settings-remote",
      label: "Settings: Remote",
      onSelect: input.onOpenSettings,
    },
  ];
  const url = typeof input.canonicalUrl === "string" ? input.canonicalUrl.trim() : "";
  if (url !== "") {
    actions.push({
      id: "remote-copy-canonical-url",
      label: "Remote: Copy canonical URL",
      onSelect: () => input.onCopyCanonicalUrl(url),
    });
  }
  return actions;
}
