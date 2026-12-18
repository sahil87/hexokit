import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  buildSchemaV1,
  formatDelta,
  parseGoBench,
  renderMarkdownReport,
} from "./bench-terminal-report.mjs";

const REPORT_SCRIPT = fileURLToPath(
  new URL("./bench-terminal-report.mjs", import.meta.url),
);

test("parseGoBench aggregates -count=3 samples by median and normalizes package + CPU suffix", () => {
  const sample = `
goos: linux
goarch: amd64
pkg: hexokit/internal/tmux
cpu: AMD EPYC 7B13
BenchmarkFetchSessions_SubprocessVsGlobalCmdPipe/subprocess-16      100   1500000 ns/op   12000 B/op   150 allocs/op
BenchmarkFetchSessions_SubprocessVsGlobalCmdPipe/subprocess-16      100   1200000 ns/op   10000 B/op   120 allocs/op
BenchmarkFetchSessions_SubprocessVsGlobalCmdPipe/subprocess-16      100   1800000 ns/op   14000 B/op   180 allocs/op
pkg: hexokit/internal/tmuxmux
BenchmarkStreamMuxOpenClose-8                                      500     42000 ns/op     512 B/op     9 allocs/op
BenchmarkStreamMuxOpenClose-8                                      500     40000 ns/op     512 B/op     8 allocs/op
BenchmarkStreamMuxOpenClose-8                                      500     44000 ns/op     512 B/op    10 allocs/op
PASS
`;

  const parsed = parseGoBench(sample);
  assert.equal(parsed.length, 2);
  assert.deepEqual(parsed[0], {
    pkg: "internal/tmux",
    name: "BenchmarkFetchSessions_SubprocessVsGlobalCmdPipe/subprocess",
    ns_op: 1500000,
    b_op: 12000,
    allocs_op: 150,
  });
  assert.deepEqual(parsed[1], {
    pkg: "internal/tmuxmux",
    name: "BenchmarkStreamMuxOpenClose",
    ns_op: 42000,
    b_op: 512,
    allocs_op: 9,
  });
  assert.deepEqual(parseGoBench(""), []);
});

test("formatDelta formats signed absolute + percentage deltas and handles zero baselines safely", () => {
  assert.equal(formatDelta(100, 40, 1), "-60.0 (-60.0%)");
  assert.equal(formatDelta(50, 75, 1), "+25.0 (+50.0%)");
  assert.equal(formatDelta(0, 0, 1), "0");
  assert.equal(formatDelta(0, 12.5, 1), "+12.5");
  assert.equal(formatDelta(10, 0, 1), "-10.0 (-100.0%)");
  assert.equal(formatDelta(undefined, 10, 1), "—");
  assert.equal(formatDelta(10, NaN, 1), "—");
});

test("buildSchemaV1 assembles Contract B JSON with optional degraded WAN note", () => {
  const doc = buildSchemaV1({
    browser: {
      switch_same_session_ms: { p50: 12.3, p95: 25.4, p99: 31.1, mask_rate: 0.05 },
      board_scale: [
        {
          panes: 1,
          paint_all_ms: 80,
          daemon_rss_mb: 34.2,
          attach_procs: 1,
          pty_fds: 1,
          renderer_cpu_pct: 1.5,
          webgl_count: 1,
          dom_fallback_count: 0,
        },
      ],
    },
    goText: "pkg: hexokit/internal/tmux\nBenchmarkFoo-16 10 200 ns/op 64 B/op 2 allocs/op\n",
    meta: {
      timestamp: "2026-12-18T16:30:00Z",
      label: "baseline-main",
      git_sha: "abc1234",
      tmux_version: "tmux 3.8a-hk5",
      tmux_features: ["option-notify", "no-target", "no-pty"],
      relay_mode: "auto",
      host: { os: "linux", arch: "x64", cpus: 16 },
      wan: {
        enabled: false,
        rtt_ms: 0,
        mbit: 0,
        note: "degraded: passwordless sudo/tc unavailable",
      },
    },
  });

  assert.equal(doc.schema, 1);
  assert.equal(doc.timestamp, "2026-12-18T16:30:00Z");
  assert.equal(doc.label, "baseline-main");
  assert.equal(doc.git_sha, "abc1234");
  assert.equal(doc.tmux_version, "tmux 3.8a-hk5");
  assert.deepEqual(doc.tmux_features, ["option-notify", "no-target", "no-pty"]);
  assert.equal(doc.relay_mode, "auto");
  assert.deepEqual(doc.host, { os: "linux", arch: "x64", cpus: 16 });
  assert.equal(doc.wan.enabled, false);
  assert.equal(doc.wan.note, "degraded: passwordless sudo/tc unavailable");
  assert.equal(doc.metrics.switch_same_session_ms.p50, 12.3);
  assert.equal(doc.metrics.go_bench.length, 1);
  assert.equal(doc.metrics.echo_idle_ms, undefined);
});

test("renderMarkdownReport supports single-run baseline, --compare Before/After/Delta, and partial --only snapshots", () => {
  const before = buildSchemaV1({
    browser: {
      switch_cross_session_ms: { p50: 120, p95: 200, p99: 240, mask_rate: 0.5 },
      board_scale: [
        {
          panes: 16,
          paint_all_ms: 1400,
          daemon_rss_mb: 98.4,
          attach_procs: 16,
          pty_fds: 16,
          renderer_cpu_pct: 12.0,
          webgl_count: 16,
          dom_fallback_count: 0,
        },
      ],
    },
    meta: {
      git_sha: "1111111",
      label: "legacy",
      tmux_version: "tmux 3.8a-hk5",
      tmux_features: ["option-notify"],
      relay_mode: "legacy",
      host: { os: "linux", arch: "x64", cpus: 16 },
      wan: { enabled: false, rtt_ms: 0, mbit: 0 },
    },
  });

  const after = buildSchemaV1({
    browser: {
      switch_cross_session_ms: { p50: 8, p95: 14, p99: 18, mask_rate: 0 },
      board_scale: [
        {
          panes: 16,
          paint_all_ms: 350,
          daemon_rss_mb: 52.0,
          attach_procs: 0,
          pty_fds: 0,
          renderer_cpu_pct: 6.0,
          webgl_count: 16,
          dom_fallback_count: 0,
        },
      ],
    },
    goText: "pkg: hexokit/internal/tmux\nBenchmarkFoo-16 10 100 ns/op 32 B/op 1 allocs/op\n",
    meta: {
      git_sha: "2222222",
      label: "mux",
      tmux_version: "tmux 3.8a-hk7",
      tmux_features: ["option-notify", "stream-mux"],
      relay_mode: "mux",
      host: { os: "linux", arch: "x64", cpus: 16 },
      wan: { enabled: false, rtt_ms: 0, mbit: 0 },
    },
  });

  const singleMd = renderMarkdownReport(before);
  assert.match(singleMd, /^### Terminal Benchmark \(`just bench-terminal`\)/);
  assert.match(singleMd, /\| Metric \| Value \|/);
  assert.match(singleMd, /\| Switch cross-session p50 \(ms\) \| 120\.0 \|/);
  assert.doesNotMatch(singleMd, /Echo idle/);

  const diffMd = renderMarkdownReport(after, before);
  assert.match(diffMd, /\| Metric \| Before \| After \| Delta \|/);
  assert.match(diffMd, /\| Switch cross-session p50 \(ms\) \| 120\.0 \| 8\.0 \| -112\.0 \(-93\.3%\) \|/);
  assert.match(diffMd, /\| Board 16p attach procs \| 16 \| 0 \| -16 \(-100\.0%\) \|/);
  assert.match(diffMd, /\| Go internal\/tmux BenchmarkFoo \(ns\/op\) \| — \| 100\.0 \| — \|/);
});

test("CLI saves Schema v1 JSON and compares two files cleanly", () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "rk-bench-report-test-"));
  try {
    const browserPath = path.join(tmpDir, "browser.json");
    const goPath = path.join(tmpDir, "go.txt");
    const metaPath = path.join(tmpDir, "meta.json");
    const outPath = path.join(tmpDir, "saved.json");

    fs.writeFileSync(
      browserPath,
      JSON.stringify({
        echo_idle_ms: { p50: 10, p95: 18, p99: 22 },
        echo_baseline_ms: 4,
        echo_tax_ms: 6,
      }),
    );
    fs.writeFileSync(
      goPath,
      "pkg: hexokit/internal/tmux\nBenchmarkCmd-8 100 500 ns/op 128 B/op 3 allocs/op\n",
    );
    fs.writeFileSync(
      metaPath,
      JSON.stringify({
        label: "cli-test",
        git_sha: "deadbeef",
        tmux_version: "tmux 3.8a-hk5",
        tmux_features: ["option-notify"],
        relay_mode: "auto",
        host: { os: "linux", arch: "x64", cpus: 8 },
        wan: { enabled: false, rtt_ms: 0, mbit: 0 },
      }),
    );

    const md = execFileSync(
      process.execPath,
      [
        REPORT_SCRIPT,
        "--browser",
        browserPath,
        "--go",
        goPath,
        "--meta",
        metaPath,
        "--save",
        outPath,
      ],
      { encoding: "utf8", timeout: 10_000 },
    );
    assert.match(md, /\| Echo run-kit tax \(ms\) \| 6\.0 \|/);
    const saved = JSON.parse(fs.readFileSync(outPath, "utf8"));
    assert.equal(saved.schema, 1);
    assert.equal(saved.label, "cli-test");
    assert.equal(saved.metrics.go_bench[0].ns_op, 500);

    const compareMd = execFileSync(
      process.execPath,
      [REPORT_SCRIPT, "--compare", outPath, "--after", outPath],
      { encoding: "utf8", timeout: 10_000 },
    );
    assert.match(compareMd, /\| Metric \| Before \| After \| Delta \|/);
    assert.match(compareMd, /\| Echo idle p50 \(ms\) \| 10\.0 \| 10\.0 \| 0\.0 \(0\.0%\) \|/);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});
