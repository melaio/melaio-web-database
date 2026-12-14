---
id: US-P3.1.1
title: Xem kết quả query dạng chart
fr: FR-P3.1
persona: USER
priority: M
touches: [web/src/screens/Database.tsx, web/src/components]
status: todo
---
# US-P3.1.1 — Xem kết quả query dạng chart

## User story

As a user running SQL in the editor, I want a Table/Chart switch on the result that picks the axes for me (Date/DateTime column as X, numeric columns as Y), so that I can see a trend in one click without exporting to Excel.

## Acceptance criteria

- [ ] **AC1** Chạy query trả về một cột DateTime và một cột số rồi bấm Chart: hiện line chart với X là cột DateTime, Y là cột số
- [ ] **AC2** Chạy query trả về một cột chuỗi và một cột số: Chart mặc định là bar chart theo cột chuỗi
- [ ] **AC3** Query trả về đúng một dòng một cột số: Chart hiện dạng số lớn
- [ ] **AC4** Kết quả không có cột số nào: nút Chart bị vô hiệu kèm tooltip giải thích lý do

## Implementation notes

## Required tests
