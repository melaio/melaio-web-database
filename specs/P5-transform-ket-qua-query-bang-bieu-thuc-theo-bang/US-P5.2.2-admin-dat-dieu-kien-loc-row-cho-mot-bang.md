---
id: US-P5.2.2
title: Admin đặt điều kiện lọc row cho một bảng
fr: FR-P5.2
persona: ADMIN
priority: S
after: [US-P5.2.1]
touches: [internal/transform, internal/api]
status: done
---
# US-P5.2.2 — Admin đặt điều kiện lọc row cho một bảng

## User story

As an admin, I want a boolean CEL filter on a table, so that rows that don't meet it are left out of query results.

## Acceptance criteria

- [x] **AC1** Filter status != 'test' trên bảng orders: query SELECT * FROM orders không trả row có status là test
- [x] **AC2** Biểu thức filter không trả kiểu bool: API-DB-TRANSFORM-SAVE trả 400
- [x] **AC3** Filter lỗi lúc chạy trên một row (ví dụ cột null): row đó bị bỏ và được đếm vào số row lỗi

## Implementation notes

## Required tests
