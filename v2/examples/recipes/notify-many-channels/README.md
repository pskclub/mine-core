---
title: แจ้งเตือนหนึ่งเรื่องผ่านหลายช่องทาง
summary: ส่ง email, push, LINE และ Slack จาก event เดียวตามที่ผู้ใช้เลือก ช่องที่ล่มไม่หยุดช่องอื่น และ retry ไม่ส่งซ้ำ
group: external
tags: [notification, email, push, FCM, LINE, Slack, template, preference, แจ้งเตือน, ส่งซ้ำ, unregistered token]
uses: [core.Mailer, core.IMailer.SendTemplate, core.Pusher, core.IPusher.SendMulticast, core.Chat, core.Chats, core.RegisterJob, core.BatchResult.UnregisteredTokens]
related: [mailer, push, chat, jobs-patterns]
---

พัสดุออกจากร้านแล้วต้องบอกลูกค้าทาง email, push หรือ LINE ตามที่เขาเลือก และบอกห้อง Slack ของร้าน ถ้าส่งต่อกันใน handler
แล้วคืน error ตัวแรกที่เจอ LINE ล่มครั้งเดียวก็ไม่มีใครได้ email และถ้า retry ทั้งก้อน คนที่ได้ email แล้วจะได้อีกห้าฉบับ

## โค้ด

### จำว่าช่องไหนส่งแล้ว
ตาราง `deliveries` มีหนึ่งแถวต่อหนึ่ง event ต่อหนึ่งช่องทาง เป็นสิ่งที่ทำให้ retry ได้อย่างปลอดภัย

[notify.go · models](./notify.go#models)

### สั่งส่งพร้อมการเปลี่ยนสถานะ

[notify.go · trigger](./notify.go#trigger)

### job
ลองครบทุกช่องก่อน แล้วค่อยคืน error รวมของช่องที่ล้ม runner จะรันใหม่และข้ามช่องที่ส่งไปแล้ว

[notify.go · job](./notify.go#job)

### แต่ละช่องทาง

[notify.go · channels](./notify.go#channels)

driver ที่มากับ library ตอนนี้มีแค่ Slack (`chat/slack`) ส่วน LINE ต้องเขียน type ที่ implement `core.IChat` เอง แล้วลงทะเบียนด้วย
`core.WithChat("line", ...)` ([Chat](../../../docs/chat.md)) โค้ดในหน้านี้ไม่ต้องเปลี่ยน

## จุดที่พลาดบ่อย
- คืน error ทันทีที่ช่องแรกล้ม: ช่องที่เหลือไม่ได้ส่ง ทั้งที่ไม่เกี่ยวกัน
- ตั้ง `MaxAttempts` โดยไม่จำว่าส่งช่องไหนแล้ว: ผู้ใช้ได้ email ซ้ำตามจำนวนครั้งที่ลอง
- คิดว่าไม่มีทางส่งซ้ำ: ส่งสำเร็จแล้ว process ตายก่อนบันทึกแถว รอบหน้าจะส่งอีกครั้ง ยอมรับได้กับการแจ้งเตือน แต่อย่าใช้วิธีนี้กับการตัดเงิน
- พึ่ง `IdemKey` กันซ้ำ: มันกันเฉพาะตอนที่ run เดิมยังไม่จบ จบแล้ว trigger ใหม่ได้ run ใหม่
- ไม่ลบ token ที่ `UnregisteredTokens` บอก: ตารางเต็มไปด้วยเครื่องที่ถอนแอปไปแล้ว การส่งช้าลงเรื่อยๆ
- ใส่ email หรือเนื้อหาไว้ใน params ของ job: ถูกเก็บใน `job_runs` แบบอ่านได้ ใส่แค่ id
- ช่องที่ไม่ได้ตั้งค่าคืน `CHAT_DISABLED` หรือ `MAILER_DISABLED`: run จะล้มให้เห็น เป็นเรื่องตั้งใจ ถ้า staging ไม่มี LINE ให้ลงทะเบียน `core.NewMemoryChat()` แทน

## ทดสอบ

[notify_test.go · partial](./notify_test.go#partial)

[notify_test.go · wording](./notify_test.go#wording)
