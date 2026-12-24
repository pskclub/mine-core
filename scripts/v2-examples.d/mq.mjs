// Catalogue entry for the MQ examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
  slug: 'mq',
  title: 'Message Queue',
  intro:
    'A tour of the RabbitMQ integration — publishing with confirms, topology ' +
    'declared at boot, consuming with the right acknowledgement, retry that ' +
    'actually waits, and a transactional outbox.',
  // Ties the topic back to the prose documentation.
  doc: {text: 'Message Queue', link: '../../mq.md'},
  // Wires every example in the topic into one process.
  main: {
    file: 'main.go',
    blurb:
      '`main.go` wires the whole topic into one process — declare topology, ' +
      'start a consumer, publish. It runs without a broker too: everything ' +
      'that needs RabbitMQ is skipped with a log line rather than a panic.',
  },
  categories: [
    {
      slug: 'sending',
      title: 'Sending',
      intro:
        'What a publish guarantees, what it does not, and the topology that ' +
        'decides whether anybody ever reads the message.',
      examples: [
        {
          file: '01_publish.go',
          anchor: 'publish',
          title: 'Publish, and what `err == nil` buys',
          blurb:
            'The publisher runs in confirm mode, so a nil error means the ' +
            'broker has taken responsibility for the message — not merely that ' +
            'it left the process. It still does not mean any queue received ' +
            'it, which is what `Mandatory` is for.',
        },
        {
          file: '02_topology.go',
          anchor: 'topology',
          title: 'Exchanges, queues and bindings at boot',
          blurb:
            'Declaring is idempotent, so deploying the service is what creates ' +
            'its topology. Includes the two things most often left out: a ' +
            'dead-letter exchange with a queue actually bound to it, and queue ' +
            'depth exported as the metric that moves first.',
        },
      ],
    },
    {
      slug: 'receiving',
      title: 'Receiving',
      intro:
        'The handler, the acknowledgement it implies, and what to do with a ' +
        'failure that will not fix itself in the next millisecond.',
      examples: [
        {
          file: '03_consumer.go',
          anchor: 'consumer',
          title: 'Consuming and acknowledging',
          blurb:
            'Return nil to ack, an error to dead-letter, `core.Requeue` to ask ' +
            'for it again. The default not being requeue is the whole design: ' +
            'a permanent failure that comes straight back loops as fast as the ' +
            'broker can deliver it.',
        },
        {
          file: '04_retry_dlq.go',
          anchor: 'retry-dlq',
          title: 'Retry with a real gap, and a replayable DLQ',
          blurb:
            'A delay queue — TTL plus a dead-letter exchange pointing home — ' +
            'gives retries an actual interval, and an attempt counter in a ' +
            'header of our own gives them a ceiling. What lands in the DLQ is ' +
            'then only what genuinely ran out of tries.',
        },
      ],
    },
    {
      slug: 'reliability',
      title: 'When the message is money',
      intro:
        'Closing the last gap between "the row is committed" and "somebody was ' +
        'told about it".',
      examples: [
        {
          file: '05_outbox.go',
          anchor: 'outbox',
          title: 'Transactional outbox',
          blurb:
            'Publishing after the commit still loses the message if the ' +
            'process dies in between. Writing the message into the same ' +
            'transaction as the work, and draining it with a job, does not — ' +
            'at the cost of a table, a tick of latency, and duplicates the ' +
            'consumer already had to tolerate.',
        },
      ],
    },
  ],
}
