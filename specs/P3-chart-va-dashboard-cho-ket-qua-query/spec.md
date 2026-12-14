---
id: P3
title: Chart và dashboard cho kết quả query
status: draft
---
# P3 — Chart và dashboard cho kết quả query

Thêm vào SQL editor của melaio-db-server một view Chart để xem kết quả query dưới dạng line, bar, area, pie hoặc số lớn mà không phải export sang công cụ khác. Trục được chọn tự động: cột Date/DateTime làm X, cột số làm Y, và người dùng đổi được. Cấu hình chart lưu kèm Script qua API-DB-SCRIPT-SAVE, có số version. Sau đó ghép các Script có chart thành dashboard có filter chung. Dashboard chạy query theo quyền của chính người xem, profile read-only gửi kèm readonly=1, kết quả được cache và luôn bị giới hạn số dòng. Toàn bộ do Melaio tự vẽ theo design system, bản đầu dùng SVG như line chart trong Monitor. Không copy hay nhúng Metabase, vì Metabase bản mở theo AGPL còn repo này theo Apache-2.0.

**Done when:** một query ClickHouse theo ngày ra đúng line chart chỉ với một click, lưu Script rồi mở lại vẫn thấy đúng chart đó, và một dashboard gồm hai Script có filter chung chạy theo quyền người xem.

## Functional requirements

### FR-P3.1 Xem kết quả query dạng chart

- [US-P3.1.1](US-P3.1.1-xem-ket-qua-query-dang-chart.md) (M)
- [US-P3.1.2](US-P3.1.2-doi-loai-chart-va-truc.md) (M)
- [US-P3.1.3](US-P3.1.3-gioi-han-du-lieu-ve.md) (M)

### FR-P3.2 Lưu cấu hình chart kèm Script

- [US-P3.2.1](US-P3.2.1-luu-cau-hinh-chart-kem-script.md) (M)

### FR-P3.3 Tạo dashboard từ Script đã lưu

- [US-P3.3.1](US-P3.3.1-tao-dashboard-tu-script-da-luu.md) (S)
- [US-P3.3.2](US-P3.3.2-filter-chung-bang-tham-so.md) (S)
- [US-P3.3.3](US-P3.3.3-dashboard-chay-theo-quyen-nguoi-xem-va-co-cache.md) (S)

## Non-functional requirements

## Out of scope

- Alert, lịch chạy định kỳ và gửi dashboard qua email.
- Semantic layer, metric hay dimension định nghĩa sẵn kiểu Superset/Metabase.
- Kèm Metabase hoặc Superset thành container riêng; nhúng hoặc copy mã, asset của Metabase.
- Chia sẻ dashboard công khai, hoặc cho người không có quyền Query trên connection xem.
- Parity trên app desktop melaio-one trong spec này.

## Decisions

- 2026-12-14 · Người không có quyền Query trên connection có xem được dashboard không? → Assumed: không; dashboard chạy theo quyền của người xem.
- 2026-12-14 · Vẽ bằng gì? → Assumed: SVG tự vẽ như line chart trong Monitor; chỉ thêm ECharts (Apache-2.0) khi SVG không vẽ kịp 10k điểm trong 300 ms.
- 2026-12-14 · Dashboard làm cùng đợt với Chart không? → Assumed: FR-P3.3 để mức S, làm sau FR-P3.1 và FR-P3.2.
- 2026-12-14 · Có làm parity trên app desktop melaio-one không? → Assumed: chưa, để một spec riêng.
- 2026-12-14 · Ai xem được một dashboard? → Chủ dashboard chọn người xem (tài khoản hoặc role); mỗi ô chạy theo quyền Query của người xem.
- 2026-12-14 · Giá trị filter đưa vào query thế nào? → Bind native ở server: $n (PostgreSQL), ? (MySQL, SQLite), {name:String} (ClickHouse); Script MongoDB không làm ô dashboard được.
