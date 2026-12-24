# Aggregation

aggregation คือลำดับของ stage แต่ละตัวแปลงสาย document ที่ stage ก่อนหน้าส่งออกมา
`Aggregate` รัน pipeline แล้ว decode ผลลัพธ์ให้ ส่วน `AggregateCursor` stream ผลลัพธ์ออกมา

```go
var totals []struct {
    Status string `bson:"_id"`
    Total  int64    `bson:"total"`
}

err := ctx.DBMongo().Aggregate(&totals, "users", []bson.M{
    {"$match": bson.M{"status": bson.M{"$ne": "deleted"}}},
    {"$group": bson.M{"_id": "$status", "total": bson.M{"$sum": "$age"}}},
    {"$sort":  bson.M{"total": -1}},
})
```

> ถ้าอยากได้ builder **แบบมี type** ของเรื่องเดียวกันนี้
> (`mongorepo.Aggregate[Row](repo).Lookup(...).Group(...).All()`) ดูที่
> [Repository: pipelines](./mongo-repository-aggregation.md) หน้านี้คือชั้นที่อยู่ข้างใต้
> และเป็นตัวที่ควรใช้เมื่อ pipeline ไม่ได้ผูกกับ type ของ document

## Decoding

`_id` ของ `$group` คือ key ที่ใช้จัดกลุ่ม struct ผลลัพธ์จึงติด tag เป็น `bson:"_id"`:

```go
type revenueRow struct {
    Month string  `bson:"_id"`
    Total float64 `bson:"total"`
    Count int64     `bson:"count"`
}

var rows []revenueRow
err := m.Aggregate(&rows, "orders", []bson.M{
    {"$match": bson.M{"status": "paid", "created_at": bson.M{"$gte": since}}},
    {"$group": bson.M{
        "_id":   bson.M{"$dateToString": bson.M{"format": "%Y-%m", "date": "$created_at"}},
        "total": bson.M{"$sum": "$amount"},
        "count": bson.M{"$sum": 1},
    }},
    {"$sort": bson.M{"_id": 1}},
})
```

field ที่ไม่มี tag `bson` ตรงกันจะ decode ได้ zero value โดยไม่มีอะไรบอก
ถ้าผลลัพธ์กลับมาดูว่างๆ ให้ตรวจ tag เป็นอย่างแรก

<a id="order-matters"></a>

## ลำดับมีผล

`$match` ต้องมาก่อนเสมอ pipeline ที่กรองหลัง `$group` ได้อ่านและจัดกลุ่มทุกอย่างที่กำลังจะทิ้งไปหมดแล้ว
และ `$match` ที่อยู่หน้าสุดคือ stage เดียวที่ใช้ index ได้

```go
// ✅ the index on status does the work
{"$match": bson.M{"status": "paid"}}, {"$group": ...}

// ❌ every document is grouped, then most of the result is discarded
{"$group": ...}, {"$match": bson.M{"_id": "paid"}}
```

`$project` กับ `$limit` ก็เหมือนกัน เลื่อนมาไว้ต้นๆ ให้มากที่สุดเท่าที่ logic ยอม

## Joins

`$lookup` อ่าน document จากอีก collection มาใส่ใน field ที่เป็น array:

```go
type userWithOrders struct {
    ID     string  `bson:"_id"`
    Email  string  `bson:"email"`
    Orders []Order `bson:"orders"`
}

var rows []userWithOrders
err := m.Aggregate(&rows, "users", []bson.M{
    {"$match": bson.M{"status": "active"}},
    {"$lookup": bson.M{
        "from":         "orders",
        "localField":   "_id",
        "foreignField": "user_id",
        "as":           "orders",
    }},
    {"$limit": 100},
})
```

แบบ correlated รับ sub-pipeline ได้ ฝั่งที่ถูก join จึงถูกกรองก่อน ไม่ใช่อ่านมาทั้งหมด:

```go
{"$lookup": bson.M{
    "from": "orders",
    "let":  bson.M{"uid": "$_id"},
    "pipeline": []bson.M{
        {"$match": bson.M{"$expr": bson.M{"$and": []bson.M{
            {"$eq": []any{"$user_id", "$$uid"}},
            {"$eq": []any{"$status", "paid"}},
        }}}},
        {"$project": bson.M{"amount": 1}},
    },
    "as": "orders",
}}
```

`$lookup` คือ join ที่ Mongo รันหนึ่งครั้งต่อ document ขาเข้าหนึ่งตัว มันไม่มี join optimiser
ฝั่ง foreign field จึงควรมี index และ document ขาเข้าควรมีน้อย พูดอีกแบบคือ `$match` ก่อน

<a id="unwinding-arrays"></a>

## แตก array เป็นแถว

`$unwind` เปลี่ยน document หนึ่งตัวที่มี array ขนาด *N* element ให้เป็น document *N* ตัว
ใช้เมื่อต้องการนับ จัดกลุ่ม หรือเรียงตามของที่อยู่ข้างใน array:

```go
type skuRow struct {
    SKU   string `bson:"_id"`
    Total int64    `bson:"total"`
}

var rows []skuRow
err := m.Aggregate(&rows, "orders", []bson.M{
    {"$match": bson.M{"status": "paid"}},
    {"$unwind": "$items"},
    {"$group": bson.M{"_id": "$items.sku", "total": bson.M{"$sum": "$items.qty"}}},
    {"$sort": bson.M{"total": -1}},
    {"$limit": 20},
})
```

document ที่ array ว่างหรือไม่มี จะ**หายไป**ตอน `$unwind` ถ้าการทิ้งมันทำให้ผลลัพธ์นับขาด ให้เก็บไว้:

```go
{"$unwind": bson.M{"path": "$items", "preserveNullAndEmptyArrays": true}}
```

<a id="several-results-in-one-pass"></a>

## หลายผลลัพธ์ในรอบเดียว

`$facet` รันหลาย sub-pipeline บน input ชุดเดียวกัน จึงได้ทั้ง list และยอดรวมกลับมาจาก query เดียว:

```go
var out []struct {
    Rows  []User `bson:"rows"`
    Total []struct {
        N int64 `bson:"n"`
    } `bson:"total"`
}

err := m.Aggregate(&out, "users", []bson.M{
    {"$match": filter},
    {"$facet": bson.M{
        "rows":  []bson.M{{"$sort": bson.M{"created_at": -1}}, {"$skip": 0}, {"$limit": 20}},
        "total": []bson.M{{"$count": "n"}},
    }},
})
```

`$facet` ให้ document ออกมาตัวเดียวเสมอ ผลลัพธ์จึง decode ลง slice ที่มี element เดียว
โดยข้างในเป็น array หลายตัว รวมถึง `total` ซึ่งเป็น array ว่างเมื่อไม่มีอะไรตรงเงื่อนไข

## Options

```go
err := m.Aggregate(&rows, "events", pipeline, core.MongoAggregateOptions{
    AllowDiskUse: true,                  // $group/$sort past the 100MB limit
    MaxTime:      30 * time.Second,      // killed on the server
    Comment:      "monthly-revenue",     // findable in currentOp / the profiler
    Hint:         "status_1_created_at_1",
    BatchSize:    500,
    Let:          bson.M{"since": since},   // read as "$$since"
})
```

รายงานบน collection ใหญ่ต้องใช้ `AllowDiskUse` ถ้าไม่ใส่ `$group` หรือ `$sort` จะ fail ที่ 100MB ด้วย
"Sort exceeded memory limit" และจะเกิดแน่นอนในครั้งแรกที่ข้อมูลบน production โตเกิน fixture ใน test

`Comment` ควรตั้งให้ทุกอย่างที่รันนาน เพราะเป็นตัวที่บอกใน `db.currentOp()` ว่า pipeline นี้คือตัวไหน
ตอนที่มีคนต้องตัดสินใจว่าจะ kill มันหรือเปล่า

<a id="streaming-a-large-pipeline"></a>

## stream ผลของ pipeline ใหญ่

```go
cur, err := m.AggregateCursor("events", pipeline,
    core.MongoAggregateOptions{AllowDiskUse: true, BatchSize: 1000})
if err != nil {
    return err
}
defer cur.Close(m.Context())

for cur.Next(m.Context()) {
    var row eventRow
    if err := cur.Decode(&row); err != nil {
        return ctx.NewError(err, errmsgs.DBError)
    }
    if err := write(row); err != nil {
        return err
    }
}
if err := cur.Err(); err != nil {
    return ctx.NewError(err, errmsgs.DBError)
}
return nil
```

export ที่ decode ลง slice ก่อน จะมีรายงานทั้งฉบับอยู่ใน memory สองชุด แบบ cursor ถือแค่ batch เดียว

<a id="writing-the-result-somewhere"></a>

## เขียนผลลัพธ์ลง collection

`$merge` และ `$out` ปิดท้าย pipeline ด้วยการเขียนลง collection ได้เป็น materialised view
ที่มี [job](./jobs.md) refresh ให้ทุกคืน:

```go
{"$merge": bson.M{"into": "daily_revenue", "whenMatched": "replace"}}
```

`$out` แทนที่ collection ปลายทางทั้งก้อน ส่วน `$merge` แก้ในที่เดิม
ทั้งคู่ต้องเป็น stage **สุดท้าย**

<a id="when-not-to-aggregate"></a>

## เมื่อไหร่ไม่ควรใช้ aggregation

pipeline ที่สุดท้ายทำงานเท่ากับ query ธรรมดา จะช้ากว่า query และอ่านยากกว่ามาก ให้ใช้ aggregation
เมื่อต้องจัดกลุ่ม, join หรืออยากได้รูปที่ document ไม่มี ถ้าแค่ "หา document พวกนี้ เรียงลำดับด้วย"
ให้ใช้ [`Find`](./mongo-queries.md) หรือ [repository](./mongo-repository-queries.md)
