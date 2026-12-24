// Catalogue entry for the Database (SQL) examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
  slug: 'database',
  title: 'Database',
  intro:
    'A tour of the SQL stack — models, the generic repository, relations and ' +
    'the N+1 between them, transactions, pagination, batching, and the ' +
    'connections underneath it all.',
  // Ties the topic back to the prose documentation.
  doc: {text: 'Database (SQL)', link: '../../database.md'},
  // Runs the whole tour against a throwaway database.
  main: {
    file: 'main.go',
    blurb:
      '`main.go` runs every example in this topic in order. It needs no ' +
      'infrastructure: with no `DB_*` configuration it opens an in-memory ' +
      'sqlite database and builds the schema from the models, so `go run .` ' +
      'works on a fresh checkout. Point `DB_CONNECTION_STRING` at a real ' +
      'postgres and the same tour runs there — worth doing, because sqlite ' +
      'accepts SQL that postgres rejects.',
  },
  categories: [
    {
      slug: 'basics',
      title: 'Models & CRUD',
      intro:
        'What a model is, what it is not, and the four operations everything ' +
        'else is built out of.',
      examples: [
        {
          file: '01_models.go',
          anchor: 'models',
          title: 'Models and the schema they describe',
          blurb:
            '`core.IModel` asks for one method. The interesting decisions are ' +
            'the ones around it: money as an integer count of the smallest ' +
            'unit, enums as strings with constants in front of them, UTC ' +
            'timestamps, and what `gorm.DeletedAt` does to a unique index. ' +
            '`AutoMigrate` appears once, so the example runs — see ' +
            '[Schema & migrations](../../migrations.md) for who owns the ' +
            'schema in production.',
        },
        {
          file: '02_crud.go',
          anchor: 'crud',
          title: 'Create, read, update, delete',
          blurb:
            'The repository takes its connection *and* its deadline from the ' +
            'context, so no query method needs a `ctx`. Also here: why a ' +
            'missing row is `errmsgs.NotFound` rather than a driver sentinel, ' +
            'why `Updates` with a struct silently ignores your `false`, and ' +
            'why branching a base query cannot leak conditions the way v1 did.',
        },
      ],
    },
    {
      slug: 'relations-and-transactions',
      title: 'Relations & transactions',
      intro:
        'The two places where correct-looking code is wrong: a query set that ' +
        'grows with the number of rows, and a write that was never in the ' +
        'transaction it appears to be in.',
      examples: [
        {
          file: '03_relations.go',
          anchor: 'relations',
          title: 'Preload, Joins, and the N+1 between them',
          blurb:
            '`Preload` fetches the related rows with an `IN (…)`; `Joins` ' +
            'selects the parents by something on the child. Picking the wrong ' +
            'one is not a syntax error — it is a hundred queries per request. ' +
            'Both the wrong and the right shape are here, side by side.',
        },
        {
          file: '04_transactions.go',
          anchor: 'transactions',
          title: 'Transactions, locking, and what to keep outside',
          blurb:
            'A repository built with `New` inside the closure is **not** in ' +
            'the transaction, and nothing in the logs distinguishes it from ' +
            'one that is. Also: the atomic `UPDATE … WHERE` that needs no ' +
            'lock at all, consistent lock ordering as the cure for deadlocks, ' +
            'and why the publish happens after the commit.',
        },
      ],
    },
    {
      slug: 'at-scale',
      title: 'Once the table is big',
      intro:
        'Everything that was fine at a thousand rows and is not fine at ten ' +
        'million: deep `OFFSET`, unbounded `FindAll`, and a single pool doing ' +
        'all the reading.',
      examples: [
        {
          file: '05_pagination.go',
          anchor: 'pagination',
          title: 'Pagination, ordering and search',
          blurb:
            '`order_by` becomes a real `ORDER BY`, so the allow-list is a ' +
            'security control and not a nicety. Then the part most services ' +
            'need eventually: a keyset walk, because `OFFSET 100000` reads a ' +
            'hundred thousand rows in order to discard them.',
        },
        {
          file: '06_batch.go',
          anchor: 'batch',
          title: 'More rows than fit in memory',
          blurb:
            '`FindAll()` with no bound is an OOM waiting for the table to ' +
            'grow. `CreateInBatches` and `FindInBatches` keep the working set ' +
            'to one batch, and a keyed loop updates a million rows without ' +
            'holding a lock across all of them.',
        },
        {
          file: '07_connections.go',
          anchor: 'connections',
          title: 'Named connections, replicas and the pool',
          blurb:
            'Registering a second connection is two lines; knowing what may ' +
            'read from it is the whole problem. Replication lag is not a bug, ' +
            'so routing goes by whether the caller tolerates staleness — not ' +
            'by whether the statement is a `SELECT`.',
        },
      ],
    },
  ],
}
