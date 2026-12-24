---
title: ให้ AI จัดหมวดข้อความ แล้วได้คำตอบเป็น struct
summary: ส่ง ticket ให้ LLM จัดหมวดเป็น Go struct ที่ตรวจแล้ว จำกัดค่าใช้จ่ายต่อวัน และยังทำงานได้เมื่อ AI ปิดหรือล่ม
group: external
tags: [AI, LLM, structured output, JSON schema, classify, extract, token budget, fallback, จัดหมวด, ค่าใช้จ่าย AI]
uses: [llm.New, llm.Typed.Result, core.LLM, core.ILLM.Enabled, core.Remember, core.ICache.Incr, core.NewMemoryLLM, core.QueueLLMReply]
related: [ai-typed, ai-testing, ai-patterns, ai-setup]
---

ทีม support อยากให้ ticket ถูกจัดหมวดเองก่อนถึงมือคน ถ้าขอเป็นข้อความแล้ว parse เอง วันหนึ่ง model จะตอบว่า "ได้เลยครับ หมวดคือ…"
แล้วระบบพัง ใช้ `llm.New[T]` ให้ schema มาจาก struct แล้วเตรียมคำตอบสำรองไว้ เพราะ ticket ต้องเข้าระบบได้แม้วันที่ model ล่ม

## โค้ด

### รูปร่างคำตอบ และกฎที่ schema บอกไม่ได้
`Valid` ถูกเรียกให้เองทุกครั้งเมื่อ context เป็น `core.IContext`

[triage.go · schema](./triage.go#schema)

### ถาม โดยมีเพดานทุกด้าน
จำกัดความยาวขาเข้า จำนวน token ขาออก เวลา และยอดรวมต่อวัน

[triage.go · triage](./triage.go#triage)

### คำตอบสำรอง

[triage.go · fallback](./triage.go#fallback)

เรียก `Sort` จาก [job](../../../docs/jobs.md) หลังบันทึก ticket แล้ว การเลือก provider และ key อยู่ใน [AI setup](../../../docs/ai-setup.md)

## จุดที่พลาดบ่อย
- เชื่อว่า `enum` ใน schema กันค่าแปลกได้เสมอ: ขึ้นกับ provider ตรวจซ้ำใน `Valid` ก่อนเอาไปใช้ใน `switch` หรือบันทึก
- ต่อข้อความของลูกค้าเข้ากับ system prompt: ลูกค้าเขียนคำสั่งให้ model ได้ และ prompt cache ไม่ติดเพราะ prompt เปลี่ยนทุกครั้ง
- ให้คำตอบของ model สั่งงานตรงๆ เช่น คืนเงินเมื่อ `urgent`: ข้อความใน ticket หลอก model ได้ ใช้ผลเพื่อเรียงคิวให้คน ไม่ใช่เพื่ออนุมัติ
- log error ทั้งก้อน: ตอนที่คำตอบไม่ใช่ JSON ข้อความ error มีคำตอบดิบติดมาด้วย ซึ่งอาจมีข้อมูลลูกค้า log แค่ code
- ตั้ง `MaxTokens` น้อยเกินไป: JSON ขาดครึ่งแล้ว parse ไม่ผ่าน จ่ายเงินแต่ไม่ได้คำตอบ และยอดนี้ไม่อยู่ใน `Result().Usage`
- ไม่มี cache: ตัวนับงบคืน 0 เสมอ เพดานรายวันจึงไม่มีผล ให้ตั้งเพดานที่ provider ไว้ด้วย
- ไม่เก็บ `source`: วันที่ key หมดอายุ ทุก ticket ใช้กฎสำรองไปเงียบๆ โดยไม่มีใครรู้

## ทดสอบ
`core.NewMemoryLLM` คืนคำตอบที่เตรียมไว้ จึงทดสอบกรณีที่ model ตอบแย่ได้โดยไม่ต้องมี key

[triage_test.go · ai](./triage_test.go#ai)

[triage_test.go · fallback](./triage_test.go#fallback)

[triage_test.go · budget](./triage_test.go#budget)
