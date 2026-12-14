// SCR-DBW-SHARE (spec P4, US-P4.2.1): the rows a share link opens (/share/<token>), as a grid or as JSON
// (API-SHARE-OPEN). A column blurred in the grid it was shared from comes as •••••• from the server: its values
// were never sent. A standalone page (US-P4.2.2): a private link needs sign-in, a public one none; the server answers
// it with Referrer-Policy: no-referrer, and with a 404 when the token opens nothing. A live ref link (US-P4.3.1) shows
// the rows its locked query gives now: the page has no box to change the query or its values. It says when those
// rows were fetched (a result is reused for a minute) and when they were cut at the row cap (US-P4.3.2).
import "../styles/db.css";
import { useEffect, useMemo, useState } from "react";
import { api } from "../lib/ipc";
import { Icon } from "../components/Icon";
import { Seg } from "../components/Seg";
import { copyText } from "../store/conns";
import { refNote, snapshotJSON, type ShareOpened } from "../lib/share";
import type { DBValue } from "../lib/types";

const SCREEN_ID = "SCR-DBW-SHARE";
const NUMERIC = /int|numeric|decimal|float|double|real|serial|money/i;
const cellText = (v: DBValue) => (v === null ? "" : typeof v === "string" ? v : String(v));

export function ShareScreen({ token }: { token: string }) {
  const dev = import.meta.env.DEV;
  const [snap, setSnap] = useState<ShareOpened>();
  const [err, setErr] = useState("");
  const [view, setView] = useState<"grid" | "json">("grid");
  useEffect(() => {
    setSnap(undefined);
    setErr("");
    api.shareOpen(token).then(setSnap, (e: unknown) => {
      const status = (e as { status?: number } | undefined)?.status;
      setErr(status === 404 ? "This link doesn't exist, or its share was stopped." : e instanceof Error ? e.message : String(e));
    });
  }, [token]);
  const json = useMemo(() => (snap ? JSON.stringify(snapshotJSON(snap), null, 2) : ""), [snap]);
  const n = snap?.rows.length ?? 0;
  const note = snap ? refNote(snap, (ms) => new Date(ms).toLocaleString()) : undefined;
  return (
    <div className="screen" style={{ position: "relative", display: "flex", flexDirection: "column", height: "100%", minHeight: 0 }} {...(dev ? { "data-screen-id": SCREEN_ID } : {})}>
      <div className="dbx-selbar">
        <Icon name="rows" size={13} />
        <span>{snap ? `${n.toLocaleString()} shared row${n === 1 ? "" : "s"} · ${snap.kind === "ref" ? "live ref" : "snapshot"} · ${snap.public ? "public" : "private"} link · ${new Date(snap.createdAt).toLocaleString()}` : err ? "Shared rows" : "Loading…"}</span>
        <span className="spacer" />
        {snap && <>
          <Seg value={view} onChange={setView} options={[
            { v: "grid", label: "Grid", title: "The rows as a table" },
            { v: "json", label: "JSON", title: "The rows as an array of objects keyed by the column names" },
          ]} />
          <button className="btn ghost sm" title="Copy the rows as JSON" onClick={() => void copyText(json, n === 1 ? "the row" : "the rows")}><Icon name="copy" size={12} />Copy JSON</button>
        </>}
      </div>
      {note && <div className="dbx-selbar" data-ref-note>{note}</div>}
      <div style={{ flex: 1, minHeight: 0, overflow: "auto" }}>
        {err ? <div className="dbx-empty">{err}</div>
          : !snap ? null
          : view === "json" ? <pre className="dbx-text">{json}</pre>
          : (
            <table className="dbx-grid">
              <thead><tr><th className="rn">#</th>{snap.columns.map((c, j) => (
                <th key={j} title={`${c.name} — ${c.type}${snap.masked.includes(c.name) ? " · blurred by the sharer" : ""}`}><span className="dbx-th">{c.name}<span className="dbx-type">{c.type}</span></span></th>
              ))}</tr></thead>
              <tbody>{snap.rows.map((row, i) => (
                <tr key={i}><td className="rn">{i + 1}</td>{snap.columns.map((c, j) => {
                  const v = row[j] ?? null;
                  return <td key={j} className={NUMERIC.test(c.type) ? "num" : undefined}>{v === null ? <span className="dbx-null">NULL</span> : cellText(v)}</td>;
                })}</tr>
              ))}</tbody>
            </table>
          )}
      </div>
      {dev && <span style={{ position: "fixed", right: 8, bottom: 6, zIndex: 400, padding: "1px 6px", borderRadius: 4, background: "rgba(0, 0, 0, .55)", color: "#fff", font: "600 10px/1.5 var(--font-mono)", pointerEvents: "none" }}>{SCREEN_ID}</span>}
    </div>
  );
}
