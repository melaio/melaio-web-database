---
id: P4
title: Share row kết quả query qua link
status: approved
---
# P4 — Share row kết quả query qua link

Người dùng chọn các row trong kết quả query rồi share qua một link, xem được dạng grid hoặc JSON. Có hai kiểu share. Snapshot lưu bản chép các row đã chọn lên server, giữ đến khi người share xóa. Ref không lưu dữ liệu: mỗi lần có người mở link, server chạy lại câu SQL đã khóa trên connection của người share, bằng profile read-only. Bấm Stop share thì link chết và connection đóng ngay. Link có hai mức: chỉ người đã login mới xem được, hoặc công khai không cần login. Admin không duyệt từng link. Admin chỉ bật tính năng bằng một công tắc toàn server, và cấp quyền `share` / `share_public` trong role theo từng connection. Người share tự tạo và tự dừng link của mình. Mỗi lượt mở link, server kiểm lại công tắc và quyền hiện tại của người share. Kết quả ref được cache, và số row luôn có giới hạn. Cột đang bị che vẫn bị che trên trang share. Đây là ngoại lệ có chủ đích so với quyết định của P3 rằng dashboard chạy theo quyền người xem: ref share chạy bằng quyền người share, trong phạm vi admin đã cấp.

## Functional requirements

### FR-P4.1 Admin bật share bằng công tắc và quyền trong role

- [US-P4.1.1](US-P4.1.1-admin-bat-share-bang-cong-tac-va-quyen-trong-role.md) (M)

### FR-P4.2 Share các row đã chọn dạng snapshot

- [US-P4.2.1](US-P4.2.1-share-cac-row-da-chon-dang-snapshot.md) (M)
- [US-P4.2.2](US-P4.2.2-mo-link-rieng-tu-hoac-cong-khai.md) (M)
- [US-P4.2.3](US-P4.2.3-quan-ly-va-xoa-share-cua-toi.md) (M)

### FR-P4.3 Tạo share ref chạy live với SQL đã khóa

- [US-P4.3.1](US-P4.3.1-tao-share-ref-chay-live-voi-sql-da-khoa.md) (S)
- [US-P4.3.2](US-P4.3.2-mo-link-ref-kiem-quyen-cache-va-gioi-han.md) (S)
- [US-P4.3.3](US-P4.3.3-stop-share-cat-link-ref-va-connection.md) (S)

## Non-functional requirements

## Out of scope

- Admin duyệt từng link trước khi link có hiệu lực.
- Người xem sửa câu SQL hoặc đổi tham số của link ref.
- Share dashboard hay chart của P3; spec này chỉ share row trong kết quả query.
- Nhúng trang share vào iframe ở site khác.
- Share cho engine không phải SQL (Redis, Elasticsearch, S3, broker).
- Làm parity trên app desktop melaio-one.

## Decisions

- 2026-12-14 · Approved by duke · spec_hash c9e36d8dac95
- 2026-12-14 · "Làm thử" spec P4 (share row qua link) theo cách nào? Ở cuộc trò chuyện này tôi chỉ là idea partner, không viết code. Muốn code thì phải chạy spec: Melaio mở mỗi story một cuộc trò chuyện để code rồi dừng chờ review. → Chạy cả spec P4 (Recommended)
- 2026-12-14 · Code trên branch nào? Trên main hiện có 16 file đã sửa nhưng chưa commit (phần chart của P3 và elastic). → Code thẳng trên main
