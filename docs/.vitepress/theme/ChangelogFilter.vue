<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import type {Release} from '../lib/changelog'
import {changelogState} from './changelog-state'

const props = defineProps<{releases: Release[]}>()

const from = ref('')
const breakingOnly = ref(false)
const query = ref('')
const copied = ref(false)
// ข้อความของแต่ละรุ่น อ่านจากหน้าที่ render แล้ว จะได้ไม่ต้องส่งเนื้อหามาอีกชุด
const texts = ref(new Map<string, string>())

const latest = computed(() => props.releases[0])
const command = computed(
  () =>
    `go get github.com/pskclub/mine-core/v2@${latest.value.version}`,
)

// รายการเรียงใหม่ไปเก่าอยู่แล้ว รุ่นที่ใหม่กว่าคือทุกตัวที่อยู่ก่อนหน้า
const newer = computed(() =>
  from.value
    ? props.releases.slice(0, props.releases.findIndex((r) => r.version === from.value))
    : props.releases,
)
const breaking = computed(() => newer.value.filter((r) => r.breaking))

const shown = computed(() => {
  const words = query.value.toLowerCase().split(/\s+/).filter(Boolean)
  return (breakingOnly.value ? breaking.value : newer.value).filter((r) => {
    const text = texts.value.get(r.version) ?? ''
    return words.every((word) => text.includes(word))
  })
})
const filtering = computed(() => Boolean(from.value || breakingOnly.value || query.value.trim()))

const anchor = (version: string) => `#${version.replaceAll('.', '-')}`
const reset = () => {
  from.value = ''
  breakingOnly.value = false
  query.value = ''
}

const copy = async () => {
  await navigator.clipboard.writeText(command.value)
  copied.value = true
  setTimeout(() => (copied.value = false), 2000)
}

onMounted(() => {
  texts.value = new Map(
    [...document.querySelectorAll<HTMLElement>('.cl-release')].map((el) => [
      el.dataset.version!,
      el.textContent!.toLowerCase(),
    ]),
  )
  // ลิงก์ที่ส่งต่อกันได้: /v2/changelog?from=v2.15.0&breaking
  const params = new URLSearchParams(location.search)
  const wanted = params.get('from')?.replace(/^v?/, 'v')
  if (props.releases.some((r) => r.version === wanted)) from.value = wanted!
  breakingOnly.value = params.has('breaking')

  watch(
    [shown, filtering],
    () => {
      changelogState.visible = filtering.value ? new Set(shown.value.map((r) => r.version)) : null
    },
    {immediate: true},
  )
  watch([from, breakingOnly], () => {
    const search = [from.value && `from=${from.value}`, breakingOnly.value && 'breaking']
      .filter(Boolean)
      .join('&')
    history.replaceState(history.state, '', `${location.pathname}${search && `?${search}`}`)
  })
})
onBeforeUnmount(() => (changelogState.visible = null))
</script>

<template>
  <div class="cl-filter" :class="{'only-breaking': breakingOnly}">
    <div class="controls">
      <label class="field">
        <span>ใช้รุ่นไหนอยู่</span>
        <select v-model="from">
          <option value="">ดูทุกรุ่น</option>
          <option v-for="r in releases" :key="r.version" :value="r.version">{{ r.version }}</option>
        </select>
      </label>
      <label class="field grow">
        <span>ค้นในหน้านี้</span>
        <input v-model="query" type="search" placeholder="เช่น order_by, sentry, S3" />
      </label>
      <label class="check">
        <input v-model="breakingOnly" type="checkbox" />
        เฉพาะที่ต้องแก้ก่อนอัป
      </label>
    </div>

    <div class="summary" aria-live="polite">
      <p v-if="from && from === latest.version">{{ from }} เป็นรุ่นล่าสุดแล้ว</p>
      <template v-else-if="from">
        <p>
          จาก {{ from }} ไป <strong>{{ latest.version }}</strong> ผ่าน {{ newer.length }} รุ่น
          <template v-if="breaking.length">
            ต้องแก้โค้ดตาม <strong>{{ breaking.length }} รุ่น</strong>:
            <template v-for="(r, i) in breaking" :key="r.version">
              <a :href="anchor(r.version)">{{ r.version }}</a>{{ i < breaking.length - 1 ? ', ' : '' }}
            </template>
          </template>
          <template v-else>ไม่มีรุ่นที่ระบุว่าต้องแก้โค้ดตาม</template>
        </p>
        <div class="command">
          <code>{{ command }}</code>
          <button type="button" @click="copy">{{ copied ? 'คัดลอกแล้ว' : 'คัดลอก' }}</button>
        </div>
      </template>
      <p v-else>
        ล่าสุด <a :href="anchor(latest.version)">{{ latest.version }}</a> เมื่อ {{ latest.date }}
        ทั้งหมด {{ releases.length }} รุ่น ต้องแก้โค้ดตาม {{ breaking.length }} รุ่น
      </p>
      <p v-if="filtering && !shown.length && from !== latest.version" class="empty">
        ไม่มีรุ่นที่ตรงกับตัวกรองนี้
        <button type="button" class="text" @click="reset">ล้างตัวกรอง</button>
      </p>
      <p v-else-if="query.trim()">พบใน {{ shown.length }} รุ่น</p>
    </div>
  </div>
</template>

<style scoped>
.cl-filter {
  margin: 24px 0 0;
  padding: 16px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 12px;
  background: var(--vp-c-bg-soft);
}

.controls {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 12px 16px;
}

.field span {
  display: block;
  margin-bottom: 4px;
  font-size: 13px;
  line-height: 20px;
  color: var(--vp-c-text-2);
}

.field.grow {
  flex: 1 1 200px;
}

select,
input[type='search'] {
  width: 100%;
  min-width: 132px;
  height: 40px;
  padding: 0 12px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 8px;
  background-color: var(--vp-c-bg);
  color: var(--vp-c-text-1);
  /* 16px ขึ้นไป iOS จะไม่ซูมหน้าเองตอนแตะ */
  font-size: 16px;
}

select {
  appearance: auto;
}

select:focus-visible,
input:focus-visible,
button:focus-visible {
  outline: 2px solid var(--vp-c-brand-1);
  outline-offset: 1px;
}

.check {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 40px;
  font-size: 14px;
  cursor: pointer;
}

.check input {
  width: 18px;
  height: 18px;
  accent-color: var(--vp-c-brand-1);
}

.summary {
  margin-top: 12px;
  font-size: 14px;
}

.summary p {
  margin: 0;
  line-height: 1.7;
}

.command {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 8px;
}

.command code {
  flex: 1 1 auto;
  min-width: 0;
  padding: 9px 12px;
  overflow-wrap: anywhere;
  border-radius: 8px;
  background: var(--vp-c-default-soft);
  color: var(--vp-c-text-1);
  font-size: 13px;
  line-height: 20px;
}

.command button {
  flex: none;
  height: 38px;
  padding: 0 14px;
  border-radius: 8px;
  background: var(--vp-button-brand-bg);
  color: #fff;
  font-size: 13px;
  font-weight: 500;
}

.command button:hover {
  background: var(--vp-button-brand-hover-bg);
}

.text {
  color: var(--vp-c-brand-1);
  font-weight: 500;
  text-decoration: underline;
  text-underline-offset: 2px;
}
</style>
