// The catalogue of runnable v2 examples, organised topic → category → example.
//
// Shared on purpose: scripts/sync-v2-docs.mjs generates the pages from this, and
// docs/.vitepress/config.ts builds its sidebar from it. Adding a topic is a
// single edit here — the pages, the navigation and the cross-links from the
// prose docs all follow.
//
// One module per topic under v2-examples.d/ so topics can be written
// independently without three people editing the same array. A topic module
// that still exports null is simply not published yet.

import {topic as jobs} from './v2-examples.d/jobs.mjs'
import {topic as http} from './v2-examples.d/http.mjs'
import {topic as database} from './v2-examples.d/database.mjs'
import {topic as mongo} from './v2-examples.d/mongo.mjs'
import {topic as cache} from './v2-examples.d/cache.mjs'
import {topic as mq} from './v2-examples.d/mq.mjs'
import {topic as pubsub} from './v2-examples.d/pubsub.mjs'
import {topic as storage} from './v2-examples.d/storage.mjs'
import {topic as integrations} from './v2-examples.d/integrations.mjs'
import {topic as ai} from './v2-examples.d/ai.mjs'
import {topic as service} from './v2-examples.d/service.mjs'

// Order here is the order in the sidebar and on the index page: the two topics
// a service is built out of first, then the data stores, then the rest.
export const TOPICS = [
  service,
  http,
  database,
  mongo,
  cache,
  jobs,
  mq,
  pubsub,
  storage,
  ai,
  integrations,
].filter((t) => t && t.categories?.length)

/** Sidebar group for the examples section, in VitePress shape. */
export const examplesSidebar = () => ({
  text: 'Examples',
  collapsed: true,
  items: [
    {text: 'Overview', link: '/v2/examples/'},
    ...TOPICS.map((topic) => ({
      text: topic.title,
      collapsed: true,
      items: [
        {text: 'Overview', link: `/v2/examples/${topic.slug}/`},
        ...topic.categories.map((category) => ({
          text: category.title,
          link: `/v2/examples/${topic.slug}/${category.slug}`,
        })),
      ],
    })),
  ],
})

/**
 * Maps a path as written in the prose docs (`examples/jobs/07_store.go`) to the
 * page that renders it, relative to a page at the root of /v2/.
 */
export const examplePagePaths = () =>
  new Map(
    TOPICS.flatMap((topic) => [
      [`examples/${topic.slug}`, `./examples/${topic.slug}/`],
      [`examples/${topic.slug}/`, `./examples/${topic.slug}/`],
      ...(topic.main
        ? [
            [
              `examples/${topic.slug}/${topic.main.file}`,
              `./examples/${topic.slug}/#main`,
            ],
          ]
        : []),
      ...topic.categories.flatMap((category) =>
        category.examples.map((example) => [
          `examples/${topic.slug}/${example.file}`,
          `./examples/${topic.slug}/${category.slug}.md#${example.anchor}`,
        ]),
      ),
    ]),
  )
