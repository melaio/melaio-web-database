# Report US-P5.3.4 — Màn hình quản lý transform

## Thay đổi

- Story mới, tách từ AC4 của US-P5.3.3 theo quyết định của duke (2026-12-14). Đã thêm vào `spec.md` dưới FR-P5.3.
- `web/src/screens/DatabaseAdmin/TransformsPanel.tsx` (mới), `SCR-DBW-ADMIN-TRANSFORMS`:
  - Chọn connection SQL (PostgreSQL, MySQL, SQLite, ClickHouse) và xem bảng transform: bảng, cột tính toán, filter, version, lần sửa cuối.
  - Form thêm hoặc sửa: schema, bảng, các dòng cột tính toán, filter. Lỗi 400 hiện nguyên văn, form giữ nguyên.
  - Xóa phải qua hộp xác nhận.
  - Dòng `NOT_SECURITY` luôn hiện phía trên form và danh sách.
- `web/src/screens/DatabaseAdmin/transforms.ts` (mới): các hàm thuần `takesTransform`, `emptyDraft`, `draftOf`, `inputOf` (trim tên, bỏ dòng trống và filter trống), `tableOf` và hằng `NOT_SECURITY`.
- `api.ts`: `transforms`, `saveTransform`, `deleteTransform`, mỗi hàm có comment `API-DB-TRANSFORM-…`.
- Tab và đường dẫn: `index.tsx`, `route.ts` (`/admin/transforms`), `shell.ts`.
- `dbadmin.css`: style cho dòng cảnh báo và form.
- `AGENTS.md`: thêm `SCR-DBW-ADMIN-TRANSFORMS`.
- Không có route server mới, không đổi schema.

## Outside touches

- `specs/P5-transform-ket-qua-query-bang-bieu-thuc-theo-bang/spec.md`: liệt kê story mới dưới FR-P5.3.
- `specs/P5-transform-ket-qua-query-bang-bieu-thuc-theo-bang/US-P5.3.3-gioi-han-chi-phi-va-audit-transform.md`: note về AC4 giờ trỏ sang US-P5.3.4.

## Quick gate

Chạy trên một bản copy của repo ở `/tmp/p534` có đúng các edit này (`web/node_modules` là symlink tới repo), vì edit chỉ được ghi xuống repo sau câu trả lời.

- `cd web && npx tsc --noEmit`: exit 0, không có output.
- `web/package.json` không có script lint.

## Bằng chứng

- **AC1** `test-transform-admin.mjs`:
  - `routeOf("/admin/transforms")` cho tab `transforms`, `pathOf` cho lại đúng đường dẫn đó.
  - `index.tsx` có tab Transforms.
  - `adminApi.transforms` gọi `GET /api/db/transforms?connection=…` và trả về cột tính toán, filter và version.
  - Chỉ driver SQL được đưa vào danh sách chọn.
- **AC2** `test-transform-admin.mjs`:
  - `inputOf` trim tên và bỏ dòng trống.
  - `saveTransform` POST kèm CSRF token.
  - Khi server trả 400, lỗi mang status 400 và câu báo `<input>:1:9`.
  - Panel đặt câu báo đó vào `saveError` và không đóng form khi lỗi.
- **AC3** `test-transform-admin.mjs`: `deleteTransform` gọi `DELETE /api/db/transforms/t1` kèm CSRF token. Panel chỉ xóa từ hộp `role="dialog"` mở sau khi bấm Delete.
- **AC4** `test-transform-admin.mjs`: `NOT_SECURITY` có `not a security layer` và `changing the SQL`. Panel luôn hiện dòng này trong `.dbadmin-notice` phía trên form và danh sách.

## Verify

- `cd web && npm run test:transform-admin` — US-P5.3.4/AC1, US-P5.3.4/AC2, US-P5.3.4/AC3, US-P5.3.4/AC4
