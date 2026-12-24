---
title: กดสั่งซื้อซ้ำก็ได้ออเดอร์เดียว ด้วย Idempotency-Key
summary: POST ที่ถูกส่งซ้ำเพราะเน็ตหลุดหรือกดสองที จะได้คำตอบเดิมกลับไป แม้สอง request มาถึงพร้อมกัน
group: api
tags: [idempotency, Idempotency-Key, กดซ้ำ, สั่งซื้อซ้ำ, ตัดเงินซ้ำ, double submit, retry, unique index, on conflict]
uses: [core.DBTransaction, repository.Repo.CreateIfNotExists, utils.SHA256, valid.StringField.Required]
related: [database-transactions, repository-writes, requester]
---

ลูกค้ากดสั่งซื้อ เน็ตหลุดก่อนได้คำตอบ แอปจึงส่งใหม่ ตัว server แยกไม่ออกว่านี่คือออเดอร์ที่สองหรือครั้งเดิม
ให้ client แนบ key ประจำการกดครั้งนั้นมาใน header `Idempotency-Key`
การค้น key ก่อนแล้วค่อยสร้างยังพลาดได้ เพราะสอง request ที่มาพร้อมกันต่างก็ค้นไม่เจอ

| Request ที่สอง | คำตอบ |
|---|---|
| key เดิม body เดิม | 201 พร้อมออเดอร์ใบแรก และ header `Idempotency-Replayed: true` |
| key เดิม body ต่างไป | 422 `IDEMPOTENCY_KEY_REUSED` |
| key ใหม่ | ออเดอร์ใหม่ |
| ไม่ส่ง key | 400 |

## โค้ด

### เก็บ key ไว้ในแถวของออเดอร์

unique index คู่ `(buyer_id, idempotency_key)` เป็นตัวตัดสิน ออเดอร์กับ key จึงเกิดหรือหายไปพร้อมกันเสมอ

[order.go · model](./order.go#model)

### สร้างก่อน แล้วดูว่าได้แถวใหม่ไหม

`CreateIfNotExists` ตอบ `created` เป็น `false` เมื่อมีคนใช้ key นี้ไปแล้ว
บน postgres request ที่มาทีหลังจะรอจนใบแรก commit
ถ้าใบแรก rollback request ที่รออยู่จะได้เป็นคนสร้างแทน

[order.go · place](./order.go#place)

## จุดที่พลาดบ่อย

- จอง key ใน cache ด้วย `SetNX` ก่อนสร้าง: ถ้า process ตายกลางทาง key ถูกจองแล้วแต่ไม่มีออเดอร์ และลูกค้าลองใหม่ไม่ได้จนกว่า key จะหมดอายุ
- ให้ key ไม่ซ้ำทั้งตารางแทนที่จะไม่ซ้ำต่อผู้ซื้อ: คนที่บังเอิญใช้ key เดียวกันจะได้ออเดอร์ของคนอื่นกลับไป
- ไม่เทียบ body: แอปที่ใช้ key เดิมกับตะกร้าใหม่จะได้ออเดอร์เก่า โดยเข้าใจว่าของใหม่สั่งสำเร็จ
- ส่งอีเมลหรือตัดเงินนอกกิ่งที่สร้างใหม่: ทุกครั้งที่ส่งซ้ำก็ทำซ้ำ ให้ทำเฉพาะเมื่อ `created` เป็น `true` และ[หลัง commit](../publish-after-commit/README.md)
- ใส่ `Items` ไว้ในออเดอร์ที่ส่งให้ `CreateIfNotExists`: แถวลูกถูกบันทึกแม้แถวแม่ถูกข้าม จึงต้องสร้างแยกหลังรู้ผล
- client สุ่ม key ใหม่ทุกครั้งที่ retry: เท่ากับไม่มี key ให้สร้างครั้งเดียวตอนเปิดหน้าสั่งซื้อ แล้วใช้ซ้ำจนกว่าจะได้คำตอบ

ถ้า service ของเราเป็นฝั่งที่เรียกคนอื่น [Requester](../../../docs/requester.md#retry) จะ retry `POST` ให้เฉพาะเมื่อมี header นี้

## ทดสอบ

ยิงแปด request พร้อมกันด้วย key เดียว ต้องได้ id เดียวกันทุกตัว

[order_test.go · together](./order_test.go#together)
