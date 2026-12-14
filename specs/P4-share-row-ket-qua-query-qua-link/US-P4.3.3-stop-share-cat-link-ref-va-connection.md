---
id: US-P4.3.3
title: Stop share cắt link ref và connection
fr: FR-P4.3
persona: USER
priority: S
after: [US-P4.3.2]
touches: [internal/api, internal/dbsession, web/src/screens, internal/session, AGENTS.md]
status: done
---
# US-P4.3.3 — Stop share cắt link ref và connection

## User story

As a sharer, I want Stop share on a ref link to revoke it and close the connection it holds, so that nobody can run my query again after I stop it.

## Acceptance criteria

- [x] **AC1** Bấm Stop share: link trả 404 ngay ở lượt mở kế tiếp
- [x] **AC2** Sau Stop share: handle DB mà link đó giữ được đóng và connection biến mất khỏi danh sách session
- [x] **AC3** Đang có người xem trang ref lúc bấm Stop: lần refresh tiếp theo của họ nhận 404
- [x] **AC4** Bật share lại cùng query: sinh ra token mới, token cũ vẫn 404

## Implementation notes

## Required tests
