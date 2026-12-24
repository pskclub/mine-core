---
title: ส่ง event เข้า MQ หลัง commit และรับแบบไม่ทำซ้ำ
summary: ประกาศ event เฉพาะเมื่อข้อมูลอยู่ในฐานข้อมูลจริง และให้ฝั่งรับทนต่อ message ที่มาซ้ำหรืออ่านไม่ออก
group: external
tags: [RabbitMQ, message queue, event, after commit, idempotent consumer, dead letter, DLQ, requeue, outbox, message ซ้ำ]
uses: [core.AfterDBCommit, core.IMQ.PublishWith, core.IMQConsumer.OnQueue, core.BindDelivery, core.Requeue, core.NewMemoryMQ, repository.Repo.CreateIfNotExists]
related: [mq-patterns, mq-consumer, mq-topology, database-context-transactions]
---

มี order ใหม่แล้วระบบจัดส่งต้องรู้ ถ้า publish ข้างใน transaction ระบบจัดส่งอาจได้ event ก่อน commit แล้วหา order ไม่เจอ หรือได้ event ของ order ที่ rollback ไปแล้ว ส่วนฝั่งรับต้องเผื่อว่า message เดิมมาซ้ำ เพราะ RabbitMQ รับประกันแค่ว่าส่งถึงอย่างน้อยหนึ่งครั้ง

## โค้ด

### ฝั่งส่ง

[events.go · publish](./events.go#publish)

### exchange, queue และที่พักของที่ถูกปฏิเสธ
ฝั่งส่งประกาศ exchange ฝั่งรับประกาศคิวของตัวเอง

[events.go · topology](./events.go#topology)

### ฝั่งรับ
`CreateIfNotExists` สร้างแถวเมื่อยังไม่มี และบอกว่าได้สร้างหรือเปล่า message ที่มาซ้ำจึงจบโดยไม่เป็น error

| เกิดอะไรขึ้น | คืนค่า | ผล |
|---|---|---|
| ทำสำเร็จ หรือเคยทำไปแล้ว | `nil` | message ถูกลบ |
| อ่านไม่ออก ข้อมูลไม่ครบ | `err` | ไป dead-letter queue รอคนดู |
| ฝั่งเราสะดุด เช่น ฐานข้อมูลล่ม ครั้งแรก | `core.Requeue(err)` | ส่งกลับมาใหม่ทันที |
| ยังล่มอยู่ในครั้งที่สอง | `err` | ไป dead-letter queue |

[events.go · consume](./events.go#consume)

ปลายทางที่ล่มเป็นนาทีต้องใช้ delay queue แทน `Requeue` ([MQ patterns](../../../docs/mq-patterns.md#retry-backoff))

## เมื่อไรต้องใช้ outbox
`AfterDBCommit` เหลือช่องอยู่หนึ่งช่อง: commit สำเร็จแล้ว process ตาย หรือ broker ล่มพอดี event นั้นหายไปโดยมีแค่ log หนึ่งบรรทัด
ถ้า event นั้นคือเงิน หรือไม่มีทางอื่นให้ปลายทางรู้ ให้เขียน message ลงตารางใน transaction เดียวกัน แล้วมี job คอยส่ง
โค้ดเต็มอยู่ใน `v2/examples/mq/05_outbox.go` และหัวข้อ Transactional outbox ของ [MQ patterns](../../../docs/mq-patterns.md)
ถ้าปลายทางไล่เก็บจากฐานข้อมูลได้เองอยู่แล้ว วิธีในหน้านี้พอ

## จุดที่พลาดบ่อย
- publish ในบรรทัดหลัง `DBTransaction` แทน `AfterDBCommit`: ถ้ามีคนเรียกฟังก์ชันนี้จากใน transaction อื่น มันส่งก่อน commit จริง
- ใช้ ctx ของ request ใน callback: ผู้ใช้ปิดหน้าหลัง commit พอดี การ publish ถูกยกเลิก
- เช็กว่าเคยทำหรือยังด้วย `SELECT` ก่อน `INSERT`: สอง consumer ผ่านพร้อมกันได้ ให้ unique index เป็นคนตัดสินผ่าน `CreateIfNotExists`
- คืน `Requeue` กับทุก error: message ที่อ่านไม่ออกวนกลับมาไม่รู้จบด้วยความเร็วเท่าที่ broker ส่งได้
- ประกาศ dead-letter exchange แต่ไม่มีคิวผูกไว้: message ที่ถูกปฏิเสธหายไปเงียบๆ
- ส่ง model ของฐานข้อมูลเป็น payload: เปลี่ยนชื่อคอลัมน์แล้วบริการอื่นพัง แยก struct ของ event ไว้

## ทดสอบ
`core.NewMemoryMQ` ทำ routing, requeue และ dead-letter ให้เหมือน broker โดยไม่ต้องมี RabbitMQ

[events_test.go · commit](./events_test.go#commit)

[events_test.go · twice](./events_test.go#twice)

[events_test.go · dead](./events_test.go#dead)
