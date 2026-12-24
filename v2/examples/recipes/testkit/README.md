---
title: Testkit ที่ทุก service ต้องมี
summary: helper ชุดเดียวที่ประกอบ service จริงให้ test, login ให้, หยุดเวลา, ปลอม API ข้างนอก และรันชุดเดิมบน postgres ได้
group: service
tags: [testkit, test helper, fixture, seed, fixed clock, หยุดเวลา, fake upstream, httptest, login ใน test, postgres, TEST_DATABASE_URL, integration test, CI, no such table]
uses: [coretest.NewApp, coretest.WithAutoMigrate, coretest.WithEnv, coretest.WithAppOptions, coretest.Serve, coretest.NewClient, coretest.WithHeader, coretest.IsPostgres, core.SignJWT, core.NewModules, core.PageOptions.DefaultOrder]
related: [testing, testing-fixtures, testing-database, testing-http, testing-mock]
---

test ตัวที่สามของ service มักเริ่มด้วยการ copy สี่สิบบรรทัดแรกจากตัวที่สอง สร้างตาราง ตั้ง config สมัครสมาชิก login แล้วค่อยถึงเรื่องที่อยากทดสอบ พอมีตารางใหม่หรือ config ใหม่ ก็ต้องไล่แก้ทุกไฟล์

ใส่สิ่งเหล่านั้นไว้ใน `testkit/` ที่เดียว แล้ว test เหลือแต่เรื่องของมันเอง

[testkit_test.go · use](./testkit_test.go#use)

## fixture ที่เดียว

ทุก test เริ่มจาก `NewApp` เพิ่มตารางใหม่แก้ที่ `AllModels` บรรทัดเดียว test ที่ต้องการอะไรพิเศษส่ง option ของ `coretest` ต่อท้ายได้

[testkit.go · fixture](./testkit.go#fixture)

## service ทั้งตัว และ client ที่ login แล้ว

`Serve` เรียก `Modules` ตัวเดียวกับ `main` module ที่ลืมลงทะเบียนหรือได้ dependency ไม่ครบจึงพังใน test ก่อนขึ้นจริง

[testkit.go · kit](./testkit.go#kit)

## เวลา, ข้อมูลตั้งต้น และ API ของคนอื่น

[testkit.go · helpers](./testkit.go#helpers)

## รันชุดเดียวกันบน postgres

```sh
go test ./...                                    # sqlite ใน memory ใช้ตอนเขียนโค้ด
TEST_DATABASE_URL="postgres://user:pass@localhost:5432/postgres?sslmode=disable" go test ./...
```

โค้ดของ test ไม่ต้องเปลี่ยน `coretest` สร้าง schema ใหม่ให้ทุก test แล้วลบทิ้งเมื่อจบ จึงชี้ไปที่ database สำหรับ dev ได้โดยไม่กระทบข้อมูลเดิม

service ที่มี migration จริงให้เพิ่ม `coretest.WithMigrations("<โฟลเดอร์ migrations>")` ใน `NewApp` ด้วย บน postgres จะใช้ migration แทนการสร้างตารางจาก struct ซึ่งเป็นทางเดียวที่ test จะเห็น index และ constraint ที่อยู่ใน migration เท่านั้น

test ที่มีความหมายเฉพาะบน postgres ให้ข้ามพร้อมบอกวิธีรัน

[testkit_test.go · postgres](./testkit_test.go#postgres)

## จุดที่พลาดบ่อย

- ไม่จำกัด connection ของ sqlite `:memory:`: request ที่ยิงพร้อมกันได้ connection ที่สองซึ่งเป็น database เปล่า ผลคือ `no such table` ที่เกิดบ้างไม่เกิดบ้าง
- ใส่ `TEST_DATABASE_URL` ใน `.env`: ไม่มีผล test รันบน sqlite ต่อไปเงียบๆ ต้องเป็น environment variable ของ process
- seed ด้วย service เช่นเรียก `Create`: วันที่ `Create` พัง test ทุกตัวพังตาม หาต้นเหตุไม่เจอ
- login ผ่าน API ทุก test: การ hash password ตั้งใจให้ช้า ร้อย test ก็ช้าร้อยเท่า ทดสอบ route login แยกไว้ที่เดียวพอ
- เรียก `time.Now()` ในกฎที่ต้องทดสอบ: test ที่ผ่านวันนี้อาจไม่ผ่านวันสิ้นเดือน ให้รับเป็น parameter แล้ว `main` ส่ง `time.Now`
- import `testkit` จากโค้ดที่ไม่ใช่ `_test.go`: มันดึง package `testing` และ sqlite เข้าไปใน binary จริง
