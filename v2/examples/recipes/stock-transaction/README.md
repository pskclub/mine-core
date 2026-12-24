---
title: ตัดสต็อกพร้อมสร้างออเดอร์ใน transaction เดียว
summary: ขายหลายรายการในออเดอร์เดียวโดยสต็อกไม่ติดลบแม้มีคนกดซื้อพร้อมกัน และเมลที่ส่งไม่ออกไม่ทำให้ออเดอร์ล้ม
group: data
tags: [transaction, สต็อก, stock, oversell, ขายเกิน, rollback, deadlock, อีเมลหลัง commit, ออเดอร์]
uses: [core.DBTransaction, core.AfterDBCommit, core.Mailer, repository.New, repository.Repo.Affected, repository.Affected.Update, repository.Repo.Create]
related: [database-context-transactions, database-transactions, repository-writes, mailer]
---

ใช้กับทุกอย่างที่มีจำนวนจำกัด เช่น สินค้า ที่นั่ง คูปอง ถ้าอ่านสต็อกมาเช็กใน Go แล้วค่อยเขียนกลับ สองคนที่กดพร้อมกันจะเห็นว่าเหลือ 1 ชิ้นทั้งคู่
แล้วเราก็ขายของที่ไม่มี และถ้าส่งเมลอยู่ใน transaction ลูกค้าอาจได้เมลของออเดอร์ที่ถูก rollback ไปแล้ว

## โค้ด

### ออเดอร์ รายการสินค้า และสต็อก สำเร็จหรือล้มไปด้วยกัน

[order.go · place](./order.go#place)

### เช็กและตัดสต็อกในคำสั่งเดียว
เงื่อนไข `stock >= ?` อยู่ใน `UPDATE` และจำนวนแถวที่ `Affected().Update` ตอบกลับมาคือคำตอบ จึงไม่ต้อง `SELECT … FOR UPDATE`

[order.go · take-stock](./order.go#take-stock)

### เมลหลัง commit

[order.go · receipt](./order.go#receipt)

## จุดที่พลาดบ่อย
- ใช้ ctx ตัวนอกใน closure: คำสั่งนั้น commit เองนอก transaction และไม่ถูก rollback ที่นี่ตั้งชื่อ parameter ว่า `ctx` ให้บังตัวนอกไว้
- ตัดสต็อกตามลำดับในตะกร้า: ตะกร้า A,B กับ B,A ล็อกไขว้กันจน postgres ยกเลิกไปหนึ่งออเดอร์ด้วย deadlock ต้องเรียงตาม id ก่อน
- สินค้าเดียวกันสองบรรทัด: รวมจำนวนก่อน ไม่อย่างนั้นออเดอร์จะมีสองแถวของสินค้าเดียวกัน
- คืน error จากการส่งเมล: ลูกค้าเห็นว่าสั่งไม่สำเร็จแล้วกดซ้ำ ทั้งที่ออเดอร์แรกบันทึกไปแล้ว ถ้ากลัวกดซ้ำอยู่ดีดู [สร้างครั้งเดียว](../idempotent-create/README.md)
- `AfterDBCommit` รันก่อนตอบ request: SMTP ที่ช้าทำให้ลูกค้ารอ ถ้าเมลหายไม่ได้หรือรอไม่ได้ ให้ใช้ [คิวในตาราง](../publish-after-commit/README.md)
- ไว้ใจ CHECK `stock >= 0` อย่างเดียว: กันสต็อกติดลบได้ แต่ลูกค้าได้ error ของฐานข้อมูลแทน `OUT_OF_STOCK`

## ทดสอบ
sqlite ในเทสต์ทำทีละ transaction โค้ดที่เช็กสต็อกผิดวิธีจึงผ่านได้ ให้รันกับ postgres ด้วย (`TEST_DATABASE_URL=postgres://…`) เทสต์นี้ถึงจะจับการซื้อพร้อมกันและ deadlock ได้จริง

[order_test.go · oversell](./order_test.go#oversell)

[order_test.go · rollback](./order_test.go#rollback)
