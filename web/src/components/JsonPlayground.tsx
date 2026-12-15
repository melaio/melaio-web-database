// The JSON Playground of SCR-DBW-DB (US-P7.1.1): a modal with a query result's or a table page's rows as JSON in
// vanilla-jsoneditor (tree, text, table), where Transform filters, sorts and picks them with JSONQuery, JMESPath,
// JSONPath, Lodash or JavaScript. It is a draft of the rows loaded, in this browser only: nothing goes back to the database.
// Over a table's page, Apply to grid (US-P7.1.2) puts what changed in the grid as pending edits; the grid's Save writes them.
// Share (US-P7.3.3) gives what the editor holds to the Share modal, which makes a link of it.
import { useEffect, useMemo, useRef, useState } from "react";
import { applyDraft, cellJSON, isJSONCol, jsonApply, shareDraft, type ApplyCheck, type ApplyTable, type Draft, type GridEdits } from "../lib/jsonApply";
import { MASKED } from "../lib/share";
import type { DBResult } from "../lib/types";
import { Dialog } from "../screens/ssh/parts";
import { useApp, type ConfirmOptions } from "../store/shell";
import { Icon } from "./Icon";

type Editor = ReturnType<typeof import("vanilla-jsoneditor")["createJSONEditor"]>;

const LANG_KEY = "melaio.db.jsonQueryLang";

/** The rows (in the order given) as objects; a repeated column name gets _2, _3…; a blurred column shows MASKED, never its values. */
export function resultJSON(r: DBResult, order: number[], hidden: boolean[]) {
  const count = new Map<string, number>();
  const keys = r.columns.map((c) => {
    const n = (count.get(c.name) ?? 0) + 1;
    count.set(c.name, n);
    return n > 1 ? `${c.name}_${n}` : c.name;
  });
  const jsonCol = r.columns.map((c) => isJSONCol(c.type));
  const parsed = new Set<string>();
  const rows = order.map((i) => {
    const o: Record<string, unknown> = {};
    r.rows[i].forEach((v, j) => {
      if (hidden[j]) { o[keys[j]] = MASKED; return; }
      const x = cellJSON(v, jsonCol[j]);
      if (x !== v) parsed.add(keys[j]);
      o[keys[j]] = x;
    });
    return o;
  });
  return {
    rows,
    renamed: keys.filter((k, j) => k !== r.columns[j].name),
    parsed: [...parsed],
    hidden: keys.filter((_, j) => hidden[j]),
  };
}

type QL = import("vanilla-jsoneditor").QueryLanguage;
type Active = { lang: string; q: string };

const Q_KEY = "melaio.db.jsonQueries";
const Q_MAX = 50;
/** FNV-1a of the statement: its query is kept under this, not the SQL itself. */
function stmtKey(s: string) {
  let h = 0x811c9dc5;
  const t = s.trim();
  for (let i = 0; i < t.length; i++) { h ^= t.charCodeAt(i); h = Math.imul(h, 0x01000193); }
  return (h >>> 0).toString(36);
}
type Kept = Active & { k: string };
function keptQueries(): Kept[] {
  try { const v: unknown = JSON.parse(localStorage.getItem(Q_KEY) ?? "[]"); return Array.isArray(v) ? (v as Kept[]) : []; } catch { return []; }
}
function savedQuery(stmt: string): Active | undefined {
  const k = stmtKey(stmt), x = keptQueries().find((e) => e.k === k);
  return x ? { lang: x.lang, q: x.q } : undefined;
}
/** The statement's query, most recent first (the last Q_MAX); an empty query forgets it. */
function rememberQuery(stmt: string, a: Active) {
  const k = stmtKey(stmt), rest = keptQueries().filter((e) => e.k !== k);
  const next = a.q.trim() ? [{ k, lang: a.lang, q: a.q }, ...rest].slice(0, Q_MAX) : rest;
  try { localStorage.setItem(Q_KEY, JSON.stringify(next)); } catch { /* no storage */ }
}
function rememberLang(id: string) { try { localStorage.setItem(LANG_KEY, id); } catch { /* no storage */ } }

/** What a query looks like in each language (the input's placeholder). */
const EXAMPLE: Record<string, string> = {
  jsonquery: 'e.g. filter(.status == "paid") | sort(.total, "desc") | pick(.id, .total)',
  jmespath: "e.g. [?status=='paid'] | sort_by(@, &total)",
  jsonpath: "e.g. $[?(@.status == 'paid')]",
  lodash: 'e.g. function query (data) { return _.chain(data).filter(r => r.status === "paid").sortBy("total").value() }',
  javascript: 'e.g. function query (data) { return data.filter(r => r.status === "paid") }',
};

function savedLang(ids: string[]) {
  try {
    const id = localStorage.getItem(LANG_KEY);
    if (id && ids.includes(id)) return id;
  } catch { /* no storage */ }
  return ids[0];
}

export const DRAFT_NOTE = "Draft: nothing is saved to the database from here";

/** What the playground opens on: the rows in the order on screen, and the blurred columns. Taken once, when it opens: the draft doesn't follow the grid.
 *  keys, locked: a table's primary key, and the columns its grid doesn't edit (for Apply to grid). */
export interface JsonSource { r: DBResult; order: number[]; hidden: boolean[]; keys?: string[]; locked?: string[] }

/** Why the draft can't go to the grid, reason by reason (AC5, AC6, AC8, AC9). */
export function ApplyErrors({ check }: { check?: ApplyCheck }) {
  if (!check?.errors.length) return null;
  const more = check.errors.length - 8;
  return <div className="dbx-jse-err" role="alert">{["Apply to grid is locked:", ...check.errors.slice(0, 8), ...(more > 0 ? [`… and ${more} more`] : [])].join("\n")}</div>;
}

/** Apply to grid, and how many rows it changes; locked while there is nothing to apply, or a reason not to. */
export function ApplyButton({ check, onClick }: { check?: ApplyCheck; onClick(): void }) {
  const n = check?.changed ?? 0;
  return <>
    {check && !check.errors.length && <span className="hint">{n ? `${n.toLocaleString()} row${n === 1 ? "" : "s"} changed` : "No changes to apply"}</span>}
    <button type="button" className="btn primary" disabled={!n} title="Put the changes in the grid as pending changes: review them there, then Save" onClick={onClick}>Apply to grid</button>
  </>;
}

/** Share, locked while what the editor holds can't be shared, with why (US-P7.3.3 AC6). */
export function ShareButton({ why, onClick }: { why?: string; onClick(): void }) {
  return <>
    {why && <span className="hint" role="status">{why}</span>}
    <button type="button" className="btn" disabled={!!why} title={why ?? "Share the JSON as it is in the editor now, through a link"} onClick={onClick}>Share</button>
  </>;
}

/** Closes the playground: at once when nothing was edited, else only after a yes to dropping the edits (AC3). */
export async function closeDraft(changed: boolean, confirm: (o: ConfirmOptions) => Promise<boolean>, close: () => void) {
  if (changed && !(await confirm({
    title: "Discard your changes to the JSON?",
    body: "What you edited in the JSON Playground is lost. The database isn't touched.",
    ok: "Discard", cancel: "Keep editing", danger: true,
  }))) return;
  close();
}

/** Esc in the query box: with text in it, it only clears the query and never reaches the modal (AC4). True: handled. */
export function queryEsc(e: Pick<React.KeyboardEvent, "key" | "preventDefault" | "stopPropagation">, q: string, clear: () => void) {
  if (e.key !== "Escape" || !q) return false;
  e.preventDefault();
  e.stopPropagation();
  clear();
  return true;
}

/** Whether the editor used this Esc itself (its search box, its path field…), so it must not close the modal.
 *  From the tree or the text themselves it only drops a selection: there Esc closes. */
export const editorEsc = (e: Pick<React.KeyboardEvent, "key" | "defaultPrevented" | "target">) =>
  e.key === "Escape" && e.defaultPrevented && !(e.target as HTMLElement).closest(".jse-hidden-input, .cm-content");

/** source: where the rows come from, as the header says it. more: what to say when r has more rows than those loaded
 *  (a table's page says the pager moves on, a query's result says Load all). noApply: why there is no Apply to grid;
 *  onApply: takes the changes, by row of r. onShare: takes the editor's JSON to share it; unset: no Share. */
export function JsonPlayground({ r, order, hidden, keys, locked, more, source, noApply, onApply, onShare, onClose }: JsonSource & { more?: string; source: string; noApply?: string; onApply?(edits: GridEdits): void; onShare?(json: unknown): void; onClose(): void }) {
  const host = useRef<HTMLDivElement>(null);
  const ed = useRef<Editor>(undefined);
  const [err, setErr] = useState<string>();
  const [changed, setChanged] = useState(false);
  const edited = useRef(false); // changed, as closing reads it: before the next render too
  const [draft, setDraft] = useState<Draft>(); // what the editor holds, as Apply to grid and Share read it
  const mark = (v: boolean) => { edited.current = v; setChanged(v); setDraft(ed.current?.get()); };
  // The query bar: a query in one of the editor's languages, run on the rows; kept per statement (in this browser's storage), so Load all or a re-run keeps it.
  const langs = useRef<QL[]>([]);
  const [langList, setLangList] = useState<{ id: string; name: string }[]>([]);
  const [first] = useState<Active>(() => savedQuery(r.statement) ?? { lang: "", q: "" });
  const active = useRef<Active>(first);
  const [lang, setLang] = useState(first.lang);
  const [q, setQ] = useState(first.q);
  const [qErr, setQErr] = useState<string>();
  const [applied, setApplied] = useState<string>();
  const data = useMemo(() => resultJSON(r, order, hidden), [r, order, hidden]);
  const table = useMemo<ApplyTable>(() => ({ columns: r.columns, rows: r.rows, keys: keys ?? [], hidden: data.hidden, locked: locked ?? [] }), [r, keys, locked, data]);
  const canApply = !noApply && !!onApply;
  const check = useMemo(() => (canApply && draft ? jsonApply(table, draft) : undefined), [canApply, table, draft]);

  const canShare = !!onShare;
  const noShare = useMemo(() => (canShare ? shareDraft(draft).why : undefined), [canShare, draft]);

  // The editor is loaded the first time a result is shown as JSON: it doesn't weigh on the page's first load.
  useEffect(() => {
    let gone = false;
    import("vanilla-jsoneditor").then((m) => {
      if (gone || !host.current) return;
      const list: QL[] = [m.jsonQueryLanguage, m.jmespathQueryLanguage, m.jsonpathQueryLanguage, m.lodashQueryLanguage, m.javascriptQueryLanguage];
      langs.current = list;
      const id = list.some((l) => l.id === active.current.lang) ? active.current.lang : savedLang(list.map((l) => l.id));
      active.current = { ...active.current, lang: id };
      setLang(id);
      setLangList(list.map((l) => ({ id: l.id, name: l.name })));
      ed.current = m.createJSONEditor({
        target: host.current,
        props: {
          content: { json: data.rows },
          mode: m.Mode.tree,
          queryLanguages: list,
          queryLanguageId: id,
          onChangeQueryLanguage: (x: string) => { rememberLang(x); setLang(x); },
          onChange: () => mark(true),
        },
      });
      show(data.rows, active.current);
    }, (e: unknown) => { if (!gone) setErr(e instanceof Error ? e.message : String(e)); });
    return () => {
      gone = true;
      void ed.current?.destroy();
      ed.current = undefined;
    };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  /** The rows, or what the query gives from them, in the editor; a query that fails leaves the editor as it is and says why. */
  const show = (rows: unknown[], a: Active) => {
    const e = ed.current;
    if (!e) return;
    if (!a.q.trim()) { e.set({ json: rows }); mark(false); setApplied(undefined); setQErr(undefined); return; }
    const L = langs.current.find((l) => l.id === a.lang) ?? langs.current[0];
    try {
      const out = L.executeQuery(rows, a.q, JSON);
      e.set({ json: out });
      mark(false);
      setApplied(Array.isArray(out) ? `${out.length.toLocaleString()} of ${rows.length.toLocaleString()}` : "applied");
      setQErr(undefined);
    } catch (x) {
      setQErr(x instanceof Error ? x.message : String(x));
    }
  };

  const run = () => {
    active.current = { lang, q };
    rememberQuery(r.statement, active.current);
    show(data.rows, active.current);
  };
  const clear = () => {
    setQ("");
    active.current = { lang, q: "" };
    rememberQuery(r.statement, active.current);
    show(data.rows, active.current);
  };
  const pickLang = (id: string) => {
    setLang(id);
    rememberLang(id);
    ed.current?.updateProps({ queryLanguageId: id });
  };
  const reset = () => show(data.rows, active.current);
  // Esc with edits in the editor empties the box only: showing the rows again would drop them.
  const escClear = () => { if (edited.current) { setQ(""); setQErr(undefined); } else clear(); };
  /** Cancel, Esc, the close button, a click outside. */
  const requestClose = () => {
    ed.current?.validate(); // the text view reports an edit 300 ms late: this makes it report now
    void closeDraft(edited.current, async (o) => {
      const at = document.activeElement as HTMLElement | null;
      const yes = await useApp.getState().confirm(o);
      if (!yes) at?.focus(); // back where it was, so the next Esc reaches the modal
      return yes;
    }, onClose);
  };
  const apply = () => {
    const e = ed.current;
    if (!e || !onApply) return;
    e.validate(); // as in requestClose: the last edit in the text view counts
    applyDraft(table, e.get(), onApply, onClose);
  };
  const share = () => {
    const e = ed.current;
    if (!e || !onShare) return;
    e.validate(); // as in apply
    const d = shareDraft(e.get());
    if (!d.why) onShare(d.json);
  };
  const n = data.rows.length;
  return (
    <Dialog wide plain className="dbx-jpg-dlg" onClose={requestClose}
      title={<span className="dbx-jpg-h">JSON Playground<button type="button" className="btn ghost sm icon" aria-label="Close" title="Close (Esc)" onClick={requestClose}><Icon name="x" size={12} /></button></span>}
      sub={<span className="dbx-jpg-sub"><span className="dbx-jpg-src" title={source}>{source}</span><span>{`${n.toLocaleString()} row${n === 1 ? "" : "s"} loaded`}</span><span>{DRAFT_NOTE}</span></span>}
      foot={<>
        {noApply && <span className="hint">{noApply}</span>}
        <button type="button" className="btn" onClick={requestClose}>Cancel</button>
        {canShare && <ShareButton why={noShare} onClick={share} />}
        {canApply && <ApplyButton check={check} onClick={apply} />}
      </>}>
    <div className="dbx-jse-wrap">
      <div className="dbx-jse-note">
        {r.more && <span className="warn">{more ?? "only the rows loaded: Load all fetches the rest"}</span>}
        {data.parsed.length > 0 && <span title="Their text is parsed, so Transform reaches inside them">JSON parsed: {data.parsed.join(", ")}</span>}
        {data.renamed.length > 0 && <span title="Columns with the same name">renamed: {data.renamed.join(", ")}</span>}
        {data.hidden.length > 0 && <span title="Blurred columns: their values are not put in the editor">blurred: {data.hidden.join(", ")}</span>}
        <span className="spacer" />
        <button type="button" className="btn ghost xs" disabled={!changed} title="Undo the edits made in the editor: back to the rows (with the query, if one is applied)" onClick={reset}>Reset</button>
      </div>
      <div className="dbx-jse-q">
        <select value={lang} disabled={!langList.length} title="The query's language" onChange={(e) => pickLang(e.target.value)}>
          {langList.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
        </select>
        <input value={q} spellCheck={false} disabled={!langList.length} aria-label="Query on the rows"
          placeholder={EXAMPLE[lang] ?? "A query on the rows"} title="Enter runs it on the rows, Esc clears it — kept for this statement"
          onChange={(e) => { setQ(e.target.value); setQErr(undefined); }}
          onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); run(); } else queryEsc(e, q, escClear); }} />
        {applied && <span className="dbx-jse-applied" title="What the query gives, of the rows loaded">{applied}</span>}
        <button type="button" className="btn xs" disabled={!langList.length} onClick={run}>Run</button>
        {active.current.q && <button type="button" className="btn ghost xs" title="Show the rows as they came" onClick={clear}>Clear</button>}
      </div>
      {qErr && <div className="dbx-jse-err" role="alert">{qErr}</div>}
      {err ? <div className="dbx-empty">The JSON editor didn't load: {err}</div> : <div className="dbx-jse" role="presentation" ref={host} onKeyDown={(e) => { if (editorEsc(e)) e.stopPropagation(); }} />}
      <ApplyErrors check={check} />
    </div>
    </Dialog>
  );
}
