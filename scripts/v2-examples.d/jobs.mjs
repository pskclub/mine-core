// Catalogue entry for the Jobs examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
    slug: 'jobs',
    title: 'Jobs',
    intro:
      'A tour of the job runner — scheduled jobs, manual triggers with ' +
      'parameters, queueing, cancellation, concurrency limits, replay and log ' +
      'policies.',
    // Ties the topic back to the prose documentation.
    doc: {text: 'Jobs', link: '../../jobs.md'},
    // Registers every example in the topic on one runner.
    main: {
      file: 'main.go',
      blurb:
        '`main.go` registers every example in this topic on one runner, so ' +
        '`go run .` starts a process with all of them scheduled.',
    },
    categories: [
      {
        slug: 'basics',
        title: 'Basics',
        intro:
          'Defining a job and giving it typed input — the two things every ' +
          'job needs before anything else applies.',
        examples: [
          {
            file: '01_basic.go',
            anchor: 'basic',
            title: 'The smallest thing that works',
            blurb:
              'A job is a plain function of `ICronjobContext`, exactly as in ' +
              'v1. What changed is what happens around it: every tick creates ' +
              'a `JobRun` you can inspect, instead of an anonymous call that ' +
              'leaves no trace.',
          },
          {
            file: '02_params.go',
            anchor: 'params',
            title: 'Typed, validated parameters',
            blurb:
              'Parameters are declared, validated on the way in, and ' +
              'published as a schema — so an admin UI can build a "run now" ' +
              'form without hardcoding anything. See ' +
              '[Defining jobs → Parameters](../../jobs-defining.md#parameters).',
          },
        ],
      },
      {
        slug: 'control',
        title: 'Controlling execution',
        intro:
          'What happens when runs pile up, when one has to be stopped, and ' +
          'when the same work needs to happen again.',
        examples: [
          {
            file: '03_concurrency.go',
            anchor: 'concurrency',
            title: 'How many run at once',
            blurb:
              'Three independent limits: how much the *process* will do at ' +
              'once (`WithWorkers`), how much a *queue* may do at once ' +
              '(`WithQueueLimit`), and what happens when a job overlaps itself.',
          },
          {
            file: '04_stop.go',
            anchor: 'stop',
            title: 'Stopping a run',
            blurb:
              'Go cannot kill a goroutine, so stopping is always ' +
              'cooperative: the runner cancels the run context and the ' +
              'handler has to notice. This is what "notice it" looks like in ' +
              'practice.',
          },
          {
            file: '06_replay.go',
            anchor: 'replay',
            title: 'Replay, retry and idempotency',
            blurb:
              'Four different ideas people all call "re-run". Keeping them ' +
              'apart is most of the design.',
          },
        ],
      },
      {
        slug: 'operations',
        title: 'Running in production',
        intro:
          "The parts that matter once the jobs are someone else's to " +
          'operate: what gets written down, what survives a restart, and what ' +
          'operators can see.',
        examples: [
          {
            file: '05_logs.go',
            anchor: 'logs',
            title: 'Log policies',
            blurb:
              'Persisted logs are the most expensive part of the system — one ' +
              'run is one row, but its logs are N. Logs are off by default; ' +
              'here is how to turn them on for the jobs that need them.',
          },
          {
            file: '07_store.go',
            anchor: 'store',
            title: 'Durable runs in SQL',
            blurb:
              'The default backends keep everything in memory: zero ' +
              'configuration, but nothing survives a restart. Swap in the ' +
              'repository-backed store to keep run history.',
          },
          {
            file: '09_cluster.go',
            anchor: 'cluster',
            title: 'More than one replica',
            blurb:
              'Two things stop being true on the second pod: in-process ' +
              'concurrency limits, and queued runs kept in memory. Neither is ' +
              'fixed by changing a job — only by changing what counts the slots ' +
              'and what holds the queue.',
          },
          {
            file: '08_http_admin.go',
            anchor: 'http-admin',
            title: 'An admin API over the runner',
            blurb:
              'The runner exposes everything an operator UI needs, so the ' +
              'HTTP layer is thin enough to keep in your own service — and ' +
              'yours to secure.',
          },
        ],
      },
    ],
  }
