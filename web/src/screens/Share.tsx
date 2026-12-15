// SCR-DBW-SHARE (spec P4, US-P4.2.1): the rows a share link opens (/share/<token>), as a grid or as JSON
// (API-SHARE-OPEN). A column blurred in the grid it was shared from comes as •••••• from the server: its values
// were never sent. A standalone page (US-P4.2.2): a private link needs sign-in, a public one none; the server answers
// it with Referrer-Policy: no-referrer, and with a 404 when the token opens nothing. A live ref link (US-P4.3.1) shows
// the rows its locked query gives now: the page has no box to change the query or its values. It says when those
// rows were fetched (a result is reused for a minute) and when they were cut at the row cap (US-P4.3.2).
// A viewer may edit cells (double-click) to try values out: the edits stay on this page, JSON and Copy JSON show
// them, and nothing is sent to the server — a reload shows the shared rows again.
import "../styles/db.css";
import { useEffect, useMemo, useRef, useState } from "react";
import { api } from "../lib/ipc";
import { useHotkey } from "../lib/hotkeys";
import { Icon } from "../components/Icon";
import { Seg } from "../components/Seg";
import { JsonView } from "../components/JsonView";
import { FindBar, type FindQ } from "../components/FindBar";
import { copyText } from "../store/conns";
import { refNote, snapshotJSON, type ShareOpened } from "../lib/share";
import type { DBValue } from "../lib/types";

const SCREEN_ID = "SCR-DBW-SHARE";
const NUMERIC = /int|numeric|decimal|float|double|real|serial|money/i;
const cellText = (v: DBValue) => (v === null ? "" : typeof v === "string" ? v : String(v));
/** Where ⌘F looks: the grid's rows (not their numbers) or the JSON. */
const FIND_IN = ".dbx-grid tbody, .dbx-text";
const FIND_SKIP = ".rn";

export function ShareScreen({ token }: { token: string }) {
  const dev = import.meta.env.DEV;
  const [snap, setSnap] = useState<ShareOpened>();
  const [err, setErr] = useState("");
  const [view, setView] = useState<"grid" | "json">("grid");
  const [edits, setEdits] = useState<Record<string, DBValue>>({}); // "row:col" → the value typed; never saved
  const [editing, setEditing] = useState<string>();
  const bodyRef = useRef<HTMLDivElement>(null);
  const [find, setFind] = useState<FindQ>(); // ⌘F over the rows or the JSON; undefined: closed
  const [findTick, setFindTick] = useState(0); // ⌘F again: back to its box
  useHotkey((k, ev) => {
    if (k !== "find" || !snap) return;
    ev.preventDefault();
    setFind((f) => f ?? { q: "", cs: false });
    setFindTick((t) => t + 1);
  });
  useEffect(() => {
    setSnap(undefined);
    setErr("");
    setEdits({});
    setEditing(undefined);
    api.shareOpen(token).then(setSnap, (e: unknown) => {
      const status = (e as { status?: number } | undefined)?.status;
      setErr(status === 404 ? "This link doesn't exist, or its share was stopped." : e instanceof Error ? e.message : String(e));
    });
  }, [token]);
  // The rows as on screen: the shared values with this page's edits over them.
  const rows = useMemo(() => (snap ? snap.rows.map((row, i) => snap.columns.map((_, j) => {
    const k = i + ":" + j;
    return k in edits ? edits[k] : row[j] ?? null;
  })) : []), [snap, edits]);
  const json = useMemo(() => (snap ? JSON.stringify(snapshotJSON({ columns: snap.columns, rows }), null, 2) : ""), [snap, rows]);
  const n = snap?.rows.length ?? 0;
  const edited = Object.keys(edits).length;
  /** A cell typed in: a number in a numeric column stays a number; back to the shared value drops the edit. */
  const commit = (i: number, j: number, text: string) => {
    setEditing(undefined);
    if (!snap) return;
    const orig = snap.rows[i]?.[j] ?? null;
    const v: DBValue = NUMERIC.test(snap.columns[j].type) && text.trim() !== "" && Number.isFinite(Number(text)) ? Number(text) : text;
    setEdits((e) => {
      const next = { ...e };
      const k = i + ":" + j;
      if (cellText(orig) === text) delete next[k]; else next[k] = v;
      return next;
    });
  };
  const note = snap ? refNote(snap, (ms) => new Date(ms).toLocaleString()) : undefined;
  return (
    <div className="screen" style={{ position: "relative", display: "flex", flexDirection: "column", height: "100%", minHeight: 0 }} {...(dev ? { "data-screen-id": SCREEN_ID } : {})}>
      <div className="dbx-selbar">
        <Icon name="rows" size={13} />
        <span>{snap ? `${n.toLocaleString()} shared row${n === 1 ? "" : "s"} · ${snap.kind === "ref" ? "live ref" : "snapshot"} · ${snap.public ? "public" : "private"} link · ${new Date(snap.createdAt).toLocaleString()}` : err ? "Shared rows" : "Loading…"}</span>
        <span className="spacer" />
        {snap && <>
          {edited > 0 && <>
            <span className="dbx-pending" title="Your edits stay on this page only: nothing is sent to the server, a reload shows the shared rows again">{edited} edit{edited === 1 ? "" : "s"} · only on this page, nothing is saved</span>
            <button className="btn ghost sm" title="Back to the shared values" onClick={() => setEdits({})}><Icon name="refresh" size={12} />Reset</button>
          </>}
          <Seg value={view} onChange={setView} options={[
            { v: "grid", label: "Grid", title: "The rows as a table" },
            { v: "json", label: "JSON", title: "The rows as an array of objects keyed by the column names" },
          ]} />
          <button className="btn ghost sm" title="Copy the rows as JSON" onClick={() => void copyText(json, n === 1 ? "the row" : "the rows")}><Icon name="copy" size={12} />Copy JSON</button>
        </>}
      </div>
      {note && <div className="dbx-selbar" data-ref-note>{note}</div>}
      {find && snap && <FindBar root={() => bodyRef.current} scope={view} within={FIND_IN} skip={FIND_SKIP} placeholder={view === "json" ? "Find in the JSON" : "Find in the rows"} f={find} set={setFind} focus={findTick} />}
      <div ref={bodyRef} style={{ flex: 1, minHeight: 0, overflow: "auto" }}>
        {err ? <div className="dbx-empty">{err}</div>
          : !snap ? null
          : view === "json" ? <JsonView text={json} />
          : (
            <table className="dbx-grid">
              <thead><tr><th className="rn">#</th>{snap.columns.map((c, j) => (
                <th key={j} title={`${c.name} — ${c.type}${snap.masked.includes(c.name) ? " · blurred by the sharer" : ""}`}><span className="dbx-th">{c.name}<span className="dbx-type">{c.type}</span></span></th>
              ))}</tr></thead>
              <tbody>{rows.map((row, i) => (
                <tr key={i}><td className="rn">{i + 1}</td>{snap.columns.map((c, j) => {
                  const v = row[j] ?? null;
                  const k = i + ":" + j;
                  const cls = [NUMERIC.test(c.type) ? "num" : "", k in edits ? "changed" : "", editing === k ? "editing" : ""].filter(Boolean).join(" ");
                  return (
                    <td key={j} className={cls || undefined} title={editing === k ? undefined : "Double-click to edit — only on this page, nothing is saved"} onDoubleClick={() => setEditing(k)}>
                      {editing === k
                        ? <input className="dbx-cell-in" autoFocus defaultValue={cellText(v)} spellCheck={false} onFocus={(e) => e.currentTarget.select()}
                            onBlur={(e) => { if (e.currentTarget.dataset.cancel) setEditing(undefined); else commit(i, j, e.currentTarget.value); }}
                            onKeyDown={(e) => {
                              if (e.key === "Enter") e.currentTarget.blur();
                              if (e.key === "Escape") { e.currentTarget.dataset.cancel = "1"; e.currentTarget.blur(); }
                            }} />
                        : v === null ? <span className="dbx-null">NULL</span> : cellText(v)}
                    </td>
                  );
                })}</tr>
              ))}</tbody>
            </table>
          )}
      </div>
      {dev && <span style={{ position: "fixed", right: 8, bottom: 6, zIndex: 400, padding: "1px 6px", borderRadius: 4, background: "rgba(0, 0, 0, .55)", color: "#fff", font: "600 10px/1.5 var(--font-mono)", pointerEvents: "none" }}>{SCREEN_ID}</span>}
    </div>
  );
}
