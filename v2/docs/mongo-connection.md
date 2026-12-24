# Connection & configuration

```go
mongo, err := core.NewMongoDB(env)
if err != nil {
    panic(err)          // a misconfigured Mongo is a boot failure
}
app, _ := core.NewApp(env, core.WithMongo("default", mongo))
defer app.Shutdown(context.Background())
```

`NewMongoDB` ping ก่อน return รหัสผ่านผิดหรือ replica set ที่ต่อไม่ถึง
จึงทำให้ process หยุดตั้งแต่ตอน start ไม่ใช่ไปโผล่เป็น 500 ที่ request แรกที่ต้องใช้ document

## Configuration

```sh
DB_MONGO_NAME=mydb                  # always required — not read from the URI
DB_MONGO_CONNECTION_STRING=mongodb://user:pass@host:27017
# or
DB_MONGO_HOST=a,b,c                 # a comma-separated list is a replica set
DB_MONGO_PORT=27017
DB_MONGO_USERNAME=app
DB_MONGO_PASSWORD=secret
DB_MONGO_REPLICA_NAME=rs0
DB_MONGO_TLS=true
DB_MONGO_MAX_POOL_SIZE=100
DB_MONGO_MIN_POOL_SIZE=5
DB_MONGO_TIMEOUT=30                 # seconds, per operation
```

`DB_MONGO_NAME` แยกจาก URI โดยตั้งใจ เพราะ connection string ชี้ไปที่ *server* ส่วน service นี้
ใช้ database ไหนบนนั้นเป็นอีกเรื่องหนึ่ง และเป็นเรื่องที่ staging ซึ่งใช้ cluster ร่วมกับคนอื่น
ต้องเปลี่ยนได้โดยไม่ต้องเขียน URI ใหม่

username กับรหัสผ่านถูก percent-encode ก่อนประกอบเป็น URI รหัสผ่านที่มี `@`, `/` หรือ `:`
จึงต่อได้ปกติ แทนที่จะเป็น parse error ที่มีรหัสผ่านโผล่อยู่ในข้อความ

key ทั้งหมดพร้อมค่า default อยู่ที่ [Configuration → MongoDB](./env.md#mongodb)

## Replica sets

replica set ไม่ได้มีไว้เพื่อ availability อย่างเดียว ถ้าไม่มีมันก็ใช้
[transaction](./mongo-transactions.md) กับ [change stream](./mongo-indexes.md#change-streams)
ไม่ได้เลย server แบบ standalone ปฏิเสธทั้งสองอย่าง

```sh
DB_MONGO_HOST=mongo-0,mongo-1,mongo-2
DB_MONGO_REPLICA_NAME=rs0
```

ระบุ port แยกราย host ในรายการได้ (`a:27018,b,c`) ซึ่งจำเป็นเวลารัน replica set สาม node
บนเครื่องเดียว

<a id="anything-the-fields-do-not-cover"></a>

## อะไรที่ไม่มี field ให้ตั้ง

ใช้ connection string แทน เช่น read preference ใน URI, `retryWrites`, `authSource`,
`directConnection`, `tlsCAFile` หรือ SRV record ของพวกนี้ไม่มี field แยกให้
และถ้าเพิ่ม field ให้ครบทุก option ของ driver ก็จะได้แค่ URI ในเวอร์ชันที่แย่กว่าเดิม:

```sh
DB_MONGO_CONNECTION_STRING=mongodb+srv://u:p@cluster.mongodb.net/?retryWrites=true&w=majority&authSource=admin
DB_MONGO_NAME=mydb
```

## Timeouts

`DB_MONGO_TIMEOUT` คือ deadline ของ driver ต่อหนึ่ง operation หน่วยเป็นวินาที
เป็นตัวที่กันไม่ให้ query ซึ่งเริ่มจาก context ที่**ไม่มี** deadline เช่น cron, queue consumer
หรือ subscriber ค้างไปตลอดกาล:

```sh
DB_MONGO_TIMEOUT=30
```

request มี deadline จากชั้น HTTP ติดมาอยู่แล้ว ค่านี้จึงสำคัญกับเส้นทางที่ไม่มีเป็นหลัก
แต่ก็ควรตั้งไว้อยู่ดี เพราะสิ่งที่มันป้องกันคือ worker ที่ดูเหมือนยังทำงาน แต่จริงๆ ไม่ได้ทำอะไรเลย

ถ้ามี query เดียวที่ต้องใช้เพดานต่างออกไป `MaxTime` จำกัดเวลา**ที่ฝั่ง server**
query ที่ช้าจึงถูก kill ที่นั่นจริงๆ ไม่ใช่แค่ฝั่งเราเลิกรอ:

```go
err := m.Find(&rows, "events", filter, core.MongoFindOptions{MaxTime: 5 * time.Second})
```

<a id="the-pool"></a>

## ขนาดของ pool

```sh
DB_MONGO_MAX_POOL_SIZE=100     # driver default is 100
DB_MONGO_MIN_POOL_SIZE=5
```

คิดเลขแบบเดียวกับ SQL: `max pool × replicas` ต้องไม่เกินที่ server รับได้
และเหลือที่ไว้ให้ service อื่นกับ shell ของคนดูแลระบบด้วย

## Read preferences

ส่งการอ่านที่หนักและยอมให้ข้อมูลเก่าได้ไปที่ secondary โดยไม่กระทบ connection ที่ query อื่นใช้อยู่:

```go
reports := ctx.DBMongo().WithReadPreference(readpref.SecondaryPreferred())
err := reports.Aggregate(&rows, "events", pipeline)
```

`WithReadPreference` คืน handle ใหม่ ไม่ได้แก้ตัวที่ถูกเรียก การอ่านจาก secondary คือการอ่านข้อมูลที่
**ตามหลัง** primary เหมาะกับ dashboard แต่ผิดงานถ้าจะ "insert แล้วอ่านกลับมา"

## Named connections

```go
app, _ := core.NewApp(env,
    core.WithMongo("default", primary),
    core.WithMongo("audit", auditMongo),
)
```

```go
ctx.DBMongo()             // "default"
ctx.DBSMongo("audit")     // a named one
mongorepo.NewIn[Event](ctx.DBSMongo("audit"))
```

เรียก `ctx.DBSMongo` ด้วยชื่อที่ไม่เคย register จะได้ handle แบบ disabled ไม่ใช่ nil
จึง fail เป็น error `MONGO_DISABLED` ที่บอกปัญหาตรงๆ แทนที่จะไป panic ในที่ที่ไม่เกี่ยวกัน

## Health checks

```go
if err := ctx.DBMongo().Ping(); err != nil {
    return err       // readiness, not liveness
}
```

คำสั่งดูแลระบบของ driver เช่น `ping`, `hello`, `endSessions` และ auth handshake
ไม่ถูกบันทึกลง query log probe ที่ยิงทุกไม่กี่วินาทีจึงไม่กลบสิ่งที่ service ถามจริงๆ
ดู [Query logging](./mongo-logging.md)

## Shutdown

`app.Shutdown(ctx)` ปิด client ที่ได้รับมาให้ การส่ง handle ให้ `core.WithMongo`
คือการโอนหน้าที่นี้ไปแล้ว อย่าเรียก `Close()` เองซ้ำ

<a id="escape-hatch"></a>

## เมื่อต้องใช้ driver ตรงๆ

```go
m := ctx.DBMongo()

m.Collection("users")   // *mongo.Collection
m.Database()            // *mongo.Database
m.Client()              // *mongo.Client
m.Context()             // the context every helper is using
```

ใช้ `m.Context()` คู่กับตัวพวกนี้เสมอ ใน [transaction](./mongo-transactions.md) มันคือ context
ของ *session* ถ้าเรียก driver ด้วย context อื่น คำสั่งนั้นจะหลุดไปอยู่นอก transaction เงียบๆ
และนี่คือความผิดพลาดของ Mongo แบบเดียวที่ทิ้งข้อมูลไว้โดยไม่มี rollback ไหนลบออกให้ได้
