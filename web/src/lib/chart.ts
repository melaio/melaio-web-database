// US-P3.1.1, US-P3.1.2, US-P3.1.3 (spec P3): what a query result draws as — each column's kind, the chart picked for it,
// the points it draws (at most CHART_ROW_LIMIT rows, at most MAX_SERIES series) and where they go on screen. No React here:
// scripts/test-chart.mjs runs it as it is.
import type { DBChart, DBResult, DBValue } from "./types";

export type ChartType = "line" | "bar" | "area" | "pie" | "number";
/** What a chart draws: its type, the X column ("" = the row number), the Y columns and the column whose values split Y into series. Columns by name, so it can be saved with a Script. */
export interface ChartConfig { type: ChartType; x: string; y: string[]; series?: string }
export type ColKind = "time" | "num" | "text";

/** Rows drawn at most: past it the chart says it shows the first ones only. */
export const CHART_ROW_LIMIT = 10_000;
/** Series (and pie slices) at most: the smaller ones past it are drawn together as Other. */
export const MAX_SERIES = 8;
export const OTHER = "Other";

const TIME_TYPE = /date|time/i;
const NUM_TYPE = /int|numeric|decimal|float|double|real|serial|money|number/i;
/** Types that look numeric or like a time by name but aren't one value of it. */
const NOT_SCALAR = /interval|point|array|map|tuple|enum/i;
const ISO_DATE = /^\d{4}-\d{2}-\d{2}(?:[ T]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?)?(?:Z|[+-]\d{2}(?::?\d{2})?)?$/;
const DAY = 86_400_000;

/** A cell as a time (Unix ms), or null. Big numbers are ms, small ones seconds. */
export function toTime(v: DBValue): number | null {
  if (typeof v === "number") return Number.isFinite(v) ? (Math.abs(v) < 1e11 ? v * 1000 : v) : null;
  if (typeof v !== "string") return null;
  let s = v.trim();
  if (!ISO_DATE.test(s)) return null;
  if (s.length === 10) s += "T00:00"; // a date alone: local midnight, as a DateTime without a zone
  else s = s.replace(" ", "T");
  if (s.length > 16 && /[+-]\d{2}$/.test(s)) s += ":00";
  const t = Date.parse(s);
  return Number.isNaN(t) ? null : t;
}

/** A cell as a number (big integers come as text), or null. */
export function toNum(v: DBValue): number | null {
  if (typeof v === "number") return Number.isFinite(v) ? v : null;
  if (typeof v !== "string" || !v.trim()) return null;
  const n = Number(v);
  return Number.isFinite(n) ? n : null;
}

const sample = (r: DBResult, j: number, max = 50) => {
  const out: DBValue[] = [];
  for (const row of r.rows) {
    if (row[j] !== null && row[j] !== undefined) out.push(row[j]);
    if (out.length >= max) break;
  }
  return out;
};

/** Each column's kind: by its type, else (no type: SQLite expressions…) by what its first values look like. */
export function colKinds(r: DBResult): ColKind[] {
  return r.columns.map((c, j) => {
    const vs = sample(r, j);
    if (NOT_SCALAR.test(c.type)) return "text";
    if (TIME_TYPE.test(c.type)) return vs.length && vs.every((v) => toTime(v) !== null) ? "time" : "text";
    if (NUM_TYPE.test(c.type)) return "num";
    if (c.type.trim() || !vs.length) return "text";
    if (vs.every((v) => typeof v === "number" || (typeof v === "string" && toNum(v) !== null && !ISO_DATE.test(v.trim())))) return "num";
    if (vs.every((v) => typeof v === "string" && toTime(v) !== null)) return "time";
    return "text";
  });
}

/**
 * The chart a result draws as at first (US-P3.1.1): a time column → a line over it; a text column → bars by it;
 * one row → its number, big; else the first number column over the second, or bars by row.
 * undefined: nothing to chart (no rows, or no number column).
 */
export function autoChart(r: DBResult, kinds: ColKind[]): ChartConfig | undefined {
  if (!r.rows.length) return undefined;
  const num = kinds.indexOf("num");
  if (num < 0) return undefined;
  const name = (j: number) => r.columns[j].name;
  const time = kinds.indexOf("time"), text = kinds.indexOf("text");
  if (time >= 0) return { type: "line", x: name(time), y: [name(num)] };
  if (text >= 0) return { type: "bar", x: name(text), y: [name(num)] };
  if (r.rows.length === 1) return { type: "number", x: "", y: [name(num)] };
  const num2 = kinds.indexOf("num", num + 1);
  if (num2 >= 0) return { type: "line", x: name(num), y: [name(num2)] };
  return { type: "bar", x: "", y: [name(num)] };
}

/** Why the Chart button is off (its tooltip), or what it does. */
export function chartWhyNot(r: DBResult, kinds: ColKind[]): string {
  if (!r.rows.length) return "Chart — no rows to draw";
  if (!kinds.includes("num")) return "Chart — needs a numeric column; this result has none";
  return "Chart";
}

/** Whether a chart still fits a (new) result: its columns are all there, its Y columns numbers. */
export function fitsChart(cfg: ChartConfig, r: DBResult, kinds: ColKind[]): boolean {
  const j = (n: string) => r.columns.findIndex((c) => c.name === n);
  return (!cfg.x || j(cfg.x) >= 0) && cfg.y.length > 0 && cfg.y.every((n) => kinds[j(n)] === "num") && (!cfg.series || j(cfg.series) >= 0);
}

const CHART_TYPES: readonly string[] = ["line", "bar", "area", "pie", "number"];

/** A Script's saved chart (US-P3.2.1) as the Chart view takes it; undefined: none, or not one this version reads (it opens as the table). */
export function chartFromSaved(v: DBChart | null | undefined): ChartConfig | undefined {
  if (!v || typeof v !== "object" || v.version !== 1 || !CHART_TYPES.includes(v.type) || typeof v.x !== "string") return undefined;
  if (!Array.isArray(v.y) || !v.y.length || !v.y.every((s) => typeof s === "string")) return undefined;
  return { type: v.type, x: v.x, y: [...v.y], ...(typeof v.series === "string" && v.series ? { series: v.series } : {}) };
}

/** The chart a Script saves (API-DB-SCRIPT-SAVE, version 1); null: the table. */
export const chartToSaved = (c?: ChartConfig): DBChart | null =>
  c ? { version: 1, type: c.type, x: c.x, y: [...c.y], ...(c.series ? { series: c.series } : {}) } : null;

/** color: its place in the categorical palette (fixed order); other: the smaller series drawn together. */
export interface ChartSeries { name: string; values: (number | null)[]; color: number; other?: boolean }
/**
 * The points: xs (times in ms, numbers or labels, each once, in order) and each series' value at each x (rows with the
 * same x add up). total: the result's rows; cut: only the first CHART_ROW_LIMIT are drawn; folded: series drawn as Other.
 */
export interface ChartData { xKind: ColKind | "row"; xs: (number | string)[]; series: ChartSeries[]; total: number; cut: boolean; folded: number }

const seriesKey = (v: DBValue) => (v === null || v === undefined ? "NULL" : String(v));

export function chartData(r: DBResult, kinds: ColKind[], cfg: ChartConfig): ChartData {
  const col = (name?: string) => (name ? r.columns.findIndex((c) => c.name === name) : -1);
  const xi = col(cfg.x);
  const xKind: ChartData["xKind"] = xi < 0 ? "row" : kinds[xi];
  const ys = cfg.y.map((n) => col(n)).filter((j) => j >= 0 && kinds[j] === "num");
  const si = cfg.type === "line" || cfg.type === "bar" || cfg.type === "area" ? col(cfg.series) : -1;
  const total = r.rows.length, n = Math.min(total, CHART_ROW_LIMIT);
  const xOf = (row: DBValue[], i: number): number | string | null => {
    if (xKind === "row") return i + 1;
    const v = row[xi];
    return xKind === "time" ? toTime(v) : xKind === "num" ? toNum(v) : seriesKey(v);
  };
  // The series: each Y column; or, with a series column, each of its values (the first Y column), the biggest
  // MAX_SERIES - 1 by their total kept in the order first seen, the rest as Other.
  let names = ys.map((j) => r.columns[j].name);
  let slot = (_row: DBValue[]) => 0;
  let folded = 0;
  if (si >= 0 && ys.length) {
    const y = ys[0], sums = new Map<string, number>();
    for (let i = 0; i < n; i++) { const k = seriesKey(r.rows[i][si]); sums.set(k, (sums.get(k) ?? 0) + Math.abs(toNum(r.rows[i][y]) ?? 0)); }
    let kept = [...sums.keys()];
    if (kept.length > MAX_SERIES) {
      const top = new Set([...kept].sort((a, b) => sums.get(b)! - sums.get(a)!).slice(0, MAX_SERIES - 1));
      folded = kept.length - top.size;
      kept = kept.filter((k) => top.has(k));
    }
    const index = new Map(kept.map((k, s) => [k, s] as const));
    names = folded ? [...kept, OTHER] : kept;
    slot = (row) => index.get(seriesKey(row[si])) ?? kept.length;
  }
  const vals: (number | null)[][] = names.map(() => []);
  let xs: (number | string)[] = [];
  const at = new Map<number | string, number>();
  const add = (s: number, k: number, v: number | null) => { if (v !== null) vals[s][k] = (vals[s][k] ?? 0) + v; };
  for (let i = 0; i < n && names.length; i++) {
    const row = r.rows[i], x = xOf(row, i);
    if (x === null) continue;
    let k = at.get(x);
    if (k === undefined) { k = xs.length; at.set(x, k); xs.push(x); for (const v of vals) v.push(null); }
    if (si >= 0) add(slot(row), k, toNum(row[ys[0]]));
    else for (let s = 0; s < ys.length; s++) add(s, k, toNum(row[ys[s]]));
  }
  // Times and numbers go left to right whatever the query's order.
  if ((xKind === "time" || xKind === "num") && xs.some((x, k) => k > 0 && (x as number) < (xs[k - 1] as number))) {
    const ord = xs.map((_, k) => k).sort((a, b) => (xs[a] as number) - (xs[b] as number));
    xs = ord.map((k) => xs[k]);
    for (let s = 0; s < vals.length; s++) { const v = vals[s]; vals[s] = ord.map((k) => v[k]); }
  }
  return {
    xKind, xs, total, cut: total > n, folded,
    series: names.map((name, s) => ({ name, values: vals[s], color: s, ...(folded && s === names.length - 1 ? { other: true } : {}) })),
  };
}

/** A series' last value (the legend shows it), or null. */
export function lastValue(s: ChartSeries): number | null {
  for (let i = s.values.length - 1; i >= 0; i--) if (s.values[i] !== null) return s.values[i];
  return null;
}

/** The lowest and highest values of all series ([0, 1] when there are none). */
export function extent(series: ChartSeries[]): [number, number] {
  let lo = Infinity, hi = -Infinity;
  for (const s of series) for (const v of s.values) if (v !== null) { if (v < lo) lo = v; if (v > hi) hi = v; }
  return lo > hi ? [0, 1] : [lo, hi];
}

/** Round ticks (1, 2 or 5 × 10ⁿ apart) from at or below lo to at or above hi. */
export function niceTicks(lo: number, hi: number, count = 5): number[] {
  if (!(hi > lo)) { const d = Math.abs(lo) || 1; lo -= d / 2; hi += d / 2; }
  const raw = (hi - lo) / Math.max(1, count);
  const p = 10 ** Math.floor(Math.log10(raw)), f = raw / p;
  const step = (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * p;
  const start = Math.floor(lo / step) * step, end = Math.ceil(hi / step) * step;
  const out: number[] = [];
  for (let k = 0; k < 60 && start + k * step <= end + step * 1e-9; k++) out.push(+(start + k * step).toPrecision(12));
  return out;
}

const COMPACT = new Intl.NumberFormat(undefined, { notation: "compact", maximumFractionDigits: 1 });
const FULL = new Intl.NumberFormat(undefined, { maximumFractionDigits: 4 });
/** A number as the chart writes it; short: 12.3K past 10,000 (axes). */
export const fmtNum = (v: number, short = false) => (short && Math.abs(v) >= 10_000 ? COMPACT : FULL).format(v);

/** A time on an axis, as precise as the span it covers needs. */
export function timeLabel(ms: number, span: number): string {
  const d = new Date(ms);
  if (span >= 60 * DAY) return d.toLocaleDateString(undefined, { month: "short", year: "numeric" });
  if (span >= 2 * DAY) return d.toLocaleDateString(undefined, { month: "short", day: "numeric" });
  if (span >= 2 * 60_000) return d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
  return d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

/** An x in full (the tooltip, a pie slice). */
export function xLabel(x: number | string, kind: ChartData["xKind"]): string {
  if (kind === "time") { const d = new Date(x as number); return d.getHours() || d.getMinutes() || d.getSeconds() ? d.toLocaleString() : d.toLocaleDateString(); }
  if (kind === "num") return fmtNum(x as number);
  return kind === "row" ? `Row ${x}` : String(x);
}

const shortLabel = (x: number | string, kind: ChartData["xKind"], span: number) =>
  kind === "time" ? timeLabel(x as number, span) : kind === "num" ? fmtNum(x as number, true) : String(x);
const clip = (s: string, n: number) => (s.length > n ? s.slice(0, n - 1) + "…" : s);

/** The plot's margins inside the chart's box: room for the Y labels on the left and the X labels below. */
export const PAD = { l: 56, r: 16, t: 12, b: 26 };

export interface Layout {
  pw: number; ph: number; band: boolean; bw: number; base: number;
  X(k: number): number; Y(v: number): number;
  yt: number[]; xt: { at: number; label: string }[];
  /** Per series: its line (a bar chart: all its bars) and its filled area, as one path each — 10,000 points stay one element. */
  paths: { line: string; fill: string }[];
  /** The x (its index) nearest a point px from the box's left; undefined: no points. */
  nearest(px: number): number | undefined;
}

/** Where the points go in a w × h box. Bars and text X sit in equal bands; times and numbers where their value is. */
export function layout(data: ChartData, type: "line" | "bar" | "area", w: number, h: number): Layout {
  const pw = Math.max(10, w - PAD.l - PAD.r), ph = Math.max(10, h - PAD.t - PAD.b);
  const n = data.xs.length;
  let [lo, hi] = extent(data.series);
  if (type !== "line" || (lo >= 0 && lo < hi / 2)) { lo = Math.min(0, lo); hi = Math.max(0, hi); }
  const yt = niceTicks(lo, hi, Math.max(2, Math.floor(ph / 44)));
  const y0 = yt[0], y1 = yt[yt.length - 1];
  const Y = (v: number) => PAD.t + ph - ((v - y0) / (y1 - y0)) * ph;
  const band = type === "bar" || data.xKind === "text";
  const bw = pw / Math.max(1, n);
  const nums = data.xs as number[];
  const x0 = band || !n ? 0 : nums[0], x1 = band || !n ? 0 : nums[n - 1];
  const X = (k: number) => (band ? PAD.l + bw * (k + 0.5) : x1 > x0 ? PAD.l + ((nums[k] - x0) / (x1 - x0)) * pw : PAD.l + pw / 2);
  const base = Y(Math.min(Math.max(0, y0), y1));
  const f = (v: number) => v.toFixed(1);
  const each = (bw * 0.8) / Math.max(1, data.series.length), wid = Math.max(0.5, each - (each > 6 ? 2 : 0));
  const paths = data.series.map((s, si) => {
    const parts: string[] = [];
    if (type === "bar") {
      s.values.forEach((v, i) => { if (v !== null) parts.push(`M${f(PAD.l + bw * i + bw * 0.1 + si * each)},${f(base)}V${f(Y(v))}h${f(wid)}V${f(base)}Z`); });
      return { line: parts.join(""), fill: "" };
    }
    const pts: string[] = [];
    let pen = false;
    s.values.forEach((v, i) => {
      if (v === null) { pen = false; return; } // a gap in the line where there's no value
      const p = `${f(X(i))},${f(Y(v))}`;
      parts.push((pen ? "L" : "M") + p);
      pts.push(p);
      pen = true;
    });
    if (pts.length === 1) parts.push("h0"); // one point: a dot (round caps)
    const xOfPt = (p: string) => p.slice(0, p.indexOf(","));
    const fill = type === "area" && pts.length ? `M${xOfPt(pts[0])},${f(base)}L${pts.join("L")}L${xOfPt(pts[pts.length - 1])},${f(base)}Z` : "";
    return { line: parts.join(""), fill };
  });
  const span = data.xKind === "time" && n ? nums[n - 1] - nums[0] : 0;
  const fit = Math.max(1, Math.floor(pw / 90));
  const xt: { at: number; label: string }[] = [];
  if (band) {
    const step = Math.ceil(n / fit);
    for (let i = 0; i < n; i += step) xt.push({ at: X(i), label: clip(shortLabel(data.xs[i], data.xKind, span), 14) });
  } else if (x1 > x0) {
    const m = Math.min(fit, 6);
    const ticks = data.xKind === "time" ? Array.from({ length: m + 1 }, (_, i) => x0 + ((x1 - x0) * i) / m) : niceTicks(x0, x1, fit).filter((v) => v >= x0 && v <= x1);
    for (const v of ticks) xt.push({ at: PAD.l + ((v - x0) / (x1 - x0)) * pw, label: data.xKind === "time" ? timeLabel(v, span) : fmtNum(v, true) });
  } else if (n) xt.push({ at: X(0), label: clip(shortLabel(data.xs[0], data.xKind, span), 14) });
  const nearest = (px: number) => {
    if (!n) return undefined;
    if (band) return Math.min(n - 1, Math.max(0, Math.floor((px - PAD.l) / bw)));
    let a = 0, b = n - 1;
    while (a < b) { const mid = (a + b) >> 1; if (X(mid) < px) a = mid + 1; else b = mid; }
    return a > 0 && px - X(a - 1) < X(a) - px ? a - 1 : a;
  };
  return { pw, ph, band, bw, base, X, Y, yt, xt, paths, nearest };
}

export interface Slice { label: string; value: number; color: number; other?: boolean }
/** A pie's slices: the first series' values above zero, in the result's order, the biggest MAX_SERIES - 1 and Other. dropped: values at zero or below. */
export function pieSlices(data: ChartData): { slices: Slice[]; total: number; dropped: number } {
  const s = data.series[0];
  if (!s) return { slices: [], total: 0, dropped: 0 };
  const all: { label: string; value: number }[] = [];
  let dropped = 0;
  s.values.forEach((v, i) => { if (v === null) return; if (v > 0) all.push({ label: xLabel(data.xs[i], data.xKind), value: v }); else dropped++; });
  let kept = all, rest = 0;
  if (all.length > MAX_SERIES) {
    const top = new Set([...all].sort((a, b) => b.value - a.value).slice(0, MAX_SERIES - 1));
    kept = all.filter((x) => top.has(x));
    rest = all.reduce((a, x) => (top.has(x) ? a : a + x.value), 0);
  }
  const slices: Slice[] = kept.map((x, i) => ({ ...x, color: i }));
  if (rest > 0) slices.push({ label: OTHER, value: rest, color: slices.length, other: true });
  return { slices, total: slices.reduce((a, x) => a + x.value, 0), dropped };
}
