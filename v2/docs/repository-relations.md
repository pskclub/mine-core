# Relations

เรื่อง relation เป็นจุดที่ repository อาจช่วยประหยัดโค้ดไปได้มาก หรือไม่ก็แอบยิง query
เป็นร้อยต่อหนึ่ง request หน้านี้อธิบายว่าอะไรทำให้ออกมาเป็นแบบไหน

<a id="declaring-them"></a>

## ประกาศ relation

```go
type User struct {
    ID     string `gorm:"column:id;primaryKey"`
    Name   string `gorm:"column:name"`

    Profile  Profile   `gorm:"foreignKey:UserID"`            // has one
    Orders   []Order   `gorm:"foreignKey:UserID"`            // has many
    Roles    []Role    `gorm:"many2many:user_roles"`         // many to many
}

func (User) TableName() string { return "users" }

type Profile struct {
    ID     string `gorm:"column:id;primaryKey"`
    UserID string `gorm:"column:user_id"`
    City   string `gorm:"column:city"`
}

func (Profile) TableName() string { return "profiles" }

type Order struct {
    ID     string  `gorm:"column:id;primaryKey"`
    UserID string  `gorm:"column:user_id"`
    Status string  `gorm:"column:status"`
    Total  float64 `gorm:"column:total"`

    User  *User      `gorm:"foreignKey:UserID"`   // belongs to
    Items []OrderItem `gorm:"foreignKey:OrderID"`
}

func (Order) TableName() string { return "orders" }
```

tag เหล่านี้บอกถึง column ที่ migration สร้างไว้แล้ว การประกาศ relation ไม่ได้สร้าง foreign key ให้
ดู [Schema & migrations](./migrations.md)

<a id="preload-fetch-the-related-rows"></a>

## Preload: ดึง row ที่เกี่ยวข้องมาด้วย

`Preload` ยิง **query ที่สอง** ต่อหนึ่ง relation แล้วประกอบผลเข้าด้วยกันในฝั่ง Go:

```go
users, err := repository.New[User](ctx).
    Where("status = ?", "active").
    Preload("Profile").
    Preload("Orders").
    FindAll()
```

```sql
SELECT * FROM users WHERE status = 'active';
SELECT * FROM profiles WHERE user_id IN (…);
SELECT * FROM orders   WHERE user_id IN (…);
```

ทั้งหมดสาม query ไม่ใช่หนึ่ง query ต่อหนึ่ง user หัวใจอยู่ที่ `IN (…)`
มันทำให้ `Preload` เป็นทางแก้ N+1 ไม่ใช่ต้นเหตุ

<a id="conditional-preloads"></a>

### Preload แบบมีเงื่อนไข

```go
// only the paid orders
users.Preload("Orders", "status = ?", "paid").FindAll()

// with ordering and a limit expressed as a function
users.Preload("Orders", func(db *gorm.DB) *gorm.DB {
    return db.Where("status = ?", "paid").Order("created_at desc")
}).FindAll()
```

> `Limit` ที่อยู่ใน `Preload` จำกัดผลของ query ที่สอง **ทั้งก้อน** ไม่ใช่จำนวน row ต่อ parent
> `Preload("Orders", func(db *gorm.DB) *gorm.DB { return db.Limit(5) })` กับ user 20 คน
> จะได้ order รวมกัน 5 รายการ และกระจายไปอยู่กับใครก็ไม่แน่นอน
> ถ้าต้องการ "order ล่าสุดห้ารายการของแต่ละ user" ต้องใช้ window function ดู [Recipes](./repository-recipes.md#latest-n-per-group)

<a id="nested-preloads"></a>

### Preload ซ้อนหลายชั้น

```go
users.Preload("Orders.Items").FindAll()
users.Preload("Orders.Items.Product").FindAll()
users.Preload("Orders", "status = ?", "paid").Preload("Orders.Items").FindAll()
```

แต่ละชั้นคืออีกหนึ่ง query `Orders.Items.Product` บน endpoint ที่คืน list จึงเป็นสี่ query ซึ่งรับได้
แต่ข้อมูลที่ได้มาก็อาจใหญ่มากเช่นกัน ให้ preload เฉพาะสิ่งที่ response เอาไปแสดงจริง
ไม่ใช่ทุกอย่างที่ struct บังเอิญมี

<a id="preloading-everything"></a>

### Preload ทุก relation

```go
users.Preload(clause.Associations).FindAll()
```

สะดวกเวลาเขียน script แต่ไม่ควรเป็นค่าตั้งต้นใน handler เพราะมันโหลดทุก relation
รวมถึงตัวที่คนอื่นมาเพิ่มทีหลัง ชุด query ของ endpoint จึงเปลี่ยนไปเมื่อ struct เปลี่ยน

<a id="joins-filter-by-the-related-table"></a>

## Joins: กรองด้วยตารางที่เกี่ยวข้อง

`Joins` เอา relation เข้ามาอยู่ใน query **เดียวกัน** ใช้เมื่อต้องเลือก row ฝั่ง *parent*
จากข้อมูลบางอย่างของ child:

```go
// users who have at least one large order
users, err := repository.New[User](ctx).
    Joins("JOIN orders ON orders.user_id = users.id").
    Where("orders.total > ?", 1000).
    Distinct("users.*").
    FindAll()
```

`Distinct` จำเป็น เพราะการ join กับ has-many ทำให้ row ของ parent ถูกคูณ
ถ้าไม่ใส่ user ที่มี order ใหญ่สามรายการจะโผล่มาสามครั้ง

ถ้าเป็น belongs-to หรือ has-one GORM ใช้ชื่อ relation มา join และเติมค่าลง struct
ได้ใน query เดียวกัน:

```go
orders, err := repository.New[Order](ctx).
    InnerJoins("User").
    Where("User.status = ?", "active").
    FindAll()
// orders[i].User is populated — one query, no second round trip
```

<a id="preload-or-joins"></a>

### ใช้ Preload หรือ Joins

| ต้องการ | ใช้ |
|---|---|
| row ที่เกี่ยวข้องของ parent เพื่อเอาไปแสดงผล | `Preload` |
| กรอง parent ด้วย column ของ child | `Joins` |
| belongs-to / has-one ที่อยากแสดงผลด้วย | `InnerJoins("Rel")` — query เดียว |
| has-many ที่อยากแสดงผลด้วย | `Preload` — ถ้า join จำนวน row จะถูกคูณ |

ข้อผิดพลาดที่ควรพูดถึงตรงๆ คือ preload has-many มาแล้วค่อยกรอง parent ในฝั่ง Go
แบบนั้นลาก row ของ child ทั้งหมดข้าม network มาเพื่อทิ้งเกือบหมด และช้าลงทุกเดือน

```go
// ❌ loads every order of every user, then filters in memory
users, _ := repo.Preload("Orders").FindAll()
for _, u := range users {
    if hasLargeOrder(u.Orders) { … }
}

// ✅ the database decides, and sends only the answer
users, _ := repo.Joins("JOIN orders ON orders.user_id = users.id").
    Where("orders.total > ?", 1000).Distinct("users.*").FindAll()
```

<a id="aggregating-a-relation"></a>

## สรุปยอดจาก relation

จะนับหรือรวมยอดของ child ไม่จำเป็นต้องโหลด child มา:

```go
type userRow struct {
    ID     string  `json:"id"`
    Name   string  `json:"name"`
    Orders int64   `json:"orders"`
    Spent  float64 `json:"spent"`
}

var rows []userRow
err := repository.New[User](ctx).
    Select(`users.id, users.name,
            count(orders.id) as orders,
            coalesce(sum(orders.total), 0) as spent`).
    Joins("LEFT JOIN orders ON orders.user_id = users.id AND orders.status = ?", "paid").
    Group("users.id, users.name").
    Scan(&rows)
```

`LEFT JOIN` ทำให้ user ที่ไม่มี order ยังอยู่ในผลลัพธ์ ส่วน `coalesce` เปลี่ยนผลรวมที่เป็น `NULL`
ของ user กลุ่มนั้นให้เป็น `0` ทั้งสองอย่างลืมใส่ได้ง่าย และขาดตัวไหนคำตอบก็เปลี่ยน

<a id="n-1-how-to-see-it"></a>

## N+1: ดูอย่างไรว่าเกิดขึ้น

รูปแบบคลาสสิกคือ query อยู่ใน loop:

```go
// ❌ 1 + N queries
users, _ := repository.New[User](ctx).FindAll()
for i := range users {
    users[i].Profile, _ = repository.New[Profile](ctx).
        FindOne("user_id = ?", users[i].ID)
}
```

ตอน review มองไม่เห็น แต่ใน log เห็นชัด เปิด SQL log แล้วนับดู:

```sh
APP_DB_LOG_LEVEL=info
```

ถ้า request เดียวทำให้มี statement หน้าตาแทบเหมือนกันออกมาเป็นชุด นั่นคือ N+1
ดู [Query logging](./database-logging.md) ทางแก้แทบทุกครั้งคือ `Preload` หรือ query เดียวที่ใช้ `IN`:

```go
// ✅ two queries, whatever N is
users, _ := repository.New[User](ctx).Preload("Profile").FindAll()
```

ถ้าไม่ได้ประกาศ relation ไว้ ก็ทำเองได้แบบนี้:

```go
ids := make([]string, len(users))
for i, u := range users {
    ids[i] = u.ID
}
profiles, _ := repository.New[Profile](ctx).Where("user_id IN ?", ids).FindAll()

byUser := make(map[string]Profile, len(profiles))
for _, p := range profiles {
    byUser[p.UserID] = p
}
```

<a id="writing-relations"></a>

## เขียนข้อมูลพร้อม relation

`Create` บน parent ที่ใส่ข้อมูล child ไว้แล้ว จะ insert child ให้ด้วย:

```go
u := User{
    Name:    "ann",
    Profile: Profile{City: "BKK"},
    Orders:  []Order{{Total: 100}, {Total: 250}},
}
err := repository.New[User](ctx).Create(&u)   // one transaction, all of it
```

สะดวก แต่ก็เกิดขึ้นโดยไม่ตั้งใจได้ง่าย เช่น โหลด user ด้วย `Preload` แล้วเรียก `Save`
จะเขียน child ซ้ำลงไปด้วย ถ้าตั้งใจจะแตะแค่ parent ให้ระบุออกมาเลย:

```go
err := repository.New[User](ctx).Omit(clause.Associations).Save(&u)
```

<a id="the-association-api"></a>

## Association API

ใช้เพิ่มหรือเอาออกจาก relation โดยไม่ต้องโหลด relation นั้นขึ้นมา:

```go
u, _ := repository.New[User](ctx).FindOne("id = ?", id)
assoc := repository.New[User](ctx).Association(u, "Roles")

err := assoc.Append(&adminRole)                   // add
err = assoc.Replace(&adminRole, &auditorRole)     // set the whole set
err = assoc.Delete(&adminRole)                    // remove one
err = assoc.Clear()                               // remove all
n := assoc.Count()
```

ถ้าเป็น `many2many` คำสั่งเหล่านี้เขียนแค่ join table อย่างเดียว ซึ่งตรงกับที่ต้องการ
แต่ถ้าเป็น has-many `Delete` จะ **ตั้ง foreign key เป็น null** ไม่ได้ลบ row ของ child
เรื่องนี้ทำให้ทุกคนแปลกใจกันคนละครั้ง

`Association` คืน type ของ GORM ดังนั้น error ที่ได้เป็น `error` ธรรมดา ให้ wrap ก่อน:

```go
if err := assoc.Append(&role); err != nil {
    return ctx.NewError(err, errmsgs.DBError)
}
```

<a id="relations-inside-a-transaction"></a>

## ใช้ relation ภายใน transaction

ทุกอย่างข้างบนใช้กับ repository ที่อยู่ใน transaction ได้ ให้ผูกด้วย `NewWithDB`:

```go
err := repository.New[User](ctx).Transaction(func(tx *gorm.DB) error {
    users := repository.NewWithDB[User](ctx, tx)

    if err := users.Create(&u); err != nil {
        return err
    }
    return users.Association(&u, "Roles").Append(&defaultRole)
})
```

ดู [Transactions](./database-transactions.md)
