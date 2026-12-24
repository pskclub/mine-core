// Catalogue entry for the Integrations examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
  slug: 'integrations',
  title: 'Integrations',
  intro:
    "Everything a service talks to that is not its own database: other " +
    "people's HTTP APIs, SMTP, Firebase, and the CSV files humans exchange.",
  // Ties the topic back to the prose documentation.
  doc: {text: 'Requester', link: '../../requester.md'},
  // Runs every example in the topic in one process.
  main: {
    file: 'main.go',
    blurb:
      '`main.go` runs all four with **no external service**: the HTTP example ' +
      'calls a stub this process starts on a loopback port, and mail and push ' +
      'run on the memory implementations that ship with the framework — the ' +
      'same ones the tests use.',
  },
  categories: [
    {
      slug: 'http',
      title: 'Calling other services',
      intro:
        'Outgoing HTTP carries the caller\'s deadline and trace, which is why ' +
        'it is a function of a context rather than a method on one.',
      examples: [
        {
          file: '01_requester.go',
          anchor: 'requester',
          title: 'The HTTP client',
          blurb:
            '`core.Requester(ctx)` — not `ctx.Requester()`. Reading an ' +
            "upstream's error body with `SetError` when you need a field to " +
            '*decide* something, a per-call deadline derived from the request ' +
            'rather than from `Background`, and a retry condition that knows ' +
            'a retried `POST` is a second charge. See ' +
            '[Requester](../../requester.md).',
        },
      ],
    },
    {
      slug: 'notifications',
      title: 'Reaching people',
      intro:
        'Mail and push are both slow, both fail, and neither degrades ' +
        'quietly — which is why both belong in a job and both ship with a ' +
        'memory implementation to assert on.',
      examples: [
        {
          file: '02_mailer.go',
          anchor: 'mailer',
          title: 'Email',
          blurb:
            'Templates in two parsers on purpose, attachments that stream ' +
            'instead of loading, and why sending belongs in a job with an ' +
            'idempotency key — a retry with no guard is a user with five ' +
            'identical emails. See [Mailer](../../mailer.md).',
        },
        {
          file: '03_push.go',
          anchor: 'push',
          title: 'Push notifications',
          blurb:
            'Notification versus data, topic versus token, and the ' +
            'distinction that matters in a batch: a failed *call* is an ' +
            'error, a failed *token* is a result — and a dead one should be ' +
            'deleted the moment you learn of it. See [Push](../../push.md).',
        },
      ],
    },
    {
      slug: 'files',
      title: 'Files people exchange',
      intro:
        'The format a spreadsheet writes, read and written without holding ' +
        'the whole file.',
      examples: [
        {
          file: '04_csv.go',
          anchor: 'csv',
          title: 'CSV',
          blurb:
            'Tags, embedded structs, per-field time formats, and the BOM that ' +
            'decides whether Excel shows Thai or mojibake — plus the ' +
            'streaming pair for an export whose size is the database\'s ' +
            'business rather than the process\'s. See [CSV](../../csv.md).',
        },
      ],
    },
  ],
}
