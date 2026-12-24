# Cheat sheet

ของที่ใช้แทบทุกวันในหน้าเดียว ทุกบล็อกมาจากโค้ดที่คอมไพล์และมี test คัดลอกไปวางแล้วเปลี่ยนชื่อได้เลย
อยากได้งานทั้งเรื่องพร้อม test ดู[ตัวอย่างงานจริง](../examples/recipes/)

<a id="main"></a>

## ประกอบ service

[boot.go · main](../examples/cheatsheet/boot.go#main)

ค่าใน `.env` เขียนไม่มี prefix (`DB_HOST=…`) ส่วน environment จริงต้องมี `APP_` (`APP_DB_HOST=…`) ดู [Configuration](./env.md)

<a id="model"></a>

## Model และ error

[cheatsheet.go · model](../examples/cheatsheet/cheatsheet.go#model)

[cheatsheet.go · errors](../examples/cheatsheet/cheatsheet.go#errors)

ตารางสร้างด้วย migration ของ service เอง framework ไม่แก้ schema ให้ ดู [Migrations](./migrations.md)

<a id="request"></a>

## รับและตรวจ request

[cheatsheet.go · request](../examples/cheatsheet/cheatsheet.go#request)

field เป็น pointer เพื่อแยก "ไม่ได้ส่งมา" ออกจาก "ส่งค่าว่าง" กฎทั้งหมดอยู่ใน [Validation](./validation.md)

<a id="handler"></a>

## Route และ handler

[cheatsheet.go · handler](../examples/cheatsheet/cheatsheet.go#handler)

`return err` ได้เลยสำหรับ `core.IError` ทุกตัว server ตอบ status, code และ field ที่ผิดให้เอง
ความหมายของแต่ละ code อยู่ใน[หน้า Error codes](https://pskclub.github.io/mine-core/v2/error-codes)

<a id="service"></a>

## Service และ repository

[cheatsheet.go · service](../examples/cheatsheet/cheatsheet.go#service)

<a id="transaction"></a>

## Transaction และงานหลัง commit

[background.go · transaction](../examples/cheatsheet/background.go#transaction)

ใช้ `ctx` ตัวที่ closure ได้มาเสมอ ตัวข้างนอกอยู่นอก transaction

<a id="requester"></a>

## เรียก API อื่น พร้อม cache

[background.go · requester](../examples/cheatsheet/background.go#requester)

<a id="job"></a>

## Job ตามเวลา

[background.go · job](../examples/cheatsheet/background.go#job)

`core.Cron` ใช้เวลาของเครื่อง ซึ่งใน container คือ UTC งานที่นัดเป็นเวลาไทยใช้ `core.CronIn`

<a id="test"></a>

## Test

::: code-group

[ยิงผ่าน HTTP](../examples/cheatsheet/cheatsheet_test.go#test-http)

[เรียก service ตรง](../examples/cheatsheet/cheatsheet_test.go#test-service)

[รัน job](../examples/cheatsheet/cheatsheet_test.go#test-job)

:::

<a id="capabilities"></a>

## ของที่หยิบจาก context

ทุกอย่างผูกกับ request หรือ job ที่กำลังทำอยู่แล้ว ไม่ต้องสร้าง client เอง

| อยากได้ | เขียน | อ่านต่อ |
|---|---|---|
| ฐานข้อมูล | `repository.New[User](ctx)` หรือ `ctx.DB()` | [Repository](./repository.md) |
| Cache และ lock | `ctx.Cache()`, `core.Remember`, `core.WithLock` | [Cache](./cache.md) |
| ไฟล์ | `ctx.Storage()` | [Storage](./storage.md) |
| คิวข้าม service | `ctx.MQ()` | [Message Queue](./mq.md) |
| Log | `ctx.Log().Info("order paid", "id", id)` | [Logger](./logger.md) |
| เรียก API อื่น | `core.Requester(ctx)` | [Requester](./requester.md) |
| ส่งอีเมล | `core.Mailer(ctx)` | [Mailer](./mailer.md) |
| แจ้งเตือนมือถือ | `core.Pusher(ctx)` | [Push](./push.md) |
| โมเดลภาษา | `core.LLM(ctx)` | [AI](./ai.md) |
| ค่า config | `ctx.ENV()` | [Configuration](./env.md) |

<a id="pitfalls"></a>

## พลาดกันบ่อย

| เขียนแบบนี้ | เกิดอะไรขึ้น | ใช้แทน |
|---|---|---|
| `Updates(User{Active: false})` | GORM ข้ามค่าศูนย์ ไม่บันทึกและไม่ error | `Updates(map[string]any{"active": false})` |
| `.Order("created_at desc").Pagination(opts)` | ลำดับที่ client ขอมาต่อท้าย จึงไม่มีผล | `Pagination(opts.DefaultOrder("created_at desc", "id desc"))` |
| ส่งเมลใน `DBTransaction` | rollback แล้วเมลก็ออกไปแล้ว | `core.AfterDBCommit` |
| `Repo.Delete()` แล้วถือว่ามีแถวอยู่ | ลบไม่เจอแถวไม่ใช่ error | `n, err := repo.Affected().Delete()` |
| `auth.RequireRole("admin")` เดี่ยวๆ | ยังไม่มีใครอ่าน token จึงได้ 401 เสมอ | `auth.Middleware(), auth.RequireRole("admin")` |
| `Length(2, 50)` เพื่อกันค่าว่างตอน PATCH | กฎข้ามค่าว่าง | เพิ่ม `.NotBlank()` |
| `Required()` ใน params ของ job ตามเวลา | รอบที่มาตามเวลาไม่มี params จึงล้มทุกรอบ | ตั้งค่าเริ่มต้นใน handler |

เจออาการอื่นอยู่ เริ่มที่ [Troubleshooting](./troubleshooting.md)
