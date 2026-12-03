import type { PaletteAction } from "@/components/command-palette";
import type { FabAgentPreset } from "@/api/client";
import { isReadOnlyPreset } from "@/lib/agent-presets-editor";
import type { PresetsIntent } from "@/lib/agent-presets-intent";
import type { SettingsAddressInput } from "@/lib/settings-address";

type NamedAction = "duplicate" | "rename" | "delete";
type OpenPresetPlace = (address: SettingsAddressInput, intent?: PresetsIntent) => void;

const NAMED: { action: NamedAction; label: string; placeholder: string; changeableOnly: boolean }[] = [
  { action: "duplicate", label: "Settings: Duplicate agent preset…", placeholder: "Choose the preset to duplicate", changeableOnly: false },
  { action: "rename", label: "Settings: Rename agent preset…", placeholder: "Choose the preset to rename", changeableOnly: true },
  { action: "delete", label: "Settings: Delete agent preset…", placeholder: "Choose the preset to delete", changeableOnly: true },
];

function presetChoices(
  load: () => Promise<FabAgentPreset[] | undefined>,
  changeableOnly: boolean,
  onPick: (preset: FabAgentPreset) => void,
) {
  return async () =>
    ((await load()) ?? [])
      .filter((preset) => !changeableOnly || !isReadOnlyPreset(preset))
      .map((preset) => ({
        id: `settings-preset-place-${preset.name}`,
        label: preset.name,
        description: preset.description,
        onSelect: () => onPick(preset),
      }));
}

export function buildPresetSettingsActions({
  open,
  load,
  available,
}: {
  open: OpenPresetPlace;
  load: () => Promise<FabAgentPreset[] | undefined>;
  available: boolean;
}): PaletteAction[] {
  if (!available) return [];
  return [
    {
      id: "settings-agent-presets",
      label: "Settings: Agent presets",
      onSelect: () => open({ tab: "agents", section: "presets" }),
    },
    {
      id: "settings-new-agent-preset",
      label: "Settings: New agent preset…",
      onSelect: () => open({ tab: "agents", section: "presets", item: "new" }),
    },
    {
      id: "settings-edit-agent-preset",
      label: "Settings: Edit agent preset…",
      subList: {
        placeholder: "Choose the preset to edit",
        rows: presetChoices(load, false, (preset) =>
          open({ tab: "agents", section: "presets", item: preset.name }),
        ),
      },
      onSelect: () => {},
    },
    ...NAMED.map(({ action, label, placeholder, changeableOnly }): PaletteAction => ({
      id: `settings-${action}-agent-preset`,
      label,
      subList: {
        placeholder,
        rows: presetChoices(load, changeableOnly, (preset) =>
          open(
            { tab: "agents", section: "presets", item: preset.name },
            { action, name: preset.name },
          ),
        ),
      },
      onSelect: () => {},
    })),
  ];
}
