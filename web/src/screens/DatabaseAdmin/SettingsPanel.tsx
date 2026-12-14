// SCR-DBW-ADMIN-SETTINGS: this server's settings. For now the server-wide
// share switch (API-SHARE-SETTINGS, US-P4.1.1); roles still say on which
// connections a user may share (share, share_public).
import { useCallback, useEffect, useState } from "react";
import { useApp } from "../../store/shell";
import { adminApi } from "./api";
import type { AdminApi } from "./api";
import { Screen, ServerError } from "./parts";

export function SettingsPanel({ api = adminApi }: { api?: AdminApi }) {
  const go = useApp((s) => s.go);
  const [share, setShare] = useState<boolean | null>(null);
  const [loadError, setLoadError] = useState("");
  const [actionError, setActionError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    setLoadError("");
    try {
      setShare(await api.shareEnabled());
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : "The settings could not be loaded.");
    }
  }, [api]);

  useEffect(() => { void load(); }, [load]);

  async function toggleShare(on: boolean) {
    setSaving(true);
    setActionError("");
    try {
      setShare(await api.setShareEnabled(on));
      setNotice(on ? "Share links are on: people share on the connections their roles allow." : "Share links are off: no share can be created and every share link stops opening.");
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "The share switch could not be saved.");
    } finally {
      setSaving(false);
    }
  }

  return (
    <Screen id="SCR-DBW-ADMIN-SETTINGS" className="dbadmin-panel">
      <header className="dbadmin-panel-head">
        <div className="dbadmin-headtext">
          <h2>Settings</h2>
          <p className="dbadmin-note">Switches for the whole server.</p>
        </div>
      </header>

      {actionError ? <p className="dbadmin-err" role="alert">{actionError}</p> : null}
      {notice ? <p className="dbadmin-ok" role="status">{notice}</p> : null}
      {loadError ? <ServerError message={loadError} onRetry={() => void load()} /> : null}

      {!loadError ? (
        <section className="dbadmin-card dbadmin-setting" aria-labelledby="setting-share">
          <div className="dbadmin-setting-text">
            <h3 id="setting-share">Share links</h3>
            <p className="dbadmin-note">
              Lets people share query results and table rows through a link (a snapshot or a live ref). One switch for the whole server;
              roles grant <b>share</b> and <b>share_public</b> per connection. Off: no link can be made and every existing link stops opening.
            </p>
            <button type="button" className="btn ghost sm" onClick={() => go({ kind: "dbadmin", tab: "roles" })}>Open Roles</button>
          </div>
          <label className="dbadmin-switch">
            <input type="checkbox" role="switch" aria-label="Share links" checked={share === true} disabled={share === null || saving}
              onChange={(e) => void toggleShare(e.target.checked)} />
            <span>{share === null ? "Loading…" : share ? "On" : "Off"}</span>
          </label>
        </section>
      ) : null}
    </Screen>
  );
}
