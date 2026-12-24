# Error Handling

mine-core v2 มี error แบบ structured ตัวเดียวที่ไหลผ่านทุก layer — `core.IError`
(interface) กับ `core.Error` (concrete) ชื่อและ method เหมือน v1 แต่ข้างในแก้บั๊ก:
ไม่ panic, รองรับ `errors.Is/As`, และเก็บ stack trace ให้อัตโนมัติ

> **ทุก module คืน `core.IError`** — cache, database, mongo, mq, storage, mailer,
> push, jwt, csv, validation, repository, requester, auth, scheduler ล้วนคืน
> `IError` (ไม่ใช่ `error` เปล่า) จึง `return err` จาก handler ได้ตรงๆ และเรียก
> `err.GetCode()` / `err.GetStatus()` ได้โดยไม่ต้อง type-assert
> (ยกเว้น callback ที่ผู้ใช้เขียนเอง เช่น `JobFunc`, `TokenVerifier`,
> `Remember`'s loader ที่ยังรับ `error` เพื่อความยืดหยุ่น)

## แนวคิด

- ทุก error ที่คืนออกจาก framework/handler เป็น `core.IError`
- มี `GetCode()` (machine-readable), `GetStatus()` (HTTP status), `GetMessage()` (ข้อความ)
- serialise เป็น JSON ด้วย `JSON()` → `{ "code": ..., "message": ..., "fields"?: ... }`

## สร้าง error

```go
import core "github.com/pskclub/mine-core/v2"

// ระบุ status + code + message เอง
err := core.New(http.StatusBadRequest, "BAD_REQUEST", "bad request")

// แบบมี format
err := core.Newf(http.StatusConflict, "CONFLICT", "user %d already exists", id)
```

ตัวสร้างทั้งหมดคืน `*core.Error` (concrete) ส่วน `ctx.NewError` คืน `core.IError` (interface):

```go
func New(status int, code string, message string) *core.Error
func Newf(status int, code string, format string, args ...any) *core.Error
func Wrap(err error, message string) *core.Error                      // err เป็น nil → nil
func WrapAs(err error, as *core.Error, op string) *core.Error          // err เป็น nil → nil
func From(err error) *core.Error                                      // err เป็น nil → nil

NewError(err error, errorType core.IError, args ...any) core.IError   // method ของ ctx: ไม่มีวันคืน nil
```

`*core.Error` เป็น `core.IError` อยู่แล้ว จึง `return core.New(...)` จาก function ที่คืน `core.IError`
หรือ `error` ได้เลย และต่อ builder (`WithMessage`, `WithFields`, …) ได้ก่อนคืน

::: warning
**อย่าคืน `core.Wrap(err, ...)` โดยไม่เช็ก `err` ก่อน** `Wrap(nil, …)` คืน `*core.Error` ที่เป็น nil
พอกลายเป็น `core.IError` หรือ `error` มันจะ**ไม่เท่ากับ `nil`** อีกต่อไป (กติกาของ interface ใน Go)
ผู้เรียกจึงเห็นว่าล้มทั้งที่สำเร็จ เขียน `if err != nil { return core.Wrap(err, "…") }` แล้ว `return nil` แยกเสมอ
:::

## ห่อ error จากภายนอก (Wrap)

`Wrap` เปลี่ยน error ธรรมดาให้เป็น `*core.Error` (default 500) โดย **ไม่ panic** และ
เก็บ cause ไว้ให้ `errors.Is/As` ตามได้:

```go
row, dbErr := db.Query(...)
if dbErr != nil {
    return core.Wrap(dbErr, "loading user")     // 500 + cause = dbErr
}
```

ถ้า error ที่ห่ออยู่แล้วเป็น `*core.Error` (เช่น sentinel) → **คง status/code/fields เดิม**
แค่เติมข้อความ context เข้าไป:

```go
return core.Wrap(errmsgs.NotFound, "loading user")  // ยังเป็น 404 NOT_FOUND
```

ข้อความที่เติมเข้าไป **client เห็นด้วย** (`"loading user: not found"`) ถ้าอยากให้ป้ายนี้อยู่แค่ใน log กับ
Sentry ให้ใช้ `WrapAs` ซึ่งตอบ client ด้วยข้อความของ sentinel ที่ส่งเข้าไป:

```go
return core.WrapAs(err, errmsgs.DBError, "monthly report")   // client ได้ "database internal error"
```

<a id="return-err-or-newerror"></a>

## `return err` หรือ `ctx.NewError(err, err)`

กติกาข้อเดียว: **ชั้นแรกที่ถือ `ctx` และรับ error มาจาก repository, requester, cache, storage หรือ
capability อื่น เขียน `ctx.NewError(err, err)` หนึ่งครั้ง ทุกชั้นที่อยู่เหนือขึ้นไปเขียนแค่ `return err`**

```go
// service: ชั้นแรกที่รับ error จาก repository
order, err := repository.New[Order](s.ctx).FindOne("id = ?", id)
if err != nil {
    return nil, s.ctx.NewError(err, err)
}

// handler: แค่ส่งต่อ
order, err := service.NewOrderService(c).Find(c.Param("id"))
if err != nil {
    return err
}
```

สิ่งที่ client ได้เหมือนกันทุกอย่าง ที่ต่างคือสิ่งที่เหลือไว้ให้คนไล่ปัญหา:

| | `return err` เฉยๆ | `ctx.NewError(err, err)` |
|---|---|---|
| status, `code`, ข้อความที่ client ได้ | ของเดิม | ของเดิม |
| Sentry (status ≥ 500) | หนึ่ง issue รายงานโดยชั้น HTTP หรือ job runner | หนึ่ง issue เท่ากัน และ stack ชี้มาที่บรรทัดนี้ |
| log (status ≥ 500) | มีแค่ access line (`GET /orders/1 500 … DATABASE_ERROR`) **ไม่บอกสาเหตุ** | เพิ่มบรรทัด `request error` ที่มี `cause` เป็นข้อความจริงของ driver และ `source` เป็นไฟล์ที่เรียก |
| status ต่ำกว่า 500 (404, 409, …) | ไม่มีอะไรต่าง | ไม่มีอะไรต่าง |

ตัวอย่างสั้นๆ ในคู่มือหลายที่เขียน `return err` จาก repository ตรงๆ ซึ่งไม่ผิด แค่ log จะไม่บอกว่า
database ตอบว่าอะไร สิ่งที่ควรจำเพิ่ม:

- **error ที่เราสร้างเองกับ error จาก `BindWithValidate` ให้ `return err`** มันไม่มีสาเหตุซ่อนอยู่ข้างใน
- **จะเปลี่ยนคำตอบ ให้เปลี่ยนตัวที่สอง**: `ctx.NewError(err, emsgs.OrderNotFound)`
- **อย่าห่อซ้ำทุกชั้น** Sentry ยังได้ issue เดียว แต่ log จะมีบรรทัด `request error` เพิ่มทุกครั้งที่ห่อ
- **เช็ก nil ก่อนเสมอ** `ctx.NewError(nil, errmsgs.DBError)` คืน error 500 ไม่ใช่ `nil`
  `return ctx.NewError(rows.Err(), errmsgs.DBError)` ท้าย loop จึงล้มทุกครั้งแม้อ่านครบแล้ว

## Sentinel ที่ใช้ซ้ำได้ (package `errmsgs`)

```go
import "github.com/pskclub/mine-core/v2/errmsgs"

return errmsgs.NotFound          // 404 NOT_FOUND
return errmsgs.BadRequest        // 400 BAD_REQUEST
return errmsgs.Unauthorized      // 401 UNAUTHORIZED
return errmsgs.DBError           // 500 DATABASE_ERROR
return errmsgs.RequestCanceled   // 499 REQUEST_CANCELED
return errmsgs.DuplicateKey      // 409 DUPLICATE_KEY
return errmsgs.NotFoundCustomError("user")   // 404 USER_NOT_FOUND
```

ในตัวอย่างของคู่มือนี้ `errmsgs.X` คือ error ของ framework ในตารางนี้ ส่วน `emsgs.X`
(เช่น `emsgs.OrderNotFound`) คือ error ที่ **service ของคุณ** ต้องประกาศเอง ดู [Service Errors](./service-errors.md)

`RequestCanceled` คือสิ่งที่ repository คืนเมื่อผู้ใช้ปิดหน้าไปก่อน query จบ — ไม่ใช่
`DBError` เพราะ database ไม่ได้ทำอะไรผิด และเพราะต่ำกว่า 500 มันจึงไม่ขึ้น Sentry ภายใต้
`ctx.NewError(err, err)` `errors.Is(err, context.Canceled)` ยังเป็นจริง

## เทียบ error ด้วย errors.Is / errors.As

Sentinel เทียบกันด้วย **code** จึง match ได้แม้ถูกห่อหลายชั้น:

```go
if errors.Is(err, errmsgs.NotFound) {
    // จัดการ 404
}

var e *core.Error
if errors.As(err, &e) {
    log.Println(e.GetStatus(), e.GetCode())
}
```

## ปรับแต่งแบบ chain (ไม่ mutate ตัวเดิม)

builder ทุกตัวคืน copy ใหม่ ปลอดภัยต่อการใช้ sentinel ร่วมกัน:

```go
return errmsgs.BadRequest.
    WithCode("INVALID_EMAIL").
    WithMessage("email is not valid").
    WithFields(map[string]any{"email": "REQUIRED"})
```

## แปลง panic เป็น error (Recover)

`core.Recover(&err)` ใน `defer` เปลี่ยน panic เป็น `*core.Error` พร้อม stack —
ต่างจาก v1 ที่ re-panic แล้วทิ้ง stack:

```go
func doWork() (err error) {
    defer core.Recover(&err)
    // ... code ที่อาจ panic ...
    return nil
}
```

## ดู stack trace

```go
var e *core.Error
if errors.As(err, &e) {
    fmt.Println(e.StackString())   // "func\n\tfile:line" ต่อ frame
}
```

stack มาจาก **จุดที่ error เกิด** เสมอ — คือบรรทัดที่เรียก `ctx.NewError(...)` /
`core.Wrap(...)` / `core.New(...)` ไม่ใช่จุดที่มัน capture และไม่ใช่จุดที่ประกาศ
sentinel

sentinel อย่าง `errmsgs.DBError` เป็น **ตัวบอกชนิดของ error ไม่ใช่ตำแหน่ง** — มันถูก
สร้างตอน package init จึงไม่เก็บ stack ของตัวเองไว้เลย (`e.StackTrace()` ว่าง)
ถ้าเก็บไว้ ทุก error ที่ใช้ sentinel ตัวเดียวกันจะรายงาน trace เดียวกันหมด
(`errmsgs.init` → `runtime.main`) และ Sentry จะจับรวมเป็น issue เดียวกัน:

```go
errmsgs.DBError.StackTrace()                    // ว่าง — เป็นแค่ template
ctx.NewError(dbErr, errmsgs.DBError)            // stack = บรรทัดนี้
core.Wrap(errmsgs.DBError, "loading user 42")   // stack = บรรทัดนี้
```

## ส่งเข้า Sentry อัตโนมัติ

error ที่ status ≥ 500 ถูกส่งเข้า Sentry ตั้งแต่ตอนที่ `ctx.NewError(...)` สร้างมันขึ้นมา
(จุดที่ยังมี context ครบที่สุด) พร้อม user / scoped data / breadcrumb / stack แล้วผูก
event id กลับเข้า error เพื่อไม่ให้ layer บนรายงานซ้ำ:

```go
err := c.NewError(dbErr, errmsgs.DBError)

var e *core.Error
errors.As(err, &e)
e.EventID()      // event id ใน Sentry ("" ถ้าไม่ได้ตั้ง DSN)
```

error ที่ **ไม่ได้ return** แต่ log ทิ้งไว้ก็ถูกส่งเหมือนกัน ถ้า status ≥ 500:

```go
ctx.Log().Error("ดึงเรตไม่ได้ ใช้เรตเก่า", "err", err)   // ส่งถ้า err เป็น 5xx
```

และ error ตัวเดียวถูกรายงาน **ครั้งเดียว** เสมอ ไม่ว่าจะ log ก่อนแล้ว `return` ทีหลัง
หรือกลับกัน (event id ผูกอยู่กับตัว error) — รายละเอียดทั้งหมดอยู่ที่ [Sentry](./sentry.md)

## ข้อความจริงตอน dev (`ENV=dev`)

เมื่อ `ENV=dev` ฟิลด์ `message` ใน response จะถูกแทนด้วยข้อความของ **root cause** —
ข้อความที่ driver/library รายงานจริง ไม่ใช่ป้ายที่ layer ระหว่างทางห่อไว้:

```jsonc
// ENV=dev
{ "code": "DUPLICATE_KEY",
  "message": "ERROR: duplicate key value violates unique constraint \"users_email_key\"" }

// ENV อื่น (รวมถึงไม่ได้ตั้ง) — ใช้ message ของ error type เท่านั้น
{ "code": "DUPLICATE_KEY", "message": "a record with the same unique value already exists" }
```

- ใช้กับ error ที่ **มี cause** เท่านั้น — validation error กับ sentinel ที่ไม่มี cause
  ยังคงข้อความและ `fields` เดิมทุก environment
- panic ก็เข้ากติกาเดียวกัน: dev เห็นข้อความ panic, environment อื่นเห็น
  `Internal server error` ตามเดิม
- `code` ไม่เปลี่ยนตาม environment — client จึงยัง match ด้วย code ได้เหมือนกันทุกที่
- **ไม่ได้ตั้ง `ENV` = ไม่ใช่ dev** จึงไม่รั่วโดยบังเอิญ (แต่ควรตั้ง `ENV` เสมออยู่ดี)

อยากได้ root cause ในโค้ดเองใช้ `core.RootCause(err)`

## Error ของ service คุณเอง

`code` คือสิ่งที่ client เอาไปเขียน `if` — มันจึงควรถูกประกาศไว้ที่เดียว ไม่ใช่
พิมพ์ซ้ำที่ call site แบบแผนที่ใช้กันอยู่ (หนึ่ง package หนึ่งไฟล์ต่อ module,
validation code คู่กับข้อความของมัน) อยู่ที่ [Service Errors](./service-errors.md)

## JSON response shape

```go
b, _ := json.Marshal(err.(core.IError).JSON())
// { "code": "INVALID_PARAMS", "message": "Invalid parameters", "fields": {...} }
```

- `Status` ไม่ถูก serialise (ใช้ตอน set HTTP status code เท่านั้น)
- `fields` จะหายไปถ้าไม่มีค่า (`omitempty`) — ใช้กับ validation error (ดู validation docs)

## Best practices

- **ห้าม return error ดิบจากชั้นไหนก็ตาม** — `ctx.NewError(err, errmsgs.X)` คือสิ่งที่
  แนบ scope ของ request และตัดสินใจว่าจะรายงานหรือไม่ ส่วน error ที่เป็น `IError` อยู่แล้ว
  ดู[กติกาข้อเดียว](#return-err-or-newerror)
- **log หรือ return อย่างใดอย่างหนึ่ง** — logger มี bridge ไป Sentry อยู่แล้ว
- **status คือการตัดสินใจ ไม่ใช่การตกแต่ง**: 4xx = ผู้เรียกทำผิด (ไม่ขึ้น Sentry),
  5xx = เราทำผิด (ขึ้น) การใส่ 500 ให้ทุกอย่างทำให้ alert ไร้ความหมายภายในสัปดาห์เดียว
- **`Wrap` เพื่อเก็บ cause** แล้วเทียบด้วย `errors.Is/As` — อย่าเทียบข้อความ error
- **message ที่ตอบออกไปห้ามมีรายละเอียดภายใน** (ชื่อตาราง, SQL, path) — รายละเอียดอยู่ใน
  log ส่วน client ได้ `code` ที่ branch ได้
- **ประกาศ error ของ domain ไว้ที่เดียว** ใน package `emsgs` ของ service —
  [Service Errors](./service-errors.md)
- **ไม่ panic ในเส้นทาง error** — panic เก็บไว้สำหรับความผิดพลาดตอน boot ที่ไม่ควรรันต่อ
- **error ที่ผู้ใช้แก้ได้ ต้องบอกว่าให้แก้ยังไง** — "invalid input" ไม่ช่วยใครเลย
