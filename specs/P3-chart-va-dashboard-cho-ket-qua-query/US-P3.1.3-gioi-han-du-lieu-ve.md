---
id: US-P3.1.3
title: Giới hạn dữ liệu vẽ
fr: FR-P3.1
persona: USER
priority: M
after: [US-P3.1.1]
touches: [web/src/components]
status: todo
---
# US-P3.1.3 — Giới hạn dữ liệu vẽ

## User story

As a user, I want the chart to stay fast on large results and tell me when it shows only part of the data, so that the screen never hangs on a big ClickHouse result.

## Acceptance criteria

- [ ] **AC1** Kết quả 10.000 dòng: chart vẽ xong dưới 300 ms trên máy dev
- [ ] **AC2** Kết quả vượt giới hạn số điểm vẽ: chart hiện nhãn cho biết chỉ vẽ N dòng đầu và gợi ý gom nhóm

## Implementation notes

## Required tests
