// SCR-DBW-ADMIN-ROLES: the form one role is saved from (US-DBS2.6.1 AC5).
import { useState, type FormEvent } from "react";
import type { AdminRole, ConnectionSummary, ConnectionTestResult, RoleGrant, RoleTemplate, User } from "./api";
import { driverLabel } from "./api";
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

/** How an engine shapes a grant: what its "databases" are, which functions it takes and why a field may be absent. */
export type GrantShape = { databases: string; hint: string; note?: string; functions?: string[] };

export function grantShape(driver?: string): GrantShape {
  switch (driver) {
    case "kafka":
      return {
        databases: "", hint: "",
        note: "A message broker holds no databases: the grant covers every topic, stream or queue the connection reaches.",
        functions: ["browse", "query", "write", "ddl", "export", "monitor", "security"],
      };
    case "nats":
    case "rabbitmq":
      return {
        databases: "", hint: "",
        note: "A message broker holds no databases: the grant covers every topic, stream or queue the connection reaches.",
        functions: ["browse", "write"],
      };
    case "redis":
      return {
        databases: "", hint: "",
        note: "Redis database numbers are not scoped by a role: the grant covers the whole connection.",
        functions: ["browse", "write"],
      };
    case "s3":
      return {
        databases: "", hint: "",
        note: "Buckets are not scoped by a role: the grant covers every bucket the stored credentials reach.",
        functions: ["browse", "write"],
      };
    case "elasticsearch":
      return { databases: "Indices", hint: "* or index names, such as logs-*" };
    default:
      return { databases: "Databases", hint: "* or shop, billing" };
  }
}

/** The functions a draft keeps for its connection; the first allowed one when none is left. */
function fitFunctions(functions: string[], shape: GrantShape): string[] {
  if (!shape.functions) return functions;
  const kept = functions.filter((f) => shape.functions?.includes(f));
  return kept.length ? kept : [shape.functions[0] ?? "browse"];
}

/** A draft as its connection's engine takes it: no databases where a role cannot scope them. */
function fitDraft(g: GrantDraft, connections: ConnectionSummary[]): GrantDraft {
  const shape = grantShape(connections.find((c) => c.id === g.connection)?.driver);
  return { ...g, databases: shape.databases ? g.databases : "*", functions: fitFunctions(g.functions, shape) };
}

/** What a grant still needs before it can be kept; null when it is fine. */
export function validateGrant(g: GrantDraft, connections: ConnectionSummary[]): string | null {
  const conn = connections.find((c) => c.id === g.connection);
  if (!conn) return "Choose a connection.";
  const shape = grantShape(conn.driver);
  if (shape.databases && !parseDatabases(g.databases)) return `${shape.databases} are * or a comma-separated list of names.`;
  if (g.functions.length === 0) return "Choose at least one function.";
  if (shape.functions && g.functions.some((f) => !shape.functions?.includes(f))) return `This connection only uses ${shape.functions.join(", ")}.`;
  if (!g.profile) return "Choose a profile.";
  if (conn.profiles && !conn.profiles.some((p) => p.name === g.profile)) return `Connection ${conn.name} has no profile ${g.profile}.`;
  return null;
}

export function validateRole(name: string, grants: GrantDraft[], connections: ConnectionSummary[]): string[] {
  const errors: string[] = [];
  if (!name.trim()) errors.push("A role needs a name.");
  if (grants.length === 0) errors.push("A role needs at least one connection.");
  grants.forEach((g, i) => {
    const problem = validateGrant(g, connections);
    if (problem) errors.push(`Connection ${i + 1}: ${problem}`);
  });
  return errors;
}

export function grantsFromDrafts(grants: GrantDraft[]): RoleGrant[] {
  return grants.map((g) => ({
    connection: g.connection,
    databases: parseDatabases(g.databases) ?? [],
    functions: [...g.functions],
    profile: g.profile,
  }));
}

type RoleTab = "connections" | "users";

/** The grant a modal is adding (index null) or editing (its index), with the databases the picker listed. */
type GrantEditor = { index: number | null; draft: GrantDraft; loading?: boolean; databases?: string[]; error?: string };

export function RoleForm({ role, connections, users = [], templates, saving, listDatabases, onSave, onCancel, onAssign, onUnassign }: {
  role?: AdminRole;
  connections: ConnectionSummary[];
  users?: User[];
  templates: RoleTemplate[];
  saving?: boolean;
  /** The databases a connection's profile sees (API-CONN-TEST), for the picker. */
  listDatabases?: (connection: string) => Promise<ConnectionTestResult[]>;
  onSave(name: string, grants: RoleGrant[]): void;
  onCancel(): void;
  /** Assigns a user to a saved role, or removes them (API-ROLE-ASSIGN). */
  onAssign?(roleId: string, userId: string): Promise<void>;
  onUnassign?(roleId: string, userId: string): Promise<void>;
}) {
  const [name, setName] = useState(role?.name ?? "");
  const [grants, setGrants] = useState<GrantDraft[]>(role ? role.grants.map(draftFromGrant) : []);
  const [tab, setTab] = useState<RoleTab>("connections");
  const [errors, setErrors] = useState<string[]>([]);
  const [editor, setEditor] = useState<GrantEditor | null>(null);
  const [editorError, setEditorError] = useState("");
  const [removing, setRemoving] = useState<number | null>(null);
  const [assigned, setAssigned] = useState(role?.assignments.users ?? []);
  const [assignTo, setAssignTo] = useState("");
  const [unassigning, setUnassigning] = useState<{ id: string; email: string } | null>(null);
  const [userBusy, setUserBusy] = useState(false);
  const [userError, setUserError] = useState("");
  const [notice, setNotice] = useState("");

  const adminTemplate = templates.find((t) => t.name === "admin");
  const knownFunctions = Array.from(new Set([...FUNCTIONS, ...(adminTemplate?.functions ?? [])]));
  const profilesOf = (connectionId: string) => connections.find((c) => c.id === connectionId)?.profiles ?? [];
  const canAssign = Boolean(role && onAssign && onUnassign);
  const assignable = users.filter((u) => !u.disabled && !assigned.some((a) => a.id === u.id));
  /** The connections the role does not name yet; the grant being edited may keep its own. */
  const availableConnections = (except: number | null) => connections.filter((c) => !grants.some((g, i) => i !== except && g.connection === c.id));

  function openAdd() {
    const first = availableConnections(null)[0];
    if (!first) return;
    setEditorError("");
    setEditor({
      index: null,
      draft: fitDraft({ connection: first?.id ?? "", databases: "*", functions: ["browse"], profile: first?.profiles?.[0]?.name ?? "" }, connections),
    });
  }

  function openEdit(index: number) {
    const g = grants[index];
    setEditorError("");
    setEditor({ index, draft: fitDraft({ ...g, functions: [...g.functions] }, connections) });
  }

  function patchDraft(patch: Partial<GrantDraft>) {
    setEditor((prev) => (prev ? { ...prev, draft: { ...prev.draft, ...patch } } : prev));
  }

  function chooseConnection(connectionId: string) {
    const conn = connections.find((c) => c.id === connectionId);
    const shape = grantShape(conn?.driver);
    setEditor((prev) => (prev ? {
      ...prev,
      draft: {
        ...prev.draft,
        connection: connectionId,
        profile: conn?.profiles?.[0]?.name ?? "",
        databases: shape.databases ? prev.draft.databases : "*",
        functions: fitFunctions(prev.draft.functions, shape),
      },
    } : prev));
  }

  /** The names a grant already holds; "*" means every database. */
  function namedDatabases(text: string): string[] {
    return text.trim() === "*" ? [] : text.split(",").map((s) => s.trim()).filter(Boolean);
  }

  function setDatabase(name: string, on: boolean) {
    setEditor((prev) => {
      if (!prev) return prev;
      const names = namedDatabases(prev.draft.databases).filter((d) => d !== name);
      if (on) names.push(name);
      return { ...prev, draft: { ...prev.draft, databases: names.join(", ") } };
    });
  }

  function toggleFunction(fn: string, on: boolean) {
    setEditor((prev) => {
      if (!prev) return prev;
      const functions = on ? [...prev.draft.functions, fn] : prev.draft.functions.filter((f) => f !== fn);
      return { ...prev, draft: { ...prev.draft, functions } };
    });
  }

  /** The database names the chosen profile sees, through the admin's own test (API-CONN-TEST). */
  async function loadDatabases() {
    if (!editor?.draft.connection || !listDatabases) return;
    const connection = editor.draft.connection;
    setEditor((prev) => (prev ? { ...prev, loading: true, error: undefined } : prev));
    try {
      const results = await listDatabases(connection);
      const mine = results.find((r) => r.profile === editor.draft.profile) ?? results[0];
      setEditor((prev) => (prev && prev.draft.connection === connection
        ? { ...prev, loading: false, databases: mine?.databases ?? [], error: mine && !mine.ok ? mine.error ?? "The profile did not answer." : undefined }
        : prev));
    } catch (err) {
      setEditor((prev) => (prev && prev.draft.connection === connection
        ? { ...prev, loading: false, error: err instanceof Error ? err.message : "The databases could not be listed." }
        : prev));
    }
  }

  function saveGrant() {
    if (!editor) return;
    if (grants.some((g, i) => i !== editor.index && g.connection === editor.draft.connection)) {
      setEditorError("This connection is already in the role.");
      return;
    }
    const problem = validateGrant(editor.draft, connections);
    if (problem) { setEditorError(problem); return; }
    const draft = { ...editor.draft, functions: [...editor.draft.functions] };
    setGrants((prev) => (editor.index === null ? [...prev, draft] : prev.map((g, i) => (i === editor.index ? draft : g))));
    setEditor(null);
    setEditorError("");
  }

  function removeGrant(index: number) {
    setGrants((prev) => prev.filter((_, i) => i !== index));
    setRemoving(null);
  }

  async function assignNow() {
    if (!role || !onAssign || !assignTo) return;
    const user = users.find((u) => u.id === assignTo);
    if (!user) return;
    setUserBusy(true); setUserError(""); setNotice("");
    try {
      await onAssign(role.id, user.id);
      setAssigned((prev) => [...prev, { id: user.id, email: user.email }]);
      setAssignTo("");
      setNotice(`${user.email} assigned.`);
    } catch (err) {
      setUserError(err instanceof Error ? err.message : "The user could not be assigned.");
    } finally {
      setUserBusy(false);
    }
  }

  async function unassignNow() {
    if (!role || !onUnassign || !unassigning) return;
    const user = unassigning;
    setUserBusy(true); setUserError(""); setNotice("");
    try {
      await onUnassign(role.id, user.id);
      setAssigned((prev) => prev.filter((a) => a.id !== user.id));
      setUnassigning(null);
      setNotice(`${user.email} removed.`);
    } catch (err) {
      setUserError(err instanceof Error ? err.message : "The user could not be removed.");
    } finally {
      setUserBusy(false);
    }
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    const next = validateRole(name, grants, connections);
    setErrors(next);
    if (next.length === 0) onSave(name.trim(), grantsFromDrafts(grants));
  }

  const editorShape = grantShape(connections.find((c) => c.id === editor?.draft.connection)?.driver);
  const editorFunctions = editorShape.functions ? knownFunctions.filter((fn) => editorShape.functions?.includes(fn)) : knownFunctions;
  const editingIndex = editor?.index ?? null;
  /** What the modal's Connection select offers: never a connection the role already names. */
  const connectionChoices = connections.filter((c) => !grants.some((g, i) => i !== editingIndex && g.connection === c.id));

  return (
    <form className="dbadmin-form dbadmin-form-wide dbadmin-roleform" aria-label={role ? `Edit role ${role.name}` : "New role"} onSubmit={submit}>
      <label>Role name
        <input aria-label="Role name" value={name} onChange={(e) => setName(e.target.value)} />
      </label>

      <div className="dbadmin-role-tabs" role="tablist" aria-label="Role">
        <button type="button" role="tab" aria-selected={tab === "connections"} className={tab === "connections" ? "on" : ""} onClick={() => setTab("connections")}>Connections ({grants.length})</button>
        <button type="button" role="tab" aria-selected={tab === "users"} className={tab === "users" ? "on" : ""} onClick={() => setTab("users")}>Users ({assigned.length})</button>
      </div>

      {tab === "connections" ? (
        <section className="dbadmin-role-tab" aria-label="Connections of this role">
          <div className="dbadmin-actions">
            <button type="button" className="btn primary sm" onClick={openAdd} disabled={!availableConnections(null).length} title={connections.length && !availableConnections(null).length ? "Every connection is already in this role." : undefined}>Add connection…</button>
          </div>
          {!connections.length ? <p className="dbadmin-hint">No connection on this server yet — an admin adds them under Connections.</p> : null}
          {grants.length === 0 ? <p className="dbadmin-hint">No connection yet — add one; without a connection the role can do nothing.</p> : (
            <ul className="dbadmin-grantlist">
              {grants.map((g, i) => {
                const conn = connections.find((c) => c.id === g.connection);
                const shape = grantShape(conn?.driver);
                return (
                  <li key={`${i}-${g.connection}`} className="dbadmin-grantrow">
                    <span className="dbadmin-connkind">{driverLabel(conn?.driver)}</span>
                    <span className="dbadmin-grantname">
                      <b>{conn?.name ?? g.connection}</b>
                      <span className="dbadmin-grantmeta">{g.profile || "no profile"}{shape.databases ? ` · ${g.databases || "no database"}` : ""} · {g.functions.join(", ")}</span>
                    </span>
                    <span className="dbadmin-actions">
                      <button type="button" className="btn xs" onClick={() => openEdit(i)}>Edit</button>
                      <button type="button" className="btn xs" onClick={() => setRemoving(i)}>Remove</button>
                    </span>
                  </li>
                );
              })}
            </ul>
          )}
        </section>
      ) : null}

      {tab === "users" ? (
        <section className="dbadmin-role-tab" aria-label="Users of this role">
          {!role ? <p className="dbadmin-hint">Save the role first: users can be assigned once it exists.</p> : (
            <>
              <div className="dbadmin-actions">
                <select aria-label="User to assign" value={assignTo} onChange={(e) => setAssignTo(e.target.value)} disabled={!canAssign || userBusy}>
                  <option value="">Choose a user…</option>
                  {assignable.map((u) => <option key={u.id} value={u.id}>{u.email}</option>)}
                </select>
                <button type="button" className="btn sm" disabled={!canAssign || userBusy || !assignTo} onClick={() => void assignNow()}>Assign</button>
              </div>
              {userError ? <p className="dbadmin-err" role="alert">{userError}</p> : null}
              {notice ? <p className="dbadmin-ok" role="status">{notice}</p> : null}
              {assigned.length === 0 ? <p className="dbadmin-hint">No user holds this role yet.</p> : (
                <ul className="dbadmin-grantlist">
                  {assigned.map((u) => (
                    <li key={u.id} className="dbadmin-grantrow">
                      <span className="dbadmin-grantname"><b>{u.email}</b></span>
                      <span className="dbadmin-actions">
                        <button type="button" className="btn xs" disabled={!canAssign || userBusy} onClick={() => setUnassigning(u)}>Remove</button>
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </>
          )}
        </section>
      ) : null}

      {errors.length ? (
        <ul className="dbadmin-err" role="alert">
          {errors.map((e) => <li key={e}>{e}</li>)}
        </ul>
      ) : null}

      <div className="dbadmin-actions">
        <button type="submit" className="btn primary" disabled={saving}>{saving ? "Saving…" : "Save role"}</button>
        <button type="button" className="btn" onClick={onCancel}>Cancel</button>
      </div>

      {editor ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog dbadmin-grant-dialog" role="dialog" aria-modal="true" aria-label={editor.index === null ? "Add a connection" : "Edit the connection"}>
            <h3>{editor.index === null ? "Add a connection" : "Edit the connection"}</h3>
            <label>Connection
              <select aria-label="Grant connection" value={editor.draft.connection} onChange={(e) => chooseConnection(e.target.value)}>
                <option value="">Choose a connection…</option>
                {connectionChoices.map((c) => <option key={c.id} value={c.id}>{driverLabel(c.driver)} · {c.name}</option>)}
              </select>
            </label>
            <label>Profile
              <select aria-label="Grant profile" value={editor.draft.profile} onChange={(e) => patchDraft({ profile: e.target.value })}>
                <option value="">Choose a profile…</option>
                {profilesOf(editor.draft.connection).map((p) => <option key={p.name} value={p.name}>{p.name}{p.readOnly ? " (read only)" : ""}</option>)}
              </select>
            </label>
            {editorShape.databases ? (
              <>
                <label>{editorShape.databases}
                  <input aria-label="Grant databases" value={editor.draft.databases} placeholder={editorShape.hint} onChange={(e) => patchDraft({ databases: e.target.value })} />
                </label>
                <div className="dbadmin-actions">
                  <button type="button" className="btn xs" disabled={!editor.draft.connection || editor.loading} onClick={() => void loadDatabases()}>
                    {editor.loading ? "Listing…" : `Choose ${editorShape.databases.toLowerCase()}…`}
                  </button>
                  {editor.error ? <span className="dbadmin-hint">{editor.error}</span> : null}
                </div>
                {editor.databases ? (
                  <div className="dbadmin-checklist">
                    <label className="dbadmin-check">
                      <input type="checkbox" checked={editor.draft.databases.trim() === "*"} onChange={(e) => patchDraft({ databases: e.target.checked ? "*" : "" })} />
                      All {editorShape.databases.toLowerCase()} (*)
                    </label>
                    {editor.databases.map((db) => (
                      <label key={db} className="dbadmin-check">
                        <input type="checkbox" checked={editor.draft.databases.trim() !== "*" && namedDatabases(editor.draft.databases).includes(db)} onChange={(e) => setDatabase(db, e.target.checked)} />
                        {db}
                      </label>
                    ))}
                    {editor.databases.length === 0 ? <span className="dbadmin-hint">Nothing listed — type the names above.</span> : null}
                  </div>
                ) : null}
              </>
            ) : <p className="dbadmin-note">{editorShape.note}</p>}
            {editor.index === null && templates.length ? (
              <div className="dbadmin-actions" role="group" aria-label="Templates">
                <span className="dbadmin-hint">Functions from a template:</span>
                {templates.map((t) => (
                  <button key={t.name} type="button" className="btn xs" onClick={() => patchDraft({ functions: fitFunctions([...t.functions], editorShape) })}>
                    {t.name.charAt(0).toUpperCase() + t.name.slice(1)}
                  </button>
                ))}
              </div>
            ) : null}
            <div className="dbadmin-checklist" role="group" aria-label="Grant functions">
              {editorFunctions.map((fn) => (
                <label key={fn}>
                  <input type="checkbox" checked={editor.draft.functions.includes(fn)} onChange={(e) => toggleFunction(fn, e.target.checked)} />
                  {fn}
                </label>
              ))}
            </div>
            {editorError ? <p className="dbadmin-err" role="alert">{editorError}</p> : null}
            <div className="acts">
              <button type="button" className="btn sm" onClick={() => { setEditor(null); setEditorError(""); }}>Cancel</button>
              <button type="button" className="btn primary sm" onClick={saveGrant}>{editor.index === null ? "Add" : "Save"}</button>
            </div>
          </div>
        </div>
      ) : null}

      {removing !== null ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog" role="dialog" aria-modal="true" aria-label="Remove the connection">
            <h3>Remove {connections.find((c) => c.id === grants[removing]?.connection)?.name ?? "this connection"}?</h3>
            <p>The role loses this connection when you save it.</p>
            <div className="acts">
              <button type="button" className="btn sm" onClick={() => setRemoving(null)}>Cancel</button>
              <button type="button" className="btn primary sm" onClick={() => removeGrant(removing)}>Remove</button>
            </div>
          </div>
        </div>
      ) : null}

      {unassigning ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog" role="dialog" aria-modal="true" aria-label={`Remove ${unassigning.email}`}>
            <h3>Remove {unassigning.email} from this role?</h3>
            <p>The change applies at once; their database sessions that lose permission close.</p>
            <div className="acts">
              <button type="button" className="btn sm" disabled={userBusy} onClick={() => setUnassigning(null)}>Cancel</button>
              <button type="button" className="btn primary sm" disabled={userBusy} onClick={() => void unassignNow()}>Remove</button>
            </div>
          </div>
        </div>
      ) : null}
    </form>
  );
}