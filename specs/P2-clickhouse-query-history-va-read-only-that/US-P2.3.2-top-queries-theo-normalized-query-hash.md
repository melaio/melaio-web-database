---
id: US-P2.3.2
title: Top queries theo normalized_query_hash
fr: FR-P2.3
persona: USER
priority: S
after: [US-P2.3.1]
touches: [internal/dbc/chmonitor.go, web/src/screens/DatabaseMonitor.tsx]
status: todo
---
# US-P2.3.2 — Top queries theo normalized_query_hash

## User story

Là DBA, tôi muốn gom các query giống nhau (chỉ khác giá trị literal) và xếp theo tổng thời gian, bộ nhớ hoặc số lần lỗi, để biết nên tối ưu query nào trước.

## Acceptance criteria

- [ ] **AC1** Chạy cùng một câu SELECT với ba giá trị literal khác nhau: Top queries hiện một dòng có count bằng 3
- [ ] **AC2** Đổi tiêu chí xếp sang memory: dòng có peak memory lớn nhất nằm đầu bảng

## Implementation notes

## Required tests
