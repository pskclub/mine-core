# Context transactions: อ้างอิงและปัญหาที่เจอบ่อย

ต่อจาก [Context transactions](./database-context-transactions.md) เจอ error หรืออาการแปลกๆ เริ่มที่
[ปัญหาที่เจอบ่อย](#ปัญหาที่เจอบ่อย) ส่วน signature ของทุก function อยู่ที่ [API reference](#api-reference)

## connection และ pool

transaction ถือ **connection เดียวตลอดอายุ** ตั้งแต่ `BEGIN` จนถึง commit หรือ rollback

- ทำ transaction ให้สั้น งานช้า (hash, HTTP call, parse ไฟล์) ทำ**ก่อน** `DBTransaction`
  และ side effect ทำหลัง ด้วย `AfterDBCommit`
- ห้ามรออะไรที่ต้องใช้ connection ใน transaction เช่นใช้ `OutsideDBTransaction` กับแถวที่ตัวเอง lock
  ไว้ หรือ query ของ goroutine อื่น ถ้ามี transaction ทำแบบนี้พร้อมกันเท่ากับ `MaxOpenConns`
  pool จะหมดและทุกตัวรอกันไม่จบ
- ห้ามส่ง `ctx` ของ closure ไปให้ goroutine อื่นที่อาจทำงานเกินอายุ transaction — ถ้าทำเกิน
  query จะล้มด้วย `transaction context used after the transaction ended`
  (และ mine-core ไม่ตรวจว่า `DB()` ถูกเรียกจาก goroutine ไหน — ความรับผิดชอบนี้อยู่ที่ผู้เขียน)

## ขอบเขต: connection และ App

transaction ครอบเฉพาะ connection **`default`**:

- ใน closure `ctx.DB()` และ `ctx.DBS("default")` คือ transaction
- `ctx.DBS("reporting")` (ชื่ออื่น) เป็น connection ปกติ **อยู่นอก transaction** เสมอ
  แต่ละฐานข้อมูลต้องมี transaction ของตัวเอง และสองตัว commit พร้อมกันแบบ atomic ไม่ได้
  ถ้าเรื่องนี้สำคัญ ให้ใช้ outbox
- Mongo ไม่อยู่ใน transaction นี้
- transaction ผูกกับ **App** ที่เปิดมัน: context ที่ mint จาก App อื่น (หรือ frame ซ้อนของสอง App)
  ไม่ใช้ transaction ร่วมกัน

## JobRunner ใน transaction

`JobRunner` รู้จัก transaction ของ ctx ที่ส่งเข้ามา:

| ใน `DBTransaction` | ผล |
|---|---|
| `Trigger` / `Replay` | แถว run ถูกเขียนใน transaction เฉพาะเมื่อ store คือ SQL jobstore บน connection `default` ถ้า queue แยกจาก store จะ**รอ commit** ก่อน `Enqueue` (ผ่าน `AfterDBCommit`) ถ้า rollback job ไม่ถูกรันเลย และแถว run ที่ store เก็บไว้นอก transaction จะถูกปิดเป็น `canceled` (ดูด้านล่าง) |
| `TriggerAndWait` | คืน `JOB_WAIT_IN_TRANSACTION` ทันที เพราะแถว run มองเห็นได้หลัง commit เท่านั้น การรอใน closure จะค้างจนหมดเวลา |
| `Trigger` นอก transaction | enqueue ทันที เหมือนเดิม |

```go
core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
	if err := store.Order(ctx).Create(&order); err != nil {
		return ctx.NewError(err, err)
	}
	// job เห็นได้และรันได้หลัง commit เท่านั้น rollback = ไม่มี job
	_, err := s.runner.Trigger(ctx, "order.fulfil", FulfilParams{OrderID: order.ID})
	return err
})
```

- **SQL jobstore บน connection `default` เข้าร่วม transaction** (transactional enqueue) — แถว run
  commit พร้อมข้อมูลของเรา เป็นรูปแบบที่แนะนำ
- **store ที่ไม่อยู่ใน transaction** (memory store, SQL store บน connection อื่น): แถว run commit
  ไปทันทีที่ `Trigger` ถ้า transaction rollback (รวมถึง panic และ savepoint ที่ rollback) runner จะ
  ปิดแถวนั้นเป็น `canceled` พร้อม `cancel_reason` หลัง transaction จบ (log `Warn`) แถวจึงไม่ค้างเป็น
  `queued` และ `Trigger` ครั้งต่อไปที่ใช้ `IdemKey` เดียวกันจะสร้าง run ใหม่ แต่แถว `canceled` ยังอยู่ใน
  ประวัติ และถ้า process ตายระหว่าง rollback กับการปิดแถว แถวจะค้าง `queued` — SQL store บน connection
  `default` ยังเป็นรูปแบบที่แนะนำ
- `Trigger` บน ctx ที่ transaction จบไปแล้ว: ถ้า store อยู่นอก transaction จะคืนสำเร็จแต่ enqueue
  ถูกทิ้ง (log `Error`) และแถว run ถูกปิดเป็น `canceled` ทันที ส่วน SQL store บน connection
  `default` คืน error เพราะ insert ผ่าน transaction ที่จบไปแล้ว

ดู [Jobs](./jobs.md) และ [Jobs: store](./jobs-store.md)

## logging

ใน closure `ctx.Log()` เติม `tx_id` ให้ทุกบรรทัด ที่ `LOG_LEVEL=debug` mine-core จะ log
`db tx begin`, `db tx commit` (พร้อมเวลาที่ใช้) และ `db tx rollback` (พร้อม error code)
rollback ที่เกิดจาก business error ที่คืนมา log ที่ระดับ debug ไม่ใช่ warn เพราะการปฏิเสธผู้เรียกเป็น
หน้าที่ของ service และ service log เองอยู่แล้ว ส่วน rollback-only ที่ถูกกลืนจะ log `Warn`

## testing

```go
func TestReset_revokesTokensAtomically(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithoutDefaultTransaction())
	// ...
	err := svc.ResetUserPassword(payload)
	require.NoError(t, err)

	// สำเร็จ: ทุกแถวอยู่
	// ล้ม (บังคับให้ service ขั้นสุดท้ายคืน error): ไม่มีแถวไหนเหลือ รวมถึงตารางของ module อื่น
}
```

- ใช้ `coretest.WithoutDefaultTransaction()` เพื่อไม่ให้ transaction ต่อคำสั่งของ GORM บังกรณีที่ลืมเปิด transaction
- เช็ก**ทั้งสองทาง** เมื่อสำเร็จ ทุกการเขียนต้องอยู่ เมื่อบังคับให้ล้ม ต้อง**ไม่มี**อะไรเหลือ
  รวมถึงแถวในตารางของ module อื่น — บังคับให้ล้มโดยให้ dependency (เช่น fake ของ module อื่น) คืน error
- `AfterDBCommit`: เช็กว่ารันหลัง commit และ**ไม่**รันหลัง rollback (callback รับ ctx ที่
  `core.InDBTransaction(ctx) == false`)
- test เรื่อง lock, savepoint จริง และ `OutsideDBTransaction` ต้องรันบน postgres:
  `TEST_DATABASE_URL=… make test-integration`

> **sqlite `:memory:` กับ `OutsideDBTransaction`** — `coretest` ใช้ sqlite `:memory:` เป็นค่าเริ่มต้น
> ซึ่งแต่ละ connection เป็นฐานข้อมูลของตัวเอง `OutsideDBTransaction` ระหว่าง transaction ยืม
> connection ใหม่ จึงเจอ**ฐานข้อมูลว่าง** (ไม่มีตารางด้วยซ้ำ) test ส่วนนั้นต้องใช้ postgres
> ผ่าน `TEST_DATABASE_URL` และ sqlite ยังกลืน error ของ savepoint ใน GORM จึงไม่ควรใช้พิสูจน์ savepoint

## การย้ายจาก repo.Transaction

### เทียบให้เห็น: reset password

งานเดียวกันเขียนสองแบบ: ใช้ code reset, ตั้ง password ใหม่ผ่าน module customer, ลบ token ทั้งหมด
แล้วแจ้งผู้ใช้หลัง commit

**แบบเดิม: `repo.Transaction`**

```go
var customerID string

txErr := store.OTPRequest(s.ctx).Transaction(func(tx *gorm.DB) error { // เปิดจาก repository ตัวไหนก็ได้ ไม่เกี่ยวกับตาราง
	otps := repository.NewWithDB[models.OTPRequest](s.ctx, tx)            // ต้องผูก repository ทุกตัวกับ tx เอง
	tokens := repository.NewWithDB[models.AccessToken](s.ctx, tx)

	spent := otps.DB().Where("id = ?", row.ID).Where("expires_at > ?", now).
		UpdateColumns(map[string]any{"expires_at": now, "consumed_at": now})
	if spent.Error != nil {
		return spent.Error
	}
	if spent.RowsAffected == 0 {
		return emsgs.OTPInvalid // IError ผ่านออกไปตัวเดิม
	}

	customer, err := s.deps.Customers(s.ctx).SetPasswordTx(tx, phone, hash) // module อื่นต้องมี method คู่ที่รับ tx
	if err != nil {
		return err
	}
	customerID = customer.ID

	return tokens.Where("subject_id = ?", customer.ID).Delete()
})
if txErr != nil {
	return txErr
}

s.notifyPasswordChanged(customerID) // ทำหลัง closure: ต้องจำเองว่า commit แล้ว และโค้ดที่อยู่ลึกลงไปทำแบบนี้ไม่ได้
return nil
```

**แบบใหม่: `core.DBTransaction`**

```go
return core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError { // ไม่ต้องใช้ repository ในการเปิด
	spent, err := store.SpendOTP(ctx, row.ID, now)                     // store ตัวเดิม สร้างจาก ctx ของ closure
	if err != nil {
		return ctx.NewError(err, err)
	}
	if !spent {
		return emsgs.OTPInvalid // คืน business error ตรงๆ
	}

	customer, ierr := s.deps.Customers(ctx).SetPassword(phone, hash) // method ตัวเดิม เข้า transaction เองเพราะอ่าน ctx.DB()
	if ierr != nil {
		return ierr
	}

	if err := store.AccessToken(ctx).Where("subject_id = ?", customer.ID).Delete(); err != nil {
		return ctx.NewError(err, err)
	}

	core.AfterDBCommit(ctx, func(ctx core.IContext) { // รันเฉพาะเมื่อ commit สำเร็จ
		s.notifyPasswordChanged(ctx, customer.ID)
	})
	return nil
})
```

สิ่งที่เปลี่ยน:

- **การเปิด**: เป็น function ของ package แทน method ของ repository ตัวไหนก็ได้ที่อยู่ใกล้มือ
- **การผูก**: ใช้ store ตามปกติ ไม่มี `NewWithDB`
- **module อื่น**: `SetPassword` ตัวเดิมเข้า transaction เอง ไม่ต้องมี `SetPasswordTx`
- **หลัง commit**: ลงทะเบียนไว้ข้างในตรงที่มีข้อมูล และรันเฉพาะเมื่อสำเร็จ

| เดิม | ใหม่ |
|---|---|
| `repo.Transaction(func(tx *gorm.DB) error {` | `core.DBTransaction(ctx, func(ctx core.IContext) core.IError {` |
| `repository.NewWithDB[models.X](ctx, tx)` | `store.X(ctx)` |
| `s.deps.Y(ctx).DoTx(tx, …)` | `s.deps.Y(ctx).Do(…)` |
| `txContext{IContext: ctx, tx: tx}` ที่เขียนเอง | ลบทิ้ง |
| push หรือ publish หลัง closure ที่ต้องเช็กว่า commit หรือยัง | `core.AfterDBCommit(ctx, …)` |

### อยู่ร่วมกับของเดิม

`repo.Transaction` **ไม่ถูก deprecate** และยังทำงานเหมือนเดิมทุกอย่าง `repository.NewWithDB(ctx, tx)`
ก็เช่นกัน ทั้งสองแบบอยู่ร่วมกันได้:

- `repo.Transaction` ที่เรียกจากใน `DBTransaction` (repository สร้างจาก ctx ของ closure) เป็น
  **savepoint ของ GORM** commit และ rollback พร้อมตัวนอก
- `DBTransaction` ที่เรียกข้างใน `repo.Transaction` **ไม่เข้าร่วม** — closure ของ `repo.Transaction`
  ได้ `*gorm.DB` ไม่ใช่ ctx มันจึงเปิด transaction ใหม่เหมือนที่ `ctx.DB()` จุดนั้นเป็นอยู่วันนี้

### service ที่เรียก `ctx.DB().Begin()` เอง

ใน `DBTransaction` `ctx.DB()` เป็น transaction อยู่แล้ว และ handle ถูก guard ไว้:

- `Begin()` คืน GORM `ErrInvalidTransaction` (ซ้อนไม่ได้)
- `Commit()` / `Rollback()` บน `ctx.DB()` คืน error
  `core: Commit/Rollback on a DBTransaction handle; return from fn instead`
  และ**ไม่จบ transaction ของผู้เรียก**

handle ที่ `Begin()` คืนมามี `ErrInvalidTransaction` ติดอยู่แล้ว ทุกคำสั่งที่เขียนผ่านมันจึง**ถูกข้าม
ไม่ได้ลงฐานข้อมูล** (คืน `invalid transaction`) และ `tx.Commit().Error` คืน
`invalid transaction; core: ...` — service เก่าแบบทั่วไป (`return tx.Commit().Error`) จึงล้มทันที
ส่วน service ที่ไม่เช็ก error จะ**ทำข้อมูลที่เขียนผ่าน `tx` หายเงียบๆ** ทั้งสองกรณีต้องเปลี่ยน service
นั้นไปใช้ `core.DBTransaction` ซึ่งเข้าร่วม transaction ตัวนอกเอง และ**ห้ามเรียก `Commit()` /
`Rollback()` ข้างใน `fn`** ให้ return จาก `fn` แทน (คืน `nil` = commit, คืน error = rollback):

```go
// เดิม: ล้ม หรือทำข้อมูลหาย เมื่อถูกเรียกจากใน DBTransaction
tx := ctx.DB().Begin()
defer tx.Rollback()
// ... เขียนผ่าน tx ...
return tx.Commit().Error

// ใหม่: ใช้ได้ทั้งในและนอก transaction
return core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
	// ... เขียนผ่าน ctx.DB() / store ...
	return nil
})
```

ใช้ `repository.NewWithDB(ctx, tx)` ต่อได้เมื่ออยากให้ transaction เห็นชัดใน signature หรือเมื่อ
ต้องเปิดและปิดเองจริงๆ

## ปัญหาที่เจอบ่อย

| อาการ | สาเหตุ | วิธีแก้ |
|---|---|---|
| มีข้อมูลค้างอยู่ทั้งที่ transaction rollback ไปแล้ว | เขียนผ่าน `ctx` ตัวนอก (`s.ctx`) หรือผ่าน service ที่สร้างจากตัวนอก หรือ `WithContext(context.Background())` | ใช้ `ctx` ของ closure และสร้าง service ใหม่ด้วยมัน |
| `current transaction is aborted, commands ignored until end of transaction block` | มีคำสั่งล้ม แล้วโค้ดจับ error ไว้แต่ทำงานต่อ (postgres) | คืน error ออกไป หรือรันขั้นนั้นใน `DBSavepoint` แล้วจัดการ error เอง |
| ข้างในล้มแล้วกลืน error ไว้ แต่ `DBTransaction` ยังคืน error | rollback-only: การเรียกซ้อนแบบเข้าร่วมที่ล้มทำให้ทั้งก้อน rollback | ใช้ `DBSavepoint` ถ้าอยากไปต่อ หรือคืน error ออกไป |
| ได้ error code `DATABASE_ERROR` แทน code ของเรา | คืน `error` ดิบ ไม่ใช่ `IError` | คืน error จาก `emsgs` / `errmsgs` หรือ `ctx.NewError(err, err)` |
| push หรืออีเมลถูกส่งไปทั้งที่งานนั้น rollback | รันอยู่ใน closure | ย้ายไปไว้ใน `AfterDBCommit` |
| `AfterDBCommit` ไม่รัน | transaction rollback, อยู่ใน savepoint ที่ rollback, หรือลงทะเบียนบน ctx ที่ transaction จบแล้ว (ดู log `Error`) | ลงทะเบียนบน ctx ของ closure ที่ยังเปิดอยู่ |
| request ค้างแล้ว timeout พร้อมกันหมด | transaction รอ pool เช่นใช้ `OutsideDBTransaction` กับแถวที่ lock ไว้ หรือมีงานช้าข้างใน | ทำ transaction ให้สั้น และห้ามรอ pool ใน transaction |
| error `lock timeout` ตอนโหลดสูง | ลำดับการ lock สลับกัน หรือ transaction ยาวถือแถวที่มีคนใช้เยอะ | แก้ลำดับ และทำ transaction ให้สั้น |
| `transaction context used after the transaction ended` | `ctx` ของ closure หลุดออกไป (ถูกเก็บไว้ หรือถูกใช้ใน goroutine) | เก็บค่าที่ต้องใช้ ไม่เก็บ `ctx` |
| error `invalid transaction` (`ErrInvalidTransaction`) หรือ `Commit/Rollback on a DBTransaction handle` หรือข้อมูลบางส่วนหายทั้งที่ commit สำเร็จ | service ที่เรียก `ctx.DB().Begin()` / `Commit()` / `Rollback()` เอง ถูกเรียกจากใน `DBTransaction` — ทุกคำสั่งที่เขียนผ่าน handle ที่ `Begin()` คืนมาถูกข้าม และ `Commit()` คืน error | เปลี่ยนเป็น `core.DBTransaction` และ return จาก `fn` แทนการเรียก `Commit()` / `Rollback()` |
| `JOB_WAIT_IN_TRANSACTION` | `TriggerAndWait` ใน `DBTransaction` | `Trigger` แล้วรอหลัง commit |
| มี run สถานะ `canceled` ที่ไม่มีใครกดยกเลิก (`cancel_reason` พูดถึง transaction) | `Trigger` ใน transaction ที่ rollback และ store ไม่อยู่ใน transaction (memory / connection อื่น) จึงเก็บแถวไว้ | เป็นพฤติกรรมที่ตั้งใจ ถ้าไม่อยากเห็นแถวเหล่านี้ ให้ใช้ SQL jobstore บน connection `default` |
| type assertion `ctx.(core.IHTTPContext)` ใน closure ล้ม | closure ได้ `core.IContext` | ดึงสิ่งที่ต้องใช้จาก ctx ตัวนอกก่อน |

## API reference

| Function | ใช้ทำอะไร |
|---|---|
| `core.DBTransaction(ctx, fn, opts...) IError` | รัน `fn` ใน transaction ใหม่ หรือเข้าร่วมตัวเดิมถ้า `ctx` อยู่ใน transaction แล้ว |
| `core.DBSavepoint(ctx, fn) IError` | รัน `fn` ใน savepoint (ล้มแล้วตัวนอกไปต่อได้) นอก transaction = เปิดใหม่ |
| `core.AfterDBCommit(ctx, fn func(ctx IContext))` | รัน `fn` หลัง transaction นอกสุด commit หรือรันทันทีถ้าไม่ได้อยู่ใน transaction |
| `core.OutsideDBTransaction(ctx) IContext` | context นอก transaction สำหรับการเขียนที่ต้องอยู่แม้ rollback และ `REQUIRES_NEW` |
| `core.InDBTransaction(ctx) bool` | `ctx` อยู่ใน transaction ที่ยังเปิดอยู่หรือไม่ |
| `core.WithDBTxOptions(sql.TxOptions)` | isolation level และ read-only (เฉพาะตัวนอกสุด) |
