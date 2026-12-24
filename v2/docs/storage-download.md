# Reading & listing

## Reading

```go
body, err := ctx.Storage().Get("avatars/u1.png")   // streams
if errors.Is(err, core.ErrObjectNotFound) {
    return c.NewError(err, errmsgs.NotFound)       // a 404, not a server error
}
defer body.Close()
io.Copy(dst, body)

data, err := ctx.Storage().GetBytes("small.json")  // whole object in memory
```

`Get` คืน `io.ReadCloser` **ต้องปิดด้วย** body ที่ไม่ปิดจะยึด HTTP connection จาก pool ของ SDK ไว้
handler ที่ leak request ละหนึ่งตัวจะทำให้ connection หมด ไม่ใช่ memory หมด
ซึ่งเป็นอาการล่มที่งงกว่ากันมาก

`GetBytes` ใช้กับ object เล็กๆ เท่านั้น มันก็คือ `Get` บวก `io.ReadAll` ขนาดที่รับได้จึงขึ้นกับว่า
ยอมให้ caller แต่ละรายที่เรียกเข้ามาพร้อมกันใช้ memory เท่าไหร่

<a id="serving-an-object-through-the-service"></a>

### ส่ง object ผ่าน service

```go
func Download(c core.IHTTPContext) error {
    info, err := c.Storage().Stat(key)
    if errors.Is(err, core.ErrObjectNotFound) {
        return c.NewError(err, errmsgs.NotFound)
    }
    if err != nil {
        return err
    }

    body, err := c.Storage().Get(key)
    if err != nil {
        return err
    }
    defer body.Close()

    c.Response().Header().Set("Content-Length", strconv.FormatInt(info.Size, 10))
    return c.Stream(http.StatusOK, info.ContentType, body)
}
```

ใช้วิธีนี้เมื่อต้อง**ตรวจ**สิทธิ์ เช่น เอกสารส่วนตัวหรือไฟล์ของผู้ใช้แต่ละคน นอกนั้นใช้
[presigned link](./storage-presign.md) ดีกว่า เพราะการ proxy ทำให้ทุก byte วิ่งผ่าน service
และดาวน์โหลดไฟล์ใหญ่ครั้งเดียวก็ยึดที่ของ request หนึ่งตัวไว้จนกว่าจะเสร็จ

## Metadata

```go
info, err := ctx.Storage().Stat("avatars/u1.png")
```

```go
type StorageObject struct {
    Key          string    // without the storage prefix
    Size         int64
    ContentType  string
    ETag         string
    LastModified time.Time
    Metadata     map[string]string
}
```

`Stat` ไม่ดึง body ของ object เลย จึงเป็นวิธีที่ถูกสำหรับตอบว่า "ใหญ่แค่ไหน"
"เปลี่ยนเมื่อไหร่" "เก็บอะไรไว้คู่กับมันบ้าง"

```go
ok, err := ctx.Storage().Exists("avatars/u1.png")   // absence is not an error
```

`Exists` คือ `Stat` ที่แปลงกรณีไม่พบเป็น `false` ถ้าแค่เช็คให้ใช้ตัวนี้
ถ้าอยากได้ทั้งคำตอบ*และ* metadata ให้ใช้ `Stat` จะได้ไม่ต้องเสียสอง round trip

> เรียก `Exists` ก่อน `Get` คือเสียสอง round trip เพื่อตอบคำถามเดียว
> แถม object อาจหายไประหว่างนั้นได้ ให้ `Get` ไปเลยแล้วจัดการ
> `ErrObjectNotFound`

## Listing

```go
objects, err := ctx.Storage().List("users/1/")
objects, err = ctx.Storage().List("users/", core.StorageListOptions{Limit: 100})
```

`List` ไล่ pagination ให้เอง ถ้าไม่ใส่ `Limit` จะได้ object **ทุกตัว** ใต้ prefix
ซึ่งถ้า bucket ใหญ่ก็คือหลาย round trip กับ slice ก้อนใหญ่ ใส่ไว้เสมอ เว้นแต่รู้แน่ว่า prefix นั้นเล็ก

key ที่ได้กลับมา**ไม่มี** prefix ของ storage เป็นชื่อเดียวกับตอนที่เขียน
เอาผลจากการ list ไปใส่ `Get` หรือ `Delete` ต่อได้เลย

```go
tenant := ctx.Storage().WithPrefix("tenants/" + id)
for _, obj := range mustList(tenant.List("exports/")) {
    tenant.Get(obj.Key)      // the same name that came back
}
```

<a id="listing-is-not-a-database-index"></a>

### List ไม่ใช่ index ของ database

S3 list key ตามลำดับตัวอักษร ไม่มี "เรียงตามวันที่" ไม่มี "สิบไฟล์ที่ใหญ่ที่สุด"
และ filter ได้แค่ prefix อยากได้อย่างอื่นต้อง list ทั้งหมดแล้วมา sort ใน memory

ถ้าต้อง query object ให้เก็บ row ไว้หนึ่งแถวต่อหนึ่ง object:

| คำถาม | ถามที่ไหน |
|---|---|
| "ไฟล์ใน folder นี้" | `List` |
| "upload ล่าสุดห้าไฟล์ของผู้ใช้คนนี้" | database |
| "ทุกไฟล์ที่ใหญ่กว่า 10MB" | database |
| "มี key นี้ไหม" | `Exists` |

design ที่อยู่ได้ยาวคือ database เป็น index, storage เก็บ byte และ key เป็นตัว join
service ที่ใช้ `List` แทน query จะช้าลงทุกเดือน ไม่ว่าจะมีใครแก้โค้ดหรือเปล่า

<a id="copying-and-moving"></a>

## Copy และ move

```go
err := ctx.Storage().Copy("tmp/upload.png", "avatars/u1.png")   // server-side
err = ctx.Storage().Move("tmp/upload.png", "avatars/u1.png")    // copy + delete
```

`Copy` เกิดขึ้น**ข้างใน S3** byte ไม่เคยเดินทางมาถึง service การ copy object ขนาด 2GB
จึงเสียแค่ API call เดียว ไม่ใช่รับส่งข้อมูลขาละ 2GB

`Move` คือ copy แล้วตามด้วย delete เพราะ S3 ไม่มีการ rename มันจึงไม่ atomic
ถ้า fail ระหว่างสองขั้นนี้ key จะเหลืออยู่ทั้งคู่ สำหรับ pattern ที่ย้าย upload ชั่วคราวไปไว้ที่จริง
การ fail แบบนี้ไม่มีผลเสีย เพราะ lifecycle rule จะกวาด key ชั่วคราวให้

## Deleting

```go
err := ctx.Storage().Delete("a.png", "b.png")          // batched, 1000 per call
n, err := ctx.Storage().DeleteByPrefix("users/1/")     // a whole "folder"
```

`Delete` รับ key กี่ตัวก็ได้ แล้วแบ่งเป็น call ละ 1000 ตัว ซึ่งเป็นเพดานของ S3
key ที่ไม่มีอยู่ไม่ถือเป็น error ลบซ้ำได้ไม่มีปัญหา โค้ดเก็บกวาดจึง idempotent โดยไม่ต้องทำอะไรเพิ่ม

`DeleteByPrefix` จะ list ก่อนแล้วค่อยลบ จึงเป็น *O(objects)*: prefix ที่มีหนึ่งแสน object คือหนึ่งร้อย
round trip ใช้กับสิ่งที่ผู้ใช้สั่งได้ ("ลบ tenant นี้") แต่ไม่เหมาะกับการเก็บกวาดประจำ
ซึ่งควรเป็นหน้าที่ของ
[bucket lifecycle rule](./storage-setup.md#lifecycle-rules-belong-on-the-bucket)

> `DeleteByPrefix("")` บน handle ที่ไม่มี prefix จะลบ **ของใน bucket ทั้งหมด**
> ไม่มีการถามยืนยัน และกู้คืนไม่ได้ เว้นแต่ bucket เปิด versioning ไว้
> ให้สร้าง prefix ตรงๆ และอย่าสร้างจาก input ของผู้ใช้เด็ดขาด

<a id="deleting-is-forever"></a>

### ลบแล้วลบเลย

ถ้า bucket ไม่มี versioning หรือ object lock การลบคือถาวร ไม่มีถังขยะให้กู้
อะไรที่ผู้ใช้สั่งลบเองได้ ปกติควรทำเป็น soft delete: mark ที่ row ว่าลบแล้ว
แล้วให้ lifecycle rule ลบ object ทีหลังเมื่อพ้นช่วงผ่อนผัน

<a id="streaming-between-two-stores"></a>

## Stream ระหว่างสอง store

ทั้งการอ่านและการเขียนเป็น stream การย้าย object ข้าม bucket หรือข้าม backend
จึงไม่ต้องมีไฟล์ชั่วคราวและไม่ต้อง buffer ทั้งก้อน:

```go
body, err := src.Get(key)
if err != nil {
    return err
}
defer body.Close()

info, err := src.Stat(key)
if err != nil {
    return err
}
return dst.Put(key, body, core.StoragePutOptions{
    ContentType: info.ContentType,
    Metadata:    info.Metadata,
})
```

ถ้าอยู่ใน bucket เดียวกัน ให้ใช้ `Copy` แทน เพราะไม่ต้องย้าย byte เลย
