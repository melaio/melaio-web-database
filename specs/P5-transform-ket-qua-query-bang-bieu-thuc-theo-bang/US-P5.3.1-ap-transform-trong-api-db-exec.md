---
id: US-P5.3.1
title: Áp transform trong API-DB-EXEC
fr: FR-P5.3
persona: USER
priority: M
after: [US-P5.2.1]
touches: [internal/api/db.go, web/src/screens/Database.tsx, internal/api/transforms_test.go, web/src/lib/transform.ts, web/src/lib/types.ts, web/scripts/test-transform.mjs, web/package.json]
status: done
---
# US-P5.3.1 — Áp transform trong API-DB-EXEC

## User story

As a user, I want query results on a table with a transform to come back transformed and to be told so, so that I know the data I see is not the raw table.

## Acceptance criteria

- [x] **AC1** Query chỉ đọc một bảng có transform: kết quả có thêm cột tính toán và ghi chú tên transform kèm version
- [x] **AC2** Filter bỏ bớt row: kết quả ghi 'đã lọc X/Y' và không query thêm để bù đủ LIMIT
- [x] **AC3** Kết quả thiếu cột mà biểu thức cần (ví dụ SELECT id FROM orders): transform không được áp và kết quả ghi lý do
- [x] **AC4** Query join nhiều bảng hoặc không đọc bảng nào có transform: kết quả giống hệt khi không có P5

## Implementation notes

## Required tests
