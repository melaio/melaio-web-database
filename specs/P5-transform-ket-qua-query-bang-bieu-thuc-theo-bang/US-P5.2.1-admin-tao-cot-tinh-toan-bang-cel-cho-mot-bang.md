---
id: US-P5.2.1
title: Admin tạo cột tính toán bằng CEL cho một bảng
fr: FR-P5.2
persona: ADMIN
priority: M
after: [US-P5.1.1]
touches: [internal/store, internal/store/migrations, internal/transform, internal/api, go.mod, go.sum]
status: done
---
# US-P5.2.1 — Admin tạo cột tính toán bằng CEL cho một bảng

## User story

As an admin, I want to attach CEL computed columns to a table of a connection, so that everyone who queries it sees the derived values without changing their SQL.

## Acceptance criteria

- [x] **AC1** Admin lưu transform cho bảng orders với cột total_vat = amount * 1.1 qua API-DB-TRANSFORM-SAVE: lưu thành công, version là 1; lưu lại thì version tăng 1
- [x] **AC2** Biểu thức sai cú pháp hoặc trả sai kiểu: API trả 400 kèm vị trí lỗi, không lưu gì
- [x] **AC3** Người không phải admin gọi API-DB-TRANSFORM-SAVE hoặc API-DB-TRANSFORM-DELETE: trả 403
- [x] **AC4** API-DB-TRANSFORM-LIST trả các transform của một connection kèm version; API-DB-TRANSFORM-DELETE xóa thì query sau không còn cột tính toán

## Implementation notes

## Required tests
