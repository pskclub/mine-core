# Connections & configuration

connection เปิดครั้งเดียวตอน startup แล้วลงทะเบียนไว้บน `App` ไม่มีการเปิดใหม่ในแต่ละ request
การเปิดต่อ request คือบั๊กของ v1 และเป็นเหตุผลที่ `IContext.Close()` ไม่มีแล้ว

```go
func main() {
    env, err := core.NewEnv()
    if err != nil {
        panic(err)
    }

    db, err := core.NewDatabase(env)
    if err != nil {
        panic(err)          // a misconfigured database is a boot failure
    }

    app, err := core.NewApp(env, core.WithSQL("default", db))
    if err != nil {
        panic(err)
    }
    defer app.Shutdown(context.Background())
    // ...
}
```

`NewDatabase` ต่อ database ทันทีที่เรียก รหัสผ่านผิดจึงเป็น error ตั้งแต่ตอน boot
แทนที่จะเป็น 500 ใน request แรกที่บังเอิญต้องใช้ database

## Drivers

รองรับ **postgres**, **mysql**, **sqlserver** และ **oracle** โดยเลือก driver จาก `DB_DRIVER`
หรือเดาจาก scheme ของ connection string:

| Scheme | Driver | `DB_DRIVER` |
|---|---|---|
| `postgres://`, `postgresql://` | postgres | `postgres` |
| `mysql://` | mysql | `mysql` |
| `sqlserver://`, `mssql://` | SQL Server | `sqlserver` |
| `oracle://` | Oracle | `oracle` |

sqlite ใช้ได้ในเทสต์ผ่าน [`coretest`](./testing.md) ไม่ใช่ผ่าน `NewDatabase` — schema
ที่ deploy จริงไม่เคยเป็น sqlite

### SQL Server

```sh
DB_DRIVER=sqlserver
DB_HOST=mssql DB_PORT=1433 DB_NAME=app DB_USER=sa DB_PASSWORD='p@ss/word'
```

รหัสผ่านถูก escape ผ่าน userinfo ของ URL ตัวที่มี `@` หรือ `/` (ซึ่งรหัสผ่านที่ generate
มามักมี) จึงไม่ทำให้ DSN แตกผิดที่

### Oracle

```sh
DB_DRIVER=oracle
DB_HOST=oracle DB_PORT=1521      # 1521 คือ default ไม่ต้องใส่ก็ได้
DB_NAME=ORCLPDB1                 # service name
DB_SID=ORCL                      # ใส่เมื่อเชื่อมด้วย SID แทน service name
DB_USER=app DB_PASSWORD=secret
```

Oracle ตั้งชื่อ **service** หรือ **SID** ไม่ใช่ database: `DB_NAME` คือ service name,
`DB_SID` คือ SID

<a id="configuring-the-dsn"></a>

## ตั้งค่า DSN

มีสองแบบ ถ้าใส่แบบแรก แบบแรกชนะทั้งหมด:

```sh
# 1. one URI — every other DB_* field is ignored
DB_CONNECTION_STRING=postgres://user:pass@host:5432/mydb?sslmode=disable

# 2. discrete fields
DB_DRIVER=postgres
DB_HOST=localhost
DB_PORT=5432
DB_NAME=mydb
DB_USER=app
DB_PASSWORD=secret
DB_SSLMODE=disable        # postgres only
```

ใช้ URI เมื่อ DSN ต้องมี option ที่ field แยกไม่รองรับ เช่น connection timeout, search path หรือ client certificate
ใช้ field แยกเมื่อฝั่ง deploy เตรียมค่าแยกกันอยู่แล้ว (เช่น Kubernetes secret หนึ่งตัวต่อหนึ่งค่า)
เพราะการเอามาประกอบเป็น URI มีแต่เพิ่มจุดที่จะ quote ผิด

> URI แบบ `mysql://…` จะถูกแปลงเป็น Go DSN ตามที่ driver ของ mysql ต้องการ
> (`user:pass@tcp(host:port)/db`) และเติม `parseTime=True`, `charset=utf8mb4` กับ
> `loc=UTC` ให้ถ้ายังไม่มี `parseTime` สำคัญ เพราะถ้าไม่มี column ที่เป็น
> `time.Time` จะ scan ออกมาเป็น `[]byte`

key ทั้งหมดพร้อมค่า default อยู่ใน [Configuration → Database](./env.md#database-sql)

<a id="the-pool"></a>

## Connection pool

ขนาด pool **ไม่ใช่** environment key แต่เป็น option ของ `NewDatabase` เพราะตัวเลขที่เหมาะขึ้นกับว่า process นั้นทำอะไร
(API ที่รับ 200 request พร้อมกัน กับ cron worker ที่รันทีละ query ไม่ควรใช้ pool ขนาดเดียวกัน)
ไม่ได้ขึ้นกับว่ารันอยู่บน environment ไหน:

```go
db, err := core.NewDatabase(env,
    core.WithMaxOpenConns(50),                 // default 20
    core.WithMaxIdleConns(10),                 // default 5
    core.WithConnMaxLifetime(30*time.Minute),  // default 1h
)
```

| Option | จำกัดอะไร | ถ้าตั้งผิด |
|---|---|---|
| `WithMaxOpenConns` | จำนวน connection ที่ process นี้ถือพร้อมกันได้ | สูงไป: *N* replica รวมกันใช้ `max_connections` ของ server จนหมด / ต่ำไป: request ต่อคิวรอกันเอง |
| `WithMaxIdleConns` | จำนวน connection ที่เปิดค้างไว้ตอนว่าง | ต่ำไป: service ที่โหลดมาเป็นช่วงๆ ต้องต่อใหม่ตลอด |
| `WithConnMaxLifetime` | ใช้ connection หนึ่งซ้ำได้นานแค่ไหน | นานไป: connection อยู่เลย failover หรือ idle timeout ของ proxy แล้ว query ที่ไปเจอเป็นตัวแรกก็พัง |

เลขที่ควรคิดไว้สักครั้ง: `MaxOpenConns × replicas` ต้องต่ำกว่าเพดาน connection ของ server แบบเหลือๆ
เผื่อที่ให้ migration, service อื่น และคนที่เปิด `psql` เข้าไปด้วย

## Named connections

ลงทะเบียนได้เท่าที่ service ต้องใช้ `"default"` คือตัวที่ `ctx.DB()` คืนมา ที่เหลือเรียกผ่าน `ctx.DBS(name)`:

```go
primary, _ := core.NewDatabase(env)   // from DB_*

// a second connection is a second *gorm.DB — NewDatabase reads one set of
// DB_* keys, so anything else is opened directly
replica, _ := gorm.Open(postgres.Open(env.String("DB_REPLICA_CONNECTION_STRING")),
    &gorm.Config{NowFunc: func() time.Time { return time.Now().UTC() }})

app, _ := core.NewApp(env,
    core.WithSQL("default", primary),
    core.WithSQL("readonly", replica),
)
```

`env.String` อ่าน key ไหนก็ได้ที่ไม่ได้อยู่ใน `ENVConfig` การมี DSN ที่สองจึงไม่ต้องแก้ framework
ดู [Configuration](./env.md)

```go
ctx.DB()                 // primary
ctx.DBS("readonly")      // the replica
repository.NewWithDB[User](ctx, ctx.DBS("readonly")).FindAll()
```

ข้อมูลที่อ่านจาก replica จะ **ตามหลัง** primary อยู่ ใช้กับรายงานได้ แต่ผิดสำหรับงานแบบ "สร้างแล้วอ่านกลับทันที"
ให้เลือกปลายทางจากว่าผู้เรียกรับข้อมูลเก่าได้ไหม ไม่ใช่จากว่า statement นั้นเป็น `SELECT` หรือเปล่า

::: warning
**ชื่อที่ไม่เคยลงทะเบียนไม่ได้พังให้เห็นเสมอไป** `ctx.DBS("readnoly")` คืน `nil` ใช้ GORM ตรงๆ จะ panic
แต่ `repository.NewWithDB[User](ctx, nil)` **ใช้ connection `default` แทนเงียบๆ** รายงานที่ตั้งใจให้อ่านจาก replica
จึงไปรันบน primary โดยไม่มี error ให้เช็กเองก่อน:

```go
replica := ctx.DBS("readonly")
if replica == nil {
    return core.New(500, "INVALID_CONFIG", `no "readonly" connection registered`)
}
```
:::

## Health checks

```go
sqlDB, err := ctx.DB().DB()
if err == nil {
    err = sqlDB.PingContext(ctx)
}
```

ใช้ใน readiness probe ไม่ใช่ liveness probe: ถ้า database ติดต่อไม่ได้ชั่วครู่
สิ่งที่ควรเกิดคือหยุดส่ง traffic เข้า pod ไม่ใช่ restart pod

## Shutdown

`app.Shutdown(ctx)` ปิด pool ที่ได้รับมา หลังจาก HTTP server หยุดรับ request และงานที่ค้างอยู่ทำเสร็จหมดแล้ว
การส่ง `*gorm.DB` ให้ `core.WithSQL` คือการยกหน้าที่ปิดให้ App ไปด้วย อย่าปิดเองซ้ำ

```go
defer app.Shutdown(context.Background())
```

<a id="using-a-connection-the-framework-did-not-open"></a>

## ใช้ connection ที่ framework ไม่ได้เปิดให้

`core.WithSQL` รับ `*gorm.DB` ตัวไหนก็ได้ service ที่มี dialector หรือ plugin ของตัวเอง
หรือมี `*sql.DB` อยู่แล้ว ก็ใส่ตัวนั้นแทนได้เลย:

```go
gdb, _ := gorm.Open(postgres.New(postgres.Config{Conn: existingSQLDB}), &gorm.Config{})
app, _ := core.NewApp(env, core.WithSQL("default", gdb))
```

SQL logger ของ framework และ `NowFunc` แบบ UTC ถูกตั้งไว้ใน `NewDatabase`
connection ที่สร้างเองจึงมีแค่สิ่งที่ตั้งให้มันเอง ไม่มีอะไรมากกว่านั้น

<a id="tracing-queries"></a>

## ดู trace ของ query

เมื่อตั้งค่า Sentry ไว้ ทุก connection ที่ส่งให้ `NewApp` จะมี span ของ query และ breadcrumb `db.*` ใน Sentry
ให้อยู่แล้ว เรียก `InstrumentGorm` เองเฉพาะตอนที่ต้องการเลือก option ทำได้กับทุก connection
จะก่อนหรือหลัง `NewApp` ก็ได้:

```go
_ = core.InstrumentGorm(db, core.SentryGormOptions{ExcludeSQL: true})
app, _ := core.NewApp(env, core.WithSQL("default", db))
```

`core.WithoutSQLBreadcrumbs()` ปิดทั้งหมดนี้ทั้ง App

Sentry เก็บอะไรบ้างและปรับอย่างไร ดู [Sentry](./sentry.md)
