# Report US-P5.2.1 — Admin tạo cột tính toán bằng CEL cho một bảng

## Thay đổi

- Code của story đã có sẵn trong working tree và được giữ nguyên: migration `internal/store/migrations/0011_db_transform.sql` (bảng `db_transform`, unique theo `conn_id, schema_name, table_name`), `internal/store/transforms.go` (`SaveTransform` tạo version 1 rồi tăng 1 mỗi lần lưu), package `internal/transform` và `internal/api/transforms.go` (route API-DB-TRANSFORM-LIST/SAVE/DELETE, `web.AccessAdmin`, trong `internal/api/api.go`).
- Code đó không build được vì `internal/transform` import `cel.dev/cel-go` nhưng go.mod chưa có module này. Đã chạy `go get cel.dev/cel-go@v0.32.0` rồi `go mod tidy`.
- `internal/transform/transform.go`: `Validate` trước đây chỉ parse. Giờ hàm `check()` parse, gom các identifier trong AST, khai báo từng tên là `dyn` rồi chạy `Env.Check`. Nhờ vậy lỗi kiểu (`1 + "x"`, `"VAT " - amount`) bị trả 400 kèm `<input>:dòng:cột`. Biểu thức hợp lệ trên cột bất kỳ vẫn qua. Việc kiểm tra cột có thật trong kết quả hay không vẫn do `Prepare`/`Apply` làm lúc chạy.
- Test:
  - `TestValidate` thêm ca lỗi kiểu và ca hợp lệ dùng `row[...]` và macro.
  - `TestTransforms` (API) thêm ca 400 lỗi kiểu, query trước và sau DELETE, và đúng ví dụ của story `orders.total_vat = amount * 1.1` (v1 rồi v2).
  - Sửa gofmt một dòng có sẵn trong `transform_test.go`.
- Không đụng: kiểm tra filter phải trả bool (US-P5.2.2/AC2), và phần áp transform vào exec/export/audit (US-P5.3.x) đã có sẵn trong working tree.

## Outside touches

- `go.mod`: thêm `cel.dev/cel-go v0.32.0` (và `cel.dev/expr`, `antlr4-go` gián tiếp), vì thiếu nó thì `internal/transform` không build. `go mod tidy` còn chuyển goja và `franz-go/pkg/kmsg` sang require trực tiếp, vì code đã import chúng.
- `go.sum`: checksum của các module trên.

## Quick gate

Chạy trên một bản copy của repo ở `/tmp` đã áp đúng các edit này, vì edit chỉ được ghi xuống repo sau khi trả lời xong. go.mod/go.sum đã sửa trực tiếp trong repo.

- `go get cel.dev/cel-go@v0.32.0 && go mod tidy`: ok.
- `go build ./...` (repo, sau khi sửa go.mod): ok.
- `go build ./internal/transform ./internal/store ./internal/api`: ok.
- `go vet ./internal/transform ./internal/store ./internal/api`: ok (có biên dịch test).
- `gofmt -l internal/transform internal/store/transforms*.go internal/api/transforms*.go`: không file nào lệch format.
- `go mod verify`: `all modules verified`.

## Bằng chứng

- **AC1** `TestTransforms` (store): lưu lần đầu được version 1, lưu lại được version 2 với cùng id. `TestTransforms` (API): `orders.total_vat = amount * 1.1` qua API-DB-TRANSFORM-SAVE được 200 với `version` 1, rồi 2.
- **AC2** `TestValidate`: `amount *` báo `:1:`, `1 + "x"` báo `:1:3: found no matching overload`. `TestTransforms` (API): các ca này trả 400 kèm `:1:` / `:1:3:`. Sau đó list vẫn là version 2, filter `id > 2`, tức là không lưu gì.
- **AC3** `TestTransforms` (API): member gọi POST, GET và DELETE `/api/db/transforms` đều nhận 403.
- **AC4** `TestTransforms` (API): list có `version`. Trước DELETE, `SELECT id, name FROM widget` có `transform` và 3 cột. Sau DELETE, list rỗng và query đó không còn `transform`, còn 2 cột.

## Verify

- `go test ./internal/store -run '^TestTransforms$' -count=1` — US-P5.2.1/AC1
- `go test ./internal/transform -run '^TestValidate$' -count=1` — US-P5.2.1/AC2
- `go test ./internal/api -run '^TestTransforms$' -count=1` — US-P5.2.1/AC1, US-P5.2.1/AC2, US-P5.2.1/AC3, US-P5.2.1/AC4

## Verify results

Run by Melaio, not by a model, on 2026-12-14 13:42: a batch of 3 built stories (US-P5.1.1, US-P5.2.1, US-P5.2.2), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC1** ticked by Verify — [V4](#v4) `go test ./internal/store -run '^TestTransforms$' -count=1` pass · exit 0 · 2s; [V6](#v6) `go test ./internal/api -run '^TestTransforms$' -count=1` pass · exit 0 · 6.7s
- **AC2** ticked by Verify — [V5](#v5) `go test ./internal/transform -run '^TestValidate$' -count=1` pass · exit 0 · 3.5s; [V6](#v6) `go test ./internal/api -run '^TestTransforms$' -count=1` pass · exit 0 · 6.7s
- **AC3** ticked by Verify — [V6](#v6) `go test ./internal/api -run '^TestTransforms$' -count=1` pass · exit 0 · 6.7s
- **AC4** ticked by Verify — [V6](#v6) `go test ./internal/api -run '^TestTransforms$' -count=1` pass · exit 0 · 6.7s

### V4

`go test ./internal/store -run '^TestTransforms$' -count=1` — pass · exit 0 · 2s · proves US-P5.2.1/AC1

```text
ok  	github.com/melaio/melaio-web-db/internal/store	0.499s
```

### V5

`go test ./internal/transform -run '^TestValidate$' -count=1` — pass · exit 0 · 3.5s · proves US-P5.2.1/AC2

```text
ok  	github.com/melaio/melaio-web-db/internal/transform	0.507s
```

### V6

`go test ./internal/api -run '^TestTransforms$' -count=1` — pass · exit 0 · 6.7s · proves US-P5.2.1/AC1, US-P5.2.1/AC2, US-P5.2.1/AC3, US-P5.2.1/AC4

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.694s
```
