// US-P113.2.2: whole JOIN clauses from foreign keys (joinSource / joinClauses in src/lib/sqltables.ts) on one fixture, the same in
// the desktop (melaio-one/frontend) and web (melaio-db-server/web) scripts: right after JOIN the clause, inserted whole (AC1); a new
// alias (c, c2, …) and no table the statement names already (AC2); three FKs, three options, none twice (AC3); no FK, no clause and
// the dialect's table names as before (AC4); the same options on both (AC5: EXPECTED and the hash it prints are the same in both).
// Run from web/: npm run test:sqljoinclause  (exit 1 on a failed check)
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
const fk = (column, refTable) => ({ name: `orders_${column}_fk`, columns: [column], refTable, refColumns: ["id"] });
const TABLES = {
  customers: { columns: ["id", "name"], fks: [] },
  stores: { columns: ["id", "city"], fks: [] },
  carriers: { columns: ["id", "name"], fks: [] },
  orders: { columns: ["id", "customer_id", "store_id", "carrier_id", "total"], fks: [fk("customer_id", "customers"), fk("store_id", "stores"), fk("carrier_id", "carriers")] },
  products: { columns: ["id", "sku"], fks: [] },
};
const tree = [{ name: "public", current: true, objects: Object.keys(TABLES).map((name) => ({ name, kind: "table" })) }];
/** A fake api.dbTable over the fixture. */
const read = async (schema, name) => {
  await sleep(2);
  const t = TABLES[name];
  return { schema, name, kind: "table", columns: t.columns.map((c) => ({ name: c, type: c === "id" ? "integer" : "text" })), indexes: [], foreignKeys: t.fks, ddl: "" };
};
/** The editor's schema for the dialect's completion: table → columns. */
const schema = Object.fromEntries(Object.entries(TABLES).map(([n, t]) => [n, t.columns]));
const CUSTOMERS = "JOIN customers c ON o.customer_id = c.id";
/** The clause options the fixture gives (AC5 compares them): the same in both scripts. */
const EXPECTED = {
  ac1: ["JOIN carriers c ON o.carrier_id = c.id", CUSTOMERS, "JOIN stores s ON o.store_id = s.id"],
  ac2: [
    ["JOIN carriers c2 ON o.carrier_id = c2.id", "JOIN stores s ON o.store_id = s.id"],
    ["JOIN carriers c2 ON c.carrier_id = c2.id", "JOIN customers c2 ON c.customer_id = c2.id", "JOIN stores s ON c.store_id = s.id"],
    ["JOIN carriers c3 ON o.carrier_id = c3.id"],
  ],
  ac3: ["carriers", "customers", "stores"],
};

try {
  const T = await vite.ssrLoadModule("/src/lib/sqltables.ts");
  const { EditorState } = await import("@codemirror/state");
  const { CompletionContext } = await import("@codemirror/autocomplete");
  const { sql, PostgreSQL } = await import("@codemirror/lang-sql");
  const reader = T.tableReader(new Map(), tree, "public", read);
  let joinOn = true;
  const join = T.joinSource(() => reader.foreignKeysOf, () => joinOn);
  /** Runs a completion source on text, | marking the caret. */
  const complete = async (src, s, explicit = false) => {
    const pos = s.indexOf("|"), doc = s.replace("|", "");
    const state = EditorState.create({ doc, selection: { anchor: pos } });
    return { res: await src(new CompletionContext(state, pos, explicit)), state, pos };
  };
  /** Every completion the editor's SQL language gives at the caret (the dialect's keywords and tables, and joinSource), as labels. */
  const editorLabels = async (s) => {
    const pos = s.indexOf("|"), doc = s.replace("|", "");
    const state = EditorState.create({ doc, selection: { anchor: pos }, extensions: [sql({ dialect: PostgreSQL, schema, upperCaseKeywords: true }), PostgreSQL.language.data.of({ autocomplete: join })] });
    const cx = new CompletionContext(state, pos, false);
    const srcs = state.languageDataAt("autocomplete", pos).filter((f) => typeof f === "function");
    const results = await Promise.all(srcs.map((f) => f(cx)));
    return results.filter(Boolean).flatMap((r) => r.options.map((o) => o.label));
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

  // ---------- AC1: right after JOIN, the whole clause; picking it inserts it ----------
  {
    const at = await complete(join, "SELECT * FROM orders o JOIN |");
    got.ac1 = labels(at.res).sort();
    const o = at.res?.options.find((x) => x.label === CUSTOMERS);
    ok(!!o, `AC1 FROM orders o JOIN offers ${CUSTOMERS} — ${got.ac1.join(" | ")}`);
    ok(o?.detail === "orders.customer_id → customers.id", "AC1 the option names its foreign key: orders.customer_id → customers.id");
    ok(!!o && pick(at, CUSTOMERS) === `SELECT * FROM orders o ${CUSTOMERS}`, "AC1 picking it inserts the whole clause");
    const typed = await complete(join, "SELECT * FROM orders o JOIN cu|");
    ok(labels(typed.res).join() === CUSTOMERS && pick(typed, CUSTOMERS) === `SELECT * FROM orders o ${CUSTOMERS}`, "AC1 what is typed of the table narrows the options and is replaced, not doubled");
    const left = await complete(join, "SELECT * FROM orders o LEFT JOIN |");
    ok(pick(left, CUSTOMERS) === `SELECT * FROM orders o LEFT ${CUSTOMERS}`, "AC1 LEFT JOIN keeps its LEFT");
    const mid = await complete(join, "SELECT * FROM orders o JOIN | WHERE o.total > 0");
    ok(pick(mid, CUSTOMERS) === `SELECT * FROM orders o ${CUSTOMERS} WHERE o.total > 0`, "AC1 with text after the caret: the clause goes in before it");
    const lower = await complete(join, "select * from orders o join |");
    ok(labels(lower.res).includes(CUSTOMERS), "AC1 a lower-case join too");
    const qual = await complete(join, "SELECT * FROM public.orders o JOIN |");
    ok(labels(qual.res).includes("JOIN public.customers c ON o.customer_id = c.id"), "AC1 schema.table where the source is written so");
    const cond = await complete(join, "SELECT * FROM orders o JOIN customers c ON |");
    ok(labels(cond.res).includes("o.customer_id = c.id"), "AC1 after ON the condition still comes (US-P113.2.1)");
    ok(text("../src/components/SqlEditor.tsx").includes("joinSource(() => fks.current, () => join.current, sqlStatementAt"), "AC1 the editor's SQL completion uses joinSource");
  }

  // ---------- AC2: a new alias (c, c2, …); no table the statement names already ----------
  {
    const sqls = [
      "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id JOIN |",
      "SELECT * FROM orders c JOIN |",
      "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id JOIN stores c2 ON o.store_id = c2.id JOIN |",
    ];
    got.ac2 = [];
    for (const s of sqls) got.ac2.push(labels((await complete(join, s)).res).sort());
    ok(got.ac2[0].join(" | ") === EXPECTED.ac2[0].join(" | "), `AC2 c taken: carriers gets c2; customers (in the statement) isn't offered — ${got.ac2[0].join(" | ")}`);
    ok(got.ac2[1].join(" | ") === EXPECTED.ac2[1].join(" | "), `AC2 orders aliased c: c2 for the new tables — ${got.ac2[1].join(" | ")}`);
    ok(got.ac2[2].join(" | ") === EXPECTED.ac2[2].join(" | "), `AC2 c and c2 taken: c3; stores and customers not offered — ${got.ac2[2].join(" | ")}`);
    const self = await complete(join, "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id JOIN stores s ON o.store_id = s.id JOIN carriers x ON o.carrier_id = x.id JOIN |", true);
    ok(self.res === null, "AC2 every target already in the statement: no clause");
  }

  // ---------- AC3: three FKs from orders, three options, one target each, none twice ----------
  {
    const at = await complete(join, "SELECT * FROM orders o JOIN |", true);
    const l = labels(at.res);
    got.ac3 = l.map((x) => x.split(" ")[1]).sort();
    ok(l.length === 3 && new Set(l).size === 3, `AC3 three options, no duplicate — ${l.join(" | ")}`);
    ok(new Set(got.ac3).size === 3 && got.ac3.join() === EXPECTED.ac3.join(), `AC3 one target table each: ${got.ac3.join(", ")}`);
  }

  // ---------- AC4: no FK, no clause; JOIN still gives the table names ----------
  {
    const none = await complete(join, "SELECT * FROM products p JOIN |", true);
    const typed = await complete(join, "SELECT * FROM products p JOIN pr|");
    ok(none.res === null && typed.res === null, "AC4 products (no foreign key): joinSource gives nothing");
    const all = await editorLabels("SELECT * FROM products p JOIN pr|");
    ok(all.includes("products") && all.includes("customers") && !all.some((x) => x.startsWith("JOIN ")), `AC4 the dialect's table names come as before, no clause — ${all.filter((x) => x in TABLES).join(",")}`);
    const withFk = await editorLabels("SELECT * FROM orders o JOIN cu|");
    ok(withFk.includes("customers") && withFk.includes(CUSTOMERS), "AC4 with a foreign key the table names still come beside the clause");
    joinOn = false;
    const off = await complete(join, "SELECT * FROM orders o JOIN |", true);
    joinOn = true;
    ok(off.res === null, "AC4 Join suggestions off: no clause (NFR-P113.2)");
  }

  // ---------- AC5: the same options on desktop and web ----------
  {
    const json = JSON.stringify(got), hash = createHash("sha256").update(json).digest("hex").slice(0, 12);
    ok(json === JSON.stringify(EXPECTED), `AC5 the fixture's clause options are EXPECTED, the same in the desktop and web scripts — sha256 ${hash}`);
  }
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} check(s) failed` : "all checks passed");
process.exit(failed ? 1 : 0);
