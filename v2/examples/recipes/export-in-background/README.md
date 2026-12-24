---
title: Export ไฟล์ใหญ่เบื้องหลัง แล้วค่อยให้ลิงก์ดาวน์โหลด
summary: กด export แล้วได้คำตอบทันที ดูความคืบหน้าและยกเลิกได้ เสร็จแล้วได้ลิงก์อายุ 15 นาทีที่เจ้าของเท่านั้นขอได้
group: jobs
tags: [export, csv, ดาวน์โหลด, งานเบื้องหลัง, background job, 202 Accepted, polling, progress, ยกเลิก, cancel, presigned url, gateway timeout, 504, เจ้าของเท่านั้น]
uses: [core.RegisterJob, core.JobRunner.Trigger, core.JobRunner.Run, core.JobRunner.Cancel, core.TriggerOptions, core.NewCSVWriter, core.IStorage.PresignGet, repository.Repo.FindInBatches]
related: [jobs-operations, jobs-store, storage-presign, csv]
---

ผู้ใช้กด export ออเดอร์ทั้งปี ถ้าทำใน request เลย หน้าจอจะหมุนจน proxy ตัดที่ 60 วินาที ผู้ใช้กดซ้ำ
แล้ว query หนักก็รันซ้อนกันสองชุด ย้ายไปทำใน job แล้วเก็บไฟล์ไว้ใน storage แทน

| Route | ได้อะไร |
|---|---|
| `POST /exports` | 202 พร้อม `id` |
| `GET /exports/:id` | `status`, `progress`, `message` และ `download_url` เมื่อสถานะเป็น `succeeded` |
| `DELETE /exports/:id` | 202 รับคำขอยกเลิก หรือ 409 ถ้าจบไปแล้ว |

export ของคนอื่นตอบ 404 เหมือน id ที่ไม่มีอยู่

## โค้ด

### รับคำขอแล้วตอบทันที

เจ้าของอยู่ใน `By` ของ run จึงไม่ต้องมีตารางใหม่ `IdemKey` ทำให้กดซ้ำระหว่างที่ยังทำอยู่ได้ run เดิมกลับไป

[export.go · start](./export.go#start)

### สร้างไฟล์ใน job

อ่านทีละพันแถวลงไฟล์ชั่วคราวให้จบก่อน แล้วค่อยอัปโหลด

[export.go · job](./export.go#job)

### ดูสถานะ รับลิงก์ และยกเลิก

[export.go · status](./export.go#status)

## จุดที่พลาดบ่อย

- `IdemKey` ไม่มีรหัสผู้ใช้: คนที่สองที่เลือกช่วงวันเดียวกันได้ run ของคนแรกไป
- ส่ง `core.JobRun` ออก API ทั้งก้อน: มี parameter, stack trace และ log บรรทัดท้ายๆ ติดไปด้วย
- ใช้ job store ใน memory กับหลาย pod: `GET` ที่ไปลงอีก pod ตอบ 404 ต้องใช้ [store แบบ SQL](../../../docs/jobs-store.md#durable-runs-sql)
- เก็บลิงก์ลง database หรือส่งทางเมล: ลิงก์หมดอายุใน 15 นาที และใครได้ลิงก์ก็เปิดได้ ให้ sign ใหม่ทุกครั้งหลังตรวจเจ้าของ
- ไม่เช็ก `IsStopping()` ในรอบ: ผู้ใช้กดยกเลิกแล้วงานยังเดินจนจบ
- ไม่ลบไฟล์เก่า: ไฟล์ export มีข้อมูลลูกค้า ตั้ง lifecycle rule ให้ prefix `exports/` หมดอายุ หรือใช้ job [เก็บกวาด](../../../docs/storage-patterns.md#cleaning-up)

ถ้าไฟล์เล็กพอที่จะเสร็จในไม่กี่วินาที ส่งกลับใน request เดียวง่ายกว่า ดู [นำเข้าและส่งออก CSV](../csv-import-export/README.md)

## ทดสอบ

[export_test.go · flow](./export_test.go#flow)

[export_test.go · owner](./export_test.go#owner)

[export_test.go · cancel](./export_test.go#cancel)
