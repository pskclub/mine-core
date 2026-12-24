# Links

presigned URL ให้ client อ่านหรือเขียน object **ตัวเดียว** ได้ในเวลาจำกัด โดยไม่ต้องมี credential
กลไกนี้คือสิ่งที่ทำให้ไฟล์ใหญ่ไม่ต้องผ่าน service เลย

<a id="presigned-get-temporary-download"></a>

## Presigned GET (ดาวน์โหลดชั่วคราว)

```go
url, err := ctx.Storage().PresignGet("docs/1.pdf", 15*time.Minute)

// ...that downloads under a chosen filename
url, err = ctx.Storage().PresignGet("docs/1.pdf", 15*time.Minute,
    core.StoragePresignOptions{Attachment: "report.pdf"})

// ...or is served as a different type than it was stored as
url, err = ctx.Storage().PresignGet("docs/1.pdf", 15*time.Minute,
    core.StoragePresignOptions{ContentType: "application/octet-stream"})
```

pattern ใน handler คือตรวจสิทธิ์ก่อน แล้วค่อยคืนลิงก์:

```go
func DocumentURL(c core.IHTTPContext) error {
    doc, err := repository.New[Document](c).FindOne("id = ?", c.Param("id"))
    if err != nil {
        return err
    }
    if doc.OwnerID != c.GetUser().ID {
        return c.NewError(nil, errmsgs.Forbidden)
    }

    url, err := c.Storage().PresignGet(doc.Key, 5*time.Minute,
        core.StoragePresignOptions{Attachment: doc.Filename})
    if err != nil {
        return err
    }
    return c.JSON(http.StatusOK, map[string]any{"url": url})
}
```

service ตรวจสิทธิ์ ส่วน S3 รับหน้าที่ส่งไฟล์ ดาวน์โหลด 500MB จึงเหลือแค่ request เดียวที่ตอบกลับ
200 byte

<a id="choosing-the-ttl"></a>

### เลือก TTL

presigned URL คือ **bearer token ที่อยู่ใน query string** ใครถือไว้ก็ใช้ได้จนกว่าจะหมดอายุ
และมันจะไปโผล่ใน history ของ browser, ใน header `Referer`, ในแชตที่มีคนเอาไปวาง
และใน log ของทุกอย่างที่อยู่ระหว่างทาง

| TTL | เหมาะกับ |
|---|---|
| 1–5 นาที | ลิงก์ที่หน้าเว็บใช้ทันที |
| 15–60 นาที | ลิงก์ที่คนจะเป็นคนกด |
| หลายชั่วโมงหรือหลายวัน | แทบไม่ควรใช้เลย ให้ใช้ public object หรือ proxy endpoint แทน |

ลิงก์อายุสั้นที่ออกใหม่ได้ ดีกว่าลิงก์อายุยาวที่สะดวก การออกใหม่เสียแค่ API call เดียวและได้ตรวจสิทธิ์ซ้ำ
ส่วนลิงก์อายุยาวเพิกถอนไม่ได้เลย

> การ sign URL **ไม่ได้**อ่าน object ดังนั้น `PresignGet` กับ key ที่ไม่มีอยู่จะสำเร็จ
> แล้วคืนลิงก์ที่เปิดไปเจอ 404 ถ้า caller ต้องรู้ตั้งแต่ตอนนี้ ไม่ใช่ไปรู้ทีหลัง
> ให้เรียก `Exists` ก่อน

<a id="presigned-put-direct-browser-upload"></a>

## Presigned PUT (upload ตรงจาก browser)

ไฟล์ไม่ผ่าน service เลย:

```go
url, err := ctx.Storage().PresignPut("uploads/new.png", 5*time.Minute,
    core.StoragePutOptions{ContentType: "image/png"})
```

client ที่ upload ผ่านลิงก์จาก `PresignPut` **ต้อง**ส่ง `Content-Type` ตัวเดียวกับที่ใช้ sign ลิงก์
ไม่อย่างนั้น S3 จะไม่รับ signature นี่คือจุดที่พลาดกันบ่อยที่สุดในเรื่องนี้
และ error message จาก S3 แทบไม่บอกอะไรเกี่ยวกับมันเลย

```js
await fetch(url, {
  method: 'PUT',
  headers: { 'Content-Type': 'image/png' },   // must match exactly
  body: file,
})
```

::: warning
**bucket ต้องตั้ง CORS ก่อน** ไม่อย่างนั้น browser จะไม่ยอมส่ง (PUT มี preflight เสมอ) นี่คือ CORS ของ *bucket*
`HTTPOptions.AllowOrigins` ของ service ไม่เกี่ยว:

```json
[{
  "AllowedOrigins": ["https://app.example.com"],
  "AllowedMethods": ["PUT", "POST"],
  "AllowedHeaders": ["*"]
}]
```
:::

ตัวที่ถูก sign ไปกับลิงก์มีแค่ `ContentType`, `CacheControl` และ `Public` ส่วน
`Attachment`, `ContentDisposition`, `ContentEncoding` และ `Metadata` **ไม่มีผล**
เพราะ S3 จะบังคับให้ client ส่งทุกตัวซ้ำให้ตรงเป๊ะ แต่ URL ไม่มีที่ให้บอกเรื่องนี้
ถ้าต้องการ metadata ให้ใช้ [presigned POST](#presigned-post-browser-upload-with-a-policy)
และถ้าต้องการตั้งชื่อไฟล์ตอนดาวน์โหลด ให้ใส่ตอน sign GET

<a id="the-full-flow"></a>

### Flow ทั้งหมด

```go
type UploadSlotRequest struct {
    ContentType *string `json:"content_type"`
}

func (r *UploadSlotRequest) Valid(ctx core.IContext) core.IError {
    v := valid.New(ctx)
    v.Str("content_type", r.ContentType).Required().In("image/png", "image/jpeg")
    return v.Error()
}

type ConfirmUploadRequest struct {
    Key *string `json:"key"`
}

func (r *ConfirmUploadRequest) Valid(ctx core.IContext) core.IError {
    v := valid.New(ctx)
    v.Str("key", r.Key).Required()
    return v.Error()
}

// 1. the client asks for a slot; the service decides the key
func RequestUpload(c core.IHTTPContext) error {
    var req UploadSlotRequest
    if err := c.BindWithValidate(&req); err != nil {
        return err
    }

    key := fmt.Sprintf("tenants/%s/uploads/%s", c.GetUser().ID, utils.NewUUID())

    url, err := c.Storage().PresignPut(key, 5*time.Minute,
        core.StoragePutOptions{ContentType: *req.ContentType})
    if err != nil {
        return err
    }
    return c.JSON(http.StatusOK, map[string]any{"url": url, "key": key})
}

// 2. the client PUTs the file straight to S3

// 3. the client tells the service it is done; the service verifies
func ConfirmUpload(c core.IHTTPContext) error {
    var req ConfirmUploadRequest
    if err := c.BindWithValidate(&req); err != nil {
        return err
    }
    key := *req.Key
    if !strings.HasPrefix(key, "tenants/"+c.GetUser().ID+"/") {
        return c.NewError(nil, errmsgs.Forbidden)   // not this user's key
    }

    info, err := c.Storage().Stat(key)
    if errors.Is(err, core.ErrObjectNotFound) {
        return c.NewError(err, errmsgs.BadRequest)  // nothing was uploaded
    }
    if err != nil {
        return err
    }
    if info.Size > 10<<20 {
        _ = c.Storage().Delete(key)
        return c.NewError(nil, emsgs.FileTooLarge)
    }

    doc := Document{Key: key, Size: info.Size, Type: info.ContentType}
    return repository.New[Document](c).Create(&doc)
}
```

มีสามเรื่องที่ flow นี้ทำถูก:

- **service เป็นคนเลือก key** ถ้าให้ client ตั้ง key เอง client จะเขียนทับ object ของคนอื่นได้
- **ขั้นที่ 3 ตรวจความเป็นเจ้าของจาก key อีกครั้ง** เพราะขั้นที่ 2 เกิดขึ้นโดยที่ service ไม่ได้เห็น
- **`Stat` ยืนยันว่ามีการ upload เกิดขึ้นจริง** และบอกขนาดด้วย ซึ่งเป็นการจำกัดขนาดแบบเดียว
  ที่บังคับย้อนหลังได้ เพราะ byte ไม่เคยผ่าน service

presigned PUT บังคับขนาดสูงสุดไม่ได้ ถ้าเรื่องนี้สำคัญ ให้ใช้ presigned **POST** (ข้างล่าง) ซึ่งทำได้

<a id="presigned-post-browser-upload-with-a-policy"></a>

## Presigned POST (upload จาก browser แบบมี policy)

presigned POST เป็น form สำหรับ upload ไม่ใช่ URL: browser ส่งไฟล์เป็น `multipart/form-data`
พร้อม field ที่ service sign ไว้ ที่คุ้มกับ field ที่เพิ่มมาคือ **policy** ที่ฝังอยู่ใน signature
เป็นกฎที่ตัว bucket บังคับเอง ลิงก์ที่ส่งให้ browser
จึงเอาไป upload ไฟล์ผิดประเภทขนาดห้ากิกะไบต์ไม่ได้:

```go
form, err := ctx.Storage().PresignPost("uploads/"+userID+"/avatar.png", 5*time.Minute,
    core.StoragePostOptions{
        ContentType: "image/png",   // exactly this — or ContentTypePrefix: "image/"
        MaxSize:     2 << 20,       // 2 MB; the bucket rejects anything larger
        Metadata:    map[string]string{"owner": userID},
    })
```

`form.URL` คือที่ที่ต้อง post ไป ส่วน `form.Fields` คือ field ที่ต้องส่ง**ก่อนไฟล์**
ลำดับมีผลกับ S3 และ `file` ต้องอยู่ท้ายสุด:

```js
const body = new FormData()
for (const [k, v] of Object.entries(form.fields)) body.append(k, v)
body.append('file', file)                      // last
await fetch(form.url, { method: 'POST', body })   // 201 on success
```

Option ที่มี:

| Field | ผล |
|---|---|
| `ContentType` / `ContentTypePrefix` | ชนิดที่ upload ต้องประกาศ แบบตรงตัวหรือแบบ prefix (`image/`) |
| `MinSize` / `MaxSize` | ช่วงขนาดของ body เป็น byte (`content-length-range`) |
| `KeyPrefix` | key กลายเป็น folder: client เป็นคนตั้งชื่อไฟล์ แล้ว S3 เอาไปแทนที่ `${filename}` ส่วน policy บังคับแค่ prefix |
| `Metadata` | field `x-amz-meta-*` ที่ upload ต้องแนบมา |
| `SuccessRedirect` | ส่ง browser มาที่นี่หลัง upload เสร็จ (form HTML ธรรมดา) ถ้าเว้นว่างจะตอบ `201` |
| `CacheControl`, `Public` | เก็บไว้กับ object มีข้อควรระวังเหมือน `StoragePutOptions` |

เลือก POST แทน PUT เมื่อฝั่งที่ upload เป็น **browser ที่เราควบคุมไม่ได้** เพราะใช้จาก `<form>`
ธรรมดาได้โดยไม่ต้องมี JavaScript และข้อจำกัดเรื่องขนาดกับชนิดยังมีผลแม้ลิงก์จะหลุดออกไป

`<form>` ธรรมดาไม่ต้องใช้ CORS แต่ `fetch` แบบตัวอย่างข้างบนต้องใช้: ไม่มี preflight ก็จริง ไฟล์ขึ้นไปถึง bucket ได้
แต่ถ้า bucket ไม่ได้[ตั้ง CORS](#presigned-put-direct-browser-upload) browser จะไม่ให้อ่านคำตอบ `fetch` จึง error ทั้งที่ upload สำเร็จแล้ว

ส่วนการส่งระหว่าง server ด้วยกันและ client ที่เราเป็นเจ้าของ PUT ยังง่ายกว่า

`NewMemoryStorage` ตอบกลับมาในรูปเดียวกัน โดยเขียน policy ลงใน field `policy` เป็น JSON ธรรมดา
test จึง assert ได้ว่า upload จะโดนบังคับอะไรบ้าง โดยไม่ต้อง sign อะไรเลย

## Public URLs

สำหรับ object ที่เป็น public อยู่แล้ว `PublicURL` จะสร้างที่อยู่แบบไม่ sign ให้ ถ้าตั้ง
`S3_PUBLIC_URL` ไว้ก็ใช้ค่านั้นเป็นฐาน การเอา CDN มาวางหน้า bucket จึงเป็นแค่ config ตัวเดียว
ไม่ต้องแก้โค้ด:

```go
url := ctx.Storage().PublicURL("avatars/u1.png")
```

```sh
S3_PUBLIC_URL=https://cdn.example.com
```

`PublicURL` **ไม่ได้บอก**ว่า object อ่านได้จริงหรือไม่ มันเป็นแค่ string ที่ประกอบจาก config
ไม่ใช่การตรวจสิทธิ์ จะเปิดได้หรือไม่ bucket policy เป็นคนตัดสิน

| ใช้ | กับ |
|---|---|
| `PublicURL` | avatar, logo, ไฟล์ของฝั่ง marketing และทุกอย่างที่เป็น public จริงๆ |
| `PresignGet` | ทุกอย่างที่คำตอบของ "ใครอ่านได้บ้าง" ไม่ใช่ "ทุกคน" |

public object ยังเป็นกลุ่มที่ได้ประโยชน์ที่สุดจากการตั้ง `CacheControl` ยาวๆ
[ตอน upload](./storage-upload.md#cachecontrol) เพราะถ้ามี CDN อยู่ข้างหน้า request
จะไม่ไปถึง bucket เลย

<a id="presigning-from-a-background-context"></a>

## Presign จาก background context

การ sign ทำในเครื่อง ไม่มี network call จึงทำได้จาก context ไหนก็ได้ ส่วน handle ยังผูกกับ request
อยู่เหมือนเดิม และ URL ที่ sign ไว้ 15 นาทีก็อายุยาวกว่า request ที่สร้างมัน ซึ่งไม่เป็นไร
เพราะตัว*ลิงก์*ไม่ได้พก context ไปด้วย

```go
// a job that emails a download link
url, err := ctx.Storage().WithContext(context.Background()).
    PresignGet(key, time.Hour, core.StoragePresignOptions{Attachment: name})
```

หนึ่งชั่วโมงคือสุดขอบที่ยังพอรับได้แล้ว ทางที่ดีกว่าคือส่งอีเมลเป็นลิงก์มาที่ endpoint *ของเราเอง*
ซึ่งตรวจสิทธิ์และ sign URL อายุสั้นให้ใหม่ทุกครั้งที่กด
