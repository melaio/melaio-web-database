// The Share modal of SCR-DBW-DB (US-P7.3.2): what the link gives (a copy of the picked rows, or the query run live), who
// opens it, for how long and which columns, each with what it means; then the link it made (API-SHARE-CREATE).
// What is picked, what locks Share and the request are in lib/share.ts. From the JSON Playground (US-P7.3.3) it shares the
// editor's JSON: a copy only, with no columns to pick.
import { useId, useState } from "react";
import { api } from "../lib/ipc";
import {
  JSON_NO_LIVE, noRowsPicked, publicShareBlocked, REF_WARNING, sendShare, SHARE_DAYS, shareForm, shareRequest, shareURL, shareWhyNot,
  type ShareAccess, type ShareAudience, type ShareCreated, type ShareDays, type ShareForm, type ShareKind, type ShareSource,
} from "../lib/share";
import { Dialog, ErrLine } from "../screens/ssh/parts";
import { copyText } from "../store/conns";
import { useApp } from "../store/shell";
import { Checklist } from "./Checklist";
import { Icon } from "./Icon";

const days = (d: number) => `${d} day${d === 1 ? "" : "s"}`;

/** One choice of a group: its name, what it means, and why it can't be picked when it can't. */
function Choice({ name, label, note, locked, checked, onPick }: { name: string; label: string; note: string; locked?: string; checked: boolean; onPick(): void }) {
  return (
    <label className={"dbx-share-opt" + (checked ? " on" : "") + (locked ? " off" : "")}>
      <input type="radio" name={name} checked={checked} disabled={!!locked} onChange={onPick} />
      <span><b>{label}</b><span className="hint">{note}</span>{locked && <span className="dbx-share-why">{locked}</span>}</span>
    </label>
  );
}

/** The modal's choices. missing: the emails the server has no active account for (AC7). */
export function ShareFields({ form, set, source, publicBlocked, missing, id }: { form: ShareForm; set(next: Partial<ShareForm>): void; source: ShareSource; publicBlocked?: string; missing: string[]; id: string }) {
  const grid = "json" in source ? undefined : source;
  const n = grid?.picked ?? 0;
  const kind = (k: ShareKind) => ({ name: id + "-kind", checked: form.kind === k, onPick: () => set({ kind: k }) });
  const who = (a: ShareAudience) => ({ name: id + "-who", checked: form.audience === a, onPick: () => set({ audience: a }) });
  return (
    <div className="dbx-share">
      <fieldset>
        <legend>Data</legend>
        <Choice {...kind("snapshot")} label="Copy" locked={grid && noRowsPicked(n)}
          note={!grid ? "The JSON in the editor is copied now, with what you filtered or edited. The link keeps showing it, whatever changes in the database." : `The values${n ? ` of the ${n.toLocaleString()} picked row${n === 1 ? "" : "s"}` : ""} are copied now. The link keeps showing them, whatever changes in the database.`} />
        <Choice {...kind("ref")} label="Live" locked={grid ? undefined : JSON_NO_LIVE} note="Each time the link is opened, the SQL query runs again with your permissions and shows the rows of that moment." />
        {form.kind === "ref" && (
          <div className="dbx-share-warn" role="alert">
            <span><Icon name="alert" size={13} /> {REF_WARNING} The query is locked: nobody with the link can change it.</span>
            <label><input type="checkbox" checked={form.agreed} onChange={(e) => set({ agreed: e.target.checked })} />I understand and agree</label>
          </div>
        )}
      </fieldset>
      <fieldset>
        <legend>Who can open it</legend>
        <Choice {...who("people")} label="People you pick" note="Only you and the accounts with these emails, signed in." />
        {form.audience === "people" && (
          <div className="dbx-share-people">
            <input className="input" type="text" inputMode="email" autoFocus autoComplete="off" spellCheck={false} aria-label="Emails of the people who can open the link" aria-invalid={missing.length > 0} aria-describedby={missing.length ? id + "-missing" : undefined}
              placeholder="ann@example.com, bob@example.com" value={form.emails} onChange={(e) => set({ emails: e.target.value })} />
            {missing.length > 0 && <div id={id + "-missing"} className="vault-err" role="alert"><Icon name="alert" size={13} /><span>No active account on this server: <b>{missing.join(", ")}</b></span></div>}
          </div>
        )}
        <Choice {...who("signed_in")} label="Every account on this server" note="Anyone who is signed in here and has the link." />
        <Choice {...who("public")} label="Anyone with the link" note="No sign-in needed, inside or outside your team." locked={publicBlocked} />
      </fieldset>
      <label className="dbx-share-days">
        <b>Expires after</b>
        <select className="input" value={form.days} onChange={(e) => set({ days: Number(e.target.value) as ShareDays })}>
          {SHARE_DAYS.map((d) => <option key={d} value={d}>{days(d)}</option>)}
        </select>
      </label>
      {grid && <fieldset>
        <legend>Columns</legend>
        <span className="hint">The others are left out of the link.</span>
        <div className="dbx-share-cols"><Checklist names={[...new Set(grid.columns)]} picked={form.keep} autoFocus={false} onChange={(keep) => set({ keep })} /></div>
      </fieldset>}
    </div>
  );
}

/** The link made (AC8): the one time it shows, as the server keeps only its token's hash. */
export function ShareMade({ made, url }: { made: ShareCreated; url: string }) {
  return (
    <div className="dbx-share">
      <div className="dbx-share-link">
        <input className="input mono" readOnly aria-label="The share link" value={url} onFocus={(e) => e.currentTarget.select()} />
        <button type="button" className="btn primary" autoFocus onClick={() => void copyText(url, "the link")}><Icon name="copy" size={12} />Copy link</button>
      </div>
      <span>Expires {new Date(made.expiresAt).toLocaleString()}</span>
      {made.audience === "people" && <span>{made.emailSent ? "The people you picked were emailed the link."
        : made.emailSent === false ? "Some emails could not be sent: send the link to the people you picked yourself."
        : "This server sends no email: send the link to the people you picked yourself."}</span>}
      <span className="hint">Copy it now: it can't be shown again. My shares lists your links, to renew or end them.</span>
    </div>
  );
}

export function ShareDialog({ connection, database, access, source, onClose }: { connection: string; database?: string; access?: ShareAccess; source: ShareSource; onClose(): void }) {
  const id = useId();
  const [form, setForm] = useState<ShareForm>(shareForm);
  const [missing, setMissing] = useState<string[]>([]);
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [made, setMade] = useState<ShareCreated>();
  const publicBlocked = publicShareBlocked(access, connection);
  const why = shareWhyNot(form, { picked: "json" in source ? 1 : source.picked, publicBlocked }); // JSON: there is no row to pick
  const set = (next: Partial<ShareForm>) => {
    setForm((f) => ({ ...f, ...next }));
    setErr(undefined);
    if (next.emails !== undefined) setMissing([]);
  };
  // Not while the link is being made: it would be made and never shown.
  const close = () => { if (!busy) onClose(); };
  const submit = async () => {
    if (busy || why) return;
    setBusy(true);
    setErr(undefined);
    setMissing([]);
    const out = await sendShare(() => shareRequest(form, source, connection, database), (q) => api.shareCreate(q));
    setBusy(false);
    setMade(out.made);
    setMissing(out.missing ?? []);
    setErr(out.error);
  };
  if (made) {
    return (
      <Dialog plain title="Link made" onClose={onClose} onSubmit={onClose} foot={<>
        <button type="button" className="btn" onClick={() => { onClose(); useApp.getState().go({ kind: "shares" }); }}>My shares</button>
        <button type="submit" className="btn">Done</button>
      </>}><ShareMade made={made} url={shareURL(location.origin, made.token)} /></Dialog>
    );
  }
  return (
    <Dialog plain title="Share" sub="Makes a link. Pick what it shows and who can open it." onClose={close} onSubmit={() => void submit()} foot={<>
      {err ? <ErrLine err={err} /> : why && <span className="hint">{why}</span>}
      <button type="button" className="btn" disabled={busy} onClick={close}>Cancel</button>
      <button type="submit" className="btn primary" disabled={busy || !!why}>{busy ? "Sharing…" : "Share"}</button>
    </>}>
      <fieldset className="dbx-share-all" disabled={busy}><ShareFields form={form} set={set} source={source} publicBlocked={publicBlocked} missing={missing} id={id} /></fieldset>
    </Dialog>
  );
}
