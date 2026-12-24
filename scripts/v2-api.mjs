// สร้างหน้า API reference (docs/v2/api/) และหน้า error codes จาก JSON ที่ scripts/apiref/main.go
// อ่านออกมาจาก source ของ v2 ไม่มีข้อความไหนในหน้าเหล่านี้ที่ต้องแก้ด้วยมือเมื่อ library เปลี่ยน
//
// ที่ต้องแก้ด้วยมือมีสองอย่าง และ build จะบอกเองเมื่อถึงเวลา:
//   - ไฟล์ .go ใหม่ใน package core → เพิ่มใน CORE_TOPICS ว่าอยู่หน้าไหน
//   - คำอธิบาย error code → scripts/v2-error-codes.mjs

import {existsSync} from 'node:fs'
import {mkdir, readFile, readdir, writeFile} from 'node:fs/promises'
import {join} from 'node:path'

import {REPO} from './site.mjs'
import {errorCodesPage} from './v2-error-codes.mjs'

const REPO_BLOB = `${REPO}/blob/master/v2`

// core มีราว 700 สัญลักษณ์ หน้าเดียวรับไม่ไหว จึงแบ่งตามเรื่องที่คนมาหา ชื่อไฟล์ใน files
// ไม่ต้องมี .go และเรียงตามลำดับที่อยากให้อ่านในหน้า
const CORE_TOPICS = [
  {slug: 'app-context', title: 'App & Context', area: 'สร้าง service', files: ['context', 'capabilities', 'provide', 'recover']},
  {slug: 'config', title: 'Config (ENV)', area: 'สร้าง service', files: ['env']},
  {slug: 'http-server', title: 'HTTP Server', area: 'สร้าง service', files: ['http_server', 'http_middleware']},
  {slug: 'request-response', title: 'Request & Response', area: 'สร้าง service', files: ['http_context', 'validate', 'http_field_source']},
  {slug: 'auth', title: 'Auth & JWT', area: 'สร้าง service', files: ['auth', 'auth_named', 'jwt']},
  {slug: 'errors', title: 'Errors', area: 'สร้าง service', files: ['error']},
  {slug: 'runner', title: 'Runner & Modules', area: 'สร้าง service', files: ['runner', 'module']},
  {slug: 'csv', title: 'CSV', area: 'สร้าง service', files: ['csv']},
  {slug: 'database', title: 'SQL Database', area: 'ข้อมูล', files: ['database', 'db_transaction', 'database_logger', 'database_log_values', 'database_mysql']},
  {slug: 'pagination', title: 'Pagination', area: 'ข้อมูล', files: ['pagination']},
  {slug: 'mongodb', title: 'MongoDB', area: 'ข้อมูล', files: ['database_mongo', 'database_mongo_impl', 'database_mongo_logger']},
  {slug: 'cache', title: 'Cache & Lock', area: 'ข้อมูล', files: ['cache', 'cache_lock', 'cache_memory']},
  {slug: 'storage', title: 'Storage (S3)', area: 'ข้อมูล', files: ['s3', 's3_memory']},
  {slug: 'jobs', title: 'Jobs', area: 'งานเบื้องหลัง', files: ['job', 'job_context', 'job_json', 'job_registry', 'job_runner', 'job_store', 'job_queue', 'job_limiter', 'job_limiter_redis', 'job_lost', 'job_log']},
  {slug: 'job-params', title: 'Job Params', area: 'งานเบื้องหลัง', files: ['job_params_schema']},
  {slug: 'scheduler', title: 'Scheduler', area: 'งานเบื้องหลัง', files: ['cronjob']},
  {slug: 'message-queue', title: 'Message Queue', area: 'งานเบื้องหลัง', files: ['mq', 'mq_consumer', 'mq_impl', 'mq_memory']},
  {slug: 'pubsub', title: 'Pub/Sub', area: 'งานเบื้องหลัง', files: ['pubsub', 'pubsub_subscriber']},
  {slug: 'requester', title: 'Requester & Retry', area: 'เชื่อมต่อภายนอก', files: ['requester', 'retry', 'requester_log']},
  {slug: 'mail', title: 'Mail', area: 'เชื่อมต่อภายนอก', files: ['email']},
  {slug: 'push', title: 'Push (FCM)', area: 'เชื่อมต่อภายนอก', files: ['fcm']},
  {slug: 'chat', title: 'Chat', area: 'เชื่อมต่อภายนอก', files: ['chat']},
  {slug: 'ai', title: 'AI', area: 'เชื่อมต่อภายนอก', files: ['llm', 'llm_embed', 'llm_memory', 'llm_log']},
  {slug: 'logger', title: 'Logger', area: 'ดูแล service', files: ['logger', 'logger_tap', 'logger_pretty', 'logger_sql']},
  {slug: 'sentry', title: 'Sentry & Metrics', area: 'ดูแล service', files: ['sentry', 'sentry_metric', 'sentry_memory', 'sentry_gorm', 'sentry_client', 'sentry_http', 'sentry_job', 'sentry_log', 'sentry_scrub', 'sentry_stacktrace']},
  {slug: 'health', title: 'Health', area: 'ดูแล service', files: ['health']},
]

// สัญลักษณ์ที่ประกาศไว้คนละไฟล์กับเรื่องของมัน
const MOVED = {InternalServerError: 'errors'}

const PACKAGES = [
  {path: 'repository', title: 'repository', about: 'อ่านและเขียนตาราง SQL แบบมี type'},
  {path: 'mongorepo', title: 'mongorepo', about: 'อ่านและเขียน collection ของ MongoDB แบบมี type'},
  {path: 'valid', title: 'valid', about: 'กฎตรวจค่าของแต่ละ field'},
  {path: 'errmsgs', title: 'errmsgs', about: 'error กลางที่ framework ใช้ร่วมกัน'},
  {path: 'jobstore', title: 'jobstore', about: 'เก็บ run และ log ของ job ลงฐานข้อมูล'},
  {path: 'coretest', title: 'coretest', about: 'เครื่องมือเขียน test'},
  {path: 'llm', title: 'llm', about: 'คำตอบจากโมเดลที่มี type และ tool'},
  {path: 'llm/goai', title: 'llm/goai', about: 'ต่อผู้ให้บริการโมเดลจริง'},
  {path: 'llm/llmtest', title: 'llm/llmtest', about: 'ชุด test สำหรับคนเขียน driver ของโมเดลเอง'},
  {path: 'chat/slack', title: 'chat/slack', about: 'ส่งข้อความเข้า Slack'},
  {path: 'apidocs', title: 'apidocs', about: 'หน้าเอกสาร API ของ service'},
  {path: 'devtools', title: 'devtools', about: 'หน้าดูข้อมูลภายในของ service'},
  {path: 'utils', title: 'utils', about: 'ฟังก์ชันช่วยเล็กๆ'},
].map((p) => ({...p, slug: p.path.replaceAll('/', '-'), area: 'Package อื่น'}))

const PAGES = [...CORE_TOPICS.map((t) => ({...t, path: ''})), ...PACKAGES]
const AREAS = [...new Set(PAGES.map((p) => p.area))]

// ใช้ใน sidebar-v2.ts เมนูจึงมีหน้าเดียวกับที่สร้างจริงเสมอ
export const apiSidebar = () => ({
  text: 'API reference',
  collapsed: true,
  items: [
    {text: 'หน้ารวม', link: '/v2/api/'},
    ...AREAS.map((area) => ({
      text: area,
      collapsed: true,
      items: PAGES.filter((p) => p.area === area).map((p) => ({text: p.title, link: `/v2/api/${p.slug}`})),
    })),
  ],
})

/** ชื่อหน้าที่ไฟล์หนึ่งของ source อยู่ — หน้า error codes ใช้บอกว่า code มาจากเรื่องไหน */
export const pageOfFile = (file) => {
  const dir = file.includes('/') ? file.slice(0, file.lastIndexOf('/')) : ''
  const base = file.slice(dir ? dir.length + 1 : 0).replace(/\.go$/, '')
  return PAGES.find((p) => p.path === dir && (dir || p.files.includes(base)))
}

export const PAGE_ORDER = PAGES

// --- อ่านคู่มือ -------------------------------------------------------------------

const count = (text, name) => text.match(new RegExp(`\\b${name.replace('.', '\\.')}\\b`, 'g'))?.length ?? 0

/** คู่มือและ recipe ทั้งหมด พร้อมลิงก์จากหน้าใน api/ */
const readGuides = async (docsDir, recipesDir, outDir) => {
  const guides = []
  // หน้าที่เอ่ยชื่อเกือบทุกอย่างแต่ไม่ได้สอนใช้
  const skip = ['migration-v1.md', 'why-v2.md', 'changelog.md']
  for (const file of (await readdir(docsDir)).filter((f) => f.endsWith('.md') && !skip.includes(f)).sort()) {
    const text = await readFile(join(docsDir, file), 'utf8')
    guides.push({title: text.match(/^# (.+)$/m)?.[1] ?? file, link: `../${file}`, text})
  }
  for (const slug of existsSync(recipesDir) ? (await readdir(recipesDir)).sort() : []) {
    const page = ['recipes', 'examples/recipes'].map((d) => `${d}/${slug}.md`).find((f) => existsSync(join(outDir, f)))
    const readme = join(recipesDir, slug, 'README.md')
    // recipe ที่ยังไม่มีหน้าบนเว็บ ลิงก์ไปก็เสีย
    if (!page || !existsSync(readme)) continue
    const parts = [await readFile(readme, 'utf8')]
    for (const f of (await readdir(join(recipesDir, slug))).filter((f) => f.endsWith('.go'))) {
      parts.push(await readFile(join(recipesDir, slug, f), 'utf8'))
    }
    guides.push({title: parts[0].match(/^title: *(.+)$/m)?.[1] ?? slug, link: `../${page}`, text: parts.join('\n')})
  }
  return guides
}

// --- เขียนหน้า --------------------------------------------------------------------

const cell = (md) => md.replace(/\s+/g, ' ').replace(/ ?:$/, '').replace(/(?<!\\)\|/g, '\\|').trim()

/** ฟังก์ชันเขียนชื่อเต็ม กลุ่มค่าคงที่เขียนตัวแรกพอ ตัวที่เหลือเห็นในโค้ดข้างใต้ */
const label = (pkg, s) => {
  const names = s.names ?? [s.name]
  const shown = names.length > 3 ? names.slice(0, 1) : names
  return shown.map((n) => `\`${pkg.name}.${n}\``).join(', ') + (names.length > 3 ? ` และอีก ${names.length - 1} ค่า` : '')
}

const codeBlock = (code) => '```go\n' + code + '\n```'

/** จุดให้ลิงก์มาถึงได้ สำหรับชื่อที่ไม่มีหัวข้อของตัวเอง */
const anchors = (ids) => (ids.length ? ids.map((id) => `<a id="${id}"></a>`).join('') + '\n\n' : '')

const write = ({page, pkg, symbols, link, guides}) => {
  // godoc เขียนชื่อของ package ตัวเองเปล่าๆ ("Use CronIn when …") ทำเป็นลิงก์ให้ครั้งแรกที่เจอ
  // เฉพาะชื่อที่มีตัวใหญ่กลางคำ คำอย่าง Page หรือ Option เป็นคำอังกฤษธรรมดาได้ด้วย
  const linkNames = (text, self) => {
    const seen = new Set([...self, 'IContext', 'IError'])
    return text.replace(/```[\s\S]*?```|`[^`\n]*`|\[[^\]\n]*\]\([^)\n]*\)|\b[A-Z][a-z0-9]*[A-Z]\w*\b(?![.\w])/g, (word) => {
      const to = /^\w+$/.test(word) && !seen.has(word) && link(pkg.path, word)
      if (!to) return word
      seen.add(word)
      return `[\`${word}\`](${to})`
    })
  }

  const md = (text, self = []) =>
    linkNames(text, self)
      .replace(/\]\(api:([^#)]*)#([^)]+)\)/g, (_, path, name) => {
        const to = link(path || pkg.path, name)
        // godoc ลิงก์ถึงสัญลักษณ์ที่ไม่อยู่ในหน้าไหน (เช่นของ package อื่น) เหลือแค่ชื่อ
        return to ? `](${to})` : ']()'
      })
      .replace(/\[(`[^`]+`)\]\(\)/g, '$1')
      .replace(/\]\(guide:([\w-]+\.md)\)/g, '](../$1)')

  const seeAlso = (s) => {
    // คู่มือที่ใช้ core.NewJobRunner คือคู่มือของ JobRunner แม้ไม่เขียนชื่อ type เลย
    const names = [s, ...own(s)].flatMap((x) => x.names ?? [x.name])
    const found = guides
      .map((g) => ({...g, hits: names.reduce((n, name) => n + count(g.text, `${pkg.name}.${name}`), 0)}))
      .filter((g) => g.hits)
      .sort((a, b) => b.hits - a.hits || a.link.localeCompare(b.link))
      .slice(0, 4)
      .map((g) => `[${g.title}](${g.link})`)
    const source = `[${s.file.split('/').pop()}](${REPO_BLOB}/${s.file}#L${s.line})`
    return found.length ? `ดูต่อ: ${found.join(', ')} · source: ${source}` : `source: ${source}`
  }

  const own = (type) => symbols.filter((s) => s.owner === type.name && s !== type)

  const values = (s) => anchors(s.names) + codeBlock(s.decl) + (s.docMd ? `\n\n${md(s.docMd, s.names)}` : '')

  const member = (s) => {
    const id = s.recv ? `${s.recv}.${s.name}` : s.name
    return `### \`${s.recv ? id : `${pkg.name}.${id}`}\` {#${id}}\n\n${codeBlock(s.decl)}\n\n${md(s.docMd, [s.name, s.recv])}`
  }

  const interfaceMethods = (s) => {
    const methods = (s.methods ?? []).filter((m) => !m.embedded)
    if (methods.length < 2) return ''
    return `\n\n| Method | |\n|---|---|\n` + methods.map((m) =>
      `| <a id="${s.name}.${m.name}"></a>\`${m.name}\` | ${cell(md(m.summary ?? ''))} |`).join('\n')
  }

  const section = (s) => {
    const parts = [`## ${label(pkg, s)} {#${s.name}}`]
    if (s.kind === 'const' || s.kind === 'var') {
      parts.push(anchors(s.names.slice(1)) + codeBlock(s.decl), md(s.docMd, s.names ?? [s.name]))
    } else {
      parts.push(codeBlock(s.decl), md(s.docMd, s.names ?? [s.name]))
      if (s.type === 'interface') parts.push(interfaceMethods(s))
    }
    const members = own(s)
    parts.push(...members.filter((m) => m.kind !== 'func').map(values))
    parts.push(seeAlso(s))
    parts.push(...members.filter((m) => m.kind === 'func').map(member))
    parts.push(...symbols.filter((m) => m.kind === 'method' && m.recv === s.name).map(member))
    return parts.map((p) => p.trim()).filter(Boolean).join('\n\n')
  }

  const top = symbols.filter((s) => s.kind !== 'method' && !s.owner)

  const row = (s, name = label(pkg, s)) => `| [${name}](#${s.name}) | ${cell(md(s.summary))} |`
  const rows = top.flatMap((s) => [
    row(s),
    ...own(s).filter((m) => m.kind === 'func').map((m) => row(m)),
  ])

  const intro = pkg.path
    ? `\`import "${pkg.import}"\``
    : `อยู่ใน package \`core\` (\`import core "${pkg.import}"\`)`

  return `---
editLink: false
lastUpdated: false
---

# ${page.title}

${intro} หน้านี้สร้างจาก source โดยตรง คำอธิบายใต้แต่ละชื่อคือ doc comment ของโค้ด

${pkg.path ? md(pkg.doc) : ''}

| ชื่อ | ใช้ทำอะไร |
|---|---|
${rows.join('\n')}

${top.map(section).join('\n\n')}
`.replace(/\n{3,}/g, '\n\n')
}

const indexPage = (pages) => `---
search: false
editLink: false
lastUpdated: false
---

# API reference

ทุกชื่อที่ service เรียกใช้ได้ พร้อม signature, field และค่าคงที่ตรงตาม source ของรุ่นนี้ รู้ชื่ออยู่แล้วพิมพ์ในช่องค้นหาได้เลย
ถ้ายังไม่รู้ว่าต้องใช้อะไร เริ่มจาก[คู่มือ](../index.md)จะเร็วกว่า และถ้ามี error code อยู่ในมือ ดู [Error codes](../error-codes.md)

<div class="task-list">

${AREAS.map((area) => `## ${area}\n\n${pages.filter((p) => p.page.area === area).map(({page, main}) =>
  `- [**${page.title}** ${page.about ? `${page.about}: ` : ''}${main.join(', ')}](./${page.slug}.md)`).join('\n')}`).join('\n\n')}

</div>
`

// --- main ------------------------------------------------------------------------

/** ไฟล์ของ core ที่ยังไม่มีหน้า — หยุดตรงนี้ดีกว่าให้สัญลักษณ์หายไปจาก reference เงียบๆ */
const checkMap = (api) => {
  const core = api.packages.find((p) => p.path === '')
  const files = core.files.map((f) => f.replace(/\.go$/, ''))
  const mapped = CORE_TOPICS.flatMap((t) => t.files)
  const missing = files.filter((f) => !mapped.includes(f))
  const gone = mapped.filter((f) => !files.includes(f))
  if (missing.length || gone.length) {
    throw new Error(
      (missing.length ? `ไฟล์ใน v2/ ที่ยังไม่มีหน้าใน API reference: ${missing.map((f) => `${f}.go`).join(', ')}\n` : '') +
        (gone.length ? `ไฟล์ที่ไม่มีแล้วแต่ยังอยู่ในแผนที่: ${gone.join(', ')}\n` : '') +
        'แก้ที่ CORE_TOPICS ใน scripts/v2-api.mjs',
    )
  }
  const lost = PACKAGES.filter((p) => !api.packages.some((x) => x.path === p.path))
  if (lost.length) throw new Error(`ไม่พบ package ${lost.map((p) => p.path).join(', ')} — แก้ที่ PACKAGES ใน scripts/v2-api.mjs`)

  const unlisted = api.packages.filter((p) => p.path && !PACKAGES.some((x) => x.path === p.path))
  if (unlisted.length) {
    // เตือนเฉยๆ เพราะโฟลเดอร์ทดลองในเครื่องก็เข้าข่ายนี้
    console.warn(`package ที่ยังไม่มีหน้าใน API reference: ${unlisted.map((p) => p.path).join(', ')} (เพิ่มใน PACKAGES, scripts/v2-api.mjs)`)
  }
}

export const writeApiPages = async ({api, docsDir, recipesDir, outDir}) => {
  checkMap(api)
  const guides = await readGuides(docsDir, recipesDir, outDir)

  const placed = PAGES.map((page) => {
    const pkg = api.packages.find((p) => p.path === page.path)
    return {page, pkg, symbols: []}
  })
  const at = (path, file, name) =>
    placed.find(({page}) => page.path === path && (path || (MOVED[name] ? page.slug === MOVED[name] : page.files.includes(file.replace(/\.go$/, '')))))

  const homes = new Map() // "path#Name" → หน้า
  for (const pkg of api.packages.filter((p) => PAGES.some((x) => x.path === p.path))) {
    const types = new Map(pkg.symbols.filter((s) => s.kind === 'type').map((s) => [s.name, s]))
    for (const s of pkg.symbols) {
      const type = types.get(s.recv)
      const home = at(pkg.path, (type ?? s).file, (type ?? s).name)
      // ฟังก์ชันอยู่ใต้ type ที่มันสร้างก็ต่อเมื่ออยู่หน้าเดียวกัน
      const owner = types.get(s.owner)
      const under = owner && at(pkg.path, owner.file, owner.name) === home
      home.symbols.push(under ? s : {...s, owner: undefined})
      for (const name of s.names ?? [s.recv ? `${s.recv}.${s.name}` : s.name]) homes.set(`${pkg.path}#${name}`, home.page)
    }
  }
  for (const p of placed) {
    // ตามลำดับไฟล์ที่เขียนไว้ในแผนที่ ภายในไฟล์ตามบรรทัด
    const order = (s) => (p.page.files ?? []).indexOf(s.file.replace(/\.go$/, ''))
    p.symbols.sort((a, b) => order(a) - order(b))
  }
  const link = (path, name) => {
    const page = homes.get(`${path}#${name}`)
    return page && `./${page.slug}.md#${name}`
  }

  await mkdir(join(outDir, 'api'), {recursive: true})
  const everything = guides.map((g) => g.text).join('\n')
  for (const p of placed) {
    await writeFile(join(outDir, 'api', `${p.page.slug}.md`), write({...p, link, guides}))
    p.main = p.symbols
      .filter((s) => s.kind !== 'method')
      .flatMap((s) => s.names ?? [s.name])
      .map((name) => ({name, hits: count(everything, `${p.pkg.name}.${name}`)}))
      .sort((a, b) => b.hits - a.hits)
      .slice(0, 4)
      .map((s) => s.name)
  }
  await writeFile(join(outDir, 'api', 'index.md'), indexPage(placed))
  await writeFile(join(outDir, 'error-codes.md'), errorCodesPage({api, pageOfFile, pages: PAGES, link}))
  return placed.length
}
