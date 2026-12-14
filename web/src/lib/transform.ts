// US-P5.3.1 (spec P5): the line a query result shows when a table's transform shaped it on the server — which
// transform and its version, how many rows its filter kept, or why it wasn't applied. No React here:
// scripts/test-transform.mjs runs it as it is.
import type { DBTransformNote } from "./types";

/** What a table's transform did to a result, in one line; "" when none ran on it. */
export function transformLine(n?: DBTransformNote): string {
  if (!n) return "";
  const name = `Transform ${n.schema ? `${n.schema}.` : ""}${n.table} v${n.version}`;
  if (!n.applied) return `${name} not applied: ${n.skipped || "it can't run on this result"}. The rows are the table's own.`;
  const out = [`${name} applied`];
  // The filter runs on the rows the LIMIT let through: no second query fills the LIMIT up.
  if (n.kept < n.total) out.push(`filtered ${n.kept.toLocaleString()}/${n.total.toLocaleString()} rows`);
  if (n.errors) out.push(`${n.errors.toLocaleString()} row${n.errors === 1 ? "" : "s"} failed${n.error ? `: ${n.error}` : ""}`);
  return out.join(" · ");
}
