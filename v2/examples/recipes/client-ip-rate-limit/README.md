---
title: หา IP จริงหลัง proxy แล้วจำกัดการ login ต่อ IP และต่อบัญชี
summary: กันการเดารหัสผ่านโดยไม่บล็อกคนทั้งออฟฟิศ อ่าน IP จริงที่ปลอมไม่ได้ และรู้ว่า limit ยังทำงานไหมเมื่อไม่มี Redis
group: api
tags: [rate limit, จำกัดจำนวนครั้ง, login, OTP, brute force, client ip, X-Forwarded-For, proxy, ingress, load balancer, 429, redis ล่ม]
uses: [core.RateLimit, core.RateLimitKey, core.Server, core.ICache.Incr, core.ICache.Enabled, core.NewMemoryCache, core.NewNoopCache, core.Forget]
related: [middleware, cache-counters, security, cache-testing]
---

route login หรือขอ OTP ต้องจำกัดสองแกน ต่อ IP กันคนไล่ยิงหลายบัญชีจากที่เดียว ต่อบัญชีกันคนไล่เดาบัญชีเดียวจากหลายที่
หลัง ingress หรือ load balancer ทุก request มาจาก IP เดียวกันหมด ถ้าไม่ตั้งอะไรเลย ผู้ใช้ทั้งระบบจะแชร์โควตาเดียว
แต่ถ้าหยิบตัวแรกของ `X-Forwarded-For` มาใช้ คนยิงก็เปลี่ยน IP เองได้ทุก request

## โค้ด

### 1. IP จริง

อ่าน `X-Forwarded-For` จากขวามาซ้าย ข้ามเฉพาะ proxy ของเรา ตัวแรกที่ไม่ใช่คือ client ค่า `ranges` มาจาก config ของแต่ละ environment
`c.RealIP()`, `core.RateLimit` และ IP ใน Sentry ใช้ค่านี้ร่วมกันทั้งหมด

[login.go · ip](./login.go#ip)

### 2. จำกัดสองชั้น

ชั้น IP เป็น middleware ชั้นบัญชีอยู่ใน handler เพราะ email อยู่ใน JSON body

[login.go · login](./login.go#login)

### 3. ไม่มี Redis แล้วเกิดอะไรขึ้น

[login.go · cache](./login.go#cache)

| สภาพ | ผลของ limit |
|---|---|
| มี Redis | นับรวมทุก replica |
| ไม่ได้ตั้ง `CACHE_*` แล้วส่ง `app.Cache()` ตรงๆ | **ไม่จำกัดเลย** และไม่มี error เพราะ `Incr` ของ cache ที่ปิดอยู่คืน 0 เสมอ |
| ใช้ `NewMemoryCache` | จำกัดจริง แต่นับแยกต่อ replica และเริ่มใหม่ทุกครั้งที่ restart |
| ตั้ง Redis ไว้แต่ล่ม | ปล่อยผ่านจนกว่าจะกลับมา ไม่งั้น Redis สะดุดครั้งเดียวทุกคน login ไม่ได้ |

เพดานที่ต้องอยู่แม้ Redis ล่ม เช่นจำนวนครั้งที่กรอก OTP ผิด ให้นับใน database ดู [รหัสใช้ครั้งเดียว](../one-time-code/README.md)

ต่อเข้ากับ service:

```go
srv := core.NewHTTPServer(app, nil)
if err := clientipratelimit.TrustProxies(srv, env.String("trusted_proxies")); err != nil {
    return err // a typo in the ranges stops the boot, not the limit
}
handler := &clientipratelimit.LoginHandler{Limits: clientipratelimit.LimitCache(app), Check: checkPassword}
handler.Mount(srv)
```

## จุดที่พลาดบ่อย
- `echo.LegacyIPExtractor()`: หยิบตัวแรกของ `X-Forwarded-For` ซึ่งเป็นค่าที่ client ส่งมาเองได้
- `echo.ExtractIPFromXFFHeader()` โดยไม่ใส่ option: เชื่อ private address ทุกตัว pod อื่นใน cluster จึงปลอม IP ได้ และผู้ใช้ที่มาจาก VPN ภายในถูกมองเป็น proxy
- มี CDN หน้า ingress แต่ใส่ range ชั้นเดียว: IP ที่ได้คือ IP ของ CDN ต้องใส่ range ของทุกชั้น
- `RateLimitKey` ที่คืน `c.FormValue("email")` กับ API ที่รับ JSON: ได้ค่าว่าง และ key ว่างคือไม่นับ
- สอง `RateLimit` บน route เดียวกันโดยไม่ตั้ง `RateLimitPrefix`: ถ้า key เหมือนกันจะใช้ตัวนับเดียวกัน
- นับ IPv6 เต็ม address: คนหนึ่งมี address ทั้ง /64 ให้ใช้ ต้องนับเป็น /64
- ล็อกบัญชีถาวรเมื่อผิดครบ: ใครก็แกล้งล็อกบัญชีคนอื่นได้ ใช้ window สั้นๆ แล้วปล่อยเอง

## ทดสอบ

[login_test.go · ip](./login_test.go#ip)

[login_test.go · noredis](./login_test.go#noredis)
