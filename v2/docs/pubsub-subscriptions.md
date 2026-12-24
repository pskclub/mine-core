# Raw subscriptions

ถ้ารูปแบบของ [subscriber](./pubsub-subscriber.md) ไม่เข้ากับงาน เช่น websocket hub, listener
ที่ใช้ครั้งเดียว หรืออะไรที่อายุผูกกับ connection ไม่ใช่กับ process ให้ใช้ channel ตรงๆ

```go
sub, err := ctx.PubSub().Subscribe("user.updated", "user.deleted")
if err != nil {
    return err
}
defer sub.Close()

for msg := range sub.C() {
    var user User
    if err := msg.Bind(&user); err != nil {
        continue
    }
    hub.Broadcast(user)
}
```

`Close` จะปิด `sub.C()` ให้ `range` จึงจบได้เรียบร้อย

<a id="closing-is-yours"></a>

## ต้องปิดเอง

subscription ตั้งใจให้ **ไม่** จบไปพร้อมกับ context ของ request ที่เปิดมันขึ้นมา
สิ่งที่ทำให้จบคือ `Close` และเป็นหน้าที่ของผู้เรียก

ออกแบบไว้แบบนี้เพราะ websocket hub ที่เปิดจาก HTTP request ต้องอยู่นานกว่า request ที่สร้างมัน
แลกกับการที่ถ้าลืม `Close` จะมี goroutine หนึ่งตัวกับ redis connection หนึ่งเส้นรั่วไปจนกว่า process จะจบ

```go
sub, err := ctx.PubSub().Subscribe("user.updated")
if err != nil {
    return err
}
defer sub.Close()          // put it here, immediately
```

## Patterns

pattern ใช้ glob ของ redis: `*`, `?`, `[abc]`, `[a-c]`, `[^a]` และใช้ `\` สำหรับ escape

```go
sub, _ := ctx.PubSub().PSubscribe("order.*")
msg := <-sub.C()
msg.Channel   // "order.created" — the actual channel
msg.Pattern   // "order.*" — the glob that matched
```

| Pattern | ตรงกับ | ไม่ตรงกับ |
|---|---|---|
| `order.*` | `order.created`, `order.status.changed` | `orders.created` |
| `user.?` | `user.a` | `user.ab` |
| `order.[cd]*` | `order.created`, `order.deleted` | `order.updated` |

`*` ข้ามจุดได้ `order.*` จึงจับ `order.status.changed` ด้วย glob ของ redis ไม่รู้จักการแบ่งเป็นท่อน
ลำดับชั้นจึงเป็นแค่ข้อตกลงในการตั้งชื่อ ตัวจับคู่ไม่ได้บังคับให้

pattern subscription กินแรง server มากกว่าแบบชื่อตรงตัว เพราะ redis ต้องเทียบทุก channel ที่มีการ publish
กับทุก pattern ที่ลงทะเบียนไว้ ไม่กี่ตัวถือว่าไม่มีผล แต่หลายร้อยตัวบน instance ที่งานหนักคือต้นทุนจริง

<a id="which-channels-a-subscription-holds"></a>

## Subscription นี้ฟัง channel ไหนอยู่

```go
sub.Channels()   // the names or patterns it was opened with, without the prefix
```

<a id="consuming-with-a-deadline"></a>

## รับ message แบบมี deadline

`range` บน `sub.C()` จะ block จนกว่า subscription จะปิด ถ้า loop ต้องคอยดูอย่างอื่นด้วย
เช่น สัญญาณ shutdown หรือ client หลุด ให้ใช้ select:

```go
for {
    select {
    case msg, ok := <-sub.C():
        if !ok {
            return nil          // closed
        }
        handle(msg)
    case <-ctx.Done():
        return sub.Close()      // the request or the process is going away
    }
}
```

<a id="a-websocket-hub"></a>

## Websocket hub

raw subscription มีไว้สำหรับงานแบบนี้: redis subscription หนึ่งอันต่อ **process**
แล้วกระจายใน memory ไปทุก socket ที่ต่ออยู่ ไม่ว่าจะมีกี่ตัว

```go
type Hub struct {
    mu      sync.RWMutex
    clients map[*websocket.Conn]string   // conn → user id
}

func (h *Hub) Run(app *core.App) error {
    sub, err := app.PubSub().PSubscribe("notify.*")
    if err != nil {
        return err
    }
    defer sub.Close()

    for msg := range sub.C() {
        userID := strings.TrimPrefix(msg.Channel, "notify.")

        h.mu.RLock()
        for conn, id := range h.clients {
            if id == userID {
                _ = conn.WriteMessage(websocket.TextMessage, msg.Payload)
            }
        }
        h.mu.RUnlock()
    }
    return nil
}
```

ใช้ subscription เดียวทั้ง process ไม่ใช่หนึ่งอันต่อหนึ่ง client ที่ต่อเข้ามา หนึ่งหมื่น socket
จึงเป็นแค่หนึ่งหมื่น entry ใน map ไม่ใช่หนึ่งหมื่น redis connection
ซึ่ง redis จะปฏิเสธตั้งแต่ยังไปไม่ถึงจำนวนนั้นด้วยซ้ำ

## Backpressure

แต่ละ subscription มี buffer เก็บ message ได้จำกัด consumer ที่ช้ากว่า publisher จะทำให้ buffer เต็ม
จากนั้นก็ตาม output buffer ฝั่ง server ไม่ทัน แล้ว **redis จะตัดการเชื่อมต่อ** นี่เป็นการออกแบบของ redis
ไม่ใช่ของ framework นี้: subscriber ที่ช้าจะโดนตัดทิ้ง ดีกว่าปล่อยให้กิน memory ของ server

โค้ดใน loop จึงต้องเร็ว อะไรที่ช้าให้ไปทำที่อื่น:

```go
for msg := range sub.C() {
    select {
    case work <- msg:        // hand off to a worker pool
    default:
        ctx.Log().Warn("dropping message: workers are saturated", "channel", msg.Channel)
    }
}
```

ตั้งใจทิ้งพร้อมเขียน log ดีกว่าโดนตัดการเชื่อมต่อแบบเงียบๆ
เพราะเราเลือกได้ว่าอะไรจะหาย และรู้ว่ามันเกิดขึ้น

[subscriber](./pubsub-subscriber.md) ทำเรื่องนี้ไว้ให้ถูกต้องแล้ว: read loop ทำทีละ message
และ handler อยู่หลัง semaphore ให้ใช้ตัวนั้นก่อน เว้นแต่จำเป็นต้องใช้ channel ตรงๆ

<a id="custom-context"></a>

## กำหนด context เอง

```go
pub := ctx.PubSub().WithContext(context.Background())
sub, _ := pub.Subscribe("user.updated")
```

ใช้กับ subscription ที่เปิดระหว่าง request แต่ต้องอยู่นานกว่า request นั้น
ตัว subscription เองอยู่รอดจาก context ของ request อยู่แล้ว ตรงนี้มีไว้สำหรับ *operation* ต่างๆ
ที่เรียกผ่าน handle
