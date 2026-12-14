---
id: US-P2.1.2
title: Desktop giữ read-only cho ClickHouse
fr: FR-P2.1
persona: USER
priority: S
after: [US-P2.1.1]
touches: [melaio-one/internal/dbc/readonly.go]
status: todo
---
# US-P2.1.2 — Desktop giữ read-only cho ClickHouse

## User story

Là người dùng app desktop, tôi muốn bật read-only cho một connection ClickHouse cũng được chặn phía server như bản web, để hai bản hoạt động giống nhau.

## Acceptance criteria

- [ ] **AC1** Bật read-only cho connection ClickHouse trên desktop: không còn lỗi ErrNoSessionReadOnly, INSERT sau đó bị ClickHouse từ chối

## Implementation notes

## Required tests
