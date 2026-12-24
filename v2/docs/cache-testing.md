# Testing

test ไม่ต้องมี redis `core.NewMemoryCache()` เป็น cache จริงที่อยู่ใน process เดียวกัน —
encode แบบเดียวกัน หมดอายุจริง counter เป็น atomic lock กับ pub/sub ใช้งานได้ —
เส้นทางของ cache ทั้งหมดจึงถูกทดสอบจริง ไม่ใช่แค่ stub ไว้

```go
func TestCachesTheUser(t *testing.T) {
    c := core.NewMemoryCache()
    defer c.Close()

    app, err := core.NewApp(env, core.WithCache("default", c))
    require.NoError(t, err)

    ctx := app.NewContext(context.Background())

    _, err = loadUserCached(ctx, "1")     // populates
    require.NoError(t, err)

    var got User
    require.NoError(t, c.Get("user:1", &got))
    require.Equal(t, "ann", got.Name)
}
```

<a id="which-backend-for-which-test"></a>

## test แบบไหนใช้ backend ไหน

| Backend | ใช้กับ |
|---|---|
| `NewMemoryCache()` | test เกือบทั้งหมด: เร็ว ไม่พึ่งของภายนอก ไม่ต้องมี container |
| `NewNoopCache()` | ยืนยันว่าโค้ดยังทำงานได้เมื่อไม่มี cache เลย |
| redis จริง (`make test-integration`) | เส้นทาง cluster/sentinel และทุกอย่างที่ผลต้องเชื่อถือได้จริง |

เส้นทางไหนต้องอยู่รอดได้เมื่อไม่มี redis ควรมี test ของ disabled cache แยกออกมาให้ชัด —
เพราะทั้ง laptop ของ dev และ deployment ขนาดเล็กสุดต่างก็รันใน environment แบบนี้:

```go
func TestWorksWithoutCache(t *testing.T) {
    app, _ := core.NewApp(env, core.WithCache("default", core.NewNoopCache()))
    ctx := app.NewContext(context.Background())

    u, err := loadUserCached(ctx, "1")    // loader runs every time
    require.NoError(t, err)
    require.Equal(t, "ann", u.Name)
}
```

<a id="what-the-memory-cache-does-not-prove"></a>

## สิ่งที่ memory cache พิสูจน์ไม่ได้

มันคือ process เดียว อะไรที่ *หัวใจ* อยู่ที่การประสานงานระหว่าง process จึงไม่ได้ถูกทดสอบ:

| ผ่านใน memory แต่ยังผิดได้ | เพราะ |
|---|---|
| distributed lock | มีผู้ถือ lock ได้รายเดียวมาตั้งแต่แรก |
| rate limit | counter เดียว process เดียว — ของจริงมี *N* ตัว |
| pub/sub ที่กระจายไป replica อื่น | subscriber ทุกตัวอยู่ใน process นี้ |
| `MGet` ที่ route ผ่าน cluster | ไม่มี slot ไม่มีคำสั่งที่คร่อม slot |
| `Redis()` | คืน **nil** บน memory backend |

test ที่เรียก `Redis()` ต้องใช้ของจริง test ที่ตรวจพฤติกรรมเฉพาะของ redis ก็เช่นกัน —
นโยบาย eviction, เพดาน memory, พฤติกรรมของ cursor ใน `SCAN` ระหว่างที่มีการเขียนพร้อมกัน

<a id="asserting-on-what-was-cached"></a>

## ตรวจว่า cache อะไรไว้

memory cache เปิดดูข้างในได้เหมือน cache ตัวอื่น ซึ่งเป็นวิธีที่ง่ายที่สุดในการยืนยันว่า
เส้นทางที่ใช้ cache ทำตามที่บอกไว้จริง:

```go
// it was stored
var u User
require.NoError(t, c.Get("user:1", &u))

// with the TTL you expect
ttl, err := c.TTL("user:1")
require.NoError(t, err)
require.InDelta(t, time.Minute.Seconds(), ttl.Seconds(), 2)

// and invalidation removed it
require.NoError(t, updateUser(ctx, &u))
require.ErrorIs(t, c.Get("user:1", &u), core.ErrCacheMiss)
```

<a id="counting-loader-calls"></a>

## นับจำนวนครั้งที่เรียก loader

assertion ที่สำคัญจริงๆ ของ cache คือ "งานที่ต้นทุนสูงรันครั้งเดียว"
ซึ่งเขียนได้โดยไม่ต้องแตะข้างในของ cache เลย:

```go
var calls int32
load := func() (User, error) {
    atomic.AddInt32(&calls, 1)
    return User{Name: "ann"}, nil
}

_, _ = core.Remember(c, "user:1", time.Minute, load)
_, _ = core.Remember(c, "user:1", time.Minute, load)

require.Equal(t, int32(1), atomic.LoadInt32(&calls))
```

test เดียวกันนี้ถ้ารันกับ `NewNoopCache()` ควรได้ **2** การรันทั้งสองแบบคือสิ่งที่ยืนยันว่า
cache ทำงานจริง และโค้ดอยู่รอดได้เมื่อไม่มีมัน

## Expiry

memory cache หมดอายุจริง จึงทดสอบ TTL สั้นๆ ได้โดยไม่ต้องรอ:

```go
require.NoError(t, c.Set("k", "v", 50*time.Millisecond))
time.Sleep(80 * time.Millisecond)
require.ErrorIs(t, c.Get("k", new(string)), core.ErrCacheMiss)
```

ใช้ test แบบนี้ให้น้อยและตั้งเวลาให้สั้น ชุด test ที่ sleep เพื่อรอ TTL ไปเรื่อยๆ จะช้า
และ test ที่ sleep มักเป็นกลุ่มแรกที่เริ่ม flaky เมื่อ CI runner งานแน่น

## Pub/Sub

memory cache มี broker อยู่ใน process ด้วย test ของ subscriber จึงไม่ต้องมี redis เช่นกัน —
ดู [Pub/Sub → testing](./pubsub-patterns.md#testing)

```go
c := core.NewMemoryCache()
app, _ := core.NewApp(env, core.WithCache("default", c))

sub := app.NewSubscriber()
sub.On("user.updated", handler)
require.NoError(t, sub.Start())

require.NoError(t, c.PubSub().Publish("user.updated", user))
```

## Integration tests

driver ตัวจริงรันกับ redis จริงภายใต้ tag `integration`:

```sh
docker run -p 6379:6379 redis
APP_CACHE_HOST=127.0.0.1 make test-integration
```

ดู [Integration tests](./testing-integration.md) และส่วนหัวของไฟล์
`cache_integration_test.go`
