# Utils (ตัวช่วยเรื่อง pointer และการแปลงค่า)

`github.com/pskclub/mine-core/v2/utils` คือชุด generic เล็กๆ ที่ไม่มี dependency
สำหรับงานสลับ pointer กับ enum ไปมาตอน map จาก request เป็น model

<a id="pointer-basics"></a>

## พื้นฐานเรื่อง pointer

```go
p := utils.ToPointer("hello")          // string  → *string
v := utils.ToNonPointer(p)             // *string → string (zero value if nil)
v := utils.ToNonPointerOr(p, "def")    // *string → string, "def" if nil
```

<a id="converting-enum-pointers"></a>

## แปลง pointer ของ enum

DTO ของ request มักถือ `*string` แต่ model ต้องการ `*SomeEnum` (คือ `type SomeEnum string`)
แทนที่จะเขียนยาวๆ แบบ deref → แปลง → ทำเป็น pointer ใหม่:

```go
// before — long and easy to get wrong
var projectType *models.PMOProjectType
if input.Type != nil {
    projectType = utils.ToPointer(models.PMOProjectType(utils.ToNonPointer(input.Type)))
}

// after — one nil-safe call
projectType := utils.PtrConvert[models.PMOProjectType](input.Type)
```

เขียนแทรกใน struct literal ก็ยังสั้น:

```go
pmoProject := &models.PMOProject{
    BaseModel:   models.NewBaseModel(),
    Name:        input.Name,
    Status:      models.PMOProjectStatusIntro,
    Type:        utils.PtrConvert[models.PMOProjectType](input.Type), // *string → *PMOProjectType
    Code:        input.Code,
    CreatedByID: utils.ToPointer(s.ctx.GetUser().ID),
}
```

ใช้ได้ทั้งสองทิศทาง (เช่น ตอนสร้าง DTO ขาออก):

```go
resp.Type = utils.PtrConvert[string](pmoProject.Type) // *PMOProjectType → *string
```

ระบุ `R` เอง ส่วน type ต้นทาง compiler อนุมานให้ ส่ง `nil` เข้า → ได้ `nil` ออก

<a id="numeric-enums"></a>

## Enum ที่เป็นตัวเลข

ถ้าเป็น `type Priority int` หรือแบบเดียวกัน ให้ใช้ `PtrConvertNum`:

```go
priority := utils.PtrConvertNum[models.Priority](input.Priority) // *int → *models.Priority
```

<a id="anything-else-—-mapptr"></a>

## กรณีอื่นๆ — MapPtr

การแปลงที่ซับซ้อนกว่านั้น (struct, การจัดรูปแบบ) ให้ส่ง function เข้าไป และยังปลอดภัยกับ nil เหมือนเดิม:

```go
createdAt := utils.MapPtr(model.CreatedAt, func(t time.Time) string {
    return t.Format(time.RFC3339)
})
```

## API

```go
func ToPointer[T any](v T) *T
func ToNonPointer[T any](p *T) T
func ToNonPointerOr[T any](p *T, def T) T
func PtrConvert[R ~string, T ~string](p *T) *R    // string enums
func PtrConvertNum[R Numeric, T Numeric](p *T) *R // numeric enums
func MapPtr[T, R any](p *T, fn func(T) R) *R       // custom conversions
```

## Slices

```go
utils.DerefSlice([]*string{p1, nil, p3})      // []*T → []T (zero for nil)
utils.PtrSlice([]int{1, 2})                   // []T  → []*T
utils.Map([]int{1, 2}, func(n int) int { return n*2 })   // → [2 4]
utils.Filter(xs, func(x T) bool { return ... })
utils.Contains([]string{"a", "b"}, "b")       // true
utils.Unique([]int{1, 2, 2, 3})               // [1 2 3]
```

<a id="json-structs"></a>

## JSON และ struct

ตัวช่วยแปลงทุกตัว **คืนค่ากลับมาเลย** ไม่มี parameter ขาออกแบบ `&dst` แค่ระบุ type ของผลลัพธ์
แล้ว compiler เช็กให้:

```go
user, err := utils.JSONParse[User](body)      // unmarshal, friendly type-error message
ids,  err := utils.JSONParse[[]string](body)  // works for any T, not just structs
dto,  err := utils.MapTo[UserDTO](userModel)  // struct/map → struct via JSON
m,    err := utils.StructToMap(userModel)     // → map[string]any
payload, err := utils.Copy[CreatePayload](input) // deep copy matching fields (jinzhu/copier)
list, err := utils.Copy[[]NoteDTO](notes)        // slices too

utils.JSONToString(v)   // compact JSON string ("" on error)
utils.StructToString(v) // pretty (indented) JSON string
utils.IsEmpty(v)        // nil or zero value (any type, via reflect)
utils.IsZero(v)         // zero value (comparable — no reflection)
```

เมื่อ field ไม่ตรง type `JSONParse` จะบอกด้วยข้อความที่ส่งต่อให้ผู้เรียกได้เลย
(`the age field must be int type`) นี่คือเหตุผลที่มีตัวนี้อยู่คู่กับ `json.Unmarshal` ธรรมดา

`IsEmpty` ถือว่า slice/map ที่เป็น nil คือว่าง แต่ตัวที่จองไว้แล้วและยังไม่มีข้อมูลถือว่าไม่ว่าง
ถ้าส่ง `nil` เปล่าๆ compiler อนุมาน type parameter ไม่ได้ ให้เขียน `utils.IsEmpty[any](nil)`

## UUID / time

```go
utils.NewUUID()        // random UUID string
utils.IsUUID(s)        // validate (fixed vs v1)
utils.ParseUUID(s)     // (uuid.UUID, error)
utils.NowPtr()         // *time.Time = now
```

## Crypto / encoding

```go
utils.SHA256(s) / SHA384(s) / SHA512(s)   // hex digests
utils.MD5(s)                              // checksums/etags only (not security)
utils.Base64Encode(s) / Base64Decode(s)
utils.HexEncode(b) / HexDecode(s)
utils.HashPassword(pw)                    // bcrypt → (string, error)
utils.ComparePassword(hash, pw)           // bool
```

<a id="changes-from-v1"></a>

## สิ่งที่เปลี่ยนจาก v1

| v1 | v2 |
|---|---|
| `GetString/GetInt/GetBool/…` | `ToNonPointer[T]` (generic) + `ToNonPointerOr` |
| `GetArrayString` | `DerefSlice[T]` (generic) |
| `GetUUID` | `NewUUID` |
| `GetCurrentDateTime` | `NowPtr` |
| `NewSha256/384/512` | `SHA256/384/512` |
| `GetMD5Hash` | `MD5` |
| `HashPassword` คืน `*string` | คืน `string` |
| `IsUUID` (`FromBytes` ทำงานผิด) | แก้แล้ว (`uuid.Parse`) |
| DID / keypair ของ ECDSA-RSA / sign-verify / `GetBigNumber` (0x/0b) / `MockExplorer` | **เอาออกแล้ว** — เป็นเรื่องเฉพาะ domain ควรอยู่ใน service ที่ใช้ |
| `utils.IsStrIn` / `IsExists` (govalidator+gorm) | **เอาออกแล้ว** — ใช้ package [`valid`](./validation.md) |
| `JSONParse(body, &dst)` | `JSONParse[T](body) (T, error)` |
| `MapToStruct(src, &dst)` | `MapTo[T](src) (T, error)` |
| `Copy(&dst, src)` | `Copy[T](src) (T, error)` |
| `StructToStringNoPretty` | `JSONToString` |
