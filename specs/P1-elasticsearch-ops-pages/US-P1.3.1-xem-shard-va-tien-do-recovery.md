---
id: US-P1.3.1
title: Xem shard và tiến độ recovery
fr: FR-P1.3
persona: USER
priority: C
touches: [web/src/screens/Elastic.tsx]
status: built
---
# US-P1.3.1 — Xem shard và tiến độ recovery

## User story

As a user with browse access, I want a Shards view (per index and for the whole cluster) showing each shard's node, primary or replica, state and size, and the progress of shards that are recovering or relocating, so that I can tell why a cluster is yellow or red.

## Acceptance criteria

- [ ] **AC1** Trong lúc một replica đang khôi phục, Shards view hiện shard đó với state RECOVERING hoặc INITIALIZING và phần trăm tiến độ lấy từ _cat/recovery.
- [ ] **AC2** Lọc theo một index thì chỉ còn các shard của index đó.
- [ ] **AC3** Shard chưa được gán hiện lý do unassigned.reason giống trang Cluster.

## Implementation notes

## Required tests
