# Database (SQL)

SQL บน GORM เปิด connection แบบ pool ครั้งเดียวตอน startup แล้วเก็บไว้บน `App`
`ctx.DB()` ให้ `*gorm.DB` ที่ผูกกับ context ของ request นั้นแล้ว การยกเลิก, deadline และ trace
จึงตามไปทุก query โดยไม่มีใครต้องส่ง `ctx` ต่อกันเอง

```go
db, _ := core.NewDatabase(env)              // once, at startup
app, _ := core.NewApp(env, core.WithSQL("default", db))

// ...then, anywhere a context reaches:
user, err := repository.New[User](ctx).Where("id = ?", id).FindOne()
```

<a id="the-two-layers"></a>

## สองชั้นที่เลือกใช้ได้

| ชั้น | คืออะไร | ใช้เมื่อ |
|---|---|---|
| [Repository](./repository.md) | generic, ต่อ chain ได้, คืน `core.IError` | เกือบทุกครั้ง |
| `ctx.DB()` | `*gorm.DB` ดิบที่ผูกกับ ctx แล้ว | query นั้นเขียนด้วย repository ไม่ลงตัว |

repository ไม่ได้กั้น GORM ไว้ มันห่อแค่ query builder กับ finisher และเรียก `DB()` บน chain ไหนก็ได้
`*gorm.DB` ตัวข้างใต้กลับมา **พร้อมเงื่อนไขที่ต่อไว้จนถึงตอนนั้น** จะลงไปใช้ชั้นล่างจึงแค่เรียก method เพิ่ม
ไม่ต้องเขียนใหม่

```go
// repository
users, err := repository.New[User](ctx).Where("status = ?", "active").FindAll()

// raw, same connection, same request context
var users []User
err := ctx.DB().Where("status = ?", "active").Find(&users).Error
```

<a id="what-this-section-covers"></a>

## หน้าในหมวดนี้

| Page | |
|---|---|
| [Connections & configuration](./database-connections.md) | driver, DSN, pool, replica และ named connection |
| [Repository](./repository.md) | model, การสร้าง, copy-on-write และความหมายของ error |
| [Repository: querying](./repository-queries.md) | เงื่อนไข, join, projection, scope และ raw SQL |
| [Repository: writing](./repository-writes.md) | create, update, delete, upsert, batch และจำนวน row ที่ถูกแตะ |
| [Repository: relations](./repository-relations.md) | preload, join, association และวิธีสังเกต N+1 |
| [Transactions](./database-transactions.md) | ขอบเขต, lock, retry, isolation และ outbox |
| [Context transactions](./database-context-transactions.md) | `core.DBTransaction`: transaction ที่เดินทางไปกับ `ctx`, การเข้าร่วม, savepoint และ `AfterDBCommit` |
| [Pagination](./database-pagination.md) | `PageOptions`, `Page[T]`, การเรียงลำดับ และ keyset paging |
| [Repository: recipes](./repository-recipes.md) | ตัวอย่าง endpoint และ service แบบเต็ม |
| [Repository: testing](./repository-testing.md) | ของปลอม, sqlite, postgres, transaction และ concurrency |
| [Best practices](./database-patterns.md) | index, N+1, ขอบเขต transaction, migration, checklist |
| [Query logging](./database-logging.md) | SQL ออกไปที่ log แค่ไหน และปรับอย่างไร |
| [Schema & migrations](./migrations.md) | ทำไม framework ไม่ migrate ให้ |

## Models

model คือ struct ธรรมดาที่มี tag ของ GORM กับ method `TableName` ซึ่งเป็นทั้งหมดที่ `core.IModel` ต้องการ:

```go
type User struct {
    ID        string    `json:"id"         gorm:"column:id;primaryKey"`
    Email     string    `json:"email"      gorm:"column:email"`
    Status    string    `json:"status"     gorm:"column:status"`
    CreatedAt *time.Time `json:"created_at" gorm:"column:created_at"`
    DeletedAt gorm.DeletedAt `json:"-"     gorm:"column:deleted_at;index"`
}

func (User) TableName() string { return "users" }
```

struct นี้แค่ **อธิบาย** ตารางที่ migration สร้างไว้แล้ว ไม่ได้สร้างตารางให้ เหตุผล และอะไรเป็นเจ้าของ schema แทน
อยู่ใน [Schema & migrations](./migrations.md)

`DeletedAt` คือสิ่งที่ทำให้ `Delete()` เป็น soft delete ถ้าไม่มี field นี้ `Delete()` กับ `HardDelete()`
ทำงานเหมือนกัน

## Errors

ไม่มีอะไรในหมวดนี้คืน `error` ดิบ query คืน `core.IError` ความล้มเหลวจึงมี status และ code ติดไปจนถึงชั้น HTTP
ส่วนกรณีไม่เจอแถวก็มีชื่อเรียกชัดเจน ไม่ใช่ sentinel เฉพาะของแต่ละ driver:

```go
user, err := repository.New[User](ctx).Where("id = ?", id).FindOne()
if errors.Is(err, errmsgs.NotFound) {
    return c.NewError(err, emsgs.UserNotFound)   // a 404
}
if err != nil {
    return err                                     // already an IError
}
```

## Notes

- timestamp เป็น UTC โดย default (`NowFunc`) ค่าที่เขียนและค่าที่อ่านกลับมาจึงไม่ขึ้นกับ timezone ของ server
- pool อยู่บน `App` และ `app.Shutdown()` เป็นตัวปิด ไม่มี request ไหนเปิดหรือปิด connection เอง
- ทุก query รันบน context ของ request ถ้า client ตัดสายไป query ที่เริ่มไว้ก็ถูกยกเลิกด้วย
