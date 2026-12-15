// US-P7.1.2 (spec P7): Apply to grid in the JSON Playground of SCR-DBW-DB. jsonApply (src/lib/jsonApply.ts) runs as it is, and
// so do the modal's Apply button, its reasons and its footer; how Database.tsx wires them to the grid and its Save is checked
// on its source: there is no browser here. The 12 UPDATEs of the preview: TestPlanEditsOneUpdatePerRow (internal/dbc).
// Run from web/: npm run test:json-apply  (exit 1 on a failed check)
import { readFileSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

const STUBS = {
  parts: `import { createElement, Fragment } from "react";
    export const Dialog = (p) => { globalThis.__dialog = p; return createElement(Fragment, null, p.title, p.sub, p.children, p.foot); };`,
  shell: "export const useApp = { getState: () => ({ confirm: async () => false }) };",
};
const vite = await createServer({
  configFile: false, logLevel: "error", appType: "custom",
  optimizeDeps: { noDiscovery: true, include: [] },
  server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  plugins: [{
    name: "stubs", enforce: "pre",
    resolveId: (id, from) => (from?.endsWith("/JsonPlayground.tsx") && id.split("/").pop() in STUBS ? "\0stub-" + id.split("/").pop() : undefined),
    load: (id) => (id.startsWith("\0stub-") ? STUBS[id.slice(6)] : undefined),
  }],
});
let failed = 0;
const ok = (cond, what) => { console.log(cond ? "ok  " : "FAIL", what); if (!cond) failed++; };
const text = (p) => readFileSync(new URL(p, import.meta.url), "utf8");
const part = (src, from, to) => { const i = src.indexOf(from), j = src.indexOf(to, i + from.length); return i < 0 || j < 0 ? "" : src.slice(i, j); };
const eq = (a, b) => JSON.stringify(a) === JSON.stringify(b);

try {
  const A = await vite.ssrLoadModule("/src/lib/jsonApply.ts");
  const S = await vite.ssrLoadModule("/src/lib/share.ts");
  const P = await vite.ssrLoadModule("/src/components/JsonPlayground.tsx");
  const html = (c, props) => renderToStaticMarkup(createElement(c, props));
  const columns = [{ name: "id", type: "int8" }, { name: "status", type: "text" }, { name: "note", type: "text" }, { name: "meta", type: "jsonb" }, { name: "pic", type: "bytea" }, { name: "email", type: "text" }];
  const META = '{"a": 1,  "b": [1, 2]}';
  const row = (i) => [i, "new", "n" + i, META, "\\x00", `u${i}@secret.io`];
  const t = { columns, rows: Array.from({ length: 200 }, (_, i) => row(i + 1)), keys: ["id"], hidden: ["email"], locked: ["pic"] };
  const result = { statement: "-- table", columns, rows: t.rows, query: true, affected: -1, ms: 1 };
  /** The rows as the editor gets them, as a copy to change. */
  const loaded = () => structuredClone(P.resultJSON(result, t.rows.map((_, i) => i), columns.map((c) => c.name === "email")).rows);
  const run = (json, table = t) => A.jsonApply(table, { json });
  /** Locked, with a reason that has every one of the words; the button can't be clicked and the modal shows the reason. */
  const locked = (c, ...words) => c.errors.length > 0 && !c.changed && eq(c.edits, {}) && words.every((w) => c.errors.join("\n").includes(w))
    && /disabled=""/.test(html(P.ApplyButton, { check: c, onClick() {} })) && html(P.ApplyErrors, { check: c }).includes("Apply to grid is locked");
  const db = text("../src/screens/Database.tsx"), src = text("../src/components/JsonPlayground.tsx");
  const table = part(db, "function TableData(", "\nfunction Pager("), query = part(db, "function ResultGrid(", "\nfunction ShellOutput(");

  // AC1
  const twelve = loaded();
  for (let i = 0; i < 12; i++) twelve[i * 3].status = "paid";
  const got = [], did = [];
  const c12 = A.applyDraft(t, { json: twelve }, (e) => { got.push(e); did.push("apply"); }, () => did.push("close"));
  ok(c12.changed === 12 && eq(did, ["apply", "close"]), "AC1 12 rows changed: the grid gets them, then the modal closes");
  ok(Object.keys(got[0]).length === 12 && Object.entries(got[0]).every(([i, v]) => i % 3 === 0 && eq(v, { status: "paid" })), "AC1 12 rows are pending");
  ok(!/disabled=""/.test(html(P.ApplyButton, { check: c12, onClick() {} })) && html(P.ApplyButton, { check: c12, onClick() {} }).includes("12 rows changed"), "AC1 the button can be clicked and says 12 rows");
  ok(table.includes("onApply={setEdits}") && table.includes("const dirty = Object.keys(edits).length + deleted.length + added.length;") && table.includes('{dirty} pending change{dirty === 1 ? "" : "s"}'), "AC1 they go to the grid's edits, which its footer counts as pending changes");
  ok(src.includes("applyDraft(table, e.get(), onApply, onClose)"), "AC1 the modal's button runs applyDraft on what the editor holds");
  ok(!/ipc|fetch\(|wails/.test(text("../src/lib/jsonApply.ts") + src), "AC1 neither the modal nor jsonApply can send anything to the server");

  // AC2
  const save = part(table, "const save = async () => {", "const discard =");
  ok(/Object\.entries\(edits\)\.filter\(.*\)\.map\(\(\[i, values\]\) => \(\{ op: "update" as const, key: keyOf\(\+i\), values, old: oldOf\(\+i\) \}\)\)/.test(save), "AC2 Save makes one update per pending row, with only its changed cells");
  ok(save.indexOf("api.dbPlanEdits(") > 0 && save.indexOf("api.dbPlanEdits(") < save.indexOf(".confirm(") && save.indexOf("if (!ok) return;") < save.indexOf("api.dbApply("), "AC2 Save shows the statements first, and writes only after a yes");

  // AC3
  const five = loaded().filter((r) => r.id > 195);
  ok(five.length === 5 && run(five).changed === 0 && !run(five).errors.length, "AC3 5 of 200 rows left by a filter: nothing changes by itself");
  five.forEach((r) => { r.status = "void"; });
  const c5 = run(five.reverse());
  ok(eq(Object.keys(c5.edits), ["195", "196", "197", "198", "199"]) && eq(Object.keys(c5), ["edits", "changed", "errors"]), "AC3 only those 5 rows change, whatever their order; nothing says to delete the others");

  // AC4
  ok(eq(run([{ id: 1, status: "paid" }]).edits, { 0: { status: "paid" } }), "AC4 columns an object leaves out keep their values");
  ok(eq(run([{ id: 1, note: null }]).edits, { 0: { note: null } }), "AC4 a null is a change to NULL, not a column left out");

  // AC5
  ok(locked(run([{ id: 1, status: "x" }, { id: 900 }, { id: 901 }]), "2 rows", "isn't on this page"), "AC5 keys not on the page: 2 rows and why");
  ok(locked(run([{ id: 1, status: "x" }, { id: 1, status: "y" }]), "2 rows", "more than once"), "AC5 the same key twice: 2 rows and why");
  ok(locked(run([{ status: "x" }]), "1 row:", "no key column id"), "AC5 no key column: 1 row and why");
  ok(locked(run([{ status: "x" }], { ...t, columns: columns.slice(1), rows: t.rows.map((r) => r.slice(1)) }), "id isn't shown"), "AC5 the key column is hidden in the grid: says to show it");
  const two = { ...t, columns: [{ name: "a", type: "int" }, { name: "b", type: "int8" }, { name: "v", type: "text" }], rows: [[1, "9007199254740993", "x"], [1, "9007199254740995", "x"]], keys: ["a", "b"], hidden: [], locked: [] };
  ok(eq(run([{ a: 1, b: "9007199254740995", v: "y" }], two).edits, { 1: { v: "y" } }), "AC5 a key of two columns, one a big integer, finds its row");

  // AC6
  ok(locked(run([{ id: 1, state: "x" }]), "state"), "AC6 an unknown column is named");
  ok(locked(run([{ id: 1, email: "new@x.io" }]), "email", "blurred"), "AC6 a blurred column changed is named");
  ok(!JSON.stringify(run([{ id: 1, email: "new@x.io" }])).includes("secret.io"), "AC6 the reason doesn't show the blurred value");
  ok(locked(run([{ id: 1, pic: "\\x01" }]), "pic", "can't be edited"), "AC6 a column the grid doesn't edit is named");
  ok(run(loaded()).changed === 0 && !run(loaded()).errors.length, "AC6 those columns left as they are don't lock it");
  ok(/locked: shown\.filter\(\(c\) => !canEdit\(c\)/.test(table), "AC6 locked is what the grid itself doesn't edit");

  // AC7
  ok(eq(run([{ id: 1, meta: { b: [1, 2], a: 1 } }]), { edits: {}, changed: 0, errors: [] }), "AC7 another key order: no change");
  ok(eq(A.jsonApply(t, { text: '[{"id":1,"meta":{"b":[1,2],\n"a":1}}]' }), { edits: {}, changed: 0, errors: [] }), "AC7 other white space in the text view: no change");
  ok(eq(run([{ id: 1, meta: { a: 1, b: [2, 1] } }]).edits, { 0: { meta: '{"a":1,"b":[2,1]}' } }), "AC7 another array order is a change, saved as JSON text");
  ok(eq(run([{ id: 1, meta: "s" }]).edits, { 0: { meta: '"s"' } }), "AC7 a string in a json column is saved in its quotes");

  // AC8
  const big = { ...t, rows: [[1, "new", "n", '{"n": 9007199254740993, "s": "x 9007199254740993"}', null, ""], [2, "new", "n", '{"n": 9007199254740991}', null, ""]] };
  ok(locked(run([{ id: 1, meta: { n: 9007199254740992, s: "y" } }], big), "meta", "lose digits"), "AC8 a cell with a bigger integer, changed: locked and why");
  ok(!run([{ id: 1, status: "paid", meta: { n: 9007199254740992, s: "x 9007199254740993" } }], big).errors.length, "AC8 the cell as the editor shows it isn't a change: another column can change");
  ok(locked(A.jsonApply(big, { text: '[{"id":2,"meta":{"n":9007199254740993}}]' }), "meta", "lose digits"), "AC8 a bigger integer typed in the text view: locked");
  ok(eq(run([{ id: 2, meta: { n: 9007199254740990 } }], big).edits, { 1: { meta: '{"n":9007199254740990}' } }), "AC8 9007199254740991 and below can be changed");

  // AC9
  for (const [what, json] of [["an object", { id: 1 }], ["a number", 3], ["nothing", undefined]]) ok(locked(run(json), "isn't an array of objects"), `AC9 ${what}: locked and why`);
  ok(locked(run([1, { id: 1, status: "x" }, [2]]), "2 rows", "not an object"), "AC9 an array with items that aren't objects: how many and why");
  ok(locked(A.jsonApply(t, { text: '[{"id": 1,' }), "isn't valid JSON"), "AC9 text with a syntax error: locked and why");
  ok(src.includes("disabled={!n}") && src.includes("<ApplyErrors check={check} />"), "AC9 the modal uses both");

  // AC10 (Share in the playground is US-P7.3.3's: until then Cancel is the only button)
  const can = { driver: "postgres", kind: "table", keys: ["id"], write: true };
  ok(["postgres", "mysql", "sqlite"].every((driver) => A.applyWhyNot({ ...can, driver }) === undefined), "AC10 PostgreSQL, MySQL, SQLite with a key and write: Apply");
  const modal = (noApply) => html(P.JsonPlayground, { r: result, order: [0], hidden: columns.map(() => false), keys: ["id"], locked: [], source: "x", noApply, onApply() {}, onClose() {} });
  const foot = () => renderToStaticMarkup(globalThis.__dialog.foot);
  modal(undefined);
  ok(foot().includes("Apply to grid</button>"), "AC10 the button is there when it can apply");
  const cases = { "a query's result": A.QUERY_NO_APPLY, "a view": A.applyWhyNot({ ...can, kind: "view" }), "no primary key": A.applyWhyNot({ ...can, keys: [] }), MongoDB: A.applyWhyNot({ ...can, driver: "mongodb" }), ClickHouse: A.applyWhyNot({ ...can, driver: "clickhouse" }), "no write permission": A.applyWhyNot({ ...can, write: false }) };
  for (const [what, why] of Object.entries(cases)) {
    modal(why);
    const f = foot(), buttons = f.match(/<button[^>]*>([^<]*)/g) ?? [];
    ok(!!why && !f.includes("Apply to grid</button>") && buttons.length === 1 && buttons[0].endsWith("Cancel") && f.replace(/&#x27;/g, "'").includes(why), `AC10 ${what}: no Apply button, the reason, and Cancel`);
  }
  ok(query.includes("noApply={QUERY_NO_APPLY}") && !query.includes("onApply=") && table.includes("noApply={noApply}"), "AC10 each place passes its reason");
  const me = { permissions: [{ connection: "c", functions: ["browse"], databases: ["*"] }, { connection: "c", functions: ["write"], databases: ["shop"] }] };
  ok(S.granted(me, "write", "c", "shop") && !S.granted(me, "write", "c", "hr") && !S.granted(me, "write", "d", "shop") && !S.granted(undefined, "write", "c", "shop") && S.granted(me, "browse", "c", "hr"), "AC10 write counts only in the databases its grant covers");
  ok(table.includes('granted(grants, "write", conn.id, tab.database || conn.database)'), "AC10 the table asks for write on its own connection and database");
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);
