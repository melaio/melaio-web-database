---
id: US-P2.3.1
title: Xem lịch sử query từ system.query_log
fr: FR-P2.3
persona: USER
priority: M
after: [US-P2.2.1]
touches: [internal/dbc/chmonitor.go, internal/api/db_ch.go, web/src/screens/DatabaseMonitor.tsx, web/src/lib/ipc.ts]
status: todo
---
# US-P2.3.1 — Xem lịch sử query từ system.query_log

## User story

Là dev hoặc DBA, tôi muốn có tab History trong Monitor liệt kê các query đã chạy trên database này (thời gian, duration, read_rows, memory, lỗi), để tìm lại query cũ và thấy query chậm.

## Acceptance criteria

- [ ] **AC1** Mở tab History lần đầu: có bộ lọc khoảng thời gian mặc định 24 giờ và không chọn được quá 7 ngày
- [ ] **AC2** Danh sách chỉ có dòng is_initial_query = 1, không có QueryStart, đúng user connection, tối đa 500 dòng
- [ ] **AC3** User không có quyền Monitor gọi API-DB-CH-QUERYLOG: server trả 403
- [ ] **AC4** User ClickHouse của connection không có quyền SELECT trên system.query_log: tab hiện thông báo thiếu quyền thay vì lỗi trống

## Implementation notes

## Required tests
