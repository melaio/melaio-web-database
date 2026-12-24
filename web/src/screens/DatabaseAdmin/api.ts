// melaio-web-db's Administration endpoints (FR-DBS2.6) and the data they carry.
// Every call names the API-… ID it uses; writes carry the session's CSRF token.
// Ported from melaio-db-web's src/api/admin.ts when the old web went.

export type User = { id: string; email: string; isAdmin: boolean; disabled: boolean; mustChangePassword?: boolean };
export type UserListResponse = { users: User[] };
export type InviteCreated = { invite: { email: string; expiresAt: string }; link: string; emailSent?: boolean; emailError?: string };
export type RoleGrant = { connection: string; databases: string[]; functions: string[]; profile: string };
/** The drivers of message brokers: a connection of one of these is not a database. */
export const BROKER_DRIVERS = ["kafka", "nats", "rabbitmq"] as const;
export const isBrokerDriver = (driver?: string): boolean => !!driver && (BROKER_DRIVERS as readonly string[]).includes(driver);
/** The functions a message broker uses: browse (topics, streams, queues…) and write (publish, create, delete). */
export const BROKER_FUNCTIONS: string[] = ["browse", "write"];
const DRIVER_LABELS: Record<string, string> = {
  postgres: "PostgreSQL", mysql: "MySQL", sqlite: "SQLite", mongodb: "MongoDB", clickhouse: "ClickHouse",
  redis: "Redis", elasticsearch: "Elasticsearch", s3: "S3", kafka: "Kafka", nats: "NATS", rabbitmq: "RabbitMQ",
};
/** A driver's name as the screens show it. */
export const driverLabel = (driver?: string): string => (driver ? DRIVER_LABELS[driver] ?? driver : "");
export type RoleAssignments = { users: { id: string; email: string }[] };
export type AdminRole = { id: string; name: string; grants: RoleGrant[]; assignments: RoleAssignments };
export type RoleTemplate = { name: string; functions: string[] };
export type RolesResponse = { roles: AdminRole[]; templates: RoleTemplate[] };
export type ProfileInput = { id?: string; name: string; user: string; secret: string; readOnly: boolean };
export type SSHInput = { host: string; port: number; user: string; auth: "key" | "password"; secret: string; knownHosts: string };
export type ConnectionInput = { name: string; driver: string; host: string; port: number; database: string; params: string; profiles: ProfileInput[]; ssh?: SSHInput; showSystem?: boolean };
export type ConnectionProfile = { id: string; name: string; user: string; readOnly: boolean; hasSecret: boolean };
export type ConnectionSSH = { host: string; port: number; user: string; auth: string; hasSecret: boolean; knownHosts: string };
export type ConnectionSummary = { id: string; name: string; driver: string; host?: string; port?: number; database?: string; params?: string; profiles?: ConnectionProfile[]; ssh?: ConnectionSSH; databases?: string[]; showSystem?: boolean };
export type ConnectionTestResult = { profile: string; ok: boolean; version?: string; databases: string[]; broaderThanGrants: boolean; error?: string };
export type AuditEntry = { ts: string; user: string; email: string; ip: string; apiId: string; connection: string; database: string; function: string; profile: string; statement: string; result: string; rows: number; durationMs: number };
export type AuditFilter = { user?: string; connection?: string; function?: string; result?: string; from?: string; to?: string; limit?: number };
export type RoleTarget = { userId: string };
export type TransformColumn = { name: string; expr: string };
export type AdminTransform = { id: string; connection: string; schema: string; table: string; columns?: TransformColumn[]; filter?: string; version: number; updatedBy: string; updatedAt: number };
export type TransformInput = { connection: string; schema: string; table: string; columns?: TransformColumn[]; filter?: string };

export class ApiError extends Error {
  readonly status: number;
  /** The JSON error body, for fields such as fingerprint. */
  readonly body?: Record<string, unknown>;
  constructor(status: number, message: string, body?: Record<string, unknown>) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.body = body;
  }
}

let csrf: string | null = null;
let auth: Promise<void> | null = null;

/** The session's CSRF token (API-AUTH-ME). A 401 sends the page to the login screen. */
async function signedIn(): Promise<void> {
  if (csrf) return;
  auth ??= (async () => {
    try {
      const res = await fetch("/api/auth/me", { credentials: "same-origin", headers: { Accept: "application/json" } });
      if (res.ok) {
        const body = await res.json();
        csrf = typeof body?.csrfToken === "string" ? body.csrfToken : null;
      } else if (res.status === 401) {
        const next = encodeURIComponent(location.pathname + location.search + location.hash);
        location.replace(`/login.html?next=${next}`);
      }
    } catch {
      /* the call that needed it reports the failure */
    }
  })();
  return auth;
}

async function req<T>(apiId: string, path: string, method: "GET" | "POST" | "PUT" | "DELETE" = "GET", body?: unknown): Promise<T> {
  await signedIn();
  const headers: Record<string, string> = { Accept: "application/json" };
  const init: RequestInit = { method, headers, credentials: "same-origin" };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }
  if (method !== "GET" && csrf) headers["X-CSRF-Token"] = csrf;
  const res = await fetch(path, init);
  if (import.meta.env.DEV) console.debug(`[admin] ${apiId} (${res.status})`);
  if (!res.ok) {
    let message = `The server answered ${res.status}.`;
    let body: Record<string, unknown> | undefined;
    try {
      const err = await res.json();
      if (err && typeof err === "object") body = err as Record<string, unknown>;
      if (typeof err?.error === "string") message = err.error;
    } catch {
      /* not JSON */
    }
    throw new ApiError(res.status, message, body);
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

function auditQuery(filter: AuditFilter): string {
  const q = new URLSearchParams();
  if (filter.user) q.set("user", filter.user);
  if (filter.connection) q.set("connection", filter.connection);
  if (filter.function) q.set("function", filter.function);
  if (filter.result) q.set("result", filter.result);
  if (filter.from) q.set("from", filter.from);
  if (filter.to) q.set("to", filter.to);
  if (filter.limit) q.set("limit", String(filter.limit));
  const s = q.toString();
  return s ? `?${s}` : "";
}

export type AdminApi = {
  me(): Promise<{ user: User; isAdmin: boolean; mailConfigured: boolean }>;
  users(): Promise<UserListResponse>;
  createUser(input: { email: string; password: string; isAdmin: boolean }): Promise<User>;
  invite(email: string): Promise<InviteCreated>;
  disableUser(id: string): Promise<{ ok: boolean; closedConnections: number }>;
  deleteUser(id: string): Promise<{ ok: boolean; closedConnections: number }>;
  roles(): Promise<RolesResponse>;
  saveRole(id: string | undefined, name: string, grants: RoleGrant[]): Promise<AdminRole>;
  deleteRole(id: string): Promise<void>;
  assignRole(roleId: string, target: RoleTarget): Promise<void>;
  unassignRole(roleId: string, target: RoleTarget): Promise<void>;
  connections(): Promise<ConnectionSummary[]>;
  saveConnection(id: string | undefined, input: ConnectionInput): Promise<ConnectionSummary>;
  deleteConnection(id: string): Promise<void>;
  testConnection(id: string): Promise<ConnectionTestResult[]>;
  hostKeys(id: string): Promise<string[]>;
  acceptHostKey(id: string, fingerprint: string): Promise<void>;
  audit(filter: AuditFilter): Promise<AuditEntry[]>;
  downloadAudit(filter: AuditFilter, name?: string): Promise<void>;
  retention(): Promise<number>;
  setRetention(days: number): Promise<number>;
  shareEnabled(): Promise<boolean>;
  setShareEnabled(enabled: boolean): Promise<boolean>;
  transforms(connection: string): Promise<AdminTransform[]>;
  saveTransform(input: TransformInput): Promise<AdminTransform>;
  deleteTransform(id: string): Promise<void>;
};

export const adminApi: AdminApi = {
  me: () => req<{ user: User; isAdmin: boolean; mailConfigured: boolean }>("API-AUTH-ME", "/api/auth/me"),
  users: () => req<UserListResponse>("API-USER-LIST", "/api/users"),
  createUser: (input) => req<{ user: User }>("API-USER-CREATE", "/api/users", "POST", input).then((r) => r.user),
  invite: (email) => req<InviteCreated>("API-USER-INVITE", "/api/users/invite", "POST", { email }),
  disableUser: (id) => req<{ ok: boolean; closedConnections: number }>("API-USER-DISABLE", `/api/users/${encodeURIComponent(id)}/disable`, "POST"),
  // API-USER-DELETE
  deleteUser: (id) => req<{ ok: boolean; closedConnections: number }>("API-USER-DELETE", `/api/users/${encodeURIComponent(id)}`, "DELETE"),
  roles: () => req<RolesResponse>("API-ROLE-LIST", "/api/roles"),
  saveRole: (id, name, grants) => req<{ role: AdminRole }>("API-ROLE-SAVE", id ? `/api/roles/${encodeURIComponent(id)}` : "/api/roles", id ? "PUT" : "POST", { name, grants }).then((r) => r.role),
  deleteRole: (id) => req<{ ok: boolean }>("API-ROLE-DELETE", `/api/roles/${encodeURIComponent(id)}`, "DELETE").then(() => undefined),
  assignRole: (roleId, target) => req<{ ok: boolean }>("API-ROLE-ASSIGN", `/api/roles/${encodeURIComponent(roleId)}/assignments`, "POST", target).then(() => undefined),
  unassignRole: (roleId, target) => req<{ ok: boolean }>("API-ROLE-ASSIGN", `/api/roles/${encodeURIComponent(roleId)}/assignments`, "DELETE", target).then(() => undefined),
  connections: () => req<{ connections: ConnectionSummary[] }>("API-CONN-LIST", "/api/connections").then((r) => r.connections),
  saveConnection: (id, input) => req<{ connection: ConnectionSummary }>("API-CONN-SAVE", id ? `/api/connections/${encodeURIComponent(id)}` : "/api/connections", id ? "PUT" : "POST", input).then((r) => r.connection),
  deleteConnection: (id) => req<{ ok: boolean }>("API-CONN-DELETE", `/api/connections/${encodeURIComponent(id)}`, "DELETE").then(() => undefined),
  testConnection: (id) => req<{ profiles: ConnectionTestResult[] }>("API-CONN-TEST", `/api/connections/${encodeURIComponent(id)}/test`, "POST").then((r) => r.profiles),
  hostKeys: (id) => req<{ fingerprints: string[] }>("API-CONN-HOSTKEY", `/api/connections/${encodeURIComponent(id)}/host-keys`).then((r) => r.fingerprints),
  acceptHostKey: (id, fingerprint) => req<{ ok: boolean }>("API-CONN-HOSTKEY", `/api/connections/${encodeURIComponent(id)}/host-keys`, "POST", { fingerprint }).then(() => undefined),
  audit: (filter) => req<{ entries: AuditEntry[] }>("API-AUDIT-LIST", `/api/audit${auditQuery(filter)}`).then((r) => r.entries),
  downloadAudit: async (filter, name = "audit.csv") => {
    await signedIn();
    const res = await fetch(`/api/audit/export.csv${auditQuery(filter)}`, { credentials: "same-origin" });
    if (!res.ok) throw new ApiError(res.status, `The server answered ${res.status}.`);
    const url = URL.createObjectURL(await res.blob());
    const a = document.createElement("a");
    a.href = url;
    a.download = name;
    a.click();
    URL.revokeObjectURL(url);
  },
  retention: () => req<{ days: number }>("API-DB-OPERATION-RETENTION", "/api/db/operation-retention").then((r) => r.days),
  setRetention: (days) => req<{ days: number }>("API-DB-OPERATION-RETENTION", "/api/db/operation-retention", "PUT", { days }).then((r) => r.days),
  // API-SHARE-SETTINGS
  shareEnabled: () => req<{ enabled: boolean }>("API-SHARE-SETTINGS", "/api/share/settings").then((r) => r.enabled),
  setShareEnabled: (enabled) => req<{ enabled: boolean }>("API-SHARE-SETTINGS", "/api/share/settings", "PUT", { enabled }).then((r) => r.enabled),
  // API-DB-TRANSFORM-LIST
  transforms: (connection) => req<AdminTransform[]>("API-DB-TRANSFORM-LIST", `/api/db/transforms?connection=${encodeURIComponent(connection)}`),
  // API-DB-TRANSFORM-SAVE
  saveTransform: (input) => req<AdminTransform>("API-DB-TRANSFORM-SAVE", "/api/db/transforms", "POST", input),
  // API-DB-TRANSFORM-DELETE
  deleteTransform: (id) => req<{ ok: boolean }>("API-DB-TRANSFORM-DELETE", `/api/db/transforms/${encodeURIComponent(id)}`, "DELETE").then(() => undefined),
};