# Uploading

```go
// content type is guessed from the extension
err := ctx.Storage().Put("avatars/u1.png", fileReader)

// ...or given, along with anything else S3 stores
err = ctx.Storage().Put("reports/2026.pdf", r, core.StoragePutOptions{
    ContentType:  "application/pdf",
    Attachment:   "รายงานประจำปี.pdf",   // Content-Disposition, non-ASCII safe
    CacheControl: "public, max-age=31536000",
    Metadata:     map[string]string{"owner": "u-1"},
})

err = ctx.Storage().PutBytes("keys/1.pem", pem)
```

body ที่ใหญ่หรือไม่รู้ขนาดจะถูกแบ่ง upload เป็น part memory ที่ใช้จึงขึ้นกับขนาดของ part
ไม่ใช่ขนาดของไฟล์ `Put` เลยรับ `io.Reader` อะไรก็ได้ ทั้ง body ของ HTTP request, `*os.File`
หรือ pipe จากตัว generate โดยไม่ต้อง buffer ทั้งก้อนก่อน

## Options

```go
type StoragePutOptions struct {
    ContentType        string
    Attachment         string   // Content-Disposition, as a download filename
    ContentDisposition string   // set verbatim, overriding Attachment
    ContentEncoding    string
    CacheControl       string
    Metadata           map[string]string
    Public             bool
}
```

### ContentType

ถ้าไม่ระบุ จะเดาจากนามสกุลของ key และถ้าเดาไม่ได้จะใช้ `application/octet-stream`
ค่านี้สำคัญกว่าที่คิด เพราะเป็นสิ่งที่ browser เชื่อตอน serve object: PNG ที่เก็บเป็น
`application/octet-stream` จะถูกดาวน์โหลดแทนที่จะแสดงผล ส่วนไฟล์ HTML ที่เก็บเป็น `text/html`
จะ**แสดงผล** ซึ่งเป็นช่องโหว่ stored XSS ถ้าผู้ใช้ upload ไฟล์แบบนั้นได้

```go
// ✅ decide the type yourself for anything a user supplied
ctx.Storage().Put(key, src, core.StoragePutOptions{
    ContentType: "application/octet-stream",
    Attachment:  file.Filename,     // forces a download, never renders
})
```

การเชื่อ header `Content-Type` ที่ browser ส่งมาตอน upload ก็คือการเชื่อคนที่ upload
ให้ตรวจชนิดจากเนื้อไฟล์ ทำ allowlist หรือบังคับให้ดาวน์โหลด

### Attachment

ตั้ง `Content-Disposition` ให้ object ถูกดาวน์โหลดด้วยชื่อไฟล์ที่เลือก แทนที่จะแสดงผลใน browser
ชื่อที่ไม่ใช่ ASCII จะ encode ให้ถูกต้อง ชื่อไฟล์ภาษาไทยจึงไปถึงปลายทางเป็นภาษาไทย:

```go
core.StoragePutOptions{Attachment: "รายงานประจำปี.pdf"}
```

ตัว header เองเป็น ASCII เสมอ: ชื่อจริงส่งไปใน `filename*` แบบ percent-encoded ส่วน `filename`
เป็นชื่อแทนที่ใส่ `_` แทนทุกตัวอักษรที่ header เก็บไม่ได้ (`รายงาน.pdf` → `______.pdf`)
เผื่อ client ที่เก่าเกินกว่าจะอ่านตัวแรกได้ browser ใช้ `filename*`

ตัวนี้เองที่ทำให้ใช้ UUID เป็น *key* ได้ โดยที่ผู้ใช้ยังได้ชื่อไฟล์ที่อ่านรู้เรื่อง
และควรทำแบบนี้ เพราะ key ต้องเดาไม่ได้ ส่วนชื่อไฟล์ต้องอ่านออก ซึ่งเป็นคนละหน้าที่กัน

### CacheControl

ฝังไปกับ object ตั้งแต่ตอนเขียน และส่งออกไปทุกครั้งที่อ่าน CDN ที่วางหน้า bucket
จะคุ้มก็เพราะค่านี้:

```go
// immutable content under a content-addressed key
CacheControl: "public, max-age=31536000, immutable"

// something that can change under a stable key
CacheControl: "public, max-age=60"
```

object ที่ตั้ง `max-age` ยาวไว้ใต้ key ที่**คงที่** ในทางปฏิบัติถือว่า update ไม่ได้
เพราะ cache จะถือของเก่าไว้ ถ้าจะ cache นานต้องใช้ key ที่สร้างจากเนื้อหา (content-addressed)

### Metadata

กลายเป็น header `x-amz-meta-*` และได้คืนมาตอนเรียก `Stat`:

```go
Metadata: map[string]string{"owner": "u-1", "original": file.Filename}
```

เหมาะกับข้อมูลเล็กๆ ที่ควรติดไปกับ object แต่**ไม่ใช่** database: query ไม่ได้
ดูได้ทีละ object เท่านั้น และค่าใน header ต้องเป็น ASCII อะไรที่จะใช้ค้นหาควรเก็บเป็น row

### Public

เปิดให้ทุกคนอ่าน object ได้ผ่าน object ACL ใช้ได้เฉพาะ bucket ที่ยังอนุญาต ACL
**S3 bucket สมัยใหม่ส่วนใหญ่ไม่อนุญาตแล้ว** และ serve object ที่เป็น public ผ่าน bucket policy
หรือ CDN แทน ควรตั้งค่าที่ bucket มากกว่าไล่ตั้งทีละ object

<a id="uploading-from-an-http-request"></a>

## Upload จาก HTTP request

```go
const maxUpload = 10 << 20   // 10 MiB

// ชนิดที่รับ คู่กับนามสกุลที่ service ตั้งให้เอง
var allowedTypes = map[string]string{
    "image/png":       ".png",
    "image/jpeg":      ".jpg",
    "application/pdf": ".pdf",
}

func Upload(c core.IHTTPContext) error {
    file, err := c.FormFile("file")
    if err != nil {
        return c.NewError(err, errmsgs.BadRequest)
    }
    if file.Size > maxUpload {
        return emsgs.FileTooLarge
    }

    src, err := file.Open()
    if err != nil {
        return c.NewError(err, errmsgs.BadRequest)
    }
    defer src.Close()

    // ดูชนิดจากเนื้อไฟล์ ไม่ใช่จาก header หรือนามสกุลที่ client ส่งมา
    head := make([]byte, 512)
    n, err := io.ReadFull(src, head)
    if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
        return c.NewError(err, errmsgs.BadRequest)
    }
    contentType := http.DetectContentType(head[:n])
    ext, ok := allowedTypes[contentType]
    if !ok {
        return emsgs.UnsupportedFileType
    }
    if _, err := src.Seek(0, io.SeekStart); err != nil {      // ย้อนกลับไปต้นไฟล์ก่อนส่งต่อ
        return c.NewError(err, errmsgs.InternalServerError)
    }

    key := "uploads/" + utils.NewUUID() + ext
    if err := c.Storage().Put(key, src, core.StoragePutOptions{
        ContentType: contentType,
        Attachment:  file.Filename,       // ชื่อเดิมอยู่ตรงนี้ ไม่ใช่ใน key
    }); err != nil {
        return c.NewError(err, err)
    }
    return c.JSON(http.StatusCreated, map[string]any{"key": key})
}
```

```go
// body คือไฟล์บวกกรอบของ multipart เพดานจึงต้องกว้างกว่าไฟล์ที่ใหญ่ที่สุดที่รับ
e.POST("/uploads", h.Upload, core.BodyLimit(maxUpload+1<<20))
```

`emsgs` คือ error ของ service เอง — `FileTooLarge` / `UnsupportedFileType` ไม่ได้อยู่ใน `errmsgs` ของ core
เพราะไฟล์ใหญ่แค่ไหนและชนิดไหนที่รับได้เป็นเรื่องของแต่ละ service ([Service Errors](./service-errors.md))

มีห้าเรื่องที่โค้ดข้างบนทำถูก และโค้ดที่เขียนเองมักพลาด:

1. **ชนิดของไฟล์มาจากเนื้อไฟล์** `file.Header.Get("Content-Type")` เป็นแค่สิ่งที่ client อ้าง ถ้าเก็บตามนั้น
   ใครก็ upload HTML ที่อ้างว่าเป็น `text/html` แล้วให้ service ของเรา serve ให้ (stored XSS)
2. **generate key เอง** `file.Filename` เป็นค่าที่ผู้โจมตีกำหนดได้ และผู้ใช้สองคนที่ upload
   `cv.pdf` ต้องไม่ชนกัน นามสกุลก็มาจากตารางของเรา ไม่ใช่จากชื่อไฟล์
3. **ปิด reader** ด้วย `defer src.Close()`
4. **ไม่ buffer อะไรเลย** `src` ถูก stream ผ่านไปตรงๆ อ่านเข้า memory แค่ 512 byte
5. **คืน key กลับไป** client จึงอ้างถึง object ได้ โดยที่ service ไม่ต้องเดา URL ให้

<a id="validating-before-you-store"></a>

### ตรวจก่อนเก็บ

`file.Size` มาจาก multipart parser จึงเป็นขนาดจริง แต่กว่าจะถึงตรงนั้น body ทั้งก้อนก็เข้ามาถึง
process แล้ว ตัวที่ปฏิเสธได้ก่อนคือ [`core.BodyLimit`](./http.md#ขนาดของ-body) บน route ถ้าไม่ตั้ง route นี้ใช้เพดาน
10 MB ของทั้ง server ส่วนไฟล์ที่ใหญ่จริงๆ ไม่ต้องให้ผ่าน service เลย ใช้
[presigned upload](./storage-presign.md#presigned-put-direct-browser-upload)

`http.DetectContentType` รู้จักรูปภาพ, PDF, วิดีโอ และ archive ทั่วไป แต่เห็น `.docx` กับ `.xlsx` เป็น
`application/zip` และเห็น CSV เป็น `text/plain; charset=utf-8` ชนิดพวกนี้ต้องเปิดดูข้างในเอง หรือรับแบบ
**ไม่เชื่อชนิดเลย** แล้วบังคับให้ดาวน์โหลดอย่างเดียว:

```go
core.StoragePutOptions{
    ContentType: "application/octet-stream",
    Attachment:  file.Filename,
}
```

<a id="writing-a-generated-file"></a>

## เขียนไฟล์ที่ generate ขึ้นมา

อะไรก็ตามที่ผลิต byte ออกมา stream เข้า `Put` ได้โดยไม่ต้องมีไฟล์ชั่วคราว
แค่ generate จากฝั่งหนึ่งของ pipe:

```go
pr, pw := io.Pipe()

go func() {
    err := writeCSV(pw, rows)      // whatever produces the bytes
    _ = pw.CloseWithError(err)     // an error here fails the Put
}()

if err := ctx.Storage().Put(key, pr, core.StoragePutOptions{
    ContentType: "text/csv",
    Attachment:  "report.csv",
}); err != nil {
    return err
}
```

จุดสำคัญคือ `CloseWithError` ถ้าไม่มี ตัว generate ที่ fail กลางทางจะทิ้ง object ที่ขาดครึ่งไว้
โดยที่ upload *สำเร็จ*

<a id="uploads-and-transactions"></a>

## Upload กับ transaction

upload rollback ไม่ได้ ถ้าการเขียน database กับการ upload ต้องตรงกัน
ลำดับที่ fail แล้วเสียหายน้อยที่สุดคือ:

1. upload ไปที่ key ชั่วคราวหรือ key แบบ content-addressed
2. commit row ที่อ้างถึง key นั้น
3. (จะทำหรือไม่ก็ได้) `Move` ไปไว้ที่จริง

object ที่ไม่มีใครอ้างถึงแค่เปลืองที่ และ lifecycle rule เก็บกวาดให้ได้
แต่ row ที่ชี้ไปยัง object ที่ไม่เคยถูกเขียนคือหน้าเว็บที่พัง

```go
tmpKey := "tmp/" + utils.NewUUID()
if err := ctx.Storage().Put(tmpKey, src); err != nil {
    return err
}

if err := repo.Transaction(func(tx *gorm.DB) error {
    doc.Key = tmpKey
    return repository.NewWithDB[Document](ctx, tx).Create(&doc)
}); err != nil {
    _ = ctx.Storage().Delete(tmpKey)   // best effort; the lifecycle rule is the backstop
    return err
}
```

อย่า upload *ข้างใน* transaction เด็ดขาด ดู
[Transactions](./database-transactions.md#what-belongs-inside)

<a id="long-uploads-and-the-request-context"></a>

## Upload ที่ใช้เวลานานกับ context ของ request

`ctx.Storage()` ผูกกับ request ถ้า client ตัดการเชื่อมต่อ upload ก็ถูกยกเลิก ซึ่งปกติก็ถูกแล้ว
แต่ถ้าเป็น upload ที่ต้องทำให้จบไม่ว่ายังไง เช่น request เป็นคนเริ่มแต่ [job](./jobs.md)
เป็นเจ้าของ ให้ผูกกับ context อื่น:

```go
bg, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
defer cancel()

err := ctx.Storage().WithContext(bg).Put(key, r)
```
