// หลัง vitepress build: เขียนไฟล์ที่ AI อ่านลงใน dist
//
//   <หน้า>.md         ทุกหน้าในรูป Markdown ธรรมดา โค้ดที่ดึงมาจากไฟล์อยู่ครบ ลิงก์ชี้ไปไฟล์ .md ด้วยกัน
//   llms.txt          สารบัญทุกหน้า สั้นพอให้ AI อ่านจบในครั้งเดียว (https://llmstxt.org)
//   llms-full.txt     คู่มือและตัวอย่างงานจริงรวมไฟล์เดียว
//   ai/AGENTS.md      กติกาสำหรับ AI ใน service ที่ใช้ v2 (จาก v2/ai/AGENTS.md)
//   ai/SKILL.md       AGENTS.md ในรูป skill ของ Claude
//
// build ล้มถ้าไฟล์พวกนี้ลิงก์ไปหน้าที่ไม่มี หรือมีข้อความที่หน้าตาเหมือน token หลุดเข้ามา

import {existsSync} from 'node:fs'
import {mkdir, readFile, readdir, writeFile} from 'node:fs/promises'
import {dirname, join, posix} from 'node:path'

import {v2Sidebar} from '../docs/.vitepress/sidebar-v2.ts'
import {splitFrontmatter, summaryOf, titleOf, toPlainMarkdown} from './markdown.mjs'
import {BASE, NAME, SITE, VERSION, root} from './site.mjs'
import {recipeList} from './v2-recipes.mjs'

const docsDir = join(root, 'docs')
const dist = join(docsDir, '.vitepress', 'dist')
const versionName = `${NAME} ${VERSION}`

const files = (await readdir(docsDir, {recursive: true}))
  .filter((f) => f.endsWith('.md') && !/^(\.vitepress|public)\/|_examples-src/.test(f))
  .sort()

/** /v2/http -> v2/http.md, /v2/ -> v2/index.md */
const fileOf = (path) => {
  const clean = path.replace(/^\//, '').replace(/\.(html|md)$/, '')
  return clean === '' || clean.endsWith('/') ? `${clean}index.md` : `${clean}.md`
}
const known = new Set(files)

const linkFrom = (file) => (href) => {
  if (/^([a-z]+:|#)/i.test(href)) return href
  const [path, hash = ''] = href.split('#')
  const target = path.startsWith('/') ? path : posix.join('/', posix.dirname(file), path)
  const page = fileOf(target)
  return `${SITE}/${known.has(page) ? page : target.replace(/^\//, '')}${hash && `#${hash}`}`
}

const pages = new Map()
for (const file of files) {
  const text = await readFile(join(docsDir, file), 'utf8')
  let source = text
  if (file === 'v2/recipes/index.md') source = text.replace('<RecipeFinder />', recipeList((slug) => `./${slug}.md`))
  if (file === 'index.md') {
    source = `# ${NAME}\n\n${/^ +tagline: *(.+)$/m.exec(text)?.[1] ?? ''}\n\n${splitFrontmatter(text).body}`
  }

  const pointers = file.startsWith('v2/recipes/') && !known.has(file.replace(/\.md$/, '-source.md'))
  let body = toPlainMarkdown(source, {docsDir, link: linkFrom(file), pointers})
  if (pointers) {
    // คนอ่านคำอธิบายก่อนโค้ด AI ใช้โค้ดเป็นหลัก ไฟล์เต็มจึงขึ้นก่อน แล้วคำอธิบายอ้างชื่อฟังก์ชันกลับไป
    body = body.replace(/^## โค้ด\n([\s\S]*?)^## โค้ดทั้งหมด\n([\s\S]*?)(?=^รัน test ชุดนี้)/m,
      (_, notes, code) => `## โค้ดทั้งหมด\n${code}## อธิบายโค้ด\n${notes}`)
  }
  if (file.startsWith('v2/api/') && file !== 'v2/api/index.md') {
    // ตารางสรุปบนหน้าเว็บซ้ำกับ doc comment ข้างล่าง และลิงก์ระหว่างชื่อมีไว้กด ทั้งสองอย่างกิน
    // context ของ AI ไปครึ่งไฟล์โดยไม่บอกอะไรเพิ่ม
    body = body.replace(/^\| ชื่อ \| [\s\S]*?\n\n/m, '').replace(/\[(`[^`\]]+`)\]\([^)]*\)/g, '$1')
  }
  if (file === 'v2/error-codes.md') body = body.replace(/^\|.*$/gm, (row) => row.replace(/\[([^\]]+)\]\([^)]*\)/g, '$1'))
  // ใครได้ไฟล์นี้ไปเดี่ยวๆ ต้องรู้ว่ามาจากไหนและของรุ่นไหน
  const url = `${SITE}/${file.replace(/(index)?\.md$/, '')}`
  body = body.replace(/^(# .+)$/m, `$1\n\n> ${file === 'index.md' ? NAME : versionName} · ${url}`)
  pages.set(file, {file, body, title: titleOf(text) || NAME, summary: summaryOf(text)})
  await mkdir(join(dist, dirname(file)), {recursive: true})
  await writeFile(join(dist, file), body)
}

// --- llms.txt ---------------------------------------------------------------------

// สารบัญนี้ AI อ่านทุกครั้งก่อนเริ่มงาน จึงสั้นกว่าคำอธิบายบนหน้าเว็บ
const brief = (text) => (text.length <= 110 ? text : `${text.slice(0, text.lastIndexOf(' ', 110))} …`)
const entry = (item, {short = false} = {}) => {
  const {path, under = ''} = typeof item === 'string' ? {path: item} : item
  const page = pages.get(fileOf(path))
  if (!page) throw new Error(`เมนูมี ${path} แต่ไม่มีหน้านี้`)
  // SQL กับ MongoDB ต่างก็มีหน้าชื่อ Transactions
  const title = under && !page.title.includes(under) ? `${under}: ${page.title}` : page.title
  return `- [${title}](${SITE}/${page.file})${!short && page.summary ? `: ${brief(page.summary)}` : ''}`
}
const leaves = (items, under) => items.flatMap((i) =>
  i.items ? leaves(i.items, i.text.replace(/ \(.*\)$/, '')) : [{path: i.link, under}])
const group = (name) => {
  const found = v2Sidebar.find((g) => g.text === name)
  if (!found) throw new Error(`ไม่มีหมวด "${name}" ใน sidebar-v2.ts`)
  return leaves(found.items)
}
const START = ['/v2/cheatsheet', '/v2/recipes/', '/v2/api/', '/v2/error-codes', '/v2/troubleshooting']
const GUIDES = ['เริ่มต้น', 'สร้าง service', 'ข้อมูล', 'งานเบื้องหลัง', 'เชื่อมต่อภายนอก', 'ทดสอบและดูแล']
const guides = GUIDES.map((name) => [name, group(name).filter(({path}) => !START.includes(path) && path !== '/v2/changelog')])
const recipes = group('ตัวอย่างงานจริง').map((p) => p.path).filter((p) => p !== '/v2/recipes/' && !p.endsWith('-source'))
const api = group('API reference').map((p) => p.path).filter((p) => p !== '/v2/api/')
const examples = [...known].filter((f) => /^v2\/examples\/[\w-]+\/index\.md$/.test(f))

const llms = `# mine-core

> Go backend framework (HTTP, SQL, MongoDB, cache, queue, jobs, logging, errors), MIT licensed. Language models rarely know its API, so read the pages below instead of guessing. These pages are for v2 (\`github.com/pskclub/mine-core/v2\`). v1 (no \`/v2\` in go.mod) is a different API in maintenance.

Every page is plain Markdown at the addresses below. The prose is Thai; code, names and API comments are English.
For most tasks three pages are enough: the rules, the recipe closest to the task, and the API page of anything you are unsure of.

## Start here

- [Rules for coding agents](${SITE}/ai/AGENTS.md): what to do and not to do in a v2 service, with tested code for the common cases (English)
${START.map((p) => entry(p)).join('\n')}

## Recipes: complete solutions with tests

${recipes.map((p) => entry(p)).join('\n')}

${guides.map(([name, links]) => `## Guides: ${name}\n\n${links.map((p) => entry(p, {short: true})).join('\n')}`).join('\n\n')}

## API reference: exact signatures, generated from the source

${api.map((p) => entry(p, {short: true})).join('\n')}

## Optional

- [Changelog](${SITE}/v2/changelog.md): what changed in each release, breaking changes marked
- [Everything in one file](${SITE}/llms-full.txt): the guides and recipes above, for upload or indexing
${examples.map((f) => entry(f.replace(/index\.md$/, ''))).join('\n')}
`

const agents = await readFile(join(root, 'v2', 'ai', 'AGENTS.md'), 'utf8')
const clean = (text) => text.replace(/^<!-- code: .* -->\n/gm, '')
const stamp = (text) => clean(text).replace(/^(# .+)$/m, `$1

> For ${versionName}. Newer copy: ${SITE}/ai/AGENTS.md`)

const skill = `---
name: mine-core
description: Rules, tested code and lookup addresses for mine-core v2, a Go backend framework (github.com/pskclub/mine-core/v2). Use when writing, reviewing, testing or debugging Go code in a service whose go.mod has mine-core/v2, for example an HTTP handler, validation, repository query, transaction, job, cache, queue, mail or auth, and before stating any mine-core API from memory.
---

${stamp(agents)}`

const full = [START[0], ...guides.flatMap(([, links]) => links.map((p) => p.path)), START[4], ...recipes]
  .map((p) => pages.get(fileOf(p)).body)
  .join('\n\n---\n\n')

const extra = {
  'llms.txt': llms,
  'llms-full.txt': `${full}\n`,
  'ai/AGENTS.md': stamp(agents),
  'ai/SKILL.md': skill,
}
await mkdir(join(dist, 'ai'), {recursive: true})
for (const [name, text] of Object.entries(extra)) await writeFile(join(dist, name), text)

// --- ตรวจ -------------------------------------------------------------------------

const problems = []
const all = [...[...pages.values()].map((p) => [p.file, p.body]), ...Object.entries(extra)]
const SECRET = /gh[pousr]_\w{20,}|github_pat_\w{20,}|glpat-[\w-]{10,}|AKIA[0-9A-Z]{16}|xox[abp]-\w{10,}|-----BEGIN [A-Z ]*PRIVATE KEY-----/
for (const [name, text] of all) {
  for (const [url] of text.matchAll(/https:\/\/pskclub\.github\.io\/mine-core[^\s)`"'>]*?(?=[.,]?(?:[\s)`"'>]|$))/g)) {
    const path = `/${decodeURIComponent(new URL(url).pathname).slice(BASE.length)}`
    const target = path.endsWith('/') ? `${path}index.html` : path
    if (![target, `${target}.html`].some((f) => existsSync(join(dist, f)))) problems.push(`${name}: ไม่มี ${url}`)
  }
  if (SECRET.test(text)) problems.push(`${name}: มีข้อความที่หน้าตาเหมือน token`)
}
if (problems.length) {
  console.error(`\nไฟล์สำหรับ AI มีปัญหา ${problems.length} จุด:\n  ${[...new Set(problems)].join('\n  ')}`)
  process.exit(1)
}
if (Buffer.byteLength(llms) > 45_000) console.warn(`llms.txt ใหญ่ ${llms.length} ตัวอักษรแล้ว AI หลายตัวจะอ่านได้ไม่จบ`)
const kb = (text) => `${Math.round(Buffer.byteLength(text) / 1024)} KB`
console.log(`ไฟล์สำหรับ AI: ${pages.size} หน้า .md, llms.txt ${kb(llms)}, llms-full.txt ${kb(full)}, AGENTS.md ${kb(agents)}`)
