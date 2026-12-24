# Pub/Sub

`core.IPubSub` คือ redis publish/subscribe: กระจาย message ไปถึงผู้ฟังทุกรายทันที
มันใช้ connection ของ cache อะไรที่มี cache จึงมี pub/sub ด้วย เรียกได้จาก `ctx.PubSub()`
หรือ `ctx.Cache().PubSub()`

```go
ctx.PubSub().Publish("user.updated", user)
```

<a id="when-not-to-use-it"></a>

## เมื่อไหร่ที่ *ไม่ควร* ใช้

pub/sub **ไม่ใช่ queue** message ที่ publish ตอนไม่มีใครฟังอยู่จะหายไปเลย ไม่มี ack
ไม่มีการส่งซ้ำ ไม่มีการเก็บ และ subscriber ที่ตามไม่ทันมากเกินไปจะโดน server ตัดการเชื่อมต่อ

| ใช้กับ | งานเหล่านี้ให้ใช้อย่างอื่น |
|---|---|
| ล้าง cache ให้ครบทุก replica | งานที่ห้ามหาย → [jobs](./jobs.md) |
| โหลด config / feature flag ใหม่ | งานที่ต้องมี retry หรือต้องเรียงลำดับ → [MQ](./mq.md) |
| push ข้อมูลสดไปที่ websocket | งานที่ consumer ต้อง ack |
| presence, "กำลังพิมพ์", ตัวนับ | ข้อตกลงระหว่าง service |

ถ้า message หายแล้วถือเป็นบั๊ก ให้ publish เป็น job แทน หรือบันทึกข้อเท็จจริงลงที่ถาวรก่อน
แล้ว publish แค่ตัวแจ้งเตือน

แบบหลังคือแบบที่ควรหยิบมาใช้บ่อยที่สุด:

```go
// the row is the truth; the message is only a hint that it is there
if err := repository.New[Order](ctx).Create(&order); err != nil {
    return err
}
ctx.PubSub().Publish("order.created", order.ID)
```

subscriber ที่พลาด message ก็ยังหา row เจอ ส่วน subscriber ที่ได้รับก็แค่เจอเร็วกว่า

<a id="what-this-section-covers"></a>

## ในหมวดนี้มีอะไรบ้าง

| หน้า | |
|---|---|
| [Publishing](./pubsub-publishing.md) | payload, การตั้งชื่อ channel, สิ่งที่การ publish ไม่รับประกัน |
| [Subscribers](./pubsub-subscriber.md) | API แบบ handler, option, lifecycle |
| [Raw subscriptions](./pubsub-subscriptions.md) | channel, pattern และการคุม loop เอง |
| [Recipes & testing](./pubsub-patterns.md) | การล้าง cache, websocket, flag และวิธี test แต่ละอย่าง |

<a id="two-ways-to-receive"></a>

## รับ message ได้สองแบบ

**subscriber** จับคู่ channel เข้ากับ handler แบบเดียวกับที่ HTTP server จับคู่ route เข้ากับ handler
มันดูแลให้ทั้ง subscription, `IContext` ของแต่ละ message, การ recover จาก panic, เพดาน concurrency
และการรอ handler ที่ค้างอยู่ให้จบตอน shutdown ใช้ตัวนี้เป็นหลัก

```go
sub := app.NewSubscriber()
sub.On("user.updated", func(ctx core.IContext, msg *core.PubSubMessage) error {
    user, err := core.BindMessage[User](msg)
    if err != nil {
        return err
    }
    return core.SetJSON(ctx.Cache(), "user:"+user.ID, user, time.Minute)
})
if err := sub.Start(); err != nil {
    panic(err)
}
```

**raw subscription** ให้ channel มาอย่างเดียว ไม่มีอย่างอื่น เหมาะกับ websocket hub
หรือ listener ที่อายุไม่เท่ากับ process

```go
sub, _ := ctx.PubSub().Subscribe("user.updated")
defer sub.Close()
for msg := range sub.C() { … }
```

## Namespacing

`CACHE_PREFIX` แยก namespace ให้ทั้ง key และ channel staging กับ production ที่ใช้ redis ตัวเดียวกัน
จึงไม่ได้ยินกัน subscriber เห็นชื่อตามที่ตัวเอง subscribe ไว้เสมอ
ส่วน `Channel(name)` บอกชื่อจริงที่วิ่งบน redis สำหรับ publisher ที่ไม่ได้สร้างด้วย framework นี้:

```go
ctx.PubSub().Channel("user.updated")   // "myservice:user.updated"
```

## Reconnection

driver จะ subscribe ใหม่ให้เองหลังต่อกลับได้ redis restart จึงแค่ทำให้การส่งสะดุด ไม่ได้ทำให้ subscription จบ
message ที่ publish ระหว่างนั้นจะหาย ซึ่งเป็นข้อตกลงของ pub/sub อยู่แล้ว
ไม่ใช่ความผิดพลาดที่ต้องเขียนโค้ดมารับมือ

## Interfaces

```go
type IPubSub interface {
    Publish(channel string, msg any) IError
    Subscribe(channels ...string) (ISubscription, IError)
    PSubscribe(patterns ...string) (ISubscription, IError)
    Channel(name string) string
    Enabled() bool
    WithContext(ctx context.Context) IPubSub
    Close() IError
}

type ISubscription interface {
    C() <-chan *PubSubMessage
    Channels() []string
    Close() IError
}

type PubSubMessage struct {
    Channel string   // without the prefix
    Pattern string   // the glob that matched, for a pattern subscription
    Payload []byte
}
```

`msg.Bind(&dest)`, `core.BindMessage[T](msg)` และ `msg.String()` ใช้อ่าน payload

<a id="with-no-cache-configured"></a>

## ถ้าไม่ได้ตั้งค่า cache ไว้

การ publish จะถูกทิ้งไปเงียบๆ เหมือนกับการเขียนลง cache ที่ปิดอยู่ แต่
**การ subscribe จะได้ error** (`PUBSUB_DISABLED`) เพราะ subscriber ที่ไม่ได้รับอะไรเลยตลอดไปโดยไม่มีใครรู้
คือ service ที่ดูปกติดีทั้งที่ไม่ได้ทำงานของตัวเองเลย
