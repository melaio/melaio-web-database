# Báo cáo US-P4.2.1 — Share các row đã chọn dạng snapshot

## Đã làm

- `internal/store/migrations/0012_db_share.sql`: bảng `db_share` (token chỉ lưu hash, `body` JSON, cascade theo user và connection, `opened_at` cho US-P4.2.3).
- `internal/store/share.go`: `CreateShare`, `ShareByToken`, `TouchShare`.
- `internal/api/share.go`: `API-SHARE-CREATE` (POST /api/shares) gọi guard `authorizeShareCreate` của US-P4.1.1 trước, chỉ nhận driver SQL, trần `shareSnapshotRows = 1000`, thay giá trị cột che bằng `••••••` ở server; `API-SHARE-OPEN` (GET /api/shares/{token}) gọi `authorizeShareOpen` mỗi lượt mở, link riêng tư cần session.
- Web: nút **Share** trong thanh chọn row của grid kết quả (chỉ khi `canShare`), menu Snapshot riêng tư / công khai, link được copy. Trang `SCR-DBW-SHARE` (`/share/<token>`) chuyển Grid ↔ JSON.
- Snapshot do trình duyệt gửi lên (các row đang hiện trên grid); server không chạy lại query.

## File ngoài touches

- `web/src/screens/Share.tsx` — trang share Grid/JSON (AC1, AC2, AC3).
- `web/src/lib/share.ts` — `snapshotOf`, `snapshotJSON`, `shareURL` dùng chung cho grid, trang share và test (AC1, AC2, AC3).
- `web/src/lib/ipc.ts`, `web/src/lib/wails-http.ts` — binding `shareAccess`, `shareCreate`, `shareOpen` tới HTTP API (AC1).
- `web/src/lib/route.ts`, `web/src/store/shell.ts`, `web/src/DatabaseApp.tsx` — địa chỉ `/share/<token>` và view `share` (AC1, AC2).
- `web/scripts/test-share.mjs` — thêm kiểm tra AC1, AC2, AC3 phía web vào script `test:share` sẵn có.
- `AGENTS.md` — ghi ID mới `API-SHARE-CREATE`, `API-SHARE-OPEN`, `SCR-DBW-SHARE`.
- Trong `internal/api` (đã thuộc touches) có sửa thêm helper test: `newEnvAt` (api_test.go), `newConnEnvAt` (connections_test.go), `newShareFixtureAt` (share_test.go) để mô phỏng restart (AC5).
- Migration `internal/store/migrations/0012_db_share.sql` nằm trong `internal/store` (thuộc touches) nhưng là thay đổi schema: AC5 cần lưu bền.

## Quick gate

| Lệnh | Kết quả |
|---|---|
| `go build ./internal/api ./internal/store` | pass (exit 0) |
| `go vet ./internal/api ./internal/store` | pass (exit 0, không có output) |
| `cd web && pnpm exec tsc --noEmit` | pass (exit 0) |

Quick gate không chứng minh AC nào: mọi AC được chứng minh bằng test trong `## Verify`.

## Bằng chứng theo AC

- **AC1** `TestShareSnapshotRows`: tạo snapshot 3 row (thứ tự 3,1,2), account khác mở link → đúng 3 row đó, cột `id,email,plan` đúng thứ tự. `test:share`: `snapshotOf` giữ thứ tự row trên màn hình và thứ tự cột.
- **AC2** `test:share`: `snapshotJSON` cho mảng 3 object, key là tên cột; trang `SCR-DBW-SHARE` có nút Grid / JSON (`Seg`).
- **AC3** `TestShareSnapshotMasksBlurred`: cột `email` bị che → API trả `••••••`, body API và `db_share.body` không chứa giá trị gốc dù trình duyệt có gửi. `test:share`: giá trị cột che không có trong body gửi đi.
- **AC4** `TestShareSnapshotRowCap`: 1001 row → 400, `max: 1000` và thông báo nêu 1000; đúng 1000 row → 201.
- **AC5** `TestShareSnapshotSurvivesRestart`: đóng store, mở server mới trên cùng data dir → link mở ra snapshot y nguyên.

## Verify

- `go test ./internal/api -run 'TestShareSnapshot'` — US-P4.2.1/AC1, US-P4.2.1/AC3, US-P4.2.1/AC4, US-P4.2.1/AC5
- `npm --prefix web run test:share` — US-P4.2.1/AC1, US-P4.2.1/AC2, US-P4.2.1/AC3

## Verify results

Run by Melaio, not by a model, on 2026-12-14 13:51: a batch of 3 built stories (US-P4.1.1, US-P4.2.1, US-P4.2.2), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC1** ticked by Verify — [V3](#v3) `npm --prefix web run test:share` pass · exit 0 · 439ms; [V4](#v4) `go test ./internal/api -run 'TestShareSnapshot'` pass · exit 0 · 3.5s
- **AC2** ticked by Verify — [V3](#v3) `npm --prefix web run test:share` pass · exit 0 · 439ms
- **AC3** ticked by Verify — [V3](#v3) `npm --prefix web run test:share` pass · exit 0 · 439ms; [V4](#v4) `go test ./internal/api -run 'TestShareSnapshot'` pass · exit 0 · 3.5s
- **AC4** ticked by Verify — [V4](#v4) `go test ./internal/api -run 'TestShareSnapshot'` pass · exit 0 · 3.5s
- **AC5** ticked by Verify — [V4](#v4) `go test ./internal/api -run 'TestShareSnapshot'` pass · exit 0 · 3.5s

### V3

`npm --prefix web run test:share` — pass · exit 0 · 439ms · proves US-P4.2.1/AC1, US-P4.2.1/AC2, US-P4.2.1/AC3 · also named by US-P4.1.1, US-P4.2.2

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
all checks passed
```

### V4

`go test ./internal/api -run 'TestShareSnapshot'` — pass · exit 0 · 3.5s · proves US-P4.2.1/AC1, US-P4.2.1/AC3, US-P4.2.1/AC4, US-P4.2.1/AC5

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.743s
```
