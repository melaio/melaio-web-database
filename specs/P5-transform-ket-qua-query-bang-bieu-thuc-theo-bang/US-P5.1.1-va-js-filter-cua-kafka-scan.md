---
id: US-P5.1.1
title: Vá JS filter của Kafka scan
fr: FR-P5.1
persona: DEV
priority: M
touches: [go.mod, go.sum, pkgs/brokerc/kafka_scan.go, pkgs/brokerc/kafka_scan_test.go]
status: done
---
# US-P5.1.1 — Vá JS filter của Kafka scan

## User story

As a Melaio developer, I want the Kafka scan filter to run on a patched goja with bounded call depth and recovered panics, so that a hostile filter can neither escape the sandbox nor crash the server.

## Acceptance criteria

- [x] **AC1** go.mod dùng goja từ bản có commit 7ac5d30 trở về sau: go list -m ra bản 20261213 hoặc mới hơn
- [x] **AC2** Filter đệ quy vô hạn function f(n){return f(n+1)} f(0): message đó bị đếm là lỗi có chữ call stack, server không sập, scan chạy tiếp
- [x] **AC3** goja panic khi chạy filter trên một message: message đó bị đếm lỗi 'the filter crashed the script engine', message sau chạy trên runtime mới
- [x] **AC4** Các test TestScan* cũ vẫn pass, kể cả khi chạy với -race

## Implementation notes

## Required tests
