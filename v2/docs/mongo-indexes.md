# Indexes & change streams

<a id="creating-indexes"></a>

## สร้าง index

รันตอน start การสร้าง index ที่มีอยู่แล้วไม่ทำให้เกิดอะไรขึ้น จึงรันทุกครั้งที่ boot ได้อย่างปลอดภัย:

```go
func ensureIndexes(ctx core.IContext) error {
    return mongorepo.New[User](ctx).EnsureIndexes(
        core.MongoIndex{Keys: []string{"email"}, Unique: true},
        core.MongoIndex{Keys: []string{"status", "-joined"}},
        core.MongoIndex{Keys: []string{"created_at"}, TTL: 24 * time.Hour},
    )
}
```

หรือผ่าน driver layer สำหรับ collection ที่ไม่มี type ของ document:

```go
m := ctx.DBMongo()
m.EnsureIndex("sessions", core.MongoIndex{Keys: []string{"token"}, Unique: true})
m.EnsureIndexes("events", idx1, idx2, idx3)
```

> ต่างจาก SQL ที่ [migration เป็นเจ้าของ schema](./migrations.md) index ของ Mongo ประกาศในโค้ด
> แล้วสร้างตอน boot ที่ทำแบบนี้ได้เพราะการสร้าง index เป็น idempotent และ Mongo ไม่มี schema
> ให้คลาดเคลื่อนไปจากเดิม แต่ก็แปลว่า `MongoIndex` ที่**ลบออกจากโค้ด**จะไม่ถูก drop ให้ด้วย
> เมื่อเลิกใช้ index ไหน ให้สั่ง `DropIndex` เองอย่างตั้งใจ

<a id="the-index-spec"></a>

## ประกาศ index

```go
type MongoIndex struct {
    Keys      []string       // "-" first for descending; several = compound, in order
    Unique    bool
    Sparse    bool
    TTL       time.Duration  // expire documents this long after the (date) key
    Name      string         // generated from the keys when empty
    Partial   any            // bson.M — restrict which documents are indexed
    Collation *options.Collation
}
```

ทิศทางที่ไม่ใช่ตัวเลขให้ใส่หลังเครื่องหมาย colon:

```go
core.MongoIndex{Keys: []string{"name:text"}}          // text search
core.MongoIndex{Keys: []string{"loc:2dsphere"}}       // geospatial
core.MongoIndex{Keys: []string{"tenant_id:hashed"}}   // sharding
```

<a id="compound-indexes-and-order"></a>

## compound index กับลำดับของ key

ลำดับของ key คือหัวใจทั้งหมดของการออกแบบ index บน `{status, joined}` รองรับ query ที่กรองด้วย
`status` แล้วเรียงตาม `joined` แต่**ไม่**รองรับ query ที่กรองด้วย `joined` อย่างเดียว

กฎที่ใช้ได้เกือบทุกกรณี: **equality ก่อน ตามด้วย sort แล้วค่อย range**

```go
// serves: Eq("status", …).Sort("-joined")
// serves: Eq("status", …)
// does not serve: Sort("-joined") alone
core.MongoIndex{Keys: []string{"status", "-joined"}}
```

ดูว่า planner ทำอะไรจริง แทนการเดา:

```go
var plan bson.M
err := users.DB().Collection("users").Database().
    RunCommand(users.DB().Context(), bson.D{
        {Key: "explain", Value: bson.M{
            "find":   "users",
            "filter": users.Eq("status", "active").Filter(),
        }},
        {Key: "verbosity", Value: "executionStats"},
    }).Decode(&plan)
```

ถ้าเห็น `COLLSCAN` ใน winning plan แปลว่าไม่ได้ใช้ index เลย

## Unique indexes

unique index คือสิ่งเดียวที่บังคับไม่ให้ซ้ำได้จริง การเช็กก่อนแล้วค่อย insert ในโค้ดของแอป
จะแพ้ race ในจังหวะที่สำคัญ:

```go
users.EnsureIndexes(core.MongoIndex{Keys: []string{"email"}, Unique: true})

if err := users.Create(&u); errors.Is(err, core.ErrDuplicateKey) {
    return c.NewError(err, emsgs.EmailAlreadyExists)   // a 409
}
```

<a id="partial-unique-among-the-live-documents"></a>

### Partial: ห้ามซ้ำเฉพาะ document ที่ยังไม่ถูกลบ

soft delete กับ unique index ขัดกัน เพราะ user ที่ถูกลบไปแล้วยังถือ email นั้นอยู่
`Partial` ทำ index เฉพาะ document ที่เกี่ยวข้อง:

```go
core.MongoIndex{
    Keys:    []string{"email"},
    Unique:  true,
    Partial: bson.M{"deleted_at": nil},   // only live rows
}
```

`Sparse` คือรุ่นที่เก่ากว่าและหยาบกว่า มันข้าม document ที่ไม่มี key นั้นอยู่เลย
ควรเลือก `Partial` ที่เขียนเงื่อนไขไว้ตรงๆ

<a id="ttl-documents-that-expire"></a>

## TTL: document ที่หมดอายุ

```go
core.MongoIndex{Keys: []string{"created_at"}, TTL: 24 * time.Hour}
core.MongoIndex{Keys: []string{"expires_at"}, TTL: time.Second}   // expire *at* that time, plus one second
```

::: warning
**`TTL: 0` ไม่ใช่ "หมดอายุตรงเวลาใน field นั้น"** แบบ `expireAfterSeconds: 0` ของ Mongo framework อ่านค่า 0
ว่า "ไม่ได้ตั้ง TTL" จึงได้ index ธรรมดาที่**ไม่ลบอะไรเลย**และไม่มี error ใช้ `TTL: time.Second` กับ field ที่เก็บ
เวลาหมดอายุ หนึ่งวินาทีที่เพิ่มมาไม่มีผลอะไรเพราะ Mongo กวาดนาทีละครั้งอยู่แล้ว

ถ้าเคยสร้างด้วย `TTL: 0` ไปแล้ว การแก้โค้ดอย่างเดียวไม่พอ Mongo จะไม่ยอมสร้าง index ชื่อเดิมที่ option ต่างกัน
ให้ `DropIndex` ตัวเก่าก่อน แล้วตรวจด้วย `ListIndexes` ว่ามี `expireAfterSeconds`
:::

TTL index ต้องมี key ตัวเดียวและเป็นชนิดวันเวลา งานเบื้องหลังของ Mongo กวาดประมาณนาทีละครั้ง
"หมดอายุ" กับ "หายไปแล้ว" จึงห่างกันได้ถึงหนึ่งนาที
อย่าเอาจังหวะการลบไปใช้เป็นเส้นกั้นด้านความปลอดภัย ให้ตรวจ timestamp ด้วย

TTL เหมาะกับ session, one-time token, แถวของ rate limit และอะไรก็ตามที่มีค่าแค่ช่วงเวลาหนึ่ง
แต่ไม่เหมาะกับข้อมูลที่มี*นโยบาย*การเก็บรักษา เพราะมันลบเงียบๆ และไม่ทิ้งบันทึกไว้

<a id="multikey-indexing-inside-arrays"></a>

## Multikey: index ข้างใน array

index บน path ที่เป็น array คือ multikey index โดย Mongo สร้างหนึ่ง entry ต่อหนึ่ง element:

```go
users.EnsureIndexes(
    core.MongoIndex{Keys: []string{"profile.city"}},
    core.MongoIndex{Keys: []string{"items.sku"}},              // multikey
    core.MongoIndex{Keys: []string{"profile.city", "-profile.age"}},
    core.MongoIndex{Keys: []string{"profile.loc:2dsphere"}},
)
```

compound index หนึ่งตัวมี field ที่เป็น array ได้แค่**ตัวเดียว** `{items.sku, tags}` จะถูกปฏิเสธ
เพราะจำนวน entry จะเท่ากับผลคูณของสอง array

<a id="managing-indexes"></a>

## จัดการ index

```go
list, err := m.ListIndexes("users")     // []map[string]any
err = m.DropIndex("users", "email_1")
```

การ drop index ที่ query พึ่งอยู่ ทำให้ query นั้นกลายเป็นการสแกนทั้ง collection เงียบๆ
ภายใต้โหลดของ production ก่อนลบให้ยืนยันด้วย `explain` ว่ามีอะไรใช้มันอยู่บ้าง

<a id="collection-management"></a>

## จัดการ collection

```go
names, err := m.ListCollections()
err = m.DropCollection("temp_import")
```

## Change streams

change stream คือ feed สดของการเขียนที่เกิดกับ collection ต้องมี **replica set**
server แบบ standalone จะไม่ยอมเปิดให้

```go
stream, err := mongorepo.New[User](ctx).Eq("status", "active").Watch()
if err != nil {
    return err
}
defer stream.Close(ctx)

for stream.Next(ctx) {
    var event struct {
        OperationType string `bson:"operationType"`
        FullDocument  User   `bson:"fullDocument"`
    }
    if err := stream.Decode(&event); err != nil {
        return ctx.NewError(err, errmsgs.DBError)
    }
    ctx.Log().Info("user changed", "op", event.OperationType, "id", event.FullDocument.ID)
}
if err := stream.Err(); err != nil {
    return ctx.NewError(err, errmsgs.DBError)
}
return nil
```

repository ย้าย filter ไปชี้ที่ `fullDocument` ให้ตอนประกอบ pipeline
`Eq("status", "active").Watch()` จึงหมายความตามที่อ่าน คือ change event ของ user ที่ active
ไม่ใช่ event ที่มี field `status` อยู่ชั้นบนสุด

ผ่าน driver layer ด้วย pipeline ของตัวเอง:

```go
stream, err := m.Watch("users", []bson.M{
    {"$match": bson.M{"operationType": bson.M{"$in": []string{"insert", "update"}}}},
})
```

<a id="what-a-change-stream-is-not"></a>

### change stream ไม่ใช่อะไร

| | |
|---|---|
| มัน**คือ** | feed สดสำหรับล้าง cache, ทำ search index, projection, websocket |
| มัน**ไม่ใช่** | คิว: ไม่มี acknowledgement, ไม่มี retry, ไม่มี dead letter |

consumer ที่หายไปจะพลาดสิ่งที่เกิดขึ้นระหว่างนั้น เว้นแต่จะเก็บ resume token ไว้แล้วเปิดใหม่จากจุดนั้น
ถ้าการพลาด event ถือเป็น bug ให้บันทึกสิ่งที่เกิดขึ้นลงที่เก็บถาวร แล้วให้ [job](./jobs.md) มาทำงานต่อ
เหตุผลเดียวกับที่ใช้กับ [pub/sub](./pubsub.md#when-not-to-use-it)

อีกเรื่องคือ ตอน update จะมี `fullDocument` ก็ต่อเมื่อ stream ขอไว้
(`fullDocument: "updateLookup"`) และการ lookup นั้นอ่าน document ในสภาพ*ตอนนี้*
ไม่ใช่สภาพ ณ จังหวะที่เกิดการเปลี่ยนแปลง
