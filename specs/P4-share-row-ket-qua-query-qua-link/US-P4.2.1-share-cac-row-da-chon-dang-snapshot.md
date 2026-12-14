---
id: US-P4.2.1
title: Share các row đã chọn dạng snapshot
fr: FR-P4.2
persona: USER
priority: M
after: [US-P4.1.1]
touches: [web/src/screens/Database.tsx, internal/api, internal/store, web/src/screens/Share.tsx, web/src/lib/share.ts, web/src/lib/ipc.ts, web/src/lib/wails-http.ts, web/src/lib/route.ts, web/src/store/shell.ts, web/src/DatabaseApp.tsx, web/scripts/test-share.mjs, AGENTS.md]
status: done
---
# US-P4.2.1 — Share các row đã chọn dạng snapshot

## User story

As a user with the share function, I want to pick rows in the result grid and create a snapshot link that opens as grid or JSON, so that a teammate sees exactly those rows without me pasting them into chat.

## Acceptance criteria

- [x] **AC1** Chọn 3 row rồi bấm Share, chọn Snapshot: link mở ra đúng 3 row đó với cùng thứ tự cột
- [x] **AC2** Trang share có nút chuyển Grid và JSON: JSON hiện mảng 3 object có key là tên cột
- [x] **AC3** Cột đang bị che trong grid: trang share hiện •••••• và API trả về không chứa giá trị gốc
- [x] **AC4** Số row chọn vượt trần snapshot: server từ chối và báo trần số row
- [x] **AC5** Server restart rồi mở lại link: snapshot vẫn còn nguyên

## Implementation notes

## Required tests
