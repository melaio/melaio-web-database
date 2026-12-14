---
id: US-P4.2.2
title: Mở link riêng tư hoặc công khai
fr: FR-P4.2
persona: USER
priority: M
after: [US-P4.2.1]
touches: [internal/web, internal/api, web, AGENTS.md]
status: done
---
# US-P4.2.2 — Mở link riêng tư hoặc công khai

## User story

As a person who got a share link, I want to open it as a standalone page, with login when the link is private and without login when it is public, so that I can read the rows without access to the database screen.

## Acceptance criteria

- [x] **AC1** Mở link riêng tư trong cửa sổ ẩn danh: chuyển tới trang login, login xong thấy các row
- [x] **AC2** Mở link công khai trong cửa sổ ẩn danh: thấy các row mà không cần login
- [x] **AC3** Trang share trả header Referrer-Policy: no-referrer và token nằm trong path, không trong query string
- [x] **AC4** Token sai hoặc đã xóa: trang share trả 404, không lộ token đó từng tồn tại hay không
- [x] **AC5** Người dùng không có share_public: lựa chọn Công khai bị vô hiệu kèm tooltip lý do

## Implementation notes

## Required tests
