// The query tab's parameters (src/lib/sqlparams.ts): PostgreSQL's $1, $2…; SQL as TypeORM and MyBatis log it split from its values;
// values pasted at once (a list, [ … ], { … }, MyBatis' value(Type)) given to the parameters by name, number or order.
// Run from web/: npm run test:sqlparams  (exit 1 on a failed check)
import { createServer } from "vite";

const vite = await createServer({
  configFile: false, logLevel: "error", appType: "custom",
  optimizeDeps: { noDiscovery: true, include: [] },
  server: { middlewareMode: true, hmr: false, ws: false, watch: null },
});
let failed = 0;
const ok = (cond, what) => { console.log(cond ? "ok  " : "FAIL", what); if (!cond) failed++; };
const eq = (got, want, what) => {
  const g = JSON.stringify(got), w = JSON.stringify(want);
  ok(g === w, g === w ? what : `${what} — got ${g}, want ${w}`);
};
try {
  const P = await vite.ssrLoadModule("/src/lib/sqlparams.ts");
  /** sql with the pasted values written in, as the form would run it. */
  const run = (sql, pasted, driver) => {
    const hits = P.findParams(sql, driver);
    const keys = [...new Set(hits.map((h) => h.key))];
    return P.fillParams(sql, hits, P.pasteParams(pasted, keys, driver), driver);
  };

  // ---------- TypeORM on PostgreSQL ----------
  const t = P.splitLogged(`query: SELECT * FROM "user" WHERE "id" = $1 AND "name" = $2 -- PARAMETERS: [2,"juno"]`);
  eq(t, { sql: `SELECT * FROM "user" WHERE "id" = $1 AND "name" = $2`, values: `[2,"juno"]` }, "TypeORM log split from its values");
  eq(run(t.sql, t.values, "postgres"), `SELECT * FROM "user" WHERE "id" = 2 AND "name" = 'juno'`, "TypeORM values written in");
  eq(P.findParams("SELECT $1, $body$ $2 $body$, $10", "postgres").map((h) => h.key), ["$1", "$10"], "$n found, dollar-quoted text skipped");
  eq(P.findParams("SELECT $1", "mysql"), [], "$n only on PostgreSQL");

  // ---------- MyBatis on MySQL ----------
  const m = P.splitLogged("DEBUG ==>  Preparing: select * from users where id = ? and code = ? and note = ?\nDEBUG ==> Parameters: 9007199254740993(Long), 123(String), null\nDEBUG <==      Total: 1");
  eq(m, { sql: "select * from users where id = ? and code = ? and note = ?", values: "9007199254740993(Long), 123(String), null" }, "MyBatis log split from its values");
  eq(run(m.sql, m.values, "mysql"), "select * from users where id = 9007199254740993 and code = '123' and note = NULL", "MyBatis values: Long exact, String quoted, null");
  eq(run("select ? , ?", "O'Brien(String), 'a, b'", "mysql"), "select 'O''Brien' , 'a, b'", "a quote inside a value, a comma inside quotes");

  // ---------- pasted by name, in order, lists ----------
  eq(run("SELECT * FROM t WHERE id = :id AND tag IN (:tags)", `{id: 2, tags: ["a", "b"]}`, "postgres"), "SELECT * FROM t WHERE id = 2 AND tag IN ('a', 'b')", "an object by name, an array as a list");
  eq(run("SELECT :a, :b", "[1, true]", "postgres"), "SELECT 1, TRUE", "an array to names in order");
  eq(P.pasteParams("[1]", ["a", "b"]), { a: { v: "1" } }, "too few values: the rest left as they are");
  let threw = false;
  try { P.pasteParams("x(Long)", ["?1"]); } catch { threw = true; }
  ok(threw, "a Long that isn't a number fails");
  eq(P.splitLogged("SELECT 1"), { sql: "SELECT 1" }, "plain SQL unchanged");
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} check(s) failed` : "all checks passed");
process.exit(failed ? 1 : 0);
