// Asking before a database changes: a statement with a danger (every row, a
// DROP, FLUSHALL…), or any change on a connection marked Production. The
// backend says what each statement can do (api.dbClassify), for the
// connection's engine.
import { api } from "./ipc";
import type { DBStmt, VaultEntry } from "./types";
import { useApp } from "../store/shell";
import { useVault } from "../store/conns";

/** Asks when the statements need it: one with a danger, or any change on a production connection. True: run them. */
export async function okToRun(conn: VaultEntry | undefined, sts: DBStmt[]): Promise<boolean> {
  const changes = (s: DBStmt) => s.risk !== "read" && s.risk !== "tx";
  const risky = sts.filter((s) => s.danger || (conn?.prod && changes(s)));
  if (!risky.length) return true;
  const why = [...new Set(risky.map((s) => s.danger).filter((d): d is string => !!d))].map((d) => d[0].toUpperCase() + d.slice(1) + ".");
  return useApp.getState().confirm({
    title: conn?.prod ? `Change ${conn.name} — a production database?` : risky.length === 1 ? "Run this?" : `Run these ${risky.length}?`,
    body: conn?.prod ? [...why, "The connection is marked Production: every change asks first."] : why,
    code: [...risky.slice(0, 12).map((s) => s.sql), ...(risky.length > 12 ? [`… and ${risky.length - 12} more`] : [])],
    ok: "Run", danger: true,
  });
}

/** text (SQL, mongosh, Redis command lines, "METHOD /path" lines) about to run on a saved connection: asks as okToRun does — on a production connection only, unless always (a console: its dangers ask everywhere). True: go on. */
export async function okToChange(connId: string, text: string, always = false): Promise<boolean> {
  const conn = useVault.getState().list.find((e) => e.id === connId);
  if (!conn || (!conn.prod && !always)) return true;
  return okToRun(conn, await api.dbClassify(conn.driver ?? "postgres", text).catch((): DBStmt[] => []));
}
