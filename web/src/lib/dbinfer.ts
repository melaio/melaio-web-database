// Foreign keys the database doesn't declare, guessed from names: a column
// x_id (or xId) that isn't in a declared one points at the table x / xs / xes
// (y → ies) whose primary key is one column of a type alike — numbers with
// numbers, text with text, uuid with uuid. Accepted ones are drawn in the
// diagram (dashed); nothing changes in the database.
import type { DBTableInfo } from "./types";

export interface GuessedLink { key: string; from: string; col: string; to: string; refCol: string }

/** A type's family: what can point at what. */
const family = (t: string) => {
  const s = t.toLowerCase();
  if (s.includes("uuid")) return "uuid";
  if (/int|serial|numeric|decimal|number/.test(s)) return "num";
  if (/char|text|string|clob/.test(s)) return "text";
  return s;
};
const plurals = (b: string) => [b, b + "s", b + "es", b.endsWith("y") ? b.slice(0, -1) + "ies" : ""].filter(Boolean);

export const linkKey = (from: string, col: string, to: string, refCol: string) => `${from}.${col}→${to}.${refCol}`;

export function guessLinks(list: DBTableInfo[]): GuessedLink[] {
  const byLower = new Map(list.map((t) => [t.name.toLowerCase(), t]));
  const out: GuessedLink[] = [];
  for (const t of list) {
    const declared = new Set(t.foreignKeys.flatMap((f) => f.columns));
    const lonePK = t.columns.filter((c) => c.key).length === 1;
    for (const c of t.columns) {
      if (declared.has(c.name) || (c.key && lonePK)) continue; // a table's own key isn't a reference (a composite one may be)
      const m = /^(.+)_id$/i.exec(c.name) ?? /^(.*[a-z])Id$/.exec(c.name);
      if (!m) continue;
      for (const n of plurals(m[1].toLowerCase())) {
        const p = byLower.get(n);
        const pk = p?.columns.filter((x) => x.key) ?? [];
        if (!p || pk.length !== 1 || family(pk[0].type) !== family(c.type)) continue;
        out.push({ key: linkKey(t.name, c.name, p.name, pk[0].name), from: t.name, col: c.name, to: p.name, refCol: pk[0].name });
        break;
      }
    }
  }
  return out;
}
