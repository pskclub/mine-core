# Recipes & testing

<a id="storage-is-the-bytes-the-database-is-the-index"></a>

## Storage เก็บ byte ส่วน database เป็น index

โครงแบบนี้อยู่ได้ดีไม่ว่าระบบจะใหญ่แค่ไหน:

```go
type Document struct {
    ID        string    `gorm:"column:id;primaryKey"`
    TenantID  string    `gorm:"column:tenant_id"`
    Key       string    `gorm:"column:s3_key"`        // the join
    Filename  string    `gorm:"column:filename"`      // what the user called it
    Size      int64     `gorm:"column:size"`
    Type      string    `gorm:"column:content_type"`
    CreatedAt *time.Time `gorm:"column:created_at"`
}
```

ทุกอย่างที่ต้อง query อยู่ใน row ส่วน object เก็บแค่ byte การ list เอกสารของผู้ใช้จึงเป็น
`WHERE` ไม่ใช่การไล่อ่านทั้ง bucket
([เพราะอะไร](./storage-download.md#listing-is-not-a-database-index))

โครงแบบนี้หลุดไปได้สองสภาพ และแต่ละแบบเสียอะไรบ้าง:

| | เสียอะไร | แก้ยังไง |
|---|---|---|
| มี object แต่ไม่มี row | เปลืองที่ไม่กี่ byte | ตั้ง lifecycle rule ที่ `tmp/` |
| มี row แต่ไม่มี object | หน้าเว็บพัง | upload **ก่อน** commit |

นี่คือเหตุผลทั้งหมดของลำดับใน
[Upload กับ transaction](./storage-upload.md#uploads-and-transactions)

<a id="per-tenant-isolation"></a>

## แยกข้อมูลแต่ละ tenant

```go
func tenantStore(c core.IHTTPContext) core.IStorage {
    // ContextUser มีแค่ ID/Email/Username/Name/Segment/Token/Data —
    // อะไรที่เป็นของ domain เก็บใน Data
    return c.Storage().WithPrefix("tenants/" + c.GetUser().Data["tenant_id"])
}
```

```go
store := tenantStore(c)
store.Put("avatar.png", src)         // tenants/42/avatar.png
objects, _ := store.List("")         // only this tenant's
n, _ := store.DeleteByPrefix("")     // only this tenant's
```

การสร้าง handle ครั้งเดียวจากผู้ใช้ที่ authenticate แล้ว ทำให้ลืมแยก tenant ได้ยาก
เพราะไม่มีจุดไหนในโค้ดที่ต้องเขียน tenant id ลงใน key เอง จึงไม่มีจุดไหนเขียนผิดได้

แต่มันก็ยังเป็นแค่ namespace ไม่ใช่สิทธิ์ ดู [Prefixes](./storage-setup.md#prefixes)
ถ้าจะแยกกันจริงๆ bucket policy ต้องกำหนดไว้แบบเดียวกันด้วย

<a id="generating-a-report-a-user-downloads"></a>

## สร้าง report ให้ผู้ใช้ดาวน์โหลด

```go
func ExportOrders(c core.ICronjobContext, tenantID string) error {
    key := fmt.Sprintf("tenants/%s/exports/%s.csv", tenantID, utils.NewUUID())

    pr, pw := io.Pipe()
    go func() {
        _ = pw.CloseWithError(writeOrdersCSV(c, pw, tenantID))
    }()

    if err := c.Storage().Put(key, pr, core.StoragePutOptions{
        ContentType: "text/csv",
        Attachment:  "orders.csv",
    }); err != nil {
        return err
    }

    export := Export{TenantID: tenantID, Key: key, Status: "ready"}
    if err := repository.New[Export](c).Create(&export); err != nil {
        return err
    }
    return notifyReady(c, export)
}
```

report ไม่เคยเป็นไฟล์บน disk และไม่เคยอยู่ใน memory ทั้งก้อน หน้าเว็บของผู้ใช้อ่านจาก row
ส่วนลิงก์จะ
[sign ให้ตอนที่ต้องใช้](./storage-presign.md#presigned-get-temporary-download)
คือเมื่อผู้ใช้กด

<a id="cleaning-up"></a>

## เก็บกวาด

```go
// user action: delete everything this tenant owns
n, err := ctx.Storage().WithPrefix("tenants/"+id).DeleteByPrefix("")

// deleting one document: the row and the object
if err := repository.New[Document](ctx).Where("id = ?", id).Delete(); err != nil {
    return err
}
_ = ctx.Storage().Delete(doc.Key)   // best effort — an orphan is cheap
```

ลบ row ก่อน เพราะ row ที่ชี้ไปยัง object ที่ถูกลบแล้วคือหน้าเว็บที่พัง ส่วน object ที่ไม่มี row
แค่เปลืองที่ไม่กี่ byte และ lifecycle rule กวาดให้ได้

การเก็บกวาดประจำ (`tmp/`, ไฟล์ export ที่หมดอายุ, upload ที่ถูกทิ้งไว้) ควรเป็นหน้าที่ของ
**bucket lifecycle rule** ไม่ใช่ job เพราะมันทำงานไม่ว่า service จะ deploy อยู่หรือไม่

<a id="copying-an-object-between-environments"></a>

## Copy object ข้าม environment

```go
prod, err := core.NewStorage(prodEnv)
if err != nil {
    return err
}
dev := ctx.Storage()

body, err := prod.Get(key)
if err != nil {
    return err
}
defer body.Close()
return dev.Put(key, body)
```

stream ตั้งแต่ต้นจนจบ ไม่มีการ buffer ถ้าอยู่ใน bucket เดียวกันให้ใช้
[`Copy`](./storage-download.md#copying-and-moving) ซึ่งไม่ต้องย้าย byte เลย

## Testing

```go
store := core.NewMemoryStorage()
app, _ := core.NewApp(env, core.WithStorage(store))

// ... exercise the upload path, then assert on what was stored:
info, err := store.Stat("avatars/u1.png")
require.NoError(t, err)
require.Equal(t, "image/png", info.ContentType)
require.Equal(t, int64(1234), info.Size)
```

memory backend เป็น store จริงที่อยู่ใน process ทั้ง key, content type, metadata,
prefix, การ list และ `Stat` ทำงานได้หมด test เรื่อง storage ส่วนใหญ่ไม่ต้องใช้อะไรมากกว่านี้

<a id="asserting-on-the-whole-path"></a>

### Assert ทั้งเส้นทาง

```go
func TestUploadStoresAndRecords(t *testing.T) {
    store := core.NewMemoryStorage()
    app, _ := core.NewApp(env, core.WithStorage(store), core.WithSQL("default", db))

    rec := postMultipart(t, app, "/uploads", "file", "cv.pdf", pdfBytes)
    require.Equal(t, http.StatusOK, rec.Code)

    var body struct{ Key string }
    require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))

    // the object is there
    got, err := store.GetBytes(body.Key)
    require.NoError(t, err)
    require.Equal(t, pdfBytes, got)

    // the key was generated, not taken from the filename
    require.NotContains(t, body.Key, "cv.pdf")

    // and the row points at it
    doc, err := repository.New[Document](app.NewContext(context.Background())).
        FindOne("s3_key = ?", body.Key)
    require.NoError(t, err)
    require.Equal(t, "cv.pdf", doc.Filename)
}
```

ดู helper สำหรับยิง request ได้ที่ [HTTP tests](./testing-http.md)

<a id="testing-the-disabled-path"></a>

### Test กรณีที่ storage ปิดอยู่

การที่ storage fail ให้เห็นชัดๆ เป็น *feature* จึงควรมี test:

```go
app, _ := core.NewApp(env, core.WithStorage(core.NewNoopStorage()))
ctx := app.NewContext(context.Background())

err := ctx.Storage().Put("k", strings.NewReader("v"))
require.ErrorIs(t, err, core.ErrStorageDisabled)
```

<a id="what-the-memory-backend-does-not-prove"></a>

### สิ่งที่ memory backend พิสูจน์ไม่ได้

| ผ่านใน memory แต่ยังผิดได้ | เพราะ |
|---|---|
| presigned URL | ไม่มีตัว sign และไม่มี server ที่จะตรวจ signature |
| หน้าตาของ `PublicURL` | ประกอบจาก config ที่ memory backend ไม่มี |
| multipart upload ของ body ใหญ่ๆ | ไม่มี part และไม่มีขนาดของ part |
| bucket policy, ACL, `Public` | ไม่มี bucket |
| `S3()` | คืน **nil** |

รัน driver ตัวจริงกับ MinIO ด้วย `make test-integration` โดยตั้ง key `S3_*` ไว้
image ข้างล่างคือ Silo ซึ่งเป็น fork ของ MinIO ที่ยังมีคนดูแล เพราะ `minio/minio`
ดึงแบบไม่ล็อกอินไม่ได้แล้ว
ดูส่วนหัวของ `s3_integration_test.go` และ
[Integration tests](./testing-integration.md)

```sh
docker run -p 9000:9000 -e MINIO_ROOT_USER=minioadmin \
  -e MINIO_ROOT_PASSWORD=minioadmin pgsty/silo:RELEASE.2026-12-16T00-00-00Z server /data
APP_S3_ENDPOINT=127.0.0.1:9000 APP_S3_BUCKET=coretest \
  APP_S3_ACCESS_KEY=minioadmin APP_S3_SECRET_KEY=minioadmin \
  APP_S3_FORCE_PATH_STYLE=true make test-integration
```

## Best practices

- **database เก็บ index, storage เก็บ bytes** — แถวในตารางคือความจริงว่าไฟล์มีอยู่
  ส่วน bucket คือที่ที่ไบต์นอนอยู่ ลำดับที่ถูกคือ upload ให้สำเร็จก่อน แล้วค่อยบันทึกแถว
- **key มีโครงสร้างตั้งแต่แรก** — `tenant/<id>/orders/<order>/<uuid>.pdf` ทำให้ลบทั้งชุด,
  แยกสิทธิ์ และย้าย environment ได้โดยไม่ต้องเดา
- **อย่าใช้ชื่อไฟล์ของผู้ใช้เป็น key** — สร้าง uuid แล้วเก็บชื่อเดิมไว้ในฐานข้อมูล
  (ชื่อไฟล์คือ input ที่ไม่ควรเชื่อ ทั้งเรื่อง path traversal และเรื่องชนกัน)
- **presign TTL สั้นที่สุดเท่าที่ใช้งานได้** — ลิงก์คือสิทธิ์เข้าถึงที่ส่งต่อกันได้
- **ตรวจ content type และขนาดจากไบต์จริง** ไม่ใช่จากสิ่งที่ client บอก
- **ไฟล์ใหญ่ต้อง stream** ไม่ใช่โหลดทั้งก้อนเข้า memory — และงานแปลงไฟล์ควรเป็น
  [job](./jobs.md) ไม่ใช่ทำในคำขอ
- **มี job เก็บกวาด orphan** — ไฟล์ที่ upload สำเร็จแต่ transaction rollback จะไม่มีใคร
  อ้างถึงมันอีกเลย
- **storage ไม่ degrade เงียบ** — ไม่ได้ตั้งค่าแล้วทุกคำสั่ง fail ซึ่งเป็นสิ่งที่ต้องการ
