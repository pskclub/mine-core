---
title: สิทธิ์ต่อ route และเทสต์ที่จับ route ที่ลืมใส่สิทธิ์
summary: ประกาศสิทธิ์เป็นชื่อบนบรรทัดของ route แยก 401 กับ 403 ให้ถูก และมีเทสต์ที่เดินทุก route แล้ว fail เมื่อมี route เปิดโล่ง
group: auth
tags: [permission, role, rbac, สิทธิ์, บทบาท, authorization, middleware, "401", "403", route guard]
uses: [core.NewAuth, core.JWTVerifier, core.TokenVerifier, core.App.RegisterAuth, core.App.Auth, core.Auth.Middleware, core.Auth.Require, errmsgs.Forbidden]
related: [auth, middleware, security, testing-http]
---

ใช้กับระบบหลังบ้านที่พนักงานแต่ละบทบาททำได้ไม่เท่ากัน `RequireRole` ที่มีมาให้อ่านบทบาทเดียวจาก `Segment`
พอคนหนึ่งมีหลายบทบาทหรือต้องเพิ่มบทบาทใหม่ก็ต้องไล่แก้ทุก route และ route ที่ลืมใส่ guard ก็ทำงานได้ปกติโดยไม่มีอะไรเตือน

## โค้ด

### route ขอสิทธิ์ ไม่ได้ขอบทบาท

[permission.go · names](./permission.go#names)

[permission.go · routes](./permission.go#routes)

### middleware
`RequirePermission` ล็อกอินให้ในตัว: ไม่มี token หรือ token ใช้ไม่ได้ตอบ 401 ส่วนรู้ว่าเป็นใครแต่ไม่มีสิทธิ์ตอบ 403

[permission.go · guard](./permission.go#guard)

### บทบาทมาจาก token หรือฐานข้อมูล
เลือกแบบเดียวแล้วลงทะเบียนไว้กับ App ก่อนต่อ route ทุก module หยิบตัวเดียวกันไปใช้ได้โดยไม่ต้องส่งต่อกัน

```go
app.RegisterAuth("default", core.NewAuth(permissions.RolesInDB(app, secret)))
```

แบบ token ไม่ต้อง query แต่การถอดสิทธิ์มีผลเมื่อ token หมดอายุ แบบฐานข้อมูลมีผลใน request ถัดไป ระบบหลังบ้านควรใช้แบบหลัง

[permission.go · in-token](./permission.go#in-token)

[permission.go · in-db](./permission.go#in-db)

## จุดที่พลาดบ่อย
- อ่าน array จาก token ด้วย `claims["roles"].([]string)`: ไม่มีวันสำเร็จ เพราะ JSON array กลายเป็น `[]any` ทุกคนจึงไม่มีสิทธิ์เลยโดยไม่มี error
- ใส่ array ไว้ใน claim ชื่อ `role`: resolver ที่มีมาให้อ่านเฉพาะ string จึงได้ `Segment` ว่าง
- ใส่ `SignedIn` คู่กับ `RequirePermission`: token ถูกตรวจสองรอบ แบบฐานข้อมูลจึง query เพิ่มอีกครั้งทุก request
- ตอบ 401 เมื่อไม่มีสิทธิ์: หน้าเว็บจะเด้งไปหน้าล็อกอิน แล้วล็อกอินใหม่กี่รอบก็เจอเหมือนเดิม
- ซ่อนปุ่มในหน้าเว็บแล้วถือว่ากันแล้ว: รายการสิทธิ์จาก `/me` มีไว้วาดหน้าจอ ตัวตัดสินคือ guard ที่ route
- เดินเทสต์จาก `HandlerNames()`: ไม่เห็น route ที่ลงทะเบียนกับ echo ตรงๆ ให้ใช้ `Router().Routes()` ซึ่งเห็นครบ
- สิทธิ์ต่อ route ไม่ได้ตอบว่าแถวนี้เป็นของเขาไหม เรื่องนั้นอยู่ใน query ดู [ข้อมูลของฉันเท่านั้น](../owned-by-me/README.md)

## ทดสอบ
เทสต์นี้ควรเรียก function ที่ประกอบ route ทั้ง service ตัวเดียวกับที่ใช้จริง route ใหม่จึงถูกตรวจทันทีที่ลงทะเบียน

[permission_test.go · walk](./permission_test.go#walk)
