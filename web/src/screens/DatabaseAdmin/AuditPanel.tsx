// SCR-DBW-ADMIN-AUDIT: the audit log and the operation-retention setting
// (US-DBS2.6.1 AC8, AC9).
import { useCallback, useEffect, useState } from "react";
import { adminApi } from "./api";
import type { AdminApi, AuditEntry, AuditFilter, ConnectionSummary } from "./api";
import { FUNCTIONS } from "./functions";
import { Screen, ServerError } from "./parts";

function message(err: unknown, fallback: string): string {
  return err instanceof Error ? err.message : fallback;
}

export function AuditPanel({ api = adminApi }: { api?: AdminApi }) {
  const [connections, setConnections] = useState<ConnectionSummary[]>([]);
  const [entries, setEntries] = useState<AuditEntry[] | null>(null);
  const [error, setError] = useState("");
  const [user, setUser] = useState("");
  const [connection, setConnection] = useState("");
  const [fn, setFn] = useState("");
  const [result, setResult] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [limit, setLimit] = useState("100");
  const [days, setDays] = useState("");
  const [retentionError, setRetentionError] = useState("");
  const [retentionNotice, setRetentionNotice] = useState("");
  const [savingDays, setSavingDays] = useState(false);

  const loadInitial = useCallback(async () => {
    setError("");
    try {
      setEntries(await api.audit({ limit: 100 }));
    } catch (err) {
      setError(message(err, "The audit log could not be loaded."));
    }
    try {
      setConnections(await api.connections());
    } catch {
      /* the filter simply has no connection names; the table still loads */
    }
    try {
      setDays(String(await api.retention()));
    } catch (err) {
      setRetentionError(message(err, "The retention could not be read."));
    }
  }, [api]);

  useEffect(() => { void loadInitial(); }, [loadInitial]);

  function filterValues(): AuditFilter {
    const f: AuditFilter = {};
    if (user.trim()) f.user = user.trim();
    if (connection) f.connection = connection;
    if (fn) f.function = fn;
    if (result) f.result = result;
    if (from) f.from = new Date(from).toISOString();
    if (to) f.to = new Date(to).toISOString();
    if (limit.trim()) f.limit = Number(limit);
    return f;
  }

  async function run() {
    setError("");
    try {
      setEntries(await api.audit(filterValues()));
    } catch (err) {
      setError(message(err, "The audit log could not be loaded."));
    }
  }

  async function download() {
    setError("");
    try {
      await api.downloadAudit(filterValues(), "audit.csv");
    } catch (err) {
      setError(message(err, "The audit CSV could not be downloaded."));
    }
  }

  async function saveDays() {
    setRetentionError("");
    setRetentionNotice("");
    const n = Number(days);
    if (!Number.isInteger(n) || n < 1 || n > 3650) {
      setRetentionError("Days must be a whole number from 1 to 3650.");
      return;
    }
    setSavingDays(true);
    try {
      await api.setRetention(n);
      const now = await api.retention();
      setDays(String(now));
      setRetentionNotice(`Operation reports are kept for ${now} days.`);
    } catch (err) {
      setRetentionError(message(err, "The retention could not be saved."));
    } finally {
      setSavingDays(false);
    }
  }

  return (
    <Screen id="SCR-DBW-ADMIN-AUDIT" className="dbadmin-panel">
      <header className="dbadmin-panel-head"><h2>Audit</h2></header>

      <form className="dbadmin-filters" onSubmit={(e) => { e.preventDefault(); void run(); }}>
        <label>User
          <input aria-label="Filter user" value={user} onChange={(e) => setUser(e.target.value)} placeholder="email or id" />
        </label>
        <label>Connection
          <select aria-label="Filter connection" value={connection} onChange={(e) => setConnection(e.target.value)}>
            <option value="">Any</option>
            {connections.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        </label>
        <label>Function
          <select aria-label="Filter function" value={fn} onChange={(e) => setFn(e.target.value)}>
            <option value="">Any</option>
            {FUNCTIONS.map((f) => <option key={f} value={f}>{f}</option>)}
          </select>
        </label>
        <label>Result
          <select aria-label="Filter result" value={result} onChange={(e) => setResult(e.target.value)}>
            <option value="">Any</option>
            <option value="ok">ok</option>
            <option value="denied">denied</option>
            <option value="error">error</option>
          </select>
        </label>
        <label>From
          <input aria-label="Filter from" type="datetime-local" value={from} onChange={(e) => setFrom(e.target.value)} />
        </label>
        <label>To
          <input aria-label="Filter to" type="datetime-local" value={to} onChange={(e) => setTo(e.target.value)} />
        </label>
        <label>Limit
          <input aria-label="Filter limit" type="number" min="1" max="5000" value={limit} onChange={(e) => setLimit(e.target.value)} />
        </label>
        <div className="dbadmin-actions dbadmin-filteracts">
          <button type="submit" className="btn sm primary">Search</button>
          <button type="button" className="btn sm" onClick={() => void download()}>Download CSV</button>
        </div>
      </form>

      {error ? <ServerError message={error} onRetry={() => void run()} /> : null}
      {entries === null && !error ? <p className="dbadmin-hint">Loading audit…</p> : null}

      {entries ? (
        <table className="dbadmin-table">
          <thead>
            <tr>
              <th>Time</th><th>User</th><th>IP</th><th>API</th><th>Connection</th><th>Database</th>
              <th>Function</th><th>Profile</th><th>Statement</th><th>Result</th><th>Rows</th><th>ms</th>
            </tr>
          </thead>
          <tbody>
            {entries.map((e, i) => (
              <tr key={i}>
                <td>{new Date(e.ts).toLocaleString()}</td>
                <td>{e.email || e.user}</td>
                <td>{e.ip}</td>
                <td>{e.apiId}</td>
                <td>{e.connection}</td>
                <td>{e.database}</td>
                <td>{e.function}</td>
                <td>{e.profile}</td>
                <td className="dbadmin-stmt" title={e.statement}><span>{e.statement}</span></td>
                <td>{e.result}</td>
                <td>{e.rows}</td>
                <td>{e.durationMs}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
      {entries && entries.length === 0 ? <p className="dbadmin-hint">No audit row matches these filters.</p> : null}

      <section className="dbadmin-retention" aria-label="Operation retention">
        <h3>Operation reports</h3>
        <span className="dbadmin-hint">Days a finished run's report is kept</span>
        <div className="dbadmin-actions">
          <input aria-label="Operation retention days" type="number" min="1" max="3650" value={days} onChange={(e) => setDays(e.target.value)} />
          <button type="button" className="btn sm" disabled={savingDays} onClick={() => void saveDays()}>{savingDays ? "Saving…" : "Save"}</button>
        </div>
        {retentionError ? <p className="dbadmin-err" role="alert">{retentionError}</p> : null}
        {retentionNotice ? <p className="dbadmin-ok" role="status">{retentionNotice}</p> : null}
      </section>
    </Screen>
  );
}