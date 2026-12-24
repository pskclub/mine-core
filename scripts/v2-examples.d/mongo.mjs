// Catalogue entry for the MongoDB examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
    slug: 'mongo',
    title: 'MongoDB',
    intro:
      'A tour of the MongoDB support — connecting, the driver layer, the typed ' +
      'repository and its aggregation builder, indexes, change streams and ' +
      'transactions.',
    // Ties the topic back to the prose documentation.
    doc: {text: 'MongoDB', link: '../../mongo.md'},
    // Runs every example in order against one connection.
    main: {
      file: 'main.go',
      blurb:
        '`main.go` connects once and runs every example in this topic against ' +
        'that connection, so `go run .` is a working tour — and says so and ' +
        'stops when there is no MongoDB to talk to.',
    },
    categories: [
      {
        slug: 'basics',
        title: 'Connecting and the driver layer',
        intro:
          'What a connection is, what a document type has to declare, and the ' +
          'thin helpers over the official driver that everything else is built ' +
          'on.',
        examples: [
          {
            file: '01_connect.go',
            anchor: 'connect',
            title: 'Connecting, and what "not configured" does',
            blurb:
              '`NewMongoDB` pings before it returns, so a bad password is a ' +
              'boot failure rather than a 500 later. And unlike the cache, an ' +
              'unconfigured Mongo does not degrade quietly — every call fails ' +
              'with `MONGO_DISABLED` naming the keys that are missing.',
          },
          {
            file: '02_queries.go',
            anchor: 'queries',
            title: 'Find, write, claim — through `IMongoDB`',
            blurb:
              'Filters are `bson.M`, results decode into your structs, and ' +
              'writes report what they *did* rather than only whether they ' +
              'failed. See [Queries](../../mongo-queries.md).',
          },
        ],
      },
      {
        slug: 'repository',
        title: 'The typed repository',
        intro:
          '`mongorepo.Repo[D]` is the layer most code should use: typed ' +
          'operators, copy-on-write chains, and a pipeline builder that ' +
          'composes with them.',
        examples: [
          {
            file: '03_repo_queries.go',
            anchor: 'repo-queries',
            title: 'Conditions, projections and paging',
            blurb:
              'The operators that are easy to get subtly wrong by hand — ' +
              '`Between`, `ElemMatch`, `Search` — plus the two ways to read a ' +
              'lot of documents without holding them all. See ' +
              '[Repository: querying](../../mongo-repository-queries.md).',
          },
          {
            file: '04_repo_writes.go',
            anchor: 'repo-writes',
            title: 'Create, upsert and the atomic operators',
            blurb:
              '`$inc`, `$addToSet` and `FindOneAndUpdate` need no transaction ' +
              'at all — a write to one document is already atomic. Also why an ' +
              'unscoped `Delete` is refused.',
          },
          {
            file: '05_aggregation.go',
            anchor: 'aggregation',
            title: 'Typed aggregation pipelines',
            blurb:
              'The repository chain becomes the leading `$match`, so a scope ' +
              'and a pipeline compose instead of being two ways to say the ' +
              'same thing — and paging the output of a pipeline is one call.',
          },
        ],
      },
      {
        slug: 'operations',
        title: 'Schema, streams and consistency',
        intro:
          'The parts that depend on the server rather than on the code: what ' +
          'indexes exist, what a replica set makes possible, and what a ' +
          'transaction is actually for.',
        examples: [
          {
            file: '06_indexes.go',
            anchor: 'indexes',
            title: 'Indexes at boot, and change streams',
            blurb:
              'Mongo indexes are declared in code and applied at startup, ' +
              'which is idempotent — but it also means a removed index is ' +
              'never dropped. A change stream is a live feed, not a queue.',
          },
          {
            file: '07_transactions.go',
            anchor: 'transactions',
            title: 'Two collections that have to agree',
            blurb:
              'Needs a replica set, and needs the `tx` handle: a write made ' +
              'through the outer one commits immediately and survives the ' +
              'abort. See [Transactions](../../mongo-transactions.md).',
          },
        ],
      },
    ],
  }
