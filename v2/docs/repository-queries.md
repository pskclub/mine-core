# Querying

ทุก method ในหน้านี้ต่อ chain ได้และเป็นแบบ copy-on-write คือคืน repository ตัวใหม่
โดยไม่แตะตัวที่ถูกเรียก ยังไม่มีอะไรรันจนกว่าจะเรียก **finisher** (`FindOne`, `FindAll`, `Count`, …)

```go
users := repository.New[User](ctx)

list, err := users.
    Where("status = ?", "active").
    Order("created_at desc").
    Limit(20).
    FindAll()
```

## Conditions

```go
users.Where("email = ?", email)
users.Where("age >= ? AND age < ?", 18, 65)
users.Where("status IN ?", []string{"active", "trial"})
users.Where("name LIKE ?", "%"+q+"%")            // % and _ in q still act as wildcards — see Search
users.Where(User{Status: "active"})              // struct: non-zero fields only
users.Where(map[string]any{"status": "active", "verified": false})

users.Where("status = ?", "active").Or("role = ?", "admin")
users.Not("status = ?", "banned")
```

คำค้นที่มาจากผู้ใช้ต้อง escape `%` กับ `_` ก่อน และ `ILIKE` ใช้ได้แค่ postgres ตัวที่ใช้ได้ทั้งคู่คือ
[scope `Search`](./repository-recipes.md#reusable-scopes-worth-having)

ใช้ placeholder `?` เสมอ `Where(fmt.Sprintf("email = '%s'", email))` คือช่องให้ inject
และการที่มันทำงานได้ในเทสนั่นแหละคือเหตุผลที่มันหลุดไปถึง production

> **struct กับ map** เงื่อนไขแบบ struct ไม่สนใจ zero value ดังนั้น
> `Where(User{Verified: false})` จะตรงกับ *ทุกแถว* เพราะแยกไม่ออกว่า `false` นี้
> ตั้งใจใส่หรือ "ไม่ได้ตั้งค่า" ส่วน map เขียนอะไรก็หมายความตามนั้น ให้ใช้ map
> ทุกครั้งที่ zero value เป็นค่าที่มีความหมายจริง

## Finishers

```go
user, err := users.Where("id = ?", id).FindOne()   // *User, ordered by PK, NOT_FOUND if none
user, err  = users.Where("id = ?", id).Take()      // *User, no implicit order
user, err  = users.Order("id").Last()              // *User, last by PK

list, err := users.Where("status = ?", "active").FindAll()   // []User, empty is not an error
n, err    := users.Where("status = ?", "active").Count()
ok, err   := users.Where("email = ?", email).Exists()
```

ส่งเงื่อนไขเข้า finisher ตรงๆ ก็ได้ สั้นกว่าเมื่ออ่านด้วยเงื่อนไขเดียว:

```go
user, err := users.FindOne("email = ?", email)
list, err := users.FindAll("status = ?", "active")
```

::: warning
**`FindAll` คืน slice ไม่ได้เติมลงตัวแปรที่ส่งเข้าไป** argument ของมันคือ**เงื่อนไข** โค้ดที่ติดมือมาจาก
`db.Find(&list)` ของ GORM จึง compile ผ่าน ไม่มี error แต่ `list` ว่างตลอดไป:

```go
var list []User
_, err := users.FindAll(&list)   // ❌ list ไม่ถูกแตะ และ &list ถูกใช้เป็นเงื่อนไข
list, err := users.FindAll()     // ✅
```
:::

`FindOne` ใส่ `ORDER BY` ด้วย primary key ให้เอง ผลลัพธ์จึงนิ่ง ส่วน `Take` ไม่ใส่
จึงเบากว่านิดหน่อยเมื่อเงื่อนไขเจาะจงแถวเดียวอยู่แล้ว (column ที่ unique)

<a id="ordering-limiting-projecting"></a>

## เรียงลำดับ จำกัดจำนวน เลือก column

```go
users.Order("created_at desc")
users.Order("status asc, created_at desc")
users.Limit(20).Offset(40)

users.Select("id", "email")            // only these columns
users.Select("id, email")              // same thing
users.Omit("password_hash")            // everything except
users.Distinct("status")
users.Group("status").Having("count(*) > ?", 10)
```

column ที่ไม่ได้ใส่ใน `Select` จะทำให้ field นั้นใน struct ที่ได้กลับมาเป็น zero value
ใช้กับ endpoint ที่คืน list ได้ไม่มีปัญหา แต่เป็นกับดักถ้าเอาค่านั้นไปเขียนกลับด้วย `Save`
ถ้าจะเขียนแค่บาง field ให้ใช้ `Updates` ([การเขียน](./repository-writes.md#updating))

## Relations

```go
type User struct {
    // ...
    Profile  Profile  `gorm:"foreignKey:UserID"`
    Orders   []Order  `gorm:"foreignKey:UserID"`
}
```

**`Preload` โหลด relation ด้วย query แยก:**

```go
users.Preload("Profile").FindAll()
users.Preload("Orders", "status = ?", "paid").FindAll()   // conditional
users.Preload("Orders.Items").FindAll()                   // nested
```

**`Joins` join ใน query เดียวกัน** ใช้เมื่อต้อง *กรอง* ด้วยตารางที่เกี่ยวข้อง:

```go
users.Joins("JOIN orders ON orders.user_id = users.id").
    Where("orders.total > ?", 1000).
    Distinct("users.*").
    FindAll()

users.InnerJoins("Profile").Where("Profile.city = ?", "BKK").FindAll()
```

จำง่ายๆ: `Preload` ไว้ *ดึง* แถวที่เกี่ยวข้อง `Joins` ไว้ *กรอง* ด้วยแถวเหล่านั้น
ถ้า preload แบบ has-many แล้วมากรอง parent ใน Go เท่ากับลากทั้งตารางข้าม network มาเพื่อทิ้งเกือบทั้งหมด

## Scopes

scope คือชิ้นส่วนของ query ที่มีชื่อและใช้ซ้ำได้ แก้ปัญหาเงื่อนไขสามข้อเดิม
ที่ถูกเขียนต่างกันนิดๆ หน่อยๆ อยู่เก้าที่:

```go
func Active(db *gorm.DB) *gorm.DB {
    return db.Where("status = ?", "active").Where("deleted_at IS NULL")
}

func OfTenant(id string) func(*gorm.DB) *gorm.DB {
    return func(db *gorm.DB) *gorm.DB { return db.Where("tenant_id = ?", id) }
}

list, err := users.Scopes(Active, OfTenant(tenantID)).Order("id desc").FindAll()
```

โดยเฉพาะการจำกัด tenant ควรอยู่ใน scope ไม่ใช่เขียนเองทุกจุดที่เรียก
ลืม `Where` ที่เดียวคือข้อมูลรั่วข้าม tenant และตอน review จะดูไม่ออกว่าเป็นบั๊ก

`Repo.Scopes` รัน function ตรงนั้นทันที ต่างจาก `Scopes` ของ GORM เองที่เก็บไว้บน statement จนกว่า query จะ execute
ความต่างจะโผล่ใน `Pagination` ซึ่งนับก่อนแล้วค่อยดึงข้อมูล โดย `Count` ตัด `ORDER BY` ออกและเขียน `SELECT` ใหม่
ตอนสร้าง query สำหรับนับ scope ที่ *ถูกเลื่อนออกไป* จึงมาเติม clause ของมันทีหลัง แล้ว query นับก็ออกมาเป็น

```sql
SELECT count(*) FROM users ORDER BY name desc
```

ซึ่ง sqlite รันผ่าน แต่ postgres ปฏิเสธด้วย 42803 พอเรียก scope ทันที ผลจะเหมือนกับเรียก builder เองทุกอย่าง
และ query นับก็เป็นการนับธรรมดาอย่างที่ควรเป็น

เรื่องนี้มีผลตามมาสองข้อ ข้อแรก clause ของ scope จะอยู่ตรงตำแหน่งที่เรียกใน chain ไม่ได้ไปต่อท้ายทุกอย่าง
ถ้าใช้ `Order()` บน chain ปนกับ scope ที่สั่งเรียงเหมือนกัน column จะมาก่อนหลังตามลำดับที่เรียก
ข้อสอง scope ที่อ่าน `db.Statement.Dest` จะเห็นค่าตอนประกอบ query ส่วน `Statement.Model` ไม่กระทบ
เพราะ `New` ตั้งไว้ก่อนที่ scope ไหนจะได้รัน ตัวที่เป็น `nil` ในรายการจะถูกข้าม
slice ของ scope ที่ประกอบจาก filter ที่มีบ้างไม่มีบ้างจึงไม่ต้องคัดตัวว่างออกก่อน

## Projections

`Scan` อ่านลง struct ไหนก็ได้ ไม่จำเป็นต้องเป็น model:

```go
type statusCount struct {
    Status string `json:"status"`
    Total  int64  `json:"total"`
}

var stats []statusCount
err := users.
    Select("status, count(*) as total").
    Group("status").
    Scan(&stats)
```

`Pluck` อ่าน column เดียวลง slice:

```go
var emails []string
err := users.Where("status = ?", "active").Pluck("email", &emails)
```

<a id="large-result-sets"></a>

## ผลลัพธ์จำนวนมาก

`FindAll` โหลดทุกแถวเข้า memory ถ้าเกินไม่กี่พันแถว memory ก็รอวันพุ่ง ให้อ่านทีละ batch แทน:

```go
var batch []User
err := users.Where("status = ?", "active").
    FindInBatches(&batch, 500, func(tx *gorm.DB, n int) error {
        for _, u := range batch {
            if err := export(u); err != nil {
                return err     // stops the iteration
            }
        }
        return nil
    })
```

::: warning
**อย่าใส่ `Order` ให้ `FindInBatches`** มันเรียงตาม primary key ให้เอง และ batch ถัดไปเริ่มจาก primary key ของแถวสุดท้าย
การเรียงแบบอื่น (รวมถึง `id desc`) ทำให้บางแถวหายหรือมาซ้ำโดยไม่มี error ถ้าลำดับสำคัญให้ใช้ `Rows`
:::

`Rows` และ `Row` คืน handle ของ `database/sql` สำหรับ stream query ที่ repository ไม่มีรูปแบบรองรับ
เปิดอะไรไว้ต้องปิดเอง

<a id="raw-sql"></a>

## เขียน SQL เอง

```go
var n int64
err := users.Raw(&n, "SELECT count(*) FROM users WHERE age > ?", 18)

type row struct {
    Month string
    Total int64
}
var rows []row
err = users.Raw(&rows, `
    SELECT to_char(created_at, 'YYYY-MM') AS month, count(*) AS total
    FROM users
    WHERE created_at >= ?
    GROUP BY 1 ORDER BY 1`, since)

err = users.Exec("UPDATE users SET status = ? WHERE last_seen < ?", "dormant", cutoff)
```

`Raw` scan ผลลง `dest` ส่วน `Exec` รัน statement ที่ไม่คืนข้อมูล ทั้งคู่รับ placeholder
และยังรันบน context ของ request เหมือนเดิม

<a id="soft-deletes-and-unscoped"></a>

## Soft delete และ `Unscoped`

model ที่มี field `gorm.DeletedAt` จะเป็น soft delete และทุก query ตัดแถวที่ลบแล้วออกให้เงียบๆ
ใช้ `Unscoped` เมื่อไม่ต้องการแบบนั้น:

```go
all, err := users.Unscoped().FindAll()                        // including deleted
gone, err := users.Unscoped().Where("deleted_at IS NOT NULL").FindAll()
```

<a id="going-below-the-repository"></a>

## ลงไปใช้ชั้นใต้ repository

```go
err := users.
    Where("status = ?", "active").
    DB().                                     // *gorm.DB, ctx-bound and scoped
    Clauses(clause.Locking{Strength: "UPDATE"}).
    Find(&list).Error
```

อะไรที่ GORM ทำได้ เรียก `DB()` ทีเดียวก็ถึง ทั้ง window function, `ON CONFLICT`, `FOR UPDATE`
และ clause เฉพาะของแต่ละ dialect repository ไม่ได้พยายามครอบของพวกนี้

<a id="reading-part-of-a-row"></a>

## อ่านแค่บางส่วนของแถว

มีสามวิธีที่ไม่ต้องโหลด model มาทั้งตัว เรียงจากวิธีที่ส่งข้อมูลมากไปหาน้อย:

```go
// the model, minus some columns
users.Select("id", "email").FindAll()          // []User, other fields zeroed

// a projection struct — does not have to be the model at all
var rows []struct {
    Email string
    City  string
}
users.Select("users.email, profiles.city").
    Joins("JOIN profiles ON profiles.user_id = users.id").
    Scan(&rows)

// one column
var emails []string
users.Pluck("email", &emails)
```

`Scan` ไม่ใส่เงื่อนไข soft delete ของ model ให้เมื่อเปลี่ยนตารางด้วย `Table()` ไปพร้อมกัน
projection บน `Table("users")` จึงเห็นแถวที่ลบแล้ว ถ้าเรื่องนี้สำคัญให้ใส่เงื่อนไขเอง

<a id="common-query-shapes"></a>

## Query ที่ใช้บ่อย

```go
// IN, from a slice
users.Where("status IN ?", []string{"active", "trial"})

// NOT IN, safely handling an empty slice
if len(excluded) > 0 {
    users = users.Where("id NOT IN ?", excluded)
}

// a nullable column
users.Where("deleted_at IS NULL")
users.Where("verified_at IS NOT NULL")

// a date range — half-open, so a row is never in two ranges
users.Where("created_at >= ? AND created_at < ?", from, to)

// case-insensitive match — works on postgres, mysql and sqlite (ILIKE is postgres only)
users.Where("LOWER(email) = LOWER(?)", email)

// JSON column (postgres)
users.Where("meta->>'plan' = ?", "pro")

// an OR group that does not leak out of its parentheses
users.Where("tenant_id = ?", id).
    Where(ctx.DB().Where("role = ?", "admin").Or("role = ?", "owner"))
```

อันสุดท้ายควรอ่านสองรอบ `.Or()` เปล่าๆ บน chain นอกมีผลกับเงื่อนไข **ทั้งก้อน**
`Where(tenant).Or(role)` จึงตรงกับ admin ทุกคนในทุก tenant ต้องเอาตัวเลือกไปซ้อนไว้ใน `Where` ของมันเอง
ถึงจะได้ `tenant_id = ? AND (role = ? OR role = ?)`

กับดักอีกอันคือ slice ว่าง: `Where("id IN ?", []string{})` กลายเป็น `IN (NULL)` แล้วไม่ตรงกับแถวไหนเลย
ซึ่งถูกสำหรับ `IN` แต่ผิดสำหรับ `NOT IN` ต้องเช็กก่อน

## Counting

```go
n, err := users.Where("status = ?", "active").Count()
```

ให้นับ**ก่อน**ต่อ `Limit`, `Offset` หรือ `Select` เพราะ `Count` ไม่ได้ตัดของพวกนี้ออกให้:

| บน chain มี | เกิดอะไรกับ `Count` |
|---|---|
| `Order` | ถูกตัดออกให้ ไม่มีผล |
| `Limit(n)` | ไม่มีผลกับตัวเลข `LIMIT` ใช้กับแถวผลลัพธ์ของ `count(*)` ซึ่งมีแถวเดียว จึงยังได้จำนวนทั้งหมด ไม่ใช่ `n` |
| `Offset(n)` | **ได้ 0 เสมอ** เพราะข้ามแถวเดียวที่มีคำตอบไป ไม่มี error ให้เห็น |
| `Select` ที่มี aggregate | นับเป็นอย่างอื่น |

แตก chain จากฐานเดียวกันแทน:

```go
base := users.Where("status = ?", "active")
total, _ := base.Count()
rows, _  := base.Select("id", "email").Limit(20).FindAll()
```

สองทางนี้ไม่กระทบกันได้เพราะ copy-on-write

## Next

- [Writing](./repository-writes.md) — create, update, delete, upsert
- [Relations](./repository-relations.md) — preload, join, N+1
- [Transactions](./database-transactions.md)
- [Pagination](./database-pagination.md)
- [Recipes](./repository-recipes.md) — ตัวอย่าง endpoint และ service แบบครบทั้งตัว
