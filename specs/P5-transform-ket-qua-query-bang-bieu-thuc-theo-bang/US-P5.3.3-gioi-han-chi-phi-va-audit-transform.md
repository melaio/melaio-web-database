---
id: US-P5.3.3
title: Giới hạn chi phí và audit transform
fr: FR-P5.3
persona: ADMIN
priority: S
after: [US-P5.3.1]
touches: [internal/transform, internal/api]
status: done
---
# US-P5.3.3 — Giới hạn chi phí và audit transform

## User story

As an admin, I want transforms to be cost-bounded and audited, so that a slow expression can't stall queries and I can see which transform shaped a result.

## Acceptance criteria

- [x] **AC1** Transform áp trên 100000 row với 3 cột tính toán: thời gian thêm vào không quá 500 ms
- [x] **AC2** Biểu thức vượt giới hạn chi phí CEL: không lưu được, API trả 400
- [x] **AC3** Mỗi lần exec có áp transform: audit ghi id và version của transform

## Implementation notes

- 2026-12-14 · duke quyết định: AC4 cũ ("Màn hình quản lý transform ghi rõ transform không phải lớp bảo mật") được tách khỏi story này sang [US-P5.3.4](US-P5.3.4-man-hinh-quan-ly-transform.md), vì web chưa có màn hình quản lý transform nào (P5 chỉ làm API-DB-TRANSFORM-LIST/SAVE/DELETE).
- AC2: `check()` trong `internal/transform` ước lượng chi phí CEL (`Env.EstimateCost`), coi mỗi giá trị chỉ biết lúc chạy là dài tối đa `sizeHint` = 100 ký tự / phần tử. Biểu thức có ước lượng tối đa vượt `costLimit` (10 000) bị từ chối. Lúc chạy, `cel.CostLimit` vẫn chặn từng row.

## Required tests

## Decisions

- 2026-12-14 · AC4 của US-P5.3.3 yêu cầu "Màn hình quản lý transform ghi rõ transform không phải lớp bảo mật", nhưng web chưa có màn hình quản lý transform nào: P5 chỉ làm API-DB-TRANSFORM-LIST/SAVE/DELETE, không story nào làm màn hình. AC1–AC3 tôi làm được ngay. Làm gì với AC4? → Tách AC4 sang story khác
