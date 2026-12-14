# Báo cáo US-P4.2.3 — Quản lý và xóa share của tôi

## Đã làm

- `internal/store/share.go`: `SharesByOwner` (share của một người, mới nhất trước, kèm tên connection) và `DeleteShare` (chỉ xóa share của đúng người tạo; không phải của mình thì `ErrNotFound`).
- `internal/api/share.go`, `api.go`: `API-SHARE-LIST` (GET /api/shares) trả kiểu, mức xem, connection, số row, thời điểm tạo, `openedAt` (0 = chưa mở), không có token/link. `API-SHARE-DELETE` (DELETE /api/shares/{id}) xóa share kèm row snapshot, ghi audit, không cần quyền `share` (người share luôn dừng được link); share của người khác trả 404.
- AC4: cascade `owner_id … ON DELETE CASCADE` đã có từ migration 0012 (US-P4.2.1), không đổi schema; chỉ thêm test và sửa comment của `DeleteUser`.
- Web: màn `SCR-DBW-SHARES` (`/shares`, `web/src/screens/MyShares.tsx`) và tab **My shares** trên thanh điều hướng; mỗi dòng có Kind, Visibility, Connection, Rows, Created, Last opened, nút **Remove** (link ref hiện **Stop**; phần đóng connection của Stop thuộc US-P4.3.3), có hộp xác nhận.

## File ngoài touches

- `web/src/lib/share.ts` — kiểu `MyShare` và `myShareRow` (định dạng một dòng của danh sách) dùng chung cho màn và test (AC1).
- `web/src/lib/ipc.ts`, `web/src/lib/wails-http.ts` — binding `shareList`, `shareDelete` tới `API-SHARE-LIST`, `API-SHARE-DELETE` (AC1, AC2).
- `web/src/lib/route.ts`, `web/src/store/shell.ts`, `web/src/DatabaseApp.tsx` — địa chỉ `/shares` và view `shares` để mở danh sách (AC1).
- `web/src/layout/Frame.tsx` — tab **My shares** trên thanh điều hướng để mở danh sách (AC1).
- `web/scripts/test-share.mjs` — thêm kiểm tra AC1, AC2 phía web vào script `test:share` sẵn có.
- `AGENTS.md` — ghi ID mới `API-SHARE-LIST`, `API-SHARE-DELETE`, `SCR-DBW-SHARES`.

## Quick gate

| Lệnh | Kết quả |
|---|---|
| `go build ./internal/api ./internal/store` | pass (exit 0) |
| `go vet ./internal/api ./internal/store` | pass (exit 0, không có output) |
| `cd web && pnpm exec tsc --noEmit` | pass (exit 0) |

Quick gate không chứng minh AC nào: mọi AC được chứng minh bằng test trong `## Verify`.

## Bằng chứng theo AC

- **AC1** `TestShareMineList`: member có 2 share (riêng tư, công khai), admin có 1 → danh sách của member có đúng 2 share của member, mỗi dòng `kind: snapshot`, `visibility` private/public, `connectionName: staging`, `openedAt` = 0 khi chưa mở và > 0 sau khi link được mở, không có token; chưa đăng nhập → 401. `test:share`: `myShareRow` hiện Snapshot/Private/staging/Never, thời điểm mở, Remove hoặc Stop; danh sách gọi `GET /api/shares`.
- **AC2** `TestShareMineRemove`: tài khoản khác xóa → 404 và link vẫn mở được; chủ share xóa → 200, `db_share` không còn row đó, link trả cùng 404 và cùng body như token không tồn tại, danh sách rỗng, xóa lần hai → 404. `test:share`: Remove gọi `DELETE /api/shares/<id>`.
- **AC3** `TestShareMineShareAgain`: xóa rồi share lại cùng các row → id và token mới, token cũ 404, token mới 200 với đúng các row.
- **AC4** `TestShareMineOwnerDeleted`: admin xóa member qua `API-USER-DELETE` → không còn share nào của member, cả hai link 404; share của admin vẫn còn.

## Verify

- `go test ./internal/api -run 'TestShareMine'` — US-P4.2.3/AC1, US-P4.2.3/AC2, US-P4.2.3/AC3, US-P4.2.3/AC4
- `npm --prefix web run test:share` — US-P4.2.3/AC1, US-P4.2.3/AC2

## Verify results

Run by Melaio, not by a model, on 2026-12-14 14:13: a batch of 3 built stories (US-P4.2.3, US-P4.3.1, US-P4.3.2), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC1** ticked by Verify — [V1](#v1) `go test ./internal/api -run 'TestShareMine'` pass · exit 0 · 12.1s; [V2](#v2) `npm --prefix web run test:share` pass · exit 0 · 584ms
- **AC2** ticked by Verify — [V1](#v1) `go test ./internal/api -run 'TestShareMine'` pass · exit 0 · 12.1s; [V2](#v2) `npm --prefix web run test:share` pass · exit 0 · 584ms
- **AC3** ticked by Verify — [V1](#v1) `go test ./internal/api -run 'TestShareMine'` pass · exit 0 · 12.1s
- **AC4** ticked by Verify — [V1](#v1) `go test ./internal/api -run 'TestShareMine'` pass · exit 0 · 12.1s

### V1

`go test ./internal/api -run 'TestShareMine'` — pass · exit 0 · 12.1s · proves US-P4.2.3/AC1, US-P4.2.3/AC2, US-P4.2.3/AC3, US-P4.2.3/AC4

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.854s
```

### V2

`npm --prefix web run test:share` — pass · exit 0 · 584ms · proves US-P4.2.3/AC1, US-P4.2.3/AC2 · also named by US-P4.3.1, US-P4.3.2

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
