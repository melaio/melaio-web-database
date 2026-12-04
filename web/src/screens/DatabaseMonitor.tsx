// PostgreSQL's monitor, a tab of the Database tool: the sessions of a database (cancel a query or end a
// session), its locks and who blocks whom, and a dashboard of its counters drawn over time. The backend gives
// one reading (internal/dbc/monitor.go); what moves — a rate, a hit ratio — is worked out here from two readings.
import "../styles/dbmon.css";
import { useEffect, useRef, useState } from "react";
import { Icon } from "../components/Icon";
import { api, errMsg } from "../lib/ipc";
import { useApp } from "../store/shell";
import { useDB, type DBTab } from "../store/db";
import type { DBDashStats, DBLockRow, DBTableSize } from "../lib/types";

type View = NonNullable<DBTab["mon"]>;
const VIEWS: { k: View; label: string; icon: string }[] = [
  { k: "sessions", label: "Sessions", icon: "rows" },
  { k: "locks", label: "Locks", icon: "shield" },
  { k: "dashboard", label: "Dashboard", icon: "columns" },
];
const EVERY: [number, string][] = [[0, "Manual"], [2000, "2 s"], [5000, "5 s"], [15000, "15 s"]];
interface PageProps { tab: DBTab; on: boolean; every: number; tick: number }

const dur = (ms: number) => {
  const s = Math.max(0, Math.floor(ms / 1000));
  return s < 60 ? `${s}s` : s < 3600 ? `${Math.floor(s / 60)}m ${s % 60}s` : `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
};
const size = (n: number) => {
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0, v = n;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return `${i && v < 10 ? v.toFixed(1) : Math.round(v)} ${u[i]}`;
};
const rate = (n: number) => (n >= 100 ? Math.round(n) : Math.round(n * 10) / 10).toLocaleString();

/** Loads now, then every `every` ms (0: only now and on reload) while `on` — a page off screen reads nothing. */
function usePoll<T>(load: () => Promise<T>, every: number, on: boolean, tick: number) {
  const [data, setData] = useState<T>();
  const [err, setErr] = useState<string>();
  const [own, setOwn] = useState(0);
  const fn = useRef(load);
  fn.current = load;
  useEffect(() => {
    if (!on) return;
    let dead = false, timer = 0;
    const run = async () => {
      try { const v = await fn.current(); if (!dead) { setData(v); setErr(undefined); } } catch (e) { if (!dead) setErr(errMsg(e)); }
      if (!dead && every > 0) timer = window.setTimeout(() => void run(), every);
    };
    void run();
    return () => { dead = true; window.clearTimeout(timer); };
  }, [on, every, tick, own]);
  return { data, err, reload: () => setOwn((n) => n + 1) };
}

/** Cancels a session's running query, or (end) closes the session — after a confirmation. */
async function signal(tab: DBTab, pid: number, end: boolean, query: string, after: () => void) {
  const ok = await useApp.getState().confirm({
    title: end ? `End session ${pid}?` : `Cancel the query of session ${pid}?`,
    body: end ? "The connection is closed and its open transaction rolls back." : "The running statement stops; the session stays connected.",
    ...(query ? { code: [query] } : {}),
    ok: end ? "End session" : "Cancel query", danger: end,
  });
  if (!ok) return;
  try {
    await api.dbTerminate(tab.conn, tab.database ?? "", pid, end);
    useApp.getState().notify(end ? `Ended session ${pid}` : `Cancelled the query of session ${pid}`);
  } catch (e) { useApp.getState().fail(e); }
  after();
}

export function MonitorPage({ tab }: { tab: DBTab }) {
  const active = useDB((d) => d.active === tab.id);
  const view: View = tab.mon ?? "sessions";
  const [every, setEvery] = useState(5000);
  const [tick, setTick] = useState(0);
  const setView = (mon: View) => useDB.setState((s) => ({ tabs: s.tabs.map((x) => (x.id === tab.id ? { ...x, mon } : x)) }));
  const p = { tab, every, tick };
  return (
    <div className="dbx-page mon">
      <div className="dbx-bar">
        {VIEWS.map((v) => (
          <button key={v.k} type="button" className={"btn sm" + (view === v.k ? " primary" : "")} onClick={() => setView(v.k)}><Icon name={v.icon} size={12} />{v.label}</button>
        ))}
        <span className="spacer" />
        <label className="faint">Refresh <select className="input" value={every} onChange={(e) => setEvery(Number(e.target.value))}>{EVERY.map(([ms, l]) => <option key={ms} value={ms}>{l}</option>)}</select></label>
        <button type="button" className="btn sm" onClick={() => setTick((n) => n + 1)}><Icon name="refresh" size={12} />Refresh</button>
      </div>
      {view === "sessions" && <SessionsView {...p} on={active} />}
      {view === "locks" && <LocksView {...p} on={active} />}
      <div className="mon-pane" hidden={view !== "dashboard"}><DashboardView {...p} on={active && view === "dashboard"} /></div>
    </div>
  );
}

function SessionsView({ tab, on, every, tick }: PageProps) {
  const { data, err, reload } = usePoll(() => api.dbActivity(tab.conn, tab.database ?? ""), every, on, tick);
  const [q, setQ] = useState("");
  const [hideIdle, setHideIdle] = useState(false);
  const all = data ?? [];
  const blockers = new Set(all.flatMap((s) => s.blockedBy));
  const needle = q.trim().toLowerCase();
  const rows = all.filter((s) => (!hideIdle || s.state !== "idle") && (!needle || `${s.pid} ${s.user} ${s.app} ${s.client} ${s.query}`.toLowerCase().includes(needle)));
  const counts = new Map<string, number>();
  for (const s of all) counts.set(s.state || "other", (counts.get(s.state || "other") ?? 0) + 1);
  const blocked = all.filter((s) => s.blockedBy.length).length;
  return (
    <>
      <div className="mon-tools">
        <div className="mon-chips">
          <span className="mon-chip"><b>{all.length}</b> sessions</span>
          {[...counts].map(([k, n]) => <span key={k} className="mon-chip" data-state={k}><i />{k} <b>{n}</b></span>)}
          {blocked > 0 && <span className="mon-chip bad"><b>{blocked}</b> blocked</span>}
        </div>
        <span className="spacer" />
        <input className="input" placeholder="Filter by user, app, query or pid" value={q} onChange={(e) => setQ(e.target.value)} />
        <label className="dbx-check"><input type="checkbox" checked={hideIdle} onChange={(e) => setHideIdle(e.target.checked)} /><span>Hide idle</span></label>
      </div>
      {err && <div className="mon-err">{err}</div>}
      <div className="dbx-grid-wrap">
        <table className="dbx-grid">
          <thead><tr><th>PID</th><th>User</th><th>App</th><th>Client</th><th>State</th><th>For</th><th>Waiting on</th><th>Blocked by</th><th>Query</th><th /></tr></thead>
          <tbody>
            {rows.map((s) => (
              <tr key={s.pid} className={(s.blockedBy.length ? "blocked " : "") + (blockers.has(s.pid) ? "blocker" : "")}>
                <td>{s.pid}</td><td>{s.user}</td><td>{s.app}</td><td>{s.client}</td>
                <td><span className="mon-st" data-state={s.state}>{s.state || "—"}</span></td>
                <td>{dur(s.ms)}</td><td>{s.wait ?? ""}</td><td>{s.blockedBy.join(", ")}</td>
                <td className="mon-q" title={s.query}>{s.query}</td>
                <td><div className="mon-act">
                  <button type="button" className="btn sm" disabled={s.state !== "active"} title="Stop the running statement; the session stays connected" onClick={() => void signal(tab, s.pid, false, s.query, reload)}>Cancel</button>
                  <button type="button" className="btn sm danger" title="Close the connection; its open transaction rolls back" onClick={() => void signal(tab, s.pid, true, s.query, reload)}>End</button>
                </div></td>
              </tr>
            ))}
            {!rows.length && <tr><td colSpan={10} className="mon-empty">{data ? "No sessions" : "Loading…"}</td></tr>}
          </tbody>
        </table>
      </div>
    </>
  );
}

function LocksView({ tab, on, every, tick }: PageProps) {
  const { data, err, reload } = usePoll(() => api.dbLocks(tab.conn, tab.database ?? ""), every, on, tick);
  const all: DBLockRow[] = data ?? [];
  const waiting = new Map<number, DBLockRow>(); // one line per waiting session
  for (const l of all) if (!l.granted && l.blockedBy.length && !waiting.has(l.pid)) waiting.set(l.pid, l);
  const queryOf = (pid: number) => all.find((l) => l.pid === pid)?.query ?? "";
  return (
    <>
      {err && <div className="mon-err">{err}</div>}
      <div className="mon-who">
        <h4>Who blocks whom</h4>
        {waiting.size === 0 && <div className="faint">{data ? "Nothing is waiting for a lock." : "Loading…"}</div>}
        {[...waiting.values()].map((w) => (
          <div key={w.pid} className="mon-chain">
            <span><b>{w.pid}</b> ({w.user}) has waited {dur(w.ms)} for</span>
            {w.blockedBy.map((b) => (
              <span key={b} className="mon-blocker"><b>{b}</b>
                <button type="button" className="btn sm" onClick={() => void signal(tab, b, false, queryOf(b), reload)}>Cancel</button>
                <button type="button" className="btn sm danger" onClick={() => void signal(tab, b, true, queryOf(b), reload)}>End</button>
              </span>
            ))}
            <code title={w.query}>{w.query}</code>
          </div>
        ))}
      </div>
      <div className="dbx-grid-wrap">
        <table className="dbx-grid">
          <thead><tr><th>PID</th><th>User</th><th>Type</th><th>Mode</th><th>Granted</th><th>Relation</th><th>State</th><th>For</th><th>Blocked by</th><th>Query</th></tr></thead>
          <tbody>
            {all.map((l, i) => (
              <tr key={i} className={l.granted ? "" : "blocked"}>
                <td>{l.pid}</td><td>{l.user}</td><td>{l.type}</td><td>{l.mode}</td>
                <td>{l.granted ? "yes" : "waiting"}</td><td>{l.relation ?? ""}</td>
                <td><span className="mon-st" data-state={l.state}>{l.state || "—"}</span></td>
                <td>{dur(l.ms)}</td><td>{l.blockedBy.join(", ")}</td><td className="mon-q" title={l.query}>{l.query}</td>
              </tr>
            ))}
            {!all.length && <tr><td colSpan={10} className="mon-empty">{data ? "No locks" : "Loading…"}</td></tr>}
          </tbody>
        </table>
      </div>
    </>
  );
}

/** One point of the charts: what moved between two readings. */
interface Pt { at: number; tps: number; rollbacks: number; cache: number; reads: number; writes: number; conns: number; active: number; idleTx: number }

function point(a: DBDashStats, b: DBDashStats, lastCache: number): Pt | undefined {
  const dt = (b.at - a.at) / 1000;
  if (dt <= 0) return undefined;
  const dc = b.commits - a.commits, dr = b.rollbacks - a.rollbacks, dh = b.blksHit - a.blksHit, dd = b.blksRead - a.blksRead;
  if (dc < 0 || dr < 0 || dh < 0 || dd < 0) return undefined; // the server reset its statistics
  const per = (x: number) => Math.max(0, x) / dt;
  return {
    at: b.at, tps: per(dc + dr), rollbacks: per(dr), cache: dh + dd > 0 ? (100 * dh) / (dh + dd) : lastCache,
    reads: per(b.returned - a.returned), writes: per(b.inserted - a.inserted + b.updated - a.updated + b.deleted - a.deleted),
    conns: b.conns, active: b.states.active ?? 0, idleTx: b.states["idle in transaction"] ?? 0,
  };
}

const C = { brand: "var(--brand)", blue: "#0ea5e9", amber: "#f59e0b", red: "#ef4444", green: "#16a34a", grey: "#94a3b8" };
const STATE_COLOR: Record<string, string> = { active: C.green, idle: C.grey, "idle in transaction": C.amber, "idle in transaction (aborted)": C.red, other: "#64748b" };

function DashboardView({ tab, on, every, tick }: PageProps) {
  const db = tab.database ?? "";
  const { data: cur, err } = usePoll(() => api.dbDashboard(tab.conn, db), every, on, tick);
  const tops = usePoll(() => api.dbTopTables(tab.conn, db), every ? 60000 : 0, on, tick);
  const [hist, setHist] = useState<Pt[]>([]);
  const prev = useRef<DBDashStats | undefined>(undefined);
  useEffect(() => {
    if (!cur) return;
    const p = prev.current;
    prev.current = cur;
    if (!p || p.at === cur.at) return;
    setHist((h) => { const pt = point(p, cur, h[h.length - 1]?.cache ?? 100); return pt ? [...h.slice(-59), pt] : h; });
  }, [cur]);
  const last = hist[hist.length - 1];
  const hit = cur && cur.blksHit + cur.blksRead > 0 ? (100 * cur.blksHit) / (cur.blksHit + cur.blksRead) : undefined;
  return (
    <div className="mon-dash">
      {err && <div className="mon-err">{err}</div>}
      <div className="mon-cards">
        <Card label="Size" value={cur ? size(cur.size) : "…"} sub={cur ? `temp ${size(cur.tempBytes)} in ${rate(cur.tempFiles)} files` : undefined} />
        <Card label="Connections" value={cur ? String(cur.conns) : "…"} sub={cur ? `${cur.states.active ?? 0} active` : undefined} />
        <Card label="Transactions / s" value={last ? rate(last.tps) : "…"} sub={last ? `${rate(last.rollbacks)} rollbacks / s` : "needs two readings"} />
        <Card label="Cache hit" value={last ? `${rate(last.cache)}%` : hit !== undefined ? `${rate(hit)}%` : "…"} sub={last ? "since the last reading" : "since the server started"} tone={(last?.cache ?? hit ?? 100) < 90 ? "warn" : undefined} />
        <Card label="Rows read / s" value={last ? rate(last.reads) : "…"} />
        <Card label="Rows written / s" value={last ? rate(last.writes) : "…"} />
        <Card label="Deadlocks" value={cur ? String(cur.deadlocks) : "…"} sub="since the statistics began" tone={cur && cur.deadlocks > 0 ? "bad" : undefined} />
        <Card label="Waiting on a lock" value={cur ? String(cur.waiting) : "…"} tone={cur && cur.waiting > 0 ? "warn" : undefined} />
      </div>
      <div className="mon-charts">
        <Line title="Transactions / s" series={[{ name: "all", color: C.brand, values: hist.map((p) => p.tps) }, { name: "rollbacks", color: C.red, values: hist.map((p) => p.rollbacks) }]} />
        <Line title="Connections" series={[{ name: "total", color: C.brand, values: hist.map((p) => p.conns) }, { name: "active", color: C.green, values: hist.map((p) => p.active) }, { name: "idle in tx", color: C.amber, values: hist.map((p) => p.idleTx) }]} />
        <Line title="Cache hit" unit="%" max={100} series={[{ name: "hit", color: C.blue, values: hist.map((p) => p.cache) }]} />
        <Line title="Rows / s" series={[{ name: "read", color: C.blue, values: hist.map((p) => p.reads) }, { name: "written", color: C.amber, values: hist.map((p) => p.writes) }]} />
      </div>
      <div className="mon-two">
        <States states={cur?.states} waiting={cur?.waiting ?? 0} />
        <Tops rows={tops.data} />
      </div>
    </div>
  );
}

function Card({ label, value, sub, tone }: { label: string; value: string; sub?: string; tone?: "warn" | "bad" }) {
  return (
    <div className={"mon-card" + (tone ? " " + tone : "")}>
      <div className="l">{label}</div>
      <div className="v">{value}</div>
      {sub && <div className="s">{sub}</div>}
    </div>
  );
}

interface Series { name: string; color: string; values: number[] }

/** A line chart in a 300×80 box stretched to its card; the legend carries the latest numbers, so the picture isn't all there is to read. */
function Line({ title, series, max: fixed, unit = "" }: { title: string; series: Series[]; max?: number; unit?: string }) {
  const n = Math.max(0, ...series.map((s) => s.values.length));
  const top = fixed ?? Math.max(1, ...series.flatMap((s) => s.values)) * 1.1;
  const d = (v: number[]) => v.map((y, i) => `${i ? "L" : "M"}${((i / (n - 1)) * 300).toFixed(1)},${(76 - Math.min(1, y / top) * 72).toFixed(1)}`).join("");
  const latest = (s: Series) => `${rate(s.values[s.values.length - 1] ?? 0)}${unit}`;
  return (
    <figure className="mon-chart">
      <figcaption><b>{title}</b><span className="mon-leg">{series.map((s) => <span key={s.name}><i style={{ background: s.color }} />{s.name} <b>{latest(s)}</b></span>)}</span></figcaption>
      <svg viewBox="0 0 300 80" preserveAspectRatio="none" role="img" aria-label={`${title}: ${series.map((s) => `${s.name} ${latest(s)}`).join(", ")}`}>
        <line x1="0" x2="300" y1="76" y2="76" />
        <line x1="0" x2="300" y1="40" y2="40" className="mid" />
        {n > 1 && series.map((s) => <path key={s.name} d={d(s.values)} style={{ stroke: s.color }} />)}
      </svg>
      <div className="mon-max">{n < 2 ? "collecting readings…" : `max ${rate(top)}${unit}`}</div>
    </figure>
  );
}

function States({ states, waiting }: { states?: Record<string, number>; waiting: number }) {
  const list = Object.entries(states ?? {}).filter(([, n]) => n > 0);
  const total = list.reduce((a, [, n]) => a + n, 0);
  const color = (k: string) => STATE_COLOR[k] ?? STATE_COLOR.other;
  return (
    <section className="mon-box">
      <h4>Sessions by state</h4>
      {total > 0 ? (
        <div className="mon-stack" role="img" aria-label={list.map(([k, n]) => `${k} ${n}`).join(", ")}>
          {list.map(([k, n]) => <span key={k} style={{ width: `${(100 * n) / total}%`, background: color(k) }} title={`${k}: ${n}`} />)}
        </div>
      ) : <div className="faint">{states ? "No sessions" : "Loading…"}</div>}
      <ul className="mon-legend">{list.map(([k, n]) => <li key={k}><i style={{ background: color(k) }} />{k} <b>{n}</b></li>)}</ul>
      {waiting > 0 && <div className="mon-warn">{waiting} waiting on a lock</div>}
    </section>
  );
}

function Tops({ rows }: { rows?: DBTableSize[] }) {
  const max = Math.max(1, ...(rows ?? []).map((r) => r.bytes));
  return (
    <section className="mon-box">
      <h4>Biggest tables</h4>
      {rows?.length ? rows.map((r) => (
        <div key={r.name} className="mon-bar">
          <span className="n" title={r.name}>{r.name}</span>
          <span className="t"><i style={{ width: `${(100 * r.bytes) / max}%` }} /></span>
          <span className="v">{size(r.bytes)} · ~{rate(r.rows)} rows</span>
        </div>
      )) : <div className="faint">{rows ? "No tables" : "Loading…"}</div>}
    </section>
  );
}
