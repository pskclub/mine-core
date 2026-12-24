// Catalogue entry for the Service examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
    slug: 'service',
    title: 'Service skeleton',
    intro:
      'The shape of one service from boot to shutdown — building the App from ' +
      'the configuration that is actually set, one binary that can be an API ' +
      'or a worker, starting everything and stopping it in the right order, ' +
      'probes, configuration that fails at boot, logging that reports each ' +
      'incident once, and tests that exercise all of it.',
    // Ties the topic back to the prose documentation.
    doc: {text: 'Architecture', link: '../../architecture.md'},
    // The whole topic is one service; main.go is its entry point.
    main: {
      file: 'main.go',
      blurb:
        '`main.go` is the whole thing assembled: load configuration, build the ' +
        'App, run the role this process was deployed as. It needs nothing ' +
        'installed — with no `DB_*`, `CACHE_*`, `S3_*` or `MQ_*` set, every ' +
        'capability is present but disabled and `go run .` still serves HTTP, ' +
        'runs its job and answers both probes.',
    },
    categories: [
      {
        slug: 'boot',
        title: 'Coming up',
        intro:
          'What a process reads before it serves anything, and what it should ' +
          'refuse to start without.',
        examples: [
          {
            file: '01_bootstrap.go',
            anchor: 'bootstrap',
            title: 'Building the App from what is configured',
            blurb:
              'A connection is opened only when its configuration is present, ' +
              'and what is absent is a disabled implementation rather than a ' +
              '`nil` — which is what lets the same binary run in an ' +
              'environment with no redis and no bucket. The boot log is the ' +
              'counterweight: it states what the process was assembled from, ' +
              'because a missing connection is otherwise invisible until the ' +
              'first request that needed it.',
          },
          {
            file: '05_config.go',
            anchor: 'config',
            title: 'Keys, defaults, and failing at boot',
            blurb:
              'The `APP_` prefix belongs to OS variables and never to the ' +
              '`.env` file — a key written the wrong way round binds nothing ' +
              'and reports nothing. Adding a key, giving it a default next to ' +
              'the field it fills, and rejecting a misspelled `ROLE` before it ' +
              'becomes a deployment with no worker in it.',
          },
        ],
      },
      {
        slug: 'lifecycle',
        title: 'Roles and lifecycle',
        intro:
          'What this process is for, how everything starts, and the order it ' +
          'has to stop in.',
        examples: [
          {
            file: '02_roles.go',
            anchor: 'roles',
            title: 'One binary, three roles',
            blurb:
              'An API replica and a worker replica are the same image with a ' +
              'different `APP_ROLE`, so the worker is provably running the ' +
              'same code the API is. Plus the composition root — the one place ' +
              'that knows every module — and why `all` must never be scaled ' +
              'past a single replica.',
          },
          {
            file: '03_runner.go',
            anchor: 'runner',
            title: 'Starting everything, stopping it in order',
            blurb:
              'Shutdown is a sequence, not an event: leave the load balancer, ' +
              'stop producing work, drain what is running, and only then close ' +
              'the pools. `WithDrainTimeout` has to sit below the ' +
              "orchestrator's grace period, or none of that ordering ever " +
              'happens.',
          },
          {
            file: '04_health.go',
            anchor: 'health',
            title: 'Liveness, readiness, and degraded',
            blurb:
              'A wrong liveness answer restarts the pod; a wrong readiness ' +
              'answer takes it out of rotation — so `/healthz` touches no ' +
              'dependency at all. A non-critical dependency failing must report ' +
              'degraded rather than down, because marking a shared third party ' +
              'critical takes every replica out at the same instant.',
          },
        ],
      },
      {
        slug: 'operating',
        title: 'Operating it',
        intro:
          'What the service says about itself while it runs, and how the whole ' +
          'thing is exercised in a test.',
        examples: [
          {
            file: '06_observability.go',
            anchor: 'observability',
            title: 'One id everywhere, one report per incident',
            blurb:
              'The request id is stamped on the context, so every log line, ' +
              'query, outbound call and Sentry event of that request carries ' +
              'it without being asked. Which level says what — and why logging ' +
              'an error *and* returning it files one incident as two issues.',
          },
          {
            file: '07_testing.go',
            anchor: 'testing',
            title: 'Testing the real service, with nothing mocked',
            blurb:
              'The production composition root mounted on `coretest.NewServer`, ' +
              'the readiness probe checked for what it does *not* probe, and a ' +
              'job run through a real runner. Memory implementations replace ' +
              'mocks because they prove the result was right, not that a method ' +
              'was called.',
          },
        ],
      },
    ],
  }
