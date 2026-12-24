# Jobs

job คือฟังก์ชันที่มีชื่อ ตั้งเวลาให้รันก็ได้ **และ** สั่งรันเองก็ได้ พร้อม parameter
ทุก run — ไม่ว่าจะมาตามเวลา, สั่งเอง, retry หรือ replay — กลายเป็น record `JobRun`
ที่ query, เฝ้าดู, ยกเลิก และรันซ้ำได้

> ถ้าย้ายมาจาก scheduler ตัวเดิม: `AddByCron` / `AddByDuration` และ signature ของ
> `JobFunc` ไม่เปลี่ยน สิ่งที่เปลี่ยนคือ tick จะ *เอา run เข้าคิว* แทนที่จะเรียกฟังก์ชันตรงๆ
> job ที่ตั้งเวลาไว้จึงได้ status และ log มาโดยไม่ต้องทำอะไรเพิ่ม

<a id="the-shape-of-it"></a>

## ภาพรวมการทำงาน

```
  cron tick ──┐
  manual   ───┼─► JobRun{queued} ─► IJobQueue ─► worker ─► your handler
  retry ──────┘                                    │
                                                   └─► IJobStore (status, logs)
```

scheduler ไม่เคยรันอะไรเอง มันแค่ enqueue run ที่สั่งเองกับ run ตามเวลาจึงทำงานเหมือนกันทุกอย่าง
เพราะมี code path เดียว ไม่ใช่สอง

<a id="what-this-section-covers"></a>

## ในหมวดนี้มีอะไรบ้าง

| Page | |
|---|---|
| [Defining Jobs & Parameters](./jobs-defining.md) | `JobDef` ทุก field, typed params + validation, schema สำหรับ admin UI |
| [Runner & Concurrency](./jobs-running.md) | worker, queue, limit ทั้งสามชั้น, retry/backoff, timeout, boot log |
| [Operating Runs](./jobs-operations.md) | trigger, cancel, pause/resume, replay, progress, logs, retention, admin API |
| [Store & Queue Backends](./jobs-store.md) | in-memory vs SQL, เขียน backend เอง, query ประวัติด้วย repository |
| [Best Practices & Recipes](./jobs-patterns.md) | idempotency, งานใหญ่ที่เดินต่อได้, fan-out, เฝ้าดูอะไร, checklist |
| [Scheduler (Cron)](./scheduler.md) | ตัว tick ที่ป้อนงานเข้า runner |
| [Testing](./testing-jobs.md) | รัน job ในเทสโดยไม่ต้องมี worker จริง |

<a id="smallest-useful-setup"></a>

## setup ที่เล็กที่สุดที่ใช้งานได้จริง

```go
bangkok, err := time.LoadLocation("Asia/Bangkok")
if err != nil {
    log.Fatal(err)
}

reg := core.NewJobRegistry()

_ = reg.Register(core.JobDef{
    Name:     "nightly-report",
    Schedule: core.CronIn(bangkok, "0 2 * * *"),   // ตี 2 เวลาไทย ไม่ว่า container จะตั้ง TZ เป็นอะไร
}, func(c core.ICronjobContext) error {
    c.Log().Info("building report")
    return nil
})

runner := core.NewJobRunner(app, reg)   // in-memory queue + store, no config
runner.Start()

sc, _ := core.NewScheduler(app, runner)
_ = sc.Start()
```

`core.Cron("0 2 * * *")` ที่ไม่บอก timezone อ่านตามเวลาของ process ซึ่งใน container มักเป็น UTC (ตี 2 กลายเป็น
9 โมงเช้าไทย) ถ้ามี job ตามเวลาหลายตัว ตั้งครั้งเดียวทั้ง scheduler ด้วย
[`core.WithSchedulerLocation(bangkok)`](./scheduler.md#timezone) แล้วใช้ `core.Cron` ได้ตามปกติ

สั่งรันเองเดี๋ยวนี้เลย:

```go
run, err := runner.Trigger(ctx, "nightly-report", nil, core.TriggerOptions{By: userID})
```

ค่า default ทั้งชุดใช้งานได้จริงโดยไม่ต้องตั้งอะไรเลย — in-memory store + queue,
worker 4 ตัว, timeout 5 นาที, ไม่ retry, ไม่เก็บ log ลง database สิ่งที่ต้อง
เปลี่ยนเมื่อขึ้น production คือ[เปลี่ยน backend เป็น SQL](./jobs-store.md) ซึ่งเป็นการ
เพิ่ม option สองบรรทัด

`Trigger` ใน `core.DBTransaction` จะรอ commit ก่อนส่ง run เข้า queue ถ้า rollback job ไม่ถูกรัน
ดู[Context transactions: JobRunner ใน transaction](./database-context-transactions-reference.md#jobrunner-ใน-transaction)

## Jobs หรือเครื่องมืออื่น

| อยากได้ | ใช้ |
|---|---|
| งานของ service เราเอง ที่ต้องมีประวัติ/retry/สั่งรันเองได้ | **jobs** |
| งานที่ต้องยิงตามเวลา | **jobs + [scheduler](./scheduler.md)** — scheduler ไม่ได้รันเอง มันแค่ enqueue |
| งานที่ **service อื่น** ต้องรับไปทำ | [Message Queue](./mq.md) |
| แจ้งให้รู้เฉยๆ ไม่ต้องมีใครรับผิดชอบ | [Pub/Sub](./pubsub.md) |
| งานสั้นๆ ที่ผลลัพธ์ต้องกลับไปใน response | ทำใน request ไปเลย — job ที่ caller ต้องรอ คือ request ที่ช้าลงบวกกับ record ที่ไม่มีใครดู |

จุดที่คนมักเลือกผิด: ใช้ MQ ส่งงานให้ **ตัวเอง** เพราะอยากได้ retry — jobs ให้ retry,
backoff, run log, cancel และหน้า admin มาให้แล้ว โดยไม่ต้องมี broker และไม่ต้องมี
topology ให้ดูแล

## ครบวงจรหน้าตาแบบนี้

```go
// 1. นิยาม
type ReportParams struct {
    Date *string `json:"date"`
}

_ = core.RegisterJob(reg, core.JobDef{
    Name:        "sales-report",
    Description: "สรุปยอดขายรายวัน",
    Schedule:    core.CronIn(bangkok, "0 2 * * *"),
    Queue:       "heavy",
    Timeout:     10 * time.Minute,
    MaxAttempts: 3,
    Backoff:     core.ExponentialBackoff(time.Second, 2*time.Minute),
    MaxConcurrent: 1,
    Concurrency:   core.ConcurrencySkip,
    Logs:          core.LogPolicyPtr(core.LogOnFailure),
}, func(c core.ICronjobContext, p *ReportParams) error {
    c.Progress(50, "อ่านข้อมูลเสร็จ")
    c.SetResult(map[string]any{"rows": n})
    return nil
})

// 2. worker ที่รันมัน
runner := core.NewJobRunner(app, reg,
    core.WithWorkers(4),
    core.WithQueues("default", "heavy"),
    core.WithJobStore(jobstore.New(app)),
    core.WithJobQueue(jobstore.NewQueue(app)),
)
runner.Start()

// 3. สั่งรันเอง
run, _ := runner.Trigger(ctx, "sales-report", &ReportParams{Date: &d},
    core.TriggerOptions{By: userID, IdemKey: "sales-report:2026-08-03"})
```

แต่ละบรรทัดในนั้นมีหน้าอธิบายของตัวเอง — [นิยาม](./jobs-defining.md) ·
[runner](./jobs-running.md) · [การสั่งงาน](./jobs-operations.md) ·
[backend](./jobs-store.md)

## Examples

ตัวอย่างที่รันได้จริง ไฟล์ละหนึ่งหัวข้อ อยู่ใน [`examples/jobs/`](../examples/jobs/):

| ไฟล์ | หัวข้อ |
|---|---|
| `01_basic.go` | job ที่ตั้งเวลา และ job ที่สั่งรันเองอย่างเดียว |
| `02_params.go` | parameter ที่มี type และผ่าน validation |
| `03_concurrency.go` | การจำกัดจำนวน และสามนโยบายเมื่อ run ทับกัน |
| `04_stop.go` | job ที่ยกเลิกได้, pause, shutdown |
| `05_logs.go` | นโยบาย log, live tail, การอ่าน log |
| `06_replay.go` | replay, retry, idempotency |
| `07_store.go` | run ที่ไม่หายเมื่อ restart, ตั้งชื่อตารางเอง, ทำรายงาน |
| `08_http_admin.go` | admin API |
| `09_cluster.go` | อะไรเปลี่ยนไปเมื่อมีมากกว่าหนึ่ง replica |
