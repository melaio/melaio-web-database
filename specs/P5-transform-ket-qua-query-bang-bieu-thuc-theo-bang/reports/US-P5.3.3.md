# Report US-P5.3.3 — Giới hạn chi phí và audit transform

## Thay đổi

- `internal/transform/transform.go`: `check()` (do `Spec.Validate` gọi trước khi lưu) giờ ước lượng chi phí CEL của từng biểu thức bằng `Env.EstimateCost`.
  - Bộ ước lượng `cellSize` coi mỗi giá trị chỉ biết lúc chạy (cột, `row` và giá trị bên trong) là dài tối đa `sizeHint` = 100 ký tự / phần tử.
  - Nếu chi phí tối đa vượt `costLimit` (10 000) thì báo lỗi `its CEL cost on a row may reach N, over the limit of 10000`. API-DB-TRANSFORM-SAVE trả lỗi này với 400.
  - Đo trước bằng một chương trình nháp với cel-go v0.32.0:
    - `amount * 1.1`: 2, `name + "!"`: 13.
    - `row.exists(k, row[k] == null)`: 802, `tags.map(x, x * 2).size()`: 1 413.
    - `tags.exists(x, tags.exists(y, x == y))`: 160 602 và `tags.map(x, tags.map(y, x + y)).size()`: 342 413, cả hai bị chặn.
- AC1 và AC3 đã có code từ trước:
  - `transform.Apply` có `cel.CostLimit` cho từng biểu thức và `applyTimeout` cho cả kết quả.
  - `dbExec` ghi `-- transforms: <id> vN` vào audit qua `transformsUsed`.
  - Story này thêm test cho từng lần exec.
- Test mới:
  - `TestValidateCost` (`internal/transform`).
  - `TestTransformCost` và `TestTransformAudit` (`internal/api`).
- AC4 đã được tách khỏi story theo quyết định của duke (2026-12-14), vì chưa có màn hình quản lý transform. Story mới cho AC4 do duke tạo.

## Outside touches

- `specs/P5-transform-ket-qua-query-bang-bieu-thuc-theo-bang/US-P5.3.3-gioi-han-chi-phi-va-audit-transform.md`: bỏ AC4 và ghi lý do vào Implementation notes, theo quyết định của duke. Ngoài file này, mọi file sửa đều nằm trong `touches` (`internal/transform`, `internal/api`).

## Quick gate

Chạy trên một bản copy của repo ở `/tmp/p533` có đúng các edit này, vì edit chỉ được ghi xuống repo sau câu trả lời.

- `go build ./internal/transform ./internal/api`: ok, không có output.
- `go vet ./internal/transform ./internal/api`: ok (có biên dịch test), không có output.
- `gofmt -l internal/transform internal/api/transforms.go internal/api/transforms_test.go`: không file nào lệch format.

## Bằng chứng

- **AC1** `TestApplySpeed`: 100 000 row (`dbc.MaxRows`), 3 cột tính toán và một filter. `Apply` phải xong dưới 500 ms, không có lỗi row nào.
- **AC2** `TestValidateCost`: hai biểu thức lồng macro (một cột tính toán, một filter) bị từ chối với `over the limit`, còn biểu thức lặp một lần thì qua. `TestTransformCost`: cũng hai biểu thức đó qua API-DB-TRANSFORM-SAVE nhận 400 kèm `over the limit`, và API-DB-TRANSFORM-LIST sau đó vẫn là `[]`.
- **AC3** `TestTransformAudit`: exec có transform v1, rồi exec sau khi lưu lại lên v2, rồi `SELECT 1`. Audit API-DB-EXEC có đúng 2 dòng `transforms:`, là `<id> v1` và `<id> v2`. `TestTransformExec` cũng kiểm tra `transforms: <id> v1`.

## Verify

- `go test ./internal/transform -count=1` — US-P5.3.3/AC1, US-P5.3.3/AC2
- `go test ./internal/api -run '^TestTransform' -count=1` — US-P5.3.3/AC2, US-P5.3.3/AC3

## Verify results

Run by Melaio, not by a model, on 2026-12-14 13:53: a batch of 3 built stories (US-P5.3.1, US-P5.3.2, US-P5.3.3), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC1** ticked by Verify — [V4](#v4) `go test ./internal/transform -count=1` pass · exit 0 · 2.6s
- **AC2** ticked by Verify — [V4](#v4) `go test ./internal/transform -count=1` pass · exit 0 · 2.6s; [V5](#v5) `go test ./internal/api -run '^TestTransform' -count=1` pass · exit 0 · 4s
- **AC3** ticked by Verify — [V5](#v5) `go test ./internal/api -run '^TestTransform' -count=1` pass · exit 0 · 4s

### V4

`go test ./internal/transform -count=1` — pass · exit 0 · 2.6s · proves US-P5.3.3/AC1, US-P5.3.3/AC2

```text
ok  	github.com/melaio/melaio-web-db/internal/transform	0.695s
```

### V5

`go test ./internal/api -run '^TestTransform' -count=1` — pass · exit 0 · 4s · proves US-P5.3.3/AC2, US-P5.3.3/AC3

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.892s
```
