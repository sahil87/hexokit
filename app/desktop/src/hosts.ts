/**
 * Host-list store: `<userData>/hosts.json` (schema version 1) aligned with
 * the shared `~/.config/hexokit/hosts.yaml` registry for direct remote hosts.
 * A "host" is an rk instance the shell can connect to — "server" is reserved
 * for tmux servers (the web UI's terminology).
 *
 * Deliberately electron-free — the data directory (and optional yamlPath) are
 * parameters (`main.ts` passes `app.getPath('userData')` and
 * `resolveHostsYamlPath()`), which keeps this module unit-testable under plain
 * `node --test`.
 */
import { randomUUID } from "node:crypto";
import { mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import {
  type HostsYamlEntry,
  type HostsYamlFile,
  loadHostsYaml,
  mutateHostsYaml,
  normalizeStrictOrigin,
  sanitizeYamlHostName,
  saveHostsYaml,
} from "./hosts-yaml";
import { isLoopbackOrigin } from "./recover";

export interface HostEntry {
  id: string;
  name: string;
  url: string;
  /** Last-visited SPA route remainder (`pathname + search`), when known. */
  lastPath?: string;
  /**
   * The host's instance accent color (`#…` hex as reported by the SPA's
   * `theme-color` meta via `did-change-theme-color`), persisted so the
   * host-switcher's edge bar survives cold start. Additive optional field
   * like `lastPath` — the schema stays version 1.
   */
  accentColor?: string;
  /**
   * Canonical externally-reachable origin reported by `/api/health` or
   * `event: tailscale` (e.g. `https://hk-macbook.tail1234.ts.net`). Additive
   * optional field — schema stays version 1.
   */
  canonicalUrl?: string;
  /**
   * True when the user supplied a manual local alias during add that differs
   * from the probed host identity (or when added offline with a manual name).
   * Prevents OS-hostname-derived auto-refresh from overwriting the alias
   * unless `instance_name` is explicitly set. Additive optional field —
   * schema stays version 1.
   */
  nameOverride?: boolean;
}

export interface HostList {
  version: 1;
  activeId: string | null;
  hosts: HostEntry[];
  /**
   * Tracks whether first-launch seeding from `hosts.json` into `hosts.yaml`
   * has run, separating upgrade seeding from subsequent external removals.
   * Additive optional field — schema stays version 1.
   */
  hostsYamlSeeded?: boolean;
}

export type NormalizeResult =
  | { ok: true; origin: string }
  | { ok: false; error: string };

export type AddResult =
  | { ok: true; list: HostList; host: HostEntry }
  | { ok: false; error: string };

export interface AddHostOptions {
  canonicalUrl?: string;
  accentColor?: string;
  nameOverride?: boolean;
  setActive?: boolean;
  yamlPath?: string;
}

export interface RefreshHostNameOptions {
  forceInstanceName?: boolean;
}

export interface SetHostNameOptions {
  clearNameOverride?: boolean;
}

export interface SyncHostsResult {
  list: HostList;
  changed: boolean;
  removedIds: string[];
  yamlError?: string;
}

export type MigrateUrlResult =
  | { ok: true; list: HostList; changed: boolean; host: HostEntry }
  | { ok: false; error: string };

export interface RefreshHostNameResult {
  list: HostList;
  name: string;
  changed: boolean;
}

const FILE_NAME = "hosts.json";

export function emptyList(): HostList {
  return { version: 1, activeId: null, hosts: [] };
}

/**
 * Normalize user input to a bare origin (`http://host:port`). Only http/https
 * are accepted — credentials, whitespace, control chars, and invalid ports
 * are rejected and never persisted.
 */
export function normalizeOrigin(input: string): NormalizeResult {
  return normalizeStrictOrigin(input);
}

function normOriginOrRaw(raw: string): string {
  const res = normalizeStrictOrigin(raw);
  return res.ok ? res.origin : raw;
}

/**
 * True iff this entry is a direct remote (non-loopback) host that belongs in
 * `~/.config/hexokit/hosts.yaml`.
 */
export function isDirectRemoteEntry(entry: HostEntry): boolean {
  return !isLoopbackOrigin(entry.url);
}

/**
 * True iff `origin` normalizes to a valid HTTP(S) origin whose hostname
 * strictly ends with `.ts.net` (never bare `ts.net`).
 */
export function isTsnetOrigin(origin: string): boolean {
  const norm = normalizeStrictOrigin(origin);
  if (!norm.ok) return false;
  try {
    const hostname = new URL(norm.origin).hostname.toLowerCase();
    return hostname.endsWith(".ts.net") && hostname.length > ".ts.net".length;
  } catch {
    return false;
  }
}

/**
 * True iff a host entry may automatically migrate its stored `url` to
 * `canonicalUrl` after a reachability probe: non-loopback, both origins
 * `*.ts.net`, and distinct normalized origins.
 */
export function canAutoSwitchHostUrl(entry: HostEntry, canonicalUrl?: string): boolean {
  const normCur = normalizeStrictOrigin(entry.url);
  if (!normCur.ok || isLoopbackOrigin(normCur.origin) || !isTsnetOrigin(normCur.origin)) {
    return false;
  }
  if (canonicalUrl === undefined || canonicalUrl.trim() === "") return false;
  const normCanon = normalizeStrictOrigin(canonicalUrl);
  if (!normCanon.ok || !isTsnetOrigin(normCanon.origin)) return false;
  return normCanon.origin !== normCur.origin;
}

/**
 * Merge `settings=<tab>` into a host's `lastPath` route remainder while
 * preserving the underlying pathname and any existing query parameters.
 */
export function mergeSettingsTabIntoRoute(lastPath: string | undefined, tab: string): string {
  const safeBase =
    lastPath && lastPath.startsWith("/") && !lastPath.startsWith("//") ? lastPath : "/";
  const url = new URL(safeBase, "http://hexokit.local");
  url.searchParams.set("settings", tab);
  return url.pathname + url.search;
}

/**
 * Parse one stored entry. The required fields (id/name/url) must be strings —
 * anything else rejects the entry (and, via parseHostList, the file). The
 * optional `lastPath`, `accentColor`, and `canonicalUrl` are tolerant:
 * absent → fine, string → kept, any other type → dropped.
 */
function parseHostEntry(value: unknown): HostEntry | null {
  if (typeof value !== "object" || value === null) return null;
  if (!("id" in value) || !("name" in value) || !("url" in value)) return null;
  if (
    typeof value.id !== "string" ||
    typeof value.name !== "string" ||
    typeof value.url !== "string"
  ) {
    return null;
  }
  const entry: HostEntry = { id: value.id, name: value.name, url: value.url };
  if ("lastPath" in value && typeof value.lastPath === "string") {
    entry.lastPath = value.lastPath;
  }
  if ("accentColor" in value && typeof value.accentColor === "string") {
    entry.accentColor = value.accentColor;
  }
  if (
    "canonicalUrl" in value &&
    typeof value.canonicalUrl === "string" &&
    value.canonicalUrl !== ""
  ) {
    entry.canonicalUrl = value.canonicalUrl;
  }
  if ("nameOverride" in value && value.nameOverride === true) {
    entry.nameOverride = true;
  }
  return entry;
}

function isLegacyRemoteEntry(value: unknown): value is { id?: unknown; remote: string } {
  return (
    typeof value === "object" &&
    value !== null &&
    "remote" in value &&
    typeof value.remote === "string" &&
    value.remote.trim() !== ""
  );
}

function parseHostList(value: unknown): HostList | null {
  if (typeof value !== "object" || value === null) return null;
  if (!("version" in value) || !("activeId" in value) || !("hosts" in value)) return null;
  if (value.version !== 1) return null;
  if (value.activeId !== null && typeof value.activeId !== "string") return null;
  if (!Array.isArray(value.hosts)) return null;
  const hosts: HostEntry[] = [];
  const droppedIds = new Set<string>();
  for (const raw of value.hosts) {
    if (isLegacyRemoteEntry(raw)) {
      if (typeof raw.id === "string") droppedIds.add(raw.id);
      continue;
    }
    const entry = parseHostEntry(raw);
    if (entry === null) return null;
    hosts.push(entry);
  }
  let activeId = value.activeId;
  if (activeId !== null && droppedIds.has(activeId)) {
    activeId = hosts.length > 0 ? hosts[0].id : null;
  }
  const list: HostList = { version: 1, activeId, hosts };
  if ("hostsYamlSeeded" in value && typeof value.hostsYamlSeeded === "boolean") {
    list.hostsYamlSeeded = value.hostsYamlSeeded;
  }
  return list;
}

/**
 * Load the list; a missing, unreadable, corrupt, or wrong-shape file is an
 * empty list. There is deliberately NO fallback read of the pre-rename
 * `servers.json` — no migration; that file is never read, never deleted.
 */
export function loadHosts(dir: string): HostList {
  let raw: string;
  try {
    raw = readFileSync(join(dir, FILE_NAME), "utf8");
  } catch {
    return emptyList();
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return emptyList();
  }
  return parseHostList(parsed) ?? emptyList();
}

/** Persist atomically: write a tmp file in the same directory, then rename over the target. */
export function saveHosts(dir: string, list: HostList): void {
  mkdirSync(dir, { recursive: true });
  const target = join(dir, FILE_NAME);
  const tmp = join(dir, `${FILE_NAME}.tmp-${process.pid}`);
  writeFileSync(tmp, JSON.stringify(list, null, 2) + "\n", "utf8");
  renameSync(tmp, target);
}

function withPreservedListFlags(list: HostList, activeId: string | null, hosts: HostEntry[]): HostList {
  return {
    version: 1,
    activeId,
    hosts,
    ...(list.hostsYamlSeeded !== undefined ? { hostsYamlSeeded: list.hostsYamlSeeded } : {}),
  };
}

function findMatchingYamlIndex(
  yamlHosts: readonly HostsYamlEntry[],
  entry: HostEntry,
  excludeIndices?: ReadonlySet<number>,
): number {
  const entryUrl = normOriginOrRaw(entry.url);
  const entryCanonical = entry.canonicalUrl ? normOriginOrRaw(entry.canonicalUrl) : null;

  // Primary join: normalized url.
  for (let i = 0; i < yamlHosts.length; i++) {
    if (excludeIndices?.has(i)) continue;
    if (normOriginOrRaw(yamlHosts[i].url) === entryUrl) return i;
  }
  // Secondary join: normalized canonical_url / canonicalUrl.
  for (let i = 0; i < yamlHosts.length; i++) {
    if (excludeIndices?.has(i)) continue;
    const yUrl = normOriginOrRaw(yamlHosts[i].url);
    const yCanon = yamlHosts[i].canonical_url ? normOriginOrRaw(yamlHosts[i].canonical_url!) : null;
    if (entryCanonical !== null && yUrl === entryCanonical) return i;
    if (yCanon !== null && yCanon === entryUrl) return i;
    if (entryCanonical !== null && yCanon !== null && yCanon === entryCanonical) return i;
  }
  return -1;
}

function localSelfCanonicalSet(hosts: readonly HostEntry[]): Set<string> {
  const set = new Set<string>();
  for (const h of hosts) {
    if (isLoopbackOrigin(h.url) && h.canonicalUrl) {
      const c = normalizeStrictOrigin(h.canonicalUrl);
      if (c.ok) set.add(c.origin);
    }
  }
  return set;
}

function isYamlSelfEntry(y: HostsYamlEntry, selfCanonicals: ReadonlySet<string>): boolean {
  if (selfCanonicals.size === 0) return false;
  if (selfCanonicals.has(normOriginOrRaw(y.url))) return true;
  if (y.canonical_url && selfCanonicals.has(normOriginOrRaw(y.canonical_url))) return true;
  return false;
}

function yamlEntriesMatchByPair(
  hostEntries: readonly HostEntry[],
  yamlHosts: readonly HostsYamlEntry[],
): Map<number, number> {
  // Map hostIndex -> yamlIndex, running primary URL joins before canonical_url fallback joins.
  const hostToYaml = new Map<number, number>();
  const usedYaml = new Set<number>();

  for (let hi = 0; hi < hostEntries.length; hi++) {
    const entry = hostEntries[hi];
    if (!isDirectRemoteEntry(entry)) continue;
    const entryUrl = normOriginOrRaw(entry.url);
    for (let yi = 0; yi < yamlHosts.length; yi++) {
      if (usedYaml.has(yi)) continue;
      if (normOriginOrRaw(yamlHosts[yi].url) === entryUrl) {
        hostToYaml.set(hi, yi);
        usedYaml.add(yi);
        break;
      }
    }
  }

  for (let hi = 0; hi < hostEntries.length; hi++) {
    if (hostToYaml.has(hi)) continue;
    const entry = hostEntries[hi];
    if (!isDirectRemoteEntry(entry)) continue;
    const yi = findMatchingYamlIndex(yamlHosts, entry, usedYaml);
    if (yi >= 0) {
      hostToYaml.set(hi, yi);
      usedYaml.add(yi);
    }
  }

  return hostToYaml;
}

/**
 * Reconcile `<userData>/hosts.json` against `~/.config/hexokit/hosts.yaml`.
 *
 * - First launch (`!list.hostsYamlSeeded`): seeds existing direct-remote
 *   `hosts.json` entries into `hosts.yaml`, imports external `hosts.yaml`
 *   entries (skipping self-matches against local loopback `canonicalUrl`),
 *   merges `canonicalUrl` bidirectionally while keeping viewer metadata, and
 *   marks `hostsYamlSeeded: true`.
 * - Subsequent syncs (`hostsYamlSeeded === true`): `hosts.yaml` is
 *   authoritative for direct-remote entries (external writes win), joining by
 *   normalized `url` then `canonical_url`, preserving `id`/`accentColor`/order,
 *   removing deleted entries (`removedIds`), and avoiding disk writes on no-ops.
 * - Corrupt `hosts.yaml`: fails soft (`yamlError`) without touching either file.
 */
export function syncHostsWithYaml(dir: string, yamlPath: string): SyncHostsResult {
  const list = loadHosts(dir);
  const yamlRes = loadHostsYaml(yamlPath);
  if (!yamlRes.ok) {
    return { list, changed: false, removedIds: [], yamlError: yamlRes.error };
  }

  const selfCanonicals = localSelfCanonicalSet(list.hosts);

  if (!list.hostsYamlSeeded) {
    const yamlFile: HostsYamlFile = {
      version: 1,
      hosts: yamlRes.file.hosts.map((h) => ({ ...h })),
    };
    const initialYamlLen = yamlFile.hosts.length;
    const usedNames = new Set(yamlFile.hosts.map((y) => y.name));
    const hostToYaml = yamlEntriesMatchByPair(list.hosts, yamlFile.hosts);
    const matchedYaml = new Set(hostToYaml.values());
    let yamlChanged = false;
    let entriesChanged = false;
    const nextHosts: HostEntry[] = [];

    for (let hi = 0; hi < list.hosts.length; hi++) {
      const entry = list.hosts[hi];
      if (!isDirectRemoteEntry(entry)) {
        nextHosts.push(entry);
        continue;
      }
      const yi = hostToYaml.get(hi);
      if (yi !== undefined) {
        const y = yamlFile.hosts[yi];
        let updatedEntry = entry;
        if (entry.canonicalUrl && !y.canonical_url) {
          const normCanon = normalizeStrictOrigin(entry.canonicalUrl);
          if (normCanon.ok) {
            y.canonical_url = normCanon.origin;
            yamlChanged = true;
          }
        } else if (y.canonical_url && !entry.canonicalUrl) {
          updatedEntry = { ...entry, canonicalUrl: y.canonical_url };
          entriesChanged = true;
        }
        nextHosts.push(updatedEntry);
        continue;
      }

      nextHosts.push(entry);
      const entryCanon = entry.canonicalUrl ? normOriginOrRaw(entry.canonicalUrl) : null;
      const isSelf =
        selfCanonicals.has(normOriginOrRaw(entry.url)) ||
        (entryCanon !== null && selfCanonicals.has(entryCanon));
      if (!isSelf) {
        const yamlName = sanitizeYamlHostName(entry.name, entry.url, usedNames);
        usedNames.add(yamlName);
        const normCanon = entry.canonicalUrl ? normalizeStrictOrigin(entry.canonicalUrl) : null;
        yamlFile.hosts.push({
          name: yamlName,
          url: normOriginOrRaw(entry.url),
          ...(normCanon && normCanon.ok ? { canonical_url: normCanon.origin } : {}),
        });
        yamlChanged = true;
      }
    }

    for (let yi = 0; yi < initialYamlLen; yi++) {
      if (matchedYaml.has(yi)) continue;
      const y = yamlFile.hosts[yi];
      if (isYamlSelfEntry(y, selfCanonicals)) continue;
      nextHosts.push({
        id: randomUUID(),
        name: y.name,
        url: y.url,
        ...(y.canonical_url ? { canonicalUrl: y.canonical_url } : {}),
      });
      entriesChanged = true;
    }

    if (yamlChanged) {
      try {
        saveHostsYaml(yamlPath, yamlFile);
      } catch (err) {
        return {
          list,
          changed: false,
          removedIds: [],
          yamlError: err instanceof Error ? err.message : String(err),
        };
      }
    }

    const nextList: HostList = {
      version: 1,
      activeId: list.activeId,
      hosts: nextHosts,
      hostsYamlSeeded: true,
    };
    saveHosts(dir, nextList);
    return { list: nextList, changed: entriesChanged, removedIds: [] };
  }

  // Subsequent syncs: hosts.yaml is authoritative for direct remote entries.
  const yamlHosts = yamlRes.file.hosts;
  const hostToYaml = yamlEntriesMatchByPair(list.hosts, yamlHosts);
  const matchedYaml = new Set(hostToYaml.values());
  const nextHosts: HostEntry[] = [];
  const removedIds: string[] = [];
  let changed = false;

  for (let hi = 0; hi < list.hosts.length; hi++) {
    const entry = list.hosts[hi];
    if (!isDirectRemoteEntry(entry)) {
      nextHosts.push(entry);
      continue;
    }
    const yi = hostToYaml.get(hi);
    if (yi === undefined) {
      removedIds.push(entry.id);
      changed = true;
      continue;
    }
    const y = yamlHosts[yi];
    const urlChanged = entry.url !== y.url;
    const nextCanonical = y.canonical_url
      ? y.canonical_url
      : !urlChanged && entry.canonicalUrl
        ? entry.canonicalUrl
        : undefined;
    const normYUrl = normOriginOrRaw(y.url);
    const migratedToCanonical =
      (entry.canonicalUrl !== undefined && normOriginOrRaw(entry.canonicalUrl) === normYUrl) ||
      (y.canonical_url !== undefined && normOriginOrRaw(y.canonical_url) === normYUrl);
    const nextLastPath = !urlChanged || migratedToCanonical ? entry.lastPath : undefined;

    if (
      entry.name !== y.name ||
      urlChanged ||
      entry.canonicalUrl !== nextCanonical ||
      entry.lastPath !== nextLastPath
    ) {
      const updated: HostEntry = {
        id: entry.id,
        name: y.name,
        url: y.url,
        ...(nextLastPath !== undefined ? { lastPath: nextLastPath } : {}),
        ...(entry.accentColor !== undefined ? { accentColor: entry.accentColor } : {}),
        ...(nextCanonical !== undefined ? { canonicalUrl: nextCanonical } : {}),
        ...(entry.nameOverride ? { nameOverride: true } : {}),
      };
      nextHosts.push(updated);
      changed = true;
    } else {
      nextHosts.push(entry);
    }
  }

  for (let yi = 0; yi < yamlHosts.length; yi++) {
    if (matchedYaml.has(yi)) continue;
    const y = yamlHosts[yi];
    if (isYamlSelfEntry(y, selfCanonicals)) continue;
    nextHosts.push({
      id: randomUUID(),
      name: y.name,
      url: y.url,
      ...(y.canonical_url ? { canonicalUrl: y.canonical_url } : {}),
    });
    changed = true;
  }

  let nextActiveId = list.activeId;
  if (nextActiveId !== null && !nextHosts.some((h) => h.id === nextActiveId)) {
    nextActiveId = nextHosts.length > 0 ? nextHosts[0].id : null;
    changed = true;
  }

  if (!changed) {
    return { list, changed: false, removedIds: [] };
  }

  const nextList = withPreservedListFlags(list, nextActiveId, nextHosts);
  saveHosts(dir, nextList);
  return { list: nextList, changed: true, removedIds };
}

/**
 * Validate + normalize, append, set active (unless `opts.setActive === false`),
 * and persist. When `opts.yamlPath` is supplied and the entry is direct remote,
 * mutates `hosts.yaml` first (durable before acknowledged — Constitution II).
 */
export function addHost(
  dir: string,
  name: string,
  urlInput: string,
  opts?: AddHostOptions,
): AddResult {
  const normalized = normalizeOrigin(urlInput);
  if (!normalized.ok) return normalized;

  let canonicalUrl: string | undefined;
  if (opts?.canonicalUrl !== undefined && opts.canonicalUrl.trim() !== "") {
    const normCanon = normalizeStrictOrigin(opts.canonicalUrl);
    if (normCanon.ok) canonicalUrl = normCanon.origin;
  }

  const list = loadHosts(dir);
  const host: HostEntry = {
    id: randomUUID(),
    name: name.trim() || normalized.origin,
    url: normalized.origin,
    ...(canonicalUrl !== undefined ? { canonicalUrl } : {}),
    ...(opts?.accentColor && isHostAccentHex(opts.accentColor)
      ? { accentColor: opts.accentColor }
      : {}),
    ...(opts?.nameOverride === true ? { nameOverride: true } : {}),
  };

  if (opts?.yamlPath && isDirectRemoteEntry(host)) {
    const yamlRes = mutateHostsYaml(opts.yamlPath, (file) => {
      const existingIdx = findMatchingYamlIndex(file.hosts, host);
      if (existingIdx >= 0) {
        const existing = file.hosts[existingIdx];
        if (canonicalUrl !== undefined && existing.canonical_url !== canonicalUrl) {
          existing.canonical_url = canonicalUrl;
          return true;
        }
        return false;
      }
      const usedNames = new Set(file.hosts.map((y) => y.name));
      const yamlName = sanitizeYamlHostName(host.name, host.url, usedNames);
      file.hosts.push({
        name: yamlName,
        url: host.url,
        ...(canonicalUrl !== undefined ? { canonical_url: canonicalUrl } : {}),
      });
      return true;
    });
    if (!yamlRes.ok) return yamlRes;
  }

  const shouldActivate = opts?.setActive ?? true;
  const next = withPreservedListFlags(
    list,
    shouldActivate ? host.id : list.activeId,
    [...list.hosts, host],
  );
  saveHosts(dir, next);
  return { ok: true, list: next, host };
}

/**
 * Remove by id; when the active host is removed, the first remaining becomes
 * active. When `yamlPath` is supplied and the entry is direct remote, removes
 * the matching entry from `hosts.yaml` before saving `hosts.json`.
 */
export function removeHost(dir: string, id: string, yamlPath?: string): HostList {
  const list = loadHosts(dir);
  const target = list.hosts.find((h) => h.id === id);
  if (yamlPath && target && isDirectRemoteEntry(target)) {
    mutateHostsYaml(yamlPath, (file) => {
      const idx = findMatchingYamlIndex(file.hosts, target);
      if (idx < 0) return false;
      file.hosts.splice(idx, 1);
      return true;
    });
  }
  const hosts = list.hosts.filter((h) => h.id !== id);
  const activeId =
    list.activeId === id ? (hosts.length > 0 ? hosts[0].id : null) : list.activeId;
  const next = withPreservedListFlags(list, activeId, hosts);
  saveHosts(dir, next);
  return next;
}

export function setActiveHost(dir: string, id: string): HostList {
  const list = loadHosts(dir);
  if (!list.hosts.some((h) => h.id === id)) return list;
  const next: HostList = { ...list, activeId: id };
  saveHosts(dir, next);
  return next;
}

/**
 * Record the last-visited SPA path for a host. Unknown id or an unchanged
 * value is a no-op (nothing written) — capture runs on every switch/add/
 * close, so the fast path avoids rewriting an identical file.
 */
export function setHostLastPath(dir: string, id: string, lastPath: string): HostList {
  const list = loadHosts(dir);
  const entry = list.hosts.find((h) => h.id === id);
  if (!entry || entry.lastPath === lastPath) return list;
  const next: HostList = {
    ...list,
    hosts: list.hosts.map((h) => (h.id === id ? { ...h, lastPath } : h)),
  };
  saveHosts(dir, next);
  return next;
}

/**
 * Rename a host entry. When `yamlPath` is supplied and the entry is direct
 * remote, updates the matching `hosts.yaml` entry's `name` (sanitized & unique)
 * before saving `hosts.json`.
 */
export function setHostName(
  dir: string,
  id: string,
  name: string,
  yamlPath?: string,
  opts?: SetHostNameOptions,
): HostList {
  const list = loadHosts(dir);
  const trimmed = name.trim();
  const entry = list.hosts.find((h) => h.id === id);
  if (!entry || trimmed === "") return list;
  const shouldClearOverride = Boolean(opts?.clearNameOverride && entry.nameOverride);
  if (entry.name === trimmed && !shouldClearOverride) return list;

  if (yamlPath && isDirectRemoteEntry(entry) && entry.name !== trimmed) {
    mutateHostsYaml(yamlPath, (file) => {
      const idx = findMatchingYamlIndex(file.hosts, entry);
      if (idx < 0) return false;
      const otherNames = new Set(
        file.hosts.filter((_, i) => i !== idx).map((y) => y.name),
      );
      const yamlName = sanitizeYamlHostName(trimmed, entry.url, otherNames);
      if (file.hosts[idx].name === yamlName) return false;
      file.hosts[idx].name = yamlName;
      return true;
    });
  }

  const next: HostList = {
    ...list,
    hosts: list.hosts.map((h) => {
      if (h.id !== id) return h;
      if (opts?.clearNameOverride) {
        const { nameOverride: _dropped, ...rest } = h;
        return { ...rest, name: trimmed };
      }
      return { ...h, name: trimmed };
    }),
  };
  saveHosts(dir, next);
  return next;
}

/**
 * Refresh a host's cached display name from `/api/health` or live SPA
 * identity report when it changed and does not collide with any other entry.
 * Respects `entry.nameOverride` unless `opts.forceInstanceName` is true
 * (explicit `instance_name` on the host). For direct-remote entries with
 * `yamlPath`, normalizes to the `hosts.yaml` slug and updates `hosts.yaml`
 * first so subsequent syncs never oscillate. On collision, preserves the
 * existing stored name untouched.
 */
export function refreshCachedHostName(
  dir: string,
  id: string,
  reportedName: string,
  yamlPath?: string,
  opts?: RefreshHostNameOptions,
): RefreshHostNameResult {
  const list = loadHosts(dir);
  const entry = list.hosts.find((h) => h.id === id);
  if (!entry) return { list, name: "", changed: false };
  if (entry.nameOverride && !opts?.forceInstanceName) {
    return { list, name: entry.name, changed: false };
  }

  const trimmed = reportedName.trim();
  if (trimmed === "") return { list, name: entry.name, changed: false };

  const isYamlBacked = Boolean(yamlPath && isDirectRemoteEntry(entry));
  const targetName = isYamlBacked
    ? sanitizeYamlHostName(trimmed, entry.url, new Set())
    : trimmed;

  if (list.hosts.some((h) => h.id !== id && h.name === targetName)) {
    return { list, name: entry.name, changed: false };
  }

  if (isYamlBacked && yamlPath) {
    let yamlCollision = false;
    const yamlRes = mutateHostsYaml(yamlPath, (file) => {
      const idx = findMatchingYamlIndex(file.hosts, entry);
      if (idx < 0) return false;
      if (file.hosts.some((y, i) => i !== idx && y.name === targetName)) {
        yamlCollision = true;
        return false;
      }
      if (file.hosts[idx].name === targetName) return false;
      file.hosts[idx].name = targetName;
      return true;
    });
    if (!yamlRes.ok || yamlCollision) {
      return { list, name: entry.name, changed: false };
    }
  }

  const nameChanged = entry.name !== targetName;
  const shouldClearOverride = Boolean(opts?.forceInstanceName && entry.nameOverride);
  if (!nameChanged && !shouldClearOverride) {
    return { list, name: entry.name, changed: false };
  }

  const next = withPreservedListFlags(
    list,
    list.activeId,
    list.hosts.map((h) => {
      if (h.id !== id) return h;
      if (opts?.forceInstanceName) {
        const { nameOverride: _dropped, ...rest } = h;
        return { ...rest, name: targetName };
      }
      return { ...h, name: targetName };
    }),
  );
  saveHosts(dir, next);
  return { list: next, name: targetName, changed: nameChanged };
}

/**
 * Re-point a registration at a new origin — the Edit Host dialog's URL field.
 * Drops `lastPath` on origin change. When `yamlPath` is supplied for a
 * non-remote entry, keeps `hosts.yaml` aligned (update URL, delete when
 * re-pointed to loopback, or insert when re-pointed away from loopback).
 */
export function setHostUrl(dir: string, id: string, origin: string, yamlPath?: string): HostList {
  const list = loadHosts(dir);
  const entry = list.hosts.find((h) => h.id === id);
  if (!entry || entry.url === origin) return list;

  if (yamlPath) {
    const wasDirect = isDirectRemoteEntry(entry);
    const nowDirect = !isLoopbackOrigin(origin);
    if (wasDirect && nowDirect) {
      mutateHostsYaml(yamlPath, (file) => {
        const idx = findMatchingYamlIndex(file.hosts, entry);
        if (idx >= 0) {
          file.hosts[idx].url = origin;
          return true;
        }
        const usedNames = new Set(file.hosts.map((y) => y.name));
        file.hosts.push({
          name: sanitizeYamlHostName(entry.name, origin, usedNames),
          url: origin,
          ...(entry.canonicalUrl ? { canonical_url: entry.canonicalUrl } : {}),
        });
        return true;
      });
    } else if (wasDirect && !nowDirect) {
      mutateHostsYaml(yamlPath, (file) => {
        const idx = findMatchingYamlIndex(file.hosts, entry);
        if (idx < 0) return false;
        file.hosts.splice(idx, 1);
        return true;
      });
    } else if (!wasDirect && nowDirect) {
      mutateHostsYaml(yamlPath, (file) => {
        const normNew = normOriginOrRaw(origin);
        if (file.hosts.some((y) => normOriginOrRaw(y.url) === normNew)) return false;
        const usedNames = new Set(file.hosts.map((y) => y.name));
        file.hosts.push({
          name: sanitizeYamlHostName(entry.name, origin, usedNames),
          url: origin,
          ...(entry.canonicalUrl ? { canonical_url: entry.canonicalUrl } : {}),
        });
        return true;
      });
    }
  }

  const next: HostList = {
    ...list,
    hosts: list.hosts.map((h) => {
      if (h.id !== id) return h;
      const { lastPath: _dropped, ...rest } = h;
      return { ...rest, url: origin };
    }),
  };
  saveHosts(dir, next);
  return next;
}

/**
 * In-place host URL migration (used for `*.ts.net` auto-switch and custom-domain
 * opt-in `Use this URL`): updates `url` and `canonicalUrl` in `hosts.yaml`
 * first, then `hosts.json`, strictly preserving `id`, `name`, `lastPath`,
 * `accentColor`, and array order while rejecting collisions with other entries.
 */
export function migrateHostUrl(
  dir: string,
  id: string,
  newOrigin: string,
  yamlPath?: string,
  canonicalUrl?: string,
): MigrateUrlResult {
  const normNew = normalizeStrictOrigin(newOrigin);
  if (!normNew.ok) return normNew;

  let nextCanonical = normNew.origin;
  if (canonicalUrl !== undefined && canonicalUrl.trim() !== "") {
    const normCanon = normalizeStrictOrigin(canonicalUrl);
    if (!normCanon.ok) return normCanon;
    nextCanonical = normCanon.origin;
  }

  const list = loadHosts(dir);
  const idx = list.hosts.findIndex((h) => h.id === id);
  if (idx < 0) return { ok: false, error: "Unknown host" };

  const entry = list.hosts[idx];

  for (let i = 0; i < list.hosts.length; i++) {
    if (i === idx) continue;
    const other = list.hosts[i];
    if (
      normOriginOrRaw(other.url) === normNew.origin ||
      (other.canonicalUrl !== undefined && normOriginOrRaw(other.canonicalUrl) === normNew.origin)
    ) {
      return { ok: false, error: `Already registered as "${other.name}" (${other.url})` };
    }
  }

  if (entry.url === normNew.origin && entry.canonicalUrl === nextCanonical) {
    return { ok: true, list, changed: false, host: entry };
  }

  if (yamlPath && !isLoopbackOrigin(normNew.origin)) {
    const yamlRes = mutateHostsYaml(yamlPath, (file) => {
      const yamlIdx = findMatchingYamlIndex(file.hosts, entry);
      for (let i = 0; i < file.hosts.length; i++) {
        if (i === yamlIdx) continue;
        const other = file.hosts[i];
        if (
          normOriginOrRaw(other.url) === normNew.origin ||
          (other.canonical_url !== undefined &&
            normOriginOrRaw(other.canonical_url) === normNew.origin)
        ) {
          throw new Error(`Already registered as "${other.name}" (${other.url})`);
        }
      }
      if (yamlIdx >= 0) {
        file.hosts[yamlIdx].url = normNew.origin;
        file.hosts[yamlIdx].canonical_url = nextCanonical;
        return true;
      }
      const usedNames = new Set(file.hosts.map((y) => y.name));
      file.hosts.push({
        name: sanitizeYamlHostName(entry.name, normNew.origin, usedNames),
        url: normNew.origin,
        canonical_url: nextCanonical,
      });
      return true;
    });
    if (!yamlRes.ok) return yamlRes;
  }

  const updatedHost: HostEntry = {
    ...entry,
    url: normNew.origin,
    canonicalUrl: nextCanonical,
  };
  const next = withPreservedListFlags(
    list,
    list.activeId,
    list.hosts.map((h, i) => (i === idx ? updatedHost : h)),
  );
  saveHosts(dir, next);
  return { ok: true, list: next, changed: true, host: updatedHost };
}

/**
 * Record or clear a host's canonical URL (e.g. `https://hk-mac.tail1234.ts.net`).
 * Passing `""` clears `canonicalUrl`. Unknown id, invalid non-empty URL, or an
 * unchanged value is a no-op that writes nothing.
 */
export function setHostCanonicalUrl(
  dir: string,
  id: string,
  canonicalUrl: string,
  yamlPath?: string,
): HostList {
  const list = loadHosts(dir);
  const entry = list.hosts.find((h) => h.id === id);
  if (!entry) return list;

  const trimmed = canonicalUrl.trim();
  let nextCanonical: string | undefined;
  if (trimmed !== "") {
    const norm = normalizeStrictOrigin(trimmed);
    if (!norm.ok) return list;
    nextCanonical = norm.origin;
  }
  if (entry.canonicalUrl === nextCanonical) return list;

  if (yamlPath && isDirectRemoteEntry(entry)) {
    mutateHostsYaml(yamlPath, (file) => {
      const idx = findMatchingYamlIndex(file.hosts, entry);
      if (idx < 0) return false;
      if (file.hosts[idx].canonical_url === nextCanonical) return false;
      if (nextCanonical === undefined) {
        delete file.hosts[idx].canonical_url;
      } else {
        file.hosts[idx].canonical_url = nextCanonical;
      }
      return true;
    });
  }

  const next: HostList = {
    ...list,
    hosts: list.hosts.map((h) => {
      if (h.id !== id) return h;
      const { canonicalUrl: _dropped, ...rest } = h;
      return nextCanonical !== undefined ? { ...rest, canonicalUrl: nextCanonical } : rest;
    }),
  };
  saveHosts(dir, next);
  return next;
}

/**
 * Strict hex gate for a reported accent color — byte-for-byte the SPA
 * consumer's `HOST_ACCENT_HEX` (app/frontend/src/lib/shell-strip.ts), so
 * nothing the shell persists can fail the SPA's row-paint validation. The
 * packages share no code; the mirror is deliberate.
 */
const HOST_ACCENT_HEX = /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/;

/** True when `value` is a strict `#RGB`/`#RRGGBB`/`#RRGGBBAA` hex color. */
export function isHostAccentHex(value: string): boolean {
  return HOST_ACCENT_HEX.test(value);
}

/**
 * Record the host's instance accent color (the SPA's raw `accent:set` report,
 * or a `did-change-theme-color` blend for older SPAs — main.ts owns that
 * precedence). Unknown id or an unchanged value is a no-op (nothing written) —
 * capture fires on every report, so the fast path avoids rewriting an
 * identical file.
 */
export function setHostAccentColor(dir: string, id: string, accentColor: string): HostList {
  const list = loadHosts(dir);
  const entry = list.hosts.find((h) => h.id === id);
  if (!entry || entry.accentColor === accentColor) return list;
  const next: HostList = {
    ...list,
    hosts: list.hosts.map((h) => (h.id === id ? { ...h, accentColor } : h)),
  };
  saveHosts(dir, next);
  return next;
}

/**
 * Move a host to `toIndex`, clamped to the list bounds. Order is
 * user-meaningful — it IS the ⌥⌘1–9/⇧Ctrl+1–9 accelerator map — so this is
 * the reorder seam behind `servers:reorder`. Unknown id or a move landing on
 * the entry's current index is a no-op (nothing written); `activeId` and
 * every other field are untouched — only array order changes.
 */
export function moveHost(dir: string, id: string, toIndex: number): HostList {
  const list = loadHosts(dir);
  const from = list.hosts.findIndex((h) => h.id === id);
  if (from === -1) return list;
  const to = Math.min(Math.max(toIndex, 0), list.hosts.length - 1);
  if (to === from) return list;
  const hosts = [...list.hosts];
  const [moved] = hosts.splice(from, 1);
  hosts.splice(to, 0, moved);
  const next: HostList = { ...list, hosts };
  saveHosts(dir, next);
  return next;
}

/**
 * Resolve the host to load at startup / after a mutation: the active entry,
 * falling back to the first host when `activeId` dangles, `null` when the
 * list is empty (welcome page).
 */
export function resolveActiveHost(list: HostList): HostEntry | null {
  if (list.hosts.length === 0) return null;
  return list.hosts.find((h) => h.id === list.activeId) ?? list.hosts[0];
}

/**
 * Resolve which entry owns a displayed origin (last-path capture). Several
 * entries can share one origin (`addHost` never dedupes) — the active entry
 * wins among the matches, else the first match; `null` when nothing matches.
 */
export function findHostByOrigin(list: HostList, origin: string): HostEntry | null {
  const matches = list.hosts.filter((h) => h.url === origin);
  return matches.find((h) => h.id === list.activeId) ?? matches[0] ?? null;
}

/**
 * Match any existing host whose normalized `url` or `canonicalUrl` equals
 * either the candidate `origin` or `canonicalUrl` (preferring `activeId` on tie).
 */
export function findHostByIdentity(
  list: HostList,
  origin: string,
  canonicalUrl?: string,
): HostEntry | null {
  const candidates = new Set<string>();
  const normOrigin = normalizeStrictOrigin(origin);
  if (normOrigin.ok) candidates.add(normOrigin.origin);
  if (canonicalUrl !== undefined && canonicalUrl.trim() !== "") {
    const normCanon = normalizeStrictOrigin(canonicalUrl);
    if (normCanon.ok) candidates.add(normCanon.origin);
  }
  if (candidates.size === 0) return null;

  const matches = list.hosts.filter((h) => {
    if (candidates.has(normOriginOrRaw(h.url))) return true;
    if (h.canonicalUrl && candidates.has(normOriginOrRaw(h.canonicalUrl))) return true;
    return false;
  });
  return matches.find((h) => h.id === list.activeId) ?? matches[0] ?? null;
}

export interface HostInfo {
  id: string;
  name: string;
  url: string;
  active: boolean;
  /** The entry's persisted instance accent color, when known (never
   *  null/empty — absent entries omit the field). */
  accentColor?: string;
  /** Canonical externally-reachable URL reported by the host, when known. */
  canonicalUrl?: string;
  /** Cached waiting-agent count from the view registry — NEVER filled here
   *  (this module is store-pure); the `servers:list` / `hosts:list` handlers
   *  in main.ts join it in. */
  waiting?: number;
  /** Nameplate preview fields a host's own SPA reported (view registry,
   *  in-memory) — joined by main.ts like `waiting`, never filled here. */
  machine?: string;
  os?: string;
  agents?: number;
  /** True on the entry for the host the ASKING view shows — resolved by the
   *  `servers:list` / `hosts:list` handler from the sender's view, never
   *  filled here. */
  current?: boolean;
}

/**
 * Read-only projection of the list for the `servers:list` and `hosts:list`
 * IPC surfaces: every entry plus an `active` flag derived via
 * `resolveActiveHost`, so a dangling `activeId` marks the same first-host
 * fallback that startup would load. Optional fields ride along when present.
 */
export function hostInfos(list: HostList): HostInfo[] {
  const activeId = resolveActiveHost(list)?.id ?? null;
  return list.hosts.map(({ id, name, url, accentColor, canonicalUrl }) => ({
    id,
    name,
    url,
    active: id === activeId,
    ...(accentColor !== undefined ? { accentColor } : {}),
    ...(canonicalUrl !== undefined ? { canonicalUrl } : {}),
  }));
}
