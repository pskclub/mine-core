---
title: Export CSV ก้อนใหญ่ และ import กลับแบบบอกว่าแถวไหนผิด
summary: ส่งออกตารางกี่แถวก็ได้โดยไม่กิน memory เปิดใน Excel แล้วภาษาไทยไม่เพี้ยน และนำเข้าแบบผิดแถวเดียวไม่บันทึกเลย พร้อมบอกทุกแถวที่ต้องแก้
group: api
tags: [csv, excel, export, import, ภาษาไทยเพี้ยน, BOM, utf-8, stream, นำเข้าข้อมูล, ส่งออกข้อมูล, csv injection, upsert]
uses: [core.NewCSVWriter, core.CSVWriter.Write, core.CSVOptions, core.CSVEach, repository.Repo.FindInBatches, repository.Repo.UpsertInBatches, repository.OnConflict, repository.Conflict.Update, core.DBTransaction, valid.Validator.Must, core.BodyLimit]
related: [csv, validation, repository-writes, database-transactions]
---

ทีมหลังบ้านโหลดรายการสินค้าไปแก้ใน Excel แล้วอัปโหลดกลับ ขาออกพลาดที่ `FindAll` ทั้งตารางเข้า memory กับภาษาไทยที่เปิดมาเป็นตัวประหลาด
ขาเข้าพลาดที่ตอบแค่ "ไฟล์ไม่ถูกต้อง" ให้คนนั่งไล่หาเองจากพันแถว หรือบันทึกไปครึ่งไฟล์แล้วค่อย error

## โค้ด

### 1. Export ทีละ batch

ใน memory มีแค่ batch เดียวเสมอ header ของไฟล์ออกหลัง query แรกสำเร็จ database ล่มจึงยังได้ error 500 ปกติ
ถ้าพังหลังจากส่งไปบางส่วนแล้ว ต้องตัด connection ให้ browser รู้ว่าไฟล์ไม่ครบ

[products.go · export](./products.go#export)

### 2. Import: ตรวจครบทุกแถว แล้วค่อยเขียนใน transaction เดียว

เลขใน `rows.5.stock` คือเลขแถวที่ Excel แสดง (หัวตารางคือแถว 1) error ออกมาหน้าตาเดียวกับฟอร์มอื่นของ API

[products.go · import](./products.go#import)

```json
{
  "code": "INVALID_PARAMS",
  "message": "Invalid parameters",
  "fields": {
    "rows.3.stock": { "code": "INVALID_NUMBER", "message": "stock must be a whole number, 0 or more" },
    "rows.5.sku": { "code": "DUPLICATE_IN_FILE", "message": "same sku as row 2" }
  }
}
```

### 3. ข้อความที่ Excel จะมองเป็นสูตร

ชื่อสินค้าที่ขึ้นต้นด้วย `=` จะถูก Excel รันบนเครื่องของคนเปิดไฟล์ type นี้ใส่ `'` นำหน้าตอนออก และถอดให้ตอนนำกลับเข้ามา

[products.go · text](./products.go#text)

## จุดที่พลาดบ่อย
- ประกาศคอลัมน์ใน struct เป็น `int64` ตอน import: `CSVEach` หยุดที่ช่องแรกที่ parse ไม่ได้ ตอบ 500 และบอกแค่ชื่อคอลัมน์ ไม่บอกแถว ให้รับเป็นข้อความแล้วแปลงเอง
- ใส่ `.Order(...)` ก่อน `FindInBatches`: มันเดินด้วย primary key การเรียงแบบอื่นทำให้แถวหายจากไฟล์โดยไม่มี error
- `return err` หลังส่งแถวแรกไปแล้ว: response จบแบบปกติ ผู้ใช้ได้ไฟล์ครึ่งเดียวที่ดูเหมือนครบ
- ไม่ใส่ `BOM: true`: Excel อ่านภาษาไทยด้วย code page ของเครื่อง ส่วนขาเข้า `CSVEach` ข้าม BOM ให้เองอยู่แล้ว
- รับไฟล์ที่ Excel บันทึกเป็น "CSV" ธรรมดา: บนเครื่องไทยได้ windows-874 ไม่ใช่ UTF-8 ต้องตรวจก่อนแล้วบอกให้บันทึกเป็น CSV UTF-8
- หัวคอลัมน์สะกดผิด: `CSVEach` ไม่ถือเป็น error แต่ปล่อยว่างทั้งคอลัมน์ คอลัมน์ที่ขาดไม่ได้จึงต้องมี rule ตรวจ
- SKU เดียวกันสองแถวในไฟล์: `UpsertInBatches` ไม่ได้ตัดตัวซ้ำให้ และ postgres ปฏิเสธคำสั่งเดียวที่แตะแถวเดิมสองครั้ง ให้จับตั้งแต่ตอนตรวจไฟล์
- รหัสที่เป็นตัวเลขล้วน เช่น `00123`: Excel ตัด 0 ข้างหน้าทิ้งตอนเปิด CSV ไม่มีที่ให้บอกชนิดของช่อง ถ้าเลี่ยงไม่ได้ให้ส่งเป็น xlsx

ไฟล์ที่ใช้เวลาสร้างหลายนาทีไม่ควรรอใน request ดู [Export เบื้องหลัง](../export-in-background/README.md)

## ทดสอบ

[products_test.go · import](./products_test.go#import)

[products_test.go · export](./products_test.go#export)

ตัด connection จริงต้องทดสอบกับ server จริง recorder ของ `httptest` มองไม่เห็นความต่าง

[products_test.go · cut](./products_test.go#cut)
