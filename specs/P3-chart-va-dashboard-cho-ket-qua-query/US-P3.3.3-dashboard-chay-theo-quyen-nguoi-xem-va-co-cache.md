---
id: US-P3.3.3
title: Dashboard chạy theo quyền người xem và có cache
fr: FR-P3.3
persona: USER
priority: S
after: [US-P3.3.1]
touches: [internal/api, internal/authz, internal/dbc]
status: todo
---
# US-P3.3.3 — Dashboard chạy theo quyền người xem và có cache

## User story

As an admin, I want every dashboard query to run with the viewer's own permissions, read-only, cached and row-limited, so that sharing a dashboard never widens access or overloads the database.

## Acceptance criteria

- [ ] **AC1** Người xem không có quyền Query trên connection mở dashboard: các ô hiện lỗi thiếu quyền, không có query nào được chạy
- [ ] **AC2** Script trong dashboard chứa INSERT: server từ chối chạy, với ClickHouse thì gửi kèm readonly=1
- [ ] **AC3** Mở lại dashboard trong thời gian cache: không gửi query mới tới database và hiện thời điểm lấy dữ liệu
- [ ] **AC4** Script không có LIMIT: server tự giới hạn số dòng trả về

## Implementation notes

## Required tests
