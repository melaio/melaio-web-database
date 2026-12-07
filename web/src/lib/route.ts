// The web app's addresses: the Database home at "/" and this server's
// administration at /admin[/<tab>] (AGENTS.md: SCR-DBW-DB, SCR-DBW-ADMIN).
// The address follows the screen, so a link, a reload and the browser's Back
// button all land on the same screen.
import type { View } from "../store/shell";

export type AdminTab = "users" | "roles" | "connections" | "audit";

const ADMIN_TABS: readonly string[] = ["users", "roles", "connections", "audit"];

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
  return { kind: "db" };
}

/** The address of a view this web app has; undefined for the others. */
export function pathOf(view: View): string | undefined {
  if (view.kind === "db") return "/";
  if (view.kind === "dbadmin") return view.tab && view.tab !== "users" ? "/admin/" + view.tab : "/admin";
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
