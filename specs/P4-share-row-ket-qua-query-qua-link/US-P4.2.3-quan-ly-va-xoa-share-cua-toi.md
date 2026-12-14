---
id: US-P4.2.3
title: Quản lý và xóa share của tôi
fr: FR-P4.2
persona: USER
priority: M
after: [US-P4.2.1]
touches: [web/src/screens, internal/api, internal/store, web/src/lib/share.ts, web/src/lib/ipc.ts, web/src/lib/wails-http.ts, web/src/lib/route.ts, web/src/store/shell.ts, web/src/DatabaseApp.tsx, web/src/layout/Frame.tsx, web/scripts/test-share.mjs, AGENTS.md]
status: done
---
# US-P4.2.3 — Quản lý và xóa share của tôi

## User story

As a user, I want a My shares list showing each link's kind, visibility, connection and last opened time, with Remove and Stop, so that I can end any share at any time.

## Acceptance criteria

- [x] **AC1** Mở danh sách Share của tôi: thấy mọi link của mình, mỗi link có kiểu, mức xem, connection, thời điểm mở gần nhất
- [x] **AC2** Bấm Remove một snapshot: dữ liệu bị xóa khỏi server và link trả 404
- [x] **AC3** Share lại cùng các row sau khi xóa: sinh ra token mới, link cũ vẫn 404
- [x] **AC4** User bị xóa bởi API-USER-DELETE: mọi share của user đó bị xóa theo

## Implementation notes

## Required tests
