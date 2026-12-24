---
title: Module ที่ต้องใช้กันเองโดยไม่ import กัน
summary: ให้ booking ขอที่นั่งจาก room ได้ใน transaction เดียวกัน โดยสอง package ไม่รู้จักกันและ test แยกกันได้
group: service
tags: [module, dependency injection, interface, import cycle, import cycle not allowed, composition root, fake, mock, transaction ข้าม module, แยก module, โครงโปรเจกต์]
uses: [core.IModule, core.NewModules, core.ModuleSet, core.DBTransaction, core.IContext, repository.Affected.Update, coretest.Server.Mount]
related: [structure, modules, external-services, testing-mock]
---

การจองต้องตัดที่นั่งของห้อง ทางที่สั้นที่สุดคือให้ `booking` import `room` แล้วเรียกตรงๆ ซึ่งใช้ได้จนถึงวันที่ `room` ต้องถามอะไรจาก `booking` บ้าง แล้ว Go ตอบว่า `import cycle not allowed` หรือวันที่ test ของการจองต้องลากตารางของห้องมาด้วยทุกครั้ง

ทางออกคือให้ฝั่งที่ใช้ประกาศเองว่าต้องการอะไร แล้วมีที่เดียวในโปรเจกต์ที่จับคู่ให้

## ฝั่งที่ใช้ประกาศ interface

`Rooms` มี method เดียว คือตัวที่ booking เรียกจริง ไม่ใช่สำเนาของทั้ง service ฝั่ง room

[booking.go · needs](./booking/booking.go#needs)

`RoomsFor` เป็น factory เพราะ service ผูกกับ context เดียว ตอนอยู่ใน transaction จึงส่ง `ctx` ของ transaction เข้าไป การตัดที่นั่งกับการบันทึกการจองจะสำเร็จหรือถูก rollback ด้วยกัน

[booking.go · use](./booking/booking.go#use)

## ฝั่งที่ให้ไม่รู้ว่าใครเรียก

[room.go · take](./room/room.go#take)

## จับคู่ที่ composition root

ถ้า `room.Service` ขาด method ที่ booking ต้องการ จะ compile ไม่ผ่านที่บรรทัดนี้

[modules.go · root](./modules.go#root)

## จุดที่พลาดบ่อย

- ประกาศ interface ไว้ใน `room` แล้วให้ `booking` import: ได้ interface แต่ลูกศรยังชี้ไปทางเดิม วันที่ `room` ต้องใช้ `booking` ก็ยังเป็นวง
- สร้าง service ครั้งเดียวตอน boot แล้วส่งเป็นค่า: มันถือ context ของตอน boot query จึงไม่อยู่ใน transaction ของ request, ไม่ถูกยกเลิกเมื่อ client หลุด และ log ไม่มี request id
- ใช้ `s.rooms(s.ctx)` ใน closure แทน `s.rooms(ctx)`: compile ผ่าน แต่ที่นั่งถูกตัดนอก transaction และไม่กลับมาเมื่อ rollback
- ยก `IRoomService` ทั้งก้อนมาเป็น dependency: fake ต้องเขียนทุก method ทั้งที่ใช้ตัวเดียว
- สอง module ต้องใช้กันสองทาง: ทำได้ด้วยวิธีเดียวกัน เพราะ factory เรียกทีหลัง ดู `cmd/modules.go` ใน [helpdesk](../helpdesk/README.md)

## ทดสอบ

module เดียวกับ fake ไม่มีตาราง `rooms` อยู่เลย

[modules_test.go · fake](./modules_test.go#fake)

แล้วประกอบของจริงผ่าน `Modules` ตัวเดียวกับที่ service ใช้

[modules_test.go · real](./modules_test.go#real)

กฎห้าม import กันเขียนเป็น test ได้ จะได้ไม่ต้องพึ่งความจำตอน review

[modules_test.go · arch](./modules_test.go#arch)
