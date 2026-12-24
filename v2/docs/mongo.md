# MongoDB

`core.IMongoDB` คือ abstraction ของ MongoDB ที่ครอบ driver ตัวทางการอีกที `ctx.DBMongo()`
คืน handle ที่ผูกกับ context ของ request ไว้แล้ว method ต่างๆ จึงไม่ต้องรับ `ctx`
และ request ที่ถูกยกเลิกก็ยกเลิก query ที่มันสั่งไว้ไปด้วย

```go
mongo, _ := core.NewMongoDB(env)
app, _   := core.NewApp(env, core.WithMongo("default", mongo))

// ...then, anywhere a context reaches:
var user User
err := ctx.DBMongo().FindOne(&user, "users", bson.M{"email": email})
```

<a id="the-two-layers"></a>

## ใช้งานได้สองชั้น

| ชั้น | คืออะไร | ใช้เมื่อ |
|---|---|---|
| [`mongorepo`](./mongo-repository.md) | generic, มี type, ต่อ chain ได้ | แทบทุกกรณี |
| [`core.IMongoDB`](./mongo-queries.md) | helper บางๆ เหนือ driver, filter เป็น `bson.M` | query ไม่เข้ากับ repository |

```go
// repository — typed, chainable
users, err := mongorepo.New[User](ctx).Eq("status", "active").Sort("-joined").FindAll()

// driver layer — same connection, same request context
var list []User
err := ctx.DBMongo().Find(&list, "users", bson.M{"status": "active"})
```

ทั้งสองชั้นไม่ได้ซ่อน driver ไว้ filter เป็น `bson.M` เหมือนกัน `Collection()` เป็นส่วนหนึ่งของ
interface และอะไรที่ helper ไม่ได้ครอบไว้ เช่น GridFS, `$search` ของ Atlas หรือ cursor ดิบๆ
เรียก method เดียวก็ลงไปถึง

## Driver v2

driver ที่ใช้คือ `go.mongodb.org/mongo-driver/**v2**` และเพราะ core ตั้งใจไม่ซ่อนมัน import path นี้
จึงเป็นเรื่องของ service ด้วย service ที่ยังใช้ driver v1 จะ compile กับ core นี้ไม่ผ่าน และ type ของ
driver สองรุ่นใช้แทนกันไม่ได้ แม้ชื่อจะตรงกัน

สิ่งที่ service ต้องแก้:

```go
// imports
-import "go.mongodb.org/mongo-driver/bson"
-import "go.mongodb.org/mongo-driver/bson/primitive"
+import "go.mongodb.org/mongo-driver/v2/bson"

// the package `primitive` is gone; its types live in `bson`
-ID primitive.ObjectID `bson:"_id,omitempty"`
+ID bson.ObjectID      `bson:"_id,omitempty"`

-oid := primitive.NewObjectID()
+oid := bson.NewObjectID()
```

`bson.M`, `bson.D` และ `bson.A` ชื่อเดิม ความหมายเดิม filter กับ pipeline ที่เขียนด้วยสามตัวนี้
จึงแก้แค่ import

มีสองอย่างที่พฤติกรรมเปลี่ยน ไม่ใช่แค่ย้ายที่:

- **`MaxTime` กลายเป็น deadline ของ context แล้ว** `MongoFindOptions.MaxTime` และตัวอื่นๆ
  ในกลุ่มเดียวกันยังใช้ได้ โดย core เอาค่าไปจำกัดเวลาที่ context ของ operation ซึ่ง driver
  ยังส่งต่อให้ server เป็น `maxTimeMS` เหมือนเดิม ไม่ต้องแก้อะไร
- **`Distinct` decode ให้เลย** ไม่ผ่าน `[]any` อีกแล้ว ปลายทางที่มี type (`&[]string{}`)
  จึงถูก decode ลงไปตรงๆ

<a id="what-this-section-covers"></a>

## หมวดนี้มีอะไรบ้าง

| หน้า | |
|---|---|
| [Connection & configuration](./mongo-connection.md) | replica set, TLS, pool, timeout, named connection |
| [Queries (driver layer)](./mongo-queries.md) | find, count, distinct, การเขียน, object id, duplicate key |
| [Aggregation](./mongo-aggregation.md) | pipeline ผ่าน `IMongoDB` |
| [Repository](./mongo-repository.md) | document, การสร้าง repository, การต่อ chain |
| [Repository: querying](./mongo-repository-queries.md) | เงื่อนไข, field ที่ซ้อนกัน, array, การจัดรูปผลลัพธ์, การแบ่งหน้า |
| [Repository: writing](./mongo-repository-writes.md) | create, update, atomic operator, การแก้ข้อมูลใน array |
| [Repository: pipelines](./mongo-repository-aggregation.md) | builder แบบมี type ของ `$lookup`/`$group`/`$facet` |
| [Repository: recipes](./mongo-repository-recipes.md) | ตัวอย่าง endpoint และ service แบบครบทั้งตัว |
| [Indexes & change streams](./mongo-indexes.md) | `EnsureIndex`, TTL, partial, multikey, `Watch` |
| [Transactions](./mongo-transactions.md) | มี replica set แล้วได้อะไร |
| [Query logging](./mongo-logging.md) | สิ่งที่ driver คุยกับ server ลง log มากแค่ไหน |

<a id="the-document"></a>

## หน้าตาของ document

```go
type User struct {
    ID     string    `bson:"_id,omitempty" json:"id"`
    Email  string    `bson:"email"         json:"email"`
    Name   string    `bson:"name"          json:"name"`
    Status string    `bson:"status"        json:"status"`
    Joined *time.Time `bson:"joined"       json:"joined"`
}

func (User) CollectionName() string { return "users" }
```

::: warning `_id` ที่ Mongo สร้างเอง อ่านกลับเข้า `ID string` ไม่ได้
ตั้งแต่ driver v2 การ decode `ObjectID` ลง field ชนิด `string` **ถูกปฏิเสธ** เว้นแต่จะเปิด
`Decoder.ObjectIDAsHexString` ซึ่ง core ยังไม่ได้เปิด — เขียนได้ปกติ แต่จะ error ตอนอ่านกลับ:

```
error decoding key _id: decoding an object ID into a string is not supported by default
```

`ID string` จึงใช้ได้เมื่อ **แอปเป็นคนกำหนด id เอง** (uuid/ulid ที่เซ็ตก่อน `Create` —
`_id` ที่เก็บจะเป็น string) ส่วน collection ที่ปล่อยให้ Mongo สร้าง `_id` ให้ ต้องประกาศเป็น
`bson.ObjectID`:

```go
type User struct {
    ID bson.ObjectID `bson:"_id,omitempty" json:"id"`
    // …
}
```
:::

`CollectionName` ที่ประกาศบน **value** ทำให้ type นี้ตรงตาม `core.IDocument` จึงเขียน
`mongorepo.New[User]` ได้ ไม่ใช่ `New[*User]` ส่วน tag `_id` ที่มี `omitempty`
คือสิ่งที่ปล่อยให้ Mongo สร้าง id เอง แล้ว repository เขียน id นั้นกลับเข้า struct ให้

driver layer ไม่ต้องมี `CollectionName` เพราะรับชื่อ collection เป็น string argument อยู่แล้ว
แต่ document ที่ใช้กับทั้งสองชั้นก็ควรมีไว้ ชื่อจะได้อยู่ที่เดียว

<a id="no-configuration-no-silence"></a>

## ไม่ได้ตั้งค่า ก็ไม่เงียบ

ถึงไม่ได้ตั้ง `DB_MONGO_*` เลย `ctx.DBMongo()` ก็ยังไม่เป็น nil แต่ทุกคำสั่งจะ fail ด้วย
`MONGO_DISABLED` ต่างจาก cache ตรงที่มัน**ไม่** degrade ไปเงียบๆ เพราะการอ่านที่ไม่ได้อะไรกลับมา
โดยไม่บอก กับการเขียนที่หายไปโดยไม่บอก แย่กว่า fail ให้เห็นชัดๆ ทั้งคู่

```go
if !ctx.DBMongo().Enabled() {
    // an honest branch, when a path can genuinely work without Mongo
}
```

## Errors

| กรณี | สิ่งที่ได้กลับมา |
|---|---|
| ไม่มีอะไรตรงเงื่อนไข | error ที่ wrap `core.ErrDocumentNotFound` (404, `NOT_FOUND`) |
| ชน unique index | error ที่ wrap `core.ErrDuplicateKey` (**409**) |
| hex id ที่ไม่ใช่ hex id จริง | 400, `INVALID_ID` |
| ไม่ได้ตั้งค่า | error ที่ wrap `core.ErrMongoDisabled` (`MONGO_DISABLED`) |

```go
if _, err := m.InsertOne("users", user); errors.Is(err, core.ErrDuplicateKey) {
    return c.NewError(err, emsgs.EmailAlreadyExists)   // an answer, not a 500
}
```

การเขียนรายงานว่า**ทำอะไรไปบ้าง** ไม่ใช่แค่ว่า fail หรือเปล่า โดยมี `Matched`, `Modified`,
`UpsertedID` ให้ดู กรณี "ไม่มีอะไรตรงเงื่อนไข" จึงเป็นเรื่องที่ผู้เรียกตอบได้ ไม่ใช่ความเงียบ

<a id="best-practices"></a>

## แนวทางที่แนะนำ

- **ออกแบบ schema ถึงแม้มันจะ schemaless** — collection ที่แต่ละ document หน้าตาไม่
  เหมือนกัน คือ collection ที่ query ไม่ได้ในอีกหกเดือน
- **index ตาม query ที่มีจริง** และตรวจด้วย `explain` — Mongo ยินดีสแกนทั้ง collection
  ให้เงียบๆ จนกว่าข้อมูลจะโต
- **อย่าให้ document โตไม่จำกัด** — array ที่ append ไปเรื่อยๆ ชนเพดาน 16 MB วันหนึ่ง
  แน่นอน แยกเป็น collection ลูกตั้งแต่ตอนที่ยังเลือกได้
- **`*time.Time` และตัวเลข 64 บิตเป็นค่าตั้งต้นของ document** เหมือนฝั่ง SQL —
  field ที่ยังไม่มีค่าใน Mongo คือ field ที่ไม่มีอยู่จริง pointer จึงตรงกับความจริงมากกว่า
- **projection เสมอเมื่อ document ใหญ่** — อ่านเฉพาะ field ที่ใช้
- **ใช้ [`mongorepo`](./mongo-repository.md) แทนการประกอบ `bson.M` เอง** — typed operator
  ทำให้ field ที่พิมพ์ผิดเป็น compile error แทนที่จะเป็น query ที่คืน 0 แถว
- **pipeline ที่คืนข้อมูลมากต้องระวังเพดาน BSON** — pagination ของ core สลับกลยุทธ์ให้
  ตามขนาดหน้าแล้ว แต่ pipeline ที่เขียนเองต้องคิดเอง
- **transaction ต้องมี replica set** — และควรใช้เมื่อจำเป็นจริง ไม่ใช่เป็นนิสัยติดมาจาก SQL
- **mongo ไม่ degrade เงียบ** — ไม่ได้ตั้งค่าแล้วทุกคำสั่ง fail พร้อมบอกว่า config ไหนหาย
