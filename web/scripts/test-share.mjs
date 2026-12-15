// Whether the Share button shows (src/lib/share.ts, US-P4.1.1 AC1, AC2): the server-wide switch and the grants of API-PERM-ME.
// The snapshot a Share sends and the JSON view of its page (US-P4.2.1 AC1, AC2, AC3).
// Opening a link (US-P4.2.2 AC1, AC2, AC5): the login page and back, a public link signed out, why there is no public link.
// My shares (US-P4.2.3 AC1, AC2): each line's kind, visibility, connection, last opened; the list and Remove calls.
// Live ref links (US-P4.3.1 AC1, AC4): the warning before one is made, a page with no box for the SQL.
// Ref page notes (US-P4.3.2 AC2, AC3): when the rows were fetched, and that they were cut at the cap.
// My shares expiry (US-P7.2.2 AC1, AC2): the date, the mark under 3 days, the renew call and its days.
// Sharing to picked people (US-P7.3.1 AC1, AC3): the audience and emails sent, the emails a refusal lists.
// Run from web/: npm run test:share  (exit 1 on a failed check)
import { readFileSync } from "node:fs";
import { createServer } from "vite";

const vite = await createServer({
  configFile: false, logLevel: "error", appType: "custom",
  optimizeDeps: { noDiscovery: true, include: [] },
  server: { middlewareMode: true, hmr: false, ws: false, watch: null },
});
let failed = 0;
const ok = (cond, what) => { console.log(cond ? "ok  " : "FAIL", what); if (!cond) failed++; };
try {
  const S = await vite.ssrLoadModule("/src/lib/share.ts");
  const permissions = [
    { connection: "staging", functions: ["query", "share_public"] },
    { connection: "production", functions: ["query", "share"] },
    { connection: "other", functions: ["query"] },
  ];
  const off = { shareEnabled: false, permissions };
  const on = { shareEnabled: true, permissions };

  ok(!S.canShare(off, "staging"), "switch off: no Share button, even with share_public");
  ok(!S.canShare(off, "production"), "switch off: no Share button with share");
  ok(!S.canShare(undefined, "staging"), "permissions not loaded yet: no Share button");
  ok(S.canShare(on, "staging"), "switch on, share_public: Share button");
  ok(S.canShare(on, "staging", true), "share_public: a public link");
  ok(S.canShare(on, "production"), "share: a private link");
  ok(!S.canShare(on, "production", true), "share without share_public: no public link");
  ok(!S.canShare(on, "other"), "no share function: no Share button");

  // US-P4.2.1 AC1: the 3 picked rows in the order on screen, every column in the grid's order.
  const columns = [{ name: "id", type: "int" }, { name: "email", type: "text" }, { name: "plan", type: "text" }];
  const rows = [[1, "a@x.io", "free"], [2, "b@x.io", "pro"], [3, "c@x.io", "team"], [4, "d@x.io", null]];
  const snap = S.snapshotOf(columns, rows, [2, 0, 3], () => false);
  ok(JSON.stringify(snap.columns.map((c) => c.name)) === '["id","email","plan"]', "snapshot: the columns in the grid's order");
  ok(JSON.stringify(snap.rows) === JSON.stringify([rows[2], rows[0], rows[3]]), "snapshot: exactly the 3 picked rows, in the order on screen");
  ok(snap.masked.length === 0, "snapshot: nothing blurred, nothing masked");

  // AC2: the JSON view is an array of 3 objects keyed by the column names.
  const objs = S.snapshotJSON(snap);
  ok(objs.length === 3 && objs.every((o) => JSON.stringify(Object.keys(o)) === '["id","email","plan"]'), "JSON view: 3 objects keyed by the column names");
  ok(objs[0].id === 3 && objs[0].email === "c@x.io" && objs[2].plan === null, "JSON view: each object holds its row's values");

  // AC3: a blurred column's values never leave the browser; the page shows dots for them.
  const blurred = S.snapshotOf(columns, rows, [0, 1, 2], (j) => columns[j].name === "email");
  ok(!JSON.stringify(blurred).includes("@x.io"), "blurred column: its values are not in the snapshot sent");
  ok(blurred.rows.every((r) => r[1] === S.MASKED) && blurred.masked.join() === "email", "blurred column: •••••• in its place, named in masked");
  ok(S.snapshotJSON(blurred)[0].email === "••••••", "JSON view: •••••• for a blurred column");

  ok(S.shareURL("https://db.example.com", "abc_-9") === "https://db.example.com/share/abc_-9", "link: the token in the path, no query string");

  // US-P4.2.2 AC5: without share_public there is no public link, and the modal says why (test-share-dialog.mjs).
  ok(/share_public/.test(S.publicShareBlocked(on, "production") ?? "") && S.publicShareBlocked(on, "staging") === undefined, "share without share_public: why there is no public link");

  // AC1: the login page, then back to the link; the token goes after #, never in a query string.
  ok(S.loginURL("/share/abc_-9") === "/login.html#next=%2Fshare%2Fabc_-9", "login address: the share path after #");
  const login = readFileSync(new URL("../public/login.html", import.meta.url), "utf8");
  const m = login.match(/const next = (\(\(\) => \{[\s\S]*?\}\)\(\));/);
  ok(!!m, "login.html: where it goes after sign-in");
  if (m) {
    const nextOf = (loc) => new Function("location", "URLSearchParams", `return ${m[1]};`)(loc, URLSearchParams);
    ok(nextOf({ search: "", hash: "#next=%2Fshare%2Fabc_-9" }) === "/share/abc_-9", "login.html: back to the share link after sign-in");
    ok(nextOf({ search: "", hash: "#next=%2F%2Fevil.example" }) === "/", "login.html: an address off this server is refused");
    ok(nextOf({ search: "?next=%2Fshares", hash: "" }) === "/shares", "login.html: ?next= still works");
  }

  // AC1, AC2 in the browser runtime: on a share page, signed out.
  const replaced = [];
  let shareStatus = 200;
  globalThis.location = { pathname: "/share/tok", search: "", hash: "", origin: "http://db.local", replace: (u) => replaced.push(u) };
  const res = (status, body) => ({ ok: status < 300, status, json: async () => body, text: async () => JSON.stringify(body) });
  globalThis.fetch = async (path) => {
    if (path === "/api/auth/me") return res(401, { error: "unauthorized" });
    if (path === "/api/shares/tok") return shareStatus === 200
      ? res(200, { kind: "snapshot", public: true, createdAt: 1, columns, rows: [[1, "a@x.io", "free"]], masked: [] })
      : res(401, { error: "sign in to open this link" });
    return res(404, { error: "not found" });
  };
  const W = await vite.ssrLoadModule("/src/lib/wails-http.ts");
  const opened = await W.Call.ByName("ShareOpen", "tok");
  ok(opened?.rows?.length === 1 && replaced.length === 0, "public link signed out: the rows, no login page");
  shareStatus = 401;
  const err = await W.Call.ByName("ShareOpen", "tok").then(() => undefined, (e) => e);
  ok(err?.status === 401 && replaced.join() === "/login.html#next=%2Fshare%2Ftok", "private link signed out: the login page, then back to the link");

  // US-P4.2.3 AC1: a My shares line shows the kind, visibility, connection and when it was last opened.
  const when = (ms) => `t${ms}`;
  const base = { id: "s1", kind: "snapshot", public: false, visibility: "private", connection: "c1", connectionName: "staging", rows: 3, createdAt: 1, openedAt: 0 };
  const never = S.myShareRow(base, when);
  ok(never.kind === "Snapshot" && never.visibility === "Private" && never.connection === "staging", "My shares: kind, visibility and connection name");
  ok(never.opened === "Never", "My shares: a link never opened says Never");
  const openedRow = S.myShareRow({ ...base, public: true, visibility: "public", openedAt: 42 }, when);
  ok(openedRow.visibility === "Public" && openedRow.opened === "t42", "My shares: a public link, when it was last opened");
  ok(never.action === "Remove" && S.myShareRow({ ...base, kind: "ref" }, when).action === "Stop", "My shares: Remove for a snapshot, Stop for a ref");
  ok(S.myShareRow({ ...base, connectionName: "" }, when).connection === "c1", "My shares: the connection id when it has no name");

  // AC1, AC2: the list is API-SHARE-LIST, Remove is API-SHARE-DELETE on the share's id.
  const calls = [];
  globalThis.fetch = async (path, init) => {
    calls.push(`${init?.method} ${path}`);
    if (path === "/api/shares") return res(200, [base]);
    if (path.startsWith("/api/shares/")) return res(200, { ok: true });
    return res(404, { error: "not found" });
  };
  const listed = await W.Call.ByName("ShareList");
  await W.Call.ByName("ShareDelete", "s 1");
  ok(listed?.length === 1 && listed[0].id === "s1", "My shares: the list from the server");
  ok(calls.join() === "GET /api/shares,DELETE /api/shares/s%201", "My shares: GET /api/shares, then DELETE /api/shares/<id>");

  // US-P7.2.2 AC1: each line has its expiry; a link with less than 3 days left is marked, an expired one says so.
  const DAY = 24 * 60 * 60 * 1000, now = 1700000000000;
  const expiry = (left) => S.myShareRow({ ...base, expiresAt: now + left }, when, now);
  ok(expiry(7 * DAY).expires === `t${now + 7 * DAY}`, "My shares: when a link expires");
  ok(!expiry(3 * DAY).soon && expiry(3 * DAY - 1).soon && expiry(1).soon, "My shares: marked under 3 days left, not at 3 days");
  ok(expiry(0).expired && !expiry(0).soon && !expiry(1).expired, "My shares: a link past its expiry is expired, not expiring soon");
  const mine = readFileSync(new URL("../src/screens/MyShares.tsx", import.meta.url), "utf8");
  ok(/<th>Expires<\/th>/.test(mine) && /\{row\.expires\}/.test(mine) && /row\.soon \?[^\n]*chip sm warn/.test(mine), "My shares: the screen shows the date and the mark");

  // AC2: Renew is API-SHARE-RENEW on the share's id with the days picked: 1, 7, 30 or 90.
  const renews = [];
  globalThis.fetch = async (path, init) => { renews.push(`${init?.method} ${path} ${init?.body}`); return res(200, { expiresAt: 5 }); };
  const renewed = await W.Call.ByName("ShareRenew", "s 1", 30);
  ok(renewed?.expiresAt === 5 && renews.join() === 'PUT /api/shares/s%201/expiry {"expiresInDays":30}', "Renew: PUT /api/shares/<id>/expiry with the days");
  ok(S.SHARE_DAYS.join() === "1,7,30,90" && /SHARE_DAYS\.map/.test(mine), "Renew: the menu has 1, 7, 30 and 90 days");

  // US-P7.3.1 AC1, AC3: the audience and the emails go as they are; a refusal keeps its reason and the emails without an account.
  const people = [];
  let refuse = false;
  globalThis.fetch = async (path, init) => {
    people.push({ call: `${init?.method} ${path}`, body: JSON.parse(init?.body ?? "null") });
    return refuse ? res(400, { error: "no active account", reason: "no_account", emails: ["b@x.io"] }) : res(201, { id: "p1", audience: "people", emailSent: false });
  };
  const toPeople = { connection: "staging", kind: "snapshot", public: false, audience: "people", emails: ["a@x.io", "b@x.io"], ...snap };
  const madeFor = await W.Call.ByName("ShareCreate", toPeople);
  ok(people[0]?.call === "POST /api/shares" && JSON.stringify(people[0].body) === JSON.stringify(toPeople), "share to people: POST /api/shares with the audience and emails");
  ok(madeFor?.audience === "people" && madeFor.emailSent === false, "share to people: the answer says the emails were not sent");
  refuse = true;
  const noAccount = await W.Call.ByName("ShareCreate", toPeople).then(() => undefined, (e) => e);
  ok(noAccount?.status === 400 && noAccount.reason === "no_account" && noAccount.emails?.join() === "b@x.io", "share to people: the error has no_account and its emails");

  // US-P4.3.1 AC1: a ref is made only after a yes to the warning: without it, no request at all.
  ok(/anyone with this link/i.test(S.REF_WARNING) && /your permissions/.test(S.REF_WARNING), "ref warning: whoever has the link runs the query with your permissions");
  const sent = [];
  const create = async (q) => { sent.push(q); return { id: "r1", token: "t", path: "/share/t", kind: "ref", public: q.public, rows: 0, max: 1000 }; };
  const source = { picked: 0, columns: ["id"], snapshot: () => snap, sql: "SELECT id FROM widget", masked: () => [] };
  const ref = { ...S.shareForm(), kind: "ref", audience: "public" };
  const no = await S.sendShare(() => S.shareRequest(ref, source, "staging"), create);
  ok(!no.made && !!no.error && sent.length === 0, "ref: no yes to the warning, nothing is created");
  const yes = await S.sendShare(() => S.shareRequest({ ...ref, agreed: true }, source, "staging"), create);
  ok(yes.made?.kind === "ref" && sent.length === 1 && sent[0].kind === "ref" && sent[0].confirmed === true && sent[0].sql === source.sql && sent[0].public === true,
    "ref: yes to the warning, created with the query");

  // AC4: the ref page has no box to change the SQL or its parameters, and opening it sends the token only.
  const page = readFileSync(new URL("../src/screens/Share.tsx", import.meta.url), "utf8");
  // Its one box edits a cell on the page only: the page's one call sends the token, so nothing typed reaches the server.
  const boxes = page.match(/<(?:input|textarea|select)\b[^>]*/g) ?? [];
  const pageCalls = page.match(/\bapi\.\w+\([^)]*\)/g) ?? [];
  ok(boxes.length === 1 && /className="dbx-cell-in"/.test(boxes[0]) && !/contentEditable|CodeMirror|EditorView/.test(page) && pageCalls.join() === "api.shareOpen(token)",
    "ref page: no box to edit the SQL or its parameters");
  const opens = [];
  globalThis.fetch = async (path, init) => {
    if (String(path).startsWith("/api/shares")) opens.push({ path, method: init?.method, body: init?.body });
    return res(200, { kind: "ref", public: false, createdAt: 1, at: 2, columns, rows: [], masked: [] });
  };
  await W.Call.ByName("ShareOpen", "tok");
  ok(opens.length === 1 && opens[0].path === "/api/shares/tok" && opens[0].method === "GET" && opens[0].body === undefined,
    "ref page: opening sends the token only — no SQL, no parameters");

  // US-P4.3.2 AC2, AC3: a ref page says when its rows were fetched, and that they were cut at the cap.
  const fetchedWhen = (ms) => `@${ms}`;
  const fresh = S.refNote({ kind: "ref", at: 1700000000000, truncated: false, max: 1000, rows: [[1]] }, fetchedWhen);
  ok(/fetched @1700000000000/.test(fresh ?? "") && !/first/i.test(fresh ?? ""), "ref page: shows when its data was fetched, no cut note under the cap");
  const cut = S.refNote({ kind: "ref", at: 5, truncated: true, max: 1000, rows: [] }, fetchedWhen);
  ok(/first 1,000 rows/.test(cut ?? "") && /returns more/.test(cut ?? ""), "ref page: rows cut at the cap say so");
  ok(S.refNote({ kind: "snapshot", createdAt: 1, rows: [] }, fetchedWhen) === undefined, "snapshot page: no ref note");
  ok(/refNote\(/.test(page) && /data-ref-note/.test(page), "the share page shows the ref note");
} finally {
  await vite.close();
}
console.log(failed ? `${failed} check(s) failed` : "all checks passed");
process.exit(failed ? 1 : 0);
