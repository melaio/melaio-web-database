// US-P6.1.3, US-P6.1.4, US-P6.1.5 (spec P6): a schema's folders by type, a partitioned table's partitions, and the menus and grids of
// materialized views and foreign tables, in the tree of SCR-DBW-DB. The real SchemaList of Database.tsx, on its
// real store, is drawn and clicked in a headless Chrome; API-DB-TREE, API-DB-OBJECTS and API-DB-OBJECT-DDL are answered
// here, and each call is counted. US-P6.2.1: the "Show system schemas" switch of the connection form on
// SCR-DBW-ADMIN-CONNECTIONS, with API-CONN-LIST and API-CONN-SAVE answered here too. US-P6.2.2: the system schemas of
// API-DB-TREE in the tree, and what their tables' menus, grid and structure page leave out.
// Run from web/: npm run test:schema-folders:ui  (exit 1 on a failed check). CHROME: the browser's path when it isn't found.
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createServer } from "vite";

const CHROME = process.env.CHROME ?? ["/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/chromium-browser"].find(existsSync);
if (!CHROME) { console.error("No Chrome found: set CHROME to its path"); process.exit(1); }
const tmp = mkdtempSync(join(tmpdir(), "schema-folders-"));
let failed = 0;
const ok = (cond, what) => { console.log(cond ? "ok  " : "FAIL", what); if (!cond) failed++; };
const same = (got, want, what) => ok(JSON.stringify(got) === JSON.stringify(want), JSON.stringify(got) === JSON.stringify(want) ? what : `${what}: ${JSON.stringify(got)}, not ${JSON.stringify(want)}`);

// ---- the server's answers, by connection
const table = (name, type) => ({ name, kind: "table", ...(type ? { type } : {}) });
const view = (name, type) => ({ name, kind: "view", ...(type ? { type } : {}) });
const TREES = {
  pg: [
    { name: "public", current: true, objects: [view("active_users"), table("events", "partitioned"), table("orders"), view("sales_by_day", "matview"), table("users"), table("remote_stock", "foreign")] },
    { name: "audit", objects: [table("log")] },
  ],
  my: [{ name: "shop", current: true, objects: [table("orders"), view("paid")] }],
  lite: [{ name: "main", current: true, objects: [table("notes"), view("recent")] }],
  ch: [{ name: "stats", current: true, objects: [table("hits"), view("hits_mv")] }],
  // US-P6.2.2: connections with showSystem; pg_catalog has about the 200 relations of AC4
  sys: [
    { name: "public", current: true, objects: [table("orders")] },
    { name: "information_schema", system: true, objects: [view("columns")] },
    { name: "pg_catalog", system: true, objects: [table("pg_class"), ...Array.from({ length: 99 }, (_, i) => table("pg_t" + i)), ...Array.from({ length: 100 }, (_, i) => view("pg_v" + i))] },
  ],
  mysys: [{ name: "shop", current: true, objects: [table("orders")] }, { name: "mysql", system: true, objects: [table("user")] }],
  chsys: [{ name: "stats", current: true, objects: [table("hits")] }, { name: "system", system: true, objects: [table("query_log")] }],
};
const routines = [{ name: "add_tax", kind: "function", key: "11" }, { name: "close_day", kind: "procedure", key: "12" }];
const tied = [{ name: "touch", kind: "trigger", of: "orders", key: "13" }, { name: "orders_pkey", kind: "index", of: "orders", key: "15" }, { name: "users_email", kind: "index", of: "users", key: "16" }];
const OBJECTS = { pg: [...routines, ...tied, { name: "orders_id_seq", kind: "sequence" }], my: [...routines, ...tied], lite: tied, ch: [] };
const part = (name, bound, more) => ({ name, kind: "partition", schema: "public", bound, ...more });
const PARTS = { // by table, in public
  events: [part("events_2024", "FOR VALUES FROM (2024) TO (2025)", { schema: "audit" }), part("events_2025", "FOR VALUES FROM (2025) TO (2026)"), part("events_2026", "FOR VALUES FROM (2026) TO (2027)", { type: "partitioned" }), part("events_rest", "DEFAULT")],
  events_2026: [part("events_2026_a", "FOR VALUES FROM (0) TO (1000)")],
};
const calls = [];
let refuse = false; // API-DB-OBJECTS fails while set
let deny = false, execError; // API-DB-EXEC: a read-only profile's 403 while deny is set; execError: the database's own error
// US-P6.2.1: API-CONN-LIST's connections, one made before the flag (no showSystem) and one with it on
const saved = (id, driver, more) => ({ id, name: id, driver, host: "db.internal", port: 1, database: "", params: "", profiles: [{ id: "p-" + id, name: "default", user: "app", readOnly: false, hasSecret: true }], ...more });
const CONNECTIONS = [saved("pg-old", "postgres"), saved("pg-on", "postgres", { showSystem: true }), saved("mysql", "mysql", { showSystem: false }), saved("clickhouse", "clickhouse", { showSystem: false }),
  ...["sqlite", "mongodb", "redis", "elasticsearch", "s3"].map((d) => saved(d, d, { showSystem: false }))];
const answer = (path, b, method) => {
  if (path === "/api/roles") return { roles: [], templates: [] };
  if (path.startsWith("/api/connections")) {
    if (method === "GET") return { connections: CONNECTIONS };
    const id = path.split("/")[3] ?? "made", i = CONNECTIONS.findIndex((c) => c.id === id), c = { ...b, id };
    if (i < 0) CONNECTIONS.push(c); else CONNECTIONS[i] = c;
    return { connection: c };
  }
  if (path === "/api/auth/me") return { csrfToken: "tok" };
  if (path === "/api/db/databases") return b.connection === "pg" ? ["app"] : [];
  if (path === "/api/db/tree") return TREES[b.connection];
  if (path === "/api/db/objects" && b.table) return PARTS[b.table] ?? [];
  if (path === "/api/db/objects") return OBJECTS[b.connection];
  if (path === "/api/db/table") return { schema: b.schema, name: b.name, ...(({ kind, type }) => ({ kind, type }))(TREES[b.connection].find((s) => s.name === b.schema).objects.find((o) => o.name === b.name)), columns: [{ name: "id", type: "integer", key: true }, { name: "qty", type: "integer", nullable: true }], indexes: [], foreignKeys: [], ddl: "" };
  if (path === "/api/db/rows") return { statement: "", columns: [{ name: "id", type: "integer" }, { name: "qty", type: "integer" }], rows: [[1, 5], [2, 7]], affected: 0, ms: 1 };
  if (path === "/api/db/count") return 2;
  if (path === "/api/db/exec") return [{ statement: b.sql, columns: [], rows: [], affected: -1, ms: 1, ...(execError ? { error: execError } : {}) }];
  if (path === "/api/db/object-ddl") return `-- DDL of ${b.object.kind} ${b.object.name}`;
  return {};
};

// The page: the tree of the connection window.draw(id) names, from the store, as the sidebar gives it to SchemaList.
const PAGE = `
import "/src/styles/ui.css";
import { createElement as h, StrictMode, useEffect } from "react";
import { createRoot } from "react-dom/client";
import { SchemaList, TablePage } from "/src/screens/Database.tsx";
import { ConnectionsPanel } from "/src/screens/DatabaseAdmin/ConnectionsPanel.tsx";
import { useApp } from "/src/store/shell.ts";
import { treeKey, useDB } from "/src/store/db.ts";
import { useVault } from "/src/store/conns.ts";
const CONNS = { pg: ["postgres", "app"], my: ["mysql"], lite: ["sqlite"], ch: ["clickhouse"], sys: ["postgres", "app"], mysys: ["mysql"], chsys: ["clickhouse"] };
const conn = (id) => ({ id, kind: "db", name: id, driver: CONNS[id][0], created: 0, updated: 0 });
useVault.setState({ list: Object.keys(CONNS).map(conn) });
function Tree({ id, needle }) {
  const db = CONNS[id][1], tree = useDB((d) => d.trees[treeKey(id, db)]);
  useEffect(() => { window.drawn = id + "/" + needle; });
  return tree ? h("div", { className: "dbx-tree", style: { width: 300 } }, h(SchemaList, { conn: conn(id), tree, needle, database: db })) : null;
}
const root = createRoot(document.getElementById("root"));
window.draw = async (id, needle = "") => {
  if (!useDB.getState().trees[treeKey(id, CONNS[id][1])]) await useDB.getState().loadTree(id, CONNS[id][1] ?? "");
  root.render(h(StrictMode, null, h(Tree, { key: id, id, needle })));
};
// The active tab's page, as the workspace shows it on an open connection.
window.drawTab = () => {
  const d = useDB.getState(), tab = d.tabs.find((x) => x.id === d.active);
  useDB.setState({ conns: { ...d.conns, [tab.conn]: { status: "open", info: { driver: CONNS[tab.conn][0], version: "17", database: CONNS[tab.conn][1] } } } });
  root.render(h(TablePage, { key: tab.id, tab }));
};
window.drawAdmin = () => root.render(h(ConnectionsPanel));
/** The form's switch, by its label. */
window.systemSwitch = () => [...document.querySelectorAll(".dbx-check")].find((l) => l.textContent.startsWith("Show system schemas"))?.querySelector("input");
window.dialog = () => { const d = useApp.getState().dialog; return d ? { title: d.title, code: d.code } : null; };
window.answer = (yes) => useApp.getState().dialog.resolve(yes);
window.toast = () => { const t = useApp.getState().toast; return t ? { msg: t.msg, err: !!t.err } : null; };
/** The open menu's labels; a submenu as [its label, ...its items]. */
window.menuLabels = () => [...document.querySelector(".nav-menu").querySelectorAll(":scope > button")].map((b) => {
  const label = b.querySelector("span").textContent;
  if (b.querySelector("kbd").textContent !== "›") return label;
  b.click();
  return [label, ...[...[...document.querySelectorAll(".nav-menu")].at(-1).querySelectorAll("button > span")].map((x) => x.textContent)];
});
window.tab = () => { const d = useDB.getState(), t = d.tabs.find((x) => x.id === d.active); return t && { kind: t.kind, conn: t.conn, database: t.database, schema: t.schema, table: t.table, page: t.page, title: t.title, sql: t.sql }; };
window.rows = () => [...document.querySelectorAll(".dbx-node")].map((n) => ({ name: n.querySelector(".grow")?.textContent ?? n.textContent, n: n.querySelector(".dbx-n")?.textContent, folder: n.hasAttribute("aria-expanded"), schema: n.classList.contains("schema") }));
window.node = (name) => { const n = [...document.querySelectorAll(".dbx-node")].find((x) => x.querySelector(".grow")?.textContent === name); if (!n) throw new Error("no row " + name); return n; };
window.ready = true;
`;

const vite = await createServer({
  logLevel: "error", appType: "custom", cacheDir: join(tmp, "vite"),
  server: { port: 0, strictPort: false, host: "127.0.0.1", hmr: false, watch: null },
  plugins: [{
    name: "schema-folders", enforce: "pre",
    resolveId: (id) => (id === "virtual:schema-folders" ? id : undefined),
    load: (id) => (id === "virtual:schema-folders" ? PAGE : undefined),
    // SchemaList and TablePage aren't exported: only this page needs them.
    transform: (code, id) => (id.split("?")[0].endsWith("/screens/Database.tsx") ? code + "\nexport { SchemaList, TablePage };\n" : undefined),
    configureServer: (s) => {
      s.middlewares.use((req, res, next) => {
        const path = req.url.split("?")[0];
        if (path === "/tree") {
          void s.transformIndexHtml(req.url, `<!doctype html><html data-theme="light"><body><div id="root"></div><script type="module" src="/@id/virtual:schema-folders"></script></body></html>`)
            .then((html) => { res.setHeader("Content-Type", "text/html"); res.end(html); }, next);
          return;
        }
        if (!path.startsWith("/api/")) { next(); return; }
        let raw = "";
        req.on("data", (c) => { raw += c; });
        req.on("end", () => {
          const body = raw ? JSON.parse(raw) : {};
          calls.push({ path, method: req.method, ...body });
          const bad = refuse && path === "/api/db/objects" ? [500, { error: "no luck" }] : deny && path === "/api/db/exec" ? [403, { error: "forbidden", function: "write" }] : undefined;
          // Late, so two folders can be opened before the first answer.
          setTimeout(() => { res.statusCode = bad?.[0] ?? 200; res.setHeader("Content-Type", "application/json"); res.end(JSON.stringify(bad?.[1] ?? answer(path, body, req.method))); }, 60);
        });
      });
    },
  }],
});

// ---- a headless Chrome, driven over its DevTools protocol (no package for it here)
let chrome;
async function openPage(url) {
  chrome = spawn(CHROME, ["--headless=new", "--remote-debugging-port=0", `--user-data-dir=${join(tmp, "chrome")}`, "--no-first-run", "--no-default-browser-check", "--disable-gpu", "--window-size=900,1000", "about:blank"], { stdio: ["ignore", "ignore", "pipe"] });
  const port = await new Promise((done, fail) => {
    let err = "";
    chrome.stderr.on("data", (d) => { err += d; const m = /DevTools listening on ws:\/\/[^:]+:(\d+)/.exec(err); if (m) done(m[1]); });
    chrome.on("error", fail);
    chrome.on("exit", () => fail(new Error("Chrome ended: " + err)));
    setTimeout(() => fail(new Error("Chrome didn't start: " + err)), 30000).unref();
  });
  const page = (await (await fetch(`http://127.0.0.1:${port}/json/list`)).json()).find((t) => t.type === "page");
  const ws = new WebSocket(page.webSocketDebuggerUrl);
  await new Promise((done, fail) => { ws.onopen = done; ws.onerror = () => fail(new Error("no DevTools connection")); });
  let seq = 0;
  const waiting = new Map();
  ws.onmessage = (m) => {
    const d = JSON.parse(m.data);
    if (d.method === "Runtime.exceptionThrown") { ok(false, "the page threw: " + (d.params.exceptionDetails.exception?.description ?? d.params.exceptionDetails.text)); return; }
    waiting.get(d.id)?.(d); waiting.delete(d.id);
  };
  const send = (method, params = {}) => new Promise((done, fail) => { const id = ++seq; waiting.set(id, (d) => (d.error ? fail(new Error(d.error.message)) : done(d.result))); ws.send(JSON.stringify({ id, method, params })); });
  await send("Runtime.enable");
  await send("Page.navigate", { url });
  return {
    run: async (expression) => {
      const r = await send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
      if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
      return r.result.value;
    },
  };
}

try {
  await vite.listen();
  const page = await openPage(`http://127.0.0.1:${vite.httpServer.address().port}/tree`);
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  /** Waits for an expression of the page to hold. */
  const until = async (expr, ms = 5000) => {
    for (const end = Date.now() + ms; Date.now() < end; await sleep(30)) if (await page.run(expr).catch(() => false)) return;
    throw new Error("never held: " + expr + " — rows: " + JSON.stringify(await page.run("window.rows?.()").catch(() => undefined)));
  };
  await until("window.ready === true", 60000);
  const q = JSON.stringify;
  const rows = () => page.run("rows()");
  const folders = async () => (await rows()).filter((r) => r.folder).map((r) => r.name + (r.n === undefined ? "" : " " + r.n));
  /** The rows inside an open folder. */
  const inside = async (name) => { const all = await rows(), i = all.findIndex((r) => r.folder && r.name === name), rest = all.slice(i + 1), end = rest.findIndex((r) => r.folder || r.schema); return (end < 0 ? rest : rest.slice(0, end)).map((r) => r.name); };
  const click = async (name) => { await page.run(`node(${q(name)}).click()`); await sleep(50); };
  const draw = async (id, needle = "") => { await page.run(`draw(${q(id)}, ${q(needle)})`); await until(`drawn === ${q(id + "/" + needle)} && rows().length > 0`); };
  const read = (conn, schema) => calls.filter((c) => c.path === "/api/db/objects" && c.connection === conn && (!schema || c.schema === schema)).length;
  const loaded = (name) => until(`rows().some((r) => r.folder && r.name === ${q(name)} && r.n !== undefined)`);
  const tabAfter = async (name) => { const was = q(await page.run("tab()") ?? null); await click(name); await until(`JSON.stringify(tab() ?? null) !== ${q(was)}`); return page.run("tab()"); };
  const LAZY = ["Indexes", "Triggers", "Functions", "Procedures", "Sequences"];

  // ---- checks
  // AC1
  await draw("pg");
  await click("public");
  same(await folders(), ["Tables 3", "Views 1", "Materialized Views 1", "Foreign Tables 1", ...LAZY], "AC1 PostgreSQL: the nine folders in order, with the count of those the tree fills");
  ok(!(await rows()).some((r) => /Functions & more/.test(r.name)), "AC1 no Functions & more");
  for (const f of ["Tables", "Views", "Materialized Views", "Foreign Tables"]) await click(f);
  same([await inside("Tables"), await inside("Views"), await inside("Materialized Views"), await inside("Foreign Tables")], [["events", "orders", "users"], ["active_users"], ["sales_by_day"], ["remote_stock"]], "AC1 each object is in its own folder, a partitioned table in Tables");
  for (const f of ["Tables", "Views", "Materialized Views", "Foreign Tables"]) await click(f);
  await click("public");
  await click("audit");
  same(await folders(), ["Tables 1", ...LAZY], "AC1 a folder of the tree with nothing in it isn't shown");
  await click("audit");
  same(read("pg"), 0, "AC3 opening a schema, or a folder of the tree, reads no API-DB-OBJECTS");

  // AC3
  await click("public");
  await page.run(`node("Indexes").click(); node("Functions").click()`); // both before the first answer
  await loaded("Indexes");
  same([read("pg", "public"), read("pg")], [1, 1], "AC3 two lazy folders opened at once: one call, for that schema");
  same(await folders(), ["Tables 3", "Views 1", "Materialized Views 1", "Foreign Tables 1", "Indexes 2", "Triggers 1", "Functions 1", "Procedures 1", "Sequences 1"], "AC3 every lazy folder has its count once read");
  for (const f of ["Triggers", "Procedures", "Sequences"]) await click(f);
  same([await inside("Indexes"), await inside("Triggers"), await inside("Functions"), await inside("Procedures"), await inside("Sequences")], [["orders_pkey", "users_email"], ["touch"], ["add_tax"], ["close_day"], ["orders_id_seq"]], "AC3 each lazy folder holds its kind");
  await click("Indexes"); await click("Indexes"); await click("public"); await click("public");
  await sleep(200);
  same(read("pg", "public"), 1, "AC3 the other lazy folders, and closing and opening again, call nothing more");
  const menu = (name) => page.run(`node(${q(name)}).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 20, clientY: 20 }))`);
  const pick = (label) => page.run(`[...document.querySelectorAll(".nav-menu button")].find((b) => b.querySelector("span").textContent === ${q(label)}).click()`);
  const refresh = async (schema) => { await menu(schema); await pick("Refresh"); };
  OBJECTS.pg = [...OBJECTS.pg, { name: "orders_paid", kind: "index", of: "orders", key: "17" }];
  await refresh("public");
  await until(`rows().some((r) => r.name === "Indexes" && r.n === "3")`);
  await sleep(200);
  same([read("pg", "public"), (await inside("Indexes")).includes("orders_paid")], [2, true], "AC3 Refresh reads them again, once, and shows what is new");

  // AC4
  for (const [name, kind] of [["orders_pkey", "index"], ["touch", "trigger"], ["add_tax", "function"], ["close_day", "procedure"], ["orders_id_seq", "sequence"]]) {
    const t = await tabAfter(name), asked = calls.findLast((c) => c.path === "/api/db/object-ddl");
    same([t.kind, t.conn, t.database, t.title, t.sql], ["query", "pg", "app", `${name} (${kind})`, `-- DDL of ${kind} ${name}`], `AC4 a ${kind}: its DDL in a query tab`);
    same([asked.connection, asked.database, asked.schema, asked.object], ["pg", "app", "public", OBJECTS.pg.find((o) => o.name === name)], `AC4 a ${kind}: API-DB-OBJECT-DDL is asked for it`);
  }
  for (const f of ["Tables", "Views", "Materialized Views", "Foreign Tables"]) await click(f);
  for (const name of ["orders", "active_users", "sales_by_day", "remote_stock"]) {
    const t = await tabAfter(name);
    same([t.kind, t.conn, t.database, t.schema, t.table, t.page], ["table", "pg", "app", "public", name, "data"], `AC4 ${name}: its data in a table tab`);
  }

  // US-P6.1.4
  const twist = async (name) => { await page.run(`node(${q(name)}).querySelector(".dbx-twist").click()`); await sleep(50); };
  const shown = (name) => until(`rows().some((r) => r.name === ${q(name)})`);
  const bounds = () => page.run(`[...document.querySelectorAll(".dbx-bound")].map((b) => [b.closest(".dbx-node").querySelector(".grow").textContent, b.textContent, b.closest(".dbx-node").title])`);
  const asked = () => calls.filter((c) => c.path === "/api/db/objects" && c.table).map((c) => [c.connection, c.database, c.schema, c.table]);
  same([await page.run(`[...document.querySelectorAll(".dbx-twist")].map((x) => x.closest(".dbx-node").querySelector(".grow").textContent)`), asked()], [["events"], []], "US-P6.1.4 AC1 only the partitioned table has an arrow, and nothing is read before it opens");
  const tabBefore = await page.run("tab()");
  await twist("events");
  await shown("events_2025");
  same(await inside("Tables"), ["events", "events_2024", "events_2025", "events_2026", "events_rest", "orders", "users"], "US-P6.1.4 AC1 its partitions are under it");
  same(asked(), [["pg", "app", "public", "events"]], "US-P6.1.4 AC1 API-DB-OBJECTS is called once, with table");
  same(await page.run("tab()"), tabBefore, "US-P6.1.4 AC1 the arrow opens no tab");
  same(await bounds(), [["events_2024", "FROM (2024) TO (2025)", "app.audit.events_2024 (partition FOR VALUES FROM (2024) TO (2025))"], ["events_2025", "FROM (2025) TO (2026)", "app.public.events_2025 (partition FOR VALUES FROM (2025) TO (2026))"], ["events_2026", "FROM (2026) TO (2027)", "app.public.events_2026 (partition FOR VALUES FROM (2026) TO (2027))"], ["events_rest", "DEFAULT", "app.public.events_rest (partition DEFAULT)"]], "US-P6.1.4 AC1 each with its bound");
  await twist("events_2026");
  await shown("events_2026_a");
  same([(await inside("Tables")).slice(3, 5), (await bounds())[3].slice(0, 2), asked().at(-1)], [["events_2026", "events_2026_a"], ["events_2026_a", "FROM (0) TO (1000)"], ["pg", "app", "public", "events_2026"]], "US-P6.1.4 AC2 a partition with partitions opens one level more");
  ok(await page.run(`node("events_2026_a").getBoundingClientRect().left > node("events_2026").getBoundingClientRect().left && node("events_2026").getBoundingClientRect().left > node("events").getBoundingClientRect().left`), "US-P6.1.4 AC2 each level is further in");
  await twist("events"); await twist("events");
  await sleep(200);
  same(asked().length, 2, "US-P6.1.4 AC1 closing and opening again calls nothing more");
  PARTS.events = [...PARTS.events, part("events_2027", "FOR VALUES FROM (2027) TO (2028)")];
  await refresh("public");
  await shown("events_2027");
  await shown("events_2026_a");
  same(asked().slice(2).map((c) => c[3]), ["events", "events_2026"], "US-P6.1.4 AC1 Refresh reads the open ones again, once");
  for (const [schema, name] of [["public", "events_2025"], ["audit", "events_2024"], ["public", "events_2026_a"]]) {
    const t = await tabAfter(name);
    same([t.kind, t.conn, t.database, t.schema, t.table, t.page], ["table", "pg", "app", schema, name, "data"], `US-P6.1.4 AC3 ${name}: its data in a table tab`);
    await menu(name);
    ok(!(await page.run(`[...document.querySelectorAll(".nav-menu button")].map((b) => b.querySelector("span")?.textContent)`)).includes("Diagram of this table"), `US-P6.1.4 AC3 ${name}: no diagram of a table the diagram can't draw`);
    await pick("Structure");
    await until(`tab().page === "structure"`);
    const u = await page.run("tab()");
    same([u.kind, u.schema, u.table], ["table", schema, name], `US-P6.1.4 AC3 ${name}: its structure`);
  }

  // The sidebar's filter: the tree's folders that match, open; no lazy one.
  const before = read("pg");
  await draw("pg", "orders");
  await until(`rows().filter((r) => r.folder).length === 1`);
  same([await folders(), await inside("Tables"), read("pg")], [["Tables 1"], ["orders"], before], "the filter opens the folders with a match and reads nothing");

  // AC2
  await draw("my");
  await click("shop");
  same(await folders(), ["Tables 1", "Views 1", "Indexes", "Triggers", "Functions", "Procedures"], "AC2 MySQL: its six folders");
  await click("Procedures");
  await loaded("Procedures");
  same([await folders(), read("my")], [["Tables 1", "Views 1", "Indexes 2", "Triggers 1", "Functions 1", "Procedures 1"], 1], "AC2 MySQL: the same six once read, one call");
  await draw("lite");
  same(await folders(), ["Tables 1", "Views 1", "Indexes", "Triggers"], "AC2 SQLite: its four folders");
  refuse = true;
  await click("Indexes");
  await until(`rows().some((r) => r.name === "Couldn't read them")`);
  refuse = false;
  await click("Indexes"); await click("Indexes");
  await loaded("Indexes");
  same([await folders(), read("lite")], [["Tables 1", "Views 1", "Indexes 2", "Triggers 1"], 2], "AC3 after a failure, opening the folder again reads again");

  // Decision: ClickHouse keeps its flat list.
  await draw("ch");
  await click("stats");
  same([await folders(), (await rows()).map((r) => r.name), read("ch")], [[], ["stats", "hits", "hits_mv"], 0], "ClickHouse keeps its flat list");

  // US-P6.1.5: the folders of public opened above are still open.
  await draw("pg");
  const labels = async (name) => { await menu(name); return page.run("menuLabels()"); };
  const generated = async (name) => { await menu(name); await pick("Generate SQL"); await until(`menuLabels()[0] === "SELECT"`); return page.run("menuLabels()"); };
  const sqlOf = async (name, label) => { const was = q(await page.run("tab()")); await menu(name); await pick(label); await until(`JSON.stringify(tab()) !== ${q(was)}`); return (await page.run("tab()")).sql; };
  const START = ["Open", "Structure", "DDL", "Generate SQL", "Diagram of public", "Diagram of this table", "New query (SELECT …)"];
  const SCHEMA = ["Schema", "Dump public to SQL…", "Transfer public to…", "Compare public with…", "Search data in public…"];
  const SCHEMA_TABLE = [...SCHEMA.slice(0, 3), "Compare data with…", ...SCHEMA.slice(3)];
  const END = ["Export…", "Copy name"];
  same(await labels("orders"), [...START, "New table…", ["Data", "Import into orders…", "Generate data in orders…", "Subset of orders…", "Mask columns of orders…"], SCHEMA_TABLE, ...END, "Empty the table…", "Drop table…"], "US-P6.1.5 AC3 a table's menu, as before");
  same(await generated("orders"), ["SELECT", "INSERT", "UPDATE", "DELETE"], "US-P6.1.5 AC3 a table's Generate SQL, as before");
  same([await sqlOf("orders", "Empty the table…"), await sqlOf("orders", "Drop table…")], ['TRUNCATE TABLE "public"."orders";', 'DROP TABLE "public"."orders";'], "US-P6.1.5 AC3 a table's Empty and Drop, as before");
  same(await labels("active_users"), [...START, "New table…", SCHEMA, ...END, "Drop view…"], "US-P6.1.5 AC3 a view's menu, as before");
  same([await generated("active_users"), await sqlOf("active_users", "Drop view…")], [["SELECT"], 'DROP VIEW "public"."active_users";'], "US-P6.1.5 AC3 a view's Generate SQL and Drop, as before");

  same(await labels("sales_by_day"), [...START, "Refresh materialized view", "New table…", SCHEMA, ...END, "Drop materialized view…"], "US-P6.1.5 AC1 a materialized view's menu has Refresh");
  same(await sqlOf("sales_by_day", "Drop materialized view…"), 'DROP MATERIALIZED VIEW "public"."sales_by_day";', "US-P6.1.5 a materialized view's Drop names what it is");
  const REFRESH = 'REFRESH MATERIALIZED VIEW "public"."sales_by_day";';
  const ran = () => calls.filter((c) => c.path === "/api/db/exec").map((c) => [c.connection, c.database, c.sql]);
  const refreshView = async (yes) => { await menu("sales_by_day"); await pick("Refresh materialized view"); await until("!!dialog()"); const d = await page.run("dialog()"), n = ran().length; await page.run(`answer(${yes})`); return [d.code, n]; };
  same([await refreshView(false), (await sleep(200), ran())], [[[REFRESH], 0], []], "US-P6.1.5 AC1 it asks first, with the statement; Cancel runs nothing");
  same(await refreshView(true), [[REFRESH], 0], "US-P6.1.5 AC1 nothing runs before the answer");
  await until(`toast()?.msg === "Refreshed sales_by_day"`);
  same(ran(), [["pg", "app", REFRESH]], "US-P6.1.5 AC1 confirmed: API-DB-EXEC runs it once, in its database");
  deny = true;
  await refreshView(true);
  await until("toast()?.err === true");
  ok(/^Couldn't refresh sales_by_day: forbidden\b/.test((await page.run("toast()")).msg), "US-P6.1.5 AC1 a read-only profile: the server's refusal is shown");
  deny = false; execError = "must be owner of materialized view sales_by_day";
  await refreshView(true);
  await until(`toast()?.msg === ${q("Couldn't refresh sales_by_day: " + execError)}`);
  ok(true, "US-P6.1.5 AC1 the database's own error is shown");

  const FOREIGN = (name) => [...START, "New table…", ["Data", `Subset of ${name}…`, `Mask columns of ${name}…`], SCHEMA_TABLE, ...END, "Drop foreign table…"];
  same(await labels("remote_stock"), FOREIGN("remote_stock"), "US-P6.1.5 AC2 a foreign table's menu writes no rows");
  same([await generated("remote_stock"), await sqlOf("remote_stock", "Drop foreign table…")], [["SELECT"], 'DROP FOREIGN TABLE "public"."remote_stock";'], "US-P6.1.5 AC2 a foreign table's Generate SQL has no INSERT, UPDATE or DELETE");
  PARTS.events = [...PARTS.events, part("events_far", "FOR VALUES FROM (2028) TO (2029)", { type: "foreign" })];
  await refresh("public");
  await shown("events_far");
  same(await labels("events_far"), FOREIGN("events_far").filter((l) => l !== "Diagram of this table"), "US-P6.1.5 AC2 nor does the menu of a partition that is a foreign table");

  /** What a table's grid offers on a cell of its first row: the bars' buttons, the cell's menu, and an input after a double click. */
  const grid = async (name, id = "pg") => {
    await draw(id);
    await click(name);
    await until(`tab().table === ${q(name)}`);
    await page.run("drawTab()");
    const cell = `document.querySelector(".dbx-grid tbody tr[data-row-h] td:nth-child(3)")`;
    await until(`${cell}?.textContent === "5"`);
    await page.run(`${cell}.click()`);
    await sleep(50);
    const buttons = await page.run(`[...document.querySelectorAll(".dbx-bar button, .dbx-selbar button")].map((b) => b.textContent.trim())`);
    await page.run(`${cell}.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 20, clientY: 20 }))`);
    const items = await page.run("menuLabels()");
    await page.run(`${cell}.dispatchEvent(new MouseEvent("dblclick", { bubbles: true, cancelable: true }))`);
    await sleep(100);
    return [["Row", "Delete row", "Duplicate", "Delete"].filter((b) => buttons.includes(b)), ["Edit", "Set NULL", "Duplicate as a new row", "Delete row"].filter((i) => items.includes(i)), await page.run(`!!document.querySelector(".dbx-cell-in")`), await page.run(`[...document.querySelectorAll(".dbx-bar .chip")].map((c) => c.textContent)`)];
  };
  same(await grid("orders"), [["Row", "Delete row", "Duplicate", "Delete"], ["Edit", "Set NULL", "Duplicate as a new row", "Delete row"], true, []], "US-P6.1.5 AC3 a table's grid is still edited");
  same(await grid("remote_stock"), [[], [], false, ["foreign table — read only"]], "US-P6.1.5 AC2 a foreign table's grid adds, edits and deletes nothing");

  // US-P6.2.2
  await draw("sys");
  same((await rows()).map((r) => r.name), ["public", "information_schema", "pg_catalog"], "US-P6.2.2 AC3 the system schemas are last, and closed");
  same(await page.run(`rows().map((r) => { const n = node(r.name); return [n.querySelector(".chip")?.textContent ?? null, getComputedStyle(n).color === getComputedStyle(n.querySelector(".dbx-n")).color]; })`), [[null, false], ["system", true], ["system", true]], "US-P6.2.2 AC3 only they are muted and labelled system");
  await menu("pg_catalog");
  same(await page.run("menuLabels()"), ["New query here", "Diagram", "Refresh"], "US-P6.2.2 AC3 a system schema's menu writes nothing");
  const opened = await page.run(`(async () => {
    const start = performance.now(), spent = () => performance.now() - start;
    const drawn = async (f) => { while (!f() && spent() < 10000) await new Promise((r) => requestAnimationFrame(r)); };
    node("pg_catalog").click();
    await drawn(() => rows().some((r) => r.name === "Views"));
    node("Tables").click(); node("Views").click();
    await drawn(() => rows().length >= 210);
    return { ms: Math.round(spent()), names: rows().map((r) => r.name) };
  })()`);
  ok(opened.ms < 1000 && ["pg_class", "pg_t98", "pg_v0", "pg_v99"].every((n) => opened.names.includes(n)), `US-P6.2.2 AC4 pg_catalog's Tables and Views, 200 relations, are shown within 1 s: ${opened.ms} ms`);
  same(read("sys"), 0, "US-P6.2.2 nothing of a system schema is read before a lazy folder opens");
  const READS = (schema) => ["Open", "Structure", "DDL", "Generate SQL", `Diagram of ${schema}`, "Diagram of this table", "New query (SELECT …)", "Export…", "Copy name"];
  /** Whether a table's Structure page has Edit structure. */
  const editsStructure = async (name, id) => {
    await draw(id);
    await menu(name);
    await pick("Structure");
    await until(`tab().table === ${q(name)} && tab().page === "structure"`);
    await page.run("drawTab()");
    await until(`[...document.querySelectorAll("h3")].some((x) => x.textContent.startsWith("Columns"))`);
    return page.run(`[...document.querySelectorAll("button")].some((b) => b.textContent.trim() === "Edit structure")`);
  };
  same(await labels("pg_v0"), READS("pg_catalog"), "US-P6.2.2 AC3 a system view's menu has no Drop");
  for (const [id, schema, name] of [["sys", "pg_catalog", "pg_class"], ["mysys", "mysql", "user"], ["chsys", "system", "query_log"]]) {
    await draw(id);
    if (id !== "sys") await click(schema);
    if (id === "mysys") await click("Tables");
    same([await labels(name), await generated(name)], [READS(schema), ["SELECT"]], `US-P6.2.2 AC3 ${schema}.${name}: no Insert, Update, Delete, Truncate or Drop in its menu`);
    const [bars, items, input, chips] = await grid(name, id);
    same([bars, items, input, chips.includes("system table — read only")], [[], [], false, true], `US-P6.2.2 AC3 ${schema}.${name}: its grid adds, edits and deletes nothing`);
    same(await editsStructure(name, id), false, `US-P6.2.2 AC3 ${schema}.${name}: no Edit structure`);
  }
  same(await editsStructure("orders", "pg"), true, "US-P6.2.2 AC3 a user's table keeps Edit structure");

  // US-P6.2.1
  const button = (text, within = "document") => `[...${within}.querySelectorAll("button")].find((b) => b.textContent.trim() === ${q(text)})`;
  const rowOf = (name) => `[...document.querySelectorAll(".dbadmin-conns tbody tr")].find((r) => r.querySelector("b").textContent === ${q(name)})`;
  const nameField = `document.querySelector("input[placeholder='Staging database'], input[placeholder='local.sqlite']")`;
  const edit = async (name) => { await until(`!!${rowOf(name)} && !${nameField}`); await page.run(`${button("Edit", rowOf(name))}.click()`); await until(`${nameField}?.value === ${q(name)}`); };
  const closeForm = async () => { await page.run(`${button("Cancel")}.click()`); await until(`!${nameField}`); };
  const state = () => page.run("systemSwitch() ? systemSwitch().checked : null");
  /** Saves the form; what API-CONN-SAVE was sent. */
  const saveForm = async () => {
    await page.run(`${button("Save")}.click()`);
    await until(`!${nameField}`);
    const c = calls.findLast((x) => x.path.startsWith("/api/connections") && x.method !== "GET");
    return [c.method, c.path, c.showSystem];
  };
  await page.run("drawAdmin()");
  const states = {};
  for (const c of [...CONNECTIONS]) { await edit(c.name); states[c.name] = await state(); await closeForm(); }
  same(states, { "pg-old": false, "pg-on": true, mysql: false, clickhouse: false, sqlite: null, mongodb: null, redis: null, elasticsearch: null, s3: null }, "US-P6.2.1 AC1 the switch is on PostgreSQL, MySQL and ClickHouse only, as saved, off for a connection from before it");
  await edit("pg-old");
  await page.run("systemSwitch().click()");
  same([await state(), await saveForm()], [true, ["PUT", "/api/connections/pg-old", true]], "US-P6.2.1 AC1 turned on and saved: API-CONN-SAVE is sent showSystem");
  await edit("pg-old");
  same([await state(), await saveForm()], [true, ["PUT", "/api/connections/pg-old", true]], "US-P6.2.1 AC1 opened again it is on, and saving something else keeps it");
  await edit("pg-old");
  await page.run("systemSwitch().click()");
  same([await state(), await saveForm()], [false, ["PUT", "/api/connections/pg-old", false]], "US-P6.2.1 AC1 turned off and saved");
  await page.run(`${button("New connection…")}.click()`);
  await until(`!!document.querySelector(".dbx-pick[title='PostgreSQL']")`);
  await page.run(`document.querySelector(".dbx-pick[title='PostgreSQL']").click()`);
  await until(`!!${nameField}`);
  same([await state(), await saveForm()], [false, ["POST", "/api/connections", false]], "US-P6.2.1 AC1 a new PostgreSQL connection has it off");
} catch (e) {
  console.error(e);
  failed++;
} finally {
  if (chrome && chrome.exitCode === null) { const gone = new Promise((r) => chrome.once("exit", r)); chrome.kill(); await gone; }
  await vite.close();
  rmSync(tmp, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
}
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);
