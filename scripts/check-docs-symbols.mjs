// ตรวจว่าชื่อของ framework ที่เอกสารเอ่ยถึงมีอยู่จริง: `pkg.Name`, `pkg.Type.Method` และชื่อ field ใน
// composite literal เทียบกับ JSON ชุดเดียวกับที่สร้างหน้า API reference
//
// ตัวอย่างใน v2/examples คอมไพล์อยู่แล้ว แต่โค้ดที่พิมพ์ลงใน markdown ไม่มีอะไรตรวจ ชื่อที่เปลี่ยนไป
// แล้วจึงค้างอยู่ในคู่มือได้เป็นเดือน และ AI ที่อ่านก็เชื่อตามนั้น

import {existsSync} from 'node:fs'
import {readFile, readdir} from 'node:fs/promises'
import {dirname, join, relative} from 'node:path'
import {fileURLToPath} from 'node:url'

import {PAGE_ORDER} from './v2-api.mjs'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const api = JSON.parse(await readFile(join(root, 'docs', '.vitepress', 'cache', 'mine-core-api.json'), 'utf8'))

// หน้าที่ตั้งใจแสดงโค้ดของ v1 คู่กับ v2
const SKIP = ['migration-v1.md', 'why-v2.md']
const isOld = (text) => /\/\/ *v1\b|❌|เอาออกแล้ว/.test(text)

const packages = new Map()
for (const pkg of api.packages.filter((p) => PAGE_ORDER.some((page) => page.path === p.path))) {
  const names = new Map()
  for (const s of pkg.symbols.filter((s) => s.kind !== 'method')) {
    for (const name of s.names ?? [s.name]) names.set(name, s)
  }
  for (const s of names.values()) {
    if (s.kind !== 'type') continue
    s.members = new Set([
      ...(s.fields ?? []), ...(s.methods ?? []), ...pkg.symbols.filter((m) => m.recv === s.name),
    ].map((m) => m.name))
    // method ที่ได้มาจาก type ที่ฝังไว้ (เช่น *echo.Context) ไม่อยู่ในข้อมูลของเรา
    s.open = [...(s.fields ?? []), ...(s.methods ?? [])].some((m) => m.embedded)
  }
  packages.set(pkg.name, names)
}

const files = async (dir, match) =>
  existsSync(dir) ? (await readdir(dir, {recursive: true})).filter(match).sort().map((f) => join(dir, f)) : []

const targets = [
  ...await files(join(root, 'v2', 'docs'), (f) => f.endsWith('.md') && !SKIP.includes(f)),
  ...await files(join(root, 'v2', 'examples', 'recipes'), (f) => f.endsWith('README.md')),
  join(root, 'v2', 'ai', 'AGENTS.md'),
]

const problems = []
const report = (file, line, text) => problems.push(`${relative(root, file)}:${line} ${text}`)

const pkgNames = [...packages.keys()].sort((a, b) => b.length - a.length).join('|')
const reference = new RegExp(`(?<![\\w.)\\]/"-])(${pkgNames})\\.([A-Z]\\w*)(?:\\.([A-Z]\\w*))?`, 'g')

/** ชื่อเดียวกับ package แต่เป็นตัวแปรในโค้ดก้อนนั้น เช่น llm := core.LLM(ctx) */
const isVariable = (code, name) =>
  new RegExp(`\\b${name}\\s*(?:,\\s*\\w+\\s*)*:?=[^=]|\\b${name}\\s+[*\\[\\]\\w.]+\\s*[,)]|\\bvar ${name}\\b`).test(code)

const checkNames = (file, code, lineOf, isBlock) => {
  for (const m of code.matchAll(reference)) {
    const [whole, pkg, name, member] = m
    if (isBlock && isVariable(code, pkg)) continue
    if (name.length === 1) continue // errmsgs.X แทน "ตัวไหนก็ได้"
    const symbol = packages.get(pkg).get(name)
    if (!symbol) {
      report(file, lineOf(m.index), `ไม่มี ${pkg}.${name}`)
    } else if (member && symbol.kind === 'type' && !symbol.open && !symbol.members.has(member)) {
      report(file, lineOf(m.index), `${pkg}.${name} ไม่มี ${member} (${whole})`)
    }
  }
}

/** ตัด string และ comment ออกโดยไม่เลื่อนตำแหน่ง จะได้นับวงเล็บได้และยังบอกบรรทัดถูก */
const blank = (code) =>
  code.replace(/`[^`]*`|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])+'|\/\/[^\n]*|\/\*[\s\S]*?\*\//g, (s) => s.replace(/[^\n]/g, ' '))

/** ช่วงในวงเล็บปีกกาที่เปิดที่ตำแหน่ง open แยกเป็นชื่อ key ชั้นนอกสุดกับ literal ย่อยที่ละชื่อ type ไว้ */
const readLiteral = (code, open) => {
  const keys = []
  const elided = []
  let depth = 0
  for (let i = open; i < code.length; i++) {
    const c = code[i]
    if (depth === 1 && c === '{' && /[{,:]\s*$/.test(code.slice(open, i))) elided.push(i)
    if (depth === 1 && /[A-Za-z_]/.test(c) && /[{,]\s*$/.test(code.slice(open, i))) {
      const key = code.slice(i).match(/^(\w+)\s*:(?!=)/)
      if (key) keys.push({name: key[1], at: i})
    }
    if ('{(['.includes(c)) depth++
    if ('})]'.includes(c) && --depth === 0) break
  }
  return {keys, elided}
}

const literal = new RegExp(`(\\[\\w*\\](?:\\[\\])?\\*?)?(?<![\\w.])(${pkgNames})\\.([A-Z]\\w*)(?:\\[[^\\]\\n]*\\])?\\{`, 'g')

const checkFields = (file, code, lineOf) => {
  const clean = blank(code)
  for (const m of clean.matchAll(literal)) {
    const [whole, list, pkg, name] = m
    const type = packages.get(pkg).get(name)
    if (type?.type !== 'struct' || isVariable(code, pkg)) continue
    // ตัวรับผลของฟังก์ชัน: "func f() core.JobDef {" ไม่ใช่ literal
    if (/\bfunc\b[^\n{]*$/.test(clean.slice(0, m.index)) && /\)\s*\(?$/.test(clean.slice(0, m.index).trimEnd())) continue
    const open = m.index + whole.length - 1
    const bodies = list ? readLiteral(clean, open).elided : [open]
    for (const key of bodies.flatMap((at) => readLiteral(clean, at).keys)) {
      if (!type.fields.some((f) => f.name === key.name)) {
        report(file, lineOf(key.at), `${pkg}.${name} ไม่มี field ${key.name}`)
      }
    }
  }
}

for (const file of targets) {
  const text = await readFile(file, 'utf8')
  const lines = text.split('\n')

  // frontmatter ของ recipe บอกว่าใช้อะไรบ้างใน uses: ซึ่งเอาไปทำลิงก์ต่อ
  const uses = lines.findIndex((l) => l.startsWith('uses:'))
  if (lines[0] === '---' && uses > 0) checkNames(file, lines[uses].replace('uses:', '     '), () => uses + 1, false)

  let block = null
  lines.forEach((line, i) => {
    const fence = line.match(/^\s*(`{3,}|~{3,})\s*(\w*)/)
    if (block) {
      if (fence && fence[1].startsWith(block.fence) && !fence[2]) {
        const code = block.lines.join('\n')
        if (/^go$/i.test(block.lang) && !isOld(code)) {
          const start = block.start
          const lineOf = (at) => start + code.slice(0, at).split('\n').length
          checkNames(file, code, lineOf, true)
          checkFields(file, code, lineOf)
        }
        block = null
      } else {
        block.lines.push(line)
      }
      return
    }
    if (fence) {
      block = {fence: fence[1], lang: fence[2], start: i + 1, lines: []}
      return
    }
    if (isOld(line) || /\bv1\b/.test(line)) return
    for (const [, code] of line.matchAll(/(?<!`)`([^`]+)`(?!`)/g)) {
      checkNames(file, code, () => i + 1, false)
      checkFields(file, code, () => i + 1)
    }
  })
}

if (problems.length) {
  console.error(`\nเอกสารเอ่ยถึงสิ่งที่ไม่มีใน source ${problems.length} จุด:\n  ${problems.join('\n  ')}`)
  console.error('\nดูชื่อที่ถูกได้ที่ v2/ หรือหน้า API reference ถ้าเป็นโค้ดของ v1 ให้ใส่ "// v1" ไว้ในก้อนนั้น')
  process.exit(1)
}
console.log(`ชื่อและ field ของ framework ในเอกสารมีจริงครบ (${targets.length} ไฟล์)`)
