# Validation

builder แบบ typed ที่เขียนต่อกันเป็น chain ได้ สร้าง `valid.Validator` จาก context
ต่อ rule ตามชนิดของแต่ละ field แล้วคืน `v.Error()`

> ไม่ได้มีไว้สำหรับ HTTP อย่างเดียว: **parameter ของ job ก็ตรวจแบบเดียวกัน** — context ของ run
> เป็น `core.IContext` ทุกอย่างในหน้านี้ (รวม DB rule) จึงใช้ใน job ได้
> ดู [jobs-defining.md](./jobs-defining.md#parameters) code สำหรับเครื่องแยกจากข้อความสำหรับคน
> และ DB rule ไม่มีวันกลืน error

<a id="basic-usage"></a>

## การใช้งานพื้นฐาน

```go
import "github.com/pskclub/mine-core/v2/valid"

func (r *CreateUserRequest) Valid(ctx core.IContext) core.IError {
    v := valid.New(ctx)
    v.Str("email", r.Email).Required().Email().Unique("users", "email")
    v.Str("username", r.Username).Required().Length(3, 20)
    v.Int("age", r.Age).Required().Between(18, 150)
    v.Arr("tags", r.Tags).Max(5)
    return v.Error()
}
```

field เป็น pointer (มาจาก JSON binding) **ทุก rule ข้ามค่าว่าง/nil ยกเว้น `Required`**
field ที่ optional จึงถูกตรวจเฉพาะตอนที่ส่งมา

### ไม่ได้ส่ง, ส่งค่าว่าง, และ required

`""` ถูกอ่านว่า **"ไม่ได้ส่ง"** ทุกที่ในแพ็กเกจนี้ — `Required` จึงตกด้วยโค้ด
`REQUIRED` และ rule อื่นทุกตัวข้ามไป เป็นคอนเวนชันเดียวกับ v1 และเป็นเหตุผลที่
client ซึ่งส่ง field มาครบทุกตัวโดยปล่อยว่างอันที่ไม่ได้กรอกไม่พังทั้ง API

ส่วน field ที่ **optional แต่ค่าว่างคือ bug ของ client** (ส่ง `change_at: ""` มา
แล้วถูกเก็บเป็น null เงียบ ๆ) ใช้ `NotBlank` ซึ่งมองเฉพาะค่าที่ส่งมาจริง:

```go
v.Str("change_at", r.ChangeAt).NotBlank().Date()
```

| ค่าที่ส่ง | `Date()` | `NotBlank().Date()` | `Required().Date()` |
|---|---|---|---|
| ไม่ส่ง (nil) | ผ่าน | ผ่าน | `REQUIRED` |
| `""` | ผ่าน | `BLANK` | `REQUIRED` |
| `"   "` | `INVALID_DATE` | `BLANK` | `INVALID_DATE` |
| `31-12-2025` | `INVALID_DATE` | `INVALID_DATE` | `INVALID_DATE` |
| `2026-07-15` | ผ่าน | ผ่าน | ผ่าน |

`Required` อ่าน `""` ว่าไม่ได้ส่ง แต่ **`"   "` ผ่าน `Required`** เพราะช่องว่างก็คือค่า
— field ที่บังคับกรอกและต้องมีเนื้อจริงจึงเขียน `Required().NotBlank()` คู่กัน

### ส่งมาหรือไม่ส่ง: `Field`

builder ที่มีชนิด (`Str`, `Int`, `Arr`, …) ตอบไม่ได้สองกรณี: object ซ้อน
(`*AddressRequest`) ซึ่งไม่มี builder ของมันเอง และ field ที่**ต้องส่ง key มา แต่ส่ง
`""` ได้** ซึ่ง `Str(...).Required()` ปัดตก `v.Field` ถามแค่ว่าค่าเป็น `nil` ไหม:

```go
v.Field("address", r.Address).Required()          // object ซ้อนต้องส่งมา
v.Nested("address", r.Address)                    // แล้วค่อยตรวจข้างใน
v.Field("check_in_at", r.CheckInAt).Required()    // ต้องมี key; "" ก็ผ่าน
```

| ค่าที่ส่ง (`*string`) | `Str(...).Required()` | `Field(...).Required()` |
|---|---|---|
| ไม่ส่ง (nil) | `REQUIRED` | `REQUIRED` |
| `""` | `REQUIRED` | ผ่าน |
| `"x"` | ผ่าน | ผ่าน |

เขียนแทน `v.Must("address", "REQUIRED", r.Address != nil)` ได้ตรงตัว และต่างกันตรงที่
`postmangen` อ่านออก — field จึงไปอยู่ใน `required` ของ OpenAPI ส่วน `Must` ไม่ถูกอ่าน

`Field` รับได้เฉพาะชนิดที่เป็น `nil` ได้ (pointer, map, slice, interface, func) ส่ง
`string` หรือ struct ที่ไม่ใช่ pointer เข้าไปจะ **panic** ทันที เพราะ `Required` บนค่าที่
ไม่มีวันเป็น nil จะไม่มีวันตก — request ที่ตั้งใจจะปฏิเสธจะผ่านทุกเทสต์ไปเงียบ ๆ

## Rules

**String** (`v.Str`): `Trim`, `Lower`, `Apply(fn)`, `Required`, `NotBlank`, `Email`, `URL`, `Length(min,max)`, `Min`, `Max`,
`In(...)`, `Lowercase`, `Uppercase`, `Contains`, `NotContains`, `Prefix`, `Suffix`,
`Match(re)`, `Numeric`, `UUID`, `IP`, `Base64`, `JSON`, `Custom(code, ok)`
รวมถึง rule วันที่/เวลาด้านล่าง และ DB rule ที่อยู่ถัดลงไปอีก

**Number** (`v.Int`, `v.Float`): `Required`, `Min`, `Max`, `Between`, `In(...)`,
`Positive`.

**Bool** (`v.Bool`): `Required`.

**Time** (`v.Time` สำหรับ `*time.Time`): `Required`, `Before(t)`, `After(t)`,
`Min(t)`, `Max(t)` (นับค่าขอบด้วย), `Between(start, end)`, `Past`, `Future`,
`Weekday(days...)`, `Custom(code, ok)`, `Value()`

**Array** (`v.Arr`): `Required`, `Size(n)`, `Min(n)`, `Max(n)`, `In(...)` (ทุก element
ต้องเป็นหนึ่งในตัวเลือก — ใช้กับ multi-select), `Custom(code, ok)`

**Any** (`v.Field`, for any pointer, map, slice or interface): `Required`,
`Custom(code, ok)` — ดู "ส่งมาหรือไม่ส่ง: `Field`" ด้านบน

rule หยุดที่ตัวแรกที่ไม่ผ่านของ **แต่ละ field** (ข้อความจึงไม่กองซ้อนกัน)

<a id="zero-values-and-length"></a>

### ค่าศูนย์ ความยาว และขอบเขต

| คำถาม | คำตอบ |
|---|---|
| pointer ที่ชี้ไป `0` นับว่าว่างไหม (`v.Int`, `v.Float`) | **ไม่** ว่างเฉพาะ `nil` ค่า `0` ผ่าน `Required` และถูก rule อื่นตรวจตามปกติ |
| `false` ใน `v.Bool` นับว่าว่างไหม | ไม่ `Required` ถามแค่ว่าเป็น `nil` หรือเปล่า |
| `Positive` รับ `0` ไหม | ไม่รับ ต้องมากกว่า 0 (ตกด้วย `INVALID_NUMBER_MIN`) ถ้ารับ 0 ได้ให้ใช้ `Min(0)` |
| `Min`, `Max`, `Between`, `Length` รวมค่าขอบไหม | รวม |
| `Length`, `Min`, `Max` ของ string นับอะไร | นับ rune (ตัวอักษร Unicode) ไม่ใช่ byte `"กขค"` ยาว 3 แต่สระบนล่างและวรรณยุกต์นับแยก `"น้ำ"` จึงยาว 3 |
| `Length(1, 80)` กัน `""` ได้ไหม | ไม่ได้ `""` คือไม่ได้ส่ง ทุก rule จึงข้าม ใช้ `Required()` หรือ `NotBlank()` คู่กัน |

<a id="violation-codes"></a>

### code ของแต่ละ rule

| rule | code |
|---|---|
| `Required` | `REQUIRED` |
| `NotBlank` | `BLANK` |
| `Email` / `URL` / `UUID` / `IP` / `Base64` / `JSON` / `Numeric` | `INVALID_EMAIL` / `INVALID_URL` / `INVALID_UUID` / `INVALID_IP` / `INVALID_BASE64` / `INVALID_JSON` / `INVALID_NUMERIC` |
| `Length` / `Min` / `Max` ของ string | `INVALID_STRING_LENGTH` / `INVALID_STRING_SIZE_MIN` / `INVALID_STRING_SIZE_MAX` |
| `In` (ทุกชนิด) | `INVALID_VALUE_NOT_IN_LIST` |
| `Match` | `INVALID_TYPE` |
| `Min`, `Positive` / `Max` / `Between` ของตัวเลข | `INVALID_NUMBER_MIN` / `INVALID_NUMBER_MAX` / `INVALID_NUMBER_BETWEEN` |
| `Size` / `Min` / `Max` ของ array | `INVALID_ARRAY_SIZE` / `INVALID_ARRAY_SIZE_MIN` / `INVALID_ARRAY_SIZE_MAX` |
| `Date` / `Time` / `DateTime` | `INVALID_DATE` / `INVALID_TIME` / `INVALID_DATETIME` |
| `Unique`, `MongoUnique` | `UNIQUE` |
| `Exists`, `MongoExists` | `NOT_EXISTS` |
| `Custom`, `Check`, `CheckDB`, `Must` | code ที่เราตั้งเอง |

## Normalizers: `Trim`, `Lower`, `Apply`

สามตัวนี้ไม่ตัดสินค่า แต่**เขียนทับค่า** ผ่าน pointer ที่ binding เติมไว้ — handler
ที่อ่าน payload ต่อจึงได้ค่าที่สะอาดแล้วด้วย ไม่ใช่แค่ rule ที่เห็น

```go
v.Str("email", &r.Email).Trim().Lower().Required().Email().Unique("users", "email")
v.Str("meeting_at", &r.MeetingAt).Trim().Required().DateTime()
```

วางไว้**หน้าสุดของ chain** เพราะ rule ทำงานตามลำดับที่เรียก normalizer ช่วยได้เฉพาะ
rule ที่อยู่หลังมัน

| chain | ส่ง `" 2026-07-15 10:00:00 "` | ส่ง `"   "` |
|---|---|---|
| `.DateTime()` | `INVALID_DATETIME` | `INVALID_DATETIME` |
| `.Trim().DateTime()` | ผ่าน, handler ได้ `2026-07-15 10:00:00` | ผ่าน, กลายเป็น `""` = ไม่ได้ส่ง |
| `.Trim().Required()` | ผ่าน | `REQUIRED` |

แถวสุดท้าย: `Trim` ยุบ `"   "` เป็น `""` แล้ว `Required` จับต่อได้เอง เป็นอีกทางหนึ่ง
นอกจาก `NotBlank` — ต่างกันตรงที่ `Trim` ทำให้ค่าที่เหลือกลายเป็น "ไม่ได้ส่ง" จริง ๆ
rule ที่ตามมาจึงข้ามไป ส่วน `NotBlank` ฟ้องแล้วหยุดทันที

`Apply(fn)` คือรูปทั่วไปของสองตัวแรก ไว้เสียบ normalizer ประจำบ้านโดยไม่ต้องรอ core
เพิ่ม method ให้:

```go
func toE164(s string) string { return "+66" + strings.TrimPrefix(s, "0") }

v.Str("phone", &r.Phone).Trim().Apply(toE164).Required().Match(phoneRe)
// " 0812345678 " → "+66812345678" ทั้งใน rule ที่ตามมาและใน payload
```

`fn` ต้องรับได้ทุก input ที่ client ส่งมา (ยังไม่ผ่าน rule ใด ๆ ตอนถูกเรียก) ถ้าส่ง
`fn` เป็น nil หรือ field ไม่ได้ถูกส่งมา จะไม่ทำอะไรเลย

`Lower` ต่างจาก `Lowercase`: `Lower` แก้ค่าให้, `Lowercase` เป็น rule ที่ฟ้อง 400
ใช้ `Lowercase` เมื่อ client ส่ง `"ADMIN"` มาแล้วถือเป็นความผิด ใช้ `Lower` เมื่อมันแค่
เรื่องที่ควรเก็บกวาดให้

สองข้อควรระวัง:

- **ต้องเป็น pointer ที่ชี้เข้า payload** ถ้าส่งตัวชั่วคราวอย่าง `v.Str("x", utils.ToPointer(s))`
  ค่าที่ normalize จะตกอยู่กับตัวแปรลอย ๆ payload ไม่เปลี่ยน และไม่มี error เตือน
- **อย่าใช้เหมารวมทุก field** password ที่ลงท้ายด้วยช่องว่างคือรหัสที่ถูกต้อง และ
  free text บางอันต้องการ indent เดิม จึงจงใจให้เป็น opt-in รายฟิลด์ ไม่มีสวิตช์
  trim ทั้งระบบที่ชั้น binding

<a id="dates-and-times"></a>

## วันที่และเวลา

ค่าตั้งต้นคือตรวจเข้ม จะผ่อนเมื่อสั่งเท่านั้น แต่ละ rule รับ layout ที่ยอมให้ผ่าน
ถ้าไม่ส่ง layout เลยจะใช้รูปแบบเดียวที่ใช้มาแต่เดิม ส่วนตระกูล `Any*`
รับทุกรูปแบบที่แพ็กเกจรู้จัก:

```go
v.Str("dob", r.DOB).Date()                            // 2026-07-15 only
v.Str("dob", r.DOB).Date("2006-01-02", "02/01/2006")  // either of two
v.Str("dob", r.DOB).AnyDate()                         // any known date format

v.Str("opens_at", r.OpensAt).Time()        // 08:30:00 only
v.Str("opens_at", r.OpensAt).AnyTime()     // 08:30, 8:30 AM, 083000, …

v.Str("at", r.At).DateTime()               // 2026-07-15 08:30:00 only
v.Str("at", r.At).AnyDateTime()            // RFC 3339, slashed, RFC 1123, …
v.Str("at", r.At).ISO8601()                // RFC 3339 exactly

v.Str("when", r.When).AnyTemporal()        // a date, a time, or both
```

แต่ละชุดมีอะไรบ้าง ดูได้ที่ `valid.DateLayouts`, `valid.TimeLayouts` และ
`valid.DateTimeLayouts` ถ้าอยากให้ validator รู้จักรูปแบบที่ใช้กันเองภายใน ให้ append ตอน init:

```go
func init() { valid.DateLayouts = append(valid.DateLayouts, "02 Jan 06") }
```

สามเรื่องที่ควรรู้:

- **ค่าต้องตรง layout เป๊ะ ๆ** ช่องว่างหน้า/หลังทำให้ตก ไม่ได้ถูกตัดทิ้ง —
  `" 2026-07-15 "` คือ `INVALID_DATE` เพราะ service ได้ string ดิบไปใช้ต่อ ถ้า
  validator ปล่อยผ่าน `time.Parse` ฝั่งนั้นจะพัง แล้ว field กลายเป็น null เงียบ ๆ
  ทั้งที่ผ่าน 400 มาแล้ว ถ้ารู้ว่า client ส่งค่ามีช่องว่างติดมา ให้ trim ตอน bind
- **แต่ละชนิดไม่ปนกัน** `AnyDate` ไม่รับค่าที่มีเวลาติดมา `AnyDateTime` ไม่รับวันที่เปล่าๆ
  field ที่ให้ client เลือกความละเอียดเองให้ใช้ `AnyTemporal`
- **เศษวินาที** รับเสมอเมื่ออยู่หลังวินาที `DateTime()` จึงรับ `2026-07-15 08:30:00.123` ด้วย
  — เป็นกติกาของ `time.Parse` เอง
- **`02/01/2006` คือวันขึ้นก่อน** `03/04/2026` คือ 3 เมษายน API ที่เอาเดือนขึ้นก่อนต้องระบุเอง:
  `Date("01/02/2006")` — ไม่มีกฎเดาอัตโนมัติไหนแยกสองแบบนี้ออก

<a id="from-a-string-to-the-temporal-rules"></a>

### จาก string ไปใช้ rule ของเวลา

`AsTime` parse string แล้วต่อเป็น chain ของ `*time.Time` rule ที่ตรวจช่วงเวลา
จึงทำงานกับค่าที่ client ส่งมาจริง:

```go
v.Str("starts_at", r.StartsAt).Required().AsTime().Future()
v.Str("dob", r.DOB).AnyDate().AsTime().Past()
```

`AsTimeIn(loc, layouts...)` อ่านค่าที่ไม่มี time zone ตาม location ที่ให้ไว้ —
`2026-07-15` จึงเป็นเที่ยงคืนที่กรุงเทพฯ ไม่ใช่เที่ยงคืน UTC
ส่วนค่าที่มี offset ติดมาแล้วยังใช้ offset ของมันเอง

field ที่ตก rule ของ string ไปแล้ว หรือไม่ได้ส่งมา จะพาสถานะนั้นติดมาด้วย:
field เดิมไม่มี violation ที่สอง และ rule ที่ตามมาถูกข้ามไป

`Value()` คืนเวลาที่ parse แล้ว ไว้ใช้ตรวจข้าม field:

```go
start := v.Str("start", r.Start).Required().AsTime()
end := v.Str("end", r.End).Required().AsTime()
if s, e := start.Value(), end.Value(); s != nil && e != nil {
    v.Must("end", "INVALID_DATE_RANGE", e.After(*s), map[string]any{"other": "start"})
}
```

จะใช้แค่ตัว parse ก็ได้: `valid.ParseDate`, `valid.ParseClock`,
`valid.ParseDateTime` และ `valid.ParseTime(s, layouts...)` (ไม่ส่ง layout = รับทุกรูปแบบ
ที่รู้จัก) ทุกตัวคืน `(time.Time, bool)`

<a id="adding-rules-to-the-same-field-on-separate-lines"></a>

## เพิ่ม rule ให้ field เดิมแยกคนละบรรทัด

`v.Str(...)` (และ `v.Int`/`v.Bool`/`v.Arr`) คืน **field builder** (เป็น pointer)
เก็บใส่ตัวแปรไว้แล้วเติม rule ในบรรทัดถัดๆ ไปได้ — ยังเป็น builder ตัวเดิม
**จึงยังหยุดที่ตัวแรกที่ไม่ผ่านเหมือนเดิม** (หนึ่ง violation ต่อ field):

```go
email := v.Str("email", r.Email)
email.Required()
email.Email()
email.Min(3)
// empty email → only REQUIRED (later rules skip, exactly like one chain)
```

ใช้วิธีนี้เมื่ออยากแบ่ง chain ยาวๆ ให้อ่านง่าย หรือเติม rule แบบมีเงื่อนไข:

```go
name := v.Str("name", r.Name)
name.Required().Length(2, 50)

if isCreate {
    name.Unique("users", "name") // continues the SAME builder
}
```

::: warning
ควรใช้ builder ตัวเดียวต่อหนึ่ง field เรียก `v.Str("email", …)` ครั้งที่สองจะได้ builder
ที่ *เป็นอิสระจากกัน*: rule ของมันยังรัน (DB rule ก็ยัง query) สิ่งที่รายงานออกไปคือ violation
**แรก** ที่บันทึกไว้ของ field นั้น ไม่ว่า builder ตัวไหนหรือ `Must` เป็นคนบันทึก
ลำดับที่เขียน rule จึงเป็นตัวกำหนดว่า client จะเห็นอะไร ให้เก็บ builder ไว้ในตัวแปร
หรือเขียนเป็น chain เดียว
:::

ถ้าเงื่อนไขครอบ *หลาย* field ใช้ [`When`](#conditional-cross-field-validation) ดีกว่า

<a id="nested-arrays-of-objects"></a>

## object ซ้อนและ array ของ object

```go
v.Each("items", len(r.Items), func(iv *valid.Validator, i int) {
    iv.Str("name", r.Items[i].Name).Required()
    iv.Int("qty", r.Items[i].Qty).Required().Min(1)
})
// failed fields are prefixed: items.0.name, items.1.qty, ...
```

## DB rules

`Unique`/`Exists` ต้องรัน query ถ้าตัว query เองพัง (ชื่อคอลัมน์ผิด, connection หลุด)
error จะ **ออกมาเป็น HTTP 500** ไม่ปล่อยผ่านเงียบๆ — v1 กลืน error พวกนี้ไว้
ค่าซ้ำจึงหลุดเข้าไปได้

```go
v.Str("email", r.Email).Unique("users", "email")
v.Str("code",  r.Code).Exists("coupons", "code")
```

ค่าที่ซ้ำตกด้วย code `UNIQUE` ค่าที่หาไม่เจอตกด้วย `NOT_EXISTS` ทั้งคู่อยู่ใน 400 `INVALID_PARAMS`
เหมือน rule อื่น

::: warning
**`Unique` เป็นการเช็กก่อนเขียน จึงแพ้ race ได้** สอง request ที่มาพร้อมกันผ่าน rule นี้ได้ทั้งคู่
แล้วตัวที่ช้ากว่าไปชน unique index ตอน insert ได้ 409 `DUPLICATE_KEY` ที่ไม่มี `fields`
ถ้าอยากให้ทั้งสองทางตอบหน้าตาเดียวกัน ดู
[เปลี่ยน 409 ให้เป็น error ของ field](./repository-recipes.md#duplicate-key-as-a-field-error)
:::

<a id="complex-conditions-scopes"></a>

### เงื่อนไขที่ซับซ้อนขึ้น (Scopes)

`Unique`/`Exists` รับ **Scope** กี่ตัวก็ได้ — `func(*gorm.DB) *gorm.DB` —
จึงจำกัดให้อยู่ใน tenant เดียว, กรองแถวที่ soft delete หรือยกเว้นแถวปัจจุบันได้:

```go
// unique email WITHIN a tenant, excluding the record being updated
v.Str("email", r.Email).Unique("users", "email",
    valid.Cond("tenant_id = ?", tenantID),
    valid.Except("id", userID),          // ignore self on update
)

// exists only among active (non-deleted) rows
v.Str("code", r.Code).Exists("coupons", "code",
    valid.Cond("deleted_at IS NULL"),
    valid.Cond("expires_at > ?", time.Now()),
)

// or an inline scope for anything
v.Str("email", r.Email).Unique("users", "email", func(db *gorm.DB) *gorm.DB {
    return db.Where("status <> ?", "banned")
})
```

ตัวช่วยที่มีให้: `valid.Except(column, value)` (เติม `column != value`) และ
`valid.Cond(query, args...)` (เติม `WHERE`) ใช้ร่วมกันกี่ตัวก็ได้

### Mongo

```go
v.Str("email", r.Email).MongoUnique("users", bson.M{"email": *r.Email})
v.Str("ref",   r.Ref).MongoExists("orders", bson.M{"ref": *r.Ref})
```

<a id="fully-custom-check-checkdb"></a>

### เขียนเงื่อนไขเองทั้งหมด (`Check` / `CheckDB`)

logic ที่ rule สำเร็จรูปไม่ครอบคลุม ให้ใช้ `Check` ซึ่งรัน predicate โดยมี context ให้
(DB, cache, repository) ถ้า `ok=false` จะบันทึก violation ด้วย code ที่ตั้งไว้
ส่วน error ที่คืนมาถือว่า infra พัง (500 `VALIDATION_ERROR`) — ยกเว้น error นั้นเป็น
`core.IError` ซึ่งจะใช้เป็นคำตอบตามนั้นเลย: service ที่เรียกข้างใน check แล้วตอบ
`NOT_FOUND` ก็ยังได้ 404 กับ code เดิม `CheckDB` ก็ทำงานแบบเดียวกัน

```go
v.Str("coupon", r.Coupon).Check("COUPON_INVALID", func(ctx core.IContext, code string) (bool, error) {
    n, err := repository.New[Coupon](ctx).Where("code = ? AND used = false", code).Count()
    return n > 0, err
})
```

ถ้าสิ่งที่ตรวจไม่ได้ผูกกับ string ค่าเดียว ใช้ `CheckDB(field, code, fn)`
ที่อยู่บนตัว validator:

```go
v.CheckDB("slug", "SLUG_TAKEN", func(ctx core.IContext) (bool, error) {
    n, err := repository.New[Page](ctx).Where("slug = ? AND site_id = ?", slug, siteID).Count()
    return n == 0, err
})
```

<a id="error-shape"></a>

## รูปแบบของ error

`v.Error()` คืน `core.IError` ที่ตอบออกไปเป็น:

```json
{
  "code": "INVALID_PARAMS",
  "message": "Invalid parameters",
  "fields": {
    "email": { "code": "INVALID_EMAIL", "message": "The email field must be a valid email address" }
  }
}
```

code คงที่และให้โปรแกรมอ่านได้ ส่วนข้อความสร้างจาก template ใน **catalog** (ดูด้านล่าง)

<a id="custom-messages"></a>

## กำหนดข้อความเอง

ทุก rule ตั้ง `Code` ให้ ส่วน `Message` ที่ให้คนอ่านถูกเติมจาก template โดยอัตโนมัติ
ปรับได้สามทาง:

**1. catalog ตั้งต้น** (`valid/messages.go`) — template ที่ใช้ code เป็น key
แล้วแทนค่า `{field}` กับ parameter ของ rule (`{min}`, `{max}`, `{sub}`, …) ให้:

```go
"REQUIRED":               "The {field} field is required",
"INVALID_NUMBER_BETWEEN": "The {field} field must be between {min} and {max}",
```

`v.Str("email", r.Email).Required()` จึงได้ `"The email field is required"`
โดยไม่ต้องทำอะไรเพิ่ม

**2. เปลี่ยนข้อความของ code ทั้งระบบ** (ตอน init — เช่น แปลเป็นภาษาอื่นหรือปรับถ้อยคำ)
มีผลกับทุก field ที่ใช้ code นั้น:

```go
func init() {
    valid.SetMessage("REQUIRED", "{field} จำเป็นต้องกรอก")
    valid.SetMessage("INVALID_EMAIL", "รูปแบบอีเมลไม่ถูกต้อง")
}
```

**3. กำหนดเฉพาะ rule ใน chain** ด้วย `.Message(...)` — เปลี่ยนข้อความของ rule ที่อยู่
**ติดกันก่อนหน้า** และใช้เฉพาะเมื่อ rule นั้นคือตัวที่ไม่ผ่าน
แต่ละ rule ของ field เดียวกันจึงมีข้อความคนละแบบได้:

```go
v.Str("password", r.Password).
    Required().Message("Password is required").
    Min(8).Message("Password must be at least 8 characters")
// empty password → "Password is required"
// "abc"          → "Password must be at least 8 characters"
```

```go
v.Int("age", r.Age).
    Required().Message("อายุจำเป็นต้องกรอก").
    Between(18, 150).Message("อายุต้องอยู่ระหว่าง 18–150 ปี")
```

`.Message()` ผูกกับ rule ที่อยู่ก่อนหน้าเท่านั้น:
- **ไม่มีผลอะไร** ถ้า rule นั้นผ่านหรือถูกข้าม และถ้า field ถูกต้องอยู่แล้ว
- เปลี่ยนแค่ข้อความสำหรับคน ส่วน `Code` สำหรับเครื่องยังเหมือนเดิม
- ยังหยุดที่ตัวแรกที่ไม่ผ่าน จึงมีหนึ่ง violation ต่อ field (ของ rule แรกที่ไม่ผ่าน
  พร้อมข้อความที่ผูกไว้กับ rule นั้น)

> `Must(field, code, ok)` (ตรวจข้าม field) เอาข้อความมาจาก catalog ตาม `code` —
> หรือต่อด้วย `.Message(...)` เพื่อเขียนข้อความตรงจุดที่เรียก เหมือน rule ของ field builder:
>
> ```go
> v.Must("redirect_url", "REQUIRED", r.RedirectURL != nil || r.FailRedirectURL == nil).
>     Message("redirect_url is required when fail_redirect_url is set")
> ```
>
> `.Message` ผูกกับ `Must` ที่อยู่ติดกันก่อนหน้าเท่านั้น และไม่มีผลอะไรถ้า `Must`
> นั้นผ่าน หรือ field นั้นไม่ผ่านไปก่อนแล้ว

> **i18n:** เรียก `SetMessage` ตาม locale ตอน startup (หรือสลับ catalog ทั้งชุด)
> code คงที่เสมอ ฝั่ง client จึงแปลเองตาม `code` ได้ด้วย

<a id="conditional-cross-field-validation"></a>

## ตรวจแบบมีเงื่อนไขและตรวจข้าม field

rule ที่ขึ้นกับ field อื่น ใช้ `When` (บล็อกที่ทำงานตามเงื่อนไข) กับ `Must`
(predicate อะไรก็ได้ → violation บน field)

**บังคับกรอกแบบมีเงื่อนไข** — ตรวจ field นี้เฉพาะเมื่ออีก field บอกให้ตรวจ:

```go
func (r *NotifyRequest) Valid(ctx core.IContext) core.IError {
    v := valid.New(ctx)
    v.Bool("notify", r.Notify).Required()

    // notify_email is required (and must be an email) only when notify == true
    v.When(r.Notify != nil && *r.Notify, func(v *valid.Validator) {
        v.Str("notify_email", r.NotifyEmail).Required().Email()
    })
    return v.Error()
}
```

**Discriminated union** — ใช้ rule คนละชุดตาม `type`:

```go
v.Str("type", r.Type).Required().In("person", "company")
if r.Type != nil {
    switch *r.Type {
    case "person":
        v.Str("first_name", r.FirstName).Required()
        v.Str("last_name", r.LastName).Required()
    case "company":
        v.Str("company_name", r.CompanyName).Required()
        v.Str("tax_id", r.TaxID).Required().Length(13, 13)
    }
}
```

**ตรวจข้าม field** — เทียบสอง field ด้วย `Must(field, code, ok, data...)`:

```go
// end must be after start
v.Must("end_at", "INVALID_DATE_RANGE",
    r.StartAt == nil || r.EndAt == nil || r.EndAt.After(*r.StartAt),
    map[string]any{"other": "start_at"})

// password confirmation
v.Must("password_confirm", "MISMATCH",
    r.Password != nil && r.PasswordConfirm != nil && *r.Password == *r.PasswordConfirm)
```

**ต้องมีตัวเดียวพอดี** — field ที่ส่งมาพร้อมกันไม่ได้:

```go
hasEmail := r.Email != nil && *r.Email != ""
hasPhone := r.Phone != nil && *r.Phone != ""
v.Must("contact", "REQUIRED_ONE_OF", hasEmail != hasPhone) // XOR: exactly one
```

code ที่ตั้งเองจะได้ข้อความกลางๆ เป็น default ถ้าอยากได้ข้อความเฉพาะ ให้ลงทะเบียนตอน init:

```go
func init() {
    valid.SetMessage("INVALID_DATE_RANGE", "The {field} field must be after {other}")
    valid.SetMessage("MISMATCH", "The {field} field does not match")
}
```

<a id="reusable-nested-validators"></a>

## validator ซ้อนที่ใช้ซ้ำได้

นิยามชิ้นส่วนของ request ครั้งเดียวเป็น `IValidatable` (มี method
`Validate(v *valid.Validator)`) แล้วใช้ซ้ำได้ — ใช้เดี่ยวๆ, ซ้อนใต้ field หรือใช้กับทั้ง slice

```go
type AddressRequest struct {
    Street *string `json:"street"`
    Zip    *string `json:"zip"`
}

// rules live here, once
func (r *AddressRequest) Validate(v *valid.Validator) {
    v.Str("street", r.Street).Required()
    v.Str("zip", r.Zip).Required().Length(5, 5)
}

// standalone request: Valid delegates to the shared rules
func (r *AddressRequest) Valid(ctx core.IContext) core.IError {
    return valid.Run(ctx, r)
}
```

**ซ้อนใต้ field** — `Nested` เติม `name.` ไว้หน้าทุก violation:

```go
type CheckoutRequest struct {
    BillingAddress  *AddressRequest `json:"billing_address"`
    ShippingAddress *AddressRequest `json:"shipping_address"`
}

func (r *CheckoutRequest) Valid(ctx core.IContext) core.IError {
    v := valid.New(ctx)
    v.Nested("billing_address", r.BillingAddress)   // → billing_address.zip, ...
    v.Nested("shipping_address", r.ShippingAddress) // → shipping_address.street, ...
    return v.Error()
}
```

**slice ของ object ซ้อน** — `EachNested` เติม `name.<index>.` ไว้ข้างหน้า:

```go
type OrderRequest struct {
    Items []*ItemRequest `json:"items"`
}

func (r *OrderRequest) Valid(ctx core.IContext) core.IError {
    v := valid.New(ctx)
    v.Int("total", r.Total).Required().Min(0)
    valid.EachNested(v, "items", r.Items)  // → items.0.name, items.1.qty, ...
    return v.Error()
}
```

type `AddressRequest`/`ItemRequest` ตัวเดิมใช้ซ้ำได้ทุกที่ โดย rule ของมันอยู่ที่เดียว
ข้างใน `Validate` ใช้ `v.Ctx()` หยิบ context มาใช้กับ DB rule (`Unique`/`Exists`) ได้

## Best practices

- **validate ที่ขอบเดียว** — request และ job parameter ตรวจตรงจุดเข้า ส่วน service ชั้นใน
  รับค่าที่ผ่านการตรวจแล้ว การตรวจซ้ำหลายชั้นทำให้กฎสองชุดค่อยๆ ไม่ตรงกัน
- **normalizer มาก่อน rule** — `.Trim().Lower()` แล้วค่อย `.Required().Email()` เพราะ
  rule ทำงานตามลำดับที่เรียก
- **`Required()` กับ `NotBlank()` ตอบคนละคำถาม** — บังคับกรอกและต้องมีเนื้อจริงเขียนคู่กัน
- **enum ใช้ `In(...)` ไม่ใช่ตรวจเองใน service** — และคอลัมน์ที่ client เลือกได้
  (`order_by`, `filter`) ต้องมี allow-list เสมอ
- **กฎที่แตะ database ใช้ `Unique`/`Exists`** แทน query เอง มันผูก context ของ request
  อยู่แล้ว จึงถูกยกเลิกพร้อมกันเมื่อ client ตัดสาย
- **code สำหรับเครื่อง message สำหรับคน** — frontend ควร branch จาก `code` ไม่ใช่จาก
  ข้อความ เพราะข้อความเปลี่ยนได้เมื่อไหร่ก็ได้
- **payload ของ job ใช้ builder ตัวเดียวกัน** — แต่ระวังว่า scheduled run ไม่มี parameter
  จึงห้ามใส่ `Required()` ในสิ่งที่ตั้งเวลาไว้ ([Jobs](./jobs-defining.md#parameters))
- **อย่าเขียนกฎธุรกิจที่ต้องอ่านหลายตารางลงใน `Valid`** — ตรวจรูปแบบที่นี่ ตรวจเงื่อนไข
  ที่ service ซึ่งเป็นที่ที่ transaction อยู่
