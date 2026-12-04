// SCR-DBW-ADMIN-ROLES: create, edit and delete roles and assign them to a
// user or a team (US-DBS2.6.1 AC5, AC6).
import { useCallback, useEffect, useState } from "react";
import { adminApi } from "./api";
import type { AdminApi, AdminRole, ConnectionSummary, RoleGrant, RoleTemplate, User } from "./api";
import { driverLabel, isBrokerDriver } from "./api";
import { Screen, ServerError } from "./parts";
import { RoleForm } from "./RoleForm";

type Unassign = { role: AdminRole; id: string; name: string };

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
  const [unassigning, setUnassigning] = useState<Unassign | null>(null);
  const [assigning, setAssigning] = useState<{ roleId: string; target: string } | null>(null);
  const [assignBusy, setAssignBusy] = useState(false);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    setLoadError("");
    try {
      const [roleList, conns, userList] = await Promise.all([api.roles(), api.connections(), api.users()]);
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

  /** Opens the assign dialog on a role (the first one, or the row's). */
  function openAssign(roleId?: string) {
    setActionError("");
    setAssigning({ roleId: roleId ?? roles?.[0]?.id ?? "", target: "" });
  }

  async function assignNow() {
    if (!assigning) return;
    const role = roles?.find((r) => r.id === assigning.roleId);
    const userId = assigning.target;
    if (!role || !userId) {
      setActionError("Choose a role and a user.");
      return;
    }
    setAssignBusy(true);
    setActionError("");
    try {
      await api.assignRole(role.id, { userId });
      setNotice(`${role.name} assigned.`);
      setAssigning(null);
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "The role could not be assigned.");
    } finally {
      setAssignBusy(false);
    }
  }

  async function unassignNow() {
    if (!unassigning) return;
    setBusy(true);
    try {
      await api.unassignRole(unassigning.role.id, { userId: unassigning.id });
      setNotice(`${unassigning.role.name} unassigned from ${unassigning.name}.`);
      setUnassigning(null);
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "The role could not be unassigned.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Screen id="SCR-DBW-ADMIN-ROLES" className="dbadmin-panel">
      <header className="dbadmin-panel-head">
        <div className="dbadmin-headtext">
          <h2>Roles</h2>
          <p className="dbadmin-note">Guardrails for this tool. The database user behind each profile is the real limit — give every purpose its own database user and connection.</p>
        </div>
        <div className="dbadmin-actions">
          <button type="button" className="btn sm" disabled={!roles?.length} onClick={() => openAssign()}>Assign role…</button>
          <button type="button" className="btn primary sm" onClick={() => { setActionError(""); setEditing(null); }}>New role</button>
        </div>
      </header>

      {actionError ? <p className="dbadmin-err" role="alert">{actionError}</p> : null}
      {notice ? <p className="dbadmin-ok" role="status">{notice}</p> : null}

      {editing !== undefined ? (
        <RoleForm
          role={editing ?? undefined}
          connections={connections}
          templates={templates}
          saving={saving}
          listDatabases={(id) => api.testConnection(id)}
          onSave={(name, grants) => void save(name, grants)}
          onCancel={() => setEditing(undefined)}
        />
      ) : null}

      {loadError ? <ServerError message={loadError} onRetry={() => void load()} /> : null}
      {roles === null && !loadError ? <p className="dbadmin-hint">Loading roles…</p> : null}

      {roles ? (
        <table className="dbadmin-table dbadmin-roles">
          <thead>
            <tr><th>Role</th><th>Grants</th><th>Assigned to</th><th>Actions</th></tr>
          </thead>
          <tbody>
            {roles.map((role) => (
              <tr key={role.id}>
                <td>{role.name}</td>
                <td>
                  <div className="dbadmin-grants">
                    {role.grants.map((g, i) => {
                      const conn = connections.find((c) => c.id === g.connection);
                      const broker = isBrokerDriver(conn?.driver);
                      return (
                        <span key={i} className="dbadmin-grantchip" title={`${driverLabel(conn?.driver)} · ${g.functions.join(", ")}`}>
                          <b>{connectionName(g.connection)}</b>
                          {broker
                            ? <span className="dbadmin-grantkind">{driverLabel(conn?.driver)}</span>
                            : <span className="dbadmin-grantdb">{g.databases.join(", ")}</span>}
                          <span className="dbadmin-grantprofile">{g.profile}</span>
                          <span className="dbadmin-grantfns">{g.functions.join(" ")}</span>
                        </span>
                      );
                    })}
                  </div>
                </td>
                <td>
                  <ul className="dbadmin-list">
                    {role.assignments.users.map((u) => (
                      <li key={u.id}>
                        {u.email}
                        <button type="button" className="btn xs" aria-label={`Unassign ${role.name} from ${u.email}`} onClick={() => setUnassigning({ role, id: u.id, name: u.email })}>Remove</button>
                      </li>
                    ))}
                    {role.assignments.users.length === 0 ? <li>—</li> : null}
                  </ul>
                </td>
                <td>
                  <div className="dbadmin-actions">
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

      {assigning ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog" role="dialog" aria-modal="true" aria-label="Assign a role">
            <h3>Assign a role</h3>
            <label>Role
              <select value={assigning.roleId} onChange={(e) => setAssigning({ ...assigning, roleId: e.target.value })}>
                {(roles ?? []).map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
              </select>
            </label>
            <label>Assign to
              <select value={assigning.target} onChange={(e) => setAssigning({ ...assigning, target: e.target.value })}>
                <option value="">Choose a user…</option>
                {users.map((u) => <option key={u.id} value={u.id}>{u.email}</option>)}
              </select>
            </label>
            <div className="acts">
              <button type="button" className="btn sm" disabled={assignBusy} onClick={() => setAssigning(null)}>Cancel</button>
              <button type="button" className="btn primary sm" disabled={assignBusy || !assigning.roleId || !assigning.target} onClick={() => void assignNow()}>Assign</button>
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

      {unassigning ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog" role="dialog" aria-modal="true" aria-label={`Remove ${unassigning.role.name} from ${unassigning.name}`}>
            <h3>Remove {unassigning.role.name} from {unassigning.name}?</h3>
            <p>Takes effect on the next request; sessions that lose permission close.</p>
            <div className="acts">
              <button type="button" className="btn sm" disabled={busy} onClick={() => setUnassigning(null)}>Cancel</button>
              <button type="button" className="btn primary sm" disabled={busy} onClick={() => void unassignNow()}>Remove role</button>
            </div>
          </div>
        </div>
      ) : null}
    </Screen>
  );
}