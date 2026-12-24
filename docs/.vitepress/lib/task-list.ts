// `- [ ] ข้อที่ต้องตรวจ` เป็นช่องติ๊กจริง markdown-it ไม่รู้จักรูปนี้จึงแสดงวงเล็บเปล่าๆ
// ติ๊กได้ระหว่างไล่ตรวจ แต่ไม่เก็บไว้ โหลดหน้าใหม่ก็เริ่มใหม่

export const taskList = (md: any) => {
  md.core.ruler.push('task_list', (state: any) => {
    state.tokens.forEach((token: any, i: number) => {
      if (token.type !== 'inline' || state.tokens[i - 2]?.type !== 'list_item_open') return
      const first = token.children?.[0]
      const box = first?.type === 'text' && /^\[([ x])\] /.exec(first.content)
      if (!box) return

      first.content = first.content.slice(box[0].length)
      const open = new state.Token('html_inline', '', 0)
      open.content = `<label><input type="checkbox"${box[1] === 'x' ? ' checked' : ''}><span>`
      const close = new state.Token('html_inline', '', 0)
      close.content = '</span></label>'
      token.children.unshift(open)
      token.children.push(close)
      state.tokens[i - 2].attrJoin('class', 'task')
    })
  })
}
