---
title: ให้ browser อัปโหลดไฟล์ตรงเข้า S3 แล้วค่อยยืนยันกับ API
summary: รับไฟล์ใหญ่โดยที่ byte ไม่ผ่าน service แต่ยังคุมขนาด ชนิด และเจ้าของได้ครบ และเก็บกวาดไฟล์ที่ไม่มีใครยืนยันให้เอง
group: api
tags: [upload, อัปโหลดไฟล์, presigned url, presigned post, S3, MinIO, แนบไฟล์, ตรวจชนิดไฟล์, จำกัดขนาดไฟล์, ล้างไฟล์ค้าง]
uses: [core.IStorage.PresignPost, core.StoragePostOptions, core.IStorage.Copy, core.IStorage.Stat, core.ErrObjectNotFound, core.ICronjobContext.IsStopping, repository.Affected.Updates]
related: [storage-presign, storage-patterns, repository-writes, testing-jobs]
---

ฟอร์มแนบสลิปหรือเอกสารที่ไฟล์ใหญ่หลาย MB ถ้ารับผ่าน API ทุก byte จะวิ่งผ่าน service สองรอบ ทางที่ดีกว่าคือให้ browser ส่งตรงเข้า bucket
แต่การแจก presigned URL แล้วเชื่อว่า "อัปโหลดเสร็จแล้ว" ตามที่ client บอก ทำให้ได้แถวที่ไม่มีไฟล์ ไฟล์ HTML ที่อ้างว่าเป็นรูป
และไฟล์ที่ถูกสลับหลังตรวจผ่านไปแล้ว

ลำดับคือ ขอฟอร์ม → browser ส่งไฟล์เข้า bucket → ยืนยัน แถวใน database เป็น `pending` จนกว่าจะยืนยันผ่าน

## โค้ด

### 1. ออกฟอร์มที่ใช้ได้กับ key เดียว ชนิดเดียว และขนาดที่กำหนด

ใช้ `PresignPost` ไม่ใช่ `PresignPut` เพราะ policy ของ POST ให้ bucket ปฏิเสธไฟล์ใหญ่เกินเองตั้งแต่ตอนส่ง

[upload.go · start](./upload.go#start)

ฝั่ง browser ส่งทุก field ก่อน แล้วปิดท้ายด้วย `file`:

```js
const { id, url, fields } = await (await fetch('/uploads', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
  body: JSON.stringify({ filename: file.name, content_type: file.type }),
})).json()

const form = new FormData()
for (const [k, v] of Object.entries(fields)) form.append(k, v)
form.append('file', file) // must be last
const sent = await fetch(url, { method: 'POST', body: form })
if (!sent.ok) throw new Error('upload refused by the storage')

await fetch(`/uploads/${id}/confirm`, { method: 'POST', headers: { Authorization: `Bearer ${token}` } })
```

### 2. ยืนยัน: copy ก่อน แล้วตรวจตัวที่ copy

ฟอร์มยังใช้ได้อีกหลายนาทีหลังยืนยัน ไฟล์จริงจึงต้องอยู่ที่ key ใหม่ที่ client ไม่เคยได้ลายเซ็น การตรวจดูจาก byte ต้นไฟล์ ไม่ใช่ `Content-Type` ที่ client บอกมา

[upload.go · confirm](./upload.go#confirm)

### 3. ล้างอันที่ไม่มีใครยืนยัน

ลงทะเบียนเป็น job รายวัน ใครปิดหน้าไปกลางทางจะไม่ทิ้งทั้งแถวและไฟล์ค้างไว้

[upload.go · cleanup](./upload.go#cleanup)

## จุดที่พลาดบ่อย
- ใช้ `PresignPut` แล้วใส่ `Metadata` หรือ `Attachment`: ค่าหายไปเงียบๆ ตัวที่มีผลมีแค่ `ContentType`, `CacheControl`, `Public` และไม่มีทางจำกัดขนาดในลิงก์ ถ้าต้องใช้ PUT ให้ดูขนาดจาก `Stat` ตอนยืนยัน
- รับ key จาก client ตอนยืนยัน: ต้องคอยพิสูจน์ว่า key เป็นของใคร ให้รับแค่ id แล้วหา key จากแถวที่มี `owner_id` ตรงกัน
- ตรวจไฟล์ที่ key เดิมแล้วใช้ key นั้นต่อ: ฟอร์มเดิมส่งไฟล์ใหม่ทับได้จนกว่าจะหมดอายุ
- ใช้ชื่อไฟล์ของผู้ใช้เป็น key: ชื่อซ้ำจะทับกัน เก็บชื่อไว้ในแถว แล้วใส่กลับตอนดาวน์โหลดด้วย `StoragePresignOptions.Attachment`
- `file` ไม่ได้อยู่ท้ายสุดของ `FormData`: S3 ไม่อ่าน field ที่มาหลังไฟล์ คำขอจึงถูกปฏิเสธ
- ไม่ได้ตั้ง CORS ที่ bucket ให้ origin ของเว็บ: ไฟล์ขึ้นไปแล้วแต่ `fetch` ได้ error เพราะ browser ไม่ให้อ่านคำตอบ
- ลบแถวก่อนลบไฟล์ตอนเก็บกวาด: ถ้าลบไฟล์ไม่สำเร็จจะไม่มีใครรู้ key นั้นอีก

## ทดสอบ

`NewMemoryStorage` ไม่มี server ให้ POST เข้าไป test จึงเขียนไฟล์ลง key ของฟอร์มแทน browser

[upload_test.go · confirm](./upload_test.go#confirm)

policy ที่ bucket จะบังคับตรวจได้โดยไม่ต้องมี S3 เพราะการ sign ทำในเครื่องล้วนๆ

[upload_test.go · policy](./upload_test.go#policy)

[upload_test.go · cleanup](./upload_test.go#cleanup)
