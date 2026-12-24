import {readFileSync} from 'node:fs'
import {join} from 'node:path'
import {fileURLToPath} from 'node:url'

import {defineConfig} from 'vitepress'

import {changelogPage} from './lib/changelog'
import {searchOptions} from './lib/search'
import {taskList} from './lib/task-list'
import {thaiSoftbreak} from './lib/thai-softbreak'
import {summaryOf} from '../../scripts/markdown.mjs'
import {BASE, NAME, REPO, SITE, TEMPLATE, VERSION} from '../../scripts/site.mjs'
import {v2Sidebar} from './sidebar-v2'

const BUILT_AT = new Intl.DateTimeFormat('th-TH-u-ca-gregory', {
  day: 'numeric', month: 'short', year: 'numeric', timeZone: 'Asia/Bangkok',
}).format(new Date())

const ABOUT = 'Go backend framework ที่ต่อ HTTP, ฐานข้อมูล, cache, queue และ job ไว้ให้แล้ว พร้อมคู่มือและตัวอย่างงานจริง'
const DOCS = fileURLToPath(new URL('..', import.meta.url))

// https://vitepress.dev/reference/site-config
export default defineConfig({
  lang: 'th',
  title: NAME,
  description: ABOUT,
  base: BASE,
  // GitHub Pages เสิร์ฟ /page จาก page.html ให้เอง
  cleanUrls: true,
  sitemap: {hostname: `${SITE}/`},
  ignoreDeadLinks: 'localhostLinks',
  head: [
    ['link', {rel: 'icon', type: 'image/svg+xml', href: `${BASE}favicon.svg`}],
    ['meta', {property: 'og:site_name', content: NAME}],
    ['meta', {property: 'og:type', content: 'website'}],
    ['meta', {property: 'og:image', content: `${SITE}/og.png`}],
    ['meta', {name: 'twitter:card', content: 'summary_large_image'}],
    ['meta', {name: 'theme-color', content: '#047857'}],
  ],

  transformPageData(pageData) {
    const isHome = ['index.md', 'v2/index.md'].includes(pageData.relativePath)
    pageData.titleTemplate = isHome ? false : `:title · ${NAME}`
    // ลิงก์ที่แชร์ในแชตและผลค้นหาบอกได้ว่าหน้านี้พูดเรื่องอะไร ไม่ใช่ประโยคเดียวกันทุกหน้า
    if (!isHome) pageData.description ||= summaryOf(readFileSync(join(DOCS, pageData.relativePath), 'utf8'), 160)
    pageData.frontmatter.head ??= []
    pageData.frontmatter.head.push(
      ['meta', {property: 'og:title', content: pageData.title || NAME}],
      ['meta', {property: 'og:description', content: pageData.description || ABOUT}],
      // เครื่องที่อ่าน HTML อยู่รู้ว่ามี Markdown ของหน้าเดียวกัน (scripts/build-ai-files.mjs)
      ['link', {rel: 'alternate', type: 'text/markdown', href: `${BASE}${pageData.relativePath}`}],
    )
    // หน้าที่สร้างจากหลายไฟล์ ไม่มีไฟล์เดียวให้กดแก้
    if (/^v2\/(index|recipes\/(index|.*-source)|examples\/.*)\.md$/.test(pageData.relativePath)) {
      pageData.frontmatter.editLink = false
    }
  },

  markdown: {
    container: {
      tipLabel: 'คำแนะนำ',
      infoLabel: 'หมายเหตุ',
      warningLabel: 'ระวัง',
      dangerLabel: 'อันตราย',
      detailsLabel: 'รายละเอียด',
    },
    config: (md) => {
      thaiSoftbreak(md)
      changelogPage(md)
      taskList(md)
    },
  },

  themeConfig: {
    logo: '/favicon.svg',
    // แสดงใต้หัวเมนูซ้ายโดย theme/DocsVersion.vue ให้รู้ว่าเอกสารที่อ่านตรงกับรุ่นไหน
    docsVersion: {version: VERSION, builtAt: BUILT_AT},
    outline: {level: 'deep', label: 'ในหน้านี้'},
    docFooter: {prev: 'หน้าก่อน', next: 'หน้าถัดไป'},
    lastUpdated: {text: 'แก้ไขล่าสุด', formatOptions: {dateStyle: 'medium'}},
    returnToTopLabel: 'กลับขึ้นบน',
    sidebarMenuLabel: 'เมนู',
    darkModeSwitchLabel: 'ธีม',
    lightModeSwitchTitle: 'เปลี่ยนเป็นธีมสว่าง',
    darkModeSwitchTitle: 'เปลี่ยนเป็นธีมมืด',
    skipToContentLabel: 'ข้ามไปที่เนื้อหา',
    notFound: {
      title: 'ไม่พบหน้านี้',
      quote: 'หน้านี้อาจถูกย้ายหรือเปลี่ยนชื่อ ลองค้นหาด้วย Ctrl K หรือ ⌘ K',
      linkLabel: 'กลับหน้าแรก',
      linkText: 'กลับหน้าแรก',
    },
    // https://vitepress.dev/reference/default-theme-config
    editLink: {
      // docs/v2/* is generated from v2/docs/* by scripts/sync-v2-docs.mjs,
      // so edit links for those pages must point at the real source.
      pattern: ({filePath}) => {
        // ฟังก์ชันนี้ถูกส่งไปรันในเบราว์เซอร์ อ้างตัวแปรข้างนอกไม่ได้
        const base = 'https://github.com/pskclub/mine-core/edit/master'
        const recipe = /^v2\/recipes\/([\w-]+)\.md$/.exec(filePath)
        if (recipe) return `${base}/v2/examples/recipes/${recipe[1]}/README.md`
        return filePath.startsWith('v2/')
          ? `${base}/v2/docs/${filePath.slice(3)}`
          : `${base}/docs/${filePath}`
      },
      text: 'แก้ไขหน้านี้บน GitHub'
    },
    search: {
      provider: 'local',
      options: searchOptions,
    },
    nav: [
      {text: 'คู่มือ', link: '/v2/', activeMatch: '^/v2/(?!recipes/|api/|use-with-ai|changelog)'},
      {text: 'ตัวอย่างงานจริง', link: '/v2/recipes/', activeMatch: '^/v2/recipes/'},
      {text: 'API', link: '/v2/api/', activeMatch: '^/v2/api/'},
      {text: 'ใช้กับ AI', link: '/v2/use-with-ai'},
      {
        text: VERSION,
        items: [
          {text: 'Changelog', link: '/v2/changelog'},
          {text: 'Starter template', link: TEMPLATE},
          {text: 'pkg.go.dev', link: 'https://pkg.go.dev/github.com/pskclub/mine-core/v2'},
          {text: 'วิธีร่วมพัฒนา', link: `${REPO}/blob/master/CONTRIBUTING.md`},
        ],
      },
    ],

    sidebar: {'/v2/': v2Sidebar},

    socialLinks: [
      {icon: 'github', link: REPO, ariaLabel: 'GitHub'}
    ],
    footer: {
      message: 'เผยแพร่ภายใต้สัญญาอนุญาต MIT'
    }
  }
})
