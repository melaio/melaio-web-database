// SCR-DBW-BOARDS (spec P3, FR-P3.3): the dashboards' address (src/lib/route.ts) and the screen's helpers
// (src/lib/boards.ts) — a filter change reruns only the tiles that use it (US-P3.3.2 AC3), tiles stay on the
// 12-column grid, time filters reach the Scripts as "YYYY-MM-DD HH:MM:SS".
// Run from web/: npm run test:boards  (exit 1 on a failed check)
import { createServer } from "vite";

const vite = await createServer({
  configFile: false, logLevel: "error", appType: "custom",
  optimizeDeps: { noDiscovery: true, include: [] },
  server: { middlewareMode: true, hmr: false, ws: false, watch: null },
});
let failed = 0;
const ok = (cond, what) => { console.log(cond ? "ok  " : "FAIL", what); if (!cond) failed++; };
const eq = (a, b, what) => { const same = JSON.stringify(a) === JSON.stringify(b); ok(same, what); if (!same) console.log("     got", JSON.stringify(a), "want", JSON.stringify(b)); };

try {
  const R = await vite.ssrLoadModule("/src/lib/route.ts");
  const B = await vite.ssrLoadModule("/src/lib/boards.ts");

  // ---------- the address ----------
  eq(R.routeOf("/boards", ""), { kind: "boards", id: undefined }, "/boards: the dashboards, none named");
  eq(R.routeOf("/boards/", ""), { kind: "boards", id: undefined }, "/boards/: the same");
  eq(R.routeOf("/boards/b1//", ""), { kind: "boards", id: "b1" }, "/boards/b1//: trailing slashes off");
  eq(R.routeOf("/boards/%E0%A4", ""), { kind: "boards", id: undefined }, "a broken escape: no id, no throw");
  const odd = "a b/c?";
  eq(R.routeOf(R.pathOf({ kind: "boards", id: odd }), ""), { kind: "boards", id: odd }, "an id with a space, / and ? goes there and back");
  eq(R.pathOf({ kind: "boards" }), "/boards", "pathOf: no id is /boards");
  eq(R.routeOf("/boardsx", ""), { kind: "db" }, "/boardsx is not the dashboards");
  eq(R.routeOf("/admin/roles", ""), { kind: "dbadmin", tab: "roles" }, "/admin/roles unchanged");
  eq(R.routeOf("/", ""), { kind: "db" }, "/ unchanged");

  // ---------- US-P3.3.2 AC3: a filter reruns only the tiles that use it ----------
  const filters = [{ name: "country", kind: "text", value: "VN" }, { name: "since", kind: "time", value: "2026-12-01 00:00:00" }];
  const byCountry = { script: "s1", x: 0, y: 0, w: 6, h: 4, params: ["country"] };
  const bySince = { script: "s2", x: 6, y: 0, w: 6, h: 4, params: ["since"] };
  const none = { script: "s3", x: 0, y: 4, w: 12, h: 4 };
  const before = [byCountry, bySince, none].map((t) => B.paramsKey(t, filters, {}));
  const after = [byCountry, bySince, none].map((t) => B.paramsKey(t, filters, { country: "TH" }));
  ok(before[0] !== after[0], "AC3 the tile using :country runs again when it changes");
  ok(before[1] === after[1] && before[2] === after[2], "AC3 the tiles not using :country keep their answer");
  eq(JSON.parse(before[0]), { country: "VN" }, "no value set: the dashboard's own");
  eq(JSON.parse(B.paramsKey(byCountry, filters, { country: "" })), { country: "" }, "an emptied filter is sent empty, not the default");
  eq(JSON.parse(B.paramsKey({ ...none, params: ["nofilter"] }, filters, {})), {}, "a parameter no filter fills is not sent");

  // ---------- time filters ----------
  eq(JSON.parse(B.paramsKey(bySince, filters, { since: "2026-12-14T09:30" })), { since: "2026-12-14 09:30:00" }, "the picker's value reaches the Script as YYYY-MM-DD HH:MM:SS");
  eq(B.timeIn("2026-12-01 00:00:00"), "2026-12-01T00:00", "a saved time back into the picker");
  eq(B.timeOut(B.timeIn("2026-12-01 08:15:00")), "2026-12-01 08:15:00", "there and back");
  eq(B.timeOut(""), "", "an empty time stays empty");

  // ---------- the grid ----------
  eq(B.fitTile({ script: "s", x: 10, y: -2, w: 6, h: 0 }), { script: "s", x: 6, y: 0, w: 6, h: 1 }, "a tile past the right edge moves back in; h at least 1, y at least 0");
  eq(B.fitTile({ script: "s", x: 0, y: 0, w: 20, h: 30 }), { script: "s", x: 0, y: 0, w: 12, h: 12 }, "w at most 12, h at most 12");
  eq(B.nextPlace([]), { x: 0, y: 0, w: 6, h: 4 }, "the first tile: top left, half the width");
  eq(B.nextPlace([byCountry, none]), { x: 0, y: 8, w: 6, h: 4 }, "a new tile goes under the others");
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);
