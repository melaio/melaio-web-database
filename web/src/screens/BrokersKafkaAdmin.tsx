// SCR-KAFKA-CLUSTER — a Kafka connection's cluster (US-P111.5.1): version,
// controller, brokers, topics and partitions, the partitions that aren't
// healthy (each a link to its topic); a broker's configs by source (its
// dynamic ones set or deleted), log dirs and topics by size. Also the topic
// page's admin: configs edited together, the replication factor and moving
// partitions (with progress and cancel), preferred leaders, clone, recreate,
// a markdown note, and throughput charts when the connection names a
// Prometheus.
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Icon } from "../components/Icon";
import { PanelEdge } from "../components/PanelEdge";
import { askText, openMenu } from "../lib/menu";
import { api, errMsg, isCancelled } from "../lib/ipc";
import type { KafkaBrokerConfig, KafkaBrokerDetail, KafkaClusterBroker, KafkaClusterInfo, KafkaMetric, KafkaMetricSeries, KafkaMetricsRes, KafkaPartitionMove, KafkaReassignment, KafkaTopicConfig, KafkaTopicInfo } from "../lib/types";
import { useApp } from "../store/shell";
import { copyText } from "../store/conns";
import { useBrokers } from "../store/brokers";
import { Dialog, ErrLine } from "./ssh/parts";

const fail = (e: unknown) => useApp.getState().fail(e);
const done = (msg: string) => useApp.getState().notify(msg);
const plural = (n: number, w: string) => `${n} ${w}${n === 1 ? "" : "s"}`;
/** Dev builds carry the screen's ID in the DOM (AGENTS.md). */
const screenAttrs = import.meta.env.DEV ? { "data-screen-id": "SCR-KAFKA-CLUSTER" } : {};
/** Where a topic's note is kept, said under its editor. */
const NOTE_KEPT = "Kept on the server, by connection and topic: everyone who can open this connection reads it.";

/** Bytes as KB, MB, GB… ("—": unknown). */
export function fmtBytes(n?: number): string {
  if (n === undefined || n < 0) return "—";
  const u = ["B", "KB", "MB", "GB", "TB", "PB"];
  let i = 0, v = n;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return `${i ? v.toFixed(v < 10 ? 1 : 0) : Math.round(v)} ${u[i]}`;
}

// ---------------------------------------------------------------- a link to a topic

const focus = new Map<string, string>();
/** Opens a topic's details on the Topics page (from the cluster's problems or a broker's topics). */
export function showTopic(conn: string, topic: string) {
  focus.set(conn, topic);
  useBrokers.getState().setPage(conn, "topics");
}
/** The topic showTopic asked the Topics page to open, once. */
export function takeTopicFocus(conn: string): string | undefined {
  const t = focus.get(conn);
  focus.delete(conn);
  return t;
}

// ---------------------------------------------------------------- the cluster

const KIND_LABEL: Record<string, string> = { "no-leader": "no leader", offline: "offline replica", "under-replicated": "under-replicated" };

export function ClusterPage({ conn }: { conn: string }) {
  const [info, setInfo] = useState<KafkaClusterInfo>();
  const [err, setErr] = useState<string>();
  const [sel, setSel] = useState<number>();
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const c = new AbortController();
    setErr(undefined);
    api.kafkaCluster(conn, c.signal).then(setInfo, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, tick]);
  const bad = info ? [[info.noLeader, "without a leader"], [info.offline, "with an offline replica"], [info.underReplicated, "under-replicated"]].filter(([n]) => (n as number) > 0) : [];
  return (
    <div className="rds-page" {...screenAttrs}>
      <div className="bk-bar">
        <b>Cluster</b>
        <span className="spacer" />
        <button className="btn sm ghost icon" title="Refresh" onClick={() => setTick((n) => n + 1)}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {!info && !err && <div className="dbx-empty"><span className="spinner" /></div>}
          {info && (
            <>
              <dl className="kv bk-kv">
                <dt>Version</dt><dd>{info.version || "—"}</dd>
                {info.cluster && <><dt>Cluster ID</dt><dd className="mono">{info.cluster}</dd></>}
                <dt>Controller</dt><dd>{info.controller < 0 ? "—" : `broker ${info.controller}`}</dd>
                <dt>Brokers</dt><dd>{info.brokers.length}</dd>
                <dt>Topics</dt><dd>{info.topics.toLocaleString()}</dd>
                <dt>Partitions</dt><dd>{info.partitions.toLocaleString()}</dd>
                <dt>Health</dt>
                <dd className={bad.length ? "bk-warn" : ""}>{bad.length ? <><Icon name="alert" size={11} /> {bad.map(([n, w]) => `${plural(n as number, "partition")} ${w}`).join(" · ")}</> : "Every partition has a leader and all its replicas in sync"}</dd>
              </dl>
              {info.problems.length > 0 && (
                <table className="bk-tbl kc-problems">
                  <thead><tr><th>Topic</th><th className="n">Partition</th><th className="n">Leader</th><th>Replicas</th><th>In sync</th><th>Problem</th></tr></thead>
                  <tbody>
                    {info.problems.map((p) => (
                      <tr key={p.topic + "/" + p.partition} title={`Open ${p.topic}`} onClick={() => showTopic(conn, p.topic)}>
                        <td className="mono ellipsis"><span className="kc-link">{p.topic}</span></td>
                        <td className="n">{p.partition}</td>
                        <td className="n">{p.leader < 0 ? <span className="bk-warn">none</span> : p.leader}</td>
                        <td className="mono">{p.replicas.join(", ")}</td>
                        <td className="mono bk-warn">{p.isr.join(", ") || "none"}</td>
                        <td>{p.kinds.map((k) => <span key={k} className="chip sm kc-bad"><Icon name="alert" size={10} /> {KIND_LABEL[k] ?? k}</span>)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
              <table className="bk-tbl">
                <thead><tr><th>ID</th><th>Host</th><th className="n">Port</th><th>Rack</th><th>Version</th><th className="n">Replicas</th><th className="n">Leads</th><th /></tr></thead>
                <tbody>
                  {info.brokers.map((b) => (
                    <tr key={b.id} className={sel === b.id ? "sel" : ""} title="Its configs, log dirs and topics" onClick={() => setSel(b.id)}>
                      <td className="mono">{b.id}</td>
                      <td className="mono">{b.host}</td>
                      <td className="n">{b.port}</td>
                      <td>{b.rack ?? ""}</td>
                      <td>{b.version ?? ""}</td>
                      <td className="n">{b.replicas.toLocaleString()}</td>
                      <td className="n">{b.leaders.toLocaleString()}</td>
                      <td>{b.controller && <span className="chip sm brand">controller</span>}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <div className="hint bk-note">These are the addresses Kafka hands out (advertised.listeners): the server has to reach each of them, not only the bootstrap servers. A broker that is down isn't listed.</div>
              <Metrics conn={conn} />
            </>
          )}
        </div>
        {sel !== undefined && <BrokerPanel key={sel} conn={conn} id={sel} onClose={() => setSel(undefined)} />}
      </div>
    </div>
  );
}

const SOURCE_LABEL: Record<string, string> = { dynamic: "dynamic", "dynamic-default": "dynamic, all brokers", static: "static", default: "default" };

function BrokerPanel({ conn, id, onClose }: { conn: string; id: number; onClose(): void }) {
  const [info, setInfo] = useState<KafkaBrokerDetail>();
  const [err, setErr] = useState<string>();
  const [tab, setTab] = useState<"configs" | "disk">("configs");
  const [only, setOnly] = useState(true);
  const [q, setQ] = useState("");
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    setErr(undefined);
    api.kafkaBroker(conn, id, c.signal).then(setInfo, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, id, tick]);
  const set = async (c: KafkaBrokerConfig, x: number, y: number) => {
    const v = await askText(x, y, `${c.name} on broker ${id} — a dynamic value, kept until it's deleted`, c.value, c.sensitive ? "" : c.value);
    if (v === undefined || v === c.value) return;
    try { await api.kafkaSetBrokerConfig(conn, id, c.name, v); done(`Set ${c.name} on broker ${id}`); reload(); } catch (e) { fail(e); }
  };
  const del = async (c: KafkaBrokerConfig) => {
    try { await api.kafkaSetBrokerConfig(conn, id, c.name, null); done(`${c.name} on broker ${id} is back to ${c.default ? c.default : "its static or default value"}`); reload(); } catch (e) { fail(e); }
  };
  const menu = (c: KafkaBrokerConfig, x: number, y: number) => openMenu(x, y, [
    { label: "Set a dynamic value…", icon: "edit", run: () => void set(c, x, y) },
    { label: "Copy value", icon: "copy", disabled: c.sensitive, run: () => void copyText(c.value, c.name) },
    ...(c.source === "dynamic" ? ["-" as const, { label: "Delete the dynamic value", icon: "trash", run: () => void del(c) }] : []),
  ]);
  const cfgs = useMemo(() => {
    const n = q.trim().toLowerCase();
    return (info?.configs ?? []).filter((c) => (!only || c.source !== "default") && (!n || c.name.includes(n)));
  }, [info, only, q]);
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="server" size={13} />
        <b className="grow">Broker {id}</b>
        <button className="btn ghost xs icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      <div className="dbx-ctabs">
        <button type="button" className={"dbx-ctab" + (tab === "configs" ? " on" : "")} onClick={() => setTab("configs")}>Configs</button>
        <button type="button" className={"dbx-ctab" + (tab === "disk" ? " on" : "")} onClick={() => setTab("disk")}>Log dirs</button>
      </div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!info && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {info && tab === "configs" && (
        <div className="bk-pbody">
          <div className="bk-bar">
            <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter configs…" />
            <label className="dbx-check"><input type="checkbox" checked={only} onChange={(x) => setOnly(x.target.checked)} /><span>Not at the default</span></label>
          </div>
          <table className="bk-tbl">
            <thead><tr><th>Config</th><th>Value</th><th>Source</th></tr></thead>
            <tbody>
              {cfgs.map((c, i) => (
                <tr key={c.name + "/" + i} className={c.source === "dynamic" ? "set" : ""} title={c.source === "dynamic" ? `Set on this broker${c.default ? " — deleted, it goes back to " + c.default : ""}. Right-click to delete it.` : "Click to set a dynamic value on this broker"}
                  onClick={(x) => void set(c, x.clientX, x.clientY)} onContextMenu={(x) => { x.preventDefault(); menu(c, x.clientX, x.clientY); }}>
                  <td className="mono ellipsis">{c.name}</td>
                  <td className="mono ellipsis">{c.sensitive ? "••••••" : c.value}</td>
                  <td><span className={"chip sm" + (c.source === "dynamic" ? " brand" : "")}>{SOURCE_LABEL[c.source] ?? c.source}</span></td>
                </tr>
              ))}
            </tbody>
          </table>
          {!cfgs.length && <div className="dbx-empty">No config matches.</div>}
        </div>
      )}
      {info && tab === "disk" && (
        <div className="bk-pbody">
          {info.dirsError && <div className="bk-note"><ErrLine err={info.dirsError} /></div>}
          {info.dirs.length > 0 && (
            <table className="bk-tbl">
              <thead><tr><th>Log dir</th><th className="n">Data</th><th className="n">Volume free</th></tr></thead>
              <tbody>
                {info.dirs.map((d) => (
                  <tr key={d.dir} title={d.error}>
                    <td className="mono ellipsis">{d.error && <span className="bk-warn"><Icon name="alert" size={11} /> </span>}{d.dir}</td>
                    <td className="n">{fmtBytes(d.size)}</td>
                    <td className="n">{d.total > 0 ? `${fmtBytes(d.usable)} of ${fmtBytes(d.total)}` : "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {info.topics.length > 0 && (
            <table className="bk-tbl">
              <thead><tr><th>Topic on this broker</th><th className="n">Size</th><th className="n">Replicas</th></tr></thead>
              <tbody>
                {info.topics.map((t) => (
                  <tr key={t.topic} title={`Open ${t.topic}`} onClick={() => showTopic(conn, t.topic)}>
                    <td className="mono ellipsis"><span className="kc-link">{t.topic}</span></td>
                    <td className="n">{fmtBytes(t.size)}</td>
                    <td className="n">{t.partitions}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- a topic's configs, saved together

const KINDS: [string, RegExp][] = [
  ["Retention and cleanup", /^(retention\.|delete\.|cleanup\.|min\.compaction|max\.compaction|min\.cleanable|file\.delete|local\.retention|remote\.)/],
  ["Messages", /^(max\.message|message\.|compression\.)/],
  ["Replication", /^(min\.insync|unclean\.|leader\.replication|follower\.replication)/],
  ["Segments and index", /^(segment\.|index\.|flush\.|preallocate)/],
];
const kindOf = (name: string) => KINDS.find(([, re]) => re.test(name))?.[0] ?? "Other";
const KIND_ORDER = [...KINDS.map(([k]) => k), "Other"];

/** The Configs tab: values edited in place, grouped by kind, the ones set on the topic marked, all saved in one call. */
export function TopicConfigs({ conn, topic, configs, onSaved }: { conn: string; topic: string; configs: KafkaTopicConfig[]; onSaved(): void }) {
  const [draft, setDraft] = useState<Record<string, string | null>>({});
  const [onlySet, setOnlySet] = useState(true);
  const [q, setQ] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const groups = useMemo(() => {
    const byName = new Map(configs.map((c) => [c.name, c]));
    const n = q.trim().toLowerCase();
    const out = new Map<string, KafkaTopicConfig[]>();
    for (const c of byName.values()) {
      if ((onlySet && !c.set && !(c.name in draft)) || (n && !c.name.includes(n))) continue;
      const k = kindOf(c.name);
      out.set(k, [...(out.get(k) ?? []), c]);
    }
    return KIND_ORDER.filter((k) => out.has(k)).map((k) => [k, out.get(k)!.sort((a, b) => a.name.localeCompare(b.name))] as const);
  }, [configs, onlySet, q, draft]);
  const changes = Object.keys(draft).length;
  const undo = (name: string) => setDraft((d) => { const rest = { ...d }; delete rest[name]; return rest; });
  /** A value typed back to what the topic has is no change. */
  const edit = (c: KafkaTopicConfig, v: string | null) => (v !== null && v === c.value ? undo(c.name) : setDraft((d) => ({ ...d, [c.name]: v })));
  const save = async () => {
    setBusy(true); setErr(undefined);
    try {
      await api.kafkaSetTopicConfigs(conn, topic, draft);
      done(`Saved ${plural(changes, "config")} of ${topic}`);
      setDraft({});
      onSaved();
    } catch (x) { setErr(errMsg(x)); } finally { setBusy(false); }
  };
  return (
    <div className="bk-pbody">
      <div className="bk-bar">
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter configs…" />
        <label className="dbx-check"><input type="checkbox" checked={onlySet} onChange={(x) => setOnlySet(x.target.checked)} /><span>Only the ones set on this topic</span></label>
        <span className="spacer" />
        {changes > 0 && <>
          <button className="btn sm" onClick={() => setDraft({})}>Discard</button>
          <button className="btn sm primary" disabled={busy} onClick={() => void save()}>{busy ? "Saving…" : `Save ${plural(changes, "change")}`}</button>
        </>}
      </div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {groups.length ? (
        <table className="bk-tbl kc-cfg">
          <thead><tr><th>Config</th><th>Value</th><th>Default</th><th /></tr></thead>
          <tbody>
            {groups.map(([kind, cs]) => (
              <KindRows key={kind} kind={kind}>
                {cs.map((c) => {
                  const d = draft[c.name];
                  const editing = c.name in draft;
                  const value = !editing ? (c.sensitive ? "" : c.value) : d === null ? "" : d;
                  const differs = c.set && !(c.default && c.default === c.value);
                  return (
                    <tr key={c.name} className={(c.set ? "set" : "") + (editing ? " kc-edited" : "")}>
                      <td className="mono ellipsis" title={c.name}>{c.name}{differs && <span className="chip sm brand" title="Set on this topic, not the default">≠ default</span>}</td>
                      <td><input className="input xs mono kc-val" value={value} disabled={c.sensitive} placeholder={d === null ? `back to ${c.default || "the default"}` : c.default} onChange={(x) => edit(c, x.target.value)} /></td>
                      <td className="mono faint ellipsis" title="The value it takes when not set on the topic">{c.default ?? ""}</td>
                      <td className="kc-act">
                        {editing
                          ? <button className="btn ghost xs icon" title="Undo" onClick={() => undo(c.name)}><Icon name="x" size={11} /></button>
                          : c.set && <button className="btn ghost xs icon" title="Back to the default" onClick={() => edit(c, null)}><Icon name="refresh" size={11} /></button>}
                      </td>
                    </tr>
                  );
                })}
              </KindRows>
            ))}
          </tbody>
        </table>
      ) : <div className="dbx-empty">{onlySet ? "Nothing is set on this topic — it takes the broker's defaults." : "No config matches."}</div>}
    </div>
  );
}

function KindRows({ kind, children }: { kind: string; children: ReactNode }) {
  return <><tr className="kc-kind"><th colSpan={4}>{kind}</th></tr>{children}</>;
}

// ---------------------------------------------------------------- moving partitions, leaders, clone, recreate

/** The topic page's admin buttons and the moves in progress. */
export function TopicAdmin({ conn, info, onChanged }: { conn: string; info: KafkaTopicInfo; onChanged(): void }) {
  const topic = info.topic.name;
  const [moving, setMoving] = useState(false);
  const elect = async () => {
    try {
      const r = await api.kafkaElectLeaders(conn, topic);
      const bad = r.filter((e) => e.result === "failed"), n = r.filter((e) => e.result === "elected").length;
      if (bad.length) fail(new Error(`Partition ${bad.map((b) => b.partition).join(", ")}: ${bad[0].error ?? "not elected"}`));
      else done(n ? `${plural(n, "partition")} back on their preferred leader` : "Every partition is on its preferred leader already");
      if (n) onChanged();
    } catch (e) { fail(e); }
  };
  const clone = async (x: number, y: number) => {
    const to = (await askText(x, y, `The copy of ${topic}: same partitions, replication factor and configs, no messages`, `${topic}-copy`, `${topic}-copy`))?.trim();
    if (!to) return;
    try { await api.kafkaCloneTopic(conn, topic, to); done(`Made ${to} like ${topic}`); onChanged(); } catch (e) { fail(e); }
  };
  const recreate = async (x: number, y: number) => {
    if ((await askText(x, y, `Type ${topic} to delete it and make it again, empty — its partitions, replication factor and configs are kept`, topic))?.trim() !== topic) return;
    try { await api.kafkaRecreateTopic(conn, topic); done(`Recreated ${topic}, empty`); onChanged(); } catch (e) { fail(e); }
  };
  return (
    <>
      <div className="bk-acts kc-acts">
        <button className="btn sm" title="Change the replication factor or move the partitions to other brokers" onClick={() => setMoving(true)}><Icon name="server" size={12} />Replicas…</button>
        <button className="btn sm" title="Make each partition's preferred replica (its first) lead it again" onClick={() => void elect()}><Icon name="activity" size={12} />Preferred leaders</button>
        <button className="btn sm" onClick={(x) => void clone(x.clientX, x.clientY)}><Icon name="copy" size={12} />Clone…</button>
        <button className="btn sm danger" onClick={(x) => void recreate(x.clientX, x.clientY)}><Icon name="refresh" size={12} />Recreate…</button>
      </div>
      <Moving conn={conn} topic={topic} onDone={onChanged} />
      {moving && <ReassignDialog conn={conn} info={info} onClose={() => setMoving(false)} onDone={() => { setMoving(false); onChanged(); }} />}
    </>
  );
}

/** The topic's partitions still moving, polled every 2 s, with a cancel; onDone once they're all moved. */
function Moving({ conn, topic, onDone }: { conn: string; topic: string; onDone(): void }) {
  const [list, setList] = useState<KafkaReassignment[]>([]);
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const c = new AbortController();
    let was = false, timer: ReturnType<typeof setTimeout> | undefined;
    const poll = () => api.kafkaReassignments(conn, topic, c.signal).then((l) => {
      setList(l); setErr(undefined);
      if (l.length) { was = true; timer = setTimeout(poll, 2000); } else if (was) onDone();
    }, (x) => { if (!isCancelled(x)) { setErr(errMsg(x)); timer = setTimeout(poll, 5000); } });
    void poll();
    return () => { c.abort(); clearTimeout(timer); };
  // eslint-disable-next-line react-hooks/exhaustive-deps -- onDone changes on every render of the page; the poll follows the topic
  }, [conn, topic]);
  if (!list.length && !err) return null;
  const cancel = async () => {
    setBusy(true);
    try { await api.kafkaCancelReassign(conn, topic, []); done(`Stopped moving ${topic}'s partitions: they keep the replicas they had`); } catch (e) { fail(e); } finally { setBusy(false); }
  };
  return (
    <div className="bk-note kc-moving">
      {err && <ErrLine err={err} />}
      {list.length > 0 && (
        <>
          <div className="bk-bar">
            <Icon name="activity" size={12} /><b>Moving {plural(list.length, "partition")}</b>
            <span className="spacer" />
            <button className="btn sm danger" disabled={busy} onClick={() => void cancel()}>Cancel the move</button>
          </div>
          <table className="bk-tbl">
            <thead><tr><th className="n">#</th><th>Replicas</th><th>Adding</th><th>Removing</th><th>Copied</th></tr></thead>
            <tbody>
              {list.map((r) => (
                <tr key={r.partition}>
                  <td className="n">{r.partition}</td>
                  <td className="mono">{r.replicas.join(", ")}</td>
                  <td className="mono">{r.adding.join(", ")}</td>
                  <td className="mono">{r.removing.join(", ")}</td>
                  <td>{r.adding.length ? `${r.synced.length} of ${r.adding.length} in sync` : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </div>
  );
}

function ReassignDialog({ conn, info, onClose, onDone }: { conn: string; info: KafkaTopicInfo; onClose(): void; onDone(): void }) {
  const topic = info.topic.name;
  const [brokers, setBrokers] = useState<KafkaClusterBroker[]>();
  const [rf, setRf] = useState(String(info.topic.replicas));
  const [pick, setPick] = useState<number[]>([]);
  const [plan, setPlan] = useState<KafkaPartitionMove[]>();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  useEffect(() => {
    const c = new AbortController();
    api.kafkaCluster(conn, c.signal).then((i) => setBrokers(i.brokers), (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn]);
  const replicas = Number(rf) || 0;
  const key = pick.join(",");
  useEffect(() => {
    setPlan(undefined);
    let live = true;
    const t = setTimeout(() => {
      api.kafkaReassign(conn, { topic, replicas, brokers: pick, preview: true }).then((p) => { if (live) { setPlan(p); setErr(undefined); } }, (x) => { if (live) setErr(errMsg(x)); });
    }, 300);
    return () => { live = false; clearTimeout(t); };
  // eslint-disable-next-line react-hooks/exhaustive-deps -- pick is followed through key
  }, [conn, topic, replicas, key]);
  const run = async () => {
    setBusy(true); setErr(undefined);
    try {
      const m = await api.kafkaReassign(conn, { topic, replicas, brokers: pick });
      done(m.length ? `Moving ${plural(m.length, "partition")} of ${topic}` : "Nothing to move");
      onDone();
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  const toggle = (id: number, on: boolean) => setPick((p) => (on ? [...p, id].sort((a, b) => a - b) : p.filter((i) => i !== id)));
  return (
    <Dialog plain title={`Replicas of ${topic}`} onClose={onClose} onSubmit={() => void run()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !plan?.length}>{busy ? "Starting…" : plan?.length ? `Move ${plural(plan.length, "partition")}` : "Nothing to move"}</button></>}>
      <label className="f"><span className="vault-lbl">Replication factor</span><input className="input mono" inputMode="numeric" value={rf} onChange={(x) => setRf(x.target.value.replace(/\D/g, ""))} /></label>
      <div className="f">
        <span className="vault-lbl">On the brokers</span>
        <div className="kc-brokers">
          {!brokers && !err && <span className="spinner" />}
          {brokers?.map((b) => (
            <label key={b.id} className="dbx-check"><input type="checkbox" checked={pick.includes(b.id)} onChange={(x) => toggle(b.id, x.target.checked)} /><span>{b.id} <span className="faint">{b.host}:{b.port}</span></span></label>
          ))}
        </div>
        <div className="hint">None ticked: any broker. A partition keeps the replicas it has on them; the others go to the brokers holding the fewest.</div>
      </div>
      {plan && plan.length > 0 && (
        <table className="bk-tbl">
          <thead><tr><th className="n">Partition</th><th>Now</th><th>After</th></tr></thead>
          <tbody>{plan.map((m) => <tr key={m.partition}><td className="n">{m.partition}</td><td className="mono">{m.from.join(", ")}</td><td className="mono">{m.to.join(", ")}</td></tr>)}</tbody>
        </table>
      )}
      {plan && !plan.length && <div className="hint">Every partition is there already.</div>}
      <div className="hint">The brokers copy the data in the background; the topic page shows how far they are and can cancel it.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- a topic's note

function inline(s: string): ReactNode[] {
  const out: ReactNode[] = [];
  const re = /`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g;
  let last = 0, k = 0, m: RegExpExecArray | null;
  while ((m = re.exec(s))) {
    if (m.index > last) out.push(s.slice(last, m.index));
    if (m[1] !== undefined) out.push(<code key={k++}>{m[1]}</code>);
    else if (m[2] !== undefined) out.push(<b key={k++}>{m[2]}</b>);
    else out.push(<a key={k++} href={m[4]} target="_blank" rel="noreferrer">{m[3]}</a>);
    last = re.lastIndex;
  }
  if (last < s.length) out.push(s.slice(last));
  return out;
}

/** A note's markdown, as React (no HTML is injected): headings, paragraphs, bullet lists, code blocks, `code`, **bold**, links. */
export function NoteView({ text }: { text: string }) {
  const blocks: ReactNode[] = [];
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  let para: string[] = [], list: string[] = [], k = 0;
  const flush = () => {
    if (para.length) { blocks.push(<p key={k++}>{inline(para.join(" "))}</p>); para = []; }
    if (list.length) { blocks.push(<ul key={k++}>{list.map((l, i) => <li key={i}>{inline(l)}</li>)}</ul>); list = []; }
  };
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i];
    if (l.startsWith("```")) {
      flush();
      const code: string[] = [];
      for (i++; i < lines.length && !lines[i].startsWith("```"); i++) code.push(lines[i]);
      blocks.push(<pre key={k++}><code>{code.join("\n")}</code></pre>);
      continue;
    }
    const h = /^(#{1,6})\s+(.*)$/.exec(l), li = /^\s*[-*]\s+(.*)$/.exec(l);
    if (h) { flush(); blocks.push(h[1].length <= 2 ? <h4 key={k++}>{inline(h[2])}</h4> : <h5 key={k++}>{inline(h[2])}</h5>); }
    else if (li) { if (para.length) flush(); list.push(li[1]); }
    else if (!l.trim()) flush();
    else { if (list.length) flush(); para.push(l.trim()); }
  }
  flush();
  return <div className="kc-md">{blocks}</div>;
}

/** The Note tab: the topic's markdown note, read and edited. */
export function TopicNote({ conn, topic }: { conn: string; topic: string }) {
  const [note, setNote] = useState<string>();
  const [draft, setDraft] = useState<string>();
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const c = new AbortController();
    setNote(undefined); setErr(undefined);
    api.kafkaTopicNote(conn, topic, c.signal).then(setNote, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, topic]);
  const save = async () => {
    if (draft === undefined) return;
    setBusy(true); setErr(undefined);
    try {
      await api.kafkaSaveTopicNote(conn, topic, draft);
      setNote(draft); setDraft(undefined);
      done(draft ? `Saved the note of ${topic}` : `Deleted the note of ${topic}`);
    } catch (x) { setErr(errMsg(x)); } finally { setBusy(false); }
  };
  return (
    <div className="bk-pbody kc-note">
      {err && <ErrLine err={err} />}
      {note === undefined && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {note !== undefined && draft === undefined && (
        <>
          <div className="bk-acts"><button className="btn sm" onClick={() => setDraft(note)}><Icon name="edit" size={12} />{note ? "Edit" : "Write a note"}</button></div>
          {note ? <NoteView text={note} /> : <div className="dbx-empty">No note yet: what the topic is for, who owns it, how to read it.</div>}
        </>
      )}
      {draft !== undefined && (
        <>
          <textarea className="input mono kc-note-edit" rows={12} autoFocus value={draft} placeholder="Markdown: # headings, - lists, `code`, **bold**, [links](https://…)" onChange={(x) => setDraft(x.target.value)} />
          <div className="bk-acts">
            <button className="btn sm" onClick={() => setDraft(undefined)}>Cancel</button>
            <button className="btn sm primary" disabled={busy || draft === note} onClick={() => void save()}>{busy ? "Saving…" : "Save"}</button>
            <span className="hint">{NOTE_KEPT}</span>
          </div>
        </>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- throughput

const METRIC_LABEL: Record<string, string> = { bytesIn: "Bytes in", bytesOut: "Bytes out", messagesIn: "Messages in" };
/** At most 5 lines a chart: the 4 largest and Other (a 6th colour is never made up). */
const MAX_SERIES = 5;

function topSeries(m: KafkaMetric): KafkaMetricSeries[] {
  const total = (s: KafkaMetricSeries) => s.points.reduce((a, p) => a + p[1], 0);
  const byName = (a: KafkaMetricSeries, b: KafkaMetricSeries) => a.name.localeCompare(b.name);
  if (m.series.length <= MAX_SERIES) return [...m.series].sort(byName);
  const ranked = [...m.series].sort((a, b) => total(b) - total(a) || byName(a, b));
  const sum = new Map<number, number>();
  for (const s of ranked.slice(MAX_SERIES - 1)) for (const [t, v] of s.points) sum.set(t, (sum.get(t) ?? 0) + v);
  const other = { name: "Other", points: [...sum.entries()].sort((a, b) => a[0] - b[0]) as [number, number][] };
  return [...ranked.slice(0, MAX_SERIES - 1).sort(byName), other];
}

const fmtRate = (key: string, v: number) => (key === "messagesIn" ? `${v < 10 ? v.toFixed(1) : Math.round(v).toLocaleString()}/s` : `${fmtBytes(Math.round(v))}/s`);

function Chart({ m, title }: { m: KafkaMetric; title: string }) {
  const series = useMemo(() => topSeries(m), [m]);
  const [hover, setHover] = useState<number>();
  const ts = useMemo(() => [...new Set(series.flatMap((s) => s.points.map((p) => p[0])))].sort((a, b) => a - b), [series]);
  const W = 360, H = 110, P = 4;
  if (!ts.length) return <div className="kc-chart"><div className="kc-title">{title}</div><div className="faint kc-nodata">No data in this range.</div></div>;
  const t0 = ts[0], t1 = ts[ts.length - 1];
  const ymax = Math.max(...series.flatMap((s) => s.points.map((p) => p[1])), 0) || 1;
  const x = (t: number) => P + ((t - t0) / Math.max(1, t1 - t0)) * (W - 2 * P);
  const y = (v: number) => H - P - (v / ymax) * (H - 2 * P);
  const move = (e: React.MouseEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    const t = t0 + (((e.clientX - r.left) / r.width) * W - P) / (W - 2 * P) * (t1 - t0);
    setHover(ts.reduce((a, b) => (Math.abs(b - t) < Math.abs(a - t) ? b : a)));
  };
  return (
    <div className="kc-chart">
      <div className="kc-title">{title}<span className="faint"> · peak {fmtRate(m.key, ymax)}</span></div>
      <div className="kc-plot">
        <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={`${title}, peak ${fmtRate(m.key, ymax)}`} onMouseMove={move} onMouseLeave={() => setHover(undefined)}>
          <line className="kc-base" x1={P} x2={W - P} y1={H - P} y2={H - P} />
          {series.map((s, i) => <polyline key={s.name} className={`kc-line kc-s${i + 1}`} points={s.points.map((p) => `${x(p[0])},${y(p[1])}`).join(" ")} />)}
          {hover !== undefined && <line className="kc-cross" x1={x(hover)} x2={x(hover)} y1={P} y2={H - P} />}
        </svg>
        {hover !== undefined && (
          <div className={"kc-tip" + (x(hover) > W / 2 ? " left" : "")} style={{ left: `${(x(hover) / W) * 100}%` }}>
            <div className="faint">{new Date(hover * 1000).toLocaleString()}</div>
            {series.map((s, i) => { const p = s.points.find((q) => q[0] === hover); return <div key={s.name}><i className={`kc-dot kc-s${i + 1}`} />{s.name} <b>{p ? fmtRate(m.key, p[1]) : "—"}</b></div>; })}
          </div>
        )}
      </div>
      {series.length > 1 && <div className="kc-legend">{series.map((s, i) => <span key={s.name}><i className={`kc-dot kc-s${i + 1}`} />{s.name}</span>)}</div>}
    </div>
  );
}

/** Bytes in/out and messages in over 1 h or 24 h, from the connection's Prometheus — nothing when it names none. */
export function Metrics({ conn, topic }: { conn: string; topic?: string }) {
  const [range, setRange] = useState<"1h" | "24h">("1h");
  const [res, setRes] = useState<KafkaMetricsRes>();
  const [err, setErr] = useState<string>();
  useEffect(() => {
    const c = new AbortController();
    setErr(undefined);
    api.kafkaMetrics(conn, { range, topic }, c.signal).then(setRes, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, topic, range]);
  if (res && !res.enabled) return null;
  const shown = (res?.metrics ?? []).filter((m) => !topic || m.by === "broker");
  return (
    <div className="kc-metrics">
      <div className="bk-bar">
        <b>Throughput</b>
        <span className="faint">{topic ? "of this topic, by broker" : "by broker and by topic"}{res?.source ? ` · Prometheus (${res.source === "redpanda" ? "Redpanda" : "JMX exporter"})` : ""}</span>
        <span className="spacer" />
        {(["1h", "24h"] as const).map((r) => <button key={r} type="button" className={"dbx-ctab" + (range === r ? " on" : "")} onClick={() => setRange(r)}>{r === "1h" ? "1 h" : "24 h"}</button>)}
      </div>
      {err && <ErrLine err={err} />}
      {!res && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {res?.note && <div className="hint">{res.note}</div>}
      <div className="kc-grid">{shown.map((m) => <Chart key={m.key + m.by} m={m} title={METRIC_LABEL[m.key] + (topic ? "" : m.by === "broker" ? " by broker" : " by topic")} />)}</div>
    </div>
  );
}
