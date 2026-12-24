// Catalogue entry for the HTTP examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
  slug: 'http',
  title: 'HTTP',
  intro:
    'A tour of the HTTP layer — the server and its deadlines, binding a ' +
    'request and validating it in one call, the errors a client gets back, ' +
    'list endpoints, middleware, bearer-token auth, and files in and out.',
  // Ties the topic back to the prose documentation.
  doc: {text: 'HTTP Layer', link: '../../http.md'},
  // Registers every example in the topic on one server.
  main: {
    file: 'main.go',
    blurb:
      '`main.go` mounts every example in this topic on one server, so ' +
      '`go run .` starts a service that answers all of them. It needs nothing ' +
      'running: with no `DB_*` configuration the list endpoint pages a ' +
      'fixture, and storage is the in-memory implementation.',
  },
  categories: [
    {
      slug: 'basics',
      title: 'Serving a request',
      intro:
        'The three things every endpoint does — come up on a port, turn a ' +
        'request into a value you can trust, and answer a failure in a way ' +
        'the caller can act on.',
      examples: [
        {
          file: '01_server.go',
          anchor: 'server',
          title: 'The server and its options',
          blurb:
            'A server built with `nil` options is already safe to deploy — ' +
            'the middleware stack and the four deadlines are installed either ' +
            'way. What is worth overriding, and why `WriteTimeout` is ' +
            'deliberately not one of them. See ' +
            '[HTTP → Server](../../http.md#server).',
        },
        {
          file: '02_binding.go',
          anchor: 'binding',
          title: 'Binding and validating in one call',
          blurb:
            'One struct describes path, query and body; one `Valid` says what ' +
            'a good one looks like. The alternative — bind, then check by hand ' +
            'in the handler — is checking that can be forgotten, and the ' +
            'endpoint that forgets it is never the one under test.',
        },
        {
          file: '03_errors.go',
          anchor: 'errors',
          title: 'Errors a client can act on',
          blurb:
            '`code` is what a client writes an `if` against, which makes it as ' +
            'much of the API as the JSON schema — so the errors a service ' +
            'raises are declared once. Also: which failures need ' +
            '`ctx.NewError`, and why a row that belongs to someone else is a ' +
            '404. See [Service errors](../../service-errors.md).',
        },
      ],
    },
    {
      slug: 'requests',
      title: 'Shaping what comes in',
      intro:
        'Lists, guards and uploads — the three places where the request ' +
        'carries something the endpoint must bound before it acts on it.',
      examples: [
        {
          file: '04_pagination.go',
          anchor: 'pagination',
          title: 'Paging, ordering and the allow-list',
          blurb:
            '`order_by` becomes a real `ORDER BY` clause. Dropping anything ' +
            'that is not a column identifier is the floor; naming the columns ' +
            'you meant is what keeps a client from sorting by a field you ' +
            'never exposed. See ' +
            '[Pagination](../../database-pagination.md#allowlisting-what-can-be-sorted).',
        },
        {
          file: '05_middleware.go',
          anchor: 'middleware',
          title: 'Middleware, and where to attach it',
          blurb:
            'Middleware runs on `*echo.Context`, before the framework context ' +
            'exists — so one that needs a capability takes the App when it is ' +
            'built. Server, group or route: the choice is between the guard ' +
            'that cannot be forgotten and the line that can be read on its own.',
        },
        {
          file: '07_upload.go',
          anchor: 'upload',
          title: 'Files in, files out',
          blurb:
            'Files are not bound into the struct because multipart parts are ' +
            'streams. The filename and content type come from the client and ' +
            'are evidence of nothing; the size limit, the sniffed type and the ' +
            'generated key are what make the route safe.',
        },
      ],
    },
    {
      slug: 'auth',
      title: 'Who is calling',
      intro:
        'One middleware over a pluggable verifier: what changes between a JWT ' +
        'service and an API-key service is the verifier, not the routes.',
      examples: [
        {
          file: '06_auth.go',
          anchor: 'auth',
          title: 'Bearer tokens, roles and issuing one',
          blurb:
            '`Middleware()`, `Optional()` and `RequireRole()` over the same ' +
            '`ContextUser`, plus what belongs in a claim and what does not — ' +
            'a token is readable by whoever holds it and cannot be revoked ' +
            'before it expires. See [Authentication](../../auth.md).',
        },
      ],
    },
  ],
}
