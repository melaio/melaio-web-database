// The SQL editor's table metadata (US-P113.1.1): the tables a statement names, and each one's TableInfo
// (columns and foreign keys) read once into the query tab's cache — as the editor asks, or prefetched for
// the tables the text names once it has stood still PREFETCH_DELAY_MS. Database.tsx owns the cache (colCache)
// and clears it when the tab's connection, database or tree changes (a DDL reads the tree again).
// The editor's completion sources live here too, testable without an editor: the columns of the tables a statement
// names, the join conditions their foreign keys give after ON / WHERE (US-P113.2.1), whole JOIN clauses after JOIN (US-P113.2.2),
// the built-in snippets (US-P113.3.1), the SQL suggestions setting's parts (US-P113.4.1): keyword case, the other schemas' tables;
// the statement's own CTEs and subqueries (US-P113.5.1), Expand * (US-P113.5.2) and the user's own snippets (US-P113.6.1).
import { insertCompletionText, pickedCompletion, snippet, snippetCompletion, type Completion, type CompletionContext, type CompletionResult } from "@codemirror/autocomplete";
import { syntaxTree } from "@codemirror/language";
import type { DBColumn, DBForeignKey, DBSchema, DBTableInfo } from "./types";

/** Words after a table name that aren't its alias. */
const ALIAS_STOP = new Set(["WHERE", "ON", "JOIN", "LEFT", "RIGHT", "INNER", "OUTER", "FULL", "CROSS", "NATURAL", "GROUP", "ORDER", "LIMIT", "OFFSET", "SET", "VALUES", "USING", "HAVING", "UNION", "RETURNING", "WINDOW", "SELECT", "AS", "FOR", "LATERAL", "DEFAULT"]);
/** A table as a statement writes it: name or schema.name, either part quoted. */
const TABLE_NAME = /([`"]?[\w$]+[`"]?(?:\s*\.\s*[`"]?[\w$]+[`"]?)?)/.source;
/** A table after FROM / JOIN / UPDATE / INTO, and its alias: never a word of ALIAS_STOP, which stays for what follows ("FROM orders JOIN customers": both tables). */
const TABLE_REF = new RegExp(String.raw`\b(?:FROM|JOIN|UPDATE|INTO)\s+` + TABLE_NAME + String.raw`(?:\s+(?:AS\s+)?(?!(?:${[...ALIAS_STOP].join("|")})\b)([A-Za-z_][\w$]*))?`, "gi");
export const unquote = (s: string) => s.replace(/[`"\s]/g, "");

/** The tables a statement names, by what can stand before a dot: the table, schema.table, its alias (lower case) → the table as written. */
export function refsOf(stmt: string): Map<string, string> {
  const out = new Map<string, string>();
  for (const m of stmt.matchAll(TABLE_REF)) {
    const t = unquote(m[1]);
    out.set(t.toLowerCase(), t);
    out.set(t.slice(t.lastIndexOf(".") + 1).toLowerCase(), t);
    if (m[2] && !ALIAS_STOP.has(m[2].toUpperCase())) out.set(m[2].toLowerCase(), t);
  }
  return out;
}

/** The tables a text names (every statement in it), as written, once each — not a CTE's name, which is no table (US-P113.5.1). */
export const tablesIn = (sql: string): string[] => {
  const ctes = new Set([...derivedOf(sql).values()].filter((d) => d.cte).map((d) => d.name.toLowerCase()));
  return [...new Set(refsOf(sql).values())].filter((t) => t.includes(".") || !ctes.has(t.toLowerCase()));
};

/** How long the text must stand still before the tables it names are prefetched (ms). */
export const PREFETCH_DELAY_MS = 200;

/** A query tab's TableInfo by "schema.table" as the tree spells them; undefined: it couldn't be read. */
export type TableCache = Map<string, Promise<DBTableInfo | undefined>>;
/** Reads one table's info: api.dbTable for the tab's connection and database. */
export type ReadTable = (schema: string, name: string) => Promise<DBTableInfo>;
type Tree = readonly DBSchema[] | null | undefined;

/** Where a table as a statement names it ("orders", "shop.orders") is in the tree: unqualified, the current schema's first; undefined: not there. */
export function locate(tree: Tree, curDb: string | undefined, t: string): { schema: string; name: string } | undefined {
  const cut = t.lastIndexOf("."), lower = t.slice(cut + 1).toLowerCase(), want = cut > 0 ? t.slice(0, cut).toLowerCase() : undefined;
  const has = (s: DBSchema) => s.objects.some((o) => o.name.toLowerCase() === lower);
  const s = want !== undefined ? tree?.find((x) => x.name.toLowerCase() === want) : tree?.find((x) => x.name === curDb && has(x)) ?? tree?.find(has);
  const name = s?.objects.find((o) => o.name.toLowerCase() === lower)?.name;
  return s && name ? { schema: s.name, name } : undefined;
}

/** p, or undefined once budget ms have passed (no budget: p). */
const within = <T>(p: Promise<T | undefined>, budget?: number): Promise<T | undefined> =>
  budget === undefined ? p : Promise.race([p, new Promise<undefined>((ok) => setTimeout(() => ok(undefined), budget))]);

/** Reads tables through the tab's cache: each one at most once while the cache holds it; columns and foreign keys come from the same entry. */
export function tableReader(cache: TableCache, tree: Tree, curDb: string | undefined, read: ReadTable) {
  const info = (t: string): Promise<DBTableInfo | undefined> => {
    const at = locate(tree, curDb, t);
    if (!at) return Promise.resolve(undefined);
    const key = `${at.schema}.${at.name}`;
    let p = cache.get(key);
    if (!p) {
      p = read(at.schema, at.name).then((i) => i, () => undefined);
      cache.set(key, p);
    }
    return p;
  };
  /** Reads every table the text names that the cache doesn't hold yet. */
  const prefetch = (sql: string) => { for (const t of tablesIn(sql)) void info(t); };
  return {
    info,
    /** A table's columns (name, type), waiting at most budget ms; undefined: not known (yet). */
    columnsOf: (t: string, budget?: number) =>
      within(info(t).then((i): Pick<DBColumn, "name" | "type">[] | undefined => (i ? (i.columns ?? []).map((c) => ({ name: c.name, type: c.type })) : undefined)), budget),
    /** A table's foreign keys, waiting at most budget ms; undefined: not known (yet). */
    foreignKeysOf: (t: string, budget?: number) =>
      within(info(t).then((i): DBForeignKey[] | undefined => (i ? i.foreignKeys ?? [] : undefined)), budget),
    prefetch,
    /** Prefetches once delay ms have passed; the function it gives cancels that (the text changed meanwhile). */
    prefetchLater: (sql: string, delay = PREFETCH_DELAY_MS) => {
      const id = setTimeout(() => prefetch(sql), delay);
      return () => clearTimeout(id);
    },
  };
}

// ---------- The editor's completion sources: columns (moved from SqlEditor.tsx) and join conditions (US-P113.2.1) ----------

type Col = Pick<DBColumn, "name" | "type">;
/** A table's columns as the editor asks for them: the table as the statement names it ("orders", "shop.orders"), and how long it waits (ms); undefined: not known (yet). */
export type ColumnsOf = (table: string, budget: number) => Promise<Col[] | undefined>;
/** A table's foreign keys as the editor asks for them (as ColumnsOf). */
export type ForeignKeysOf = (table: string, budget: number) => Promise<DBForeignKey[] | undefined>;
/** The statement under the caret, by offset in the text; undefined: the whole text. */
export type StatementAt = (doc: string, pos: number) => { from: number; to: number } | undefined;

/** The statement under the caret, up to the caret at least; skip: where what is being typed starts, left out up to the caret (a JOIN without its table yet). */
function statementText(cx: CompletionContext, at?: StatementAt, skip?: number): string {
  const doc = cx.state.doc.toString(), s = at?.(doc, cx.pos);
  const from = s ? s.from : 0, to = s ? Math.max(s.to, cx.pos) : doc.length;
  return skip === undefined ? doc.slice(from, to) : `${doc.slice(from, Math.max(from, skip))} ${doc.slice(cx.pos, to)}`;
}

/** The statement under the caret, from its start up to the caret. */
function statementHead(cx: CompletionContext, at?: StatementAt): string {
  const doc = cx.state.doc.toString(), s = at?.(doc, cx.pos);
  return doc.slice(s ? s.from : 0, cx.pos);
}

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

/** Columns: after "alias." the table's (waiting a little longer — asked for), else those of every table the statement names (only as long as a keystroke allows: what isn't read yet comes the next time). */
export const columnSource = (cols: () => ColumnsOf | undefined, at?: StatementAt) => async (cx: CompletionContext): Promise<CompletionResult | null> => {
  const get = cols();
  if (!get) return null;
  const stmt = statementText(cx, at), refs = refsOf(stmt), derived = derivedOf(stmt);
  // A CTE's or a subquery's columns come from the statement itself (US-P113.5.1), a table's through get
  const colsOf = (t: string, budget: number) => columnsVia(t, derived, get, budget);
  const dot = qualifiedBefore(cx);
  if (dot) {
    const cut = dot.text.lastIndexOf(".");
    const q = unquote(dot.text.slice(0, cut)).toLowerCase();
    const t = derived.has(q) ? q : refs.get(q);
    if (!t) return null; // a schema before its table: the dialect's completion has it
    const list = await colsOf(t, 600);
    if (!list?.length || cx.aborted) return null;
    return { from: dot.from + cut + 1, options: list.map((c) => ({ label: c.name, type: "property", detail: c.type || undefined, boost: 10 })), validFor: /^[\w$]*$/ };
  }
  const w = cx.matchBefore(/[\w$]+$/);
  if (!w && !cx.explicit) return null;
  // The statement's tables and its subqueries (a CTE comes in by the FROM that names it)
  const tabs = [...new Set([...refs.values(), ...[...derived.values()].filter((d) => !d.cte).map((d) => d.name)])];
  if (!tabs.length) return null;
  const lists = await Promise.all(tabs.map((t) => colsOf(t, 120)));
  if (cx.aborted) return null;
  const options = lists.flatMap((l, i) => (l ?? []).map((c) => ({ label: c.name, type: "property", detail: (tabs.length > 1 ? [tabs[i].slice(tabs[i].lastIndexOf(".") + 1), c.type] : [c.type]).filter(Boolean).join(" · ") || undefined, boost: 5 })));
  return options.length ? { from: w ? w.from : cx.pos, options, validFor: /^[\w$]*$/ } : null;
};

/** A table as the statement writes it, and its alias when it has one. */
export interface TableRef { table: string; alias?: string }
/** The tables a statement names, in order, each time it names them (a self-join: twice). */
export const tableRefsOf = (stmt: string): TableRef[] =>
  [...stmt.matchAll(TABLE_REF)].map((m) => ({ table: unquote(m[1]), alias: m[2] && !ALIAS_STOP.has(m[2].toUpperCase()) ? m[2] : undefined }));

const bare = (t: string) => t.slice(t.lastIndexOf(".") + 1).toLowerCase();
/** Whether fk points at the table as written (its schema too, when both name one). */
function pointsAt(fk: DBForeignKey, t: string): boolean {
  if (fk.refTable.toLowerCase() !== bare(t)) return false;
  const cut = t.lastIndexOf(".");
  return cut < 0 || !fk.refSchema || fk.refSchema.toLowerCase() === t.slice(0, cut).toLowerCase();
}

/** A join condition: what is inserted ("o.customer_id = c.id") and the foreign key it comes from ("orders.customer_id → customers.id"). */
export interface JoinCondition { text: string; via: string }

/** The join conditions the foreign keys between a statement's tables give, each once: alias.col = refAlias.refCol, the table's name
 *  where it has no alias. Only pairs a foreign key links — never a guess from the column names. only: the index in refs of the table
 *  a JOIN … ON brings in — then only the pairs it is one side of. */
export function joinConditions(refs: TableRef[], fksOf: (table: string) => DBForeignKey[] | undefined, kw: (word: string) => string = (w) => w, only?: number): JoinCondition[] {
  const out = new Map<string, string>();
  refs.forEach((a, i) => {
    const qa = a.alias ?? a.table;
    for (const fk of fksOf(a.table) ?? []) {
      if (!fk.columns.length || fk.columns.length !== fk.refColumns.length) continue;
      refs.forEach((b, j) => {
        const qb = b.alias ?? b.table;
        // only: one side is the table that JOIN brings in, the other a table named before it (one after isn't joined yet)
        if (i === j || (only !== undefined && Math.max(i, j) !== only) || qa.toLowerCase() === qb.toLowerCase() || !pointsAt(fk, b.table)) return;
        const text = fk.columns.map((c, k) => `${qa}.${c} = ${qb}.${fk.refColumns[k]}`).join(` ${kw("AND")} `);
        if (!out.has(text)) out.set(text, `${a.table}.${fk.columns.join(", ")} → ${b.table}.${fk.refColumns.join(", ")}`);
      });
    }
  });
  return [...out].map(([text, via]) => ({ text, via }));
}

/** A whole join clause: what is inserted ("JOIN customers c ON o.customer_id = c.id"), the foreign key it comes from, and the table it joins as written. */
export interface JoinClause extends JoinCondition { table: string }

/** An alias no table or alias in used has: the table's first letter, else that letter with 2, 3, … after it (c, c2, …). */
function freshAlias(table: string, used: Set<string>): string {
  const base = /[a-z_]/.exec(bare(table))?.[0] ?? "t";
  let alias = base;
  for (let n = 2; used.has(alias); n++) alias = `${base}${n}`;
  return alias;
}

/** The JOIN clauses the foreign keys of a statement's tables give (US-P113.2.2), each once: one per foreign key to a table the statement
 *  doesn't name yet, with an alias it doesn't use: JOIN table alias ON from.col = alias.refCol. The table is written schema.table when
 *  its source is. Only what a foreign key gives — never a guess from the column names. */
export function joinClauses(refs: TableRef[], fksOf: (table: string) => DBForeignKey[] | undefined, kw: (word: string) => string = (w) => w): JoinClause[] {
  const used = new Set(refs.flatMap((r) => [r.table.toLowerCase(), bare(r.table), ...(r.alias ? [r.alias.toLowerCase()] : [])]));
  const out = new Map<string, JoinClause>();
  for (const a of refs) {
    const qa = a.alias ?? a.table, cut = a.table.lastIndexOf(".");
    for (const fk of fksOf(a.table) ?? []) {
      if (!fk.columns.length || fk.columns.length !== fk.refColumns.length || refs.some((b) => pointsAt(fk, b.table))) continue;
      const table = cut > 0 ? `${fk.refSchema || a.table.slice(0, cut)}.${fk.refTable}` : fk.refTable;
      const alias = freshAlias(fk.refTable, used);
      const text = `${kw("JOIN")} ${table} ${alias} ${kw("ON")} ${fk.columns.map((c, k) => `${qa}.${c} = ${alias}.${fk.refColumns[k]}`).join(` ${kw("AND")} `)}`;
      if (!out.has(text)) out.set(text, { text, via: `${a.table}.${fk.columns.join(", ")} → ${table}.${fk.refColumns.join(", ")}`, table });
    }
  }
  return [...out.values()];
}

/** Right after ON or WHERE, and what is typed of the condition so far. */
const JOIN_AT = /\b(?:ON|WHERE)\s+([\w$.]*)$/i;
/** Right after JOIN, before its table, and what is typed of the table so far. */
const CLAUSE_AT = /\bJOIN\s+([\w$]*)$/i;
/** A snippet's text as is: braces would mark its fields. */
const literal = (s: string) => s.replace(/[{}]/g, "\\$&");
const option = (c: JoinCondition) => snippetCompletion(literal(c.text), { label: c.text, detail: c.via, type: "keyword", boost: 20 });

/** Join suggestions from the foreign keys of the tables the statement names; nothing while on() is false (the Join suggestions setting).
 *  After ON: the conditions of the table that JOIN brings in with the others; after WHERE: those between all of them (two or more;
 *  US-P113.2.1). Right after JOIN: whole clauses to the tables
 *  their foreign keys point at (US-P113.2.2) — none without a foreign key, so the dialect's table names come alone, as before.
 *  JOIN / ON / AND are written as the Keyword case setting says (US-P113.4.1); preserve: in the case of the JOIN / ON / WHERE typed. */
export const joinSource = (fks: () => ForeignKeysOf | undefined, on: () => boolean, at?: StatementAt, kcase: () => KeywordCase = () => "upper") => async (cx: CompletionContext): Promise<CompletionResult | null> => {
  const get = fks();
  if (!get || !on()) return null;
  const before = cx.state.sliceDoc(Math.max(0, cx.pos - 200), cx.pos);
  const clause = CLAUSE_AT.exec(before), m = clause ?? JOIN_AT.exec(before);
  if (!m) return null;
  const from = cx.pos - (clause ? m[0].length : m[1].length);
  // The JOIN being typed (and its table so far) isn't one of the statement's tables
  const stmt = statementText(cx, at, clause ? from : undefined), derived = derivedOf(stmt);
  // A CTE or a subquery has no foreign keys: never those of a table of the same name (US-P113.5.1)
  const keep = (r: TableRef) => r.table.includes(".") || !derived.has(r.table.toLowerCase());
  const refs = tableRefsOf(stmt).filter(keep);
  if (refs.length < (clause ? 1 : 2)) return null;
  // After ON: only the conditions of the table that JOIN brings in — the last one named before the caret (a CTE or a subquery: none)
  let only: number | undefined;
  if (!clause && /^on\b/i.test(m[0])) {
    const head = tableRefsOf(statementHead(cx, at));
    if (!head.length || !keep(head[head.length - 1])) return null;
    only = head.filter(keep).length - 1;
  }
  const tables = [...new Set(refs.map((r) => r.table))];
  const lists = await Promise.all(tables.map((t) => get(t, cx.explicit ? 600 : 120)));
  if (cx.aborted) return null;
  const fksOf = (t: string) => lists[tables.indexOf(t)];
  const kc = kcase(), kw = (w: string) => keywordCase(w, kc, /^\w+/.exec(m[0])?.[0]);
  if (clause) {
    const typed = m[1].toLowerCase();
    const clauses = joinClauses(refs, fksOf, kw).filter((c) => bare(c.table).startsWith(typed));
    // filter: false — the clause replaces "JOIN …" from the keyword on; it is matched here by its table's name
    return clauses.length ? { from, options: clauses.map(option), filter: false } : null;
  }
  const conds = joinConditions(refs, fksOf, kw, only);
  if (!conds.length) return null;
  return { from, options: conds.map(option), validFor: /^[\w$.]*$/ };
};

/** The built-in SQL snippets (US-P113.3.1): the label typed to get one, and its text — each ${name} a field Tab goes to (a name used
 *  twice: one field, written in both places), the last ${} where the caret ends. Keywords upper case, as the dialect's completion writes them. */
export const SNIPPETS: readonly { label: string; detail: string; body: string }[] = [
  { label: "select", detail: "SELECT … FROM … WHERE", body: "SELECT ${*}\nFROM ${table}\nWHERE ${condition}${}" },
  { label: "join", detail: "SELECT … JOIN … ON", body: "SELECT ${*}\nFROM ${table} ${a}\nJOIN ${other} ${b} ON ${a}.${column} = ${b}.${ref_column}${}" },
  { label: "insert", detail: "INSERT INTO … VALUES", body: "INSERT INTO ${table} (${columns})\nVALUES (${values})${}" },
  { label: "update", detail: "UPDATE … SET … WHERE", body: "UPDATE ${table}\nSET ${column} = ${value}\nWHERE ${condition}${}" },
  { label: "delete", detail: "DELETE FROM … WHERE", body: "DELETE FROM ${table}\nWHERE ${condition}${}" },
];
/** The keywords of the snippets' bodies (written upper case), for the Keyword case setting (US-P113.4.1). */
const SNIPPET_KEYWORDS = /\b(?:SELECT|FROM|WHERE|JOIN|ON|INSERT|INTO|VALUES|UPDATE|SET|DELETE)\b/g;
/** A snippet's body with its keywords in the case kc gives; preserve: by what is typed of its label. */
const casedBody = (body: string, kc: KeywordCase, typed = "") => body.replace(SNIPPET_KEYWORDS, (w) => keywordCase(w, kc, typed));
/** The snippets' options for one keyword case; preserve: the case comes from what is typed of the label once one is picked. */
const snippetOptions = (kc: KeywordCase): Completion[] => SNIPPETS.map((s): Completion => kc === "preserve"
  ? { label: s.label, detail: s.detail, type: "text", apply: (view, c, from, to) => snippet(casedBody(s.body, kc, view.state.sliceDoc(from, to)))(view, c, from, to) }
  : snippetCompletion(casedBody(s.body, kc), { label: s.label, detail: s.detail, type: "text" }));
const SNIPPET_OPTIONS: Record<KeywordCase, Completion[]> = { upper: snippetOptions("upper"), lower: snippetOptions("lower"), preserve: snippetOptions("preserve") };
/** Strings, comments and quoted names: never a snippet in them. */
const NO_SNIPPET = new Set(["String", "LineComment", "BlockComment", "QuotedIdentifier"]);

/** Whether the caret is in a string, a comment or a quoted name (an unclosed one too), by the syntax tree. */
function inLiteral(cx: CompletionContext): boolean {
  const n = syntaxTree(cx.state).resolveInner(cx.pos, -1);
  if (!NO_SNIPPET.has(n.name)) return false;
  if (n.to > cx.pos || n.name === "LineComment") return true;
  // It ends at the caret: inside only while it isn't closed
  const open = cx.state.sliceDoc(n.from, n.from + 1), end = cx.state.sliceDoc(Math.max(n.from + 1, n.to - 2), n.to);
  return n.name === "BlockComment" ? n.to - n.from < 4 || !end.endsWith("*/") : n.to - n.from < 2 || !end.endsWith(open);
}

/** The built-in snippets (US-P113.3.1) and the user's own (US-P113.6.1, ranked before a built-in one of the same prefix): asked for
 *  (Ctrl-Space) wherever a word can start, or typed at the start of a statement — never in a string, a comment or a quoted name, nor in
 *  the middle of a name (a word on either side of the caret, a dot or quote before it). user: the user's snippets as they are now. */
export const snippetSource = (at?: StatementAt, kcase: () => KeywordCase = () => "upper", user: () => readonly SqlSnippet[] | undefined = () => undefined) => (cx: CompletionContext): CompletionResult | null => {
  const w = cx.matchBefore(/[\w$]+$/);
  if (!w && !cx.explicit) return null;
  const from = w ? w.from : cx.pos;
  if (/[\w$]/.test(cx.state.sliceDoc(cx.pos, cx.pos + 1)) || /[.`"']/.test(cx.state.sliceDoc(Math.max(0, from - 1), from)) || inLiteral(cx)) return null;
  if (!cx.explicit) {
    const doc = cx.state.doc.toString(), s = at?.(doc, cx.pos);
    if (s ? s.from < from : /[^;\s]\s*$/.test(doc.slice(0, from))) return null;
  }
  const mine = user();
  return { from, options: mine?.length ? [...userOptions(mine), ...SNIPPET_OPTIONS[kcase()]] : SNIPPET_OPTIONS[kcase()], validFor: /^[\w$]*$/ };
};

// ---------- The SQL suggestions setting (US-P113.4.1): auto-show, keyword case, qualify table names ----------

/** How an inserted keyword is written: upper case, lower case, or preserve (as typed, the rest in its case). */
export type KeywordCase = "upper" | "lower" | "preserve";
/** The SQL suggestions setting: desktop Settings › Editors › SQL suggestions, web Display settings. */
export interface SqlSuggest { autoShow: boolean; keywordCase: KeywordCase; qualify: boolean }
/** The setting as kept, with its defaults for what is unset or unknown: auto-show on, keyword upper, qualify off (the editor before it). */
export const suggestOf = (s?: { autoShow?: boolean; keywordCase?: string; qualify?: boolean } | null): SqlSuggest => {
  const kc = s?.keywordCase;
  return { autoShow: s?.autoShow !== false, keywordCase: kc === "lower" || kc === "preserve" ? kc : "upper", qualify: s?.qualify === true };
};

/** A keyword as kc writes it. preserve: what is typed of it stays as typed and the rest takes its case — lower case when what is
 *  typed has a lower-case letter, else upper (nothing typed: upper). */
export function keywordCase(word: string, kc: KeywordCase, typed = ""): string {
  if (kc === "upper") return word.toUpperCase();
  if (kc === "lower") return word.toLowerCase();
  const c = /[a-z]/.test(typed) ? word.toLowerCase() : word.toUpperCase();
  return typed && c.toLowerCase().startsWith(typed.toLowerCase()) ? typed + c.slice(typed.length) : c;
}

/** sql()'s keywordCompletion: the dialect's keywords (lower case, upperCaseKeywords off) in the case kc gives; preserve: cased once
 *  picked, by what is typed of it. */
export const keywordOption = (kc: KeywordCase) => (label: string, type: string): Completion => kc !== "preserve"
  ? { label: keywordCase(label, kc), type, boost: -1 }
  : { label: label.toUpperCase(), type, boost: -1,
    apply: (view, c, from, to) => view.dispatch({ ...insertCompletionText(view.state, keywordCase(label, kc, view.state.sliceDoc(from, to)), from, to), annotations: pickedCompletion.of(c) }) };

/** autocompletion()'s options from the setting: auto-show off, the list opens only when asked for (Ctrl-Space). */
export const completionOptions = (s: SqlSuggest) => ({ activateOnTyping: s.autoShow });

/** A name as a statement must write it: as is when plain lower case, else between quote. */
const ident = (name: string, quote: string) => (/^[a-z_][a-z_\d]*$/.test(name) ? name : quote + name.replaceAll(quote, quote + quote) + quote);

/** The tables of the schemas other than the default one, wherever a name can start (not after a dot, nor in a string, comment or
 *  quoted name): picked, schema.table with qualify on, else the table's name alone. tables: the editor's names ("schema.table" for
 *  every table); the default schema's tables come from the dialect's completion by their name, as before. */
export const tableSource = (tables: () => Record<string, unknown>, defaultSchema: () => string | undefined, qualify: () => boolean, quote = "\"") =>
  (cx: CompletionContext): CompletionResult | null => {
    const w = cx.matchBefore(/[\w$]+$/);
    if (!w && !cx.explicit) return null;
    const from = w ? w.from : cx.pos;
    if (/[.`"']/.test(cx.state.sliceDoc(Math.max(0, from - 1), from)) || inLiteral(cx)) return null;
    const def = defaultSchema(), q = qualify(), options: Completion[] = [];
    for (const key of Object.keys(tables())) {
      const cut = key.indexOf(".");
      if (cut <= 0 || key.slice(0, cut) === def) continue;
      const schema = key.slice(0, cut), name = key.slice(cut + 1);
      options.push({ label: name, detail: schema, type: "type", apply: q ? `${ident(schema, quote)}.${ident(name, quote)}` : ident(name, quote) });
    }
    return options.length ? { from, options, validFor: /^[\w$]*$/ } : null;
  };

// ---------- The statement's own tables: CTEs and subqueries in FROM / JOIN (US-P113.5.1) ----------

/** A name as SQL writes it: plain, "quoted" or `quoted`. */
const NAME = String.raw`(?:[A-Za-z_][\w$]*|"[^"]+"|\x60[^\x60]+\x60)`;
/** Right before a CTE's bracket: WITH [RECURSIVE] name [(columns)] AS [[NOT] MATERIALIZED], or a comma before the next CTE of the list. */
const CTE_HEAD = new RegExp(String.raw`(?:\bWITH(?:\s+RECURSIVE)?|(,))\s*(${NAME})\s*(?:\(([^()]*)\)\s*)?AS\s*(?:(?:NOT\s+)?MATERIALIZED\s*)?$`, "i");
/** Right before a subquery's bracket in FROM / JOIN. */
const SUB_HEAD = /\b(?:FROM|JOIN)\s+(?:LATERAL\s*)?$/i;
/** A subquery's alias, right after its bracket. */
const SUB_ALIAS = new RegExp(String.raw`^\s*(?:AS\s+)?(${NAME})`, "i");
/** A subquery in FROM / JOIN once topLevel has blanked what its brackets hold, and its alias. */
const SUB_REF = new RegExp(String.raw`\b(?:FROM|JOIN)\s+(?:LATERAL\s*)?\(\s*\)\s*(?:AS\s+)?(${NAME})`, "gi");
/** SELECT list items: alias.*, a name after AS, a column (qualified or not), the name after an expression ("count(*) n"). */
const STAR_OF = new RegExp(String.raw`^(${NAME})\s*\.\s*\*$`);
const AS_NAME = new RegExp(String.raw`\bAS\s+(${NAME})$`, "i");
const COLUMN = new RegExp(String.raw`^(?:${NAME}\s*\.\s*)*(${NAME})$`);
const BARE_ALIAS = /[\w$)"\x60']\s+([A-Za-z_][\w$]*)$/;

/** A SELECT list item: a column's name, or a * — of every source (star null) or of the one it qualifies. */
type Item = { name: string } | { star: string | null };
/** What a FROM / JOIN names: a table as written, or a CTE / subquery by its name; and its alias. */
interface Source { name: string; alias?: string }
/** A CTE, or a subquery in FROM / JOIN: its name (a subquery's alias), its SELECT list's items (a CTE's column list instead when it has
 *  one), and the sources its own FROM names, for its *. */
export interface Derived { name: string; cte: boolean; items: Item[]; sources: Source[] }

const keyOf = (name: string) => unquote(name).toLowerCase();

/** Past the string, comment or $tag$ body that starts at i; i when none does. A quoted name isn't one: it stays a name. */
function literalEnd(s: string, i: number): number {
  const c = s[i];
  if (c === "'") {
    let j = i + 1;
    while (j < s.length && s[j] !== "'") j += s[j] === "\\" ? 2 : 1;
    return Math.min(s.length, j + 1);
  }
  if (c === "-" && s[i + 1] === "-") { const j = s.indexOf("\n", i); return j < 0 ? s.length : j; }
  if (c === "/" && s[i + 1] === "*") { const j = s.indexOf("*/", i + 2); return j < 0 ? s.length : j + 2; }
  if (c === "$") {
    const tag = /^\$\w*\$/.exec(s.slice(i, i + 64))?.[0];
    if (tag) { const j = s.indexOf(tag, i + tag.length); return j < 0 ? s.length : j + tag.length; }
  }
  return i;
}

/** Every closed bracket pair of s by the offsets of its ( and ), outside strings, comments and quoted names, in the order they open. */
function brackets(s: string): { open: number; close: number }[] {
  const out: { open: number; close: number }[] = [], open: number[] = [];
  for (let i = 0; i < s.length; i++) {
    const end = literalEnd(s, i);
    if (end > i) { i = end - 1; continue; }
    const c = s[i];
    if (c === '"' || c === "`") { const j = s.indexOf(c, i + 1); i = j < 0 ? s.length : j; }
    else if (c === "(") open.push(i);
    else if (c === ")" && open.length) out.push({ open: open.pop()!, close: i });
  }
  return out.sort((a, b) => a.open - b.open);
}

/** s at its top level: what its brackets hold, its strings and comments blanked with spaces (the brackets stay), at the same offsets. */
function topLevel(s: string): string {
  const out: string[] = [];
  let depth = 0;
  for (let i = 0; i < s.length; i++) {
    const end = literalEnd(s, i);
    if (end > i) { out.push(" ".repeat(end - i)); i = end - 1; continue; }
    const c = s[i];
    if (c === '"' || c === "`") {
      const j = s.indexOf(c, i + 1), stop = j < 0 ? s.length : j + 1;
      out.push(depth ? " ".repeat(stop - i) : s.slice(i, stop));
      i = stop - 1;
    } else if (c === "(") out.push(depth++ ? " " : c);
    else if (c === ")" && depth > 0) out.push(--depth ? " " : c);
    else out.push(depth ? " " : c);
  }
  return out.join("");
}

/** The sources a FROM part names at its top level (topLevel's text), in order: tables with their aliases, subqueries by theirs. */
function sourcesOf(top: string): Source[] {
  const found: [number, Source][] = [];
  for (const m of top.matchAll(TABLE_REF)) found.push([m.index ?? 0, { name: unquote(m[1]), alias: m[2] && !ALIAS_STOP.has(m[2].toUpperCase()) ? m[2] : undefined }]);
  for (const m of top.matchAll(SUB_REF)) if (!ALIAS_STOP.has(m[1].toUpperCase())) found.push([m.index ?? 0, { name: unquote(m[1]) }]);
  return found.sort((a, b) => a[0] - b[0]).map(([, s]) => s);
}

/** One SELECT list item (at its top level); undefined: an expression with no name of its own (count(*) without AS). */
function itemOf(it: string): Item | undefined {
  if (it === "*") return { star: null };
  const star = STAR_OF.exec(it);
  if (star) return { star: unquote(star[1]) };
  const named = AS_NAME.exec(it) ?? COLUMN.exec(it);
  if (named) return { name: unquote(named[1]) };
  const after = BARE_ALIAS.exec(it);
  return after && !ALIAS_STOP.has(after[1].toUpperCase()) && after[1].toUpperCase() !== "END" ? { name: after[1] } : undefined;
}

/** A SELECT's list items and the sources of its FROM, at its top level; body: the text a CTE's or subquery's brackets hold. */
function selectOf(body: string): Pick<Derived, "items" | "sources"> {
  const top = topLevel(body);
  const sel = /\bSELECT\s+(?:(?:DISTINCT|ALL)\s+)?/i.exec(top);
  if (!sel) return { items: [], sources: [] };
  const start = sel.index + sel[0].length, from = top.slice(start).search(/\bFROM\b/i), end = from < 0 ? top.length : start + from;
  const items = top.slice(start, end).split(",").map((it) => itemOf(it.trim())).filter((it): it is Item => !!it);
  return { items, sources: sourcesOf(top.slice(end)) };
}

/** A statement's CTEs and subqueries in FROM / JOIN by name, lower case (a subquery by its alias; a CTE over a subquery of the same
 *  name). Only what can be read whole: a bracket not closed yet, a subquery with no alias, are left out. */
export function derivedOf(stmt: string): Map<string, Derived> {
  const out = new Map<string, Derived>(), ctes: number[] = [];
  for (const { open, close } of brackets(stmt)) {
    const body = stmt.slice(open + 1, close);
    if (!/^\s*(?:SELECT|WITH)\b/i.test(body)) continue;
    const head = Math.max(0, open - 400), before = stmt.slice(head, open), cte = CTE_HEAD.exec(before);
    // After a comma, a CTE only right where the one before it closed: "…), next AS ("
    if (cte && (!cte[1] || ctes.some((end) => !stmt.slice(end + 1, head + cte.index).trim()))) {
      ctes.push(close);
      const cols = cte[3]?.split(",").map((c) => unquote(c)).filter(Boolean), sel = selectOf(body);
      out.set(keyOf(cte[2]), { name: unquote(cte[2]), cte: true, items: cols?.length ? cols.map((name) => ({ name })) : sel.items, sources: sel.sources });
      continue;
    }
    const alias = SUB_HEAD.test(before) ? SUB_ALIAS.exec(stmt.slice(close + 1, close + 200)) : null;
    if (!alias || ALIAS_STOP.has(alias[1].toUpperCase()) || out.get(keyOf(alias[1]))?.cte) continue;
    out.set(keyOf(alias[1]), { name: unquote(alias[1]), cte: false, ...selectOf(body) });
  }
  return out;
}

/** A table's columns as a statement names it: a CTE's or subquery's (derived, from the statement itself — over a table of the same name),
 *  each * through its sources; a table's through get. undefined: not known (a source not read, or not there), so nothing is offered rather
 *  than columns that may be wrong (NFR-P113.4). Inside its own body a CTE's name is the table it is named after. */
export async function columnsVia(t: string, derived: ReadonlyMap<string, Derived>, get: ColumnsOf, budget: number, seen: ReadonlySet<Derived> = new Set()): Promise<Col[] | undefined> {
  const d = t.includes(".") ? undefined : derived.get(t.toLowerCase());
  if (!d || seen.has(d)) return get(t, budget);
  const inner = new Set(seen).add(d), out: Col[] = [];
  for (const it of d.items) {
    if ("name" in it) { out.push({ name: it.name, type: "" }); continue; }
    const q = it.star?.toLowerCase();
    const from = q === undefined ? d.sources : d.sources.filter((s) => (s.alias ?? bare(s.name)).toLowerCase() === q || s.name.toLowerCase() === q);
    if (!from.length) return undefined;
    const lists = await Promise.all(from.map((s) => columnsVia(s.name, derived, get, budget, inner)));
    if (lists.some((l) => !l)) return undefined;
    for (const l of lists) out.push(...(l ?? []));
  }
  return out;
}

// ---------- Expand SELECT * (US-P113.5.2) ----------

/** A SELECT list that is * alone, right before the caret or a space past it: SELECT [DISTINCT | ALL] *. */
const STAR_AT = /\bSELECT\s+(?:(?:DISTINCT|ALL)\s+)?\*\s*$/i;
/** The option's label. */
export const EXPAND_STAR = "Expand * to columns";

/** "Expand * to columns" right after a SELECT list that is * alone (US-P113.5.2): picked, the * becomes the columns of the tables its FROM
 *  names, each table's in their order — alias.col (the table as written where it has none) when there are several tables or the one has
 *  an alias, else the bare names; each once. None for count(*) or a * in an expression, nor while a table's columns aren't known. */
export const starSource = (cols: () => ColumnsOf | undefined, at?: StatementAt, quote = "\"") => async (cx: CompletionContext): Promise<CompletionResult | null> => {
  const get = cols(), m = cx.matchBefore(STAR_AT);
  if (!get || !m || inLiteral(cx)) return null;
  const doc = cx.state.doc.toString(), s = at?.(doc, cx.pos);
  const from = s ? s.from : 0, stmt = doc.slice(from, s ? Math.max(s.to, cx.pos) : doc.length);
  const rel = m.from + m.text.lastIndexOf("*") - from;
  if (rel < 0) return null;
  // The SELECT it belongs to: the innermost bracket around it (a CTE's, a subquery's), else the statement's
  const inner = brackets(stmt).filter((b) => b.open < rel && rel < b.close).pop();
  const base = inner ? inner.open + 1 : 0, top = topLevel(stmt.slice(base, inner ? inner.close : stmt.length)), after = top.slice(rel - base + 1);
  if (top[rel - base] !== "*" || !/^\s*FROM\b/i.test(after)) return null;
  const srcs = sourcesOf(after);
  if (!srcs.length) return null;
  const derived = derivedOf(stmt);
  const lists = await Promise.all(srcs.map((x) => columnsVia(x.name, derived, get, cx.explicit ? 600 : 300)));
  if (cx.aborted || lists.some((l) => !l?.length)) return null;
  const qualify = srcs.length > 1 || !!srcs[0].alias;
  const text = [...new Set(srcs.flatMap((x, i) => (lists[i] ?? []).map((c) => (qualify ? `${x.alias ?? x.name}.` : "") + ident(c.name, quote))))].join(", ");
  const star = from + rel;
  return {
    from: cx.pos, filter: false,
    options: [{ label: EXPAND_STAR, detail: text.length > 48 ? `${text.slice(0, 47)}…` : text, type: "text", boost: 30,
      apply: (view, c) => view.dispatch(view.state.update({ ...insertCompletionText(view.state, text, star, star + 1), annotations: pickedCompletion.of(c) })) }],
  };
};

// ---------- The user's own snippets (US-P113.6.1) ----------

/** A snippet of the user's: its name, the prefix typed to get it, and its text (${field} marks a field Tab goes to, as in SNIPPETS). */
export interface SqlSnippet { id: string; name: string; prefix: string; body: string }
/** A prefix: one word, as completion matches what is typed. */
const PREFIX = /^[\w$]+$/;

/** What keeps a snippet from being saved; undefined: nothing. list: the user's snippets, each prefix once among them (id: the one edited). */
export function snippetProblem(s: Pick<SqlSnippet, "name" | "prefix" | "body">, list: readonly SqlSnippet[] = [], id?: string): string | undefined {
  if (!s.name.trim()) return "Give it a name.";
  if (!PREFIX.test(s.prefix)) return "The prefix is one word: letters, digits, _ or $.";
  if (!s.body.trim()) return "Write the snippet's text.";
  if (list.some((x) => x.id !== id && x.prefix.toLowerCase() === s.prefix.toLowerCase())) return `Another of your snippets has the prefix ${s.prefix}.`;
  return undefined;
}
/** The user's snippets as kept (the settings document; this browser): the well-formed ones. */
export const snippetsOf = (v: unknown): SqlSnippet[] => (Array.isArray(v) ? v : []).filter((s): s is SqlSnippet =>
  !!s && typeof s === "object" && typeof s.id === "string" && typeof s.name === "string" && typeof s.prefix === "string" && PREFIX.test(s.prefix) && typeof s.body === "string" && !!s.body.trim());
/** list with s added at its end, or in place of the one with its id. */
export const putSnippet = (list: readonly SqlSnippet[], s: SqlSnippet): SqlSnippet[] => (list.some((x) => x.id === s.id) ? list.map((x) => (x.id === s.id ? s : x)) : [...list, s]);
/** list without the snippet with id. */
export const dropSnippet = (list: readonly SqlSnippet[], id: string): SqlSnippet[] => list.filter((x) => x.id !== id);
/** A new snippet's id. */
export const snippetId = () => `s${Date.now().toString(36)}${Math.random().toString(36).slice(2, 7)}`;
/** The user's snippets as options: their text as written, ranked before a built-in snippet of the same prefix (boost). */
const userOptions = (list: readonly SqlSnippet[]): Completion[] =>
  snippetsOf(list).map((s) => snippetCompletion(s.body, { label: s.prefix, detail: s.name, type: "text", boost: 1 }));
