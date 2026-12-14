# Báo cáo US-P4.3.2 — Mở link ref: kiểm quyền, cache và giới hạn

## Đã làm

- `internal/api/share.go` (`shareRunRef`, `runRef`, `refRuns`): theo thứ tự xử lý, mỗi lượt mở link ref:
  1. Tính một lượt cho IP người xem: tối đa `refOpensPerIP` = 120 lượt trong `refOpenWindow` = 1 phút (cửa sổ trượt, dùng lại `auth.LoginLimiter`). Quá giới hạn thì trả 429 kèm `Retry-After` cho tới hết cửa sổ (AC4). Mức 120 cao hơn 100 lượt/phút của AC2.
  2. Kiểm lại quyền hiện tại của người share (`refProfile`), luôn trước cache. Mất `query` thì trả 404 và không chạy query, kể cả khi cache còn hạn (AC1).
  3. Dùng kết quả cache 60 giây (`refCacheTTL`), theo share, hash SQL, profile và database. Các lượt mở cùng lúc chờ một lần chạy duy nhất. Response có `at` (lúc lấy dữ liệu) và `cached` (AC2).
  4. Trần row là `shareSnapshotRows` = 1000; response có `truncated` và `max` (AC3).
  5. Audit: lượt chạy thật ghi `-- share ref <id> by <email> (<user id>)` kèm SQL; IP người xem do router ghi sẵn. Lượt dùng cache ghi "the result fetched at …, no query run", không có SQL (AC5).
- Trang share hiện "Data fetched …" và ghi chú "Showing the first 1,000 rows only: the query returns more" (`refNote`).
- `TestShareRefRunsLockedSQL` (US-P4.3.1): trước khi kiểm row mới thêm vào, test cho đồng hồ qua `refCacheTTL`. Có cache rồi thì lượt mở thứ hai trong vòng 1 phút trả kết quả cũ, đúng theo AC2.
- Không đổi schema, không thêm dependency.

## File ngoài touches

- `web/src/lib/share.ts` — `refNote` và trường `max` trong `ShareOpened`: chữ trang hiện thời điểm lấy dữ liệu (AC2) và ghi chú đã cắt (AC3).
- `web/src/screens/Share.tsx` — hiện dòng ghi chú đó dưới thanh trên cùng (AC2, AC3).
- `web/scripts/test-share.mjs` — kiểm `refNote` và việc trang dùng nó (AC2, AC3).
- `AGENTS.md` — mô tả lại `API-SHARE-OPEN` (cache, trần, 429, audit), như AGENTS.md yêu cầu khi sửa một endpoint.

## Quick gate

| Lệnh | Kết quả |
|---|---|
| `go build ./internal/api && go vet ./internal/api` | pass (exit 0, không có output; vet biên dịch cả `share_ref_open_test.go`) |
| `cd web && pnpm exec tsc --noEmit` | pass (exit 0) |
| `node --check web/scripts/test-share.mjs` | lần đầu fail: `SyntaxError: Identifier 'when' has already been declared` (phần US-P4.3.2 khai báo lại `when`). Đã đổi tên thành `fetchedWhen`; bản đã sửa pass (exit 0) |

### Vòng 2 (sau Verify lần 1)

Verify lần 1 fail ở `go test ./internal/api -run 'TestShareRefOpen'`: cả 5 test dừng ở bước tạo connection với lỗi `… shop.db is outside SQLITE_ROOT`. Nguyên nhân: hàm tạo connection `refConn` (`internal/api/share_ref_test.go`) tạo file SQLite trong `t.TempDir()`, mà thư mục này nằm ngoài `SQLITE_ROOT` của môi trường test. Trên đĩa, `refConn` đã được sửa thành `filepath.Join(f.e.api.cfg.SQLiteRoot, name+".db")` (file sửa lúc 14:13:57, sau lượt Verify), nên vòng này không cần sửa code.

| Lệnh (chạy lại) | Kết quả |
|---|---|
| `go build ./internal/api && go vet ./internal/api` | pass (exit 0) |
| `node --check web/scripts/test-share.mjs` | pass (exit 0) |
| `go test ./internal/api -run 'TestShareRef' -v` (ngoài gate, chạy một lần để chắc lỗi đã hết) | 9/9 PASS: 5 `TestShareRefOpen*`, 4 test của US-P4.3.1 |

Chạy lại lần cuối, trước khi đặt `built`: `go build ./internal/api && go vet ./internal/api` pass (exit 0), `cd web && pnpm exec tsc --noEmit` pass (exit 0), `node --check web/scripts/test-share.mjs` pass (exit 0).

Quick gate không tự chứng minh AC nào: mọi AC được chứng minh bằng test trong `## Verify`.

## Bằng chứng theo AC

- **AC1** `TestShareRefOpenRechecksGrants`: mở một lần (1 query); gỡ `query` khỏi role (giữ `share_public`); mở lại sau 1 giây (cache còn hạn) và sau 2 phút đều lỗi, không có row; tổng số query xuống database vẫn là 1.
- **AC2** `TestShareRefOpenCache`: 100 lượt mở trong 59 giây (đã thêm một row sau lượt đầu) chỉ gửi 1 query. Mọi lượt có cùng `at` là lúc lấy dữ liệu, `cached` đúng từ lượt thứ hai. Qua 60 giây thì chạy query thứ 2, thấy row mới, `at` mới. `test:share`: trang hiện "Data fetched …".
- **AC3** `TestShareRefOpenCapsRows`: 1503 row → trả 1000, `truncated: true`, `max: 1000`; query 3 row → `truncated: false`. `test:share`: ghi chú "first 1,000 rows … returns more", trang dùng `refNote`.
- **AC4** `TestShareRefOpenRateLimit`: 120 lượt từ một IP đều 200, lượt 121 trả 429 với `Retry-After: 60`; còn 1 giây trước khi hết cửa sổ vẫn 429 (`Retry-After: 1`); IP khác vẫn 200; hết cửa sổ thì 200.
- **AC5** `TestShareRefOpenAudit`: hai lượt chạy thật từ 203.0.113.7 và 203.0.113.8 cho hai dòng audit có SQL, `share ref <id>`, `member@example.com` và đúng IP; lượt dùng cache không thêm dòng chạy nào.

## Verify

- `go test ./internal/api -run 'TestShareRefOpen'` — US-P4.3.2/AC1, US-P4.3.2/AC2, US-P4.3.2/AC3, US-P4.3.2/AC4, US-P4.3.2/AC5
- `npm --prefix web run test:share` — US-P4.3.2/AC2, US-P4.3.2/AC3

## Verify results

Run by Melaio, not by a model, on 2026-12-14 14:22: a batch of 3 built stories (US-P4.3.1, US-P4.3.2, US-P4.3.3), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC2** ticked by Verify — [V2](#v2) `npm --prefix web run test:share` pass · exit 0 · 437ms; [V3](#v3) `go test ./internal/api -run 'TestShareRefOpen'` pass · exit 0 · 4.6s
- **AC3** ticked by Verify — [V2](#v2) `npm --prefix web run test:share` pass · exit 0 · 437ms; [V3](#v3) `go test ./internal/api -run 'TestShareRefOpen'` pass · exit 0 · 4.6s
- **AC1** ticked by Verify — [V3](#v3) `go test ./internal/api -run 'TestShareRefOpen'` pass · exit 0 · 4.6s
- **AC4** ticked by Verify — [V3](#v3) `go test ./internal/api -run 'TestShareRefOpen'` pass · exit 0 · 4.6s
- **AC5** ticked by Verify — [V3](#v3) `go test ./internal/api -run 'TestShareRefOpen'` pass · exit 0 · 4.6s

### V2

`npm --prefix web run test:share` — pass · exit 0 · 437ms · proves US-P4.3.2/AC2, US-P4.3.2/AC3 · also named by US-P4.3.1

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

### V3

`go test ./internal/api -run 'TestShareRefOpen'` — pass · exit 0 · 4.6s · proves US-P4.3.2/AC1, US-P4.3.2/AC2, US-P4.3.2/AC3, US-P4.3.2/AC4, US-P4.3.2/AC5

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.802s
```
