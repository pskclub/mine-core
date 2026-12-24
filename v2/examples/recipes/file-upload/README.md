---
title: รับไฟล์แนบผ่าน API ตรวจชนิดจริง แล้วให้ลิงก์ที่หมดอายุ
summary: อัปโหลดรูปหรือ PDF ขนาดไม่กี่ MB ด้วย multipart ตรวจชนิดจากเนื้อไฟล์ เก็บแบบ private และตอบลิงก์ดาวน์โหลดชั่วคราว
group: api
tags: [upload, อัปโหลดไฟล์, multipart, FormFile, แนบไฟล์, รูปโปรไฟล์, PDF, ตรวจชนิดไฟล์, content type, จำกัดขนาดไฟล์, "413"]
uses: [core.IHTTPContext, core.BodyLimit, core.IStorage.Put, core.StoragePutOptions, core.IStorage.PresignGet, utils.NewUUID]
related: [storage-upload, storage, http]
---

ใช้กับไฟล์เล็กที่ผู้ใช้แนบมากับฟอร์ม เช่น รูปโปรไฟล์ สลิป หรือใบเสร็จ ถ้าไฟล์ใหญ่หลายสิบ MB ให้
[browser ส่งตรงเข้า S3](../direct-upload/README.md) แทน service จะได้ไม่ต้องรับทุก byte เอง

สิ่งที่ client ส่งมาเชื่อไม่ได้ทั้งหมด: `Content-Type`, นามสกุล และชื่อไฟล์ ไฟล์ HTML ที่ตั้งชื่อว่า `.png` จึงต้องถูกปฏิเสธ
และชื่ออย่าง `../../x` ต้องไม่กลายเป็นที่เก็บไฟล์

## โค้ด

### รับไฟล์
เพดานของทั้ง server คือ 10 MB ต่อ request `core.BodyLimit` ของ route ใช้แทนค่านั้น จะลดหรือเพิ่มก็ได้

[upload.go · routes](./upload.go#routes)

### ตรวจและเก็บ

[upload.go · save](./upload.go#save)

## จุดที่พลาดบ่อย
- อ่านหัวไฟล์เพื่อตรวจชนิดแล้วไม่ `Seek` กลับ: ไฟล์ที่เก็บจะขาด 512 byte แรกและเปิดไม่ได้
- เก็บ `URL` ลงฐานข้อมูล: ลิงก์หมดอายุใน 15 นาที เก็บ `Key` แล้วออกลิงก์ใหม่ทุกครั้งที่ตอบ
- ตั้ง `BodyLimit` เท่ากับขนาดไฟล์พอดี: ตัว form มีขนาดของมันเอง ไฟล์ที่พอดีเพดานจะถูกปฏิเสธ
- ใช้ชื่อไฟล์ของ client เป็น key: ทับไฟล์คนอื่นได้ และเดาลิงก์ได้ ชื่อเดิมเก็บไว้ใน `Attachment` เพื่อใช้ตอนดาวน์โหลดก็พอ
- รับ SVG เป็นรูป: ข้างในมี script ได้ ถ้าจำเป็นต้องรับ ให้ดาวน์โหลดอย่างเดียว อย่าเปิดในหน้าเว็บ

## ทดสอบ

[upload_test.go · helper](./upload_test.go#helper)

[upload_test.go · stored](./upload_test.go#stored)
