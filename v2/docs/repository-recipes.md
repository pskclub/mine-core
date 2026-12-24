# Recipes

ตัวอย่างสมบูรณ์ที่ copy ไปใช้ได้ สำหรับงานที่ service ทำกับ repository จริงๆ
ทุกตัวอย่าง compile ผ่านกับ API ในหน้าก่อนๆ

<a id="a-list-endpoint"></a>

## Endpoint ที่คืน list

กรอง ค้นหา เรียง และแบ่งหน้า โดยขอบเขตของ tenant อยู่ที่เดียว:

```go
func ListOrders(c core.IHTTPContext) error {
    opts := c.GetPageOptionsWithAllowed("created_at", "total", "status")

    repo := repository.New[Order](c).
        Scopes(scopes.OfTenant(c.GetUser().Data["tenant_id"])).
        Preload("User")

    if status := c.QueryParam("status"); status != "" {
        repo = repo.Where("status = ?", status)
    }
    if from := c.QueryParam("from"); from != "" {
        repo = repo.Where("created_at >= ?", from)
    }
    if opts.Q != "" {
        repo = repo.Joins("JOIN users ON users.id = orders.user_id").
            Scopes(scopes.Search(opts.Q, "users.name", "users.email"))
    }

    page, err := repo.Pagination(opts.DefaultOrder("orders.created_at desc", "orders.id desc"))
    if err != nil {
        return err
    }
    return c.JSON(http.StatusOK, page)
}
```

`scopes.OfTenant` กับ `scopes.Search` อยู่ใน[ท้ายหน้านี้](#reusable-scopes-worth-having) ส่วน `ContextUser`
ไม่มี field ของ tenant ให้เก็บใน `Data` ตั้งแต่[ตอนตรวจ token](./auth.md#claim-mapping)

มีสี่เรื่องที่ควรเอาไปใช้ตาม: ขอบเขตของ tenant เป็น [scope](./repository-queries.md#scopes)
ไม่ใช่ `Where` ที่ใครสักคนลืมใส่ได้, `order_by` ผ่าน
[allowlist](./database-pagination.md#allowlisting-what-can-be-sorted), เงื่อนไขกรองต่อเข้า chain เดิม
เฉพาะเมื่อมีค่าส่งมา และการเรียงตั้งต้นมีผลเฉพาะเมื่อผู้เรียกไม่ได้ขอลำดับมาเอง

<a id="get-one-with-a-404"></a>

## ดึงรายการเดียว ไม่เจอตอบ 404

```go
func GetOrder(c core.IHTTPContext) error {
    order, err := repository.New[Order](c).
        Scopes(scopes.OfTenant(c.GetUser().Data["tenant_id"])).
        Preload("Items").
        FindOne("id = ?", c.Param("id"))

    switch {
    case errors.Is(err, errmsgs.NotFound):
        return c.NewError(err, emsgs.OrderNotFound)
    case err != nil:
        return err
    }
    return c.JSON(http.StatusOK, order)
}
```

ขอบเขตของ tenant อยู่ใน **query** ไม่ใช่การเช็กทีหลัง order ของ tenant อื่นจึงได้ 404
ไม่ใช่ 403 และนั่นก็เป็นคำตอบที่ถูกด้วย เพราะ 403 เท่ากับยืนยันว่ามี id นี้อยู่

<a id="create-with-a-uniqueness-answer"></a>

## สร้างข้อมูล พร้อมตอบเมื่อค่าซ้ำ

```go
type CreateUserRequest struct {
    Email *string `json:"email"`
    Name  *string `json:"name"`
}

func (r *CreateUserRequest) Valid(ctx core.IContext) core.IError {
    v := valid.New(ctx)
    v.Str("email", r.Email).Trim().Lower().Required().Email().Unique("users", "email")
    v.Str("name", r.Name).Trim().Required().Length(1, 120)
    return v.Error()
}

func CreateUser(c core.IHTTPContext) error {
    var req CreateUserRequest
    if err := c.BindWithValidate(&req); err != nil {
        return err                                          // 400 พร้อม fields
    }

    u := User{ID: utils.NewUUID(), Email: *req.Email, Name: *req.Name, Status: "active"}

    if err := repository.New[User](c).Create(&u); err != nil {
        if repository.IsUniqueViolation(err) {              // แพ้ race: มีคนใช้อีเมลนี้ก่อนเสี้ยววินาที
            return c.NewError(err, emsgs.EmailAlreadyExists)    // 409
        }
        return c.NewError(err, err)
    }
    return c.JSON(http.StatusCreated, u)
}
```

`Unique` ใน `Valid` ทำให้คำตอบดีในกรณีทั่วไป แต่ตัวที่บังคับจริงคือ unique index ใน database การเช็กก่อนแล้วค่อย
insert แพ้ race และเมื่อมีคนสมัครพร้อมกัน race นี้ไม่ใช่แค่เรื่องในทฤษฎี

<a id="duplicate-key-as-a-field-error"></a>

### เปลี่ยน 409 ให้เป็น error ของ field

ถ้าหน้าจออ่าน `fields.email` อย่างเดียว ให้คนที่แพ้ race ได้คำตอบหน้าตาเดียวกับที่ `Unique` ตอบ:

```go
// duplicateField ตอบ 400 INVALID_PARAMS + fields.<field>.code = UNIQUE เมื่อชน unique index
// ส่วน error อื่นส่งต่อตามเดิม
func duplicateField(ctx core.IContext, err core.IError, field string) core.IError {
    if !repository.IsUniqueViolation(err) {
        return ctx.NewError(err, err)
    }
    v := valid.New(ctx)
    v.Must(field, "UNIQUE", false)
    return v.Error()
}
```

```go
if err := repository.New[User](c).Create(&u); err != nil {
    return duplicateField(c, err, "email")
}
```

ถ้าตารางมี unique index หลายตัว ถามได้ว่า [ชนที่ constraint ไหน](./repository-writes.md#which-constraint-refused-it)
ทั้งเรื่องพร้อม test อยู่ใน[ค่าซ้ำตอบเป็น error รายช่องเสมอ](../examples/recipes/unique-violation/README.md)

<a id="partial-update-from-a-patch"></a>

## แก้บางส่วนจาก PATCH

```go
type UpdateUserRequest struct {
    Name   *string `json:"name"`
    Status *string `json:"status"`
}

func (r *UpdateUserRequest) Valid(ctx core.IContext) core.IError {
    v := valid.New(ctx)
    // NotBlank: ไม่ส่งมา = ผ่าน, ส่ง "" มา = 400 ถ้าไม่มีมัน "" จะข้าม Length กับ In ไปเงียบๆ
    v.Str("name", r.Name).NotBlank().Length(1, 120)
    v.Str("status", r.Status).NotBlank().In("active", "suspended")
    return v.Error()
}

func UpdateUser(c core.IHTTPContext) error {
    var req UpdateUserRequest
    if err := c.BindWithValidate(&req); err != nil {
        return err
    }

    fields := map[string]any{}
    if req.Name != nil {
        fields["name"] = *req.Name
    }
    if req.Status != nil {
        fields["status"] = *req.Status
    }
    if len(fields) == 0 {
        // บอกด้วยว่าต้องส่งอะไร "bad request" เฉยๆ ไม่ช่วยให้แก้ได้
        return errmsgs.BadRequest.WithMessage("send at least one of: name, status")
    }

    repo := repository.New[User](c).Where("id = ?", c.Param("id"))
    if err := repo.Updates(fields); err != nil {
        return c.NewError(err, err)
    }

    updated, err := repo.FindOne()      // id ที่ไม่มีจริงได้ 404 จากตรงนี้ Updates ไม่ถือว่า 0 row เป็น error
    if err != nil {
        return c.NewError(err, err)
    }
    return c.JSON(http.StatusOK, updated)
}
```

::: warning
**PATCH ต้องใช้ `NotBlank()`** rule ทุกตัวยกเว้น `Required`, `NotBlank` และ normalizer มองว่า `""` คือไม่ได้ส่ง
`Length(1, 120)` จึงไม่กัน `{"name": ""}` แต่โค้ดที่เช็ก `req.Name != nil` จะเขียน `""` ลง database
:::

**pointer ใน struct ของ request** คือตัวที่แยก "ไม่ได้ส่งมา" ออกจาก "ส่งมาเป็นค่าว่าง"
field แบบ `string` บอกความต่างนี้ไม่ได้ `""` จึงกลายเป็น "ล้างชื่อทิ้ง" โดยไม่มีอะไรเตือน
(`null` กับไม่ส่งมาให้ pointer เป็น nil เหมือนกัน จึงแยกสองอย่างนี้ไม่ออก)
ส่วน **map** ตอน update คือตัวที่ทำให้ `Updates` ไม่ข้าม zero value
ดู [Writing](./repository-writes.md#updating)

<a id="soft-delete-and-restore"></a>

## Soft delete และการกู้คืน

```go
// delete
err := repository.New[Order](ctx).Where("id = ?", id).Delete()

// list, including deleted
all, err := repository.New[Order](ctx).Unscoped().FindAll()

// restore
err = repository.New[Order](ctx).Unscoped().
    Where("id = ?", id).
    Update("deleted_at", nil)

// purge, for real
err = repository.New[Order](ctx).Where("id = ?", id).HardDelete()
```

row ที่ soft delete ไปแล้วยังกินที่ใน unique index อยู่ ถ้าต้องการให้ "อีเมลนี้ใช้ใหม่ได้"
หลังลบ index ต้องเป็นแบบ partial:

```sql
CREATE UNIQUE INDEX users_email_live ON users (email) WHERE deleted_at IS NULL;
```

<a id="check-then-act-without-the-race"></a>

## Check-then-act แบบไม่เกิด race

```go
// ❌ two requests can both pass the check
u, _ := repo.FindOne("id = ?", id)
if u.Credits >= n {
    repo.Where("id = ?", id).Update("credits", u.Credits-n)
}

// ✅ the condition is in the statement, and the row count is the answer
touched, err := repo.Where("id = ? AND credits >= ?", id, n).
    Affected().Update("credits", gorm.Expr("credits - ?", n))
if err != nil {
    return err
}
if touched == 0 {
    return ctx.NewError(nil, emsgs.InsufficientCredits)
}
```

จำนวน row เปลี่ยน update แบบมีเงื่อนไขให้เป็น compare-and-swap: ในบรรดาผู้เรียกที่แย่ง credit ก้อนสุดท้ายพร้อมกัน
จะมีรายเดียวเท่านั้นที่เห็น `1`

<a id="bulk-import"></a>

## Import ข้อมูลจำนวนมาก

```go
func Import(ctx core.IContext, rows []User) core.IError {
    const batch = 500

    return repository.New[User](ctx).Transaction(func(tx *gorm.DB) error {
        users := repository.NewWithDB[User](ctx, tx)
        for i := 0; i < len(rows); i += batch {
            end := min(i+batch, len(rows))
            if err := users.CreateInBatches(rows[i:end], batch); err != nil {
                return err
            }
        }
        return nil
    })
}
```

ถ้า import ต้องข้าม row ที่เคยเห็นแล้ว ให้ database เป็นคนตัดสิน:

```go
inserted, err := repository.New[User](ctx).CreateIfNotExistsInBatches(rows, 500, "email")
```

ถ้าต้องแก้ row ที่มีอยู่แล้วด้วย ใช้ [Upsert](./repository-writes.md#upsert)

import ที่ใหญ่มาก **ไม่** ควรอยู่ใน transaction เดียว เพราะจะถือ lock ไว้ตลอดการรัน
และถ้าพังที่ row 900,000 ก็ต้องทิ้งทั้งหมด ให้ commit ทีละ batch บันทึกความคืบหน้า
และทำให้ import กลับมาทำต่อได้

<a id="streaming-an-export"></a>

## Export แบบ stream

```go
func ExportOrders(ctx core.IContext, w io.Writer, tenantID string) core.IError {
    cw := csv.NewWriter(w)
    defer cw.Flush()

    var batch []Order
    return repository.New[Order](ctx).
        Where("tenant_id = ?", tenantID).
        FindInBatches(&batch, 1000, func(tx *gorm.DB, _ int) error {
            for _, o := range batch {
                if err := cw.Write([]string{o.ID, o.Status, fmt.Sprint(o.Total)}); err != nil {
                    return err
                }
            }
            cw.Flush()
            return cw.Error()
        })
}
```

memory ที่ใช้ขึ้นกับขนาด batch ไม่ใช่ขนาดตาราง และไม่ต้องใส่ `Order` เพราะ `FindInBatches`
เดินตาม primary key ให้เอง การเรียงแบบอื่น[ทำให้ row หายหรือซ้ำ](./repository-queries.md#large-result-sets)

<a id="latest-n-per-group"></a>

## N รายการล่าสุดของแต่ละกลุ่ม

เรื่องนี้ preload ทำไม่ได้ แต่ window function ทำได้:

```go
type recentOrder struct {
    UserID string  `json:"user_id"`
    ID     string  `json:"id"`
    Total  float64 `json:"total"`
}

var rows []recentOrder
err := repository.New[Order](ctx).Raw(&rows, `
    SELECT user_id, id, total FROM (
        SELECT o.*, row_number() OVER (
            PARTITION BY user_id ORDER BY created_at DESC
        ) AS rn
        FROM orders o
        WHERE o.tenant_id = ?
    ) t
    WHERE rn <= 5`, tenantID)
```

จากนั้นจัดกลุ่มใน Go ด้วย `UserID` ใช้ query เดียวไม่ว่าจะมี user กี่คน

<a id="exists-cheaply"></a>

## เช็กว่ามีอยู่ไหมแบบไม่เปลือง

```go
ok, err := repository.New[User](ctx).Where("email = ?", email).Exists()
```

`Exists` คือ `COUNT` จึงต้องอ่าน index entry ของทุก row ที่ตรงเงื่อนไข กับ column ที่ unique ไม่มีอะไรต้องห่วง
แต่ถ้าเงื่อนไขตรงได้เป็นแสน row และคำตอบที่ต้องการมีแค่ "มีอย่างน้อยหนึ่ง" ให้อ่านแถวเดียวแทน:

```go
_, err := repository.New[Order](ctx).Select("id").Take("user_id = ?", userID)
if err != nil && !errors.Is(err, errmsgs.NotFound) {
    return ctx.NewError(err, err)
}
hasOrders := err == nil
```

`Limit(1).Exists()` ไม่ช่วย เพราะ `LIMIT` ใช้หลัง `count(*)` นับครบแล้ว
([Counting](./repository-queries.md#counting))

<a id="reusable-scopes-worth-having"></a>

## Scope ที่ควรมีไว้ใช้ซ้ำ

```go
package scopes

func Active(db *gorm.DB) *gorm.DB {
    return db.Where("status = ?", "active")
}

func OfTenant(id string) func(*gorm.DB) *gorm.DB {
    return func(db *gorm.DB) *gorm.DB { return db.Where("tenant_id = ?", id) }
}

func CreatedBetween(from, to time.Time) func(*gorm.DB) *gorm.DB {
    return func(db *gorm.DB) *gorm.DB {
        return db.Where("created_at >= ? AND created_at < ?", from, to)
    }
}

// ให้ % และ _ ที่ผู้ใช้พิมพ์เป็นตัวอักษรธรรมดา ไม่ใช่ wildcard ใช้ ! เป็นตัว escape
// เพราะ \ ต้องเขียนไม่เหมือนกันใน mysql กับ postgres
var likeEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// Search หาคำแบบไม่สนตัวพิมพ์ใน cols ตัวใดตัวหนึ่ง ใช้ได้ทั้ง postgres, mysql และ sqlite
func Search(q string, cols ...string) func(*gorm.DB) *gorm.DB {
    return func(db *gorm.DB) *gorm.DB {
        q = strings.TrimSpace(q)
        if q == "" || len(cols) == 0 {
            return db
        }
        like := "%" + likeEscaper.Replace(q) + "%"
        conds := db.Session(&gorm.Session{NewDB: true})
        for _, col := range cols {
            conds = conds.Or("LOWER("+col+") LIKE LOWER(?) ESCAPE '!'", like)
        }
        return db.Where(conds)      // วงเล็บครอบ OR ทั้งก้อน เงื่อนไข tenant จึงไม่หลุด
    }
}
```

```go
repo.Scopes(scopes.Active, scopes.OfTenant(id), scopes.Search(q, "name", "email"))
```

ที่ไม่ใช้ `ILIKE` เพราะมีแค่ postgres เทสที่รันบน sqlite จะเจอ syntax error ส่วน `LOWER(...) LIKE` ได้ผลเหมือนกัน
ทั้งสองที่ (`LOWER` ของ sqlite ย่อเฉพาะ a-z ภาษาไทยไม่มีตัวพิมพ์ใหญ่เล็กจึงไม่กระทบ) ถ้าตารางใหญ่จนต้องมี index
บน postgres ให้สร้าง trigram index บน `LOWER(name)` ให้ตรงกับที่ query เขียน

ชื่อ column ใน `Search` ต้องมาจากโค้ดของเราเอง ห้ามมาจาก request เด็ดขาด
scope ที่เอาชื่อ column จากผู้เรียกไปต่อเข้า SQL ก็คือ injection ที่อ้อมกว่าเดิมนิดหน่อย

<a id="a-service-that-is-easy-to-test"></a>

## Service ที่ test ง่าย

ให้พึ่ง interface แคบๆ ไม่ใช่ `*Repo[M]`:

```go
type Users interface {
    repository.Reader[User]
    repository.Writer[User]
}

type UserService struct {
    users Users
}

func NewUserService(ctx core.IContext) *UserService {
    return &UserService{users: repository.New[User](ctx)}
}

func (s *UserService) Suspend(id string) core.IError {
    u, err := s.users.FindOne("id = ?", id)
    if err != nil {
        return err
    }
    if u.Status == "suspended" {
        return nil                       // already done — not an error
    }
    // FindOne ไม่ได้ทิ้งเงื่อนไขไว้ใน s.users ต้องใส่ Where อีกครั้ง
    return s.users.Where("id = ?", id).Updates(map[string]any{"status": "suspended"})
}
```

ลืม `Where` แล้ว GORM ไม่ยอมแก้ทั้งตาราง แต่คืน 500 `DATABASE_ERROR` (`WHERE conditions required`)

ดู [Repository testing](./repository-testing.md) ว่าใน test ควรส่งอะไรเข้าไปแทน
และดู [Service errors](./service-errors.md) เรื่องค่า error

<a id="where-the-query-belongs"></a>

## Query ควรอยู่ตรงไหน

| วางไว้ที่ | เมื่อ |
|---|---|
| ใน handler | เป็น chain เดียว และ endpoint นี้เป็นผู้เรียกรายเดียว |
| ใน method ของ service | มี logic รอบ query หรือมีผู้เรียกสองราย |
| ใน scope | เงื่อนไขเดียวกันโผล่ในหลาย query |
| ใน raw SQL | รูปแบบไม่เข้ากับ builder เช่น window, CTE, recursive query |

สิ่งที่ไม่ควรทำคือกระจายเงื่อนไขของ entity เดียวไว้ใน handler เก้าตัว พอกติกาเปลี่ยนครั้งแรก
("user ที่ถูกระงับให้นับว่าไม่ active") ตัวที่ไม่มีใครนึกถึงก็คือบั๊ก
