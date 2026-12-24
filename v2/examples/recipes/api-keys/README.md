---
title: API key สำหรับให้ระบบอื่นเรียกเรา
summary: ออก key แบบ opaque ที่แสดงครั้งเดียว เก็บเฉพาะ hash มีวันหมดอายุ ยกเลิกแล้วมีผลทันที และใช้ route เดียวกับ JWT ของผู้ใช้ได้
group: auth
tags: [api key, token, machine to machine, เชื่อมต่อระบบ, ยกเลิก key, revoke, hash, sha256]
uses: [core.NewAuth, core.ChainVerifiers, core.HashedTokenVerifier, core.JWTVerifier, core.Auth.RequireRole, repository.Affected.Update, utils.SHA256]
related: [auth, security, middleware]
---

ใช้เมื่อระบบคลังสินค้า สคริปต์ หรือลูกค้าองค์กรต้องเรียก API ของเราโดยไม่มีคนล็อกอิน การออก JWT อายุหนึ่งปีให้ดูง่ายกว่า
แต่พอ token หลุดจะยกเลิกไม่ได้เลย ส่วนการเก็บ key ตัวจริงในตารางทำให้ backup ที่หลุดหนึ่งไฟล์กลายเป็นสิทธิ์เข้าระบบ

## โค้ด

### ออก key
`key` อยู่ในคำตอบนี้ครั้งเดียว หลังจากนั้นหน้ารายการเห็นแค่ `hint` กับเวลาที่ใช้ล่าสุด

[apikey.go · issue](./apikey.go#issue)

### ตรวจ key
`HashedTokenVerifier` ทำ sha256 ให้แล้ว ค่าที่ได้ตรงกับ `utils.SHA256` ที่ใช้ตอนออก key

[apikey.go · verify](./apikey.go#verify)

### ใช้ร่วมกับ JWT

[apikey.go · mount](./apikey.go#mount)

## จุดที่พลาดบ่อย
- คืน error ของ `FindOne` จาก verifier ตรงๆ: key ผิดจะได้ `404 NOT_FOUND` เพราะ `IError` ผ่านออกไปทั้งตัว ต้องแปลงเป็น 401 เอง
- แปลงทุก error เป็น 401: ฐานข้อมูลสะดุดครั้งเดียว ระบบปลายทางจะคิดว่า key ถูกยกเลิก
- cache ผลการตรวจ key: ยกเลิกแล้ว key ยังใช้ได้จนกว่า cache จะหมดอายุ การอ่านด้วย unique index หนึ่งแถวถูกพออยู่แล้ว
- เขียน `last_used_at` ทุก request: key ที่ยิงถี่จะแย่งกันเขียนแถวเดียวกัน ที่นี่เขียนไม่เกินนาทีละครั้ง และถ้าเขียนไม่ได้ก็ไม่ปฏิเสธ request
- ใช้ bcrypt กับ API key: bcrypt มีไว้ถ่วงการเดารหัสผ่านที่คนตั้ง key สุ่ม 130 bit เดาไม่ได้อยู่แล้ว sha256 จึงพอ และค้นด้วย index ได้
- ให้ key จัดการ key ได้: คนที่ได้ key หลุดไปจะออก key ใหม่ไว้ใช้ต่อ ก่อนที่เราจะยกเลิกตัวเดิม

## ทดสอบ

[apikey_test.go · revoke](./apikey_test.go#revoke)
