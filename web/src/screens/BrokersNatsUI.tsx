// NATS in the Brokers tool: JetStream's streams (their messages, consumers
// and limits), key-value buckets, publish / request, a live tail of
// subjects, and the server with the account's JetStream use.
import { useEffect, useMemo, useRef, useState } from "react";
import { create } from "zustand";
import { Icon } from "../components/Icon";
import { PanelEdge } from "../components/PanelEdge";
import { Select } from "../components/Select";
import { Seg } from "../components/Seg";
import { askText, openMenu } from "../lib/menu";
import { api, errMsg, isCancelled } from "../lib/ipc";
import type { BrokerHeader, BrokerMessage, BrokerNode, NATSAccount, NATSAck, NATSBucket, NATSConsumer, NATSDeliver, NATSEntryRes, NATSKeys, NATSReadReq, NATSReply, NATSRetention, NATSStorage, NATSStream, VaultEntry } from "../lib/types";
import { useApp } from "../store/shell";
import { copyText } from "../store/conns";
import { useBrokers, type BrokerPage } from "../store/brokers";
import { Dialog, ErrLine } from "./ssh/parts";

const fail = (e: unknown) => useApp.getState().fail(e);
const done = (msg: string) => useApp.getState().notify(msg);
const fmtN = (n: number) => (n < 0 ? "no limit" : n.toLocaleString());
const fmtBytes = (b: number) => (b < 0 ? "no limit" : b < 1024 ? `${b} B` : b < 1 << 20 ? `${(b / 1024).toFixed(1)} KB` : b < 1 << 30 ? `${(b / (1 << 20)).toFixed(1)} MB` : `${(b / (1 << 30)).toFixed(2)} GB`);
function fmtTime(ms?: number) {
  if (!ms) return "—";
  const d = new Date(ms), p = (n: number, w = 2) => String(n).padStart(w, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}.${p(d.getMilliseconds(), 3)}`;
}
function fmtAge(ms: number) {
  if (ms <= 0) return "forever";
  const s = ms / 1000;
  return s < 120 ? `${Math.round(s)} s` : s < 7200 ? `${Math.round(s / 60)} min` : s < 172800 ? `${Math.round(s / 3600)} h` : `${Math.round(s / 86400)} days`;
}
const oneLine = (s: string, n = 200) => { const t = s.replace(/\s+/g, " ").trim(); return t.length > n ? t.slice(0, n) + "…" : t; };
function pretty(m: { value: string; valueBin?: boolean }) {
  const t = m.value.trim();
  if (m.valueBin || !/^[[{]/.test(t)) return undefined;
  try { return JSON.stringify(JSON.parse(t), null, 2); } catch { return undefined; }
}
/** A datetime-local input's value as unix ms (NaN when empty). */
const msOf = (s: string) => (s ? new Date(s).getTime() : Number.NaN);
/** A unix ms time as a datetime-local input's value. */
const localOf = (ms?: number) => { if (!ms) return ""; const d = new Date(ms - new Date(ms).getTimezoneOffset() * 60000); return d.toISOString().slice(0, 19); };

const PAGES: { v: BrokerPage; label: string; icon: string; title: string }[] = [
  { v: "streams", label: "Streams", icon: "rows", title: "JetStream streams: their messages, consumers and limits" },
  { v: "kv", label: "Key-value", icon: "key", title: "Key-value buckets, their keys and each key's history" },
  { v: "publish", label: "Publish", icon: "send", title: "Publish a message, to JetStream too, or send a request and see the answer" },
  { v: "live", label: "Live", icon: "activity", title: "What's published on subjects, as it arrives" },
  { v: "server", label: "Server", icon: "server", title: "The servers and the account's JetStream" },
];

export function NatsWorkspace({ conn }: { conn: VaultEntry }) {
  const stored = useBrokers((b) => b.pages[conn.id]);
  const page = PAGES.some((p) => p.v === stored) ? stored! : "streams";
  const st = useBrokers((b) => b.conns[conn.id]);
  const info = st?.status === "open" ? st.info : undefined;
  return (
    <div className="rds">
      <div className="rds-nav">
        {PAGES.map((p) => (
          <button key={p.v} type="button" className={"rds-navb" + (page === p.v ? " on" : "")} title={p.title} onClick={() => useBrokers.getState().setPage(conn.id, p.v)}>
            <Icon name={p.icon} size={13} />{p.label}
          </button>
        ))}
        <span className="spacer" />
        {info && <span className="faint rds-ver">NATS {info.version}{info.cluster ? " · " + info.cluster : ""} · {info.jetstream ? "JetStream" : "no JetStream"}</span>}
      </div>
      {page === "streams" && (info?.jetstream === false ? <NoJetStream /> : <Streams conn={conn.id} />)}
      {page === "kv" && (info?.jetstream === false ? <NoJetStream /> : <KV conn={conn.id} />)}
      {page === "publish" && <NatsPublish conn={conn.id} />}
      {page === "live" && <NatsLive conn={conn.id} />}
      {page === "server" && info && <Server conn={conn.id} nodes={info.nodes} />}
    </div>
  );
}

const NoJetStream = () => <div className="dbx-empty">JetStream isn't on for this account — streams, consumers and key-value need it (nats-server -js, or jetstream in its config).</div>;

// ---------------------------------------------------------------- streams

/** A change to a stream, asked for first; true when it was made. */
async function streamAction(conn: string, name: string, act: "purge" | "purge-subject" | "delete", x: number, y: number): Promise<boolean> {
  try {
    if (act === "purge-subject") {
      const subj = (await askText(x, y, `Purge the messages of ${name} on a subject (wildcards too)`, "orders.cancelled"))?.trim();
      if (!subj) return false;
      await api.natsPurgeStream(conn, name, subj);
      done(`Purged ${subj} from ${name}`);
      return true;
    }
    const what = act === "purge" ? "purge it — every message in it goes" : "delete it — its messages and consumers go";
    if ((await askText(x, y, `Type ${name} to ${what}`, name))?.trim() !== name) return false;
    if (act === "purge") { await api.natsPurgeStream(conn, name, ""); done(`Purged ${name}`); }
    else { await api.natsDeleteStream(conn, name); done(`Deleted ${name}`); }
    return true;
  } catch (e) { fail(e); return false; }
}

function Streams({ conn }: { conn: string }) {
  const [list, setList] = useState<NATSStream[]>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [sel, setSel] = useState<string>();
  const [editing, setEditing] = useState<NATSStream | "new">();
  const [reading, setReading] = useState<string>();
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    api.natsStreams(conn, c.signal).then((l) => { setList(l); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, tick]);
  const needle = q.trim().toLowerCase();
  const shown = useMemo(() => (list ?? []).filter((s) => !needle || s.name.toLowerCase().includes(needle) || s.subjects.some((x) => x.toLowerCase().includes(needle))), [list, needle]);
  const act = (name: string, a: "purge" | "purge-subject" | "delete", x: number, y: number) => void streamAction(conn, name, a, x, y).then((ok) => {
    if (!ok) return;
    if (a === "delete" && sel === name) setSel(undefined);
    reload();
  });
  const menu = (s: NATSStream, x: number, y: number) => openMenu(x, y, [
    { label: "Messages", icon: "message", run: () => setReading(s.name) },
    { label: "Edit…", icon: "edit", run: () => setEditing(s) },
    { label: "Copy name", icon: "copy", run: () => void copyText(s.name, "the stream name") },
    "-",
    { label: "Purge a subject…", icon: "eraser", run: () => act(s.name, "purge-subject", x, y) },
    { label: "Purge all…", icon: "eraser", run: () => act(s.name, "purge", x, y) },
    { label: "Delete stream…", icon: "trash", danger: true, run: () => act(s.name, "delete", x, y) },
  ]);
  if (reading) return <StreamMessages conn={conn} stream={reading} onBack={() => { setReading(undefined); reload(); }} />;
  const cur = list?.find((s) => s.name === sel);
  return (
    <div className="rds-page">
      <div className="bk-bar">
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter streams or subjects…" />
        <span className="faint bk-count">{list ? `${shown.length} of ${list.length}` : ""}</span>
        <span className="spacer" />
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
        <button className="btn sm primary" onClick={() => setEditing("new")}><Icon name="plus" size={12} />New stream</button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {!list && !err && <div className="dbx-empty"><span className="spinner" /></div>}
          {list && shown.length > 0 && (
            <table className="bk-tbl">
              <thead><tr><th>Stream</th><th>Subjects</th><th className="n">Messages</th><th className="n">Size</th><th className="n">Consumers</th><th>Storage</th></tr></thead>
              <tbody>
                {shown.map((s) => (
                  <tr key={s.name} className={sel === s.name ? "sel" : ""} onClick={() => setSel(s.name)} onDoubleClick={() => setReading(s.name)} onContextMenu={(x) => { x.preventDefault(); menu(s, x.clientX, x.clientY); }}>
                    <td className="mono ellipsis">{s.name}</td>
                    <td className="mono ellipsis" title={s.subjects.join(", ")}>{s.mirror ? <span className="faint">mirror of {s.mirror}</span> : s.subjects.join(", ")}</td>
                    <td className="n">{s.messages.toLocaleString()}</td>
                    <td className="n">{fmtBytes(s.bytes)}</td>
                    <td className="n">{s.consumers}</td>
                    <td>{s.storage}{s.replicas > 1 ? ` · R${s.replicas}` : ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {list && !shown.length && <div className="dbx-empty">{list.length ? "No stream matches." : "No streams yet — make one with New stream: it stores what's published on its subjects."}</div>}
        </div>
        {cur && <StreamPanel key={cur.name} conn={conn} s={cur} onClose={() => setSel(undefined)} onRead={() => setReading(cur.name)} onEdit={() => setEditing(cur)}
          onAct={(a, x, y) => act(cur.name, a, x, y)} />}
      </div>
      {editing && <StreamDialog conn={conn} draft={editing === "new" ? undefined : editing} onClose={() => setEditing(undefined)} onDone={(name) => { setEditing(undefined); setSel(name); reload(); }} />}
    </div>
  );
}

function StreamPanel({ conn, s, onClose, onRead, onEdit, onAct }: { conn: string; s: NATSStream; onClose(): void; onRead(): void; onEdit(): void; onAct(a: "purge" | "purge-subject" | "delete", x: number, y: number): void }) {
  const [tab, setTab] = useState<"overview" | "consumers">("overview");
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="rows" size={13} />
        <b className="mono ellipsis grow" title={s.name}>{s.name}</b>
        <button className="btn ghost xs icon" title="Copy name" onClick={() => void copyText(s.name, "the stream name")}><Icon name="copy" size={12} /></button>
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      <div className="bk-acts">
        <button className="btn sm" onClick={onRead}><Icon name="message" size={12} />Messages</button>
        <button className="btn sm" onClick={onEdit}><Icon name="edit" size={12} />Edit</button>
        <button className="btn sm" onClick={(x) => openMenu(x.clientX, x.clientY, [
          { label: "Purge a subject…", icon: "eraser", run: () => onAct("purge-subject", x.clientX, x.clientY) },
          { label: "Purge all…", icon: "eraser", run: () => onAct("purge", x.clientX, x.clientY) },
        ])}><Icon name="eraser" size={12} />Purge</button>
        <button className="btn sm danger" onClick={(x) => onAct("delete", x.clientX, x.clientY)}><Icon name="trash" size={12} />Delete</button>
      </div>
      <div className="dbx-ctabs">
        <button type="button" className={"dbx-ctab" + (tab === "overview" ? " on" : "")} onClick={() => setTab("overview")}>Overview</button>
        <button type="button" className={"dbx-ctab" + (tab === "consumers" ? " on" : "")} onClick={() => setTab("consumers")}>Consumers ({s.consumers})</button>
      </div>
      {tab === "overview" && (
        <div className="bk-pbody">
          <dl className="kv bk-kv">
            {s.description && <><dt>Description</dt><dd>{s.description}</dd></>}
            <dt>Subjects</dt><dd className="mono">{s.subjects.join(", ") || "—"}</dd>
            <dt>Messages</dt><dd>{s.messages.toLocaleString()} · {fmtBytes(s.bytes)}</dd>
            <dt>Sequences</dt><dd className="mono">{s.messages ? `${s.firstSeq} – ${s.lastSeq}` : `next ${s.lastSeq + 1}`}</dd>
            <dt>First</dt><dd className="mono">{fmtTime(s.firstTime)}</dd>
            <dt>Last</dt><dd className="mono">{fmtTime(s.lastTime)}</dd>
            <dt>Retention</dt><dd>{RETENTION.find(([v]) => v === s.retention)?.[1] ?? s.retention}</dd>
            <dt>Storage</dt><dd>{s.storage} · {s.replicas} replica{s.replicas === 1 ? "" : "s"}</dd>
            <dt>When full</dt><dd>{s.discard === "new" ? "Refuse new messages" : "Drop the oldest"}</dd>
            <dt>Keep for</dt><dd>{fmtAge(s.maxAge)}</dd>
            <dt>Max messages</dt><dd>{fmtN(s.maxMsgs)}</dd>
            <dt>Max size</dt><dd>{fmtBytes(s.maxBytes)}</dd>
            <dt>Per subject</dt><dd>{fmtN(s.maxMsgsPerSubject)}</dd>
            {s.mirror && <><dt>Mirror of</dt><dd className="mono">{s.mirror}</dd></>}
            {!!s.sources?.length && <><dt>Sources</dt><dd className="mono">{s.sources.join(", ")}</dd></>}
            <dt>Created</dt><dd className="mono">{fmtTime(s.created)}</dd>
          </dl>
        </div>
      )}
      {tab === "consumers" && <Consumers conn={conn} stream={s.name} />}
    </div>
  );
}

const RETENTION: [NATSRetention, string][] = [["limits", "Limits — keep until a limit is reached"], ["interest", "Interest — until every consumer acked"], ["workqueue", "Work queue — until one consumer acked"]];
const AGES: [number, string][] = [[0, "Forever"], [3600000, "1 hour"], [86400000, "1 day"], [604800000, "7 days"], [2592000000, "30 days"], [31536000000, "1 year"]];
const MB = 1 << 20;

function StreamDialog({ conn, draft, onClose, onDone }: { conn: string; draft?: NATSStream; onClose(): void; onDone(name: string): void }) {
  const edit = !!draft;
  const lim = (n?: number) => (n !== undefined && n > 0 ? String(n) : "");
  const [name, setName] = useState(draft?.name ?? "");
  const [description, setDescription] = useState(draft?.description ?? "");
  const [subjects, setSubjects] = useState((draft?.subjects ?? []).join(", "));
  const [retention, setRetention] = useState<NATSRetention>(draft?.retention ?? "limits");
  const [storage, setStorage] = useState<NATSStorage>(draft?.storage ?? "file");
  const [discard, setDiscard] = useState<"old" | "new">(draft?.discard ?? "old");
  const [replicas, setReplicas] = useState(String(draft?.replicas ?? 1));
  const [maxAge, setMaxAge] = useState(draft?.maxAge ?? 0);
  const [maxMsgs, setMaxMsgs] = useState(lim(draft?.maxMsgs));
  const [maxMB, setMaxMB] = useState(draft && draft.maxBytes > 0 ? String(Math.round((draft.maxBytes / MB) * 100) / 100) : "");
  const [perSubject, setPerSubject] = useState(lim(draft?.maxMsgsPerSubject));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const num = (s: string) => s.replace(/[^\d]/g, "");
  const save = async () => {
    const n = name.trim();
    if (!n) return;
    setBusy(true); setErr(undefined);
    try {
      await api.natsSaveStream(conn, {
        name: n, description: description.trim() || undefined, subjects: subjects.split(/[,\s]+/).map((s) => s.trim()).filter(Boolean),
        retention, storage, discard, replicas: Number(replicas) || 1, maxAge,
        maxMsgs: Number(maxMsgs) || -1, maxBytes: Number(maxMB) > 0 ? Math.round(Number(maxMB) * MB) : -1, maxMsgsPerSubject: Number(perSubject) || -1,
      }, !edit);
      done(`${edit ? "Saved" : "Created"} ${n}`);
      onDone(n);
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain wide title={edit ? `Edit ${draft!.name}` : "New stream"} onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !name.trim()}>{busy ? "Saving…" : edit ? "Save" : "Create"}</button></>}>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Name</span><input className="input mono" autoFocus={!edit} disabled={edit} value={name} placeholder="ORDERS" spellCheck={false} onChange={(x) => setName(x.target.value)} /></label>
        <label className="f grow"><span className="vault-lbl">Description (optional)</span><input className="input" value={description} onChange={(x) => setDescription(x.target.value)} /></label>
      </div>
      <label className="f"><span className="vault-lbl">Subjects</span><input className="input mono" autoFocus={edit} value={subjects} placeholder={`orders.> — empty: just ${name.trim() || "its name"}`} spellCheck={false} onChange={(x) => setSubjects(x.target.value)} /></label>
      <div className="hint">Comma-separated; wildcards: orders.* (one token), orders.&gt; (everything below).</div>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Retention</span>
          <Select value={retention} disabled={edit} onChange={(v) => setRetention(v as NATSRetention)} options={RETENTION.map(([v, l]) => ({ value: v, label: l }))} />
        </label>
        <label className="f"><span className="vault-lbl">Storage</span>
          <Select value={storage} disabled={edit} onChange={(v) => setStorage(v as NATSStorage)} options={[{ value: "file", label: "File" }, { value: "memory", label: "Memory" }]} />
        </label>
        <label className="f dbx-port"><span className="vault-lbl">Replicas</span><input className="input mono" inputMode="numeric" value={replicas} onChange={(x) => setReplicas(num(x.target.value))} /></label>
      </div>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Keep messages for</span>
          <Select value={String(maxAge)} onChange={(v) => setMaxAge(Number(v))} options={[
            ...AGES.map(([v, l]) => ({ value: String(v), label: l })),
            ...(AGES.some(([v]) => v === maxAge) ? [] : [{ value: String(maxAge), label: fmtAge(maxAge) }]),
          ]} />
        </label>
        <label className="f grow"><span className="vault-lbl">When a limit is reached</span>
          <Select value={discard} onChange={(v) => setDiscard(v as "old" | "new")} options={[{ value: "old", label: "Drop the oldest messages" }, { value: "new", label: "Refuse new messages" }]} />
        </label>
      </div>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Max messages</span><input className="input mono" inputMode="numeric" value={maxMsgs} placeholder="no limit" onChange={(x) => setMaxMsgs(num(x.target.value))} /></label>
        <label className="f grow"><span className="vault-lbl">Max size (MB)</span><input className="input mono" inputMode="decimal" value={maxMB} placeholder="no limit" onChange={(x) => setMaxMB(x.target.value.replace(/[^\d.]/g, ""))} /></label>
        <label className="f grow"><span className="vault-lbl">Max per subject</span><input className="input mono" inputMode="numeric" value={perSubject} placeholder="no limit" onChange={(x) => setPerSubject(num(x.target.value))} /></label>
      </div>
      {edit && <div className="hint">The name, retention and storage can't change once a stream is made.</div>}
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- a stream's messages

function StreamMessages({ conn, stream, onBack }: { conn: string; stream: string; onBack(): void }) {
  const [subject, setSubject] = useState("");
  const [from, setFrom] = useState<NATSReadReq["from"]>("newest");
  const [seq, setSeq] = useState("");
  const [time, setTime] = useState("");
  const [limit, setLimit] = useState(100);
  const [q, setQ] = useState("");
  const [res, setRes] = useState<{ msgs: BrokerMessage[]; partial?: boolean; ms: number }>();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [sel, setSel] = useState<BrokerMessage>();
  const ctl = useRef<AbortController | undefined>(undefined);
  const ready = !(from === "time" && Number.isNaN(msOf(time))) && !(from === "seq" && !seq);
  const read = async () => {
    ctl.current?.abort();
    const c = new AbortController();
    ctl.current = c;
    setBusy(true); setErr(undefined); setSel(undefined);
    const t0 = performance.now();
    try {
      const r = await api.natsRead(conn, { stream, subject: subject.trim() || undefined, from, seq: from === "seq" ? Number(seq) || 1 : undefined, time: from === "time" ? msOf(time) : undefined, limit }, c.signal);
      setRes({ msgs: from === "newest" ? [...r.messages].reverse() : r.messages, partial: r.partial, ms: Math.round(performance.now() - t0) });
    } catch (x) { if (!isCancelled(x)) setErr(errMsg(x)); } finally { if (ctl.current === c) setBusy(false); }
  };
  useEffect(() => { void read(); return () => ctl.current?.abort(); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const del = async (m: BrokerMessage, x: number, y: number) => {
    if ((await askText(x, y, `Type ${m.offset} to delete message ${m.offset} from ${stream}`, String(m.offset)))?.trim() !== String(m.offset)) return;
    try {
      await api.natsDeleteMsg(conn, stream, m.offset);
      done(`Deleted message ${m.offset}`);
      setRes((r) => (r ? { ...r, msgs: r.msgs.filter((y) => y !== m) } : r));
      setSel(undefined);
    } catch (e) { fail(e); }
  };
  const needle = q.trim().toLowerCase();
  const shown = useMemo(() => (res?.msgs ?? []).filter((m) => !needle || m.topic.toLowerCase().includes(needle) || m.value.toLowerCase().includes(needle)), [res, needle]);
  return (
    <div className="rds-page">
      <form className="bk-bar" onSubmit={(x) => { x.preventDefault(); if (ready) void read(); }}>
        <button type="button" className="btn sm ghost" title="Back to the streams" onClick={onBack}><Icon name="chevL" size={12} />Streams</button>
        <b className="mono">{stream}</b>
        <input className="input mono bk-topic" value={subject} placeholder="every subject — or orders.eu.>" spellCheck={false} onChange={(x) => setSubject(x.target.value)} />
        <Select className="bk-sel" value={from} onChange={(v) => setFrom(v as NATSReadReq["from"])} options={[
          { value: "newest", label: "The newest" },
          { value: "start", label: "From the start" },
          { value: "seq", label: "From a sequence" },
          { value: "time", label: "From a time" },
        ]} />
        {from === "seq" && <input className="input mono bk-num" inputMode="numeric" value={seq} placeholder="sequence" onChange={(x) => setSeq(x.target.value.replace(/\D/g, ""))} />}
        {from === "time" && <input className="input bk-when" type="datetime-local" step={1} value={time} onChange={(x) => setTime(x.target.value)} />}
        <Select className="bk-sel" value={String(limit)} onChange={(v) => setLimit(Number(v))} options={[50, 100, 500, 1000].map((n) => ({ value: String(n), label: `${n} messages` }))} />
        {busy
          ? <button type="button" className="btn sm" onClick={() => ctl.current?.abort()}><Icon name="stop" size={12} />Stop</button>
          : <button type="submit" className="btn sm primary" disabled={!ready}><Icon name="play" size={12} />Read</button>}
      </form>
      {res && (
        <div className="bk-bar">
          <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Find in subjects and values…" />
          <span className="faint bk-count">{shown.length} of {res.msgs.length} · {res.ms} ms{res.partial ? " · stopped early — narrow the subject or read from a sequence" : ""}</span>
        </div>
      )}
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {busy && !res && <div className="dbx-empty"><span className="spinner" /></div>}
          {res && (shown.length ? (
            <table className="bk-tbl bk-msgs">
              <thead><tr><th className="n">Seq</th><th>Time</th><th>Subject</th><th>Value</th></tr></thead>
              <tbody>
                {shown.map((m) => (
                  <tr key={m.offset} className={sel === m ? "sel" : ""} onClick={() => setSel(m)}>
                    <td className="n">{m.offset}</td>
                    <td className="mono bk-time">{fmtTime(m.at)}</td>
                    <td className="mono ellipsis bk-key">{m.topic}</td>
                    <td className={"mono ellipsis bk-val" + (m.valueBin ? " bk-warn" : "")}>{oneLine(m.value)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <div className="dbx-empty">{res.msgs.length ? "No message matches." : "No messages there."}</div>)}
        </div>
        {sel && <NatsMessageDetail m={sel} onClose={() => setSel(undefined)} actions={<>
          <button className="btn sm" disabled={sel.valueBin || sel.cut} onClick={() => publishAgain(conn, sel)}><Icon name="send" size={12} />Publish again…</button>
          <button className="btn sm danger" onClick={(x) => void del(sel, x.clientX, x.clientY)}><Icon name="trash" size={12} />Delete message</button>
        </>} />}
      </div>
    </div>
  );
}

export function NatsMessageDetail({ m, onClose, actions }: { m: BrokerMessage; onClose(): void; actions?: React.ReactNode }) {
  const json = pretty(m);
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="message" size={13} />
        <b className="mono ellipsis grow" title={m.topic}>{m.topic}{m.offset ? ` · ${m.offset}` : ""}</b>
        <button className="btn ghost xs icon" title="Copy the value" onClick={() => void copyText(m.value, "the value")}><Icon name="copy" size={12} /></button>
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      <dl className="kv bk-kv">
        <dt>Time</dt><dd className="mono">{fmtTime(m.at)}</dd>
        {m.stream && <><dt>Stream</dt><dd className="mono">{m.stream}{m.offset ? ` · sequence ${m.offset}` : ""}</dd></>}
        {m.reply && <><dt>Reply to</dt><dd className="mono">{m.reply}</dd></>}
        <dt>Size</dt><dd>{m.size.toLocaleString()} bytes{m.cut ? " — the first 256 KB are shown" : ""}</dd>
      </dl>
      {actions && <div className="bk-acts">{actions}</div>}
      <div className="bk-pbody">
        {!!m.headers?.length && (
          <>
            <div className="bk-sub">Headers</div>
            <table className="bk-tbl"><tbody>{m.headers.map((h, i) => <tr key={i}><td className="mono">{h.key}</td><td className={"mono" + (h.bin ? " bk-warn" : "")}>{h.value}</td></tr>)}</tbody></table>
          </>
        )}
        <div className="bk-sub">Value{json ? " · JSON" : m.valueBin ? " · binary — bytes that aren't text shown as \\xNN" : ""}</div>
        <pre className="bk-pre">{json ?? (m.value || "(empty)")}</pre>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- consumers

const DELIVER: [NATSDeliver, string][] = [["all", "Everything in the stream"], ["new", "Only what arrives from now on"], ["last", "The last message, then new ones"], ["last_per_subject", "The last message per subject"], ["seq", "From a sequence"], ["time", "From a time"]];
const ACKS: [NATSAck, string][] = [["explicit", "Explicit — each message"], ["all", "All — a message and the ones before it"], ["none", "None — delivered is done"]];

function Consumers({ conn, stream }: { conn: string; stream: string }) {
  const [list, setList] = useState<NATSConsumer[]>();
  const [err, setErr] = useState<string>();
  const [editing, setEditing] = useState<NATSConsumer | "new">();
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    api.natsConsumers(conn, stream, c.signal).then((l) => { setList(l); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, stream, tick]);
  const del = async (name: string, x: number, y: number) => {
    if ((await askText(x, y, `Type ${name} to delete the consumer — where it was goes`, name))?.trim() !== name) return;
    try { await api.natsDeleteConsumer(conn, stream, name); done(`Deleted ${name}`); reload(); } catch (e) { fail(e); }
  };
  const menu = (c: NATSConsumer, x: number, y: number) => openMenu(x, y, [
    { label: "Edit…", icon: "edit", disabled: c.push, title: c.push ? "A push consumer — edit it where it's made" : undefined, run: () => setEditing(c) },
    { label: "Copy name", icon: "copy", run: () => void copyText(c.name, "the consumer name") },
    "-",
    { label: "Delete consumer…", icon: "trash", danger: true, run: () => void del(c.name, x, y) },
  ]);
  return (
    <div className="bk-pbody">
      <div className="bk-acts">
        <button className="btn sm" onClick={() => setEditing("new")}><Icon name="plus" size={12} />New consumer</button>
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!list && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {list && (list.length ? (
        <table className="bk-tbl">
          <thead><tr><th>Consumer</th><th className="n">Pending</th><th className="n">Unacked</th><th className="n">Redelivered</th><th>Last active</th></tr></thead>
          <tbody>
            {list.map((c) => (
              <tr key={c.name} title={`${c.filter ? "Filter " + c.filter + " · " : ""}delivers ${c.deliver} · ack ${c.ack} · delivered up to ${c.delivered} · acked up to ${c.ackFloor}${c.waiting ? ` · ${c.waiting} pulls waiting` : ""}`}
                onContextMenu={(x) => { x.preventDefault(); menu(c, x.clientX, x.clientY); }} onClick={(x) => menu(c, x.clientX, x.clientY)}>
                <td className="mono ellipsis">{c.name}{!c.durable && <span className="chip sm">ephemeral</span>}{c.push && <span className="chip sm">push</span>}{c.paused && <span className="chip sm warn">paused</span>}</td>
                <td className={"n" + (c.pending > 0 ? " bk-warn" : "")}>{c.pending.toLocaleString()}</td>
                <td className="n">{c.ackPending.toLocaleString()}</td>
                <td className="n">{c.redelivered.toLocaleString()}</td>
                <td className="mono bk-time">{fmtTime(c.lastActive)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : <div className="dbx-empty">No consumers on this stream.</div>)}
      {editing && <ConsumerDialog conn={conn} stream={stream} draft={editing === "new" ? undefined : editing} onClose={() => setEditing(undefined)} onDone={() => { setEditing(undefined); reload(); }} />}
    </div>
  );
}

function ConsumerDialog({ conn, stream, draft, onClose, onDone }: { conn: string; stream: string; draft?: NATSConsumer; onClose(): void; onDone(): void }) {
  const edit = !!draft;
  const [name, setName] = useState(draft?.name ?? "");
  const [description, setDescription] = useState(draft?.description ?? "");
  const [filter, setFilter] = useState(draft?.filter ?? "");
  const [deliver, setDeliver] = useState<NATSDeliver>(draft?.deliver ?? "all");
  const [startSeq, setStartSeq] = useState(draft?.startSeq ? String(draft.startSeq) : "");
  const [startTime, setStartTime] = useState(localOf(draft?.startTime));
  const [ack, setAck] = useState<NATSAck>(draft?.ack ?? "explicit");
  const [ackWait, setAckWait] = useState(draft?.ackWait ? String(Math.round(draft.ackWait / 1000)) : "");
  const [maxDeliver, setMaxDeliver] = useState(draft?.maxDeliver && draft.maxDeliver > 0 ? String(draft.maxDeliver) : "");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const ready = !!name.trim() && !(deliver === "seq" && !startSeq) && !(deliver === "time" && Number.isNaN(msOf(startTime)));
  const save = async () => {
    if (!ready) return;
    setBusy(true); setErr(undefined);
    try {
      await api.natsSaveConsumer(conn, stream, {
        name: name.trim(), description: description.trim() || undefined, filter: filter.trim() || undefined, deliver, ack,
        startSeq: deliver === "seq" ? Number(startSeq) : undefined, startTime: deliver === "time" ? msOf(startTime) : undefined,
        ackWait: Number(ackWait) > 0 ? Number(ackWait) * 1000 : undefined, maxDeliver: Number(maxDeliver) > 0 ? Number(maxDeliver) : undefined,
      });
      done(`${edit ? "Saved" : "Created"} ${name.trim()}`);
      onDone();
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain title={edit ? `Edit ${draft!.name}` : `New consumer on ${stream}`} onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !ready}>{busy ? "Saving…" : edit ? "Save" : "Create"}</button></>}>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Name (durable)</span><input className="input mono" autoFocus={!edit} disabled={edit} value={name} placeholder="order-worker" spellCheck={false} onChange={(x) => setName(x.target.value)} /></label>
        <label className="f grow"><span className="vault-lbl">Description (optional)</span><input className="input" value={description} onChange={(x) => setDescription(x.target.value)} /></label>
      </div>
      <label className="f"><span className="vault-lbl">Filter (optional)</span><input className="input mono" value={filter} placeholder="every subject of the stream — or orders.eu.>, orders.us.>" spellCheck={false} onChange={(x) => setFilter(x.target.value)} /></label>
      <label className="f"><span className="vault-lbl">Start with</span>
        <Select value={deliver} disabled={edit} onChange={(v) => setDeliver(v as NATSDeliver)} options={DELIVER.map(([v, l]) => ({ value: v, label: l }))} />
      </label>
      {deliver === "seq" && <label className="f"><span className="vault-lbl">Sequence</span><input className="input mono" inputMode="numeric" value={startSeq} disabled={edit} onChange={(x) => setStartSeq(x.target.value.replace(/\D/g, ""))} /></label>}
      {deliver === "time" && <label className="f"><span className="vault-lbl">Time</span><input className="input" type="datetime-local" step={1} value={startTime} disabled={edit} onChange={(x) => setStartTime(x.target.value)} /></label>}
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Acknowledge</span>
          <Select value={ack} disabled={edit} onChange={(v) => setAck(v as NATSAck)} options={ACKS.map(([v, l]) => ({ value: v, label: l }))} />
        </label>
        <label className="f"><span className="vault-lbl">Ack wait (s)</span><input className="input mono" inputMode="numeric" value={ackWait} placeholder="30" onChange={(x) => setAckWait(x.target.value.replace(/\D/g, ""))} /></label>
        <label className="f"><span className="vault-lbl">Max deliveries</span><input className="input mono" inputMode="numeric" value={maxDeliver} placeholder="no limit" onChange={(x) => setMaxDeliver(x.target.value.replace(/\D/g, ""))} /></label>
      </div>
      {edit && <div className="hint">Where a consumer starts and how it acknowledges can't change once it's made.</div>}
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- key-value

function KV({ conn }: { conn: string }) {
  const [list, setList] = useState<NATSBucket[]>();
  const [err, setErr] = useState<string>();
  const [open, setOpen] = useState<string>();
  const [creating, setCreating] = useState(false);
  const [q, setQ] = useState("");
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    api.natsBuckets(conn, c.signal).then((l) => { setList(l); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, tick]);
  const del = async (name: string, x: number, y: number) => {
    if ((await askText(x, y, `Type ${name} to delete the bucket — every key in it goes`, name))?.trim() !== name) return;
    try { await api.natsDeleteBucket(conn, name); done(`Deleted ${name}`); reload(); } catch (e) { fail(e); }
  };
  const needle = q.trim().toLowerCase();
  const shown = (list ?? []).filter((b) => !needle || b.name.toLowerCase().includes(needle));
  if (open) return <Bucket conn={conn} bucket={open} onBack={() => { setOpen(undefined); reload(); }} />;
  return (
    <div className="rds-page">
      <div className="bk-bar">
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter buckets…" />
        <span className="faint bk-count">{list ? `${shown.length} of ${list.length}` : ""}</span>
        <span className="spacer" />
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
        <button className="btn sm primary" onClick={() => setCreating(true)}><Icon name="plus" size={12} />New bucket</button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-list">
        {!list && !err && <div className="dbx-empty"><span className="spinner" /></div>}
        {list && shown.length > 0 && (
          <table className="bk-tbl">
            <thead><tr><th>Bucket</th><th className="n">Values</th><th className="n">Size</th><th className="n">History</th><th>Values expire</th><th>Storage</th></tr></thead>
            <tbody>
              {shown.map((b) => (
                <tr key={b.name} onClick={() => setOpen(b.name)} onContextMenu={(x) => { x.preventDefault(); openMenu(x.clientX, x.clientY, [
                  { label: "Open", icon: "key", run: () => setOpen(b.name) },
                  { label: "Copy name", icon: "copy", run: () => void copyText(b.name, "the bucket name") },
                  "-",
                  { label: "Delete bucket…", icon: "trash", danger: true, run: () => void del(b.name, x.clientX, x.clientY) },
                ]); }}>
                  <td className="mono ellipsis">{b.name}{b.compressed && <span className="chip sm">compressed</span>}</td>
                  <td className="n">{b.values.toLocaleString()}</td>
                  <td className="n">{fmtBytes(b.bytes)}</td>
                  <td className="n">{b.history}</td>
                  <td>{b.ttl > 0 ? `after ${fmtAge(b.ttl)}` : "never"}</td>
                  <td>{b.storage}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {list && !shown.length && <div className="dbx-empty">{list.length ? "No bucket matches." : "No key-value buckets yet — make one with New bucket."}</div>}
      </div>
      {creating && <BucketDialog conn={conn} onClose={() => setCreating(false)} onDone={(name) => { setCreating(false); setOpen(name); }} />}
    </div>
  );
}

function BucketDialog({ conn, onClose, onDone }: { conn: string; onClose(): void; onDone(name: string): void }) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [history, setHistory] = useState("1");
  const [ttl, setTtl] = useState(0);
  const [maxMB, setMaxMB] = useState("");
  const [storage, setStorage] = useState<NATSStorage>("file");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const save = async () => {
    const n = name.trim();
    if (!n) return;
    setBusy(true); setErr(undefined);
    try {
      await api.natsSaveBucket(conn, { name: n, description: description.trim() || undefined, history: Math.min(Math.max(Number(history) || 1, 1), 64), ttl, maxBytes: Number(maxMB) > 0 ? Math.round(Number(maxMB) * MB) : -1, storage });
      done(`Created ${n}`);
      onDone(n);
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain title="New key-value bucket" onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !name.trim()}>{busy ? "Creating…" : "Create"}</button></>}>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Name</span><input className="input mono" autoFocus value={name} placeholder="config" spellCheck={false} onChange={(x) => setName(x.target.value)} /></label>
        <label className="f grow"><span className="vault-lbl">Description (optional)</span><input className="input" value={description} onChange={(x) => setDescription(x.target.value)} /></label>
      </div>
      <div className="dbx-row">
        <label className="f"><span className="vault-lbl">History</span><input className="input mono" inputMode="numeric" value={history} onChange={(x) => setHistory(x.target.value.replace(/\D/g, ""))} /></label>
        <label className="f grow"><span className="vault-lbl">Values expire</span>
          <Select value={String(ttl)} onChange={(v) => setTtl(Number(v))} options={AGES.map(([v, l]) => ({ value: String(v), label: v ? `After ${l}` : "Never" }))} />
        </label>
      </div>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Max size (MB)</span><input className="input mono" inputMode="decimal" value={maxMB} placeholder="no limit" onChange={(x) => setMaxMB(x.target.value.replace(/[^\d.]/g, ""))} /></label>
        <label className="f grow"><span className="vault-lbl">Storage</span>
          <Select value={storage} onChange={(v) => setStorage(v as NATSStorage)} options={[{ value: "file", label: "File" }, { value: "memory", label: "Memory" }]} />
        </label>
      </div>
      <div className="hint">History: how many values each key keeps (1–64), the newest included.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

function Bucket({ conn, bucket, onBack }: { conn: string; bucket: string; onBack(): void }) {
  const [keys, setKeys] = useState<NATSKeys>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [sel, setSel] = useState<string>();
  const [putting, setPutting] = useState<{ key: string; value: string; fixed?: boolean }>();
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    api.natsKeys(conn, bucket, c.signal).then((k) => { setKeys(k); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, bucket, tick]);
  const needle = q.trim().toLowerCase();
  const shown = useMemo(() => (keys?.keys ?? []).filter((k) => !needle || k.toLowerCase().includes(needle)), [keys, needle]);
  return (
    <div className="rds-page">
      <div className="bk-bar">
        <button type="button" className="btn sm ghost" title="Back to the buckets" onClick={onBack}><Icon name="chevL" size={12} />Key-value</button>
        <b className="mono">{bucket}</b>
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter keys…" />
        <span className="faint bk-count">{keys ? `${shown.length} of ${keys.keys.length}${keys.cut ? "+" : ""}` : ""}</span>
        <span className="spacer" />
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
        <button className="btn sm primary" onClick={() => setPutting({ key: "", value: "" })}><Icon name="plus" size={12} />Put key</button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {keys?.cut && <div className="bk-note bk-warn">Only the first {keys.keys.length.toLocaleString()} keys are listed.</div>}
      <div className="bk-split">
        <div className="bk-list">
          {!keys && !err && <div className="dbx-empty"><span className="spinner" /></div>}
          {keys && shown.length > 0 && (
            <table className="bk-tbl">
              <thead><tr><th>Key</th></tr></thead>
              <tbody>
                {shown.map((k) => (
                  <tr key={k} className={sel === k ? "sel" : ""} onClick={() => setSel(k)} onContextMenu={(x) => { x.preventDefault(); openMenu(x.clientX, x.clientY, [{ label: "Copy key", icon: "copy", run: () => void copyText(k, "the key") }]); }}>
                    <td className="mono ellipsis">{k}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {keys && !shown.length && <div className="dbx-empty">{keys.keys.length ? "No key matches." : "No keys yet — add one with Put key."}</div>}
        </div>
        {sel && <EntryPanel key={sel + "|" + tick} conn={conn} bucket={bucket} k={sel} onClose={() => setSel(undefined)}
          onEdit={(v) => setPutting({ key: sel, value: v, fixed: true })} onChanged={(gone) => { if (gone) setSel(undefined); reload(); }} />}
      </div>
      {putting && <PutDialog conn={conn} bucket={bucket} draft={putting} onClose={() => setPutting(undefined)} onDone={(k) => { setPutting(undefined); setSel(k); reload(); }} />}
    </div>
  );
}

function EntryPanel({ conn, bucket, k, onClose, onEdit, onChanged }: { conn: string; bucket: string; k: string; onClose(): void; onEdit(value: string): void; onChanged(gone?: boolean): void }) {
  const [res, setRes] = useState<NATSEntryRes>();
  const [err, setErr] = useState<string>();
  const [rev, setRev] = useState<number>(); // an older revision picked in the history
  useEffect(() => {
    const c = new AbortController();
    api.natsEntry(conn, bucket, k, c.signal).then(setRes, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, bucket, k]);
  const del = async (purge: boolean, x: number, y: number) => {
    if ((await askText(x, y, `Type ${k} to ${purge ? "purge it — its history goes too" : "delete it — its history stays"}`, k))?.trim() !== k) return;
    try { await api.natsDeleteKey(conn, bucket, k, purge); done(`${purge ? "Purged" : "Deleted"} ${k}`); onChanged(true); } catch (e) { fail(e); }
  };
  const shown = res && (rev !== undefined ? res.history.find((h) => h.revision === rev) : res.entry);
  const json = shown ? pretty(shown) : undefined;
  const current = res?.entry?.revision;
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="key" size={13} />
        <b className="mono ellipsis grow" title={k}>{k}</b>
        {shown && <button className="btn ghost xs icon" title="Copy the value" onClick={() => void copyText(shown.value, "the value")}><Icon name="copy" size={12} /></button>}
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!res && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {res && !res.entry && <div className="bk-note bk-warn">This key is deleted — its history is below.</div>}
      {shown && (
        <dl className="kv bk-kv">
          <dt>Revision</dt><dd>{shown.revision}{rev !== undefined ? " · an older one" : ""}</dd>
          <dt>Written</dt><dd className="mono">{fmtTime(shown.created)}</dd>
          <dt>Size</dt><dd>{shown.size.toLocaleString()} bytes{shown.cut ? " — the first 256 KB are shown" : ""}</dd>
        </dl>
      )}
      {res && (
        <div className="bk-acts">
          <button className="btn sm" disabled={!shown || shown.op !== "put" || shown.valueBin || shown.cut} onClick={() => shown && onEdit(shown.value)}><Icon name="edit" size={12} />{rev !== undefined ? "Put this value back…" : "Edit…"}</button>
          {res.entry && <button className="btn sm" onClick={(x) => void del(false, x.clientX, x.clientY)}><Icon name="trash" size={12} />Delete</button>}
          <button className="btn sm danger" onClick={(x) => void del(true, x.clientX, x.clientY)}><Icon name="eraser" size={12} />Purge</button>
        </div>
      )}
      <div className="bk-pbody">
        {shown && shown.op === "put" && (
          <>
            <div className="bk-sub">Value{json ? " · JSON" : shown.valueBin ? " · binary — bytes that aren't text shown as \\xNN" : ""}</div>
            <pre className="bk-pre">{json ?? (shown.value || "(empty)")}</pre>
          </>
        )}
        {!!res?.history.length && (
          <>
            <div className="bk-sub">History</div>
            <table className="bk-tbl bk-msgs">
              <thead><tr><th className="n">Rev.</th><th>Written</th><th>Value</th></tr></thead>
              <tbody>
                {res.history.map((h) => (
                  <tr key={h.revision} className={(rev ?? current) === h.revision ? "sel" : ""} onClick={() => setRev(h.revision === current ? undefined : h.revision)}>
                    <td className="n">{h.revision}</td>
                    <td className="mono bk-time">{fmtTime(h.created)}</td>
                    <td className="mono ellipsis bk-val">{h.op === "put" ? oneLine(h.value) : <span className="faint">{h.op === "delete" ? "deleted" : "purged"}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </>
        )}
      </div>
    </div>
  );
}

/** Whether a text is JSON (undefined: it doesn't look like it's meant to be). */
function jsonOK(v: string) {
  const t = v.trim();
  if (!/^[[{]/.test(t)) return undefined;
  try { JSON.parse(t); return true; } catch { return false; }
}

function PutDialog({ conn, bucket, draft, onClose, onDone }: { conn: string; bucket: string; draft: { key: string; value: string; fixed?: boolean }; onClose(): void; onDone(key: string): void }) {
  const [key, setKey] = useState(draft.key);
  const [value, setValue] = useState(draft.value);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const json = jsonOK(value);
  const save = async () => {
    const k = key.trim();
    if (!k) return;
    setBusy(true); setErr(undefined);
    try {
      const rev = await api.natsPut(conn, bucket, k, value, false);
      done(`Put ${k} — revision ${rev}`);
      onDone(k);
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain wide title={draft.fixed ? `Edit ${draft.key}` : `Put a key in ${bucket}`} onClose={onClose} onSubmit={() => void save()}
      foot={<>
        {json && <button type="button" className="btn ghost" onClick={() => setValue(JSON.stringify(JSON.parse(value), null, 2))}>Format JSON</button>}
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn primary" disabled={busy || !key.trim()}>{busy ? "Putting…" : "Put"}</button>
      </>}>
      <label className="f"><span className="vault-lbl">Key</span><input className="input mono" autoFocus={!draft.fixed} disabled={draft.fixed} value={key} placeholder="feature.checkout-v2" spellCheck={false} onChange={(x) => setKey(x.target.value)} /></label>
      <label className="f"><span className="vault-lbl">Value{json === false && <span className="bk-warn"> — not valid JSON</span>}</span>
        <textarea className="input mono bk-value" autoFocus={draft.fixed} value={value} spellCheck={false} onChange={(x) => setValue(x.target.value)} />
      </label>
      <div className="hint">Keys: letters, digits, - _ / = and dots between tokens.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- publish, request

type PubMode = "publish" | "jetstream" | "request";
interface NatsDraft { subject?: string; reply?: string; value?: string; headers?: BrokerHeader[]; mode?: PubMode; timeout?: string }
/** The message being written on Publish, per connection (kept across pages; Publish again fills it). */
const useNatsUI = create<{ draft: Record<string, NatsDraft | undefined>; setDraft(conn: string, d?: NatsDraft): void }>((set) => ({
  draft: {},
  setDraft: (conn, d) => set((s) => ({ draft: { ...s.draft, [conn]: d } })),
}));

/** Opens Publish with a message's subject, value and headers. */
function publishAgain(conn: string, m: BrokerMessage) {
  const U = useNatsUI.getState();
  U.setDraft(conn, { ...U.draft[conn], subject: m.topic, value: m.value, headers: (m.headers ?? []).filter((h) => !h.bin).map((h) => ({ key: h.key, value: h.value })) });
  useBrokers.getState().setPage(conn, "publish");
}

interface Sent { id: number; at: number; mode: PubMode; subject: string; msg?: BrokerMessage; reply?: NATSReply }

function NatsPublish({ conn }: { conn: string }) {
  const [draft] = useState(() => useNatsUI.getState().draft[conn]);
  const [mode, setMode] = useState<PubMode>(draft?.mode ?? "publish");
  const [subject, setSubject] = useState(draft?.subject ?? "");
  const [reply, setReply] = useState(draft?.reply ?? "");
  const [timeout, setTimeoutS] = useState(draft?.timeout ?? "5");
  const [value, setValue] = useState(draft?.value ?? "");
  const [headers, setHeaders] = useState<BrokerHeader[]>(draft?.headers ?? []);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [sent, setSent] = useState<Sent[]>([]);
  const [sel, setSel] = useState<Sent>();
  const ctl = useRef<AbortController | undefined>(undefined);
  // What's being written stays when another page is opened.
  const latest = useRef<NatsDraft>({});
  latest.current = { subject, reply, value, headers, mode, timeout };
  useEffect(() => () => { useNatsUI.getState().setDraft(conn, latest.current); ctl.current?.abort(); }, [conn]);
  const json = jsonOK(value);
  const setHeader = (i: number, p: Partial<BrokerHeader>) => setHeaders((hs) => hs.map((h, j) => (j === i ? { ...h, ...p } : h)));
  const send = async () => {
    const subj = subject.trim();
    if (!subj || busy) return;
    const req = { subject: subj, reply: mode === "publish" ? reply.trim() || undefined : undefined, value, headers: headers.filter((h) => h.key.trim()), jetstream: mode === "jetstream", timeout: (Number(timeout) || 5) * 1000 };
    setBusy(true); setErr(undefined);
    try {
      const base = { id: Date.now() + Math.random(), at: Date.now(), mode, subject: subj };
      if (mode === "request") {
        const c = new AbortController();
        ctl.current = c;
        const r = await api.natsRequest(conn, req, c.signal);
        const s: Sent = { ...base, reply: r };
        setSent((l) => [s, ...l].slice(0, 30));
        setSel(s);
      } else {
        const m = await api.natsPublish(conn, req);
        setSent((l) => [{ ...base, msg: m }, ...l].slice(0, 30));
      }
    } catch (x) { if (!isCancelled(x)) setErr(errMsg(x)); } finally { setBusy(false); }
  };
  const result = (s: Sent) => (s.reply ? `answered in ${s.reply.ms} ms` : s.mode === "jetstream" && s.msg ? `${s.msg.stream} · #${s.msg.offset}` : "sent");
  return (
    <div className="rds-page">
      <div className="bk-split">
        <div className="bk-list">
          <form className="bk-form" onSubmit={(x) => { x.preventDefault(); void send(); }}>
            <Seg value={mode} onChange={setMode} options={[
              { v: "publish", label: "Publish", title: "Send it to whoever is subscribed now" },
              { v: "jetstream", label: "Publish to JetStream", title: "Wait for the stream that stores the subject to say it has it" },
              { v: "request", label: "Request", title: "Send it and wait for one answer" },
            ]} />
            <div className="dbx-row">
              <label className="f grow"><span className="vault-lbl">Subject</span><input className="input mono" value={subject} placeholder="orders.created" spellCheck={false} onChange={(x) => setSubject(x.target.value)} /></label>
              {mode === "publish" && <label className="f grow"><span className="vault-lbl">Reply to (optional)</span><input className="input mono" value={reply} placeholder="_INBOX.mine" spellCheck={false} onChange={(x) => setReply(x.target.value)} /></label>}
              {mode === "request" && <label className="f dbx-port"><span className="vault-lbl">Wait (s)</span><input className="input mono" inputMode="numeric" value={timeout} onChange={(x) => setTimeoutS(x.target.value.replace(/\D/g, ""))} /></label>}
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
            <label className="f"><span className="vault-lbl">Value{json === false && <span className="bk-warn"> — not valid JSON</span>}</span>
              <textarea className="input mono bk-value" value={value} spellCheck={false} placeholder='{"id": 1}'
                onChange={(x) => setValue(x.target.value)} onKeyDown={(x) => { if (x.key === "Enter" && (x.metaKey || x.ctrlKey)) { x.preventDefault(); void send(); } }} />
            </label>
            <div className="bk-row">
              {busy && mode === "request"
                ? <button type="button" className="btn" onClick={() => ctl.current?.abort()}><Icon name="stop" size={12} />Stop waiting</button>
                : <button type="submit" className="btn primary" disabled={busy || !subject.trim()}><Icon name="send" size={12} />{busy ? "Sending…" : mode === "request" ? "Send request" : "Publish"}</button>}
              {json && <button type="button" className="btn ghost" onClick={() => setValue(JSON.stringify(JSON.parse(value), null, 2))}>Format JSON</button>}
              <span className="hint">⌘↩ sends</span>
            </div>
            <ErrLine err={err} />
            {sent.length > 0 && (
              <table className="bk-tbl">
                <thead><tr><th>Sent</th><th>How</th><th>Subject</th><th>Result</th></tr></thead>
                <tbody>
                  {sent.map((s) => (
                    <tr key={s.id} className={sel === s ? "sel" : ""} onClick={() => setSel(s.reply ? s : undefined)} title={s.reply ? "Show the answer" : undefined}>
                      <td className="mono bk-time">{fmtTime(s.at)}</td>
                      <td>{s.mode === "jetstream" ? "JetStream" : s.mode === "request" ? "Request" : "Publish"}</td>
                      <td className="mono ellipsis">{s.subject}</td>
                      <td className="mono">{result(s)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </form>
        </div>
        {sel?.reply && <NatsMessageDetail m={sel.reply.message} onClose={() => setSel(undefined)} />}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- live: a tail of subjects

const KEEP = 2000;

function NatsLive({ conn }: { conn: string }) {
  const [subjects, setSubjects] = useState("");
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
  // Leaving the page stops the tail.
  useEffect(() => () => { const t = tailRef.current; if (t) void api.brokerUntail(conn, t); }, [conn]);
  const start = async () => {
    stop();
    setErr(undefined); setWarn(undefined); setClosed(false); setMsgs([]); setSel(undefined);
    heldRef.current = []; setHeld(0);
    try {
      const id = await api.brokerTail(conn, { topics: subjects.split(",").map((s) => s.trim()).filter(Boolean), partition: -1 });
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
  return (
    <div className="rds-page">
      <form className="bk-bar" onSubmit={(x) => { x.preventDefault(); if (tail) stop(); else void start(); }}>
        <input className="input mono bk-topic" value={subjects} placeholder="orders.> — or several, comma-separated" spellCheck={false} disabled={!!tail} onChange={(x) => setSubjects(x.target.value)} />
        {tail
          ? <button type="submit" className="btn sm"><Icon name="stop" size={12} />Stop</button>
          : <button type="submit" className="btn sm primary" disabled={!subjects.trim()}><Icon name="play" size={12} />Listen</button>}
        {tail && <button type="button" className="btn sm ghost" onClick={togglePause}><Icon name={paused ? "play" : "pause"} size={12} />{paused ? `Resume${held ? ` (${held} new)` : ""}` : "Pause"}</button>}
        <button type="button" className="btn sm ghost" disabled={!msgs.length} onClick={() => { setMsgs([]); setSel(undefined); }}>Clear</button>
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Find in subjects and values…" />
        <span className="faint bk-count">{tail && <><span className="bk-live-dot" />listening · </>}{needle ? `${shown.length} of ${msgs.length}` : msgs.length} message{msgs.length === 1 ? "" : "s"}</span>
      </form>
      {(err || (closed && warn)) && <div className="rds-err"><ErrLine err={err ?? warn} /></div>}
      {!err && !closed && warn && <div className="bk-note bk-warn"><Icon name="alert" size={12} /> {warn}</div>}
      <div className="bk-split">
        <div className="bk-list">
          {shown.length ? (
            <table className="bk-tbl bk-msgs">
              <thead><tr><th>Time</th><th>Subject</th><th>Reply to</th><th>Value</th></tr></thead>
              <tbody>
                {shown.map((m) => (
                  <tr key={m.seq} className={sel === m ? "sel" : ""} onClick={() => setSel(m)}>
                    <td className="mono bk-time">{fmtTime(m.at)}</td>
                    <td className="mono ellipsis bk-key">{m.topic}</td>
                    <td className="mono ellipsis bk-key">{m.reply ?? <span className="faint">—</span>}</td>
                    <td className={"mono ellipsis bk-val" + (m.valueBin ? " bk-warn" : "")}>{oneLine(m.value)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <div className="dbx-empty">{tail ? "Listening — messages show here as they're published." : msgs.length ? "No message matches." : "Name subjects and Listen: what's published on them from now on shows here, the newest on top. Wildcards: orders.* (one token), orders.> (everything below)."}</div>}
        </div>
        {sel && <NatsMessageDetail m={sel} onClose={() => setSel(undefined)} actions={<button className="btn sm" disabled={sel.valueBin || sel.cut} onClick={() => publishAgain(conn, sel)}><Icon name="send" size={12} />Publish again…</button>} />}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- the server

const used = (n: number, max: number, fmt: (n: number) => string) => `${fmt(n)}${max > 0 ? ` of ${fmt(max)}` : ""}`;

function Server({ conn, nodes }: { conn: string; nodes: BrokerNode[] }) {
  const [acct, setAcct] = useState<NATSAccount>();
  const [err, setErr] = useState<string>();
  useEffect(() => {
    const c = new AbortController();
    api.natsAccount(conn, c.signal).then(setAcct, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn]);
  return (
    <div className="rds-page bk-scroll">
      <div className="bk-sub">Servers</div>
      <table className="bk-tbl">
        <thead><tr><th>Server</th><th>Host</th><th className="n">Port</th><th /></tr></thead>
        <tbody>
          {nodes.map((n) => (
            <tr key={n.host + ":" + n.port}>
              <td className="mono">{n.id || <span className="faint">—</span>}</td>
              <td className="mono">{n.host}</td>
              <td className="n">{n.port}</td>
              <td>{n.controller && <span className="chip sm brand">connected</span>}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="bk-sub">JetStream</div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!acct && !err && <div className="bk-note"><span className="spinner" /></div>}
      {acct && (acct.enabled ? (
        <dl className="kv bk-kv">
          {acct.domain && <><dt>Domain</dt><dd className="mono">{acct.domain}</dd></>}
          <dt>Memory</dt><dd>{used(acct.memory, acct.maxMemory, fmtBytes)}</dd>
          <dt>Storage</dt><dd>{used(acct.store, acct.maxStore, fmtBytes)}</dd>
          <dt>Streams</dt><dd>{used(acct.streams, acct.maxStreams, (n) => n.toLocaleString())}</dd>
          <dt>Consumers</dt><dd>{used(acct.consumers, acct.maxConsumers, (n) => n.toLocaleString())}</dd>
        </dl>
      ) : <div className="bk-note">JetStream isn't on for this account: core publish, request and subscribe work; streams, consumers and key-value don't.</div>)}
    </div>
  );
}
