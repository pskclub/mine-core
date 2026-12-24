// สร้างหน้า changelog จาก git tag ตอน build เว็บ (scripts/sync-changelog.mjs เรียกใช้)
//
//   bun scripts/changelog.mjs             พิมพ์ทั้งหน้า
//   bun scripts/changelog.mjs --preview   พิมพ์สิ่งที่ยังไม่ release
//
// ทุก tag มีรายการของตัวเองเสมอโดยไม่ต้องมีใครจำมาเขียน สิ่งที่ commit บอกไม่ได้ (สรุปรุ่นเป็นภาษาไทย
// วิธีแก้โค้ดที่ละเอียดกว่า footer) เขียนไว้ใน changelog/ แล้วสคริปต์นี้รวมให้ ดู changelog/README.md

import {execFile, execFileSync} from 'node:child_process'
import {existsSync, readFileSync} from 'node:fs'
import {join} from 'node:path'
import {promisify} from 'node:util'

import {REPO, releaseTags, root} from './site.mjs'

const git = (...args) =>
  execFileSync('git', args, {cwd: root, encoding: 'utf8', maxBuffer: 1 << 28}).trimEnd()

// v1 กับ v2 ใช้ประวัติ git ร่วมกัน scope ใน commit ใส่บ้างไม่ใส่บ้าง สิ่งที่เชื่อได้คือ
// commit นั้นแก้ไฟล์ของ module ไหน
const NOT_SHIPPED = /(_test\.go|\.md|\/Makefile)$|\/testdata\//
const ships = (f) => /^v2\//.test(f) && !/^v2\/(docs|examples)\//.test(f) && !/^v2\/go\.sum$/.test(f) && !NOT_SHIPPED.test(f)
const PATHS = ['v2', ':!v2/docs', ':!v2/examples', ':!*_test.go', ':!*.md', ':!v2/go.sum']

export const SECTIONS = {
  breaking: 'ต้องแก้ก่อนอัป',
  caution: 'พฤติกรรมที่เปลี่ยน',
  feat: 'เพิ่มใหม่',
  fix: 'แก้บั๊ก',
  perf: 'เร็วขึ้น',
  revert: 'ย้อนกลับ',
  other: 'อื่นๆ',
}

// ---------------------------------------------------------------------------
// อ่าน git
// ---------------------------------------------------------------------------

// วันที่ตามเวลาไทย คำนวณเองเพราะ image ของ CI เป็น UTC และไม่ได้มี tzdata เสมอไป
const thaiDate = (unix) => new Date((Number(unix) + 7 * 3600) * 1000).toISOString().slice(0, 10)

const readTags = () =>
  new Map(
    git('for-each-ref', '--format=%(refname:short)%09%(creatordate:unix)%09%(objectname)%09%(*objectname)', 'refs/tags')
      .split('\n')
      .map((line) => line.split('\t'))
      .filter(([tag]) => /^v\d+\.\d+\.\d+$/.test(tag))
      .map(([tag, unix, object, commit]) => [tag, {date: thaiDate(unix), commit: commit || object}]),
  )

const readCommits = (revs) => {
  const out = git('log', '--name-only', '--format=%x1e%H%x1f%P%x1f%at%x1f%B%x1f', ...revs)
  const commits = new Map()
  for (const record of out.split('\x1e').slice(1)) {
    const [hash, parents, authored, message, files] = record.split('\x1f')
    commits.set(hash, {
      hash,
      authored,
      parents: parents.split(' ').filter(Boolean),
      files: files.trim().split('\n').filter(Boolean),
      ...parse(message),
    })
  }
  commits.short = new Map([...commits.keys()].map((hash) => [hash.slice(0, 7), hash]))
  return commits
}

const TRAILER = /^(Co-Authored-By|Signed-off-by|Reviewed-by|Refs?|Closes?|Fixes|See merge request)\b/i

function parse(message) {
  const [subject, ...rest] = message.trim().split('\n')
  const body = rest.filter((line) => !TRAILER.test(line)).join('\n')
  const m = /^(\w+)(?:\(([^)]*)\))?(!)?:\s*(.+)$/.exec(subject)
  const footer = /^BREAKING[ -]CHANGE:\s*([\s\S]+)/m.exec(body)?.[1]?.trim()
  return {
    type: m?.[1].toLowerCase(),
    scope: m?.[2]?.toLowerCase().replace(/^v2\/?/, ''),
    title: (m?.[4] ?? subject).replace(/\s*\[(skip ci|ci skip)\]\s*/gi, '').trim(),
    breaking: footer ?? (m?.[3] ? '' : undefined),
  }
}

// ---------------------------------------------------------------------------
// เขียน markdown
// ---------------------------------------------------------------------------

// ข้อความจาก commit ไปอยู่ในหน้า VitePress ซึ่ง compile เป็น Vue
// นอก `code` เครื่องหมาย < * และ {{ จึงต้องไม่ถูกตีความ
const escape = (text) =>
  text
    .split(/(`[^`]*`)/)
    .map((part, i) => (i % 2 ? part : part.replace(/[<*]/g, '\\$&').replaceAll('{{', '{&#8203;{')))
    .join('')

/** footer ถูกตัดบรรทัดที่ 72 ตัวอักษร ต่อกลับเป็นย่อหน้า โดยเก็บรายการย่อยไว้ */
const reflow = (text) => {
  const items = []
  for (const line of text.split('\n')) {
    if (/^\s*[-*] /.test(line)) items.push({bullet: true, text: line.replace(/^\s*[-*] /, '')})
    else if (!line.trim()) items.push(null)
    else if (items.at(-1)) items.at(-1).text += ` ${line.trim()}`
    else items.push({text: line.trim()})
  }
  return items.filter(Boolean)
}

const link = (hash) => `([${hash.slice(0, 7)}](${REPO}/commit/${hash}))`

const entry = (c) => `- ${c.scope ? `**${escape(c.scope)}:** ` : ''}${escape(c.title)} ${link(c.hash)}`

const breakingEntry = (c) => {
  // มี ! แต่ไม่มี footer: บอกตรงๆ ว่าไม่รู้ ดีกว่าเดาวิธีแก้ให้
  if (!c.breaking) return `${entry(c)} commit ไม่ได้บอกวิธีแก้ ดู diff ก่อนอัป`
  const [first, ...rest] = reflow(c.breaking)
  return [
    `- ${c.scope ? `**${escape(c.scope)}:** ` : ''}${escape(first.text)} ${link(c.hash)}`,
    ...rest.map((p) => (p.bullet ? `  - ${escape(p.text)}` : `\n  ${escape(p.text)}\n`)),
  ].join('\n').trimEnd()
}

function sectionsOf(commits) {
  const sections = {breaking: [], feat: [], fix: [], perf: [], revert: [], other: []}
  for (const c of commits) {
    if (c.breaking !== undefined) sections.breaking.push(breakingEntry(c))
    if (sections[c.type] && c.type !== 'breaking' && c.type !== 'other') sections[c.type].push(entry(c))
    // ข้อความที่ไม่ใช่ Conventional Commit แต่แก้โค้ดจริง: ใส่ไว้ ไม่ให้หายเงียบๆ
    else if (!c.type) sections.other.push(entry(c))
  }
  // รุ่นที่มีแต่ refactor/chore ก็ยังต้องตอบได้ว่ามีอะไรอยู่ข้างใน
  if (!Object.values(sections).some((s) => s.length)) sections.other.push(...commits.map(entry))
  return sections
}

/**
 * changelog/<ชื่อ>.md: ย่อหน้าก่อน #### แรกคือสรุป แต่ละ #### แทนที่หมวดชื่อเดียวกัน
 * หัวข้อที่ไม่มีเนื้อหาจึงแปลว่าเอาหมวดนั้นออก
 */
function readNote(name, commits) {
  const path = join(root, 'changelog', `${name}.md`)
  if (!existsSync(path)) return {}
  const text = readFileSync(path, 'utf8')
    .replace(/\r/g, '')
    // (d7bf608) หรือ (d7bf608, efa8e7e) กลายเป็นลิงก์ เลขที่ไม่มีจริงปล่อยไว้เป็นข้อความ
    .replace(/ \((?:[0-9a-f]{7}(?:, )?)+\)/g, (all) => {
      const found = all.match(/[0-9a-f]{7}/g).map((short) => commits.short.get(short))
      return found.includes(undefined) ? all : ` ${found.map(link).join(' ')}`
    })
  const [summary, ...blocks] = text.split(/^#### /m)
  const sections = {}
  for (const block of blocks) {
    const [title, ...body] = block.split('\n')
    const key = Object.keys(SECTIONS).find((k) => SECTIONS[k] === title.trim())
    if (!key) throw new Error(`changelog/${name}.md: ไม่มีหมวดชื่อ "${title.trim()}" ใช้ได้: ${Object.values(SECTIONS).join(', ')}`)
    sections[key] = [body.join('\n').trim()]
  }
  return {summary: summary.trim(), sections}
}

const render = (release, commits) => {
  const note = readNote(release.tag, commits)
  const sections = {...release.sections, ...note.sections}
  const parts = [`### ${release.heading}`]
  if (note.summary) parts.push(note.summary)
  if (release.sameAs) {
    if (!note.summary) parts.push(`โค้ดเหมือน ${release.sameAs} ทุกบรรทัด`)
  } else {
    for (const key of Object.keys(SECTIONS)) {
      const body = sections[key]?.join('\n')
      if (body) parts.push(`#### ${SECTIONS[key]}`, body)
    }
  }
  return parts.join('\n\n')
}

// ---------------------------------------------------------------------------
// ประกอบเป็นไฟล์
// ---------------------------------------------------------------------------

/**
 * commit ที่ออกครั้งแรกในรุ่นนี้และแก้โค้ดของสายนี้ ใหม่ก่อน
 *
 * เดินย้อนจาก tag จนเจอสิ่งที่รุ่นก่อนหน้า (รุ่นไหนก็ได้) มีอยู่แล้ว จึงไม่พลาดแม้ tag จะ
 * ไม่ได้อยู่บนเส้นเดียวกัน
 */
const pick = (from, commits, shipped) => {
  const found = []
  const queue = [from]
  while (queue.length) {
    const c = commits.get(queue.pop())
    if (!c || shipped.has(c.hash)) continue
    shipped.add(c.hash)
    queue.push(...c.parents)
    if (c.parents.length > 1 || !c.files.some(ships)) continue
    // commit เดียวกันที่ถูก rebase จะได้ hash ใหม่ แต่เวลาที่เขียนกับหัวข้อเหมือนเดิม
    const key = `${c.authored} ${c.title}`
    if (!shipped.has(key)) found.push(c)
    shipped.add(key)
  }
  return found.sort((a, b) => b.authored - a.authored)
}

/** รุ่นไหนที่โค้ดของ module ไม่ต่างจากรุ่นก่อนหน้าเลย (diff จริง ไม่ได้ดูจาก commit) */
async function sameCode(releases, paths) {
  const run = promisify(execFile)
  const result = []
  let next = 1
  const worker = async () => {
    for (let i; (i = next++) < releases.length; ) {
      const args = ['diff', '--name-only', releases[i - 1], releases[i], '--', ...paths]
      result[i] = !(await run('git', args, {cwd: root, maxBuffer: 1 << 26})).stdout
    }
  }
  await Promise.all(Array.from({length: 8}, worker))
  return result
}

export async function build({preview = false} = {}) {
  const info = readTags()
  const tags = releaseTags()
  if (!tags.length) return `ไม่พบ tag ใน clone นี้ ดูรายการทั้งหมดที่ [Releases](${REPO}/releases)\n`

  const commits = readCommits([...tags, ...(preview ? ['HEAD'] : [])])
  const shipped = new Set()

  const releases = [...tags].reverse()
  const same = await sameCode(releases, PATHS)
  const rendered = releases.map((tag, i) => {
    const prev = releases[i - 1]
    const picked = pick(info.get(tag).commit, commits, shipped)
    const heading = `${prev ? `[${tag}](${REPO}/compare/${prev}...${tag})` : tag} (${info.get(tag).date})`
    return {tag, heading, sameAs: same[i] ? prev : undefined, sections: sectionsOf(picked)}
  })

  if (preview) {
    const picked = pick(git('rev-parse', 'HEAD'), commits, shipped)
    if (!picked.length) return `ยังไม่มีอะไรใหม่หลัง ${tags[0]}`
    return render({tag: 'next', heading: `หลัง ${tags[0]} (ยังไม่ release)`, sections: sectionsOf(picked)}, commits)
  }

  const minors = new Map()
  for (const release of rendered.reverse()) {
    const minor = release.tag.split('.').slice(0, 2).join('.')
    minors.set(minor, [...(minors.get(minor) ?? []), render(release, commits)])
  }

  return `${[...minors]
  .map(([minor, list]) => [`## ${minor}`, readNote(minor, commits).summary, ...list].filter(Boolean).join('\n\n'))
  .join('\n\n')}
`
}

if (import.meta.main) console.log(await build({preview: process.argv.includes('--preview')}))
