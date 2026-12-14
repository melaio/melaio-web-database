// Spec P5, US-P5.3.4: the pure parts of SCR-DBW-ADMIN-TRANSFORMS — which
// connections take a transform, the form's draft and what it saves, and the
// line that says a transform is not a security layer.
import type { AdminTransform, TransformInput } from "./api";

/** The engines a transform can be set on (the server's transformDrivers). */
export const TRANSFORM_DRIVERS: readonly string[] = ["postgres", "mysql", "sqlite", "clickhouse"];
export const takesTransform = (driver?: string): boolean => !!driver && TRANSFORM_DRIVERS.includes(driver);

/** Shown on the screen at all times (US-P5.3.4 AC4). */
export const NOT_SECURITY =
  "A transform is not a security layer: anyone who can query this table still reads its raw rows by changing the SQL. To keep data from people, use roles and grants.";

export type ColumnDraft = { name: string; expr: string };
export type TransformDraft = { id?: string; schema: string; table: string; columns: ColumnDraft[]; filter: string };

export const emptyDraft = (): TransformDraft => ({ schema: "", table: "", columns: [{ name: "", expr: "" }], filter: "" });

export const draftOf = (t: AdminTransform): TransformDraft => ({
  id: t.id, schema: t.schema, table: t.table, columns: (t.columns ?? []).map((c) => ({ ...c })), filter: t.filter ?? "",
});

/** What API-DB-TRANSFORM-SAVE takes: blank column rows and a blank filter left out. */
export function inputOf(connection: string, d: TransformDraft): TransformInput {
  const columns = d.columns.map((c) => ({ name: c.name.trim(), expr: c.expr })).filter((c) => c.name || c.expr.trim());
  const filter = d.filter.trim();
  return { connection, schema: d.schema.trim(), table: d.table.trim(), ...(columns.length ? { columns } : {}), ...(filter ? { filter } : {}) };
}

export const tableOf = (t: { schema: string; table: string }): string => (t.schema ? `${t.schema}.${t.table}` : t.table);
