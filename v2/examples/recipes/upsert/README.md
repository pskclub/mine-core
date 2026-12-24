---
title: นำเข้าราคาสินค้า มีแล้วแก้ ไม่มีก็เพิ่ม
summary: upsert ผ่าน repository ทั้งแถวเดียวและเป็น batch เขียนเฉพาะคอลัมน์ที่ต้นทางเป็นเจ้าของ และรู้ว่ามีกี่แถวที่เปลี่ยนจริง
group: data
tags: [upsert, on conflict, insert or update, import, นำเข้าข้อมูล, sync, batch, rows affected]
uses: [repository.Repo.Upsert, repository.OnConflict, repository.Conflict.Update, repository.Repo.Clauses, repository.Repo.DB, repository.Repo.FindOne]
related: [repository-writes, repository-recipes, performance]
---

ใช้เมื่อรับข้อมูลชุดเดิมซ้ำๆ จากที่อื่น เช่น ราคาจาก supplier รายชื่อพนักงาน อัตราแลกเปลี่ยน
แบบที่ `SELECT` ทีละแถวแล้วเลือกว่าจะ insert หรือ update ช้า และพังด้วย key ซ้ำเมื่อมีสองรอบทำงานพร้อมกัน ส่วน `Save` เขียนทับทุกคอลัมน์รวมถึงที่ทีมงานแก้เอง

## โค้ด

### upsert แถวเดียวแล้วใช้ id ต่อ
`Upsert` แก้เฉพาะคอลัมน์ที่ระบุใน `Update` และขยับ `updated_at` ให้เอง

[feed.go · one](./feed.go#one)

### upsert ทีละ batch เขียนเฉพาะแถวที่เปลี่ยน
ถ้าไม่ต้องแยกว่าแถวไหนเปลี่ยนจริง ใช้ `UpsertInBatches` ก็พอ แต่ `updated_at` จะขยับทุกแถว
งานนี้ต้องแยก จึงใช้ `clause.OnConflict` ที่ใส่ `Where` ได้
`RowsAffected` คือแถวที่เพิ่มใหม่รวมกับแถวที่ค่าเปลี่ยนจริง เพราะ `Where` ตัดแถวที่เหมือนเดิมออกแล้ว ใช้ได้เหมือนกันทั้ง postgres และ sqlite

[feed.go · upsert](./feed.go#upsert)

### ตัด key ซ้ำในชุดเดียวกัน

[feed.go · dedupe](./feed.go#dedupe)

## จุดที่พลาดบ่อย
- ส่ง key เดียวกันสองครั้งในคำสั่งเดียว: postgres ตอบ `cannot affect row a second time` แล้วล้มทั้ง batch แต่ sqlite ผ่าน เทสต์จึงไม่เตือน
- ใช้ `p.ID` หลัง upsert ไปสร้างแถวลูก: ถ้าแถวมีอยู่แล้ว id ใน struct เป็นค่าที่เพิ่งสุ่ม ไม่ใช่ id ในตาราง
- ใช้ `UpdateAll: true`: คอลัมน์ที่ต้นทางไม่ได้ส่งมา เช่น `note` ถูกล้างเป็นค่าว่าง
- ลืม `updated_at` ใน `DoUpdates` เมื่อเขียน `clause.OnConflict` เอง: แถวเปลี่ยนแต่เวลาแก้ล่าสุดไม่ขยับ เพราะ GORM ไม่เติมให้เหมือน `Upsert`
- ไม่มี unique index ที่ตรงกับคอลัมน์ใน `OnConflict`: ฐานข้อมูลปฏิเสธคำสั่งทันที ถ้า index เป็นแบบ partial (`WHERE deleted_at IS NULL`) ต้องใช้ `clause.OnConflict` และใส่ `TargetWhere` ให้ตรงด้วย
- ใช้ `Import` กับ mysql: GORM ทิ้ง `Where` ของ `OnConflict` ไปเงียบๆ และ mysql นับแถวที่ถูกแก้เป็น 2 ใน `RowsAffected` ตัวเลขใน `Result` จึงใช้ไม่ได้

แถวที่หายไปจากต้นทางไม่ถูกลบโดย upsert ถ้าต้องปิดการขายของที่ไม่อยู่ในชุดล่าสุด ดู [ดึงข้อมูลจากต้นทาง](../sync-from-upstream/README.md)

## ทดสอบ

[feed_test.go · import](./feed_test.go#import)
