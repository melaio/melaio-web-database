# Report US-P5.3.2 — Export áp cùng transform

## Thay đổi

- Code export đã có trong working tree và được giữ nguyên:
  - `dbExport` (`internal/api/db_ops.go:309`) lấy transform của bảng qua `exportShape` (`internal/api/transforms.go:246`): đó là bảng được export, hoặc bảng duy nhất mà query đọc (`dbc.SingleTable`). Response có `transform`, và audit ghi `-- transforms: <id> vN`.
  - `sqlExport` (`internal/dbc/export.go:169`) dùng `RowShaper`: `Head` thêm cột tính toán, `Row` bỏ các row bị filter loại.
  - Khi `Shape` là nil thì đường chạy giữ nguyên như trước P5.
- Test mới: `TestTransformExportOrders` (`internal/api/transforms_test.go`) cho AC1 và AC2.
- `TestTransformExport` (có sẵn) phủ export cả bảng và export qua query trên `widget`, cùng trường hợp transform không áp được.

## Outside touches

- `internal/api/transforms.go`: chứa `exportShape`, tức transform dùng cho export (đã có sẵn, không sửa thêm).
- `internal/api/transforms_test.go`: thêm `TestTransformExportOrders`, test API cho AC1 và AC2.

## Quick gate

Test mới được biên dịch qua `go vet -overlay`, vì edit chỉ được ghi xuống repo sau khi trả lời xong.

- `go build ./internal/api ./internal/dbc`: ok.
- `go vet -overlay <test mới> ./internal/api ./internal/dbc`: exit 0.
- `gofmt -l`: test mới, `internal/dbc/export.go`, `internal/api/transforms.go` và `internal/api/transforms_test.go` sạch. `internal/api/db_ops.go` đã lệch format từ trước story này (xem report US-P5.3.1), story này không sửa nó.

## Bằng chứng

- **AC1** `TestTransformExportOrders`: export CSV `SELECT * FROM orders ORDER BY id` với transform `doubled = amount * 2.0` và filter `status != 'test'`:
  - File có header và 2 row. Header có `doubled`, giá trị là `200` và `60`. Không còn row `test`.
  - `rows` là 2, note có `applied` true, `total` 3 và `kept` 2.
  - `TestTransformExport` kiểm tra tương tự trên `widget`, cho cả export bảng và export query.
- **AC2** `TestTransformExportOrders`: lưu CSV của bảng `items`, của `SELECT id, sku FROM items` và của một join `orders`/`items` trước khi có transform nào. Sau khi lưu transform cho `orders`, cả ba file giống hệt từng byte, và response không có `transform`.

## Verify

- `go test ./internal/api -run '^(TestTransformExport|TestTransformExportOrders)$' -count=1` — US-P5.3.2/AC1, US-P5.3.2/AC2

## Verify results

Run by Melaio, not by a model, on 2026-12-14 13:53: a batch of 3 built stories (US-P5.3.1, US-P5.3.2, US-P5.3.3), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC1** ticked by Verify — [V3](#v3) `go test ./internal/api -run '^(TestTransformExport|TestTransformExportOrders)$' -count=1` pass · exit 0 · 3.9s
- **AC2** ticked by Verify — [V3](#v3) `go test ./internal/api -run '^(TestTransformExport|TestTransformExportOrders)$' -count=1` pass · exit 0 · 3.9s

### V3

`go test ./internal/api -run '^(TestTransformExport|TestTransformExportOrders)$' -count=1` — pass · exit 0 · 3.9s · proves US-P5.3.2/AC1, US-P5.3.2/AC2

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.688s
```
