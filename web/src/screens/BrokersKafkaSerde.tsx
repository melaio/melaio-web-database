// US-P111.2.2: how a Kafka message's key and value are read (Messages, Live,
// a message's detail) and sent (Publish), each topic's choice remembered,
// and the connection's masking rules and .proto files. The same file in
// Melaio One and on the web.
import { useEffect, useState } from "react";
import { Icon } from "../components/Icon";
import { Select } from "../components/Select";
import { api, errMsg } from "../lib/ipc";
import { formatLabel, loadPref, needsSchema, READ_FORMATS, savePref, SEND_FORMATS, type PrefKind, type SendSide } from "../lib/kafkaserde";
import type { BrokerMessage, KafkaMaskRule, KafkaProtoFile, KafkaSchemaUse, KafkaSerde, KafkaSerdeConfig } from "../lib/types";
import { Dialog, ErrLine } from "./ssh/parts";

/** A topic's choice, remembered for the next time it's opened (AC6). */
export function useTopicPref<T extends object>(kind: PrefKind, conn: string, topic: string): [T, (v: T) => void] {
  const t = topic.trim();
  const [v, setV] = useState<T>(() => loadPref<T>(kind, conn, t));
  useEffect(() => setV(loadPref<T>(kind, conn, t)), [kind, conn, t]);
  return [v, (n: T) => { setV(n); savePref(kind, conn, t, n); }];
}

/** The message types the connection's .proto files define (when Protobuf (file .proto) is picked). */
function useProtoTypes(conn: string, on: boolean): string[] {
  const [types, setTypes] = useState<string[]>([]);
  useEffect(() => {
    if (!on) return;
    const c = new AbortController();
    api.kafkaSerdeConfig(conn, c.signal).then((x) => setTypes(x.types), () => undefined);
    return () => c.abort();
  }, [conn, on]);
  return types;
}

/** The registry's subjects (when a schema is to be picked). */
function useSubjects(conn: string, on: boolean): string[] {
  const [list, setList] = useState<string[]>([]);
  useEffect(() => {
    if (!on) return;
    const c = new AbortController();
    api.kafkaSchemas(conn, c.signal).then((l) => setList(l.subjects.filter((s) => !s.deleted).map((s) => s.subject)), () => undefined);
    return () => c.abort();
  }, [conn, on]);
  return list;
}

/** The key's and the value's deserializer (AC1), and the masking rules behind the gear. */
export function SerdeBar({ conn, value, onChange }: { conn: string; value: KafkaSerde; onChange(s: KafkaSerde): void }) {
  const [open, setOpen] = useState(false);
  const types = useProtoTypes(conn, value.key === "protobuf-file" || value.value === "protobuf-file");
  const side = (which: "key" | "value") => {
    const f = value[which] || "auto";
    const tk = which === "key" ? "keyType" : "valueType";
    const name = which === "key" ? "Key" : "Value";
    return (
      <>
        <Select className="bk-sel" title={`How the ${which} is read`} value={f} onChange={(v) => onChange({ ...value, [which]: v === "auto" ? undefined : v })}
          options={READ_FORMATS.map((o) => ({ value: o.value, label: `${name}: ${o.label}` }))} />
        {f === "protobuf-file" && <input className="input mono bk-type" list={"bk-ptypes-" + conn} value={value[tk] ?? ""} placeholder={`${which} message type`} spellCheck={false}
          onChange={(x) => onChange({ ...value, [tk]: x.target.value.trim() || undefined })} />}
      </>
    );
  };
  return (
    <>
      {side("key")}
      {side("value")}
      <datalist id={"bk-ptypes-" + conn}>{types.map((t) => <option key={t} value={t} />)}</datalist>
      <button type="button" className="btn sm ghost icon" title="Masking rules and .proto files" onClick={() => setOpen(true)}><Icon name="shield" size={12} /></button>
      {open && <SerdeSettings conn={conn} onClose={() => setOpen(false)} />}
    </>
  );
}

/** What a message's key and value were read as, their schema, and why one couldn't be (AC2, AC3). */
export function SerdeInfo({ m }: { m: BrokerMessage }) {
  const row = (name: string, f?: string, s?: KafkaSchemaUse, e?: string) => f && (
    <>
      <dt>{name} as</dt>
      <dd>{formatLabel(f)}{s && <span className="mono faint"> · {s.subject ? `${s.subject} v${s.version} · ` : ""}id {s.id}</span>}{e && <div className="bk-warn">{e}</div>}</dd>
    </>
  );
  return (
    <>
      {row("Key", m.keyFormat, m.keySchema, m.keyError)}
      {row("Value", m.valueFormat, m.valueSchema, m.valueError)}
      {m.masked && <><dt>Masked</dt><dd><span className="chip sm warn">the connection's masking rules hid part of it</span></dd></>}
    </>
  );
}

/** A message's detail picks its own deserializers: the message is read again, alone, as they say (AC1). */
export function useDetailSerde(conn: string, m: BrokerMessage, initial: KafkaSerde) {
  const [serde, setSerde] = useState(initial);
  const [shown, setShown] = useState(m);
  const [err, setErr] = useState<string>();
  useEffect(() => { setShown(m); setSerde(initial); setErr(undefined); }, [m]); // eslint-disable-line react-hooks/exhaustive-deps
  const change = async (s: KafkaSerde) => {
    setSerde(s); setErr(undefined);
    try {
      const r = await api.kafkaRead(conn, { topic: m.topic, partition: m.partition, from: "offset", offset: m.offset, limit: 1, serde: s });
      const x = r.messages.find((y) => y.offset === m.offset);
      if (x) setShown(x); else setErr("The message isn't in the topic any more.");
    } catch (x) { setErr(errMsg(x)); }
  };
  return { serde, change, shown, err };
}

/** How Publish sends the key or the value (AC4): a format and, with a registry, the subject's version. */
export function SendPick({ conn, label, value, onChange }: { conn: string; label: string; value: SendSide; onChange(s: SendSide): void }) {
  const f = value.format || "string";
  const sr = needsSchema(f);
  const subjects = useSubjects(conn, sr);
  const list = `bk-subjects-${label}-${conn}`;
  return (
    <div className="f grow">
      <span className="vault-lbl">{label} as</span>
      <span className="bk-send">
        <Select className="bk-sel" value={f} onChange={(v) => onChange({ ...value, format: v })} options={SEND_FORMATS} />
        {sr && (
          <>
            <input className="input mono grow" list={list} value={value.subject ?? ""} placeholder="subject" spellCheck={false} onChange={(x) => onChange({ ...value, subject: x.target.value })} />
            <input className="input mono bk-num" inputMode="numeric" value={value.version ? String(value.version) : ""} placeholder="latest" title="The subject's version (empty: the latest)"
              onChange={(x) => onChange({ ...value, version: Number(x.target.value.replace(/\D/g, "")) || undefined })} />
            {f === "protobuf" && <input className="input mono" value={value.message ?? ""} placeholder="message (the first)" spellCheck={false} onChange={(x) => onChange({ ...value, message: x.target.value })} />}
            <datalist id={list}>{subjects.map((s) => <option key={s} value={s} />)}</datalist>
          </>
        )}
      </span>
    </div>
  );
}

const HOW = [{ value: "stars", label: "Replace with ***" }, { value: "remove", label: "Remove" }, { value: "ends", label: "Keep first and last" }];
const ON = [{ value: "value", label: "Value" }, { value: "key", label: "Key" }];

/** The connection's masking rules (AC5) and .proto files: kept on the connection, applied on the server. */
function SerdeSettings({ conn, onClose }: { conn: string; onClose(): void }) {
  const [cfg, setCfg] = useState<KafkaSerdeConfig>();
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const c = new AbortController();
    api.kafkaSerdeConfig(conn, c.signal).then(setCfg, (x) => setErr(errMsg(x)));
    return () => c.abort();
  }, [conn]);
  const setMask = (i: number, p: Partial<KafkaMaskRule>) => setCfg((c) => c && { ...c, masks: c.masks.map((m, j) => (j === i ? { ...m, ...p } : m)) });
  const setProto = (i: number, p: Partial<KafkaProtoFile>) => setCfg((c) => c && { ...c, protos: c.protos.map((f, j) => (j === i ? { ...f, ...p } : f)) });
  const openFiles = async (files: FileList | null) => {
    const add = await Promise.all([...(files ?? [])].map(async (f) => ({ name: f.name, text: await f.text() })));
    setCfg((c) => c && { ...c, protos: [...c.protos, ...add] });
  };
  const save = async () => {
    if (!cfg || busy) return;
    setBusy(true); setErr(undefined);
    try { setCfg(await api.kafkaSaveSerdeConfig(conn, cfg)); onClose(); } catch (x) { setErr(errMsg(x)); } finally { setBusy(false); }
  };
  return (
    <Dialog wide plain title="Masking and .proto files" onClose={onClose} onSubmit={() => void save()}
      sub="The rules apply on the server to everyone who reads through this connection: Messages, Live and Export never carry what they hide."
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={!cfg || busy}>{busy ? "Saving…" : "Save"}</button></>}>
      {!cfg && !err && <span className="spinner" />}
      {cfg && (
        <div className="bk-rules">
          <div className="bk-sub">Masking rules</div>
          {!cfg.masks.length && <div className="hint">No rule: every value shows as it is.</div>}
          {cfg.masks.map((m, i) => (
            <div key={i} className="bk-hdr">
              <input className="input mono" value={m.topic} placeholder="topic regex (every topic)" spellCheck={false} onChange={(x) => setMask(i, { topic: x.target.value })} />
              <input className="input mono grow" value={m.path} placeholder="field, e.g. customer.email or items.*.card (the whole value)" spellCheck={false} onChange={(x) => setMask(i, { path: x.target.value })} />
              <Select className="bk-sel" value={m.how || "stars"} onChange={(v) => setMask(i, { how: v })} options={HOW} />
              <Select className="bk-sel" value={m.on || "value"} onChange={(v) => setMask(i, { on: v })} options={ON} />
              <button type="button" className="btn ghost xs icon" title="Remove the rule" onClick={() => setCfg({ ...cfg, masks: cfg.masks.filter((_, j) => j !== i) })}><Icon name="x" size={12} /></button>
            </div>
          ))}
          <div><button type="button" className="btn ghost xs" onClick={() => setCfg({ ...cfg, masks: [...cfg.masks, { topic: "", path: "", how: "stars", on: "value" }] })}><Icon name="plus" size={11} />Add rule</button></div>
          <div className="bk-sub">.proto files: what Protobuf (file .proto) reads with</div>
          {cfg.protos.map((f, i) => (
            <div key={i} className="bk-rules">
              <div className="bk-hdr">
                <input className="input mono grow" value={f.name} placeholder="orders.proto" spellCheck={false} onChange={(x) => setProto(i, { name: x.target.value })} />
                <button type="button" className="btn ghost xs icon" title="Remove the file" onClick={() => setCfg({ ...cfg, protos: cfg.protos.filter((_, j) => j !== i) })}><Icon name="x" size={12} /></button>
              </div>
              <textarea className="input mono bk-value" value={f.text} spellCheck={false} placeholder='syntax = "proto3";' onChange={(x) => setProto(i, { text: x.target.value })} />
            </div>
          ))}
          <div className="bk-hdr">
            <button type="button" className="btn ghost xs" onClick={() => setCfg({ ...cfg, protos: [...cfg.protos, { name: "", text: "" }] })}><Icon name="plus" size={11} />Add file</button>
            <label className="btn ghost xs"><Icon name="upload" size={11} />Open .proto…
              <input type="file" accept=".proto" multiple hidden onChange={(x) => { void openFiles(x.target.files); x.target.value = ""; }} />
            </label>
          </div>
          {!!cfg.types.length && <div className="hint mono">Message types: {cfg.types.join(", ")}</div>}
          <ErrLine err={cfg.typesError} />
        </div>
      )}
      <ErrLine err={err} />
    </Dialog>
  );
}
