# ทดสอบโค้ดที่ใช้ repository

มีสามระดับ และโค้ดส่วนใหญ่เหมาะกับระดับกลาง

| ระดับ | Backend | พิสูจน์อะไร |
|---|---|---|
| แทนที่ interface | ไม่มี | *logic* ที่อยู่รอบ query |
| รัน query | sqlite ใน memory | query compile ผ่านและคืนผลตามที่คาด |
| รัน query | postgres จริง + migration จริง | schema, constraint และ dialect ตรงกัน |

<a id="substituting-the-repository"></a>

## แทนที่ repository ด้วยของปลอม

`Reader[M]` กับ `Writer[M]` มีไว้เพื่อให้ test service ได้โดยไม่ต้องมี database เลย:

```go
type Users interface {
    repository.Reader[User]
    repository.Writer[User]
}

type UserService struct{ users Users }
```

```go
type fakeUsers struct {
    repository.Reader[User]      // embedded: anything not implemented panics
    repository.Writer[User]

    found   *User
    findErr core.IError
    updated any
}

func (f *fakeUsers) FindOne(conds ...any) (*User, core.IError) {
    return f.found, f.findErr
}

func (f *fakeUsers) Updates(values any) core.IError {
    f.updated = values
    return nil
}

func TestSuspendIsIdempotent(t *testing.T) {
    f := &fakeUsers{found: &User{ID: "1", Status: "suspended"}}
    svc := &UserService{users: f}

    require.NoError(t, svc.Suspend("1"))
    require.Nil(t, f.updated, "an already-suspended user should not be written")
}
```

**embed interface แทนที่จะ implement ให้ครบ** คือเทคนิคที่ควรจำไปใช้: method ที่ test ไม่ได้ implement
จะ panic ให้เห็นชัดๆ แทนที่จะคืน zero value แล้วทำให้ assertion ผ่านด้วยเหตุผลที่ผิด

ใช้วิธีนี้กับ logic ที่แตกแขนง การแปลง error และ guard clause **อย่า** ใช้ test ตัว query เอง
เพราะ fake บอกไม่ได้ว่า SQL ถูกหรือเปล่า

<a id="running-against-sqlite"></a>

## รันกับ sqlite

ชุดที่เร็ว `coretest` สร้าง `App` ที่มี database ใน memory ให้
เส้นทางของ repository จึงรันจริงทั้งเส้น:

```go
func TestFindsActiveUsers(t *testing.T) {
    ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&User{}, &Order{}))

    seed(t, ctx,
        User{ID: "1", Email: "a@b.com", Status: "active"},
        User{ID: "2", Email: "c@d.com", Status: "suspended"},
    )

    got, err := repository.New[User](ctx).Where("status = ?", "active").FindAll()
    require.NoError(t, err)
    require.Len(t, got, 1)
    require.Equal(t, "1", got[0].ID)
}
```

แต่ละ test ได้ database ของตัวเอง จึงไม่ต้องล้างอะไรระหว่าง test และรันแบบ parallel ได้
ดู [Testing: Database](./testing-database.md) เรื่อง option ทั้งหมดและวิธีสร้าง schema

<a id="what-sqlite-will-not-catch"></a>

### สิ่งที่ sqlite จับไม่ได้

::: warning
sqlite ไม่มี `ILIKE` ไม่มี type UUID และ `AutoMigrate` สร้าง schema จาก **struct** ไม่ใช่จาก migration
index หรือ constraint ที่เขียนไว้แค่ในไฟล์ migration จึงไม่มีอยู่ในเทสเลย ชุด test ที่เคยรันกับ sqlite อย่างเดียว
จะผ่านทั้งที่ postgres ปฏิเสธเพราะผิด constraint
:::

| เขียนไว้สำหรับ postgres | บน sqlite |
|---|---|
| `ILIKE` | syntax error ใช้ [scope `Search`](./repository-recipes.md#reusable-scopes-worth-having) ที่รันได้ทั้งคู่ |
| partial unique index | sqlite รองรับ แต่ `AutoMigrate` สร้างให้เฉพาะเมื่อประกาศไว้ใน tag เช่น `gorm:"uniqueIndex:users_email_live,where:deleted_at IS NULL"` ตัวที่อยู่แค่ใน migration จะหายไปเงียบๆ |
| `now() AT TIME ZONE` | ไม่มี function นี้ |
| `ON CONFLICT (…) WHERE …` | ใช้ได้ แต่ต้องมี partial index ที่ตรงกันอยู่จริง (ดูแถวบน) |
| `FOR UPDATE` | รับไว้แต่ไม่มีความหมาย เพราะ writer ต้องต่อแถวทีละรายอยู่แล้ว |

สรุปคือใช้ sqlite ในรอบที่รันระหว่างเขียนโค้ด และรันกับ postgres ก่อน push

<a id="running-against-postgres"></a>

## รันกับ postgres

```sh
make test-integration
```

```go
func options(extra ...coretest.Option) []coretest.Option {
    return append([]coretest.Option{
        coretest.WithAutoMigrate(allModels()...),   // sqlite: fast
        coretest.WithMigrations(migrationsDir()),   // postgres: the real schema
    }, extra...)
}
```

`WithMigrations` คือสิ่งที่ทำให้รอบ postgres คุ้มที่จะรัน เพราะมันใช้
**SQL ชุดเดียวกับที่ production รัน** ถ้าโค้ดผิด constraint ก็จะพังตรงนี้ ไม่ใช่ไปพังที่ staging
ถ้าไม่ใส่ เท่ากับกำลัง test schema ที่ไม่มีใคร deploy

สิ่งที่ต้อง test บน postgres:

- unique constraint และ check constraint รวมถึง error ที่โค้ดแปลงออกมา
- partial index และการห้ามค่าซ้ำเมื่อใช้ soft delete
- `ILIKE`, full-text search, window function, CTE
- `FOR UPDATE` และทุกเรื่องที่เกี่ยวกับหลาย writer พร้อมกัน
- ตัว migration เอง

<a id="testing-a-transaction"></a>

## ทดสอบ transaction

มีสองเรื่องที่ควร assert คือ **commit ครบทุกอย่าง** และ **rollback ครบทุกอย่าง**:

```go
func TestTransferRollsBackOnFailure(t *testing.T) {
    ctx := coretest.NewContext(t,
        coretest.WithAutoMigrate(&Account{}, &Entry{}),
        coretest.WithoutDefaultTransaction(),
    )

    seed(t, ctx, Account{ID: "a", Balance: 100}, Account{ID: "b", Balance: 0})

    err := Transfer(ctx, "a", "b", 500)     // more than the balance
    require.Error(t, err)

    // nothing moved, and no entry was written
    a, _ := repository.New[Account](ctx).FindOne("id = ?", "a")
    require.EqualValues(t, 100, a.Balance)

    n, _ := repository.New[Entry](ctx).Count()
    require.Zero(t, n)
}
```

test นี้จับความผิดพลาดที่เจอบ่อย: มีการเขียนที่ใช้ `ctx.DB()` แทน `tx` จึงรอดจาก rollback ไปได้
จะเห็นก็ต่อเมื่อ assert ที่ตาราง *อื่น* ด้วย ไม่ใช่แค่ตารางที่พัง

```go
func TestTransferCommits(t *testing.T) {
    // ... seed ...
    require.NoError(t, Transfer(ctx, "a", "b", 40))

    a, _ := repository.New[Account](ctx).FindOne("id = ?", "a")
    b, _ := repository.New[Account](ctx).FindOne("id = ?", "b")
    require.EqualValues(t, 60, a.Balance)
    require.EqualValues(t, 40, b.Balance)

    n, _ := repository.New[Entry](ctx).Count()
    require.EqualValues(t, 2, n)
}
```

### Concurrency

พฤติกรรมของ lock ต้อง test กับ postgres เพราะ sqlite ให้ writer ทำทีละราย
test ของ `FOR UPDATE` จึงผ่านบน sqlite ไม่ว่าจะได้ lock จริงหรือไม่:

```go
//go:build integration

func TestConcurrentWithdrawalsDoNotOverdraw(t *testing.T) {
    // ... postgres app, account with 100 ...

    var wg sync.WaitGroup
    errs := make([]error, 10)
    for i := range errs {
        wg.Add(1)
        go func(i int) {
            defer wg.Done()
            errs[i] = Withdraw(ctx, "a", 20)
        }(i)
    }
    wg.Wait()

    var ok int
    for _, err := range errs {
        if err == nil {
            ok++
        }
    }
    require.Equal(t, 5, ok, "exactly five withdrawals of 20 fit in 100")

    a, _ := repository.New[Account](ctx).FindOne("id = ?", "a")
    require.EqualValues(t, 0, a.Balance)
}
```

test นี้พังให้เห็นชัดกับโค้ดที่อ่าน ตัดสินใจ แล้วค่อยเขียน และผ่านกับโค้ดที่ใส่เงื่อนไขไว้ใน statement
ดู [Check-then-act](./repository-recipes.md#check-then-act-without-the-race)

<a id="asserting-on-the-queries-not-the-rows"></a>

## Assert ที่จำนวน query ไม่ใช่ที่ row

บางครั้งสิ่งที่ต้อง test คือมี query รันไป *กี่ครั้ง* เช่น กันไม่ให้ N+1 กลับมา
ให้เปิด SQL log แล้วนับ:

```sh
APP_DB_LOG_LEVEL=info go test -run TestListOrders -v ./...
```

เรื่องนี้ไม่มี helper สำหรับ assert ให้ แค่อ่าน log หนึ่งครั้งตอนเขียน endpoint
และอีกครั้งตอนที่มันเริ่มช้า ก็จับได้เกือบทั้งหมด ดู [Query logging](./database-logging.md)

## Seeding

ทำให้เรียบง่ายและตรงไปตรงมา helper ที่ insert แล้วสั่งให้ test fail เมื่อมี error ก็พอแล้ว:

```go
func seed[T core.IModel](t *testing.T, ctx core.IContext, rows ...T) {
    t.Helper()
    for i := range rows {
        require.NoError(t, repository.New[T](ctx).Create(&rows[i]))
    }
}
```

fixture กลางที่ทุก test พึ่งพา สุดท้ายจะกลายเป็นของที่ไม่มีใครกล้าแก้
ให้แต่ละ test สร้างเฉพาะ row ที่ตัวเอง assert จะดีกว่า ดู [Fixtures](./testing-fixtures.md)
