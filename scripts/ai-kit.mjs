// v2/ai/AGENTS.md คือกติกาที่ service เอาไปให้ AI ของตัวเองอ่าน โค้ดในนั้นคัดลอกมาจาก
// v2/examples/cheatsheet ซึ่งคอมไพล์และมี test
//
//   bun scripts/ai-kit.mjs           เติมโค้ดใต้บรรทัด <!-- code: ไฟล์#region --> ให้ตรงกับไฟล์จริง
//   bun scripts/ai-kit.mjs --check   ไม่แก้อะไร แค่ fail ถ้ายังไม่ตรง (docs:build ใช้ตัวนี้)

import {readFile, writeFile} from 'node:fs/promises'
import {dirname, join} from 'node:path'
import {fileURLToPath} from 'node:url'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const MARK = /^<!-- code: (\S+)#([\w-]+) -->\n(?:```go\n[\s\S]*?\n```\n?)?/gm

/** ส่วนระหว่าง // #region name กับ // #endregion name ตัดย่อหน้าส่วนเกินออก */
export const region = (code, name) => {
  const lines = code.split('\n')
  const at = (word) => lines.findIndex((l) => l.trim() === `// #${word} ${name}`)
  const from = at('region')
  const to = at('endregion')
  if (from < 0 || to < from) throw new Error(`ไม่มี region ${name}`)
  const picked = lines.slice(from + 1, to).filter((l) => !/^\s*\/\/ #(end)?region /.test(l))
  const indent = Math.min(...picked.filter((l) => l.trim()).map((l) => l.match(/^\s*/)[0].length))
  return picked.map((l) => l.slice(indent)).join('\n').trim()
}

const files = [join(root, 'v2', 'ai', 'AGENTS.md')]

if (import.meta.main) {
  const check = process.argv.includes('--check')
  for (const file of files) {
    const text = await readFile(file, 'utf8')
    const sources = new Map()
    for (const [, path] of text.matchAll(MARK)) sources.set(path, await readFile(join(root, 'v2', path), 'utf8'))
    const next = text.replace(MARK, (_, path, name) =>
      `<!-- code: ${path}#${name} -->\n\`\`\`go\n${region(sources.get(path), name)}\n\`\`\`\n`)
    if (next === text) continue
    if (check) {
      console.error('v2/ai/AGENTS.md ไม่ตรงกับ v2/examples/cheatsheet แล้ว รัน: bun scripts/ai-kit.mjs')
      process.exit(1)
    }
    await writeFile(file, next)
    console.log('updated v2/ai/AGENTS.md')
  }
}
