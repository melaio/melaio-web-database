---
id: US-P1.1.2
title: Tạo, khôi phục và xóa snapshot
fr: FR-P1.1
persona: USER
priority: S
after: [US-P1.1.1]
touches: [web/src/screens/Elastic.tsx]
status: built
---
# US-P1.1.2 — Tạo, khôi phục và xóa snapshot

## User story

As a user with write access, I want to create a snapshot of chosen indices, restore a snapshot, and delete a snapshot from the Snapshots page, so that routine backup and restore no longer go through the Console.

## Acceptance criteria

- [ ] **AC1** Với profile chỉ đọc, các nút Create, Restore và Delete bị ẩn hoặc vô hiệu; server từ chối PUT/POST/DELETE tới _snapshot với lỗi phân quyền.
- [ ] **AC2** Xóa snapshot chỉ được bật sau khi người dùng gõ đúng tên snapshot vào ô xác nhận; sau khi xóa, snapshot không còn trong danh sách.
- [ ] **AC3** Tạo snapshot cho một index đã chọn thì snapshot mới xuất hiện trong danh sách, state cập nhật dần cho tới SUCCESS hoặc FAILED.

## Implementation notes

## Required tests
