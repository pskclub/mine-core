---
title: เรียก API ที่ใช้ access token อายุสั้น
summary: เก็บ token ไว้ใช้ร่วมกันทุก pod ต่ออายุก่อนหมดทีละคน และขอใหม่หนึ่งครั้งเมื่อโดน 401
group: external
tags: [access token, OAuth, client credentials, refresh, 401, single flight, stampede, cache, ต่ออายุ token]
uses: [core.RememberOnce, core.ICache.Expire, core.GetJSON, core.Forget, core.Requester, core.IContext.WithContext]
related: [cache-patterns, cache-locks, requester, external-services]
---

ระบบบัญชีให้ token อายุ 15 นาที ขอใหม่ทุก request ช้าและโดน limit ที่ endpoint ของ token ส่วนการเก็บไว้ในตัวแปรของแต่ละ pod
พังกับเจ้าที่ยอมรับเฉพาะ token ล่าสุด เพราะ pod หนึ่งขอใหม่แล้วของอีก pod ใช้ไม่ได้ทันที จึงเก็บใน cache กลาง และให้ต่ออายุทีละคน

## โค้ด

### token กลาง
`core.RememberOnce` ให้คนแรกไปขอ ที่เหลือรอผลเดียวกัน ค่าที่ยังไม่รู้ก่อนขอคืออายุจริง จึงใส่อายุชั่วคราวแล้วแก้ด้วย `Expire` หลังรู้ `expires_in`

[token.go · token](./token.go#token)

### เรียก API แล้วลองใหม่หนึ่งครั้งเมื่อโดน 401

[token.go · call](./token.go#call)

## จุดที่พลาดบ่อย
- cache เท่ากับ `expires_in` พอดี: token หมดอายุระหว่างเดินทาง ได้ 401 ประปรายที่ทำซ้ำไม่ได้ ต้องเผื่อเวลาไว้
- ใช้ `core.Remember` แทน `RememberOnce`: ตอน token หมด ทุก request ที่ค้างอยู่ไปขอพร้อมกัน
- ให้การต่ออายุผูกกับ request ของคนแรก: เขาปิดหน้าแล้วการขอถูกยกเลิก และบน redis ตัว lock ค้างจนหมดอายุ เพราะคำสั่งปลดใช้ context ที่ตายแล้ว
- ลบ token ทุกครั้งที่ได้ 401 โดยไม่เทียบค่า: request ที่ช้าลบ token ใหม่ที่คนอื่นเพิ่งได้มา แล้ววนขอใหม่ไม่จบ
- วนลองจนกว่าจะผ่าน: secret ผิดทำให้ยิง endpoint ของ token รัวๆ จนบัญชีถูกล็อก ครั้งเดียวพอ
- ไม่มี cache (`CACHE_*` ไม่ได้ตั้ง): ทุก call ขอ token ใหม่ ถ้ามี process เดียวใช้ `core.NewMemoryCache()` แทนได้
- token อยู่ใน redis แบบอ่านได้: จำกัดคนเข้าถึง redis เท่ากับที่จำกัดคนเห็น secret

## ทดสอบ

[token_test.go · once](./token_test.go#once)

[token_test.go · refused](./token_test.go#refused)
