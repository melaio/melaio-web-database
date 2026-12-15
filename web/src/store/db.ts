// The Database tool (like Navicat): connections kept in the Vault (kind "db"),
// which ones are open and their schema trees, and the tabs on screen — a
// table (rows, structure, DDL) or a query (SQL run on the tab's own session;
// the tab's id is the session). The tabs, the SQL typed and the history of
// what ran stay across restarts.
import { create } from "zustand";
import { api, errMsg } from "../lib/ipc";
import type { DBColRule, DBDriver, DBHistoryEntry, DBInfo, DBSavedScript, DBSchema, DBSort, VaultEntry } from "../lib/types";
import { snippetsOf, type SqlSnippet, type SqlSuggest } from "../lib/sqltables";
import { chartFromSaved, chartToSaved, type ChartConfig } from "../lib/chart";
import { useApp, type View } from "./shell";
import { useVault } from "./conns";
import { brokerOf } from "./brokers";

export type DBView = Extract<View, { kind: "db" }>;

export const DRIVERS: { v: DBDriver; label: string; short: string; port: number }[] = [
  { v: "postgres", label: "PostgreSQL", short: "PG", port: 5432 },
  { v: "mysql", label: "MySQL / MariaDB", short: "MY", port: 3306 },
  { v: "clickhouse", label: "ClickHouse", short: "CH", port: 9000 },
  { v: "mongodb", label: "MongoDB", short: "MG", port: 27017 },
  { v: "redis", label: "Redis", short: "RD", port: 6379 },
  { v: "elasticsearch", label: "Elasticsearch", short: "ES", port: 9200 },
  { v: "s3", label: "S3", short: "S3", port: 0 },
  { v: "sqlite", label: "SQLite", short: "SL", port: 0 },
];
export const driverOf = (d?: DBDriver) => DRIVERS.find((x) => x.v === d) ?? DRIVERS[0];
/** Engines whose connection and databases open as a list on the right (with their sizes); their tree opens by its arrows. */
export const browses = (d?: DBDriver) => d === "postgres" || d === "mongodb";

/** The connections: vault entries of kind "db". */
export const dbConns = (list: VaultEntry[]) => list.filter((e) => e.kind === "db");

/** Where a connection points, for a row: "user@host:port/db", or the SQLite file. */
export function connLabel(e: VaultEntry): string {
  if (e.driver === "sqlite") return e.database ?? "";
  if (e.driver === "s3") { // its endpoint ("" = AWS) and region
    const region = new URLSearchParams(e.params ?? "").get("region");
    return `${e.host || "AWS S3"}${region ? " · " + region : ""}`;
  }
  const port = e.port && e.port !== driverOf(e.driver).port ? ":" + e.port : "";
  return `${e.user ? e.user + "@" : ""}${e.host || "localhost"}${port}${e.database ? "/" + e.database : ""}`;
}

/** "host:port" or "[::1]:port" → host and port (none when it isn't there). */
function splitHostPort(h: string): [string, number | undefined] {
  const m = /^\[([^\]]+)\](?::(\d+))?$/.exec(h) ?? /^([^:]*)(?::(\d+))?$/.exec(h);
  return m ? [m[1], m[2] ? Number(m[2]) : undefined] : [h, undefined];
}

/** A connection string as the connection's fields, the password apart (it goes to the Keychain): URIs (postgres://, mysql://,
 *  mongodb[+srv]://, clickhouse://, sqlite: / file:, with or without jdbc:), Go's MySQL DSN (user:pass@tcp(host:3306)/db) and
 *  PostgreSQL's key=value form. Throws when it can't read it. */
export function parseConnString(raw: string): { entry: Partial<VaultEntry>; password?: string } {
  const s = raw.trim().replace(/^jdbc:/i, "");
  if (!s) throw new Error("Paste a connection string first.");
  const dec = (x: string) => { try { return decodeURIComponent(x); } catch { return x; } };
  const opt = (x?: string | null) => x || undefined;
  // PostgreSQL key=value: host=db.local port=5432 user=app password='s e c' dbname=app sslmode=require
  if (!/^[a-z][\w+.-]*:/i.test(s) && /^\w+\s*=/.test(s)) {
    const kv: Record<string, string> = {};
    for (const m of s.matchAll(/(?<!\w)(\w+)\s*=\s*('(?:[^'\\]|\\.)*'|\S*)/g)) kv[m[1].toLowerCase()] = m[2].startsWith("'") ? m[2].slice(1, -1).replace(/\\(.)/g, "$1") : m[2];
    const { host, hostaddr, port, user, password, dbname, ...rest } = kv;
    return { entry: { driver: "postgres", host: opt(host || hostaddr), port: Number(port) || undefined, user: opt(user), database: opt(dbname), params: opt(new URLSearchParams(rest).toString()) }, password };
  }
  // Go's MySQL DSN: user:pass@tcp(host:3306)/db?parseTime=true
  const go = /^(?:([^:@]*)(?::(.*))?@)?tcp\(([^)]*)\)\/([^?]*)(?:\?(.*))?$/i.exec(s);
  if (go) {
    const [host, port] = splitHostPort(go[3]);
    return { entry: { driver: "mysql", host: opt(host), port, user: opt(go[1]), database: opt(go[4]), params: opt(go[5]) }, password: go[2] };
  }
  // An SQLite file: sqlite:///path, file:/path, or the path itself.
  if (/^(sqlite3?|file):/i.test(s) || (!s.includes("://") && (/^[/~]/.test(s) || /\.(sqlite3?|db3?|s3db)(\?|$)/i.test(s)))) {
    const q = s.indexOf("?");
    const path = (q < 0 ? s : s.slice(0, q)).replace(/^(?:sqlite3?|file):(?:\/\/)?/i, "");
    return { entry: { driver: "sqlite", database: dec(path), params: q < 0 ? undefined : opt(s.slice(q + 1)) } };
  }
  const m = /^([a-z][\w+.-]*):\/\/(?:([^@/?#]*)@)?([^/?#]*)(?:\/([^?#]*))?(?:\?([^#]*))?/i.exec(s);
  if (!m) throw new Error("Melaio can't read this connection string — expected a URI such as postgres://user@host:5432/db, or a DSN.");
  const scheme = m[1].toLowerCase();
  const driver: DBDriver | undefined = /^postgres(ql)?$/.test(scheme) ? "postgres" : /^(mysql|mariadb)$/.test(scheme) ? "mysql" : /^mongodb(\+srv)?$/.test(scheme) ? "mongodb" : /^(clickhouse|ch)$/.test(scheme) ? "clickhouse" : /^rediss?$/.test(scheme) ? "redis" : /^(elasticsearch|es|opensearch|https?)$/.test(scheme) ? "elasticsearch" : undefined;
  if (!driver) throw new Error(`Melaio doesn't connect with “${m[1]}://” — PostgreSQL, MySQL / MariaDB, MongoDB, ClickHouse (native protocol: port 9000, or 9440 with secure=true), Redis (redis://, rediss://), Elasticsearch (http://, https://, elasticsearch://) and SQLite strings work.`);
  const cut = m[2]?.indexOf(":") ?? -1;
  let user = m[2] ? dec(cut < 0 ? m[2] : m[2].slice(0, cut)) : undefined;
  let password = m[2] && cut >= 0 ? dec(m[2].slice(cut + 1)) : undefined;
  const params = new URLSearchParams(m[5] ?? "");
  let database = m[4] ? dec(m[4]) : undefined;
  // Fields some drivers take in the query (?host=, ?user=, ?database=…).
  const take = (...ks: string[]) => { for (const k of ks) { const v = params.get(k); if (v !== null) { params.delete(k); return v; } } return undefined; };
  user = user || take("user", "username");
  password = password ?? take("password");
  database = database || take("database", "dbname");
  let host = dec(m[3]) || take("host") || "", port: number | undefined;
  if (driver === "mongodb" && host.includes(",")) port = undefined; // a replica set: each host keeps its port
  else [host, port] = splitHostPort(host);
  port = port ?? (Number(take("port")) || undefined);
  if (scheme === "mongodb+srv") params.set("srv", "true");
  if (scheme === "rediss") params.set("tls", "true");
  if (scheme === "https") params.set("tls", "true");
  // Elasticsearch has no databases: a path is where a proxy serves the API.
  if (driver === "elasticsearch" && database) {
    let end = database.length;
    while (end > 0 && database[end - 1] === "/") end--;
    params.set("prefix", "/" + database.slice(0, end));
    database = undefined;
  }
  // MongoDB signs in against the database in the path unless authSource says otherwise.
  if (driver === "mongodb" && database && user && !params.has("authSource")) params.set("authSource", database);
  return { entry: { driver, host: opt(host), port, user: opt(user), database, params: opt(params.toString()) }, password };
}

/** The connection's fields as a URI that parseConnString reads back — without the password (it stays in the Keychain). */
export function connURI(e: Partial<VaultEntry>): string {
  const params = new URLSearchParams(e.params ?? "");
  const enc = encodeURIComponent;
  if (e.driver === "sqlite") { const q = params.toString(); return `sqlite://${e.database ?? ""}${q ? "?" + q : ""}`; }
  const drv = e.driver ?? "postgres";
  let scheme: string = drv;
  if (drv === "mongodb" && params.get("srv") === "true") { scheme = "mongodb+srv"; params.delete("srv"); }
  if (drv === "redis" && params.get("tls") === "true") { scheme = "rediss"; params.delete("tls"); }
  if (drv === "elasticsearch") { scheme = params.get("tls") === "true" ? "https" : "http"; params.delete("tls"); }
  let host = e.host || "localhost";
  const many = host.includes(",");
  if (!many && host.includes(":") && !host.startsWith("[")) host = `[${host}]`; // IPv6
  const port = e.port && !many && scheme !== "mongodb+srv" ? ":" + e.port : "";
  // MongoDB: the database in the path would become the one users sign in against; Melaio signs in against admin.
  if (drv === "mongodb" && e.user && e.database && !params.has("authSource")) params.set("authSource", "admin");
  let path = e.database ? enc(e.database) : "";
  if (drv === "elasticsearch") { path = (params.get("prefix") ?? "").replace(/^\/+/, ""); params.delete("prefix"); }
  const q = params.toString();
  return `${scheme}://${e.user ? enc(e.user) + "@" : ""}${host}${port}/${path}${q ? "?" + q : ""}`;
}

export interface DBTab {
  id: string;
  conn: string;
  /** overview: a connection's databases, or (database / schema set) one database's tables or collections; broker: a message broker connection (screens/Brokers.tsx) */
  kind: "table" | "query" | "diagram" | "overview" | "redis" | "es" | "s3" | "broker" | "monitor";
  title: string;
  /** PostgreSQL: the database on the server it works in (unset = the connection's own). */
  database?: string;
  schema?: string;
  table?: string;
  /** a table tab's page (MongoDB: data is Documents; aggregations, schema and indexes are its own, as Compass has them) */ page?: "data" | "structure" | "ddl" | "aggregations" | "schema" | "indexes" | "info";
  /** a MongoDB table tab's aggregation pipeline */ stages?: AggStage[];
  /** a query tab's SQL */ sql?: string;
  /** a query tab's schema (PostgreSQL) or database, picked above the editor; none: where the connection starts */ db?: string;
  /** a diagram tab's tables (none: all of the schema's) */ tables?: string[];
  /** a monitor tab's view (PostgreSQL: its sessions, locks, or a dashboard of its counters; ClickHouse: its queries, mutations, merges, storage, history or top queries) */ mon?: "sessions" | "locks" | "dashboard" | "queries" | "mutations" | "merges" | "storage" | "history" | "top";
  /** a table tab's columns hidden from the grid (none: what the column rules hide) */ hidden?: string[];
  /** a table tab's columns whose values are blurred until viewed (none: what the column rules blur) */ blurred?: string[];
  /** a table tab's columns pinned first, kept in view when the grid scrolls sideways */ pinned?: string[];
  /** columns a column rule pins, unpinned by hand in this tab */ unpinned?: string[];
  /** a query tab editing one of My scripts */ scriptId?: string;
  /** a query tab's result shown as a chart, and how (none: the table); its Script saves it (US-P3.2.1) */ chart?: ChartConfig;
  /** a table tab shown in the table's own column order (the column rules off) */ raw?: boolean;
  /** a MongoDB table tab shown as the grid (else its documents whole, as Compass shows them) */ grid?: boolean;
  /** a table tab's filter (WHERE, or MongoDB's filter document), as applied */ where?: string;
  /** a table tab's sort: the columns, in order */ sort?: DBSort[];
  /** a table tab's page size (none: 200) */ limit?: number;
  /** a query tab: the editor's share of the height, % (the rest is the results) */ split?: number;
  /** a Redis tab's page (its Workbench's commands are in sql) */ rpage?: RedisPage;
  /** a Redis tab's database (SELECT); none: the one the connection starts in */ rdb?: number;
  /** a Redis tab's keys as a list, or as a tree split on ":" */ rview?: "list" | "tree";
  /** an Elasticsearch tab's page (its Console's requests are in sql) */ epage?: ESPage;
  /** an Elasticsearch tab's index picked on Indices */ eindex?: string;
  /** an S3 tab's open bucket (none: the bucket list) */ sbucket?: string;
  /** an S3 tab's prefix inside the bucket */ sprefix?: string;
  /** the split view's side its tab is on (none: the left one, or the only one) */ side?: "right";
}

/** A stage of a MongoDB tab's aggregation pipeline: its operator ($match…), its body as mongosh writes it; off: left out when it runs. */
export interface AggStage { op: string; body: string; off?: boolean }

/** A Redis tab's pages, as RedisInsight has them. */
export type RedisPage = "browser" | "workbench" | "analysis" | "pubsub";

/** An Elasticsearch tab's pages, as Kibana's tools have them. */
export type ESPage = "cluster" | "indices" | "shards" | "templates" | "snapshots" | "console";

/** A column rule: columns named like pattern (* matches anything) go first or last in the Data grid, or are hidden until picked. */
export type ColRule = DBColRule;

/** One of My scripts: a query saved with ⌘S, kept on the server (API-DB-SCRIPT-*). */
export type DBScript = DBSavedScript;
/** A query closed with SQL nobody saved: kept to reopen. */
export interface DBDraft { id: string; title: string; sql: string; conn: string; database?: string; scriptId?: string; at: number }

/** A run from a query tab or a grid's save (the history, kept in the app's database). */
export type DBRun = DBHistoryEntry;

/** connecting: step says what it is doing (signing in, listing databases, reading schemas). closed: disconnected by hand — its tabs wait for Connect. */
export type ConnState = { status: "connecting"; step?: string } | { status: "open"; info: DBInfo } | { status: "error"; error: string; /** the error itself, with its scope, for a message that names the right cause */ cause?: unknown } | { status: "closed" };

/** The split view: two groups of tabs side by side; left / right: the tab on screen on each side (the active one is one of them); ratio: the left's share of the width. */
export interface DBSplit { left: string; right: string; ratio?: number }
export type Side = "left" | "right";
export const sideOf = (t?: DBTab): Side => (t?.side === "right" ? "right" : "left");

/** Database UI preferences, kept with the Database workspace. */
/** maxColWidth: the widest a column opens at (px); dragging its edge goes past it. */
export interface DBGridConfig { fontSize?: number; lineHeight?: number; rowHeight?: number; maxColWidth?: number }
/** hideAddr: hosts and ports blurred on screen (screen sharing, demos). sqlJoin: the SQL editor's join suggestions (US-P113.2.1); unset = on.
 *  sqlSuggest: the SQL suggestions setting (US-P113.4.1): auto-show, keyword case, qualify; an unset field is its default. */
export interface DBConfig { grid?: DBGridConfig; hideAddr?: boolean; sqlJoin?: boolean; sqlSuggest?: Partial<SqlSuggest> }
export const DB_GRID_DEFAULT: Required<DBGridConfig> = { fontSize: 13.5, lineHeight: 21, rowHeight: 32, maxColWidth: 360 };
const clampNum = (v: unknown, min: number, max: number, fallback: number) => {
  const n = typeof v === "number" && Number.isFinite(v) ? v : fallback;
  return Math.min(max, Math.max(min, n));
};
export const dbGridConfig = (config?: DBConfig): Required<DBGridConfig> => {
  const g = config?.grid ?? {};
  const fontSize = clampNum(g.fontSize, 10, 20, DB_GRID_DEFAULT.fontSize);
  const lineHeight = clampNum(g.lineHeight, 16, 32, DB_GRID_DEFAULT.lineHeight);
  const rowHeight = Math.min(56, Math.max(clampNum(g.rowHeight, 24, 56, DB_GRID_DEFAULT.rowHeight), Math.ceil(lineHeight + 10)));
  const maxColWidth = Math.round(clampNum(g.maxColWidth, 160, 1200, DB_GRID_DEFAULT.maxColWidth));
  return { fontSize, lineHeight, rowHeight, maxColWidth };
};

const KEY = "melaio:db";
/** Drafts belong to the signed-in account, not the browser (scripts live on the server). */
const userKey = (email: string) => `${KEY}:user:${email.trim().toLowerCase()}`;
let scriptsOwner = "";
type Kept = { owner?: string; open?: boolean; last?: DBView; tabs?: DBTab[]; active?: string; split?: DBSplit; history?: DBRun[]; config?: DBConfig; colRules?: ColRule[]; folders?: string[]; scripts?: DBScript[]; drafts?: DBDraft[]; snippets?: SqlSnippet[]; links?: Record<string, string[]>; shownDbs?: Record<string, string[]> };
const kept: Kept = (() => { try { return JSON.parse(localStorage.getItem(KEY) || "{}") as Kept; } catch { return {}; } })();
/** A kept split view stands when each side still shows one of its own tabs; else the tabs come back as one group. */
const keptSplit = (() => {
  const s = kept.split, t = kept.tabs ?? [];
  return s && t.some((x) => x.id === s.left && sideOf(x) === "left") && t.some((x) => x.id === s.right && sideOf(x) === "right") ? s : undefined;
})();
const keptTabs = keptSplit ? kept.tabs ?? [] : (kept.tabs ?? []).map((t) => (t.side ? { ...t, side: undefined } : t));
const keptActive = keptSplit && kept.active !== keptSplit.left && kept.active !== keptSplit.right ? keptSplit.left : kept.active;
const keptConfig: DBConfig = kept.config?.grid ? { ...kept.config, grid: dbGridConfig(kept.config) } : kept.config ?? {};
/** The account the kept tabs were run by: the server ties a query tab's id to it (session owner). */
let tabsOwner = kept.owner ?? "";
let seq = 0;
const newId = () => "t" + Date.now().toString(36) + (++seq).toString(36);

/** A schema tree's key: the connection, and (PostgreSQL) the database on the server. */
export const treeKey = (conn: string, database = "") => `${conn}|${database}`;

/** The database a tab works in when it names none: the connection's own if the grant covers it, else the first granted one. */
export const defaultDatabase = (granted: string[], preferred?: string): string =>
  preferred && granted.includes(preferred) ? preferred : granted[0] ?? "";

interface DBState {
  /** The tab stays in the tab bar once opened, until it's closed. */
  open: boolean;
  last?: DBView;
  setOpen(open: boolean): void;
  remember(v: DBView): void;
  /** A mini window (windows.go): the one tab it was opened for, alone; nothing goes back to the shared store. */
  detached: boolean;
  /** A mini window's tab: this one, alone, on a session of its own. */
  adoptMini(tab: DBTab): void;
  conns: Record<string, ConnState | undefined>;
  /** PostgreSQL: the server's databases (the tree's first level); undefined for the other engines. */
  dbs: Record<string, string[] | undefined>;
  /** Schema trees, by treeKey(connection, database). */
  trees: Record<string, DBSchema[]>;
  /** Tree nodes open: a connection id, "<id>/<database>", "<id>/[<database>/]<schema>". */
  expanded: Record<string, boolean>;
  toggle(key: string, on?: boolean): void;
  /** Opens a connection and loads its tree; false when it couldn't (conns[id] says why). */
  connect(id: string): Promise<boolean>;
  /** Loads (again) one database's schemas; quiet: a failure (no access) shows it empty without saying so. */
  loadTree(conn: string, database: string, quiet?: boolean): Promise<void>;
  refresh(id: string): Promise<void>;
  disconnect(id: string): Promise<void>;
  /** Marks closed the connections Melaio closed on its own (30 idle minutes): their tabs show Connect. */
  syncOpen(): Promise<void>;
  tabs: DBTab[];
  active?: string;
  activate(id: string): void;
  /** Two groups of tabs side by side (none: one). A tab opened while split opens in the group in focus. */
  split?: DBSplit;
  /** Splits with the tab on that side (on the left: alone, the others go right); already split, moves it there. */
  splitTab(id: string, side: Side): void;
  /** Moves a tab into a side's group (before another tab; none: at its end) and shows it; a group left empty ends the split. */
  moveTab(id: string, side: Side, before?: string): void;
  setSplitRatio(r: number): void;
  unsplit(): void;
  openTable(conn: string, schema: string, table: string, page?: DBTab["page"], database?: string): void;
  openQuery(conn: string, sql?: string, title?: string, database?: string): void;
  /** A schema's tables and their foreign keys as a diagram (one tab per schema); tables: show only these. */
  openDiagram(conn: string, schema: string, database?: string, tables?: string[]): void;
  /** The connection's Overview tab (one per connection), at its databases, or at one database's tables (database: PostgreSQL) or collections (schema: MongoDB). */
  openOverview(conn: string, database?: string, schema?: string): void;
  /** A database's monitor tab (one per database), on view: PostgreSQL's database, or ClickHouse's (its schema in the tree). */
  openMonitor(conn: string, view: NonNullable<DBTab["mon"]>, database?: string, schema?: string): void;
  /** A Redis connection's tab (one per connection), on page. */
  openRedis(conn: string, page?: RedisPage): void;
  /** An Elasticsearch connection's tab (one per connection), on page; index: the one picked on Indices. */
  openES(conn: string, page?: ESPage, index?: string): void;
  /** An S3 connection's tab (one per connection), at the bucket list or inside bucket. */
  openS3(conn: string, bucket?: string): void;
  /** A message broker connection's tab (one per connection): Kafka, NATS or RabbitMQ. */
  openBroker(conn: string): void;
  patchTab(id: string, p: Partial<DBTab>): void;
  /** A copy of a tab right after it (same side, same title) with its own state; a query's copy edits no script. */
  duplicateTab(id: string): void;
  closeTab(id: string): void;
  /** Reorders the tabs by their connection's engine (as DRIVERS lists them), then by connection; the order within one stays. */
  groupTabs(): void;
  history: DBRun[];
  /** Keeps a run: on screen at once, in the app's database behind it. */
  addHistory(h: DBRun): void;
  /** Reads the history from the app's database (the first time: moves the history this window kept before over to it). */
  loadHistory(): Promise<void>;
  /** Database UI preferences, such as the data grid's density. */
  config: DBConfig;
  setGridConfig(grid: DBGridConfig): void;
  resetGridConfig(): void;
  /** Blurs (or shows again) the connections' hosts and ports. */
  setHideAddr(on: boolean): void;
  /** Turns the SQL editor's join suggestions on or off. */
  setSqlJoin(on: boolean): void;
  /** The SQL suggestions setting (US-P113.4.1), kept with the config in this browser. */
  setSqlSuggest(s: SqlSuggest): void;
  /** Where columns go in every table's Data grid (the first rule a column matches wins). */
  colRules: ColRule[];
  /** Puts the rules on screen and keeps them in the app's database. */
  setColRules(r: ColRule[]): void;
  /** Reads the rules from the app's database (the first time: moves the ones this window kept before over to it). */
  loadColRules(): Promise<void>;
  /** Foreign keys guessed from names and accepted, by connection/database/schema (link keys): drawn in the diagram, not in the database. */
  links: Record<string, string[]>;
  setLinks(at: string, keys: string[]): void;
  /** The databases the sidebar shows under a connection, by connection id (none kept: all of them). */
  shownDbs: Record<string, string[]>;
  /** Keeps which databases show under conn (undefined: all of them again). */
  setShownDbs(conn: string, dbs?: string[]): void;
  /** Connection folders made in the list (one with connections in it shows even when it isn't here). */
  folders: string[];
  setFolders(f: string[]): void;
  /** My scripts: queries saved with ⌘S, kept on the server for the account (API-DB-SCRIPT-*). */
  scripts: DBScript[];
  /** Queries closed with SQL nobody saved (newest first), kept in this browser. */
  drafts: DBDraft[];
  /** The signed-in account's own SQL snippets (US-P113.6.1), kept in this browser under the account; never sent to the server. */
  snippets: SqlSnippet[];
  /** Puts the account's snippets in place (the well-formed ones), kept at once. */
  setSnippets(list: SqlSnippet[]): void;
  /** Loads the signed-in account's own scripts (the server) and drafts (this browser). */
  adoptUser(email: string): void;
  /** Reads the account's scripts (API-DB-SCRIPT-LIST); legacy: the scripts this browser kept before they moved to the server. */
  loadScripts(legacy?: DBScript[]): Promise<void>;
  /** Saves a query tab's SQL on the server (API-DB-SCRIPT-SAVE): into its script, or (a new name) as a new script the tab then edits. */
  saveScript(tabId: string, name?: string): Promise<DBScript | undefined>;
  /** Opens a script in a query tab (the one editing it, when there is one) on conn. */
  openScript(id: string, conn: string): void;
  /** Renames it (API-DB-SCRIPT-SAVE). */
  renameScript(id: string, name: string): void;
  /** Removes it (API-DB-SCRIPT-DELETE). */
  deleteScript(id: string): void;
  /** Reopens a closed query as a tab on conn. */
  openDraft(id: string, conn: string): void;
  /** Saves a closed draft in My scripts (API-DB-SCRIPT-SAVE): into its script, or (a name given) as a new one; the draft then goes. */
  saveDraft(id: string, name?: string): Promise<DBScript | undefined>;
  dropDraft(id: string): void;
  /** The connection editor: a draft, or closed. */
  editing?: Partial<VaultEntry>;
  edit(e?: Partial<VaultEntry>): void;
}

export const useDB = create<DBState>((set, get) => ({
  open: !!kept.open,
  last: kept.last,
  detached: false,
  setOpen: (open) => set({ open }),
  remember: (v) => set({ open: true, last: { kind: "db", conn: v.conn } }),
  adoptMini(tab) {
    const id = newId();
    set({ detached: true, open: true, last: { kind: "db", conn: tab.conn }, tabs: [{ ...tab, id, side: undefined }], active: id, split: undefined });
  },
  conns: {},
  dbs: {},
  trees: {},
  expanded: {},
  toggle(key, on) { set({ expanded: { ...get().expanded, [key]: on ?? !get().expanded[key] } }); },
  async connect(id) {
    const was = get().conns[id];
    if (was?.status === "open") return true;
    if (was?.status === "connecting") return false;
    const step = (s: string) => { if (get().conns[id]?.status === "connecting") set({ conns: { ...get().conns, [id]: { status: "connecting", step: s } } }); };
    set({ conns: { ...get().conns, [id]: { status: "connecting", step: "Opening the connection…" } } });
    try {
      const info = await api.dbOpen(id);
      if (info.driver === "redis" || info.driver === "elasticsearch" || info.driver === "s3") { // no schemas: its tab browses the keys, the indices or the buckets
        set({ conns: { ...get().conns, [id]: { status: "open", info } } });
        return true;
      }
      // Load the databases and schemas without expanding the sidebar tree.
      step(`Connected${info.via ? " through " + info.via : ""} — listing the databases…`);
      const dbs = await api.dbDatabases(id);
      // The user's grant may not cover the connection's default database: start in one it does.
      const db = dbs.length ? defaultDatabase(dbs, info.database) : "";
      step(`Reading the schemas${db ? " of " + db : ""}…`);
      const tree = await api.dbTree(id, db);
      set({ conns: { ...get().conns, [id]: { status: "open", info } }, dbs: { ...get().dbs, [id]: dbs.length ? dbs : undefined }, trees: { ...get().trees, [treeKey(id, db)]: tree } });
      return true;
    } catch (e) {
      set({ conns: { ...get().conns, [id]: { status: "error", error: errMsg(e), cause: e } } });
      return false;
    }
  },
  async loadTree(conn, database, quiet) {
    try { set({ trees: { ...get().trees, [treeKey(conn, database)]: await api.dbTree(conn, database) } }); }
    catch (e) { set({ trees: { ...get().trees, [treeKey(conn, database)]: [] } }); if (!quiet) useApp.getState().fail(e); } // no access to that database: shown empty
  },
  async refresh(id) {
    try {
      const dbs = await api.dbDatabases(id);
      const loaded = Object.keys(get().trees).filter((k) => k.startsWith(id + "|"));
      const trees = { ...get().trees };
      for (const k of loaded.length ? loaded : [treeKey(id)]) trees[k] = await api.dbTree(id, k.slice(id.length + 1));
      set({ dbs: { ...get().dbs, [id]: dbs.length ? dbs : undefined }, trees });
    } catch (e) { useApp.getState().fail(e); }
  },
  async disconnect(id) {
    await api.dbClose(id).catch(() => undefined);
    // closed, not forgotten: its tabs wait for Connect
    const conns = { ...get().conns, [id]: { status: "closed" as const } };
    const dbs = { ...get().dbs }; delete dbs[id];
    const trees = Object.fromEntries(Object.entries(get().trees).filter(([k]) => !k.startsWith(id + "|")));
    set({ conns, dbs, trees, expanded: { ...get().expanded, [id]: false } });
  },
  async syncOpen() {
    let live: Set<string>;
    try { live = new Set(await api.dbOpenIds()); } catch { return; }
    const gone = Object.entries(get().conns).filter(([id, s]) => s?.status === "open" && !live.has(id)).map(([id]) => id);
    if (!gone.length) return;
    const conns = { ...get().conns }, dbs = { ...get().dbs }, expanded = { ...get().expanded };
    for (const id of gone) { conns[id] = { status: "closed" }; delete dbs[id]; expanded[id] = false; }
    const trees = Object.fromEntries(Object.entries(get().trees).filter(([k]) => !gone.some((id) => k.startsWith(id + "|"))));
    set({ conns, dbs, trees, expanded });
  },
  tabs: keptTabs,
  active: keptActive,
  activate: (id) => set({ active: id }),
  split: keptSplit,
  splitTab(id, side) {
    const { tabs, active, split } = get();
    if (split || side === "right") { get().moveTab(id, side); return; }
    // Alone on the left: the others go right.
    const i = tabs.findIndex((t) => t.id === id);
    if (i < 0 || tabs.length < 2) return;
    const other = active && active !== id ? active : (tabs[i + 1] ?? tabs[i - 1]).id;
    set({ tabs: tabs.map((t) => (t.id === id ? { ...t, side: undefined } : { ...t, side: "right" as const })), split: { left: id, right: other }, active: id });
  },
  moveTab(id, side, before) {
    const { tabs, split, active } = get();
    const t = tabs.find((x) => x.id === id);
    if (!t) return;
    const moved: DBTab = { ...t, side: side === "right" ? "right" : undefined };
    const rest = tabs.filter((x) => x.id !== id);
    const at = before ? rest.findIndex((x) => x.id === before) : -1;
    const next = at < 0 ? [...rest, moved] : [...rest.slice(0, at), moved, ...rest.slice(at)];
    const left = next.filter((x) => sideOf(x) === "left"), right = next.filter((x) => sideOf(x) === "right");
    if (!left.length || !right.length) { set({ tabs: next.map((x) => (x.side ? { ...x, side: undefined } : x)), split: undefined, active: id }); return; }
    // The other side keeps what it shows; the side it left shows the tab beside where it was.
    const pick = (g: Side, list: DBTab[]) => {
      const cur = split ? split[g] : active;
      if (cur && list.some((x) => x.id === cur)) return cur;
      const old = tabs.filter((x) => sideOf(x) === g), j = old.findIndex((x) => x.id === id);
      return list[Math.max(0, Math.min(j, list.length - 1))].id;
    };
    set({ tabs: next, split: { ratio: split?.ratio, left: side === "left" ? id : pick("left", left), right: side === "right" ? id : pick("right", right) }, active: id });
  },
  setSplitRatio(r) { const s = get().split; if (s) set({ split: { ...s, ratio: r } }); },
  unsplit: () => set({ split: undefined, tabs: get().tabs.map((x) => (x.side ? { ...x, side: undefined } : x)) }),
  openTable(conn, schema, table, page = "data", database) {
    const t = get().tabs.find((x) => x.kind === "table" && x.conn === conn && (x.database ?? "") === (database ?? "") && x.schema === schema && x.table === table);
    if (t) { set({ active: t.id, tabs: get().tabs.map((x) => (x.id === t.id ? { ...x, page } : x)) }); return; }
    const id = newId();
    set({ tabs: [...get().tabs, { id, conn, kind: "table", database, schema, table, page, title: table }], active: id });
  },
  openQuery(conn, sql = "", title, database) {
    const drv = useVault.getState().list.find((e) => e.id === conn)?.driver;
    if (drv === "redis") { get().openRedis(conn, "workbench"); return; }
    if (drv === "elasticsearch") { get().openES(conn, "console"); return; }
    if (drv === "s3") { get().openS3(conn); return; }
    const n = get().tabs.filter((x) => x.kind === "query").length + 1;
    const id = newId();
    set({ tabs: [...get().tabs, { id, conn, kind: "query", database, sql, title: title ?? `Query ${n}` }], active: id });
  },
  openDiagram(conn, schema, database, tables) {
    const t = get().tabs.find((x) => x.kind === "diagram" && x.conn === conn && (x.database ?? "") === (database ?? "") && x.schema === schema);
    if (t) { set({ active: t.id, ...(tables ? { tabs: get().tabs.map((x) => (x.id === t.id ? { ...x, tables } : x)) } : {}) }); return; }
    const id = newId();
    set({ tabs: [...get().tabs, { id, conn, kind: "diagram", database, schema, tables, title: `${schema} · diagram` }], active: id });
  },
  openMonitor(conn, view, database, schema) {
    const t = get().tabs.find((x) => x.kind === "monitor" && x.conn === conn && (x.database ?? "") === (database ?? "") && (x.schema ?? "") === (schema ?? ""));
    if (t) { set({ active: t.id, tabs: get().tabs.map((x) => (x.id === t.id ? { ...x, mon: view } : x)) }); return; }
    const id = newId();
    set({ tabs: [...get().tabs, { id, conn, kind: "monitor", database, schema, mon: view, title: `${schema || database || "Server"} · monitor` }], active: id });
  },
  openOverview(conn, database, schema) {
    const title = schema || database || "Databases";
    const t = get().tabs.find((x) => x.kind === "overview" && x.conn === conn);
    if (t) { set({ active: t.id, tabs: get().tabs.map((x) => (x.id === t.id ? { ...x, database, schema, title } : x)) }); return; }
    const id = newId();
    set({ tabs: [...get().tabs, { id, conn, kind: "overview", database, schema, title }], active: id });
  },
  openRedis(conn, page = "browser") {
    const t = get().tabs.find((x) => x.kind === "redis" && x.conn === conn);
    if (t) { set({ active: t.id, tabs: get().tabs.map((x) => (x.id === t.id ? { ...x, rpage: page } : x)) }); return; }
    const id = newId();
    set({ tabs: [...get().tabs, { id, conn, kind: "redis", rpage: page, title: "Redis" }], active: id });
  },
  openES(conn, page = "indices", index) {
    const t = get().tabs.find((x) => x.kind === "es" && x.conn === conn);
    const p: Partial<DBTab> = { epage: page, ...(index ? { eindex: index } : {}) };
    if (t) { set({ active: t.id, tabs: get().tabs.map((x) => (x.id === t.id ? { ...x, ...p } : x)) }); return; }
    const id = newId();
    set({ tabs: [...get().tabs, { id, conn, kind: "es", ...p, title: "Elasticsearch" }], active: id });
  },
  openS3(conn, bucket) {
    const t = get().tabs.find((x) => x.kind === "s3" && x.conn === conn);
    const p: Partial<DBTab> = bucket !== undefined ? { sbucket: bucket || undefined, sprefix: undefined } : {};
    if (t) { set({ active: t.id, tabs: get().tabs.map((x) => (x.id === t.id ? { ...x, ...p } : x)) }); return; }
    const id = newId();
    set({ tabs: [...get().tabs, { id, conn, kind: "s3", ...p, title: "S3" }], active: id });
  },
  openBroker(conn) {
    const t = get().tabs.find((x) => x.kind === "broker" && x.conn === conn);
    if (t) { set({ active: t.id }); return; }
    const id = newId();
    const title = brokerOf(useVault.getState().list.find((e) => e.id === conn)?.driver).label;
    set({ tabs: [...get().tabs, { id, conn, kind: "broker", title }], active: id });
  },
  patchTab: (id, p) => set({ tabs: get().tabs.map((x) => (x.id === id ? { ...x, ...p } : x)) }),
  duplicateTab(id) {
    const tabs = get().tabs, i = tabs.findIndex((x) => x.id === id);
    if (i < 0) return;
    const t: DBTab = { ...structuredClone(tabs[i]), id: newId(), scriptId: undefined };
    const sp = get().split;
    set({ tabs: [...tabs.slice(0, i + 1), t, ...tabs.slice(i + 1)], active: t.id, ...(sp ? { split: sideOf(t) === "left" ? { ...sp, left: t.id } : { ...sp, right: t.id } } : {}) });
  },
  closeTab(id) {
    const tabs = get().tabs, i = tabs.findIndex((x) => x.id === id);
    if (i < 0) return;
    const t = tabs[i];
    if (t.kind === "query") void api.dbEndSession(t.conn, t.id).catch(() => undefined); // an open transaction rolls back
    const rest = tabs.filter((x) => x.id !== id);
    // A query with SQL nobody saved stays as a draft (My scripts), to reopen.
    const sc = t.scriptId ? get().scripts.find((s) => s.id === t.scriptId) : undefined;
    const keep = t.kind === "query" && !!(t.sql ?? "").trim() && (!sc || sc.sql !== t.sql);
    const drafts = keep ? [{ id: t.id, title: t.title, sql: t.sql!, conn: t.conn, database: t.database, scriptId: t.scriptId, at: Date.now() }, ...get().drafts.filter((d) => d.id !== t.id)].slice(0, 30) : get().drafts;
    const sp = get().split;
    if (sp) {
      const g = sideOf(t), mine = rest.filter((x) => sideOf(x) === g);
      // Its side's last tab closed: the split ends, the other side's tabs stay.
      if (!mine.length) { set({ tabs: rest.map((x) => (x.side ? { ...x, side: undefined } : x)), drafts, split: undefined, active: sp[g === "left" ? "right" : "left"] }); return; }
      // The tab on screen closed: its side shows the one beside it.
      const j = tabs.filter((x) => sideOf(x) === g).findIndex((x) => x.id === id);
      const shown = sp[g] === id ? mine[Math.min(j, mine.length - 1)].id : sp[g];
      set({ tabs: rest, drafts, split: g === "left" ? { ...sp, left: shown } : { ...sp, right: shown }, active: get().active === id ? shown : get().active });
      return;
    }
    set({ tabs: rest, drafts, active: get().active === id ? rest[Math.min(i, rest.length - 1)]?.id : get().active });
  },
  groupTabs() {
    const list = useVault.getState().list;
    const conn = (t: DBTab) => list.find((e) => e.id === t.conn);
    const rank = (t: DBTab) => { const i = DRIVERS.findIndex((d) => d.v === conn(t)?.driver); return i < 0 ? DRIVERS.length : i; };
    const name = (t: DBTab) => conn(t)?.name ?? "";
    // sort is stable: tabs of one connection keep their order.
    set({ tabs: [...get().tabs].sort((a, b) => rank(a) - rank(b) || name(a).localeCompare(name(b)) || a.conn.localeCompare(b.conn)) });
  },
  history: [],
  addHistory: (h) => {
    set({ history: [h, ...get().history].slice(0, 500) });
    void api.dbAddHistory(h).then((saved) => set({ history: get().history.map((x) => (x === h ? saved : x)) }), () => undefined);
  },
  async loadHistory() {
    try {
      const list = await api.dbHistory("", 500);
      set({ history: list });
    } catch { /* keeps what it has */ }
  },
  config: keptConfig,
  setGridConfig: (grid) => set({ config: { ...get().config, grid: dbGridConfig({ grid: { ...get().config.grid, ...grid } }) } }),
  resetGridConfig: () => set({ config: { ...get().config, grid: undefined } }),
  setHideAddr: (on) => set({ config: { ...get().config, hideAddr: on || undefined } }),
  setSqlJoin: (on) => set({ config: { ...get().config, sqlJoin: on ? undefined : false } }),
  setSqlSuggest: (s) => set({ config: { ...get().config, sqlSuggest: s } }),
  colRules: kept.colRules ?? [],
  setColRules: (colRules) => {
    set({ colRules });
    void api.saveDBColRules(colRules).catch((e) => useApp.getState().fail(e));
  },
  async loadColRules() {
    try {
      const saved = await api.dbColRules();
      // The rules this window kept (localStorage) before they moved to the app's database: moved over once.
      if (saved) set({ colRules: saved });
      else if (get().colRules.length) await api.saveDBColRules(get().colRules);
    } catch { /* keeps what it has */ }
  },
  links: kept.links ?? {},
  setLinks: (at, keys) => set({ links: { ...get().links, [at]: keys } }),
  shownDbs: kept.shownDbs ?? {},
  setShownDbs(conn, dbs) {
    const next = { ...get().shownDbs };
    if (dbs) next[conn] = dbs; else delete next[conn];
    set({ shownDbs: next });
  },
  folders: kept.folders ?? [],
  setFolders: (folders) => set({ folders: [...new Set(folders)] }),
  scripts: [],
  drafts: [],
  snippets: [],
  setSnippets: (list) => set({ snippets: snippetsOf(list) }),
  adoptUser(email) {
    const user = email.trim().toLowerCase();
    if (!user || user === scriptsOwner) return;
    scriptsOwner = user;
    // The tabs are kept per browser, but the server ties a query tab's id to the account that ran it:
    // another account's tabs come over with new ids (and without its scripts), else running one is "db session not found".
    if (tabsOwner !== user) {
      tabsOwner = user;
      const ids = new Map(get().tabs.map((t) => [t.id, newId()] as const));
      const re = (id: string) => ids.get(id) ?? id;
      const { active, split } = get();
      set({
        tabs: get().tabs.map((t) => ({ ...t, id: re(t.id), scriptId: undefined })),
        active: active && re(active),
        split: split && { ...split, left: re(split.left), right: re(split.right) },
      });
    }
    let mine: Kept = {};
    try { mine = JSON.parse(localStorage.getItem(userKey(user)) || "{}") as Kept; } catch { /* private mode */ }
    // Scripts are read from the server (loadScripts); drafts stay in this browser.
    set({ scripts: [], drafts: mine.drafts ?? [], snippets: snippetsOf(mine.snippets) });
    void get().loadScripts(mine.scripts ?? []);
  },
  async loadScripts(legacy = []) {
    const owner = scriptsOwner;
    let list: DBScript[];
    try {
      list = await api.dbScripts();
      // The scripts this browser kept before they moved to the server: moved over once.
      if (!list.length && legacy.length) {
        for (const s of [...legacy].reverse()) await api.dbSaveScript(s).catch(() => undefined); // one already there, or refused: the rest still move
        list = await api.dbScripts();
        const there = new Set(list.map((s) => s.id));
        list = [...list, ...legacy.filter((s) => !there.has(s.id))]; // on screen still, ⌘S saves them again
      }
    } catch (e) {
      useApp.getState().fail(e);
      list = legacy;
    }
    if (scriptsOwner === owner) set({ scripts: list });
  },
  async saveScript(tabId, name) {
    const t = get().tabs.find((x) => x.id === tabId);
    if (!t || t.kind !== "query" || !(t.sql ?? "").trim()) return undefined;
    const old = t.scriptId ? get().scripts.find((s) => s.id === t.scriptId) : undefined;
    const next: DBScript = old && (!name || name === old.name)
      ? { ...old, sql: t.sql ?? "", conn: t.conn, database: t.database, chart: chartToSaved(t.chart) }
      : { id: "s" + newId(), name: name || t.title, sql: t.sql ?? "", conn: t.conn, database: t.database, chart: chartToSaved(t.chart), updated: 0 };
    try {
      const s = await api.dbSaveScript(next);
      if (old) set({ scripts: get().scripts.map((x) => (x.id === s.id ? s : x)) });
      else set({ scripts: [s, ...get().scripts], tabs: get().tabs.map((x) => (x.id === tabId ? { ...x, scriptId: s.id, title: s.name } : x)) });
      return s;
    } catch (e) {
      useApp.getState().fail(e);
      return undefined;
    }
  },
  openScript(id, conn) {
    const s = get().scripts.find((x) => x.id === id);
    if (!s) return;
    const open = get().tabs.find((x) => x.scriptId === id);
    if (open) { set({ active: open.id }); return; }
    const tid = newId();
    set({ tabs: [...get().tabs, { id: tid, conn, kind: "query", database: s.conn === conn ? s.database : undefined, sql: s.sql, title: s.name, scriptId: id, chart: chartFromSaved(s.chart) }], active: tid });
  },
  renameScript(id, name) {
    const s = get().scripts.find((x) => x.id === id);
    if (!s) return;
    const next = { ...s, name };
    set({ scripts: get().scripts.map((x) => (x.id === id ? next : x)), tabs: get().tabs.map((t) => (t.scriptId === id ? { ...t, title: name } : t)) });
    void api.dbSaveScript(next).then((saved) => set({ scripts: get().scripts.map((x) => (x.id === id ? saved : x)) }), (e) => useApp.getState().fail(e));
  },
  deleteScript(id) {
    set({ scripts: get().scripts.filter((s) => s.id !== id), tabs: get().tabs.map((t) => (t.scriptId === id ? { ...t, scriptId: undefined } : t)) });
    void api.dbDeleteScript(id).catch((e) => useApp.getState().fail(e));
  },
  openDraft(id, conn) {
    const d = get().drafts.find((x) => x.id === id);
    if (!d) return;
    const tid = newId();
    set({ drafts: get().drafts.filter((x) => x.id !== id), tabs: [...get().tabs, { id: tid, conn, kind: "query", database: d.conn === conn ? d.database : undefined, sql: d.sql, title: d.title, scriptId: d.scriptId }], active: tid });
  },
  async saveDraft(id, name) {
    const d = get().drafts.find((x) => x.id === id);
    if (!d || !d.sql.trim()) return undefined;
    const old = d.scriptId ? get().scripts.find((s) => s.id === d.scriptId) : undefined;
    const next: DBScript = old && !name
      ? { ...old, sql: d.sql, conn: d.conn, database: d.database }
      : { id: "s" + newId(), name: name || d.title, sql: d.sql, conn: d.conn, database: d.database, updated: 0 };
    try {
      const s = await api.dbSaveScript(next);
      const scripts = get().scripts.some((x) => x.id === s.id) ? get().scripts.map((x) => (x.id === s.id ? s : x)) : [s, ...get().scripts];
      set({ scripts, drafts: get().drafts.filter((x) => x.id !== id) });
      return s;
    } catch (e) {
      useApp.getState().fail(e);
      return undefined;
    }
  },
  dropDraft(id) { set({ drafts: get().drafts.filter((x) => x.id !== id) }); },
  editing: undefined,
  edit: (e) => set({ editing: e }),
}));

// Split: tabs opened go into the group in focus; the tab put on screen is what its side shows.
useDB.subscribe((s, p) => {
  const sp = s.split;
  if (!sp || (s.tabs === p.tabs && s.active === p.active)) return;
  let tabs = s.tabs;
  if (s.tabs.length > p.tabs.length && sideOf(p.tabs.find((t) => t.id === p.active)) === "right") {
    const old = new Set(p.tabs.map((t) => t.id));
    tabs = tabs.map((t) => (old.has(t.id) ? t : { ...t, side: "right" as const }));
  }
  const a = tabs.find((t) => t.id === s.active);
  const g = sideOf(a);
  const next = a && sp[g] !== a.id ? (g === "left" ? { ...sp, left: a.id } : { ...sp, right: a.id }) : sp;
  if (tabs !== s.tabs || next !== sp) useDB.setState({ tabs, split: next });
});

useDB.subscribe((s, p) => {
  if (s.detached) return; // a mini window's tab isn't part of the tabs the windows share
  // The history isn't kept here any more: it's in the app's database (loadHistory).
  if (s.open === p.open && s.last === p.last && s.tabs === p.tabs && s.active === p.active && s.split === p.split && s.config === p.config && s.colRules === p.colRules && s.folders === p.folders && s.drafts === p.drafts && s.snippets === p.snippets && s.links === p.links && s.shownDbs === p.shownDbs) return;
  try {
    // Browser-level UI state stays shared; drafts go to the account's own key.
    // Scripts are on the server (API-DB-SCRIPT-*), never in this browser.
    localStorage.setItem(KEY, JSON.stringify({ owner: tabsOwner || undefined, open: s.open, last: s.last, tabs: s.tabs, active: s.active, split: s.split, config: s.config, colRules: s.colRules, folders: s.folders, links: s.links, shownDbs: s.shownDbs } satisfies Kept));
    if (scriptsOwner) localStorage.setItem(userKey(scriptsOwner), JSON.stringify({ drafts: s.drafts, snippets: s.snippets } satisfies Kept));
  } catch { /* private mode */ }
});
