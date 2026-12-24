# AGENTS.md

Instructions for the AI agents that work in this project.

<!-- melaio:corrid -->
## Correlation IDs (screens, APIs, docs)

Every screen and every API endpoint has one stable ID, and every place that is about it names that ID: the code, the docs, specs, tasks, commits and the running app in dev builds. When you are told about a screen or an endpoint, search for its ID first instead of guessing from names or paths.

### Format

- Screen: `SCR-<AREA>-<NAME>`, e.g. `SCR-ORDER-LIST`, `SCR-ORDER-DETAIL`.
- Endpoint: `API-<AREA>-<ACTION>`, e.g. `API-ORDER-CANCEL`.
- Upper-case letters, digits and `-` only. An ID is never renamed or reused: when a screen or endpoint goes, its ID is retired.

### Where the ID is written

- Screen: its root element has `data-screen-id="SCR-…"`, and its file has a `SCR-…` comment near the top.
- Endpoint: its route registration or handler has an `API-…` comment; the client function that calls it has the same comment.
- Docs: a screen's or endpoint's document has `id: SCR-…` / `id: API-…` in its frontmatter. A screen's document lists the `API-…` IDs it calls; an endpoint's document lists the `SCR-…` IDs that call it.
- Specs, tasks, commit messages and questions name the ID whenever they talk about a screen or an endpoint.

### Dev builds show it, release builds don't

- In a dev build each screen shows a small badge with its `SCR-…` in a corner, keeps `data-screen-id` in the DOM, and the server answers each endpoint with an `X-Api-Id: API-…` header, so a screenshot, the DOM or the network log tells at once which screen and endpoint they show.
- A release build shows none of them: the badge, the attribute and the header are behind the build's dev flag (`import.meta.env.DEV`, `process.env.NODE_ENV !== "production"`, a build tag), never shipped to users.

### When you work

- Adding a screen or an endpoint: give it a new ID that no file uses yet and write it in every place above.
- Changing one: keep its ID; update the documents that list it.
- An ID you can't find in the project: say so and ask, don't guess which screen or endpoint was meant.
<!-- /melaio:corrid -->

## Retired IDs: dashboards (spec P3, FR-P3.3)

The Dashboards screen was removed (migration `0014_drop_db_board.sql` drops its tables). `SCR-DBW-BOARDS` and `API-DB-BOARD-LIST`, `-SAVE`, `-DELETE`, `-PEOPLE`, `-RUN` are retired: don't reuse them. `API-DB-DASHBOARD` (the PostgreSQL monitor's dashboard) is unrelated and stays.

## IDs in use: sharing (spec P4)

- `API-SHARE-SETTINGS`: GET and PUT /api/share/settings — the server-wide share switch (admin), on `SCR-DBW-ADMIN-SETTINGS`. `API-PERM-ME` carries it as `shareEnabled`.
- `SCR-DBW-ADMIN-SETTINGS`: the Settings tab of Administration (`/admin/settings`, `web/src/screens/DatabaseAdmin/SettingsPanel.tsx`); holds the share switch and calls `API-SHARE-SETTINGS`.
- `API-SHARE-CREATE`: POST /api/shares — a snapshot link of rows picked in a query result (US-P4.2.1), or with `kind: "ref"` a live ref link of the query (US-P4.3.1): `confirmed` must be true, the SQL one statement that only reads, the sharer's grants must give a read-only profile; the SQL is kept with its sha256. With `kind: "json"` it is a link of `json`, what the JSON Playground held (US-P7.3.3): any JSON value, an array of 1000 items at most (else a 400 with `max`), 8 MB at most (413); the rest is as for a snapshot. `expiresInDays` is 1, 7, 30 or 90 (7 when not sent; anything else is a 400 with reason `expiry`) and the answer has `expiresAt`: every link expires, and an hourly cleanup deletes it with its rows, its database handle and its cached result (US-P7.2.1). `audience` is who opens it (US-P7.3.1): `people` (the sharer and the accounts of `emails`, 1 to 50, else a 400 with reason `recipients`), `signed_in` or `public`; not sent, `public` decides; an unknown one, or `emails` with another audience, is a 400 with reason `audience`. `people` and `signed_in` need `share`, `public` needs `share_public`. Emails with no account or a disabled one are a 400 with reason `no_account` that lists them in `emails`. With SMTP set each recipient is emailed the link and its expiry, and the answer has `emailSent` (false when one failed; the link is made anyway). The audit row has the audience and the emails. From `SCR-DBW-DB`: its Share modal (`web/src/components/ShareDialog.tsx`, US-P7.3.2), opened from a grid or from the JSON Playground (a copy only).
- `API-SHARE-OPEN`: GET /api/shares/{token} — the rows a share link opens; a public link needs no session. An unknown, expired, removed or stopped token is the same 404, on `SCR-DBW-SHARE` too; so is a `people` link for a signed-in account that is neither its sharer nor a recipient, an admin included, even once every recipient's account is deleted (`db_share.restricted`, US-P7.3.1). A json link answers `json` in place of `columns` and `rows`. A ref link runs its kept SQL (checked against its hash) on the sharer's read-only profile; the query string and body are ignored. Each ref open checks the sharer's grants again before anything else (no query once `query` is gone), reuses a result for 60 s (`at` = when fetched, `cached`), gives 1000 rows at most (`truncated`, `max`) and allows 120 ref opens a minute per IP, then 429 with `Retry-After`; the audit row of a run names the sharer and the share id (US-P4.3.2).
- `API-SHARE-LIST`: GET /api/shares — my share links: kind, visibility, `audience`, the recipients' `emails`, connection, rows, created, last opened and `expiresAt` (no link: only the token's hash is kept), on `SCR-DBW-SHARES` (US-P4.2.3).
- `API-SHARE-RENEW`: PUT /api/shares/{id}/expiry — `{expiresInDays}` (1, 7, 30 or 90, required; else a 400 with reason `expiry`) gives one of my share links a new expiry counted from now and answers `expiresAt`; its token stays. Another account's share or an expired one is a 404; without the grant that making the link needs (`share`, or `share_public` for a public one) or with the switch off, a 403. The audit row has the share id and the new expiry (US-P7.2.2). From `SCR-DBW-SHARES`.
- `API-SHARE-DELETE`: DELETE /api/shares/{id} — removes one of my share links (Remove; Stop for a ref link), a snapshot's rows with it; another account's share is a 404. Stop on a ref link also closes the database handle the link holds (its own, kept in the session registry under the share id, apart from the sharer's tabs) and drops its cached result; the link is a 404 from the next open, and sharing the query again makes a new token (US-P4.3.3). From `SCR-DBW-SHARES`. Deleting a user (`API-USER-DELETE`) deletes their shares too.
- `SCR-DBW-SHARES`: My shares (`/shares`, `web/src/screens/MyShares.tsx`), the list of my share links with their expiry (marked under 3 days left), Renew and Remove / Stop; calls `API-SHARE-LIST`, `API-SHARE-RENEW`, `API-SHARE-DELETE`.
- `SCR-DBW-SHARE`: the share page (`/share/<token>`, `web/src/screens/Share.tsx`), a standalone page with the rows as a grid or JSON (a json link: a grid only for an array of flat objects, and a note that its sharer may have edited it); calls `API-SHARE-OPEN`. The Go server answers it (`internal/web/spa.go`) with `Referrer-Policy: no-referrer`, a 404 when the token opens nothing, and a redirect to `/login.html#next=…` for a private link signed out (US-P4.2.2).

## IDs in use: ClickHouse history (spec P2)

- `API-DB-CH-QUERYLOG`: POST /api/db/ch/query-log — a ClickHouse database's History (view `history`: system.query_log query by query, `is_initial_query = 1`, no QueryStart, the latest 500) and Top queries (view `top`: grouped by normalized_query_hash, ranked by `sort` time, memory, errors or count). `hours` 24 by default, 168 at most; `errors` only the failed; only the connection's own ClickHouse user's; `mine` only the account's own (log_comment `melaio:<user id>`, set on each ClickHouse statement of `API-DB-EXEC`). Monitor grant. From the monitor tab of `SCR-DBW-DB`.
- `API-DB-CH-MONITOR` (view `queries`) and `API-DB-CH-KILL` reach only the connection's own ClickHouse user's queries (US-P2.2.1).
- A read-only profile on ClickHouse runs each `API-DB-EXEC` statement with `readonly=1`: the server refuses writes itself (US-P2.1.1).

## IDs in use: per-table transforms (spec P5, FR-P5.2)

- `API-DB-TRANSFORM-LIST`: GET /api/db/transforms?connection=<id> — a connection's transforms (admin only).
- `API-DB-TRANSFORM-SAVE`: POST /api/db/transforms — a table's CEL computed columns and filter; version up on each save (admin only).
- `API-DB-TRANSFORM-DELETE`: DELETE /api/db/transforms/{id} (admin only).
- `SCR-DBW-ADMIN-TRANSFORMS`: the Transforms tab of Administration (`/admin/transforms`, `web/src/screens/DatabaseAdmin/TransformsPanel.tsx`); calls the three above and says a transform is not a security layer (US-P5.3.4).

## IDs in use: system schemas (spec P6, FR-P6.2)

- `API-CONN-SAVE` (POST /api/connections, PUT /api/connections/{id}; admin only) takes `showSystem`: the connection's tree shows the server's system schemas to everyone who uses it. Off when not sent, on PUT too; kept only for PostgreSQL, MySQL and ClickHouse (column `connection.show_system`). `API-CONN-LIST` gives it back to an admin.
- `SCR-DBW-ADMIN-CONNECTIONS`: the Connections tab of Administration (`web/src/screens/DatabaseAdmin/ConnectionsPanel.tsx`); its form (`ConnEditor` in `web/src/screens/Database.tsx`) has the "Show system schemas" switch. Calls `API-CONN-LIST`, `API-CONN-SAVE`, `API-CONN-DELETE`, `API-ROLE-LIST`.

- `API-DB-TREE` (POST /api/db/tree; browse grant) on such a connection also lists the server's own schemas, last, each with `system: true`: PostgreSQL's information_schema and `pg_*` (never `pg_toast*`, `pg_temp_*`, `pg_toast_temp_*`), MySQL's information_schema, mysql, performance_schema, sys and ClickHouse's INFORMATION_SCHEMA, information_schema, system, for MySQL and ClickHouse only the databases the account is granted. `SCR-DBW-DB` shows them muted, labelled "system" and read only: no writes in their menus, grid or Structure page (US-P6.2.2).

## IDs in use: S3 download

- `API-DB-S3-DOWNLOAD`: POST /api/db/s3/download — `{connection, bucket, keys}`: one object as it is; several keys, or a prefix ending in `/`, as a zip that keeps the folders. Streamed from the bucket, nothing kept on the server; `X-Download-Total` and `X-Download-Files` give the bytes and the count. Browse grant, as for a GET link of `API-DB-S3-PRESIGN`. A failure midway aborts the connection and its audit row is an error. From the S3 tab of `SCR-DBW-DB` (`web/src/screens/S3.tsx`).

## IDs in use: connection colors

- `API-CONN-COLOR`: PUT /api/connections/{id}/color — `{color: "#rrggbb"}` sets the account's own color for a connection it may use (an admin: any; anyone else: one a role grants, else 404); `""` removes it. Other accounts keep theirs; deleting the account or the connection removes it (table `connection_color`). `API-CONN-LIST` gives it to that account as `color`. From `SCR-DBW-DB`: a connection's menu › Color; its tree row shows a dot and its tabs a tint and bar in that color.
