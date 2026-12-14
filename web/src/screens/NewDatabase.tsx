// "New database…": CREATE DATABASE with the engine's options (charset, collation, encoding, owner…),
// shown as SQL while it is filled in; it opens in a query tab and runs only from there.
import { useState } from "react";
import { Dialog } from "./ssh/parts";
import { driverOf } from "../store/db";
import type { VaultEntry } from "../lib/types";

export interface NewDbOpts {
  name: string;
  ifNotExists: boolean;
  comment: string;
  // PostgreSQL
  owner: string;
  template: string;
  encoding: string;
  collate: string;
  ctype: string;
  tablespace: string;
  connLimit: string;
  // MySQL
  charset: string;
  collation: string;
  // ClickHouse
  cluster: string;
  engine: string;
}

const PG_ENCODINGS = ["UTF8", "LATIN1", "LATIN2", "LATIN9", "SQL_ASCII", "WIN1252", "WIN1258", "EUC_JP", "EUC_KR", "EUC_CN"];
const PG_LOCALES = ["C", "C.UTF-8", "POSIX", "en_US.UTF-8", "vi_VN.UTF-8"];
const PG_TEMPLATES = ["template1", "template0"];
/** MySQL character sets, each with its usual collations (the first is a good default). */
const MY_CHARSETS: Record<string, string[]> = {
  utf8mb4: ["utf8mb4_0900_ai_ci", "utf8mb4_0900_as_cs", "utf8mb4_unicode_ci", "utf8mb4_unicode_520_ci", "utf8mb4_general_ci", "utf8mb4_bin", "utf8mb4_vi_0900_ai_ci"],
  utf8mb3: ["utf8mb3_general_ci", "utf8mb3_unicode_ci", "utf8mb3_bin"],
  latin1: ["latin1_swedish_ci", "latin1_general_ci", "latin1_bin"],
  ascii: ["ascii_general_ci", "ascii_bin"],
  utf16: ["utf16_general_ci", "utf16_unicode_ci", "utf16_bin"],
  utf32: ["utf32_general_ci", "utf32_unicode_ci", "utf32_bin"],
  binary: ["binary"],
};
const CH_ENGINES = ["Atomic", "Lazy(3600)", "Replicated('/clickhouse/databases/{database}', '{shard}', '{replica}')", "Ordinary"];

type Engine = "postgres" | "mysql" | "clickhouse";

const quote = (d: Engine, n: string) => (d === "postgres" ? '"' + n.replace(/"/g, '""') + '"' : d === "mysql" ? "`" + n.replace(/`/g, "``") + "`" : "`" + n.replace(/\\/g, "\\\\").replace(/`/g, "\\`") + "`");
/** A string literal: PostgreSQL keeps backslashes as they are (standard_conforming_strings); MySQL and ClickHouse escape them. */
const lit = (d: Engine, s: string) => "'" + (d === "postgres" ? s : s.replace(/\\/g, "\\\\")).replace(/'/g, "''") + "'";
/** A charset or collation name as is when it is a plain word, else as a string. */
const word = (d: Engine, s: string) => (/^\w+$/.test(s) ? s : lit(d, s));

/** The CREATE DATABASE (and COMMENT) the options make, for the given engine. */
export function createDatabaseSQL(d: Engine, o: NewDbOpts): string {
  const name = o.name.trim(), q = (n: string) => quote(d, n.trim()), t = (s: string) => s.trim();
  const ine = o.ifNotExists && d !== "postgres" ? "IF NOT EXISTS " : "";
  if (d === "postgres") {
    const w: string[] = [];
    if (t(o.owner)) w.push(`OWNER = ${q(o.owner)}`);
    // Another encoding or locale than template1's needs template0.
    const tpl = t(o.template) || (t(o.encoding) || t(o.collate) || t(o.ctype) ? "template0" : "");
    if (tpl) w.push(`TEMPLATE = ${quote(d, tpl)}`);
    if (t(o.encoding)) w.push(`ENCODING = ${lit(d, t(o.encoding))}`);
    if (t(o.collate)) w.push(`LC_COLLATE = ${lit(d, t(o.collate))}`);
    if (t(o.ctype)) w.push(`LC_CTYPE = ${lit(d, t(o.ctype))}`);
    if (t(o.tablespace)) w.push(`TABLESPACE = ${q(o.tablespace)}`);
    if (/^-?\d+$/.test(t(o.connLimit))) w.push(`CONNECTION LIMIT = ${t(o.connLimit)}`);
    let sql = `CREATE DATABASE ${quote(d, name)}` + (w.length ? "\n  WITH " + w.join("\n  ") : "") + ";";
    if (t(o.comment)) sql += `\nCOMMENT ON DATABASE ${quote(d, name)} IS ${lit(d, t(o.comment))};`;
    return sql;
  }
  if (d === "mysql") {
    return `CREATE DATABASE ${ine}${quote(d, name)}`
      + (t(o.charset) ? `\n  CHARACTER SET ${word(d, t(o.charset))}` : "")
      + (t(o.collation) ? `\n  COLLATE ${word(d, t(o.collation))}` : "") + ";";
  }
  return `CREATE DATABASE ${ine}${quote(d, name)}`
    + (t(o.cluster) ? ` ON CLUSTER ${q(o.cluster)}` : "")
    + (t(o.engine) ? `\n  ENGINE = ${t(o.engine)}` : "")
    + (t(o.comment) ? `\n  COMMENT ${lit(d, t(o.comment))}` : "") + ";";
}

const EMPTY: NewDbOpts = { name: "", ifNotExists: false, comment: "", owner: "", template: "", encoding: "", collate: "", ctype: "", tablespace: "", connLimit: "", charset: "utf8mb4", collation: "", cluster: "", engine: "" };

/** The name and the engine's options; "Open in a query tab" hands the SQL on (nothing runs here). */
export function NewDatabaseDialog({ conn, onClose, onOpen }: { conn: VaultEntry; onClose(): void; onOpen(sql: string, name: string): void }) {
  const d = driverOf(conn.driver).v as Engine;
  const [o, setO] = useState<NewDbOpts>(EMPTY);
  const set = <K extends keyof NewDbOpts>(k: K) => (v: NewDbOpts[K]) => setO((p) => ({ ...p, [k]: v }));
  const name = o.name.trim();
  const sql = createDatabaseSQL(d, { ...o, name: name || "my_database" });
  const go = () => {
    if (!name) return;
    onClose();
    onOpen(createDatabaseSQL(d, o), name);
  };
  const text = (label: string, k: keyof NewDbOpts, placeholder = "", list?: string, title?: string) => (
    <label className="f" title={title}>
      <span className="vault-lbl">{label}</span>
      <input className="input mono" value={o[k] as string} placeholder={placeholder} list={list} onChange={(e) => set(k)(e.target.value)} />
    </label>
  );
  const collations = MY_CHARSETS[o.charset.trim()] ?? Object.values(MY_CHARSETS).flat();
  return (
    <Dialog plain title={`New database on ${conn.name}`} sub="The SQL opens in a query tab; nothing runs until you run it there." onClose={onClose} onSubmit={go}
      foot={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" className="btn primary" disabled={!name}>Open in a query tab</button></>}>
      <div style={{ display: "flex", flexDirection: "column", gap: 10 }}>
        <label className="f">
          <span className="vault-lbl">Name</span>
          <input className="input mono" autoFocus value={o.name} placeholder="my_database" onChange={(e) => set("name")(e.target.value)} />
        </label>
        {d !== "postgres" && <label className="dbx-check"><input type="checkbox" checked={o.ifNotExists} onChange={(e) => set("ifNotExists")(e.target.checked)} /><span>IF NOT EXISTS</span></label>}
        {d === "postgres" && <>
          <div className="vault-grid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            {text("Encoding", "encoding", "server default", "newdb-enc")}
            {text("Template", "template", o.encoding.trim() || o.collate.trim() || o.ctype.trim() ? "template0" : "template1", "newdb-tpl", "Another encoding or locale than template1's needs template0 — used when this is left empty")}
            {text("LC_COLLATE", "collate", "server default", "newdb-loc", "Sort order of strings")}
            {text("LC_CTYPE", "ctype", "server default", "newdb-loc", "Character classification (upper/lower case…)")}
            {text("Owner", "owner", "you")}
            {text("Tablespace", "tablespace", "pg_default")}
            {text("Connection limit", "connLimit", "-1 (no limit)")}
          </div>
          {text("Comment", "comment")}
          <datalist id="newdb-enc">{PG_ENCODINGS.map((x) => <option key={x} value={x} />)}</datalist>
          <datalist id="newdb-loc">{PG_LOCALES.map((x) => <option key={x} value={x} />)}</datalist>
          <datalist id="newdb-tpl">{PG_TEMPLATES.map((x) => <option key={x} value={x} />)}</datalist>
        </>}
        {d === "mysql" && <>
          <div className="vault-grid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            <label className="f">
              <span className="vault-lbl">Character set</span>
              <input className="input mono" value={o.charset} placeholder="server default" list="newdb-cs" onChange={(e) => setO((p) => ({ ...p, charset: e.target.value, collation: "" }))} />
            </label>
            {text("Collation", "collation", "the charset's default", "newdb-coll")}
          </div>
          <datalist id="newdb-cs">{Object.keys(MY_CHARSETS).map((x) => <option key={x} value={x} />)}</datalist>
          <datalist id="newdb-coll">{collations.map((x) => <option key={x} value={x} />)}</datalist>
        </>}
        {d === "clickhouse" && <>
          <div className="vault-grid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            {text("Engine", "engine", "Atomic (default)", "newdb-eng")}
            {text("ON CLUSTER", "cluster", "none")}
          </div>
          {text("Comment", "comment")}
          <datalist id="newdb-eng">{CH_ENGINES.map((x) => <option key={x} value={x} />)}</datalist>
        </>}
        <div className="f">
          <span className="vault-lbl">SQL</span>
          <pre className="mono" style={{ margin: 0, padding: 8, borderRadius: 6, background: "var(--bg-hover)", whiteSpace: "pre-wrap", wordBreak: "break-word", fontSize: "var(--fs-sm)" }}>{sql}</pre>
        </div>
      </div>
    </Dialog>
  );
}
