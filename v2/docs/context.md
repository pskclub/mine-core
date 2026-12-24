# Context & App

`App` เป็นเจ้าของ resource ที่อยู่ยาว (connection pool, logger หลัก, HTTP client
ที่ใช้ร่วมกัน) และสร้างครั้งเดียวตอน startup ส่วน `IContext` คือ container
ประจำแต่ละ request/job ที่แตกมาจาก App — มันพกทุก capability ไว้
และตัวมันเอง **คือ** ambient `context.Context`

## App (bootstrap)

```go
env, _  := core.NewEnv()
db, _   := core.NewDatabase(env)
redis, _ := core.NewCache(env)

app, err := core.NewApp(env,
    core.WithSQL("default", db),
    core.WithSQL("readonly", replicaDB), // named connections
    core.WithCache("default", redis),
    core.WithMongo("default", mongo),
    core.WithMQ(mq),
    // core.WithLogger(customLogger), core.WithRequester(customClient)
)
defer app.Shutdown(context.Background()) // closes pools once, at exit
```

`App` methods: `Config() *ENVConfig`, `ENV() IENV`, `Log() ILogger`,
`NewContext(ctx, mode...) IContext`, `Shutdown(ctx) IError`.

> pool มีอายุเท่ากับ App — ไม่มีการสร้างหรือปิดต่อ request จุดนี้แก้บั๊กของ v1
> ที่ `IContext.Close()` ปิด pool ที่ใช้ร่วมกันทิ้งทุก request

<a id="icontext-per-request-job"></a>

## IContext (หนึ่งตัวต่อ request/job)

ชั้น delivery สร้างให้อยู่แล้ว (`WithHTTPContext`, scheduler, MQ consumer)
ถ้าต้องสร้างเอง:

```go
ctx := app.NewContext(context.Background(), core.ModeCron)
```

capability — ทุกตัวคืน handle ที่ **ผูกกับ context ของ request ไว้แล้ว**:

```go
ctx.DB()                 // *gorm.DB (default connection, ctx-bound)
ctx.DBS("readonly")      // named connection
ctx.Cache()              // ICache      / ctx.Caches("name")
ctx.PubSub()             // IPubSub (the default cache's)
ctx.DBMongo()            // IMongoDB    / ctx.DBSMongo("name")
ctx.MQ()                 // IMQ
ctx.Storage()            // IStorage (S3)
ctx.ENV()                // IENV
ctx.Log()                // ILogger (with request_id/trace attrs)
ctx.Mode()               // ModeHTTP | ModeCron | ModeMQ | ModeTest
```

มีแค่ `ctx.DB()` / `ctx.DBS()` ที่คืน `nil` เมื่อไม่ได้ตั้งค่า — `*gorm.DB` ไม่มีรูปแบบ
"ปิดอยู่" ให้คืน ที่เหลือคืน handle เสมอ ไม่มีวัน panic เพราะ nil interface:

- `ctx.Cache()` / `ctx.PubSub()` คืน handle ที่ปิดอยู่ อ่าน miss เขียนทิ้ง —
  cache-aside code จึงรันได้ทั้งที่มีและไม่มี redis
- `ctx.MQ()` / `ctx.Storage()` / `ctx.DBSMongo()` คืน handle ที่ทุกคำสั่ง fail พร้อม code
  ที่บอกว่า config ตัวไหนหาย (`MQ_DISABLED`, `STORAGE_DISABLED`, `MONGO_DISABLED`)
  กลุ่มนี้ **ไม่** degrade เงียบๆ: cache miss คำนวณใหม่ได้ แต่ไฟล์ที่ถูกทิ้งและ message ที่
  ไม่มีใครได้รับ เอาคืนไม่ได้

`Enabled()` บอกได้ว่า handle ที่ได้มาเป็นตัวจริงหรือตัวที่ปิดอยู่

## method บน context หรือ function ที่รับ context

```go
// method — capability ที่ request "มี"
ctx.DB()  ctx.Cache()  ctx.Log()  ctx.Sentry()  ctx.ENV()

// function — สิ่งที่โค้ด "ไปทำ" กับข้างนอก
core.Requester(ctx)          // เรียก HTTP ออกไป
core.Mailer(ctx)             // ส่งเมล
core.Pusher(ctx)             // ส่ง push
repository.New[User](ctx)    // อ่าน/เขียน model
```

เหตุผลไม่ใช่เรื่องรสนิยม: **function form ใช้ได้ทุกที่ที่ method ใช้ได้ บวกอีกที่หนึ่ง** —
ฟังก์ชันที่ถือแค่ `context.Context` มันได้ทั้ง context binding, ไม่ต้องส่ง App ลงไปทีละชั้น,
และ handle ที่ไม่มีวันเป็น nil เหมือนกันหมด แต่ไม่บังคับให้ caller ถือ `IContext`

ผลคือ domain service ไม่ต้อง import framework เพื่อจะส่งเมล:

```go
// ไม่ต้องเปลี่ยนเป็น core.IContext เพียงเพื่อจะส่งอะไรออกไป
func (s *NotificationService) SendWelcome(ctx context.Context, u User) error {
    return core.Mailer(ctx).SendTemplate(msg, "welcome", u)
}
```

ใช้ได้เพราะ **App ติดอยู่บน context เอง** — `app.NewContext` ปัก App ลงไป และ context
ทุกตัวที่ derive ต่อจากนั้นยังพกมันไป แม้จะผ่านโค้ดที่ไม่รู้จัก core เลยก็ตาม context ที่ไม่มี
App (เช่น `context.Background()` ใน script) ได้ handle ที่ปิดอยู่ ไม่ใช่ nil

::: warning
`ctx.MQ()` กับ `ctx.Storage()` ยังเป็น method ด้วยเหตุผลทางประวัติศาสตร์ ทั้งคู่คือ
"สิ่งที่โค้ดไปทำ" ตามกฎข้างบน และจะเปลี่ยนเป็น function ที่รับ ctx เหมือนตัวอื่นใน
major ถัดไป โค้ดใหม่ที่เขียนใน service layer ใช้ผ่าน parameter ไปก่อนได้
:::

::: warning
**`ctx.Requester()` ถูกถอดออกแล้ว** เปลี่ยนเป็น `core.Requester(ctx)` ซึ่งให้
client ตัวเดียวกัน ผูก context เดียวกัน และ instrument เหมือนเดิมทุกอย่าง —
แก้ที่ call site อย่างเดียว ไม่ต้องแตะ wiring
:::

<a id="users-scoped-data"></a>

## ผู้ใช้และข้อมูลประจำ request

```go
ctx.SetUser(&core.ContextUser{ID: "u1", Email: "a@b.com"})
u := ctx.GetUser()
```

เก็บค่าประจำ request แบบ type-safe (แทน GetData/SetData ของ v1 ที่เป็น `interface{}`):

```go
core.Set(ctx, "trace_id", "abc")
id, ok := core.Get[string](ctx, "trace_id") // id is a string, no cast
```

`ctx.GetData/SetData/GetAllData` แบบไม่มี type ยังใช้ได้อยู่

## Errors

```go
return ctx.NewError(err, errmsgs.DBError)   // wraps err, logs at >=500
```

ดู [error-handling.md](./error-handling.md)

## App มีอายุเท่า process

`App` ถูกสร้างครั้งเดียวตอน start และปิดครั้งเดียวตอนจบ — การประกอบมัน, การเลือก
role (`api` / `worker` / `all`) และลำดับการ shutdown ที่ถูกต้อง อยู่ที่
[Lifecycle & Roles](./lifecycle.md)

<a id="custom-context-escape-hatch"></a>

## เปลี่ยน context ข้างใต้เอง (escape hatch)

```go
bg, cancel := context.WithTimeout(context.Background(), 30*time.Second)
defer cancel()
child := ctx.WithContext(bg) // same capabilities, different underlying context
```

<a id="work-that-outlives-the-request"></a>

### งานที่ต้องทำต่อหลัง request จบ

client ตัดสายเมื่อไหร่ `ctx` ถูกยกเลิก แล้วทุก query และ call ขาออกหยุดตาม งานที่ต้องจบให้ได้เลือกฐานของ context ใหม่ได้สองแบบ:

| | `context.WithoutCancel(ctx)` | `context.Background()` |
|---|---|---|
| ถูกยกเลิกพร้อม request | ไม่ | ไม่ |
| `core.Mailer(bg)`, `core.Requester(bg)`, `core.Pusher(bg)`, `core.Chat(bg)`, `core.LLM(bg)` | **หา App เจอ** ได้ตัวที่ตั้งค่าไว้ | ไม่เจอ ได้ตัวที่ปิดอยู่ หรือ requester กลางที่ไม่มี config |
| `ctx.WithContext(bg)` (`DB()`, `Cache()`, …) | ใช้ได้ | ใช้ได้ |
| `request_id` และ trace ใน log | ติดไปด้วย | หาย |
| ถ้า `ctx` อยู่ใน `core.DBTransaction` | **ยังอยู่ใน transaction เดิม** | ออกนอก transaction |

```go
bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
defer cancel()
job := ctx.WithContext(bg)
```

- ใส่ timeout เสมอ ไม่มีใครมายกเลิกให้แล้ว
- แถวสุดท้ายคือกับดัก: ใน transaction ให้ลงทะเบียนงานด้วย `core.AfterDBCommit` หรือใช้ `core.OutsideDBTransaction(ctx)`
  เป็นฐาน ไม่อย่างนั้น goroutine จะถือ transaction ที่จบไปแล้ว
- `Runner` ไม่รู้จัก goroutine ที่เปิดเอง ตอน deploy มันถูกตัดทิ้งกลางทางได้ งานที่หายไม่ได้ให้เป็น [job](./jobs.md)
