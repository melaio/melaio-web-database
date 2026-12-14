---
id: P5
title: Transform kết quả query bằng biểu thức theo bảng
status: approved
---
# P5 — Transform kết quả query bằng biểu thức theo bảng

Admin gắn biểu thức CEL vào một bảng của một connection SQL: thêm cột tính toán và một điều kiện lọc row. Server áp các biểu thức này lên kết quả query (API-DB-EXEC) và lên file export, nên ai query bảng đó cũng nhận dữ liệu đã transform mà không phải sửa SQL. CEL không có vòng lặp, không truy cập mạng hay file, và có giới hạn chi phí. Trước đó, sửa lỗ hổng của JS filter Kafka đang chạy trên goja: nâng goja lên bản đã vá và recover khi engine panic. Transform không phải lớp bảo mật: người có quyền query vẫn đọc được dữ liệu gốc bằng cách đổi SQL.

## Functional requirements

### FR-P5.1 Vá JS filter của Kafka scan

- [US-P5.1.1](US-P5.1.1-va-js-filter-cua-kafka-scan.md) (M)

### FR-P5.2 Admin tạo cột tính toán bằng CEL cho một bảng

- [US-P5.2.1](US-P5.2.1-admin-tao-cot-tinh-toan-bang-cel-cho-mot-bang.md) (M)
- [US-P5.2.2](US-P5.2.2-admin-dat-dieu-kien-loc-row-cho-mot-bang.md) (S)

### FR-P5.3 Áp transform trong API-DB-EXEC

- [US-P5.3.1](US-P5.3.1-ap-transform-trong-api-db-exec.md) (M)
- [US-P5.3.2](US-P5.3.2-export-ap-cung-transform.md) (S)
- [US-P5.3.3](US-P5.3.3-gioi-han-chi-phi-va-audit-transform.md) (S)
- [US-P5.3.4](US-P5.3.4-man-hinh-quan-ly-transform.md) (S)

## Non-functional requirements

## Out of scope

- JavaScript chạy trên server (goja) cho transform
- Che dữ liệu theo role (dynamic masking)
- Transform chạy trong browser (Web Worker)
- Engine không phải SQL: MongoDB, Redis, Elasticsearch, S3, Kafka
- Hàm gộp (aggregate) qua nhiều row
- Parity trên app desktop melaio-one

## Decisions

- 2026-12-14 · Approved by duke · spec_hash 728064efaf9f
