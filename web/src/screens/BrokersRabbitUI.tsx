// RabbitMQ in the Brokers tool: the broker at a glance (its nodes, vhosts,
// totals), queues (make, purge, delete, peek at or take their messages,
// their bindings and consumers), exchanges and their bindings, and client
// connections — through the management plugin's HTTP API; publishing and
// live tails of an exchange over AMQP.
import { useEffect, useMemo, useRef, useState } from "react";
import { create } from "zustand";
import { Icon } from "../components/Icon";
import { PanelEdge } from "../components/PanelEdge";
import { Select } from "../components/Select";
import { askText, openMenu } from "../lib/menu";
import { api, errMsg, isCancelled } from "../lib/ipc";
import type { BrokerHeader, BrokerMessage, RabbitBinding, RabbitConnection, RabbitExchange, RabbitExchangeInfo, RabbitExchangeType, RabbitOverview, RabbitQueue, RabbitQueueInfo, RabbitQueueType, VaultEntry } from "../lib/types";
import { useApp } from "../store/shell";
import { copyText } from "../store/conns";
import { useBrokers, type BrokerPage } from "../store/brokers";
import { Dialog, ErrLine } from "./ssh/parts";

const fail = (e: unknown) => useApp.getState().fail(e);
const done = (msg: string) => useApp.getState().notify(msg);
const fmtBytes = (b: number) => (b < 1024 ? `${b} B` : b < 1 << 20 ? `${(b / 1024).toFixed(1)} KB` : b < 1 << 30 ? `${(b / (1 << 20)).toFixed(1)} MB` : `${(b / (1 << 30)).toFixed(2)} GB`);
const fmtRate = (r: number) => (r ? `${r < 10 ? r.toFixed(1) : Math.round(r).toLocaleString()}/s` : "—");
function fmtTime(ms?: number) {
  if (!ms) return "—";
  const d = new Date(ms), p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}
function fmtUptime(ms: number) {
  const s = ms / 1000;
  return s < 3600 ? `${Math.floor(s / 60)} min` : s < 86400 ? `${Math.floor(s / 3600)} h` : `${Math.floor(s / 86400)} d ${Math.floor((s % 86400) / 3600)} h`;
}
const oneLine = (s: string, n = 200) => { const t = s.replace(/\s+/g, " ").trim(); return t.length > n ? t.slice(0, n) + "…" : t; };
function pretty(m: { value: string; valueBin?: boolean }) {
  const t = m.value.trim();
  if (m.valueBin || !/^[[{]/.test(t)) return undefined;
  try { return JSON.stringify(JSON.parse(t), null, 2); } catch { return undefined; }
}
const argText = (v: unknown) => (typeof v === "string" ? v : JSON.stringify(v));

const PAGES: { v: BrokerPage; label: string; icon: string; title: string }[] = [
  { v: "overview", label: "Overview", icon: "chart", title: "The broker at a glance: totals, rates, nodes, vhosts" },
  { v: "queues", label: "Queues", icon: "rows", title: "Queues, their messages, bindings and consumers" },
  { v: "exchanges", label: "Exchanges", icon: "route", title: "Exchanges and where they route messages" },
  { v: "publish", label: "Publish", icon: "send", title: "Publish a message to an exchange" },
  { v: "live", label: "Live", icon: "activity", title: "What an exchange routes, as it arrives — without taking anyone's messages" },
  { v: "connections", label: "Connections", icon: "plug", title: "The clients connected to the broker" },
];

export function RabbitWorkspace({ conn }: { conn: VaultEntry }) {
  const stored = useBrokers((b) => b.pages[conn.id]);
  const page = PAGES.some((p) => p.v === stored) ? stored! : "queues";
  const st = useBrokers((b) => b.conns[conn.id]);
  const info = st?.status === "open" ? st.info : undefined;
  const vhost = conn.database || "/";
  return (
    <div className="rds">
      <div className="rds-nav">
        {PAGES.map((p) => (
          <button key={p.v} type="button" className={"rds-navb" + (page === p.v ? " on" : "")} title={p.title} onClick={() => useBrokers.getState().setPage(conn.id, p.v)}>
            <Icon name={p.icon} size={13} />{p.label}
          </button>
        ))}
        <span className="spacer" />
        {info && <span className="faint rds-ver">RabbitMQ {info.version}{info.cluster ? " · " + info.cluster : ""} · vhost {vhost}</span>}
      </div>
      {info && !info.management && <div className="bk-note bk-warn"><Icon name="alert" size={12} /> The management API doesn't answer — {info.managementError}</div>}
      {page === "overview" && <Overview conn={conn.id} vhost={vhost} />}
      {page === "queues" && <Queues conn={conn.id} />}
      {page === "exchanges" && <Exchanges conn={conn.id} />}
      {page === "publish" && <RabbitPublish conn={conn.id} />}
      {page === "live" && <RabbitLive conn={conn.id} />}
      {page === "connections" && <Connections conn={conn.id} />}
    </div>
  );
}

// ---------------------------------------------------------------- overview

function Stat({ label, value, sub }: { label: string; value: string; sub?: string }) {
  return <div className="bk-stat"><span className="faint">{label}</span><b>{value}</b>{sub && <span className="faint">{sub}</span>}</div>;
}

function Overview({ conn, vhost }: { conn: string; vhost: string }) {
  const [o, setO] = useState<RabbitOverview>();
  const [err, setErr] = useState<string>();
  const [auto, setAuto] = useState(false);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const c = new AbortController();
    api.rabbitOverview(conn, c.signal).then((x) => { setO(x); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, tick]);
  useEffect(() => {
    if (!auto) return;
    const t = setInterval(() => setTick((n) => n + 1), 5000);
    return () => clearInterval(t);
  }, [auto]);
  return (
    <div className="rds-page bk-scroll">
      <div className="bk-bar">
        {o && <span className="faint">RabbitMQ {o.version} · Erlang {o.erlang}{o.cluster ? ` · cluster ${o.cluster}` : ""}</span>}
        <span className="spacer" />
        <label className="dbx-check" title="Reads it again every 5 seconds"><input type="checkbox" checked={auto} onChange={(x) => setAuto(x.target.checked)} /><span>Every 5 s</span></label>
        <button className="btn sm ghost icon" title="Refresh" onClick={() => setTick((n) => n + 1)}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {!o && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {o && (
        <>
          <div className="bk-stats">
            <Stat label="Messages" value={o.messages.toLocaleString()} sub={`${o.ready.toLocaleString()} ready · ${o.unacked.toLocaleString()} unacked`} />
            <Stat label="Published" value={fmtRate(o.publishRate)} />
            <Stat label="Delivered" value={fmtRate(o.deliverRate)} />
            <Stat label="Connections" value={o.connections.toLocaleString()} sub={`${o.channels.toLocaleString()} channels`} />
            <Stat label="Queues" value={o.queues.toLocaleString()} sub={`${o.consumers.toLocaleString()} consumers`} />
            <Stat label="Exchanges" value={o.exchanges.toLocaleString()} />
          </div>
          {o.vhosts.length > 0 && (
            <>
              <div className="bk-sub">Virtual hosts</div>
              <div className="bk-acts">{o.vhosts.map((v) => <span key={v} className={"chip sm" + (v === vhost ? " brand" : "")} title={v === vhost ? "This connection's" : "Edit the connection to work in this one"}>{v}</span>)}</div>
            </>
          )}
          <div className="bk-sub">Nodes</div>
          {o.nodes.length ? (
            <table className="bk-tbl">
              <thead><tr><th>Node</th><th>Memory</th><th>Disk free</th><th className="n">File handles</th><th>Uptime</th></tr></thead>
              <tbody>
                {o.nodes.map((n) => (
                  <tr key={n.name}>
                    <td className="mono ellipsis">{n.name}{!n.running && <span className="chip sm danger">down</span>}{n.name === o.node && <span className="chip sm brand">this one</span>}</td>
                    <td className={n.memAlarm ? "bk-warn" : ""}>{fmtBytes(n.memUsed)} of {fmtBytes(n.memLimit)}{n.memAlarm ? " · alarm: publishers are blocked" : ""}</td>
                    <td className={n.diskAlarm ? "bk-warn" : ""}>{fmtBytes(n.diskFree)} (limit {fmtBytes(n.diskFreeLimit)}){n.diskAlarm ? " · alarm" : ""}</td>
                    <td className="n">{n.fdUsed.toLocaleString()} / {n.fdTotal.toLocaleString()}</td>
                    <td>{fmtUptime(n.uptime)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <div className="bk-note faint">The nodes need the monitoring (or administrator) tag to be listed.</div>}
        </>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- queues

/** A change to a queue, asked for first; true when it was made. */
async function queueAction(conn: string, name: string, act: "purge" | "delete", x: number, y: number): Promise<boolean> {
  const what = act === "purge" ? "purge it — the messages ready in it go" : "delete it — its messages go too";
  if ((await askText(x, y, `Type ${name} to ${what}`, name))?.trim() !== name) return false;
  try {
    if (act === "purge") { await api.rabbitPurgeQueue(conn, name); done(`Purged ${name}`); }
    else { await api.rabbitDeleteQueue(conn, name); done(`Deleted ${name}`); }
    return true;
  } catch (e) { fail(e); return false; }
}

function Queues({ conn }: { conn: string }) {
  const [list, setList] = useState<RabbitQueue[]>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [sel, setSel] = useState<string>();
  const [creating, setCreating] = useState(false);
  const [reading, setReading] = useState<string>();
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    api.rabbitQueues(conn, c.signal).then((l) => { setList(l); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, tick]);
  const needle = q.trim().toLowerCase();
  const shown = useMemo(() => (list ?? []).filter((x) => !needle || x.name.toLowerCase().includes(needle)), [list, needle]);
  const act = (name: string, a: "purge" | "delete", x: number, y: number) => void queueAction(conn, name, a, x, y).then((ok) => {
    if (!ok) return;
    if (a === "delete" && sel === name) setSel(undefined);
    reload();
  });
  const menu = (name: string, x: number, y: number) => openMenu(x, y, [
    { label: "Messages", icon: "message", run: () => setReading(name) },
    { label: "Copy name", icon: "copy", run: () => void copyText(name, "the queue name") },
    "-",
    { label: "Purge…", icon: "eraser", run: () => act(name, "purge", x, y) },
    { label: "Delete queue…", icon: "trash", danger: true, run: () => act(name, "delete", x, y) },
  ]);
  if (reading) return <QueueMessages conn={conn} queue={reading} onBack={() => { setReading(undefined); reload(); }} />;
  return (
    <div className="rds-page">
      <div className="bk-bar">
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter queues…" />
        <span className="faint bk-count">{list ? `${shown.length} of ${list.length}` : ""}</span>
        <span className="spacer" />
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
        <button className="btn sm primary" onClick={() => setCreating(true)}><Icon name="plus" size={12} />New queue</button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {!list && !err && <div className="dbx-empty"><span className="spinner" /></div>}
          {list && shown.length > 0 && (
            <table className="bk-tbl">
              <thead><tr><th>Queue</th><th>Type</th><th className="n">Ready</th><th className="n">Unacked</th><th className="n">Consumers</th><th className="n">In</th><th className="n">Out</th></tr></thead>
              <tbody>
                {shown.map((x) => (
                  <tr key={x.name} className={sel === x.name ? "sel" : ""} onClick={() => setSel(x.name)} onDoubleClick={() => setReading(x.name)} onContextMenu={(e) => { e.preventDefault(); menu(x.name, e.clientX, e.clientY); }}>
                    <td className="mono ellipsis">{x.name}{x.state && x.state !== "running" && <span className="chip sm warn">{x.state}</span>}{x.exclusive && <span className="chip sm">exclusive</span>}</td>
                    <td>{x.type}{x.durable ? "" : " · transient"}</td>
                    <td className={"n" + (x.ready > 0 && !x.consumers ? " bk-warn" : "")}>{x.ready.toLocaleString()}</td>
                    <td className="n">{x.unacked.toLocaleString()}</td>
                    <td className="n">{x.consumers}</td>
                    <td className="n">{fmtRate(x.publishRate)}</td>
                    <td className="n">{fmtRate(x.deliverRate)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {list && !shown.length && <div className="dbx-empty">{list.length ? "No queue matches." : "No queues in this vhost yet — make one with New queue."}</div>}
        </div>
        {sel && <QueuePanel key={sel + "|" + tick} conn={conn} name={sel} onClose={() => setSel(undefined)} onRead={() => setReading(sel)} onAct={(a, x, y) => act(sel, a, x, y)} />}
      </div>
      {creating && <QueueDialog conn={conn} onClose={() => setCreating(false)} onDone={(name) => { setCreating(false); setSel(name); reload(); }} />}
    </div>
  );
}

export function BindingTable({ list, side, onUnbind }: { list: RabbitBinding[]; side: "source" | "destination"; onUnbind?(b: RabbitBinding, x: number, y: number): void }) {
  if (!list.length) return <div className="dbx-empty">No bindings.</div>;
  return (
    <table className="bk-tbl">
      <thead><tr><th>{side === "source" ? "From exchange" : "To"}</th><th>Routing key</th>{onUnbind && <th />}</tr></thead>
      <tbody>
        {list.map((b, i) => (
          <tr key={i} title={b.args && Object.keys(b.args).length ? "Arguments: " + JSON.stringify(b.args) : undefined}>
            <td className="mono ellipsis">{side === "source" ? b.source || <span className="faint">(default exchange)</span> : <>{b.destination}{b.destinationType === "exchange" && <span className="chip sm">exchange</span>}</>}</td>
            <td className="mono ellipsis">{b.routingKey || <span className="faint">—</span>}</td>
            {onUnbind && <td>{b.source && <button className="btn ghost xs" title="Remove this binding" onClick={(x) => onUnbind(b, x.clientX, x.clientY)}><Icon name="x" size={11} />Unbind</button>}</td>}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function QueuePanel({ conn, name, onClose, onRead, onAct }: { conn: string; name: string; onClose(): void; onRead(): void; onAct(a: "purge" | "delete", x: number, y: number): void }) {
  const [info, setInfo] = useState<RabbitQueueInfo>();
  const [err, setErr] = useState<string>();
  const [tab, setTab] = useState<"overview" | "bindings" | "consumers">("overview");
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const c = new AbortController();
    api.rabbitQueue(conn, name, c.signal).then((i) => { setInfo(i); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, name, tick]);
  const unbind = async (b: RabbitBinding, x: number, y: number) => {
    if ((await askText(x, y, `Type unbind to stop routing ${b.source} → ${b.destination}${b.routingKey ? ` (${b.routingKey})` : ""}`, "unbind"))?.trim() !== "unbind") return;
    try { await api.rabbitUnbind(conn, b); done("Unbound"); setTick((n) => n + 1); } catch (e) { fail(e); }
  };
  const q = info?.queue;
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="rows" size={13} />
        <b className="mono ellipsis grow" title={name}>{name}</b>
        <button className="btn ghost xs icon" title="Copy name" onClick={() => void copyText(name, "the queue name")}><Icon name="copy" size={12} /></button>
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      <div className="bk-acts">
        <button className="btn sm" onClick={onRead}><Icon name="message" size={12} />Messages</button>
        <button className="btn sm" onClick={(x) => onAct("purge", x.clientX, x.clientY)}><Icon name="eraser" size={12} />Purge</button>
        <button className="btn sm danger" onClick={(x) => onAct("delete", x.clientX, x.clientY)}><Icon name="trash" size={12} />Delete</button>
      </div>
      <div className="dbx-ctabs">
        <button type="button" className={"dbx-ctab" + (tab === "overview" ? " on" : "")} onClick={() => setTab("overview")}>Overview</button>
        <button type="button" className={"dbx-ctab" + (tab === "bindings" ? " on" : "")} onClick={() => setTab("bindings")}>Bindings{info ? ` (${info.bindings.length})` : ""}</button>
        <button type="button" className={"dbx-ctab" + (tab === "consumers" ? " on" : "")} onClick={() => setTab("consumers")}>Consumers{info ? ` (${info.consumers.length})` : ""}</button>
      </div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!info && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {q && info && tab === "overview" && (
        <div className="bk-pbody">
          <dl className="kv bk-kv">
            <dt>Type</dt><dd>{q.type}{q.durable ? " · durable" : " · transient"}{q.autoDelete ? " · auto-delete" : ""}{q.exclusive ? " · exclusive" : ""}</dd>
            {q.state && <><dt>State</dt><dd>{q.state}</dd></>}
            {q.node && <><dt>Node</dt><dd className="mono">{q.node}</dd></>}
            <dt>Messages</dt><dd>{q.messages.toLocaleString()} · {q.ready.toLocaleString()} ready · {q.unacked.toLocaleString()} unacked</dd>
            <dt>Rates</dt><dd>in {fmtRate(q.publishRate)} · out {fmtRate(q.deliverRate)}</dd>
            <dt>Consumers</dt><dd>{q.consumers}</dd>
            <dt>Memory</dt><dd>{fmtBytes(q.memory)}</dd>
            {q.idleSince && <><dt>Idle since</dt><dd className="mono">{q.idleSince}</dd></>}
            {Object.entries(q.args ?? {}).map(([k, v]) => <><dt key={k + "-k"} className="mono">{k}</dt><dd key={k + "-v"} className="mono">{argText(v)}</dd></>)}
          </dl>
        </div>
      )}
      {info && tab === "bindings" && <div className="bk-pbody"><BindingTable list={info.bindings} side="source" onUnbind={(b, x, y) => void unbind(b, x, y)} /></div>}
      {info && tab === "consumers" && (
        <div className="bk-pbody">
          {info.consumers.length ? (
            <table className="bk-tbl">
              <thead><tr><th>Consumer</th><th>Peer</th><th className="n">Prefetch</th><th>Ack</th></tr></thead>
              <tbody>
                {info.consumers.map((c) => (
                  <tr key={c.tag + c.channel} title={c.connection}>
                    <td className="mono ellipsis">{c.tag}</td>
                    <td className="mono ellipsis">{c.peer}</td>
                    <td className="n">{c.prefetch || "—"}</td>
                    <td>{c.ackRequired ? "manual" : "auto"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <div className="dbx-empty">No consumers on this queue.</div>}
        </div>
      )}
    </div>
  );
}

const TYPES: [RabbitQueueType, string][] = [["classic", "Classic"], ["quorum", "Quorum — replicated, durable"], ["stream", "Stream — an append-only log"]];

function QueueDialog({ conn, onClose, onDone }: { conn: string; onClose(): void; onDone(name: string): void }) {
  const [name, setName] = useState("");
  const [type, setType] = useState<RabbitQueueType>("classic");
  const [durable, setDurable] = useState(true);
  const [autoDelete, setAutoDelete] = useState(false);
  const [ttl, setTtl] = useState("");
  const [maxLength, setMaxLength] = useState("");
  const [dlx, setDlx] = useState("");
  const [dlk, setDlk] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const replicated = type !== "classic";
  const save = async () => {
    const n = name.trim();
    if (!n) return;
    setBusy(true); setErr(undefined);
    try {
      await api.rabbitSaveQueue(conn, { name: n, type, durable: durable || replicated, autoDelete: autoDelete && !replicated, messageTtl: Number(ttl) > 0 ? Number(ttl) * 1000 : undefined, maxLength: Number(maxLength) || undefined, deadLetterExchange: dlx.trim() || undefined, deadLetterKey: dlk.trim() || undefined });
      done(`Created ${n}`);
      onDone(n);
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain title="New queue" onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !name.trim()}>{busy ? "Creating…" : "Create"}</button></>}>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Name</span><input className="input mono" autoFocus value={name} placeholder="orders.created" spellCheck={false} onChange={(x) => setName(x.target.value)} /></label>
        <label className="f"><span className="vault-lbl">Type</span>
          <Select value={type} onChange={(v) => setType(v as RabbitQueueType)} options={TYPES.map(([v, l]) => ({ value: v, label: l }))} />
        </label>
      </div>
      <label className="dbx-check"><input type="checkbox" checked={durable || replicated} disabled={replicated} onChange={(x) => setDurable(x.target.checked)} /><span>Durable — survives a broker restart</span></label>
      <label className="dbx-check"><input type="checkbox" checked={autoDelete && !replicated} disabled={replicated} onChange={(x) => setAutoDelete(x.target.checked)} /><span>Auto-delete — goes when its last consumer leaves</span></label>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Message TTL (s)</span><input className="input mono" inputMode="numeric" value={ttl} placeholder="forever" onChange={(x) => setTtl(x.target.value.replace(/\D/g, ""))} /></label>
        <label className="f grow"><span className="vault-lbl">Max length</span><input className="input mono" inputMode="numeric" value={maxLength} placeholder="no limit" onChange={(x) => setMaxLength(x.target.value.replace(/\D/g, ""))} /></label>
      </div>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Dead-letter exchange (optional)</span><input className="input mono" value={dlx} placeholder="dlx" spellCheck={false} onChange={(x) => setDlx(x.target.value)} /></label>
        <label className="f grow"><span className="vault-lbl">Dead-letter routing key</span><input className="input mono" value={dlk} disabled={!dlx.trim()} placeholder="the message's own" spellCheck={false} onChange={(x) => setDlk(x.target.value)} /></label>
      </div>
      <div className="hint">A new queue is bound to the default exchange by its name; bind it to others on the Exchanges page.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- a queue's messages

function QueueMessages({ conn, queue, onBack }: { conn: string; queue: string; onBack(): void }) {
  const [count, setCount] = useState(50);
  const [msgs, setMsgs] = useState<BrokerMessage[]>();
  const [removed, setRemoved] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [sel, setSel] = useState<BrokerMessage>();
  const get = async (remove: boolean, x?: number, y?: number) => {
    if (remove && x !== undefined && y !== undefined && (await askText(x, y, `Type remove to take up to ${count} messages out of ${queue} for good`, "remove"))?.trim() !== "remove") return;
    setBusy(true); setErr(undefined); setSel(undefined);
    try {
      const r = await api.rabbitGet(conn, { queue, count, remove });
      setMsgs(r.messages);
      setRemoved(remove);
      if (remove) done(`Took ${r.messages.length} message${r.messages.length === 1 ? "" : "s"} out of ${queue}`);
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); }
  };
  useEffect(() => { void get(false); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const needle = q.trim().toLowerCase();
  const shown = useMemo(() => (msgs ?? []).filter((m) => !needle || m.topic.toLowerCase().includes(needle) || m.value.toLowerCase().includes(needle)), [msgs, needle]);
  return (
    <div className="rds-page">
      <div className="bk-bar">
        <button type="button" className="btn sm ghost" title="Back to the queues" onClick={onBack}><Icon name="chevL" size={12} />Queues</button>
        <b className="mono">{queue}</b>
        <Select className="bk-sel" value={String(count)} onChange={(v) => setCount(Number(v))} options={[10, 50, 100, 500, 1000].map((n) => ({ value: String(n), label: `${n} messages` }))} />
        <button className="btn sm primary" disabled={busy} title="Reads them from the front of the queue and puts them back (marked redelivered)" onClick={() => void get(false)}><Icon name="eye" size={12} />Peek</button>
        <button className="btn sm danger" disabled={busy} title="Takes them out of the queue and acknowledges them — they're gone" onClick={(x) => void get(true, x.clientX, x.clientY)}><Icon name="download" size={12} />Get &amp; remove…</button>
        {busy && <span className="spinner" />}
        {msgs && <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Find in routing keys and values…" />}
        {msgs && <span className="faint bk-count">{needle ? `${shown.length} of ${msgs.length}` : msgs.length} message{msgs.length === 1 ? "" : "s"}{removed ? " · taken out" : " · put back"}</span>}
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {!msgs && !err && <div className="dbx-empty"><span className="spinner" /></div>}
          {msgs && (shown.length ? (
            <table className="bk-tbl bk-msgs">
              <thead><tr><th className="n">#</th><th>Routing key</th><th>Exchange</th><th>Value</th></tr></thead>
              <tbody>
                {shown.map((m) => (
                  <tr key={m.seq} className={sel === m ? "sel" : ""} onClick={() => setSel(m)}>
                    <td className="n">{m.seq}</td>
                    <td className="mono ellipsis bk-key">{m.topic || <span className="faint">—</span>}{m.redelivered && <span className="chip sm" title="Delivered before">redelivered</span>}</td>
                    <td className="mono ellipsis bk-key">{m.exchange || <span className="faint">(default)</span>}</td>
                    <td className={"mono ellipsis bk-val" + (m.valueBin ? " bk-warn" : "")}>{oneLine(m.value)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <div className="dbx-empty">{msgs.length ? "No message matches." : "The queue has no messages ready."}</div>)}
        </div>
        {sel && <RabbitMessageDetail m={sel} onClose={() => setSel(undefined)} actions={<button className="btn sm" disabled={sel.valueBin || sel.cut} onClick={() => publishAgain(conn, sel)}><Icon name="send" size={12} />Publish again…</button>} />}
      </div>
    </div>
  );
}

export function RabbitMessageDetail({ m, onClose, actions }: { m: BrokerMessage; onClose(): void; actions?: React.ReactNode }) {
  const json = pretty(m);
  const props = Object.entries(m.props ?? {}).sort(([a], [b]) => a.localeCompare(b));
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="message" size={13} />
        <b className="mono ellipsis grow" title={m.topic}>{m.topic || "(no routing key)"}</b>
        <button className="btn ghost xs icon" title="Copy the value" onClick={() => void copyText(m.value, "the value")}><Icon name="copy" size={12} /></button>
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      <dl className="kv bk-kv">
        <dt>Exchange</dt><dd className="mono">{m.exchange || "(default)"}</dd>
        <dt>Routing key</dt><dd className="mono">{m.topic || "—"}</dd>
        {m.at > 0 && <><dt>Time</dt><dd className="mono">{fmtTime(m.at)}</dd></>}
        <dt>Size</dt><dd>{m.size.toLocaleString()} bytes{m.cut ? " — the first 256 KB are shown" : ""}{m.redelivered ? " · redelivered" : ""}</dd>
        {props.map(([k, v]) => <><dt key={k + "-k"} className="mono">{k}</dt><dd key={k + "-v"} className="mono">{v}</dd></>)}
      </dl>
      {actions && <div className="bk-acts">{actions}</div>}
      <div className="bk-pbody">
        {!!m.headers?.length && (
          <>
            <div className="bk-sub">Headers</div>
            <table className="bk-tbl"><tbody>{m.headers.map((h, i) => <tr key={i}><td className="mono">{h.key}</td><td className="mono">{h.value}</td></tr>)}</tbody></table>
          </>
        )}
        <div className="bk-sub">Value{json ? " · JSON" : m.valueBin ? " · binary — bytes that aren't text shown as \\xNN" : ""}</div>
        <pre className="bk-pre">{json ?? (m.value || "(empty)")}</pre>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- shared by exchanges, publish, live

interface RabbitDraft {
  exchange?: string; routingKey?: string; value?: string; headers?: BrokerHeader[];
  contentType?: string; persistent?: boolean; messageId?: string; correlationId?: string; replyTo?: string; expiration?: string; type?: string; priority?: string;
}
/** Per connection: the message being written on Publish, and the exchange Live listens to. */
const useRabbitUI = create<{ draft: Record<string, RabbitDraft | undefined>; live: Record<string, string | undefined>; setDraft(conn: string, d?: RabbitDraft): void; setLive(conn: string, ex?: string): void }>((set) => ({
  draft: {},
  live: {},
  setDraft: (conn, d) => set((s) => ({ draft: { ...s.draft, [conn]: d } })),
  setLive: (conn, ex) => set((s) => ({ live: { ...s.live, [conn]: ex } })),
}));

function openPublish(conn: string, d: RabbitDraft) {
  const U = useRabbitUI.getState();
  U.setDraft(conn, { ...U.draft[conn], ...d });
  useBrokers.getState().setPage(conn, "publish");
}

function openLive(conn: string, exchange: string) {
  useRabbitUI.getState().setLive(conn, exchange);
  useBrokers.getState().setPage(conn, "live");
}

/** Opens Publish with a message's exchange, routing key, value, headers and properties. */
function publishAgain(conn: string, m: BrokerMessage) {
  const p = m.props ?? {};
  openPublish(conn, {
    exchange: m.exchange ?? "", routingKey: m.topic, value: m.value, headers: (m.headers ?? []).map((h) => ({ key: h.key, value: h.value })),
    contentType: p.content_type, persistent: p.delivery_mode === "2", messageId: p.message_id, correlationId: p.correlation_id, replyTo: p.reply_to, type: p.type,
  });
}

function useExchanges(conn: string): RabbitExchange[] {
  const [list, setList] = useState<RabbitExchange[]>([]);
  useEffect(() => { const c = new AbortController(); api.rabbitExchanges(conn, c.signal).then(setList, () => undefined); return () => c.abort(); }, [conn]);
  return list;
}

function useQueueNames(conn: string): string[] {
  const [list, setList] = useState<string[]>([]);
  useEffect(() => { const c = new AbortController(); api.rabbitQueues(conn, c.signal).then((l) => setList(l.map((q) => q.name)), () => undefined); return () => c.abort(); }, [conn]);
  return list;
}

/** Whether a text is JSON (undefined: it doesn't look like it's meant to be). */
function jsonOK(v: string) {
  const t = v.trim();
  if (!/^[[{]/.test(t)) return undefined;
  try { JSON.parse(t); return true; } catch { return false; }
}

// ---------------------------------------------------------------- exchanges

const EX_TYPES: [RabbitExchangeType, string][] = [["direct", "Direct — by routing key"], ["topic", "Topic — by routing key pattern (* and #)"], ["fanout", "Fanout — to every bound queue"], ["headers", "Headers — by the message's headers"]];
const builtIn = (n: string) => n === "" || n.startsWith("amq.");
const exLabel = (n: string) => n || "(AMQP default)";

function Exchanges({ conn }: { conn: string }) {
  const [list, setList] = useState<RabbitExchange[]>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [showBuiltIn, setShowBuiltIn] = useState(false);
  const [sel, setSel] = useState<string>(); // "" is the default exchange
  const [creating, setCreating] = useState(false);
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    api.rabbitExchanges(conn, c.signal).then((l) => { setList(l); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, tick]);
  const del = async (name: string, x: number, y: number) => {
    if ((await askText(x, y, `Type ${name} to delete the exchange — its bindings go too`, name))?.trim() !== name) return;
    try { await api.rabbitDeleteExchange(conn, name); done(`Deleted ${name}`); if (sel === name) setSel(undefined); reload(); } catch (e) { fail(e); }
  };
  const needle = q.trim().toLowerCase();
  const shown = (list ?? []).filter((e) => (showBuiltIn || !builtIn(e.name)) && (!needle || e.name.toLowerCase().includes(needle)));
  const hidden = (list ?? []).filter((e) => builtIn(e.name)).length;
  const menu = (e: RabbitExchange, x: number, y: number) => openMenu(x, y, [
    { label: "Publish to it…", icon: "send", run: () => openPublish(conn, { exchange: e.name }) },
    { label: "Listen live", icon: "activity", disabled: e.name === "", run: () => openLive(conn, e.name) },
    { label: "Copy name", icon: "copy", run: () => void copyText(e.name, "the exchange name") },
    "-",
    { label: "Delete exchange…", icon: "trash", danger: true, disabled: builtIn(e.name), run: () => void del(e.name, x, y) },
  ]);
  return (
    <div className="rds-page">
      <div className="bk-bar">
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter exchanges…" />
        {hidden > 0 && <label className="dbx-check"><input type="checkbox" checked={showBuiltIn} onChange={(x) => setShowBuiltIn(x.target.checked)} /><span>Built-in ({hidden})</span></label>}
        <span className="faint bk-count">{list ? `${shown.length} of ${list.length}` : ""}</span>
        <span className="spacer" />
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
        <button className="btn sm primary" onClick={() => setCreating(true)}><Icon name="plus" size={12} />New exchange</button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {!list && !err && <div className="dbx-empty"><span className="spinner" /></div>}
          {list && shown.length > 0 && (
            <table className="bk-tbl">
              <thead><tr><th>Exchange</th><th>Type</th><th>Features</th><th className="n">In</th><th className="n">Out</th></tr></thead>
              <tbody>
                {shown.map((e) => (
                  <tr key={e.name || "(default)"} className={sel === e.name ? "sel" : ""} onClick={() => setSel(e.name)} onContextMenu={(x) => { x.preventDefault(); menu(e, x.clientX, x.clientY); }}>
                    <td className="mono ellipsis">{e.name || <span className="faint">{exLabel(e.name)}</span>}</td>
                    <td>{e.type}</td>
                    <td>{e.durable ? "durable" : "transient"}{e.autoDelete ? " · auto-delete" : ""}{e.internal ? " · internal" : ""}</td>
                    <td className="n">{fmtRate(e.publishInRate)}</td>
                    <td className="n">{fmtRate(e.publishOutRate)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {list && !shown.length && <div className="dbx-empty">{list.length ? "No exchange matches." : "No exchanges."}</div>}
        </div>
        {sel !== undefined && <ExchangePanel key={sel + "|" + tick} conn={conn} name={sel} onClose={() => setSel(undefined)} onDelete={(x, y) => void del(sel, x, y)} />}
      </div>
      {creating && <ExchangeDialog conn={conn} onClose={() => setCreating(false)} onDone={(name) => { setCreating(false); setSel(name); reload(); }} />}
    </div>
  );
}

function ExchangePanel({ conn, name, onClose, onDelete }: { conn: string; name: string; onClose(): void; onDelete(x: number, y: number): void }) {
  const [info, setInfo] = useState<RabbitExchangeInfo>();
  const [err, setErr] = useState<string>();
  const [tab, setTab] = useState<"out" | "in">("out");
  const [binding, setBinding] = useState(false);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const c = new AbortController();
    api.rabbitExchange(conn, name, c.signal).then((i) => { setInfo(i); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, name, tick]);
  const unbind = async (b: RabbitBinding, x: number, y: number) => {
    if ((await askText(x, y, `Type unbind to stop routing ${b.source} → ${b.destination}${b.routingKey ? ` (${b.routingKey})` : ""}`, "unbind"))?.trim() !== "unbind") return;
    try { await api.rabbitUnbind(conn, b); done("Unbound"); setTick((n) => n + 1); } catch (e) { fail(e); }
  };
  const e = info?.exchange;
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="route" size={13} />
        <b className="mono ellipsis grow" title={exLabel(name)}>{exLabel(name)}</b>
        {name && <button className="btn ghost xs icon" title="Copy name" onClick={() => void copyText(name, "the exchange name")}><Icon name="copy" size={12} /></button>}
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      <div className="bk-acts">
        <button className="btn sm" disabled={name === ""} title={name === "" ? "The default exchange routes by queue name and takes no bindings" : undefined} onClick={() => setBinding(true)}><Icon name="plus" size={12} />Bind…</button>
        <button className="btn sm" onClick={() => openPublish(conn, { exchange: name })}><Icon name="send" size={12} />Publish</button>
        <button className="btn sm" disabled={name === ""} onClick={() => openLive(conn, name)}><Icon name="activity" size={12} />Live</button>
        <button className="btn sm danger" disabled={builtIn(name)} onClick={(x) => onDelete(x.clientX, x.clientY)}><Icon name="trash" size={12} />Delete</button>
      </div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!info && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {e && info && (
        <>
          <dl className="kv bk-kv">
            <dt>Type</dt><dd>{e.type}</dd>
            <dt>Features</dt><dd>{e.durable ? "durable" : "transient"}{e.autoDelete ? " · auto-delete" : ""}{e.internal ? " · internal (exchanges route to it, clients can't publish)" : ""}</dd>
            <dt>Rates</dt><dd>in {fmtRate(e.publishInRate)} · out {fmtRate(e.publishOutRate)}</dd>
            {Object.entries(e.args ?? {}).map(([k, v]) => <><dt key={k + "-k"} className="mono">{k}</dt><dd key={k + "-v"} className="mono">{argText(v)}</dd></>)}
          </dl>
          {name === "" ? <div className="bk-note faint">The default exchange delivers a message to the queue whose name is its routing key; every queue is bound to it.</div> : (
            <>
              <div className="dbx-ctabs">
                <button type="button" className={"dbx-ctab" + (tab === "out" ? " on" : "")} onClick={() => setTab("out")}>Routes to ({info.bindings.length})</button>
                <button type="button" className={"dbx-ctab" + (tab === "in" ? " on" : "")} onClick={() => setTab("in")}>Routed from ({info.incoming.length})</button>
              </div>
              <div className="bk-pbody">
                {tab === "out" ? <BindingTable list={info.bindings} side="destination" onUnbind={(b, x, y) => void unbind(b, x, y)} /> : <BindingTable list={info.incoming} side="source" onUnbind={(b, x, y) => void unbind(b, x, y)} />}
              </div>
            </>
          )}
        </>
      )}
      {binding && e && <BindDialog conn={conn} source={name} type={e.type} onClose={() => setBinding(false)} onDone={() => { setBinding(false); setTick((n) => n + 1); }} />}
    </div>
  );
}

function BindDialog({ conn, source, type, onClose, onDone }: { conn: string; source: string; type: string; onClose(): void; onDone(): void }) {
  const queues = useQueueNames(conn);
  const exchanges = useExchanges(conn);
  const [kind, setKind] = useState<"queue" | "exchange">("queue");
  const [dest, setDest] = useState("");
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const save = async () => {
    if (!dest.trim()) return;
    setBusy(true); setErr(undefined);
    try {
      await api.rabbitBind(conn, { source, destination: dest.trim(), destinationType: kind, routingKey: key });
      done(`Bound ${source} → ${dest.trim()}`);
      onDone();
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  const options = kind === "queue" ? queues : exchanges.map((e) => e.name).filter((n) => n && n !== source);
  return (
    <Dialog plain title={`Bind ${source}`} onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !dest.trim()}>{busy ? "Binding…" : "Bind"}</button></>}>
      <div className="dbx-row">
        <label className="f"><span className="vault-lbl">To a</span>
          <Select value={kind} onChange={(v) => { setKind(v as "queue" | "exchange"); setDest(""); }} options={[{ value: "queue", label: "Queue" }, { value: "exchange", label: "Exchange" }]} />
        </label>
        <label className="f grow"><span className="vault-lbl">{kind === "queue" ? "Queue" : "Exchange"}</span>
          <input className="input mono" autoFocus list={"bk-bind-" + conn} value={dest} spellCheck={false} onChange={(x) => setDest(x.target.value)} />
          <datalist id={"bk-bind-" + conn}>{options.map((o) => <option key={o} value={o} />)}</datalist>
        </label>
      </div>
      {type !== "fanout" && type !== "headers" && <label className="f"><span className="vault-lbl">Routing key</span><input className="input mono" value={key} placeholder={type === "topic" ? "orders.*.created — or orders.#" : "orders.created"} spellCheck={false} onChange={(x) => setKey(x.target.value)} /></label>}
      <div className="hint">{type === "topic" ? "Words are dot-separated: * matches one word, # zero or more." : type === "fanout" ? "A fanout exchange sends every message to every binding; the key isn't used." : type === "headers" ? "Bound without arguments, a headers exchange sends it every message." : "A direct exchange sends a message to the bindings whose key is its routing key."}</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

function ExchangeDialog({ conn, onClose, onDone }: { conn: string; onClose(): void; onDone(name: string): void }) {
  const [name, setName] = useState("");
  const [type, setType] = useState<RabbitExchangeType>("topic");
  const [durable, setDurable] = useState(true);
  const [autoDelete, setAutoDelete] = useState(false);
  const [internal, setInternal] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const save = async () => {
    const n = name.trim();
    if (!n) return;
    setBusy(true); setErr(undefined);
    try {
      await api.rabbitSaveExchange(conn, { name: n, type, durable, autoDelete, internal });
      done(`Created ${n}`);
      onDone(n);
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain title="New exchange" onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !name.trim()}>{busy ? "Creating…" : "Create"}</button></>}>
      <label className="f"><span className="vault-lbl">Name</span><input className="input mono" autoFocus value={name} placeholder="orders" spellCheck={false} onChange={(x) => setName(x.target.value)} /></label>
      <label className="f"><span className="vault-lbl">Type</span>
        <Select value={type} onChange={(v) => setType(v as RabbitExchangeType)} options={EX_TYPES.map(([v, l]) => ({ value: v, label: l }))} />
      </label>
      <label className="dbx-check"><input type="checkbox" checked={durable} onChange={(x) => setDurable(x.target.checked)} /><span>Durable — survives a broker restart</span></label>
      <label className="dbx-check"><input type="checkbox" checked={autoDelete} onChange={(x) => setAutoDelete(x.target.checked)} /><span>Auto-delete — goes when its last binding does</span></label>
      <label className="dbx-check"><input type="checkbox" checked={internal} onChange={(x) => setInternal(x.target.checked)} /><span>Internal — only other exchanges route to it</span></label>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- publish

interface Sent { id: number; at: number; exchange: string; routingKey: string; size: number }

function RabbitPublish({ conn }: { conn: string }) {
  const exchanges = useExchanges(conn);
  const queues = useQueueNames(conn);
  const [draft] = useState(() => useRabbitUI.getState().draft[conn]);
  const [exchange, setExchange] = useState(draft?.exchange ?? "");
  const [routingKey, setRoutingKey] = useState(draft?.routingKey ?? "");
  const [value, setValue] = useState(draft?.value ?? "");
  const [headers, setHeaders] = useState<BrokerHeader[]>(draft?.headers ?? []);
  const [contentType, setContentType] = useState(draft?.contentType ?? "");
  const [persistent, setPersistent] = useState(draft?.persistent ?? true);
  const [messageId, setMessageId] = useState(draft?.messageId ?? "");
  const [correlationId, setCorrelationId] = useState(draft?.correlationId ?? "");
  const [replyTo, setReplyTo] = useState(draft?.replyTo ?? "");
  const [expiration, setExpiration] = useState(draft?.expiration ?? "");
  const [type, setType] = useState(draft?.type ?? "");
  const [priority, setPriority] = useState(draft?.priority ?? "");
  const [showProps, setShowProps] = useState(!!(draft?.contentType || draft?.messageId || draft?.correlationId || draft?.replyTo || draft?.type));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [sent, setSent] = useState<Sent[]>([]);
  // What's being written stays when another page is opened.
  const latest = useRef<RabbitDraft>({});
  latest.current = { exchange, routingKey, value, headers, contentType, persistent, messageId, correlationId, replyTo, expiration, type, priority };
  useEffect(() => () => useRabbitUI.getState().setDraft(conn, latest.current), [conn]);
  const json = jsonOK(value);
  const setHeader = (i: number, p: Partial<BrokerHeader>) => setHeaders((hs) => hs.map((h, j) => (j === i ? { ...h, ...p } : h)));
  const send = async () => {
    if (busy || (exchange === "" && !routingKey.trim())) return;
    setBusy(true); setErr(undefined);
    try {
      const m = await api.rabbitPublish(conn, {
        exchange, routingKey, value, headers: headers.filter((h) => h.key.trim()),
        contentType: contentType.trim() || undefined, persistent, messageId: messageId.trim() || undefined, correlationId: correlationId.trim() || undefined,
        replyTo: replyTo.trim() || undefined, expiration: Number(expiration) > 0 ? String(Number(expiration) * 1000) : undefined, type: type.trim() || undefined,
        priority: Number(priority) > 0 ? Math.min(Number(priority), 255) : undefined,
      });
      setSent((l) => [{ id: Date.now() + Math.random(), at: m.at, exchange, routingKey, size: m.size }, ...l].slice(0, 20));
    } catch (x) { setErr(errMsg(x)); } finally { setBusy(false); }
  };
  return (
    <div className="rds-page bk-scroll">
      <form className="bk-form" onSubmit={(x) => { x.preventDefault(); void send(); }}>
        <div className="dbx-row">
          <label className="f grow"><span className="vault-lbl">Exchange</span>
            <Select className="mono" value={exchange} onChange={setExchange} options={[
              { value: "", label: "(AMQP default) — to the queue the routing key names" },
              ...exchanges.filter((e) => e.name && !e.internal).map((e) => ({ value: e.name, label: `${e.name} · ${e.type}` })),
            ]} />
          </label>
          <label className="f grow"><span className="vault-lbl">{exchange === "" ? "Queue (routing key)" : "Routing key"}</span>
            <input className="input mono" list={exchange === "" ? "bk-rq-" + conn : undefined} value={routingKey} placeholder={exchange === "" ? "orders.created" : "orders.eu.created"} spellCheck={false} onChange={(x) => setRoutingKey(x.target.value)} />
            <datalist id={"bk-rq-" + conn}>{queues.map((q) => <option key={q} value={q} />)}</datalist>
          </label>
        </div>
        <div className="f">
          <span className="vault-lbl">Headers</span>
          {headers.map((h, i) => (
            <div key={i} className="bk-hdr">
              <input className="input mono" value={h.key} placeholder="name" spellCheck={false} onChange={(x) => setHeader(i, { key: x.target.value })} />
              <input className="input mono grow" value={h.value} placeholder="value" spellCheck={false} onChange={(x) => setHeader(i, { value: x.target.value })} />
              <button type="button" className="btn ghost xs icon" title="Remove" onClick={() => setHeaders((hs) => hs.filter((_, j) => j !== i))}><Icon name="x" size={12} /></button>
            </div>
          ))}
          <div><button type="button" className="btn ghost xs" onClick={() => setHeaders((hs) => [...hs, { key: "", value: "" }])}><Icon name="plus" size={11} />Add header</button></div>
        </div>
        <div>
          <button type="button" className="btn ghost xs" onClick={() => setShowProps((v) => !v)}><Icon name={showProps ? "chevD" : "chevR"} size={11} />Properties</button>
          <label className="dbx-check" style={{ display: "inline-flex", marginLeft: 12 }}><input type="checkbox" checked={persistent} onChange={(x) => setPersistent(x.target.checked)} /><span>Persistent — kept on disk by durable queues</span></label>
        </div>
        {showProps && <>
          <div className="dbx-row">
            <label className="f grow"><span className="vault-lbl">Content type</span><input className="input mono" list="bk-ctypes" value={contentType} placeholder="application/json" spellCheck={false} onChange={(x) => setContentType(x.target.value)} />
              <datalist id="bk-ctypes"><option value="application/json" /><option value="text/plain" /><option value="application/octet-stream" /></datalist>
            </label>
            <label className="f grow"><span className="vault-lbl">Type</span><input className="input mono" value={type} placeholder="order.created" spellCheck={false} onChange={(x) => setType(x.target.value)} /></label>
          </div>
          <div className="dbx-row">
            <label className="f grow"><span className="vault-lbl">Message ID</span><input className="input mono" value={messageId} spellCheck={false} onChange={(x) => setMessageId(x.target.value)} /></label>
            <label className="f grow"><span className="vault-lbl">Correlation ID</span><input className="input mono" value={correlationId} spellCheck={false} onChange={(x) => setCorrelationId(x.target.value)} /></label>
          </div>
          <div className="dbx-row">
            <label className="f grow"><span className="vault-lbl">Reply to</span><input className="input mono" value={replyTo} placeholder="a queue" spellCheck={false} onChange={(x) => setReplyTo(x.target.value)} /></label>
            <label className="f"><span className="vault-lbl">Expires after (s)</span><input className="input mono" inputMode="numeric" value={expiration} placeholder="never" onChange={(x) => setExpiration(x.target.value.replace(/\D/g, ""))} /></label>
            <label className="f dbx-port"><span className="vault-lbl">Priority</span><input className="input mono" inputMode="numeric" value={priority} placeholder="0" onChange={(x) => setPriority(x.target.value.replace(/\D/g, ""))} /></label>
          </div>
        </>}
        <label className="f"><span className="vault-lbl">Value{json === false && <span className="bk-warn"> — not valid JSON</span>}</span>
          <textarea className="input mono bk-value" value={value} spellCheck={false} placeholder='{"id": 1}'
            onChange={(x) => setValue(x.target.value)} onKeyDown={(x) => { if (x.key === "Enter" && (x.metaKey || x.ctrlKey)) { x.preventDefault(); void send(); } }} />
        </label>
        <div className="bk-row">
          <button type="submit" className="btn primary" disabled={busy || (exchange === "" && !routingKey.trim())}><Icon name="send" size={12} />{busy ? "Publishing…" : "Publish"}</button>
          {json && <button type="button" className="btn ghost" onClick={() => setValue(JSON.stringify(JSON.parse(value), null, 2))}>Format JSON</button>}
          <span className="hint">⌘↩ publishes · a message no queue gets is reported</span>
        </div>
        <ErrLine err={err} />
        {sent.length > 0 && (
          <table className="bk-tbl">
            <thead><tr><th>Published</th><th>Exchange</th><th>Routing key</th><th className="n">Size</th></tr></thead>
            <tbody>
              {sent.map((s) => (
                <tr key={s.id}>
                  <td className="mono bk-time">{fmtTime(s.at)}</td>
                  <td className="mono ellipsis">{exLabel(s.exchange)}</td>
                  <td className="mono ellipsis">{s.routingKey || "—"}</td>
                  <td className="n">{s.size.toLocaleString()} B</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </form>
    </div>
  );
}

// ---------------------------------------------------------------- live: a tail of an exchange

const KEEP = 2000;

function RabbitLive({ conn }: { conn: string }) {
  const exchanges = useExchanges(conn);
  const [exchange, setExchange] = useState(() => useRabbitUI.getState().live[conn] ?? "");
  const [keys, setKeys] = useState("#");
  const [tail, setTail] = useState<string>();
  const [msgs, setMsgs] = useState<BrokerMessage[]>([]);
  const [warn, setWarn] = useState<string>();
  const [err, setErr] = useState<string>();
  const [closed, setClosed] = useState(false);
  const [paused, setPaused] = useState(false);
  const [held, setHeld] = useState(0);
  const [q, setQ] = useState("");
  const [sel, setSel] = useState<BrokerMessage>();
  const tailRef = useRef<string | undefined>(undefined);
  const pausedRef = useRef(false);
  const heldRef = useRef<BrokerMessage[]>([]);
  const stop = () => {
    const t = tailRef.current;
    tailRef.current = undefined;
    setTail(undefined);
    if (t) void api.brokerUntail(conn, t);
  };
  // Leaving the page stops the tail (and its queue goes with it).
  useEffect(() => () => { const t = tailRef.current; if (t) void api.brokerUntail(conn, t); }, [conn]);
  const start = async () => {
    stop();
    setErr(undefined); setWarn(undefined); setClosed(false); setMsgs([]); setSel(undefined);
    heldRef.current = []; setHeld(0);
    useRabbitUI.getState().setLive(conn, exchange);
    try {
      const id = await api.brokerTail(conn, { topics: [exchange, ...keys.split(",").map((s) => s.trim()).filter(Boolean)], partition: -1 });
      tailRef.current = id;
      setTail(id);
    } catch (x) { setErr(errMsg(x)); }
  };
  // Picks up what the tail heard, a few times a second.
  useEffect(() => {
    if (!tail) return;
    let alive = true, after = 0;
    void (async () => {
      while (alive) {
        try {
          const s = await api.brokerTailMessages(conn, tail, after);
          if (!alive) return;
          if (s.messages.length) {
            after = s.messages[s.messages.length - 1].seq;
            const fresh = [...s.messages].reverse();
            if (pausedRef.current) { heldRef.current = [...fresh, ...heldRef.current].slice(0, KEEP); setHeld(heldRef.current.length); }
            else setMsgs((m) => [...fresh, ...m].slice(0, KEEP));
          }
          setWarn(s.error);
          if (s.closed) { setClosed(true); tailRef.current = undefined; setTail(undefined); return; }
        } catch (x) { if (alive) setErr(errMsg(x)); return; }
        await new Promise((r) => setTimeout(r, 700));
      }
    })();
    return () => { alive = false; };
  }, [conn, tail]);
  const togglePause = () => {
    const next = !pausedRef.current;
    pausedRef.current = next;
    setPaused(next);
    if (!next && heldRef.current.length) {
      const h = heldRef.current;
      heldRef.current = []; setHeld(0);
      setMsgs((m) => [...h, ...m].slice(0, KEEP));
    }
  };
  const needle = q.trim().toLowerCase();
  const shown = useMemo(() => msgs.filter((m) => !needle || m.topic.toLowerCase().includes(needle) || m.value.toLowerCase().includes(needle)), [msgs, needle]);
  const type = exchanges.find((e) => e.name === exchange)?.type;
  return (
    <div className="rds-page">
      <form className="bk-bar" onSubmit={(x) => { x.preventDefault(); if (tail) stop(); else void start(); }}>
        <Select className="mono bk-sel" value={exchange} disabled={!!tail} onChange={setExchange} options={[
          { value: "", label: "Choose an exchange…" },
          ...exchanges.filter((e) => e.name).map((e) => ({ value: e.name, label: `${e.name} · ${e.type}` })),
        ]} />
        {type !== "fanout" && type !== "headers" && <input className="input mono bk-num" style={{ width: 200 }} value={keys} disabled={!!tail} placeholder="# — or orders.*, payments.#" title="Binding keys, comma-separated (topic: * one word, # zero or more)" spellCheck={false} onChange={(x) => setKeys(x.target.value)} />}
        {tail
          ? <button type="submit" className="btn sm"><Icon name="stop" size={12} />Stop</button>
          : <button type="submit" className="btn sm primary" disabled={!exchange}><Icon name="play" size={12} />Listen</button>}
        {tail && <button type="button" className="btn sm ghost" onClick={togglePause}><Icon name={paused ? "play" : "pause"} size={12} />{paused ? `Resume${held ? ` (${held} new)` : ""}` : "Pause"}</button>}
        <button type="button" className="btn sm ghost" disabled={!msgs.length} onClick={() => { setMsgs([]); setSel(undefined); }}>Clear</button>
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Find in routing keys and values…" />
        <span className="faint bk-count">{tail && <><span className="bk-live-dot" />listening · </>}{needle ? `${shown.length} of ${msgs.length}` : msgs.length} message{msgs.length === 1 ? "" : "s"}</span>
      </form>
      {(err || (closed && warn)) && <div className="rds-err"><ErrLine err={err ?? warn} /></div>}
      {!err && !closed && warn && <div className="bk-note bk-warn"><Icon name="alert" size={12} /> {warn}</div>}
      <div className="bk-split">
        <div className="bk-list">
          {shown.length ? (
            <table className="bk-tbl bk-msgs">
              <thead><tr><th>Time</th><th>Routing key</th><th>Value</th></tr></thead>
              <tbody>
                {shown.map((m) => (
                  <tr key={m.seq} className={sel === m ? "sel" : ""} onClick={() => setSel(m)}>
                    <td className="mono bk-time">{fmtTime(m.at)}</td>
                    <td className="mono ellipsis bk-key">{m.topic || <span className="faint">—</span>}</td>
                    <td className={"mono ellipsis bk-val" + (m.valueBin ? " bk-warn" : "")}>{oneLine(m.value)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <div className="dbx-empty">{tail ? "Listening — messages show here as the exchange routes them." : msgs.length ? "No message matches." : "Choose an exchange and Listen: a queue of this app's own is bound to it, so it sees a copy of what's routed — nobody's messages are taken. It goes when you stop."}</div>}
        </div>
        {sel && <RabbitMessageDetail m={sel} onClose={() => setSel(undefined)} actions={<button className="btn sm" disabled={sel.valueBin || sel.cut} onClick={() => publishAgain(conn, sel)}><Icon name="send" size={12} />Publish again…</button>} />}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- connections

function Connections({ conn }: { conn: string }) {
  const [list, setList] = useState<RabbitConnection[]>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    api.rabbitConnections(conn, c.signal).then((l) => { setList(l); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, tick]);
  const close = async (c: RabbitConnection, x: number, y: number) => {
    if ((await askText(x, y, `Type close to close ${c.client || c.name} — the client may reconnect`, "close"))?.trim() !== "close") return;
    try { await api.rabbitCloseConnection(conn, c.name); done("Closed the connection"); reload(); } catch (e) { fail(e); }
  };
  const needle = q.trim().toLowerCase();
  const shown = (list ?? []).filter((c) => !needle || [c.client, c.user, c.peer, c.vhost].some((s) => s?.toLowerCase().includes(needle)));
  return (
    <div className="rds-page">
      <div className="bk-bar">
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter by client, user, address or vhost…" />
        <span className="faint bk-count">{list ? `${shown.length} of ${list.length}` : ""}</span>
        <span className="spacer" />
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-list">
        {!list && !err && <div className="dbx-empty"><span className="spinner" /></div>}
        {list && shown.length > 0 && (
          <table className="bk-tbl">
            <thead><tr><th>Client</th><th>User</th><th>Vhost</th><th>Peer</th><th className="n">Channels</th><th className="n">In</th><th className="n">Out</th><th>Since</th></tr></thead>
            <tbody>
              {shown.map((c) => (
                <tr key={c.name} title={c.name} onContextMenu={(x) => { x.preventDefault(); openMenu(x.clientX, x.clientY, [
                  { label: "Copy name", icon: "copy", run: () => void copyText(c.name, "the connection name") },
                  "-",
                  { label: "Close connection…", icon: "plug", danger: true, run: () => void close(c, x.clientX, x.clientY) },
                ]); }}>
                  <td className="ellipsis">{c.client || <span className="faint">—</span>}{c.client === "Melaio" && <span className="chip sm brand">this app</span>}{c.tls && <span className="chip sm">TLS</span>}{c.state && c.state !== "running" && <span className="chip sm warn">{c.state}</span>}</td>
                  <td className="mono">{c.user}</td>
                  <td className="mono">{c.vhost}</td>
                  <td className="mono">{c.peer}</td>
                  <td className="n">{c.channels}</td>
                  <td className="n">{c.recvRate ? fmtBytes(Math.round(c.recvRate)) + "/s" : "—"}</td>
                  <td className="n">{c.sendRate ? fmtBytes(Math.round(c.sendRate)) + "/s" : "—"}</td>
                  <td className="mono bk-time">{fmtTime(c.connectedAt)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {list && !shown.length && <div className="dbx-empty">{list.length ? "No connection matches." : "No clients are connected."}</div>}
      </div>
    </div>
  );
}
