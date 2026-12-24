# Pagination

`Pagination` ยิง query สองครั้ง คือ `COUNT` กับหน้าข้อมูลแบบ `LIMIT`/`OFFSET`
แล้วคืนทั้งคู่มาในผลลัพธ์ก้อนเดียวที่มี type ชัดเจน

```go
page, err := repository.New[User](ctx).
    Where("status = ?", "active").
    Order("created_at desc").
    Pagination(c.GetPageOptions())
```

```go
type Page[T any] struct {
    Items   []T      `json:"items"`
    Total   int64    `json:"total"`      // rows matching the query
    Count   int64    `json:"count"`      // rows in this page
    Page    int64    `json:"page"`
    Limit   int64    `json:"limit"`
    Q       string   `json:"q,omitempty"`
    OrderBy []string `json:"order_by,omitempty"`
}
```

`Page[T]` marshal เป็น JSON ได้ตรงๆ endpoint ที่คืน list จึงเขียนบรรทัดเดียวจบ:

```go
func List(c core.IHTTPContext) error {
    page, err := repository.New[User](c).
        Where("tenant_id = ?", c.GetUser().ID).
        Pagination(c.GetPageOptions())
    if err != nil {
        return err
    }
    return c.JSON(http.StatusOK, page)
}
```

<a id="from-the-request"></a>

## รับค่าจาก request

`c.GetPageOptions()` อ่านค่าจาก query string:

```
GET /users?page=2&limit=20&q=ann&order_by=created_at desc
```

```go
type PageOptions struct {
    Q       string
    Limit   int64
    Page    int64
    OrderBy []string
}
```

ค่าที่เกินช่วงจะถูกปรับให้อยู่ในช่วง จึงไม่มี request ไหนขอทั้งตารางได้:

| | Default | Max |
|---|---|---|
| `limit` | 30 (`core.PageLimitDefault`) | 10000 (`core.PageLimitMax`) |
| `page` | 1 | — |

`limit` ที่ส่งมา 50000 จะเหลือ 10000 ส่วน `page` ที่เป็น 0 หรือ -3 จะกลายเป็น 1

เพดานสูงแบบนี้โดยตั้งใจ บาง endpoint เป็น data API ที่ผู้เรียกดึงข้อมูลทั้งชุดใน request เดียว ไม่ได้ไล่ทีละหน้า
ถ้าบีบให้เหลือเลขน้อยๆ จะได้หน้าที่ข้อมูลไม่ครบ โดยไม่มี error และไม่มีอะไรใน log
ผู้เรียกแค่เห็นข้อมูลน้อยกว่าที่ขอแบบเงียบๆ `PageLimitMax` มีไว้จำกัดกรณีที่แย่ที่สุด
ไม่ได้บอกใบ้ว่า response หนึ่งควรมีข้อมูลเท่าไหร่

endpoint ที่อยากได้เพดานต่ำกว่าของ framework ให้กำหนดเอง:

```go
opts := c.GetPageOptions()
if opts.Limit > 200 {
    opts.Limit = 200
}
```

## Ordering

`order_by` เป็นรายการคั่นด้วย comma แต่ละตัวคือ column ตามด้วยทิศทาง ซึ่งจะใส่หรือไม่ใส่ก็ได้
**ทิศทาง default คือ `desc`** ไม่ใช่ `asc`:

```
?order_by=created_at            → ORDER BY created_at desc
?order_by=name asc              → ORDER BY name asc
?order_by=status asc,created_at → ORDER BY status asc, created_at desc
```

รูปแบบวงเล็บของ v1 ก็ยังรับ และใช้ปนกับแบบข้างบนได้
client ที่ส่ง `asc(name)` อยู่แล้วจึงได้ลำดับเดิมเมื่อมาเรียก v2:

```
?order_by=asc(name)             → ORDER BY name asc
?order_by=desc(xxx),yyy asc     → ORDER BY xxx desc, yyy asc
```

ชื่อฟังก์ชันอื่นที่ไม่ใช่ `asc` ถือเป็น `desc` ทั้งหมดเหมือนใน v1: `abc(name)` จะเรียง `name` จากมากไปน้อย
แทนที่จะ error

ลำดับที่มากับ request จะถูก **ต่อท้าย** `Order` ที่มีอยู่บน chain แล้ว `Order` บน chain จึงมาก่อนเสมอ
ส่วนของ request มีผลแค่ตัดสินแถวที่ค่าเท่ากัน:

```go
// the caller cannot change this ordering — it is fixed by the endpoint
repository.New[User](ctx).Order("created_at desc").Pagination(opts)

// the caller controls it; the default applies only when order_by is absent
opts := c.GetPageOptions()
page, err := repository.New[User](ctx).
    Pagination(opts.DefaultOrder("created_at desc", "id desc"))
```

`DefaultOrder` คืน `PageOptions` ตัวใหม่ ของเดิมไม่ถูกแก้ และเรียกบน `nil` ได้

ให้เรียงด้วยค่าที่ไม่ซ้ำ หรืออย่างน้อยมีค่าที่ไม่ซ้ำเป็นตัวตัดสินเมื่อเท่ากัน แถวสองแถวที่ `created_at` เท่ากัน
ไม่มีลำดับที่แน่นอนระหว่างหน้า แถวเดียวกันอาจโผล่ทั้งในหน้า 1 และหน้า 2 หรือไม่โผล่ในหน้าไหนเลย:

```go
opts.DefaultOrder("created_at desc", "id desc")
```

<a id="allowlisting-what-can-be-sorted"></a>

### จำกัดว่าเรียงตามอะไรได้บ้าง

`order_by` กลายเป็น SQL `ORDER BY` จริงๆ — GORM ส่ง string นี้ให้ driver ตรงๆ
framework จึงกันไว้สองชั้น

**ชั้นแรก มีให้เสมอ:** ค่าที่ไม่ใช่ชื่อ column (identifier ธรรมดา หรือ
`table.column`) ถูกทิ้งทั้งอัน ทั้งใน `GetPageOptions` และ
`GetPageOptionsWithAllowed` — subquery, function call, statement ที่สองจึงเข้าไม่ได้

```
?order_by=id;DROP TABLE users   → ทิ้ง
?order_by=(SELECT 1)            → ทิ้ง
?order_by=users.created_at asc  → ORDER BY users.created_at asc
```

**ชั้นที่สอง ต้องเขียนเอง:** ชั้นแรกยังยอมให้ sort ด้วย column จริงทุกตัว รวมถึงตัวที่
endpoint ไม่ได้ตั้งใจเปิด บอกชื่อที่อนุญาตด้วย allowlist บนทุก endpoint ที่ client
เข้าถึงได้ — column ที่ไม่อยู่ในลิสต์ถูกทิ้งเงียบๆ ไม่ reject เพื่อให้ bookmark เก่ายัง
เปิดได้:

```go
opts := c.GetPageOptionsWithAllowed("created_at", "name", "status")
page, err := repository.New[User](c).Pagination(opts)
```

`GetPageOptionsWithAllowed()` ที่ไม่บอกชื่อ column เลย = **ไม่อนุญาตให้ client เรียงอะไรเลย**
(`order_by` ถูกทิ้งทั้งหมด) ถ้าตั้งใจให้เรียงด้วย column จริงทุกตัวให้ใช้ `GetPageOptions()`

`GetPageOptions` เปล่าๆ เหมาะกับ internal caller และ endpoint ที่ fix ลำดับไว้แล้ว

**ถ้าเซ็ต `PageOptions.OrderBy` เอง ทั้งสองชั้นถูกข้าม** — GORM ได้ string อะไรก็ส่งต่อ
ให้ driver อันนั้น ลำดับที่มาจากที่อื่นนอกจาก query string หรือที่ผ่านการแปลงมาก่อน
ให้ส่งผ่าน `core.ParseOrderBy` เอง:

```go
opts := c.GetPageOptions()
opts.OrderBy = core.ParseOrderBy(rewritten, []string{"created_at", "name"})
```

## Searching

`Q` ติดมากับ `PageOptions` และถูกส่งกลับไปในผลลัพธ์ด้วย แต่ไม่มีอะไรเอาไปใช้ค้นให้
เพราะ "ค้นหา" หมายถึงอะไรเป็นเรื่องที่ endpoint ตัดสินใจเอง:

```go
opts := c.GetPageOptions()

repo := repository.New[User](c).Where("tenant_id = ?", tenantID)
if opts.Q != "" {
    repo = repo.Scopes(scopes.Search(opts.Q, "name", "email"))
}
page, err := repo.Pagination(opts)
```

`scopes.Search` อยู่ใน [Recipes](./repository-recipes.md#reusable-scopes-worth-having) มัน escape `%` กับ `_`
ให้ และใช้ได้ทั้ง postgres และ sqlite ที่เทสรันอยู่ (ถ้าเขียนเองด้วย `ILIKE` เทสบน sqlite จะพัง)

`LIKE '%…%'` ใช้ B-tree index ธรรมดาไม่ได้ กับข้อมูลไม่กี่พันแถวถือว่าพอไหว แต่กับไม่กี่ล้านแถวคือเลือกเครื่องมือผิด
ขั้นถัดไปคือ trigram index (`pg_trgm`) หรือ column แบบ full-text ไม่ใช่เพิ่ม `LIMIT`

<a id="paginating-something-that-is-not-a-model"></a>

## แบ่งหน้าข้อมูลที่ไม่ใช่ model

`core.Paginate` ใช้กับ `*gorm.DB` ตัวไหนก็ได้ projection หรือ query ที่ join มาจึงแบ่งหน้าได้แบบเดียวกัน:

```go
type row struct {
    ID    string `json:"id"`
    Email string `json:"email"`
    Total int64  `json:"total"`
}

var rows []row
q := ctx.DB().Table("users").
    Select("users.id, users.email, count(orders.id) as total").
    Joins("LEFT JOIN orders ON orders.user_id = users.id").
    Group("users.id, users.email")

page, err := core.Paginate(q, &rows, c.GetPageOptions())
```

ถ้า list ไม่ได้มาจาก `*gorm.DB` เลย เช่น มาจาก search index, API ภายนอก หรือหลายแหล่งที่เอามาต่อกัน
ให้สร้างหน้าเองด้วย `core.NewPage` โดยส่ง options ตัวที่ใช้แบ่งหน้าเข้าไปด้วย
response จึงรายงาน `limit` และ `page` ที่ปรับให้อยู่ในช่วงแล้ว ตรงกับค่าที่ query ควรใช้:

```go
hits, total, err := search.Query(opts.Q, opts.Page, opts.Limit)
if err != nil {
    return ctx.NewError(err, errmsgs.InternalServerError)
}
return c.JSON(http.StatusOK, core.NewPage(hits, total, opts))
```

`total` คือจำนวนของผลลัพธ์ทั้งหมด ส่วน `Count` นับจาก items ให้เอง

<a id="returning-a-response-type-instead-of-the-model"></a>

## คืน response type แทน model

`core.MapPage` แปลง `Page[T]` เป็น `Page[R]` โดยเก็บ metadata ของการแบ่งหน้าไว้ครบ
client จึงไม่เคยเห็น model ที่ query มา:

```go
page, err := repository.New[User](c).Pagination(c.GetPageOptions())
if err != nil {
    return err
}
return c.JSON(http.StatusOK, core.MapPage(page, func(u User) UserResponse {
    return UserResponse{ID: u.ID, Name: u.Name}
}))
```

v1 เรียกตัวนี้ว่า `repository.MapPaginatedItems` ใน v2 ย้ายมาอยู่ใน `core` ข้างๆ type `Page` ที่มันแปลง
และใช้กับ page จาก Mongo ได้ดีเท่ากับ page จาก SQL

<a id="the-cost-of-offset"></a>

## ราคาของ `OFFSET`

`OFFSET 100000` ทำให้ database ต้องไล่อ่านแสนแถวแล้วทิ้งทั้งหมด ส่วน `COUNT` ต้อง scan ทุกแถวที่ตรงเงื่อนไข
กับตารางในหน้า admin ถือว่ารับได้ แต่ endpoint ที่โหลดหนัก หรือ export ที่ไล่ไปหน้าลึกๆ ให้ใช้ keyset แทน:

```go
// "give me the 20 after this one"
list, err := repository.New[User](ctx).
    Where("(created_at, id) < (?, ?)", cursor.CreatedAt, cursor.ID).
    Order("created_at desc, id desc").
    Limit(20).
    FindAll()
```

การแบ่งหน้าแบบ keyset ใช้เวลา O(limit) ไม่ว่าจะลึกแค่ไหน และลำดับนิ่งแม้มีแถวใหม่ insert เข้ามา
สิ่งที่เสียไปคือกระโดดไปหน้าที่ *N* ตรงๆ ไม่ได้ ซึ่งผู้เรียกส่วนใหญ่ก็ไม่ได้ใช้อยู่แล้ว

## MongoDB

ฝั่ง Mongo คืน `core.Page[T]` ตัวเดียวกัน ย้าย collection ไปแล้วรูปร่างของ handler จึงไม่เปลี่ยน:

```go
page, err := mongorepo.New[User](ctx).Eq("status", "active").
    Pagination(c.GetPageOptions())
```

ดู [Mongo repository → การแบ่งหน้า](./mongo-repository-queries.md#counting-plucking-paging-streaming)
