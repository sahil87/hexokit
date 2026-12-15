/**
 * Pure builder for the command-palette Hosts settings and canonical URL actions
 * (Constitution V). `Settings: Hosts` is always listed; `Remote: Copy canonical URL`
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
      id: "settings-hosts",
      label: "Settings: Hosts",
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
