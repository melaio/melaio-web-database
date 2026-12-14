---
id: US-P2.2.1
title: Monitor chỉ hiện query của owner
fr: FR-P2.2
persona: USER
priority: M
touches: [internal/dbc/chmonitor.go, internal/api/db_ch.go, web/src/screens/DatabaseMonitor.tsx]
status: todo
---
# US-P2.2.1 — Monitor chỉ hiện query của owner

## User story

Là người dùng có quyền Monitor, tôi muốn tab Queries chỉ hiện các query do user ClickHouse của connection chạy và có chạm vào database đang mở, để tôi không thấy hay kill nhầm query của người khác.

## Acceptance criteria

- [ ] **AC1** Query của một user ClickHouse khác đang chạy trên cùng server: không xuất hiện trong tab Queries
- [ ] **AC2** Query của user connection chạy từ database mặc định khác nhưng đọc bảng của database đang mở: có xuất hiện trong tab Queries
- [ ] **AC3** Gọi API-DB-CH-KILL với query_id của user khác: server từ chối và query đó vẫn chạy

## Implementation notes

## Required tests
