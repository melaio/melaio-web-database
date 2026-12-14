// The window frame of this server's web UI: a toolbar with the breadcrumb of
// what is open and the sidebar toggle, the sidebar, the screen, a status line.
// (The desktop app's tab rail, split panes and tool panels are not here.)
import { useEffect, useRef, useState, type MouseEvent, type ReactNode } from "react";
import { Icon, Logo } from "../components/Icon";
import { useApp, type View } from "../store/shell";
import { toggleTheme, useTheme } from "../lib/theme";
import { toggleFocus, useFocus } from "../lib/focus";
import { createPortal } from "react-dom";
import { DisplaySettingsDialog } from "../components/DisplaySettings";
import { applyPanelWidths, nudgePanel, resetPanel, startPanelDrag } from "../lib/resize";
import { api } from "../lib/ipc";
import { granted, type ShareAccess } from "../lib/share";

/** The drag type the Database tab strip uses (kept for that code). */
export const DT_TOOL_ITEM = "application/x-bee-tool-item";

export interface Crumb { label: ReactNode; level?: string; onClick?: () => void; mono?: boolean; title?: string }

export type ServerMe = { email: string; isAdmin: boolean; csrf: string; mustChangePassword: boolean };

let meOnce: Promise<ServerMe | null> | undefined;
/** Who is signed in on this server (one request per page load however many views ask). */
export function useServerMe(): ServerMe | null | undefined {
  const [me, setMe] = useState<ServerMe | null>();
  useEffect(() => {
    meOnce ??= fetch("/api/auth/me", { credentials: "same-origin", headers: { Accept: "application/json" } })
      .then((r) => (r.ok ? r.json() : null))
      .then((m: { user?: { email?: string; mustChangePassword?: boolean }; isAdmin?: boolean; csrfToken?: string } | null) =>
        (m?.user ? { email: String(m.user.email ?? ""), isAdmin: !!m.isAdmin, csrf: typeof m.csrfToken === "string" ? m.csrfToken : "", mustChangePassword: !!m.user.mustChangePassword } : null))
      .catch(() => null);
    let gone = false;
    void meOnce.then((m) => { if (!gone) setMe(m); });
    return () => { gone = true; };
  }, []);
  return me;
}

let grantsOnce: Promise<ShareAccess | null> | undefined;
/** My grants (API-PERM-ME; an admin's cover every connection), one request per page load:
 *  undefined while it loads, null where there are none to read (the desktop app). */
export function useMyGrants(): ShareAccess | null | undefined {
  const [g, setG] = useState<ShareAccess | null>();
  useEffect(() => {
    grantsOnce ??= api.shareAccess().then((a) => a ?? null);
    let gone = false;
    void grantsOnce.then((a) => { if (!gone) setG(a); });
    return () => { gone = true; };
  }, []);
  return g;
}

function CrumbLabel({ c, cur }: { c: Crumb; cur: boolean }) {
  return (
    <span className={"c" + (c.onClick ? " link" : "") + (cur ? " cur" : "") + (c.mono ? " mono" : "")} title={c.title}
      {...(c.onClick ? { role: "button", tabIndex: 0, onClick: c.onClick, onKeyDown: (e: React.KeyboardEvent) => { if (e.key === "Enter" || e.key === " ") c.onClick?.(); } } : {})}>
      <span className="ellipsis">{c.label}</span>
    </span>
  );
}

/** The screen frame. */
export function Shell({ crumbs, actions, side, main, ctx, status, noCtx, noSide, loading, lead }: {
  crumbs: Crumb[]; actions?: ReactNode; side: ReactNode; main: ReactNode; ctx?: ReactNode; status?: ReactNode; noCtx?: boolean; noSide?: boolean; loading?: boolean;
  lead?: ReactNode; ownSide?: string; screen?: string; noToolbar?: boolean;
}) {
  const [sideHidden, setSideHidden] = useState(false);
  // The sidebar's width (--w-side): the one dragged last in this browser, else sized to the window.
  useEffect(() => { applyPanelWidths(); }, []);
  return (
    <div className={"window" + (noCtx ? " no-ctx" : "") + (sideHidden || noSide ? " side-hidden" : "")} style={{ ["--h-tabs" as string]: "0px" }}>
      <div className="toolbar">
        {!noSide && (
          <button className={"btn ghost sm icon side-tgl" + (sideHidden ? " on" : "")} title={(sideHidden ? "Show" : "Hide") + " the sidebar"} aria-label={(sideHidden ? "Show" : "Hide") + " the sidebar"} onClick={() => setSideHidden((v) => !v)}>
            <Icon name="panelLeft" size={13} />
          </button>
        )}
        {lead}
        <div className="crumbs">
          {crumbs.map((c, i) => (
            <span key={i} style={{ display: "contents" }}>
              {i > 0 && <span className="sep"><Icon name="chevR" size={12} /></span>}
              {c.level && <span className="lvl">{c.level}</span>}
              <CrumbLabel c={c} cur={i === crumbs.length - 1} />
            </span>
          ))}
        </div>
        <div className="actions">{actions}</div>
      </div>
      <div className="side">
        {side}
        {!noSide && !sideHidden && <SideEdge />}
      </div>
      <div className="main">{loading && <div className="loadbar" />}{main}</div>
      {!noCtx && <div className="ctx">{ctx}</div>}
      <div className="status">
        <span className="dot" />Web Database
        {status}
        <span className="spacer" />
        <span className="credit">Made by Melaio <Icon name="heart" size={11} /></span>
      </div>
    </div>
  );
}

/** The drag handle on the sidebar's right edge: drag to resize, double-click or Home resets, ←/→ nudge. */
function SideEdge() {
  const onKey = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "Home") { e.preventDefault(); resetPanel("side"); return; }
    const by = e.key === "ArrowRight" ? 24 : e.key === "ArrowLeft" ? -24 : 0;
    if (!by) return;
    e.preventDefault();
    nudgePanel("side", by);
  };
  return (
    <div className="side-edge" role="separator" aria-orientation="vertical" aria-label="Resize the sidebar" tabIndex={0}
      title="Drag to resize — double-click resets" onPointerDown={(e) => startPanelDrag(e, "side", 1)} onDoubleClick={() => resetPanel("side")} onKeyDown={onKey} />
  );
}

/** The web app's top bar: its screens as real links (a middle click opens
 *  one in a new window), Home being "/". */
export function WebNav() {
  const view = useApp((s) => s.view);
  const go = useApp((s) => s.go);
  const me = useServerMe();
  const grants = useMyGrants();
  const open = (v: View) => (e: MouseEvent<HTMLAnchorElement>) => { e.preventDefault(); go(v); };
  const tab = (on: boolean) => "rtab" + (on ? " active" : "");
  return (
    <nav className="tabsbar webnav" aria-label="This server">
      <a className={tab(view.kind === "db")} href="/" onClick={open({ kind: "db" })} aria-current={view.kind === "db" ? "page" : undefined}>
        <Icon name="home" size={12} /><span>Home</span>
      </a>
      {/* A tile runs with the viewer's query grant (API-DB-BOARD-RUN): without one anywhere, no dashboard can show anything. */}
      {granted(grants, "query") && (
        <a className={tab(view.kind === "boards")} href="/boards" onClick={open({ kind: "boards" })} aria-current={view.kind === "boards" ? "page" : undefined}>
          <Icon name="chart" size={12} /><span>Dashboards</span>
        </a>
      )}
      <a className={tab(view.kind === "shares")} href="/shares" onClick={open({ kind: "shares" })} aria-current={view.kind === "shares" ? "page" : undefined}>
        <Icon name="external" size={12} /><span>My shares</span>
      </a>
      {me?.isAdmin !== false && (
        <a className={tab(view.kind === "dbadmin")} href="/admin" onClick={open({ kind: "dbadmin" })} aria-current={view.kind === "dbadmin" ? "page" : undefined}>
          <Icon name="shield" size={12} /><span>Administration</span>
        </a>
      )}
      <span className="nav-end">
        <FocusToggle />
        <ThemeToggle />
        <ServerMenu me={me} />
      </span>
    </nav>
  );
}

/** The logo at the right end, as in Melaio One: it opens the signed-in account and the way out. */
function ServerMenu({ me }: { me: ServerMe | null | undefined }) {
  const [open, setOpen] = useState(false);
  const [settings, setSettings] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const settingsItem = (
    <button type="button" role="menuitem" className="bm-item" onClick={() => { setOpen(false); setSettings(true); }}><Icon name="type" size={13} />Display settings…</button>
  );
  useEffect(() => {
    if (!open) return;
    const off = (e: Event) => {
      if (e instanceof KeyboardEvent ? e.key === "Escape" : !box.current?.contains(e.target as Node)) setOpen(false);
    };
    window.addEventListener("pointerdown", off, true);
    window.addEventListener("keydown", off, true);
    return () => { window.removeEventListener("pointerdown", off, true); window.removeEventListener("keydown", off, true); };
  }, [open]);
  return (
    <div className="brandwrap" ref={box}>
      <button type="button" className={"brandmark" + (open ? " open" : "")} title={me?.email || "Account"}
        aria-label="Account and sign out" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
        <Logo size={18} color="var(--header-fg-strong)" /><span>Web Database</span>
        <Icon name="chevD" size={11} />
      </button>
      {open && (
        <div className="brand-menu" role="menu" aria-label="Account">
          {me ? (
            <>
              <div className="bm-acct" title={me.email}>
                <Icon name="user" size={13} /><span className="ellipsis">{me.email}</span>
                {me.isAdmin && <span className="bm-role">Admin</span>}
              </div>
              {settingsItem}
              <button type="button" role="menuitem" className="bm-item" onClick={() => void signOut(me.csrf)}><Icon name="logOut" size={13} />Sign out</button>
            </>
          ) : (
            <>
              <div className="bm-acct"><Icon name="user" size={13} /><span className="ellipsis">Not signed in</span></div>
              {settingsItem}
            </>
          )}
        </div>
      )}
      {settings && createPortal(<DisplaySettingsDialog onClose={() => setSettings(false)} />, document.body)}
    </div>
  );
}

/** Focus mode: hides the breadcrumb, the table's page bar and its footer so the rows take the window; yellow while on. */
function FocusToggle() {
  const on = useFocus();
  const label = on ? "Leave focus mode" : "Focus mode — hide the bars around the rows";
  return (
    <button type="button" className={"theme-tgl focus-tgl" + (on ? " on" : "")} title={label} aria-label={label} aria-pressed={on} onClick={toggleFocus}>
      <Icon name="focus" size={14} />
    </button>
  );
}

/** Light or dark, for whoever is signed in: the choice stays in this browser and the login page shares it. */
function ThemeToggle() {
  const theme = useTheme();
  const next = theme === "dark" ? "light" : "dark";
  const label = `Switch to ${next} mode`;
  return (
    <button type="button" className="theme-tgl" title={label} aria-label={label} onClick={toggleTheme}>
      <Icon name={theme === "dark" ? "sun" : "moon"} size={14} />
    </button>
  );
}

/** Ends the session (API-AUTH-LOGOUT), then shows the login page. A missing CSRF token is read from
 *  API-AUTH-ME first, so the request is not refused with 403. */
async function signOut(csrf: string): Promise<void> {
  try {
    let token = csrf;
    if (!token) {
      const r = await fetch("/api/auth/me", { credentials: "same-origin", headers: { Accept: "application/json" } });
      if (r.ok) token = String((await r.json())?.csrfToken ?? "");
    }
    await fetch("/api/auth/logout", { method: "POST", credentials: "same-origin", headers: { "X-CSRF-Token": token } });
  } catch {
    /* the login page still asks for a new session */
  }
  location.replace("/login.html");
}
