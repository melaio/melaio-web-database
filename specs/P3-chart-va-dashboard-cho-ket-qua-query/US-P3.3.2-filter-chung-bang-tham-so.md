---
id: US-P3.3.2
title: Filter chung bằng tham số
fr: FR-P3.3
persona: USER
priority: S
after: [US-P3.3.1]
touches: [internal/api, web/src/screens]
status: todo
---
# US-P3.3.2 — Filter chung bằng tham số

## User story

As a user, I want dashboard filters (time range, a text value) that fill named parameters in each Script's SQL, so that one change updates every chart.

## Acceptance criteria

- [ ] **AC1** Đổi filter khoảng thời gian: mọi Script có tham số đó chạy lại với giá trị mới
- [ ] **AC2** Giá trị filter chứa dấu nháy: tham số được bind an toàn, không ghép chuỗi vào SQL
- [ ] **AC3** Script không dùng tham số đó: không chạy lại khi filter đổi

## Implementation notes

## Required tests
