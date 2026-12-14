---
id: US-P4.3.1
title: Tạo share ref chạy live với SQL đã khóa
fr: FR-P4.3
persona: USER
priority: S
after: [US-P4.1.1, US-P4.2.2]
touches: [web/src/screens/Database.tsx, internal/api/db.go, internal/store, internal/api/share.go, internal/api/share_ref_test.go, web/src/lib/share.ts, web/src/screens/Share.tsx, web/scripts/test-share.mjs, AGENTS.md]
status: done
---
# US-P4.3.1 — Tạo share ref chạy live với SQL đã khóa

## User story

As a user with the share function, I want to share a query as a live ref link whose SQL is locked and runs on a read-only profile, after I confirm a warning, so that teammates always see current data without being able to change the query.

## Acceptance criteria

- [x] **AC1** Bấm Share chọn Ref: hiện cảnh báo ai có link đều chạy query này bằng quyền của bạn, phải xác nhận mới tạo được
- [x] **AC2** Connection của người share không có profile read-only: không tạo được ref và hiện lý do
- [x] **AC3** Câu SQL chứa INSERT, UPDATE hoặc DDL: server từ chối tạo ref
- [x] **AC4** Trang ref không có ô sửa SQL hay tham số: gửi SQL khác lên API xem share bị bỏ qua, server chỉ chạy SQL đã lưu theo hash

## Implementation notes

## Required tests
