# Setup & backends

```go
store, err := core.NewStorage(env)
if err != nil {
    panic(err)
}
app, _ := core.NewApp(env, core.WithStorage(store))
```

## Configuration

```sh
S3_BUCKET=my-bucket           # the only required key
S3_REGION=ap-southeast-1      # this is also the default
S3_ACCESS_KEY=...             # omit both to use the AWS default chain
S3_SECRET_KEY=...             #   (instance role, IRSA, ~/.aws, AWS_* env)
S3_ENDPOINT=minio:9000        # optional, for S3-compatible servers
S3_HTTPS=false                # scheme for an endpoint written without one
S3_FORCE_PATH_STYLE=true      # usually needed for MinIO
S3_PREFIX=myservice           # namespace every key
S3_PUBLIC_URL=https://cdn...  # base address PublicURL builds on
```

key ทุกตัวพร้อมค่า default อยู่ใน [Configuration → Storage](./env.md#storage-s3-minio)

## Credentials

ตอน deploy ทางที่ดีคือ**ไม่ตั้ง** `S3_ACCESS_KEY` กับ `S3_SECRET_KEY` แล้ว default chain ของ AWS
จะหา credential ให้เองจาก instance role, IRSA, `~/.aws` หรือ environment variable `AWS_*`
แบบนี้ใน config ไม่มี credential อายุยาวค้างอยู่ และการ rotate ก็ไม่ใช่ภาระของเรา

ให้ตั้งสองตัวนี้ตรงๆ เมื่อใช้ MinIO, compose file ในเครื่อง หรือ provider ที่ไม่มีกลไก role
(R2, Spaces)

| deploy ที่ไหน | credential |
|---|---|
| EKS / ECS / EC2 | ไม่ตั้ง ใช้ instance role หรือ IRSA |
| compose ในเครื่องที่ใช้ MinIO | ตั้ง key ตรงๆ |
| Cloudflare R2, DO Spaces | ตั้ง key ตรงๆ + `S3_ENDPOINT` |
| CI | ตั้ง key ตรงๆ โดยดึงจาก secret store |

ไม่ว่า credential มาจากไหน policy ควรจำกัดไว้แค่ bucket และ prefix ที่ service นี้ใช้
service ที่เขียนแค่ `myservice/` ไม่ควรอ่าน object ของ service อื่นได้
prefix จะเป็นขอบเขตจริงก็ต่อเมื่อ *policy* กำหนดให้เป็น

<a id="s3-compatible-services"></a>

## Service ที่เข้ากันได้กับ S3

**MinIO**

```sh
S3_ENDPOINT=minio:9000
S3_HTTPS=false                 # http://minio:9000
S3_FORCE_PATH_STYLE=true       # MinIO does not do virtual-host style
S3_ACCESS_KEY=minioadmin
S3_SECRET_KEY=minioadmin
S3_BUCKET=dev
S3_REGION=ap-southeast-1       # ignored by MinIO, required by the signer
```

**Cloudflare R2**

```sh
S3_ENDPOINT=https://<account>.r2.cloudflarestorage.com
S3_BUCKET=my-bucket
S3_REGION=auto
S3_ACCESS_KEY=...
S3_SECRET_KEY=...
S3_PUBLIC_URL=https://cdn.example.com
```

`S3_HTTPS` มีผลเฉพาะตอนที่เขียน endpoint **โดยไม่ใส่** scheme ซึ่งใน compose file มักเขียนแบบนั้น
(`minio:9000`) ถ้า endpoint มี `https://` อยู่แล้วก็ใช้ตามที่เขียนเลย

server ที่เข้ากันได้กับ S3 ส่วนใหญ่ไม่สนใจ `S3_REGION` แต่ตัว sign request ต้องมี region
*สักค่า* ถ้าไม่ตั้งจะได้ `ap-southeast-1` (Singapore) ส่วน AWS S3 ตัวจริง region ต้องตรงกับของ
bucket ถ้า bucket อยู่ที่อื่นจึงต้องตั้งค่านี้

<a id="the-memory-backend"></a>

## Memory backend

```go
core.NewMemoryStorage()   // in-process, real metadata and prefixes
```

เป็น store จริงที่อยู่ใน process เดียวกัน ทั้ง key, content type, metadata, prefix และ
`Stat` ทำงานได้หมด test และเครื่องมือที่รัน instance เดียวควรใช้ตัวนี้ ดู
[Testing](./storage-patterns.md#testing)

```go
core.NewNoopStorage()     // every call fails with STORAGE_DISABLED
```

service ที่ไม่มี `S3_*` จะได้ `NewNoopStorage` ส่วนการต่อเข้าไปเองตรงๆ คือวิธียืนยันว่า
code path นั้น fail ให้เห็นชัดๆ ไม่ใช่ข้าม upload ไปเงียบๆ

## Prefixes

`S3_PREFIX` เติม namespace ให้ทุก key ถ้ามีหลาย service ใช้ bucket ร่วมกัน ให้ตั้งแยกตาม service
(และแยกตาม environment):

```sh
S3_PREFIX=orders-staging
```

`WithPrefix` จำกัดให้แคบลงไปอีก folder ของแต่ละ tenant จึงเป็น folder ที่ไม่มีใครแต่ง key
ให้หลุดออกไปได้:

```go
tenant := ctx.Storage().WithPrefix("tenants/" + tenantID)

tenant.Put("avatar.png", r)              // tenants/42/avatar.png
objects, _ := tenant.List("")            // keys come back *without* the prefix
```

key ที่ได้กลับมาตัด prefix ออกแล้ว โค้ดที่อยู่เหนือ handle จึงไม่เคยเห็น prefix และไม่มีทางเผลอเติมซ้ำ
ถ้าอยากรู้ว่า operation จะใช้ key อะไรจริงๆ ดูได้จาก `Key()`:

```go
tenant.Key("avatar.png")   // "<S3_PREFIX>tenants/42/avatar.png"
```

> prefix เป็น namespace ไม่ใช่สิทธิ์ มันกันไม่ให้โค้ดของเราเองชนกัน
> แต่กันโค้ดที่สร้าง handle ของตัวเองไม่ได้ ถ้าต้องแยก tenant ออกจากกันจริงๆ
> สิ่งที่บังคับได้คือ bucket policy หรือการแยก bucket

## Health checks

```go
if err := ctx.Storage().Ping(); err != nil {
    // readiness
}
```

`Ping` ส่ง HEAD ไปที่ bucket ซึ่งต้องใช้สิทธิ์ที่ credential ที่จำกัดไว้แค่ระดับ object อาจไม่มี
ถ้า `Ping` fail แต่ `Get` กับ `Put` ใช้ได้ แปลว่าเป็นเรื่อง policy ไม่ใช่ระบบล่ม
เช็คให้แน่ก่อนเอาไปใส่ใน probe ที่ดึง service ออกจากการรับ traffic ได้

<a id="the-raw-client"></a>

## ใช้ client ตัวจริง

```go
client := ctx.Storage().S3()    // nil for the memory and disabled backends
if client == nil {
    return ctx.NewError(nil, errmsgs.InternalServerError)
}
```

versioning, tagging, lifecycle rule, object lock, การคุม multipart เอง และทุกอย่างที่ interface
ไม่ได้ครอบไว้ ให้ทำผ่าน client นี้ มีสองเรื่องที่ต้องจำ: มันเป็น **nil** ใน memory backend และ
disabled backend และมัน**ไม่**เติม prefix ให้ ต้องสร้าง key ด้วย `Key()`

<a id="lifecycle-rules-belong-on-the-bucket"></a>

## Lifecycle rule ควรตั้งที่ bucket

object ชั่วคราว (`tmp/`, ไฟล์ export ที่หมดอายุ, upload ที่ถูกทิ้งไว้) ควรให้
**bucket lifecycle rule** เป็นตัวเก็บกวาด ไม่ใช่ job ใน service เพราะ rule ทำงานไม่ว่า service
จะ deploy อยู่หรือไม่ ไม่มีค่าใช้จ่าย และไม่มีทางเป็นต้นเหตุของเรื่องที่เพิ่งพังไปเมื่อวันก่อน

ใช้ `DeleteByPrefix` กับการลบที่เป็นส่วนหนึ่งของสิ่งที่ผู้ใช้สั่ง เช่น "ลบไฟล์ของ tenant นี้"
ส่วนการเก็บกวาดประจำปล่อยให้ bucket จัดการ
