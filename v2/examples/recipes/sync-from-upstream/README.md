---
title: sync ข้อมูลจาก API อื่นแบบทำต่อจากที่ค้าง
summary: ดึงเฉพาะรายการที่เปลี่ยนมาทีละหน้า แล้วทำต่อจากหน้าล่าสุดได้เสมอ ไม่ว่าจะ deploy หรือปลายทางล่มกลางทาง
group: jobs
tags: [sync, cursor, checkpoint, incremental, pagination, upsert, ON CONFLICT, resume, cron, ดึงข้อมูล, ทำต่อจากเดิม]
uses: [core.JobDef, core.ICronjobContext.IsStopping, core.ICronjobContext.SetResult, core.DBTransaction, core.Requester, repository.Repo.Clauses, repository.Repo.CreateInBatches, repository.Repo.Upsert, repository.OnConflict]
related: [jobs-patterns, jobs-running, requester, repository-writes]
---

ร้านต้องมีสำเนาสินค้าจากระบบ catalog ที่มีเป็นแสนรายการ sync แบบดึงทั้งหมดทุกครั้งช้าและเริ่มใหม่จากศูนย์ทุกครั้งที่ deploy
จึงจำไว้ว่าอ่านถึงไหน (cursor) แล้วดึงเฉพาะที่เปลี่ยนหลังจากนั้น จุดที่พลาดง่ายคือลำดับ: บันทึก cursor ก่อนข้อมูล แล้วล้มระหว่างนั้น รายการในหน้านั้นหายไปถาวรโดยไม่มี error

## โค้ด

### ตาราง

[sync.go · models](./sync.go#models)

### job
แต่ละรอบเริ่มจาก cursor ที่บันทึกไว้ จึงไม่ต้องแยกว่าเป็นรอบแรก รอบ retry หรือรอบหลัง restart

[sync.go · job](./sync.go#job)

### บันทึกข้อมูลกับ cursor ใน transaction เดียว
upsert ของสินค้ามีเงื่อนไข `changed_at` เพื่อให้การอ่านหน้าเดิมซ้ำไม่มีผล และข้อมูลเก่าที่มาช้าไม่ทับของใหม่
เงื่อนไขแบบนี้ต้องเขียนด้วย `clause.OnConflict` ส่วน cursor ไม่มีเงื่อนไข จึงใช้ `Upsert` ได้
SQL ชุดนี้ใช้ได้ทั้ง postgres และ sqlite

[sync.go · store](./sync.go#store)

## จุดที่พลาดบ่อย
- บันทึก cursor แยกจากข้อมูล หรือบันทึกก่อน: ล้มตรงกลางเมื่อไร หน้านั้นไม่ถูกอ่านอีกเลย
- ใช้เวลาของเครื่องเราเป็น cursor (`updated_after=now()`): นาฬิกาสองฝั่งไม่ตรงกันก็ข้ามรายการ ใช้ค่าที่ปลายทางส่งมาเท่านั้น
- หน้าหนึ่งมี id ซ้ำสองครั้ง: postgres ตอบ `ON CONFLICT DO UPDATE command cannot affect row a second time` แต่ sqlite ผ่าน เทสต์จึงไม่เห็น
- คืน `nil` เมื่อถูกสั่งหยุด: run กลายเป็นสำเร็จทั้งที่ยังไม่ครบ คืน `c.Err()` แล้ว runner ส่งกลับเข้าคิวให้เองตอน deploy
- ตั้ง `MaxConcurrent: 1` แล้วคิดว่ากันข้าม pod ได้: ค่าปกตินับแยกแต่ละ process ต้องใช้ [redis limiter](../../../docs/jobs-running.md#cluster-wide-limits)
- รายการที่ปลายทางลบจริงไม่เคยโผล่ใน feed ของ "ที่เปลี่ยน": ขอ field แบบ `deleted` หรือมีรอบกวาดเทียบ id ทั้งหมดเป็นระยะ

## ทดสอบ
ปลายทางล่มที่หน้าสาม รอบถัดไปต้องถามต่อจากหน้าสาม ไม่ใช่เริ่มใหม่

[sync_test.go · resume](./sync_test.go#resume)

[sync_test.go · stop](./sync_test.go#stop)
