import { describe, it, expect, vi } from "vitest";
import type { IBufferCell, IBufferLine, IBufferRange, Terminal } from "@xterm/xterm";
import { createFilePathLinkProvider, findFileLinksInLine } from "./terminal-file-links";

describe("findFileLinksInLine", () => {
  it("matches absolute, home-relative, dot-relative, and slash-relative paths", () => {
    const line =
      "Check /etc/hosts, /usr/local/etc/foo.conf:12, ~/code/main.go:12, ./src/globals.css, ../types.ts:5:2, and app/frontend/src/app.tsx:42:10";
    expect(findFileLinksInLine(line)).toEqual([
      { text: "/etc/hosts", path: "/etc/hosts", startIndex: 6, endIndex: 16 },
      { text: "/usr/local/etc/foo.conf:12", path: "/usr/local/etc/foo.conf", line: 12, startIndex: 18, endIndex: 44 },
      { text: "~/code/main.go:12", path: "~/code/main.go", line: 12, startIndex: 46, endIndex: 63 },
      { text: "./src/globals.css", path: "./src/globals.css", startIndex: 65, endIndex: 82 },
      { text: "../types.ts:5:2", path: "../types.ts", line: 5, col: 2, startIndex: 84, endIndex: 99 },
      {
        text: "app/frontend/src/app.tsx:42:10",
        path: "app/frontend/src/app.tsx",
        line: 42,
        col: 10,
        startIndex: 105,
        endIndex: 135,
      },
    ]);
  });

  it("matches tsc (line,col) and (line) diagnostic formats", () => {
    const line = "src/app.tsx(42,10): error TS2345 at app.tsx(9)";
    expect(findFileLinksInLine(line)).toEqual([
      { text: "src/app.tsx(42,10)", path: "src/app.tsx", line: 42, col: 10, startIndex: 0, endIndex: 18 },
      { text: "app.tsx(9)", path: "app.tsx", line: 9, startIndex: 36, endIndex: 46 },
    ]);
  });

  it("matches bare filenames only with explicit line suffix and matches known extensionless names", () => {
    const line =
      "terminal-client.tsx:862 router.go:1360:4 app/backend/Makefile ./Dockerfile scripts/Justfile Makefile:10 node.js README";
    expect(findFileLinksInLine(line)).toEqual([
      { text: "terminal-client.tsx:862", path: "terminal-client.tsx", line: 862, startIndex: 0, endIndex: 23 },
      { text: "router.go:1360:4", path: "router.go", line: 1360, col: 4, startIndex: 24, endIndex: 40 },
      { text: "app/backend/Makefile", path: "app/backend/Makefile", startIndex: 41, endIndex: 61 },
      { text: "./Dockerfile", path: "./Dockerfile", startIndex: 62, endIndex: 74 },
      { text: "scripts/Justfile", path: "scripts/Justfile", startIndex: 75, endIndex: 91 },
      { text: "Makefile:10", path: "Makefile", line: 10, startIndex: 92, endIndex: 103 },
    ]);
  });

  it("matches scoped npm paths, dotfiles, and grep/ripgrep line prefixes", () => {
    const line =
      "node_modules/@xterm/xterm/package.json ./.env app/.gitignore app/foo.ts:42:const x = 1; src/bar.ts:12:3:err";
    expect(findFileLinksInLine(line)).toEqual([
      {
        text: "node_modules/@xterm/xterm/package.json",
        path: "node_modules/@xterm/xterm/package.json",
        startIndex: 0,
        endIndex: 38,
      },
      { text: "./.env", path: "./.env", startIndex: 39, endIndex: 45 },
      { text: "app/.gitignore", path: "app/.gitignore", startIndex: 46, endIndex: 60 },
      { text: "app/foo.ts:42", path: "app/foo.ts", line: 42, startIndex: 61, endIndex: 74 },
      { text: "src/bar.ts:12:3", path: "src/bar.ts", line: 12, col: 3, startIndex: 88, endIndex: 103 },
    ]);
  });

  it("strips surrounding quotes, brackets, parens, and trailing prose punctuation without breaking (line,col)", () => {
    const line =
      `"src/a.ts:10", './b.ts'; \`app/c.go:42:8\` [src/d.ts:5]: (src/e.ts:7) (src/f.ts(42,10)) <configs/g.conf>. --file=./h.json`;
    expect(findFileLinksInLine(line).map((m) => ({ text: m.text, path: m.path, line: m.line, col: m.col }))).toEqual([
      { text: "src/a.ts:10", path: "src/a.ts", line: 10, col: undefined },
      { text: "./b.ts", path: "./b.ts", line: undefined, col: undefined },
      { text: "app/c.go:42:8", path: "app/c.go", line: 42, col: 8 },
      { text: "src/d.ts:5", path: "src/d.ts", line: 5, col: undefined },
      { text: "src/e.ts:7", path: "src/e.ts", line: 7, col: undefined },
      { text: "src/f.ts(42,10)", path: "src/f.ts", line: 42, col: 10 },
      { text: "configs/g.conf", path: "configs/g.conf", line: undefined, col: undefined },
      { text: "./h.json", path: "./h.json", line: undefined, col: undefined },
    ]);
  });

  it("never matches URLs, SCP git remotes, emails, timestamps, semver, IPv4, dates, or bare branches", () => {
    const negatives = [
      "http://localhost:3000/app/foo.ts:42",
      "https://github.com/org/repo/blob/main/src/app.tsx",
      "ws://127.0.0.1:8080/ws/terminals",
      "mailto:a@b.com",
      "git@host:org/repo",
      "git@github.com:shllai/hexokit.git",
      "user@example.com",
      "12:34:56",
      "2026-12-18T10:20:30",
      "v1.2.3",
      "1.0.0",
      "127.0.0.1:3000",
      "10/20/2026",
      "1/2",
      "feat/my-branch",
      "e.g.",
      "node.js",
      "foo.ts:0",
      "//cdn.example.com/app/foo.js",
      "/a",
    ];
    for (const sample of negatives) {
      expect(findFileLinksInLine(sample), sample).toEqual([]);
    }
  });

  it("extracts a real file path appearing alongside a URL on the same line", () => {
    const line = "See https://github.com/org/repo/blob/main/src/app.tsx and app/frontend/src/app.tsx:12";
    expect(findFileLinksInLine(line)).toEqual([
      {
        text: "app/frontend/src/app.tsx:12",
        path: "app/frontend/src/app.tsx",
        line: 12,
        startIndex: 58,
        endIndex: 85,
      },
    ]);
  });
});

interface MockCellData {
  chars: string;
  width: number;
}

function makeMockTerminal(
  rows: Array<{ cells: MockCellData[]; isWrapped?: boolean; cols?: number }>,
): Terminal {
  const bufferLines: IBufferLine[] = rows.map((row) => {
    const cols = row.cols ?? row.cells.length;
    const padded: MockCellData[] = [];
    for (let i = 0; i < cols; i++) {
      padded.push(row.cells[i] ?? { chars: "", width: 1 });
    }
    return {
      isWrapped: row.isWrapped ?? false,
      length: padded.length,
      getCell(index: number, cell?: IBufferCell): IBufferCell | undefined {
        const entry = padded[index];
        if (!entry) return undefined;
        const target = (cell ?? {}) as IBufferCell;
        target.getChars = () => entry.chars;
        target.getWidth = () => entry.width;
        return target;
      },
      translateToString(trimRight?: boolean): string {
        let out = "";
        for (const c of padded) {
          if (c.width === 0) continue;
          out += c.chars === "" ? " " : c.chars;
        }
        return trimRight ? out.replace(/ +$/, "") : out;
      },
    } as unknown as IBufferLine;
  });

  return {
    buffer: {
      active: {
        getLine: (idx: number) => bufferLines[idx],
        getNullCell: () => ({ getChars: () => "", getWidth: () => 1 }) as unknown as IBufferCell,
      },
    },
  } as unknown as Terminal;
}

function asciiCells(text: string): MockCellData[] {
  return Array.from(text).map((ch) => ({ chars: ch, width: 1 }));
}

describe("createFilePathLinkProvider", () => {
  it("maps single-line matches and wide 2-cell glyphs to exact 1-based buffer coordinates", () => {
    // Line 1 (1-based): "🚀 app/foo.ts:12" where 🚀 occupies cols 1..2 (width 2 + width 0).
    const cells: MockCellData[] = [
      { chars: "🚀", width: 2 },
      { chars: "", width: 0 },
      { chars: " ", width: 1 },
      ...asciiCells("app/foo.ts:12"),
    ];
    const term = makeMockTerminal([{ cells, cols: 30 }]);
    const activate = vi.fn();
    const hover = vi.fn();
    const leave = vi.fn();
    const provider = createFilePathLinkProvider(term, { activate, hover, leave });

    let provided: ReturnType<Parameters<typeof provider.provideLinks>[1] extends (l: infer T) => void ? () => T : never>;
    provider.provideLinks(1, (links) => {
      provided = links;
    });

    expect(provided!).toHaveLength(1);
    const link = provided![0];
    expect(link.text).toBe("app/foo.ts:12");
    expect(link.range).toEqual({
      start: { x: 4, y: 1 },
      end: { x: 16, y: 1 },
    });

    const mouseEv = new MouseEvent("click");
    link.activate(mouseEv, link.text);
    expect(activate).toHaveBeenCalledWith(mouseEv, {
      text: "app/foo.ts:12",
      path: "app/foo.ts",
      line: 12,
      startIndex: 3,
      endIndex: 16,
    });

    link.hover?.(mouseEv, link.text);
    expect(hover).toHaveBeenCalledWith(
      mouseEv,
      { text: "app/foo.ts:12", path: "app/foo.ts", line: 12, startIndex: 3, endIndex: 16 },
      link.range,
    );

    link.leave?.(mouseEv, link.text);
    expect(leave).toHaveBeenCalled();
  });

  it("stitches wrapped buffer lines and reports spanning ranges for both rows", () => {
    // 20-col terminal:
    // Row 0: "See app/frontend/src" (20 chars)
    // Row 1 (isWrapped): "/app.tsx:42:10 ok" (17 chars)
    const term = makeMockTerminal([
      { cells: asciiCells("See app/frontend/src"), cols: 20 },
      { cells: asciiCells("/app.tsx:42:10 ok"), isWrapped: true, cols: 20 },
    ]);
    const provider = createFilePathLinkProvider(term, { activate: vi.fn() });

    const expectedRange: IBufferRange = {
      start: { x: 5, y: 1 },
      end: { x: 14, y: 2 },
    };

    for (const rowNum of [1, 2]) {
      let linksOut: unknown;
      provider.provideLinks(rowNum, (links) => {
        linksOut = links;
      });
      expect(linksOut).toHaveLength(1);
      const first = (linksOut as Array<{ text: string; range: IBufferRange }>)[0];
      expect(first.text).toBe("app/frontend/src/app.tsx:42:10");
      expect(first.range).toEqual(expectedRange);
    }
  });

  it("preserves trailing spaces at the end of an intermediate wrapped row", () => {
    // 10-col terminal:
    // Row 0: "see       " (word + 7 spaces, wrapped)
    // Row 1 (isWrapped): "src/a.ts"
    const term = makeMockTerminal([
      { cells: asciiCells("see       "), cols: 10 },
      { cells: asciiCells("src/a.ts"), isWrapped: true, cols: 10 },
    ]);
    const provider = createFilePathLinkProvider(term, { activate: vi.fn() });
    let linksOut: Array<{ text: string; range: IBufferRange }> | undefined;
    provider.provideLinks(2, (links) => {
      linksOut = links;
    });
    expect(linksOut).toHaveLength(1);
    expect(linksOut![0].text).toBe("src/a.ts");
    expect(linksOut![0].range).toEqual({
      start: { x: 1, y: 2 },
      end: { x: 8, y: 2 },
    });
  });
});
