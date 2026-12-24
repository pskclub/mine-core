# Transactions

transaction คือวิธีทำให้หลาย statement สำเร็จหรือล้มไปด้วยกัน `Transaction` รัน `fn` บน transaction
ที่ผูกกับ context ของ repository แล้ว commit เมื่อ function นั้นคืน `nil` และ rollback เมื่อมันคืน error หรือ panic

```go
err := repository.New[User](ctx).Transaction(func(tx *gorm.DB) error {
    users  := repository.NewWithDB[User](ctx, tx)
    orders := repository.NewWithDB[Order](ctx, tx)

    if err := users.Where("id = ?", userID).
        Update("credits", gorm.Expr("credits - ?", order.Total)); err != nil {
        return err
    }
    return orders.Create(&order)
})
if err != nil {
    return err          // already a core.IError
}
```

<a id="which-transaction-api"></a>

## เลือก API ไหน

มีสองแบบที่อยู่ร่วมกันได้ หน้านี้อธิบาย `repo.Transaction` อีกแบบอยู่ที่
[Context transactions](./database-context-transactions.md)

| | `core.DBTransaction(ctx, fn)` | `repo.Transaction(fn)` |
|---|---|---|
| `fn` ได้อะไร | `ctx` ที่ `ctx.DB()` เป็น transaction แล้ว | `tx *gorm.DB` ต้องผูกเองด้วย `NewWithDB` |
| เรียก service หรือ module อื่นข้างใน | เข้าร่วมเองเมื่อสร้างจาก `ctx` ของ closure | ต้องส่ง `tx` ลงไปทุกชั้น |
| เรียกซ้อนกัน | เข้าร่วมตัวนอก ตัวในล้มคือ rollback ทั้งก้อน (`DBSavepoint` ถ้ายอมให้ล้มได้) | ตัวในเป็น savepoint |
| งานหลัง commit (push, อีเมล, publish) | `core.AfterDBCommit` รันเฉพาะเมื่อ commit สำเร็จ | เขียนต่อหลังบรรทัด `Transaction` เอง |
| connection อื่นนอกจาก `default` | ไม่รองรับ | ได้ ผ่าน `NewWithDB(ctx, ctx.DBS("name")).Transaction(…)` |
| มีตั้งแต่ | v2.4.0 | แรกเริ่ม |

**โค้ดใหม่ให้เริ่มที่ `core.DBTransaction`** ใช้ `repo.Transaction` เมื่อทุก statement อยู่ใน function เดียว
หรือทำงานกับ connection ที่ตั้งชื่อไว้

```go
err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
    if err := repository.New[Order](ctx).Create(&order); err != nil {
        return ctx.NewError(err, err)
    }
    core.AfterDBCommit(ctx, func(ctx core.IContext) {
        ctx.PubSub().Publish("order.created", order.ID)   // ไม่ถูกเรียกถ้า rollback
    })
    return nil
})
```

<a id="inside-the-closure"></a>

## `tx` ใน closure และ error ที่คืนออกมา

`tx` ที่ส่งเข้า closure เป็น handle สะอาด — ไม่พก `Model` หรือ `Where` ของ repository
ที่เรียก `Transaction` ติดมาด้วย จึงใช้กับตารางไหนก็ได้ ทั้งผ่าน `repository.NewWithDB`
และเรียก GORM ตรงๆ (`tx.Create(&order)`)

**error ที่ closure คืนออกมาถึงผู้เรียกครบทั้ง status และ code** ถ้าเป็น `core.IError`
อยู่แล้ว (เช่น `errmsgs.BadRequest` หรือ error ของกฎธุรกิจ) จะไม่ถูกห่อเป็น `DATABASE_ERROR`
มีแต่ error ดิบจาก driver เท่านั้นที่ถูกจัดประเภทโดย layer ฐานข้อมูล:

```go
err := repo.Transaction(func(tx *gorm.DB) error {
    if !canCancel(order) {
        return core.New(400, "ORDER_NOT_CANCELLABLE", "order can no longer be cancelled")
    }
    return repository.NewWithDB[Order](ctx, tx).
        Where("id = ?", order.ID).Update("status", "cancelled")
})
// err.GetCode() == "ORDER_NOT_CANCELLABLE", status 400 — และ transaction ถูก rollback
```

> รุ่นก่อน v2.3 ห่อทุก error เป็น `DATABASE_ERROR` และ `tx` ยังพก `Model` ของ repository
> ต้นทางอยู่ — workaround ที่เก็บ error ไว้ในตัวแปรนอก closure ไม่จำเป็นอีกต่อไป

<a id="the-rule-that-causes-every-bug"></a>

## กฎข้อเดียวที่เป็นต้นเหตุของทุกบั๊ก

**ข้างในต้องใช้ `tx`** repository ตัวที่ใช้เปิด transaction *ไม่ได้* อยู่ใน transaction นั้นด้วย
อะไรที่เขียนผ่านตัวนั้นจะ commit ทันที และยังอยู่แม้ transaction จะ rollback:

```go
err := users.Transaction(func(tx *gorm.DB) error {
    repository.NewWithDB[Order](ctx, tx).Create(&order)   // ✅ in the transaction
    repository.New[Audit](ctx).Create(&entry)             // ❌ committed regardless
    return errors.New("boom")                             // order rolls back, entry does not
})
```

`ctx.DB()` และ repository ทุกตัวที่สร้างด้วย `New` ใน closure ก็เหมือนกัน
ถ้าไม่ได้รับ `tx` ก็ไม่ได้เป็นส่วนหนึ่งของ transaction

สองบรรทัดนี้ไม่มี error ไม่มี warning และไม่มีอะไรใน log ที่บอกความต่าง ทางป้องกันที่เชื่อได้มีแค่ทำให้เป็นนิสัย:
**ผูก repository ทุกตัวไว้บนสุดของ closure แล้วห้ามเรียก `New` หลังจากจุดนั้น**

```go
err := repo.Transaction(func(tx *gorm.DB) error {
    users  := repository.NewWithDB[User](ctx, tx)
    orders := repository.NewWithDB[Order](ctx, tx)
    audit  := repository.NewWithDB[Audit](ctx, tx)
    // from here on there is nothing non-transactional in scope
    ...
})
```

<a id="passing-the-transaction-down"></a>

### ส่ง transaction ต่อให้ method อื่น

service method ที่ถูกเรียกจากใน transaction ต้องได้รับ transaction นั้นด้วย ให้รับ `*gorm.DB` เป็น argument
แทนที่จะไปหยิบ `ctx.DB()` เอง:

```go
// ✅ works inside and outside a transaction
func chargeCredits(ctx core.IContext, tx *gorm.DB, userID string, n int64) core.IError {
    return repository.NewWithDB[User](ctx, tx).
        Where("id = ? AND credits >= ?", userID, n).
        Update("credits", gorm.Expr("credits - ?", n))
}

// caller inside a transaction
repo.Transaction(func(tx *gorm.DB) error { return chargeCredits(ctx, tx, id, 10) })

// caller outside one
chargeCredits(ctx, ctx.DB(), id, 10)
```

ถ้า handle ที่ส่งมาเป็น `nil` `NewWithDB` จะกลับไปใช้ `ctx.DB()` ให้ `nil` จึงแปลว่า "ไม่มี transaction" ได้
แต่ส่ง `ctx.DB()` ไปตรงๆ อ่านง่ายกว่า และเห็นเจตนาตั้งแต่จุดที่เรียก

<a id="what-belongs-inside"></a>

## อะไรควรอยู่ข้างใน

เฉพาะ statement ที่ต้องสำเร็จหรือล้มไปด้วยกัน นอกนั้นอยู่ข้างนอกดีกว่า
เพราะ transaction ถือ lock และถือ connection จาก pool ไว้ตลอดเวลาที่มันรัน

| อย่าเอาไว้ข้างใน | เพราะ |
|---|---|
| เรียก HTTP ไป service อื่น | การเรียกนั้น rollback ไม่ได้ และ latency ของมันกลายเป็นเวลาที่ถือ lock |
| อัปโหลดขึ้น S3 | เหมือนกัน และเมื่อ transaction rollback object ก็ยังค้างอยู่ |
| publish ไป pub/sub หรือ queue | subscriber อาจได้รับ event ของ transaction ที่ rollback ในภายหลัง |
| คำนวณนานๆ | ถือ connection ไว้ตลอดเวลานั้น |
| รอผู้ใช้ | ห้ามเด็ดขาด |

แบบที่ใช้กันทั่วไป: ทำงานภายนอกให้เสร็จก่อนถ้างานนั้น idempotent
หรือเขียนแถวไว้ใน transaction แล้วให้สิ่งที่ทำงานหลัง commit มาจัดการต่อ

```go
if err := repo.Transaction(func(tx *gorm.DB) error {
    return repository.NewWithDB[Order](ctx, tx).Create(&order)
}); err != nil {
    return err
}
// after the commit — a subscriber that sees this can rely on the row existing
ctx.PubSub().Publish("order.created", order.ID)
```

<a id="the-outbox-when-the-publish-must-not-be-lost"></a>

### outbox: เมื่อ message ห้ามหาย

publish หลัง commit ก็ยังทำ message หายได้ ถ้า process ตายตรงช่วงระหว่างนั้น
เมื่อเรื่องนี้สำคัญ ให้เขียนสิ่งที่ตั้งใจจะส่งไว้ **ใน** transaction แล้วส่งจริงจาก [job](./jobs.md):

```go
err := repo.Transaction(func(tx *gorm.DB) error {
    if err := repository.NewWithDB[Order](ctx, tx).Create(&order); err != nil {
        return err
    }
    return repository.NewWithDB[Outbox](ctx, tx).Create(&Outbox{
        Topic:   "order.created",
        Payload: mustJSON(order),
    })
})
```

```go
// a job, every few seconds
rows, _ := repository.New[Outbox](ctx).Where("sent_at IS NULL").Limit(100).FindAll()
for _, row := range rows {
    if err := ctx.PubSub().Publish(row.Topic, row.Payload); err != nil {
        continue
    }
    repository.New[Outbox](ctx).Where("id = ?", row.ID).Update("sent_at", time.Now())
}
```

แถวข้อมูลกับความตั้งใจจะ publish commit ไปพร้อมกัน จึงไม่มีทางมีอย่างหนึ่งโดยไม่มีอีกอย่าง
การส่งกลายเป็นแบบ at-least-once ซึ่ง consumer ควรเขียนให้รองรับอยู่แล้ว

<a id="two-shapes-for-one-transaction"></a>

## เขียน transaction ได้สองแบบ

**Closure** คือแบบ default commit และ rollback ให้อัตโนมัติ และไม่มีเส้นทางไหนทิ้ง transaction ค้างไว้ได้:

```go
err := repo.Transaction(func(tx *gorm.DB) error { ... })
```

**Manual** ใช้เมื่อจุดที่ commit ไม่ใช่ตอนจบ function เช่น import หลายขั้น, rollback แบบมีเงื่อนไข
หรือ transaction ที่ขอบเขตตัดสินกันตอน runtime

```go
tx := ctx.DB().Begin()
if tx.Error != nil {
    return ctx.NewError(tx.Error, errmsgs.DBError)
}
defer tx.Rollback()          // no-op after a successful commit

repo := repository.NewWithDB[User](ctx, tx)
if err := repo.Create(&u); err != nil {
    return err               // the deferred rollback runs
}

if err := tx.Commit().Error; err != nil {
    return ctx.NewError(err, errmsgs.DBError)
}
```

บรรทัดที่ควรลอกไปใช้คือ `defer tx.Rollback()` ทันทีหลัง `Begin` ไม่ว่า function จะออกทางไหน รวมถึง panic
ก็ไม่ทิ้ง transaction ค้างไว้ และการ rollback transaction ที่ commit ไปแล้วไม่มีผลเสียอะไร

<a id="nesting-and-savepoints"></a>

## Transaction ซ้อนและ savepoint

GORM ทำ `Transaction` ที่ซ้อนอยู่ข้างในเป็น **savepoint** ถ้าข้างในล้มจึง rollback แค่ block ข้างใน:

```go
err := users.Transaction(func(tx *gorm.DB) error {
    txUsers := repository.NewWithDB[User](ctx, tx)
    if err := txUsers.Create(&u); err != nil {
        return err
    }

    // the audit entry is best-effort: its failure must not lose the user
    if err := txUsers.Transaction(func(tx2 *gorm.DB) error {
        return repository.NewWithDB[Audit](ctx, tx2).Create(&entry)
    }); err != nil {
        ctx.Log().Warn("audit failed", "err", err)
    }
    return nil
})
```

ถ้าอยากตั้งชื่อจุดที่จะย้อนกลับไปได้ ให้สร้าง savepoint เอง:

```go
tx := ctx.DB().Begin()
defer tx.Rollback()

tx.SavePoint("before_import")
if err := importRows(ctx, tx, rows); err != nil {
    tx.RollbackTo("before_import")     // keep everything before it
}
tx.Commit()
```

บางครั้งสองแบบนี้ก็เหมาะพอดี แต่ส่วนใหญ่เป็นสัญญาณว่าวางขอบเขตไว้ผิดที่
ถ้าเลือกได้ให้ใช้ transaction เดียวที่ขอบเขตชัดเจน

<a id="disabling-the-implicit-transaction"></a>

## ปิด transaction ที่ GORM ครอบให้

โดย default GORM ครอบ **การเขียนทุกครั้ง** ด้วย transaction ของมันเอง
ถ้า bulk insert แถวเล็กๆ จำนวนมาก overhead ตรงนี้เห็นผลจนวัดได้:

```go
db, _ := core.NewDatabase(env)
db = db.Session(&gorm.Session{SkipDefaultTransaction: true})
```

มีผลตามมาสองข้อที่ควรรู้ก่อนปิด ข้อแรก `Create` ที่มีหลาย statement (parent พร้อม children)
จะไม่ atomic ด้วยตัวเองอีกต่อไป ต้องครอบ transaction เอง ข้อสอง ในเทส transaction ที่ GORM ครอบให้
อาจบังไม่ให้เห็นว่าเราลืมเปิดของเราเอง `coretest.WithoutDefaultTransaction()` มีไว้เพื่อเรื่องนี้โดยตรง
เทสจะได้แยกออกว่าอันไหนคือ `Transaction` ของเรา อันไหนของ GORM

## Locking

ถ้าสอง request อ่านแถวเดียวกัน ตัดสินใจ แล้วเขียนกลับ ผลการตัดสินใจของฝั่งหนึ่งจะหายไป
`SELECT … FOR UPDATE` ทำให้ request ที่สองต้องรอ:

```go
err := repo.Transaction(func(tx *gorm.DB) error {
    var account Account
    if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
        First(&account, "id = ?", id).Error; err != nil {
        return err
    }
    if account.Balance < amount {
        return emsgs.InsufficientFunds
    }
    return tx.Model(&account).Update("balance", account.Balance-amount).Error
})
```

lock เกิดและหายไปพร้อม transaction วิธีนี้จึงใช้ได้เฉพาะใน transaction เท่านั้น

| Clause | ผล |
|---|---|
| `clause.Locking{Strength: "UPDATE"}` | คนอื่นต้องรอแถวนี้ |
| `clause.Locking{Strength: "SHARE"}` | คนอื่นอ่านได้ แต่เขียนไม่ได้ |
| `clause.Locking{Strength: "UPDATE", Options: "NOWAIT"}` | ล้มทันทีแทนที่จะรอ |
| `clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}` | ข้ามแถวที่ติด lock อยู่ เป็น pattern ของการหยิบงานจาก queue |

`SKIP LOCKED` คือวิธีให้หลาย worker ดึงงานจากตารางเดียวกันโดยไม่ชนกัน:

```go
var jobs []Job
err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
    Where("status = ?", "queued").
    Order("created_at").
    Limit(10).
    Find(&jobs).Error
```

<a id="two-cheaper-alternatives-first"></a>

### ลองสองทางที่ถูกกว่านี้ก่อน

- **คำนวณแบบ atomic** — `Update("credits", gorm.Expr("credits - ?", n))` คู่กับ `WHERE credits >= ?`
  แล้วดูจำนวน row จาก `Affected()` ไม่ต้องอ่านก่อน ไม่ต้อง lock ไม่ต้องมี transaction ดู
  [Check-then-act](./repository-recipes.md#check-then-act-without-the-race)
- **distributed lock** — [`core.WithLock`](./cache-locks.md) ใช้เมื่อสิ่งที่ต้องให้ทำทีละคนไม่ใช่แถว
  เช่น API ภายนอก, ไฟล์ หรือ job ทั้งตัว

### Deadlocks

transaction สองตัวที่ lock แถวชุดเดียวกัน **คนละลำดับ** จะ deadlock แล้ว database จะ kill ทิ้งหนึ่งตัว
ทางแก้ไม่ใช่ retry แต่คือ lock ตามลำดับเดียวกันเสมอ:

```go
// ✅ always lock the lower id first, whichever direction the transfer goes
first, second := from, to
if first > second {
    first, second = second, first
}
```

## Retrying

serialization failure และ deadlock เป็นปัญหา *ชั่วคราว* รัน transaction เดิมซ้ำอีกครั้งมักจะผ่าน
ให้ retry เฉพาะสองอย่างนี้ เฉพาะเมื่องานนั้นทำซ้ำได้อย่างปลอดภัย และต้องจำกัดจำนวนครั้ง:

```go
func withRetry(ctx core.IContext, attempts int, fn func(tx *gorm.DB) error) core.IError {
    var err core.IError
    for i := 0; i < attempts; i++ {
        err = repository.New[Account](ctx).Transaction(fn)
        if err == nil || !isSerializationFailure(err) {
            return err
        }
        time.Sleep(time.Duration(1<<i) * 10 * time.Millisecond)   // backoff
    }
    return err
}

func isSerializationFailure(err error) bool {
    var pgErr *pgconn.PgError
    if errors.As(err, &pgErr) {
        return pgErr.Code == "40001" || pgErr.Code == "40P01"   // serialization / deadlock
    }
    return false
}
```

retry ความล้มเหลว *ทางธุรกิจ* เช่น เงินไม่พอหรือ key ซ้ำ ก็แค่ทำผิดเรื่องเดิมอีกรอบแบบช้าลง
ให้เช็กจาก error code

<a id="isolation-levels"></a>

## ระดับ isolation

default คือค่าที่ postgres และ mysql ให้มา (`READ COMMITTED` และ `REPEATABLE READ` ตามลำดับ)
และเหมาะกับงานเกือบทั้งหมด ถ้า transaction ต้องเห็น snapshot เดียวกันตลอดการอ่านหลายครั้ง:

```go
tx := ctx.DB().Begin(&sql.TxOptions{Isolation: sql.LevelSerializable})
defer tx.Rollback()
// ... use repository.NewWithDB[T](ctx, tx) ...
tx.Commit()
```

Serializable ยอมเสีย throughput เพื่อแลกกับความถูกต้อง และทำให้ serialization failure เป็นเรื่อง *ปกติที่ต้องเจอ*
ให้ใช้คู่กับ retry ข้างบน ไม่อย่างนั้นก็อย่าใช้

transaction แบบ read-only ช่วยให้ database ข้ามงานบางส่วนได้ และบอกเจตนาชัดเจน:

```go
tx := ctx.DB().Begin(&sql.TxOptions{ReadOnly: true})
defer tx.Rollback()
```

<a id="timeouts-and-cancellation"></a>

## Timeout และการยกเลิก

transaction ที่เริ่มจาก context ของ request จะถูกยกเลิกเมื่อ client ตัดสาย แล้ว driver จะ rollback ให้
ปกติแบบนี้ถูกแล้ว แต่ถ้าไม่ใช่ เช่น import ที่ต้องทำให้จบ ให้ผูก context ตัวอื่น *ก่อน* เริ่ม:

```go
bg, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
defer cancel()

err := repo.WithContext(bg).Transaction(func(tx *gorm.DB) error { ... })
```

แต่ก็ยังต้องใส่ deadline ให้มัน transaction ที่ไม่มี deadline เมื่อไปติดรอ lock จะถือ connection ไว้
จนกว่าจะมีอะไรอย่างอื่นมาเจอ และใน postgres transaction ที่ค้างเฉยๆ ยังทำให้ vacuum เดินต่อไม่ได้ด้วย

จำกัดเวลาที่ฝั่ง server ด้วย เพื่อไม่ให้มันอยู่นานเกินจำเป็นแม้ client จะหายไปแล้ว:

```go
tx.Exec("SET LOCAL lock_timeout = '3s'")
tx.Exec("SET LOCAL idle_in_transaction_session_timeout = '30s'")
```

<a id="pool-exhaustion"></a>

## Connection ใน pool หมด

transaction ถือ connection ไว้ตลอดอายุของมัน ถ้ามี transaction รันพร้อมกันครบ `MaxOpenConns`
query อื่นทั้งหมดใน process ต้องรอ รวมถึง query ที่ transaction เหล่านั้นกำลังจะยิงเองด้วย

อาการดูเหมือน database ช้า แต่จริงๆ คือไม่มี connection เหลือใน pool มีกฎสองข้อที่กันเรื่องนี้ได้:
**ให้ transaction สั้นเข้าไว้** และ **อย่าเปิด transaction แล้วไปรอสิ่งที่ต้องใช้ pool**
(เช่น errgroup ที่รันหลาย query หรือ channel ที่รอ handler อื่นส่งของมาให้)

## Testing

assert ทั้งสองทาง คือ commit แล้วเขียนครบทุกอย่าง และ rollback แล้วไม่มีอะไรถูกเขียนเลย
ทางที่สองคือตัวจับการเขียนที่ใช้ `ctx.DB()` แทน `tx` และจะเห็นก็ต่อเมื่อ assert ตาราง *อื่น* ด้วย

`coretest.WithoutDefaultTransaction()` ปิด transaction ที่ GORM ครอบให้ เทสจึงวัด transaction ของเราจริงๆ
ส่วนพฤติกรรมของ lock ต้องเทสกับ postgres เพราะ sqlite ให้เขียนได้ทีละตัวอยู่แล้ว
เทสของ `FOR UPDATE` จึงผ่านบน sqlite ไม่ว่าจะได้ lock จริงหรือไม่

ดู [Testing repository code → การเทส transaction](./repository-testing.md#testing-a-transaction)

## MongoDB

transaction ของ Mongo หน้าตาเหมือนกัน แต่มีข้อกำหนดเพิ่มหนึ่งข้อคือต้องเป็น replica set
ดู [Mongo transactions](./mongo-transactions.md)
