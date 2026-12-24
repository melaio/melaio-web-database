// The Database tool, a tab of its own — like Navicat: connections (kept in the
// Vault, passwords only in the Keychain; through an SSH host when needed)
// with their schemas, tables and views on the left; tabs on the right — a
// table's rows (filter, sort, edit, add, delete, then Save), its structure and
// DDL, or a query (SQL on the tab's own session, results as grids). Exports
// every row, streamed into a file by the backend: CSV, Excel, JSON, JSON lines,
// Markdown or INSERT statements.
import "../styles/db.css";
import { Fragment, createContext, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import { DT_TOOL_ITEM, Shell, useMyGrants, useServerMe } from "../layout/Frame";
import { openMiniItem } from "../lib/mini";
import { Icon } from "../components/Icon";
import { DriverIcon } from "../components/DriverIcon";
import { Seg } from "../components/Seg";
import { Select } from "../components/Select";
import { SqlEditor } from "../components/SqlEditor";
import { ResultChart } from "../components/ResultChart";
import { JsonPlayground, type JsonSource } from "../components/JsonPlayground";
import { applyWhyNot, QUERY_NO_APPLY } from "../lib/jsonApply";
import { autoChart, chartWhyNot, colKinds, fitsChart, type ChartConfig } from "../lib/chart";
import { transformLine } from "../lib/transform";
import { tableReader, type TableCache } from "../lib/sqltables";
import { askText, closeItems, openMenu, submenu, type MenuEntry } from "../lib/menu";
import { api, errMsg, errRaw, isCancelled } from "../lib/ipc";
import { keyClick } from "../lib/a11y";
import { MonitorPage } from "./DatabaseMonitor";
import { CHInfo } from "./ClickHouseInfo";
import { saveExport, svgToPng } from "../lib/savefile";
import { okToChange, okToRun } from "../lib/dbguard";
import { fillParams, findParams, pasteParams, splitLogged, type ParamValue } from "../lib/sqlparams";
import { COPY_FORMATS, copyAs } from "../lib/dbcopy";
import { guessLinks } from "../lib/dbinfer";
import { DB_CATEGORIES, DB_PRODUCTS, productOf, productOfHost, type DBCategory, type DBProduct } from "../lib/dbcatalog";
import { dbIconUrl } from "../lib/dbicons";
import type { DBCompareRes, DBScriptReq, DBDumpReq, DBEditReq, DBImportFormat, DBImportOpts, DBImportPreview, DBImportReq, DBAnalyzeMaskRes, DBAnalyzeSeedRes, DBAnalyzeSubsetRes, DBAnalyzeTransferRes, DBOperationRun, DBOperationState, DBMaskKind, DBMaskPreview, DBMaskRequest, DBMaskRule, DBRecipe, DBRecipeFile, DBSeedColumnGenerator, DBSeedKind, DBSeedPreview, DBSeedRequest, DBSubsetPreview, DBSubsetRelation, DBSubsetRelationMode, DBSubsetRequest, DBTransferSchemaPolicy, DBTransferWritePolicy, DBWriteOutcome } from "../lib/types";
import { useHotkey, useShown } from "../lib/hotkeys";
import { FindBar, type FindQ } from "../components/FindBar";
import { IDENTITY_COLORS, isWebRuntime, timeAgo } from "../lib/util";
import { setConnFolder } from "../lib/conn-folders";
import type { DBColumn, DBColumnDraft, DBDriver, DBEdit, DBExportFormat, DBExportReq, DBObject, DBPartition, DBResult, DBSchemaDiff, DBSchemaObject, DBSearchRes, DBSort, DBSyncReq, DBSyncSide, DBTableDiff, DBTableDraft, DBRowsReq, DBSchema, DBStmt, DBTableInfo, DBValue, VaultEntry } from "../lib/types";
import { PaneCtx, useApp, usePanes } from "../store/shell";
import { byKind, copyText, hostLabel, useVault } from "../store/conns";
import { canShare, granted, snapshotOf, type ShareAccess, type ShareSource } from "../lib/share";
import { DB_GRID_DEFAULT, browses, connLabel, connURI, dbConns, dbGridConfig, defaultDatabase, driverOf, parseConnString, sideOf, treeKey, useDB, type Side, type AggStage, type ColRule, type ConnState, type DBGridConfig, type DBDraft, type DBRun, type DBScript, type DBTab, type DBView, type ESPage } from "../store/db";
import { DRIVER_DBMS, dbmsLabel, detect, fmtPct, metricsOf, parsePlan, planOfResult, shares, type Dbms } from "../lib/explain";
import { useExplain } from "../store/explain";
import { DeleteButton, Dialog, ErrLine, SecretInput } from "./ssh/parts";
import { DisplaySettingsDialog } from "../components/DisplaySettings";
import { Checklist } from "../components/Checklist";
import { ShareDialog } from "../components/ShareDialog";
import { RedisNav, RedisWorkspace, redisViews } from "./Redis";
import { ESNav, ESWorkspace } from "./Elastic";
import { S3Nav, S3Workspace } from "./S3";
import { BrokerBadge, BrokerHost, closeBroker } from "./BrokersUI";
import { NewDatabaseDialog } from "./NewDatabase";
import { BROKERS, asDriver, brokerOf, driverOfEntry, useBrokers } from "../store/brokers";

const BINARY = /bytea|blob|binary/i;
const NUMERIC = /int|numeric|decimal|float|double|real|serial|money/i;
const cellText = (v: DBValue) => (v === null ? "" : typeof v === "string" ? v : String(v));
const clip = (s: string) => (s.length > 300 ? s.slice(0, 300) + "…" : s);
const oneLine = (s: string, n = 80) => { const x = s.replace(/\s+/g, " ").trim(); return x.length > n ? x.slice(0, n - 1) + "…" : x; };
const quoter = (d?: DBDriver) => (n: string) => (d === "mysql" ? "`" + n.replace(/`/g, "``") + "`" : d === "clickhouse" ? "`" + n.replace(/`/g, "\\`") + "`" : '"' + n.replace(/"/g, '""') + '"');
/** MongoDB: a collection as mongosh writes it (its database is the query tab's, set with use). */
const mongoColl = (name: string) => `db.getCollection(${JSON.stringify(name)})`;
const qualified = (d: DBDriver | undefined, schema: string, name: string) => (d === "mongodb" ? mongoColl(name) : d === "sqlite" && schema === "main" ? quoter(d)(name) : quoter(d)(schema) + "." + quoter(d)(name));
/** Whether a schema is the server's own (those API-DB-TREE marks system; internal/dbc has the same lists): its tables are read only here, also in a tab opened before the tree is read. */
const isSystem = (d: DBDriver | undefined, schema: string) =>
  d === "postgres" ? schema === "information_schema" || schema.startsWith("pg_")
    : d === "mysql" ? ["information_schema", "performance_schema", "mysql", "sys"].includes(schema.toLowerCase())
    : d === "clickhouse" && ["system", "information_schema", "INFORMATION_SCHEMA"].includes(schema);
/** A cell already written as mongosh writes it (ObjectId("…"), { … }) goes into commands as it is; anything else as JSON. */
const SHELL_VALUE = /^(ObjectId|ISODate|NumberLong|NumberInt|NumberDecimal|BinData|UUID|Timestamp)\(|^[[{]/;
const mongoLit = (v: DBValue) => (typeof v === "string" && SHELL_VALUE.test(v) ? v : JSON.stringify(v));
/** Types a row can't be found by (arrays, maps, JSON…). */
const COMPLEX = /(?:^(?:Array|Map|Tuple|Nested|JSON|Object|Variant|Dynamic|AggregateFunction))|json/i;
const sqlString = (s: string) => "'" + s.replace(/'/g, "''") + "'";
const sqlLit = (v: DBValue) => (v === null ? "NULL" : typeof v === "number" ? String(v) : typeof v === "boolean" ? (v ? "TRUE" : "FALSE") : sqlString(v));
type GridCSS = CSSProperties & Record<"--dbx-grid-font" | "--dbx-grid-line" | "--dbx-grid-row", string>;
const gridCSS = (grid: Required<DBGridConfig>): GridCSS => ({
  "--dbx-grid-font": `${grid.fontSize}px`,
  "--dbx-grid-line": `${grid.lineHeight}px`,
  "--dbx-grid-row": `${grid.rowHeight}px`,
});

function toCSV(r: DBResult) {
  const esc = (v: DBValue) => { const s = v === null ? "" : String(v); return /[",\n\r]/.test(s) ? '"' + s.replace(/"/g, '""') + '"' : s; };
  return [r.columns.map((c) => esc(c.name)).join(","), ...r.rows.map((row) => row.map(esc).join(","))].join("\n") + "\n";
}
const toJSON = (r: DBResult) => JSON.stringify(r.rows.map((row) => Object.fromEntries(r.columns.map((c, i) => [c.name, row[i]]))), null, 2) + "\n";
function toInserts(d: DBDriver | undefined, full: string, r: DBResult) {
  if (d === "mongodb") return r.rows.map((row) => `${full}.insertOne({ ${r.columns.map((c, i) => [c.name, row[i]] as const).filter(([, v]) => v !== null).map(([k, v]) => `${JSON.stringify(k)}: ${mongoLit(v)}`).join(", ")} });`).join("\n") + "\n";
  const names = r.columns.map((c) => quoter(d)(c.name)).join(", ");
  return r.rows.map((row) => `INSERT INTO ${full} (${names}) VALUES (${row.map(sqlLit).join(", ")});`).join("\n") + "\n";
}

/** What the backend exports to (the format is the file's extension too). */
const EXPORTS: { fmt: DBExportFormat; label: string }[] = [
  { fmt: "csv", label: "CSV" }, { fmt: "xlsx", label: "Excel (XLSX)" }, { fmt: "json", label: "JSON" },
  { fmt: "jsonl", label: "JSON lines" }, { fmt: "md", label: "Markdown" }, { fmt: "sql", label: "INSERT statements" },
];
/** The formats as menu items; label words each ("As CSV…"). */
const exportItems = (label: (f: string) => string, run: (fmt: DBExportFormat) => void, mongo?: boolean): MenuEntry[] =>
  EXPORTS.map((x) => ({ label: label(mongo && x.fmt === "sql" ? "insertOne commands" : x.label), run: () => run(x.fmt) }));
/** The toast button that shows an exported file in the Finder — the desktop app's: a browser saved a download, with no path. */
const revealAction = (path: string) => (isWebRuntime() ? undefined : [{ label: "Show in Finder", run: () => void api.showInFinder(path) }]);

/** Every row (a table's with its filter and sort, or a query's) streamed into a file by the backend — no row limit.
 *  A toast counts the rows as they go, with Stop; ac stops it too (a query tab's Stop). */
async function exportRows(conn: string, name: string, fmt: DBExportFormat, req: Omit<DBExportReq, "format" | "path">, ac = new AbortController()) {
  let path: string;
  try { path = await api.saveTextFileAs(`${name}.${fmt}`, ""); } catch (e) { useApp.getState().fail(e); return; }
  if (!path || ac.signal.aborted) return;
  const file = path.split("/").pop();
  const token = crypto.randomUUID();
  const stop = [{ label: "Stop", run: () => ac.abort() }];
  let done = false;
  useApp.getState().notify(`Exporting ${file}…`, stop);
  const tick = window.setInterval(() => void api.dbExportProgress(token).then((n) => { if (!done && n) useApp.getState().notify(`Exporting ${file} · ${n.toLocaleString()} rows…`, stop); }, () => {}), 1000);
  try {
    const r = await api.dbExport(conn, token, { ...req, format: fmt, path }, ac.signal);
    done = true;
    if (ac.signal.aborted) useApp.getState().notify(`Stopped exporting ${file}`);
    else useApp.getState().notify(`Exported ${r.rows.toLocaleString()} row${r.rows === 1 ? "" : "s"} to ${file}${r.cut ? ` — ${r.cut}` : ""}`, revealAction(path));
  } catch (e) {
    done = true;
    if (isCancelled(e)) useApp.getState().notify(`Stopped exporting ${file}`); else useApp.getState().fail(e);
  } finally { done = true; window.clearInterval(tick); }
}

/** A reviewed seed plan's generated rows into a file — the same values a run would insert, without writing to the database. */
async function exportSeed(planId: string, digest: string, table: string, fmt: "json" | "jsonl" | "sql") {
  let path: string;
  try { path = await api.saveTextFileAs(`${table}.seed.${fmt}`, ""); } catch (e) { useApp.getState().fail(e); return; }
  if (!path) return;
  const file = path.split("/").pop();
  const token = crypto.randomUUID();
  const ac = new AbortController();
  const stop = [{ label: "Stop", run: () => ac.abort() }];
  let done = false;
  useApp.getState().notify(`Exporting ${file}…`, stop);
  const tick = window.setInterval(() => void api.dbExportProgress(token).then((n) => { if (!done && n) useApp.getState().notify(`Exporting ${file} · ${n.toLocaleString()} rows…`, stop); }, () => {}), 1000);
  try {
    const r = await api.dbExportSeed(token, { planId, digest, table, format: fmt, path }, ac.signal);
    done = true;
    if (ac.signal.aborted) useApp.getState().notify(`Stopped exporting ${file}`);
    else useApp.getState().notify(`Exported ${r.rows.toLocaleString()} row${r.rows === 1 ? "" : "s"} to ${file}`, revealAction(path));
  } catch (e) {
    done = true;
    if (isCancelled(e)) useApp.getState().notify(`Stopped exporting ${file}`); else useApp.getState().fail(e);
  } finally { done = true; window.clearInterval(tick); }
}

/** A reviewed masking plan's rows into a file — masked before they are written, without writing to the database. */
async function exportMask(planId: string, digest: string, table: string, fmt: "csv" | "json" | "jsonl" | "sql" | "md") {
  let path: string;
  try { path = await api.saveTextFileAs(`${table}.masked.${fmt}`, ""); } catch (e) { useApp.getState().fail(e); return; }
  if (!path) return;
  const file = path.split("/").pop();
  const token = crypto.randomUUID();
  const ac = new AbortController();
  const stop = [{ label: "Stop", run: () => ac.abort() }];
  let done = false;
  useApp.getState().notify(`Exporting ${file}…`, stop);
  const tick = window.setInterval(() => void api.dbExportProgress(token).then((n) => { if (!done && n) useApp.getState().notify(`Exporting ${file} · ${n.toLocaleString()} rows…`, stop); }, () => {}), 1000);
  try {
    const r = await api.dbExportMask(token, { planId, digest, table, format: fmt, path }, ac.signal);
    done = true;
    if (ac.signal.aborted) useApp.getState().notify(`Stopped exporting ${file}`);
    else useApp.getState().notify(`Exported ${r.rows.toLocaleString()} masked row${r.rows === 1 ? "" : "s"} to ${file}`, revealAction(path));
  } catch (e) {
    done = true;
    if (isCancelled(e)) useApp.getState().notify(`Stopped exporting ${file}`); else useApp.getState().fail(e);
  } finally { done = true; window.clearInterval(tick); }
}

export function DatabaseScreen({ view }: { view: DBView }) {
  const loaded = useVault((v) => v.loaded);
  const list = useVault((v) => v.list);
  const tabs = useDB((d) => d.tabs);
  const storeActive = useDB((d) => d.active);
  // A second Database pane (a query dragged out beside the first) keeps the tab it opened at: its view names it,
  // and what the tool opens while the user is in this pane follows into it. Without one: the tool's own tab.
  const pinned = view.tab && tabs.some((t) => t.id === view.tab) ? view.tab : undefined;
  const active = pinned ?? storeActive;
  const pane = useContext(PaneCtx);
  useEffect(() => {
    if (!pane) return;
    return useDB.subscribe((s, p) => {
      if (s.active === p.active) return;
      const P = usePanes.getState();
      if (P.stores[P.focus] !== pane) return; // only the pane the user is in follows the tool's active tab
      const v = pane.getState().view;
      if (v.kind !== "db" || v.tab === s.active) return;
      pane.setState({ view: { ...v, tab: s.active } });
    });
  }, [pane]);
  // Melaio closes a connection after 30 idle minutes: its tabs then show Connect instead of looking open.
  useEffect(() => {
    const sync = () => { if (!document.hidden) void useDB.getState().syncOpen(); };
    sync();
    const t = setInterval(sync, 60_000);
    window.addEventListener("focus", sync);
    document.addEventListener("visibilitychange", sync);
    return () => { clearInterval(t); window.removeEventListener("focus", sync); document.removeEventListener("visibilitychange", sync); };
  }, []);
  const split = useDB((d) => d.split);
  const dbConfig = useDB((d) => d.config);
  const grid = useMemo(() => dbGridConfig(dbConfig), [dbConfig]);
  const gridStyle = useMemo(() => gridCSS(grid), [grid]);
  const [dragging, setDragging] = useState<string>(); // a tab dragged from the strip: dropped on a side, it shows beside another
  const [ratioLive, setRatioLive] = useState<number>(); // while the line between the two is dragged
  const ratio = ratioLive ?? split?.ratio ?? 0.5;
  const bodyRef = useRef<HTMLDivElement>(null);
  useEffect(() => { void useVault.getState().load(); void useDB.getState().loadHistory(); void useDB.getState().loadColRules(); }, []);
  useEffect(() => { useDB.getState().remember(view); }, [view]);
  // A view naming a message broker connection opens its tab.
  useEffect(() => {
    if (loaded && view.conn && useVault.getState().list.some((e) => e.id === view.conn && e.kind === "broker")) useDB.getState().openBroker(view.conn);
  }, [view.conn, loaded]);
  const mainRef = useRef<HTMLDivElement>(null);
  const [find, setFind] = useState<FindQ>(); // ⌘F over the result on screen; undefined: closed
  const [findTick, setFindTick] = useState(0); // ⌘F again: back to its box
  const hit = useMemo(() => {
    if (!find?.q) return undefined;
    const n = find.cs ? find.q : find.q.toLowerCase();
    return (s: string) => (find.cs ? s : s.toLowerCase()).includes(n);
  }, [find]);
  // ⌘W closes the tab on screen (a table or a query), not the tool.
  useHotkey((k, ev) => {
    if (k === "find") {
      const t = tabs.find((x) => x.id === active);
      if (!t || t.kind === "redis" || t.kind === "es" || t.kind === "s3" || t.kind === "broker" || t.kind === "diagram" || t.kind === "monitor" || document.querySelector(".overlay")) return;
      ev.preventDefault();
      setFind((f) => f ?? { q: "", cs: false });
      setFindTick((n) => n + 1);
      return;
    }
    if (k !== "close-tab" || document.querySelector(".overlay")) return;
    const a = active;
    if (!a) return;
    ev.preventDefault();
    useDB.getState().closeTab(a);
  });
  const tab = tabs.find((t) => t.id === active);
  // Tabs opened this session stay mounted (hidden when not on screen): switching back keeps their rows, results and edits.
  const [seen, setSeen] = useState<string[]>([]);
  useEffect(() => { if (active && !seen.includes(active)) setSeen((s) => [...s, active]); }, [active, seen]);
  useEffect(() => {
    for (const m of [queryResults, tableViews, tableInfos, redisViews] as Map<string, unknown>[]) for (const id of [...m.keys()]) if (!tabs.some((t) => t.id === id)) m.delete(id);
  }, [tabs]);
  const live = tabs.filter((t) => t.id === active || seen.includes(t.id) || t.id === split?.left || t.id === split?.right);
  const conn = list.find((e) => e.id === (tab?.conn ?? view.conn));
  /** Drags the line between the two tabs of the split view; kept. */
  const startGut = (e: React.PointerEvent<HTMLDivElement>) => {
    const box = bodyRef.current?.getBoundingClientRect();
    if (!box || e.button !== 0) return;
    e.preventDefault();
    const el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    let r = ratio;
    const move = (m: PointerEvent) => { r = Math.min(0.85, Math.max(0.15, (m.clientX - box.left) / box.width)); setRatioLive(r); };
    const up = () => {
      el.removeEventListener("pointermove", move); el.removeEventListener("pointerup", up); el.removeEventListener("pointercancel", up);
      setRatioLive(undefined);
      useDB.getState().setSplitRatio(r);
    };
    el.addEventListener("pointermove", move); el.addEventListener("pointerup", up); el.addEventListener("pointercancel", up);
  };
  const main = !loaded ? <Loading text="Reading your connections…" /> : (
    <div className="dbx-main" ref={mainRef} style={gridStyle}>
      {find && tab && <ResultFind main={mainRef} f={find} set={setFind} focus={findTick} />}
      {tab ? (
        <div className={"dbx-body" + (split ? " split" : "")} ref={bodyRef} style={{ gridTemplateColumns: split ? `minmax(0, ${ratio}fr) 6px minmax(0, ${1 - ratio}fr)` : "minmax(0, 1fr)" }}>
          {split ? (["left", "right"] as const).map((g) => <DBTabs key={g} side={g} active={active} onDrag={setDragging} />) : <DBTabs active={active} onDrag={setDragging} />}
          <FindHit.Provider value={hit}>
            {live.map((t) => {
              // Every page is the body's child whichever side it's on: splitting or moving a tab draws nothing again.
              const shown = split ? t.id === split.left || t.id === split.right : t.id === active;
              return (
                <div key={t.id} className={"dbx-pane" + (shown ? "" : " off") + (t.id === active ? " on" : "")} style={{ gridColumn: split && sideOf(t) === "right" ? 3 : 1 }}
                  onPointerDownCapture={shown && t.id !== active ? () => useDB.getState().activate(t.id) : undefined}>
                  {t.kind === "table" ? <TablePage tab={t} /> : t.kind === "diagram" ? <DiagramPage tab={t} /> : t.kind === "monitor" ? <MonitorPage tab={t} /> : t.kind === "overview" ? <OverviewPage tab={t} /> : t.kind === "redis" ? <RedisHost tab={t} /> : t.kind === "es" ? <ESHost tab={t} /> : t.kind === "s3" ? <S3Host tab={t} /> : t.kind === "broker" ? <BrokerHost tab={t} /> : <QueryPage tab={t} />}
                </div>
              );
            })}
          </FindHit.Provider>
          {split && (
            <div className="split-gut dbx-gut" role="separator" aria-orientation="vertical" title="Drag to resize · double-click for equal sizes"
              onPointerDown={startGut} onDoubleClick={() => useDB.getState().setSplitRatio(0.5)}><span /></div>
          )}
          {dragging && tabs.length > 1 && <TabDrop id={dragging} ratio={split ? ratio : undefined} done={() => setDragging(undefined)} />}
        </div>
      ) : <>{tabs.length > 0 && <DBTabs active={active} onDrag={setDragging} />}<Start /></>}
    </div>
  );
  return (
    <>
      <Shell crumbs={[{ label: "Database" }, ...(conn ? [{ label: conn.name }] : []), ...(tab ? [{ label: tab.title }] : [])]} side={<DBSide />} main={main} noCtx ownSide="db" />
      <NewTableHost />
      <SchemaDiffHost />
      <DataSearchHost />
      <ImportHost />
      <DumpHost />
      <ScriptHost />
      <TransferHost />
      <SeedHost />
      <SubsetHost />
      <MaskHost />
      <DataOperationsHost />
      <CompareHost />
    </>
  );
}

// ---------------------------------------------------------------- ⌘F: find in the result on screen

/** What ⌘F looks for (none: closed): MongoDB's documents open the fields that hold it. */
const FindHit = createContext<((s: string) => boolean) | undefined>(undefined);
/** Where it looks: grids' rows, text results, documents, and the Structure / DDL / Schema / Indexes pages. */
const FIND_IN = ".dbx-grid tbody, .dbx-text, .mdoc-list, .dbx-scroll";
const FIND_SKIP = ".rn, button, .mdoc-acts";

/** The ⌘F bar over the tab on screen (the pane shown, or the one active in a split view). */
function ResultFind({ main, f, set, focus }: { main: React.RefObject<HTMLDivElement | null>; f: FindQ; set(f?: FindQ): void; focus: number }) {
  const active = useDB((d) => d.active);
  const pane = () => main.current?.querySelector(":scope > .dbx-body > .dbx-pane.on, :scope > .dbx-pane:not(.off)") ?? null;
  return <FindBar root={pane} scope={active} within={FIND_IN} skip={FIND_SKIP} placeholder="Find in the result" f={f} set={set} focus={focus} />;
}

/** Folders nest as paths ("Production/EU"): the folder it's in ("" = top level), its own name, and whether g is f or inside it. */
const folderParent = (f: string) => (f.includes("/") ? f.slice(0, f.lastIndexOf("/")) : "");
const folderLeaf = (f: string) => f.slice(f.lastIndexOf("/") + 1);
const inFolder = (g: string, f: string) => g === f || g.startsWith(f + "/");
const folderLabel = (f: string) => f.split("/").join(" › ");

/** Engines whose sidebar tree starts at the server's databases (their schemas are databases); PostgreSQL lists them through dbs. */
const DB_LEVEL = ["mysql", "clickhouse", "mongodb"];

// ---------------------------------------------------------------- sidebar

function DBSide() {
  const all = useVault((v) => v.list);
  // Databases and message brokers in one list: a broker is dragged, folded and opened like any connection.
  const conns = all.filter((e) => e.kind === "db" || e.kind === "broker");
  const brokers = useBrokers((b) => b.conns);
  const D = useDB();
  const me = useServerMe();
  const [q, setQ] = useState("");
  const needle = q.trim().toLowerCase();
  const here = D.tabs.find((t) => t.id === D.active)?.conn;
  const [picking, setPicking] = useState<{ e: VaultEntry; x: number; y: number }>(); // the database picker, open on a connection
  const [newDb, setNewDb] = useState<VaultEntry>(); // the New database dialog, open on a connection
  /** The server's databases the sidebar lists under a connection (loaded once connected); undefined when its tree has no database level. */
  const dbNames = (e: VaultEntry) => D.dbs[e.id] ?? (DB_LEVEL.includes(driverOf(e.driver).v) ? D.trees[treeKey(e.id)]?.map((s) => s.name) : undefined);
  /** Connects when it isn't yet; false when it couldn't (and says why). */
  const ready = async (e: VaultEntry) => {
    if (useDB.getState().conns[e.id]?.status === "open") return true;
    if (await useDB.getState().connect(e.id)) return true;
    const s = useDB.getState().conns[e.id]; if (s?.status === "error") useApp.getState().fail(s.cause ?? s.error);
    return false;
  };
  const open = async (e: VaultEntry) => {
    if (D.conns[e.id]?.status === "open") { D.toggle(e.id); return; }
    if (await ready(e)) useDB.getState().toggle(e.id, true);
  };
  // PostgreSQL, MongoDB: a click lists the databases on the right; the arrow opens the tree.
  // The view opens first, so the pane shows the connection at once (Connecting…, then its databases).
  const browse = (e: VaultEntry) => { useDB.getState().openOverview(e.id); void ready(e); };
  // Redis: a click opens its Browser (its pages show under it).
  const openRedis = (e: VaultEntry) => { useDB.getState().openRedis(e.id); void ready(e).then((ok) => { if (ok) useDB.getState().toggle(e.id, true); }); };
  // Elasticsearch: a click opens its Indices (its pages show under it).
  const openES = (e: VaultEntry, page?: ESPage) => { useDB.getState().openES(e.id, page); void ready(e).then((ok) => { if (ok) useDB.getState().toggle(e.id, true); }); };
  // S3: a click opens its Buckets workspace (its buckets show under it).
  const openS3 = (e: VaultEntry, bucket?: string) => { useDB.getState().openS3(e.id, bucket); void ready(e).then((ok) => { if (ok) useDB.getState().toggle(e.id, true); }); };
  /** Connect a connection and show it: its view on the right, or — the engines without one (MySQL, ClickHouse, SQLite) — its tree. */
  const openConn = (e: VaultEntry) => void (browses(e.driver) ? browse(e) : e.driver === "redis" ? openRedis(e) : e.driver === "elasticsearch" ? openES(e) : e.driver === "s3" ? openS3(e) : open(e));
  const twist = async (e: VaultEntry) => {
    const was = D.conns[e.id]?.status === "open";
    if (await ready(e)) useDB.getState().toggle(e.id, was ? !useDB.getState().expanded[e.id] : true);
  };
  /** The Connect button's ▾: connect, or connect and open what the engine opens. */
  const connectMenu = (e: VaultEntry, x: React.MouseEvent) => {
    const r = (x.currentTarget as HTMLElement).getBoundingClientRect();
    const then = (fn: () => void) => () => void ready(e).then((ok) => { if (ok) fn(); });
    openMenu(r.left, r.bottom + 4, [
      { label: "Connect", icon: "plug", run: () => openConn(e) },
      "-",
      ...(browses(e.driver) ? [{ label: "Connect, then list the databases", icon: "database", run: () => void browse(e) }] : []),
      ...(e.driver === "redis" ? [{ label: "Connect, then open the Browser", icon: "key", run: () => void openRedis(e) }]
        : e.driver === "elasticsearch" ? [{ label: "Connect, then open the Indices", icon: "rows", run: () => void openES(e) }, { label: "Connect, then open the Console", icon: "terminal", run: () => void openES(e, "console") }]
        : e.driver === "s3" ? [{ label: "Connect, then open the Buckets", icon: "box", run: () => void openS3(e) }]
        : [{ label: "Connect, then open a query", icon: "code", run: then(() => useDB.getState().openQuery(e.id)) }]),
      ...(e.driver === "mongodb" ? [{ label: "Connect, then open the MongoDB shell", icon: "terminal", run: then(() => openShell(e.id)) }] : []),
    ]);
  };
  /** Engines whose server makes a database with CREATE DATABASE (MongoDB makes one on first write, SQLite is a file). */
  const canCreateDb = (e: VaultEntry) => e.kind !== "broker" && !e.readOnly && ["postgres", "mysql", "clickhouse"].includes(driverOf(e.driver).v);
  /** Asks for a name and the engine's options (charset, collation, encoding…), then opens a query tab with CREATE DATABASE filled in; nothing runs until it is run there. */
  const newDatabase = (e: VaultEntry) => setNewDb(e);
  /** The tab a connection opens in a mini window: its overview, or its own tab for Redis, Elasticsearch, S3 and brokers. */
  const miniConnTab = (e: VaultEntry): DBTab => e.kind === "broker" ? { id: "", conn: e.id, kind: "broker", title: e.name }
    : e.driver === "redis" ? { id: "", conn: e.id, kind: "redis", title: e.name }
    : e.driver === "elasticsearch" ? { id: "", conn: e.id, kind: "es", title: e.name }
      : e.driver === "s3" ? { id: "", conn: e.id, kind: "s3", title: e.name }
        : { id: "", conn: e.id, kind: "overview", database: e.database, title: e.name };
  /** This account's own colour for a connection (API-CONN-COLOR); "" takes it away. */
  const setColor = async (e: VaultEntry, color: string) => {
    try { await api.dbConnColor(e.id, color); await useVault.getState().load(); } catch (x) { useApp.getState().fail(x); }
  };
  /** The Color submenu: only the web server keeps a colour per account. */
  const colorItems = (e: VaultEntry): MenuEntry[] => !isWebRuntime() ? [] : ["-", submenu("Color", [
    { swatches: IDENTITY_COLORS.map((c) => ({ color: c, title: c, on: e.color?.toLowerCase() === c, run: () => void setColor(e, c) })) },
    "-",
    { label: "Custom color…", icon: "droplet", run: () => pickColor(e.color, (c) => void setColor(e, c)) },
    { label: "No color", icon: "x", disabled: !e.color, run: () => void setColor(e, "") },
  ], "palette", "Your own color for this connection: its row and its tabs show it")];
  const connMenu = (e: VaultEntry, x: number, y: number) => {
    if (e.kind === "broker") {
      // A broker connects by opening its tab.
      const on = brokers[e.id]?.status === "open";
      openMenu(x, y, [
        on ? { label: "Disconnect", icon: "plug", run: () => closeBroker(e.id) } : { label: "Connect", icon: "plug", run: () => D.openBroker(e.id) },
        "-",
        { label: "Open in a Mini Window", icon: "maximize", title: "This connection alone, in a small window of its own, always on top", run: () => openMiniItem("db", `Database · ${e.name}`, { kind: "db" }, { kind: "db", tab: miniConnTab(e) }, { x: window.screenX + x, y: window.screenY + y }) },
        ...colorItems(e),
      ]);
      return;
    }
    const on = D.conns[e.id]?.status === "open";
    openMenu(x, y, [
      on ? { label: "Disconnect", icon: "plug", run: () => void D.disconnect(e.id) } : { label: "Connect", icon: "plug", run: () => openConn(e) },
      ...(e.driver === "redis" ? [{ label: "Browser", icon: "key", run: () => void openRedis(e) }, { label: "Workbench", icon: "terminal", run: () => D.openRedis(e.id, "workbench") }]
        : e.driver === "elasticsearch" ? [{ label: "Cluster", icon: "server", run: () => void openES(e, "cluster") }, { label: "Indices", icon: "rows", run: () => void openES(e) }, { label: "Shards", icon: "grid", run: () => void openES(e, "shards") }, { label: "Templates", icon: "layout", run: () => void openES(e, "templates") }, { label: "Snapshots", icon: "history", run: () => void openES(e, "snapshots") }, { label: "Console", icon: "terminal", run: () => void openES(e, "console") }]
        : e.driver === "s3" ? [{ label: "Buckets", icon: "box", run: () => void openS3(e) }]
        : [{ label: "New query", icon: "code", run: () => D.openQuery(e.id) }]),
      ...(e.driver === "mongodb" ? [{ label: "Open MongoDB shell", icon: "terminal", run: () => openShell(e.id) }] : []),
      ...(browses(e.driver) ? [{ label: "Databases", icon: "database", run: () => void browse(e) }] : []),
      ...(canCreateDb(e) ? [{ label: "New database…", icon: "plus", title: "CREATE DATABASE on this server — opens a query tab to review and run", run: () => newDatabase(e) }] : []),
      ...(on && e.driver !== "redis" && e.driver !== "elasticsearch" && e.driver !== "s3" ? [{ label: "Refresh", icon: "refresh", run: () => void D.refresh(e.id) }] : []),
      ...(on && dbNames(e)?.length ? [{ label: "Choose databases…", icon: "database", title: "Which of the server's databases show under this connection here", run: () => setPicking({ e, x, y }) }] : []),
      "-",
      { label: "Open in a Mini Window", icon: "maximize", title: "This connection alone, in a small window of its own, always on top", run: () => openMiniItem("db", `Database · ${e.name}`, { kind: "db" }, { kind: "db", tab: miniConnTab(e) }, { x: window.screenX + x, y: window.screenY + y }) },
      ...colorItems(e),
    ]);
  };
  // Every folder, with the ones above it (a connection in "A/B" makes A show too).
  const folders = (() => {
    const s = new Set<string>();
    for (const f of [...D.folders, ...conns.map((e) => e.folder ?? "")]) for (let p = f; p; p = folderParent(p)) s.add(p);
    return [...s].sort((a, b) => a.localeCompare(b));
  })();
  const [over, setOver] = useState<string>(); // where a dragged connection would go ("": out of folders)
  /** Moves a connection into a folder ("": out of folders); it stays connected.
   *  A web server keeps no folder on a connection, so this browser remembers it. */
  const moveTo = async (e: VaultEntry, folder: string) => {
    if ((e.folder ?? "") === folder) return;
    if (isWebRuntime()) {
      setConnFolder(e.id, folder);
      await useVault.getState().load();
      return;
    }
    try { await useVault.getState().save({ ...e, folder: folder || undefined }, {}); } catch (x) { useApp.getState().fail(x); }
  };
  /** A folder, inside parent ("": at the top). */
  const newFolder = async (x: number, y: number, parent = "") => {
    const name = (await askText(x, y, parent ? `New folder in ${folderLeaf(parent)}` : "New folder", "Production"))?.trim().replace(/\//g, "-");
    if (!name) return;
    const path = parent ? parent + "/" + name : name;
    const S = useDB.getState();
    S.setFolders([...S.folders, path]);
    S.toggle("folder:" + path, true);
    if (parent) S.toggle("folder:" + parent, true);
  };
  /** Renames a folder where it is; the folders and connections inside it go along. */
  const renameFolder = async (f: string, x: number, y: number) => {
    const name = (await askText(x, y, "Rename folder", folderLeaf(f), folderLeaf(f)))?.trim().replace(/\//g, "-");
    if (!name || name === folderLeaf(f)) return;
    const p = folderParent(f), to = p ? p + "/" + name : name;
    const moved = (g: string) => (inFolder(g, f) ? to + g.slice(f.length) : g);
    const S = useDB.getState();
    S.setFolders([...S.folders.map(moved), to]);
    for (const e of conns.filter((c) => c.folder && inFolder(c.folder, f))) await moveTo(e, moved(e.folder!));
  };
  /** Removes a folder and the folders inside it; their connections move up to the folder it was in. */
  const removeFolder = async (f: string) => {
    const p = folderParent(f);
    const S = useDB.getState();
    S.setFolders([...S.folders.filter((g) => !inFolder(g, f)), ...(p ? [p] : [])]);
    for (const e of conns.filter((c) => c.folder && inFolder(c.folder, f))) await moveTo(e, p);
  };
  const folderMenu = (f: string, x: number, y: number) => openMenu(x, y, [
    { label: "New subfolder…", icon: "folder", title: "A folder inside this one", run: () => void newFolder(x, y, f) },
    { label: "Rename…", icon: "edit", run: () => void renameFolder(f, x, y) },
    "-",
    { label: "Remove folder", icon: "trash", danger: true, title: `Its subfolders go too; their connections move ${folderParent(f) ? "up to " + folderLeaf(folderParent(f)) : "out of folders"}`, run: () => void removeFolder(f) },
  ]);
  /** A folder in the tree: its subfolders first, then its connections; the count takes in the subfolders'. */
  const folderNode = (f: string): React.ReactNode => {
    const inside = conns.filter((e) => e.folder === f);
    const subs = folders.filter((g) => folderParent(g) === f);
    const n = conns.filter((e) => e.folder && inFolder(e.folder, f)).length;
    const k = "folder:" + f, exp = D.expanded[k] !== false || !!needle;
    return (
      <div key={"f:" + f}>
        <div className={"dbx-node folder" + (over === f ? " drop" : "")} title={folderLabel(f)} {...dropOn(f)} role="button" tabIndex={0} onClick={() => D.toggle(k, !exp)} onKeyDown={keyClick(() => D.toggle(k, !exp))}
          onContextMenu={(x) => { x.preventDefault(); folderMenu(f, x.clientX, x.clientY); }}>
          <Icon name={exp ? "chevD" : "chevR"} size={10} /><Icon name={exp ? "folderOpen" : "folder"} size={12} />
          <span className="grow ellipsis">{folderLeaf(f)}</span><span className="dbx-n">{n}</span>
          <button className="btn ghost xs icon dbx-more" title="More" onClick={(x) => { x.stopPropagation(); folderMenu(f, x.clientX, x.clientY); }}><Icon name="more" size={12} /></button>
        </div>
        {exp && <div className="dbx-folder-in">{subs.map(folderNode)}{inside.map(node)}{!inside.length && !subs.length && <div className="dbx-node empty">Drag connections here</div>}</div>}
      </div>
    );
  };
  /** Dropping a dragged connection on a folder ("": the list, out of folders). */
  const dropOn = (f: string) => ({
    onDragOver: (x: React.DragEvent) => { if (!x.dataTransfer.types.includes("text/x-db-conn")) return; x.preventDefault(); x.stopPropagation(); x.dataTransfer.dropEffect = "move"; setOver(f); },
    onDragLeave: () => setOver((o) => (o === f ? undefined : o)),
    onDrop: (x: React.DragEvent) => {
      const id = x.dataTransfer.getData("text/x-db-conn");
      if (!id) return;
      x.preventDefault(); x.stopPropagation(); setOver(undefined);
      const e = conns.find((c) => c.id === id);
      if (e) void moveTo(e, f);
    },
  });
  /** A broker connection in the tree: the same row as a database's — dragged onto a folder, clicked to open its tab. */
  const brokerNode = (e: VaultEntry) => {
    const st = brokers[e.id];
    return (
      <div key={e.id} className={"dbx-node conn" + (here === e.id ? " here" : "")} draggable role="button" tabIndex={0} onKeyDown={keyClick(() => D.openBroker(e.id))}
        title={`${brokerOf(driverOfEntry(e)).label} · ${D.config.hideAddr ? e.name : e.host || "localhost"} · drag it onto a folder`}
        onDragStart={(x) => { x.dataTransfer.setData("text/x-db-conn", e.id); x.dataTransfer.effectAllowed = "move"; }} onDragEnd={() => setOver(undefined)}
        onClick={() => D.openBroker(e.id)} onContextMenu={(x) => { x.preventDefault(); connMenu(e, x.clientX, x.clientY); }}>
        <Icon name="chevR" size={10} />
        <BrokerBadge d={driverOfEntry(e)} />
        {e.color && <span className="dbx-conn-color" style={{ background: e.color }} />}
        <span className="grow ellipsis">{e.name}</span>
        {st?.status === "connecting" && <span className="spinner" title="Connecting…" />}
        {st?.status === "open" && (
          <>
            <span className="dbx-dot st" />
            <span className="dbx-cta off" role="presentation" onClick={(x) => x.stopPropagation()}>
              <button title={`${brokerOf(driverOfEntry(e)).label} ${st.info.version ?? ""}`.trim()} onClick={() => closeBroker(e.id)}>Disconnect</button>
            </span>
          </>
        )}
        {st?.status === "error" && (
          <span className="dbx-cta err" role="presentation" onClick={(x) => x.stopPropagation()}>
            <button title={st.error} onClick={() => D.openBroker(e.id)}><Icon name="alert" size={11} />Retry</button>
          </span>
        )}
        {!st && (
          <span className="dbx-cta" role="presentation" onClick={(x) => x.stopPropagation()}>
            <button title="Connect, then open its tab" onClick={() => D.openBroker(e.id)}>Connect</button>
          </span>
        )}
        <button className="btn ghost xs icon dbx-more" title="More" onClick={(x) => { x.stopPropagation(); connMenu(e, x.clientX, x.clientY); }}><Icon name="more" size={12} /></button>
      </div>
    );
  };

  const node = (e: VaultEntry) => {
    if (e.kind === "broker") return brokerNode(e);
    const st = D.conns[e.id], tree = D.trees[treeKey(e.id)], dbs = D.dbs[e.id];
    const exp = st?.status === "open" && (!!D.expanded[e.id] || !!needle);
    // The databases picked for this connection (none picked: all of them show).
    const shown = D.shownDbs[e.id], keep = (name: string) => !shown || shown.includes(name);
    const hidden = shown ? (dbNames(e) ?? []).filter((n) => !keep(n)).length : 0;
    return (
      <div key={e.id}>
        <div className={"dbx-node conn" + (here === e.id ? " here" : "")} title={(D.config.hideAddr ? e.name : connLabel(e)) + (e.tunnelId ? " — through an SSH host" : "") + " · drag it onto a folder"} draggable role="button" tabIndex={0} onKeyDown={keyClick(() => openConn(e))}
          onDragStart={(x) => { x.dataTransfer.setData("text/x-db-conn", e.id); x.dataTransfer.effectAllowed = "move"; }} onDragEnd={() => setOver(undefined)}
          onClick={() => openConn(e)} onContextMenu={(x) => { x.preventDefault(); connMenu(e, x.clientX, x.clientY); }}>
          {browses(e.driver) || e.driver === "redis" || e.driver === "elasticsearch" || e.driver === "s3" ? <Twist open={exp} onClick={() => void twist(e)} /> : <Icon name={exp ? "chevD" : "chevR"} size={10} />}
          <DriverIcon driver={e.driver} product={e.flavor} />
          {e.color && <span className="dbx-conn-color" style={{ background: e.color }} />}
          <span className="grow ellipsis">{e.name}</span>
          {e.prod && <span className="chip sm danger" title="Production: every change asks first">PROD</span>}
          {e.readOnly && <span className="chip sm" title="Read only: only what reads runs">RO</span>}
          {st?.status === "connecting" && <span className="spinner" title={st.step} />}
          {st?.status === "open" && (
            <>
              <span className="dbx-dot st" />
              <span className="dbx-cta off" role="presentation" onClick={(x) => x.stopPropagation()}>
                <button title={`${driverOf(st.info.driver).label} ${st.info.version}${st.info.via ? " · through " + st.info.via : ""}`} onClick={() => void D.disconnect(e.id)}>Disconnect</button>
              </span>
            </>
          )}
          {st?.status === "error" && (
            <span className="dbx-cta err" role="presentation" onClick={(x) => x.stopPropagation()}>
              <button title={st.error} onClick={() => openConn(e)}><Icon name="alert" size={11} />Retry</button>
            </span>
          )}
          {(!st || st.status === "closed") && (
            <span className="dbx-cta" role="presentation" onClick={(x) => x.stopPropagation()}>
              <button title="Connect — opens the connection's view" onClick={() => openConn(e)}>Connect</button>
              <button title="Connect, then open…" onClick={(x) => connectMenu(e, x)}><Icon name="chevD" size={10} /></button>
            </span>
          )}
          <button className="btn ghost xs icon dbx-more" title="More" onClick={(x) => { x.stopPropagation(); connMenu(e, x.clientX, x.clientY); }}><Icon name="more" size={12} /></button>
        </div>
        {exp && (e.driver === "redis" ? <RedisNav conn={e} /> : e.driver === "elasticsearch" ? <ESNav conn={e} /> : e.driver === "s3" ? <S3Nav conn={e} /> : dbs ? <DatabaseList conn={e} dbs={dbs.filter(keep)} needle={needle} />
          : tree && <SchemaList conn={e} tree={DB_LEVEL.includes(driverOf(e.driver).v) ? tree.filter((s) => keep(s.name)) : tree} needle={needle} />)}
        {exp && hidden > 0 && (
          <div className="dbx-node empty dbx-hidden" title="Choose which databases show here" role="button" tabIndex={0} onClick={(x) => setPicking({ e, x: x.clientX, y: x.clientY })}
            onKeyDown={keyClick((el) => { const r = el.getBoundingClientRect(); setPicking({ e, x: r.left, y: r.bottom }); })}>
            {hidden} database{hidden === 1 ? "" : "s"} hidden — choose…
          </div>
        )}
      </div>
    );
  };
  return (
    <>
      <div className="back static"><Icon name="database" size={14} /><b>Database</b><span className="spacer" />
        <button className="btn ghost xs icon" title="Data operations — runs the backend owns" onClick={() => openOperations()}><Icon name="history" size={13} /></button>
        <button className="btn ghost xs icon" title="New folder" onClick={(x) => void newFolder(x.clientX, x.clientY)}><Icon name="folder" size={13} /></button>
        {conns.some(canCreateDb) && (
          <button className="btn ghost xs icon" title="New database — CREATE DATABASE on a connection" onClick={(x) => {
            const r = x.currentTarget.getBoundingClientRect(), list = conns.filter(canCreateDb);
            if (list.length === 1) { newDatabase(list[0]); return; }
            openMenu(r.left, r.bottom + 4, list.map((e) => ({ label: e.name, icon: "database", run: () => newDatabase(e) })));
          }}><Icon name="database" size={13} /></button>
        )}
      </div>
      {conns.length > 0 && <div className="dbx-filter"><input className="input" value={q} onChange={(e) => setQ(e.target.value)} placeholder="Filter tables…" /></div>}
      <div className={"dbx-tree" + (over === "" ? " drop" : "")} {...dropOn("")}>
        {folders.filter((f) => !folderParent(f)).map(folderNode)}
        {conns.filter((e) => !e.folder).map(node)}
        {!conns.length && <div className="sshw-none" style={{ padding: 14 }}>{me?.isAdmin ? "No connections yet — add one under Administration → Connections." : "No connections yet — an admin adds them."}</div>}
        <Scripts conns={dbConns(all)} />
      </div>
      {picking && <DbPicker conn={picking.e} all={dbNames(picking.e) ?? []} x={picking.x} y={picking.y} onClose={() => setPicking(undefined)} />}
      {newDb && <NewDatabaseDialog key={newDb.id} conn={newDb} onClose={() => setNewDb(undefined)} onOpen={(sql, name) => D.openQuery(newDb.id, sql, "Create " + name)} />}
    </>
  );
}

/** Which of a connection's databases the sidebar shows: the ticked ones (all ticked: no filter kept). */
function DbPicker({ conn, all, x, y, onClose }: { conn: VaultEntry; all: string[]; x: number; y: number; onClose(): void }) {
  const [on, setOn] = useState(() => {
    const kept = useDB.getState().shownDbs[conn.id];
    return new Set(kept ? kept.filter((d) => all.includes(d)) : all);
  });
  const [q, setQ] = useState("");
  const box = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState({ left: x, top: y });
  useLayoutEffect(() => {
    const r = box.current?.getBoundingClientRect();
    if (r) setAt({ left: Math.max(8, Math.min(x, window.innerWidth - r.width - 8)), top: Math.max(8, Math.min(y, window.innerHeight - r.height - 8)) });
  }, [x, y]);
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    const out = (ev: MouseEvent) => { if (!box.current?.contains(ev.target as Node)) close.current(); };
    const key = (ev: KeyboardEvent) => { if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); close.current(); } };
    window.addEventListener("mousedown", out, true);
    window.addEventListener("keydown", key, true);
    return () => { window.removeEventListener("mousedown", out, true); window.removeEventListener("keydown", key, true); };
  }, []);
  const needle = q.trim().toLowerCase();
  const list = needle ? all.filter((d) => d.toLowerCase().includes(needle)) : all;
  const flip = (d: string) => setOn((s) => { const t = new Set(s); if (t.has(d)) t.delete(d); else t.add(d); return t; });
  const save = () => {
    useDB.getState().setShownDbs(conn.id, all.every((d) => on.has(d)) ? undefined : all.filter((d) => on.has(d)));
    onClose();
  };
  return createPortal(
    <div ref={box} className="dbx-dbpick" style={at}>
      <b className="ellipsis">Databases shown under {conn.name}</b>
      {all.length > 8 && <input className="input sm" autoFocus value={q} placeholder="Filter databases…" spellCheck={false} onChange={(x) => setQ(x.target.value)} />}
      <div className="dbx-dbpick-acts">
        <button type="button" className="btn ghost xs" disabled={!list.length} onClick={() => setOn((s) => new Set([...s, ...list]))}>All</button>
        <button type="button" className="btn ghost xs" disabled={!list.length} onClick={() => setOn((s) => new Set([...s].filter((d) => !list.includes(d))))}>None</button>
        <span className="spacer" /><span className="dbx-n">{on.size}/{all.length}</span>
      </div>
      <div className="dbx-dbpick-list">
        {list.map((d) => (
          <label key={d} className="dbx-dbpick-row"><input type="checkbox" checked={on.has(d)} onChange={() => flip(d)} /><span className="ellipsis mono">{d}</span></label>
        ))}
        {!list.length && <div className="dbx-n">No database matches</div>}
      </div>
      <div className="dbx-dbpick-acts">
        <span className="spacer" />
        <button type="button" className="btn ghost sm" onClick={onClose}>Cancel</button>
        <button type="button" className="btn primary sm" disabled={!on.size} title={on.size ? undefined : "Tick at least one database"} onClick={save}>Show</button>
      </div>
    </div>,
    document.body,
  );
}

/** The database trees the sidebar filter is loading (conn|database), so each loads once. */
const filling = new Set<string>();

/** PostgreSQL: the server's databases; each one's schemas load when it's opened — or when the filter has a word, so it searches them all. */
function DatabaseList({ conn, dbs, needle }: { conn: VaultEntry; dbs: string[]; needle: string }) {
  const D = useDB();
  const st = D.conns[conn.id];
  // The filter only sees loaded trees: load the databases not opened yet, quietly (no access: shown empty).
  const missing = needle ? dbs.filter((db) => !D.trees[treeKey(conn.id, db)]) : [];
  const missingKey = missing.join("\u0000");
  useEffect(() => {
    if (!missingKey) return;
    for (const db of missingKey.split("\u0000")) {
      const k = treeKey(conn.id, db);
      if (filling.has(k)) continue;
      filling.add(k);
      void useDB.getState().loadTree(conn.id, db, true).finally(() => filling.delete(k));
    }
  }, [conn.id, missingKey]);
  const cur = st?.status === "open" ? defaultDatabase(dbs, st.info.database) : undefined;
  const tab = D.tabs.find((t) => t.id === D.active);
  const on = tab?.conn === conn.id && !(tab.kind === "overview" && !tab.database) ? tab.database || cur : undefined; // the database the tab on screen works in
  const monitor = granted(useMyGrants(), "monitor", conn.id); // Sessions, Locks, Dashboard answer 403 without it
  /** The schema a database-level action works on: the connection's own, else public, else the first (loads the tree when it isn't). */
  const inSchema = (db: string, f: (schema: string) => void) => async () => {
    const at = () => useDB.getState().trees[treeKey(conn.id, db)];
    if (!at()) await D.loadTree(conn.id, db);
    const tr = at()?.filter((s) => !s.system), name = tr?.find((s) => s.current)?.name ?? tr?.find((s) => s.name === "public")?.name ?? tr?.[0]?.name;
    if (name) f(name); else useApp.getState().fail(new Error(`${db} has no schema to work on`));
  };
  return (
    <>
      {dbs.map((db) => {
        const key = conn.id + "/" + db, tree = D.trees[treeKey(conn.id, db)];
        if (needle && !tree?.some((s) => s.objects.some((o) => o.name.toLowerCase().includes(needle)))) return null;
        const exp = !!needle || !!D.expanded[key];
        const toggle = () => { if (!D.expanded[key] && !tree) void D.loadTree(conn.id, db); D.toggle(key); };
        return (
          <div key={db}>
            <div className={"dbx-node database" + (db === on ? " here" : "")} role="button" tabIndex={0} onClick={() => D.openOverview(conn.id, db)} onKeyDown={keyClick(() => D.openOverview(conn.id, db))} title={db === cur ? "The database the connection opens" : db}
              onContextMenu={(x) => { x.preventDefault(); openMenu(x.clientX, x.clientY, [{ label: "New query here", icon: "code", run: () => D.openQuery(conn.id, "", undefined, db) },
                submenu("Data", [
                ...(conn.readOnly ? [] : [{ label: "Import data…", icon: "upload", title: "CSV, TSV, JSON or Excel into a table of the connection's schema (or public)", run: () => void inSchema(db, (schema) => openImport({ conn, schema, database: db }))() }]),
                { label: "Dump to SQL…", icon: "download", title: "The tables' DDL and rows of the connection's schema (or public) as a .sql file", run: () => void inSchema(db, (schema) => openDump({ conn, schema, database: db }))() },
                ...(conn.readOnly ? [] : [{ label: "Run SQL file…", icon: "upload", title: "Restore a dump, or run any .sql / .sql.gz, on the connection's schema (or public)", run: () => void inSchema(db, (schema) => openScript({ conn, schema, database: db }))() }]),
                { label: "Transfer to…", icon: "route", title: "The connection's schema (or public) into another schema or connection of the same engine", run: () => void inSchema(db, (schema) => openTransfer({ conn, schema, database: db }))() },
                { label: "Compare with…", icon: "columns", title: "The connection's schema (or public) against another schema's", run: () => void inSchema(db, (schema) => openSchemaDiff({ conn, schema, database: db }))() },
                ], "database"),
                { label: "Diagram", icon: "route", run: () => void inSchema(db, (schema) => D.openDiagram(conn.id, schema, db))() },
                "-",
                { label: "Copy name", icon: "copy", run: () => void copyText(db, "the name") },
                ...(conn.readOnly ? [] : [
                  { label: "Rename…", icon: "edit", run: () => D.openQuery(conn.id, `ALTER DATABASE ${quoter(conn.driver)(db)} RENAME TO ${quoter(conn.driver)(db + "_new")};`, "Rename " + db, db === cur ? undefined : db) },
                  { label: "Drop database…", danger: true, run: () => D.openQuery(conn.id, `DROP DATABASE ${quoter(conn.driver)(db)};`, "Drop " + db) }]),
                "-",
                ...(conn.readOnly ? [] : [submenu("Maintenance", [
                  { label: "Analyze", icon: "bolt", title: "Refresh the planner statistics of this database", run: () => D.openQuery(conn.id, "ANALYZE;", "Analyze " + db, db) },
                  { label: "Vacuum", icon: "bolt", title: "Reclaim dead rows and refresh statistics of this database", run: () => D.openQuery(conn.id, "VACUUM (VERBOSE, ANALYZE);", "Vacuum " + db, db) }], "bolt")]),
                submenu("Catalog", [
                { label: "Extensions", icon: "bolt", title: "The extensions installed in this database", run: () => D.openQuery(conn.id, "SELECT e.extname AS name, e.extversion AS version, n.nspname AS schema, c.description FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace LEFT JOIN pg_description c ON c.objoid = e.oid AND c.classoid = 'pg_extension'::regclass ORDER BY 1;", "Extensions of " + db, db) },
                { label: "Roles", icon: "shield", title: "The server's roles and what they may do", run: () => D.openQuery(conn.id, "SELECT rolname AS role, rolsuper AS superuser, rolcreatedb AS createdb, rolcreaterole AS createrole, rolcanlogin AS login, rolreplication AS replication, rolconnlimit AS conn_limit, rolvaliduntil AS valid_until FROM pg_roles ORDER BY rolname;", "Roles", db) },
                { label: "Event triggers", icon: "bolt", title: "The event triggers of this database", run: () => D.openQuery(conn.id, "SELECT evtname AS name, evtevent AS event, evtenabled AS enabled, evtfoid::regproc AS function, pg_get_userbyid(evtowner) AS owner, evttags AS tags FROM pg_event_trigger ORDER BY 1;", "Event triggers of " + db, db) },
                { label: "Storage", icon: "database", title: "The tablespaces, their owner, location and size", run: () => D.openQuery(conn.id, "SELECT spcname AS tablespace, pg_get_userbyid(spcowner) AS owner, pg_tablespace_location(oid) AS location, pg_size_pretty(pg_tablespace_size(oid)) AS size FROM pg_tablespace ORDER BY 1;", "Storage", db) },
                ], "database"),
                "-",
                ...(monitor ? [submenu("Monitor", [
                { label: "Sessions", icon: "rows", title: "Who is connected and what each session is doing — refreshes itself; cancel a query or end a session", run: () => D.openMonitor(conn.id, "sessions", db) },
                { label: "Locks", icon: "shield", title: "The locks held and waited on, and who blocks whom — refreshes itself", run: () => D.openMonitor(conn.id, "locks", db) },
                { label: "Dashboard", icon: "columns", title: "Size, connections, transactions, cache hit and the biggest tables, drawn over time", run: () => D.openMonitor(conn.id, "dashboard", db) },
                ], "rows"), "-" as const] : []),
                { label: "Refresh", icon: "refresh", run: () => void D.loadTree(conn.id, db) }]); }}>
              <Twist open={exp} onClick={toggle} /><Icon name="database" size={12} />
              <span className={"grow ellipsis" + (db === cur ? " dbx-cur" : "")}>{db}</span>
              {exp && !tree && <span className="spinner" />}
            </div>
            {exp && tree && <SchemaList conn={conn} tree={tree} needle={needle} database={db} />}
          </div>
        );
      })}
      {missing.length > 0 && <div className="dbx-node empty in-db"><span className="spinner" />Searching {missing.length} database{missing.length === 1 ? "" : "s"}…</div>}
    </>
  );
}

/** A tree object's icon: ClickHouse's materialized views, dictionaries and distributed tables show what they are. */
const objIcon = (o: { kind: string; engine?: string }) =>
  o.engine === "MaterializedView" ? "bolt" : o.engine === "Dictionary" ? "book" : o.engine === "Distributed" ? "server" : o.kind === "view" ? "eye" : "rows";

function SchemaList({ conn, tree, needle, database }: { conn: VaultEntry; tree: DBSchema[]; needle: string; /** PostgreSQL: the database they're in */ database?: string }) {
  const D = useDB();
  const cur = D.tabs.find((t) => t.id === D.active);
  const flat = tree.length === 1 && conn.driver === "sqlite";
  const mongo = conn.driver === "mongodb"; // its schemas are databases: a click lists their collections on the right
  const inDb = database ? " in-db" : "";
  const monitor = granted(useMyGrants(), "monitor", conn.id);
  const foldered = FOLDERS.some((f) => f.on.includes(driverOf(conn.driver).v));
  /** A table or view, or a partition; the arrow of a partitioned one opens its partitions under it. */
  const row = (schema: string, o: DBObject | DBPartition, cls: string): React.ReactNode => {
    const part = o.kind === "partition" ? o : undefined, parted = o.type === "partitioned";
    const key = `${conn.id}/${database ?? ""}/${schema}\u0000partitions\u0000${o.name}`, exp = parted && !!D.expanded[key];
    return (
      <Fragment key={schema + "." + o.name}>
        <div className={"dbx-node obj" + cls + inDb + (flat ? " flat" : "") + (cur?.kind === "table" && cur.conn === conn.id && (cur.database ?? "") === (database ?? "") && cur.schema === schema && cur.table === o.name ? " sel" : "")}
          title={`${database ? database + "." : ""}${schema}.${o.name}${part ? ` (partition ${part.bound})` : o.engine ? ` (${o.engine})` : o.kind === "view" ? " (view)" : ""}`} role="button" tabIndex={0} onClick={() => D.openTable(conn.id, schema, o.name, "data", database)} onKeyDown={keyClick(() => D.openTable(conn.id, schema, o.name, "data", database))}
          onContextMenu={(x) => { x.preventDefault(); objMenu(conn, schema, o.name, part ? "table" : o.kind, x.clientX, x.clientY, database, !!part, o.type); }}>
          {parted && <Twist open={exp} onClick={() => D.toggle(key)} />}<Icon name={objIcon(o)} size={12} /><span className="grow ellipsis">{o.name}</span>
          {part && <span className="dbx-n dbx-bound ellipsis">{part.bound.replace(/^FOR VALUES /, "")}</span>}
        </div>
        {exp && <Partitions conn={conn} schema={schema} of={o} database={database} cls={inDb} row={(p) => row(p.schema, p, cls)} />}
      </Fragment>
    );
  };
  return (
    <>
      {tree.map((s) => {
        const objs = needle ? s.objects.filter((o) => o.name.toLowerCase().includes(needle)) : s.objects;
        if (needle && !objs.length) return null;
        const key = conn.id + "/" + (database ? database + "/" : "") + s.name;
        const exp = flat || !!needle || !!D.expanded[key];
        return (
          <div key={s.name} className={s.system ? "dbx-system" : undefined}>
            {!flat && (
              <div className={"dbx-node schema" + inDb + (cur && cur.kind !== "query" && cur.conn === conn.id && (cur.database ?? "") === (database ?? "") && cur.schema === s.name ? " here" : "")} role="button" tabIndex={0} onClick={() => (mongo ? D.openOverview(conn.id, undefined, s.name) : D.toggle(key))} onKeyDown={keyClick(() => (mongo ? D.openOverview(conn.id, undefined, s.name) : D.toggle(key)))} title={s.system ? "The server's own, read only here" : s.current ? (mongo ? "The database the connection opens" : "The schema the connection is in") : undefined}
                onContextMenu={(x) => { x.preventDefault(); openMenu(x.clientX, x.clientY, [{ label: "New query here", icon: "code", run: () => D.openQuery(conn.id, conn.driver === "mysql" ? `USE ${quoter(conn.driver)(s.name)};\n` : conn.driver === "mongodb" ? `use ${s.name}\n` : "", undefined, database) },
                  ...(mongo || conn.readOnly || s.system ? [] : [{ label: "New table…", icon: "plus", run: () => openNewTable({ conn, schema: s.name, database }) }]),
                  ...(mongo || s.system ? [] : [submenu("Data", [
                  ...(conn.readOnly || conn.driver === "clickhouse" ? [] : [{ label: "Import data…", icon: "upload", title: "CSV, TSV, JSON or Excel into a new table or one there", run: () => openImport({ conn, schema: s.name, database }) }]),
                  ...(mongo ? [] : [{ label: "Dump to SQL…", icon: "download", title: "Its tables' DDL and rows as a .sql file", run: () => openDump({ conn, schema: s.name, database }) }]),
                  ...(mongo || conn.readOnly ? [] : [{ label: "Run SQL file…", icon: "upload", title: "Restore a dump, or run any .sql / .sql.gz, in this schema", run: () => openScript({ conn, schema: s.name, database }) }]),
                  ...(mongo || conn.driver === "clickhouse" ? [] : [{ label: "Transfer to…", icon: "route", title: "Its tables (structure, rows or both) into another schema or connection of the same engine", run: () => openTransfer({ conn, schema: s.name, database }) }]),
                  ...(mongo ? [] : [{ label: "Compare with…", icon: "columns", title: "Its tables against another schema's — and deploy the differences", run: () => openSchemaDiff({ conn, schema: s.name, database }) },
                    { label: "Search data…", icon: "search", title: "A word in every table's text columns", run: () => openDataSearch({ conn, schema: s.name, database }) }]),
                  ], "database")]),
                  ...(conn.driver === "clickhouse" && monitor ? [submenu("Monitor", [
                    { label: "Queries", icon: "rows", title: "The queries running in this database — refreshes itself; kill one", run: () => D.openMonitor(conn.id, "queries", undefined, s.name) },
                    { label: "Mutations", icon: "edit", title: "ALTER … UPDATE / DELETE still rewriting parts (the grid's edits too) and why one fails — kill one", run: () => D.openMonitor(conn.id, "mutations", undefined, s.name) },
                    { label: "Merges", icon: "route", title: "The background merges of its tables' parts", run: () => D.openMonitor(conn.id, "merges", undefined, s.name) },
                    { label: "Storage", icon: "database", title: "Rows, size on disk, compression and parts of each table", run: () => D.openMonitor(conn.id, "storage", undefined, s.name) },
                  ], "rows")] : []),
                  { label: "Diagram", icon: "route", run: () => D.openDiagram(conn.id, s.name, database) }, { label: "Refresh", icon: "refresh", run: () => void (database ? D.loadTree(conn.id, database) : D.refresh(conn.id)) }]); }}>
                {mongo ? <Twist open={exp} onClick={() => D.toggle(key)} /> : <Icon name={exp ? "chevD" : "chevR"} size={10} />}<Icon name={mongo ? "database" : "folder"} size={12} />
                <span className="grow ellipsis">{s.name}</span>{s.system && <span className="chip sm">system</span>}<span className="dbx-n">{s.objects.length}</span>
              </div>
            )}
            {exp && (foldered ? <SchemaFolders conn={conn} schema={s} objs={objs} at={key} needle={needle} database={database} cls={inDb + (flat ? " flat" : "")} row={(o) => row(s.name, o, " sub")} />
              : objs.length ? objs.map((o) => row(s.name, o, "")) : <div className={"dbx-node empty" + inDb}>No tables</div>)}
          </div>
        );
      })}
    </>
  );
}

const OBJ_ICON: Record<DBSchemaObject["kind"], string> = { function: "code", procedure: "code", trigger: "bolt", sequence: "rows", index: "bolt" };

/** A schema's folders in the tree, in order, and the engines that have each (the other engines keep a flat list).
 *  of: what a folder takes of the tree's own objects; kind: what it takes of API-DB-OBJECTS, read when it opens. */
const FOLDERS: ({ label: string; on: DBDriver[] } & ({ of(o: DBObject): boolean; kind?: undefined } | { kind: DBSchemaObject["kind"]; of?: undefined }))[] = [
  { label: "Tables", on: ["postgres", "mysql", "sqlite"], of: (o) => o.kind === "table" && o.type !== "foreign" },
  { label: "Views", on: ["postgres", "mysql", "sqlite"], of: (o) => o.kind === "view" && o.type !== "matview" },
  { label: "Materialized Views", on: ["postgres"], of: (o) => o.type === "matview" },
  { label: "Foreign Tables", on: ["postgres"], of: (o) => o.type === "foreign" },
  { label: "Indexes", on: ["postgres", "mysql", "sqlite"], kind: "index" },
  { label: "Triggers", on: ["postgres", "mysql", "sqlite"], kind: "trigger" },
  { label: "Functions", on: ["postgres", "mysql"], kind: "function" },
  { label: "Procedures", on: ["postgres", "mysql"], kind: "procedure" },
  { label: "Sequences", on: ["postgres"], kind: "sequence" },
];

interface ObjectsRead<T> { list?: T[]; err?: string; done: Promise<void> }
/** What API-DB-OBJECTS gave for a schema of a tree, and for a partitioned table in one. A refresh reads a new tree, with new schemas and tables: theirs are read again. */
const schemaObjects = new WeakMap<object, ObjectsRead<DBSchemaObject>>();
const tablePartitions = new WeakMap<object, ObjectsRead<DBPartition>>();
/** What cache has for of, read once when open isn't empty or false; after a failure, again when open changes or of is drawn again. */
function useObjects<T>(cache: WeakMap<object, ObjectsRead<T>>, of: object, open: string | boolean, read: () => Promise<T[]>): ObjectsRead<T> | undefined {
  const [, settled] = useState(0); // draws again once they are read
  useEffect(() => {
    if (!open) return;
    let gone = false, got = cache.get(of);
    if (!got || got.err) {
      const now: ObjectsRead<T> = { done: read().then((l) => { now.list = l; }, (e) => { now.err = errMsg(e); }) };
      cache.set(of, got = now);
    }
    void got.done.then(() => { if (!gone) settled((n) => n + 1); });
    return () => { gone = true; };
  }, [cache, of, open]);
  return cache.get(of);
}

/** A partitioned table's direct partitions, under its row; each is a row like a table's. */
function Partitions({ conn, schema, of, database, cls, row }: { conn: VaultEntry; schema: string; of: DBObject | DBPartition; database?: string; cls: string; row(p: DBPartition): React.ReactNode }) {
  const got = useObjects(tablePartitions, of, true, () => api.dbPartitions(conn.id, database ?? "", schema, of.name));
  return (
    <div className="dbx-parts">
      {got?.list ? (got.list.length ? got.list.map(row) : <div className={"dbx-node empty sub" + cls}>No partitions</div>)
        : got?.err ? <div className={"dbx-node empty sub" + cls} title={got.err}>Couldn't read them</div>
        : <div className={"dbx-node empty sub" + cls}>Reading…</div>}
    </div>
  );
}

/** A schema's objects by type: tables and views from the tree; indexes, triggers, functions, procedures and sequences
 *  read when the first of their folders opens — a click on one opens its DDL in a query tab (nothing runs). */
function SchemaFolders({ conn, schema, objs, at, needle, database, cls, row }: { conn: VaultEntry; schema: DBSchema; /** its tables and views, filtered */ objs: DBObject[]; /** the schema's key in expanded */ at: string; needle: string; database?: string; cls: string; row(o: DBObject): React.ReactNode }) {
  const expanded = useDB((d) => d.expanded);
  // The filter looks in the tree's tables and views only.
  const folders = FOLDERS.filter((f) => f.on.includes(driverOf(conn.driver).v) && !(needle && f.kind));
  const keyOf = (label: string) => at + "\u0000" + label;
  const reading = folders.filter((f) => f.kind && expanded[keyOf(f.label)]).map((f) => f.label).join();
  const got = useObjects(schemaObjects, schema, reading, () => api.dbObjects(conn.id, database ?? "", schema.name));
  const ddl = (o: DBSchemaObject) => api.dbObjectDDL(conn.id, database ?? "", schema.name, o);
  const show = (o: DBSchemaObject) => void ddl(o).then((d) => useDB.getState().openQuery(conn.id, d, `${o.name} (${o.kind})`, database), (e) => useApp.getState().fail(e));
  const other = (o: DBSchemaObject) => (
    <div key={(o.key || o.name) + "/" + (o.of ?? "")} className={"dbx-node obj sub" + cls} title={`${o.name} — ${o.kind}${o.of ? " on " + o.of : ""} · click: its DDL in a query tab`} role="button" tabIndex={0} onClick={() => show(o)} onKeyDown={keyClick(() => show(o))}
      onContextMenu={(x) => { x.preventDefault(); openMenu(x.clientX, x.clientY, [{ label: "Open its DDL", icon: "code", run: () => show(o) }, { label: "Copy DDL", icon: "copy", run: () => void ddl(o).then((d) => copyText(d, "the DDL"), (e) => useApp.getState().fail(e)) }]); }}>
      <Icon name={OBJ_ICON[o.kind] ?? "code"} size={12} /><span className="grow ellipsis">{o.name}</span>{o.of && <span className="dbx-n">{o.of}</span>}
    </div>
  );
  return (
    <>
      {folders.map((f) => {
        const mine = f.of && objs.filter(f.of), others = f.kind && got?.list?.filter((o) => o.kind === f.kind);
        if (mine && !mine.length) return null;
        const n = (mine ?? others)?.length, key = keyOf(f.label), open = !!needle || !!expanded[key];
        const toggle = () => useDB.getState().toggle(key);
        return (
          <Fragment key={f.label}>
            <div className={"dbx-node obj" + cls} role="button" tabIndex={0} aria-expanded={open} onClick={toggle} onKeyDown={keyClick(toggle)}>
              <Icon name={open ? "chevD" : "chevR"} size={10} /><Icon name={open ? "folderOpen" : "folder"} size={12} /><span className="grow ellipsis">{f.label}</span>{n !== undefined && <span className="dbx-n">{n}</span>}
            </div>
            {open && (mine ? mine.map(row)
              : others ? (others.length ? others.map(other) : <div className={"dbx-node empty sub" + cls}>None</div>)
              : got?.err ? <div className={"dbx-node empty sub" + cls} title={got.err}>Couldn't read them</div>
              : <div className={"dbx-node empty sub" + cls}>Reading…</div>)}
          </Fragment>
        );
      })}
    </>
  );
}

/** "Generate SQL" on a table: a second menu of statements written from its columns — each opens a query tab, nothing runs. */
async function genSql(conn: VaultEntry, schema: string, name: string, editable: boolean, x: number, y: number, database?: string) {
  const t = await api.dbTable(conn.id, database ?? "", schema, name).catch((e) => { useApp.getState().fail(e); return undefined; });
  if (!t) return;
  const q = quoter(conn.driver), full = qualified(conn.driver, schema, name);
  const ph = (c: { name: string }) => ":" + c.name;
  const keys = t.columns.filter((c) => c.key), by = (keys.length ? keys : t.columns.slice(0, 1)).map((c) => `${q(c.name)} = ${ph(c)}`).join("\n  AND ");
  const open = (sql: string, what: string) => useDB.getState().openQuery(conn.id, sql, `${what} ${name}`, database);
  const writes = editable && !conn.readOnly && conn.driver !== "clickhouse";
  openMenu(x, y, [
    { label: "SELECT", icon: "code", run: () => open(`SELECT ${t.columns.map((c) => q(c.name)).join(", ")}\nFROM ${full}\nWHERE ${by};`, "SELECT") },
    ...(writes ? [
      { label: "INSERT", icon: "plus", run: () => open(`INSERT INTO ${full} (${t.columns.map((c) => q(c.name)).join(", ")})\nVALUES (${t.columns.map(ph).join(", ")});`, "INSERT") },
      { label: "UPDATE", icon: "edit", run: () => open(`UPDATE ${full}\nSET ${t.columns.filter((c) => !c.key).map((c) => `${q(c.name)} = ${ph(c)}`).join(",\n    ") || `${q(t.columns[0]?.name ?? "")} = ${t.columns[0] ? ph(t.columns[0]) : ""}`}\nWHERE ${by};`, "UPDATE") },
      { label: "DELETE", icon: "trash", danger: true, run: () => open(`DELETE FROM ${full}\nWHERE ${by};`, "DELETE") },
    ] : []),
  ]);
}

/** Runs REFRESH MATERIALIZED VIEW (API-DB-EXEC) once confirmed, on a session of its own. */
async function refreshMatview(conn: VaultEntry, schema: string, name: string, database?: string) {
  const app = useApp.getState(), sql = `REFRESH MATERIALIZED VIEW ${qualified(conn.driver, schema, name)};`;
  if (!(await app.confirm({ title: `Refresh ${name}?`, body: "Its query runs again and replaces its rows. Nobody can read it until that ends.", code: [sql], ok: "Refresh" }))) return;
  app.notify(`Refreshing ${name}…`);
  const session = `mv-${Date.now().toString(36)}-${++ovSeq}`;
  try {
    const failed = (await api.dbExec(conn.id, session, database ?? "", sql, 1)).find((r) => r.error);
    if (failed) throw new Error(failed.error);
    app.notify(`Refreshed ${name}`);
  } catch (e) {
    app.fail(`Couldn't refresh ${name}: ${errRaw(e)}${(e as { status?: number }).status === 403 ? " — it needs the write permission, on a profile that isn't read only" : ""}`);
  } finally { void api.dbEndSession(conn.id, session).catch(() => undefined); }
}

function objMenu(conn: VaultEntry, schema: string, name: string, kind: string, x: number, y: number, database?: string, /** the diagram draws the tree's tables: it has none of these */ partition = false, type?: DBObject["type"]) {
  const D = useDB.getState();
  const full = qualified(conn.driver, schema, name);
  const mongo = conn.driver === "mongodb";
  const use = mongo ? `use ${schema}\n` : "";
  const runs = "Opens a query tab with the statement — nothing runs until you run it";
  const system = isSystem(conn.driver, schema);
  const editable = kind === "table" && type !== "foreign" && !system; // a foreign table's server may refuse writes
  const what = type === "matview" ? "materialized view" : type === "foreign" ? "foreign table" : kind === "view" ? "view" : "table";
  openMenu(x, y, [
    { label: "Open", icon: "rows", run: () => D.openTable(conn.id, schema, name, "data", database) },
    ...(mongo ? [
      { label: "Aggregations", icon: "route", run: () => D.openTable(conn.id, schema, name, "aggregations", database) },
      { label: "Schema", icon: "columns", run: () => D.openTable(conn.id, schema, name, "schema", database) },
      { label: "Indexes", icon: "bolt", run: () => D.openTable(conn.id, schema, name, "indexes", database) },
    ] : [{ label: "Structure", icon: "columns", run: () => D.openTable(conn.id, schema, name, "structure", database) }]),
    { label: "DDL", icon: "code", run: () => D.openTable(conn.id, schema, name, "ddl", database) },
    ...(mongo ? [] : [{ label: "Generate SQL", icon: "code", title: `${type === "foreign" || system ? "SELECT" : "SELECT, INSERT, UPDATE or DELETE"} written from its columns — ${runs}`, run: () => void genSql(conn, schema, name, editable, x, y, database) }]),
    { label: `Diagram of ${schema}`, icon: "route", run: () => D.openDiagram(conn.id, schema, database) },
    ...(partition ? [] : [{ label: "Diagram of this table", icon: "route", title: "Add the tables it points at with + Referenced in Tables", run: () => D.openDiagram(conn.id, schema, database, [name]) }]),
    { label: mongo ? "New query (find)" : "New query (SELECT …)", icon: "code", run: () => D.openQuery(conn.id, mongo ? `${use}${full}.find({}).limit(100)` : `SELECT * FROM ${full} LIMIT 100;`, name, database) },
    ...(type === "matview" ? [{ label: "Refresh materialized view", icon: "refresh", title: "Run its query again and replace its rows — asks first", run: () => void refreshMatview(conn, schema, name, database) }] : []),
    ...(mongo || conn.readOnly || system ? [] : [{ label: "New table…", icon: "plus", title: `A new table in ${schema}`, run: () => openNewTable({ conn, schema, database }) }]),
    ...(mongo || kind !== "table" || system ? [] : [submenu("Data", [
    ...(!editable || conn.readOnly || conn.driver === "clickhouse" ? [] : [{ label: `Import into ${name}…`, icon: "upload", title: "CSV, TSV, JSON or Excel rows into this table (or a new one)", run: () => openImport({ conn, schema, database, table: name }) }]),
    ...(mongo || conn.readOnly || conn.driver === "clickhouse" || !editable ? [] : [{ label: `Generate data in ${name}…`, icon: "sparkle", title: "A seed recipe: rows and a generator per column, analyzed and previewed — nothing is written", run: () => openSeed({ conn, schema, database, table: name }) }]),
    ...(mongo || conn.driver === "clickhouse" || kind !== "table" ? [] : [{ label: `Subset of ${name}…`, icon: "route", title: "The rows this table needs and the parents their keys point at — analyzed and previewed, nothing is written", run: () => openSubset({ conn, schema, database, table: name }) }]),
    ...(mongo || conn.driver === "clickhouse" || kind !== "table" ? [] : [{ label: `Mask columns of ${name}…`, icon: "shield", title: "A rule per column, analyzed against the catalog and previewed with a key from Vault/Keychain — nothing is written", run: () => openMask({ conn, schema, database, table: name }) }]),
    ], "database")]),
    ...(mongo || system ? [] : [submenu("Schema", [
    ...[{ label: `Dump ${schema} to SQL…`, icon: "download", title: "Its tables' DDL and rows as a .sql file", run: () => openDump({ conn, schema, database, table: name }) }],
    ...(mongo || conn.driver === "clickhouse" ? [] : [{ label: `Transfer ${schema} to…`, icon: "route", title: "Its tables (structure, rows or both) into another schema or connection of the same engine", run: () => openTransfer({ conn, schema, database }) }]),
    ...(mongo || conn.driver === "clickhouse" || kind !== "table" ? [] : [{ label: "Compare data with…", icon: "columns", title: "Its rows against a table of another schema or connection, by key", run: () => openCompare({ conn, schema, database, table: name }) }]),
    ...(mongo ? [] : [{ label: `Compare ${schema} with…`, icon: "columns", title: "Its tables against another schema's — and deploy the differences", run: () => openSchemaDiff({ conn, schema, database }) },
      { label: `Search data in ${schema}…`, icon: "search", title: "A word in every table's text columns", run: () => openDataSearch({ conn, schema, database }) }]),
    ], "columns")]),
    "-",
    { label: "Export…", icon: "download", title: "Every row, streamed into a file — no row limit", run: () => window.setTimeout(() => openMenu(x, y, exportItems((f) => `As ${f}…`, (fmt) => void exportRows(conn.id, name, fmt, { database, schema, table: name }), mongo)), 0) },
    { label: "Copy name", icon: "copy", run: () => void copyText(mongo ? name : full, "the name") },
    ...(system ? [] : ["-" as const]),
    ...(editable ? [{ label: mongo ? "Empty the collection…" : "Empty the table…", danger: true, title: runs, run: () => D.openQuery(conn.id, mongo ? `${use}${full}.deleteMany({})` : conn.driver === "sqlite" ? `DELETE FROM ${full};` : `TRUNCATE TABLE ${full};`, "Empty " + name, database) }] : []),
    ...(system ? [] : [{ label: mongo && kind !== "view" ? "Drop collection…" : `Drop ${what}…`, danger: true, title: runs, run: () => D.openQuery(conn.id, mongo ? `${use}${full}.drop()` : `DROP ${what.toUpperCase()} ${full};`, "Drop " + name, database) }]),
  ]);
}

// ---------------------------------------------------------------- overview (PostgreSQL, MongoDB)

/** The tree's arrow on a row whose click opens a list on the right: the arrow opens the tree. */
function Twist({ open, onClick }: { open: boolean; onClick(): void }) {
  return <span className="dbx-twist" title={open ? "Collapse" : "Expand"} role="button" tabIndex={0} onClick={(e) => { e.stopPropagation(); onClick(); }} onKeyDown={keyClick(() => onClick())}><Icon name={open ? "chevD" : "chevR"} size={10} /></span>;
}

/** MongoDB's shell: a query tab on the connection (mongosh commands, on the tab's own session), in db when given. */
function openShell(conn: string, db?: string) {
  useDB.getState().openQuery(conn, db ? `use ${db}\n` : "", db ? `${db} · shell` : "MongoDB shell", db);
}

function ShellButton({ conn, db }: { conn: string; db?: string }) {
  return <button className="btn sm" title="A query tab that runs mongosh commands on this connection" onClick={() => openShell(conn, db)}><Icon name="terminal" size={12} />Open MongoDB shell</button>;
}

/** Sizes as Compass writes them: 1000-based, two decimals (4.10 kB). */
function fmtBytes(n: number | null) {
  if (n === null || n < 0) return "—";
  if (n < 1000) return `${Math.round(n)} B`;
  const units = ["kB", "MB", "GB", "TB", "PB"];
  let i = 0;
  for (n /= 1000; n >= 1000 && i < units.length - 1; i++) n /= 1000;
  return `${n.toFixed(2)} ${units[i]}`;
}

/** Counts kept short: 379, 2.4K, 7.6M. */
function fmtCount(n: number | null) {
  if (n === null || n < 0) return "—";
  if (n < 1000) return String(Math.round(n));
  const units = ["K", "M", "B", "T"];
  let i = 0;
  for (n /= 1000; n >= 1000 && i < units.length - 1; i++) n /= 1000;
  return (n < 10 ? n.toFixed(1).replace(/\.0$/, "") : String(Math.round(n))) + units[i];
}

/** A number from a result cell: plain, as text, or NumberLong("…"). */
function numOf(v: DBValue | undefined): number | null {
  if (typeof v === "number") return v;
  if (typeof v !== "string" || !v.trim()) return null;
  const m = /^(?:NumberLong|NumberInt|NumberDecimal)\("?(-?[\d.]+)"?\)$/.exec(v);
  const n = Number(m ? m[1] : v);
  return Number.isFinite(n) ? n : null;
}

let ovSeq = 0;
/** Statements on a session of their own, closed after: the overview's numbers. The last result; undefined when it failed. */
async function statsOf(conn: string, database: string, text: string, signal?: AbortSignal): Promise<DBResult | undefined> {
  const session = `ov-${Date.now().toString(36)}-${++ovSeq}`;
  try {
    const rs = await api.dbExec(conn, session, database, text, 10000, signal);
    const r = rs[rs.length - 1];
    return r && !r.error ? r : undefined;
  } catch { return undefined; } finally { void api.dbEndSession(conn, session).catch(() => undefined); }
}
const rowsOf = (r: DBResult) => r.rows.map((row) => Object.fromEntries(r.columns.map((c, i) => [c.name, row[i]])) as Record<string, DBValue>);

type OvCol = { k: string; label: string; kind: "bytes" | "count" | "text"; tip?: string };
/** A row of an overview; a cell undefined: not read yet (or not there), null: nothing to show. */
interface OvRow { key: string; name: string; icon: string; badge?: string; cells: Record<string, DBValue | undefined>; open(): void; menu(x: number, y: number): void }

const MG_DB_COLS: OvCol[] = [{ k: "storage", label: "Storage size", kind: "bytes" }, { k: "colls", label: "Collections", kind: "count" }];
const MG_COLL_COLS: OvCol[] = [
  { k: "props", label: "Properties", kind: "text" },
  { k: "storage", label: "Storage size", kind: "bytes", tip: "On disk, compressed" },
  { k: "size", label: "Data size", kind: "bytes", tip: "The documents, uncompressed" },
  { k: "count", label: "Documents", kind: "count" },
  { k: "avg", label: "Avg. document size", kind: "bytes" },
  { k: "indexes", label: "Indexes", kind: "count" },
  { k: "indexSize", label: "Total index size", kind: "bytes" },
];
const PG_DB_COLS: OvCol[] = [{ k: "size", label: "Size", kind: "bytes" }, { k: "owner", label: "Owner", kind: "text" }, { k: "encoding", label: "Encoding", kind: "text" }];
const PG_TABLE_COLS: OvCol[] = [
  { k: "schema", label: "Schema", kind: "text" },
  { k: "rows", label: "Rows", kind: "count", tip: "An estimate from the planner's statistics (exact after ANALYZE)" },
  { k: "data", label: "Data size", kind: "bytes" },
  { k: "indexes", label: "Index size", kind: "bytes" },
  { k: "total", label: "Total size", kind: "bytes", tip: "Data, indexes and TOAST" },
];
const MG_STATS = `{ "$project": { "_id": 0, "storage": "$storageStats.storageSize", "size": "$storageStats.size", "count": "$storageStats.count", "avg": "$storageStats.avgObjSize", "indexes": "$storageStats.nindexes", "indexSize": "$storageStats.totalIndexSize", "capped": "$storageStats.capped" } }`;
const PG_DBS = `SELECT d.datname AS name, pg_get_userbyid(d.datdba) AS owner, pg_encoding_to_char(d.encoding) AS encoding,
  CASE WHEN has_database_privilege(d.datname, 'CONNECT') THEN pg_database_size(d.datname) END AS size
FROM pg_database d WHERE NOT d.datistemplate`;
const PG_TABLES = `SELECT n.nspname AS schema, c.relname AS name, c.reltuples::bigint AS rows,
  pg_table_size(c.oid) AS data, pg_indexes_size(c.oid) AS indexes, pg_total_relation_size(c.oid) AS total
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p', 'm') AND n.nspname <> 'information_schema' AND n.nspname !~ '^pg_'`;

/** The Overview tab: a connection's databases, or one database's tables (PostgreSQL) or collections (MongoDB), with their sizes. */
function OverviewPage({ tab }: { tab: DBTab }) {
  const st = useConnected(tab.conn);
  const conn = useVault((v) => v.list.find((e) => e.id === tab.conn));
  const dbs = useDB((d) => d.dbs[tab.conn]);
  if (!conn) return <Gone />;
  if (st?.status !== "open") return <Waiting st={st} conn={conn} />;
  if (conn.driver === "mongodb") return tab.schema ? <MongoCollections key={tab.schema} conn={conn} db={tab.schema} /> : <MongoDatabases conn={conn} />;
  // A server that doesn't list its databases: straight to the connection's own.
  const db = tab.database ?? (dbs ? undefined : st.info.database ?? "");
  return db === undefined ? <PgDatabases conn={conn} dbs={dbs ?? []} cur={st.info.database} /> : <PgTables key={db} conn={conn} database={db} listed={!!dbs} />;
}

/** A list of databases, tables or collections with their numbers, as Compass shows them: click a row to open it, a header to sort. */
function Overview({ crumbs, noun, cols, rows, busy, actions, onRefresh }: {
  crumbs: { label: string; go?(): void }[]; noun: string; cols: OvCol[]; rows?: OvRow[]; busy: boolean; actions?: React.ReactNode; onRefresh(): void;
}) {
  const [q, setQ] = useState("");
  const [sort, setSort] = useState<{ k: string; desc: boolean }>({ k: "name", desc: false });
  const needle = q.trim().toLowerCase();
  const summary = useMemo(() => {
    if (!rows) return [];
    const cards: { key: string; icon: string; label: string; value: string }[] = [
      { key: "items", icon: noun === "database" ? "database" : "rows", label: `${noun[0].toUpperCase()}${noun.slice(1)}s`, value: fmtCount(rows.length) },
    ];
    const bytes = cols.find((c) => c.kind === "bytes" && ["total", "storage", "size", "data"].includes(c.k)) ?? cols.find((c) => c.kind === "bytes");
    if (bytes) {
      let total = 0, n = 0;
      for (const r of rows) { const x = numOf(r.cells[bytes.k]); if (x !== null) { total += x; n++; } }
      cards.push({ key: bytes.k, icon: "database", label: bytes.label, value: n ? fmtBytes(total) : busy ? "…" : "—" });
    }
    const count = cols.find((c) => c.kind === "count");
    if (count) {
      let total = 0, n = 0;
      for (const r of rows) { const x = numOf(r.cells[count.k]); if (x !== null) { total += x; n++; } }
      cards.push({ key: count.k, icon: "chart", label: count.label, value: n ? fmtCount(total) : busy ? "…" : "—" });
    }
    return cards.slice(0, 3);
  }, [rows, cols, noun, busy]);
  const list = useMemo(() => {
    const col = cols.find((c) => c.k === sort.k);
    const out = (rows ?? []).filter((r) => !needle || r.name.toLowerCase().includes(needle));
    return out.sort((a, b) => {
      const d = !col ? a.name.localeCompare(b.name, undefined, { numeric: true })
        : col.kind === "text" ? String(a.cells[col.k] ?? "").localeCompare(String(b.cells[col.k] ?? ""), undefined, { numeric: true })
        : (numOf(a.cells[col.k]) ?? -1) - (numOf(b.cells[col.k]) ?? -1);
      return (sort.desc ? -d : d) || a.name.localeCompare(b.name);
    });
  }, [rows, cols, sort, needle]);
  // Numbers sort biggest first on the first click.
  const sortBy = (k: string) => setSort((s) => (s.k === k ? { k, desc: !s.desc } : { k, desc: cols.some((c) => c.k === k && c.kind !== "text") }));
  const arrow = (k: string) => (sort.k === k ? <Icon name={sort.desc ? "chevD" : "chevU"} size={10} /> : null);
  const show = (c: OvCol, v: DBValue | undefined) => (v === undefined ? <span className="faint">{busy ? "…" : "—"}</span>
    : v === null ? <span className="faint">—</span> : c.kind === "bytes" ? fmtBytes(numOf(v)) : c.kind === "count" ? fmtCount(numOf(v)) : String(v));
  return (
    <div className="dbx-page">
      <div className="dbx-bar">
        <span className="dbx-crumbs">
          {crumbs.map((c, i) => (
            <Fragment key={i}>
              {i > 0 && <Icon name="chevR" size={10} />}
              {c.go ? <button className="dbx-crumb" onClick={c.go}>{c.label}</button> : <span className="dbx-crumb on">{c.label}</span>}
            </Fragment>
          ))}
        </span>
        <span className="spacer" />
        {(rows?.length ?? 0) > 8 && <input className="input dbx-ov-q" value={q} onChange={(e) => setQ(e.target.value)} placeholder={`Filter ${noun}s…`} />}
        {actions}
        <button className="btn ghost sm" title="Read the list and the sizes again" onClick={onRefresh}><Icon name="refresh" size={12} />Refresh</button>
      </div>
      {summary.length > 0 && (
        <div className="dbx-ov-cards">
          {summary.map((s) => (
            <div key={s.key} className="dbx-ov-card">
              <Icon name={s.icon} size={14} />
              <span>{s.label}</span>
              <b>{s.value}</b>
            </div>
          ))}
        </div>
      )}
      {!rows ? <Loading text={`Listing the ${noun}s…`} /> : !rows.length ? <div className="dbx-empty">No {noun}s here.</div> : (
        <div className="dbx-ov-wrap">
          <table className="dbx-ov">
            <thead><tr>
              <th onClick={() => sortBy("name")}><span className="dbx-ov-th">{noun[0].toUpperCase() + noun.slice(1)} name{arrow("name")}</span></th>
              {cols.map((c) => <th key={c.k} title={c.tip} onClick={() => sortBy(c.k)}><span className="dbx-ov-th">{c.label}{arrow(c.k)}</span></th>)}
            </tr></thead>
            <tbody>
              {list.map((r) => (
                <tr key={r.key} onClick={r.open} onContextMenu={(e) => { e.preventDefault(); r.menu(e.clientX, e.clientY); }}>
                  <td className="name"><span className="dbx-ov-n"><Icon name={r.icon} size={12} /><span className="ellipsis">{r.name}</span>{r.badge && <span className="chip sm">{r.badge}</span>}</span></td>
                  {cols.map((c) => <td key={c.k} className={c.kind === "text" ? "" : "num"}>{show(c, r.cells[c.k])}</td>)}
                </tr>
              ))}
            </tbody>
          </table>
          {needle && !list.length && <div className="dbx-empty">No {noun} matches “{q.trim()}”.</div>}
        </div>
      )}
      <div className="dbx-foot">
        {busy && <span className="spinner" />}
        <span>{rows ? `${rows.length} ${noun}${rows.length === 1 ? "" : "s"}` : ""}</span>
        {busy && <span className="faint">Reading the sizes…</span>}
      </div>
    </div>
  );
}

function MongoDatabases({ conn }: { conn: VaultEntry }) {
  const tree = useDB((d) => d.trees[treeKey(conn.id)]);
  const [ver, setVer] = useState(0);
  const [sizes, setSizes] = useState<Record<string, DBValue>>();
  useEffect(() => {
    const ac = new AbortController();
    setSizes(undefined);
    void statsOf(conn.id, "", "show dbs", ac.signal).then((r) => { if (!ac.signal.aborted) setSizes(Object.fromEntries((r ? rowsOf(r) : []).map((x) => [String(x.name), x.sizeOnDisk]))); });
    return () => ac.abort();
  }, [conn.id, ver]);
  const D = useDB.getState();
  const rows = tree?.map((s): OvRow => ({
    key: s.name, name: s.name, icon: "database", badge: s.current ? "default" : undefined,
    cells: { storage: sizes?.[s.name], colls: s.objects.length },
    open: () => D.openOverview(conn.id, undefined, s.name),
    menu: (x, y) => openMenu(x, y, [
      { label: "Open", icon: "rows", run: () => D.openOverview(conn.id, undefined, s.name) },
      { label: "Open MongoDB shell", icon: "terminal", run: () => openShell(conn.id, s.name) },
    ]),
  }));
  return <Overview crumbs={[{ label: conn.name }]} noun="database" rows={rows} busy={sizes === undefined} cols={MG_DB_COLS}
    actions={<ShellButton conn={conn.id} />} onRefresh={() => { setVer((v) => v + 1); void D.refresh(conn.id); }} />;
}

function MongoCollections({ conn, db }: { conn: VaultEntry; db: string }) {
  const objs = useDB((d) => d.trees[treeKey(conn.id)]?.find((s) => s.name === db)?.objects);
  const [ver, setVer] = useState(0);
  const [stats, setStats] = useState<Record<string, Record<string, DBValue>>>({});
  const [busy, setBusy] = useState(false);
  const names = (objs ?? []).filter((o) => o.kind !== "view").map((o) => o.name);
  const key = names.join("\u0000");
  useEffect(() => {
    if (!names.length) return;
    const ac = new AbortController();
    const queue = [...names];
    setStats({}); setBusy(true);
    // $collStats a collection at a time, six at once: a big database fills in as they come.
    const worker = async () => {
      while (!ac.signal.aborted) {
        const n = queue.shift();
        if (n === undefined) return;
        const r = await statsOf(conn.id, "", `use ${db}\n${mongoColl(n)}.aggregate([{ "$collStats": { "storageStats": {} } }, ${MG_STATS}])`, ac.signal);
        const x = r && rowsOf(r)[0];
        if (x && !ac.signal.aborted) setStats((s) => ({ ...s, [n]: x }));
      }
    };
    void Promise.all(Array.from({ length: Math.min(6, names.length) }, worker)).finally(() => { if (!ac.signal.aborted) setBusy(false); });
    return () => ac.abort();
  }, [conn.id, db, key, ver]); // eslint-disable-line react-hooks/exhaustive-deps
  const D = useDB.getState();
  const rows = objs?.map((o): OvRow => {
    const x = stats[o.name], view = o.kind === "view";
    const cell = (k: string): DBValue | undefined => (view ? null : x?.[k]);
    return {
      key: o.name, name: o.name, icon: view ? "eye" : "rows",
      cells: {
        props: view ? "view" : x ? (x.capped === true ? "capped" : "-") : undefined,
        storage: cell("storage"), size: cell("size"), count: cell("count"),
        avg: view ? null : x ? x.avg ?? (numOf(x.count) === 0 ? 0 : null) : undefined,
        indexes: cell("indexes"), indexSize: cell("indexSize"),
      },
      open: () => D.openTable(conn.id, db, o.name),
      menu: (mx, my) => objMenu(conn, db, o.name, o.kind, mx, my),
    };
  });
  return <Overview crumbs={[{ label: conn.name, go: () => D.openOverview(conn.id) }, { label: db }]} noun="collection" rows={rows} busy={busy} cols={MG_COLL_COLS}
    actions={<ShellButton conn={conn.id} db={db} />} onRefresh={() => { setVer((v) => v + 1); void D.refresh(conn.id); }} />;
}

function PgDatabases({ conn, dbs, cur }: { conn: VaultEntry; dbs: string[]; cur?: string }) {
  const [ver, setVer] = useState(0);
  const [stats, setStats] = useState<Record<string, Record<string, DBValue>>>();
  useEffect(() => {
    const ac = new AbortController();
    setStats(undefined);
    void statsOf(conn.id, "", PG_DBS, ac.signal).then((r) => { if (!ac.signal.aborted) setStats(Object.fromEntries((r ? rowsOf(r) : []).map((x) => [String(x.name), x]))); });
    return () => ac.abort();
  }, [conn.id, ver]);
  const D = useDB.getState();
  const rows = dbs.map((db): OvRow => ({
    key: db, name: db, icon: "database", badge: db === cur ? "default" : undefined,
    cells: { size: stats?.[db]?.size, owner: stats?.[db]?.owner, encoding: stats?.[db]?.encoding },
    open: () => D.openOverview(conn.id, db),
    menu: (x, y) => openMenu(x, y, [
      { label: "Open", icon: "rows", run: () => D.openOverview(conn.id, db) },
      { label: "New query here", icon: "code", run: () => D.openQuery(conn.id, "", undefined, db) },
    ]),
  }));
  return <Overview crumbs={[{ label: conn.name }]} noun="database" rows={rows} busy={stats === undefined} cols={PG_DB_COLS}
    actions={<button className="btn ghost sm" onClick={() => D.openQuery(conn.id)}><Icon name="code" size={12} />New query</button>}
    onRefresh={() => { setVer((v) => v + 1); void D.refresh(conn.id); }} />;
}

function PgTables({ conn, database, listed }: { conn: VaultEntry; database: string; /** the server's databases are listed: a way back to them */ listed: boolean }) {
  const tree = useDB((d) => d.trees[treeKey(conn.id, database)]);
  const [ver, setVer] = useState(0);
  const [stats, setStats] = useState<Record<string, Record<string, DBValue>>>();
  useEffect(() => { if (!tree) void useDB.getState().loadTree(conn.id, database); }, [conn.id, database, tree]);
  useEffect(() => {
    const ac = new AbortController();
    setStats(undefined);
    void statsOf(conn.id, database, PG_TABLES, ac.signal).then((r) => { if (!ac.signal.aborted) setStats(Object.fromEntries((r ? rowsOf(r) : []).map((x) => [`${x.schema}.${x.name}`, x]))); });
    return () => ac.abort();
  }, [conn.id, database, ver]);
  const D = useDB.getState();
  const rows = tree?.filter((s) => !s.system).flatMap((s) => s.objects.map((o): OvRow => {
    const x = stats?.[`${s.name}.${o.name}`];
    const cell = (k: string): DBValue | undefined => (stats ? x?.[k] ?? null : undefined);
    const est = numOf(x?.rows);
    return {
      key: `${s.name}.${o.name}`, name: o.name, icon: o.kind === "view" ? "eye" : "rows", badge: o.kind === "view" ? "view" : undefined,
      cells: { schema: s.name, rows: est !== null && est < 0 ? null : cell("rows"), data: cell("data"), indexes: cell("indexes"), total: cell("total") },
      open: () => D.openTable(conn.id, s.name, o.name, "data", database),
      menu: (mx, my) => objMenu(conn, s.name, o.name, o.kind, mx, my, database, false, o.type),
    };
  }));
  return <Overview crumbs={[{ label: conn.name, go: listed ? () => D.openOverview(conn.id) : undefined }, ...(database ? [{ label: database }] : [])]} noun="table" rows={rows} busy={stats === undefined} cols={PG_TABLE_COLS}
    actions={<button className="btn ghost sm" onClick={() => D.openQuery(conn.id, "", undefined, database)}><Icon name="code" size={12} />New query</button>}
    onRefresh={() => { setVer((v) => v + 1); void D.loadTree(conn.id, database); }} />;
}

// ---------------------------------------------------------------- tabs

/** While a tab is dragged from a strip: drop it on the left or right to split, or (split: ratio set) to move it to that side. */
function TabDrop({ id, ratio, done }: { id: string; ratio?: number; done(): void }) {
  const [over, setOver] = useState<Side>();
  const title = useDB((d) => d.tabs.find((t) => t.id === id)?.title);
  return (
    <div className="dbx-drop" style={ratio !== undefined ? { gridTemplateColumns: `minmax(0, ${ratio}fr) minmax(0, ${1 - ratio}fr)` } : undefined}
      onDragOver={(e) => e.preventDefault()} onDrop={(e) => { e.preventDefault(); done(); }}>
      {(["left", "right"] as const).map((s) => (
        <div key={s} className={"split-drop-zone" + (over === s ? " over" : "")}
          onDragEnter={(e) => { e.preventDefault(); setOver(s); }}
          onDragOver={(e) => { e.preventDefault(); e.stopPropagation(); e.dataTransfer.dropEffect = "move"; if (over !== s) setOver(s); }}
          onDragLeave={(e) => { if (!(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node)) setOver(undefined); }}
          onDrop={(e) => { e.preventDefault(); e.stopPropagation(); done(); useDB.getState().splitTab(id, s); }}>
          <Icon name={s === "left" ? "panelLeft" : "panelRight"} size={20} />
          <b>{ratio !== undefined ? `Move ${title} to the ${s}` : `${title} on the ${s}`}</b>
        </div>
      ))}
    </div>
  );
}

/** Query tabs whose statements are running (a spinner on their tab), for the app session — not kept with the tabs. */
let runningTabs: ReadonlySet<string> = new Set();
const runningSubs = new Set<() => void>();
function setTabRunning(id: string, on: boolean) {
  if (runningTabs.has(id) === on) return;
  const next = new Set(runningTabs);
  if (on) next.add(id); else next.delete(id);
  runningTabs = next;
  runningSubs.forEach((f) => f());
}
const subscribeRunning = (f: () => void) => { runningSubs.add(f); return () => { runningSubs.delete(f); }; };
const useRunningTabs = () => useSyncExternalStore(subscribeRunning, () => runningTabs);

function DBTabs({ side, active: paneActive, onDrag }: { /** the split view's side whose tabs it lists (none: every tab) */ side?: Side; /** the tab this pane shows (a second Database pane has its own; none: the tool's) */ active?: string; /** a tab dragged (none: dropped) */ onDrag(id?: string): void }) {
  const all = useDB((d) => d.tabs);
  const scripts = useDB((d) => d.scripts);
  const toolActive = useDB((d) => d.active);
  const active = paneActive ?? toolActive;
  const split = useDB((d) => d.split);
  const list = useVault((v) => v.list);
  const D = useDB.getState();
  const tabs = side ? all.filter((t) => sideOf(t) === side) : all;
  const busy = useRunningTabs();
  const shown = side && split ? split[side] : active; // the tab this strip's side shows
  const [over, setOver] = useState<string>(); // where a dragged tab would go: before this tab ("": at the end)
  const strip = useRef<HTMLDivElement>(null);
  // The tab on screen stays in view: on coming back to the tool, and when one opens past the edge.
  useLayoutEffect(() => { strip.current?.querySelector<HTMLElement>(".dbx-tab.on, .dbx-tab.beside")?.scrollIntoView({ block: "nearest", inline: "nearest" }); }, [shown, tabs.length]);
  // A wheel over the strip scrolls it sideways: many tabs stay reachable with a plain mouse wheel too.
  useEffect(() => {
    const el = strip.current;
    if (!el) return;
    const wheel = (e: WheelEvent) => {
      if (el.scrollWidth <= el.clientWidth) return;
      if (e.shiftKey || Math.abs(e.deltaX) >= Math.abs(e.deltaY)) return; // already sideways (trackpad, shift+wheel)
      e.preventDefault();
      el.scrollLeft += e.deltaMode === 1 ? e.deltaY * 16 : e.deltaY;
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  }, []);
  const newQuery = () => {
    // It opens on this side: this side comes into focus first.
    if (shown && shown !== active) D.activate(shown);
    const a = all.find((t) => t.id === shown), conn = (a?.kind !== "broker" ? a?.conn : undefined) ?? dbConns(list)[0]?.id;
    if (conn) D.openQuery(conn, "", undefined, a?.database);
  };
  const isTab = (e: React.DragEvent) => e.dataTransfer.types.includes("text/x-db-tab");
  /** A tab dropped on this strip: into this side's group, before one of its tabs or at the end. */
  const drop = (e: React.DragEvent, before?: string) => {
    const id = e.dataTransfer.getData("text/x-db-tab");
    e.preventDefault(); e.stopPropagation();
    setOver(undefined); onDrag(undefined);
    if (id && id !== before) D.moveTab(id, side ?? "left", before);
  };
  // How many engines the tabs are on: grouping only means something with two or more.
  const kinds = new Set(tabs.map((t) => list.find((e) => e.id === t.conn)?.driver)).size;
  const g: Side = side ?? "left", o: Side = g === "left" ? "right" : "left";
  return (
    <div className={"dbx-tabs" + (over === "" ? " drop-end" : "")} role="tablist" tabIndex={-1} ref={strip} style={{ gridColumn: side === "right" ? 3 : 1 }}
      onDragOver={(e) => { if (!isTab(e)) return; e.preventDefault(); e.dataTransfer.dropEffect = "move"; if (over === undefined) setOver(""); }}
      onDragLeave={(e) => { if (!(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node)) setOver(undefined); }}
      onDrop={(e) => { if (isTab(e)) drop(e); }}>
      {tabs.map((t) => {
        const c = list.find((e) => e.id === t.conn);
        return (
          <div key={t.id} role="tab" aria-selected={t.id === active} tabIndex={0} onKeyDown={keyClick(() => D.activate(t.id))} className={"dbx-tab" + (t.id === active ? " on" : t.id === shown ? " beside" : "") + (over === t.id ? " drop-before" : "") + (c?.color ? " tinted" : "")}
            style={c?.color ? { "--conn": c.color } as CSSProperties : undefined}
            title={`${t.title}${c ? " — " + c.name : ""}\n${split ? "Drag it onto the other side's tabs to move it there" : "Drag it down to the left or right to see two groups of tabs side by side"}\nDrop it on Melaio's tab bar for a second Database pane beside this one`}
            onClick={() => D.activate(t.id)} onAuxClick={(e) => { if (e.button === 1) D.closeTab(t.id); }}
            draggable onDragStart={(e) => { e.dataTransfer.setData("text/x-db-tab", t.id); e.dataTransfer.setData(DT_TOOL_ITEM, JSON.stringify({ kind: "db", item: t.id, conn: c?.id })); e.dataTransfer.effectAllowed = "move"; setTimeout(() => onDrag(t.id)); }} onDragEnd={() => { setOver(undefined); onDrag(undefined); }}
            onDragOver={(e) => { if (!isTab(e)) return; e.preventDefault(); e.stopPropagation(); e.dataTransfer.dropEffect = "move"; if (over !== t.id) setOver(t.id); }}
            onDrop={(e) => { if (isTab(e)) drop(e, t.id); }}
            onContextMenu={(e) => { e.preventDefault(); const at = { x: e.screenX, y: e.screenY }; openMenu(e.clientX, e.clientY, [
              ...(split ? [
                { label: `Move to the ${o === "left" ? "Left" : "Right"}`, icon: o === "left" ? "panelLeft" : "panelRight", run: () => D.moveTab(t.id, o) },
                { label: "Close Split View", icon: "x", run: () => D.unsplit() },
              ] : [
                { label: "Split Left", icon: "panelLeft", run: () => D.splitTab(t.id, "left"), disabled: tabs.length < 2 },
                { label: "Split Right", icon: "panelRight", run: () => D.splitTab(t.id, "right"), disabled: tabs.length < 2 },
              ]),
              "-",
              { label: "Duplicate", icon: "copy", title: t.kind === "table" || t.kind === "query" || t.kind === "diagram" ? "A copy of this tab beside it, with its own state" : "This tab is one per connection", disabled: !(t.kind === "table" || t.kind === "query" || t.kind === "diagram"), run: () => D.duplicateTab(t.id) },
              { label: "Group by Database Type", icon: "database", title: "Order the tabs by engine, then by connection", run: () => D.groupTabs(), disabled: kinds < 2 },
              "-",
              { label: "Open in a Mini Window", icon: "maximize", title: "This tab alone, in a small window of its own, always on top", run: () => openMiniItem("db", `Database · ${t.title}`, { kind: "db" }, { kind: "db", tab: t }, at, () => D.closeTab(t.id)) },
              "-", ...closeItems(tabs, t, { close: (x) => D.closeTab(x.id), closeKey: "⌘W", noun: "Tabs" })]); }}>
            {busy.has(t.id) ? <span className="spinner sm" title="Running…" />
              : <Icon name={t.kind === "query" ? "code" : t.kind === "monitor" ? "bolt" : t.kind === "diagram" ? "route" : t.kind === "overview" ? "database" : t.kind === "redis" ? "key" : t.kind === "es" ? "search" : t.kind === "s3" ? "box" : t.kind === "broker" ? "send" : "rows"} size={11} />}<span className="ellipsis">{t.title}</span>
            {t.scriptId && scripts.find((s) => s.id === t.scriptId)?.sql !== t.sql && <span className="dbx-dirty" title="Changed since it was saved — ⌘S">●</span>}
            {c && <span className="dbx-tab-c ellipsis">{c.name}</span>}
            <button className="dbx-tab-x" title="Close (⌘W)" onClick={(e) => { e.stopPropagation(); D.closeTab(t.id); }}><Icon name="x" size={10} /></button>
          </div>
        );
      })}
      <button className="btn ghost xs icon" title="New query" onClick={newQuery}><Icon name="plus" size={12} /></button>
    </div>
  );
}

/** The browser's own colour picker, opened from a menu; done gets the picked #rrggbb. */
function pickColor(initial: string | undefined, done: (color: string) => void) {
  const i = document.createElement("input");
  i.type = "color";
  i.value = initial ?? IDENTITY_COLORS[1];
  i.style.cssText = "position:fixed;left:50%;top:40%;width:0;height:0;opacity:0;pointer-events:none";
  document.body.appendChild(i);
  const end = () => i.remove();
  i.addEventListener("change", () => { done(i.value.toLowerCase()); end(); });
  i.addEventListener("cancel", end);
  try { i.showPicker(); } catch { i.click(); }
}

/** The connection a tab works on: it connects only when asked (Waiting's Connect), never on its own. */
function useConnected(conn: string) {
  return useDB((d) => d.conns[conn]);
}

/** What the Network tool checks for a connection that fails: its SSH host when it goes through one, else the database's host:port. */
function diagTarget(e: Partial<VaultEntry>, list: VaultEntry[]): string | undefined {
  if (e.driver === "sqlite") return undefined;
  if (e.tunnelId) { const h = list.find((x) => x.id === e.tunnelId); return h?.host ? `ssh://${h.host}:${h.port || 22}` : undefined; }
  const first = (e.host || "localhost").split(",")[0];
  const m = /^(.*?)(?::(\d+))?$/.exec(first);
  return `${m?.[1] || first}:${Number(m?.[2]) || e.port || driverOf(e.driver).port}`;
}

function Waiting({ st, conn }: { st?: ConnState; conn: VaultEntry }) {
  const list = useVault((v) => v.list);
  const hideAddr = useDB((d) => !!d.config.hideAddr);
  const target = diagTarget(conn, list);
  if (!st || st.status === "closed") return (
    <div className="dbx-wait">
      <div className="hint">{st ? "Disconnected from" : "Not connected to"} {conn.name}.</div>
      <div className="bq-row" style={{ marginTop: 8 }}>
        <button className="btn sm primary" onClick={() => void useDB.getState().connect(conn.id)}><Icon name="plug" size={12} />Connect</button>
      </div>
    </div>
  );
  if (st?.status === "error") return (
    <div className="dbx-wait">
      <ErrLine err={st.error} />
      <div className="bq-row" style={{ marginTop: 8 }}>
        <button className="btn sm" onClick={() => void useDB.getState().connect(conn.id)}><Icon name="refresh" size={12} />Try again</button>
        {target && <button className="btn sm ghost" title="Network diagnosis is only in the Melaio desktop app" onClick={() => useApp.getState().notify("Network diagnosis is only in the Melaio desktop app.")}><Icon name="route" size={12} />Diagnose network</button>}
      </div>
    </div>
  );
  const via = conn.tunnelId ? list.find((x) => x.id === conn.tunnelId)?.name : undefined;
  return <Loading text={`Connecting to ${conn.name}${via ? " through " + via : ""}…`} sub={st?.status === "connecting" && st.step ? st.step : hideAddr ? undefined : connLabel(conn)} />;
}

const Gone = () => <div className="dbx-empty">This connection is no longer in the Vault — close the tab.</div>;

/** A Redis connection's tab: its Browser, Workbench, Analysis and Pub/Sub (screens/Redis.tsx), once it's connected. */
function RedisHost({ tab }: { tab: DBTab }) {
  const st = useConnected(tab.conn);
  const conn = useVault((v) => v.list.find((e) => e.id === tab.conn));
  if (!conn) return <Gone />;
  if (st?.status !== "open") return <Waiting st={st} conn={conn} />;
  return <RedisWorkspace tab={tab} conn={conn} info={st.info} />;
}

/** An Elasticsearch connection's tab: its Cluster, Indices and Console (screens/Elastic.tsx), once it's connected. */
function ESHost({ tab }: { tab: DBTab }) {
  const st = useConnected(tab.conn);
  const conn = useVault((v) => v.list.find((e) => e.id === tab.conn));
  if (!conn) return <Gone />;
  if (st?.status !== "open") return <Waiting st={st} conn={conn} />;
  return <ESWorkspace tab={tab} conn={conn} info={st.info} />;
}

/** An S3 connection's tab: its Buckets browser (screens/S3.tsx), once it's connected. */
function S3Host({ tab }: { tab: DBTab }) {
  const st = useConnected(tab.conn);
  const conn = useVault((v) => v.list.find((e) => e.id === tab.conn));
  if (!conn) return <Gone />;
  if (st?.status !== "open") return <Waiting st={st} conn={conn} />;
  return <S3Workspace tab={tab} conn={conn} info={st.info} />;
}

/** A loading line, what is being loaded and (sub) a detail; pct: how far along (else the line runs). */
function Loading({ text, sub, pct }: { text: string; sub?: string; pct?: number }) {
  return (
    <div className="dbx-loading" role="status">
      <div className={"dbx-lbar" + (pct === undefined ? "" : " det")}><span style={pct === undefined ? undefined : { width: `${Math.round(pct * 100)}%` }} /></div>
      <div className="dbx-ltext">{text}</div>
      {sub && <div className="dbx-lsub ellipsis">{sub}</div>}
    </div>
  );
}

/** A note kept out of the way: an ⓘ with it as the tooltip. */
const Tip = ({ text }: { text: string }) => <span className="dbx-tip" title={text}><Icon name="info" size={11} /></span>;

/** How long it has been shown, ticking: a run in progress (shown while it runs). */
function Elapsed() {
  const [t0] = useState(() => Date.now());
  const [, tick] = useState(0);
  const shown = useShown(); // a hidden tab's clock doesn't tick: the time is read from the start, so it is right when shown again
  useEffect(() => { if (!shown) return; const i = window.setInterval(() => tick((n) => n + 1), 100); return () => window.clearInterval(i); }, [shown]);
  const s = (Date.now() - t0) / 1000;
  return <span className="dbx-elapsed mono" title="Running for">{s < 60 ? s.toFixed(1) + "s" : `${Math.floor(s / 60)}m ${String(Math.floor(s % 60)).padStart(2, "0")}s`}</span>;
}

/** A column's width guessed from its header and some of its values. */
function guessWidth(name: string, type: string, texts: string[], max = 360, fontSize = DB_GRID_DEFAULT.fontSize) {
  const mono = fontSize / 12.5; // 7.6px is a mono character at 12.5px
  const head = name.length * 7.8 + type.length * 6.4 + 42;
  const body = texts.reduce((m, t) => Math.max(m, Math.min(t.length, 240)), 0) * 7.6 * mono + 20;
  return Math.round(Math.min(max, Math.max(64, head, body)));
}

const GRID_ROW_H = DB_GRID_DEFAULT.rowHeight, GRID_OVERSCAN = 12;

/** The rows of a long grid on screen (and some around them): the others stand as two spacers. A row's height is measured
 *  (a row marked data-row-h); reset: re-reads when the scroller is a new one (the grid shown again). */
function useRowWindow(wrap: React.RefObject<HTMLDivElement | null>, count: number, reset: unknown, rowHint = GRID_ROW_H) {
  const [view, setView] = useState({ top: 0, h: 0 });
  const [rowH, setRowH] = useState(rowHint);
  useEffect(() => setRowH(rowHint), [rowHint]);
  useLayoutEffect(() => {
    const el = wrap.current;
    if (!el) return;
    let raf = 0;
    const read = () => {
      raf = 0;
      setView((v) => (v.top === el.scrollTop && v.h === el.clientHeight ? v : { top: el.scrollTop, h: el.clientHeight }));
      const r = el.querySelector<HTMLTableRowElement>("tbody tr[data-row-h]");
      const h = r ? Math.round(r.getBoundingClientRect().height) : 0;
      if (h > 0) setRowH((x) => (x === h ? x : h));
    };
    const schedule = () => { if (!raf) raf = requestAnimationFrame(read); };
    read();
    el.addEventListener("scroll", schedule, { passive: true });
    const ro = new ResizeObserver(schedule);
    ro.observe(el);
    return () => { if (raf) cancelAnimationFrame(raf); el.removeEventListener("scroll", schedule); ro.disconnect(); };
  }, [wrap, reset]);
  const h = view.h || 600;
  const start = Math.min(count, Math.max(0, Math.floor(view.top / rowH) - GRID_OVERSCAN));
  const end = Math.min(count, Math.max(start, Math.ceil((view.top + h) / rowH) + GRID_OVERSCAN));
  return { start, end, top: start * rowH, bottom: Math.max(0, (count - end) * rowH) };
}

/** A menu of the formats rows copy as (TSV, CSV, JSON, Markdown, INSERT, IN, WHERE); rows: read when one is picked. */
function copyMenu(x: number, y: number, what: string, cols: string[], rows: () => DBValue[][], o: { driver?: DBDriver; table?: string }) {
  openMenu(x, y, COPY_FORMATS.map((f) => ({ label: f.label, run: () => void copyText(copyAs(f.v, cols, rows(), o), `${what} as ${f.label.replace(/ \(.*\)$/, "")}`) })));
}

/** A grid's column widths: guessed, or dragged by the header's right edge (double-click: fit the content). reset: forgets the dragged ones. */
function useColWidths(reset: unknown, guess: (n: string, max?: number) => number) {
  const [manual, setManual] = useState<Record<string, number>>({});
  useEffect(() => { setManual({}); }, [reset]);
  const width = (n: string) => manual[n] ?? guess(n);
  const startResize = (n: string) => (e: React.PointerEvent<HTMLElement>) => {
    if (e.button !== 0) return;
    e.preventDefault(); e.stopPropagation();
    const el = e.currentTarget, x0 = e.clientX, w0 = width(n);
    el.setPointerCapture(e.pointerId);
    const move = (m: PointerEvent) => setManual((s) => ({ ...s, [n]: Math.max(40, Math.round(w0 + m.clientX - x0)) }));
    const up = () => { el.removeEventListener("pointermove", move); el.removeEventListener("pointerup", up); el.removeEventListener("pointercancel", up); };
    el.addEventListener("pointermove", move); el.addEventListener("pointerup", up); el.addEventListener("pointercancel", up);
  };
  const fit = (n: string) => setManual((s) => ({ ...s, [n]: guess(n, 900) }));
  return { width, startResize, fit };
}

/** My scripts (⌘S in a query tab) and drafts: open queries not saved yet, and closed ones kept. */
function Scripts({ conns }: { conns: VaultEntry[] }) {
  const scripts = useDB((d) => d.scripts);
  const drafts = useDB((d) => d.drafts);
  const tabs = useDB((d) => d.tabs);
  const active = useDB((d) => d.active);
  const open = useDB((d) => d.expanded["scripts"] !== false);
  const D = useDB.getState();
  const onScreen = tabs.find((t) => t.id === active);
  const unsaved = tabs.filter((t) => t.kind === "query" && (t.sql ?? "").trim() && (!t.scriptId || scripts.find((s) => s.id === t.scriptId)?.sql !== t.sql));
  /** Where it runs: its own connection, else the first one. */
  const connOf = (id?: string) => (conns.some((c) => c.id === id) ? id : conns[0]?.id);
  const openScript = (s: DBScript) => { const c = connOf(s.conn); if (c) D.openScript(s.id, c); };
  const openDraft = (d: DBDraft) => { const c = connOf(d.conn); if (c) D.openDraft(d.id, c); };
  /** Delete asks first: the server keeps no copy of a script once it goes. */
  const removeScript = async (s: DBScript) => {
    const ok = await useApp.getState().confirm({ title: `Delete the script “${s.name}”?`, body: "It goes from My scripts for good; an open tab keeps the SQL it shows.", ok: "Delete", danger: true });
    if (ok) D.deleteScript(s.id);
  };
  const scriptMenu = (s: DBScript, x: number, y: number) => openMenu(x, y, [
    { label: "Open", icon: "code", run: () => openScript(s) },
    { label: "Rename…", icon: "edit", run: () => void askText(x, y, "Rename the script", s.name, s.name).then((n) => { if (n?.trim()) D.renameScript(s.id, n.trim()); }) },
    { label: "Copy SQL", icon: "copy", run: () => void copyText(s.sql, "the SQL") },
    "-",
    { label: "Delete", icon: "trash", danger: true, run: () => void removeScript(s) },
  ]);
  /** The name a new script is saved under (asked), or "" when it saves into its own script; undefined: cancelled. */
  const nameFor = async (scriptId: string | undefined, title: string, el: HTMLElement) => {
    if (scriptId && scripts.some((s) => s.id === scriptId)) return "";
    const b = el.getBoundingClientRect();
    const n = (await askText(b.left, b.bottom + 4, "Save the script as", "Monthly revenue", /^Query \d+$/.test(title) ? "" : title))?.trim();
    return n || undefined;
  };
  const saveTab = async (t: DBTab, el: HTMLElement) => {
    const name = await nameFor(t.scriptId, t.title, el);
    if (name === undefined) return;
    const s = await D.saveScript(t.id, name || undefined);
    if (s) useApp.getState().notify(`Saved ${s.name} in My scripts`);
  };
  const saveDraft = async (d: DBDraft, el: HTMLElement) => {
    const name = await nameFor(d.scriptId, d.title, el);
    if (name === undefined) return;
    const s = await D.saveDraft(d.id, name || undefined);
    if (s) useApp.getState().notify(`Saved ${s.name} in My scripts`);
  };
  /** An open query not saved: its tab closes and the SQL goes (no draft kept). */
  const discardTab = async (t: DBTab) => {
    const ok = await useApp.getState().confirm({ title: `Delete the draft “${t.title}”?`, body: "Its tab closes and the SQL not saved goes for good.", ok: "Delete", danger: true });
    if (!ok) return;
    D.closeTab(t.id);
    D.dropDraft(t.id);
  };
  const discardDraft = async (d: DBDraft) => {
    const ok = await useApp.getState().confirm({ title: `Delete the draft “${d.title}”?`, body: "The SQL not saved goes for good.", ok: "Delete", danger: true });
    if (ok) D.dropDraft(d.id);
  };
  const draftMenu = (d: DBDraft, x: number, y: number) => openMenu(x, y, [
    { label: "Open", icon: "code", run: () => openDraft(d) },
    { label: "Copy SQL", icon: "copy", run: () => void copyText(d.sql, "the SQL") },
    "-",
    { label: "Discard", icon: "trash", danger: true, run: () => D.dropDraft(d.id) },
  ]);
  return (
    <div className="dbx-scripts">
      <div className="dbx-node folder" title="Queries saved with ⌘S in a query tab — kept on the server for your account — and drafts, what you typed and didn't save" role="button" tabIndex={0} onClick={() => D.toggle("scripts", !open)} onKeyDown={keyClick(() => D.toggle("scripts", !open))}>
        <Icon name={open ? "chevD" : "chevR"} size={10} /><Icon name="code" size={12} /><span className="grow">My scripts</span><span className="dbx-n">{scripts.length}</span>
      </div>
      {open && <>
        {unsaved.map((t) => (
          <div key={t.id} className={"dbx-node script" + (t.id === active ? " sel" : "")} title={`${oneLine(t.sql ?? "", 200)}\nNot saved — ⌘S saves it`} role="button" tabIndex={0} onClick={() => D.activate(t.id)} onKeyDown={keyClick(() => D.activate(t.id))}>
            <Icon name="edit" size={12} /><span className="grow ellipsis">{t.title}</span><span className="dbx-draft">draft</span>
            <button className="btn ghost xs icon dbx-more" title={`Save ${t.title} in My scripts (⌘S)`} onClick={(e) => { e.stopPropagation(); void saveTab(t, e.currentTarget); }}><Icon name="file" size={12} /></button>
            <button className="btn ghost xs icon dbx-more" title={`Delete the draft ${t.title}`} onClick={(e) => { e.stopPropagation(); void discardTab(t); }}><Icon name="trash" size={12} /></button>
          </div>
        ))}
        {drafts.map((d) => (
          <div key={d.id} className="dbx-node script" title={`${oneLine(d.sql, 200)}\nClosed ${new Date(d.at).toLocaleString()} without saving — click to reopen`}
            role="button" tabIndex={0} onClick={() => openDraft(d)} onKeyDown={keyClick(() => openDraft(d))} onContextMenu={(x) => { x.preventDefault(); draftMenu(d, x.clientX, x.clientY); }}>
            <Icon name="history" size={12} /><span className="grow ellipsis">{d.title}</span><span className="dbx-n">{timeAgo(new Date(d.at).toISOString())}</span>
            <button className="btn ghost xs icon dbx-more" title={`Save ${d.title} in My scripts`} onClick={(e) => { e.stopPropagation(); void saveDraft(d, e.currentTarget); }}><Icon name="file" size={12} /></button>
            <button className="btn ghost xs icon dbx-more" title={`Delete the draft ${d.title}`} onClick={(e) => { e.stopPropagation(); void discardDraft(d); }}><Icon name="trash" size={12} /></button>
          </div>
        ))}
        {scripts.map((s) => (
          <div key={s.id} className={"dbx-node script" + (onScreen?.scriptId === s.id ? " sel" : "")} title={oneLine(s.sql, 200)}
            role="button" tabIndex={0} onClick={() => openScript(s)} onKeyDown={keyClick(() => openScript(s))} onContextMenu={(x) => { x.preventDefault(); scriptMenu(s, x.clientX, x.clientY); }}>
            <Icon name="file" size={12} /><span className="grow ellipsis">{s.name}</span>
            <button className="btn ghost xs icon dbx-more" title={`Delete ${s.name}`} onClick={(e) => { e.stopPropagation(); void removeScript(s); }}><Icon name="trash" size={12} /></button>
          </div>
        ))}
      </>}
    </div>
  );
}

/** A button that opens a small panel under it (a click outside or Esc closes it; so does close, given to the panel). right: the panel lines up with the button's right edge; pop: a class for the panel. */
function PopButton({ label, icon, title, disabled, on, right, pop, children }: { label: React.ReactNode; icon: string; title?: string; disabled?: boolean; on?: boolean; right?: boolean; pop?: string; children: (close: () => void) => React.ReactNode }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return;
    const out = (e: MouseEvent) => { if (!ref.current?.contains(e.target as Node)) setOpen(false); };
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") { e.stopPropagation(); setOpen(false); } };
    window.addEventListener("mousedown", out, true);
    window.addEventListener("keydown", key, true);
    return () => { window.removeEventListener("mousedown", out, true); window.removeEventListener("keydown", key, true); };
  }, [open]);
  return (
    <span className="dbx-popw" ref={ref}>
      <button className={"btn ghost sm" + (on || open ? " on" : "")} title={title} disabled={disabled} onClick={() => setOpen(!open)}><Icon name={icon} size={12} />{label}</button>
      {open && <div className={"dbx-pop" + (right ? " right" : "") + (pop ? " " + pop : "")}>{children(() => setOpen(false))}</div>}
    </span>
  );
}

// ---------------------------------------------------------------- a table

/** Table tabs, for the app session (by tab id): coming back to the Database tool shows them as they were, without reading them again. */
const tableInfos = new Map<string, DBTableInfo>();
type TableView = { whereText: string; where: string; order?: DBSort[]; offset: number; limit: number; res?: DBResult; total?: number;
  edits: Record<number, Record<string, DBValue>>; deleted: number[]; added: Record<string, DBValue>[]; pinRows?: number[] };
const tableViews = new Map<string, TableView>();

type TablePageKind = NonNullable<DBTab["page"]>;
const SQL_PAGES: { v: TablePageKind; label: string; title?: string }[] = [{ v: "data", label: "Data" }, { v: "structure", label: "Structure" }, { v: "ddl", label: "DDL" }];
/** ClickHouse adds Info: engine and keys, size on disk, compression by column, partitions. */
const CH_PAGES: { v: TablePageKind; label: string; title?: string }[] = [{ v: "data", label: "Data" }, { v: "structure", label: "Structure" },
  { v: "info", label: "Info", title: "Engine and keys, rows and size on disk, compression by column, partitions" }, { v: "ddl", label: "DDL" }];
/** MongoDB's pages, as Compass has them. */
const MONGO_PAGES: { v: TablePageKind; label: string; title?: string }[] = [
  { v: "data", label: "Documents" },
  { v: "aggregations", label: "Aggregations", title: "A pipeline built stage by stage, with each stage's output" },
  { v: "schema", label: "Schema", title: "The fields, their types and values, from a sample of documents" },
  { v: "indexes", label: "Indexes", title: "The indexes: keys, size, usage — create, hide or drop them" },
  { v: "ddl", label: "DDL" },
];

function TablePage({ tab }: { tab: DBTab }) {
  const st = useConnected(tab.conn);
  const conn = useVault((v) => v.list.find((e) => e.id === tab.conn));
  const [info, setInfo] = useState<DBTableInfo | undefined>(() => tableInfos.get(tab.id));
  const [err, setErr] = useState<string>();
  const [ver, setVer] = useState(0);
  const pages = conn?.driver === "mongodb" ? MONGO_PAGES : conn?.driver === "clickhouse" ? CH_PAGES : SQL_PAGES;
  // MongoDB has no Structure page: its fields are on Schema (tabs kept from before open there).
  const want = conn?.driver === "mongodb" && tab.page === "structure" ? "schema" : tab.page;
  const page = pages.find((p) => p.v === want)?.v ?? "data";
  const open = st?.status === "open";
  useEffect(() => {
    if (!open || tableInfos.has(tab.id)) return;
    let live = true;
    setErr(undefined);
    api.dbTable(tab.conn, tab.database ?? "", tab.schema!, tab.table!).then((i) => { tableInfos.set(tab.id, i); if (live) setInfo(i); }, (e) => { if (live) setErr(errMsg(e)); });
    return () => { live = false; };
  }, [open, tab.conn, tab.database, tab.schema, tab.table, ver]);
  /** Reads the structure again (an index made or dropped changes Indexes and the DDL). */
  const reload = () => { tableInfos.delete(tab.id); setVer((v) => v + 1); };
  if (!conn) return <Gone />;
  if (!open) return <Waiting st={st} conn={conn} />;
  const head = <>
    <Seg value={page} onChange={(p) => useDB.getState().patchTab(tab.id, { page: p })} options={pages} />
    <span className="dbx-name mono ellipsis">{tab.database ? tab.database + " · " : ""}{tab.schema}.{tab.table}</span>
    {info?.kind === "view" && <span className="chip sm">view — read only</span>}
    {info?.type === "foreign" && <span className="chip sm">foreign table — read only</span>}
    {info?.kind === "table" && isSystem(conn.driver, info.schema) && <span className="chip sm">system table — read only</span>}
  </>;
  const own = (page === "data" || page === "aggregations" || page === "schema" || page === "indexes") && !err && !!info;
  return (
    <div className="dbx-page dbx-table">
      {/* Data, Aggregations, Schema and Indexes put their own buttons in this bar */}
      {!own && <div className="dbx-bar">{head}</div>}
      {err ? <div className="dbx-pad"><ErrLine err={err} /></div>
        : !info ? <Loading text={`Reading the structure of ${tab.schema}.${tab.table}…`} sub="Columns, keys and indexes" />
        : page === "data" ? <TableData tab={tab} conn={conn} info={info} head={head} />
        : page === "aggregations" ? <MongoAggregations tab={tab} info={info} head={head} />
        : page === "schema" ? <MongoSchema tab={tab} head={head} />
        : page === "indexes" ? <MongoIndexes tab={tab} info={info} head={head} onChanged={reload} />
        : page === "info" ? <CHInfo tab={tab} />
        : page === "structure" ? <Structure conn={conn} info={info} database={tab.database} onSaved={(name) => {
          if (name !== tab.table) useDB.getState().patchTab(tab.id, { table: name, title: name });
          tableViews.delete(tab.id); // the Data page's rows are of the table as it was
          reload();
          refreshTree(conn.id, tab.database);
        }} />
        : <DDL conn={conn} info={info} database={tab.database} />}
    </div>
  );
}

const SQL_WORDS = new Set(["and", "or", "not", "is", "null", "in", "like", "ilike", "between", "true", "false", "exists"]);
type ColSuggest = { from: number; to: number; quoted: boolean; list: { name: string; type: string }[] };

/** The table's columns suggested while typing a filter: for the word at the caret; ↑↓ to pick one, ↵ or Tab to put it in, Esc to close. */
function useColSuggest(cols: { name: string; type: string }[], driver: DBDriver | undefined, value: string, set: (v: string) => void) {
  const el = useRef<HTMLInputElement | HTMLTextAreaElement | null>(null);
  const [at, setAt] = useState<ColSuggest>();
  const [hi, setHi] = useState(0);
  const close = () => setAt(undefined);
  /** After typing: the word before the caret, and the columns it could be — none in a '…' string or for a keyword. */
  const look = (text: string, caret: number) => {
    const before = text.slice(0, caret);
    // The identifier the caret ends: the run of [\w$] before it, from its first letter or _ (a loop: the regex backtracked).
    let s = before.length;
    while (s > 0 && /[\w$]/.test(before[s - 1])) s--;
    while (s < before.length && !/[A-Za-z_]/.test(before[s])) s++;
    const word = before.slice(s);
    if (!word || (before.match(/'/g)?.length ?? 0) % 2 || SQL_WORDS.has(word.toLowerCase())) { close(); return; }
    const w = word.toLowerCase();
    let from = caret - word.length, to = caret;
    const open = text[from - 1];
    const quoted = open === '"' || open === "`";
    if (quoted) { from--; if (text[to] === open) to++; }
    const starts = (n: string) => (n.toLowerCase().startsWith(w) ? 0 : 1);
    const list = cols.filter((c) => c.name.toLowerCase().includes(w)).sort((a, b) => starts(a.name) - starts(b.name)).slice(0, 50);
    if (!list.length || (list.length === 1 && list[0].name.toLowerCase() === w)) { close(); return; }
    setAt({ from, to, quoted, list });
    setHi(0);
  };
  const quote = (n: string) => (driver === "mongodb" ? JSON.stringify(n) : quoter(driver)(n));
  const bare = (n: string) => (driver === "mongodb" ? /^[A-Za-z_$][\w$]*$/.test(n) : /^[a-z_][a-z0-9_]*$/.test(n) && !SQL_WORDS.has(n));
  const pick = (c: { name: string }) => {
    if (!at) return;
    const ins = !at.quoted && bare(c.name) ? c.name : quote(c.name);
    const caret = at.from + ins.length;
    set(value.slice(0, at.from) + ins + value.slice(at.to));
    close();
    requestAnimationFrame(() => { const e = el.current; if (e) { e.focus(); e.setSelectionRange(caret, caret); } });
  };
  /** True when the list took the key. */
  const onKey = (e: React.KeyboardEvent) => {
    if (!at) return false;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); const n = at.list.length; setHi((h) => (h + (e.key === "ArrowDown" ? 1 : -1) + n) % n); return true; }
    if ((e.key === "Enter" || e.key === "Tab") && !e.metaKey && !e.ctrlKey) { e.preventDefault(); e.stopPropagation(); pick(at.list[Math.min(hi, at.list.length - 1)]); return true; }
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); return true; }
    return false;
  };
  const r = at ? el.current?.getBoundingClientRect() : undefined;
  const list = at && r ? createPortal(
    <div className="bcombo-list" role="listbox" tabIndex={-1} style={{ left: r.left, top: r.bottom + 4, width: Math.min(320, r.width), maxHeight: Math.max(120, Math.min(300, window.innerHeight - r.bottom - 12)) }} onMouseDown={(e) => e.preventDefault()}>
      {at.list.map((c, i) => (
        <div key={c.name} role="option" tabIndex={-1} aria-selected={i === hi} className={"bcombo-item" + (i === hi ? " on" : "")} onMouseEnter={() => setHi(i)} onClick={() => pick(c)}
          ref={i === hi ? (x) => x?.scrollIntoView({ block: "nearest" }) : undefined}>
          <Icon name="columns" size={12} /><span className="mono ellipsis">{c.name}</span>{c.type && <span className="bcombo-note">{c.type}</span>}
        </div>
      ))}
    </div>,
    document.body,
  ) : null;
  return { ref: (e: HTMLInputElement | HTMLTextAreaElement | null) => { el.current = e; }, look, onKey, close, open: !!at, list };
}

/** A tab's saved sort: now a list of columns; a tab kept before that has one. */
function tabSort(s: unknown): DBSort[] {
  if (Array.isArray(s)) return s.filter((t): t is DBSort => !!t && typeof t.col === "string");
  return s && typeof (s as DBSort).col === "string" ? [s as DBSort] : [];
}
/** Whether two sorts are the same, column by column and direction. */
const sameSort = (a: DBSort[] | undefined, b: DBSort[]) => (a?.length ?? 0) === b.length && b.every((t, i) => a![i].col === t.col && a![i].desc === t.desc);

/** head: the page switcher and the table's name, first in the bar. */
function TableData({ tab, conn, info, head }: { tab: DBTab; conn: VaultEntry; info: DBTableInfo; head?: React.ReactNode }) {
  const system = isSystem(conn.driver, info.schema);
  const editable = info.kind === "table" && info.type !== "foreign" && !system;
  const keyCols = info.columns.filter((c) => c.key).map((c) => c.name);
  const typeOf = (c: string) => info.columns.find((x) => x.name === c)?.type ?? "";
  const saved = tableViews.get(tab.id); // as it was when the Database tool was left
  // Else what the tab kept (the app opened again): the filter, sort and page size.
  const [whereText, setWhereText] = useState(saved?.whereText ?? tab.where ?? "");
  const [where, setWhere] = useState(saved?.where ?? tab.where ?? "");
  const [order, setOrder] = useState<DBSort[]>(() => (saved ? saved.order ?? [] : tabSort(tab.sort)));
  // What the rows are ordered by, as one key: the columns and their directions.
  const orderKey = order.map((t) => t.col + (t.desc ? "-" : "+")).join(",");
  const [offset, setOffset] = useState(saved?.offset ?? 0);
  const [limit, setLimit] = useState(saved?.limit ?? tab.limit ?? 200);
  const [ver, setVer] = useState(0);
  const [res, setRes] = useState<DBResult | undefined>(saved?.res);
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [total, setTotal] = useState<number | undefined>(saved?.total);
  const [edits, setEdits] = useState<Record<number, Record<string, DBValue>>>(saved?.edits ?? {});
  const [deleted, setDeleted] = useState<number[]>(saved?.deleted ?? []);
  const [added, setAdded] = useState<Record<string, DBValue>[]>(saved?.added ?? []);
  const [pinRows, setPinRows] = useState<number[]>(saved?.pinRows ?? []); // rows of the page pinned under the header, kept in view when scrolling down
  // Restored: the first load (rows, count) is what was on screen — no need to read it again.
  const skip = useRef({ rows: !!saved?.res, count: saved?.total !== undefined });
  useEffect(() => { tableViews.set(tab.id, { whereText, where, order, offset, limit, res, total, edits, deleted, added, pinRows }); });
  // The applied filter, sort and page size go with the tab, so they're kept when the app opens again.
  useEffect(() => {
    const t = useDB.getState().tabs.find((x) => x.id === tab.id);
    if (!t || ((t.where ?? "") === where && sameSort(t.sort, order) && (t.limit ?? 200) === limit)) return;
    useDB.getState().patchTab(tab.id, { where: where || undefined, sort: order.length ? order : undefined, limit: limit === 200 ? undefined : limit });
  }, [where, orderKey, limit]); // eslint-disable-line react-hooks/exhaustive-deps
  const [sel, setSel] = useState<string[]>([]); // the rows picked: "r3" a row on the page, "n0" a new row
  const [selecting, setSelecting] = useState(false);
  const multi = selecting || sel.length > 1;
  const [colSel, setColSel] = useState<{ c: string; rows: string[] }>(); // cells dragged down one column: ⌘C copies that column's values
  const [picking, setPicking] = useState(false); // a drag across cells: no text selection meanwhile
  const [cell, setCell] = useState<{ r: string; c: string }>();
  const [saving, setSaving] = useState(false);
  const [builder, setBuilder] = useState(false);
  const [values, setValues] = useState<string>(); // the column whose values are listed to filter by
  const [whereOpen, setWhereOpen] = useState(() => whereText.includes("\n")); // the WHERE box on several lines
  const [rulesOpen, setRulesOpen] = useState(false);
  const [configOpen, setConfigOpen] = useState(false);
  const [recOpen, setRecOpen] = useState(false); // the picked row's fields beside the grid (View)
  const [json, setJson] = useState<JsonSource & { page: DBResult }>(); // the page as it was when the JSON Playground opened over the grid
  const grants = useMyGrants();
  const docs = conn.driver === "mongodb" && !tab.grid; // MongoDB: the documents whole (Compass' Documents), or the grid
  const rules = useDB((d) => d.colRules);
  const dbConfig = useDB((d) => d.config);
  const grid = useMemo(() => dbGridConfig(dbConfig), [dbConfig]);
  const wrap = useRef<HTMLDivElement>(null);
  const req: DBRowsReq = { database: tab.database, schema: tab.schema!, table: tab.table!, where, sorts: order.length ? order : undefined, offset, limit, docs: docs || undefined };
  const dirty = Object.keys(edits).length + deleted.length + added.length;
  useEffect(() => {
    if (skip.current.rows) { skip.current.rows = false; return; }
    const ac = new AbortController();
    setBusy(true); setErr(undefined);
    api.dbRows(tab.conn, req, ac.signal)
      .then((r) => { wrap.current?.scrollTo({ top: 0 }); setRes(r); setEdits({}); setDeleted([]); setAdded([]); setPinRows([]); setCell(undefined); setSel([]); setSelecting(false); setColSel(undefined); }, (e) => { if (!isCancelled(e)) setErr(errMsg(e)); })
      .finally(() => { if (!ac.signal.aborted) setBusy(false); });
    return () => ac.abort();
  }, [ver, where, orderKey, offset, limit, docs]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (skip.current.count) { skip.current.count = false; return; }
    const ac = new AbortController();
    setTotal(undefined);
    api.dbCount(tab.conn, req, ac.signal).then((n) => { if (!ac.signal.aborted) setTotal(n); }, () => undefined);
    return () => ac.abort();
  }, [ver, where]); // eslint-disable-line react-hooks/exhaustive-deps
  /** Paging, sorting or filtering would drop unsaved changes: say so instead. */
  const guard = (fn: () => void) => () => { if (dirty) { useApp.getState().fail("Save or discard your changes first."); return; } fn(); };
  const cols = res?.columns.map((c) => c.name) ?? [];
  const rowKeys = [...added.map((_, i) => "n" + i).reverse(), ...(res?.rows.map((_, i) => "r" + i) ?? [])];
  const selSet = new Set(sel);
  const allPicked = rowKeys.length > 0 && rowKeys.every((r) => selSet.has(r));
  const toggleRow = (r: string) => {
    setColSel(undefined);
    setSel((s) => s.includes(r) ? s.filter((x) => x !== r) : [...s, r]);
  };
  const allCols = cols.length ? cols : info.columns.map((c) => c.name);
  // The column rules (Columns › Column rules): where columns go and which are hidden until picked; tab.raw: the table's own order.
  const colKey = allCols.join("\u0000");
  const ruleSet = useMemo(() => applyColRules(allCols, rules), [colKey, rules]); // eslint-disable-line react-hooks/exhaustive-deps
  const ruled = tab.raw ? { order: allCols, hide: [] as string[], blur: [] as string[], pin: [] as string[], why: {} as Record<string, ColRule> } : ruleSet;
  const moved = Object.values(ruleSet.why).filter((r) => r.place === "pin" || r.place === "first" || r.place === "last").length;
  const hidden = tab.hidden ?? ruled.hide;
  // Blurred columns (for screenshots and presenting) stay blurred in the table's own order too; seen: the columns (eye in the header) and cells (a click) shown anyway.
  const blurred = tab.blurred ?? ruleSet.blur;
  const [seen, setSeen] = useState<{ cols: string[]; cells: string[] }>({ cols: [], cells: [] });
  useEffect(() => setSeen((s) => (s.cells.length ? { ...s, cells: [] } : s)), [res]); // a cell is a row of the page: another page, other rows
  const masked = (r: string, c: string) => blurred.includes(c) && !seen.cols.includes(c) && !seen.cells.includes(r + "\u0000" + c);
  const toggleBlur = (c: string) => useDB.getState().patchTab(tab.id, { blurred: blurred.includes(c) ? blurred.filter((x) => x !== c) : [...blurred, c] });
  const toggleSeen = (c: string) => setSeen((s) => (s.cols.includes(c) ? { cols: s.cols.filter((x) => x !== c), cells: s.cells.filter((k) => !k.endsWith("\u0000" + c)) } : { ...s, cols: [...s.cols, c] }));
  // Pinned: what the column rules pin (unless unpinned in this tab), then the columns pinned by hand.
  const rulePins = ruled.pin.filter((c) => !tab.unpinned?.includes(c));
  const pinnedAll = [...rulePins, ...(tab.pinned ?? []).filter((c) => !rulePins.includes(c))];
  const pinCols = pinnedAll.filter((c) => ruled.order.includes(c) && !hidden.includes(c)); // pinned columns on screen: first, in the order pinned
  const shown = [...pinCols, ...ruled.order.filter((c) => !hidden.includes(c) && !pinCols.includes(c))]; // the columns on screen, in order
  const togglePin = (c: string) => {
    const on = pinnedAll.includes(c), byRule = ruled.pin.includes(c);
    const own = (tab.pinned ?? []).filter((x) => x !== c), off = (tab.unpinned ?? []).filter((x) => x !== c);
    if (!on && !byRule) own.push(c);
    if (on && byRule) off.push(c);
    useDB.getState().patchTab(tab.id, { pinned: own.length ? own : undefined, unpinned: off.length ? off : undefined });
  };
  // JSON: the page's rows with the columns on screen, in their order; its query is kept per table (the statement is the table, not the page).
  const openJson = guard(() => {
    if (!res) return;
    setJson({
      r: {
        ...res,
        statement: `-- table ${tab.database ?? ""}.${tab.schema}.${tab.table}`,
        columns: shown.map((c) => res.columns[cols.indexOf(c)] ?? { name: c, type: typeOf(c) }),
        rows: res.rows.map((row) => shown.map((c) => row[cols.indexOf(c)] ?? null)),
        more: offset > 0 || !!res.more || (total ?? 0) > res.rows.length,
      },
      order: res.rows.map((_, i) => i),
      // Blurred columns not shown with the eye go in as dots, never their values.
      hidden: shown.map((c) => blurred.includes(c) && !seen.cols.includes(c)),
      keys: keyCols,
      locked: shown.filter((c) => !canEdit(c) || !info.columns.some((x) => x.name === c)),
      page: res,
    });
  });
  // Apply to grid (US-P7.1.2): edits go by row of the page, so never to rows read again since the JSON opened.
  const noApply = system ? "Can't apply to the grid: this is one of the server's own tables, its rows are read only here." : info.type === "foreign" ? "Can't apply to the grid: this is a foreign table, its rows are read only here." : applyWhyNot({
    driver: conn.driver, kind: info.kind, keys: keyCols,
    write: grants === null ? !conn.readOnly : granted(grants, "write", conn.id, tab.database || conn.database),
  }) ?? (busy ? "Can't apply to the grid while it reads its rows." : json?.page !== res ? "Can't apply to the grid: its rows were read again. Close and open the JSON again." : undefined);
  // Share (spec P4): the picked saved rows as a snapshot (columns on screen, blurred ones as dots; unsaved edits and new rows aren't shared),
  // or this view (filter, sort, page) as a live ref link.
  const share = useShare(isWebRuntime() && conn.driver !== "mongodb" ? tab.conn : undefined, tab.database);
  const savedPicked = sel.filter((s) => s.startsWith("r")).map((s) => +s.slice(1)).sort((a, b) => a - b);
  const openShare = () => {
    if (!res) return;
    const colBlur = (c: string) => blurred.includes(c) && !seen.cols.includes(c);
    const q = quoter(conn.driver);
    const sql = `SELECT * FROM ${qualified(conn.driver, tab.schema!, tab.table!)}${where.trim() ? ` WHERE ${where}` : ""}`
      + (order.length ? ` ORDER BY ${order.map((o) => q(o.col) + (o.desc ? " DESC" : "")).join(", ")}` : "")
      + ` LIMIT ${limit}${offset ? ` OFFSET ${offset}` : ""}`;
    share.open({
      picked: savedPicked.length,
      columns: shown,
      snapshot: () => snapshotOf(shown.map((c) => ({ name: c, type: typeOf(c) })), res.rows.map((row) => shown.map((c) => row[cols.indexOf(c)] ?? null)), savedPicked, (j) => colBlur(shown[j])),
      sql,
      masked: () => shown.filter(colBlur),
    });
  };
  const widthReset = useMemo(() => `${colKey}\u0001${grid.fontSize}\u0001${grid.maxColWidth}`, [colKey, grid.fontSize, grid.maxColWidth]);
  const cw = useColWidths(widthReset, (n, max) => guessWidth(n, typeOf(n), res ? res.rows.slice(0, 80).map((x) => cellText(x[cols.indexOf(n)] ?? null)) : [], max ?? grid.maxColWidth, grid.fontSize));
  // Pinned columns stick after the row numbers when the grid scrolls sideways: each one's left edge.
  const pinLeft = new Map<string, number>();
  pinCols.reduce((x, c) => { pinLeft.set(c, x); return x + cw.width(c); }, multi ? 84 : 56);
  const lastPin = pinCols[pinCols.length - 1];
  const orig = (i: number, c: string): DBValue => res!.rows[i][cols.indexOf(c)];
  const valueAt = (i: number, c: string): DBValue => (edits[i] && c in edits[i] ? edits[i][c] : orig(i, c));
  // ClickHouse can't UPDATE a key column: a saved row's key stays as it is (a new row still sets it).
  // ClickHouse: aggregate states (shown as their value) can't be written as a plain value.
  const canEdit = (c: string, r?: string) => editable && !BINARY.test(typeOf(c)) && !/^AggregateFunction\(/.test(typeOf(c)) && !(conn.driver === "clickhouse" && r?.startsWith("r") && keyCols.includes(c));
  const setValue = (r: string, c: string, v: DBValue) => {
    if (r.startsWith("n")) { const j = +r.slice(1); setAdded((a) => a.map((x, k) => (k === j ? { ...x, [c]: v } : x))); return; }
    const i = +r.slice(1);
    setEdits((ed) => {
      const row = { ...(ed[i] ?? {}) };
      if (v === orig(i, c)) delete row[c]; else row[c] = v;
      const next = { ...ed };
      if (Object.keys(row).length) next[i] = row; else delete next[i];
      return next;
    });
  };
  // A row is found by its primary key — or by all its values when the table has none.
  const keyOf = (i: number) => {
    // ClickHouse's primary key doesn't make rows unique: there a row is always found by all its values.
    const use = keyCols.length && conn.driver !== "clickhouse" ? keyCols : cols.filter((c) => !BINARY.test(typeOf(c)) && !COMPLEX.test(typeOf(c)));
    return Object.fromEntries(use.map((c) => [c, orig(i, c)]));
  };
  /** Marks rows to delete (all marked already: keeps them again); new rows just go. */
  const deleteRows = (list: string[]) => {
    const ns = list.filter((r) => r.startsWith("n")).map((r) => +r.slice(1));
    const rs = list.filter((r) => r.startsWith("r")).map((r) => +r.slice(1));
    if (ns.length) { setAdded((a) => a.filter((_, k) => !ns.includes(k))); setCell(undefined); }
    if (rs.length) setDeleted((d) => (rs.every((i) => d.includes(i)) ? d.filter((i) => !rs.includes(i)) : [...new Set([...d, ...rs])]));
    setSel(rs.map((i) => "r" + i));
  };
  /** Copies rows as new rows (saved with Save): auto-numbered and binary columns are left to the database, MongoDB's _id too. */
  const duplicateRows = (list: string[]) => {
    const skip = (c: string) => !!info.columns.find((x) => x.name === c)?.autoInc || BINARY.test(typeOf(c)) || (conn.driver === "mongodb" && c === "_id");
    const copies = list.map((r) => {
      const src: Record<string, DBValue | undefined> = r.startsWith("n") ? added[+r.slice(1)] ?? {} : Object.fromEntries(cols.map((c) => [c, valueAt(+r.slice(1), c)]));
      return Object.fromEntries(Object.entries(src).filter(([c, v]) => v !== undefined && !skip(c))) as Record<string, DBValue>;
    });
    if (!copies.length) return;
    const at = added.length;
    setAdded((a) => [...a, ...copies]);
    setSel(copies.map((_, k) => "n" + (at + k)));
    // A key the database doesn't number: the copy needs a new one — its cell opens.
    const k = keyCols.find((c) => !skip(c) && shown.includes(c));
    if (k && copies.length === 1) setCell({ r: "n" + at, c: k });
    wrap.current?.scrollTo({ top: 0 });
  };
  /** A click on a row number: picks the row; ⌘ adds or removes it, ⇧ picks the rows between. */
  const pickRow = (r: string, e: React.MouseEvent) => {
    setColSel(undefined);
    if (e.metaKey || e.ctrlKey || e.shiftKey) setSelecting(true);
    if (e.metaKey || e.ctrlKey || (multi && !e.shiftKey)) { setSel((s) => (s.includes(r) ? s.filter((x) => x !== r) : [...s, r])); return; }
    const last = sel[sel.length - 1];
    if (e.shiftKey && last?.startsWith("r") && r.startsWith("r")) {
      const a = +last.slice(1), b = +r.slice(1);
      const range = Array.from({ length: Math.abs(b - a) + 1 }, (_, k) => "r" + (Math.min(a, b) + k));
      setSel((s) => [...new Set([...s, ...range])]);
      return;
    }
    setSel((s) => (s.length === 1 && s[0] === r ? [] : [r]));
  };
  /** The rows from a to b as the grid shows them (new rows on top, newest first). */
  const between = (a: string, b: string) => {
    const keys = [...added.map((_, j) => "n" + j).reverse(), ...(res ? res.rows.map((_, i) => "r" + i) : [])];
    const i = keys.indexOf(a), j = keys.indexOf(b);
    return i < 0 || j < 0 ? [b] : keys.slice(Math.min(i, j), Math.max(i, j) + 1);
  };
  // A drag from a cell: down its column picks that column's cells (to copy them), across columns picks the rows.
  const cellDrag = useRef<{ r: string; c: string; moved: boolean }>(undefined);
  const dragStart = (r: string, c: string, e: React.MouseEvent) => {
    if (multi || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) return;
    cellDrag.current = { r, c, moved: false };
    const up = () => {
      window.removeEventListener("mouseup", up);
      if (cellDrag.current?.moved) window.getSelection()?.removeAllRanges(); // what the drag selected as text isn't what's picked
      setPicking(false);
      setTimeout(() => { cellDrag.current = undefined; }); // after the click that may follow, so a drag isn't taken for a click
    };
    window.addEventListener("mouseup", up);
  };
  const dragOver = (r: string, c: string) => {
    const d = cellDrag.current;
    if (!d || (!d.moved && r === d.r && c === d.c)) return;
    if (!d.moved) { d.moved = true; setPicking(true); setCell(undefined); }
    window.getSelection()?.removeAllRanges();
    if (c === d.c) { setColSel({ c, rows: between(d.r, r) }); setSel([]); }
    else { setColSel(undefined); setSel(between(d.r, r)); }
  };
  /** ⌘C on the grid: the column's picked values one per line, else the picked rows tab-separated; false: nothing picked. */
  const copyRef = useRef<() => { text: string; what: string } | undefined>(() => undefined);
  copyRef.current = () => {
    const at = (r: string, c: string) => { const v = r.startsWith("n") ? added[+r.slice(1)]?.[c] : valueAt(+r.slice(1), c); return v === undefined ? "" : cellText(v); };
    if (colSel) return { text: colSel.rows.map((r) => at(r, colSel.c)).join("\n"), what: colSel.rows.length === 1 ? "the value" : `${colSel.rows.length} values` };
    if (sel.length && res) return { text: sel.map((r) => shown.map((c) => at(r, c)).join("\t")).join("\n"), what: sel.length === 1 ? "the row" : `${sel.length} rows` };
    return undefined;
  };
  /** The row as it was (binary columns left out): what undoing the save puts back. */
  const oldOf = (i: number) => Object.fromEntries(cols.filter((c) => !BINARY.test(typeOf(c))).map((c) => [c, orig(i, c)]));
  const save = async () => {
    const list: DBEdit[] = [
      ...deleted.map((i) => ({ op: "delete" as const, key: keyOf(i), old: oldOf(i) })),
      ...Object.entries(edits).filter(([i]) => !deleted.includes(+i)).map(([i, values]) => ({ op: "update" as const, key: keyOf(+i), values, old: oldOf(+i) })),
      ...added.map((values) => ({ op: "insert" as const, values })),
    ];
    const q = { database: tab.database, schema: tab.schema!, table: tab.table!, edits: list };
    setSaving(true);
    try {
      // What saving runs, shown first: the statements as they'll go, and what to know (no primary key, no transaction).
      const plan = await api.dbPlanEdits(tab.conn, q);
      const n: Record<DBEdit["op"], number> = { update: 0, insert: 0, delete: 0 };
      for (const x of list) n[x.op]++;
      const what = [n.update && `${n.update} changed`, n.insert && `${n.insert} added`, n.delete && `${n.delete} deleted`].filter(Boolean).join(", ");
      const txn = conn.driver !== "clickhouse" && conn.driver !== "mongodb";
      const code = plan.statements.slice(0, 20).map((s) => s.text || s.sql);
      if (plan.statements.length > 20) code.push(`… and ${plan.statements.length - 20} more`);
      const ok = await useApp.getState().confirm({
        title: conn.prod ? `Save to ${conn.name} — a production database?` : `Save ${list.length} change${list.length === 1 ? "" : "s"}?`,
        body: [`Rows: ${what}.${txn ? " In one transaction — when one change fails, nothing is saved." : ""}`, ...(plan.warnings ?? []),
          ...(txn ? [plan.rollbackComplete ? "History keeps the SQL that undoes it." : "Some changes can't be undone from History (a new row numbered by the database)."] : [])],
        code, ok: "Save", danger: !!conn.prod || n.delete > 0,
      });
      if (!ok) return;
      const done = await api.dbApply(tab.conn, q).finally(() => void useDB.getState().loadHistory()); // the save is in the history, whichever way it went
      useApp.getState().notify(`Saved — ${done} row${done === 1 ? "" : "s"} changed`);
      setVer((v) => v + 1);
    } catch (e) { useApp.getState().fail(e); } finally { setSaving(false); }
  };
  const discard = () => { setEdits({}); setDeleted([]); setAdded([]); setCell(undefined); };
  /** A new row goes on top of the grid (not after the page's rows), scrolled to and with its first editable column open. */
  const addRow = () => {
    const r = "n" + added.length;
    setAdded((a) => [...a, {}]);
    setSel([r]);
    const first = shown.find((c) => canEdit(c) && !info.columns.find((x) => x.name === c)?.autoInc);
    if (first) setCell({ r, c: first });
    wrap.current?.scrollTo({ top: 0 });
  };
  /** A click adds the column to the sort (ascending) or turns its direction; ⇧-click sorts by it alone; the menu replaces, removes or clears. */
  const sortBy = (c: string, desc?: boolean, only = false) => guard(() => {
    setOffset(0);
    setOrder((o) => {
      const at = o.findIndex((t) => t.col === c);
      if (desc !== undefined) {
        if (only) return [{ col: c, desc }];
        return at < 0 ? [...o, { col: c, desc }] : o.map((t, i) => (i === at ? { col: c, desc } : t));
      }
      if (only) return [{ col: c, desc: at >= 0 && o.length === 1 ? !o[at].desc : false }];
      if (at < 0) return [...o, { col: c, desc: false }];
      return o.map((t, i) => (i === at ? { col: c, desc: !t.desc } : t));
    });
  })();
  const headMenu = (e: React.MouseEvent, c: string) => {
    e.preventDefault();
    openMenu(e.clientX, e.clientY, [
      { label: "Sort only by this column — ascending", icon: "chevU", run: () => sortBy(c, false, true) },
      { label: "Sort only by this column — descending", icon: "chevD", run: () => sortBy(c, true, true) },
      ...(order.some((t) => t.col === c) ? [{ label: "Remove from the sort", run: () => guard(() => { setOffset(0); setOrder((o) => o.filter((t) => t.col !== c)); })() }] : []),
      ...(order.length ? [{ label: order.length > 1 ? "Clear the sort" : "Clear sort", run: () => guard(() => { setOffset(0); setOrder([]); })() }] : []),
      "-",
      ...(conn.driver !== "mongodb" && !BINARY.test(typeOf(c)) && !COMPLEX.test(typeOf(c)) ? [{ label: "Filter by its values…", icon: "filter", title: "The column's values with their counts — keep or leave out the ones you pick", run: () => guard(() => setValues(c))() }] : []),
      { label: "Fit the column", run: () => cw.fit(c) },
      { label: pinnedAll.includes(c) ? "Unpin the column" : "Pin the column", icon: "pin", title: "A pinned column comes first and stays in view when the grid scrolls sideways", run: () => togglePin(c) },
      { label: blurred.includes(c) ? "Stop blurring the values" : "Blur the values", icon: blurred.includes(c) ? "eye" : "eyeOff", title: "Blurred until viewed — for screenshots and presenting", run: () => toggleBlur(c) },
      { label: "Copy the column's name", icon: "copy", run: () => void copyText(c, "the name") },
    ]);
  };
  const q = quoter(conn.driver);
  const applyWhere = (w: string) => guard(() => { setWhereText(w); setOffset(0); setWhere(w); setVer((v) => v + 1); })();
  const sug = useColSuggest(allCols.map((name) => ({ name, type: typeOf(name) })), conn.driver, whereText, setWhereText);
  /** The filter, sort, page size and columns on screen as a query tab, to go on from there. */
  const asQuery = () => {
    const full = qualified(conn.driver, tab.schema!, tab.table!);
    const pick = hidden.length && !docs ? shown : undefined;
    const mongoSort = order.length ? `.sort({ ${order.map((t) => `${JSON.stringify(t.col)}: ${t.desc ? -1 : 1}`).join(", ")} })` : "";
    const sql = conn.driver === "mongodb"
      ? `use ${tab.schema}\n${full}.find(${where || "{}"}${pick ? `, { ${pick.map((c) => `${JSON.stringify(c)}: 1`).join(", ")} }` : ""})${mongoSort}.limit(${limit})`
      : `SELECT ${pick ? pick.map(q).join(", ") : "*"}\nFROM ${full}${where ? `\nWHERE ${where}` : ""}${order.length ? `\nORDER BY ${order.map((t) => `${q(t.col)} ${t.desc ? "DESC" : "ASC"}`).join(", ")}` : ""}\nLIMIT ${limit};`;
    useDB.getState().openQuery(tab.conn, sql, tab.table, tab.database);
  };
  const cellMenu = (e: React.MouseEvent, r: string, c: string, v: DBValue) => {
    e.preventDefault();
    const target = sel.includes(r) ? sel : [r]; // the picked rows, or this one
    setSel(target);
    const i = r.startsWith("r") ? +r.slice(1) : -1;
    const gone = i >= 0 && deleted.includes(i);
    const items: MenuEntry[] = [
      { label: multi ? "Done selecting" : "Select many", icon: multi ? "check" : "square", run: () => { setSelecting(!multi); setColSel(undefined); if (multi) setSel([]); } },
      "-",
      { label: "Copy value", icon: "copy", run: () => void copyText(cellText(v), "the value") },
    ];
    if (colSel && colSel.c === c && colSel.rows.length > 1 && colSel.rows.includes(r)) items.unshift({ label: `Copy ${colSel.rows.length} values of ${c}`, icon: "copy", run: () => { const p = copyRef.current(); if (p) void copyText(p.text, p.what); } });
    const pinTarget = target.filter((x) => x.startsWith("r")).map((x) => +x.slice(1));
    if (pinTarget.length) {
      const allPinned = pinTarget.every((k) => pinRows.includes(k)), n = pinTarget.length;
      items.push({ label: allPinned ? (n > 1 ? `Unpin ${n} rows` : "Unpin the row") : (n > 1 ? `Pin ${n} rows on top` : "Pin the row on top"), icon: "pin", title: "A pinned row stays under the header when the grid scrolls down",
        run: () => setPinRows((p) => (allPinned ? p.filter((k) => !pinTarget.includes(k)) : [...p, ...pinTarget.filter((k) => !p.includes(k))])) });
    }
    if (i >= 0) {
      items.push({ label: "Copy row as JSON", icon: "copy", run: () => void copyText(JSON.stringify(Object.fromEntries(cols.map((x) => [x, valueAt(i, x)])), null, 2), "the row") });
      items.push({ label: `Filter: ${c} = this value`, icon: "filter", run: () => applyWhere(conn.driver === "mongodb" ? `{ ${JSON.stringify(c)}: ${mongoLit(v)} }` : v === null ? `${q(c)} IS NULL` : `${q(c)} = ${typeof v === "number" ? v : sqlString(String(v))}`) });
    }
    if (canEdit(c, r) && !gone) {
      items.push("-", { label: "Edit", icon: "edit", run: () => setCell({ r, c }) });
      // Always offered: a column that can't take NULL says so when Save runs — more telling than a missing item.
      const colNotNull = info.columns.find((x) => x.name === c)?.nullable === false;
      items.push({ label: "Set NULL", icon: "circle", title: colNotNull ? "The column is NOT NULL — Save will refuse it" : "Write NULL into this column", run: () => setValue(r, c, null) });
      // A new row's value can go again: the column is left out of the INSERT, so the database fills it (its default, an auto-generated id…).
      const j = r.startsWith("n") ? +r.slice(1) : -1;
      if (j >= 0 && added[j]?.[c] !== undefined) {
        items.push({ label: "Set DEFAULT", title: "Leave it out of the INSERT — the database fills it (its default, an auto-generated id…)",
          run: () => setAdded((a) => a.map((x, k) => (k === j ? Object.fromEntries(Object.entries(x).filter(([n]) => n !== c)) : x))) });
      }
    }
    if (editable) {
      const n = target.length;
      items.push("-", { label: n > 1 ? `Duplicate ${n} rows as new` : "Duplicate as a new row", icon: "copy", title: "Copies to insert — saved with Save", run: () => duplicateRows(target) },
        { label: gone ? (n > 1 ? `Keep ${n} rows` : "Keep this row") : n > 1 ? `Delete ${n} rows` : "Delete row", icon: "trash", danger: !gone, run: () => deleteRows(target) });
    }
    openMenu(e.clientX, e.clientY, items);
  };
  const exportMenu = (e: React.MouseEvent<HTMLButtonElement>) => {
    const b = e.currentTarget.getBoundingClientRect();
    const full = qualified(conn.driver, tab.schema!, tab.table!);
    // The Documents view's page is whole documents, not rows: only the whole collection exports from there.
    const page: MenuEntry[] = docs ? [] : [
      { label: "This page as CSV…", run: () => { if (res) void saveExport(`${tab.table}.csv`, toCSV(res)); } },
      { label: "This page as JSON…", run: () => { if (res) void saveExport(`${tab.table}.json`, toJSON(res)); } },
      { label: "This page as INSERT statements…", run: () => { if (res) void saveExport(`${tab.table}.sql`, toInserts(conn.driver, full, res)); } },
      "-",
    ];
    openMenu(b.left, b.bottom + 4, [
      ...page,
      ...exportItems((f) => `The whole table${where ? " (filtered)" : ""} as ${f}…`,
        (fmt) => void exportRows(tab.conn, tab.table!, fmt, { database: tab.database, schema: tab.schema!, table: tab.table!, where, sorts: order.length ? order : undefined }), conn.driver === "mongodb"),
    ]);
  };
  const colPicked = colSel ? new Set(colSel.rows) : undefined;
  const row = (r: string, value: (c: string) => DBValue | undefined, changed: (c: string) => boolean, gone: boolean) => shown.map((c) => (
    <GridCell key={c} v={value(c)} type={typeOf(c)} changed={changed(c)} sorted={order.some((t) => t.col === c)} picked={colSel?.c === c && !!colPicked?.has(r)} editing={cell?.r === r && cell.c === c} masked={masked(r, c)} pin={pinLeft.get(c)} pinEnd={c === lastPin}
      onEdit={canEdit(c, r) && !gone && !multi ? () => setCell({ r, c }) : undefined} onClick={(e) => {
        if (cellDrag.current?.moved) return;
        if (multi || e.metaKey || e.ctrlKey || e.shiftKey) { pickRow(r, e); return; }
        if (masked(r, c)) setSeen((s) => ({ ...s, cells: [...s.cells, r + "\u0000" + c] }));
        setSel([r]); setColSel(undefined);
      }} onMenu={(e) => cellMenu(e, r, c, value(c) ?? null)}
      onDown={(e) => dragStart(r, c, e)} onOver={() => dragOver(r, c)}
      onDone={(v) => { if (v !== undefined) setValue(r, c, v); setCell(undefined); }} />
  ));
  // The row the View panel shows: the last one picked.
  const focus = sel[sel.length - 1];
  const recRow = focus && (focus.startsWith("n") ? !!added[+focus.slice(1)] : !!res?.rows[+focus.slice(1)]) ? focus : undefined;
  const recFields = recRow && recOpen ? ruled.order.map((c) => ({ name: c, type: typeOf(c), v: recRow.startsWith("n") ? added[+recRow.slice(1)][c] : valueAt(+recRow.slice(1), c), masked: masked(recRow, c) })) : [];
  const allGone = sel.length > 0 && sel.every((r) => r.startsWith("r") && deleted.includes(+r.slice(1)));
  /** n blank rows on top, picked (saved with Save). */
  const addBlank = (n: number) => {
    const at = added.length;
    setAdded((a) => [...a, ...Array.from({ length: n }, () => ({}))]);
    setSel(Array.from({ length: n }, (_, k) => "n" + (at + k)));
    wrap.current?.scrollTo({ top: 0 });
  };
  /** The clipboard's rows as new rows: tab-separated (as a grid or a sheet copies them); a first line of column names maps them, else the columns on screen in order. */
  const pasteRows = async () => {
    let text: string;
    try { text = await navigator.clipboard.readText(); } catch (e) { useApp.getState().fail(e); return; }
    const cells = text.replace(/\r\n?/g, "\n").split("\n").filter((l) => l.trim()).map((l) => l.split("\t"));
    const head = cells.length && cells[0].every((c) => allCols.includes(c.trim())) ? cells.shift()!.map((c) => c.trim()) : shown;
    const skip = (c: string) => !canEdit(c) || !!info.columns.find((x) => x.name === c)?.autoInc;
    const rows = cells.map((r) => Object.fromEntries(head.flatMap((c, j) => (j < r.length && !skip(c) ? [[c, r[j] === "NULL" ? null : r[j]]] : []))) as Record<string, DBValue>);
    if (!rows.length) { useApp.getState().fail("The clipboard has no rows — copy them tab-separated, as a grid copies them."); return; }
    const at = added.length;
    setAdded((a) => [...a, ...rows]);
    setSel(rows.map((_, k) => "n" + (at + k)));
    wrap.current?.scrollTo({ top: 0 });
    useApp.getState().notify(`Added ${rows.length} row${rows.length === 1 ? "" : "s"} from the clipboard — saved with Save`);
  };
  const addMenu = (e: React.MouseEvent<HTMLButtonElement>) => {
    const b = e.currentTarget.getBoundingClientRect();
    openMenu(b.left, b.bottom + 4, [
      { label: "Add a row", icon: "plus", run: addRow },
      { label: "Add several rows…", icon: "rows", run: () => void askText(b.left, b.bottom + 4, "How many rows to add?", "10").then((t) => { const n = Math.min(500, Math.floor(Number(t))); if (n > 0) addBlank(n); }) },
      { label: "Paste rows from the clipboard", icon: "clipboard", title: "Tab-separated, as a grid copies them — a first line of column names maps them", run: () => void pasteRows() },
    ]);
  };
  // ⌘R reads the rows again, as in dbx — with unsaved changes it says so instead.
  const refreshRef = useRef(() => {});
  refreshRef.current = guard(() => setVer((v) => v + 1));
  const onScreen = useDB((d) => d.active === tab.id);
  useEffect(() => {
    if (!onScreen) return;
    // ⌘C with no text selected and outside a field: what is picked in the grid.
    const forGrid = (e: Event) => !document.querySelector(".overlay") && !(e.target as HTMLElement | null)?.closest?.("input, textarea, [contenteditable]") && !window.getSelection()?.toString();
    // The app's Edit › Copy (macOS) takes ⌘C itself and sends a copy event, not the key.
    const copy = (e: ClipboardEvent) => {
      if (!e.clipboardData || !forGrid(e)) return;
      const p = copyRef.current();
      if (!p) return;
      e.preventDefault();
      e.clipboardData.setData("text/plain", p.text);
      useApp.getState().notify(`Copied ${p.what}`);
    };
    window.addEventListener("copy", copy);
    const key = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "c") {
        if (!forGrid(e)) return;
        const p = copyRef.current();
        if (p) { e.preventDefault(); void copyText(p.text, p.what); }
        return;
      }
      if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey || e.key.toLowerCase() !== "r" || document.querySelector(".overlay")) return;
      e.preventDefault();
      refreshRef.current();
    };
    window.addEventListener("keydown", key);
    return () => { window.removeEventListener("keydown", key); window.removeEventListener("copy", copy); };
  }, [onScreen]);
  const [gridView, setGridView] = useState({ top: 0, h: 0 });
  const [gridRowH, setGridRowH] = useState(grid.rowHeight);
  useEffect(() => setGridRowH(grid.rowHeight), [grid.rowHeight]);
  useLayoutEffect(() => {
    if (docs || !res) return;
    const el = wrap.current;
    if (!el) return;
    let raf = 0;
    const read = () => {
      raf = 0;
      const next = { top: el.scrollTop, h: el.clientHeight };
      setGridView((v) => (v.top === next.top && v.h === next.h ? v : next));
      const sample = el.querySelector<HTMLTableRowElement>("tbody tr[data-row-h]");
      const h = sample ? Math.round(sample.getBoundingClientRect().height) : 0;
      if (h > 0) setGridRowH((v) => (v === h ? v : h));
    };
    const schedule = () => { if (!raf) raf = requestAnimationFrame(read); };
    read();
    el.addEventListener("scroll", schedule, { passive: true });
    const ro = new ResizeObserver(schedule);
    ro.observe(el);
    return () => { if (raf) cancelAnimationFrame(raf); el.removeEventListener("scroll", schedule); ro.disconnect(); };
  }, [docs, res, shown.length, added.length]);
  const virtual = useMemo(() => {
    if (!res || docs) return { start: 0, end: 0, top: 0, bottom: 0 };
    const addH = added.length * gridRowH;
    const top = Math.max(0, gridView.top - addH);
    const h = gridView.h || 600;
    const start = Math.min(res.rows.length, Math.max(0, Math.floor(top / gridRowH) - GRID_OVERSCAN));
    const end = Math.min(res.rows.length, Math.max(start, Math.ceil((top + h) / gridRowH) + GRID_OVERSCAN));
    return { start, end, top: start * gridRowH, bottom: Math.max(0, (res.rows.length - end) * gridRowH) };
  }, [res, docs, added.length, gridView.top, gridView.h, gridRowH]);
  const visibleRows = res ? res.rows.slice(virtual.start, virtual.end) : [];
  return (
    <>
      <div className="dbx-bar">
        {head}
        {conn.readOnly && <span className="chip sm" title="This connection is read only — saving is refused">read only</span>}
        <span className="spacer" />
        {conn.driver === "mongodb" && <Seg value={docs ? "docs" : "grid"} onChange={(v) => guard(() => { setRes(undefined); setSel([]); useDB.getState().patchTab(tab.id, { grid: v === "grid" || undefined }); })()}
          options={[{ v: "docs", label: "Documents" }, { v: "grid", label: "Table" }]} />}
        {!docs && <PopButton icon="columns" label={hidden.length ? `Columns ${shown.length}/${allCols.length}` : "Columns"} on={hidden.length > 0} title="Pick the columns the grid shows, and the rules that place them">
          {(close) => <Checklist names={ruled.order} picked={hidden.length ? ruled.order.filter((c) => !hidden.includes(c)) : undefined}
            onChange={(next) => useDB.getState().patchTab(tab.id, { hidden: next ? allCols.filter((c) => !next.includes(c)) : [] })}
            extra={<>
              {tab.hidden && ruled.hide.length > 0 && <button className="btn ghost xs" title="Hide what the column rules hide again" onClick={() => useDB.getState().patchTab(tab.id, { hidden: undefined })}>Rules' pick</button>}
              <button className="btn ghost xs" title="Columns placed first or last, or hidden, in every table" onClick={() => { close(); setRulesOpen(true); }}>Column rules…</button>
              <button className="btn ghost xs" title="Text size, spacing, and the grid's font, line, row and column width" onClick={() => { close(); setConfigOpen(true); }}>Display settings…</button>
            </>} />}
        </PopButton>}
        {!docs && moved > 0 && <button className={"btn ghost sm" + (tab.raw ? "" : " on")} onClick={() => useDB.getState().patchTab(tab.id, { raw: !tab.raw || undefined })}
          title={tab.raw ? "The table's own column order — click to apply the column rules again" : `${moved} column${moved === 1 ? " is" : "s are"} placed by the column rules (pinned, ⇤ first, ⇥ last in the header) — click for the table's own order`}>{tab.raw ? "Table order" : `Rules · ${moved} moved`}</button>}
        {!docs && <button className="btn ghost sm" disabled={!res} title="Open this page in the JSON Playground — a tree, text or table; Transform filters, sorts and picks the rows; Apply to grid puts your changes in the grid, and only Save writes them"
          onClick={openJson}><Icon name="code" size={12} />JSON</button>}
        <button className="btn ghost sm" title="Open the filter, sort and columns as a query" onClick={asQuery}><Icon name="code" size={12} />Query</button>
        <button className="btn ghost sm icon" title="Refresh (⌘R)" onClick={guard(() => setVer((v) => v + 1))}><Icon name="refresh" size={12} /></button>
        {editable && !docs && <span className="dbx-splitbtn">
          <button className="btn ghost sm" title="Add a row (saved with Save)" onClick={addRow}><Icon name="plus" size={12} />Row</button>
          <button className="btn ghost sm icon" title="Add several rows, or paste them from the clipboard" onClick={addMenu}><Icon name="chevD" size={10} /></button>
        </span>}
        {editable && !docs && sel.length > 0 && <button className="btn ghost sm" title={allGone ? "Keep the picked rows" : "Delete the picked rows (saved with Save)"} onClick={() => deleteRows(sel)}>
          <Icon name="trash" size={12} />{allGone ? "Keep" : sel.length > 1 ? `Delete ${sel.length} rows` : "Delete row"}
        </button>}
        <button className="btn ghost sm" disabled={!res} title="Export this page or the whole table" onClick={exportMenu}><Icon name="download" size={12} />Export</button>
        {dirty > 0 && <>
          <button className="btn sm" title="Discard the changes — the rows go back to how they were read" onClick={discard}><Icon name="refresh" size={12} />Discard</button>
          <button className="btn primary sm" disabled={saving} title={`Review the SQL, then save ${dirty} change${dirty === 1 ? "" : "s"}`} onClick={() => void save()}>
            <Icon name="check" size={12} />{saving ? "Saving…" : <>Save<span className="dbx-pill">{dirty}</span></>}
          </button>
        </>}
      </div>
      <div className={"dbx-where" + (whereOpen ? " open" : "")}>
        <span className="dbx-where-k">{conn.driver === "mongodb" ? "Filter" : "WHERE"}</span>
        {whereOpen ? (
          <textarea ref={sug.ref} className="input dbx-where-in" autoFocus value={whereText} spellCheck={false} rows={Math.min(12, Math.max(3, whereText.split("\n").length + 1))}
            placeholder="⌘↵ filters · Esc for one line" autoComplete="off" data-own-esc={sug.open ? "" : undefined}
            onChange={(e) => { setWhereText(e.target.value); sug.look(e.target.value, e.target.selectionStart ?? e.target.value.length); }}
            onBlur={sug.close}
            onKeyDown={(e) => {
              if (sug.onKey(e)) return;
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); applyWhere(whereText.trim()); }
              if (e.key === "Escape") { e.stopPropagation(); setWhereOpen(false); }
            }} />
        ) : (
          <input ref={sug.ref} className="input dbx-where-in" value={whereText} spellCheck={false} placeholder="↵ filters · ⌘E for several lines" autoComplete="off" data-own-esc={sug.open ? "" : undefined}
            onChange={(e) => { setWhereText(e.target.value); sug.look(e.target.value, e.target.selectionStart ?? e.target.value.length); }}
            onBlur={sug.close}
            onPaste={(e) => { if (e.clipboardData.getData("text").includes("\n")) setWhereOpen(true); }}
            onKeyDown={(e) => {
              if (sug.onKey(e)) return;
              if (e.key === "Enter") applyWhere(whereText.trim());
              if (e.key === "e" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); setWhereOpen(true); }
            }} />
        )}
        <button className="btn ghost sm icon" title={whereOpen ? "One line (Esc)" : "Several lines, for a long condition (⌘E)"} onClick={() => setWhereOpen(!whereOpen)}><Icon name={whereOpen ? "minimize" : "maximize"} size={12} /></button>
        <button className="btn ghost sm" title={whereOpen ? "Filter (⌘↵)" : "Filter (↵)"} disabled={whereText.trim() === where} onClick={() => applyWhere(whereText.trim())}><Icon name="filter" size={12} /><span className="dbx-where-lbl">Filter</span></button>
        {where && <button className="btn ghost sm" title="Clear the filter" onClick={() => applyWhere("")}><Icon name="x" size={12} /><span className="dbx-where-lbl">Clear</span></button>}
        <button className={"btn ghost sm" + (builder ? " on" : "")} title="Build the filter from conditions" onClick={() => setBuilder(!builder)}><Icon name="rows" size={12} /><span className="dbx-where-lbl">Builder</span></button>
        {sug.list}
      </div>
      {builder && <FilterBuilder conn={conn} info={info} onApply={applyWhere} onClose={() => setBuilder(false)} />}
      {values && <ValuesDialog tab={tab} conn={conn} col={values} where={where} onClose={() => setValues(undefined)}
        onApply={(c) => { setValues(undefined); applyWhere(where ? `(${where}) AND ${c}` : c); }} />}
      {json && <JsonPlayground {...json} source={`Table ${[tab.database, tab.schema, tab.table].filter(Boolean).join(".")}`} more="only this page: the grid's pager moves to the next"
        noApply={noApply} onApply={setEdits} onShare={share.sharable ? (value) => share.open({ json: value }) : undefined} onClose={() => setJson(undefined)} />}
      {rulesOpen && <ColumnRules onClose={() => setRulesOpen(false)} />}
      {configOpen && <DisplaySettingsDialog onClose={() => setConfigOpen(false)} />}
      {!docs && cols.length > 0 && !shown.length && <div className="dbx-hint">Every column is hidden — pick some in Columns.</div>}
      {editable && conn.driver !== "clickhouse" && !keyCols.length && <div className="dbx-hint">This table has no primary key: a row you edit or delete is found by all its values — when two rows are the same, nothing is saved.</div>}
      {busy && res && <div className="dbx-lbar top"><span /></div>}
      {err ? <div className="dbx-pad"><ErrLine err={err} /></div> : !res ? <Loading text={`Loading the ${docs ? "documents" : "rows"} of ${tab.schema}.${tab.table}…`} sub={where ? (conn.driver === "mongodb" ? "Filter " : "WHERE ") + oneLine(where, 70) : `The first ${limit} ${docs ? "documents" : "rows"}`} /> : docs ? (
        <DocList res={res} offset={offset} empty={where ? "No document matches the filter." : "The collection is empty."} onFilter={applyWhere}
          target={editable ? { conn: tab.conn, database: tab.schema!, coll: tab.table! } : undefined} onChanged={() => setVer((v) => v + 1)} />
      ) : (
        <div className="dbx-rview">
        <div className={"dbx-grid-wrap" + (picking ? " picking" : "") + (multi ? " selecting" : "")} ref={wrap}
          onContextMenu={(e) => {
            if (!(e.target as HTMLElement).closest(".rn")) return;
            e.preventDefault();
            openMenu(e.clientX, e.clientY, [
              { label: multi ? "Done selecting" : "Select many", icon: multi ? "check" : "square", disabled: busy || saving, run: () => { setSelecting(!multi); setColSel(undefined); if (multi) setSel([]); } },
              { label: "Select all rows on this page", disabled: !rowKeys.length || busy || saving, run: () => { setSelecting(true); setColSel(undefined); setSel(rowKeys); } },
            ]);
          }}>
          <table className="dbx-grid fixed" style={{ width: (multi ? 84 : 56) + shown.reduce((s, n) => s + cw.width(n), 0) }}>
            <colgroup><col style={{ width: multi ? 84 : 56 }} />{shown.map((n) => <col key={n} style={{ width: cw.width(n) }} />)}<col /></colgroup>
            <thead><tr><th className="rn"><span className="dbx-row-pick">
              <input type="checkbox" aria-label="Select all rows on this page" title="Select all loaded rows on this page, including new rows" checked={allPicked} disabled={!rowKeys.length || busy || saving}
                ref={(el) => { if (el) el.indeterminate = sel.length > 0 && !allPicked; }}
                onChange={(e) => { setColSel(undefined); setSel(e.target.checked ? rowKeys : []); }} />#
            </span></th>{shown.map((name) => {
              const type = typeOf(name) || res.columns.find((x) => x.name === name)?.type || "", rule = ruled.why[name], at = order.findIndex((t) => t.col === name);
              return (
                <th key={name} className={[at >= 0 && "sorted", pinLeft.has(name) && "pin", name === lastPin && "pin-end"].filter(Boolean).join(" ") || undefined} style={pinLeft.has(name) ? { left: pinLeft.get(name) } : undefined} onClick={(e) => sortBy(name, undefined, e.shiftKey)} onContextMenu={(e) => headMenu(e, name)} title={`${name} — ${type} · click adds it to the sort, ⇧-click sorts by it alone, right-click for more${rule && (rule.place === "first" || rule.place === "last") ? `\nPlaced ${rule.place} by the column rule “${rule.pattern}”` : ""}${rule?.place === "pin" && pinLeft.has(name) ? `\nPinned by the column rule “${rule.pattern}”` : ""}`}>
                  <span className="dbx-th">{pinLeft.has(name) && <span className="dbx-ruled" title="Pinned"><Icon name="pin" size={10} /></span>}{rule && (rule.place === "first" || rule.place === "last") && <span className="dbx-ruled">{rule.place === "first" ? "⇤" : "⇥"}</span>}{keyCols.includes(name) && <span className="dbx-key"><Icon name="key" size={10} /></span>}{name}<span className="dbx-type">{type}</span>{at >= 0 && <span className="dbx-sortb">{order.length > 1 ? `${at + 1} ` : ""}{order[at].desc ? "DESC" : "ASC"}</span>}
                    {blurred.includes(name) && <BlurEye seen={seen.cols.includes(name)} onClick={() => toggleSeen(name)} />}</span>
                  <span className="dbx-colrs" role="presentation" title="Drag to resize — double-click to fit" onPointerDown={cw.startResize(name)} onClick={(e) => e.stopPropagation()} onDoubleClick={(e) => { e.stopPropagation(); cw.fit(name); }} />
                </th>
              );
            })}<th className="fill" /></tr>
              {/* Pinned rows: under the header (the thead sticks), in view whatever the scroll. */}
              {pinRows.filter((i) => i < res.rows.length).map((i) => {
                const r = "r" + i, gone = deleted.includes(i);
                return (
                  <tr key={"p" + r} className={"pinned" + (sel.includes(r) ? " sel" : "") + (gone ? " deleted" : "")}>
                    <td className="rn" title="Pinned — right-click a cell to unpin" onClick={(e) => pickRow(r, e)} onDoubleClick={() => { setSel([r]); setRecOpen(true); }}><span className="dbx-row-pick">
                      <input type="checkbox" aria-label={`Select row ${offset + i + 1}`} checked={selSet.has(r)} disabled={busy || saving}
                        onClick={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()} onChange={() => toggleRow(r)} /><span>{offset + i + 1}</span>
                    </span></td>
                    {row(r, (c) => valueAt(i, c), (c) => !!edits[i] && c in edits[i], gone)}
                    <td className="fill" />
                  </tr>
                );
              })}
            </thead>
            <tbody>
              {/* New rows first (newest on top): visible right under the header, whatever the page size. */}
              {added.map((a, j) => {
                const r = "n" + j;
                return (
                  <tr key={r} data-row-h="" className={"added" + (sel.includes(r) ? " sel" : "")}>
                    <td className="rn" onClick={(e) => pickRow(r, e)} onDoubleClick={() => { setSel([r]); setRecOpen(true); }}><span className="dbx-row-pick">
                      <input type="checkbox" aria-label={`Select new row ${j + 1}`} checked={selSet.has(r)} disabled={busy || saving}
                        onClick={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()} onChange={() => toggleRow(r)} /><span>+</span>
                    </span></td>
                    {row(r, (c) => (c in a ? a[c] : undefined), () => false, false)}
                    <td className="fill" />
                  </tr>
                );
              }).reverse()}
              {virtual.top > 0 && <tr className="dbx-vspacer"><td colSpan={shown.length + 2} style={{ height: virtual.top }} /></tr>}
              {visibleRows.map((_, j) => {
                const i = virtual.start + j;
                const r = "r" + i, gone = deleted.includes(i);
                // A pinned row shows on top: its place keeps its height (the virtual list counts it).
                if (pinRows.includes(i)) return (
                  <tr key={r} className="dbx-pinned-ghost">
                    <td className="rn"><span className="dbx-row-pick"><span>{offset + i + 1}</span></span></td>
                    <td colSpan={shown.length + 1} title="Put the row back in its place" onClick={() => setPinRows((p) => p.filter((k) => k !== i))}>Pinned on top — click to put it back</td>
                  </tr>
                );
                return (
                  <tr key={r} data-row-h="" className={(sel.includes(r) ? "sel " : "") + (gone ? "deleted" : "")}>
                    <td className="rn" onClick={(e) => pickRow(r, e)} onDoubleClick={() => { setSel([r]); setRecOpen(true); }}><span className="dbx-row-pick">
                      <input type="checkbox" aria-label={`Select row ${offset + i + 1}`} checked={selSet.has(r)} disabled={busy || saving}
                        onClick={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()} onChange={() => toggleRow(r)} /><span>{offset + i + 1}</span>
                    </span></td>
                    {row(r, (c) => valueAt(i, c), (c) => !!edits[i] && c in edits[i], gone)}
                    <td className="fill" />
                  </tr>
                );
              })}
              {virtual.bottom > 0 && <tr className="dbx-vspacer"><td colSpan={shown.length + 2} style={{ height: virtual.bottom }} /></tr>}
            </tbody>
          </table>
          {!res.rows.length && !added.length && <div className="dbx-empty">{where ? "No row matches the filter." : "The table is empty."}</div>}
        </div>
        {recRow && recOpen && <RecordPanel title={recRow.startsWith("n") ? "New row" : `Row ${offset + +recRow.slice(1) + 1}`} fields={recFields}
          onCopy={() => void copyText(JSON.stringify(Object.fromEntries(recFields.filter((f) => f.v !== undefined).map((f) => [f.name, f.v])), null, 2), "the row")} onClose={() => setRecOpen(false)} />}
        </div>
      )}
      {res && !err && !docs && (
        <div className="dbx-selbar">
          {colSel ? <span className="dbx-picked">{colSel.rows.length} value{colSel.rows.length === 1 ? "" : "s"} of {colSel.c} — ⌘C copies them</span>
            : sel.length ? <span className="dbx-picked">{sel.length} picked</span>
            : <span className="faint">{multi ? "Tick rows to select several — the header selects this page" : "⌘ / Ctrl-click to select several · ⇧-click selects a range · right-click for Select many"}</span>}
          {multi && <button className="btn ghost sm" onClick={() => { setSelecting(false); setSel([]); setColSel(undefined); }}>Done</button>}
          <span className="spacer" />
          <button className={"btn ghost sm" + (recOpen && recRow ? " on" : "")} disabled={!recRow} title="The picked row as fields and values (double-click a row number)" onClick={() => setRecOpen(!recOpen)}><Icon name="columns" size={12} />View</button>
          <button className="btn ghost sm" disabled={!sel.length} title="Copy the picked rows as TSV, CSV, JSON, Markdown, INSERT statements, a WHERE clause…"
            onClick={(e) => {
              const b = e.currentTarget.getBoundingClientRect();
              copyMenu(b.left, b.top - 300, sel.length === 1 ? "the row" : "the rows", shown,
                () => sel.map((s) => shown.map((c) => (s.startsWith("n") ? added[+s.slice(1)]?.[c] ?? null : valueAt(+s.slice(1), c)))),
                { driver: conn.driver, table: conn.driver === "mongodb" ? undefined : qualified(conn.driver, tab.schema!, tab.table!) });
            }}><Icon name="copy" size={12} />Copy</button>
          {share.sharable && (
            <button className="btn ghost sm" title={savedPicked.length ? `Share the ${savedPicked.length} picked row${savedPicked.length === 1 ? "" : "s"}, or this view live, through a link` : "Share this view live through a link, or pick rows to share a copy of them"} onClick={openShare}>
              <Icon name="external" size={12} />Share</button>
          )}
          {share.dialog}
          {editable && <>
            <button className="btn ghost sm" disabled={!sel.length} title="Copy the picked rows as new rows to insert (saved with Save)" onClick={() => duplicateRows(sel)}><Icon name="copy" size={12} />Duplicate</button>
            <button className="btn ghost sm" disabled={!sel.length} title={allGone ? "Keep the picked rows" : "Delete the picked rows (saved with Save)"} onClick={() => deleteRows(sel)}><Icon name="trash" size={12} />{allGone ? "Keep" : "Delete"}</button>
          </>}
        </div>
      )}
      <div className="dbx-foot">
        {busy && <span className="spinner" />}
        <span>{res ? (res.rows.length ? `${docs ? "Documents" : "Rows"} ${offset + 1}–${offset + res.rows.length}` : docs ? "No documents" : "No rows") : ""}{total !== undefined ? ` of ${total.toLocaleString()}` : ""}</span>
        {res && <span className="faint">{res.ms} ms</span>}
        {dirty > 0 && <span className="dbx-pending">{dirty} pending change{dirty === 1 ? "" : "s"}</span>}
        <span className="spacer" />
        <Select value={String(limit)} title="Rows a page shows" onChange={(v) => { const n = +v; guard(() => { setOffset(0); setLimit(n); })(); }}
          options={[100, 200, 500, 1000, 5000].map((n) => ({ value: String(n), label: `${n} rows` }))} />
        <Pager offset={offset} limit={limit} total={total} more={!!res?.more} busy={busy} go={(o) => guard(() => setOffset(o))()} />
      </div>
    </>
  );
}

/** Paging as dbx has it: first, previous, the page (type one, ↵), next, and last once the rows are counted. */
function Pager({ offset, limit, total, more, busy, go }: { offset: number; limit: number; total?: number; more: boolean; busy: boolean; go(offset: number): void }) {
  const page = Math.floor(offset / limit) + 1;
  const pages = total !== undefined ? Math.max(1, Math.ceil(total / limit)) : undefined;
  const [t, setT] = useState(String(page));
  useEffect(() => { setT(String(page)); }, [page]);
  const jump = () => {
    const n = Math.round(Number(t));
    if (!Number.isFinite(n) || n < 1) { setT(String(page)); return; }
    const p = pages ? Math.min(n, pages) : n;
    if (p !== page) go((p - 1) * limit); else setT(String(page));
  };
  return (
    <span className="dbx-pager">
      <button className="btn ghost xs icon" title="First page" disabled={busy || !offset} onClick={() => go(0)}>«</button>
      <button className="btn ghost xs icon" title="Previous page" disabled={busy || !offset} onClick={() => go(Math.max(0, offset - limit))}><Icon name="chevL" size={12} /></button>
      <span className="faint">Page</span>
      <input className="input mono" value={t} inputMode="numeric" title="Type a page, then ↵" disabled={busy} onChange={(e) => setT(e.target.value.replace(/\D/g, ""))}
        onBlur={() => setT(String(page))} onKeyDown={(e) => { if (e.key === "Enter") jump(); if (e.key === "Escape") { e.stopPropagation(); setT(String(page)); } }} />
      {pages !== undefined && <span className="faint">of {pages.toLocaleString()}</span>}
      <button className="btn ghost xs icon" title="Next page" disabled={busy || !more} onClick={() => go(offset + limit)}><Icon name="chevR" size={12} /></button>
      <button className="btn ghost xs icon" title={pages === undefined ? "Last page — once the rows are counted" : "Last page"} disabled={busy || !more || pages === undefined} onClick={() => go((pages! - 1) * limit)}>»</button>
    </span>
  );
}

// ---------------------------------------------------------------- MongoDB documents

/** A value of a document as mongosh writes it, read back for the Documents view. */
export type MV = { k: "obj"; e: [string, MV][] } | { k: "arr"; e: MV[] } | { k: "str" | "num" | "bool" | "null" | "call" | "regex"; s: string };
const SHELL_ATOM = /(?:[A-Za-z]+\((?:"(?:[^"\\]|\\.)*"|[^()"])*\)|-?(?:\d+(?:\.\d+)?(?:e[+-]?\d+)?|Infinity)|NaN|true|false|null)/y;
const SHELL_REGEX = /\/.*?\/[a-z]*(?=\s*(?:[,\]}]|$))/y;

/** Reads a value as the backend writes it (writeShell): { "k": v }, [ … ], "text", numbers, ObjectId("…") and the like, /re/i. undefined when it isn't one. */
function parseShellValue(src: string): MV | undefined {
  let i = 0;
  const ws = () => { while (src[i] === " " || src[i] === "\n") i++; };
  const str = () => {
    const at = i++;
    while (i < src.length && src[i] !== '"') i += src[i] === "\\" ? 2 : 1;
    if (i++ >= src.length) throw new Error("open string");
    return JSON.parse(src.slice(at, i)) as string;
  };
  const sticky = (re: RegExp) => { re.lastIndex = i; const m = re.exec(src); if (m) i += m[0].length; return m?.[0]; };
  const value = (): MV => {
    ws();
    const c = src[i];
    if (c === "{" || c === "[") {
      i++;
      const obj = c === "{", end = obj ? "}" : "]";
      const fields: [string, MV][] = [], items: MV[] = [];
      ws();
      if (src[i] !== end) for (;;) {
        ws();
        if (obj) {
          if (src[i] !== '"') throw new Error("key");
          const k = str();
          ws();
          if (src[i++] !== ":") throw new Error(":");
          fields.push([k, value()]);
        } else items.push(value());
        ws();
        if (src[i] !== ",") break;
        i++;
      }
      if (src[i++] !== end) throw new Error(end);
      return obj ? { k: "obj", e: fields } : { k: "arr", e: items };
    }
    if (c === '"') return { k: "str", s: str() };
    const re = c === "/" ? sticky(SHELL_REGEX) : undefined;
    if (re) return { k: "regex", s: re };
    const s = sticky(SHELL_ATOM);
    if (!s) throw new Error("value");
    return { k: s === "null" ? "null" : s === "true" || s === "false" ? "bool" : s.endsWith(")") ? "call" : "num", s };
  };
  try { const v = value(); ws(); return i === src.length ? v : undefined; } catch { return undefined; }
}

/** A value back as mongosh text (what a filter or a copy takes). */
const mvText = (v: MV): string => (v.k === "obj" ? (v.e.length ? `{ ${v.e.map(([k, x]) => `${JSON.stringify(k)}: ${mvText(x)}`).join(", ")} }` : "{}")
  : v.k === "arr" ? `[${v.e.map(mvText).join(", ")}]` : v.k === "str" ? JSON.stringify(v.s) : v.s);

/** mvText indented, one field per line: what the document editor opens (keys and strings stay double-quoted). */
function mvIndent(v: MV, ind = ""): string {
  const next = ind + "  ";
  if (v.k === "obj") return v.e.length ? `{\n${v.e.map(([k, x]) => `${next}${JSON.stringify(k)}: ${mvIndent(x, next)}`).join(",\n")}\n${ind}}` : "{}";
  if (v.k === "arr") return v.e.length ? `[\n${v.e.map((x) => next + mvIndent(x, next)).join(",\n")}\n${ind}]` : "[]";
  return mvText(v);
}

const SHELL_KEY = /^[A-Za-z_$][\w$]*$/;
/** A value indented as mongosh prints it: plain keys unquoted, strings in single quotes. */
function mvPretty(v: MV, ind = ""): string {
  const next = ind + "  ";
  if (v.k === "obj") return v.e.length ? `{\n${v.e.map(([k, x]) => `${next}${SHELL_KEY.test(k) ? k : JSON.stringify(k)}: ${mvPretty(x, next)}`).join(",\n")}\n${ind}}` : "{}";
  if (v.k === "arr") return v.e.length ? `[\n${v.e.map((x) => next + mvPretty(x, next)).join(",\n")}\n${ind}]` : "[]";
  if (v.k === "str") return `'${v.s.replace(/\\/g, "\\\\").replace(/'/g, "\\'").replace(/\n/g, "\\n")}'`;
  return v.s;
}

/** A field of a document: objects and arrays open on a click. path: how a filter finds it (none inside arrays). */
export function DocField({ name, v, path, onMenu }: { name: string; v: MV; path?: string; onMenu(e: React.MouseEvent, v: MV, path?: string): void }) {
  const [toggled, setOpen] = useState<boolean>(); // undefined: open while ⌘F finds something in it
  const nest = v.k === "obj" || v.k === "arr";
  const hit = useContext(FindHit);
  const found = useMemo(() => nest && !!hit && hit(mvText(v)), [nest, hit, v]);
  const open = toggled ?? found;
  return (
    <div className="mdoc-f">
      <div className={"mdoc-row" + (nest ? " nest" : "")} role={nest ? "button" : undefined} tabIndex={nest ? 0 : undefined} onClick={nest ? () => setOpen(!open) : undefined} onKeyDown={nest ? keyClick(() => setOpen(!open)) : undefined} onContextMenu={(e) => { e.preventDefault(); e.stopPropagation(); onMenu(e, v, path); }}>
        <span className="mdoc-tw">{nest && <Icon name={open ? "chevD" : "chevR"} size={9} />}</span>
        <span className="mdoc-k">{name}</span><span className="mdoc-colon">:</span>
        {v.k === "obj" ? <span className="mdoc-sum">Object ({v.e.length})</span> : v.k === "arr" ? <span className="mdoc-sum">Array ({v.e.length})</span>
          : <span className={"mdoc-v " + v.k}>{v.k === "str" ? JSON.stringify(v.s.length > 2000 ? v.s.slice(0, 2000) + "…" : v.s) : v.s}</span>}
      </div>
      {open && v.k === "obj" && <div className="mdoc-in">{v.e.map(([k, x]) => <DocField key={k} name={k} v={x} path={path === undefined ? undefined : path + "." + k} onMenu={onMenu} />)}</div>}
      {open && v.k === "arr" && <div className="mdoc-in">{v.e.map((x, j) => <DocField key={j} name={String(j)} v={x} onMenu={onMenu} />)}</div>}
    </div>
  );
}

/** MongoDB's Documents view (as Compass shows them): each document whole — its fields in order, missing ones left out; right-click a value to copy it or filter by it. */
function DocList({ res, offset, empty, onFilter, target, onChanged }: {
  res: DBResult; offset: number; empty: string; onFilter(where: string): void;
  /** the collection, to edit and delete its documents (none: a view) */ target?: { conn: string; database: string; coll: string }; onChanged(): void;
}) {
  const docs = useMemo(() => res.rows.map((r) => { const text = typeof r[0] === "string" ? r[0] : ""; return { text, v: parseShellValue(text) }; }), [res]);
  const [editing, setEditing] = useState<{ id: string; text: string }>();
  const [sure, setSure] = useState<number>(); // the document whose Delete was clicked once
  const [busy, setBusy] = useState<number>();
  useEffect(() => { if (sure === undefined) return; const t = setTimeout(() => setSure(undefined), 3000); return () => clearTimeout(t); }, [sure]);
  /** A document's _id as mongosh writes it (ObjectId("…"), a string, a number…). */
  const idOf = (v?: MV) => { const x = v?.k === "obj" ? v.e.find(([k]) => k === "_id")?.[1] : undefined; return x && mvText(x); };
  const remove = async (i: number, id: string) => {
    if (!target) return;
    setSure(undefined); setBusy(i);
    try {
      const r = await mongoRun(target.conn, target.database, `${mongoColl(target.coll)}.deleteOne({ _id: ${id} })`);
      useApp.getState().notify(r.affected === 1 ? "Deleted the document" : "Nothing deleted — the document was already gone");
      onChanged();
    } catch (e) { useApp.getState().fail(e); } finally { setBusy(undefined); }
  };
  const replace = async (id: string, text: string) => {
    if (!target) return;
    const r = await mongoRun(target.conn, target.database, `${mongoColl(target.coll)}.replaceOne({ _id: ${id} }, ${text})`);
    useApp.getState().notify(r.affected === 1 ? "Saved the document" : "Saved — nothing changed");
    setEditing(undefined);
    onChanged();
  };
  const menu = (e: React.MouseEvent, v: MV, path?: string) => openMenu(e.clientX, e.clientY, [
    { label: "Copy value", icon: "copy", run: () => void copyText(v.k === "str" ? v.s : mvText(v), "the value") },
    ...(path !== undefined && v.k !== "obj" && v.k !== "arr" ? [{ label: `Filter: ${path} = this value`, icon: "filter", run: () => onFilter(`{ ${JSON.stringify(path)}: ${mvText(v)} }`) }] : []),
  ]);
  if (!docs.length) return <div className="dbx-empty">{empty}</div>;
  return (
    <div className="mdoc-list">
      {docs.map(({ text, v }, i) => {
        const id = target ? idOf(v) : undefined;
        return (
          <div key={offset + i} className={"mdoc" + (sure === i || busy === i ? " on" : "")}>
            <div className="mdoc-acts">
              {id && <button className="btn ghost xs icon" title="Edit the document" onClick={() => setEditing({ id, text: v ? mvIndent(v) : text })}><Icon name="edit" size={12} /></button>}
              <button className="btn ghost xs icon" title="Copy the document" onClick={() => void copyText(text, "the document")}><Icon name="copy" size={12} /></button>
              {id && (sure === i
                ? <button className="btn xs danger" title="Click again to delete the document" onClick={() => void remove(i, id)}>Delete?</button>
                : <button className="btn ghost xs icon" title="Delete the document" disabled={busy === i} onClick={() => setSure(i)}><Icon name="trash" size={12} /></button>)}
            </div>
            {v?.k === "obj" ? v.e.map(([k, x]) => <DocField key={k} name={k} v={x} path={k} onMenu={menu} />) : <pre className="mdoc-raw">{text}</pre>}
          </div>
        );
      })}
      {editing && <DocEditor text={editing.text} onSave={(t) => replace(editing.id, t)} onClose={() => setEditing(undefined)} />}
    </div>
  );
}

/** Editing a whole document, as mongosh writes it: saved in place of the one on the server. */
function DocEditor({ text, onSave, onClose }: { text: string; onSave(text: string): Promise<void>; onClose(): void }) {
  const [t, setT] = useState(text);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const save = async () => {
    setBusy(true); setErr(undefined);
    try { await onSave(t.trim()); } catch (x) { setErr(errMsg(x)); } finally { setBusy(false); }
  };
  return (
    <Dialog wide plain title="Edit document" sub={<>Saved whole, in place of the one on the server (<span className="mono">replaceOne</span> by its <span className="mono">_id</span>). Values as mongosh writes them: ObjectId("…"), ISODate("…")…</>}
      onClose={onClose} onSubmit={() => void save()}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn primary" disabled={busy || !t.trim() || t === text}>{busy ? "Saving…" : "Save"}</button>
      </>}>
      <textarea className="input mono dbx-docedit" autoFocus value={t} spellCheck={false} onChange={(x) => setT(x.target.value)}
        onKeyDown={(x) => { if (x.key === "Enter" && (x.metaKey || x.ctrlKey)) { x.preventDefault(); void save(); } }} />
      <ErrLine err={err} />
    </Dialog>
  );
}

/** One mongosh command on a session of its own, closed after; its error thrown. limit: the documents it answers with, at most. */
async function mongoRun(conn: string, database: string, text: string, limit = 1): Promise<DBResult> {
  // Production: a command that changes something (a document saved or deleted, an index, a view) asks first.
  if (!(await okToChange(conn, text))) throw new Error("Cancelled — nothing ran.");
  const session = `doc-${Date.now().toString(36)}-${++ovSeq}`;
  try {
    const rs = await api.dbExec(conn, session, database, text, limit);
    const r = rs[rs.length - 1];
    if (!r) throw new Error("Nothing ran.");
    if (r.error) throw new Error(r.error);
    return r;
  } finally { void api.dbEndSession(conn, session).catch(() => undefined); }
}

/** A cell of the grid; v undefined: a new row's column left to its default. */
/** A blurred column's eye in its header: its values shown, or blurred again (the click doesn't sort). */
function BlurEye({ seen, onClick }: { seen: boolean; onClick(): void }) {
  const tip = seen ? "Blur the values again" : "View the values — blurred for screenshots and presenting";
  return (
    <button type="button" className={"dbx-blur-eye" + (seen ? " on" : "")} title={tip} aria-label={tip} onClick={(e) => { e.stopPropagation(); onClick(); }}>
      <Icon name={seen ? "eye" : "eyeOff"} size={11} />
    </button>
  );
}

/** A value blurred until viewed: no tooltip, no selecting its text. */
const Blurred = ({ children }: { children: React.ReactNode }) => <span className="dbx-blur" title="Blurred — click to view">{children}</span>;

function GridCell({ v, type, changed, sorted, picked, editing, masked, pin, pinEnd, onEdit, onClick, onDown, onOver, onMenu, onDone }: {
  v: DBValue | undefined; type: string; changed: boolean; /** in the column the rows are sorted by */ sorted?: boolean; /** in the cells dragged down a column */ picked?: boolean; editing: boolean;
  /** blurred until viewed */ masked?: boolean;
  /** in a pinned column: its left edge (px), where it sticks when the grid scrolls sideways */ pin?: number; /** the last pinned column */ pinEnd?: boolean;
  onEdit?(): void; onClick(e: React.MouseEvent): void; /** a drag may start here */ onDown?(e: React.MouseEvent): void; /** a drag goes over it */ onOver?(): void; onMenu(e: React.MouseEvent): void; onDone(v?: DBValue): void;
}) {
  const pinCls = pin !== undefined ? (pinEnd ? "pin pin-end " : "pin ") : "";
  const pinStyle = pin !== undefined ? { left: pin } : undefined;
  if (editing) return <td className={pinCls + "editing"} style={pinStyle}><CellInput v={v ?? null} onDone={onDone} /></td>;
  const text = v === undefined ? "" : cellText(v);
  const shown = v === undefined ? <span className="dbx-def">(default)</span> : v === null ? <span className="dbx-null">NULL</span> : clip(text);
  return (
    <td className={pinCls + (changed ? "changed " : "") + (sorted ? "sorted " : "") + (picked ? "csel " : "") + (NUMERIC.test(type) ? "num" : "")} style={pinStyle} title={!masked && text.length > 40 ? text.slice(0, 2000) : undefined}
      onClick={onClick} onDoubleClick={onEdit} onContextMenu={onMenu} onMouseDown={onDown} onMouseEnter={onOver}>
      {masked ? <Blurred>{shown}</Blurred> : shown}
    </td>
  );
}

/** Editing a cell: ↵ keeps it, Esc leaves it as it was (an unchanged value isn't an edit). */
function CellInput({ v, onDone }: { v: DBValue; onDone(v?: DBValue): void }) {
  const [t, setT] = useState(cellText(v));
  const done = useRef(false);
  const finish = (val?: DBValue) => { if (done.current) return; done.current = true; onDone(val); };
  const keep = () => finish(t === cellText(v) && v !== null ? undefined : t);
  return <input className="dbx-cell-in" autoFocus value={t} spellCheck={false} onChange={(e) => setT(e.target.value)} onFocus={(e) => e.currentTarget.select()} onBlur={keep}
    onKeyDown={(e) => { if (e.key === "Enter") keep(); if (e.key === "Escape") { e.stopPropagation(); finish(); } }} />;
}

/** A column's values (the most frequent 100, with the table's filter) to filter by: only the picked ones (IN), or all but them (NOT IN); NULL as IS (NOT) NULL. */
function ValuesDialog({ tab, conn, col, where, onApply, onClose }: { tab: DBTab; conn: VaultEntry; col: string; where: string; onApply(cond: string): void; onClose(): void }) {
  const [res, setRes] = useState<DBResult>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [picked, setPicked] = useState<Set<number>>(() => new Set());
  useEffect(() => {
    const ac = new AbortController();
    api.dbDistinct(tab.conn, { database: tab.database, schema: tab.schema!, table: tab.table!, where, offset: 0, limit: 100 }, col, ac.signal)
      .then(setRes, (e) => { if (!isCancelled(e)) setErr(errMsg(e)); });
    return () => ac.abort();
  }, [tab.conn, tab.database, tab.schema, tab.table, where, col]);
  const rows = res?.rows ?? [];
  const needle = q.trim().toLowerCase();
  const shown = rows.map((r, i) => ({ i, v: r[0] ?? null, n: r[1] ?? 0 })).filter((x) => !needle || cellText(x.v).toLowerCase().includes(needle));
  const toggle = (i: number) => setPicked((s) => { const n = new Set(s); if (n.has(i)) n.delete(i); else n.add(i); return n; });
  /** The condition: IN the picked values (not: NOT IN), NULL apart. */
  const cond = (not: boolean) => {
    const vals = [...picked].map((i) => rows[i][0] ?? null), c = quoter(conn.driver)(col);
    const lits = vals.filter((v) => v !== null).map(sqlLit), nul = vals.some((v) => v === null);
    const parts = [lits.length ? `${c} ${not ? "NOT IN" : "IN"} (${lits.join(", ")})` : "", nul ? `${c} IS ${not ? "NOT " : ""}NULL` : ""].filter(Boolean);
    return parts.length > 1 ? `(${parts.join(not ? " AND " : " OR ")})` : parts[0];
  };
  return (
    <Dialog plain title={`Values of ${col}`} sub={res ? `${res.more ? `The ${rows.length} most frequent` : `All ${rows.length}`} value${rows.length === 1 ? "" : "s"}${where ? ", with the filter on" : ""}` : undefined} onClose={onClose}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="button" className="btn" disabled={!picked.size} title="Rows whose value isn't one of the picked ones" onClick={() => onApply(cond(true))}>Exclude these</button>
        <button type="button" className="btn primary" disabled={!picked.size} title="Rows whose value is one of the picked ones" onClick={() => onApply(cond(false))}>Only these</button>
      </>}>
      {err ? <ErrLine err={err} /> : !res ? <Loading text={`Counting the values of ${col}…`} sub={where ? "With the filter on" : undefined} /> : <>
        <input className="input" autoFocus value={q} placeholder="Filter the values…" spellCheck={false} onChange={(e) => setQ(e.target.value)} />
        <div className="dbx-pop-list" style={{ maxHeight: 360 }}>
          {shown.map((x) => (
            <label key={x.i} className="dbx-pop-row">
              <input type="checkbox" checked={picked.has(x.i)} onChange={() => toggle(x.i)} />
              <span className="ellipsis grow mono">{x.v === null ? <span className="dbx-null">NULL</span> : cellText(x.v) === "" ? <span className="faint">(empty)</span> : clip(cellText(x.v))}</span>
              <span className="dbx-n">{Number(x.n).toLocaleString()}</span>
            </label>
          ))}
          {!shown.length && <div className="faint">{rows.length ? "No match." : "No rows."}</div>}
        </div>
      </>}
    </Dialog>
  );
}

type Join = "AND" | "OR";
/** One condition of the filter builder; join: how it joins the one before it (the first one's isn't used). */
type Cond = { kind?: "cond"; join: Join; col: string; op: string; val: string; val2?: string };
/** Conditions in parentheses. */
type CondGroup = { kind: "group"; join: Join; items: CondNode[] };
type CondNode = Cond | CondGroup;
const isGroup = (n: CondNode): n is CondGroup => n.kind === "group";
const OPS: { v: string; label: string; vals: 0 | 1 | 2 }[] = [
  { v: "=", label: "=", vals: 1 }, { v: "<>", label: "≠", vals: 1 }, { v: ">", label: ">", vals: 1 }, { v: ">=", label: "≥", vals: 1 }, { v: "<", label: "<", vals: 1 }, { v: "<=", label: "≤", vals: 1 },
  { v: "contains", label: "contains", vals: 1 }, { v: "!contains", label: "doesn't contain", vals: 1 }, { v: "starts", label: "starts with", vals: 1 }, { v: "ends", label: "ends with", vals: 1 },
  { v: "in", label: "in (a, b, …)", vals: 1 }, { v: "between", label: "between", vals: 2 }, { v: "null", label: "is NULL", vals: 0 }, { v: "!null", label: "is not NULL", vals: 0 }, { v: "empty", label: "is empty", vals: 0 },
];

/** A list of values as typed or pasted (a column copied one per line, a sheet's cells, 'a', 'b' or ("a", "b")): split on commas, lines, tabs and ;,
 *  without the brackets around it or the quotes around each value; empty ones and repeats left out. */
function listVals(s: string): string[] {
  const raw = s.trim();
  const t = raw.length >= 2 && "([".includes(raw[0]) && ")]".includes(raw[raw.length - 1]) ? raw.slice(1, -1).trim() : raw;
  const out = t.split(/[,;\t\r\n]+/).map((x) => { const v = x.trim(), q = /^(['"`])([\s\S]*)\1$/.exec(v); return q ? (q[1] === "'" ? q[2].replace(/''/g, "'") : q[2]) : v; }).filter(Boolean);
  return [...new Set(out)];
}

/** A condition as SQL: text matches are case-insensitive (ILIKE on PostgreSQL and ClickHouse). */
function condSQL(d: DBDriver | undefined, c: Cond, type: string): string {
  const col = quoter(d)(c.col);
  const lit = (s: string) => { const t = s.trim(); return NUMERIC.test(type) && /^-?\d+(\.\d+)?$/.test(t) ? t : /bool/i.test(type) && /^(true|false)$/i.test(t) ? t.toUpperCase() : sqlString(t); };
  const text = d === "postgres" ? `${col}::text` : d === "clickhouse" ? `toString(${col})` : col;
  const like = d === "postgres" || d === "clickhouse" ? "ILIKE" : "LIKE";
  switch (c.op) {
    case "contains": return `${text} ${like} ${sqlString("%" + c.val + "%")}`;
    case "!contains": return `${text} NOT ${like} ${sqlString("%" + c.val + "%")}`;
    case "starts": return `${text} ${like} ${sqlString(c.val + "%")}`;
    case "ends": return `${text} ${like} ${sqlString("%" + c.val)}`;
    case "in": return `${col} IN (${listVals(c.val).map(lit).join(", ")})`;
    case "between": return `${col} BETWEEN ${lit(c.val)} AND ${lit(c.val2 ?? "")}`;
    case "null": return `${col} IS NULL`;
    case "!null": return `${col} IS NOT NULL`;
    case "empty": return `(${col} IS NULL OR ${text} = '')`;
    default: return `${col} ${c.op} ${lit(c.val)}`;
  }
}

/** MongoDB's operators, as a query document writes them. */
const MONGO_OPS: { v: string; label: string; vals: 0 | 1 | 2 }[] = [
  { v: "$eq", label: "= ($eq)", vals: 1 }, { v: "$ne", label: "≠ ($ne)", vals: 1 },
  { v: "$gt", label: "> ($gt)", vals: 1 }, { v: "$gte", label: "≥ ($gte)", vals: 1 }, { v: "$lt", label: "< ($lt)", vals: 1 }, { v: "$lte", label: "≤ ($lte)", vals: 1 },
  { v: "$in", label: "in ($in)", vals: 1 }, { v: "$nin", label: "not in ($nin)", vals: 1 }, { v: "$all", label: "has all ($all)", vals: 1 }, { v: "between", label: "between ($gte … $lte)", vals: 2 },
  { v: "contains", label: "contains ($regex)", vals: 1 }, { v: "!contains", label: "doesn't contain ($not)", vals: 1 }, { v: "starts", label: "starts with ($regex)", vals: 1 }, { v: "ends", label: "ends with ($regex)", vals: 1 }, { v: "$regex", label: "matches regex ($regex)", vals: 1 },
  { v: "$exists", label: "exists ($exists)", vals: 0 }, { v: "!$exists", label: "doesn't exist ($exists: false)", vals: 0 }, { v: "null", label: "is null", vals: 0 },
  { v: "$type", label: "is of type ($type)", vals: 1 }, { v: "$size", label: "array size ($size)", vals: 1 },
];
/** $type's names. */
const BSON_TYPES = ["string", "number", "int", "long", "double", "decimal", "bool", "date", "objectId", "array", "object", "null", "binData", "regex", "timestamp"];

/** A filter document being built: its fields in order, each a value ($eq), operators, or a list of documents ($and / $or). */
type MVal = { eq: string } | { ops: [string, string][] } | { list: MDoc[] };
type MDoc = [string, MVal][];
const mKey = (k: string) => (/^[A-Za-z_$][\w$]*$/.test(k) ? k : JSON.stringify(k));
const mText = (d: MDoc): string => (d.length
  ? `{ ${d.map(([k, v]) => `${mKey(k)}: ${"eq" in v ? v.eq : "ops" in v ? `{ ${v.ops.map(([o, x]) => `${o}: ${x}`).join(", ")} }` : `[${v.list.map(mText).join(", ")}]`}`).join(", ")} }`
  : "{}");

/** A value as the documents hold it: an ObjectId or a date when the field is one, numbers and booleans as they are, mongosh literals kept; else a string. */
function mongoLitFor(s: string, type: string): string {
  const t = s.trim();
  if (SHELL_VALUE.test(t) || /^(true|false|null)$/.test(t)) return t;
  if (/objectid/i.test(type) && /^[0-9a-f]{24}$/i.test(t)) return `ObjectId(${JSON.stringify(t)})`;
  if (/date/i.test(type) && t && !Number.isNaN(Date.parse(t))) return `ISODate(${JSON.stringify(new Date(t).toISOString())})`;
  // "string", or "string | null": every part after the first is null.
  const [head, ...tail] = type.split("|").map((x) => x.trim());
  const textOnly = /^string$/i.test(head) && tail.every((x) => /^null$/i.test(x));
  if (!textOnly && /^-?\d+(\.\d+)?(e[+-]?\d+)?$/i.test(t)) return t;
  return JSON.stringify(t);
}

/** A condition as a field of a MongoDB query document. */
function condMongo(c: Cond, type: string): [string, MVal] {
  const k = c.col.trim();
  const lit = (s: string) => mongoLitFor(s, k === "_id" && !type ? "objectId" : type);
  const list = (s: string) => `[${listVals(s).map(lit).join(", ")}]`;
  const re = c.val.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const rx = (p: string): [string, string][] => [["$regex", JSON.stringify(p)], ["$options", '"i"']];
  switch (c.op) {
    case "$eq": return [k, { eq: lit(c.val) }];
    case "$in": case "$nin": case "$all": return [k, { ops: [[c.op, list(c.val)]] }];
    case "between": return [k, { ops: [["$gte", lit(c.val)], ["$lte", lit(c.val2 ?? "")]] }];
    case "contains": return [k, { ops: rx(re) }];
    case "!contains": return [k, { ops: [["$not", `{ ${rx(re).map(([o, x]) => `${o}: ${x}`).join(", ")} }`]] }];
    case "starts": return [k, { ops: rx("^" + re) }];
    case "ends": return [k, { ops: rx(re + "$") }];
    case "$regex": return [k, { ops: [["$regex", JSON.stringify(c.val)]] }];
    case "$exists": return [k, { ops: [["$exists", "true"]] }];
    case "!$exists": return [k, { ops: [["$exists", "false"]] }];
    case "null": return [k, { eq: "null" }];
    case "$type": return [k, { ops: [["$type", JSON.stringify(c.val || "string")]] }];
    case "$size": return [k, { ops: [["$size", String(Number(c.val) || 0)]] }];
    default: return [k, { ops: [[c.op, lit(c.val)]] }]; // $ne, $gt, $gte, $lt, $lte
  }
}

/** Conditions as SQL, each joined to the one before by its AND / OR; groups in parentheses. */
function nodesSQL(d: DBDriver | undefined, items: CondNode[], typeOf: (c: string) => string): string {
  let out = "";
  for (const n of items) {
    let s = "";
    if (isGroup(n)) { const x = nodesSQL(d, n.items, typeOf); s = x ? `(${x})` : ""; }
    else if (n.col) s = condSQL(d, n, typeOf(n.col));
    if (s) out += out ? ` ${n.join} ${s}` : s;
  }
  return out;
}

/** Documents joined by $and as one document; a field given twice keeps them apart in $and (unless its operators just add up). */
function mAnd(docs: MDoc[]): MDoc {
  if (docs.length === 1) return docs[0];
  const out: MDoc = [];
  for (const d of docs) for (const [k, v] of d) {
    const at = out.findIndex(([x]) => x === k);
    if (at < 0) { out.push([k, v]); continue; }
    const cur = out[at][1];
    if ("ops" in cur && "ops" in v && !v.ops.some(([o]) => cur.ops.some(([p]) => p === o))) { out[at] = [k, { ops: [...cur.ops, ...v.ops] }]; continue; }
    return [["$and", { list: docs }]];
  }
  return out;
}

/** Conditions as a MongoDB query document: $and binds tighter than $or; fields joined by $and share one document. */
function nodesMongo(items: CondNode[], typeOf: (c: string) => string): MDoc | undefined {
  const ors: MDoc[][] = [[]];
  for (const n of items) {
    const d = isGroup(n) ? nodesMongo(n.items, typeOf) : n.col.trim() ? [condMongo(n, typeOf(n.col.trim()))] : undefined;
    if (!d?.length) continue;
    if (n.join === "OR" && ors[ors.length - 1].length) ors.push([]);
    ors[ors.length - 1].push(d);
  }
  const ands = ors.filter((a) => a.length).map(mAnd);
  return ands.length > 1 ? [["$or", { list: ands }]] : ands[0];
}

/** One condition: column, operator, value(s). */
function CondRow({ c, cols, ops, mongo, typeOf, onChange, onRemove, canRemove, onEnter }: { c: Cond; cols: string[]; ops: typeof OPS; mongo?: boolean; typeOf(c: string): string; onChange(c: Cond): void; onRemove(): void; canRemove: boolean; onEnter(): void }) {
  const op = ops.find((o) => o.v === c.op) ?? ops[0];
  const key = (e: React.KeyboardEvent) => { if (e.key === "Enter") onEnter(); };
  const listOp = ["in", "$in", "$nin", "$all"].includes(c.op);
  return <>
    {mongo
      ? <input className="input mono" list="dbx-fb-fields" value={c.col} spellCheck={false} placeholder="field, or a.b.c" title="A field — a dotted path reaches inside objects and arrays" onChange={(e) => onChange({ ...c, col: e.target.value })} onKeyDown={key} />
      : <Select className="mono" value={c.col} onChange={(v) => onChange({ ...c, col: v })} options={cols.map((x) => ({ value: x, label: x }))} />}
    <Select value={c.op} onChange={(v) => onChange({ ...c, op: v })} options={ops.map((o) => ({ value: o.v, label: o.label }))} />
    {op.vals >= 1 && (c.op === "$type"
      ? <Select className="mono" value={c.val || "string"} onChange={(v) => onChange({ ...c, val: v })} options={BSON_TYPES.map((t) => ({ value: t, label: t }))} />
      : <input className="input mono" value={c.val} spellCheck={false} placeholder={listOp ? "a, b, c — or paste a list" : c.op === "$size" ? "0" : typeOf(c.col.trim()) || "value"} onChange={(e) => onChange({ ...c, val: e.target.value })} onKeyDown={key}
        onPaste={listOp ? (e) => {
          // A pasted list (one per line, quoted, in brackets) shows as a, b, c — after the values already there.
          const t = e.clipboardData.getData("text");
          if (!/[\n\t;'"`()[\]]/.test(t)) return;
          e.preventDefault();
          const have = c.val.trim().replace(/,\s*$/, "");
          onChange({ ...c, val: (have ? have + ", " : "") + listVals(t).join(", ") });
        } : undefined} />)}
    {op.vals === 2 && <><span className="faint">and</span><input className="input mono" value={c.val2 ?? ""} spellCheck={false} placeholder={typeOf(c.col) || "value"} onChange={(e) => onChange({ ...c, val2: e.target.value })} onKeyDown={key} /></>}
    <button className="btn ghost xs icon" title="Remove the condition" disabled={!canRemove} onClick={onRemove}><Icon name="x" size={11} /></button>
  </>;
}

/** Conditions and groups, each after the first joined by AND / OR; a group holds its own list (in parentheses). */
function CondList({ items, cols, ops, mongo, typeOf, onChange, onEnter, fresh, depth = 0 }: { items: CondNode[]; cols: string[]; ops: typeof OPS; mongo?: boolean; typeOf(c: string): string; onChange(items: CondNode[]): void; onEnter(): void; fresh(): Cond; depth?: number }) {
  const put = (i: number, n: CondNode) => onChange(items.map((x, k) => (k === i ? n : x)));
  const drop = (i: number) => onChange(items.filter((_, k) => k !== i));
  return (
    <div className={"dbx-fb-list" + (depth ? " sub" : "")}>
      {items.map((n, i) => (
        <div key={i} className="dbx-fb-row">
          {i === 0 ? <span className="dbx-fb-join first">{depth ? "(" : ""}</span>
            : <Select className="dbx-fb-join" value={n.join} title="How it joins the one before it" onChange={(v) => put(i, { ...n, join: v as Join })}
              options={[{ value: "AND", label: mongo ? "$and" : "AND" }, { value: "OR", label: mongo ? "$or" : "OR" }]} />}
          {isGroup(n) ? (
            <div className="dbx-fb-group">
              <CondList items={n.items} cols={cols} ops={ops} mongo={mongo} typeOf={typeOf} fresh={fresh} onEnter={onEnter} depth={depth + 1} onChange={(its) => (its.length ? put(i, { ...n, items: its }) : drop(i))} />
              <div className="dbx-fb-adds">
                <button className="btn ghost xs" onClick={() => put(i, { ...n, items: [...n.items, fresh()] })}><Icon name="plus" size={11} />Condition</button>
                <button className="btn ghost xs" title="Conditions in parentheses, inside this group" onClick={() => put(i, { ...n, items: [...n.items, { kind: "group", join: "AND", items: [fresh()] } as CondGroup] })}><Icon name="plus" size={11} />Group ( )</button>
                <span className="spacer" />
                <button className="btn ghost xs" title="Remove the group and its conditions" onClick={() => drop(i)}><Icon name="x" size={11} />Group</button>
              </div>
            </div>
          ) : <CondRow c={n} cols={cols} ops={ops} mongo={mongo} typeOf={typeOf} onEnter={onEnter} canRemove={depth > 0 || items.length > 1} onChange={(x) => put(i, x)} onRemove={() => drop(i)} />}
        </div>
      ))}
    </div>
  );
}

/** Builds the table's filter from conditions (column, operator, value) joined by AND / OR, with groups in parentheses. */
function FilterBuilder({ conn, info, onApply, onClose }: { conn: VaultEntry; info: DBTableInfo; onApply(where: string): void; onClose(): void }) {
  const cols = info.columns.map((c) => c.name);
  const mongo = conn.driver === "mongodb";
  const ops = mongo ? MONGO_OPS : OPS;
  const fresh = (): Cond => ({ join: "AND", col: cols[0] ?? "", op: mongo ? "$eq" : "=", val: "" });
  const [items, setItems] = useState<CondNode[]>(() => [fresh()]);
  const typeOf = (c: string) => info.columns.find((x) => x.name === c)?.type ?? "";
  const doc = mongo ? nodesMongo(items, typeOf) : undefined;
  const text = mongo ? (doc ? mText(doc) : "") : nodesSQL(conn.driver, items, typeOf);
  return (
    <div className="dbx-fb">
      {mongo && <datalist id="dbx-fb-fields">{cols.map((c) => <option key={c} value={c} />)}</datalist>}
      <div className="dbx-fb-head" title={mongo ? "Builds a query document: each condition after the first joins the one before it with $and or $or; a group puts conditions in parentheses ($and binds tighter than $or). Values take the field's type — ObjectId, ISODate, numbers." : "Each condition after the first joins the one before it with AND or OR; a group puts conditions in parentheses (AND binds tighter than OR)"}>
        <b>{mongo ? "Query builder" : "Filter builder"}</b>
        <span className="spacer" />
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={11} /></button>
      </div>
      <CondList items={items} cols={cols} ops={ops} mongo={mongo} typeOf={typeOf} fresh={fresh} onChange={setItems} onEnter={() => { if (text) onApply(text); }} />
      <div className="dbx-fb-foot">
        <button className="btn ghost sm" onClick={() => setItems((l) => [...l, fresh()])}><Icon name="plus" size={12} />Condition</button>
        <button className="btn ghost sm" title="Conditions in parentheses" onClick={() => setItems((l) => [...l, { kind: "group", join: "AND", items: [fresh()] } as CondGroup])}><Icon name="plus" size={12} />Group ( )</button>
        <code className="dbx-fb-pre ellipsis" title={text}>{text || "—"}</code>
        <button className="btn primary sm" disabled={!text} onClick={() => onApply(text)}>Apply</button>
      </div>
    </div>
  );
}

const globRe = (p: string) => new RegExp("^" + p.trim().replace(/[.+^${}()|[\]\\?]/g, "\\$&").replace(/\*/g, ".*") + "$", "i");

/** Columns after the column rules: the first ones (in rule order), the others as the table has them, the last ones;
 *  the hidden ones; the blurred ones; the pinned ones (in rule order); and the rule behind each column a rule matched. */
function applyColRules(cols: string[], rules: ColRule[]): { order: string[]; hide: string[]; blur: string[]; pin: string[]; why: Record<string, ColRule> } {
  const res = rules.filter((r) => r.pattern.trim()).map((r) => ({ r, re: globRe(r.pattern) }));
  const why: Record<string, ColRule> = {};
  for (const c of cols) { const hit = res.find((x) => x.re.test(c)); if (hit) why[c] = hit.r; }
  const at = (c: string) => rules.indexOf(why[c]);
  const first = cols.filter((c) => why[c]?.place === "first").sort((a, b) => at(a) - at(b));
  const last = cols.filter((c) => why[c]?.place === "last").sort((a, b) => at(a) - at(b));
  const moves = (c: string) => why[c]?.place === "first" || why[c]?.place === "last";
  return { order: [...first, ...cols.filter((c) => !moves(c)), ...last], hide: cols.filter((c) => why[c]?.place === "hide"), blur: cols.filter((c) => why[c]?.place === "blur"),
    pin: cols.filter((c) => why[c]?.place === "pin").sort((a, b) => at(a) - at(b)), why };
}

const TIMESTAMPS: ColRule[] = [{ pattern: "created_at", place: "last" }, { pattern: "updated_at", place: "last" }, { pattern: "deleted_at", place: "last" }];
const SECRETS: ColRule[] = [{ pattern: "*email*", place: "blur" }, { pattern: "*phone*", place: "blur" }, { pattern: "*password*", place: "blur" }];

/** The column rules of every table's Data grid: a column name (* matches anything) pinned, placed first or last, hidden until picked,
 *  or blurred until viewed (also in query results). */
function ColumnRules({ onClose }: { onClose(): void }) {
  const [list, setList] = useState<ColRule[]>(() => useDB.getState().colRules.map((r) => ({ ...r })));
  const put = (i: number, p: Partial<ColRule>) => setList((l) => l.map((r, k) => (k === i ? { ...r, ...p } : r)));
  const add = (rs: ColRule[]) => setList((l) => [...l, ...rs.filter((r) => !l.some((x) => x.pattern.trim().toLowerCase() === r.pattern))]);
  const move = (i: number, d: number) => setList((l) => { const j = i + d; if (j < 0 || j >= l.length) return l; const n = [...l]; [n[i], n[j]] = [n[j], n[i]]; return n; });
  const save = () => { useDB.getState().setColRules(list.filter((r) => r.pattern.trim()).map((r) => ({ ...r, pattern: r.pattern.trim() }))); onClose(); };
  return (
    <Dialog title="Column rules" sub="Where columns go in every table's Data grid — the first rule a column matches wins." plain onClose={onClose} onSubmit={save}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary">Save</button></>}>
      <div className="dbx-rules">
        {list.map((r, i) => (
          <div key={i} className="dbx-rule">
            <input className="input mono" value={r.pattern} placeholder="created_at, *_at, deleted_*" spellCheck={false} autoFocus={i === list.length - 1 && !r.pattern} onChange={(e) => put(i, { pattern: e.target.value })} />
            <Select value={r.place} onChange={(v) => put(i, { place: v as ColRule["place"] })}
              options={[{ value: "pin", label: "pinned" }, { value: "first", label: "first" }, { value: "last", label: "last" }, { value: "hide", label: "hidden" }, { value: "blur", label: "blurred" }]} />
            <button type="button" className="btn ghost xs icon" title="Earlier (wins over the ones below)" disabled={!i} onClick={() => move(i, -1)}><Icon name="chevU" size={11} /></button>
            <button type="button" className="btn ghost xs icon" title="Later" disabled={i === list.length - 1} onClick={() => move(i, 1)}><Icon name="chevD" size={11} /></button>
            <button type="button" className="btn ghost xs icon" title="Remove the rule" onClick={() => setList((l) => l.filter((_, k) => k !== i))}><Icon name="x" size={11} /></button>
          </div>
        ))}
        {!list.length && <div className="faint">No rules — every table shows its columns in its own order.</div>}
        <div className="bq-row">
          <button type="button" className="btn ghost sm" onClick={() => setList((l) => [...l, { pattern: "", place: "last" }])}><Icon name="plus" size={12} />Rule</button>
          <button type="button" className="btn ghost sm" onClick={() => add(TIMESTAMPS)}>created_at, updated_at, deleted_at last</button>
          <button type="button" className="btn ghost sm" onClick={() => add([{ pattern: "id", place: "first" }])}>id first</button>
          <button type="button" className="btn ghost sm" title="Keep id first and in view in every table" onClick={() => setList((l) => [{ pattern: "id", place: "pin" }, ...l.filter((r) => r.pattern.trim().toLowerCase() !== "id")])}>id pinned</button>
          <button type="button" className="btn ghost sm" onClick={() => add(SECRETS)}>email, phone, password blurred</button>
        </div>
        <div className="hint">A moved column shows ⇤ (first) or ⇥ (last) in its header, and the bar says “Rules · n moved” — click it to see a table in its own order. Hidden columns come back in Columns.
          A pinned column comes first and stays in view when the grid scrolls sideways — right-click its header to unpin it in one tab.
          A blurred column's values stay blurred (for screenshots and presenting) — the eye in its header shows them, a click shows one cell.</div>
      </div>
    </Dialog>
  );
}

function Structure({ conn, info, database, onSaved }: { conn: VaultEntry; info: DBTableInfo; database?: string; onSaved?(name: string): void }) {
  const D = useDB.getState();
  const [editing, setEditing] = useState(false);
  const canEdit = conn.driver !== "mongodb" && info.kind === "table" && !isSystem(conn.driver, info.schema) && !!onSaved;
  if (editing) {
    return (
      <div className="dbx-scroll">
        <StructureEditor conn={conn} schema={info.schema} database={database} info={info} onCancel={() => setEditing(false)} onDone={(n) => { setEditing(false); onSaved?.(n); }} />
      </div>
    );
  }
  return (
    <div className="dbx-scroll">
      {canEdit && <div className="bq-row" style={{ marginBottom: 8 }}>
        <button className="btn sm" disabled={!!conn.readOnly} title={conn.readOnly ? "This connection is read only" : "Change, add or drop columns and indexes — you see the SQL before it runs"} onClick={() => setEditing(true)}><Icon name="edit" size={12} />Edit structure</button>
      </div>}
      <h3>{conn.driver === "mongodb" ? "Fields (from a sample of documents)" : "Columns"} <span className="dbx-n">{info.columns.length}</span></h3>
      <table className="dbx-tbl">
        <thead><tr><th>Name</th><th>Type</th><th>Null</th><th>Default</th><th>Key</th><th>Comment</th></tr></thead>
        <tbody>{info.columns.map((c) => (
          <tr key={c.name}><td className="mono"><b>{c.name}</b></td><td className="mono">{c.type}</td><td>{c.nullable ? "yes" : "no"}</td><td className="mono">{c.default ?? ""}</td>
            <td>{[c.key && "primary", c.autoInc && "auto"].filter(Boolean).join(" · ")}</td><td>{c.comment}</td></tr>
        ))}</tbody>
      </table>
      <h3>Indexes <span className="dbx-n">{info.indexes.length}</span></h3>
      {info.indexes.length ? (
        <table className="dbx-tbl">
          <thead><tr><th>Name</th><th>Columns</th><th>Kind</th></tr></thead>
          <tbody>{info.indexes.map((x) => <tr key={x.name}><td className="mono">{x.name}</td><td className="mono">{x.columns.join(", ")}</td><td>{x.primary ? "primary key" : x.unique ? "unique" : "index"}</td></tr>)}</tbody>
        </table>
      ) : <div className="faint">None.</div>}
      <h3>Foreign keys <span className="dbx-n">{info.foreignKeys.length}</span></h3>
      {info.foreignKeys.length ? (
        <table className="dbx-tbl">
          <thead><tr><th>Name</th><th>Columns</th><th>References</th><th>On update</th><th>On delete</th></tr></thead>
          <tbody>{info.foreignKeys.map((f) => (
            <tr key={f.name}><td className="mono">{f.name}</td><td className="mono">{f.columns.join(", ")}</td>
              <td className="mono"><span className="dbx-link" title="Open its structure" role="button" tabIndex={0} onClick={() => D.openTable(conn.id, f.refSchema || info.schema, f.refTable, "structure", database)} onKeyDown={keyClick(() => D.openTable(conn.id, f.refSchema || info.schema, f.refTable, "structure", database))}>{f.refSchema ? f.refSchema + "." : ""}{f.refTable}</span> ({f.refColumns.join(", ")})</td>
              <td>{f.onUpdate}</td><td>{f.onDelete}</td></tr>
          ))}</tbody>
        </table>
      ) : <div className="faint">None.</div>}
    </div>
  );
}

/** Types offered in the editor's Type field, per engine (any other can be typed). */
const COMMON_TYPES: Partial<Record<DBDriver, string[]>> = {
  postgres: ["integer", "bigint", "smallint", "bigint GENERATED BY DEFAULT AS IDENTITY", "numeric(12,2)", "real", "double precision", "boolean", "text", "varchar(255)", "uuid", "date", "timestamp", "timestamptz", "jsonb", "bytea"],
  mysql: ["int", "bigint", "bigint AUTO_INCREMENT", "tinyint(1)", "decimal(12,2)", "double", "varchar(255)", "text", "longtext", "date", "datetime", "timestamp", "json", "blob"],
  sqlite: ["INTEGER", "REAL", "NUMERIC", "TEXT", "BLOB"],
  clickhouse: ["UInt32", "UInt64", "Int32", "Int64", "Float64", "Decimal(12,2)", "String", "LowCardinality(String)", "Date", "DateTime", "UUID", "Nullable(String)"],
};
/** A new table's first column: its key, numbered by the engine where it can. */
const ID_TYPE: Partial<Record<DBDriver, string>> = { postgres: "bigint GENERATED BY DEFAULT AS IDENTITY", mysql: "bigint AUTO_INCREMENT", sqlite: "INTEGER", clickhouse: "UInt64" };
type ColRow = DBColumnDraft & { k: string };
type IxRow = { k: string; name: string; cols: string; unique?: boolean; orig?: string; drop?: boolean };
const splitCols = (s: string) => s.split(",").map((x) => x.trim()).filter(Boolean);
let rowSeq = 0;
const rowKey = () => "r" + ++rowSeq;
/** Reads a connection's tree again (a table made, renamed). */
const refreshTree = (id: string, database?: string) => void (database ? useDB.getState().loadTree(id, database) : useDB.getState().refresh(id));

/** The structure editor: a table's columns and indexes as rows to change, add or drop (info: the table as it is; none: a new table).
 *  Review shows what saving runs — planned by the backend against the table as it is then — and runs it once confirmed. */
function StructureEditor({ conn, schema, database, info, onCancel, onDone }: { conn: VaultEntry; schema: string; database?: string; info?: DBTableInfo; onCancel(): void; onDone(name: string): void }) {
  const creating = !info;
  const [init] = useState(() => ({
    name: info?.name ?? "",
    cols: info ? info.columns.map((c): ColRow => ({ k: rowKey(), name: c.name, type: c.type, nullable: c.nullable, default: c.default ?? null, comment: c.comment ?? "", key: c.key, orig: c.name }))
      : [{ k: rowKey(), name: "id", type: ID_TYPE[conn.driver as DBDriver] ?? "integer", key: true }] as ColRow[],
    ixs: (info?.indexes ?? []).filter((x) => !x.primary).map((x): IxRow => ({ k: rowKey(), name: x.name, cols: x.columns.join(", "), unique: x.unique, orig: x.name })),
  }));
  const [name, setName] = useState(init.name);
  const [cols, setCols] = useState(init.cols);
  const [ixs, setIxs] = useState(init.ixs);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const dirty = name !== init.name || JSON.stringify(cols) !== JSON.stringify(init.cols) || JSON.stringify(ixs) !== JSON.stringify(init.ixs);
  const lite = conn.driver === "sqlite", ch = conn.driver === "clickhouse";
  const pk = info?.indexes.find((x) => x.primary);
  const setIx = (k: string, p: Partial<IxRow>) => setIxs((l) => l.map((x) => (x.k === k ? { ...x, ...p } : x)));
  const setCol = (k: string, p: Partial<ColRow>) => {
    const was = cols.find((c) => c.k === k);
    setCols((l) => l.map((c) => (c.k === k ? { ...c, ...p } : c)));
    // An index follows its column's new name.
    if (was && p.name && p.name !== was.name) setIxs((l) => l.map((x) => ({ ...x, cols: splitCols(x.cols).map((c) => (c === was.name ? p.name! : c)).join(", ") })));
  };
  /** A column in the table is marked to drop (or kept again); a new one goes. The indexes on it go with it. */
  const dropCol = (c: ColRow) => {
    if (!c.orig) setCols((l) => l.filter((x) => x.k !== c.k));
    else setCol(c.k, { drop: !c.drop });
    if (!c.drop) setIxs((l) => l.flatMap((x) => (splitCols(x.cols).includes(c.name) ? (x.orig ? [{ ...x, drop: true }] : []) : [x])));
  };
  const dropIx = (x: IxRow) => (x.orig ? setIx(x.k, { drop: !x.drop }) : setIxs((l) => l.filter((y) => y.k !== x.k)));
  const draft = (): DBTableDraft => ({
    database, schema, table: info?.name, name: name.trim(),
    columns: cols.map((c) => ({ name: c.name, type: c.type, nullable: c.nullable, default: c.default?.trim() ? c.default : null, comment: c.comment, key: c.key, orig: c.orig, drop: c.drop })),
    indexes: ixs.map((x) => ({ name: x.name, columns: splitCols(x.cols), unique: x.unique, orig: x.orig, drop: x.drop })),
  });
  // As dbx has it: the SQL that saving runs, planned again as the table is edited (nothing runs).
  const key = JSON.stringify(draft());
  const [plan, setPlan] = useState<{ sql: string[]; warnings: string[]; err?: string }>();
  useEffect(() => {
    if (!creating && !dirty) { setPlan(undefined); return; }
    if (!name.trim()) { setPlan({ sql: [], warnings: [], err: "Name the table first." }); return; }
    let live = true;
    const t = window.setTimeout(() => {
      api.dbPlanAlter(conn.id, JSON.parse(key) as DBTableDraft).then(
        (p) => { if (live) setPlan({ sql: p.statements.map((s) => s.text || s.sql), warnings: p.warnings ?? [] }); },
        (e) => { if (live) setPlan({ sql: [], warnings: [], err: errMsg(e) }); });
    }, 400);
    return () => { live = false; window.clearTimeout(t); };
  }, [key, conn.id]); // eslint-disable-line react-hooks/exhaustive-deps
  const planText = (plan?.sql ?? []).map((s) => (/;\s*$/.test(s) ? s : s + ";")).join("\n\n");
  const review = async () => {
    const d = draft();
    setBusy(true);
    setErr(undefined);
    try {
      const plan = await api.dbPlanAlter(conn.id, d);
      if (!plan.statements.length) { useApp.getState().notify("Nothing to change"); return; }
      const what = creating ? `Create ${d.name}` : `Change ${info!.name}`;
      const ok = await useApp.getState().confirm({
        title: conn.prod ? `${what} on ${conn.name} — a production database?` : `${what}?`,
        body: [...(plan.warnings ?? []), creating ? "" : plan.rollbackComplete ? "History keeps the SQL that undoes it." : "History can't keep SQL that undoes all of it."].filter(Boolean),
        code: plan.statements.map((s) => s.text || s.sql), ok: creating ? "Create" : "Apply",
        danger: !!conn.prod || cols.some((c) => c.drop) || plan.statements.some((s) => !!s.fatal),
      });
      if (!ok) return;
      await api.dbAlter(conn.id, d).finally(() => void useDB.getState().loadHistory());
      useApp.getState().notify(creating ? `Created ${d.name}` : `Changed ${d.name}`);
      onDone(d.name);
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); }
  };
  const listId = "dbx-types-" + conn.driver;
  return (
    <div className="dbx-struct-edit">
      <label className="f" style={{ display: "block", maxWidth: 360, marginBottom: 8 }}><span className="vault-lbl">{creating ? "Name" : "Table name"}</span>
        <input className="input mono" autoFocus={creating} value={name} placeholder="orders" spellCheck={false} onChange={(e) => setName(e.target.value)} /></label>
      <datalist id={listId}>{(COMMON_TYPES[conn.driver as DBDriver] ?? []).map((t) => <option key={t} value={t} />)}</datalist>
      <h3>Columns</h3>
      <table className="dbx-tbl dbx-edit-tbl">
        <thead><tr><th>Name</th><th>Type</th><th title="Takes NULL">Null</th><th>Default</th><th title="In the primary key">Key</th>{!lite && <th>Comment</th>}<th /></tr></thead>
        <tbody>{cols.map((c) => (
          <tr key={c.k} className={c.drop ? "gone" : undefined}>
            <td><input className="input mono" value={c.name} disabled={c.drop} spellCheck={false} onChange={(e) => setCol(c.k, { name: e.target.value })} /></td>
            <td><input className="input mono" list={listId} value={c.type} disabled={c.drop} spellCheck={false} onChange={(e) => setCol(c.k, { type: e.target.value })} /></td>
            <td><input type="checkbox" checked={!!c.nullable} disabled={c.drop || !!c.key || ch} title={ch ? "In ClickHouse, write Nullable(T) as the type" : undefined} onChange={(e) => setCol(c.k, { nullable: e.target.checked })} /></td>
            <td><input className="input mono" value={c.default ?? ""} disabled={c.drop} placeholder="none" spellCheck={false} title="An SQL expression: 0, 'text', now()…" onChange={(e) => setCol(c.k, { default: e.target.value })} /></td>
            <td><input type="checkbox" checked={!!c.key} disabled={!creating} title={creating ? undefined : "The primary key can't be changed here yet"} onChange={(e) => setCol(c.k, { key: e.target.checked, nullable: e.target.checked ? false : c.nullable })} /></td>
            {!lite && <td><input className="input" value={c.comment ?? ""} disabled={c.drop} onChange={(e) => setCol(c.k, { comment: e.target.value })} /></td>}
            <td><button type="button" className="btn ghost xs" disabled={!!c.key && !creating} title={c.drop ? "Keep it" : c.orig ? "Drop it — its data goes" : "Remove"} onClick={() => dropCol(c)}><Icon name={c.drop ? "refresh" : "trash"} size={12} /></button></td>
          </tr>
        ))}</tbody>
      </table>
      <button type="button" className="btn ghost sm" onClick={() => setCols((l) => [...l, { k: rowKey(), name: "", type: "", nullable: true }])}><Icon name="plus" size={12} />Add column</button>
      <h3>Indexes</h3>
      {ch ? <div className="faint">ClickHouse's data-skipping indexes aren't edited here — write ALTER TABLE … ADD INDEX in a query tab.</div> : <>
        {pk && <div className="faint" style={{ marginBottom: 6 }}>The primary key ({pk.columns.join(", ")}) is the columns ticked Key.</div>}
        {ixs.length > 0 && <table className="dbx-tbl dbx-edit-tbl">
          <thead><tr><th>Name</th><th>Columns</th><th>Unique</th><th /></tr></thead>
          <tbody>{ixs.map((x) => (
            <tr key={x.k} className={x.drop ? "gone" : undefined}>
              <td><input className="input mono" value={x.name} disabled={x.drop} spellCheck={false} onChange={(e) => setIx(x.k, { name: e.target.value })} /></td>
              <td><input className="input mono" value={x.cols} disabled={x.drop} spellCheck={false} placeholder="a, b" title="Its columns in order, by their names above" onChange={(e) => setIx(x.k, { cols: e.target.value })} /></td>
              <td><input type="checkbox" checked={!!x.unique} disabled={x.drop} onChange={(e) => setIx(x.k, { unique: e.target.checked })} /></td>
              <td><button type="button" className="btn ghost xs" title={x.drop ? "Keep it" : x.orig ? "Drop it" : "Remove"} onClick={() => dropIx(x)}><Icon name={x.drop ? "refresh" : "trash"} size={12} /></button></td>
            </tr>
          ))}</tbody>
        </table>}
        <button type="button" className="btn ghost sm" onClick={() => setIxs((l) => [...l, { k: rowKey(), name: `${name.trim() || "t"}_idx${l.length + 1}`, cols: "" }])}><Icon name="plus" size={12} />Add index</button>
      </>}
      <div className="dbx-sqlprev">
        <div className="dbx-sqlprev-h">
          <Icon name="code" size={12} /><b>SQL preview</b>
          {!!plan?.sql.length && <span className="faint">{plan.sql.length} statement{plan.sql.length === 1 ? "" : "s"}</span>}
          <span className="spacer" />
          {!!plan?.sql.length && <button type="button" className="btn ghost xs" onClick={() => void copyText(planText, "the SQL")}><Icon name="copy" size={11} />Copy</button>}
        </div>
        {!plan ? <div className="faint">No changes yet — the SQL shows here as you edit.</div>
          : plan.err ? <div className="faint">{plan.err}</div>
          : !plan.sql.length ? <div className="faint">Nothing to change.</div>
          : <pre className="dbx-ddl">{planText}</pre>}
        {plan?.warnings.map((w, i) => <div key={i} className="hint">{w}</div>)}
      </div>
      {err && <div style={{ marginTop: 12 }}><ErrLine err={err} /></div>}
      <div className="dbx-struct-foot">
        <span className="faint">{creating ? "A new table" : dirty ? "Unsaved changes" : "No changes"}{plan?.sql.length ? ` · ${plan.sql.length} statement${plan.sql.length === 1 ? "" : "s"}` : ""}</span>
        <span className="spacer" />
        <button type="button" className="btn" disabled={busy} onClick={onCancel}>Cancel</button>
        <button type="button" className={"btn primary" + (conn.prod ? " danger" : "")} disabled={busy || !name.trim() || (!creating && !dirty)} title="Asks before it runs the SQL above" onClick={() => void review()}>
          <Icon name="check" size={12} />{busy ? "Applying…" : creating ? "Create…" : "Apply…"}
        </button>
      </div>
    </div>
  );
}

type NewTableAt = { conn: VaultEntry; schema: string; database?: string };
/** "New table…" in the tree: opens the structure editor for a table not made yet (set by NewTableHost while the screen is up). */
let openNewTable: (at: NewTableAt) => void = () => {};
function NewTableHost() {
  const [at, setAt] = useState<NewTableAt>();
  useEffect(() => { openNewTable = setAt; return () => { openNewTable = () => {}; }; }, []);
  if (!at) return null;
  return (
    <Dialog wide plain className="dbx-struct-dlg" title={`New table in ${at.database ? at.database + " · " : ""}${at.schema}`} onClose={() => setAt(undefined)} foot={null}>
      <StructureEditor conn={at.conn} schema={at.schema} database={at.database} onCancel={() => setAt(undefined)}
        onDone={(name) => { setAt(undefined); refreshTree(at.conn.id, at.database); useDB.getState().openTable(at.conn.id, at.schema, name, "structure", at.database); }} />
    </Dialog>
  );
}

type DiffAt = { conn: VaultEntry; schema: string; database?: string };
/** "Compare with…" in the tree: opens the schema diff with that schema as the source (set by SchemaDiffHost while the screen is up). */
let openSchemaDiff: (at: DiffAt) => void = () => {};
function SchemaDiffHost() {
  const [at, setAt] = useState<DiffAt>();
  useEffect(() => { openSchemaDiff = setAt; return () => { openSchemaDiff = () => {}; }; }, []);
  return at ? <SchemaDiffDialog key={at.conn.id + "/" + (at.database ?? "") + "/" + at.schema} at={at} onClose={() => setAt(undefined)} /> : null;
}

const DIFF_MARK: Record<DBTableDiff["status"], string> = { added: "+", removed: "−", changed: "~", same: "=" };
const DIFF_TITLE: Record<DBTableDiff["status"], string> = {
  added: "Only in the source: made in the target", removed: "Only in the target: dropped when ticked",
  changed: "In both, not alike: the target changed to match", same: "Alike",
};

/** One side of a schema diff: a connection of the engine, its database (PostgreSQL) and a schema. */
function SidePick({ label, side, driver, onChange }: { label: string; side: DBSyncSide; driver?: DBDriver; onChange(s: DBSyncSide): void }) {
  const conns = dbConns(useVault((v) => v.list)).filter((e) => e.driver === driver);
  const [dbs, setDbs] = useState<string[]>([]);
  const [schemas, setSchemas] = useState<string[]>([]);
  useEffect(() => {
    let live = true;
    if (driver === "postgres" && side.conn) api.dbDatabases(side.conn).then((l) => { if (live) setDbs(l); }, () => {});
    else setDbs([]);
    return () => { live = false; };
  }, [side.conn, driver]);
  useEffect(() => {
    if (!side.conn) return;
    let live = true;
    setSchemas([]);
    api.dbTree(side.conn, side.database ?? "").then((t) => { if (live) setSchemas(t.filter((s) => !s.system).map((s) => s.name)); }, () => {});
    return () => { live = false; };
  }, [side.conn, side.database]);
  return (
    <div className="dbx-diff-side">
      <span className="vault-lbl">{label}</span>
      <div className="dbx-row">
        <Select value={side.conn} onChange={(v) => onChange({ conn: v, schema: "" })} options={conns.map((c) => ({ value: c.id, label: c.name }))} />
        {dbs.length > 0 && <Select className="mono" value={side.database ?? ""} onChange={(v) => onChange({ ...side, database: v || undefined, schema: "" })}
          options={[{ value: "", label: "(the connection's)" }, ...dbs.map((d) => ({ value: d, label: d }))]} />}
        <Select className="mono" value={side.schema} onChange={(v) => onChange({ ...side, schema: v })}
          options={[{ value: "", label: schemas.length ? "schema…" : "reading…", disabled: true }, ...schemas.map((s) => ({ value: s, label: s }))]} />
      </div>
    </div>
  );
}

/** Two schemas compared (the same engine): the tables only in one or not alike, each with what the target needs and both DDLs;
 *  the tables ticked deploy to the target — the plan shown first, run once confirmed. */
function SchemaDiffDialog({ at, onClose }: { at: DiffAt; onClose(): void }) {
  const driver = at.conn.driver as DBDriver;
  const [src, setSrc] = useState<DBSyncSide>({ conn: at.conn.id, database: at.database, schema: at.schema });
  const [dst, setDst] = useState<DBSyncSide>({ conn: at.conn.id, database: at.database, schema: "" });
  const [diff, setDiff] = useState<DBSchemaDiff>();
  const [picks, setPicks] = useState<Set<string>>(new Set());
  const [cur, setCur] = useState<string>();
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState<"compare" | "deploy">();
  const [err, setErr] = useState<string>();
  const ac = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => ac.current?.abort(), []);
  const same = src.conn === dst.conn && (src.database ?? "") === (dst.database ?? "") && src.schema === dst.schema;
  const ready = !!src.schema && !!dst.schema && !same;
  const compare = async () => {
    ac.current?.abort();
    const c = (ac.current = new AbortController());
    setBusy("compare");
    setErr(undefined);
    try {
      const d = await api.dbDiffSchema({ src, dst }, c.signal);
      if (c.signal.aborted) return;
      setDiff(d);
      setPicks(new Set(d.tables.filter((t) => t.status === "added" || t.status === "changed").map((t) => t.name)));
      setCur(d.tables.find((t) => t.status !== "same")?.name);
    } catch (e) { if (!isCancelled(e)) setErr(errMsg(e)); } finally { if (ac.current === c) setBusy(undefined); }
  };
  const moved = (set: (s: DBSyncSide) => void) => (s: DBSyncSide) => { set(s); setDiff(undefined); setErr(undefined); };
  const swap = () => { setSrc(dst); setDst(src); setDiff(undefined); };
  const toggle = (n: string) => setPicks((p) => { const q = new Set(p); if (q.has(n)) q.delete(n); else q.add(n); return q; });
  const deploy = async () => {
    const req: DBSyncReq = { src, dst, tables: [...picks] };
    const target = useVault.getState().list.find((e) => e.id === dst.conn);
    const where = `${target?.name ?? "the target"} · ${dst.database ? dst.database + " · " : ""}${dst.schema}`;
    setBusy("deploy");
    setErr(undefined);
    try {
      const plan = await api.dbPlanSync(req);
      if (!plan.statements.length) { useApp.getState().notify("Nothing to change" + (plan.warnings?.length ? " — " + plan.warnings.join(" ") : "")); return; }
      const drops = diff?.tables.filter((t) => t.status === "removed" && picks.has(t.name)).length ?? 0;
      const ok = await useApp.getState().confirm({
        title: target?.prod ? `Deploy to ${where} — a production database?` : `Deploy ${picks.size} table${picks.size === 1 ? "" : "s"} to ${where}?`,
        body: [...(plan.warnings ?? []), plan.rollbackComplete ? "History keeps the SQL that undoes it." : "History can't keep SQL that undoes all of it.",
          driver === "postgres" || driver === "sqlite" ? "It runs in one transaction — when a statement fails, nothing changes." : ""].filter(Boolean),
        code: plan.statements.map((s) => s.text || s.sql), ok: "Deploy", danger: !!target?.prod || drops > 0 || plan.statements.some((s) => !!s.fatal),
      });
      if (!ok) return;
      await api.dbSync(req).finally(() => void useDB.getState().loadHistory());
      useApp.getState().notify(`Deployed to ${where}`);
      refreshTree(dst.conn, dst.database);
      await compare();
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const shown = diff ? diff.tables.filter((t) => all || t.status !== "same") : [];
  const sel = diff?.tables.find((t) => t.name === cur);
  return (
    <Dialog wide plain className="dbx-diff-dlg" title="Compare schemas" sub="What the target needs to be like the source — tick the tables to deploy; you see the SQL before it runs." onClose={onClose}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Close</button>
        <button type="button" className="btn primary" disabled={!diff || !picks.size || !!busy} onClick={() => void deploy()}>{busy === "deploy" ? "Deploying…" : `Review & deploy${picks.size ? ` (${picks.size})` : ""}…`}</button>
      </>}>
      <div className="dbx-diff-sides">
        <SidePick label="Source" side={src} driver={driver} onChange={moved(setSrc)} />
        <button type="button" className="btn ghost sm" title="Swap the source and the target" onClick={swap}>⇄</button>
        <SidePick label="Target (changed)" side={dst} driver={driver} onChange={moved(setDst)} />
        <button type="button" className="btn sm" disabled={!ready || busy === "compare"} title={same ? "Pick two different schemas" : undefined} onClick={() => void compare()}>{busy === "compare" ? "Comparing…" : "Compare"}</button>
      </div>
      {err && <ErrLine err={err} />}
      {busy === "compare" && !diff && <Loading text="Reading both schemas…" sub="Every table's columns, keys and indexes" />}
      {diff && <>
        <div className="dbx-diff-sum">
          {(["added", "changed", "removed", "same"] as const).map((s) => <span key={s} className={"dbx-diff-st " + s} title={DIFF_TITLE[s]}>{DIFF_MARK[s]} {diff.tables.filter((t) => t.status === s).length} {s}</span>)}
          <label className="dbx-check"><input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} /><span>Show unchanged</span></label>
        </div>
        {!!diff.renames?.length && <div className="hint">{diff.renames.map((r) => `${r.from} → ${r.to} looks like a rename (${Math.round(r.score * 100)}% of the columns alike) — rename ${r.from} in the target first, or it's dropped and ${r.to} made empty.`).join(" ")}</div>}
        <div className="dbx-diff">
          <div className="dbx-diff-list">
            {!shown.length && <div className="faint">The schemas are alike.</div>}
            {shown.map((t) => (
              <div key={t.name} className={"dbx-diff-row" + (cur === t.name ? " on" : "")} role="button" tabIndex={0} onClick={() => setCur(t.name)} onKeyDown={keyClick(() => setCur(t.name))}>
                <input type="checkbox" disabled={t.status === "same"} checked={picks.has(t.name)} title={t.status === "removed" ? "Drop it from the target" : undefined}
                  onClick={(e) => e.stopPropagation()} onChange={() => toggle(t.name)} />
                <span className={"dbx-diff-st " + t.status} title={DIFF_TITLE[t.status]}>{DIFF_MARK[t.status]}</span>
                <span className="mono grow ellipsis">{t.name}</span>
              </div>
            ))}
          </div>
          <div className="dbx-diff-detail">
            {!sel ? <div className="faint">Pick a table.</div> : <>
              {!!sel.changes?.length && <ul className="dbx-diff-changes mono">{sel.changes.map((c, i) => <li key={i} className={c[0] === "+" ? "add" : c[0] === "-" ? "del" : "mod"}>{c}</li>)}</ul>}
              <div className="dbx-diff-ddl">
                <div><div className="vault-lbl">Source</div><pre className="dbx-ddl">{sel.srcDdl || "— not there —"}</pre></div>
                <div><div className="vault-lbl">Target</div><pre className="dbx-ddl">{sel.dstDdl || "— not there —"}</pre></div>
              </div>
            </>}
          </div>
        </div>
      </>}
    </Dialog>
  );
}

/** "Compare data with…" on a table: its rows against another table's (set by CompareHost while the screen is up). */
let openCompare: (at: ImportAt) => void = () => {};
function CompareHost() {
  const [at, setAt] = useState<ImportAt>();
  useEffect(() => { openCompare = setAt; return () => { openCompare = () => {}; }; }, []);
  return at ? <CompareDialog key={at.conn.id + "/" + (at.database ?? "") + "/" + at.schema + "/" + (at.table ?? "")} at={at} onClose={() => setAt(undefined)} /> : null;
}

const SHOWN_DIFFS = 200;

/** A table's rows against another's (the same engine), by key: only in the source, only in the target, not alike — in full, or sampled
 *  when big. Compared in full, the target can be made like the source through the grid's save (its plan shown first, one transaction). */
function CompareDialog({ at, onClose }: { at: ImportAt; onClose(): void }) {
  const driver = at.conn.driver as DBDriver;
  const src = { conn: at.conn.id, database: at.database, schema: at.schema };
  const srcTable = at.table ?? "";
  const [dst, setDst] = useState<DBSyncSide>({ conn: at.conn.id, database: at.database, schema: "" });
  const [dstTable, setDstTable] = useState("");
  const [tables, setTables] = useState<string[]>([]);
  const [res, setRes] = useState<DBCompareRes>();
  const [busy, setBusy] = useState<"compare" | "sync">();
  const [err, setErr] = useState<string>();
  const [tab, setTab] = useState<"added" | "removed" | "modified">("modified");
  const [doAdd, setDoAdd] = useState(true);
  const [doUpd, setDoUpd] = useState(true);
  const [doDel, setDoDel] = useState(false);
  const ac = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => ac.current?.abort(), []);
  useEffect(() => {
    setTables([]);
    setDstTable("");
    if (!dst.conn || !dst.schema) return;
    let live = true;
    api.dbTree(dst.conn, dst.database ?? "").then((t) => {
      if (!live) return;
      const l = (t.find((s) => s.name === dst.schema)?.objects ?? []).filter((o) => o.kind === "table").map((o) => o.name);
      setTables(l);
      if (l.includes(srcTable)) setDstTable(srcTable);
    }, (e) => { if (live) setErr(errMsg(e)); });
    return () => { live = false; };
  }, [dst.conn, dst.database, dst.schema, srcTable]);
  const same = dst.conn === src.conn && (dst.database ?? "") === (src.database ?? "") && dst.schema === src.schema && dstTable === srcTable;
  const compare = async () => {
    ac.current?.abort();
    const c = (ac.current = new AbortController());
    setBusy("compare"); setErr(undefined);
    try {
      const r = await api.dbCompare({ src, dst, srcTable, dstTable }, c.signal);
      if (c.signal.aborted) return;
      setRes(r);
      setTab(r.modifiedN ? "modified" : r.addedN ? "added" : "removed");
    } catch (e) { if (!isCancelled(e)) setErr(errMsg(e)); } finally { if (ac.current === c) setBusy(undefined); }
  };
  /** The target made like the source: the grid's edits from the differences, its plan shown, then saved in one transaction. */
  const sync = async () => {
    if (!res) return;
    const target = useVault.getState().list.find((e) => e.id === dst.conn);
    const names = [...res.key, ...res.columns], k = res.key.length;
    const rowMap = (r: DBValue[]) => Object.fromEntries(names.map((n, i) => [n, r[i]]));
    const keyMap = (v: DBValue[]) => Object.fromEntries(res.key.map((n, i) => [n, v[i]]));
    const edits: DBEdit[] = [
      ...(doDel ? res.removed.map((r) => ({ op: "delete" as const, key: keyMap(r.slice(0, k)), old: rowMap(r) })) : []),
      ...(doUpd ? res.modified.map((m) => ({ op: "update" as const, key: keyMap(m.key), values: Object.fromEntries(m.changes.map((c) => [c.column, c.src])), old: Object.fromEntries(m.changes.map((c) => [c.column, c.dst])) })) : []),
      ...(doAdd ? res.added.map((r) => ({ op: "insert" as const, values: rowMap(r) })) : []),
    ];
    if (!edits.length) return;
    const req: DBEditReq = { database: dst.database, schema: dst.schema, table: dstTable, edits };
    setBusy("sync"); setErr(undefined);
    try {
      const plan = await api.dbPlanEdits(dst.conn, req);
      const code = plan.statements.slice(0, 20).map((s) => s.text || s.sql);
      if (plan.statements.length > 20) code.push(`… and ${plan.statements.length - 20} more`);
      const ok = await useApp.getState().confirm({
        title: target?.prod ? `Change ${dstTable} on ${target.name} — a production database?` : `Make ${dstTable} like ${srcTable}?`,
        body: [`${edits.length} change${edits.length === 1 ? "" : "s"} in one transaction — when one fails, nothing is saved.`, ...(plan.warnings ?? []),
          plan.rollbackComplete ? "History keeps the SQL that undoes it." : "Some changes can't be undone from History."],
        code, ok: "Save", danger: !!target?.prod || (doDel && res.removedN > 0),
      });
      if (!ok) return;
      const n = await api.dbApply(dst.conn, req).finally(() => void useDB.getState().loadHistory());
      useApp.getState().notify(`Saved — ${n} row${n === 1 ? "" : "s"} changed in ${dstTable}`);
      for (const t of useDB.getState().tabs) if (t.kind === "table" && t.conn === dst.conn && t.schema === dst.schema && t.table === dstTable) tableViews.delete(t.id);
      await compare();
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const cell = (v: DBValue) => (v === null ? <span className="dbx-null">NULL</span> : clip(cellText(v)));
  const rowsTable = (rows: DBValue[][]) => res && (
    <table className="dbx-tbl"><thead><tr>{[...res.key, ...res.columns].map((c) => <th key={c}>{c}</th>)}</tr></thead>
      <tbody>{rows.slice(0, SHOWN_DIFFS).map((r, i) => <tr key={i}>{r.map((v, j) => <td key={j} className="mono">{cell(v)}</td>)}</tr>)}</tbody></table>
  );
  const canSync = !!res && !res.sampled && !res.cut && res.addedN + res.removedN + res.modifiedN > 0;
  return (
    <Dialog wide plain className="dbx-diff-dlg" title={`Compare the data of ${at.schema}.${srcTable}`} sub="Its rows against a table's of another schema or connection, by key — nothing changes until you save."
      onClose={onClose}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Close</button>
        {canSync && <button type="button" className="btn primary" disabled={!!busy || (!doAdd && !doUpd && !doDel)} onClick={() => void sync()}>{busy === "sync" ? "Saving…" : "Make the target like the source…"}</button>}
      </>}>
      <div className="dbx-diff-sides">
        <div className="dbx-diff-side"><span className="vault-lbl">Source</span><span className="mono">{at.conn.name} · {at.database ? at.database + " · " : ""}{at.schema}.{srcTable}</span></div>
        <SidePick label="Target" side={dst} driver={driver} onChange={(s) => { setDst(s); setRes(undefined); }} />
        <div className="dbx-diff-side"><span className="vault-lbl">Table</span>
          <Select className="mono" value={dstTable} onChange={(v) => { setDstTable(v); setRes(undefined); }}
            options={[{ value: "", label: dst.schema ? "table…" : "pick a schema", disabled: true }, ...tables.map((t) => ({ value: t, label: t }))]} /></div>
        <button type="button" className="btn sm" disabled={!dst.schema || !dstTable || same || busy === "compare"} title={same ? "That's the same table" : undefined} onClick={() => void compare()}>{busy === "compare" ? "Comparing…" : "Compare"}</button>
      </div>
      {err && <ErrLine err={err} />}
      {busy === "compare" && !res && <Loading text="Comparing the rows…" sub="Read by key on both sides" />}
      {res && <>
        <div className="dbx-diff-sum">
          <span>{res.srcRows.toLocaleString()} rows in the source, {res.dstRows.toLocaleString()} in the target · by key ({res.key.join(", ")})</span>
          <span className="dbx-diff-st added">+ {res.addedN.toLocaleString()} only in the source</span>
          <span className="dbx-diff-st removed">− {res.removedN.toLocaleString()} only in the target</span>
          <span className="dbx-diff-st changed">~ {res.modifiedN.toLocaleString()} different</span>
          <span className="dbx-diff-st same">= {res.same.toLocaleString()} alike</span>
        </div>
        {res.sampled && <div className="hint">Sampled {res.looked.toLocaleString()} rows of each side ({(res.confidence * 100).toFixed(res.confidence < 0.01 ? 2 : 1)}% of the larger) — the counts are the sample's, not every row's. Saving needs a compare in full.</div>}
        {res.cut && <div className="hint">More differences than the lists hold — the counts are right; save after fixing some, or compare again.</div>}
        {!!res.skipped?.length && <div className="hint">Not compared: {res.skipped.join(", ")} (binary, or on one side only).</div>}
        <Seg value={tab} onChange={setTab} options={[{ v: "modified", label: `Different ${res.modifiedN}` }, { v: "added", label: `Only in the source ${res.addedN}` }, { v: "removed", label: `Only in the target ${res.removedN}` }]} />
        <div className="dbx-found-rows" style={{ maxHeight: "44vh", margin: "8px 0" }}>
          {tab === "added" ? (res.added.length ? rowsTable(res.added) : <div className="faint">None.</div>)
            : tab === "removed" ? (res.removed.length ? rowsTable(res.removed) : <div className="faint">None.</div>)
            : res.modified.length ? (
              <table className="dbx-tbl"><thead><tr><th>{res.key.join(", ")}</th><th>Column</th><th>Source</th><th>Target</th></tr></thead>
                <tbody>{res.modified.slice(0, SHOWN_DIFFS).flatMap((m, i) => m.changes.map((c, j) => (
                  <tr key={i + "/" + j}><td className="mono">{j === 0 ? m.key.map((v) => cellText(v)).join(", ") : ""}</td><td className="mono">{c.column}</td><td className="mono">{cell(c.src)}</td><td className="mono">{cell(c.dst)}</td></tr>
                )))}</tbody></table>
            ) : <div className="faint">None.</div>}
        </div>
        {canSync && <div className="dbx-row dbx-imp-opts">
          <label className="dbx-check"><input type="checkbox" checked={doAdd} onChange={(e) => setDoAdd(e.target.checked)} /><span>Add the rows only in the source</span></label>
          <label className="dbx-check"><input type="checkbox" checked={doUpd} onChange={(e) => setDoUpd(e.target.checked)} /><span>Update the rows that differ</span></label>
          <label className="dbx-check"><input type="checkbox" checked={doDel} onChange={(e) => setDoDel(e.target.checked)} /><span>Delete the rows only in the target</span></label>
        </div>}
      </>}
    </Dialog>
  );
}

/** "Transfer to…" in the tree: copies that schema's tables into another (set by TransferHost while the screen is up). */
let openTransfer: (at: DiffAt, recipe?: DBRecipe) => void = () => {};
function TransferHost() {
  const [ask, setAsk] = useState<{ at: DiffAt; recipe?: DBRecipe }>();
  useEffect(() => { openTransfer = (at, recipe) => setAsk({ at, recipe }); return () => { openTransfer = () => {}; }; }, []);
  return ask ? <TransferDialog key={ask.at.conn.id + "/" + (ask.at.database ?? "") + "/" + ask.at.schema + "/" + (ask.recipe?.id ?? "")} at={ask.at} recipe={ask.recipe} onClose={() => setAsk(undefined)} /> : null;
}

/** Tables copied into another schema of the same engine, through the reviewed path: pick → analyze → review → run.
 *  The run belongs to the backend (Data operations): closing this does not stop it, Stop does, and the batches committed stay. */
function TransferDialog({ at, recipe, onClose }: { at: DiffAt; recipe?: DBRecipe; onClose(): void }) {
  const driver = at.conn.driver as DBDriver;
  const [src, setSrc] = useState<DBSyncSide>(recipe?.src ?? { conn: at.conn.id, database: at.database, schema: at.schema });
  const [dst, setDst] = useState<DBSyncSide>(recipe?.dst ?? { conn: at.conn.id, database: at.database, schema: "" });
  const [names, setNames] = useState<string[]>([]);
  const [picked, setPicked] = useState<string[] | undefined>();
  const [pairs, setPairs] = useState<{ source: string; target: string }[] | undefined>(recipe?.tables ?? undefined);
  const [schemaPolicy, setSchemaPolicy] = useState<DBTransferSchemaPolicy>(recipe?.options?.schemaPolicy ?? "existing_only");
  const [writePolicy, setWritePolicy] = useState<DBTransferWritePolicy>(recipe?.options?.writePolicy ?? "insert");
  const [step, setStep] = useState<"pick" | "review" | "run">("pick");
  const [plan, setPlan] = useState<DBAnalyzeTransferRes>();
  const [run, setRun] = useState<DBOperationRun>();
  const [busy, setBusy] = useState<"analyze" | "start" | "stop" | "save">();
  const [recipeRef, setRecipeRef] = useState(recipe ? { id: recipe.id, revision: recipe.revision } : undefined);
  const [recipeName, setRecipeName] = useState(recipe?.name ?? "");
  const [err, setErr] = useState<string>();
  const request = useRef(""); // the start request's id: a retry after a failed start is the same run
  const told = useRef<string | undefined>(undefined); // the run whose end was already announced
  useEffect(() => {
    setNames([]);
    setPicked(undefined);
    if (!src.conn || !src.schema) return;
    let live = true;
    api.dbTree(src.conn, src.database ?? "").then((t) => { if (live) setNames((t.find((s) => s.name === src.schema)?.objects ?? []).filter((o) => o.kind === "table").map((o) => o.name)); }, (e) => { if (live) setErr(errMsg(e)); });
    return () => { live = false; };
  }, [src.conn, src.database, src.schema]);
  /** Anything the plan was reviewed against changed: the plan is dropped, never run against another selection. */
  const reviewed = (change: () => void) => { change(); setPlan(undefined); setRun(undefined); setStep("pick"); request.current = ""; setRecipeRef(undefined); setPairs(undefined); setErr(undefined); };
  const same = src.conn === dst.conn && (src.database ?? "") === (dst.database ?? "") && src.schema === dst.schema;
  const n = pairs?.length ?? picked?.length ?? names.length;
  const ready = !same && !!src.schema && !!dst.schema && n > 0;
  const assessment = plan?.assessment;
  const blocked = !!plan && !plan.planId;
  const ddl = (assessment?.tables ?? []).flatMap((t) => t.ddl ?? []);
  const issues = [...(assessment?.issues ?? []), ...(assessment?.tables ?? []).flatMap((t) => t.issues ?? [])];
  const running = !!run && !OP_ENDED.has(run.state);
  const connName = (id: string) => useVault.getState().list.find((e) => e.id === id)?.name ?? id;
  useEffect(() => {
    if (!run || !running) return;
    const id = run.id;
    const tick = window.setInterval(() => void api.dbOperation(id).then((next) => setRun((cur) => (cur && cur.id === next.id ? next : cur)), () => {}), 800);
    return () => window.clearInterval(tick);
  }, [run?.id, running]);
  useEffect(() => {
    if (!run || !OP_ENDED.has(run.state) || told.current === run.id) return;
    told.current = run.id;
    if (run.state !== "succeeded" && run.state !== "succeeded_with_warnings") return;
    const where = `${connName(run.dst.conn)} · ${run.dst.database ? run.dst.database + " · " : ""}${run.dst.schema}`;
    useApp.getState().notify(`Transferred into ${where}: ${run.inserted.toLocaleString()} inserted, ${run.updated.toLocaleString()} updated, ${run.skipped.toLocaleString()} skipped`);
    refreshTree(run.dst.conn, run.dst.database);
  }, [run]);
  const analyze = async () => {
    setBusy("analyze");
    setErr(undefined);
    try {
      const tables = pairs ?? (picked ?? names).map((t) => ({ source: t, target: t }));
      const res = await api.dbAnalyzeTransfer({ src, dst, tables, options: { schemaPolicy, writePolicy }, ...(recipeRef ? { recipeId: recipeRef.id, recipeRevision: recipeRef.revision } : {}) });
      setPlan(res);
      setStep("review");
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const start = async () => {
    if (!plan?.planId) return;
    const target = useVault.getState().list.find((e) => e.id === dst.conn);
    const where = `${target?.name ?? "the target"} · ${dst.database ? dst.database + " · " : ""}${dst.schema}`;
    const ok = await useApp.getState().confirm({
      title: target?.prod ? `Transfer into ${where} — a production database?` : `Transfer ${n} table${n === 1 ? "" : "s"} into ${where}?`,
      body: [
        "The plan was reviewed against both schemas as they were just now; if either changed, the run stops before writing.",
        writePolicy === "insert" ? "Rows are added; a key already there stops the run." : writePolicy === "insert_skip_existing" ? "Rows are added; a row whose key is there already is kept, and counted skipped." : writePolicy === "merge" ? "Rows are added; a row whose key is there already is updated only where a mapped value differs." : "Every row of the target table is deleted first, then the source's rows are added — in one transaction, so a failure or Stop restores the old rows.",
        writePolicy === "replace_table" ? "Replace runs one table at a time in this phase." : "Rows go in batches of up to 500, each saved on its own: when one fails or you stop, the batches before it stay.",
      ],
      ok: "Run", danger: !!target?.prod || writePolicy === "merge" || writePolicy === "replace_table",
    });
    if (!ok) return;
    request.current ||= crypto.randomUUID();
    setBusy("start");
    setErr(undefined);
    try {
      const r = await api.dbStartOperation({ planId: plan.planId, digest: plan.plan.digest ?? "", requestId: request.current });
      setRun(r);
      setStep("run");
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const saveRecipe = async () => {
    const name = (await askText(window.innerWidth / 2 - 140, window.innerHeight / 2, "Save this transfer as a recipe", "a name", recipeName))?.trim();
    if (!name) return;
    setBusy("save");
    setErr(undefined);
    try {
      const saved = await api.dbSaveRecipe({
        id: recipeRef?.id ?? "", version: 0, revision: 0, kind: "transfer", name,
        createdAt: 0, updatedAt: 0, src, dst,
        tables: pairs ?? (picked ?? names).map((t) => ({ source: t, target: t })),
        options: { schemaPolicy, writePolicy },
      });
      setRecipeRef({ id: saved.id, revision: saved.revision });
      setRecipeName(saved.name);
      useApp.getState().notify(`Saved the recipe “${saved.name}” · revision ${saved.revision}`);
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const stop = async () => {
    if (!run) return;
    setBusy("stop");
    try { setRun(await api.dbCancelOperation(run.id)); } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  return (
    <Dialog wide plain className="dbx-struct-dlg"
      title={step === "review" ? "Review the transfer" : step === "run" ? "Transfer running" : "Transfer tables"}
      sub={step === "pick" ? "From one schema to another of the same engine — another schema, database or connection. Nothing is written until you review the plan and run it."
        : step === "review" ? "What the analyzer read just now. Changing anything here drops the plan; a run stops before writing if either schema changed since."
        : "The run belongs to the backend: closing this window does not stop it. Stop asks it to stop; the batches already committed stay."}
      onClose={onClose}
      foot={<>
        {step === "pick" && <>
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button type="button" className="btn primary" disabled={!ready || busy === "analyze"} onClick={() => void analyze()}>{busy === "analyze" ? "Analyzing…" : "Analyze…"}</button>
        </>}
        {step === "review" && <>
          <button type="button" className="btn" onClick={() => { setStep("pick"); setPlan(undefined); }}>Back</button>
          <button type="button" className="btn" disabled={busy === "save"} onClick={() => void saveRecipe()}>{busy === "save" ? "Saving…" : "Save as recipe…"}</button>
          <button type="button" className="btn primary" disabled={blocked || ddl.length > 0 || busy === "start"} onClick={() => void start()}>{busy === "start" ? "Starting…" : "Run…"}</button>
        </>}
        {step === "run" && <>
          {running && <button type="button" className="btn" onClick={onClose}>Close</button>}
          <button type="button" className="btn" disabled={!running || busy === "stop"} onClick={() => void stop()}>{busy === "stop" ? "Stopping…" : "Stop"}</button>
          <button type="button" className="btn primary" disabled={running} onClick={onClose}>Done</button>
        </>}
      </>}>
      {step !== "run" && <>
        <div className="dbx-diff-sides">
          <SidePick label="From" side={src} driver={driver} onChange={(s) => reviewed(() => setSrc(s))} />
          <button type="button" className="btn ghost sm" title="Swap them" onClick={() => reviewed(() => { setSrc(dst); setDst(src); })}>⇄</button>
          <SidePick label="Into" side={dst} driver={driver} onChange={(s) => reviewed(() => setDst(s))} />
        </div>
        {same && !!dst.schema && <div className="hint">Pick two different schemas.</div>}
        <div className="dbx-row dbx-imp-opts">
          <label className="f"><span className="vault-lbl">Rows</span>
            <Select value={writePolicy} disabled={step === "review"} onChange={(v) => reviewed(() => setWritePolicy(v as DBTransferWritePolicy))}
              options={[{ value: "insert", label: "add; a key already there stops" }, { value: "insert_skip_existing", label: "add; keep a row already there" }, { value: "merge", label: "add; update a row already there" }, { value: "replace_table", label: "replace every row of the target" }]} /></label>
          <label className="f"><span className="vault-lbl">Target tables</span>
            <Select value={schemaPolicy} disabled={step === "review"} onChange={(v) => reviewed(() => setSchemaPolicy(v as DBTransferSchemaPolicy))}
              options={[{ value: "existing_only", label: "must exist" }, { value: "add_missing_columns", label: "add missing columns (review)" }, { value: "create_missing", label: "create missing tables (review)" }]} /></label>
        </div>
        {step === "pick" && <>
          <div className="vault-lbl" style={{ margin: "8px 0 4px" }}>Tables — {n} of {names.length}</div>
          {names.length ? <Checklist names={names} picked={pairs ? pairs.map((t) => t.source) : picked} onChange={(p) => reviewed(() => setPicked(p))} /> : <div className="faint">{src.schema ? "Reading the tables…" : "Pick the schema to copy from."}</div>}
        </>}
      </>}
      {step === "review" && plan && <>
        <div className="dbx-diff-sum">
          <span>{n} table{n === 1 ? "" : "s"} · {connName(src.conn)} · {src.schema} → {connName(dst.conn)} · {dst.schema}</span>
          <span className={blocked ? "dbx-diff-st removed" : "dbx-diff-st same"}>{blocked ? "Blocked" : "Ready"}</span>
        </div>
        {writePolicy === "replace_table" && <div className="hint">Replace: every row of the target table is deleted in the same transaction as the load — a failure or Stop restores them.</div>}
        <table className="dbx-tbl">
          <thead><tr><th>Table</th><th>State</th><th>Columns</th></tr></thead>
          <tbody>{(assessment?.tables ?? []).map((t) => (
            <tr key={t.sourceName + "/" + t.targetName}>
              <td className="mono">{t.sourceName} → {t.targetName}</td>
              <td>{t.state}</td>
              <td className="faint">
                {!!(t.missingColumns ?? []).length && <>missing at the target: {(t.missingColumns ?? []).join(", ")}<br /></>}
                {!!(t.extraColumns ?? []).length && <>only at the target: {(t.extraColumns ?? []).join(", ")}</>}
                {!(t.missingColumns ?? []).length && !(t.extraColumns ?? []).length && "same names"}
              </td>
            </tr>
          ))}</tbody>
        </table>
        {!!issues.length && (
          <table className="dbx-tbl">
            <thead><tr><th>Code</th><th>Where</th><th>What</th></tr></thead>
            <tbody>{issues.map((i, k) => (
              <tr key={k}>
                <td className="mono">{i.code}<div className="faint">{i.severity}</div></td>
                <td className="mono">{[i.side, i.scope, i.column].filter(Boolean).join(" · ") || "—"}</td>
                <td>{i.message}</td>
              </tr>
            ))}</tbody>
          </table>
        )}
        {!!ddl.length && <>
          <div className="hint">The target needs these schema changes. They are not run with the data: apply them on the target, then analyze again.</div>
          <pre className="dbx-text">{ddl.map((d) => d.sql).join("\n\n")}</pre>
          <button type="button" className="btn sm" onClick={() => void copyText(ddl.map((d) => d.sql).join("\n\n"), "the schema changes")}>Copy the SQL</button>
        </>}
        {blocked && <div className="hint">A blocked plan cannot run. Fix what the issues name, then analyze again.</div>}
      </>}
      {step === "run" && run && <OperationReport run={run} connName={connName} />}
      {err && <div style={{ marginTop: 8 }}><ErrLine err={err} /></div>}
    </Dialog>
  );
}

/** "Generate data…" in a table's menu: a seed recipe, analyzed and previewed. Nothing is written yet. */
let openSeed: (at: DiffAt & { table: string }, recipe?: DBRecipe) => void = () => {};
function SeedHost() {
  const [ask, setAsk] = useState<{ at: DiffAt & { table: string }; recipe?: DBRecipe }>();
  useEffect(() => { openSeed = (at, recipe) => setAsk({ at, recipe }); return () => { openSeed = () => {}; }; }, []);
  return ask ? <SeedDialog key={ask.at.conn.id + "/" + (ask.at.database ?? "") + "/" + ask.at.schema + "/" + ask.at.table + "/" + (ask.recipe?.id ?? "")} at={ask.at} recipe={ask.recipe} onClose={() => setAsk(undefined)} /> : null;
}

/** "Subset of…" in a table's menu: the rows that table needs and the parents their keys point at, read and previewed. Nothing is written. */
let openSubset: (at: DiffAt & { table: string }) => void = () => {};
function SubsetHost() {
  const [at, setAt] = useState<DiffAt & { table: string }>();
  useEffect(() => { openSubset = setAt; return () => { openSubset = () => {}; }; }, []);
  return at ? <SubsetDialog key={at.conn.id + "/" + (at.database ?? "") + "/" + at.schema + "/" + at.table} at={at} onClose={() => setAt(undefined)} /> : null;
}

/** A subset recipe: the root's rows, a mode per real foreign key, and the caps the read must respect.
 *  The analyzer refuses a relation that is not a constraint; a cap that cuts the closure is reported, never hidden. */
function SubsetDialog({ at, onClose }: { at: DiffAt & { table: string }; onClose(): void }) {
  const [info, setInfo] = useState<DBTableInfo>();
  const [siblings, setSiblings] = useState<string[]>([]);
  const [limit, setLimit] = useState("");
  const [orderBy, setOrderBy] = useState("");
  const [maxRows, setMaxRows] = useState("50000");
  const [maxDepth, setMaxDepth] = useState("8");
  const [parents, setParents] = useState<Record<string, DBSubsetRelationMode>>({});
  const [children, setChildren] = useState<string[]>([]);
  const [step, setStep] = useState<"pick" | "review">("pick");
  const [plan, setPlan] = useState<DBAnalyzeSubsetRes>();
  const [preview, setPreview] = useState<DBSubsetPreview>();
  const [busy, setBusy] = useState<"analyze" | "preview">();
  const [err, setErr] = useState<string>();
  useEffect(() => {
    let live = true;
    api.dbTable(at.conn.id, at.database ?? "", at.schema, at.table).then((i) => { if (live) setInfo(i); }, (e) => { if (live) setErr(errMsg(e)); });
    api.dbTree(at.conn.id, at.database ?? "").then((t) => {
      if (!live) return;
      setSiblings((t.find((s) => s.name === at.schema)?.objects ?? []).filter((o) => o.kind === "table" && o.name !== at.table).map((o) => o.name));
    }, () => {});
    return () => { live = false; };
  }, [at.conn.id, at.database, at.schema, at.table]);
  /** Anything the plan was reviewed against changed: the plan is dropped, never previewed against another recipe. */
  const reviewed = (change: () => void) => { change(); setPlan(undefined); setPreview(undefined); setStep("pick"); setErr(undefined); };
  const recipe = (): DBSubsetRequest => {
    const relations: DBSubsetRelation[] = (info?.foreignKeys ?? []).map((fk) => ({ from: at.table, to: fk.refTable, name: fk.name, mode: parents[fk.name] ?? "include_parents" }));
    for (const child of children) relations.push({ from: child, to: at.table, mode: "include_children" });
    const order = orderBy.split(",").map((s) => s.trim()).filter(Boolean);
    const n = Number(limit);
    return {
      schema: at.schema,
      roots: [{ table: at.table, ...(Number.isFinite(n) && n > 0 ? { limit: n } : {}), ...(order.length ? { orderBy: order } : {}) }],
      relations,
      caps: { maxRows: Number(maxRows) || 50000, maxDepth: Number(maxDepth) || 8 },
    };
  };
  const analyze = async () => {
    setBusy("analyze");
    setErr(undefined);
    try {
      const r = recipe();
      const res = await api.dbAnalyzeSubset({ side: { conn: at.conn.id, database: at.database, schema: at.schema }, tables: [...new Set([at.table, ...(r.relations ?? []).flatMap((x) => [x.from, x.to])])], recipe: r });
      setPlan(res);
      setPreview(undefined);
      setStep("review");
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const show = async () => {
    if (!plan?.planId) return;
    setBusy("preview");
    setErr(undefined);
    try { setPreview(await api.dbPreviewSubset({ planId: plan.planId, digest: plan.plan.digest ?? "", rowsPerTable: 10 })); } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const assessment = plan?.assessment;
  const blocked = !!plan && !plan.planId;
  const issues = [...(assessment?.issues ?? []), ...(assessment?.tables ?? []).flatMap((t) => t.issues ?? [])];
  const fks = info?.foreignKeys ?? [];
  return (
    <Dialog wide plain className="dbx-struct-dlg"
      title={step === "review" ? `Review the subset of ${at.table}` : `Subset of ${at.table}`}
      sub={step === "pick" ? "The rows picked here and the parents their keys point at. Reading only: the analysis and the preview write nothing."
        : "What the analyzer checked against the schema as it is now. A preview reads the closure; nothing is written."}
      onClose={onClose}
      foot={<>
        {step === "pick" && <>
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button type="button" className="btn primary" disabled={!info || busy === "analyze"} onClick={() => void analyze()}>{busy === "analyze" ? "Analyzing…" : "Analyze…"}</button>
        </>}
        {step === "review" && <>
          <button type="button" className="btn" onClick={() => setStep("pick")}>Back</button>
          <button type="button" className="btn" disabled={blocked || busy === "preview"} onClick={() => void show()}>{busy === "preview" ? "Reading…" : preview ? "Preview again" : "Preview…"}</button>
          <button type="button" className="btn primary" onClick={onClose}>Done</button>
        </>}
      </>}>
      {step === "pick" && <>
        <div className="dbx-row dbx-imp-opts">
          <label className="f"><span className="vault-lbl">Rows (none: every row)</span>
            <input className="input mono" inputMode="numeric" value={limit} onChange={(e) => reviewed(() => setLimit(e.target.value.replace(/\D/g, "")))} /></label>
          <label className="f"><span className="vault-lbl">Order by (needed with rows)</span>
            <input className="input mono" placeholder="id" value={orderBy} onChange={(e) => reviewed(() => setOrderBy(e.target.value))} /></label>
          <label className="f"><span className="vault-lbl">Row cap</span>
            <input className="input mono" inputMode="numeric" value={maxRows} onChange={(e) => reviewed(() => setMaxRows(e.target.value.replace(/\D/g, "")))} /></label>
          <label className="f"><span className="vault-lbl">Depth</span>
            <input className="input mono" inputMode="numeric" value={maxDepth} onChange={(e) => reviewed(() => setMaxDepth(e.target.value.replace(/\D/g, "")))} /></label>
        </div>
        <div className="vault-lbl" style={{ margin: "8px 0 4px" }}>Parents — every key a picked row points at is kept, unless excluded</div>
        {fks.length ? <table className="dbx-tbl">
          <thead><tr><th>Foreign key</th><th>Points at</th><th>Value</th></tr></thead>
          <tbody>{fks.map((fk) => <tr key={fk.name}>
            <td className="mono">{fk.name}<div className="faint">{fk.columns.join(", ")}</div></td>
            <td className="mono">{(fk.refSchema && fk.refSchema !== at.schema ? fk.refSchema + "." : "") + fk.refTable}<div className="faint">{fk.refColumns.join(", ")}</div></td>
            <td><Select sm value={parents[fk.name] ?? "include_parents"} onChange={(v) => reviewed(() => setParents((p) => ({ ...p, [fk.name]: v as DBSubsetRelationMode })))}
              options={[{ value: "include_parents", label: "keep the parents" }, { value: "exclude", label: "exclude" }]} /></td>
          </tr>)}</tbody>
        </table> : <div className="faint">{info ? "This table points at nothing." : "Reading the table…"}</div>}
        <div className="vault-lbl" style={{ margin: "8px 0 4px" }}>Children — taken only when picked; each needs a real foreign key to {at.table}</div>
        {siblings.length ? <Checklist names={siblings} picked={children} onChange={(p) => reviewed(() => setChildren(p ?? []))} /> : <div className="faint">No other table in {at.schema}.</div>}
        <div className="hint">A cap reached before the closure is complete is reported as incomplete, never as a smaller dataset. A table without a stable key blocks its traversal.</div>
      </>}
      {step === "review" && plan && <>
        <div className="dbx-diff-sum">
          <span className="mono">{at.table} · {(assessment?.tables ?? []).length} table{(assessment?.tables ?? []).length === 1 ? "" : "s"} · cap {(assessment?.caps?.maxRows ?? 0).toLocaleString()} rows · depth {assessment?.caps?.maxDepth ?? "—"}</span>
          <span className={blocked ? "dbx-diff-st removed" : "dbx-diff-st same"}>{blocked ? "Blocked" : "Ready"}</span>
        </div>
        {!!issues.length && <table className="dbx-tbl">
          <thead><tr><th>Code</th><th>Where</th><th>What</th></tr></thead>
          <tbody>{issues.map((i, k) => <tr key={k}>
            <td className="mono">{i.code}<div className="faint">{i.severity}</div></td>
            <td className="mono">{[i.table, i.scope, i.column].filter(Boolean).join(" · ") || "—"}</td>
            <td>{i.message}</td>
          </tr>)}</tbody>
        </table>}
        {blocked && <div className="hint">A blocked subset is not read. Fix what the issues name, then analyze again.</div>}
        <table className="dbx-tbl">
          <thead><tr><th>Table</th><th>Role</th><th>Key</th><th>Why it is here</th></tr></thead>
          <tbody>{(assessment?.tables ?? []).map((t) => <tr key={t.name}>
            <td className="mono">{t.name}</td>
            <td>{t.role}</td>
            <td className="mono faint">{(t.key ?? []).join(", ") || "—"}</td>
            <td>{t.reason}</td>
          </tr>)}</tbody>
        </table>
        {!!assessment?.cyclic && <div className="hint">The relations form a cycle; selection keeps a visited set, and the target must accept the load order.</div>}
        {preview && <>
          <div className="hint">{preview.complete ? `Read ${preview.totalRows.toLocaleString()} rows.` : "The preview stopped before the closure was complete — see the issues above."} {preview.totalBytes.toLocaleString()} bytes read.</div>
          {preview.tables.map((t) => <Fragment key={t.table}>
            <div className="dbx-diff-sum"><span className="mono">{t.table} · {t.role}</span><span>{t.rowsRead.toLocaleString()} row{t.rowsRead === 1 ? "" : "s"}{t.truncated ? ` · first ${t.rows.length} shown` : ""}</span></div>
            <div className="hint">{t.reason}</div>
            {!!t.rows.length && <table className="dbx-tbl">
              <thead><tr>{t.columns.map((c) => <th key={c} className="mono">{c}</th>)}</tr></thead>
              <tbody>{t.rows.map((r, i) => <tr key={i}>{r.values.map((v, k) => <td key={k} className="mono">{v === null ? <span className="faint">NULL</span> : String(v)}</td>)}</tr>)}</tbody>
            </table>}
            {!!(t.issues ?? []).length && <table className="dbx-tbl">
              <thead><tr><th>Code</th><th>What</th></tr></thead>
              <tbody>{(t.issues ?? []).map((i, k) => <tr key={k}><td className="mono">{i.code}</td><td>{i.message}</td></tr>)}</tbody>
            </table>}
          </Fragment>)}
        </>}
      </>}
      {err && <div style={{ marginTop: 8 }}><ErrLine err={err} /></div>}
    </Dialog>
  );
}

/** "Mask columns of…" in a table's menu: a rule per column, analyzed against the catalog and previewed with a key from Vault/Keychain. Nothing is written. */
let openMask: (at: DiffAt & { table: string }) => void = () => {};
function MaskHost() {
  const [at, setAt] = useState<DiffAt & { table: string }>();
  useEffect(() => { openMask = setAt; return () => { openMask = () => {}; }; }, []);
  return at ? <MaskDialog key={at.conn.id + "/" + (at.database ?? "") + "/" + at.schema + "/" + at.table} at={at} onClose={() => setAt(undefined)} /> : null;
}

const MASK_KINDS: { value: DBMaskKind | ""; label: string }[] = [
  { value: "", label: "leave it as it is" },
  { value: "redact", label: "one constant value" },
  { value: "null", label: "NULL" },
  { value: "synthetic", label: "a made-up value of the same type" },
  { value: "token", label: "a stable token (same value, same token)" },
  { value: "date_shift", label: "shift the date per entity" },
];
const MASK_CHARSETS = ["alnum", "lower", "upper", "digits", "hex"];
const MASK_UNITS = ["day", "hour", "minute", "second"];

function maskRule(table: string, column: string, kind: DBMaskKind): DBMaskRule {
  switch (kind) {
    case "redact": return { table, column, kind, constant: "[redacted]" };
    case "token": return { table, column, kind, length: 16, charset: "alnum" };
    case "synthetic": return { table, column, kind, length: 12, charset: "alnum" };
    case "date_shift": return { table, column, kind, days: 30, unit: "day" };
    default: return { table, column, kind };
  }
}

/** A masking recipe: one rule per column, a key reference, then the analyzer's review and a masked preview.
 *  Keys are not changed; a column that is part of a key is refused by the analyzer, never silently rewritten. */
function MaskDialog({ at, onClose }: { at: DiffAt & { table: string }; onClose(): void }) {
  const [info, setInfo] = useState<DBTableInfo>();
  const [rules, setRules] = useState<Record<string, DBMaskRule>>({});
  const [keyRef, setKeyRef] = useState("");
  const [step, setStep] = useState<"pick" | "review">("pick");
  const [plan, setPlan] = useState<DBAnalyzeMaskRes>();
  const [preview, setPreview] = useState<DBMaskPreview>();
  const [busy, setBusy] = useState<"analyze" | "preview" | "key">();
  const [err, setErr] = useState<string>();
  useEffect(() => {
    let live = true;
    api.dbTable(at.conn.id, at.database ?? "", at.schema, at.table).then((i) => { if (live) setInfo(i); }, (e) => { if (live) setErr(errMsg(e)); });
    return () => { live = false; };
  }, [at.conn.id, at.database, at.schema, at.table]);
  /** Anything the plan was reviewed against changed: the plan is dropped, never previewed against another recipe. */
  const reviewed = (change: () => void) => { change(); setPlan(undefined); setPreview(undefined); setStep("pick"); setErr(undefined); };
  const setKind = (c: DBColumn, kind: DBMaskKind | "") => reviewed(() => setRules((rs) => {
    const next = { ...rs };
    if (!kind) delete next[c.name];
    else next[c.name] = maskRule(at.table, c.name, kind);
    return next;
  }));
  const patch = (column: string, p: Partial<DBMaskRule>) => reviewed(() => setRules((rs) => ({ ...rs, [column]: { ...rs[column]!, ...p } })));
  const recipe = (): DBMaskRequest => ({
    schema: at.schema,
    ...(keyRef.trim() ? { keyRef: keyRef.trim() } : {}),
    rules: Object.values(rules),
  });
  const generateKey = async () => {
    setBusy("key");
    setErr(undefined);
    try { const r = await api.dbGenerateMaskKey({}); reviewed(() => setKeyRef(r.ref)); } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const analyze = async () => {
    setBusy("analyze");
    setErr(undefined);
    try {
      const res = await api.dbAnalyzeMask({ side: { conn: at.conn.id, database: at.database, schema: at.schema }, tables: [at.table], recipe: recipe() });
      setPlan(res);
      setPreview(undefined);
      setStep("review");
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const show = async () => {
    if (!plan?.planId) return;
    setBusy("preview");
    setErr(undefined);
    try { setPreview(await api.dbPreviewMask({ planId: plan.planId, digest: plan.plan.digest ?? "", rowsPerTable: 10 })); } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const exportMenu = (e: React.MouseEvent<HTMLButtonElement>) => {
    if (!plan?.planId) return;
    const b = e.currentTarget.getBoundingClientRect();
    const id = plan.planId, digest = plan.plan.digest ?? "";
    openMenu(b.left, b.bottom + 4, [
      { label: "As CSV…", run: () => void exportMask(id, digest, at.table, "csv") },
      { label: "As JSON…", run: () => void exportMask(id, digest, at.table, "json") },
      { label: "As JSON lines…", run: () => void exportMask(id, digest, at.table, "jsonl") },
      { label: "As INSERT statements…", run: () => void exportMask(id, digest, at.table, "sql") },
      { label: "As Markdown…", run: () => void exportMask(id, digest, at.table, "md") },
    ]);
  };
  const assessment = plan?.assessment;
  const blocked = !!plan && !plan.planId;
  const issues = [...(assessment?.issues ?? []), ...(assessment?.tables ?? []).flatMap((t) => t.issues ?? [])];
  const anyRules = Object.keys(rules).length > 0;
  return (
    <Dialog wide plain className="dbx-struct-dlg"
      title={step === "review" ? `Review masking ${at.table}` : `Mask columns of ${at.table}`}
      sub={step === "pick" ? "A rule per column. The analysis reads the catalog only; the preview applies the plan in memory. Neither writes."
        : "What the analyzer checked against the schema as it is now. The key is read from Vault/Keychain by reference."}
      onClose={onClose}
      foot={<>
        {step === "pick" && <>
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button type="button" className="btn primary" disabled={!info || !anyRules || busy === "analyze"} onClick={() => void analyze()}>{busy === "analyze" ? "Analyzing…" : "Analyze…"}</button>
        </>}
        {step === "review" && <>
          <button type="button" className="btn" onClick={() => setStep("pick")}>Back</button>
          <button type="button" className="btn" disabled={blocked || !keyRef.trim() || busy === "preview"} onClick={() => void show()}>{busy === "preview" ? "Masking…" : preview ? "Preview again" : "Preview…"}</button>
          <button type="button" className="btn" disabled={blocked || !keyRef.trim()} onClick={exportMenu}>Export masked…</button>
          <button type="button" className="btn primary" onClick={onClose}>Done</button>
        </>}
      </>}>
      {step === "pick" && <>
        <div className="dbx-row dbx-imp-opts">
          <label className="f"><span className="vault-lbl">Key reference (Vault/Keychain)</span>
            <div style={{ display: "flex", gap: 6 }}>
              <input className="input mono" placeholder="db-mask:…" value={keyRef} onChange={(e) => reviewed(() => setKeyRef(e.target.value))} />
              <button type="button" className="btn" disabled={busy === "key"} onClick={() => void generateKey()}>{busy === "key" ? "Creating…" : "Generate"}</button>
            </div>
          </label>
        </div>
        <div className="vault-lbl" style={{ margin: "8px 0 4px" }}>Columns — a key is never changed; the analyzer refuses one that is part of a key</div>
        {info ? <table className="dbx-tbl">
          <thead><tr><th>Column</th><th>Mask</th><th>Settings</th></tr></thead>
          <tbody>{info.columns.map((c) => {
            const rule = rules[c.name];
            const keyCol = !!(c.key || c.autoInc);
            return <tr key={c.name}>
              <td className="mono">{c.name}<div className="faint">{c.type}</div></td>
              <td>{keyCol ? <span className="faint">key — not changed</span> : <Select sm value={rule?.kind ?? ""} onChange={(v) => setKind(c, v as DBMaskKind | "")} options={MASK_KINDS} />}</td>
              <td>{rule && !keyCol && <div className="dbx-row dbx-imp-opts">
                {rule.kind === "redact" && <label className="f"><span className="vault-lbl">Value</span>
                  <input className="input mono" value={rule.constant ?? ""} onChange={(e) => patch(c.name, { constant: e.target.value })} /></label>}
                {(rule.kind === "token" || rule.kind === "synthetic") && <>
                  <label className="f"><span className="vault-lbl">Domain{rule.kind === "token" ? "" : " (optional)"}</span>
                    <input className="input mono" placeholder={rule.kind === "token" ? "email" : "customer"} value={rule.domain ?? ""} onChange={(e) => patch(c.name, { domain: e.target.value })} /></label>
                  <label className="f"><span className="vault-lbl">Length</span>
                    <input className="input mono" inputMode="numeric" value={rule.length ?? ""} onChange={(e) => patch(c.name, { length: Number(e.target.value.replace(/\D/g, "")) || undefined })} /></label>
                  <label className="f"><span className="vault-lbl">Charset</span>
                    <Select sm value={rule.charset ?? "alnum"} onChange={(v) => patch(c.name, { charset: v as DBMaskRule["charset"] })} options={MASK_CHARSETS.map((v) => ({ value: v, label: v }))} /></label>
                </>}
                {rule.kind === "synthetic" && <>
                  <label className="f"><span className="vault-lbl">Min</span>
                    <input className="input mono" value={rule.min ?? ""} onChange={(e) => patch(c.name, { min: e.target.value || undefined })} /></label>
                  <label className="f"><span className="vault-lbl">Max</span>
                    <input className="input mono" value={rule.max ?? ""} onChange={(e) => patch(c.name, { max: e.target.value || undefined })} /></label>
                  <label className="f"><span className="vault-lbl">From</span>
                    <input className="input mono" placeholder="2024-01-01" value={rule.from ?? ""} onChange={(e) => patch(c.name, { from: e.target.value || undefined })} /></label>
                  <label className="f"><span className="vault-lbl">To</span>
                    <input className="input mono" placeholder="2024-12-31" value={rule.to ?? ""} onChange={(e) => patch(c.name, { to: e.target.value || undefined })} /></label>
                </>}
                {rule.kind === "date_shift" && <>
                  <label className="f"><span className="vault-lbl">Domain</span>
                    <input className="input mono" placeholder="created" value={rule.domain ?? ""} onChange={(e) => patch(c.name, { domain: e.target.value })} /></label>
                  <label className="f"><span className="vault-lbl">Days</span>
                    <input className="input mono" inputMode="numeric" value={rule.days ?? ""} onChange={(e) => patch(c.name, { days: Number(e.target.value.replace(/\D/g, "")) || undefined })} /></label>
                  <label className="f"><span className="vault-lbl">Unit</span>
                    <Select sm value={rule.unit ?? "day"} onChange={(v) => patch(c.name, { unit: v as DBMaskRule["unit"] })} options={MASK_UNITS.map((v) => ({ value: v, label: v }))} /></label>
                  <label className="f"><span className="vault-lbl">Entity column</span>
                    <Select sm value={rule.entityColumn ?? ""} onChange={(v) => patch(c.name, { entityColumn: v || undefined })}
                      options={[{ value: "", label: "the value itself" }, ...info.columns.filter((x) => x.name !== c.name).map((x) => ({ value: x.name, label: x.name }))]} /></label>
                </>}
              </div>}</td>
            </tr>;
          })}</tbody>
        </table> : <div className="faint">Reading the table…</div>}
        <div className="hint">A token and a date shift need a domain so the same value maps the same way across tables. A collision is reported, never merged.</div>
      </>}
      {step === "review" && plan && <>
        <div className="dbx-diff-sum">
          <span className="mono">{at.table} · {(assessment?.tables ?? []).reduce((n, t) => n + t.columns.length, 0)} masked column{(assessment?.tables ?? []).reduce((n, t) => n + t.columns.length, 0) === 1 ? "" : "s"}</span>
          <span className={blocked ? "dbx-diff-st removed" : "dbx-diff-st same"}>{blocked ? "Blocked" : "Ready"}</span>
        </div>
        {!!issues.length && <table className="dbx-tbl">
          <thead><tr><th>Code</th><th>Where</th><th>What</th></tr></thead>
          <tbody>{issues.map((i, k) => <tr key={k}>
            <td className="mono">{i.code}<div className="faint">{i.severity}</div></td>
            <td className="mono">{[i.table, i.scope, i.column].filter(Boolean).join(" · ") || "—"}</td>
            <td>{i.message}</td>
          </tr>)}</tbody>
        </table>}
        {blocked && <div className="hint">A blocked plan is not previewed. Fix what the issues name, then analyze again.</div>}
        {(assessment?.tables ?? []).map((t) => <Fragment key={t.table}>
          <div className="dbx-diff-sum"><span className="mono">{t.table}</span><span>{t.columns.length} masked · {t.unmasked.length} untouched</span></div>
          {!!t.columns.length && <table className="dbx-tbl">
            <thead><tr><th>Column</th><th>Mask</th><th>Domain</th><th>Type</th></tr></thead>
            <tbody>{t.columns.map((c) => <tr key={c.column}>
              <td className="mono">{c.column}</td>
              <td>{c.kind}</td>
              <td className="mono">{c.domain || "—"}</td>
              <td className="mono faint">{c.type}</td>
            </tr>)}</tbody>
          </table>}
          {!!t.unmasked.length && <div className="hint">Left untouched: <span className="mono">{t.unmasked.join(", ")}</span></div>}
        </Fragment>)}
        {!keyRef.trim() && <div className="hint">A preview needs a key reference. Generate one or paste a Vault/Keychain reference, then analyze again.</div>}
        {preview && <>
          <div className="hint">{preview.complete ? "The preview applied the plan in memory; nothing was written." : "The preview stopped before the plan was complete — see the issues above."}</div>
          {preview.report.tables.map((t) => <div key={t.table} className="hint"><span className="mono">{t.table}</span> · masked {t.masked.join(", ") || "—"} · untouched {t.unmasked.join(", ") || "—"}</div>)}
          {preview.tables.map((t) => <Fragment key={t.table}>
            <div className="dbx-diff-sum"><span className="mono">{t.table}</span><span>{t.read.toLocaleString()} row{t.read === 1 ? "" : "s"}{t.truncated ? ` · first ${t.rows.length} shown` : ""}</span></div>
            {t.note && <div className="hint">{t.note}</div>}
            {!!t.rows.length && <table className="dbx-tbl">
              <thead><tr>{t.columns.map((c) => <th key={c} className="mono">{c}</th>)}</tr></thead>
              <tbody>{t.rows.map((r, i) => <tr key={i}>{r.map((v, k) => <td key={k} className="mono">{v === null ? <span className="faint">NULL</span> : String(v)}</td>)}</tr>)}</tbody>
            </table>}
            {!!(t.issues ?? []).length && <table className="dbx-tbl">
              <thead><tr><th>Code</th><th>What</th></tr></thead>
              <tbody>{(t.issues ?? []).map((i, k) => <tr key={k}><td className="mono">{i.code}</td><td>{i.message}</td></tr>)}</tbody>
            </table>}
          </Fragment>)}
        </>}
      </>}
      {err && <div style={{ marginTop: 8 }}><ErrLine err={err} /></div>}
    </Dialog>
  );
}

const SEED_KINDS: { value: DBSeedKind; label: string }[] = [
  { value: "omit", label: "leave it to the database" },
  { value: "sequence", label: "a sequence" },
  { value: "constant", label: "one value" },
  { value: "text", label: "text" },
  { value: "uuid", label: "a UUID" },
  { value: "number", label: "a number in a range" },
  { value: "time", label: "a date or time in a range" },
  { value: "enum", label: "one of a list" },
  { value: "boolean", label: "true or false" },
];

/** The values of a MySQL enum('a','b') type; any other type has none. */
function seedEnumValues(type: string): string[] {
  const m = /enum\((.*)\)/i.exec(type);
  if (!m) return [];
  return m[1].split(",").map((v) => v.trim().replace(/^'(.*)'$/, "$1").replace(/''/g, "'"));
}

/** A first suggestion from the column's type (FR-DBA.15: a suggestion, shown and editable before it is used). */
function seedSuggestion(c: DBColumn): DBSeedColumnGenerator {
  const t = c.type.toLowerCase();
  const column = c.name;
  if (c.autoInc || c.default != null || c.nullable) return { column, kind: "omit" };
  if (/^uuid/.test(t)) return { column, kind: "uuid" };
  if (/bool|^bit\(1\)|^tinyint\(1\)/.test(t)) return { column, kind: "boolean" };
  if (/int|serial/.test(t)) return { column, kind: "sequence", start: 1, step: 1 };
  if (/numeric|decimal|real|double|float/.test(t)) return { column, kind: "number", min: 0, max: 1000, scale: 2 };
  if (/^date$/.test(t)) return { column, kind: "time", from: "2024-01-01", to: "2024-12-31" };
  if (/timestamp|datetime/.test(t)) return { column, kind: "time", from: "2024-01-01T00:00:00Z", to: "2024-12-31T23:59:59Z" };
  if (/enum\(/.test(t)) return { column, kind: "enum", values: seedEnumValues(c.type) };
  if (/char|text|clob/.test(t)) return { column, kind: "text", length: 12 };
  return { column, kind: "omit" };
}

const seedNum = (v: string, fallback: number) => { const n = Number(v); return Number.isFinite(n) ? n : fallback; };

/** A seed recipe: pick the rows and a generator per column, analyze it against the table, then preview the first rows.
 *  The same seed and recipe produce the same values however the rows are batched, and a preview never changes a run's stream. */
function SeedDialog({ at, recipe, onClose }: { at: DiffAt & { table: string }; recipe?: DBRecipe; onClose(): void }) {
  const loaded = recipe?.seed?.tables?.find((t) => t.table === at.table);
  const [info, setInfo] = useState<DBTableInfo>();
  const [gens, setGens] = useState<Record<string, DBSeedColumnGenerator>>({});
  const [rows, setRows] = useState(loaded ? String(loaded.rows) : "20");
  const [seed, setSeed] = useState(() => String(loaded && recipe?.seed ? recipe.seed.seed : Math.floor(Math.random() * 1_000_000)));
  const [timezone, setTimezone] = useState(recipe?.seed?.timezone ?? "UTC");
  const [step, setStep] = useState<"pick" | "review">("pick");
  const [plan, setPlan] = useState<DBAnalyzeSeedRes>();
  const [preview, setPreview] = useState<DBSeedPreview>();
  const [run, setRun] = useState<DBOperationRun>();
  const [busy, setBusy] = useState<"analyze" | "preview" | "start" | "stop" | "save">();
  const [recipeRef, setRecipeRef] = useState(recipe ? { id: recipe.id, revision: recipe.revision } : undefined);
  const [recipeName, setRecipeName] = useState(recipe?.name ?? "");
  const [err, setErr] = useState<string>();
  const request = useRef(""); // the start request's id: a retry after a failed start is the same run
  const told = useRef<string | undefined>(undefined); // the run whose end was already announced
  useEffect(() => {
    let live = true;
    api.dbTable(at.conn.id, at.database ?? "", at.schema, at.table).then((i) => {
      if (!live) return;
      setInfo(i);
      setGens(Object.fromEntries(i.columns.map((c) => [c.name, loaded?.columns?.find((g) => g.column === c.name) ?? seedSuggestion(c)])));
    }, (e) => { if (live) setErr(errMsg(e)); });
    return () => { live = false; };
  }, [at.conn.id, at.database, at.schema, at.table]);
  /** Anything the plan was reviewed against changed: the plan is dropped, never previewed against another recipe. */
  const reviewed = (change: () => void) => { change(); setPlan(undefined); setPreview(undefined); setRun(undefined); setStep("pick"); request.current = ""; setRecipeRef(undefined); setErr(undefined); };
  const put = (name: string, next: DBSeedColumnGenerator) => reviewed(() => setGens((g) => ({ ...g, [name]: next })));
  const columns = info?.columns ?? [];
  const seedRequest = (): DBSeedRequest => ({
    schema: at.schema, seed: Number(seed) || 0, timezone,
    tables: [{ table: at.table, rows: Number(rows) || 0, writePolicy: "insert", columns: columns.map((c) => gens[c.name] ?? { column: c.name, kind: "omit" }) }],
  });
  const analyze = async () => {
    setBusy("analyze");
    setErr(undefined);
    try {
      const res = await api.dbAnalyzeSeed({ side: { conn: at.conn.id, database: at.database, schema: at.schema }, tables: [at.table], recipe: seedRequest(), ...(recipeRef ? { recipeId: recipeRef.id, recipeRevision: recipeRef.revision } : {}) });
      setPlan(res);
      setPreview(undefined);
      setStep("review");
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const show = async () => {
    if (!plan?.planId) return;
    setBusy("preview");
    setErr(undefined);
    try { setPreview(await api.dbPreviewSeed(plan.planId, plan.plan.digest ?? "")); } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const saveRecipe = async () => {
    const name = (await askText(window.innerWidth / 2 - 140, window.innerHeight / 2, "Save this seed as a recipe", "a name", recipeName))?.trim();
    if (!name) return;
    setBusy("save");
    setErr(undefined);
    try {
      const side = { conn: at.conn.id, database: at.database, schema: at.schema };
      const saved = await api.dbSaveRecipe({
        id: recipeRef?.id ?? "", version: 0, revision: 0, kind: "seed", name,
        createdAt: 0, updatedAt: 0, src: side, dst: side,
        seedTables: [at.table], seed: seedRequest(),
      });
      setRecipeRef({ id: saved.id, revision: saved.revision });
      setRecipeName(saved.name);
      useApp.getState().notify(`Saved the recipe “${saved.name}” · revision ${saved.revision}`);
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const running = !!run && !OP_ENDED.has(run.state);
  useEffect(() => {
    if (!run || !running) return;
    const id = run.id;
    const tick = window.setInterval(() => void api.dbOperation(id).then((next) => setRun((cur) => (cur && cur.id === next.id ? next : cur)), () => {}), 800);
    return () => window.clearInterval(tick);
  }, [run?.id, running]);
  useEffect(() => {
    if (!run || !OP_ENDED.has(run.state) || told.current === run.id) return;
    told.current = run.id;
    if (run.state !== "succeeded" && run.state !== "succeeded_with_warnings") return;
    useApp.getState().notify(`Seeded ${at.table}: ${run.inserted.toLocaleString()} inserted, ${run.updated.toLocaleString()} updated, ${run.skipped.toLocaleString()} skipped`);
    refreshTree(at.conn.id, at.database);
  }, [run]);
  const start = async () => {
    if (!plan?.planId) return;
    const target = useVault.getState().list.find((e) => e.id === at.conn.id);
    const first = plan.plan.tables?.[0];
    const policy = first?.writePolicy ?? "insert";
    const ok = await useApp.getState().confirm({
      title: target?.prod ? `Seed ${at.table} — a production database?` : `Write ${((first?.rows ?? Number(rows)) || 0).toLocaleString()} rows into ${at.table}?`,
      body: [
        "The plan was reviewed against this table as it was just now; if it changed, the run stops before writing.",
        policy === "insert" ? "Rows are added; a key already there stops the run." : policy === "insert_skip_existing" ? "Rows are added; a row whose key is there already is kept, and counted skipped." : "Rows are added; a row whose key is there already is updated only where a generated value differs.",
        "Rows go in batches of up to 500, each saved on its own: when one fails or you stop, the batches before it stay.",
      ],
      ok: "Run", danger: !!target?.prod,
    });
    if (!ok) return;
    if (run && OP_ENDED.has(run.state)) request.current = ""; // a new run needs its own id
    request.current ||= crypto.randomUUID();
    setBusy("start");
    setErr(undefined);
    try {
      setRun(await api.dbStartSeedOperation({ planId: plan.planId, digest: plan.plan.digest ?? "", requestId: request.current }));
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const stop = async () => {
    if (!run) return;
    setBusy("stop");
    try { setRun(await api.dbCancelOperation(run.id)); } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const exportMenu = (e: React.MouseEvent<HTMLButtonElement>) => {
    if (!plan?.planId) return;
    const b = e.currentTarget.getBoundingClientRect();
    const id = plan.planId, digest = plan.plan.digest ?? "";
    openMenu(b.left, b.bottom + 4, [
      { label: "As JSON…", run: () => void exportSeed(id, digest, at.table, "json") },
      { label: "As JSON lines…", run: () => void exportSeed(id, digest, at.table, "jsonl") },
      { label: "As INSERT statements…", run: () => void exportSeed(id, digest, at.table, "sql") },
    ]);
  };
  const assessment = plan?.assessment;
  const blocked = !!plan && !plan.planId;
  const issues = [...(assessment?.issues ?? []), ...(assessment?.tables ?? []).flatMap((t) => t.issues ?? [])];
  const table = preview?.tables[0];
  const edit = (c: DBColumn, g: DBSeedColumnGenerator) => (
    <div className="dbx-row">
      <Select value={g.kind} onChange={(v) => put(c.name, { ...g, kind: v as DBSeedKind })} options={SEED_KINDS} />
      {g.kind === "constant" && <input className="input" placeholder="value" value={g.constant ?? ""} onChange={(e) => put(c.name, { ...g, constant: e.target.value })} />}
      {g.kind === "sequence" && <>
        <input className="input mono" title="Start" value={g.start ?? 1} onChange={(e) => put(c.name, { ...g, start: seedNum(e.target.value, 1) })} />
        <input className="input mono" title="Step" value={g.step ?? 1} onChange={(e) => put(c.name, { ...g, step: seedNum(e.target.value, 1) })} />
      </>}
      {g.kind === "text" && <input className="input mono" title="Length" value={g.length ?? 12} onChange={(e) => put(c.name, { ...g, length: seedNum(e.target.value, 12) })} />}
      {g.kind === "number" && <>
        <input className="input mono" title="Min" value={g.min ?? 0} onChange={(e) => put(c.name, { ...g, min: seedNum(e.target.value, 0) })} />
        <input className="input mono" title="Max" value={g.max ?? 1000} onChange={(e) => put(c.name, { ...g, max: seedNum(e.target.value, 1000) })} />
        <input className="input mono" title="Scale" value={g.scale ?? 0} onChange={(e) => put(c.name, { ...g, scale: seedNum(e.target.value, 0) })} />
      </>}
      {g.kind === "time" && <>
        <input className="input mono" title="From" placeholder="2024-01-01" value={g.from ?? ""} onChange={(e) => put(c.name, { ...g, from: e.target.value })} />
        <input className="input mono" title="To" placeholder="2024-12-31" value={g.to ?? ""} onChange={(e) => put(c.name, { ...g, to: e.target.value })} />
      </>}
      {g.kind === "enum" && <input className="input" placeholder="a, b, c" value={(g.values ?? []).join(", ")} onChange={(e) => put(c.name, { ...g, values: e.target.value.split(",").map((v) => v.trim()).filter(Boolean) })} />}
    </div>
  );
  return (
    <Dialog wide plain className="dbx-struct-dlg"
      title={step === "review" ? `Review the seed for ${at.table}` : `Generate data in ${at.table}`}
      sub={step === "pick" ? "A recipe, not a write: the same seed and recipe produce the same values however the rows are batched, and a preview never changes what a run would generate."
        : "What the analyzer checked against the table as it is now. A preview shows the first rows; nothing is written."}
      onClose={onClose}
      foot={<>
        {step === "pick" && <>
          <button type="button" className="btn" onClick={onClose}>Cancel</button>
          <button type="button" className="btn primary" disabled={!info || !columns.length || busy === "analyze"} onClick={() => void analyze()}>{busy === "analyze" ? "Analyzing…" : "Analyze…"}</button>
        </>}
        {step === "review" && <>
          <button type="button" className="btn" onClick={() => { setStep("pick"); setPlan(undefined); setPreview(undefined); setRun(undefined); request.current = ""; }}>Back</button>
          <button type="button" className="btn" disabled={busy === "save"} onClick={() => void saveRecipe()}>{busy === "save" ? "Saving…" : "Save as recipe…"}</button>
          <button type="button" className="btn" disabled={blocked || !plan?.planId} onClick={exportMenu}>Export…</button>
          <button type="button" className="btn" disabled={blocked || busy === "preview"} onClick={() => void show()}>{busy === "preview" ? "Generating…" : preview ? "Preview again" : "Preview…"}</button>
          {running ? <button type="button" className="btn" disabled={busy === "stop"} onClick={() => void stop()}>{busy === "stop" ? "Stopping…" : "Stop"}</button>
            : <button type="button" className="btn primary" disabled={blocked || busy === "start"} onClick={() => void start()}>{busy === "start" ? "Starting…" : "Run…"}</button>}
        </>}
      </>}>
      {step === "pick" && <>
        <div className="dbx-row dbx-imp-opts">
          <label className="f"><span className="vault-lbl">Rows</span>
            <input className="input mono" inputMode="numeric" value={rows} onChange={(e) => reviewed(() => setRows(e.target.value.replace(/\D/g, "")))} /></label>
          <label className="f"><span className="vault-lbl">Seed</span>
            <input className="input mono" inputMode="numeric" value={seed} onChange={(e) => reviewed(() => setSeed(e.target.value.replace(/\D/g, "")))} /></label>
          <label className="f"><span className="vault-lbl">Timezone</span>
            <input className="input" value={timezone} onChange={(e) => reviewed(() => setTimezone(e.target.value))} /></label>
        </div>
        {!info && !err && <div className="faint">Reading the table…</div>}
        {!!columns.length && <table className="dbx-tbl">
          <thead><tr><th>Column</th><th>Type</th><th>Values</th></tr></thead>
          <tbody>{columns.map((c) => {
            const g = gens[c.name] ?? { column: c.name, kind: "omit" as DBSeedKind };
            return <tr key={c.name}><td className="mono">{c.name}</td><td className="faint mono">{c.type}</td><td>{edit(c, g)}</td></tr>;
          })}</tbody>
        </table>}
        <div className="hint">A column left to the database is not written: its default, identity or generated expression fills it. A NOT NULL column with none of those needs a generator, and the analysis says so.</div>
      </>}
      {step === "review" && plan && <>
        <div className="dbx-diff-sum">
          <span className="mono">{at.table} · {rows} row{rows === "1" ? "" : "s"} · seed {seed}</span>
          <span className={blocked ? "dbx-diff-st removed" : "dbx-diff-st same"}>{blocked ? "Blocked" : "Ready"}</span>
        </div>
        {!!issues.length && <table className="dbx-tbl">
          <thead><tr><th>Code</th><th>Where</th><th>What</th></tr></thead>
          <tbody>{issues.map((i, k) => <tr key={k}>
            <td className="mono">{i.code}<div className="faint">{i.severity}</div></td>
            <td className="mono">{[i.scope, i.column].filter(Boolean).join(" · ") || "—"}</td>
            <td>{i.message}</td>
          </tr>)}</tbody>
        </table>}
        {blocked && <div className="hint">A blocked recipe generates nothing. Fix what the issues name, then analyze again.</div>}
        {table && <>
          <div className="hint">The first {table.rows.length} of {table.total.toLocaleString()} rows{table.truncated ? " — a preview window; a run generates every row" : ""}. A NULL cell is a NULL value. Export writes every row, not just this window; nothing is written to the database.</div>
          <table className="dbx-tbl">
            <thead><tr>{table.columns.map((c) => <th key={c} className="mono">{c}</th>)}</tr></thead>
            <tbody>{table.rows.map((r, i) => <tr key={i}>{r.map((v, k) => <td key={k} className="mono">{v === null ? <span className="faint">NULL</span> : v}</td>)}</tr>)}</tbody>
          </table>
        </>}
        {run && <div className="dbx-diff-sum">
          <span><b>{OP_STATE_LABEL[run.state] ?? run.state}</b> · {OP_OUTCOME[run.writeOutcome] ?? run.writeOutcome}</span>
          <span>Read {run.rowsRead.toLocaleString()} · Inserted {run.inserted.toLocaleString()} · Updated {run.updated.toLocaleString()} · Unchanged {run.unchanged.toLocaleString()} · Skipped {run.skipped.toLocaleString()} · Failed {run.failed.toLocaleString()}</span>
        </div>}
        {run?.error && <div className="hint">Error: {run.error}</div>}
        {!!(run?.issues ?? []).length && <table className="dbx-tbl">
          <thead><tr><th>Code</th><th>Where</th><th>What</th><th>Next</th></tr></thead>
          <tbody>{(run?.issues ?? []).map((i, n) => <tr key={n}>
            <td className="mono">{i.code}<div className="faint">{i.severity}</div></td>
            <td className="mono">{[i.table, i.column, i.constraint, i.batch ? "batch " + i.batch : ""].filter(Boolean).join(" · ") || "—"}</td>
            <td>{i.message}</td>
            <td>{i.next || "—"}</td>
          </tr>)}</tbody>
        </table>}
        {running && <div className="hint">The run belongs to the backend: closing this window does not stop it. Stop asks it to stop; the batches already committed stay.</div>}
        {!table && !blocked && !run && <div className="hint">Preview generates the first rows here. Run writes them in batches; the plan is checked against the table again before the first one.</div>}
      </>}
      {err && <div style={{ marginTop: 8 }}><ErrLine err={err} /></div>}
    </Dialog>
  );
}

const OP_STATE_LABEL: Record<DBOperationState, string> = {
  queued: "Queued", validating: "Checking…", running: "Running", verifying: "Verifying",
  succeeded: "Succeeded", succeeded_with_warnings: "Succeeded with warnings", failed: "Failed",
  cancelling: "Stopping…", cancelled: "Stopped", interrupted: "Interrupted", outcome_unknown: "Outcome unknown",
};
const OP_ENDED = new Set<DBOperationState>(["succeeded", "succeeded_with_warnings", "failed", "cancelled", "interrupted", "outcome_unknown"]);
const OP_BAD = new Set<DBOperationState>(["failed", "interrupted", "outcome_unknown"]);
const OP_OUTCOME: Record<DBWriteOutcome, string> = { none: "nothing written", partial: "some batches written", complete: "all written", unknown: "write outcome unknown" };

/** "Data operations" in the side's header: the runs the backend owns, their counters and report, and Stop. */
let openOperations: () => void = () => {};
function DataOperationsHost() {
  const [open, setOpen] = useState(false);
  useEffect(() => { openOperations = () => setOpen(true); return () => { openOperations = () => {}; }; }, []);
  return open ? <DataOperationsDialog onClose={() => setOpen(false)} /> : null;
}

/** One run's report: state, write outcome, counters, per-table progress and the issues with their next step. */
function OperationReport({ run, connName }: { run: DBOperationRun; connName(id: string): string }) {
  return (
    <div>
      <div className="dbx-diff-sum">
        <span><b>{OP_STATE_LABEL[run.state] ?? run.state}</b> · {OP_OUTCOME[run.writeOutcome] ?? run.writeOutcome}</span>
        <span>{run.kind === "seed"
          ? `${connName(run.dst.conn)} · ${run.dst.database ? run.dst.database + " · " : ""}${run.dst.schema}`
          : `${connName(run.src.conn)} · ${run.src.schema} → ${connName(run.dst.conn)} · ${run.dst.schema}`}</span>
        {run.elapsedMs != null && <span>{(run.elapsedMs / 1000).toFixed(1)}s</span>}
      </div>
      {run.phase && <div className="hint">Phase: {run.phase}{run.table ? " · " + run.table : ""}</div>}
      {run.error && <div className="hint">Error: {run.error}</div>}
      {run.reportError && <div className="hint">The report could not be saved: {run.reportError}</div>}
      <div className="dbx-diff-sum">
        <span>Read {run.rowsRead.toLocaleString()}</span>
        <span>Inserted {run.inserted.toLocaleString()}</span>
        {!!run.deleted && <span>Deleted {run.deleted.toLocaleString()}</span>}
        <span>Updated {run.updated.toLocaleString()}</span>
        <span>Unchanged {run.unchanged.toLocaleString()}</span>
        <span>Skipped {run.skipped.toLocaleString()}</span>
        <span>Failed {run.failed.toLocaleString()}</span>
        {!!run.copied && <span>Copied {run.copied.toLocaleString()}</span>}
      </div>
      {!!(run.tables ?? []).length && (
        <table className="dbx-tbl">
          <thead><tr><th>Table</th><th>Read</th><th>Inserted</th><th>Deleted</th><th>Updated</th><th>Unchanged</th><th>Skipped</th><th>Failed</th></tr></thead>
          <tbody>{(run.tables ?? []).map((t) => (
            <tr key={t.source + "/" + t.target}><td className="mono">{t.source} → {t.target}</td><td>{t.read.toLocaleString()}</td><td>{t.inserted.toLocaleString()}</td><td>{t.deleted.toLocaleString()}</td><td>{t.updated.toLocaleString()}</td><td>{t.unchanged.toLocaleString()}</td><td>{t.skipped.toLocaleString()}</td><td>{t.failed.toLocaleString()}</td></tr>
          ))}</tbody>
        </table>
      )}
      {!!(run.issues ?? []).length && (
        <table className="dbx-tbl">
          <thead><tr><th>Code</th><th>Where</th><th>What</th><th>Next</th></tr></thead>
          <tbody>{(run.issues ?? []).map((i, n) => (
            <tr key={n}>
              <td className="mono">{i.code}<div className="faint">{i.severity}</div></td>
              <td className="mono">{[i.table, i.column, i.constraint, i.batch ? "batch " + i.batch : ""].filter(Boolean).join(" · ") || "—"}</td>
              <td>{i.message}</td>
              <td>{i.next || "—"}</td>
            </tr>
          ))}</tbody>
        </table>
      )}
    </div>
  );
}

function DataOperationsDialog({ onClose }: { onClose(): void }) {
  const conns = useVault((v) => v.list);
  const [tab, setTab] = useState<"runs" | "recipes">("runs");
  const [runs, setRuns] = useState<DBOperationRun[]>([]);
  const [sel, setSel] = useState<string>();
  const [recipes, setRecipes] = useState<DBRecipe[]>([]);
  const [recipeSel, setRecipeSel] = useState<string>();
  const [retention, setRetention] = useState("");
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState<string>();
  const [stopping, setStopping] = useState<string>();
  const load = async () => {
    try {
      const list = await api.dbOperationRuns(50);
      setRuns(list);
      setSel((s) => (s && list.some((r) => r.id === s) ? s : list[0]?.id));
    } catch (e) { setErr(errMsg(e)); }
  };
  const loadRecipes = async () => {
    try {
      const list = await api.dbRecipes();
      setRecipes(list);
      setRecipeSel((s) => (s && list.some((r) => r.id === s) ? s : list[0]?.id));
      setRetention(String(await api.dbOperationRetention()));
    } catch (e) { setErr(errMsg(e)); }
  };
  useEffect(() => { void load(); void loadRecipes(); }, []);
  const live = runs.some((r) => !OP_ENDED.has(r.state));
  useEffect(() => {
    if (!live) return;
    const t = window.setInterval(() => void load(), 1000);
    return () => window.clearInterval(t);
  }, [live]);
  const run = runs.find((r) => r.id === sel);
  const recipe = recipes.find((r) => r.id === recipeSel);
  const connName = (id: string) => conns.find((e) => e.id === id)?.name ?? id;
  const stop = async () => {
    if (!run) return;
    setStopping(run.id);
    try { await api.dbCancelOperation(run.id); await load(); } catch (e) { setErr(errMsg(e)); } finally { setStopping(undefined); }
  };
  const naming = (initial: string) => askText(window.innerWidth / 2 - 140, window.innerHeight / 2, "Recipe name", "a name", initial);
  const duplicate = async () => {
    if (!recipe) return;
    const name = (await naming(recipe.name + " copy"))?.trim();
    if (!name) return;
    setBusy("duplicate");
    setErr(undefined);
    try { const r = await api.dbDuplicateRecipe(recipe.id, name); await loadRecipes(); setRecipeSel(r.id); } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const rename = async () => {
    if (!recipe) return;
    const name = (await naming(recipe.name))?.trim();
    if (!name || name === recipe.name) return;
    setBusy("rename");
    setErr(undefined);
    try { const r = await api.dbRenameRecipe(recipe.id, name); await loadRecipes(); setRecipeSel(r.id); } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const remove = async () => {
    if (!recipe) return;
    const ok = await useApp.getState().confirm({ title: `Delete the recipe “${recipe.name}”?`, body: "Runs it made keep their own plan snapshot and report.", ok: "Delete", danger: true });
    if (!ok) return;
    setBusy("delete");
    setErr(undefined);
    try { await api.dbDeleteRecipe(recipe.id); await loadRecipes(); } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const exportRecipe = async () => {
    if (!recipe) return;
    setBusy("export");
    setErr(undefined);
    try {
      const file = await api.dbExportRecipe(recipe.id);
      const path = await api.saveTextFileAs(`${recipe.name.replace(/[^\w.-]+/g, "-").toLowerCase()}.recipe.json`, "");
      if (!path) return;
      await api.writeLooseFile(path, JSON.stringify(file, null, 2) + "\n", "utf-8", 0, true);
      useApp.getState().notify(`Exported ${path.split("/").pop()}`, revealAction(path));
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const importRecipe = async () => {
    setBusy("import");
    setErr(undefined);
    try {
      const [path] = await api.pickTextFiles();
      if (!path) return;
      const file = JSON.parse((await api.readLooseFile(path)).text) as DBRecipeFile;
      const remap: Record<string, string> = {};
      for (const c of file.connections ?? []) {
        if (conns.some((e) => e.id === c.id)) continue;
        const hit = conns.find((e) => (!!c.name && e.name === c.name) || (!!c.driver && e.driver === c.driver && (c.host ?? "") === (e.host ?? "") && (c.database ?? "") === (e.database ?? "")));
        if (hit) remap[c.id] = hit.id;
      }
      const res = await api.dbImportRecipe({ file, remap });
      await loadRecipes();
      setRecipeSel(res.recipe.id);
      useApp.getState().notify(res.missing.length ? `Imported “${res.recipe.name}” — no vault entry for ${res.missing.join(", ")}` : `Imported “${res.recipe.name}”`);
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  const rerun = (r: DBRecipe) => {
    const side = r.kind === "seed" ? r.dst : r.src;
    const conn = conns.find((e) => e.id === side.conn);
    if (!conn) { setErr(`The recipe names a connection this machine doesn't have (${side.conn}). Import it with a remap first.`); return; }
    const table = r.seedTables?.[0];
    if (r.kind === "seed" && !table) { setErr(`The recipe “${r.name}” names no table to seed`); return; }
    onClose();
    if (r.kind === "seed") openSeed({ conn, schema: side.schema, database: side.database, table: table! }, r);
    else openTransfer({ conn, schema: side.schema, database: side.database }, r);
  };
  const saveRetention = async () => {
    setBusy("retention");
    setErr(undefined);
    try { setRetention(String(await api.dbSetOperationRetention(Number(retention) || 30))); } catch (e) { setErr(errMsg(e)); } finally { setBusy(undefined); }
  };
  return (
    <Dialog wide plain className="dbx-ops-dlg" title="Data operations"
      sub={tab === "runs" ? "Runs the backend owns: closing this does not stop one. Stop asks it to stop; the batches it already committed stay."
        : "Saved configurations: what to run, never what happened. A re-run loads the recipe and analyzes it again; it never runs straight from the file."}
      onClose={onClose}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Close</button>
        {tab === "runs" ? <>
          <button type="button" className="btn" disabled={!run || OP_ENDED.has(run.state) || stopping === run?.id} onClick={() => void stop()}>{stopping ? "Stopping…" : "Stop"}</button>
          <button type="button" className="btn primary" onClick={() => void load()}>Refresh</button>
        </> : <>
          <button type="button" className="btn" disabled={busy === "import"} onClick={() => void importRecipe()}>{busy === "import" ? "Importing…" : "Import…"}</button>
          <button type="button" className="btn primary" disabled={!recipe} onClick={() => recipe && rerun(recipe)}>Re-run…</button>
        </>}
      </>}>
      {err && <ErrLine err={err} />}
      <div style={{ marginBottom: 8 }}>
        <Seg value={tab} onChange={setTab} options={[{ v: "runs", label: "Runs" }, { v: "recipes", label: "Recipes" }]} />
      </div>
      {tab === "runs" ? (!runs.length ? <div className="faint">No data operations yet. A transfer run shows here while it runs and after it ends.</div> : (
        <div style={{ display: "grid", gridTemplateColumns: "minmax(220px, 1fr) minmax(0, 2fr)", gap: 12, alignItems: "start" }}>
          <div style={{ maxHeight: "52vh", overflow: "auto", border: "1px solid var(--border)", borderRadius: 6 }}>
            {runs.map((r) => (
              <div key={r.id} className={"dbx-node" + (r.id === sel ? " here" : "")} role="button" tabIndex={0} onClick={() => setSel(r.id)} onKeyDown={keyClick(() => setSel(r.id))}>
                <span className={"chip sm" + (OP_BAD.has(r.state) ? " danger" : "")}>{OP_STATE_LABEL[r.state] ?? r.state}</span>
                <span className="grow ellipsis">{r.kind === "seed" ? "Seed" : r.kind === "transfer_legacy" ? "Legacy transfer" : "Transfer"} · {connName(r.dst.conn)} · {r.dst.schema}</span>
                <span className="faint">{timeAgo(new Date(r.createdAt).toISOString())}</span>
              </div>
            ))}
          </div>
          {run && <OperationReport run={run} connName={connName} />}
        </div>
      )) : !recipes.length ? <div className="faint">No saved recipes yet. Save one from a transfer's or a seed's review, or import a recipe file.</div> : (
        <div style={{ display: "grid", gridTemplateColumns: "minmax(220px, 1fr) minmax(0, 2fr)", gap: 12, alignItems: "start" }}>
          <div style={{ maxHeight: "52vh", overflow: "auto", border: "1px solid var(--border)", borderRadius: 6 }}>
            {recipes.map((r) => (
              <div key={r.id} className={"dbx-node" + (r.id === recipeSel ? " here" : "")} role="button" tabIndex={0} onClick={() => setRecipeSel(r.id)} onKeyDown={keyClick(() => setRecipeSel(r.id))}>
                <span className="chip sm">{r.kind === "seed" ? "Seed" : "Transfer"}</span>
                <span className="grow ellipsis">{r.name}</span>
                <span className="faint">r{r.revision}</span>
              </div>
            ))}
          </div>
          {recipe && <div>
            <div className="dbx-diff-sum">
              <span><b>{recipe.name}</b> · {recipe.kind}</span>
              <span>revision {recipe.revision}</span>
              <span>{timeAgo(new Date(recipe.updatedAt).toISOString())}</span>
            </div>
            <div className="hint">
              {recipe.kind === "seed"
                ? `${connName(recipe.dst.conn)} · ${recipe.dst.database ? recipe.dst.database + " · " : ""}${recipe.dst.schema} · ${(recipe.seedTables ?? []).join(", ") || "no table"} · ${recipe.seed?.tables?.[0]?.rows ?? 0} rows · seed ${recipe.seed?.seed ?? 0}`
                : `${connName(recipe.src.conn)} · ${recipe.src.schema} → ${connName(recipe.dst.conn)} · ${recipe.dst.schema} · ${(recipe.tables ?? []).length} table${(recipe.tables ?? []).length === 1 ? "" : "s"} · ${recipe.options?.writePolicy ?? "insert"}`}
            </div>
            <div className="hint">A recipe holds no password, key or token: it names connections by their vault entry. A re-run analyzes again against the schemas as they are now.</div>
            <div className="dbx-row" style={{ marginTop: 8 }}>
              <button type="button" className="btn sm" disabled={!!busy} onClick={() => void duplicate()}>Duplicate…</button>
              <button type="button" className="btn sm" disabled={!!busy} onClick={() => void rename()}>Rename…</button>
              <button type="button" className="btn sm" disabled={!!busy} onClick={() => void exportRecipe()}>Export…</button>
              <button type="button" className="btn sm danger" disabled={!!busy} onClick={() => void remove()}>Delete</button>
            </div>
            <div className="dbx-row" style={{ marginTop: 12, alignItems: "end" }}>
              <label className="f"><span className="vault-lbl">Keep finished run reports</span>
                <input className="input mono" inputMode="numeric" value={retention} onChange={(e) => setRetention(e.target.value.replace(/\D/g, ""))} /></label>
              <span className="faint">days</span>
              <button type="button" className="btn sm" disabled={busy === "retention"} onClick={() => void saveRetention()}>{busy === "retention" ? "Saving…" : "Save"}</button>
            </div>
          </div>}
        </div>
      )}
    </Dialog>
  );
}

/** "Dump to SQL…" in the tree: the dump's options for that schema (table: the one right-clicked, picked to start with). */
let openDump: (at: ImportAt) => void = () => {};
function DumpHost() {
  const [at, setAt] = useState<ImportAt>();
  useEffect(() => { openDump = setAt; return () => { openDump = () => {}; }; }, []);
  return at ? <DumpDialog key={at.conn.id + "/" + (at.database ?? "") + "/" + at.schema} at={at} onClose={() => setAt(undefined)} /> : null;
}

/** What a dump writes: the structure, the rows, DROPs first, gzipped — and which tables. Save as… asks where, then it runs with a toast (Stop). */
function DumpDialog({ at, onClose }: { at: ImportAt; onClose(): void }) {
  const tree = useDB((d) => d.trees[treeKey(at.conn.id, at.database ?? "")]);
  const names = (tree?.find((s) => s.name === at.schema)?.objects ?? []).filter((o) => o.kind === "table").map((o) => o.name);
  const [picked, setPicked] = useState<string[] | undefined>();
  const [structure, setStructure] = useState(true);
  const [data, setData] = useState(true);
  const [drop, setDrop] = useState(false);
  const [gz, setGz] = useState(false);
  const canNative = at.conn.driver === "postgres" || at.conn.driver === "mysql";
  const [native, setNative] = useState(false);
  const n = picked?.length ?? names.length;
  const go = () => {
    if (!n || (!structure && !data)) return;
    onClose();
    void dumpSchema(at, { database: at.database, schema: at.schema, tables: picked, structure, data, drop: structure && drop, native: canNative && native }, gz);
  };
  return (
    <Dialog plain title={`Dump ${at.database ? at.database + " · " : ""}${at.schema} to SQL`} sub="Each table's DDL, then its rows as INSERT statements, in the order foreign keys need — written by Melaio unless you choose pg_dump / mysqldump below, the rows read in one snapshot."
      onClose={onClose} onSubmit={go}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={!n || (!structure && !data)}>Save as…</button></>}>
      <div className="dbx-row dbx-imp-opts">
        <label className="dbx-check"><input type="checkbox" checked={structure} onChange={(e) => setStructure(e.target.checked)} /><span>Structure (DDL)</span></label>
        <label className="dbx-check"><input type="checkbox" checked={data} onChange={(e) => setData(e.target.checked)} /><span>Data (INSERTs)</span></label>
        <label className="dbx-check" title="So the file can be run again over the same tables"><input type="checkbox" checked={drop} disabled={!structure} onChange={(e) => setDrop(e.target.checked)} /><span>DROP TABLE IF EXISTS first</span></label>
        <label className="dbx-check"><input type="checkbox" checked={gz} onChange={(e) => setGz(e.target.checked)} /><span>Gzipped (.sql.gz)</span></label>
        {canNative && <label className="dbx-check" title="Runs the engine's own tool when it is installed (faster, complete); if it isn't, Melaio writes the dump itself and says so"><input type="checkbox" checked={native} onChange={(e) => setNative(e.target.checked)} /><span>Use {at.conn.driver === "postgres" ? "pg_dump" : "mysqldump"} when installed</span></label>}
      </div>
      <div className="vault-lbl" style={{ margin: "8px 0 4px" }}>Tables — {n} of {names.length}</div>
      {names.length ? <Checklist names={names} picked={picked} onChange={setPicked} /> : <div className="faint">No tables — open the schema in the tree first.</div>}
    </Dialog>
  );
}

/** Writes the dump where asked: a toast counts the rows as they go, with Stop. */
async function dumpSchema(at: ImportAt, req: Omit<DBDumpReq, "path">, gz: boolean) {
  let path: string;
  try { path = await api.saveTextFileAs(`${at.schema}.sql${gz ? ".gz" : ""}`, ""); } catch (e) { useApp.getState().fail(e); return; }
  if (!path) return;
  if (gz && !/\.gz$/i.test(path)) path += ".gz";
  const file = path.split("/").pop(), ac = new AbortController(), token = crypto.randomUUID();
  const stop = [{ label: "Stop", run: () => ac.abort() }];
  let done = false;
  useApp.getState().notify(`Dumping ${at.schema} to ${file}…`, stop);
  const tick = window.setInterval(() => void api.dbExportProgress(token).then((n) => { if (!done && n) useApp.getState().notify(`Dumping ${at.schema} to ${file} · ${n.toLocaleString()} rows…`, stop); }, () => {}), 1000);
  try {
    const r = await api.dbDump(at.conn.id, token, { ...req, path }, ac.signal);
    done = true;
    if (ac.signal.aborted) useApp.getState().notify(`Stopped dumping ${at.schema}`);
    else useApp.getState().notify(`Dumped ${r.native ? `${at.schema} with ${r.native}` : `${r.tables} table${r.tables === 1 ? "" : "s"}${req.data ? `, ${r.rows.toLocaleString()} rows` : ""}`} to ${file}${r.warnings?.length ? " — " + r.warnings.join(" ") : ""}`,
      revealAction(path));
  } catch (e) {
    done = true;
    if (isCancelled(e)) useApp.getState().notify(`Stopped dumping ${at.schema}`); else useApp.getState().fail(e);
  } finally { done = true; window.clearInterval(tick); }
}

/** "Run SQL file…" in the tree: restores a dump or runs a script in that schema. */
let openScript: (at: ImportAt) => void = () => {};
function ScriptHost() {
  const [at, setAt] = useState<ImportAt>();
  useEffect(() => { openScript = setAt; return () => { openScript = () => {}; }; }, []);
  return at ? <ScriptDialog key={at.conn.id + "/" + (at.database ?? "") + "/" + at.schema} at={at} onClose={() => setAt(undefined)} /> : null;
}

/** Which file to run, and whether it runs as one transaction (PostgreSQL, SQLite) — then it runs with a toast (Stop). */
function ScriptDialog({ at, onClose }: { at: ImportAt; onClose(): void }) {
  const canAtomic = at.conn.driver === "postgres" || at.conn.driver === "sqlite";
  const [path, setPath] = useState("");
  const [atomic, setAtomic] = useState(canAtomic);
  const pick = async () => { try { const p = await api.dbPickScriptFile(); if (p) setPath(p); } catch (e) { useApp.getState().fail(e); } };
  const go = () => {
    if (!path) return;
    onClose();
    void runScript(at, { database: at.database, schema: at.schema, path, atomic: canAtomic && atomic });
  };
  return (
    <Dialog plain title={`Run a SQL file in ${at.database ? at.database + " · " : ""}${at.schema}`} sub="The file's statements run in order on a connection of their own and stop at the first that fails. They change data: a dump with DROP TABLE replaces what is there."
      onClose={onClose} onSubmit={go}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={!path}>Run</button></>}>
      <div className="dbx-row">
        <button type="button" className="btn" onClick={() => void pick()}>Choose file…</button>
        <span className="grow ellipsis faint" title={path}>{path || "No file chosen (.sql or .sql.gz)"}</span>
      </div>
      <div className="dbx-row dbx-imp-opts">
        <label className="dbx-check" title={canAtomic ? "One transaction: a failure leaves nothing behind" : "This engine commits each DDL statement by itself"}><input type="checkbox" checked={canAtomic && atomic} disabled={!canAtomic} onChange={(e) => setAtomic(e.target.checked)} /><span>All or nothing (one transaction)</span></label>
      </div>
    </Dialog>
  );
}

/** Runs the file: a toast counts the statements as they go, with Stop. */
async function runScript(at: ImportAt, req: DBScriptReq) {
  const file = req.path.split("/").pop(), ac = new AbortController(), token = crypto.randomUUID();
  const stop = [{ label: "Stop", run: () => ac.abort() }];
  let done = false;
  useApp.getState().notify(`Running ${file}…`, stop);
  const tick = window.setInterval(() => void api.dbExportProgress(token).then((n) => { if (!done && n) useApp.getState().notify(`Running ${file} · ${n.toLocaleString()} statements…`, stop); }, () => {}), 1000);
  try {
    const r = await api.dbRunScript(at.conn.id, token, req, ac.signal);
    done = true;
    if (ac.signal.aborted) useApp.getState().notify(`Stopped ${file}${req.atomic ? " — nothing was changed" : ""}`);
    else useApp.getState().notify(`Ran ${r.statements.toLocaleString()} statement${r.statements === 1 ? "" : "s"} from ${file} in ${(r.ms / 1000).toFixed(1)}s`);
    void useDB.getState().loadTree(at.conn.id, at.database ?? "");
  } catch (e) {
    done = true;
    if (isCancelled(e)) useApp.getState().notify(`Stopped ${file}${req.atomic ? " — nothing was changed" : ""}`); else useApp.getState().fail(e);
  } finally { done = true; window.clearInterval(tick); }
}

type ImportAt = { conn: VaultEntry; schema: string; database?: string; table?: string };
/** "Import data…" in the tree: opens the import on that schema, or into that table (set by ImportHost while the screen is up). */
let openImport: (at: ImportAt) => void = () => {};
function ImportHost() {
  const [at, setAt] = useState<ImportAt>();
  useEffect(() => { openImport = setAt; return () => { openImport = () => {}; }; }, []);
  return at ? <ImportDialog key={at.conn.id + "/" + (at.database ?? "") + "/" + at.schema + "/" + (at.table ?? "")} at={at} onClose={() => setAt(undefined)} /> : null;
}

const IMPORT_FORMATS: DBImportFormat[] = ["csv", "tsv", "json", "jsonl", "xlsx"];
const ENCODINGS = ["utf-8", "utf-16le", "utf-16be", "windows-1252"];
/** A guessed kind as a column type, per engine — types the text sent converts to. */
const KIND_TYPE: Record<DBImportPreview["types"][number], Partial<Record<DBDriver, string>>> = {
  int: { postgres: "bigint", mysql: "bigint", sqlite: "INTEGER" },
  decimal: { postgres: "numeric", mysql: "decimal(20,6)", sqlite: "REAL" },
  bool: { postgres: "boolean", mysql: "varchar(5)", sqlite: "TEXT" },
  date: { postgres: "date", mysql: "date", sqlite: "TEXT" },
  timestamp: { postgres: "timestamp", mysql: "datetime", sqlite: "TEXT" },
  text: { postgres: "text", mysql: "text", sqlite: "TEXT" },
};
type ImpCol = { on: boolean; name: string; type: string; key: boolean };
/** s without the underscores at its ends (a loop: /^_+|_+$/ backtracks on a long run of them). */
const trimUnderscores = (s: string) => { let a = 0, b = s.length; while (a < b && s[a] === "_") a++; while (b > a && s[b - 1] === "_") b--; return s.slice(a, b); };
const tableNameOf = (path: string) => trimUnderscores((path.split(/[\\/]/).pop() ?? "").replace(/\.[^.]+$/, "").replace(/\W+/g, "_")).toLowerCase() || "data";

/** A file's rows into a table: the file read (again whenever how to read it changes), its columns mapped to a new table's or one there's,
 *  then imported in batches — a count while it runs, Stop, and the batches done stay. */
function ImportDialog({ at, onClose }: { at: ImportAt; onClose(): void }) {
  const driver = at.conn.driver as DBDriver;
  const [opts, setOpts] = useState<DBImportOpts>({ path: "" });
  const [pv, setPv] = useState<DBImportPreview>();
  const [reading, setReading] = useState(false);
  const [pvErr, setPvErr] = useState<string>();
  const [create, setCreate] = useState(!at.table);
  const [table, setTable] = useState(at.table ?? "");
  const [info, setInfo] = useState<DBTableInfo>();
  const [cols, setCols] = useState<ImpCol[]>([]);
  const [emptyNull, setEmptyNull] = useState(true);
  const [nullText, setNullText] = useState("");
  const [mode, setMode] = useState<"append" | "truncate">("append");
  const [conflict, setConflict] = useState<"error" | "skip" | "update">("error");
  const [run, setRun] = useState<{ ac: AbortController; n: number }>();
  const [err, setErr] = useState<string>();
  const runAc = useRef<AbortController | undefined>(undefined);
  const colsKey = useRef("");
  useEffect(() => () => runAc.current?.abort(), []);
  const tree = useDB((d) => d.trees[treeKey(at.conn.id, at.database ?? "")]);
  const tables = (tree?.find((s) => s.name === at.schema)?.objects ?? []).filter((o) => o.kind === "table").map((o) => o.name);
  const setOpt = (p: Partial<DBImportOpts>) => setOpts((o) => ({ ...o, ...p }));
  const fresh = (p: DBImportPreview): ImpCol[] => p.columns.map((c, i) => ({ on: true, name: c, type: KIND_TYPE[p.types[i]]?.[driver] ?? "text", key: false }));
  useEffect(() => {
    if (!opts.path) return;
    const ac = new AbortController();
    setReading(true);
    setPvErr(undefined);
    api.dbImportPreview(opts, ac.signal).then((p) => {
      if (ac.signal.aborted) return;
      setPv(p);
      const k = p.columns.join("\u0000");
      if (k !== colsKey.current) { colsKey.current = k; setCols(fresh(p)); } // the same columns read again keep what was set
      if (!at.table) setTable((t) => t || tableNameOf(opts.path));
    }, (e) => { if (!ac.signal.aborted && !isCancelled(e)) { setPv(undefined); setPvErr(errMsg(e)); } }).finally(() => { if (!ac.signal.aborted) setReading(false); });
    return () => ac.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [opts, driver, at.table]);
  useEffect(() => {
    if (create || !table) { setInfo(undefined); return; }
    let live = true;
    api.dbTable(at.conn.id, at.database ?? "", at.schema, table).then((i) => { if (live) setInfo(i); }, (e) => { if (live) setErr(errMsg(e)); });
    return () => { live = false; };
  }, [create, table, at.conn.id, at.database, at.schema]);
  // Into a table there: each file column goes to its column of the same name (case aside), else it's skipped.
  useEffect(() => {
    if (create || !info || !pv) return;
    setCols(pv.columns.map((c) => { const m = info.columns.find((x) => x.name.toLowerCase() === c.toLowerCase()); return { on: !!m, name: m?.name ?? "", type: m?.type ?? "", key: false }; }));
  }, [create, info, pv]);
  const setCol = (i: number, p: Partial<ImpCol>) => setCols((l) => l.map((c, j) => (j === i ? { ...c, ...p } : c)));
  const intoNew = (on: boolean) => { setCreate(on); if (on && pv) setCols(fresh(pv)); if (!on && at.table) setTable(at.table); };
  const pick = async () => {
    try { const p = await api.dbPickImportFile(); if (p) { colsKey.current = ""; setOpts({ path: p }); } } catch (e) { useApp.getState().fail(e); }
  };
  const fmt = opts.format ?? pv?.format;
  const chosen = cols.map((c, i) => ({ ...c, source: i })).filter((c) => c.on && c.name.trim());
  const ready = !!pv && !reading && !!table.trim() && chosen.length > 0 && (!create || chosen.every((c) => c.type.trim())) && (conflict !== "update" || !create || chosen.some((c) => c.key));
  const sampleOf = (i: number) => (pv?.sample ?? []).slice(0, 3).map((r) => r[i] ?? "NULL").join(" · ");
  const start = async () => {
    if (!pv) return;
    const name = table.trim(), where = `${at.schema}.${name}`;
    const req: DBImportReq = {
      path: opts.path, noHeader: opts.noHeader, sheet: pv.sheet, format: pv.format, encoding: pv.encoding || undefined, delimiter: pv.delimiter || undefined,
      fingerprint: pv.fingerprint, database: at.database, schema: at.schema, table: name, create,
      columns: chosen.map((c) => ({ source: c.source, name: c.name.trim(), ...(create ? { type: c.type.trim(), key: c.key } : {}) })),
      emptyNull, nullText: nullText || undefined, mode: create ? undefined : mode, conflict,
    };
    const ok = await useApp.getState().confirm({
      title: at.conn.prod ? `Import into ${where} on ${at.conn.name} — a production database?` : `Import ${pv.rows.toLocaleString()} rows into ${where}?`,
      body: [
        create ? `A new table ${name} is made first, with ${chosen.length} column${chosen.length === 1 ? "" : "s"}.` : `Into the table as it is: ${chosen.length} of its columns.`,
        !create && mode === "truncate" ? "The table is emptied first — the rows in it now are gone." : "",
        "Rows go in batches of up to 500, each saved on its own: when one fails or you stop, the batches before it stay.",
        conflict === "skip" ? "A row whose key is there already is left as it is." : conflict === "update" ? "A row whose key is there already is updated." : "A row whose key is there already stops the import.",
      ].filter(Boolean),
      ok: "Import", danger: !!at.conn.prod || (!create && mode === "truncate"),
    });
    if (!ok) return;
    const ac = new AbortController(), token = crypto.randomUUID();
    runAc.current = ac;
    setRun({ ac, n: 0 });
    setErr(undefined);
    const tick = window.setInterval(() => void api.dbImportProgress(token).then((n) => setRun((r) => (r && r.ac === ac ? { ...r, n } : r)), () => {}), 500);
    const stoppedMsg = "Stopped — the batches before it stay imported.";
    try {
      const r = await api.dbImport(at.conn.id, token, req, ac.signal);
      if (ac.signal.aborted) { setErr(stoppedMsg); return; }
      useApp.getState().notify(`Imported ${r.rows.toLocaleString()} row${r.rows === 1 ? "" : "s"} into ${name}`);
      for (const t of useDB.getState().tabs) if (t.kind === "table" && t.conn === at.conn.id && t.schema === at.schema && t.table === name) tableViews.delete(t.id);
      refreshTree(at.conn.id, at.database);
      useDB.getState().openTable(at.conn.id, at.schema, name, "data", at.database);
      onClose();
    } catch (e) { setErr(isCancelled(e) ? stoppedMsg : errMsg(e)); } finally {
      window.clearInterval(tick);
      setRun(undefined);
      void useDB.getState().loadHistory();
    }
  };
  const listId = "dbx-imp-types-" + driver;
  return (
    <Dialog wide plain className="dbx-diff-dlg" title={`Import into ${at.database ? at.database + " · " : ""}${at.schema}`} sub="CSV, TSV, JSON, JSON lines or Excel — read and checked before anything goes in."
      onClose={() => { runAc.current?.abort(); onClose(); }}
      foot={<>
        {run ? <button type="button" className="btn" onClick={() => run.ac.abort()}><Icon name="stop" size={12} />Stop</button> : <button type="button" className="btn" onClick={onClose}>Cancel</button>}
        <button type="button" className="btn primary" disabled={!ready || !!run} onClick={() => void start()}>{run ? `Importing… ${run.n.toLocaleString()} rows` : `Import${pv ? ` ${pv.rows.toLocaleString()} rows` : ""}…`}</button>
      </>}>
      <div className="dbx-row">
        <button type="button" className="btn" disabled={!!run} onClick={() => void pick()}><Icon name="file" size={12} />{opts.path ? "Another file…" : "Choose a file…"}</button>
        <span className="mono ellipsis grow" title={opts.path}>{opts.path || <span className="faint">No file yet</span>}</span>
      </div>
      {opts.path && <div className="dbx-row dbx-imp-opts">
        <label className="f"><span className="vault-lbl">Format</span>
          <Select value={opts.format ?? ""} onChange={(v) => setOpt({ format: (v || undefined) as DBImportFormat | undefined, sheet: undefined })}
            options={[{ value: "", label: pv ? `Found: ${pv.format.toUpperCase()}` : "Detect" }, ...IMPORT_FORMATS.map((f) => ({ value: f, label: f.toUpperCase() }))]} /></label>
        {fmt === "csv" && <label className="f"><span className="vault-lbl">Delimiter</span>
          <input className="input mono" style={{ width: 70 }} value={opts.delimiter === "\t" ? "\\t" : opts.delimiter ?? ""} placeholder={pv?.delimiter === "\t" ? "\\t" : pv?.delimiter} maxLength={2}
            title="One character — \\t for a tab; empty: detected" onChange={(e) => setOpt({ delimiter: e.target.value === "\\t" ? "\t" : e.target.value || undefined })} /></label>}
        {fmt !== "xlsx" && <label className="f"><span className="vault-lbl">Encoding</span>
          <Select value={opts.encoding ?? ""} onChange={(v) => setOpt({ encoding: v || undefined })}
            options={[{ value: "", label: pv?.encoding ? `Found: ${pv.encoding}` : "Detect" }, ...ENCODINGS.map((x) => ({ value: x, label: x }))]} /></label>}
        {fmt === "xlsx" && (pv?.sheets?.length ?? 0) > 1 && <label className="f"><span className="vault-lbl">Sheet</span>
          <Select value={opts.sheet ?? pv?.sheet ?? ""} onChange={(v) => setOpt({ sheet: v })} options={(pv?.sheets ?? []).map((s) => ({ value: s, label: s }))} /></label>}
        {(fmt === "csv" || fmt === "tsv" || fmt === "xlsx") && <label className="dbx-check"><input type="checkbox" checked={!opts.noHeader} onChange={(e) => setOpt({ noHeader: !e.target.checked || undefined })} /><span>First row is the header</span></label>}
      </div>}
      {reading && <Loading text="Reading the file…" sub="Every row — counting them and guessing the columns' types" />}
      {pvErr && <ErrLine err={pvErr} />}
      {pv && !reading && <>
        <div className="dbx-diff-sum">{pv.rows.toLocaleString()} rows · {pv.columns.length} columns · {pv.format.toUpperCase()}{pv.encoding ? ` · ${pv.encoding}` : ""}{pv.delimiter ? ` · delimiter ${pv.delimiter === "\t" ? "tab" : pv.delimiter}` : ""}{pv.sheet ? ` · sheet ${pv.sheet}` : ""}</div>
        <h3>Into</h3>
        <div className="dbx-row dbx-imp-opts">
          <label className="dbx-check"><input type="radio" name="dbx-imp-into" checked={create} onChange={() => intoNew(true)} /><span>A new table</span></label>
          <label className="dbx-check"><input type="radio" name="dbx-imp-into" checked={!create} onChange={() => intoNew(false)} /><span>A table there</span></label>
          {create ? <input className="input mono" value={table} placeholder="the new table's name" spellCheck={false} onChange={(e) => setTable(e.target.value)} />
            : <Select className="mono" value={table} onChange={setTable} options={[{ value: "", label: "table…", disabled: true }, ...tables.map((t) => ({ value: t, label: t }))]} />}
        </div>
        <h3>Columns</h3>
        <table className="dbx-tbl dbx-edit-tbl">
          <thead><tr><th /><th>In the file</th><th>Looks like</th><th>Sample</th><th>{create ? "Column" : "Goes to"}</th>{create && <th>Type</th>}{create && <th title="In the primary key">Key</th>}</tr></thead>
          <tbody>{pv.columns.map((c, i) => {
            const r = cols[i];
            if (!r) return null;
            return (
              <tr key={i} className={r.on ? undefined : "gone"}>
                <td><input type="checkbox" checked={r.on} onChange={(e) => setCol(i, { on: e.target.checked })} /></td>
                <td className="mono">{c}</td>
                <td className="faint">{pv.types[i]}</td>
                <td className="mono faint"><span className="ellipsis" style={{ display: "block", maxWidth: 200 }} title={sampleOf(i)}>{sampleOf(i)}</span></td>
                <td>{create ? <input className="input mono" value={r.name} disabled={!r.on} spellCheck={false} onChange={(e) => setCol(i, { name: e.target.value })} />
                  : <Select className="mono" value={r.name} disabled={!r.on} onChange={(v) => setCol(i, { name: v, on: !!v })}
                    options={[{ value: "", label: "— skip —" }, ...(info?.columns ?? []).map((x) => ({ value: x.name, label: `${x.name} · ${x.type}` }))]} />}</td>
                {create && <td><input className="input mono" list={listId} value={r.type} disabled={!r.on} spellCheck={false} onChange={(e) => setCol(i, { type: e.target.value })} /></td>}
                {create && <td><input type="checkbox" checked={r.key} disabled={!r.on} onChange={(e) => setCol(i, { key: e.target.checked, type: e.target.checked && driver === "mysql" && /^text$/i.test(r.type) ? "varchar(255)" : r.type })} /></td>}
              </tr>
            );
          })}</tbody>
        </table>
        <datalist id={listId}>{(COMMON_TYPES[driver] ?? []).map((t) => <option key={t} value={t} />)}</datalist>
        <h3>Options</h3>
        <div className="dbx-row dbx-imp-opts">
          <label className="dbx-check"><input type="checkbox" checked={emptyNull} onChange={(e) => setEmptyNull(e.target.checked)} /><span>An empty cell is NULL</span></label>
          <label className="f"><span className="vault-lbl">Also NULL when it reads</span><input className="input mono" style={{ width: 90 }} value={nullText} placeholder="\N" spellCheck={false} onChange={(e) => setNullText(e.target.value)} /></label>
          {!create && <label className="f"><span className="vault-lbl">First</span><Select value={mode} onChange={(v) => setMode(v as "append" | "truncate")}
            options={[{ value: "append", label: "keep its rows" }, { value: "truncate", label: "empty the table" }]} /></label>}
          <label className="f"><span className="vault-lbl">A key already there</span><Select value={conflict} onChange={(v) => setConflict(v as "error" | "skip" | "update")}
            options={[{ value: "error", label: "stops the import" }, { value: "skip", label: "is skipped" }, { value: "update", label: "is updated" }]} /></label>
        </div>
        {create && conflict === "update" && !chosen.some((c) => c.key) && <div className="hint">Updating rows already there needs a key — tick Key on a column.</div>}
      </>}
      {err && <div style={{ marginTop: 8 }}><ErrLine err={err} /></div>}
    </Dialog>
  );
}

/** "Search data…" in the tree: opens the data search on that schema (set by DataSearchHost while the screen is up). */
let openDataSearch: (at: DiffAt) => void = () => {};
function DataSearchHost() {
  const [at, setAt] = useState<DiffAt>();
  useEffect(() => { openDataSearch = setAt; return () => { openDataSearch = () => {}; }; }, []);
  return at ? <DataSearchDialog key={at.conn.id + "/" + (at.database ?? "") + "/" + at.schema} at={at} onClose={() => setAt(undefined)} /> : null;
}

/** A word looked for in every table's text columns of a schema: the tables it's in, a few rows each (the cells that have it marked), and the SELECT that finds them all. */
function DataSearchDialog({ at, onClose }: { at: DiffAt; onClose(): void }) {
  const [term, setTerm] = useState("");
  const [res, setRes] = useState<DBSearchRes>();
  const [busy, setBusy] = useState<AbortController>();
  const [err, setErr] = useState<string>();
  const [open, setOpen] = useState<string>();
  const live = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => live.current?.abort(), []);
  const search = async () => {
    live.current?.abort();
    const ac = (live.current = new AbortController());
    setBusy(ac); setErr(undefined); setRes(undefined);
    try {
      const r = await api.dbSearchData(at.conn.id, { database: at.database, schema: at.schema, term: term.trim() }, ac.signal);
      if (!ac.signal.aborted) { setRes(r); setOpen(r.hits[0]?.table); }
    } catch (e) { if (!isCancelled(e)) setErr(errMsg(e)); } finally { if (live.current === ac) setBusy(undefined); }
  };
  const needle = term.trim().toLowerCase();
  return (
    <Dialog wide plain className="dbx-diff-dlg" title={`Search the data in ${at.database ? at.database + " · " : ""}${at.schema}`}
      sub="Every table's text columns, a few rows each — it reads table by table, so a big schema takes a while; Stop stops it."
      onClose={onClose} onSubmit={() => { if (term.trim() && !busy) void search(); }}
      foot={<button type="button" className="btn" onClick={onClose}>Close</button>}>
      <div className="dbx-row">
        <input className="input grow" autoFocus value={term} placeholder="What to look for (case doesn't matter)" spellCheck={false} onChange={(e) => setTerm(e.target.value)} />
        {busy ? <button type="button" className="btn" onClick={() => busy.abort()}><Icon name="stop" size={12} />Stop</button>
          : <button type="submit" className="btn primary" disabled={!term.trim()}>Search</button>}
      </div>
      {err && <div style={{ marginTop: 8 }}><ErrLine err={err} /></div>}
      {busy && <Loading text={`Looking for “${term.trim()}”…`} sub="Table by table" />}
      {res && <>
        <div className="dbx-diff-sum">{res.hits.length ? `Found in ${res.hits.length} of ${res.searched} tables` : `Not found in ${res.searched} tables`}{res.failed?.length ? ` · ${res.failed.length} couldn't be searched` : ""}</div>
        {!!res.failed?.length && <div className="hint">{res.failed.join(" · ")}</div>}
        {res.hits.map((h) => (
          <div key={h.table}>
            <div className="dbx-diff-row" role="button" tabIndex={0} onClick={() => setOpen(open === h.table ? undefined : h.table)} onKeyDown={keyClick(() => setOpen(open === h.table ? undefined : h.table))} title={`Looked in ${h.looked.join(", ")}`}>
              <Icon name={open === h.table ? "chevD" : "chevR"} size={10} /><span className="mono grow ellipsis">{h.table}</span>
              <span className="dbx-n">{h.found.rows.length}{h.found.more ? "+" : ""}</span>
              <button type="button" className="btn ghost xs" title="Every row it's in, in a query tab" onClick={(e) => { e.stopPropagation(); useDB.getState().openQuery(at.conn.id, h.query, `Found in ${h.table}`, at.database); onClose(); }}><Icon name="code" size={11} />Open</button>
            </div>
            {open === h.table && <div className="dbx-found-rows"><table className="dbx-tbl">
              <thead><tr>{h.found.columns.map((c, j) => <th key={j}>{c.name}</th>)}</tr></thead>
              <tbody>{h.found.rows.map((row, i) => <tr key={i}>{row.map((v, j) => {
                const s = cellText(v), hit = !!needle && h.looked.includes(h.found.columns[j]?.name ?? "") && s.toLowerCase().includes(needle);
                return <td key={j} className={"mono" + (hit ? " dbx-hit" : "")}>{v === null ? <span className="dbx-null">NULL</span> : clip(s)}</td>;
              })}</tr>)}</tbody>
            </table></div>}
          </div>
        ))}
      </>}
    </Dialog>
  );
}

function DDL({ conn, info, database }: { conn: VaultEntry; info: DBTableInfo; database?: string }) {
  return (
    <div className="dbx-scroll">
      <div className="bq-row" style={{ marginBottom: 8 }}>
        <button className="btn sm" onClick={() => void copyText(info.ddl, "the DDL")}><Icon name="copy" size={12} />Copy</button>
        <button className="btn sm ghost" onClick={() => useDB.getState().openQuery(conn.id, info.ddl, info.name + " DDL", database)}><Icon name="code" size={12} />Open in a query tab</button>
      </div>
      <pre className="dbx-ddl">{info.ddl || "—"}</pre>
    </div>
  );
}

// ---------------------------------------------------------------- MongoDB: Aggregations, Schema, Indexes (as Compass has them)

/** Last in a pipeline: each document wrapped in one field, so it comes back whole (DocList's form) — its fields in order, the missing ones left out. */
const AS_DOC = `{ "$project": { "_id": 0, "doc": "$$ROOT" } }`;
/** Stages that write their output to a collection (last in a pipeline). */
const WRITES = /^\$(out|merge)$/;
const AGG_PREVIEW = 20;
/** The stages offered, with the body a new one starts with. */
const STAGES: [string, string][] = [
  ["$match", `{ status: "active" }`],
  ["$project", `{ _id: 0, name: 1 }`],
  ["$addFields", `{ total: { $sum: "$items.price" } }`],
  ["$set", `{ checked: true }`],
  ["$unset", `"field"`],
  ["$group", `{ _id: "$status", count: { $sum: 1 } }`],
  ["$sort", `{ _id: -1 }`],
  ["$limit", `10`],
  ["$skip", `10`],
  ["$unwind", `"$items"`],
  ["$lookup", `{ from: "other", localField: "otherId", foreignField: "_id", as: "other" }`],
  ["$count", `"total"`],
  ["$sortByCount", `"$status"`],
  ["$facet", `{ byStatus: [{ $sortByCount: "$status" }] }`],
  ["$bucket", `{ groupBy: "$price", boundaries: [0, 100, 1000], default: "other" }`],
  ["$bucketAuto", `{ groupBy: "$price", buckets: 5 }`],
  ["$replaceRoot", `{ newRoot: "$field" }`],
  ["$replaceWith", `"$field"`],
  ["$sample", `{ size: 100 }`],
  ["$graphLookup", `{ from: "other", startWith: "$parentId", connectFromField: "parentId", connectToField: "_id", as: "ancestors" }`],
  ["$unionWith", `{ coll: "other" }`],
  ["$out", `"results"`],
  ["$merge", `{ into: "results" }`],
];
const hintOf = (op: string) => STAGES.find(([o]) => o === op)?.[1] ?? "{}";
const stageText = (s: AggStage) => `{ ${s.op}: ${s.body.trim() || "{}"} }`;
const pipelineText = (list: AggStage[]) => (list.length ? `[\n${list.map((s) => "  " + stageText(s)).join(",\n")}\n]` : "[]");

/** Aggregations, for the app session (by tab id): the output on screen. */
const aggOuts = new Map<string, { res?: DBResult; err?: string; upTo?: number }>();

/** Compass' Aggregations: a pipeline built stage by stage (kept with the tab); ▶ on a stage shows the output up to it, Run the whole pipeline's. */
function MongoAggregations({ tab, info, head }: { tab: DBTab; info: DBTableInfo; head: React.ReactNode }) {
  const D = useDB.getState();
  const stages = tab.stages ?? [];
  const saved = aggOuts.get(tab.id);
  const [res, setRes] = useState<DBResult | undefined>(saved?.res);
  const [err, setErr] = useState<string | undefined>(saved?.err);
  const [upTo, setUpTo] = useState<number | undefined>(saved?.upTo); // the output shown: up to this stage (none: the whole pipeline's)
  const [busy, setBusy] = useState(false);
  const [sure, setSure] = useState(false); // Run clicked once on a pipeline that writes
  useEffect(() => { aggOuts.set(tab.id, { res, err, upTo }); });
  useEffect(() => { if (!sure) return; const t = setTimeout(() => setSure(false), 3000); return () => clearTimeout(t); }, [sure]);
  const coll = mongoColl(tab.table!);
  const enabled = stages.filter((s) => !s.off);
  const writes = enabled.length > 0 && WRITES.test(enabled[enabled.length - 1].op);
  const put = (next: AggStage[]) => D.patchTab(tab.id, { stages: next });
  const set = (i: number, p: Partial<AggStage>) => put(stages.map((s, j) => (j === i ? { ...s, ...p } : s)));
  const setOp = (i: number, op: string) => { const s = stages[i]; set(i, { op, body: !s.body.trim() || s.body === hintOf(s.op) ? hintOf(op) : s.body }); };
  const add = (at = stages.length) => { const next = [...stages]; next.splice(at, 0, { op: "$match", body: hintOf("$match") }); put(next); };
  const move = (i: number, d: -1 | 1) => { const next = [...stages]; [next[i], next[i + d]] = [next[i + d], next[i]]; put(next); };
  const run = async (at?: number) => {
    const list = (at === undefined ? stages : stages.slice(0, at + 1)).filter((s) => !s.off);
    const write = list.length > 0 && WRITES.test(list[list.length - 1].op);
    if (write && at !== undefined) { setUpTo(at); setRes(undefined); setErr(`${list[list.length - 1].op} writes its output to a collection — it runs only with Run.`); return; }
    if (write && !sure) { setSure(true); return; }
    setSure(false); setBusy(true); setErr(undefined); setUpTo(at);
    const parts = list.map(stageText);
    if (!write) parts.push(...(at === undefined ? [] : [`{ $limit: ${AGG_PREVIEW} }`]), AS_DOC);
    try {
      const r = await mongoRun(tab.conn, tab.schema!, `${coll}.aggregate([${parts.join(", ")}])`, at === undefined ? 1000 : AGG_PREVIEW);
      setRes(r);
      if (write) { useApp.getState().notify(`Ran the pipeline — ${list[list.length - 1].op} wrote its output`); void D.refresh(tab.conn); }
    } catch (e) { setRes(undefined); setErr(errMsg(e)); } finally { setBusy(false); }
  };
  const saveView = async (x: number, y: number) => {
    const name = (await askText(x, y, "Save the pipeline as a view", tab.table + "_view"))?.trim();
    if (!name) return;
    try {
      await mongoRun(tab.conn, tab.schema!, `db.createView(${JSON.stringify(name)}, ${JSON.stringify(tab.table)}, ${pipelineText(enabled)})`);
      useApp.getState().notify(`Created the view ${name}`);
      void D.refresh(tab.conn);
    } catch (e) { useApp.getState().fail(e); }
  };
  const shown = upTo === undefined ? undefined : stages[upTo];
  return (
    <>
      <div className="dbx-bar">
        {head}
        <span className="spacer" />
        <button className="btn sm ghost" disabled={!enabled.length} onClick={() => void copyText(pipelineText(enabled), "the pipeline")}><Icon name="copy" size={12} />Copy</button>
        <button className="btn sm ghost" onClick={() => D.openQuery(tab.conn, `use ${tab.schema}\n${coll}.aggregate(${pipelineText(enabled)})`, tab.table + " pipeline")}><Icon name="code" size={12} />Open in a query tab</button>
        <button className="btn sm ghost" disabled={!enabled.length || writes} title={info.kind === "view" ? "A view on this view" : "A read-only view of the pipeline's output"} onClick={(e) => void saveView(e.clientX, e.clientY)}><Icon name="eye" size={12} />Save as view…</button>
        <button className={"btn sm " + (sure ? "danger" : "primary")} disabled={busy} title={writes ? "The last stage writes its output to a collection" : "The whole pipeline's output (up to 1,000 documents)"} onClick={() => void run()}>
          <Icon name="play" size={12} />{sure ? "It writes — click again" : busy && upTo === undefined ? "Running…" : "Run"}
        </button>
      </div>
      <div className="mg-agg">
        <div className="mg-stages">
          {!stages.length && <div className="faint">No stage yet — without any, the pipeline outputs the documents as they are.</div>}
          {stages.map((s, i) => (
            <div key={i} className={"mg-stage" + (s.off ? " off" : "") + (upTo === i ? " on" : "")}>
              <div className="mg-stage-head">
                <span className="mg-stage-n">{i + 1}</span>
                <Select className="mono" value={s.op} onChange={(v) => setOp(i, v)} options={STAGES.map(([op]) => ({ value: op, label: op }))} />
                <label className="mg-check" title="In the pipeline (off: left out when it runs)"><input type="checkbox" checked={!s.off} onChange={() => set(i, { off: !s.off })} />On</label>
                <span className="spacer" />
                <button className="btn ghost xs icon" title={`The output up to this stage (the first ${AGG_PREVIEW} documents) — ⌘↵ in the stage`} disabled={busy || s.off} onClick={() => void run(i)}><Icon name="play" size={12} /></button>
                <button className="btn ghost xs icon" title="Move up" disabled={i === 0} onClick={() => move(i, -1)}><Icon name="chevU" size={12} /></button>
                <button className="btn ghost xs icon" title="Move down" disabled={i === stages.length - 1} onClick={() => move(i, 1)}><Icon name="chevD" size={12} /></button>
                <button className="btn ghost xs icon" title="Add a stage after this one" onClick={() => add(i + 1)}><Icon name="plus" size={12} /></button>
                <button className="btn ghost xs icon" title="Remove the stage" onClick={() => put(stages.filter((_, j) => j !== i))}><Icon name="trash" size={12} /></button>
              </div>
              <textarea className="input mono mg-stage-body" spellCheck={false} rows={Math.min(14, Math.max(3, s.body.split("\n").length + 1))} value={s.body}
                onChange={(e) => set(i, { body: e.target.value })}
                onKeyDown={(e) => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); void run(i); } }} />
            </div>
          ))}
          <button className="btn sm" onClick={() => add()}><Icon name="plus" size={12} />Add stage</button>
        </div>
        <div className="mg-out">
          <div className="mg-out-head">
            {busy ? "Running…"
              : shown ? `After stage ${upTo! + 1} (${shown.op}) — a preview of the first ${AGG_PREVIEW} documents`
              : res ? `The pipeline's output — ${res.rows.length.toLocaleString()}${res.more ? "+" : ""} documents in ${res.ms} ms`
              : "The output shows here"}
          </div>
          {err ? <div className="dbx-pad"><ErrLine err={err} /></div>
            : res ? <DocList res={res} offset={0} empty="The pipeline outputs no document." onFilter={(w) => put([...stages, { op: "$match", body: w }])} onChanged={() => undefined} />
            : <div className="dbx-empty">Run the pipeline — or ▶ on a stage to see the documents up to it.</div>}
        </div>
      </div>
    </>
  );
}

/** A field as the Schema page counts it: in how many documents, its types and values (scalars; from arrays too), nested fields under it. */
type FieldStat = { path: string; name: string; depth: number; n: number; types: Record<string, number>; vals: Map<string, number>; kids: string[]; min?: number; max?: number };
type SchemaStats = { docs: number; top: string[]; fields: Map<string, FieldStat> };
const CALL_TYPES: Record<string, string> = { ObjectId: "ObjectId", ISODate: "Date", NumberLong: "Int64", NumberInt: "Int32", NumberDecimal: "Decimal128", UUID: "UUID", BinData: "Binary", Timestamp: "Timestamp" };
const TYPE_COLORS: Record<string, string> = {
  String: "#3b82f6", Int32: "#10b981", Int64: "#059669", Double: "#14b8a6", Decimal128: "#0d9488", Boolean: "#f59e0b", Date: "#8b5cf6", ObjectId: "#ec4899",
  Document: "#64748b", Array: "#0ea5e9", Null: "#9ca3af", Binary: "#a16207", UUID: "#db2777", Timestamp: "#7c3aed", RegExp: "#ef4444",
};
const typeColor = (t: string) => TYPE_COLORS[t] ?? "#94a3b8";

/** A value's BSON type, from how the backend writes it (5.0 is a double, 5 an int). */
function mvType(v: MV): string {
  switch (v.k) {
    case "str": return "String";
    case "num": return /[.eE]|NaN|Infinity/.test(v.s) ? "Double" : "Int32";
    case "bool": return "Boolean";
    case "null": return "Null";
    case "obj": return "Document";
    case "arr": return "Array";
    case "regex": return "RegExp";
  }
  const f = v.s.slice(0, v.s.indexOf("("));
  return CALL_TYPES[f] ?? f;
}

function analyzeSchema(texts: string[]): SchemaStats {
  const fields = new Map<string, FieldStat>();
  const top: string[] = [];
  let docs = 0;
  const note = (s: FieldStat, v: MV) => {
    const key = clip(v.k === "obj" || v.k === "arr" ? mvType(v) : v.k === "str" ? JSON.stringify(v.s) : v.s);
    if (s.vals.size < 2000 || s.vals.has(key)) s.vals.set(key, (s.vals.get(key) ?? 0) + 1);
    if (v.k === "num") { const n = Number(v.s); if (Number.isFinite(n)) { s.min = Math.min(s.min ?? n, n); s.max = Math.max(s.max ?? n, n); } }
  };
  const walk = (entries: [string, MV][], prefix: string, depth: number, seen: Set<string>, parent?: FieldStat) => {
    for (const [k, v] of entries) {
      const path = prefix + k;
      let s = fields.get(path);
      if (!s) { s = { path, name: k, depth, n: 0, types: {}, vals: new Map(), kids: [] }; fields.set(path, s); (parent ? parent.kids : top).push(path); }
      if (!seen.has(path)) { seen.add(path); s.n++; }
      const t = mvType(v);
      s.types[t] = (s.types[t] ?? 0) + 1;
      if (v.k === "obj") walk(v.e, path + ".", depth + 1, seen, s);
      else if (v.k === "arr") { for (const x of v.e) if (x.k === "obj") walk(x.e, path + ".", depth + 1, seen, s); else if (x.k !== "arr") note(s, x); }
      else note(s, v);
    }
  };
  for (const text of texts) {
    const v = parseShellValue(text);
    if (v?.k !== "obj") continue;
    docs++;
    walk(v.e, "", 0, new Set());
  }
  return { docs, top, fields };
}

const share = (n: number, of: number) => { if (!of) return "—"; const p = (n / of) * 100; return n === of ? "100%" : (p < 10 ? p.toFixed(1) : Math.round(p)) + "%"; };

/** Schema pages, for the app session (by tab id). */
const schemaRuns = new Map<string, { sample: number; filter: string; stats?: SchemaStats }>();

/** Compass' Schema: the fields of a sample of documents — their types, how often they're there, their values. */
function MongoSchema({ tab, head }: { tab: DBTab; head: React.ReactNode }) {
  const saved = schemaRuns.get(tab.id);
  const [sample, setSample] = useState(saved?.sample ?? 1000);
  const [filter, setFilter] = useState(saved?.filter ?? "");
  const [stats, setStats] = useState<SchemaStats | undefined>(saved?.stats);
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState<Record<string, boolean>>({});
  useEffect(() => { schemaRuns.set(tab.id, { sample, filter, stats }); });
  const analyze = async () => {
    setBusy(true); setErr(undefined);
    const f = filter.trim();
    try {
      const r = await mongoRun(tab.conn, tab.schema!, `${mongoColl(tab.table!)}.aggregate([${f ? `{ $match: ${f} }, ` : ""}{ $sample: { size: ${sample} } }, ${AS_DOC}])`, sample);
      setStats(analyzeSchema(r.rows.map((x) => (typeof x[0] === "string" ? x[0] : ""))));
      setOpen({});
    } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); }
  };
  useEffect(() => { if (!stats) void analyze(); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const rows: FieldStat[] = [];
  const flat = (paths: string[]) => { for (const p of paths) { const s = stats!.fields.get(p)!; rows.push(s); if (open[p]) flat(s.kids); } };
  if (stats) flat(stats.top);
  return (
    <>
      <div className="dbx-bar">
        {head}
        <span className="spacer" />
        <input className="input mono mg-filter" placeholder='Filter, e.g. { status: "active" }' value={filter} spellCheck={false}
          onChange={(e) => setFilter(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") void analyze(); }} />
        <Select value={String(sample)} title="How many documents to sample ($sample)" onChange={(v) => setSample(Number(v))}
          options={[100, 1000, 5000, 10000].map((n) => ({ value: String(n), label: `Sample ${n.toLocaleString()}` }))} />
        <button className="btn sm primary" disabled={busy} onClick={() => void analyze()}><Icon name="refresh" size={12} />{busy ? "Analyzing…" : "Analyze"}</button>
      </div>
      {err ? <div className="dbx-pad"><ErrLine err={err} /></div>
        : !stats ? <Loading text={`Analyzing the schema of ${tab.table}…`} sub={`A sample of ${sample.toLocaleString()} documents`} />
        : !stats.docs ? <div className="dbx-empty">{filter.trim() ? "No document matches the filter." : "The collection is empty."}</div>
        : (
          <div className="dbx-scroll">
            <h3>Fields <span className="dbx-n">{stats.fields.size} in {stats.docs.toLocaleString()} sampled documents</span></h3>
            <table className="dbx-tbl">
              <thead><tr><th>Field</th><th>Types</th><th>Present in</th><th>Values</th></tr></thead>
              <tbody>{rows.map((s) => {
                const total = Object.values(s.types).reduce((a, b) => a + b, 0);
                const types = Object.entries(s.types).sort((a, b) => b[1] - a[1]);
                const vals = [...s.vals].sort((a, b) => b[1] - a[1]).slice(0, 8);
                return (
                  <tr key={s.path}>
                    <td>
                      <div className="mg-field" style={{ paddingLeft: s.depth * 16 }} role={s.kids.length ? "button" : undefined} tabIndex={s.kids.length ? 0 : undefined}
                        onClick={s.kids.length ? () => setOpen({ ...open, [s.path]: !open[s.path] }) : undefined} onKeyDown={s.kids.length ? keyClick(() => setOpen({ ...open, [s.path]: !open[s.path] })) : undefined}>
                        <span className="mdoc-tw">{s.kids.length > 0 && <Icon name={open[s.path] ? "chevD" : "chevR"} size={9} />}</span>
                        <b className="mono">{s.name}</b>
                      </div>
                    </td>
                    <td>
                      <div className="mg-types">{types.map(([t, n]) => <span key={t} style={{ width: `${(n / total) * 100}%`, background: typeColor(t) }} title={`${t}: ${share(n, total)}`} />)}</div>
                      <div className="mg-legend">{types.map(([t, n]) => <span key={t}><i style={{ background: typeColor(t) }} />{t} {share(n, total)}</span>)}</div>
                    </td>
                    <td className="mono">{share(s.n, stats.docs)}{s.n < stats.docs && <span className="faint"> ({s.n.toLocaleString()})</span>}</td>
                    <td>
                      {s.min !== undefined && s.max !== undefined && s.min !== s.max && <div className="faint mono">{s.min.toLocaleString()} – {s.max.toLocaleString()}</div>}
                      <div className="mg-vals">
                        {vals.map(([v, n]) => (
                          <span key={v} className="mg-val" role="button" tabIndex={0} title={`${v} — ${n.toLocaleString()} times. Click to copy a filter for it`} onClick={() => void copyText(`{ ${JSON.stringify(s.path)}: ${v} }`, "the filter")}
                            onKeyDown={keyClick(() => void copyText(`{ ${JSON.stringify(s.path)}: ${v} }`, "the filter"))}>{v}<b>{n.toLocaleString()}</b></span>
                        ))}
                        {s.vals.size > vals.length && <span className="faint">{s.vals.size >= 2000 ? "2,000+" : s.vals.size.toLocaleString()} distinct</span>}
                      </div>
                    </td>
                  </tr>
                );
              })}</tbody>
            </table>
          </div>
        )}
    </>
  );
}

/** An index as the Indexes page shows it: its keys (field, 1 / -1 / "text"…), its spec, size and usage (when the server tells). */
type IxInfo = { name: string; keys: [string, string][]; spec: Record<string, DBValue>; size?: number; ops?: number; since?: string };
const IX_TYPES: [string, string][] = [["1", "1 — ascending"], ["-1", "-1 — descending"], ["text", "text"], ["2dsphere", "2dsphere"], ["hashed", "hashed"]];

const ixKind = (keys: [string, string][]) => (keys.some(([k]) => k.includes("$**")) ? "Wildcard"
  : keys.some(([, v]) => v === "text") ? "Text"
  : keys.some(([, v]) => v === "2dsphere" || v === "2d") ? "Geospatial"
  : keys.some(([, v]) => v === "hashed") ? "Hashed"
  : keys.length > 1 ? "Compound" : "Regular");

function ixProps(s: Record<string, DBValue>): [string, string?][] {
  const out: [string, string?][] = [];
  if (s.unique === true || s.name === "_id_") out.push(["Unique"]);
  if (s.sparse === true) out.push(["Sparse", "Only documents that have the fields"]);
  if (s.expireAfterSeconds != null) out.push([`TTL ${s.expireAfterSeconds}s`, "Documents expire this long after the date in the field"]);
  if (s.partialFilterExpression != null) out.push(["Partial", String(s.partialFilterExpression)]);
  if (s.collation != null) out.push(["Collation", String(s.collation)]);
  if (s.hidden === true) out.push(["Hidden", "The query planner doesn't use it"]);
  return out;
}

/** Compass' Indexes: each index with its keys, kind, size, usage and properties; create, hide and drop them. */
function MongoIndexes({ tab, info, head, onChanged }: { tab: DBTab; info: DBTableInfo; head: React.ReactNode; onChanged(): void }) {
  const db = tab.schema!, coll = mongoColl(tab.table!);
  const view = info.kind === "view";
  const [list, setList] = useState<IxInfo[]>();
  const [err, setErr] = useState<string>();
  const [ver, setVer] = useState(0);
  const [adding, setAdding] = useState(false);
  const [sure, setSure] = useState<string>(); // the index whose Drop was clicked once
  const [busy, setBusy] = useState<string>();
  useEffect(() => { if (!sure) return; const t = setTimeout(() => setSure(undefined), 3000); return () => clearTimeout(t); }, [sure]);
  useEffect(() => {
    if (view) return;
    let live = true;
    setErr(undefined);
    (async () => {
      const r = await mongoRun(tab.conn, db, `${coll}.getIndexes()`, 1000);
      // Sizes and usage need $collStats / $indexStats: left out when the user may not run them.
      const [sizes, usage] = await Promise.all([
        statsOf(tab.conn, db, `${coll}.aggregate([{ $collStats: { storageStats: {} } }, { $project: { _id: 0, s: "$storageStats.indexSizes" } }])`),
        statsOf(tab.conn, db, `${coll}.aggregate([{ $indexStats: {} }, { $project: { _id: 0, name: 1, ops: "$accesses.ops", since: "$accesses.since" } }])`),
      ]);
      const size = parseShellValue(String(sizes?.rows[0]?.[0] ?? ""));
      const used = usage ? rowsOf(usage) : [];
      return rowsOf(r).map((x): IxInfo => {
        const name = String(x.name ?? "");
        const key = parseShellValue(String(x.key ?? ""));
        const sz = size?.k === "obj" ? size.e.find(([k]) => k === name)?.[1] : undefined;
        const u = used.find((y) => y.name === name);
        return {
          name, spec: x,
          keys: key?.k === "obj" ? key.e.map(([k, v]): [string, string] => [k, v.k === "str" ? v.s : mvText(v)]) : [],
          size: sz && sz.k !== "obj" && sz.k !== "arr" ? numOf(sz.s) ?? undefined : undefined,
          ops: numOf(u?.ops) ?? undefined,
          since: typeof u?.since === "string" ? /ISODate\("([^"]+)"\)/.exec(u.since)?.[1] : undefined,
        };
      });
    })().then((l) => { if (live) setList(l); }, (e) => { if (live) setErr(errMsg(e)); });
    return () => { live = false; };
  }, [tab.conn, db, coll, ver, view]);
  const act = async (name: string, text: string, done: string) => {
    setSure(undefined); setBusy(name);
    try { await mongoRun(tab.conn, db, text); useApp.getState().notify(done); setVer((v) => v + 1); onChanged(); }
    catch (e) { useApp.getState().fail(e); } finally { setBusy(undefined); }
  };
  return (
    <>
      <div className="dbx-bar">
        {head}
        <span className="spacer" />
        {!view && <button className="btn sm ghost icon" title="Read them again" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={12} /></button>}
        {!view && <button className="btn sm primary" onClick={() => setAdding(true)}><Icon name="plus" size={12} />Create index</button>}
      </div>
      {view ? <div className="dbx-empty">A view has no indexes of its own — the collection it reads from has them.</div>
        : err ? <div className="dbx-pad"><ErrLine err={err} /></div>
        : !list ? <Loading text={`Reading the indexes of ${tab.table}…`} sub="Their keys, sizes and usage" />
        : (
          <div className="dbx-scroll">
            <h3>Indexes <span className="dbx-n">{list.length}</span></h3>
            <table className="dbx-tbl">
              <thead><tr><th>Name and keys</th><th>Type</th><th>Size</th><th>Usage</th><th>Properties</th><th /></tr></thead>
              <tbody>{list.map((x) => {
                const hidden = x.spec.hidden === true;
                return (
                  <tr key={x.name}>
                    <td>
                      <div className="mono"><b>{x.name}</b></div>
                      <div className="mg-chips">{x.keys.map(([k, v]) => <span key={k} className="chip sm mono">{k} {v === "1" ? "↑" : v === "-1" ? "↓" : v}</span>)}</div>
                    </td>
                    <td>{ixKind(x.keys)}</td>
                    <td className="mono">{x.size === undefined ? "—" : fmtBytes(x.size)}</td>
                    <td title={x.since ? "Counted since " + new Date(x.since).toLocaleString() : undefined}>{x.ops === undefined ? "—" : `${fmtCount(x.ops)} ops`}</td>
                    <td><div className="mg-chips">{ixProps(x.spec).map(([l, t]) => <span key={l} className="chip sm" title={t}>{l}</span>)}</div></td>
                    <td className="mg-ix-acts">
                      {x.name !== "_id_" && <>
                        <button className="btn ghost xs" disabled={busy === x.name} title={hidden ? "Let the query planner use it again" : "Keep it, but the query planner stops using it (MongoDB 4.4+)"}
                          onClick={() => void act(x.name, `db.runCommand({ collMod: ${JSON.stringify(tab.table)}, index: { name: ${JSON.stringify(x.name)}, hidden: ${!hidden} } })`, `${hidden ? "Unhid" : "Hid"} the index ${x.name}`)}>
                          {hidden ? "Unhide" : "Hide"}
                        </button>
                        {sure === x.name
                          ? <button className="btn xs danger" onClick={() => void act(x.name, `${coll}.dropIndex(${JSON.stringify(x.name)})`, `Dropped the index ${x.name}`)}>Drop?</button>
                          : <button className="btn ghost xs icon" title="Drop the index" disabled={busy === x.name} onClick={() => setSure(x.name)}><Icon name="trash" size={12} /></button>}
                      </>}
                    </td>
                  </tr>
                );
              })}</tbody>
            </table>
          </div>
        )}
      {adding && (
        <IndexDialog coll={coll} fields={info.columns.map((c) => c.name)} onClose={() => setAdding(false)}
          onCreate={async (text) => { await mongoRun(tab.conn, db, `${coll}.${text}`); useApp.getState().notify("Created the index"); setAdding(false); setVer((v) => v + 1); onChanged(); }} />
      )}
    </>
  );
}

/** Creating an index: its fields (each 1, -1, text, 2dsphere or hashed) and options; the command it runs shown under. */
function IndexDialog({ coll, fields, onCreate, onClose }: { coll: string; fields: string[]; onCreate(text: string): Promise<void>; onClose(): void }) {
  const [keys, setKeys] = useState<{ f: string; t: string }[]>([{ f: "", t: "1" }]);
  const [name, setName] = useState("");
  const [unique, setUnique] = useState(false);
  const [sparse, setSparse] = useState(false);
  const [hidden, setHidden] = useState(false);
  const [ttl, setTtl] = useState("");
  const [partial, setPartial] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const picked = keys.filter((k) => k.f.trim());
  const opts = [name.trim() && `name: ${JSON.stringify(name.trim())}`, unique && "unique: true", sparse && "sparse: true", hidden && "hidden: true",
    ttl.trim() && `expireAfterSeconds: ${Number(ttl)}`, partial.trim() && `partialFilterExpression: ${partial.trim()}`].filter(Boolean);
  const text = `createIndex({ ${picked.map((k) => `${JSON.stringify(k.f.trim())}: ${/^-?1$/.test(k.t) ? k.t : JSON.stringify(k.t)}`).join(", ")} }${opts.length ? `, { ${opts.join(", ")} }` : ""})`;
  const bad = !picked.length || (ttl.trim() !== "" && !(Number(ttl) >= 0));
  const setKey = (i: number, p: Partial<{ f: string; t: string }>) => setKeys(keys.map((k, j) => (j === i ? { ...k, ...p } : k)));
  const save = async () => {
    if (bad) return;
    setBusy(true); setErr(undefined);
    try { await onCreate(text); } catch (e) { setErr(errMsg(e)); } finally { setBusy(false); }
  };
  return (
    <Dialog wide plain title="Create index" sub="On the collection's fields — a.b for a nested one." onClose={onClose} onSubmit={() => void save()}
      foot={<>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn primary" disabled={busy || bad}>{busy ? "Creating…" : "Create index"}</button>
      </>}>
      <datalist id="mg-ix-fields">{fields.map((f) => <option key={f} value={f} />)}</datalist>
      <div className="mg-ix-keys">
        {keys.map((k, i) => (
          <div key={i} className="bq-row">
            <input className="input mono" list="mg-ix-fields" placeholder="Field" autoFocus={i === 0} value={k.f} onChange={(e) => setKey(i, { f: e.target.value })} />
            <Select value={k.t} onChange={(v) => setKey(i, { t: v })} options={IX_TYPES.map(([v, l]) => ({ value: v, label: l }))} />
            <button type="button" className="btn ghost sm icon" title="Remove the field" disabled={keys.length === 1} onClick={() => setKeys(keys.filter((_, j) => j !== i))}><Icon name="x" size={12} /></button>
          </div>
        ))}
        <button type="button" className="btn ghost sm" onClick={() => setKeys([...keys, { f: "", t: "1" }])}><Icon name="plus" size={12} />Add field</button>
      </div>
      <div className="mg-opts">
        <span>Name</span><input className="input mono" placeholder="From the fields" value={name} onChange={(e) => setName(e.target.value)} />
        <span>Options</span>
        <div className="bq-row">
          <label className="mg-check" title="No two documents with the same values"><input type="checkbox" checked={unique} onChange={() => setUnique(!unique)} />Unique</label>
          <label className="mg-check" title="Only documents that have the fields"><input type="checkbox" checked={sparse} onChange={() => setSparse(!sparse)} />Sparse</label>
          <label className="mg-check" title="Built, but the query planner doesn't use it (MongoDB 4.4+)"><input type="checkbox" checked={hidden} onChange={() => setHidden(!hidden)} />Hidden</label>
        </div>
        <span title="On a date field: documents are deleted this long after it">TTL (seconds)</span><input className="input mono" inputMode="numeric" placeholder="None" value={ttl} onChange={(e) => setTtl(e.target.value)} />
        <span title="Only documents matching this filter are indexed">Partial filter</span><input className="input mono" placeholder='e.g. { status: "active" }' value={partial} spellCheck={false} onChange={(e) => setPartial(e.target.value)} />
      </div>
      <pre className="dbx-ddl">{picked.length ? `${coll}.${text}` : "Pick a field first."}</pre>
      <ErrLine err={err} />
    </Dialog>
  );
}

// ---------------------------------------------------------------- a diagram

type XY = { x: number; y: number };
/** A box resized by its corner. */
type Dim = { w: number; h?: number };
/** A box as laid out: its border, header height, height, columns' scroll and each column row's middle (from the box's top). */
type Meas = { top: number; head: number; h: number; scroll: number; rows: Record<string, number> };
const BOX_W = 230, HEAD_H = 28, ROW_H = 19, MAX_COLS = 24, GAP_X = 90, GAP_Y = 36, PAD = 24, MAX_TABLES = 200;
const boxH = (t: DBTableInfo) => HEAD_H + 6 + (Math.min(t.columns.length, MAX_COLS) + (t.columns.length > MAX_COLS ? 1 : 0)) * ROW_H;

/** Places the tables: the referenced ones on the left, the ones pointing at them to their right; tables without links in a grid after them. */
function diagramLayout(list: DBTableInfo[]): Record<string, XY> {
  const byName = new Map(list.map((t) => [t.name, t]));
  const parents = new Map(list.map((t) => [t.name, [...new Set(t.foreignKeys.map((f) => f.refTable).filter((p) => p !== t.name && byName.has(p)))]]));
  const linked = new Set<string>();
  for (const [k, ps] of parents) if (ps.length) { linked.add(k); ps.forEach((p) => linked.add(p)); }
  // A table's column: the longest chain of references from it (a cycle stops where it closes).
  const rank = new Map<string, number>();
  const rankOf = (k: string, seen = new Set<string>()): number => {
    const known = rank.get(k);
    if (known !== undefined) return known;
    if (seen.has(k)) return 0;
    seen.add(k);
    const r = Math.max(-1, ...parents.get(k)!.map((p) => rankOf(p, seen))) + 1;
    seen.delete(k);
    rank.set(k, r);
    return r;
  };
  const cols: string[][] = [];
  for (const k of [...linked].sort((a, b) => a.localeCompare(b))) (cols[rankOf(k)] ??= []).push(k);
  const pos: Record<string, XY> = {};
  cols.forEach((col, r) => {
    // Level with the tables they point at, so the links cross less.
    const at = (k: string) => { const ys = parents.get(k)!.map((p) => pos[p]?.y).filter((y): y is number => y !== undefined); return ys.length ? ys.reduce((a, b) => a + b, 0) / ys.length : 0; };
    if (r) col.sort((a, b) => at(a) - at(b));
    let y = PAD;
    for (const k of col) { pos[k] = { x: PAD + r * (BOX_W + GAP_X), y }; y += boxH(byName.get(k)!) + GAP_Y; }
  });
  const rest = list.filter((t) => !linked.has(t.name));
  const x0 = PAD + cols.length * (BOX_W + GAP_X);
  const per = Math.max(1, Math.ceil(Math.sqrt(rest.length * 1.6)));
  let y = PAD;
  for (let i = 0; i < rest.length; i += per) {
    const row = rest.slice(i, i + per);
    row.forEach((t, j) => { pos[t.name] = { x: x0 + j * (BOX_W + GAP_X / 2), y }; });
    y += Math.max(...row.map(boxH)) + GAP_Y;
  }
  return pos;
}

/** Where a column's row is, vertically (the header for a column not shown). */
function rowY(t: DBTableInfo, p: XY, col?: string) {
  const i = col ? t.columns.findIndex((c) => c.name === col) : -1;
  return i < 0 || i >= MAX_COLS ? p.y + HEAD_H / 2 : p.y + HEAD_H + 3 + i * ROW_H + ROW_H / 2;
}

/** A link from the referencing box (a) to the referenced one (b): side to side when there is room between them; when one stands above
 *  the other (their columns overlap), out of both right sides along a rounded elbow, so it never cuts through a box. */
function linkPath(a: XY & { w: number }, ay: number, b: XY & { w: number }, by: number): string {
  const GAP = 24;
  if (b.x >= a.x + a.w + GAP || b.x + b.w + GAP <= a.x) {
    const right = b.x > a.x;
    const x1 = right ? a.x + a.w : a.x, x2 = right ? b.x : b.x + b.w;
    const d = Math.max(GAP, Math.abs(x2 - x1) / 2) * (right ? 1 : -1);
    return `M${x1},${ay} C${x1 + d},${ay} ${x2 - d},${by} ${x2},${by}`;
  }
  const x1 = a.x + a.w, x2 = b.x + b.w, out = Math.max(x1, x2) + GAP, dy = by - ay;
  if (Math.abs(dy) < 16) return `M${x1},${ay} C${out + 20},${ay - 24} ${out + 20},${by + 24} ${x2},${by}`; // (nearly) the same row: a small loop
  const r = 8, s = Math.sign(dy);
  return `M${x1},${ay} H${out - r} Q${out},${ay} ${out},${ay + s * r} V${by - s * r} Q${out},${by} ${out - r},${by} H${x2}`;
}

/** The diagram as a standalone SVG, in the colors of the current theme. */
function diagramSvg(list: DBTableInfo[], pos: Record<string, XY>, links: { d: string; guess?: boolean }[], size: { w: number; h: number }, dims: Record<string, Dim> = {}): string {
  const probe = document.createElement("div");
  document.body.appendChild(probe);
  const color = (v: string, f: string) => { probe.style.color = `var(${v}, ${f})`; return getComputedStyle(probe).color || f; };
  const bg = color("--bg-main", "#ffffff"), panel = color("--bg-panel", "#f6f6f7"), head = color("--brand-softer", "#eef0ff"), line = color("--border", "#dddddd");
  const fg = color("--fg", "#111111"), fg2 = color("--fg-2", "#444444"), fg3 = color("--fg-3", "#888888"), warn = color("--warn", "#c27c00"), brand = color("--brand", "#5b6cff");
  const font = getComputedStyle(probe).getPropertyValue("--font-mono").trim() || "monospace";
  probe.remove();
  const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  const cut = (s: string, n: number) => (s.length > n ? s.slice(0, Math.max(1, n - 1)) + "…" : s);
  const o = [
    `<svg xmlns="http://www.w3.org/2000/svg" width="${size.w}" height="${size.h}" viewBox="0 0 ${size.w} ${size.h}" font-family="${esc(font)}" font-size="12">`,
    `<defs><marker id="a" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0,0 L10,5 L0,10 z" fill="${fg3}"/></marker></defs>`,
    `<rect width="100%" height="100%" fill="${bg}"/>`,
  ];
  for (const l of links) o.push(`<path d="${l.d}" fill="none" stroke="${fg3}" stroke-width="1.4"${l.guess ? ` stroke-dasharray="5 4"` : ""} marker-end="url(#a)"/>`);
  for (const t of list) {
    const p = pos[t.name];
    if (!p) continue;
    const W = dims[t.name]?.w ?? BOX_W, h = dims[t.name]?.h ?? boxH(t), fk = new Set(t.foreignKeys.flatMap((f) => f.columns));
    // The rows the box's height holds (a resized box shows more or fewer); the rest as "+ n more".
    const fit = Math.max(1, Math.floor((h - HEAD_H - 6) / ROW_H)), many = t.columns.length > fit, n = many ? fit - 1 : t.columns.length;
    o.push(`<g transform="translate(${p.x},${p.y})">`,
      `<rect width="${W}" height="${h}" rx="6" fill="${panel}"/>`,
      `<path d="M0,${HEAD_H} V6 A6,6 0 0 1 6,0 H${W - 6} A6,6 0 0 1 ${W},6 V${HEAD_H} Z" fill="${t.kind === "view" ? panel : head}"/>`,
      `<line x1="0" y1="${HEAD_H}" x2="${W}" y2="${HEAD_H}" stroke="${line}"/>`,
      `<rect x="0.5" y="0.5" width="${W - 1}" height="${h - 1}" rx="6" fill="none" stroke="${line}"/>`,
      `<text x="10" y="${HEAD_H / 2 + 4}" font-weight="700" fill="${fg}">${esc(cut(t.name, Math.floor((W - 20) / 7.6)))}</text>`);
    t.columns.slice(0, n).forEach((c, i) => {
      const y = HEAD_H + 3 + i * ROW_H + ROW_H / 2 + 4, type = cut(c.type, 14);
      const room = Math.floor((W - 22 - 16 - type.length * 6.4) / 7.2);
      if (c.key || fk.has(c.name)) o.push(`<text x="5" y="${y - 1}" font-size="8" font-weight="700" fill="${c.key ? warn : brand}">${c.key ? "PK" : "FK"}</text>`);
      o.push(`<text x="22" y="${y}" fill="${c.key ? fg : fg2}"${c.key ? ' font-weight="600"' : ""}>${esc(cut(c.name, room))}</text>`,
        `<text x="${W - 8}" y="${y}" text-anchor="end" font-size="10.5" fill="${fg3}">${esc(type)}</text>`);
    });
    if (many) o.push(`<text x="22" y="${HEAD_H + 3 + n * ROW_H + ROW_H / 2 + 4}" font-style="italic" fill="${fg3}">+ ${t.columns.length - n} more columns</text>`);
    o.push("</g>");
  }
  o.push("</svg>");
  return o.join("\n");
}

/** A schema's tables as boxes, their foreign keys as links; boxes move by their header. */
function DiagramPage({ tab }: { tab: DBTab }) {
  const st = useConnected(tab.conn);
  const conn = useVault((v) => v.list.find((e) => e.id === tab.conn));
  const dbs = useDB((d) => d.dbs[tab.conn]);
  const open = st?.status === "open";
  const database = dbs ? tab.database ?? defaultDatabase(dbs, open ? st.info.database : undefined) : "";
  const tree = useDB((d) => d.trees[treeKey(tab.conn, database)]);
  const [list, setList] = useState<DBTableInfo[]>();
  const [done, setDone] = useState(0);
  const [loading, setLoading] = useState(0); // tables being read
  const [err, setErr] = useState<string>();
  const [pos, setPos] = useState<Record<string, XY>>({});
  const [zoom, setZoom] = useState(1);
  const [hi, setHi] = useState<string>(); // the box under the pointer: its links stand out
  const [dims, setDims] = useState<Record<string, Dim>>({}); // boxes resized by their corner
  const [meas, setMeas] = useState<Record<string, Meas>>({}); // where each box's rows really are
  const [tick, setTick] = useState(0); // a box's columns scrolled: measure again
  const inner = useRef<HTMLDivElement>(null);
  const [ver, setVer] = useState(0);
  const wrap = useRef<HTMLDivElement>(null);
  const drag = useRef<{ k: string; x: number; y: number; ox: number; oy: number } | undefined>(undefined);
  const cache = useRef(new Map<string, DBTableInfo>()); // tables read, by name: picking more doesn't read them again
  const objs = tree?.find((s) => s.name === tab.schema)?.objects;
  const names = useMemo(() => (objs ?? []).map((o) => o.name), [objs]);
  /** The tables picked; undefined: all of them (the first MAX_TABLES of a big schema). */
  const picked = useMemo(() => (tab.tables ? tab.tables.filter((n) => names.includes(n)) : names.length > MAX_TABLES ? names.slice(0, MAX_TABLES) : undefined), [tab.tables, names]);
  const want = useMemo(() => (picked ?? names).slice(0, MAX_TABLES), [picked, names]);
  const linkAt = `${tab.conn}/${database}/${tab.schema}`;
  const accepted = useDB((d) => d.links[linkAt]);
  const guesses = useMemo(() => guessLinks(list ?? []), [list]);
  useEffect(() => { if (open && dbs && database && !tree) void useDB.getState().loadTree(tab.conn, database); }, [open, dbs, database, tree, tab.conn]);
  useEffect(() => {
    if (!open || !objs) return;
    let live = true, next = 0;
    const todo = want.filter((n) => !cache.current.has(n));
    setErr(undefined); setDone(0); setLoading(todo.length);
    const worker = async () => {
      while (live && next < todo.length) {
        const n = todo[next++];
        try { cache.current.set(n, await api.dbTable(tab.conn, database, tab.schema!, n)); } catch { /* a table it can't read is left out */ }
        if (live) setDone((d) => d + 1);
      }
    };
    void Promise.all(Array.from({ length: 4 }, worker)).then(() => {
      if (!live) return;
      const out = want.map((n) => cache.current.get(n)).filter((t): t is DBTableInfo => !!t).sort((a, b) => a.name.localeCompare(b.name));
      setLoading(0); setList(out); setPos(diagramLayout(out));
      setErr(want.length && !out.length ? "None of the tables could be read." : undefined);
    });
    return () => { live = false; };
  }, [open, objs, want, database, tab.conn, tab.schema, ver]);
  const size = useMemo(() => {
    let w = 0, h = 0;
    for (const t of list ?? []) { const p = pos[t.name]; if (p) { w = Math.max(w, p.x + (dims[t.name]?.w ?? BOX_W)); h = Math.max(h, p.y + (dims[t.name]?.h ?? boxH(t))); } }
    return { w: w + PAD + 60, h: h + PAD * 2 };
  }, [list, pos, dims]);
  // Where each column's row really is (boxes resize and scroll): the links start and end there, not at a computed guess.
  useLayoutEffect(() => {
    const root = inner.current;
    if (!root) return;
    const out: Record<string, Meas> = {};
    root.querySelectorAll<HTMLElement>(".dbx-box[data-t]").forEach((b) => {
      const cols = b.querySelector<HTMLElement>(".dbx-box-cols");
      const rows: Record<string, number> = {};
      b.querySelectorAll<HTMLElement>(".dbx-box-c[data-c]").forEach((r) => { rows[r.dataset.c!] = r.offsetTop + r.offsetHeight / 2; });
      out[b.dataset.t!] = { top: b.clientTop, head: cols?.offsetTop ?? HEAD_H, h: b.offsetHeight, scroll: cols?.scrollTop ?? 0, rows };
    });
    setMeas(out);
  }, [list, dims, tick]);
  if (!conn) return <Gone />;
  if (!open) return <Waiting st={st} conn={conn} />;
  const D = useDB.getState();
  const byName = new Map((list ?? []).map((t) => [t.name, t]));
  const rect = (n: string, at: XY) => ({ ...at, w: dims[n]?.w ?? BOX_W });
  /** Where a link meets a column's row: measured; a row scrolled out of sight: the box's edge; no row (or not measured yet): the header. */
  const anchorY = (t: DBTableInfo, at: XY, col?: string) => {
    const m = meas[t.name];
    if (!m) return rowY(t, at, col);
    const off = col !== undefined ? m.rows[col] : undefined;
    if (off === undefined) return at.y + m.top + m.head / 2;
    return Math.min(at.y + m.h - 4, Math.max(at.y + m.top + m.head + 2, at.y + m.top + off - m.scroll));
  };
  const took = new Set(accepted ?? []);
  const guessed = guesses.filter((g) => took.has(g.key));
  const links: { key: string; from: string; to: string; title: string; d: string; guess?: boolean }[] = [
    ...(list ?? []).flatMap((t) => t.foreignKeys.flatMap((f, i) => {
      const p = byName.get(f.refTable), a = pos[t.name], b = p && pos[p.name];
      if (!p || !a || !b) return [];
      return [{ key: `${t.name}/${f.name || i}`, from: t.name, to: p.name, title: `${t.name} (${f.columns.join(", ")}) → ${p.name} (${f.refColumns.join(", ")})`, d: linkPath(rect(t.name, a), anchorY(t, a, f.columns[0]), rect(p.name, b), anchorY(p, b, f.refColumns[0])) }];
    })),
    // Foreign keys guessed from the names and accepted: dashed — they aren't in the database.
    ...guessed.flatMap((g) => {
      const t = byName.get(g.from), p = byName.get(g.to), a = pos[g.from], b = pos[g.to];
      if (!t || !p || !a || !b) return [];
      return [{ key: "g:" + g.key, from: g.from, to: g.to, title: `${g.from} (${g.col}) → ${g.to} (${g.refCol}) — guessed from the names, not in the database`,
        d: linkPath(rect(g.from, a), anchorY(t, a, g.col), rect(g.to, b), anchorY(p, b, g.refCol)), guess: true }];
    }),
  ];
  const zoomBy = (d: number) => setZoom((z) => Math.min(2, Math.max(0.2, Math.round((z + d) * 10) / 10)));
  const fit = () => { const el = wrap.current; if (el) setZoom(Math.max(0.2, Math.min(1, el.clientWidth / size.w, el.clientHeight / size.h))); };
  const down = (k: string) => (e: React.PointerEvent) => {
    if (e.button !== 0 || !pos[k]) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    drag.current = { k, x: e.clientX, y: e.clientY, ox: pos[k].x, oy: pos[k].y };
  };
  const move = (e: React.PointerEvent) => {
    const d = drag.current;
    if (d) setPos((p) => ({ ...p, [d.k]: { x: Math.max(0, d.ox + (e.clientX - d.x) / zoom), y: Math.max(0, d.oy + (e.clientY - d.y) / zoom) } }));
  };
  const up = () => { drag.current = undefined; };
  /** Resizes a box by its corner. */
  const resize = (k: string) => (e: React.PointerEvent<HTMLElement>) => {
    if (e.button !== 0) return;
    e.preventDefault(); e.stopPropagation();
    const el = e.currentTarget, box = el.parentElement!;
    const w0 = box.offsetWidth, h0 = box.offsetHeight, x0 = e.clientX, y0 = e.clientY;
    el.setPointerCapture(e.pointerId);
    const mv = (m: PointerEvent) => setDims((d) => ({ ...d, [k]: { w: Math.max(150, Math.round(w0 + (m.clientX - x0) / zoom)), h: Math.max(HEAD_H + ROW_H + 8, Math.round(h0 + (m.clientY - y0) / zoom)) } }));
    const done = () => { el.removeEventListener("pointermove", mv); el.removeEventListener("pointerup", done); el.removeEventListener("pointercancel", done); };
    el.addEventListener("pointermove", mv); el.addEventListener("pointerup", done); el.addEventListener("pointercancel", done);
  };
  const over = (tab.tables ? picked?.length ?? 0 : names.length) > MAX_TABLES;
  /** Adds the tables the ones shown point at. */
  const addReferenced = () => {
    const refs = (list ?? []).flatMap((t) => t.foreignKeys.map((f) => f.refTable)).filter((n) => names.includes(n));
    D.patchTab(tab.id, { tables: [...new Set([...want, ...refs])] });
  };
  const exportAs = async (fmt: "png" | "svg") => {
    if (!list?.length) return;
    try {
      const svg = diagramSvg(list, pos, links, size, dims);
      const name = `${tab.schema}-diagram.${fmt}`;
      if (fmt === "svg") await saveExport(name, svg);
      else await saveExport(name, await svgToPng(svg, size.w, size.h), "latin-1");
    } catch (e) { useApp.getState().fail(e); }
  };
  const exportMenu = (e: React.MouseEvent<HTMLButtonElement>) => {
    const b = e.currentTarget.getBoundingClientRect();
    openMenu(b.left, b.bottom + 4, [{ label: "As PNG image…", run: () => void exportAs("png") }, { label: "As SVG…", run: () => void exportAs("svg") }]);
  };
  return (
    <div className="dbx-page">
      <div className="dbx-bar">
        <Icon name="route" size={13} />
        <span className="dbx-name mono ellipsis">{tab.database ? tab.database + " · " : ""}{tab.schema}</span>
        {list && <span className="faint">{list.length} table{list.length === 1 ? "" : "s"} · {links.length} link{links.length === 1 ? "" : "s"}</span>}
        <PopButton icon="rows" label={picked ? `Tables ${picked.length}/${names.length}` : `Tables ${names.length}`} on={!!tab.tables} disabled={!objs} title="Pick the tables the diagram shows">
          {() => <Checklist names={names} picked={picked} onChange={(next) => D.patchTab(tab.id, { tables: next })}
            extra={<button className="btn ghost xs" disabled={!list?.length} title="Add the tables the ones shown point at" onClick={addReferenced}>+ Referenced</button>} />}
        </PopButton>
        {guesses.length > 0 && <PopButton icon="route" label={`Guessed links ${guessed.length}/${guesses.length}`} on={guessed.length > 0}
          title="Foreign keys the database doesn't declare, guessed from column names (x_id → xs.id) — the ones ticked are drawn dashed; nothing changes in the database">
          {() => <div className="dbx-guess">
            {guesses.map((g) => (
              <label key={g.key} className="dbx-check"><input type="checkbox" checked={took.has(g.key)} onChange={(e) => D.setLinks(linkAt, e.target.checked ? [...took, g.key] : [...took].filter((k) => k !== g.key))} />
                <span className="mono">{g.from}.{g.col} → {g.to}.{g.refCol}</span></label>
            ))}
            <div className="bq-row"><button className="btn ghost xs" onClick={() => D.setLinks(linkAt, guesses.map((g) => g.key))}>All</button><button className="btn ghost xs" onClick={() => D.setLinks(linkAt, [])}>None</button></div>
          </div>}
        </PopButton>}
        {loading > 0 && list && <span className="faint"><span className="spinner" /> {done}/{loading}</span>}
        <span className="spacer" />
        {/* As dbx has it: the zoom as one group, then Fit and Arrange, then Export. */}
        <span className="dbx-zoomgrp" role="group" aria-label="Zoom">
          <button className="btn ghost sm icon" title="Zoom out" disabled={!list} onClick={() => zoomBy(-0.1)}>−</button>
          <button className="btn ghost sm dbx-zoom" title="Actual size" disabled={!list} onClick={() => setZoom(1)}>{Math.round(zoom * 100)}%</button>
          <button className="btn ghost sm icon" title="Zoom in" disabled={!list} onClick={() => zoomBy(0.1)}><Icon name="plus" size={12} /></button>
        </span>
        <button className="btn ghost sm" title="Zoom to show every table" disabled={!list} onClick={fit}><Icon name="maximize" size={12} />Fit</button>
        <button className="btn ghost sm" title="Put the tables back in place" disabled={!list} onClick={() => { if (list) { setPos(diagramLayout(list)); setDims({}); } }}><Icon name="layout" size={12} />Arrange</button>
        <span className="dbx-tool-sep" />
        <button className="btn ghost sm" title="Export as PNG or SVG" disabled={!list?.length} onClick={exportMenu}><Icon name="download" size={12} />Export</button>
        <button className="btn ghost sm icon" title="Read the tables again" onClick={() => { cache.current.clear(); setVer((v) => v + 1); }}><Icon name="refresh" size={12} /></button>
      </div>
      {over && <div className="dbx-hint">The diagram shows {MAX_TABLES} tables at most — pick the ones you want in Tables.</div>}
      {err ? <div className="dbx-pad"><ErrLine err={err} /></div>
        : !list ? <Loading text={`Reading the tables of ${tab.schema}…`} sub={loading ? `${done} of ${loading} — columns and foreign keys` : undefined} pct={loading ? done / loading : undefined} />
        : !list.length ? <div className="dbx-empty">{names.length ? "No table picked — choose some in Tables." : `No tables in ${tab.schema}.`}</div> : (
          <div className="dbx-dia" ref={wrap}>
            <div style={{ position: "relative", width: size.w * zoom, height: size.h * zoom }}>
              <div className="dbx-dia-in" ref={inner} style={{ width: size.w, height: size.h, transform: `scale(${zoom})` }}>
                <svg className="dbx-dia-links" width={size.w} height={size.h}>
                  <defs><marker id="dbx-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0,0 L10,5 L0,10 z" /></marker></defs>
                  {links.map((l) => <path key={l.key} d={l.d} className={(l.guess ? "guess " : "") + (hi ? (l.from === hi || l.to === hi ? "on" : "dim") : "")} markerEnd="url(#dbx-arrow)"><title>{l.title}</title></path>)}
                </svg>
                {list.map((t) => {
                  const p = pos[t.name];
                  if (!p) return null;
                  const fk = new Set([...t.foreignKeys.flatMap((f) => f.columns), ...guessed.filter((g) => g.from === t.name).map((g) => g.col)]);
                  return (
                    <div key={t.name} data-t={t.name} className={"dbx-box" + (t.kind === "view" ? " view" : "") + (hi === t.name ? " hi" : "")} style={{ left: p.x, top: p.y, width: dims[t.name]?.w ?? BOX_W, height: dims[t.name]?.h ?? boxH(t) }}
                      onMouseEnter={() => setHi(t.name)} onMouseLeave={() => setHi(undefined)}>
                      <div className="dbx-box-h" title={`${t.name} — drag to move, double-click to open`} onPointerDown={down(t.name)} onPointerMove={move} onPointerUp={up} onPointerCancel={up}
                        onDoubleClick={() => D.openTable(tab.conn, tab.schema!, t.name, "data", tab.database)}
                        onContextMenu={(e) => { e.preventDefault(); objMenu(conn, tab.schema!, t.name, t.kind, e.clientX, e.clientY, tab.database, false, t.type); }}>
                        <Icon name={t.kind === "view" ? "eye" : "rows"} size={11} /><span className="ellipsis">{t.name}</span>
                      </div>
                      <div className="dbx-box-cols" onScroll={() => setTick((n) => n + 1)}>
                        {t.columns.map((c) => (
                          <div key={c.name} className="dbx-box-c" data-c={c.name} title={`${c.name} ${c.type}${c.key ? " · primary key" : ""}${fk.has(c.name) ? " · foreign key" : ""}${c.nullable ? "" : " · not null"}`}>
                            <span className="dbx-box-k">{c.key ? <Icon name="key" size={9} /> : fk.has(c.name) ? <Icon name="route" size={9} /> : null}</span>
                            <span className={"ellipsis" + (c.key ? " pk" : "")}>{c.name}</span>
                            <span className="dbx-box-t ellipsis">{c.type}</span>
                          </div>
                        ))}
                      </div>
                      <span className="dbx-box-rs" title="Drag to resize — double-click: back to its size" onPointerDown={resize(t.name)}
                        onDoubleClick={() => setDims((d) => { const n = { ...d }; delete n[t.name]; return n; })} />
                    </div>
                  );
                })}
              </div>
            </div>
          </div>
        )}
    </div>
  );
}

// ---------------------------------------------------------------- a query

/** Query results by tab, for the app session: leaving the Database tool and coming back shows them again (running the SQL again could change data). */
const queryResults = new Map<string, { results?: DBResult[]; pick: number; err?: string; limit: number }>();
/** What the toolbar's Explain puts before a statement, per engine: a plan only — the statement doesn't run (no ANALYZE). */
const EXPLAIN_PREFIX: Partial<Record<DBDriver, string>> = { postgres: "EXPLAIN (FORMAT JSON) ", mysql: "EXPLAIN FORMAT=JSON ", sqlite: "EXPLAIN QUERY PLAN ", clickhouse: "EXPLAIN " };

/** The values last given for a query tab's parameters, for the app session (by tab id). */
const paramVals = new Map<string, Record<string, ParamValue>>();

/** The query's parameters, asked before it runs: numbers, NULL, TRUE / FALSE go in as they are, anything else quoted; SQL ticked: as typed. Values pasted at once (a list, [ … ], { … }, an ORM's log) fill the fields. */
function ParamDialog({ keys, init, driver, onDone }: { keys: string[]; init: Record<string, ParamValue>; driver?: DBDriver; onDone(v?: Record<string, ParamValue>): void }) {
  const [vals, setVals] = useState<Record<string, ParamValue>>(() => Object.fromEntries(keys.map((k) => [k, init[k] ?? { v: "" }])));
  const [paste, setPaste] = useState("");
  const [pasteErr, setPasteErr] = useState<string>();
  const put = (k: string, p: Partial<ParamValue>) => setVals((x) => ({ ...x, [k]: { ...x[k], ...p } }));
  /** Fills the fields from values pasted at once; a field the text doesn't give stays as it is. */
  const fill = (s: string) => {
    setPaste(s);
    if (!s.trim()) { setPasteErr(undefined); return; }
    try {
      const got = pasteParams(s, keys, driver);
      setVals((x) => ({ ...x, ...got }));
      setPasteErr(Object.keys(got).length ? undefined : "No value here matches a parameter.");
    } catch (e) { setPasteErr(errMsg(e)); }
  };
  return (
    <Dialog plain title={`${keys.length} parameter${keys.length === 1 ? "" : "s"}`} sub="Written into the SQL before it runs — numbers, NULL, TRUE and FALSE as they are, anything else quoted; tick SQL to write it in as typed. Paste all values at once to fill the fields."
      onClose={() => onDone()} onSubmit={() => onDone(vals)}
      foot={<><button type="button" className="btn" onClick={() => onDone()}>Cancel</button><button type="submit" className="btn primary">Run</button></>}>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Paste all values</span>
          <input className="input mono" value={paste} spellCheck={false} placeholder={'[2, "juno"]  ·  {id: 2, name: "juno"}  ·  2(Long), juno(String)'} onChange={(e) => fill(e.target.value)} /></label>
      </div>
      {pasteErr && <ErrLine err={pasteErr} />}
      {keys.map((k, i) => (
        <div key={k} className="dbx-row">
          <label className="f grow"><span className="vault-lbl mono">{k.startsWith("?") ? `? number ${k.slice(1)}` : k}</span>
            <input className="input mono" autoFocus={i === 0} value={vals[k].v} spellCheck={false} onChange={(e) => put(k, { v: e.target.value })} /></label>
          <label className="dbx-check" title="Written in as typed — an expression, a list, a column"><input type="checkbox" checked={!!vals[k].raw} onChange={(e) => put(k, { raw: e.target.checked || undefined })} /><span>SQL</span></label>
        </div>
      ))}
    </Dialog>
  );
}

/** Where a failed statement's error is in the editor's text: the spot the engine named (PostgreSQL's position, MySQL's near '…' at line n, SQLite's near "…"), else the whole statement; undefined when the statement isn't in the text as it is. */
function errorSpot(r: DBResult | undefined, doc: string): { from: number; to: number; message: string } | undefined {
  if (!r?.error) return undefined;
  const st = r.statement, msg = r.error, at = doc.indexOf(st);
  if (at < 0 || !st) return undefined;
  const word = (i: number) => ({ from: at + i, to: at + i + (/^[\w$."`]+/.exec(st.slice(i))?.[0].length ?? 1), message: msg });
  if (r.errorPos && r.errorPos <= st.length) return word(r.errorPos - 1);
  const my = /near '([\s\S]*?)' at line (\d+)/.exec(msg);
  if (my) {
    const lines = st.split("\n"), ln = Math.max(0, Math.min(Number(my[2]), lines.length) - 1);
    const base = lines.slice(0, ln).reduce((n, l) => n + l.length + 1, 0);
    const i = my[1] ? st.indexOf(my[1].slice(0, 40), base) : -1;
    return i >= 0 ? word(i) : { from: at + base, to: at + base + lines[ln].length, message: msg };
  }
  const lite = /near "([^"]+)": syntax error/.exec(msg);
  const i = lite ? st.indexOf(lite[1]) : -1;
  if (lite && i >= 0) return { from: at + i, to: at + i + lite[1].length, message: msg };
  return { from: at, to: at + st.length, message: msg };
}

function QueryPage({ tab }: { tab: DBTab }) {
  const st = useConnected(tab.conn);
  const list = useVault((v) => v.list);
  const conns = dbConns(list);
  const conn = list.find((e) => e.id === tab.conn);
  // PostgreSQL: the database on the server the tab runs in (unset: the one the connection is in).
  const dbs = useDB((d) => d.dbs[tab.conn]);
  const database = dbs ? tab.database ?? defaultDatabase(dbs, st?.status === "open" ? st.info.database : undefined) : "";
  const whole = useDB((d) => d.trees[treeKey(tab.conn, database)]);
  const tree = useMemo(() => whole?.filter((s) => !s.system), [whole]); // the editor never suggests or prefetches the server's own schemas (spec P6)
  const history = useDB((d) => d.history);
  const script = useDB((d) => d.scripts.find((s) => s.id === tab.scriptId));
  const D = useDB.getState();
  const saved = queryResults.get(tab.id);
  const [results, setResults] = useState<DBResult[] | undefined>(saved?.results);
  const [pick, setPick] = useState(saved?.pick ?? 0);
  const [err, setErr] = useState<string | undefined>(saved?.err);
  const [running, setRunning] = useState<AbortController>();
  const [problem, setProblem] = useState<{ from: number; to: number; message: string }>(); // the last run's error, marked in the editor
  const [asking, setAsking] = useState<{ keys: string[]; init: Record<string, ParamValue>; done(v?: Record<string, ParamValue>): void }>(); // the parameters' form, open
  const fmt = useRef<() => void>(() => undefined);
  const stmtAt = useRef<() => string>(() => "");
  const [, setRowPick] = useState<number>(); // the row picked in the result on screen (its index in that result)
  const limit = 1000; // rows a statement shows at first; "Load all" fetches the rest of one result
  useEffect(() => { queryResults.set(tab.id, { results, pick, err, limit }); }, [tab.id, results, pick, err, limit]);
  // The tab strip shows a spinner on this tab while it runs.
  useEffect(() => { setTabRunning(tab.id, !!running); }, [tab.id, running]);
  useEffect(() => () => setTabRunning(tab.id, false), [tab.id]);
  const sel = useRef<() => string>(() => "");
  const qbox = useRef<HTMLDivElement>(null);
  const [splitLive, setSplitLive] = useState<number>(); // while the line is dragged
  const split = splitLive ?? tab.split ?? 38; // the editor's share of the height, %
  /** Drags the line between the editor and the results (up: more room for the results); kept per tab. */
  const startSplit = (e: React.PointerEvent<HTMLDivElement>) => {
    const box = qbox.current?.getBoundingClientRect();
    if (!box || e.button !== 0) return;
    e.preventDefault();
    const el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    let pct = split;
    const move = (m: PointerEvent) => { pct = Math.round(Math.min(85, Math.max(8, ((m.clientY - box.top) / box.height) * 100))); setSplitLive(pct); };
    const up = () => {
      el.removeEventListener("pointermove", move); el.removeEventListener("pointerup", up); el.removeEventListener("pointercancel", up);
      setSplitLive(undefined);
      D.patchTab(tab.id, { split: pct });
    };
    el.addEventListener("pointermove", move); el.addEventListener("pointerup", up); el.addEventListener("pointercancel", up);
  };
  /** The schema / database the tab runs in: picked, or where the connection is. */
  const curDb = tab.db ?? tree?.find((s) => s.current)?.name;
  const tables = useMemo(() => {
    const out: Record<string, string[]> = {};
    for (const s of tree ?? []) for (const o of s.objects) { out[`${s.name}.${o.name}`] = []; if (s.name === curDb || tree?.length === 1) out[o.name] = []; }
    return out;
  }, [tree, curDb]);
  useEffect(() => { if (dbs && database && !tree) void useDB.getState().loadTree(tab.conn, database); }, [dbs, database, tree, tab.conn]);
  // TableInfo (columns, foreign keys) for the editor's completions, a table at a time — as the editor asks, or prefetched for the tables
  // the text names once it has stood still (lib/sqltables) — kept until the tree is read again (a DDL ran) or the tab moves.
  const colCache = useRef<TableCache>(new Map());
  useEffect(() => { colCache.current.clear(); }, [tree, tab.conn, database]);
  const readTable = (s: string, n: string) => api.dbTable(tab.conn, database, s, n);
  const { columnsOf, foreignKeysOf } = tableReader(colCache.current, tree, curDb, readTable);
  const joinHints = useDB((s) => s.config.sqlJoin !== false);
  const suggest = useDB((s) => s.config.sqlSuggest);
  const snippets = useDB((s) => s.snippets);
  useEffect(() => {
    if (!tree || conn?.driver === "mongodb") return;
    return tableReader(colCache.current, tree, curDb, readTable).prefetchLater(tab.sql ?? "");
  }, [tab.sql, tree, curDb, tab.conn, database, conn?.driver]);
  const mine = history.filter((h) => h.conn === tab.conn);
  /** Runs one statement (⇧↵, ▶), else the selection, else the whole editor. */
  const run = async (only?: string) => {
    if (running || st?.status !== "open") return;
    const typed = only?.trim() || sel.current().trim() || (tab.sql ?? "").trim();
    if (!typed) return;
    // SQL pasted from an ORM's log (TypeORM's query: … -- PARAMETERS: […], MyBatis' Preparing: / Parameters:): the statement runs, its values fill the form.
    const logged = conn?.driver === "mongodb" ? { sql: typed, values: undefined } : splitLogged(typed);
    // Parameters (:name, ${name}, ?, PostgreSQL's $1): asked for, then written into the SQL.
    const hits = conn?.driver === "mongodb" ? [] : findParams(logged.sql, conn?.driver);
    let text = logged.sql;
    if (hits.length) {
      const keys = [...new Set(hits.map((h) => h.key))];
      let init = paramVals.get(tab.id) ?? {};
      if (logged.values) {
        try { init = { ...init, ...pasteParams(logged.values, keys, conn?.driver) }; } catch { /* values it can't read: the form asks for them */ }
      }
      const vals = await new Promise<Record<string, ParamValue> | undefined>((done) => setAsking({ keys, init, done }));
      setAsking(undefined);
      if (!vals) return;
      paramVals.set(tab.id, { ...paramVals.get(tab.id), ...vals });
      text = fillParams(logged.sql, hits, vals, conn?.driver);
    }
    if (!(await okToRun(conn, await api.dbClassify(conn?.driver ?? "postgres", text).catch((): DBStmt[] => [])))) return;
    const ac = new AbortController();
    setRunning(ac); setErr(undefined); setProblem(undefined);
    const at = Date.now();
    try {
      const rs = await api.dbExec(tab.conn, tab.id, database, text, limit, ac.signal);
      setResults(rs);
      setProblem(errorSpot(rs.find((r) => r.error), useDB.getState().tabs.find((x) => x.id === tab.id)?.sql ?? ""));
      // MongoDB: a `use <db>` that ran moves the tab there, so the picker and later runs (⇧↵ too) follow it.
      const used = conn?.driver === "mongodb" ? rs.filter((r) => !r.error).map((r) => /^use\s+["']?([^\s;"']+)/.exec(r.statement)?.[1]).filter(Boolean).pop() : undefined;
      if (used && used !== tab.database) D.patchTab(tab.id, { database: used });
      const bad = rs.findIndex((r) => r.error), first = rs.findIndex((r) => r.query && !r.error);
      setPick(bad < 0 && first >= 0 ? first : rs.length);
      const changed = rs.reduce((n, r) => n + (!r.query && r.affected > 0 ? r.affected : 0), 0);
      D.addHistory({ conn: tab.conn, database: database || undefined, sql: text, at, ms: rs.reduce((n, r) => n + r.ms, 0), error: rs.find((r) => r.error)?.error, affected: changed || undefined, source: "editor" });
      if (rs.some((r) => !r.query && !r.error)) void (dbs ? D.loadTree(tab.conn, database) : D.refresh(tab.conn)); // a CREATE or DROP changes the tree
    } catch (e) { setErr(isCancelled(e) ? "Stopped." : errMsg(e)); } finally { setRunning(undefined); }
  };
  /** The rows the UPDATE or DELETE selected (or at the caret) would touch, with the new values beside them — nothing changes. */
  const preview = async () => {
    if (running || st?.status !== "open") return;
    const text = sel.current().trim() || stmtAt.current().trim();
    if (!text) return;
    const ac = new AbortController();
    setRunning(ac); setErr(undefined); setProblem(undefined);
    try {
      const r = await api.dbPreviewDML(tab.conn, tab.id, database, text, ac.signal);
      setResults([r]); setPick(0);
      useApp.getState().notify(`Preview — the statement would touch ${r.rows.length.toLocaleString()}${r.more ? "+" : ""} row${r.rows.length === 1 ? "" : "s"}; nothing changed`);
    } catch (e) { setErr(isCancelled(e) ? "Stopped." : errMsg(e)); } finally { setRunning(undefined); }
  };
  /** The plan of the statement at the caret (or selected), as a result — the statement itself doesn't run. */
  const explain = () => {
    const text = sel.current().trim() || stmtAt.current().trim();
    const pre = conn ? EXPLAIN_PREFIX[conn.driver as DBDriver] : undefined;
    if (!text || !pre) return;
    void run(/^\s*explain\b/i.test(text) ? text : pre + text.replace(/;\s*$/, ""));
  };
  const shown = results && pick < results.length ? results[pick] : undefined;
  // Another result on screen: its rows are other rows, so nothing is picked there.
  useEffect(() => { setRowPick(undefined); }, [shown]);
  const queryN = (i: number) => (results ?? []).slice(0, i + 1).filter((r) => r.query).length;
  /** The result on screen in full (up to 100,000 rows): its statement runs again on the tab's session; the other results stay. */
  const loadAll = async () => {
    if (!shown || running || st?.status !== "open") return;
    const at = pick, ac = new AbortController();
    setRunning(ac);
    try {
      const [r] = await api.dbExec(tab.conn, tab.id, database, shown.statement, 100_000, ac.signal);
      if (r) setResults((rs) => rs?.map((x, i) => (i === at ? r : x)));
    } catch (e) { if (!isCancelled(e)) useApp.getState().fail(e); } finally { setRunning(undefined); }
  };
  /** Every row of the result on screen into a file: its statement runs again on the tab's session, streamed by the backend (Stop stops it). */
  const exportAll = (e: React.MouseEvent<HTMLButtonElement>) => {
    if (!shown || running || st?.status !== "open") return;
    const b = e.currentTarget.getBoundingClientRect(), sql = shown.statement;
    openMenu(b.left, b.top - EXPORTS.length * 36, exportItems((f) => `As ${f}…`, (fmt) => {
      const ac = new AbortController();
      setRunning(ac);
      void exportRows(tab.conn, "result", fmt, { database, query: sql, session: tab.id }, ac).finally(() => setRunning(undefined));
    }));
  };
  /** ⌘S: the query into My scripts — its own script, or under a name asked for (⇧⌘S: always a new one). */
  const saveScript = async (asNew = false) => {
    const S = useDB.getState();
    const cur = S.tabs.find((x) => x.id === tab.id);
    if (!cur || !(cur.sql ?? "").trim()) return;
    const sc = cur.scriptId ? S.scripts.find((s) => s.id === cur.scriptId) : undefined;
    if (sc && !asNew) { if (await S.saveScript(tab.id)) useApp.getState().notify(`Saved ${sc.name}`); return; }
    const b = qbox.current?.getBoundingClientRect();
    const name = (await askText((b?.left ?? 200) + 24, (b?.top ?? 120) + 24, asNew ? "Save as a new script" : "Save the script as", "Monthly revenue", sc?.name ?? (/^Query \d+$/.test(cur.title) ? "" : cur.title)))?.trim();
    if (!name) return;
    if (await S.saveScript(tab.id, name)) useApp.getState().notify(`Saved ${name} in My scripts`);
  };
  if (!conn) return <Gone />;
  const empty = !(tab.sql ?? "").trim();
  const dml = conn.driver !== "mongodb" && conn.driver !== "clickhouse" && /\b(update|delete)\b/i.test(tab.sql ?? ""); // Preview shows only then, as in dbx
  return (
    <div className="dbx-page" onKeyDownCapture={(e) => { if (e.key.toLowerCase() === "s" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); e.stopPropagation(); void saveScript(e.shiftKey); } }}>
      <div className={"dbx-bar dbx-qbar" + (conn.prod ? " prod" : "")}>
        {/* As dbx has it: the tools as icons on the left, where the query runs on the right. */}
        <div className="dbx-tools" role="toolbar" aria-label="Query">
          {running
            ? <button className="btn xs icon danger" title="Stop the query" onClick={() => running.abort()}><Icon name="stop" size={13} /></button>
            : <button className={"btn ghost xs icon dbx-run" + (conn.prod ? " prod" : "")} disabled={st?.status !== "open" || empty} onClick={() => void run()}
              title={`Run all — or the selection (⌘↵) · ⇧↵ or ▶ runs one statement${conn.prod ? "\nA production database: every change asks first" : ""}`}><Icon name="play" size={13} /></button>}
          {EXPLAIN_PREFIX[conn.driver as DBDriver] && <button className="btn ghost xs icon" disabled={st?.status !== "open" || !!running || empty} title="Explain plan — of the statement at the caret (or selected); the statement itself doesn't run" onClick={explain}><Icon name="chart" size={13} /></button>}
          {dml && <button className="btn ghost xs icon dbx-preview" disabled={st?.status !== "open" || !!running} title="Preview changes — the rows the UPDATE or DELETE at the caret (or selected) would touch, with the new values beside them; nothing changes" onClick={() => void preview()}><Icon name="eye" size={13} /></button>}
          <span className="dbx-tool-sep" />
          {conn.driver !== "mongodb" && <button className="btn ghost xs icon" disabled={empty} title="Format the SQL — the selection, or all of it (⇧⌥F)" onClick={() => fmt.current()}><Icon name="code" size={13} /></button>}
          <button className="btn ghost xs icon" disabled={empty} title={script ? `Save ${script.name} (⌘S) — ⇧⌘S saves a copy` : "Save in My scripts — kept on the server (⌘S)"} onClick={() => void saveScript()}>
            <Icon name="file" size={13} />{script && script.sql !== tab.sql && <span className="dbx-tool-dot" />}
          </button>
          <button className="btn ghost xs icon" title="AI: available in the Melaio desktop app" onClick={() => useApp.getState().notify("AI is available in the Melaio desktop app.")}><Icon name="sparkle" size={13} /></button>
        </div>
        {running && <Elapsed />}
        <span className="spacer" />
        <PopButton icon="history" label="History" disabled={!mine.length} right pop="dbx-hist-pop" title="Queries run on this connection">
          {(close) => <HistoryList items={mine} onPick={(sql) => { D.patchTab(tab.id, { sql }); close(); }} onOpen={(sql) => { D.openQuery(tab.conn, sql, undefined, tab.database); close(); }} />}
        </PopButton>
        <span className="dbx-tool-sep" />
        {conn.prod && <span className="chip sm danger" title="Production: every change asks first">PROD</span>}
        {conn.readOnly && <span className="chip sm" title="Read only: only what reads runs">RO</span>}
        <Select value={tab.conn} title="The connection this query runs on" options={conns.map((c) => ({ value: c.id, label: c.name }))}
          onChange={(v) => { void api.dbEndSession(tab.conn, tab.id).catch(() => undefined); D.patchTab(tab.id, { conn: v, database: undefined }); setResults(undefined); }} />
        {dbs && (
          <Select value={database} title="The database on the server this query runs in" options={dbs.map((n) => ({ value: n, label: n }))}
            onChange={(v) => { void api.dbEndSession(tab.conn, tab.id).catch(() => undefined); D.patchTab(tab.id, { database: v }); setResults(undefined); }} />
        )}
      </div>
      {st?.status !== "open" && <Waiting st={st} conn={conn} />}
      <div className="dbx-q" ref={qbox} style={{ gridTemplateRows: `minmax(60px, ${split}%) 6px minmax(0, 1fr)` }}>
        <div className="dbx-qtop">
          <SqlEditor value={tab.sql ?? ""} onChange={(v) => D.patchTab(tab.id, { sql: v })} driver={conn.driver} tables={tables} columnsOf={conn.driver === "mongodb" ? undefined : columnsOf}
            foreignKeysOf={conn.driver === "mongodb" ? undefined : foreignKeysOf} joinHints={joinHints}
            suggest={suggest} snippets={snippets} defaultSchema={tree?.length === 1 ? tree[0].name : curDb} problem={problem}
            onRun={() => void run()} onRunText={(t) => void run(t)} selection={sel} statement={stmtAt} format={fmt} />
        </div>
        <div className={"dbx-split" + (splitLive !== undefined ? " on" : "")} role="separator" aria-orientation="horizontal" title="Drag to resize — double-click to give the results the room (or back)"
          onPointerDown={startSplit} onDoubleClick={() => D.patchTab(tab.id, { split: split > 20 ? 12 : 38 })} />
        <div className="dbx-res">
          {/* As dbx has it: the result dimmed under a card with the time and Stop while it runs. */}
          {running && (
            <div className="dbx-busy" role="status">
              <div className="dbx-busy-card">
                <span className="spinner sm" /><span>Running</span><Elapsed />
                <button className="btn sm danger" title="Stop the query" onClick={() => running.abort()}><Icon name="stop" size={12} />Stop</button>
              </div>
            </div>
          )}
          {err ? <div className="dbx-pad"><ErrLine err={err} /></div>
            : !results ? <div className="dbx-empty">{running ? null : (conn.driver === "mongodb" ? "Write mongosh commands above and run them with ⌘↵ — db.users.find({ age: { $gt: 30 } }).sort({ name: 1 }), aggregate([…]), insertOne, updateMany, show collections, use <db>. The tab remembers its database between runs." : "Write SQL above and run it with ⌘↵. Several statements run one after another on this tab's own session — BEGIN … COMMIT carries over between runs.")}</div>
            : <>
              {running && <div className="dbx-lbar top"><span /></div>}
              <div className="dbx-rtabs">
                {results.map((r, i) => (r.query && !r.error ? <button key={i} className={pick === i ? "on" : ""} title={r.statement} onClick={() => setPick(i)}>Result {queryN(i)}<span className="dbx-n">{r.rows.length}{r.more ? "+" : ""}</span></button> : null))}
                <button className={(pick >= results.length ? "on" : "") + (results.some((r) => r.error) ? " bad" : "")} onClick={() => setPick(results.length)}>Messages</button>
              </div>
              {shown?.query ? <ResultGrid r={shown} driver={conn.driver} onPick={setRowPick} saved={tab.chart} onChart={(c) => useDB.getState().patchTab(tab.id, { chart: c })}
                shareConn={isWebRuntime() && conn.driver !== "mongodb" ? tab.conn : undefined} shareDatabase={database || undefined}
                onPlan={(d, t) => useExplain.getState().show(d, t, { conn: conn.name, sql: shown.statement, analyze: /\banalyze\b|executionStats|allPlansExecution/i.test(shown.statement) })} />
                : <Messages results={results} />}
              {shown?.transform && <div className="dbx-foot" role="note" title="Set by an admin on this table: the result is not the raw table">{transformLine(shown.transform)}</div>}
              {shown?.more && <div className="dbx-foot">
                <span>Showing the first {shown.rows.length.toLocaleString()} rows.</span>
                <button className="btn ghost xs" disabled={!!running} title="Runs this statement again on the tab's session and shows up to 100,000 rows" onClick={() => void loadAll()}>Load all (up to 100,000)</button>
                {conn.driver !== "mongodb" && <button className="btn ghost xs" disabled={!!running} title="Runs this statement again on the tab's session and streams every row into a file — no row limit" onClick={exportAll}>Export all rows…</button>}
                <span className="faint">Or add LIMIT / OFFSET.</span>
              </div>}
            </>}
        </div>
      </div>
      {asking && <ParamDialog keys={asking.keys} init={asking.init} driver={conn?.driver} onDone={asking.done} />}
    </div>
  );
}

/** A connection's past queries: each one's SQL on a few lines, when it ran and how it went; a click puts it in the editor. */
function HistoryList({ items, onPick, onOpen }: { items: DBRun[]; onPick(sql: string): void; onOpen(sql: string): void }) {
  const [q, setQ] = useState("");
  const needle = q.trim().toLowerCase();
  const shown = (needle ? items.filter((h) => h.sql.toLowerCase().includes(needle)) : items).slice(0, 50);
  return (
    <>
      <input className="input" autoFocus value={q} placeholder="Filter the history…" spellCheck={false} onChange={(e) => setQ(e.target.value)} />
      <div className="dbx-pop-list dbx-hist-list">
        {shown.map((h, i) => {
          const sql = h.sql.trim().replace(/\t/g, "  ");
          const lines = sql.split("\n").length;
          return (
            <div key={h.at + ":" + i} role="button" tabIndex={0} className={"dbx-hist-i" + (h.error ? " bad" : "")} title="Put it in the editor (replaces what is there)"
              onClick={() => onPick(h.sql)} onKeyDown={(e) => { if (e.key === "Enter") onPick(h.sql); }}>
              <div className="dbx-hist-m">
                <Icon name={h.error ? "alert" : "history"} size={11} />
                <span title={new Date(h.at).toLocaleString()}>{timeAgo(new Date(h.at).toISOString())}</span>
                {h.source === "grid" && <span className="chip sm" title="Saved from a table's grid">grid save</span>}
                {h.ms !== undefined && <span>{h.ms} ms</span>}
                {!!h.affected && <span>{h.affected.toLocaleString()} row{h.affected === 1 ? "" : "s"}</span>}
                {lines > 6 && <span>{lines} lines</span>}
                <span className="spacer" />
                {h.rollback && <button className="btn ghost xs" title="Open the SQL that undoes this save in a new query tab — it runs only when you run it" onClick={(e) => { e.stopPropagation(); onOpen(h.rollback!); }}><Icon name="history" size={11} />Undo SQL</button>}
                <button className="btn ghost xs icon" title="Open in a new query tab" onClick={(e) => { e.stopPropagation(); onOpen(h.sql); }}><Icon name="plus" size={11} /></button>
                <button className="btn ghost xs icon" title="Copy" onClick={(e) => { e.stopPropagation(); void copyText(h.sql, "the SQL"); }}><Icon name="copy" size={11} /></button>
              </div>
              <pre className="dbx-hist-sql">{sql.length > 1200 ? sql.slice(0, 1200) + "…" : sql}</pre>
              {h.error && <div className="dbx-hist-err ellipsis" title={h.error}>{h.error}</div>}
            </div>
          );
        })}
        {!shown.length && <div className="faint">{needle ? "No match." : "No queries yet."}</div>}
      </div>
    </>
  );
}

/** EXPLAIN's answer: a plan, read as lines. */
const isPlan = (r: DBResult) => /^\s*explain\b/i.test(r.statement) || /^\s*analyze\s+(format|select|with)\b/i.test(r.statement) || /\.explain\(/.test(r.statement)
  || (r.columns.length === 1 && /plan/i.test(r.columns[0]?.name ?? ""));

/** ⌘A in a text block selects the block, not the whole window. */
const selectAllIn = (e: React.KeyboardEvent<HTMLElement>) => {
  if (!(e.metaKey || e.ctrlKey) || e.key.toLowerCase() !== "a") return;
  e.preventDefault();
  const range = document.createRange();
  range.selectNodeContents(e.currentTarget);
  const s = window.getSelection();
  s?.removeAllRanges();
  s?.addRange(range);
};

/** A result as text: a plan line by line (JSON indented), anything else as an aligned table. */
function resultText(r: DBResult, rows: DBValue[][]): string {
  if (isPlan(r) && r.columns.length === 1) {
    if (rows.length === 1) { const s = cellText(rows[0][0]); try { return JSON.stringify(JSON.parse(s), null, 2); } catch { return s; } }
    return rows.map((x) => cellText(x[0])).join("\n");
  }
  const flat = (v: DBValue) => (v === null ? "NULL" : cellText(v).replace(/\s+/g, " "));
  const w = r.columns.map((c, j) => Math.min(60, rows.slice(0, 2000).reduce((m, x) => Math.max(m, flat(x[j]).length), Math.max(4, c.name.length))));
  const cut = (s: string, j: number) => (s.length > w[j] ? s.slice(0, w[j] - 1) + "…" : s);
  const cell = (s: string, j: number) => (NUMERIC.test(r.columns[j].type) ? cut(s, j).padStart(w[j]) : cut(s, j).padEnd(w[j]));
  const line = (cells: string[]) => " " + cells.join(" │ ");
  return [
    line(r.columns.map((c, j) => cut(c.name, j).padEnd(w[j]))),
    "─" + w.map((n) => "─".repeat(n)).join("─┼─") + "─",
    ...rows.map((x) => line(x.map((v, j) => cell(flat(v), j)))),
    "",
    `(${rows.length.toLocaleString()} row${rows.length === 1 ? "" : "s"}${r.more ? ", more not shown" : ""})`,
  ].join("\n");
}

/** The record panel's width, for the app session: dragged by its gutter, the same for every grid. */
const REC_W = 420;
let recWidth = REC_W;

/** A row as fields and values beside a grid; the gutter on its left drags to resize it (double-click: back to its size). v undefined: a new row's column left to its default. */
function RecordPanel({ title, fields, onCopy, onClose }: { title: string; fields: { name: string; type: string; v: DBValue | undefined; /** blurred until viewed */ masked?: boolean }[]; onCopy(): void; onClose(): void }) {
  const [w, setW] = useState(recWidth);
  const [seen, setSeen] = useState<string[]>([]); // the blurred fields clicked to view
  useEffect(() => setSeen([]), [title]); // another row
  const [drag, setDrag] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const start = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const el = e.currentTarget, x0 = e.clientX, w0 = box.current?.offsetWidth ?? w;
    const room = Math.max(260, (box.current?.parentElement?.clientWidth ?? 1200) - 220); // the grid keeps some room
    el.setPointerCapture(e.pointerId);
    setDrag(true);
    const move = (m: PointerEvent) => { recWidth = Math.round(Math.min(room, Math.max(240, w0 - (m.clientX - x0)))); setW(recWidth); };
    const up = () => { el.removeEventListener("pointermove", move); el.removeEventListener("pointerup", up); el.removeEventListener("pointercancel", up); setDrag(false); };
    el.addEventListener("pointermove", move); el.addEventListener("pointerup", up); el.addEventListener("pointercancel", up);
  };
  return (
    <>
      <div className={"dbx-rec-gut" + (drag ? " on" : "")} role="separator" aria-orientation="vertical" title="Drag to resize — double-click: back to its size"
        onPointerDown={start} onDoubleClick={() => { recWidth = REC_W; setW(REC_W); }} />
      <div className="dbx-rec" ref={box} style={{ width: w }}>
        <div className="dbx-rec-h">
          <b>{title}</b><span className="faint">{fields.length} fields</span><span className="spacer" />
          <button className="btn ghost xs icon" title="Copy as JSON" onClick={onCopy}><Icon name="copy" size={11} /></button>
          <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={11} /></button>
        </div>
        <div className="dbx-rec-list">{fields.map((f, j) => {
          const v = f.v === undefined ? <span className="dbx-def">(default)</span> : f.v === null ? <span className="dbx-null">NULL</span> : cellText(f.v);
          const masked = f.masked && !seen.includes(f.name);
          return (
            <div key={j} className="dbx-rec-r">
              <span className="dbx-rec-k ellipsis" title={`${f.name} — ${f.type}`}>{f.name}</span>
              <span className="dbx-rec-v" role={masked ? "button" : undefined} tabIndex={masked ? 0 : undefined} onClick={masked ? () => setSeen((s) => [...s, f.name]) : undefined} onKeyDown={masked ? keyClick(() => setSeen((s) => [...s, f.name])) : undefined}>{masked ? <Blurred>{v}</Blurred> : v}</span>
            </div>
          );
        })}</div>
      </div>
    </>
  );
}

/** Share (spec P4) for a grid: whether its Share button shows — the server's switch and my roles allow it on conn; the server checks again —
 *  and the Share modal it opens (US-P7.3.2): the picked rows as a copy, or the query run live; or what the JSON Playground holds (US-P7.3.3). */
function useShare(conn: string | undefined, database?: string) {
  const [access, setAccess] = useState<ShareAccess>();
  useEffect(() => { if (conn) void api.shareAccess().then(setAccess); }, [conn]);
  const [source, setSource] = useState<ShareSource>();
  const from = useRef<HTMLElement | null>(null); // what had the focus: it gets it back, so Esc reaches the JSON Playground under the modal
  const open = (s: ShareSource) => { from.current = document.activeElement as HTMLElement | null; setSource(s); };
  const close = () => { setSource(undefined); from.current?.focus(); };
  const dialog = conn && source ? <ShareDialog connection={conn} database={database} access={access} source={source} onClose={close} /> : null;
  return { sharable: !!conn && canShare(access, conn), open, dialog };
}

/** A query's rows: a grid (sort and resize columns) or text, picked in the bar on the right; a picked row also shows as fields and values. */
function ResultGrid({ r, driver, onPlan, onPick, saved, onChart, shareConn, shareDatabase }: { r: DBResult; driver?: DBDriver; onPlan?(dbms: Dbms, text: string): void; onPick?(i?: number): void; /** the tab's chart (US-P3.2.1): shown when it fits the result */ saved?: ChartConfig; /** the view picked by hand: the chart, or none (the table) */ onChart?(c: ChartConfig | undefined): void; /** the connection whose rows can be shared through a link (spec P4); unset: no Share */ shareConn?: string; /** the database a live ref link of the query runs in (US-P4.3.1) */ shareDatabase?: string }) {
  const plan = isPlan(r);
  const canPlan = !!onPlan;
  /** A plan the Explain engine reads: what it says in one line, and a way to see it as a map. */
  const hint = useMemo(() => {
    if (!plan || !canPlan || !r.rows.length) return undefined;
    const text = planOfResult(r);
    const dbms = detect(text) ?? (driver ? DRIVER_DBMS[driver] : undefined);
    if (!dbms) return undefined;
    try {
      const p = parsePlan(text, dbms);
      const m = metricsOf(p).find((x) => x !== "rows");
      const sh = m ? shares(p, m) : [];
      const top = sh.length ? sh.indexOf(Math.max(...sh)) : -1;
      const n = top >= 0 ? p.nodes[top] : undefined;
      const hot = n && sh[top] >= 20 ? `${n.type}${n.on ? " on " + n.on : ""} takes ${fmtPct(sh[top])} of the ${m}` : undefined;
      return { dbms, text, steps: p.nodes.length, warned: p.nodes.filter((x) => x.warnings.length).length, hot };
    } catch { return undefined; } // not a plan the engine reads (MySQL's tabular EXPLAIN…)
  }, [r, plan, canPlan, driver]);
  // The Chart view (US-P3.1.1): what it draws picked from the columns, as changed by hand (US-P3.1.2) or as its Script saved it (US-P3.2.1); undefined auto: nothing to chart.
  const kinds = useMemo(() => colKinds(r), [r]);
  const auto = useMemo(() => (plan ? undefined : autoChart(r, kinds)), [r, kinds, plan]);
  const fitsSaved = !!saved && !!auto && fitsChart(saved, r, kinds);
  const [mode, setMode] = useState<"grid" | "text" | "chart">(plan ? "text" : fitsSaved ? "chart" : "grid");
  const [chart, setChart] = useState<ChartConfig | undefined>(fitsSaved ? saved : undefined);
  /** A view picked by hand: the tab keeps it, and its Script saves it. */
  const pickMode = (m: "grid" | "text" | "chart") => { setMode(m); onChart?.(m === "chart" ? chart ?? auto : undefined); };
  const [json, setJson] = useState<JsonSource>(); // the rows as they were when the JSON Playground opened over the result
  const [sort, setSort] = useState<{ j: number; desc: boolean }[]>([]);
  const [sel, setSel] = useState<number[]>([]); // the picked rows (their indexes in r.rows), in the order picked
  const [colSel, setColSel] = useState<{ j: number; rows: number[] }>(); // cells dragged down one column: ⌘C copies that column's values
  const [picking, setPicking] = useState(false); // a drag across cells: no text selection meanwhile
  const [record, setRecord] = useState(false); // the picked row's fields beside the grid: opened with View (or a double-click), not by picking
  const [configOpen, setConfigOpen] = useState(false);
  const dbConfig = useDB((d) => d.config);
  const grid = useMemo(() => dbGridConfig(dbConfig), [dbConfig]);
  // Share (spec P4, US-P4.2.1): shown only when the server's switch and my roles allow it on this connection; the server checks again.
  const share = useShare(shareConn, shareDatabase);
  const sharable = share.sharable;
  // Blurred columns (for screenshots and presenting): by hand, or what the column rules blur; seen: the columns (eye in the header) and cells (a click) shown anyway.
  const rules = useDB((d) => d.colRules);
  const ruleBlur = useMemo(() => applyColRules(r.columns.map((c) => c.name), rules).blur, [r, rules]);
  const [blurOver, setBlurOver] = useState<string[]>();
  const blurred = blurOver ?? ruleBlur;
  const [seen, setSeen] = useState<{ cols: string[]; cells: string[] }>({ cols: [], cells: [] });
  const colBlurred = (j: number) => blurred.includes(r.columns[j]?.name ?? "") && !seen.cols.includes(r.columns[j].name);
  const masked = (i: number, j: number) => colBlurred(j) && !seen.cells.includes(i + "\u0000" + j);
  const toggleSeen = (j: number) => {
    const n = r.columns[j].name;
    setSeen((s) => (s.cols.includes(n) ? { cols: s.cols.filter((x) => x !== n), cells: s.cells.filter((k) => !k.endsWith("\u0000" + j)) } : { ...s, cols: [...s.cols, n] }));
  };
  useEffect(() => { setSort([]); setSel([]); setColSel(undefined); setMode((m) => (isPlan(r) ? "text" : (m === "chart" || fitsSaved) && auto ? "chart" : "grid")); setChart((c) => (c && fitsChart(c, r, kinds) ? c : fitsSaved ? saved : undefined)); setSeen((s) => (s.cells.length ? { ...s, cells: [] } : s)); onPick?.(undefined); }, [r, onPick]); // eslint-disable-line react-hooks/exhaustive-deps
  // Sorted here, on the rows loaded (Load all fetches the rest): each sort column in turn until one differs.
  const order = useMemo(() => {
    const idx = r.rows.map((_, i) => i);
    if (!sort.length) return idx;
    const num = sort.map((s) => NUMERIC.test(r.columns[s.j]?.type ?? ""));
    return idx.sort((a, b) => {
      for (let k = 0; k < sort.length; k++) {
        const { j, desc } = sort[k];
        const x = r.rows[a][j], y = r.rows[b][j];
        const c = x === y ? 0 : x === null ? -1 : y === null ? 1 : num[k] ? Number(x) - Number(y) : String(x).localeCompare(String(y), undefined, { numeric: true });
        if (c) return desc ? -c : c;
      }
      return 0;
    });
  }, [r, sort]);
  const selSet = useMemo(() => new Set(sel), [sel]);
  const colPicked = useMemo(() => (colSel ? new Set(colSel.rows) : undefined), [colSel]);
  /** The picked rows in the order on screen. */
  const pickedRows = useMemo(() => (sel.length ? order.filter((i) => selSet.has(i)) : []), [order, sel, selSet]);
  const pickRows = (next: number[]) => { setSel(next); onPick?.(next[next.length - 1]); };
  /** The rows from a to b as the grid shows them. */
  const between = (a: number, b: number) => {
    const x = order.indexOf(a), y = order.indexOf(b);
    return x < 0 || y < 0 ? [b] : order.slice(Math.min(x, y), Math.max(x, y) + 1);
  };
  // A drag from a cell: down its column picks that column's cells (to copy them), across columns picks the rows.
  const cellDrag = useRef<{ i: number; j: number; moved: boolean }>(undefined);
  /** A click picks the row (again: unpicks it); ⌘ adds or removes it, ⇧ picks the rows between. */
  const pickRow = (i: number, e: React.MouseEvent) => {
    if (cellDrag.current?.moved) return;
    setColSel(undefined);
    if (e.metaKey || e.ctrlKey) { pickRows(selSet.has(i) ? sel.filter((x) => x !== i) : [...sel, i]); return; }
    const last = sel[sel.length - 1];
    if (e.shiftKey && last !== undefined) {
      window.getSelection()?.removeAllRanges();
      const add = between(last, i), adding = new Set(add);
      pickRows([...sel.filter((x) => !adding.has(x)), ...add.filter((x) => x !== i), i]);
      return;
    }
    pickRows(sel.length === 1 && sel[0] === i ? [] : [i]);
  };
  const dragStart = (i: number, j: number, e: React.MouseEvent) => {
    if (e.button !== 0) return;
    if (e.shiftKey) { e.preventDefault(); return; } // a ⇧-click picks rows, it doesn't select text
    if (e.metaKey || e.ctrlKey) return;
    cellDrag.current = { i, j, moved: false };
    const up = () => {
      window.removeEventListener("mouseup", up);
      if (cellDrag.current?.moved) window.getSelection()?.removeAllRanges(); // what the drag selected as text isn't what's picked
      setPicking(false);
      setTimeout(() => { cellDrag.current = undefined; }); // after the click that may follow, so a drag isn't taken for a click
    };
    window.addEventListener("mouseup", up);
  };
  const dragOver = (i: number, j: number) => {
    const d = cellDrag.current;
    if (!d || (!d.moved && i === d.i && j === d.j)) return;
    if (!d.moved) { d.moved = true; setPicking(true); }
    window.getSelection()?.removeAllRanges();
    if (j === d.j) { setColSel({ j, rows: between(d.i, i) }); pickRows([]); }
    else { setColSel(undefined); pickRows(between(d.i, i)); }
  };
  /** What ⌘C copies: the column's picked values one per line, else the picked rows tab-separated; undefined: nothing picked. */
  const copyPicked = () => {
    const at = (i: number, j: number) => cellText(r.rows[i]?.[j] ?? null);
    if (colSel) return { text: colSel.rows.map((i) => at(i, colSel.j)).join("\n"), what: colSel.rows.length === 1 ? "the value" : `${colSel.rows.length} values` };
    if (pickedRows.length) return { text: pickedRows.map((i) => r.columns.map((_, j) => at(i, j)).join("\t")).join("\n"), what: pickedRows.length === 1 ? "the row" : `${pickedRows.length} rows` };
    return undefined;
  };
  // As text a blurred column (not viewed) shows dots: a cell can't be clicked there.
  const dotted = r.columns.map((_, j) => colBlurred(j)), anyDotted = dotted.includes(true);
  const text = useMemo(() => (mode === "text" ? resultText(r, order.map((i) => (anyDotted ? r.rows[i].map((v, j) => (dotted[j] ? "••••••" : v)) : r.rows[i]))) : ""), [mode, r, order, dotted.join()]); // eslint-disable-line react-hooks/exhaustive-deps
  // The rows on screen only (up to 100,000 loaded); a plan's rows differ in height and are few: all of them.
  const gwrap = useRef<HTMLDivElement>(null);
  const win = useRowWindow(gwrap, order.length, mode, grid.rowHeight);
  useEffect(() => { gwrap.current?.scrollTo({ top: 0 }); }, [r]);
  const widthReset = useMemo(() => ({ r, fontSize: grid.fontSize, maxColWidth: grid.maxColWidth }), [r, grid.fontSize, grid.maxColWidth]);
  const cw = useColWidths(widthReset, (n, max) => { const j = +n, c = r.columns[j]; return guessWidth(c?.name ?? "", c?.type ?? "", r.rows.slice(0, 80).map((x) => cellText(x[j] ?? null)), max ?? (plan ? 1600 : grid.maxColWidth), grid.fontSize); });
  /** A click adds the column to the sort (ascending) or turns its direction; ⇧-click sorts by it alone; the menu replaces, removes or clears. */
  const sortBy = (j: number, desc?: boolean, only = false) => setSort((s) => {
    const at = s.findIndex((t) => t.j === j);
    if (desc !== undefined) {
      if (only) return [{ j, desc }];
      return at < 0 ? [...s, { j, desc }] : s.map((t, k) => (k === at ? { j, desc } : t));
    }
    if (only) return [{ j, desc: at >= 0 && s.length === 1 ? !s[at].desc : false }];
    if (at < 0) return [...s, { j, desc: false }];
    return s.map((t, k) => (k === at ? { j, desc: !t.desc } : t));
  });
  const headMenu = (e: React.MouseEvent, j: number) => {
    e.preventDefault();
    openMenu(e.clientX, e.clientY, [
      { label: "Sort only by this column — ascending", icon: "chevU", run: () => sortBy(j, false, true) },
      { label: "Sort only by this column — descending", icon: "chevD", run: () => sortBy(j, true, true) },
      ...(sort.some((t) => t.j === j) ? [{ label: "Remove from the sort", run: () => setSort((s) => s.filter((t) => t.j !== j)) }] : []),
      ...(sort.length ? [{ label: sort.length > 1 ? "Clear the sort" : "Original order", run: () => setSort([]) }] : []),
      "-",
      { label: "Fit the column", run: () => cw.fit(String(j)) },
      { label: blurred.includes(r.columns[j].name) ? "Stop blurring the values" : "Blur the values", icon: blurred.includes(r.columns[j].name) ? "eye" : "eyeOff", title: "Blurred until viewed — for screenshots and presenting",
        run: () => { const n = r.columns[j].name; setBlurOver(blurred.includes(n) ? blurred.filter((x) => x !== n) : [...blurred, n]); } },
      { label: "Copy the column's name", icon: "copy", run: () => void copyText(r.columns[j].name, "the name") },
    ]);
  };
  const openShare = () => share.open({
    picked: pickedRows.length,
    columns: r.columns.map((c) => c.name),
    snapshot: () => snapshotOf(r.columns, r.rows, pickedRows, colBlurred),
    sql: r.statement,
    masked: () => r.columns.filter((_, j) => colBlurred(j)).map((c) => c.name),
  });
  const rowJSON = (row: DBValue[]) => JSON.stringify(Object.fromEntries(r.columns.map((c, k) => [c.name, row[k]])), null, 2);
  const exportMenu = (e: React.MouseEvent<HTMLButtonElement>) => {
    const b = e.currentTarget.getBoundingClientRect();
    // Above the button: the bar is at the bottom (the menu is kept in the window).
    openMenu(b.left, b.top - 108, [
      { label: "As CSV…", run: () => void saveExport("result.csv", toCSV(r)) },
      { label: "As JSON…", run: () => void saveExport("result.json", toJSON(r)) },
      { label: "As INSERT statements…", run: () => void saveExport("result.sql", toInserts(driver, "result", r)) },
    ]);
  };
  const menu = (e: React.MouseEvent, row: DBValue[], v: DBValue, i: number) => {
    e.preventDefault();
    const many = colSel ? colSel.rows.length > 1 && !!colPicked?.has(i) : sel.length > 1 && selSet.has(i);
    openMenu(e.clientX, e.clientY, [
      ...(many ? [{ label: colSel ? `Copy ${colSel.rows.length} values of ${r.columns[colSel.j]?.name}` : `Copy ${sel.length} rows`, icon: "copy", run: () => { const p = copyPicked(); if (p) void copyText(p.text, p.what); } }] : []),
      { label: "Copy value", icon: "copy", run: () => void copyText(cellText(v), "the value") },
      { label: "Copy row as JSON", icon: "copy", run: () => void copyText(rowJSON(row), "the row") },
      { label: "Show the row's fields", icon: "columns", run: () => { setColSel(undefined); pickRows([i]); setRecord(true); } },
    ]);
  };
  // The row View shows: the last one picked.
  const focus = sel[sel.length - 1];
  const picked = focus !== undefined ? r.rows[focus] : undefined;
  // MongoDB: the output as mongosh prints it (a plan stays a plan).
  if (driver === "mongodb" && !plan && Array.isArray(r.shell)) return <ShellOutput r={r} shell={r.shell} onExport={exportMenu} />;
  return (
    <>
    <div className="dbx-rview">
      <div className="dbx-rmain">
        {hint && (
          <div className="dbx-plan-hint">
            <Icon name="chart" size={13} />
            <span className="ellipsis" title={hint.hot}>{dbmsLabel(hint.dbms)} plan · {hint.steps} steps{hint.hot ? ` · ${hint.hot}` : ""}{hint.warned ? ` · ${hint.warned} worth a look` : ""}</span>
            <span className="spacer" />
            <button className="btn primary xs" onClick={() => onPlan?.(hint.dbms, hint.text)} title="See the plan as a map in the Explain tool"><Icon name="chart" size={11} />Open as map</button>
          </div>
        )}
        {mode === "chart" && auto ? <ResultChart r={r} kinds={kinds} cfg={chart ?? auto} onChange={(c) => { setChart(c); onChart?.(c); }} /> : mode === "text" ? <pre className="dbx-text" role="textbox" aria-readonly="true" aria-multiline="true" tabIndex={0} onKeyDown={selectAllIn}>{text}</pre> : (
          <div className={"dbx-grid-wrap" + (picking ? " picking" : "")} ref={gwrap} tabIndex={-1} style={{ outline: "none" }}
            onKeyDown={(e) => {
              if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey || e.key.toLowerCase() !== "c" || window.getSelection()?.toString()) return;
              const p = copyPicked();
              if (p) { e.preventDefault(); void copyText(p.text, p.what); }
            }}
            onCopy={(e) => {
              // The app's Edit › Copy (macOS) sends a copy event, not the key.
              if (window.getSelection()?.toString()) return;
              const p = copyPicked();
              if (!p) return;
              e.preventDefault();
              e.clipboardData.setData("text/plain", p.text);
              useApp.getState().notify(`Copied ${p.what}`);
            }}>
            <table className={"dbx-grid fixed" + (plan ? " pre" : "")} style={{ width: 52 + r.columns.reduce((s, _, j) => s + cw.width(String(j)), 0) }}>
              <colgroup><col style={{ width: 52 }} />{r.columns.map((_, j) => <col key={j} style={{ width: cw.width(String(j)) }} />)}<col /></colgroup>
              <thead><tr><th className="rn">#</th>{r.columns.map((c, j) => (
                <th key={j} className={sort.some((t) => t.j === j) ? "sorted" : undefined} title={`${c.name} — ${c.type} · click adds it to the sort, ⇧-click sorts by it alone, right-click for more`} onClick={(e) => sortBy(j, undefined, e.shiftKey)} onContextMenu={(e) => headMenu(e, j)}>
                  <span className="dbx-th">{c.name}<span className="dbx-type">{c.type}</span>{sort.findIndex((t) => t.j === j) >= 0 && <span className="dbx-sortb">{sort.length > 1 ? `${sort.findIndex((t) => t.j === j) + 1} ` : ""}{sort[sort.findIndex((t) => t.j === j)].desc ? "DESC" : "ASC"}</span>}
                    {blurred.includes(c.name) && <BlurEye seen={seen.cols.includes(c.name)} onClick={() => toggleSeen(j)} />}</span>
                  <span className="dbx-colrs" role="presentation" title="Drag to resize — double-click to fit" onPointerDown={cw.startResize(String(j))} onClick={(e) => e.stopPropagation()} onDoubleClick={(e) => { e.stopPropagation(); cw.fit(String(j)); }} />
                </th>
              ))}<th className="fill" /></tr></thead>
              <tbody>
                {!plan && win.top > 0 && <tr className="dbx-vspacer"><td colSpan={r.columns.length + 2} style={{ height: win.top }} /></tr>}
                {(plan ? order : order.slice(win.start, win.end)).map((i, k0) => {
                const k = plan ? k0 : win.start + k0, row = r.rows[i];
                return (
                  <tr key={i} data-row-h="" className={selSet.has(i) ? "sel" : ""} onClick={(e) => pickRow(i, e)} onDoubleClick={() => { setColSel(undefined); pickRows([i]); setRecord(true); }}>
                    <td className="rn">{k + 1}</td>{row.map((v, j) => {
                      const t = cellText(v), hide = masked(i, j);
                      const shown = v === null ? <span className="dbx-null">NULL</span> : plan ? t : clip(t);
                      return <td key={j} className={(sort.some((t) => t.j === j) ? "sorted " : "") + (colSel?.j === j && colPicked?.has(i) ? "csel " : "") + (NUMERIC.test(r.columns[j]?.type ?? "") ? "num" : "")} title={!plan && !hide && t.length > 40 ? t.slice(0, 2000) : undefined} onContextMenu={(e) => menu(e, row, v, i)}
                        onMouseDown={(e) => dragStart(i, j, e)} onMouseEnter={() => dragOver(i, j)}
                        onClick={hide ? (e) => { if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !cellDrag.current?.moved) setSeen((s) => ({ ...s, cells: [...s.cells, i + "\u0000" + j] })); } : undefined}>{hide ? <Blurred>{shown}</Blurred> : shown}</td>;
                    })}<td className="fill" />
                  </tr>
                );
              })}
                {!plan && win.bottom > 0 && <tr className="dbx-vspacer"><td colSpan={r.columns.length + 2} style={{ height: win.bottom }} /></tr>}
              </tbody>
            </table>
            {!r.rows.length && <div className="dbx-empty">No rows.</div>}
          </div>
        )}
      </div>
      {picked && record && mode === "grid" && (
        <RecordPanel title={`Row ${order.indexOf(focus!) + 1}`} fields={r.columns.map((c, j) => ({ name: c.name, type: c.type, v: picked[j], masked: masked(focus!, j) }))}
          onCopy={() => void copyText(rowJSON(picked), "the row")} onClose={() => setRecord(false)} />
      )}
      <div className="dbx-rbar">
        <button className={mode === "grid" ? "on" : ""} title="Grid" onClick={() => pickMode("grid")}><Icon name="rows" size={13} /></button>
        {!plan && <button className={mode === "chart" ? "on" : ""} aria-disabled={!auto} title={auto ? "Chart — the rows as a line, bar, area or pie chart, or one number" : chartWhyNot(r, kinds)} onClick={() => { if (auto) pickMode("chart"); }}><Icon name="chart" size={13} /></button>}
        <button className={mode === "text" ? "on" : ""} title="Text — a plan line by line, rows as an aligned table" onClick={() => pickMode("text")}><Icon name="file" size={13} /></button>
        {!plan && <button title="JSON Playground — the rows as a tree, text or table; Transform filters, sorts and picks them (in this browser only, never in the database)" onClick={() => setJson({ r, order, hidden: dotted })}><Icon name="code" size={13} /></button>}
        {hint && <button title="Open in Explain — the plan as a map" onClick={() => onPlan?.(hint.dbms, hint.text)}><Icon name="chart" size={13} /></button>}
        {picked && mode === "grid" && <button className={record ? "on" : ""} title="The picked row as fields and values" onClick={() => setRecord(!record)}><Icon name="columns" size={13} /></button>}
        {mode === "grid" && <button title="Display settings" onClick={() => setConfigOpen(true)}><Icon name="settings" size={13} /></button>}
      </div>
    </div>
    {configOpen && <DisplaySettingsDialog onClose={() => setConfigOpen(false)} />}
    {json && <JsonPlayground {...json} source={`Query result: ${oneLine(json.r.statement, 200)}`} noApply={QUERY_NO_APPLY} onShare={sharable ? (value) => share.open({ json: value }) : undefined} onClose={() => setJson(undefined)} />}
    <div className="dbx-selbar">
      {mode === "grid" && (colSel ? <span className="dbx-picked">{colSel.rows.length} value{colSel.rows.length === 1 ? "" : "s"} of {r.columns[colSel.j]?.name} — ⌘C copies them</span>
        : sel.length > 1 ? <span className="dbx-picked">{sel.length} rows picked — ⌘C copies them</span>
        : picked ? <span className="dbx-picked">Row {order.indexOf(focus!) + 1} picked</span>
        : <span className="faint">Click a row to pick it — ⌘-click adds one, ⇧-click a range, drag down a column for its values; double-click shows its fields</span>)}
      <span className="spacer" />
      {mode === "grid" && <>
        <button className={"btn ghost sm" + (picked && record ? " on" : "")} disabled={!picked} title="The picked row as fields and values" onClick={() => setRecord(!record)}><Icon name="columns" size={12} />View</button>
        <button className="btn ghost sm" disabled={!picked} title="Copy the picked row as JSON" onClick={() => { if (picked) void copyText(rowJSON(picked), "the row"); }}><Icon name="copy" size={12} />Copy JSON</button>
      </>}
      <button className="btn ghost sm" disabled={!r.rows.length} title={pickedRows.length ? "Copy the picked rows as TSV, CSV, JSON, Markdown, INSERT…" : "Copy every row loaded (in the order on screen) as TSV, CSV, JSON, Markdown, INSERT…"}
        onClick={(e) => { const b = e.currentTarget.getBoundingClientRect(); copyMenu(b.left, b.top - 300, pickedRows.length === 1 ? "the row" : "the rows", r.columns.map((c) => c.name), () => (pickedRows.length ? pickedRows : order).map((i) => r.rows[i]), { driver }); }}>
        <Icon name="copy" size={12} />{pickedRows.length > 1 ? `Copy ${pickedRows.length} rows` : pickedRows.length ? "Copy row" : "Copy all"}</button>
      {sharable && mode === "grid" && (
        <button className="btn ghost sm" title={pickedRows.length ? `Share the ${pickedRows.length} picked row${pickedRows.length === 1 ? "" : "s"}, or the query live, through a link` : "Share the query live through a link, or pick rows to share a copy of them"} onClick={openShare}>
          <Icon name="external" size={12} />Share</button>
      )}
      {share.dialog}
      <button className="btn ghost sm" title="Save the result as CSV, JSON or INSERT statements" onClick={exportMenu}><Icon name="download" size={12} />Export</button>
    </div>
    </>
  );
}

/** MongoDB: a result as mongosh prints it — each document indented, a value as it is. */
function ShellOutput({ r, shell, onExport }: { r: DBResult; shell: string[]; onExport(e: React.MouseEvent<HTMLButtonElement>): void }) {
  const text = useMemo(() => shell.map((s) => { const v = parseShellValue(s); return v ? mvPretty(v) : s; }).join("\n"), [shell]);
  const n = shell.length;
  return (
    <>
      <div className="dbx-rview">
        <div className="dbx-rmain">
          {n ? <pre className="dbx-text" role="textbox" aria-readonly="true" aria-multiline="true" tabIndex={0} onKeyDown={selectAllIn}>{text}</pre> : <div className="dbx-empty">No documents.</div>}
        </div>
      </div>
      <div className="dbx-selbar">
        <span className="faint">{n.toLocaleString()} result{n === 1 ? "" : "s"}{r.more ? " (more not shown)" : ""}</span>
        <span className="spacer" />
        <button className="btn ghost sm" disabled={!n} title="Copy the output" onClick={() => void copyText(text, "the output")}><Icon name="copy" size={12} />Copy</button>
        <button className="btn ghost sm" title="Save the result as CSV, JSON or INSERT statements" onClick={onExport}><Icon name="download" size={12} />Export</button>
      </div>
    </>
  );
}

/** ClickHouse's figures for a statement: what it read (and how fast) and what it wrote. */
function chStats(s: NonNullable<DBResult["stats"]>, ms: number) {
  const b = (n: number) => { const u = ["B", "KB", "MB", "GB", "TB"]; let i = 0; while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; } return `${i && n < 10 ? n.toFixed(1) : Math.round(n)} ${u[i]}`; };
  const out = [`read ${s.readRows.toLocaleString()} rows, ${b(s.readBytes)}` + (ms > 0 && s.readRows ? ` (${Math.round((s.readRows * 1000) / ms).toLocaleString()} rows/s)` : "")];
  if (s.writtenRows) out.push(`wrote ${s.writtenRows.toLocaleString()} rows, ${b(s.writtenBytes ?? 0)}`);
  return out.join(" · ");
}

function Messages({ results }: { results: DBResult[] }) {
  return (
    <div className="dbx-msgs">
      {results.map((r, i) => (
        <div key={i} className={"dbx-msg " + (r.error ? "bad" : "ok")}>
          <Icon name={r.error ? "alert" : "check"} size={13} />
          <div>
            <div className="mono">{r.statement.length > 400 ? r.statement.slice(0, 400) + "…" : r.statement}</div>
            <div className={r.error ? "err" : "faint"}>{r.error ?? (r.query ? `${r.rows.length.toLocaleString()} row${r.rows.length === 1 ? "" : "s"}${r.more ? " (more not shown)" : ""}` : r.affected >= 0 ? `${r.affected.toLocaleString()} row${r.affected === 1 ? "" : "s"} affected` : "Done")}</div>
            {r.stats && (r.stats.readRows > 0 || !!r.stats.writtenRows) && <div className="faint" title={`query_id ${r.stats.queryId}`}>{chStats(r.stats, r.ms)}</div>}
          </div>
          <span className="faint">{r.ms} ms</span>
        </div>
      ))}
    </div>
  );
}

// ---------------------------------------------------------------- start, editor

function Start() {
  const conns = dbConns(useVault((v) => v.list));
  const history = useDB((d) => d.history);
  const openCount = useDB((d) => Object.values(d.conns).filter((s) => s?.status === "open").length);
  const D = useDB.getState();
  const prodCount = conns.filter((e) => e.prod).length;
  const readOnlyCount = conns.filter((e) => e.readOnly).length;
  const hideAddr = useDB((d) => !!d.config.hideAddr);
  const me = useServerMe();
  return (
    <div className="sshw-page dbx-start">
      <div className="sshw-head dbx-start-head">
        <div className="dbx-start-title">
          <span className="dbx-start-mark"><Icon name="database" size={18} /></span>
          <h1>Database</h1>
        </div>
        <span className="spacer" />
        <button className="btn ghost sm" title={hideAddr ? "Show the connections' hosts and ports" : "Blur the connections' hosts and ports (screen sharing)"} onClick={() => D.setHideAddr(!hideAddr)}><Icon name="eye" size={12} />{hideAddr ? "Show addresses" : "Hide addresses"}</button>
        {me?.isAdmin && <button className="btn ghost sm" title="This server: users, roles, connections and audit (admins)" onClick={() => useApp.getState().go({ kind: "dbadmin" })}><Icon name="shield" size={12} />Administration</button>}
      </div>
      <div className="dbx-start-metrics">
        <div className="dbx-start-metric"><Icon name="plug" size={14} /><span>Open</span><b>{fmtCount(openCount)}</b></div>
        <div className="dbx-start-metric"><Icon name="database" size={14} /><span>Connections</span><b>{fmtCount(conns.length)}</b></div>
        <div className="dbx-start-metric"><Icon name="shield" size={14} /><span>Protected</span><b>{fmtCount(prodCount + readOnlyCount)}</b></div>
        <div className="dbx-start-metric"><Icon name="history" size={14} /><span>Recent</span><b>{fmtCount(history.length)}</b></div>
      </div>
      <div className="sshw-scroll">
        {!conns.length && <div className="sshw-empty"><Icon name="database" size={22} /><div><b>No connections yet.</b>{me?.isAdmin ? " Add one under Administration → Connections." : " An admin adds database connections; the ones your roles allow appear here."}</div></div>}
        {conns.length > 0 && (
          <div className="card vault-card">
            {conns.map((e) => (
              <div key={e.id} className="vault-row">
                <DriverIcon driver={e.driver} product={e.flavor} big />
                <div className="vault-main">
                  <div className="vault-name">{e.name}{e.tunnelId && <span className="chip sm">via SSH</span>}{(e.tags ?? []).map((t) => <span key={t} className="chip sm">{t}</span>)}</div>
                  <div className={"vault-sub mono ellipsis" + (hideAddr ? " dbx-addr-hidden" : "")}>{connLabel(e)}</div>
                </div>
                <div className="vault-acts">
                  {e.driver === "redis"
                    ? <button className="btn sm" onClick={() => D.openRedis(e.id)}><Icon name="key" size={12} />Open</button>
                    : e.driver === "elasticsearch"
                    ? <button className="btn sm" onClick={() => D.openES(e.id)}><Icon name="rows" size={12} />Open</button>
                    : e.driver === "s3"
                    ? <button className="btn sm" onClick={() => D.openS3(e.id)}><Icon name="box" size={12} />Open</button>
                    : browses(e.driver)
                    ? <>
                        <button className="btn ghost sm" onClick={() => D.openQuery(e.id)}><Icon name="code" size={12} />Query</button>
                        <button className="btn sm" onClick={() => D.openOverview(e.id)}><Icon name="database" size={12} />View</button>
                      </>
                    : <button className="btn sm" onClick={() => D.openQuery(e.id)}><Icon name="code" size={12} />New query</button>}
                </div>
              </div>
            ))}
          </div>
        )}
        {history.length > 0 && <>
          <h3 className="dbx-h">Recent queries</h3>
          <div className="card vault-card">
            {history.slice(0, 8).map((h, i) => {
              const c = conns.find((x) => x.id === h.conn);
              return c ? (
                <div key={i} className="vault-row dbx-hist" title="Open in a new query tab" role="button" tabIndex={0} onClick={() => D.openQuery(c.id, h.sql)} onKeyDown={keyClick(() => D.openQuery(c.id, h.sql))}>
                  <Icon name={h.error ? "alert" : "history"} size={13} />
                  <div className="vault-main"><div className="vault-sub mono ellipsis">{oneLine(h.sql, 140)}</div><div className="faint">{c.name} · {new Date(h.at).toLocaleString()}</div></div>
                </div>
              ) : null;
            })}
          </div>
        </>}
      </div>
    </div>
  );
}

type ConnPage = "general" | "auth" | "tls" | "ssh" | "advanced";
/** An option of a driver, kept in the connection's parameters: a box (ticked: k=on), a list ("" = the driver's default), a field or a file. */
interface ConnOpt { k: string; label: string; page: "auth" | "tls" | "advanced"; type: "bool" | "select" | "text" | "file"; on?: string; options?: [string, string][]; placeholder?: string; tip?: string }

const URI_EXAMPLE: Record<DBDriver, string> = {
  postgres: "postgres://user:password@db.example.com:5432/app?sslmode=require",
  mysql: "mysql://user:password@db.example.com:3306/app?tls=true",
  clickhouse: "clickhouse://default:password@ch.example.com:9440/default?secure=true",
  mongodb: "mongodb+srv://user:password@cluster0.abcde.mongodb.net/?authSource=admin — or mongodb://db1:27017,db2:27017/?replicaSet=rs0",
  sqlite: "sqlite:///Users/you/data/app.sqlite",
  redis: "redis://default:password@cache.example.com:6379/0 — rediss:// for TLS",
  elasticsearch: "https://elastic:password@my-cluster.es.example.com:9243 — or http://localhost:9200",
  s3: "S3 has no connection string — fill in the fields",
};
const same = (...vs: string[]): [string, string][] => vs.map((v) => [v, v]);
const CONN_OPTS: Record<DBDriver, ConnOpt[]> = {
  postgres: [
    { k: "sslmode", label: "SSL mode", page: "tls", type: "select", options: [["", "Default (prefer)"], ["disable", "disable — no TLS"], ["allow", "allow — TLS when the server asks for it"], ["prefer", "prefer — TLS when the server has it"], ["require", "require — TLS, any certificate"], ["verify-ca", "verify-ca — TLS, a certificate from the CA"], ["verify-full", "verify-full — and the host name matches"]] },
    { k: "sslrootcert", label: "CA certificate (optional)", page: "tls", type: "file", tip: "The CA the server's certificate is checked against (verify-ca, verify-full)." },
    { k: "sslcert", label: "Client certificate (optional)", page: "tls", type: "file" },
    { k: "sslkey", label: "Client key (optional)", page: "tls", type: "file" },
    { k: "connect_timeout", label: "Connect timeout (seconds)", page: "advanced", type: "text", placeholder: "15" },
    { k: "application_name", label: "Application name", page: "advanced", type: "text", placeholder: "Melaio" },
    { k: "search_path", label: "Search path", page: "advanced", type: "text", placeholder: "public", tip: "The schemas a name without one is looked up in, comma-separated." },
    { k: "statement_timeout", label: "Statement timeout (ms)", page: "advanced", type: "text", placeholder: "0 — none" },
    { k: "target_session_attrs", label: "Target session", page: "advanced", type: "select", options: [["", "Any server (default)"], ...same("read-write", "read-only", "primary", "standby", "prefer-standby")] },
  ],
  mysql: [
    { k: "allowCleartextPasswords", label: "Allow cleartext passwords", page: "auth", type: "bool", tip: "Some sign-in plugins (PAM, LDAP) need it; the password then travels as it is, so use TLS." },
    { k: "tls", label: "TLS", page: "tls", type: "select", options: [["", "Off (default)"], ["preferred", "preferred — TLS when the server has it"], ["skip-verify", "skip-verify — TLS, any certificate"], ["true", "true — TLS, a trusted certificate"]] },
    { k: "charset", label: "Character set", page: "advanced", type: "text", placeholder: "utf8mb4" },
    { k: "collation", label: "Collation", page: "advanced", type: "text", placeholder: "utf8mb4_general_ci" },
    { k: "readTimeout", label: "Read timeout", page: "advanced", type: "text", placeholder: "none — e.g. 30s" },
    { k: "writeTimeout", label: "Write timeout", page: "advanced", type: "text", placeholder: "none — e.g. 30s" },
    { k: "maxAllowedPacket", label: "Max allowed packet (bytes)", page: "advanced", type: "text", placeholder: "64 MB — 0 asks the server" },
  ],
  clickhouse: [
    { k: "secure", label: "Use TLS (secure)", page: "tls", type: "bool", tip: "ClickHouse takes TLS on another port, usually 9440." },
    { k: "skip_verify", label: "Accept any certificate (skip_verify)", page: "tls", type: "bool" },
    { k: "compress", label: "Compression", page: "advanced", type: "select", options: [["", "None (default)"], ["lz4", "LZ4"], ["zstd", "ZSTD"]] },
    { k: "dial_timeout", label: "Connect timeout", page: "advanced", type: "text", placeholder: "15s" },
    { k: "read_timeout", label: "Read timeout", page: "advanced", type: "text", placeholder: "e.g. 5m" },
    { k: "max_execution_time", label: "Max execution time (seconds)", page: "advanced", type: "text", placeholder: "the server's setting", tip: "Sent as a setting with every query." },
  ],
  mongodb: [
    { k: "authSource", label: "Authentication database", page: "auth", type: "text", placeholder: "admin", tip: "The database the user is defined in (authSource) — $external for X.509, LDAP and AWS." },
    { k: "tls", label: "TLS / SSL", page: "tls", type: "select", options: [["", "Default (on for Atlas / SRV, off otherwise)"], ["true", "On"], ["false", "Off"]] },
    { k: "tlsCAFile", label: "CA file (optional)", page: "tls", type: "file", tip: "PEM; the system's CAs when empty." },
    { k: "tlsCertificateKeyFile", label: "Client certificate and key (optional)", page: "tls", type: "file", tip: "One PEM file with both — needed to sign in with X.509." },
    { k: "tlsAllowInvalidHostnames", label: "Allow invalid host names", page: "tls", type: "bool" },
    { k: "tlsAllowInvalidCertificates", label: "Allow invalid certificates", page: "tls", type: "bool" },
    { k: "tlsInsecure", label: "Skip all certificate checks (tlsInsecure)", page: "tls", type: "bool", tip: "Not together with the two options above." },
    { k: "readPreference", label: "Read preference", page: "advanced", type: "select", options: [["", "primary (default)"], ...same("primaryPreferred", "secondary", "secondaryPreferred", "nearest")] },
    { k: "appName", label: "App name", page: "advanced", type: "text", placeholder: "Melaio" },
    { k: "connectTimeoutMS", label: "Connect timeout (ms)", page: "advanced", type: "text", placeholder: "30000" },
    { k: "serverSelectionTimeoutMS", label: "Server selection timeout (ms)", page: "advanced", type: "text", placeholder: "15000" },
    { k: "maxPoolSize", label: "Max pool size", page: "advanced", type: "text", placeholder: "100" },
    { k: "compressors", label: "Compression", page: "advanced", type: "select", options: [["", "None (default)"], ...same("zstd", "snappy", "zlib")] },
    { k: "w", label: "Write concern (w)", page: "advanced", type: "text", placeholder: "majority" },
    { k: "retryWrites", label: "Don't retry writes", page: "advanced", type: "bool", on: "false" },
    { k: "retryReads", label: "Don't retry reads", page: "advanced", type: "bool", on: "false" },
  ],
  sqlite: [
    { k: "mode", label: "Open", page: "advanced", type: "select", options: [["", "Read and write (default)"], ["ro", "Read only"]] },
    { k: "_journal_mode", label: "Journal mode", page: "advanced", type: "select", options: [["", "Default"], ...same("WAL", "DELETE", "TRUNCATE", "PERSIST", "MEMORY", "OFF")] },
    { k: "_foreign_keys", label: "Foreign keys", page: "advanced", type: "select", options: [["", "Default"], ["1", "Enforced"], ["0", "Off"]] },
    { k: "_synchronous", label: "Synchronous", page: "advanced", type: "select", options: [["", "Default"], ...same("OFF", "NORMAL", "FULL", "EXTRA")] },
    { k: "_busy_timeout", label: "Busy timeout (ms)", page: "advanced", type: "text", placeholder: "5000" },
    { k: "immutable", label: "Immutable — the file never changes (no locking)", page: "advanced", type: "bool", on: "1" },
  ],
  redis: [
    { k: "tls", label: "Use TLS (rediss://)", page: "tls", type: "bool", tip: "Managed services (ElastiCache in transit, Upstash, Redis Cloud) usually want it." },
    { k: "insecure", label: "Accept any certificate (insecure)", page: "tls", type: "bool" },
    { k: "servername", label: "Server name (SNI)", page: "tls", type: "text", placeholder: "the host", tip: "The name the server's certificate is for, when it isn't the host." },
  ],
  elasticsearch: [
    { k: "tls", label: "Use TLS (https)", page: "tls", type: "bool", tip: "Elasticsearch 8 turns it on by default; Elastic Cloud always has it." },
    { k: "insecure", label: "Accept any certificate (insecure)", page: "tls", type: "bool", tip: "A self-signed certificate, as a fresh Elasticsearch 8 makes." },
    { k: "ca", label: "CA certificate (optional)", page: "tls", type: "file", tip: "PEM — e.g. config/certs/http_ca.crt of an Elasticsearch 8 node." },
    { k: "servername", label: "Server name (optional)", page: "tls", type: "text", placeholder: "the host", tip: "The name the certificate is for, and the Host the requests ask for, when it isn't the host (a proxy)." },
    { k: "prefix", label: "Path prefix (optional)", page: "advanced", type: "text", placeholder: "/", tip: "When a proxy serves the API under a path, e.g. /elasticsearch." },
  ],
  s3: [], // its endpoint, region, path-style and sign-in have fields of their own (General, Authentication)
};
const MONGO_AUTH: [string, string][] = [["none", "None"], ["", "Username / password (default SCRAM)"], ...same("SCRAM-SHA-256", "SCRAM-SHA-1"), ["MONGODB-X509", "X.509 certificate"], ["PLAIN", "LDAP (PLAIN)"], ["MONGODB-AWS", "AWS IAM"]];
const EXTERNAL_AUTH = ["MONGODB-X509", "PLAIN", "MONGODB-AWS"];
type MongoKind = "single" | "set" | "srv";
const mongoKind = (x: Partial<VaultEntry>): MongoKind => (new URLSearchParams(x.params ?? "").get("srv") === "true" ? "srv" : (x.host ?? "").includes(",") ? "set" : "single");
const mongoAuth = (x: Partial<VaultEntry>) => new URLSearchParams(x.params ?? "").get("authMechanism") ?? (x.user ? "" : "none");
/** How an S3 connection signs in (its params' auth; "" = an access key and its secret, the secret and a session token in the Keychain). */
const S3_AUTH: [string, string][] = [["", "Access key and secret (+ session token)"], ["profile", "AWS profile (~/.aws/config)"], ["sso", "SSO (an SSO profile)"], ["assume", "Assume role"], ["default", "Default chain of this machine"]];
/** What an assumed role is asked for with (its params' source). */
const S3_SOURCE = S3_AUTH.filter(([v]) => v !== "assume");
/** The sign-in whose fields an S3 connection shows: an assumed role's source, else its own. */
const s3Base = (q: URLSearchParams) => (q.get("auth") === "assume" ? q.get("source") ?? "" : q.get("auth") ?? "");

/** A product's badge: the engine's own icon, else its initials on its color. */
function ProductIcon({ p }: { p: DBProduct }) {
  return p.driver && (p.id === p.driver || dbIconUrl(p.id)) ? <DriverIcon driver={p.driver} product={p.id} big />
    : dbIconUrl(p.id) ? <span className="dbx-drv logo big"><img src={dbIconUrl(p.id)} alt="" aria-hidden="true" draggable={false} /></span>
    : <span className="dbx-drv big dbx-mono" style={{ background: p.color }}>{p.mono}</span>;
}

type PickCat = DBCategory | "all" | "broker";
type BrokerKind = (typeof BROKERS)[number];

/** New connection, first step: the databases by category (a count each), and the message brokers when onBroker is given, searchable. */
function EnginePicker({ current, onPick, onBroker, onClose }: { current?: string; onPick(p: DBProduct): void; /** A broker picked: its own editor takes over. */ onBroker?(b: BrokerKind): void; onClose(): void }) {
  const [cat, setCat] = useState<PickCat>("all");
  const [q, setQ] = useState("");
  const needle = q.trim().toLowerCase();
  const matches = (p: DBProduct) => !needle || `${p.label} ${p.blurb} ${p.id}`.toLowerCase().includes(needle);
  const inCat = (p: DBProduct, c: PickCat) => c === "all" || (c !== "broker" && p.cats.includes(c));
  const brokers = onBroker ? BROKERS.filter((b) => b.ready && (!needle || `${b.label} ${b.blurb} ${b.v}`.toLowerCase().includes(needle))) : [];
  const shown = DB_PRODUCTS.filter((p) => inCat(p, cat) && matches(p));
  const shownBrokers = cat === "all" || cat === "broker" ? brokers : [];
  const count = (c: PickCat) => DB_PRODUCTS.filter((p) => inCat(p, c) && matches(p)).length + (c === "all" || c === "broker" ? brokers.length : 0);
  const cats: { id: PickCat; label: string }[] = [{ id: "all", label: "All" }, ...DB_CATEGORIES, ...(onBroker ? [{ id: "broker" as const, label: "Message brokers" }] : [])];
  return (
    <Dialog wide plain className="dbx-picker-dlg" title="New connection" sub={onBroker ? "Pick the database or message broker — the next step asks only what it needs, with its usual settings filled in." : "Pick the database — the next step asks only what it needs, with its usual settings filled in."} onClose={onClose}
      foot={<button type="button" className="btn" onClick={onClose}>Cancel</button>}>
      <div className="dbx-picker">
        <nav className="dbx-picker-cats">
          {cats.map((c) => (
            <button type="button" key={c.id} className={cat === c.id ? "on" : ""} onClick={() => setCat(c.id)}><span>{c.label}</span><span className="dbx-n">{count(c.id)}</span></button>
          ))}
        </nav>
        <div className="dbx-picker-main">
          <input className="input" autoFocus value={q} placeholder={onBroker ? "Search — Postgres, Supabase, Redis, Kafka…" : "Search — Postgres, Supabase, Redis, Atlas…"} spellCheck={false} onChange={(x) => setQ(x.target.value)} />
          <div className="dbx-picks">
            {shown.map((p) => (
              <button type="button" key={p.id} className={"dbx-pick" + (current === p.id ? " on" : "")} title={p.label} onClick={() => onPick(p)}>
                <ProductIcon p={p} />
                <span className="dbx-pick-t"><b>{p.label}</b><span className="faint">{p.blurb}</span></span>
              </button>
            ))}
            {shownBrokers.map((b) => (
              <button type="button" key={"broker-" + b.v} className="dbx-pick" title={b.label} onClick={() => onBroker?.(b)}>
                <BrokerBadge d={b.v} />
                <span className="dbx-pick-t"><b>{b.label}</b><span className="faint">{b.blurb}</span></span>
              </button>
            ))}
            {!shown.length && !shownBrokers.length && <div className="faint">Nothing matches “{q.trim()}”.</div>}
          </div>
        </div>
      </div>
    </Dialog>
  );
}

export function ConnEditor({ draft, onClose, connectOnSave = true }: { draft: Partial<VaultEntry>; onClose(): void; /** Connect after saving (the Database screen); Administration passes false. */ connectOnSave?: boolean }) {
  const hosts = byKind(useVault((v) => v.list), "ssh");
  const addrCls = useDB((d) => d.config.hideAddr) ? "input mono dbx-addr-hidden" : "input mono";
  const [e, setE] = useState<Partial<VaultEntry>>({ ...draft, kind: "db" });
  const [picking, setPicking] = useState(!draft.id && !draft.driver); // a new connection starts with its type
  const [mode, setMode] = useState<"uri" | "manual">("manual");
  const [page, setPage] = useState<ConnPage>("general");
  const [mKind, setMKind] = useState(() => mongoKind(draft));
  const [mAuth, setMAuth] = useState(() => mongoAuth(draft));
  const [pw, setPw] = useState<string>();
  const [tok, setTok] = useState<string>(); // S3: the session token, kept in the Keychain as the passphrase
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [test, setTest] = useState<{ ok?: string; err?: string; busy?: boolean }>();
  const [dbs, setDbs] = useState<string[]>([]); // the server's databases, from the last test
  const [uri, setUri] = useState("");
  const [uriNote, setUriNote] = useState<{ ok?: string; err?: string }>();
  const madeFolders = useDB((d) => d.folders);
  const vaultList = useVault((v) => v.list);
  const folderNames = [...new Set([...madeFolders, ...dbConns(vaultList).map((x) => x.folder ?? "").filter(Boolean)])].sort((a, b) => a.localeCompare(b));
  const set = (p: Partial<VaultEntry>) => { setE((x) => ({ ...x, ...p })); setTest(undefined); };
  /** Sets (or, empty, drops) connection parameters: the options of the Authentication, TLS and Advanced pages live there. */
  const setP = (ps: Record<string, string | undefined>) => {
    setE((x) => {
      const q = new URLSearchParams(x.params ?? "");
      for (const [k, v] of Object.entries(ps)) { if (v) q.set(k, v); else q.delete(k); }
      return { ...x, params: q.toString() || undefined };
    });
    setTest(undefined);
  };
  const params = new URLSearchParams(e.params ?? "");
  const pv = (k: string) => params.get(k) ?? "";
  const drv = driverOf(e.driver);
  const lite = e.driver === "sqlite", mongo = e.driver === "mongodb", s3 = e.driver === "s3";
  const choose = (v: DBDriver) => {
    // Another type: what was typed for the last one doesn't fit it. An S3 endpoint starts empty (AWS) and isn't another engine's host.
    const host = (x: Partial<VaultEntry>) => v === "sqlite" ? undefined : v === "s3" ? (x.driver === v ? x.host : undefined) : (x.driver === "s3" ? undefined : x.host) || "localhost";
    setE((x) => ({ ...x, driver: v, params: x.driver === v ? x.params : undefined, database: x.driver === v ? x.database : undefined, port: x.driver === v ? x.port : undefined, host: host(x) }));
    setMKind("single"); setMAuth("none"); setPage("general"); setMode("manual"); setTest(undefined); setPicking(false);
  };
  /** A product picked: its engine, then what it usually needs (port, TLS, user, database); a cloud's host starts empty, its example as the placeholder. */
  const chooseProduct = (p: DBProduct) => {
    if (!p.driver) return;
    choose(p.driver);
    set({
      flavor: p.id === p.driver ? undefined : p.id,
      port: p.port && p.port !== driverOf(p.driver).port ? p.port : undefined,
      ...(p.user ? { user: p.user } : {}),
      ...(p.database ? { database: p.database } : {}),
      ...(p.host ? { host: "" } : {}),
    });
    if (p.params) setP(p.params);
  };
  const prod = productOf(e);
  /** The URI tab starts from the fields (without the password) and fills them in as the string is edited. */
  const toURI = () => { setUri(connURI(entry())); setUriNote(undefined); setMode("uri"); };
  const fromURI = (text: string) => {
    setUri(text);
    if (!text.trim()) { setUriNote(undefined); return; }
    try {
      const { entry: p, password } = parseConnString(text);
      const fields = { host: undefined, port: undefined, user: undefined, database: undefined, params: undefined, ...p };
      const next = { ...e, ...fields };
      set(fields);
      if (password !== undefined) setPw(password);
      setMKind(mongoKind(next)); setMAuth(mongoAuth(next));
      const guessed = productOfHost(next.host ?? "", next.driver);
      if (guessed) set({ flavor: guessed });
      const label = (guessed && DB_PRODUCTS.find((p) => p.id === guessed)?.label) || driverOf(next.driver).label;
      setUriNote({ ok: `${label} · ${connLabel(next as VaultEntry)}${password !== undefined ? " · password included" : ""}` });
    } catch (x) { setUriNote({ err: x instanceof Error ? x.message : String(x) }); }
  };
  const pickKind = (k: MongoKind) => {
    setMKind(k);
    setP({ srv: k === "srv" ? "true" : undefined, ...(k !== "single" ? { directConnection: undefined } : {}) });
    if (k !== "single") set({ port: undefined }); // each host carries its own, or DNS gives them
  };
  const pickAuth = (v: string) => {
    setMAuth(v);
    if (v === "none") {
      set({ user: undefined });
      setP({ authMechanism: undefined, authSource: undefined });
      setPw(draft.hasPassword ? "" : undefined);
      return;
    }
    setP({ authMechanism: v || undefined, ...(EXTERNAL_AUTH.includes(v) ? { authSource: "$external" } : pv("authSource") === "$external" ? { authSource: undefined } : {}) });
    if (v === "MONGODB-X509") setPw(draft.hasPassword ? "" : undefined); // the certificate signs in
  };
  /** Another S3 sign-in (k: auth) or an assumed role's source: the role's fields go with assume role, the keys and the profile with the sign-ins that don't use them. */
  const pickS3 = (k: "auth" | "source", v: string) => {
    const next = new URLSearchParams(e.params ?? "");
    if (v) next.set(k, v); else next.delete(k);
    const assume = next.get("auth") === "assume";
    if (!assume) next.delete("source");
    const base = s3Base(next);
    setP({ [k]: v || undefined, ...(assume ? {} : { roleArn: undefined, externalId: undefined, sessionName: undefined, source: undefined }), ...(base === "profile" || base === "sso" ? {} : { profile: undefined }) });
    if (base !== "") { set({ user: undefined }); setPw(draft.hasPassword ? "" : undefined); setTok(draft.hasPassphrase ? "" : undefined); }
  };
  const entry = () => ({ ...e, kind: "db" as const, port: e.port || undefined });
  const change = () => ({ ...(pw !== undefined ? { password: pw } : {}), ...(tok !== undefined ? { passphrase: tok } : {}) });
  const runTest = async () => {
    setTest({ busy: true });
    try {
      const i = await api.dbTest({ entry: entry(), change: change() });
      setDbs(i.databases ?? []);
      const n = i.databases?.length ?? 0;
      setTest({ ok: s3 // where it connected, the region, the buckets
        ? `${i.version}${i.database ? " · " + i.database : ""}${i.via ? " · through " + i.via : ""} · ${n} bucket${n === 1 ? "" : "s"}`
        : `${drv.label} ${i.version}${i.database ? " · " + (e.driver === "redis" ? "db" : e.driver === "elasticsearch" ? "cluster " : "") + i.database : ""}${i.via ? " · through " + i.via : ""}${n ? ` · ${n} database${n === 1 ? "" : "s"} on the server` : ""}` });
    } catch (x) { setTest({ err: errMsg(x) }); }
  };
  const save = async () => {
    setBusy(true); setErr(undefined);
    try {
      // Only a change to where or how it connects reconnects (a new name or folder doesn't).
      const moved = pw !== undefined || tok !== undefined || (["driver", "host", "port", "user", "database", "params", "tunnelId"] as const).some((k) => String(draft[k] ?? "") !== String(entry()[k] ?? ""));
      const s = await useVault.getState().save(entry(), change());
      const D = useDB.getState();
      if (draft.id && moved) await D.disconnect(s.id); // the next use connects as saved
      useApp.getState().notify(`${draft.id ? "Saved" : "Added"} ${s.name}`);
      onClose();
      if (connectOnSave) void D.connect(s.id);
    } catch (x) { setErr(errMsg(x)); } finally { setBusy(false); }
  };
  const pick = async () => { const p = await api.dbPickFile().catch(() => ""); if (p) set({ database: p, name: e.name || p.split("/").pop() }); };

  // A new connection may be a broker: its own editor takes over, the broker already picked.
  const toBroker = draft.id ? undefined : (b: BrokerKind) => {
    onClose();
    useBrokers.getState().edit({ kind: "broker", driver: asDriver(b.v), host: "localhost", folder: draft.folder });
  };
  if (picking) return <EnginePicker current={prod?.id} onPick={chooseProduct} onBroker={toBroker} onClose={onClose} />;

  // The SSH tunnel is chosen from the desktop app's SSH hosts; this web product keeps no such vault.
  const allPages: [ConnPage, string][] = lite
    ? [["general", "General"], ["advanced", "Advanced"]]
    : s3 ? [["general", "General"], ["auth", "Authentication"], ["ssh", "SSH tunnel"], ["advanced", "Advanced"]] // TLS: the endpoint's http or https
    : [["general", "General"], ["auth", "Authentication"], ["tls", "TLS / SSL"], ["ssh", "SSH tunnel"], ["advanced", "Advanced"]];
  const pages = allPages.filter(([p]) => !(isWebRuntime() && p === "ssh"));
  const pg = pages.some(([p]) => p === page) ? page : "general";
  const optField = (o: ConnOpt) => o.type === "bool" ? (
    <label key={o.k} className="dbx-check"><input type="checkbox" checked={pv(o.k) === (o.on ?? "true")} onChange={(x) => setP({ [o.k]: x.target.checked ? o.on ?? "true" : undefined })} /><span>{o.label}</span>{o.tip && <Tip text={o.tip} />}</label>
  ) : (
    <label key={o.k} className="f"><span className="vault-lbl">{o.label}{o.tip && <Tip text={o.tip} />}</span>
      {o.type === "select" ? (
        <Select value={pv(o.k)} onChange={(v) => setP({ [o.k]: v || undefined })} options={o.options!.map(([v, l]) => ({ value: v, label: l }))} />
      ) : o.type === "file" ? (
        <div className="dbx-row">
          <input className="input mono grow" value={pv(o.k)} placeholder={isWebRuntime() ? "the file's path on the server" : o.placeholder ?? "/path/to/file.pem"} spellCheck={false} onChange={(x) => setP({ [o.k]: x.target.value || undefined })} />
          {!isWebRuntime() && <button type="button" className="btn sm" onClick={() => void api.dbPickFile().then((p) => { if (p) setP({ [o.k]: p }); }, () => undefined)}>Choose…</button>}
        </div>
      ) : <input className="input mono" value={pv(o.k)} placeholder={o.placeholder} spellCheck={false} onChange={(x) => setP({ [o.k]: x.target.value || undefined })} />}
    </label>
  );
  const opts = (p: ConnOpt["page"]) => CONN_OPTS[drv.v].filter((o) => o.page === p).map(optField);
  const userField = (label = "User") => <label className="f"><span className="vault-lbl">{label}</span><input className="input mono" value={e.user ?? ""} spellCheck={false} autoComplete="off" onChange={(x) => set({ user: x.target.value || undefined })} /></label>;
  const pwField = (label = "Password") => <SecretInput label={label} has={draft.hasPassword} value={pw} onChange={(v) => { setPw(v); setTest(undefined); }} reveal={draft.id && !isWebRuntime() ? { id: draft.id, field: "password" } : undefined} />;
  return (
    <Dialog title={draft.id ? `Edit ${draft.name}${prod && prod.id !== e.driver ? ` · ${prod.label}` : ""}` : `New ${prod?.label ?? drv.label} connection`} onClose={onClose} onSubmit={() => void save()}
      sub={<>
        {!draft.id && <button type="button" className="btn ghost xs" onClick={() => setPicking(true)}>← Another type of database</button>}
        {prod?.tip && <div className="hint" style={{ marginTop: 4 }}>{prod.tip}</div>}
      </>}
      foot={<>
        {draft.id && <DeleteButton what={draft.name ?? "this connection"} note="its password goes too" onDelete={() => { void useDB.getState().disconnect(draft.id!); void useVault.getState().remove(draft.id!); onClose(); }} />}
        <button type="button" className="btn" disabled={test?.busy} onClick={() => void runTest()}>{test?.busy ? "Testing…" : "Test connection"}</button>
        <button type="button" className="btn" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn primary" disabled={busy || (mode === "uri" && !!uriNote?.err)}>{busy ? "Saving…" : "Save"}</button>
      </>}>
      <div className="dbx-row">
        <label className="f grow"><span className="vault-lbl">Name</span><input className="input" autoFocus value={e.name ?? ""} placeholder={lite ? "local.sqlite" : "Staging database"} onChange={(x) => set({ name: x.target.value })} /></label>
        <label className="f grow"><span className="vault-lbl">Folder (optional)</span><input className="input" list="dbx-folders" value={e.folder ?? ""} placeholder="No folder — or type a new one" onChange={(x) => set({ folder: x.target.value || undefined })} />
          <datalist id="dbx-folders">{folderNames.map((f) => <option key={f} value={f} />)}</datalist>
        </label>
      </div>
      {!s3 && <div className="f"><Seg value={mode} onChange={(m) => (m === "uri" ? toURI() : setMode("manual"))} options={[{ v: "uri", label: "URI", title: "The whole connection as one string" }, { v: "manual", label: "Manual", title: "Field by field" }]} /></div>}
      {mode === "uri" && !s3 ? <>
        <label className="f"><span className="vault-lbl">Connection string<Tip text="A URI (postgres://, mysql://, mongodb://, mongodb+srv://, clickhouse://, redis://, rediss://, sqlite://, or http(s):// for Elasticsearch) or a DSN (user:pass@tcp(host:3306)/db, host=… dbname=…). The fields on the Manual tab follow it as you type." /></span>
          <textarea className="input mono dbx-uri" value={uri} spellCheck={false} autoComplete="off" placeholder={URI_EXAMPLE[drv.v]} onChange={(x) => fromURI(x.target.value)} />
          {uriNote?.ok && <span className="hint">{uriNote.ok}</span>}
        </label>
        {uriNote?.err && <ErrLine err={uriNote.err} />}
        <div className="hint">The password isn't shown here: it stays in the Keychain — type it in the string to change it. Authentication, TLS and the other options are the string's parameters; the SSH tunnel is on the Manual tab.</div>
      </> : <>
        <div className="dbx-ctabs">
          {pages.map(([p, l]) => <button type="button" key={p} className={"dbx-ctab" + (p === pg ? " on" : "")} onClick={() => setPage(p)}>{l}</button>)}
        </div>
        {pg === "general" && (lite ? (
          <label className="f"><span className="vault-lbl">Database file</span>
            <div className="dbx-row"><input className="input mono grow" value={e.database ?? ""} placeholder={isWebRuntime() ? "the file's path on the server — /data/app.sqlite" : "/Users/you/data/app.sqlite"} spellCheck={false} onChange={(x) => set({ database: x.target.value })} />{!isWebRuntime() && <button type="button" className="btn sm" onClick={() => void pick()}>Choose…</button>}</div>
          </label>
        ) : s3 ? <>
          <label className="f"><span className="vault-lbl">Endpoint (optional)<Tip text="Empty: AWS S3 (s3.<region>.amazonaws.com). Another service: its URL or host — http://localhost:9000 for a local MinIO, https://<account>.r2.cloudflarestorage.com for R2." /></span>
            <input className={addrCls} value={e.host ?? ""} placeholder={prod?.host ?? "empty — AWS S3"} spellCheck={false} onChange={(x) => set({ host: x.target.value || undefined })} />
          </label>
          <label className="f"><span className="vault-lbl">Region<Tip text="Where the buckets are: us-east-1, eu-west-1… MinIO takes any (us-east-1 by default); R2 wants auto." /></span>
            <input className="input mono" value={pv("region")} placeholder="us-east-1" spellCheck={false} onChange={(x) => setP({ region: x.target.value.trim() || undefined })} />
          </label>
          <label className="dbx-check"><input type="checkbox" checked={pv("pathStyle") === "true"} onChange={(x) => setP({ pathStyle: x.target.checked ? "true" : undefined })} /><span>Path-style addressing</span><Tip text="endpoint/bucket/key instead of bucket.endpoint/key — MinIO and most self-hosted services need it." /></label>
          <label className="f"><span className="vault-lbl">Buckets (optional)<Tip text="Comma-separated. When set, the browser shows these buckets instead of listing them all (ListBuckets), and Test connection checks each one — for a key allowed into some buckets but not to list every bucket. What the key may do in them is still up to its IAM policy." /></span>
            <input className="input mono" value={pv("buckets")} placeholder="empty — list every bucket (ListBuckets)" spellCheck={false} onChange={(x) => setP({ buckets: x.target.value.replace(/\s+/g, "") || undefined })} />
          </label>
        </> : <>
          {mongo && <div className="f"><span className="vault-lbl">Connect to</span><Seg value={mKind} onChange={pickKind} options={[{ v: "single", label: "One server" }, { v: "set", label: "Replica set" }, { v: "srv", label: "Atlas / SRV" }]} /></div>}
          {mongo && mKind !== "single" ? (
            <label className="f"><span className="vault-lbl">{mKind === "srv" ? "SRV host" : "Hosts"}<Tip text={mKind === "srv" ? "The cluster's name, as in mongodb+srv://… — the servers and their ports come from DNS." : "Every member as host:port, comma-separated."} /></span>
              <input className={addrCls} value={e.host ?? ""} placeholder={mKind === "srv" ? "cluster0.abcde.mongodb.net" : "db1:27017,db2:27017,db3:27017"} spellCheck={false} onChange={(x) => set({ host: x.target.value })} />
            </label>
          ) : (
            <div className="dbx-row">
              <label className="f grow"><span className="vault-lbl">Host</span><input className={addrCls} value={e.host ?? ""} placeholder={prod?.host ?? "localhost"} spellCheck={false} onChange={(x) => set({ host: x.target.value })} /></label>
              <label className="f dbx-port"><span className="vault-lbl">Port</span><input className={addrCls} inputMode="numeric" value={e.port ?? ""} placeholder={String(drv.port)} onChange={(x) => set({ port: Number(x.target.value.replace(/\D/g, "")) || undefined })} /></label>
            </div>
          )}
          {mongo && mKind === "set" && <label className="f"><span className="vault-lbl">Replica set name (optional)</span><input className="input mono" value={pv("replicaSet")} placeholder="rs0" spellCheck={false} onChange={(x) => setP({ replicaSet: x.target.value || undefined })} /></label>}
          {mongo && mKind === "single" && <label className="dbx-check"><input type="checkbox" checked={pv("directConnection") === "true"} onChange={(x) => setP({ directConnection: x.target.checked ? "true" : undefined })} /><span>Direct connection</span><Tip text="Talks to this server only, even when it's a member of a replica set (instead of the primary the set points to)." /></label>}
          {e.driver !== "elasticsearch" && <label className="f"><span className="vault-lbl">{mongo ? "Default database (optional)" : e.driver === "redis" ? "Database index (optional)" : "Database (optional)"}<Tip text={e.driver === "redis" ? "Redis numbers its databases 0, 1, 2… (16 unless the server says otherwise). The connection starts in this one; the Browser switches between them." : dbs.length ? `Pick one of the ${dbs.length} databases on the server, or leave empty.` : e.driver === "postgres" ? "Test connection to list the server's databases." : "Leave empty to see every database the user can."} /></span><input className="input mono" list="dbx-dbs" value={e.database ?? ""} placeholder={e.driver === "postgres" ? "postgres" : mongo ? "test" : e.driver === "redis" ? "0" : "every database the user can see"} spellCheck={false} onChange={(x) => set({ database: x.target.value })} />
            <datalist id="dbx-dbs">{dbs.map((d) => <option key={d} value={d} />)}</datalist>
          </label>}
          {(e.driver === "postgres" || e.driver === "mysql" || e.driver === "clickhouse") && <label className="dbx-check"><input type="checkbox" role="switch" checked={!!e.showSystem} onChange={(x) => set({ showSystem: x.target.checked || undefined })} /><span>Show system schemas</span><Tip text="The tree also lists the server's own catalog, such as information_schema, read only, for everyone who uses this connection." /></label>}
        </>)}
        {pg === "auth" && (mongo ? <>
          <label className="f"><span className="vault-lbl">Authentication</span>
            <Select value={mAuth} onChange={pickAuth} options={MONGO_AUTH.map(([v, l]) => ({ value: v, label: l }))} />
          </label>
          {mAuth !== "none" && <>
            {userField(mAuth === "MONGODB-AWS" ? "Access key ID (optional)" : mAuth === "MONGODB-X509" ? "User (optional — the certificate's subject)" : "Username")}
            {mAuth !== "MONGODB-X509" && pwField(mAuth === "MONGODB-AWS" ? "Secret access key (optional)" : "Password")}
            {opts("auth")}
            {mAuth === "MONGODB-X509" && <div className="hint">X.509 signs in with the client certificate: set it on the TLS / SSL page.</div>}
            {mAuth === "MONGODB-AWS" && <div className="hint">Without keys, the AWS credentials of Melaio's environment are used.</div>}
          </>}
        </> : s3 ? <>
          <label className="f"><span className="vault-lbl">Authentication</span>
            <Select id="dbx-s3-auth" value={pv("auth")} onChange={(v) => pickS3("auth", v)} options={S3_AUTH.map(([v, l]) => ({ value: v, label: l }))} />
          </label>
          {pv("auth") === "assume" && <>
            <label className="f"><span className="vault-lbl">Role ARN</span><input className="input mono" value={pv("roleArn")} placeholder="arn:aws:iam::123456789012:role/reader" spellCheck={false} onChange={(x) => setP({ roleArn: x.target.value.trim() || undefined })} /></label>
            <div className="dbx-row">
              <label className="f grow"><span className="vault-lbl">External ID (optional)<Tip text="When the role's trust policy asks for one (sts:ExternalId)." /></span><input className="input mono" value={pv("externalId")} spellCheck={false} onChange={(x) => setP({ externalId: x.target.value.trim() || undefined })} /></label>
              <label className="f grow"><span className="vault-lbl">Session name (optional)</span><input className="input mono" value={pv("sessionName")} placeholder="melaio" spellCheck={false} onChange={(x) => setP({ sessionName: x.target.value.trim() || undefined })} /></label>
            </div>
            <label className="f"><span className="vault-lbl">Signs in to assume it with</span>
              <Select id="dbx-s3-source" value={pv("source")} onChange={(v) => pickS3("source", v)} options={S3_SOURCE.map(([v, l]) => ({ value: v, label: l }))} />
            </label>
          </>}
          {s3Base(params) === "" && <>
            {userField("Access key ID")}
            {pwField("Secret access key")}
            {!isWebRuntime() && <SecretInput label="Session token (optional)" has={draft.hasPassphrase} value={tok} onChange={(v) => { setTok(v); setTest(undefined); }} reveal={draft.id ? { id: draft.id, field: "passphrase" } : undefined} />}
          </>}
          {(s3Base(params) === "profile" || s3Base(params) === "sso") && (
            <label className="f"><span className="vault-lbl">{s3Base(params) === "sso" ? "SSO profile" : "AWS profile"}<Tip text={s3Base(params) === "sso" ? "A profile of ~/.aws/config with sso_session (or sso_start_url) and its account and role." : "A profile of ~/.aws/credentials or ~/.aws/config."} /></span>
              <input className="input mono" value={pv("profile")} placeholder={s3Base(params) === "sso" ? "my-sso-profile" : "default"} spellCheck={false} onChange={(x) => setP({ profile: x.target.value.trim() || undefined })} />
            </label>
          )}
          {s3Base(params) === "sso" && <div className="hint">The profile's SSO session must be signed in (aws sso login --profile …); Melaio uses its cached token and never shows it.</div>}
          {s3Base(params) === "default" && <div className="hint">The default credential chain of this machine: AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, then ~/.aws/credentials and config (AWS_PROFILE), then the instance's or the container's role.</div>}
        </> : e.driver === "elasticsearch" ? <>
          <label className="f"><span className="vault-lbl">Authentication</span>
            <Select value={pv("auth") === "apikey" ? "apikey" : ""} onChange={(v) => { setP({ auth: v || undefined }); if (v) set({ user: undefined }); }}
              options={[{ value: "", label: "Username and password (or none)" }, { value: "apikey", label: "API key" }]} />
          </label>
          {pv("auth") === "apikey"
            ? <>{pwField("API key")}<div className="hint">The encoded key Elasticsearch gives when it's made — sent as Authorization: ApiKey ….</div></>
            : <>{userField("Username (optional — elastic, or empty when security is off)")}{pwField()}</>}
        </> : <>{userField(e.driver === "redis" ? "Username (optional — a Redis 6 ACL user; empty: default)" : undefined)}{pwField()}{opts("auth")}</>)}
        {pg === "tls" && opts("tls")}
        {pg === "ssh" && (
          <label className="f"><span className="vault-lbl">Through an SSH host<Tip text={`Host and port are then as the SSH host sees them — localhost when the database runs on it. The SSH host signs in with its key or password from the Vault.${hosts.length ? "" : " Add SSH hosts in SSH › Hosts first."}`} /></span>
            <Select value={e.tunnelId ?? ""} onChange={(v) => set({ tunnelId: v || undefined })}
              options={[{ value: "", label: "No — connect directly" }, ...hosts.map((h) => ({ value: h.id, label: `${h.name} (${hostLabel(h)})` }))]} />
          </label>
        )}
        {pg === "advanced" && <>
          <div className="f"><span className="vault-lbl">Safety</span>
            {!isWebRuntime() && <label className="dbx-check"><input type="checkbox" checked={!!e.prod} onChange={(x) => set({ prod: x.target.checked || undefined })} /><span>Production</span><Tip text="Every change — a statement or command that writes, a grid save, a key or document edited, a request that isn't a read — asks first, each time." /></label>}
            <label className="dbx-check"><input type="checkbox" checked={!!e.readOnly} onChange={(x) => set({ readOnly: x.target.checked || undefined })} /><span>Read only</span><Tip text={e.driver === "redis" ? "Only commands that read run: SET, DEL, an edit in the Browser… are refused." : e.driver === "elasticsearch" ? "Only requests that read are sent: GET, HEAD, and POST to _search, _count and the like." : s3 ? "Only what reads runs: listing and downloading. Uploads, deletes, copies and metadata or tag changes are refused." : "Only what reads runs: an INSERT, UPDATE, DDL or a grid save is refused."} /></label>
            {!isWebRuntime() && <label className="f"><span className="vault-lbl">Time limit (seconds)<Tip text="A statement, command or request still running after this is stopped. A SQL query tab's session then closes, so an open transaction rolls back. Empty: no limit." /></span><input className="input mono" inputMode="numeric" value={e.timeoutSec ?? ""} placeholder="no limit" onChange={(x) => set({ timeoutSec: Number(x.target.value.replace(/\D/g, "")) || undefined })} /></label>}
          </div>
          {opts("advanced")}
          <label className="f"><span className="vault-lbl">All parameters<Tip text="Everything the other pages set, as name=value pairs joined by & — add any other parameter the driver takes." /></span><input className="input mono" value={e.params ?? ""} spellCheck={false} onChange={(x) => set({ params: x.target.value || undefined })}
            placeholder={e.driver === "postgres" ? "sslmode=require" : e.driver === "mysql" ? "tls=true&charset=utf8mb4" : mongo ? "authSource=admin&tls=true" : e.driver === "redis" ? "tls=true&insecure=true" : e.driver === "clickhouse" ? "secure=true" : e.driver === "elasticsearch" ? "tls=true&insecure=true" : s3 ? "region=eu-west-1&pathStyle=true" : "_journal_mode=WAL"} /></label>
        </>}
      </>}
      {test?.ok && <div className="dbx-ok"><Icon name="checkCircle" size={13} /><span>Connected — {test.ok}</span></div>}
      <ErrLine err={test?.err ?? err} />
      {test?.err && diagTarget(e, vaultList) && (
        <div className="bq-row">
          <button type="button" className="btn sm" title="Network diagnosis is only in the Melaio desktop app. The form stays as it is (type the password again)." onClick={() => { useDB.getState().edit({ ...entry() }); useApp.getState().notify("Network diagnosis is only in the Melaio desktop app — the form stays as it is."); }}>
            <Icon name="route" size={12} />Diagnose network{e.tunnelId ? " to the SSH host" : ""}
          </button>
        </div>
      )}
    </Dialog>
  );
}
