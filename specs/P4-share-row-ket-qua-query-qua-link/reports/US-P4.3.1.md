# Báo cáo US-P4.3.1 — Tạo share ref chạy live với SQL đã khóa

## Đã làm

- `internal/api/share.go`: `API-SHARE-CREATE` nhận `kind: "ref"` (`shareCreateRef`). Thứ tự kiểm tra: chưa `confirmed` → 400 `reason: confirm` kèm `warning` (AC1); guard share của US-P4.1.1; SQL phải là một câu chỉ đọc, không có `:tham số` → nếu không thì 400 `reason: read_only` / `sql` (AC3); quyền của người share phải cho một profile read-only (`authz.Choose` với `query`) → nếu không thì 400 `reason: no_read_only_profile` kèm lý do (AC2). Ref lưu `{sql, hash (sha256), database, masked}` trong `db_share.body`, không lưu row; không đổi schema.
- `API-SHARE-OPEN` với link ref (`shareRunRef`): đọc SQL đã lưu, chỉ chạy khi khớp hash, chạy bằng profile read-only của người share (`dbc.RunBound`, trần `shareSnapshotRows`). Query string và body của request bị bỏ qua; response không có SQL (AC4). Cột đã che vẫn là `••••••`.
- Web: menu Share có "Live ref — private/public link" (không cần chọn row); hộp xác nhận hiện `REF_WARNING` trước khi tạo (`shareRef` trong `web/src/lib/share.ts`); lỗi server (AC2, AC3) hiện qua `fail`. Trang share ghi "live ref" và không có ô nhập nào.
- Phần kiểm lại quyền ở mỗi lượt mở, cache, trần row có ghi chú, rate-limit và audit IP thuộc US-P4.3.2; Stop/đóng connection thuộc US-P4.3.3.

## File ngoài touches

- `internal/api/share.go` — toàn bộ code tạo và chạy ref nằm cạnh `API-SHARE-CREATE` / `API-SHARE-OPEN` (AC1–AC4); `internal/api/db.go` không cần sửa.
- `internal/api/share_ref_test.go` — test Go cho AC1–AC4.
- `web/src/lib/share.ts` — `REF_WARNING`, `shareRef`, kiểu `RefCreateReq`, mục ref trong `shareMenuItems` (AC1).
- `web/src/screens/Share.tsx` — ghi "live ref" trên trang ref (AC4: trang không có ô sửa SQL/tham số).
- `web/scripts/test-share.mjs` — kiểm AC1, AC4 phía web. Kèm sửa một lỗi có sẵn: biến `opened` khai báo hai lần (phần US-P4.2.3) làm script báo `SyntaxError` và không chạy được; chỉ đổi tên thành `openedRow`.
- `AGENTS.md` — mô tả lại `API-SHARE-CREATE` và `API-SHARE-OPEN` cho link ref, như AGENTS.md yêu cầu khi sửa một endpoint.

## Quick gate

Verify vòng 1 hỏng vì `refConn` (trong `share_ref_test.go`) tạo file SQLite trong `t.TempDir()` riêng, ngoài `SQLITE_ROOT`, nên server trả 400 khi tạo connection. Đã sửa: file nằm dưới `cfg.SQLiteRoot`, giống `createShareConn`. Gate chạy lại sau khi sửa:

| Lệnh | Kết quả |
|---|---|
| `go build ./internal/api` | pass (exit 0) |
| `go vet ./internal/api` | pass (exit 0, không có output; chạy qua `-overlay` với đúng bản `share_ref_test.go` đã sửa) |
| `cd web && pnpm exec tsc --noEmit` | pass (exit 0) |
| `node --check web/scripts/test-share.mjs` | pass (exit 0; trước khi sửa: `SyntaxError: Identifier 'opened' has already been declared`) |

Quick gate không chứng minh AC nào: mọi AC được chứng minh bằng test trong `## Verify`.

## Bằng chứng theo AC

- **AC1** `TestShareRefConfirm`: chưa `confirmed` → 400 `confirm`, cảnh báo có "Anyone with this link … your permissions", không có ref nào được tạo; xác nhận xong → 201 `kind: ref`. `test:share`: menu có hai mục live ref; nói không với cảnh báo thì không gọi API, nói có thì gửi `kind: ref, confirmed: true`.
- **AC2** `TestShareRefNeedsReadOnlyProfile`: connection chỉ có profile ghi, và connection có profile read-only nhưng người share chỉ được cấp profile ghi → 400 `no_read_only_profile`, message nêu "read-only profile", không tạo ref; có profile read-only → 201.
- **AC3** `TestShareRefRefusesWrites`: INSERT, UPDATE, DELETE, CREATE, ALTER, DROP và `SELECT …; UPDATE …` → 400 `read_only`, không tạo ref.
- **AC4** `TestShareRefRunsLockedSQL`: mở link kèm `?sql=DELETE…` và body chứa SQL khác → vẫn trả đúng row của SQL đã lưu, response không có `sql`, audit chỉ có SQL đã lưu; thêm row thì lượt mở sau thấy (live); sửa SQL trong DB mà không khớp hash → 500, không chạy. `test:share`: `Share.tsx` không có input/textarea/editor; mở trang chỉ gửi `GET /api/shares/<token>`, không body.

## Verify

- `go test ./internal/api -run 'TestShareRef'` — US-P4.3.1/AC1, US-P4.3.1/AC2, US-P4.3.1/AC3, US-P4.3.1/AC4
- `npm --prefix web run test:share` — US-P4.3.1/AC1, US-P4.3.1/AC4

## Verify results

Run by Melaio, not by a model, on 2026-12-14 14:22: a batch of 3 built stories (US-P4.3.1, US-P4.3.2, US-P4.3.3), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC1** ticked by Verify — [V1](#v1) `go test ./internal/api -run 'TestShareRef'` pass · exit 0 · 8.5s; [V2](#v2) `npm --prefix web run test:share` pass · exit 0 · 437ms
- **AC2** ticked by Verify — [V1](#v1) `go test ./internal/api -run 'TestShareRef'` pass · exit 0 · 8.5s
- **AC3** ticked by Verify — [V1](#v1) `go test ./internal/api -run 'TestShareRef'` pass · exit 0 · 8.5s
- **AC4** ticked by Verify — [V1](#v1) `go test ./internal/api -run 'TestShareRef'` pass · exit 0 · 8.5s; [V2](#v2) `npm --prefix web run test:share` pass · exit 0 · 437ms

### V1

`go test ./internal/api -run 'TestShareRef'` — pass · exit 0 · 8.5s · proves US-P4.3.1/AC1, US-P4.3.1/AC2, US-P4.3.1/AC3, US-P4.3.1/AC4

```text
ok  	github.com/melaio/melaio-web-db/internal/api	1.043s
```

### V2

`npm --prefix web run test:share` — pass · exit 0 · 437ms · proves US-P4.3.1/AC1, US-P4.3.1/AC4 · also named by US-P4.3.2

```text
> melaio-db-web@1.0.52 test:share
> node scripts/test-share.mjs

ok   switch off: no Share button, even with share_public
ok   switch off: no Share button with share
ok   permissions not loaded yet: no Share button
ok   switch on, share_public: Share button
ok   share_public: a public link
ok   share: a private link
ok   share without share_public: no public link
ok   no share function: no Share button
ok   snapshot: the columns in the grid's order
ok   snapshot: exactly the 3 picked rows, in the order on screen
ok   snapshot: nothing blurred, nothing masked
ok   JSON view: 3 objects keyed by the column names
ok   JSON view: each object holds its row's values
ok   blurred column: its values are not in the snapshot sent
ok   blurred column: •••••• in its place, named in masked
ok   JSON view: •••••• for a blurred column
ok   link: the token in the path, no query string
ok   share without share_public: the public link is disabled
ok   share without share_public: its tooltip says why
ok   share_public: the public link can be picked
ok   the menu makes a private, then a public link
ok   login address: the share path after #
ok   login.html: where it goes after sign-in
ok   login.html: back to the share link after sign-in
ok   login.html: an address off this server is refused
ok   login.html: ?next= still works
ok   public link signed out: the rows, no login page
ok   private link signed out: the login page, then back to the link
ok   My shares: kind, visibility and connection name
ok   My shares: a link never opened says Never
ok   My shares: a public link, when it was last opened
ok   My shares: Remove for a snapshot, Stop for a ref
ok   My shares: the connection id when it has no name
ok   My shares: the list from the server
ok   My shares: GET /api/shares, then DELETE /api/shares/<id>
ok   Share menu: a private and a public live ref link
ok   no row picked: no snapshot, a live ref still
ok   share without share_public: the public ref is disabled
ok   the menu makes snapshots, then live refs
ok   ref warning: whoever has the link runs the query with your permissions
ok   ref: no to the warning, nothing is created
ok   ref: the confirm shows the warning
ok   ref: yes to the warning, created with the query
ok   ref page: no box to edit the SQL or its parameters
ok   ref page: opening sends the token only — no SQL, no parameters
ok   ref page: shows when its data was fetched, no cut note under the cap
ok   ref page: rows cut at the cap say so
ok   snapshot page: no ref note
ok   the share page shows the ref note
all checks passed
```
