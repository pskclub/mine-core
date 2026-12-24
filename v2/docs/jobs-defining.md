# Defining Jobs & Parameters

job หนึ่งตัวคือ **นิยาม (`JobDef`) + handler** ลงทะเบียนไว้กับ registry ตอน boot

```go
reg := core.NewJobRegistry()

// ไม่มี parameter
_ = reg.Register(core.JobDef{Name: "reindex"}, func(c core.ICronjobContext) error {
    return search.Reindex(c)
})

// มี parameter แบบ typed
_ = core.RegisterJob(reg, core.JobDef{Name: "report"},
    func(c core.ICronjobContext, p *ReportParams) error {
        return build(c, p)
    })
```

`Register` กับ `RegisterJob` ต่างกันแค่ parameter — `RegisterJob` เป็น generic ที่ decode
JSON ของ run ใส่ `P`, validate ให้ และอ่าน schema ของ parameter ออกมาให้ admin UI

ลงทะเบียนชื่อซ้ำได้ `409 DUPLICATE_JOB` ไม่ใช่การเขียนทับเงียบๆ — สอง module ที่บังเอิญ
ตั้งชื่อ job ชนกันควรรู้ตั้งแต่ boot

## `JobDef` ทุก field

```go
core.JobDef{
    Name:        "settlement",
    Description: "ตัดยอดรายวัน",
    Schedule:    core.CronIn(bangkok, "0 2 * * *"),   // time.LoadLocation("Asia/Bangkok")
    Queue:       "heavy",
    Timeout:     10 * time.Minute,
    StopGrace:   time.Minute,
    MaxAttempts: 3,
    Backoff:     core.ExponentialBackoff(time.Second, 2*time.Minute),
    MaxConcurrent: 1,
    Concurrency:   core.ConcurrencySkip,
    Replayable:    core.BoolPtr(false),
    Logs:          core.LogPolicyPtr(core.LogAlways),
    RetainRuns:    365 * 24 * time.Hour,
    RetainLogs:    30 * 24 * time.Hour,
}
```

| field | default | ความหมาย |
|---|---|---|
| `Name` | – (บังคับ) | ตัวระบุ job ใช้ตอน trigger, pause, ดู log |
| `Description` | – | ข้อความที่หน้า admin แสดง |
| `Schedule` | `nil` = manual-only | `core.CronIn(loc, ...)`, `core.Cron(...)` (อ่านตาม timezone ของ [scheduler](./scheduler.md#timezone)), `core.CronWithSeconds(...)`, `core.Every(d)` |
| `Queue` | `"default"` | ป้ายบอกว่า worker กลุ่มไหนหยิบ — [ดู queue](./jobs-running.md#queue-แยกงานหนักออกจากงานเบา) |
| `Timeout` | 5 นาที | context ของ run ถูก cancel เมื่อครบ |
| `StopGrace` | 30 วินาที | รอ handler คืนค่าหลังถูก cancel ก่อนจะทิ้งมันไป |
| `MaxAttempts` | 1 (ไม่ retry) | จำนวนครั้งรวมครั้งแรก |
| `Backoff` | exponential 1s→5m | ระยะห่างก่อน retry แต่ละครั้ง |
| `MaxConcurrent` | 0 = ไม่จำกัด | กี่ run ของ job นี้ที่ทำงานพร้อมกันได้ (1 = singleton) |
| `Concurrency` | `ConcurrencyEnqueue` | ทำยังไงเมื่อชนเพดาน — [สามนโยบาย](./jobs-running.md#เมื่อชนเพดาน-สามนโยบาย) |
| `Replayable` | `true` | `false` = operator กด replay ไม่ได้ (`403`) |
| `Params` | อ่านจาก type ให้ | schema ที่ admin UI ใช้สร้างฟอร์ม |
| `Logs` | ตาม runner (`LogOff`) | นโยบาย log ต่อ job |
| `RetainRuns` / `RetainLogs` | 30 วัน / 7 วัน | TTL ที่ `Purge` ใช้ |

ค่าที่ปล่อยว่างไว้จะถูก resolve เป็น default **ตอน log ครั้งแรก** ด้วย — boot log พิมพ์
`timeout=5m0s` ไม่ใช่ `0s` เพราะ `0s` อธิบาย struct ไม่ได้อธิบายพฤติกรรม

## Parameters

`RegisterJob` decode JSON ของ run ลง struct แล้ว validate ให้ก่อนเรียก handler —
สัญญาเดียวกับ payload ของ HTTP และใช้
**[validation builder](./validation.md) ตัวเดียวกัน** เพราะ context ของ run
*คือ* `core.IContext`:

```go
type ReportParams struct {
    Date  *string `json:"date"`
    Email *string `json:"email"`
    Limit *int64  `json:"limit"`
}

func (p *ReportParams) Valid(ctx core.IContext) core.IError {
    v := valid.New(ctx)
    v.Str("date", p.Date).Date("2006-01-02")
    v.Str("email", p.Email).Email().Exists("users", "email")   // DB rules work too
    v.Int("limit", p.Limit).Between(1, 1000)
    return v.Error()
}

core.RegisterJob(reg, core.JobDef{Name: "report"},
    func(c core.ICronjobContext, p *ReportParams) error {
        date := utils.ToNonPointerOr(p.Date, yesterday())
        return build(c, date)
    })

runner.Trigger(ctx, "report", &ReportParams{Date: utils.ToPointer("2026-07-01")})
```

ทุกอย่างใน [validation.md](./validation.md) ใช้ได้เหมือนเดิม — field builder,
`Each`/`Nested`, `Unique`/`Exists` พร้อม scope, `Check`/`CheckDB` และข้อความที่กำหนดเอง
rule ที่ต้องใช้ DB จะ query ผ่าน connection ของ run เอง จึงถูกยกเลิกไปพร้อม run
เหมือน query อื่นๆ

ถ้ามี violation run จะ fail **ก่อนที่ handler จะถูกเรียก** และรายละเอียดจะอยู่บนตัว run เอง
ในรูปแบบเดียวกับที่ชั้น HTTP คืน:

```json
{
  "status": "failed",
  "error": {
    "code": "INVALID_PARAMS",
    "status": 400,
    "fields": {
      "date":  { "code": "INVALID_DATE",  "message": "The date field must be a valid date" },
      "email": { "code": "NOT_EXISTS",    "message": "The email field's value does not exist" }
    }
  }
}
```

**`Trigger` ไม่ตรวจ parameter ให้** มันแค่สร้าง run แล้วคืนกลับทันที parameter ที่ผิดจึงไม่ทำให้ `Trigger` คืน error
แต่ได้ run ที่จบเป็น `failed` ทีหลัง และความล้มเหลวจาก validation **นับเป็น attempt ตามปกติ** job ที่ตั้ง
`MaxAttempts: 3` จะรอ backoff แล้วตกด้วยเหตุผลเดิมครบสามครั้ง ถ้าผู้เรียกควรรู้ทันที ให้ตรวจก่อน trigger
ด้วย `Valid` ตัวเดียวกัน:

```go
func RunReport(c core.IHTTPContext) error {
    var params ReportParams
    if err := c.BindWithValidate(&params); err != nil {   // 400 ตั้งแต่ request
        return err
    }
    run, err := runner.Trigger(c, "report", &params, core.TriggerOptions{By: c.GetUser().ID})
    if err != nil {
        return err
    }
    return c.JSON(http.StatusAccepted, map[string]any{"run_id": run.ID})
}
```

::: warning
run ที่มา **ตามเวลา** ไม่ส่ง parameter struct จึงมาพร้อม zero value ถ้ามี field ไหนเป็น
`Required()` ทุก run ตามเวลาจะตก validation สำหรับ job ที่ทั้งตั้งเวลา *และ* รับ parameter
ให้ตรวจแค่รูปแบบ (`Date()`, `Between()`, …) แล้วใส่ค่า default ใน handler
หรือไม่ก็ให้ job นั้นสั่งรันเองอย่างเดียว
:::

`IValidate` (`Valid() core.IError` ไม่รับ context) ก็ใช้ได้ สำหรับ parameter ที่ไม่มี DB rule
ทั้งสองแบบใช้ได้ไม่ว่า type ของ parameter จะเป็น struct หรือ pointer ไปยัง struct

อ่าน parameter เองก็ได้ ถ้า job ลงทะเบียนด้วย `Register` ธรรมดา:

```go
var p ReportParams
if err := c.Params(&p); err != nil {   // decode + validate ในขั้นเดียว
    return err
}
```

<a id="publishing-the-parameter-schema"></a>

## ประกาศ schema ของ parameter

job ยังประกาศได้ด้วยว่ามันรับ **อะไร** admin API จึงแสดงรายการ job ได้
และ UI สร้างฟอร์ม "run now" ได้เอง ประกาศไว้บน `JobDef` ข้างๆ เรื่องอื่นของ job
ส่วน struct ของ parameter ยังเป็น data type ธรรมดา:

```go
core.RegisterJob(reg, core.JobDef{
    Name: "sales-report",
    Params: core.Params(
        core.DateParam("date").Required().
            Desc("Day to report on").Example("2026-07-01"),
        core.EnumParam("status", "draft", "sent", "paid").Default("sent"),
        core.IntParam("limit").Desc("Maximum rows"),
        core.BoolParam("force"),
        core.ArrayParam("emails", core.StringParam("")),
        core.ObjectParam("address",
            core.StringParam("street").Required(),
            core.StringParam("zip"),
        ),
    ),
}, salesReport)
```

**Constructors**: `StringParam` · `IntParam` · `NumberParam` · `BoolParam` ·
`DateParam` · `TimeParam` · `DateTimeParam` · `EnumParam(name, values…)` ·
`ArrayParam(name, item)` · `ObjectParam(name, fields…)` · `AnyParam` ·
`CustomParam(name, kind)`.

**ต่อท้ายตัวไหนก็ได้**:

| | |
|---|---|
| `.Required()` `.Desc(…)` `.Default(…)` `.Example(…)` `.Label(…)` | สิ่งที่ฟอร์มแสดง |
| `.Enum(values…)` `.Options(Opt(v, label)…)` | ชุดค่าตายตัว พร้อมข้อความที่แสดงเมื่อไม่ตรงกับค่าจริง |
| `.Min(n)` `.Max(n)` `.Between(a, b)` `.Pattern(re)` `.Multiline()` | ข้อจำกัดที่ฟอร์มบังคับได้ก่อน submit |
| `.Kind(…)` `.Meta(key, value)` `.With(fn)` | อะไรก็ตามที่แพ็กเกจนี้ไม่ได้มีไว้ให้ |

<a id="customising-further"></a>

### ปรับแต่งเพิ่มเติม

`CustomParam` รับ kind อะไรก็ได้ ส่วน `Meta` พกสิ่งที่ UI ต้องใช้ — widget, กลุ่ม,
ลำดับการแสดงผล ทั้งสองอย่างถูกส่งต่อไปโดยไม่แตะ ฝั่งที่เอาไปใช้แล้วไม่รู้จัก
จึง fallback เป็นช่องกรอกข้อความธรรมดาได้:

```go
core.CustomParam("amount", "currency").
    Meta("currency", "THB").
    Meta("widget", "money-input").
    Between(1, 1_000_000)
```

`With` คือ escape hatch สำหรับแบบแผนที่ใช้กันเองภายใน — ห่อไว้ครั้งเดียวแล้วใช้ซ้ำ:

```go
func tenantParam() *core.ParamSpec {
    return core.StringParam("tenant").Required().
        With(func(f *core.ParamField) { f.Pattern = "^t_[a-z0-9]+$" })
}
```

<a id="letting-the-type-describe-itself"></a>

### ให้ type อธิบายตัวเอง

type ของ parameter จะ implement `core.IParamsDescriber` แทนก็ได้ เป็นวิธีเดียว
ที่สร้าง schema จาก **สถานะตอน runtime** ได้ — เช่น ค่าที่อนุญาตซึ่งโหลดจาก database
หรือ feature flag — และทำให้คำอธิบายอยู่ติดกับ struct:

```go
func (PayoutParams) ParamSchema() []core.ParamField {
    return core.Params(
        core.StringParam("tenant").Required(),
        core.EnumParam("currency", loadCurrencies()...),
    )
}
```

ถ้ามีทั้งสองอย่าง `JobDef.Params` ชนะ และไม่ว่า schema จะมาทางไหน
ก็ต้องผ่านการตรวจชื่อด้านล่างเหมือนกัน

```go
runner.Registry().Info()            // every job + its schedule, limits and params
runner.Registry().Params("report")  // just one job's parameters
```

```json
{
  "name": "report",
  "schedule": "cron(0 2 * * *)",
  "queue": "heavy",
  "max_attempts": 3,
  "concurrency": "skip",
  "replayable": false,
  "paused": false,
  "params": [
    {"name": "date",   "kind": "date", "required": true,
     "description": "Day to report on", "example": "2026-07-01"},
    {"name": "status", "kind": "enum", "enum": ["draft","sent","paid"], "default": "sent"},
    {"name": "limit",  "kind": "int",  "description": "Maximum rows"},
    {"name": "force",  "kind": "bool"},
    {"name": "emails", "kind": "array", "items": {"kind": "string"}}
  ]
}
```

**Kind ที่มี**: `string`, `int`, `number`, `bool`, `date`, `time`, `datetime`, `enum`,
`array` (มี `items`), `object` (มี `fields`), `any`

ชื่อที่ประกาศไว้แต่ไม่มีใน struct ของ parameter จะ **ถูกปฏิเสธตั้งแต่ตอนลงทะเบียน**:

```
job sales-report declares parameters that its type does not have: statuss
```

นี่คือราคาของการเก็บ schema ไว้นอก struct: มันคลาดกันได้ จึงต้องจับให้ได้ตั้งแต่ startup
ไม่ปล่อยให้กลายเป็นช่องในฟอร์มที่ job เมินเงียบๆ (parameter แบบอิสระ — `map[string]any` —
ไม่มีอะไรให้เทียบ schema ที่ประกาศไว้จึงใช้ตามที่เขียนมา)

ถ้าไม่ประกาศอะไรเลย job ก็ยังแสดงรายการ parameter ได้ โดยอ่านจาก type:

```go
core.RegisterJob(reg, core.JobDef{Name: "quick-report"}, salesReport)
// params: [{name: "date", kind: "string"}, {name: "limit", kind: "int"}, …]
```

แค่นั้นพอสำหรับฟอร์มคร่าวๆ แต่ schema ที่ประกาศเองเท่านั้นที่รู้ว่า string ตัวไหนเป็นวันที่,
enum รับค่าอะไรได้บ้าง หรือ field หมายถึงอะไร สิ่งที่อ่านให้อัตโนมัติ: `time.Time` → `datetime`,
slice → `array`, struct ซ้อน → `object`, struct ที่ embed ถูกคลี่ออกมาอยู่ชั้นเดียวกัน
ส่วน `json:"-"` และ field ที่ unexported ถูกตัดทิ้ง

> `Required()` ตรงนี้เป็นเอกสารให้ผู้เรียก — มันไม่ได้ validate อะไร
> ตัวที่บังคับกฎยังเป็น `Valid` จงใจแยกสองอย่างนี้ออกจากกัน: job ที่ตั้งเวลาไว้ด้วย
> ต้องรับ parameter ว่างได้ (ดูคำเตือนด้านบน) แม้ฟอร์มจะบอกคนกรอกว่าเป็นช่องที่ต้องกรอก

## สิ่งที่ handler ได้

`ICronjobContext` คือ `IContext` เต็มๆ บวกของเฉพาะ run:

| | |
|---|---|
| `c.JobName()` / `c.RunID()` / `c.Attempt()` / `c.Trigger()` | ตัวตนของ run นี้ — `Attempt()` เป็น 1-based, 2 คือ retry ครั้งแรก |
| `c.Params(&dest)` | decode + validate parameter |
| `c.Progress(50, "…")` / `c.SetResult(v)` | ความคืบหน้าและผลลัพธ์ที่คนดูหน้า admin เห็น |
| `c.Stopping()` / `c.IsStopping()` | ถูกสั่งหยุดหรือยัง — **loop ยาวต้องเช็ค** |
| `c.Log()` | logger ที่ติด `job` / `run_id` / `attempt` ให้ทุกบรรทัด |
| `c.DB()`, `c.Cache()`, `c.MQ()`, … | capability ปกติ ผูก context ของ run แล้ว |

```go
func handler(c core.ICronjobContext) error {
    for i, item := range items {
        if c.IsStopping() {
            return c.Err()          // ถูก cancel / timeout / กำลัง shutdown
        }
        c.Progress(i*100/len(items), item.Name)
        // …
    }
    c.SetResult(map[string]any{"processed": len(items)})
    return nil
}
```

`c.IsStopping()` คือ `c.Err() != nil` ตรงๆ เมื่อมันเป็นจริง `c.Err()` จึง**ไม่มีวันเป็น `nil`** และคืนได้เลย:
`context.Canceled` เมื่อถูก cancel หรือกำลัง shutdown (run จบเป็น `canceled` หรือกลับเข้าคิว) และ
`context.DeadlineExceeded` เมื่อครบ `Timeout` (นับเป็น fail และ retry ได้)

loop ที่ใช้ `FindInBatches` หยุดด้วยวิธีเดียวกัน error ที่ callback คืนจะหยุดการอ่านและออกมาจาก `FindInBatches`:

```go
var batch []models.Order
return repository.New[models.Order](c).Where("exported_at IS NULL").Order("id").
    FindInBatches(&batch, 500, func(tx *gorm.DB, n int) error {
        if c.IsStopping() {
            return c.Err()
        }
        return export(c, batch)
    })
```

| callback คืน | `FindInBatches` คืน |
|---|---|
| `IError` | ตัวเดิม |
| `context.Canceled` | 499 `REQUEST_CANCELED` ที่ยัง `errors.Is(err, context.Canceled)` runner จึงรู้ว่าถูกสั่งหยุด ไม่ใช่ fail |
| error อื่น | 500 `DATABASE_ERROR` ที่มี error นั้นเป็นสาเหตุ ห่อเป็น `IError` ของเราก่อนถ้ามันไม่ได้มาจาก database |

`Trigger()` มีประโยชน์กว่าที่คิด: job ที่ทำงานหนักตอนถูกยิงตามเวลา แต่ควรทำแบบเบาๆ
ตอนคนกดเอง แยกได้ที่นี่โดยไม่ต้องมีสอง job

```go
if c.Trigger() == core.TriggerSchedule {
    // full rebuild
}
```
