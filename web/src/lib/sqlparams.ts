// Parameters in a query tab's SQL — :name, ${name} and, where the engine
// takes them, ? — found outside strings and comments, asked for in a form,
// and written into the SQL as literals before it runs: the engine sees plain
// statements, quoted as it quotes.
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
  const s = driver === "mysql" || driver === "clickhouse" ? v.replace(/\\/g, "\\\\") : v;
  return "'" + s.replace(/'/g, "''") + "'";
}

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
