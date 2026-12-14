// SCR-DBW-ADMIN-ROLES: create, edit and delete roles and assign them to a
// user or a team (US-DBS2.6.1 AC5, AC6), and the server-wide share switch
// (API-SHARE-SETTINGS, US-P4.1.1).
import { useCallback, useEffect, useState } from "react";
import { adminApi } from "./api";
import type { AdminApi, AdminRole, ConnectionSummary, RoleGrant, RoleTemplate, User } from "./api";
import { driverLabel } from "./api";
import { Screen, ServerError } from "./parts";
import { RoleForm } from "./RoleForm";

export function RolesPanel({ api = adminApi }: { api?: AdminApi }) {
  const [roles, setRoles] = useState<AdminRole[] | null>(null);
  const [templates, setTemplates] = useState<RoleTemplate[]>([]);
  const [connections, setConnections] = useState<ConnectionSummary[]>([]);
  const [users, setUsers] = useState<User[]>([]);
  const [loadError, setLoadError] = useState("");
  const [actionError, setActionError] = useState("");
  const [notice, setNotice] = useState("");
  const [editing, setEditing] = useState<AdminRole | null | undefined>(undefined);
  const [saving, setSaving] = useState(false);
  const [deleting, setDeleting] = useState<AdminRole | null>(null);
  const [adding, setAdding] = useState<{ role: AdminRole; picked: string[]; q: string } | null>(null);
  const [assignBusy, setAssignBusy] = useState(false);
  const [busy, setBusy] = useState(false);
  const [share, setShare] = useState<boolean | null>(null);

  const load = useCallback(async () => {
    setLoadError("");
    try {
      const [roleList, conns, userList, shareOn] = await Promise.all([api.roles(), api.connections(), api.users(), api.shareEnabled()]);
      setShare(shareOn);
      setRoles(roleList.roles);
      setTemplates(roleList.templates);
      setConnections(conns);
      setUsers(userList.users);
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : "The roles could not be loaded.");
    }
  }, [api]);

  useEffect(() => { void load(); }, [load]);

  function connectionName(id: string): string {
    return connections.find((c) => c.id === id)?.name ?? id;
  }

  async function save(name: string, grants: RoleGrant[]) {
    setSaving(true);
    setActionError("");
    try {
      const saved = await api.saveRole(editing?.id, name, grants);
      setNotice(`Role ${saved.name} saved.`);
      setEditing(undefined);
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "The role could not be saved.");
    } finally {
      setSaving(false);
    }
  }

  async function toggleShare(on: boolean) {
    setActionError("");
    try {
      setShare(await api.setShareEnabled(on));
      setNotice(on ? "Share links are on: people share on the connections their roles allow." : "Share links are off: no share can be created and every share link stops opening.");
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "The share switch could not be saved.");
    }
  }

  async function deleteNow() {
    if (!deleting) return;
    setBusy(true);
    try {
      await api.deleteRole(deleting.id);
      setNotice(`Role ${deleting.name} deleted.`);
      setDeleting(null);
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "The role could not be deleted.");
    } finally {
      setBusy(false);
    }
  }

  /** The users a role does not hold yet; disabled accounts stay out. */
  const addable = (role: AdminRole) => users.filter((u) => !u.disabled && !role.assignments.users.some((a) => a.id === u.id));

  function openAddUsers(role: AdminRole) {
    setActionError("");
    setAdding({ role, picked: [], q: "" });
  }

  async function addUsersNow() {
    if (!adding || adding.picked.length === 0) return;
    const { role, picked } = adding;
    setAssignBusy(true);
    setActionError("");
    try {
      for (const userId of picked) await api.assignRole(role.id, { userId });
      setNotice(`${role.name}: ${picked.length} user${picked.length === 1 ? "" : "s"} added.`);
      setAdding(null);
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "The users could not be added.");
    } finally {
      setAssignBusy(false);
    }
  }

  const addCandidates = adding ? addable(adding.role).filter((u) => u.email.toLowerCase().includes(adding.q.trim().toLowerCase())) : [];

  return (
    <Screen id="SCR-DBW-ADMIN-ROLES" className="dbadmin-panel">
      <header className="dbadmin-panel-head">
        <div className="dbadmin-headtext">
          <h2>Roles</h2>
          <p className="dbadmin-note">Guardrails for this tool. The database user behind each profile is the real limit — give every purpose its own database user and connection.</p>
        </div>
        <div className="dbadmin-actions">
          <label className="dbadmin-check" title="One switch for the whole server. Roles grant share and share_public per connection.">
            <input type="checkbox" aria-label="Share links" checked={share === true} disabled={share === null} onChange={(e) => void toggleShare(e.target.checked)} />
            Share links
          </label>
          <button type="button" className="btn primary sm" onClick={() => { setActionError(""); setEditing(null); }}>New role</button>
        </div>
      </header>

      {actionError ? <p className="dbadmin-err" role="alert">{actionError}</p> : null}
      {notice ? <p className="dbadmin-ok" role="status">{notice}</p> : null}

      {editing !== undefined ? (
        <RoleForm
          role={editing ?? undefined}
          connections={connections}
          users={users}
          templates={templates}
          saving={saving}
          listDatabases={(id) => api.testConnection(id)}
          onSave={(name, grants) => void save(name, grants)}
          onCancel={() => setEditing(undefined)}
          onAssign={async (roleId, userId) => { await api.assignRole(roleId, { userId }); await load(); }}
          onUnassign={async (roleId, userId) => { await api.unassignRole(roleId, { userId }); await load(); }}
        />
      ) : null}

      {loadError ? <ServerError message={loadError} onRetry={() => void load()} /> : null}
      {roles === null && !loadError ? <p className="dbadmin-hint">Loading roles…</p> : null}

      {roles ? (
        <table className="dbadmin-table dbadmin-roles">
          <thead>
            <tr><th>Role</th><th>Connections</th><th>Actions</th></tr>
          </thead>
          <tbody>
            {roles.map((role) => (
              <tr key={role.id}>
                <td>{role.name}</td>
                <td>
                  <div className="dbadmin-connlinks">
                    {role.grants.map((g, i) => {
                      const conn = connections.find((c) => c.id === g.connection);
                      return (
                        <span key={i} className="dbadmin-connlink" title={`${g.profile} · ${g.databases.join(", ")} · ${g.functions.join(", ")}`}>
                          <b>{connectionName(g.connection)}</b>
                          <span className="dbadmin-connlink-driver">{driverLabel(conn?.driver)}</span>
                        </span>
                      );
                    })}
                    {role.grants.length === 0 ? <span className="dbadmin-hint">No connection</span> : null}
                  </div>
                </td>
                <td>
                  <div className="dbadmin-actions">
                    <button type="button" className="btn sm" onClick={() => openAddUsers(role)}>Add user</button>
                    <button type="button" className="btn sm" onClick={() => { setActionError(""); setEditing(role); }}>Edit</button>
                    <button type="button" className="btn sm" onClick={() => setDeleting(role)}>Delete</button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
      {roles && roles.length === 0 ? <p className="dbadmin-hint">No role yet.</p> : null}

      {adding ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog dbadmin-user-dialog" role="dialog" aria-modal="true" aria-label={`Add users to ${adding.role.name}`}>
            <h3>Add users to {adding.role.name}</h3>
            <label>Search users
              <input aria-label="Search users" value={adding.q} placeholder="Search by email" onChange={(e) => setAdding({ ...adding, q: e.target.value })} />
            </label>
            <div className="dbadmin-userpick" role="group" aria-label="Users to add">
              {addCandidates.map((u) => (
                <label key={u.id} className="dbadmin-check">
                  <input type="checkbox" checked={adding.picked.includes(u.id)} onChange={(e) => setAdding({ ...adding, picked: e.target.checked ? [...adding.picked, u.id] : adding.picked.filter((id) => id !== u.id) })} />
                  {u.email}
                </label>
              ))}
              {addCandidates.length === 0 ? <span className="dbadmin-hint">{adding.q.trim() ? "No user matches that search." : "No user left to add: everyone already holds this role."}</span> : null}
            </div>
            <div className="acts">
              <button type="button" className="btn sm" disabled={assignBusy} onClick={() => setAdding(null)}>Cancel</button>
              <button type="button" className="btn primary sm" disabled={assignBusy || adding.picked.length === 0} onClick={() => void addUsersNow()}>
                {assignBusy ? "Adding…" : `Add ${adding.picked.length || ""}`.trim()}
              </button>
            </div>
          </div>
        </div>
      ) : null}

      {deleting ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog" role="dialog" aria-modal="true" aria-label={`Delete role ${deleting.name}`}>
            <h3>Delete role {deleting.name}?</h3>
            <p>Users lose these grants; sessions that lose permission close.</p>
            <div className="acts">
              <button type="button" className="btn sm" disabled={busy} onClick={() => setDeleting(null)}>Cancel</button>
              <button type="button" className="btn primary sm" disabled={busy} onClick={() => void deleteNow()}>Delete role</button>
            </div>
          </div>
        </div>
      ) : null}

    </Screen>
  );
}