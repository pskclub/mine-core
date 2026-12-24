---
title: หน้ารายการที่ค้นหา กรอง และเรียงได้
summary: list endpoint ที่ค้นด้วยคำที่มี % ได้ตรงตัว กรองตามสถานะและช่วงวันที่แบบเวลาไทย และเปลี่ยนหน้าแล้วไม่มีแถวซ้ำหรือหาย
group: api
tags: [list, pagination, แบ่งหน้า, ค้นหา, search, filter, กรอง, ช่วงวันที่, date range, timezone, order_by, เรียงลำดับ, LIKE, ILIKE, escape]
uses: [core.IHTTPContext.GetPageOptionsWithAllowed, repository.Repo.Scopes, repository.Repo.Pagination, core.PageOptions.DefaultOrder, core.MapPage, valid.ParseTimeIn, valid.ArrayField.In]
related: [database-pagination, repository-queries, validation]
---

หน้ารายการใบแจ้งหนี้ของฝ่ายบัญชีต้องค้นชื่อลูกค้า กรองสถานะ เลือกช่วงวันที่ แล้วกดหัวตารางเพื่อเรียง
ทุกอย่างดูใช้ได้จนมีคนค้น `100%` แล้วได้ทั้งตาราง ใบของวันสุดท้ายหายไปจากช่วงที่เลือก
หรือแถวเดียวกันโผล่ทั้งหน้า 1 และหน้า 2

```
GET /invoices?q=กาแฟ&status=sent&status=overdue&issued_from=2026-03-01&issued_to=2026-03-31&order_by=total_satang desc&page=1&limit=20
```

## โค้ด

### Filter: ตรวจใน `Valid` แล้วต่อเงื่อนไขเฉพาะที่ส่งมา

วันที่ที่ผู้ใช้เลือกหมายถึงเที่ยงคืนเวลาไทย และวันสุดท้ายต้องนับทั้งวัน
จึงแปลงเป็นช่วง `>=` เที่ยงคืนวันแรก ถึง `<` เที่ยงคืนของวันถัดไป

[invoice_list.go · filter](./invoice_list.go#filter)

### Search: ให้ `%` และ `_` เป็นตัวอักษรธรรมดา

`LOWER(...) LIKE` ทำงานได้ทั้ง sqlite ใน test และ postgres ใน production

[invoice_list.go · search](./invoice_list.go#search)

### List: ลำดับของ client มาก่อน `id` ตัดสินตัวที่เท่ากัน

[invoice_list.go · list](./invoice_list.go#list)

## จุดที่พลาดบ่อย

- ใส่ลำดับตั้งต้นด้วย `.Order("issued_at desc")` เสมอ: ลำดับบน chain มาก่อน `order_by` ของ client หัวตารางที่กดเรียงจึงแทบไม่มีผล ให้ใช้ `opts.DefaultOrder` ซึ่งมีผลเฉพาะเมื่อ client ไม่ได้ขอลำดับมา
- เรียงด้วยค่าที่ซ้ำกันได้โดยไม่มี `id` ปิดท้าย: database สลับแถวที่เท่ากันได้ทุก query แถวจึงซ้ำหรือหายระหว่างหน้า ถ้าใส่ `id` ไว้ใน `DefaultOrder` อย่างเดียว ลำดับที่ client เลือกเองจะยังไม่มีตัวปิดท้าย
- ใช้ `ILIKE`: test บน sqlite พังทันที เพราะเป็นคำสั่งของ postgres
- ต่อ `%` เข้ากับคำค้นโดยไม่ escape: ค้น `a_b` ได้ `axb` มาด้วย
- เขียน `issued_at <= '2026-03-31'`: ได้ถึงแค่เที่ยงคืนต้นวันที่ 31 และเป็นเที่ยงคืนของ timezone ของ database ไม่ใช่เวลาไทย
- คืน model ตรงๆ: column ภายในที่เพิ่มทีหลังหลุดออกไปกับ response เอง

`order_by` ที่ไม่อยู่ใน allowlist ถูกข้ามไปเฉยๆ ไม่ตอบ error และ `order_by` ใน response จะมี `id desc` ต่อท้ายด้วย

`LIKE '%คำ%'` ใช้ index ธรรมดาไม่ได้ เมื่อตารางโตถึงหลักแสนแถวให้เพิ่ม trigram index ใน migration ของ postgres:

```sql
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX invoices_customer_name_trgm ON invoices USING gin (LOWER(customer_name) gin_trgm_ops);
CREATE INDEX invoices_number_trgm ON invoices USING gin (LOWER(number) gin_trgm_ops);
```

ถ้าต้องอ่านทั้งตารางไม่ใช่ทีละหน้า ดู [ไล่อ่านตารางใหญ่](../walk-large-table/README.md)

## ทดสอบ

[invoice_list_test.go · search](./invoice_list_test.go#search)

[invoice_list_test.go · order](./invoice_list_test.go#order)
