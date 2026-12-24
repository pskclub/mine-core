<script setup lang="ts">
import {computed} from 'vue'
import {changelogState} from './changelog-state'

// ครอบหนึ่ง minor (มีหลายรุ่นข้างใน) หรือหนึ่งรุ่น ซ่อนทั้งก้อนเมื่อไม่มีอะไรตรงกับตัวกรอง
const props = defineProps<{minor?: string; version?: string}>()

const shown = computed(() => {
  const {visible} = changelogState
  if (!visible) return true
  if (props.version) return visible.has(props.version)
  return [...visible].some((version) => version.startsWith(`${props.minor}.`))
})
</script>

<template>
  <div v-show="shown" :class="version ? 'cl-release' : 'cl-minor'" :data-version="version">
    <slot />
  </div>
</template>
