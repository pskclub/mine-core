---
title: เดินตารางหลายล้านแถวใน job ที่หยุดแล้วทำต่อได้
summary: อ่านและแก้ตารางใหญ่ทีละก้อนด้วย id แทน OFFSET จำจุดที่ทำถึงไว้ใน database และหยุดได้ทุกเมื่อโดยไม่ต้องเริ่มใหม่จากศูนย์
group: data
tags: [ตารางใหญ่, backfill, เติมข้อมูลย้อนหลัง, keyset pagination, cursor, OFFSET ช้า, batch, checkpoint, ทำต่อจากที่ค้าง, resume, memory, OOM, timeout, uuid]
uses: [core.JobRegistry.Register, core.DBTransaction, core.ICronjobContext.Progress, repository.Repo.FindAll, repository.Repo.Limit, repository.Repo.UpdateColumn, repository.Repo.Upsert, repository.OnConflict, repository.Repo.FindOneOrInit]
related: [jobs-patterns, repository-writes, database-pagination, performance]
---

เพิ่ม column ใหม่ให้ตารางบทความที่มีหลายล้านแถว แล้วต้องคำนวณค่าย้อนหลังให้ครบทุกแถว
`FindAll()` รวดเดียวทำให้ memory หมด ส่วน `OFFSET` ช้าลงทุกหน้าเพราะ database ต้องอ่านแถวก่อนหน้าทิ้งใหม่ทุกครั้ง และถ้ามี deploy กลางทาง งานที่ไม่ได้จดว่าทำถึงไหนก็ต้องเริ่มใหม่ทั้งหมด

## โค้ด

### เดินทีละก้อนด้วย id ตัวสุดท้าย

`id > ?` คู่กับ `Order("id")` ใช้ primary key กระโดดไปจุดที่ค้างได้ทันที ก้อนที่หนึ่งหมื่นจึงเร็วเท่าก้อนแรก และ memory ใช้แค่หนึ่งก้อน ไม่ว่าตารางจะใหญ่แค่ไหน

[walk.go · walk](./walk.go#walk)

### เขียนงานกับ checkpoint ใน transaction เดียว

ถ้า process ตายระหว่างก้อน ทั้งแถวที่แก้และ checkpoint จะย้อนกลับไปด้วยกัน จึงไม่มีก้อนที่ถูกข้ามหรือนับซ้ำ

[walk.go · batch](./walk.go#batch)

### ลงทะเบียนเป็น job

attempt ที่หมดเวลานับเป็น fail แล้วถูก retry ซึ่งจะเดินต่อจาก checkpoint
ส่วน run ที่ถูกหยุดเพราะ deploy กลับเข้าคิวเอง (ต้องใช้ [store แบบ SQL](../../../docs/jobs-store.md#durable-runs-sql) คิวใน memory หายไปพร้อม process)

[walk.go · job](./walk.go#job)

## จุดที่พลาดบ่อย

- ใช้ `Where("id > ?", "")` กับก้อนแรก: บน sqlite ผ่าน แต่ column ชนิด `uuid` ของ postgres ปฏิเสธค่าว่าง และ repository ตอบกลับมาเป็น `NOT_FOUND` ให้ใส่เงื่อนไขเฉพาะเมื่อมี cursor แล้ว
- ไม่ตั้ง `Timeout`: ค่าเริ่มต้นคือ 5 นาที งานยาวจะถูกตัดกลางทางทุกครั้ง
- แก้แถวด้วย `Update` ตรงๆ: `updated_at` ของทุกบทความกลายเป็นวันนี้ ทั้งที่ไม่มีใครแก้ งาน backfill ให้ใช้ `UpdateColumn` หรือ `UpdateColumns` ซึ่งข้าม hook ของ model ด้วย
- เรียงด้วย `created_at` อย่างเดียว: แถวที่เวลาเท่ากันตรงรอยต่อของก้อนถูกข้าม ต้องเรียงด้วยค่าที่ไม่ซ้ำ
- ลืมข้อมูลที่เข้ามาระหว่างเดิน: แถวใหม่ที่ id อยู่ก่อนจุดที่ผ่านไปแล้วจะไม่ถูกแตะ ให้ deploy โค้ดที่เขียนค่าใหม่ตอน insert ก่อน แล้วค่อยเริ่มเดิน
- `FindInBatches` ก็เดินด้วย primary key เหมือนกันและพอสำหรับงานสั้น แต่ไม่มีที่จำว่าทำถึงไหน

ถ้าแต่ละแถวต้องเรียกระบบภายนอกหรือ retry แยกกันได้ ใช้ [ตารางเป็นคิวงาน](../work-queue-table/README.md) แทน

## ทดสอบ

ยกเลิกหลังก้อนที่สอง แล้วรันใหม่ แถวที่ทำไปแล้วต้องไม่ถูกแตะซ้ำ

[walk_test.go · resume](./walk_test.go#resume)
