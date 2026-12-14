// Elasticsearch in the Database tool, laid out like Kibana's tools: the
// Cluster (its health, nodes and unassigned shards), Indices (each index's
// documents — searched, added, edited, deleted — its mapping and settings),
// Shards (where each copy is and how far a recovery has come), Templates
// (composable index templates), Snapshots (repositories and their snapshots:
// made, restored, deleted) and the Console (requests as Dev Tools takes them:
// GET /_search and a JSON body). Everything goes through the REST API, a
// request at a time (api.esRequest, API-DB-ES-REQUEST: a read needs browse,
// a change write); OpenSearch answers the same.
import "../styles/redis.css";
import "../styles/elastic.css";
import { useEffect, useMemo, useRef, useState } from "react";
import { Icon } from "../components/Icon";
import { Select } from "../components/Select";
import { Seg } from "../components/Seg";
import { askText, openMenu } from "../lib/menu";
import { api, errMsg, isCancelled } from "../lib/ipc";
import { okToChange } from "../lib/dbguard";
import { keyClick } from "../lib/a11y";
import type { DBInfo, ESResponse, VaultEntry } from "../lib/types";
import { useApp } from "../store/shell";
import { copyText } from "../store/conns";
import { useDB, type DBTab, type ESPage } from "../store/db";
import { Dialog, ErrLine } from "./ssh/parts";
import { DocField, type MV } from "./Database";

const PAGES: { v: ESPage; label: string; icon: string; title: string }[] = [
  { v: "cluster", label: "Cluster", icon: "server", title: "Health, nodes and unassigned shards" },
  { v: "indices", label: "Indices", icon: "rows", title: "Indices: their documents, mappings and settings" },
  { v: "shards", label: "Shards", icon: "grid", title: "Each shard copy: its node, state and size, and how far a recovery has come" },
  { v: "templates", label: "Templates", icon: "layout", title: "Index templates: what a new index picks up" },
  { v: "snapshots", label: "Snapshots", icon: "history", title: "Snapshot repositories and their snapshots" },
  { v: "console", label: "Console", icon: "terminal", title: "Requests as text: a method and a path, then a JSON body" },
];

type Row = Record<string, string | null | undefined>;
interface IndexRow { index: string; health?: string | null; status?: string | null; pri?: string | null; rep?: string | null; "docs.count"?: string | null; "store.size"?: string | null }
interface ClusterHealth {
  cluster_name: string; status: string; timed_out?: boolean; number_of_nodes: number; number_of_data_nodes: number; active_primary_shards: number; active_shards: number;
  relocating_shards: number; initializing_shards: number; unassigned_shards: number; number_of_pending_tasks: number; active_shards_percent_as_number?: number;
}
interface ClusterStats { indices?: { count?: number; docs?: { count?: number }; store?: { size_in_bytes?: number } } }
interface Hit { _index: string; _id: string; _score?: number | null; _routing?: string; _source?: unknown; fields?: unknown }
interface SearchRes { took?: number; hits: { total?: number | { value: number; relation: string }; hits: Hit[] } }

/** Why a request failed, from the error the API answers with. */
function reason(r: ESResponse): string {
  try {
    const e = (JSON.parse(r.body) as { error?: unknown }).error;
    if (typeof e === "string") return e;
    if (e && typeof e === "object") {
      const o = e as { type?: string; reason?: string; root_cause?: { reason?: string }[]; caused_by?: { reason?: string } };
      const why = o.reason ?? o.root_cause?.[0]?.reason;
      if (why) return `${o.type ? o.type + ": " : ""}${why}${o.caused_by?.reason && o.caused_by.reason !== why ? " — " + o.caused_by.reason : ""}`;
    }
  } catch { /* not JSON */ }
  const t = r.body.trim();
  return t ? (t.length > 400 ? t.slice(0, 400) + "…" : t) : `HTTP ${r.status}`;
}

/** One request: its JSON answer; an error status throws why. */
async function es<T>(conn: string, method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  // Production: a request that isn't a read (a document saved or deleted, an index made or dropped) asks first.
  if (!/^(GET|HEAD)$/i.test(method) && !(await okToChange(conn, `${method} ${path}`))) throw new Error("Cancelled — nothing was sent.");
  const r = await api.esRequest(conn, { method, path, body: body === undefined ? undefined : typeof body === "string" ? body : JSON.stringify(body) }, signal);
  if (r.status >= 400) throw new Error(reason(r));
  return (r.body.trim() ? JSON.parse(r.body) : undefined) as T;
}

const enc = encodeURIComponent;
const fail = (e: unknown) => useApp.getState().fail(e);
const num = (v: unknown) => (v === null || v === undefined || v === "" ? Number.NaN : Number(v));
const fmtN = (v: unknown) => { const n = num(v); return Number.isFinite(n) ? n.toLocaleString() : "—"; };
/** Counts kept short: 379, 2.4K, 7.6M. */
function fmtCount(v: unknown) {
  let n = num(v);
  if (!Number.isFinite(n)) return "—";
  if (n < 1000) return String(n);
  const units = ["K", "M", "B", "T"];
  let i = 0;
  for (n /= 1000; n >= 1000 && i < units.length - 1; i++) n /= 1000;
  return (n < 10 ? n.toFixed(1).replace(/\.0$/, "") : String(Math.round(n))) + units[i];
}
/** Bytes, 1024-based. */
function fmtSize(v: unknown) {
  let n = num(v);
  if (!Number.isFinite(n)) return "—";
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB", "TB", "PB"];
  let i = 0;
  for (n /= 1024; n >= 1024 && i < units.length - 1; i++) n /= 1024;
  return `${n.toFixed(n < 10 ? 1 : 0)} ${units[i]}`;
}
const pretty = (s: string) => { try { return JSON.stringify(JSON.parse(s), null, 2); } catch { return s; } };
/** A JSON value as the field tree MongoDB's documents show (DocField). */
function toMV(x: unknown): MV {
  if (Array.isArray(x)) return { k: "arr", e: x.map(toMV) };
  if (x && typeof x === "object") return { k: "obj", e: Object.entries(x).map(([k, v]) => [k, toMV(v)] as [string, MV]) };
  if (typeof x === "string") return { k: "str", s: x };
  if (typeof x === "number") return { k: "num", s: String(x) };
  if (typeof x === "boolean") return { k: "bool", s: String(x) };
  return { k: "null", s: "null" };
}
/** A tree value back as JSON. */
const mvJSON = (v: MV): string => (v.k === "obj" ? `{${v.e.map(([k, x]) => `${JSON.stringify(k)}: ${mvJSON(x)}`).join(", ")}}`
  : v.k === "arr" ? `[${v.e.map(mvJSON).join(", ")}]` : v.k === "str" ? JSON.stringify(v.s) : v.s);
/** A field path as Lucene's query syntax takes it (its special characters escaped). */
const qsField = (p: string) => p.replace(/([+\-=&|><!(){}[\]^"~*?:\\/ ])/g, "\\$1");
const HealthDot = ({ h }: { h?: string | null }) => <span className={"es-health " + (h ?? "")} title={h ? `Health: ${h}` : "No health (closed)"} />;

// ---------------------------------------------------------------- the tab

/** The pages of an Elasticsearch connection, under it in the sidebar. */
export function ESNav({ conn }: { conn: VaultEntry }) {
  const tab = useDB((d) => d.tabs.find((t) => t.id === d.active));
  const D = useDB.getState();
  return (
    <>
      {PAGES.map((p) => (
        <div key={p.v} className={"dbx-node schema" + (tab?.kind === "es" && tab.conn === conn.id && (tab.epage ?? "indices") === p.v ? " here" : "")} title={p.title} role="button" tabIndex={0} onClick={() => D.openES(conn.id, p.v)} onKeyDown={keyClick(() => D.openES(conn.id, p.v))}>
          <Icon name={p.icon} size={12} /><span className="grow ellipsis">{p.label}</span>
        </div>
      ))}
    </>
  );
}

/** An Elasticsearch connection's tab: its pages, each kept mounted once opened (the index picked, the console's responses stay). */
export function ESWorkspace({ tab, conn, info }: { tab: DBTab; conn: VaultEntry; info: DBInfo }) {
  const page = tab.epage ?? "indices";
  const D = useDB.getState();
  const go = (p: ESPage) => D.patchTab(tab.id, { epage: p });
  const [shardIndex, setShardIndex] = useState<string>(); // the Shards page's index, none: every index
  const [seen, setSeen] = useState<ESPage[]>([page]);
  useEffect(() => { setSeen((s) => (s.includes(page) ? s : [...s, page])); }, [page]);
  const pane = (p: ESPage, el: React.ReactNode) => seen.includes(p) && <div className={"rds-page" + (p === page ? "" : " off")}>{el}</div>;
  /** A request into the Console, after what is there, and the Console on screen. */
  const toConsole = (req: string) => {
    const cur = (useDB.getState().tabs.find((t) => t.id === tab.id)?.sql ?? "").trimEnd();
    D.patchTab(tab.id, { sql: (cur ? cur + "\n\n" : "") + req, epage: "console" });
  };
  return (
    <div className="rds">
      <div className="rds-nav">
        {PAGES.map((p) => <button key={p.v} className={"rds-navb" + (p.v === page ? " on" : "")} title={p.title} onClick={() => go(p.v)}><Icon name={p.icon} size={13} />{p.label}</button>)}
        <span className="spacer" />
        <span className="faint rds-ver">Elasticsearch {info.version || "?"}{info.database ? ` · ${info.database}` : ""}{info.via ? ` · through ${info.via}` : ""}</span>
      </div>
      {pane("cluster", <Cluster conn={conn} onIndex={(i) => D.patchTab(tab.id, { epage: "indices", eindex: i })} />)}
      {pane("indices", <Indices tab={tab} conn={conn} toConsole={toConsole} onShards={(i) => { setShardIndex(i); go("shards"); }} />)}
      {pane("shards", <Shards conn={conn} index={shardIndex} onIndex={setShardIndex} />)}
      {pane("templates", <Templates conn={conn} />)}
      {pane("snapshots", <Snapshots conn={conn} toConsole={toConsole} />)}
      {pane("console", <Console tab={tab} conn={conn} />)}
    </div>
  );
}

// ---------------------------------------------------------------- cluster

const NODE_COLS = "name,ip,node.role,master,version,heap.percent,ram.percent,cpu,load_1m,disk.used_percent,uptime";
const pct = (v?: string | null) => (v === null || v === undefined || v === "" ? "—" : v + "%");
const hotNum = (v?: string | null) => "num" + (Number(v) >= 85 ? " es-hot" : "");

function Cluster({ conn, onIndex }: { conn: VaultEntry; onIndex(index: string): void }) {
  const [health, setHealth] = useState<ClusterHealth>();
  const [stats, setStats] = useState<ClusterStats>();
  const [nodes, setNodes] = useState<Row[]>();
  const [unassigned, setUnassigned] = useState<Row[]>([]);
  const [err, setErr] = useState<string>();
  const [auto, setAuto] = useState(false);
  const [ver, setVer] = useState(0);
  useEffect(() => {
    const ac = new AbortController();
    void (async () => {
      try {
        const h = await es<ClusterHealth>(conn.id, "GET", "/_cluster/health", undefined, ac.signal);
        // The rest needs the monitor privilege: a user without it still sees the health.
        const opt = <T,>(p: string) => es<T>(conn.id, "GET", p, undefined, ac.signal).catch(() => undefined);
        const [s, n, sh] = await Promise.all([
          opt<ClusterStats>("/_cluster/stats?filter_path=indices.count,indices.docs.count,indices.store.size_in_bytes"),
          opt<Row[]>(`/_cat/nodes?format=json&h=${NODE_COLS}`),
          h.unassigned_shards ? opt<Row[]>("/_cat/shards?format=json&h=index,shard,prirep,state,unassigned.reason") : Promise.resolve(undefined),
        ]);
        if (ac.signal.aborted) return;
        setHealth(h); setStats(s); setNodes(n); setUnassigned((sh ?? []).filter((x) => x.state === "UNASSIGNED").slice(0, 200)); setErr(undefined);
      } catch (e) { if (!ac.signal.aborted && !isCancelled(e)) setErr(errMsg(e)); }
    })();
    return () => ac.abort();
  }, [conn.id, ver]);
  useEffect(() => {
    if (!auto) return;
    const t = setInterval(() => setVer((v) => v + 1), 5000);
    return () => clearInterval(t);
  }, [auto]);
  const h = health;
  const cards: { k: string; v: string; sub?: string; dot?: string }[] = h ? [
    { k: "Status", v: h.status, sub: h.timed_out ? "timed out" : h.cluster_name, dot: h.status },
    { k: "Nodes", v: fmtN(h.number_of_nodes), sub: `${fmtN(h.number_of_data_nodes)} data` },
    { k: "Indices", v: fmtN(stats?.indices?.count) },
    { k: "Documents", v: fmtCount(stats?.indices?.docs?.count), sub: stats?.indices?.docs?.count !== undefined ? fmtN(stats.indices.docs.count) : undefined },
    { k: "Store size", v: fmtSize(stats?.indices?.store?.size_in_bytes) },
    { k: "Shards", v: fmtN(h.active_shards), sub: `${fmtN(h.active_primary_shards)} primary${h.active_shards_percent_as_number !== undefined ? ` · ${h.active_shards_percent_as_number.toFixed(1)}% active` : ""}` },
    { k: "Unassigned shards", v: fmtN(h.unassigned_shards), sub: `${fmtN(h.initializing_shards)} initializing · ${fmtN(h.relocating_shards)} relocating` },
    { k: "Pending tasks", v: fmtN(h.number_of_pending_tasks) },
  ] : [];
  return (
    <div className="rds-an">
      <div className="dbx-bar">
        <b>Cluster</b><span className="faint">{h?.cluster_name ?? "Health, nodes and shards"}</span>
        <span className="spacer" />
        <label className="rds-auto"><input type="checkbox" checked={auto} onChange={(e) => setAuto(e.target.checked)} />Refresh every 5 s</label>
        <button className="btn ghost sm icon" title="Refresh" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {!h ? !err && <div className="dbx-empty">Reading the cluster's health…</div> : (
        <div className="rds-an-in">
          <div className="rds-cards">{cards.map((c) => <div key={c.k} className="rds-cardv"><div className="faint">{c.k}</div><div className="rds-big ellipsis es-big">{c.dot && <HealthDot h={c.dot} />}{c.v}</div>{c.sub && <div className="faint ellipsis">{c.sub}</div>}</div>)}</div>
          <h3 className="dbx-h">Nodes</h3>
          {!nodes ? <div className="faint">The nodes can't be listed — the user needs the monitor privilege.</div> : (
            <table className="rds-table">
              <thead><tr><th>Name</th><th>IP</th><th>Roles</th><th>Version</th><th className="num">Heap</th><th className="num">RAM</th><th className="num">CPU</th><th className="num">Load 1m</th><th className="num">Disk</th><th className="num">Uptime</th></tr></thead>
              <tbody>{nodes.map((n, i) => (
                <tr key={(n.name ?? "") + i}>
                  <td className="mono">{n.name}{n.master === "*" && <span className="chip sm es-alias" title="The elected master">master</span>}</td>
                  <td className="mono faint">{n.ip}</td>
                  <td className="mono" title="m master · d data · h/w/c/f hot, warm, cold, frozen data · i ingest · l ml · r remote client · t transform · v voting only">{n["node.role"]}</td>
                  <td className="mono">{n.version}</td>
                  <td className={hotNum(n["heap.percent"])}>{pct(n["heap.percent"])}</td>
                  <td className="num">{pct(n["ram.percent"])}</td>
                  <td className={hotNum(n.cpu)}>{pct(n.cpu)}</td>
                  <td className="num">{n.load_1m ?? "—"}</td>
                  <td className={hotNum(n["disk.used_percent"])}>{pct(n["disk.used_percent"])}</td>
                  <td className="num">{n.uptime ?? "—"}</td>
                </tr>
              ))}</tbody>
            </table>
          )}
          {unassigned.length > 0 && <>
            <h3 className="dbx-h">Unassigned shards</h3>
            <table className="rds-table">
              <thead><tr><th>Index</th><th className="num">Shard</th><th>Kind</th><th>Why</th></tr></thead>
              <tbody>{unassigned.map((s, i) => (
                <tr key={i} className="rds-link" title="Open the index" onClick={() => { if (s.index) onIndex(s.index); }}>
                  <td className="mono">{s.index}</td><td className="num">{s.shard}</td><td>{s.prirep === "p" ? "primary" : "replica"}</td><td className="mono faint">{s["unassigned.reason"] ?? "—"}</td>
                </tr>
              ))}</tbody>
            </table>
            <div className="faint">Why exactly: GET /_cluster/allocation/explain in the Console.</div>
          </>}
        </div>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- indices

function Indices({ tab, conn, toConsole, onShards }: { tab: DBTab; conn: VaultEntry; toConsole(req: string): void; onShards(index: string): void }) {
  const [rows, setRows] = useState<IndexRow[]>();
  const [aliases, setAliases] = useState<Record<string, string[]>>({});
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [system, setSystem] = useState(false);
  const [sort, setSort] = useState<"name" | "docs" | "size">("name");
  const [ver, setVer] = useState(0);
  const [creating, setCreating] = useState(false);
  const picked = tab.eindex;
  const pick = (i?: string) => useDB.getState().patchTab(tab.id, { eindex: i });
  useEffect(() => {
    const ac = new AbortController();
    setErr(undefined);
    void (async () => {
      try {
        const [list, al] = await Promise.all([
          es<IndexRow[]>(conn.id, "GET", "/_cat/indices?format=json&bytes=b&expand_wildcards=all&h=health,status,index,pri,rep,docs.count,store.size", undefined, ac.signal),
          es<Row[]>(conn.id, "GET", "/_cat/aliases?format=json&h=alias,index", undefined, ac.signal).catch(() => [] as Row[]),
        ]);
        if (ac.signal.aborted) return;
        const by: Record<string, string[]> = {};
        for (const a of al ?? []) if (a.index && a.alias) (by[a.index] ??= []).push(a.alias);
        setRows(list ?? []); setAliases(by);
      } catch (e) { if (!ac.signal.aborted && !isCancelled(e)) setErr(errMsg(e)); }
    })();
    return () => ac.abort();
  }, [conn.id, ver]);
  const needle = q.trim().toLowerCase();
  const shown = useMemo(() => (rows ?? [])
    .filter((r) => (system || !r.index.startsWith(".")) && (!needle || r.index.toLowerCase().includes(needle) || (aliases[r.index] ?? []).some((a) => a.toLowerCase().includes(needle))))
    .sort((a, b) => (sort === "name" ? a.index.localeCompare(b.index, undefined, { numeric: true })
      : sort === "docs" ? (num(b["docs.count"]) || -1) - (num(a["docs.count"]) || -1)
      : (num(b["store.size"]) || -1) - (num(a["store.size"]) || -1))), [rows, aliases, system, needle, sort]);
  const hidden = (rows ?? []).filter((r) => r.index.startsWith(".")).length;
  const cur = rows?.find((r) => r.index === picked);
  const act = async (done: string, method: string, path: string) => {
    try { await es(conn.id, method, path); useApp.getState().notify(done); setVer((v) => v + 1); } catch (e) { fail(e); }
  };
  const menu = (r: IndexRow, x: number, y: number) => openMenu(x, y, [
    { label: "Open", icon: "rows", run: () => pick(r.index) },
    { label: "Search in the Console", icon: "terminal", run: () => toConsole(`GET /${r.index}/_search\n{\n  "query": { "match_all": {} }\n}`) },
    { label: "Shards", icon: "grid", title: "Where its shards are, their state and recovery", run: () => onShards(r.index) },
    { label: "Copy name", icon: "copy", run: () => void copyText(r.index, "the name") },
    "-",
    { label: "Refresh", icon: "refresh", title: "Makes what was written lately searchable", run: () => void act(`Refreshed ${r.index}`, "POST", `/${enc(r.index)}/_refresh`) },
    r.status === "close"
      ? { label: "Open the index", icon: "play", run: () => void act(`Opened ${r.index}`, "POST", `/${enc(r.index)}/_open`) }
      : { label: "Close the index", icon: "stop", title: "Kept on disk, but neither searched nor written until opened", run: () => void act(`Closed ${r.index}`, "POST", `/${enc(r.index)}/_close`) },
    "-",
    { label: "Delete the index…", icon: "trash", danger: true, run: () => void askText(x, y, `Type ${r.index} to delete it with its documents`, r.index).then((n) => {
      if (n === undefined) return;
      if (n.trim() !== r.index) { fail(new Error("The name didn't match — nothing was deleted.")); return; }
      if (picked === r.index) pick(undefined);
      void act(`Deleted ${r.index}`, "DELETE", `/${enc(r.index)}`);
    }) },
  ]);
  return (
    <div className="rds-browser">
      <div className="dbx-bar">
        <input className="input search rds-search" value={q} placeholder="Filter indices and aliases" onChange={(e) => setQ(e.target.value)} />
        <label className="rds-auto" title="Indices named with a dot first: system indices, data streams' backing indices"><input type="checkbox" checked={system} onChange={(e) => setSystem(e.target.checked)} />Hidden & system{hidden ? ` (${hidden})` : ""}</label>
        <Select className="es-sort" value={sort} title="Order" onChange={(v) => setSort(v as typeof sort)}
          options={[{ value: "name", label: "By name" }, { value: "docs", label: "Most documents" }, { value: "size", label: "Largest" }]} />
        <span className="faint rds-count">{rows ? `${shown.length} of ${rows.length}` : ""}</span>
        <span className="spacer" />
        <button className="btn ghost sm icon" title="Refresh" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={12} /></button>
        <button className="btn primary sm" title="Create an index" onClick={() => setCreating(true)}><Icon name="plus" size={12} />Index</button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="rds-split">
        <div className="rds-keys es-list">
          <div className="es-list-head"><span className="es-hd" /><span className="grow">Index</span><span className="es-n">Docs</span><span className="es-n">Size</span></div>
          <div className="rds-keys-in">
            {!rows ? !err && <div className="dbx-empty">Listing the indices…</div>
              : !shown.length ? <div className="dbx-empty">{needle ? "No index matches." : "No indices yet."}</div>
              : shown.map((r) => (
                <div key={r.index} className={"rds-key" + (r.index === picked ? " sel" : "") + (r.status === "close" ? " es-closed" : "")}
                  title={`${r.index} — ${r.status === "close" ? "closed" : `${r.health ?? "?"} · ${fmtN(r["docs.count"])} documents`} · right-click for more`}
                  role="button" tabIndex={0} onClick={() => pick(r.index)} onKeyDown={keyClick(() => pick(r.index))} onContextMenu={(e) => { e.preventDefault(); menu(r, e.clientX, e.clientY); }}>
                  <HealthDot h={r.health} />
                  <span className="grow ellipsis mono">{r.index}{(aliases[r.index] ?? []).map((a) => <span key={a} className="chip sm es-alias" title="An alias">{a}</span>)}</span>
                  <span className="es-n">{r.status === "close" ? "closed" : fmtCount(r["docs.count"])}</span>
                  <span className="es-n">{fmtSize(r["store.size"])}</span>
                </div>
              ))}
          </div>
        </div>
        <div className="rds-detail">
          {picked
            ? <IndexDetail key={picked} conn={conn} index={picked} row={cur} aliases={aliases[picked] ?? []} onMenu={cur ? (x, y) => menu(cur, x, y) : undefined} toConsole={toConsole} onChanged={() => setVer((v) => v + 1)} />
            : <div className="dbx-empty">Pick an index to see its documents, mapping and settings.</div>}
        </div>
      </div>
      {creating && <CreateIndex conn={conn} onClose={() => setCreating(false)} onCreated={(n) => { setCreating(false); setVer((v) => v + 1); pick(n); }} />}
    </div>
  );
}

type DetailPage = "docs" | "mapping" | "settings";

/** The picked index: its documents, mapping and settings. */
function IndexDetail({ conn, index, row, aliases, onMenu, toConsole, onChanged }: {
  conn: VaultEntry; index: string; row?: IndexRow; aliases: string[]; onMenu?(x: number, y: number): void; toConsole(req: string): void; onChanged(): void;
}) {
  const [page, setPage] = useState<DetailPage>("docs");
  return (
    <div className="rds-kd">
      <div className="rds-kd-head">
        <HealthDot h={row?.health} />
        <span className="rds-kd-name mono ellipsis" title="Click to copy the name" role="button" tabIndex={0} onClick={() => void copyText(index, "the name")} onKeyDown={keyClick(() => void copyText(index, "the name"))}>{index}</span>
        {aliases.map((a) => <span key={a} className="chip sm" title="An alias">{a}</span>)}
        <span className="spacer" />
        <Seg value={page} onChange={setPage} options={[{ v: "docs", label: "Documents" }, { v: "mapping", label: "Mapping" }, { v: "settings", label: "Settings" }]} />
        {onMenu && <button className="btn ghost xs icon" title="More" onClick={(e) => onMenu(e.clientX, e.clientY)}><Icon name="more" size={12} /></button>}
      </div>
      {row && (
        <div className="rds-kd-meta">
          <span>Status <b>{row.status ?? "—"}</b></span>
          <span>Health <b>{row.health ?? "—"}</b></span>
          <span>Documents <b>{fmtN(row["docs.count"])}</b></span>
          <span>Size <b>{fmtSize(row["store.size"])}</b></span>
          <span>Shards <b>{row.pri ?? "—"} primary · {row.rep ?? "—"} {row.rep === "1" ? "replica" : "replicas"}</b></span>
        </div>
      )}
      {page === "docs" ? <Documents conn={conn} index={index} toConsole={toConsole} onChanged={onChanged} />
        : page === "mapping" ? <Mapping conn={conn} index={index} toConsole={toConsole} />
        : <Settings conn={conn} index={index} toConsole={toConsole} />}
    </div>
  );
}

// ---------------------------------------------------------------- documents

const DSL_START = `{\n  "query": { "match_all": {} },\n  "sort": []\n}`;
/** Elasticsearch pages no further than this (index.max_result_window). */
const MAX_WINDOW = 10000;

/** An index's documents: searched with a query string or the Query DSL, a page at a time; added, edited and deleted. */
function Documents({ conn, index, toConsole, onChanged }: { conn: VaultEntry; index: string; toConsole(req: string): void; onChanged(): void }) {
  const [mode, setMode] = useState<"q" | "dsl">("q");
  const [q, setQ] = useState("");
  const [dsl, setDsl] = useState(DSL_START);
  const [run, setRun] = useState<{ mode: "q" | "dsl"; text: string }>({ mode: "q", text: "" });
  const [from, setFrom] = useState(0);
  const [size, setSize] = useState(20);
  const [res, setRes] = useState<SearchRes>();
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [ver, setVer] = useState(0);
  const [open, setOpen] = useState<string[]>([]); // documents shown whole
  const [sure, setSure] = useState<string>(); // the document whose Delete was clicked once
  const [editing, setEditing] = useState<{ hit?: Hit }>();
  useEffect(() => { if (!sure) return; const t = setTimeout(() => setSure(undefined), 3000); return () => clearTimeout(t); }, [sure]);
  /** The search's body: the page asked for wins over a from / size in the DSL. */
  const body = (): Record<string, unknown> => {
    if (run.mode === "dsl") {
      const b = run.text.trim() ? JSON.parse(run.text) as unknown : {};
      if (!b || typeof b !== "object" || Array.isArray(b)) throw new Error("The search is a JSON object: { \"query\": { … } }");
      return { track_total_hits: true, ...(b as Record<string, unknown>), from, size };
    }
    return { track_total_hits: true, from, size, query: run.text ? { query_string: { query: run.text } } : { match_all: {} } };
  };
  useEffect(() => {
    const ac = new AbortController();
    setBusy(true); setErr(undefined);
    void (async () => {
      try {
        const r = await es<SearchRes>(conn.id, "POST", `/${enc(index)}/_search`, body(), ac.signal);
        if (!ac.signal.aborted) setRes(r);
      } catch (e) { if (!ac.signal.aborted && !isCancelled(e)) { setRes(undefined); setErr(errMsg(e)); } }
      finally { if (!ac.signal.aborted) setBusy(false); }
    })();
    return () => ac.abort();
  }, [conn.id, index, run, from, size, ver]); // eslint-disable-line react-hooks/exhaustive-deps
  const apply = () => { setFrom(0); setRun({ mode, text: mode === "q" ? q.trim() : dsl }); };
  const asConsole = () => {
    let text: string;
    try { text = JSON.stringify(body(), null, 2); } catch { text = run.text; }
    toConsole(`POST /${index}/_search\n${text}`);
  };
  /** Where a document is: its index (an alias may stand for several), its id and its routing. */
  const at = (h: Hit) => `/${enc(h._index)}/_doc/${enc(h._id)}?refresh=wait_for${h._routing ? "&routing=" + enc(h._routing) : ""}`;
  const remove = async (h: Hit) => {
    setSure(undefined);
    try { await es(conn.id, "DELETE", at(h)); useApp.getState().notify("Deleted the document"); setVer((v) => v + 1); onChanged(); } catch (e) { fail(e); }
  };
  const save = async (text: string, id: string, hit?: Hit) => {
    const doc = JSON.parse(text) as unknown; // a syntax error shows in the editor
    if (!doc || typeof doc !== "object" || Array.isArray(doc)) throw new Error("A document is a JSON object: { … }");
    if (hit) await es(conn.id, "PUT", at(hit), doc);
    else if (id.trim()) await es(conn.id, "PUT", `/${enc(index)}/_create/${enc(id.trim())}?refresh=wait_for`, doc);
    else await es(conn.id, "POST", `/${enc(index)}/_doc?refresh=wait_for`, doc);
    useApp.getState().notify(hit ? "Saved the document" : "Added the document");
    setEditing(undefined); setVer((v) => v + 1); onChanged();
  };
  /** Right-click on a field: copy its value, or search the documents with that value. */
  const fieldMenu = (e: React.MouseEvent, v: MV, path?: string) => openMenu(e.clientX, e.clientY, [
    { label: "Copy value", icon: "copy", run: () => void copyText(v.k === "str" ? v.s : mvJSON(v), "the value") },
    ...(path !== undefined && v.k !== "obj" && v.k !== "arr" && v.k !== "null" ? [{ label: `Filter: ${path} = this value`, icon: "filter", run: () => {
      const expr = `${qsField(path)}:${v.k === "str" ? JSON.stringify(v.s) : v.s}`;
      setMode("q"); setQ(expr); setFrom(0); setRun({ mode: "q", text: expr });
    } }] : []),
  ]);
  const t = res?.hits.total;
  const total = typeof t === "number" ? t : t?.value;
  const atLeast = typeof t === "object" && t.relation === "gte";
  const hits = res?.hits.hits ?? [];
  const last = from + size >= MAX_WINDOW;
  return (
    <div className="rds-items">
      <div className="es-q">
        <Seg value={mode} onChange={setMode} options={[{ v: "q", label: "Query", title: "Lucene's query syntax: status:active AND age:>30" }, { v: "dsl", label: "DSL", title: "A search body in JSON (the Query DSL)" }]} />
        {mode === "q"
          ? <input className="input mono" value={q} spellCheck={false} placeholder="status:active AND age:>30 — empty: every document · ↵ searches" onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") apply(); }} />
          : <textarea className="textarea mono" value={dsl} spellCheck={false} rows={Math.min(14, Math.max(4, dsl.split("\n").length + 1))} onChange={(e) => setDsl(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); apply(); } }} />}
        <button className="btn primary sm" disabled={busy} title={mode === "q" ? "Search (↵)" : "Search (⌘↵) — the page below wins over a from / size in it"} onClick={apply}><Icon name="search" size={12} />Search</button>
        <button className="btn ghost sm icon" title="Open the search in the Console" onClick={asConsole}><Icon name="terminal" size={12} /></button>
        <button className="btn ghost sm" title="Add a document" onClick={() => setEditing({})}><Icon name="plus" size={12} />Document</button>
      </div>
      {busy && res && <div className="dbx-lbar top"><span /></div>}
      {err ? <div className="rds-err"><ErrLine err={err} /></div>
        : !res ? <div className="dbx-empty">Searching…</div>
        : !hits.length ? <div className="dbx-empty">{run.text.trim() ? "No document matches." : from ? "No more documents." : "The index has no documents."}</div>
        : (
          <div className="es-hits mdoc-list">
            {hits.map((h) => {
              const k = h._index + "/" + h._id, whole = open.includes(k);
              const src = h._source ?? h.fields ?? {};
              const text = JSON.stringify(src, null, 2);
              const tree = toMV(src);
              return (
                <div key={k} className="rds-card">
                  <div className="rds-card-head">
                    <span className="mono ellipsis grow" title={`_id ${h._id}${h._routing ? ` · routing ${h._routing}` : ""}`}><span className="faint">_id </span>{h._id}{h._index !== index && <span className="chip sm es-alias" title="The index it's in">{h._index}</span>}</span>
                    {typeof h._score === "number" && <span className="faint">score {h._score.toFixed(2)}</span>}
                    <button className="btn ghost xs icon" title={whole ? "Show less" : "Show it whole"} onClick={() => setOpen((o) => (whole ? o.filter((x) => x !== k) : [...o, k]))}><Icon name={whole ? "minimize" : "maximize"} size={11} /></button>
                    <button className="btn ghost xs icon" title="Edit the document" disabled={h._source === undefined} onClick={() => setEditing({ hit: h })}><Icon name="edit" size={11} /></button>
                    <button className="btn ghost xs icon" title="Copy the document" onClick={() => void copyText(text, "the document")}><Icon name="copy" size={11} /></button>
                    {sure === k
                      ? <button className="btn xs danger" title="Click again to delete the document" onClick={() => void remove(h)}>Delete?</button>
                      : <button className="btn ghost xs icon" title="Delete the document" onClick={() => setSure(k)}><Icon name="trash" size={11} /></button>}
                  </div>
                  {tree.k === "obj"
                    ? <div className={"es-src es-tree" + (whole ? " open" : "")}>{tree.e.map(([f, x]) => <DocField key={f} name={f} v={x} path={f} onMenu={fieldMenu} />)}</div>
                    : <pre className={"es-src" + (whole ? " open" : "")}>{text}</pre>}
                </div>
              );
            })}
          </div>
        )}
      <div className="dbx-foot">
        {busy && <span className="spinner" />}
        <span>{hits.length ? `Documents ${from + 1}–${from + hits.length}` : ""}{total !== undefined ? ` of ${total.toLocaleString()}${atLeast ? "+" : ""}` : ""}</span>
        {res?.took !== undefined && <span className="faint">{res.took} ms</span>}
        <span className="spacer" />
        <button className="btn ghost xs icon" title="Previous page" disabled={!from} onClick={() => setFrom(Math.max(0, from - size))}><Icon name="chevL" size={12} /></button>
        <button className="btn ghost xs icon" title={last ? `Elasticsearch pages no further than ${MAX_WINDOW.toLocaleString()} documents — narrow the search` : "Next page"} disabled={last || total === undefined || from + hits.length >= total} onClick={() => setFrom(from + size)}><Icon name="chevR" size={12} /></button>
        <Select value={String(size)} onChange={(v) => { setFrom(0); setSize(Number(v)); }}
          options={[10, 20, 50, 100, 500].map((n) => ({ value: String(n), label: `${n} per page` }))} />
      </div>
      {editing && <DocEditor hit={editing.hit} onSave={save} onClose={() => setEditing(undefined)} />}
    </div>
  );
}

/** Adding a document, or editing one whole (saved in its place). */
function DocEditor({ hit, onSave, onClose }: { hit?: Hit; onSave(text: string, id: string, hit?: Hit): Promise<void>; onClose(): void }) {
  const start = hit ? JSON.stringify(hit._source ?? {}, null, 2) : "{\n  \n}";
  const [t, setT] = useState(start);
  const [id, setId] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const save = async () => {
    setBusy(true); setErr(undefined);
    try { await onSave(t, id, hit); } catch (x) { setErr(errMsg(x)); } finally { setBusy(false); }
  };
  return (
    <Dialog wide plain title={hit ? "Edit document" : "Add a document"} onClose={onClose} onSubmit={() => void save()}
      sub={hit ? <>Saved whole, in place of <span className="mono">{hit._id}</span> in <span className="mono">{hit._index}</span>.</> : "Indexed into this index, searchable once saved."}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn primary" disabled={busy || !t.trim() || (!!hit && t === start)}>{busy ? "Saving…" : "Save"}</button>
      </>}>
      {!hit && <label className="f"><span className="vault-lbl">_id (optional — empty: Elasticsearch makes one)</span><input className="input mono" value={id} spellCheck={false} onChange={(x) => setId(x.target.value)} /></label>}
      <textarea className="input mono es-docedit" autoFocus value={t} spellCheck={false} onChange={(x) => setT(x.target.value)}
        onKeyDown={(x) => { if (x.key === "Enter" && (x.metaKey || x.ctrlKey)) { x.preventDefault(); void save(); } }} />
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- mapping, settings

interface Prop { type?: string; properties?: Record<string, Prop>; fields?: Record<string, Prop>; [k: string]: unknown }
interface FieldRow { path: string; name: string; depth: number; type: string; extra: string; multi?: boolean }
const extrasOf = (p: Prop) => Object.entries(p).filter(([k]) => k !== "type" && k !== "properties" && k !== "fields")
  .map(([k, v]) => `${k}: ${typeof v === "object" ? JSON.stringify(v) : String(v)}`).join(" · ");

/** A mapping's fields in order, objects' fields under them, multi-fields under theirs. */
function flatFields(props: Record<string, Prop> | undefined, prefix = "", depth = 0, out: FieldRow[] = []): FieldRow[] {
  for (const [k, p] of Object.entries(props ?? {})) {
    const path = prefix + k;
    out.push({ path, name: k, depth, type: p.type ?? (p.properties ? "object" : "—"), extra: extrasOf(p) });
    if (p.properties) flatFields(p.properties, path + ".", depth + 1, out);
    for (const [fk, fp] of Object.entries(p.fields ?? {})) out.push({ path: path + "." + fk, name: fk, depth: depth + 1, type: fp.type ?? "—", extra: extrasOf(fp), multi: true });
  }
  return out;
}

function Mapping({ conn, index, toConsole }: { conn: VaultEntry; index: string; toConsole(req: string): void }) {
  const [raw, setRaw] = useState<Record<string, { mappings?: Prop }>>();
  const [err, setErr] = useState<string>();
  const [view, setView] = useState<"fields" | "json">("fields");
  const [q, setQ] = useState("");
  useEffect(() => {
    const ac = new AbortController();
    es<Record<string, { mappings?: Prop }>>(conn.id, "GET", `/${enc(index)}/_mapping`, undefined, ac.signal)
      .then((r) => { if (!ac.signal.aborted) setRaw(r ?? {}); }, (e) => { if (!ac.signal.aborted && !isCancelled(e)) setErr(errMsg(e)); });
    return () => ac.abort();
  }, [conn.id, index]);
  const names = Object.keys(raw ?? {});
  const top: Prop = raw?.[names[0]]?.mappings ?? {};
  // Elasticsearch 6 keeps the fields under the mapping's type (_doc).
  const m = top.properties ? top : (Object.values(top).find((v) => !!v && typeof v === "object" && "properties" in v) as Prop | undefined) ?? top;
  const rows = flatFields(m.properties);
  const needle = q.trim().toLowerCase();
  const shown = needle ? rows.filter((r) => r.path.toLowerCase().includes(needle) || r.type.toLowerCase().includes(needle)) : rows;
  const json = raw ? JSON.stringify(raw, null, 2) : "";
  return (
    <div className="rds-an">
      <div className="es-sub">
        <Seg value={view} onChange={setView} options={[{ v: "fields", label: "Fields" }, { v: "json", label: "JSON" }]} />
        {view === "fields" && <input className="input search rds-ifilter" value={q} placeholder="Filter fields" onChange={(e) => setQ(e.target.value)} />}
        {names.length > 1 && <span className="faint">{names.length} indices behind it — {names[0]}'s</span>}
        <span className="spacer" />
        <button className="btn ghost sm" disabled={!raw} onClick={() => void copyText(json, "the mapping")}><Icon name="copy" size={12} />Copy</button>
        <button className="btn ghost sm" title="Add fields with PUT …/_mapping in the Console (a field mapped can't change type)" onClick={() => toConsole(`PUT /${index}/_mapping\n{\n  "properties": {\n    "new_field": { "type": "keyword" }\n  }\n}`)}><Icon name="terminal" size={12} />Add a field…</button>
      </div>
      {err ? <div className="rds-err"><ErrLine err={err} /></div>
        : !raw ? <div className="dbx-empty">Reading the mapping…</div>
        : view === "json" ? <pre className="rds-pre es-json">{json}</pre>
        : (
          <div className="rds-an-in">
            {!rows.length ? <div className="faint">No fields mapped yet — they're added as documents come (dynamic mapping), or with Add a field.</div> : (
              <table className="rds-table">
                <thead><tr><th>Field</th><th>Type</th><th>Options</th></tr></thead>
                <tbody>{shown.map((r) => (
                  <tr key={r.path}>
                    <td className="mono" style={{ paddingLeft: 10 + r.depth * 16 }} title={r.path}>{r.name}</td>
                    <td><span className="chip sm mono">{r.type}</span>{r.multi && <span className="faint"> multi-field</span>}</td>
                    <td className="mono faint">{r.extra}</td>
                  </tr>
                ))}</tbody>
              </table>
            )}
          </div>
        )}
    </div>
  );
}

function Settings({ conn, index, toConsole }: { conn: VaultEntry; index: string; toConsole(req: string): void }) {
  const [raw, setRaw] = useState<Record<string, { settings?: Record<string, unknown> }>>();
  const [err, setErr] = useState<string>();
  const [view, setView] = useState<"table" | "json">("table");
  const [q, setQ] = useState("");
  useEffect(() => {
    const ac = new AbortController();
    es<Record<string, { settings?: Record<string, unknown> }>>(conn.id, "GET", `/${enc(index)}/_settings?flat_settings=true`, undefined, ac.signal)
      .then((r) => { if (!ac.signal.aborted) setRaw(r ?? {}); }, (e) => { if (!ac.signal.aborted && !isCancelled(e)) setErr(errMsg(e)); });
    return () => ac.abort();
  }, [conn.id, index]);
  const names = Object.keys(raw ?? {});
  const flat = Object.entries(raw?.[names[0]]?.settings ?? {}).map(([k, v]) => [k, typeof v === "string" ? v : JSON.stringify(v)] as const).sort((a, b) => a[0].localeCompare(b[0]));
  const needle = q.trim().toLowerCase();
  const shown = needle ? flat.filter(([k, v]) => (k + " " + v).toLowerCase().includes(needle)) : flat;
  const json = raw ? JSON.stringify(raw, null, 2) : "";
  return (
    <div className="rds-an">
      <div className="es-sub">
        <Seg value={view} onChange={setView} options={[{ v: "table", label: "Table" }, { v: "json", label: "JSON" }]} />
        {view === "table" && <input className="input search rds-ifilter" value={q} placeholder="Filter settings" onChange={(e) => setQ(e.target.value)} />}
        {names.length > 1 && <span className="faint">{names.length} indices behind it — {names[0]}'s</span>}
        <span className="spacer" />
        <button className="btn ghost sm" disabled={!raw} onClick={() => void copyText(json, "the settings")}><Icon name="copy" size={12} />Copy</button>
        <button className="btn ghost sm" title="Change dynamic settings with PUT …/_settings in the Console" onClick={() => toConsole(`PUT /${index}/_settings\n{\n  "index.number_of_replicas": 1\n}`)}><Icon name="terminal" size={12} />Change…</button>
      </div>
      {err ? <div className="rds-err"><ErrLine err={err} /></div>
        : !raw ? <div className="dbx-empty">Reading the settings…</div>
        : view === "json" ? <pre className="rds-pre es-json">{json}</pre>
        : (
          <div className="rds-an-in">
            <table className="rds-table">
              <thead><tr><th>Setting</th><th>Value</th></tr></thead>
              <tbody>{shown.map(([k, v]) => <tr key={k}><td className="mono">{k}</td><td className="mono">{v}</td></tr>)}</tbody>
            </table>
          </div>
        )}
    </div>
  );
}

/** Creating an index: its name, shards and replicas, and (optionally) its mappings. */
function CreateIndex({ conn, onClose, onCreated }: { conn: VaultEntry; onClose(): void; onCreated(name: string): void }) {
  const [name, setName] = useState("");
  const [shards, setShards] = useState("");
  const [replicas, setReplicas] = useState("");
  const [mappings, setMappings] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const n = name.trim();
  const save = async () => {
    if (!n) return;
    setBusy(true); setErr(undefined);
    try {
      const settings: Record<string, number> = {};
      if (shards.trim()) settings.number_of_shards = Number(shards);
      if (replicas.trim()) settings.number_of_replicas = Number(replicas);
      const body: Record<string, unknown> = {};
      if (Object.keys(settings).length) body.settings = settings;
      if (mappings.trim()) body.mappings = JSON.parse(mappings) as unknown;
      await es(conn.id, "PUT", `/${enc(n)}`, body);
      useApp.getState().notify(`Created the index ${n}`);
      onCreated(n);
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog wide plain title="Create index" sub="Lowercase, no spaces; the rest can stay empty (the cluster's defaults)." onClose={onClose} onSubmit={() => void save()}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn primary" disabled={busy || !n}>{busy ? "Creating…" : "Create index"}</button>
      </>}>
      <label className="f"><span className="vault-lbl">Name</span><input className="input mono" autoFocus value={name} placeholder="orders-2026" spellCheck={false} onChange={(e) => setName(e.target.value)} /></label>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Primary shards</span><input className="input mono" inputMode="numeric" value={shards} placeholder="1" onChange={(e) => setShards(e.target.value.replace(/[^0-9]/g, ""))} /></label>
        <label className="f grow"><span className="vault-lbl">Replicas</span><input className="input mono" inputMode="numeric" value={replicas} placeholder="1" onChange={(e) => setReplicas(e.target.value.replace(/[^0-9]/g, ""))} /></label>
      </div>
      <label className="f"><span className="vault-lbl">Mappings (optional, JSON)</span>
        <textarea className="input mono es-docedit" value={mappings} spellCheck={false} placeholder={`{\n  "properties": {\n    "title": { "type": "text" },\n    "status": { "type": "keyword" },\n    "created_at": { "type": "date" }\n  }\n}`} onChange={(e) => setMappings(e.target.value)} />
      </label>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- shards (US-P1.3.1)

interface ShardRow { index?: string | null; shard?: string | null; prirep?: string | null; state?: string | null; docs?: string | null; store?: string | null; node?: string | null; "unassigned.reason"?: string | null }
interface RecoveryRow {
  index?: string | null; shard?: string | null; stage?: string | null; type?: string | null; source_node?: string | null; target_node?: string | null;
  bytes_percent?: string | null; files_percent?: string | null; translog_ops_percent?: string | null;
}
const SHARD_COLS = "index,shard,prirep,state,docs,store,node,unassigned.reason";
const REC_COLS = "index,shard,stage,type,source_node,target_node,bytes_percent,files_percent,translog_ops_percent";
const SHARD_STATES = ["STARTED", "INITIALIZING", "RELOCATING", "UNASSIGNED"];
/** Rows drawn at most: a big cluster has tens of thousands of shards. */
const MAX_SHARDS = 2000;
/** A shard's or a snapshot's state, colored: done, failed, partly, on its way. */
const stateCls = (s?: string | null) => "chip sm es-state" + (s === "STARTED" || s === "SUCCESS" ? " ok" : s === "UNASSIGNED" || s === "FAILED" ? " bad" : s === "PARTIAL" || s === "INCOMPATIBLE" ? " warn" : s ? " run" : "");

/** A shard copy's recovery: the one whose target is the copy's node (a relocating copy's node reads "a -> ip id b"). */
function recoveryOf(recs: RecoveryRow[], s: ShardRow) {
  const node = s.node ?? "";
  return recs.find((r) => r.index === s.index && r.shard === s.shard && !!r.target_node && (node === r.target_node || node.endsWith(" " + r.target_node)));
}

/** The cluster's shards, or one index's: where each copy is, its state and size, how far a recovering one has come and why one is unassigned. */
function Shards({ conn, index, onIndex }: { conn: VaultEntry; index?: string; onIndex(index?: string): void }) {
  const [rows, setRows] = useState<ShardRow[]>();
  const [recs, setRecs] = useState<RecoveryRow[]>([]);
  const [err, setErr] = useState<string>();
  const [auto, setAuto] = useState(false);
  const [bad, setBad] = useState(false);
  const [ver, setVer] = useState(0);
  useEffect(() => {
    const ac = new AbortController();
    void (async () => {
      try {
        const [sh, rc] = await Promise.all([
          es<ShardRow[]>(conn.id, "GET", `/_cat/shards?format=json&bytes=b&h=${SHARD_COLS}`, undefined, ac.signal),
          es<RecoveryRow[]>(conn.id, "GET", `/_cat/recovery?format=json&active_only=true&h=${REC_COLS}`, undefined, ac.signal).catch(() => [] as RecoveryRow[]),
        ]);
        if (ac.signal.aborted) return;
        setRows(sh ?? []); setRecs(rc ?? []); setErr(undefined);
      } catch (e) { if (!ac.signal.aborted && !isCancelled(e)) setErr(errMsg(e)); }
    })();
    return () => ac.abort();
  }, [conn.id, ver]);
  // While shards move the page follows them; otherwise only when asked.
  const moving = recs.length > 0 || (rows ?? []).some((s) => s.state === "INITIALIZING" || s.state === "RELOCATING");
  useEffect(() => {
    if (!auto && !moving) return;
    const t = setInterval(() => setVer((v) => v + 1), 5000);
    return () => clearInterval(t);
  }, [auto, moving]);
  const indices = useMemo(() => {
    const s = new Set((rows ?? []).map((r) => r.index ?? "").filter(Boolean));
    if (index) s.add(index);
    return [...s].sort((a, b) => a.localeCompare(b, undefined, { numeric: true }));
  }, [rows, index]);
  const mine = useMemo(() => (rows ?? []).filter((r) => !index || r.index === index), [rows, index]);
  const counts = SHARD_STATES.map((st) => [st, mine.filter((r) => r.state === st).length] as const);
  const shown = useMemo(() => mine.filter((r) => !bad || r.state !== "STARTED")
    .sort((a, b) => (a.index ?? "").localeCompare(b.index ?? "", undefined, { numeric: true }) || num(a.shard) - num(b.shard) || Number(b.prirep === "p") - Number(a.prirep === "p")), [mine, bad]);
  return (
    <div className="rds-an">
      <div className="dbx-bar">
        <b>Shards</b>
        <Select className="es-sort" value={index ?? ""} title="Only one index's shards" filter onChange={(v) => onIndex(v || undefined)}
          options={[{ value: "", label: "All indices" }, ...indices.map((i) => ({ value: i, label: i }))]} />
        <label className="rds-auto" title="Initializing, relocating and unassigned copies only"><input type="checkbox" checked={bad} onChange={(e) => setBad(e.target.checked)} />Not started only</label>
        <span className="faint rds-count">{counts.filter(([, n]) => n).map(([st, n]) => `${n} ${st.toLowerCase()}`).join(" · ")}</span>
        <span className="spacer" />
        <label className="rds-auto" title={moving ? "Shards are moving: the page follows them every 5 s" : undefined}><input type="checkbox" checked={auto || moving} disabled={moving} onChange={(e) => setAuto(e.target.checked)} />Refresh every 5 s</label>
        <button className="btn ghost sm icon" title="Refresh" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {!rows ? !err && <div className="dbx-empty">Listing the shards…</div>
        : !shown.length ? <div className="dbx-empty">{bad ? "Every shard is started." : index ? "No shard of this index." : "No shards yet."}</div>
        : (
          <div className="rds-an-in">
            <table className="rds-table">
              <thead><tr><th>Index</th><th className="num" style={{ width: 60 }}>Shard</th><th style={{ width: 80 }}>Kind</th><th style={{ width: 120 }}>State</th><th>Node</th><th className="num" style={{ width: 90 }}>Docs</th><th className="num" style={{ width: 90 }}>Size</th><th style={{ width: "26%" }}>Recovery · why unassigned</th></tr></thead>
              <tbody>{shown.slice(0, MAX_SHARDS).map((s, i) => {
                const rec = s.state === "STARTED" ? undefined : recoveryOf(recs, s);
                const p = rec ? parseFloat(rec.bytes_percent ?? "") : Number.NaN;
                return (
                  <tr key={`${s.index}/${s.shard}/${s.prirep}/${i}`}>
                    <td className="mono">{index ? s.index : <span className="es-link" role="button" tabIndex={0} title="Only this index's shards" onClick={() => onIndex(s.index ?? undefined)} onKeyDown={keyClick(() => onIndex(s.index ?? undefined))}>{s.index}</span>}</td>
                    <td className="num">{s.shard}</td>
                    <td>{s.prirep === "p" ? "primary" : "replica"}</td>
                    <td><span className={stateCls(s.state)}>{s.state ?? "?"}</span></td>
                    <td className="mono faint">{s.node ?? "—"}</td>
                    <td className="num">{fmtN(s.docs)}</td>
                    <td className="num">{fmtSize(s.store)}</td>
                    <td>{rec
                      ? <div className="es-prog" title={`${rec.type ?? ""} recovery · stage ${rec.stage ?? "?"} · files ${rec.files_percent ?? "—"} · bytes ${rec.bytes_percent ?? "—"} · translog ${rec.translog_ops_percent ?? "—"}${rec.source_node ? ` · from ${rec.source_node}` : ""}`}>
                        <span className="es-prog-bar"><span style={{ width: `${Number.isFinite(p) ? Math.min(100, p) : 0}%` }} /></span>
                        <span className="mono">{rec.bytes_percent ?? "—"}</span><span className="faint">{rec.stage?.toLowerCase()}</span>
                      </div>
                      : s.state === "UNASSIGNED" ? <span className="mono faint">{s["unassigned.reason"] ?? "—"}</span> : null}</td>
                  </tr>
                );
              })}</tbody>
            </table>
            {shown.length > MAX_SHARDS && <div className="faint">The first {MAX_SHARDS.toLocaleString()} of {shown.length.toLocaleString()} shards — pick an index, or keep the ones not started.</div>}
            {shown.some((s) => s.state === "UNASSIGNED") && <div className="faint">Why exactly: GET /_cluster/allocation/explain in the Console.</div>}
          </div>
        )}
    </div>
  );
}

// ---------------------------------------------------------------- shared by templates and snapshots

const RO_TITLE = "Read only: this connection's profile only reads";

/** Deleting what can't come back: enabled once its name is typed. */
function TypeToDelete({ what, name, sub, onClose, run }: { what: string; name: string; sub: React.ReactNode; onClose(): void; run(): Promise<void> }) {
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const ok = typed.trim() === name;
  const go = async () => {
    if (!ok) return;
    setBusy(true); setErr(undefined);
    try { await run(); } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain title={`Delete the ${what} ${name}`} sub={sub} onClose={onClose} onSubmit={() => void go()}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn danger solid" disabled={busy || !ok}>{busy ? "Deleting…" : "Delete"}</button>
      </>}>
      <label className="f"><span className="vault-lbl">Type <span className="mono">{name}</span> to delete it</span><input className="input mono" autoFocus value={typed} spellCheck={false} onChange={(e) => setTyped(e.target.value)} /></label>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- templates (US-P1.2.1, US-P1.2.2)

interface IndexTemplate {
  index_patterns?: string[] | string; priority?: number; composed_of?: string[]; version?: number; data_stream?: unknown;
  template?: { settings?: unknown; mappings?: unknown; aliases?: unknown }; [k: string]: unknown;
}
interface TemplateItem { name: string; index_template: IndexTemplate }
type TplPage = "settings" | "mappings" | "aliases" | "all";
const patternsOf = (t: IndexTemplate) => (Array.isArray(t.index_patterns) ? t.index_patterns : t.index_patterns ? [t.index_patterns] : []);
/** What GET answers but PUT refuses. */
const STAMPS = ["created_date", "created_date_millis", "modified_date", "modified_date_millis"];
const putBody = (t: IndexTemplate) => Object.fromEntries(Object.entries(t).filter(([k]) => !STAMPS.includes(k)));
const TPL_START = JSON.stringify({
  index_patterns: ["logs-app-*"], priority: 200,
  template: { settings: { number_of_shards: 1 }, mappings: { properties: { "@timestamp": { type: "date" } } }, aliases: {} },
}, null, 2);

/** The composable index templates: listed, filtered, read; created, edited as JSON and deleted with write access. */
function Templates({ conn }: { conn: VaultEntry }) {
  const ro = !!conn.readOnly;
  const [items, setItems] = useState<TemplateItem[]>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [picked, setPicked] = useState<string>();
  const [ver, setVer] = useState(0);
  const [editing, setEditing] = useState<{ item?: TemplateItem }>();
  const [deleting, setDeleting] = useState<string>();
  useEffect(() => {
    const ac = new AbortController();
    setErr(undefined);
    es<{ index_templates?: TemplateItem[] }>(conn.id, "GET", "/_index_template", undefined, ac.signal)
      .then((r) => { if (!ac.signal.aborted) setItems((r?.index_templates ?? []).sort((a, b) => a.name.localeCompare(b.name))); },
        (e) => { if (!ac.signal.aborted && !isCancelled(e)) setErr(errMsg(e)); });
    return () => ac.abort();
  }, [conn.id, ver]);
  const needle = q.trim().toLowerCase();
  const shown = (items ?? []).filter((t) => !needle || t.name.toLowerCase().includes(needle) || patternsOf(t.index_template).some((p) => p.toLowerCase().includes(needle)));
  const cur = items?.find((t) => t.name === picked);
  const refresh = () => setVer((v) => v + 1);
  return (
    <div className="rds-browser">
      <div className="dbx-bar">
        <input className="input search rds-search" value={q} placeholder="Filter by name or index pattern" onChange={(e) => setQ(e.target.value)} />
        <span className="faint rds-count">{items ? `${shown.length} of ${items.length}` : ""}</span>
        <span className="spacer" />
        <button className="btn ghost sm icon" title="Refresh" onClick={refresh}><Icon name="refresh" size={12} /></button>
        <button className="btn primary sm" disabled={ro} title={ro ? RO_TITLE : "Create an index template"} onClick={() => setEditing({})}><Icon name="plus" size={12} />Template</button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="rds-split">
        <div className="rds-keys es-tpls">
          <div className="es-list-head"><span className="grow">Template · index patterns</span><span className="es-n">Priority</span></div>
          <div className="rds-keys-in">
            {!items ? !err && <div className="dbx-empty">Listing the index templates…</div>
              : !shown.length ? <div className="dbx-empty">{needle ? "No template matches." : "No index template yet."}</div>
              : shown.map((t) => (
                <div key={t.name} className={"rds-key" + (t.name === picked ? " sel" : "")} title={`${t.name} — ${patternsOf(t.index_template).join(", ")}`}
                  role="button" tabIndex={0} onClick={() => setPicked(t.name)} onKeyDown={keyClick(() => setPicked(t.name))}>
                  <span className="grow ellipsis"><span className="mono">{t.name}</span> <span className="faint mono">{patternsOf(t.index_template).join(", ")}</span></span>
                  <span className="es-n">{t.index_template.priority ?? "—"}</span>
                </div>
              ))}
          </div>
        </div>
        <div className="rds-detail">
          {cur
            ? <TemplateDetail key={cur.name} item={cur} ro={ro} onEdit={() => setEditing({ item: cur })} onDelete={() => setDeleting(cur.name)} />
            : <div className="dbx-empty">Pick a template to see its settings, mappings and aliases.</div>}
        </div>
      </div>
      {editing && <TemplateEditor conn={conn} item={editing.item} ro={ro} onClose={() => setEditing(undefined)} onSaved={(n) => { setEditing(undefined); setPicked(n); refresh(); }} />}
      {deleting && <TypeToDelete what="template" name={deleting} sub="Indices already made from it keep their settings and mappings; new ones no longer pick it up." onClose={() => setDeleting(undefined)}
        run={async () => {
          await es(conn.id, "DELETE", `/_index_template/${enc(deleting)}`);
          useApp.getState().notify(`Deleted the template ${deleting}`);
          if (picked === deleting) setPicked(undefined);
          setDeleting(undefined); refresh();
        }} />}
    </div>
  );
}

/** One template: its patterns and priority, and its settings, mappings and aliases as read-only JSON. */
function TemplateDetail({ item, ro, onEdit, onDelete }: { item: TemplateItem; ro: boolean; onEdit(): void; onDelete(): void }) {
  const [page, setPage] = useState<TplPage>("settings");
  const t = item.index_template;
  const json = JSON.stringify(page === "all" ? putBody(t) : t.template?.[page] ?? {}, null, 2);
  return (
    <div className="rds-kd">
      <div className="rds-kd-head">
        <span className="rds-kd-name mono ellipsis" title="Click to copy the name" role="button" tabIndex={0} onClick={() => void copyText(item.name, "the name")} onKeyDown={keyClick(() => void copyText(item.name, "the name"))}>{item.name}</span>
        <span className="spacer" />
        <Seg value={page} onChange={setPage} options={[{ v: "settings", label: "Settings" }, { v: "mappings", label: "Mappings" }, { v: "aliases", label: "Aliases" }, { v: "all", label: "JSON" }]} />
        <button className="btn ghost sm" title={ro ? "Read only: shown, not saved" : "Edit the template as JSON"} onClick={onEdit}><Icon name={ro ? "eye" : "edit"} size={12} />{ro ? "View" : "Edit"}</button>
        <button className="btn ghost sm icon" disabled={ro} title={ro ? RO_TITLE : "Delete the template…"} onClick={onDelete}><Icon name="trash" size={12} /></button>
      </div>
      <div className="rds-kd-meta">
        <span>Index patterns <b className="mono">{patternsOf(t).join(", ") || "—"}</b></span>
        <span>Priority <b>{t.priority ?? 0}</b></span>
        {t.version !== undefined && <span>Version <b>{t.version}</b></span>}
        {t.data_stream !== undefined && <span><b>Data stream</b></span>}
        {!!t.composed_of?.length && <span>Composed of <b className="mono">{t.composed_of.join(", ")}</b></span>}
      </div>
      {page !== "all" && !!t.composed_of?.length && <div className="faint es-note">Its component templates add their own {page} on top of these.</div>}
      <pre className="rds-pre es-json">{json}</pre>
    </div>
  );
}

/** A template as JSON: created (with its name), edited whole, or only read on a read-only profile. ES's refusal shows here, the text kept. */
function TemplateEditor({ conn, item, ro, onClose, onSaved }: { conn: VaultEntry; item?: TemplateItem; ro: boolean; onClose(): void; onSaved(name: string): void }) {
  const start = item ? JSON.stringify(putBody(item.index_template), null, 2) : TPL_START;
  const [name, setName] = useState(item?.name ?? "");
  const [t, setT] = useState(start);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const n = name.trim();
  const save = async () => {
    if (ro || !n) return;
    setBusy(true); setErr(undefined);
    try {
      const body = JSON.parse(t) as unknown; // a syntax error shows in the editor
      if (!body || typeof body !== "object" || Array.isArray(body)) throw new Error("An index template is a JSON object: { \"index_patterns\": [ … ], \"template\": { … } }");
      await es(conn.id, "PUT", `/_index_template/${enc(n)}`, body);
      useApp.getState().notify(`Saved the template ${n}`);
      onSaved(n);
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog wide plain title={ro ? `Index template ${item?.name ?? ""}` : item ? `Edit ${item.name}` : "New index template"} onClose={onClose} onSubmit={() => void save()}
      sub={ro ? "Read only: this connection's profile only reads." : item ? "Saved whole: indices made from now on pick it up, those already made keep theirs." : "New indices whose names match its patterns pick it up (the highest priority wins)."}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>{ro ? "Close" : "Cancel"}</button>
        {!ro && <button type="submit" className="btn primary" disabled={busy || !n || !t.trim() || (!!item && t === start)}>{busy ? "Saving…" : "Save"}</button>}
      </>}>
      {!item && <label className="f"><span className="vault-lbl">Name</span><input className="input mono" autoFocus value={name} placeholder="logs-app" spellCheck={false} onChange={(x) => setName(x.target.value)} /></label>}
      <textarea className="input mono es-docedit" autoFocus={!!item} readOnly={ro} value={t} spellCheck={false} onChange={(x) => setT(x.target.value)}
        onKeyDown={(x) => { if (x.key === "Enter" && (x.metaKey || x.ctrlKey)) { x.preventDefault(); void save(); } }} />
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- snapshots (US-P1.1.1, US-P1.1.2)

interface Repo { type?: string; settings?: Record<string, unknown> }
interface Snap {
  snapshot: string; state?: string; indices?: string[]; include_global_state?: boolean; reason?: string;
  start_time_in_millis?: number; end_time_in_millis?: number; duration_in_millis?: number;
  shards?: { total?: number; failed?: number; successful?: number }; failures?: { index?: string; shard_id?: number; reason?: string }[];
}
interface SnapStats { total?: { size_in_bytes?: number }; incremental?: { size_in_bytes?: number }; total_size_in_bytes?: number }
const REPO_START = `PUT /_snapshot/backups\n{\n  "type": "fs",\n  "settings": { "location": "/mnt/backups" }\n}`;
const fmtTime = (ms?: number) => (ms ? new Date(ms).toLocaleString() : "—");
/** A duration kept short: 840 ms, 12 s, 3 min 4 s, 1 h 2 min. */
function fmtDur(ms?: number) {
  if (ms === undefined || ms < 0) return "—";
  if (ms < 1000) return `${ms} ms`;
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s} s`;
  const m = Math.floor(s / 60);
  return m < 60 ? `${m} min ${s % 60} s` : `${Math.floor(m / 60)} h ${m % 60} min`;
}
const userIndex = (i: string) => !i.startsWith(".");

/** The snapshot repositories, and the snapshots of the one picked. */
function Snapshots({ conn, toConsole }: { conn: VaultEntry; toConsole(req: string): void }) {
  const [repos, setRepos] = useState<Record<string, Repo>>();
  const [err, setErr] = useState<string>();
  const [repo, setRepo] = useState<string>();
  const [ver, setVer] = useState(0);
  useEffect(() => {
    const ac = new AbortController();
    setErr(undefined);
    es<Record<string, Repo>>(conn.id, "GET", "/_snapshot", undefined, ac.signal)
      .then((r) => {
        if (ac.signal.aborted) return;
        const list = r ?? {};
        setRepos(list); setRepo((cur) => (cur && cur in list ? cur : Object.keys(list).sort()[0]));
      }, (e) => { if (!ac.signal.aborted && !isCancelled(e)) { setRepos(undefined); setErr(errMsg(e)); } });
    return () => ac.abort();
  }, [conn.id, ver]);
  const names = Object.keys(repos ?? {}).sort();
  return (
    <div className="rds-browser">
      <div className="dbx-bar">
        <b>Snapshots</b><span className="faint">{repos ? `${names.length} ${names.length === 1 ? "repository" : "repositories"}` : "Repositories and their snapshots"}</span>
        <span className="spacer" />
        <button className="btn ghost sm icon" title="Refresh" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {!repos ? !err && <div className="dbx-empty">Listing the snapshot repositories…</div>
        : !names.length ? (
          <div className="dbx-empty es-empty">
            <div>No snapshot repository yet. Register one (a shared file system, S3, GCS or Azure) with PUT /_snapshot/…, then its snapshots show here.</div>
            <button className="btn ghost sm" onClick={() => toConsole(REPO_START)}><Icon name="terminal" size={12} />Register one in the Console…</button>
          </div>
        ) : (
          <div className="rds-split">
            <div className="rds-keys es-repos">
              <div className="es-list-head"><span className="grow">Repository</span><span className="es-n">Type</span></div>
              <div className="rds-keys-in">
                {names.map((n) => (
                  <div key={n} className={"rds-key" + (n === repo ? " sel" : "")} title={`${n} — ${repos[n].type ?? "?"} ${JSON.stringify(repos[n].settings ?? {})}`}
                    role="button" tabIndex={0} onClick={() => setRepo(n)} onKeyDown={keyClick(() => setRepo(n))}>
                    <Icon name="database" size={12} /><span className="grow ellipsis mono">{n}</span><span className="es-n">{repos[n].type ?? "—"}</span>
                  </div>
                ))}
              </div>
            </div>
            <div className="rds-detail">
              {repo && repos[repo] ? <RepoSnapshots key={repo} conn={conn} repo={repo} info={repos[repo]} /> : <div className="dbx-empty">Pick a repository.</div>}
            </div>
          </div>
        )}
    </div>
  );
}

/** A repository's snapshots, newest first: made, restored and deleted with write access; a running one followed until it ends. */
function RepoSnapshots({ conn, repo, info }: { conn: VaultEntry; repo: string; info: Repo }) {
  const ro = !!conn.readOnly;
  const [snaps, setSnaps] = useState<Snap[]>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [picked, setPicked] = useState<string>();
  const [ver, setVer] = useState(0);
  const [dlg, setDlg] = useState<{ kind: "create" } | { kind: "restore" | "delete"; snap: Snap }>();
  useEffect(() => {
    const ac = new AbortController();
    es<{ snapshots?: Snap[] }>(conn.id, "GET", `/_snapshot/${enc(repo)}/_all`, undefined, ac.signal)
      .then((r) => { if (!ac.signal.aborted) { setSnaps((r?.snapshots ?? []).sort((a, b) => (b.start_time_in_millis ?? 0) - (a.start_time_in_millis ?? 0))); setErr(undefined); } },
        (e) => { if (!ac.signal.aborted && !isCancelled(e)) setErr(errMsg(e)); });
    return () => ac.abort();
  }, [conn.id, repo, ver]);
  // A snapshot running: the list follows it until it ends (SUCCESS, PARTIAL or FAILED).
  const running = (snaps ?? []).some((s) => s.state === "IN_PROGRESS");
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => setVer((v) => v + 1), 3000);
    return () => clearInterval(t);
  }, [running]);
  const refresh = () => setVer((v) => v + 1);
  const needle = q.trim().toLowerCase();
  const shown = (snaps ?? []).filter((s) => !needle || s.snapshot.toLowerCase().includes(needle) || (s.indices ?? []).some((i) => i.toLowerCase().includes(needle)));
  const cur = snaps?.find((s) => s.snapshot === picked);
  const settings = Object.entries(info.settings ?? {});
  return (
    <div className="rds-kd">
      <div className="rds-kd-head">
        <Icon name="database" size={13} />
        <span className="rds-kd-name mono ellipsis" title="Click to copy the name" role="button" tabIndex={0} onClick={() => void copyText(repo, "the name")} onKeyDown={keyClick(() => void copyText(repo, "the name"))}>{repo}</span>
        <span className="chip sm">{info.type ?? "?"}</span>
        <span className="spacer" />
        <input className="input search rds-ifilter" value={q} placeholder="Filter snapshots and indices" onChange={(e) => setQ(e.target.value)} />
        <button className="btn primary sm" disabled={ro} title={ro ? RO_TITLE : "Snapshot chosen indices into this repository"} onClick={() => setDlg({ kind: "create" })}><Icon name="plus" size={12} />Snapshot</button>
      </div>
      {settings.length > 0 && <div className="rds-kd-meta">{settings.map(([k, v]) => <span key={k}>{k} <b className="mono">{typeof v === "string" ? v : JSON.stringify(v)}</b></span>)}</div>}
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {!snaps ? !err && <div className="dbx-empty">Listing the snapshots…</div>
        : !shown.length ? <div className="dbx-empty">{needle ? "No snapshot matches." : "No snapshot in this repository yet."}</div>
        : (
          <div className="rds-an-in">
            <table className="rds-table">
              <thead><tr><th>Snapshot</th><th style={{ width: 120 }}>State</th><th className="num" style={{ width: 70 }}>Indices</th><th style={{ width: 180 }}>Started</th><th className="num" style={{ width: 100 }}>Duration</th><th style={{ width: 70 }} /></tr></thead>
              <tbody>{shown.map((s) => (
                <tr key={s.snapshot} className={"rds-link" + (s.snapshot === picked ? " sel" : "")} title="Show its indices, shards and size" onClick={() => setPicked(s.snapshot === picked ? undefined : s.snapshot)}>
                  <td className="mono">{s.snapshot}</td>
                  <td><span className={stateCls(s.state)}>{s.state ?? "?"}</span></td>
                  <td className="num">{s.indices?.length ?? "—"}</td>
                  <td className="faint">{fmtTime(s.start_time_in_millis)}</td>
                  <td className="num">{s.state === "IN_PROGRESS" ? "running" : fmtDur(s.duration_in_millis)}</td>
                  <td className="es-acts" onClick={(e) => e.stopPropagation()}>
                    <button className="btn ghost xs icon" disabled={ro || s.state === "IN_PROGRESS"} title={ro ? RO_TITLE : "Restore…"} onClick={() => setDlg({ kind: "restore", snap: s })}><Icon name="history" size={11} /></button>
                    <button className="btn ghost xs icon" disabled={ro} title={ro ? RO_TITLE : "Delete…"} onClick={() => setDlg({ kind: "delete", snap: s })}><Icon name="trash" size={11} /></button>
                  </td>
                </tr>
              ))}</tbody>
            </table>
            {cur && <SnapDetail key={cur.snapshot} conn={conn} repo={repo} snap={cur} />}
          </div>
        )}
      {running && <div className="dbx-foot"><span className="spinner" /><span>A snapshot is running — the list follows it every 3 s.</span></div>}
      {dlg?.kind === "create" && <CreateSnapshot conn={conn} repo={repo} onClose={() => setDlg(undefined)} onDone={(n) => { setDlg(undefined); setPicked(n); refresh(); }} />}
      {dlg?.kind === "restore" && <RestoreSnapshot conn={conn} repo={repo} snap={dlg.snap} onClose={() => setDlg(undefined)} />}
      {dlg?.kind === "delete" && <TypeToDelete what="snapshot" name={dlg.snap.snapshot} sub={<>Its files are removed from <span className="mono">{repo}</span> (what other snapshots share stays); it can't be restored afterwards.</>} onClose={() => setDlg(undefined)}
        run={async () => {
          const n = dlg.snap.snapshot;
          await es(conn.id, "DELETE", `/_snapshot/${enc(repo)}/${enc(n)}`);
          useApp.getState().notify(`Deleted the snapshot ${n}`);
          if (picked === n) setPicked(undefined);
          setDlg(undefined); refresh();
        }} />}
    </div>
  );
}

/** The picked snapshot: its indices, shards, failures and size (read from _status). */
function SnapDetail({ conn, repo, snap }: { conn: VaultEntry; repo: string; snap: Snap }) {
  const [stats, setStats] = useState<SnapStats>();
  const [err, setErr] = useState<string>();
  useEffect(() => {
    const ac = new AbortController();
    es<{ snapshots?: { stats?: SnapStats }[] }>(conn.id, "GET", `/_snapshot/${enc(repo)}/${enc(snap.snapshot)}/_status`, undefined, ac.signal)
      .then((r) => { if (!ac.signal.aborted) { setStats(r?.snapshots?.[0]?.stats ?? {}); setErr(undefined); } },
        (e) => { if (!ac.signal.aborted && !isCancelled(e)) setErr(errMsg(e)); });
    return () => ac.abort();
  }, [conn.id, repo, snap.snapshot, snap.state]);
  const size = stats?.total?.size_in_bytes ?? stats?.total_size_in_bytes;
  const inc = stats?.incremental?.size_in_bytes;
  const sh = snap.shards;
  return (
    <div className="es-snap">
      <h3 className="dbx-h mono">{snap.snapshot}</h3>
      <div className="rds-kd-meta">
        <span>Started <b>{fmtTime(snap.start_time_in_millis)}</b></span>
        <span>Ended <b>{fmtTime(snap.end_time_in_millis)}</b></span>
        <span>Shards <b>{sh ? `${fmtN(sh.successful)} of ${fmtN(sh.total)}${sh.failed ? ` · ${fmtN(sh.failed)} failed` : ""}` : "—"}</b></span>
        <span title={err}>Size <b>{err ? "—" : !stats ? "…" : fmtSize(size)}</b>{inc !== undefined && <> · <b>{fmtSize(inc)}</b> new in it</>}</span>
        <span>Cluster state <b>{snap.include_global_state ? "included" : "not included"}</b></span>
      </div>
      {snap.reason && <div className="faint">{snap.reason}</div>}
      <div className="es-chips">{(snap.indices ?? []).slice().sort().map((i) => <span key={i} className="chip sm mono">{i}</span>)}</div>
      {!!snap.failures?.length && <>
        <h3 className="dbx-h">Failures</h3>
        <table className="rds-table">
          <thead><tr><th>Index</th><th className="num" style={{ width: 60 }}>Shard</th><th>Why</th></tr></thead>
          <tbody>{snap.failures.map((f, i) => <tr key={i}><td className="mono">{f.index ?? "—"}</td><td className="num">{f.shard_id ?? "—"}</td><td className="mono faint">{f.reason ?? "—"}</td></tr>)}</tbody>
        </table>
      </>}
    </div>
  );
}

/** Indices to tick, with a filter over them. */
function IndexPicks({ list, chosen, onChange }: { list?: string[]; chosen: string[]; onChange(c: string[]): void }) {
  const [q, setQ] = useState("");
  const needle = q.trim().toLowerCase();
  const shown = (list ?? []).filter((i) => !needle || i.toLowerCase().includes(needle));
  const flip = (i: string) => onChange(chosen.includes(i) ? chosen.filter((x) => x !== i) : [...chosen, i]);
  return (
    <div className="f">
      <div className="es-picks-bar">
        <span className="vault-lbl grow">Indices · {chosen.length} of {list?.length ?? 0} picked</span>
        <input className="input search rds-ifilter" value={q} placeholder="Filter" onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") e.preventDefault(); }} />
        <button type="button" className="btn ghost xs" disabled={!shown.length} onClick={() => onChange([...new Set([...chosen, ...shown])])}>All shown</button>
        <button type="button" className="btn ghost xs" disabled={!chosen.length} onClick={() => onChange([])}>None</button>
      </div>
      <div className="es-picks">
        {!list ? <div className="es-pick faint">Listing the indices…</div>
          : !shown.length ? <div className="es-pick faint">{needle ? "No index matches." : "No index."}</div>
          : shown.map((i) => <label key={i} className="es-pick"><input type="checkbox" checked={chosen.includes(i)} onChange={() => flip(i)} /><span className="mono ellipsis">{i}</span></label>)}
      </div>
    </div>
  );
}

/** A snapshot of chosen indices, started (not waited for): the list follows it to SUCCESS or FAILED. */
function CreateSnapshot({ conn, repo, onClose, onDone }: { conn: VaultEntry; repo: string; onClose(): void; onDone(name: string): void }) {
  const [name, setName] = useState(() => "snapshot-" + new Date().toISOString().slice(0, 19).replace(/[T:]/g, "-"));
  const [list, setList] = useState<string[]>();
  const [chosen, setChosen] = useState<string[]>([]);
  const [global, setGlobal] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  useEffect(() => {
    const ac = new AbortController();
    es<Row[]>(conn.id, "GET", "/_cat/indices?format=json&h=index&expand_wildcards=open,closed", undefined, ac.signal)
      .then((r) => { if (!ac.signal.aborted) setList((r ?? []).map((x) => x.index ?? "").filter((i) => i && userIndex(i)).sort((a, b) => a.localeCompare(b, undefined, { numeric: true }))); },
        (e) => { if (!ac.signal.aborted && !isCancelled(e)) { setList([]); setErr(errMsg(e)); } });
    return () => ac.abort();
  }, [conn.id]);
  const n = name.trim();
  const save = async () => {
    if (!n || !chosen.length) return;
    setBusy(true); setErr(undefined);
    try {
      await es(conn.id, "PUT", `/_snapshot/${enc(repo)}/${enc(n)}`, { indices: chosen.join(","), include_global_state: global, ignore_unavailable: true });
      useApp.getState().notify(`Started the snapshot ${n}`);
      onDone(n);
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog wide plain title="Create snapshot" sub={<>Into <span className="mono">{repo}</span>; only what changed since the last snapshot is copied.</>} onClose={onClose} onSubmit={() => void save()}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn primary" disabled={busy || !n || !chosen.length}>{busy ? "Starting…" : "Create snapshot"}</button>
      </>}>
      <label className="f"><span className="vault-lbl">Name (lowercase, no spaces)</span><input className="input mono" autoFocus value={name} spellCheck={false} onChange={(e) => setName(e.target.value.toLowerCase())} /></label>
      <IndexPicks list={list} chosen={chosen} onChange={setChosen} />
      <label className="rds-auto" title="Templates, persistent settings, ingest pipelines…"><input type="checkbox" checked={global} onChange={(e) => setGlobal(e.target.checked)} />Include the cluster state</label>
      <ErrLine err={err} />
    </Dialog>
  );
}

/** Restoring a snapshot's indices, under their names or with a prefix. */
function RestoreSnapshot({ conn, repo, snap, onClose }: { conn: VaultEntry; repo: string; snap: Snap; onClose(): void }) {
  const list = useMemo(() => (snap.indices ?? []).slice().sort((a, b) => a.localeCompare(b, undefined, { numeric: true })), [snap]);
  const [chosen, setChosen] = useState<string[]>(() => list.filter(userIndex));
  const [rename, setRename] = useState(false);
  const [prefix, setPrefix] = useState("restored-");
  const [global, setGlobal] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const pre = prefix.trim();
  const save = async () => {
    if (!chosen.length || (rename && !pre)) return;
    setBusy(true); setErr(undefined);
    try {
      const body: Record<string, unknown> = { indices: chosen.join(","), include_global_state: global };
      if (rename) { body.rename_pattern = "(.+)"; body.rename_replacement = pre + "$1"; }
      await es(conn.id, "POST", `/_snapshot/${enc(repo)}/${enc(snap.snapshot)}/_restore`, body);
      useApp.getState().notify(`Restoring ${chosen.length} ${chosen.length === 1 ? "index" : "indices"} from ${snap.snapshot} — the Shards page shows how far it is`);
      onClose();
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog wide plain title={`Restore ${snap.snapshot}`} sub="An open index can't be restored over: close or delete it first, or restore under new names. What's restored is written into the cluster." onClose={onClose} onSubmit={() => void save()}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn primary" disabled={busy || !chosen.length || (rename && !pre)}>{busy ? "Restoring…" : "Restore"}</button>
      </>}>
      <IndexPicks list={list} chosen={chosen} onChange={setChosen} />
      <label className="rds-auto"><input type="checkbox" checked={rename} onChange={(e) => setRename(e.target.checked)} />Restore under new names</label>
      {rename && <label className="f"><span className="vault-lbl">Prefix — orders comes back as {pre || "…"}orders</span><input className="input mono" value={prefix} spellCheck={false} onChange={(e) => setPrefix(e.target.value)} /></label>}
      <label className="rds-auto" title="Templates, persistent settings, ingest pipelines… — they replace the cluster's own"><input type="checkbox" checked={global} onChange={(e) => setGlobal(e.target.checked)} />Restore the cluster state too</label>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- console

interface ConReq { method: string; path: string; body: string; line: number }
interface ConRun { id: number; at: number; req: ConReq; res?: ESResponse; err?: string }
const METHOD_LINE = /^\s*(GET|POST|PUT|DELETE|HEAD|PATCH)\s+(\S.*)$/i;
const COMMENT = /^\s*(#|\/\/)/;

/** Requests as Dev Tools writes them: a METHOD path line, then its body (JSON, or NDJSON lines for _bulk); # lines are comments. */
function parseConsole(text: string): ConReq[] {
  const out: ConReq[] = [];
  let cur: ConReq | undefined;
  let body: string[] = [];
  const flush = () => { if (cur) out.push({ ...cur, body: body.join("\n").trim() }); body = []; };
  text.split("\n").forEach((l, i) => {
    const m = METHOD_LINE.exec(l);
    if (m) { flush(); cur = { method: m[1].toUpperCase(), path: m[2].trimEnd(), body: "", line: i }; return; }
    if (cur && !COMMENT.test(l)) body.push(l);
  });
  flush();
  return out;
}

const CON_HINT = "Requests as text, a method and a path then a JSON body — ⌘↵ runs the one at the cursor (or the ones selected), ⇧⌘↵ all of them:\n\nGET /_cluster/health\n\nGET /_cat/indices?v&s=index\n\nPOST /my-index/_search\n{\n  \"query\": { \"match\": { \"title\": \"hello\" } },\n  \"size\": 10\n}";
let conSeq = 0;
const codeCls = (s: number) => "es-code" + (s < 300 ? " ok" : s >= 400 ? " bad" : "");
const shownBody = (r: ESResponse) => (r.body.length > 2_000_000 ? r.body.slice(0, 2_000_000) + "\n…" : pretty(r.body));

function Console({ tab, conn }: { tab: DBTab; conn: VaultEntry }) {
  const [runs, setRuns] = useState<ConRun[]>([]);
  const [running, setRunning] = useState<AbortController>();
  const box = useRef<HTMLTextAreaElement>(null);
  const text = tab.sql ?? "";
  const reqs = useMemo(() => parseConsole(text), [text]);
  /** The requests the selection touches; none selected: the one the cursor is in (else the next one). */
  const atCursor = (): ConReq[] => {
    const el = box.current;
    if (!el) return reqs.slice(0, 1);
    const lineOf = (i: number) => el.value.slice(0, i).split("\n").length - 1;
    const a = lineOf(el.selectionStart), b = lineOf(el.selectionEnd);
    const hit = reqs.filter((r, i) => r.line <= b && (reqs[i + 1]?.line ?? Infinity) > a);
    if (hit.length) return hit;
    const next = reqs.find((r) => r.line >= a);
    return next ? [next] : [];
  };
  const run = async (list: ConReq[]) => {
    if (!list.length || running) return;
    if (!(await okToChange(conn.id, list.map((r) => `${r.method} ${r.path}`).join("\n"), true))) return; // a DELETE asks everywhere; on production, any change
    const ac = new AbortController();
    setRunning(ac);
    try {
      for (const req of list) {
        if (ac.signal.aborted) break;
        const id = ++conSeq;
        setRuns((r) => [{ id, at: Date.now(), req }, ...r].slice(0, 50));
        try {
          const res = await api.esRequest(conn.id, { method: req.method, path: req.path, body: req.body || undefined }, ac.signal);
          setRuns((r) => r.map((x) => (x.id === id ? { ...x, res } : x)));
        } catch (e) {
          setRuns((r) => r.map((x) => (x.id === id ? { ...x, err: isCancelled(e) ? "Stopped." : errMsg(e) } : x)));
        }
      }
    } finally { setRunning(undefined); }
  };
  return (
    <div className="rds-wb es-con">
      <div className="rds-wb-ed">
        <textarea ref={box} className="textarea mono" value={text} spellCheck={false} placeholder={CON_HINT}
          onChange={(e) => useDB.getState().patchTab(tab.id, { sql: e.target.value })}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); void run(e.shiftKey ? reqs : atCursor()); return; }
            if (e.key === "Tab" && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey) {
              e.preventDefault();
              const el = e.currentTarget, s = el.selectionStart;
              useDB.getState().patchTab(tab.id, { sql: el.value.slice(0, s) + "  " + el.value.slice(el.selectionEnd) });
              requestAnimationFrame(() => { el.selectionStart = el.selectionEnd = s + 2; });
            }
          }} />
        <div className="rds-wb-bar">
          <span className="faint">{reqs.length ? `${reqs.length} request${reqs.length === 1 ? "" : "s"}` : "No request yet — a line like GET /_search starts one"}</span>
          <span className="spacer" />
          {runs.length > 0 && <button className="btn ghost sm" onClick={() => setRuns([])}><Icon name="eraser" size={12} />Clear</button>}
          {running
            ? <button className="btn sm" onClick={() => running.abort()}><Icon name="stop" size={12} />Stop</button>
            : <>
              <button className="btn ghost sm" disabled={!reqs.length} title="Every request, in order (⇧⌘↵)" onClick={() => void run(reqs)}>Run all</button>
              <button className="btn primary sm" disabled={!reqs.length} title="The request at the cursor, or the ones selected" onClick={() => void run(atCursor())}><Icon name="play" size={12} />Run ⌘↵</button>
            </>}
        </div>
      </div>
      <div className="rds-wb-out">
        {!runs.length && <div className="dbx-empty">Responses show here, the newest on top.</div>}
        {runs.map((r) => {
          const out = r.err ?? (r.res ? shownBody(r.res) : "");
          return (
            <div key={r.id} className="rds-card">
              <div className="rds-card-head">
                {r.res ? <span className={codeCls(r.res.status)}>{r.res.status}</span> : <Icon name={r.err ? "alert" : "clock"} size={12} />}
                <span className="mono ellipsis grow" title={r.req.body ? `${r.req.method} ${r.req.path}\n${r.req.body}` : undefined}>{r.req.method} {r.req.path}</span>
                <span className="faint">{r.res ? `${r.res.ms} ms · ` : ""}{new Date(r.at).toLocaleTimeString()}</span>
                <button className="btn ghost xs icon" title="Run again" disabled={!!running} onClick={() => void run([r.req])}><Icon name="refresh" size={11} /></button>
                <button className="btn ghost xs icon" title="Copy the response" disabled={!out} onClick={() => void copyText(out, "the response")}><Icon name="copy" size={11} /></button>
                <button className="btn ghost xs icon" title="Remove" onClick={() => setRuns((x) => x.filter((y) => y.id !== r.id))}><Icon name="x" size={11} /></button>
              </div>
              {r.err ? <pre className="rds-out err">{r.err}</pre>
                : !r.res ? <pre className="rds-out faint">Running…</pre>
                : <pre className={"rds-out" + (r.res.status >= 400 ? " err" : "")}>{out || (r.req.method === "HEAD" ? (r.res.status < 300 ? "It exists." : "It doesn't exist.") : "(no body)")}{r.res.cut ? "\n\n— cut at 32 MB —" : ""}</pre>}
            </div>
          );
        })}
      </div>
    </div>
  );
}
