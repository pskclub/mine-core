// ชื่อ ที่อยู่ และเลขรุ่นของเว็บเอกสาร ทุกสคริปต์และ config อ่านจากที่นี่ที่เดียว

import {execFileSync} from 'node:child_process'
import {dirname, join} from 'node:path'
import {fileURLToPath} from 'node:url'

export const root = join(dirname(fileURLToPath(import.meta.url)), '..')

export const NAME = 'mine-core'
export const MODULE = 'github.com/pskclub/mine-core/v2'
export const REPO = 'https://github.com/pskclub/mine-core'
export const TEMPLATE = 'https://github.com/pskclub/mine-core-template'

// GitHub Pages ของ repo เปิดที่ /mine-core/ ไม่ใช่ที่ราก ลิงก์ใน markdown และเมนู VitePress เติมให้เอง
// ส่วน href ที่เขียนเองใน component ต้องผ่าน withBase()
export const BASE = '/mine-core/'
export const SITE = 'https://pskclub.github.io/mine-core'

const git = (...args) =>
  execFileSync('git', args, {cwd: root, encoding: 'utf8', maxBuffer: 1 << 28, stdio: ['ignore', 'pipe', 'ignore']}).trimEnd()

const semver = (tag) => tag.slice(1).split('.').map(Number)
export const newestFirst = (a, b) => {
  const [x, y] = [semver(a), semver(b)]
  return y[0] - x[0] || y[1] - x[1] || y[2] - x[2]
}

/**
 * tag ของ module v2 เรียงใหม่ไปเก่า ไม่นับ tag ที่ v2/go.mod ไม่ได้ประกาศ module นี้: v2.0.0 ถึง v2.1.0
 * ตั้งไว้ก่อนจะมีโฟลเดอร์ v2/ และ go get ไม่ได้ (เงื่อนไขเดียวกับ .github/workflows/release.yml)
 *
 * clone ที่ไม่มี tag ได้รายการว่าง เว็บยัง build ได้ แค่ไม่บอกเลขรุ่น
 */
export const releaseTags = () => {
  let tags = []
  try {
    tags = git('tag', '--list', 'v2.*').split('\n').filter((t) => /^v2\.\d+\.\d+$/.test(t))
  } catch { /* ไม่ใช่ git repo เช่นไฟล์ zip จาก GitHub */ }
  return tags.sort(newestFirst).filter((tag) => {
    try {
      return git('show', `${tag}:v2/go.mod`).split('\n').some((l) => l.trim() === `module ${MODULE}`)
    } catch {
      return false
    }
  })
}

/** v2.5.0 หรือ v2 เมื่อไม่รู้เลขรุ่น */
export const VERSION = releaseTags()[0] ?? 'v2'
