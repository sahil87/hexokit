export interface OpenFileArg {
  path: string;
  line?: number;
  col?: number;
}

export interface ClampedPosition {
  line: number;
  character: number;
}

export function parseOpenFileArg(raw: unknown): OpenFileArg {
  if (typeof raw !== 'object' || raw === null || !('path' in raw)) {
    throw new Error('rk.openFile requires an object argument with a non-empty path');
  }
  const candidate = raw as { path?: unknown; line?: unknown; col?: unknown };
  if (typeof candidate.path !== 'string' || candidate.path.length === 0) {
    throw new Error('rk.openFile requires a non-empty path string');
  }
  const line =
    typeof candidate.line === 'number' && Number.isFinite(candidate.line) && candidate.line >= 1
      ? Math.floor(candidate.line)
      : undefined;
  const col =
    typeof candidate.col === 'number' && Number.isFinite(candidate.col) && candidate.col >= 1
      ? Math.floor(candidate.col)
      : undefined;
  return {
    path: candidate.path,
    ...(line !== undefined ? { line } : {}),
    ...(col !== undefined ? { col } : {}),
  };
}

export function clampOpenPosition(
  line: number | undefined,
  col: number | undefined,
  lineCount: number,
  getLineLength: (line0: number) => number,
): ClampedPosition | undefined {
  if (line === undefined || !Number.isFinite(line) || line < 1) {
    return undefined;
  }
  const maxLine0 = Math.max(0, Math.floor(lineCount) - 1);
  const line0 = Math.min(Math.max(0, Math.floor(line) - 1), maxLine0);
  const lineLen = lineCount > 0 ? Math.max(0, getLineLength(line0)) : 0;
  const col0 =
    typeof col === 'number' && Number.isFinite(col) && col >= 1
      ? Math.min(Math.floor(col) - 1, lineLen)
      : 0;
  return { line: line0, character: col0 };
}
