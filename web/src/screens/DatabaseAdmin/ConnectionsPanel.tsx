// SCR-DBW-ADMIN-CONNECTIONS: every connection on this server, the roles that
// may use it, and the place connections are added, edited and removed
// (US-DBS2.6.1 AC5, AC6).
import { useCallback, useEffect, useRef, useState } from "react";
import { adminApi } from "./api";
import type { AdminApi, AdminRole, ConnectionSummary } from "./api";
import { driverLabel, isBrokerDriver } from "./api";
import { Screen, ServerError } from "./parts";
import { ConnEditor as DatabaseConnEditor } from "../Database";
import { BrokerBadge, BrokerEditorHost } from "../BrokersUI";
import { useVault } from "../../store/conns";
import { useBrokers } from "../../store/brokers";
import { useDB } from "../../store/db";
import { Icon } from "../../components/Icon";
import { DriverIcon } from "../../components/DriverIcon";
import type { BrokerDriver, DBDriver, VaultEntry } from "../../lib/types";

/** A connection as the editors take it. */
function draftOf(c: ConnectionSummary): Partial<VaultEntry> {
  return {
    id: c.id,
    kind: isBrokerDriver(c.driver) ? "broker" : "db",
    name: c.name,
    driver: c.driver as VaultEntry["driver"],
    host: c.host,
    port: c.port,
    database: c.database,
    params: c.params,
    user: c.profiles?.[0]?.user,
    hasPassword: !!c.profiles?.[0]?.hasSecret,
    readOnly: !!c.profiles?.[0]?.readOnly,
    showSystem: !!c.showSystem,
  };
}

export function ConnectionsPanel({ api = adminApi }: { api?: AdminApi }) {
  const [connections, setConnections] = useState<ConnectionSummary[] | null>(null);
  const [roles, setRoles] = useState<AdminRole[]>([]);
  const [loadError, setLoadError] = useState("");
  const [actionError, setActionError] = useState("");
  const [editing, setEditing] = useState<Partial<VaultEntry>>();
  const [deleting, setDeleting] = useState<ConnectionSummary | null>(null);
  const [busy, setBusy] = useState(false);
  const hideAddr = useDB((s) => !!s.config.hideAddr);

  // The last read of the list: Edit waits for it, so a connection just saved never opens with its old values.
  const reading = useRef<Promise<ConnectionSummary[] | undefined>>(undefined);
  const load = useCallback(() => {
    setLoadError("");
    const read = async () => {
      try {
        const [conns, roleList] = await Promise.all([api.connections(), api.roles()]);
        setConnections(conns);
        setRoles(roleList.roles);
        return conns;
      } catch (err) {
        setLoadError(err instanceof Error ? err.message : "The connections could not be loaded.");
      }
    };
    return (reading.current = read());
  }, [api]);

  useEffect(() => { void load(); }, [load]);

  // The broker editor lives in the app's store: reload the table when it closes.
  const brokerEditing = useBrokers((b) => b.editing);
  const wasBroker = useRef(false);
  useEffect(() => {
    if (wasBroker.current && !brokerEditing) void load();
    wasBroker.current = Boolean(brokerEditing);
  }, [brokerEditing, load]);

  /** The roles that grant this connection; a connection no role names is an admin's alone. */
  const rolesOf = (id: string): AdminRole[] => roles.filter((r) => r.grants.some((g) => g.connection === id));

  async function editConnection(id: string) {
    const c = (await reading.current)?.find((x) => x.id === id);
    if (!c) return; // gone, or the list couldn't be read: the panel says so
    const draft = draftOf(c);
    if (draft.kind === "broker") useBrokers.getState().edit(draft);
    else setEditing(draft);
  }

  async function deleteNow() {
    if (!deleting) return;
    setBusy(true);
    setActionError("");
    try {
      await useVault.getState().remove(deleting.id);
      setDeleting(null);
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "The connection could not be removed.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Screen id="SCR-DBW-ADMIN-CONNECTIONS" className="dbadmin-panel">
      <header className="dbadmin-panel-head">
        <div className="dbadmin-headtext">
          <h2>Connections</h2>
          <p className="dbadmin-note">Every connection on this server and the roles that may use it. A connection no role grants is an admin&apos;s alone.</p>
        </div>
        <div className="dbadmin-actions">
          <button type="button" className="btn ghost sm" title={hideAddr ? "Show the connections' hosts and ports" : "Blur the connections' hosts and ports (screen sharing)"} onClick={() => useDB.getState().setHideAddr(!hideAddr)}><Icon name="eye" size={12} />{hideAddr ? "Show addresses" : "Hide addresses"}</button>
          <button type="button" className="btn primary sm" onClick={() => setEditing({ kind: "db" })}>New connection…</button>
        </div>
      </header>

      {actionError ? <p className="dbadmin-err" role="alert">{actionError}</p> : null}
      {loadError ? <ServerError message={loadError} onRetry={() => void load()} /> : null}
      {connections === null && !loadError ? <p className="dbadmin-hint">Loading connections…</p> : null}

      {connections ? (
        <table className="dbadmin-table dbadmin-conns">
          <thead>
            <tr><th>Connection</th><th>Driver</th><th>Roles</th><th>Actions</th></tr>
          </thead>
          <tbody>
            {connections.map((c) => {
              const mine = rolesOf(c.id);
              const endpoint = c.host ? `${c.host}${c.port ? ":" + c.port : ""}` : c.database || "—";
              return (
                <tr key={c.id}>
                  <td>
                    <span className="dbadmin-conncell">
                      {isBrokerDriver(c.driver) ? <BrokerBadge d={c.driver as BrokerDriver} /> : <DriverIcon driver={c.driver as DBDriver} />}
                      <span className="dbadmin-connlink">
                        <b title={c.name}>{c.name}</b>
                        <span className={"dbadmin-connlink-driver mono" + (hideAddr ? " dbx-addr-hidden" : "")} title={hideAddr ? undefined : endpoint}>{endpoint}</span>
                      </span>
                    </span>
                  </td>
                  <td>{driverLabel(c.driver)}</td>
                  <td>
                    {mine.length === 0 ? <span className="dbadmin-hint">No role — admins only</span> : (
                      <div className="dbadmin-connroles">
                        {mine.map((r) => (
                          <span key={r.id} className="dbadmin-connrole" title={r.grants.filter((g) => g.connection === c.id).map((g) => `${g.profile}: ${g.functions.join(", ")}`).join(" · ")}>
                            {r.name}
                          </span>
                        ))}
                      </div>
                    )}
                  </td>
                  <td>
                    <div className="dbadmin-actions">
                      <button type="button" className="btn sm" onClick={() => void editConnection(c.id)}>Edit</button>
                      <button type="button" className="btn sm" onClick={() => setDeleting(c)}>Delete</button>
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      ) : null}
      {connections && connections.length === 0 ? <p className="dbadmin-hint">No connection on this server yet.</p> : null}

      {editing ? <DatabaseConnEditor draft={editing} onClose={() => { setEditing(undefined); void load(); }} connectOnSave={false} /> : null}
      <BrokerEditorHost connectOnSave={false} />

      {deleting ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog" role="dialog" aria-modal="true" aria-label={`Delete connection ${deleting.name}`}>
            <h3>Delete {deleting.name}?</h3>
            <p>Roles lose this connection and its stored credentials go too.</p>
            <div className="acts">
              <button type="button" className="btn sm" disabled={busy} onClick={() => setDeleting(null)}>Cancel</button>
              <button type="button" className="btn primary sm" disabled={busy} onClick={() => void deleteNow()}>Delete</button>
            </div>
          </div>
        </div>
      ) : null}
    </Screen>
  );
}