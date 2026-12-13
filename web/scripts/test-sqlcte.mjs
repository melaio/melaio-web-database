// US-P113.5.1: completion that understands CTEs and subqueries (derivedOf / columnsVia in src/lib/sqltables.ts, through columnSource) in a
// real CodeMirror state, the same in the desktop (melaio-one/frontend) and web (melaio-db-server/web) scripts: a CTE's columns after its name
// and a dot, with no table read for it (AC1); a subquery in FROM / JOIN by its alias (AC2); a CTE of SELECT * through the tab's TableInfo
// cache, nothing while its source isn't known (AC3); a CTE over a table of the same name, in its statement only (AC4); a CTE over the one
// before it (AC5).
// Run from frontend/ (web/ in melaio-db-server): npm run test:sqlcte  (exit 1 on a failed check)
import { readFileSync } from "node:fs";
import { createServer } from "vite";

const vite = await createServer({
  configFile: false, logLevel: "error", appType: "custom",
  optimizeDeps: { noDiscovery: true, include: [] },
  server: { middlewareMode: true, hmr: false, ws: false, watch: null },
});
let failed = 0;
const ok = (cond, what) => { console.log(cond ? "ok  " : "FAIL", what); if (!cond) failed++; };
const text = (p) => readFileSync(new URL(p, import.meta.url), "utf8");

/** Stands in for SqlEditor's sqlStatementAt on these short texts: split at ;, past leading spaces. */
const at = (doc, pos) => {
  let from = 0;
  for (const part of doc.split(";")) {
    const to = from + part.length;
    if (pos <= to) return { from: from + /^\s*/.exec(part)[0].length, to };
    from = to + 1;
  }
};

try {
  const T = await vite.ssrLoadModule("/src/lib/sqltables.ts");
  const { EditorState } = await import("@codemirror/state");
  const { CompletionContext } = await import("@codemirror/autocomplete");
  /** The fixture: orders and customers, both in public. */
  const INFO = {
    orders: { columns: [{ name: "id", type: "int" }, { name: "customer_id", type: "int" }, { name: "total", type: "numeric" }], foreignKeys: [] },
    customers: { columns: [{ name: "id", type: "int" }, { name: "name", type: "text" }], foreignKeys: [] },
  };
  const tree = [{ name: "public", objects: Object.keys(INFO).map((name) => ({ name, type: "table" })) }];
  /** A query tab: its TableInfo cache over a fake api.dbTable that records each table it reads. */
  const tab = () => {
    const reads = [];
    const r = T.tableReader(new Map(), tree, "public", async (_schema, name) => { reads.push(name); return INFO[name]; });
    return { reads, columnsOf: r.columnsOf };
  };
  /** columnSource at s (| the caret) with these columns; the options' labels, comma-separated. */
  const complete = async (s, get) => {
    const pos = s.indexOf("|");
    const state = EditorState.create({ doc: s.replace("|", ""), selection: { anchor: pos } });
    return T.columnSource(() => get, at)(new CompletionContext(state, pos, false));
  };
  const labels = (r) => (r?.options ?? []).map((o) => o.label).join(",");
  const cols = async (s, t) => labels(await complete(s, t.columnsOf));

  // ---------- AC1: a CTE's columns after its name and a dot; no dbTable for it ----------
  {
    const t = tab();
    const got = await cols("WITH recent AS (SELECT id, total FROM orders) SELECT recent.|", t);
    ok(got === "id,total", `AC1 recent. gives id and total — ${got}`);
    ok(!t.reads.some((n) => n.toLowerCase() === "recent"), `AC1 no dbTable for recent — read: ${t.reads.join(",") || "nothing"}`);
    ok(await cols("WITH recent AS (SELECT id, total FROM orders) SELECT r.| FROM recent r", t) === "id,total", "AC1 by the alias its FROM gives it, too");
    ok(await cols("WITH r(a, b) AS (SELECT id, total FROM orders) SELECT r.|", t) === "a,b", "AC1 a CTE's column list names its columns");
    const named = await cols("WITH r AS (SELECT o.id, sum(o.total) AS spent, count(*) n, max(o.total) FROM orders o GROUP BY o.id) SELECT r.|", t);
    ok(named === "id,spent,n", `AC1 alias.col, AS and a bare alias name a column; an expression with no name gives none — ${named}`);
    ok(await cols('WITH "Recent" AS (SELECT id FROM orders), more AS (SELECT total FROM orders) SELECT more.|', t) === "total", "AC1 the next CTE after a comma, a quoted one before it");
    ok(text("../src/components/SqlEditor.tsx").includes("columnSource(() => cols.current, sqlStatementAt)"), "AC1 the editor's SQL completion uses columnSource");
  }

  // ---------- AC2: a subquery in FROM / JOIN by its alias ----------
  {
    const t = tab();
    ok(await cols("SELECT * FROM (SELECT id, total FROM orders) x WHERE x.|", t) === "id,total", "AC2 x. gives the subquery's id and total");
    ok(await cols("SELECT * FROM (SELECT id, total FROM orders) AS x WHERE x.|", t) === "id,total", "AC2 with AS before the alias");
    ok(await cols("SELECT * FROM customers c JOIN (SELECT customer_id, sum(total) AS spent FROM orders GROUP BY customer_id) s ON s.|", t) === "customer_id,spent", "AC2 a subquery in JOIN");
    ok(!t.reads.includes("x") && !t.reads.includes("s"), "AC2 no dbTable for a subquery's alias");
  }

  // ---------- AC3: SELECT * in a CTE through the tab's cache; nothing while its source isn't known ----------
  {
    const t = tab();
    const got = await cols("WITH r AS (SELECT * FROM orders) SELECT r.|", t);
    ok(got === "id,customer_id,total", `AC3 r. gives orders' columns — ${got}`);
    ok(t.reads.join() === "orders", "AC3 its source read once, into the tab's cache");
    await cols("WITH r AS (SELECT * FROM orders) SELECT r.|", t);
    ok(t.reads.length === 1, "AC3 asked again: from the cache, no new read");
    ok(await cols("WITH r AS (SELECT o.*, c.name FROM orders o JOIN customers c ON c.id = o.customer_id) SELECT r.|", t) === "id,customer_id,total,name", "AC3 alias.* takes that source's columns");
    ok(await complete("WITH r AS (SELECT * FROM nowhere) SELECT r.|", t.columnsOf) === null, "AC3 a source not in the tree: no columns at all");
    ok(await complete("WITH r AS (SELECT * FROM orders) SELECT r.|", async () => undefined) === null, "AC3 the source's columns not read yet: no columns, none wrong");
    ok(await complete("WITH r AS (SELECT id, x.* FROM orders) SELECT r.|", t.columnsOf) === null, "AC3 a * of no source: no columns");
  }

  // ---------- AC4: a CTE over a table of the same name, in its statement ----------
  {
    const t = tab();
    ok(await cols("WITH orders AS (SELECT id FROM orders) SELECT orders.|", t) === "id", "AC4 the CTE named orders wins over the table: id only");
    ok(await cols("WITH customers AS (SELECT id FROM orders) SELECT c.| FROM customers c", t) === "id", "AC4 by its alias too: not the table's id, name");
    ok(await cols("WITH orders AS (SELECT * FROM orders WHERE total > 0) SELECT orders.|", t) === "id,customer_id,total", "AC4 in its own body the name is the table's");
    ok(await cols("SELECT orders.| FROM orders; WITH orders AS (SELECT id FROM orders) SELECT * FROM orders", t) === "id,customer_id,total", "AC4 in another statement the table is the table");
    ok(T.tablesIn("WITH recent AS (SELECT id FROM orders) SELECT * FROM recent").join() === "orders", "AC4 prefetch reads the CTE's tables, not the CTE");
  }

  // ---------- AC5: a CTE over the one before it ----------
  {
    const t = tab();
    ok(await cols("WITH a AS (SELECT id, total FROM orders), b AS (SELECT * FROM a WHERE total > 10) SELECT b.|", t) === "id,total", "AC5 b = SELECT * FROM a: a's columns");
    ok(await cols("WITH a AS (SELECT id, total FROM orders), b AS (SELECT a.id AS order_id FROM a) SELECT b.|", t) === "order_id", "AC5 a column of a renamed in b");
    ok(await cols("WITH a AS (SELECT * FROM orders), b AS (SELECT * FROM a), c AS (SELECT b.* FROM b) SELECT c.|", t) === "id,customer_id,total", "AC5 three deep, * all the way down to the table");
    ok(!t.reads.some((n) => ["a", "b", "c"].includes(n)), "AC5 no dbTable for a CTE");
  }
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} check(s) failed` : "all checks passed");
process.exit(failed ? 1 : 0);
