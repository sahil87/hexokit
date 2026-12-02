import palette from "@configs/host-colors.json";
import { contrastRatio, hexToOklab, parseColorValue, relativeLuminance } from "@/themes";
import type { ShellServer } from "@/lib/shell";
import { isSelfHost, squareDigit } from "@/lib/shell-strip";

export const HOST_COLOR_HUES = [
  "red",
  "orange",
  "amber",
  "lime",
  "green",
  "teal",
  "cyan",
  "blue",
  "violet",
  "purple",
  "magenta",
  "rose",
  "slate",
] as const;

export type HostHue = (typeof HOST_COLOR_HUES)[number];
export type HostColorStep = 1 | 2 | 3 | 4;

export const HOST_COLOR_STEPS = [
  { step: 1, name: "light" },
  { step: 2, name: "mid-light" },
  { step: 3, name: "mid-dark" },
  { step: 4, name: "dark" },
] as const satisfies readonly { step: HostColorStep; name: string }[];

export interface HostColorCell {
  hue: HostHue;
  step: HostColorStep;
  stepName: string;
  value: string;
  hex: string;
}

export const HOST_COLOR_CELLS: readonly HostColorCell[] = HOST_COLOR_HUES.flatMap((hue) => {
  const definition = palette.hues.find((entry) => entry.name === hue);
  if (!definition) throw new Error(`Missing host color hue: ${hue}`);
  return HOST_COLOR_STEPS.map(({ step, name }, index) => ({
    hue,
    step,
    stepName: name,
    value: `${hue}-${step}`,
    hex: definition.cells[index],
  }));
});

export const HOST_CELL_BY_VALUE: ReadonlyMap<string, HostColorCell> = new Map(
  HOST_COLOR_CELLS.map((cell) => [cell.value, cell]),
);

export function hostColorCell(value: string | null | undefined): HostColorCell | null {
  return value == null ? null : (HOST_CELL_BY_VALUE.get(value) ?? null);
}

function isHostHue(name: string): name is HostHue {
  return HOST_COLOR_HUES.some((hue) => hue === name);
}

export function resolveHostColor(value: string | null | undefined): HostColorCell | null {
  if (value == null) return null;
  const trimmed = value.trim();
  const direct = hostColorCell(trimmed);
  if (direct) return direct;
  if (isHostHue(trimmed)) return hostColorCell(`${trimmed}-3`);
  const parsed = parseColorValue(trimmed);
  if (!parsed) return null;
  const hue = parsed.family.name === "olive" ? "lime" : parsed.family.name;
  if (!isHostHue(hue)) return null;
  const step = parsed.shade === "light" ? 2 : parsed.shade === "dark" ? 4 : 3;
  return hostColorCell(`${hue}-${step}`);
}

export function hostCellValue(cell: HostColorCell): string {
  return cell.value;
}

export function randomHostColorValue(random: () => number = Math.random): string {
  return HOST_COLOR_CELLS[Math.floor(random() * HOST_COLOR_CELLS.length)].value;
}

export const HOST_SQUARE_MIN_CONTRAST = 2;

const HOST_HEX = /^#(?:[0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$/;

/**
 * Canonical `#rrggbb` for a host color, or null when the value is not a hex
 * the shell bridge accepts (`#RGB` / `#RRGGBB` / `#RRGGBBAA`). Short form is
 * expanded and alpha is dropped, so every color comparison below reads exactly
 * three two-digit channels.
 */
export function normalizeHostHex(hex: string | null | undefined): string | null {
  if (hex == null) return null;
  const value = hex.trim().toLowerCase();
  if (!HOST_HEX.test(value)) return null;
  if (value.length === 4) return `#${value[1]}${value[1]}${value[2]}${value[2]}${value[3]}${value[3]}`;
  return value.slice(0, 7);
}

export function hostColorOutline(hex: string, chrome: string): string | null {
  const fill = normalizeHostHex(hex);
  const bg = normalizeHostHex(chrome);
  if (fill === null || bg === null) return null;
  if (contrastRatio(fill, bg) >= HOST_SQUARE_MIN_CONTRAST) return null;
  return relativeLuminance(bg) < 0.2
    ? "inset 0 0 0 1px rgba(255,255,255,.45)"
    : "inset 0 0 0 1px rgba(0,0,0,.35)";
}

export function hostColorInk(hex: string): "#000000" | "#ffffff" {
  const fill = normalizeHostHex(hex);
  if (fill === null) return "#ffffff";
  return contrastRatio(fill, "#ffffff") >= contrastRatio(fill, "#000000") ? "#ffffff" : "#000000";
}

const HOST_CELL_BY_HEX: ReadonlyMap<string, HostColorCell> = new Map(
  HOST_COLOR_CELLS.map((cell) => [cell.hex, cell]),
);

/** The fixed cell a cached host hex belongs to; null for a malformed value. */
export function classifyHostCellHex(hex: string): HostColorCell | null {
  const normalized = normalizeHostHex(hex);
  if (normalized === null) return null;
  const exact = HOST_CELL_BY_HEX.get(normalized);
  if (exact) return exact;
  const target = hexToOklab(normalized);
  let nearest = HOST_COLOR_CELLS[0];
  let nearestDistance = Infinity;
  for (const cell of HOST_COLOR_CELLS) {
    const candidate = hexToOklab(cell.hex);
    const distance = Math.hypot(target.L - candidate.L, target.a - candidate.a, target.b - candidate.b);
    if (distance < nearestDistance) {
      nearest = cell;
      nearestDistance = distance;
    }
  }
  return nearest;
}

export interface HostCellUse {
  cell: HostColorCell;
  names: string[];
  digits: (string | null)[];
}

export function usedHostCells(
  others: readonly { name: string; accentColor?: string; digit?: string | null }[],
): Map<string, HostCellUse> {
  const used = new Map<string, HostCellUse>();
  for (const host of others) {
    if (host.accentColor === undefined) continue;
    const cell = classifyHostCellHex(host.accentColor);
    if (cell === null) continue;
    const entry = used.get(cell.value) ?? { cell, names: [], digits: [] };
    entry.names.push(host.name);
    entry.digits.push(host.digit ?? null);
    used.set(cell.value, entry);
  }
  return used;
}

export function usedShellHostCells(servers: readonly ShellServer[]): Map<string, HostCellUse> {
  return usedHostCells(servers.flatMap((server, index) => isSelfHost(server)
    ? []
    : [{ name: server.name, accentColor: server.accentColor, digit: String(squareDigit(index) ?? "") }]));
}

export function hostCellClashMessage(
  pick: HostColorCell | null,
  used: ReadonlyMap<string, HostCellUse>,
): string | null {
  if (pick === null) return null;
  const entry = used.get(pick.value);
  if (!entry) return null;
  return `Same color as ${entry.names.join(", ")}. Pick another so the squares stay distinct.`;
}
