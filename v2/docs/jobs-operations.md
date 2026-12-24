# Operating Runs

ทุกอย่างที่ทำกับ run **หลังจาก**นิยาม job ไว้แล้ว — สั่งรัน, ดูสถานะ, ยกเลิก, เล่นซ้ำ,
อ่าน log, ล้างของเก่า `JobRunner` เปิด API ครบชุดไว้ให้ ส่วน HTTP อยู่ที่ service ของคุณ
ซึ่งเป็นที่ที่ authentication อยู่แล้ว

## วงจรชีวิตของหนึ่ง run

```
queued ──► running ──► succeeded
   │          │
   │          ├──► failed      (attempts หมด; ถ้ายังเหลือ กลับไป queued)
   │          └──► canceled
   └──► skipped                (ถูก concurrency policy ตัดออก)
```

`RunStatus.IsTerminal()` บอกว่าสถานะนั้นจบแล้วหรือยัง (`succeeded`, `failed`,
`canceled`, `skipped`) — ใช้ตอนเขียน polling หรือ dashboard จะได้ไม่ต้องไล่เทียบเอง

`JobRun.Trigger` บอกว่าใครเป็นคนสั่ง: `schedule`, `manual`, `retry`, `replay`, `event`

## Trigger

```go
run, err := runner.Trigger(ctx, "report", params, core.TriggerOptions{
    By:          userID,                        // ใครสั่ง
    IdemKey:     "report:2026-08-03",           // กันกดซ้ำ
    Delay:       5 * time.Minute,               // เลื่อนเวลาเริ่ม
    Trigger:     core.TriggerEvent,             // บันทึกสาเหตุให้ตรงความจริง
    MaxAttempts: 1,                             // override retry เฉพาะ run นี้
    CaptureLogs: core.LogPolicyPtr(core.LogAlways),
})
```

| option | ใช้เมื่อ |
|---|---|
| `By` | เก็บว่าใครกด — ปรากฏใน `JobRun.TriggeredBy` |
| `IdemKey` | **ขณะที่ยังมี run ที่ key เดียวกันไม่จบ การ trigger ซ้ำจะคืน run เดิม** ไม่สร้างใหม่ |
| `Delay` | เลื่อน `ScheduledAt` ออกไป |
| `Trigger` | default `manual` — ตั้งเป็น `event` เมื่อสิ่งที่สั่งคือระบบ ไม่ใช่คน |
| `MaxAttempts` | run เดียวที่อยากให้ retry (หรือไม่ retry) ต่างจากนิยาม |
| `CaptureLogs` | "รันทีนี้ขอ log เต็ม" — escape hatch ของ operator |

`IdemKey` คือคำตอบของปุ่มที่ถูกกดสองครั้ง: trigger ครั้งที่สองได้ run เดิมกลับไป (params ใหม่ไม่ถูกใช้) ตั้งให้เป็น
สิ่งที่**อธิบายงาน** ไม่ใช่ค่าที่สุ่มใหม่ทุกครั้ง:

```go
// ✅ งานเดียวกัน = key เดียวกัน
IdemKey: fmt.Sprintf("settle:%s", date.Format("2006-01"))

// ❌ ไม่กันอะไรเลย
IdemKey: uuid.NewString()
```

::: warning
**`IdemKey` กันซ้ำเฉพาะตอนที่ run เดิมยัง `queued` หรือ `running`** พอ run นั้นจบ ไม่ว่าสำเร็จหรือ fail
trigger ด้วย key เดิมจะสร้าง run ใหม่ และสอง request ที่เข้ามาพร้อมกันพอดีอาจได้คนละ run เพราะเป็นการเช็กแล้วค่อยเขียน

webhook ที่ถูกส่งซ้ำในอีกสิบนาที หรืองานที่ทำสองครั้งไม่ได้เลย (ตัดเงิน, ส่งเมล) จึงต้องมีแถวที่ unique ใน database
ให้ handler ของ job เช็กเองด้วย ดูตัวอย่างที่
[รับ webhook](../examples/recipes/webhook-receiver/README.md)
:::

error ที่เป็นไปได้: `404 JOB_NOT_FOUND` (ไม่มี job ชื่อนี้ใน process นี้),
`409 JOB_PAUSED`, และ error จาก store ส่วน **parameter ที่ผิดไม่ใช่ error ของ `Trigger`** มันสร้าง run
ที่ไป fail ตอนถูกหยิบ ([Parameters](./jobs-defining.md#parameters))

### รอผลลัพธ์

```go
run, err := runner.TriggerAndWait(ctx, "report", params)   // trigger แล้วรอจนจบ
done, err := runner.Wait(ctx, runID)                       // รอ run ที่มีอยู่แล้ว
```

ทั้งคู่ poll ทุก 50ms จนกว่าสถานะจะ terminal หรือ `ctx` หมดอายุ — เหมาะกับปุ่ม "run now"
ที่คนนั่งดูอยู่ และกับเทส **ไม่เหมาะ**กับ HTTP handler ทั่วไป: request ที่รอ job สาม
นาทีคือ request ที่ timeout

## ดูสถานะ

```go
run, err := runner.Run(ctx, runID)                  // run เดียว: ไม่มี id นี้ → 404 JOB_RUN_NOT_FOUND
page, _ := runner.Runs(ctx, core.JobRunFilter{
    JobName:  "report",
    Statuses: []core.RunStatus{core.RunFailed},
    Trigger:  core.TriggerSchedule,
    Queue:    "heavy",
    From:     &since,
    To:       &until,
    Page:     &core.PageOptions{Limit: 20},
})
```

`JobRun` ที่ได้กลับมามีทุกอย่างที่หน้า admin ต้องใช้: `Status`, `Attempt`/`MaxAttempts`,
`StartedAt`/`FinishedAt`/`DurationMS`, `Progress`/`ProgressMessage`, `Result`, `Error`,
`WorkerID`, `TriggeredBy`, `ReplayOf`/`RootID`

handler รายงานความคืบหน้าและผลลัพธ์เองได้:

```go
c.Progress(50, "halfway")
c.SetResult(map[string]any{"rows": n})
```

`SetResult` รับอะไรก็ได้ที่ marshal เป็น JSON ได้ — ถ้า marshal ไม่ได้ จะได้ warning ใน
log แทนที่จะทำให้ run พัง

## หยุด run: Cancel, Pause และ Stop

```go
runner.Cancel(ctx, runID, by, reason)  // one run
runner.Pause("report")                 // the whole job: no schedule, no triggers
runner.Resume("report")                // undo
runner.Stop(shutdownCtx)               // the process: drain, then requeue
```

run ที่ **queued** อยู่จะถูกดึงออกจากคิวและไม่ได้เริ่มเลย ส่วน run ที่ **running** อยู่
จะถูกขอให้หยุด — และเพราะ Go ฆ่า goroutine ไม่ได้ handler จึงต้องให้ความร่วมมือ:

```go
for _, item := range items {
    if c.IsStopping() {
        return c.Err()
    }
    ...
}
```

ทุกอย่างที่ผ่าน context (DB, cache, HTTP, MQ) ถูกยกเลิกให้เอง ที่ต้องเช็คมีแค่ loop
ที่เขียนเอง handler ที่ไม่สนใจจะถูกบันทึกเป็น canceled หลังครบ `StopGrace`
แล้วปล่อยทิ้งพร้อม warning — มันจึงยึด worker ไว้ตลอดกาลไม่ได้

ตอน shutdown run ที่จบไม่ทันจะ **กลับเข้าคิว** ไม่นับว่า fail
เพราะมันยังไม่ทันมีโอกาสได้ fail

**Pause** หยุดที่ต้นทาง: job ที่ pause อยู่จะไม่ถูก schedule และ `Trigger` จะได้
`409 JOB_PAUSED` — แต่ run ที่อยู่ในคิวแล้วยังเดินต่อจนจบ ใช้ตอนที่ปลายทางล่มและอยาก
หยุดเลือดก่อนโดยไม่ต้อง deploy

::: warning
**สถานะ pause อยู่ใน registry ของโปรเซส ไม่ได้อยู่ใน database** — pause บน pod หนึ่ง
ไม่มีผลกับ pod อื่น และหายไปเมื่อ restart ถ้าต้องการ pause ทั้ง cluster ให้เก็บ flag ไว้
เองแล้วเช็คใน handler หรือ pause ทุก replica ผ่าน admin API ของแต่ละตัว
:::

## Retry, replay, idempotency

สี่อย่างที่คนเรียกรวมกันว่า "รันใหม่":

| | ใครเป็นคนทำ | ผลลัพธ์ |
|---|---|---|
| **Retry** | runner ทำหลัง fail ขณะที่ `MaxAttempts` ยังเหลือ | run เดิม attempt ถัดไป |
| **Replay** | คน ทำกับ run ที่ *จบแล้ว* | run **ใหม่** ที่โยงกันด้วย `ReplayOf`/`RootID` |
| **Cancel** | คน ทำกับ run ที่ยังไม่จบ | `canceled` |
| **IdemKey** | คนเรียก ตอน trigger | ได้ run เดิมกลับไป ถ้ามันยังไม่จบ |

```go
runner.Replay(ctx, oldRunID, core.ReplayOptions{By: user})           // same params
runner.Replay(ctx, oldRunID, core.ReplayOptions{Params: newParams})  // fixed input
```

replay สร้าง record ใหม่เสมอ — ไม่มีการเขียนทับประวัติ job ที่ทำซ้ำแล้วอันตรายปิดไว้ได้:

```go
core.JobDef{Name: "payout", Replayable: core.BoolPtr(false)}   // replay → 403
```

`RootID` ชี้ไป run แรกสุดของสายเสมอ (replay ของ replay ก็ยังชี้กลับไปที่ต้นฉบับ) —
ใช้กรองประวัติทั้งสายในคำสั่งเดียว:

```go
repository.New[core.JobRun](ctx).Where("root_id = ?", rootID).Order("created_at").FindAll()
```

run ถูกส่งถึง **อย่างน้อยหนึ่งครั้ง (at least once)** (run ที่ถูก deploy ขัดกลางทางกลับเข้าคิวแล้วเริ่มใหม่)
handler จึงต้อง idempotent

<a id="logs-—-off-by-default"></a>

## Logs — ปิดไว้เป็น default

log ที่เก็บลง database คือส่วนที่แพงที่สุดของระบบ หนึ่ง run คือหนึ่งแถว แต่ log ของมันคือ N แถว
job ที่รันทุก 30s และ log 20 บรรทัด ตัวเดียวก็เขียนราว 1.7M แถวต่อเดือน
`LogOff` จึงเป็น default

ปิดแล้วไม่ได้แปลว่ามองไม่เห็นอะไร ภายใต้ `LogOff` ยังได้:

- บรรทัด log บน stdout ที่ติด `job` / `run_id` / `attempt` ให้
- **live tail** ระหว่างที่ run ยังทำงานอยู่
- **ราว 50 บรรทัดสุดท้ายที่ติดไปกับ `JobRun.Error`** เมื่อ run fail

```go
core.NewJobRunner(app, reg,
    core.WithLogPolicy(core.LogOff),                       // default
    core.WithLogLimits(core.LogLimits{MaxLines: 1000, MinLevel: "info"}),
)

core.JobDef{Name: "sync",       Logs: core.LogPolicyPtr(core.LogOnFailure)}
core.JobDef{Name: "settlement", Logs: core.LogPolicyPtr(core.LogAlways)}
```

| นโยบาย | ค่าใช้จ่าย | ใช้เมื่อ |
|---|---|---|
| `LogOff` | ไม่มี | เป็น default |
| `LogOnFailure` | เฉพาะ run ที่ fail | **เริ่มจากตัวนี้** — run ที่สำเร็จไม่เสียอะไรเลย |
| `LogAlways` | ทุกบรรทัด | job สำคัญที่ไม่ได้รันบ่อย |

`LogLimits` คือเพดานต่อหนึ่ง run: `MaxLines` (1000), `MaxBytes` (256 KB),
`MinLevel` (`debug` = ทุกบรรทัด) และ `TailLines` (50) ซึ่งคือจำนวนบรรทัดท้ายที่ติดไปกับ
`JobRun.Error` ตอน fail แม้จะปิด log ไว้

ขอ log เพิ่มเฉพาะ run เดียวก็ได้ — escape hatch ของ operator:

```go
runner.Trigger(ctx, "sync", nil, core.TriggerOptions{
    CaptureLogs: core.LogPolicyPtr(core.LogAlways),
})
```

อ่าน log กลับมา:

```go
entries, _ := runner.Logs(ctx, runID, afterSeq, 200)   // persisted, paged by seq
lines, stop := runner.TailLogs(runID)                  // live, no storage needed
defer stop()
```

`Seq` เรียงบรรทัดของ run และเป็น cursor ในตัว — retry ไม่ทับของเดิมเพราะแต่ละ attempt
จองช่วง seq ของตัวเอง `TailLogs` อ่านจากหน่วยความจำของโปรเซสที่รัน run นั้นอยู่ **จึงใช้
ได้เฉพาะ run ที่กำลังรันบน replica เดียวกับที่รับ request** — หน้า admin ที่มีหลาย replica
ควร fallback ไปอ่าน `Logs` เมื่อ tail ว่าง

## Retention

```go
core.JobDef{RetainRuns: 365 * 24 * time.Hour, RetainLogs: 30 * 24 * time.Hour}
```

เก็บ log ให้สั้นกว่า run: สถิติคุ้มที่จะเก็บ ส่วนรายละเอียดจุกจิกไม่คุ้ม
ลงทะเบียนการ purge ไว้ตามเวลา:

```go
sc.Add(core.JobDef{Name: "core.job.purge", Schedule: core.CronIn(bangkok, "0 3 * * *")},
    func(c core.ICronjobContext) error {
        _, err := runner.Purge(c)
        return err
    })
```

ไม่ตั้ง purge ไว้ = ตาราง `job_runs` กับ `job_run_logs` โตไปเรื่อยๆ เงียบๆ จนวันที่
query หน้า admin ช้าจนใช้ไม่ได้ ตั้งไว้ตั้งแต่วันแรกถูกกว่าตามล้างทีหลัง

## Admin API

runner เปิดทุกอย่างที่ UI ของ operator ต้องใช้ไว้ให้แล้ว ชั้น HTTP จึงอยู่ใน service ของเรา
ซึ่งเป็นที่ที่ authentication อยู่ ตัวอย่างเต็มอยู่ใน
[`examples/jobs/08_http_admin.go`](../examples/jobs/08_http_admin.go): แสดงรายการ job
(พร้อม schema ของ parameter), สั่งรัน, pause/resume, แสดงรายการ run, อ่านหรือ stream log,
ยกเลิก และ replay

โครงที่ mapping ตรงไปตรงมา:

| endpoint | เรียก |
|---|---|
| `GET /jobs` | `runner.Registry().Info()` |
| `GET /jobs/:name/params` | `runner.Registry().Params(name)` |
| `POST /jobs/:name/run` | `runner.Trigger(...)` |
| `POST /jobs/:name/pause` · `/resume` | `runner.Pause(name)` · `Resume(name)` |
| `GET /runs` | `runner.Runs(ctx, filter)` |
| `GET /runs/:id` | `runner.Run(ctx, id)` |
| `GET /runs/:id/logs` | `runner.Logs(...)` / `runner.TailLogs(...)` |
| `POST /runs/:id/cancel` | `runner.Cancel(...)` |
| `POST /runs/:id/replay` | `runner.Replay(...)` |

> **endpoint พวกนี้รัน job ของธุรกิจได้ทุกตัว** ต้องอยู่หลัง authentication ที่ใช้งานจริง —
> ห้ามเปิดไว้บน path สาธารณะเด็ดขาด

การ trigger job จากหน้า admin คือการรันโค้ดฝั่ง server ตามชื่อที่ผู้ใช้ส่งมา — ปฏิบัติกับ
มันเหมือน endpoint ที่อันตรายที่สุดใน service ดู [Security](./security.md#_9-jobs-admin-api)
