---
title: งานที่ต้องทำให้จบ แม้ผู้ใช้ปิดหน้าไปแล้ว
summary: ตัดเงินแล้วบันทึกผลให้ครบแม้ client หลุดกลางทาง และแยกงานที่ทำทีหลังได้ออกไปทำหลังตอบ
group: jobs
tags: [context canceled, client disconnect, WithoutCancel, background, goroutine, ตัดเงิน, ปิดหน้า, 499, fire and forget, graceful shutdown]
uses: [core.OutsideDBTransaction, core.IContext.WithContext, repository.Affected.Update, core.JobRunner.Trigger, core.RunnerService, core.RunService, core.Recover]
related: [context, jobs-operations, runner, database-context-transactions-nesting]
---

ผู้ใช้กดจ่ายเงินแล้วปิดแท็บ ใน v2 ทุกอย่างผูกกับ context ของ request ดังนั้นเมื่อ connection หลุด ทั้ง HTTP call ที่รอ
gateway และ query ถัดไปถูกยกเลิกพร้อมกัน ผลคือเงินอาจถูกตัดไปแล้วแต่ไม่มีใครบันทึก วิธีที่ถูกไม่ใช่ปิดการยกเลิกทั้งระบบ
แต่คือเลือกช่วงที่ "เริ่มแล้วต้องจบ" แล้วถอดเฉพาะช่วงนั้นออกมา

| งาน | ใช้ |
|---|---|
| ยังไม่มีผลอะไรเกิดขึ้น เช่น อ่านข้อมูล ตรวจสิทธิ์ | `ctx` เดิม ผู้ใช้ไปแล้วก็ควรหยุด |
| เริ่มแล้วต้องจบ และผู้ใช้รอคำตอบอยู่ | `Detach` ใน handler เดิม |
| ทำหลังตอบได้ และห้ามหาย เช่น ส่งใบเสร็จ | job |
| ทำหลังตอบได้ และหายได้ เช่น อุ่น cache | `Background` |

## โค้ด

### ถอดออกจาก request แต่ยังมีเวลาจำกัด
`context.WithoutCancel` เก็บค่าทุกอย่างที่ context พามา (request id, trace, App) แล้วทิ้งแค่การยกเลิก จึงต้องใส่เวลาจำกัดคืนเสมอ
ส่วน `core.OutsideDBTransaction` พาออกจาก transaction ที่อาจ rollback หรือจบไปก่อนงานนี้

[finish.go · detach](./finish.go#detach)

### เลือกจุดที่ถอยไม่ได้
ก่อนตัดเงินใช้ `ctx` ของ request ตามปกติ หลังจากนั้นใช้ตัวที่ถอดแล้วจนบันทึกเสร็จ ใบเสร็จไม่ต้องให้ผู้ใช้รอ จึงส่งเข้า job

[finish.go · pay](./finish.go#pay)

### งานเล็กที่หายได้
goroutine ที่ปล่อยทิ้งไว้มีปัญหาสองอย่าง: panic ในนั้นปิดทั้ง process และตอน shutdown ไม่มีใครรอมัน ตัวนี้แก้ทั้งสองข้อเมื่อส่งเข้า
`core.RunService(&background)` ของ [Runner](../../../docs/runner.md)

[finish.go · background](./finish.go#background)

## ตอน shutdown เกิดอะไรขึ้น

1. HTTP server หยุดรับ request ใหม่ แล้วรอ handler ที่ค้างอยู่ไม่เกิน 10 วินาที (`core.DefaultGracefulTimeout`) `finishLimit` จึงต้องสั้นกว่านั้น
2. `core.Runner` รอ job ที่กำลังทำ แล้วเรียก `Background.Stop` job ที่ยังไม่จบกลับเข้าคิว
3. ปิด connection เป็นขั้นสุดท้าย

service ที่เริ่มด้วย `StartHTTPServer` อย่างเดียวมีแค่ข้อ 1 กับ 3 ไม่มีใครรอ `Background` ให้

`terminationGracePeriodSeconds` ของ pod ต้องยาวกว่าทุกขั้นรวมกัน ไม่เช่นนั้น process ถูกฆ่ากลางทาง
job รอดจากการ restart เมื่อใช้ [SQL store](../../../docs/jobs-store.md) เท่านั้น คิวใน memory หายไปกับ process

## จุดที่พลาดบ่อย
- ใช้ `context.Background()` แทน `WithoutCancel`: request id กับ trace หายไป เวลามีปัญหาจึงไล่ไม่ได้ว่างานนี้มาจาก request ไหน
- `WithoutCancel` โดยไม่ใส่ timeout: gateway ที่ไม่ตอบทำให้ goroutine ค้างไปเรื่อยๆ และไม่มีใครยกเลิกได้
- เรียก `WithoutCancel` จาก ctx ใน `DBTransaction` ตรงๆ: ยังติด transaction เดิมไปด้วย พอ transaction จบ ทุก query หลังจากนั้นล้ม
- ถอดการยกเลิกออกจากทุก route ด้วย middleware: หน้า search หนักๆ ที่ผู้ใช้ปิดไปแล้วยังกินฐานข้อมูลต่อจนจบ
- เขียนผ่าน ctx ที่ถอดแล้วไปยังแถวที่ transaction เดิมล็อกอยู่: เป็นคนละ connection จึงรอกันเองจนหมดเวลา
- คืนสถานะเป็น `unpaid` เมื่อ gateway timeout: ไม่มีใครรู้ว่าตัดเงินไปหรือยัง ปล่อยเป็น `paying` แล้วให้ job ไปถามผลจาก gateway

## ทดสอบ
เทสต์นี้ตัดการเชื่อมต่อจริงระหว่างที่ gateway กำลังทำงาน แล้วเช็กว่าผลยังถูกบันทึก ถ้าเอา `Detach` ออก เทสต์จะไม่ผ่าน

[finish_test.go · hangup](./finish_test.go#hangup)

[finish_test.go · background](./finish_test.go#background)
