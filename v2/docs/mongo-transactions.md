# Transactions

```go
err := ctx.DBMongo().Transaction(func(tx core.IMongoDB) error {
    if _, err := tx.InsertOne("orders", order); err != nil {
        return err
    }
    _, err := tx.UpdateOne("stock", bson.M{"sku": sku},
        bson.M{"$inc": bson.M{"qty": -1}})
    return err
})
```

คืน error หรือ panic คือ abort คืน `nil` คือ commit

<a id="you-need-a-replica-set"></a>

## ต้องมี replica set

Mongo มี transaction ให้ใช้เฉพาะบน replica set หรือ sharded cluster เท่านั้น
server แบบ standalone จะ fail พร้อมข้อความที่บอกเรื่องนี้ รวมถึง
`docker run mongo` ตัวเดียวที่คนส่วนใหญ่ใช้ตอน develop

replica set ที่มี node เดียวก็พอแล้ว และ compose file สำหรับ develop ในเครื่องก็ควรใช้แบบนี้:

```yaml
mongo:
  image: mongo:7
  command: ["--replSet", "rs0", "--bind_ip_all"]
```

```sh
mongosh --eval 'rs.initiate()'
```

```sh
DB_MONGO_REPLICA_NAME=rs0
```

ถ้าไม่มี โค้ดที่ทำงานได้ใน production จะ fail ในเครื่องด้วย error ที่ไม่มีใครคุ้น
และที่แย่กว่าคือกรณีกลับกัน: test suite ที่รันบน standalone server จะไม่เคยผ่านเส้นทางของ transaction เลย

<a id="the-rule-that-causes-every-bug"></a>

## กฎที่เป็นต้นเหตุของทุก bug

**ข้างในให้ใช้ handle `tx`** handle ตัวนอกไม่ได้อยู่ใน transaction อะไรที่เขียนผ่านมันจะ commit
ทันที และยังอยู่แม้ transaction จะ abort:

```go
err := m.Transaction(func(tx core.IMongoDB) error {
    tx.InsertOne("orders", order)          // ✅ in the transaction
    m.InsertOne("audit", entry)            // ❌ committed regardless
    return errors.New("boom")              // order rolls back, entry does not
})
```

`ctx.DBMongo()` และ repository ทุกตัวที่สร้างด้วย `New` ข้างใน closure ก็เหมือนกัน
ตัวไหนไม่ได้รับ `tx` ตัวนั้นไม่ได้อยู่ใน transaction

<a id="with-repositories"></a>

## ใช้กับ repository

collection เดียว:

```go
err := users.Transaction(func(tx *mongorepo.Repo[User]) error {
    if err := tx.Create(&user); err != nil {
        return err
    }
    _, err := tx.ByID(id).Inc("seats", -1)
    return err
})
```

หลาย collection ให้รับ handle จาก `core.IMongoDB` แล้วผูก repository แต่ละตัวเข้ากับมัน:

```go
err := ctx.DBMongo().Transaction(func(tx core.IMongoDB) error {
    users  := mongorepo.NewIn[User](tx)
    orders := mongorepo.NewIn[Order](tx)

    if err := orders.Create(&order); err != nil {
        return err
    }
    _, err := users.ByID(order.UserID).Inc("order_count", 1)
    return err
})
```

<a id="the-callback-may-run-again"></a>

## callback อาจถูกเรียกมากกว่าหนึ่งครั้ง

driver ของ Mongo **รัน callback ใหม่ทั้งก้อน**เมื่อเจอความล้มเหลวชั่วคราว (`TransientTransactionError` เช่น
write conflict หรือ primary เปลี่ยนตัว) วนได้จนครบ `DB_MONGO_TIMEOUT` หรือสองนาทีถ้าไม่ได้ตั้ง การเขียนของรอบก่อนถูก abort ไปแล้วจึงไม่ซ้ำ
แต่ทุกอย่างที่**ไม่ใช่**การเขียนผ่าน `tx` จะเกิดซ้ำ:

```go
// ❌ รอบที่สองได้ total เป็นสองเท่า และส่งอีเมลสองฉบับ
var total int64
err := m.Transaction(func(tx core.IMongoDB) error {
    for _, it := range items {
        total += it.Price
    }
    sendReceipt(ctx)
    _, err := tx.InsertOne("orders", order)
    return err
})

// ✅ ตั้งค่าใหม่ทุกครั้งที่เข้า callback และทำงานภายนอกหลัง commit
err := m.Transaction(func(tx core.IMongoDB) error {
    total = 0
    for _, it := range items {
        total += it.Price
    }
    _, err := tx.InsertOne("orders", order)
    return err
})
if err != nil {
    return err
}
sendReceipt(ctx)
```

- **คืน error ของ `tx` ออกมาตามเดิม หรือห่อโดยเก็บสาเหตุไว้** (`ctx.NewError(err, …)`, `core.Wrap`) driver ดู
  ป้ายที่ติดมากับ error ตัวเดิม ถ้าคืน `emsgs.OrderFailed` เฉยๆ ป้ายหายไป แล้วจะไม่มีการลองใหม่
- **สร้าง id ก่อนเข้า callback** ทุกรอบจะได้เขียน document เดียวกัน
- `repo.Transaction` ฝั่ง SQL ไม่ทำแบบนี้ มันรัน closure ครั้งเดียว ถ้าจะลองใหม่ต้อง[เขียนเอง](./database-transactions.md#retrying)

<a id="the-context-trap"></a>

## กับดักเรื่อง context

helper ทุกตัวบน handle `tx` ใช้ context ของ session อยู่แล้ว แต่**การเรียก driver ตรงๆ** ไม่ได้ใช้
เว้นแต่จะส่ง context นั้นเข้าไปเอง:

```go
err := m.Transaction(func(tx core.IMongoDB) error {
    coll := tx.Collection("users")

    coll.InsertOne(tx.Context(), doc)              // ✅ in the transaction
    coll.InsertOne(context.Background(), doc)      // ❌ silently outside it
    return nil
})
```

บรรทัดที่สองไม่มี error มันทำสำเร็จ ไม่ถูก rollback และไม่มีอะไรใน log ที่บอกความต่าง
`tx.Context()` ข้างใน transaction คือ context ของ session ให้ใช้กับทุกครั้งที่เรียก driver

<a id="what-belongs-inside"></a>

## อะไรควรอยู่ข้างใน

เฉพาะการเขียนที่ต้องสำเร็จหรือ fail ไปด้วยกัน transaction ของ Mongo ถือ session และ lock
ของ document ที่มันแตะไว้ตลอด และ server จำกัดเวลาไว้ที่ **60 วินาที** เป็นค่า default

| อย่าเอาไว้ข้างใน | เพราะ |
|---|---|
| HTTP call ไปยัง service อื่น | rollback ไม่ได้ และ latency ของมันกลายเป็นเวลาที่ถือ lock |
| upload ขึ้น S3 | เหมือนกัน ถ้า transaction abort จะเหลือ object ทิ้งไว้ |
| publish เข้า pub/sub หรือ queue | subscriber อาจเห็น event ของ transaction ที่สุดท้าย abort |
| loop ยาวๆ บน document จำนวนมาก | เพดาน 60 วินาที และ write conflict |

รูปแบบที่ใช้กันทั่วไปคือ commit ก่อน แล้วค่อยทำอย่างอื่นต่อ:

```go
if err := ctx.DBMongo().Transaction(func(tx core.IMongoDB) error {
    _, err := tx.InsertOne("orders", order)
    return err
}); err != nil {
    return err
}
ctx.PubSub().Publish("order.created", order)   // after the commit
```

## Write conflicts

เมื่อสอง transaction เขียน document เดียวกัน ตัวหนึ่งจะได้ **transient transaction error**
driver ลองใหม่ให้ทั้ง commit และ[ทั้ง callback](#the-callback-may-run-again) ถ้ายังชนอยู่จนครบเวลา
error จึงจะออกมาถึงเรา ระหว่างนั้น request ก็รออยู่

เลือก design ที่ไม่ชนกันตั้งแต่แรกดีกว่า:

- **atomic operator** — `$inc`, `$push`, `$addToSet` ไม่ต้องใช้ transaction เลย
  และไม่ต้องอ่าน-แก้-เขียนกลับ
- **`FindOneAndUpdate`** — จอง document ใน operation เดียว แทนที่จะอ่าน ตัดสินใจ
  แล้วเขียนกลับ
- **document เดียว** — การเขียน document เดียว atomic อยู่แล้ว การ embed
  สิ่งที่ต้องตรงกันเสมอไว้ข้างใน มักดีกว่าใช้ transaction ข้ามสอง collection
  นี่คือข้อได้เปรียบด้าน modelling ของ Mongo ส่วน transaction เอาไว้ใช้เมื่อ model ทำแบบนั้นไม่ได้

## Testing

พฤติกรรมของ transaction mock ไม่ได้ ให้รัน integration suite กับ replica set จริง:

```sh
docker run -p 27017:27017 mongo --replSet rs0
mongosh --eval 'rs.initiate()'
APP_DB_MONGO_HOST=127.0.0.1 APP_DB_MONGO_NAME=coretest \
  APP_DB_MONGO_REPLICA_NAME=rs0 make test-integration
```

ดู [Integration tests](./testing-integration.md)
