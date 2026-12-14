# Report US-P5.2.2 — Admin đặt điều kiện lọc row cho một bảng

## Thay đổi

- Phần chạy filter đã có sẵn từ trước: `Prepare`, `Runner.Row` và `Apply` trong `internal/transform/transform.go` bỏ row khi filter cho false hoặc lỗi, và đếm row lỗi vào `Outcome.Errors`/`Error`. Phần áp filter vào API-DB-EXEC nằm trong `internal/api/transforms.go`. Story này giữ nguyên các phần đó.
- `internal/transform/transform.go`: `check()` giờ trả thêm kiểu kết quả của biểu thức (`checked.OutputType()`). `Validate` từ chối filter có kiểu đã biết mà không phải `bool` với lỗi `filter: it gives <kiểu>, not bool`, nên API-DB-TRANSFORM-SAVE trả 400 (AC2). Filter kiểu `dyn`, tức là phụ thuộc kiểu cột (ví dụ `row["paid"]` hay `amount`), vẫn được lưu: kiểu của nó chỉ biết khi có kết quả, và lúc đó `Prepare`/`Row` kiểm tra như trước.
- Test:
  - `TestValidate`: thêm `status != 'test'` và một filter `dyn` vào nhóm hợp lệ, thêm `"yes"`, `1 + 2` và `id > 1 ? "a" : "b"` vào nhóm bị từ chối.
  - `TestApplyFilterRowError` (mới): `amount > 60.0` trên row có `amount` null.
  - `TestTransforms` (API): thêm hai ca 400 `not bool`.
  - `TestTransformFilter` (API, mới): tạo bảng `orders` thật, rồi chạy API-DB-EXEC với `SELECT * FROM orders`.

## Outside touches

Không có: chỉ sửa `internal/transform` và `internal/api` (test).

## Quick gate

Chạy trên một bản copy của repo ở `/tmp/p522` đã áp đúng các edit này, vì edit chỉ được ghi xuống repo sau khi trả lời xong.

- `go build ./internal/transform ./internal/api`: ok.
- `go vet ./internal/transform ./internal/api`: ok (có biên dịch test).
- `gofmt -l internal/transform internal/api/transforms.go internal/api/transforms_test.go`: lần đầu báo lệch căn comment ở `transforms_test.go`; đã chạy `gofmt -w`, lần sau không còn file nào lệch.

## Bằng chứng

- **AC1** `TestTransformFilter` (API): filter `status != 'test'` trên `orders`. `SELECT * FROM orders ORDER BY id` chỉ trả id 1 và 3, không row nào có status `test`, note có `applied` true, `total` 4, `kept` 2, `errors` 0.
- **AC2** `TestValidate`: `"yes"` báo `filter: it gives string, not bool`, `1 + 2` báo `gives int, not bool`. `TestTransforms` (API): API-DB-TRANSFORM-SAVE với filter `"yes"` hoặc `id > 1 ? "a" : "b"` trả 400 `not bool`, và sau đó list vẫn giữ version cũ.
- **AC3** `TestTransformFilter` (API): filter `amount > 10.0` bỏ hai row có `amount` null, giữ id 1 và 2, note có `errors` 2 và `error` chứa `filter`. `TestApplyFilterRowError`: cùng hành vi ở tầng `transform.Apply` (`Kept` 1, `Errors` 1).

## Verify

- `go test ./internal/transform -run '^(TestValidate|TestApplyFilterRowError)$' -count=1` — US-P5.2.2/AC2, US-P5.2.2/AC3
- `go test ./internal/api -run '^(TestTransforms|TestTransformFilter)$' -count=1` — US-P5.2.2/AC1, US-P5.2.2/AC2, US-P5.2.2/AC3

## Verify results

Run by Melaio, not by a model, on 2026-12-14 13:42: a batch of 3 built stories (US-P5.1.1, US-P5.2.1, US-P5.2.2), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC2** ticked by Verify — [V7](#v7) `go test ./internal/transform -run '^(TestValidate|TestApplyFilterRowError)$' -count=1` pass · exit 0 · 2.8s; [V8](#v8) `go test ./internal/api -run '^(TestTransforms|TestTransformFilter)$' -count=1` pass · exit 0 · 4.8s
- **AC3** ticked by Verify — [V7](#v7) `go test ./internal/transform -run '^(TestValidate|TestApplyFilterRowError)$' -count=1` pass · exit 0 · 2.8s; [V8](#v8) `go test ./internal/api -run '^(TestTransforms|TestTransformFilter)$' -count=1` pass · exit 0 · 4.8s
- **AC1** ticked by Verify — [V8](#v8) `go test ./internal/api -run '^(TestTransforms|TestTransformFilter)$' -count=1` pass · exit 0 · 4.8s

### V7

`go test ./internal/transform -run '^(TestValidate|TestApplyFilterRowError)$' -count=1` — pass · exit 0 · 2.8s · proves US-P5.2.2/AC2, US-P5.2.2/AC3

```text
ok  	github.com/melaio/melaio-web-db/internal/transform	0.423s
```

### V8

`go test ./internal/api -run '^(TestTransforms|TestTransformFilter)$' -count=1` — pass · exit 0 · 4.8s · proves US-P5.2.2/AC1, US-P5.2.2/AC2, US-P5.2.2/AC3

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.708s
```
