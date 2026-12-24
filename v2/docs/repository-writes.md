# Writing

สร้าง แก้ และลบข้อมูลด้วย repository ที่ต่อ chain ได้ตัวเดิม การเขียนมีผลเฉพาะกับ row
ที่ตรงเงื่อนไขใน chain เท่านั้น `Update`, `Updates` และ `Delete` ที่**ไม่มี `Where` เลย**ถูก GORM ปฏิเสธ
(`gorm.ErrMissingWhereClause` กลายเป็น 500 `DATABASE_ERROR`) สิ่งที่ยังต้องระวังเองคือ `Where`
ที่กว้างกว่าที่ตั้งใจ เพราะมันรันผ่านโดยไม่มีอะไรเตือน

## Creating

```go
users := repository.New[User](ctx)

u := User{Email: "ann@example.com", Name: "Ann", Status: "active"}
if err := users.Create(&u); err != nil {
    return err
}
u.ID          // filled in by the driver — pass a pointer, that is why
u.CreatedAt   // set by GORM
```

ถ้าต้องสร้างหลาย row พร้อมกัน ให้แบ่งเป็นก้อน จะได้ไม่มี statement ไหนใช้ parameter
เกินที่ driver รับได้:

```go
err := users.CreateInBatches(rows, 500)
```

เมื่อชน unique constraint จะได้ **409 `DUPLICATE_KEY`** กลับมา (`errmsgs.DuplicateKey` และ
`errors.Is(err, gorm.ErrDuplicatedKey)` เป็น true) ซึ่งเป็นคำตอบเดียวกับฝั่ง Mongo
ถ้าผิด foreign key จะได้ 409 `FOREIGN_KEY_VIOLATED` และถ้าผิด check constraint จะได้
400 `CHECK_CONSTRAINT_VIOLATED` ในกรณีที่การชนเป็นคำตอบที่ผู้ใช้ควรรู้จริงๆ เช่น
"อีเมลนี้ลงทะเบียนไว้แล้ว" ให้แปลงเป็น error ของตัวเอง

<a id="which-constraint-refused-it"></a>

### ชนที่ constraint ไหน

ตารางที่มี unique index มากกว่าหนึ่งตัวต้องรู้ชื่อ index ถึงจะตอบได้ถูก:

```go
err := users.Create(&u)

switch name, _ := repository.UniqueViolation(err); name {
case "users_email_key":
    return c.NewError(err, emsgs.EmailTaken)
case "users_username_key":
    return c.NewError(err, emsgs.UsernameTaken)
}
if err != nil {
    return err
}
```

| function | constraint |
|---|---|
| `UniqueViolation(err) (name, ok)` | unique index หรือ primary key |
| `IsUniqueViolation(err) bool` | แบบเดียวกัน เมื่อไม่ต้องรู้ชื่อ |
| `ForeignKeyViolation(err) (name, ok)` | foreign key |
| `CheckViolation(err) (name, ok)` | CHECK รวมถึง trigger ที่ raise `check_violation` บน postgres |
| `ExclusionViolation(err) (name, ok)` | `EXCLUDE` ของ postgres ซึ่ง repository ยังตอบเป็น 500 |

ใช้ได้ทั้งกับ error จาก repository และจาก `*gorm.DB` ตรงๆ ชื่อที่ได้ต่างกันตาม database:

| database | ชื่อที่ได้ |
|---|---|
| postgres | ชื่อ constraint หรือ index |
| mysql | ชื่อ key ไม่มีชื่อตารางนำหน้า (`PRIMARY` สำหรับ primary key) เฉพาะ connection จาก `core.NewDatabase` |
| sqlite | ว่างเสมอ ยกเว้น CHECK ส่วน `ok` ยังเป็น `true` |

test ที่ตัดสินจากชื่อจึงต้องรันบน database จริง ดู [Testing](./repository-testing.md)

จะแปลง 409 นี้เป็น error ของ field ให้หน้าจออ่านง่ายก็ได้ ดู
[เปลี่ยน 409 ให้เป็น error ของ field](./repository-recipes.md#duplicate-key-as-a-field-error)

> การเช็กด้วย `Exists` ก่อนแล้วค่อย insert เกิด race ได้เมื่อมีหลาย request พร้อมกัน
> ให้ใส่ unique index บน column นั้น แล้วยึด error จาก insert เป็นคำตอบสุดท้าย
> เพราะ index เป็นสิ่งเดียวที่บังคับเรื่องนี้ได้จริง

## Updating

มีสาม method และความต่างของแต่ละตัวมีผลจริง:

```go
// one column, on everything the chain matches
err := users.Where("id = ?", id).Update("status", "active")

// several columns — a map means exactly what it says
err = users.Where("id = ?", id).Updates(map[string]any{
    "status":   "active",
    "verified": false,          // false is written
})

// a struct: only non-zero fields are written
err = users.Where("id = ?", id).Updates(User{Status: "active"})
```

`Updates` ที่รับ **struct** จะข้าม zero value ทั้ง `Verified: false`, `Count: 0` และ
`Name: ""` แยกไม่ออกจาก "ไม่ได้ตั้งค่า" จึงไม่ถูกเขียน และไม่มีอะไรเตือน
ให้ใช้ **map** ทุกครั้งที่ zero value คือค่าที่ตั้งใจจะเขียน

`Save` เขียนทั้ง record โดยอ้างจาก primary key ของตัวมันเอง:

```go
u, err := users.FindOne("id = ?", id)
u.Status = "active"
err = users.Save(u)          // every column, including the ones you did not touch
```

`Save` จึงไม่เหมาะกับการแก้บางส่วนของ record ที่โหลดมาด้วย `Select`
เพราะ column ที่ไม่เคยอ่านมาจะถูกเขียนทับเป็น zero value

### Update-or-create

```go
u := User{Email: email}
err := users.Where("email = ?", email).
    Attrs(User{Status: "trial"}).      // only used if it has to create
    FindOneOrCreate(&u)

err = users.Where("email = ?", email).
    Assign(User{LastSeen: time.Now()}). // applied either way
    FindOneOrCreate(&u)

err = users.Where("email = ?", email).FindOneOrInit(&u)   // does not persist
```

`FindOneOrCreate` คือการอ่านแล้วค่อยเขียน จึงแพ้ race ได้ ถ้ามีผู้เรียกพร้อมกันให้ใช้ `Upsert`

<a id="upsert"></a>

### Upsert

`Upsert` เขียน row ใหม่ หรือแก้ row ที่ชนกัน ใน statement เดียว:

```go
// before
err := ctx.DB().Clauses(clause.OnConflict{
    Columns: []clause.Column{{Name: "provider"}, {Name: "external_id"}},
    DoUpdates: append(
        clause.AssignmentColumns([]string{"status", "amount", "updated_at"}),
        clause.Assignment{Column: clause.Column{Name: "card_brand"},
            Value: gorm.Expr("COALESCE(excluded.card_brand, payments.card_brand)")}),
}).Create(&row).Error

// after
err := repository.New[Payment](ctx).Upsert(&row,
    repository.OnConflict("provider", "external_id").
        Update("status", "amount").
        KeepIfNull("card_brand"))
```

`OnConflict` รับ column ของ unique index ที่ใช้ตัดสินว่า row มีอยู่แล้ว ต่อด้วยสิ่งที่ให้ทำกับ row เดิม
column ที่ไม่ได้บอกจะไม่ถูกแตะ:

| method | ค่าที่ row เดิมจะได้ |
|---|---|
| `Update(cols...)` | ค่าจาก row ใหม่ |
| `KeepIfNull(cols...)` | ค่าจาก row ใหม่ ยกเว้นเมื่อเป็น NULL ให้คงค่าเดิม |
| `Set(col, value)` | ค่าคงที่ หรือ expression จากทั้งสอง row |

`updated_at` ขยับให้เองเหมือน `Updates` ส่วนการคำนวณจากค่าเดิมใช้ `Stored` กับ `Incoming`
แทนการเขียน `excluded.` เอง ซึ่งใช้บน MySQL ไม่ได้:

```go
repository.OnConflict("day", "source").
    Set("total", gorm.Expr("? + ?", repository.Stored("total"), repository.Incoming("total")))
```

หลาย row ใช้ `UpsertInBatches(rows, 500, rule)` ซึ่งสำเร็จทั้งหมดหรือไม่เขียนเลย

มีสามเรื่องที่ควรรู้ก่อนใช้:

- **ค่าใน struct ไม่ใช่ค่าใน database** ถ้าเป็นการแก้ row เดิม `id` ที่สร้างใน Go และ `created_at`
  ใน struct ไม่ใช่ของ row นั้น ให้อ่านใหม่ถ้าต้องใช้
- **key ซ้ำใน batch เดียวกัน** postgres ไม่รับ ส่วน MySQL ใช้ตัวสุดท้าย ให้ตัดตัวซ้ำออกก่อน
- **MySQL ไม่ดูว่าบอก column ไหน** การชนกับ unique index ตัวใดก็ได้ถือเป็นการแก้ row
  และไล่กำหนดค่าจากซ้ายไปขวา `Stored` ของ column ที่กำหนดไปแล้วจึงได้ค่าใหม่

เงื่อนไข `WHERE` ของ `ON CONFLICT` และ index แบบ partial ยังไม่มีในนี้ ให้ใช้ `Clauses` กับ `Create` ตามเดิม

<a id="create-if-not-exists"></a>

### สร้างเฉพาะเมื่อยังไม่มี

```go
created, err := repository.New[Follow](ctx).CreateIfNotExists(&follow)

inserted, err := repository.New[Delivery](ctx).CreateIfNotExistsInBatches(rows, 500)
```

row ที่มีอยู่แล้วไม่ถูกแตะและไม่เป็น error ถ้าบอกชื่อ column ต่อท้าย เช่น
`CreateIfNotExists(&row, "tenant_id", "user_id")` จะยอมให้ชนเฉพาะ index นั้น การชนที่อื่นยังเป็น error
ยกเว้นบน MySQL ซึ่งแยกไม่ได้

> `created` และจำนวนที่ได้เชื่อไม่ได้ในสองกรณี: DSN ของ MySQL ที่ตั้ง `clientFoundRows=true`
> และ MariaDB 10.5 ขึ้นไปกับตารางที่ใช้ `AUTO_INCREMENT` ทั้งคู่นับ row เดิมรวมมาด้วย

<a id="atomic-arithmetic"></a>

### บวกลบค่าแบบ atomic

การอ่านค่ามาแก้แล้วเขียนกลับจะทำให้ update บางส่วนหายเมื่อมีหลายคนเขียนพร้อมกัน
ให้ database เป็นคนคำนวณ:

```go
err := users.Where("id = ?", id).
    Update("login_count", gorm.Expr("login_count + ?", 1))
```

## Deleting

```go
err := users.Where("id = ?", id).Delete()          // soft, if the model has DeletedAt
err = users.Where("id = ?", id).HardDelete()       // permanent, always
err = users.Delete("status = ?", "stale")          // condition inline
```

ถ้า model ไม่มี field `gorm.DeletedAt` การเรียก `Delete` **คือ** hard delete
เพราะไม่มีที่ให้บันทึกว่าลบไปแล้ว

soft delete เก็บ row ไว้พร้อม foreign key ทุกตัวที่ชี้มาหา เราจึงทำ audit trail ได้
และก็เป็นเหตุผลเดียวกับที่ทำให้งงว่าทำไม "อีเมลนี้ยังมีคนใช้อยู่"
unique index บนตารางที่ใช้ soft delete จึงมักต้องเป็นแบบ partial:

```sql
CREATE UNIQUE INDEX users_email_live ON users (email) WHERE deleted_at IS NULL;
```

> GORM ไม่ยอมลบถ้าไม่มีเงื่อนไขเลย (`ErrMissingWhereClause`) การลืมใส่ `Where` จึงจบที่ error
> ไม่ใช่ข้อมูลหายทั้งตาราง แต่อย่าใช้เป็นเครื่องป้องกันเพียงชั้นเดียว
> ให้สร้างเงื่อนไขก่อน แล้วค่อยสั่งลบ

<a id="delete-with-a-404"></a>

### ลบแล้วต้องตอบ 404 เมื่อไม่มีให้ลบ

`Delete` ที่ไม่ตรงกับ row ไหนเลย**ไม่ใช่ error** `DELETE /orders/ไม่มีจริง` จึงตอบสำเร็จ ถ้า API ต้องตอบ 404
ให้ถามจำนวน row ด้วย `Affected()`:

```go
func DeleteOrder(c core.IHTTPContext) error {
    n, err := repository.New[Order](c).
        Where("id = ? AND tenant_id = ?", c.Param("id"), c.GetUser().Data["tenant_id"]).
        Affected().Delete()            // soft delete ถ้า model มี DeletedAt
    if err != nil {
        return c.NewError(err, err)
    }
    if n == 0 {
        return errmsgs.NotFound        // ไม่มี, ลบไปแล้ว หรือเป็นของ tenant อื่น ตอบเหมือนกันหมด
    }
    return c.NoContent(http.StatusNoContent)
}
```

ทำใน statement เดียวจึงไม่มีช่วงให้แพ้ race แบบ `FindOne` แล้วค่อย `Delete`
สอง request ที่ลบ id เดียวกันพร้อมกันจะมีตัวเดียวที่ได้ 204

## Associations

```go
u, _ := users.FindOne("id = ?", id)

err := users.Association(u, "Roles").Append(&adminRole)
err = users.Association(u, "Roles").Replace(&adminRole, &auditorRole)
err = users.Association(u, "Roles").Delete(&adminRole)
err = users.Association(u, "Roles").Clear()
n   := users.Association(u, "Roles").Count()
```

`Association` คืน `*gorm.Association` ของ GORM ดังนั้น error ที่ได้เป็น `error` ธรรมดา
ไม่ใช่ `core.IError` ให้ wrap ตรงจุดที่เรียก:

```go
if err := users.Association(u, "Roles").Append(&role); err != nil {
    return ctx.NewError(err, errmsgs.DBError)
}
```

<a id="writing-inside-a-transaction"></a>

## เขียนภายใน transaction

งานที่มีมากกว่าหนึ่ง statement และต้องสำเร็จทั้งหมดหรือไม่เกิดขึ้นเลย ต้องอยู่ใน transaction
ถ้างานนั้นเรียก service หรือ module อื่นด้วย ใช้
[`core.DBTransaction`](./database-context-transactions.md) ซึ่งทุกอย่างที่สร้างจาก `ctx` เข้าร่วมเอง:

```go
err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
    if err := repository.New[User](ctx).Where("id = ?", id).
        Update("credits", gorm.Expr("credits - ?", n)); err != nil {
        return ctx.NewError(err, err)
    }
    return repository.New[Order](ctx).Create(&order)
})
```

ถ้าทุก statement อยู่ใน function เดียว จะส่ง `tx` เองแบบนี้ก็ได้
([เลือกแบบไหน](./database-transactions.md#which-transaction-api)):

```go
err := users.Transaction(func(tx *gorm.DB) error {
    txUsers  := repository.NewWithDB[User](ctx, tx)
    txOrders := repository.NewWithDB[Order](ctx, tx)

    if err := txUsers.Where("id = ?", id).Update("credits", gorm.Expr("credits - ?", n)); err != nil {
        return err
    }
    return txOrders.Create(&order)
})
```

<a id="bulk-writes"></a>

## เขียนทีละหลาย row

```go
// one statement, no round trip per row
err := users.Where("last_seen < ?", cutoff).Updates(map[string]any{"status": "dormant"})

// or raw, when the shape does not fit
err = users.Exec(`
    UPDATE users SET status = 'dormant'
    WHERE last_seen < ? AND status = 'active'`, cutoff)
```

bulk update ถือ lock ไว้ตลอดเวลาที่มันรัน ถ้าตารางใหญ่ ให้แบ่งเป็น batch ตามช่วงของ primary key
แทนการยิง statement เดียวที่ block คนเขียนรายอื่นไปเป็นนาที:

```go
last := ""
for {
    var ids []string
    if err := repository.New[User](ctx).
        Where("id > ? AND last_seen < ? AND status = ?", last, cutoff, "active").
        Order("id").Limit(1000).Pluck("id", &ids); err != nil {
        return err
    }
    if len(ids) == 0 {
        return nil
    }
    if err := repository.New[User](ctx).
        Where("id IN ?", ids).
        Updates(map[string]any{"status": "dormant"}); err != nil {
        return err
    }
    last = ids[len(ids)-1]
}
```

แต่ละ batch เป็น transaction สั้นๆ ของตัวเอง loop หยุดแล้วทำต่อได้
และไม่มีอะไรถือ lock นานเกินเวลาที่ใช้กับหนึ่งพัน row

<a id="how-many-rows-did-that-touch"></a>

## คำสั่งนั้นแตะไปกี่ row

method ฝั่งเขียนของ repository คืนแค่ error เพราะเหมาะกับกรณีทั่วไป แต่ถ้าจำนวน row
**คือ** คำตอบที่ต้องการ เช่น compare-and-swap หรือ "ตกลงลบอะไรไปจริงไหม" ให้ใส่ `Affected()` ก่อนคำสั่งสุดท้าย:

```go
n, err := repository.New[Order](ctx).
    Where("id = ? AND status = ?", id, "pending").
    Affected().Update("status", "cancelled")
if err != nil {
    return err
}
if n == 0 {
    // either no such order, or it was not pending any more
    return ctx.NewError(nil, emsgs.OrderNotCancellable)
}
```

มีครบทั้ง `Update`, `Updates`, `UpdateColumn`, `UpdateColumns`, `Delete`, `HardDelete` และ `Exec`

pattern นี้มีประโยชน์ที่สุดในหน้านี้: ใส่เงื่อนไขที่ต้องเป็นจริงไว้ใน `WHERE` แล้วอ่านจำนวน row
การเช็กแล้วลงมือทำก็กลายเป็น atomic โดยไม่ต้องมีทั้ง transaction และ lock ดู
[Check-then-act](./repository-recipes.md#check-then-act-without-the-race)

> MySQL นับเฉพาะ row ที่ค่าเปลี่ยนจริง การเขียนค่าเดิมซ้ำจึงได้ 0 ขณะที่ postgres ได้ 1
> compare-and-swap ที่เปลี่ยน column เดียวกับที่เช็กไม่โดนเรื่องนี้

## Timestamps

GORM เติม `CreatedAt` และ `UpdatedAt` ให้เองถ้ามี field เหล่านี้ โดยใช้เวลา UTC
(`core.NewDatabase` เป็นคนตั้ง `NowFunc`)

`Exec` และ `UpdateColumn(s)` **ไม่** แตะ `UpdatedAt` ส่วน `Updates` แตะเสมอแม้ไม่มีค่าไหนเปลี่ยน
ถ้า "แก้ล่าสุดเมื่อไหร่" ต้องเป็นค่าที่เชื่อได้ อย่าเขียน column นี้เองซ้อนเข้าไปอีก
จนกลายเป็นมีคนเขียนสองที่

```go
// bumps updated_at
repo.Where("id = ?", id).Updates(map[string]any{"status": "active"})

// does not, and skips hooks: a counter or a last-seen is not an edit
repo.Where("id = ?", id).UpdateColumn("last_seen", now)
```

## Hooks

GORM เรียก `BeforeCreate`, `AfterUpdate` และตัวอื่นในกลุ่มเดียวกันบน model ถ้านิยามไว้
hook พวกนี้มีประโยชน์กับเรื่องเดียว คือคำนวณค่าของ field จากข้อมูลใน row นั้นเอง:

```go
func (u *User) BeforeCreate(tx *gorm.DB) error {
    if u.ID == "" {
        u.ID = utils.NewUUID()
    }
    return nil
}
```

ใช้แค่เท่านั้นพอ hook ที่ส่งอีเมล publish event หรือ query ตารางอื่น
ทำให้การเขียนทุกครั้งมี side effect ที่มองไม่เห็น รันอยู่ใน transaction อะไรก็ตามที่บังเอิญเปิดอยู่
และ test ไม่ได้ถ้าไม่มี database ส่วน business logic ให้อยู่ใน method ของ service
ซึ่งคนที่อ่านจุดเรียกมองเห็นได้

## Next

- [Relations](./repository-relations.md) — เขียน parent กับ child ไปพร้อมกัน
- [Transactions](./database-transactions.md)
- [Recipes](./repository-recipes.md) — import, upsert, กู้คืนข้อมูลที่ soft delete ไว้
- [Testing](./repository-testing.md)
