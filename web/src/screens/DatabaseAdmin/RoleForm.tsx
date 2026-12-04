// SCR-DBW-ADMIN-ROLES: the form one role is saved from (US-DBS2.6.1 AC5).
import { useState, type FormEvent } from "react";
import type { AdminRole, ConnectionSummary, ConnectionTestResult, RoleGrant, RoleTemplate } from "./api";
import { BROKER_FUNCTIONS, driverLabel, isBrokerDriver } from "./api";
import { FUNCTIONS } from "./functions";

export type GrantDraft = { connection: string; databases: string; functions: string[]; profile: string };

export function draftFromGrant(g: RoleGrant): GrantDraft {
  return { connection: g.connection, databases: g.databases.join(", "), functions: [...g.functions], profile: g.profile };
}

// databases is "*" alone or a non-empty comma-separated list; null is wrong.
export function parseDatabases(text: string): string[] | null {
  const items = text.split(",").map((s) => s.trim()).filter(Boolean);
  if (items.length === 0) return null;
  if (items.includes("*") && items.length > 1) return null;
  return items;
}

/** Whether a grant's connection is a message broker: no databases, and browse and write alone. */
function isBrokerGrant(g: GrantDraft, connections: ConnectionSummary[]): boolean {
  return isBrokerDriver(connections.find((c) => c.id === g.connection)?.driver);
}

/** A loaded grant as the form holds it: a broker's databases are "*" and only what a broker can use stays. */
function normalizeDraft(g: GrantDraft, connections: ConnectionSummary[]): GrantDraft {
  if (!isBrokerGrant(g, connections)) return g;
  const kept = g.functions.filter((f) => BROKER_FUNCTIONS.includes(f));
  return { ...g, databases: "*", functions: kept.length ? kept : ["browse"] };
}

/** A template's functions as a grant of this connection can use them. */
function templateFunctions(g: GrantDraft, template: string[], connections: ConnectionSummary[]): string[] {
  if (!isBrokerGrant(g, connections)) return [...template];
  const kept = template.filter((f) => BROKER_FUNCTIONS.includes(f));
  return kept.length ? kept : ["browse"];
}

export function validateRole(name: string, grants: GrantDraft[], connections: ConnectionSummary[]): string[] {
  const errors: string[] = [];
  if (!name.trim()) errors.push("A role needs a name.");
  if (grants.length === 0) errors.push("A role needs at least one grant.");
  grants.forEach((g, i) => {
    const n = i + 1;
    if (!g.connection) {
      errors.push(`Grant ${n}: choose a connection.`);
      return;
    }
    const conn = connections.find((c) => c.id === g.connection);
    const broker = isBrokerDriver(conn?.driver);
    if (!broker && !parseDatabases(g.databases)) errors.push(`Grant ${n}: databases are * or a comma-separated list of names.`);
    if (g.functions.length === 0) errors.push(`Grant ${n}: choose at least one function.`);
    if (broker && g.functions.some((f) => !BROKER_FUNCTIONS.includes(f))) errors.push(`Grant ${n}: a message broker only uses browse and write.`);
    if (!g.profile) {
      errors.push(`Grant ${n}: choose a profile.`);
    } else if (conn && conn.profiles && !conn.profiles.some((p) => p.name === g.profile)) {
      errors.push(`Grant ${n}: connection ${conn.name} has no profile ${g.profile}.`);
    }
  });
  return errors;
}

export function grantsFromDrafts(grants: GrantDraft[], connections: ConnectionSummary[]): RoleGrant[] {
  return grants.map((g) => ({
    connection: g.connection,
    // A broker has no databases; the server wants "*" on every grant either way.
    databases: isBrokerGrant(g, connections) ? ["*"] : parseDatabases(g.databases) ?? [],
    functions: [...g.functions],
    profile: g.profile,
  }));
}

export function RoleForm({ role, connections, templates, saving, listDatabases, onSave, onCancel }: {
  role?: AdminRole;
  connections: ConnectionSummary[];
  templates: RoleTemplate[];
  saving?: boolean;
  /** The databases a connection's profile sees (API-CONN-TEST), for the picker. */
  listDatabases?: (connection: string) => Promise<ConnectionTestResult[]>;
  onSave(name: string, grants: RoleGrant[]): void;
  onCancel(): void;
}) {
  const [name, setName] = useState(role?.name ?? "");
  const [grants, setGrants] = useState<GrantDraft[]>(role ? role.grants.map((g) => normalizeDraft(draftFromGrant(g), connections)) : []);
  const [errors, setErrors] = useState<string[]>([]);
  const [dbs, setDbs] = useState<Record<number, { loading: boolean; databases?: string[]; error?: string }>>({});

  const adminTemplate = templates.find((t) => t.name === "admin");
  const knownFunctions = Array.from(new Set([...FUNCTIONS, ...(adminTemplate?.functions ?? [])]));

  function blankGrant(): GrantDraft {
    const first = connections[0];
    return { connection: first?.id ?? "", databases: "*", functions: [], profile: first?.profiles?.[0]?.name ?? "" };
  }

  function updateGrant(index: number, patch: Partial<GrantDraft>) {
    setGrants((prev) => prev.map((g, i) => (i === index ? { ...g, ...patch } : g)));
  }

  function clearDatabases(index: number) {
    setDbs((prev) => { const next = { ...prev }; delete next[index]; return next; });
  }

  /** The profiles' databases through API-CONN-TEST: the admin's own test, not the admin's browse grant. */
  async function loadDatabases(index: number) {
    const g = grants[index];
    if (!g?.connection || !listDatabases) return;
    setDbs((prev) => ({ ...prev, [index]: { loading: true } }));
    try {
      const results = await listDatabases(g.connection);
      const mine = results.find((r) => r.profile === g.profile) ?? results[0];
      setDbs((prev) => ({
        ...prev,
        [index]: { loading: false, databases: mine?.databases ?? [], error: mine && !mine.ok ? mine.error ?? "The profile did not answer." : undefined },
      }));
    } catch (err) {
      setDbs((prev) => ({ ...prev, [index]: { loading: false, error: err instanceof Error ? err.message : "The databases could not be listed." } }));
    }
  }

  /** The names a grant already holds; "*" means every database. */
  function namedDatabases(text: string): string[] {
    return text.trim() === "*" ? [] : text.split(",").map((s) => s.trim()).filter(Boolean);
  }

  function setDatabase(index: number, name: string, on: boolean) {
    setGrants((prev) => prev.map((g, i) => {
      if (i !== index) return g;
      const names = namedDatabases(g.databases).filter((d) => d !== name);
      if (on) names.push(name);
      return { ...g, databases: names.join(", ") };
    }));
  }

  function toggleFunction(index: number, fn: string, on: boolean) {
    setGrants((prev) => prev.map((g, i) => {
      if (i !== index) return g;
      const functions = on ? [...g.functions, fn] : g.functions.filter((f) => f !== fn);
      return { ...g, functions };
    }));
  }

  /** Whether a grant already names the connection: its box is ticked. */
  const picked = (id: string) => grants.some((g) => g.connection === id);

  /** Ticks a connection: it gets a grant of its own, starting with browse alone. */
  function toggleConnection(connectionId: string, on: boolean) {
    // Functional updates: ticking two connections in one React batch must not
    // let the second write overwrite the grant the first one added.
    setGrants((prev) => {
      if (!on) return prev.filter((g) => g.connection !== connectionId);
      if (prev.some((g) => g.connection === connectionId)) return prev;
      const conn = connections.find((c) => c.id === connectionId);
      return [...prev, { connection: connectionId, databases: "*", functions: ["browse"], profile: conn?.profiles?.[0]?.name ?? "" }];
    });
  }

  // A template fills every grant, or the first one; a broker keeps the functions it can use.
  function applyTemplate(template: RoleTemplate) {
    if (grants.length === 0) {
      const g = blankGrant();
      setGrants([{ ...g, functions: templateFunctions(g, template.functions, connections) }]);
      return;
    }
    setGrants((prev) => prev.map((g) => ({ ...g, functions: templateFunctions(g, template.functions, connections) })));
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    const next = validateRole(name, grants, connections);
    setErrors(next);
    if (next.length === 0) onSave(name.trim(), grantsFromDrafts(grants, connections));
  }

  return (
    <form className="dbadmin-form dbadmin-form-wide" aria-label={role ? `Edit role ${role.name}` : "New role"} onSubmit={submit}>
      <label>Role name
        <input aria-label="Role name" value={name} onChange={(e) => setName(e.target.value)} />
      </label>

      <div className="dbadmin-actions" role="group" aria-label="Templates">
        <span className="dbadmin-hint">Start from a template:</span>
        {templates.map((t) => (
          <button key={t.name} type="button" className="btn sm" onClick={() => applyTemplate(t)}>
            {t.name.charAt(0).toUpperCase() + t.name.slice(1)}
          </button>
        ))}
      </div>

      <div className="dbadmin-grant-src">
        <span className="dbadmin-grant-lbl">Connections this role may use</span>
        <div className="dbadmin-connlist" role="group" aria-label="Connections this role may use">
          {!connections.length ? <p className="dbadmin-hint">No connection on this server yet — add one under Connections.</p> : null}
          {connections.some((c) => !isBrokerDriver(c.driver)) ? <div className="dbadmin-connlist-head">Databases</div> : null}
          {connections.filter((c) => !isBrokerDriver(c.driver)).map((c) => (
            <ConnCheck key={c.id} c={c} checked={picked(c.id)} onToggle={(on) => toggleConnection(c.id, on)} />
          ))}
          {connections.some((c) => isBrokerDriver(c.driver)) ? <div className="dbadmin-connlist-head">Message brokers</div> : null}
          {connections.filter((c) => isBrokerDriver(c.driver)).map((c) => (
            <ConnCheck key={c.id} c={c} checked={picked(c.id)} onToggle={(on) => toggleConnection(c.id, on)} />
          ))}
        </div>
        {!grants.length && connections.length ? <p className="dbadmin-hint">Tick one or more connections — each gets its own grant below.</p> : null}
      </div>

      {grants.map((g, i) => {
        const n = i + 1;
        const conn = connections.find((c) => c.id === g.connection);
        const profiles = conn?.profiles ?? [];
        const broker = isBrokerDriver(conn?.driver);
        return (
          <fieldset key={`${i}-${g.connection}`} className="dbadmin-grant">
            <legend>Grant {n}{conn ? ` · ${driverLabel(conn.driver)} · ${conn.name}` : " · choose a connection"}</legend>
            <label>Profile
              <select aria-label={`Grant ${n} profile`} value={g.profile} onChange={(e) => { updateGrant(i, { profile: e.target.value }); clearDatabases(i); }}>
                <option value="">Choose a profile…</option>
                {profiles.map((p) => <option key={p.name} value={p.name}>{p.name}{p.readOnly ? " (read only)" : ""}</option>)}
              </select>
            </label>
            {broker ? (
              <p className="dbadmin-note">A message broker holds no databases: this grant covers every topic, stream or queue the connection reaches. Browse lists them; Write publishes, creates and deletes.</p>
            ) : (
              <>
                <label>Databases
                  <input aria-label={`Grant ${n} databases`} value={g.databases} placeholder="* or shop, billing" onChange={(e) => updateGrant(i, { databases: e.target.value })} />
                </label>
                <div className="dbadmin-dblist">
                  <button type="button" className="btn xs" disabled={!g.connection || dbs[i]?.loading} onClick={() => void loadDatabases(i)}>
                    {dbs[i]?.loading ? "Listing…" : "Choose databases…"}
                  </button>
                  {dbs[i]?.error ? <span className="dbadmin-hint">{dbs[i]?.error}</span> : null}
                  {dbs[i]?.databases ? (
                    <div className="dbadmin-checklist">
                      <label className="dbadmin-check">
                        <input type="checkbox" checked={g.databases.trim() === "*"} onChange={(e) => updateGrant(i, { databases: e.target.checked ? "*" : "" })} />
                        All databases (*)
                      </label>
                      {dbs[i]?.databases?.map((db) => (
                        <label key={db} className="dbadmin-check">
                          <input type="checkbox" checked={g.databases.trim() !== "*" && namedDatabases(g.databases).includes(db)} onChange={(e) => setDatabase(i, db, e.target.checked)} />
                          {db}
                        </label>
                      ))}
                      {(dbs[i]?.databases?.length ?? 0) === 0 ? <span className="dbadmin-hint">No database listed — type the names above.</span> : null}
                    </div>
                  ) : null}
                </div>
              </>
            )}
            <div className="dbadmin-checklist" role="group" aria-label={`Grant ${n} functions`}>
              {(broker ? knownFunctions.filter((fn) => BROKER_FUNCTIONS.includes(fn)) : knownFunctions).map((fn) => (
                <label key={fn}>
                  <input type="checkbox" checked={g.functions.includes(fn)} onChange={(e) => toggleFunction(i, fn, e.target.checked)} />
                  {fn}
                </label>
              ))}
            </div>
            {grants.length > 1 ? (
              <button type="button" className="btn sm" onClick={() => setGrants(grants.filter((_, j) => j !== i))}>Remove grant</button>
            ) : null}
          </fieldset>
        );
      })}

      {errors.length ? (
        <ul className="dbadmin-err" role="alert">
          {errors.map((e) => <li key={e}>{e}</li>)}
        </ul>
      ) : null}

      <div className="dbadmin-actions">
        <button type="submit" className="btn primary" disabled={saving}>{saving ? "Saving…" : "Save role"}</button>
        <button type="button" className="btn" onClick={onCancel}>Cancel</button>
      </div>
    </form>
  );
}

/** One connection in the role's list: its driver, its name and where it points; tick it to grant it. */
function ConnCheck({ c, checked, onToggle }: { c: ConnectionSummary; checked: boolean; onToggle(on: boolean): void }) {
  const broker = isBrokerDriver(c.driver);
  const profiles = c.profiles?.length ?? 0;
  const endpoint = c.host ? `${c.host}${c.port ? ":" + c.port : ""}` : c.database || "—";
  return (
    <label className={"dbadmin-connrow" + (checked ? " on" : "")}>
      <input type="checkbox" checked={checked} onChange={(e) => onToggle(e.target.checked)} />
      <span className={"dbadmin-connkind" + (broker ? " broker" : "")} title={broker ? "Message broker" : "Database"}>{driverLabel(c.driver)}</span>
      <span className="dbadmin-conntext">
        <b title={c.name}>{c.name}</b>
        <span className="dbadmin-connsub mono" title={endpoint}>
          {endpoint}
          {profiles ? ` · ${profiles} profile${profiles === 1 ? "" : "s"}` : ""}
        </span>
      </span>
    </label>
  );
}