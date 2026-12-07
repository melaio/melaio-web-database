// Pieces the SSH workspace's pages share: a dialog frame, secret fields, the
// keychain key editor (a host's editor opens it too), two-click delete.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Icon } from "../../components/Icon";
import { Seg } from "../../components/Seg";
import { api } from "../../lib/ipc";
import { keyClick } from "../../lib/a11y";
import type { KeyInfo, VaultChange, VaultEntry, VaultField } from "../../lib/types";
import { useApp } from "../../store/shell";
import { copySecret, copyText, shortPrint, useVault } from "../../store/conns";
import { secretStore } from "../../lib/secretStore";
import { SecretField } from "../../components/SecretField";

/** A modal form: Esc and a click outside cancel. */
export function Dialog({ title, sub, wide, onClose, onSubmit, foot, children, plain, className }: { title: ReactNode; sub?: ReactNode; wide?: boolean; onClose(): void; onSubmit?(): void; foot: ReactNode; children: ReactNode; /** nothing secret in it (no Keychain note) */ plain?: boolean; /** one more class (its own size) */ className?: string }) {
  // Keys go to the dialog (Esc closes it) even when nothing in it asked for focus.
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => { const f = form.current; if (f && !f.contains(document.activeElement)) f.focus(); }, []);
  return (
    <div className="overlay" role="presentation" onMouseDown={(x) => x.target === x.currentTarget && onClose()} onKeyDown={(x) => { if (x.key === "Escape") { x.stopPropagation(); onClose(); } }}>
      <form ref={form} tabIndex={-1} className={"dialog vault-dialog" + (wide ? " wide" : "") + (className ? " " + className : "")} onSubmit={(x) => { x.preventDefault(); onSubmit?.(); }}>
        <div className="dh">{title}</div>
        {sub && <div className="dsub">{sub}</div>}
        <div className="db">{children}</div>
        <div className="df">
          <span className="hint" style={{ marginRight: "auto", display: "inline-flex", alignItems: "center", gap: 5 }}>{!plain && <><Icon name="lock" size={11} />Secrets go to the macOS Keychain</>}</span>
          {foot}
        </div>
      </form>
    </div>
  );
}

export function ErrLine({ err }: { err?: string }) {
  return err ? <div className="vault-err"><Icon name="alert" size={13} /><span>{err}</span></div> : null;
}

/** A password or passphrase: saved ones show as dots; "Remove" drops it on save.
 *  With `reveal`, the eye reads the saved one from the Keychain into the field. */
export function SecretInput({ label, has, value, onChange, hint, placeholder, autoFocus, reveal }: { label: string; has?: boolean; value?: string; onChange(v?: string): void; hint?: ReactNode; placeholder?: string; autoFocus?: boolean; reveal?: { id: string; field: VaultField } }) {
  const removed = value === "" && has;
  return (
    <label className="f">
      <span className="vault-lbl">{label}{has && !removed && <span className="chip sm brand">saved in {secretStore}</span>}{removed && <span className="chip sm warn">will be removed</span>}</span>
      <SecretField value={value ?? ""} onChange={(v) => onChange(v || undefined)} saved={has && !removed} what={label.toLowerCase()} autoFocus={autoFocus}
        load={reveal ? () => api.vaultSecret(reveal.id, reveal.field) : undefined} placeholder={has && !removed ? undefined : placeholder}>
        {has && !removed && <button type="button" className="btn ghost sm" title="Remove from the Keychain on save" onClick={() => onChange("")}>Remove</button>}
        {removed && <button type="button" className="btn ghost sm" onClick={() => onChange(undefined)}>Keep</button>}
      </SecretField>
      {hint && <span className="hint">{hint}</span>}
    </label>
  );
}

/** Tags typed as "prod, db". */
export function TagsNotes({ tags, notes, onTags, onNotes }: { tags?: string[] | string; notes?: string; onTags(v: string): void; onNotes(v: string): void }) {
  return (
    <div className="vault-grid">
      <label className="f"><span className="vault-lbl">Tags</span><input className="input" value={Array.isArray(tags) ? tags.join(", ") : (tags ?? "")} placeholder="prod, db" onChange={(x) => onTags(x.target.value)} /></label>
      <label className="f" style={{ gridColumn: "span 2" }}><span className="vault-lbl">Notes</span><input className="input" value={notes ?? ""} placeholder="Not secret — stored as plain text" onChange={(x) => onNotes(x.target.value)} /></label>
    </div>
  );
}

export const tagList = (t?: string[] | string) => (typeof t === "string" ? t.split(",") : t ?? []).map((x) => x.trim()).filter(Boolean);

/** A button that asks once more ("Delete?") before it acts. */
export function DeleteButton({ onDelete, what, note }: { onDelete(): void; what: string; note?: string }) {
  const [sure, setSure] = useState(false);
  useEffect(() => { if (!sure) return; const t = setTimeout(() => setSure(false), 3000); return () => clearTimeout(t); }, [sure]);
  return (
    <button type="button" className={"btn sm" + (sure ? " danger" : " ghost icon")} title={sure ? `Click again to delete ${what}${note ? " — " + note : ""}` : `Delete ${what}`}
      onClick={(e) => { e.stopPropagation(); if (sure) { setSure(false); onDelete(); } else setSure(true); }}>
      {sure ? "Delete?" : <Icon name="trash" size={12} />}
    </button>
  );
}

/** What a key is, in one line: type, fingerprint, locked, what was repaired. */
export function KeyFacts({ info }: { info: Pick<KeyInfo, "type" | "fingerprint" | "encrypted" | "fixed"> }) {
  return (
    <span className="ssh-keyfacts">
      <span className="chip sm">{info.type}</span>
      {info.fingerprint && <span className="mono" title={info.fingerprint}>{shortPrint(info.fingerprint)}</span>}
      {info.encrypted && <span className="chip sm warn" title="The key is protected by a passphrase">passphrase</span>}
      {info.fixed && <span className="ssh-fixed" title={"Repaired: " + info.fixed}><Icon name="check" size={11} />repaired: {info.fixed}</span>}
    </span>
  );
}

/** The saved private key, read from the Keychain only when asked — to copy it
 *  elsewhere. With `passphrase`, the saved passphrase shows beside it. */
export function PrivateKey({ k, passphrase }: { k: Partial<VaultEntry> & { id: string }; passphrase?: boolean }) {
  const [priv, setPriv] = useState<string>();
  const [pass, setPass] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const reveal = async () => {
    setBusy(true); setErr(undefined);
    try {
      setPriv(await api.vaultSecret(k.id, "key"));
      if (passphrase && k.hasPassphrase) setPass(await api.vaultSecret(k.id, "passphrase").catch(() => undefined));
    } catch (x) { setErr(x instanceof Error ? x.message : String(x)); } finally { setBusy(false); }
  };
  return (
    <>
      <div className="f">
        <span className="vault-lbl">Private key <span className="faint">— the file without .pub; whoever has it signs in as you</span></span>
        {priv === undefined ? (
          <div className="ssh-row">
            <button type="button" className="btn sm" disabled={busy || !k.hasKey} onClick={() => void reveal()}><Icon name="eye" size={12} />{busy ? "Reading the Keychain…" : "Show private key"}</button>
            <button type="button" className="btn ghost sm" disabled={!k.hasKey} onClick={() => void copySecret(k.id, "key", "private key")}><Icon name="copy" size={12} />Copy without showing</button>
          </div>
        ) : (
          <>
            <textarea className="input mono ssh-keytext" rows={9} readOnly spellCheck={false} value={priv} onFocus={(x) => x.currentTarget.select()} />
            <div className="ssh-row">
              <button type="button" className="btn sm" onClick={() => void copySecret(k.id, "key", "private key")}><Icon name="copy" size={12} />Copy</button>
              <button type="button" className="btn ghost sm" onClick={() => { setPriv(undefined); setPass(undefined); }}>Hide</button>
              <span className="hint">The clipboard clears itself after 30 seconds.</span>
            </div>
          </>
        )}
      </div>
      {passphrase && k.encrypted && priv !== undefined && (
        <div className="f">
          <span className="vault-lbl">Passphrase <span className="faint">— the private key is locked with it</span></span>
          {pass
            ? <div className="ssh-pub"><code className="mono">{pass}</code><button type="button" className="btn sm" onClick={() => void copySecret(k.id, "passphrase", "passphrase")}><Icon name="copy" size={12} />Copy</button></div>
            : <span className="hint">Not saved — ssh asks for it when you connect.</span>}
        </div>
      )}
      <ErrLine err={err} />
    </>
  );
}

/** A key to copy elsewhere: its public key, and — once asked — the private key
 *  (and its passphrase) read from the Keychain, as the key file has them. */
export function KeyView({ k, onClose }: { k: VaultEntry; onClose(): void }) {
  return (
    <Dialog title={k.name} wide plain onClose={onClose} onSubmit={onClose}
      sub={<KeyFacts info={{ type: k.keyType || "key", fingerprint: k.fingerprint, encrypted: k.encrypted }} />}
      foot={<button type="submit" className="btn primary">Done</button>}>
      <div className="f">
        <span className="vault-lbl">Public key <span className="faint">— what goes in ~/.ssh/authorized_keys, GitHub or GitLab</span></span>
        {k.publicKey
          ? <div className="ssh-pub"><code className="mono">{k.publicKey}</code><button type="button" className="btn sm" onClick={() => void copyText(k.publicKey!, "public key")}><Icon name="copy" size={12} />Copy</button></div>
          : <span className="hint">Shows once its passphrase is saved.</span>}
      </div>
      <PrivateKey k={k} passphrase />
    </Dialog>
  );
}

/** Adds or edits a keychain key: paste it, or import the file (the open panel
 *  lets macOS hand over a file from anywhere). What the key is shows as soon
 *  as it's pasted; ssh-keygen checks it once more on save. */
export function KeyEditor({ draft, onClose }: { draft: Partial<VaultEntry>; onClose(saved?: VaultEntry): void }) {
  const isNew = !draft.id;
  const [name, setName] = useState(draft.name ?? "");
  const [tags, setTags] = useState<string[] | string>(draft.tags ?? []);
  const [notes, setNotes] = useState(draft.notes ?? "");
  const [replace, setReplace] = useState(isNew);
  const [mode, setMode] = useState<"paste" | "file">("paste");
  const [text, setText] = useState("");
  const [file, setFile] = useState<string>();
  const [pass, setPass] = useState<string>();
  const [info, setInfo] = useState<KeyInfo>();
  const [checkErr, setCheckErr] = useState<string>();
  const [checking, setChecking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const seq = useRef(0);

  // Read the key as it's pasted (or once the file is picked): type, fingerprint, what was repaired.
  useEffect(() => {
    if (!replace || (mode === "paste" ? !text.trim() : !file)) { setInfo(undefined); setCheckErr(undefined); return; }
    const n = ++seq.current;
    setChecking(true);
    const t = setTimeout(() => {
      api.vaultInspectKey(mode === "paste" ? { key: text, passphrase: pass } : { keyFile: file, passphrase: pass })
        .then((i) => { if (n !== seq.current) return; setInfo(i); setCheckErr(undefined); if (!name.trim() && i.name) setName(i.name); })
        .catch((e) => { if (n !== seq.current) return; setInfo(undefined); setCheckErr(e instanceof Error ? e.message : String(e)); })
        .finally(() => { if (n === seq.current) setChecking(false); });
    }, mode === "paste" ? 250 : 0);
    return () => clearTimeout(t);
  }, [text, file, mode, replace, pass]); // eslint-disable-line react-hooks/exhaustive-deps

  const pick = async () => {
    try {
      const p = await api.vaultPickKeyFile();
      if (p) { setFile(p); setMode("file"); }
    } catch (e) { setErr(e instanceof Error ? e.message : String(e)); }
  };

  const save = async () => {
    setBusy(true); setErr(undefined);
    try {
      const change: VaultChange = {};
      if (replace) {
        if (mode === "paste") { if (!text.trim()) throw new Error("paste the private key, or import its file"); change.key = text; }
        else { if (!file) throw new Error("choose the key file"); change.keyFile = file; }
      }
      if (pass !== undefined) change.passphrase = pass;
      const saved = await useVault.getState().save({ ...draft, kind: "key", name: name.trim(), tags: tagList(tags), notes }, change);
      useApp.getState().notify(`${isNew ? "Added" : "Saved"} ${saved.name} to the ${secretStore}`);
      onClose(saved);
    } catch (x) { setErr(x instanceof Error ? x.message : String(x)); } finally { setBusy(false); }
  };

  const locked = info?.encrypted ?? draft.encrypted;
  return (
    <Dialog title={isNew ? "Add a key to the keychain" : `Edit ${draft.name}`} wide onClose={() => onClose()} onSubmit={() => void save()}
      sub={isNew ? "Any number of hosts can sign in with it. The private key goes to the macOS Keychain; ssh gets it in a private file only while connecting." : undefined}
      foot={<><button type="button" className="btn" onClick={() => onClose()}>Cancel</button><button type="submit" className="btn primary" disabled={busy || (replace && !!checkErr)}>{busy ? "Checking…" : isNew ? "Add key" : "Save"}</button></>}>
      <label className="f"><span className="vault-lbl">Name</span><input className="input" autoFocus={!isNew} value={name} placeholder="deploy-key, aws-hk, work laptop…" onChange={(x) => setName(x.target.value)} /></label>
      {!isNew && (
        <div className="f">
          <span className="vault-lbl">Public key <span className="faint">— what goes in ~/.ssh/authorized_keys on a server</span></span>
          {draft.publicKey
            ? <div className="ssh-pub"><code className="mono">{draft.publicKey}</code><button type="button" className="btn sm" onClick={() => void copyText(draft.publicKey!, "public key")}><Icon name="copy" size={12} />Copy</button></div>
            : <span className="hint">{draft.encrypted ? "Shows once its passphrase is saved (this key's format keeps it locked)." : "Unknown — replace the key below."}</span>}
          {draft.problem && <div className="vault-err"><Icon name="alert" size={13} /><span>ssh can't use this key: {draft.problem}</span></div>}
          {!replace && <a className="ssh-link" role="button" tabIndex={0} onClick={() => setReplace(true)} onKeyDown={keyClick(() => setReplace(true))}>Replace the key…</a>}
        </div>
      )}
      {draft.id && !replace && <PrivateKey k={{ ...draft, id: draft.id }} />}
      {replace && (
        <div className="f">
          <div className="vault-lbl">
            Private key
            <span className="spacer" style={{ flex: 1 }} />
            <Seg value={mode} onChange={setMode} options={[{ v: "paste", label: "Paste" }, { v: "file", label: "From a file" }]} />
          </div>
          {mode === "paste" ? (
            <textarea className="input mono ssh-keytext" rows={7} spellCheck={false} autoFocus={isNew} value={text} onChange={(e) => setText(e.target.value)}
              placeholder={"-----BEGIN OPENSSH PRIVATE KEY-----\n…\n-----END OPENSSH PRIVATE KEY-----\n\nThe file without .pub (e.g. ~/.ssh/id_ed25519). Line breaks lost in a copy are put back."} />
          ) : (
            <div className="ssh-file">
              {file ? <><Icon name="file" size={14} /><span className="mono ellipsis" title={file}>{file.replace(/^\/Users\/[^/]+/, "~")}</span><button type="button" className="btn ghost sm" onClick={() => void pick()}>Choose another…</button></>
                : <><span className="hint">Choose the private key file — macOS lets Melaio read a file you pick here, wherever it is.</span><button type="button" className="btn sm primary" onClick={() => void pick()}><Icon name="folderOpen" size={12} />Choose file…</button></>}
            </div>
          )}
          {checking && <span className="hint"><span className="spinner xs" /> Reading the key…</span>}
          {!checking && info && <div className="ssh-keyok"><Icon name="checkCircle" size={13} /><KeyFacts info={info} /></div>}
          {!checking && checkErr && <ErrLine err={checkErr} />}
        </div>
      )}
      {(locked || pass !== undefined || draft.hasPassphrase) && (
        <SecretInput label="Passphrase" has={draft.hasPassphrase} value={pass} onChange={setPass} reveal={draft.id ? { id: draft.id, field: "passphrase" } : undefined}
          hint={locked ? "Typed into ssh's prompt when a host connects with this key. Leave it empty to type it yourself each time." : "This key has no passphrase — nothing to save."} />
      )}
      <TagsNotes tags={tags} notes={notes} onTags={setTags} onNotes={setNotes} />
      <ErrLine err={err} />
    </Dialog>
  );
}

/** Makes a new key pair in the keychain, then shows its public key to put on servers. */
export function GenerateKey({ onClose }: { onClose(saved?: VaultEntry): void }) {
  const [name, setName] = useState("");
  const [type, setType] = useState<"ed25519" | "rsa">("ed25519");
  const [comment, setComment] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const [made, setMade] = useState<VaultEntry>();
  const go = async () => {
    setBusy(true); setErr(undefined);
    try {
      const k = await api.vaultGenerateKey({ name: name.trim(), type, comment: comment.trim() });
      await useVault.getState().load();
      setMade(k);
    } catch (x) { setErr(x instanceof Error ? x.message : String(x)); } finally { setBusy(false); }
  };
  if (made) {
    return (
      <Dialog title={`${made.name} is in the keychain`} wide onClose={() => onClose(made)} onSubmit={() => onClose(made)}
        foot={<button type="submit" className="btn primary" autoFocus>Done</button>}>
        <div className="f">
          <span className="vault-lbl">Public key</span>
          <div className="ssh-pub"><code className="mono">{made.publicKey}</code><button type="button" className="btn sm" onClick={() => void copyText(made.publicKey ?? "", "public key")}><Icon name="copy" size={12} />Copy</button></div>
          <span className="hint">Add this line to <span className="mono">~/.ssh/authorized_keys</span> on each server (or paste it in GitHub / GitLab › SSH keys). Then pick <b>{made.name}</b> in a host's “Sign in with”.</span>
        </div>
        <div className="ssh-keyok"><Icon name="checkCircle" size={13} /><KeyFacts info={{ type: made.keyType ?? "", fingerprint: made.fingerprint }} /></div>
      </Dialog>
    );
  }
  return (
    <Dialog title="Generate a key" onClose={() => onClose()} onSubmit={() => void go()}
      sub={`A new key pair, kept in the ${secretStore}. No passphrase: the ${secretStore} protects it.`}
      foot={<><button type="button" className="btn" onClick={() => onClose()}>Cancel</button><button type="submit" className="btn primary" disabled={busy}>{busy ? "Generating…" : "Generate"}</button></>}>
      <label className="f"><span className="vault-lbl">Name</span><input className="input" autoFocus value={name} placeholder="prod servers" onChange={(x) => setName(x.target.value)} /></label>
      <div className="f"><span className="vault-lbl">Type</span>
        <Seg value={type} onChange={setType} options={[{ v: "ed25519", label: "Ed25519 (recommended)" }, { v: "rsa", label: "RSA 4096", title: "For old servers that don't take Ed25519" }]} />
      </div>
      <label className="f"><span className="vault-lbl">Comment <span className="faint">— ends the public key line</span></span><input className="input mono" value={comment} placeholder="you@this-mac" onChange={(x) => setComment(x.target.value)} spellCheck={false} /></label>
      <ErrLine err={err} />
    </Dialog>
  );
}
