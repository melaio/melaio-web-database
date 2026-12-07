// Redis in the Database tool, laid out like RedisInsight: the Browser (keys
// scanned by pattern and type, as a list or as a tree split on ":", and the
// picked key's value, read and edited as its type wants), the Workbench
// (commands as redis-cli takes them, replies as it prints them), Analysis
// (INFO at a glance, the keyspace, the busiest commands, the slow log) and
// Pub/Sub (listen to channels or patterns, publish).
import "../styles/redis.css";
import { useEffect, useMemo, useRef, useState } from "react";
import { Icon } from "../components/Icon";
import { Select } from "../components/Select";
import { Seg } from "../components/Seg";
import { askText, openMenu } from "../lib/menu";
import { clamp, dragX, loadNum, saveNum } from "../lib/resize";
import { api, errMsg, isCancelled } from "../lib/ipc";
import { keyClick } from "../lib/a11y";
import { okToChange } from "../lib/dbguard";
import type { DBInfo, RedisCmdReq, RedisExecRes, RedisInfo, RedisItem, RedisKey, RedisKeyValue, RedisMessage, RedisValue, VaultEntry } from "../lib/types";
import { useApp } from "../store/shell";
import { copyText } from "../store/conns";
import { useDB, type DBTab, type RedisPage } from "../store/db";
import { Dialog, ErrLine } from "./ssh/parts";

/** api.redisCmd for the Browser's edits — on a production connection, asked first when they change something. */
async function redisCmd(conn: string, req: RedisCmdReq): Promise<RedisValue[]> {
  if (!(await okToChange(conn, req.cmds.map((a) => a.map((x) => JSON.stringify(x)).join(" ")).join("\n")))) throw new Error("Cancelled — nothing ran.");
  return api.redisCmd(conn, req);
}

const PAGES: { v: RedisPage; label: string; icon: string; title: string }[] = [
  { v: "browser", label: "Browser", icon: "key", title: "Keys by pattern and type, and their values" },
  { v: "workbench", label: "Workbench", icon: "terminal", title: "Commands, as redis-cli takes them" },
  { v: "analysis", label: "Analysis", icon: "chart", title: "INFO, the keyspace, the busiest commands, the slow log" },
  { v: "pubsub", label: "Pub/Sub", icon: "send", title: "Listen to channels, publish messages" },
];

const TYPES = [
  { v: "string", label: "String" }, { v: "hash", label: "Hash" }, { v: "list", label: "List" }, { v: "set", label: "Set" },
  { v: "zset", label: "Sorted set" }, { v: "stream", label: "Stream" }, { v: "ReJSON-RL", label: "JSON" },
];
const TypeBadge = ({ t }: { t: string }) => <span className={"rds-type t-" + t.replace(/[^a-z]/gi, "").toLowerCase()} title={t}>{t === "ReJSON-RL" ? "JSON" : t.toUpperCase()}</span>;

function fmtTTL(ms: number) {
  if (ms < 0) return "No limit";
  const s = Math.ceil(ms / 1000);
  return s < 60 ? `${s} s` : s < 3600 ? `${Math.floor(s / 60)} min` : s < 86400 ? `${Math.floor(s / 3600)} h` : `${Math.floor(s / 86400)} d`;
}
/** A folder's share of the keys loaded, as the tree shows it beside the count. */
const fmtPct = (n: number, all: number) => {
  const p = all ? (n / all) * 100 : 0;
  return p < 0.1 ? "<0.1%" : p < 10 ? p.toFixed(1) + "%" : Math.round(p) + "%";
};
const fmtSize = (b: number) => (b < 0 ? "—" : b < 1024 ? `${b} B` : b < 1 << 20 ? `${(b / 1024).toFixed(1)} KB` : `${(b / (1 << 20)).toFixed(1)} MB`);
function fmtUptime(s: number) {
  return s < 3600 ? `${Math.floor(s / 60)} min` : s < 86400 ? `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min` : `${Math.floor(s / 86400)} d ${Math.floor((s % 86400) / 3600)} h`;
}
const fmtUs = (us: number) => (us < 1000 ? `${us.toFixed(us < 10 ? 2 : 0)} µs` : us < 1e6 ? `${(us / 1000).toFixed(1)} ms` : `${(us / 1e6).toFixed(1)} s`);
/** A filter typed without * ? [ finds the names containing it. */
const globOf = (s: string) => { const t = s.trim(); return !t ? "" : /[*?[\\]/.test(t) ? t : `*${t}*`; };

/** A command's argument; one shown escaped (bin: not UTF-8) goes back as its bytes. */
type Arg = string | { s: string; bin?: boolean };
function cmds(db: number, ...list: Arg[][]): RedisCmdReq {
  const bin: [number, number][] = [];
  const out = list.map((c, i) => c.map((a, j) => { if (typeof a === "string") return a; if (a.bin) bin.push([i, j]); return a.s; }));
  return { db, cmds: out, bin };
}
const fail = (msg: string) => useApp.getState().fail(new Error(msg));

/** A reply as redis-cli prints it. */
function cliText(v: RedisValue, pad = ""): string {
  switch (v.k) {
    case "nil": return "(nil)";
    case "int": return `(integer) ${v.i ?? 0}`;
    case "err": return `(error) ${v.s ?? ""}`;
    case "status": return v.s ?? "";
    case "str": return v.bin ? `"${v.s ?? ""}"` : JSON.stringify(v.s ?? "");
    default: {
      const a = v.a ?? [];
      if (!a.length) return "(empty array)";
      const w = String(a.length).length;
      return a.map((x, i) => { const n = `${String(i + 1).padStart(w)}) `; return (i ? pad : "") + n + cliText(x, pad + " ".repeat(n.length)); }).join("\n");
    }
  }
}

// ---------------------------------------------------------------- the tab

/** The pages of a Redis connection, under it in the sidebar. */
export function RedisNav({ conn }: { conn: VaultEntry }) {
  const tab = useDB((d) => d.tabs.find((t) => t.id === d.active));
  const D = useDB.getState();
  return (
    <>
      {PAGES.map((p) => (
        <div key={p.v} className={"dbx-node schema" + (tab?.kind === "redis" && tab.conn === conn.id && (tab.rpage ?? "browser") === p.v ? " here" : "")} title={p.title} role="button" tabIndex={0} onClick={() => D.openRedis(conn.id, p.v)} onKeyDown={keyClick(() => D.openRedis(conn.id, p.v))}>
          <Icon name={p.icon} size={12} /><span className="grow ellipsis">{p.label}</span>
        </div>
      ))}
    </>
  );
}

/** A Redis connection's tab: its pages, each kept mounted once opened (keys found, replies, messages stay). */
export function RedisWorkspace({ tab, conn, info }: { tab: DBTab; conn: VaultEntry; info: DBInfo }) {
  const page = tab.rpage ?? "browser";
  const db = tab.rdb ?? (Number(info.database) || 0);
  const D = useDB.getState();
  const setDb = (n: number) => D.patchTab(tab.id, { rdb: n });
  const go = (p: RedisPage) => D.patchTab(tab.id, { rpage: p });
  const [seen, setSeen] = useState<RedisPage[]>([page]);
  useEffect(() => { setSeen((s) => (s.includes(page) ? s : [...s, page])); }, [page]);
  const pane = (p: RedisPage, el: React.ReactNode) => seen.includes(p) && <div className={"rds-page" + (p === page ? "" : " off")}>{el}</div>;
  return (
    <div className="rds">
      <div className="rds-nav">
        {PAGES.map((p) => <button key={p.v} className={"rds-navb" + (p.v === page ? " on" : "")} title={p.title} onClick={() => go(p.v)}><Icon name={p.icon} size={13} />{p.label}</button>)}
        <span className="spacer" />
        <span className="faint rds-ver">Redis {info.version || "?"}{info.via ? ` · through ${info.via}` : ""}</span>
      </div>
      {pane("browser", <Browser tab={tab} conn={conn} info={info} db={db} setDb={setDb} />)}
      {pane("workbench", <Workbench tab={tab} conn={conn} db={db} setDb={setDb} />)}
      {pane("analysis", <Analysis conn={conn} onDb={(n) => { setDb(n); go("browser"); }} />)}
      {pane("pubsub", <PubSub conn={conn} />)}
    </div>
  );
}

// ---------------------------------------------------------------- browser

const KEYS_W = "melaio:redis:keysW", KEYS_W_DEF = 420;

interface Folder { name: string; path: string; folders: Map<string, Folder>; keys: { k: RedisKey; leaf: string }[]; n: number }
/** Keys as folders split on ":", as RedisInsight's tree shows them. */
function keyTree(keys: RedisKey[]): Folder {
  const root: Folder = { name: "", path: "", folders: new Map(), keys: [], n: 0 };
  for (const k of keys) {
    const parts = k.key.split(":");
    let f = root;
    f.n++;
    for (let i = 0; i < parts.length - 1; i++) {
      let c = f.folders.get(parts[i]);
      if (!c) { c = { name: parts[i], path: f.path + parts[i] + ":", folders: new Map(), keys: [], n: 0 }; f.folders.set(parts[i], c); }
      c.n++;
      f = c;
    }
    f.keys.push({ k, leaf: parts[parts.length - 1] });
  }
  return root;
}

/** Redis Browsers, for the app session (by tab id): coming back to the Database tool shows the keys found and the one picked, without scanning again. */
type BrowserView = { db: number; text: string; match: string; type: string; keys: RedisKey[]; cursor: string; total?: number; scanned: number; sel?: RedisKey; open: Record<string, boolean> };
export const redisViews = new Map<string, BrowserView>();

function Browser({ tab, conn, info, db, setDb }: { tab: DBTab; conn: VaultEntry; info: DBInfo; db: number; setDb(n: number): void }) {
  const view = tab.rview ?? "list";
  const was = redisViews.get(tab.id);
  const saved = was?.db === db ? was : undefined; // as it was when the Database tool was left
  const [text, setText] = useState(saved?.text ?? "");
  const [match, setMatch] = useState(saved?.match ?? "*");
  const [type, setType] = useState(saved?.type ?? "");
  const [keys, setKeys] = useState<RedisKey[]>(saved?.keys ?? []);
  const [cursor, setCursor] = useState(saved?.cursor ?? "0");
  const [total, setTotal] = useState<number | undefined>(saved?.total);
  const [scanned, setScanned] = useState(saved?.scanned ?? 0); // about how many keys the search went through
  const split = useRef<HTMLDivElement>(null);
  const [keysW, setKeysW] = useState(() => loadNum(KEYS_W, KEYS_W_DEF)); // the key list's width (px), kept for every Redis tab
  /** Drags the line between the keys and the value (double-click: back to the default). */
  const resize = (e: React.PointerEvent) => {
    const w0 = keysW, max = Math.max(220, (split.current?.clientWidth ?? 1200) - 280);
    let w = w0;
    dragX(e, (dx) => { w = clamp(w0 + dx, 220, max); setKeysW(w); }, () => saveNum(KEYS_W, w));
  };
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [sel, setSel] = useState<RedisKey | undefined>(saved?.sel);
  const [adding, setAdding] = useState(false);
  const [open, setOpen] = useState<Record<string, boolean>>(saved?.open ?? {});
  const [ver, setVer] = useState(0);
  const ac = useRef<AbortController | undefined>(undefined);
  const scan = async (more: boolean) => {
    ac.current?.abort();
    const a = new AbortController();
    ac.current = a;
    setBusy(true); setErr(undefined);
    // A filter matching few keys may need the whole keyspace read: pages go on by
    // themselves until 500 keys are found or the scan is through (Stop ends it).
    let cur = more ? cursor : "0", found = 0, seen = more ? scanned : 0, fresh = !more;
    if (fresh) { setKeys([]); setCursor("0"); setScanned(0); }
    try {
      do {
        const r = await api.redisScan(conn.id, { db, cursor: cur, match, type, count: 500 }, a.signal);
        if (a.signal.aborted) return;
        const first = fresh;
        fresh = false;
        cur = r.cursor; found += r.keys.length;
        seen = cur === "0" ? r.total : Math.min(r.total, seen + (r.scanned ?? 0));
        setKeys((k) => { const base = first ? [] : k; const have = new Set(base.map((x) => x.key)); return [...base, ...r.keys.filter((x) => !have.has(x.key))]; });
        setCursor(cur); setTotal(r.total); setScanned(seen);
      } while (cur !== "0" && found < 500);
    } catch (e) { if (!a.signal.aborted && !isCancelled(e)) setErr(errMsg(e)); }
    finally { if (ac.current === a) setBusy(false); }
  };
  const stop = () => { ac.current?.abort(); setBusy(false); };
  // Restored: the keys on screen are what was found — no need to scan again.
  const skip = useRef(saved?.total !== undefined);
  useEffect(() => { if (skip.current) { skip.current = false; return; } void scan(false); }, [conn.id, db, match, type, ver]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => () => ac.current?.abort(), []);
  const dbWas = useRef(db);
  useEffect(() => { if (dbWas.current !== db) { dbWas.current = db; setSel(undefined); } }, [db]);
  useEffect(() => { redisViews.set(tab.id, { db, text, match, type, keys, cursor, total, scanned, sel, open }); });
  const search = () => { setMatch(globOf(text) || "*"); setVer((v) => v + 1); };
  const tree = useMemo(() => (view === "tree" ? keyTree(keys) : undefined), [keys, view]);
  // The key picked stays in sight as the view changes (list ↔ tree) or the tab comes back: the tree opens its folders.
  const keysIn = useRef<HTMLDivElement>(null);
  const reveal = useRef(false);
  useEffect(() => {
    if (!sel) return;
    reveal.current = true;
    if (view !== "tree") return;
    const parts = sel.key.split(":").slice(0, -1);
    const paths = parts.map((_, i) => parts.slice(0, i + 1).join(":") + ":");
    if (paths.some((p) => !open[p])) setOpen((o) => ({ ...o, ...Object.fromEntries(paths.map((p) => [p, true])) }));
  }, [view]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (!reveal.current) return;
    const el = keysIn.current?.querySelector(".rds-key.sel");
    if (el) { reveal.current = false; el.scrollIntoView({ block: "nearest" }); }
  });
  const onDeleted = (k: RedisKey) => { setKeys((ks) => ks.filter((x) => x.key !== k.key)); setSel(undefined); setTotal((t) => (t === undefined ? t : Math.max(0, t - 1))); };
  const onRenamed = (k: RedisKey, to: string) => { const n = { ...k, key: to, bin: false }; setKeys((ks) => ks.map((x) => (x.key === k.key ? n : x))); setSel(n); };
  const onChanged = (k: RedisKey) => setKeys((ks) => (ks.some((x) => x.key === k.key && (x.ttl !== k.ttl || x.size !== k.size || x.type !== k.type)) ? ks.map((x) => (x.key === k.key ? k : x)) : ks));
  const keyMenu = (e: React.MouseEvent, k: RedisKey) => {
    e.preventDefault();
    openMenu(e.clientX, e.clientY, [
      { label: "Copy the name", icon: "copy", run: () => void copyText(k.key, "the key") },
      { label: "Only keys in its folder", icon: "filter", disabled: !k.key.includes(":"), run: () => { const p = k.key.slice(0, k.key.lastIndexOf(":") + 1) + "*"; setText(p); setMatch(p); } },
    ]);
  };
  const row = (k: RedisKey, label: string, depth: number) => (
    <div key={"k:" + k.key} className={"rds-key" + (sel?.key === k.key ? " sel" : "")} style={{ paddingLeft: 10 + depth * 14 }} title={k.key}
      role="button" tabIndex={0} onClick={() => setSel(k)} onKeyDown={keyClick(() => setSel(k))} onContextMenu={(e) => keyMenu(e, k)}>
      <TypeBadge t={k.type} />
      <span className={"grow ellipsis mono" + (k.bin ? " rds-bin" : "")}>{label || <span className="faint">(empty)</span>}</span>
      <span className="rds-ttl" title="TTL">{k.ttl >= 0 ? fmtTTL(k.ttl) : ""}</span>
      <span className="rds-size" title="Memory (MEMORY USAGE)">{fmtSize(k.size)}</span>
    </div>
  );
  const folder = (f: Folder, depth: number): React.ReactNode[] => {
    const out: React.ReactNode[] = [];
    for (const c of [...f.folders.values()].sort((a, b) => a.name.localeCompare(b.name))) {
      const on = !!open[c.path];
      out.push(
        <div key={"f:" + c.path} className="rds-folder" style={{ paddingLeft: 10 + depth * 14 }} role="button" tabIndex={0} onClick={() => setOpen((o) => ({ ...o, [c.path]: !on }))} onKeyDown={keyClick(() => setOpen((o) => ({ ...o, [c.path]: !on })))}>
          <Icon name={on ? "chevD" : "chevR"} size={10} /><Icon name={on ? "folderOpen" : "folder"} size={12} />
          <span className="grow ellipsis mono">{c.name || "(empty)"}</span><span className="dbx-n">{c.n.toLocaleString()}</span>
          <span className="rds-pct" title={`${fmtPct(c.n, tree?.n ?? 0)} of the ${(tree?.n ?? 0).toLocaleString()} keys loaded`}>{fmtPct(c.n, tree?.n ?? 0)}</span>
        </div>,
      );
      if (on) out.push(...folder(c, depth + 1));
    }
    for (const { k, leaf } of f.keys) out.push(row(k, leaf, depth));
    return out;
  };
  return (
    <div className="rds-browser">
      <div className="dbx-bar">
        <Select value={String(db)} title="The database (SELECT)" onChange={(v) => setDb(Number(v))}
          options={Array.from({ length: Math.max(info.databases?.length || 16, db + 1) }, (_, i) => ({ value: String(i), label: `db${i}` }))} />
        <Select value={type} title="Only keys of this type (SCAN … TYPE)" onChange={setType}
          options={[{ value: "", label: "All key types" }, ...TYPES.map((t) => ({ value: t.v, label: t.label }))]} />
        <input className="input search rds-search mono" value={text} spellCheck={false} placeholder="Filter by key name or pattern — user:*, session:??:*   (↵)"
          onChange={(e) => setText(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") search(); if (e.key === "Escape") { setText(""); setMatch("*"); } }} />
        <Seg value={view} onChange={(v) => useDB.getState().patchTab(tab.id, { rview: v })} options={[{ v: "list", label: <Icon name="rows" size={12} />, title: "List" }, { v: "tree", label: <Icon name="folder" size={12} />, title: "Tree — keys grouped by “:”" }]} />
        <span className="spacer" />
        <span className="faint rds-count">{total === undefined ? (busy ? "Scanning…" : "") : cursor === "0" && !busy ? `${keys.length.toLocaleString()} found · ${total.toLocaleString()} keys in db${db}` : `${busy ? "Scanning… " : ""}${keys.length.toLocaleString()} found · ~${scanned.toLocaleString()} of ${total.toLocaleString()} scanned`}</span>
        {busy
          ? <button className="btn ghost sm" title="Stop scanning" onClick={stop}><Icon name="stop" size={12} />Stop</button>
          : <button className="btn ghost sm icon" title="Scan again" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={12} /></button>}
        <button className="btn primary sm" onClick={() => setAdding(true)}><Icon name="plus" size={12} />Key</button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="rds-split" ref={split}>
        <div className="rds-keys" style={{ width: keysW }}>
          <div className="rds-keys-in" ref={keysIn}>
            {view === "tree" && tree ? folder(tree, 0) : keys.map((k) => row(k, k.key, 0))}
            {!keys.length && !err && <div className="dbx-empty">{busy ? `Scanning for ${match}…` : cursor !== "0" ? "No match in the keys scanned so far — Scan more to go on." : match === "*" && !type ? "No keys in this database." : "No keys match."}</div>}
          </div>
          {cursor !== "0" && <button className="btn ghost sm rds-more" disabled={busy} onClick={() => void scan(true)}>{busy ? "Scanning…" : "Scan more"}</button>}
        </div>
        <div className="rds-gutter" title="Drag to resize — double-click resets" onPointerDown={resize} onDoubleClick={() => { setKeysW(KEYS_W_DEF); saveNum(KEYS_W, KEYS_W_DEF); }} />
        <div className="rds-detail">
          {sel ? <KeyDetail key={db + ":" + sel.key} conn={conn} db={db} k={sel} onDeleted={onDeleted} onRenamed={onRenamed} onChanged={onChanged} />
            : <div className="dbx-empty">Pick a key to see its value — or add one with + Key.</div>}
        </div>
      </div>
      {adding && <AddKey conn={conn} db={db} onClose={() => setAdding(false)} onAdded={(k) => { setAdding(false); setKeys((ks) => [k, ...ks.filter((x) => x.key !== k.key)]); setSel(k); setTotal((t) => (t ?? 0) + 1); }} />}
    </div>
  );
}

// ---------------------------------------------------------------- a key

function KeyDetail({ conn, db, k, onDeleted, onRenamed, onChanged }: { conn: VaultEntry; db: number; k: RedisKey; onDeleted(k: RedisKey): void; onRenamed(k: RedisKey, to: string): void; onChanged(k: RedisKey): void }) {
  const [kv, setKv] = useState<RedisKeyValue>();
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [match, setMatch] = useState("");
  const [ver, setVer] = useState(0);
  const [sure, setSure] = useState(false); // Delete asked once
  const K: Arg = { s: k.key, bin: k.bin };
  const load = async (more = false) => {
    setBusy(true);
    try {
      const r = await api.redisKey(conn.id, { db, key: k.key, bin: k.bin, count: 200, cursor: more ? kv?.cursor : undefined, match: globOf(match) || undefined });
      setKv(more && kv ? { ...r, items: [...(kv.items ?? []), ...(r.items ?? [])] } : r);
      setErr(undefined);
      if (!more) onChanged({ ...k, type: r.type, ttl: r.ttl, size: r.size });
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); }
  };
  useEffect(() => { void load(); }, [ver]); // eslint-disable-line react-hooks/exhaustive-deps
  const run = async (req: RedisCmdReq) => {
    try { await redisCmd(conn.id, req); setVer((v) => v + 1); return true; }
    catch (e) { useApp.getState().fail(e); return false; }
  };
  const rename = async (e: React.MouseEvent) => {
    const to = await askText(e.clientX, e.clientY, "New name (never over another key)", k.key, k.bin ? "" : k.key);
    if (!to || to === k.key) return;
    try {
      const [v] = await redisCmd(conn.id, cmds(db, ["RENAMENX", K, to]));
      if (v?.k === "int" && !v.i) { fail(`A key named “${to}” already exists.`); return; }
      onRenamed(k, to);
    } catch (x) { useApp.getState().fail(x); }
  };
  const ttl = async (e: React.MouseEvent) => {
    const t = await askText(e.clientX, e.clientY, "TTL in seconds — 0 removes it", "3600", kv && kv.ttl >= 0 ? String(Math.ceil(kv.ttl / 1000)) : "");
    if (t === undefined) return;
    const n = Number(t);
    if (!Number.isInteger(n) || n < 0) { fail("A TTL is a whole number of seconds (0: no limit)."); return; }
    await run(cmds(db, n ? ["EXPIRE", K, String(n)] : ["PERSIST", K]));
  };
  const del = async () => {
    if (!sure) { setSure(true); return; }
    try { await redisCmd(conn.id, cmds(db, ["DEL", K])); useApp.getState().notify(`Deleted ${k.key}`); onDeleted(k); }
    catch (x) { useApp.getState().fail(x); }
  };
  const t = kv?.type ?? k.type;
  const saveString = (v: string) => run(t === "ReJSON-RL" ? cmds(db, ["JSON.SET", K, "$", v]) : cmds(db, kv && kv.ttl >= 0 ? ["SET", K, v, "KEEPTTL"] : ["SET", K, v]));
  const filter = <input className="input search rds-ifilter mono" value={match} spellCheck={false} placeholder={t === "hash" ? "Filter fields (↵)" : "Filter members (↵)"} onChange={(e) => setMatch(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") setVer((v) => v + 1); }} />;
  const more = () => void load(true);
  return (
    <div className="rds-kd">
      <div className="rds-kd-head">
        <TypeBadge t={t} />
        <span className={"rds-kd-name mono ellipsis" + (k.bin ? " rds-bin" : "")} title={`${k.key} — click to copy`} role="button" tabIndex={0} onClick={() => void copyText(k.key, "the key")} onKeyDown={keyClick(() => void copyText(k.key, "the key"))}>{k.key}</span>
        <span className="spacer" />
        <button className="btn ghost xs" title="Rename the key (RENAMENX)" onClick={(e) => void rename(e)}><Icon name="edit" size={11} />Rename</button>
        <button className="btn ghost xs" title="Set the TTL (EXPIRE), or remove it (PERSIST)" onClick={(e) => void ttl(e)}><Icon name="clock" size={11} />TTL</button>
        <button className="btn ghost xs icon" title="Reload" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={11} /></button>
        <button className={"btn xs" + (sure ? " danger solid" : " ghost danger")} title="Delete the key (DEL)" onBlur={() => setSure(false)} onClick={() => void del()}><Icon name="trash" size={11} />{sure ? "Delete it?" : "Delete"}</button>
      </div>
      {kv && (
        <div className="rds-kd-meta">
          <span>Size <b>{fmtSize(kv.size)}</b></span>
          {t !== "ReJSON-RL" && <span>Length <b>{kv.length.toLocaleString()}</b>{t === "string" ? " bytes" : ""}</span>}
          <span>TTL <b>{fmtTTL(kv.ttl)}</b></span>
          {kv.encoding && <span>Encoding <b>{kv.encoding}</b></span>}
        </div>
      )}
      {err && (
        <div className="rds-err">
          <ErrLine err={err} />
          {err.includes("doesn't exist any more") && <button className="btn sm" style={{ marginTop: 8 }} onClick={() => onDeleted(k)}>Remove it from the list</button>}
        </div>
      )}
      {!kv ? !err && <div className="dbx-empty">Loading…</div>
        : t === "string" || t === "ReJSON-RL" ? <StringValue key={ver} kv={kv} onSave={saveString} />
        : t === "stream" ? <StreamView kv={kv} K={K} db={db} run={run} busy={busy} more={more} />
        : ["hash", "list", "set", "zset"].includes(t) ? <ItemsView kv={kv} K={K} db={db} run={run} busy={busy} more={more} filter={filter} />
        : <div className="dbx-empty">Melaio doesn't show {t} values — read this key in the Workbench.</div>}
    </div>
  );
}

/** A string (as text, or pretty JSON) or a JSON document (ReJSON). */
function StringValue({ kv, onSave }: { kv: RedisKeyValue; onSave(v: string): Promise<boolean> }) {
  const json = kv.type === "ReJSON-RL";
  const raw = kv.value ?? "";
  const pretty = useMemo(() => { try { return JSON.stringify(JSON.parse(raw), null, 2); } catch { return undefined; } }, [raw]);
  const [fmt, setFmt] = useState<"text" | "json">(json || (pretty !== undefined && /^\s*[[{]/.test(raw)) ? "json" : "text");
  const shown = fmt === "json" ? pretty ?? raw : raw;
  const [edit, setEdit] = useState<string>();
  const [saving, setSaving] = useState(false);
  const ro = !!kv.cut || !!kv.valueBin;
  const save = async () => {
    if (edit === undefined) return;
    let v = edit;
    if (fmt === "json") { try { v = JSON.stringify(JSON.parse(edit)); } catch (e) { fail("That isn't valid JSON — " + errMsg(e)); return; } }
    setSaving(true);
    const ok = await onSave(v);
    setSaving(false);
    if (ok) setEdit(undefined);
  };
  return (
    <div className="rds-str">
      <div className="rds-str-bar">
        {!json && <Seg value={fmt} onChange={setFmt} options={[{ v: "text", label: "Text" }, { v: "json", label: "JSON" }]} />}
        {kv.cut && <span className="faint">The first 1 MB of {fmtSize(kv.length)} — too long to edit here</span>}
        {kv.valueBin && <span className="faint">Binary — bytes that aren't text show as \xNN; change it in the Workbench</span>}
        <span className="spacer" />
        {edit === undefined ? <>
          <button className="btn ghost xs" onClick={() => void copyText(raw, "the value")}><Icon name="copy" size={11} />Copy</button>
          {!ro && <button className="btn xs" onClick={() => setEdit(shown)}><Icon name="edit" size={11} />Edit</button>}
        </> : <>
          <button className="btn ghost xs" onClick={() => setEdit(undefined)}>Cancel</button>
          <button className="btn primary xs" disabled={saving} onClick={() => void save()}>{saving ? "Saving…" : "Save ⌘↵"}</button>
        </>}
      </div>
      {edit === undefined
        ? <pre className={"rds-pre mono" + (kv.valueBin ? " rds-bin" : "")}>{shown || <span className="faint">(an empty string)</span>}</pre>
        : <textarea className="textarea mono rds-edit" autoFocus spellCheck={false} value={edit} onChange={(e) => setEdit(e.target.value)}
          onKeyDown={(e) => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); void save(); } if (e.key === "Escape") { e.preventDefault(); setEdit(undefined); } }} />}
    </div>
  );
}

const TOMB = "__melaio:removed__"; // LREM removes a list element by its value: it's set to this first

/** A hash's fields, a list's elements, a set's or a sorted set's members — edited in place. */
function ItemsView({ kv, K, db, run, busy, more, filter }: { kv: RedisKeyValue; K: Arg; db: number; run(r: RedisCmdReq): Promise<boolean>; busy: boolean; more(): void; filter: React.ReactNode }) {
  const t = kv.type;
  const [edit, setEdit] = useState<{ i: number; v: string }>();
  const [sure, setSure] = useState<number>();
  const [adding, setAdding] = useState(false);
  const items = kv.items ?? [];
  const field = (it: RedisItem): Arg => ({ s: it.field ?? "", bin: it.fieldBin });
  const member = (it: RedisItem): Arg => ({ s: it.value, bin: it.bin });
  const save = async (it: RedisItem, v: string) => {
    if (t === "zset" && Number.isNaN(Number(v)) && !/^[+-]?inf$/i.test(v.trim())) { fail("A score is a number."); return; }
    const req = t === "hash" ? cmds(db, ["HSET", K, field(it), v])
      : t === "list" ? cmds(db, ["LSET", K, String(it.index), v])
      : t === "set" ? cmds(db, ["SREM", K, member(it)], ["SADD", K, v])
      : cmds(db, ["ZADD", K, "XX", v.trim(), member(it)]);
    if (await run(req)) setEdit(undefined);
  };
  const remove = (it: RedisItem, i: number) => {
    if (sure !== i) { setSure(i); return; }
    setSure(undefined);
    void run(t === "hash" ? cmds(db, ["HDEL", K, field(it)])
      : t === "list" ? cmds(db, ["LSET", K, String(it.index), TOMB], ["LREM", K, "1", TOMB])
      : t === "set" ? cmds(db, ["SREM", K, member(it)])
      : cmds(db, ["ZREM", K, member(it)]));
  };
  const txt = (s: string, bin?: boolean) => (s === "" ? <span className="faint">(empty)</span> : <span className={bin ? "rds-bin" : undefined}>{s}</span>);
  const editor = (ed: { i: number; v: string }, it: RedisItem) => (
    <textarea className="textarea mono rds-cedit" autoFocus rows={Math.min(8, ed.v.split("\n").length)} value={ed.v} spellCheck={false}
      onChange={(e) => setEdit({ i: ed.i, v: e.target.value })}
      onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); void save(it, ed.v); } if (e.key === "Escape") { e.preventDefault(); setEdit(undefined); } }} />
  );
  const head = t === "hash" ? ["Field", "Value"] : t === "list" ? ["Index", "Element"] : t === "zset" ? ["Member", "Score"] : ["Member"];
  return (
    <div className="rds-items">
      <div className="rds-str-bar">
        {t !== "list" && filter}
        <span className="faint">{items.length.toLocaleString()} of {kv.length.toLocaleString()} shown</span>
        <span className="spacer" />
        <button className="btn xs" onClick={() => setAdding(!adding)}><Icon name="plus" size={11} />{t === "hash" ? "Add fields" : t === "list" ? "Push elements" : "Add members"}</button>
      </div>
      {adding && <AddItem t={t} K={K} db={db} run={run} onDone={() => setAdding(false)} />}
      <div className="rds-table-wrap">
        <table className="rds-table">
          <thead><tr>{head.map((h) => <th key={h} className={h === "Index" ? "rds-idx" : h === "Score" ? "rds-score" : undefined}>{h}</th>)}<th className="rds-acts" /></tr></thead>
          <tbody>{items.map((it, i) => {
            const ed = edit && edit.i === i ? edit : undefined;
            const ro = t !== "zset" && !!it.bin; // a binary value is changed in the Workbench
            const start = () => setEdit({ i, v: t === "zset" ? it.score ?? "" : it.value });
            return (
              <tr key={i} onDoubleClick={() => { if (!ro && !ed) start(); }}>
                {t === "hash" && <td className="mono">{txt(it.field ?? "", it.fieldBin)}</td>}
                {t === "list" && <td className="rds-idx faint">{it.index}</td>}
                {t === "zset"
                  ? <><td className="mono">{txt(it.value, it.bin)}</td><td className="rds-score mono">{ed ? editor(ed, it) : it.score}</td></>
                  : <td className="mono">{ed ? editor(ed, it) : txt(it.value, it.bin)}</td>}
                <td className="rds-acts">{ed ? <>
                  <button className="btn primary xs" onClick={() => void save(it, ed.v)}>Save</button>
                  <button className="btn ghost xs" onClick={() => setEdit(undefined)}>Cancel</button>
                </> : <>
                  <button className="btn ghost xs icon" title="Copy" onClick={() => void copyText(it.value, "the value")}><Icon name="copy" size={11} /></button>
                  {!ro && <button className="btn ghost xs icon" title={t === "zset" ? "Edit the score" : "Edit"} onClick={start}><Icon name="edit" size={11} /></button>}
                  <button className={"btn xs" + (sure === i ? " danger solid" : " ghost icon")} title="Remove" onBlur={() => setSure((s) => (s === i ? undefined : s))} onClick={() => remove(it, i)}><Icon name="trash" size={11} />{sure === i ? "Remove?" : ""}</button>
                </>}</td>
              </tr>
            );
          })}</tbody>
        </table>
        {!items.length && <div className="dbx-empty">{busy ? "Loading…" : "Nothing matches."}</div>}
        {kv.cursor !== "0" && kv.cursor !== "" && <button className="btn ghost sm rds-more" disabled={busy} onClick={more}>{busy ? "Loading…" : "Load more"}</button>}
      </div>
    </div>
  );
}

/** A stream's entries, the newest first. */
function StreamView({ kv, K, db, run, busy, more }: { kv: RedisKeyValue; K: Arg; db: number; run(r: RedisCmdReq): Promise<boolean>; busy: boolean; more(): void }) {
  const [adding, setAdding] = useState(false);
  const [sure, setSure] = useState<string>();
  const items = kv.items ?? [];
  const when = (id: string) => { const ms = Number(id.split("-")[0]); return ms ? new Date(ms).toLocaleString() : ""; };
  const remove = (id: string) => { if (sure !== id) { setSure(id); return; } setSure(undefined); void run(cmds(db, ["XDEL", K, id])); };
  return (
    <div className="rds-items">
      <div className="rds-str-bar">
        <span className="faint">{items.length.toLocaleString()} of {kv.length.toLocaleString()} entries shown, the newest first</span>
        <span className="spacer" />
        <button className="btn xs" onClick={() => setAdding(!adding)}><Icon name="plus" size={11} />Add an entry</button>
      </div>
      {adding && <AddItem t="stream" K={K} db={db} run={run} onDone={() => setAdding(false)} />}
      <div className="rds-table-wrap">
        <table className="rds-table">
          <thead><tr><th className="rds-sid">Entry ID</th><th>Fields</th><th className="rds-acts" /></tr></thead>
          <tbody>{items.map((it) => {
            const id = it.field ?? "";
            return (
              <tr key={id}>
                <td className="rds-sid mono">{id}<div className="faint">{when(id)}</div></td>
                <td><div className="rds-fields">{(it.entry ?? []).map((f, j) => <span key={j} className="rds-fv"><b className={"mono" + (f.fieldBin ? " rds-bin" : "")}>{f.field}</b><span className={"mono" + (f.bin ? " rds-bin" : "")}>{f.value}</span></span>)}</div></td>
                <td className="rds-acts"><button className={"btn xs" + (sure === id ? " danger solid" : " ghost icon")} title="Remove the entry (XDEL)" onBlur={() => setSure(undefined)} onClick={() => remove(id)}><Icon name="trash" size={11} />{sure === id ? "Remove?" : ""}</button></td>
              </tr>
            );
          })}</tbody>
        </table>
        {!items.length && <div className="dbx-empty">{busy ? "Loading…" : "No entries."}</div>}
        {kv.cursor !== "0" && kv.cursor !== "" && <button className="btn ghost sm rds-more" disabled={busy} onClick={more}>{busy ? "Loading…" : "Load older entries"}</button>}
      </div>
    </div>
  );
}

/** New fields, elements, members or a stream entry for an existing key. */
function AddItem({ t, K, db, run, onDone }: { t: string; K: Arg; db: number; run(r: RedisCmdReq): Promise<boolean>; onDone(): void }) {
  const [pairs, setPairs] = useState<[string, string][]>([["", ""]]);
  const [id, setId] = useState("");
  const [head, setHead] = useState(false);
  const paired = t === "hash" || t === "stream" || t === "zset";
  const labels = t === "hash" || t === "stream" ? ["Field", "Value"] : t === "zset" ? ["Member", "Score"] : [t === "list" ? "Element" : "Member"];
  const put = (i: number, j: 0 | 1, v: string) => setPairs((ps) => ps.map((p, k) => (k === i ? ((j ? [p[0], v] : [v, p[1]]) as [string, string]) : p)));
  const add = async () => {
    const ps = pairs.filter(([a, b]) => a !== "" || b !== "");
    if (!ps.length) return;
    let req: RedisCmdReq;
    if (t === "hash") req = cmds(db, ["HSET", K, ...ps.flat()]);
    else if (t === "stream") req = cmds(db, ["XADD", K, id.trim() || "*", ...ps.flat()]);
    else if (t === "zset") {
      if (ps.some(([, s]) => s.trim() === "" || Number.isNaN(Number(s)))) { fail("Each member needs a score (a number)."); return; }
      req = cmds(db, ["ZADD", K, ...ps.flatMap(([m, s]) => [s.trim(), m])]);
    } else if (t === "list") req = cmds(db, [head ? "LPUSH" : "RPUSH", K, ...ps.map(([v]) => v)]);
    else req = cmds(db, ["SADD", K, ...ps.map(([v]) => v)]);
    if (await run(req)) onDone();
  };
  return (
    <div className="rds-add">
      {t === "stream" && <input className="input mono" value={id} spellCheck={false} placeholder="Entry ID — empty: * (the server's clock)" onChange={(e) => setId(e.target.value)} />}
      {pairs.map((p, i) => (
        <div key={i} className="dbx-row">
          <input className="input mono grow" value={p[0]} spellCheck={false} placeholder={labels[0]} autoFocus={i === pairs.length - 1} onChange={(e) => put(i, 0, e.target.value)} />
          {paired && <input className={"input mono" + (t === "zset" ? " rds-scorein" : " grow")} value={p[1]} spellCheck={false} placeholder={labels[1]} onChange={(e) => put(i, 1, e.target.value)} />}
          {pairs.length > 1 && <button className="btn ghost xs icon" title="Remove" onClick={() => setPairs((ps) => ps.filter((_, k) => k !== i))}><Icon name="x" size={11} /></button>}
        </div>
      ))}
      <div className="dbx-row">
        <button className="btn ghost xs" onClick={() => setPairs((ps) => [...ps, ["", ""]])}><Icon name="plus" size={11} />Another</button>
        {t === "list" && <Seg value={head ? "head" : "tail"} onChange={(v) => setHead(v === "head")} options={[{ v: "tail", label: "To the tail (RPUSH)" }, { v: "head", label: "To the head (LPUSH)" }]} />}
        <span className="spacer" />
        <button className="btn ghost xs" onClick={onDone}>Cancel</button>
        <button className="btn primary xs" onClick={() => void add()}>Save</button>
      </div>
    </div>
  );
}

/** A new key: its type, name, TTL and first value. */
function AddKey({ conn, db, onClose, onAdded }: { conn: VaultEntry; db: number; onClose(): void; onAdded(k: RedisKey): void }) {
  const [t, setT] = useState("string");
  const [name, setName] = useState("");
  const [ttl, setTtl] = useState("");
  const [a, setA] = useState("");
  const [b, setB] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const save = async () => {
    if (!name) { setErr("Name the key."); return; }
    const n = ttl.trim() ? Number(ttl) : 0;
    if (ttl.trim() && (!Number.isInteger(n) || n <= 0)) { setErr("The TTL is a whole number of seconds (empty: no limit)."); return; }
    if ((t === "hash" || t === "stream") && !a) { setErr("Name the first field."); return; }
    if (t === "zset" && (b.trim() === "" || Number.isNaN(Number(b)))) { setErr("The score is a number."); return; }
    if (t === "ReJSON-RL") { try { JSON.parse(a); } catch (e) { setErr("That isn't valid JSON — " + errMsg(e)); return; } }
    const make: string[] = t === "string" ? ["SET", name, a] : t === "hash" ? ["HSET", name, a, b] : t === "list" ? ["RPUSH", name, a] : t === "set" ? ["SADD", name, a]
      : t === "zset" ? ["ZADD", name, b.trim(), a] : t === "stream" ? ["XADD", name, "*", a, b] : ["JSON.SET", name, "$", a];
    setBusy(true); setErr(undefined);
    try {
      const [ex] = await api.redisCmd(conn.id, cmds(db, ["EXISTS", name]));
      if ((ex?.i ?? 0) > 0) { setErr(`A key named “${name}” already exists in db${db}.`); return; }
      await redisCmd(conn.id, cmds(db, make, ...(n ? [["EXPIRE", name, String(n)]] : [])));
      onAdded({ key: name, type: t, ttl: n ? n * 1000 : -1, size: -1 });
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); }
  };
  const one = t === "string" || t === "ReJSON-RL";
  return (
    <Dialog plain title="New key" sub={`in db${db}`} onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy}>{busy ? "Adding…" : "Add the key"}</button></>}>
      <div className="dbx-row">
        <label className="f"><span className="vault-lbl">Type</span><Select value={t} onChange={setT} options={TYPES.map((x) => ({ value: x.v, label: x.label }))} /></label>
        <label className="f grow"><span className="vault-lbl">Key name</span><input className="input mono" autoFocus value={name} spellCheck={false} placeholder="user:1001" onChange={(e) => setName(e.target.value)} /></label>
        <label className="f dbx-port"><span className="vault-lbl">TTL (s)</span><input className="input mono" inputMode="numeric" value={ttl} placeholder="none" onChange={(e) => setTtl(e.target.value)} /></label>
      </div>
      {one ? (
        <label className="f"><span className="vault-lbl">{t === "string" ? "Value" : "JSON document"}</span><textarea className="textarea mono rds-edit sm" value={a} spellCheck={false} placeholder={t === "string" ? "" : '{ "name": "Ann" }'} onChange={(e) => setA(e.target.value)} /></label>
      ) : (
        <div className="dbx-row">
          <label className="f grow"><span className="vault-lbl">{t === "hash" || t === "stream" ? "Field" : t === "list" ? "Element" : "Member"}</span><input className="input mono" value={a} spellCheck={false} onChange={(e) => setA(e.target.value)} /></label>
          {(t === "hash" || t === "stream" || t === "zset") && <label className="f grow"><span className="vault-lbl">{t === "zset" ? "Score" : "Value"}</span><input className="input mono" value={b} spellCheck={false} onChange={(e) => setB(e.target.value)} /></label>}
        </div>
      )}
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- workbench

interface WbRun { id: number; at: number; text: string; db: number; res?: RedisExecRes[]; err?: string; ms?: number }
let wbSeq = 0;
const wbFailed = (r: WbRun) => !!r.err || !!r.res?.some((x) => x.error || x.value?.k === "err");
const runText = (r: WbRun) => r.err ?? (r.res ?? []).map((x) => `> ${x.command}\n${x.error ? `(error) ${x.error}` : x.value ? cliText(x.value) : ""}`).join("\n\n");

function Workbench({ tab, conn, db, setDb }: { tab: DBTab; conn: VaultEntry; db: number; setDb(n: number): void }) {
  const [runs, setRuns] = useState<WbRun[]>([]);
  const [running, setRunning] = useState<AbortController>();
  const box = useRef<HTMLTextAreaElement>(null);
  const text = tab.sql ?? "";
  const picked = () => { const el = box.current; return el && el.selectionEnd > el.selectionStart ? el.value.slice(el.selectionStart, el.selectionEnd) : undefined; };
  const run = async (what = picked() ?? text) => {
    const t = what.trim();
    if (!t || running) return;
    if (!(await okToChange(conn.id, t, true))) return; // FLUSHALL… asks everywhere; on production, any change
    const ac = new AbortController();
    setRunning(ac);
    const id = ++wbSeq, at = Date.now();
    setRuns((r) => [{ id, at, text: t, db }, ...r].slice(0, 50));
    try {
      const res = await api.redisExec(conn.id, db, t, ac.signal);
      const last = res[res.length - 1];
      if (last && last.db !== db) setDb(last.db);
      setRuns((r) => r.map((x) => (x.id === id ? { ...x, res, ms: Date.now() - at } : x)));
    } catch (e) {
      setRuns((r) => r.map((x) => (x.id === id ? { ...x, err: isCancelled(e) ? "Stopped." : errMsg(e) } : x)));
    } finally { setRunning(undefined); }
  };
  return (
    <div className="rds-wb">
      <div className="rds-wb-ed">
        <textarea ref={box} className="textarea mono" value={text} spellCheck={false}
          placeholder={"One command a line, as redis-cli takes them — ⌘↵ runs them (only the selection, when there is one):\nGET user:1\nHGETALL session:abc\nSCAN 0 MATCH user:* COUNT 100\nINFO memory"}
          onChange={(e) => useDB.getState().patchTab(tab.id, { sql: e.target.value })}
          onKeyDown={(e) => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); void run(); } }} />
        <div className="rds-wb-bar">
          <span className="chip sm mono">db{db}</span>
          <span className="faint">Runs on the connection the Browser uses — SELECT moves both.</span>
          <span className="spacer" />
          {runs.length > 0 && <button className="btn ghost sm" onClick={() => setRuns([])}><Icon name="eraser" size={12} />Clear</button>}
          {running
            ? <button className="btn sm" onClick={() => running.abort()}><Icon name="stop" size={12} />Stop</button>
            : <button className="btn primary sm" disabled={!text.trim()} onClick={() => void run()}><Icon name="play" size={12} />Run ⌘↵</button>}
        </div>
      </div>
      <div className="rds-wb-out">
        {!runs.length && <div className="dbx-empty">Replies show here, the newest on top.</div>}
        {runs.map((r) => (
          <div key={r.id} className="rds-card">
            <div className="rds-card-head">
              <Icon name={!r.res && !r.err ? "clock" : wbFailed(r) ? "alert" : "check"} size={12} />
              <span className="mono ellipsis grow" title={r.text}>{r.text.split("\n")[0]}{r.text.includes("\n") ? `  (+${r.text.split("\n").length - 1} more)` : ""}</span>
              <span className="faint">db{r.db} · {r.ms !== undefined ? `${r.ms} ms · ` : ""}{new Date(r.at).toLocaleTimeString()}</span>
              <button className="btn ghost xs icon" title="Run again" onClick={() => void run(r.text)}><Icon name="refresh" size={11} /></button>
              <button className="btn ghost xs icon" title="Copy the replies" onClick={() => void copyText(runText(r), "the replies")}><Icon name="copy" size={11} /></button>
              <button className="btn ghost xs icon" title="Remove" onClick={() => setRuns((x) => x.filter((y) => y.id !== r.id))}><Icon name="x" size={11} /></button>
            </div>
            {r.err ? <pre className="rds-out err">{r.err}</pre> : !r.res ? <pre className="rds-out faint">Running…</pre> : r.res.map((x, i) => (
              <div key={i} className="rds-reply">
                {r.res!.length > 1 && <div className="rds-reply-cmd mono">&gt; {x.command}</div>}
                <pre className={"rds-out" + (x.error || x.value?.k === "err" ? " err" : "")}>{x.error ? `(error) ${x.error}` : x.value ? cliText(x.value) : ""}</pre>
              </div>
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- analysis

/** "keys=12,expires=3,avg_ttl=0" by name. */
const fieldsOf = (s: string): Record<string, string> => Object.fromEntries(s.split(",").map((p) => { const i = p.indexOf("="); return [p.slice(0, i), p.slice(i + 1)]; }));

function Analysis({ conn, onDb }: { conn: VaultEntry; onDb(n: number): void }) {
  const [info, setInfo] = useState<RedisInfo>();
  const [slow, setSlow] = useState<RedisValue>();
  const [err, setErr] = useState<string>();
  const [auto, setAuto] = useState(false);
  const [q, setQ] = useState("");
  const [ver, setVer] = useState(0);
  useEffect(() => {
    let live = true;
    void (async () => {
      try {
        const i = await api.redisInfo(conn.id);
        const s = await api.redisCmd(conn.id, { db: -1, cmds: [["SLOWLOG", "GET", "50"]] }).then((x) => x[0], () => undefined);
        if (live) { setInfo(i); setSlow(s); setErr(undefined); }
      } catch (e) { if (live) setErr(errMsg(e)); }
    })();
    return () => { live = false; };
  }, [conn.id, ver]);
  useEffect(() => {
    if (!auto) return;
    const t = setInterval(() => setVer((v) => v + 1), 5000);
    return () => clearInterval(t);
  }, [auto]);
  const f = useMemo(() => { const m: Record<string, string> = {}; for (const s of info?.sections ?? []) for (const x of s.fields) m[x.name] = x.value; return m; }, [info]);
  const section = (name: string) => info?.sections.find((s) => s.name.toLowerCase() === name)?.fields ?? [];
  const keyspace = section("keyspace").map((x) => { const v = fieldsOf(x.value); return { db: Number(x.name.replace(/^db/, "")), keys: Number(v.keys ?? 0), expires: Number(v.expires ?? 0), avg: Number(v.avg_ttl ?? 0) }; });
  const stats = section("commandstats").map((x) => { const v = fieldsOf(x.value); return { cmd: x.name.replace(/^cmdstat_/, ""), calls: Number(v.calls ?? 0), usec: Number(v.usec ?? 0), per: Number(v.usec_per_call ?? 0) }; }).sort((a, b) => b.calls - a.calls).slice(0, 15);
  const slowlog = (slow?.a ?? []).map((e) => {
    const a = e.a ?? [];
    return { id: a[0]?.i ?? 0, at: (a[1]?.i ?? 0) * 1000, us: a[2]?.i ?? 0, cmd: (a[3]?.a ?? []).map((x) => (!x.s || /[\s"]/.test(x.s) ? JSON.stringify(x.s ?? "") : x.s)).join(" "), client: [a[4]?.s, a[5]?.s].filter(Boolean).join(" ") };
  });
  const hits = Number(f.keyspace_hits ?? 0), misses = Number(f.keyspace_misses ?? 0);
  const cards: { k: string; v: string; sub?: string }[] = [
    { k: "Version", v: f.redis_version ?? "—", sub: [f.redis_mode, f.role].filter(Boolean).join(" · ") },
    { k: "Uptime", v: fmtUptime(Number(f.uptime_in_seconds ?? 0)) },
    { k: "Clients", v: f.connected_clients ?? "—", sub: f.blocked_clients && f.blocked_clients !== "0" ? `${f.blocked_clients} blocked` : undefined },
    { k: "Memory", v: f.used_memory_human ?? "—", sub: f.maxmemory && f.maxmemory !== "0" ? `of ${f.maxmemory_human}` : `peak ${f.used_memory_peak_human ?? "—"}` },
    { k: "Commands / s", v: f.instantaneous_ops_per_sec ?? "—", sub: `in ${f.instantaneous_input_kbps ?? "0"} KB/s · out ${f.instantaneous_output_kbps ?? "0"} KB/s` },
    { k: "Hit ratio", v: hits + misses ? `${((hits / (hits + misses)) * 100).toFixed(1)}%` : "—", sub: `${hits.toLocaleString()} hits · ${misses.toLocaleString()} misses` },
    { k: "Keys", v: keyspace.reduce((s, x) => s + x.keys, 0).toLocaleString(), sub: `${keyspace.reduce((s, x) => s + x.expires, 0).toLocaleString()} with a TTL` },
    { k: "Expired / evicted", v: `${Number(f.expired_keys ?? 0).toLocaleString()} / ${Number(f.evicted_keys ?? 0).toLocaleString()}`, sub: f.maxmemory_policy ? `policy ${f.maxmemory_policy}` : undefined },
  ];
  const needle = q.trim().toLowerCase();
  return (
    <div className="rds-an">
      <div className="dbx-bar">
        <b>Analysis</b><span className="faint">INFO, the keyspace, the busiest commands and the slow log</span>
        <span className="spacer" />
        <label className="rds-auto"><input type="checkbox" checked={auto} onChange={(e) => setAuto(e.target.checked)} />Refresh every 5 s</label>
        <button className="btn ghost sm icon" title="Refresh" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {!info ? !err && <div className="dbx-empty">Reading INFO…</div> : (
        <div className="rds-an-in">
          <div className="rds-cards">{cards.map((c) => <div key={c.k} className="rds-cardv"><div className="faint">{c.k}</div><div className="rds-big ellipsis">{c.v}</div>{c.sub && <div className="faint ellipsis">{c.sub}</div>}</div>)}</div>
          <h3 className="dbx-h">Keyspace</h3>
          {!keyspace.length ? <div className="faint">No keys in any database.</div> : (
            <table className="rds-table">
              <thead><tr><th>Database</th><th className="num">Keys</th><th className="num">With a TTL</th><th className="num">Average TTL</th></tr></thead>
              <tbody>{keyspace.map((x) => <tr key={x.db} className="rds-link" title="Browse its keys" onClick={() => onDb(x.db)}><td className="mono">db{x.db}</td><td className="num">{x.keys.toLocaleString()}</td><td className="num">{x.expires.toLocaleString()}</td><td className="num">{x.avg ? fmtTTL(x.avg) : "—"}</td></tr>)}</tbody>
            </table>
          )}
          {stats.length > 0 && <>
            <h3 className="dbx-h">Busiest commands</h3>
            <table className="rds-table">
              <thead><tr><th>Command</th><th className="num">Calls</th><th className="num">Time</th><th className="num">Per call</th></tr></thead>
              <tbody>{stats.map((s) => <tr key={s.cmd}><td className="mono">{s.cmd}</td><td className="num">{s.calls.toLocaleString()}</td><td className="num">{fmtUs(s.usec)}</td><td className="num">{fmtUs(s.per)}</td></tr>)}</tbody>
            </table>
          </>}
          <h3 className="dbx-h">Slow log</h3>
          {!slowlog.length ? <div className="faint">{slow ? "Nothing slower than slowlog-log-slower-than so far." : "The server doesn't allow SLOWLOG."}</div> : (
            <table className="rds-table">
              <thead><tr><th>When</th><th className="num">Took</th><th>Command</th><th>Client</th></tr></thead>
              <tbody>{slowlog.map((s) => <tr key={s.id}><td className="faint">{new Date(s.at).toLocaleString()}</td><td className="num">{fmtUs(s.us)}</td><td className="mono">{s.cmd}</td><td className="mono faint">{s.client}</td></tr>)}</tbody>
            </table>
          )}
          <div className="rds-h-row"><h3 className="dbx-h">INFO</h3><input className="input search rds-ifilter" value={q} placeholder="Filter fields" onChange={(e) => setQ(e.target.value)} /></div>
          {info.sections.map((s) => {
            const fs = needle ? s.fields.filter((x) => (x.name + " " + x.value).toLowerCase().includes(needle)) : s.fields;
            if (needle && !fs.length) return null;
            return (
              <details key={s.name} className="rds-info" open={needle ? true : undefined}>
                <summary>{s.name} <span className="dbx-n">{fs.length}</span></summary>
                <div className="rds-info-grid">{fs.flatMap((x) => [<span key={x.name + ":k"} className="mono">{x.name}</span>, <span key={x.name + ":v"} className="mono">{x.value}</span>])}</div>
              </details>
            );
          })}
        </div>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- pub/sub

function PubSub({ conn }: { conn: VaultEntry }) {
  const [chans, setChans] = useState("*");
  const [pattern, setPattern] = useState(true);
  const [sub, setSub] = useState<string>();
  const [msgs, setMsgs] = useState<RedisMessage[]>([]);
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [pubCh, setPubCh] = useState("");
  const [pubMsg, setPubMsg] = useState("");
  const [filter, setFilter] = useState("");
  const last = useRef(0);
  const subRef = useRef<string | undefined>(undefined);
  useEffect(() => () => { if (subRef.current) void api.redisUnsubscribe(conn.id, subRef.current); }, [conn.id]);
  useEffect(() => {
    if (!sub) return;
    let live = true;
    const tick = async () => {
      try {
        const st = await api.redisMessages(conn.id, sub, last.current);
        if (!live) return;
        if (st.messages.length) {
          last.current = st.messages[st.messages.length - 1].seq;
          setMsgs((m) => [...[...st.messages].reverse(), ...m].slice(0, 2000));
        }
        if (st.error) setErr(st.error);
        if (st.closed) { subRef.current = undefined; setSub(undefined); }
      } catch (e) { if (live) setErr(errMsg(e)); }
    };
    const t = setInterval(() => void tick(), 500);
    return () => { live = false; clearInterval(t); };
  }, [conn.id, sub]);
  const start = async () => {
    const names = chans.split(/[\s,]+/).filter(Boolean);
    if (!names.length) return;
    setBusy(true); setErr(undefined);
    try {
      const id = await api.redisSubscribe(conn.id, pattern ? [] : names, pattern ? names : []);
      last.current = 0; subRef.current = id; setSub(id);
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); }
  };
  const stop = () => { if (sub) void api.redisUnsubscribe(conn.id, sub); subRef.current = undefined; setSub(undefined); };
  const publish = async () => {
    const ch = pubCh.trim();
    if (!ch) return;
    try {
      const [n] = await redisCmd(conn.id, { db: -1, cmds: [["PUBLISH", ch, pubMsg]] });
      useApp.getState().notify(`Published to ${ch} — ${n?.i ?? 0} client${n?.i === 1 ? "" : "s"} got it`);
      setPubMsg("");
    } catch (e) { useApp.getState().fail(e); }
  };
  const needle = filter.trim().toLowerCase();
  const shown = needle ? msgs.filter((m) => m.channel.toLowerCase().includes(needle) || m.message.toLowerCase().includes(needle)) : msgs;
  return (
    <div className="rds-ps">
      <div className="dbx-bar">
        <input className="input mono rds-chans" value={chans} disabled={!!sub} spellCheck={false} placeholder="Channels, separated by spaces" onChange={(e) => setChans(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter" && !sub) void start(); }} />
        <label className="rds-auto"><input type="checkbox" checked={pattern} disabled={!!sub} onChange={(e) => setPattern(e.target.checked)} />Patterns (PSUBSCRIBE)</label>
        {sub
          ? <button className="btn sm" onClick={stop}><Icon name="stop" size={12} />Unsubscribe</button>
          : <button className="btn primary sm" disabled={busy || !chans.trim()} onClick={() => void start()}><Icon name="play" size={12} />Subscribe</button>}
        {sub && <span className="rds-live"><span className="dbx-dot" />Listening</span>}
        <span className="spacer" />
        <input className="input search rds-ifilter" value={filter} placeholder="Filter messages" onChange={(e) => setFilter(e.target.value)} />
        {msgs.length > 0 && <button className="btn ghost sm" onClick={() => setMsgs([])}><Icon name="eraser" size={12} />Clear</button>}
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="rds-table-wrap">
        {!msgs.length ? <div className="dbx-empty">{sub ? "Listening — messages show here as they come." : "Subscribe to channels (or patterns — * for all of them) to see what's published to them."}</div> : (
          <table className="rds-table">
            <thead><tr><th className="rds-time">Time</th><th className="rds-ch">Channel</th><th>Message</th></tr></thead>
            <tbody>{shown.map((m, i) => (
              <tr key={i}>
                <td className="rds-time faint">{new Date(m.at).toLocaleTimeString()}</td>
                <td className="mono rds-ch">{m.channel}{m.pattern && <div className="faint">{m.pattern}</div>}</td>
                <td className={"mono" + (m.bin ? " rds-bin" : "")}>{m.message}</td>
              </tr>
            ))}</tbody>
          </table>
        )}
      </div>
      <div className="rds-pub">
        <input className="input mono rds-pubch" value={pubCh} spellCheck={false} placeholder="Channel" onChange={(e) => setPubCh(e.target.value)} />
        <input className="input mono grow" value={pubMsg} spellCheck={false} placeholder="Message (↵ publishes)" onChange={(e) => setPubMsg(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") void publish(); }} />
        <button className="btn sm" disabled={!pubCh.trim()} onClick={() => void publish()}><Icon name="send" size={12} />Publish</button>
      </div>
    </div>
  );
}
