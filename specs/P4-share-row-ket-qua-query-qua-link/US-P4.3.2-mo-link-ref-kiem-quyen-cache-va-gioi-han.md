---
id: US-P4.3.2
title: "Mở link ref: kiểm quyền, cache và giới hạn"
fr: FR-P4.3
persona: USER
priority: S
after: [US-P4.3.1]
touches: [internal/api, internal/authz, internal/dbc, web/src/lib/share.ts, web/src/screens/Share.tsx, web/scripts/test-share.mjs, AGENTS.md]
status: done
---
# US-P4.3.2 — Mở link ref: kiểm quyền, cache và giới hạn

## User story

As a sharer, I want every open of my ref link to re-check my current permissions, reuse a short cache, cap rows and rate-limit viewers, so that a leaked or popular link never widens access or overloads the database.

## Acceptance criteria

- [x] **AC1** Người share bị gỡ quyền Query trên connection: lượt mở kế tiếp trả lỗi và không có query nào gửi xuống database
- [x] **AC2** Mở link 100 lần trong 60 giây: database chỉ nhận một query, trang hiện thời điểm lấy dữ liệu
- [x] **AC3** Query trả về nhiều hơn trần số row: trang chỉ hiện đến trần kèm ghi chú đã cắt
- [x] **AC4** Một IP mở vượt giới hạn tần suất: nhận 429 cho tới hết cửa sổ thời gian
- [x] **AC5** Mỗi lượt chạy thật: audit ghi người share, ID của share và IP người xem

## Implementation notes

## Required tests
