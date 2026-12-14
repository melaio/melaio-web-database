// US-P3.1.1–US-P3.1.3 (spec P3): the Chart view's picks and points (src/lib/chart.ts) — the chart picked for a result
// (US-P3.1.1 AC1–AC4), two Y columns and a series column (US-P3.1.2 AC2, AC3), 10,000 rows in time and the cut past
// the limit (US-P3.1.3 AC1, AC2), and the wiring in Database.tsx.
// Run from web/: npm run test:chart  (exit 1 on a failed check)
import { readFileSync } from "node:fs";
import { performance } from "node:perf_hooks";
import { createServer } from "vite";

const vite = await createServer({
  configFile: false, logLevel: "error", appType: "custom",
  optimizeDeps: { noDiscovery: true, include: [] },
  server: { middlewareMode: true, hmr: false, ws: false, watch: null },
});
let failed = 0;
const ok = (cond, what) => { console.log(cond ? "ok  " : "FAIL", what); if (!cond) failed++; };
const text = (p) => readFileSync(new URL(p, import.meta.url), "utf8");
/** A query result: columns as [name, type], rows as they come from the server. */
const res = (columns, rows, more = false) => ({ statement: "", columns: columns.map(([name, type]) => ({ name, type })), rows, query: true, affected: -1, more, ms: 0 });

try {
  const C = await vite.ssrLoadModule("/src/lib/chart.ts");
  const pick = (r) => C.autoChart(r, C.colKinds(r));
  const data = (r, cfg) => C.chartData(r, C.colKinds(r), cfg);

  // ---------- US-P3.1.1: the chart picked ----------
  {
    const daily = res([["day", "DateTime"], ["hits", "UInt64"]], [["2026-12-02 00:00:00", "12"], ["2026-12-01 00:00:00", "10"], ["2026-12-03 00:00:00", "9"]]);
    const c = pick(daily);
    ok(c?.type === "line" && c.x === "day" && c.y.join() === "hits", "US-P3.1.1 AC1 a DateTime and a number column: a line, X day, Y hits");
    const d = data(daily, c);
    ok(d.xKind === "time" && d.xs.length === 3 && d.series[0].values.join() === "10,12,9", "AC1 one point per row, left to right in time");
    const bars = pick(res([["country", "String"], ["n", "Int64"]], [["VN", 3], ["US", 5]]));
    ok(bars?.type === "bar" && bars.x === "country" && bars.y.join() === "n", "AC2 a String and a number column: bars by country");
    const one = pick(res([["count()", "UInt64"]], [["42"]]));
    ok(one?.type === "number" && one.y.join() === "count()", "AC3 one row, one number: a big number");
    const words = res([["name", "String"], ["email", "String"]], [["a", "b"]]);
    ok(pick(words) === undefined && /numeric/.test(C.chartWhyNot(words, C.colKinds(words))), "AC4 no number column: no chart, and the tooltip says why");
    ok(pick(res([["n", "Int64"]], [])) === undefined, "AC4 no rows: no chart");
    const untyped = pick(res([["d", ""], ["v", ""]], [["2026-12-01", 1], ["2026-12-02", 2]]));
    ok(untyped?.type === "line" && untyped.x === "d", "columns without a type (SQLite expressions) are read by their values");
  }

  // ---------- US-P3.1.2: Y columns and series ----------
  {
    const two = res([["day", "Date"], ["a", "Int32"], ["b", "Float64"]], [["2026-12-01", 1, 1.5], ["2026-12-02", 2, 2.5]]);
    const d = data(two, { type: "line", x: "day", y: ["a", "b"] });
    ok(d.series.map((s) => s.name).join() === "a,b" && C.lastValue(d.series[1]) === 2.5, "US-P3.1.2 AC2 a second Y column: two series, the legend's last value 2.5");
    const rows = [];
    for (let day = 1; day <= 4; day++) for (const svc of ["web", "api", "db"]) rows.push([`2026-12-0${day}`, svc, day * 10]);
    const split = data(res([["day", "Date"], ["svc", "String"], ["n", "UInt32"]], rows), { type: "line", x: "day", y: ["n"], series: "svc" });
    ok(split.series.map((s) => s.name).join() === "web,api,db" && split.xs.length === 4 && new Set(split.series.map((s) => s.color)).size === 3, "AC3 a series column with 3 values: 3 lines in 3 colors");
    const many = [];
    for (let s = 0; s < 10; s++) many.push(["2026-12-01", `s${s}`, s + 1]);
    const fold = data(res([["day", "Date"], ["svc", "String"], ["n", "UInt32"]], many), { type: "bar", x: "day", y: ["n"], series: "svc" });
    ok(fold.series.length === 8 && fold.folded === 3 && fold.series[7].other && fold.series[7].values[0] === 1 + 2 + 3, "10 series: the 7 biggest and Other (the 3 smallest added up)");
    const sameX = data(res([["k", "String"], ["n", "Int32"]], [["a", 1], ["b", 2], ["a", 3]]), { type: "bar", x: "k", y: ["n"] });
    ok(sameX.xs.join() === "a,b" && sameX.series[0].values.join() === "4,2", "rows with the same x add up");
  }

  // ---------- US-P3.1.3: big results ----------
  {
    const start = Date.UTC(2026, 0, 1);
    const rows = Array.from({ length: 10_000 }, (_, i) => [new Date(start + i * 60_000).toISOString().slice(0, 19).replace("T", " "), String(i % 97)]);
    const big = res([["t", "DateTime"], ["v", "UInt64"]], rows);
    const t0 = performance.now();
    const kinds = C.colKinds(big), cfg = C.autoChart(big, kinds), d = C.chartData(big, kinds, cfg), g = C.layout(d, cfg.type, 1200, 400);
    const ms = performance.now() - t0;
    ok(ms < 300 && !d.cut && (g.paths[0].line.match(/L/g) ?? []).length === 9_999, `US-P3.1.3 AC1 10,000 rows: one path of 10,000 points in ${ms.toFixed(0)} ms (< 300)`);
    const more = res([["t", "DateTime"], ["v", "UInt64"]], [...rows, ...rows.slice(0, 2_000).map(([t, v]) => [t.replace("2026", "2027"), v])]);
    const cut = data(more, C.autoChart(more, C.colKinds(more)));
    ok(cut.cut && cut.total === 12_000 && cut.xs.length === C.CHART_ROW_LIMIT, "AC2 12,000 rows: the first 10,000 drawn, and the chart knows it was cut");
    ok(text("../src/components/ResultChart.tsx").includes("Drawing the first ${fmtNum(CHART_ROW_LIMIT)}"), "AC2 the Chart view says it draws only the first rows and suggests grouping them");
  }

  // ---------- The wiring ----------
  {
    const page = text("../src/screens/Database.tsx");
    ok(page.includes("<ResultChart r={r} kinds={kinds} cfg={chart ?? auto} onChange={(c) => { setChart(c); onChart?.(c); }} />") && page.includes("aria-disabled={!auto}"), "Database.tsx shows the Chart view, its button off when there's nothing to chart");
    ok(page.includes("saved={tab.chart} onChart={(c) => useDB.getState().patchTab(tab.id, { chart: c })}"), "US-P3.2.1 the query tab keeps the chart picked");
  }

  // ---------- US-P3.2.1: the chart saved with the Script ----------
  {
    const cfg = { type: "bar", x: "svc", y: ["n"], series: "env" };
    const saved = C.chartToSaved(cfg);
    ok(saved?.version === 1 && JSON.stringify(C.chartFromSaved(saved)) === JSON.stringify(cfg), "AC1 AC2 saved with version 1, read back as it was");
    ok(C.chartToSaved(undefined) === null, "the table view saves null (it reopens as the table)");
    ok([undefined, null, { version: 2, type: "line", x: "", y: ["n"] }, { version: 1, type: "radar", x: "", y: ["n"] }, { version: 1, type: "line", x: "", y: [] }].every((v) => C.chartFromSaved(v) === undefined), "AC3 no chart, or one this version doesn't read: the table, no error");
    const store = text("../src/store/db.ts");
    ok(store.includes("chart: chartToSaved(t.chart)") && store.includes("chart: chartFromSaved(s.chart)"), "⌘S saves the tab's chart, opening the Script brings it back");
  }
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);
