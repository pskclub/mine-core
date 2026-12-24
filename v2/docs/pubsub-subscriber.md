# Subscribers

subscriber จับคู่ channel เข้ากับ handler แบบเดียวกับที่ HTTP server จับคู่ route เข้ากับ handler
มันดูแลให้ทั้ง subscription, `IContext` ของแต่ละ message, การ recover จาก panic, เพดาน concurrency
และการรอ handler ที่ค้างอยู่ให้จบตอน shutdown

```go
func main() {
    app, _ := core.NewApp(env, core.WithCache("default", redis))
    defer app.Shutdown(context.Background())

    sub := app.NewSubscriber()

    sub.On("user.updated", func(ctx core.IContext, msg *core.PubSubMessage) error {
        user, err := core.BindMessage[User](msg)
        if err != nil {
            return err
        }
        return core.SetJSON(ctx.Cache(), "user:"+user.ID, user, time.Minute)
    })

    sub.OnPattern("order.*", func(ctx core.IContext, msg *core.PubSubMessage) error {
        ctx.Log().Info("order event", "channel", msg.Channel)
        return nil
    })

    if err := sub.Start(); err != nil {
        panic(err)
    }
    core.StartHTTPServer(server)   // the subscriber runs alongside
}
```

## The handler

```go
type PubSubHandler func(ctx IContext, msg *PubSubMessage) error
```

message แต่ละตัวได้ **`IContext` เต็มตัว** ใน `ModeMQ` ทั้ง logger, database, cache, Sentry scope
และ transaction ของตัวเอง จึงเขียนเหมือน HTTP handler หรือ job ทุกอย่าง
และอะไรที่ใช้ได้จาก request ก็ใช้ได้จากตรงนี้

```go
sub.On("order.created", func(ctx core.IContext, msg *core.PubSubMessage) error {
    id := msg.String()

    order, err := repository.New[Order](ctx).FindOne("id = ?", id)
    if errors.Is(err, errmsgs.NotFound) {
        ctx.Log().Warn("order not found", "id", id)
        return nil            // nothing to retry against — do not fail
    }
    if err != nil {
        return err
    }
    return notify(ctx, order)
})
```

<a id="what-returning-an-error-does"></a>

### คืน error แล้วเกิดอะไรขึ้น

error จะถูก log และรายงานไป Sentry แต่ **ไม่มีการส่งซ้ำ** เพราะ pub/sub ไม่มีกลไกส่งซ้ำ
error จึงเป็นบันทึกว่าอะไรพลาด ไม่ใช่คำขอให้ลองใหม่

panic จบแค่ message นั้น process ไม่ตายไปด้วย

แปลว่า error ที่คืนมีไว้เพื่อ *observability* และการตัดสินว่า "เรื่องนี้ควร alert ไหม"
เป็นหน้าที่ของคนเขียน handler
กรณีหา row ไม่เจอเพราะ message มาถึงก่อน commit เป็นแค่ noise แต่การเรียก service ปลายทางแล้วพังไม่ใช่

<a id="reading-the-payload"></a>

## อ่าน payload

```go
user, err := core.BindMessage[User](msg)   // typed, generic

var user User
err := msg.Bind(&user)                     // into an existing value

id := msg.String()                         // raw, for a plain-string payload

msg.Channel   // "order.created" — without the prefix
msg.Pattern   // "order.*" — the glob that matched, for a pattern subscription
msg.Payload   // []byte
```

<a id="exact-channels-and-patterns"></a>

## Channel แบบชื่อตรงตัวและแบบ pattern

```go
sub.On("user.updated", handler)       // exact
sub.OnPattern("order.*", handler)     // glob
```

ลงทะเบียน channel เดิมซ้ำจะ **แทนที่** handler ตัวแรก เพราะหนึ่ง channel มี handler เดียว ไม่ใช่ list
ถ้าต้องทำสองอย่าง ให้เรียกทั้งคู่จาก handler เดียว หรือรัน subscriber สองตัว

เบื้องหลัง subscriber เปิด subscription อย่างมาก **สอง** อัน อันหนึ่งสำหรับชื่อตรงตัวทั้งหมด
อีกอันสำหรับ glob ทั้งหมด ไม่ได้เปิดหนึ่ง connection ต่อหนึ่ง channel

## Options

```go
app.NewSubscriber(
    core.WithSubscriberConcurrency(8),          // default 1 (keeps arrival order)
    core.WithSubscriberTimeout(10*time.Second), // default 30s per message
    core.WithSubscriberCache("events"),         // default "default"
)
```

### Concurrency

default ของ concurrency คือ **1** message จึงถูกจัดการตามลำดับที่มาถึง
ถ้า handler ไม่ขึ้นต่อกันก็เพิ่มได้:

```go
core.WithSubscriberConcurrency(8)
```

ไม่ว่าจะตั้งเท่าไหร่ read loop ก็ยังทำทีละ message มีแค่ handler ที่กระจายออกไป
การเพิ่มค่านี้จึงแลกลำดับกับ throughput เท่านั้น ไม่มีอย่างอื่น ให้คงไว้ที่ 1 ถ้า message สองตัวของ entity
*เดียวกัน* จะแข่งกันเอง เช่น `user.updated` สองตัวของ user คนเดียว ถ้าทำสลับลำดับก็จะ cache ตัวเก่าไว้

### Timeout

default คือ 30 วินาที handler ที่เกินเวลาจะโดน cancel context
message ที่ค้างจึงยึด worker ตัวเดียวที่มีอยู่ไปตลอดไม่ได้:

```go
core.WithSubscriberTimeout(5 * time.Second)
```

การ cancel ต้องอาศัยความร่วมมือ context โดน cancel แล้ว แต่ handler ยังต้องรับรู้เอง
ซึ่งเกิดขึ้นให้อัตโนมัติกับทุกอย่างที่ใช้ `ctx` (query ลง database, `Requester`, การเรียก cache)
แต่ไม่เกิดเลยกับ loop ที่วนรัวโดยไม่เคยเช็ก

<a id="a-dedicated-cache"></a>

### แยก cache เฉพาะ

```go
core.WithSubscriberCache("events")
```

คุ้มที่จะทำเมื่อ pub/sub มี traffic หนัก: subscriber ที่ตามไม่ทันจะโดน redis ตัดการเชื่อมต่อ
และการแยกออกจาก instance ที่เก็บ hot key ทำให้แรงกดดันนั้นไม่ไปตกกับ cache ที่เส้นทางของ request ต้องพึ่ง

## Lifecycle

```go
sub.Start()      // returns as soon as the subscriptions are live
sub.Running()    // has Start run and Stop not
sub.Stop(ctx)    // idempotent; waits for in-flight handlers up to the deadline
```

`Start` ไม่ block งานเดินอยู่เบื้องหลัง service จึงรัน HTTP server กับ subscriber
ใน process เดียวกันได้

`app.Shutdown` หยุด subscriber ทุกตัวที่มันสร้างให้ **ก่อน** ปิด pool ที่ subscriber อ่านอยู่
และรอ handler ที่ยังทำงานค้างภายใน deadline ของ context ลำดับนี้คือประเด็นสำคัญ:
ถ้า subscriber ยังส่งงานให้ handler ต่อทั้งที่ connection ปิดไปแล้ว จะได้ error ออกมาเป็นชุดตอนกำลังปิดตัว

```go
defer app.Shutdown(context.Background())
```

<a id="errors-from-start"></a>

### Error จาก Start

| Error | ความหมาย |
|---|---|
| `SUBSCRIBER_EMPTY` | ยังไม่ได้ลงทะเบียน handler — เรียก `Start` ก่อน `On` |
| `SUBSCRIBER_RUNNING` | start ไปแล้ว |
| `PUBSUB_DISABLED` | ไม่ได้ตั้งค่า cache ไว้ |

`PUBSUB_DISABLED` ตั้งใจให้ทำงานต่อไม่ได้ แทนที่จะไม่ทำอะไรแบบเงียบๆ เพราะ subscriber ที่ไม่ได้รับอะไรเลยตลอดไป
คือ service ที่ดูปกติดีทั้งที่ไม่ได้ทำงานของตัวเองเลย และเป็นความผิดพลาดที่ทุกคนมารู้เอาตอนผ่านไปหนึ่งสัปดาห์

<a id="running-one-as-its-own-process"></a>

## รันเป็น process แยก

subscriber ไม่จำเป็นต้องมี HTTP server ถ้าจะ deploy แบบมีแต่ consumer
ก็คือ `main` ที่ start subscriber ขึ้นมาแล้วรอ:

```go
func main() {
    app, err := core.NewApp(env, core.WithCache("default", redis), core.WithSQL("default", db))
    if err != nil {
        panic(err)
    }

    sub := app.NewSubscriber(core.WithSubscriberConcurrency(4))
    sub.On("order.created", handleOrderCreated)
    if err := sub.Start(); err != nil {
        panic(err)
    }

    quit := make(chan os.Signal, 1)
    signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
    <-quit

    ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
    defer cancel()
    _ = app.Shutdown(ctx)
}
```

ดู [Lifecycle & roles](./lifecycle.md) เรื่องการรัน binary เดียวกันในหลาย role
