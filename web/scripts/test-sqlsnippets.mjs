// US-P113.3.1: the built-in snippets (snippetSource / SNIPPETS in src/lib/sqltables.ts) in a real CodeMirror state with the SQL language and
// the editor's keymap, the same in the desktop (melaio-one/frontend) and web (melaio-db-server/web) scripts: "sel" at a statement's start
// offers the SELECT snippet and picking it inserts the frame with its fields (AC1); SELECT, JOIN, INSERT, UPDATE and DELETE (AC2); Tab to
// the next field and Esc out of the snippet, through the keymaps by precedence (AC3); none in a string, a comment or a name (AC4).
// Run from web/: npm run test:sqlsnippets  (exit 1 on a failed check)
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
  const src = T.snippetSource(at);
  /** An editor state at s, | marking the caret: the SQL language (its syntax tree), the editor's keymap, several selections (drawSelection allows them in the editor). */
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
  const SELECT = "SELECT *\nFROM table\nWHERE condition";

  // ---------- AC1: "sel" at a statement's start offers the SELECT snippet; picking it inserts the frame with its fields ----------
  {
    const r = complete("sel|");
    ok(r.res?.from === 0 && labels(r.res).filter((l) => l.startsWith("sel")).join() === "select", `AC1 "sel" at the start: the select snippet — ${labels(r.res).join(", ")}`);
    ok(r.res?.options.find((x) => x.label === "select")?.detail === "SELECT … FROM … WHERE", "AC1 the option says what it inserts");
    const v = pick(r, "select");
    ok(doc(v) === SELECT, `AC1 picking it inserts the SELECT frame — ${JSON.stringify(doc(v))}`);
    ok(selected(v) === "*" && hasNextSnippetField(v.state), "AC1 its first field (*) is selected, more fields after it");
    ok(!!complete("SELECT 1;\nsel|").res && !!complete("-- note\nsel|").res && !!complete("SELECT 1; /* x */ sel|").res, "AC1 at the start of a next statement, past a comment, too");
    ok(complete("SELECT * FROM orders WHERE sel|").res === null, "AC1 typed in the middle of a statement: no snippet");
    ok(labels(complete("SELECT * FROM orders o |", true).res).includes("join"), "AC1 asked for (Ctrl-Space) in a statement: the snippets");
    ok(text("../src/components/SqlEditor.tsx").includes("snippetSource(sqlStatementAt"), "AC1 the editor's SQL completion uses snippetSource");
  }

  // ---------- AC2: SELECT, JOIN, INSERT, UPDATE and DELETE ----------
  {
    ok(labels(complete("|", true).res).sort().join() === "delete,insert,join,select,update" && T.SNIPPETS.length === 5, "AC2 five snippets: select, join, insert, update, delete");
    const want = {
      select: SELECT,
      join: "SELECT *\nFROM table a\nJOIN other b ON a.column = b.ref_column",
      insert: "INSERT INTO table (columns)\nVALUES (values)",
      update: "UPDATE table\nSET column = value\nWHERE condition",
      delete: "DELETE FROM table\nWHERE condition",
    };
    for (const [l, body] of Object.entries(want)) {
      const v = pick(complete("|", true), l);
      ok(doc(v) === body && hasNextSnippetField(v.state), `AC2 ${l}: ${JSON.stringify(doc(v))}, with placeholders`);
    }
  }

  // ---------- AC3: Tab to the next placeholder, Esc out of the snippet ----------
  {
    const v = pick(complete("sel|"), "select");
    ok(press(v, "Tab") && selected(v) === "table", "AC3 Tab: the next placeholder (table)");
    ok(press(v, "Tab") && selected(v) === "condition", "AC3 Tab: the next one (condition)");
    ok(press(v, "Tab") && v.state.selection.main.empty && v.state.selection.main.head === doc(v).length && !hasNextSnippetField(v.state), "AC3 Tab after the last: the caret at the snippet's end, out of it");
    const j = pick(complete("jo|"), "join");
    press(j, "Tab"); press(j, "Tab");
    ok(selected(j) === "a,a", "AC3 a placeholder used twice is one field: Tab selects both a's");
    const e = pick(complete("sel|"), "select");
    press(e, "Tab");
    ok(press(e, "Escape") && !hasNextSnippetField(e.state), "AC3 Esc: out of the snippet");
    press(e, "Tab");
    ok(selected(e) !== "condition" && doc(e).split("\n")[1] === "  FROM table", "AC3 after Esc, Tab indents as before instead of going to a placeholder");
  }

  // ---------- AC4: none in a string, a comment or the middle of a name ----------
  {
    const cases = [
      ["in a string", "SELECT 'sel|'"], ["in an unclosed string", "SELECT 'sel|"], ["in a line comment", "-- sel|"],
      ["in a line comment before a statement", "-- sel|\nSELECT 1"], ["in a block comment", "/* sel| */"], ["in an unclosed block comment", "SELECT 1; /* sel|"],
      ["in a quoted name", 'SELECT "sel|"'], ["in the middle of a name", "my_sel|ect"], ["after a name's dot", "SELECT o.sel|"], ["right after a string", "SELECT 'x'|"],
    ];
    for (const [what, s] of cases) ok(complete(s).res === null && complete(s, true).res === null, `AC4 ${what} (${JSON.stringify(s)}), typed or asked for: no snippet`);
    ok(!!complete("SELECT 'x'; sel|").res && !!complete("/* note */ sel|").res, "AC4 past a closed string or comment, a statement's start offers them again");
  }
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} check(s) failed` : "all checks passed");
process.exit(failed ? 1 : 0);
