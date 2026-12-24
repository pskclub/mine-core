# Repository

`repository.Repo[M]` คือ repository แบบ generic บน GORM ผูก context ครั้งเดียวตอน `New`
method ที่ใช้ query จึงไม่ต้องรับ `ctx` และ chain เป็นแบบ copy-on-write
จะแตก query ตั้งต้นออกเป็นหลายทางก็ปลอดภัย

```go
import "github.com/pskclub/mine-core/v2/repository"

user, err := repository.New[User](ctx).Where("email = ?", email).FindOne()
```

หน้านี้พูดถึงการสร้าง repository และกฎที่ใช้กับทุกที่ ส่วน API ที่เหลือแยกหน้าตามงานที่จะทำ:

| หน้า | เนื้อหา |
|---|---|
| [Querying](./repository-queries.md) | เงื่อนไข, join, projection, scope, raw SQL |
| [Writing](./repository-writes.md) | create, update, delete, upsert, การเขียนเป็น batch, ชื่อ constraint ที่ชน, จำนวน row ที่ถูกแตะ |
| [Relations](./repository-relations.md) | preload, join, association, N+1 |
| [Transactions](./database-transactions.md) | ขอบเขต, lock, retry, outbox |
| [Pagination](./database-pagination.md) | `PageOptions`, `Page[T]`, การแบ่งหน้าแบบ keyset |
| [Recipes](./repository-recipes.md) | ตัวอย่าง endpoint และ service แบบครบทั้งตัว |
| [Testing](./repository-testing.md) | fake, sqlite, postgres, transaction |

<a id="the-model"></a>

## Model

`M` ต้องเป็นไปตาม `core.IModel` ซึ่งมี method เดียว:

```go
type User struct {
    ID        string         `json:"id"         gorm:"column:id;primaryKey"`
    Email     string         `json:"email"      gorm:"column:email"`
    Name      string         `json:"name"       gorm:"column:name"`
    Status    string         `json:"status"     gorm:"column:status"`
    CreatedAt *time.Time     `json:"created_at" gorm:"column:created_at"`
    UpdatedAt *time.Time     `json:"updated_at" gorm:"column:updated_at"`
    DeletedAt gorm.DeletedAt `json:"-"          gorm:"column:deleted_at;index"`
}

func (User) TableName() string { return "users" }
```

ประกาศ `TableName` บน **value** คือสิ่งที่ทำให้เขียน `New[User]` ได้ ไม่ต้องเป็น `New[*User]`
นอกนั้นเป็น tag ของ GORM ตามปกติ struct แค่อธิบายตารางที่ migration สร้างไว้แล้ว
ไม่ได้สร้างตารางให้ ([เหตุผล](./migrations.md))

<a id="creating-one"></a>

## สร้าง repository

```go
repo := repository.New[User](ctx)                 // ctx = core.IContext

repo := repository.NewWithDB[User](ctx, tx)       // inside a transaction
repo := repository.NewWithDB[User](ctx, ctx.DBS("readonly"))   // a named connection
```

`New` เอา connection มาจาก `ctx.DB()` และเอา deadline มาจาก `ctx` ส่วน `NewWithDB` เปลี่ยน connection
แต่ยังใช้ context เดิม จึงเป็นวิธีที่ถูกต้องในการผูก transaction
เพราะ handle ของ transaction ก็ยังต้องหยุดตามเมื่อ request ถูกยกเลิก

สร้าง repository แทบไม่มีต้นทุน แค่จอง struct หนึ่งตัวกับ GORM session หนึ่งอัน มันไม่ใช่ resource
จึงไม่มีอะไรต้องปิด และไม่มีเหตุผลที่จะเก็บไว้บน struct ของ service แทนที่จะสร้างตรงที่ใช้

## Copy-on-write

method ที่ต่อ chain ได้ทุกตัวคืน repository ตัว **ใหม่** บน GORM session ที่แยกขาดจากกัน
แต่ละทางที่แตกออกไปจึงไม่ปนกัน:

```go
base := repository.New[User](ctx).Where("tenant_id = ?", tenantID)

active, _   := base.Where("status = ?", "active").Count()
inactive, _ := base.Where("status = ?", "inactive").Count()
// both scoped to the tenant; neither sees the other's condition
```

ใน v1 โค้ดเดียวกันนี้ต้องเรียก `NewSession()` ให้ถูกจุด ลืมที่เดียวเงื่อนไขก็รั่วไปติด query ถัดไป
แบบเงียบๆ และมักเกิดเฉพาะตอนโหลดหนัก ที่นี่แยกขาดจากกันให้โดย default

ผลในทางปฏิบัติคือ ค่า `Repo[M]` เป็น *query* ไม่ใช่ connection จะส่งต่อ เก็บไว้บน struct
หรือใช้ซ้ำข้าม goroutine ก็ได้ chain ที่ต่อจากมันเปลี่ยนตัวมันไม่ได้

```go
// a shared base query is safe as a field
type UserService struct{ users *repository.Repo[User] }
```

## Errors

finisher ทุกตัวคืน `core.IError` จึงไม่ต้องแปลงอะไรระหว่างทางไปถึงชั้น HTTP
ถ้าไม่เจอแถวจะได้ `errmsgs.NotFound`:

```go
user, err := repo.Where("id = ?", id).FindOne()
switch {
case errors.Is(err, errmsgs.NotFound):
    return c.NewError(err, emsgs.UserNotFound)     // 404, your message
case err != nil:
    return err                                        // already an IError
}
```

`Count`, `Exists` และ `FindAll` **ไม่** ถือว่าการไม่มีข้อมูลเป็น error เพราะศูนย์แถวก็เป็นคำตอบ
มีแค่ `FindOne`, `Take` และ `Last` ที่หาไม่เจอได้

<a id="the-method-surface"></a>

## Method ทั้งหมด

**ต่อ chain ได้** (copy-on-write): `Where`, `Or`, `Not`, `Order`, `Group`, `Having`,
`Limit`, `Offset`, `Select`, `Omit`, `Distinct`, `Preload`, `Joins`,
`InnerJoins`, `Table`, `Unscoped`, `Attrs`, `Assign`, `Clauses`, `Scopes`

`Scopes` เรียก function ที่ส่งเข้าไปทันที ไม่ได้เลื่อนไปทำตอน execute แบบของ GORM เอง
เหตุผล และสองจุดที่เห็นความต่าง อยู่ใน [Scopes](repository-queries.md#scopes)

**Read**: `FindOne`, `Take`, `Last`, `FindAll`, `FindInBatches`, `Count`,
`Exists`, `Pluck`, `Scan`, `Row`, `Rows`, `Pagination`.

**Write**: `Create`, `CreateInBatches`, `Save`, `Update`, `Updates`, `Delete`,
`HardDelete`, `FindOneOrInit`, `FindOneOrCreate`, `Association`.

**Raw & tx**: `Raw`, `Exec`, `Transaction`.

**Escape hatches**: `DB`, `WithContext`.

<a id="the-escape-hatch-—-db"></a>

## ทางออกไปใช้ GORM ตรงๆ — `DB()`

feature ไหนของ GORM ที่ repository ไม่ได้ห่อไว้ ให้เรียก `DB()` จะได้ `*gorm.DB` ตัวข้างใต้
ที่ผูกกับ context แล้ว **และ** มีเงื่อนไขที่ต่อไว้จนถึงตอนนั้นติดมาด้วย:

```go
err := repository.New[User](ctx).
    Where("status = ?", "active").
    DB().                                    // *gorm.DB, ctx-bound and scoped
    Clauses(clause.OnConflict{DoNothing: true}).
    CreateInBatches(rows, 100).Error
```

ออกแบบไว้อย่างนี้โดยตั้งใจ: repository ดูแลงานที่ใช้บ่อย ที่เหลือส่งคืนให้ GORM
แทนที่จะกลายเป็น GORM ตัวที่สองที่แย่กว่าเดิม

<a id="custom-timeout"></a>

## กำหนด timeout เอง

งานยาวที่เริ่มจาก context ของ request จะตายไปพร้อม request ถ้าไม่ต้องการแบบนั้น
เช่น export ที่ต้องทำให้จบ หรือ job ที่สั่งเริ่มจาก handler ให้ผูก context ตัวอื่น:

```go
bg, cancel := context.WithTimeout(context.Background(), 30*time.Second)
defer cancel()

rows, err := repo.WithContext(bg).FindAll()
```

ใช้เป็นทางออกเฉพาะกรณี อย่าใช้จนเป็นนิสัย เมื่อแยก query ออกจาก request แล้ว
client ที่ตัดสายไปจะไม่ทำให้งานที่ตัวเองสั่งไว้หยุดอีก

## Interface segregation

ให้รับ interface ตัวแคบๆ แทน `*Repo[M]` ตัวจริง แล้ว unit test จะไม่ต้องใช้ database:

```go
type Users interface {
    repository.Reader[User]
    repository.Writer[User]
}

type UserService struct{ users Users }   // *repository.Repo[User] satisfies it
```

จะเอาอะไรมาแทนในเทส ดู [Mocks & fakes](./testing-mock.md) ส่วนการรันของจริงกับ sqlite หรือ postgres
ดู [Testing: Database](./testing-database.md)
