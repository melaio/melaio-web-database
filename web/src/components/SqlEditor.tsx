// The Database tool's query tabs: CodeMirror with the engine's SQL dialect
// (completions for keywords, the connection's tables, and the columns of the
// tables a statement names — read as they're asked for) — or, for MongoDB,
// mongosh commands (JavaScript; collections after db., methods after them).
// ⌘↵ runs (the selection when there is one); ⇧↵ or the ▶ beside a statement
// runs that statement alone. Text set from outside (the history) replaces it;
// a failed statement's error is marked where the engine says it is.
import { useEffect, useRef, type MutableRefObject } from "react";
import { Compartment, EditorState, RangeSetBuilder } from "@codemirror/state";
import { EditorView, GutterMarker, drawSelection, gutter, highlightActiveLine, keymap, lineNumbers, placeholder } from "@codemirror/view";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { bracketMatching, defaultHighlightStyle, indentOnInput, syntaxHighlighting } from "@codemirror/language";
import { autocompletion, closeBrackets, closeBracketsKeymap, completionKeymap, type CompletionContext } from "@codemirror/autocomplete";
import { setDiagnostics } from "@codemirror/lint";
import { MySQL, PostgreSQL, SQLDialect, SQLite, sql } from "@codemirror/lang-sql";
import { javascript, javascriptLanguage } from "@codemirror/lang-javascript";
import { oneDarkHighlightStyle } from "@codemirror/theme-one-dark";
import type { DBDriver } from "../lib/types";
import { useApp } from "../store/shell";

// ClickHouse's own dialect: its keywords (PREWHERE, FINAL, SAMPLE, ARRAY JOIN, SETTINGS, FORMAT…), # comments,
// backslash escapes, `identifiers` and "identifiers". Its functions, types and engines are case-sensitive: they
// come from CH_ITEMS below, as written, not upper-cased like the keywords.
const ClickHouseSQL = SQLDialect.define({
  keywords: "select from where prewhere final sample by group order limit offset with totals rollup cube having union all distinct array join left right inner outer full cross any all asof semi anti global paste using on as and or not in between like ilike is null case when then else end insert into values format settings create table database view materialized live dictionary if exists engine partition primary key ttl comment alter add drop modify column rename to update delete optimize deduplicate truncate attach detach system show describe desc explain use kill query mutation sync async grant revoke cluster interval asc nulls first last collate fill step interpolate qualify window over rows range unbounded preceding following current row exchange populate refresh empty codec default alias ephemeral materialize index type granularity projection constraint check assume freeze unfreeze fetch move replace clear tables databases processlist set except intersect exists",
  backslashEscapes: true,
  hashComments: true,
  identifierQuotes: "`\"",
});
const DIALECT = { postgres: PostgreSQL, mysql: MySQL, sqlite: SQLite, clickhouse: ClickHouseSQL };
// sql-formatter's languages; ClickHouse goes as plain SQL.
const FORMAT_LANG = { postgres: "postgresql", mysql: "mysql", sqlite: "sqlite", clickhouse: "sql" } as const;

/** Formats the selection, or all the text (sql-formatter, loaded the first time); the parameters stay as they are. */
async function formatIn(v: EditorView, driver?: DBDriver) {
  const s = v.state.selection.main;
  const from = s.empty ? 0 : s.from, to = s.empty ? v.state.doc.length : s.to;
  const text = v.state.sliceDoc(from, to);
  if (!text.trim()) return;
  if (text.length > 1_000_000) { useApp.getState().fail(new Error("Too long to format (over 1 MB).")); return; }
  try {
    const { format } = await import("sql-formatter");
    const pg = driver === "postgres" || !driver;
    const out = format(text, {
      language: FORMAT_LANG[(driver ?? "postgres") as keyof typeof FORMAT_LANG] ?? "sql", keywordCase: "upper", tabWidth: 2,
      paramTypes: { named: [":"], ...(pg ? { numbered: ["$"] as "$"[] } : { positional: true }), custom: [{ regex: String.raw`\$\{[A-Za-z_][\w.]*\}` }] },
    });
    if (v.state.sliceDoc(from, to) !== text) return; // typed into meanwhile
    v.dispatch({ changes: { from, to, insert: s.empty ? out : out.trimEnd() } });
  } catch (e) {
    useApp.getState().fail(new Error("Couldn't format it — " + (e instanceof Error ? e.message : String(e))));
  }
}

const COLL_METHODS = ["find", "findOne", "aggregate", "countDocuments", "estimatedDocumentCount", "distinct", "insertOne", "insertMany", "updateOne", "updateMany", "replaceOne", "deleteOne", "deleteMany", "createIndex", "dropIndex", "getIndexes", "drop", "stats"];
const CURSOR_METHODS = ["sort", "limit", "skip", "projection", "count"];
const DB_METHODS = ["getCollection", "runCommand", "adminCommand", "getCollectionNames", "createCollection", "createView", "stats", "dropDatabase"];
const fn = (label: string) => ({ label, type: "function", apply: label + "(" });

// ClickHouse's common functions (and table functions), types and table engines, as they are spelled.
const CH_FUNCTIONS = "count sum avg min max any anyLast argMin argMax uniq uniqExact uniqCombined uniqHLL12 groupArray groupUniqArray groupArraySample quantile quantiles quantileExact quantileTDigest median topK sumIf countIf avgIf minIf maxIf uniqIf argMaxIf sumState sumMerge uniqState uniqMerge countState countMerge " +
  "now now64 today yesterday toDate toDate32 toDateTime toDateTime64 toStartOfDay toStartOfHour toStartOfMinute toStartOfFiveMinutes toStartOfFifteenMinutes toStartOfWeek toStartOfMonth toStartOfQuarter toStartOfYear toStartOfInterval toMonday toYYYYMM toYYYYMMDD toYear toMonth toDayOfMonth toDayOfWeek toHour toMinute toSecond toUnixTimestamp fromUnixTimestamp dateDiff dateAdd dateSub date_trunc addDays addHours addMinutes addMonths subtractDays subtractHours formatDateTime parseDateTimeBestEffort parseDateTimeBestEffortOrNull toTimeZone timeSlot " +
  "toString toFixedString toInt8 toInt16 toInt32 toInt64 toUInt8 toUInt16 toUInt32 toUInt64 toFloat32 toFloat64 toDecimal32 toDecimal64 toDecimal128 toUUID toTypeName CAST accurateCastOrNull toInt64OrZero toInt64OrNull toFloat64OrZero toFloat64OrNull toDateOrNull toDateTimeOrNull toIntervalDay toIntervalHour toIntervalMinute " +
  "length lower upper lowerUTF8 upperUTF8 trim trimBoth trimLeft trimRight concat concatWithSeparator substring substringUTF8 position positionCaseInsensitive positionCaseInsensitiveUTF8 replaceAll replaceOne replaceRegexpAll replaceRegexpOne match extract extractAll splitByChar splitByString splitByRegexp arrayStringConcat startsWith endsWith leftPad rightPad reverse format base64Encode base64Decode hex unhex lengthUTF8 empty notEmpty domain cutQueryString extractURLParameter " +
  "JSONExtract JSONExtractString JSONExtractInt JSONExtractUInt JSONExtractFloat JSONExtractBool JSONExtractRaw JSONExtractKeys JSONHas JSONLength JSONType simpleJSONExtractString " +
  "array arrayJoin arrayMap arrayFilter arrayExists arrayAll arraySum arrayCount arrayDistinct arrayElement arraySort arrayReverseSort arrayReverse arraySlice arrayConcat arrayEnumerate arrayUniq arrayFlatten arrayZip has hasAny hasAll indexOf range emptyArrayString " +
  "if multiIf ifNull nullIf coalesce isNull isNotNull assumeNotNull toNullable greatest least " +
  "round floor ceil abs sqrt exp log log2 log10 pow intDiv modulo rand rand64 randCanonical " +
  "cityHash64 sipHash64 xxHash64 murmurHash3_64 MD5 SHA256 generateUUIDv4 rowNumberInAllBlocks " +
  "tuple tupleElement map mapKeys mapValues mapContains dictGet dictGetOrDefault dictHas " +
  "row_number rank dense_rank lagInFrame leadInFrame first_value last_value " +
  "version currentDatabase currentUser hostName uptime formatReadableSize formatReadableQuantity formatReadableTimeDelta bar sleep throwIf ignore " +
  "file url s3 s3Cluster remote remoteSecure cluster numbers generateRandom input merge mysql postgresql";
const CH_TYPES = "UInt8 UInt16 UInt32 UInt64 UInt128 UInt256 Int8 Int16 Int32 Int64 Int128 Int256 Float32 Float64 BFloat16 Decimal Decimal32 Decimal64 Decimal128 Decimal256 Bool String FixedString UUID Date Date32 DateTime DateTime64 Enum8 Enum16 LowCardinality Nullable Array Tuple Map Nested IPv4 IPv6 JSON Dynamic Variant Point Ring Polygon MultiPolygon LineString Nothing AggregateFunction SimpleAggregateFunction";
const CH_ENGINES = "MergeTree ReplacingMergeTree SummingMergeTree AggregatingMergeTree CollapsingMergeTree VersionedCollapsingMergeTree GraphiteMergeTree ReplicatedMergeTree ReplicatedReplacingMergeTree ReplicatedSummingMergeTree ReplicatedAggregatingMergeTree SharedMergeTree Distributed Memory Log TinyLog StripeLog Buffer Null Set Join Dictionary Merge File URL S3 Kafka MySQL PostgreSQL";
const CH_ITEMS = [
  ...CH_FUNCTIONS.split(" ").map(fn),
  ...CH_TYPES.split(" ").map((label) => ({ label, type: "type" })),
  ...CH_ENGINES.split(" ").map((label) => ({ label, type: "class", detail: "engine" })),
];
/** ClickHouse's functions, types and engines, completed as they are spelled. */
const chSource = (ctx: CompletionContext) => {
  const w = ctx.matchBefore(/\w+/);
  if (!w || (w.from === w.to && !ctx.explicit)) return null;
  return { from: w.from, options: CH_ITEMS, validFor: /^\w*$/ };
};

// The app's colors (light and dark alike) — CodeMirror's own defaults are light-only.
const sqlTheme = EditorView.theme({
  "&": { backgroundColor: "var(--bg-main)", color: "var(--fg)" },
  ".cm-content": { caretColor: "var(--brand)", padding: "6px 0" },
  ".cm-gutters": { backgroundColor: "var(--bg-main)", color: "var(--gutter)", border: "none" },
  ".cm-lineNumbers .cm-gutterElement": { padding: "0 10px 0 12px", minWidth: "32px" },
  ".cm-activeLine": { backgroundColor: "color-mix(in srgb, var(--brand) 6%, transparent)" },
  ".cm-activeLineGutter": { backgroundColor: "transparent", color: "var(--fg)" },
  ".cm-cursor": { borderLeftColor: "var(--brand)", borderLeftWidth: "2px" },
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection": { backgroundColor: "color-mix(in srgb, var(--brand) 22%, transparent) !important" },
  "&.cm-focused .cm-matchingBracket": { backgroundColor: "color-mix(in srgb, var(--brand) 20%, transparent)", outline: "1px solid color-mix(in srgb, var(--brand) 50%, transparent)" },
  "&.cm-focused .cm-nonmatchingBracket": { backgroundColor: "var(--danger-soft)" },
  ".cm-placeholder": { color: "var(--fg-3)" },
  ".cm-tooltip": { background: "var(--bg-raised)", color: "var(--fg)", border: "1px solid var(--border)", borderRadius: "8px", boxShadow: "var(--shadow)" },
  ".cm-tooltip-autocomplete ul li[aria-selected]": { background: "var(--brand-soft)", color: "var(--fg)" },
});
const isDark = () => document.documentElement.dataset.theme === "dark";
// darkTheme tells extensions' base themes (&light / &dark) which one applies.
const themeOf = (dark: boolean) => [syntaxHighlighting(dark ? oneDarkHighlightStyle : defaultHighlightStyle, { fallback: true }), EditorView.darkTheme.of(dark)];

/** Where a statement's text starts in seg, past leading spaces and comments (seg.length: nothing but those). */
function leadOf(seg: string, mongo: boolean): number {
  let i = 0;
  for (;;) {
    while (i < seg.length && /\s/.test(seg[i])) i++;
    if (seg.startsWith(mongo ? "//" : "--", i)) { const j = seg.indexOf("\n", i); if (j < 0) return seg.length; i = j + 1; continue; }
    if (seg.startsWith("/*", i)) { const j = seg.indexOf("*/", i + 2); if (j < 0) return seg.length; i = j + 2; continue; }
    return i;
  }
}

/** Past the end of the string, comment or $tag$ body that starts at i (its closing quote / newline included); i when none starts there. */
function skipFrom(doc: string, i: number, mongo: boolean): number {
  const c = doc[i];
  if (c === "'" || c === '"' || c === "`") {
    let j = i + 1;
    while (j < doc.length && doc[j] !== c) j += doc[j] === "\\" ? 2 : 1;
    return j + 1;
  }
  if ((!mongo && c === "-" && doc[i + 1] === "-") || (mongo && c === "/" && doc[i + 1] === "/")) {
    const j = doc.indexOf("\n", i);
    return j < 0 ? doc.length : j + 1;
  }
  if (c === "/" && doc[i + 1] === "*") {
    const j = doc.indexOf("*/", i + 2);
    return j < 0 ? doc.length : j + 2;
  }
  if (!mongo && c === "$") {
    const tag = /^\$\w*\$/.exec(doc.slice(i, i + 64))?.[0];
    if (tag) { const j = doc.indexOf(tag, i + tag.length); return j < 0 ? doc.length : j + tag.length; }
  }
  return i;
}

/** The statements of a query tab, by offset: SQL split at ; outside quotes, comments and $$ bodies;
 *  mongosh also before a line that starts a command (db. / show / use) outside brackets. */
export function statements(doc: string, mongo: boolean): { from: number; to: number }[] {
  const out: { from: number; to: number }[] = [];
  let start = 0, depth = 0;
  const push = (end: number) => {
    const seg = doc.slice(start, end), lead = leadOf(seg, mongo), body = seg.slice(lead).trimEnd();
    if (body) out.push({ from: start + lead, to: start + lead + body.length });
    start = end;
  };
  let i = 0;
  while (i < doc.length) {
    const next = skipFrom(doc, i, mongo);
    if (next > i) { i = next; continue; }
    const c = doc[i];
    if (mongo && "{[(".includes(c)) depth++;
    else if (mongo && "}])".includes(c)) depth = Math.max(0, depth - 1);
    if (c === ";" && depth === 0) { push(i); start = i + 1; }
    else if (mongo && c === "\n" && depth === 0 && /^\s*(db\.|show\b|use\b)/.test(doc.slice(i + 1, i + 48))) push(i + 1);
    i++;
  }
  push(doc.length);
  return out;
}

/** The statement under the caret (on a blank line: the one above it). */
function statementAt(doc: string, pos: number, mongo: boolean) {
  const list = statements(doc, mongo);
  return list.find((s) => pos >= s.from && pos <= s.to + 1) ?? [...list].reverse().find((s) => s.to < pos) ?? list[0];
}

class RunMarker extends GutterMarker {
  toDOM() {
    const el = document.createElement("span");
    el.className = "dbx-run-mark";
    el.textContent = "▶";
    el.title = "Run this statement (⇧↵)";
    return el;
  }
}
const runMark = new RunMarker();

/** A ▶ at the first line of each statement; clicking it runs that statement. */
const runGutter = (mongo: () => boolean, run: (text: string) => void) => gutter({
  class: "dbx-run-gutter",
  markers: (v) => {
    const b = new RangeSetBuilder<GutterMarker>(), doc = v.state.doc;
    let last = -1;
    for (const s of statements(doc.toString(), mongo())) {
      const at = doc.lineAt(s.from).from;
      if (at !== last) b.add(at, at, runMark);
      last = at;
    }
    return b.finish();
  },
  domEventHandlers: {
    mousedown(v, line) {
      const doc = v.state.doc.toString();
      const s = statements(doc, mongo()).find((x) => v.state.doc.lineAt(x.from).from === line.from);
      if (!s) return false;
      run(doc.slice(s.from, s.to));
      return true;
    },
  },
});

/** MongoDB: collections and db methods after db., a collection's methods after db.<collection>., cursor methods after ). */
const mongoSource = (names: () => string[]) => (cx: CompletionContext) => {
  const db = cx.matchBefore(/\bdb\.[\w$]*$/);
  if (db) return { from: db.from + 3, options: [...names().map((label) => ({ label, type: "class" })), ...DB_METHODS.map(fn)] };
  const coll = cx.matchBefore(/\bdb\.[\w$]+\.[\w$]*$/);
  if (coll) return { from: coll.from + coll.text.lastIndexOf(".") + 1, options: COLL_METHODS.map(fn) };
  const chain = cx.matchBefore(/\)\s*\.[\w$]*$/);
  if (chain) return { from: chain.from + chain.text.lastIndexOf(".") + 1, options: [...CURSOR_METHODS, ...COLL_METHODS].map(fn) };
  return null;
};

type Col = { name: string; type: string };
/** A table's columns as the editor asks for them: the table as the statement names it ("orders", "shop.orders"), and how long it waits (ms); undefined: not known (yet). */
type ColumnsOf = (table: string, budget: number) => Promise<Col[] | undefined>;

/** Words after a table name that aren't its alias. */
const ALIAS_STOP = new Set(["WHERE", "ON", "JOIN", "LEFT", "RIGHT", "INNER", "OUTER", "FULL", "CROSS", "NATURAL", "GROUP", "ORDER", "LIMIT", "OFFSET", "SET", "VALUES", "USING", "HAVING", "UNION", "RETURNING", "WINDOW", "SELECT", "AS", "FOR", "LATERAL", "DEFAULT"]);
const TABLE_REF = /\b(?:FROM|JOIN|UPDATE|INTO)\s+([`"]?[\w$]+[`"]?(?:\s*\.\s*[`"]?[\w$]+[`"]?)?)(?:\s+(?:AS\s+)?([A-Za-z_][\w$]*))?/gi;
const unquote = (s: string) => s.replace(/[`"\s]/g, "");
const WORD = /[\w$]/;

/** "qualifier.partial" right before the caret (the qualifier a name, "quoted" or `quoted`), read backwards on its line — no regex backtracking. */
function qualifiedBefore(cx: CompletionContext): { from: number; text: string } | null {
  const line = cx.state.doc.lineAt(cx.pos), text = line.text.slice(0, cx.pos - line.from);
  let i = text.length;
  while (i > 0 && WORD.test(text[i - 1])) i--;
  if (text[i - 1] !== ".") return null;
  let j = i - 1;
  const q = text[j - 1];
  if (q === '"' || q === "`") {
    const k = j >= 2 ? text.lastIndexOf(q, j - 2) : -1;
    if (k < 0 || k === j - 2) return null;
    j = k;
  } else {
    const end = j;
    while (j > 0 && WORD.test(text[j - 1])) j--;
    if (j === end) return null;
  }
  return { from: line.from + j, text: text.slice(j) };
}

/** The tables a statement names, by what can stand before a dot: the table, schema.table, its alias (lower case) → the table as written. */
function refsOf(stmt: string): Map<string, string> {
  const out = new Map<string, string>();
  for (const m of stmt.matchAll(TABLE_REF)) {
    const t = unquote(m[1]);
    out.set(t.toLowerCase(), t);
    out.set(t.slice(t.lastIndexOf(".") + 1).toLowerCase(), t);
    if (m[2] && !ALIAS_STOP.has(m[2].toUpperCase())) out.set(m[2].toLowerCase(), t);
  }
  return out;
}

/** Columns: after "alias." the table's (waiting a little longer — asked for), else those of every table the statement names (only as long as a keystroke allows: what isn't read yet comes the next time). */
const columnSource = (cols: () => ColumnsOf | undefined) => async (cx: CompletionContext) => {
  const get = cols();
  if (!get) return null;
  const doc = cx.state.doc.toString();
  const s = statementAt(doc, cx.pos, false);
  const refs = refsOf(s ? doc.slice(s.from, Math.max(s.to, cx.pos)) : doc);
  const dot = qualifiedBefore(cx);
  if (dot) {
    const cut = dot.text.lastIndexOf(".");
    const t = refs.get(unquote(dot.text.slice(0, cut)).toLowerCase());
    if (!t) return null; // a schema before its table: the dialect's completion has it
    const list = await get(t, 600);
    if (!list?.length || cx.aborted) return null;
    return { from: dot.from + cut + 1, options: list.map((c) => ({ label: c.name, type: "property", detail: c.type, boost: 10 })), validFor: /^[\w$]*$/ };
  }
  const w = cx.matchBefore(/[\w$]+$/);
  if (!w && !cx.explicit) return null;
  const tabs = [...new Set(refs.values())];
  if (!tabs.length) return null;
  const lists = await Promise.all(tabs.map((t) => get(t, 120)));
  if (cx.aborted) return null;
  const options = lists.flatMap((l, i) => (l ?? []).map((c) => ({ label: c.name, type: "property", detail: tabs.length > 1 ? `${tabs[i].slice(tabs[i].lastIndexOf(".") + 1)} · ${c.type}` : c.type, boost: 5 })));
  return options.length ? { from: w ? w.from : cx.pos, options, validFor: /^[\w$]*$/ } : null;
};

export function SqlEditor({ value, onChange, driver, tables, columnsOf, problem, onRun, onRunText, selection, statement, format }: {
  value: string; onChange(v: string): void; driver?: DBDriver;
  /** table → columns, for completions ("schema.table" too) */ tables: Record<string, string[]>;
  /** a table's columns, read when the editor asks */ columnsOf?: ColumnsOf;
  /** a statement's error, marked where it is (offsets in the text) */ problem?: { from: number; to: number; message: string };
  onRun(): void;
  /** runs one statement (⇧↵, or its ▶) */ onRunText(text: string): void;
  /** set to a function giving the selected text */ selection: MutableRefObject<() => string>;
  /** set to a function giving the statement at the caret */ statement?: MutableRefObject<() => string>;
  /** set to a function formatting the selection, or all the text (⇧⌥F) */ format?: MutableRefObject<() => void>;
}) {
  const box = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const lang = useRef(new Compartment());
  const theme = useRef(new Compartment());
  const cb = useRef(onChange);
  cb.current = onChange;
  const run = useRef(onRun);
  run.current = onRun;
  const runText = useRef(onRunText);
  runText.current = onRunText;
  const mongo = useRef(driver === "mongodb");
  mongo.current = driver === "mongodb";
  const drv = useRef(driver);
  drv.current = driver;
  const names = useRef(tables);
  names.current = tables;
  const cols = useRef(columnsOf);
  cols.current = columnsOf;
  const dialect = DIALECT[(driver ?? "postgres") as keyof typeof DIALECT] ?? PostgreSQL;
  const langOf = () => driver === "mongodb"
    ? [javascript(), javascriptLanguage.data.of({ autocomplete: mongoSource(() => Object.keys(names.current).filter((n) => !n.includes("."))) }),
      placeholder("db.users.find({ age: { $gt: 30 } }).sort({ name: 1 }) — ⇧↵ runs the command at the caret, ⌘↵ all (or the selection)")]
    : [sql({ dialect, schema: tables, upperCaseKeywords: true }), dialect.language.data.of({ autocomplete: columnSource(() => cols.current) }),
      ...(driver === "clickhouse" ? [dialect.language.data.of({ autocomplete: chSource })] : []),
      placeholder("SELECT * FROM … — ⇧↵ runs the statement at the caret, ⌘↵ all (or the selection)")];
  useEffect(() => {
    const v = new EditorView({
      parent: box.current!,
      state: EditorState.create({
        doc: value,
        extensions: [
          lineNumbers(), runGutter(() => mongo.current, (t) => runText.current(t)),
          highlightActiveLine(), history(), drawSelection(), indentOnInput(), bracketMatching(), closeBrackets(), autocompletion(), EditorView.lineWrapping,
          sqlTheme, theme.current.of(themeOf(isDark())),
          keymap.of([
            { key: "Mod-Enter", run: () => { run.current(); return true; } },
            { key: "Shift-Alt-f", run: (ed) => { if (mongo.current) return false; void formatIn(ed, drv.current); return true; } },
            { key: "Shift-Enter", run: (ed) => {
              const doc = ed.state.doc.toString(), s = statementAt(doc, ed.state.selection.main.head, mongo.current);
              if (s) runText.current(doc.slice(s.from, s.to));
              return true;
            } },
            ...closeBracketsKeymap, ...completionKeymap, ...defaultKeymap, ...historyKeymap, indentWithTab,
          ]),
          lang.current.of(langOf()),
          EditorView.updateListener.of((u) => { if (u.docChanged) cb.current(u.state.doc.toString()); }),
        ],
      }),
    });
    view.current = v;
    selection.current = () => { const s = v.state.selection.main; return s.empty ? "" : v.state.sliceDoc(s.from, s.to); };
    if (format) format.current = () => { if (!mongo.current) void formatIn(v, drv.current); };
    if (statement) statement.current = () => { const doc = v.state.doc.toString(), s = statementAt(doc, v.state.selection.main.head, mongo.current); return s ? doc.slice(s.from, s.to) : ""; };
    v.focus();
    // Light / dark switched while the tab is open: the colors follow.
    const mo = new MutationObserver(() => v.dispatch({ effects: theme.current.reconfigure(themeOf(isDark())) }));
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    return () => { mo.disconnect(); v.destroy(); view.current = null; };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  // Another connection, or its tables changed: the dialect and completions follow.
  useEffect(() => { view.current?.dispatch({ effects: lang.current.reconfigure(langOf()) }); }, [driver, tables]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    const v = view.current;
    if (v && v.state.doc.toString() !== value) v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: value } });
  }, [value]);
  // A failed statement's error, marked where it is (kept in place as the text is edited).
  useEffect(() => {
    const v = view.current;
    if (!v) return;
    const n = v.state.doc.length;
    const list = problem && problem.from <= n ? [{ from: problem.from, to: Math.min(Math.max(problem.to, problem.from + 1), n), severity: "error" as const, message: problem.message }] : [];
    v.dispatch(setDiagnostics(v.state, list));
  }, [problem]);
  return <div ref={box} className="dbx-sql" />;
}
