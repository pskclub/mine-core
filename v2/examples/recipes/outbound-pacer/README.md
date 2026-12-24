---
title: ยิง API ภายนอกไม่ให้เกิน limit ของเขา
summary: คุมขาออกให้ไม่เกิน N ครั้งต่อวินาทีและ M ครั้งพร้อมกัน หยุดทั้งระบบเมื่อโดน 429 และนับรวมทุก pod ได้
group: external
tags: [rate limit, outbound, throttle, 429, Retry-After, quota, concurrency, pacer, จำกัดความถี่, โดนแบน]
uses: [core.ICache.Incr, core.ICache.WithPrefix, core.Error.WithRetryAfter, core.RetryAfterOf, core.Requester]
related: [requester, cache-counters, external-services]
---

คลังสินค้าให้เรียกได้ 10 ครั้งต่อวินาทีและพร้อมกันไม่เกิน 3 ครั้ง job ที่ไล่เช็กสต็อกห้าหมื่นรายการด้วย goroutine จะโดน 429 ในวินาทีแรก
การ retry อย่างเดียวไม่ช่วย เพราะทุกตัวยังยิงต่อระหว่างที่ตัวหนึ่งรอ ต้องมีจุดเดียวที่ทุก call เดินผ่าน

## โค้ด

### pacer ของ process

[pacer.go · pacer](./pacer.go#pacer)

### เมื่อมีหลาย pod
ปลายทางนับทั้งบัญชี ไม่ได้นับต่อ pod จึงนับรวมใน cache อีกชั้น `Incr` ตั้งอายุให้ counter ตอนสร้าง หน้าต่างเก่าจึงหายไปเอง
และเวลาที่ต้องหยุดหลัง 429 ก็แชร์กันทาง cache เช่นกัน

[pacer.go · cluster](./pacer.go#cluster)

### ใช้งาน
สร้างครั้งเดียวต่อ process เช่น `New("warehouse", 10, time.Second, 3)` เก็บเป็น field ของ [Module](../../../docs/modules.md) แล้วส่งให้ทุก call

[pacer.go · use](./pacer.go#use)

## จุดที่พลาดบ่อย
- สร้าง pacer ใน handler หรือใน service ที่เกิดใหม่ทุก request: แต่ละตัวนับเอง เท่ากับไม่มี limit
- ปล่อยเต็มโควตาทันทีที่ขึ้นวินาทีใหม่: หน้าต่างของเขากับเราเริ่มไม่ตรงกัน ชุดท้ายกับชุดต้นรวมเป็นสองเท่าในวินาทีเดียวของเขา
- โดน 429 แล้วรอเฉพาะ goroutine ที่โดน: ตัวอื่นยังยิงต่อ บางเจ้าขยายเวลาแบนให้
- ใช้ limit เต็มตัวเลขในสัญญา: ตั้งไว้ราว 80% เผื่อ retry และเครื่องมืออื่นที่ใช้บัญชีเดียวกัน
- ไม่มี redis: `Incr` ของ cache ที่ปิดอยู่คืน 0 เสมอ ตัวนับรวมจึงไม่มีผล ต้องหาร limit ด้วยจำนวน pod เอง
- ใช้ pacer ตัวเดียวกันทั้งงาน batch และหน้าที่ผู้ใช้รอ: batch กินคิวหมด แยกเป็นสองตัวแล้วแบ่ง limit กัน

## ทดสอบ
`testing/synctest` ทำให้เวลาเดินทันทีและแม่นยำ เทสต์ที่รอ 30 วินาทีจึงจบในไม่กี่มิลลิวินาที

[pacer_test.go · pace](./pacer_test.go#pace)

[pacer_test.go · throttled](./pacer_test.go#throttled)

[pacer_test.go · cluster](./pacer_test.go#cluster)
