---
title: งานที่ห้ามรันซ้อนกัน ทั้งใน pod เดียวและหลาย pod
summary: ให้ job รันทีละตัวทั้ง cluster เลือกได้ว่าตัวที่มาทีหลังจะข้ามหรือรอ และยังถูกต้องเมื่อมีสองตัวหลุดมาพร้อมกัน
group: jobs
tags: [รันซ้อน, ส่งเมลซ้ำ, singleton job, MaxConcurrent, ConcurrencySkip, ConcurrencyEnqueue, หลาย replica, redis limiter, distributed lock, lease, idempotent, race condition]
uses: [core.JobDef, core.ConcurrencySkip, core.NewRedisLimiter, core.WithJobLimiter, repository.Affected.Update, core.ICache.Lock, core.ILock.Extend, core.WithLock, core.ErrLockLost]
related: [jobs-running, cache-locks, scheduler, lifecycle]
---

job ส่งเมลเตือนใบแจ้งหนี้รันทุก 5 นาที วันที่ mail server ช้า รอบก่อนยังไม่จบแต่รอบใหม่เริ่มแล้ว ลูกค้าได้เมลสองฉบับ
ตั้ง `MaxConcurrent: 1` แล้วก็ยังเกิด เพราะค่าเริ่มต้นนับแยกแต่ละ pod
ทางที่ใช้ได้จริงมีสองชั้น: limit ทำให้ซ้อนกันน้อยลง ส่วนงานที่ทำซ้ำแล้วไม่เสียหายคือตัวที่กันได้จริง

## โค้ด

### ชั้นที่ 1: จำกัดให้รันทีละตัวทั้ง cluster

[reminder.go · limit](./reminder.go#limit)

เลือกว่าตัวที่มาทีหลังจะเป็นอย่างไร:

| `Concurrency` | ตัวที่มาทีหลัง | เหมาะกับ |
|---|---|---|
| `ConcurrencySkip` | จบเป็น `skipped` ทันที | งานตามเวลาที่รอบหน้าเก็บต่อได้ |
| `ConcurrencyEnqueue` (ค่าเริ่มต้น) | รอคิวแล้วรันทีหลัง | งานที่แต่ละ run มีของตัวเองและห้ามหาย |
| `ConcurrencyReplace` | ยกเลิกตัวที่รันอยู่แล้วขึ้นแทน | สร้างใหม่ทั้งชุด เอาผลล่าสุด |

### ชั้นที่ 2: จองทีละแถวด้วย UPDATE

สองตัวอ่านใบเดียวกันได้ แต่ `UPDATE ... WHERE reminded_at IS NULL` ที่เรียกผ่าน `Affected()` ตอบ 1 ให้แค่คนเดียว

[reminder.go · claim](./reminder.go#claim)

จองก่อนส่งแปลว่า ถ้า process ตายตรงกลาง ใบนั้นจะไม่ได้เมล งานเตือนรับได้
งานเงินต้องส่ง idempotency key ให้ปลายทางด้วย ดู [สร้างแบบไม่ซ้ำ](../idempotent-create/README.md)

### กันข้าม job หรือข้าม service ด้วย lock

limit ผูกกับชื่อ job ถ้าสิ่งที่ต้องกันคือของที่หลาย job ใช้ร่วมกัน ให้ใช้ lock ของ cache
`core.WithLock` สั้นกว่าและพอเมื่องานจบภายใน lease แน่นอน งานที่ยาวกว่านั้นต้องถือ lock เองเพื่อเรียก `Extend`

[reminder.go · lock](./reminder.go#lock)

## จุดที่พลาดบ่อย

- ตั้ง `ConcurrencySkip` โดยไม่ตั้ง `MaxConcurrent`: ไม่มี limit ให้ชน จึงรันซ้อนได้ไม่จำกัด
- ใช้ `ConcurrencyEnqueue` กับ cron ที่ถี่กว่าเวลาทำงาน: คิวยาวขึ้นเรื่อยๆ ไม่มีวันหมด
- คิดว่า limit แปลว่าทำครั้งเดียวต่อรอบ: ถ้าตัวแรกจบก่อนตัวที่สองเริ่ม ก็รันครบทั้งสองตัว ให้ [scheduler มี replica เดียว](../../../docs/cache-locks.md#cron-once-per-tick)
- ตั้ง lease สั้นกว่างาน: lock หมดอายุกลางทางแล้วคนอื่นเข้ามา โดยที่ตัวเดิมไม่รู้จนกว่าจะเรียก `Extend`
- ถือ lock ด้วย ctx ของ run: เมื่อ run ถูกยกเลิก คำสั่ง `Unlock` ไปไม่ถึง redis และ lock ค้างจนหมด lease รวมถึงใน `core.WithLock` ให้ส่ง cache ที่ผูกกับ `context.WithoutCancel(ctx)`
- ลืมตั้ง `CACHE_*`: cache ที่ปิดอยู่ให้ lock กับทุกคนเสมอ และ `NewRedisLimiter` คืน error ซึ่งควรทำให้ boot ไม่ขึ้น

## ทดสอบ

limiter ตัวเดียวที่ใช้ร่วมกันสอง runner แทน redis ได้ใน test

[reminder_test.go · pods](./reminder_test.go#pods)

[reminder_test.go · claim](./reminder_test.go#claim)

[reminder_test.go · lease](./reminder_test.go#lease)
