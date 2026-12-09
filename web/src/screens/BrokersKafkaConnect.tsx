// SCR-KAFKA-CONNECT, SCR-KAFKA-KSQLDB and the Redpanda page (US-P111.7.1): a
// Kafka connection's Connect clusters, its ksqlDB and its Redpanda Admin API.
// Each is called on its own, so one that doesn't answer leaves the others
// working (AC5). A connection naming none of a service only says how to add it.
import { Fragment, useEffect, useRef, useState } from "react";
import { Icon } from "../components/Icon";
import { PanelEdge } from "../components/PanelEdge";
import { Select } from "../components/Select";
import { api, errMsg, isCancelled } from "../lib/ipc";
import type { BrokerTailState, KafkaConnectActionReq, KafkaConnectCluster, KafkaConnectorInfo, KafkaConnectPlugin, KafkaConnectValidation, KafkaKsqlLists, KafkaKsqlResult, KafkaKsqlSource, KafkaRedpandaState } from "../lib/types";
import { useApp } from "../store/shell";
import { fmtBytes } from "./BrokersKafkaAdmin";
import { DeleteButton, Dialog, ErrLine } from "./ssh/parts";

const fail = (e: unknown) => useApp.getState().fail(e);
const done = (msg: string) => useApp.getState().notify(msg);
/** Dev builds carry the screen's ID in the DOM (AGENTS.md). */
const screenAttrs = (id: string) => (import.meta.env.DEV ? { "data-screen-id": id } : {});
const plural = (n: number, w: string) => `${n} ${w}${n === 1 ? "" : "s"}`;
const HIDDEN = "******";
const stateChip = (s: string) => "chip sm" + (s === "FAILED" || s === "errored" ? " warn" : s === "RUNNING" || s === "running" ? " brand" : "");
const shortClass = (c: string) => c.split(".").pop() || c;
const cell = (v: unknown) => (v === null || v === undefined ? "" : typeof v === "object" ? JSON.stringify(v) : String(v));

/** AC4: the Redpanda page shows only for a connection that names a Redpanda Admin API. */
export const hasRedpandaAdmin = (params?: string) => !!new URLSearchParams(params ?? "").get("rpadmin.url")?.trim();

/** No URL for a service is no error: the page says where to add one. */
function NoService({ icon, what, section, example }: { icon: string; what: string; section: string; example: string }) {
  return (
    <div className="dbx-empty bk-sr-help">
      <Icon name={icon} size={18} />
      <b>No {what} on this connection</b>
      <span>Edit the connection and fill in <b>{section}</b>'s URL among its services (e.g. {example}), with basic or bearer auth and a CA if it asks for them. Save, then come back to this page.</span>
    </div>
  );
}

// ---------------------------------------------------------------- Connect

interface ConnectDraft { cluster: string; name: string; create: boolean; config: Record<string, string> }

/** AC1: the connectors of every Connect cluster, by cluster; one that doesn't answer says why. */
export function ConnectPage({ conn }: { conn: string }) {
  const [list, setList] = useState<KafkaConnectCluster[]>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [sel, setSel] = useState<{ cluster: string; name: string }>();
  const [draft, setDraft] = useState<ConnectDraft>();
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    let live = true;
    api.kafkaConnectClusters(conn).then((l) => { if (live) { setList(l); setErr(undefined); } }, (x) => { if (live && !isCancelled(x)) setErr(errMsg(x)); });
    return () => { live = false; };
  }, [conn, tick]);
  const attrs = screenAttrs("SCR-KAFKA-CONNECT");
  if (list && !list.length) return <div className="rds-page" {...attrs}><NoService icon="plug" what="Kafka Connect cluster" section="Kafka Connect" example="http://localhost:8083" /></div>;
  const needle = q.trim().toLowerCase();
  const all = list?.reduce((n, c) => n + c.connectors.length, 0) ?? 0;
  const answering = list?.filter((c) => !c.error) ?? [];
  return (
    <div className="rds-page" {...attrs}>
      <div className="bk-bar">
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter connectors…" />
        <span className="faint bk-count">{list ? plural(all, "connector") : ""}</span>
        <span className="spacer" />
        <button className="btn sm" disabled={!answering.length} onClick={() => setDraft({ cluster: answering[0].name, name: "", create: true, config: { "connector.class": "", "tasks.max": "1" } })}><Icon name="plus" size={12} />New connector</button>
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {!list && !err && <div className="dbx-empty"><span className="spinner" /></div>}
          {list?.map((c) => {
            const shown = c.connectors.filter((k) => !needle || k.name.toLowerCase().includes(needle) || k.plugin.toLowerCase().includes(needle));
            return (
              <div key={c.name}>
                <div className="bk-sr-h" title={c.url}><Icon name="plug" size={12} /> {c.name} <span className="faint">· {c.error ? "not answering" : plural(c.connectors.length, "connector")}</span></div>
                {c.error && <div className="bk-note"><ErrLine err={c.error} /></div>}
                {shown.length > 0 && (
                  <table className="bk-tbl">
                    <thead><tr><th>Connector</th><th>Type</th><th>Plugin</th><th>State</th><th className="n">Tasks</th></tr></thead>
                    <tbody>
                      {shown.map((k) => {
                        const running = k.tasks.filter((t) => t.state === "RUNNING").length;
                        const failed = k.tasks.filter((t) => t.state === "FAILED").length;
                        return (
                          <tr key={k.name} className={sel?.cluster === c.name && sel.name === k.name ? "sel" : ""} onClick={() => setSel({ cluster: c.name, name: k.name })}>
                            <td className="mono ellipsis">{k.name}</td>
                            <td>{k.type}</td>
                            <td className="mono ellipsis" title={k.plugin}>{shortClass(k.plugin)}</td>
                            <td><span className={stateChip(k.state)}>{k.state}</span></td>
                            <td className="n" title={`${running} of ${k.tasks.length} running`}>{running}/{k.tasks.length}{failed > 0 && <span className="chip sm warn bk-sr-chip">{failed} failed</span>}</td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                )}
                {!c.error && !shown.length && <div className="faint bk-note">{c.connectors.length ? "No connector matches." : "No connectors yet — New connector creates one."}</div>}
              </div>
            );
          })}
        </div>
        {sel && (
          <ConnectorPanel key={sel.cluster + "/" + sel.name} conn={conn} cluster={sel.cluster} name={sel.name} tick={tick}
            onClose={() => setSel(undefined)} onChanged={(gone) => { if (gone) setSel(undefined); reload(); }}
            onEdit={(i) => setDraft({ cluster: sel.cluster, name: i.name, create: false, config: i.config })} />
        )}
      </div>
      {draft && <ConnectorDialog conn={conn} clusters={answering.map((c) => c.name)} draft={draft} onClose={() => setDraft(undefined)}
        onDone={(cluster, name) => { setDraft(undefined); setSel({ cluster, name }); reload(); }} />}
    </div>
  );
}

/** AC1: a connector's config (sensitive values hidden), its tasks with their traces, and what can be done to it. */
function ConnectorPanel({ conn, cluster, name, tick, onClose, onChanged, onEdit }: { conn: string; cluster: string; name: string; tick: number; onClose(): void; onChanged(gone?: boolean): void; onEdit(info: KafkaConnectorInfo): void }) {
  const [info, setInfo] = useState<KafkaConnectorInfo>();
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let live = true;
    api.kafkaConnector(conn, cluster, name).then((i) => { if (live) { setInfo(i); setErr(undefined); } }, (x) => { if (live && !isCancelled(x)) setErr(errMsg(x)); });
    return () => { live = false; };
  }, [conn, cluster, name, tick]);
  const act = async (action: KafkaConnectActionReq["action"], task?: number) => {
    setBusy(true);
    try {
      await api.kafkaConnectorAction(conn, { cluster, name, action, task });
      done(action === "delete" ? `Deleted ${name}` : action === "restart-task" ? `Restarting task ${task} of ${name}` : `${name}: ${action === "restart" ? "restarting" : action === "pause" ? "paused" : "resumed"}`);
      onChanged(action === "delete");
    } catch (e) { fail(e); } finally { setBusy(false); }
  };
  const paused = info?.state === "PAUSED" || info?.state === "STOPPED";
  const config = Object.entries(info?.config ?? {}).sort(([a], [b]) => a.localeCompare(b));
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="plug" size={13} />
        <b className="mono ellipsis grow" title={name}>{name}</b>
        {info && <span className={stateChip(info.state)}>{info.state}</span>}
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      <div className="bk-acts">
        {paused
          ? <button className="btn sm" disabled={!info || busy} onClick={() => void act("resume")}><Icon name="play" size={12} />Resume</button>
          : <button className="btn sm" disabled={!info || busy} onClick={() => void act("pause")}><Icon name="pause" size={12} />Pause</button>}
        <button className="btn sm" disabled={!info || busy} title="Restarts the connector and its tasks" onClick={() => void act("restart")}><Icon name="refresh" size={12} />Restart</button>
        <button className="btn sm" disabled={!info || busy} onClick={() => info && onEdit(info)}><Icon name="edit" size={12} />Edit config…</button>
        <span className="spacer" />
        <DeleteButton what={name} note="the connector stops and its config goes" onDelete={() => void act("delete")} />
      </div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!info && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {info && (
        <div className="bk-pbody">
          <dl className="kv bk-kv">
            <dt>Cluster</dt><dd>{cluster}</dd>
            <dt>Type</dt><dd>{info.type || "—"}</dd>
            <dt>Plugin</dt><dd className="mono ellipsis" title={info.plugin}>{info.plugin}</dd>
            {info.worker && <><dt>Worker</dt><dd className="mono">{info.worker}</dd></>}
          </dl>
          {info.trace && <pre className="bk-pre">{info.trace}</pre>}
          <div className="bk-sr-h">Tasks</div>
          {info.tasks.length ? (
            <table className="bk-tbl">
              <thead><tr><th className="n">Task</th><th>State</th><th>Worker</th><th /></tr></thead>
              <tbody>
                {info.tasks.map((t) => (
                  <Fragment key={t.id}>
                    <tr>
                      <td className="n">{t.id}</td>
                      <td><span className={stateChip(t.state)}>{t.state}</span></td>
                      <td className="mono ellipsis">{t.worker ?? ""}</td>
                      <td className="n"><button className="btn ghost xs icon" title={`Restart task ${t.id}`} disabled={busy} onClick={() => void act("restart-task", t.id)}><Icon name="refresh" size={12} /></button></td>
                    </tr>
                    {t.trace && <tr><td colSpan={4}><pre className="bk-pre">{t.trace}</pre></td></tr>}
                  </Fragment>
                ))}
              </tbody>
            </table>
          ) : <div className="faint bk-note">No tasks.</div>}
          <div className="bk-sr-h">Config</div>
          <table className="bk-tbl">
            <tbody>
              {config.map(([k, v]) => (
                <tr key={k}><td className="mono ellipsis" title={k}>{k}</td><td className="mono ellipsis" title={v === HIDDEN ? "A sensitive value: hidden" : v}>{v}</td></tr>
              ))}
            </tbody>
          </table>
          <div className="faint bk-note">Sensitive values show as {HIDDEN}; saved back unchanged, they keep what the connector has.</div>
        </div>
      )}
    </div>
  );
}

/** AC2: creates or edits a connector from its JSON config; Connect validates it and its errors show by field. */
function ConnectorDialog({ conn, clusters, draft, onClose, onDone }: { conn: string; clusters: string[]; draft: ConnectDraft; onClose(): void; onDone(cluster: string, name: string): void }) {
  const [cluster, setCluster] = useState(draft.cluster);
  const [name, setName] = useState(draft.name);
  const [text, setText] = useState(() => JSON.stringify(draft.config, null, 2));
  const [plugins, setPlugins] = useState<KafkaConnectPlugin[]>([]);
  const [res, setRes] = useState<KafkaConnectValidation>();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  useEffect(() => {
    if (!draft.create) return;
    let live = true;
    api.kafkaConnectPlugins(conn, cluster).then((p) => { if (live) setPlugins(p.filter((x) => x.type === "source" || x.type === "sink")); }, () => { if (live) setPlugins([]); });
    return () => { live = false; };
  }, [conn, cluster, draft.create]);
  /** The config as typed: a JSON object, each value as Connect takes it (a string). */
  const parse = (): Record<string, string> | undefined => {
    let v: unknown;
    try { v = JSON.parse(text); } catch (x) { setErr(`The config isn't JSON: ${errMsg(x)}`); return; }
    if (!v || typeof v !== "object" || Array.isArray(v)) { setErr("The config is a JSON object: { \"connector.class\": \"…\", … }"); return; }
    return Object.fromEntries(Object.entries(v as Record<string, unknown>).map(([k, x]) => [k, typeof x === "string" ? x : JSON.stringify(x)]));
  };
  const cls = (() => { try { return String(JSON.parse(text)?.["connector.class"] ?? ""); } catch { return ""; } })();
  const setClass = (c: string) => { const cfg = parse(); if (cfg) { setErr(undefined); setText(JSON.stringify({ ...cfg, "connector.class": c }, null, 2)); } };
  const run = async (save: boolean) => {
    const config = parse();
    if (!config || !name.trim()) return;
    setBusy(true); setErr(undefined);
    try {
      const req = { cluster, name: name.trim(), create: draft.create, config };
      const v = save ? await api.kafkaConnectorSave(conn, req) : await api.kafkaConnectorValidate(conn, req);
      setRes(v);
      if (save && v.saved) { done(`${draft.create ? "Created" : "Saved"} ${req.name}`); onDone(cluster, req.name); return; }
    } catch (x) { setErr(errMsg(x)); }
    setBusy(false);
  };
  const fields = Object.entries(res?.errors ?? {});
  return (
    <Dialog plain wide title={draft.create ? "New connector" : `Edit ${draft.name}`} onClose={onClose} onSubmit={() => void run(true)}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="button" className="btn" disabled={busy || !name.trim()} onClick={() => void run(false)}>Validate</button>
        <button type="submit" className="btn primary" disabled={busy || !name.trim()}>{busy ? "Checking…" : draft.create ? "Create" : "Save"}</button>
      </>}>
      {draft.create && clusters.length > 1 && (
        <label className="f"><span className="vault-lbl">Connect cluster</span>
          <Select value={cluster} onChange={setCluster} options={clusters.map((c) => ({ value: c, label: c }))} />
        </label>
      )}
      <label className="f"><span className="vault-lbl">Name</span>
        <input className="input mono" value={name} readOnly={!draft.create} autoFocus={draft.create} onChange={(x) => setName(x.target.value)} placeholder="orders-sink" />
      </label>
      {draft.create && plugins.length > 0 && (
        <label className="f"><span className="vault-lbl">Plugin</span>
          <Select value={cls} onChange={setClass} options={[
            { value: "", label: "Pick a plugin…" },
            ...(cls && !plugins.some((p) => p.class === cls) ? [{ value: cls, label: cls }] : []),
            ...plugins.map((p) => ({ value: p.class, label: `${shortClass(p.class)} · ${p.type}${p.version ? " " + p.version : ""}` })),
          ]} />
        </label>
      )}
      <label className="f"><span className="vault-lbl">Config (JSON)</span>
        <textarea className="input mono bk-sr-text" rows={14} spellCheck={false} autoFocus={!draft.create} value={text} onChange={(x) => { setText(x.target.value); setRes(undefined); }} />
      </label>
      {res && (res.errorCount ? (
        <div className="f"><span className="vault-lbl">{plural(res.errorCount, "error")} — nothing was saved</span>
          <table className="bk-tbl">
            <tbody>{fields.map(([k, msgs]) => <tr key={k}><td className="mono ellipsis" title={k}>{k || "connector"}</td><td>{msgs.join("; ")}</td></tr>)}</tbody>
          </table>
        </div>
      ) : <div className="dbx-ok"><Icon name="check" size={13} /><span>Connect accepts this config.</span></div>)}
      <div className="hint">Validate asks the plugin's /config/validate. Create and Save validate first, and save only when there is no error. Values shown as {HIDDEN} keep what the connector has.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- ksqlDB

/** A SELECT or PRINT (after any comment): its rows stream, until Stop. */
const STREAMED = /^\s*(?:--[^\n]*\n\s*|\/\*[\s\S]*?\*\/\s*)*(?:SELECT|PRINT)\b/i;
const MAX_ROWS = 2000;
interface Pushed { tail: string; queryId?: string; columns: string[]; print: boolean; rows: unknown[][]; lines: string[]; closed?: boolean; error?: string }

/** AC3: an editor for statements, push queries streaming with a Stop, the streams, tables and running queries. */
export function KsqlPage({ conn }: { conn: string }) {
  const [info, setInfo] = useState<KafkaKsqlLists>();
  const [infoErr, setInfoErr] = useState<string>();
  const [err, setErr] = useState<string>();
  const [sql, setSql] = useState("SHOW STREAMS;");
  const [busy, setBusy] = useState(false);
  const [results, setResults] = useState<KafkaKsqlResult[]>();
  const [push, setPush] = useState<Pushed>();
  const [armed, setArmed] = useState<string>();
  const [tick, setTick] = useState(0);
  const tailRef = useRef<string | undefined>(undefined);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    let live = true;
    api.kafkaKsqlInfo(conn).then((l) => { if (live) { setInfo(l); setInfoErr(undefined); } }, (x) => { if (live && !isCancelled(x)) setInfoErr(errMsg(x)); });
    return () => { live = false; };
  }, [conn, tick]);
  useEffect(() => () => { const t = tailRef.current; tailRef.current = undefined; if (t) void api.brokerUntail(conn, t); }, [conn]);
  /** Stop: the server ends the push query. */
  const stop = () => {
    const t = tailRef.current;
    tailRef.current = undefined;
    if (t) void api.brokerUntail(conn, t);
    setPush((p) => (p ? { ...p, closed: true } : p));
  };
  const poll = async (tail: string, start: Pushed) => {
    let cur = start, after = 0;
    while (tailRef.current === tail) {
      let st: BrokerTailState;
      try { st = await api.brokerTailMessages(conn, tail, after); } catch (x) { st = { messages: [], closed: true, error: errMsg(x) }; }
      if (tailRef.current !== tail) break;
      if (st.messages.length) {
        after = st.messages[st.messages.length - 1].seq;
        const rows = [...cur.rows], lines = [...cur.lines];
        for (const m of st.messages) {
          if (cur.print) lines.push(m.value);
          else { try { const r: unknown = JSON.parse(m.value); rows.push(Array.isArray(r) ? r : [r]); } catch { rows.push([m.value]); } }
        }
        cur = { ...cur, rows: rows.slice(-MAX_ROWS), lines: lines.slice(-MAX_ROWS) };
      }
      if (st.closed) { cur = { ...cur, closed: true, error: st.error }; tailRef.current = undefined; }
      setPush(cur);
      if (cur.closed) break;
      await new Promise((r) => setTimeout(r, 400));
    }
  };
  const run = async () => {
    const text = sql.trim();
    if (!text || busy) return;
    stop();
    setBusy(true); setErr(undefined); setResults(undefined); setPush(undefined);
    try {
      if (STREAMED.test(text)) {
        const s = await api.kafkaKsqlStream(conn, { sql: text });
        const p: Pushed = { tail: s.tail, queryId: s.queryId, columns: s.columns ?? [], print: !!s.print, rows: [], lines: [] };
        tailRef.current = s.tail;
        setPush(p);
        setBusy(false);
        await poll(s.tail, p);
        return;
      }
      setResults(await api.kafkaKsql(conn, { sql: text }));
      reload();
    } catch (x) { setErr(errMsg(x)); }
    setBusy(false);
  };
  const terminate = async (id: string) => {
    setArmed(undefined);
    try { await api.kafkaKsqlTerminate(conn, id); done(`Terminated ${id}`); reload(); } catch (e) { fail(e); }
  };
  const attrs = screenAttrs("SCR-KAFKA-KSQLDB");
  if (info && !info.configured) return <div className="rds-page" {...attrs}><NoService icon="terminal" what="ksqlDB" section="ksqlDB" example="http://localhost:8088" /></div>;
  const pick = (name: string) => setSql(`SELECT * FROM ${name} EMIT CHANGES;`);
  return (
    <div className="rds-page" {...attrs}>
      <div className="bk-bar">
        <button className="btn sm primary" disabled={busy || !sql.trim()} title="Run (⌘/Ctrl+Enter)" onClick={() => void run()}><Icon name="play" size={12} />Run</button>
        {push && !push.closed && <button className="btn sm" onClick={stop}><Icon name="stop" size={12} />Stop</button>}
        {push && !push.closed && <span className="faint bk-count"><span className="bk-live-dot" />{push.print ? plural(push.lines.length, "line") : plural(push.rows.length, "row")}{push.queryId ? ` · ${push.queryId}` : ""}</span>}
        <span className="spacer" />
        {info?.url && <span className="faint mono">{info.url}</span>}
        <button className="btn sm ghost icon" title="Refresh the lists" onClick={reload}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          <textarea className="input mono bk-sr-text" rows={8} spellCheck={false} value={sql} onChange={(x) => setSql(x.target.value)}
            onKeyDown={(x) => { if (x.key === "Enter" && (x.metaKey || x.ctrlKey)) { x.preventDefault(); void run(); } }} placeholder="SELECT * FROM orders EMIT CHANGES;" />
          {busy && <div className="dbx-empty"><span className="spinner" /></div>}
          {push && <PushRows push={push} />}
          {results?.map((r, i) => <KsqlAnswer key={i} r={r} />)}
        </div>
        <div className="bk-panel">
          <PanelEdge name="bk" />
          {infoErr && <div className="bk-note"><ErrLine err={infoErr} /></div>}
          {!info && !infoErr && <div className="dbx-empty"><span className="spinner" /></div>}
          {info && (
            <div className="bk-pbody">
              <SourceList title="Streams" items={info.streams} onPick={pick} />
              <SourceList title="Tables" items={info.tables} onPick={pick} />
              <div className="bk-sr-h">Queries · {info.queries.length}</div>
              {info.queries.length ? (
                <table className="bk-tbl">
                  <tbody>
                    {info.queries.map((qq) => (
                      <tr key={qq.id} title={qq.queryString}>
                        <td className="mono ellipsis">{qq.id}</td>
                        <td>{qq.state ?? ""}</td>
                        <td className="n">{armed === qq.id
                          ? <button className="btn sm danger" onClick={() => void terminate(qq.id)}>Terminate?</button>
                          : <button className="btn ghost xs icon" title={`Terminate ${qq.id}`} onClick={() => setArmed(qq.id)}><Icon name="stop" size={12} /></button>}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              ) : <div className="faint bk-note">No query running.</div>}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

function SourceList({ title, items, onPick }: { title: string; items: KafkaKsqlSource[]; onPick(name: string): void }) {
  return (
    <>
      <div className="bk-sr-h">{title} · {items.length}</div>
      {items.length ? (
        <table className="bk-tbl">
          <tbody>
            {items.map((s) => (
              <tr key={s.name} title={`Topic ${s.topic}${s.valueFormat ? " · " + s.valueFormat : ""} — click for a push query on it`} onClick={() => onPick(s.name)}>
                <td className="mono ellipsis">{s.name}</td><td className="mono ellipsis faint">{s.topic}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : <div className="faint bk-note">None.</div>}
    </>
  );
}

/** A push query's rows (or a PRINT's lines) as they come. */
function PushRows({ push }: { push: Pushed }) {
  const n = push.print ? plural(push.lines.length, "line") : plural(push.rows.length, "row");
  return (
    <div className="bk-pbody">
      {push.error && <ErrLine err={push.error} />}
      {push.closed && !push.error && <div className="faint bk-note">Stopped · {n}</div>}
      {push.print ? <pre className="bk-pre">{push.lines.join("\n") || "Waiting for records…"}</pre> : (
        <table className="bk-tbl">
          <thead><tr>{push.columns.map((c) => <th key={c}>{c}</th>)}</tr></thead>
          <tbody>{push.rows.map((r, i) => <tr key={i}>{r.map((v, j) => <td key={j} className="mono ellipsis">{cell(v)}</td>)}</tr>)}</tbody>
        </table>
      )}
    </div>
  );
}

/** One statement's answer: a table, or ksqlDB's message. */
function KsqlAnswer({ r }: { r: KafkaKsqlResult }) {
  return (
    <div className="bk-pbody">
      {r.statement && <div className="faint mono bk-note ellipsis" title={r.statement}>{r.statement}</div>}
      {r.columns?.length ? (
        <table className="bk-tbl">
          <thead><tr>{r.columns.map((c) => <th key={c}>{c}</th>)}</tr></thead>
          <tbody>{(r.rows ?? []).map((row, i) => <tr key={i}>{row.map((v, j) => <td key={j} className="mono ellipsis">{cell(v)}</td>)}</tr>)}</tbody>
        </table>
      ) : <pre className="bk-pre">{r.message || r.json}</pre>}
      {r.warnings?.map((w) => <div key={w} className="bk-warn">{w}</div>)}
    </div>
  );
}

// ---------------------------------------------------------------- Redpanda

/** AC4: data transforms with their status by partition, the partition balancer, debug bundles. */
export function RedpandaPage({ conn }: { conn: string }) {
  const [st, setSt] = useState<KafkaRedpandaState>();
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    let live = true;
    api.kafkaRedpanda(conn).then((s) => { if (live) { setSt(s); setErr(undefined); } }, (x) => { if (live && !isCancelled(x)) setErr(errMsg(x)); });
    return () => { live = false; };
  }, [conn, tick]);
  const making = st?.bundle?.status === "running";
  useEffect(() => {
    if (!making) return;
    const t = setTimeout(() => setTick((n) => n + 1), 3000);
    return () => clearTimeout(t);
  }, [making, tick]);
  if (st && !st.configured) return <div className="rds-page"><NoService icon="cpu" what="Redpanda Admin API" section="Redpanda Admin API" example="http://localhost:9644" /></div>;
  const del = async (name: string) => {
    try { await api.kafkaTransformDelete(conn, name); done(`Deleted transform ${name}`); reload(); } catch (e) { fail(e); }
  };
  const start = async () => {
    setBusy(true);
    try { await api.kafkaDebugBundleStart(conn); done("Debug bundle started: it takes a minute or two"); reload(); } catch (e) { fail(e); } finally { setBusy(false); }
  };
  const download = async (file: string) => {
    setBusy(true);
    try { const p = await api.kafkaDebugBundleDownload(conn, file); if (p) done(`Saved ${p}`); } catch (e) { fail(e); } finally { setBusy(false); }
  };
  const b = st?.balancer, bundle = st?.bundle;
  const file = bundle?.status === "success" ? bundle.filename : undefined;
  return (
    <div className="rds-page">
      <div className="bk-bar">
        <b>Redpanda Admin API</b>
        {st?.url && <span className="faint mono">{st.url}</span>}
        <span className="spacer" />
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {!st && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {st && (
        <div className="bk-pbody">
          <div className="bk-sr-h">Data transforms · {st.transforms.length}</div>
          {st.transformsError && <ErrLine err={st.transformsError} />}
          {st.transforms.length > 0 && (
            <table className="bk-tbl">
              <thead><tr><th>Transform</th><th>Input → outputs</th><th>Environment</th><th>Partitions</th><th /></tr></thead>
              <tbody>
                {st.transforms.map((t) => (
                  <tr key={t.name}>
                    <td className="mono ellipsis">{t.name}</td>
                    <td className="mono ellipsis">{t.input} → {t.outputs.join(", ")}</td>
                    <td className="mono ellipsis" title="The variables' names: their values stay on the cluster">{t.env?.join(", ") || "—"}</td>
                    <td>{t.partitions.map((p) => (
                      <span key={p.node + "/" + p.partition} className={stateChip(p.status) + " bk-sr-chip"} title={`Partition ${p.partition} on node ${p.node}: ${p.status}, lag ${p.lag}`}>
                        {p.partition} {p.status}{p.lag ? ` · lag ${p.lag}` : ""}
                      </span>
                    ))}</td>
                    <td className="n"><DeleteButton what={`transform ${t.name}`} onDelete={() => void del(t.name)} /></td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {!st.transforms.length && !st.transformsError && <div className="faint bk-note">No data transforms deployed.</div>}
          <div className="bk-sr-h">Partition balancer</div>
          {st.balancerError && <ErrLine err={st.balancerError} />}
          {b && (
            <dl className="kv bk-kv">
              <dt>Status</dt><dd>{b.status}</dd>
              <dt>Last tick</dt><dd>{b.secondsSinceLastTick}s ago</dd>
              <dt>Reassignments</dt><dd>{b.reassignments}</dd>
              <dt>Unavailable nodes</dt><dd>{b.unavailableNodes?.join(", ") || "none"}</dd>
              <dt>Over the disk limit</dt><dd>{b.overDiskLimitNodes?.join(", ") || "none"}</dd>
            </dl>
          )}
          <div className="bk-sr-h">Debug bundle</div>
          {st.bundleError && <ErrLine err={st.bundleError} />}
          <div className="bk-acts">
            {bundle
              ? <span>Last: <span className={stateChip(bundle.status === "success" ? "running" : bundle.status === "error" ? "errored" : "")}>{bundle.status}</span>{bundle.filename && <span className="mono"> {bundle.filename}</span>}{bundle.size ? ` · ${fmtBytes(bundle.size)}` : ""}</span>
              : <span className="faint">None made yet.</span>}
            <span className="spacer" />
            <button className="btn sm" disabled={busy || making} onClick={() => void start()}><Icon name="bug" size={12} />{making ? "Making…" : "New bundle"}</button>
            {file && <button className="btn sm" disabled={busy} onClick={() => void download(file)}><Icon name="download" size={12} />Download</button>}
          </div>
        </div>
      )}
    </div>
  );
}
