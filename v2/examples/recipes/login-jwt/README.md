---
title: สมัครและล็อกอินด้วยรหัสผ่าน แล้วใช้ JWT
summary: สมัครสมาชิกด้วย bcrypt ล็อกอินแล้วได้ JWT อายุสั้น พร้อม GET /me และ guard ต่อ route โดยไม่บอกใบ้ว่าอีเมลไหนมีบัญชี
group: auth
tags: [login, register, สมัครสมาชิก, ล็อกอิน, รหัสผ่าน, bcrypt, jwt, bearer token, middleware]
uses: [core.NewJWTAuth, core.Auth.SignToken, core.Auth.Middleware, core.WithUserResolver, core.RateLimit, utils.HashPassword, utils.ComparePassword]
related: [auth, jwt, security, middleware]
---

ใช้กับแอปที่มีบัญชีผู้ใช้ของตัวเองและล็อกอินด้วยอีเมลกับรหัสผ่าน โค้ดที่เขียนตรงๆ มักตอบ "ไม่พบอีเมลนี้" แยกจาก "รหัสผ่านผิด"
หรือตอบเร็วกว่าเมื่อไม่มีบัญชี คนนอกจึงไล่เช็กได้ว่าอีเมลไหนสมัครไว้แล้ว

## โค้ด

### ต่อ route
แต่ละบรรทัดบอกเองว่าต้องล็อกอินไหม ถ้าไม่ได้ตั้ง `JWT_SECRET` service จะไม่ยอมเปิด

[auth.go · mount](./auth.go#mount)

### ล็อกอิน
อีเมลที่ไม่มีบัญชีก็ยังเสียเวลาเทียบ bcrypt หนึ่งครั้งเท่ากัน ทั้งเนื้อความและเวลาที่ตอบจึงไม่ต่างกัน

[auth.go · login](./auth.go#login)

### สมัครสมาชิก

[auth.go · register](./auth.go#register)

## จุดที่พลาดบ่อย
- JWT ยกเลิกก่อนหมดอายุไม่ได้ ที่นี่ตั้งไว้ 1 ชั่วโมง ถ้าต้องมีปุ่มออกจากระบบทุกเครื่องที่มีผลทันที ให้เก็บ token แบบ opaque ในฐานข้อมูลเหมือน [API key](../api-keys/README.md)
- ใช้ `NewJWTAuth` เปล่าๆ โดยไม่ตรวจ `sub`: token ที่ไม่มี `sub` แต่ลายเซ็นถูกจะผ่าน และ `c.GetUser().ID` เป็น `""`
- จำกัดความยาวรหัสผ่านด้วย `Max(72)`: `Max` นับตัวอักษร แต่ bcrypt นับ byte รหัสผ่านภาษาไทย 25 ตัวจึงทำให้สมัครแล้วได้ 500
- เช็กก่อนว่าอีเมลว่างแล้วค่อย insert: สอง request ที่มาพร้อมกันผ่านทั้งคู่ ต้องให้ unique index ตัดสิน ถ้าอยากตอบเป็น error รายช่องดู [ค่าซ้ำ](../unique-violation/README.md)
- ตอบ `INVALID_CREDENTIALS` กับทุก error จากการหาบัญชี: วันที่ฐานข้อมูลล่ม ทุกคนจะเข้าใจว่าตัวเองจำรหัสผิด
- `RateLimit` นับผ่าน cache และแยกตาม IP ถ้าไม่ได้ตั้ง cache จะไม่จำกัดอะไรเลย และหลัง load balancer ต้องตั้ง [IP จริงของผู้ใช้](../client-ip-rate-limit/README.md) ก่อน

## ทดสอบ

[auth_test.go · same-answer](./auth_test.go#same-answer)
