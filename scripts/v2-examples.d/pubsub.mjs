// Catalogue entry for the Pub/Sub examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
  slug: 'pubsub',
  title: 'Pub/Sub',
  intro:
    'A tour of redis publish/subscribe — publishing, the handler-based ' +
    'subscriber, raw subscriptions, and the three jobs fan-out with no ' +
    'acknowledgement is genuinely the right tool for.',
  // Ties the topic back to the prose documentation.
  doc: {text: 'Pub/Sub', link: '../../pubsub.md'},
  // Wires every example in the topic into one process.
  main: {
    file: 'main.go',
    blurb:
      '`main.go` starts a subscriber and a websocket hub in one process and ' +
      'publishes into both. With no `CACHE_*` configuration it falls back to ' +
      'the memory cache, which carries an in-process broker — so `go run .` ' +
      'delivers messages with no redis running.',
  },
  categories: [
    {
      slug: 'basics',
      title: 'Both ends',
      intro:
        'Publishing something worth publishing, and the two ways to receive ' +
        'it.',
      examples: [
        {
          file: '01_publish.go',
          anchor: 'publish',
          title: 'Publishing, and what it does not promise',
          blurb:
            'A nil error means redis accepted the message — not that anybody ' +
            'was listening, handled it, or ever will. Which is why the row is ' +
            'the work and the message is only a hint that the row is there.',
        },
        {
          file: '02_subscriber.go',
          anchor: 'subscriber',
          title: 'Subscribers and raw subscriptions',
          blurb:
            '`app.NewSubscriber()` owns the subscription, a context per ' +
            'message, panic recovery and the drain on shutdown. Taking the ' +
            'raw channel instead is for a listener whose lifetime is not the ' +
            "process's — and then closing it is yours.",
        },
      ],
    },
    {
      slug: 'recipes',
      title: 'What it is actually for',
      intro:
        'The shapes that fit, and the line where pub/sub stops being the ' +
        'right answer.',
      examples: [
        {
          file: '03_patterns.go',
          anchor: 'patterns',
          title: 'Invalidation, config reloads, live updates',
          blurb:
            'Pub/sub makes cache invalidation *fast*; the TTL is what makes ' +
            'it *correct*. Plus a websocket hub on one subscription per ' +
            'process, and the test for everything else: if losing a message ' +
            'would page somebody, it should not have been a pub/sub message.',
        },
      ],
    },
  ],
}
