<script setup lang="ts">
import {computed, ref} from 'vue'
import {useData, withBase} from 'vitepress'

interface Recipe {
  slug: string
  title: string
  summary: string
  group: string
  tags: string[]
  uses: string[]
}

const {frontmatter} = useData()
const recipes = computed<Recipe[]>(() => frontmatter.value.recipes ?? [])
const groups = computed<Record<string, string>>(() => frontmatter.value.groups ?? {})

const text = ref('')
const group = ref('')

// ทุกคำที่พิมพ์ต้องเจอ จะอยู่ในชื่อ คำอธิบาย คำค้น หรือชื่อฟังก์ชันก็ได้
const matches = (r: Recipe) => {
  const hay = [r.title, r.summary, ...r.tags, ...r.uses].join(' ').toLowerCase()
  return text.value.toLowerCase().split(/\s+/).every((word) => hay.includes(word))
}
const found = computed(() => recipes.value.filter(matches))
const count = (id: string) => found.value.filter((r) => !id || r.group === id).length

const sections = computed(() =>
  Object.entries(groups.value)
    .filter(([id]) => !group.value || group.value === id)
    .map(([id, title]) => ({id, title, items: found.value.filter((r) => r.group === id)}))
    .filter((s) => s.items.length))
const total = computed(() => sections.value.reduce((n, s) => n + s.items.length, 0))

const clear = () => {
  text.value = ''
  group.value = ''
}
</script>

<template>
  <div class="finder">
    <div class="controls">
      <input
        v-model="text"
        type="search"
        placeholder="เช่น อัปโหลดไฟล์, ค่าซ้ำ, DBTransaction"
        aria-label="ค้นหาตัวอย่าง"
      >
      <div class="groups" role="group" aria-label="เลือกหมวด">
        <button type="button" :aria-pressed="!group" @click="group = ''">ทั้งหมด <span>{{ count('') }}</span></button>
        <button
          v-for="(title, id) in groups"
          :key="id"
          type="button"
          :aria-pressed="group === id"
          @click="group = group === id ? '' : String(id)"
        >{{ title }} <span>{{ count(String(id)) }}</span></button>
      </div>
      <p class="sr-only" role="status">พบ {{ total }} เรื่อง</p>
    </div>

    <section v-for="s in sections" :key="s.id">
      <h2 :id="s.id">{{ s.title }}</h2>
      <ul>
        <li v-for="r in s.items" :key="r.slug">
          <a :href="withBase(`/v2/recipes/${r.slug}`)">
            <strong>{{ r.title }}</strong>
            <span>{{ r.summary }}</span>
          </a>
        </li>
      </ul>
    </section>

    <div v-if="!total" class="empty">
      <p>ไม่มีตัวอย่างที่ตรงกับ “{{ text }}”</p>
      <button type="button" @click="clear">ดูทั้งหมด</button>
    </div>
  </div>
</template>

<style scoped>
.controls {
  margin: 24px 0 8px;
}

input {
  width: 100%;
  padding: 10px 14px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 8px;
  background: var(--vp-c-bg-alt);
  color: var(--vp-c-text-1);
  font: 16px/24px var(--vp-font-family-base);
  transition: border-color 0.25s;
}

input::placeholder {
  color: var(--vp-c-text-2);
}

input:focus {
  border-color: var(--vp-c-brand-1);
  outline: none;
}

.groups {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 12px;
}

.groups button {
  padding: 4px 12px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 999px;
  font-size: 14px;
  line-height: 24px;
  color: var(--vp-c-text-1);
  transition: border-color 0.25s, background-color 0.25s;
}

.groups button:hover {
  border-color: var(--vp-c-brand-1);
}

.groups button[aria-pressed='true'] {
  border-color: var(--vp-c-brand-1);
  background: var(--vp-c-brand-soft);
  color: var(--vp-c-brand-1);
}

.groups span {
  color: var(--vp-c-text-2);
  font-variant-numeric: tabular-nums;
}

button:focus-visible,
a:focus-visible {
  outline: 2px solid var(--vp-c-brand-1);
  outline-offset: 2px;
}

.vp-doc h2 {
  margin: 32px 0 12px;
  padding-top: 0;
  border-top: 0;
  font-size: 18px;
}

.vp-doc ul {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 280px), 1fr));
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.vp-doc li {
  margin: 0;
}

.vp-doc a {
  display: block;
  height: 100%;
  padding: 14px 16px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 8px;
  font-weight: 400;
  text-decoration: none;
  transition: border-color 0.25s;
}

.vp-doc a:hover {
  border-color: var(--vp-c-brand-1);
}

.vp-doc strong {
  display: block;
  font-size: 15px;
  line-height: 1.5;
  color: var(--vp-c-text-1);
}

.vp-doc a:hover strong {
  color: var(--vp-c-brand-1);
}

.vp-doc a span {
  display: block;
  margin-top: 4px;
  font-size: 14px;
  line-height: 1.6;
  color: var(--vp-c-text-2);
}

.empty {
  margin-top: 24px;
  padding: 32px 16px;
  border-radius: 8px;
  background: var(--vp-c-bg-alt);
  text-align: center;
}

.empty button {
  color: var(--vp-c-brand-1);
  font-weight: 500;
}

.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  margin: 0;
  overflow: hidden;
  clip-path: inset(50%);
}
</style>
