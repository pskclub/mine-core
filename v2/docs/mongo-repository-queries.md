# Repository: querying

ทุกอย่างในหน้านี้ต่อ chain ได้และเป็น copy-on-write ยังไม่มีอะไรรันจนกว่าจะเรียก finisher

```go
users := mongorepo.New[User](ctx)

list, err := users.Eq("status", "active").Sort("-joined").Limit(20).FindAll()
first, err := users.Eq("status", "active").First()   // lowest _id
latest, err := users.Eq("status", "active").Last()   // highest _id
user, err := users.Eq("email", email).FindOne()
```

## Conditions

```go
users.Eq("status", "active")
users.Ne("status", "banned")
users.In("role", "admin", "owner")
users.NotIn("role", "guest")
users.Gt("age", 18)      // Gte / Lt / Lte
users.Between("joined", from, to)
users.HasField("deleted_at", false)
users.Regex("email", "^ann", "i")
users.Search(q, "name", "email")   // case-insensitive substring, term escaped
users.ByID(id)                     // parses a hex id into an ObjectID
users.ElemMatch("items", bson.M{"sku": "A-1", "qty": 2})
users.HasAll("tags", "beta", "vip")
users.HasSize("tags", 3)
users.Or(bson.M{"role": "admin"}, bson.M{"role": "owner"})
users.Not(bson.M{"status": "banned"})
users.Where(bson.M{"$expr": ...})  // anything else, as it is
```

เงื่อนไขทั้งหมดเชื่อมกันด้วย AND และถ้ามีสองเงื่อนไขบน **field เดียวกัน** จะกลายเป็น `$and` ชัดๆ
ไม่ใช่ตัวที่สองทับตัวแรกไปเงียบๆ:

```go
users.Gte("age", 18).Lte("age", 65)
// → {"$and": [{"age": {"$gte": 18}}, {"age": {"$lte": 65}}]}
```

`Search` escape คำค้นก่อนประกอบเป็น regex คนที่พิมพ์ `.*` เข้ามาจึงได้การค้นหาตัวอักษรนั้นจริงๆ
ไม่ใช่การสแกนทั้ง collection ส่วน `Regex` ที่เขียนเองไม่ได้ escape ให้ ต้อง escape เอง
หรือใช้ `Search` แทน

<a id="nested-fields-and-arrays"></a>

## field ที่ซ้อนกันและ array

Mongo อ้างถึงทุกอย่างใน document ด้วย path ที่คั่นด้วยจุด และทุก method ที่รับชื่อ field
ก็รับ path แบบนี้ ทั้ง filter, sort, projection, update, `Pluck` และ key ของ index
สมมติว่ามี struct แบบนี้:

```go
type User struct {
    ID      string   `bson:"_id,omitempty"`
    Profile Profile  `bson:"profile"`
    Items   []Item   `bson:"items"`
    Tags    []string `bson:"tags"`
}

type Profile struct {
    City string `bson:"city"`
    Age  int64    `bson:"age"`
}

type Item struct {
    SKU string `bson:"sku"`
    Qty int64    `bson:"qty"`
}
```

```go
users.Eq("profile.city", "BKK")          // subdocument field
users.Gte("profile.age", 18)
users.Eq("items.sku", "A-1")             // matches if *any* element has it
users.Eq("tags", "beta")                 // an array contains a value
users.Sort("-profile.age")
users.Select("profile.city", "items.sku")
users.Omit("profile.national_id")
users.Update("profile.city", "CNX")      // $set on the nested field only
```

<a id="the-trap"></a>

### จุดที่พลาดกันบ่อย

เงื่อนไขแบบ path สองข้อบน array เดียวกัน เป็นจริงได้จาก element **คนละตัว**กัน
ส่วน `ElemMatch` บังคับว่า element ตัวเดียวต้องผ่านครบทุกข้อ:

```go
// matches a user whose items contain SKU "A-1" *and* (some other) item of qty 2
users.Eq("items.sku", "A-1").Eq("items.qty", 2)

// matches a user with one item that is both
users.ElemMatch("items", bson.M{"sku": "A-1", "qty": 2})
```

เรื่องนี้ไม่ใช่ความเพี้ยนของ repository แต่เป็นวิธีที่ Mongo จับคู่ array และเป็นต้นเหตุ
ที่พบบ่อยที่สุดของอาการ "query คืน document ที่เห็นชัดๆ ว่าไม่ตรงเงื่อนไข"

เงื่อนไขอื่นๆ ของ array:

```go
users.HasAll("tags", "beta", "vip")   // contains every one of them
users.HasSize("tags", 3)              // exactly three elements
users.HasField("profile.city", true)  // the path is present
```

<a id="reading-values-out-of-arrays"></a>

### ดึงค่าออกจาก array

`Pluck` เดินตาม path ข้าม array แบบเดียวกับ Mongo คือได้หนึ่งค่าต่อหนึ่ง element
แล้วรวมเป็น list ชั้นเดียว:

```go
var cities []string
err := users.Eq("status", "active").Pluck("profile.city", &cities)

var skus []string
err = users.Pluck("items.sku", &skus)   // every sku of every matching user
```

ถ้าอยากได้ผลลัพธ์รูปอื่น เช่น ตัว item เอง หนึ่งแถวต่อหนึ่ง element หรือแบบจัดกลุ่มหรือนับจำนวน
ให้ unwind ใน [pipeline](./mongo-repository-aggregation.md#unwinding):

```go
type itemRow struct {
    SKU   string `bson:"_id"`
    Total int64    `bson:"total"`
}

rows, err := mongorepo.Aggregate[itemRow](users.Eq("status", "active")).
    Unwind("items", false).                  // one row per item
    Group("$items.sku", bson.M{"total": bson.M{"$sum": "$items.qty"}}).
    Sort("-total").
    All()
```

## Shaping

```go
users.Sort("-joined", "name")   // "-" is descending; entries accumulate in order
users.Limit(20).Skip(40)
users.Select("name", "email")   // only these fields
users.Omit("password")          // everything but these
users.Hint("email_1")           // force an index
users.Options(core.MongoFindOptions{Collation: …, MaxTime: …})
```

`Select` กับ `Omit` คือ `$project` ตัวเดียวกันที่มองจากคนละด้าน อย่าใช้พร้อมกัน `Select`
ที่ไม่ได้เลือก field ไหน field นั้นจะกลับมาเป็น zero value
ซึ่งมีผลถ้าเอา struct นั้นไปเขียนกลับด้วย `Save`

<a id="counting-plucking-paging-streaming"></a>

## นับ, ดึงค่า, แบ่งหน้า, stream

```go
n, err := users.Eq("status", "active").Count()
ok, err := users.Eq("email", email).Exists()

var emails []string
err = users.Eq("status", "active").Pluck("email", &emails)

var statuses []string
err = users.Distinct("status", &statuses)

page, err := users.Eq("status", "active").Sort("-joined").
    Pagination(c.GetPageOptions())     // → *core.Page[User]

err = users.Eq("status", "active").Each(func(u User) error {
    return export(u)                   // streams; never holds the result set
})
```

`Sort` ใน chain คือลำดับ **default** ของ `Pagination` ถ้า request ส่ง `OrderBy` มา ค่าใน request ชนะ
endpoint จึงตั้ง default ที่เหมาะสมไว้ได้ โดยผู้เรียกยังเปลี่ยนเองได้:

```go
page, err := users.Eq("tenant_id", id).
    Sort("-joined").                              // used when order_by is absent
    Pagination(c.GetPageOptionsWithAllowed("joined", "name"))
```

`Each` stream ด้วย cursor และถือข้อมูลทีละ batch export document หนึ่งล้านตัวจึงใช้ memory
เท่ากับหนึ่งพันตัว ส่วน `FindAll` ไม่ใช่แบบนั้น มันโหลดทุกอย่างขึ้นมาทั้งหมด

<a id="escape-hatches"></a>

## เมื่อต้องลงไปใต้ repository

```go
users.Filter()          // the bson.M built so far
users.FindOptions()     // the sort/limit/skip/projection built so far
users.Collection()      // *mongo.Collection
users.DB()              // core.IMongoDB
```

`Filter()` ทำให้สิ่งที่ไม่ใช่ repository เอา chain ไปใช้ต่อได้ เช่น sub-pipeline ของ `$lookup`,
`Watch` หรือการเรียก driver ตรงๆ เงื่อนไขจึงยังอยู่ที่เดียว:

```go
cur, err := users.Eq("status", "active").Collection().
    Find(users.DB().Context(), users.Filter())
```
