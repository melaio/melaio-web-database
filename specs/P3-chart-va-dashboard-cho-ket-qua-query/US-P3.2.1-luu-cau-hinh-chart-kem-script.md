---
id: US-P3.2.1
title: Lưu cấu hình chart kèm Script
fr: FR-P3.2
persona: USER
priority: M
after: [US-P3.1.2]
touches: [internal/api, web/src/store/db.ts, web/src/lib/types.ts]
status: todo
---
# US-P3.2.1 — Lưu cấu hình chart kèm Script

## User story

As a user, I want saving a Script to keep its chart settings, so that reopening the Script shows the same chart.

## Acceptance criteria

- [ ] **AC1** Lưu Script đang ở view Chart rồi mở lại: hiện đúng loại chart, trục và series đã lưu
- [ ] **AC2** Cấu hình chart được lưu qua API-DB-SCRIPT-SAVE và có trường version bằng 1
- [ ] **AC3** Script lưu trước khi có tính năng này: mở bình thường ở view Table, không báo lỗi

## Implementation notes

## Required tests
