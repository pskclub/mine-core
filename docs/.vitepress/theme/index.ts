import type {EnhanceAppContext} from 'vitepress'
import DefaultTheme from 'vitepress/theme'
import {h} from 'vue'
import '@fontsource-variable/noto-sans-thai'
import ChangelogFilter from './ChangelogFilter.vue'
import ChangelogGroup from './ChangelogGroup.vue'
import DocsVersion from './DocsVersion.vue'
import PageActions from './PageActions.vue'
import RecipeFinder from './RecipeFinder.vue'
import HeroCode from './hero-code.md'
import {useSidebarScroll} from './sidebar-scroll'
import './custom.css'

export default {
  extends: DefaultTheme,
  Layout: () =>
    h(DefaultTheme.Layout, null, {
      'home-hero-image': () => h('div', {class: 'hero-code vp-doc'}, h(HeroCode)),
      'doc-before': () => h(PageActions),
      'sidebar-nav-before': () => h(DocsVersion),
    }),
  enhanceApp({app}: EnhanceAppContext) {
    app.component('ChangelogFilter', ChangelogFilter)
    app.component('ChangelogGroup', ChangelogGroup)
    app.component('RecipeFinder', RecipeFinder)
  },
  setup() {
    useSidebarScroll()
  },
}
