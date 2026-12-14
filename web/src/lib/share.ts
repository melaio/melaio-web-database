import type { DBResultCol, DBValue } from "./types";
import type { MenuItem } from "./menu";

// Whether a user may share rows of a connection (spec P4, US-P4.1.1): the server-wide switch is on and one of
// the user's grants there carries share, or share_public for a public link. API-PERM-ME carries both
// (shareEnabled, permissions). The Share button shows only when this is true; the server checks again.
export type ShareGrant = { connection?: string; functions?: string[] };
export type ShareAccess = { shareEnabled?: boolean; permissions?: ShareGrant[] };

export function canShare(me: ShareAccess | undefined, connection: string, isPublic = false): boolean {
  if (!me?.shareEnabled) return false;
  return (me.permissions ?? []).some((p) => p.connection === connection
    && (p.functions ?? []).some((f) => f === "share_public" || (!isPublic && f === "share")));
}

/** Whether my grants (API-PERM-ME) carry fn (an authz.Function: "query", "monitor"…) on connection, or on any connection when it is left out.
 *  undefined (still loading): no; null (no grants to read, the desktop app): yes. The UI hides what this says no to; the server checks again. */
export function granted(me: ShareAccess | null | undefined, fn: string, connection?: string): boolean {
  if (me === null) return true;
  return (me?.permissions ?? []).some((p) => (connection === undefined || p.connection === connection) && (p.functions ?? []).includes(fn));
}

/** Why a public link can't be made on this connection (US-P4.2.2 AC5), or undefined when it can. */
export const publicShareBlocked = (me: ShareAccess | undefined, connection: string): string | undefined =>
  canShare(me, connection, true) ? undefined : "Your roles don't grant share_public on this connection";

export type ShareKind = "snapshot" | "ref";

/** The Share menu: a private and a public snapshot link of the picked rows, then a private and a public live ref link of the query (US-P4.3.1).
 *  Without share_public the public ones are disabled and their tooltip says why (US-P4.2.2 AC5); with no row picked (opts.picked 0) so are the snapshots. */
export function shareMenuItems(me: ShareAccess | undefined, connection: string, share: (isPublic: boolean, kind: ShareKind) => void, opts: { picked?: number } = {}): MenuItem[] {
  const blocked = publicShareBlocked(me, connection);
  const noRows = opts.picked === 0 ? "Pick rows to share them as a snapshot" : undefined;
  return [
    { label: "Snapshot — private link", icon: "lock", disabled: !!noRows, title: noRows ?? "A copy of the picked rows: whoever is signed in to this server and has the link sees them", run: () => share(false, "snapshot") },
    { label: "Snapshot — public link", icon: "external", disabled: !!(blocked || noRows), title: blocked ?? noRows ?? "A copy of the picked rows: anyone with the link sees them, no sign-in", run: () => share(true, "snapshot") },
    { label: "Live ref — private link", icon: "lock", title: "The query, locked: each open runs it again on your read-only profile; whoever is signed in and has the link sees the current rows", run: () => share(false, "ref") },
    { label: "Live ref — public link", icon: "external", disabled: !!blocked, title: blocked ?? "The query, locked: each open runs it again on your read-only profile; anyone with the link sees the current rows, no sign-in", run: () => share(true, "ref") },
  ];
}

// Snapshots (US-P4.2.1): a copy of the picked rows kept on the server until its sharer removes it.
/** What a blurred column's values become in a snapshot; the server writes the same (shareMaskedValue, internal/api/share.go). */
export const MASKED = "••••••";
/** The most rows one snapshot holds (shareSnapshotRows in internal/api/share.go). */
export const SNAPSHOT_ROWS = 1000;

/** A snapshot as it is sent (API-SHARE-CREATE) and opened (API-SHARE-OPEN): the columns in the grid's order, the rows in the order on screen, the blurred columns. */
export interface Snapshot { columns: DBResultCol[]; rows: DBValue[][]; masked: string[] }
export type ShareCreateReq = (Snapshot & { connection: string; kind: "snapshot"; public: boolean }) | RefCreateReq;
export interface ShareCreated { id: string; token: string; path: string; kind: string; public: boolean; rows: number; max: number; /** a ref link: the sha256 of its locked SQL */ hash?: string }
/** A ref link adds when its rows were fetched (at), whether they were cut (truncated) and the row cap (max). */
export interface ShareOpened extends Snapshot { kind: string; public: boolean; createdAt: number; at?: number; truncated?: boolean; max?: number }

/** The note a ref link's page shows (US-P4.3.2): when its rows were fetched — a result is reused for a minute (AC2) —
 *  and that they were cut at the row cap (AC3); undefined for a snapshot. */
export function refNote(s: Pick<ShareOpened, "kind" | "at" | "truncated" | "max" | "rows">, when: (ms: number) => string): string | undefined {
  if (s.kind !== "ref") return undefined;
  const parts: string[] = [];
  if (s.at) parts.push(`Data fetched ${when(s.at)}`);
  if (s.truncated) parts.push(`Showing the first ${(s.max ?? s.rows.length).toLocaleString("en-US")} rows only: the query returns more`);
  return parts.length ? parts.join(" · ") : undefined;
}

// Ref links (US-P4.3.1): no rows are kept; each open runs the locked SQL again on the sharer's connection, on a read-only profile.
/** What the sharer confirms before a ref link is made (AC1); refWarning in internal/api/share.go says the same. */
export const REF_WARNING = "Anyone with this link runs this query with your permissions, on your read-only profile, each time they open it.";
/** A ref link as API-SHARE-CREATE takes it: the query, its database, the blurred columns, and the yes to REF_WARNING. */
export interface RefCreateReq { connection: string; kind: "ref"; public: boolean; sql: string; database?: string; masked: string[]; /** the columns the link shows (unset: all); the server drops the others on each open */ keep?: string[]; confirmed: true }
export type Confirm = (q: { title: string; body: string; ok: string }) => Promise<boolean>;

/** A ref link: the warning first, and only a yes sends API-SHARE-CREATE (AC1); undefined when the sharer said no. */
export async function shareRef(req: Omit<RefCreateReq, "kind" | "confirmed">, confirm: Confirm, create: (q: RefCreateReq) => Promise<ShareCreated>): Promise<ShareCreated | undefined> {
  const yes = await confirm({
    title: `Share this query as a live ${req.public ? "public" : "private"} link?`,
    body: `${REF_WARNING} The query is locked: nobody with the link can change it or its values.`,
    ok: "Share",
  });
  return yes ? create({ ...req, kind: "ref", confirmed: true }) : undefined;
}

/** The picked rows (indexes into rows, in the order on screen) as a snapshot, every column in the grid's order (AC1);
 *  a blurred column's values never leave the browser (AC3). */
export function snapshotOf(columns: DBResultCol[], rows: DBValue[][], picked: number[], blurred: (j: number) => boolean): Snapshot {
  const hide = columns.map((_, j) => blurred(j));
  return {
    columns: columns.map((c) => ({ name: c.name, type: c.type })),
    rows: picked.map((i) => columns.map((_, j) => (hide[j] ? MASKED : rows[i]?.[j] ?? null))),
    masked: columns.filter((_, j) => hide[j]).map((c) => c.name),
  };
}

/** A share page's JSON view (AC2): one object per row, keyed by the column names. */
export const snapshotJSON = (s: Pick<Snapshot, "columns" | "rows">): Record<string, DBValue>[] =>
  s.rows.map((row) => Object.fromEntries(s.columns.map((c, j) => [c.name, row[j] ?? null])));

// My shares (US-P4.2.3).
/** One of my share links (API-SHARE-LIST): no link in it, the server keeps only its token's hash; openedAt 0 until first opened. */
export interface MyShare {
  id: string; kind: string; public: boolean; visibility: string; connection: string; connectionName: string;
  rows: number; createdAt: number; openedAt: number;
}

/** A My shares line as shown (AC1): kind, visibility, connection, last opened, and the button that ends it (Stop for a ref link). */
export function myShareRow(s: MyShare, when: (ms: number) => string) {
  const ref = s.kind === "ref";
  return {
    kind: ref ? "Ref" : "Snapshot",
    visibility: s.public ? "Public" : "Private",
    connection: s.connectionName || s.connection,
    opened: s.openedAt ? when(s.openedAt) : "Never",
    action: ref ? "Stop" : "Remove",
  };
}

/** A share link's address: the token in the path, never in the query string. */
export const shareURL = (origin: string, token: string) => `${origin}/share/${encodeURIComponent(token)}`;

/** The login page, then back to path (US-P4.2.2 AC1): the address goes after #, so a share token is never in a query string (loginURL in internal/web/spa.go). */
export const loginURL = (path: string) => `/login.html#next=${encodeURIComponent(path)}`;
