// US-P113.4.1: the SQL suggestions setting — auto-show, keyword case, qualify table names (src/lib/sqltables.ts, SqlEditor,
// Display settings › SQL editor): its defaults and where it is (AC1), kept in localStorage (AC2), auto-show off: the list opens
// only with Ctrl-Space (AC3), the case of inserted keywords (AC4), schema.table outside the default schema (AC5).
// The fixture and AC3–AC5 are the same as in melaio-one/frontend/scripts/test-sqlsuggest.mjs; AC1 / AC2 read each app's own files.
// Run from web/: npm run test:sqlsuggest  (exit 1 on a failed check)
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

// ---------- The fixture: the same in the desktop and web scripts ----------
/** The editor's table names: "schema.table" for every table, the default schema's (public) by name too. */
const TABLES = { "public.customers": [], customers: [], "public.orders": [], orders: [], "audit.events": [], "audit.orders": [], "Sales.Big Table": [] };
const FKS = { orders: [{ name: "orders_customer_fk", columns: ["customer_id"], refTable: "customers", refColumns: ["id"] }] };
/** A table's foreign keys as the editor asks for them. */
const fksOf = async (t) => FKS[t.slice(t.lastIndexOf(".") + 1)] ?? [];

try {
  const T = await vite.ssrLoadModule("/src/lib/sqltables.ts");
  const { EditorState, Transaction } = await import("@codemirror/state");
  const { CompletionContext, autocompletion, completionKeymap, completionStatus, insertCompletionText, startCompletion } = await import("@codemirror/autocomplete");
  const { PostgreSQL, sql } = await import("@codemirror/lang-sql");

  /** A state on doc (| marks the caret) with the extensions given (the SQL language by default). */
  const stateOf = (doc, ext = [sql({ dialect: PostgreSQL })]) =>
    EditorState.create({ doc: doc.replace("|", ""), selection: { anchor: doc.indexOf("|") }, extensions: ext });
  /** Stands in for the editor view: what a completion or a command dispatches is applied to its state. */
  const viewOf = (state) => ({ state, dispatch(...specs) { this.state = (specs[0] instanceof Transaction ? specs[0] : this.state.update(...specs)).state; } });
  /** Runs a completion source at the caret. */
  const run = (src, state, explicit = false) => src(new CompletionContext(state, state.selection.main.head, explicit));
  /** Picks the option labelled label as the completion list does; the text after it (undefined: no such option). */
  const pick = (res, state, label) => {
    const o = res?.options.find((x) => x.label === label);
    if (!o) return undefined;
    const view = viewOf(state), to = state.selection.main.head;
    if (typeof o.apply === "function") o.apply(view, o, res.from, to);
    else view.dispatch(insertCompletionText(state, o.apply ?? o.label, res.from, to));
    return view.state.doc.toString();
  };
  const ed = text("../src/components/SqlEditor.tsx"), db = text("../src/screens/Database.tsx");

  // ---------- AC1: the defaults, and Display settings › SQL editor ----------
  {
    const d = T.suggestOf();
    ok(d.autoShow === true && d.keywordCase === "upper" && d.qualify === false, `AC1 defaults: auto-show on, keyword upper, qualify off — ${JSON.stringify(d)}`);
    ok(T.suggestOf({ keywordCase: "camel" }).keywordCase === "upper", "AC1 an unknown keyword case falls back to upper");
    const dlg = text("../src/components/DisplaySettings.tsx");
    ok(dlg.includes("<h4>SQL editor</h4>") && ["Auto-show", "Keyword case", "Qualify table names"].every((l) => dlg.includes(`"dispcfg-lbl">${l}<small>`)), "AC1 Display settings has the three settings under SQL editor");
    ok(dlg.includes('{ v: "upper", label: "UPPER" }, { v: "lower", label: "lower" }, { v: "preserve", label: "As typed" }'), "AC1 keyword case: upper, lower, preserve");
    ok(dlg.includes("suggestOf(useDB.getState().config.sqlSuggest)") && dlg.includes("setSug(suggestOf())"), "AC1 it opens with what is kept, else the defaults; Reset goes back to them");
  }

  // ---------- AC2: kept in localStorage, read back at start ----------
  {
    const store = text("../src/store/db.ts");
    ok(store.includes("setSqlSuggest: (s) => set({ config: { ...get().config, sqlSuggest: s } })") && text("../src/components/DisplaySettings.tsx").includes("useDB.getState().setSqlSuggest(sug)"), "AC2 Save puts it in the Database config");
    ok(/localStorage\.setItem\(KEY, JSON\.stringify\(\{[^}]*config: s\.config/.test(store) && store.includes("kept.config ?? {}"), "AC2 the config is written to localStorage and read back at start");
    const kept = JSON.parse(JSON.stringify({ config: { sqlSuggest: { autoShow: false, keywordCase: "lower", qualify: true } } }));
    const s = T.suggestOf(kept.config.sqlSuggest);
    ok(s.autoShow === false && s.keywordCase === "lower" && s.qualify === true, "AC2 read back from what localStorage keeps, the values are the saved ones");
    ok(db.includes("useDB((s) => s.config.sqlSuggest)") && db.includes("suggest={suggest}"), "AC2 the SQL editor reads them from the config");
  }

  // ---------- AC3: auto-show off — the list opens only with Ctrl-Space ----------
  {
    const typeIn = (state, ch) => state.update({ changes: { from: state.selection.main.head, insert: ch }, selection: { anchor: state.selection.main.head + ch.length }, userEvent: "input.type" }).state;
    const withSetting = (s) => stateOf("|", [sql({ dialect: PostgreSQL }), autocompletion(T.completionOptions(s))]);
    ok(completionStatus(typeIn(withSetting(T.suggestOf()), "s")) === "pending", "AC3 auto-show on: typing opens the list");
    const off = typeIn(withSetting(T.suggestOf({ autoShow: false })), "s");
    ok(completionStatus(off) === null, "AC3 auto-show off: typing doesn't open it");
    const view = viewOf(off), ctrlSpace = completionKeymap.find((b) => b.key === "Ctrl-Space");
    ok(ctrlSpace?.run === startCompletion && ctrlSpace.run(view) && completionStatus(view.state) === "pending", "AC3 auto-show off: Ctrl-Space opens it");
    ok(ed.includes("autocompletion(completionOptions(sug.current))") && ed.includes("...completionKeymap"), "AC3 SqlEditor builds its completion from the setting, Ctrl-Space bound");
  }

  // ---------- AC4: the case of inserted keywords ----------
  {
    const cases = [["upper", "", "SELECT"], ["lower", "", "select"], ["preserve", "sel", "select"], ["preserve", "SEL", "SELECT"], ["preserve", "Sel", "Select"], ["preserve", "", "SELECT"]];
    ok(cases.every(([c, typed, want]) => T.keywordCase("select", c, typed) === want), "AC4 keywordCase: upper, lower, preserve as typed");
    /** The dialect's completion of the keyword select, built as SqlEditor builds it; the text once it is picked. */
    const keyword = async (c, doc) => {
      const state = stateOf(doc, [sql({ dialect: PostgreSQL, keywordCompletion: T.keywordOption(c) })]);
      for (const src of state.languageDataAt("autocomplete", state.selection.main.head)) {
        if (typeof src !== "function") continue;
        const res = await run(src, state);
        const o = res?.options.find((x) => x.label.toLowerCase() === "select");
        if (o) return pick(res, state, o.label);
      }
    };
    ok(await keyword("upper", "sel|") === "SELECT", "AC4 upper: sel → SELECT");
    ok(await keyword("lower", "SEL|") === "select", "AC4 lower: SEL → select");
    ok(await keyword("preserve", "Sel|") === "Select" && await keyword("preserve", "SEL|") === "SELECT" && await keyword("preserve", "sel|") === "select", "AC4 preserve: as typed (Sel → Select, SEL → SELECT, sel → select)");
    const snip = async (c, doc) => { const state = stateOf(doc); return pick(await run(T.snippetSource(undefined, () => c), state), state, "select"); };
    ok(await snip("upper", "sel|") === "SELECT *\nFROM table\nWHERE condition", "AC4 upper: the select snippet's keywords upper case");
    ok(await snip("lower", "sel|") === "select *\nfrom table\nwhere condition", "AC4 lower: the select snippet's keywords lower case");
    const join = async (c, doc) => (await run(T.joinSource(() => fksOf, () => true, undefined, () => c), stateOf(doc)))?.options.map((o) => o.label) ?? [];
    ok((await join("upper", "SELECT * FROM orders o JOIN |")).includes("JOIN customers c ON o.customer_id = c.id"), "AC4 upper: JOIN … ON");
    ok((await join("lower", "SELECT * FROM orders o JOIN |")).includes("join customers c on o.customer_id = c.id"), "AC4 lower: join … on");
    ok((await join("preserve", "select * from orders o join |")).includes("join customers c on o.customer_id = c.id"), "AC4 preserve: as the JOIN typed");
  }

  // ---------- AC5: qualify on — schema.table outside the default schema; off — the table's name ----------
  {
    const src = (q) => T.tableSource(() => TABLES, () => "public", () => q);
    const at = stateOf("SELECT * FROM ev|");
    ok(pick(await run(src(true), at), at, "events") === "SELECT * FROM audit.events", "AC5 qualify on: audit.events");
    ok(pick(await run(src(false), at), at, "events") === "SELECT * FROM events", "AC5 qualify off: events");
    const all = (await run(src(true), stateOf("SELECT * FROM |"), true))?.options ?? [];
    ok(!all.some((o) => o.label === "customers") && all.some((o) => o.label === "orders" && o.detail === "audit"), "AC5 only other schemas' tables (the default schema's come by name from the dialect, as before)");
    const odd = stateOf("SELECT * FROM Bi|");
    ok(pick(await run(src(true), odd), odd, "Big Table") === 'SELECT * FROM "Sales"."Big Table"', "AC5 a name that needs it is quoted");
    ok(await run(src(true), stateOf("SELECT * FROM audit.ev|")) === null, "AC5 after schema. nothing more: the dialect's completion has its tables");
    ok(ed.includes("tableSource(() => names.current, () => defSchema.current, () => sug.current.qualify") && db.includes("defaultSchema={tree?.length === 1 ? tree[0].name : curDb}"), "AC5 the SQL editor uses it with the setting and the tab's schema");
  }
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} check(s) failed` : "all checks passed");
process.exit(failed ? 1 : 0);
