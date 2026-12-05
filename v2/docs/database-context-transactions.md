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
(ส่ง `tx *gorm.DB` ลงไป) สองแบบอยู่ร่วมกันได้ — ดู[การย้ายจาก `repo.Transaction`](#การย้ายจาก-repo-transaction)

## สารบัญ

1. [ใช้เมื่อไร](#ใช้เมื่อไร)
2. [การเปิด transaction](#การเปิด-transaction)
3. [กฎข้อเดียว: ใช้ ctx ของ closure](#กฎข้อเดียว-ใช้-ctx-ของ-closure)
4. [commit, ปฏิเสธ และ rollback](#commit-ปฏิเสธ-และ-rollback)
5. [การเรียกซ้อน: เข้าร่วม และ rollback-only](#การเรียกซ้อน-เข้าร่วม-และ-rollback-only)
6. [ขั้นที่ยอมให้ล้มได้: DBSavepoint](#ขั้นที่ยอมให้ล้มได้-dbsavepoint)
7. [side effect: AfterDBCommit](#side-effect-afterdbcommit)
8. [การเขียนที่ต้องอยู่แม้ rollback: OutsideDBTransaction](#การเขียนที่ต้องอยู่แม้-rollback-outsidedbtransaction)
9. [ตัวอย่างเต็ม: เขียนหลายตารางและหลาย module](#ตัวอย่างเต็ม-เขียนหลายตารางและหลาย-module)
10. [isolation และสิ่งที่ทำเองแทน option](#isolation-และสิ่งที่ทำเองแทน-option)
11. [lock](#lock)
12. [connection และ pool](#connection-และ-pool)
13. [ขอบเขต: connection และ App](#ขอบเขต-connection-และ-app)
14. [JobRunner ใน transaction](#jobrunner-ใน-transaction)
15. [logging](#logging)
16. [testing](#testing)
17. [การย้ายจาก `repo.Transaction`](#การย้ายจาก-repo-transaction)
18. [ปัญหาที่เจอบ่อย](#ปัญหาที่เจอบ่อย)
19. [API reference](#api-reference)

## ใช้เมื่อไร

ใช้ transaction เมื่อการเขียนหลายอย่างต้อง**สำเร็จหรือล้มไปด้วยกัน** เช่น ตั้ง password ใหม่
พร้อมลบ session เก่า หรือย้ายเงินระหว่างสองแถว

ไม่ต้องใช้เมื่อ:

- **มีคำสั่งเดียว** GORM ครอบการเขียนแต่ละคำสั่งด้วย transaction ของมันเองอยู่แล้ว
- **ขั้นตอนไม่ขึ้นต่อกัน** ถ้าขั้นหลังล้มแล้วขั้นแรกไม่ได้กลายเป็นข้อมูลผิด ให้รันทีละขั้นไป
  transaction มีแต่จะเพิ่มเวลาถือ lock และทางที่จะล้ม ตัวอย่าง: สร้างบัญชีแล้ว sign in
  ถ้า sign in ล้ม ผู้ใช้ก็ sign in ใหม่ได้
- **อยากกัน race** transaction ไม่ได้ทำให้ "อ่าน เช็ก แล้วเขียน" ปลอดภัย ให้ใช้ constraint,
  atomic `UPDATE … WHERE` หรือ lock ([lock](#lock))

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
([การเรียกซ้อน](#การเรียกซ้อน-เข้าร่วม-และ-rollback-only))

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
  `ctx.(core.IJobContext)` ข้างใน closure **ใช้ไม่ได้** ให้ดึงสิ่งที่ต้องใช้จาก ctx ตัวนอกก่อนเรียก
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
| context ถูกยกเลิก (deadline, client ตัดการเชื่อมต่อ) | rollback | `DATABASE_ERROR` ที่มี context error เป็นสาเหตุ |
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

> `repo.Transaction` ก็ส่ง `IError` ที่ closure คืนออกมาตัวเดิมเช่นกัน (ตั้งแต่ v2.16) ส่วนที่ต่างคือ
> `DBTransaction` ทำให้ขั้นที่อยู่ในโมดูลอื่นเข้าร่วมได้โดยไม่ต้องส่ง `tx` ลงไป

### เช็กกฎก่อนเปิด transaction

กฎที่ตอบได้โดยไม่ต้อง lock อะไร ให้เช็ก**ก่อน** `DBTransaction` เช่น code ผิด field ขาด
หรือ feature ถูกปิด ผู้เรียกที่ถูกปฏิเสธจะได้ไม่ต้องยืม connection หรือถือ lock

> ไม่มี "rollback โดยไม่มี error" ในตัว ถ้าเป็น dry run ที่ต้อง rollback แต่ถือว่าสำเร็จ ให้คืน
> `IError` ที่เตรียมไว้ (เช่น `errDryRun`) จาก `fn` แล้วเทียบ `err == errDryRun` นอก `DBTransaction`
> — `IError` ผ่านออกมาตัวเดิม

## การเรียกซ้อน: เข้าร่วม และ rollback-only

ถ้าเรียก `DBTransaction` ด้วย context ที่อยู่ใน transaction อยู่แล้ว จะ**เข้าร่วม** transaction
ตัวเดิม — ไม่มี `BEGIN` ใหม่ ไม่มี savepoint ตรงกับ `REQUIRED` ของ Spring และ
`PropagationRequired` ของ avito/go-transaction-manager

```go
// service ของ module อื่น ไม่รู้ว่าถูกเรียกจากใน transaction
func (s ledgerService) PostEntries(...) core.IError {
	return core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
		// ถ้าถูกเรียกจากใน transaction: เข้าร่วม
		// ถ้าถูกเรียกเดี่ยวๆ: เปิด transaction ของตัวเอง
		return s.write(ctx)
	})
}
```

service ที่ครอบ `DBTransaction` ของตัวเองจึงใช้ได้ทั้งในและนอก transaction โดยไม่ต้องรู้ว่าอยู่ตรงไหน

### rollback-only

การเข้าร่วมไม่มี savepoint ดังนั้นการเรียกซ้อนที่ล้มจะ rollback เฉพาะส่วนของมันไม่ได้
แต่ mine-core ป้องกันไม่ให้ข้อมูลครึ่งเดียวถูก commit:

- การเรียกซ้อนแบบเข้าร่วมที่คืน error จะ**ทำเครื่องหมาย** transaction ว่า rollback-only
- ถ้าตัวนอกกลืน error นั้นแล้วคืน `nil` ทั้งก้อนก็ยัง **rollback** และ `DBTransaction`
  ตัวนอกสุดคืน **error ตัวแรกของข้างใน** (code เดิม) พร้อม log `Warn`

```go
core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
	createOrder(ctx)

	if err := reserveStock(ctx); err != nil { // เรียก DBTransaction ข้างใน แล้วล้ม
		markBackordered(ctx) // กลืน error ไว้
	}
	return nil // ไม่ช่วย: ทั้งก้อน rollback และได้ error ของ reserveStock
})
```

ถ้าอยากให้ transaction ไปต่อหลังข้างในล้ม ให้ใช้ `DBSavepoint` (หัวข้อถัดไป)

### option ของการเรียกซ้อน

`opts` ที่ส่งให้การเรียกแบบเข้าร่วมถูกเพิกเฉย (isolation / read-only เปลี่ยนกลาง transaction
ไม่ได้) ใน dev mode จะ log `Warn` หนึ่งบรรทัด ไม่คืน error เพื่อไม่ให้ dependency ที่ขอ
read-only พังเมื่อถูกเรียกจาก transaction ที่เขียนได้

### REQUIRES_NEW

อยากได้ transaction ใหม่จริงๆ บน connection อีกตัว (commit แยกจากตัวนอก) ให้เปิดจาก ctx
ที่อยู่นอก transaction:

```go
core.DBTransaction(core.OutsideDBTransaction(ctx), fn)
```

ข้อควรระวังเดียวกับ [OutsideDBTransaction](#การเขียนที่ต้องอยู่แม้-rollback-outsidedbtransaction)

## ขั้นที่ยอมให้ล้มได้: DBSavepoint

บน postgres SQL error **ใดๆ** ทำให้ transaction ทั้งก้อน aborted แม้โค้ดจะจับ error แล้วปล่อยผ่าน
คำสั่งหลังจากนั้นทุกคำสั่งจะล้ม รวมถึง commit ถ้ามีขั้นที่ล้มได้โดยไม่ควรทำให้ transaction พัง
ให้ครอบด้วย `core.DBSavepoint` (ตรงกับ `NESTED` ของ Spring) แล้วจัดการ error เอง:

```go
func DBSavepoint(ctx IContext, fn func(ctx IContext) IError) IError
```

```go
core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
	createOrder(ctx)

	err := core.DBSavepoint(ctx, func(ctx core.IContext) core.IError {
		return reserveStock(ctx)
	})
	if err != nil {
		// rollback แค่ reserveStock ส่วน createOrder ยังค้างรอ commit
		markBackordered(ctx)
	}
	return nil
})
```

- `SAVEPOINT` ก่อนรัน `fn` ถ้า `fn` คืน error — หรือมีการเรียกซ้อนแบบเข้าร่วมข้างในล้มแล้วถูกกลืน —
  จะ `ROLLBACK TO SAVEPOINT` แล้วคืน error นั้นตัวเดิม transaction นอกใช้ต่อได้และ commit ได้
  ความล้มเหลวจบที่ savepoint ไม่ไปทำให้ตัวนอกเป็น rollback-only
- ถ้าสำเร็จ `RELEASE SAVEPOINT`
- panic: rollback ไปที่ savepoint แล้ว panic ต่อ
- `DBSavepoint` **นอก** transaction เปิด transaction ใหม่เหมือน `DBTransaction`
- ถ้าคำสั่ง savepoint เองล้ม transaction ตัวนอกถูกทำเครื่องหมาย rollback-only
- `AfterDBCommit` ที่ลงทะเบียนใน savepoint ที่ rollback ถูกทิ้ง ([ด้านล่าง](#side-effect-afterdbcommit))

### ราคาของ savepoint

คำสั่ง savepoint ต่างกันตาม dialect: postgres/mysql/sqlite ใช้ `SAVEPOINT` / `ROLLBACK TO SAVEPOINT` /
`RELEASE SAVEPOINT`; sqlserver ใช้ `SAVE TRANSACTION` / `ROLLBACK TRANSACTION` และทั้ง sqlserver กับ oracle ไม่มี
`RELEASE` savepoint จึงอยู่จน transaction จบ

บน postgres savepoint แต่ละตัวคือ **subtransaction** ใน transaction ที่ยาวหรือใน loop มันมีต้นทุน
(เกิน 64 subtransaction ต่อ transaction เริ่มช้าลงชัด และกระทบ replica ด้วย) จึงเป็นเหตุผลที่
ค่าเริ่มต้นของ mine-core คือ**เข้าร่วม** ไม่ใช่ savepoint: ใช้ `DBSavepoint` เฉพาะจุดที่ความล้มเหลว
ต้องถูกกักไว้จริงๆ ไม่ใช่ครอบทุก service ไว้ก่อน

ก่อนทำแบบนี้ ให้ถามก่อนว่าขั้นนั้นควรอยู่**หลัง** commit หรือเปล่า ส่วนใหญ่ควรอยู่หลัง commit
(หัวข้อถัดไป)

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

## การเขียนที่ต้องอยู่แม้ rollback: OutsideDBTransaction

การเขียนบางอย่างต้องคงอยู่แม้ transaction จะ rollback เช่นตัวนับการลองผิด หรือ audit ที่บันทึก
การถูกปฏิเสธ ให้เขียนผ่าน `core.OutsideDBTransaction(ctx)`:

```go
core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
	if !passwordMatches {
		store.RecordLoginFailure(core.OutsideDBTransaction(ctx), phone) // commit ทันทีบน connection ของตัวเอง
		return emsgs.InvalidCredentials                                  // transaction rollback แต่ตัวนับยังอยู่
	}
	// ...
	return nil
})
```

`OutsideDBTransaction` คืน context ก่อนเปิด transaction นอกสุด (ถ้าไม่ได้อยู่ใน transaction คืน
`ctx` เดิม) การเขียนผ่านมันจะยืม**อีก connection** จาก pool และ commit แยก ห้ามเขียนไปที่แถวที่
transaction นี้ lock ไว้ เพราะมันจะรอ transaction ของเราเองจนติด lock timeout

`core.InDBTransaction(ctx)` บอกว่า `ctx` อยู่ใน transaction ที่ยังเปิดอยู่ (ของ App เดียวกัน) หรือไม่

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

## isolation และสิ่งที่ทำเองแทน option

`DBTransaction` รับ option เดียวคือ `WithDBTxOptions` ไม่มี timeout, lock timeout หรือ retry ในตัว
ทั้งหมดทำเองได้ด้วยโค้ดสั้นๆ ที่เห็นชัดว่าเกิดอะไรขึ้น:

| ต้องการ | ทำอย่างไร |
|---|---|
| isolation / read-only | `core.WithDBTxOptions(sql.TxOptions{Isolation: sql.LevelSerializable, ReadOnly: false})` ใช้ได้เฉพาะตัวนอกสุด |
| lock timeout (postgres) | `ctx.DB().Exec("SET LOCAL lock_timeout = '3s'")` เป็นคำสั่งแรกใน closure — `SET LOCAL` หมดผลเมื่อ transaction จบ |
| deadline ของทั้ง transaction | ส่ง context ที่มี deadline เข้าไป: `core.DBTransaction(ctx.WithContext(timeoutCtx), fn)` |
| retry เมื่อเจอ `40001` / `40P01` | วน loop รอบ `DBTransaction` ทั้งก้อน (ด้านล่าง) |
| transaction ใหม่จริงๆ (`REQUIRES_NEW`) | `core.DBTransaction(core.OutsideDBTransaction(ctx), fn)` |

```go
// lock timeout
err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
	if err := ctx.DB().Exec("SET LOCAL lock_timeout = '3s'").Error; err != nil {
		return ctx.NewError(err, err)
	}
	// ...
	return nil
})
```

```go
// deadline: ผู้เรียกที่ถูกยกเลิก (client ตัดการเชื่อมต่อ) ก็ยกเลิกทั้ง transaction ด้วย
// ถ้าต้องทำให้เสร็จเสมอ ให้ใช้ context ที่ไม่ผูกกับ request
timeoutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
defer cancel()
err := core.DBTransaction(ctx.WithContext(timeoutCtx), fn)
// ถ้า ctx อยู่ใน transaction อยู่แล้ว การเรียกนี้ "เข้าร่วม": แต่ละคำสั่งใน fn ยังเคารพ
// deadline ใหม่ แต่มันไม่จำกัดอายุของ transaction เพราะตัวนอกสุดเป็นเจ้าของ transaction
```

```go
// retry: ต้องอยู่นอกสุด ไม่ใช่ข้างใน DBTransaction ที่เข้าร่วม
func retryable(err error) bool {
	var pgErr *pgconn.PgError // github.com/jackc/pgx/v5/pgconn
	return errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01")
}

var err core.IError
for attempt := 0; attempt < 3; attempt++ {
	err = core.DBTransaction(ctx, fn, core.WithDBTxOptions(sql.TxOptions{Isolation: sql.LevelSerializable}))
	if err == nil || !retryable(err) {
		break
	}
	time.Sleep(time.Duration(attempt+1) * 20 * time.Millisecond) // backoff
}
```

- `DBTransaction` คืน `IError` ที่ `errors.As` เจอ error ของ driver ผ่าน `Unwrap`
- แต่ละรอบได้ frame ใหม่ จึง**ไม่มี callback ของรอบที่ล้มค้างอยู่** (ถูกทิ้งเอง)
- retry ได้ปลอดภัยเมื่อ `fn` ไม่พึ่งค่าที่อ่านมาจากนอก transaction ถ้าอ่านค่านอกแล้วเอามาใช้ในรอบถัดไป ค่านั้นอาจเก่า
- ถ้า Serializable ให้คาดว่าจะเจอ `40001` เป็นปกติ จึงควรมี retry คู่กัน
- แก้ deadlock ด้วยการเรียงลำดับ lock ก่อน ไม่ใช่ retry ([lock](#lock))

## lock

lock มีผลเฉพาะใน transaction ให้ lock ผ่าน `ctx` ของ closure:

```go
core.DBTransaction(s.ctx, func(ctx core.IContext) core.IError {
	tenant, err := store.Tenant(ctx).Scopes(store.LockedTenant(id)).FindOne()
	// ...
	return nil
})
```

```go
// store
func LockedTenant(id string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		// NO KEY UPDATE ไม่ใช่ UPDATE: การ INSERT แถวลูกถือ KEY SHARE บนแถวนี้ผ่าน FK
		return db.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Where("id = ?", id)
	}
}
```

- **ลองทางที่ไม่ต้อง lock ก่อน** atomic `UPDATE … SET n = n - ? WHERE n >= ?` แล้วเช็ก `RowsAffected`
  ไม่ต้องใช้ lock หรือ transaction
- **lock ตามลำดับเดียวกันทั้ง codebase** แถวแม่ก่อนแถวลูก และ id น้อยก่อน
- **เช็กซ้ำหลัง lock** guard ที่รันก่อน lock เห็นข้อมูลเก่า ให้อ่าน status ใหม่ใน transaction
- `SET LOCAL lock_timeout` จำกัดเวลารอแต่ละครั้ง lock ที่ค้างจะทำให้ request เดียวล้ม ไม่ใช่กิน pool ทั้งหมด
- sqlite ไม่บังคับ row lock ให้ test เรื่อง lock บน postgres (`make test-integration`)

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
