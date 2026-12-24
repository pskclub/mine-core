# ใช้กับ AI

AI ส่วนใหญ่ไม่รู้จัก API ของ mine-core ถ้าไม่บอกอะไรมันจะเดาจาก Echo, Gin หรือ v1 แล้วได้โค้ดที่คอมไพล์ไม่ผ่าน
หน้านี้ทำให้มันเขียนได้ถูกตั้งแต่ครั้งแรก

<a id="install"></a>

## ติดตั้งใน service

ทำครั้งเดียวต่อ repo แล้ว commit ไฟล์ไว้ คนอื่นในทีมจะได้ผลเหมือนกัน

::: code-group

```sh [Claude Code]
mkdir -p .claude/skills/mine-core
curl -fsSL https://pskclub.github.io/mine-core/ai/SKILL.md -o .claude/skills/mine-core/SKILL.md
```

```sh [Codex, Cursor และตัวอื่น]
curl -fsSL https://pskclub.github.io/mine-core/ai/AGENTS.md -o AGENTS.mine-core.md
echo 'This service uses mine-core v2. Read AGENTS.mine-core.md before writing Go code.' >> AGENTS.md
```

:::

ในไฟล์มีกติกา โค้ดตั้งต้นของงานที่ใช้บ่อย จุดที่ AI พลาดเป็นประจำ และบอกว่าเรื่องไหนต้องไปเปิดหน้าไหน
อัปเดตเมื่อขยับเวอร์ชันของ mine-core ด้วยคำสั่งเดิม

::: tip กติกาของ service มาก่อน
ไฟล์นี้บอกให้ AI อ่าน `AGENTS.md`, `CLAUDE.md` และโค้ดที่มีอยู่ก่อน แล้วทำตามนั้นถ้าไม่ตรงกัน จึงไม่ทับแบบแผนที่ทีมตกลงกันไว้
:::

<a id="chat"></a>

## ถามผ่านแชต

ทุกหน้ามีปุ่ม **คัดลอกให้ AI** อยู่ข้างชื่อหน้า ได้เนื้อหาทั้งหน้าเป็น Markdown พร้อมโค้ด
วางลงในแชตไหนก็ได้ หรือกดเปิด Claude กับ ChatGPT จากปุ่มเดียวกัน

ถ้าแชตนั้นเปิดเว็บได้ ส่งลิงก์นี้ให้มันแทน มันจะเลือกหน้าที่ต้องอ่านเอง

```text
https://pskclub.github.io/mine-core/llms.txt
```

<a id="prompts"></a>

## สั่งงานให้ได้ผล

บอกสามอย่าง: จะทำอะไร, ใช้ตัวอย่างงานจริงเรื่องไหนเป็นต้นแบบ และรู้ได้อย่างไรว่าเสร็จ

**เพิ่ม resource ใหม่**

```text
เพิ่ม API จัดการสินค้า (products): สร้าง ดู แก้ ลบ และค้นหาพร้อมแบ่งหน้า
ทำตามแบบใน https://pskclub.github.io/mine-core/v2/recipes/crud-resource.md
แต่วางไฟล์และตั้งชื่อตาม module ที่มีอยู่แล้วใน service นี้
SKU ห้ามซ้ำ แก้ได้เฉพาะ role admin
เสร็จเมื่อ go vet ./... และ go test ./... ผ่าน และมี test ของกรณีที่ถูกปฏิเสธด้วย
```

**ทำงานตามเวลา**

```text
ทุกวันตี 1 ตามเวลาไทย สรุปยอดขายของเมื่อวานลงตาราง daily_sales
ทำตามแบบใน https://pskclub.github.io/mine-core/v2/recipes/nightly-report.md
รันซ้ำวันเดิมต้องได้ผลเดิม และสั่งย้อนหลังเป็นวันได้
```

**หาสาเหตุ**

```text
endpoint นี้ตอบ 401 ทั้งที่ส่ง token แล้ว
เริ่มจาก https://pskclub.github.io/mine-core/v2/troubleshooting.md
และ https://pskclub.github.io/mine-core/v2/error-codes.md
บอกต้นเหตุพร้อมบรรทัดในโค้ดก่อน อย่าเพิ่งแก้
```

**ตรวจโค้ดก่อนส่ง**

```text
ตรวจ diff ของ branch นี้เทียบกับ https://pskclub.github.io/mine-core/ai/AGENTS.md
บอกเฉพาะจุดที่ผิดกติกาหรือจะพังจริง พร้อมไฟล์ บรรทัด และวิธีแก้
```

**ย้ายจาก v1**

```text
วางแผนย้าย service นี้จาก mine-core v1 ไป v2
ตามลำดับใน https://pskclub.github.io/mine-core/v2/migration-v1.md
ไล่ดูว่าใช้ API ไหนของ v1 อยู่บ้าง แล้วทำเป็นรายการงานก่อน ยังไม่ต้องแก้โค้ด
```

<a id="files"></a>

## ไฟล์สำหรับเครื่องอ่าน

สร้างใหม่พร้อมเว็บทุกครั้ง จึงตรงกับเอกสารเสมอ

| ไฟล์ | มีอะไร |
|---|---|
| [`/llms.txt`](https://pskclub.github.io/mine-core/llms.txt) | สารบัญทุกหน้า บอกว่าควรเริ่มอ่านจากหน้าไหน |
| [`/llms-full.txt`](https://pskclub.github.io/mine-core/llms-full.txt) | คู่มือและตัวอย่างงานจริงของ v2 รวมไฟล์เดียว สำหรับอัปโหลดเข้า Project หรือระบบค้นหา |
| [`/ai/AGENTS.md`](https://pskclub.github.io/mine-core/ai/AGENTS.md) | กติกาและโค้ดตั้งต้นของ v2 |
| [`/ai/SKILL.md`](https://pskclub.github.io/mine-core/ai/SKILL.md) | เนื้อหาเดียวกับ AGENTS.md ในรูป skill ของ Claude |
| หน้าใดก็ได้ + `.md` | เช่น `/v2/repository.md` คือหน้า [Repository](./repository.md) ในรูป Markdown |

<a id="review"></a>

## ตรวจงานที่ AI เขียน

- [ ] `go vet ./...` และ `go test ./...` ผ่าน
- [ ] ทุก route ใหม่บอก middleware ของตัวเอง และมี test ที่ถูกปฏิเสธด้วย 401 หรือ 403
- [ ] ทุก query ที่เป็นของผู้ใช้มีเงื่อนไขเจ้าของ ทั้งตอนอ่านและตอนเขียน
- [ ] ไม่มีการส่งเมลหรือ publish ใน transaction ที่ยังไม่ commit
- [ ] เปลี่ยนตารางแล้วมี migration มาด้วย

ข้อที่ต้องดูด้วยตาเพราะเครื่องมือไม่เห็นอยู่ใน [Security Checklist](./security.md)
