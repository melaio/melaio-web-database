---
id: US-P2.3.3
title: Lọc History theo người dùng Melaio
fr: FR-P2.3
persona: USER
priority: S
after: [US-P2.3.1]
touches: [internal/dbc/chquery.go, web/src/screens/DatabaseMonitor.tsx]
status: todo
---
# US-P2.3.3 — Lọc History theo người dùng Melaio

## User story

Là thành viên team dùng chung một connection, tôi muốn bật bộ lọc "Của tôi" để chỉ thấy các query tôi đã chạy qua db-server.

## Acceptance criteria

- [ ] **AC1** Query chạy từ SQL editor của db-server: dòng trong query_log có log_comment ghi id người dùng Melaio
- [ ] **AC2** Bật bộ lọc "Của tôi": chỉ còn các query có log_comment khớp người dùng hiện tại

## Implementation notes

## Required tests
