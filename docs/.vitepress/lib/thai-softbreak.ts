// เบราว์เซอร์แสดงการขึ้นบรรทัดใน markdown เป็นช่องว่าง ภาษาอังกฤษไม่มีปัญหาเพราะคั่นคำ
// ด้วยช่องว่างอยู่แล้ว แต่ภาษาไทยจะได้ช่องว่างแทรกกลางวลี ("และการ แยกนี้คือ...")
//
// ปลั๊กอินนี้ตัดช่องว่างนั้นเมื่อสองฝั่งเป็นอักษรไทย ยกเว้นจุดที่ดูแล้วเป็นรอยต่อระหว่างประโยค

const THAI = /[\u0e00-\u0e7f]/
const ENDS_CLAUSE = /(ๆ|ฯ|แล้ว|เสมอ|เลย|ไม่ได้)$/
const STARTS_CLAUSE =
  /^(แต่|ถ้า|เพราะ|ดังนั้น|ส่วน|เช่น|ซึ่ง|หรือ|และ|ดู|เมื่อ|ตอน|จากนั้น|นอกจาก|อย่า|ห้าม|โดย|รอบ)/

// หน้าเหล่านี้ขึ้นบรรทัดใหม่เมื่อจบประโยคเท่านั้น ช่องว่างที่เบราว์เซอร์ใส่ให้จึงถูกอยู่แล้ว
const BREAKS_AT_SENTENCES = /^v2\/(recipes\/|cheatsheet|use-with-ai)/

const isMarker = (token: any) =>
  /^(strong|em|s|link)_(open|close)$/.test(token.type) ||
  (token.type === 'text' && token.content === '')

export const thaiSoftbreak = (md: any) => {
  md.core.ruler.push('thai_softbreak', (state: any) => {
    if (BREAKS_AT_SENTENCES.test(state.env?.relativePath ?? '')) return
    for (const block of state.tokens) {
      if (block.type !== 'inline' || !block.children) continue
      const tokens = block.children

      tokens.forEach((token: any, i: number) => {
        if (token.type !== 'softbreak') return

        // ข้าม marker (ตัวหนา, ลิงก์) เพื่อไปให้ถึงตัวอักษรจริง ส่วน inline code ไม่ข้าม
        // — ระหว่างไทยกับโค้ดต้องมีช่องว่างอยู่แล้ว
        let p = i - 1
        while (p >= 0 && isMarker(tokens[p])) p--
        let n = i + 1
        while (n < tokens.length && isMarker(tokens[n])) n++
        const before = tokens[p]?.type === 'text' ? tokens[p].content : ''
        const after = tokens[n]?.type === 'text' ? tokens[n].content.trimStart() : ''

        if (!THAI.test(before.slice(-1)) || !THAI.test(after.slice(0, 1))) return
        if (ENDS_CLAUSE.test(before) || STARTS_CLAUSE.test(after)) return

        token.type = 'text'
        token.content = ''
      })
    }
  })
}
