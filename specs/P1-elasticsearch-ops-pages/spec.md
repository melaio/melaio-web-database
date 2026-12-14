---
id: P1
title: Elasticsearch ops pages
status: approved
---
# P1 — Elasticsearch ops pages

Đưa vào màn Elasticsearch của melaio-db-server các tác vụ vận hành mà team hiện phải gõ REST trong Console: snapshot và repository, index template, và xem shard kèm tiến độ recovery. Danh sách lấy theo những gì Elasticvue (GUI ES mã nguồn mở, MIT) có mà bên mình chưa có. Mỗi tác vụ chạy qua endpoint API-DB-ES-REQUEST sẵn có nên tuân theo phân quyền hiện tại: thao tác đọc cần quyền browse, thao tác ghi cần quyền write. Thao tác không hoàn tác được thì phải xác nhận trước khi chạy. Điểm khác biệt so với Elasticvue là bản web dùng chung cho team, có phân quyền và secret lưu phía server.

## Functional requirements

### FR-P1.1 Xem repository và snapshot

- [US-P1.1.1](US-P1.1.1-xem-repository-va-snapshot.md) (M)
- [US-P1.1.2](US-P1.1.2-tao-khoi-phuc-va-xoa-snapshot.md) (S)

### FR-P1.2 Xem index template

- [US-P1.2.1](US-P1.2.1-xem-index-template.md) (M)
- [US-P1.2.2](US-P1.2.2-tao-sua-va-xoa-index-template.md) (S)

### FR-P1.3 Xem shard và tiến độ recovery

- [US-P1.3.1](US-P1.3.1-xem-shard-va-tien-do-recovery.md) (C)

## Non-functional requirements

## Out of scope

- Quản lý user và role của Elasticsearch: phần này chồng lấn với phân quyền của chính db-server.
- Cluster tools như drain node, allocation filter, disk watermark, index block, shard reroute.
- Snapshot lifecycle policy (SLM) và tính năng riêng của OpenSearch.
- Sao chép giao diện, asset hay mã của Elasticvue: chỉ tham khảo luồng thao tác, vẽ lại theo design system của Melaio.

## Decisions

- 2026-12-14 · Approved by duke · spec_hash 42891757e538
