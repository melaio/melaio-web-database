// SCR-KAFKA-SECURITY — a Kafka connection's security (US-P111.6.1): its ACLs
// (filtered by principal, resource and operation; created and deleted), its
// SCRAM users (created, a password changed, deleted) and its client quotas by
// user, client-id or IP. Also the topic page's ACLs tab: the literal and
// prefixed ACLs that reach the topic. A cluster without an authorizer says
// so. On the web every part of it needs the Security function, reading too.
import { useEffect, useState } from "react";
import { Icon } from "../components/Icon";
import { openMenu, type MenuEntry } from "../lib/menu";
import { api, errMsg, isCancelled } from "../lib/ipc";
import type { KafkaACL, KafkaACLFilter, KafkaQuota, KafkaQuotaEntity, KafkaScramUser } from "../lib/types";
import { useApp } from "../store/shell";
import { useBrokers } from "../store/brokers";
import { Dialog, ErrLine } from "./ssh/parts";

const done = (msg: string) => useApp.getState().notify(msg);
const plural = (n: number, w: string) => `${n} ${w}${n === 1 ? "" : "s"}`;
/** Dev builds carry the screen's ID in the DOM (AGENTS.md). */
const screenAttrs = import.meta.env.DEV ? { "data-screen-id": "SCR-KAFKA-SECURITY" } : {};

const NEED_SECURITY = "You need the Security function on this connection for its ACLs, SCRAM users and quotas.";
const NO_AUTHORIZER = "This cluster has no authorizer (authorizer.class.name isn't set): it doesn't check ACLs, so it keeps none.";
/** Why a call failed: a refusal (the web without Security, 403) in words. */
const why = (e: unknown) => ((e as { status?: number } | undefined)?.status === 403 ? NEED_SECURITY : errMsg(e));
const failed = (e: unknown) => useApp.getState().fail(new Error(why(e)));

/** A read, cancelled when key changes or the page goes; reload() reads again. */
function useLoad<T>(load: (signal: AbortSignal) => Promise<T>, key: string) {
  const [data, setData] = useState<T>();
  const [err, setErr] = useState<string>();
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const c = new AbortController();
    setErr(undefined);
    load(c.signal).then(setData, (x) => { if (!isCancelled(x)) setErr(why(x)); });
    return () => c.abort();
  }, [key, tick]);
  return { data, err, reload: () => setTick((n) => n + 1) };
}

const RESOURCE_TYPES = ["TOPIC", "GROUP", "CLUSTER", "TRANSACTIONAL_ID", "DELEGATION_TOKEN"];
const OPERATIONS = ["ALL", "READ", "WRITE", "CREATE", "DELETE", "ALTER", "DESCRIBE", "CLUSTER_ACTION", "DESCRIBE_CONFIGS", "ALTER_CONFIGS", "IDEMPOTENT_WRITE", "CREATE_TOKENS", "DESCRIBE_TOKENS"];
/** TRANSACTIONAL_ID → Transactional id. */
const cap = (s: string) => s.charAt(0) + s.slice(1).toLowerCase().replace(/_/g, " ");
const aclKey = (a: KafkaACL) => [a.resourceType, a.resourceName, a.pattern, a.principal, a.host, a.operation, a.permission].join("|");
const resourceText = (a: KafkaACL) => (a.resourceType === "CLUSTER" ? "the cluster" : `${cap(a.resourceType).toLowerCase()} ${a.resourceName}${a.pattern === "PREFIXED" ? "*" : ""}`);

export function SecurityPage({ conn }: { conn: string }) {
  const [tab, setTab] = useState<"acls" | "users" | "quotas">("acls");
  const tabs = [["acls", "ACLs"], ["users", "SCRAM users"], ["quotas", "Quotas"]] as const;
  return (
    <div className="rds-page" {...screenAttrs}>
      <div className="dbx-ctabs">
        {tabs.map(([v, l]) => <button key={v} type="button" className={"dbx-ctab" + (tab === v ? " on" : "")} onClick={() => setTab(v)}>{l}</button>)}
      </div>
      {tab === "acls" && <ACLs conn={conn} />}
      {tab === "users" && <Users conn={conn} />}
      {tab === "quotas" && <Quotas conn={conn} />}
    </div>
  );
}

// ---------------------------------------------------------------- ACLs

function ACLTable({ acls, onMenu }: { acls: KafkaACL[]; onMenu?(a: KafkaACL, x: number, y: number): void }) {
  return (
    <table className="bk-tbl">
      <thead><tr><th>Resource</th><th>Name</th><th>Pattern</th><th>Principal</th><th>Host</th><th>Operation</th><th>Permission</th>{onMenu && <th />}</tr></thead>
      <tbody>
        {acls.map((a) => (
          <tr key={aclKey(a)} onContextMenu={onMenu ? (x) => { x.preventDefault(); onMenu(a, x.clientX, x.clientY); } : undefined}>
            <td>{cap(a.resourceType)}</td>
            <td className="mono ellipsis">{a.resourceType === "CLUSTER" ? "—" : a.resourceName}</td>
            <td>{cap(a.pattern)}</td>
            <td className="mono">{a.principal}</td>
            <td className="mono">{a.host}</td>
            <td>{cap(a.operation)}</td>
            <td><span className={"chip sm" + (a.permission === "DENY" ? " warn" : " brand")}>{cap(a.permission)}</span></td>
            {onMenu && <td><button type="button" className="btn sm ghost icon" title="Actions" onClick={(x) => onMenu(a, x.clientX, x.clientY)}><Icon name="more" size={12} /></button></td>}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function ACLs({ conn }: { conn: string }) {
  const [f, setF] = useState<KafkaACLFilter>({});
  const [applied, setApplied] = useState<KafkaACLFilter>({});
  useEffect(() => { const t = setTimeout(() => setApplied(f), 300); return () => clearTimeout(t); }, [f]);
  const { data, err, reload } = useLoad((s) => api.kafkaACLs(conn, applied, s), conn + JSON.stringify(applied));
  const [adding, setAdding] = useState(false);
  const set = (k: keyof KafkaACLFilter) => (v: string) => setF((o) => ({ ...o, [k]: v || undefined }));
  const filtered = Object.values(applied).some(Boolean);
  const del = async (a: KafkaACL) => {
    try {
      await api.kafkaDeleteACL(conn, a);
      done(`Deleted the ACL: ${a.permission.toLowerCase()} ${a.principal} to ${cap(a.operation).toLowerCase()} ${resourceText(a)}`);
      reload();
    } catch (e) { failed(e); }
  };
  const menu = (a: KafkaACL, x: number, y: number) => openMenu(x, y, [{ label: "Delete this ACL", icon: "trash", danger: true, run: () => void del(a) }]);
  return (
    <>
      <div className="bk-bar">
        <Icon name="filter" size={12} />
        <input className="input bk-search" placeholder="Principal" spellCheck={false} value={f.principal ?? ""} onChange={(x) => set("principal")(x.target.value)} />
        <select className="input" style={{ width: "auto" }} value={f.resourceType ?? ""} onChange={(x) => set("resourceType")(x.target.value)}>
          <option value="">Any resource</option>
          {RESOURCE_TYPES.map((t) => <option key={t} value={t}>{cap(t)}</option>)}
        </select>
        <input className="input bk-search" placeholder="Resource name" spellCheck={false} value={f.resource ?? ""} onChange={(x) => set("resource")(x.target.value)} />
        <select className="input" style={{ width: "auto" }} value={f.operation ?? ""} onChange={(x) => set("operation")(x.target.value)}>
          <option value="">Any operation</option>
          {OPERATIONS.map((o) => <option key={o} value={o}>{cap(o)}</option>)}
        </select>
        <span className="spacer" />
        {data?.enabled && <span className="faint bk-count">{plural(data.acls.length, "ACL")}</span>}
        <button type="button" className="btn sm primary" disabled={!data?.enabled} title={data && !data.enabled ? NO_AUTHORIZER : undefined} onClick={() => setAdding(true)}><Icon name="plus" size={12} />New ACL…</button>
        <button type="button" className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
      </div>
      <div className="bk-list">
        {err && <div className="rds-err"><ErrLine err={err} /></div>}
        {!data && !err && <div className="dbx-empty"><span className="spinner" /></div>}
        {data && !data.enabled && <div className="hint bk-note"><Icon name="alert" size={11} /> {NO_AUTHORIZER}</div>}
        {data?.enabled && (data.acls.length ? <ACLTable acls={data.acls} onMenu={menu} /> : <div className="dbx-empty">{filtered ? "No ACL matches." : "No ACL yet."}</div>)}
      </div>
      {adding && <ACLDialog conn={conn} onClose={() => setAdding(false)} onSaved={reload} />}
    </>
  );
}

function ACLDialog({ conn, onClose, onSaved }: { conn: string; onClose(): void; onSaved(): void }) {
  const [a, setA] = useState<KafkaACL>({ resourceType: "TOPIC", resourceName: "", pattern: "LITERAL", principal: "User:", host: "*", operation: "READ", permission: "ALLOW" });
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const set = (k: keyof KafkaACL) => (v: string) => setA((o) => ({ ...o, [k]: v }));
  const cluster = a.resourceType === "CLUSTER";
  const principal = a.principal.trim();
  const ready = !!principal && !principal.endsWith(":") && (cluster || !!a.resourceName.trim());
  const save = async () => {
    setBusy(true);
    setErr(undefined);
    try {
      await api.kafkaCreateACL(conn, a);
      done(`Created the ACL: ${a.permission.toLowerCase()} ${principal} to ${cap(a.operation).toLowerCase()} ${resourceText(a)}`);
      onSaved();
      onClose();
    } catch (e) { setErr(why(e)); } finally { setBusy(false); }
  };
  return (
    <Dialog plain title="New ACL" onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !ready}>{busy ? "Creating…" : "Create"}</button></>}>
      <label className="f"><span className="vault-lbl">Resource type</span>
        <select className="input" value={a.resourceType} onChange={(x) => set("resourceType")(x.target.value)}>{RESOURCE_TYPES.map((t) => <option key={t} value={t}>{cap(t)}</option>)}</select>
      </label>
      {!cluster && (
        <>
          <label className="f"><span className="vault-lbl">Resource name</span><input className="input mono" value={a.resourceName} spellCheck={false} placeholder="orders — or * for every one" onChange={(x) => set("resourceName")(x.target.value)} /></label>
          <label className="f"><span className="vault-lbl">Pattern</span>
            <select className="input" value={a.pattern} onChange={(x) => set("pattern")(x.target.value)}>
              <option value="LITERAL">Literal — this name exactly</option>
              <option value="PREFIXED">Prefixed — every name that starts with it</option>
            </select>
          </label>
        </>
      )}
      <label className="f"><span className="vault-lbl">Principal</span><input className="input mono" value={a.principal} spellCheck={false} placeholder="User:alice" onChange={(x) => set("principal")(x.target.value)} /></label>
      <label className="f"><span className="vault-lbl">Host</span><input className="input mono" value={a.host} spellCheck={false} placeholder="* — every host" onChange={(x) => set("host")(x.target.value)} /></label>
      <label className="f"><span className="vault-lbl">Operation</span>
        <select className="input" value={a.operation} onChange={(x) => set("operation")(x.target.value)}>{OPERATIONS.map((o) => <option key={o} value={o}>{cap(o)}</option>)}</select>
      </label>
      <label className="f"><span className="vault-lbl">Permission</span>
        <select className="input" value={a.permission} onChange={(x) => set("permission")(x.target.value)}><option value="ALLOW">Allow</option><option value="DENY">Deny</option></select>
      </label>
      <div className="hint">A deny wins over any allow for the same principal and operation.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

/** A topic's ACLs tab: the literal ACLs on its name or *, the prefixed ones on a start of it. */
export function TopicACLs({ conn, topic }: { conn: string; topic: string }) {
  const { data, err } = useLoad((s) => api.kafkaTopicACLs(conn, topic, s), conn + "/" + topic);
  return (
    <>
      {err && <div className="bk-note"><ErrLine err={err} /></div>}
      {!data && !err && <div className="dbx-empty"><span className="spinner" /></div>}
      {data && !data.enabled && <div className="hint bk-note"><Icon name="alert" size={11} /> {NO_AUTHORIZER}</div>}
      {data?.enabled && (data.acls.length ? <ACLTable acls={data.acls} /> : <div className="dbx-empty">No ACL reaches {topic}.</div>)}
      {data?.enabled && (
        <div className="hint bk-note">
          Literal ACLs on {topic} or *, and prefixed ACLs its name starts with.{" "}
          <button type="button" className="btn sm ghost" onClick={() => useBrokers.getState().setPage(conn, "security")}><Icon name="shield" size={12} />Change them on the Security page</button>
        </div>
      )}
    </>
  );
}

// ---------------------------------------------------------------- SCRAM users

const MECHS = ["SCRAM-SHA-256", "SCRAM-SHA-512"];

interface ScramEdit { user?: string; mechanism?: string; create: boolean }

function Users({ conn }: { conn: string }) {
  const { data, err, reload } = useLoad((s) => api.kafkaScramUsers(conn, s), conn);
  const [edit, setEdit] = useState<ScramEdit>();
  const del = async (user: string, mechanism: string) => {
    try {
      await api.kafkaScramDelete(conn, user, mechanism);
      done(mechanism ? `Deleted ${user}'s ${mechanism} password` : `Deleted ${user}`);
      reload();
    } catch (e) { failed(e); }
  };
  const menu = (u: KafkaScramUser, x: number, y: number) => {
    const has = u.mechanisms.map((m) => m.mechanism);
    const items: MenuEntry[] = [
      ...u.mechanisms.map((m) => ({ label: `Change the ${m.mechanism} password…`, icon: "key", run: () => setEdit({ user: u.user, mechanism: m.mechanism, create: false }) })),
      ...MECHS.filter((m) => !has.includes(m)).map((m) => ({ label: `Add a ${m} password…`, icon: "plus", run: () => setEdit({ user: u.user, mechanism: m, create: true }) })),
      "-",
      ...(u.mechanisms.length > 1 ? u.mechanisms.map((m) => ({ label: `Delete the ${m.mechanism} password`, icon: "trash", run: () => void del(u.user, m.mechanism) })) : []),
      { label: `Delete ${u.user}`, icon: "trash", danger: true, run: () => void del(u.user, "") },
    ];
    openMenu(x, y, items);
  };
  return (
    <>
      <div className="bk-bar">
        {data && <span className="faint bk-count">{plural(data.length, "user")}</span>}
        <span className="spacer" />
        <button type="button" className="btn sm primary" onClick={() => setEdit({ create: true })}><Icon name="plus" size={12} />New user…</button>
        <button type="button" className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
      </div>
      <div className="bk-list">
        {err && <div className="rds-err"><ErrLine err={err} /></div>}
        {!data && !err && <div className="dbx-empty"><span className="spinner" /></div>}
        {data && !data.length && <div className="dbx-empty">No SCRAM user yet.</div>}
        {data && data.length > 0 && (
          <table className="bk-tbl">
            <thead><tr><th>User</th><th>Passwords</th><th /></tr></thead>
            <tbody>
              {data.map((u) => (
                <tr key={u.user} onContextMenu={(x) => { x.preventDefault(); menu(u, x.clientX, x.clientY); }}>
                  <td className="mono">{u.user}</td>
                  <td>{u.mechanisms.map((m) => <span key={m.mechanism} className="chip sm" title={`${m.iterations} iterations`}>{m.mechanism}</span>)}</td>
                  <td><button type="button" className="btn sm ghost icon" title="Actions" onClick={(x) => menu(u, x.clientX, x.clientY)}><Icon name="more" size={12} /></button></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <div className="hint bk-note">Kafka keeps only a salted hash of each password: none can be shown, only changed.</div>
      </div>
      {edit && <ScramDialog conn={conn} {...edit} onClose={() => setEdit(undefined)} onSaved={reload} />}
    </>
  );
}

function ScramDialog({ conn, user: fixedUser, mechanism: fixedMech, create, onClose, onSaved }: ScramEdit & { conn: string; onClose(): void; onSaved(): void }) {
  const [user, setUser] = useState(fixedUser ?? "");
  const [mech, setMech] = useState(fixedMech ?? "SCRAM-SHA-512");
  const [pw, setPw] = useState("");
  const [again, setAgain] = useState("");
  const [iter, setIter] = useState("");
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const name = user.trim();
  const ready = !!name && !!pw && pw === again;
  const save = async () => {
    setBusy(true);
    setErr(undefined);
    try {
      await api.kafkaScramSave(conn, { user: name, mechanism: mech, password: pw, iterations: iter ? Number(iter) : undefined, create });
      setPw("");
      setAgain("");
      done(!create ? `Changed ${name}'s ${mech} password` : fixedUser ? `Added a ${mech} password to ${name}` : `Created ${name}`);
      onSaved();
      onClose();
    } catch (e) { setErr(why(e)); } finally { setBusy(false); }
  };
  const title = !fixedUser ? "New SCRAM user" : create ? `A ${mech} password for ${fixedUser}` : `New ${mech} password for ${fixedUser}`;
  return (
    <Dialog plain title={title} onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy || !ready}>{busy ? "Saving…" : create && !fixedUser ? "Create" : "Save"}</button></>}>
      <label className="f"><span className="vault-lbl">User</span><input className="input mono" value={user} disabled={!!fixedUser} spellCheck={false} autoComplete="off" onChange={(x) => setUser(x.target.value)} /></label>
      <label className="f"><span className="vault-lbl">Mechanism</span>
        <select className="input" value={mech} disabled={!!fixedMech} onChange={(x) => setMech(x.target.value)}>{MECHS.map((m) => <option key={m} value={m}>{m}</option>)}</select>
      </label>
      <label className="f"><span className="vault-lbl">Password</span><input className="input mono" type="password" autoComplete="new-password" value={pw} onChange={(x) => setPw(x.target.value)} /></label>
      <label className="f"><span className="vault-lbl">Password again</span><input className="input mono" type="password" autoComplete="new-password" value={again} onChange={(x) => setAgain(x.target.value)} /></label>
      {pw && again && pw !== again && <div className="hint bk-warn">The two passwords differ.</div>}
      <label className="f"><span className="vault-lbl">Iterations</span><input className="input mono" inputMode="numeric" placeholder="4096" value={iter} onChange={(x) => setIter(x.target.value.replace(/\D/g, ""))} /></label>
      <div className="hint">The password goes to the brokers only: Melaio doesn't keep it, show it again or write it to the audit or a log.</div>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- client quotas

const QUOTA_COLS: [string, string][] = [
  ["producer_byte_rate", "Produce (bytes/s)"],
  ["consumer_byte_rate", "Fetch (bytes/s)"],
  ["request_percentage", "Request time (%)"],
  ["connection_creation_rate", "New connections/s"],
];
const quotaLabel = (k: string) => QUOTA_COLS.find(([c]) => c === k)?.[1] ?? k;
const entityText = (es: KafkaQuotaEntity[]) => es.map((e) => `${e.type} ${e.name ?? "(default)"}`).join(" + ");

function Quotas({ conn }: { conn: string }) {
  const { data, err, reload } = useLoad((s) => api.kafkaQuotas(conn, s), conn);
  const [edit, setEdit] = useState<KafkaQuota | "new">();
  const del = async (q: KafkaQuota) => {
    try {
      await api.kafkaDeleteQuota(conn, q.entity);
      done(`Deleted the quotas of ${entityText(q.entity)}`);
      reload();
    } catch (e) { failed(e); }
  };
  const menu = (q: KafkaQuota, x: number, y: number) => openMenu(x, y, [
    { label: "Edit…", icon: "edit", run: () => setEdit(q) },
    "-",
    { label: "Delete these quotas", icon: "trash", danger: true, run: () => void del(q) },
  ]);
  return (
    <>
      <div className="bk-bar">
        {data && <span className="faint bk-count">{plural(data.length, "entity").replace("entitys", "entities")}</span>}
        <span className="spacer" />
        <button type="button" className="btn sm primary" onClick={() => setEdit("new")}><Icon name="plus" size={12} />New quota…</button>
        <button type="button" className="btn sm ghost icon" title="Refresh" onClick={reload}><Icon name="refresh" size={12} /></button>
      </div>
      <div className="bk-list">
        {err && <div className="rds-err"><ErrLine err={err} /></div>}
        {!data && !err && <div className="dbx-empty"><span className="spinner" /></div>}
        {data && !data.length && <div className="dbx-empty">No client quota yet.</div>}
        {data && data.length > 0 && (
          <table className="bk-tbl">
            <thead><tr><th>For</th>{QUOTA_COLS.map(([k, l]) => <th key={k} className="n">{l}</th>)}<th /></tr></thead>
            <tbody>
              {data.map((q) => (
                <tr key={entityText(q.entity)} onDoubleClick={() => setEdit(q)} onContextMenu={(x) => { x.preventDefault(); menu(q, x.clientX, x.clientY); }}>
                  <td className="mono">{entityText(q.entity)}</td>
                  {QUOTA_COLS.map(([k]) => <td key={k} className="n">{q.values[k] === undefined ? "—" : q.values[k].toLocaleString()}</td>)}
                  <td><button type="button" className="btn sm ghost icon" title="Actions" onClick={(x) => menu(q, x.clientX, x.clientY)}><Icon name="more" size={12} /></button></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      {edit && <QuotaDialog conn={conn} quota={edit === "new" ? undefined : edit} onClose={() => setEdit(undefined)} onSaved={reload} />}
    </>
  );
}

type QuotaKind = "user" | "client-id" | "user+client-id" | "ip";
const kindOf = (es: KafkaQuotaEntity[]): QuotaKind => (es.some((e) => e.type === "ip") ? "ip" : es.length === 2 ? "user+client-id" : es[0]?.type === "client-id" ? "client-id" : "user");

function QuotaDialog({ conn, quota, onClose, onSaved }: { conn: string; quota?: KafkaQuota; onClose(): void; onSaved(): void }) {
  const nameOf = (t: string) => quota?.entity.find((e) => e.type === t)?.name ?? "";
  const [kind, setKind] = useState<QuotaKind>(quota ? kindOf(quota.entity) : "user");
  const [user, setUser] = useState(nameOf("user"));
  const [client, setClient] = useState(nameOf("client-id"));
  const [ip, setIp] = useState(nameOf("ip"));
  const [vals, setVals] = useState<Record<string, string>>(() => Object.fromEntries(Object.entries(quota?.values ?? {}).map(([k, v]) => [k, String(v)])));
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const fixed = !!quota;
  const keys = kind === "ip" ? ["connection_creation_rate"] : ["producer_byte_rate", "consumer_byte_rate", "request_percentage"];
  const part = (type: string, n: string): KafkaQuotaEntity => (n.trim() ? { type, name: n.trim() } : { type });
  const entity = (): KafkaQuotaEntity[] =>
    kind === "ip" ? [part("ip", ip)] : kind === "user" ? [part("user", user)] : kind === "client-id" ? [part("client-id", client)] : [part("user", user), part("client-id", client)];
  const save = async () => {
    const set: Record<string, number | null> = {};
    for (const k of keys) {
      const s = (vals[k] ?? "").trim();
      if (!s) {
        if (quota?.values[k] !== undefined) set[k] = null; // emptied: that quota goes
        continue;
      }
      const n = Number(s);
      if (!Number.isFinite(n) || n < 0) { setErr(`${quotaLabel(k)}: a number of 0 or more`); return; }
      set[k] = n;
    }
    if (!Object.keys(set).length) { setErr("Set at least one quota."); return; }
    setBusy(true);
    setErr(undefined);
    try {
      await api.kafkaSetQuota(conn, { entity: entity(), set });
      done(`Saved the quotas of ${entityText(entity())}`);
      onSaved();
      onClose();
    } catch (e) { setErr(why(e)); } finally { setBusy(false); }
  };
  const nameField = (label: string, v: string, setV: (s: string) => void, ph: string) => (
    <label className="f"><span className="vault-lbl">{label}</span><input className="input mono" value={v} disabled={fixed} spellCheck={false} placeholder={ph} onChange={(x) => setV(x.target.value)} /></label>
  );
  return (
    <Dialog plain title={quota ? `Quotas of ${entityText(quota.entity)}` : "New client quota"} onClose={onClose} onSubmit={() => void save()}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={busy}>{busy ? "Saving…" : "Save"}</button></>}>
      <label className="f"><span className="vault-lbl">For</span>
        <select className="input" value={kind} disabled={fixed} onChange={(x) => setKind(x.target.value as QuotaKind)}>
          <option value="user">A user</option>
          <option value="client-id">A client-id</option>
          <option value="user+client-id">A client-id of a user</option>
          <option value="ip">An IP</option>
        </select>
      </label>
      {(kind === "user" || kind === "user+client-id") && nameField("User", user, setUser, "empty: every user without its own quota")}
      {(kind === "client-id" || kind === "user+client-id") && nameField("Client-id", client, setClient, "empty: every client-id without its own quota")}
      {kind === "ip" && nameField("IP", ip, setIp, "empty: every IP without its own quota")}
      {keys.map((k) => (
        <label key={k} className="f"><span className="vault-lbl">{quotaLabel(k)}</span>
          <input className="input mono" inputMode="decimal" placeholder="not set" value={vals[k] ?? ""} onChange={(x) => setVals((o) => ({ ...o, [k]: x.target.value }))} />
        </label>
      ))}
      <div className="hint">{kind === "ip" ? "Kafka limits only new connections per IP." : "An empty field leaves that quota unset (removed if it was set)."}</div>
      <ErrLine err={err} />
    </Dialog>
  );
}
