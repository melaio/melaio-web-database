---
id: US-P5.3.4
title: Màn hình quản lý transform
fr: FR-P5.3
persona: ADMIN
priority: S
after: [US-P5.3.3]
touches: [web/src/screens/DatabaseAdmin/TransformsPanel.tsx, web/src/screens/DatabaseAdmin/transforms.ts, web/src/screens/DatabaseAdmin/api.ts, web/src/screens/DatabaseAdmin/index.tsx, web/src/lib/route.ts, web/src/store/shell.ts, web/src/styles/dbadmin.css, web/scripts/test-transform-admin.mjs, web/package.json, AGENTS.md]
status: built
---
# US-P5.3.4 — Màn hình quản lý transform

## User story

As an admin, I want a screen to list, save and delete a table's transforms, so that I can manage them without calling the API by hand and I am told plainly that a transform doesn't protect data.

## Acceptance criteria

- [ ] **AC1** Administration có tab Transforms (SCR-DBW-ADMIN-TRANSFORMS, /admin/transforms): chọn một connection SQL thì thấy các transform của nó qua API-DB-TRANSFORM-LIST, kèm bảng, cột tính toán, filter và version
- [ ] **AC2** Admin thêm hoặc sửa cột tính toán và filter rồi lưu qua API-DB-TRANSFORM-SAVE; API trả 400 thì câu báo lỗi (kèm vị trí lỗi) hiện nguyên văn và form giữ nguyên những gì đã nhập
- [ ] **AC3** Admin xóa một transform qua API-DB-TRANSFORM-DELETE sau khi xác nhận
- [ ] **AC4** Màn hình quản lý transform ghi rõ transform không phải lớp bảo mật: người có quyền query vẫn đọc dữ liệu gốc bằng cách đổi SQL

## Implementation notes

- 2026-12-14 · Tách từ AC4 của US-P5.3.3 theo quyết định của duke, vì P5 chưa có màn hình quản lý transform. Story chỉ dùng ba API đã có (API-DB-TRANSFORM-LIST/SAVE/DELETE), không thêm route server.
- Dòng cảnh báo là hằng `NOT_SECURITY` trong `web/src/screens/DatabaseAdmin/transforms.ts`, luôn hiện phía trên form và danh sách.

## Required tests

- `web/scripts/test-transform-admin.mjs` (`npm run test:transform-admin`)
