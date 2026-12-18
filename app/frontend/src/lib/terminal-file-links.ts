import type { IBufferLine, IBufferRange, ILink, ILinkProvider, Terminal } from "@xterm/xterm";

export interface ParsedFileLink {
  /** Verbatim matched token displayed/copied (e.g. `src/app.tsx:42:10`). */
  text: string;
  /** File path without `:line[:col]` or `(line[,col])` suffix (e.g. `src/app.tsx`). */
  path: string;
  /** 1-based line number when present. */
  line?: number;
  /** 1-based column number when present. */
  col?: number;
  /** 0-based inclusive start and exclusive end character offsets in the logical line. */
  startIndex: number;
  endIndex: number;
}

export interface FilePathLinkProviderOptions {
  activate: (event: MouseEvent, link: ParsedFileLink) => void;
  hover?: (event: MouseEvent, link: ParsedFileLink, range: IBufferRange) => void;
  leave?: () => void;
}

const KNOWN_EXTENSIONLESS_NAMES = new Set([
  "Makefile",
  "GNUmakefile",
  "Justfile",
  "justfile",
  "Dockerfile",
  "Containerfile",
  "Vagrantfile",
  "Rakefile",
  "Gemfile",
  "Procfile",
  "Brewfile",
  "Podfile",
  "Fastfile",
  "Caddyfile",
  "Earthfile",
  "Tiltfile",
  "BUILD",
  "WORKSPACE",
  "CODEOWNERS",
  "README",
  "LICENSE",
  "CHANGELOG",
  "CONTRIBUTING",
  "AUTHORS",
]);

const MAX_LINE_NUMBER = 10_000_000;
const MAX_COL_NUMBER = 100_000;
const MAX_PATH_LENGTH = 512;
const MAX_WRAP_CHARS = 4096;
const MAX_WRAP_ROWS = 32;

interface Span {
  start: number;
  end: number;
}

function findExcludedSpans(line: string): Span[] {
  const spans: Span[] = [];
  const patterns = [
    /[a-zA-Z][a-zA-Z0-9+.-]*:\/\/[^\s"'<>`]+/g,
    /\bmailto:[^\s"'<>`]+/gi,
    /[A-Za-z0-9._+-]+@[A-Za-z0-9._-]+:[^\s"'<>`]+/g,
    /[A-Za-z0-9._+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}/g,
  ];
  for (const re of patterns) {
    let m: RegExpExecArray | null;
    while ((m = re.exec(line)) !== null) {
      spans.push({ start: m.index, end: m.index + m[0].length });
    }
  }
  return spans;
}

function overlapsExcluded(start: number, end: number, excluded: readonly Span[]): boolean {
  for (const span of excluded) {
    if (start < span.end && span.start < end) return true;
  }
  return false;
}

function countChar(s: string, ch: string): number {
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    if (s[i] === ch) n++;
  }
  return n;
}

const TRAILING_PUNCT_RE = /[.,;:?!'"`\]}>]$/;

function trimCandidateToken(raw: string, rawStart: number): { token: string; start: number; end: number } | null {
  let start = rawStart;
  let end = rawStart + raw.length;
  let s = raw;

  while (s.length > 0 && /^['"`\[{(<=,;:]/.test(s)) {
    s = s.slice(1);
    start += 1;
  }

  // Strip `grep -n` / `rg --vimgrep` trailing `:source-text` after `:line` or `:line:col`.
  const grepMatch = /^(.+?:\d+(?::\d+)?):[^\d].*$/.exec(s);
  if (grepMatch) {
    s = grepMatch[1];
    end = start + s.length;
  }

  // Strip trailing punctuation and unbalanced `)` while keeping `(line[,col])`.
  let changed = true;
  while (changed && s.length > 0) {
    changed = false;
    if (TRAILING_PUNCT_RE.test(s)) {
      s = s.slice(0, -1);
      end -= 1;
      changed = true;
    } else if (s.endsWith(")") && countChar(s, "(") < countChar(s, ")")) {
      s = s.slice(0, -1);
      end -= 1;
      changed = true;
    }
  }

  // Handle `fn(src/app.tsx:42)` where a prefix ends with `(` before the path.
  const openParenIdx = s.indexOf("(");
  if (openParenIdx > 0 && !/^\(\d+(?:,\d+)?\)$/.test(s.slice(openParenIdx))) {
    s = s.slice(openParenIdx + 1);
    start += openParenIdx + 1;
    while (s.endsWith(")") && countChar(s, "(") < countChar(s, ")")) {
      s = s.slice(0, -1);
      end -= 1;
    }
  }

  if (s.length === 0) return null;
  return { token: s, start, end };
}

function parseLocationSuffix(token: string): { path: string; line?: number; col?: number } | null {
  const colonLineCol = /^(.+?):(\d+):(\d+)$/.exec(token);
  if (colonLineCol) {
    const line = Number.parseInt(colonLineCol[2], 10);
    const col = Number.parseInt(colonLineCol[3], 10);
    if (line >= 1 && line <= MAX_LINE_NUMBER && col >= 1 && col <= MAX_COL_NUMBER) {
      return { path: colonLineCol[1], line, col };
    }
    return null;
  }

  const colonLine = /^(.+?):(\d+)$/.exec(token);
  if (colonLine) {
    const line = Number.parseInt(colonLine[2], 10);
    if (line >= 1 && line <= MAX_LINE_NUMBER) {
      return { path: colonLine[1], line };
    }
    return null;
  }

  const parenLineCol = /^(.+?)\((\d+),(\d+)\)$/.exec(token);
  if (parenLineCol) {
    const line = Number.parseInt(parenLineCol[2], 10);
    const col = Number.parseInt(parenLineCol[3], 10);
    if (line >= 1 && line <= MAX_LINE_NUMBER && col >= 1 && col <= MAX_COL_NUMBER) {
      return { path: parenLineCol[1], line, col };
    }
    return null;
  }

  const parenLine = /^(.+?)\((\d+)\)$/.exec(token);
  if (parenLine) {
    const line = Number.parseInt(parenLine[2], 10);
    if (line >= 1 && line <= MAX_LINE_NUMBER) {
      return { path: parenLine[1], line };
    }
    return null;
  }

  return { path: token };
}

function isValidExtensionBasename(basename: string): boolean {
  const dotIdx = basename.lastIndexOf(".");
  if (dotIdx <= 0 || dotIdx === basename.length - 1) return false;
  const stem = basename.slice(0, dotIdx);
  const ext = basename.slice(dotIdx + 1);
  if (!/^[a-zA-Z0-9]{1,16}$/.test(ext) || !/[a-zA-Z]/.test(ext)) return false;
  if (stem.endsWith(".") || !/[a-zA-Z0-9_-]/.test(stem)) return false;
  return true;
}

function isValidFilePath(path: string, hasLocation: boolean): boolean {
  if (path.length < 2 || path.length > MAX_PATH_LENGTH) return false;
  if (path.startsWith("//") || path.startsWith("-") || path.endsWith("/")) return false;
  if (path.includes("://")) return false;
  if (!/[a-zA-Z]/.test(path)) return false;

  const isAbsolute = path.startsWith("/");
  const isHome = path.startsWith("~/");
  const isDotRelative = path.startsWith("./") || path.startsWith("../");
  const hasSlash = path.includes("/");

  const rawSegments = path.split("/").filter((seg) => seg.length > 0);
  if (rawSegments.length === 0) return false;

  for (let i = 0; i < rawSegments.length; i++) {
    const seg = rawSegments[i];
    if (i === 0 && isHome && seg === "~") continue;
    if (seg === "." || seg === "..") continue;
    if (!/^[A-Za-z0-9._@+-]+$/.test(seg)) return false;
  }

  const basename = rawSegments[rawSegments.length - 1];
  if (basename === "." || basename === ".." || basename === "~") return false;

  const hasValidExt = isValidExtensionBasename(basename);
  const isKnownExtensionless = KNOWN_EXTENSIONLESS_NAMES.has(basename);
  const isSlashDotfile = hasSlash && /^\.[a-zA-Z][a-zA-Z0-9._-]*$/.test(basename);

  if (hasValidExt || isKnownExtensionless || isSlashDotfile) {
    return hasSlash || hasLocation;
  }

  // Extensionless paths without known names are allowed only for rooted/explicitly
  // relative paths with an alphabetic basename (e.g. `/etc/hosts`, `~/notes`).
  if (isAbsolute) {
    return rawSegments.length >= 2 && /[a-zA-Z]/.test(basename);
  }
  if (isHome || isDotRelative) {
    return rawSegments.length >= 2 && /[a-zA-Z]/.test(basename);
  }

  return false;
}

/**
 * Split a whitespace-delimited chunk on `,` when that comma is not inside a
 * `(line,col)` suffix, and on `=` when used in `key=path` form.
 */
function splitChunkSubTokens(chunk: string, chunkStart: number): Array<{ text: string; start: number }> {
  const results: Array<{ text: string; start: number }> = [];
  let partStart = 0;

  for (let i = 0; i < chunk.length; i++) {
    const ch = chunk[i];
    if (ch === "=" || ch === ";") {
      if (i > partStart) {
        results.push({ text: chunk.slice(partStart, i), start: chunkStart + partStart });
      }
      partStart = i + 1;
    } else if (ch === ",") {
      const before = chunk.slice(partStart, i);
      const after = chunk.slice(i + 1);
      const insideParenLoc = /\(\d+$/.test(before) && /^\d+\)/.test(after);
      if (!insideParenLoc) {
        if (i > partStart) {
          results.push({ text: before, start: chunkStart + partStart });
        }
        partStart = i + 1;
      }
    }
  }
  if (partStart < chunk.length) {
    results.push({ text: chunk.slice(partStart), start: chunkStart + partStart });
  }
  return results;
}

/**
 * Scan one logical terminal line for clickable file paths with optional
 * `:line`, `:line:col`, `(line)`, or `(line,col)` suffixes. Pure and DOM-free.
 */
export function findFileLinksInLine(line: string): ParsedFileLink[] {
  if (!line) return [];
  const excluded = findExcludedSpans(line);
  const matches: ParsedFileLink[] = [];
  const chunkRe = /\S+/g;
  let chunkMatch: RegExpExecArray | null;

  while ((chunkMatch = chunkRe.exec(line)) !== null) {
    const subTokens = splitChunkSubTokens(chunkMatch[0], chunkMatch.index);
    for (const sub of subTokens) {
      const trimmed = trimCandidateToken(sub.text, sub.start);
      if (!trimmed) continue;
      if (overlapsExcluded(trimmed.start, trimmed.end, excluded)) continue;

      const parsed = parseLocationSuffix(trimmed.token);
      if (!parsed) continue;
      const hasLocation = parsed.line !== undefined;
      if (!isValidFilePath(parsed.path, hasLocation)) continue;

      matches.push({
        text: trimmed.token,
        path: parsed.path,
        ...(parsed.line !== undefined ? { line: parsed.line } : {}),
        ...(parsed.col !== undefined ? { col: parsed.col } : {}),
        startIndex: trimmed.start,
        endIndex: trimmed.end,
      });
    }
  }

  return matches;
}

interface CharCellCoord {
  /** 1-based starting column in the buffer row. */
  x: number;
  /** 1-based buffer row. */
  y: number;
  /** 1-based inclusive end column (wider by +1 for 2-cell glyphs). */
  endX: number;
}

function collectWrappedLogicalLine(
  terminal: Terminal,
  zeroBasedLine: number,
): { text: string; coords: CharCellCoord[] } | null {
  const buf = terminal.buffer.active;
  const targetLine = buf.getLine(zeroBasedLine);
  if (!targetLine) return null;

  let startIdx = zeroBasedLine;
  let charBudget = targetLine.translateToString(true).length;
  let rowCount = 1;
  while (startIdx > 0 && rowCount < MAX_WRAP_ROWS && charBudget < MAX_WRAP_CHARS) {
    const cur = buf.getLine(startIdx);
    if (!cur?.isWrapped) break;
    const prev = buf.getLine(startIdx - 1);
    if (!prev) break;
    startIdx -= 1;
    rowCount += 1;
    charBudget += prev.length;
  }

  let endIdx = zeroBasedLine;
  while (rowCount < MAX_WRAP_ROWS && charBudget < MAX_WRAP_CHARS) {
    const next = buf.getLine(endIdx + 1);
    if (!next?.isWrapped) break;
    endIdx += 1;
    rowCount += 1;
    charBudget += next.length;
  }

  const nullCell = buf.getNullCell();
  let text = "";
  const coords: CharCellCoord[] = [];

  for (let row = startIdx; row <= endIdx; row++) {
    const line: IBufferLine | undefined = buf.getLine(row);
    if (!line) break;

    const isLast = row === endIdx;
    const trimmedLen = isLast ? line.translateToString(true).length : line.length;
    let maxCol = line.length;

    // A wide glyph that didn't fit at the last column leaves an empty width-1
    // cell there and moves to column 0 of the wrapped continuation row.
    if (!isLast && maxCol > 0) {
      const lastCell = line.getCell(maxCol - 1, nullCell);
      const nextLine = buf.getLine(row + 1);
      const nextFirst = nextLine?.isWrapped ? nextLine.getCell(0, buf.getNullCell()) : undefined;
      if (lastCell && lastCell.getWidth() === 1 && lastCell.getChars() === "" && nextFirst?.getWidth() === 2) {
        maxCol -= 1;
      }
    }

    let rowChars = 0;
    for (let col = 0; col < maxCol; col++) {
      if (isLast && rowChars >= trimmedLen) break;
      const cell = line.getCell(col, nullCell);
      if (!cell) continue;
      const width = cell.getWidth();
      if (width === 0) continue;

      let chars = cell.getChars();
      if (chars === "") chars = " ";
      if (isLast && rowChars + chars.length > trimmedLen) {
        chars = chars.slice(0, trimmedLen - rowChars);
      }

      const endX = width === 2 ? Math.min(line.length, col + 2) : col + 1;
      text += chars;
      rowChars += chars.length;
      for (let k = 0; k < chars.length; k++) {
        coords.push({ x: col + 1, y: row + 1, endX });
      }
    }
  }

  return { text, coords };
}

/**
 * Create an xterm `ILinkProvider` detecting file paths across wrapped lines.
 * Register after `WebLinksAddon` so OSC 8 and bare HTTP(S) URLs retain overlap
 * precedence via xterm's `Linkifier2`.
 */
export function createFilePathLinkProvider(
  terminal: Terminal,
  options: FilePathLinkProviderOptions,
): ILinkProvider {
  return {
    provideLinks(bufferLineNumber, callback) {
      const logical = collectWrappedLogicalLine(terminal, bufferLineNumber - 1);
      if (!logical) {
        callback(undefined);
        return;
      }

      const parsed = findFileLinksInLine(logical.text);
      if (parsed.length === 0) {
        callback(undefined);
        return;
      }

      const links: ILink[] = [];
      for (const match of parsed) {
        const startCoord = logical.coords[match.startIndex];
        const endCoord = logical.coords[match.endIndex - 1];
        if (!startCoord || !endCoord) continue;
        if (startCoord.y > bufferLineNumber || endCoord.y < bufferLineNumber) continue;

        const range: IBufferRange = {
          start: { x: startCoord.x, y: startCoord.y },
          end: { x: endCoord.endX, y: endCoord.y },
        };

        links.push({
          range,
          text: match.text,
          activate: (event) => options.activate(event, match),
          hover: options.hover ? (event) => options.hover?.(event, match, range) : undefined,
          leave: options.leave,
        });
      }

      callback(links.length > 0 ? links : undefined);
    },
  };
}
