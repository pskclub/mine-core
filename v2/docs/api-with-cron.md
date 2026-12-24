# รัน API กับ Cron Jobs ด้วยกัน

service ตัวเดียวรับ HTTP **และ** รันงานตาม schedule ใน process เดียวกันได้ ทั้งสองฝั่งใช้
`App` ร่วมกัน (มี connection pool ชุดเดียว) และการ shutdown ทำประสานกัน request กับ job
ที่ค้างอยู่จึงจบได้เรียบร้อย

<a id="full-example"></a>

## ตัวอย่างเต็ม

::: code-group

```go [cmd/main.go]
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/labstack/echo/v5"

	core "github.com/pskclub/mine-core/v2"
)

func main() {
	env, err := core.NewEnv()
	if err != nil {
		panic(err)
	}

	// shared resources (one pool set for both HTTP handlers and jobs)
	db, err := core.NewDatabase(env)
	if err != nil {
		panic(err)
	}
	redis, err := core.NewCache(env)
	if err != nil {
		panic(err)
	}
	app, err := core.NewApp(env,
		core.WithSQL("default", db),
		core.WithCache("default", redis),
	)
	if err != nil {
		panic(err)
	}

	// --- HTTP ---
	e := core.NewHTTPServer(app, nil)
	e.GET("/health", func(c core.IHTTPContext) error { return c.JSON(200, "ok") })
	// ... more routes ...

	// --- Cron ---
	bangkok, tzErr := time.LoadLocation("Asia/Bangkok")
	if tzErr != nil {
		panic(tzErr)
	}
	// without this "0 2 * * *" is 02:00 of the container, which is usually UTC
	sc, err := core.NewScheduler(app, core.WithSchedulerLocation(bangkok))
	if err != nil {
		panic(err)
	}
	_ = sc.AddByCron("nightly-report", "0 2 * * *", NightlyReport)
	_ = sc.AddByDuration("heartbeat", 30*time.Second, Heartbeat)

	run(app, e, sc)
}

// run starts the scheduler and HTTP server, then blocks until SIGINT/SIGTERM and
// shuts everything down gracefully (drain HTTP → stop jobs → close pools).
func run(app *core.App, e *core.Server, sc *core.Scheduler) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sc.Start() // non-blocking

	addr := app.Config().Host
	if addr == "" {
		addr = ":8080"
	}

	// e.Serve, not the embedded echo Start: Shutdown below only knows about a
	// server this method started, so e.Start(addr) would leave e.Shutdown a
	// silent no-op and nothing would ever drain.
	go func() {
		cfg := echo.StartConfig{Address: addr, HideBanner: true, HidePort: true}
		if err := e.Serve(context.Background(), cfg); err != nil && !errors.Is(err, http.ErrServerClosed) {
			app.Log().Error("http server stopped", "err", err)
			stop() // trigger shutdown if the server dies
		}
	}()
	app.Log().Info("service started", "addr", addr)

	<-ctx.Done() // wait for a signal
	app.Log().Info("shutting down…")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	_ = e.Shutdown(shutdownCtx)   // 1. stop accepting requests, drain in-flight
	_ = sc.Stop()                 // 2. stop the scheduler (waits for running jobs)
	_ = app.Shutdown(shutdownCtx) // 3. close pools last
}
```

```go [jobs/nightly_report.go]
// job เป็น core.JobFunc ธรรมดาที่ได้ context เต็ม (ดู scheduler.md)
func NightlyReport(c core.ICronjobContext) error {
	users, err := repository.New[User](c).Where("active = ?", true).FindAll()
	if err != nil {
		return err
	}
	// c.DB(), c.Cache(), c.MQ(), core.Requester(c) — same capabilities as HTTP handlers
	return nil
}
```

:::

<a id="why-one-app"></a>

## ทำไมใช้ `App` ตัวเดียว

- **pool ชุดเดียว** HTTP handler กับ job ใช้ pool ของ DB/cache/MQ *ชุดเดียวกัน* —
  connection ไม่เพิ่มเป็นสองเท่า และ lifecycle ไม่มีเรื่องให้แปลกใจ
- **shutdown ถูกต้อง** pool ปิดครั้งเดียว (`app.Shutdown`) หลังจากทั้ง HTTP server
  และ scheduler หยุดแล้ว
- **context แยกกัน** แต่ละ request รันใน `ModeHTTP` ส่วน job แต่ละ run ได้ context ใหม่
  ใน `ModeCron` ไม่มีทางใช้ state ของ request ร่วมกัน

<a id="shutdown-order-matters"></a>

## ลำดับการ shutdown มีผล

1. `e.Shutdown(ctx)` — หยุดรับ request ใหม่ ปล่อยให้ตัวที่ค้างอยู่ทำจนจบ
2. `sc.Stop()` — หยุดตั้งเวลา job ที่กำลังรันอยู่ทำต่อจนเสร็จได้
3. `app.Shutdown(ctx)` — ปิด pool ของ DB/cache/MQ เป็นอย่าง **สุดท้าย** เมื่อไม่มีอะไรใช้แล้ว

timeout 15 วินาทีเป็นเพดานของการ drain ทั้งหมด ปรับให้เข้ากับ request/job
ที่คาดว่านานที่สุดของ service

<a id="alternative-separate-api-and-worker-processes"></a>

## อีกทางเลือก: แยก process ของ API กับ worker

ถ้าต้อง scale แยกกัน (API หลาย replica, worker ไม่กี่ตัว) ให้รัน **binary เดียวกัน**
ในสองโหมด แล้ว deploy แยกกัน:

```go
func main() {
	app := bootstrap() // NewEnv + NewDatabase + NewApp ...

	switch os.Getenv("APP_ROLE") {
	case "worker":
		runWorker(app) // scheduler only, blocks until signal
	default:
		runAPI(app)    // HTTP only
	}
}
```

- `APP_ROLE=worker` → รันแค่ scheduler (ไม่เปิด port HTTP)
- default / `APP_ROLE=api` → รันแค่ HTTP
- codebase และการประกอบ `App` เหมือนเดิม เลือกเอาตาม deployment

service เล็กใช้แบบรวม process (ตัวอย่างแรก) ถ้าต้อง scale หรือแยกสองฝั่งออกจากกัน
ให้แบ่งเป็น role ของ API กับ worker

## Notes

- `core.StartHTTPServer(e, env)` เป็นตัว start สำหรับ **HTTP อย่างเดียว**: มัน drain เมื่อได้
  SIGINT/SIGTERM แล้วปิด pool เอง service แบบรวมต้องใช้ `run()` ข้างบนแทน
  เพราะ scheduler ต้องหยุด *ระหว่าง* สองขั้นนั้น
- job ที่ panic ไม่มีวันทำให้ scheduler ล้ม — จะกลายเป็น error ที่ถูก log ไว้
  (ดู [scheduler.md](./scheduler.md)) ส่วน HTTP handler ที่ panic จะกลายเป็น 500
- ถ้าอยากให้มีแค่ instance เดียวใน cluster ที่รัน job ให้ครอบงานด้วย
  `core.WithLock(c.Cache(), "job:nightly", time.Minute, ...)` — lock มีวันหมดอายุ
  instance ที่ crash กลาง job จึงไม่ขวาง tick ถัดไป
  (ดู [Locks](./cache-locks.md)) ส่วน job ที่ผ่าน runner ได้เรื่องนี้จาก definition ของมันแทน:
  ใช้ `MaxConcurrent: 1` คู่กับ runner ที่สร้างด้วย
  `core.WithJobLimiter(lim)` โดย `lim` มาจาก `core.NewRedisLimiter(app)`
  ซึ่งนับ slot ใน redis ไม่ใช่นับแยกในแต่ละ process (ดู
  [จำกัดจำนวนที่รันพร้อมกันทั้ง cluster](./jobs-running.md#cluster-wide-limits))

<a id="see-also"></a>

## อ่านต่อ

- [Lifecycle & roles](./lifecycle.md) — bootstrap, การแยก `api`/`worker`/`all`
  และลำดับการ shutdown แบบเต็ม
- [Deployment](./deployment.md) — จำนวน replica ต่อ role, probe, grace period
