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

## IDs in use: dashboards (spec P3, FR-P3.3)

- `API-DB-BOARD-LIST`: GET /api/db/boards — the dashboards the account owns or views.
- `API-DB-BOARD-SAVE`: POST /api/db/boards — create a dashboard, or change one of the account's own.
- `API-DB-BOARD-DELETE`: DELETE /api/db/boards/{id}
- `API-DB-BOARD-PEOPLE`: GET /api/db/boards/people — the accounts and roles a dashboard can be shared with.
- `API-DB-BOARD-RUN`: POST /api/db/boards/{id}/run — one tile, run for the viewer.
- `SCR-DBW-BOARDS`: the Dashboards screen of the web app (`/boards[/<id>]`, `web/src/screens/Boards.tsx`).

`API-DB-DASHBOARD` is the PostgreSQL monitor's dashboard, not these.

## IDs in use: sharing (spec P4)

- `API-SHARE-SETTINGS`: GET and PUT /api/share/settings — the server-wide share switch (admin), on `SCR-DBW-ADMIN-ROLES`. `API-PERM-ME` carries it as `shareEnabled`.
- `API-SHARE-CREATE`: POST /api/shares — a snapshot link of rows picked in a query result (US-P4.2.1), or with `kind: "ref"` a live ref link of the query (US-P4.3.1): `confirmed` must be true, the SQL one statement that only reads, the sharer's grants must give a read-only profile; the SQL is kept with its sha256. From `SCR-DBW-DB`.
- `API-SHARE-OPEN`: GET /api/shares/{token} — the rows a share link opens; a public link needs no session. An unknown, removed or stopped token is the same 404. A ref link runs its kept SQL (checked against its hash) on the sharer's read-only profile; the query string and body are ignored. Each ref open checks the sharer's grants again before anything else (no query once `query` is gone), reuses a result for 60 s (`at` = when fetched, `cached`), gives 1000 rows at most (`truncated`, `max`) and allows 120 ref opens a minute per IP, then 429 with `Retry-After`; the audit row of a run names the sharer and the share id (US-P4.3.2).
- `API-SHARE-LIST`: GET /api/shares — my share links: kind, visibility, connection, rows, created and last opened (no link: only the token's hash is kept), on `SCR-DBW-SHARES` (US-P4.2.3).
- `API-SHARE-DELETE`: DELETE /api/shares/{id} — removes one of my share links (Remove; Stop for a ref link), a snapshot's rows with it; another account's share is a 404. Stop on a ref link also closes the database handle the link holds (its own, kept in the session registry under the share id, apart from the sharer's tabs) and drops its cached result; the link is a 404 from the next open, and sharing the query again makes a new token (US-P4.3.3). From `SCR-DBW-SHARES`. Deleting a user (`API-USER-DELETE`) deletes their shares too.
- `SCR-DBW-SHARES`: My shares (`/shares`, `web/src/screens/MyShares.tsx`), the list of my share links with Remove / Stop; calls `API-SHARE-LIST`, `API-SHARE-DELETE`.
- `SCR-DBW-SHARE`: the share page (`/share/<token>`, `web/src/screens/Share.tsx`), a standalone page with the rows as a grid or JSON; calls `API-SHARE-OPEN`. The Go server answers it (`internal/web/spa.go`) with `Referrer-Policy: no-referrer`, a 404 when the token opens nothing, and a redirect to `/login.html#next=…` for a private link signed out (US-P4.2.2).

## IDs in use: ClickHouse history (spec P2)

- `API-DB-CH-QUERYLOG`: POST /api/db/ch/query-log — a ClickHouse database's History (view `history`: system.query_log query by query, `is_initial_query = 1`, no QueryStart, the latest 500) and Top queries (view `top`: grouped by normalized_query_hash, ranked by `sort` time, memory, errors or count). `hours` 24 by default, 168 at most; `errors` only the failed; only the connection's own ClickHouse user's; `mine` only the account's own (log_comment `melaio:<user id>`, set on each ClickHouse statement of `API-DB-EXEC`). Monitor grant. From the monitor tab of `SCR-DBW-DB`.
- `API-DB-CH-MONITOR` (view `queries`) and `API-DB-CH-KILL` reach only the connection's own ClickHouse user's queries (US-P2.2.1).
- A read-only profile on ClickHouse runs each `API-DB-EXEC` statement with `readonly=1`: the server refuses writes itself (US-P2.1.1).

## IDs in use: per-table transforms (spec P5, FR-P5.2)

- `API-DB-TRANSFORM-LIST`: GET /api/db/transforms?connection=<id> — a connection's transforms (admin only).
- `API-DB-TRANSFORM-SAVE`: POST /api/db/transforms — a table's CEL computed columns and filter; version up on each save (admin only).
- `API-DB-TRANSFORM-DELETE`: DELETE /api/db/transforms/{id} (admin only).
- `SCR-DBW-ADMIN-TRANSFORMS`: the Transforms tab of Administration (`/admin/transforms`, `web/src/screens/DatabaseAdmin/TransformsPanel.tsx`); calls the three above and says a transform is not a security layer (US-P5.3.4).

## IDs in use: connection colors

- `API-CONN-COLOR`: PUT /api/connections/{id}/color — `{color: "#rrggbb"}` sets the account's own color for a connection it may use (an admin: any; anyone else: one a role grants, else 404); `""` removes it. Other accounts keep theirs; deleting the account or the connection removes it (table `connection_color`). `API-CONN-LIST` gives it to that account as `color`. From `SCR-DBW-DB`: a connection's menu › Color; its tree row shows a dot and its tabs a tint and bar in that color.
