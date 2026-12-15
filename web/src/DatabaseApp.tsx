// This server's web app: the Database workspace and its administration.
import { lazy, memo, Suspense, useEffect, useState, type ComponentType } from "react";
import { useApp, type View } from "./store/shell";
import { useDB } from "./store/db";
import { followAddress } from "./lib/route";
import { keyClick } from "./lib/a11y";
import { WebNav, useServerMe } from "./layout/Frame";
import { MustChangePassword } from "./components/MustChangePassword";

const screen = <M extends Record<K, ComponentType<any>>, K extends keyof M>(load: () => Promise<M>, name: K) => lazy(() => load().then((m) => ({ default: m[name] })));
const DatabaseScreen = screen(() => import("./screens/Database"), "DatabaseScreen");
const DatabaseAdminScreen = screen(() => import("./screens/DatabaseAdmin"), "DatabaseAdminScreen");
const ShareScreen = screen(() => import("./screens/Share"), "ShareScreen");
const MySharesScreen = screen(() => import("./screens/MyShares"), "MySharesScreen");

/** Yes / no; Esc or Cancel answers no, the primary button has the focus. */
const ConfirmDialog = memo(function ConfirmDialog() {
  const d = useApp((s) => s.dialog);
  useEffect(() => {
    if (!d) return;
    const h = (e: KeyboardEvent) => { if (e.key === "Escape") { e.stopPropagation(); d.resolve(false); } };
    window.addEventListener("keydown", h, true);
    return () => window.removeEventListener("keydown", h, true);
  }, [d]);
  if (!d) return null;
  const body = Array.isArray(d.body) ? d.body : d.body ? [d.body] : [];
  return (
    <div className="overlay" role="presentation" onMouseDown={(e) => e.target === e.currentTarget && d.resolve(false)}>
      <div className={"dialog" + (d.above ? " over-above" : "")} role="dialog" aria-label={d.title} data-app-confirm="">
        <div className="dh">{d.title}</div>
        <div className="db">
          {body.map((line, i) => <p key={i} className="confirm-line">{line}</p>)}
          {!!d.code?.length && <pre className="confirm-code mono">{d.code.join("\n\n")}</pre>}
        </div>
        <div className="df">
          <button className="btn" onClick={() => d.resolve(false)}>{d.cancel ?? "Cancel"}</button>
          <button autoFocus className={"btn " + (d.danger ? "danger" : "primary")} onClick={() => d.resolve(true)}>{d.ok}</button>
        </div>
      </div>
    </div>
  );
});

function Toasts() {
  const toast = useApp((s) => s.toast);
  const clear = useApp((s) => s.clearToast);
  const [hold, setHold] = useState(false);
  useEffect(() => { if (!toast) setHold(false); }, [toast]);
  useEffect(() => {
    if (!toast || hold) return;
    const t = setTimeout(clear, toast.ms ?? (toast.err ? 12000 : toast.actions ? 9000 : 2800));
    return () => clearTimeout(t);
  }, [toast, hold, clear]);
  if (!toast) return null;
  if (toast.err) return (
    <div className="toast err etoast" onMouseEnter={() => setHold(true)} onMouseLeave={() => setHold(false)}>
      <span className="toast-body">{toast.msg}</span>
      <span className="x" role="button" tabIndex={0} aria-label="Dismiss" onClick={clear} onKeyDown={keyClick(clear)}>✕</span>
    </div>
  );
  return (
    <div className={"toast" + (toast.actions ? " with-acts" : "")} role="presentation" onClick={clear} onMouseEnter={() => setHold(true)} onMouseLeave={() => setHold(false)}>
      <span className="toast-body">
        {toast.msg}
        {toast.actions && <span className="toast-acts">{toast.actions.map((a) => <button key={a.label} className="btn xs" onClick={(e) => { e.stopPropagation(); a.run(); clear(); }}>{a.label}</button>)}</span>}
      </span>
      <span className="x">✕</span>
    </div>
  );
}

/** The screen a view names; null for a view this web product doesn't have. */
function screenOf(view: View) {
  if (view.kind === "db") return <DatabaseScreen view={view} />;
  if (view.kind === "dbadmin") return <DatabaseAdminScreen tab={view.tab} />;
  if (view.kind === "share") return <ShareScreen token={view.token} />;
  if (view.kind === "shares") return <MySharesScreen />;
  return null;
}

/** ⌘F / ⌘G / ⇧⌘G (Ctrl on other systems) offered to the screen on show (useHotkey "find", "find-next", "find-prev");
 *  the browser's own find runs when no screen takes them. */
function useFindKeys() {
  useEffect(() => {
    const mac = /Mac|iPhone|iPad/.test(navigator.platform);
    const h = (e: KeyboardEvent) => {
      if (e.defaultPrevented) return; // the focused widget took it (the JSON editor has its own find)
      if (!(mac ? e.metaKey : e.ctrlKey) || e.altKey) return;
      const k = e.key.toLowerCase();
      const id = k === "f" && !e.shiftKey ? "find" : k === "g" ? (e.shiftKey ? "find-prev" : "find-next") : undefined;
      if (!id) return;
      const ev = new CustomEvent("gm:key", { detail: id, cancelable: true });
      window.dispatchEvent(ev);
      if (ev.defaultPrevented) e.preventDefault();
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, []);
}

export function App() {
  const view = useApp((s) => s.view);
  useFindKeys();
  // The address follows the screen: a link, a reload and Back land on it.
  useEffect(() => followAddress((v) => useApp.setState({ view: v })), []);
  const me = useServerMe();
  // My scripts and drafts follow the account, not the browser.
  useEffect(() => { if (me?.email) useDB.getState().adoptUser(me.email); }, [me?.email]);
  const content = screenOf(view);
  // A share link's page stands alone (US-P4.2.2): no way into the app, whose screens a visitor of a public link can't open.
  if (view.kind === "share") return (
    <>
      <div className="webshell"><div className="webshell-body"><Suspense fallback={null}>{content}</Suspense></div></div>
      <Toasts />
    </>
  );
  return (
    <>
      {content ? (
        <div className="webshell">
          <WebNav />
          <div className="webshell-body"><Suspense fallback={null}>{content}</Suspense></div>
        </div>
      ) : (
        <div className="window no-ctx" style={{ display: "block", padding: 24 }}>
          <p>This screen is not part of the web Database.</p>
          <button className="btn primary sm" onClick={() => useApp.getState().go({ kind: "db" })}>Back to Database</button>
        </div>
      )}
      <MustChangePassword />
      <ConfirmDialog />
      <Toasts />
    </>
  );
}
