# Storage

`core.IStorage` คือ object storage ที่สร้างบน
[aws-sdk-go-v2](https://github.com/aws/aws-sdk-go-v2) ใช้ได้กับ S3 และ service ที่เข้ากันได้กับ S3
(MinIO, Cloudflare R2, DigitalOcean Spaces)

`ctx.Storage()` คืน handle ที่ผูกกับ context ของ request ไว้แล้ว method ต่างๆ จึงไม่ต้องรับ
`ctx` และเมื่อ request ถูก cancel การ upload ที่ request นั้นเริ่มไว้ก็หยุดตาม

```go
err := ctx.Storage().Put("avatars/u1.png", file)
url, err := ctx.Storage().PresignGet("avatars/u1.png", 15*time.Minute)
```

<a id="what-this-section-covers"></a>

## หมวดนี้มีอะไรบ้าง

| หน้า | |
|---|---|
| [Setup & backends](./storage-setup.md) | S3, MinIO, R2, credential, prefix และ memory backend |
| [Uploading](./storage-upload.md) | `Put`, content type, metadata, การ upload จาก request |
| [Reading & listing](./storage-download.md) | streaming, `Stat`, `List`, copy, move, delete |
| [Links](./storage-presign.md) | presigned GET และ PUT, public URL, CDN |
| [Recipes & testing](./storage-patterns.md) | upload ตรงจาก browser, แยกข้อมูลแต่ละ tenant, การเก็บกวาด |

<a id="it-does-not-degrade-quietly"></a>

## ไม่ degrade เงียบๆ

ถึงไม่ตั้ง `S3_*` ไว้เลย `ctx.Storage()` ก็ยังเรียกได้ แต่ทุก call จะคืน error
`STORAGE_DISABLED` ที่บอกว่าขาด config ตัวไหน

ตรงนี้ตั้งใจให้ต่างจาก [cache](./cache.md) และเหตุผลก็ควรรู้ไว้: cache miss กู้ได้
เพราะคำนวณค่าใหม่ได้ แต่ upload ที่หายไปเงียบๆ คือไฟล์ที่ caller เชื่อว่าบันทึกแล้ว
และไม่มีใครเอากลับคืนมาได้

```go
if !ctx.Storage().Enabled() {
    // an honest branch, if a path can genuinely work without a bucket
}
```

<a id="the-mental-model"></a>

## มอง object storage ให้ถูก

object storage ไม่ใช่ filesystem และ bug เรื่อง storage ส่วนใหญ่ก็มาจากการใช้มันเหมือนเป็น
filesystem:

| ดูเหมือน | จริงๆ แล้วคือ |
|---|---|
| directory | key เรียงกันแบบแบนๆ ไม่มีชั้น `a/b/c.png` คือ key เดียวที่มี slash อยู่ข้างใน |
| `mv` | copy แล้วตามด้วย delete ไม่มีการ rename |
| ไฟล์ที่แก้ได้ | object ที่แก้ไม่ได้ การเขียนเพื่อ "แก้" คือเอาของใหม่ไปแทนทั้งก้อน |
| `ls` | การไล่อ่าน key ที่ขึ้นต้นด้วย prefix เดียวกันทีละหน้า |
| disk ในเครื่อง | network call ที่มีทั้ง latency และความล้มเหลวแบบ network |

ในทางปฏิบัติมีผลตามมาสองข้อ **การลบ "folder"** คือการ list แล้วลบทุก key ใต้ prefix นั้น
(`DeleteByPrefix`) ซึ่งเป็น *N* operation ไม่ใช่ครั้งเดียว และ **การ list ไม่ฟรี** ดู
[Reading & listing](./storage-download.md#listing)

## Keys

key คือที่อยู่ทั้งหมดของ object ให้วางโครงสร้างไว้ และทำส่วนที่เราไม่ได้เป็นคนกำหนดเอง
ให้เดาไม่ได้:

```
avatars/<user-id>.png              stable: overwriting replaces the avatar
uploads/<uuid><ext>                unguessable: a user cannot address another's
tenants/<tenant-id>/exports/<uuid>.csv
tmp/<uuid>                         swept by a lifecycle rule
```

อย่าสร้าง key จากชื่อไฟล์ที่ผู้ใช้ส่งมา `../../etc/passwd` ในที่นี้ไม่ใช่ path traversal
เพราะ key ไม่มีชั้น แต่ `report.pdf` จากผู้ใช้สองคนคือ object เดียวกัน และไฟล์ที่สองจะทับไฟล์แรก
ให้ generate ชื่อเอง แล้วเก็บชื่อเดิมไว้ใน `Content-Disposition` หรือใน database

```go
key := "uploads/" + utils.NewUUID() + path.Ext(file.Filename)
```

## Errors

| กรณี | ได้อะไรกลับมา |
|---|---|
| ไม่มี key นั้น | error ที่ wrap `core.ErrObjectNotFound` |
| ไม่ได้ตั้ง `S3_*` | error ที่ wrap `core.ErrStorageDisabled` (`STORAGE_DISABLED`) |

```go
body, err := ctx.Storage().Get(key)
if errors.Is(err, core.ErrObjectNotFound) {
    return c.NewError(err, errmsgs.NotFound)   // a 404, not a server error
}
```

ถ้าไม่มี object `Exists` จะตอบ `false` ไม่ใช่ error การเช็คจึงเป็นแค่การเช็คจริงๆ

<a id="the-interface"></a>

## Interface ทั้งหมด

```go
type IStorage interface {
    Put(key string, body io.Reader, opts ...StoragePutOptions) IError
    PutBytes(key string, data []byte, opts ...StoragePutOptions) IError
    Get(key string) (io.ReadCloser, IError)
    GetBytes(key string) ([]byte, IError)
    Stat(key string) (StorageObject, IError)
    Exists(key string) (bool, IError)
    List(prefix string, opts ...StorageListOptions) ([]StorageObject, IError)
    Copy(srcKey, dstKey string) IError
    Move(srcKey, dstKey string) IError
    Delete(keys ...string) IError
    DeleteByPrefix(prefix string) (int64, IError)
    PresignGet(key string, ttl time.Duration, opts ...StoragePresignOptions) (string, IError)
    PresignPut(key string, ttl time.Duration, opts ...StoragePutOptions) (string, IError)
    PublicURL(key string) string
    Ping() IError                              // readiness probe
    Enabled() bool
    Bucket() string
    Key(key string) string                     // full key, incl. prefix
    WithPrefix(prefix string) IStorage
    WithContext(ctx context.Context) IStorage  // escape hatch
    S3() *s3.Client                            // raw client; nil for memory/disabled
}
```

`Get` คืน object มาเป็น stream (`io.ReadCloser`) อย่าลืม `Close()`
