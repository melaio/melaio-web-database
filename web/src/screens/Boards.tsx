// SCR-DBW-BOARDS (spec P3, FR-P3.3): dashboards — the owner's saved Scripts as
// tiles on a 12-column grid, the filters they share as :name parameters, and the
// accounts or roles the owner shares them with. Every tile runs for the one
// looking at it, with their own permissions (API-DB-BOARD-RUN).
import "../styles/chart.css";
import "../styles/boards.css";
import { memo, useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type Dispatch, type ReactNode, type SetStateAction } from "react";
import { api } from "../lib/ipc";
import { useApp } from "../store/shell";
import { Icon } from "../components/Icon";
import { MultiSelect, Select, type SelectOption } from "../components/Select";
import { ResultChart } from "../components/ResultChart";
import { chartFromSaved, colKinds, fitsChart, fmtNum } from "../lib/chart";
import { COLS, fitTile, nextPlace, paramsKey, timeIn, timeOut, valueOf, type Values } from "../lib/boards";
import type { DBBoard, DBBoardFilter, DBBoardPeople, DBBoardRun, DBBoardTile, DBBoardViewers, DBResult, DBSavedScript, DBValue } from "../lib/types";

const SCREEN_ID = "SCR-DBW-BOARDS";
// The server's limits (internal/api/boards.go).
const MAX_TILES = 24;
const MAX_FILTERS = 10;
const TABLE_ROWS = 200;

type Draft = { id: string; name: string; tiles: DBBoardTile[]; filters: DBBoardFilter[]; viewers: DBBoardViewers };

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const fail = (e: unknown) => useApp.getState().fail(e);
const go = (id?: string) => useApp.getState().go({ kind: "boards", id });
const noop = () => {};

/** What a tile says when its run was refused (API-DB-BOARD-RUN's error codes). */
function tileError(e: unknown): string {
  const m = msg(e);
  if (m === "script_gone") return "The Script of this tile was deleted.";
  if (m === "read_only") return "A tile runs one statement that only reads: this Script writes, or has several statements.";
  if (m === "forbidden") return "Your roles don't let you query this Script's connection.";
  return m;
}

const place = (t: DBBoardTile) => ({ "--x": t.x + 1, "--w": t.w, "--y": t.y + 1, "--h": t.h }) as CSSProperties;

export function BoardsScreen({ id }: { id?: string }) {
  const [boards, setBoards] = useState<DBBoard[]>();
  const [err, setErr] = useState("");
  const [draft, setDraft] = useState<Draft | null>(null);
  const [saving, setSaving] = useState(false);
  const [scripts, setScripts] = useState<DBSavedScript[]>();
  const [people, setPeople] = useState<DBBoardPeople>();
  const [values, setValues] = useState<Values>({});
  const [nonce, setNonce] = useState(0);

  const load = useCallback(() => {
    setErr("");
    api.dbBoards().then(setBoards, (e) => setErr(msg(e)));
  }, []);
  useEffect(load, [load]);

  const board = boards?.find((b) => b.id === id) ?? (id ? undefined : boards?.[0]);
  // Another dashboard: its own filter values.
  useEffect(() => { setValues({}); }, [board?.id]);

  const patch = (p: Partial<Draft>) => setDraft((d) => (d ? { ...d, ...p } : d));
  const startEdit = (b?: DBBoard) => {
    setDraft(b
      ? { id: b.id, name: b.name, tiles: b.tiles.map((t) => ({ ...t })), filters: b.filters.map((f) => ({ ...f })), viewers: { users: [...(b.viewers?.users ?? [])], roles: [...(b.viewers?.roles ?? [])] } }
      : { id: "", name: "New dashboard", tiles: [], filters: [], viewers: { users: [], roles: [] } });
    if (!scripts) api.dbScripts().then(setScripts, fail);
    if (!people) api.dbBoardPeople().then(setPeople, fail);
  };
  const save = async () => {
    if (!draft) return;
    setSaving(true);
    try {
      const saved = await api.dbSaveBoard({
        id: draft.id || undefined, name: draft.name.trim(),
        tiles: draft.tiles.map(({ script, x, y, w, h }) => ({ script, x, y, w, h })),
        filters: draft.filters, viewers: draft.viewers,
      });
      setBoards((bs) => [saved, ...(bs ?? []).filter((b) => b.id !== saved.id)]);
      setDraft(null);
      go(saved.id);
    } catch (e) {
      fail(e);
    } finally {
      setSaving(false);
    }
  };
  const remove = async (b: DBBoard) => {
    const ok = await useApp.getState().confirm({ title: `Delete the dashboard “${b.name}”?`, body: "Its tiles go, and the people it's shared with no longer see it. The Scripts stay.", ok: "Delete", danger: true });
    if (!ok) return;
    try {
      await api.dbDeleteBoard(b.id);
      setBoards((bs) => bs?.filter((x) => x.id !== b.id));
      go();
    } catch (e) {
      fail(e);
    }
  };

  const dev = import.meta.env.DEV;
  const creating = draft !== null && !draft.id;
  let main: ReactNode;
  if (err) main = <div className="bd-msg" role="alert"><p>{err}</p><button type="button" className="btn sm" onClick={load}>Try again</button></div>;
  else if (!boards) main = <div className="bd-msg">Loading…</div>;
  else if (draft) main = <Editor draft={draft} set={patch} scripts={scripts} people={people} saving={saving} onSave={save} onCancel={() => setDraft(null)} />;
  else if (board) main = <BoardView board={board} values={values} setValues={setValues} nonce={nonce} onRefresh={() => setNonce((n) => n + 1)} onEdit={() => startEdit(board)} onDelete={() => remove(board)} />;
  else main = (
    <div className="bd-msg">
      <p>{id ? "No dashboard of yours, or shared with you, has this address." : "No dashboard yet. Save queries with their charts as Scripts, then put them on a dashboard."}</p>
      <button type="button" className="btn primary sm" onClick={() => startEdit()}>New dashboard</button>
    </div>
  );
  return (
    <div className="screen bd-screen" {...(dev ? { "data-screen-id": SCREEN_ID } : {})}>
      <aside className="bd-side" aria-label="Dashboards">
        <div className="bd-side-head">
          <span>Dashboards</span>
          <button type="button" className="btn ghost xs icon" title="New dashboard" aria-label="New dashboard" onClick={() => startEdit()}><Icon name="plus" size={13} /></button>
        </div>
        {boards?.map((b) => (
          <a key={b.id} href={`/boards/${encodeURIComponent(b.id)}`} className={"bd-item" + (b.id === board?.id && !creating ? " on" : "")}
            aria-current={b.id === board?.id ? "page" : undefined} onClick={(e) => { e.preventDefault(); setDraft(null); go(b.id); }}>
            <span className="bd-item-name">{b.name}</span>
            {!b.mine && <span className="bd-item-sub">shared by {b.owner}</span>}
          </a>
        ))}
      </aside>
      <main className="bd-main">{main}</main>
      {dev && <span className="bd-badge">{SCREEN_ID}</span>}
    </div>
  );
}

function BoardView({ board, values, setValues, nonce, onRefresh, onEdit, onDelete }: {
  board: DBBoard; values: Values; setValues: Dispatch<SetStateAction<Values>>; nonce: number; onRefresh(): void; onEdit(): void; onDelete(): void;
}) {
  return (
    <>
      <header className="bd-head">
        <h1>{board.name}</h1>
        {!board.mine && <span className="bd-owner">shared by {board.owner}</span>}
        <span className="bd-grow" />
        <button type="button" className="btn ghost sm" onClick={onRefresh} title="Run every tile again, past the 5-minute cache"><Icon name="refresh" size={13} /><span>Refresh</span></button>
        {board.mine && <button type="button" className="btn sm" onClick={onEdit}><Icon name="edit" size={13} /><span>Edit</span></button>}
        {board.mine && <button type="button" className="btn ghost sm icon" onClick={onDelete} title="Delete the dashboard" aria-label="Delete the dashboard"><Icon name="trash" size={13} /></button>}
      </header>
      {board.filters.length > 0 && (
        <div className="bd-filters" role="group" aria-label="Filters">
          {board.filters.map((f) => <FilterInput key={f.name} f={f} value={valueOf(f, values)} onCommit={(v) => setValues((vs) => ({ ...vs, [f.name]: v }))} />)}
          {Object.keys(values).length > 0 && <button type="button" className="btn ghost xs" onClick={() => setValues({})}>Reset</button>}
        </div>
      )}
      {board.tiles.length === 0 ? (
        <div className="bd-msg"><p>This dashboard has no tile yet.</p>{board.mine && <button type="button" className="btn sm" onClick={onEdit}>Add tiles</button>}</div>
      ) : (
        <div className="bd-grid">
          {board.tiles.map((t, i) => (
            // A saved change remounts the tiles: their index is the saved one's.
            <Tile key={`${board.id}:${board.updated}:${i}`} boardId={board.id} index={i} tile={t} pkey={paramsKey(t, board.filters, values)} nonce={nonce} />
          ))}
        </div>
      )}
    </>
  );
}

/** A text filter takes its value on Enter or when it loses the focus; a time filter as it's picked. */
function FilterInput({ f, value, onCommit }: { f: DBBoardFilter; value: string; onCommit(v: string): void }) {
  const [v, setV] = useState(value);
  useEffect(() => setV(value), [value]);
  const label = f.label || f.name;
  if (f.kind === "time") {
    return (
      <label className="bd-filter"><span>{label}</span>
        <input type="datetime-local" className="input sm" value={timeIn(v)} onChange={(e) => { setV(e.target.value); onCommit(e.target.value); }} />
      </label>
    );
  }
  const commit = () => { if (v !== value) onCommit(v); };
  return (
    <label className="bd-filter"><span>{label}</span>
      <input className="input sm" value={v} placeholder={`:${f.name}`} onChange={(e) => setV(e.target.value)} onBlur={commit} onKeyDown={(e) => { if (e.key === "Enter") commit(); }} />
    </label>
  );
}

type TileState = { busy: boolean; run?: DBBoardRun; err?: string };

/** One tile: its Script's answer for the viewer, as its chart (or a table), when it was fetched, and ↻. */
const Tile = memo(function Tile({ boardId, index, tile, pkey, nonce }: { boardId: string; index: number; tile: DBBoardTile; pkey: string; nonce: number }) {
  const [st, setSt] = useState<TileState>({ busy: !tile.gone });
  const seq = useRef(0);
  const run = useCallback((fresh: boolean) => {
    if (tile.gone) return;
    const n = ++seq.current;
    setSt((s) => ({ ...s, busy: true }));
    api.dbRunBoard(boardId, index, JSON.parse(pkey) as Values, fresh).then(
      (res) => { if (n === seq.current) setSt({ busy: false, run: res }); },
      (e) => { if (n === seq.current) setSt({ busy: false, err: tileError(e) }); },
    );
  }, [boardId, index, pkey, tile.gone]);
  // Its filters changed: the cache may answer. Refresh (the nonce moved): past it (US-P3.3.3).
  const seen = useRef(nonce);
  useEffect(() => {
    const fresh = seen.current !== nonce;
    seen.current = nonce;
    run(fresh);
  }, [run, nonce]);

  const r = st.run?.result;
  const kinds = useMemo(() => (r ? colKinds(r) : []), [r]);
  const cfg = useMemo(() => chartFromSaved(tile.chart), [tile.chart]);
  let body: ReactNode;
  if (tile.gone) body = <div className="bd-tile-msg">The Script of this tile was deleted.</div>;
  else if (st.err) body = <div className="bd-tile-msg err" role="alert">{st.err}</div>;
  else if (!r) body = <div className="bd-tile-msg">Running…</div>;
  else if (r.error) body = <div className="bd-tile-msg err" role="alert">{r.error}</div>;
  else if (cfg && fitsChart(cfg, r, kinds)) body = <ResultChart r={r} kinds={kinds} cfg={cfg} onChange={noop} bare />;
  else body = <MiniTable r={r} />;
  const res = st.run;
  const at = res ? new Date(res.at) : undefined;
  return (
    <section className="bd-tile" style={place(tile)} aria-busy={st.busy}>
      <header className="bd-tile-head">
        <span className="bd-tile-name" title={tile.name}>{tile.name ?? "Deleted Script"}</span>
        {res && at && (
          <span className="bd-tile-at" title={`Fetched ${at.toLocaleString()}` + (res.cached ? ", kept for 5 minutes: ↻ runs it again" : "")}>
            {res.cached ? "cached · " : ""}{at.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}
          </span>
        )}
        {!tile.gone && (
          <button type="button" className="btn ghost xs icon" disabled={st.busy} onClick={() => run(true)} title="Run again" aria-label="Run this tile again">
            <Icon name="refresh" size={12} className={st.busy ? "bd-spin" : undefined} />
          </button>
        )}
      </header>
      <div className="bd-tile-body">{body}</div>
    </section>
  );
});

const cell = (v: DBValue) => (v === null ? "NULL" : String(v));

/** A tile without a chart (or one its rows no longer fit): the first rows as a table. */
function MiniTable({ r }: { r: DBResult }) {
  if (!r.columns.length) return <div className="bd-tile-msg">{r.affected >= 0 ? `${fmtNum(r.affected)} rows` : "Done."}</div>;
  if (!r.rows.length) return <div className="bd-tile-msg">No rows.</div>;
  const rows = r.rows.slice(0, TABLE_ROWS);
  return (
    <div className="bd-table">
      <table>
        <thead><tr>{r.columns.map((c, j) => <th key={j}>{c.name}</th>)}</tr></thead>
        <tbody>
          {rows.map((row, i) => (
            <tr key={i}>{row.map((v, j) => <td key={j} className={v === null ? "null" : typeof v === "number" ? "num" : undefined}>{cell(v)}</td>)}</tr>
          ))}
        </tbody>
      </table>
      {(r.rows.length > rows.length || r.more) && <div className="bd-more">The first {rows.length} of {fmtNum(r.rows.length)}{r.more ? "+" : ""} rows</div>}
    </div>
  );
}

/** The owner's edit: name, filters, who sees it, and the tiles' place and size. Tiles don't run here: they run by their saved index. */
function Editor({ draft, set, scripts, people, saving, onSave, onCancel }: {
  draft: Draft; set(p: Partial<Draft>): void; scripts?: DBSavedScript[]; people?: DBBoardPeople; saving: boolean; onSave(): void; onCancel(): void;
}) {
  const byId = useMemo(() => new Map((scripts ?? []).map((s) => [s.id, s])), [scripts]);
  const tileOpts: SelectOption[] = (scripts ?? []).map((s) => ({ value: s.id, label: s.name, hint: s.chart ? `${s.chart.type} chart` : "table" }));
  const userOpts: SelectOption[] = (people?.users ?? []).map((u) => ({ value: u.id, label: u.email }));
  const roleOpts: SelectOption[] = (people?.roles ?? []).map((x) => ({ value: x.id, label: x.name }));
  const full = draft.tiles.length >= MAX_TILES;

  const addTile = (sid: string) => {
    const s = byId.get(sid);
    if (!s || full) return;
    set({ tiles: [...draft.tiles, { script: s.id, name: s.name, chart: s.chart ?? null, ...nextPlace(draft.tiles) }] });
  };
  const patchTile = (i: number, p: Partial<DBBoardTile>) => set({ tiles: draft.tiles.map((t, j) => (j === i ? fitTile({ ...t, ...p }) : t)) });
  const patchFilter = (i: number, p: Partial<DBBoardFilter>) => set({ filters: draft.filters.map((f, j) => (j === i ? { ...f, ...p } : f)) });
  const addFilter = (name = "") => {
    if (draft.filters.length < MAX_FILTERS) set({ filters: [...draft.filters, { name, label: "", kind: "text", value: "" }] });
  };
  // The parameters the tiles' Scripts use that no filter fills yet (known once saved).
  const missing = [...new Set(draft.tiles.flatMap((t) => t.params ?? []))].filter((p) => !draft.filters.some((f) => f.name === p));

  return (
    <>
      <header className="bd-head">
        <input className="input bd-name" value={draft.name} onChange={(e) => set({ name: e.target.value })} aria-label="Dashboard name" maxLength={200} autoFocus />
        <span className="bd-grow" />
        <button type="button" className="btn ghost sm" onClick={onCancel} disabled={saving}>Cancel</button>
        <button type="button" className="btn primary sm" onClick={onSave} disabled={saving || !draft.name.trim()}>{saving ? "Saving…" : "Save"}</button>
      </header>
      <div className="bd-edit">
        <section className="bd-sec">
          <h2>Filters</h2>
          <p className="bd-hint">A filter fills the <code>:name</code> parameter of every tile whose Script has it. The database gets the value as a parameter, never as SQL text.</p>
          {draft.filters.map((f, i) => (
            <div className="bd-frow" key={i}>
              <input className="input sm mono" value={f.name} placeholder="name" aria-label="Parameter name" onChange={(e) => patchFilter(i, { name: e.target.value.trim() })} />
              <input className="input sm" value={f.label ?? ""} placeholder="Label" aria-label="Label" onChange={(e) => patchFilter(i, { label: e.target.value })} />
              <Select sm value={f.kind} options={[{ value: "text", label: "Text" }, { value: "time", label: "Date and time" }]} onChange={(k) => patchFilter(i, { kind: k as DBBoardFilter["kind"], value: "" })} ariaLabel="Kind" />
              {f.kind === "time"
                ? <input type="datetime-local" className="input sm" value={timeIn(f.value ?? "")} aria-label="Default value" onChange={(e) => patchFilter(i, { value: timeOut(e.target.value) })} />
                : <input className="input sm" value={f.value ?? ""} placeholder="Default value" aria-label="Default value" onChange={(e) => patchFilter(i, { value: e.target.value })} />}
              <button type="button" className="btn ghost xs icon" onClick={() => set({ filters: draft.filters.filter((_, j) => j !== i) })} title="Remove the filter" aria-label="Remove the filter"><Icon name="x" size={12} /></button>
            </div>
          ))}
          <div className="bd-row">
            <button type="button" className="btn ghost xs" disabled={draft.filters.length >= MAX_FILTERS} onClick={() => addFilter()}><Icon name="plus" size={12} /><span>Filter</span></button>
            {missing.map((p) => <button type="button" key={p} className="btn ghost xs mono" title={`A tile's Script uses :${p}`} disabled={draft.filters.length >= MAX_FILTERS} onClick={() => addFilter(p)}>+ :{p}</button>)}
          </div>
        </section>
        <section className="bd-sec">
          <h2>Shared with</h2>
          <p className="bd-hint">They see this dashboard and run its tiles with their own permissions. They can't change it.</p>
          <div className="bd-row">
            <MultiSelect sm values={draft.viewers.users} options={userOpts} onChange={(users) => set({ viewers: { ...draft.viewers, users: users.filter(Boolean) } })} ariaLabel="Accounts" placeholder={people ? "No account" : "Loading…"} filter />
            <MultiSelect sm values={draft.viewers.roles} options={roleOpts} onChange={(roles) => set({ viewers: { ...draft.viewers, roles: roles.filter(Boolean) } })} ariaLabel="Roles" placeholder={people ? "No role" : "Loading…"} />
          </div>
        </section>
      </div>
      <div className="bd-row">
        <Select sm value="" options={tileOpts} onChange={addTile} filter ariaLabel="Add a tile" disabled={!scripts?.length || full}
          placeholder={!scripts ? "Loading Scripts…" : !scripts.length ? "No saved Script yet" : full ? `${MAX_TILES} tiles at most` : `Add a tile (${draft.tiles.length}/${MAX_TILES})…`} />
      </div>
      {draft.tiles.length > 0 && (
        <div className="bd-grid editing">
          {draft.tiles.map((t, i) => <EditTile key={i} tile={t} onPatch={(p) => patchTile(i, p)} onRemove={() => set({ tiles: draft.tiles.filter((_, j) => j !== i) })} />)}
        </div>
      )}
    </>
  );
}

function EditTile({ tile, onPatch, onRemove }: { tile: DBBoardTile; onPatch(p: Partial<DBBoardTile>): void; onRemove(): void }) {
  const b = (label: string, icon: string | null, p: Partial<DBBoardTile>, off: boolean) => (
    <button type="button" className="btn ghost xs" title={label} aria-label={label} disabled={off} onClick={() => onPatch(p)}>{icon ? <Icon name={icon} size={12} /> : label.slice(0, 1) === "W" || label.slice(0, 1) === "H" ? label.slice(0, 2) : label}</button>
  );
  return (
    <section className="bd-tile" style={place(tile)}>
      <header className="bd-tile-head">
        <span className="bd-tile-name" title={tile.name}>{tile.name ?? "Deleted Script"}</span>
        <button type="button" className="btn ghost xs icon" onClick={onRemove} title="Remove the tile" aria-label="Remove the tile"><Icon name="x" size={12} /></button>
      </header>
      <div className="bd-tile-edit">
        <div role="group" aria-label="Move">
          {b("Move left", "chevL", { x: tile.x - 1 }, tile.x <= 0)}
          {b("Move up", "chevU", { y: tile.y - 1 }, tile.y <= 0)}
          {b("Move down", "chevD", { y: tile.y + 1 }, false)}
          {b("Move right", "chevR", { x: tile.x + 1 }, tile.x + tile.w >= COLS)}
        </div>
        <div role="group" aria-label="Size">
          {b("W− narrower", null, { w: tile.w - 1 }, tile.w <= 1)}
          {b("W+ wider", null, { w: tile.w + 1 }, tile.w >= COLS)}
          <span className="bd-size">{tile.w}×{tile.h}</span>
          {b("H− shorter", null, { h: tile.h - 1 }, tile.h <= 1)}
          {b("H+ taller", null, { h: tile.h + 1 }, tile.h >= 12)}
        </div>
        <span className="bd-hint">{tile.gone ? "its Script was deleted" : tile.chart ? `${tile.chart.type} chart` : "table"}</span>
      </div>
    </section>
  );
}
