# Locks

distributed lock ทำให้งานหนึ่งชิ้นเกิดขึ้นครั้งเดียวในทุก replica ของ service
เรื่องนี้ `sync.Mutex` ทำให้ไม่ได้ เพราะ process ของเราไม่ได้มีอยู่ตัวเดียว

```go
err := core.WithLock(ctx.Cache(), "settle:"+id, time.Minute, func() error {
    return settle(ctx, id)
})
if errors.Is(err, core.ErrLockNotAcquired) {
    // somebody else is doing it — a 409, not a failure
}
```

`WithLock` ขอ lock รันงาน แล้วปล่อย lock ให้ไม่ว่า `fn` จะจบแบบไหน — รวมถึง panic
caller แทบทุกที่ต้องการรูปแบบนี้

::: warning
**ถ้า request หรือ run ถูกยกเลิกกลางงาน lock จะค้างจนครบ TTL** เพราะการปล่อย lock ใช้ context ของ `ctx.Cache()`
ตัวเดียวกับที่เพิ่งถูกยกเลิก redis จึงไม่ได้รับคำสั่ง ให้ถือ lock ด้วย context ที่ไม่ถูกยกเลิกตาม
ส่วนงานข้างในยังใช้ `ctx` เดิมและหยุดตามปกติ:

```go
locks := ctx.Cache().WithContext(context.WithoutCancel(ctx))
err := core.WithLock(locks, "settle:"+id, time.Minute, func() error {
    return settle(ctx, id)
})
```

ใช้ `locks` แบบเดียวกันกับ `Lock` และ `LockWait`
:::

<a id="two-properties-that-matter"></a>

## คุณสมบัติสองข้อที่สำคัญ

**lock หมดอายุเสมอ** ตัวที่ถือ lock แล้ว crash ไปจะปล่อย lock เองโดยไม่ต้องทำอะไร
deploy พังครั้งเดียวจึงทำให้คิวค้างตลอดไปไม่ได้

**การปล่อย lock จะเทียบ token ก่อน** ถ้า lock หมดอายุกลางงานแล้วมีคนอื่นได้ไปแทน
ตัวที่เคยถืออยู่จะไม่มีทางไปปล่อย lock นั้น — ไม่อย่างนั้นจะมี worker สองตัว
เข้าไปอยู่ในส่วนที่ตั้งใจให้มีได้ตัวเดียว

ขาดข้อไหนไปไม่ได้ และทั้งสองข้อคือเหตุผลที่สิ่งนี้เป็น lock ไม่ใช่แค่ `SETNX`

## Acquiring

```go
lock, err := ctx.Cache().Lock("settle:"+id, time.Minute)   // tries once
if errors.Is(err, core.ErrLockNotAcquired) {
    return ctx.NewError(err, emsgs.AlreadyRunning)
}
defer lock.Unlock()          // idempotent, safe to defer
```

ถ้าอยากรอคิวแทนที่จะล้มเหลวทันที:

```go
lock, err := core.LockWait(ctx.Cache(), "import:"+id, time.Minute, 5*time.Second)
```

`LockWait` วนถามทุก 50ms (redis ไม่มีการขอ lock แบบ block) และ **ยอมแพ้** เมื่อครบ deadline
ด้วย `ErrLockNotAcquired` แทนที่จะ block ตลอดไป lock ที่ค้างจึงแสดงออกมาเป็น request ที่ล้มเหลว
ซึ่งเป็นความล้มเหลวแบบที่หาสาเหตุได้ ไม่ใช่ goroutine pool ที่หมดเกลี้ยง

รอให้สั้นเข้าไว้ request ที่ต่อคิวรอ lock ตัวเดียวกันคือ connection ที่ถูกถือค้างไว้เป็นแถว
ถ้าเกินหนึ่งหรือสองวินาที การคืน 409 แล้วให้ client retry เองถูกกว่าสำหรับทุกฝ่าย

<a id="choosing-the-ttl"></a>

## เลือก TTL

TTL คือการเดาว่างานจะใช้เวลานานแค่ไหน:

| สั้นไป | ยาวไป |
|---|---|
| lock หมดอายุกลางงาน แล้ว worker ตัวที่สองเริ่มทำ | ถ้าตัวที่ถือ lock crash งานนั้นจะติดอยู่นานเท่า TTL |

ประเมิน p99 ของงาน คูณสอง แล้วใช้ `Extend` ถ้างานมีโอกาสนานเกินนั้น
ถ้าไม่ระบุ TTL ค่า default คือ 30 วินาที

```go
lock, _ := ctx.Cache().Lock("report:"+id, 2*time.Minute)
defer lock.Unlock()

for _, chunk := range chunks {
    if err := lock.Extend(2 * time.Minute); err != nil {
        // core.ErrLockLost — somebody else owns it now. Stop.
        return ctx.NewError(err, emsgs.LockLost)
    }
    if err := process(chunk); err != nil {
        return err
    }
}
```

`Extend` ที่ล้มเหลวด้วย `core.ErrLockLost` ไม่ใช่อาการสะดุดที่ retry แล้วไปต่อได้
มันแปลว่างานนี้ไม่มี lock คุ้มครองแล้ว และ worker อื่นอาจกำลังทำอยู่ —
ให้หยุด แล้วปล่อยให้ตัวที่ถือ lock อยู่ทำจนเสร็จ

<a id="what-locks-are-actually-for"></a>

## lock มีไว้ใช้กับอะไร

```go
// one outbound call per entity, not one per request
core.WithLock(ctx.Cache(), "sync:"+accountID, 30*time.Second, syncAccount)

// serialising work on a resource with no locking of its own — a file, an API
core.WithLock(ctx.Cache(), "export:"+tenantID, time.Minute, buildExport)
```

และสิ่งที่ lock **ไม่ได้** มีไว้ใช้:

| แทนที่จะใช้ lock เพื่อ | ให้ใช้ |
|---|---|
| ให้ cron รันครั้งเดียวต่อรอบ | [เครื่องหมายว่ารอบนี้ทำแล้ว](#cron-once-per-tick) |
| ป้องกัน row ระหว่างอ่าน แก้ แล้วเขียนกลับ | [transaction กับ `FOR UPDATE`](./database-transactions.md#locking) ของ database |
| เพิ่มค่าตัวเลข | [`Incr`](./cache-counters.md) ซึ่ง atomic อยู่แล้ว |
| "ประมวลผล request นี้ครั้งเดียว" | [`SetNX`](./cache-operations.md#write-once-idempotency-keys-and-one-shot-flags) |
| ป้องกัน document เดียวใน Mongo | `FindOneAndUpdate` ซึ่งเป็น operation เดียว |

database มี lock ของตัวเองอยู่แล้ว ซึ่งผูกกับ transaction ตรวจ deadlock ได้ และปล่อยเองเมื่อ disconnect
lock ใน redis มีไว้สำหรับสิ่งที่ database มองไม่เห็น

<a id="cron-once-per-tick"></a>

## cron ที่ห้ามรันซ้ำในรอบเดียวกัน

`WithLock` กันได้แค่ **ไม่ให้รันพร้อมกัน** ไม่ได้กันไม่ให้รันสองครั้ง สอง pod ที่ยิง cron รอบเดียวกันยังทำงานซ้ำได้เมื่อ:

| เกิดอะไรขึ้น | ทำไม lock ไม่ช่วย |
|---|---|
| งานจบเร็ว แล้ว pod ที่สองเริ่มช้ากว่านิดเดียว (นาฬิกาไม่ตรง, คิวยาว) | `WithLock` ปล่อย lock ทันทีที่งานจบ pod ที่สองจึงขอได้ตามปกติ |
| job ตั้ง `MaxAttempts` มากกว่า 1 | pod ที่สองได้ `LOCK_NOT_ACQUIRED` ซึ่งนับเป็น fail แล้ว**ลองใหม่** หลังตัวแรกปล่อย lock |
| งานนานกว่า TTL ของ lock | lock หมดอายุกลางงาน |
| redis failover หรือไม่ได้ตั้ง `CACHE_*` | มีผู้ถือ lock สองราย หรือทุก pod ได้ lock |

ทางแก้เรียงจากที่ควรลองก่อน:

1. **รัน scheduler แค่ replica เดียว** ให้ pod อื่นรันแค่ API ([Lifecycle & roles](./lifecycle.md)) ไม่มีสอง tick ตั้งแต่แรก
2. **จองรอบไว้ใน database** ถ้าผลของงานอยู่ใน database เดียวกัน แถวที่ unique ต่อรอบกับงานจริง commit ไปพร้อมกัน
   รันซ้ำกี่ครั้งก็เกิดผลครั้งเดียว และถ้า pod ตายกลางทาง แถวจองจะ rollback ไปด้วย:

```go
type JobTick struct {
    Job  string `gorm:"primaryKey"`
    Tick string `gorm:"primaryKey"`     // "2026-08-03"
}

func (JobTick) TableName() string { return "job_ticks" }

func DailySettlement(c core.ICronjobContext) error {
    tick := time.Now().In(bangkok).Format("2006-01-02")

    taken := false
    err := core.DBTransaction(c, func(ctx core.IContext) core.IError {
        if err := repository.New[JobTick](ctx).Create(&JobTick{Job: c.JobName(), Tick: tick}); err != nil {
            taken = errors.Is(err, errmsgs.DuplicateKey)    // มี run อื่นทำรอบนี้ไปแล้ว
            return ctx.NewError(err, err)
        }
        return settle(ctx, tick)
    })
    if taken {
        c.Log().Info("tick already done", "tick", tick)
        return nil                              // ไม่ใช่ความล้มเหลว อย่าให้ runner ลองใหม่
    }
    return err
}
```

3. **`SetNX` ที่ไม่ปล่อย** ถ้างานอยู่นอก database และซ้ำแล้วแค่น่ารำคาญ key มีวันที่อยู่ในตัวและปล่อยให้หมดอายุเอง
   ลบเฉพาะตอนงานล้ม (ถ้า pod ตายกลางทาง รอบนั้นจะหายไป):

```go
key := "ran:daily-digest:" + tick
first, err := c.Cache().SetNX(key, c.RunID(), 36*time.Hour)
if err != nil {
    return err
}
if !first {
    return nil
}
if err := sendDigest(c); err != nil {
    // run อาจถูกยกเลิกไปแล้ว จึงลบด้วย context ที่ไม่ถูกยกเลิกตาม
    _ = c.Cache().WithContext(context.WithoutCancel(c)).Del(key)
    return err
}
return nil
```

<a id="the-honest-caveat"></a>

## ข้อจำกัดที่ต้องบอกตรงๆ

นี่คือ lock แบบ instance เดียว — แบบธรรมดา ไม่ใช่ Redlock ถ้า redis เกิด failover
มีโอกาสที่จะมีผู้ถือ lock พร้อมกันสองราย: primary ให้ lock ไปแล้วล่มก่อนจะ replicate
พอ replica ถูกเลื่อนขึ้นมาแทนก็ให้ lock เดิมซ้ำอีกครั้ง

ช่วงเวลานั้นสั้น แต่ผลที่ตามมาควรพูดกันให้ชัด:
**อย่าใช้ lock นี้เป็นสิ่งเดียวที่กันไม่ให้เก็บเงินลูกค้าซ้ำ**
lock ช่วยลดงานซ้ำ ส่วน idempotency ทำให้งานซ้ำไม่เกิดผลเสีย
ระบบที่ห้ามทำอะไรซ้ำเด็ดขาดต้องใช้ทั้งสองอย่าง

```go
// the lock makes the duplicate rare; the idempotency key makes it harmless
core.WithLock(ctx.Cache(), "charge:"+orderID, time.Minute, func() error {
    first, _ := ctx.Cache().SetNX("charged:"+orderID, "1", 24*time.Hour)
    if !first {
        return nil          // already done
    }
    return charge(ctx, orderID)
})
```

<a id="on-a-disabled-cache"></a>

## เมื่อ cache เป็น disabled

การขอ lock จะ **ได้เสมอ** เพราะไม่มี cache กลางก็ไม่มีอะไรให้ประสานกัน
และถ้าไม่ให้ จะทำให้ deployment ที่มี instance เดียวทำงานนั้นไม่ได้เลย

แปลว่าใน environment ที่ไม่มี redis ทุก replica ถือ lock ทุกตัว บนเครื่อง dev แบบนี้ถูกแล้ว
แต่ใน deployment ที่มีหลาย replica และเผลอไม่ได้ตั้ง `CACHE_*` นี่คือ bug เรื่องความถูกต้องที่เกิดแบบเงียบๆ —
ให้เช็ก `Enabled()` ในเส้นทางที่เรื่องนี้มีผล และให้ log ตอน boot บอกว่า service ได้ cache แบบไหนมา

<a id="locks-and-jobs"></a>

## Lock กับ job

[job runner](./jobs.md) มีนโยบายเรื่องการรันทับกันของตัวเอง ซึ่งเหมาะกว่าเมื่อคำถามคือ
"ควรรัน job นี้ไหมถ้ารอบก่อนยังไม่จบ" ให้หยิบ lock ของ cache มาใช้เมื่อต้องกันข้าม job *คนละตัว*
ข้าม service หรือกันทรัพยากรที่อยู่นอก runner
