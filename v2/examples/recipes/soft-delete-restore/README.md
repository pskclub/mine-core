---
title: ถังขยะที่กู้คืนได้ และลบจริงเมื่อครบกำหนด
summary: ลบแล้วกู้คืนได้ ใช้รหัสเดิมซ้ำได้หลังลบ และล้างถังขยะเองเมื่อเกิน 30 วัน โดยไม่ชน unique index
group: data
tags: [soft delete, ถังขยะ, trash, กู้คืน, restore, ลบถาวร, purge, retention, partial unique index, รหัสซ้ำหลังลบ, deleted_at, Unscoped]
uses: [repository.Repo.Unscoped, repository.Repo.Affected, repository.Affected.Delete, repository.Affected.HardDelete, repository.Repo.Update, core.PageOptions.DefaultOrder, repository.Repo.Pagination, repository.Repo.Pluck, errmsgs.DuplicateKey, errmsgs.IsNotFoundError]
related: [repository-recipes, repository-writes, migrations, validation]
---

ผู้ดูแลลบห้องประชุมผิดห้องแล้วอยากได้คืน ใส่ `gorm.DeletedAt` แล้วลบกับกู้คืนได้ทันที
แต่ไม่นานจะมีคนสร้างห้องรหัสเดิมไม่ได้ เพราะแถวที่ลบไปยังอยู่ใน unique index และถังขยะก็โตขึ้นเรื่อยๆ โดยไม่มีใครล้าง

## โค้ด

### Unique เฉพาะแถวที่ยังอยู่

[room.go · model](./room.go#model)

tag `where:` มีผลกับ `AutoMigrate` ใน test เท่านั้น บน production ให้เขียนใน migration เอง:

```sql
CREATE UNIQUE INDEX rooms_code_live ON rooms (code) WHERE deleted_at IS NULL;
```

partial index ใช้คำสั่งนี้ได้ทั้ง postgres และ sqlite test จึงพิสูจน์กฎนี้ได้จริง ส่วน MySQL ไม่มี partial index

### ลบ ดูถังขยะ กู้คืน

`trash()` เป็นที่เดียวที่ใช้ `Unscoped` query อื่นทั้ง service จึงไม่มีทางเผลอเห็นห้องที่ลบแล้ว
ตอนกู้คืนให้ index เป็นคนตัดสินว่ารหัสถูกใช้ไปหรือยัง

[room.go · restore](./room.go#restore)

### ล้างถังขยะทีละก้อน

ลงทะเบียน `PurgeTrashJob` เป็น job วันละครั้ง เวลาตัดเป็น parameter จึง test ได้โดยไม่ต้องรอ 30 วัน

[room.go · purge](./room.go#purge)

## จุดที่พลาดบ่อย

- ใช้ `UNIQUE (code, deleted_at)` แทน partial index: ค่า `NULL` ไม่ถือว่าซ้ำกัน จึงสร้างห้องที่ยังใช้งานอยู่รหัสเดียวกันได้หลายห้อง
- ตรวจด้วย `v.Str(...).Unique("rooms", "code")`: กฎนี้นับแถวในถังขยะด้วย ต้องเพิ่ม `valid.Cond("deleted_at IS NULL")`
- เรียก `Repo.Delete` แล้วเชื่อว่าลบสำเร็จ: id ที่ไม่มีอยู่ก็ได้ `nil` ต้องใช้ `Affected().Delete()` แล้วดูจำนวนแถว
- ตรวจรหัสซ้ำก่อนกู้คืนแล้วค่อย update: คนอื่นสร้างห้องแทรกได้ระหว่างสองคำสั่ง
- เขียน `Raw` หรือ `Exec` เอง: GORM ไม่เติม `deleted_at IS NULL` ให้ ต้องใส่เอง
- ลบจริงโดยไม่ดูของที่ผูกอยู่: ไฟล์ใน storage และแถวลูกไม่หายตาม ต้องเก็บกวาดก่อนลบแถวแม่

ตารางที่เก็บข้อมูลส่วนบุคคลอาจต้องลบจริงตามคำขอทันที ดู [ปิดข้อมูลส่วนบุคคล](../hide-personal-data/README.md)

## ทดสอบ

[room_test.go · code-reuse](./room_test.go#code-reuse)

[room_test.go · purge](./room_test.go#purge)
