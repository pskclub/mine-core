---
title: สองคนแก้หน้าเดียวกัน ไม่ให้ทับกันเงียบๆ
summary: ใช้คอลัมน์ version ให้คนที่บันทึกทีหลังได้ 409 พร้อมเลขเวอร์ชันล่าสุด และ retry เฉพาะงานที่เครื่องเป็นคนแก้
group: data
tags: [optimistic lock, version, แก้ไขพร้อมกัน, lost update, "409", conflict, concurrency, retry]
uses: [repository.Repo.Where, repository.Repo.Affected, repository.Affected.Updates, core.Retry, core.RetryPolicy, core.Error.WithFields]
related: [repository-writes, database-transactions, error-handling]
---

ใช้กับหน้าแก้ไขที่เปิดค้างได้นาน เช่น บทความ ใบเสนอราคา การตั้งค่าร้าน ถ้าบันทึกด้วย `WHERE id = ?` อย่างเดียว คนที่กดทีหลังจะทับงานของคนแรกทั้งหน้าโดยไม่มีใครรู้
จะล็อกแถวไว้ตั้งแต่เปิดหน้าก็ไม่ได้ เพราะคนอาจเปิดทิ้งไว้แล้วไปกินข้าว

## โค้ด

### บันทึกเมื่อยังเป็นเวอร์ชันเดิม
`Affected()` ทำให้ `Updates` ตอบจำนวนแถวที่ถูกแก้ ถ้าเป็น 0 แปลว่าเวอร์ชันเปลี่ยนไปแล้วหรือไม่มีบทความนี้

[article.go · save](./article.go#save)

### handler
`GET` ส่ง `version` ไปกับข้อมูล แล้วหน้าเว็บส่งกลับมาตอนบันทึก

[article.go · handler](./article.go#handler)

### เมื่อโค้ดเป็นคนแก้
job หรือ webhook ไม่มีคนมาตัดสินใจ จึงอ่านใหม่ คำนวณใหม่ แล้วลองอีกครั้งได้

[article.go · retry](./article.go#retry)

## จุดที่พลาดบ่อย
- retry แทนคนด้วยข้อมูลเดิมจากฟอร์ม: ผลเท่ากับทับงานคนอื่นเหมือนไม่มี version เลย ให้หน้าเว็บโหลดของใหม่มาให้เทียบก่อน
- อ่าน version มาเทียบใน Go แล้วค่อย `UPDATE`: ยังมีช่องระหว่างสองคำสั่ง ต้องเทียบใน `WHERE`
- ให้ `version` ไม่บังคับส่ง: client เก่าที่ไม่ส่งจะข้ามการป้องกันทั้งหมด
- ตอบ 409 เมื่อแถวถูกลบไปแล้ว: ผู้ใช้จะวนโหลดใหม่ไม่จบ ให้แยกเป็น 404
- มีทางอื่นที่แก้ตารางโดยไม่บวก `version`: การแก้นั้นมองไม่เห็นและจะถูกทับ ทุกทางต้องผ่าน `save`
- ใช้กับตัวนับ เช่น ยอดวิว: ชนกันตลอด ใช้ `gorm.Expr("views + 1")` แทน ดู [บวกลบแบบ atomic](../../../docs/repository-writes.md#atomic-arithmetic)

## ทดสอบ

[article_test.go · two-editors](./article_test.go#two-editors)
