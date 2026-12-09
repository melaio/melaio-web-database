// SCR-KAFKA-SCHEMAS — a Kafka connection's Schema Registry (US-P111.2.1): its
// subjects with their newest version, type and compatibility; a subject's
// versions, references and the diff of any two; new subjects and versions;
// compatibility, global and per subject; soft then hard deletes. A connection
// without a registry URL only says how to add one.
import { useEffect, useMemo, useState } from "react";
import { Icon } from "../components/Icon";
import { PanelEdge } from "../components/PanelEdge";
import { Select } from "../components/Select";
import { askText } from "../lib/menu";
import { api, errMsg, isCancelled } from "../lib/ipc";
import { lineDiff } from "../lib/linediff";
import type { KafkaSchemaList, KafkaSchemaRef, KafkaSchemaSubjectInfo, KafkaSchemaVersion } from "../lib/types";
import { useApp } from "../store/shell";
import { copyText } from "../store/conns";
import { Dialog, ErrLine } from "./ssh/parts";

const fail = (e: unknown) => useApp.getState().fail(e);
const done = (msg: string) => useApp.getState().notify(msg);

const LEVELS = ["BACKWARD", "BACKWARD_TRANSITIVE", "FORWARD", "FORWARD_TRANSITIVE", "FULL", "FULL_TRANSITIVE", "NONE"];
const TYPES: [string, string][] = [["AVRO", "Avro"], ["PROTOBUF", "Protobuf"], ["JSON", "JSON Schema"]];
const typeLabel = (t: string) => TYPES.find(([v]) => v === t)?.[1] ?? t;
/** Dev builds carry the screen's ID in the DOM (AGENTS.md). */
const screenAttrs = import.meta.env.DEV ? { "data-screen-id": "SCR-KAFKA-SCHEMAS" } : {};

/** What the register dialog starts from: a new subject (subject ""), or a subject's next version. */
interface Draft { subject: string; type: string; schema: string; references: KafkaSchemaRef[] }

export function Schemas({ conn }: { conn: string }) {
  const [list, setList] = useState<KafkaSchemaList>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [sel, setSel] = useState<string>();
  const [draft, setDraft] = useState<Draft>();
  const [tick, setTick] = useState(0);
  const reload = () => setTick((n) => n + 1);
  useEffect(() => {
    const c = new AbortController();
    api.kafkaSchemas(conn, c.signal).then((l) => { setList(l); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, tick]);
  if (list && !list.configured) return <div className="rds-page" {...screenAttrs}><NoRegistry /></div>;
  const subjects = list?.subjects ?? [];
  const needle = q.trim().toLowerCase();
  const shown = subjects.filter((s) => !needle || s.subject.toLowerCase().includes(needle));
  const global = list?.compatibility ?? "";
  const setGlobal = async (level: string) => {
    try { const got = await api.kafkaSchemaSetCompat(conn, "", level); done(`Global compatibility: ${got}`); reload(); } catch (e) { fail(e); }
  };
  return (
    <div className="rds-page" {...screenAttrs}>
      <div className="bk-bar">
        <input className="input bk-search" value={q} onChange={(x) => setQ(x.target.value)} placeholder="Filter subjects…" />
        <span className="faint bk-count">{list ? `${shown.length} of ${subjects.length}` : ""}</span>
        <span className="spacer" />
        {list && (
          <span className="bk-sr-global" title="The level every subject without its own follows">Global
            <Select sm value={global} onChange={(v) => void setGlobal(v)} options={LEVELS.map((l) => ({ value: l, label: l }))} />
          </span>
        )}
        <button className="btn sm" disabled={!list} onClick={() => setDraft({ subject: "", type: "AVRO", schema: "", references: [] })}><Icon name="plus" size={12} />New subject</button>
        <button className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      <div className="bk-split">
        <div className="bk-list">
          {!list && !err && <div className="dbx-empty"><span className="spinner" /></div>}
          {list && shown.length > 0 && (
            <table className="bk-tbl">
              <thead><tr><th>Subject</th><th className="n">Version</th><th>Type</th><th>Compatibility</th></tr></thead>
              <tbody>
                {shown.map((s) => (
                  <tr key={s.subject} className={sel === s.subject ? "sel" : ""} onClick={() => setSel(s.subject)}>
                    <td className="mono ellipsis">{s.subject}{s.deleted && <span className="chip sm warn bk-sr-chip">soft deleted</span>}</td>
                    <td className="n">{s.version || "—"}</td>
                    <td>{typeLabel(s.type)}</td>
                    <td>{s.compatibility || <span className="faint">global · {global}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {list && !shown.length && <div className="dbx-empty">{subjects.length ? "No subject matches." : "No subjects yet — New subject registers the first schema."}</div>}
        </div>
        {sel && (
          <SubjectPanel key={sel} conn={conn} subject={sel} tick={tick} onClose={() => setSel(undefined)}
            onChanged={(gone) => { if (gone) setSel(undefined); reload(); }}
            onNewVersion={(v) => setDraft({ subject: sel, type: v?.type ?? "AVRO", schema: v?.schema ?? "", references: v?.references ?? [] })} />
        )}
      </div>
      {draft && <RegisterDialog conn={conn} draft={draft} onClose={() => setDraft(undefined)} onDone={(s) => { setDraft(undefined); setSel(s); reload(); }} />}
    </div>
  );
}

/** AC6: no registry URL is no error — the page says how to add one. */
function NoRegistry() {
  return (
    <div className="dbx-empty bk-sr-help">
      <Icon name="file" size={18} />
      <b>No Schema Registry on this connection</b>
      <span>To see and manage its schemas, edit the connection and fill in <b>Schema Registry</b>'s URL among its services (e.g. http://localhost:8081), with basic or bearer auth and a CA if the registry asks for them. Save, then come back to this page.</span>
    </div>
  );
}

function SubjectPanel({ conn, subject, tick, onClose, onChanged, onNewVersion }: { conn: string; subject: string; tick: number; onClose(): void; onChanged(gone?: boolean): void; onNewVersion(from?: KafkaSchemaVersion): void }) {
  const [info, setInfo] = useState<KafkaSchemaSubjectInfo>();
  const [err, setErr] = useState<string>();
  const [ver, setVer] = useState<number>();
  const [against, setAgainst] = useState<number>();
  useEffect(() => {
    const c = new AbortController();
    api.kafkaSchemaSubject(conn, subject, c.signal).then((i) => { setInfo(i); setErr(undefined); }, (x) => { if (!isCancelled(x)) setErr(errMsg(x)); });
    return () => c.abort();
  }, [conn, subject, tick]);
  const versions = info?.versions ?? [];
  const latest = versions.filter((v) => !v.deleted).at(-1) ?? versions.at(-1);
  const cur = versions.find((v) => v.version === ver) ?? latest;
  const old = against === undefined || against === cur?.version ? undefined : versions.find((v) => v.version === against);
  const deleted = versions.filter((v) => v.deleted).length;
  const setCompat = async (level: string) => {
    try {
      const got = await api.kafkaSchemaSetCompat(conn, subject, level);
      done(got ? `${subject}: ${got}` : `${subject} follows the global level`);
      onChanged();
    } catch (e) { fail(e); }
  };
  const softDelete = async (version?: number) => {
    try {
      await api.kafkaSchemaDelete(conn, { subject, version });
      done(version ? `Soft deleted version ${version} of ${subject}` : `Soft deleted ${subject} — it can be deleted for good now`);
      onChanged();
    } catch (e) { fail(e); }
  };
  const hardDelete = async (x: number, y: number, version?: number) => {
    const what = version ? `version ${version} of ${subject}` : subject;
    const typed = (await askText(x, y, `Type ${subject} to delete ${what} for good — it can't be brought back`, subject))?.trim();
    if (typed !== subject) return;
    try {
      await api.kafkaSchemaDelete(conn, { subject, version, permanent: true, confirm: typed });
      done(`Deleted ${what} for good`);
      onChanged(!version || versions.length === 1);
    } catch (e) { fail(e); }
  };
  return (
    <div className="bk-panel">
      <PanelEdge name="bk" />
      <div className="bk-ph">
        <Icon name="file" size={13} />
        <b className="mono ellipsis grow" title={subject}>{subject}</b>
        {info?.deleted && <span className="chip sm warn">soft deleted</span>}
        <button className="btn ghost xs icon" title="Copy name" onClick={() => void copyText(subject, "the subject")}><Icon name="copy" size={12} /></button>
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={12} /></button>
      </div>
      {info && (
        <dl className="kv bk-kv">
          <dt>Compatibility</dt>
          <dd><Select sm value={info.compatibility ?? ""} onChange={(v) => void setCompat(v)} options={[{ value: "", label: `Global (${info.global})` }, ...LEVELS.map((l) => ({ value: l, label: l }))]} /></dd>
          <dt>Versions</dt><dd>{versions.length}{deleted ? ` (${deleted} soft deleted)` : ""}</dd>
          {cur && <><dt>Type</dt><dd>{typeLabel(cur.type)}</dd></>}
        </dl>
      )}
      <div className="bk-acts">
        <button className="btn sm" disabled={!info} title="Starts from the newest version's schema" onClick={() => onNewVersion(latest)}><Icon name="plus" size={12} />New version…</button>
        {info?.deleted
          ? <button className="btn sm danger" title="Every version leaves the registry" onClick={(x) => void hardDelete(x.clientX, x.clientY)}><Icon name="trash" size={12} />Delete for good…</button>
          : <button className="btn sm danger" disabled={!info} title="Soft delete: the registry keeps it until it's deleted for good" onClick={() => void softDelete()}><Icon name="trash" size={12} />Delete</button>}
      </div>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!info && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {cur && (
        <div className="bk-acts bk-sr-vbar">
          <Select sm value={String(cur.version)} onChange={(v) => setVer(Number(v))}
            options={versions.map((v) => ({ value: String(v.version), label: `Version ${v.version} · id ${v.id}${v.deleted ? " · soft deleted" : ""}` }))} />
          <Select sm value={old ? String(old.version) : ""} onChange={(v) => setAgainst(v ? Number(v) : undefined)}
            options={[{ value: "", label: "No diff" }, ...versions.filter((v) => v.version !== cur.version).map((v) => ({ value: String(v.version), label: `Diff with version ${v.version}` }))]} />
          <button className="btn ghost xs icon" title="Copy the schema" onClick={() => void copyText(cur.schema, "the schema")}><Icon name="copy" size={12} /></button>
          <span className="spacer" />
          {cur.deleted
            ? <button className="btn sm ghost danger" onClick={(x) => void hardDelete(x.clientX, x.clientY, cur.version)}>Delete version for good…</button>
            : <button className="btn sm ghost danger" onClick={() => void softDelete(cur.version)}>Delete version</button>}
        </div>
      )}
      {cur && (
        <div className="bk-pbody">
          {old ? <SchemaDiff from={old} to={cur} /> : <pre className="bk-pre">{cur.schema}</pre>}
          <div className="bk-sr-h">References</div>
          {cur.references.length ? (
            <table className="bk-tbl bk-sr-refs">
              <thead><tr><th>Name</th><th>Subject</th><th className="n">Version</th></tr></thead>
              <tbody>
                {cur.references.map((r) => (
                  <tr key={r.name + r.subject + r.version}><td className="mono ellipsis">{r.name}</td><td className="mono ellipsis">{r.subject}</td><td className="n">{r.version}</td></tr>
                ))}
              </tbody>
            </table>
          ) : <div className="faint bk-note">This version references no other schema.</div>}
        </div>
      )}
    </div>
  );
}

/** AC2: what changed from one version to another, line by line. */
function SchemaDiff({ from, to }: { from: KafkaSchemaVersion; to: KafkaSchemaVersion }) {
  const rows = useMemo(() => lineDiff(from.schema, to.schema), [from.schema, to.schema]);
  const added = rows.filter((r) => r.op === "+").length, removed = rows.filter((r) => r.op === "-").length;
  return (
    <>
      <div className="faint bk-note">Version {from.version} → {to.version}: {added || removed ? `${removed} line${removed === 1 ? "" : "s"} removed, ${added} added` : "the same schema"}</div>
      <pre className="bk-pre bk-sr-diff">
        {rows.map((r, i) => <div key={i} className={r.op === "+" ? "add" : r.op === "-" ? "del" : ""}>{r.op} {r.text}</div>)}
      </pre>
    </>
  );
}

/** AC3: registers a schema — a new subject, or a subject's next version. */
function RegisterDialog({ conn, draft, onClose, onDone }: { conn: string; draft: Draft; onClose(): void; onDone(subject: string): void }) {
  const [subject, setSubject] = useState(draft.subject);
  const [type, setType] = useState(draft.type || "AVRO");
  const [schema, setSchema] = useState(draft.schema);
  const [refs, setRefs] = useState<KafkaSchemaRef[]>(draft.references);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const next = !!draft.subject;
  const ready = !!subject.trim() && !!schema.trim();
  const setRef = (i: number, r: Partial<KafkaSchemaRef>) => setRefs((l) => l.map((x, j) => (j === i ? { ...x, ...r } : x)));
  const save = async () => {
    if (!ready) return;
    setBusy(true); setErr(undefined);
    try {
      const v = await api.kafkaSchemaCreate(conn, { subject: subject.trim(), type, schema, references: refs.filter((r) => r.name.trim() && r.subject.trim()) });
      done(`${subject.trim()}: version ${v.version}`);
      onDone(subject.trim());
    } catch (x) { setErr(errMsg(x)); setBusy(false); }
  };
  return (
    <Dialog plain wide title={next ? `New version of ${draft.subject}` : "New subject"} onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !ready}>{busy ? "Registering…" : "Register"}</button></>}>
      <label className="f"><span className="vault-lbl">Subject</span>
        <input className="input mono" value={subject} readOnly={next} autoFocus={!next} onChange={(x) => setSubject(x.target.value)} placeholder="orders-value" />
      </label>
      <label className="f"><span className="vault-lbl">Type</span>
        <Select value={type} onChange={setType} options={TYPES.map(([v, l]) => ({ value: v, label: l }))} />
      </label>
      <label className="f"><span className="vault-lbl">Schema</span>
        <textarea className="input mono bk-sr-text" rows={14} spellCheck={false} autoFocus={next} value={schema} onChange={(x) => setSchema(x.target.value)} />
      </label>
      <div className="f"><span className="vault-lbl">References</span>
        {refs.map((r, i) => (
          <div key={i} className="bk-sr-ref">
            <input className="input mono" value={r.name} onChange={(x) => setRef(i, { name: x.target.value })} placeholder="name, e.g. com.acme.Id" />
            <input className="input mono" value={r.subject} onChange={(x) => setRef(i, { subject: x.target.value })} placeholder="subject" />
            <input className="input mono" inputMode="numeric" value={r.version || ""} onChange={(x) => setRef(i, { version: Number(x.target.value.replace(/\D/g, "")) || 0 })} placeholder="version" />
            <button type="button" className="btn ghost xs icon" title="Remove" onClick={() => setRefs((l) => l.filter((_, j) => j !== i))}><Icon name="x" size={12} /></button>
          </div>
        ))}
        <button type="button" className="btn sm ghost" onClick={() => setRefs((l) => [...l, { name: "", subject: "", version: 1 }])}><Icon name="plus" size={12} />Add reference</button>
      </div>
      <div className="hint">The registry checks it against the subject's compatibility. If it refuses, its own message shows here and no version is made.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}
