// Catalogue entry for the Storage examples.
//
// One file per topic so the topics can be edited independently; scripts/v2-examples.mjs
// assembles them into TOPICS.

export const topic = {
  slug: 'storage',
  title: 'Storage',
  intro:
    'A tour of object storage — structured keys, streaming uploads, reading ' +
    'and listing, temporary links that keep large files out of the service, ' +
    'and the arrangement that keeps a bucket and a database agreeing.',
  // Ties the topic back to the prose documentation.
  doc: {text: 'Storage', link: '../../storage.md'},
  // Runs every example in the topic against one store.
  main: {
    file: 'main.go',
    blurb:
      '`main.go` wires a store and walks the whole path — upload, stat, a ' +
      'missing key, list, sign, delete. It needs **no bucket**: with no `S3_*` ' +
      'set it runs on the in-process memory backend, and the header shows the ' +
      'one-line docker command for MinIO when you want the real driver.',
  },
  categories: [
    {
      slug: 'objects',
      title: 'Getting bytes in and out',
      intro:
        'The two halves of the job, and the decisions inside each that are ' +
        'much easier to make once than to fix later.',
      examples: [
        {
          file: '01_upload.go',
          anchor: 'upload',
          title: 'Uploading',
          blurb:
            'The key is generated, the content type is decided by us, and ' +
            'nothing is buffered — three things a hand-rolled upload handler ' +
            'usually gets wrong. Storage also fails loudly where the cache ' +
            'degrades: a dropped upload is a file nobody can get back. See ' +
            '[Uploading](../../storage-upload.md).',
        },
        {
          file: '02_download.go',
          anchor: 'download',
          title: 'Reading, listing, deleting',
          blurb:
            'Streaming an object through the service, and why you usually ' +
            'should not. The absent key is an ordinary 404, `List` is a ' +
            'paginated scan rather than an index, and `Move` is a copy plus a ' +
            'delete because S3 has no rename.',
        },
      ],
    },
    {
      slug: 'links',
      title: 'Handing out access',
      intro:
        'A presigned URL moves the transfer out of the service entirely, and ' +
        'moves a security decision into a TTL.',
      examples: [
        {
          file: '03_presign.go',
          anchor: 'presign',
          title: 'Presigned links',
          blurb:
            'Signed GET, signed PUT, and the full three-step direct browser ' +
            'upload — including the two checks that have to happen after the ' +
            'bytes were written without the service watching. See ' +
            '[Links](../../storage-presign.md).',
        },
      ],
    },
    {
      slug: 'patterns',
      title: 'Keeping the bucket honest',
      intro:
        'What a bucket cannot answer on its own, and what to assert in a test ' +
        'that has no bucket at all.',
      examples: [
        {
          file: '04_testing.go',
          anchor: 'testing',
          title: 'Index, bytes, and the memory backend',
          blurb:
            'The database is the index, the bucket holds the bytes, and the ' +
            'key is the join — with the upload-before-commit ordering that ' +
            'makes the failure modes unequal on purpose, a job that sweeps the ' +
            'orphans that ordering creates, and what `NewMemoryStorage()` ' +
            'can and cannot prove.',
        },
      ],
    },
  ],
}
