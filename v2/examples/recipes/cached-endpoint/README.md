---
title: Cache endpoint ที่คำนวณแพง โดยไม่เสิร์ฟของเก่าหรือของคนอื่น
summary: ลด query หนักให้เหลือครั้งเดียวต่อช่วงเวลา แก้ข้อมูลแล้วเห็นผลทันที แยกคำตอบส่วนตัวออกจากของสาธารณะ และ cache ล่มแล้วยังตอบได้
group: api
tags: [cache, redis, แคช, stampede, invalidate, ล้าง cache, TTL, cache key, dashboard ช้า, ข้อมูลเก่าค้าง]
uses: [core.RememberOnce, core.ICache.Incr, core.AfterDBCommit, core.IContext.Cache, core.NoExpiry, core.NewMemoryCache, core.NewNoopCache]
related: [cache-patterns, cache-counters, cache-testing, database-context-transactions]
---

หน้าสรุปแค็ตตาล็อกต้อง `GROUP BY` ทั้งตารางทุกครั้งที่มีคนเปิด การเอา `Remember` ไปครอบใช้แค่บรรทัดเดียว แต่ที่ทำให้เกิด incident คือเรื่องรอบๆ มัน
key ที่ไม่มี user id ทำให้คนหนึ่งเห็นยอดของอีกคน key ที่มาจาก query string ดิบทำให้แทบไม่เคย hit และราคาที่แก้แล้วยังโชว์ของเก่า

## โค้ด

### 1. ตัวช่วยเดียวสำหรับทุก endpoint

ทุก key มีเลข version ของ scope อยู่ในตัว การล้างคือบวกเลขนั้นหนึ่ง ของเก่าทั้งหมดกลายเป็น key ที่ไม่มีใครถามถึง แล้วหมดอายุไปเอง ไม่ต้องไล่ว่ามี key อะไรบ้าง

[catalog.go · cached](./catalog.go#cached)

### 2. คำตอบที่ทุกคนได้เหมือนกัน

key สร้างจากค่าที่ bind และ normalise แล้ว parameter ที่ไม่รู้จักอย่าง `utm_source` จึงไม่ทำให้ cache แตกเป็นหลายก้อน

[catalog.go · public](./catalog.go#public)

### 3. คำตอบส่วนตัว

[catalog.go · personal](./catalog.go#personal)

## จุดที่พลาดบ่อย
- ใช้ `c.QueryString()` เป็น key: สลับลำดับหรือเติม parameter มั่วๆ ก็ได้ key ใหม่ ใครก็ยิงให้ cache เต็มและ query ทำงานทุกครั้งได้
- cache คำตอบที่ขึ้นกับสิทธิ์โดยไม่มี user id ใน key: คนแรกที่เปิดเป็นคนกำหนดว่าทุกคนเห็นอะไร
- ลบ key หลังเขียนแล้ววางใจ: request ที่อ่านค่าเก่าไปก่อนหน้าอาจเพิ่งเขียนกลับหลังจากลบ เลข version กันเคสนี้ได้
- ล้าง cache ก่อน commit: คนอื่นอ่านค่าเก่าจาก database กลับไปใส่ใหม่ `AfterDBCommit` รอให้ commit ก่อน และไม่ล้างเลยถ้า rollback
- cache model ที่มี field `json:"-"`: ค่านั้นหายไปตอนอ่านกลับ คำตอบตอน hit กับ miss จึงไม่เหมือนกัน ให้ cache struct ของคำตอบแทน
- คิดว่า `Remember` กัน stampede: ถ้า key หมดอายุตอนคนเยอะ ทุก request จะ query พร้อมกัน ต้องใช้ `RememberOnce`
- ปล่อย timeout ของ Redis เป็น default: Redis ที่เงียบไปเฉยๆ ทำให้ทุก request รอหลายวินาทีก่อนไปถึง database ตั้ง `CACHE_DIAL_TIMEOUT`, `CACHE_READ_TIMEOUT` และ `CACHE_MAX_RETRIES` ให้สั้น
- ใช้กับข้อมูลที่ถูกแก้ทุกวินาที: version ขยับตลอดจนไม่เคย hit กรณีนั้นไม่ต้องล้าง ให้พึ่ง TTL สั้นๆ แทน

## ทดสอบ

test นับ query ที่ไปถึง database จริง ไม่ใช่แค่ดูว่าคำตอบถูก

[catalog_test.go · key](./catalog_test.go#key)

[catalog_test.go · stampede](./catalog_test.go#stampede)

[catalog_test.go · invalidate](./catalog_test.go#invalidate)

cache ที่ไม่ได้ตั้งหรือล่มต้องไม่เปลี่ยนคำตอบ เปลี่ยนแค่ความเร็ว

[catalog_test.go · outage](./catalog_test.go#outage)
