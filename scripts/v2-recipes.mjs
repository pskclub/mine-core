// หน้า "ตัวอย่างงานจริง" (/v2/recipes/) มาจาก v2/examples/recipes/<slug>/ หนึ่งโฟลเดอร์ต่อหนึ่งหน้า
// README.md คือเนื้อหา ไฟล์ .go คือโค้ดที่คอมไพล์และมี test จริง จึงไม่มีโค้ดไหนในหน้าเหล่านี้ที่พิมพ์เอง
//
// เพิ่มเรื่องใหม่: สร้างโฟลเดอร์ตามรูปเดียวกัน แล้วหน้าเว็บ เมนู ช่องค้น ลิงก์จากคู่มือ และไฟล์สำหรับ AI
// จะตามมาเอง

import {readFileSync, readdirSync} from 'node:fs'
import {mkdir, writeFile} from 'node:fs/promises'
import {dirname, join} from 'node:path'
import {fileURLToPath} from 'node:url'

import {fromRepo} from './markdown.mjs'
import {REPO} from './site.mjs'
import {pageOfFile} from './v2-api.mjs'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
export const recipesDir = join(root, 'v2', 'examples', 'recipes')
const REPO_TREE = `${REPO}/tree/master/v2/examples/recipes`
const SNIPPETS = '@/v2/_examples-src/recipes'

// ลำดับกลุ่มคือลำดับในเมนูและในหน้ารวม
export const GROUPS = {
  api: 'สร้าง API',
  auth: 'ล็อกอินและสิทธิ์',
  data: 'ฐานข้อมูล',
  jobs: 'งานเบื้องหลัง',
  external: 'เชื่อมกับระบบอื่น',
  service: 'ประกอบเป็น service',
}

const list = (value) => value.replace(/^\[|\]$/g, '').split(',').map((s) => s.trim()).filter(Boolean)

const read = (slug) => {
  const text = fromRepo(readFileSync(join(recipesDir, slug, 'README.md'), 'utf8'))
  const [, front, body] = text.match(/^---\n([\s\S]*?)\n---\n([\s\S]*)$/) ?? []
  if (!front) throw new Error(`recipes/${slug}/README.md ไม่มี frontmatter`)
  const meta = Object.fromEntries(
    front.split('\n').map((line) => line.match(/^(\w+): *(.*?)(?: +#.*)?$/)).filter(Boolean).map(([, k, v]) => [k, v]),
  )
  if (!GROUPS[meta.group]) throw new Error(`recipes/${slug}: ไม่รู้จัก group "${meta.group}"`)
  const files = readdirSync(join(recipesDir, slug), {recursive: true})
    .filter((f) => f.endsWith('.go') || f.endsWith('.env.example'))
    // โค้ดก่อน test และไฟล์ที่อยู่ตื้นก่อน
    .sort((a, b) => a.endsWith('_test.go') - b.endsWith('_test.go') || a.split('/').length - b.split('/').length || a.localeCompare(b))
  return {
    slug, body, files, title: meta.title, summary: meta.summary, group: meta.group,
    tags: list(meta.tags), uses: list(meta.uses), related: list(meta.related),
  }
}

const order = Object.keys(GROUPS)
// งานที่แทบทุก service ต้องทำ ขึ้นก่อนในหมวดของตัวเอง ที่เหลือเรียงตามชื่อ
const FIRST = [
  'crud-resource', 'list-search-filter', 'file-upload', 'owned-by-me', 'login-jwt', 'permissions',
  'stock-transaction', 'unique-violation', 'nightly-report', 'finish-after-response', 'upstream-client', 'helpdesk', 'testkit',
]
const rank = (r) => (FIRST.includes(r.slug) ? FIRST.indexOf(r.slug) : FIRST.length)
export const RECIPES = readdirSync(recipesDir, {withFileTypes: true})
  .filter((d) => d.isDirectory())
  .map((d) => read(d.name))
  .sort((a, b) => order.indexOf(a.group) - order.indexOf(b.group) || rank(a) - rank(b) || a.title.localeCompare(b.title, 'th'))

/** หลายไฟล์เกินกว่าจะใส่ท้ายหน้าได้ แยกไปอยู่หน้าของตัวเอง */
const isBig = (r) => r.files.length > 6

export const recipesSidebar = () => ({
  text: 'ตัวอย่างงานจริง',
  collapsed: true,
  items: [
    {text: 'หน้ารวม', link: '/v2/recipes/'},
    ...order.map((group) => ({
      text: GROUPS[group],
      collapsed: true,
      items: RECIPES.filter((r) => r.group === group).flatMap((r) => [
        {text: r.title, link: `/v2/recipes/${r.slug}`},
        ...(isBig(r) ? [{text: `โค้ดทั้งหมดของ ${r.slug}`, link: `/v2/recipes/${r.slug}-source`}] : []),
      ]),
    })),
  ],
})

/** ท้ายหน้าคู่มือ: เรื่องนี้ใช้จริงที่ไหนบ้าง อ่านกลับจาก related ของแต่ละ recipe */
export const recipesFor = (page) => {
  const found = RECIPES.filter((r) => r.related.includes(page)).slice(0, 6)
  if (!found.length) return ''
  const links = found.map((r) => `- [${r.title}](./recipes/${r.slug}.md): ${r.summary}`)
  return `\n\n## ตัวอย่างงานจริงที่ใช้เรื่องนี้ {#real-examples}\n\n${links.join('\n')}\n`
}

const REGION = /^[ \t]*\/\/ #(?:end)?region .*\n/gm
const source = (r, file) => readFileSync(join(recipesDir, r.slug, file), 'utf8').replace(REGION, '').replace(/\n{3,}/g, '\n\n').trimEnd()
const lang = (file) => (file.endsWith('.go') ? 'go' : 'ini')
const fence = (r, file) => `\`\`\`${lang(file)} [${file}]\n${source(r, file)}\n\`\`\``

const rewrite = (r) =>
  r.body
    .replace(/^<<< \.\/(\S+)(.*)$/gm, (_, path, rest) => `<<< ${SNIPPETS}/${r.slug}/${path}${rest}`)
    .replace(/\]\(\.\.\/\.\.\/\.\.\/docs\/([\w-]+\.md)/g, '](../$1')
    .replace(/\]\(\.\.\/([\w-]+)\/README\.md/g, '](./$1.md')

/** `repository.Repo.Updates` -> ลิงก์ไปหน้า API ถ้าหาเจอ */
const apiLink = (api, use) => {
  const [pkgName, name, member] = use.split('.')
  const pkg = api.packages.find((p) => p.name === pkgName)
  const symbol = pkg?.symbols.find((s) => s.kind !== 'method' && (s.names ?? [s.name]).includes(name))
  const page = symbol && pageOfFile(symbol.file)
  if (!page) throw new Error(`recipe อ้าง ${use} ใน uses แต่ไม่มีใน API ของ v2`)
  const known = !member || pkg.symbols.some((s) => s.recv === name && s.name === member)
  return `[\`${use}\`](../api/${page.slug}.md#${name}${member && known ? `.${member}` : ''})`
}

/** รายการเดียวกับที่ RecipeFinder วาด ในรูป markdown สำหรับไฟล์ที่ AI อ่าน (scripts/build-ai-files.mjs) */
export const recipeList = (link) => order.map((group) =>
  `## ${GROUPS[group]}\n\n${RECIPES.filter((r) => r.group === group)
    .map((r) => `- [${r.title}](${link(r.slug)}): ${r.summary}`).join('\n')}`).join('\n\n')

const recipePage = (r, api, titles) => `---
description: ${JSON.stringify(r.summary)}
---

# ${r.title}

${r.summary}

${rewrite(r).trim()}

## โค้ดทั้งหมด {#full-code}

${isBig(r)
  ? `มี ${r.files.length} ไฟล์ อ่านรวดเดียวได้ที่ [โค้ดทั้งหมดของ ${r.slug}](./${r.slug}-source.md)`
  : `คัดลอกไปวางแล้วเปลี่ยนชื่อ package ได้เลย\n\n::: code-group\n\n${r.files.map((f) => fence(r, f)).join('\n\n')}\n\n:::`}

รัน test ชุดนี้เองได้จาก[โฟลเดอร์ใน repo](${REPO_TREE}/${r.slug})

\`\`\`sh
git clone https://github.com/pskclub/mine-core.git && cd mine-core/v2
go test ./examples/recipes/${r.slug}/...
\`\`\`

## อ่านต่อ {#read-next}

- **คู่มือ:** ${r.related.map((p) => `[${titles.get(p)}](../${p}.md)`).join(', ')}
- **API ที่ใช้:** ${r.uses.map((u) => apiLink(api, u)).join(', ')}
`

const sourcePage = (r) => `---
description: ${JSON.stringify(`โค้ดครบทุกไฟล์ของ ${r.title}`)}
search: false
outline: 2
---

# โค้ดทั้งหมดของ ${r.slug}

ทุกไฟล์ของ [${r.title}](./${r.slug}.md) เรียงจากนอกเข้าใน คอมไพล์และผ่าน test ชุดเดียวกับใน repo

${r.files.map((f) => `## ${f} {#${f.replace(/\W+/g, '-')}}\n\n\`\`\`${lang(f)}\n${source(r, f)}\n\`\`\``).join('\n\n')}
`

const indexPage = () => `---
title: ตัวอย่างงานจริง
description: โค้ดที่คัดลอกไปใช้ได้ของงานที่ service เจอซ้ำๆ ทุกเรื่องคอมไพล์และมี test
search: false
aside: false
recipes: ${JSON.stringify(RECIPES.map(({slug, title, summary, group, tags, uses}) => ({slug, title, summary, group, tags, uses})))}
groups: ${JSON.stringify(GROUPS)}
---

# ตัวอย่างงานจริง

โค้ดของงานที่ service เจอซ้ำๆ พร้อมจุดที่คนพลาดบ่อย ทั้ง ${RECIPES.length} เรื่องคอมไพล์และมี test ในทุก release
อยากเห็นทุกอย่างประกอบกันเป็น service เดียว เริ่มที่ [helpdesk](./helpdesk.md)

<RecipeFinder />
`

export const writeRecipePages = async ({api, docsDir, outDir}) => {
  const dir = join(outDir, 'recipes')
  await mkdir(dir, {recursive: true})
  const titles = new Map(
    readdirSync(docsDir).filter((f) => f.endsWith('.md')).map((f) => [
      f.replace(/\.md$/, ''),
      readFileSync(join(docsDir, f), 'utf8').match(/^# (.+?)(?: \{#.*)?$/m)?.[1] ?? f,
    ]),
  )
  for (const r of RECIPES) {
    for (const p of r.related) if (!titles.has(p)) throw new Error(`recipes/${r.slug}: ไม่มีหน้า ${p} ใน v2/docs`)
    await writeFile(join(dir, `${r.slug}.md`), recipePage(r, api, titles))
    if (isBig(r)) await writeFile(join(dir, `${r.slug}-source.md`), sourcePage(r))
  }
  await writeFile(join(dir, 'index.md'), indexPage())
  return RECIPES.length
}
