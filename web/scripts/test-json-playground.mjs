// US-P7.1.1 (spec P7): the JSON Playground modal of SCR-DBW-DB — its header (AC2), closing with and without edits (AC3),
// Esc in the query box (AC4) and blurred columns (AC5) run the component's own code; how Database.tsx opens it over a grid
// that stays as it is (AC1) and refuses with unsaved changes (AC6) is checked on its source: there is no browser here.
// Run from web/: npm run test:json-playground  (exit 1 on a failed check)
import { readFileSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

// The dialog frame and the app's store, replaced: what the playground gives the frame, and what it asks.
const STUBS = {
  parts: `import { createElement, Fragment } from "react";
    export const Dialog = (p) => { globalThis.__dialog = p; return createElement(Fragment, null, p.title, p.sub, p.children, p.foot); };`,
  shell: "export const useApp = { getState: () => ({ confirm: (o) => globalThis.__confirm(o) }) };",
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
/** The source from one marker to the next. */
const part = (src, from, to) => { const i = src.indexOf(from), j = src.indexOf(to, i + from.length); return i < 0 || j < 0 ? "" : src.slice(i, j); };

try {
  const P = await vite.ssrLoadModule("/src/components/JsonPlayground.tsx");
  const r = {
    statement: "SELECT id, email, email FROM users", query: true, affected: -1, ms: 1, more: false,
    columns: [{ name: "id", type: "int" }, { name: "email", type: "text" }, { name: "email", type: "text" }],
    rows: [[1, "a@secret.io", "a2@secret.io"], [2, "b@secret.io", null], [3, "c@secret.io", "c2@secret.io"]],
  };
  let closed = 0;
  const asked = [];
  globalThis.__confirm = async (o) => { asked.push(o); return false; };
  const html = renderToStaticMarkup(createElement(P.JsonPlayground, { r, order: [2, 0, 1], hidden: [false, true, true], source: "Table shop.public.users", onClose: () => closed++ }));

  // AC1
  const db = text("../src/screens/Database.tsx");
  const table = part(db, "function TableData(", "\nfunction Pager("), result = part(db, "function ResultGrid(", "\nfunction ShellOutput(");
  ok(html.includes("JSON Playground"), "AC1 the modal's title is JSON Playground");
  ok(/onClick=\{openJson\}><Icon name="code" size=\{12\} \/>JSON<\/button>/.test(table) && /\{json && <JsonPlayground \{\.\.\.json\}/.test(table), "AC1 a table's page: JSON opens the modal");
  ok(result.includes("onClick={() => setJson({ r, order, hidden: dotted })}") && /\{json && <JsonPlayground \{\.\.\.json\}/.test(result), "AC1 a query's result: JSON opens the modal");
  const open = part(table, "const openJson = guard(", "\n  });");
  ok(!!open && !/setSel|setOrder|setColSel|setOffset|setRes|scrollTo/.test(open), "AC1 opening changes no sort, picked row or scroll");
  ok(!/!json\b|json \?|json && json/.test(table) && !/mode === "json"|"chart" \| "json"/.test(result), "AC1 the grid stays mounted behind the modal");

  // AC2
  ok(html.includes("Table shop.public.users") && html.includes("3 rows loaded") && html.includes("Draft: nothing is saved to the database from here"), "AC2 the header has the source, the rows loaded and the draft line");
  ok(table.includes("source={`Table ${") && result.includes("source={`Query result: ${"), "AC2 each place names its source");

  // AC3
  globalThis.__dialog.onClose();
  ok(closed === 1 && !asked.length, "AC3 nothing edited: closes at once, no question");
  const tryClose = async (changed, yes) => { let n = 0, q; await P.closeDraft(changed, async (o) => { q = o; return yes; }, () => n++); return { n, q }; };
  const kept = await tryClose(true, false), dropped = await tryClose(true, true);
  ok(kept.n === 0 && /Discard/.test(kept.q?.title ?? "") && kept.q.cancel === "Keep editing", "AC3 edited, then Keep editing: asked, still open");
  ok(dropped.n === 1 && !!dropped.q, "AC3 edited, then Discard: asked, closed");
  const src = text("../src/components/JsonPlayground.tsx");
  ok(src.includes("onChange: () => mark(true)") && src.includes("closeDraft(edited.current,"), "AC3 an edit in the editor is what makes it ask");
  ok((src.match(/\.set\(\{ json: (rows|out) \}\);\s*mark\(false\);/g) ?? []).length === 2 && src.split("mark(false)").length === 3, "AC3 only new content in the editor counts as not edited: a query that fails keeps the edits, and the question");
  ok((src.match(/onClick=\{requestClose\}/g) ?? []).length === 2 && src.includes("onClose={requestClose}"), "AC3 Cancel, the close button and the frame's Esc all go through it");
  ok(/x\.key === "Escape"\) \{ x\.stopPropagation\(\); onClose\(\); \}/.test(text("../src/screens/ssh/parts.tsx")), "AC3 the frame closes on Esc");
  const at = (hit) => ({ closest: () => (hit ? {} : null) });
  ok(P.editorEsc({ key: "Escape", defaultPrevented: true, target: at(false) }) && !P.editorEsc({ key: "Escape", defaultPrevented: true, target: at(true) }) && !P.editorEsc({ key: "Escape", defaultPrevented: false, target: at(false) }),
    "AC3 Esc stays in the editor only when its own search or field used it");

  // AC4
  const esc = (q, key = "Escape") => { const did = []; const handled = P.queryEsc({ key, preventDefault: () => did.push("prevent"), stopPropagation: () => did.push("stop") }, q, () => did.push("clear")); return { handled, did: did.join() }; };
  ok(esc("filter(.id > 1)").did === "prevent,stop,clear", "AC4 Esc with a query: clears it, and the modal never sees the key");
  ok(!esc("").handled && esc("").did === "", "AC4 Esc with an empty box goes on to the modal");
  ok(src.includes("queryEsc(e, q, escClear)") && /const escClear = \(\) => \{ if \(edited\.current\) \{ setQ\(""\);/.test(src), "AC4 the query box uses it, and edits in the editor are kept");

  // AC5
  const data = P.resultJSON(r, [2, 0, 1], [false, true, true]);
  ok(data.rows.length === 3 && data.rows.every((x) => x.email === "••••••" && x.email_2 === "••••••") && data.rows[0].id === 3, "AC5 a blurred column shows ••••••");
  ok(!JSON.stringify(data).includes("secret.io") && !html.includes("secret.io"), "AC5 its values are nowhere in what the editor gets");
  ok(open.includes("hidden: shown.map((c) => blurred.includes(c) && !seen.cols.includes(c))") && src.includes("content: { json: data.rows }"), "AC5 the grid's blurred columns go in as hidden, and the editor gets only those rows");

  // AC6
  ok(/const guard = \(fn: \(\) => void\) => \(\) => \{ if \(dirty\) \{ useApp\.getState\(\)\.fail\("Save or discard your changes first\."\); return; \} fn\(\); \};/.test(table) && !!open,
    "AC6 unsaved changes: JSON says to save or discard first, and returns before the modal opens");
  ok((table.match(/setJson\(/g) ?? []).length === 2, "AC6 nothing else opens it");
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);
