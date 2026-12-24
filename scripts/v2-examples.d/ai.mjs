// Catalogue entry for the AI examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
  slug: 'ai',
  title: 'AI',
  intro:
    'A tour of the AI capability — text generation, typed values instead of ' +
    'text to parse, streaming to a browser, tools the model calls, agents ' +
    'that run as jobs, embeddings, and how to test all of it without a ' +
    'provider.',
  // Ties the topic back to the prose documentation.
  doc: {text: 'AI', link: '../../ai.md'},
  // Runs every example in the topic against one App.
  main: {
    file: 'main.go',
    blurb:
      '`main.go` wires one App and runs every example in this topic, so ' +
      '`go run .` works with **no AI configuration at all** — with no ' +
      '`AI_PROVIDER` set it substitutes the in-memory model and says so in ' +
      'the boot log, rather than failing or quietly answering nothing.',
  },
  categories: [
    {
      slug: 'generating',
      title: 'Generating',
      intro:
        'The three shapes a generation comes in: text for a person to read, ' +
        'a Go value for code to use, and a stream for a user who is waiting.',
      examples: [
        {
          file: '01_text.go',
          anchor: 'text',
          title: 'Text in, text out',
          blurb:
            'The lowest layer, plus the two things every call site needs and ' +
            'most forget: reading `FinishReason` (`length` means the answer ' +
            'was cut off, not that it finished), and telling a temporary ' +
            'failure from a permanent one so only 429 and 5xx are retried.',
        },
        {
          file: '02_typed.go',
          anchor: 'typed',
          title: 'A value, not a paragraph',
          blurb:
            '`llm.New[T]` derives the schema from `T`, constrains the model ' +
            'to it and unmarshals the reply back — with a `Validate` hook for ' +
            'the rules JSON Schema cannot express. Prompting for "JSON" and ' +
            'parsing it yourself is the same code with one silent failure ' +
            'mode added. See ' +
            '[Typed Values](../../ai-typed.md).',
        },
        {
          file: '03_streaming.go',
          anchor: 'streaming',
          title: 'Streaming to a browser',
          blurb:
            'An SSE handler, including the parts that bite: deltas need ' +
            'JSON-encoding or a newline breaks the frame, echo v5 hands out a ' +
            'plain `http.ResponseWriter` so flushing is a type assertion, and ' +
            '`Response()` is only complete once the loop has ended.',
        },
      ],
    },
    {
      slug: 'acting',
      title: 'Letting the model act',
      intro:
        'Tools turn a generation into something that can read and change ' +
        'data, which makes the ceiling and the approval gate part of the ' +
        'feature rather than an afterthought.',
      examples: [
        {
          file: '04_tools.go',
          anchor: 'tools',
          title: 'Tools, MaxSteps and Approve',
          blurb:
            'Tools built once at startup, a step ceiling because a loop with ' +
            'no ceiling can bill without end, and an `Approve` policy that ' +
            'reads the arguments — a denied call never reaches the handler ' +
            'but stays in `resp.ToolCalls` as the audit trail.',
        },
        {
          file: '05_agent_job.go',
          anchor: 'agent-job',
          title: 'The agent belongs in a job',
          blurb:
            'A long loop needs a timeout, retries with backoff, a ' +
            'concurrency ceiling, a cancel button and a record of what ' +
            'happened. The [job runner](../jobs/index.md) has all five; a `go func()` ' +
            'from an HTTP handler has none, and it is holding something that ' +
            'bills per step.',
        },
      ],
    },
    {
      slug: 'retrieval-and-tests',
      title: 'Retrieval and tests',
      intro:
        'Vectors for search, and the fixtures that let every example above ' +
        'be tested without an API key.',
      examples: [
        {
          file: '06_embeddings.go',
          anchor: 'embeddings',
          title: 'Embeddings and a minimal RAG',
          blurb:
            'Index the corpus with `EmbedDocument`, search with `EmbedQuery`, ' +
            'rank with `CosineSimilarity`. The number to keep an eye on is ' +
            '`Dimensions`: the model, the config key and the column width ' +
            'must agree, or the index is silently useless.',
        },
        {
          file: '07_testing.go',
          anchor: 'testing',
          title: 'Testing without a provider',
          blurb:
            '`NewMemoryLLM` and `NewMemoryEmbedder` cover the cases worth ' +
            'writing: the prompt was assembled correctly, the denied tool ' +
            'never reached its handler, a 429 became a queued job. See ' +
            '[Testing](../../ai-testing.md).',
        },
      ],
    },
  ],
}
