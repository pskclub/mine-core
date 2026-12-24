# Repository: writing

ขอบเขตของการเขียนคือเงื่อนไขที่ chain ถืออยู่ เรื่องความปลอดภัยของหน้านี้มีเท่านี้:
`UpdateAll` ที่ไม่มีเงื่อนไขจะแก้ทั้ง collection

## Creating

```go
users := mongorepo.New[User](ctx)

u := User{Email: "ann@example.com", Name: "ann"}
if err := users.Create(&u); err != nil {
    return err
}
u.ID   // filled in — the repository writes the generated id back, as GORM does
```

```go
ids, err := users.CreateMany([]User{a, b, c})   // ids in order
```

`Create` รับ pointer ด้วยเหตุผลเดียวเท่านั้น คือให้ใช้ id ที่เพิ่งสร้างได้เลยโดยไม่ต้องอ่านซ้ำอีกรอบ

## Updating

```go
res, err := users.ByID(id).Updates(bson.M{"name": "bob"})     // $set
res, err = users.ByID(id).Update("name", "bob")               // one field
res, err = users.ByID(id).Update("profile.city", "CNX")       // a nested field
res, err = users.Eq("status", "new").UpdateAll(bson.M{"status": "active"})
res, err = users.Eq("email", email).Upsert(bson.M{"name": "ann"})

if res.Matched == 0 {
    // nothing matched — the caller decides whether that is a 404
}
```

map ธรรมดาจะถูกห่อด้วย `$set` ให้ ส่วน map ที่เขียนเป็น operator มาอยู่แล้วจะถูกส่งต่อไปตามเดิม
`Updates(bson.M{"$inc": …})` จึงทำตามที่เขียนไว้:

```go
users.ByID(id).Updates(bson.M{"$inc": bson.M{"seats": -1}, "$set": bson.M{"updated_at": now}})
```

`Updates` กับ `Update` แก้ document **แรก**ที่ตรงเงื่อนไข ส่วน `UpdateAll` แก้ทุกตัว
ตั้งชื่อแบบนี้โดยตั้งใจ ตัวที่แปลว่า "หลาย document" คือตัวที่อ่านแล้วรู้ว่าเป็นการทำทีละมากๆ

เหมือนกับ `Delete` คำสั่งที่เขียน document เดียว**ไม่ยอมรับ scope ว่าง**: `Updates`,
`Update`, `Inc`, `Push`, `Pull`, `AddToSet`, `Unset` และ `DeleteOne` ที่ไม่มี filter
จะคืน 400 `UNSCOPED_UPDATE` / `UNSCOPED_DELETE` แทนที่จะไปแก้ document
ตัวไหนก็ตามที่ server บังเอิญเรียงมาก่อน ส่วน `UpdateAll`, `Upsert`, `Save` และ
`FindOneAndUpdate` เป็นรูปแบบที่ผู้เขียนตั้งใจเลือกใช้ จึงยังรับ scope ว่างได้

<a id="what-the-result-tells-you"></a>

### ผลลัพธ์บอกอะไรบ้าง

```go
type MongoUpdateResult struct {
    Matched    int64
    Modified   int64
    Upserted   int64
    UpsertedID string
}
```

`Matched > 0 && Modified == 0` แปลว่าเจอ document แล้ว และมันมีค่าเหล่านั้นอยู่ก่อนแล้ว
คือสำเร็จโดยไม่มีอะไรต้องเปลี่ยน ไม่ใช่ความล้มเหลว ที่การเขียนคืนผลลัพธ์กลับมา
ก็เพื่อให้แยกกรณีนี้ออกจาก "ไม่มี document นั้น" ได้

## Replacing

```go
err = users.Save(&u)          // replace the whole document
```

`Save` แทนที่ document ที่ตรงกับ scope และ insert ให้เมื่อไม่มี ถ้าไม่มี scope จะหาจาก `_id`
**ของ document เอง** และถ้าไม่มี id ด้วย ก็เท่ากับ `Create`

`Save` จึงเป็นเครื่องมือที่ผิดหลังจากใช้ `Select` เพราะ field ที่ไม่เคยอ่านมาจะถูกเขียนกลับเป็น zero value
ถ้าจะเขียนแค่บางส่วนให้ใช้ `Updates`

## Deleting

```go
n, err := users.ByID(id).DeleteOne()
n, err = users.Eq("status", "stale").Delete()
n, err = users.DeleteAll()                  // the deliberate "empty it" version
```

`Delete` **ที่ไม่มี filter จะถูกปฏิเสธ**ด้วย 400 (`UNSCOPED_DELETE`) เพราะการลบจนเกลี้ยง collection
แทบทุกครั้งมาจากการลืมใส่ filter ไม่ใช่ความตั้งใจ และจังหวะที่ควรรู้ตัวคือก่อนรัน ไม่ใช่หลังรัน

<a id="atomic-operators"></a>

## operator แบบ atomic

การอ่านมาแก้แล้วเขียนกลับทำให้ update หายเมื่อสอง request ทำพร้อมกัน
กลุ่มนี้คำนวณใน database เลย:

```go
users.ByID(id).Inc("login_count", 1)
users.ByID(id).Inc("credits", -amount)
users.ByID(id).Push("tags", "beta")
users.ByID(id).Push("tags", "beta", "vip")   // $each
users.ByID(id).AddToSet("tags", "beta")      // no duplicates
users.ByID(id).Pull("tags", "beta")
users.ByID(id).Unset("reset_token", "reset_sent_at")
```

`Push` ต่อท้ายเสมอโดยไม่มีเงื่อนไข ส่วน `AddToSet` ข้ามค่าที่มีอยู่แล้ว array "tags" ที่มีค่าซ้ำงอกมา
ทุกครั้งที่ฟอร์มถูกส่งซ้ำ คือ bug ที่ `AddToSet` มีไว้ป้องกัน

<a id="claiming-a-document"></a>

## จอง document

`FindOne` แล้วตามด้วย `Updates` คือ race: worker สองตัวอ่านงานในคิวตัวเดียวกัน แล้วเริ่มทำทั้งคู่
`FindOneAndUpdate` เป็น operation เดียว จึงมีผู้ชนะแค่ตัวเดียวเสมอ:

```go
job, err := jobs.Eq("status", "queued").Sort("created_at").
    FindOneAndUpdate(bson.M{"status": "running", "worker": workerID})
if errors.Is(err, core.ErrDocumentNotFound) {
    // the queue is empty
}
job.Status   // "running" — the repository returns the document *after* the change
```

`Sort` เป็นตัวตัดสินว่าจะจอง document ไหนเมื่อมีหลายตัวตรงเงื่อนไข และเป็นสิ่งที่ทำให้คำสั่งนี้
กลายเป็นการ pop ออกจากคิว ถ้า options ไม่ได้ระบุ `Sort` มา จะใช้ของ chain

> repository ตั้ง default ของ `ReturnNew` เป็น **true** (ได้ document หลังแก้)
> ซึ่งเป็นคำตอบที่ใช้ประโยชน์ได้เวลาจองงาน ส่วน driver layer
> ([`IMongoDB.FindOneAndUpdate`](./mongo-queries.md#atomic-find-and-modify))
> คงค่า default ของ Mongo เองไว้ คือได้ตัว*ก่อน*แก้ ถ้าอยากได้ค่าเดิมให้ส่ง
> `core.MongoFindModifyOptions{ReturnNew: false}`

```go
job, err = jobs.Eq("status", "queued").FindOneAndDelete()
```

<a id="find-or-create"></a>

## หา ถ้าไม่มีก็สร้าง

```go
u := User{Email: email, Status: "trial"}
found, err := users.Eq("email", email).FindOneOrCreate(&u)
```

คำสั่งนี้คือการอ่านแล้วตามด้วยการเขียน จึงแพ้ race ได้ ถ้าเรื่องห้ามซ้ำสำคัญจริง
ให้ใส่ unique index ที่ field นั้น แล้วใช้ error จากการ insert เป็นคำตอบ
เพราะ index คือสิ่งเดียวที่บังคับเรื่องนี้ได้:

```go
users.EnsureIndexes(core.MongoIndex{Keys: []string{"email"}, Unique: true})

if err := users.Create(&u); errors.Is(err, core.ErrDuplicateKey) {
    return c.NewError(err, emsgs.EmailAlreadyExists)   // a 409
}
```

<a id="updating-inside-an-array"></a>

## แก้ข้อมูลข้างใน array

positional operator ต้องรู้ว่าจะทำกับ element ไหนบ้าง `ArrayFilters` มีไว้เพื่อบอกเรื่องนี้:

```go
// every element
users.ByID(id).Updates(bson.M{"items.$[].seen": true})

// only the elements matching a filter
users.ByID(id).Updates(
    bson.M{"items.$[low].qty": 1},
    core.MongoUpdateOptions{ArrayFilters: []any{bson.M{"low.qty": bson.M{"$lt": 1}}}},
)

// the one element the *query* matched
users.ByID(id).ElemMatch("items", bson.M{"sku": "A-1"}).
    Updates(bson.M{"items.$.qty": 5})
```

สามแบบนี้ต่างกันจริงๆ: `$[]` คือทุกตัว, `$[name]` คือตัวที่ตรงกับ filter ชื่อนั้น และ `$`
คือ element ตัวเดียวที่ `ElemMatch` ของ query เลือกไว้ แบบสุดท้ายต้องให้ query จับคู่ได้ถึงระดับ element
ก่อน `Eq("items.sku", …)` ธรรมดาใช้ไม่ได้

คำสั่งที่ทำกับ array ทั้งก้อน:

```go
users.ByID(id).Push("items", Item{SKU: "A-1", Qty: 1})
users.ByID(id).Pull("items", bson.M{"sku": "A-1"})
```

`Inc`, `Push`, `Pull`, `AddToSet` และ `Unset` **ไม่รับ `ArrayFilters`** จึงใช้ `$[name]` กับมันไม่ได้
Mongo จะปฏิเสธทั้งคำสั่งเพราะไม่มี filter ชื่อนั้น จะบวกเฉพาะบาง element ให้เขียน operator เองผ่าน `Updates`:

```go
users.ByID(id).Updates(
    bson.M{"$inc": bson.M{"items.$[cur].qty": 1}},
    core.MongoUpdateOptions{ArrayFilters: []any{bson.M{"cur.sku": "A-1"}}},
)
```

## Bulk writes

หลาย operation ที่ต่างกัน ใน round trip เดียว:

```go
res, err := users.BulkWrite([]mongo.WriteModel{
    mongo.NewUpdateOneModel().
        SetFilter(bson.M{"email": "a@b.com"}).
        SetUpdate(bson.M{"$set": bson.M{"status": "active"}}).
        SetUpsert(true),
    mongo.NewDeleteOneModel().SetFilter(bson.M{"email": "old@b.com"}),
}, false)   // unordered
```

แบบ unordered เร็วกว่า และทำต่อไปแม้มีบางตัว fail จึงเป็น default ที่เหมาะเมื่อแต่ละ operation
ไม่ขึ้นต่อกัน

## Transactions

```go
err := users.Transaction(func(tx *mongorepo.Repo[User]) error {
    if err := tx.Create(&user); err != nil {
        return err
    }
    _, err := tx.ByID(id).Inc("seats", -1)
    return err
})
```

ข้างในให้ใช้ repository `tx` เพราะตัวข้างนอกไม่ได้อยู่ใน transaction ถ้าทำข้ามหลาย collection
ให้เอา handle จาก `core.IMongoDB` ดู [Transactions](./mongo-transactions.md)
