// US-P7.3.2 (spec P7): the Share modal of SCR-DBW-DB. Its real components are rendered, and their inputs' own handlers are
// called with what a user would pick; how Database.tsx opens it (AC1) and how the modal ties its state together are
// checked on the source: there is no browser here.
// Run from web/: npm run test:share-dialog  (exit 1 on a failed check)
import { readFileSync } from "node:fs";
import { createElement, Fragment } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

// The dialog frame, the clipboard and the app's store, replaced.
const STUBS = {
  parts: `import { createElement, Fragment } from "react";
    export const Dialog = (p) => { globalThis.__dialog = p; return createElement(Fragment, null, p.title, p.sub, p.children, p.foot); };
    export const ErrLine = ({ err }) => err ?? null;`,
  conns: "export const copyText = async (t) => { globalThis.__copied = t; };",
  shell: "export const useApp = { getState: () => ({ go: (v) => { globalThis.__went = v; } }) };",
  ipc: "export const api = {};",
};
const vite = await createServer({
  configFile: false, logLevel: "error", appType: "custom",
  optimizeDeps: { noDiscovery: true, include: [] },
  server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  plugins: [{
    name: "stubs", enforce: "pre",
    resolveId: (id, from) => (from?.endsWith("/ShareDialog.tsx") && id.split("/").pop() in STUBS ? "\0stub-" + id.split("/").pop() : undefined),
    load: (id) => (id.startsWith("\0stub-") ? STUBS[id.slice(6)] : undefined),
  }],
});
let failed = 0;
const ok = (cond, what) => { console.log(cond ? "ok  " : "FAIL", what); if (!cond) failed++; };
const text = (p) => readFileSync(new URL(p, import.meta.url), "utf8");
const part = (src, from, to) => { const i = src.indexOf(from), j = src.indexOf(to, i + from.length); return i < 0 || j < 0 ? "" : src.slice(i, j); };
const plain = (html) => html.replace(/<[^>]+>/g, " ").replace(/&#x27;/g, "'").replace(/\s+/g, " ");
/** The elements of a tree, the components without hooks in it called. */
const flat = (n) => {
  if (Array.isArray(n)) return n.flatMap(flat);
  if (!n || typeof n !== "object") return [];
  if (typeof n.type === "function" && n.type.name === "Choice") return [n, ...flat(n.type(n.props))];
  return [n, ...flat(n.props?.children)];
};

try {
  const S = await vite.ssrLoadModule("/src/lib/share.ts");
  const M = await vite.ssrLoadModule("/src/components/ShareDialog.tsx");
  const columns = [{ name: "id", type: "int" }, { name: "email", type: "text" }, { name: "plan", type: "text" }];
  const rows = [[1, "a@secret.io", "free"], [2, "b@secret.io", "pro"]];
  const source = { picked: 2, columns: ["id", "email", "plan"], snapshot: () => S.snapshotOf(columns, rows, [1, 0], (j) => j === 1), sql: "SELECT id, email, plan FROM users", masked: () => ["email"] };
  const access = (fn) => ({ shareEnabled: true, permissions: [{ connection: "c1", functions: ["query", fn] }] });
  const fields = (form, more = {}) => ({ form: { ...S.shareForm(), ...form }, set: () => {}, source, missing: [], id: "x", ...more });
  const draw = (form, more) => renderToStaticMarkup(createElement(M.ShareFields, fields(form, more)));
  const dialog = (src = source, fn = "share_public") => {
    const html = renderToStaticMarkup(createElement(M.ShareDialog, { connection: "c1", access: access(fn), source: src, onClose: () => {} }));
    const foot = renderToStaticMarkup(createElement(Fragment, null, globalThis.__dialog.foot));
    return { html, foot, locked: /<button type="submit"[^>]*disabled=""/.test(foot) };
  };
  /** The form after a choice: the input's own handler, called. */
  const pick = (form, find, event) => {
    let next = { ...S.shareForm(), ...form };
    const el = flat(M.ShareFields(fields(next, { set: (p) => { next = { ...next, ...p }; } }))).find(find);
    el.props.onChange(event);
    return next;
  };
  const radio = (form, label) => {
    let next = { ...S.shareForm(), ...form };
    flat(M.ShareFields(fields(next, { set: (p) => { next = { ...next, ...p }; } }))).find((e) => e.props?.label === label).props.onPick();
    return next;
  };
  const why = (form, at = { picked: 2 }) => S.shareWhyNot(form, at);

  // AC1
  const db = text("../src/screens/Database.tsx");
  const opened = dialog();
  ok(["Data", "Who can open it", "Columns"].every((l) => opened.html.includes(`<legend>${l}</legend>`)) && /Expires after/.test(opened.html), "AC1 the modal has the data, who opens it, the expiry and the columns");
  ok((db.match(/onClick=\{openShare\}/g) ?? []).length === 2 && (db.match(/\{share\.dialog\}/g) ?? []).length === 2 && /<ShareDialog connection=\{conn\}/.test(db), "AC1 Share on a table's page and on a query's result opens it");
  ok(!/shareMenuItems|share\.menu/.test(db + text("../src/lib/share.ts")), "AC1 the menu of four is gone");
  ok(S.SHARE_DAYS.every((d) => opened.html.includes(`<option value="${d}"`)) && pick({}, (e) => e.type === "select", { target: { value: "30" } }).days === 30, "AC1 the expiry is 1, 7, 30 or 90 days, and the one picked is kept");
  ok(source.columns.every((c) => opened.html.includes(`>${c}</span>`)), "AC1 every column is listed");
  const kept = S.shareRequest({ ...S.shareForm(), emails: "a@x.io", keep: ["id", "email"] }, source, "c1");
  ok(JSON.stringify([kept.columns.map((c) => c.name), kept.rows, kept.masked]) === JSON.stringify([["id", "email"], [[2, S.MASKED], [1, S.MASKED]], ["email"]]), "AC1 a Copy sends the picked columns only, a blurred one as dots");
  ok(/column/i.test(why({ ...S.shareForm(), emails: "a@x.io", keep: [] }) ?? ""), "AC1 no column picked: Share is locked");

  // AC2
  const words = plain(opened.html);
  ok(/Copy The values of the 2 picked rows are copied now\. The link keeps showing them, whatever changes in the database\./.test(words), "AC2 Copy: copied now, doesn't follow the database");
  ok(/Live Each time the link is opened, the SQL query runs again with your permissions/.test(words), "AC2 Live: each open runs the SQL again with the sharer's permissions");
  ok((opened.html.match(/name="[^"]*-kind"/g) ?? []).length === 2, "AC2 two choices of data");

  // AC3
  ok((opened.html.match(/name="[^"]*-who"/g) ?? []).length === 3 && /People you pick/.test(words) && /Every account on this server/.test(words) && /Anyone with the link No sign-in needed/.test(words), "AC3 three choices of who opens it");
  ok(/placeholder="ann@example.com/.test(draw({})) && !/placeholder="ann@example.com/.test(draw({ audience: "signed_in" })), "AC3 the emails are asked for people you pick only");
  const typed = pick({}, (e) => e.props?.inputMode === "email", { target: { value: "Ann@x.io, bob@x.io;ann@x.io\ncat@x.io" } });
  const people = S.shareRequest(typed, source, "c1");
  ok(people.audience === "people" && people.public === false && people.emails.join() === "ann@x.io,bob@x.io,cat@x.io", "AC3 people: the emails typed, each once");
  const all = S.shareRequest(radio(typed, "Every account on this server"), source, "c1"), anyone = S.shareRequest(radio(typed, "Anyone with the link"), source, "c1");
  ok(all.audience === "signed_in" && !all.public && !("emails" in all), "AC3 every account: signed_in, no emails sent");
  ok(anyone.audience === "public" && anyone.public && !("emails" in anyone), "AC3 anyone: public, no emails sent");

  // AC4
  const first = S.shareForm();
  ok(first.kind === "snapshot" && first.audience === "people" && first.days === 7, "AC4 opens on Copy, people you pick, 7 days");
  const on = [...opened.html.matchAll(/<label class="dbx-share-opt on"><input type="radio"[^>]*checked=""[^>]*\/><span><b>([^<]*)/g)].map((m) => m[1]);
  ok(on.join() === "Copy,People you pick" && /<option value="7" selected=""/.test(opened.html), "AC4 the modal shows them picked");
  ok(opened.locked && /Add at least one email/.test(opened.foot), "AC4 no email: Share is locked, and says so");
  ok(why({ ...first, emails: " , " }) && why({ ...first, emails: "ann" }) && !why({ ...first, emails: "ann@x.io" }), "AC4 one email unlocks it; blanks or a name don't");
  ok(!!why({ ...first, emails: Array.from({ length: 51 }, (_, i) => `u${i}@x.io`).join(" ") }) && S.shareRequest(typed, source, "c1").expiresInDays === 7, "AC4 over 50 emails is locked; 7 days are sent");

  // AC5
  const live = radio(typed, "Live");
  ok(live.kind === "ref" && plain(draw(live)).includes(S.REF_WARNING) && !plain(draw(typed)).includes(S.REF_WARNING), "AC5 Live shows REF_WARNING, Copy doesn't");
  ok(/warning/.test(why(live) ?? ""), "AC5 Share is locked until the box is ticked");
  const agreed = pick(live, (e) => e.type === "input" && e.props.type === "checkbox", { target: { checked: true } });
  const ref = S.shareRequest(agreed, source, "c1", "shop");
  ok(!why(agreed) && ref.kind === "ref" && ref.confirmed === true && ref.sql === source.sql && ref.database === "shop" && ref.masked.join() === "email" && !("rows" in ref), "AC5 ticked: unlocked, and the query goes, no row");

  // AC6
  const noPublic = dialog(source, "share").html, locked = (html, label) => new RegExp(`<input type="radio"[^>]*disabled=""[^>]*/><span><b>${label}</b>`).test(html);
  ok(locked(noPublic, "Anyone with the link") && /don&#x27;t grant share_public/.test(noPublic), "AC6 without share_public: anyone with the link is locked, and says why");
  ok(!locked(opened.html, "Anyone with the link") && !locked(opened.html, "Copy"), "AC6 with share_public and rows picked, nothing is locked");
  const none = dialog({ ...source, picked: 0 });
  ok(locked(none.html, "Copy") && !locked(none.html, "Live") && /Pick rows in the grid first/.test(none.html) && none.locked, "AC6 no row picked: Copy is locked and says why, Live isn't");
  ok(!!why({ ...first, audience: "public" }, { picked: 2, publicBlocked: "no" }) && !why(agreed, { picked: 0 }), "AC6 Share is locked for them too; Live needs no row");

  // AC7
  const refuse = (more) => async () => { throw Object.assign(new Error("refused"), { status: 400, ...more }); };
  const gone = await S.sendShare(() => people, refuse({ reason: "no_account", emails: ["bob@x.io"] }));
  ok(!gone.made && !gone.error && gone.missing?.join() === "bob@x.io", "AC7 no_account: the emails without an account, no link");
  const shown = draw(typed, { missing: gone.missing });
  ok(/No active account on this server: <b>bob@x\.io<\/b>/.test(shown) && /aria-invalid="true"/.test(shown), "AC7 the modal names them");
  const dlg = text("../src/components/ShareDialog.tsx"), submit = part(dlg, "const submit = async", "\n  };");
  ok(!!submit && !/onClose|setForm/.test(submit), "AC7 a refusal neither closes the modal nor changes its choices");
  ok((await S.sendShare(() => people, refuse({}))).error === "refused", "AC7 another refusal is shown as it is");

  // AC8
  const made = { id: "s1", token: "tok", path: "/share/tok", kind: "snapshot", public: false, audience: "people", rows: 2, max: 1000, expiresAt: 1800000000000 };
  ok((await S.sendShare(() => people, async () => made)).made === made && /if \(made\) \{/.test(dlg) && dlg.includes("<ShareMade made={made} url={shareURL(location.origin, made.token)} />"), "AC8 once made, the modal shows the link");
  const result = { made, url: S.shareURL("https://db.example.com", "tok") }, link = renderToStaticMarkup(createElement(M.ShareMade, result));
  ok(link.includes('value="https://db.example.com/share/tok"') && plain(link).includes("Expires " + new Date(made.expiresAt).toLocaleString()), "AC8 the link and when it expires");
  flat(M.ShareMade(result)).find((e) => e.type === "button").props.onClick();
  ok(/Copy link<\/button>/.test(link) && globalThis.__copied === result.url, "AC8 Copy link copies it");
  ok(/onClose\(\); useApp\.getState\(\)\.go\(\{ kind: "shares" \}\); \}\}>My shares<\/button>/.test(dlg), "AC8 My shares closes the modal and opens the list");
  const mail = (emailSent) => plain(renderToStaticMarkup(createElement(M.ShareMade, { ...result, made: { ...made, emailSent } })));
  ok(/were emailed/.test(mail(true)) && /could not be sent/.test(mail(false)) && /sends no email/.test(mail(undefined)), "AC8 whether the people were emailed the link");
} catch (e) {
  console.error(e);
  failed++;
} finally {
  await vite.close();
}
console.log(failed ? `${failed} failed` : "all passed");
process.exit(failed ? 1 : 0);
