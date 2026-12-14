// The JSON playground of a query result: its rows as JSON in vanilla-jsoneditor (tree, text, table), where Transform
// filters, sorts and picks them with JSONQuery, JMESPath, JSONPath, Lodash or JavaScript.
// It works on the rows loaded, in this browser only: nothing goes back to the database.
import { useEffect, useMemo, useRef, useState } from "react";
import { MASKED } from "../lib/share";
import type { DBResult, DBValue } from "../lib/types";

type Editor = ReturnType<typeof import("vanilla-jsoneditor")["createJSONEditor"]>;

const LANG_KEY = "melaio.db.jsonQueryLang";

/** A cell as JSON: a json column's text (or text that is a JSON object or array) parsed, else the value as it is. */
function cellJSON(v: DBValue, jsonCol: boolean): unknown {
  if (typeof v !== "string") return v;
  const t = v.trim();
  if (!jsonCol && !/^[[{]/.test(t)) return v;
  try { return JSON.parse(t); } catch { return v; }
}

/** The rows (in the order given) as objects; a repeated column name gets _2, _3…; a blurred column shows MASKED, never its values. */
export function resultJSON(r: DBResult, order: number[], hidden: boolean[]) {
  const count = new Map<string, number>();
  const keys = r.columns.map((c) => {
    const n = (count.get(c.name) ?? 0) + 1;
    count.set(c.name, n);
    return n > 1 ? `${c.name}_${n}` : c.name;
  });
  const jsonCol = r.columns.map((c) => /json/i.test(c.type));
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

/** more: what to say when r has more rows than those loaded (a table's page says the pager moves on, a query's result says Load all). */
export function JsonPlayground({ r, order, hidden, more }: { r: DBResult; order: number[]; hidden: boolean[]; more?: string }) {
  const host = useRef<HTMLDivElement>(null);
  const ed = useRef<Editor>(undefined);
  const [err, setErr] = useState<string>();
  const [changed, setChanged] = useState(false);
  // The query bar: a query in one of the editor's languages, run on the rows; kept per statement (in this browser's storage), so Load all or a re-run keeps it.
  const langs = useRef<QL[]>([]);
  const [langList, setLangList] = useState<{ id: string; name: string }[]>([]);
  const [first] = useState<Active>(() => savedQuery(r.statement) ?? { lang: "", q: "" });
  const active = useRef<Active>(first);
  const [lang, setLang] = useState(first.lang);
  const [q, setQ] = useState(first.q);
  const [qErr, setQErr] = useState<string>();
  const [applied, setApplied] = useState<string>();
  const data = useMemo(() => resultJSON(r, order, hidden), [r, order, hidden.join()]); // eslint-disable-line react-hooks/exhaustive-deps
  const latest = useRef(data);
  latest.current = data;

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
          content: { json: latest.current.rows },
          mode: m.Mode.tree,
          queryLanguages: list,
          queryLanguageId: id,
          onChangeQueryLanguage: (x: string) => { rememberLang(x); setLang(x); },
          onChange: () => setChanged(true),
        },
      });
      show(latest.current.rows, active.current);
    }, (e: unknown) => { if (!gone) setErr(e instanceof Error ? e.message : String(e)); });
    return () => {
      gone = true;
      void ed.current?.destroy();
      ed.current = undefined;
    };
  }, []);

  // A new result (or another sort, or a column shown or blurred): the editor starts again from it.
  /** The rows, or what the query gives from them, in the editor; a query that fails leaves the editor as it is and says why. */
  const show = (rows: unknown[], a: Active) => {
    const e = ed.current;
    if (!e) return;
    setChanged(false);
    if (!a.q.trim()) { e.set({ json: rows }); setApplied(undefined); setQErr(undefined); return; }
    const L = langs.current.find((l) => l.id === a.lang) ?? langs.current[0];
    try {
      const out = L.executeQuery(rows, a.q, JSON);
      e.set({ json: out });
      setApplied(Array.isArray(out) ? `${out.length.toLocaleString()} of ${rows.length.toLocaleString()}` : "applied");
      setQErr(undefined);
    } catch (x) {
      setQErr(x instanceof Error ? x.message : String(x));
    }
  };

  // Another statement: its own query, if one was kept for it.
  const stmt = useRef(r.statement);
  useEffect(() => {
    if (stmt.current === r.statement) return;
    stmt.current = r.statement;
    const s = savedQuery(r.statement);
    active.current = s ?? { lang: active.current.lang, q: "" };
    setQ(active.current.q);
    if (s) setLang(s.lang);
  }, [r.statement]);

  // A new result (or another sort, or a column shown or blurred): the editor starts again from it, with the query applied.
  useEffect(() => { show(data.rows, active.current); }, [data]); // eslint-disable-line react-hooks/exhaustive-deps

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
  const n = data.rows.length;
  return (
    <div className="dbx-jse-wrap">
      <div className="dbx-jse-note">
        <span>{n.toLocaleString()} row{n === 1 ? "" : "s"} as JSON</span>
        {r.more && <span className="warn">{more ?? "only the rows loaded: Load all fetches the rest"}</span>}
        {data.parsed.length > 0 && <span title="Their text is parsed, so Transform reaches inside them">JSON parsed: {data.parsed.join(", ")}</span>}
        {data.renamed.length > 0 && <span title="Columns with the same name">renamed: {data.renamed.join(", ")}</span>}
        {data.hidden.length > 0 && <span title="Blurred columns: their values are not put in the editor">blurred: {data.hidden.join(", ")}</span>}
        <span className="spacer" />
        <span className="faint">Changes stay here, never in the database</span>
        <button className="btn ghost xs" disabled={!changed} title="Undo the edits made in the editor: back to the rows (with the query, if one is applied)" onClick={reset}>Reset</button>
      </div>
      <div className="dbx-jse-q">
        <select value={lang} disabled={!langList.length} title="The query's language" onChange={(e) => pickLang(e.target.value)}>
          {langList.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
        </select>
        <input value={q} spellCheck={false} disabled={!langList.length} aria-label="Query on the rows"
          placeholder={EXAMPLE[lang] ?? "A query on the rows"} title="Enter runs it on the rows, Esc clears it — kept for this statement"
          onChange={(e) => { setQ(e.target.value); setQErr(undefined); }}
          onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); run(); } else if (e.key === "Escape" && q) { e.preventDefault(); clear(); } }} />
        {applied && <span className="dbx-jse-applied" title="What the query gives, of the rows loaded">{applied}</span>}
        <button className="btn xs" disabled={!langList.length} onClick={run}>Run</button>
        {active.current.q && <button className="btn ghost xs" title="Show the rows as they came" onClick={clear}>Clear</button>}
      </div>
      {qErr && <div className="dbx-jse-err" role="alert">{qErr}</div>}
      {err ? <div className="dbx-empty">The JSON editor didn't load: {err}</div> : <div className="dbx-jse" ref={host} />}
    </div>
  );
}
