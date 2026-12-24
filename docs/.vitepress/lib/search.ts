// ตั้งค่า local search ให้ใช้กับเอกสารภาษาไทยได้จริง
//
// ค่า default ของ MiniSearch ตัดคำที่ช่องว่างกับเครื่องหมาย ภาษาไทยไม่เว้นวรรค
// ระหว่างคำ ทั้งวลีจึงกลายเป็น "คำ" เดียว และค้นเจอเฉพาะเมื่อคำที่ค้นอยู่ต้นวลีพอดี
//
// ฟังก์ชันที่อยู่ใต้ miniSearch ถูก VitePress แปลงเป็น string แล้วส่งไปรันในเบราว์เซอร์
// แต่ละตัวจึงต้องจบในตัวเอง: อ้างตัวแปรหรือ import นอกฟังก์ชันไม่ได้

/** ตัดคำ: ช่วงที่เป็นไทยใช้ Intl.Segmenter ที่เหลือเหมือน default */
export const tokenize = (text: string): string[] => {
  const words = text.normalize('NFC').split(/[\n\r\p{Z}\p{P}]+/u)
  const g = globalThis as any
  // เบราว์เซอร์ที่ไม่มี Segmenter ยังค้นได้เท่าเดิม ไม่พัง
  if (!g.__thaiSegmenter && !(Intl as any).Segmenter) return words
  g.__thaiSegmenter ??= new (Intl as any).Segmenter('th', {granularity: 'word'})
  const tokens = words.flatMap((word) =>
    /[\u0e00-\u0e7f]/.test(word)
      ? [...g.__thaiSegmenter.segment(word)]
          .filter((s: any) => s.isWordLike)
          .map((s: any) => s.segment)
      : [word],
  )
  // เก็บ JOB_NOT_FOUND ทั้งคำไว้ด้วย ไม่งั้นแยกไม่ออกจาก JOB_RUN_NOT_FOUND ที่ขึ้นต้นด้วย _
  // เพื่อไม่ให้คนที่ค้น "cache" ได้หน้าที่มี CACHE_HOST, CACHE_PORT, … มาก่อน
  return [...tokens, ...(text.match(/[a-z0-9]+(?:_[a-z0-9]+)+/gi) ?? []).map((t) => `_${t}`)]
}

/**
 * ตัดคำของ "คำค้น" — ต่างจากฝั่ง index ตรงที่แปลงคำที่คนพิมพ์ให้เป็นคำที่เอกสารใช้ก่อน
 * เอกสารเขียน "pagination" ไม่เคยเขียน "แบ่งหน้า" ต่อให้ตัดคำถูกก็ไม่มีทางเจอ
 */
export const tokenizeQuery = (text: string): string[] => {
  const aliases: [RegExp, string][] = [
    [/(ยกเลิก|หยุด|cancel|stop) *(งาน|jobs?|runs?)/gi, ' cancel run หยุด '],
    [/แบ่งหน้า/g, ' pagination '],
    [/(อัป|อัพ)โหลด(ไฟล์)?/g, ' upload อัปโหลด '],
    [/ดาวน์โหลด(ไฟล์)?/g, ' download ดาวน์โหลด '],
    [/(ส่ง)?(อีเมล์|อีเมล|เมล์)/g, ' email mailer '],
    [/แจ้งเตือน/g, ' push notification '],
    [/(ล็อกอิน|ล็อคอิน|เข้าสู่ระบบ|ยืนยันตัวตน)/g, ' authentication login '],
    [/(สิทธิ์|สิทธิ)/g, ' role guard สิทธิ์ '],
    [/ฐานข้อมูล/g, ' database ฐานข้อมูล '],
    [/ตั้งเวลา/g, ' scheduler cron '],
    [/(ตรวจสอบข้อมูล|ตรวจข้อมูล)/g, ' validation '],
    [/(ข้อผิดพลาด|เออเร่อ|เออเรอร์)/g, ' error '],
    [/(เขียนเทส|ทดสอบ|เทสต์|เทส)/g, ' testing ทดสอบ '],
    [/(คิว)/g, ' queue คิว '],
    [/(แคช)/g, ' cache '],
    [/(ย้ายจาก|ย้ายมา|อัปเกรดจาก|migrate from|migrating from|upgrade from) *v1/gi, ' migration v1 '],
    [/(stuck|hung|zombie|orphaned) *(jobs?|runs?)/gi, ' stuck run running ค้าง '],
    [/(jobs?|runs?|งาน) *(ที่)?ค้าง/gi, ' run running ค้าง '],
    [/(ซ่อน|ปิดบัง|hide|mask) *(ค่า)?(ใน)? *(sql|query|log)( *(values?|ค่า))?/gi, ' HIDE VALUES sql log '],
  ]
  // คำเชื่อมที่อยู่แทบทุกหน้า ปล่อยไว้มีแต่ดันหน้าที่ไม่เกี่ยวขึ้นมา
  const stop = new Set(
    ('ที่ ของ และ หรือ ใน ให้ ได้ เป็น มี จะ ก็ ว่า แล้ว ไป มา กับ การ ความ ยังไง อย่างไร ' +
      'ไง วิธี ทำ ต้อง อยู่ นี้ นั้น the a an of to in is how do i for and or with').split(' '),
  )
  let query = text.normalize('NFC')
  for (const [from, to] of aliases) query = query.replace(from, to)
  const words = query.split(/[\n\r\p{Z}\p{P}]+/u)
  const g = globalThis as any
  if ((Intl as any).Segmenter) {
    g.__thaiSegmenter ??= new (Intl as any).Segmenter('th', {granularity: 'word'})
  }
  const tokens = words.flatMap((word) =>
    g.__thaiSegmenter && /[\u0e00-\u0e7f]/.test(word)
      ? [...g.__thaiSegmenter.segment(word)]
          .filter((s: any) => s.isWordLike)
          .map((s: any) => s.segment)
      : [word],
  )
  tokens.push(...(text.match(/[a-z0-9]+(?:_[a-z0-9]+)+/gi) ?? []).map((t) => `_${t}`))
  const useful = tokens.filter((t) => t && !stop.has(t.toLowerCase()))
  return [...new Set(useful.length ? useful : tokens)]
}

const heading = (id: string, text: string) =>
  `<h3 id="${id}">${text} <a class="header-anchor" href="#${id}">#</a></h3>`

/**
 * หน้า API reference เก็บเข้า index เฉพาะที่คนใช้ค้น: ชื่อ คำอธิบาย และชื่อ field
 * ของ method กับ constructor เอาแค่ย่อหน้าแรก
 * โค้ดเต็มทำให้ index โตเกือบเท่าตัว และทุกหน้าที่มี ctx กับ error ในโค้ดจะแย่งที่คู่มือ
 */
const apiForSearch = (html: string) => {
  const intro = html.indexOf('<h2')
  const body = html
    .slice(Math.max(intro, 0))
    .replace(/<p>(ดูต่อ|source): .*?<\/p>/gs, '')
    .replace(/<div class="language-.*?<\/pre>.*?<\/div>/gs, (block) => {
      const code = block.replace(/<[^>]+>/g, '').replaceAll('Copy', '')
      if (!/^\s*(go)?\s*(type|const|var) /.test(code)) return ''
      const names = [...code.matchAll(/^\s+([A-Z]\w*)/gm)].map((m) => m[1])
      // ENVConfig มีร้อยกว่า field ค้นคำไหนก็เจอมันก่อน ทั้งที่หน้า ENV อธิบายไว้ดีกว่า
      return names.length > 40 ? '' : `<p>${names.join(' ')}</p>`
    })
    .replace(/(<\/h3>\s*<p>.*?<\/p>).*?(?=<h[23]|$)/gs, '$1')
  // ตารางบนสุดซ้ำกับหัวข้อข้างล่างทุกแถว
  return html.slice(0, Math.max(html.indexOf('<table'), 0)) + body
}

/** แต่ละแถวของหน้า error codes เป็นหัวข้อของตัวเอง ค้น code แล้วจะได้ไปถึงแถวนั้นเลย */
const errorCodesForSearch = (html: string) =>
  html.replace(/<tr>\s*<td[^>]*><a id="([^"]+)".*?<code>(.*?)<\/code><\/a><\/td>(.*?)<\/tr>/gs,
    (_, id, code, rest) => `${heading(id, code)}<p>${rest.replace(/<\/td>|<br>/g, ' ')}</p>`)

export const searchOptions = {
  // บอกชนิดของหน้าไว้หน้าชื่อ คู่มือ API และตัวอย่างมีหน้าชื่อซ้ำกันหลายหน้า ("Pagination",
  // "Repository") ผลค้นที่ไม่บอกแยกสองแถวนั้นไม่ออก
  // (_render รันตอน build อย่างเดียว ไม่ถูกส่งไปเบราว์เซอร์)
  _render(src: string, env: any, md: any) {
    const html = md.render(src, env)
    if (env.frontmatter?.search === false) return ''
    // changelog มีหัวข้อ "แก้บั๊ก" ซ้ำหลายร้อยอัน ใส่ทั้งหน้าจะกลบหน้าคู่มือ เก็บแค่ส่วนต้น
    // ให้หาหน้านี้เจอ ข้างในมีช่องค้นของตัวเอง
    if (env.frontmatter?.search === 'intro') return html.split('<h2')[0]
    const path: string = env.relativePath
    const kind = path.startsWith('v2/api/') ? 'API · ' : path.startsWith('v2/recipes/') ? 'ตัวอย่าง · ' : path.startsWith('v2/examples/') ? 'Examples · ' : ''
    // โค้ดเต็มท้าย recipe ซ้ำกับส่วนที่อธิบายไปแล้ว
    if (path.startsWith('v2/recipes/')) {
      return html.replace(/<h2 id="full-code"[\s\S]*$/, '').replace(/<h1([^>]*)>/, `<h1$1>${kind}`)
    }
    const text = path.startsWith('v2/api/')
      ? apiForSearch(html)
      : path === 'v2/error-codes.md' ? errorCodesForSearch(html) : html
    return path === 'index.md' ? text : text.replace(/<h1([^>]*)>/, `<h1$1>${kind}`)
  },
  miniSearch: {
    options: {tokenize},
    searchOptions: {
      tokenize: tokenizeQuery,
      boost: {title: 4, text: 2, titles: 1},
      // คำไทยสั้นและต่างกันแค่พยัญชนะเดียว fuzzy จะพาไปคนละความหมาย
      fuzzy: (term: string) => (/[\u0e00-\u0e7f]|^_/.test(term) || term.length < 4 ? false : 0.2),
      prefix: (term: string) => term.length > 1,
      // หน้าอธิบายมาก่อนหน้าตัวอย่างโค้ดและ API reference
      // แถวของ code ที่ค้นมาก่อนทุกหน้า แต่ถ้าค้นคำทั่วไปอย่าง "cache" ให้ error codes อยู่หลัง
      boostDocument: (id: string, term: string) =>
        id.includes('/v2/error-codes')
          ? (id.toLowerCase().endsWith(`#${term.slice(1)}`) ? 4 : 0.6) :
        /\/v2\/(examples|api)\//.test(id) ? 1 : id.includes('/v2/') ? 1.6 : 0.7,
    },
  },
  translations: {
    button: {buttonText: 'ค้นหา', buttonAriaLabel: 'ค้นหาในเอกสาร'},
    modal: {
      displayDetails: 'แสดงเนื้อหาใต้ผลค้นหา',
      resetButtonTitle: 'ล้างคำค้น',
      backButtonTitle: 'ปิดการค้นหา',
      noResultsText: 'ไม่พบผลลัพธ์สำหรับ',
      footer: {
        selectText: 'เปิด',
        navigateText: 'เลื่อน',
        closeText: 'ปิด',
      },
    },
  },
}
