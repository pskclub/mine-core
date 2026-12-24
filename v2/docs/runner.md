# Runner

`core.Runner` สตาร์ททุกส่วนของ service และ — ที่สำคัญกว่า — **ปิดมันตามลำดับที่ถูก**

```go
r := core.NewRunner(app,
    core.RunHTTP(e),
    core.RunScheduler(sc),
    core.RunJobs(sc.Runner()),
)
if err := r.Run(); err != nil {
    log.Fatal(err)
}
```

## ทำไมต้องมี

การปิด service ไม่ใช่ "ปิดทุกอย่าง" มันคือลำดับ และการทำผิดลำดับคือสิ่งที่เปลี่ยน deploy
ธรรมดาให้กลายเป็น 500 เป็นชุดกับ job ที่ค้างครึ่งทาง

1. **หยุดรับงานใหม่** — ปฏิเสธ connection ใหม่, หยุด cron tick, หยุดดึงจาก queue
2. **ปล่อยให้งานที่ค้างอยู่จบ** ภายใน deadline
3. **แล้วค่อยปิด pool** ที่งานพวกนั้นใช้อยู่

[`StartHTTPServer`](./http.md) ทำให้แล้วสำหรับ process ที่ serve HTTP อย่างเดียว
`Runner` ทำให้สำหรับ process ที่มี job, scheduler และ pub/sub subscriber ด้วย — ซึ่งเป็น
เคสที่เขียนเองได้ง่าย และเขียนผิดง่ายกว่า

ลำดับที่ Runner เดิน:

| ลำดับ | ทำอะไร | เวลาที่ให้ |
|---|---|---|
| 1 | **HTTP**: ปฏิเสธ connection ใหม่ แล้วรอ request ที่ค้างให้ตอบจนจบ | `WithDrainTimeout` |
| 2 | `BeforeStop` hooks | นับ `WithDrainTimeout` ใหม่ ใช้ร่วมกันข้อ 2–4 |
| 3 | หยุด scheduler + MQ consumer ซึ่งเป็นแหล่งงานใหม่ | 〃 |
| 4 | drain job runner แล้ว service อื่นๆ แล้ว `ModuleSet.Stop` | 〃 |
| 5 | `app.Shutdown()` หยุด subscriber แล้วปิด pool — ตอนนี้ไม่มีใครถืออยู่แล้ว | `WithCloseTimeout` |
| 6 | `AfterStop` hooks สิ่งสุดท้ายก่อน process จบ | ไม่จำกัด |

::: warning
**`BeforeStop` ทำงานหลัง HTTP drain เสร็จแล้ว ไม่ใช่ก่อน** scheduler กับ consumer ก็ยังทำงานอยู่ระหว่างที่รอ request
สิ่งที่ต้องทำ*ก่อน*หยุดรับ request จึงใส่ใน `BeforeStop` ไม่ได้ ดู
[ทำบางอย่างก่อน HTTP เริ่ม drain](#before-the-http-drain) (process ที่ไม่มี `RunHTTP` เริ่มที่ข้อ 2 เลย)
:::

## Boot log

`Runner` เรียก `app.LogCapabilities()` เป็นอย่างแรก แล้วแต่ละส่วนรายงานตัวเองตอน
start — process นี้ต่ออะไรไว้, มี job อะไร, ยิงครั้งต่อไปเมื่อไหร่, ฟัง queue ไหน,
bind ที่ port ไหน ดู [Boot log](./logging-practices.md#boot-log)

## Options

```go
core.RunHTTP(e)              // *core.Server
core.RunScheduler(sc)        // *core.Scheduler
core.RunJobs(sc.Runner())    // *core.JobRunner — ตัวเดียวกับที่ scheduler ป้อน
core.RunMQ(c...)             // core.IMQConsumer — start ท้ายสุด, หยุดแรกสุด
core.RunModules(mods)        // *core.ModuleSet — ดู Modules
core.RunService(s...)        // อะไรก็ได้ที่มี Start() error / Stop(ctx) error

core.WithDrainTimeout(20*time.Second)
core.WithCloseTimeout(10*time.Second)
core.BeforeStop(func(ctx context.Context) error { return flushBuffer(ctx) })   // หลัง HTTP drain, pool ยังเปิดอยู่
core.AfterStop(func() { log.Println("bye") })
```

::: warning
**เวลาปิดทั้งหมดต้องน้อยกว่า `terminationGracePeriodSeconds` ของ Kubernetes** ไม่งั้น process ถูกฆ่ากลาง drain
แล้วลำดับทั้งหมดข้างบนก็ไม่เคยเกิดขึ้นจริง drain ของ HTTP กับของส่วนที่เหลือนับแยกกัน กรณีแย่สุดจึงเป็น

`WithDrainTimeout × 2 + WithCloseTimeout`

ค่า default คือ 10 × 2 + 10 = 30 วินาที **เท่ากับ** grace period ตั้งต้นของ Kubernetes พอดี ไม่เหลือเผื่อ
ให้ลดเวลาลง หรือตั้ง `terminationGracePeriodSeconds` เป็น 45 ขึ้นไป ถ้ามี job ที่ไม่เช็ก `IsStopping()` ให้บวก
`StopGrace` (30 วินาที) ของมันเพิ่มด้วย
:::

<a id="before-the-http-drain"></a>

## ทำบางอย่างก่อน HTTP เริ่ม drain

ถอนตัวออกจาก service registry หรือปิด SSE กับ websocket ที่ไม่มีวันจบเอง ต้องเกิดตอนที่ server ยังรับ request อยู่
ให้ดักสัญญาณเองแล้วค่อยบอก Runner ให้หยุดด้วย `RunContext`:

```go
sig, stop := signal.NotifyContext(context.Background(), core.ShutdownSignals...)
defer stop()

ctx, cancel := context.WithCancel(context.Background())
defer cancel()

go func() {
    <-sig.Done()
    _ = registry.Deregister()   // ยังรับ request ตามปกติ
    hub.CloseAll()              // ปิด SSE / websocket ไม่งั้น drain รอจนหมดเวลา
    cancel()                    // จากตรงนี้ HTTP เริ่ม drain
}()

if err := core.NewRunner(app, opts...).RunContext(ctx); err != nil {
    log.Fatal(err)
}
```

## RunnerService

อะไรก็ได้ที่มี start กับ stop — gRPC server, consumer ของ library อื่น, metrics
exporter `Start` ต้องไม่ block

```go
type RunnerService interface {
    Start() error
    Stop(ctx context.Context) error
}
```

`IMQConsumer` กับ `ISubscriber` ใส่ตรงนี้ **ไม่ได้** — เมธอดคืน `IError` ไม่ใช่ `error`
signature จึงไม่ตรงกับ interface และ compile ไม่ผ่าน `App` จำ subscriber ไว้ตั้งแต่ตอนสร้าง
และ `app.Shutdown()` หยุดให้ในขั้นที่ 5 อยู่แล้ว ส่วน consumer ที่ต้องการให้ Runner
**start** ให้ด้วย และหยุดตั้งแต่ขั้นที่ 3 ใช้ `core.RunMQ(c)`

## Modules

`core.RunModules(mods)` mount [module](./modules.md) ทุกตัวเข้ากับสิ่งที่ Runner ถืออยู่ —
job กับ cron เมื่อมี scheduler, route เมื่อมี server, consumer เมื่อมี `RunMQ` — ก่อนอะไร
จะ start ทั้งสิ้น extension point ที่ role นี้ไม่มีที่ให้ต่อ จะถูกข้ามและ**บอกชื่อไว้ใน boot
log** (`skipped=[cron]`)

## role เดียว หรือทั้งหมดใน process เดียว

```go
switch app.ENV().String("role") {
case "worker":
    core.NewRunner(app, core.RunScheduler(sc), core.RunJobs(sc.Runner())).Run()
case "all":
    core.NewRunner(app, core.RunHTTP(e), core.RunScheduler(sc), core.RunJobs(sc.Runner())).Run()
default:
    core.NewRunner(app, core.RunHTTP(e)).Run()
}
```

ดู [Lifecycle & roles](./lifecycle.md) สำหรับเรื่อง replica ของแต่ละ role

## start ไม่สำเร็จ

ถ้าอะไรสตาร์ทไม่ขึ้น Runner **หยุดสิ่งที่สตาร์ทไปแล้ว** ก่อนคืน error — start ครึ่งๆ ไม่
ทิ้ง scheduler ที่ tick เข้า service ที่จะไม่มีวัน serve

## หยุดจากข้างนอก

`Run()` block จนได้ SIGINT/SIGTERM `RunContext(ctx)` block จนกว่า ctx จะถูก cancel —
สำหรับ test หรือ process ที่ตัดสินใจหยุดเอง `Stop()` สั่งปิดจากที่ไหนก็ได้ และเรียกซ้ำได้
