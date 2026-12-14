---
id: US-P5.3.2
title: Export áp cùng transform
fr: FR-P5.3
persona: USER
priority: S
after: [US-P5.3.1]
touches: [internal/api/db_ops.go, internal/dbc/export.go, internal/api/transforms.go, internal/api/transforms_test.go]
status: done
---
# US-P5.3.2 — Export áp cùng transform

## User story

As a user, I want exports of a transformed table to contain the same transformed rows I see on screen, so that the file and the grid agree.

## Acceptance criteria

- [x] **AC1** Export CSV query trên bảng orders có transform: file có cột tính toán và không có row bị filter bỏ
- [x] **AC2** Export bảng không có transform: file giống hệt trước P5

## Implementation notes

## Required tests
