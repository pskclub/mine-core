# Context transactions: การซ้อนและ lock

ต่อจาก [Context transactions](./database-context-transactions.md) หน้านี้คือเรื่องที่เจอเมื่อ service เรียกกันหลายชั้น
หรือมีคนแก้แถวเดียวกันพร้อมกัน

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
- `AfterDBCommit` ที่ลงทะเบียนใน savepoint ที่ rollback ถูกทิ้ง ([ด้านล่าง](./database-context-transactions.md#side-effect-afterdbcommit))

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

<a id="isolation-options"></a>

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

- **ลองทางที่ไม่ต้อง lock ก่อน** atomic `UPDATE … SET n = n - ? WHERE n >= ?` แล้วถามจำนวน row ด้วย `Affected()`
  ไม่ต้องใช้ lock หรือ transaction
- **lock ตามลำดับเดียวกันทั้ง codebase** แถวแม่ก่อนแถวลูก และ id น้อยก่อน
- **เช็กซ้ำหลัง lock** guard ที่รันก่อน lock เห็นข้อมูลเก่า ให้อ่าน status ใหม่ใน transaction
- `SET LOCAL lock_timeout` จำกัดเวลารอแต่ละครั้ง lock ที่ค้างจะทำให้ request เดียวล้ม ไม่ใช่กิน pool ทั้งหมด
- sqlite ไม่บังคับ row lock ให้ test เรื่อง lock บน postgres (`make test-integration`)
