# Publishing

```go
ctx.PubSub().Publish("user.updated", user)   // struct → JSON
ctx.PubSub().Publish("cache.flush", "all")   // string/[]byte → raw
```

การ encode ใช้กติกาเดียวกับ cache: `string` กับ `[]byte` ส่งออกไปตามเดิม นอกนั้นเป็น JSON

<a id="what-a-publish-does-not-guarantee"></a>

## สิ่งที่การ publish ไม่รับประกัน

`Publish` คืน `nil` แปลว่า redis รับ message ไว้แล้ว แต่ **ไม่ได้** แปลว่า:

- มีคนฟังอยู่ (อาจไม่มีเลยก็ได้ และถ้าไม่มี message ก็หายไปแล้ว)
- มีคนจัดการมันสำเร็จ
- จะมีคนจัดการมันในสักวัน

ถ้า service **ไม่มี cache** การ publish จะถูกทิ้งไปเงียบๆ เหมือนกับการเขียนลง cache ที่ปิดอยู่
`nil` จาก `Publish` จึงแทบไม่บอกอะไร และโค้ดไม่ควรถือว่าเป็นการยืนยันว่ามีอะไรเกิดขึ้นแล้ว

```go
// ❌ the publish is not the work
ctx.PubSub().Publish("order.created", order)
return c.JSON(http.StatusOK, map[string]any{"status": "processing"})

// ✅ the row is the work; the publish is a hint
if err := repository.New[Order](ctx).Create(&order); err != nil {
    return err
}
ctx.PubSub().Publish("order.created", order.ID)
return c.JSON(http.StatusCreated, order)
```

<a id="publish-after-the-commit"></a>

## Publish หลัง commit

message ที่ publish ภายใน [transaction](./database-transactions.md) จะออกไปทันที
เพราะ redis ไม่รู้จัก transaction ของเรา subscriber จึงอาจได้ `order.created` แล้วไปหา order
แต่ไม่เจอ เพราะ transaction ยังไม่ commit (หรืออาจไม่มีวัน commit)

```go
// ❌ the subscriber can win the race against the commit
repo.Transaction(func(tx *gorm.DB) error {
    if err := repository.NewWithDB[Order](ctx, tx).Create(&order); err != nil {
        return err
    }
    ctx.PubSub().Publish("order.created", order.ID)   // already gone
    return nil
})

// ✅ publish once the row is definitely there
if err := repo.Transaction(func(tx *gorm.DB) error {
    return repository.NewWithDB[Order](ctx, tx).Create(&order)
}); err != nil {
    return err
}
ctx.PubSub().Publish("order.created", order.ID)
```

<a id="what-to-put-in-the-payload"></a>

## ใส่อะไรใน payload

มีสองแบบ และเลือกแบบไหนก็มีผลตามมา:

**ส่งแค่ id** subscriber ไปอ่านสถานะปัจจุบันเอง

```go
ctx.PubSub().Publish("user.updated", user.ID)
```

เล็ก ข้อมูลเป็นปัจจุบันเสมอ และทนต่อการประมวลผลสลับลำดับ
เพราะ subscriber อ่านค่าที่เป็นจริงตอนที่มันรัน แลกกับการอ่านหนึ่งครั้งต่อ message

**ส่งทั้งก้อน** subscriber ได้ทุกอย่างที่ต้องใช้

```go
ctx.PubSub().Publish("user.updated", user)
```

ไม่ต้องอ่านเพิ่ม แต่ payload เป็นแค่ snapshot: update สองครั้งที่มาติดๆ กันอาจถูกประมวลผลสลับลำดับ
แล้ว subscriber ก็ cache ตัวเก่าไว้ ถ้าเรื่องนี้มีผล ให้ใส่ version หรือ timestamp ไปด้วย

อะไรที่เปลี่ยนค่าได้ให้ส่ง id ส่วนการส่งทั้งก้อนเหมาะกับ event ที่เป็นข้อเท็จจริง ณ ขณะหนึ่ง
("เรื่องนี้เกิดขึ้นแล้ว") ไม่ใช่สถานะ ("ตอนนี้เป็นแบบนี้")

<a id="naming-channels"></a>

## ตั้งชื่อ channel

```
user.updated              entity.past-tense-verb
order.created
order.status.changed
cache.flush               an instruction, not an event
config.changed
```

มีข้อตกลงสองข้อที่ควรยึดไว้:

- **คั่นด้วยจุด ไล่เป็นลำดับชั้น ตัวกว้างที่สุดขึ้นก่อน** เพราะแบบนี้
  [pattern](./pubsub-subscriptions.md#patterns) ถึงมีประโยชน์: `order.*` จับทุกเรื่องของ order ได้
  ก็เพราะชื่อ entity อยู่หน้าสุด
- **event ใช้รูปอดีต ส่วนคำสั่งใช้รูปคำสั่ง** `user.updated` เป็นคำบอกเล่าที่ใครจะเอาไปทำอะไรต่อก็ได้
  ส่วน `cache.flush` เป็นคำสั่ง channel ที่ปนสองแบบเข้าด้วยกัน
  จะลงเอยด้วย subscriber ที่เข้าใจไม่ตรงกันว่าใครมีหน้าที่ลงมือ

เลี่ยงการใส่ id ในชื่อ channel (`user.42.updated`) redis รับได้ แต่ subscriber ทุกตัวจะต้องใช้
pattern subscription และ id ควรอยู่ใน payload ที่กำหนด type ให้มันได้

## Prefixes

`CACHE_PREFIX` ใช้กับทั้ง key และ channel staging จึง publish เข้า channel ของ production ไม่ได้
subscriber ใน service เดียวกันเห็นชื่อปกติ ทั้งสองฝั่งมองไม่เห็น prefix

แต่จะเริ่มเห็น prefix เมื่ออีกฝั่ง **ไม่ใช่** framework นี้ เช่น service ที่เขียนด้วย Node, `redis-cli`
หรือ Grafana dashboard ที่ subscribe ตรง ให้ใช้ `Channel` หาชื่อจริงที่วิ่งบน redis:

```go
ctx.PubSub().Channel("user.updated")   // "myservice:user.updated"
```

```sh
redis-cli SUBSCRIBE myservice:user.updated
```

<a id="from-outside-a-request"></a>

## Publish จากนอก request

ถ้า publish จาก goroutine เบื้องหลังที่อยู่นานกว่า request ต้องใช้ context ที่อยู่นานกว่าด้วย
ไม่อย่างนั้นการ publish จะโดน cancel ไปพร้อมกับ request:

```go
pub := ctx.PubSub().WithContext(context.Background())
go func() {
    pub.Publish("import.finished", id)
}()
```

<a id="publishing-a-lot"></a>

## Publish จำนวนมาก

`Publish` แต่ละครั้งคือหนึ่ง round trip ถ้า batch import วน loop publish ทีละ row ก็เท่ากับ *N* round trip
และ redis เร็วพอที่ปกติจะไม่มีใครสังเกต จนกว่า batch จะใหญ่

```go
// ❌ 50,000 round trips
for _, u := range users {
    ctx.PubSub().Publish("user.updated", u.ID)
}

// ✅ one message the subscriber can expand
ctx.PubSub().Publish("users.bulk-updated", ids)
```

แบบที่สองดีกับ subscriber กว่าด้วย: handler ถูกเรียกครั้งเดียวแล้วล้าง cache รวดเดียวได้
แทนที่จะถูกเรียก 50,000 ครั้ง ครั้งละหนึ่งรายการ
