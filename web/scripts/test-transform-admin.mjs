// US-P5.3.4 (spec P5): SCR-DBW-ADMIN-TRANSFORMS, the Transforms tab of Administration — its address and tab (AC1),
// the calls it makes to API-DB-TRANSFORM-LIST / SAVE / DELETE (AC1–AC3), the server's 400 shown as it is with the
// form kept (AC2), the confirm before a delete (AC3) and the not-a-security-layer line (AC4).
// Run from web/: npm run test:transform-admin  (exit 1 on a failed check)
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

// fetch, as the server answers it: the session, then what each call returns.
const calls = [];
globalThis.location = { pathname: "/admin/transforms", search: "", hash: "", replace() {} };
globalThis.fetch = async (url, init = {}) => {
  const method = init.method ?? "GET";
  calls.push({ url, method, body: init.body ? JSON.parse(init.body) : undefined, csrf: init.headers?.["X-CSRF-Token"] });
  const json = (status, body) => ({ ok: status < 400, status, json: async () => body, text: async () => JSON.stringify(body) });
  if (url === "/api/auth/me") return json(200, { csrfToken: "tok" });
  if (method === "GET" && url.startsWith("/api/db/transforms?")) return json(200, [{ id: "t1", connection: "c1", schema: "main", table: "orders", columns: [{ name: "total_vat", expr: "amount * 1.1" }], filter: "status != 'test'", version: 2, updatedBy: "u1", updatedAt: 1 }]);
  if (method === "POST" && url === "/api/db/transforms") {
    const b = JSON.parse(init.body);
    if (b.columns?.some((c) => c.expr.endsWith("*"))) return json(400, { error: "computed column \"x\": ERROR: <input>:1:9: Syntax error" });
    return json(200, { id: "t1", ...b, version: 3 });
  }
  if (method === "DELETE" && url === "/api/db/transforms/t1") return json(200, { ok: true });
  return json(404, { error: "no route" });
};

try {
  const R = await vite.ssrLoadModule("/src/lib/route.ts");
  const view = R.routeOf("/admin/transforms", "");
  ok(view.kind === "dbadmin" && view.tab === "transforms" && R.pathOf(view) === "/admin/transforms", "AC1 /admin/transforms opens the Transforms tab, and back");
  const index = text("../src/screens/DatabaseAdmin/index.tsx");
  ok(index.includes('{ id: "transforms", label: "Transforms" }') && index.includes('{tab === "transforms" ? <TransformsPanel /> : null}'), "AC1 Administration has a Transforms tab");

  const A = await vite.ssrLoadModule("/src/screens/DatabaseAdmin/api.ts");
  const list = await A.adminApi.transforms("c 1");
  const get = calls.find((c) => c.method === "GET" && c.url.startsWith("/api/db/transforms"));
  ok(get?.url === "/api/db/transforms?connection=c%201" && list[0].version === 2 && list[0].columns[0].name === "total_vat", "AC1 the list comes from API-DB-TRANSFORM-LIST with columns, filter and version");

  const T = await vite.ssrLoadModule("/src/screens/DatabaseAdmin/transforms.ts");
  ok(T.takesTransform("postgres") && T.takesTransform("clickhouse") && !T.takesTransform("mongodb") && !T.takesTransform("kafka"), "AC1 only SQL connections are offered");
  const draft = { schema: " main ", table: "orders ", columns: [{ name: " total_vat ", expr: "amount * 1.1" }, { name: "", expr: " " }], filter: "  " };
  const input = T.inputOf("c1", draft);
  ok(JSON.stringify(input) === JSON.stringify({ connection: "c1", schema: "main", table: "orders", columns: [{ name: "total_vat", expr: "amount * 1.1" }] }), `AC2 the form saves trimmed names, no blank rows, no blank filter: ${JSON.stringify(input)}`);
  const back = T.draftOf(list[0]);
  ok(back.id === "t1" && back.filter === "status != 'test'" && back.columns[0].expr === "amount * 1.1", "AC2 editing starts from the saved transform");
  const saved = await A.adminApi.saveTransform(T.inputOf("c1", { ...back, filter: "status == 'paid'" }));
  const post = calls.find((c) => c.method === "POST");
  ok(saved.version === 3 && post.csrf === "tok" && post.body.filter === "status == 'paid'" && post.body.table === "orders", "AC2 Save posts to API-DB-TRANSFORM-SAVE with the CSRF token");
  let err;
  try { await A.adminApi.saveTransform(T.inputOf("c1", { schema: "main", table: "orders", columns: [{ name: "x", expr: "amount *" }], filter: "" })); } catch (e) { err = e; }
  ok(err?.status === 400 && err.message.includes("<input>:1:9"), `AC2 a 400 comes back with the server's message and where: ${err?.message}`);
  const panel = text("../src/screens/DatabaseAdmin/TransformsPanel.tsx");
  ok(panel.includes("setSaveError(err instanceof Error ? err.message") && /catch \(err\) \{[^}]*setSaveError/.test(panel) && !/setSaveError\([^)]*\);\s*setDraft\(undefined\)/.test(panel),
    "AC2 the panel shows that message and keeps the form open");

  await A.adminApi.deleteTransform("t1");
  ok(calls.some((c) => c.method === "DELETE" && c.url === "/api/db/transforms/t1" && c.csrf === "tok"), "AC3 Delete calls API-DB-TRANSFORM-DELETE");
  ok(panel.includes("onClick={() => setDeleting(t)}") && panel.includes('role="dialog"') && panel.includes("await api.deleteTransform(deleting.id)"), "AC3 a delete is confirmed in a dialog first");

  ok(/not a security layer/.test(T.NOT_SECURITY) && /changing the SQL/.test(T.NOT_SECURITY), `AC4 the line says a transform is not a security layer: ${T.NOT_SECURITY}`);
  ok(panel.includes('<p className="dbadmin-notice" role="note">{NOT_SECURITY}</p>') && panel.indexOf("{NOT_SECURITY}") < panel.indexOf("{draft ? ("),
    "AC4 the screen always shows it, above the form and the list");
  ok(panel.includes('<Screen id="SCR-DBW-ADMIN-TRANSFORMS"') && text("../../AGENTS.md").includes("SCR-DBW-ADMIN-TRANSFORMS"), "the screen carries its ID, and AGENTS.md names it");
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);
