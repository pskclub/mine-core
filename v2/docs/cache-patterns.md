# Cache-aside patterns

cache-aside คือ pattern ที่อยู่เบื้องหลัง cache แทบทุกตัว: ดูใน cache ก่อน ถ้า miss ก็คำนวณค่าแล้วเก็บไว้
`Remember` คือทั้งหมดนั้นในคำสั่งเดียว

```go
user, err := core.Remember(ctx.Cache(), "user:"+id, time.Minute, func() (User, error) {
    return loadUser(ctx, id)
})
```

<a id="what-remember-guarantees"></a>

## Remember รับประกันอะไร

cache ที่ **ล่ม** cache ที่เป็น **disabled** หรือ cache ที่เก็บค่าซึ่งเขียนจาก **struct เวอร์ชันเก่า**
ไม่นับเป็น error: loader จะรันแล้วส่งผลลัพธ์นั้นกลับไป การเรียกจะล้มเหลวก็ต่อเมื่อ loader ล้มเหลวเท่านั้น

คุณสมบัตินี้ทำให้เอาไปแทรกตรงไหนก็ปลอดภัย การเพิ่ม cache ไม่ได้เพิ่มช่องทางใหม่ให้ request ล้มเหลว —
แย่ที่สุดก็แค่เร็วเท่าเดิมก่อนมี cache

```go
// with redis:     one GET
// without redis:  one loadUser, every time
// with a stale-shaped value: one loadUser, and the key is overwritten
```

<a id="when-the-loader-fails"></a>

### เมื่อ loader ล้มเหลว

ไม่มีอะไรถูกเก็บลง cache ครั้งถัดไปจึงลองใหม่เสมอ ส่วน error ที่ได้กลับมา:

| loader คืนอะไร | `Remember` คืนอะไร |
|---|---|
| `IError` เช่น `errmsgs.NotFound` | status, `code` และ `fields` เดิม แต่ข้อความมี `cache: load: ` นำหน้า |
| error ธรรมดา | 500 `INTERNAL_SERVER_ERROR` ข้อความ `cache: load` |

`errors.Is(err, errmsgs.NotFound)` ยังเป็นจริง แต่ถ้า `return err` ออกไปตรงๆ client จะเห็น
`"cache: load: not found"` ให้ตอบด้วย error ของเราเอง:

```go
user, err := core.Remember(c.Cache(), "user:"+id, time.Minute, func() (User, error) {
    return loadUser(c, id)
})
if errors.Is(err, errmsgs.NotFound) {
    return c.NewError(err, emsgs.UserNotFound)     // 404 ข้อความของเรา
}
if err != nil {
    return c.NewError(err, errmsgs.InternalServerError)
}
```

`RememberOnce` ทำแบบเดียวกัน

<a id="stampedes"></a>

## Stampedes

พอ key ที่ถูกใช้หนักหมดอายุ ทุก request ที่ต้องการค่านั้นจะคำนวณค่าเดียวกันพร้อมกัน
ถ้า loader คือ query ที่ใช้เวลา 200ms request หนึ่งพันตัวที่เข้ามาพร้อมกันก็กลายเป็น query 200ms
หนึ่งพันตัวพร้อมกัน แล้ว database ที่เมื่อครู่ยังปกติดีก็ไม่ปกติอีกต่อไป

`RememberOnce` เอา lock ครอบ loader ไว้: caller ตัวเดียวคำนวณ ที่เหลือรอให้ตัวนั้นเก็บผลลัพธ์
ถ้ารอไม่ได้ผลก็โหลดเองแทนที่จะล้มเหลว

```go
report, err := core.RememberOnce(ctx.Cache(), "report:"+id,
    time.Hour,          // how long the result is cached
    3*time.Second,      // how long to wait for the winner
    func() (Report, error) { return buildReport(ctx, id) })
```

| ใช้ | เมื่อไหร่ |
|---|---|
| `Remember` | loader ใช้ต้นทุนต่ำ หรือ key ไม่ได้ถูกใช้หนัก |
| `RememberOnce` | loader ใช้ต้นทุนสูง **และ** มี caller จำนวนมากต้องการ key เดียวกันพร้อมกัน |

เวลาที่รอควรนานกว่า p99 ของ loader เล็กน้อย สั้นไปทุกคนก็หลุดไปคำนวณเองอยู่ดี
ยาวไป loader ที่ช้าจะยึด request ไว้เป็นพันตัวแทนที่จะปล่อยให้ล้มเหลว

<a id="jittering-the-ttl"></a>

### กระจาย TTL ด้วย jitter

key หนึ่งพันตัวที่เขียนในวินาทีเดียวกันจะหมดอายุในวินาทีเดียวกัน ให้กระจายออก:

```go
ttl := 5*time.Minute + time.Duration(rand.Int63n(int64(30*time.Second)))
core.Remember(c, key, ttl, load)
```

ต้นทุนต่ำ และเปลี่ยนโหลดที่กระชากเป็นรอบๆ ให้เรียบเป็นเส้นตรง

## Invalidation

มีสองกลยุทธ์ และข้อมูลเก่าค้างเกิดจากการเอาสองแบบนี้มาปนกันแบบไม่ระวัง

**ปล่อยให้หมดอายุเอง** ตั้ง TTL สั้นๆ แล้วยอมให้ค่าเก่าค้างได้นานเท่า TTL นั้น ง่ายที่สุด
และถูกต้องสำหรับทุกอย่างที่ "เก่าได้ไม่เกินหนึ่งนาที" ยังรับได้

**invalidate ตอนเขียน** ลบ key ทุกครั้งที่ข้อมูลต้นทางเปลี่ยน:

```go
func UpdateUser(ctx core.IContext, u *User) core.IError {
    if err := repository.New[User](ctx).Where("id = ?", u.ID).Updates(u); err != nil {
        return err
    }
    core.Forget(ctx.Cache(), "user:"+u.ID, "user:"+u.ID+":permissions")
    return nil
}
```

ลำดับสำคัญ: **เขียนก่อน แล้วค่อย invalidate** ถ้า invalidate ก่อนเขียน
การอ่านที่เข้ามาพร้อมกันอาจเอาค่าเก่ากลับไปใส่ cache แล้ว cache จะผิดอยู่อย่างนั้นจนกว่า TTL จะมาช่วย

โค้ดข้างบนตั้งใจไล่ key ของ user ไว้ครบทั้งสองตัว สิ่งที่ทำให้การ invalidate cache พังจริงๆ
คือค่าที่คำนวณต่อมาจากอีกค่า แล้วเก็บไว้ใต้ key ที่ไม่มีใครจำได้ว่าต้องลบ มีสองนิสัยที่ช่วยได้:

```go
// 1. put derived keys under a prefix, and clear the prefix
core.Forget(c, "user:"+id)
c.DelByPrefix("user:" + id + ":")

// 2. or version the entity, and never delete anything
v, _ := c.Incr("ver:user:"+id, 0, core.NoExpiry)
key := fmt.Sprintf("user:%s:v%d:profile", id, v)
// bumping ver:user:<id> makes every derived key unreachable at once
```

แบบที่สองคุ้มแรงสำหรับ entity ที่มีข้อมูลแตกออกไปหลายมุม: ไม่มีรายชื่อ key ให้คอยดูแลให้ตรงกัน
และไม่มีช่วงที่ invalidate ไปแล้วแค่ครึ่งเดียว

<a id="invalidating-across-replicas"></a>

## Invalidate ข้าม replica

ลบ key ใน redis เท่ากับ invalidate ให้ทุกคน เพราะ redis มีตัวเดียว
แต่ถ้าจะ invalidate สิ่งที่ถืออยู่ **ใน process** — เช่น struct ของ config หรือ map ของ feature flag —
ต้องส่ง message ซึ่งเป็นหน้าที่ของ [pub/sub](./pubsub.md):

```go
// the writer
core.Forget(ctx.Cache(), "config")
ctx.PubSub().Publish("config.changed", cfg.Version)

// every replica
sub.On("config.changed", func(ctx core.IContext, msg *core.PubSubMessage) error {
    return reloadConfig(ctx)
})
```

<a id="what-to-cache"></a>

## ควร cache อะไร

| เหมาะ | ไม่เหมาะ |
|---|---|
| การอ่านที่ต้นทุนสูง และอ่านบ่อยกว่าเขียนมาก | อะไรก็ตามที่เขียนบ่อยกว่าอ่าน |
| ผลลัพธ์จากการเรียก API ภายนอก | ข้อมูลที่ต้องเป็นปัจจุบันเป๊ะ |
| ยอดรวมและรายงานที่คำนวณไว้ | blob ขนาดใหญ่ — ให้ใช้ [storage](./storage.md) |
| การค้นหา session และ token | สำเนาเดียวของอะไรก็ตาม |

สิ่งที่ควรวัดก่อนเพิ่ม cache: เส้นทางที่ไม่มี cache ใช้เวลาจริงเท่าไหร่ และถูกเรียกบ่อยแค่ไหน
เอา cache ไปวางหน้า query 2ms ที่ถูกเรียกนาทีละสองครั้ง ได้ bug ประเภทใหม่มาโดยไม่ประหยัดอะไรเลย

<a id="negative-caching"></a>

## Cache ผลลัพธ์ว่า "ไม่มี" (negative caching)

key ที่ถูกค้นหาอยู่ตลอดแต่ไม่มีอยู่จริงจะไปถึง database ทุกครั้ง ให้ cache ความไม่มีไว้ด้วย — แค่ช่วงสั้นๆ:

```go
type cachedUser struct {
    User  *User `json:"user"`
    Found bool  `json:"found"`
}

res, err := core.Remember(c, "user:"+id, 30*time.Second, func() (cachedUser, error) {
    u, err := repository.New[User](ctx).FindOne("id = ?", id)
    if errors.Is(err, errmsgs.NotFound) {
        return cachedUser{Found: false}, nil
    }
    if err != nil {
        return cachedUser{}, err
    }
    return cachedUser{User: u, Found: true}, nil
})
```

ให้ TTL ของรายการที่ "ไม่มี" สั้นกว่าของรายการที่มีอยู่มากๆ ผู้ใช้ที่เพิ่งสมัครเสร็จ
ไม่ควรถูกบอกว่าไม่มีบัญชีไปอีกห้านาที

## Warming

cache ที่ว่างเปล่าหลังทุก deploy ส่ง traffic นาทีแรกตรงไปที่ database ทั้งหมด ถ้าเรื่องนี้มีผล
ให้เติม key ที่ถูกใช้หนักไว้ตั้งแต่ตอน start หรือเติมตาม [schedule](./scheduler.md):

```go
sc.AddByCron("warm-cache", "*/5 * * * *", func(c core.ICronjobContext) error {
    for _, id := range hotTenants {
        if _, err := core.Remember(c.Cache(), "tenant:"+id, 10*time.Minute, load(c, id)); err != nil {
            return err
        }
    }
    return nil
})
```

การ warm cache เป็นทางเลี่ยงสำหรับ loader ที่ช้าเกินกว่าจะรับตอน cache ว่างได้ ถ้าเส้นทางที่ไม่มี cache
รับ traffic ไม่ได้เลย สิ่งนั้นไม่ใช่ cache แล้ว — มันคือ dependency และควรเป็น dependency ที่หายไปได้

## Best practices

- **cache คือ optimization ไม่ใช่แหล่งความจริง** — ทุกเส้นทางต้องทำงานได้เมื่อ cache miss
  หรือเมื่อไม่มี redis เลย (มันถูกออกแบบให้ degrade เงียบ)
- **key ต้องมีทุกอย่างที่ทำให้ค่าต่างกัน** โดยเฉพาะ **id ของผู้ใช้เมื่อค่าขึ้นกับสิทธิ์** —
  คำตอบของคนอื่นโผล่ข้ามบัญชีคือ incident ไม่ใช่ bug
- **ใส่เวอร์ชันไว้ใน key** (`user:v2:<id>`) เพื่อให้เปลี่ยนรูปแบบค่าได้โดยไม่ต้องไล่ลบ
- **TTL สั้นกว่าที่คิดไว้หนึ่งขั้นเสมอ** และ invalidate ตอนเขียนด้วย — พึ่ง TTL อย่างเดียว
  แปลว่าข้อมูลเก่าค้างได้นานเท่า TTL
- **`Remember` แทนการเขียน get-miss-set เอง** — cache ล่มหรือค่าเก่าผิดรูปก็ยังตอบได้ แต่มัน**ไม่กัน
  stampede** ตัวที่กันคือ [`RememberOnce`](#stampedes)
- **negative caching สำหรับ id ที่ไม่มีจริงแต่ถูกยิงบ่อย** ด้วย TTL สั้นมาก
- **อย่า cache สิ่งที่คำนวณเร็วกว่าการอ่าน cache** — round trip ก็มีราคา
- **อย่าเก็บสิ่งที่หายไม่ได้ไว้ใน cache** (session ที่ไม่มีที่อื่น, counter ที่ต้องแม่น) —
  redis restart แล้วมันหายจริง
