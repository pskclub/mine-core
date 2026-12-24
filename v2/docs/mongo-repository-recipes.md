# Recipes

ตัวอย่างแบบครบทั้งตัวของงานที่ service ทำกับ Mongo repository จริงๆ

<a id="a-list-endpoint"></a>

## endpoint แบบ list

```go
func ListOrders(c core.IHTTPContext) error {
    opts := c.GetPageOptionsWithAllowed("created_at", "total", "status")

    repo := mongorepo.New[Order](c).Eq("tenant_id", c.GetUser().Data["tenant_id"])

    if status := c.QueryParam("status"); status != "" {
        repo = repo.Eq("status", status)
    }
    if opts.Q != "" {
        repo = repo.Search(opts.Q, "code", "customer.name")
    }

    page, err := repo.Sort("-created_at").Pagination(opts)
    if err != nil {
        return err
    }
    return c.JSON(http.StatusOK, page)
}
```

`Search` escape คำค้นให้ คนที่พิมพ์ `.*` จึงได้ค้นหาตัวอักษรนั้นจริงๆ ไม่ใช่สแกนทั้ง collection
`Sort` ใน chain คือค่า default ถ้า request มี `order_by` มา ค่าใน request ชนะ

<a id="get-one-with-a-404"></a>

## ดึงตัวเดียว ไม่เจอตอบ 404

```go
func GetOrder(c core.IHTTPContext) error {
    order, err := mongorepo.New[Order](c).
        Eq("tenant_id", c.GetUser().Data["tenant_id"]).
        ByID(c.Param("id")).
        FindOne()

    switch {
    case errors.Is(err, core.ErrDocumentNotFound):
        return c.NewError(err, emsgs.OrderNotFound)
    case err != nil:
        return err
    }
    return c.JSON(http.StatusOK, order)
}
```

เงื่อนไข tenant อยู่ใน query เลย id ของ tenant อื่นจึงเป็น 404 ไม่ใช่ 403 ส่วน `ByID` parse hex id ให้
จึงไม่เกิดกรณีที่ filter ด้วย string แล้วไม่ตรงกับอะไรเลยโดยไม่มีอะไรบอก

<a id="tenant-scoping-in-one-place"></a>

## จำกัด tenant ไว้ที่เดียว

ที่นี่ไม่มี scope แบบ GORM แต่ query ตั้งต้นเป็น value ธรรมดา สร้างครั้งเดียวแล้วแตกแขนงได้:

```go
func orders(c core.IHTTPContext) *mongorepo.Repo[Order] {
    return mongorepo.New[Order](c).Eq("tenant_id", c.GetUser().Data["tenant_id"])
}
```

```go
paid, _  := orders(c).Eq("status", "paid").Count()
recent,_ := orders(c).Sort("-created_at").Limit(10).FindAll()
```

ที่ปลอดภัยก็เพราะ copy-on-write แต่ละแขนงมองไม่เห็นเงื่อนไขของอีกแขนง

<a id="check-then-act-without-the-race"></a>

## ตรวจก่อนทำ โดยไม่มี race

```go
// ❌ two requests can both pass the check
o, _ := orders.ByID(id).FindOne()
if o.Status == "pending" {
    orders.ByID(id).Update("status", "cancelled")
}

// ✅ the precondition is in the filter, and Matched is the answer
res, err := orders.ByID(id).Eq("status", "pending").
    Updates(bson.M{"status": "cancelled", "cancelled_at": time.Now()})
if err != nil {
    return err
}
if res.Matched == 0 {
    return c.NewError(nil, emsgs.OrderNotCancellable)
}
```

การเขียน document เดียวใน Mongo เป็น atomic อยู่แล้ว พอเอาเงื่อนไขไปไว้ใน filter
จึงไม่ต้องใช้ transaction และไม่ต้องใช้ lock

<a id="claiming-work-from-a-queue-collection"></a>

## จองงานจาก collection ที่ใช้เป็นคิว

```go
job, err := mongorepo.New[Job](ctx).
    Eq("status", "queued").
    Lte("run_at", time.Now()).
    Sort("run_at").
    FindOneAndUpdate(bson.M{
        "status":     "running",
        "worker":     workerID,
        "started_at": time.Now(),
    })
switch {
case errors.Is(err, core.ErrDocumentNotFound):
    return nil            // nothing to do
case err != nil:
    return err
}
// job is the document *after* the change — the repository defaults ReturnNew
```

เป็น operation เดียว จึงมี worker ที่ชนะแค่ตัวเดียวเสมอ `Sort` ตัดสินว่าจะจอง document ไหน
ต้องมี index `{status: 1, run_at: 1}` ไม่อย่างนั้นทุกรอบที่ poll คือการสแกนทั้ง collection

<a id="counters-that-do-not-lose-updates"></a>

## ตัวนับที่ update ไม่หาย

```go
users.ByID(id).Inc("login_count", 1)
users.ByID(id).Inc("credits", -amount)
users.ByID(id).AddToSet("device_ids", deviceID)      // no duplicates
users.ByID(id).Pull("device_ids", deviceID)
users.ByID(id).Unset("reset_token", "reset_sent_at")
```

อย่าอ่านตัวเลขมาแก้แล้วเขียนกลับเด็ดขาด `$inc` เป็น atomic แต่ `u.Credits - n`
ที่เขียนกลับไปไม่ใช่

ถ้าไม่ให้ติดลบ ให้ใส่เงื่อนไขไว้ใน filter แล้วอ่าน `Matched`:

```go
res, _ := users.ByID(id).Gte("credits", n).Inc("credits", -n)
if res.Matched == 0 {
    return c.NewError(nil, emsgs.InsufficientCredits)
}
```

<a id="bulk-import"></a>

## import ทีละมากๆ

```go
func Import(ctx core.IContext, rows []User) core.IError {
    const batch = 1000
    users := mongorepo.New[User](ctx)

    for i := 0; i < len(rows); i += batch {
        end := min(i+batch, len(rows))
        if _, err := users.CreateMany(rows[i:end]); err != nil {
            return err
        }
    }
    return nil
}
```

ถ้าจะข้ามแถวที่มีอยู่แล้ว ให้ upsert แบบ unordered ใน round trip เดียว:

```go
models := make([]mongo.WriteModel, 0, len(rows))
for _, r := range rows {
    models = append(models, mongo.NewUpdateOneModel().
        SetFilter(bson.M{"email": r.Email}).
        SetUpdate(bson.M{"$setOnInsert": r}).
        SetUpsert(true))
}
res, err := mongorepo.New[User](ctx).BulkWrite(models, false)
```

`$setOnInsert` เขียนเฉพาะตอนที่ document ถูกสร้าง รัน import ซ้ำจึงไม่ทับสิ่งที่แก้ไว้หลังจากนั้น
ส่วนแบบ unordered จะทำต่อไปแม้มีบางตัว fail

<a id="streaming-an-export"></a>

## export แบบ stream

```go
err := mongorepo.New[Order](ctx).
    Eq("tenant_id", tenantID).
    Sort("_id").
    Each(func(o Order) error {
        return cw.Write([]string{o.ID, o.Status, fmt.Sprint(o.Total)})
    })
```

`Each` ใช้ cursor และถือข้อมูลแค่ batch เดียว memory จึงไม่โตตาม collection
ถ้าใช้ `FindAll` จะโหลดขึ้นมาทั้งหมด

<a id="a-dashboard-in-one-round-trip"></a>

## dashboard ใน round trip เดียว

```go
type dashboard struct {
    ByStatus []struct {
        Status string `bson:"_id"`
        N      int64    `bson:"n"`
    } `bson:"by_status"`
    Newest []Order `bson:"newest"`
    Total  []struct {
        N int64 `bson:"n"`
    } `bson:"total"`
}

var out dashboard
err := mongorepo.Aggregate[bson.M](orders(c)).
    Facet(map[string][]bson.M{
        "by_status": {{"$group": bson.M{"_id": "$status", "n": bson.M{"$sum": 1}}}},
        "newest":    {{"$sort": bson.M{"created_at": -1}}, {"$limit": 5}},
        "total":     {{"$count": "n"}},
    }).
    Into(&out)
```

สามคำตอบ อ่านข้อมูลรอบเดียว round trip เดียว ดู [Pipelines](./mongo-repository-aggregation.md)

<a id="embedding-versus-referencing"></a>

## ฝังไว้หรืออ้างถึง

การออกแบบ model ข้อนี้เป็นตัวกำหนดว่าจะต้องใช้เนื้อหาในหน้านี้มากแค่ไหน:

| ฝังไว้ข้างใน | อ้างถึง |
|---|---|
| ลูกถูกอ่านพร้อมแม่เท่านั้น | ลูกถูก query แยกเอง |
| สองฝั่งต้องตรงกันเสมอ | ลูกมีขนาดใหญ่ หรือมีจำนวนไม่จำกัด |
| จำนวนลูกมีเพดาน | ลูกถูกใช้ร่วมกันโดยแม่หลายตัว |

การฝังทำให้เขียน document เดียวแล้วเป็น atomic ไม่ต้องใช้ transaction order ที่ฝังรายการสินค้าไว้ในตัว
จึง update ได้ตรงกันเสมอโดยโครงสร้างของมันเอง ข้อมูลเดียวกันถ้าอยู่สอง collection
ต้องใช้ [transaction](./mongo-transactions.md) และ replica set

document มีเพดานตายตัวที่ 16MB และ array ที่โตไม่จำกัดจะเจอปัญหาก่อนถึงเพดานนั้นนานมาก

<a id="indexes-at-startup"></a>

## สร้าง index ตอน start

```go
func ensureIndexes(ctx core.IContext) error {
    if err := mongorepo.New[User](ctx).EnsureIndexes(
        core.MongoIndex{Keys: []string{"email"}, Unique: true,
            Partial: bson.M{"deleted_at": nil}},
        core.MongoIndex{Keys: []string{"tenant_id", "-created_at"}},
    ); err != nil {
        return err
    }
    return mongorepo.New[Job](ctx).EnsureIndexes(
        core.MongoIndex{Keys: []string{"status", "run_at"}},
        core.MongoIndex{Keys: []string{"finished_at"}, TTL: 7 * 24 * time.Hour},
    )
}
```

ทุก query ในตัวอย่างของหน้านี้มี index รองรับ จังหวะเดียวที่เชื่อได้ว่า index จะถูกเพิ่มจริง
คือเพิ่มพร้อมกับตอนเขียน query ดู [Indexes](./mongo-indexes.md)

<a id="a-service-that-is-easy-to-test"></a>

## service ที่ test ง่าย

```go
type Orders interface {
    mongorepo.Reader[Order]
    mongorepo.Writer[Order]
}

type OrderService struct{ orders Orders }
```

fake ใช้ทดสอบ logic ส่วน Mongo จริงใช้ทดสอบ query ตั้งใจไม่มี Mongo แบบ in-memory ให้
ดู[หน้า repository](./mongo-repository.md#mocking)
