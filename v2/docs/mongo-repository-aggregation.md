# Repository: pipelines

`mongorepo.Aggregate[T](repo)` คือ builder ของ pipeline แบบมี type โดย `T` คือแถวที่ได้ออกมา
chain ของ repository กลายเป็น `$match` ตัวนำ และทุก stage คืน pipeline ใหม่
จึงแตกแขนงจาก pipeline ตั้งต้นได้

```go
type revenue struct {
    Status string  `bson:"_id"`
    Total  float64 `bson:"total"`
    Count  int64     `bson:"count"`
}

rows, err := mongorepo.Aggregate[revenue](users.Eq("status", "active")).
    Group("$status", bson.M{
        "total": bson.M{"$sum": "$amount"},
        "count": bson.M{"$sum": 1},
    }).
    Sort("-total").
    All()
```

การที่ chain กลายเป็น `$match` ให้ผลสองอย่าง: เงื่อนไขเขียนครั้งเดียวแล้วใช้ซ้ำได้ และ filter เป็น stage
**แรก** ซึ่งเป็นตำแหน่งเดียวที่มันใช้ index ได้

## Stages

| Builder | Stage |
|---|---|
| `Match` `Group` `Project` `AddFields` `Set` `Unset` | พื้นฐาน |
| `Sort` `Limit` `Skip` `Sample` `CountAs` | เรียงลำดับและตัดช่วง |
| `Lookup` / `LookupOne` | `$lookup`; `LookupOne` unwind join แบบ belongs-to ให้ด้วย |
| `GraphLookup` | join แบบ recursive เช่น tree หรือ chain |
| `Unwind` | หนึ่งแถวต่อหนึ่ง element ของ array |
| `Facet` | หลาย sub-pipeline ในรอบเดียว |
| `Bucket` `BucketAuto` `SortByCount` | histogram และการนับจำนวน |
| `ReplaceRoot` `UnionWith` | เปลี่ยนรูปและต่อท้าย |
| `Out` `Merge` | เขียนผลลัพธ์ลง collection |
| `Stage` / `StagesOf` | อย่างอื่นทั้งหมด แบบดิบ |

`Stage` รับ `bson.M` ดิบๆ `$setWindowFields`, `$densify` หรือ `$search` ของ Atlas
จึงเรียกเพิ่มอีกแค่ครั้งเดียวก็ใช้ได้ ไม่มี stage ไหนที่ใช้ไม่ได้

```go
p := mongorepo.Aggregate[row](orders.Gte("created_at", since)).
    Stage(bson.M{"$setWindowFields": bson.M{
        "partitionBy": "$user_id",
        "sortBy":      bson.M{"created_at": 1},
        "output":      bson.M{"running": bson.M{"$sum": "$amount", "window": …}},
    }})
```

## Joins

```go
rows, err := mongorepo.Aggregate[revenue](users.Eq("status", "active")).
    Lookup(mongorepo.Lookup{
        From: "orders",
        Let:  bson.M{"uid": "$_id"},
        Pipeline: []bson.M{{"$match": bson.M{"$expr": bson.M{"$and": []bson.M{
            {"$eq": []any{"$user_id", "$$uid"}},
            {"$eq": []any{"$status", "paid"}},
        }}}}},
        As: "orders",
    }).
    AddFields(bson.M{"revenue": bson.M{"$sum": "$orders.total"}}).
    Group("$status", bson.M{
        "total": bson.M{"$sum": "$revenue"},
        "count": bson.M{"$sum": 1},
    }).
    Sort("-total").
    AllowDiskUse().
    All()
```

แบบ correlated (`Let` + `Pipeline`) กรองฝั่งที่ถูก join บน server ส่วนแบบง่าย
(`LocalField`/`ForeignField`) อ่าน document ที่เกี่ยวข้องทุกตัวแล้วทิ้งไปเกือบหมด
ใช้กับ belongs-to ได้สบาย แต่เปลืองเมื่อเป็น has-many

`LookupOne` คือกรณี belongs-to มัน join แล้ว unwind ให้ ผลลัพธ์จึงเป็น document ตัวเดียว
ไม่ใช่ array ที่มี element เดียว

## Unwinding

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

argument ที่สองของ `Unwind` คือให้เก็บ document ที่ array ว่างหรือไม่มีไว้ ส่ง `false`
เมื่ออยากได้เฉพาะแถวที่มี element และส่ง `true` เมื่อการทิ้งมันไปจะทำให้ผลลัพธ์นับขาด
(รายงาน "จำนวน order ต่อ user" ที่ตัด user ซึ่งไม่มี order ออกไปเงียบๆ คือรายงานที่โกหก)

## Finishers

```go
rows, err := p.All()               // []T
row, err  := p.One()               // *T, appends $limit 1
err        = p.Each(fn)            // streams, never holds the result
err        = p.Into(&anything)     // decode a shape that is not T ($facet rows)
n, err    := p.Count()             // $count, without decoding
page, err := p.Page(opts)          // *core.Page[T] — list + total in one pass
```

ตัวที่ควรรู้จักคือ `Page` มันรันทั้ง list และยอดรวมใน `$facet` ตัวเดียว aggregation ที่แบ่งหน้า
จึงใช้แค่ round trip เดียว แทนที่จะเป็นสอง pipeline ที่อาจให้คำตอบไม่ตรงกัน

ข้อนี้จริงสำหรับหน้าขนาดปกติ `$facet` คืนทุกอย่างที่ได้มาใน document เดียว และ document มีเพดาน
16MB หน้าที่เกิน 100 แถว ซึ่ง `PageLimitMax` ยอมให้ขอได้ จึงดึงโดยแยก `$count` ออกมาต่างหาก
กลายเป็นสอง round trip และยอดรวมอ่านจาก collection ที่อาจเปลี่ยนไปแล้วระหว่างนั้น
ไม่มีอะไรต้องตั้งค่า แค่พอถึงขนาดนั้นมันจะไม่จบในรอบเดียวอีก

```go
page, err := mongorepo.Aggregate[revenue](orders.Gte("created_at", since)).
    Group("$user_id", bson.M{"total": bson.M{"$sum": "$amount"}}).
    Sort("-total").
    Page(c.GetPageOptions())
```

`Each` stream ด้วย cursor ใช้ตอน export ส่วน `All` โหลดทุกอย่างขึ้นมาทั้งหมด

## Facets

หลายคำตอบจากการอ่านข้อมูลรอบเดียว:

```go
type dashboard struct {
    ByStatus []struct {
        Status string `bson:"_id"`
        N      int64    `bson:"n"`
    } `bson:"by_status"`
    Newest []User `bson:"newest"`
}

var out dashboard
err := mongorepo.Aggregate[bson.M](users.Eq("tenant_id", id)).
    Facet(map[string][]bson.M{
        "by_status": {{"$group": bson.M{"_id": "$status", "n": bson.M{"$sum": 1}}}},
        "newest":    {{"$sort": bson.M{"joined": -1}}, {"$limit": 5}},
    }).
    Into(&out)
```

`$facet` ต้องใช้คู่กับ `Into` เพราะ type ของแถวใน pipeline ไม่ตรงกับผลลัพธ์อีกแล้ว
`$facet` ให้ document ออกมาตัวเดียวเสมอ โดยข้างในมีหลาย array

## Options

```go
p.AllowDiskUse()
p.Comment("monthly-revenue")
p.Options(core.MongoAggregateOptions{MaxTime: 30 * time.Second, BatchSize: 500})
```

`$group` หรือ `$sort` บน collection ใหญ่ต้องใช้ `AllowDiskUse()` ถ้าไม่ใส่ Mongo จะ fail ที่ 100MB
ด้วย "Sort exceeded memory limit" และจะเกิดแน่นอนในครั้งแรกที่ข้อมูลบน production โตเกิน fixture

`Comment` จะโผล่ใน `db.currentOp()` คนที่ต้องตัดสินใจว่าจะ kill pipeline ที่รันนานหรือไม่
ใช้ตัวนี้ดูว่ามันคือ pipeline ไหน

<a id="materialising-a-result"></a>

## เก็บผลลัพธ์ลง collection

```go
mongorepo.Aggregate[bson.M](events.Gte("at", since)).
    Group("$day", bson.M{"n": bson.M{"$sum": 1}}).
    Merge("daily_events", []string{"_id"}, "replace", "insert").
    All()
```

`Out(collection)` แทนที่ collection ทั้งก้อน ส่วน `Merge(into, on, whenMatched,
whenNotMatched)` แก้ในที่เดิม โดย `on` ระบุ field ที่ใช้ชี้ว่าเป็น document เดิมตัวไหน
และสองตัวหลังบอกว่าจะทำอะไรเมื่อเจอ (`replace`, `merge`, `keepExisting`, `fail`)
และเมื่อไม่เจอ (`insert`, `discard`, `fail`) ทั้งสองคำสั่งต้องเป็น stage สุดท้าย
[job](./jobs.md) ที่รันทุกคืนเพื่อ refresh collection สรุปยอด มักจะถูกกว่า และคาดเดาได้มากกว่าเยอะ
เมื่อเทียบกับ dashboard ที่ aggregate event ดิบใหม่ทุกครั้งที่เปิด
