// US-P3.1.1, US-P3.1.2, US-P3.1.3 (spec P3): a query's result as a line, bar, area or pie chart, or one big number —
// drawn here in SVG (no chart library), from the rows already loaded: changing the chart never runs the query again.
import "../styles/chart.css";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { MultiSelect, Select, type SelectOption } from "./Select";
import { Seg } from "./Seg";
import type { DBResult } from "../lib/types";
import { CHART_ROW_LIMIT, PAD, chartData, fmtNum, lastValue, layout, pieSlices, toNum, xLabel, type ChartConfig, type ChartData, type ChartType, type ColKind } from "../lib/chart";

const TYPES: { v: ChartType; label: string; title: string }[] = [
  { v: "line", label: "Line", title: "A line per series — a trend over time" },
  { v: "bar", label: "Bar", title: "Bars side by side — compare categories" },
  { v: "area", label: "Area", title: "A line with the area under it filled" },
  { v: "pie", label: "Pie", title: "Shares of the first Y column — up to 8 slices" },
  { v: "number", label: "Number", title: "The first row's first Y value, big" },
];
const KIND: Record<ColKind, string> = { time: "time", num: "number", text: "text" };
/** A series' color: the categorical palette in its fixed order (chart.css), gray for Other. */
const paint = (s: { color: number; other?: boolean }) => (s.other ? "var(--viz-other)" : `var(--viz-${(s.color % 8) + 1})`);

/** bare: no toolbar (a dashboard tile shows the chart its Script was saved with). */
export function ResultChart({ r, kinds, cfg, onChange, bare }: { r: DBResult; kinds: ColKind[]; cfg: ChartConfig; onChange(c: ChartConfig): void; bare?: boolean }) {
  const data = useMemo(() => chartData(r, kinds, cfg), [r, kinds, cfg]);
  const plot = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  useEffect(() => {
    const el = plot.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setSize({ w: Math.floor(e.contentRect.width), h: Math.floor(e.contentRect.height) }));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const cols = r.columns.map((c, j) => ({ name: c.name, kind: kinds[j] }));
  const nums = cols.filter((c) => c.kind === "num").map((c) => c.name);
  const xOpts: SelectOption[] = [{ value: "", label: "Row number" }, ...cols.map((c) => ({ value: c.name, label: c.name, hint: KIND[c.kind] }))];
  const yOpts: SelectOption[] = nums.filter((n) => n !== cfg.x).map((n) => ({ value: n, label: n }));
  const sOpts: SelectOption[] = [{ value: "", label: "None" }, ...cols.filter((c) => c.name !== cfg.x && !cfg.y.includes(c.name)).map((c) => ({ value: c.name, label: c.name, hint: KIND[c.kind] }))];
  const cartesian = cfg.type === "line" || cfg.type === "bar" || cfg.type === "area";
  const set = (p: Partial<ChartConfig>) => onChange({ ...cfg, ...p });
  const setX = (x: string) => {
    const y = cfg.y.filter((n) => n !== x), other = nums.find((n) => n !== x);
    set({ x, y: y.length ? y : other ? [other] : cfg.y, series: cfg.series === x ? undefined : cfg.series });
  };
  // A series column splits one Y column; several Y columns are the series already.
  const setY = (y: string[]) => { const v = y.filter(Boolean); if (v.length) set({ y: v, series: v.length > 1 ? undefined : cfg.series }); };
  const setSeries = (s: string) => set({ series: s || undefined, y: s ? cfg.y.slice(0, 1) : cfg.y });

  const notes: string[] = [];
  if (data.cut) notes.push(`Drawing the first ${fmtNum(CHART_ROW_LIMIT)} of ${fmtNum(data.total)} rows — group them in the query (by a time bucket or a category) to chart them all.`);
  else if (r.more) notes.push(`The result stops at ${fmtNum(r.rows.length)} rows, so the chart shows those only — group the rows in the query to chart them all.`);
  if (cartesian && data.folded) notes.push(`${data.folded} smaller series are drawn together as Other.`);

  const empty = !cfg.y.some((n) => nums.includes(n)) ? "Pick a number column for Y."
    : cfg.type !== "number" && !data.xs.length ? `No row has a value in ${cfg.x || "X"} to draw.` : undefined;
  const { w, h } = size;
  let body: ReactNode = null;
  if (empty) body = <div className="dbx-empty">{empty}</div>;
  else if (w > 0 && h > 0) body = cfg.type === "number" ? <BigNumber r={r} col={cfg.y[0]} />
    : cfg.type === "pie" ? <Pie data={data} w={w} h={h} />
    : <Cartesian data={data} type={cfg.type} w={w} h={h} />;
  return (
    <div className="dbc-view">
      {!bare && <div className="dbc-bar">
        <Seg value={cfg.type} options={TYPES} onChange={(type) => set({ type })} />
        {cfg.type !== "number" && <div className="dbc-f"><span>X</span><Select sm value={cfg.x} options={xOpts} onChange={setX} ariaLabel="X axis column" /></div>}
        <div className="dbc-f"><span>{cfg.type === "pie" || cfg.type === "number" ? "Value" : "Y"}</span><MultiSelect sm values={cfg.y} options={yOpts} onChange={setY} ariaLabel="Y columns" placeholder="Pick a number column" /></div>
        {cartesian && <div className="dbc-f"><span>Series</span><Select sm value={cfg.series ?? ""} options={sOpts} onChange={setSeries} ariaLabel="One series per value of" /></div>}
      </div>}
      {notes.map((t) => <div key={t} className="dbc-note">{t}</div>)}
      {cartesian && !empty && data.series.length > 1 && (
        <div className="dbc-leg">{data.series.map((s, si) => { const v = lastValue(s); return <span key={si}><i style={{ background: paint(s) }} />{s.name}<b>{v === null ? "—" : fmtNum(v)}</b></span>; })}</div>
      )}
      <div className="dbc-plot" ref={plot}>{body}</div>
    </div>
  );
}

/** Line, bar or area: Y ticks and grid, X labels, a crosshair (bars: the band) and a tooltip on hover. */
function Cartesian({ data, type, w, h }: { data: ChartData; type: "line" | "bar" | "area"; w: number; h: number }) {
  const g = useMemo(() => layout(data, type, w, h), [data, type, w, h]);
  const [hover, setHover] = useState<number>();
  useEffect(() => setHover(undefined), [data]);
  const anchor = (x: number) => (x - PAD.l < 30 ? "start" : w - PAD.r - x < 30 ? "end" : "middle");
  const hx = hover === undefined ? 0 : g.X(hover);
  return (
    <div className="dbc-cart" onPointerMove={(e) => { const b = e.currentTarget.getBoundingClientRect(); setHover(g.nearest(e.clientX - b.left)); }} onPointerLeave={() => setHover(undefined)}>
      <svg width={w} height={h} role="img" aria-label={`${type} chart of ${data.series.map((s) => s.name).join(", ")} over ${data.xs.length} points`}>
        <g className="dbc-grid">{g.yt.map((v) => <line key={v} x1={PAD.l} x2={w - PAD.r} y1={g.Y(v)} y2={g.Y(v)} />)}</g>
        <g className="dbc-lab">{g.yt.map((v) => <text key={v} x={PAD.l - 6} y={g.Y(v)} dy="0.32em" textAnchor="end">{fmtNum(v, true)}</text>)}</g>
        <g className="dbc-lab">{g.xt.map((t, k) => <text key={k} x={t.at} y={h - 8} textAnchor={anchor(t.at)}>{t.label}</text>)}</g>
        {hover !== undefined && type === "bar" && <rect className="dbc-band" x={PAD.l + g.bw * hover} y={PAD.t} width={g.bw} height={g.ph} />}
        {data.series.map((s, si) => (type === "bar" ? <path key={si} className="dbc-bars" d={g.paths[si].line} style={{ fill: paint(s) }} /> : (
          <g key={si}>
            {g.paths[si].fill && <path className="dbc-fill" d={g.paths[si].fill} style={{ fill: paint(s) }} />}
            <path className="dbc-line" d={g.paths[si].line} style={{ stroke: paint(s) }} />
          </g>
        )))}
        <line className="dbc-axis" x1={PAD.l} x2={w - PAD.r} y1={g.base} y2={g.base} />
        {hover !== undefined && type !== "bar" && (
          <g className="dbc-hover">
            <line x1={hx} x2={hx} y1={PAD.t} y2={PAD.t + g.ph} />
            {data.series.map((s, si) => { const v = s.values[hover]; return v === null ? null : <circle key={si} cx={hx} cy={g.Y(v)} r={4} style={{ fill: paint(s) }} />; })}
          </g>
        )}
      </svg>
      {hover !== undefined && <Tip data={data} k={hover} x={hx} w={w} />}
    </div>
  );
}

/** The values at one x: the x in full, then each series' value (text in text colors, the swatch carries the series). */
function Tip({ data, k, x, w }: { data: ChartData; k: number; x: number; w: number }) {
  const flip = x + 14 + 240 > w;
  return (
    <div className="dbc-tip" style={flip ? { right: w - x + 14, top: PAD.t } : { left: x + 14, top: PAD.t }}>
      <div className="dbc-tip-x">{xLabel(data.xs[k], data.xKind)}</div>
      {data.series.map((s, si) => { const v = s.values[k]; return <div key={si} className="dbc-tip-r"><i style={{ background: paint(s) }} /><span>{s.name}</span><b>{v === null ? "—" : fmtNum(v)}</b></div>; })}
    </div>
  );
}

/** A pie of the first Y column, its legend beside it with each slice's value and share. */
function Pie({ data, w, h }: { data: ChartData; w: number; h: number }) {
  const p = useMemo(() => pieSlices(data), [data]);
  const [hover, setHover] = useState<number>();
  if (!p.total) return <div className="dbx-empty">Nothing to draw as a pie: no value is above zero.</div>;
  const R = Math.max(12, Math.min(h - 24, w * 0.5) / 2), c = R + 12;
  const pt = (t: number) => `${(c + R * Math.cos(t)).toFixed(2)},${(c + R * Math.sin(t)).toFixed(2)}`;
  let a = -Math.PI / 2;
  const arcs = p.slices.map((s) => {
    const da = (s.value / p.total) * Math.PI * 2, a0 = a;
    a += da;
    if (da >= Math.PI * 2 - 1e-9) return `M${c},${c - R}A${R},${R} 0 1 1 ${c - 0.01},${c - R}Z`;
    return `M${c},${c}L${pt(a0)}A${R},${R} 0 ${da > Math.PI ? 1 : 0} 1 ${pt(a)}Z`;
  });
  const pct = (v: number) => `${((100 * v) / p.total).toFixed(v / p.total < 0.1 ? 1 : 0)}%`;
  return (
    <div className="dbc-pie">
      <svg width={2 * c} height={2 * c} role="img" aria-label={p.slices.map((s) => `${s.label} ${pct(s.value)}`).join(", ")}>
        {p.slices.map((s, k) => <path key={k} d={arcs[k]} className={hover === k ? "on" : undefined} style={{ fill: paint(s) }} onPointerEnter={() => setHover(k)} onPointerLeave={() => setHover(undefined)} />)}
      </svg>
      <div className="dbc-pside">
        <ul className="dbc-pleg">
          {p.slices.map((s, k) => (
            <li key={k} className={hover === k ? "on" : undefined} onPointerEnter={() => setHover(k)} onPointerLeave={() => setHover(undefined)}>
              <span className="n" title={s.label}><i style={{ background: paint(s) }} />{s.label}</span><span className="v">{fmtNum(s.value)}</span><span className="v">{pct(s.value)}</span>
            </li>
          ))}
        </ul>
        {p.dropped > 0 && <div className="faint">{p.dropped} row{p.dropped === 1 ? "" : "s"} at zero or below left out</div>}
      </div>
    </div>
  );
}

/** One value, big: the first row's value of the column. */
function BigNumber({ r, col }: { r: DBResult; col: string }) {
  const j = r.columns.findIndex((c) => c.name === col);
  const v = j < 0 ? null : toNum(r.rows[0]?.[j] ?? null);
  return (
    <div className="dbc-big">
      <b>{v === null ? "—" : fmtNum(v)}</b>
      <span>{col}{r.rows.length > 1 ? ` · the first of ${fmtNum(r.rows.length)} rows` : ""}</span>
    </div>
  );
}
