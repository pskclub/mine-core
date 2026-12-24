---
title: ใช้ตารางเป็นคิวงานให้ worker หลายตัวช่วยกันทำ
summary: คิวในตาราง postgres ที่หลาย pod หยิบพร้อมกันได้โดยไม่ซ้ำ มี priority, retry ที่เว้นระยะเพิ่ม และพักงานที่ทำไม่สำเร็จไว้ให้คนดู
group: jobs
tags: [queue, SKIP LOCKED, FOR UPDATE, lease, retry, backoff, priority, dead letter, worker, คิวงาน, หยิบงานซ้ำ]
uses: [core.DBTransaction, repository.Repo.Clauses, repository.Repo.Updates, repository.Repo.Delete, core.ICronjobContext.IsStopping, core.JobDef, core.Recover]
related: [jobs-patterns, jobs-running, database-context-transactions-nesting]
---

มีใบแจ้งหนี้หลายหมื่นใบรอสร้าง PDF ใบที่ลูกค้ากดรออยู่ต้องได้ก่อน และต้องช่วยกันทำหลาย pod ถ้าแต่ละตัว `SELECT` แถวที่ยังไม่ทำแล้วค่อย `UPDATE` สองตัวจะได้แถวเดียวกัน ถ้าใส่ `FOR UPDATE` เฉยๆ ทุกตัวจะยืนรอแถวแรกแถวเดียว

[JobRunner](../../../docs/jobs.md) มีคิวของตัวเองอยู่แล้ว และพอสำหรับงานส่วนใหญ่ ทำตารางเองเมื่อ "รายการที่ต้องทำ" เป็นข้อมูลที่ต้องจัดการ: ต้องมีแถวเดียวต่อหนึ่งใบ ต้องเรียงตามความด่วน หรือต้องเปิดดูว่าใบไหนค้างเพราะอะไร

## โค้ด

### ตาราง

[queue.go · model](./queue.go#model)

### ใส่คิว และหยิบงาน

[queue.go · claim](./queue.go#claim)

### ปิดงาน
แต่ละครั้งที่หยิบได้ `claim_id` ใหม่ worker ที่ช้าจนหมด lease จึงเขียนทับผลของคนที่มารับช่วงต่อไม่ได้

[queue.go · settle](./queue.go#settle)

### job ที่ไล่ทำจนหมดคิว

[queue.go · drain](./queue.go#drain)

ลงทะเบียน: `sc.Add(DrainDef(), Drain(4, renderPDF))` จำนวน worker รวมทุก pod ต้องไม่เกินจำนวน connection ที่ฐานข้อมูลให้ได้

## จุดที่พลาดบ่อย
- ลืม `SKIP LOCKED`: worker ทุกตัวรอแถวเดียวกัน เพิ่ม pod แล้วไม่เร็วขึ้น
- ทำงานจริงใน transaction ที่หยิบงาน: ล็อกและ connection ถูกถือไว้ตลอดเวลาที่สร้าง PDF หยิบให้จบก่อนแล้วค่อยทำ
- นับ attempts ตอนล้มเหลวแทนตอนหยิบ: ใบที่ทำให้ pod memory เต็มไม่เคยรายงานว่าล้ม จึงถูกหยิบวนและฆ่า pod ไปเรื่อยๆ
- lease สั้นกว่าเวลาทำงาน: อีกตัวหยิบไปทำซ้ำทั้งที่ตัวแรกยังไม่เลิก ให้ timeout ของงานสั้นกว่า lease เสมอ
- คิดว่าแถวหนึ่งถูกทำครั้งเดียวแน่นอน: worker ตายหลังทำเสร็จแต่ก่อนปิดงาน แถวจะกลับมาใหม่ ตัวงานต้องทำซ้ำได้
- ไม่มีใครดูแถว `parked`: ตั้ง alert จาก `SELECT count(*) ... WHERE state = 'parked'` แล้วสั่งทำใหม่ด้วย `Enqueue`

## ทดสอบ
sqlite ไม่มี row lock และ GORM ตัด `FOR UPDATE` ออกให้เอง เทสต์บน sqlite จึงพิสูจน์ได้เฉพาะตรรกะของคิว ส่วนการหยิบพร้อมกันต้องรันกับ postgres ด้วย `TEST_DATABASE_URL` ([Testing: database](../../../docs/testing-database.md))

[queue_test.go · together](./queue_test.go#together)

[queue_test.go · parked](./queue_test.go#parked)

[queue_test.go · postgres](./queue_test.go#postgres)
