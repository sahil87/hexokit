import { test } from 'node:test';
import assert from 'node:assert/strict';
import { clampOpenPosition, parseOpenFileArg } from '../src/open-file';

test('parseOpenFileArg validates path and optional positive line/col', () => {
  assert.deepEqual(parseOpenFileArg({ path: '/repo/src/app.ts', line: 42, col: 10 }), {
    path: '/repo/src/app.ts',
    line: 42,
    col: 10,
  });
  assert.deepEqual(parseOpenFileArg({ path: '/repo/src/app.ts' }), {
    path: '/repo/src/app.ts',
  });
  assert.deepEqual(parseOpenFileArg({ path: '/repo/src/app.ts', line: 5.9, col: 0 }), {
    path: '/repo/src/app.ts',
    line: 5,
  });
});

test('parseOpenFileArg rejects missing or empty path', () => {
  assert.throws(() => parseOpenFileArg(undefined), /non-empty path/);
  assert.throws(() => parseOpenFileArg(null), /non-empty path/);
  assert.throws(() => parseOpenFileArg({}), /non-empty path/);
  assert.throws(() => parseOpenFileArg({ path: '' }), /non-empty path/);
  assert.throws(() => parseOpenFileArg({ path: 123 }), /non-empty path/);
});

test('clampOpenPosition returns undefined when line is omitted or invalid', () => {
  assert.equal(clampOpenPosition(undefined, 10, 50, () => 20), undefined);
  assert.equal(clampOpenPosition(0, 5, 50, () => 20), undefined);
  assert.equal(clampOpenPosition(-3, 5, 50, () => 20), undefined);
});

test('clampOpenPosition converts 1-based line/col to clamped 0-based coordinates', () => {
  const lengths = [10, 25, 0];
  assert.deepEqual(
    clampOpenPosition(2, 5, lengths.length, (i) => lengths[i] ?? 0),
    { line: 1, character: 4 },
  );
  assert.deepEqual(
    clampOpenPosition(2, undefined, lengths.length, (i) => lengths[i] ?? 0),
    { line: 1, character: 0 },
  );
  // Out-of-range line and column clamp safely to document and line bounds.
  assert.deepEqual(
    clampOpenPosition(999, 999, lengths.length, (i) => lengths[i] ?? 0),
    { line: 2, character: 0 },
  );
  assert.deepEqual(
    clampOpenPosition(1, 500, lengths.length, (i) => lengths[i] ?? 0),
    { line: 0, character: 10 },
  );
});

test('clampOpenPosition handles empty documents without throwing', () => {
  assert.deepEqual(
    clampOpenPosition(10, 5, 0, () => 0),
    { line: 0, character: 0 },
  );
});
