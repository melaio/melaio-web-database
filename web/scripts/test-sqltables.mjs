// US-P113.1.1: the query tab's TableInfo cache (src/lib/sqltables.ts) with a fake api.dbTable that counts its calls —
// read once per tab (AC1), columns and foreign keys from the same entry (AC2), the tables a text names prefetched once it
// has stood still 200 ms (AC3), dropped when the connection, database or tree changes (AC4), a table not in the tree left
// out without spoiling the others (AC5).
// Run from web/: npm run test:sqltables  (exit 1 on a failed check)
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
const tree = [
  { name: "public", current: true, objects: ["users", "orders", "items", "broken"].map((name) => ({ name, kind: "table" })) },
  { name: "shop", objects: ["products", "users"].map((name) => ({ name, kind: "table" })) },
];
const FK = { name: "orders_user_fk", columns: ["user_id"], refTable: "users", refColumns: ["id"] };
/** A fake api.dbTable: records each call ("schema.name"); "broken" fails. */
const fakeApi = () => {
  const calls = [];
  return {
    calls,
    read: async (schema, name) => {
      calls.push(`${schema}.${name}`);
      await sleep(5);
      if (name === "broken") throw new Error("permission denied");
      return { schema, name, kind: "table", columns: [{ name: "id", type: "integer" }, { name: `${name}_name`, type: "text" }], indexes: [], foreignKeys: name === "orders" ? [FK] : [], ddl: "" };
    },
  };
};
try {
  const T = await vite.ssrLoadModule("/src/lib/sqltables.ts");
  const src = readFileSync(new URL("../src/screens/Database.tsx", import.meta.url), "utf8");
  // A new reader per call: what each render of the tab makes, over the same tab cache.
  const reader = (cache, api) => T.tableReader(cache, tree, "public", api.read);

  // ---------- AC1: read once per tab ----------
  {
    const api = fakeApi(), cache = new Map();
    const first = await reader(cache, api).columnsOf("users", 600);
    const second = await reader(cache, api).columnsOf("Users", 600);
    const third = await reader(cache, api).columnsOf("public.users", 120);
    ok(first?.map((c) => c.name).join() === "id,users_name", "AC1 the first suggestion reads the table's columns");
    ok(second?.length === 2 && third?.length === 2 && api.calls.length === 1, `AC1 later suggestions in the tab come from the cache — dbTable called ${api.calls.length} time(s)`);
    const api2 = fakeApi(), c2 = new Map(), r = reader(c2, api2);
    await Promise.all([r.columnsOf("orders", 600), r.columnsOf("orders", 600)]);
    ok(api2.calls.length === 1, "AC1 two suggestions at once share one read");
    await r.columnsOf("shop.users", 600);
    ok(api2.calls.join() === "public.orders,shop.users", "AC1 schema.table is cached apart from the same name in another schema");
  }

  // ---------- AC2: columns and foreignKeys in the same entry ----------
  {
    const api = fakeApi(), cache = new Map(), r = reader(cache, api);
    await r.columnsOf("orders", 600);
    const fks = await r.foreignKeysOf("orders");
    ok(fks?.length === 1 && fks[0].refTable === "users" && api.calls.length === 1, `AC2 a cached table's foreign keys come without a call — dbTable called ${api.calls.length} time(s)`);
    const entry = await cache.get("public.orders");
    ok(entry?.columns?.length === 2 && entry?.foreignKeys?.length === 1, "AC2 the tab's cache holds the TableInfo: columns and foreignKeys");
    await r.foreignKeysOf("users");
    const cols = await r.columnsOf("users", 600);
    ok(cols?.length === 2 && api.calls.length === 2, "AC2 foreign keys first, columns after: still one read for the table");
    ok((await r.foreignKeysOf("users"))?.length === 0, "AC2 a table without foreign keys gives []");
  }

  // ---------- AC3: prefetch once the text stands still 200 ms ----------
  {
    ok(T.PREFETCH_DELAY_MS === 200, "AC3 the prefetch waits 200 ms");
    const refs = T.refsOf("SELECT * FROM users u JOIN shop.products AS p ON true");
    ok(refs.get("u") === "users" && refs.get("p") === "shop.products", "AC3 refsOf (moved to lib) still maps aliases to their tables");
    const api = fakeApi(), cache = new Map(), r = reader(cache, api);
    const typing = r.prefetchLater("SELECT * FROM broken");
    await sleep(100);
    typing(); // the text changed within 200 ms: the effect's cleanup
    const stop = r.prefetchLater("SELECT u.id FROM users u JOIN orders o ON o.user_id = u.id;\nSELECT * FROM shop.products p WHERE p.id IN (SELECT id FROM items)");
    await sleep(150);
    ok(api.calls.length === 0, "AC3 nothing is read before the text has stood still 200 ms (and the cancelled one never is)");
    await sleep(120);
    const got = [...api.calls].sort().join();
    ok(got === "public.items,public.orders,public.users,shop.products", `AC3 every table the text names is prefetched: ${got}`);
    await sleep(20);
    const n = api.calls.length;
    r.prefetch("SELECT * FROM users JOIN orders ON true");
    const now = await r.columnsOf("users", 0);
    ok(api.calls.length === n && now?.length === 2, "AC3 prefetched tables aren't read again, and a suggestion has them at once");
    stop();
    ok(/prefetchLater\(tab\.sql/.test(src) && /\}, \[tab\.sql, tree, curDb, tab\.conn, database, conn\?\.driver\]\);/.test(src), "AC3 Database.tsx prefetches when tab.sql changes; the effect's cleanup cancels a pending one");
  }

  // ---------- AC4: connection, database or tree changes drop the cache ----------
  {
    const api = fakeApi(), cache = new Map();
    await reader(cache, api).columnsOf("users", 600);
    cache.clear(); // Database.tsx: tree, tab.conn or database changed
    const again = await T.tableReader(cache, structuredClone(tree), "public", api.read).columnsOf("users", 600);
    ok(again?.length === 2 && api.calls.length === 2, `AC4 after the cache is dropped the next suggestion calls dbTable again — ${api.calls.length} call(s)`);
    ok(/colCache\.current\.clear\(\); \}, \[tree, tab\.conn, database\]\);/.test(src), "AC4 Database.tsx clears the tab's cache when tree (read again after a DDL), tab.conn or database changes");
  }

  // ---------- AC5: a table not in the tree ----------
  {
    const api = fakeApi(), cache = new Map(), r = reader(cache, api);
    const [ghost, users] = await Promise.all([r.columnsOf("ghost", 600), r.columnsOf("users", 600)]);
    ok(ghost === undefined && users?.length === 2, "AC5 a table not in the tree gives undefined; the other table's columns still come");
    ok((await r.foreignKeysOf("ghost")) === undefined && (await r.info("nowhere.users")) === undefined && api.calls.length === 1, "AC5 no dbTable call for a table not in the tree");
    const [bad, orders] = await Promise.all([r.columnsOf("broken", 600), r.columnsOf("orders", 600)]);
    ok(bad === undefined && orders?.length === 2, "AC5 a table whose read fails gives undefined; the others still come");
    r.prefetch("WITH ghost AS (SELECT 1) SELECT * FROM ghost g JOIN items i ON true");
    await sleep(20);
    ok(api.calls.includes("public.items") && !api.calls.some((c) => c.includes("ghost")), "AC5 prefetch skips a name not in the tree and reads the rest");
  }
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} check(s) failed` : "all checks passed");
process.exit(failed ? 1 : 0);
