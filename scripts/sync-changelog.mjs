// หน้า changelog บนเว็บ สร้างจาก git tag ของ repo นี้ทุกครั้งที่ build (scripts/changelog.mjs)
//
// ต้องรันหลัง sync-v2-docs.mjs เพราะตัวนั้นลบ docs/v2 ทิ้งก่อนเขียนใหม่
//
// ตรงนี้ทำแค่ปรับหัวข้อให้ลิงก์ถึงได้ ตัวเลือกรุ่นและการจัดกลุ่มอยู่ที่ docs/.vitepress/lib/changelog.ts

import {writeFile} from 'node:fs/promises'
import {join} from 'node:path'

import {build} from './changelog.mjs'
import {MODULE, SITE, root} from './site.mjs'

// v2.4.0 -> v2-4-0: จุดใน id ใช้กับ querySelector ตรงๆ ไม่ได้
const id = (tag) => tag.replaceAll('.', '-')

const page = (text) => `---
title: Changelog
description: สิ่งที่เปลี่ยนใน mine-core v2 ทุกรุ่น และสิ่งที่ต้องแก้ก่อนอัป
outline: [2, 2]
editLink: false
lastUpdated: false
search: intro
---

# Changelog

ทุกรุ่นของ \`${MODULE}\` รุ่นที่ต้องแก้โค้ดตามมีหัวข้อ **ต้องแก้ก่อนอัป** ส่วน **พฤติกรรมที่เปลี่ยน** คือสิ่งที่ compile ผ่านแต่ทำงานต่างจากเดิม

ย้ายมาจาก v1 ให้เริ่มที่ [Migration from v1](./migration-v1.md)

${text
  // ลิงก์มาที่เว็บนี้เอง ทำเป็นลิงก์ภายในเพื่อให้ check-docs-links ตรวจได้
  .replaceAll(`](${SITE}/`, '](/')
  // ### [v2.4.0](compare/v2.3.0...v2.4.0) (2026-12-06)  ->  หัวข้อสั้น กับบรรทัดวันที่
  .replace(
    /^### \[(v[\d.]+)\]\((\S+\/compare\/(v[\d.]+)\.\.\.\S+)\) \(([\d-]+)\)$/gm,
    (_, tag, url, prev, date) => `### ${tag} {#${id(tag)}}\n\n${date} · [เทียบกับ ${prev}](${url})`,
  )
  .replace(/^### (v[\d.]+) \(([\d-]+)\)$/gm, (_, tag, date) => `### ${tag} {#${id(tag)}}\n\n${date} · รุ่นแรก`)
  .replace(/^## (v[\d.]+)$/gm, (_, minor) => `## ${minor} {#${id(minor)}}`)}`

await writeFile(join(root, 'docs', 'v2', 'changelog.md'), page(await build()))
console.log('synced changelog -> docs/v2/changelog.md')
