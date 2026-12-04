// Blocks the app until an account an admin created chooses its own password
// (API-AUTH-PASSWORD). The server refuses every other endpoint meanwhile.
import { useState, type FormEvent } from "react";
import "../styles/password-gate.css";
import { useServerMe } from "../layout/Frame";

export function MustChangePassword() {
  const me = useServerMe();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  if (!me?.mustChangePassword) return null;

  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setErr("");
    if (next.length < 10) { setErr("The new password needs at least 10 characters."); return; }
    if (next !== again) { setErr("The new passwords do not match."); return; }
    setBusy(true);
    try {
      const res = await fetch("/api/auth/password", {
        method: "POST",
        credentials: "same-origin",
        headers: { Accept: "application/json", "Content-Type": "application/json", "X-CSRF-Token": me.csrf },
        body: JSON.stringify({ currentPassword: current, newPassword: next }),
      });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) {
        setErr(typeof body?.error === "string" ? body.error : `The server answered ${res.status}.`);
        return;
      }
      location.reload(); // the session stays; /api/auth/me now returns the flag cleared
    } catch {
      setErr("The server could not be reached.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="pass-gate" role="dialog" aria-modal="true" aria-labelledby="pass-gate-title">
      <form className="pass-gate-card" onSubmit={submit}>
        <h1 id="pass-gate-title">Choose your own password</h1>
        <p>An administrator added <b>{me.email}</b> with a first password. Set a new one to continue; nobody else can see it.</p>
        <label>First password
          <input type="password" autoComplete="current-password" autoFocus value={current} onChange={(e) => setCurrent(e.target.value)} />
        </label>
        <label>New password (10 characters or more)
          <input type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} />
        </label>
        <label>New password again
          <input type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
        </label>
        <p className="pass-gate-err" role="alert">{err}</p>
        <div className="pass-gate-actions">
          <button type="submit" className="btn primary sm" disabled={busy}>{busy ? "Saving…" : "Save password"}</button>
        </div>
      </form>
    </div>
  );
}
