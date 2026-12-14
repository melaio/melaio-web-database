// The web app's addresses: the Database home at "/", the dashboards at
// /boards[/<id>], a share link's rows at /share/<token>, my share links at
// /shares and this server's administration at /admin[/<tab>]
// (AGENTS.md: SCR-DBW-DB, SCR-DBW-BOARDS, SCR-DBW-SHARE, SCR-DBW-SHARES, SCR-DBW-ADMIN).
// The address follows the screen, so a link, a reload and the browser's Back
// button all land on the same screen.
import type { View } from "../store/shell";

export type AdminTab = "users" | "roles" | "connections" | "transforms" | "audit";

const ADMIN_TABS: readonly string[] = ["users", "roles", "connections", "transforms", "audit"];

const adminTab = (s: string): AdminTab | undefined => (ADMIN_TABS.includes(s) ? (s as AdminTab) : undefined);

/** The view an address names; an address the app doesn't name is the home. */
export function routeOf(pathname: string, hash: string): View {
  // Trailing slashes off with a loop: /\/+$/ backtracks on a long run of slashes.
  let end = pathname.length;
  while (end > 0 && pathname[end - 1] === "/") end--;
  const path = pathname.slice(0, end) || "/";
  if (path === "/admin" || path.startsWith("/admin/")) {
    const tab = adminTab(path.slice("/admin/".length)) ?? adminTab(hash.replace(/^#\/?/, "")) ?? "users";
    return { kind: "dbadmin", tab };
  }
  if (path.startsWith("/share/")) {
    let token = "";
    try { token = decodeURIComponent(path.slice("/share/".length)); } catch { token = ""; }
    if (token) return { kind: "share", token };
  }
  if (path === "/shares") return { kind: "shares" };
  if (path === "/boards" || path.startsWith("/boards/")) {
    const rest = path.slice("/boards/".length);
    let id: string | undefined;
    try { id = rest ? decodeURIComponent(rest) : undefined; } catch { id = undefined; }
    return { kind: "boards", id };
  }
  return { kind: "db" };
}

/** The address of a view this web app has; undefined for the others. */
export function pathOf(view: View): string | undefined {
  if (view.kind === "db") return "/";
  if (view.kind === "dbadmin") return view.tab && view.tab !== "users" ? "/admin/" + view.tab : "/admin";
  if (view.kind === "boards") return view.id ? "/boards/" + encodeURIComponent(view.id) : "/boards";
  if (view.kind === "share") return "/share/" + encodeURIComponent(view.token);
  if (view.kind === "shares") return "/shares";
  return undefined;
}

/** Follows the address from now on: Back/Forward and a hash change set the view,
 *  and an address the app doesn't name (/admin#roles, /?tab=tool:db) is
 *  rewritten to the one it opened. Returns the stop. */
export function followAddress(setView: (view: View) => void): () => void {
  const apply = () => {
    const view = routeOf(location.pathname, location.hash);
    setView(view);
    const path = pathOf(view);
    if (path && location.pathname + location.search + location.hash !== path) history.replaceState(null, "", path);
  };
  apply();
  addEventListener("popstate", apply);
  addEventListener("hashchange", apply);
  return () => {
    removeEventListener("popstate", apply);
    removeEventListener("hashchange", apply);
  };
}
