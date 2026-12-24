---
title: CRUD ครบหนึ่ง resource แบบที่ใช้เป็นต้นแบบได้
summary: สร้าง ดูรายการ ดูรายตัว แก้บางส่วน และลบ พร้อมคำตอบ 400, 404 และ 204 ที่ถูกต้อง และแก้ค่าเป็น false หรือ 0 ได้จริง
group: api
tags: [crud, rest, สร้าง แก้ไข ลบ, patch, แก้บางส่วน, partial update, zero value, false ไม่ถูกบันทึก, ค่าซ้ำ, unique, 404, 204]
uses: [core.IHTTPContext.BindWithValidate, valid.StringField.NotBlank, valid.StringField.Unique, valid.Except, repository.Repo.Updates, repository.Affected.Delete, core.PageOptions.DefaultOrder, core.New]
related: [http, validation, repository-writes, service-errors]
---

endpoint ชุดแรกของ module ใหม่แทบทุกตัวมีหน้าตาแบบนี้ เช่น หน้าจัดการสินค้าของร้าน
จุดที่พลาดไม่ใช่การสร้าง แต่เป็น `PATCH`: ปิดการขายสินค้าด้วย `active: false` แล้วได้ 200
แต่ค่าในตารางไม่เปลี่ยน หรือกดบันทึกโดยไม่แก้รหัสสินค้าแล้วโดนฟ้องว่ารหัสซ้ำกับตัวเอง

| Route | สำเร็จ | ไม่สำเร็จ |
|---|---|---|
| `POST /products` | 201 พร้อมสินค้า | 400 บอก field ที่ผิด |
| `GET /products` | 200 เป็นหน้า `items`, `total` | |
| `GET /products/:id` | 200 | 404 `PRODUCT_NOT_FOUND` |
| `PATCH /products/:id` | 200 พร้อมค่าล่าสุด | 400, 404 |
| `DELETE /products/:id` | 204 ไม่มี body | 404 |

## โค้ด

### Request: pointer บอกได้ว่าส่งมาหรือไม่ได้ส่ง

ตอนสร้างใช้ `Required` ตอนแก้ใช้ `NotBlank` ซึ่งยอมให้ไม่ส่ง แต่ไม่ยอมให้ส่งค่าว่าง
`Unique` ฝั่งแก้ไขต้องมี `Except` เพื่อไม่นับแถวของตัวเอง

[product.go · request](./product.go#request)

### Service: แก้ด้วย map ลบด้วยจำนวนแถว

ฟังก์ชันรับ `core.IContext` จึงเรียกจาก job หรือ test ได้โดยไม่ต้องมี HTTP

[product.go · service](./product.go#service)

### Handler: bind เรียก แล้วตอบ

error ส่งกลับไปตรงๆ ตัว server แปลงเป็น status และ body ให้เอง

[product.go · handler](./product.go#handler)

## จุดที่พลาดบ่อย

- ส่ง struct ให้ `Updates`: `false`, `0` และ `""` ถูกข้ามไปเงียบๆ client ได้ 200 แต่ค่าไม่เปลี่ยน
- ใช้ `string` แทน `*string` ใน request ของ `PATCH`: แยกไม่ออกว่า client ไม่ได้ส่งหรือส่งค่าว่าง ส่วน `null` ใน JSON นับเป็นไม่ได้ส่ง
- เชื่อ `Unique` อย่างเดียว: สอง request ที่มาพร้อมกันผ่านทั้งคู่ได้ ตัวกันจริงคือ unique index ซึ่งทำให้ตัวที่แพ้ได้ 409 `DUPLICATE_KEY` ถ้าอยากตอบเป็น field ดู [จับค่าซ้ำจาก index](../unique-violation/README.md)
- เรียก `Repo.Delete` แล้วตอบ 204 เลย: id ที่ไม่มีอยู่ก็ได้ 204 เพราะ method นี้คืนแค่ error ให้ใช้ `Affected().Delete()` ซึ่งบอก[จำนวนแถว](../../../docs/repository-writes.md#how-many-rows-did-that-touch)ด้วย
- ไม่ตรวจ `id` ก่อนใช้ใน `Except`: ถ้า column เป็นชนิด `uuid` ของ postgres id ที่ผิดรูปแบบจะกลายเป็น 500 แทนที่จะเป็น 400
- ต้องการกู้คืนของที่ลบได้: ตัวอย่างนี้ลบจริง ดู [soft delete และกู้คืน](../soft-delete-restore/README.md) ซึ่งต้องเปลี่ยน unique index ด้วย

รายการที่ต้องค้นหาและกรองได้มากกว่านี้ ดู [list พร้อมค้นหาและ filter](../list-search-filter/README.md)

## ทดสอบ

[product_test.go · patch](./product_test.go#patch)
