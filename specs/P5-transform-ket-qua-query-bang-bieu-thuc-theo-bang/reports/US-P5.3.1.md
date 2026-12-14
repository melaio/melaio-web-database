# Report US-P5.3.1 — Áp transform trong API-DB-EXEC

## Thay đổi

- Backend đã có sẵn trong working tree và được giữ nguyên:
  - `dbExec` (`internal/api/db.go:838`) gọi `applyTransforms` (`internal/api/transforms.go`) sau một lần `db.Exec`.
  - Mỗi kết quả mang `transform` gồm `id`, `schema`, `table`, `version`, `applied`, `skipped`, `total`, `kept`, `errors` và `error`.
  - Câu lệnh không đọc đúng một bảng (`dbc.SingleTable`: join, subquery, set operation, CTE…) không bị đụng tới.
  - `db.go` không phải sửa.
- Web:
  - `DBResult` có thêm `transform?: DBTransformNote`.
  - `transformLine()` (`web/src/lib/transform.ts`) dựng dòng ghi chú. `Database.tsx` hiện dòng này dưới bảng kết quả khi kết quả có `transform`.
  - UI viết tiếng Anh như phần còn lại của app: `Transform main.orders v2 applied · filtered 37/100 rows · 1 row failed: …`, hoặc `… not applied: <lý do>. The rows are the table's own.`. Chữ 'đã lọc X/Y' của AC2 hiện là `filtered X/Y rows`, với X là số row còn lại sau filter và Y là số row LIMIT trả về.
- Test:
  - `TestTransformExecLimit` (mới) cho AC2 và AC4.
  - `TestTransformExec` (có sẵn) đã phủ AC1 và AC3.
  - `web/scripts/test-transform.mjs` (mới) kiểm tra dòng ghi chú và wiring.

## Outside touches

- `internal/api/transforms_test.go`: thêm `TestTransformExecLimit`, test API cho AC2 và AC4.
- `web/src/lib/transform.ts` (mới): `transformLine()` là hàm thuần nên script node test được, không cần React.
- `web/src/lib/types.ts`: `DBResult.transform` và `DBTransformNote`, để web đọc được ghi chú server trả về.
- `web/scripts/test-transform.mjs` (mới): test dòng ghi chú cho AC1–AC4 và wiring trong `Database.tsx`.
- `web/package.json`: script `test:transform` để chạy test trên.

## Quick gate

Chạy trên một bản copy của repo ở `/tmp/p531` đã áp đúng các edit này, vì edit chỉ được ghi xuống repo sau khi trả lời xong. `web/node_modules` là symlink tới repo.

- `go build ./internal/api ./internal/transform ./internal/dbc`: ok.
- `go vet ./internal/api`: ok (có biên dịch test).
- `gofmt -l internal/api`: không báo file nào của story này. Lệnh chỉ báo bốn file đã lệch format từ trước (`boards_test.go`, `db.go`, `db_grant_test.go`, `db_ops.go`), story này không sửa chúng.
- `cd web && npx tsc --noEmit`: exit 0.
- `web/package.json` không có script lint.

## Bằng chứng

- **AC1** `TestTransformExec`: `SELECT id, name FROM widget` trả 3 cột, trong đó cột thứ ba `label` là cột tính toán, cùng note có `id` của transform, `version` 1 và `applied` true. `test-transform.mjs`: dòng ghi chú có `public.orders v2`.
- **AC2** `TestTransformExecLimit`: với filter `id > 2` và `limit` 4, kết quả chỉ có 2 row (id 3 và 4), `more` true, note có `total` 4 và `kept` 2. Row id 5 không được lấy thêm, tức là không có query thứ hai để bù LIMIT. `test-transform.mjs`: dòng ghi chú có `filtered 37/100`.
- **AC3** `TestTransformExec`: `SELECT id FROM main.widget` trả 5 row gốc, note có `applied` false và `skipped` nêu tên cột `name`. `test-transform.mjs`: dòng ghi chú có `not applied` kèm lý do.
- **AC4** `TestTransformExecLimit`: response của một join, một subquery và một query trên `sqlite_master` (không kể `ms`) giống hệt từng byte trước và sau khi lưu transform, và không có `transform`. `TestTransformExec`: join và `SELECT 1` không có `transform`. `test-transform.mjs`: kết quả không có note thì không có dòng ghi chú.

## Verify

- `go test ./internal/api -run '^(TestTransformExec|TestTransformExecLimit)$' -count=1` — US-P5.3.1/AC1, US-P5.3.1/AC2, US-P5.3.1/AC3, US-P5.3.1/AC4
- `cd web && npm run test:transform` — US-P5.3.1/AC1, US-P5.3.1/AC2, US-P5.3.1/AC3, US-P5.3.1/AC4

## Verify results

Run by Melaio, not by a model, on 2026-12-14 13:53: a batch of 3 built stories (US-P5.3.1, US-P5.3.2, US-P5.3.3), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC1** ticked by Verify — [V1](#v1) `go test ./internal/api -run '^(TestTransformExec|TestTransformExecLimit)$' -count=1` pass · exit 0 · 7.3s; [V2](#v2) `cd web && npm run test:transform` pass · exit 0 · 431ms
- **AC2** ticked by Verify — [V1](#v1) `go test ./internal/api -run '^(TestTransformExec|TestTransformExecLimit)$' -count=1` pass · exit 0 · 7.3s; [V2](#v2) `cd web && npm run test:transform` pass · exit 0 · 431ms
- **AC3** ticked by Verify — [V1](#v1) `go test ./internal/api -run '^(TestTransformExec|TestTransformExecLimit)$' -count=1` pass · exit 0 · 7.3s; [V2](#v2) `cd web && npm run test:transform` pass · exit 0 · 431ms
- **AC4** ticked by Verify — [V1](#v1) `go test ./internal/api -run '^(TestTransformExec|TestTransformExecLimit)$' -count=1` pass · exit 0 · 7.3s; [V2](#v2) `cd web && npm run test:transform` pass · exit 0 · 431ms

### V1

`go test ./internal/api -run '^(TestTransformExec|TestTransformExecLimit)$' -count=1` — pass · exit 0 · 7.3s · proves US-P5.3.1/AC1, US-P5.3.1/AC2, US-P5.3.1/AC3, US-P5.3.1/AC4

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.731s
```

### V2

`cd web && npm run test:transform` — pass · exit 0 · 431ms · proves US-P5.3.1/AC1, US-P5.3.1/AC2, US-P5.3.1/AC3, US-P5.3.1/AC4

```text
> melaio-db-web@1.0.52 test:transform
> node scripts/test-transform.mjs

ok   AC1 the transform's table and version: Transform public.orders v2 applied
ok   AC2 the filter left rows out: Transform public.orders v2 applied · filtered 37/100 rows
ok   rows an expression failed on: Transform public.orders v2 applied · filtered 2/3 rows · 1 row failed: filter: no such key: amount
ok   AC3 not applied, and why: Transform public.orders v2 not applied: computed column "total_vat": undeclared reference to 'amount'. The rows are the table's own.
ok   AC4 no transform: no line
ok   Database.tsx shows the line under the result a transform shaped, and only then
ok   DBResult carries the server's transform note
all passed
```
