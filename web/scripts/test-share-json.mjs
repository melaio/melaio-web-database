// US-P7.3.3 (spec P7): sharing the JSON Playground's content. What the editor holds goes through the real code to the request
// (AC1, AC6), the Share modal and the playground are rendered (AC2, AC6), and what a json link's page shows is worked out
// (AC3, AC4); how the screens tie these together is checked on their source: there is no browser here. The server's side is
// in internal/api/share_json_test.go.
// Run from web/: npm run test:share-json  (exit 1 on a failed check)
import { readFileSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

// The dialog frame, the clipboard, the app's store and the server's API, replaced.
const STUBS = {
  parts: `import { createElement, Fragment } from "react";
    export const Dialog = (p) => createElement(Fragment, null, p.title, p.sub, p.children, p.foot);
    export const ErrLine = ({ err }) => err ?? null;`,
  conns: "export const copyText = async () => {};",
  shell: "export const useApp = { getState: () => ({}) };",
  ipc: "export const api = {};",
};
const vite = await createServer({
  configFile: false, logLevel: "error", appType: "custom",
  optimizeDeps: { noDiscovery: true, include: [] },
  server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  plugins: [{
    name: "stubs", enforce: "pre",
    resolveId: (id, from) => (/\/(ShareDialog|JsonPlayground)\.tsx$/.test(from ?? "") && id.split("/").pop() in STUBS ? "\0stub-" + id.split("/").pop() : undefined),
    load: (id) => (id.startsWith("\0stub-") ? STUBS[id.slice(6)] : undefined),
  }],
});
let failed = 0;
const ok = (cond, what) => { console.log(cond ? "ok  " : "FAIL", what); if (!cond) failed++; };
const eq = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const text = (p) => readFileSync(new URL(p, import.meta.url), "utf8");
const part = (src, from, to) => { const i = src.indexOf(from), j = src.indexOf(to, i + from.length); return i < 0 || j < 0 ? "" : src.slice(i, j); };
const plain = (html) => html.replace(/<[^>]+>/g, " ").replace(/&#x27;/g, "'").replace(/\s+/g, " ");

try {
  const S = await vite.ssrLoadModule("/src/lib/share.ts");
  const A = await vite.ssrLoadModule("/src/lib/jsonApply.ts");
  const P = await vite.ssrLoadModule("/src/components/JsonPlayground.tsx");
  const M = await vite.ssrLoadModule("/src/components/ShareDialog.tsx");
  const html = (c, props) => renderToStaticMarkup(createElement(c, props));
  const src = text("../src/components/JsonPlayground.tsx"), page = text("../src/screens/Share.tsx"), db = text("../src/screens/Database.tsx");
  const form = { ...S.shareForm(), emails: "ann@x.io" };
  /** The json a draft's link is made of, as the server gets it. */
  const sent = (draft) => {
    const d = A.shareDraft(draft);
    return d.why ? d : JSON.parse(JSON.stringify(S.shareRequest(form, { json: d.json }, "c1")));
  };

  // AC1
  const edited = [{ id: 2, status: "paid", meta: { a: [1, null] } }, { id: 1, status: null }];
  const req = sent({ json: edited });
  ok(req.kind === "json" && eq(req.json, edited) && !("rows" in req) && !("columns" in req), "AC1 the tree's content goes as it is, as a json link");
  ok(eq(sent({ text: '[ {"id": 2,\n "total": 1.50} ]' }).json, [{ id: 2, total: 1.5 }]), "AC1 the text view's content goes as it is");
  ok([{}, [], "x", 0, false, null].every((v) => eq(sent({ json: v }).json, v) && eq(sent({ text: JSON.stringify(v) }).json, v)), "AC1 any JSON value can be shared");
  ok(/12345678901234567890/.test(sent({ text: '[{"id": 12345678901234567890}]' }).why ?? "") && /1e999/.test(sent({ text: "[1e999]" }).why ?? ""), "AC1 a number that would come out changed is never sent: Share says which");
  ok(!sent({ text: '[9007199254740991, 0.1, -2.50, 1e21, 12345678901234567000, "12345678901234567890"]' }).why, "AC1 numbers that come out the same are fine");
  const share = part(src, "const share = () => {", "\n  };");
  ok(share.indexOf("e.validate()") > 0 && share.indexOf("e.validate()") < share.indexOf("shareDraft(e.get())") && share.includes("onShare(d.json)"), "AC1 Share takes what the editor holds at the click, the last edit in the text view too");
  const table = part(db, "function TableData(", "\nfunction Pager("), result = part(db, "function ResultGrid(", "\nfunction ShellOutput(");
  ok(table.includes("onShare={share.sharable ? (value) => share.open({ json: value }) : undefined}") && result.includes("onShare={sharable ? (value) => share.open({ json: value }) : undefined}"), "AC1 from a table's page and from a query's result, it opens the Share modal on that JSON");

  // AC2
  const access = (fn) => ({ shareEnabled: true, permissions: [{ connection: "c1", functions: ["query", fn] }] });
  const modal = (fn) => html(M.ShareDialog, { connection: "c1", access: access(fn), source: { json: edited }, onClose() {} });
  const dlg = modal("share_public");
  const choice = (h, label) => h.match(new RegExp(`<input type="radio"([^>]*)/><span><b>${label}</b>`))?.[1] ?? "";
  ok(/checked/.test(choice(dlg, "Copy")) && !/disabled/.test(choice(dlg, "Copy")), "AC2 Copy is picked");
  ok(/disabled/.test(choice(dlg, "Live")) && plain(dlg).includes(S.JSON_NO_LIVE) && /original SQL query/.test(S.JSON_NO_LIVE) && /edited/.test(S.JSON_NO_LIVE), "AC2 Live is locked: it runs the original SQL, without the edits");
  ok(!dlg.includes("<legend>Columns</legend>") && !plain(dlg).includes("Pick rows in the grid"), "AC2 nothing asks for rows or columns of the grid");

  // AC3
  ok(/may have edited it/.test(S.JSON_NOTE) && /not read straight from the database/.test(S.JSON_NOTE), "AC3 the note: maybe edited, not read straight from the database");
  ok(page.includes('snap.kind === "json" ? JSON_NOTE : refNote(') && page.includes("{note && <div"), "AC3 the page of a json link shows it, in either view");

  // AC4
  const flat = [{ id: 1, name: "a" }, { name: null, ok: true, id: 2 }];
  const grid = S.jsonGrid(flat);
  ok(eq(grid?.columns, [{ name: "id", type: "numeric" }, { name: "name", type: "string" }, { name: "ok", type: "boolean" }]) && eq(grid.rows, [[1, "a", null], [2, null, true]]), "AC4 an array of flat objects: a grid with every key as a column");
  const others = { "a nested object": [{ a: { b: 1 } }], "a nested array": [{ a: [1] }], "an item that isn't an object": [{ a: 1 }, 2], "an array in the array": [[1]], "an object": { a: 1 }, "an empty array": [], "a text": "x", "a null": null };
  for (const [what, v] of Object.entries(others)) ok(S.jsonGrid(v) === undefined, `AC4 ${what}: no grid`);
  ok(page.includes('const shown = grid ? view : "json";') && page.includes("{grid && <Seg value={view}") && page.includes('shown === "json" || !grid ? <JsonView'), "AC4 the page has Grid and JSON when there is a grid, else JSON only");
  ok(eq(S.jsonEdited(flat, grid.columns, {}), flat), "AC4 the JSON view is the JSON shared: no key added, none moved");
  ok(eq(S.jsonEdited(flat, grid.columns, { "0:2": false, "1:1": "b" }), [{ id: 1, name: "a", ok: false }, { name: "b", ok: true, id: 2 }]), "AC4 a cell edited on the page shows in its JSON view");

  // AC6
  const bad = A.shareDraft({ text: '[{"id": 1,' });
  const button = (why) => html(P.ShareButton, { why, onClick() {} });
  ok(/isn't valid JSON/.test(bad.why ?? "") && /disabled=""/.test(button(bad.why)) && plain(button(bad.why)).includes("isn't valid JSON"), "AC6 text with a syntax error: Share is locked and says why");
  ok(!!A.shareDraft({ text: "" }).why && !!A.shareDraft(undefined).why && !!A.shareDraft({ json: undefined }).why, "AC6 no text, or no JSON yet: locked too");
  ok(!/disabled=""/.test(button(undefined)), "AC6 valid JSON: Share can be clicked");
  ok(src.includes("shareDraft(draft).why") && src.includes("<ShareButton why={noShare} onClick={share} />"), "AC6 the modal's button follows what the editor holds");
  const r = { statement: "SELECT 1", query: true, affected: -1, ms: 1, more: false, columns: [{ name: "id", type: "int" }], rows: [[1]] };
  const playground = (onShare) => html(P.JsonPlayground, { r, order: [0], hidden: [false], source: "x", onShare, onClose() {} });
  ok(playground(() => {}).includes(">Share</button>") && !playground(undefined).includes(">Share</button>"), "AC7 no Share button where sharing isn't allowed");

  // AC7
  const people = sent({ json: 1 }), all = S.shareRequest({ ...form, audience: "public", days: 90 }, { json: 1 }, "c1");
  ok(people.audience === "people" && eq(people.emails, ["ann@x.io"]) && people.expiresInDays === 7 && people.connection === "c1" && all.public && all.expiresInDays === 90, "AC7 the same people, expiry and connection are sent as for a snapshot");
  ok(/disabled/.test(choice(modal("share"), "Anyone with the link")) && !/disabled/.test(choice(dlg, "Anyone with the link")), "AC7 a public link needs share_public");
  const mine = S.myShareRow({ kind: "json", connection: "c1", openedAt: 0, expiresAt: 5 }, String, 1);
  ok(mine.kind === "JSON" && mine.action === "Remove", "AC7 My shares lists it as JSON, with Remove");
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);
