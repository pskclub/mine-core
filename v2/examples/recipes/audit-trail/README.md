---
title: บันทึกว่าใครแก้อะไร ใน transaction เดียวกับการแก้
summary: เก็บประวัติการแก้เฉพาะ field ที่เปลี่ยน ปิดค่าที่เป็นความลับ และรู้ว่าใครทำทั้งจาก HTTP และจาก job
group: data
tags: [audit log, audit trail, ประวัติการแก้ไข, ใครแก้, before after, diff, ปิดบังข้อมูล, mask, actor, PDPA, transaction, FOR UPDATE]
uses: [core.DBTransaction, core.IContext.GetUser, core.IContext.SetUser, core.ICronjobContext.RunID, repository.Repo.Save, repository.Repo.Clauses]
related: [database-context-transactions, context, security, auth]
---

วงเงินของ supplier ถูกแก้เป็นศูนย์ แล้วบัญชีถามว่าใครแก้และเดิมเป็นเท่าไร
การเขียน log หลังบันทึกข้อมูลตอบไม่ได้ทุกครั้ง เพราะ process อาจตายระหว่างสองคำสั่ง
และถ้าเก็บทั้งแถวแบบไม่คัด เลขบัญชีธนาคารก็จะไปนอนอยู่ในตาราง log ที่คนเปิดดูได้มากกว่า

## โค้ด

### เลือกว่า field ไหนถูกบันทึก และตัวไหนต้องปิด

[supplier.go · model](./supplier.go#model)

### แก้ข้อมูลกับเขียน audit พร้อมกัน

ถ้าแถว audit เขียนไม่ได้ การแก้ก็ไม่เกิด ประวัติจึงไม่มีช่องโหว่

[supplier.go · record](./supplier.go#record)

[supplier.go · update](./supplier.go#update)

### รู้ว่าใครทำ ทั้งจาก HTTP และ job

service อ่าน actor จาก `ctx.GetUser()` ที่เดียว ฝั่ง HTTP ได้มาจาก [auth middleware](../../../docs/auth.md#protecting-routes)
ฝั่ง job ตั้งเองพร้อม `run_id` ซึ่งใช้ตามต่อในตาราง `job_runs` ได้ว่าใครเป็นคนสั่งรัน

[supplier.go · entry](./supplier.go#entry)

## จุดที่พลาดบ่อย

- เขียน audit ใน `core.AfterDBCommit` หรือใน goroutine: process ตายหลัง commit แล้วการแก้นั้นไม่มีประวัติ
- แปลง ctx ใน `DBTransaction` เป็น `core.ICronjobContext` หรือ `core.IHTTPContext`: ไม่สำเร็จ เพราะ ctx ในนั้นเป็น `IContext` ให้ดึงค่าที่ต้องใช้ก่อนเปิด transaction
- อ่านค่าเดิมโดยไม่ lock: สองคนแก้พร้อมกัน ค่า `before` ของคนที่สองเป็นค่าที่ถูกทับไปแล้ว (sqlite ไม่มี row lock GORM จึงตัด `FOR UPDATE` ออกให้ตอน test)
- ใช้ค่าว่างหรือ `system` เมื่อไม่รู้ว่าใครทำ: ผ่าน test แต่ตอบคำถามไม่ได้ ให้เป็น error แล้วไปแก้ที่จุดเรียก
- ให้ service แก้หรือลบ audit ได้: บน postgres สั่ง `REVOKE UPDATE, DELETE ON audit_logs FROM app_user;`
- ใช้ `Exec` หรือ bulk update กับตารางที่ต้องมี audit: ข้าม service ไปแล้วไม่มีแถวไหนถูกบันทึก

ต้องการบันทึกความพยายามที่ไม่สำเร็จด้วย ให้เขียนผ่าน `core.OutsideDBTransaction(ctx)` ซึ่งไม่ถูก rollback ไปพร้อมกัน

## ทดสอบ

[supplier_test.go · http](./supplier_test.go#http)

[supplier_test.go · rollback](./supplier_test.go#rollback)

[supplier_test.go · job](./supplier_test.go#job)
