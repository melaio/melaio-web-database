// Explain plans, read into one tree whatever the database: PostgreSQL (JSON or
// text), MySQL / MariaDB (FORMAT=JSON, or the tree of EXPLAIN ANALYZE), SQL
// Server (showplan XML), MongoDB (explain()), Oracle (DBMS_XPLAN), ClickHouse
// (EXPLAIN json = 1, or its text) and SQLite (EXPLAIN QUERY PLAN). Each node
// says what it does and on what, its rows (estimated and actual), its cost and
// time — with what runs under it, and its own — and what looks wrong.
import type { DBDriver, DBResult } from "./types";

export type Dbms = "postgres" | "mysql" | "sqlserver" | "mongodb" | "oracle" | "clickhouse" | "sqlite";

export const DBMS: { v: Dbms; label: string }[] = [
  { v: "postgres", label: "PostgreSQL" },
  { v: "mysql", label: "MySQL / MariaDB" },
  { v: "sqlserver", label: "SQL Server" },
  { v: "mongodb", label: "MongoDB" },
  { v: "oracle", label: "Oracle" },
  { v: "clickhouse", label: "ClickHouse" },
  { v: "sqlite", label: "SQLite" },
];
export const dbmsLabel = (d: Dbms) => DBMS.find((x) => x.v === d)?.label ?? d;

/** One step of a plan. Rows and times count every loop together. */
export interface PlanNode {
  /** its index in Plan.nodes */
  id: number;
  depth: number;
  /** the operation: "Seq Scan", "Hash Join", "COLLSCAN", "TABLE ACCESS FULL"… */
  type: string;
  /** what it works on: a table (as its alias, using an index), a function, an index */
  on?: string;
  /** the condition, the join, the sort keys… */
  detail?: string;
  rows?: number;
  /** the planner's guess */
  estRows?: number;
  loops?: number;
  /** cost (the planner's units) with what runs under it, and its own */
  cost?: number;
  selfCost?: number;
  /** time in ms with what runs under it, and its own */
  time?: number;
  selfTime?: number;
  /** data read (buffers, blocks), in bytes */
  bytes?: number;
  /** every field the database gave, for the details */
  props: [string, string][];
  warnings: string[];
  children: PlanNode[];
}

export interface Plan {
  dbms: Dbms;
  root: PlanNode;
  /** depth first, the root first */
  nodes: PlanNode[];
  maxDepth: number;
  planningMs?: number;
  executionMs?: number;
  /** the input, readable (JSON indented) */
  pretty: string;
}

/** What the map colors and the list measures by. */
export type Metric = "time" | "cost" | "rows";

type Rec = Record<string, unknown>;
type Parsed = { root: PlanNode; planningMs?: number; executionMs?: number };

const isRec = (v: unknown): v is Rec => !!v && typeof v === "object" && !Array.isArray(v);
function num(v: unknown): number | undefined {
  if (typeof v === "number") return Number.isFinite(v) ? v : undefined;
  if (typeof v === "string" && v.trim()) { const n = Number(v.trim()); return Number.isFinite(n) ? n : undefined; }
  if (isRec(v)) return num(v.$numberLong ?? v.$numberInt ?? v.$numberDouble ?? v.$numberDecimal); // Extended JSON
  return undefined;
}
const str = (v: unknown): string | undefined => (typeof v === "string" && v ? v : typeof v === "number" ? String(v) : undefined);
const sum = (l: (number | undefined)[]) => l.reduce<number>((a, b) => a + (b ?? 0), 0);
const times = (v: number | undefined, k: number) => (v === undefined ? undefined : v * k);
const mk = (type: string, p: Partial<PlanNode> = {}): PlanNode => ({ id: 0, depth: 0, type, props: [], warnings: [], children: [], ...p });
/** JSON on one line, as mongosh writes it: {status: "paid"}. */
export const compact = (v: unknown): string => (JSON.stringify(v) ?? "").replace(/"([A-Za-z_$][\w$]*)":/g, "$1: ").replace(/,(?=["\w$[{])/g, ", ");
const text = (v: unknown): string => (typeof v === "string" ? v : Array.isArray(v) && v.every((x) => !x || typeof x !== "object") ? v.join(", ") : v && typeof v === "object" ? compact(v) : String(v));
function addProps(n: PlanNode, o: Rec, skip: Set<string>) {
  for (const [k, v] of Object.entries(o)) if (!skip.has(k) && v !== null && v !== undefined && v !== "") n.props.push([k, text(v)]);
}

// ---------------------------------------------------------------- formatting

export function fmtMs(ms?: number): string {
  if (ms === undefined) return "—";
  if (ms >= 60_000) return `${+(ms / 60_000).toFixed(1)} min`;
  if (ms >= 1000) return `${+(ms / 1000).toFixed(2)} s`;
  return `${+ms.toFixed(ms >= 100 ? 0 : 2)} ms`;
}
export function fmtNum(n?: number): string {
  if (n === undefined) return "—";
  const a = Math.abs(n);
  if (a >= 1e9) return `${+(n / 1e9).toFixed(1)}B`;
  if (a >= 1e6) return `${+(n / 1e6).toFixed(1)}M`;
  if (a >= 1e4) return `${+(n / 1e3).toFixed(1)}K`;
  return (+n.toFixed(2)).toLocaleString();
}
export function fmtBytes(b?: number): string {
  if (b === undefined) return "—";
  const u = ["B", "KiB", "MiB", "GiB", "TiB"];
  let i = 0;
  while (b >= 1024 && i < u.length - 1) { b /= 1024; i++; }
  return `${+b.toFixed(i && b < 10 ? 1 : 0)} ${u[i]}`;
}
export const fmtPct = (p: number) => (p > 0 && p < 0.1 ? "<0.1%" : `${+p.toFixed(1)}%`);
const fmtX = (r: number) => `${r >= 100 ? Math.round(r).toLocaleString() : +r.toFixed(1)}×`;

// ---------------------------------------------------------------- reading

/** A line without a client box's right edge and the spaces around it: "a  | " → "a"; a line without one stays as it is. */
const unboxEnd = (l: string) => { const t = l.trimEnd(); return t.endsWith("|") || t.endsWith("│") ? t.slice(0, -1).trimEnd() : l; };

/** A line of the sqlite3 shell's tree: |-- or `-- after its indent (spaces and the | of the levels above). */
function treeLine(l: string): boolean {
  let i = 0;
  while (i < l.length && (l[i] === "|" || /\s/.test(l[i]))) i++;
  return (l[i - 1] === "|" && l.startsWith("--", i)) || l.startsWith("`--", i);
}

/** The plan without what clients put around it: psql's header, row count and "+" line ends; the mysql and
 *  clickhouse-client boxes; "EXPLAIN:" of mysql's \G. */
function clean(input: string): string {
  let lines = input.replace(/\r\n?/g, "\n").split("\n").filter((l) => !/^[|│]?\s*(?:QUERY PLAN|EXPLAIN|PLAN_TABLE_OUTPUT)\s*[|│]?$/i.test(l.trim())
    && !/^\s*[-+=]{3,}\s*$/.test(l) && !/^\s*[┌└├][─┬┴┼┐┘┤\w\s]*$/.test(l) && !/^\s*\(\d+ rows?\)\s*$/.test(l) && !/^\s*\d+ rows? in set/i.test(l) && !/^\s*\*+ \d+\. row \*+\s*$/.test(l));
  // a client's box around the one cell: | … | (not Oracle's table, nor SQLite's |-- tree)
  if (!/\|\s*Id\s*\|/i.test(input) && !/\|--|`--/.test(input)) lines = lines.map((l) => unboxEnd(l.replace(/^\s*[|│]\s?/, "")));
  return lines.map((l) => (l.endsWith("+") ? l.slice(0, -1).trimEnd() : l).replace(/^(\s*)EXPLAIN:\s*/i, "$1")).join("\n");
}

/** JSON, and what mongosh prints: unquoted keys, 'single quotes', ObjectId("…"), Long("…"), ISODate("…"), /regex/, comments, trailing commas. */
export function loose(src: string): unknown {
  let i = 0;
  const WORD = /[\w$.+-]+/y;
  const fail = (what: string): never => { throw new Error(`${what} at character ${i + 1}`); };
  const skip = () => {
    while (i < src.length) {
      const c = src[i];
      if (c === " " || c === "\n" || c === "\t" || c === "\r") i++;
      else if (c === "/" && src[i + 1] === "/") { const e = src.indexOf("\n", i); i = e < 0 ? src.length : e; }
      else if (c === "/" && src[i + 1] === "*") { const e = src.indexOf("*/", i + 2); i = e < 0 ? src.length : e + 2; }
      else break;
    }
  };
  const quoted = (): string => {
    const q = src[i++];
    let out = "";
    while (i < src.length && src[i] !== q) {
      if (src[i] !== "\\") { out += src[i++]; continue; }
      const e = src[i + 1];
      i += 2;
      if (e === "u") { out += String.fromCharCode(Number.parseInt(src.slice(i, i + 4), 16)); i += 4; }
      else out += e === "n" ? "\n" : e === "t" ? "\t" : e === "r" ? "\r" : e === "b" ? "\b" : e === "f" ? "\f" : e;
    }
    if (i >= src.length) fail("A string doesn't end");
    i++;
    return out;
  };
  const word = (): string => {
    WORD.lastIndex = i;
    const m = WORD.exec(src);
    if (!m) return "";
    i += m[0].length;
    return m[0];
  };
  const value = (): unknown => {
    skip();
    const c = src[i];
    if (c === "{") {
      i++;
      const o: Rec = {};
      for (;;) {
        skip();
        if (src[i] === "}") { i++; return o; }
        const k = src[i] === "\"" || src[i] === "'" ? quoted() : word();
        if (!k) fail("Expected a key");
        skip();
        if (src[i] !== ":") fail("Expected “:”");
        i++;
        o[k] = value();
        skip();
        if (src[i] === ",") i++;
        else if (src[i] !== "}") fail("Expected “,” or “}”");
      }
    }
    if (c === "[") {
      i++;
      const a: unknown[] = [];
      for (;;) {
        skip();
        if (src[i] === "]") { i++; return a; }
        a.push(value());
        skip();
        if (src[i] === ",") i++;
        else if (src[i] !== "]") fail("Expected “,” or “]”");
      }
    }
    if (c === "\"" || c === "'") return quoted();
    if (c === "/") { // a regular expression (mongosh): kept as its text
      const at = i++;
      while (i < src.length && src[i] !== "/") i += src[i] === "\\" ? 2 : 1;
      i++;
      word(); // its flags
      return src.slice(at, i);
    }
    const w = word();
    if (!w) fail(c === undefined ? "The text ends too early" : `Unexpected “${c}”`);
    skip();
    if (w === "new") return value(); // new Date(…)
    if (src[i] === "(") { // ObjectId("…"), NumberLong(1), ISODate("…"), Timestamp({ … })
      i++;
      const args: unknown[] = [];
      for (;;) {
        skip();
        if (src[i] === ")") { i++; break; }
        args.push(value());
        skip();
        if (src[i] === ",") i++;
        else if (src[i] !== ")") fail("Expected “)”");
      }
      return /^(Number)?(Long|Int|Int32|Double|Decimal|Decimal128)$/.test(w) ? Number(args[0]) : args[0] ?? null;
    }
    if (w === "true") return true;
    if (w === "false") return false;
    if (w === "null" || w === "undefined") return null;
    const n = Number(w);
    return Number.isNaN(n) ? w : n;
  };
  return value();
}

/** Which database a plan is from, by its shape; undefined: can't tell. */
export function detect(input: string): Dbms | undefined {
  const s = clean(input).trim();
  if (!s) return undefined;
  if (s.startsWith("<")) return /RelOp|ShowPlanXML/.test(s) ? "sqlserver" : undefined;
  if (/^[[{]/.test(s)) {
    try { return jsonKind(loose(s)); } catch { return undefined; }
  }
  if (/\|\s*Id\s*\|\s*Operation/i.test(s) || /^Plan hash value/m.test(s)) return "oracle";
  if (s.startsWith("->")) return "mysql";
  if (/\(cost=\d+(?:\.\d+)?\.\.\d+(?:\.\d+)? rows=/.test(s) || /^(Seq Scan|Index (Only )?Scan|Bitmap|Hash|Nested Loop|Merge|Sort|Aggregate|HashAggregate|GroupAggregate|Limit|Result|Gather|Append|CTE Scan|Subquery Scan|Function Scan|Unique|WindowAgg|Materialize)\b/.test(s)) return "postgres";
  if (s.split("\n").some(treeLine) || /^(SCAN|SEARCH) /m.test(s)) return "sqlite";
  if (/ReadFrom\w+|^Expression \(/m.test(s)) return "clickhouse";
  return undefined;
}

function jsonKind(v: unknown): Dbms | undefined {
  const top = Array.isArray(v) ? v[0] : v;
  if (!isRec(top)) return undefined;
  if ("queryPlanner" in top || "executionStats" in top || "winningPlan" in top || "stages" in top || ("shards" in top && !("Plan" in top))) return "mongodb";
  if ("query_block" in top) return "mysql";
  if ("detail" in top && "parent" in top) return "sqlite";
  const p = isRec(top.Plan) ? top.Plan : top;
  if (!("Node Type" in p)) return undefined;
  return "Total Cost" in p || "Plan Rows" in p || "Startup Cost" in p ? "postgres" : "clickhouse";
}

/** Reads a plan; throws an Error saying what's expected when it can't. */
export function parsePlan(input: string, dbms: Dbms): Plan {
  const s = clean(input).trim();
  if (!s) throw new Error("Paste a plan to see it.");
  const json = /^[[{]/.test(s);
  let v: unknown;
  if (json) {
    try { v = loose(s); } catch (e) { throw new Error(`This isn't valid JSON — ${e instanceof Error ? e.message : String(e)}. Copy the whole output.`); }
  }
  return finish(dbms, read(dbms, s, json, v), json ? JSON.stringify(v, null, 2) : s);
}

function read(dbms: Dbms, s: string, json: boolean, v: unknown): Parsed {
  switch (dbms) {
    case "postgres": return json ? pgJson(v) : pgText(s);
    case "mysql": return json ? myJson(v) : myTree(s);
    case "sqlserver": return msXml(s);
    case "mongodb":
      if (!json) throw new Error("Paste the JSON explain() prints — db.orders.find({ … }).explain(\"executionStats\").");
      return mongo(v);
    case "oracle": return oraText(s);
    case "clickhouse": return json ? chJson(v) : chText(s);
    case "sqlite": return sqlite(json ? v : undefined, s);
  }
}

/** Numbers the nodes, fills in what follows from the rest (a node's own cost and time, a parent's from its children), flags misestimates. */
function finish(dbms: Dbms, p: Parsed, pretty: string): Plan {
  const nodes: PlanNode[] = [];
  let maxDepth = 0;
  const walk = (n: PlanNode, depth: number) => {
    n.id = nodes.length;
    n.depth = depth;
    nodes.push(n);
    maxDepth = Math.max(maxDepth, depth + 1);
    for (const c of n.children) walk(c, depth + 1);
    const kids = n.children;
    const below = sum(kids.map((c) => c.cost));
    if (n.cost === undefined && (n.selfCost !== undefined || kids.some((c) => c.cost !== undefined))) n.cost = (n.selfCost ?? 0) + below;
    if (n.cost !== undefined && n.selfCost === undefined) n.selfCost = Math.max(0, n.cost - below);
    if (n.time === undefined && kids.some((c) => c.time !== undefined)) n.time = sum(kids.map((c) => c.time));
    if (n.time !== undefined) n.selfTime = Math.max(0, n.time - sum(kids.map((c) => c.time)));
    if (n.rows !== undefined && n.estRows !== undefined && n.loops !== 0) {
      const a = Math.max(n.rows, 1), e = Math.max(n.estRows, 1);
      if (e / a >= 10) n.warnings.unshift(`Over estimated rows by ${fmtX(e / a)}`);
      else if (a / e >= 10) n.warnings.unshift(`Under estimated rows by ${fmtX(a / e)}`);
    }
    n.warnings = [...new Set(n.warnings)];
  };
  walk(p.root, 0);
  return { dbms, root: p.root, nodes, maxDepth, planningMs: p.planningMs, executionMs: p.executionMs, pretty };
}

export const selfOf = (n: PlanNode, m: Metric) => (m === "time" ? n.selfTime : m === "cost" ? n.selfCost : n.rows ?? n.estRows);
export const totalOf = (n: PlanNode, m: Metric) => (m === "time" ? n.time : m === "cost" ? n.cost : n.rows ?? n.estRows);
/** The measures this plan has, the most telling first. */
export function metricsOf(p: Plan): Metric[] {
  return (["time", "cost", "rows"] as Metric[]).filter((m) => p.nodes.some((n) => selfOf(n, m) !== undefined));
}
/** Each node's share, %: of the time or cost spent in the node itself, or of the most rows. */
export function shares(p: Plan, m: Metric): number[] {
  const v = p.nodes.map((n) => selfOf(n, m) ?? 0);
  const all = m === "rows" ? Math.max(0, ...v) : sum(v);
  return v.map((x) => (all > 0 ? (x / all) * 100 : 0));
}

// ---------------------------------------------------------------- what to make of it

/** bad: fix it; warn: worth a look; info: there, but small (a small table, a small share). */
export type Sev = "bad" | "warn" | "info";
/** One thing that looks wrong at a node: how much it matters, why, and what helps. */
export interface Finding { id: number; sev: Sev; title: string; why: string; fix?: string; pct?: number }
export interface Diagnosis {
  level: "good" | "look" | "bad";
  /** the verdict in a sentence */
  headline: string;
  /** what the shares are of: time, else cost */
  by?: Metric;
  /** the nodes where it goes (5% or more), the most first */
  hot: { id: number; pct: number }[];
  /** the node a quarter or more of it goes into */
  neck?: number;
  /** the worst first */
  findings: Finding[];
  /** rows the scans read, rows the plan returns */
  read?: number;
  returned?: number;
}

type Kind = "spill" | "cartesian" | "estimate" | "filter" | "scan" | "sort" | "lookup" | "temp" | "index" | "stats" | "other";
/** The warnings the readers above write, by kind: the first that matches. */
const KINDS: [RegExp, Kind][] = [
  [/spill|tempdb|TEMP space/i, "spill"],
  [/cartesian/i, "cartesian"],
  [/estimated rows by/i, "estimate"],
  [/filter throws away|Examined .* documents|skips nothing/i, "filter"],
  [/full table scan|collection scan/i, "scan"],
  [/sort|B-tree/i, "sort"],
  [/lookup per row/i, "lookup"],
  [/temporary table/i, "temp"],
  [/missing index|builds an index|join buffer|index in a hint/i, "index"],
  [/statistics|memory grant|implicit conversion/i, "stats"],
];
const RANK: Record<Sev, number> = { bad: 0, warn: 1, info: 2 };
/** Refreshing a table's statistics; % is the table. */
const REFRESH: Partial<Record<Dbms, string>> = {
  postgres: "ANALYZE %;", mysql: "ANALYZE TABLE %;", sqlserver: "UPDATE STATISTICS %;", oracle: "EXEC DBMS_STATS.GATHER_TABLE_STATS(user, '%');", sqlite: "ANALYZE;",
};
const prop = (n: PlanNode, k: string) => num(n.props.find(([x]) => x === k)?.[1]);
const nameOf = (n: PlanNode) => n.type + (n.on ? ` on ${n.on}` : "");

/** Rows a node reads: those it returns with those its filter threw away — or the documents / rows it examined. */
function readOf(n: PlanNode): number | undefined {
  const out = n.rows ?? n.estRows;
  const removed = prop(n, "Rows Removed by Filter");
  if (removed !== undefined && out !== undefined) return out + removed * Math.max(n.loops ?? 1, 1);
  return prop(n, "docsExamined") ?? prop(n, "rows_examined_per_scan") ?? out;
}

/** The columns a condition tests, for the index to suggest: (o.status = 'paid') → status, {status: {$eq: "paid"}} → status. */
export function columnsOf(cond?: string): string[] {
  if (!cond) return [];
  const out = new Set<string>();
  const re = cond.trimStart().startsWith("{")
    ? /(?:^|[{,\s])([A-Za-z_][\w.]*):/g
    : /(?<![\w."`[\]])([A-Za-z_"`[][\w."`[\]]*)\)*\s*(?:<>|!=|<=|>=|=|<|>|~~|\b(?:IN|LIKE|ILIKE|IS|BETWEEN)\b)/gi;
  for (const m of cond.matchAll(re)) {
    const c = m[1].replace(/["`[\]]/g, "").split(".").pop() ?? "";
    if (c && !/^(AND|OR|NOT|NULL|TRUE|FALSE)$/i.test(c)) out.add(c);
  }
  return [...out].slice(0, 4);
}

/** How much a warning matters at this node, given the rows it reads and its share of the work; why, and what helps. */
function judge(n: PlanNode, w: string, dbms: Dbms, pct?: number): Finding {
  const kind = KINDS.find(([re]) => re.test(w))?.[1] ?? "other";
  const size = readOf(n);
  /** -1: under 1K rows, 0: under 10K, 1: under 100K, 2: more; undefined: can't tell */
  const big = size === undefined ? undefined : size >= 100_000 ? 2 : size >= 10_000 ? 1 : size >= 1000 ? 0 : -1;
  const small = big !== undefined && big <= 0;
  const table = n.on?.split(/ (?:as|using) /)[0];
  const cols = columnsOf(n.detail);
  const index = cols.length ? `An index on ${table ? table + " " : ""}(${cols.join(", ")})` : "An index on the columns of the condition";
  const cmd = REFRESH[dbms];
  const refresh = cmd ? `Refresh the statistics: ${cmd.replace("%", table ?? "the_table")}` : "Refresh the statistics of the tables it reads.";
  let sev: Sev = "warn", why: string, fix: string | undefined;
  switch (kind) {
    case "spill":
      sev = "bad";
      why = "It ran out of memory and wrote to disk — many times slower than in memory.";
      fix = dbms === "postgres" ? "Raise work_mem (try SET work_mem = '64MB' in the session), or sort / hash fewer rows."
        : dbms === "sqlserver" ? "The memory grant was too small — fresh statistics usually fix it." : "Give sorts and hashes more memory, or make them handle fewer rows.";
      break;
    case "cartesian":
      sev = "bad";
      why = "Every row on one side is paired with every row on the other: the rows multiply.";
      fix = "Add the missing join condition.";
      break;
    case "estimate": {
      const a = Math.max(n.rows ?? 0, 1), e = Math.max(n.estRows ?? 0, 1), r = Math.max(a / e, e / a);
      sev = r < 100 ? "info" : (pct ?? 0) >= 25 ? "bad" : "warn";
      why = "The planner guessed the rows wrong, so it may have picked the wrong join or scan — often the cause of the rest.";
      fix = refresh;
      break;
    }
    case "filter":
      sev = big === 2 ? "bad" : "warn";
      why = "It reads far more rows than it keeps: the work grows with the table, not with the result.";
      fix = `${index} lets it read only the rows it keeps.`;
      break;
    case "scan":
      sev = big === undefined || big === 1 ? "warn" : big === 2 ? ((pct ?? 100) >= 25 ? "bad" : "warn") : "info";
      why = small ? "It reads the whole table — fine while the table is this small." : "It reads the whole table: it slows down as the table grows, whatever the query returns.";
      fix = n.detail ? `${index} lets it read only the matching rows.` : "Without a condition it reads everything — add a WHERE (or a LIMIT) if not every row is needed.";
      break;
    case "sort":
      sev = small ? "info" : "warn";
      why = "It sorts (or groups) the rows itself: with many rows that takes memory and time.";
      fix = "An index in the order of the ORDER BY / GROUP BY gives the rows already sorted.";
      break;
    case "lookup":
      sev = small ? "info" : "warn";
      why = "For each row it goes back to the table for the columns the index lacks.";
      fix = "A covering index (with the selected columns INCLUDEd) saves the trips.";
      break;
    case "temp":
      sev = small ? "info" : "warn";
      why = "It builds a temporary table in between — usually for GROUP BY, DISTINCT or UNION.";
      fix = "An index on the grouped columns can avoid it.";
      break;
    case "index":
      why = "The database itself points at a missing index here.";
      fix = /missing index/i.test(w) ? "Create the index it names — check it doesn't duplicate one you have."
        : dbms === "sqlite" ? "Create that index once (CREATE INDEX …) rather than SQLite building it on every run." : `${index} would help.`;
      break;
    case "stats":
      why = "The planner lacks information here, so its choices may be off.";
      fix = refresh;
      break;
    default:
      why = `${dbmsLabel(dbms)} flags this.`;
  }
  // a problem where little of the work goes matters less
  if (pct !== undefined && pct < 5 && sev !== "info" && kind !== "cartesian") sev = sev === "bad" ? "warn" : "info";
  return { id: n.id, sev, title: w, why, fix, pct };
}

/** What to make of a plan: good or not, where the work goes, what looks wrong — the worst first. */
export function diagnose(p: Plan): Diagnosis {
  const by = metricsOf(p).find((m) => m !== "rows");
  const sh = by ? shares(p, by) : undefined;
  const hot = sh ? p.nodes.map((n) => ({ id: n.id, pct: sh[n.id] })).filter((h) => h.pct >= 5).sort((a, b) => b.pct - a.pct).slice(0, 3) : [];
  const neck = hot[0] && hot[0].pct >= 25 ? hot[0].id : undefined;
  const findings = p.nodes.flatMap((n) => n.warnings.map((w) => judge(n, w, p.dbms, sh?.[n.id])))
    .sort((a, b) => RANK[a.sev] - RANK[b.sev] || (b.pct ?? 0) - (a.pct ?? 0));
  const level = findings.some((f) => f.sev === "bad") ? "bad" : findings.some((f) => f.sev === "warn" && (f.pct === undefined || f.pct >= 10)) ? "look" : "good";
  const reads = p.nodes.filter((n) => !n.children.length).map(readOf);
  const read = reads.some((r) => r !== undefined) ? sum(reads) : undefined;
  return { level, headline: headline(p, level, by, hot, findings), by, hot, neck, findings, read, returned: p.root.rows ?? p.root.estRows };
}

function headline(p: Plan, level: Diagnosis["level"], by: Metric | undefined, hot: Diagnosis["hot"], findings: Finding[]): string {
  const worst = findings[0] && findings[0].sev !== "info" ? findings[0] : undefined;
  const lower = (s: string) => s.charAt(0).toLowerCase() + s.slice(1);
  if (!hot.length) return worst ? `${nameOf(p.nodes[worst.id])}: ${lower(worst.title)}.` : "Nothing in this plan stands out.";
  const top = p.nodes[hot[0].id];
  const where = `${fmtPct(hot[0].pct)} of the ${by === "time" ? "time" : "cost"} goes into ${nameOf(top)}`;
  const there = findings.find((f) => f.id === top.id && f.sev !== "info");
  if (there) return `${where} — ${lower(there.title)}.`;
  if (worst) return `${where}. The worst problem is elsewhere: ${lower(worst.title)} at ${nameOf(p.nodes[worst.id])}.`;
  return level === "good" ? `${where}, and nothing looks wrong — it is the work the query asks for.` : `${where}.`;
}

// ---------------------------------------------------------------- PostgreSQL

const PG_BLOCKS = ["Shared Hit Blocks", "Shared Read Blocks", "Local Hit Blocks", "Local Read Blocks", "Temp Read Blocks", "Temp Written Blocks"];

function pgJson(v: unknown): Parsed {
  let top: unknown = v;
  while (Array.isArray(top)) top = top[0];
  const plan = isRec(top) && isRec(top.Plan) ? top.Plan : top;
  if (!isRec(top) || !isRec(plan) || !("Node Type" in plan)) throw new Error("No “Plan” with a “Node Type” here — paste the output of EXPLAIN (FORMAT JSON) ….");
  return { root: pgNode(plan), planningMs: num(top["Planning Time"]), executionMs: num(top["Execution Time"]) };
}

function pgOn(rel?: string, alias?: string, index?: string): string | undefined {
  let on = rel ? rel + (alias && alias !== rel ? " as " + alias : "") : alias;
  if (index) on = on ? `${on} using ${index}` : index;
  return on;
}

function filterWarn(n: PlanNode, removed: number, kept?: number) {
  if (kept === undefined || removed <= 1000 || removed < 9 * kept) return;
  n.warnings.push(`The filter throws away ${fmtPct((removed / (removed + kept)) * 100)} of the rows it reads — an index may help`);
}

function pgNode(p: Rec): PlanNode {
  const loops = num(p["Actual Loops"]);
  const k = loops ?? 1;
  const keys = (x: unknown) => (Array.isArray(x) ? "by " + x.join(", ") : undefined);
  const cond = str(p["Hash Cond"]) ?? str(p["Merge Cond"]) ?? str(p["Join Filter"]);
  const join = str(p["Join Type"]);
  const n = mk(String(p["Node Type"]), {
    on: pgOn(str(p["Relation Name"]) ?? str(p["Function Name"]) ?? str(p["CTE Name"]), str(p.Alias), str(p["Index Name"])),
    detail: join ? `${join} join${cond ? " on " + cond : ""}` : str(p["Index Cond"]) ?? str(p["Recheck Cond"]) ?? str(p.Filter) ?? keys(p["Sort Key"]) ?? keys(p["Group Key"]) ?? str(p["Subplan Name"]),
    cost: num(p["Total Cost"]),
    loops,
    estRows: times(num(p["Plan Rows"]), Math.max(k, 1)),
    rows: times(num(p["Actual Rows"]), k),
    time: times(num(p["Actual Total Time"]), k),
  });
  if (PG_BLOCKS.some((b) => p[b] !== undefined)) n.bytes = sum(PG_BLOCKS.map((b) => num(p[b]))) * 8192;
  if (loops === 0) n.props.push(["Executed", "never"]);
  const removed = num(p["Rows Removed by Filter"]);
  if (removed !== undefined) filterWarn(n, removed, num(p["Actual Rows"]));
  if (/external/i.test(str(p["Sort Method"]) ?? "")) n.warnings.push("Sort spilled to disk — raise work_mem");
  const batches = num(p["Hash Batches"]);
  if (batches !== undefined && batches > 1) n.warnings.push(`Hash spilled to disk in ${batches} batches — raise work_mem`);
  addProps(n, p, new Set(["Node Type", "Plans"]));
  n.children = Array.isArray(p.Plans) ? p.Plans.filter(isRec).map(pgNode) : [];
  return n;
}

/** A node line of the text format: its label, (cost=… rows=… width=…), (actual time=… rows=… loops=…) or (never executed) —
 *  as one match's groups: 1 the label, 2-4 the cost and rows, 5-8 the actual time, rows and loops, 9 "never executed". */
function pgLine(body: string): (string | undefined)[] {
  const est = /\(cost=(\d+(?:\.\d+)?)\.\.(\d+(?:\.\d+)?) rows=(\d+(?:\.\d+)?) width=\d+\)/.exec(body);
  const act = /\((?:actual (?:time=(\d+(?:\.\d+)?)\.\.(\d+(?:\.\d+)?) )?rows=(\d+(?:\.\d+)?) loops=(\d+)|(never executed))\)/.exec(body);
  const cut = Math.min(est?.index ?? body.length, act?.index ?? body.length);
  return [body, body.slice(0, cut).trimEnd(), est?.[1], est?.[2], est?.[3], act?.[1], act?.[2], act?.[3], act?.[4], act?.[5]];
}

function pgText(s: string): Parsed {
  let root: PlanNode | undefined, last: PlanNode | undefined, planningMs: number | undefined, executionMs: number | undefined;
  const stack: { n: PlanNode; at: number }[] = [];
  for (const line of s.split("\n")) {
    const body = line.trim();
    if (!body) continue;
    const t = /^(Planning [Tt]ime|Execution [Tt]ime|Total runtime):\s*([\d.]+)/.exec(body);
    if (t) { if (t[1].startsWith("Planning")) planningMs = +t[2]; else executionMs = +t[2]; continue; }
    const arrow = body.startsWith("->");
    if (arrow || !root) {
      const at = line.search(/\S/);
      const n = pgTextNode(arrow ? body.slice(2).trim() : body);
      while (stack.length && stack[stack.length - 1].at >= at) stack.pop();
      if (stack.length) stack[stack.length - 1].n.children.push(n);
      else if (!root) root = n;
      else continue;
      stack.push({ n, at });
      last = n;
      continue;
    }
    // the plan's own sections (Planning: Buffers…, JIT:, Settings:): not a node's
    if (/^(Planning|JIT|Settings|Query Identifier|Trigger\b)/.test(body) && line.search(/\S/) <= 1) { last = undefined; continue; }
    const kv = /^([A-Za-z][\w /-]*):(\s.*)$/.exec(body);
    if (last && kv) pgTextProp(last, kv[1], kv[2].trimStart());
  }
  if (!root) throw new Error("No plan here — paste what EXPLAIN prints.");
  return { root, planningMs, executionMs };
}

function pgTextNode(body: string): PlanNode {
  const h = pgLine(body);
  const label = h[1] ?? body;
  const lm = /^(.*?)(?: using (\S+))?(?: on (.+))?$/.exec(label);
  let type = lm?.[1] || label;
  let join: string | undefined;
  const jm = /^(.*?) ?(Left|Right|Full|Semi|Anti|Right Semi|Right Anti) Join$/.exec(type);
  if (jm) { type = jm[1] === "Nested Loop" ? jm[1] : `${jm[1]} Join`; join = jm[2]; }
  else if (/ Join$|^Nested Loop$/.test(type)) join = "Inner";
  const [rel, alias] = (lm?.[3] ?? "").split(/\s+/);
  const n = mk(type, { on: pgOn(rel || undefined, alias, lm?.[2]), detail: join ? `${join} join` : undefined });
  if (h?.[3] !== undefined) n.cost = +h[3];
  const loops = h?.[9] ? 0 : h?.[8] !== undefined ? +h[8] : undefined;
  const k = loops ?? 1;
  n.loops = loops;
  if (h?.[4] !== undefined) n.estRows = +h[4] * Math.max(k, 1);
  if (h?.[7] !== undefined) n.rows = +h[7] * k;
  if (h?.[6] !== undefined) n.time = +h[6] * k;
  if (loops === 0) { n.rows = 0; n.props.push(["Executed", "never"]); }
  n.props.push(["Line", body]);
  return n;
}

function pgTextProp(n: PlanNode, k: string, v: string) {
  n.props.push([k, v]);
  if (/^(Hash Cond|Merge Cond|Join Filter)$/.test(k) && n.detail?.endsWith(" join")) n.detail += " on " + v;
  else if (!n.detail && /^(Index Cond|Recheck Cond|Filter|One-Time Filter)$/.test(k)) n.detail = v;
  else if (!n.detail && /^(Sort Key|Group Key|Presorted Key)$/.test(k)) n.detail = "by " + v;
  if (k === "Buffers") {
    let b = 0;
    for (const m of v.matchAll(/(?:hit|read|written)=(\d+)/g)) b += +m[1];
    n.bytes = (n.bytes ?? 0) + b * 8192;
  }
  if (k === "Rows Removed by Filter") filterWarn(n, +v, n.rows === undefined ? undefined : n.rows / Math.max(n.loops ?? 1, 1));
  if (k === "Sort Method" && /external/i.test(v)) n.warnings.push("Sort spilled to disk — raise work_mem");
  const b = /Batches: (\d+)/.exec(v);
  if (k === "Buckets" && b && +b[1] > 1) n.warnings.push(`Hash spilled to disk in ${b[1]} batches — raise work_mem`);
}

// ---------------------------------------------------------------- MySQL / MariaDB

const ACCESS = new Map([
  ["ALL", "Full table scan"], ["index", "Full index scan"], ["range", "Index range scan"], ["ref", "Index lookup"], ["eq_ref", "Unique key lookup"],
  ["const", "Constant row"], ["system", "System table"], ["ref_or_null", "Index lookup (or NULL)"], ["index_merge", "Index merge"],
  ["fulltext", "Fulltext index"], ["unique_subquery", "Unique subquery"], ["index_subquery", "Index subquery"],
]);
const MY_OPS = new Map([
  ["ordering_operation", "Sort"], ["grouping_operation", "Group"], ["duplicates_removal", "Distinct"], ["windowing", "Window"],
  ["buffer_result", "Buffer result"], ["union_result", "Union"], ["materialized_from_subquery", "Materialize"],
  ["filesort", "Sort"], ["temporary_table", "Temporary table"], ["read_sorted_file", "Read sorted file"], ["block-nl-join", "Block nested loop join"],
]);
const MY_SUBS = ["query_specifications", "attached_subqueries", "optimized_away_subqueries", "select_list_subqueries", "having_subqueries", "order_by_subqueries", "group_by_subqueries", "subqueries"];
const MY_SKIP = new Set(["table", "nested_loop", "query_block", ...MY_SUBS, ...MY_OPS.keys()]);

function myJson(v: unknown): Parsed {
  const qb = isRec(v) ? v.query_block : undefined;
  if (!isRec(qb)) throw new Error("No “query_block” here — paste the output of EXPLAIN FORMAT=JSON ….");
  return { root: myBlock(qb) };
}

function myBlock(qb: Rec): PlanNode {
  const n = mk(qb.select_id !== undefined ? `Query block #${text(qb.select_id)}` : "Query block", {
    cost: num(isRec(qb.cost_info) ? qb.cost_info.query_cost : undefined),
    time: num(qb.r_total_time_ms),
    detail: str(qb.message),
  });
  addProps(n, qb, MY_SKIP);
  n.children = myKids(qb);
  return n;
}

function myKids(o: Rec): PlanNode[] {
  const out: PlanNode[] = [];
  for (const [k, v] of Object.entries(o)) {
    const op = MY_OPS.get(k);
    if (k === "table" && isRec(v)) out.push(myTable(v));
    else if (k === "query_block" && isRec(v)) out.push(myBlock(v));
    else if (k === "nested_loop" && Array.isArray(v)) out.push(mk("Nested loop", { children: v.filter(isRec).flatMap(myKids) }));
    else if (MY_SUBS.includes(k) && Array.isArray(v)) out.push(...v.filter(isRec).flatMap(myKids));
    else if (op && isRec(v)) {
      const n = mk(op, { time: num(v.r_total_time_ms) });
      if (v.using_filesort) n.warnings.push("Filesort — no index gives this order");
      if (v.using_temporary_table) n.warnings.push("Uses a temporary table");
      addProps(n, v, MY_SKIP);
      n.children = myKids(v);
      out.push(n);
    }
  }
  return out;
}

function myTable(t: Rec): PlanNode {
  const access = str(t.access_type);
  const name = str(t.table_name), key = str(t.key);
  const loops = num(t.r_loops);
  const n = mk(access ? ACCESS.get(access) ?? access : "Table", {
    on: name ? name + (key ? " using " + key : "") : key,
    detail: str(t.attached_condition) ?? (Array.isArray(t.ref) ? "ref " + t.ref.join(", ") : undefined),
    estRows: num(t.rows_produced_per_join) ?? num(t.rows),
    rows: t.r_rows === undefined ? undefined : (num(t.r_rows) ?? 0) * (loops ?? 1),
    loops,
    time: num(t.r_total_time_ms) ?? num(t.r_table_time_ms),
  });
  const ci = isRec(t.cost_info) ? t.cost_info : undefined;
  // prefix_cost is the join's running total, not this table's: its own is read + eval
  if (ci && (ci.read_cost !== undefined || ci.eval_cost !== undefined)) n.selfCost = (num(ci.read_cost) ?? 0) + (num(ci.eval_cost) ?? 0);
  if (ci) for (const [k, v] of Object.entries(ci)) n.props.push([k.replace(/_/g, " "), text(v)]);
  if (access === "ALL") n.warnings.push("Full table scan");
  if (t.using_filesort) n.warnings.push("Filesort — no index gives this order");
  if (t.using_temporary_table) n.warnings.push("Uses a temporary table");
  if (t.using_join_buffer) n.warnings.push(`Join buffer (${text(t.using_join_buffer)}) — no index for this join`);
  addProps(n, t, new Set(["table_name", "access_type", "cost_info", ...MY_SKIP]));
  n.children = myKids(t);
  return n;
}

/** A number in MySQL's tree: 12, 0.35, 1.2e+06. */
const MY_N = String.raw`(\d+(?:\.\d+)?(?:e[+-]?\d+)?)`;
const MY_EST = new RegExp(String.raw`\(cost=${MY_N}(?:\.\.${MY_N})? rows=${MY_N}\)`);
const MY_ACT = new RegExp(String.raw`\(actual time=${MY_N}\.\.${MY_N} rows=${MY_N} loops=(\d+)\)`);

/** EXPLAIN FORMAT=TREE / EXPLAIN ANALYZE: "-> label (cost=… rows=…) (actual time=a..b rows=… loops=…)", nested by indent. */
function myTree(s: string): Parsed {
  let root: PlanNode | undefined, last: PlanNode | undefined;
  const stack: { n: PlanNode; at: number }[] = [];
  for (const line of s.split("\n")) {
    const m = /^(\s*)->(.*)$/.exec(line);
    if (!m) { if (last && line.trim()) last.detail = (last.detail ? last.detail + " " : "") + line.trim(); continue; }
    const body = m[2].trimStart();
    const n = mk("");
    const est = MY_EST.exec(body);
    const act = MY_ACT.exec(body);
    myLabel(n, body.replace(/\((?:cost=|actual |never executed)[^)]*\)/g, "").trim());
    const loops = act ? +act[4] : /\(never executed\)/.test(body) ? 0 : undefined;
    const k = loops ?? 1;
    n.loops = loops;
    if (est) { n.cost = +(est[2] ?? est[1]); n.estRows = +est[3] * Math.max(k, 1); }
    if (act) { n.rows = +act[3] * k; n.time = +act[2] * k; }
    else if (loops === 0) { n.rows = 0; n.time = 0; }
    n.props.push(["Line", body.trim()]);
    if (n.type === "Table scan" && !(n.on ?? "").startsWith("<temporary>")) n.warnings.push("Full table scan");
    if (/temporary table/i.test(body)) n.warnings.push("Uses a temporary table");
    const at = m[1].length;
    while (stack.length && stack[stack.length - 1].at >= at) stack.pop();
    if (stack.length) stack[stack.length - 1].n.children.push(n);
    else if (!root) root = n;
    else continue;
    stack.push({ n, at });
    last = n;
  }
  if (!root) throw new Error("No plan here — paste the output of EXPLAIN FORMAT=JSON …, or of EXPLAIN ANALYZE ….");
  return { root };
}

function myLabel(n: PlanNode, label: string) {
  let m = /^([A-Za-z][\w -]*):(\s.*)$/.exec(label); // Filter: (…), Sort: a DESC
  if (m) { n.type = m[1]; n.detail = m[2].trimStart(); return; }
  m = /^(.*? join) (\(.*\))$/i.exec(label); // Inner hash join (a = b)
  if (m) { n.type = m[1]; n.detail = m[2]; return; }
  // Index lookup on o using idx (x = y): cut at " on " and " using " (a regex with .* on both ends backtracks)
  const at = label.indexOf(" on ");
  const rest = at < 0 ? "" : label.slice(at + 4);
  if (rest && !/^\s/.test(rest)) {
    const sp = rest.indexOf(" ");
    let after = sp < 0 ? "" : rest.slice(sp);
    const u = /^ using (\S+)/.exec(after);
    if (u) after = after.slice(u[0].length);
    n.type = label.slice(0, at);
    n.on = (sp < 0 ? rest : rest.slice(0, sp)) + (u ? " using " + u[1] : "");
    n.detail = after.trim() || undefined;
    return;
  }
  n.type = label;
}

// ---------------------------------------------------------------- SQL Server

const MS_WARN = new Map([
  ["SpillToTempDb", "Spilled to tempdb"], ["SortSpillDetails", "Sort spilled to tempdb"], ["HashSpillDetails", "Hash spilled to tempdb"],
  ["NoJoinPredicate", "No join predicate — a cartesian product"], ["ColumnsWithNoStatistics", "Columns without statistics"],
  ["PlanAffectingConvert", "An implicit conversion affects the plan"], ["UnmatchedIndexes", "An index in a hint couldn't be used"],
  ["MemoryGrantWarning", "The memory grant is off"],
]);
const unbracket = (s?: string | null) => s?.replace(/[[\]]/g, "") ?? "";

/** The operator's own elements: not those of the operators under it. */
function own(op: Element): Element[] {
  const out: Element[] = [];
  const walk = (el: Element) => { for (const c of Array.from(el.children)) { if (c.localName === "RelOp") continue; out.push(c); walk(c); } };
  walk(op);
  return out;
}
/** The operators right under an element. */
function childOps(el: Element): Element[] {
  const out: Element[] = [];
  for (const c of Array.from(el.children)) { if (c.localName === "RelOp") out.push(c); else out.push(...childOps(c)); }
  return out;
}

function msXml(s: string): Parsed {
  const doc = new DOMParser().parseFromString(s, "application/xml");
  if (doc.getElementsByTagName("parsererror").length) throw new Error("This isn't valid showplan XML — copy all of it (in SSMS: right-click the plan › Show Execution Plan XML).");
  const roots: PlanNode[] = [];
  for (const qp of Array.from(doc.getElementsByTagName("QueryPlan"))) {
    const top = childOps(qp)[0];
    if (!top) continue;
    const n = msOp(top);
    const st = qp.parentElement?.getAttribute("StatementText");
    if (st) n.props.unshift(["Statement", st.trim()]);
    for (const g of Array.from(qp.getElementsByTagName("MissingIndexGroup"))) {
      const impact = num(g.getAttribute("Impact"));
      for (const mi of Array.from(g.getElementsByTagName("MissingIndex"))) {
        const cols = Array.from(mi.getElementsByTagName("Column")).map((c) => unbracket(c.getAttribute("Name"))).join(", ");
        n.warnings.push(`Missing index on ${unbracket(mi.getAttribute("Table"))} (${cols})${impact !== undefined ? ` — ${Math.round(impact)}% better` : ""}`);
      }
    }
    roots.push(n);
  }
  if (!roots.length) throw new Error("No query plan (RelOp) in this XML — paste a showplan: SET SHOWPLAN_XML ON, or the plan's XML from SSMS.");
  return { root: roots.length === 1 ? roots[0] : mk("Batch", { children: roots }) };
}

function msOp(op: Element): PlanNode {
  const a = (k: string) => op.getAttribute(k) ?? undefined;
  const n = mk(a("PhysicalOp") ?? "Operator", { estRows: num(a("EstimateRows")), cost: num(a("EstimatedTotalSubtreeCost")) });
  const mine = own(op);
  const obj = mine.find((e) => e.localName === "Object");
  if (obj) {
    const t = [obj.getAttribute("Schema"), obj.getAttribute("Table")].filter(Boolean).map(unbracket).join(".");
    const idx = unbracket(obj.getAttribute("Index")), al = unbracket(obj.getAttribute("Alias"));
    n.on = t + (al ? ` as ${al}` : "") + (idx ? ` using ${idx}` : "") || undefined;
  }
  const pred = mine.find((e) => ["Predicate", "SeekPredicates", "SeekPredicateNew", "ProbeResidual"].includes(e.localName));
  const cond = pred?.getElementsByTagName("ScalarOperator")[0]?.getAttribute("ScalarString") ?? undefined;
  const logical = a("LogicalOp");
  n.detail = [logical !== n.type ? logical : undefined, cond].filter(Boolean).join(" · ") || undefined;
  const rt = mine.filter((e) => e.localName === "RunTimeCountersPerThread");
  if (rt.length) {
    const all = (k: string) => rt.map((e) => num(e.getAttribute(k)));
    const execs = sum(all("ActualExecutions"));
    n.rows = sum(all("ActualRows"));
    n.loops = execs;
    const el = all("ActualElapsedms").filter((x): x is number => x !== undefined);
    if (el.length) n.time = Math.max(...el);
    if (n.estRows !== undefined) n.estRows *= Math.max(1, execs);
    const reads = sum(all("ActualLogicalReads"));
    if (reads) n.bytes = reads * 8192;
  }
  for (const w of mine.filter((e) => e.localName === "Warnings")) {
    for (const at of Array.from(w.attributes)) if (at.value === "true" || at.value === "1") n.warnings.push(MS_WARN.get(at.name) ?? at.name);
    for (const c of Array.from(w.children)) n.warnings.push(MS_WARN.get(c.localName) ?? c.localName);
  }
  if (n.type === "Table Scan") n.warnings.push("Full table scan — no index used");
  if (n.type === "Key Lookup" || n.type === "RID Lookup") n.warnings.push("A lookup per row — a covering index avoids it");
  for (const at of Array.from(op.attributes)) n.props.push([at.name, at.value]);
  n.children = childOps(op).map(msOp);
  return n;
}

// ---------------------------------------------------------------- MongoDB

const MG_KIDS = ["inputStage", "inputStages", "outerStage", "innerStage", "thenStage", "elseStage", "shards"];

function mongo(v: unknown): Parsed {
  const o = Array.isArray(v) ? v[0] : v;
  if (!isRec(o)) throw new Error("Paste the JSON explain() prints — db.orders.find({ … }).explain(\"executionStats\").");
  return { root: mgTop(o), executionMs: num(isRec(o.executionStats) ? o.executionStats.executionTimeMillis : undefined) };
}

function mgTop(o: Rec): PlanNode {
  // an aggregation: its stages one after another — each one's input is the stage before
  if (Array.isArray(o.stages)) {
    let prev: PlanNode | undefined;
    for (const s of o.stages.filter(isRec)) {
      const k = Object.keys(s).find((x) => x.startsWith("$"));
      const body = k ? s[k] : undefined;
      const n = k === "$cursor" && isRec(body) ? mgTop(body) : mk(k ?? "stage", { detail: body === undefined ? undefined : compact(body), rows: num(s.nReturned), time: num(s.executionTimeMillisEstimate) });
      if (prev) n.children.push(prev);
      prev = n;
    }
    if (prev) return prev;
  }
  if (isRec(o.shards)) {
    const n = mk("Shards");
    for (const [name, s] of Object.entries(o.shards)) if (isRec(s)) { const c = mgTop(s); c.props.unshift(["shard", name]); n.children.push(c); }
    return n;
  }
  const qp = isRec(o.queryPlanner) ? o.queryPlanner : o;
  const ex = isRec(o.executionStats) ? o.executionStats : undefined;
  const wp = isRec(qp.winningPlan) ? qp.winningPlan : undefined;
  const plan = (ex && isRec(ex.executionStages) ? ex.executionStages : undefined) ?? (wp && isRec(wp.queryPlan) ? wp.queryPlan : wp) ?? (str(o.stage) ? o : undefined);
  if (!plan) throw new Error("No winningPlan or executionStages here — paste everything explain() prints.");
  const n = mgStage(plan);
  if (str(qp.namespace)) n.props.unshift(["namespace", String(qp.namespace)]);
  if (isRec(qp.parsedQuery)) n.props.push(["parsedQuery", compact(qp.parsedQuery)]);
  if (Array.isArray(qp.rejectedPlans)) n.props.push(["rejectedPlans", String(qp.rejectedPlans.length)]);
  if (ex) for (const k of ["nReturned", "executionTimeMillis", "totalKeysExamined", "totalDocsExamined"]) if (ex[k] !== undefined) n.props.push([k, text(ex[k])]);
  if (n.time === undefined) n.time = num(ex?.executionTimeMillis);
  return n;
}

function mgStage(s: Rec): PlanNode {
  if (s.stage === undefined && s.shardName !== undefined) { // one shard's part of a sharded plan
    const inner = [s.executionStages, s.winningPlan].find(isRec);
    const c = inner ? mgStage(isRec(inner.queryPlan) ? inner.queryPlan : inner) : mk("SHARD");
    c.props.unshift(["shard", text(s.shardName)]);
    return c;
  }
  const idx = str(s.indexName);
  const n = mk(str(s.stage) ?? "STAGE", {
    on: idx ? idx + (isRec(s.keyPattern) ? " " + compact(s.keyPattern) : "") : undefined,
    detail: isRec(s.filter) && Object.keys(s.filter).length ? compact(s.filter) : isRec(s.sortPattern) ? "by " + compact(s.sortPattern) : isRec(s.indexBounds) ? compact(s.indexBounds) : undefined,
    rows: num(s.nReturned),
    time: num(s.executionTimeMillisEstimate),
  });
  const docs = num(s.docsExamined);
  if (n.type === "COLLSCAN") n.warnings.push("Collection scan — no index used");
  if (n.type === "SORT") n.warnings.push(s.usedDisk ? "Sort spilled to disk" : "In-memory sort — an index in this order avoids it");
  if (docs !== undefined && docs > 1000 && docs > 10 * Math.max(n.rows ?? 0, 1)) n.warnings.push(`Examined ${fmtNum(docs)} documents to return ${fmtNum(n.rows ?? 0)}`);
  addProps(n, s, new Set([...MG_KIDS, "stage", "slotBasedPlan"]));
  for (const k of MG_KIDS) {
    const c = s[k];
    if (isRec(c)) n.children.push(mgStage(c));
    else if (Array.isArray(c)) n.children.push(...c.filter(isRec).map(mgStage));
  }
  return n;
}

// ---------------------------------------------------------------- Oracle

/** 14, 1K, 2M — K: 1000 (rows) or 1024 (bytes). */
function oraNum(v: string | undefined, k: number): number | undefined {
  const m = /^([\d.]+)\s*([KMGTP])?/i.exec(v?.trim() ?? "");
  if (!m) return undefined;
  return +m[1] * k ** (m[2] ? "KMGTP".indexOf(m[2].toUpperCase()) + 1 : 0);
}
const oraTime = (v?: string) => {
  const m = /^(\d+):(\d+):(\d+(?:\.\d+)?)$/.exec(v?.trim() ?? "");
  return m ? ((+m[1] * 60 + +m[2]) * 60 + +m[3]) * 1000 : undefined;
};

/** DBMS_XPLAN's table: | Id | Operation (indented by depth) | Name | Rows | Bytes | Cost (%CPU) | Time | (A-Rows, A-Time, Buffers with ALLSTATS), and its Predicate Information. */
function oraText(s: string): Parsed {
  let cols: string[] | undefined;
  const rows: { id: number; depth: number; c: Map<string, string> }[] = [];
  const preds = new Map<number, string[]>();
  let inPred = false, predAt: number | undefined;
  for (const line of s.split("\n")) {
    const t = line.trim();
    if (t.startsWith("|")) {
      const cells = t.replace(/^\||\|$/g, "").split("|");
      if (!cols) { if (cells[0].trim() === "Id") cols = cells.map((x) => x.trim()); continue; }
      const id = Number.parseInt(cells[0].replace(/[*\s]/g, ""), 10);
      if (Number.isNaN(id)) continue;
      const op = cells[1] ?? "";
      const names = cols;
      rows.push({ id, depth: op.length - op.trimStart().length, c: new Map(names.map((k, i) => [k, (cells[i] ?? "").trim()])) });
      continue;
    }
    if (/^Predicate Information/i.test(t)) { inPred = true; continue; }
    if (/^(Column Projection|Note|Hint Report|Query Block Name)/i.test(t)) { inPred = false; continue; }
    if (!inPred || !t) continue;
    const m = /^(\d+)\s+-(\s.*)$/.exec(t);
    if (m) { predAt = +m[1]; preds.set(predAt, [...(preds.get(predAt) ?? []), m[2].trimStart()]); }
    else if (predAt !== undefined) {
      const l = preds.get(predAt)!;
      if (/^(access|filter|storage)\(/.test(t)) l.push(t); else l[l.length - 1] += " " + t;
    }
  }
  if (!cols || !rows.length) throw new Error("No plan table here — paste what DBMS_XPLAN.DISPLAY prints (the table with Id | Operation | Name …).");
  let root: PlanNode | undefined;
  const stack: { n: PlanNode; depth: number }[] = [];
  for (const r of rows) {
    const n = oraNode(r.c, preds.get(r.id));
    while (stack.length && stack[stack.length - 1].depth >= r.depth) stack.pop();
    if (stack.length) stack[stack.length - 1].n.children.push(n);
    else if (!root) root = n;
    else root.children.push(n);
    stack.push({ n, depth: r.depth });
  }
  return { root: root! };
}

function oraNode(c: Map<string, string>, preds?: string[]): PlanNode {
  const starts = oraNum(c.get("Starts"), 1000);
  const n = mk(c.get("Operation") ?? "", {
    on: c.get("Name") || undefined,
    detail: preds?.join(" · "),
    estRows: times(oraNum(c.get("E-Rows") ?? c.get("Rows"), 1000), starts || 1),
    rows: oraNum(c.get("A-Rows"), 1000),
    loops: starts,
    cost: oraNum(c.get("Cost (%CPU)") ?? c.get("Cost"), 1000),
    time: oraTime(c.get("A-Time")),
  });
  const buffers = oraNum(c.get("Buffers"), 1000);
  if (buffers !== undefined) n.bytes = buffers * 8192;
  if (/TABLE ACCESS (STORAGE )?FULL/.test(n.type)) n.warnings.push("Full table scan");
  if (/CARTESIAN/.test(n.type)) n.warnings.push("Cartesian product — a join without a condition");
  const temp = c.get("Used-Tmp") || c.get("TempSpc");
  if (temp) n.warnings.push(`Uses TEMP space (${temp})`);
  for (const [k, v] of c) if (v && k !== "Id") n.props.push([k, v]);
  for (const p of preds ?? []) n.props.push(["Predicate", p]);
  return n;
}

// ---------------------------------------------------------------- ClickHouse

function chJson(v: unknown): Parsed {
  let top: unknown = v;
  while (Array.isArray(top)) top = top[0];
  const p = isRec(top) && isRec(top.Plan) ? top.Plan : top;
  if (!isRec(p) || !("Node Type" in p)) throw new Error("No “Plan” here — paste the output of EXPLAIN json = 1, indexes = 1 … (FORMAT TSVRaw keeps it readable).");
  return { root: chNode(p) };
}

function chNode(p: Rec): PlanNode {
  const n = mk(String(p["Node Type"]));
  const d = str(p.Description);
  if (/^ReadFrom/.test(n.type) && d) n.on = d; else n.detail = d;
  for (const ix of Array.isArray(p.Indexes) ? p.Indexes.filter(isRec) : []) {
    const sp = num(ix["Selected Parts"]), ip = num(ix["Initial Parts"]), sg = num(ix["Selected Granules"]), ig = num(ix["Initial Granules"]);
    const keys = Array.isArray(ix.Keys) ? ix.Keys.join(", ") : "";
    n.props.push([`${text(ix.Type)} index`, [keys && `keys ${keys}`, sp !== undefined && `parts ${sp}/${ip}`, sg !== undefined && `granules ${sg}/${ig}`, str(ix.Condition) && `condition ${ix.Condition}`].filter(Boolean).join(" · ")]);
    if (ix.Type === "PrimaryKey" && sg !== undefined && ig !== undefined && ig > 1 && sg === ig) n.warnings.push(`The primary key skips nothing — every granule (${fmtNum(ig)}) is read`);
  }
  addProps(n, p, new Set(["Node Type", "Description", "Plans", "Indexes"]));
  n.children = Array.isArray(p.Plans) ? p.Plans.filter(isRec).map(chNode) : [];
  return n;
}

/** EXPLAIN's text: "Name (description)" nested by indent; "Key: value" lines and Indexes: blocks belong to the node above. */
function chText(s: string): Parsed {
  let root: PlanNode | undefined, last: PlanNode | undefined, section = -1, ix = "";
  const stack: { n: PlanNode; at: number }[] = [];
  for (const line of s.split("\n")) {
    const body = line.trim();
    if (!body) continue;
    const at = line.search(/\S/);
    if (section >= 0 && at > section && last) { // inside a node's Indexes: block
      if (/^[A-Z]\w*$/.test(body)) ix = body;
      const g = /^Granules:\s*(\d+)\/(\d+)/.exec(body);
      if (g && ix === "PrimaryKey" && g[1] === g[2] && +g[2] > 1) last.warnings.push(`The primary key skips nothing — every granule (${fmtNum(+g[2])}) is read`);
      const p = last.props[last.props.length - 1];
      p[1] += (p[1] ? " · " : "") + body;
      continue;
    }
    section = -1;
    const kv = /^([A-Z][\w ]*):(.*)$/.exec(body);
    if (kv && last) { const v = kv[2].trimStart(); last.props.push([kv[1], v]); if (!v) { section = at; ix = ""; } continue; }
    const m = /^(\w+)(?:\s+\((.*)\))?$/.exec(body);
    if (!m) continue;
    const n = mk(m[1]);
    if (/^ReadFrom/.test(n.type) && m[2]) n.on = m[2]; else n.detail = m[2];
    while (stack.length && stack[stack.length - 1].at >= at) stack.pop();
    if (stack.length) stack[stack.length - 1].n.children.push(n);
    else if (!root) root = n;
    else continue;
    stack.push({ n, at });
    last = n;
  }
  if (!root) throw new Error("No plan here — paste what EXPLAIN prints (EXPLAIN json = 1, indexes = 1 … reads best).");
  return { root };
}

// ---------------------------------------------------------------- SQLite

/** EXPLAIN QUERY PLAN: rows (id, parent, detail) — as JSON or "id|parent|notused|detail" — or the sqlite3 shell's |-- tree. */
function sqlite(v: unknown, s: string): Parsed {
  const root = mk("QUERY PLAN");
  let rows: Rec[] | undefined = Array.isArray(v) ? v.filter(isRec) : undefined;
  if (!rows) {
    const pipes = s.split("\n").map((l) => l.split("|")).filter((p) => p.length >= 4 && /^\s*\d+\s*$/.test(p[0]) && /^\s*\d+\s*$/.test(p[1]));
    if (pipes.length) rows = pipes.map((p) => ({ id: +p[0], parent: +p[1], detail: p.slice(3).join("|").trim() }));
  }
  if (rows) {
    const byId = new Map<number, PlanNode>();
    for (const r of rows) {
      const n = sqNode(String(r.detail ?? ""));
      (byId.get(num(r.parent) ?? 0) ?? root).children.push(n);
      byId.set(num(r.id) ?? -1, n);
    }
  } else {
    const at: PlanNode[] = [root]; // at[d]: the last node at depth d
    for (const line of s.split("\n")) {
      const m = /^([ |`]*?)(?:\|--|`--)(.*)$/.exec(line);
      const t = line.trim();
      if (!m && (!t || /^QUERY PLAN$/i.test(t))) continue;
      const depth = m ? Math.floor(m[1].length / 3) + 1 : 1;
      const n = sqNode((m ? m[2] : t).trim());
      at[Math.min(depth - 1, at.length - 1)].children.push(n);
      at.length = depth;
      at[depth] = n;
    }
  }
  if (!root.children.length) throw new Error("No plan here — paste what EXPLAIN QUERY PLAN prints.");
  return { root };
}

function sqNode(d: string): PlanNode {
  const m = /^(SCAN|SEARCH)\s+(?:TABLE\s+)?(\S+(?:\s+AS\s+\S+)?)(?:\s(.*))?$/i.exec(d);
  const rest = m?.[3]?.trimStart();
  const n = m ? mk(m[1].toUpperCase(), { on: m[2], detail: rest }) : mk(d);
  if (m && /^SCAN$/i.test(m[1]) && !/INDEX/i.test(rest ?? "") && !/^CONSTANT/i.test(m[2])) n.warnings.push("Full table scan");
  if (/TEMP B-TREE/i.test(d)) n.warnings.push("Temporary B-tree — sorts or groups without an index");
  if (/AUTOMATIC (PARTIAL )?(COVERING )?INDEX/i.test(d)) n.warnings.push("SQLite builds an index for this query every time — create it");
  n.props.push(["Detail", d]);
  return n;
}

// ---------------------------------------------------------------- from the Database tool

export const DRIVER_DBMS: Partial<Record<DBDriver, Dbms>> = { postgres: "postgres", mysql: "mysql", sqlite: "sqlite", mongodb: "mongodb", clickhouse: "clickhouse" };
/** Engines that can run the statement for real rows and times. */
export const canAnalyze = (d: DBDriver) => d === "postgres" || d === "mysql" || d === "mongodb";

/** The EXPLAIN of a statement in its engine's dialect, in the form the parsers read best (analyze: it runs, for actual rows and
 *  times). A statement that explains itself already runs as it is. */
export function explainQuery(driver: DBDriver, q: string, analyze: boolean, version = ""): string {
  const s = q.trim().replace(/;\s*$/, "");
  if (/^(explain|analyze)\b/i.test(s) || /\.explain\(/.test(s)) return s;
  switch (driver) {
    case "postgres": return `EXPLAIN (FORMAT JSON${analyze ? ", ANALYZE, BUFFERS" : ""}) ${s}`;
    case "mysql": return /mariadb/i.test(version) ? `${analyze ? "ANALYZE" : "EXPLAIN"} FORMAT=JSON ${s}` : analyze ? `EXPLAIN ANALYZE ${s}` : `EXPLAIN FORMAT=JSON ${s}`;
    case "clickhouse": return `EXPLAIN json = 1, indexes = 1 ${s}`;
    case "sqlite": return `EXPLAIN QUERY PLAN ${s}`;
    case "mongodb": return `${s}.explain("${analyze ? "executionStats" : "queryPlanner"}")`;
    case "redis": case "elasticsearch": case "s3": return s; // no EXPLAIN
  }
}

/** A result of EXPLAIN as the text the parsers read: one column's cells as lines (a JSON document, a tree), else the rows as JSON. */
export function planOfResult(r: DBResult): string {
  if (r.columns.length === 1) return r.rows.map((row) => (typeof row[0] === "string" ? row[0] : JSON.stringify(row[0]))).join("\n");
  return JSON.stringify(r.rows.map((row) => Object.fromEntries(r.columns.map((c, i) => [c.name, row[i]]))));
}
