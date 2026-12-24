# Context transactions

`core.DBTransaction` รัน function ใน database transaction โดยส่ง **context** เข้าไปให้
ไม่ใช่ `*gorm.DB` ทุกอย่างที่อ่าน `ctx.DB()` จาก context นั้นจะเข้าร่วม transaction เอง
ทั้ง store, repository, service อื่น และ dependency ของ module อื่น โดยไม่ต้องมี
parameter `tx` และไม่ต้องใช้ `NewWithDB`

```go
err := core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
	if _, err := s.deps.Customers(ctx).SetPassword(phone, hash); err != nil {
		return err
	}
	return store.AccessToken(ctx).Where("subject_id = ?", id).Delete()
})
```

การเขียนทั้งสองอย่าง commit พร้อมกันหรือไม่ commit เลย `SetPassword` เป็นของอีก module
และไม่รู้เรื่อง transaction เลย แต่เข้าร่วมได้เพราะมันอ่าน `ctx.DB()`

หน้านี้ต่อจาก [Transactions](./database-transactions.md) ซึ่งอธิบาย `repo.Transaction`
(ส่ง `tx *gorm.DB` ลงไป) สองแบบอยู่ร่วมกันได้ — ดู[การย้ายจาก `repo.Transaction`](./database-context-transactions-reference.md#การย้ายจาก-repo-transaction)

หน้านี้คือส่วนที่ใช้ทุกวัน เรื่องอื่นอยู่ในอีกสองหน้า

**[การซ้อนและ lock](./database-context-transactions-nesting.md)**

- [การเรียกซ้อน: เข้าร่วม และ rollback-only](./database-context-transactions-nesting.md#การเรียกซ้อน-เข้าร่วม-และ-rollback-only) {#การเรียกซ้อน-เข้าร่วม-และ-rollback-only}
- [ขั้นที่ยอมให้ล้มได้: DBSavepoint](./database-context-transactions-nesting.md#ขั้นที่ยอมให้ล้มได้-dbsavepoint) {#ขั้นที่ยอมให้ล้มได้-dbsavepoint}
- [การเขียนที่ต้องอยู่แม้ rollback: OutsideDBTransaction](./database-context-transactions-nesting.md#การเขียนที่ต้องอยู่แม้-rollback-outsidedbtransaction) {#การเขียนที่ต้องอยู่แม้-rollback-outsidedbtransaction}
- [isolation และสิ่งที่ทำเองแทน option](./database-context-transactions-nesting.md#isolation-options) {#isolation-options}
- [lock](./database-context-transactions-nesting.md#lock) {#lock}

**[อ้างอิงและปัญหาที่เจอบ่อย](./database-context-transactions-reference.md)**

- [connection และ pool](./database-context-transactions-reference.md#connection-และ-pool) {#connection-และ-pool}
- [ขอบเขต: connection และ App](./database-context-transactions-reference.md#ขอบเขต-connection-และ-app) {#ขอบเขต-connection-และ-app}
- [JobRunner ใน transaction](./database-context-transactions-reference.md#jobrunner-ใน-transaction) {#jobrunner-ใน-transaction}
- [logging](./database-context-transactions-reference.md#logging) {#logging}
- [testing](./database-context-transactions-reference.md#testing) {#testing}
- [การย้ายจาก `repo.Transaction`](./database-context-transactions-reference.md#การย้ายจาก-repo-transaction) {#การย้ายจาก-repo-transaction}
- [ปัญหาที่เจอบ่อย](./database-context-transactions-reference.md#ปัญหาที่เจอบ่อย) {#ปัญหาที่เจอบ่อย}
- [API reference](./database-context-transactions-reference.md#api-reference) {#api-reference}

## ใช้เมื่อไร

ใช้ transaction เมื่อการเขียนหลายอย่างต้อง**สำเร็จหรือล้มไปด้วยกัน** เช่น ตั้ง password ใหม่
พร้อมลบ session เก่า หรือย้ายเงินระหว่างสองแถว

ไม่ต้องใช้เมื่อ:

- **มีคำสั่งเดียว** GORM ครอบการเขียนแต่ละคำสั่งด้วย transaction ของมันเองอยู่แล้ว
- **ขั้นตอนไม่ขึ้นต่อกัน** ถ้าขั้นหลังล้มแล้วขั้นแรกไม่ได้กลายเป็นข้อมูลผิด ให้รันทีละขั้นไป
  transaction มีแต่จะเพิ่มเวลาถือ lock และทางที่จะล้ม ตัวอย่าง: สร้างบัญชีแล้ว sign in
  ถ้า sign in ล้ม ผู้ใช้ก็ sign in ใหม่ได้
- **อยากกัน race** transaction ไม่ได้ทำให้ "อ่าน เช็ก แล้วเขียน" ปลอดภัย ให้ใช้ constraint,
  atomic `UPDATE … WHERE` หรือ lock ([lock](./database-context-transactions-nesting.md#lock))

## การเปิด transaction

```go
func DBTransaction(ctx IContext, fn func(ctx IContext) IError, opts ...DBTxOption) IError
```

```go
err := core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
	// ทุกอย่างที่อ่าน ctx.DB() จาก ctx ตรงนี้อยู่ใน transaction
	return nil
})
if err != nil {
	return err
}
```

การเรียกแต่ละครั้ง (เมื่อ `ctx` ยังไม่อยู่ใน transaction) ทำตามลำดับนี้:

1. ยืม connection จาก pool ของฐานข้อมูล `default` (`ctx.DB()`) แล้วสั่ง `BEGIN`
   — ถ้าไม่มี connection `default` คืน `DATABASE_ERROR`
2. เรียก `fn` ด้วย context ใหม่ที่ `DB()` และ `DBS("default")` คืน transaction ส่วนอย่างอื่น
   (`Log()`, `ENV()`, `GetUser()`, `NewError()`) มาจาก context ตัวนอก
3. ถ้า `fn` คืน `nil` ให้ commit ถ้าคืน error, panic หรือ context ถูกยกเลิกให้ rollback
4. คืน connection ให้ pool (ทันทีที่ commit หรือ rollback จบ)
5. รัน function ที่ลงทะเบียนไว้ด้วย `AfterDBCommit` เฉพาะเมื่อ commit สำเร็จ

ถ้า `ctx` อยู่ใน transaction อยู่แล้ว จะ**ไม่เปิด transaction ใหม่** แต่เข้าร่วมตัวเดิม
([การเรียกซ้อน](./database-context-transactions-nesting.md#การเรียกซ้อน-เข้าร่วม-และ-rollback-only))

`WithDBTxOptions` ตั้ง isolation level และ read-only ให้ `BeginTx` (ใช้ได้เฉพาะตัวนอกสุด):

```go
core.DBTransaction(ctx, fn, core.WithDBTxOptions(sql.TxOptions{
	Isolation: sql.LevelRepeatableRead,
	ReadOnly:  true,
}))
```

## กฎข้อเดียว: ใช้ ctx ของ closure

ข้างใน closure ให้ใช้ `ctx` ที่ closure ได้รับ ห้ามใช้ตัวนอก

```go
core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
	store.AccessToken(ctx).Create(row)    // อยู่ใน transaction
	store.AccessToken(s.ctx).Create(row)  // อยู่นอก: commit เอง แม้ transaction จะ rollback
	return nil
})
```

บรรทัดที่สองไม่มี error และไม่มี log บอก วิธีลดโอกาสพลาด:

- **ตั้งชื่อ parameter ว่า `ctx`** ให้บังตัวแปรตัวนอก แล้วทางเดียวที่จะใช้ตัวผิดคือพิมพ์ `s.ctx`
- **สร้าง service ใหม่จาก ctx ของ closure** service ที่เก็บ context ตัวนอกไว้ตอนสร้างจะอยู่นอก transaction:

  ```go
  core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
  	return NewAuthService(ctx, s.deps).revokeAll(customerID) // ใน transaction
  	// return s.revokeAll(customerID)                         // นอก: s ถือ s.ctx อยู่
  })
  ```

ข้อควรรู้เกี่ยวกับ `ctx` ของ closure:

- มันเป็น `core.IContext` ไม่ใช่ type ของผู้เรียก — `ctx.(core.IHTTPContext)` หรือ
  `ctx.(core.ICronjobContext)` ข้างใน closure **ใช้ไม่ได้** ให้ดึงสิ่งที่ต้องใช้จาก ctx ตัวนอกก่อนเรียก
- `SetData` / `SetUser` ข้างใน closure ไปลงที่ ctx ของผู้เรียก จึงเห็นหลัง closure จบ
  (ต่างจาก `WithContext` ที่ copy)
- `ctx.WithContext(context.Background())` ข้างใน closure **ออกนอก transaction**
  เพราะ transaction เก็บอยู่ใน context value ส่วน `WithContext(derived)` ที่สร้างจาก ctx
  ของ closure ยังอยู่ใน transaction
- เก็บ `ctx` ของ closure ไว้ใช้หลัง transaction จบ (ใน struct, channel, goroutine) — ทุก query
  ผ่านมันจะ**ล้มด้วย error** `core: transaction context used after the transaction ended`
  และ log `Error` หนึ่งครั้ง ไม่ panic และไม่ fallback ไปเขียนนอก transaction เงียบๆ
  `DBTransaction` / `DBSavepoint` บน ctx แบบนี้จะไม่รัน `fn` และคืน `DATABASE_ERROR`
- **อย่าใช้ `ctx` ของ closure จากหลาย goroutine พร้อมกัน** (เช่นกระจายงานด้วย `errgroup`)
  ทุก goroutine ใช้ `*sql.Tx` ตัวเดียวกันบน connection เดียว คำสั่งจึงไม่ได้รันขนานกัน และ driver
  บางตัวล้มเลย (pgx คืน `conn busy`) ให้ทำงานฐานข้อมูลใน transaction ทีละคำสั่งบน goroutine เดียว

## commit, ปฏิเสธ และ rollback

| `fn` ทำอะไร | ผล | `DBTransaction` คืนอะไร |
|---|---|---|
| คืน `nil` | commit | `nil` |
| คืน `IError` ที่เราสร้างเอง (เช่น `emsgs.OTPInvalid`, `errmsgs.NotFound`) | rollback | **error ตัวเดิม** code และ status ไม่เปลี่ยน |
| คืน DB error ที่ห่อด้วย `ctx.NewError(err, err)` | rollback | error ตัวนั้น |
| คืน `error` ดิบจาก GORM | rollback | ห่อเป็น `DATABASE_ERROR` (500) และส่งไป Sentry |
| panic | rollback แล้ว panic ต่อ | — |
| client ตัดการเชื่อมต่อระหว่างที่ repository กำลัง query แล้ว `fn` คืน error นั้น | rollback | `499 REQUEST_CANCELED` จาก repository |
| context ถูกยกเลิกตอนเปิดหรือตอน commit | rollback | `DATABASE_ERROR` |
| commit เองล้ม | — (ไม่มีอะไรถูกเขียน) | `DATABASE_ERROR` |

สรุป: `IError` ผ่านออกมาตรงๆ ส่วน error ดิบ (driver, commit, cancel) กลายเป็น `DATABASE_ERROR`

### การปฏิเสธผู้เรียก

จะปฏิเสธก็แค่ **คืน error** ไม่ต้องมี sentinel error หรือตัวแปรนอก closure error จะถึง client
ตามที่เขียนไว้:

```go
err := core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
	spent, err := store.SpendOTP(ctx, row.ID)
	if err != nil {
		return ctx.NewError(err, err)
	}
	if !spent {
		ctx.Log().Warn("password reset refused", "reason", "code_spent")
		return emsgs.OTPInvalid // rollback และ client ได้ OTP_INVALID
	}
	// ...
	return nil
})
```

> `repo.Transaction` ก็ส่ง `IError` ที่ closure คืนออกมาตัวเดิมเช่นกัน (ตั้งแต่ v2.3) ส่วนที่ต่างคือ
> `DBTransaction` ทำให้ขั้นที่อยู่ในโมดูลอื่นเข้าร่วมได้โดยไม่ต้องส่ง `tx` ลงไป

### เช็กกฎก่อนเปิด transaction

กฎที่ตอบได้โดยไม่ต้อง lock อะไร ให้เช็ก**ก่อน** `DBTransaction` เช่น code ผิด field ขาด
หรือ feature ถูกปิด ผู้เรียกที่ถูกปฏิเสธจะได้ไม่ต้องยืม connection หรือถือ lock

> ไม่มี "rollback โดยไม่มี error" ในตัว ถ้าเป็น dry run ที่ต้อง rollback แต่ถือว่าสำเร็จ ให้คืน
> `IError` ที่เตรียมไว้ (เช่น `errDryRun`) จาก `fn` แล้วเทียบ `err == errDryRun` นอก `DBTransaction`
> — `IError` ผ่านออกมาตัวเดิม

## side effect: AfterDBCommit

งานที่ rollback ไม่ได้ห้ามรันใน transaction ได้แก่ HTTP call, push notification, publish queue,
อีเมล และ upload S3 เพราะถ้า transaction rollback ทีหลัง side effect ก็เกิดไปแล้ว
ให้ลงทะเบียนงานพวกนี้ไว้รันหลัง commit:

```go
func AfterDBCommit(ctx IContext, fn func(ctx IContext))
```

```go
core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
	customer, err := s.deps.Customers(ctx).RegisterWithPassword(phone, first, last, hash)
	if err != nil {
		return err
	}
	token, err := s.issueToken(ctx, customer)
	if err != nil {
		return err
	}

	core.AfterDBCommit(ctx, func(ctx core.IContext) {
		// ctx ตรงนี้อยู่นอก transaction ใช้ได้เลย ไม่ต้องจับ s.ctx
		s.registerPushToken(ctx, customer.ID, token.ID, pushToken)
	})
	return nil
})
```

- function ที่ลงทะเบียนไว้รัน**เฉพาะหลัง transaction นอกสุด commit สำเร็จ** ตามลำดับที่ลงทะเบียน
  บน goroutine ของผู้เรียก ก่อน `DBTransaction` จะ return
- parameter `ctx` ของ callback คือ context **นอก** transaction (ก่อนเปิด) — `ctx.DB()` ข้างในเป็น
  connection ปกติ และเปิด `DBTransaction` ใหม่ได้ ไม่ต้องจับ `s.ctx` เก็บไว้ และไม่ต้องกังวลว่าจะใช้
  ctx ของ closure ที่จบไปแล้ว
- ไม่ได้อยู่ใน transaction: `AfterDBCommit` รัน function **ทันที** โค้ดที่อาจถูกเรียกทั้งในและนอก
  transaction จึงใช้ได้เลยโดยไม่ต้องเช็ก
- callback ที่ลงทะเบียนใน savepoint ที่ **rollback** ถูกทิ้งไปกับมัน (แบบ `on_commit` ของ Django)
  ส่วนใน savepoint ที่ release จะไปต่อท้ายของตัวนอก
- ลงทะเบียนบน ctx ที่ transaction ของมัน**จบไปแล้ว** (ctx ที่หลุดออกมา) — callback ถูกทิ้งพร้อม log
  `Error` เพราะไม่รู้ว่า commit หรือเปล่า การทิ้งปลอดภัยกว่าการรันโดยไม่มั่นใจ
- ถ้าตัวไหน panic ตอนนั้น commit ไปแล้ว panic จะถูก recover และ log เป็น `Error` ตัวที่เหลือยังรันต่อ
  และ `DBTransaction` ยังคืน `nil`
- **at-most-once**: ถ้า process ตายระหว่าง `COMMIT` กับตอนรัน function งานนั้นจะหายไป ถ้า side effect
  หายไม่ได้ ให้เขียนแถว outbox ใน transaction แล้วให้ job ส่งทีหลัง ดู
  [Transactions → The outbox](./database-transactions.md#the-outbox-when-the-publish-must-not-be-lost)

## ตัวอย่างเต็ม: เขียนหลายตารางและหลาย module

การอนุมัติใบแจ้งหนี้ของ fleet เขียน 5 ตารางใน transaction เดียว:

- 2 ตารางของ module ตัวเอง (`fleet_invoices`, `fleets`)
- ตาราง `ledger_*` ผ่าน module ledger
- ตาราง `audit_log` ผ่าน module audit

แล้วส่ง push หลัง commit

### Store ของ module fleet ไม่ต้องรู้เรื่อง transaction

```go
// modules/fleet/store/fleet_invoice.store.go
func FleetInvoice(ctx core.IContext) *repository.Repo[models.FleetInvoice] {
	return repository.New[models.FleetInvoice](ctx) // อ่าน ctx.DB() ซึ่งเป็น tx ถ้าอยู่ใน DBTransaction
}

func LockedInvoice(id string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Where("id = ?", id)
	}
}

// modules/fleet/store/fleet.store.go
func Fleet(ctx core.IContext) *repository.Repo[models.Fleet] {
	return repository.New[models.Fleet](ctx)
}
```

### Service ของ module อื่นเขียนตามปกติ ไม่มี `tx`

```go
// modules/ledger/service/ledger.service.go
func (s ledgerService) PostEntries(fleetID string, amountSatang int64, ref string) (*models.LedgerTransaction, core.IError) {
	txn := &models.LedgerTransaction{Ref: ref}
	if err := store.LedgerTransaction(s.ctx).Create(txn); err != nil { // s.ctx คือ ctx ที่ผู้เรียกส่งมา = tx
		return nil, s.ctx.NewError(err, err)
	}
	entries := []models.LedgerEntry{
		{LedgerTransactionID: txn.ID, Account: "fleet:" + fleetID, AmountSatang: -amountSatang},
		{LedgerTransactionID: txn.ID, Account: "platform:receivable", AmountSatang: amountSatang},
	}
	if err := store.LedgerEntry(s.ctx).CreateInBatches(entries, 100); err != nil {
		return nil, s.ctx.NewError(err, err)
	}
	return txn, nil
}

// modules/audit/service/audit.service.go
func (s auditService) Record(actorID, action, entityID string, payload any) core.IError {
	if err := store.AuditLog(s.ctx).Create(&models.AuditLog{ /* ... */ }); err != nil {
		return s.ctx.NewError(err, err)
	}
	return nil
}
```

module ledger และ audit ใช้ได้ทั้งในและนอก transaction โดยไม่ต้องมี method คู่ `PostEntriesTx`

### Service ของ module fleet เปิด transaction ครั้งเดียว

```go
// modules/fleet/service/fleet_invoice.service.go
func (s fleetService) ApproveInvoice(customerID, invoiceID string) (*models.FleetInvoice, core.IError) {
	var approved *models.FleetInvoice

	err := core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
		// (ก) store ของ module ตัวเอง: lock แล้วเช็กซ้ำหลัง lock
		inv, err := store.FleetInvoice(ctx).Scopes(store.LockedInvoice(invoiceID)).FindOne()
		if err != nil {
			if errmsgs.IsNotFoundError(err) {
				return emsgs.FleetInvoiceNotFound
			}
			return ctx.NewError(err, err)
		}
		if inv.Status != consts.FleetInvoiceStatusPending {
			return emsgs.FleetInvoiceNotPending // ปฏิเสธ: rollback และ client ได้ code นี้ตรงๆ
		}

		// (ข) update ตารางที่ 1: ใช้ map เพื่อเขียนเฉพาะ column ที่ตั้งใจ
		if err := store.FleetInvoice(ctx).Where("id = ?", inv.ID).Updates(map[string]any{
			"status":         consts.FleetInvoiceStatusApproved,
			"approved_by_id": customerID,
			"approved_at":    gorm.Expr("clock_timestamp()"),
		}); err != nil {
			return ctx.NewError(err, err)
		}

		// (ค) update ตารางที่ 2: atomic update ไม่ต้องอ่านก่อน
		if err := store.Fleet(ctx).Where("id = ?", inv.FleetID).Updates(map[string]any{
			"outstanding_satang": gorm.Expr("outstanding_satang + ?", inv.AmountSatang),
		}); err != nil {
			return ctx.NewError(err, err)
		}

		// (ง) service ของอีก module: แค่ส่ง ctx ของ closure เข้าไป
		if _, err := s.deps.Ledger(ctx).PostEntries(inv.FleetID, inv.AmountSatang, "invoice:"+inv.ID); err != nil {
			return err
		}
		if err := s.deps.Audit(ctx).Record(customerID, "fleet_invoice.approve", inv.ID, inv); err != nil {
			return err
		}

		// (จ) service อื่นใน module เดียวกัน: สร้างใหม่จาก ctx ของ closure
		if err := NewFleetMemberService(ctx, s.deps).TouchLastActivity(inv.FleetID, customerID); err != nil {
			return err
		}

		// (ฉ) side effect: รันหลัง commit เท่านั้น
		fleetID, amount := inv.FleetID, inv.AmountSatang
		core.AfterDBCommit(ctx, func(ctx core.IContext) {
			// ctx ของ callback อยู่นอก transaction อยู่แล้ว
			s.deps.Push(ctx).NotifyFleetAdmins(fleetID, InvoiceApprovedMessage(amount))
		})

		approved, err = store.FleetInvoice(ctx).FindOne("id = ?", inv.ID) // อ่านแถวกลับเพื่อให้เวลาตรงกับ DB
		if err != nil {
			return ctx.NewError(err, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.ctx.Log().Info("fleet invoice approved", "invoice_id", approved.ID, "customer_id", customerID)
	return approved, nil
}
```

### สิ่งที่เกิด

| ขั้น | ตาราง | เข้า transaction เพราะ |
|---|---|---|
| ก, ข | `fleet_invoices` | `store.FleetInvoice(ctx)` ใช้ ctx ของ closure |
| ค | `fleets` | `store.Fleet(ctx)` |
| ง | `ledger_transactions`, `ledger_entries` | `s.deps.Ledger(ctx)` ทำให้ `s.ctx` ใน module ledger คือ ctx ของ closure |
| ง | `audit_log` | `s.deps.Audit(ctx)` |
| จ | `fleet_members` | `NewFleetMemberService(ctx, …)` |
| ฉ | — (push) | ไม่เข้า เพราะอยู่ใน `AfterDBCommit` และรันเมื่อ commit สำเร็จเท่านั้น |

ถ้าขั้นไหนคืน error ทุกอย่างตั้งแต่ ก ถึง จ จะ rollback ทั้งหมด push ไม่ถูกส่ง และ client ได้
error ตัวที่คืนมาตรงๆ

จุดที่พลาดง่าย 2 ที่:

- ถ้าเขียน `s.deps.Ledger(s.ctx)` แทน `(ctx)` ledger จะ commit แยก
- ถ้าเรียก `s.touchLastActivity(...)` บน `s` ตัวเดิม ซึ่งถือ `s.ctx` อยู่ ตารางนั้นจะ commit แยก
