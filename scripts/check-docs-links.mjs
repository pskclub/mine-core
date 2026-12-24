// ตรวจลิงก์ภายในของเว็บที่ build แล้ว (docs/.vitepress/dist) ทุกหน้า รวมเมนูและ #หัวข้อ
// และตรวจว่าทุกหน้าของ v2 อยู่ในเมนู
//
// VitePress เช็คให้เฉพาะลิงก์ใน markdown และไม่ดูว่า #หัวข้อ มีจริงไหม ลิงก์ในเมนูที่ชี้ไป
// หน้าที่ไม่เคยเขียนจึงหลุดขึ้นเว็บมาได้นานโดยไม่มีใครรู้

import {existsSync} from 'node:fs'
import {readFile, readdir} from 'node:fs/promises'
import {dirname, join, relative} from 'node:path'
import {fileURLToPath} from 'node:url'

import {BASE} from './site.mjs'

const dist = join(dirname(fileURLToPath(import.meta.url)), '..', 'docs', '.vitepress', 'dist')
const SKIP = /^\/assets\//
const base = BASE.replace(/\/$/, '')

const files = (await readdir(dist, {recursive: true}))
  .filter((f) => f.endsWith('.html'))

const pages = new Map()
for (const file of files) {
  const html = await readFile(join(dist, file), 'utf8')
  pages.set(`/${relative('.', file)}`, {
    ids: new Set([...html.matchAll(/ id="([^"]+)"/g)].map((m) => m[1])),
    links: new Set([...html.matchAll(/<a [^>]*?href="([^"]+)"/g)].map((m) => m[1].replaceAll('&amp;', '&'))),
  })
}

const resolve = (path) =>
  path.endsWith('/') ? `${path}index.html` : /\.\w+$/.test(path) ? path : `${path}.html`

const broken = new Map()
for (const [page, {links}] of pages) {
  for (const link of links) {
    const url = new URL(link, `https://docs.local${page}`)
    if (url.host !== 'docs.local') continue

    // เว็บเปิดที่ /mine-core/ ลิงก์ที่ขึ้นต้นด้วย / แต่ไม่มี base ใช้ได้ในเครื่องแล้วไปเสียบน GitHub Pages
    const full = decodeURIComponent(url.pathname)
    const absolute = link.startsWith('/')
    if (absolute && !full.startsWith(`${base}/`)) {
      broken.set(`${full} — ไม่มี ${base} นำหน้า`, [page])
      continue
    }
    const path = absolute ? full.slice(base.length) : full
    if (SKIP.test(path)) continue
    const target = pages.get(resolve(path))
    const hash = decodeURIComponent(url.hash.slice(1))

    const reason = !target
      ? existsSync(join(dist, path)) && !path.endsWith('/') ? null : 'ไม่มีหน้านี้'
      : hash && hash !== 'VPContent' && !target.ids.has(hash) ? 'ไม่มีหัวข้อนี้ในหน้า' : null

    if (!reason) continue
    const key = `${path}${hash ? `#${hash}` : ''} — ${reason}`
    broken.set(key, [...(broken.get(key) ?? []), page])
  }
}

// หน้า v2 ที่ลืมใส่เมนู: คนหาเจอได้ทางเดียวคือค้นหา ถ้ารู้ว่าต้องค้นคำไหน
const inMenu = new Set([...pages.get('/v2/index.html').links].map((l) => l.replace(base, '')))
const missing = [...pages.keys()].filter(
  (page) => page.startsWith('/v2/') && page !== '/v2/index.html' &&
    !inMenu.has(page.replace(/(index)?\.html$/, '')),
)
if (missing.length) {
  console.error(`\nหน้าที่ไม่อยู่ในเมนู (docs/.vitepress/sidebar-v2.ts):\n  ${missing.join('\n  ')}`)
  process.exitCode = 1
}

if (broken.size) {
  console.error(`\nลิงก์เสีย ${broken.size} ปลายทาง:`)
  for (const [target, from] of broken) {
    console.error(`  ${target}\n    จาก ${from[0]}${from.length > 1 ? ` และอีก ${from.length - 1} หน้า` : ''}`)
  }
  process.exit(1)
}
if (!missing.length) console.log(`ลิงก์ภายในใช้ได้ครบ และทุกหน้าของ v2 อยู่ในเมนู (${pages.size} หน้า)`)
