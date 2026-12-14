# Report US-P5.1.1 — Vá JS filter của Kafka scan

## Thay đổi

- `go.mod`, `go.sum`: goja `v0.0.0-20240927123429-241b342198c2` → `v0.0.0-20261213222414-9017140e7b25` (master; commit 7ac5d30 là `v0.0.0-20260617234037-7ac5d3034fc4`, cũ hơn). goja mới kéo thêm `github.com/dlclark/regexp2/v2 v2.11.0`.
- `pkgs/brokerc/kafka_scan.go`: `parser.Error` của goja mới bỏ field `Position`, giờ dòng/cột tính từ `File.Position(Offset)`. Phần giới hạn call stack (`SetMaxCallStackSize(filterStackDepth)`) và `recover` (tạo runtime mới) đã có sẵn trong working tree, được giữ nguyên.
- `pkgs/brokerc/kafka_scan_test.go`: `TestScanFilterCrash` đếm kết quả qua `ScanStats.count` như scan thật.

## Outside touches

- `go.sum`: bắt buộc phải sửa khi nâng goja ở go.mod (checksum của goja mới và `regexp2/v2`).

## Quick gate

Chạy trên một bản copy của repo (`/tmp`) đã áp đúng các edit này, vì edit chỉ được ghi xuống repo sau khi trả lời xong:

- `go get github.com/dop251/goja@v0.0.0-20261213222414-9017140e7b25`: ok, chỉ đổi goja và thêm `regexp2/v2`.
- `go build ./pkgs/brokerc/`: ok.
- `go vet ./pkgs/brokerc/`: ok. Trước khi sửa `newFilter`, lệnh này báo `list[0].Position undefined`.
- `gofmt -l pkgs/brokerc/kafka_scan*.go`: không file nào lệch format.
- `go list -m github.com/dop251/goja`: `github.com/dop251/goja v0.0.0-20261213222414-9017140e7b25`.
- Không chạy `go mod tidy`: lệnh này lỗi vì `internal/transform` (story P5.2) import `github.com/google/cel-go`, gói chưa có trong go.mod. Lỗi này không thuộc story này.

## Bằng chứng

- **AC1** `go list -m github.com/dop251/goja` ra `v0.0.0-20261213222414-9017140e7b25` (≥ 20261213, sau 7ac5d30).
- **AC2** `TestScanFilterCrash`: `function f(n){return f(n+1)} f(0)` lỗi chứa `call stack` trên 2 message liên tiếp, `ScanStats` có `Scanned=2, Errors=2`, test process không sập.
- **AC3** `TestScanFilterCrash`: hàm Go panic trong filter cho lỗi `the filter crashed the script engine: engine bug`, `ScanStats.Errors=1`, `f.vm` đổi sang runtime mới, message sau chạy và gặp `ReferenceError` (runtime mới không có `boom`).
- **AC4** `go test -race` cho các test `TestScan*` (xem Verify).

## Verify

- `go list -m github.com/dop251/goja` — US-P5.1.1/AC1
- `go test ./pkgs/brokerc -run '^TestScanFilterCrash$' -count=1` — US-P5.1.1/AC2, US-P5.1.1/AC3
- `go test -race ./pkgs/brokerc -run '^TestScan' -count=1` — US-P5.1.1/AC4

## Verify results

Run by Melaio, not by a model, on 2026-12-14 13:42: a batch of 3 built stories (US-P5.1.1, US-P5.2.1, US-P5.2.2), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC1** ticked by Verify — [V1](#v1) `go list -m github.com/dop251/goja` pass · exit 0 · 21ms
- **AC2** ticked by Verify — [V2](#v2) `go test ./pkgs/brokerc -run '^TestScanFilterCrash$' -count=1` pass · exit 0 · 4.5s
- **AC3** ticked by Verify — [V2](#v2) `go test ./pkgs/brokerc -run '^TestScanFilterCrash$' -count=1` pass · exit 0 · 4.5s
- **AC4** ticked by Verify — [V3](#v3) `go test -race ./pkgs/brokerc -run '^TestScan' -count=1` pass · exit 0 · 6.6s

### V1

`go list -m github.com/dop251/goja` — pass · exit 0 · 21ms · proves US-P5.1.1/AC1

```text
github.com/dop251/goja v0.0.0-20261213222414-9017140e7b25
```

### V2

`go test ./pkgs/brokerc -run '^TestScanFilterCrash$' -count=1` — pass · exit 0 · 4.5s · proves US-P5.1.1/AC2, US-P5.1.1/AC3

```text
ok  	github.com/melaio/melaio-web-db/pkgs/brokerc	0.877s
```

### V3

`go test -race ./pkgs/brokerc -run '^TestScan' -count=1` — pass · exit 0 · 6.6s · proves US-P5.1.1/AC4

```text
ok  	github.com/melaio/melaio-web-db/pkgs/brokerc	2.389s
```
