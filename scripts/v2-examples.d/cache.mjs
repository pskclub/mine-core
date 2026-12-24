// Catalogue entry for the Cache examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
    slug: 'cache',
    title: 'Cache',
    intro:
      'A tour of the cache — values and TTLs, counters and rate limits, ' +
      'distributed locks, cache-aside with `Remember`, invalidation, and what ' +
      'changes when there is no redis at all.',
    // Ties the topic back to the prose documentation.
    doc: {text: 'Cache', link: '../../cache.md'},
    // Every example runs against one cache handle.
    main: {
      file: 'main.go',
      blurb:
        '`main.go` wires one cache and runs every example against it. It falls ' +
        'back to the in-process memory cache when no redis is configured or ' +
        'reachable, so `go run .` works on a laptop with nothing installed — ' +
        'which is the property the rest of the topic is built around.',
    },
    categories: [
      {
        slug: 'basics',
        title: 'Storing values',
        intro:
          'What goes in, what comes back, and the two operations that are not ' +
          'plain "store this" — a write that only happens when nothing is ' +
          'there, and a counter whose window is its own TTL.',
        examples: [
          {
            file: '01_values.go',
            anchor: 'values',
            title: 'Values, keys and TTLs',
            blurb:
              'The Go type decides the encoding — `string`, `[]byte` and ' +
              '`json.RawMessage` go in unchanged, everything else is JSON. ' +
              'Plus key naming, `WithPrefix`, and why every key should expire.',
          },
          {
            file: '02_counters.go',
            anchor: 'counters',
            title: 'Counters and rate limits',
            blurb:
              '`Incr` applies its TTL only when *it* created the counter, ' +
              'which is what makes a fixed-window limiter one call instead of ' +
              'three — and why `INCR` plus `EXPIRE` by hand turns into a ban. ' +
              'See [Counters](../../cache-counters.md).',
          },
        ],
      },
      {
        slug: 'coordination',
        title: 'Coordination',
        intro:
          'The one thing in this section that is not about speed: making a ' +
          'piece of work happen once across every replica of a service.',
        examples: [
          {
            file: '03_locks.go',
            anchor: 'locks',
            title: 'Locks that survive a crashed holder',
            blurb:
              'A lock always expires and its release compares a token — ' +
              'without both it is a `SETNX` that can wedge a queue or let two ' +
              'workers into the same section. Includes the honest caveat: this ' +
              'is not Redlock, so pair it with an idempotency key.',
          },
        ],
      },
      {
        slug: 'patterns',
        title: 'Patterns and testing',
        intro:
          'Cache-aside as one call, keeping the copy from going stale, and ' +
          'proving both in a test that needs no redis.',
        examples: [
          {
            file: '04_remember.go',
            anchor: 'remember',
            title: 'Cache-aside with Remember',
            blurb:
              'A cache that is down, disabled or holding an older shape is ' +
              'not an error — the loader runs and the result is served. Also ' +
              'stampedes (`RememberOnce`), TTL jitter, and negative caching.',
          },
          {
            file: '05_invalidation.go',
            anchor: 'invalidation',
            title: 'Invalidation',
            blurb:
              'Write first, then invalidate — the other order lets a ' +
              'concurrent read put the old value back. Plus `DelByPrefix` for ' +
              'derived keys, versioned keys for when there are too many to ' +
              'list, and pub/sub for the copies held in other processes.',
          },
          {
            file: '06_testing.go',
            anchor: 'testing',
            title: 'Testing, and surviving no cache',
            blurb:
              '`NewMemoryCache()` is a real cache in-process, so the caching ' +
              'path is exercised rather than stubbed. Running the same code ' +
              'against `NewNoopCache()` is what pins down that it still works ' +
              'with nothing at all. See [Testing](../../cache-testing.md).',
          },
        ],
      },
    ],
  }
