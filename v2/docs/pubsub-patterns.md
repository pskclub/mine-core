# Recipes & testing

สี่เรื่องที่ pub/sub ทำได้ดีจริงๆ และวิธี test แต่ละเรื่องโดยไม่ต้องมี redis

<a id="cache-invalidation-across-replicas"></a>

## ล้าง cache ให้ครบทุก replica

งานที่ pub/sub เกิดมาเพื่อทำ การลบ key ใน redis มีผลกับทุกที่อยู่แล้วเพราะมี redis ตัวเดียว
ตรงนี้มีไว้สำหรับข้อมูลที่เก็บ **ใน process**

```go
// the writer
func UpdateSettings(ctx core.IContext, s *Settings) core.IError {
    if err := repository.New[Settings](ctx).Save(s); err != nil {
        return err
    }
    ctx.PubSub().Publish("settings.changed", s.TenantID)
    return nil
}

// every replica
sub.On("settings.changed", func(ctx core.IContext, msg *core.PubSubMessage) error {
    core.Forget(ctx.Cache(), "settings:"+msg.String())
    localCache.Delete(msg.String())     // the in-process copy
    return nil
})
```

replica ที่พลาด message จะถือข้อมูลเก่าไว้จนกว่า TTL จะหมด สำเนาใน process จึงยังต้องมี TTL
pub/sub ทำให้การล้าง cache *เร็ว* ส่วน TTL ทำให้มัน *ถูกต้อง*

<a id="feature-flags-and-config-reloads"></a>

## โหลด feature flag และ config ใหม่

```go
sub.On("config.reload", func(ctx core.IContext, msg *core.PubSubMessage) error {
    cfg, err := loadConfig(ctx)
    if err != nil {
        return err          // logged; the old config stays in place
    }
    store.Swap(cfg)
    ctx.Log().Info("config reloaded", "version", cfg.Version)
    return nil
})
```

ถ้าโหลดไม่สำเร็จ ให้เก็บค่าเดิมไว้ การโหลดที่พังแล้วทำให้ service ไม่มี config เลย
แย่กว่าการที่ยังใช้ config ของเมื่อวาน

ให้โหลดใหม่ตามรอบเวลาด้วย ไม่ใช่เฉพาะตอนได้ message เพราะรอบเวลาคือสิ่งที่ทำให้ replica
ที่กำลัง restart อยู่ตอน publish กลับมาถูกต้องในที่สุด

<a id="live-updates-to-websockets"></a>

## ส่งข้อมูลสดไปที่ websocket

```go
// anywhere in the service
ctx.PubSub().Publish("notify."+userID, Notification{Text: "Your export is ready"})
```

hub subscribe ครั้งเดียวต่อ process แล้วกระจายใน memory ดู
[Raw subscriptions](./pubsub-subscriptions.md#a-websocket-hub) การมี channel แยกตาม user
ทำให้ replica ข้าม message ของ user ที่ไม่ได้ต่ออยู่กับมันได้

<a id="presence-and-counters"></a>

## Presence และตัวนับ

```go
// on connect
ctx.Cache().Incr("presence:"+roomID, 1, core.NoExpiry)
ctx.PubSub().Publish("room."+roomID+".presence", "joined")

// on disconnect
ctx.Cache().Incr("presence:"+roomID, -1, core.NoExpiry)
ctx.PubSub().Publish("room."+roomID+".presence", "left")
```

จำนวนเก็บอยู่ใน [cache](./cache-counters.md) เป็นตัวเลขที่คงทนพอใช้งาน และใครก็อ่านได้
message เป็นแค่ตัวสะกิดให้ client กลับมาดูใหม่ ถ้าพยายามนับให้ตรงจาก message อย่างเดียว
จะเพี้ยนตั้งแต่ครั้งแรกที่ replica restart

<a id="what-does-not-belong-here"></a>

## งานที่ไม่ควรใช้ pub/sub

| แทนที่จะใช้ pub/sub | ให้ใช้ |
|---|---|
| งานที่ต้องเกิดขึ้นครั้งเดียวพอดี | [jobs](./jobs.md) |
| งานที่ service อื่นต้อง ack | [MQ](./mq.md) |
| request/response ข้าม service | HTTP ผ่าน [Requester](./requester.md) |
| event stream ที่มีประวัติย้อนหลัง | ตารางใน database หรือ redis streams ผ่าน `Redis()` |

วิธีเช็ก: ถ้า message หายแล้วจะมีคนโดนปลุกมาแก้ มันไม่ควรเป็น message ของ pub/sub ตั้งแต่แรก

## Testing

memory cache มี broker ที่ทำงานใน process ติดมาด้วย test ของ pub/sub จึงไม่ต้องมี redis:

```go
c := core.NewMemoryCache()
app, _ := core.NewApp(env, core.WithCache("default", c))

sub := app.NewSubscriber()
sub.On("user.updated", handler)
require.NoError(t, sub.Start())

require.NoError(t, c.PubSub().Publish("user.updated", user))
```

<a id="waiting-for-the-handler"></a>

### รอให้ handler ทำงาน

การส่ง message เป็น asynchronous assertion จึงต้องรอ ให้ใช้ channel ไม่ใช่ sleep:

```go
func TestCachesTheUpdatedUser(t *testing.T) {
    c := core.NewMemoryCache()
    defer c.Close()
    app, _ := core.NewApp(env, core.WithCache("default", c))

    done := make(chan struct{})
    sub := app.NewSubscriber()
    sub.On("user.updated", func(ctx core.IContext, msg *core.PubSubMessage) error {
        defer close(done)
        u, err := core.BindMessage[User](msg)
        if err != nil {
            return err
        }
        return core.SetJSON(ctx.Cache(), "user:"+u.ID, u, time.Minute)
    })
    require.NoError(t, sub.Start())
    t.Cleanup(func() { _ = sub.Stop(context.Background()) })

    require.NoError(t, c.PubSub().Publish("user.updated", User{ID: "1", Name: "ann"}))

    select {
    case <-done:
    case <-time.After(2 * time.Second):
        t.Fatal("handler was never called")
    }

    got, err := core.GetJSON[User](c, "user:1")
    require.NoError(t, err)
    require.Equal(t, "ann", got.Name)
}
```

`time.Sleep(100*time.Millisecond)` ผ่านบนเครื่องตัวเอง แต่จะ flaky บน CI runner ที่งานแน่น
ส่วน channel ที่ให้ timeout ไว้เผื่อๆ จะ fail เร็วเมื่อโค้ดพัง และไม่มีวัน fail เมื่อโค้ดไม่ได้พัง

<a id="publish-before-start-receives-nothing"></a>

### Publish ก่อน Start จะไม่ได้รับอะไรเลย

ไม่มีทั้ง buffer และ replay message ที่ publish ก่อน `Start` หายไปเลย
ให้เรียงลำดับใน test เหมือนที่ระบบทำงานจริง คือ subscribe ก่อน แล้วค่อย publish

<a id="testing-the-handler-alone"></a>

### Test เฉพาะ handler

handler เป็น function ธรรมดาที่รับ `(IContext, *PubSubMessage)` test ที่ลงแรงน้อยที่สุดคือเรียกมันตรงๆ
โดยไม่ต้องมีทั้ง subscriber และ cache:

```go
func TestHandleUserUpdated(t *testing.T) {
    ctx := app.NewContext(context.Background())
    msg := &core.PubSubMessage{
        Channel: "user.updated",
        Payload: []byte(`{"id":"1","name":"ann"}`),
    }
    require.NoError(t, handleUserUpdated(ctx, msg))
}
```

ใช้วิธีนี้กับ logic แล้วเก็บ test ที่ต่อครบทั้งเส้นไว้หนึ่งตัวสำหรับตัว subscription เอง ดู
[Unit tests](./testing-unit.md) และ [Mocks & fakes](./testing-mock.md)

<a id="what-the-memory-broker-does-not-prove"></a>

### สิ่งที่ memory broker พิสูจน์ไม่ได้

มันมีแค่ process เดียว การกระจายไป *replica อื่น* การตัด subscriber ที่ช้า และการต่อใหม่หลัง redis restart
เป็นพฤติกรรมของ redis จริงทั้งหมด ต้องใช้ `make test-integration` กับ instance จริงถึงจะได้ลองส่วนนี้

## Best practices

- **pub/sub ไม่ใช่คิว** — ไม่มี ack ไม่มี retry ไม่มีการเก็บ ถ้าการหายของ message
  เป็นบั๊ก ให้ใช้ [job](./jobs.md) หรือ [MQ](./mq.md)
- **payload เป็น id ไม่ใช่ก้อนข้อมูล** — subscriber อ่านสถานะปัจจุบันเอง จึงทนต่อการ
  ประมวลผลสลับลำดับและไม่พาข้อมูลอ่อนไหวเดินทาง
- **เขียนลง database ให้เสร็จก่อน publish** — ไม่งั้น subscriber ไปหาแล้วไม่เจอ
- **subscriber ต้องทนทั้ง message ซ้ำและ message ที่หายไป** — ทำให้ handler เป็น
  "sync สถานะให้ตรง" ไม่ใช่ "เพิ่มทีละหนึ่ง"
- **ตั้งชื่อ channel เป็นอดีตกาล** (`user.updated`) สำหรับ event และเป็นคำสั่ง
  (`cache.flush`) สำหรับคำสั่ง — channel ที่ปนกันทำให้ subscriber เถียงกันว่าใครต้องทำ
- **`CACHE_PREFIX` แยก environment ให้แล้ว** — อย่าเผลอ subscribe ด้วยชื่อ wire ตรงๆ
- **handler ต้องเร็ว** — subscriber ที่ตามไม่ทันถูกตัดการเชื่อมต่อโดย redis เอง
  งานหนักให้ publish เป็น job แล้วจบ
