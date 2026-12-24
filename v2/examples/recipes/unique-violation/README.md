---
title: ค่าซ้ำตอบเป็น error รายช่องเสมอ
summary: อีเมลหรือชื่อผู้ใช้ที่ซ้ำตอบเป็น error ใต้ช่องนั้นแบบเดียวกัน ไม่ว่า validation เจอเองหรือแพ้ race ที่ unique index
group: data
tags: [unique, ค่าซ้ำ, อีเมลซ้ำ, duplicate key, "409", "23505", race condition, validation, constraint]
uses: [valid.StringField.Unique, valid.Validator.Must, repository.UniqueViolation, repository.Repo.Create, repository.Repo.Exists]
related: [validation, repository-writes, error-handling]
---

ใช้กับฟอร์มที่มีค่าห้ามซ้ำ เช่น อีเมล ชื่อผู้ใช้ เลขที่เอกสาร `Unique` ใน validation ตอบได้สวยแต่กันไม่อยู่: สอง request ที่มาพร้อมกันผ่านทั้งคู่ แล้วคนที่ช้ากว่าจะได้ `409 DUPLICATE_KEY` ที่ไม่บอกว่าช่องไหนซ้ำ ยิ่งตารางมี unique สองตัวยิ่งเดาไม่ถูก

## โค้ด

### ด่านแรก: validation
เจอกรณีทั่วไปและบอกได้หลายช่องพร้อมกัน

[account.go · valid](./account.go#valid)

### ด่านจริง: unique index
แปลงค่าซ้ำที่ฐานข้อมูลปฏิเสธเป็น violation ของ `valid` หน้าเว็บจึงอ่าน `fields.email.code` เป็น `UNIQUE` เหมือนกันทั้งสองทาง

[account.go · create](./account.go#create)

### ซ้ำที่ช่องไหน
`UniqueViolation` บอกชื่อ index ที่ปฏิเสธ ทั้งบน postgres และ mysql ส่วน sqlite ที่ใช้ในเทสต์ไม่บอกชื่อ จึงต้องถามฐานข้อมูลอีกครั้งว่าค่าไหนมีอยู่แล้ว

[account.go · taken-field](./account.go#taken-field)

[account.go · model](./account.go#model)

## จุดที่พลาดบ่อย
- หาชื่อ index จากข้อความ error เอง: `err.Error()` ของ repository ไม่มีชื่อนั้น และข้อความของ driver เปลี่ยนตามฐานข้อมูล
- ชื่อ index ใน tag ไม่ตรงกับ migration: ฐานข้อมูลคืนชื่อที่ไม่รู้จัก แล้วกลับไปตอบ 409 แบบไม่บอกช่อง เทสต์บน sqlite ไม่เห็นปัญหานี้
- query ต่อหลังเจอค่าซ้ำใน transaction: postgres ยกเลิก transaction ไปแล้ว ทุกคำสั่งตอบ `current transaction is aborted` ถ้าต้องทำต่อให้ครอบ insert ด้วย `core.DBSavepoint`
- ตอนแก้ข้อมูลแล้วช่องเดิมฟ้องว่าซ้ำกับตัวเอง: ใส่ `valid.Except("id", id)` ใน `Unique` ตามหน้า [Validation](../../../docs/validation.md#complex-conditions-scopes)
- ตารางที่ soft delete: `Unique` นับแถวที่ลบแล้วด้วย และ index ก็เช่นกัน เว้นแต่ทำเป็น partial index ทั้งสองฝั่งต้องใช้เงื่อนไขเดียวกัน

## ทดสอบ

[account_test.go · race](./account_test.go#race)
