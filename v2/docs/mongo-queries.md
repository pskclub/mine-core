# Queries (driver layer)

`core.IMongoDB` คือชุด helper เหนือ driver ตัวทางการ filter เป็น `bson.M`
ผลลัพธ์ decode ลง struct ให้ และ error กลับมาเป็น `core.IError`
[`mongorepo`](./mongo-repository.md) สร้างอยู่บนชั้นนี้ และเป็นตัวที่ควรใช้เมื่อ query
ไม่เข้ากับ repository

```go
import "go.mongodb.org/mongo-driver/v2/bson"

m := ctx.DBMongo()
```

## Reading

```go
var user User
err := m.FindOne(&user, "users", bson.M{"email": "a@b.com"})
if errors.Is(err, core.ErrDocumentNotFound) {
    // nothing matched — a 404, code NOT_FOUND
}

var users []User
err = m.Find(&users, "users", bson.M{"status": "active"}, core.MongoFindOptions{
    Sort:       []string{"-created_at", "name"},   // "-" is descending
    Limit:      20,
    Skip:       40,
    Projection: bson.M{"password": 0},
})

n, err := m.Count("users", bson.M{"status": "active"})
n, err = m.EstimatedCount("users")                  // metadata, no scan
ok, err := m.Exists("users", bson.M{"email": email}) // no document transferred

var statuses []string
err = m.Distinct(&statuses, "users", "status", nil)  // nil filter = everything
```

`Count` นับจริงและได้ค่าที่แม่นยำ ส่วน `EstimatedCount` อ่าน metadata ของ collection ได้คำตอบทันที
แต่เป็นค่าประมาณในช่วงหลัง bulk write ใหม่ๆ ใช้กับคำถามว่า "มี document อยู่ประมาณเท่าไหร่"
อย่าใช้กับยอดรวมที่ผู้เรียกจะเอาไปคำนวณต่อ `MongoPaginate` เลือกระหว่างสองตัวนี้ให้เอง
ดูด้านล่าง

<a id="find-options"></a>

### option ของการ find

| Field | ทำอะไร |
|---|---|
| `Sort` | `[]string` นำหน้าด้วย `-` คือเรียงจากมากไปน้อย รูปแบบเดียวกับ `PageOptions.OrderBy` |
| `Limit` / `Skip` | หน้าที่ต้องการ |
| `Projection` | ส่งให้ driver ตามเดิม จึงใช้ภาษา projection ได้ครบ |
| `Hint` | บังคับใช้ index เมื่อ planner เลือกผิดตัว |
| `Collation` | วิธีเทียบ string เป็นทางที่ทำให้ query แบบไม่สนตัวพิมพ์เล็กใหญ่ยังใช้ index ได้ |
| `MaxTime` | จำกัดเวลา query **ที่ฝั่ง server** ตัวที่ช้าจึงถูก kill ที่นั่น |
| `BatchSize` | จำนวน document ต่อหนึ่ง round trip |

ตัวที่ควรสนใจคือ `Collation` การค้นหาแบบไม่สนตัวพิมพ์เล็กใหญ่ที่เขียนเป็น regex
(`{"$regex": "^ann", "$options": "i"}`) ใช้ index ไม่ได้ แต่ query เดียวกันที่ใช้ collation
แบบไม่สนตัวพิมพ์เล็กใหญ่ใช้ได้

<a id="large-result-sets"></a>

### ผลลัพธ์ก้อนใหญ่

`Find` ที่ไม่มี `Limit` อ่านผลลัพธ์ทั้งหมดเข้า memory ให้จำกัดจำนวน แบ่งหน้า หรือ stream:

```go
// page — one query for the items, one for the total
page, err := core.MongoPaginate[User](m, "users", bson.M{"status": "active"},
    c.GetPageOptions())
// → *core.Page[User]{Items, Total, Count, Page, Limit}

// no filter — the total comes from the collection's metadata, not a scan
page, err = core.MongoPaginate[User](m, "users", nil, c.GetPageOptions())

// stream — never holds more than a batch
cur, err := m.FindCursor("users", bson.M{"status": "active"},
    core.MongoFindOptions{BatchSize: 500})
if err != nil {
    return err
}
defer cur.Close(m.Context())

for cur.Next(m.Context()) {
    var u User
    if err := cur.Decode(&u); err != nil {
        return ctx.NewError(err, errmsgs.DBError)
    }
    if err := export(u); err != nil {
        return err
    }
}
if err := cur.Err(); err != nil {
    return ctx.NewError(err, errmsgs.DBError)
}
return nil
```

`MongoPaginate` นับด้วย `Count` เมื่อ filter ทำให้ขอบเขตแคบลง และใช้ `EstimatedCount`
เมื่อไม่ได้กรองอะไร (`nil`, `bson.M{}`, `bson.D{}`) การนับทั้ง collection คือการเดินอ่านทั้งหมด
ถ้า collection ใหญ่ นี่คือส่วนที่ช้าที่สุดของหน้าแรก ทั้งที่ metadata รู้ตัวเลขอยู่แล้ว
สิ่งที่ต้องแลกคือ `Total` อาจคลาดเคลื่อนได้หลังจาก server ปิดตัวแบบไม่สมบูรณ์
หรือบน collection ที่ shard ไว้และยังมี orphan ค้างอยู่
ถ้าผู้เรียกต้องการยอดรวมแบบไม่กรองที่แม่นยำ ให้เรียก `m.Count(collection,
nil)` แล้วประกอบ `Page` เองด้วย `core.NewPage`

cursor เป็น resource ที่ค้างอยู่ฝั่ง server ให้ `defer cur.Close(...)` และส่ง `m.Context()` เข้าไป
เพราะ cursor ที่วนอ่านด้วย context อื่นอาจอยู่นานกว่า operation ที่เป็นเจ้าของ หรือหลุดออกไปจากมันได้

## Writing

```go
id, err := m.InsertOne("users", User{Name: "alice"})
// id is a hex string — usable as a filter, which is the point
err = m.FindOne(&user, "users", core.MongoByID(id))

ids, err := m.InsertMany("users", []any{a, b, c})

res, err := m.UpdateOne("users", core.MongoByID(id),
    bson.M{"$set": bson.M{"name": "bob"}})
if res.Matched == 0 {
    // no such document — the caller decides whether that is a 404
}

res, err = m.UpdateOne("settings", bson.M{"user_id": id},
    bson.M{"$set": bson.M{"theme": "dark"}}, core.MongoUpdateOptions{Upsert: true})
res.UpsertedID    // the id it created, if it created one

res, err = m.UpdateMany("users", bson.M{"status": "new"},
    bson.M{"$set": bson.M{"status": "active"}})
res, err = m.ReplaceOne("users", core.MongoByID(id), user)

n, err := m.DeleteOne("users", core.MongoByID(id))
n, err = m.DeleteMany("users", bson.M{"status": "stale"})
```

update รับ **operator** ไม่ใช่ document `bson.M{"name": "bob"}` ที่ไม่มี `$set`
ก็คือการแทนที่ทั้งตัวแบบแฝงมา และ driver จะไม่รับ ซึ่งยังดีกว่าสิ่งที่เกิดกับ `ReplaceOne`
เพราะตัวนั้น field ที่ไม่ได้ใส่มาจะหายไปเลย

```go
type MongoUpdateResult struct {
    Matched    int64
    Modified   int64
    Upserted   int64
    UpsertedID string
}
```

`Matched > 0 && Modified == 0` แปลว่าเจอ document แล้ว และมันมีค่าเหล่านั้นอยู่ก่อนแล้ว
คือสำเร็จโดยไม่มีอะไรต้องเปลี่ยน ไม่ใช่ความล้มเหลว ที่การเขียนคืนผลลัพธ์กลับมา ไม่ใช่แค่ error
ก็เพื่อให้แยกกรณีนี้ออกจาก "ไม่มี document นั้น" ได้

### Duplicate keys

การชน unique index กลับมาเป็น **409** ที่ wrap `core.ErrDuplicateKey` เช่นกรณี
"email นี้ลงทะเบียนไปแล้ว" ซึ่งเป็นคำตอบ ไม่ใช่ server error:

```go
if _, err := m.InsertOne("users", user); errors.Is(err, core.ErrDuplicateKey) {
    return c.NewError(err, emsgs.EmailAlreadyExists)
}
```

<a id="atomic-find-and-modify"></a>

## หาและแก้แบบ atomic

`Find` แล้วตามด้วย `Update` คือ race: worker สองตัวอ่าน document เดียวกันได้
แล้วต่างคนต่างคิดว่าตัวเองเป็นเจ้าของ `FindOneAndUpdate` ทำทั้งสองอย่างใน operation เดียว
จึงมีผู้ชนะแค่ตัวเดียวเสมอ:

```go
var job Job
err := m.FindOneAndUpdate(&job, "jobs",
    bson.M{"status": "queued"},
    bson.M{"$set": bson.M{"status": "running", "worker": workerID}},
    core.MongoFindModifyOptions{
        Sort:      []string{"created_at"},   // which one, when several match
        ReturnNew: true,                     // decode the document after the change
    })
if errors.Is(err, core.ErrDocumentNotFound) {
    // the queue is empty
}
```

`ReturnNew` มี default เป็น **false** ซึ่งเป็น default ของ Mongo เอง คือ decode document
ในสภาพ*ก่อน*แก้ ตรงกับที่ต้องการเมื่อค่าเดิมคือสิ่งที่กำลังจอง แต่ในกรณีอื่นจะทำให้แปลกใจ

`FindOneAndReplace` และ `FindOneAndDelete` หน้าตาเดียวกัน

## Bulk writes

หลาย operation ที่ต่างกัน ใน round trip เดียว:

```go
res, err := m.BulkWrite("users", []mongo.WriteModel{
    mongo.NewUpdateOneModel().
        SetFilter(bson.M{"email": "a@b.com"}).
        SetUpdate(bson.M{"$set": bson.M{"status": "active"}}).
        SetUpsert(true),
    mongo.NewDeleteOneModel().SetFilter(bson.M{"email": "old@b.com"}),
}, true)   // ordered

res.Inserted, res.Modified, res.Deleted, res.Upserted
```

`ordered: true` หยุดที่ตัวแรกที่ fail ส่วน `false` รันตัวที่เหลือต่อแล้วรายงานว่าตัวไหน fail
แบบ unordered เร็วกว่า และเป็น default ที่เหมาะกับ operation ที่ไม่ขึ้นต่อกัน
document เสียตัวเดียวไม่ควรทำให้อีกเก้าร้อยตัวถูกทิ้งไปด้วย

## Object ids

filter ที่สร้างจาก hex **string** แทนที่จะเป็น `ObjectID` จะไม่ตรงกับอะไรเลย และไม่มีอะไรบอก
เป็น bug ของ Mongo ที่พบบ่อยที่สุด มี helper สองตัวไว้ป้องกัน:

```go
core.MongoByID(id)                    // bson.M{"_id": ObjectID(id)}, or the raw
                                      //   string for ids of your own making
oid, err := core.MongoObjectID(id)    // parse explicitly; 400 INVALID_ID if not hex
```

`MongoByID` จะใช้ string ตามเดิมเมื่อค่านั้นไม่ใช่ hex id ที่ถูกต้อง collection
ที่ใช้ ULID หรือ slug เป็น key จึงทำงานแบบเดียวกัน

<a id="anything-else"></a>

## อย่างอื่นนอกเหนือจากนี้

```go
coll := m.Collection("users")                  // *mongo.Collection
cur, err := coll.Watch(m.Context(), pipeline)  // change streams, GridFS, raw bulk
```

ใช้ `m.Context()` คู่กับมันเสมอ ข้างใน `Transaction` ตัวนี้คือ context ของ session ถ้าเรียก driver
ด้วย context อื่น คำสั่งนั้นจะหลุดไปอยู่นอก transaction เงียบๆ

## Next

- [Aggregation](./mongo-aggregation.md)
- [Indexes & change streams](./mongo-indexes.md)
- [Transactions](./mongo-transactions.md)
- [Repository](./mongo-repository.md) — ชั้นที่มี type ซึ่งครอบทั้งหมดนี้อีกที
