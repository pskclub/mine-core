---
title: Helpdesk ทั้ง service ตั้งแต่ main.go ถึงเมลที่ส่งออก
summary: service เล็กที่ครบทุกชิ้น มี login, ticket, ไฟล์แนบ, เมลหลัง commit และงานกลางคืน รันลองได้โดยไม่ต้องมี database
group: service
tags: [service เต็ม, ตัวอย่างทั้งโปรเจกต์, โครงโปรเจกต์, project structure, module, api worker all, transaction, state machine, cron, อีเมล, helpdesk, ticket, starter, boilerplate]
uses: [core.NewModules, core.NewRunner, core.RunModules, core.NewJobRunner, jobstore.New, jobstore.NewQueue, core.DBTransaction, core.RegisterJob, core.CronIn, core.NewJWTAuth, core.App.RegisterAuth, core.App.Auth, repository.Affected.Updates, core.PageOptions.DefaultOrder, core.RateLimit, core.RegisterHealthRoutes, devtools.Mount, core.Mailer, core.IStorage.PresignGet, coretest.Serve]
related: [structure, modules, lifecycle, data-shapes, jobs-store, testing-e2e]
---

หน้าอื่นใน recipes ตอบทีละเรื่อง หน้านี้ตอบว่าทุกเรื่องวางอยู่ด้วยกันยังไง ลูกค้าเปิด ticket แนบไฟล์และตอบกลับ ทีมงานตอบแล้วลูกค้าได้เมล ใครเงียบเกิน 14 วันระบบปิดให้ตอนตีสอง

ส่วนที่มักพลาดคือรอยต่อ: เมลออกไปแล้วแต่คำตอบถูก rollback, API ที่รันคนละ process กับ worker สั่งงานไม่ได้, ticket ถูกปิดในเสี้ยววินาทีที่ลูกค้ากำลังตอบ โค้ดชุดนี้ปิดรอยต่อเหล่านั้น และมี test ยืนยันทีละข้อ

## รันลอง

```sh
cp .env.example .env
go run .
```

ตอนเป็น dev และไม่ได้ตั้ง `DB_*`, `S3_*`, `EMAIL_*` ทุกอย่างอยู่ใน memory (database เป็น sqlite) ปิด process แล้วข้อมูลหาย เมลไม่ได้ส่งออกจริง ให้ดูบรรทัด `reply mail sent` ใน log ส่วนลิงก์ไฟล์แนบจะเปิดไม่ได้จนกว่าจะตั้ง `S3_*`

```sh
API=http://localhost:8080
JSON='Content-Type: application/json'

curl -s $API/auth/register -H "$JSON" \
  -d '{"email":"somchai@example.com","full_name":"สมชาย","password":"correct-horse"}'
TOKEN=$(curl -s $API/auth/login -H "$JSON" \
  -d '{"email":"somchai@example.com","password":"correct-horse"}' | sed 's/.*"token":"\([^"]*\)".*/\1/')

# เปิด ticket แล้วเก็บ id
ID=$(curl -s $API/tickets -H "Authorization: Bearer $TOKEN" -H "$JSON" \
  -d '{"subject":"พิมพ์ใบเสร็จไม่ได้","body":"กดแล้วเงียบ"}' | sed 's/^{"id":"\([^"]*\)".*/\1/')

# ทีมงานตอบ บัญชีนี้ถูกสร้างตอน boot จาก STAFF_EMAIL และ STAFF_PASSWORD
STAFF=$(curl -s $API/auth/login -H "$JSON" \
  -d '{"email":"staff@example.com","password":"staff-password"}' | sed 's/.*"token":"\([^"]*\)".*/\1/')
curl -s $API/tickets/$ID/replies -H "Authorization: Bearer $STAFF" -H "$JSON" -d '{"body":"ลองใหม่อีกครั้งได้เลย"}'

curl -s $API/tickets/$ID/attachments -H "Authorization: Bearer $TOKEN" -F file=@.env.example
curl -s -G $API/tickets -d status=pending --data-urlencode 'q=ใบเสร็จ' -H "Authorization: Bearer $TOKEN"
```

เปิด `http://localhost:8080/_dev` เพื่อดูว่า module ไหนต่อ route, job และ cron อะไรไว้บ้าง

## ไฟล์อยู่ตรงไหน

```
helpdesk/
    main.go                        bootstrap แล้ว run
    .env.example                   config ทุกตัวพร้อมค่าสำหรับลอง
    cmd/
        bootstrap.go               config, connection, migrate, บัญชีทีมงานคนแรก
        modules.go                 ที่เดียวที่รู้จัก module ทั้งหมด
        service.go                 ประกอบ server กับ job runner แล้วเลือกตาม APP_ROLE
        service_test.go            test ทั้ง service ผ่านทางเดียวกับของจริง
    modules/
        account/                   ตาราง accounts: register, login, me
        ticket/                    ตาราง tickets, replies: กฎทั้งหมด และ cron ปิดของที่เงียบ
            ticket.module.go           ตัว module และสิ่งที่ต้องการจากข้างนอก
            ticket.http.go             route อย่างเดียว
            ticket.jobs.go             cron อย่างเดียว
            ticket.api.go              สิ่งที่ module อื่นเรียกได้
            handler/                   bind, เรียก service, render
            service/                   กฎและ transaction
            store/                     query ของสองตารางนี้
        attachment/                ตาราง attachments และไฟล์ใน storage
        notify/                    ส่งเมล ไม่มีตาราง ไม่มี route มีแต่ job
    models/                        ตารางทั้งหมด
    emsgs/                         error ของ service นี้ แยกตาม module
    middlewares/                   AuthRequire, StaffRequire
    consts/                        role และ status ที่หลาย layer ใช้ร่วมกัน
    testkit/                       ประกอบ service จริงให้ test
```

## เดินตาม request เดียว

ทีมงานยิง `POST /tickets/:id/replies` แล้วผ่านไฟล์ตามลำดับนี้

1. route บอกว่าใครเข้าได้ อ่านจบในบรรทัดเดียว

[ticket.http.go · routes](./modules/ticket/ticket.http.go#routes)

2. handler bind, เรียก service แล้ว render ไม่มีบรรทัดไหนตัดสินใจอะไร

[ticket.handler.go · reply](./modules/ticket/handler/ticket.handler.go#reply)

3. service ถือกฎและ transaction: บันทึกคำตอบ ขยับสถานะ และเข้าคิวเมล สำเร็จพร้อมกันหรือไม่เกิดเลย

[ticket.service.go · reply](./modules/ticket/service/ticket.service.go#reply)

4. store ขยับสถานะด้วย UPDATE ที่มีเงื่อนไข แล้วใช้ `Affected()` บอกว่าโดนกี่แถว

[ticket.store.go · move](./modules/ticket/store/ticket.store.go#move)

5. `ReplyAdded` เขียน run ลงตาราง `job_runs` ผ่าน `ctx` ตัวเดียวกัน จึงอยู่ใน transaction เดียวกับคำตอบ worker เห็นหลัง commit เท่านั้น

[notify.api.go · notifier](./modules/notify/notify.api.go#notifier)

6. worker หยิบ run ไปส่งเมลใน `modules/notify/service/notify.service.go` SMTP ล่มก็ลองใหม่เอง รวมไม่เกิน 5 ครั้ง คนที่กดตอบไม่ต้องรอ

## กฎการเปลี่ยนสถานะ

ตารางเดียวบอกครบว่าอะไรไปไหนได้ เช็คกฎจากค่าที่อ่านมา แล้วเขียนเฉพาะตอนที่ค่านั้นยังไม่เปลี่ยน คนที่กดพร้อมกันจึงสำเร็จคนเดียว ที่เหลือได้ 409

[ticket.service.go · transition](./modules/ticket/service/ticket.service.go#transition)

## ประกอบเข้าด้วยกัน

module ไม่ import กันเอง attachment ต้องถามว่าคนนี้เห็น ticket ไหม notify ต้องรู้ว่าจะส่งหาใคร ทั้งคู่ประกาศ interface ของตัวเอง แล้วไฟล์นี้เป็นคนส่งของจริงให้ ([Module ที่ต้องใช้กันเอง](../module-dependencies/README.md))

[modules.go · modules](./cmd/modules.go#modules)

binary เดียวรันได้สามบทบาท `api` หลาย replica คู่กับ `worker` ตัวเดียว หรือ `all` ใน process เดียวตอน dev ลำดับการปิดเป็นหน้าที่ของ [Runner](../../../docs/runner.md)

[service.go · run](./cmd/service.go#run)

## เพิ่ม module ใหม่

สมมติจะเพิ่มคะแนนความพอใจชื่อ `rating`

1. เพิ่ม struct ใน `models/models.go` และใส่ใน `All()`
2. สร้าง `modules/rating/` โดย copy `modules/attachment/` ซึ่งเป็น module ที่เล็กที่สุดที่มีทั้งตาราง, route และการถาม module อื่น
3. ประกาศสิ่งที่ต้องการจากข้างนอกใน `service/rating.deps.go` เป็น interface ที่มีเฉพาะ method ที่เรียกจริง
4. เพิ่มหนึ่งบรรทัดใน `cmd/modules.go`

route ใหม่ที่ลืมใส่ `AuthRequire` จะทำให้ `TestHelpdesk_everyRouteNeedsSignIn` ไม่ผ่านทันที เพราะ test อ่านรายชื่อจาก router ไม่ใช่จากลิสต์ที่คนต้องจำ

## ควร copy อะไรก่อน

- ขึ้น service ใหม่: `main.go`, `cmd/`, `middlewares/`, `testkit/` แล้วตามด้วย `modules/account/`
- มี service อยู่แล้วและอยากได้งานหลังบ้านที่ไม่หาย: `Build` ใน `cmd/service.go` กับ `modules/notify/`
- มีของที่เดินตามสถานะ เช่น order หรือใบลา: `#transition` กับ `#move` ข้างบน

## จุดที่พลาดบ่อย

- ใช้ queue ใน memory แล้วแยก `api` กับ `worker`: API รับคำสั่งสำเร็จ แต่ run อยู่ใน memory ของ API ที่ไม่มีใครหยิบ ต้องใช้ `jobstore` ทั้ง store และ queue
- ไม่เรียก `MountJobs` ใน role `api`: `RunModules` ลงทะเบียน job ให้เฉพาะ role ที่มี runner การตอบ ticket จะได้ `404 JOB_NOT_FOUND`
- sqlite `:memory:` โดยไม่จำกัด 1 connection: connection ที่สองคือ database เปล่าอีกก้อน ได้ `no such table` แบบสุ่ม
- ส่งเมลใน transaction: SMTP ช้าเท่าไหร่ แถวก็ถูก lock นานเท่านั้น และถ้า commit ไม่ผ่าน เมลก็เรียกกลับไม่ได้
- job ถูกส่งถึงอย่างน้อยหนึ่งครั้ง: process ที่ตายหลัง SMTP รับแล้วแต่ก่อนบันทึกผล อาจทำให้เมลซ้ำ ยอมรับได้กับการแจ้งเตือน แต่ไม่ได้กับการตัดเงิน
- role อยู่ใน token: ถอดสิทธิ์ทีมงานแล้วยังใช้ได้จนกว่า token จะหมดอายุ (12 ชั่วโมง) ถ้ารับไม่ได้ ดู [Login ด้วย JWT](../login-jwt/README.md)
- `RateLimit` ที่ใช้ cache ใน memory นับแยกต่อ replica และหลัง proxy ทุกคนมี IP เดียวกัน ก่อนขึ้นจริงให้ตั้ง `CACHE_*` และดู [IP จริงของ client](../client-ip-rate-limit/README.md)

## ทดสอบ

test ประกอบ service ด้วย `cmd.Build` ตัวเดียวกับ `main.go` ยิงผ่าน socket จริง และรอ job จาก run ของมันเองแทนการ sleep

[service_test.go · story](./cmd/service_test.go#story)

route ทุกเส้นต้อง login ยกเว้นที่ประกาศไว้

[service_test.go · auth](./cmd/service_test.go#auth)

```sh
go test ./...
TEST_DATABASE_URL="postgres://user:pass@localhost:5432/postgres?sslmode=disable" go test ./...
```

test ชุดเดียวกันผ่านทั้ง sqlite และ postgres
