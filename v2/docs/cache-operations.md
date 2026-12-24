# Values & keys

```go
c := ctx.Cache()
```

<a id="set-and-get"></a>

## Set กับ Get

```go
c.Set("user:1", user, time.Minute)    // structs are JSON-encoded
c.Set("token", "abc", time.Hour)      // string/[]byte stored raw
c.Set("config", cfg, core.NoExpiry)   // no expiry
c.Set("user:1", user, core.KeepTTL)   // rewrite, keep the current expiry

var u User
err := c.Get("user:1", &u)            // JSON-decoded into u
if errors.Is(err, core.ErrCacheMiss) {
    // key absent — an ordinary outcome, not a failure
}
```

### Encoding

| `dest` / `value` | สิ่งที่ส่งไปเก็บจริง |
|---|---|
| `string`, `[]byte`, `json.RawMessage` | byte เดิม ไม่แปลง |
| อย่างอื่นทั้งหมด | JSON |

การเก็บ string แบบดิบสำคัญกว่าที่เห็น: token ที่เก็บเป็น JSON จะกลับมาพร้อมเครื่องหมายคำพูดครอบอยู่
แล้ว bug ไปโผล่ตรงที่เอาค่าไปเทียบ ไม่ใช่ตรงที่เขียนมันลงไป

```go
var s string
c.Set("token", "abc", time.Hour)
c.Get("token", &s)          // "abc" — not "\"abc\""
```

<a id="ttl-values"></a>

### ค่า TTL

| ค่าคงที่ | ความหมาย |
|---|---|
| `core.NoExpiry` | เก็บไว้จนกว่าจะลบ |
| `core.KeepTTL` | ตอน `Set` ให้คงเวลาหมดอายุเดิมของ key นั้น ไม่ว่าจะเป็นเท่าไหร่ |
| `core.TTLNoExpiry` | ค่าที่ `TTL()` คืนเมื่อ key มีอยู่และไม่มีวันหมดอายุ |

เลือก TTL ก่อน `NoExpiry` แม้ค่านั้นจะไม่เคยเปลี่ยน key ที่ไม่มีทั้งเวลาหมดอายุและเจ้าของ
คือ leak ที่จะโผล่มาอีกหลายเดือนให้หลังในรูปของ alert เรื่อง memory
และ TTL คือหลักประกันความถูกต้องที่ราคาถูกที่สุดเท่าที่ cache มี: ค่าที่เก่าไปแล้วจะกลับมาถูกต้องเอง

<a id="existence-and-expiry"></a>

## เช็กว่ามี key ไหม และเหลืออายุเท่าไหร่

```go
ok, _ := c.Exists("user:1")

ttl, err := c.TTL("user:1")
switch {
case errors.Is(err, core.ErrCacheMiss):    // the key is not there
case ttl == core.TTLNoExpiry:              // it is, and it never expires
default:                                   // ttl is what remains
}

ok, _ = c.Expire("user:1", time.Hour)      // reports whether the key existed
```

## Deleting

```go
c.Del("user:1", "token")               // absent keys are not an error
n, _ := c.DelByPrefix("session:")      // a whole namespace
```

`DelByPrefix` ไล่ SCAN ทีละ batch ไม่ได้รัน `KEYS` จึงใช้กับ instance ของ production ได้อย่างปลอดภัย —
แต่ต้นทุนยังเป็น *O(keyspace)* ไม่ใช่ *O(จำนวนที่ตรง)* คือต้องเดินผ่านทุก key บน instance
เพื่อหา key ของเรา ใช้ตอน deploy หรือเป็นคำสั่งของ admin ได้ แต่ไม่ควรอยู่ใน request handler

<a id="write-once-idempotency-keys-and-one-shot-flags"></a>

## เขียนครั้งเดียว: idempotency key และ flag ที่ใช้ครั้งเดียว

`SetNX` เขียนเฉพาะเมื่อยังไม่มี key นั้น และบอกกลับมาว่าได้เขียนหรือไม่:

```go
first, _ := c.SetNX("charge:"+idempotencyKey, "1", 24*time.Hour)
if !first {
    return ctx.NewError(nil, emsgs.DuplicateRequest)
}
```

นี่คือกลไกเบื้องหลัง "ประมวลผล request นี้ครั้งเดียวเท่านั้น" ให้ตั้ง TTL ยาวกว่าช่วงที่ client
อาจ retry เข้ามา แต่อย่าให้อยู่ตลอดไป

> เมื่อ cache เป็น **disabled** `SetNX` จะคืน `true` — caller ทุกตัวเชื่อว่าตัวเองมาเป็นคนแรก
> การกันงานซ้ำเป็นเรื่องหนึ่งที่ต้องมี cache จริงๆ ถ้างานซ้ำสร้างปัญหามากกว่าแค่ความรำคาญ
> ให้เช็ก `Enabled()` กันไว้ก่อน

<a id="read-once-otps-and-single-use-tokens"></a>

## อ่านครั้งเดียว: OTP และ token ที่ใช้ได้ครั้งเดียว

```go
var code string
err := c.GetDel("otp:"+phone, &code)   // read and delete in one round trip
if errors.Is(err, core.ErrCacheMiss) {
    return ctx.NewError(nil, emsgs.OTPExpired)
}
```

ถ้าแยกเป็นสองคำสั่ง คืออ่านแล้วค่อยลบ request สองตัวที่มาพร้อมกันจะใช้ OTP เดียวกันผ่านได้ทั้งคู่
ทำใน round trip เดียวแล้วเรื่องนี้เกิดขึ้นไม่ได้

## Batches

```go
c.MSet(map[string]any{"u:1": a, "u:2": b}, time.Minute)   // one pipeline, one TTL

raw, _ := c.MGet("u:1", "u:2", "u:3")   // map[string][]byte; absent keys are absent

users, _ := core.GetJSONMany[User](c, "u:1", "u:2", "u:3")   // typed
```

`MGet` คืนเฉพาะ key ที่มีอยู่ ถ้าไม่มีสักตัว ผลลัพธ์จึง *ว่าง* ไม่ใช่ error
ถ้าต้องรู้ว่าตัวไหน miss ให้วนตาม key ที่ขอไป ไม่ใช่วนตามผลลัพธ์:

```go
ids := []string{"1", "2", "3"}
keys := make([]string, len(ids))
for i, id := range ids {
    keys[i] = "user:" + id
}
found, _ := core.GetJSONMany[User](c, keys...)

var missing []string
for i, k := range keys {
    if _, ok := found[k]; !ok {
        missing = append(missing, ids[i])
    }
}
// load only the missing ones from the database
```

รูปแบบนี้ — `MGet` หนึ่งครั้ง กับ query หนึ่งครั้งสำหรับตัวที่ miss —
คือความต่างระหว่าง *N* round trip กับแค่สอง

<a id="type-safe-helpers"></a>

## Helper แบบ type-safe

```go
user, err := core.GetJSON[User](ctx.Cache(), "user:1")
err = core.SetJSON(ctx.Cache(), "user:1", user, time.Minute)
core.Forget(ctx.Cache(), "user:1", "user:1:permissions")
```

`Forget` ลบแล้วไม่สนใจ error เพราะการให้ request ล้มเหลวเพียงเพราะ *invalidate* cache ไม่สำเร็จ
คือการยอมให้ระบบล่มเพื่อเลี่ยงการอ่านค่าเก่า ใช้ตัวนี้ในจุดที่ค่าเก่ายังพอรับได้
และใช้ `Del` ในจุดที่รับไม่ได้

<a id="changing-the-shape-of-a-cached-value"></a>

## เมื่อรูปร่างของค่าใน cache เปลี่ยน

JSON ใน cache ที่ deploy ก่อนหน้าเขียนไว้จะ decode เข้า struct ใหม่ไม่ได้
ทางออกมีสองทาง และมีทางเดียวที่ปลอดภัย:

```go
// ✅ the key changes with the shape — old values expire on their own
core.SetJSON(c, "user:v2:"+id, user, time.Minute)

// ❌ hoping the old value is still readable
```

`Remember` ถือว่า decode ไม่ผ่านคือ miss แล้วโหลดใหม่อยู่แล้ว
([patterns](./cache-patterns.md)) เส้นทางที่เป็น cache-aside ธรรมดาจึงฟื้นเองได้
ส่วนโค้ดที่อ่าน key ตรงๆ จะไม่ฟื้นเอง

<a id="the-raw-client"></a>

## ใช้ raw client

```go
rdb := ctx.Cache().Redis()      // nil for the memory and disabled backends
if rdb == nil {
    return ctx.NewError(nil, errmsgs.CacheError)
}
err := rdb.ZAdd(ctx, ctx.Cache().Prefix()+"leaderboard", redis.Z{…}).Err()
```

Sorted set, stream, HyperLogLog, Lua — ทุกอย่างที่ interface ไม่ได้ห่อไว้ให้อยู่ตรงนี้
จำไว้สองเรื่อง: `Redis()` เป็น **nil** บน memory backend และ disabled backend
และมัน **ไม่** ใส่ prefix ให้
