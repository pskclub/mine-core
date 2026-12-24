// จัดหน้า changelog ให้กรองได้ โดยที่ markdown ยังเป็นไฟล์ CHANGELOG.md ธรรมดา
//
// ปลั๊กอินนี้ครอบแต่ละ minor, แต่ละรุ่น และแต่ละหมวดด้วย component ตอน render และวาง
// ตัวเลือกรุ่นไว้ก่อนหัวข้อแรก เนื้อหาทั้งหมดจึงอยู่ใน HTML ตั้งแต่ build: ปิด JavaScript
// ก็ยังอ่านได้ครบ และลิงก์ไปที่รุ่นไหนก็ได้

import {SECTIONS} from '../../../scripts/changelog.mjs'

export interface Release {
  version: string
  date: string
  breaking: boolean
}

const isChangelog = (path?: string) => /(^|\/)changelog\.md$/.test(path ?? '')

export const changelogPage = (md: any) => {
  md.core.ruler.push('changelog_page', (state: any) => {
    if (!isChangelog(state.env?.relativePath)) return

    const out: any[] = []
    const releases: Release[] = []
    const open: string[] = [] // tag ปิดที่ค้างอยู่ ระดับ h2, h3, h4
    let filterAt = -1

    const html = (content: string) => {
      const token = new state.Token('html_block', '', 0)
      token.content = `${content}\n`
      return token
    }
    const closeTo = (depth: number) => {
      while (open.length > depth) out.push(html(open.pop()!))
    }

    state.tokens.forEach((token: any, i: number) => {
      const level = token.type === 'heading_open' ? Number(token.tag.slice(1)) : 0
      if (level >= 2 && level <= 4) {
        const title = state.tokens[i + 1].children
          .filter((t: any) => t.type === 'text')
          .map((t: any) => t.content)
          .join('')
          .trim()

        if (filterAt < 0) filterAt = out.length
        closeTo(level - 2)
        if (level === 2) {
          out.push(html(`<ChangelogGroup minor="${title}">`))
          open.push('</ChangelogGroup>')
        } else if (level === 3) {
          const date = /\d{4}-\d{2}-\d{2}/.exec(state.tokens[i + 4]?.content ?? '')?.[0] ?? ''
          releases.push({version: title, date, breaking: false})
          out.push(html(`<ChangelogGroup version="${title}">`))
          open.push('</ChangelogGroup>')
        } else {
          const breaking = title === SECTIONS.breaking
          if (breaking) releases.at(-1)!.breaking = true
          out.push(html(`<section class="cl-section${breaking ? ' is-breaking' : ''}">`))
          open.push('</section>')
        }
      }
      out.push(token)
    })
    closeTo(0)

    const data = JSON.stringify(releases).replaceAll('"', '&quot;')
    out.splice(filterAt, 0, html(`<ChangelogFilter :releases="${data}" />`))
    state.tokens = out
  })
}
