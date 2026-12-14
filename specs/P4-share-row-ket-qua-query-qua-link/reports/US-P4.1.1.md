# Báo cáo US-P4.1.1 — Admin bật share bằng công tắc và quyền trong role

## Đã làm

- `internal/authz`: function `share`, `share_public` (`share_public` gồm cả link riêng tư); preset `admin` bỏ `share_public`; `CanShare` theo từng connection.
- `internal/store/share.go`: công tắc `share_enabled` trong bảng `settings`, mặc định tắt (không thêm migration).
- `internal/api/share.go`: guard `authorizeShareCreate` (403) và `authorizeShareOpen` (404, kiểm lại công tắc + quyền hiện tại của người share mỗi lượt mở); endpoint `API-SHARE-SETTINGS`; audit thay đổi công tắc và quyền share trong role.
- `API-PERM-ME` trả thêm `shareEnabled`.
- Web: ô **Share links** trên `SCR-DBW-ADMIN-ROLES`; `share`, `share_public` trong danh sách function; `canShare()` cho nút Share.

Theo lựa chọn của người dùng ("Làm guard dùng chung"): AC1 và AC4 được chứng minh qua guard bằng route test; US-P4.2.1/US-P4.2.2 gọi guard này nên sẽ chứng minh lại đầu-cuối.

## File ngoài touches

- `internal/api/api.go` — đăng ký route `API-SHARE-SETTINGS` (AC1, AC5).
- `internal/api/share.go` — guard dùng chung, endpoint công tắc và audit (AC1, AC2, AC4, AC5).
- `internal/api/share_test.go` — test AC1–AC5.
- `internal/api/roles_test.go` — preset admin không còn bằng mọi function (AC3).
- `web/src/lib/share.ts` — quy tắc hiện nút Share (AC1).
- `web/scripts/test-share.mjs`, `web/package.json` — script `test:share` để chứng minh AC1 phía web.
- `AGENTS.md` — ghi ID mới `API-SHARE-SETTINGS` như AGENTS.md yêu cầu với endpoint mới.

## Quick gate

| Lệnh | Kết quả |
|---|---|
| `go build ./internal/authz ./internal/store` | pass |
| `go build -modfile=$T/go.mod ./...` | pass |
| `go vet -modfile=$T/go.mod ./internal/authz ./internal/api ./internal/store` | pass (không có output) |
| `cd web && pnpm exec tsc --noEmit` | pass (exit 0) |

Ghi chú: với `go.mod` của repo, `go build ./...` lỗi ngoài story này. `internal/transform` (spec P5, chưa track) import `github.com/google/cel-go`, mà module này chưa có trong `go.mod`; bản `@latest` (v0.32.0) lại khai báo tên `cel.dev/cel-go`. Gate trên chạy với `$T/go.mod`, một bản sao tạm của `go.mod`/`go.sum` có thêm `github.com/google/cel-go v0.26.1`. `go.mod`/`go.sum` của repo không đổi. Test của `internal/api` trong `## Verify` cần P5 thêm dependency này trước.

## Bằng chứng theo AC

- **AC1** `TestShareSwitchOffDenies`: công tắc tắt → `API-PERM-ME` `shareEnabled=false`, tạo share 403; bật → 200; member không đổi được công tắc. `test:share`: `canShare` false khi công tắc tắt.
- **AC2** `TestSharePublicPerConnection` + `TestCanShare`: công khai trên staging 200, trên production 403.
- **AC3** `TestSharePresetsLackSharePublic` + `TestTemplates`: không preset nào (viewer, editor, admin) chứa `share_public`.
- **AC4** `TestShareLinksEndWhenRevoked`: tắt công tắc hoặc gỡ quyền → lượt mở kế tiếp 404.
- **AC5** `TestShareChangesAudited`: dòng audit `API-SHARE-SETTINGS`/`API-ROLE-SAVE`/`API-ROLE-DELETE` có email admin và thay đổi.

## Verify

- `go test ./internal/authz -run 'TestTemplates|TestCanShare'` — US-P4.1.1/AC2, US-P4.1.1/AC3
- `go test ./internal/api -run 'TestShareSwitchOffDenies|TestSharePublicPerConnection|TestSharePresetsLackSharePublic|TestShareLinksEndWhenRevoked|TestShareChangesAudited|TestRoleCRUDAndTemplates'` — US-P4.1.1/AC1, US-P4.1.1/AC2, US-P4.1.1/AC3, US-P4.1.1/AC4, US-P4.1.1/AC5
- `npm --prefix web run test:share` — US-P4.1.1/AC1

## Verify results

Run by Melaio, not by a model, on 2026-12-14 13:51: a batch of 3 built stories (US-P4.1.1, US-P4.2.1, US-P4.2.2), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC2** ticked by Verify — [V1](#v1) `go test ./internal/authz -run 'TestTemplates|TestCanShare'` pass · exit 0 · 3s; [V2](#v2) `go test ./internal/api -run 'TestShareSwitchOffDenies|TestSharePublicPerConnection|TestSharePresetsLackSharePublic|TestShareLinksEndWhenRevoked|TestShareChangesAudited|TestRoleCRUDAndTemplates'` pass · exit 0 · 5.1s
- **AC3** ticked by Verify — [V1](#v1) `go test ./internal/authz -run 'TestTemplates|TestCanShare'` pass · exit 0 · 3s; [V2](#v2) `go test ./internal/api -run 'TestShareSwitchOffDenies|TestSharePublicPerConnection|TestSharePresetsLackSharePublic|TestShareLinksEndWhenRevoked|TestShareChangesAudited|TestRoleCRUDAndTemplates'` pass · exit 0 · 5.1s
- **AC1** ticked by Verify — [V2](#v2) `go test ./internal/api -run 'TestShareSwitchOffDenies|TestSharePublicPerConnection|TestSharePresetsLackSharePublic|TestShareLinksEndWhenRevoked|TestShareChangesAudited|TestRoleCRUDAndTemplates'` pass · exit 0 · 5.1s; [V3](#v3) `npm --prefix web run test:share` pass · exit 0 · 439ms
- **AC4** ticked by Verify — [V2](#v2) `go test ./internal/api -run 'TestShareSwitchOffDenies|TestSharePublicPerConnection|TestSharePresetsLackSharePublic|TestShareLinksEndWhenRevoked|TestShareChangesAudited|TestRoleCRUDAndTemplates'` pass · exit 0 · 5.1s
- **AC5** ticked by Verify — [V2](#v2) `go test ./internal/api -run 'TestShareSwitchOffDenies|TestSharePublicPerConnection|TestSharePresetsLackSharePublic|TestShareLinksEndWhenRevoked|TestShareChangesAudited|TestRoleCRUDAndTemplates'` pass · exit 0 · 5.1s

### V1

`go test ./internal/authz -run 'TestTemplates|TestCanShare'` — pass · exit 0 · 3s · proves US-P4.1.1/AC2, US-P4.1.1/AC3

```text
ok  	github.com/melaio/melaio-web-db/internal/authz	0.530s
```

### V2

`go test ./internal/api -run 'TestShareSwitchOffDenies|TestSharePublicPerConnection|TestSharePresetsLackSharePublic|TestShareLinksEndWhenRevoked|TestShareChangesAudited|TestRoleCRUDAndTemplates'` — pass · exit 0 · 5.1s · proves US-P4.1.1/AC1, US-P4.1.1/AC2, US-P4.1.1/AC3, US-P4.1.1/AC4, US-P4.1.1/AC5

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.804s
```

### V3

`npm --prefix web run test:share` — pass · exit 0 · 439ms · proves US-P4.1.1/AC1 · also named by US-P4.2.1, US-P4.2.2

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
