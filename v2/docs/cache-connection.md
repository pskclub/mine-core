# Connection & backends

```go
redis, err := core.NewCache(env)          // uses CACHE_* / CACHE_CONNECTION_STRING
if err != nil {
    panic(err)
}
app, _ := core.NewApp(env, core.WithCache("default", redis))
defer app.Shutdown(context.Background())
```

`NewCache` จะ PING ก่อน return ถ้าตั้งค่า cache ผิดจึงพังตั้งแต่ตอน boot
ไม่ใช่รอไปพังที่ request แรกที่แตะ cache

<a id="three-backends"></a>

## backend สามแบบ

| Constructor | คืออะไร | ใช้กับ |
|---|---|---|
| `core.NewCache(env)` | redis (standalone, cluster หรือ sentinel) | ทุกอย่างที่มีมากกว่าหนึ่ง replica |
| `core.NewMemoryCache()` | อยู่ใน process | dev, test, เครื่องมือที่รัน instance เดียว |
| `core.NewNoopCache()` | ไม่เก็บอะไรเลย | สิ่งที่ service ได้เมื่อไม่ได้ตั้งค่า cache |

memory cache เป็น cache **ของจริง** — encode แบบเดียวกัน หมดอายุจริง counter เป็น atomic
lock กับ pub/sub ใช้งานได้ — แต่ข้าม process ไม่ได้ มีสอง replica ก็ได้ cache คนละก้อน
จึงไม่เหมาะกับอะไรก็ตามที่ต้องประสานกันข้าม instance: rate limit จะปล่อยให้ replica ละ *N*
lock จะไม่ได้กันอะไรเลย และ message สั่ง invalidate จะไปไม่ถึง replica อีกครึ่งหนึ่ง

```go
c := core.NewMemoryCache()
defer c.Close()
app, _ := core.NewApp(env, core.WithCache("default", c))
```

<a id="deployment-shapes"></a>

## รูปแบบการ deploy

รูปแบบเลือกที่ configuration ไม่ใช่ในโค้ด — ทั้งสามแบบได้ `ICache` ตัวเดียวกันกลับมา:

**Standalone**

```sh
CACHE_HOST=redis
CACHE_PORT=6379
CACHE_PASSWORD=secret
CACHE_DB=0
```

**Cluster** — ใส่หลาย address ไม่ต้องมีชื่อ master:

```sh
CACHE_ADDRS=redis-0:6379,redis-1:6379,redis-2:6379
```

**Sentinel** — พอตั้งชื่อ master แล้ว address ที่ใส่ *คือ* ตัว sentinel:

```sh
CACHE_ADDRS=sentinel-0:26379,sentinel-1:26379,sentinel-2:26379
CACHE_MASTER_NAME=mymaster
CACHE_SENTINEL_PASSWORD=…
```

**URI** — ถ้าตั้งไว้ จะชนะค่าที่แยกเป็น field:

```sh
CACHE_CONNECTION_STRING=redis://:pass@host:6379/0
CACHE_CONNECTION_STRING=rediss://:pass@host:6380/0     # TLS
```

> ใน **cluster** key ที่คำสั่งเดียวแตะต้องอยู่ slot เดียวกัน ตัวที่ต้องระวังคือ `MGet`,
> `MSet` และ `DelByPrefix` กับ key ที่กระจายกันอยู่ — client จัดการเรื่อง routing ให้
> แต่คำสั่งที่คร่อมหลาย slot คือหลาย round trip ไม่ใช่รอบเดียว

## TLS

```sh
CACHE_TLS=true                 # with discrete fields
CACHE_TLS_SKIP_VERIFY=false    # self-signed certificates only
```

ถ้าใช้ URI ให้เปลี่ยนเป็น `rediss://` แทน ส่วน `CACHE_TLS_SKIP_VERIFY=true` จะปิดการตรวจ certificate —
มีไว้สำหรับ instance ที่ใช้ตอนพัฒนาซึ่งใช้ self-signed certificate
ถ้าเปิดใน production ก็เท่ากับทิ้งการป้องกันอย่างเดียวที่ TLS ให้อยู่

<a id="pool-and-timeouts"></a>

## Pool และ timeout

```sh
CACHE_POOL_SIZE=50
CACHE_MIN_IDLE_CONNS=5
CACHE_DIAL_TIMEOUT=5     # seconds; also bounds the PING at boot
CACHE_READ_TIMEOUT=3     # seconds
CACHE_WRITE_TIMEOUT=3    # seconds
CACHE_MAX_RETRIES=3      # -1 disables retrying
```

ตัวที่สำคัญคือ `CACHE_READ_TIMEOUT` ถ้าไม่ตั้งไว้ redis ที่หยุดตอบแต่ยังไม่ปิด connection
จะยึดทุก request ที่แตะ cache ไว้จนกว่าอย่างอื่นจะยอมแพ้ไปก่อน cache ควรทำให้ request เร็วขึ้น
แต่ cache ที่ไม่มี read timeout ทำให้ทุก request ใน service ช้ากว่าตอนไม่มี cache เลยได้

key ทุกตัวพร้อมค่า default อยู่ที่ [Configuration → Cache](./env.md#cache-redis)

## Namespacing

`CACHE_PREFIX` แยก namespace ให้ทุก key **และทุก channel** เมื่อหลาย instance ใช้ redis ร่วมกัน
ให้ตั้งแยกทั้งตาม service *และ* ตาม environment เพื่อไม่ให้ staging อ่าน — หรือ invalidate —
key ของ production ได้:

```sh
CACHE_PREFIX=orders-staging
```

`WithPrefix` ซอย namespace ให้แคบลงอีก ใช้วิธีนี้เพื่อให้ namespace ราย tenant หรือราย feature
แยกขาดจากที่อื่นจริง:

```go
otp := ctx.Cache().WithPrefix("otp")
otp.Set("0812345678", code, 5*time.Minute)   // "<CACHE_PREFIX>otp:0812345678"

n, _ := otp.DelByPrefix("")                  // clears only the otp namespace
```

`:` จะถูกเติมต่อท้าย prefix ให้เองถ้ายังไม่มี ส่วน `Prefix()` คืนค่า prefix ที่ใช้อยู่จริง
แต่ `Redis()` **ไม่** ใส่ prefix ให้ — เมื่อลงไปใช้ raw client ต้องประกอบ key ด้วย `Prefix()` เอง:

```go
rdb := ctx.Cache().Redis()
rdb.XAdd(ctx, &redis.XAddArgs{Stream: ctx.Cache().Prefix() + "events", …})
```

<a id="named-connections"></a>

## ตั้งชื่อให้หลาย connection

```go
app, _ := core.NewApp(env,
    core.WithCache("default", sessions),
    core.WithCache("events", eventsRedis),
)
```

```go
ctx.Cache()                // "default"
ctx.Caches("events")       // a named one
app.NewSubscriber(core.WithSubscriberCache("events"))
```

คุ้มที่จะแยกเมื่อ instance หนึ่งเก็บ key เล็กๆ ที่ถูกใช้ถี่ และอีก instance รับ traffic ของ pub/sub —
consumer ที่ช้าบนตัวหลังจะได้ไม่ทำให้ตัวแรกสะดุดไปด้วย

<a id="health-checks"></a>

## Health check

```go
if err := ctx.Cache().Ping(); err != nil {
    // readiness, not liveness
}
```

คิดให้ดีก่อนจะให้ readiness ไม่ผ่านเพราะ cache ถ้า service ยัง degrade ได้ถูกต้องเมื่อไม่มี cache —
ซึ่งเป็นสิ่งที่ disabled cache ออกแบบมาให้ — การถอด pod ออกจาก rotation
คือการเปลี่ยน cache ที่ช้าให้กลายเป็นระบบล่ม

<a id="custom-context"></a>

## ใช้ context อื่น

การเรียก cache ผูกอยู่กับ request พอ request ถูก cancel การเรียกนั้นก็ถูกทิ้งไปด้วย
ถ้างานต้องอยู่นานกว่า request ให้ผูกกับ context อื่น:

```go
bg, cancel := context.WithTimeout(context.Background(), 2*time.Second)
defer cancel()
core.GetJSON[User](ctx.Cache().WithContext(bg), "user:1")
```

## Shutdown

`app.Shutdown(ctx)` ปิด cache ทุกตัวที่ส่งให้ app หลังจากหยุด
[subscriber](./pubsub-subscriber.md) ที่อ่านจาก cache เหล่านั้นแล้ว การส่ง cache ให้
`core.WithCache` คือการโอนหน้าที่นี้ไป — อย่าเรียก `Close()` ซ้ำเอง
