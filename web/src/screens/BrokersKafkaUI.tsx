// Kafka's pages in the Brokers tool beyond its topics: consumer groups (lag,
// members, reset offsets, delete), the messages already in a topic,
// publishing one, and a live tail of what arrives.
import { useEffect, useMemo, useRef, useState } from "react";
import { create } from "zustand";
import { Icon } from "../components/Icon";
import { PanelEdge } from "../components/PanelEdge";
import { Select } from "../components/Select";
import { askText } from "../lib/menu";
import { api, errMsg, isCancelled } from "../lib/ipc";
import type { BrokerHeader, BrokerMessage, BrokerTailState, KafkaDeleteRecordsReq, KafkaExportReq, KafkaGroup, KafkaGroupInfo, KafkaPartition, KafkaOffsetEdit, KafkaOffsetPlan, KafkaReadReq, KafkaResetReq, KafkaScanReq, KafkaScanStats, KafkaSerde, KafkaTopic, KafkaTopicGroup } from "../lib/types";
import { sendFields, type SendPrefs } from "../lib/kafkaserde";
import { GROUP_SORT, groupStates, shownGroups, type GroupSort } from "../lib/kafkagroups";
import { useApp } from "../store/shell";
import { copyText } from "../store/conns";
import { useBrokers, type BrokerPage } from "../store/brokers";
import { Dialog, ErrLine } from "./ssh/parts";
import { SendPick, SerdeBar, SerdeInfo, useDetailSerde, useTopicPref } from "./BrokersKafkaSerde";

const fail = (e: unknown) => useApp.getState().fail(e);
const done = (msg: string) => useApp.getState().notify(msg);
const fmtN = (n: number) => (n < 0 ? "—" : n.toLocaleString());
function fmtTime(ms: number) {
  const d = new Date(ms), p = (n: number, w = 2) => String(n).padStart(w, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}.${p(d.getMilliseconds(), 3)}`;
}
const oneLine = (s: string, n = 200) => { const t = s.replace(/\s+/g, " ").trim(); return t.length > n ? t.slice(0, n) + "…" : t; };
/** A value indented, when it's JSON. */
function pretty(m: { value: string; valueBin?: boolean }) {
  const t = m.value.trim();
  if (m.valueBin || !/^[[{]/.test(t)) return undefined;
  try { return JSON.stringify(JSON.parse(t), null, 2); } catch { return undefined; }
}
const matches = (m: BrokerMessage, q: string) => !q || (m.key ?? "").toLowerCase().includes(q) || m.value.toLowerCase().includes(q);

interface Draft { key?: string; value?: string; headers?: BrokerHeader[]; partition?: number }
/** What the pages share per connection: the topic picked last, and the message being written on Publish. */
const useKafkaUI = create<{ topic: Record<string, string>; draft: Record<string, Draft | undefined>; group: Record<string, string | undefined>; setTopic(conn: string, t: string): void; setDraft(conn: string, d?: Draft): void; setGroup(conn: string, g?: string): void }>((set) => ({
  topic: {},
  draft: {},
  group: {},
  setTopic: (conn, t) => set((s) => ({ topic: { ...s.topic, [conn]: t } })),
  setDraft: (conn, d) => set((s) => ({ draft: { ...s.draft, [conn]: d } })),
  setGroup: (conn, g) => set((s) => ({ group: { ...s.group, [conn]: g } })),
}));

/** Opens one of a connection's pages on a topic (from the topics list). */
export function openTopic(conn: string, topic: string, page: BrokerPage) {
  useKafkaUI.getState().setTopic(conn, topic);
  useBrokers.getState().setPage(conn, page);
}

/** Opens a consumer group on the Groups page (from a topic's Consumers tab). */
export function openGroup(conn: string, group: string) {
  useKafkaUI.getState().setGroup(conn, group);
  useBrokers.getState().setPage(conn, "groups");
}

/** The connection's topics, for the pickers. */
function useTopics(conn: string): KafkaTopic[] {
  const [list, setList] = useState<KafkaTopic[]>([]);
  useEffect(() => {
    const c = new AbortController();
    api.kafkaTopics(conn, c.signal).then(setList, () => undefined);
    return () => c.abort();
  }, [conn]);
  return list;
}

function TopicPick({ conn, topics, value, onChange, placeholder = "topic" }: { conn: string; topics: KafkaTopic[]; value: string; onChange(t: string): void; placeholder?: string }) {
  return (
    <>
      <input className="input mono bk-topic" list={"bk-topics-" + conn} value={value} placeholder={placeholder} spellCheck={false}
        onChange={(x) => { onChange(x.target.value); useKafkaUI.getState().setTopic(conn, x.target.value); }} />
      <datalist id={"bk-topics-" + conn}>{topics.filter((t) => !t.internal).map((t) => <option key={t.name} value={t.name} />)}</datalist>
    </>
  );
}

function PartitionPick({ n, value, onChange, any }: { n: number; value: number; onChange(p: number): void; any: string }) {
  return (
    <Select className="bk-sel" value={String(value)} onChange={(v) => onChange(Number(v))}
      options={[{ value: "-1", label: any }, ...Array.from({ length: n }, (_, i) => ({ value: String(i), label: `Partition ${i}` }))]} />
  );
}

/** A datetime-local input's value as unix ms (NaN when empty). */
const msOf = (s: string) => (s ? new Date(s).getTime() : Number.NaN);

// ---------------------------------------------------------------- messages, shown

function MessageTable({ msgs, sel, onPick, showTopic }: { msgs: BrokerMessage[]; sel?: BrokerMessage; onPick(m: BrokerMessage): void; showTopic?: boolean }) {
  return (
    <table className="bk-tbl bk-msgs">
      <thead><tr>{showTopic && <th>Topic</th>}<th className="n">Part.</th><th className="n">Offset</th><th>Time</th><th>Key</th><th>Value</th></tr></thead>
      <tbody>
        {msgs.map((m) => (
          <tr key={`${m.topic}/${m.partition}/${m.offset}/${m.seq}`} className={sel === m ? "sel" : ""} onClick={() => onPick(m)}>
            {showTopic && <td className="mono ellipsis">{m.topic}</td>}
            <td className="n">{m.partition}</td>
            <td className="n">{m.offset}</td>
            <td className="mono bk-time">{fmtTime(m.at)}</td>
            <td className={"mono ellipsis bk-key" + (m.keyBin ? " bk-warn" : "")}>{m.key ?? <span className="faint">—</span>}</td>
            <td className={"mono ellipsis bk-val" + (m.valueBin || m.valueError ? " bk-warn" : "")} title={m.valueError}>{oneLine(m.value)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function MessageDetail({ conn, m: picked, serde, onClose }: { conn: string; m: BrokerMessage; serde: KafkaSerde; onClose(): void }) {
  const d = useDetailSerde(conn, picked, serde);
  const m = d.shown;
  const json = pretty(m);
  const noAgain = m.valueBin || m.cut || m.masked || !!m.valueError;
  const again = () => {
    const U = useKafkaUI.getState();
    U.setTopic(conn, m.topic);
    U.setDraft(conn, { key: m.keyBin ? undefined : m.key, value: m.value, headers: (m.headers ?? []).filter((h) => !h.bin).map((h) => ({ key: h.key, value: h.value })), partition: -1 });
    useBrokers.getState().setPage(conn, "publish");
  };
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="message" size={13} />
        <b className="mono ellipsis grow" title={`${m.topic} · partition ${m.partition} · offset ${m.offset}`}>{m.topic} · {m.partition} · {m.offset}</b>
        <button className="btn ghost xs icon" title="Copy the value" onClick={() => void copyText(m.value, "the value")}><Icon name="copy" size={12} /></button>
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      <dl className="kv bk-kv">
        <dt>Time</dt><dd className="mono">{fmtTime(m.at)}</dd>
        <dt>Key</dt><dd className="mono">{m.key ?? "—"}{m.keyBin && <span className="chip sm warn">binary</span>}</dd>
        <dt>Size</dt><dd>{m.size.toLocaleString()} bytes{m.cut ? " — the first 256 KB are shown" : ""}</dd>
        <SerdeInfo m={m} />
      </dl>
      <div className="bk-acts">
        <SerdeBar conn={conn} value={d.serde} onChange={(s) => void d.change(s)} />
        <button className="btn sm" disabled={noAgain} title={noAgain ? "A binary, masked or unreadable value can't be sent again from here" : undefined} onClick={again}><Icon name="send" size={12} />Publish again…</button>
      </div>
      <ErrLine err={d.err} />
      <div className="bk-pbody">
        {!!m.headers?.length && (
          <>
            <div className="bk-sub">Headers</div>
            <table className="bk-tbl"><tbody>{m.headers.map((h, i) => <tr key={i}><td className="mono">{h.key}</td><td className={"mono" + (h.bin ? " bk-warn" : "")}>{h.value}</td></tr>)}</tbody></table>
          </>
        )}
        <div className="bk-sub">Value{json ? " · JSON" : m.valueBin ? " · binary — bytes that aren't text shown as \\xNN" : ""}</div>
        <pre className="bk-pre">{json ?? m.value}</pre>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- Messages: what's in a topic

export function Messages({ conn }: { conn: string }) {
  const topics = useTopics(conn);
  const [topic, setTopic] = useState(() => useKafkaUI.getState().topic[conn] ?? "");
  const [partition, setPartition] = useState(-1);
  const [from, setFrom] = useState<KafkaReadReq["from"]>("newest");
  const [offset, setOffset] = useState("");
  const [time, setTime] = useState("");
  const [limit, setLimit] = useState(100);
  const [serde, setSerde] = useTopicPref<KafkaSerde>("read", conn, topic);
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState("");
  const [res, setRes] = useState<{ msgs: BrokerMessage[]; partial?: boolean; ms: number }>();
  const [scan, setScan] = useState<KafkaScanStats>();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [sel, setSel] = useState<BrokerMessage>();
  const [dialog, setDialog] = useState<"export" | "delete">();
  const ctl = useRef<AbortController | undefined>(undefined);
  const scanning = useRef<string | undefined>(undefined); // the filtered scan being polled (its tail id)
  const gen = useRef(0); // the latest Read or Scan: an older one no longer touches busy
  const parts = topics.find((t) => t.name === topic.trim())?.partitions ?? 0;
  const part = partition < parts ? partition : -1;
  const req = (): KafkaScanReq => ({ topic: topic.trim(), partition: part, from, offset: from === "offset" ? Number(offset) || 0 : undefined, time: from === "time" ? msOf(time) : undefined, limit, serde, filter: filter.trim() || undefined });
  /** Stops the filtered scan being polled: the server stops reading. */
  const stopScan = () => {
    const id = scanning.current;
    scanning.current = undefined;
    if (id) void api.brokerUntail(conn, id);
  };
  /** With a filter the server scans and keeps the matches; this polls them and the counts (US-P111.3.1). */
  const runScan = async (sq: KafkaScanReq, g: number) => {
    let id: string;
    try { id = await api.kafkaScan(conn, sq); } catch (x) { if (gen.current === g) { setErr(errMsg(x)); setRes(undefined); setBusy(false); } return; }
    if (gen.current !== g) { void api.brokerUntail(conn, id); return; }
    scanning.current = id;
    const msgs: BrokerMessage[] = [];
    let after = 0;
    while (scanning.current === id) {
      let st: BrokerTailState;
      try { st = await api.brokerTailMessages(conn, id, after); } catch (x) { st = { messages: [], closed: true, error: errMsg(x) }; }
      if (scanning.current !== id) break;
      if (st.messages.length) { msgs.push(...st.messages); after = st.messages[st.messages.length - 1].seq; }
      setRes({ msgs: [...msgs], ms: st.scan?.ms ?? 0 });
      if (st.scan) setScan(st.scan);
      if (st.scan?.stop || st.closed) { if (st.error) setErr(st.error); stopScan(); break; }
      await new Promise((r) => setTimeout(r, 300));
    }
    if (gen.current === g) setBusy(false);
  };
  const read = async () => {
    const r = req();
    if (!r.topic) return;
    const g = ++gen.current;
    ctl.current?.abort();
    stopScan();
    setBusy(true); setErr(undefined); setSel(undefined); setScan(undefined);
    if (r.filter) {
      setRes({ msgs: [], ms: 0 });
      await runScan(r, g);
      return;
    }
    const c = new AbortController();
    ctl.current = c;
    const t0 = performance.now();
    try {
      const got = await api.kafkaRead(conn, r, c.signal);
      // The newest first when that's what was asked for; otherwise in the order they were written.
      setRes({ msgs: from === "newest" ? [...got.messages].reverse() : got.messages, partial: got.partial, ms: Math.round(performance.now() - t0) });
    } catch (x) { if (!isCancelled(x)) setErr(errMsg(x)); } finally { if (gen.current === g) setBusy(false); }
  };
  const stop = () => {
    ctl.current?.abort();
    if (!scanning.current) return;
    stopScan();
    setScan((s) => s && { ...s, stop: s.stop ?? "stopped" });
    setBusy(false);
  };
  // Opened on a topic (from the topics list): its newest messages at once.
  useEffect(() => { if (topic) void read(); return () => { ctl.current?.abort(); stopScan(); }; }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const needle = q.trim().toLowerCase();
  const shown = useMemo(() => (res?.msgs ?? []).filter((m) => matches(m, needle)), [res, needle]);
  const ready = !!topic.trim() && !(from === "time" && Number.isNaN(msOf(time))) && !(from === "offset" && !offset);
  return (
    <div className="rds-page">
      <form className="bk-bar" onSubmit={(x) => { x.preventDefault(); if (ready) void read(); }}>
        <TopicPick conn={conn} topics={topics} value={topic} onChange={setTopic} />
        <PartitionPick n={parts} value={part} onChange={setPartition} any="All partitions" />
        <Select className="bk-sel" value={from} onChange={(v) => setFrom(v as KafkaReadReq["from"])} options={[
          { value: "newest", label: "The newest" },
          { value: "start", label: "From the start" },
          { value: "offset", label: "From an offset" },
          { value: "time", label: "From a time" },
        ]} />
        {from === "offset" && <input className="input mono bk-num" inputMode="numeric" value={offset} placeholder="offset" onChange={(x) => setOffset(x.target.value.replace(/\D/g, ""))} />}
        {from === "time" && <input className="input bk-when" type="datetime-local" step={1} value={time} onChange={(x) => setTime(x.target.value)} />}
        <Select className="bk-sel" value={String(limit)} onChange={(v) => setLimit(Number(v))} options={[50, 100, 500, 1000].map((n) => ({ value: String(n), label: `${n} messages` }))} />
        <SerdeBar conn={conn} value={serde} onChange={setSerde} />
        {busy
          ? <button type="button" className="btn sm" onClick={stop}><Icon name="stop" size={12} />Stop</button>
          : <button type="submit" className="btn sm primary" disabled={!ready}><Icon name="play" size={12} />{filter.trim() ? "Scan" : "Read"}</button>}
      </form>
      <form className="bk-bar" onSubmit={(x) => { x.preventDefault(); if (ready && !busy) void read(); }}>
        <Icon name="filter" size={12} />
        <input className="input mono bk-filter" value={filter} spellCheck={false} onChange={(x) => setFilter(x.target.value)}
          title="JavaScript run on the server on each message; its value says whether the message matches. It sees key, value (JSON parsed), headers, partition, offset and timestamp. At most 100 000 messages or 60 s a scan."
          placeholder='Filter on the server — e.g. value.amount > 100 && headers.source == "web"' />
        <button type="button" className="btn sm" disabled={busy || !topic.trim()} onClick={() => setDialog("export")}><Icon name="download" size={12} />Export…</button>
        <button type="button" className="btn sm danger" disabled={!parts} title={parts ? undefined : "Pick a topic first"} onClick={() => setDialog("delete")}><Icon name="trash" size={12} />Delete records…</button>
      </form>
      {res && (
        <div className="bk-bar">
          <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Find in keys and values…" />
          <span className="faint bk-count">{scan ? `${shown.length} shown · ${scanLine(scan)}` : `${shown.length} of ${res.msgs.length} · ${res.ms} ms${res.partial ? " · some partitions didn't give all they hold (gaps left by compaction or transactions)" : ""}`}</span>
        </div>
      )}
      {!!scan?.error && <div className="rds-err"><ErrLine err={`The filter failed on ${fmtN(scan.errors)} message${scan.errors === 1 ? "" : "s"}, skipped — the first: ${scan.error}`} /></div>}
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {busy && !res && <div className="dbx-empty"><span className="spinner" /></div>}
          {!res && !busy && !err && <div className="dbx-empty">Pick a topic and Read — its newest messages, or from the start, an offset or a time.</div>}
          {res && (shown.length
            ? <MessageTable msgs={shown} sel={sel} onPick={setSel} />
            : <div className="dbx-empty">{res.msgs.length ? "No message matches." : scan ? (scan.stop ? "No message matches the filter." : "Scanning…") : "No messages there."}</div>)}
        </div>
        {sel && <MessageDetail conn={conn} m={sel} serde={serde} onClose={() => setSel(undefined)} />}
      </div>
      {dialog === "export" && <ExportDialog conn={conn} shown={shown} req={req()} onClose={() => setDialog(undefined)} />}
      {dialog === "delete" && <DeleteRecordsDialog conn={conn} topic={topic.trim()} parts={parts} onClose={() => setDialog(undefined)} onDone={() => { setDialog(undefined); if (!busy) void read(); }} />}
    </div>
  );
}

// ---------------------------------------------------------------- filtered scan, export, delete records (US-P111.3.1)

const STOP_WHY: Record<NonNullable<KafkaScanStats["stop"]>, string> = {
  limit: "stopped: it found the limit of matches",
  end: "read to the end",
  max: "stopped early: it read 100 000 messages — start further on to go on",
  time: "stopped early: it ran for 60 s — start further on to go on",
  stopped: "stopped by you",
  error: "stopped: reading failed",
};

/** A scan's counts as they come: scanned, matched, failed, the time, and why it stopped. */
const scanLine = (s: KafkaScanStats) =>
  `${fmtN(s.scanned)} scanned · ${fmtN(s.matched)} matched${s.errors ? ` · ${fmtN(s.errors)} failed` : ""} · ${(s.ms / 1000).toFixed(1)} s · ${s.stop ? STOP_WHY[s.stop] : "scanning…"}`;

function ExportDialog({ conn, shown, req, onClose }: { conn: string; shown: BrokerMessage[]; req: KafkaScanReq; onClose(): void }) {
  const [what, setWhat] = useState<"shown" | "scan">(shown.length ? "shown" : "scan");
  const [format, setFormat] = useState<KafkaExportReq["format"]>("json");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const ctl = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => ctl.current?.abort(), []);
  const close = () => { ctl.current?.abort(); onClose(); };
  const save = async () => {
    const c = new AbortController();
    ctl.current = c;
    setBusy(true); setErr(undefined);
    try {
      const r = await api.kafkaExport(conn, what === "scan" ? { format, scan: req } : { format, messages: shown }, c.signal);
      if (r.path === "") { setBusy(false); return; } // the save dialog was cancelled
      const why = r.scan?.stop && r.scan.stop !== "end" ? ` — ${STOP_WHY[r.scan.stop]}` : "";
      done(`Exported ${fmtN(r.messages)} message${r.messages === 1 ? "" : "s"}${why}`);
      onClose();
    } catch (x) { if (!isCancelled(x)) setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain title={`Export from ${req.topic}`} onClose={close} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={close}>{busy ? "Stop" : "Cancel"}</button><button type="submit" className="btn primary" disabled={busy}>{busy ? "Exporting…" : "Export"}</button></>}>
      <label className="f"><span className="vault-lbl">Messages</span>
        <Select value={what} onChange={(v) => setWhat(v as "shown" | "scan")} options={[
          ...(shown.length ? [{ value: "shown", label: `The ${fmtN(shown.length)} shown` }] : []),
          { value: "scan", label: req.filter ? "Every match of the filter, scanned again on the server" : "Every message from where you start, read again on the server" },
        ]} />
      </label>
      <label className="f"><span className="vault-lbl">Format</span>
        <Select value={format} onChange={(v) => setFormat(v as KafkaExportReq["format"])} options={[{ value: "json", label: "JSON" }, { value: "csv", label: "CSV" }]} />
      </label>
      <div className="hint">Partition, offset, timestamp, key, value and headers — values as they're read here: decoded, and masked where the connection's rules say so.{what === "scan" ? " A scan reads at most 100 000 messages, for at most 60 s." : ""}</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

function DeleteRecordsDialog({ conn, topic, parts, onClose, onDone }: { conn: string; topic: string; parts: number; onClose(): void; onDone(): void }) {
  const [partition, setPartition] = useState(0);
  const [to, setTo] = useState<KafkaDeleteRecordsReq["to"]>("offset");
  const [offset, setOffset] = useState("");
  const [time, setTime] = useState("");
  const [sure, setSure] = useState("");
  const [held, setHeld] = useState<KafkaPartition>();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  useEffect(() => {
    const c = new AbortController();
    setHeld(undefined);
    api.kafkaTopic(conn, topic, c.signal).then((i) => setHeld(i.partitions.find((p) => p.id === partition)), () => undefined);
    return () => c.abort();
  }, [conn, topic, partition]);
  const ready = (to === "offset" ? offset !== "" : !Number.isNaN(msOf(time))) && sure.trim() === topic;
  const save = async () => {
    if (!ready) return;
    setBusy(true); setErr(undefined);
    try {
      const start = await api.kafkaDeleteRecords(conn, { topic, partition, to, offset: to === "offset" ? Number(offset) : undefined, time: to === "time" ? msOf(time) : undefined });
      done(`${topic} · partition ${partition} now starts at offset ${fmtN(start)}`);
      onDone();
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain title={`Delete records of ${topic}`} onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn danger" disabled={busy || !ready}>{busy ? "Deleting…" : "Delete records"}</button></>}>
      <label className="f"><span className="vault-lbl">Partition</span>
        <Select value={String(partition)} onChange={(v) => setPartition(Number(v))} options={Array.from({ length: parts }, (_, i) => ({ value: String(i), label: `Partition ${i}` }))} />
      </label>
      <label className="f"><span className="vault-lbl">Delete up to</span>
        <Select value={to} onChange={(v) => setTo(v as KafkaDeleteRecordsReq["to"])} options={[
          { value: "offset", label: "An offset — the partition then starts there" },
          { value: "time", label: "A time — the first message at or after it" },
        ]} />
      </label>
      {to === "offset" && <label className="f"><span className="vault-lbl">Offset</span><input className="input mono" inputMode="numeric" value={offset} onChange={(x) => setOffset(x.target.value.replace(/\D/g, ""))} /></label>}
      {to === "time" && <label className="f"><span className="vault-lbl">Time</span><input className="input" type="datetime-local" step={1} value={time} onChange={(x) => setTime(x.target.value)} /></label>}
      <div className="hint">{held && held.start >= 0 && held.end >= 0 ? `Partition ${partition} holds offsets ${fmtN(held.start)}–${fmtN(held.end)}. ` : ""}Every message before it is deleted for good, for every consumer.</div>
      <label className="f"><span className="vault-lbl">Type {topic} to confirm</span><input className="input mono" value={sure} spellCheck={false} onChange={(x) => setSure(x.target.value)} /></label>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- Publish

export function Publish({ conn }: { conn: string }) {
  const topics = useTopics(conn);
  const [draft] = useState(() => useKafkaUI.getState().draft[conn]);
  const [topic, setTopic] = useState(() => useKafkaUI.getState().topic[conn] ?? "");
  const [partition, setPartition] = useState(draft?.partition ?? -1);
  const [key, setKey] = useState(draft?.key ?? "");
  const [value, setValue] = useState(draft?.value ?? "");
  const [headers, setHeaders] = useState<BrokerHeader[]>(draft?.headers ?? []);
  const [how, setHow] = useTopicPref<SendPrefs>("send", conn, topic);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [sent, setSent] = useState<BrokerMessage[]>([]);
  // What's being written stays when another page is opened.
  const latest = useRef<Draft>({});
  latest.current = { key, value, headers, partition };
  useEffect(() => () => useKafkaUI.getState().setDraft(conn, latest.current), [conn]);
  const parts = topics.find((t) => t.name === topic.trim())?.partitions ?? 0;
  const part = partition < parts ? partition : -1;
  const json = (() => {
    const t = value.trim();
    if (!/^[[{]/.test(t)) return undefined;
    try { JSON.parse(t); return true; } catch { return false; }
  })();
  const setHeader = (i: number, p: Partial<BrokerHeader>) => setHeaders((hs) => hs.map((h, j) => (j === i ? { ...h, ...p } : h)));
  const send = async () => {
    if (!topic.trim() || busy) return;
    setBusy(true); setErr(undefined);
    try {
      const m = await api.kafkaPublish(conn, { ...sendFields(how), topic: topic.trim(), partition: part, key: key || undefined, value, headers: headers.filter((h) => h.key.trim()) });
      setSent((s) => [m, ...s].slice(0, 20));
    } catch (x) { setErr(errMsg(x)); } finally { setBusy(false); }
  };
  return (
    <div className="rds-page bk-scroll">
      <form className="bk-form" onSubmit={(x) => { x.preventDefault(); void send(); }}>
        <div className="dbx-row">
          <label className="f grow"><span className="vault-lbl">Topic</span><TopicPick conn={conn} topics={topics} value={topic} onChange={setTopic} /></label>
          <label className="f"><span className="vault-lbl">Partition</span><PartitionPick n={parts} value={part} onChange={setPartition} any="By key" /></label>
        </div>
        <div className="dbx-row">
          <SendPick conn={conn} label="Key" value={how.key ?? {}} onChange={(s) => setHow({ ...how, key: s })} />
          <SendPick conn={conn} label="Value" value={how.value ?? {}} onChange={(s) => setHow({ ...how, value: s })} />
        </div>
        <label className="f"><span className="vault-lbl">Key (optional)</span><input className="input mono" value={key} spellCheck={false} placeholder="no key — spread over the partitions" onChange={(x) => setKey(x.target.value)} /></label>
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
          <button type="submit" className="btn primary" disabled={busy || !topic.trim()}><Icon name="send" size={12} />{busy ? "Sending…" : "Send"}</button>
          {json && <button type="button" className="btn ghost" onClick={() => setValue(JSON.stringify(JSON.parse(value), null, 2))}>Format JSON</button>}
          <span className="hint">⌘↩ sends</span>
        </div>
        <ErrLine err={err} />
        {sent.length > 0 && (
          <table className="bk-tbl">
            <thead><tr><th>Sent</th><th>Topic</th><th className="n">Partition</th><th className="n">Offset</th><th>Key</th><th>Read back</th></tr></thead>
            <tbody>
              {sent.map((m, i) => (
                <tr key={i}>
                  <td className="mono bk-time">{fmtTime(m.at)}</td>
                  <td className="mono ellipsis">{m.topic}</td>
                  <td className="n">{m.partition}</td>
                  <td className="n">{m.offset}</td>
                  <td className="mono ellipsis">{m.key ?? "—"}</td>
                  <td className="mono ellipsis" title={m.valueSchema ? `${m.valueSchema.subject ?? ""} id ${m.valueSchema.id}` : undefined}>{oneLine(m.value, 120)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </form>
    </div>
  );
}

// ---------------------------------------------------------------- Live: a tail of what arrives

const KEEP = 2000;

export function Live({ conn }: { conn: string }) {
  const topics = useTopics(conn);
  const [topic, setTopic] = useState(() => useKafkaUI.getState().topic[conn] ?? "");
  const [partition, setPartition] = useState(-1);
  const [tail, setTail] = useState<string>();
  const [msgs, setMsgs] = useState<BrokerMessage[]>([]);
  const [warn, setWarn] = useState<string>();
  const [err, setErr] = useState<string>();
  const [closed, setClosed] = useState(false);
  const [paused, setPaused] = useState(false);
  const [held, setHeld] = useState(0);
  const [serde, setSerde] = useTopicPref<KafkaSerde>("read", conn, topic);
  const [q, setQ] = useState("");
  const [sel, setSel] = useState<BrokerMessage>();
  const tailRef = useRef<string | undefined>(undefined);
  const pausedRef = useRef(false);
  const heldRef = useRef<BrokerMessage[]>([]);
  const single = !topic.includes(",");
  const parts = single ? topics.find((t) => t.name === topic.trim())?.partitions ?? 0 : 0;
  const part = partition < parts ? partition : -1;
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
    const names = topic.split(",").map((s) => s.trim()).filter(Boolean);
    try {
      const id = await api.brokerTail(conn, { topics: names, partition: names.length === 1 ? part : -1, serde });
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
  const shown = useMemo(() => msgs.filter((m) => matches(m, needle)), [msgs, needle]);
  return (
    <div className="rds-page">
      <form className="bk-bar" onSubmit={(x) => { x.preventDefault(); if (tail) stop(); else void start(); }}>
        <TopicPick conn={conn} topics={topics} value={topic} onChange={setTopic} placeholder="topic — or several, comma-separated" />
        {single && <PartitionPick n={parts} value={part} onChange={setPartition} any="All partitions" />}
        <SerdeBar conn={conn} value={serde} onChange={setSerde} />
        {tail
          ? <button type="submit" className="btn sm"><Icon name="stop" size={12} />Stop</button>
          : <button type="submit" className="btn sm primary" disabled={!topic.trim()}><Icon name="play" size={12} />Tail</button>}
        {tail && <button type="button" className="btn sm ghost" onClick={togglePause}><Icon name={paused ? "play" : "pause"} size={12} />{paused ? `Resume${held ? ` (${held} new)` : ""}` : "Pause"}</button>}
        <button type="button" className="btn sm ghost" disabled={!msgs.length} onClick={() => { setMsgs([]); setSel(undefined); }}>Clear</button>
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Find in keys and values…" />
        <span className="faint bk-count">{tail && <><span className="bk-live-dot" />listening · </>}{needle ? `${shown.length} of ${msgs.length}` : msgs.length} message{msgs.length === 1 ? "" : "s"}</span>
      </form>
      {(err || (closed && warn)) && <div className="rds-err"><ErrLine err={err ?? warn} /></div>}
      {!err && !closed && warn && <div className="bk-note bk-warn"><Icon name="alert" size={12} /> {warn}</div>}
      <div className="bk-split">
        <div className="bk-list">
          {shown.length
            ? <MessageTable msgs={shown} sel={sel} onPick={setSel} showTopic={!single} />
            : <div className="dbx-empty">{tail ? "Listening — new messages show here as they arrive." : msgs.length ? "No message matches." : "Pick a topic and Tail: what arrives from now on shows here, the newest on top."}</div>}
        </div>
        {sel && <MessageDetail conn={conn} m={sel} serde={serde} onClose={() => setSel(undefined)} />}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- consumer groups

function StateChip({ s }: { s: string }) {
  const cls = s === "Stable" ? " brand" : s === "Dead" ? " danger" : /Rebalance/.test(s) ? " warn" : "";
  return <span className={"chip sm" + cls}>{s || "unknown"}</span>;
}

export function Groups({ conn }: { conn: string }) {
  const [list, setList] = useState<KafkaGroup[]>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [state, setState] = useState("");
  const [sort, setSort] = useState<GroupSort>("name");
  const sel = useKafkaUI((s) => s.group[conn]);
  const setSel = (g?: string) => useKafkaUI.getState().setGroup(conn, g);
  const [auto, setAuto] = useState(false);
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    api.kafkaGroups(conn, c.signal).then((l) => { setList(l); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, tick]);
  useEffect(() => {
    if (!auto) return;
    const t = setInterval(() => setTick((n) => n + 1), 5000);
    return () => clearInterval(t);
  }, [auto]);
  const states = groupStates(list ?? []);
  const shown = shownGroups(list ?? [], q, state, sort);
  return (
    <div className="rds-page">
      <div className="bk-bar">
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter groups or their topics…" />
        <Select className="bk-sel" value={state} onChange={setState} options={[{ value: "", label: "Every state" }, ...states.map((s) => ({ value: s, label: s }))]} />
        <Select className="bk-sel" value={sort} onChange={(v) => setSort(v as GroupSort)} options={GROUP_SORT} />
        <span className="faint bk-count">{list ? `${shown.length} of ${list.length}` : ""}</span>
        <span className="spacer" />
        <label className="dbx-check" title="Reads the groups and their lag again every 5 seconds"><input type="checkbox" checked={auto} onChange={(x) => setAuto(x.target.checked)} /><span>Every 5 s</span></label>
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {!list && !err && <div className="dbx-empty"><span className="spinner" /></div>}
          {list && shown.length > 0 && (
            <table className="bk-tbl">
              <thead><tr><th>Group</th><th>State</th><th className="n">Members</th><th className="n">Lag</th><th>Topics</th></tr></thead>
              <tbody>
                {shown.map((g) => (
                  <tr key={g.name} className={sel === g.name ? "sel" : ""} onClick={() => setSel(g.name)} title={g.error}>
                    <td className="mono ellipsis">{g.error && <span className="bk-warn"><Icon name="alert" size={11} /> </span>}{g.name}</td>
                    <td><StateChip s={g.state} /></td>
                    <td className="n">{g.members}</td>
                    <td className={"n" + (g.lag > 0 ? " bk-warn" : "")}>{fmtN(g.lag)}</td>
                    <td className="mono ellipsis">{g.topics.join(", ")}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {list && !shown.length && <div className="dbx-empty">{list.length ? "No group matches." : "No consumer groups yet — they appear once a consumer with a group id joins."}</div>}
        </div>
        {sel && <GroupPanel key={sel} conn={conn} name={sel} tick={tick} onClose={() => setSel(undefined)} onChanged={(gone) => { if (gone) setSel(undefined); reload(); }} />}
      </div>
    </div>
  );
}

function GroupPanel({ conn, name, tick, onClose, onChanged }: { conn: string; name: string; tick: number; onClose(): void; onChanged(gone?: boolean): void }) {
  const [info, setInfo] = useState<KafkaGroupInfo>();
  const [err, setErr] = useState<string>();
  const [tab, setTab] = useState<"offsets" | "members">("offsets");
  const [resetting, setResetting] = useState(false);
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  useEffect(() => {
    const c = new AbortController();
    api.kafkaGroup(conn, name, c.signal).then((i) => { setInfo(i); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, name, tick]);
  const del = async (x: number, y: number) => {
    if ((await askText(x, y, `Type ${name} to delete the group — its committed offsets go`, name))?.trim() !== name) return;
    try { await api.kafkaDeleteGroup(conn, name); done(`Deleted ${name}`); onChanged(true); } catch (e) { fail(e); }
  };
  const g = info?.group;
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="users" size={13} />
        <b className="mono ellipsis grow" title={name}>{name}</b>
        <button className="btn ghost xs icon" title="Copy name" onClick={() => void copyText(name, "the group name")}><Icon name="copy" size={12} /></button>
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      {g && info && (
        <dl className="kv bk-kv">
          <dt>State</dt><dd><StateChip s={g.state} /></dd>
          <dt>Lag</dt><dd className={g.lag > 0 ? "bk-warn" : ""}>{fmtN(g.lag)} message{g.lag === 1 ? "" : "s"} behind</dd>
          <dt>Members</dt><dd>{g.members}</dd>
          {g.protocol && <><dt>Assignor</dt><dd>{g.protocol}</dd></>}
          {info.coordinator && <><dt>Coordinator</dt><dd className="mono">{info.coordinator}</dd></>}
        </dl>
      )}
      <div className="bk-acts">
        <button className="btn sm" disabled={!info} title={g && g.members > 0 ? "Stop its consumers first — Kafka only moves an empty group's offsets" : "Move where the group reads from"} onClick={() => setResetting(true)}><Icon name="history" size={12} />Reset offsets…</button>
        <button className="btn sm" disabled={!info?.offsets.length} title="Move each partition's offset on its own, after a preview" onClick={() => setEditing(true)}><Icon name="edit" size={12} />Edit offsets…</button>
        <button className="btn sm" disabled={!info?.offsets.some((o) => o.committed >= 0)} title="Forget where the group is on a topic or a partition" onClick={() => setDeleting(true)}><Icon name="eraser" size={12} />Delete offsets…</button>
        <button className="btn sm danger" onClick={(x) => void del(x.clientX, x.clientY)}><Icon name="trash" size={12} />Delete</button>
      </div>
      <div className="dbx-ctabs">
        <button type="button" className={"dbx-ctab" + (tab === "offsets" ? " on" : "")} onClick={() => setTab("offsets")}>Offsets</button>
        <button type="button" className={"dbx-ctab" + (tab === "members" ? " on" : "")} onClick={() => setTab("members")}>Members{info ? ` (${info.members.length})` : ""}</button>
      </div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!info && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {info && tab === "offsets" && (
        <div className="bk-pbody">
          {info.offsets.length ? (
            <table className="bk-tbl">
              <thead><tr><th>Topic</th><th className="n">Part.</th><th className="n">Committed</th><th className="n">End</th><th className="n">Lag</th><th>Consumer</th></tr></thead>
              <tbody>
                {info.offsets.map((o) => (
                  <tr key={o.topic + "/" + o.partition} title={o.error}>
                    <td className="mono ellipsis">{o.topic}</td>
                    <td className="n">{o.partition}</td>
                    <td className="n">{o.committed < 0 ? <span className="faint">none</span> : fmtN(o.committed)}</td>
                    <td className="n">{fmtN(o.end)}</td>
                    <td className={"n" + (o.lag > 0 ? " bk-warn" : "")}>{fmtN(o.lag)}</td>
                    <td className="mono ellipsis">{o.member ?? <span className="faint">—</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <div className="dbx-empty">The group hasn't committed any offsets.</div>}
        </div>
      )}
      {info && tab === "members" && (
        <div className="bk-pbody">
          {info.members.length ? (
            <table className="bk-tbl">
              <thead><tr><th>Client</th><th>Host</th><th className="n">Lag</th><th>Partitions</th></tr></thead>
              <tbody>
                {info.members.map((m) => (
                  <tr key={m.id} title={m.id + (m.instance ? ` · instance ${m.instance}` : "")}>
                    <td className="mono ellipsis">{m.client}</td>
                    <td className="mono ellipsis">{m.host}</td>
                    <td className={"n" + (m.lag > 0 ? " bk-warn" : "")}>{fmtN(m.lag)}</td>
                    <td className="mono">{m.assigned.map((a) => `${a.topic}: ${a.partitions.join(", ")}`).join(" · ") || <span className="faint">none</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <div className="dbx-empty">No consumer is in the group now.</div>}
        </div>
      )}
      {resetting && info && <ResetDialog conn={conn} info={info} onClose={() => setResetting(false)} onDone={() => { setResetting(false); onChanged(); }} />}
      {editing && info && <EditOffsetsDialog conn={conn} info={info} onClose={() => setEditing(false)} onDone={() => { setEditing(false); onChanged(); }} />}
      {deleting && info && <DeleteOffsetsDialog conn={conn} info={info} onClose={() => setDeleting(false)} onDone={() => { setDeleting(false); onChanged(); }} />}
    </div>
  );
}

const RESET_TO: [KafkaResetReq["to"], string][] = [
  ["end", "The end — skip what's waiting"],
  ["start", "The start — read everything again"],
  ["time", "A time — the first message at or after it"],
  ["offset", "An offset — the same one on every partition"],
];

function ResetDialog({ conn, info, onClose, onDone }: { conn: string; info: KafkaGroupInfo; onClose(): void; onDone(): void }) {
  const g = info.group;
  const [topic, setTopic] = useState(g.topics.length === 1 ? g.topics[0] : "");
  const [to, setTo] = useState<KafkaResetReq["to"]>("end");
  const [time, setTime] = useState("");
  const [offset, setOffset] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const ready = !(to === "time" && Number.isNaN(msOf(time))) && !(to === "offset" && !offset);
  const save = async () => {
    if (!ready) return;
    setBusy(true); setErr(undefined);
    try {
      await api.kafkaResetOffsets(conn, { group: g.name, topic: topic || undefined, to, time: to === "time" ? msOf(time) : undefined, offset: to === "offset" ? Number(offset) || 0 : undefined });
      done(`Moved ${g.name}'s offsets`);
      onDone();
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain title={`Reset ${g.name}'s offsets`} onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !ready}>{busy ? "Moving…" : "Reset"}</button></>}>
      {g.members > 0 && <ErrLine err={`${g.members} consumer${g.members === 1 ? " is" : "s are"} in the group — stop ${g.members === 1 ? "it" : "them"} first: Kafka only moves an empty group's offsets.`} />}
      <label className="f"><span className="vault-lbl">Topic</span>
        <Select value={topic} onChange={setTopic} options={[{ value: "", label: "Every topic it has offsets on" }, ...g.topics.map((t) => ({ value: t, label: t }))]} />
      </label>
      <label className="f"><span className="vault-lbl">Move to</span>
        <Select value={to} onChange={(v) => setTo(v as KafkaResetReq["to"])} options={RESET_TO.map(([v, l]) => ({ value: v, label: l }))} />
      </label>
      {to === "time" && <label className="f"><span className="vault-lbl">Time</span><input className="input" type="datetime-local" step={1} value={time} onChange={(x) => setTime(x.target.value)} /></label>}
      {to === "offset" && <label className="f"><span className="vault-lbl">Offset</span><input className="input mono" inputMode="numeric" value={offset} onChange={(x) => setOffset(x.target.value.replace(/\D/g, ""))} /></label>}
      <div className="hint">The group's consumers start from there the next time they join.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- offsets one partition at a time, a topic's consumers (US-P111.4.1)

type EditTo = "" | KafkaOffsetEdit["to"];
const EDIT_TO: [EditTo, string][] = [["", "Keep"], ["start", "The start"], ["end", "The end"], ["time", "A time"], ["offset", "An offset"]];
const partKey = (o: { topic: string; partition: number }) => `${o.topic}/${o.partition}`;

/** Moves a group's offset one partition at a time: Preview shows the old offset, the new one and the lag after it; nothing is saved before. */
function EditOffsetsDialog({ conn, info, onClose, onDone }: { conn: string; info: KafkaGroupInfo; onClose(): void; onDone(): void }) {
  const g = info.group;
  const [rows, setRows] = useState<Record<string, { to: EditTo; value: string }>>({});
  const [plan, setPlan] = useState<KafkaOffsetPlan[]>();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const change = (k: string, to: EditTo, value = "") => { setPlan(undefined); setErr(undefined); setRows((r) => ({ ...r, [k]: { to, value } })); };
  const edits: KafkaOffsetEdit[] = [];
  let ready = true;
  for (const o of info.offsets) {
    const r = rows[partKey(o)];
    if (!r?.to) continue;
    const time = r.to === "time" ? msOf(r.value) : undefined;
    if ((r.to === "time" && Number.isNaN(time)) || (r.to === "offset" && !r.value)) ready = false;
    edits.push({ topic: o.topic, partition: o.partition, to: r.to, time, offset: r.to === "offset" ? Number(r.value) : undefined });
  }
  ready = ready && edits.length > 0;
  const run = async () => {
    if (!ready) return;
    setBusy(true); setErr(undefined);
    try {
      const p = await api.kafkaEditOffsets(conn, { group: g.name, edits, preview: !plan });
      if (!plan) { setPlan(p); setBusy(false); return; }
      done(`Moved ${g.name}'s offsets on ${p.length} partition${p.length === 1 ? "" : "s"}`);
      onDone();
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  const label = plan ? (busy ? "Saving…" : "Save") : busy ? "Working out…" : "Preview";
  return (
    <Dialog plain wide title={`Edit ${g.name}'s offsets`} onClose={onClose} onSubmit={() => void run()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !ready}>{label}</button></>}>
      {g.members > 0 && <ErrLine err={`${g.members} consumer${g.members === 1 ? " is" : "s are"} in the group — stop ${g.members === 1 ? "it" : "them"} first: Kafka only moves an empty group's offsets.`} />}
      <table className="bk-tbl">
        <thead><tr><th>Topic</th><th className="n">Part.</th><th className="n">Old</th><th className="n">End</th><th>Move to</th><th className="n">New</th><th className="n">Lag after</th></tr></thead>
        <tbody>
          {info.offsets.map((o) => {
            const k = partKey(o), r = rows[k], p = plan?.find((x) => partKey(x) === k);
            return (
              <tr key={k} title={o.error}>
                <td className="mono ellipsis">{o.topic}</td>
                <td className="n">{o.partition}</td>
                <td className="n">{o.committed < 0 ? <span className="faint">none</span> : fmtN(o.committed)}</td>
                <td className="n">{fmtN(o.end)}</td>
                <td>
                  <div style={{ display: "flex", gap: 4 }}>
                    <Select className="bk-sel" value={r?.to ?? ""} onChange={(v) => change(k, v as EditTo)} options={EDIT_TO.map(([v, l]) => ({ value: v, label: l }))} />
                    {r?.to === "offset" && <input className="input mono" inputMode="numeric" placeholder="offset" value={r.value} onChange={(x) => change(k, "offset", x.target.value.replace(/\D/g, ""))} />}
                    {r?.to === "time" && <input className="input" type="datetime-local" step={1} value={r.value} onChange={(x) => change(k, "time", x.target.value)} />}
                  </div>
                </td>
                <td className="n">{p ? fmtN(p.new) : ""}</td>
                <td className={"n" + (p && p.lag > 0 ? " bk-warn" : "")}>{p ? fmtN(p.lag) : ""}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
      <div className="hint">{plan ? "Check the new offsets and the lag they leave, then Save." : "Pick where each partition moves, then Preview — nothing is saved before you see the old offset, the new one and the lag."}</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

/** Deletes a group's committed offsets on a topic or one of its partitions. */
function DeleteOffsetsDialog({ conn, info, onClose, onDone }: { conn: string; info: KafkaGroupInfo; onClose(): void; onDone(): void }) {
  const g = info.group;
  const held = info.offsets.filter((o) => o.committed >= 0);
  const topics = Array.from(new Set(held.map((o) => o.topic)));
  const [topic, setTopic] = useState(topics[0] ?? "");
  const [part, setPart] = useState(-1);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const save = async () => {
    if (!topic) return;
    setBusy(true); setErr(undefined);
    try {
      await api.kafkaDeleteOffsets(conn, { group: g.name, topic, partition: part });
      done(`Deleted ${g.name}'s offsets on ${part < 0 ? topic : `${topic}/${part}`}`);
      onDone();
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain title={`Delete ${g.name}'s offsets`} onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn danger" disabled={busy || !topic}>{busy ? "Deleting…" : "Delete"}</button></>}>
      <label className="f"><span className="vault-lbl">Topic</span>
        <Select value={topic} onChange={(t) => { setTopic(t); setPart(-1); }} options={topics.map((t) => ({ value: t, label: t }))} />
      </label>
      <label className="f"><span className="vault-lbl">Partition</span>
        <Select value={String(part)} onChange={(v) => setPart(Number(v))} options={[{ value: "-1", label: "Every partition" }, ...held.filter((o) => o.topic === topic).map((o) => ({ value: String(o.partition), label: `Partition ${o.partition} — at ${fmtN(o.committed)}` }))]} />
      </label>
      <div className="hint">The group forgets where it was there: its consumers start from their auto.offset.reset the next time they read it.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

/** A topic's Consumers tab: the groups with offsets on it, their state and lag per partition; a click opens the group. */
export function TopicConsumers({ conn, topic }: { conn: string; topic: string }) {
  const [list, setList] = useState<KafkaTopicGroup[]>();
  const [err, setErr] = useState<string>();
  useEffect(() => {
    const c = new AbortController();
    setList(undefined); setErr(undefined);
    api.kafkaTopicGroups(conn, topic, c.signal).then(setList, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, topic]);
  if (err) return <div className="bk-note"><ErrLine err={err} /></div>;
  if (!list) return <div className="dbx-empty"><span className="spinner" /></div>;
  if (!list.length) return <div className="dbx-empty">No consumer group has offsets on this topic.</div>;
  return (
    <div className="bk-pbody">
      <table className="bk-tbl">
        <thead><tr><th>Group</th><th>State</th><th className="n">Members</th><th className="n">Lag</th><th>Lag by partition</th></tr></thead>
        <tbody>
          {list.map((g) => (
            <tr key={g.name} title={g.error ?? `Open ${g.name}`} onClick={() => openGroup(conn, g.name)}>
              <td className="mono ellipsis">{g.name}</td>
              <td><StateChip s={g.state} /></td>
              <td className="n">{g.members}</td>
              <td className={"n" + (g.lag > 0 ? " bk-warn" : "")}>{fmtN(g.lag)}</td>
              <td className="mono ellipsis">{g.offsets.map((o) => `${o.partition}: ${fmtN(o.lag)}`).join(" · ")}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
