# Cache

`core.ICache` คือ wrapper ของ Redis ส่วน `ctx.Cache()` คืน handle ที่ผูกกับ context ของ request
ไว้แล้ว method ต่างๆ จึงไม่ต้องรับ `ctx` และ JSON helper เป็น generic ที่ type-safe

```go
c := ctx.Cache()
c.Set("user:1", user, time.Minute)

var u User
err := c.Get("user:1", &u)
```

<a id="ctx-cache-is-never-nil"></a>

## `ctx.Cache()` ไม่มีวันเป็น nil

service ที่ไม่ได้ตั้งค่า `CACHE_*` จะได้ cache แบบ **disabled**: อ่านทุกครั้งคือ miss
เขียนทุกครั้งถูกทิ้ง โค้ดแบบ cache-aside จึงรันได้เหมือนเดิมใน environment ที่ไม่มี redis แทนที่จะ panic

```go
// works identically with redis, with the memory cache, and with nothing at all
user, err := core.Remember(ctx.Cache(), "user:"+id, time.Minute, func() (User, error) {
    return loadUser(ctx, id)
})
```

ทางเลือกนี้มีราคา ก่อนจะพึ่ง cache แบบนี้ควรรู้ว่ามันทำให้คำตอบเปลี่ยนไปที่จุดไหนบ้าง:

| เมื่อ cache เป็น disabled | เกิดอะไรขึ้น | เพราะอะไร |
|---|---|---|
| `Get` | miss | ไม่มีอะไรเก็บอยู่ |
| `Set` | ถูกทิ้ง ไม่มี error | เขียน cache ไม่สำเร็จ ไม่ได้แปลว่า request ล้มเหลว |
| `Incr` | คืน 0 | ไม่มี counter กลางก็ไม่มีอะไรให้นับ — **rate limit ที่สร้างบนมันจึงไม่มีวันทำงาน** |
| `Lock` | ได้ lock | ถ้าไม่ให้ จะทำให้ deployment ที่มี instance เดียวทำงานนั้นไม่ได้เลย |
| `Subscribe` | **error** (`PUBSUB_DISABLED`) | subscriber ที่ไม่ได้รับอะไรเลยตลอดไปแบบเงียบๆ คือ service ที่ดูปกติดีทั้งที่ไม่ได้ทำงานสักชิ้น |

เส้นทางไหนต้องมี cache จริงๆ ให้เช็ก `Enabled()`:

```go
if !ctx.Cache().Enabled() {
    return ctx.NewError(nil, errmsgs.CacheError)   // this endpoint cannot work without it
}
```

<a id="what-this-section-covers"></a>

## หมวดนี้มีอะไรบ้าง

| หน้า | |
|---|---|
| [Connection & backends](./cache-connection.md) | redis, cluster, sentinel, TLS, memory backend, prefix |
| [Values & keys](./cache-operations.md) | get/set, การ encode, ทำทีละหลาย key, TTL, การ invalidate |
| [Counters & rate limits](./cache-counters.md) | `Incr` และ limiter แบบ fixed window |
| [Locks](./cache-locks.md) | กันไม่ให้ทำงานซ้อนกัน โดยไม่ค้างแม้ตัวที่ถือ lock จะ crash |
| [Cache-aside patterns](./cache-patterns.md) | `Remember`, stampede, กลยุทธ์การ invalidate |
| [Testing](./cache-testing.md) | memory backend พิสูจน์อะไรได้ และอะไรไม่ได้ |
| [Pub/Sub](./pubsub.md) | ฝั่ง publish/subscribe ของ connection เดียวกัน |

<a id="what-a-cache-is-for"></a>

## cache มีไว้ทำอะไร

cache คือ **สำเนา** ของสิ่งที่คำนวณใหม่ได้ ข้อตกลงมีแค่นี้ และกฎทุกข้อข้างล่างมาจากข้อนี้:

- cache หายแล้วข้อมูลต้องไม่หายตาม ถ้า redis มีสำเนาเดียวของข้อมูลนั้น มันไม่ใช่ cache แล้ว —
  มันคือ database ที่ไม่รับประกันว่าข้อมูลจะอยู่
- cache miss เป็นผลลัพธ์ปกติ ไม่ใช่ error โค้ดที่มองว่า miss คือความล้มเหลว
  ทำให้การ restart redis กลายเป็นระบบล่ม
- ทุก key ต้องหมดอายุ key ที่ไม่มีทั้ง TTL และเจ้าของคือ leak ที่จะโผล่มาอีกหลายเดือนให้หลัง
  ในรูปของ alert เรื่อง memory

```go
err := c.Get("user:1", &u)
if errors.Is(err, core.ErrCacheMiss) {
    // absent — recompute, do not fail
}
```

<a id="naming-keys"></a>

## การตั้งชื่อ key

key เป็น namespace ชั้นเดียวที่ทุกอย่างบน instance ใช้ร่วมกัน วางโครงสร้างให้มัน แล้วยึดตามนั้น:

```
user:42                    the entity
user:42:permissions        something derived from it
session:01HX…              a different kind of thing
rate:login:203.0.113.5     a counter, with what it counts in the name
lock:settle:42             a lock
```

สองนิสัยที่คุ้มค่า: เอา **ชนิด** ขึ้นก่อน `DelByPrefix` จะได้ใช้กับ key ทั้งประเภทได้
และใส่ **เวอร์ชัน** ไว้ใน key เมื่อรูปร่างของค่าอาจเปลี่ยน (`user:v2:42`) พอ deploy ที่แก้ struct ขึ้นไป
จะได้ไม่ต้องเดาว่าค่าเก่ายังอ่านได้หรือเปล่า

`CACHE_PREFIX` ครอบ namespace ให้ทุกอย่างข้างต้นอีกชั้น — ดู
[Namespacing](./cache-connection.md#namespacing)

<a id="the-interface"></a>

## interface ทั้งหมด

```go
type ICache interface {
    Get(key string, dest any) IError
    Set(key string, value any, ttl time.Duration) IError
    SetNX(key string, value any, ttl time.Duration) (bool, IError)
    GetDel(key string, dest any) IError
    MGet(keys ...string) (map[string][]byte, IError)
    MSet(values map[string]any, ttl time.Duration) IError
    Del(keys ...string) IError
    DelByPrefix(prefix string) (int64, IError)
    Exists(key string) (bool, IError)
    Expire(key string, ttl time.Duration) (bool, IError)
    TTL(key string) (time.Duration, IError)
    Incr(key string, delta int64, ttl time.Duration) (int64, IError)
    Lock(key string, ttl time.Duration) (ILock, IError)
    PubSub() IPubSub
    Ping() IError                           // readiness probe
    Enabled() bool
    Prefix() string
    WithPrefix(prefix string) ICache
    WithContext(ctx context.Context) ICache // escape hatch
    Redis() redis.UniversalClient           // raw client; nil for memory/disabled
    Close() IError
}
```

`Redis()` ไม่ใส่ prefix ให้ — ถ้าใช้ ต้องประกอบ key ด้วย `Prefix()` เอง
