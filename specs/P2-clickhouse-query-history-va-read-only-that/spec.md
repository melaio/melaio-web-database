---
id: P2
title: ClickHouse query history và read-only thật
status: approved
---
# P2 — ClickHouse query history và read-only thật

Đưa vào màn ClickHouse của melaio-db-server lịch sử query đọc từ system.query_log: danh sách query đã chạy, Top queries và các query lỗi, để cả dev lẫn DBA tìm được query chậm hay tốn bộ nhớ mà không phải tự viết SQL vào bảng system. Monitor và History chỉ hiện dữ liệu của owner: các query do chính user ClickHouse của connection chạy, không hiện query của user ClickHouse khác. Profile read-only được ClickHouse chặn thật bằng setting readonly=1 gửi kèm mỗi query, thay vì chỉ trông vào bộ phân tích câu lệnh. Toàn bộ tính năng chỉ đọc, đi qua quyền Monitor/Browse sẵn có và giữ parity với màn Database của desktop (melaio-one).

## Functional requirements

### FR-P2.1 Chặn read-only bằng setting readonly của ClickHouse

- [US-P2.1.1](US-P2.1.1-chan-read-only-bang-setting-readonly-cua-clickhouse.md) (M)
- [US-P2.1.2](US-P2.1.2-desktop-giu-read-only-cho-clickhouse.md) (S)

### FR-P2.2 Monitor chỉ hiện query của owner

- [US-P2.2.1](US-P2.2.1-monitor-chi-hien-query-cua-owner.md) (M)

### FR-P2.3 Xem lịch sử query từ system.query_log

- [US-P2.3.1](US-P2.3.1-xem-lich-su-query-tu-system-query-log.md) (M)
- [US-P2.3.2](US-P2.3.2-top-queries-theo-normalized-query-hash.md) (S)
- [US-P2.3.3](US-P2.3.3-loc-history-theo-nguoi-dung-melaio.md) (S)
- [US-P2.3.4](US-P2.3.4-mo-explain-tu-mot-dong-history.md) (C)

## Non-functional requirements

## Out of scope

- Gom query_log từ nhiều node bằng clusterAllReplicas, cùng các view replicas, clusters và bảng Distributed.
- Panel chỉnh query settings (max_execution_time, max_memory_usage…).
- Mở Import, Transfer, Seed, Compare data cho ClickHouse.
- Kết nối ClickHouse qua giao thức HTTP.
- Xem hoặc kill query của user ClickHouse khác connection.

## Decisions

- 2026-12-14 · Khi profile read-only chạy query ClickHouse, server nên gửi kèm setting nào? → readonly=1 (Recommended)
- 2026-12-14 · Tab History (system.query_log) nên hiện query của ai? → Chỉ user của connection (ủa tab Queries hiện nay hiện mọi query là sai nha, owner data thôi)
- 2026-12-14 · Approved by duke · spec_hash 1408d0cb21d2
- 2026-12-14 · FR-P3.3 (dashboard): ai được xem một dashboard? Hiện Script là riêng của từng tài khoản (API-DB-SCRIPT-*), nên câu trả lời quyết định cách lưu và kiểm quyền của dashboard. → Chủ chọn người xem
- 2026-12-14 · Filter chung (US-P3.3.2 AC2 yêu cầu bind an toàn, không ghép chuỗi): giá trị tham số được đưa vào query thế nào? → Bind native ở server
