/**
 * Direct on-disk store for `~/.config/hexokit/hosts.yaml` (schema version 1).
 *
 * Deliberately electron-free with zero runtime dependencies — mirrors Go's
 * `app/backend/internal/hosts` and `app/backend/internal/apphome` contracts so
 * Desktop Shell, `xk hosts` CLI, and the local daemon read and write one
 * shared host list without requiring a running daemon.
 */
import {
  closeSync,
  constants,
  existsSync,
  mkdirSync,
  openSync,
  readFileSync,
  renameSync,
  unlinkSync,
  writeFileSync,
} from "node:fs";
import os from "node:os";
import { basename, dirname, join } from "node:path";

export const HOSTS_YAML_VERSION = 1;
export const HOSTS_YAML_MAX_NAME_LENGTH = 64;

const HOST_NAME_PATTERN = /^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$/;
const WHITESPACE_OR_CONTROL = /[\s\x00-\x1f\x7f]/;
const TMP_WRITE_ATTEMPTS = 16;

export interface HostsYamlEntry {
  name: string;
  url: string;
  canonical_url?: string;
}

export interface HostsYamlFile {
  version: 1;
  hosts: HostsYamlEntry[];
}

export type StrictOriginResult =
  | { ok: true; origin: string }
  | { ok: false; error: string };

export type ParseHostsYamlResult =
  | { ok: true; file: HostsYamlFile }
  | { ok: false; error: string };

export type LoadHostsYamlResult =
  | { ok: true; file: HostsYamlFile; missing: boolean }
  | { ok: false; error: string };

export type MutateHostsYamlResult =
  | { ok: true; file: HostsYamlFile }
  | { ok: false; error: string };

/**
 * Resolve the shared `hosts.yaml` path identically to Go's
 * `internal/hosts.DefaultPath()` and `internal/apphome.ConfigDir()`:
 *   1. Non-whitespace `RK_CONFIG_DIR` -> `<RK_CONFIG_DIR>/hosts.yaml`
 *   2. `$HOME/.config/hexokit` if present, else `$HOME/.config/run-kit` if
 *      present, else `$HOME/.config/hexokit`
 * Never consults `$XDG_CONFIG_HOME` or Electron's `userData` directory.
 */
export function resolveHostsYamlPath(
  env: NodeJS.ProcessEnv = process.env,
  homeDir: string = os.homedir(),
  exists: (p: string) => boolean = existsSync,
): string {
  const override = env.RK_CONFIG_DIR?.trim();
  if (override) {
    return join(override, "hosts.yaml");
  }
  const configRoot = join(homeDir, ".config");
  const newDir = join(configRoot, "hexokit");
  if (exists(newDir)) {
    return join(newDir, "hosts.yaml");
  }
  const legacyDir = join(configRoot, "run-kit");
  if (exists(legacyDir)) {
    return join(legacyDir, "hosts.yaml");
  }
  return join(newDir, "hosts.yaml");
}

function hasAuthorityAtSign(trimmedUrl: string): boolean {
  const schemeSep = trimmedUrl.indexOf("://");
  if (schemeSep < 0) return false;
  const afterScheme = trimmedUrl.slice(schemeSep + 3);
  const slashIdx = afterScheme.search(/[/?#]/);
  const authority = slashIdx >= 0 ? afterScheme.slice(0, slashIdx) : afterScheme;
  return authority.includes("@");
}

/**
 * Normalize a raw HTTP(S) URL into a canonical bare origin
 * (`scheme://host[:port]`): trims whitespace, lowercases scheme and host,
 * omits default ports (`:80`/`:443`), keeps IPv6 bracketed, and strips any
 * path, query, or fragment. Rejects empty strings, embedded whitespace or
 * control characters, non-`http`/`https` schemes, missing hostnames, invalid
 * ports (including `:0`), and embedded credentials.
 */
export function normalizeStrictOrigin(raw: string): StrictOriginResult {
  const trimmed = raw.trim();
  if (trimmed === "") {
    return { ok: false, error: "Not a valid URL — include the scheme, e.g. http://host:6123" };
  }
  if (WHITESPACE_OR_CONTROL.test(trimmed)) {
    return { ok: false, error: "URL must not contain whitespace or control characters" };
  }
  let url: URL;
  try {
    url = new URL(trimmed);
  } catch {
    return { ok: false, error: "Not a valid URL — include the scheme, e.g. http://host:6123" };
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") {
    return {
      ok: false,
      error: `Unsupported scheme "${url.protocol}" — only http and https work`,
    };
  }
  if (url.username !== "" || url.password !== "" || hasAuthorityAtSign(trimmed)) {
    return { ok: false, error: "URL must not contain embedded credentials" };
  }
  if (url.hostname === "") {
    return { ok: false, error: "URL must include a hostname" };
  }
  if (url.port !== "") {
    const portNum = Number(url.port);
    if (!Number.isInteger(portNum) || portNum < 1 || portNum > 65535) {
      return { ok: false, error: `URL has invalid port "${url.port}"` };
    }
  }
  return { ok: true, origin: url.origin };
}

/**
 * Enforce strict origin format on persisted store entries: `raw` must already
 * equal its canonical `normalizeStrictOrigin` output with no whitespace,
 * credentials, path, query, or fragment. Returns `""` when valid.
 */
export function validateStrictOrigin(raw: string): string {
  if (raw === "") return "origin cannot be empty";
  if (raw !== raw.trim()) return "origin must not have leading or trailing whitespace";
  if (/[?#]/.test(raw)) return "origin must not contain query or fragment";
  const norm = normalizeStrictOrigin(raw);
  if (!norm.ok) return norm.error;
  if (raw !== norm.origin) {
    return `origin must be in canonical form "${norm.origin}"`;
  }
  return "";
}

/**
 * Validate a host entry name using the `hosts.yaml` rule:
 * non-empty, `<= 64` chars, no leading `-`, `[A-Za-z0-9_][A-Za-z0-9_-]{0,63}`.
 * Returns `""` when valid.
 */
export function validateYamlHostName(name: string): string {
  if (name === "") return "Host name cannot be empty";
  if (name.length > HOSTS_YAML_MAX_NAME_LENGTH) {
    return `Host name exceeds maximum length of ${HOSTS_YAML_MAX_NAME_LENGTH} characters`;
  }
  if (name.startsWith("-")) return "Host name must not start with a hyphen";
  if (!HOST_NAME_PATTERN.test(name)) {
    return "Host name must contain only letters, digits, hyphens, and underscores";
  }
  return "";
}

function slugifyHostLabel(raw: string): string {
  const collapsed = raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_]+/g, "-")
    .replace(/^-+|-+$/g, "");
  if (collapsed.length <= HOSTS_YAML_MAX_NAME_LENGTH) return collapsed;
  return collapsed.slice(0, HOSTS_YAML_MAX_NAME_LENGTH).replace(/-+$/, "");
}

const IPV4_LITERAL = /^\d+(?:\.\d+){3}$/;

/**
 * Derive a short default display label from a raw OS/DNS hostname by taking
 * the substring before the first dot (e.g.
 * `"dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"` -> `"dev-ws-sahil-04"`).
 * Leaves IPv4 literals and leading-dot strings intact.
 */
export function shortHostLabel(hostname: string): string {
  const trimmed = hostname.trim();
  if (trimmed === "" || IPV4_LITERAL.test(trimmed)) return trimmed;
  const dot = trimmed.indexOf(".");
  return dot > 0 ? trimmed.slice(0, dot) : trimmed;
}

function originFallbackLabel(fallbackOrigin: string): string {
  try {
    const hostname = new URL(fallbackOrigin).hostname.replace(/^\[|\]$/g, "");
    return slugifyHostLabel(shortHostLabel(hostname));
  } catch {
    return "";
  }
}

/**
 * Derive a valid, unique `hosts.yaml` name from `raw` (falling back to the
 * hostname label of `fallbackOrigin`, then `"host"`), appending `-2`, `-3`, …
 * with truncation to `<= 64` characters until unique against `existingNames`.
 */
export function sanitizeYamlHostName(
  raw: string,
  fallbackOrigin: string,
  existingNames: ReadonlySet<string>,
): string {
  let base = slugifyHostLabel(raw);
  if (base === "" || validateYamlHostName(base) !== "") {
    base = originFallbackLabel(fallbackOrigin);
  }
  if (base === "" || validateYamlHostName(base) !== "") {
    base = "host";
  }
  if (!existingNames.has(base)) return base;
  for (let i = 2; ; i++) {
    const suffix = `-${i}`;
    const maxStem = HOSTS_YAML_MAX_NAME_LENGTH - suffix.length;
    let stem = base.slice(0, maxStem).replace(/-+$/, "");
    if (stem === "" || validateYamlHostName(stem) !== "") {
      stem = "host".slice(0, maxStem);
    }
    const candidate = `${stem}${suffix}`;
    if (!existingNames.has(candidate)) return candidate;
  }
}

function validateHostsFile(file: HostsYamlFile): string {
  const seenNames = new Set<string>();
  for (const entry of file.hosts) {
    const nameErr = validateYamlHostName(entry.name);
    if (nameErr !== "") {
      return `host name "${entry.name}" is invalid (${nameErr})`;
    }
    if (seenNames.has(entry.name)) {
      return `duplicate host name "${entry.name}"`;
    }
    seenNames.add(entry.name);

    const urlErr = validateStrictOrigin(entry.url);
    if (urlErr !== "") {
      return `host "${entry.name}" has invalid url "${entry.url}" (${urlErr})`;
    }
    if (entry.canonical_url !== undefined && entry.canonical_url !== "") {
      const canonicalErr = validateStrictOrigin(entry.canonical_url);
      if (canonicalErr !== "") {
        return `host "${entry.name}" has invalid canonical_url "${entry.canonical_url}" (${canonicalErr})`;
      }
    }
  }
  return "";
}

function stripInlineComment(raw: string): string {
  for (let i = 0; i < raw.length; i++) {
    if (raw[i] === "#" && (i === 0 || raw[i - 1] === " " || raw[i - 1] === "\t")) {
      return raw.slice(0, i).trim();
    }
  }
  return raw.trim();
}

function parseYamlScalar(raw: string): { ok: true; value: string } | { ok: false; error: string } {
  const trimmed = raw.trim();
  if (trimmed === "") return { ok: true, value: "" };

  if (trimmed[0] === '"') {
    let out = "";
    let i = 1;
    let closed = false;
    while (i < trimmed.length) {
      const ch = trimmed[i];
      if (ch === '"') {
        closed = true;
        i++;
        break;
      }
      if (ch === "\\") {
        i++;
        if (i >= trimmed.length) return { ok: false, error: "unterminated escape in double-quoted string" };
        const esc = trimmed[i];
        switch (esc) {
          case '"':
            out += '"';
            break;
          case "\\":
            out += "\\";
            break;
          case "/":
            out += "/";
            break;
          case "n":
            out += "\n";
            break;
          case "r":
            out += "\r";
            break;
          case "t":
            out += "\t";
            break;
          case "0":
            out += "\0";
            break;
          default:
            return { ok: false, error: `unsupported escape \\${esc} in double-quoted string` };
        }
        i++;
        continue;
      }
      out += ch;
      i++;
    }
    if (!closed) return { ok: false, error: "unterminated double-quoted string" };
    const rest = trimmed.slice(i).trim();
    if (rest !== "" && !rest.startsWith("#")) {
      return { ok: false, error: `unexpected trailing characters after quoted string: ${rest}` };
    }
    return { ok: true, value: out };
  }

  if (trimmed[0] === "'") {
    let out = "";
    let i = 1;
    let closed = false;
    while (i < trimmed.length) {
      const ch = trimmed[i];
      if (ch === "'") {
        if (i + 1 < trimmed.length && trimmed[i + 1] === "'") {
          out += "'";
          i += 2;
          continue;
        }
        closed = true;
        i++;
        break;
      }
      out += ch;
      i++;
    }
    if (!closed) return { ok: false, error: "unterminated single-quoted string" };
    const rest = trimmed.slice(i).trim();
    if (rest !== "" && !rest.startsWith("#")) {
      return { ok: false, error: `unexpected trailing characters after quoted string: ${rest}` };
    }
    return { ok: true, value: out };
  }

  return { ok: true, value: stripInlineComment(trimmed) };
}

function splitMappingLine(
  content: string,
): { ok: true; key: string; rawValue: string } | { ok: false; error: string } {
  const colonIdx = content.indexOf(":");
  if (colonIdx <= 0) {
    return { ok: false, error: `expected key: value pair, got "${content}"` };
  }
  const afterColon = content[colonIdx + 1];
  if (afterColon !== undefined && afterColon !== " " && afterColon !== "\t") {
    return { ok: false, error: `expected space after ":" in "${content}"` };
  }
  const key = content.slice(0, colonIdx).trim();
  if (key === "") {
    return { ok: false, error: `empty mapping key in "${content}"` };
  }
  const rawValue = content.slice(colonIdx + 1).trim();
  return { ok: true, key, rawValue };
}

interface ParsedItemDraft {
  name?: string;
  url?: string;
  canonical_url?: string;
  seenKeys: Set<string>;
}

/**
 * Parse and validate a `hosts.yaml` v1 document without external YAML deps.
 * Supports comments, blank lines, LF/CRLF, 2- and 4-space indentation
 * (including Go `gopkg.in/yaml.v3` 4-space sequence output), quoted scalars,
 * `hosts: []`, and empty `hosts:` blocks. Rejects unsupported versions,
 * malformed syntax, and invalid or duplicate entries.
 */
export function parseHostsYaml(raw: string): ParseHostsYamlResult {
  const normalizedNewlines = raw.replace(/^\uFEFF/, "").replace(/\r\n/g, "\n");
  if (normalizedNewlines.includes("\r")) {
    return { ok: false, error: "hosts.yaml contains unsupported CR line endings" };
  }
  const lines = normalizedNewlines.split("\n");

  let topIndent: number | null = null;
  let versionSeen = false;
  let versionValue: number | null = null;
  let hostsSeen = false;
  let inHostsBlock = false;
  let hostsSeqIndent: number | null = null;
  let currentItem: ParsedItemDraft | null = null;
  let currentItemKeyIndent: number | null = null;
  const parsedItems: ParsedItemDraft[] = [];

  const flushItem = (): void => {
    if (currentItem !== null) {
      parsedItems.push(currentItem);
      currentItem = null;
      currentItemKeyIndent = null;
    }
  };

  for (let lineIdx = 0; lineIdx < lines.length; lineIdx++) {
    const lineNo = lineIdx + 1;
    const line = lines[lineIdx];
    let indent = 0;
    while (indent < line.length) {
      if (line[indent] === " ") {
        indent++;
      } else if (line[indent] === "\t") {
        return { ok: false, error: `line ${lineNo}: tabs are not allowed for YAML indentation` };
      } else {
        break;
      }
    }
    const content = line.slice(indent);
    if (content === "" || content.startsWith("#")) continue;

    if (topIndent === null) {
      topIndent = indent;
    }

    if (inHostsBlock && indent > topIndent) {
      // Nested inside hosts sequence (either a `-` item or a key inside currentItem).
      const isSeqDash = content === "-" || content.startsWith("- ") || content.startsWith("-\t");
      if (isSeqDash) {
        if (hostsSeqIndent === null) {
          hostsSeqIndent = indent;
        } else if (indent !== hostsSeqIndent) {
          return { ok: false, error: `line ${lineNo}: inconsistent sequence indentation` };
        }
        flushItem();
        currentItem = { seenKeys: new Set() };
        const afterDash = content.slice(1);
        const wsCount = afterDash.length - afterDash.trimStart().length;
        const remainder = afterDash.trimStart();
        if (remainder !== "" && !remainder.startsWith("#")) {
          if (afterDash[0] === "\t") {
            return { ok: false, error: `line ${lineNo}: tabs are not allowed after "-"` };
          }
          const kv = splitMappingLine(remainder);
          if (!kv.ok) return { ok: false, error: `line ${lineNo}: ${kv.error}` };
          const scalar = parseYamlScalar(kv.rawValue);
          if (!scalar.ok) return { ok: false, error: `line ${lineNo}: ${scalar.error}` };
          currentItem.seenKeys.add(kv.key);
          applyItemField(currentItem, kv.key, scalar.value);
          currentItemKeyIndent = indent + 1 + wsCount;
        }
        continue;
      }

      if (currentItem === null || hostsSeqIndent === null || indent <= hostsSeqIndent) {
        return { ok: false, error: `line ${lineNo}: unexpected indentation inside hosts list` };
      }
      if (currentItemKeyIndent === null) {
        currentItemKeyIndent = indent;
      } else if (indent !== currentItemKeyIndent) {
        return { ok: false, error: `line ${lineNo}: inconsistent mapping indentation inside host entry` };
      }
      const kv = splitMappingLine(content);
      if (!kv.ok) return { ok: false, error: `line ${lineNo}: ${kv.error}` };
      if (currentItem.seenKeys.has(kv.key)) {
        return { ok: false, error: `line ${lineNo}: duplicate key "${kv.key}" in host entry` };
      }
      const scalar = parseYamlScalar(kv.rawValue);
      if (!scalar.ok) return { ok: false, error: `line ${lineNo}: ${scalar.error}` };
      currentItem.seenKeys.add(kv.key);
      applyItemField(currentItem, kv.key, scalar.value);
      continue;
    }

    // Handle zero-indent sequence items directly under `hosts:` (`hosts:\n- name: ...`).
    if (
      inHostsBlock &&
      indent === topIndent &&
      (content === "-" || content.startsWith("- ") || content.startsWith("-\t"))
    ) {
      if (hostsSeqIndent === null) {
        hostsSeqIndent = indent;
      } else if (indent !== hostsSeqIndent) {
        return { ok: false, error: `line ${lineNo}: inconsistent sequence indentation` };
      }
      flushItem();
      currentItem = { seenKeys: new Set() };
      const afterDash = content.slice(1);
      const wsCount = afterDash.length - afterDash.trimStart().length;
      const remainder = afterDash.trimStart();
      if (remainder !== "" && !remainder.startsWith("#")) {
        if (afterDash[0] === "\t") {
          return { ok: false, error: `line ${lineNo}: tabs are not allowed after "-"` };
        }
        const kv = splitMappingLine(remainder);
        if (!kv.ok) return { ok: false, error: `line ${lineNo}: ${kv.error}` };
        const scalar = parseYamlScalar(kv.rawValue);
        if (!scalar.ok) return { ok: false, error: `line ${lineNo}: ${scalar.error}` };
        currentItem.seenKeys.add(kv.key);
        applyItemField(currentItem, kv.key, scalar.value);
        currentItemKeyIndent = indent + 1 + wsCount;
      }
      continue;
    }

    if (indent !== topIndent) {
      return { ok: false, error: `line ${lineNo}: unexpected indentation` };
    }

    flushItem();
    inHostsBlock = false;
    hostsSeqIndent = null;

    const topKv = splitMappingLine(content);
    if (!topKv.ok) return { ok: false, error: `line ${lineNo}: ${topKv.error}` };

    if (topKv.key === "version") {
      if (versionSeen) return { ok: false, error: `line ${lineNo}: duplicate "version" key` };
      versionSeen = true;
      const scalar = parseYamlScalar(topKv.rawValue);
      if (!scalar.ok) return { ok: false, error: `line ${lineNo}: ${scalar.error}` };
      if (!/^\d+$/.test(scalar.value)) {
        return { ok: false, error: `unsupported hosts.yaml version "${scalar.value}"` };
      }
      versionValue = Number(scalar.value);
    } else if (topKv.key === "hosts") {
      if (hostsSeen) return { ok: false, error: `line ${lineNo}: duplicate "hosts" key` };
      hostsSeen = true;
      const val = stripInlineComment(topKv.rawValue);
      if (val === "[]") {
        inHostsBlock = false;
      } else if (val === "" || val === "null" || val === "~") {
        inHostsBlock = true;
      } else {
        return { ok: false, error: `line ${lineNo}: "hosts" must be a sequence` };
      }
    } else {
      return { ok: false, error: `line ${lineNo}: unknown top-level key "${topKv.key}"` };
    }
  }

  flushItem();

  if (!versionSeen || versionValue !== HOSTS_YAML_VERSION) {
    return {
      ok: false,
      error: `unsupported hosts.yaml version ${versionValue ?? "missing"} (expected ${HOSTS_YAML_VERSION})`,
    };
  }

  const hosts: HostsYamlEntry[] = parsedItems.map((item) => {
    const entry: HostsYamlEntry = {
      name: item.name ?? "",
      url: item.url ?? "",
    };
    if (item.canonical_url !== undefined && item.canonical_url !== "") {
      entry.canonical_url = item.canonical_url;
    }
    return entry;
  });

  const file: HostsYamlFile = { version: 1, hosts };
  const err = validateHostsFile(file);
  if (err !== "") return { ok: false, error: err };
  return { ok: true, file };
}

function applyItemField(item: ParsedItemDraft, key: string, value: string): void {
  if (key === "name") {
    item.name = value;
  } else if (key === "url") {
    item.url = value;
  } else if (key === "canonical_url") {
    if (value !== "null" && value !== "~") {
      item.canonical_url = value;
    }
  }
}

function formatYamlScalar(value: string): string {
  if (
    value !== "" &&
    value === value.trim() &&
    !/^[-?:,\[\]{}#&*!|>'"%@`]/.test(value) &&
    !/[\x00-\x1f\x7f\n\r]/.test(value) &&
    !/:\s|:$|\s#/.test(value) &&
    value !== "null" &&
    value !== "true" &&
    value !== "false" &&
    value !== "~"
  ) {
    return value;
  }
  return JSON.stringify(value);
}

/**
 * Validate and serialize a `hosts.yaml` v1 document. Stamps `version: 1`.
 * Throws if any entry fails name, origin, or uniqueness validation.
 */
export function serializeHostsYaml(file: HostsYamlFile): string {
  const normalized: HostsYamlFile = {
    version: 1,
    hosts: file.hosts.map((h) => ({
      name: h.name,
      url: h.url,
      ...(h.canonical_url !== undefined && h.canonical_url !== ""
        ? { canonical_url: h.canonical_url }
        : {}),
    })),
  };
  const err = validateHostsFile(normalized);
  if (err !== "") {
    throw new Error(`Invalid hosts.yaml data: ${err}`);
  }
  if (normalized.hosts.length === 0) {
    return "version: 1\nhosts: []\n";
  }
  const lines = ["version: 1", "hosts:"];
  for (const h of normalized.hosts) {
    lines.push(`  - name: ${formatYamlScalar(h.name)}`);
    lines.push(`    url: ${formatYamlScalar(h.url)}`);
    if (h.canonical_url !== undefined) {
      lines.push(`    canonical_url: ${formatYamlScalar(h.canonical_url)}`);
    }
  }
  return `${lines.join("\n")}\n`;
}

function isErrnoCode(err: unknown, code: string): boolean {
  return typeof err === "object" && err !== null && "code" in err && err.code === code;
}

/**
 * Read `hosts.yaml` from disk. Missing files return `{ ok: true, file: empty,
 * missing: true }`. Unreadable, corrupt, or validation-failing files return
 * `{ ok: false, error }` without throwing or modifying the file.
 */
export function loadHostsYaml(path: string): LoadHostsYamlResult {
  let raw: string;
  try {
    raw = readFileSync(path, "utf8");
  } catch (err) {
    if (isErrnoCode(err, "ENOENT")) {
      return { ok: true, file: { version: 1, hosts: [] }, missing: true };
    }
    return {
      ok: false,
      error: `Failed to read ${path}: ${err instanceof Error ? err.message : String(err)}`,
    };
  }
  const parsed = parseHostsYaml(raw);
  if (!parsed.ok) return parsed;
  return { ok: true, file: parsed.file, missing: false };
}

/**
 * Validate and atomically write `hosts.yaml` via exclusive temp-file creation
 * (`O_CREAT|O_EXCL`, mode `0o644`) followed by `renameSync`. Unlinks any
 * leftover temp file on failure.
 */
export function saveHostsYaml(path: string, file: HostsYamlFile): void {
  const content = serializeHostsYaml(file);
  const dir = dirname(path);
  mkdirSync(dir, { recursive: true });
  const base = basename(path);
  for (let attempt = 0; attempt < TMP_WRITE_ATTEMPTS; attempt++) {
    const tmp = join(dir, `${base}.tmp-${process.pid}-${attempt}`);
    let fd: number;
    try {
      fd = openSync(tmp, constants.O_WRONLY | constants.O_CREAT | constants.O_EXCL, 0o644);
    } catch (err) {
      if (isErrnoCode(err, "EEXIST")) continue;
      throw err;
    }
    let renamed = false;
    try {
      writeFileSync(fd, content, "utf8");
      closeSync(fd);
      fd = -1;
      renameSync(tmp, path);
      renamed = true;
      return;
    } finally {
      if (fd >= 0) {
        try {
          closeSync(fd);
        } catch {
          // ignore close error on cleanup
        }
      }
      if (!renamed) {
        try {
          unlinkSync(tmp);
        } catch {
          // ignore unlink error on cleanup
        }
      }
    }
  }
  throw new Error(`Could not allocate atomic temp file for ${path}`);
}

/**
 * Read fresh from `path`, apply `fn(file)`, and write atomically only when `fn`
 * returns `true`. Aborts without touching disk if the existing file is
 * corrupt or invalid (never clobbers hand-edited broken files).
 */
export function mutateHostsYaml(
  path: string,
  fn: (file: HostsYamlFile) => boolean,
): MutateHostsYamlResult {
  const loaded = loadHostsYaml(path);
  if (!loaded.ok) return loaded;
  const working: HostsYamlFile = {
    version: 1,
    hosts: loaded.file.hosts.map((h) => ({ ...h })),
  };
  let changed: boolean;
  try {
    changed = fn(working);
  } catch (err) {
    return { ok: false, error: err instanceof Error ? err.message : String(err) };
  }
  if (!changed) {
    return { ok: true, file: working };
  }
  try {
    saveHostsYaml(path, working);
  } catch (err) {
    return { ok: false, error: err instanceof Error ? err.message : String(err) };
  }
  return { ok: true, file: working };
}
