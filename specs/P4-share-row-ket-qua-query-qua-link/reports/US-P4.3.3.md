# Báo cáo US-P4.3.3 — Stop share cắt link ref và connection

## Đã làm

- Trước đây link ref chạy trên handle DB của chính người share, dùng chung với tab Database của họ. Đóng handle đó khi Stop share sẽ đóng luôn session của người share. Giờ mỗi link ref giữ một handle riêng.
- `internal/session/session.go`:
  - thêm trường `Handle.Share`: handle của link được giữ trong registry theo khóa `share\x00<id>`;
  - thêm `Registry.Share(id)` (lấy và đánh dấu đã dùng) và `Registry.CloseShare(id)` (đóng rồi xóa khỏi registry);
  - `OpenIDs` và `CloseConnection` của người share bỏ qua handle của link.
- `internal/api/db.go`: tách phần mở connection của `openDB` ra `newHandle` để dùng lại. Hành vi của `openDB` không đổi.
- `internal/api/share.go`:
  - `openRefDB`: link mở handle riêng, vẫn được `TrackDBSession` theo dõi bằng id người share, nên đổi role vẫn đóng được handle này. Sau khi `Put`, server kiểm lại token: nếu Stop share đến giữa chừng thì đóng handle và trả 404, nên không để sót handle nào.
  - `shareDelete` (Stop share): sau khi xóa share thành công thì gọi `a.db.CloseShare(id)` và `a.refs.forget(id)` (xóa cache kết quả của link).
- Link trả 404 ngay ở lượt mở kế tiếp, vì `ShareByToken` không còn tìm thấy share (cơ chế có từ US-P4.2.3). Trang `/share/<token>` cũng trả 404 (`sharePageStatus`, US-P4.2.2). Không cần sửa UI: nút Stop trong My shares đã có từ US-P4.2.3.
- Không đổi schema, không thêm dependency.

## File ngoài touches

- `internal/session` — package thật của registry session; trong `touches` ghi `internal/dbsession`, đó là tên alias lúc import trong `internal/api`. Cần cho AC2: handle riêng của link, `Share`, `CloseShare`.
- `AGENTS.md` — mô tả lại `API-SHARE-DELETE` (Stop share đóng handle của link ref, xóa cache), như AGENTS.md yêu cầu khi sửa một endpoint.

## Quick gate

Chạy ở lượt thứ hai, sau khi các edit đã lưu xuống đĩa:

| Lệnh | Kết quả |
|---|---|
| `go build ./internal/... 2>&1 \| tail -n 30` | pass (exit 0, không có output) |
| `go vet ./internal/api ./internal/session 2>&1 \| tail -n 30` | pass (exit 0, không có output; vet biên dịch cả `share_stop_test.go` và `session_test.go`) |

Quick gate không tự chứng minh AC nào: mọi AC được chứng minh bằng test trong `## Verify`.

## Bằng chứng theo AC

- **AC1** `TestShareRefStopEndsLink`: mở link ref (1 query). Sau Stop share, lượt mở kế tiếp nhận 404 với body y như token lạ, và không có query nào chạy dù cache vẫn còn hạn.
- **AC2** `TestShareRefStopClosesHandle`: sau một lượt mở, link có handle riêng (`db.Share(id)`), khác handle của người share. Sau Stop share, handle hết trong registry, chạy query lên `h.DB` thì lỗi (đã đóng). Session riêng của người share vẫn còn, và `OpenIDs` chỉ còn connection của họ. `TestRegistryShareHandle`: `CloseShare` đóng đúng một lần, `CloseConnection` của người share không đóng handle của link.
- **AC3** `TestShareRefStopViewerRefresh`: người xem đã mở trang `/share/<token>` (200) và đã lấy row. Sau Stop share, refresh trang ra 404 và gọi lại API cũng ra 404.
- **AC4** `TestShareRefStopShareAgain`: Stop share rồi share lại cùng query thì ra id và token mới. Token cũ 404, token mới 200 với đủ 3 row; mở token mới xong, token cũ vẫn 404.

## Verify

- `go test ./internal/api -run 'TestShareRefStop'` — US-P4.3.3/AC1, US-P4.3.3/AC2, US-P4.3.3/AC3, US-P4.3.3/AC4
- `go test ./internal/session -run 'TestRegistryShareHandle'` — US-P4.3.3/AC2

## Verify results

Run by Melaio, not by a model, on 2026-12-14 14:22: a batch of 3 built stories (US-P4.3.1, US-P4.3.2, US-P4.3.3), in the main checkout. Each command ran once for the batch; a passing command ticks the criteria it proves, a failing one unticks them.

- **AC1** ticked by Verify — [V4](#v4) `go test ./internal/api -run 'TestShareRefStop'` pass · exit 0 · 4.7s
- **AC2** ticked by Verify — [V4](#v4) `go test ./internal/api -run 'TestShareRefStop'` pass · exit 0 · 4.7s; [V5](#v5) `go test ./internal/session -run 'TestRegistryShareHandle'` pass · exit 0 · 2s
- **AC3** ticked by Verify — [V4](#v4) `go test ./internal/api -run 'TestShareRefStop'` pass · exit 0 · 4.7s
- **AC4** ticked by Verify — [V4](#v4) `go test ./internal/api -run 'TestShareRefStop'` pass · exit 0 · 4.7s

### V4

`go test ./internal/api -run 'TestShareRefStop'` — pass · exit 0 · 4.7s · proves US-P4.3.3/AC1, US-P4.3.3/AC2, US-P4.3.3/AC3, US-P4.3.3/AC4

```text
ok  	github.com/melaio/melaio-web-db/internal/api	0.771s
```

### V5

`go test ./internal/session -run 'TestRegistryShareHandle'` — pass · exit 0 · 2s · proves US-P4.3.3/AC2

```text
ok  	github.com/melaio/melaio-web-db/internal/session	0.401s
```
