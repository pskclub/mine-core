---
title: รับ webhook จากระบบอื่น ตรวจลายเซ็นและทำครั้งเดียว
summary: รับ event จากระบบภายนอกอย่างปลอดภัย ตอบกลับทันที แล้วให้ job ทำงานต่อ ส่งซ้ำกี่ครั้งก็มีผลครั้งเดียว
group: api
tags: [webhook, callback, HMAC, signature, ลายเซ็น, idempotent, ส่งซ้ำ, replay attack, event, แจ้งผลชำระเงิน]
uses: [core.JobRunner.Trigger, core.TriggerOptions, core.RegisterJob, core.DBTransaction, core.BodyLimit, repository.Repo.CreateIfNotExists, repository.Affected.Update]
related: [jobs, jobs-store, database-context-transactions-reference, security]
---

ระบบชำระเงินยิงมาบอกว่าใบแจ้งหนี้จ่ายแล้ว route นี้เปิดให้ทั้งอินเทอร์เน็ตเรียกได้ และผู้ส่งแทบทุกเจ้าส่งซ้ำเมื่อไม่ได้คำตอบเร็วพอ
ถ้าทำงานจริงใน handler แล้วช้า ผู้ส่งจะ timeout แล้วยิงมาอีก งานเดิมจึงถูกทำสองรอบ

## โค้ด

### 1. ตรวจ บันทึก เข้าคิว แล้วตอบ

id ของ event เป็น primary key ให้ database เป็นคนกันตัวซ้ำ `CreateIfNotExists` บอกว่าแถวนี้เพิ่งเข้ามาหรือมีอยู่แล้ว ตัวซ้ำจึงไม่สั่ง job และได้ 200 เหมือนตัวแรก
การบันทึก event กับการสั่ง job อยู่ใน transaction เดียวกัน job จึงเริ่มหลัง commit เท่านั้น

[webhook.go · receive](./webhook.go#receive)

### 2. ลายเซ็น

เซ็นบน `timestamp + "." + body` แบบ byte ดิบ รับได้หลาย secret พร้อมกันระหว่างเปลี่ยน secret ผู้ส่งแต่ละเจ้าใช้ชื่อ header และรูปแบบต่างกัน ปรับที่ `verify` กับ `sign`

[webhook.go · verify](./webhook.go#verify)

### 3. งานจริงใน job

job ก็รันซ้ำได้ (retry, worker ตายกลางทาง) `processed_at` กับผลของ event จึง commit พร้อมกัน

[webhook.go · process](./webhook.go#process)

ต่อเข้ากับ service ด้วย store ที่อยู่ใน database เพื่อให้ job ที่รอคิวไม่หายตอน restart และแถว job commit พร้อมกับ event:

```go
runner := core.NewJobRunner(app, reg,
    core.WithJobStore(jobstore.New(app)),
    core.WithJobQueue(jobstore.NewQueue(app)),
)
receiver := &webhookreceiver.Receiver{
    Secrets: []string{env.String("billing_webhook_secret"), env.String("billing_webhook_secret_old")},
    Runner:  runner,
}
receiver.Mount(srv)
```

## จุดที่พลาดบ่อย
- `BindWithValidate` ก่อน แล้วเอา struct ไป encode ใหม่เพื่อเทียบลายเซ็น: ลำดับ key และช่องว่างเปลี่ยน ลายเซ็นไม่มีวันตรง ให้อ่าน body ดิบก่อนเสมอ
- เทียบด้วย `==`: เวลาที่ใช้เทียบบอกใบ้ว่าถูกไปกี่ตัว ใช้ `hmac.Equal`
- ลืมตั้ง env ของ secret: HMAC ด้วย key ว่างคำนวณได้ ใครก็ปลอมได้ ต้องข้าม secret ว่างและปฏิเสธเมื่อไม่เหลือสักตัว
- ใช้ `IdemKey` อย่างเดียวกันของซ้ำ: มันกันเฉพาะตอนที่ run เดิมยังไม่จบ event ที่ส่งซ้ำหลังจากนั้นจะได้ run ใหม่
- ค้นก่อนว่ามี event นี้ไหมแล้วค่อย insert: สองคำขอที่มาพร้อมกันเห็นว่า "ยังไม่มี" ทั้งคู่
- ตอบ 409 หรือ 400 ให้ตัวซ้ำ: ผู้ส่งนับว่าไม่สำเร็จแล้วส่งต่อไปเรื่อยๆ ตัวซ้ำต้องได้ 200
- ตอบ 200 ทั้งที่บันทึกไม่สำเร็จ: event หายถาวร ให้คืน 500 แล้วผู้ส่งจะส่งใหม่เอง
- ผู้ส่งบางเจ้าไม่เซ็นใหม่ตอนส่งซ้ำ: `tolerance` ต้องยาวกว่าช่วง retry ของเขา ตัวซ้ำยังถูกกันด้วย id

## ทดสอบ

[webhook_test.go · twice](./webhook_test.go#twice)

[webhook_test.go · refused](./webhook_test.go#refused)

[webhook_test.go · retry](./webhook_test.go#retry)
