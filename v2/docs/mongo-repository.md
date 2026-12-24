# Mongo repository

`mongorepo.Repo[D]` คือ repository แบบ generic ที่ทำงานบน Mongo หน้าตาเดียวกับ
[repository](./repository.md) ฝั่ง SQL: ผูก context ครั้งเดียวตอน `New`, method ที่ใช้ query
ไม่ต้องรับ `ctx` และ chain เป็นแบบ copy-on-write แตก query ตั้งต้นออกเป็นหลายทางได้อย่างปลอดภัย

```go
import "github.com/pskclub/mine-core/v2/mongorepo"

users := mongorepo.New[User](ctx)
user, err := users.Eq("email", email).FindOne()
```

มันเป็นชั้นที่วางอยู่บน [`core.IMongoDB`](./mongo.md) ไม่ได้มาแทน ทุกอย่างที่มันทำยังเขียนเองได้
และอะไรที่มันไม่ได้ครอบไว้ก็เข้าถึงได้ผ่าน `Collection()`

เนื้อหาแบ่งเป็นสี่หน้า หน้านี้คือการสร้าง repository กับกติกาของมัน ต่อด้วย
[querying](./mongo-repository-queries.md), [writing](./mongo-repository-writes.md) และ
[pipelines](./mongo-repository-aggregation.md)

<a id="the-document"></a>

## หน้าตาของ document

```go
type User struct {
    ID     string    `bson:"_id,omitempty" json:"id"`
    Email  string    `bson:"email"         json:"email"`
    Name   string    `bson:"name"          json:"name"`
    Status string    `bson:"status"        json:"status"`
    Age    int64       `bson:"age"           json:"age"`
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

`CollectionName` ที่ประกาศบน **value** (ไม่ใช่ pointer) คือสิ่งที่ทำให้ type นี้ตรงตาม
`core.IDocument` จึงเขียน `New[User]` ได้ ไม่ใช่ `New[*User]` ส่วน tag `_id` ที่มี `omitempty`
คือสิ่งที่ปล่อยให้ Mongo สร้าง id เอง แล้ว repository เขียน id นั้นกลับเข้า struct ให้

tag สองชุด สำหรับคนอ่านสองกลุ่ม: `bson` คือรูปที่ document ถูกเก็บ `json` คือรูปที่ API ตอบ
พอแยกกันแล้ว จะเปลี่ยนชื่อ field ที่ส่งออกไปก็ไม่ต้องทำ migration และ `_id` ก็ไม่หลุดออกไปใน
response ในชื่อ `_id`

<a id="creating-one"></a>

## การสร้าง repository

```go
users := mongorepo.New[User](ctx)                    // ctx = core.IContext
users := mongorepo.NewIn[User](ctx.DBSMongo("audit"))  // a named connection
users := mongorepo.NewIn[User](tx)                   // inside a transaction
```

`New` เอา connection จาก `ctx.DBMongo()` และเอา deadline จาก `ctx` ส่วน `NewIn` ผูกกับ
`core.IMongoDB` ตัวที่ระบุ ใช้เมื่ออยากได้ repository แบบมี type จาก handle ของ transaction
หรือจาก cluster ที่สอง

## Copy-on-write

ทุก method ที่ต่อ chain ได้คืน repository ตัว**ใหม่** query ตั้งต้นจึงใช้ร่วมกัน แตกแขนง
และใช้ซ้ำได้ โดยแขนงหนึ่งไม่เห็นเงื่อนไขของอีกแขนง:

```go
base := mongorepo.New[User](ctx).Eq("tenant_id", tenantID)

active, _   := base.Eq("status", "active").Count()
inactive, _ := base.Eq("status", "inactive").Count()
```

ค่า `Repo[D]` คือ *query* ไม่ใช่ connection ไม่มีอะไรต้องปิด และเก็บไว้ใน struct ได้อย่างปลอดภัย

<a id="conditions-accumulate"></a>

## เงื่อนไขสะสมกันไปเรื่อยๆ

เงื่อนไขทั้งหมดเชื่อมกันด้วย AND และถ้ามีสองเงื่อนไขบน **field เดียวกัน** จะกลายเป็น `$and` ชัดๆ
ไม่ใช่ตัวที่สองทับตัวแรกไปเงียบๆ:

```go
users.Gte("age", 18).Lte("age", 65)
// → {"$and": [{"age": {"$gte": 18}}, {"age": {"$lte": 65}}]}
```

ที่ควรรู้ไว้เพราะถ้าเขียนเรื่องเดียวกันนี้ด้วย `bson.M` แบบตรงๆ มันจะเหลือแค่เงื่อนไขสุดท้าย
โดยไม่บอกอะไรเลย

## Errors

finisher คืน `core.IError` กรณีที่ไม่มีอะไรตรงเงื่อนไขคือ `core.ErrDocumentNotFound`:

```go
user, err := users.Eq("email", email).FindOne()
switch {
case errors.Is(err, core.ErrDocumentNotFound):
    return c.NewError(err, emsgs.UserNotFound)      // 404
case err != nil:
    return err
}
```

`Count`, `Exists` และ `FindAll` ไม่เคยรายงานความว่างเปล่าเป็น error
การไม่มี document เลยก็เป็นคำตอบอย่างหนึ่ง

<a id="escape-hatches"></a>

## เมื่อต้องลงไปใต้ repository

```go
users.DB()              // core.IMongoDB
users.Collection()      // *mongo.Collection for this document
users.Filter()          // the bson.M built so far
users.FindOptions()     // the sort/limit/skip/projection built so far
users.BulkWrite(models, ordered)
```

`Filter()` คือตัวที่ควรหยิบมาใช้เมื่อต้องส่ง query ต่อให้สิ่งที่ repository ไม่ได้ครอบไว้
เช่น sub-pipeline ของ `$lookup`, `Watch` หรือการเรียก driver ตรงๆ
เพราะเงื่อนไขก็ยังเขียนไว้แค่ครั้งเดียว

## Mocking

ให้โค้ดพึ่ง interface แคบๆ แทนที่จะพึ่ง struct:

```go
type Users interface {
    mongorepo.Reader[User]
    mongorepo.Writer[User]
}
```

ใน unit test ให้ฝัง `core.IMongoDB` ไว้ใน fake แล้ว implement เฉพาะ method ที่กำลังทดสอบ
ตัวอื่นที่ถูกเรียกจะ panic แทนที่จะคืน zero value ไปเงียบๆ

ไม่มี Mongo แบบ in-memory ให้ และจะไม่มี เพราะ query engine ปลอมทำให้ test ผ่าน
ทั้งที่รันกับ server จริงแล้วไม่ผ่าน ซึ่งแย่กว่าไม่มี test ให้รันกับ Mongo จริงด้วย `make test-integration`
ดู [Testing](./testing-integration.md)
