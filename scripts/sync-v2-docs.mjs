// Copies the v2 module's markdown docs (v2/docs/*.md) and runnable examples
// (v2/examples/) into the VitePress site at docs/v2/.
//
// v2/docs/ and v2/examples/ stay the single source of truth — docs/v2/ is
// generated and git-ignored. Run via `bun run docs:sync` (docs:dev / docs:build
// do it for you).

import {execFileSync} from 'node:child_process'
import {cp, mkdir, readdir, readFile, writeFile, rm} from 'node:fs/promises'
import {dirname, join} from 'node:path'
import {fileURLToPath} from 'node:url'

import {fromRepo} from './markdown.mjs'
import {MODULE, REPO, SITE} from './site.mjs'
import {writeApiPages} from './v2-api.mjs'
import {TOPICS, examplePagePaths} from './v2-examples.mjs'
import {recipesFor, writeRecipePages} from './v2-recipes.mjs'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const srcDir = join(root, 'v2', 'docs')
const examplesDir = join(root, 'v2', 'examples')
const outDir = join(root, 'docs', 'v2')

// The .go sources live outside docs/v2/examples/ so the example *pages* own that
// route. VitePress reads them at build time for `<<<` imports; non-markdown
// files are never emitted into the built site.
//
// The leading underscore is what keeps them out of the *Go* build. These are v2
// sources copied into the v1 module's tree, so `go build ./...` at the root
// tried to compile them against imports the root module does not have and could
// not resolve — `make test` failed on generated files that nothing was meant to
// compile. The go tool skips any directory whose name starts with "_", and
// VitePress treats such a directory as partials rather than pages, which is what
// these are.
const snippetDir = join(outDir, '_examples-src')
const SNIPPET_BASE = '@/v2/_examples-src'

const REPO_BLOB = `${REPO}/blob/master/v2`

const runInstructions = (topic) => `\`\`\`sh
git clone https://github.com/pskclub/mine-core.git
cd mine-core/v2/examples/${topic.slug}
go run .
\`\`\``

/** One page per category: the examples themselves. */
const categoryPage = (topic, category) => `# ${category.title}

${category.intro}

${category.examples
  .map(
    (e) => `## ${e.title} {#${e.anchor}}

${e.blurb}

<<< ${SNIPPET_BASE}/${topic.slug}/${e.file}
`,
  )
  .join('\n')}`

/** One page per topic: what the topic covers, how to run it, and its main.go. */
const topicPage = (topic) => `# ${topic.title} examples

${topic.intro}${
  topic.doc ? `\n\nRead [${topic.doc.text}](${topic.doc.link}) first for the concepts — these files show them wired together.` : ''
}

${runInstructions(topic)}

${topic.categories
  .map(
    (c) => `## [${c.title}](./${c.slug}.md)

${c.intro}

${c.examples.map((e) => `- [${e.title}](./${c.slug}.md#${e.anchor})`).join('\n')}
`,
  )
  .join('\n')}${
  topic.main
    ? `## Putting it together {#main}

${topic.main.blurb}

<<< ${SNIPPET_BASE}/${topic.slug}/${topic.main.file}
`
    : ''
}`

/** The section index: what these examples are, and the topics available. */
const EXAMPLES_INDEX = `# Examples

Runnable code, not fragments: every snippet in this section is a real file in
[\`v2/examples/\`](${REPO_BLOB}/examples/) that compiles as part of the module, so
it cannot drift away from the API it demonstrates.

${TOPICS.map(
  (topic) => `## [${topic.title}](./${topic.slug}/)

${topic.intro}

${topic.categories
  .map((c) => `- [**${c.title}**](./${topic.slug}/${c.slug}.md) — ${c.intro}`)
  .join('\n')}
`,
).join('\n')}`

// `](../examples/jobs/07_store.go)` in the prose docs points at a path that only
// exists in the Go module. Send those to the page that renders it, falling back
// to the repository browser for anything without a section of its own.
const pagePaths = examplePagePaths()

const rewriteLinks = (md) =>
  // ลิงก์มาที่เว็บนี้เอง ทำเป็นลิงก์ภายใน check-docs-links จะได้ตรวจด้วย
  md.replaceAll(`](${SITE}/v2/`, '](/v2/').replace(/^<<< \.\.\/examples\//gm, `<<< ${SNIPPET_BASE}/`).replace(/\]\(\.\.\/([^)\s]+)\)/g, (_, path) => {
    if (path === 'examples' || path === 'examples/') return '](./examples/)'
    if (path === 'CHANGELOG.md') return '](./changelog.md)'
    if (path === 'examples/recipes/') return '](./recipes/)'
    const recipe = /^examples\/recipes\/([\w-]+)\/(?:README\.md)?(#.*)?$/.exec(path)
    if (recipe) return `](./recipes/${recipe[1]}.md${recipe[2] ?? ''})`

    const page = pagePaths.get(path.replace(/\/$/, '')) ?? pagePaths.get(path)
    if (page) return `](${page})`

    return `](${REPO_BLOB}/${path})`
  })

// Landing page for the /v2/ section, generated here rather than kept in v2/docs
// because it is a map of the *site*: it links to the example pages, which only
// exist once this script has run. It uses the normal doc layout on purpose — the
// home layout it used to have hides the sidebar, so the one page meant to orient
// people was the one page without the menu.
const task = ([title, detail, link]) => `- [**${title}** ${detail}](${link})`

const TASKS = [
  ['เริ่มต้น', [
    ['สร้าง service ตัวแรก', 'ตั้งแต่ main.go จนมี endpoint ที่ใช้ได้', './getting-started.md'],
    ['Cheat sheet', 'โค้ดที่ใช้แทบทุกวันในหน้าเดียว', './cheatsheet.md'],
    ['ให้ AI ช่วยเขียน', 'ติดตั้งครั้งเดียวต่อ repo แล้วสั่งงานได้เลย', './use-with-ai.md'],
    ['จัดโครงโปรเจกต์', 'ไฟล์ไหนอยู่ตรงไหน และแบ่ง module อย่างไร', './structure.md'],
    ['ย้ายจาก v1', 'ลำดับการย้ายและสิ่งที่เปลี่ยน', './migration-v1.md'],
    ['เข้าใจภาพรวม', 'App, context และเส้นทางของ request หนึ่งตัว', './architecture.md'],
  ]],
  ['สร้าง API', [
    ['รับ request และตอบกลับ', 'route, bind และ response', './http.md'],
    ['ตรวจค่าที่ส่งเข้ามา', 'กฎ validation และข้อความ error', './validation.md'],
    ['คืน error ให้ถูกแบบ', 'code, status และการห่อ error', './error-handling.md'],
    ['ล็อกอินและสิทธิ์', 'authentication ของแต่ละ route', './auth.md'],
  ]],
  ['ข้อมูล', [
    ['อ่านและเขียน SQL', 'repository ที่ผูก type ให้แล้ว', './repository.md'],
    ['แบ่งหน้า', 'page options, order_by และ total', './database-pagination.md'],
    ['ใช้ transaction', 'ให้หลายคำสั่งสำเร็จหรือล้มพร้อมกัน', './database-transactions.md'],
    ['ใช้ MongoDB', 'query, aggregation และ index', './mongo.md'],
    ['ใช้ cache และ lock', 'Redis หรือ memory', './cache.md'],
    ['เก็บไฟล์', 'อัปโหลด ดาวน์โหลด และลิงก์ชั่วคราวบน S3', './storage.md'],
  ]],
  ['งานเบื้องหลัง', [
    ['สั่งงานให้ทำทีหลัง', 'job, queue, status และ log', './jobs.md'],
    ['ตั้งเวลาให้งานรันเอง', 'cron', './scheduler.md'],
    ['คุยกันระหว่าง service', 'RabbitMQ', './mq.md'],
  ]],
  ['ดูแล service ที่รันอยู่', [
    ['แก้ปัญหาตามอาการ', 'เริ่มจากสิ่งที่เห็น แล้วไปถึงต้นเหตุ', './troubleshooting.md'],
    ['ขึ้น production', 'image, env และ health check', './deployment.md'],
    ['เขียน test', 'unit, integration และ end-to-end', './testing.md'],
  ]],
]

// หน้านี้มีแต่ลิงก์ ถ้าอยู่ในผลค้นหาจะแย่งที่ของหน้าที่มีคำตอบจริง
const INDEX_PAGE = `---
search: false
---

# คู่มือ mine-core v2

Go backend framework: HTTP, ฐานข้อมูล, cache, queue, job, log และ error
ต่อเข้าด้วยกันไว้แล้ว เลือกจากสิ่งที่อยากทำ หรือหยิบจาก [ตัวอย่างงานจริง](./recipes/) ไปแก้ต่อ

\`\`\`sh
go get ${MODULE}
\`\`\`

<div class="task-list">

${TASKS.map(([title, tasks]) => `## ${title}\n\n${tasks.map(task).join('\n')}`).join('\n\n')}

</div>
`

await rm(outDir, {recursive: true, force: true})
await mkdir(join(outDir, 'examples'), {recursive: true})

const files = (await readdir(srcDir)).filter((f) => f.endsWith('.md'))

for (const file of files) {
  const md = fromRepo(await readFile(join(srcDir, file), 'utf8'))
  await writeFile(join(outDir, file), rewriteLinks(md).trimEnd() + (recipesFor(file.replace(/\.md$/, '')) || '\n'))
}

await writeFile(join(outDir, 'index.md'), INDEX_PAGE)
await writeFile(join(outDir, 'examples', 'index.md'), EXAMPLES_INDEX)

for (const topic of TOPICS) {
  const topicDir = join(outDir, 'examples', topic.slug)
  await mkdir(topicDir, {recursive: true})
  await writeFile(join(topicDir, 'index.md'), topicPage(topic))

  for (const category of topic.categories) {
    await writeFile(
      join(topicDir, `${category.slug}.md`),
      categoryPage(topic, category),
    )
  }
}

// ไม่เอา .md มาด้วย: VitePress นับทุก .md ใต้ docs/ เป็นหน้าเว็บ ลิงก์ใน README ของ recipe
// ที่เขียนไว้ให้อ่านใน repo จะเสียทั้งหมดเมื่ออยู่ตรงนี้
await cp(examplesDir, snippetDir, {recursive: true, filter: (src) => !src.endsWith('.md')})

// API reference และ error codes อ่านจาก source ของ v2 ด้วยโปรแกรม Go ที่ใช้แค่ standard library
// สำเนาใน cache มีไว้ให้ scripts/check-docs-symbols.mjs ตรวจกับชุดเดียวกับที่หน้าเว็บใช้
const apiFile = join(root, 'docs', '.vitepress', 'cache', 'mine-core-api.json')
await mkdir(dirname(apiFile), {recursive: true})
// GOFLAGS ของเครื่อง (เช่น -mod=vendor) ไม่เกี่ยวกับโปรแกรมนี้
execFileSync('go', ['run', join(root, 'scripts', 'apiref', 'main.go'), join(root, 'v2'), apiFile], {
  stdio: 'inherit',
  env: {...process.env, GOFLAGS: ''},
})
const api = JSON.parse(await readFile(apiFile, 'utf8'))
// recipe ก่อน API: หน้า API ลิงก์กลับมาหาเฉพาะ recipe ที่มีหน้าแล้ว
const recipePages = await writeRecipePages({api, docsDir: srcDir, outDir})
const apiPages = await writeApiPages({
  api,
  docsDir: srcDir,
  recipesDir: join(examplesDir, 'recipes'),
  outDir,
})

const categoryCount = TOPICS.reduce((n, t) => n + t.categories.length, 0)
console.log(
  `synced ${files.length} v2 docs + ${TOPICS.length} example topics ` +
    `(${categoryCount} categories) + ${recipePages} recipes + ${apiPages} API pages -> docs/v2/`,
)
