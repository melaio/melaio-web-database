---
id: US-P4.1.1
title: Admin bật share bằng công tắc và quyền trong role
fr: FR-P4.1
persona: ADMIN
priority: M
touches: [internal/authz, internal/api/roles.go, internal/store, web/src/screens, internal/api/api.go, internal/api/share.go, internal/api/share_test.go, internal/api/roles_test.go, web/src/lib/share.ts, web/scripts/test-share.mjs, web/package.json, AGENTS.md]
status: done
---
# US-P4.1.1 — Admin bật share bằng công tắc và quyền trong role

## User story

As an admin, I want one server-wide switch plus new share and share_public functions in roles, granted per connection, so that people share on their own on the connections I allow without me approving each link.

## Acceptance criteria

- [x] **AC1** Công tắc share toàn server đang tắt: nút Share không hiện và API tạo share trả 403
- [x] **AC2** Role có share_public trên connection staging nhưng không có trên production: tạo link công khai trên staging được, trên production bị trả 403
- [x] **AC3** Không preset có sẵn nào chứa share_public: kiểm tra preset viewer, editor ra danh sách quyền không có share_public
- [x] **AC4** Admin tắt công tắc hoặc gỡ quyền của người share: các link đang có của người đó trả 404 ở lượt mở kế tiếp
- [x] **AC5** Admin bật tắt công tắc hoặc đổi quyền share: audit ghi một dòng có tên admin và thay đổi

## Implementation notes

- Hai function mới trong `internal/authz`: `share`, `share_public`. `share_public` cho phép cả link riêng tư. Preset `admin` = mọi function trừ `share_public`; tài khoản admin vẫn có mọi function.
- Công tắc toàn server: bảng `settings`, khóa `share_enabled` (`on`/`off`), mặc định tắt; endpoint `API-SHARE-SETTINGS` (GET/PUT `/api/share/settings`, admin). `API-PERM-ME` trả thêm `shareEnabled`.
- Guard dùng chung trong `internal/api/share.go`: endpoint tạo share (US-P4.2.1, US-P4.3.1) gọi `authorizeShareCreate` (403); endpoint mở link (US-P4.2.2, US-P4.3.2) gọi `authorizeShareOpen` với người share (404). Web dùng `canShare()` trong `web/src/lib/share.ts` để ẩn nút Share.
- Audit: dòng của `API-SHARE-SETTINGS` ghi `-- share switch: off -> on`; dòng của `API-ROLE-SAVE`/`API-ROLE-DELETE` ghi `-- role "…": share grants +share_public on <conn>, …` khi quyền share đổi.

## Required tests

- `internal/authz`: `TestTemplates`, `TestCanShare`.
- `internal/api`: `TestShareSwitchOffDenies`, `TestSharePublicPerConnection`, `TestSharePresetsLackSharePublic`, `TestShareLinksEndWhenRevoked`, `TestShareChangesAudited`, `TestRoleCRUDAndTemplates`.
- `web`: `npm run test:share`.
