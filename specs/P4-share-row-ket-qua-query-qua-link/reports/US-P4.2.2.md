# Báo cáo US-P4.2.2 — Mở link riêng tư hoặc công khai

## Đã làm

- `internal/web` (`spa.go`, `server.go`): route trang `GET /share/{token}` (SCR-DBW-SHARE). Mọi câu trả lời có `Referrer-Policy: no-referrer` và `Cache-Control: no-store`. Token mở được thì trả `index.html` với 200; token không tồn tại, đã xóa hoặc share đã dừng thì trả cùng `index.html` với 404; link riêng tư chưa đăng nhập thì chuyển 302 tới `/login.html#next=%2Fshare%2F<token>` (token sau `#`, không trong query string). `SetShareCheck` để API trả lời giúp.
- `internal/api/share.go`: `sharePageStatus` (gắn ở `api.New`). `API-SHARE-OPEN` kiểm tra quyền share của người share trước rồi mới đòi đăng nhập, để link riêng tư đã dừng trả 404 chứ không trả 401.
- Web: `wails-http.ts` không tự chuyển sang login trên trang share; `ShareOpen` gặp 401 thì chuyển sang login rồi quay lại link. `login.html` đọc `next` từ cả `#`. `DatabaseApp.tsx` hiện trang share đứng riêng (không có thanh điều hướng app). `share.ts`: `shareMenuItems`, `publicShareBlocked`, `loginURL`; `Database.tsx` dùng `shareMenuItems`.

## File ngoài touches

- `AGENTS.md`: mô tả lại `SCR-DBW-SHARE` (trang đứng riêng, header, 404, chuyển login) và `API-SHARE-OPEN` (404 giống nhau). Cần thiết vì AGENTS.md yêu cầu cập nhật tài liệu của ID khi sửa một màn hình hoặc endpoint.

Các file còn lại đều nằm trong `internal/web`, `internal/api` và `web` (gồm `web/public/login.html`, `web/scripts/test-share.mjs`), đã thuộc touches.

## Quick gate

| Lệnh | Kết quả |
|---|---|
| `go build ./internal/web ./internal/api` | pass (exit 0) |
| `go vet ./internal/web ./internal/api` | pass (exit 0, không có output) |
| `cd web && pnpm exec tsc --noEmit` | pass (exit 0) |

Quick gate không chứng minh AC nào: mọi AC được chứng minh bằng test trong `## Verify`.

## Bằng chứng theo AC

- **AC1** `TestSharePagePrivateNeedsLogin`: link riêng tư chưa đăng nhập → 302 `/login.html#next=%2Fshare%2F<token>`, API 401; đăng nhập xong → trang 200 và API trả đúng các row. `test:share`: `login.html` quay lại `/share/<token>` từ `#next=`; runtime web trên trang share gặp 401 thì chuyển tới đúng địa chỉ login đó. `TestSharePage` (internal/web): chuyển hướng login, không có `?`.
- **AC2** `TestSharePagePublicNoLogin`: link công khai không có session → trang 200, API trả các row. `test:share`: trên trang share, khi chưa đăng nhập, runtime web không chuyển sang login và vẫn có row.
- **AC3** `TestSharePageNoReferrer`: trang trả `Referrer-Policy: no-referrer` cho link công khai, link riêng tư chưa đăng nhập và token sai; `path` của link là `/share/<token>`, không có `?`. `TestSharePage` (internal/web) kiểm tra cùng header.
- **AC4** `TestSharePageUnknownOrDeleted`: token sai, link đã dừng (tắt công tắc) và link đã xóa (cả công khai lẫn riêng tư) trả cùng 404 và cùng body, ở cả trang lẫn `API-SHARE-OPEN`.
- **AC5** `test:share`: chỉ có `share` → mục "Snapshot — public link" có `disabled: true`, tooltip nêu `share_public`; có `share_public` → bấm được. `menu.ts` đặt `disabled` và `title` lên nút.

## Verify

- `go test ./internal/api -run 'TestSharePage'` — US-P4.2.2/AC1, US-P4.2.2/AC2, US-P4.2.2/AC3, US-P4.2.2/AC4
- `go test ./internal/web -run 'TestSharePage'` — US-P4.2.2/AC1, US-P4.2.2/AC3, US-P4.2.2/AC4
- `npm --prefix web run test:share` — US-P4.2.2/AC1, US-P4.2.2/AC2, US-P4.2.2/AC5

## Verify results

Run by Melaio, not by a model, on 2026-12-14 13:51: a batch of 3 built stories (US-P4.1.1, US-P4.2.1, US-P4.2.2), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC1** ticked by Verify — [V3](#v3) `npm --prefix web run test:share` pass · exit 0 · 439ms; [V5](#v5) `go test ./internal/api -run 'TestSharePage'` pass · exit 0 · 4.1s; [V6](#v6) `go test ./internal/web -run 'TestSharePage'` pass · exit 0 · 1.1s
- **AC2** ticked by Verify — [V3](#v3) `npm --prefix web run test:share` pass · exit 0 · 439ms; [V5](#v5) `go test ./internal/api -run 'TestSharePage'` pass · exit 0 · 4.1s
- **AC5** ticked by Verify — [V3](#v3) `npm --prefix web run test:share` pass · exit 0 · 439ms
- **AC3** ticked by Verify — [V5](#v5) `go test ./internal/api -run 'TestSharePage'` pass · exit 0 · 4.1s; [V6](#v6) `go test ./internal/web -run 'TestSharePage'` pass · exit 0 · 1.1s
- **AC4** ticked by Verify — [V5](#v5) `go test ./internal/api -run 'TestSharePage'` pass · exit 0 · 4.1s; [V6](#v6) `go test ./internal/web -run 'TestSharePage'` pass · exit 0 · 1.1s

### V3

`npm --prefix web run test:share` — pass · exit 0 · 439ms · proves US-P4.2.2/AC1, US-P4.2.2/AC2, US-P4.2.2/AC5 · also named by US-P4.1.1, US-P4.2.1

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

### V5

`go test ./internal/api -run 'TestSharePage'` — pass · exit 0 · 4.1s · proves US-P4.2.2/AC1, US-P4.2.2/AC2, US-P4.2.2/AC3, US-P4.2.2/AC4

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.766s
```

### V6

`go test ./internal/web -run 'TestSharePage'` — pass · exit 0 · 1.1s · proves US-P4.2.2/AC1, US-P4.2.2/AC3, US-P4.2.2/AC4

```text
ok  	github.com/melaio/melaio-web-db/internal/web	0.439s
```
