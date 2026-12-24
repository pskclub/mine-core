# Counters & rate limits

```go
n, err := c.Incr("views:"+id, 1, core.NoExpiry)
```

`Incr` บวก `delta` แล้วคืนค่าใหม่ delta ติดลบคือลบออก ส่วน delta เป็น `0` คืออ่าน counter
และถ้ายังไม่มีก็สร้างให้โดยเริ่มที่ศูนย์

```go
c.Incr("views:"+id, 1, core.NoExpiry)    // increment
c.Incr("stock:"+id, -1, core.NoExpiry)   // decrement
c.Incr("views:"+id, 0, core.NoExpiry)    // read
```

<a id="the-ttl-applies-only-on-creation"></a>

## TTL มีผลเฉพาะตอนสร้าง

นี่คือเหตุผลทั้งหมดที่ `Incr` รับ TTL มันจะตั้ง TTL **เฉพาะเมื่อการเรียกครั้งนี้เป็นตัวสร้าง counter**
โดยทำใน script เดียวแบบ atomic — traffic ที่เข้ามาภายใน window จึงยืด window นั้นออกไปไม่ได้:

```go
n, _ := c.Incr("rate:"+ip, 1, time.Minute)
if n > 100 {
    return ctx.NewError(nil, emsgs.TooManyRequests)
}
```

ถ้าเขียนเองเป็น `INCR` + `EXPIRE` คำสั่งที่สองจะเริ่มนับอายุใหม่ทุก request
client ที่ยิงเข้ามาเรื่อยๆ จะไม่มีวันผ่านได้อีกเลย — limiter กลายเป็นการแบน
ทางแก้คือทำเป็น operation เดียวที่ atomic

<a id="a-fixed-window-limiter"></a>

## Limiter แบบ fixed window

framework มีตัวนี้ให้แล้วคือ `core.RateLimit(cache, limit, window)` — พร้อม header
`X-RateLimit-*`, `Retry-After` และ key แยกตาม route (ดู
[Middleware](./middleware.md)) โค้ดข้างล่างคือสิ่งที่มันทำอยู่ข้างใน เก็บไว้ให้ดูตรงนี้
เพราะการตัดสินใจสองข้อถัดจากโค้ดคือสิ่งที่ควรเอาไปใช้กับ limiter ที่เขียนเอง:

```go
func RateLimit(app *core.App, limit int64, window time.Duration) echo.MiddlewareFunc {
    return func(next echo.HandlerFunc) echo.HandlerFunc {
        return func(ec *echo.Context) error {
            key := fmt.Sprintf("rate:%s:%s", ec.Path(), ec.RealIP())

            n, err := app.Cache().Incr(key, 1, window)
            if err != nil {
                return next(ec)     // a cache failure is not a 429
            }
            if n > limit {
                return core.New(http.StatusTooManyRequests, "TOO_MANY_REQUESTS",
                    "too many requests")
            }
            return next(ec)
        }
    }
}
```

```go
e.Use(RateLimit(app, 100, time.Minute))                  // everywhere
e.POST("/login", Login, RateLimit(app, 5, time.Minute))  // one route
```

สองข้อในโค้ดนี้ที่ควรทำตาม:

- **window อยู่ใน TTL ของ key ไม่ใช่ timestamp ที่ต้องเอามาเทียบ** ไม่ต้องคำนวณเวลา
  ไม่ต้องตามเก็บกวาด
- **cache error แล้วปล่อย request ผ่าน** rate limiter ที่ fail closed ทำให้ redis สะดุดนิดเดียว
  กลายเป็นล่มทั้งระบบ ให้ fail open เว้นแต่สิ่งที่จำกัดอยู่นั้นแพงกว่าการที่ระบบล่ม

<a id="what-a-fixed-window-is-not"></a>

### สิ่งที่ fixed window ไม่ได้ให้

fixed window รีเซ็ตพร้อมกันทีเดียว client จึงส่ง `limit` request ตอน `0:59`
แล้วส่งอีก `limit` ตอน `1:00` ได้ — เป็นสองเท่าของอัตราที่ตั้งใจไว้ภายในช่วงสองวินาที
ยอมรับได้ถ้าใช้ป้องกัน database แต่ยอมรับไม่ได้ถ้าใช้วัดปริมาณของที่ต้องเก็บเงิน

กรณีหลังให้ใช้ sliding window บน sorted set ผ่าน raw client หรือ token bucket ใน Lua script —
ทั้งสองแบบต้องลงไปใช้ `Redis()`:

```go
rdb := c.Redis()   // sorted set of request timestamps, trimmed by score
```

<a id="counters-worth-having"></a>

## Counter ที่ควรมี

```go
// per-account, not just per-IP: a NAT is one IP for a whole office
c.Incr("rate:login:"+email, 1, 15*time.Minute)

// something expensive, limited per tenant
c.Incr("export:"+tenantID, 1, time.Hour)

// a metric nobody has to query a database for
c.Incr("views:post:"+id, 1, core.NoExpiry)
```

ให้ rate limit ที่สิ่งที่กำลังปกป้อง ถ้าจำกัดการ login ด้วย IP อย่างเดียว การโจมตีแบบกระจายหลายเครื่อง
จะหลุดเข้ามาได้ แถมคนทั้งออฟฟิศโดนล็อกไปด้วย ถ้าจำกัดด้วยบัญชีอย่างเดียว ผู้โจมตีคนเดียวก็ไล่ลองได้เป็นพันบัญชี
ให้ทำทั้งสองอย่าง โดยตั้ง limit คนละค่า

<a id="counters-are-not-durable"></a>

## Counter ไม่ใช่ที่เก็บถาวร

counter ใน redis หายได้เมื่อ flush เมื่อโดน evict หรือเมื่อ restart โดยไม่ได้เปิด persistence
ถ้าเป็น rate limit ก็ไม่เป็นไร — window เริ่มใหม่ ไม่มีใครเดือดร้อน —
แต่ใช้ไม่ได้กับอะไรก็ตามที่จะมีคนอ่านเป็นยอดรวม

| ใช้ `Incr` กับ | อย่าใช้กับ |
|---|---|
| rate limit และโควตาภายใน window | counter สำหรับเก็บเงิน |
| "ดูไปกี่ครั้ง โดยประมาณ" | อะไรก็ตามที่ต้องกระทบยอดกับเงิน |
| debounce และ throttle | จำนวน stock — [ใช้ database](./repository-writes.md#atomic-arithmetic) |

ถ้ายอดวิวต้องถูกต้องในท้ายที่สุด ให้บวกใน redis แล้วเขียนลง database เป็นระยะด้วย
[job](./jobs.md) cache รับอัตราการเขียนไป ส่วน database เก็บค่าจริง

<a id="on-a-disabled-cache"></a>

## เมื่อ cache เป็น disabled

`Incr` ตอบ **ศูนย์** ซึ่งเป็นคำตอบเดียวที่ตรงความจริง — ไม่มี counter กลางก็ไม่มีอะไรให้นับ —
แต่แปลว่า limit ที่สร้างบนค่านี้ไม่มีวันทำงาน:

```go
if n > limit { … }   // n is always 0 with no redis: never triggers
```

environment ที่ไม่มี redis จึงไม่มี rate limit บังคับใช้เลย ปกติแล้วถูกต้อง
(laptop ของ dev ไม่ควรมา rate limit ตัว dev เอง) ถ้ากรณีไหนไม่ใช่ ให้บอกออกมาให้ชัด:

```go
if !c.Enabled() {
    ctx.Log().Warn("rate limiting is disabled: no cache configured")
}
```

<a id="decrementing-a-stock-counter"></a>

## การลด counter ของ stock

แบบที่ชวนให้เขียนนั้นผิด:

```go
// ❌ two requests can both see 1 remaining
n, _ := c.Incr("stock:"+sku, 0, core.NoExpiry)
if n > 0 {
    c.Incr("stock:"+sku, -1, core.NoExpiry)
}
```

ให้ลด **ก่อน** แล้วค่อยเช็กผล เพราะส่วนที่ atomic คือการลด:

```go
// ✅ exactly one caller can be the one that took it to 0
n, _ := c.Incr("stock:"+sku, -1, core.NoExpiry)
if n < 0 {
    c.Incr("stock:"+sku, 1, core.NoExpiry)   // put it back
    return ctx.NewError(nil, emsgs.OutOfStock)
}
```

และถ้าเป็น stock จริง ให้ทำใน database แทน — counter ใน redis ที่ไม่ตรงกับตาราง orders
คือ incident ไม่ใช่ cache miss
