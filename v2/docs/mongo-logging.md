# Query logging

ทุก command ถูก log แบบเดียวกับ SQL statement ลง stream เดียวกัน และมี `request_id` กับ trace
เดียวกับ request ที่สั่งมัน เพราะ driver ส่ง context ของ operation มากับทุก event
จาก request หนึ่งจึงหาบรรทัด query ของมันเจอ

```json
{"level":"DEBUG","msg":"mongo command","command":"find","collection":"users",
 "query":"{\"find\": \"users\",\"filter\": {\"status\": \"active\"}}",
 "duration_ms":3,"request_id":"01HX…"}
{"level":"WARN","msg":"slow mongo command","command":"aggregate",...,"duration_ms":412,"threshold_ms":200}
{"level":"ERROR","msg":"mongo command failed","command":"insert",...,"err":"E11000 duplicate key error"}
```

<a id="how-much-is-logged"></a>

## Log มากแค่ไหน

`LOG_LEVEL` กำหนดระดับพื้นฐาน และ `DB_MONGO_LOG_LEVEL` override แยกต่างหากได้
เป็นคู่แบบเดียวกับ `DB_LOG_LEVEL` ของ SQL ด้วยเหตุผลเดียวกัน: การปรับทั้ง application เป็น debug
เพื่อไล่ดู flow เดียว ไม่ควรทำให้ flow นั้นจมอยู่ใต้ทุก query ที่ driver ยิง

| ระดับ | log อะไร |
|---|---|
| `silent` | ไม่ log อะไรเลย (ไม่ติดตั้ง monitor ด้วยซ้ำ) |
| `error` | command ที่ fail |
| `warn` | command ที่ fail และ command ที่ช้ากว่า threshold — **ค่า default** |
| `info` / `debug` | ทุก command ที่ระดับ debug |

ค่าเดียวกันนี้คุมบรรทัดของ pool และ topology ข้างล่างด้วย: `silent` ไม่ติดตั้ง monitor เลย
`error` เหลือแค่กรณีที่ checkout connection ไม่สำเร็จ และ `warn` เพิ่มที่เหลือเข้ามา

```sh
# every Mongo command, without turning the whole service up to debug
APP_DB_MONGO_LOG_LEVEL=info

# read a handler's flow without drowning in the queries a background job makes
APP_LOG_LEVEL=debug APP_DB_MONGO_LOG_LEVEL=warn

# nothing at all — including failures
APP_DB_MONGO_LOG_LEVEL=silent
```

::: warning
`info` ใส่**ค่าใน filter** ลง log ด้วย ทั้งอีเมล, id, token และทุกอย่างที่อยู่ใน
`$match` อย่าเปิดทิ้งไว้ใน production ที่เก็บ log ไว้
:::

<a id="per-connection-in-go"></a>

## ตั้งแยกแต่ละ connection ใน Go

option ใน Go ชนะ environment จึงใช้ทำให้ connection ที่สองเงียบกว่าตัวหลักได้:

```go
m, _ := core.NewMongoDB(env,
    core.WithMongoLogLevel(core.MongoLogInfo),      // every command
    core.WithMongoSlowQuery(500*time.Millisecond),  // default 200ms
    core.WithMongoLogger(myLogger),
)
```

| Option | Default | ใช้เมื่อ |
|---|---|---|
| `WithMongoLogLevel` | `LOG_LEVEL` / `DB_MONGO_LOG_LEVEL` | อยากให้ connection หนึ่ง log มากหรือน้อยกว่าตัวอื่น |
| `WithMongoSlowQuery` | `200ms` | workload ที่ 200ms ถือว่าปกติ (report, batch import) log จะได้ไม่เต็มไปด้วย command ที่ "ช้า" ทั้งที่ไม่ได้ช้า |
| `WithMongoLogger` | logger จาก config | อยากส่ง log ของ Mongo ไป stream ของตัวเอง |

<a id="what-is-left-out"></a>

## อะไรที่ไม่ log

งานภายในของ driver เอง ได้แก่ `hello`, `ping`, `endSessions` และ handshake ตอน authenticate
ถูกตัดออก ไม่อย่างนั้นแค่ readiness probe ตัวเดียวก็ log ทุกไม่กี่วินาที
จนกลบสิ่งที่ service สั่งจริงๆ

command document ที่ยาวเกิน **2KB** จะถูกตัด `insertMany` ก้อนใหญ่ครั้งเดียว
จึงดันบรรทัดอื่นหลุดจาก log viewer ไปหมดไม่ได้ ถ้าต้องการดูทั้งก้อน สิ่งที่ต้องใช้คือ profiler ไม่ใช่ log

<a id="the-pool-and-the-topology"></a>

## Pool และ topology

มีความล้มเหลวสองแบบที่ไม่เคยโผล่ใน log ของ command เพราะไม่มี command เกี่ยวข้องเลย
คือ connection **pool หมด** และ **primary ย้าย** ทั้งคู่ถูก log ไว้เหมือนกัน
และเงียบพอที่จะเปิดทิ้งไว้ใน production ได้ ซึ่งเป็นความตั้งใจ
เพราะจังหวะที่ควรเปิด debug log คือจังหวะที่ไม่มีใครอยู่เปิดให้

```json
{"level":"ERROR","msg":"mongo connection checkout failed","address":"mongo-1:27017",
 "waited_ms":3000,"reason":"timeout","err":"timed out while checking out a connection"}
{"level":"WARN","msg":"mongo connection pool cleared","address":"mongo-1:27017","interrupted":true}
{"level":"WARN","msg":"mongo server lost","address":"mongo-2:27017","from":"RSSecondary","to":"Unknown"}
{"level":"WARN","msg":"mongo primary changed","from":"mongo-1:27017","to":"mongo-2:27017","replica_set":"rs0"}
```

| บรรทัด | แปลว่า | เริ่ม log ที่ระดับ |
|---|---|---|
| `mongo connection checkout failed` | pool หมด หรือติดต่อ server ไม่ได้ | `error` |
| `mongo connection pool cleared` | driver ทิ้งทุก connection ที่ต่อกับ server ที่มันตัดสินว่าไม่ปกติ | `warn` |
| `mongo server lost` / `mongo server changed` | สมาชิกตัวหนึ่งติดต่อไม่ได้ หรือกลับมาแล้ว | `warn` |
| `mongo primary lost` / `elected` / `changed` | replica set ไม่มี primary หรือเปลี่ยนตัว primary | `warn` |

**บรรทัดที่ต้องจับตาคือ `checkout failed`** เมื่อ pool หมด เวลาจะหายไปกับการ*รอ connection*
ไม่ใช่การรัน command ทุก query จึงช้าทั้งที่ log ของ command ที่ช้าว่างเปล่า
และไม่มีอะไรอื่นใน log อธิบายได้ บรรทัดนี้ยังเป็นตัวบอกด้วยว่าปัญหาอยู่ที่ `MaxPoolSize` หรือไม่

อย่างอื่นที่ pool ทำ ทั้งสร้าง, พร้อมใช้, checkout, checkin ไม่ log เพราะแต่ละ operation
มีหนึ่งคู่ จะกลบ log ของ command ที่มันควรช่วยเสริม heartbeat ก็ไม่ log ด้วยเหตุผลเดียวกัน:
node ที่ล่มจะ fail heartbeat ทุกไม่กี่วินาที และบรรทัดเดิมซ้ำไปตลอดไม่ได้บอกอะไรเพิ่ม
แค่สถานะเปลี่ยนเป็น `Unknown` ก็บอกครบในครั้งเดียวแล้ว

บรรทัดพวกนี้**ไม่มี `request_id`** เพราะ event ของ pool และ topology จาก driver
ไม่มี context ให้ดึงค่ามา ต่างจาก event ของ command

<a id="something-other-than-logging"></a>

## ถ้าไม่ได้อยากได้ log

monitor ทั้งสามตัวเปลี่ยนได้ ใช้เป็นจุดต่อสำหรับ tracing หรือ metrics:

```go
core.NewMongoDB(env,
    core.WithMongoMonitor(myCommandMonitor),
    core.WithMongoPoolMonitor(myPoolMonitor),      // nil to record nothing
    core.WithMongoServerMonitor(myServerMonitor),
)
```

เปลี่ยนตัวไหน log ของตัวนั้นก็หายไป เพราะ monitor หนึ่งตัวคือ object เดียว และตัวนี้เป็นของเราแล้ว
ถ้าอยากได้ทั้งสองอย่างต้องประกอบเข้าด้วยกันเอง

<a id="when-the-log-is-not-enough"></a>

## เมื่อ log ไม่พอ

บรรทัด slow command บอกว่า command *ไหน* ช้า แต่ไม่บอกว่า*ทำไม* ถ้าอยากรู้สาเหตุ:

- `explain` แสดง plan ที่ query ใช้จริง ดู
  [Indexes](./mongo-indexes.md#compound-indexes-and-order) ถ้าเจอ `COLLSCAN`
  แปลว่าไม่ได้ใช้ index
- `Comment` บน [aggregation](./mongo-aggregation.md#options) ทำให้หา pipeline ที่รันนาน
  เจอใน `db.currentOp()`
- profiler ของ Mongo เอง (`db.setProfilingLevel`) บันทึกสิ่งที่ driver ไม่เคยเห็น
  รวมถึงงานที่ server ทำหลังส่ง response ไปแล้ว
