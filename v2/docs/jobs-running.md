# Runner & Concurrency

`JobRunner` คือ worker pool ที่หยิบ run จากคิวมารัน — ทุก run เดินผ่านมันเส้นเดียว
ไม่ว่าจะมาจาก schedule, จากปุ่มกด, จาก retry หรือจาก replay

```go
runner := core.NewJobRunner(app, reg,
    core.WithWorkers(4),
    core.WithQueues("default", "heavy"),
)
runner.Start()          // ไม่ block
defer runner.Stop(ctx)  // หรือปล่อยให้ Runner จัดการ
```

`NewJobRunner` ใช้งานได้ทันทีโดยไม่ต้องมี option เลย: queue กับ store อยู่ใน memory,
limiter นับในโปรเซส, ไม่เก็บ log ลง database

## Options ทั้งหมด

| option | default | ทำอะไร |
|---|---|---|
| `WithWorkers(n)` | 4 | กี่ run ที่ **process นี้** รันพร้อมกัน |
| `WithQueues(names…)` | `["default"]` | คิวที่ worker นี้หยิบงาน |
| `WithQueueLimit(queue, n)` | ไม่จำกัด | เพดานของทั้งคิว (ข้าม job) |
| `WithJobStore(s)` | in-memory | ที่เก็บ run + log — [ดู backend](./jobs-store.md) |
| `WithJobQueue(q)` | in-memory | ตัวส่งงานถึง worker |
| `WithJobLimiter(l)` | นับในโปรเซส | ตัวนับ slot — เปลี่ยนเป็น redis เมื่อมีหลาย replica |
| `WithLogPolicy(p)` | `LogOff` | นโยบาย log ตั้งต้นของทุก job |
| `WithLogLimits(l)` | 1000 บรรทัด / 256 KB / ทุก level / tail 50 | เพดานของ log ต่อ run |
| `WithSlotBackoff(d)` | 2 วินาที | รออีกนานแค่ไหนก่อนลองขอ slot ใหม่ |
| `WithWorkerID(id)` | uuid 8 ตัวอักษร | ชื่อที่ปรากฏใน `JobRun.WorkerID` |
| `WithLostRunGrace(d)` | 5 นาที | run ที่ worker ตายไปแล้วต้องเงียบนานเท่าไหร่ก่อนถูกปิด — ค่าติดลบ = ปิดการตรวจ ([Worker ที่ตายกลางทาง](#worker-ที่ตายกลางทาง)) |

`WithWorkerID` คุ้มที่จะตั้งใน Kubernetes ให้เป็นชื่อ pod — `JobRun.WorkerID` จะได้บอก
ได้ทันทีว่า run ที่ค้างอยู่นั้นอยู่บน pod ไหน

```go
core.WithWorkerID(os.Getenv("HOSTNAME"))
```

## สามชั้นของการจำกัด

จำกัดได้สามระดับ และมันคนละคำถามกัน:

```go
core.NewJobRunner(app, reg,
    core.WithWorkers(4),               // ชั้น 1: process นี้รันพร้อมกันได้ 4
    core.WithQueueLimit("heavy", 2),   // ชั้น 2: คิว heavy รวมกันได้ 2
)

core.JobDef{Name: "sync", MaxConcurrent: 1}   // ชั้น 3: job นี้ทีละ 1 (singleton)
```

| ชั้น | ตอบคำถาม | นับที่ไหน |
|---|---|---|
| `WithWorkers` | process นี้ทำงานหนักได้แค่ไหน | ในโปรเซส เสมอ |
| `WithQueueLimit` | ทรัพยากรร่วม (database, API ปลายทาง) รับได้แค่ไหน | ผ่าน limiter |
| `JobDef.MaxConcurrent` | job นี้ทับซ้อนตัวเองได้ไหม | ผ่าน limiter |

สองชั้นล่างผ่าน `ILimiter` — ซึ่ง**ค่า default นับเฉพาะในโปรเซสนี้** พอมีหลาย replica
`MaxConcurrent: 1` จึงแปลว่า "หนึ่งต่อ pod" เงียบๆ วิธีแก้อยู่ที่
[Cluster-wide limits](#cluster-wide-limits)

### Queue: แยกงานหนักออกจากงานเบา

`Queue` บน `JobDef` เป็นแค่ป้าย ส่วน `WithQueues` บน runner คือคนเลือกว่าจะหยิบป้ายไหน
สองอย่างนี้รวมกันคือวิธีแยก worker pool โดยไม่ต้องแยก binary:

```go
// deployment A — งานสั้นๆ ตอบเร็ว
core.NewJobRunner(app, reg, core.WithQueues("default"), core.WithWorkers(8))

// deployment B — งานหนัก แยก resource ออกไปเลย
core.NewJobRunner(app, reg, core.WithQueues("heavy"), core.WithWorkers(2))
```

::: warning
**run ที่อยู่ในคิวที่ไม่มี worker ไหนหยิบ จะค้างอยู่ตลอดกาล** โดยไม่มี error — เพิ่ม
`Queue: "heavy"` ให้ job แล้วลืมเพิ่มใน `WithQueues` ของ deployment ไหนเลย คืออาการ
"job ไม่ทำงาน" ที่หาสาเหตุยากที่สุด boot log พิมพ์ทั้ง `queues` ของ runner และ `queue`
ของแต่ละ job ไว้ให้เทียบกันด้วยเหตุผลนี้
:::

### เมื่อชนเพดาน: สามนโยบาย

| นโยบาย | เกิดอะไรขึ้น | ใช้กับ |
|---|---|---|
| `ConcurrencyEnqueue` *(default)* | รอคิวของมัน ไม่มีอะไรหาย | งานทั่วไป |
| `ConcurrencySkip` | จบเป็น `skipped` | **ทุกอย่างที่ตั้งเวลาถี่ๆ** |
| `ConcurrencyReplace` | ยกเลิก run ที่เก่ากว่าแล้วทำแทน | งาน rebuild ที่ "ตัวล่าสุดชนะ" |

> cron job ที่ถี่แล้วใช้ `Enqueue` คือหลุมพรางคลาสสิก: ถ้า run หนึ่งใช้เวลานานกว่า
> ช่วงห่างของรอบ คิวจะยาวขึ้นไม่มีวันหมด กรณีนั้นให้ใช้ `Skip`

ภายใต้ `ConcurrencyEnqueue` run ที่ยังไม่ได้ slot จะกลับไปรอในคิวแล้วลองใหม่ทุก
`WithSlotBackoff` (default 2 วินาที) — ปรับให้ยาวขึ้นถ้ามี job ที่รอ slot นานๆ จนการ
poll ถี่ๆ เริ่มเปลืองไปเปล่าๆ

## Retry

```go
core.JobDef{
    Name:        "recalc",
    MaxAttempts: 3,                                              // รวมครั้งแรก
    Backoff:     core.ExponentialBackoff(time.Second, 2*time.Minute),
}
```

run ที่ fail และยัง `MaxAttempts` เหลือ จะกลับเข้าคิวพร้อม `ScheduledAt` ที่เลื่อนไปตาม
backoff — **เป็น run เดิม attempt ถัดไป** ไม่ใช่ run ใหม่ ประวัติจึงไม่บวมและ
`c.Attempt()` บอกได้ว่านี่ครั้งที่เท่าไหร่

`ExponentialBackoff(base, max)` คูณสองไปเรื่อยๆ จนชนเพดาน เขียน backoff เองก็ได้ —
มันเป็นแค่ `func(attempt int) time.Duration`:

```go
core.JobDef{Backoff: func(attempt int) time.Duration {
    return time.Duration(attempt) * 30 * time.Second   // 30s, 60s, 90s…
}}
```

ที่ต้องคิดก่อนตั้ง `MaxAttempts > 1`: **run ถูกส่งถึงอย่างน้อยหนึ่งครั้ง (at-least-once)**
run ที่ถูก shutdown ขัดกลางทางกลับเข้าคิวแล้วเริ่มใหม่ตั้งแต่ต้น handler จึงต้อง idempotent อยู่ดี ไม่ว่าจะ
ตั้ง retry ไว้เท่าไหร่ และ `MaxAttempts` ใช้กับ**ทุก**ความล้มเหลว รวมถึง parameter ที่ผิด ซึ่งลองกี่ครั้งก็ผิดเหมือนเดิม

## Timeout กับ StopGrace

```go
core.JobDef{Timeout: 10 * time.Minute, StopGrace: time.Minute}
```

- **`Timeout`** — ครบเมื่อไหร่ context ของ run ถูก cancel query, HTTP call, การรอ lock
  ทุกอย่างที่ผูก context ถูกยกเลิกให้เอง
- **`StopGrace`** — หลังจากนั้น runner รอ handler *คืนค่า* อีกเท่านี้ ถ้ายังไม่คืน มันจะ
  ถูกบันทึกว่า canceled แล้วปล่อยทิ้ง พร้อม warning:

```
WARN job ignored cancellation; abandoning it job=import run_id=… grace=30s
```

Go ฆ่า goroutine ไม่ได้ — การยกเลิกจึงเป็นความร่วมมือเสมอ loop ยาวๆ ต้องเช็คเอง:

```go
for _, item := range items {
    if c.IsStopping() {
        return c.Err()
    }
    // …
}
```

handler ที่ไม่เคยเช็คคือ handler ที่ยึด worker ไว้จนกว่าจะจบเอง (แต่ไม่ตลอดกาล — grace
period คือเพดาน)

## Start บอกว่า worker นี้รันอะไรได้บ้าง

`runner.Start()` log ทุก job ใน registry พร้อมค่าที่**มีผลจริง**:

```json
{"level":"INFO","msg":"job runner started","workers":4,"queues":["default"]}
{"level":"INFO","msg":"job registered","job":"nightly-report","queue":"default",
 "timeout":"10m0s","attempts":3,"schedule":"cron(0 2 * * *)",
 "next_run":"2026-07-31T02:00:00+07:00","in":"12h22m29s"}
{"level":"INFO","msg":"job registered","job":"reindex","queue":"default",
 "timeout":"5m0s","attempts":1,"trigger":"manual","max_concurrent":1,"on_conflict":"skip"}
```

"job runner started, workers=4" บอกว่ามี worker ขึ้น แต่ไม่ได้บอกว่ามันเป็น worker
*ของอะไร* — ซึ่งคือสิ่งแรกที่อยากรู้เวลา job ไม่ทำงาน และการไปหาจากโค้ดแปลว่าต้องรู้
ว่า module ไหน register อะไรไว้บ้าง

`timeout` กับ `attempts` เป็นค่าหลัง default แล้ว: job ที่ไม่ตั้ง `Timeout` log
`5m0s` ไม่ใช่ `0s` เพราะ `0s` อธิบาย struct ไม่ได้อธิบายพฤติกรรม

registry ที่ว่างเปล่าได้ **warning** — worker แบบนั้นสตาร์ทได้ปกติแล้วไม่ทำอะไรเลย

ดู [Boot log](./logging-practices.md#boot-log) สำหรับภาพรวมทั้งกระบวนการ start

## Shutdown

```go
runner.Stop(ctx)   // หรือ core.NewRunner(app, core.RunJobs(runner))
```

1. หยุดหยิบงานใหม่ทันที
2. รอ run ที่ทำอยู่จนครบ deadline ของ `ctx`
3. ครบแล้วยังไม่เสร็จ → สั่ง cancel (แต่ละ handler ยังได้ `StopGrace` ของตัวเอง)
4. run ที่ไม่จบ **กลับเข้าคิว ไม่ใช่ถูกทำเครื่องหมายว่า fail** — มันยังไม่เคยมีโอกาสได้ fail

```
INFO job run interrupted by shutdown, returned to the queue job=import run_id=…
```

ข้อสุดท้ายมีผลจริงกับการออกแบบ: run ที่กลับเข้าคิวจะถูกรันใหม่ตั้งแต่ต้นโดย worker ตัวไหน
ก็ได้ — อีกเหตุผลที่ handler ต้อง idempotent และเป็นเหตุผลที่ job ยาวๆ ควรแบ่งเป็นช่วง
ที่บันทึกความคืบหน้าไว้ ไม่ใช่ทำรวดเดียวสามชั่วโมง

::: warning
ใช้ in-memory queue อยู่ **run ที่กลับเข้าคิวจะหายไปพร้อม process** ความปลอดภัยตรง
นี้มาจากการเปลี่ยนไปใช้ [SQL backend](./jobs-store.md)
:::

## Worker ที่ตายกลางทาง

shutdown ปกติคืน run กลับเข้าคิวให้เอง แต่ pod ที่ถูก OOM kill หรือ node ที่หายไป ไม่มี
โอกาสเขียนอะไรเลย แถวใน database จึงค้างเป็น `running` และทุก trigger ที่ใช้ `IdemKey`
เดียวกันจะได้ run ที่ตายแล้วกลับไปแทนที่จะเริ่มใหม่

runner หา run แบบนี้ให้ตอน `Start()` และทุกหนึ่งนาทีหลังจากนั้น run ถือว่าหายเมื่อครบทั้งสองข้อ:

- เลย `Timeout` + `StopGrace` ของ job + `WithLostRunGrace` นับจากเวลาเริ่ม (เลยจุดนั้นไปแล้ว
  runner เองก็เลิกรอ handler จึงไม่มีทางมี worker ที่ยังทำงานอยู่จริง)
- ไม่มีการเขียนแถวนั้นเลยตลอดช่วง `WithLostRunGrace`

มันถูกปิดเป็น `failed` พร้อม code `JOB_WORKER_LOST` และ log `Error` (ขึ้น Sentry) หรือเป็น
`canceled` ถ้ามีคนสั่งยกเลิกไว้ก่อนแล้ว

**ไม่ถูกส่งกลับเข้าคิว** แม้ `MaxAttempts` จะยังเหลือ เพราะไม่มีใครรู้ว่า handler ทำไปถึงไหน
รอบถัดไปของ schedule จะรันตามปกติ หรือกด Replay เองเมื่อรู้ว่าปลอดภัย

- runner ปิดเฉพาะ job ที่**ตัวเอง**ลงทะเบียนไว้ เพราะต้องรู้ `Timeout` ของมัน
- หลาย replica หาพร้อมกันได้ การปิดเป็น UPDATE เดียวที่มีเงื่อนไข run หนึ่งจึงถูกปิดครั้งเดียว
- service ที่มีตัวเก็บกวาดของตัวเองอยู่แล้ว ปิดอันนี้ด้วย `core.WithLostRunGrace(-1)`

## Cluster-wide limits

ทุกอย่างข้างบนคิดบน replica เดียว ซึ่ง concurrency limit ที่นับในโปรเซสถูกต้องพอดี
พอรันหลาย replica สิ่งที่ต้องทำคือเปลี่ยน implementation ไม่ใช่เขียน job ใหม่ —
handler และนิยามของ job ไม่ต้องเปลี่ยน

limiter ที่เป็น default นับเฉพาะในโปรเซสนี้ `MaxConcurrent: 1` จึงแปลว่า
"หนึ่ง run ต่อ pod" แบบเงียบๆ: สาม replica ก็ settlement สาม run
ย้ายไปนับใน redis แล้ว limit จะมีความหมายตรงตามที่เขียน

```go
lim, err := core.NewRedisLimiter(app)
if err != nil {
    return err
}
runner := core.NewJobRunner(app, reg, core.WithJobLimiter(lim))
```

มันใช้ cache ที่ตั้งค่าไว้แล้ว (`CACHE_*`) — ไม่ต้องมี infrastructure ใหม่ และไม่มีอะไรต้อง migrate
limit ทั้งสองตัวผ่านมันหมด: `JobDef.MaxConcurrent` และ `WithQueueLimit`

slot ถือไว้ด้วย **lease** ที่ limiter ต่ออายุให้ตลอดเวลาที่ run ยังทำงาน จึงฆ่า pod ได้อย่างปลอดภัย:
slot ถูกปล่อยเมื่อผู้ถือเงียบไป crash จึงทำให้ job แบบ singleton ค้างไม่ได้
และไม่ต้องมี job คอยเก็บกวาด เวลาของ lease นับจากนาฬิกาของ redis ไม่ใช่ของผู้เรียก
replica ที่นาฬิกาไม่ตรงกันจึงยังเห็นตรงกันว่าใครถืออะไรอยู่ (ต้องใช้ redis 5 ขึ้นไป)

```go
core.NewRedisLimiter(app,
    core.WithLimiterCache("jobs"),      // a named cache, not the default one
    core.WithLimiterLease(time.Minute), // how long a dead holder keeps its slot
    core.WithLimiterPrefix("group:limiter:"), // share one limit between services
)
```

สองเรื่องที่ควรรู้ก่อน deploy:

- **ไม่มี redis ก็สร้างไม่ผ่าน** ไม่แอบถอยไปนับในโปรเซสเดียวให้ job ที่ตั้ง
  `MaxConcurrent: 1` แล้วรัน replica ละครั้งแบบเงียบๆ คือบั๊กที่ตัวนี้มีไว้กันโดยตรง
  config ที่ผิดจึงเป็น error ตั้งแต่ boot ถ้ามี replica เดียว ใช้ default
  `core.NewInProcessLimiter()` ต่อไปได้เลย
- **redis ล่มนับเป็น "ไม่มี slot ว่าง"** ไม่มีวันนับเป็น "ไปต่อได้" ภายใต้ default
  `ConcurrencyEnqueue` run แค่กลับมาลองใหม่หลัง slot backoff ผลคืองานช้าลง
  แต่ภายใต้ `ConcurrencySkip` redis ล่มแบบเดียวกันจะทำให้ run ถูก skip —
  บรรทัด log บอกว่าเป็นกรณีไหน

โดย default limit ของแต่ละ service แยกกัน ตาม namespace ที่ได้จาก cache prefix ของตัวเอง
ถ้าสอง service รัน job เดียวกันและอยากให้นับรวมกัน ใช้ `WithLimiterPrefix`

`ILimiter` เป็น interface สองเมธอด (`Acquire` / `Count`) — backend อื่นเขียนเองได้
ถ้าจำเป็น แต่ทั้ง redis และ in-process ครอบคลุมกรณีที่เจอจริงเกือบทั้งหมด

### ยังต้องคิดเองเมื่อมีหลาย replica

- **scheduler** — arm ไว้ที่ replica เดียว หรือให้ job ที่ตั้งเวลาไว้ใช้
  `MaxConcurrent: 1` + `ConcurrencySkip` เพื่อให้ enqueue ที่ซ้ำกันยุบเหลือหนึ่ง
- **queue** — ยังเป็น polling บน SQL อยู่ ถ้า latency ระดับวินาทีไม่พอ ค่อยเปลี่ยน
  `IJobQueue` เป็น redis
- **cancel** — ส่งผ่าน store แล้ว poll ทุก 2 วินาที ไม่ใช่ push
