---
id: US-P2.1.1
title: Chặn read-only bằng setting readonly của ClickHouse
fr: FR-P2.1
persona: USER
priority: M
touches: [internal/dbc/chquery.go, internal/dbc/risk.go, internal/api/db.go]
status: todo
---
# US-P2.1.1 — Chặn read-only bằng setting readonly của ClickHouse

## User story

Là admin của db-server, tôi muốn profile read-only được chính ClickHouse chặn ghi và DDL, để không câu lệnh nào lọt qua được bộ phân tích câu lệnh mà vẫn ghi vào dữ liệu.

## Acceptance criteria

- [ ] **AC1** Profile read-only chạy INSERT hoặc ALTER TABLE … DELETE: ClickHouse trả lỗi readonly và UI hiện đúng thông báo đó
- [ ] **AC2** Profile read-only chạy SELECT và EXISTS TABLE: query chạy bình thường, không bị chặn là "unknown"
- [ ] **AC3** Profile writable chạy query: server không gửi kèm setting readonly

## Implementation notes

## Required tests
