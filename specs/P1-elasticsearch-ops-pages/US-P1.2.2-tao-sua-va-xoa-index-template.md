---
id: US-P1.2.2
title: Tạo, sửa và xóa index template
fr: FR-P1.2
persona: USER
priority: S
after: [US-P1.2.1]
touches: [web/src/screens/Elastic.tsx]
status: built
---
# US-P1.2.2 — Tạo, sửa và xóa index template

## User story

As a user with write access, I want to create or edit an index template as JSON and delete one, so that I can change how new indices are created without leaving the screen.

## Acceptance criteria

- [ ] **AC1** Lưu một template có JSON hợp lệ thì template đó xuất hiện trong danh sách với nội dung vừa lưu.
- [ ] **AC2** Lưu JSON không hợp lệ hoặc bị ES từ chối thì hiện lỗi ES ngay tại editor và giữ nguyên nội dung đang sửa.
- [ ] **AC3** Với profile chỉ đọc, editor ở chế độ chỉ đọc và nút Delete bị vô hiệu.

## Implementation notes

## Required tests
