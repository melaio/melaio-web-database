// Apply to grid (US-P7.1.2): what the JSON of the JSON Playground changes in the table page it was opened on. Pure:
// it gives the grid's pending edits, or why there can be none; nothing is sent. The grid's own Save writes them.
import { MASKED } from "./share";
import type { DBResultCol, DBValue } from "./types";

/** The page the playground opened on: its columns and rows as read, and which columns are the primary key, blurred, or not editable in the grid. */
export interface ApplyTable { columns: DBResultCol[]; rows: DBValue[][]; keys: string[]; hidden: string[]; locked: string[] }
/** The editor's content: text in its text view, else the value. */
export type Draft = { json: unknown } | { text: string };
export type GridEdits = Record<number, Record<string, DBValue>>;
/** edits: per row of the page, only the cells that changed; empty when errors has anything. */
export interface ApplyCheck { edits: GridEdits; changed: number; errors: string[] }

export const isJSONCol = (type: string) => /json/i.test(type);

/** A cell as JSON: a json column's text (or text that is a JSON object or array) parsed, else the value as it is. */
export function cellJSON(v: DBValue, jsonCol: boolean, parse: (text: string) => unknown = (t) => JSON.parse(t)): unknown {
  if (typeof v !== "string") return v;
  const t = v.trim();
  if (!jsonCol && !/^[[{]/.test(t)) return v;
  try { return parse(t); } catch { return v; }
}

/** A number JSON.parse would round, as it is written. */
class BigNum {
  src: string;
  constructor(src: string) { this.src = src; }
}
const TAG = "\uE000num:";
const TOKEN = /"[^"\\]*(?:\\[^][^"\\]*)*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g;
/** A number's digits, without its sign, point, exponent and outer zeros. */
const digits = (s: string) => s.replace(/e.*$/i, "").replace(/[-.]/g, "").replace(/^0+|0+$/g, "");
const unsafe = (n: number) => !Number.isFinite(n) || (Number.isInteger(n) && !Number.isSafeInteger(n));
const rounds = (src: string) => unsafe(Number(src)) || digits(src) !== digits(String(Number(src)));

/** JSON.parse that keeps the numbers it would round as they are written (BigNum). */
function parseExact(text: string): unknown {
  const plain: unknown = JSON.parse(text);
  const tagged = text.replace(TOKEN, (t) => (t[0] !== '"' && rounds(t) ? JSON.stringify(TAG + t) : t));
  if (tagged === text) return plain;
  return JSON.parse(tagged, (_, v: unknown) => (typeof v === "string" && v.startsWith(TAG) ? new BigNum(v.slice(TAG.length)) : v));
}

const isObject = (x: unknown): x is Record<string, unknown> => typeof x === "object" && x !== null && !Array.isArray(x) && !(x instanceof BigNum);

/** Whether the draft's value now is what the cell was: key order doesn't count, and a big number is the same when it is as the editor showed it (rounded). */
function same(was: unknown, now: unknown): boolean {
  if (now instanceof BigNum) {
    const n = was instanceof BigNum ? Number(was.src) : was;
    return (was instanceof BigNum && was.src === now.src) || (typeof n === "number" && now.src === String(n));
  }
  if (was instanceof BigNum) return Number(was.src) === now;
  if (Array.isArray(was)) return Array.isArray(now) && was.length === now.length && was.every((x, i) => same(x, now[i]));
  if (!isObject(was) || !isObject(now)) return was === now;
  const ks = Object.keys(was);
  return ks.length === Object.keys(now).length && ks.every((k) => Object.hasOwn(now, k) && same(was[k], now[k]));
}

/** Whether x holds a number that a JavaScript number can't hold exactly. */
function inexact(x: unknown): boolean {
  if (x instanceof BigNum) return true;
  if (typeof x === "number") return unsafe(x);
  if (Array.isArray(x)) return x.some(inexact);
  return isObject(x) && Object.values(x).some(inexact);
}

const keyPart = (x: unknown) => (x === null ? "null" : typeof x === "object" && !(x instanceof BigNum) ? JSON.stringify(x) : "=" + (x instanceof BigNum ? x.src : String(x)));
const rowsOf = (n: number) => `${n.toLocaleString()} row${n === 1 ? "" : "s"}`;

/** What the draft changes on the page. Rows that aren't in it, and columns an object leaves out, stay as they are. */
export function jsonApply(t: ApplyTable, draft: Draft): ApplyCheck {
  const no = (...errors: string[]): ApplyCheck => ({ edits: {}, changed: 0, errors });
  const at = new Map(t.columns.map((c, j) => [c.name, j]));
  const keyErrors = t.keys.flatMap((k) => (!at.has(k) ? [`Key column ${k} isn't shown in the grid: show it in Columns, then open the JSON again.`]
    : t.hidden.includes(k) ? [`Key column ${k} is blurred: view its values in the grid, then open the JSON again.`] : []));
  if (keyErrors.length) return no(...keyErrors);

  let list: unknown;
  if ("text" in draft) {
    try { list = parseExact(draft.text); } catch (e) { return no(`The text isn't valid JSON: ${e instanceof Error ? e.message : String(e)}`); }
  } else list = draft.json;
  if (!Array.isArray(list)) return no("The JSON isn't an array of objects, one per row.");

  // Why it's blocked → the items (1-based) it is so for.
  const why = new Map<string, number[]>();
  const fail = (reason: string, i: number) => { const l = why.get(reason); if (l) l.push(i + 1); else why.set(reason, [i + 1]); };
  const keyOf = (value: (k: string) => unknown) => JSON.stringify(t.keys.map((k) => keyPart(value(k))));
  const jsonCol = t.columns.map((c) => isJSONCol(c.type));
  const cell = (i: number, j: number) => cellJSON(t.rows[i][j] ?? null, jsonCol[j], parseExact);
  const rowAt = new Map(t.rows.map((_, i) => [keyOf((k) => cell(i, at.get(k)!)), i]));

  const keyed = list.map((o: unknown, i) => {
    if (!isObject(o)) { fail("not an object", i); return undefined; }
    const missing = t.keys.filter((k) => o[k] === undefined);
    if (missing.length) { fail(`no key column ${missing.join(", ")}`, i); return undefined; }
    return keyOf((k) => o[k]);
  });
  const times = new Map<string, number>();
  for (const k of keyed) if (k !== undefined) times.set(k, (times.get(k) ?? 0) + 1);

  const edits: GridEdits = {};
  list.forEach((o: unknown, i) => {
    if (!isObject(o)) return;
    for (const c of Object.keys(o)) if (!at.has(c)) fail(`column ${c} isn't in the grid`, i);
    const k = keyed[i];
    if (k === undefined) return;
    if (times.get(k)! > 1) { fail(`the same key ${t.keys.join(", ")} more than once`, i); return; }
    const row = rowAt.get(k);
    if (row === undefined) { fail(`key ${t.keys.join(", ")} isn't on this page`, i); return; }
    const values: Record<string, DBValue> = {};
    for (const [c, j] of at) {
      const now = Object.hasOwn(o, c) ? o[c] : undefined;
      if (now === undefined || t.keys.includes(c)) continue;
      if (t.hidden.includes(c)) { if (now !== MASKED) fail(`column ${c} is blurred, its value can't be changed here`, i); continue; }
      const raw = t.rows[row][j] ?? null, was = cell(row, j);
      if (same(was, now)) continue;
      if (t.locked.includes(c)) { fail(`column ${c} can't be edited in the grid`, i); continue; }
      const parsed = typeof raw === "string" && was !== raw; // the editor had its JSON, not its text
      if (inexact(now) || (parsed && inexact(was))) { fail(`column ${c} has a number too big or too precise for JavaScript, it would lose digits: edit this cell in the grid`, i); continue; }
      // A json column takes JSON text (a string in its quotes), unless its text wasn't JSON to begin with.
      const asJSON = typeof now === "object" || (jsonCol[j] && (parsed || typeof raw !== "string"));
      const v = now === null ? null : asJSON ? JSON.stringify(now) : (now as DBValue);
      if (v !== raw) values[c] = v;
    }
    if (Object.keys(values).length) edits[row] = values;
  });
  if (why.size) return no(...[...why].map(([reason, items]) => `${rowsOf(items.length)}: ${reason} (item ${items.slice(0, 5).join(", ")}${items.length > 5 ? "…" : ""})`));
  return { edits, changed: Object.keys(edits).length, errors: [] };
}

/** Puts the draft's changes in the grid, then closes; a draft that can't be applied, or changes nothing, does neither. */
export function applyDraft(t: ApplyTable, draft: Draft, onApply: (edits: GridEdits) => void, close: () => void): ApplyCheck {
  const c = jsonApply(t, draft);
  if (!c.errors.length && c.changed) { onApply(c.edits); close(); }
  return c;
}

/** The draft as a link shares it (US-P7.3.3), or why it can't be: text that isn't JSON, or a number that would reach the link rounded. */
export function shareDraft(draft?: Draft): { json?: unknown; why?: string } {
  if (!draft) return { why: "The JSON isn't loaded yet" };
  if (!("text" in draft)) return draft.json === undefined ? { why: "There is no JSON to share" } : { json: draft.json };
  let json: unknown;
  try { json = JSON.parse(draft.text); } catch (e) { return { why: `Can't share: the text isn't valid JSON (${e instanceof Error ? e.message : String(e)})` }; }
  const lost = draft.text.match(TOKEN)?.find((t) => t[0] !== '"' && (!Number.isFinite(Number(t)) || digits(t) !== digits(String(Number(t)))));
  return lost ? { why: `Can't share: ${lost} is too big or too precise for JavaScript, it would lose digits. Put it in quotes to share it as text.` } : { json };
}

/** Why a table's JSON can't go to its grid at all (no Apply button then), or undefined. */
export function applyWhyNot(t: { driver?: string; kind: "table" | "view"; keys: string[]; write: boolean }): string | undefined {
  if (t.driver === "mongodb" || t.driver === "clickhouse") return `Apply to grid isn't there for ${t.driver === "mongodb" ? "MongoDB" : "ClickHouse"}: only for PostgreSQL, MySQL and SQLite tables.`;
  if (t.kind !== "table") return "Can't apply to the grid: this is a view, its rows are read only.";
  if (!t.keys.length) return "Can't apply to the grid: the table has no primary key to find the rows by.";
  if (!t.write) return "Can't apply to the grid: you don't have write permission here.";
  return undefined;
}
export const QUERY_NO_APPLY = "Can't apply to the grid: these are a query's rows. Open the table itself to apply changes.";
