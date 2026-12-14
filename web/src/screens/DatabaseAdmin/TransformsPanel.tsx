// SCR-DBW-ADMIN-TRANSFORMS: a SQL connection's per-table transforms — CEL
// computed columns and a row filter — listed, saved and deleted (spec P5,
// US-P5.3.4). Calls API-DB-TRANSFORM-LIST, API-DB-TRANSFORM-SAVE and
// API-DB-TRANSFORM-DELETE. Says that a transform is not a security layer.
import { useCallback, useEffect, useState } from "react";
import { adminApi } from "./api";
import type { AdminApi, AdminTransform, ConnectionSummary } from "./api";
import { driverLabel } from "./api";
import { Screen, ServerError } from "./parts";
import { NOT_SECURITY, draftOf, emptyDraft, inputOf, tableOf, takesTransform } from "./transforms";
import type { TransformDraft } from "./transforms";

export function TransformsPanel({ api = adminApi }: { api?: AdminApi }) {
  const [connections, setConnections] = useState<ConnectionSummary[] | null>(null);
  const [connection, setConnection] = useState("");
  const [list, setList] = useState<AdminTransform[] | null>(null);
  const [loadError, setLoadError] = useState("");
  const [saveError, setSaveError] = useState("");
  const [actionError, setActionError] = useState("");
  const [draft, setDraft] = useState<TransformDraft>();
  const [deleting, setDeleting] = useState<AdminTransform | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api.connections()
      .then((all) => {
        const sql = all.filter((c) => takesTransform(c.driver));
        setConnections(sql);
        setConnection((cur) => cur || sql[0]?.id || "");
      })
      .catch((err) => setLoadError(err instanceof Error ? err.message : "The connections could not be loaded."));
  }, [api]);

  const load = useCallback(async () => {
    if (!connection) return;
    setLoadError("");
    setList(null);
    try {
      setList(await api.transforms(connection));
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : "The transforms could not be loaded.");
    }
  }, [api, connection]);

  useEffect(() => { void load(); }, [load]);

  async function save() {
    if (!draft) return;
    setBusy(true);
    setSaveError("");
    try {
      await api.saveTransform(inputOf(connection, draft));
      setDraft(undefined);
      await load();
    } catch (err) {
      // The server's 400 says what is wrong and where (<input>:line:col); the form keeps what was typed.
      setSaveError(err instanceof Error ? err.message : "The transform could not be saved.");
    } finally {
      setBusy(false);
    }
  }

  async function deleteNow() {
    if (!deleting) return;
    setBusy(true);
    setActionError("");
    try {
      await api.deleteTransform(deleting.id);
      setDeleting(null);
      await load();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "The transform could not be deleted.");
    } finally {
      setBusy(false);
    }
  }

  const edit = (d: TransformDraft) => { setSaveError(""); setDraft(d); };
  const patch = (p: Partial<TransformDraft>) => setDraft((d) => (d ? { ...d, ...p } : d));
  const patchColumn = (i: number, p: Partial<{ name: string; expr: string }>) =>
    setDraft((d) => (d ? { ...d, columns: d.columns.map((c, j) => (j === i ? { ...c, ...p } : c)) } : d));

  return (
    <Screen id="SCR-DBW-ADMIN-TRANSFORMS" className="dbadmin-panel">
      <header className="dbadmin-panel-head">
        <div className="dbadmin-headtext">
          <h2>Transforms</h2>
          <p className="dbadmin-note">CEL computed columns and a row filter for one table: everyone who queries that table, or exports it, gets the rows shaped by them.</p>
        </div>
        <div className="dbadmin-actions">
          <select aria-label="Connection" value={connection} onChange={(e) => { setConnection(e.target.value); setDraft(undefined); }} disabled={!connections?.length}>
            {(connections ?? []).map((c) => <option key={c.id} value={c.id}>{c.name} · {driverLabel(c.driver)}</option>)}
          </select>
          <button type="button" className="btn primary sm" disabled={!connection} onClick={() => edit(emptyDraft())}>New transform…</button>
        </div>
      </header>

      <p className="dbadmin-notice" role="note">{NOT_SECURITY}</p>

      {actionError ? <p className="dbadmin-err" role="alert">{actionError}</p> : null}
      {loadError ? <ServerError message={loadError} onRetry={() => void load()} /> : null}
      {connections && connections.length === 0 ? <p className="dbadmin-hint">No SQL connection (PostgreSQL, MySQL, SQLite, ClickHouse) on this server yet.</p> : null}
      {connection && list === null && !loadError ? <p className="dbadmin-hint">Loading transforms…</p> : null}

      {draft ? (
        <form className="dbadmin-form dbadmin-form-wide dbadmin-transform-form" aria-label={draft.id ? `Edit transform ${tableOf(draft)}` : "New transform"} onSubmit={(e) => { e.preventDefault(); void save(); }}>
          <label>Schema<input value={draft.schema} disabled={!!draft.id} onChange={(e) => patch({ schema: e.target.value })} placeholder="public" /></label>
          <label>Table<input value={draft.table} disabled={!!draft.id} onChange={(e) => patch({ table: e.target.value })} placeholder="orders" required /></label>
          <fieldset className="dbadmin-transform-cols">
            <legend>Computed columns</legend>
            {draft.columns.map((c, i) => (
              <div key={i} className="dbadmin-transform-col">
                <input aria-label={`Column ${i + 1} name`} value={c.name} onChange={(e) => patchColumn(i, { name: e.target.value })} placeholder="total_vat" />
                <input aria-label={`Column ${i + 1} expression`} className="mono" value={c.expr} onChange={(e) => patchColumn(i, { expr: e.target.value })} placeholder="amount * 1.1" />
                <button type="button" className="btn ghost sm" onClick={() => patch({ columns: draft.columns.filter((_, j) => j !== i) })}>Remove</button>
              </div>
            ))}
            <button type="button" className="btn sm" onClick={() => patch({ columns: [...draft.columns, { name: "", expr: "" }] })}>Add column</button>
          </fieldset>
          <label className="dbadmin-transform-filter">Row filter (CEL, true keeps the row)<input aria-label="Row filter" className="mono" value={draft.filter} onChange={(e) => patch({ filter: e.target.value })} placeholder="status != 'test'" /></label>
          {saveError ? <p className="dbadmin-err" role="alert">{saveError}</p> : null}
          <div className="dbadmin-actions">
            <button type="button" className="btn sm" disabled={busy} onClick={() => setDraft(undefined)}>Cancel</button>
            <button type="submit" className="btn primary sm" disabled={busy}>Save</button>
          </div>
        </form>
      ) : null}

      {list && list.length > 0 ? (
        <table className="dbadmin-table">
          <thead>
            <tr><th>Table</th><th>Computed columns</th><th>Filter</th><th>Version</th><th>Updated</th><th>Actions</th></tr>
          </thead>
          <tbody>
            {list.map((t) => (
              <tr key={t.id}>
                <td className="mono">{tableOf(t)}</td>
                <td>{(t.columns ?? []).length === 0 ? <span className="dbadmin-hint">—</span> : (t.columns ?? []).map((c) => <div key={c.name} className="mono">{c.name} = {c.expr}</div>)}</td>
                <td className="mono">{t.filter || <span className="dbadmin-hint">—</span>}</td>
                <td>v{t.version}</td>
                <td>{new Date(t.updatedAt).toLocaleString()}</td>
                <td>
                  <div className="dbadmin-actions">
                    <button type="button" className="btn sm" onClick={() => edit(draftOf(t))}>Edit</button>
                    <button type="button" className="btn sm" onClick={() => setDeleting(t)}>Delete</button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
      {list && list.length === 0 ? <p className="dbadmin-hint">No transform on this connection yet.</p> : null}

      {deleting ? (
        <div className="dbadmin-dialog-bg">
          <div className="dbadmin-dialog" role="dialog" aria-modal="true" aria-label={`Delete transform ${tableOf(deleting)}`}>
            <h3>Delete the transform of {tableOf(deleting)}?</h3>
            <p>Its computed columns and filter stop applying from the next query.</p>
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
