---
title: ต่อฐานข้อมูลที่สองสำหรับรายงาน
summary: ให้รายงานหนักไปอ่านจากอีกฐานหนึ่ง คัดลอกข้อมูลไปให้โดยไม่ซ้ำไม่หาย และไม่ทำให้ service ล่มเมื่อฐานรายงานล่ม
group: data
tags: [สองฐานข้อมูล, multiple databases, read replica, reporting, ฐานรายงาน, legacy database, DBS, WithSQL, read after write, replication lag, distributed transaction, health check]
uses: [core.WithSQL, core.IContext.DBS, core.NewDatabase, repository.NewWithDB, repository.Repo.UpsertInBatches, repository.OnConflict, core.DBTransaction, core.AppHealthChecks, core.HealthOptions]
related: [database-connections, database-context-transactions-reference, health, performance]
---

หน้ารายงานยอดขายรวมข้อมูลทั้งปี ถ้าอ่านจากฐานเดียวกับที่รับออเดอร์ ลูกค้าจะรู้สึกช้าทุกครั้งที่มีคนเปิดรายงาน
พอแยกไปอีกฐานหนึ่งจะเจอปัญหาใหม่สามเรื่อง: ข้อมูลที่เพิ่งเขียนยังไม่อยู่ในรายงาน transaction ไม่ครอบสองฐาน และฐานรายงานล่มแล้วลาก service ทั้งตัวลงไปด้วย

## โค้ด

### เปิด connection ที่สอง

`core.NewDatabase` อ่าน `DB_*` ได้ชุดเดียว ตรงนี้จึงส่ง config เดิมที่เปลี่ยนแค่ DSN เข้าไป
ฐานที่สองจึงได้ logger, เวลา UTC และการแปลง error แบบเดียวกับฐานแรก

[reporting.go · open](./reporting.go#open)

ประกอบตอน boot แล้ว `App` เป็นคนปิดให้ทั้งสอง connection:

```go
app, err := core.NewApp(env,
    core.WithSQL("default", primary),
    core.WithSQL(seconddatabase.Reporting, reporting),
)
core.RegisterHealthRoutes(e, seconddatabase.HealthOptions(app))
```

### อ่านรายงาน

[reporting.go · report](./reporting.go#report)

### คัดลอกข้อมูลข้ามฐาน

ออเดอร์จำไว้เองว่าถูกคัดลอกแล้วหรือยัง ถ้าฐานรายงานล่มหนึ่งชั่วโมง รอบถัดไปจะตามเก็บให้ครบ
ลงทะเบียนเป็น job ที่ตั้ง `MaxConcurrent: 1`

[reporting.go · copy](./reporting.go#copy)

ถ้าฐานที่สองเป็น read replica ที่ database sync ให้เอง ไม่ต้องมีส่วนนี้ และบน postgres เติม `default_transaction_read_only=on` ใน DSN เพื่อให้การเขียนที่หลงไปฐานนั้นเป็น error ทันที

### ฐานรายงานล่ม ร้านต้องยังขายได้

[reporting.go · health](./reporting.go#health)

## จุดที่พลาดบ่อย

- ส่ง `ctx.DBS("ชื่อที่ไม่ได้ลงทะเบียน")` ให้ `repository.NewWithDB`: ได้ `nil` แล้วมันหันไปใช้ `default` แทนเงียบๆ query หนักจึงกลับมาอยู่ที่ฐานหลัก
- สร้างออเดอร์แล้วอ่านกลับจากฐานรายงานทันที: ข้อมูลยังไม่ถึง ให้อ่านกลับจาก `default` เสมอ
- เขียนสองฐานใน `core.DBTransaction` เดียว: ครอบแค่ `default` ถ้า rollback ข้อมูลอีกฐานยังอยู่
- ทำเครื่องหมายว่าคัดลอกแล้วก่อนคัดลอกจริง: process ตายตรงกลางแล้วแถวนั้นหายจากรายงานตลอดไป ต้องคัดลอกก่อนเสมอ
- ใช้ health check แบบ default: SQL ทุก connection เป็น critical ฐานรายงานล่มแล้ว readiness ตอบ 503 ทุก pod พร้อมกัน
- ลืมนับ pool ที่สอง: จำนวน connection รวมคือผลบวกของทุก pool คูณจำนวน replica ดู [Connection pool](../../../docs/database-connections.md#the-pool)

## ทดสอบ

`coretest.NewDB` สร้างฐานที่สองแยกจากฐานหลักจริงๆ จึงเห็นความหน่วงและเรื่อง rollback ได้ใน test

[reporting_test.go · lag](./reporting_test.go#lag)

[reporting_test.go · rollback](./reporting_test.go#rollback)

[reporting_test.go · health](./reporting_test.go#health)
