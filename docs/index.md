---
layout: home

hero:
  name: mine-core
  text: Go framework สำหรับเขียน backend
  tagline: HTTP, ฐานข้อมูล, cache, queue, job, log และ error ใช้ผ่าน context เดียว ทุกตัวมีแบบ in-memory เขียน test ได้โดยไม่ต้อง mock
  actions:
    - theme: brand
      text: เริ่มใช้งาน
      link: /v2/getting-started
    - theme: alt
      text: ตัวอย่างงานจริง
      link: /v2/recipes/
    - theme: alt
      text: ให้ AI ช่วยเขียน
      link: /v2/use-with-ai

features:
  - icon: <svg viewBox="0 0 24 24"><path d="M4 7h11M4 12h16M4 17h8"/><circle cx="18" cy="7" r="2"/><circle cx="15" cy="17" r="2"/></svg>
    title: HTTP และ validation
    details: รับ request ตรวจค่า แล้วคืน error ที่บอกได้ว่า field ไหนผิด
    link: /v2/http
  - icon: <svg viewBox="0 0 24 24"><ellipse cx="12" cy="6" rx="7" ry="3"/><path d="M5 6v12c0 1.7 3.1 3 7 3s7-1.3 7-3V6M5 12c0 1.7 3.1 3 7 3s7-1.3 7-3"/></svg>
    title: ฐานข้อมูล
    details: repository ที่ผูก type ให้แล้ว พร้อมแบ่งหน้าและ transaction
    link: /v2/repository
  - icon: <svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg>
    title: Job และ cron
    details: สั่งงานให้ทำทีหลังหรือตามเวลา ดูสถานะและ log ของแต่ละรอบได้
    link: /v2/jobs
  - icon: <svg viewBox="0 0 24 24"><rect x="5" y="11" width="14" height="9" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/></svg>
    title: ล็อกอินและสิทธิ์
    details: กำหนดว่า route ไหนต้องล็อกอิน และใครใช้ได้บ้าง
    link: /v2/auth
  - icon: <svg viewBox="0 0 24 24"><path d="m4 12 5 5L20 6"/></svg>
    title: Test
    details: ทดสอบได้ตั้งแต่ function เดียวไปจนถึงทั้ง service
    link: /v2/testing
  - icon: <svg viewBox="0 0 24 24"><circle cx="11" cy="11" r="6"/><path d="m20 20-4.5-4.5M11 8.5v3M11 14h.01"/></svg>
    title: แก้ปัญหาตามอาการ
    details: เริ่มจากสิ่งที่เห็น เช่น job ค้างหรือได้ 401 แล้วไปถึงต้นเหตุ
    link: /v2/troubleshooting
---

## เริ่มใช้งาน

ต้องใช้ Go 1.27 ขึ้นไป เพิ่มลงใน service ที่มีอยู่แล้ว หรือเริ่มจาก[โครงสำเร็จรูป](https://github.com/pskclub/mine-core-template)ที่มี module, migration, test และ CI ครบ

::: code-group

```sh [เพิ่มใน service เดิม]
go get github.com/pskclub/mine-core/v2
```

```sh [เริ่ม service ใหม่]
go run golang.org/x/tools/cmd/gonew@latest github.com/pskclub/mine-core-template github.com/acme/orders
```

:::

## หยิบงานจริงไปแก้ต่อ

โค้ดครบทั้งเรื่องพร้อม test และจุดที่คนพลาดบ่อย [ดูทั้งหมด](/v2/recipes/)

<div class="task-list">

- [**สร้าง ดู แก้ ลบ** resource ครบชุดพร้อม validation และแบ่งหน้า](/v2/recipes/crud-resource)
- [**ตัดสต็อกไม่ให้ติดลบ** แม้มีคนซื้อพร้อมกัน แล้วส่งเมลหลัง commit](/v2/recipes/stock-transaction)
- [**ล็อกอินด้วย JWT** ต่ออายุ และเพิกถอนได้](/v2/recipes/login-jwt)
- [**รายงานทุกคืน** ตามเวลาไทย รันซ้ำและสั่งย้อนหลังได้](/v2/recipes/nightly-report)
- [**รับไฟล์แนบ** ตรวจชนิดจริง เก็บแบบ private](/v2/recipes/file-upload)
- [**service เต็มตัว** API, worker, ไฟล์, เมล และ test](/v2/recipes/helpdesk)

</div>

## ให้ AI เขียนให้ถูกตั้งแต่ครั้งแรก

AI มักเดา API จาก Echo หรือ Gin ติดตั้งไฟล์นี้ใน service ครั้งเดียว แล้วสั่งงานได้เลย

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

ตัวอย่างคำสั่งและวิธีใช้กับแชตอยู่ใน [ใช้กับ AI](/v2/use-with-ai)

## ใช้ v1 อยู่

เว็บนี้เป็นเอกสารของ v2 (`github.com/pskclub/mine-core/v2`) ส่วน v1 แก้เฉพาะเรื่องสำคัญแล้ว
ย้ายทีละ service ให้จบ ไม่ผสมสองเวอร์ชันใน service เดียว ดู[ลำดับการย้าย](/v2/migration-v1)
