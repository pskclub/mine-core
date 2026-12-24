<script setup lang="ts">
import {useData, withBase} from 'vitepress'

const {theme} = useData()
</script>

<template>
  <a class="docs-version" :href="withBase('/v2/changelog')">
    <strong>เอกสารของ {{ theme.docsVersion.version }}</strong>
    <span>{{ theme.docsVersion.builtAt }} · Changelog</span>
  </a>
</template>

<style scoped>
.docs-version {
  display: block;
  margin: 16px 0 12px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--vp-c-default-soft);
  line-height: 1.5;
  transition: background-color 0.25s;
}

.docs-version:hover {
  background: var(--vp-c-brand-soft);
}

.docs-version strong,
.docs-version span {
  display: block;
}

.docs-version strong {
  font-size: 13px;
  font-weight: 600;
  color: var(--vp-c-text-1);
}

.docs-version span {
  font-size: 12px;
  color: var(--vp-c-text-2);
}
</style>
