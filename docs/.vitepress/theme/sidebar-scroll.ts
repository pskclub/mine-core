import {nextTick, onMounted, watch} from 'vue'
import {useRoute} from 'vitepress'

/**
 * เลื่อนเมนูซ้ายไปหาหน้าที่กำลังอ่าน
 *
 * เข้ามาจากผลค้นหาหรือลิงก์ เมนูจะอยู่บนสุดเสมอ หน้าที่อยู่ลึกจึงมองไม่เห็นว่าตัวเอง
 * อยู่ตรงไหน เลื่อนเฉพาะเมื่อมองไม่เห็นอยู่แล้ว คนที่กดจากเมนูเองจะได้ไม่เสียตำแหน่ง
 */
export const useSidebarScroll = () => {
  const route = useRoute()

  const reveal = async () => {
    await nextTick()
    // กลุ่มที่พับอยู่กางหลังจาก DOM อัปเดตรอบแรก รออีกเฟรมให้ตำแหน่งนิ่ง
    requestAnimationFrame(() => {
      const sidebar = document.querySelector<HTMLElement>('.VPSidebar')
      const active = sidebar?.querySelector<HTMLElement>('.VPSidebarItem.is-link.is-active')
      if (!sidebar || !active) return

      const box = sidebar.getBoundingClientRect()
      const item = active.getBoundingClientRect()
      // หัวเมนูทับขอบบนของ sidebar อยู่ จึงเผื่อระยะไว้
      if (item.top >= box.top + 80 && item.bottom <= box.bottom - 40) return
      sidebar.scrollTop += item.top - box.top - box.height / 3
    })
  }

  onMounted(reveal)
  watch(() => route.path, reveal, {flush: 'post'})
}
