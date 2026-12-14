// SCR-DBW-SHARES (spec P4, US-P4.2.3): my share links (/shares), each with its kind, visibility, connection and when it
// was last opened (API-SHARE-LIST), and Remove — Stop for a ref link — to end one (API-SHARE-DELETE): a removed
// snapshot's rows leave the server and its link answers 404. The list has no link to copy: the server keeps only a
// token's hash.
import "../styles/db.css";
import { useCallback, useEffect, useState } from "react";
import { api } from "../lib/ipc";
import { Icon } from "../components/Icon";
import { useApp } from "../store/shell";
import { myShareRow, type MyShare } from "../lib/share";

const SCREEN_ID = "SCR-DBW-SHARES";
const when = (ms: number) => new Date(ms).toLocaleString();

export function MySharesScreen() {
  const dev = import.meta.env.DEV;
  const [list, setList] = useState<MyShare[]>();
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState("");
  const load = useCallback(() => {
    setErr("");
    api.shareList().then(setList, (e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  }, []);
  useEffect(load, [load]);

  /** Ends one link after a yes: Remove deletes a snapshot's rows from the server (AC2); sharing them again makes a new link (AC3). */
  const end = async (s: MyShare) => {
    const row = myShareRow(s, when);
    const app = useApp.getState();
    const yes = await app.confirm({
      title: `${row.action} this share?`,
      body: s.kind === "ref"
        ? "Its link stops working at once."
        : ["Its copied rows are deleted from this server and its link stops working at once.", "Sharing the same rows again makes a new link."],
      ok: row.action, danger: true,
    });
    if (!yes) return;
    setBusy(s.id);
    try {
      await api.shareDelete(s.id);
      setList((l) => l?.filter((x) => x.id !== s.id));
      app.notify(s.kind === "ref" ? "Share stopped" : "Share removed");
    } catch (e) {
      app.fail(e);
    } finally {
      setBusy("");
    }
  };

  const n = list?.length ?? 0;
  return (
    <div className="screen" style={{ position: "relative", display: "flex", flexDirection: "column", height: "100%", minHeight: 0 }} {...(dev ? { "data-screen-id": SCREEN_ID } : {})}>
      <div className="dbx-selbar">
        <Icon name="external" size={13} />
        <span>{list ? `${n.toLocaleString()} share link${n === 1 ? "" : "s"} of mine` : err ? "My shares" : "Loading…"}</span>
        <span className="spacer" />
        <button className="btn ghost sm" title="Read the list again" onClick={load}><Icon name="refresh" size={12} />Refresh</button>
      </div>
      <div style={{ flex: 1, minHeight: 0, overflow: "auto" }}>
        {err ? <div className="dbx-empty">{err}</div>
          : !list ? null
          : !n ? <div className="dbx-empty">You have no share links. Pick rows in a query result and press Share to make one.</div>
          : (
            <table className="dbx-grid">
              <thead><tr><th>Kind</th><th>Visibility</th><th>Connection</th><th>Rows</th><th>Created</th><th>Last opened</th><th /></tr></thead>
              <tbody>{list.map((s) => {
                const row = myShareRow(s, when);
                return (
                  <tr key={s.id}>
                    <td>{row.kind}</td>
                    <td>{row.visibility}</td>
                    <td title={s.connection}>{row.connection}</td>
                    <td className="num">{s.rows.toLocaleString()}</td>
                    <td>{when(s.createdAt)}</td>
                    <td>{row.opened}</td>
                    <td>
                      <button className="btn danger xs" disabled={busy === s.id} title={s.kind === "ref" ? "Stop this link" : "Delete the copied rows and end this link"} onClick={() => void end(s)}>
                        <Icon name={s.kind === "ref" ? "stop" : "trash"} size={11} />{row.action}
                      </button>
                    </td>
                  </tr>
                );
              })}</tbody>
            </table>
          )}
      </div>
      {dev && <span style={{ position: "fixed", right: 8, bottom: 6, zIndex: 400, padding: "1px 6px", borderRadius: 4, background: "rgba(0, 0, 0, .55)", color: "#fff", font: "600 10px/1.5 var(--font-mono)", pointerEvents: "none" }}>{SCREEN_ID}</span>}
    </div>
  );
}
