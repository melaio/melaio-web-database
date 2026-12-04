// Rows copied from a grid as text another tool takes: TSV (a spreadsheet),
// CSV, JSON, JSON lines, a Markdown table, INSERT statements, an IN list of
// the first column's values, or a WHERE clause that finds them.
import type { DBDriver, DBValue } from "./types";

export type CopyFormat = "tsv-head" | "tsv" | "csv" | "json" | "jsonl" | "markdown" | "insert" | "in" | "where";
export const COPY_FORMATS: { v: CopyFormat; label: string }[] = [
  { v: "tsv-head", label: "TSV with headers (for a spreadsheet)" }, { v: "tsv", label: "TSV" }, { v: "csv", label: "CSV" },
  { v: "json", label: "JSON" }, { v: "jsonl", label: "JSON lines" }, { v: "markdown", label: "Markdown table" },
  { v: "insert", label: "INSERT statements" }, { v: "in", label: "IN list (the first column)" }, { v: "where", label: "WHERE clause" },
];

const quoteFor = (d?: DBDriver) => (n: string) => (d === "mysql" || d === "clickhouse" ? "`" + n.replace(/`/g, "``") + "`" : '"' + n.replace(/"/g, '""') + '"');
const text = (v: DBValue) => (v === null ? "" : String(v));
const lit = (v: DBValue) => (v === null ? "NULL" : typeof v === "number" ? String(v) : typeof v === "boolean" ? (v ? "TRUE" : "FALSE") : "'" + String(v).replace(/'/g, "''") + "'");
const csvCell = (v: DBValue) => { const s = text(v); return /[",\n\r]/.test(s) ? '"' + s.replace(/"/g, '""') + '"' : s; };
const tsvCell = (v: DBValue) => text(v).replace(/[\t\n\r]/g, " ");
const mdCell = (v: DBValue) => (v === null ? "NULL" : text(v)).replace(/\|/g, "\\|").replace(/\r?\n/g, "<br>");

/** rows (each in cols' order) as fmt; table: the name INSERT statements go into (as the engine writes it). */
export function copyAs(fmt: CopyFormat, cols: string[], rows: DBValue[][], o: { driver?: DBDriver; table?: string } = {}): string {
  const q = quoteFor(o.driver);
  const obj = (r: DBValue[]) => Object.fromEntries(cols.map((c, i) => [c, r[i] ?? null]));
  switch (fmt) {
    case "tsv": return rows.map((r) => r.map(tsvCell).join("\t")).join("\n");
    case "tsv-head": return [cols.map(tsvCell).join("\t"), ...rows.map((r) => r.map(tsvCell).join("\t"))].join("\n");
    case "csv": return [cols.map(csvCell).join(","), ...rows.map((r) => r.map(csvCell).join(","))].join("\n") + "\n";
    case "json": return JSON.stringify(rows.map(obj), null, 2);
    case "jsonl": return rows.map((r) => JSON.stringify(obj(r))).join("\n");
    case "markdown": return [`| ${cols.map(mdCell).join(" | ")} |`, `|${cols.map(() => " --- ").join("|")}|`, ...rows.map((r) => `| ${r.map(mdCell).join(" | ")} |`)].join("\n");
    case "insert": {
      const t = o.table ?? "my_table", names = cols.map(q).join(", ");
      return rows.map((r) => `INSERT INTO ${t} (${names}) VALUES (${r.map(lit).join(", ")});`).join("\n");
    }
    case "in": return `(${[...new Set(rows.map((r) => lit(r[0] ?? null)))].join(", ")})`;
    case "where": return rows.map((r) => "(" + cols.map((c, i) => (r[i] === null || r[i] === undefined ? `${q(c)} IS NULL` : `${q(c)} = ${lit(r[i])}`)).join(" AND ") + ")").join("\nOR ");
  }
}
