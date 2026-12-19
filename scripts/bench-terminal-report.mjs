#!/usr/bin/env node
/**
 * Schema v1 JSON assembler and Markdown PR-body formatter for `just bench-terminal`.
 * Zero external dependencies — runs under stock Node ESM.
 */
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { parseArgs } from "node:util";

const BENCH_LINE_RE = /^(Benchmark\S+)\s+(\d+)\s+(.+)$/;
const PKG_LINE_RE = /^pkg:\s*(\S+)/;
const NS_OP_RE = /([\d.]+)\s+ns\/op/;
const B_OP_RE = /([\d.]+)\s+B\/op/;
const ALLOCS_OP_RE = /([\d.]+)\s+allocs\/op/;
const CPU_SUFFIX_RE = /-\d+$/;

function roundTo(value, decimals = 2) {
  if (!Number.isFinite(value)) return null;
  const factor = 10 ** decimals;
  return Math.round(value * factor) / factor;
}

export function median(values) {
  const valid = values.filter((v) => typeof v === "number" && Number.isFinite(v));
  if (valid.length === 0) return 0;
  const sorted = [...valid].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  if (sorted.length % 2 === 1) return sorted[mid];
  return (sorted[mid - 1] + sorted[mid]) / 2;
}

/**
 * Parse `go test -bench=. -benchmem [-count=N]` stdout into aggregated median
 * entries `{ pkg, name, ns_op, b_op, allocs_op }`.
 */
export function parseGoBench(text) {
  if (!text || typeof text !== "string") return [];
  let currentPkg = "";
  const grouped = new Map();

  for (const rawLine of text.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    const pkgMatch = PKG_LINE_RE.exec(line);
    if (pkgMatch) {
      currentPkg = pkgMatch[1].replace(/^hexokit\//, "");
      continue;
    }
    const benchMatch = BENCH_LINE_RE.exec(line);
    if (!benchMatch) continue;

    const rawName = benchMatch[1];
    const name = rawName.replace(CPU_SUFFIX_RE, "");
    const metricsStr = benchMatch[3];

    const nsMatch = NS_OP_RE.exec(metricsStr);
    const bMatch = B_OP_RE.exec(metricsStr);
    const allocsMatch = ALLOCS_OP_RE.exec(metricsStr);

    const nsOp = nsMatch ? Number(nsMatch[1]) : 0;
    const bOp = bMatch ? Number(bMatch[1]) : 0;
    const allocsOp = allocsMatch ? Number(allocsMatch[1]) : 0;

    const key = `${currentPkg}\0${name}`;
    let entry = grouped.get(key);
    if (!entry) {
      entry = { pkg: currentPkg, name, ns: [], b: [], allocs: [] };
      grouped.set(key, entry);
    }
    entry.ns.push(nsOp);
    entry.b.push(bOp);
    entry.allocs.push(allocsOp);
  }

  return [...grouped.values()].map((g) => ({
    pkg: g.pkg,
    name: g.name,
    ns_op: roundTo(median(g.ns), 2) ?? 0,
    b_op: roundTo(median(g.b), 0) ?? 0,
    allocs_op: roundTo(median(g.allocs), 0) ?? 0,
  }));
}

/**
 * Assemble a Frozen Contract B Schema v1 document from raw browser JSON, raw
 * Go benchmark text, and metadata.
 */
export function buildSchemaV1({ browser = null, goText = "", meta = {} } = {}) {
  const browserMetrics =
    browser && typeof browser === "object"
      ? browser.metrics && typeof browser.metrics === "object"
        ? browser.metrics
        : browser
      : {};

  const metrics = {};
  const knownKeys = [
    "switch_same_session_ms",
    "switch_cross_session_ms",
    "switch_isolated_ms",
    "outliers",
    "echo_idle_ms",
    "echo_baseline_ms",
    "echo_tax_ms",
    "echo_under_flood_ms",
    "flood_cat_20mb",
    "flood_tui_5s",
    "board_scale",
  ];
  for (const key of knownKeys) {
    if (browserMetrics[key] !== undefined && browserMetrics[key] !== null) {
      if (
        key === "outliers" &&
        (!Array.isArray(browserMetrics[key]) || browserMetrics[key].length === 0)
      ) {
        continue;
      }
      metrics[key] = browserMetrics[key];
    }
  }

  const goBench = parseGoBench(goText);
  if (goBench.length > 0) {
    metrics.go_bench = goBench;
  } else if (Array.isArray(browserMetrics.go_bench)) {
    metrics.go_bench = browserMetrics.go_bench;
  }

  const wanInput = meta.wan && typeof meta.wan === "object" ? meta.wan : {};
  const wan = {
    enabled: Boolean(wanInput.enabled),
    rtt_ms: Number(wanInput.rtt_ms ?? 0),
    mbit: Number(wanInput.mbit ?? 0),
    ...(wanInput.note ? { note: String(wanInput.note) } : {}),
  };

  const hostInput = meta.host && typeof meta.host === "object" ? meta.host : {};
  const host = {
    os: String(hostInput.os ?? os.platform()),
    arch: String(hostInput.arch ?? os.arch()),
    cpus: Number(hostInput.cpus ?? os.cpus().length),
  };

  const features = Array.isArray(meta.tmux_features)
    ? meta.tmux_features.map(String).filter(Boolean)
    : [];

  return {
    schema: 1,
    timestamp: String(meta.timestamp ?? new Date().toISOString().replace(/\.\d{3}Z$/, "Z")),
    label: String(meta.label ?? ""),
    git_sha: String(meta.git_sha ?? "unknown"),
    tmux_version: String(meta.tmux_version ?? "unknown"),
    tmux_features: features,
    relay_mode: String(meta.relay_mode ?? "auto"),
    host,
    wan,
    metrics,
  };
}

export function formatNum(value, decimals = 1) {
  if (typeof value !== "number" || !Number.isFinite(value)) return "—";
  if (decimals === 0) return String(Math.round(value));
  return value.toFixed(decimals);
}

export function formatDelta(before, after, decimals = 1) {
  if (
    typeof before !== "number" ||
    !Number.isFinite(before) ||
    typeof after !== "number" ||
    !Number.isFinite(after)
  ) {
    return "—";
  }
  const diff = after - before;
  const sign = diff > 0 ? "+" : diff < 0 ? "-" : "";
  const absFormatted = formatNum(Math.abs(diff), decimals);
  if (before === 0) {
    if (diff === 0) return "0";
    return `${sign}${absFormatted}`;
  }
  const pct = (diff / before) * 100;
  const pctSign = pct > 0 ? "+" : pct < 0 ? "-" : "";
  return `${sign}${absFormatted} (${pctSign}${Math.abs(pct).toFixed(1)}%)`;
}

function formatWan(wan) {
  if (!wan || !wan.enabled) {
    return wan?.note ? `off (${wan.note})` : "off";
  }
  return `${wan.rtt_ms}ms / ${wan.mbit}Mbps`;
}

function formatEnvLine(prefix, doc) {
  const features =
    Array.isArray(doc.tmux_features) && doc.tmux_features.length > 0
      ? ` (\`${doc.tmux_features.join(",")}\`)`
      : "";
  const host = doc.host
    ? `${doc.host.os}/${doc.host.arch} (${doc.host.cpus} CPUs)`
    : "unknown";
  const labelPart = doc.label ? ` (\`${doc.label}\`)` : "";
  return `- **${prefix}**: \`${doc.tmux_version}\`${features} · relay: \`${doc.relay_mode}\` · WAN: \`${formatWan(doc.wan)}\` · host: \`${host}\` · ref: \`${doc.git_sha}\`${labelPart}`;
}

function collectMetricRows(afterMetrics = {}, beforeMetrics = null) {
  const rows = [];
  const has = (k) =>
    afterMetrics[k] !== undefined || (beforeMetrics && beforeMetrics[k] !== undefined);
  const addNumRow = (label, getVal, decimals = 1) => {
    const a = getVal(afterMetrics);
    const b = beforeMetrics ? getVal(beforeMetrics) : undefined;
    if (a === undefined && b === undefined) return;
    rows.push({
      label,
      before: formatNum(b, decimals),
      after: formatNum(a, decimals),
      delta: formatDelta(b, a, decimals),
    });
  };

  if (has("switch_same_session_ms")) {
    addNumRow("Switch same-session p50 (ms)", (m) => m?.switch_same_session_ms?.p50);
    addNumRow("Switch same-session p95 (ms)", (m) => m?.switch_same_session_ms?.p95);
    addNumRow("Switch same-session p99 (ms)", (m) => m?.switch_same_session_ms?.p99);
    addNumRow(
      "Switch same-session mask rate (%)",
      (m) =>
        typeof m?.switch_same_session_ms?.mask_rate === "number"
          ? m.switch_same_session_ms.mask_rate * 100
          : undefined,
    );
  }

  if (has("switch_cross_session_ms")) {
    addNumRow("Switch cross-session p50 (ms)", (m) => m?.switch_cross_session_ms?.p50);
    addNumRow("Switch cross-session p95 (ms)", (m) => m?.switch_cross_session_ms?.p95);
    addNumRow("Switch cross-session p99 (ms)", (m) => m?.switch_cross_session_ms?.p99);
    addNumRow(
      "Switch cross-session mask rate (%)",
      (m) =>
        typeof m?.switch_cross_session_ms?.mask_rate === "number"
          ? m.switch_cross_session_ms.mask_rate * 100
          : undefined,
    );
  }

  if (has("switch_isolated_ms")) {
    addNumRow("Switch isolated p50 (ms)", (m) => m?.switch_isolated_ms?.p50);
    addNumRow("Switch isolated p95 (ms)", (m) => m?.switch_isolated_ms?.p95);
    addNumRow("Switch isolated p99 (ms)", (m) => m?.switch_isolated_ms?.p99);
  }

  if (has("echo_idle_ms") || has("echo_baseline_ms") || has("echo_tax_ms")) {
    addNumRow("Echo idle p50 (ms)", (m) => m?.echo_idle_ms?.p50);
    addNumRow("Echo idle p95 (ms)", (m) => m?.echo_idle_ms?.p95);
    addNumRow("Echo idle p99 (ms)", (m) => m?.echo_idle_ms?.p99);
    addNumRow("Echo baseline tmux p50 (ms)", (m) => m?.echo_baseline_ms);
    addNumRow("Echo run-kit tax (ms)", (m) => m?.echo_tax_ms);
  }

  if (has("echo_under_flood_ms")) {
    addNumRow("Echo under flood p50 (ms)", (m) => m?.echo_under_flood_ms?.p50);
    addNumRow("Echo under flood p95 (ms)", (m) => m?.echo_under_flood_ms?.p95);
    addNumRow("Echo under flood p99 (ms)", (m) => m?.echo_under_flood_ms?.p99);
  }

  if (has("flood_cat_20mb")) {
    addNumRow("Flood 20 MB cat wall (ms)", (m) => m?.flood_cat_20mb?.wall_ms, 0);
    addNumRow("Flood 20 MB cat WS (KB)", (m) => m?.flood_cat_20mb?.ws_kb, 1);
    addNumRow("Flood 20 MB cat long tasks", (m) => m?.flood_cat_20mb?.long_tasks, 0);
    addNumRow("Flood 20 MB cat rAF p99 (ms)", (m) => m?.flood_cat_20mb?.raf_p99_ms, 1);
    addNumRow("Flood 20 MB cat daemon CPU (%)", (m) => m?.flood_cat_20mb?.daemon_cpu_pct, 1);
    addNumRow("Flood 20 MB cat tmux CPU (%)", (m) => m?.flood_cat_20mb?.tmux_cpu_pct, 1);
  }

  if (has("flood_tui_5s")) {
    addNumRow("Flood 5s 60fps TUI WS (KB)", (m) => m?.flood_tui_5s?.ws_kb, 1);
    addNumRow("Flood 5s 60fps TUI WS (msg/s)", (m) => m?.flood_tui_5s?.ws_msg_per_sec, 1);
    addNumRow("Flood 5s 60fps TUI renderer CPU (%)", (m) => m?.flood_tui_5s?.renderer_cpu_pct, 1);
    addNumRow("Flood 5s 60fps TUI main thread (%)", (m) => m?.flood_tui_5s?.main_thread_pct, 1);
    addNumRow("Flood 5s 60fps TUI long tasks", (m) => m?.flood_tui_5s?.long_tasks, 0);
    addNumRow("Flood 5s 60fps TUI rAF p99 (ms)", (m) => m?.flood_tui_5s?.raf_p99_ms, 1);
  }

  if (has("board_scale")) {
    const afterBoard = new Map((afterMetrics.board_scale ?? []).map((b) => [b.panes, b]));
    const beforeBoard = new Map((beforeMetrics?.board_scale ?? []).map((b) => [b.panes, b]));
    const paneCounts = [...new Set([...afterBoard.keys(), ...beforeBoard.keys()])].sort(
      (a, b) => a - b,
    );
    for (const panes of paneCounts) {
      const a = afterBoard.get(panes);
      const b = beforeBoard.get(panes);
      const getA = (fn) => (a ? fn(a) : undefined);
      const getB = (fn) => (b ? fn(b) : undefined);
      const pushBoard = (suffix, fn, decimals = 1) => {
        const av = getA(fn);
        const bv = beforeMetrics ? getB(fn) : undefined;
        rows.push({
          label: `Board ${panes}p ${suffix}`,
          before: formatNum(bv, decimals),
          after: formatNum(av, decimals),
          delta: formatDelta(bv, av, decimals),
        });
      };
      pushBoard("paint-all (ms)", (x) => x.paint_all_ms, 0);
      pushBoard("daemon RSS (MB)", (x) => x.daemon_rss_mb, 1);
      pushBoard("attach procs", (x) => x.attach_procs, 0);
      pushBoard("PTY FDs", (x) => x.pty_fds, 0);
      pushBoard("renderer CPU (%)", (x) => x.renderer_cpu_pct, 1);
      if (
        typeof a?.ws_msg_per_sec === "number" ||
        typeof b?.ws_msg_per_sec === "number"
      ) {
        pushBoard("WS (msg/s)", (x) => x.ws_msg_per_sec, 1);
      }
      if (
        typeof a?.ws_kb_per_sec === "number" ||
        typeof b?.ws_kb_per_sec === "number"
      ) {
        pushBoard("WS (KB/s)", (x) => x.ws_kb_per_sec, 1);
      }
      const fmtRenderers = (x) =>
        x && typeof x.webgl_count === "number" && typeof x.dom_fallback_count === "number"
          ? `${x.webgl_count} / ${x.dom_fallback_count}`
          : "—";
      rows.push({
        label: `Board ${panes}p WebGL / DOM`,
        before: fmtRenderers(b),
        after: fmtRenderers(a),
        delta: "—",
      });
    }
  }

  if (has("go_bench")) {
    const afterGo = new Map(
      (afterMetrics.go_bench ?? []).map((g) => [`${g.pkg}\0${g.name}`, g]),
    );
    const beforeGo = new Map(
      (beforeMetrics?.go_bench ?? []).map((g) => [`${g.pkg}\0${g.name}`, g]),
    );
    const keys = [...new Set([...afterGo.keys(), ...beforeGo.keys()])];
    for (const key of keys) {
      const a = afterGo.get(key);
      const b = beforeGo.get(key);
      const ref = a ?? b;
      const prefix = ref.pkg ? `Go ${ref.pkg} ${ref.name}` : `Go ${ref.name}`;
      rows.push({
        label: `${prefix} (ns/op)`,
        before: formatNum(b?.ns_op, 1),
        after: formatNum(a?.ns_op, 1),
        delta: formatDelta(b?.ns_op, a?.ns_op, 1),
      });
      rows.push({
        label: `${prefix} (allocs/op)`,
        before: formatNum(b?.allocs_op, 0),
        after: formatNum(a?.allocs_op, 0),
        delta: formatDelta(b?.allocs_op, a?.allocs_op, 0),
      });
    }
  }

  return rows;
}

/**
 * Render a paste-ready PR-body Markdown block. When `beforeDoc` is provided,
 * renders `Metric | Before | After | Delta`; otherwise `Metric | Value`.
 */
export function renderMarkdownReport(afterDoc, beforeDoc = null) {
  const lines = ["### Terminal Benchmark (`just bench-terminal`)", ""];
  if (beforeDoc) {
    lines.push(formatEnvLine("Before", beforeDoc));
    lines.push(formatEnvLine("After", afterDoc));
  } else {
    lines.push(formatEnvLine("Environment", afterDoc));
  }
  lines.push("");

  const rows = collectMetricRows(afterDoc?.metrics, beforeDoc?.metrics ?? null);
  if (rows.length === 0) {
    lines.push("_No metrics recorded._");
    return `${lines.join("\n")}\n`;
  }

  if (beforeDoc) {
    lines.push("| Metric | Before | After | Delta |");
    lines.push("|---|---:|---:|---:|");
    for (const r of rows) {
      lines.push(`| ${r.label} | ${r.before} | ${r.after} | ${r.delta} |`);
    }
  } else {
    lines.push("| Metric | Value |");
    lines.push("|---|---:|");
    for (const r of rows) {
      lines.push(`| ${r.label} | ${r.after} |`);
    }
  }
  return `${lines.join("\n")}\n`;
}

function readJsonFile(filePath, label) {
  let raw;
  try {
    raw = fs.readFileSync(filePath, "utf8");
  } catch (err) {
    throw new Error(`failed to read ${label} (${filePath}): ${err.message}`);
  }
  try {
    return JSON.parse(raw);
  } catch (err) {
    throw new Error(`invalid JSON in ${label} (${filePath}): ${err.message}`);
  }
}

function main() {
  const { values } = parseArgs({
    args: process.argv.slice(2),
    strict: true,
    options: {
      browser: { type: "string" },
      go: { type: "string" },
      meta: { type: "string" },
      save: { type: "string" },
      compare: { type: "string" },
      after: { type: "string" },
      help: { type: "boolean", short: "h", default: false },
    },
  });

  if (values.help) {
    process.stdout.write(
      "Usage: bench-terminal-report.mjs [--browser <file>] [--go <file>] [--meta <file>] [--save <out.json>] [--compare <base.json>] [--after <after.json>]\n",
    );
    return;
  }

  let afterDoc;
  if (values.after) {
    afterDoc = readJsonFile(values.after, "--after");
  } else {
    const browser = values.browser ? readJsonFile(values.browser, "--browser") : null;
    const goText = values.go ? fs.readFileSync(values.go, "utf8") : "";
    const meta = values.meta ? readJsonFile(values.meta, "--meta") : {};
    afterDoc = buildSchemaV1({ browser, goText, meta });
  }

  if (values.save) {
    fs.mkdirSync(path.dirname(path.resolve(values.save)), { recursive: true });
    fs.writeFileSync(values.save, `${JSON.stringify(afterDoc, null, 2)}\n`);
  }

  const beforeDoc = values.compare ? readJsonFile(values.compare, "--compare") : null;
  process.stdout.write(renderMarkdownReport(afterDoc, beforeDoc));
}

const isEntrypoint =
  process.argv[1] &&
  import.meta.url === pathToFileURL(fs.realpathSync(process.argv[1])).href;

if (isEntrypoint) {
  try {
    main();
  } catch (err) {
    process.stderr.write(`bench-terminal-report: ${err.message}\n`);
    process.exit(1);
  }
}
