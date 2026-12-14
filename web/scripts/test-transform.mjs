// US-P5.3.1 (spec P5): the line a query result shows when a table's transform shaped it (src/lib/transform.ts) — the
// transform's table and version (AC1), "filtered X/Y" when its filter left rows out (AC2), why it wasn't applied (AC3),
// nothing for a result no transform ran on (AC4) — and the wiring in Database.tsx.
// Run from web/: npm run test:transform  (exit 1 on a failed check)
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
const note = (o) => ({ id: "t1", schema: "public", table: "orders", version: 2, applied: true, total: 5, kept: 5, errors: 0, ...o });

try {
  const T = await vite.ssrLoadModule("/src/lib/transform.ts");
  const all = T.transformLine(note({}));
  ok(all.includes("public.orders v2") && all.includes("applied") && !all.includes("filtered"), `AC1 the transform's table and version: ${all}`);
  const cut = T.transformLine(note({ total: 100, kept: 37 }));
  ok(cut.includes("filtered 37/100"), `AC2 the filter left rows out: ${cut}`);
  const bad = T.transformLine(note({ errors: 1, error: "filter: no such key: amount", total: 3, kept: 2 }));
  ok(bad.includes("filtered 2/3") && bad.includes("1 row failed: filter: no such key: amount"), `rows an expression failed on: ${bad}`);
  const skip = T.transformLine(note({ applied: false, skipped: "computed column \"total_vat\": undeclared reference to 'amount'", kept: 0 }));
  ok(skip.includes("not applied") && skip.includes("undeclared reference to 'amount'") && !skip.includes("filtered"), `AC3 not applied, and why: ${skip}`);
  ok(T.transformLine(undefined) === "", "AC4 no transform: no line");
  const db = text("../src/screens/Database.tsx");
  ok(db.includes('import { transformLine } from "../lib/transform"') && db.includes("{shown?.transform && <div") && db.includes("{transformLine(shown.transform)}"),
    "Database.tsx shows the line under the result a transform shaped, and only then");
  const types = text("../src/lib/types.ts");
  ok(/interface DBResult \{[^\n]*transform\?: DBTransformNote/.test(types), "DBResult carries the server's transform note");
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);
