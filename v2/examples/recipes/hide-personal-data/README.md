---
title: ไม่ให้เลขบัตร เบอร์โทร และ token หลุดเข้า log กับ Sentry
summary: ทำให้ค่าที่ปิดแล้วเป็นค่าที่ได้โดยไม่ต้องตั้งใจ ทั้งใน log, SQL, error และ Sentry พร้อม test ที่อ่าน log จริงมาพิสูจน์
group: service
tags: [PDPA, ข้อมูลส่วนบุคคล, personal data, PII, mask, เลขบัตรประชาชน, เบอร์โทร, token หลุด, log, sentry, scrub, DB_LOG_HIDE_VALUES, slow query, redact]
uses: [core.WithDBLogValues, core.NewSentry, core.SentryOptions, core.WithSentry, core.NewRecordingSentry, core.NewLoggerTo, core.WithLogger, core.WithDBLogger, core.NewGormLogger]
related: [security, database-logging, sentry, logging-practices, requester]
---

ไม่มีใครตั้งใจเขียนเลขบัตรลง log มันไปเอง: query ที่ช้ากว่า 200ms ถูก log พร้อมค่าจริง, INSERT ที่ชน unique ถูก log ทั้งแถว, struct ที่ใส่ไว้ debug ค้างอยู่หนึ่งบรรทัด การไล่เตือนกันใน review กันได้ไม่หมด

## ปิดที่ชนิดของข้อมูล

field ที่เป็นข้อมูลส่วนบุคคลใช้ชนิด `Personal` แทน `string` พิมพ์ทางไหนก็ได้แค่สี่ตัวท้าย อยากได้ค่าจริงต้องเรียก `Reveal()` ซึ่งค้นหาได้ทั้งโปรเจกต์ database ยังเก็บค่าเต็มตามปกติ

[personal.go · personal](./personal.go#personal)

response ก็ถูกปิดด้วย เพราะ `c.JSON` ใช้ `MarshalJSON` ตัวเดียวกัน หน้าที่ต้องแสดงค่าเต็มให้สร้าง view แยกที่เรียก `Reveal()` เอง

## อะไรถูกปิดให้แล้ว และอะไรยัง

| ที่ | framework ปิดให้ | ที่ต้องทำเอง |
|---|---|---|
| log ของ service (stdout) | ไม่ปิดอะไรเลย | ใช้ `Personal` หรือ log แค่ id |
| SQL ที่ช้าหรือ fail | ไม่ปิด แสดงค่าจริง | `DB_LOG_HIDE_VALUES=true` หรือ `WithDBLogValues(false)` |
| access log | ไม่มี query string และ body แต่มี path | อย่าใส่ข้อมูลส่วนบุคคลใน path |
| HTTP ขาออก | query string และ body (เมื่อเปิด `HTTP_LOG_BODY`) ปิดตามชื่อ key เช่น `token`, `password`, `id_card`, `passport` | `phone`, `email` และชื่อคนไม่อยู่ในรายการ และเพิ่มไม่ได้ |
| Sentry | header, body, context, breadcrumb ปิดตามชื่อ key ชุดเดียวกัน | เพิ่มชื่อที่ขาดด้วย `ScrubKeys` |
| ข้อความของ error | ปิดเฉพาะ secret ที่อยู่ใน config | อย่าต่อค่าลงใน message |

รายการของ framework จับจากชื่อ key ไม่ใช่จากค่า เลข 13 หลักใน field ชื่อ `ref` จึงผ่านไปทั้งดุ้น

## ค่าใน SQL และ key เพิ่มเติมของ Sentry

[customer.go · sentry](./customer.go#sentry)

## ข้อมูลส่วนบุคคลไปทาง body เสมอ

[customer.go · search](./customer.go#search)

ขาออกก็กฎเดียวกัน

[customer.go · verify](./customer.go#verify)

## จุดที่พลาดบ่อย

- `GET /customers/1234567890123`: path อยู่ใน access log ของเราและของ proxy ทุกตัวข้างหน้า ค้นด้วย POST แทน
- ใส่ค่าใน query string ขาออก: ช่อง `url` ใน log ถูกปิด แต่ตอนต่อปลายทางไม่ติด ช่อง `err` ของบรรทัดเดียวกันมี URL เต็มพร้อมค่าจริง (v2.5.0)
- `core.Newf(404, "NOT_FOUND", "id card %s not found", id)`: ข้อความนี้คือ response ที่ client ได้ และถ้าเป็น 5xx ก็ไปถึง log กับ Sentry ด้วย ใช้ชื่อ field แทนค่า
- เพิ่ม `Value()` ให้ `Personal`: ดูเหมือนจำเป็นสำหรับ database แต่ไม่ใช่ และ GORM จะพิมพ์ค่าที่ `Value()` คืนลง log ของ SQL ทันที
- ต่อ string เป็น SQL เอง: `DB_LOG_HIDE_VALUES` ซ่อนได้เฉพาะค่าที่ผูกด้วย `?`
- ใส่เลขบัตรเป็น parameter ของ job: ถูกเก็บในตาราง `job_runs` และโชว์ในหน้า admin ส่ง id แล้วให้ job อ่านเอง ห้ามส่ง `Personal` ด้วย เพราะ JSON ที่เก็บจะเป็นค่าที่ปิดแล้ว
- ใส่ email ใน `ContextUser.Email`: Sentry ได้รับไปกับทุก event เป็นข้อมูลของ user ใส่แค่ `ID` ก็ตามรอยได้

## ทดสอบ

ตั้ง log ให้ละเอียดที่สุด เปิดทุกอย่าง ยิงทุก route รวมทางที่ fail แล้วค้นหาเลขจริงในสิ่งที่ถูกเขียนออกมา

[personal_test.go · logs](./personal_test.go#logs)

ฝั่ง Sentry ใช้ tracker ที่ทำงานเหมือนของจริงแต่เก็บ event ไว้ใน memory ครึ่งแรกของ test ยืนยันด้วยว่าถ้าไม่เพิ่ม `ScrubKeys` เบอร์โทรหลุดจริง

[personal_test.go · sentry](./personal_test.go#sentry)

`DB_LOG_HIDE_VALUES` อยู่ใน `core.NewDatabase` ซึ่งไม่มี sqlite ข้อนี้จึงรันเมื่อตั้ง `TEST_DATABASE_URL` เท่านั้น

[personal_test.go · sql](./personal_test.go#sql)
