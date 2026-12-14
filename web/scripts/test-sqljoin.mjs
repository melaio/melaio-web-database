// US-P113.2.1: join conditions from foreign keys (joinSource in src/lib/sqltables.ts) on one fixture, the same in the desktop
// (melaio-one/frontend) and web (melaio-db-server/web) scripts: the FK pair's condition, inserted as is (AC1); only the FK pairs
// of three tables (AC2); none without an FK, the columns still there (AC3); aliases, else table names (AC4); none with the
// Join suggestions setting off (AC5); the same options on both (AC6: EXPECTED and the hash it prints are the same in both).
// Run from web/: npm run test:sqljoin  (exit 1 on a failed check)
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
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const text = (p) => readFileSync(new URL(p, import.meta.url), "utf8");

// ---------- The fixture: the same in the desktop and web scripts ----------
const TABLES = {
  customers: { columns: ["id", "name"], fks: [] },
  orders: { columns: ["id", "customer_id", "total"], fks: [{ name: "orders_customer_fk", columns: ["customer_id"], refTable: "customers", refColumns: ["id"] }] },
  order_items: { columns: ["id", "order_id", "product"], fks: [{ name: "items_order_fk", columns: ["order_id"], refTable: "orders", refColumns: ["id"] }] },
  products: { columns: ["id", "sku"], fks: [] },
  employees: { columns: ["id", "manager_id"], fks: [{ name: "emp_manager_fk", columns: ["manager_id"], refSchema: "public", refTable: "employees", refColumns: ["id"] }] },
};
const tree = [{ name: "public", current: true, objects: Object.keys(TABLES).map((name) => ({ name, kind: "table" })) }];
/** A fake api.dbTable over the fixture. */
const read = async (schema, name) => {
  await sleep(2);
  const t = TABLES[name];
  return { schema, name, kind: "table", columns: t.columns.map((c) => ({ name: c, type: c === "id" ? "integer" : "text" })), indexes: [], foreignKeys: t.fks, ddl: "" };
};
/** The join options the fixture gives (AC6 compares them): the same in both scripts. */
const EXPECTED = {
  ac1: ["o.customer_id = c.id"],
  ac2: ["i.order_id = o.id"],
  ac4: [["orders.customer_id = customers.id"], ["o.customer_id = customers.id"], ["public.orders.customer_id = public.customers.id"], ["e.manager_id = m.id", "m.manager_id = e.id"]],
};

try {
  const T = await vite.ssrLoadModule("/src/lib/sqltables.ts");
  const { EditorState } = await import("@codemirror/state");
  const { CompletionContext } = await import("@codemirror/autocomplete");
  const reader = T.tableReader(new Map(), tree, "public", read);
  let joinOn = true;
  const join = T.joinSource(() => reader.foreignKeysOf, () => joinOn);
  const cols = T.columnSource(() => reader.columnsOf);
  /** Runs a completion source on sql, | marking the caret. */
  const complete = async (src, sql, explicit = false) => {
    const pos = sql.indexOf("|"), doc = sql.replace("|", "");
    const state = EditorState.create({ doc, selection: { anchor: pos } });
    return { res: await src(new CompletionContext(state, pos, explicit)), state, pos };
  };
  const labels = (r) => (r?.options ?? []).map((o) => o.label);
  /** Picks the option labelled label as the completion menu does; the text after it. */
  const pick = ({ res, state, pos }, label) => {
    const o = res.options.find((x) => x.label === label);
    const view = { state, dispatch(tr) { this.state = tr.state; } };
    o.apply(view, o, res.from, pos);
    return view.state.doc.toString();
  };
  const got = {};

  // ---------- AC1: the FK pair's condition, inserted as is ----------
  {
    const at = await complete(join, "SELECT * FROM orders o JOIN customers c ON |");
    got.ac1 = labels(at.res);
    const o = at.res?.options.find((x) => x.label === "o.customer_id = c.id");
    ok(!!o, `AC1 JOIN customers c ON offers o.customer_id = c.id — ${got.ac1.join(" | ")}`);
    ok(o?.detail === "orders.customer_id → customers.id", "AC1 the option names its foreign key: orders.customer_id → customers.id");
    ok(!!o && pick(at, o.label) === "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id", "AC1 picking it inserts exactly o.customer_id = c.id");
    const typed = await complete(join, "SELECT * FROM orders o JOIN customers c ON o.cu|");
    ok(typed.res?.from === typed.pos - 4 && pick(typed, "o.customer_id = c.id") === "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id", "AC1 what is typed of the condition is replaced, not doubled");
    const where = await complete(join, "SELECT * FROM orders o JOIN customers c ON true WHERE |");
    ok(labels(where.res).includes("o.customer_id = c.id"), "AC1 after WHERE too");
    const before = await complete(join, "SELECT | FROM orders o JOIN customers c ON true", true);
    const single = await complete(join, "SELECT * FROM orders o WHERE |", true);
    ok(before.res === null && single.res === null, "AC1 nothing elsewhere than after ON / WHERE, nor with a single table");
  }

  // ---------- AC2: three tables, two FK pairs ----------
  {
    const at = await complete(join, "SELECT * FROM customers c JOIN orders o ON o.customer_id = c.id JOIN order_items i ON |");
    got.ac2 = labels(at.res).sort();
    ok(got.ac2.join() === EXPECTED.ac2.join(), `AC2 after JOIN order_items i ON: only the condition of the table it joins — ${got.ac2.join(" | ")}`);
    ok(!got.ac2.some((l) => /\bc\./.test(l) && /\bi\./.test(l)), "AC2 none for customers–order_items (no foreign key between them)");
    const where = labels((await complete(join, "SELECT * FROM customers c JOIN orders o ON true JOIN order_items i ON true WHERE |")).res).sort();
    ok(where.join(" | ") === "i.order_id = o.id | o.customer_id = c.id", `AC2 after WHERE: three tables, two FK pairs, exactly two join options — ${where.join(" | ")}`);
    const mid = labels((await complete(join, "SELECT * FROM customers c JOIN orders o ON | JOIN order_items i ON true")).res);
    ok(mid.join() === "o.customer_id = c.id", `AC2 the ON of a JOIN in the middle: the pair of the table it joins — ${mid.join(" | ")}`);
  }

  // ---------- AC3: no FK, no join option; the columns still come ----------
  {
    const at = await complete(join, "SELECT * FROM customers c JOIN products p ON |", true);
    ok(at.res === null, "AC3 two tables without a foreign key: no join option");
    const all = labels((await complete(cols, "SELECT * FROM customers c JOIN products p ON s|")).res);
    ok(["id", "name", "sku"].every((n) => all.includes(n)), `AC3 both tables' columns are still suggested: ${all.join(",")}`);
    const dot = labels((await complete(cols, "SELECT * FROM customers c JOIN products p ON p.|")).res);
    ok(dot.join() === "id,sku", "AC3 after p. the products columns");
  }

  // ---------- AC4: the alias, else the table's name ----------
  {
    const sqls = ["SELECT * FROM orders JOIN customers ON |", "SELECT * FROM orders AS o JOIN customers ON |", "SELECT * FROM public.orders JOIN public.customers ON |", "SELECT * FROM employees e JOIN employees m ON |"];
    got.ac4 = [];
    for (const s of sqls) got.ac4.push(labels((await complete(join, s)).res).sort());
    ok(got.ac4[0].join() === "orders.customer_id = customers.id", "AC4 no alias: the table names — orders.customer_id = customers.id");
    ok(got.ac4[1].join() === "o.customer_id = customers.id", "AC4 the alias where the statement gives one, the name where it doesn't — o.customer_id = customers.id");
    ok(got.ac4[2].join() === "public.orders.customer_id = public.customers.id", "AC4 schema.table as written");
    ok(got.ac4[3].join(" | ") === "e.manager_id = m.id | m.manager_id = e.id", "AC4 a self-join: each alias on its side");
  }

  // ---------- AC5: Join suggestions off ----------
  {
    joinOn = false;
    const off = await complete(join, "SELECT * FROM orders o JOIN customers c ON |", true);
    const offCols = await complete(cols, "SELECT * FROM orders o JOIN customers c ON c.|");
    joinOn = true;
    const on = await complete(join, "SELECT * FROM orders o JOIN customers c ON |");
    ok(off.res === null && labels(offCols.res).join() === "id,name", "AC5 Join suggestions off: no join option (the columns still come)");
    ok(labels(on.res).includes("o.customer_id = c.id"), "AC5 on again: the join option is back");
    const db = text("../src/store/db.ts"), disp = text("../src/components/DisplaySettings.tsx"), page = text("../src/screens/Database.tsx");
    ok(db.includes("sqlJoin?: boolean") && db.includes("setSqlJoin: (on) => set({ config: { ...get().config, sqlJoin: on ? undefined : false } })") && db.includes("config: s.config"), "AC5 the setting is kept with the Database config in localStorage, on by default");
    ok(disp.includes("Join suggestions") && disp.includes("setSqlJoin(join)"), "AC5 Display settings turns it on and off");
    ok(page.includes("useDB((s) => s.config.sqlJoin !== false)") && page.includes("joinHints={joinHints}") && text("../src/components/SqlEditor.tsx").includes("joinSource(() => fks.current, () => join.current"), "AC5 Database.tsx hands the setting to the editor, which gives it to joinSource");
  }

  // ---------- AC6: the same options on desktop and web ----------
  {
    const json = JSON.stringify(got), hash = createHash("sha256").update(json).digest("hex").slice(0, 12);
    ok(json === JSON.stringify(EXPECTED), `AC6 the fixture's join options are EXPECTED, the same in the desktop and web scripts — sha256 ${hash}`);
  }
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} check(s) failed` : "all checks passed");
process.exit(failed ? 1 : 0);
