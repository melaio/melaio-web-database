// SCR-DBW-ADMIN-USERS: list, invite and disable users (US-DBS2.6.1 AC3).
import { useCallback, useEffect, useMemo, useState } from "react";
import { adminApi } from "./api";
import type { AdminApi, AdminRole, InviteCreated, User } from "./api";
import { Screen, ServerError } from "./parts";

export function UsersPanel({ me, api = adminApi }: { me: { id: string; mailConfigured: boolean }; api?: AdminApi }) {
  const [users, setUsers] = useState<User[] | null>(null);
  const [roles, setRoles] = useState<AdminRole[]>([]);
  const [loadError, setLoadError] = useState("");
  const [actionError, setActionError] = useState("");
  const [notice, setNotice] = useState("");
  const [search, setSearch] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [asAdmin, setAsAdmin] = useState(false);
  const [creating, setCreating] = useState(false);
  const [adding, setAdding] = useState(false);
  const [addError, setAddError] = useState("");
  const [inviteEmail, setInviteEmail] = useState("");
  const [invite, setInvite] = useState<InviteCreated | null>(null);
  const [inviting, setInviting] = useState(false);
  const [confirming, setConfirming] = useState<{ user: User; action: "disable" | "delete" } | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    setLoadError("");
    try {
      const [listed, roleList] = await Promise.all([api.users(), api.roles()]);
      setUsers(listed.users);
      setRoles(roleList.roles);
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : "The users could not be loaded.");
    }
  }, [api]);

  useEffect(() => { void load(); }, [load]);

  const activeAdmins = (users ?? []).filter((u) => u.isAdmin && !u.disabled).length;
  const rolesOf = useMemo(() => {
    const map = new Map<string, string[]>();
    for (const role of roles) {
      for (const u of role.assignments.users) map.set(u.id, [...(map.get(u.id) ?? []), role.name]);
    }
    return map;
  }, [roles]);
  const shown = (users ?? []).filter((u) => u.email.toLowerCase().includes(search.trim().toLowerCase()));

  function disableReason(u: User): string | undefined {
    if (u.id === me.id) return "You cannot disable your own account.";
    if (u.isAdmin && !u.disabled && activeAdmins <= 1) return "The last active administrator cannot be disabled.";
    return undefined;
  }

  function deleteReason(u: User): string | undefined {
    if (u.id === me.id) return "You cannot delete your own account.";
    if (u.isAdmin && !u.disabled && activeAdmins <= 1) return "The last active administrator cannot be deleted.";
    return undefined;
  }

  function ask(user: User, action: "disable" | "delete") {
    setActionError("");
    setNotice("");
    setConfirming({ user, action });
  }

  function openAdd() {
    setActionError("");
    setNotice("");
    setAddError("");
    setEmail("");
    setPassword("");
    setAsAdmin(false);
    setAdding(true);
  }

  async function addNow() {
    setAddError("");
    setNotice("");
    const mail = email.trim();
    if (!mail) {
      setAddError("Enter the email address of the new user.");
      return;
    }
    if (password.length < 10) {
      setAddError("The first password needs at least 10 characters.");
      return;
    }
    setCreating(true);
    try {
      const u = await api.createUser({ email: mail, password, isAdmin: asAdmin });
      setNotice(`${u.email} was added. They choose a new password at their first sign-in.`);
      setAdding(false);
      setEmail("");
      setPassword("");
      setAsAdmin(false);
      await load();
    } catch (err) {
      setAddError(err instanceof Error ? err.message : "The user could not be added.");
    } finally {
      setCreating(false);
    }
  }

  async function inviteNow() {
    setActionError("");
    setNotice("");
    const email = inviteEmail.trim();
    if (!email) {
      setActionError("Enter the email address to invite.");
      return;
    }
    setInviting(true);
    try {
      const created = await api.invite(email);
      setInvite(created);
      setNotice(created.emailSent ? `Invite emailed to ${created.invite.email}.` : "");
      setInviteEmail("");
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "The invite could not be created.");
    } finally {
      setInviting(false);
    }
  }

  async function copyLink() {
    if (!invite) return;
    try {
      await navigator.clipboard.writeText(invite.link);
      setNotice("Invite link copied.");
    } catch {
      setNotice("Copy the link by hand.");
    }
  }

  async function confirmNow() {
    if (!confirming) return;
    const { user, action } = confirming;
    setBusy(true);
    setActionError("");
    try {
      if (action === "delete") await api.deleteUser(user.id);
      else await api.disableUser(user.id);
      setNotice(`${user.email} is ${action === "delete" ? "deleted" : "disabled"}.`);
      setConfirming(null);
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : `The user could not be ${action === "delete" ? "deleted" : "disabled"}.`);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Screen id="SCR-DBW-ADMIN-USERS" className="dbadmin-panel">
      <header className="dbadmin-panel-head">
        <h2>Users</h2>
        <input className="dbadmin-search" aria-label="Search users by email" placeholder="Search by email" value={search} onChange={(e) => setSearch(e.target.value)} />
        <button type="button" className="btn primary sm" onClick={openAdd}>Add user…</button>
      </header>

      {me.mailConfigured ? (
        <form className="dbadmin-form" onSubmit={(e) => { e.preventDefault(); void inviteNow(); }}>
          <label>Invite email
            <input aria-label="Invite email" type="email" value={inviteEmail} onChange={(e) => setInviteEmail(e.target.value)} />
          </label>
          <button type="submit" className="btn sm" disabled={inviting}>{inviting ? "Inviting…" : "Invite"}</button>
        </form>
      ) : null}

      {actionError ? <p className="dbadmin-err" role="alert">{actionError}</p> : null}
      {notice ? <p className="dbadmin-ok" role="status">{notice}</p> : null}

      {me.mailConfigured && invite ? (
        <div className="dbadmin-invite">
          <p>
            {invite.emailSent ? `Invite emailed to ${invite.invite.email}` : `Invite for ${invite.invite.email}`} - it expires {new Date(invite.invite.expiresAt).toLocaleString()}.
          </p>
          {invite.emailError ? <p className="dbadmin-err" role="alert">{invite.emailError}</p> : null}
          <label>Invite link
            <input aria-label="Invite link" readOnly value={invite.link} onFocus={(e) => e.currentTarget.select()} />
          </label>
          <button type="button" className="btn sm" onClick={() => void copyLink()}>Copy link</button>
        </div>
      ) : null}

      {loadError ? <ServerError message={loadError} onRetry={() => void load()} /> : null}
      {users === null && !loadError ? <p className="dbadmin-hint">Loading users…</p> : null}

      {users ? (
        <table className="dbadmin-table">
          <thead>
            <tr><th>Email</th><th>Account</th><th>Roles</th><th>Status</th><th>Actions</th></tr>
          </thead>
          <tbody>
            {shown.map((u) => {
              const reason = disableReason(u);
              const delReason = deleteReason(u);
              return (
                <tr key={u.id}>
                  <td>{u.email}</td>
                  <td>{u.isAdmin ? "Admin" : "Member"}</td>
                  <td>{rolesOf.get(u.id)?.join(", ") ?? "—"}</td>
                  <td>{u.disabled ? <span className="dbadmin-chip">Disabled</span> : u.mustChangePassword ? <span className="dbadmin-chip dbadmin-chip-warn">Must change password</span> : <span className="dbadmin-chip dbadmin-chip-ok">Active</span>}</td>
                  <td>
                    {u.disabled ? null : (
                      <button type="button" className="btn sm" disabled={Boolean(reason)} title={reason} onClick={() => ask(u, "disable")}>Disable</button>
                    )}{" "}
                    <button type="button" className="btn sm danger" disabled={Boolean(delReason)} title={delReason} onClick={() => ask(u, "delete")}>Delete</button>

                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      ) : null}
      {users && shown.length === 0 ? <p className="dbadmin-hint">No user matches that email.</p> : null}

      {adding ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog" role="dialog" aria-modal="true" aria-label="Add a user">
            <h3>Add a user</h3>
            <label>Email
              <input aria-label="New user email" type="email" autoComplete="off" placeholder="person@example.com" value={email} onChange={(e) => setEmail(e.target.value)} />
            </label>
            <label>First password
              <input aria-label="First password" type="password" autoComplete="new-password" placeholder="10 characters or more" value={password} onChange={(e) => setPassword(e.target.value)} />
            </label>
            <label className="dbadmin-check"><input type="checkbox" checked={asAdmin} onChange={(e) => setAsAdmin(e.target.checked)} /> Server admin</label>
            {addError ? <p className="dbadmin-err" role="alert">{addError}</p> : null}
            <div className="acts">
              <button type="button" className="btn sm" disabled={creating} onClick={() => { setAdding(false); setAddError(""); }}>Cancel</button>
              <button type="button" className="btn primary sm" disabled={creating} onClick={() => void addNow()}>{creating ? "Adding…" : "Add user"}</button>
            </div>
          </div>
        </div>
      ) : null}

      {confirming ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog" role="dialog" aria-modal="true" aria-label={`${confirming.action === "delete" ? "Delete" : "Disable"} ${confirming.user.email}`}>
            <h3>{confirming.action === "delete" ? "Delete" : "Disable"} {confirming.user.email}?</h3>
            {confirming.action === "delete" ? (
              <p>The account is removed for good, with its sessions, role and team memberships, invites and saved scripts. Its live connections end. The audit log keeps its entries.</p>
            ) : (
              <p>They can no longer sign in. Their sessions and live connections end.</p>
            )}
            {actionError ? <p className="dbadmin-err" role="alert">{actionError}</p> : null}
            <div className="acts">
              <button type="button" className="btn sm" disabled={busy} onClick={() => { setConfirming(null); setActionError(""); }}>Cancel</button>
              <button type="button" className="btn primary sm" disabled={busy} onClick={() => void confirmNow()}>
                {confirming.action === "delete" ? (busy ? "Deleting…" : "Delete user") : (busy ? "Disabling…" : "Disable user")}
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </Screen>
  );
}