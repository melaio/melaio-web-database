---
id: US-P2.3.4
title: Mở Explain từ một dòng History
fr: FR-P2.3
persona: USER
priority: C
after: [US-P2.3.1]
touches: [web/src/screens/DatabaseMonitor.tsx, web/src/lib/explain.ts]
status: todo
---
# US-P2.3.4 — Mở Explain từ một dòng History

## User story

Là dev, tôi muốn từ một dòng History mở thẳng Explain của query đó, kèm danh sách skipping index đã dùng, để biết vì sao query chậm.

## Acceptance criteria

- [ ] **AC1** Bấm Explain trên một dòng SELECT: mở plan JSON có indexes giống chạy EXPLAIN thủ công
- [ ] **AC2** Dòng History có used_data_skipping_indices: tên các index đó hiện trong chi tiết dòng

## Implementation notes

## Required tests
