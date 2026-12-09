// S3 object storage in the Database tool (P89): browse buckets, prefixes and
// objects, inspect HeadObject metadata/tags and preview small text/image files.
import "../styles/redis.css";
import "../styles/s3.css";
import { Fragment, useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { create } from "zustand";
import { Icon } from "../components/Icon";
import { PanelEdge } from "../components/PanelEdge";
import { api, errMsg, isCancelled } from "../lib/ipc";
import { keyClick } from "../lib/a11y";
import { askText } from "../lib/menu";
import type { DBInfo, S3Bucket, S3BucketList, S3Event, S3Object, S3ObjectHead, S3Preview, S3Tag, S3TransferReq, VaultEntry } from "../lib/types";
import { fmtSize } from "../lib/util";
import { useApp } from "../store/shell";
import { useDB, type DBTab } from "../store/db";
import { ErrLine } from "./ssh/parts";

function fmtDate(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** How a presigned link's expiry reads: "1 minute", "15 minutes", "1 hour", "7 days". */
function ttlLabel(s: number): string {
  if (s < 3600) return s === 60 ? "1 minute" : `${s / 60} minutes`;
  if (s < 86400) return s === 3600 ? "1 hour" : `${s / 3600} hours`;
  return s === 86400 ? "1 day" : `${s / 86400} days`;
}

/** Sidebar navigation under an open S3 connection: Buckets root plus listed buckets. */
export function S3Nav({ conn }: { conn: VaultEntry }) {
  const tab = useDB((d) => d.tabs.find((t) => t.id === d.active));
  const st = useDB((d) => d.conns[conn.id]);
  const D = useDB.getState();
  const buckets = st?.status === "open" ? st.info.databases ?? [] : [];
  const activeS3 = tab?.kind === "s3" && tab.conn === conn.id;
  return (
    <>
      <div className={"dbx-node schema" + (activeS3 && !tab.sbucket ? " here" : "")} title="All buckets" role="button" tabIndex={0} onClick={() => D.openS3(conn.id, "")} onKeyDown={keyClick(() => D.openS3(conn.id, ""))}>
        <Icon name="box" size={12} /><span className="grow ellipsis">Buckets</span>
        {buckets.length > 0 && <span className="dbx-n">{buckets.length}</span>}
      </div>
      {buckets.map((b) => (
        <div key={b} className={"dbx-node table" + (activeS3 && tab.sbucket === b ? " here" : "")} title={b} role="button" tabIndex={0} onClick={() => D.openS3(conn.id, b)} onKeyDown={keyClick(() => D.openS3(conn.id, b))}>
          <Icon name="folder" size={12} /><span className="grow ellipsis mono">{b}</span>
        </div>
      ))}
    </>
  );
}

/** The folders of a prefix, each with the prefix that opens it: "a/b/" → a (a/), b (a/b/). */
function crumbsOf(prefix: string): { name: string; prefix: string }[] {
  const out: { name: string; prefix: string }[] = [];
  let at = "";
  for (const part of prefix.split("/").slice(0, -1)) {
    at += part + "/";
    out.push({ name: part || "/", prefix: at });
  }
  return out;
}

/** An S3 connection's workspace tab: header breadcrumb, bucket list or opened bucket. */
export function S3Workspace({ tab, conn, info }: { tab: DBTab; conn: VaultEntry; info: DBInfo }) {
  const D = useDB.getState();
  const prefix = tab.sprefix ?? "";
  const openBucket = (name: string) => D.patchTab(tab.id, { sbucket: name, sprefix: "" });
  const backToBuckets = () => D.patchTab(tab.id, { sbucket: undefined, sprefix: undefined });
  const openPrefix = (p: string) => D.patchTab(tab.id, { sprefix: p });
  return (
    <div className="rds s3-root" data-s3="workspace">
      <div className="rds-nav s3-nav">
        <div className="s3-crumbs">
          <button className={"rds-navb s3-crumb" + (!tab.sbucket ? " on" : "")} data-s3="crumb-buckets" onClick={backToBuckets}>
            <Icon name="box" size={13} />Buckets
          </button>
          {tab.sbucket && (
            <>
              <span className="s3-sep">/</span>
              <button className={"rds-navb s3-crumb mono" + (!prefix ? " on" : "")} data-s3="crumb-bucket" onClick={() => openPrefix("")}>
                {tab.sbucket}
              </button>
              {crumbsOf(prefix).map((c, i, all) => (
                <Fragment key={c.prefix}>
                  <span className="s3-sep">/</span>
                  <button className={"rds-navb s3-crumb mono" + (i === all.length - 1 ? " on" : "")} data-s3="crumb-prefix" data-prefix={c.prefix} onClick={() => openPrefix(c.prefix)}>
                    {c.name}
                  </button>
                </Fragment>
              ))}
            </>
          )}
        </div>
        <span className="spacer" />
        <span className="faint rds-ver">{info.version || "AWS S3"}{info.database ? ` · ${info.database}` : ""}{info.via ? ` · through ${info.via}` : ""}</span>
      </div>
      {!tab.sbucket
        ? <BucketListView conn={conn} onOpen={openBucket} />
        : <BucketView key={tab.sbucket + "\n" + prefix} conn={conn} bucket={tab.sbucket} prefix={prefix} onPrefix={openPrefix} />}
    </div>
  );
}

function BucketListView({ conn, onOpen }: { conn: VaultEntry; onOpen(bucket: string): void }) {
  const [res, setRes] = useState<S3BucketList>();
  const [err, setErr] = useState<string>();
  const [q, setQ] = useState("");
  const [ver, setVer] = useState(0);
  const [manual, setManual] = useState("");
  const [openBusy, setOpenBusy] = useState(false);
  const [openErr, setOpenErr] = useState<string>();

  useEffect(() => {
    const ac = new AbortController();
    setErr(undefined);
    void (async () => {
      try {
        const r = await api.s3Buckets(conn.id, ac.signal);
        if (!ac.signal.aborted) setRes(r);
      } catch (e) {
        if (!ac.signal.aborted && !isCancelled(e)) setErr(errMsg(e));
      }
    })();
    return () => ac.abort();
  }, [conn.id, ver]);

  const needle = q.trim().toLowerCase();
  const buckets = useMemo(() => {
    const list = res?.buckets ?? [];
    return (needle ? list.filter((b) => b.name.toLowerCase().includes(needle) || (b.region ?? "").toLowerCase().includes(needle)) : list)
      .slice().sort((a, b) => a.name.localeCompare(b.name));
  }, [res, needle]);

  const openByName = async (ev: FormEvent) => {
    ev.preventDefault();
    const name = manual.trim();
    if (!name || openBusy) return;
    setOpenBusy(true);
    setOpenErr(undefined);
    try {
      const b: S3Bucket = await api.s3CheckBucket(conn.id, name);
      onOpen(b.name);
    } catch (e) {
      if (!isCancelled(e)) setOpenErr(errMsg(e));
    } finally {
      setOpenBusy(false);
    }
  };

  // AC4: a bucket is made from its name and region; AC5: a production connection asks for the name typed before a
  // bucket goes, and read only refuses both here already.
  const makeBucket = async (ev: { clientX: number; clientY: number }) => {
    if (conn.readOnly) return;
    setOpenErr(undefined);
    try {
      const name = await askText(ev.clientX, ev.clientY, "New bucket's name (3–63 lower-case letters, digits, dots, hyphens)");
      if (!name) return;
      const region = (await askText(ev.clientX, ev.clientY, `Region for ${name}`, "us-east-1", "us-east-1")) ?? "us-east-1";
      const b = await api.s3CreateBucket(conn.id, name, region);
      useApp.getState().notify(`Made bucket ${b.name} (${b.region || "us-east-1"})`);
      setVer((v) => v + 1);
    } catch (e) {
      if (!isCancelled(e)) setOpenErr(errMsg(e));
    }
  };
  const dropBucket = async (ev: { clientX: number; clientY: number; stopPropagation(): void }, name: string) => {
    ev.stopPropagation();
    if (conn.readOnly) return;
    setOpenErr(undefined);
    try {
      const yes = await useApp.getState().confirm({
        title: `Delete bucket ${name}?`,
        body: ["Only an empty bucket can go: one that still holds objects is refused, and nothing in it is deleted.", "Deleting a bucket cannot be undone."],
        ok: "Delete bucket", danger: true,
      });
      if (!yes) return;
      if (conn.prod && (await askText(ev.clientX, ev.clientY, `Type ${name} to delete the bucket`, name))?.trim() !== name) return;
      await api.s3DeleteBucket(conn.id, name);
      useApp.getState().notify(`Deleted bucket ${name}`);
      setVer((v) => v + 1);
    } catch (e) {
      if (!isCancelled(e)) setOpenErr(errMsg(e));
    }
  };

  return (
    <div className="rds-browser">
      <div className="dbx-bar">
        {!res?.listDenied && (
          <input className="input search rds-search" value={q} placeholder="Filter buckets" onChange={(e) => setQ(e.target.value)} />
        )}
        {res && !res.listDenied && (
          <span className="faint rds-count" title={res.fixed ? "The buckets set on the connection (its Buckets field), not every bucket of the account" : undefined}>{buckets.length} {buckets.length === 1 ? "bucket" : "buckets"}{res.fixed ? " · set on the connection" : ""}</span>
        )}
        <span className="spacer" />
        {!res?.listDenied && (
          <form className="s3-quick-open" onSubmit={(e) => void openByName(e)}>
            <input className="input mono s3-quick-in" value={manual} placeholder="Open bucket by name…" spellCheck={false} onChange={(e) => { setManual(e.target.value); setOpenErr(undefined); }} />
            <button type="submit" className="btn sm" disabled={openBusy || !manual.trim()}>{openBusy ? "Opening…" : "Open"}</button>
          </form>
        )}
        <button className="btn sm" data-s3="new-bucket" disabled={!!conn.readOnly} onClick={(e) => void makeBucket(e)}
          title={conn.readOnly ? "This connection is read only: making a bucket is refused (turn Read only off on its Advanced page)" : "Make a bucket: its name and region"}>
          <Icon name="plus" size={12} />New bucket…
        </button>
        <button className="btn ghost sm icon" title="Refresh" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {!res?.listDenied && openErr && <div className="rds-err" data-s3="bucket-error"><ErrLine err={openErr} /></div>}
      {!res ? !err && <div className="dbx-empty">Listing buckets…</div> : res.listDenied ? (
        <div className="s3-denied" data-s3="list-denied">
          <div className="s3-denied-card">
            <div className="s3-denied-head"><Icon name="lock" size={15} /><b>ListBuckets isn&apos;t allowed for these credentials</b></div>
            <p className="faint">This key cannot list all buckets, but you can still open a bucket directly by name.</p>
            {res.error && <div className="s3-denied-msg mono">{res.error}</div>}
            <form className="s3-manual" data-s3="manual-bucket-form" onSubmit={(e) => void openByName(e)}>
              <input className="input mono" data-s3="manual-bucket-input" autoFocus value={manual} placeholder="Bucket name (e.g. my-bucket)" spellCheck={false}
                onChange={(e) => { setManual(e.target.value); setOpenErr(undefined); }} />
              <button type="submit" className="btn primary sm" data-s3="manual-bucket-open" disabled={openBusy || !manual.trim()}>
                {openBusy ? "Checking…" : "Open bucket"}
              </button>
            </form>
            {openErr && <div className="s3-denied-err" data-s3="manual-bucket-error"><ErrLine err={openErr} /></div>}
          </div>
        </div>
      ) : !buckets.length ? (
        <div className="dbx-empty">{needle ? "No bucket matches." : "No buckets in this account."}</div>
      ) : (
        <div className="rds-table-wrap">
          <table className="rds-table s3-table" data-s3="bucket-list">
            <thead><tr><th>Bucket</th><th className="s3-col-region">Region</th><th className="s3-col-date">Created</th><th className="s3-col-act" /></tr></thead>
            <tbody>
              {buckets.map((b) => (
                <tr key={b.name} className="rds-link" data-s3="bucket-row" data-bucket={b.name} onClick={() => onOpen(b.name)}>
                  <td className="mono s3-bname"><Icon name="box" size={13} /><span>{b.name}</span></td>
                  <td className="mono faint" data-s3="bucket-region">{b.region || "—"}</td>
                  <td className="mono faint s3-date" data-s3="bucket-created" title={b.created || undefined}>{fmtDate(b.created)}</td>
                  <td className="s3-act">
                    <button className="btn ghost xs icon s3-bdel" data-s3="bucket-delete" data-bucket={b.name} disabled={!!conn.readOnly}
                      title={conn.readOnly ? "This connection is read only: deleting a bucket is refused" : `Delete ${b.name} — only when it is empty`}
                      onClick={(e) => void dropBucket(e, b.name)}>
                      <Icon name="trash" size={11} />
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

/** Objects up to this size are previewed (as text or an image). */
const PREVIEW_MAX = 1 << 20;

/** This window's S3 transfers by id, as the core's "s3" events tell them (start, progress, end). */
const useS3X = create<{ jobs: Record<string, S3Event> }>(() => ({ jobs: {} }));
let s3Listening = false;
function listenS3() {
  if (s3Listening) return;
  s3Listening = true;
  api.onS3((e) => useS3X.setState((s) => ({ jobs: { ...s.jobs, [e.id]: { ...s.jobs[e.id], ...e } } })));
}

/** Inside a bucket: the folders and objects under prefix, 1,000 a page with "Load more". The filter is sent to S3
 *  as the listing's prefix (prefix + what was typed), never applied here. */
function BucketView({ conn, bucket, prefix, onPrefix }: { conn: VaultEntry; bucket: string; prefix: string; onPrefix(p: string): void }) {
  const [q, setQ] = useState("");
  const [sent, setSent] = useState("");
  const [prefixes, setPrefixes] = useState<string[]>([]);
  const [objects, setObjects] = useState<S3Object[]>([]);
  const [next, setNext] = useState<string>();
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState<string>();
  const [ver, setVer] = useState(0);
  const [sel, setSel] = useState<string>();
  // The rows ticked for download: object keys, and prefixes (ending in "/") for everything under them.
  const [checked, setChecked] = useState<Set<string>>(() => new Set());
  const ac = useRef<AbortController | undefined>(undefined);
  // Uploads (US-P89.2.2): Upload… or files dragged from Finder go into the folder open here. Finder's drop comes from
  // the window (windows.go) for the element marked data-s3-drop, so each view has its own id.
  const [dropId] = useState(() => "s3-" + Math.random().toString(36).slice(2));
  const [xErr, setXErr] = useState<string>();
  const allJobs = useS3X((s) => s.jobs);
  const jobs = useMemo(() => Object.values(allJobs).filter((j) => j.connId === conn.id && j.bucket === bucket), [allJobs, conn.id, bucket]);
  const seen = useRef(new Set(Object.values(useS3X.getState().jobs).filter((j) => j.done).map((j) => j.id)));
  useEffect(() => {
    let fresh = false;
    for (const j of jobs) {
      if (j.done && !seen.current.has(j.id)) {
        seen.current.add(j.id);
        if (!j.error && j.kind === "put") fresh = true;
      }
    }
    if (fresh) setVer((v) => v + 1); // what went up shows; a download changes nothing here
  }, [jobs]);
  const upload = useCallback(async (paths: string[]) => {
    if (!paths.length) return;
    setXErr(undefined);
    const req: S3TransferReq = { id: conn.id, kind: "put", bucket, prefix, paths };
    try {
      // AC4: names already in the bucket are replaced only once the user says so; a read only connection refuses here.
      const there = await api.s3UploadConflicts(req);
      if (there.length) {
        const more = there.length > 10 ? [`and ${(there.length - 10).toLocaleString()} more`] : [];
        const yes = await useApp.getState().confirm({
          title: there.length === 1 ? `Replace ${there[0]}?` : `Replace ${there.length.toLocaleString()} objects?`,
          body: [`Already in ${bucket}:`, ...there.slice(0, 10), ...more, "Uploading replaces them."],
          ok: "Replace", danger: true,
        });
        if (!yes) return;
      }
      await api.s3Transfer({ ...req, overwrite: true });
    } catch (e) {
      setXErr(errMsg(e));
    }
  }, [conn.id, bucket, prefix]);
  const pick = async () => {
    try {
      await upload(await api.s3PickUpload());
    } catch (e) {
      setXErr(errMsg(e));
    }
  };
  // Downloads (US-P89.2.2 AC2): the rows ticked (objects, and folders with everything under them), or else the object
  // open in the detail pane, into a folder on this Mac the user picks.
  const toGet = checked.size ? [...checked] : sel ? [sel] : [];
  const download = async () => {
    if (!toGet.length) return;
    setXErr(undefined);
    try {
      const dir = await api.pickFolder(toGet.length === 1 ? `Download ${toGet[0].slice(prefix.length) || toGet[0]} to` : `Download ${toGet.length} items to`);
      if (!dir) return;
      await api.s3Transfer({ id: conn.id, kind: "get", bucket, keys: toGet, dir });
    } catch (e) {
      if (!isCancelled(e)) setXErr(errMsg(e));
    }
  };
  // Changes (US-P89.2.3): the rows ticked (objects, and folders with everything under them), or else the object open,
  // are deleted, copied or moved; Rename… changes the open object's key; New folder… makes an empty marker ending in /.
  const toAct = checked.size ? [...checked] : sel ? [sel] : [];
  const reload = () => { setChecked(new Set()); setSel(undefined); setVer((v) => v + 1); };
  const del = async (ev: { clientX: number; clientY: number }) => {
    if (!toAct.length || conn.readOnly) return;
    setXErr(undefined);
    try {
      // AC1: what goes is listed first, so the confirm can say how many objects a prefix holds.
      const plan = await api.s3DeletePreview({ id: conn.id, bucket, keys: toAct });
      if (!plan.length) { setXErr("Nothing to delete: the folders hold no objects."); return; }
      const many = plan.length.toLocaleString();
      const more = plan.length > 10 ? [`and ${(plan.length - 10).toLocaleString()} more`] : [];
      const yes = await useApp.getState().confirm({
        title: plan.length === 1 ? `Delete ${plan[0]}?` : `Delete ${many} objects?`,
        body: [`In ${bucket}:`, ...plan.slice(0, 10), ...more, "Deleting cannot be undone."],
        ok: plan.length === 1 ? "Delete" : `Delete ${many}`, danger: true,
      });
      if (!yes) return;
      // AC5: a production connection asks for its bucket's name, typed: a mistyped one deletes nothing.
      if (conn.prod && (await askText(ev.clientX, ev.clientY, `Type ${bucket} to delete ${many} object${plan.length === 1 ? "" : "s"}`, bucket))?.trim() !== bucket) return;
      const n = await api.s3Delete({ id: conn.id, bucket, keys: toAct });
      useApp.getState().notify(`Deleted ${n.toLocaleString()} object${n === 1 ? "" : "s"} from ${bucket}`);
      reload();
    } catch (e) {
      if (!isCancelled(e)) setXErr(errMsg(e));
    }
  };
  const transferTo = async (ev: { clientX: number; clientY: number }, move: boolean) => {
    if (!toAct.length || conn.readOnly) return;
    setXErr(undefined);
    const verb = move ? "Move" : "Copy";
    try {
      // AC2: one line — a bucket, or bucket/prefix — so the bucket's root and a cancel stay different answers.
      const to = await askText(ev.clientX, ev.clientY, `${verb} ${toAct.length} item${toAct.length === 1 ? "" : "s"} to — bucket or bucket/prefix`, bucket + "/" + prefix, bucket + "/" + prefix);
      if (!to) return;
      const cut = to.indexOf("/");
      const dstBucket = (cut < 0 ? to : to.slice(0, cut)).trim();
      const dstPrefix = cut < 0 ? "" : to.slice(cut + 1).replace(/^\/+/, "");
      if (!dstBucket) { setXErr(`Enter the bucket to ${verb.toLowerCase()} to.`); return; }
      const n = await api.s3Copy({ id: conn.id, bucket, keys: toAct, dstBucket, dstPrefix, move });
      useApp.getState().notify(`${move ? "Moved" : "Copied"} ${n.toLocaleString()} object${n === 1 ? "" : "s"} to ${dstBucket}${dstPrefix ? "/" + dstPrefix : ""}`);
      reload();
    } catch (e) {
      if (!isCancelled(e)) setXErr(errMsg(e));
    }
  };
  const rename = async (ev: { clientX: number; clientY: number }) => {
    if (conn.readOnly || !sel || sel.endsWith("/")) return;
    setXErr(undefined);
    try {
      // AC3: the whole key, so an object can move to another prefix in the same go.
      const next = await askText(ev.clientX, ev.clientY, `New key for ${sel}` , sel.slice(sel.lastIndexOf("/") + 1), sel);
      if (!next || next === sel) return;
      await api.s3Rename({ id: conn.id, bucket, key: sel, newKey: next });
      useApp.getState().notify(`Renamed to ${next}`);
      reload();
    } catch (e) {
      if (!isCancelled(e)) setXErr(errMsg(e));
    }
  };
  const mkdir = async (ev: { clientX: number; clientY: number }) => {
    if (conn.readOnly) return;
    setXErr(undefined);
    try {
      // AC3: a folder is an empty object whose key ends in / — made under the folder open here.
      const name = await askText(ev.clientX, ev.clientY, `New folder in ${bucket}/${prefix}`, "name");
      if (!name) return;
      const key = await api.s3Mkdir(conn.id, bucket, prefix + name);
      useApp.getState().notify(`Made folder ${key}`);
      setVer((v) => v + 1);
    } catch (e) {
      if (!isCancelled(e)) setXErr(errMsg(e));
    }
  };
  useEffect(() => {
    listenS3();
    // api.* goes through detection (ipc.ts's Proxy): the unsubscribe comes as a promise.
    const off = api.onS3Drop((d) => { if (d.target === dropId) void upload(d.paths); });
    return () => { void Promise.resolve(off).then((f) => f()); };
  }, [dropId, upload]);

  // The filter goes to the server once typing pauses.
  useEffect(() => {
    const t = setTimeout(() => setSent(q), 300);
    return () => clearTimeout(t);
  }, [q]);

  const load = useCallback(async (token?: string) => {
    ac.current?.abort();
    const c = (ac.current = new AbortController());
    setLoading(true);
    setErr(undefined);
    try {
      const r = await api.s3Objects(conn.id, { bucket, prefix: prefix + sent, token }, c.signal);
      if (c.signal.aborted) return;
      setPrefixes((p) => (token ? [...p, ...r.prefixes] : r.prefixes));
      setObjects((o) => (token ? [...o, ...r.objects] : r.objects));
      setNext(r.next || undefined);
    } catch (e) {
      if (!c.signal.aborted && !isCancelled(e)) setErr(errMsg(e));
    } finally {
      if (!c.signal.aborted) setLoading(false);
    }
  }, [conn.id, bucket, prefix, sent]);

  useEffect(() => {
    setPrefixes([]);
    setObjects([]);
    setNext(undefined);
    setSel(undefined);
    setChecked(new Set());
    void load();
    return () => ac.current?.abort();
  }, [load, ver]);

  const name = (k: string) => k.slice(prefix.length) || k;
  const empty = !loading && !err && !prefixes.length && !objects.length;
  const rowKeys = useMemo(() => [...prefixes, ...objects.map((o) => o.key)], [prefixes, objects]);
  const allOn = rowKeys.length > 0 && rowKeys.every((k) => checked.has(k));
  const tick = (k: string) => setChecked((c) => {
    const n = new Set(c);
    if (n.has(k)) n.delete(k); else n.add(k);
    return n;
  });
  const tickAll = () => setChecked(allOn ? new Set() : new Set(rowKeys));
  const stop = (e: { stopPropagation(): void }) => e.stopPropagation(); // ticking a row doesn't open it
  return (
    <div className="s3-bucket-open" data-s3="bucket-open" data-file-drop-target="" data-s3-drop={dropId}>
      <div className="dbx-bar">
        <input className="input search rds-search mono" data-s3="prefix-filter" value={q} spellCheck={false}
          placeholder={prefix ? `Filter ${prefix} by prefix…` : "Filter by prefix…"} title="Sent to S3 as the listing's prefix: the names that start with it"
          onChange={(e) => setQ(e.target.value)} />
        <span className="faint rds-count" data-s3="object-count">
          {prefixes.length ? `${prefixes.length.toLocaleString()} ${prefixes.length === 1 ? "folder" : "folders"} · ` : ""}
          {objects.length.toLocaleString()} {objects.length === 1 ? "object" : "objects"}{next ? " — more on the server" : ""}
        </span>
        <span className="spacer" />
        {loading && <span className="spinner sm" title="Listing…" />}
        <button className="btn sm" data-s3="upload" disabled={!!conn.readOnly} onClick={() => void pick()}
          title={conn.readOnly ? "This connection is read only: uploads are refused (turn Read only off on its Advanced page)" : `Upload files or folders into ${bucket}/${prefix} — or drag them here from Finder`}>
          <Icon name="upload" size={12} />Upload…
        </button>
        <button className="btn sm" data-s3="download" disabled={!toGet.length}
          title={toGet.length ? `Download ${toGet.length === 1 ? toGet[0] : `${toGet.length} items`} into a folder on this Mac` : "Tick objects or folders, or open an object, to download them"}
          onClick={() => void download()}>
          <Icon name="download" size={12} />Download…{checked.size > 1 ? ` (${checked.size})` : ""}
        </button>
        <span className="dbx-tool-sep" />
        <button className="btn sm" data-s3="mkdir" disabled={!!conn.readOnly} onClick={(e) => void mkdir(e)}
          title={conn.readOnly ? "This connection is read only: making a folder is refused" : `Make a folder in ${bucket}/${prefix}`}>
          <Icon name="folder" size={12} />New folder…
        </button>
        <button className="btn sm" data-s3="copy" disabled={!toAct.length || !!conn.readOnly} onClick={(e) => void transferTo(e, false)}
          title={conn.readOnly ? "This connection is read only: copying is refused" : toAct.length ? `Copy ${toAct.length === 1 ? toAct[0] : `${toAct.length} items`} to another prefix or bucket` : "Tick objects or folders, or open an object, to copy them"}>
          <Icon name="copy" size={12} />Copy…
        </button>
        <button className="btn sm" data-s3="move" disabled={!toAct.length || !!conn.readOnly} onClick={(e) => void transferTo(e, true)}
          title={conn.readOnly ? "This connection is read only: moving is refused" : toAct.length ? `Move ${toAct.length === 1 ? toAct[0] : `${toAct.length} items`} (copy, then delete the source)` : "Tick objects or folders, or open an object, to move them"}>
          <Icon name="redo" size={12} />Move…
        </button>
        <button className="btn sm" data-s3="rename" disabled={!sel || !!conn.readOnly} onClick={(e) => void rename(e)}
          title={conn.readOnly ? "This connection is read only: renaming is refused" : sel ? `Rename ${sel}` : "Open an object to rename it"}>
          <Icon name="edit" size={12} />Rename…
        </button>
        <button className="btn sm danger" data-s3="delete" disabled={!toAct.length || !!conn.readOnly} onClick={(e) => void del(e)}
          title={conn.readOnly ? "This connection is read only: deleting is refused" : toAct.length ? `Delete ${toAct.length === 1 ? toAct[0] : `${toAct.length} items`} — the confirm says how many objects` : "Tick objects or folders, or open an object, to delete them"}>
          <Icon name="trash" size={12} />Delete…{checked.size > 1 ? ` (${checked.size})` : ""}
        </button>
        <button className="btn ghost sm icon" title="Refresh" onClick={() => setVer((v) => v + 1)}><Icon name="refresh" size={12} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {xErr && <div className="rds-err" data-s3="upload-error"><ErrLine err={xErr} /></div>}
      {jobs.length > 0 && <Transfers jobs={jobs} />}
      <div className="s3-split">
        <div className="rds-table-wrap">
          {empty ? (
            <div className="dbx-empty">{prefix + sent ? <>Nothing under <span className="mono">{prefix + sent}</span>.</> : "This bucket is empty."}</div>
          ) : (
            <table className="rds-table s3-objects" data-s3="object-list">
              <thead><tr>
                <th className="s3-col-check"><input type="checkbox" data-s3="check-all" title="Tick every row listed" checked={allOn} onChange={tickAll} /></th>
                <th>Name</th><th className="s3-col-size">Size</th><th className="s3-col-date">Modified</th><th className="s3-col-class">Storage class</th></tr></thead>
              <tbody>
                {prefixes.map((p) => (
                  <tr key={"/" + p} className="rds-link" data-s3="prefix-row" data-prefix={p} onClick={() => onPrefix(p)}>
                    <td className="s3-check" onClick={stop}><input type="checkbox" data-s3="check" checked={checked.has(p)} onChange={() => tick(p)} /></td>
                    <td className="mono"><span className="s3-name"><Icon name="folder" size={13} /><span>{name(p)}</span></span></td>
                    <td className="faint s3-num">—</td><td /><td />
                  </tr>
                ))}
                {objects.map((o) => (
                  <tr key={o.key} className={"rds-link" + (sel === o.key ? " on" : "")} data-s3="object-row" data-key={o.key} onClick={() => setSel(o.key)}>
                    <td className="s3-check" onClick={stop}><input type="checkbox" data-s3="check" checked={checked.has(o.key)} onChange={() => tick(o.key)} /></td>
                    <td className="mono" title={o.key}><span className="s3-name"><Icon name="file" size={13} /><span>{name(o.key)}</span></span></td>
                    <td className="mono s3-num" data-s3="object-size" title={`${o.size.toLocaleString()} bytes`}>{fmtSize(o.size)}</td>
                    <td className="mono faint s3-date" data-s3="object-modified" title={o.modified || undefined}>{fmtDate(o.modified)}</td>
                    <td className="mono faint" data-s3="object-class">{o.storageClass || "STANDARD"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {next && (
            <div className="s3-more">
              <button className="btn sm" data-s3="load-more" disabled={loading} onClick={() => void load(next)}>{loading ? "Loading…" : "Load more"}</button>
            </div>
          )}
        </div>
        {sel && <ObjectDetail key={sel} conn={conn} bucket={bucket} objKey={sel} onClose={() => setSel(undefined)} />}
      </div>
    </div>
  );
}

/** An object's HeadObject answer, a presigned link, its content type, Cache-Control and user metadata, its tags,
 *  and a preview when it is text or an image up to 1 MB (P89.2.1 AC4, P89.2.4). */
function ObjectDetail({ conn, bucket, objKey, onClose }: { conn: VaultEntry; bucket: string; objKey: string; onClose(): void }) {
  const [head, setHead] = useState<S3ObjectHead>();
  const [err, setErr] = useState<string>();
  const [pv, setPv] = useState<S3Preview>();
  const [pvErr, setPvErr] = useState<string>();
  const [ver, setVer] = useState(0);
  // A presigned link (AC1): GET reads, PUT replaces; the expiry is picked, a minute to 7 days.
  const [method, setMethod] = useState<"GET" | "PUT">("GET");
  const [ttl, setTtl] = useState(3600);
  const [link, setLink] = useState<string>();
  // The header editor (AC2) and the tag editor (AC3): null = not editing.
  const [metaEdit, setMetaEdit] = useState<{ contentType: string; cacheControl: string; rows: S3Tag[] }>();
  const [tagEdit, setTagEdit] = useState<S3Tag[]>();
  const [busy, setBusy] = useState(false);
  const [xErr, setXErr] = useState<string>();

  useEffect(() => {
    const ac = new AbortController();
    setErr(undefined);
    void (async () => {
      let h: S3ObjectHead;
      try {
        h = await api.s3Head(conn.id, bucket, objKey, ac.signal);
      } catch (e) {
        if (!ac.signal.aborted && !isCancelled(e)) setErr(errMsg(e));
        return;
      }
      if (ac.signal.aborted) return;
      setHead(h);
      if (h.size > PREVIEW_MAX) { setPv({ why: `${fmtSize(h.size)} — only objects up to 1 MB are previewed` }); return; }
      try {
        const p = await api.s3Preview(conn.id, bucket, objKey, ac.signal);
        if (!ac.signal.aborted) setPv(p);
      } catch (e) {
        if (!ac.signal.aborted && !isCancelled(e)) setPvErr(errMsg(e));
      }
    })();
    return () => ac.abort();
  }, [conn.id, bucket, objKey, ver]);

  const meta = Object.entries(head?.metadata ?? {});
  const tags = head?.tags ?? [];
  const readOnly = !!conn.readOnly;
  const noTags = head?.tagsSupported === false;

  // AC1: onto the clipboard — through the window first (a WebView may not grant navigator.clipboard), then the browser's.
  const copyLink = async (url: string): Promise<boolean> => {
    try { if (await api.copyText(url)) return true; } catch { /* try the browser */ }
    try { await navigator.clipboard.writeText(url); return true; } catch { return false; }
  };

  // AC1: make the link and put it on the clipboard; the field keeps it for a second copy.
  const presign = async () => {
    setBusy(true);
    setXErr(undefined);
    try {
      const url = await api.s3Presign({ id: conn.id, bucket, key: objKey, method, seconds: ttl });
      setLink(url);
      const copied = await copyLink(url);
      useApp.getState().notify(copied ? `Copied a ${method} link that lasts ${ttlLabel(ttl)}` : `Made a ${method} link that lasts ${ttlLabel(ttl)} — select it below to copy`);
    } catch (e) {
      setXErr(errMsg(e));
    } finally {
      setBusy(false);
    }
  };

  const openMeta = () => {
    if (!head) return;
    setXErr(undefined);
    setMetaEdit({
      contentType: head.contentType || "application/octet-stream",
      cacheControl: head.cacheControl ?? "",
      rows: Object.entries(head.metadata).map(([key, value]) => ({ key, value })),
    });
  };

  // AC2: the whole header set goes up — a metadata key left out is dropped, an empty Cache-Control cleared.
  const saveMeta = async () => {
    if (!metaEdit) return;
    setBusy(true);
    setXErr(undefined);
    try {
      const metadata: Record<string, string> = {};
      for (const r of metaEdit.rows) if (r.key.trim()) metadata[r.key.trim()] = r.value;
      setHead(await api.s3SetMeta({ id: conn.id, bucket, key: objKey, contentType: metaEdit.contentType.trim(), cacheControl: metaEdit.cacheControl.trim(), metadata }));
      setMetaEdit(undefined);
      useApp.getState().notify("Saved the object's headers");
    } catch (e) {
      setXErr(errMsg(e));
    } finally {
      setBusy(false);
    }
  };

  const openTags = () => {
    setXErr(undefined);
    setTagEdit(tags.map((t) => ({ ...t })));
  };

  // AC3: the whole set goes up (PutObjectTagging); an empty one removes every tag.
  const saveTags = async () => {
    if (!tagEdit) return;
    setBusy(true);
    setXErr(undefined);
    try {
      await api.s3SetTags({ id: conn.id, bucket, key: objKey, tags: tagEdit.filter((t) => t.key.trim()).map((t) => ({ key: t.key.trim(), value: t.value.trim() })) });
      setTagEdit(undefined);
      setVer((v) => v + 1);
      useApp.getState().notify("Saved the object's tags");
    } catch (e) {
      setXErr(errMsg(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <aside className="s3-detail" data-s3="object-detail">
      <PanelEdge name="s3" />
      <div className="s3-detail-head">
        <Icon name="file" size={13} />
        <span className="mono ellipsis grow" title={objKey}>{objKey.split("/").pop()}</span>
        <button className="btn ghost xs icon" title="Close" onClick={onClose}><Icon name="x" size={11} /></button>
      </div>
      {err && <div className="rds-err"><ErrLine err={err} /></div>}
      {xErr && <div className="rds-err"><ErrLine err={xErr} /></div>}
      {!head ? !err && <div className="dbx-empty">Reading the object…</div> : (
        <div className="s3-detail-body">
          <dl className="s3-props">
            <dt>Key</dt><dd className="mono" data-s3="detail-key">{head.key}</dd>
            <dt>Size</dt><dd>{fmtSize(head.size)} <span className="faint">({head.size.toLocaleString()} bytes)</span></dd>
            <dt>Content-Type</dt><dd className="mono" data-s3="detail-type">{head.contentType || "—"}</dd>
            <dt>ETag</dt><dd className="mono" data-s3="detail-etag">{head.etag || "—"}</dd>
            <dt>Modified</dt><dd className="mono">{fmtDate(head.modified)}</dd>
            <dt>Storage class</dt><dd className="mono">{head.storageClass || "STANDARD"}</dd>
            {head.versionId && <><dt>Version</dt><dd className="mono">{head.versionId}</dd></>}
            {head.cacheControl && <><dt>Cache-Control</dt><dd className="mono">{head.cacheControl}</dd></>}
            {head.contentEncoding && <><dt>Content-Encoding</dt><dd className="mono">{head.contentEncoding}</dd></>}
          </dl>

          <div className="s3-sec">Presigned link</div>
          <div className="s3-edit" data-s3="presign">
            <div className="s3-kvrow">
              <select className="input sm" data-s3="presign-method" value={method} onChange={(e) => setMethod(e.target.value as "GET" | "PUT")} title="GET reads the object; PUT lets anyone holding the link replace it">
                <option value="GET">GET — download</option>
                <option value="PUT" disabled={readOnly}>PUT — replace</option>
              </select>
              <select className="input sm" data-s3="presign-ttl" value={ttl} onChange={(e) => setTtl(Number(e.target.value))} title="How long the link works">
                <option value={60}>1 minute</option>
                <option value={900}>15 minutes</option>
                <option value={3600}>1 hour</option>
                <option value={86400}>1 day</option>
                <option value={604800}>7 days</option>
              </select>
              <button className="btn sm" data-s3="presign" disabled={busy} onClick={() => void presign()}
                title={readOnly && method === "PUT" ? "This connection is read only: a PUT link would let anyone replace the object" : `Make a ${method} link that lasts ${ttlLabel(ttl)} and copy it`}>
                <Icon name="external" size={12} />Create link
              </button>
            </div>
            {link && (
              <div className="s3-kvrow">
                <input className="input sm mono s3-link-in" data-s3="presign-url" readOnly value={link} onFocus={(e) => e.currentTarget.select()} title="The presigned link" />
                <button className="btn ghost sm" data-s3="presign-copy" onClick={() => void copyLink(link).then((ok) => useApp.getState().notify(ok ? "Link copied" : "Couldn't copy the link — select it and copy"))}>Copy</button>
              </div>
            )}
            {readOnly && <div className="faint s3-none" data-s3="presign-ro">This connection is read only: GET links work, a PUT link would replace the object.</div>}
          </div>

          <div className="s3-sec">Metadata</div>
          {metaEdit ? (
            <div className="s3-edit" data-s3="meta-editor">
              <input className="input sm mono" data-s3="meta-type" value={metaEdit.contentType} placeholder="Content-Type, e.g. text/plain"
                title="Content-Type" onChange={(e) => setMetaEdit({ ...metaEdit, contentType: e.target.value })} />
              <input className="input sm mono" data-s3="meta-cache" value={metaEdit.cacheControl} placeholder="Cache-Control (empty: none)"
                title="Cache-Control" onChange={(e) => setMetaEdit({ ...metaEdit, cacheControl: e.target.value })} />
              {metaEdit.rows.map((r, i) => (
                <div className="s3-kvrow" key={i}>
                  <input className="input sm mono" data-s3="meta-key" value={r.key} placeholder="key" title="Metadata key (x-amz-meta- is added)"
                    onChange={(e) => setMetaEdit({ ...metaEdit, rows: metaEdit.rows.map((x, j) => (j === i ? { ...x, key: e.target.value } : x)) })} />
                  <input className="input sm mono" data-s3="meta-value" value={r.value} placeholder="value" title="Metadata value"
                    onChange={(e) => setMetaEdit({ ...metaEdit, rows: metaEdit.rows.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)) })} />
                  <button className="btn ghost xs icon" title="Remove this key"
                    onClick={() => setMetaEdit({ ...metaEdit, rows: metaEdit.rows.filter((_, j) => j !== i) })}><Icon name="x" size={10} /></button>
                </div>
              ))}
              <div className="s3-kvrow">
                <button className="btn ghost xs" data-s3="meta-add" onClick={() => setMetaEdit({ ...metaEdit, rows: [...metaEdit.rows, { key: "", value: "" }] })}>
                  <Icon name="plus" size={10} />Add key
                </button>
                <span className="spacer" />
                <button className="btn ghost xs" onClick={() => setMetaEdit(undefined)}>Cancel</button>
                <button className="btn sm" data-s3="meta-save" disabled={busy || !metaEdit.contentType.trim()} onClick={() => void saveMeta()}>Save</button>
              </div>
            </div>
          ) : meta.length ? (
            <table className="rds-table s3-kv" data-s3="detail-meta"><tbody>
              {meta.map(([k, v]) => <tr key={k}><td className="mono">{k}</td><td className="mono">{v}</td></tr>)}
            </tbody></table>
          ) : <div className="faint s3-none">No user metadata.</div>}
          {!metaEdit && (
            <button className="btn ghost xs" data-s3="meta-edit" disabled={readOnly || busy} onClick={openMeta}
              title={readOnly ? "This connection is read only: metadata is refused" : "Change the content type, Cache-Control and user metadata — the object is copied in place, its bytes kept"}>
              <Icon name="pen" size={10} />Edit metadata…
            </button>
          )}

          <div className="s3-sec">Tags</div>
          {tagEdit ? (
            <div className="s3-edit" data-s3="tag-editor">
              {tagEdit.map((r, i) => (
                <div className="s3-kvrow" key={i}>
                  <input className="input sm mono" data-s3="tag-key" value={r.key} placeholder="key" title="Tag key"
                    onChange={(e) => setTagEdit(tagEdit.map((x, j) => (j === i ? { ...x, key: e.target.value } : x)))} />
                  <input className="input sm mono" data-s3="tag-value" value={r.value} placeholder="value" title="Tag value"
                    onChange={(e) => setTagEdit(tagEdit.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)))} />
                  <button className="btn ghost xs icon" title="Remove this tag"
                    onClick={() => setTagEdit(tagEdit.filter((_, j) => j !== i))}><Icon name="x" size={10} /></button>
                </div>
              ))}
              <div className="s3-kvrow">
                <button className="btn ghost xs" data-s3="tag-add" disabled={tagEdit.length >= 10} onClick={() => setTagEdit([...tagEdit, { key: "", value: "" }])}
                  title={tagEdit.length >= 10 ? "An object holds at most 10 tags" : "Add a tag"}>
                  <Icon name="plus" size={10} />Add tag
                </button>
                <span className="faint s3-none" data-s3="tag-count">{tagEdit.length}/10</span>
                <span className="spacer" />
                <button className="btn ghost xs" onClick={() => setTagEdit(undefined)}>Cancel</button>
                <button className="btn sm" data-s3="tag-save" disabled={busy} onClick={() => void saveTags()}>Save</button>
              </div>
            </div>
          ) : head.tagsError ? (
            <div className="faint s3-none" data-s3="detail-tags-error">
              {noTags ? "This service doesn't support object tags — they can't be edited here." : `Tags couldn't be read: ${head.tagsError}`}
            </div>
          ) : tags.length ? (
            <table className="rds-table s3-kv" data-s3="detail-tags"><tbody>
              {tags.map((t) => <tr key={t.key}><td className="mono">{t.key}</td><td className="mono">{t.value}</td></tr>)}
            </tbody></table>
          ) : <div className="faint s3-none">No tags.</div>}
          {!tagEdit && (
            <div className="s3-kvrow">
              <button className="btn ghost xs" data-s3="tag-edit" disabled={readOnly || busy || noTags} onClick={openTags}
                title={noTags ? "This service doesn't support object tags" : readOnly ? "This connection is read only: tags are refused" : "Add, change or remove tags (at most 10)"}>
                <Icon name="pen" size={10} />Edit tags…
              </button>
              {noTags && <span className="faint s3-none" data-s3="tag-unsupported">Object tags aren&apos;t supported by this service.</span>}
            </div>
          )}

          <div className="s3-sec">Preview</div>
          <div data-s3="detail-preview">
            {pvErr ? <ErrLine err={pvErr} />
              : !pv ? <div className="faint s3-none">Loading the preview…</div>
              : pv.kind === "text" ? <pre className="s3-pre mono" data-s3="preview-text">{pv.text ?? ""}</pre>
              : pv.kind === "image" ? <img className="s3-img" data-s3="preview-image" alt={objKey} src={`data:${pv.contentType || "image/png"};base64,${pv.data ?? ""}`} />
              : <div className="faint s3-none" data-s3="preview-none">{pv.why || "No preview."}</div>}
          </div>
        </div>
      )}
    </aside>
  );
}

/** The bucket's transfers, up or down: what is being sent and how far (bytes, files), the files that went in parts, the
 *  folder on this Mac a download goes to, the end. */
function Transfers({ jobs }: { jobs: S3Event[] }) {
  const dismiss = (id: string) => useS3X.setState((s) => {
    const next = { ...s.jobs };
    delete next[id];
    return { jobs: next };
  });
  // The end comes as an "s3" event (error "canceled"); a failure to ask is shown on the row.
  const cancel = async (id: string) => {
    try {
      await api.s3Cancel(id);
    } catch (e) {
      useS3X.setState((s) => (s.jobs[id] ? { jobs: { ...s.jobs, [id]: { ...s.jobs[id], error: errMsg(e) } } } : s));
    }
  };
  return (
    <div className="s3-xfers" data-s3="transfers">
      {jobs.map((j) => {
        const state = j.error === "canceled" ? "cancelled" : j.error ? "error" : j.done ? "done" : "running";
        const pct = j.total ? Math.min(100, (j.bytes / j.total) * 100) : j.done ? 100 : 0;
        return (
          <div key={j.id} className={"s3-xfer " + state} data-s3="transfer" data-state={state} data-id={j.id}>
            <Icon name={state === "cancelled" ? "x" : j.error ? "alert" : j.done ? "check" : j.kind === "get" ? "download" : "upload"} size={12} />
            <span className="mono ellipsis s3-xfer-name" data-s3="transfer-name" title={j.name}>{j.name}</span>
            {j.kind === "get" && j.dir && <span className="mono faint ellipsis s3-xfer-dir" data-s3="transfer-dir" title={j.dir}>→ {j.dir}</span>}
            <span className="s3-xfer-bar"><span style={{ width: `${pct}%` }} /></span>
            <span className="mono faint s3-num" data-s3="transfer-bytes">{fmtSize(j.bytes)} / {fmtSize(j.total)}</span>
            {!!j.rate && <span className="mono faint s3-num" data-s3="transfer-rate" title={j.done ? "Average speed" : "Speed"}>{fmtSize(j.rate)}/s</span>}
            <span className="faint" data-s3="transfer-files">{j.filesDone}/{j.files} {j.files === 1 ? "file" : "files"}</span>
            {!!j.multipart && <span className="chip sm" data-s3="transfer-multipart" title="Files over 16 MB went up in parts (multipart upload)">{j.multipart} multipart</span>}
            {state === "cancelled" ? <span className="faint" data-s3="transfer-cancelled">Cancelled</span>
              : j.error && <span className="s3-xfer-err" data-s3="transfer-error" title={j.error}>{j.error}</span>}
            {!j.done && (
              <button className="btn ghost xs" data-s3="transfer-cancel" onClick={() => void cancel(j.id)}
                title={j.kind === "get" ? "Stop the download: nothing is left under the file's name" : "Stop the upload: a multipart upload is aborted, its parts dropped"}>
                Cancel
              </button>
            )}
            {j.done && <button className="btn ghost xs icon" title="Dismiss" onClick={() => dismiss(j.id)}><Icon name="x" size={10} /></button>}
          </div>
        );
      })}
    </div>
  );
}
