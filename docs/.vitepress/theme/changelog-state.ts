import {reactive} from 'vue'

/** ตัวกรองของหน้า changelog: ChangelogFilter เขียน, ChangelogGroup อ่าน */
export const changelogState = reactive({
  /** รุ่นที่แสดง หรือ null เมื่อยังไม่ได้กรอง */
  visible: null as Set<string> | null,
})
