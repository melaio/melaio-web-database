---
id: US-P1.1.1
title: Xem repository và snapshot
fr: FR-P1.1
persona: USER
priority: M
touches: [web/src/screens/Elastic.tsx, web/src/store/db.ts]
status: built
---
# US-P1.1.1 — Xem repository và snapshot

## User story

As a user with browse access to an Elasticsearch connection, I want a Snapshots page listing each snapshot repository and its snapshots (state, indices, start time, duration, size), so that I can check backups without writing _snapshot requests by hand.

## Acceptance criteria

- [ ] **AC1** Mở trang Snapshots trên cluster có một repository thì thấy repository đó cùng danh sách snapshot của nó, mỗi snapshot hiện state, số index và thời gian bắt đầu.
- [ ] **AC2** Trên cluster chưa có repository nào, trang hiện trạng thái rỗng kèm một dòng hướng dẫn, không báo lỗi.
- [ ] **AC3** Nếu tài khoản ES không có quyền gọi _snapshot, trang hiện thông báo lỗi do ES trả về, các trang Cluster và Indices vẫn dùng bình thường.

## Implementation notes

## Required tests
