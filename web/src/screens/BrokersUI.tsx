// Message brokers in the Database tool — like Kafka UI / Offset Explorer:
// broker connections (admin-managed, like database connections) are shown in
// the Database sidebar under the databases; each one opens as a Database tab —
// Kafka's topics (partitions, configs, create, add partitions, empty, delete)
// and its brokers, NATS's and RabbitMQ's own pages.
import "../styles/db.css";
import "../styles/redis.css";
import "../styles/brokers.css";
import { useEffect, useMemo, useState } from "react";
import { Icon } from "../components/Icon";
import { Select } from "../components/Select";
import { askText, openMenu } from "../lib/menu";
import { api, errMsg, isCancelled } from "../lib/ipc";
import { isWebRuntime } from "../lib/util";
import type { BrokerDriver, BrokerNode, KafkaTopic, KafkaTopicConfig, KafkaTopicInfo, VaultEntry } from "../lib/types";
import { useApp } from "../store/shell";
import { copyText, useVault } from "../store/conns";
import { useDB, type DBTab } from "../store/db";
import { BROKERS, asDriver, brokerConns, brokerOf, driverOfEntry, useBrokers, type BrokerPage } from "../store/brokers";
import { DeleteButton, Dialog, ErrLine, SecretInput } from "./ssh/parts";
import { Groups, Live, Messages, Publish, openTopic } from "./BrokersKafkaUI";
import { NatsWorkspace } from "./BrokersNatsUI";
import { RabbitWorkspace } from "./BrokersRabbitUI";

const fmtN = (n: number) => (n < 0 ? "—" : n.toLocaleString());
const fail = (e: unknown) => useApp.getState().fail(e);
const done = (msg: string) => useApp.getState().notify(msg);
const newConn = (): Partial<VaultEntry> => ({ kind: "broker" });

/** Disconnects a broker and closes its tab (left open, the tab would connect again). */
const closeBroker = (id: string) => {
  const D = useDB.getState(), t = D.tabs.find((x) => x.kind === "broker" && x.conn === id);
  if (t) D.closeTab(t.id);
  void useBrokers.getState().disconnect(id);
};

/** A message broker connection's tab in the Database tool: its workspace, once it's connected. */
export function BrokerHost({ tab }: { tab: DBTab }) {
  const conn = useVault((v) => v.list.find((e) => e.id === tab.conn && e.kind === "broker"));
  const st = useBrokers((b) => b.conns[tab.conn]);
  // It connects by itself (again after it was edited).
  useEffect(() => { if (conn && !st) void useBrokers.getState().connect(conn.id); }, [conn, st]);
  const main = !conn ? <div className="dbx-empty">This connection is no longer in the connections — close the tab.</div>
    : st?.status === "open" ? (driverOfEntry(conn) === "nats" ? <NatsWorkspace key={conn.id} conn={conn} /> : driverOfEntry(conn) === "rabbitmq" ? <RabbitWorkspace key={conn.id} conn={conn} /> : <KafkaWorkspace key={conn.id} conn={conn} />)
    : st?.status === "error" ? (
      <div className="dbx-empty">
        <div className="bk-start">
          <ErrLine err={st.error} />
          <div className="bk-row">
            <button className="btn" onClick={() => void useBrokers.getState().connect(conn.id)}><Icon name="refresh" size={12} />Retry</button>
            <button className="btn ghost" onClick={() => useBrokers.getState().edit({ ...conn })}><Icon name="edit" size={12} />Edit connection</button>
          </div>
        </div>
      </div>
    )
    : <div className="dbx-empty"><span className="spinner" />&nbsp; Connecting to {conn.name}…</div>;
  return <div className="bk-main">{main}</div>;
}

/** The broker connection editor, when one is open (shown by the Database tool). */
export function BrokerEditorHost() {
  const editing = useBrokers((b) => b.editing);
  return editing ? <ConnEditor draft={editing} onClose={() => useBrokers.getState().edit(undefined)} /> : null;
}

const BrokerBadge = ({ d }: { d?: BrokerDriver }) => <span className={"bk-drv d-" + brokerOf(d).v} title={brokerOf(d).label}>{brokerOf(d).label[0]}</span>;

/** The Database sidebar's message brokers, under the databases: a click opens the connection's tab. */
export function BrokerList({ here }: { here?: string }) {
  const conns = brokerConns(useVault((v) => v.list));
  const states = useBrokers((b) => b.conns);
  const open = useDB((d) => d.expanded["brokers"] !== false);
  if (!conns.length) return null;
  const menu = (e: VaultEntry, x: number, y: number) => {
    const on = states[e.id]?.status === "open";
    openMenu(x, y, [
      on
        ? { label: "Disconnect", icon: "plug", run: () => closeBroker(e.id) }
        : { label: "Connect", icon: "plug", run: () => useDB.getState().openBroker(e.id) },
      "-",
      { label: "Edit connection…", icon: "edit", run: () => useBrokers.getState().edit({ ...e }) },
      { label: "Duplicate…", icon: "copy", run: () => useBrokers.getState().edit({ ...e, id: undefined, name: e.name + " copy", hasPassword: false }) },
    ]);
  };
  return (
    <div className="dbx-scripts">
      <div className="dbx-node folder" title="Message broker connections — Kafka, NATS, RabbitMQ" onClick={() => useDB.getState().toggle("brokers", !open)}>
        <Icon name={open ? "chevD" : "chevR"} size={10} /><Icon name="send" size={12} /><span className="grow">Message brokers</span><span className="dbx-n">{conns.length}</span>
        <button className="btn ghost xs icon dbx-more" title="New broker connection" onClick={(x) => { x.stopPropagation(); useBrokers.getState().edit(newConn()); }}><Icon name="plus" size={12} /></button>
      </div>
      {open && <>
        {conns.map((e) => {
          const st = states[e.id];
          return (
            <div key={e.id} className={"dbx-node conn" + (here === e.id ? " here" : "")} title={`${brokerOf(driverOfEntry(e)).label} · ${e.host || "localhost"}`}
              onClick={() => useDB.getState().openBroker(e.id)} onContextMenu={(x) => { x.preventDefault(); menu(e, x.clientX, x.clientY); }}>
              <BrokerBadge d={driverOfEntry(e)} />
              <span className="grow ellipsis">{e.name}</span>
              {st?.status === "connecting" && <span className="spinner" />}
              {st?.status === "open" && <span className="dbx-dot" title="Connected" />}
              {st?.status === "error" && <span className="bk-warn" title={st.error}><Icon name="alert" size={11} /></span>}
              <button className="btn ghost xs icon dbx-more" title="More" onClick={(x) => { x.stopPropagation(); menu(e, x.clientX, x.clientY); }}><Icon name="more" size={12} /></button>
            </div>
          );
        })}
      </>}
    </div>
  );
}

// ---------------------------------------------------------------- the connection editor

const SASL: [string, string][] = [["", "None"], ["plain", "PLAIN"], ["scram-sha-256", "SCRAM-SHA-256"], ["scram-sha-512", "SCRAM-SHA-512"]];

function ConnEditor({ draft, onClose }: { draft: Partial<VaultEntry>; onClose(): void }) {
  const [e, setE] = useState<Partial<VaultEntry>>({ ...draft, kind: "broker" });
  const [picking, setPicking] = useState(!draft.id && !draft.driver); // a new connection starts with its broker
  const [pw, setPw] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [test, setTest] = useState<{ ok?: string; err?: string; busy?: boolean }>();
  const d = brokerOf(driverOfEntry(e));
  const set = (p: Partial<VaultEntry>) => { setE((x) => ({ ...x, ...p })); setTest(undefined); };
  const params = new URLSearchParams(e.params ?? "");
  const pv = (k: string) => params.get(k) ?? "";
  /** Sets (or, empty, drops) connection parameters: SASL and TLS live there. */
  const setP = (ps: Record<string, string | undefined>) => {
    setE((x) => {
      const q = new URLSearchParams(x.params ?? "");
      for (const [k, v] of Object.entries(ps)) { if (v) q.set(k, v); else q.delete(k); }
      return { ...x, params: q.toString() || undefined };
    });
    setTest(undefined);
  };
  const entry = () => ({ ...e, kind: "broker" as const, port: e.port || undefined });
  const change = () => (pw !== undefined ? { password: pw } : {});
  const runTest = async () => {
    setTest({ busy: true });
    try {
      const i = await api.brokerTest({ entry: entry(), change: change() });
      const n = i.nodes.length;
      setTest({ ok: `${d.label}${i.version ? " " + i.version : ""}${i.cluster ? " · cluster " + i.cluster : ""} · ${n} ${d.v === "nats" ? "server" : "broker"}${n === 1 ? "" : "s"}${n ? ": " + i.nodes.map((b) => `${b.host}:${b.port}`).join(", ") : ""}${d.v === "nats" ? (i.jetstream ? " · JetStream" : " · no JetStream") : ""}${d.v === "rabbitmq" ? (i.management ? ` · management API at ${i.management}` : ` · the management API doesn't answer: ${i.managementError ?? ""}`) : ""}` });
    } catch (x) { setTest({ err: errMsg(x) }); }
  };
  const save = async () => {
    setBusy(true); setErr(undefined);
    try {
      // Only a change to where or how it connects reconnects (a new name doesn't).
      const moved = pw !== undefined || (["driver", "host", "port", "user", "params"] as const).some((k) => String(draft[k] ?? "") !== String(entry()[k] ?? ""));
      const s = await useVault.getState().save(entry(), change());
      if (draft.id && moved) await useBrokers.getState().disconnect(s.id); // the next use connects as saved
      done(`${draft.id ? "Saved" : "Added"} ${s.name}`);
      onClose();
      useDB.getState().openBroker(s.id);
    } catch (x) { setErr(errMsg(x)); } finally { setBusy(false); }
  };

  if (picking) return (
    <Dialog wide plain title="New connection" sub="Which message broker? The next step asks only what that one needs." onClose={onClose}
      foot={<button type="button" className="btn" onClick={onClose}>Cancel</button>}>
      <div className="dbx-picks">
        {BROKERS.map((b) => (
          <button type="button" key={b.v} className="dbx-pick" disabled={!b.ready} onClick={() => { set({ driver: asDriver(b.v), host: e.host || "localhost" }); setPicking(false); }}>
            <BrokerBadge d={b.v} />
            <span className="dbx-pick-t"><b>{b.label}</b><span className="faint">{b.blurb}</span></span>
          </button>
        ))}
      </div>
    </Dialog>
  );

  const sasl = pv("sasl") || (e.user ? "plain" : "");
  const tls = pv("tls") === "true";
  const nats = d.v === "nats", rabbit = d.v === "rabbitmq", kafka = !nats && !rabbit;
  const firstHost = (e.host || "localhost").split(",")[0].trim().split(":")[0] || "localhost";
  const natsAuth = pv("auth") || (e.user ? "user" : "");
  /** A file the connection reads (a .creds file, an NKey seed, a CA), as a parameter. */
  const filePick = (k: string, label: string, ph: string) => (
    <label className="f"><span className="vault-lbl">{label}</span>
      <div className="dbx-row">
        <input className="input mono grow" value={pv(k)} placeholder={isWebRuntime() ? "the file's path on the server" : ph} spellCheck={false} onChange={(x) => setP({ [k]: x.target.value || undefined })} />
        {!isWebRuntime() && <button type="button" className="btn sm" onClick={() => void api.dbPickFile().then((p) => { if (p) setP({ [k]: p }); }, () => undefined)}>Choose…</button>}
      </div>
      {isWebRuntime() && <span className="hint">A path on the server running Melaio Database — not a file on this Mac.</span>}
    </label>
  );
  return (
    <Dialog title={draft.id ? `Edit ${draft.name}` : `New ${d.label} connection`} onClose={onClose} onSubmit={() => void save()}
      sub={!draft.id && <button type="button" className="btn ghost xs" onClick={() => setPicking(true)}>← Another broker</button>}
      foot={<>
        {draft.id && <DeleteButton what={draft.name ?? "this connection"} note="its password goes too" onDelete={() => { closeBroker(draft.id!); void useVault.getState().remove(draft.id!); onClose(); }} />}
        <button type="button" className="btn" disabled={test?.busy} onClick={() => void runTest()}>{test?.busy ? "Testing…" : "Test connection"}</button>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn primary" disabled={busy}>{busy ? "Saving…" : "Save"}</button>
      </>}>
      <label className="f"><span className="vault-lbl">Name</span><input className="input" autoFocus value={e.name ?? ""} placeholder={`Staging ${d.label}`} onChange={(x) => set({ name: x.target.value })} /></label>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">{kafka ? "Bootstrap servers" : rabbit ? "Hosts" : "Servers"}</span><input className="input mono" value={e.host ?? ""} placeholder={nats ? "localhost — or nats1:4222,nats2:4222" : rabbit ? "localhost — or rabbit1,rabbit2 (tried in turn)" : "localhost — or broker1:9092,broker2:9092"} spellCheck={false} onChange={(x) => set({ host: x.target.value })} /></label>
        <label className="f dbx-port"><span className="vault-lbl">Port</span><input className="input mono" inputMode="numeric" value={e.port ?? ""} placeholder={String(d.port)} onChange={(x) => set({ port: Number(x.target.value.replace(/\D/g, "")) || undefined })} /></label>
      </div>
      <div className="hint">Several {nats ? "servers" : "brokers"}: host:port, comma-separated; the port is for the ones written without one.</div>
      {nats && <>
        <label className="f"><span className="vault-lbl">Authentication</span>
          <Select value={natsAuth} onChange={(v) => {
            setP({ auth: v || undefined, creds: v === "creds" ? pv("creds") || undefined : undefined, nkey: v === "nkey" ? pv("nkey") || undefined : undefined });
            if (v !== "user") set({ user: undefined });
            if (v !== "user" && v !== "token") setPw(draft.hasPassword ? "" : undefined);
          }} options={[
            { value: "", label: "None" },
            { value: "user", label: "Username and password" },
            { value: "token", label: "Token" },
            { value: "creds", label: "Credentials file (.creds)" },
            { value: "nkey", label: "NKey seed file" },
          ]} />
        </label>
        {natsAuth === "user" && <>
          <label className="f"><span className="vault-lbl">Username</span><input className="input mono" value={e.user ?? ""} spellCheck={false} autoComplete="off" onChange={(x) => set({ user: x.target.value || undefined })} /></label>
          <SecretInput label="Password" has={draft.hasPassword} value={pw} onChange={(v) => { setPw(v); setTest(undefined); }} reveal={draft.id ? { id: draft.id, field: "password" } : undefined} />
        </>}
        {natsAuth === "token" && <SecretInput label="Token" has={draft.hasPassword} value={pw} onChange={(v) => { setPw(v); setTest(undefined); }} reveal={draft.id ? { id: draft.id, field: "password" } : undefined} />}
        {natsAuth === "creds" && filePick("creds", "Credentials file", "~/.nkeys/creds/operator/account/user.creds")}
        {natsAuth === "nkey" && filePick("nkey", "NKey seed file", "~/.nkeys/user.nk")}
      </>}
      {rabbit && <>
        <label className="f"><span className="vault-lbl">Virtual host</span><input className="input mono" value={e.database ?? ""} placeholder="/" spellCheck={false} onChange={(x) => set({ database: x.target.value || undefined })} /></label>
        <label className="f"><span className="vault-lbl">Username</span><input className="input mono" value={e.user ?? ""} placeholder="guest" spellCheck={false} autoComplete="off" onChange={(x) => set({ user: x.target.value || undefined })} /></label>
        <SecretInput label="Password" has={draft.hasPassword} value={pw} onChange={(v) => { setPw(v); setTest(undefined); }} reveal={draft.id ? { id: draft.id, field: "password" } : undefined} />
        <label className="f"><span className="vault-lbl">Management API (optional)</span><input className="input mono" value={pv("api")} placeholder={`${tls ? "https" : "http"}://${firstHost}:${pv("apiPort") || (tls ? 15671 : 15672)}`} spellCheck={false} onChange={(x) => setP({ api: x.target.value || undefined })} /></label>
        <div className="hint">Queues, exchanges and connections come from the rabbitmq_management plugin's HTTP API (the user needs the management tag); publishing and live tails go over AMQP. No username: guest / guest.</div>
      </>}
      {kafka && <label className="f"><span className="vault-lbl">Authentication (SASL)</span>
        <Select value={sasl} onChange={(v) => {
          setP({ sasl: v || undefined });
          if (!v) { set({ user: undefined }); setPw(draft.hasPassword ? "" : undefined); }
        }} options={SASL.map(([v, l]) => ({ value: v, label: l }))} />
      </label>}
      {kafka && sasl && <>
        <label className="f"><span className="vault-lbl">Username</span><input className="input mono" value={e.user ?? ""} spellCheck={false} autoComplete="off" onChange={(x) => set({ user: x.target.value || undefined })} /></label>
        <SecretInput label="Password" has={draft.hasPassword} value={pw} onChange={(v) => { setPw(v); setTest(undefined); }} reveal={draft.id ? { id: draft.id, field: "password" } : undefined} />
      </>}
      <label className="dbx-check"><input type="checkbox" checked={tls} onChange={(x) => setP(x.target.checked ? { tls: "true" } : { tls: undefined, insecure: undefined, servername: undefined })} /><span>TLS</span></label>
      {tls && <>
        <label className="dbx-check"><input type="checkbox" checked={pv("insecure") === "true"} onChange={(x) => setP({ insecure: x.target.checked ? "true" : undefined })} /><span>Don't check the certificate (self-signed — for testing only)</span></label>
        <label className="f"><span className="vault-lbl">Server name (optional)</span><input className="input mono" value={pv("servername")} placeholder={nats ? "each server's own name" : "each broker's own name"} spellCheck={false} onChange={(x) => setP({ servername: x.target.value || undefined })} /></label>
        {nats && filePick("ca", "CA certificate (optional)", "the system's CAs — or /path/to/ca.pem")}
      </>}
      <label className="f"><span className="vault-lbl">All parameters</span><input className="input mono" value={e.params ?? ""} spellCheck={false} placeholder={nats ? "tls=true&auth=creds&creds=~/user.creds" : rabbit ? "tls=true&apiPort=15672" : "tls=true&sasl=scram-sha-512"} onChange={(x) => set({ params: x.target.value || undefined })} /></label>
      {test?.ok && <>
        <div className="dbx-ok"><Icon name="checkCircle" size={13} /><span>Connected — {test.ok}</span></div>
        {kafka && <div className="hint">Those are the addresses Kafka hands out (advertised.listeners): this Mac has to reach each of them, not only the bootstrap servers.</div>}
      </>}
      <ErrLine err={test?.err ?? err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- Kafka

const PAGES: { v: BrokerPage; label: string; icon: string; title: string }[] = [
  { v: "topics", label: "Topics", icon: "rows", title: "Topics, their partitions and configs" },
  { v: "groups", label: "Consumer groups", icon: "users", title: "Consumer groups, their lag and members; reset offsets" },
  { v: "messages", label: "Messages", icon: "message", title: "The messages in a topic — the newest, from the start, an offset or a time" },
  { v: "publish", label: "Publish", icon: "send", title: "Send a message to a topic" },
  { v: "live", label: "Live", icon: "activity", title: "What arrives on topics, as it arrives" },
  { v: "cluster", label: "Cluster", icon: "server", title: "The brokers and the controller" },
];

function KafkaWorkspace({ conn }: { conn: VaultEntry }) {
  const stored = useBrokers((b) => b.pages[conn.id]);
  const page = PAGES.some((p) => p.v === stored) ? stored! : "topics";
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
        {info && <span className="faint rds-ver">Kafka{info.cluster ? " · " + info.cluster : ""} · {info.nodes.length} broker{info.nodes.length === 1 ? "" : "s"}</span>}
      </div>
      {page === "topics" && <Topics conn={conn.id} />}
      {page === "groups" && <Groups conn={conn.id} />}
      {page === "messages" && <Messages conn={conn.id} />}
      {page === "publish" && <Publish conn={conn.id} />}
      {page === "live" && <Live conn={conn.id} />}
      {page === "cluster" && info && <Cluster nodes={info.nodes} />}
    </div>
  );
}

/** A change to a topic, asked for first; true when it was made. */
async function topicAction(conn: string, name: string, act: "partitions" | "purge" | "delete", x: number, y: number): Promise<boolean> {
  try {
    if (act === "partitions") {
      const n = Math.floor(Number((await askText(x, y, `Partitions to add to ${name} — Kafka never takes any away, and keys may then land elsewhere`, "1"))?.trim()));
      if (!n || n < 1) return false;
      await api.kafkaAddPartitions(conn, name, n);
      done(`Added ${n} partition${n === 1 ? "" : "s"} to ${name}`);
      return true;
    }
    const what = act === "purge" ? "empty it — every message in it goes" : "delete it";
    if ((await askText(x, y, `Type ${name} to ${what}`, name))?.trim() !== name) return false;
    if (act === "purge") { await api.kafkaPurgeTopic(conn, name); done(`Emptied ${name}`); }
    else { await api.kafkaDeleteTopic(conn, name); done(`Deleted ${name}`); }
    return true;
  } catch (e) { fail(e); return false; }
}

function Topics({ conn }: { conn: string }) {
  const [list, setList] = useState<KafkaTopic[]>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [internal, setInternal] = useState(false);
  const [sel, setSel] = useState<string>();
  const [creating, setCreating] = useState(false);
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    setErr(undefined);
    api.kafkaTopics(conn, c.signal).then(setList, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, tick]);
  const shown = useMemo(() => {
    const n = q.trim().toLowerCase();
    return (list ?? []).filter((t) => (internal || !t.internal) && (!n || t.name.toLowerCase().includes(n)));
  }, [list, q, internal]);
  const hidden = (list ?? []).filter((t) => t.internal).length;
  const menu = (name: string, x: number, y: number) => openMenu(x, y, [
    { label: "Details", icon: "info", run: () => setSel(name) },
    { label: "Read messages", icon: "message", run: () => openTopic(conn, name, "messages") },
    { label: "Publish…", icon: "send", run: () => openTopic(conn, name, "publish") },
    { label: "Tail live", icon: "activity", run: () => openTopic(conn, name, "live") },
    { label: "Copy name", icon: "copy", run: () => void copyText(name, "the topic name") },
    "-",
    { label: "Add partitions…", icon: "plus", run: () => void topicAction(conn, name, "partitions", x, y).then((ok) => { if (ok) reload(); }) },
    { label: "Empty the topic…", icon: "eraser", run: () => void topicAction(conn, name, "purge", x, y).then((ok) => { if (ok) reload(); }) },
    { label: "Delete topic…", icon: "trash", danger: true, run: () => void topicAction(conn, name, "delete", x, y).then((ok) => { if (ok) { if (sel === name) setSel(undefined); reload(); } }) },
  ]);
  return (
    <div className="rds-page">
      <div className="bk-bar">
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter topics…" />
        {hidden > 0 && <label className="dbx-check"><input type="checkbox" checked={internal} onChange={(x) => setInternal(x.target.checked)} /><span>Internal ({hidden})</span></label>}
        <span className="faint bk-count">{list ? `${shown.length} of ${list.length}` : ""}</span>
        <span className="spacer" />
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
        <button className="btn sm primary" onClick={() => setCreating(true)}><Icon name="plus" size={12} />New topic</button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {!list && !err && <div className="dbx-empty"><span className="spinner" /></div>}
          {list && shown.length > 0 && (
            <table className="bk-tbl">
              <thead><tr><th>Topic</th><th className="n">Partitions</th><th className="n">Replicas</th><th className="n">Messages</th></tr></thead>
              <tbody>
                {shown.map((t) => (
                  <tr key={t.name} className={sel === t.name ? "sel" : ""} onClick={() => setSel(t.name)} onContextMenu={(x) => { x.preventDefault(); menu(t.name, x.clientX, x.clientY); }}>
                    <td className="mono ellipsis" title={t.error ?? t.name}>{t.error && <span className="bk-warn"><Icon name="alert" size={11} /> </span>}{t.name}{t.internal && <span className="chip sm">internal</span>}</td>
                    <td className="n">{t.partitions}</td>
                    <td className="n">{t.replicas}</td>
                    <td className="n">{fmtN(t.messages)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {list && !shown.length && <div className="dbx-empty">{list.length ? "No topic matches." : "No topics yet — make one with New topic."}</div>}
        </div>
        {sel && <TopicPanel key={sel + "|" + tick} conn={conn} name={sel} onClose={() => setSel(undefined)} onChanged={(gone) => { if (gone) setSel(undefined); reload(); }} />}
      </div>
      {creating && <CreateTopic conn={conn} onClose={() => setCreating(false)} onDone={(name) => { setCreating(false); setSel(name); reload(); }} />}
    </div>
  );
}

function TopicPanel({ conn, name, onClose, onChanged }: { conn: string; name: string; onClose(): void; onChanged(gone?: boolean): void }) {
  const [info, setInfo] = useState<KafkaTopicInfo>();
  const [err, setErr] = useState<string>();
  const [tab, setTab] = useState<"partitions" | "configs">("partitions");
  const [onlySet, setOnlySet] = useState(true);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const c = new AbortController();
    setErr(undefined);
    api.kafkaTopic(conn, name, c.signal).then(setInfo, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, name, tick]);
  const act = (a: "partitions" | "purge" | "delete") => (x: React.MouseEvent) => void topicAction(conn, name, a, x.clientX, x.clientY).then((ok) => { if (ok) onChanged(a === "delete"); });
  const editConfig = async (c: KafkaTopicConfig, x: number, y: number) => {
    const v = await askText(x, y, `${c.name} on ${name}`, c.value, c.sensitive ? "" : c.value);
    if (v === undefined || v === c.value) return;
    try { await api.kafkaSetTopicConfig(conn, name, c.name, v); done(`Set ${c.name}`); setTick((n) => n + 1); } catch (e) { fail(e); }
  };
  const resetConfig = async (c: KafkaTopicConfig) => {
    try { await api.kafkaSetTopicConfig(conn, name, c.name, null); done(`${c.name} is back to the default`); setTick((n) => n + 1); } catch (e) { fail(e); }
  };
  const configMenu = (c: KafkaTopicConfig, x: number, y: number) => openMenu(x, y, [
    { label: "Edit…", icon: "edit", run: () => void editConfig(c, x, y) },
    { label: "Copy value", icon: "copy", disabled: c.sensitive, run: () => void copyText(c.value, c.name) },
    ...(c.set ? ["-" as const, { label: "Back to the default", icon: "refresh", run: () => void resetConfig(c) }] : []),
  ]);
  const under = (info?.partitions ?? []).filter((p) => p.isr.length < p.replicas.length).length;
  const cfgs = (info?.configs ?? []).filter((c) => !onlySet || c.set);
  return (
    <div className="bk-panel">
      <div className="bk-ph">
        <Icon name="rows" size={13} />
        <b className="mono ellipsis grow" title={name}>{name}</b>
        <button className="btn ghost xs icon" title="Copy name" onClick={() => void copyText(name, "the topic name")}><Icon name="copy" size={12} /></button>
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      {info && (
        <dl className="kv bk-kv">
          <dt>Messages</dt><dd>{fmtN(info.topic.messages)}</dd>
          <dt>Partitions</dt><dd>{info.topic.partitions} · replication factor {info.topic.replicas}</dd>
          {under > 0 && <><dt>Under-replicated</dt><dd className="bk-warn">{under} partition{under === 1 ? "" : "s"} with fewer in-sync replicas than replicas</dd></>}
        </dl>
      )}
      <div className="bk-acts">
        <button className="btn sm" onClick={() => openTopic(conn, name, "messages")}><Icon name="message" size={12} />Messages</button>
        <button className="btn sm" onClick={() => openTopic(conn, name, "publish")}><Icon name="send" size={12} />Publish</button>
        <button className="btn sm" onClick={act("partitions")}><Icon name="plus" size={12} />Add partitions</button>
        <button className="btn sm" onClick={act("purge")}><Icon name="eraser" size={12} />Empty</button>
        <button className="btn sm danger" onClick={act("delete")}><Icon name="trash" size={12} />Delete</button>
      </div>
      <div className="dbx-ctabs">
        <button type="button" className={"dbx-ctab" + (tab === "partitions" ? " on" : "")} onClick={() => setTab("partitions")}>Partitions</button>
        <button type="button" className={"dbx-ctab" + (tab === "configs" ? " on" : "")} onClick={() => setTab("configs")}>Configs</button>
      </div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!info && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {info && tab === "partitions" && (
        <div className="bk-pbody">
          <table className="bk-tbl">
            <thead><tr><th className="n">#</th><th className="n">Leader</th><th>Replicas</th><th>In sync</th><th className="n">Start</th><th className="n">End</th><th className="n">Messages</th></tr></thead>
            <tbody>
              {info.partitions.map((p) => (
                <tr key={p.id} title={p.error}>
                  <td className="n">{p.id}</td>
                  <td className="n">{p.leader < 0 ? <span className="bk-warn">none</span> : p.leader}</td>
                  <td className="mono">{p.replicas.join(", ")}</td>
                  <td className={"mono" + (p.isr.length < p.replicas.length ? " bk-warn" : "")}>{p.isr.join(", ")}</td>
                  <td className="n">{fmtN(p.start)}</td>
                  <td className="n">{fmtN(p.end)}</td>
                  <td className="n">{p.start >= 0 && p.end >= p.start ? fmtN(p.end - p.start) : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {info && tab === "configs" && (
        <div className="bk-pbody">
          <label className="dbx-check bk-opt"><input type="checkbox" checked={onlySet} onChange={(x) => setOnlySet(x.target.checked)} /><span>Only the ones set on this topic</span></label>
          {cfgs.length ? (
            <table className="bk-tbl">
              <thead><tr><th>Config</th><th>Value</th></tr></thead>
              <tbody>
                {cfgs.map((c) => (
                  <tr key={c.name} className={c.set ? "set" : ""} title={c.set ? "Set on this topic — right-click to go back to the default" : "The broker's default — click to set it on this topic"}
                    onClick={(x) => void editConfig(c, x.clientX, x.clientY)} onContextMenu={(x) => { x.preventDefault(); configMenu(c, x.clientX, x.clientY); }}>
                    <td className="mono ellipsis">{c.name}</td>
                    <td className="mono ellipsis">{c.sensitive ? "••••••" : c.value}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <div className="dbx-empty">Nothing is set on this topic — it takes the broker's defaults.</div>}
        </div>
      )}
    </div>
  );
}

const CLEANUP: [string, string][] = [["", "The cluster's default"], ["delete", "Delete old messages"], ["compact", "Compact — keep the last message per key"], ["compact,delete", "Compact and delete"]];
const RETENTION: [string, string][] = [["", "The cluster's default"], ["3600000", "1 hour"], ["86400000", "1 day"], ["604800000", "7 days"], ["2592000000", "30 days"], ["-1", "Forever"]];

function CreateTopic({ conn, onClose, onDone }: { conn: string; onClose(): void; onDone(name: string): void }) {
  const [name, setName] = useState("");
  const [parts, setParts] = useState("");
  const [repl, setRepl] = useState("");
  const [cleanup, setCleanup] = useState("");
  const [retention, setRetention] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const num = (s: string) => s.replace(/\D/g, "");
  const save = async () => {
    const n = name.trim();
    if (!n) return;
    setBusy(true); setErr(undefined);
    const configs: Record<string, string> = {};
    if (cleanup) configs["cleanup.policy"] = cleanup;
    if (retention) configs["retention.ms"] = retention;
    try {
      await api.kafkaCreateTopic(conn, { name: n, partitions: Number(parts) || 0, replicas: Number(repl) || 0, configs });
      done(`Created ${n}`);
      onDone(n);
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain title="New topic" onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !name.trim()}>{busy ? "Creating…" : "Create"}</button></>}>
      <label className="f"><span className="vault-lbl">Name</span><input className="input mono" autoFocus value={name} placeholder="orders.created" spellCheck={false} onChange={(x) => setName(x.target.value)} /></label>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Partitions</span><input className="input mono" inputMode="numeric" value={parts} placeholder="the cluster's default" onChange={(x) => setParts(num(x.target.value))} /></label>
        <label className="f grow"><span className="vault-lbl">Replication factor</span><input className="input mono" inputMode="numeric" value={repl} placeholder="the cluster's default" onChange={(x) => setRepl(num(x.target.value))} /></label>
      </div>
      <label className="f"><span className="vault-lbl">Cleanup</span>
        <Select value={cleanup} onChange={setCleanup} options={CLEANUP.map(([v, l]) => ({ value: v, label: l }))} />
      </label>
      <label className="f"><span className="vault-lbl">Keep messages for</span>
        <Select value={retention} onChange={setRetention} options={RETENTION.map(([v, l]) => ({ value: v, label: l }))} />
      </label>
      <div className="hint">Other configs can be set on the topic's Configs tab once it's made.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

function Cluster({ nodes }: { nodes: BrokerNode[] }) {
  return (
    <div className="rds-page bk-scroll">
      <table className="bk-tbl">
        <thead><tr><th>ID</th><th>Host</th><th className="n">Port</th><th>Rack</th><th /></tr></thead>
        <tbody>
          {nodes.map((n) => (
            <tr key={n.id}>
              <td className="mono">{n.id}</td>
              <td className="mono">{n.host}</td>
              <td className="n">{n.port}</td>
              <td>{n.rack ?? ""}</td>
              <td>{n.controller && <span className="chip sm brand">controller</span>}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="hint bk-note">These are the addresses Kafka hands out (advertised.listeners): this Mac has to reach each of them, not only the bootstrap servers.</div>
    </div>
  );
}
