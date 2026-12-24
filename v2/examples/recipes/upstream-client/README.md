---
title: เขียน client เรียก API ของระบบอื่น
summary: client แบบมี type ที่มี timeout ต่อครั้ง retry เฉพาะที่ปลอดภัย และแปลง error ของเขาเป็นของเรา
group: external
tags: [http client, requester, timeout, retry, Idempotency-Key, SetError, Retry-After, error mapping, httptest, เรียก API ภายนอก]
uses: [core.Requester, core.IRequester.Send, core.Retry, core.RetryPolicy, core.RetryStop, core.Error.WithRetryAfter, core.IContext.NewError]
related: [requester, external-services, service-errors, error-handling]
---

ระบบขนส่งมี API สองตัว: ถามสถานะพัสดุ กับสร้างพัสดุ เรียกตรงๆ ใช้เวลาห้านาที แต่ใน production จะเจอปลายทางที่ช้า ตอบ 429 ตอบ 502
หรือตอบ 200 พร้อมหน้า maintenance ถ้าไม่จัดการในที่เดียว ทุก handler จะเดาเองว่าแต่ละแบบแปลว่าอะไร และผู้ใช้จะเห็น error ของบริษัทอื่น

## โค้ด

### error ที่ผู้เรียกของเราเห็น

[carrier.go · errors](./carrier.go#errors)

### method ที่เปิดให้เรียก
ไฟล์นี้เป็นที่เดียวที่รู้ path, header และรูปร่าง JSON ของเขา ข้างนอกเห็นแค่ `Parcel`

[carrier.go · calls](./carrier.go#calls)

### ส่ง, timeout และ retry

[carrier.go · send](./carrier.go#send)

### แปลงผลเป็นของเรา

[carrier.go · map](./carrier.go#map)

## จุดที่พลาดบ่อย
- retry `POST` ที่ไม่มี `Idempotency-Key`: ครั้งแรกอาจสำเร็จแล้วแต่คำตอบหายระหว่างทาง ครั้งที่สองจึงได้พัสดุสองใบ
- สร้าง key ใหม่ทุกครั้งที่ลอง: เท่ากับไม่มี key ใช้ id ของงาน เช่น order id
- `core.Retry` ไม่ลองใหม่เมื่อ timeout: error ที่มาจาก `context.DeadlineExceeded` หยุดทันที ถ้าต้องการลองซ้ำ ให้คืน error ของเราเองที่ไม่ได้ห่อตัวนั้น
- ส่ง `Retry-After` ให้ `core.Retry` โดยไม่จำกัด: มันรอตามนั้นทั้งหมดโดยไม่สน `Max` ปลายทางบอก 3600 ผู้ใช้ก็รอหนึ่งชั่วโมง
- ตั้ง `HTTP_RETRY_COUNT` พร้อมกับ `core.Retry`: จำนวนครั้งคูณกัน 3 x 3 กลายเป็น 9 เลือกชั้นเดียว
- เช็กแค่ status: 200 ที่ไม่มีข้อมูลทำให้ struct ว่างไหลต่อไป ต้องเช็ก field ที่ต้องมี
- ส่ง 401 ของเขาต่อให้ผู้ใช้: frontend เข้าใจว่า session หมดอายุแล้วพาไปหน้า login ทั้งที่ API key ของเราผิด
- เรียกข้างใน `DBTransaction`: ล็อกถูกถือไว้ตลอดเวลาที่ปลายทางคิด

## ทดสอบ
ใช้ `httptest` แทนการ mock `IRequester` เพื่อให้ header, JSON และ status ถูกตรวจจริง ตารางนี้คือสัญญาว่าทุกทางจบที่ error ของเรา

[carrier_test.go · fake](./carrier_test.go#fake)

[carrier_test.go · outcomes](./carrier_test.go#outcomes)
