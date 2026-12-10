// ClickHouse's Info page of a table (API-DB-CH-TABLE-STATS): its engine and keys, what its active parts hold on
// disk, how well each column compresses, and its partitions — what the Cloud console's and DBeaver's table views show.
import "../styles/dbmon.css";
import { useEffect, useState } from "react";
import { Icon } from "../components/Icon";
import { api, errMsg } from "../lib/ipc";
import type { DBTab } from "../store/db";
import type { CHTableStats } from "../lib/types";

const size = (n: number) => {
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0, v = n;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return `${i && v < 10 ? v.toFixed(1) : Math.round(v)} ${u[i]}`;
};
const ratio = (u: number, c: number) => (c ? `${(u / c).toFixed(1)}×` : "—");

function Card({ label, value, sub, tone }: { label: string; value: string; sub?: string; tone?: "warn" | "bad" }) {
  return (
    <div className={"mon-card" + (tone ? " " + tone : "")}>
      <div className="l">{label}</div>
      <div className="v">{value}</div>
      {sub && <div className="s">{sub}</div>}
    </div>
  );
}

export function CHInfo({ tab }: { tab: DBTab }) {
  const [st, setSt] = useState<CHTableStats>();
  const [err, setErr] = useState<string>();
  const [ver, setVer] = useState(0);
  useEffect(() => {
    let live = true;
    setErr(undefined);
    api.chTableStats(tab.conn, tab.database ?? "", tab.schema!, tab.table!).then((s) => { if (live) setSt(s); }, (e) => { if (live) setErr(errMsg(e)); });
    return () => { live = false; };
  }, [tab.conn, tab.database, tab.schema, tab.table, ver]);
  if (err) return <div className="mon-err">{err}</div>;
  if (!st) return <div className="dbx-pad faint">Reading the table's parts and columns…</div>;
  const keys: [string, string | undefined][] = [
    ["Engine", st.engine],
    ["ORDER BY", st.sortingKey],
    ["PRIMARY KEY", st.primaryKey && st.primaryKey !== st.sortingKey ? st.primaryKey : undefined],
    ["PARTITION BY", st.partitionKey],
    ["SAMPLE BY", st.samplingKey],
    ["TTL", st.ttl],
    ["Comment", st.comment],
  ];
  const cols = [...st.columns].sort((a, b) => b.compressed - a.compressed);
  const colTotal = Math.max(1, cols.reduce((a, c) => a + c.compressed, 0));
  return (
    <div className="mon-dash">
      <div className="ch-info-bar">
        <span className="faint">Active parts only — what queries read now</span>
        <span className="spacer" />
        <button type="button" className="btn sm" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={12} />Refresh</button>
      </div>
      <div className="mon-cards">
        <Card label="Rows" value={st.rows.toLocaleString()} />
        <Card label="On disk" value={size(st.bytes)} sub={st.uncompressed ? `${size(st.uncompressed)} uncompressed` : undefined} />
        <Card label="Compression" value={ratio(st.uncompressed, st.compressed)} />
        <Card label="Active parts" value={st.parts.toLocaleString()} sub={st.parts ? `most in one partition: ${st.maxParts}` : undefined} tone={st.maxParts >= 1000 ? "bad" : st.maxParts >= 300 ? "warn" : undefined} />
        <Card label="Partitions" value={st.partitions.toLocaleString()} />
        <Card label="Last write" value={st.newest ? st.newest.slice(0, 10) : "—"} sub={st.newest ? st.newest.slice(11) : undefined} />
      </div>
      <section className="mon-box">
        <h4>Engine and keys</h4>
        <dl className="ch-keys">
          {keys.filter(([, v]) => v).map(([k, v]) => <div key={k}><dt>{k}</dt><dd className="mono">{v}</dd></div>)}
        </dl>
        {st.sortingKey && <div className="faint">Rows are stored sorted by ORDER BY and found through PRIMARY KEY; their columns can't be changed with UPDATE.</div>}
      </section>
      <section className="mon-box">
        <h4>Columns by size on disk</h4>
        <div className="dbx-grid-wrap">
          <table className="dbx-grid">
            <thead><tr><th>Column</th><th>Type</th><th>Codec</th><th>Compressed</th><th>Uncompressed</th><th>Ratio</th><th>Share</th></tr></thead>
            <tbody>
              {cols.map((c) => (
                <tr key={c.name}>
                  <td>{c.name}</td><td className="mono">{c.type}</td><td className="mono">{c.codec || "default"}</td>
                  <td>{size(c.compressed)}</td><td>{size(c.uncompressed)}</td><td>{ratio(c.uncompressed, c.compressed)}</td>
                  <td><span className="mon-meter"><i style={{ width: `${(100 * c.compressed) / colTotal}%` }} /></span> {Math.round((100 * c.compressed) / colTotal)}%</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
      {st.top.length > 0 && (
        <section className="mon-box">
          <h4>Partitions{st.partitions > st.top.length ? ` (the latest ${st.top.length} of ${st.partitions})` : ""}</h4>
          <div className="dbx-grid-wrap">
            <table className="dbx-grid">
              <thead><tr><th>Partition</th><th>Rows</th><th>On disk</th><th>Parts</th></tr></thead>
              <tbody>
                {st.top.map((p) => (
                  <tr key={p.partition}>
                    <td className="mono">{p.partition}</td><td>{p.rows.toLocaleString()}</td><td>{size(p.bytes)}</td>
                    <td className={p.parts >= 300 ? "mon-hot" : ""}>{p.parts}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}
    </div>
  );
}
