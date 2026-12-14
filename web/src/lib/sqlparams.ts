// Parameters in a query tab's SQL — :name, ${name} and, where the engine
// takes them, ? — found outside strings and comments, asked for in a form,
// and written into the SQL as literals before it runs: the engine sees plain
// statements, quoted as it quotes. PostgreSQL's $1, $2… count too, and
// values pasted at once (a list, [ … ], { … }, an ORM's log) fill the form.
import { loose } from "./explain";
import type { DBDriver } from "./types";

/** A parameter in the text: its key (a positional ? is ?1, ?2…), where it is and how long. */
export type ParamHit = { key: string; at: number; len: number };
/** A value given for one: written in as typed when raw, else as a literal. */
export type ParamValue = { v: string; raw?: boolean };

/** The parameters of text, in order. ? counts only where the engine takes it (not PostgreSQL: there it's jsonb's operator); ::cast isn't one. */
export function findParams(text: string, driver?: DBDriver): ParamHit[] {
  const out: ParamHit[] = [];
  const n = text.length;
  const positional = driver === "mysql" || driver === "sqlite" || driver === "clickhouse";
  let q = 0;
  for (let i = 0; i < n; ) {
    const c = text[i];
    if (c === "'" || c === '"' || c === "`") {
      let j = i + 1;
      while (j < n) {
        if (text[j] === "\\" && (driver === "mysql" || driver === "clickhouse")) { j += 2; continue; }
        if (text[j] === c) { if (text[j + 1] === c) { j += 2; continue; } break; }
        j++;
      }
      i = j + 1;
      continue;
    }
    if ((c === "-" && text[i + 1] === "-") || (c === "#" && driver === "mysql")) { const j = text.indexOf("\n", i); i = j < 0 ? n : j + 1; continue; }
    if (c === "/" && text[i + 1] === "*") { const j = text.indexOf("*/", i + 2); i = j < 0 ? n : j + 2; continue; }
    if (c === "$") {
      const p = /^\$\{([A-Za-z_][\w.]*)\}/.exec(text.slice(i, i + 80));
      if (p) { out.push({ key: p[1], at: i, len: p[0].length }); i += p[0].length; continue; }
      const num = driver === "postgres" ? /^\$(\d+)(?![\w$])/.exec(text.slice(i, i + 12)) : null;
      if (num) { out.push({ key: num[0], at: i, len: num[0].length }); i += num[0].length; continue; }
      const tag = driver === "postgres" ? /^\$\w*\$/.exec(text.slice(i, i + 64))?.[0] : undefined;
      if (tag) { const j = text.indexOf(tag, i + tag.length); i = j < 0 ? n : j + tag.length; continue; }
    }
    if (c === ":" && text[i - 1] !== ":" && text[i + 1] !== ":") {
      const m = /^:([A-Za-z_]\w*)/.exec(text.slice(i, i + 80));
      if (m) { out.push({ key: m[1], at: i, len: m[0].length }); i += m[0].length; continue; }
    }
    if (c === "?" && positional) out.push({ key: `?${++q}`, at: i, len: 1 });
    i++;
  }
  return out;
}

/** A value as an SQL literal: numbers, NULL, TRUE / FALSE as they are, anything else quoted (MySQL and ClickHouse escape backslashes too); raw: as typed. */
export function sqlLiteral(v: string, raw: boolean, driver?: DBDriver): string {
  if (raw) return v;
  const t = v.trim();
  if (/^-?\d+(\.\d+)?$/.test(t)) return t;
  if (/^(null|true|false)$/i.test(t)) return t.toUpperCase();
  return quote(v, driver);
}

/** v as an SQL string, quoted as the engine quotes (MySQL and ClickHouse escape backslashes too). */
const quote = (v: string, driver?: DBDriver) =>
  "'" + (driver === "mysql" || driver === "clickhouse" ? v.replace(/\\/g, "\\\\") : v).replace(/'/g, "''") + "'";

/** text with each parameter written in (one without a value stays as it is). */
export function fillParams(text: string, hits: ParamHit[], vals: Record<string, ParamValue>, driver?: DBDriver): string {
  let out = "", at = 0;
  for (const h of hits) {
    const x = vals[h.key];
    out += text.slice(at, h.at) + (x ? sqlLiteral(x.v, !!x.raw, driver) : text.slice(h.at, h.at + h.len));
    at = h.at + h.len;
  }
  return out + text.slice(at);
}

/** SQL as an ORM logs it — TypeORM's `query: … -- PARAMETERS: […]`, MyBatis' `==>  Preparing: …` / `==> Parameters: 2(Long), juno(String)` / `<== Total: 1` — as the statement and the values logged after it (undefined: none). Other text comes back trimmed. */
export function splitLogged(text: string): { sql: string; values?: string } {
  let sql = text.replace(/\r\n?/g, "\n").replace(/\n[^\n]*<==[^\n]*/g, "").trim();
  let values: string | undefined;
  const p = /(?:\s--|(?:^|\n)[^\n]*?==>)[ \t]*PARAMETERS[ \t]*:([\s\S]*)$/i.exec(sql);
  if (p) { values = p[1].trim() || undefined; sql = sql.slice(0, p.index); }
  sql = sql.replace(/^(?:[^\n]*?==>[ \t]*Preparing|[ \t]*query)[ \t]*:[ \t]*/i, "");
  return { sql: sql.trim(), values };
}

/** Values pasted at once — a JSON object (by name), a JSON array, or a list as ORMs log it (2, 'juno', NULL; MyBatis' 2(Long), juno(String)) — given to keys: from an object by name, else $n / ?n by their number and names in order. An array goes in as a list (1, 2, 3) for IN (…). Throws on text it can't read. */
export function pasteParams(input: string, keys: string[], driver?: DBDriver): Record<string, ParamValue> {
  const s = input.trim();
  if (!s) return {};
  const got = /^[[{]/.test(s) ? loose(s) : splitList(/^\([\s\S]*\)$/.test(s) ? s.slice(1, -1) : s).map(typedValue);
  const out: Record<string, ParamValue> = {};
  if (got && typeof got === "object" && !Array.isArray(got)) {
    const named = got as Record<string, unknown>;
    for (const k of keys) if (Object.prototype.hasOwnProperty.call(named, k)) out[k] = asParam(named[k], driver);
    return out;
  }
  if (!Array.isArray(got)) throw new Error("Expected values as a list, [ … ] or { … }.");
  let next = 0;
  for (const k of keys) {
    const num = /^[$?](\d+)$/.exec(k);
    const i = num ? Number(num[1]) - 1 : next++;
    if (i < got.length) out[k] = asParam(got[i], driver);
  }
  return out;
}

/** A logged list split at its top-level commas — not inside quotes or brackets; a quote opens a string only at a value's start (O'Brien stays one value). */
function splitList(s: string): string[] {
  const out: string[] = [];
  let start = 0, q = "", depth = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (q) { if (c === "\\") i++; else if (c === q) q = ""; continue; }
    if ((c === "'" || c === '"') && !s.slice(start, i).trim()) q = c;
    else if ("([{".includes(c)) depth++;
    else if (")]}".includes(c)) depth = Math.max(0, depth - 1);
    else if (c === "," && !depth) { out.push(s.slice(start, i).trim()); start = i + 1; }
  }
  out.push(s.slice(start).trim());
  return out.filter(Boolean);
}

/** A number as logged, kept as its digits (a Long past 2^53 stays exact). */
class Num {
  text: string;
  constructor(text: string) { this.text = text; }
}
const NUM = /^[-+]?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?$/i;
const NUMBER_TYPE = /^(?:byte|short|int|integer|tinyint|smallint|bigint|long|biginteger|float|double|real|numeric|decimal|bigdecimal)$/i;

/** One logged value: 'quoted' / "quoted" as text; MyBatis' value(Type) by its type (numbers, booleans, anything else text); else NULL, TRUE / FALSE and numbers as they read, the rest text. */
function typedValue(raw: string): unknown {
  const t = /^([\s\S]*)\(([A-Za-z]\w*)\)$/.exec(raw);
  const v = (t ? t[1] : raw).trim(), type = t?.[2];
  if (v.length > 1 && /^(['"])[\s\S]*\1$/.test(v)) return unquote(v);
  if (type && NUMBER_TYPE.test(type)) {
    if (!NUM.test(v)) throw new Error(`Not a number: ${raw}`);
    return new Num(v);
  }
  if (type && /^bool(ean)?$/i.test(type)) {
    if (!/^(true|false)$/i.test(v)) throw new Error(`Not a boolean: ${raw}`);
    return v.toLowerCase() === "true";
  }
  if (type) return v;
  if (/^(null|undefined)$/i.test(v)) return null;
  if (/^(true|false)$/i.test(v)) return v.toLowerCase() === "true";
  return NUM.test(v) ? new Num(v) : v;
}

/** A quoted logged value's text: "…" read as JSON, '…' with '' and \' as one quote. */
function unquote(v: string): string {
  if (v[0] === '"') {
    try { const s = JSON.parse(v); if (typeof s === "string") return s; } catch { /* read as written */ }
  }
  return v.slice(1, -1).replace(/''|\\'/g, "'");
}

/** A pasted value as the form holds it: numbers, NULL, TRUE / FALSE as they read; text that would read as one quoted, SQL ticked; a list as its literals. */
function asParam(x: unknown, driver?: DBDriver): ParamValue {
  if (x === null || x === undefined) return { v: "NULL" };
  if (typeof x === "boolean") return { v: x ? "TRUE" : "FALSE" };
  if (x instanceof Num || typeof x === "number") {
    const n = x instanceof Num ? x.text : String(x);
    return /^-?\d+(\.\d+)?$/.test(n) ? { v: n } : { v: n, raw: true };
  }
  if (Array.isArray(x)) return { v: x.map((e) => { const p = asParam(e, driver); return sqlLiteral(p.v, !!p.raw, driver); }).join(", "), raw: true };
  const s = typeof x === "object" ? JSON.stringify(x) : String(x);
  return sqlLiteral(s, false, driver) === quote(s, driver) ? { v: s } : { v: quote(s, driver), raw: true };
}
