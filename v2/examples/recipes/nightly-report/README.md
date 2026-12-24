---
title: รายงานทุกคืนตี 2 ที่รันย้อนหลังด้วยมือได้
summary: สรุปยอดของเมื่อวานตามเวลาไทยทุกคืน retry เองเมื่อพลาด และสั่งทำวันเก่าซ้ำได้โดยไม่เกิดแถวซ้ำ
group: jobs
tags: [cron, ตั้งเวลา, ทุกวัน, รายงานรายวัน, Asia/Bangkok, timezone, เที่ยงคืน, ตัดวันผิด, retry, backoff, รันย้อนหลัง, upsert, progress]
uses: [core.RegisterJob, core.CronIn, core.ExponentialBackoff, core.JobRunner.Trigger, core.TriggerOptions, core.ICronjobContext.SetResult, repository.Repo.Upsert, repository.OnConflict, valid.StringField.AsTimeIn]
related: [scheduler, jobs-defining, jobs-operations, jobs-patterns]
---

ทุกเช้าทีมขายเปิดดูยอดของเมื่อวาน ตั้ง cron `0 2 * * *` แล้วบนเครื่องตัวเองถูกต้อง
แต่ container ใช้เวลา UTC งานจึงไปรันตอน 9 โมงเช้า และ "เมื่อวาน" ก็ตัดที่ 7 โมงเช้าแทนเที่ยงคืนไทย
พอตัวเลขผิดหนึ่งวัน ก็ไม่มีวิธีสั่งทำใหม่เฉพาะวันนั้น

## โค้ด

### ตั้งเวลาและ retry

`CronIn` ระบุ timezone ไว้กับ job เอง ไม่ขึ้นกับเครื่องที่รัน

[report.go · register](./report.go#register)

### วันไหน และวันเริ่มตรงไหน

ไม่ส่ง `date` แปลว่าเมื่อวาน ขอบของวันคำนวณเป็นเวลาไทย แล้วแปลงเป็น UTC ก่อนส่งให้ database

[report.go · day](./report.go#day)

### สรุปแล้วเขียนทับแถวของวันนั้น

วันเป็น primary key และ `Upsert` แก้แถวเดิมเมื่อวันนั้นมีอยู่แล้ว จึงรันซ้ำกี่ครั้งก็เหลือแถวเดียวที่เป็นตัวเลขล่าสุด

[report.go · report](./report.go#report)

### สั่งวันเก่าด้วยมือ

เรียกจาก route ของ admin หรือใช้ [Admin API ของ job](../../../docs/jobs-operations.md#admin-api) ส่ง `{"date":"2026-05-01"}` ก็ได้

[report.go · by-hand](./report.go#by-hand)

## จุดที่พลาดบ่อย

- ใช้ `core.Cron` เฉยๆ: อ่านตามเวลาของ process ซึ่งใน container ที่ไม่ได้ตั้ง `TZ` คือ UTC ไม่มี error ให้เห็น
- ใช้ `BETWEEN` หรือ `<= 23:59:59`: ตัวแรกนับออเดอร์ตอนเที่ยงคืนพอดีสองวัน ตัวหลังทำเศษวินาทีสุดท้ายหาย ใช้ `>= from AND < to`
- กด replay ของ run ที่ cron สร้าง: run นั้นไม่มี `date` จึงได้เมื่อวานของวันที่กด ไม่ใช่วันเดิม ให้สั่งด้วย `RunForDay`
- ใส่ค่าใน struct ก่อนแล้วค่อย `Scan`: field ที่ query ไม่ได้คืนมาถูกล้างเป็นค่าว่าง ทุกวันจะไปทับแถวเดียวกัน
- ปล่อยให้ parameter ผิด retry: การตรวจไม่ผ่านนับเป็น fail เหมือนกัน จึงลองใหม่ครบทุกครั้งโดยได้ผลเดิม งานที่คนสั่งเองให้ใช้ `MaxAttempts: 1`
- รัน scheduler หลาย replica: ทุกตัวสร้าง run ของตัวเอง งานนี้เขียนทับแถวเดิมจึงแค่ทำงานซ้ำ แต่งานที่ส่งเมลต้องดู [รันทีละตัว](../one-at-a-time/README.md)

## ทดสอบ

[report_test.go · boundary](./report_test.go#boundary)

[report_test.go · rerun](./report_test.go#rerun)

[report_test.go · schedule](./report_test.go#schedule)
