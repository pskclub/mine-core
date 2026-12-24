// แปลงหน้าของ VitePress เป็น Markdown ธรรมดา ใช้กับไฟล์ .md ที่ AI อ่านและกับคำอธิบายหน้า

import {readFileSync} from 'node:fs'
import {join} from 'node:path'

/** แยก frontmatter ออก คืนค่าที่ใช้: description */
export const splitFrontmatter = (text) => {
  const front = /^---\n([\s\S]*?)\n---\n/.exec(text)
  if (!front) return {body: text, front: ''}
  return {body: text.slice(front[0].length), front: front[1]}
}

/**
 * เอกสารใน v2/ เขียนให้อ่านบน GitHub ได้ด้วย ซึ่งไม่รู้จักไวยากรณ์ของ VitePress สองอย่างนี้ แปลงตอน build:
 *
 *   บรรทัดที่มีแต่ลิงก์ไปไฟล์ .go#ชื่อ region   ->  ดึงโค้ดส่วนนั้นมาแสดง (<<<)
 *   <a id="x"></a> ก่อนหัวข้อ                 ->  {#x} ท้ายหัวข้อ
 */
export const fromRepo = (text) => text
  .replace(/^\[([^\]\n]+)\]\((\S+\/([\w.-]+\.go))#([\w-]+)\)$/gm, (_, label, path, file, region) =>
    `<<< ${path}#${region}${label === `${file} · ${region}` ? '' : ` [${label}]`}`)
  .replace(/^<a id="([^"]+)"><\/a>\n\n(#{1,6} .+)$/gm, '$2 {#$1}')

const field = (front, name) => {
  const value = new RegExp(`^${name}: *(.+)$`, 'm').exec(front)?.[1]
  return value?.startsWith('"') ? JSON.parse(value) : value
}

export const titleOf = (text) => {
  const {body, front} = splitFrontmatter(text)
  const heading = /^# +(.+?)(?: *\{#[^}]+\})?$/m.exec(body.replace(/^(`{3,})[\s\S]*?^\1$/gm, ''))?.[1]
  return (heading ?? field(front, 'title') ?? '').replace(/`/g, '')
}

const plain = (md) => md
  .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
  .replace(/<[^>\s][^>]*>/g, '')
  .replace(/[`*]|(?<!\w)_|_(?!\w)/g, '')

/** หนึ่งบรรทัดที่บอกว่าหน้านี้มีอะไร: description ถ้าเขียนไว้ ไม่งั้นใช้ย่อหน้าแรก */
export const summaryOf = (text, max = 180) => {
  const {body, front} = splitFrontmatter(text)
  const written = field(front, 'description')
  if (written) return written
  const first = body
    .replace(/^(`{3,})[\s\S]*?^\1$/gm, '')
    .split(/\n{2,}/)
    .map((p) => p.trim())
    .find((p) => p && !/^(#|:::|<|\||-|\d+\.|>|\[)/.test(p))
  if (!first) return ''
  const line = plain(first).replace(/([\u0e00-\u0e7f])\n([\u0e00-\u0e7f])/g, '$1 $2').replace(/\s+/g, ' ').trim()
  if (line.length <= max) return line.replace(/ ?:$/, '')
  // ตัดที่ช่องว่าง ภาษาไทยเว้นวรรคระหว่างวลีพอดี
  const cut = line.slice(0, max)
  return `${cut.slice(0, cut.lastIndexOf(' '))} …`
}

const REGION_LINE = /^\s*(?:\/\/|#) #?(?:end)?region\b.*$/

/** เนื้อของ `<<< @/path#region` */
const snippet = (docsDir, path, region) => {
  const lines = readFileSync(join(docsDir, path), 'utf8').split('\n')
  let picked = lines
  if (region) {
    const at = (word) => lines.findIndex((l) => l.trim() === `// #${word} ${region}`)
    const [from, to] = [at('region'), at('endregion')]
    if (from < 0 || to < from) throw new Error(`${path} ไม่มี region ${region}`)
    picked = lines.slice(from + 1, to)
  }
  picked = picked.filter((l) => !REGION_LINE.test(l))
  const indent = Math.min(...picked.filter((l) => l.trim()).map((l) => /^\s*/.exec(l)[0].length))
  return picked.map((l) => l.slice(indent)).join('\n').trim()
}

const LABELS = {tip: 'คำแนะนำ', info: 'หมายเหตุ', warning: 'ระวัง', danger: 'อันตราย', details: 'รายละเอียด'}

/**
 * @param text  ไฟล์ .md ตามที่ VitePress อ่าน
 * @param opts.docsDir  โฟลเดอร์ docs/ สำหรับ `<<< @/`
 * @param opts.link     (href) => href ที่ใช้นอกเว็บได้
 * @param opts.pointers  หน้านี้มีโค้ดเต็มทุกไฟล์อยู่แล้ว ส่วนที่ยกมาอธิบายจึงบอกแค่ว่าอยู่ตรงไหน
 */
export const toPlainMarkdown = (text, {docsDir, link, pointers = false}) => {
  const {body} = splitFrontmatter(text)
  const out = []
  let fence = '' // ``` ที่เปิดค้างอยู่
  const boxes = [] // ::: ที่เปิดค้างอยู่

  const prose = (line) => line
    .replace(/^(#{1,6} .*?) *\{#[^}]+\}$/, '$1')
    .replace(/<a id="[^"]*"(?: href="[^"]*")?>(.*?)<\/a>/g, '$1')
    .replace(/<\/summary>/g, ': ')
    .replace(/<\/?(?:details|summary)>/g, ' ')
    .replace(/<br\s*\/?>/g, ' ')
    // Remember[User](ctx) ใน `โค้ด` หน้าตาเหมือนลิงก์ ลิงก์ที่มีโค้ดเป็นชื่อยังเป็นลิงก์
    .replace(/\\.|!\[([^\]]*)\]\([^)\s]+\)|\[((?:`[^`]*`|[^\][`]|\[[^\]]*\])*)\]\(([^)\s]+)\)|`[^`]*`/g, (all, alt, label, href) =>
      href ? `[${label}](${link(href)})` : alt === undefined ? all : `(ภาพ: ${alt || 'ดูบนเว็บ'})`)

  for (const line of body.split('\n')) {
    const mark = /^(\s*)(`{3,}|~{3,})(.*)$/.exec(line)
    if (fence) {
      if (mark && mark[2].startsWith(fence) && !mark[3].trim()) fence = ''
      out.push(line)
      continue
    }
    if (mark) {
      fence = mark[2]
      // ```go{1,3} [main.go] -> **main.go** แล้วค่อย ```go
      const [, lang = '', label] = /^([\w-]*)[^[]*(?:\[(.+)\])?\s*$/.exec(mark[3]) ?? []
      if (label) out.push(`${mark[1]}**${label}**`, '')
      out.push(`${mark[1]}${fence}${lang}`)
      continue
    }

    const include = /^<<< @\/([^\s#{[]+)(?:#([\w-]+))?[^[]*(?:\[(.+)\])?$/.exec(line)
    if (include) {
      const [, path, region, label] = include
      if (pointers) {
        const names = [...snippet(docsDir, path, region)
          .matchAll(/^(?:func (?:\(\w+ \*?(\w+)[^)]*\) )?|type |var )(\w+)/gm)].map(([, on, name]) => `\`${on ? `${on}.` : ''}${name}\``)
        out.push(`(${names.join(', ') || 'ส่วนนี้'} ใน ${path.split('/').slice(4).join('/')})`, '')
        continue
      }
      if (label) out.push(`**${label}**`, '')
      out.push(`\`\`\`${path.split('.').pop()}`, snippet(docsDir, path, region), '```', '')
      continue
    }

    const box = /^\s*:{3,}\s*(\S*)\s*(.*)$/.exec(line)
    if (box) {
      if (!box[1]) boxes.pop()
      else {
        boxes.push(box[1])
        if (box[1] !== 'code-group') out.push(`**${(box[2] || LABELS[box[1]] || box[1]).replace(/\{open\}/, '').trim()}**`, '')
      }
      continue
    }

    // tag ที่มีไว้จัดหน้าเท่านั้น
    if (/^\s*<\/?(div|section|details|summary)\b[^>]*>\s*$/.test(line)) continue
    out.push(prose(line))
  }
  if (fence) throw new Error('code block เปิดค้าง')
  return `${out.join('\n').replace(/\n{3,}/g, '\n\n').trim()}\n`
}
