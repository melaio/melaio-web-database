// US-P113.5.2: "Expand * to columns" (starSource in src/lib/sqltables.ts) in a real CodeMirror state with the SQL language, the same in the
// desktop (melaio-one/frontend) and web (melaio-db-server/web) scripts: SELECT * FROM orders o offers it and picking it puts o.id,
// o.customer_id, … in the columns' order in place of * (AC1); several tables, each column qualified by its alias or table, none twice
// (AC2); never for count(*) or a * in an expression (AC3); not while a table has no metadata (AC4); the fixture's results are EXPECTED,
// the same in both scripts (AC5).
// Run from frontend/ (web/ in melaio-db-server): npm run test:sqlstar  (exit 1 on a failed check)
import { createHash } from "node:crypto";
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

const LABEL = "Expand * to columns";
/** The fixture (orders: id, customer_id, total; customers: id, name; nowhere: no metadata) and what each text gives: the text once the
 *  option is picked (| the caret), or null: no option. The same in the desktop and web scripts (AC5). */
const EXPECTED = {
  "SELECT *| FROM orders o": "SELECT o.id, o.customer_id, o.total FROM orders o",
  "SELECT * |FROM orders o": "SELECT o.id, o.customer_id, o.total FROM orders o",
  "select distinct *| from orders o where o.total > 0": "select distinct o.id, o.customer_id, o.total from orders o where o.total > 0",
  "SELECT *| FROM orders": "SELECT id, customer_id, total FROM orders",
  "SELECT *| FROM public.orders o": "SELECT o.id, o.customer_id, o.total FROM public.orders o",
  "WITH r AS (SELECT *| FROM orders) SELECT * FROM r": "WITH r AS (SELECT id, customer_id, total FROM orders) SELECT * FROM r",
  "WITH r AS (SELECT id, total FROM orders) SELECT *| FROM r": "WITH r AS (SELECT id, total FROM orders) SELECT id, total FROM r",
  "SELECT *| FROM orders o JOIN customers c ON c.id = o.customer_id": "SELECT o.id, o.customer_id, o.total, c.id, c.name FROM orders o JOIN customers c ON c.id = o.customer_id",
  "SELECT *| FROM orders JOIN customers ON customers.id = orders.customer_id": "SELECT orders.id, orders.customer_id, orders.total, customers.id, customers.name FROM orders JOIN customers ON customers.id = orders.customer_id",
  "SELECT *| FROM orders a JOIN orders b ON b.id = a.id": "SELECT a.id, a.customer_id, a.total, b.id, b.customer_id, b.total FROM orders a JOIN orders b ON b.id = a.id",
  "SELECT count(*|) FROM orders o": null,
  "SELECT id, *| FROM orders": null,
  "SELECT o.*| FROM orders o": null,
  "SELECT 2 *| 3 FROM orders": null,
  "SELECT '*|' FROM orders": null,
  "SELECT *|": null,
  "SELECT *| FROM nowhere": null,
  "SELECT *| FROM orders o JOIN nowhere n ON n.id = o.id": null,
};

try {
  const T = await vite.ssrLoadModule("/src/lib/sqltables.ts");
  const { EditorState } = await import("@codemirror/state");
  const { CompletionContext } = await import("@codemirror/autocomplete");
  const { sql, PostgreSQL } = await import("@codemirror/lang-sql");
  const COLS = { orders: ["id", "customer_id", "total"], customers: ["id", "name"] };
  /** The tab's columns: orders and customers known, any other table not (no metadata). */
  const known = async (t) => COLS[t.slice(t.lastIndexOf(".") + 1).toLowerCase()]?.map((name) => ({ name, type: "int" }));
  const complete = async (s, get = known, explicit = false) => {
    const pos = s.indexOf("|");
    const state = EditorState.create({ doc: s.replace("|", ""), selection: { anchor: pos }, extensions: [sql({ dialect: PostgreSQL })] });
    return { res: await T.starSource(() => get, at, '"')(new CompletionContext(state, pos, explicit)), state, pos };
  };
  /** The text once the option is picked as the completion menu does; null: no option. */
  const expand = async (s, get = known, explicit = false) => {
    const r = await complete(s, get, explicit);
    const o = r.res?.options.find((x) => x.label === LABEL);
    if (!o) return null;
    const view = { state: r.state, dispatch: (tr) => { view.state = tr.state; } };
    o.apply(view, o, r.res.from, r.pos);
    return view.state.doc.toString();
  };
  const got = {};
  for (const s of Object.keys(EXPECTED)) got[s] = await expand(s);
  const check = (s, what) => ok(got[s] === EXPECTED[s], `${what} — ${JSON.stringify(s)} → ${JSON.stringify(got[s])}`);

  // ---------- AC1: SELECT * FROM orders o: the option; picked, * becomes o.id, o.customer_id, … in order ----------
  {
    const r = await complete("SELECT *| FROM orders o");
    ok(r.res?.options.length === 1 && r.res.options[0].label === LABEL && !!r.res.options[0].detail?.startsWith("o.id, o.customer_id"), "AC1 one option, Expand * to columns, showing what it puts");
    check("SELECT *| FROM orders o", "AC1 picked: * becomes o.id, o.customer_id, o.total, in the columns' order");
    check("SELECT * |FROM orders o", "AC1 the caret a space past *: only * is replaced");
    check("select distinct *| from orders o where o.total > 0", "AC1 lower case, DISTINCT, a WHERE after");
    check("SELECT *| FROM orders", "AC1 one table without an alias: the bare names");
    check("SELECT *| FROM public.orders o", "AC1 schema.table");
    check("WITH r AS (SELECT *| FROM orders) SELECT * FROM r", "AC1 the * of a CTE's SELECT");
    check("WITH r AS (SELECT id, total FROM orders) SELECT *| FROM r", "AC1 * over a CTE: its columns (US-P113.5.1)");
    ok(await expand("SELECT *| FROM orders o", known, true) === EXPECTED["SELECT *| FROM orders o"], "AC1 asked for (Ctrl-Space) too");
    ok(text("../src/components/SqlEditor.tsx").includes("starSource(() => cols.current, sqlStatementAt"), "AC1 the editor's SQL completion uses starSource");
  }

  // ---------- AC2: several tables: each column qualified by its alias or table, none twice ----------
  for (const s of ["SELECT *| FROM orders o JOIN customers c ON c.id = o.customer_id", "SELECT *| FROM orders JOIN customers ON customers.id = orders.customer_id", "SELECT *| FROM orders a JOIN orders b ON b.id = a.id"]) {
    check(s, "AC2 each column qualified by its table's alias or name");
    const list = got[s]?.replace(/^SELECT /, "").split(" FROM ")[0].split(", ") ?? [];
    ok(list.length > 0 && list.every((c) => c.includes(".")) && new Set(list).size === list.length, `AC2 every column qualified, none twice — ${list.length} columns`);
  }

  // ---------- AC3: never for count(*) or a * in an expression ----------
  for (const s of ["SELECT count(*|) FROM orders o", "SELECT id, *| FROM orders", "SELECT o.*| FROM orders o", "SELECT 2 *| 3 FROM orders", "SELECT '*|' FROM orders", "SELECT *|"]) {
    check(s, "AC3 no option");
    ok((await complete(s, known, true)).res === null, `AC3 asked for: none either — ${JSON.stringify(s)}`);
  }

  // ---------- AC4: a table with no metadata: no option ----------
  {
    check("SELECT *| FROM nowhere", "AC4 a table with no metadata: no option");
    check("SELECT *| FROM orders o JOIN nowhere n ON n.id = o.id", "AC4 one of the tables without metadata: no option");
    ok(await expand("SELECT *| FROM orders o", async () => undefined) === null, "AC4 the columns not read yet: no option");
  }

  // ---------- AC5: the fixture's results are EXPECTED, the same in the desktop and web scripts ----------
  {
    const hash = createHash("sha256").update(JSON.stringify(got)).digest("hex").slice(0, 12);
    ok(JSON.stringify(got) === JSON.stringify(EXPECTED), `AC5 the fixture's results are EXPECTED, the same in the desktop and web scripts — sha256 ${hash}`);
  }
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} check(s) failed` : "all checks passed");
process.exit(failed ? 1 : 0);
