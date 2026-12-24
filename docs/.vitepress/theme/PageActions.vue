<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {useData, useRoute, withBase} from 'vitepress'

// ทุกหน้ามีไฟล์ .md คู่กัน (scripts/build-ai-files.mjs) ปุ่มนี้หยิบไฟล์นั้นไปให้ AI
const SITE = 'https://pskclub.github.io/mine-core' // ตรงกับ scripts/site.mjs
const {page, frontmatter} = useData()
const route = useRoute()

const file = computed(() => `/${page.value.relativePath}`)
const prompt = computed(() => encodeURIComponent(`อ่าน ${SITE}${file.value} ก่อน แล้วช่วยฉันเรื่อง `))
const show = computed(() => !page.value.isNotFound && frontmatter.value.pageActions !== false)

const root = ref<HTMLElement>()
const open = ref(false)
const state = ref<'idle' | 'done' | 'failed'>('idle')
let timer: ReturnType<typeof setTimeout> | undefined

const label = computed(() => ({idle: 'คัดลอกให้ AI', done: 'คัดลอกแล้ว', failed: 'คัดลอกไม่ได้'})[state.value])

const copy = async () => {
  open.value = false
  const text = fetch(withBase(file.value)).then((res) => {
    if (!res.ok) throw new Error(String(res.status))
    return res.text()
  })
  try {
    // Safari ยอมให้เขียน clipboard เฉพาะตอนที่ยังอยู่ในการกดปุ่ม จึงส่ง promise เข้าไปเลย ไม่รอโหลดก่อน
    if (typeof ClipboardItem !== 'undefined' && navigator.clipboard.write) {
      const blob = text.then((t) => new Blob([t], {type: 'text/plain'}))
      await navigator.clipboard.write([new ClipboardItem({'text/plain': blob})])
    } else {
      await navigator.clipboard.writeText(await text)
    }
    state.value = 'done'
  } catch {
    state.value = 'failed'
  }
  clearTimeout(timer)
  timer = setTimeout(() => (state.value = 'idle'), 2000)
}

const outside = (e: MouseEvent) => {
  if (!root.value?.contains(e.target as Node)) open.value = false
}
const escape = (e: KeyboardEvent) => {
  if (e.key !== 'Escape' || !open.value) return
  open.value = false
  root.value?.querySelector<HTMLElement>('.more')?.focus()
}
onMounted(() => {
  document.addEventListener('click', outside)
  document.addEventListener('keydown', escape)
})
onBeforeUnmount(() => {
  document.removeEventListener('click', outside)
  document.removeEventListener('keydown', escape)
  clearTimeout(timer)
})
watch(() => route.path, () => {
  open.value = false
  state.value = 'idle'
})
</script>

<template>
  <div v-if="show" ref="root" class="page-actions">
    <div class="split">
      <button type="button" class="copy" :class="state" @click="copy">
        <svg v-if="state === 'done'" viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12.5 4.5 4.5L19 7.5" /></svg>
        <svg v-else viewBox="0 0 24 24" aria-hidden="true">
          <rect x="9" y="9" width="11" height="11" rx="2" /><path d="M5 15V6a2 2 0 0 1 2-2h8" />
        </svg>
        <span aria-live="polite">{{ label }}</span>
      </button>
      <button
        type="button" class="more" aria-label="วิธีอื่นในการส่งหน้านี้ให้ AI" aria-haspopup="true"
        :aria-expanded="open" @click="open = !open"
      >
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="m7 10 5 5 5-5" /></svg>
      </button>
    </div>
    <div v-show="open" class="menu">
      <a :href="`https://claude.ai/new?q=${prompt}`" target="_blank" rel="noopener">ถาม Claude จากหน้านี้</a>
      <a :href="`https://chatgpt.com/?q=${prompt}`" target="_blank" rel="noopener">ถาม ChatGPT จากหน้านี้</a>
      <a :href="withBase(file)" target="_blank">ดูเป็น Markdown</a>
      <a class="setup" :href="withBase('/v2/use-with-ai')">ติดตั้งให้ AI รู้จัก mine-core</a>
    </div>
  </div>
</template>

<style scoped>
.page-actions {
  position: relative;
  z-index: 5;
  width: fit-content;
  margin: 0 0 12px;
  font-size: 13px;
  font-weight: 500;
}

/* ชื่อหน้าตัดบรรทัดอ้อมปุ่มเอง ไม่ต้องกันที่ไว้ */
@media (min-width: 640px) {
  .page-actions {
    float: right;
    margin: 2px 0 8px 20px;
  }
}

.split {
  display: flex;
  border: 1px solid var(--vp-c-divider);
  border-radius: 8px;
  background: var(--vp-c-bg);
}

.split button {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  color: var(--vp-c-text-2);
  transition: color 0.25s, background-color 0.25s;
}

.split button:hover,
.more[aria-expanded='true'] {
  color: var(--vp-c-brand-1);
  background: var(--vp-c-bg-alt);
}

.copy {
  min-width: 116px;
  padding: 0 10px;
  border-radius: 7px 0 0 7px;
}

.copy.done {
  color: var(--vp-c-green-1);
}

.copy.failed {
  color: var(--vp-c-danger-1);
}

.more {
  padding: 0 8px;
  border-left: 1px solid var(--vp-c-divider);
  border-radius: 0 7px 7px 0;
}

svg {
  width: 16px;
  height: 16px;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.75;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.menu {
  position: absolute;
  top: calc(100% + 6px);
  left: 0;
  width: max-content;
  padding: 6px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 10px;
  background: var(--vp-c-bg-elv);
  box-shadow: var(--vp-shadow-3);
}

@media (min-width: 640px) {
  .menu {
    right: 0;
    left: auto;
  }
}

.menu a {
  display: block;
  padding: 6px 12px;
  border-radius: 6px;
  font-size: 14px;
  line-height: 24px;
  color: var(--vp-c-text-1);
}

.menu a:hover {
  color: var(--vp-c-brand-1);
  background: var(--vp-c-default-soft);
}

.menu .setup {
  margin-top: 6px;
  border-top: 1px solid var(--vp-c-divider);
  border-radius: 0 0 6px 6px;
  padding-top: 10px;
}

button:focus-visible,
a:focus-visible {
  outline: 2px solid var(--vp-c-brand-1);
  outline-offset: 2px;
}

@media print {
  .page-actions {
    display: none;
  }
}
</style>
