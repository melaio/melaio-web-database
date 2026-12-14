---
id: US-P3.1.2
title: Đổi loại chart và trục
fr: FR-P3.1
persona: USER
priority: M
after: [US-P3.1.1]
touches: [web/src/screens/Database.tsx, web/src/components]
status: todo
---
# US-P3.1.2 — Đổi loại chart và trục

## User story

As a user, I want to change the chart type (line, bar, area, pie, big number), the X column, the Y columns and an optional series column, so that I can fix a wrong guess or compare several series.

## Acceptance criteria

- [ ] **AC1** Đổi loại từ line sang bar: chart vẽ lại ngay, không chạy lại query
- [ ] **AC2** Chọn thêm một cột Y thứ hai: chart hiện hai series kèm legend có giá trị cuối
- [ ] **AC3** Chọn cột series có 3 giá trị khác nhau: chart tách thành 3 đường có màu khác nhau

## Implementation notes

## Required tests
