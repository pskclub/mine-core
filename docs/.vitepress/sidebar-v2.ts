import type {DefaultTheme} from 'vitepress'

// Same catalogue scripts/sync-v2-docs.mjs generates the example pages from, so
// the navigation cannot drift from what actually exists.
import {apiSidebar} from '../../scripts/v2-api.mjs'
import {examplesSidebar} from '../../scripts/v2-examples.mjs'
import {recipesSidebar} from '../../scripts/v2-recipes.mjs'

// เมนูซ้ายของ v2 หน้าเหล่านี้มาจาก v2/docs ผ่าน scripts/sync-v2-docs.mjs
//
// หมวดเรียงตามลำดับที่คนใช้จริง: เริ่ม → เขียน service → เก็บข้อมูล → งานเบื้องหลัง →
// ต่อระบบอื่น → ดูแล เปิดไว้แค่สองหมวดแรก หมวดที่มีหน้าที่กำลังอ่านอยู่จะกางเอง
//
// หน้าใหม่ต้องใส่ที่นี่ด้วย ไม่งั้น docs:build ไม่ผ่าน (scripts/check-docs-links.mjs)
export const v2Sidebar: DefaultTheme.SidebarItem[] = [
  {
    text: 'เริ่มต้น', collapsed: false, items: [
      {text: 'ภาพรวม', link: '/v2/'},
      {text: 'ทำไมต้อง v2', link: '/v2/why-v2'},
      {text: 'Getting Started', link: '/v2/getting-started'},
      {text: 'Cheat sheet', link: '/v2/cheatsheet'},
      {text: 'ใช้กับ AI', link: '/v2/use-with-ai'},
      {text: 'Architecture', link: '/v2/architecture'},
      {text: 'Project Structure', link: '/v2/structure'},
      {text: 'Migration from v1', link: '/v2/migration-v1'},
      {text: 'Changelog', link: '/v2/changelog'},
    ]
  },
  recipesSidebar(),
  {
    text: 'สร้าง service', collapsed: false, items: [
      {text: 'Context & App', link: '/v2/context'},
      {text: 'Configuration (ENV)', link: '/v2/env'},
      {text: 'HTTP Layer', link: '/v2/http'},
      {text: 'Validation', link: '/v2/validation'},
      {text: 'Error Handling', link: '/v2/error-handling'},
      {text: 'Authentication', link: '/v2/auth'},
      {text: 'JWT', link: '/v2/jwt'},
      {text: 'Middleware & Routing', link: '/v2/middleware'},
      {
        text: 'จัดโค้ดเมื่อ service โตขึ้น', collapsed: true, items: [
          {text: 'Modules', link: '/v2/modules'},
          {text: 'Data Shapes (DTO)', link: '/v2/data-shapes'},
          {text: 'Service Errors', link: '/v2/service-errors'},
          {text: 'Lifecycle & Roles', link: '/v2/lifecycle'},
          {text: 'Runner', link: '/v2/runner'},
        ]
      },
      {
        text: 'เอกสารของ API', collapsed: true, items: [
          {text: 'API Reference (Scalar)', link: '/v2/apidocs'},
          {text: 'Postman Collection', link: '/v2/postman'},
        ]
      },
      {
        text: 'เครื่องมือช่วย', collapsed: true, items: [
          {text: 'CSV', link: '/v2/csv'},
          {text: 'Utils', link: '/v2/utils'},
        ]
      },
    ]
  },
  {
    text: 'ข้อมูล', collapsed: true, items: [
      {
        text: 'Database (SQL)', collapsed: true, items: [
          {text: 'Overview', link: '/v2/database'},
          {text: 'Connections & Config', link: '/v2/database-connections'},
          {text: 'Repository', link: '/v2/repository'},
          {text: 'Repository: Querying', link: '/v2/repository-queries'},
          {text: 'Repository: Writing', link: '/v2/repository-writes'},
          {text: 'Repository: Relations', link: '/v2/repository-relations'},
          {text: 'Pagination', link: '/v2/database-pagination'},
          {text: 'Transactions', link: '/v2/database-transactions'},
          {
            text: 'Context Transactions', collapsed: true, items: [
              {text: 'ใช้งานพื้นฐาน', link: '/v2/database-context-transactions'},
              {text: 'การซ้อนและ lock', link: '/v2/database-context-transactions-nesting'},
              {text: 'อ้างอิงและปัญหาที่เจอบ่อย', link: '/v2/database-context-transactions-reference'},
            ]
          },
          {text: 'Schema & Migrations', link: '/v2/migrations'},
          {text: 'Query Logging', link: '/v2/database-logging'},
          {text: 'Best Practices', link: '/v2/database-patterns'},
          {text: 'Repository: Recipes', link: '/v2/repository-recipes'},
          {text: 'Repository: Testing', link: '/v2/repository-testing'},
        ]
      },
      {
        text: 'MongoDB', collapsed: true, items: [
          {text: 'Overview', link: '/v2/mongo'},
          {text: 'Connection & Config', link: '/v2/mongo-connection'},
          {text: 'Repository', link: '/v2/mongo-repository'},
          {text: 'Repository: Querying', link: '/v2/mongo-repository-queries'},
          {text: 'Repository: Writing', link: '/v2/mongo-repository-writes'},
          {text: 'Repository: Pipelines', link: '/v2/mongo-repository-aggregation'},
          {text: 'Repository: Recipes', link: '/v2/mongo-repository-recipes'},
          {text: 'Queries (driver layer)', link: '/v2/mongo-queries'},
          {text: 'Aggregation', link: '/v2/mongo-aggregation'},
          {text: 'Indexes & Change Streams', link: '/v2/mongo-indexes'},
          {text: 'Transactions', link: '/v2/mongo-transactions'},
          {text: 'Query Logging', link: '/v2/mongo-logging'},
        ]
      },
      {
        text: 'Cache', collapsed: true, items: [
          {text: 'Overview', link: '/v2/cache'},
          {text: 'Connection & Backends', link: '/v2/cache-connection'},
          {text: 'Values & Keys', link: '/v2/cache-operations'},
          {text: 'Counters & Rate Limits', link: '/v2/cache-counters'},
          {text: 'Locks', link: '/v2/cache-locks'},
          {text: 'Cache-aside Patterns', link: '/v2/cache-patterns'},
          {text: 'Testing', link: '/v2/cache-testing'},
        ]
      },
      {
        text: 'Storage (S3)', collapsed: true, items: [
          {text: 'Overview', link: '/v2/storage'},
          {text: 'Setup & Backends', link: '/v2/storage-setup'},
          {text: 'Uploading', link: '/v2/storage-upload'},
          {text: 'Reading & Listing', link: '/v2/storage-download'},
          {text: 'Links (Presigned & Public)', link: '/v2/storage-presign'},
          {text: 'Recipes & Testing', link: '/v2/storage-patterns'},
        ]
      },
    ]
  },
  {
    text: 'งานเบื้องหลัง', collapsed: true, items: [
      {
        text: 'Jobs & Scheduler', collapsed: true, items: [
          {text: 'Overview', link: '/v2/jobs'},
          {text: 'Defining Jobs & Params', link: '/v2/jobs-defining'},
          {text: 'Runner & Concurrency', link: '/v2/jobs-running'},
          {text: 'Operating Runs', link: '/v2/jobs-operations'},
          {text: 'Store & Queue Backends', link: '/v2/jobs-store'},
          {text: 'Scheduler (Cron)', link: '/v2/scheduler'},
          {text: 'API + Cron together', link: '/v2/api-with-cron'},
          {text: 'Best Practices & Recipes', link: '/v2/jobs-patterns'},
        ]
      },
      {
        text: 'Message Queue (RabbitMQ)', collapsed: true, items: [
          {text: 'Overview', link: '/v2/mq'},
          {text: 'Connection & Config', link: '/v2/mq-connection'},
          {text: 'Topology (Exchange/Queue)', link: '/v2/mq-topology'},
          {text: 'Publishing', link: '/v2/mq-publishing'},
          {text: 'Consumers', link: '/v2/mq-consumer'},
          {text: 'Best Practices & Recipes', link: '/v2/mq-patterns'},
        ]
      },
      {
        text: 'Pub/Sub', collapsed: true, items: [
          {text: 'Overview', link: '/v2/pubsub'},
          {text: 'Publishing', link: '/v2/pubsub-publishing'},
          {text: 'Subscribers', link: '/v2/pubsub-subscriber'},
          {text: 'Raw Subscriptions', link: '/v2/pubsub-subscriptions'},
          {text: 'Recipes & Testing', link: '/v2/pubsub-patterns'},
        ]
      },
    ]
  },
  {
    text: 'เชื่อมต่อภายนอก', collapsed: true, items: [
      {text: 'External Services', link: '/v2/external-services'},
      {text: 'Requester (HTTP client)', link: '/v2/requester'},
      {text: 'Mailer (Email)', link: '/v2/mailer'},
      {text: 'Push Notifications (FCM)', link: '/v2/push'},
      {text: 'Chat (Slack / Discord / LINE)', link: '/v2/chat'},
      {
        text: 'AI (Language Model)', collapsed: true, items: [
          {text: 'Overview', link: '/v2/ai'},
          {text: 'Provider Setup', link: '/v2/ai-setup'},
          {text: 'Text Generation', link: '/v2/ai-text'},
          {text: 'Streaming', link: '/v2/ai-streaming'},
          {text: 'Typed Values', link: '/v2/ai-typed'},
          {text: 'Attachments (Vision)', link: '/v2/ai-attachments'},
          {text: 'Tool Use', link: '/v2/ai-tools'},
          {text: 'Agent Loops', link: '/v2/ai-agent'},
          {text: 'Embeddings', link: '/v2/ai-embeddings'},
          {text: 'Providers & Tuning', link: '/v2/ai-providers'},
          {text: 'Best Practices', link: '/v2/ai-patterns'},
          {text: 'Testing', link: '/v2/ai-testing'},
        ]
      },
    ]
  },
  {
    text: 'ทดสอบและดูแล', collapsed: true, items: [
      {text: 'Troubleshooting', link: '/v2/troubleshooting'},
      {text: 'Error codes', link: '/v2/error-codes'},
      {
        text: 'Testing', collapsed: true, items: [
          {text: 'Overview', link: '/v2/testing'},
          {text: 'Unit tests', link: '/v2/testing-unit'},
          {text: 'Integration tests', link: '/v2/testing-integration'},
          {text: 'End-to-end tests', link: '/v2/testing-e2e'},
          {text: 'Mocks & fakes', link: '/v2/testing-mock'},
          {text: 'Reference: Fixtures', link: '/v2/testing-fixtures'},
          {text: 'Reference: Database', link: '/v2/testing-database'},
          {text: 'Reference: HTTP', link: '/v2/testing-http'},
          {text: 'Reference: Jobs', link: '/v2/testing-jobs'},
          {text: 'Reference: Assertions', link: '/v2/testing-assertions'},
        ]
      },
      {
        text: 'Log และ error', collapsed: true, items: [
          {text: 'Logger', link: '/v2/logger'},
          {text: 'Logging Practices', link: '/v2/logging-practices'},
          {text: 'Sentry (Error Tracking)', link: '/v2/sentry'},
        ]
      },
      {
        text: 'ขึ้น production', collapsed: true, items: [
          {text: 'Deployment', link: '/v2/deployment'},
          {text: 'Health & Readiness', link: '/v2/health'},
          {text: 'Performance & Tuning', link: '/v2/performance'},
          {text: 'Security Checklist', link: '/v2/security'},
          {text: 'Devtools (Inspector)', link: '/v2/devtools'},
        ]
      },
    ]
  },
  apiSidebar(),
  {...examplesSidebar(), text: 'ตัวอย่างแยกตามความสามารถ'},
]
