// US-P113.6.1: the user's own SQL snippets (snippetSource given the user's list; snippetsOf / putSnippet / dropSnippet / snippetProblem in
// src/lib/sqltables.ts) in a real CodeMirror state with the SQL language and the editor's keymap: added, edited and deleted, read back as
// kept in this browser for the signed-in account (AC1); typed by their prefix with the built-in ones, before one of the same prefix (AC2);
// their fields, Tab and Esc as the built-in snippets' (AC3); the account's own key only, not shared (AC4); gone as soon as deleted (AC5).
// Run from web/: npm run test:sqlusersnippets  (exit 1 on a failed check)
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

/** Stands in for SqlEditor's sqlStatementAt on these short texts: split at ;, past leading spaces and comments. */
const at = (doc, pos) => {
  let from = 0;
  for (const part of doc.split(";")) {
    const to = from + part.length;
    if (pos <= to) return { from: from + /^(?:\s|--[^\n]*\n?|\/\*[\s\S]*?\*\/)*/.exec(part)[0].length, to };
    from = to + 1;
  }
};

try {
  const T = await vite.ssrLoadModule("/src/lib/sqltables.ts");
  const { EditorState } = await import("@codemirror/state");
  const { keymap } = await import("@codemirror/view");
  const { CompletionContext, completionKeymap, hasNextSnippetField } = await import("@codemirror/autocomplete");
  const { indentWithTab } = await import("@codemirror/commands");
  const { sql, PostgreSQL } = await import("@codemirror/lang-sql");
  /** The user's snippets as the editor holds them now: the source reads them at each completion. */
  let mine = [];
  const src = T.snippetSource(at, () => "upper", () => mine);
  const stateAt = (s) => {
    const pos = s.indexOf("|");
    return { pos, state: EditorState.create({ doc: s.replace("|", ""), selection: { anchor: pos }, extensions: [sql({ dialect: PostgreSQL }), keymap.of([...completionKeymap, indentWithTab]), EditorState.allowMultipleSelections.of(true)] }) };
  };
  const complete = (s, explicit = false) => { const { pos, state } = stateAt(s); return { res: src(new CompletionContext(state, pos, explicit)), state, pos }; };
  const labels = (r) => (r?.options ?? []).map((o) => o.label);
  /** Picks the option labelled label as the completion menu does; a view-like object whose state follows. */
  const pick = ({ res, state, pos }, label) => {
    const o = res.options.find((x) => x.label === label);
    const view = { state, dispatch: (tr) => { view.state = tr.state; } };
    o.apply(view, o, res.from, pos);
    return view;
  };
  /** Presses key as the editor does: its keymaps by precedence, up to the first binding that handles it. */
  const press = (view, key) => view.state.facet(keymap).some((km) => km.some((b) => b.key === key && !!b.run?.(view)));
  const selected = (view) => view.state.selection.ranges.map((r) => view.state.sliceDoc(r.from, r.to)).join();
  const doc = (view) => view.state.doc.toString();
  const store = text("../src/store/db.ts");

  // ---------- AC1: add, edit, delete; kept in this browser, read back after a restart ----------
  {
    const a = { id: "s1", name: "Recent orders", prefix: "recent", body: "SELECT * FROM orders WHERE total > ${min}${}" };
    let list = T.putSnippet([], a);
    ok(list.length === 1 && list[0] === a, "AC1 added");
    list = T.putSnippet(list, { ...a, name: "Big orders" });
    ok(list.length === 1 && list[0].name === "Big orders", "AC1 edited in place (same id)");
    list = T.putSnippet(list, { id: "s2", name: "Count", prefix: "cnt", body: "SELECT count(*) FROM ${table}${}" });
    ok(list.map((s) => s.id).join() === "s1,s2", "AC1 a second one after it");
    list = T.dropSnippet(list, "s1");
    ok(list.map((s) => s.id).join() === "s2", "AC1 deleted");
    const bad = [["no name", { name: " ", prefix: "x", body: "y" }], ["a prefix of two words", { name: "n", prefix: "my sel", body: "y" }], ["no text", { name: "n", prefix: "x", body: " " }], ["a prefix another has", { name: "n", prefix: "CNT", body: "y" }]];
    for (const [what, s] of bad) ok(!!T.snippetProblem(s, list), `AC1 refused: ${what} — ${T.snippetProblem(s, list)}`);
    ok(!T.snippetProblem({ name: "n", prefix: "cnt", body: "y" }, list, "s2") && !T.snippetProblem({ name: "n", prefix: "x", body: "y" }, list), "AC1 its own prefix when edited, a new one: fine");
    const kept = JSON.parse(JSON.stringify([...list, { id: 3 }, null, { id: "s4", name: "bad", prefix: "a b", body: "x" }]));
    ok(JSON.stringify(T.snippetsOf(kept)) === JSON.stringify(list) && T.snippetsOf(undefined).length === 0, "AC1 read back as kept (after a restart): the well-formed ones");
    ok(store.includes("snippets: snippetsOf(mine.snippets)") && store.includes("JSON.stringify({ drafts: s.drafts, snippets: s.snippets } satisfies Kept)") && store.includes("s.snippets === p.snippets"), "AC1 kept in this browser's storage as they change, read back when the account signs in");
    const dlg = text("../src/components/DisplaySettings.tsx");
    ok(dlg.includes("function MySnippets(") && dlg.includes("setSnippets(next)") && dlg.includes("<MySnippets />"), "AC1 My snippets in Display settings adds, edits and deletes them");
  }

  // ---------- AC2: the prefix brings the user's snippets with the built-in ones; the user's first on the same prefix ----------
  {
    mine = [{ id: "u1", name: "My select", prefix: "sel", body: "SELECT ${cols} FROM ${table}${}" }, { id: "u2", name: "Select by id", prefix: "select", body: "SELECT * FROM ${table} WHERE id = ${id}${}" }];
    const r = complete("sel|");
    ok(["sel", "select", "join"].every((l) => labels(r.res).includes(l)), `AC2 the user's and the built-in ones — ${labels(r.res).join(", ")}`);
    const opts = r.res.options, user = opts.find((o) => o.detail === "Select by id"), builtin = opts.find((o) => o.label === "select" && o.detail === "SELECT … FROM … WHERE");
    ok(!!user && !!builtin && (user.boost ?? 0) > (builtin.boost ?? 0) && opts.indexOf(user) < opts.indexOf(builtin), "AC2 the same prefix as a built-in: the user's ranks first");
    ok(complete("SELECT * FROM orders WHERE sel|").res === null && labels(complete("SELECT 1 FROM t |", true).res).includes("sel"), "AC2 offered where the built-in ones are: a statement's start, or asked for");
  }

  // ---------- AC3: placeholders; Tab and Esc as the built-in snippets ----------
  {
    mine = [{ id: "u3", name: "Orders of", prefix: "ordof", body: "SELECT * FROM orders WHERE customer_id = ${customer} AND total > ${min}${}" }];
    const v = pick(complete("ordof|"), "ordof");
    ok(doc(v) === "SELECT * FROM orders WHERE customer_id = customer AND total > min" && selected(v) === "customer" && hasNextSnippetField(v.state), `AC3 inserted with its first field selected — ${JSON.stringify(doc(v))}`);
    ok(press(v, "Tab") && selected(v) === "min", "AC3 Tab: the next field");
    ok(press(v, "Tab") && v.state.selection.main.empty && !hasNextSnippetField(v.state), "AC3 Tab after the last: the caret at its end, out of it");
    const e = pick(complete("ordof|"), "ordof");
    ok(press(e, "Escape") && !hasNextSnippetField(e.state), "AC3 Esc: out of the snippet");
    ok(complete("SELECT 'ordof|'").res === null && complete("-- ordof|", true).res === null, "AC3 never in a string or a comment, as the built-in ones");
  }

  // ---------- AC4: the signed-in account's own, never the browser's shared key nor the server ----------
  {
    const shared = store.split("\n").find((l) => l.includes("localStorage.setItem(KEY,")) ?? "";
    ok(!!shared && !shared.includes("snippets") && store.includes("localStorage.setItem(userKey(scriptsOwner), JSON.stringify({ drafts: s.drafts, snippets: s.snippets }"), "AC4 kept under the account's key, not the browser's shared one");
    const db = text("../src/screens/Database.tsx");
    ok(db.includes("useDB((s) => s.snippets)") && db.includes("snippets={snippets}"), "AC4 the editor's snippets are the signed-in account's");
  }

  // ---------- AC5: deleted, gone from completion at once ----------
  {
    mine = [{ id: "u5", name: "Temp", prefix: "tmp", body: "SELECT 1${}" }];
    ok(labels(complete("tmp|").res).includes("tmp"), "AC5 before: offered");
    mine = T.dropSnippet(mine, "u5");
    ok(!labels(complete("tmp|").res).includes("tmp"), "AC5 deleted: the next completion has no option for it");
    const ed = text("../src/components/SqlEditor.tsx");
    ok(ed.includes("snippetSource(sqlStatementAt, () => sug.current.keywordCase, () => snips.current)") && ed.includes("snips.current = snippets;"), "AC5 the editor reads the list as it is at each completion");
  }
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} check(s) failed` : "all checks passed");
process.exit(failed ? 1 : 0);
