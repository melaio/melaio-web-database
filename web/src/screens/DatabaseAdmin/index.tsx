// SCR-DBW-ADMIN: this server's administration area — accounts, teams and the
// access grants around them (US-DBS2.6.1). Opened from the Database screen.
import "../../styles/dbadmin.css";
import { useEffect, useState } from "react";
import { Icon } from "../../components/Icon";
import { useApp } from "../../store/shell";
import { adminApi } from "./api";
import { Screen } from "./parts";
import { AuditPanel } from "./AuditPanel";
import { ConnectionsPanel } from "./ConnectionsPanel";
import { RolesPanel } from "./RolesPanel";
import { SettingsPanel } from "./SettingsPanel";
import { TransformsPanel } from "./TransformsPanel";
import { UsersPanel } from "./UsersPanel";

type Tab = "users" | "roles" | "connections" | "transforms" | "audit" | "settings";

const TABS: { id: Tab; label: string }[] = [
  { id: "users", label: "Users" },
  { id: "roles", label: "Roles" },
  { id: "connections", label: "Connections" },
  { id: "transforms", label: "Transforms" },
  { id: "audit", label: "Audit" },
  { id: "settings", label: "Settings" },
];

export function DatabaseAdminScreen({ tab: initial = "users" }: { tab?: Tab } = {}) {
  const [me, setMe] = useState<{ id: string; email: string; isAdmin: boolean; mailConfigured: boolean } | null>(null);
  const [error, setError] = useState("");
  const [tab, setTab] = useState<Tab>(initial);
  const go = useApp((s) => s.go);

  // Back/Forward and a link such as /admin/roles open this screen on its tab.
  useEffect(() => { setTab(initial); }, [initial]);

  useEffect(() => {
    adminApi.me()
      .then((r) => setMe({ ...r.user, isAdmin: r.isAdmin, mailConfigured: r.mailConfigured }))
      .catch((e) => setError(e instanceof Error ? e.message : "The account could not be read."));
  }, []);

  return (
    <Screen id="SCR-DBW-ADMIN" className="dbadmin">
      <header className="dbadmin-top">
        <span className="dbadmin-mark"><Icon name="shield" size={15} /></span>
        <h1>Administration</h1>
        {me?.isAdmin ? <span className="dbadmin-chip dbadmin-chip-ok">Admin</span> : null}
        <span className="spacer" />
        <button type="button" className="btn ghost sm" onClick={() => go({ kind: "db" })}>Back to Database</button>
      </header>
      {me?.isAdmin ? (
        <>
          <nav className="dbadmin-tabs" aria-label="Administration">
            {TABS.map((t) => (
              <button key={t.id} type="button" aria-current={tab === t.id ? "page" : undefined} onClick={() => { setTab(t.id); go({ kind: "dbadmin", tab: t.id }); }}>
                {t.label}
              </button>
            ))}
          </nav>
          <main className="dbadmin-body">
            {tab === "users" ? <UsersPanel me={me} /> : null}
            {tab === "roles" ? <RolesPanel /> : null}
            {tab === "connections" ? <ConnectionsPanel /> : null}
            {tab === "transforms" ? <TransformsPanel /> : null}
            {tab === "audit" ? <AuditPanel /> : null}
            {tab === "settings" ? <SettingsPanel /> : null}
          </main>
        </>
      ) : (
        <main className="dbadmin-body">
          {error ? <p className="dbadmin-err">{error}</p> : me ? <p className="dbadmin-err">Administration is open to server admins only.</p> : <p className="dbadmin-hint">Loading…</p>}
        </main>
      )}
    </Screen>
  );
}