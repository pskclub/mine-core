---
title: หน้าจออัปเดตสดด้วย Server-Sent Events
summary: ดันสถานะออเดอร์ไปที่ browser ทันทีที่เปลี่ยน ทำงานถูกแม้มีหลาย replica และไม่ทำให้ deploy ค้าง
group: api
tags: [sse, server-sent events, EventSource, realtime, อัปเดตสด, stream, pub/sub, redis, heartbeat, graceful shutdown, write timeout, polling]
uses: [core.App.NewSubscriber, core.IPubSub.Publish, core.AfterDBCommit, core.Runner.RunContext, core.ShutdownSignals]
related: [pubsub-subscriber, pubsub-patterns, runner, http]
---

หน้าติดตามออเดอร์ที่ให้ browser ถามซ้ำทุกสองวินาทีทั้งช้าและเปลือง SSE เป็น HTTP response ที่เปิดค้างไว้แล้วส่งข้อมูลเพิ่มเรื่อยๆ
ส่วนที่ยากไม่ใช่การเขียนข้อความออกไป แต่เป็นเรื่องรอบข้าง: request ที่แก้สถานะอาจไปเข้าอีก replica
proxy ตัดสายที่เงียบ และ stream ที่เปิดค้างทำให้การปิด service รอจนหมดเวลา

```js
const events = new EventSource('/orders/' + id + '/events')
events.addEventListener('order', (e) => render(JSON.parse(e.data)))
```

## โค้ด

### ประกาศหลัง commit แล้วปลุก stream ของ process ตัวเอง

message มีแค่ id ทุก replica ได้รับแล้วปลุกเฉพาะ stream ที่ดูออเดอร์นั้นอยู่
ช่องสัญญาณเก็บได้หนึ่งครั้ง client ที่ช้าจึงไม่ทำให้คนอื่นรอและไม่กิน memory เพิ่ม

[stream.go · publish](./stream.go#publish)

[stream.go · feed](./stream.go#feed)

### Stream: ส่งสถานะปัจจุบันก่อนเสมอ

browser ต่อใหม่เองเมื่อสายหลุด event แรกเป็นสถานะล่าสุดทุกครั้ง จึงไม่ต้องเก็บประวัติไว้ส่งย้อนหลัง

[stream.go · stream](./stream.go#stream)

### ปิดพร้อมสัญญาณ ไม่ใช่หลังจากนั้น

[stream.go · run](./stream.go#run)

## จุดที่พลาดบ่อย

- ปิด stream ใน `core.BeforeStop` หรือ `Stop` ของ module: `Runner` รอ request ค้างให้จบก่อนถึงจะเรียกสองจุดนี้ ทุก deploy จึงค้างจนครบ drain timeout (10 วินาทีถ้าไม่ได้ตั้ง) ให้ใช้ context เดียวกับที่ส่งให้ `RunContext`
- subscribe redis หนึ่งครั้งต่อหนึ่ง browser: พันคนเปิดหน้าไว้คือพัน connection
- อ่านสถานะก่อนแล้วค่อยลงทะเบียนรอ: การเปลี่ยนที่เกิดระหว่างสองบรรทัดนั้นหายไป
- publish ก่อน commit: stream ตื่นมาอ่านแล้วได้ค่าเดิม และไม่มีใครปลุกอีก
- ตั้ง `HTTPOptions.WriteTimeout` โดยไม่ขยับ deadline: นับจากต้น request ทุก stream จึงถูกตัดเมื่อครบเวลา
- ไม่มี heartbeat: proxy ส่วนใหญ่ตัดสายที่เงียบราว 60 วินาที
- เปิด stream โดยไม่ตรวจเจ้าของ: `Find` ต้องจำกัดเฉพาะ[แถวของผู้เรียก](../owned-by-me/README.md)

`EventSource` ใส่ header `Authorization` ไม่ได้ ถ้า login ด้วย bearer token ให้อ่านจาก cookie ด้วย `core.WithTokenLookup`

pub/sub ไม่เก็บ message ที่ส่งไม่ถึง หน้าจอที่พลาดไปหนึ่งครั้งจะถูกต้องอีกทีเมื่อมีการเปลี่ยนครั้งถัดไปหรือเมื่อต่อใหม่
งานที่หายไม่ได้ไม่ควรใช้ช่องทางนี้ ดู [Pub/Sub](../../../docs/pubsub-patterns.md#what-does-not-belong-here)

## ทดสอบ

memory cache มี pub/sub ในตัว จึงทดสอบได้โดยไม่ต้องมี redis

[stream_test.go · fanout](./stream_test.go#fanout)

[stream_test.go · shutdown](./stream_test.go#shutdown)
