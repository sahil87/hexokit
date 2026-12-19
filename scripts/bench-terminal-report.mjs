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

function detectRelayFallback(requested, observed, features) {
  if (!observed || observed === "unknown") {
    return { requested, observed: observed || "unknown", fallback: false };
  }
  if (requested === "mux" && observed !== "mux") {
    return {
      requested,
      observed,
      fallback: true,
      fallback_reason: `requested mux relay but observed ${observed}`,
    };
  }
  if (requested === "legacy" && observed !== "legacy") {
    return {
      requested,
      observed,
      fallback: true,
      fallback_reason: `requested legacy relay but observed ${observed}`,
    };
  }
  if (requested === "auto" && features.includes("stream-mux") && observed === "legacy") {
    return {
      requested,
      observed,
      fallback: true,
      fallback_reason: "requested auto with stream-mux capability but observed legacy relay",
    };
  }
  return { requested, observed, fallback: false };
}

function detectEncodingFallback(requested, observed) {
  if (!observed || observed === "unknown") {
    return { requested, observed: observed || "unknown", fallback: false };
  }
  if (requested === "zstd" && observed !== "zstd") {
    return {
      requested,
      observed,
      fallback: true,
      fallback_reason: `requested zstd encoding but observed ${observed} (missing zstd hello negotiation)`,
    };
  }
  if (requested === "none" && observed !== "none") {
    return {
      requested,
      observed,
      fallback: true,
      fallback_reason: `requested uncompressed encoding (none) but observed ${observed}`,
    };
  }
  return { requested, observed, fallback: false };
}

function parseTcQdiscActive(text, port) {
  const raw = String(text ?? "");
  const hasNetem = /qdisc\s+netem\s+/.test(raw);
  let rttMs = 0;
  let mbit = 0;
  const delayMatch = /delay\s+([\d.]+)\s*(ms|us|s)\b/.exec(raw);
  if (delayMatch) {
    const val = Number(delayMatch[1]);
    const unit = delayMatch[2];
    const delayMs = unit === "us" ? val / 1000 : unit === "s" ? val * 1000 : val;
    rttMs = roundTo(delayMs * 2, 1) ?? 0;
  }
  const rateMatch = /rate\s+([\d.]+)\s*([KMG]?bit)\b/i.exec(raw);
  if (rateMatch) {
    const val = Number(rateMatch[1]);
    const unit = rateMatch[2].toLowerCase();
    if (unit === "mbit") mbit = val;
    else if (unit === "kbit") mbit = roundTo(val / 1000, 3) ?? 0;
    else if (unit === "gbit") mbit = val * 1000;
    else mbit = roundTo(val / 1e6, 3) ?? 0;
  }
  const hexPort = port > 0 ? port.toString(16).padStart(4, "0") : "";
  const hasDport =
    port > 0 &&
    (raw.includes(`dport ${port}`) ||
      new RegExp(`0000${hexPort}\\/0000ffff`, "i").test(raw));
  const hasSport =
    port > 0 &&
    (raw.includes(`sport ${port}`) ||
      new RegExp(`${hexPort}0000\\/ffff0000`, "i").test(raw));
  return { hasNetem, rttMs, mbit, hasDport, hasSport };
}

function assembleWanMetadata(wanInput, wanState) {
  const metaReq =
    wanInput.requested && typeof wanInput.requested === "object" ? wanInput.requested : null;
  const stateReq =
    wanState?.requested && typeof wanState.requested === "object" ? wanState.requested : null;
  const hasExplicitReq = Boolean(metaReq || stateReq);
  const metaReqEnabled = Boolean(metaReq?.enabled);

  const requested = {
    enabled: Boolean(metaReq?.enabled || stateReq?.enabled || wanInput.enabled),
    rtt_ms: Number(
      (metaReqEnabled ? metaReq?.rtt_ms : undefined) ??
        stateReq?.rtt_ms ??
        metaReq?.rtt_ms ??
        wanInput.rtt_ms ??
        0,
    ),
    mbit: Number(
      (metaReqEnabled ? metaReq?.mbit : undefined) ??
        stateReq?.mbit ??
        metaReq?.mbit ??
        wanInput.mbit ??
        0,
    ),
  };

  let enabled = Boolean(wanInput.enabled);
  let rttMs = Number(wanInput.rtt_ms ?? 0);
  let mbit = Number(wanInput.mbit ?? 0);
  let note = wanInput.note ? String(wanInput.note) : "";
  let observed =
    wanInput.observed && typeof wanInput.observed === "object" ? wanInput.observed : null;

  if (wanState && typeof wanState === "object") {
    const port = Number(wanState.port ?? 0);
    const parsed = parseTcQdiscActive(wanState.active, port);
    const qdiscBefore = String(wanState.before ?? "").trim();
    const qdiscActive = String(wanState.active ?? "").trim();
    const qdiscAfter = String(wanState.after ?? "").trim();

    if (requested.enabled) {
      const portMatched = port === 0 || (parsed.hasDport && parsed.hasSport);
      const rttMatched = Math.abs(parsed.rttMs - requested.rtt_ms) <= 1;
      const mbitMatched =
        requested.mbit === 0 || Math.abs(parsed.mbit - requested.mbit) <= 0.5;
      const verified = Boolean(parsed.hasNetem && portMatched && rttMatched && mbitMatched);
      observed = {
        enabled: Boolean(parsed.hasNetem && portMatched),
        rtt_ms: parsed.rttMs,
        mbit: parsed.mbit,
        port,
        verified,
        qdisc_before: qdiscBefore,
        qdisc_active: qdiscActive,
        qdisc_after: qdiscAfter,
      };
      if (!verified) {
        enabled = false;
        rttMs = 0;
        mbit = 0;
        if (!note) {
          note = `degraded: tc wan shaping verification failed on port ${port || "unknown"}`;
        }
      }
    } else {
      const foreignPortNetem = parsed.hasNetem && port > 0 && (parsed.hasDport || parsed.hasSport);
      observed = {
        enabled: Boolean(foreignPortNetem),
        rtt_ms: foreignPortNetem ? parsed.rttMs : 0,
        mbit: foreignPortNetem ? parsed.mbit : 0,
        port,
        verified: !foreignPortNetem,
        qdisc_before: qdiscBefore,
        qdisc_active: qdiscActive,
        qdisc_after: qdiscAfter,
      };
    }
  } else if (requested.enabled && !enabled && !observed) {
    observed = {
      enabled: false,
      rtt_ms: 0,
      mbit: 0,
      port: 0,
      verified: false,
    };
  }

  return {
    enabled,
    rtt_ms: rttMs,
    mbit,
    ...(hasExplicitReq || observed ? { requested } : {}),
    ...(observed ? { observed } : {}),
    ...(note ? { note } : {}),
  };
}

/**
 * Assemble a Frozen Contract B Schema v1 document from raw browser JSON, raw
 * Go benchmark text, metadata, and optional WAN shaping state.
 */
export function buildSchemaV1({ browser = null, goText = "", meta = {}, wanState = null } = {}) {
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
    "switch_traces",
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
  const wan = assembleWanMetadata(wanInput, wanState ?? meta.wan_state ?? null);

  const hostInput = meta.host && typeof meta.host === "object" ? meta.host : {};
  const host = {
    os: String(hostInput.os ?? os.platform()),
    arch: String(hostInput.arch ?? os.arch()),
    cpus: Number(hostInput.cpus ?? os.cpus().length),
  };

  const features = Array.isArray(meta.tmux_features)
    ? meta.tmux_features.map(String).filter(Boolean)
    : [];

  const relayMode = String(meta.relay_mode ?? "auto");
  const browserTransport =
    browserMetrics.transport && typeof browserMetrics.transport === "object"
      ? browserMetrics.transport
      : null;
  const observedRelay = String(
    browserTransport?.observed_relay ?? meta.observed_relay ?? "unknown",
  );
  const relay =
    meta.relay && typeof meta.relay === "object"
      ? meta.relay
      : detectRelayFallback(relayMode, observedRelay, features);

  const encRequested = String(meta.enc_mode ?? meta.encoding?.requested ?? "zstd");
  const observedEncoding = String(
    browserTransport?.observed_encoding ?? meta.observed_encoding ?? "unknown",
  );
  const encoding =
    meta.encoding && typeof meta.encoding === "object"
      ? meta.encoding
      : detectEncodingFallback(encRequested, observedEncoding);

  const hasExtendedTransport =
    Boolean(browserTransport) ||
    meta.enc_mode !== undefined ||
    meta.observed_relay !== undefined ||
    meta.observed_encoding !== undefined ||
    meta.relay !== undefined ||
    meta.encoding !== undefined;

  return {
    schema: 1,
    timestamp: String(meta.timestamp ?? new Date().toISOString().replace(/\.\d{3}Z$/, "Z")),
    label: String(meta.label ?? ""),
    git_sha: String(meta.git_sha ?? "unknown"),
    ...(meta.git_dirty !== undefined ? { git_dirty: Boolean(meta.git_dirty) } : {}),
    ...(meta.tmux_bin ? { tmux_bin: String(meta.tmux_bin) } : {}),
    ...(meta.tmux_sha256 ? { tmux_sha256: String(meta.tmux_sha256) } : {}),
    ...(meta.tmux_revision ? { tmux_revision: String(meta.tmux_revision) } : {}),
    tmux_version: String(meta.tmux_version ?? "unknown"),
    tmux_features: features,
    relay_mode: relayMode,
    ...(hasExtendedTransport ? { relay, encoding } : {}),
    ...(meta.trace_switch !== undefined ? { trace_switch: Boolean(meta.trace_switch) } : {}),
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
    const suffix = wan?.observed?.verified === false ? " [unverified]" : "";
    return wan?.note ? `off (${wan.note})${suffix}` : `off${suffix}`;
  }
  const suffix = wan?.observed?.verified === false ? " [unverified]" : "";
  return `${wan.rtt_ms}ms / ${wan.mbit}Mbps${suffix}`;
}

function formatEnvLine(prefix, doc) {
  const features =
    Array.isArray(doc.tmux_features) && doc.tmux_features.length > 0
      ? ` (\`${doc.tmux_features.join(",")}\`)`
      : "";
  const tmuxHash = doc.tmux_sha256 ? ` [${String(doc.tmux_sha256).slice(0, 12)}]` : "";
  const host = doc.host
    ? `${doc.host.os}/${doc.host.arch} (${doc.host.cpus} CPUs)`
    : "unknown";
  const labelPart = doc.label ? ` (\`${doc.label}\`)` : "";
  const dirtyPart = doc.git_dirty ? " (dirty)" : "";
  const relayPart = doc.relay
    ? `${doc.relay.requested}→${doc.relay.observed}${doc.relay.fallback ? " FALLBACK" : ""}`
    : doc.relay_mode;
  const encPart = doc.encoding
    ? ` · enc: \`${doc.encoding.requested}→${doc.encoding.observed}${doc.encoding.fallback ? " FALLBACK" : ""}\``
    : "";
  return `- **${prefix}**: \`${doc.tmux_version}\`${tmuxHash}${features} · relay: \`${relayPart}\`${encPart} · WAN: \`${formatWan(doc.wan)}\` · host: \`${host}\` · ref: \`${doc.git_sha}\`${dirtyPart}${labelPart}`;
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
    addNumRow("Switch same-session write-complete p50 (ms)", (m) => m?.switch_same_session_ms?.write_complete_ms?.p50);
    addNumRow("Switch same-session write-complete p95 (ms)", (m) => m?.switch_same_session_ms?.write_complete_ms?.p95);
    addNumRow("Switch same-session write-complete p99 (ms)", (m) => m?.switch_same_session_ms?.write_complete_ms?.p99);
    addNumRow("Switch same-session rAF-wait p50 (ms)", (m) => m?.switch_same_session_ms?.raf_wait_ms?.p50);
    addNumRow("Switch same-session rAF-wait p95 (ms)", (m) => m?.switch_same_session_ms?.raf_wait_ms?.p95);
    addNumRow("Switch same-session rAF-wait p99 (ms)", (m) => m?.switch_same_session_ms?.raf_wait_ms?.p99);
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
    addNumRow("Switch cross-session write-complete p50 (ms)", (m) => m?.switch_cross_session_ms?.write_complete_ms?.p50);
    addNumRow("Switch cross-session write-complete p95 (ms)", (m) => m?.switch_cross_session_ms?.write_complete_ms?.p95);
    addNumRow("Switch cross-session write-complete p99 (ms)", (m) => m?.switch_cross_session_ms?.write_complete_ms?.p99);
    addNumRow("Switch cross-session rAF-wait p50 (ms)", (m) => m?.switch_cross_session_ms?.raf_wait_ms?.p50);
    addNumRow("Switch cross-session rAF-wait p95 (ms)", (m) => m?.switch_cross_session_ms?.raf_wait_ms?.p95);
    addNumRow("Switch cross-session rAF-wait p99 (ms)", (m) => m?.switch_cross_session_ms?.raf_wait_ms?.p99);
  }

  if (has("switch_isolated_ms")) {
    addNumRow("Switch isolated p50 (ms)", (m) => m?.switch_isolated_ms?.p50);
    addNumRow("Switch isolated p95 (ms)", (m) => m?.switch_isolated_ms?.p95);
    addNumRow("Switch isolated p99 (ms)", (m) => m?.switch_isolated_ms?.p99);
    addNumRow("Switch isolated write-complete p50 (ms)", (m) => m?.switch_isolated_ms?.write_complete_ms?.p50);
    addNumRow("Switch isolated write-complete p95 (ms)", (m) => m?.switch_isolated_ms?.write_complete_ms?.p95);
    addNumRow("Switch isolated write-complete p99 (ms)", (m) => m?.switch_isolated_ms?.write_complete_ms?.p99);
    addNumRow("Switch isolated rAF-wait p50 (ms)", (m) => m?.switch_isolated_ms?.raf_wait_ms?.p50);
    addNumRow("Switch isolated rAF-wait p95 (ms)", (m) => m?.switch_isolated_ms?.raf_wait_ms?.p95);
    addNumRow("Switch isolated rAF-wait p99 (ms)", (m) => m?.switch_isolated_ms?.raf_wait_ms?.p99);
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

const DIST_METRIC_KEYS = [
  "switch_same_session_ms",
  "switch_cross_session_ms",
  "switch_isolated_ms",
  "echo_idle_ms",
  "echo_under_flood_ms",
];

function sortedFeatureList(doc) {
  return Array.isArray(doc?.tmux_features)
    ? [...doc.tmux_features].map(String).filter(Boolean).sort()
    : [];
}

function wanDegraded(doc) {
  if (!doc?.wan) return false;
  if (doc.wan.observed?.verified === false) return true;
  if (doc.wan.requested?.enabled && !doc.wan.enabled) return true;
  return String(doc.wan.note ?? "").toLowerCase().includes("degraded");
}

/**
 * Validate single-run integrity and pairwise comparison comparability.
 * Returns structured findings `{ code, severity: "invalid" | "warning", message }[]`.
 */
export function validateComparison(beforeDoc, afterDoc) {
  const findings = [];
  const sides = beforeDoc
    ? [
        { side: "Before", doc: beforeDoc },
        { side: "After", doc: afterDoc },
      ]
    : [{ side: "Run", doc: afterDoc }];

  for (const { side, doc } of sides) {
    if (!doc) continue;
    if (doc.git_dirty === true) {
      findings.push({
        code: "dirty_tree",
        severity: "invalid",
        message: `${side} working tree has uncommitted changes (git_dirty=true)`,
      });
    }
    if (!doc.git_sha || doc.git_sha === "unknown") {
      findings.push({
        code: "unknown_sha",
        severity: "invalid",
        message: `${side} git_sha is missing or unknown`,
      });
    }
    if (wanDegraded(doc)) {
      findings.push({
        code: "wan_mismatch",
        severity: "invalid",
        message: `${side} WAN shaping was degraded or unverified`,
      });
    }
    if (doc.relay?.fallback === true) {
      findings.push({
        code: "relay_fallback",
        severity: "invalid",
        message: `${side} relay fell back (${doc.relay.fallback_reason || `${doc.relay.requested}→${doc.relay.observed}`})`,
      });
    }
    if (doc.encoding?.fallback === true) {
      findings.push({
        code: "encoding_fallback",
        severity: "invalid",
        message: `${side} encoding fell back (${doc.encoding.fallback_reason || `${doc.encoding.requested}→${doc.encoding.observed}`})`,
      });
    }
    for (const key of DIST_METRIC_KEYS) {
      const dist = doc.metrics?.[key];
      if (dist && typeof dist.n === "number" && dist.n === 0) {
        findings.push({
          code: "missing_samples",
          severity: "invalid",
          message: `${side} metric ${key} recorded 0 samples (n=0)`,
        });
      }
    }
  }

  if (beforeDoc && afterDoc) {
    const bWan = beforeDoc.wan ?? {};
    const aWan = afterDoc.wan ?? {};
    if (
      Boolean(bWan.enabled) !== Boolean(aWan.enabled) ||
      Number(bWan.rtt_ms ?? 0) !== Number(aWan.rtt_ms ?? 0) ||
      Number(bWan.mbit ?? 0) !== Number(aWan.mbit ?? 0)
    ) {
      findings.push({
        code: "wan_mismatch",
        severity: "invalid",
        message: `WAN shaping differs between Before (${formatWan(bWan)}) and After (${formatWan(aWan)})`,
      });
    }

    const tmuxHashDiff =
      Boolean(beforeDoc.tmux_sha256 && afterDoc.tmux_sha256) &&
      beforeDoc.tmux_sha256 !== afterDoc.tmux_sha256;
    const tmuxVerDiff =
      (beforeDoc.tmux_version ?? "unknown") !== (afterDoc.tmux_version ?? "unknown");
    const bFeats = sortedFeatureList(beforeDoc).join(",");
    const aFeats = sortedFeatureList(afterDoc).join(",");
    if (tmuxHashDiff || tmuxVerDiff || bFeats !== aFeats) {
      findings.push({
        code: "tmux_mismatch",
        severity: "invalid",
        message: `tmux binary/version/features differ between Before (${beforeDoc.tmux_version}) and After (${afterDoc.tmux_version})`,
      });
    }

    const bh = beforeDoc.host ?? {};
    const ah = afterDoc.host ?? {};
    if (bh.os !== ah.os || bh.arch !== ah.arch || Number(bh.cpus ?? 0) !== Number(ah.cpus ?? 0)) {
      findings.push({
        code: "host_mismatch",
        severity: "invalid",
        message: `Host shape differs between Before (${bh.os}/${bh.arch}/${bh.cpus}) and After (${ah.os}/${ah.arch}/${ah.cpus})`,
      });
    }

    const bKeys = Object.keys(beforeDoc.metrics ?? {}).filter((k) => k !== "outliers" && k !== "switch_traces");
    const aKeys = new Set(Object.keys(afterDoc.metrics ?? {}).filter((k) => k !== "outliers" && k !== "switch_traces"));
    const overlap = bKeys.filter((k) => aKeys.has(k));
    if ((bKeys.length > 0 || aKeys.size > 0) && overlap.length === 0) {
      findings.push({
        code: "missing_samples",
        severity: "invalid",
        message: "Before and After share zero comparable metric workloads",
      });
    }
  }

  return findings;
}

const SWITCH_MEASURE_WORKLOADS = [
  { key: "switch_same_session_ms", label: "Same-session" },
  { key: "switch_cross_session_ms", label: "Cross-session (G2)" },
  { key: "switch_isolated_ms", label: "Isolated / borrowed" },
];

function formatTriple(dist) {
  if (!dist || typeof dist.p50 !== "number") return "—";
  return `${formatNum(dist.p50)} / ${formatNum(dist.p95)} / ${formatNum(dist.p99)}`;
}

function formatPair(dist) {
  if (!dist || typeof dist.p50 !== "number") return "—";
  return `${formatNum(dist.p50)} / ${formatNum(dist.p95)}`;
}

function renderSwitchSideBySide(afterMetrics = {}, beforeMetrics = null) {
  const rows = [];
  for (const { key, label } of SWITCH_MEASURE_WORKLOADS) {
    const a = afterMetrics?.[key];
    const b = beforeMetrics?.[key];
    if (!a?.write_complete_ms && !b?.write_complete_ms) continue;
    if (beforeMetrics) {
      if (b) {
        rows.push(
          `| ${label} (Before) | ${formatTriple(b.write_complete_ms)} | ${formatTriple(b)} | ${formatPair(b.raf_wait_ms)} |`,
        );
      }
      if (a) {
        rows.push(
          `| ${label} (After) | ${formatTriple(a.write_complete_ms)} | ${formatTriple(a)} | ${formatPair(a.raf_wait_ms)} |`,
        );
      }
    } else if (a) {
      rows.push(
        `| ${label} | ${formatTriple(a.write_complete_ms)} | ${formatTriple(a)} | ${formatPair(a.raf_wait_ms)} |`,
      );
    }
  }
  if (rows.length === 0) return [];
  return [
    "",
    "#### Switch Latency Measures (Click-to-Buffer vs Animation-Frame)",
    "",
    "| Workload | Click-to-Buffer p50/p95/p99 (ms) | Animation-Frame p50/p95/p99 (ms) | rAF Wait p50/p95 (ms) |",
    "|---|---:|---:|---:|",
    ...rows,
    "",
    "_Original G2 verdict uses the animation-frame click-to-target-glyph metric (`switch_cross_session_ms`, rAF-polled buffer check)._",
  ];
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
  } else if (beforeDoc) {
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

  lines.push(...renderSwitchSideBySide(afterDoc?.metrics, beforeDoc?.metrics ?? null));

  const findings = validateComparison(beforeDoc, afterDoc);
  if (findings.length > 0) {
    lines.push("", "#### Comparison Validity", "");
    for (const f of findings) {
      lines.push(`- **[${f.severity}] \`${f.code}\`**: ${f.message}`);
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
      "wan-state": { type: "string" },
      save: { type: "string" },
      compare: { type: "string" },
      after: { type: "string" },
      strict: { type: "boolean", default: false },
      help: { type: "boolean", short: "h", default: false },
    },
  });

  if (values.help) {
    process.stdout.write(
      "Usage: bench-terminal-report.mjs [--browser <file>] [--go <file>] [--meta <file>] [--wan-state <file>] [--save <out.json>] [--compare <base.json>] [--after <after.json>] [--strict]\n",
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
    const wanState = values["wan-state"] ? readJsonFile(values["wan-state"], "--wan-state") : null;
    afterDoc = buildSchemaV1({ browser, goText, meta, wanState });
  }

  if (values.save) {
    fs.mkdirSync(path.dirname(path.resolve(values.save)), { recursive: true });
    fs.writeFileSync(values.save, `${JSON.stringify(afterDoc, null, 2)}\n`);
  }

  const beforeDoc = values.compare ? readJsonFile(values.compare, "--compare") : null;
  process.stdout.write(renderMarkdownReport(afterDoc, beforeDoc));

  if (values.strict) {
    const invalid = validateComparison(beforeDoc, afterDoc).filter(
      (f) => f.severity === "invalid",
    );
    if (invalid.length > 0) {
      process.stderr.write(
        `bench-terminal-report: strict comparison failed (${invalid.map((f) => f.code).join(", ")})\n`,
      );
      process.exit(1);
    }
  }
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
