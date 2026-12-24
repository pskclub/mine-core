// หน้า error codes ของ v2
//
// code, status, message และ sentinel มาจาก source ทั้งหมด (scripts/apiref/main.go)
// ที่เขียนมือคือคำอธิบายใน EXPLAIN กับ code ที่ประกอบขึ้นตอนรันใน COMPUTED ทั้งสองอย่างถูกเทียบ
// กับ source ทุกครั้งที่ build: code ที่ไม่มีแล้วทำให้ build ไม่ผ่าน

/** [เกิดจากอะไร, แก้ยังไง] — ตรวจกับ source ก่อนเขียน code ที่ไม่มีคำอธิบายจะแสดงแค่ message */
const EXPLAIN = {
  // ใช้ร่วมกัน
  INTERNAL_SERVER_ERROR: ['error ธรรมดาที่ไม่ใช่ `core.IError` หลุดออกมา หรือ `core.Wrap` ห่อ error ที่ไม่มี code', 'ดู cause ใน log หรือ Sentry แล้วคืน error ที่มี code ของตัวเองในเคสที่คาดไว้แล้ว'],
  DATABASE_ERROR: ['query ผิด ต่อฐานข้อมูลไม่ได้ หรือ transaction เริ่มหรือ commit ไม่สำเร็จ', 'ดูข้อความจริงของ driver ใน log เพราะตัว response ตั้งใจไม่บอกรายละเอียด'],
  DUPLICATE_KEY: ['เขียนค่าที่ชนกับ unique constraint หรือ unique index', 'ดัก code นี้แล้วคืนข้อความที่บอกว่าค่าไหนซ้ำ'],
  FOREIGN_KEY_VIOLATED: ['อ้างถึงแถวที่ไม่มี หรือลบแถวที่ยังมีแถวอื่นอ้างอยู่', 'ตรวจว่าแถวปลายทางมีจริงก่อนเขียน หรือจัดการแถวลูกก่อนลบ'],
  CHECK_CONSTRAINT_VIOLATED: ['ค่าไม่ผ่าน CHECK constraint ของตาราง', 'เพิ่มกฎเดียวกันใน `Valid()` เพื่อให้คนเรียกรู้ว่า field ไหนผิด'],
  REQUEST_CANCELED: ['ผู้เรียกปิดการเชื่อมต่อไปก่อนได้คำตอบ', 'ไม่ต้องทำอะไร และไม่ถูกส่งเข้า Sentry เพราะต่ำกว่า 500 ถ้าเจอถี่ให้ดูว่า endpoint ช้าเกินไปไหม'],
  NOT_FOUND: ['`FindOne` หรือ query ที่ต้องได้หนึ่งแถวไม่เจออะไร', 'คืน error ที่บอกว่าอะไรไม่พบ เช่น `errmsgs.NotFoundCustomError("order")`'],
  UNAUTHORIZED: ['ไม่ได้ส่ง token หรือ token หมดอายุหรือไม่ถูกต้อง', 'ส่ง `Authorization: Bearer <token>` แล้วให้ผู้ใช้ล็อกอินใหม่ถ้ายังไม่ผ่าน'],
  FORBIDDEN: ['ล็อกอินแล้วแต่ `ContextUser.Segment` ไม่ตรงกับ role ที่ `RequireRole` กำหนด', 'ดูว่า `UserResolver` ใส่ค่า `Segment` ให้ผู้ใช้หรือเปล่า'],

  // HTTP
  HTTP_ERROR: ['ฝั่ง server คือไม่มี route นี้หรือใช้ method ผิด ฝั่ง Requester คือปลายทางตอบ error โดยไม่มี `code` ใน JSON', 'ดู status ประกอบ 404 กับ 405 ให้เทียบ URL และ method กับ route ที่ลงทะเบียนไว้'],
  REQUEST_TOO_LARGE: ['body ใหญ่กว่าเพดาน (ปกติ 10 MB)', 'ตั้ง `core.BodyLimit` ให้ route นั้น หรือให้ client อัปโหลดตรงเข้า storage'],
  TOO_MANY_REQUESTS: ['เรียกเกินจำนวนที่ `core.RateLimit` กำหนดในช่วงเวลานั้น', 'รอตาม header `Retry-After` ก่อนเรียกใหม่'],
  INVALID_PARAMS: ['ค่าที่ส่งมาไม่ผ่าน `Valid()` หรือแปลงเป็นชนิดของ field ไม่ได้ ถ้าเป็น job คือ params ไม่ตรงกับ struct', 'ดู `fields` ใน response ว่า field ไหนผิดเพราะอะไร'],
  INVALID_BODY: ['อ่าน body ไม่จบ หรือเนื้อหาไม่ตรงกับ `Content-Type`', 'ตรวจว่า client ส่งรูปแบบเดียวกับที่ประกาศใน header'],
  INVALID_JSON: ['body ไม่ใช่ JSON ที่ถูกต้อง หรือชั้นนอกสุดเป็นคนละชนิด เช่นส่ง array มาแทน object', 'ตรวจ body ที่ client ส่งจริง'],
  UNSUPPORTED_MEDIA_TYPE: ['ไม่ได้ส่ง `Content-Type` หรือส่งชนิดที่ไม่รองรับ', 'ส่ง `Content-Type: application/json` หรือชนิดอื่นที่ข้อความบอกไว้'],

  // Auth
  AUTH_UNAVAILABLE: ['ตรวจ token ไม่ได้เพราะต่อฐานข้อมูลหรือระบบยืนยันตัวตนไม่ติด ไม่ได้แปลว่า token ผิด', 'ให้ client ลองใหม่โดยไม่ทิ้ง token'],
  INVALID_JWT: ['JWT หมดอายุ ลายเซ็นไม่ตรง หรือเซ็นด้วย algorithm ที่ไม่ใช่ HMAC', 'ตรวจว่าฝั่งออกและฝั่งตรวจใช้ secret เดียวกัน'],
  CONFIG_ERROR: ['เรียก `SignToken` บน Auth ที่สร้างด้วย `NewAuth`', 'สร้างด้วย `core.NewJWTAuth` หรือเซ็นเองด้วย `core.SignJWT`'],

  // Config
  INVALID_CONFIG: ['env ที่จำเป็นว่างหรือมีค่าที่ไม่รู้จัก message บอกชื่อ env ไว้', 'ตั้ง env ตัวนั้น ถ้าตั้งผ่าน environment variable ต้องมี `APP_` นำหน้า'],

  // ข้อมูล
  MONGO_DISABLED: ['ใช้ Mongo โดยไม่ได้ตั้งค่าการเชื่อมต่อ หรือเรียกชื่อ connection ที่ไม่ได้ลงทะเบียน', 'ตั้ง `DB_MONGO_NAME` กับที่อยู่ของ server แล้วส่ง `core.WithMongo` ให้ App'],
  INVALID_ID: ['id ที่ส่งมาไม่ใช่ ObjectID', 'ตรวจ id ตั้งแต่ใน `Valid()`'],
  UNSCOPED_UPDATE: ['เรียก `Updates` โดยไม่มีเงื่อนไข', 'ใส่ `Where` หรือใช้ `UpdateAll` ถ้าตั้งใจแก้ทั้ง collection'],
  UNSCOPED_DELETE: ['เรียก `Delete` หรือ `DeleteOne` โดยไม่มีเงื่อนไข', 'ใส่ `Where` หรือใช้ `DeleteAll` ถ้าตั้งใจลบทั้ง collection'],
  CACHE_MISS: ['ไม่มี key นี้ใน cache หรือหมดอายุแล้ว เป็นผลปกติ ไม่ใช่ความผิดพลาด', 'ใช้ `core.Remember` หรือดัก code นี้แล้วไปอ่านจากต้นทาง'],
  CACHE_DECODE: ['ส่ง nil เป็นตัวรับค่า', 'ส่ง pointer ของตัวแปรที่จะรับ'],
  CACHE_INCR: ['เรียก `Incr` กับ key ที่เก็บค่าที่ไม่ใช่ตัวเลข', 'แยก key ของตัวนับออกจาก key อื่น'],
  LOCK_NOT_ACQUIRED: ['มี process อื่นถือ lock นี้อยู่', 'ถ้างานทำซ้ำไม่ได้ให้ข้ามไป ถ้ารอได้ใช้ `core.LockWait`'],
  LOCK_LOST: ['lock หมดอายุหรือถูกคนอื่นถือไปแล้วตอนเรียก `Extend`', 'หยุดงานทันที แล้วตั้ง ttl ให้ยาวกว่าช่วงที่ต่ออายุ'],
  OBJECT_NOT_FOUND: ['ไม่มีไฟล์ตาม key นี้ใน bucket', 'ตรวจ key ที่เก็บไว้ และดูว่า `S3_PREFIX` ตรงกันระหว่างฝั่งเขียนกับฝั่งอ่าน'],
  STORAGE_DISABLED: ['ใช้ storage โดยไม่ได้ตั้ง `S3_BUCKET` หรือเรียกชื่อ bucket ที่ไม่ได้ลงทะเบียน', 'ตั้ง env ของ S3 ส่วนใน test ใช้ `core.NewMemoryStorage()`'],

  // Jobs
  JOB_NOT_FOUND: ['ชื่อ job ผิด หรือ process นี้ไม่ได้ลงทะเบียน job นั้น', 'ลงทะเบียน job ชุดเดียวกันทั้งฝั่งที่สั่งงานและฝั่ง worker'],
  JOB_PAUSED: ['job ถูกพักไว้ด้วย `Pause`', 'เรียก `Resume` ก่อนสั่งงานใหม่'],
  JOB_WAIT_IN_TRANSACTION: ['เรียก `TriggerAndWait` ใน `core.DBTransaction` ซึ่ง worker ยังมองไม่เห็นงานจนกว่าจะ commit', 'ใช้ `Trigger` ใน transaction หรือย้าย `TriggerAndWait` ออกมาหลัง commit'],
  JOB_RUN_NOT_FOUND: ['run id ผิด หรือถูกลบตามอายุที่ตั้งไว้', 'ตรวจ id และค่า `RetainRuns` ของ job'],
  JOB_RUN_NOT_FINISHED: ['สั่ง `Replay` run ที่ยังรอคิวหรือกำลังทำอยู่', 'รอให้จบหรือ `Cancel` ก่อน'],
  JOB_RUN_FINISHED: ['สั่ง `Cancel` run ที่จบไปแล้ว', 'ไม่ต้องทำอะไร ถ้าอยากรันใหม่ใช้ `Replay`'],
  JOB_NOT_REPLAYABLE: ['job นี้ตั้ง `Replayable` เป็น false', 'สั่งงานใหม่ด้วย `Trigger` ถ้าแน่ใจว่าทำซ้ำได้'],
  JOB_WORKER_LOST: ['worker ที่ทำงานนี้หยุดไปโดยไม่ได้บันทึกผล เช่น pod ถูก kill หรือ memory เต็ม', 'ดู log ช่วงเวลานั้น แล้ว `Replay` ถ้างานทำซ้ำได้'],
  SKIPPED: ['job ตั้ง `ConcurrencySkip` ไว้และจำนวนที่รันพร้อมกันเต็มแล้ว', 'เป็นไปตามที่ตั้งไว้ อยากให้เข้าคิวแทนใช้ `ConcurrencyEnqueue`'],
  INVALID_JOB: ['`JobDef` ไม่มีชื่อ ไม่มี handler หรือประกาศ params ที่ struct ไม่มี', 'ปรับ definition ตามที่ message บอก error นี้เกิดตอนเปิด service'],
  DUPLICATE_JOB: ['ลงทะเบียนชื่อ job ซ้ำใน registry เดียวกัน', 'ตั้งชื่อใหม่ หรือลบการลงทะเบียนที่ซ้ำ'],
  QUEUE_CLOSED: ['สั่งงานหลังจาก runner เริ่มปิดแล้ว', 'หยุดรับงานใหม่ก่อนปิด runner'],
  LIMITER_NO_REDIS: ['ใช้ `NewRedisLimiter` กับ cache ที่ไม่ใช่ Redis', 'ตั้ง `CACHE_*` ให้ชี้ไป Redis หรือใช้ `core.NewInProcessLimiter` ถ้ามี replica เดียว'],

  // MQ และ Pub/Sub
  MQ_DISABLED: ['ใช้ MQ โดยไม่ได้ตั้งค่าการเชื่อมต่อ', 'ตั้ง `MQ_CONNECTION_STRING` หรือ `MQ_HOST` ส่วนใน test ใช้ `core.NewMemoryMQ()`'],
  MQ_NO_ROUTE: ['publish แบบ `Mandatory` แต่ไม่มี queue ไหนผูกกับ exchange และ routing key นี้', 'ประกาศ queue และ binding ก่อน publish'],
  MQ_NACK: ['broker ไม่รับ message', 'publish ใหม่ และดูสถานะของ queue ปลายทาง'],
  MQ_CLOSED: ['publish หลังปิดการเชื่อมต่อแล้ว', 'หยุด publish ก่อน service ปิด'],
  MQ_CONSUMER_EMPTY: ['เปิด consumer ที่ยังไม่ได้ผูก handler', 'ลงทะเบียน handler ก่อนเรียก `Start`'],
  MQ_TOPOLOGY_MISMATCH: ['ประกาศ exchange ชื่อเดิมด้วยชนิดที่ต่างจากเดิม', 'ใช้ชนิดเดียวกันทุกที่ หรือเปลี่ยนชื่อ exchange'],
  PUBSUB_DISABLED: ['ใช้ Pub/Sub โดยไม่ได้ตั้งค่า Redis', 'ตั้ง `CACHE_HOST` หรือ `CACHE_CONNECTION_STRING`'],
  SUBSCRIBER_EMPTY: ['เปิด subscriber ที่ยังไม่ได้ผูก handler', 'ลงทะเบียน handler ก่อนเรียก `Start`'],

  // ต่อระบบอื่น
  NETWORK_ERROR: ['ต่อปลายทางไม่ได้ เช่น DNS ผิด port ปิด หรือ TLS ไม่ผ่าน', 'ดู cause ใน log แล้วลองเรียก URL เดียวกันจากเครื่องที่ service รันอยู่'],
  UPSTREAM_TIMEOUT: ['ปลายทางตอบไม่ทันเวลาของ context', 'เพิ่ม timeout หรือย้ายงานไปทำใน job'],
  MAILER_DISABLED: ['ส่งเมลโดยไม่ได้ตั้ง `EMAIL_SERVER`', 'ตั้ง env ของ SMTP ส่วนใน test ใช้ `core.NewMemoryMailer()`'],
  MAIL_NO_RECIPIENT: ['message ไม่มีผู้รับเลย', 'ตรวจว่ามีอีเมลก่อนส่ง'],
  MAIL_TEMPLATE_NOT_FOUND: ['ชื่อ template ไม่ตรงกับที่โหลดไว้', 'ดูชื่อที่มีจริงด้วย `MailTemplates.Names()`'],
  PUSH_DISABLED: ['ส่ง push โดยไม่ได้ตั้ง credential ของ Firebase', 'ตั้ง `FIREBASE_CREDENTIAL` ส่วนใน test ใช้ `core.NewMemoryPusher()`'],
  PUSH_TOKEN_UNREGISTERED: ['ผู้ใช้ลบแอปหรือ token หมดอายุ', 'ลบ token นี้ออกจากฐานข้อมูล'],
  PUSH_RATE_LIMITED: ['ส่งเกินโควตาของ FCM', 'เว้นระยะแล้วส่งใหม่ หรือส่งเป็นชุด'],
  CHAT_DISABLED: ['ส่งข้อความผ่าน provider ที่ไม่ได้ลงทะเบียน', 'ส่ง provider ให้ App ด้วย `core.WithChat` และเรียกชื่อให้ตรง'],
  CHAT_NOT_IN_CHANNEL: ['bot ยังไม่ได้อยู่ใน channel นั้น', 'พิมพ์ `/invite @ชื่อแอป` ใน channel'],
  CHAT_CHANNEL_NOT_FOUND: ['channel id ผิด หรือเป็น private channel ที่ยังไม่ได้เชิญ bot', 'ตรวจ id แล้วเชิญ bot เข้า channel'],
  CHAT_UNAUTHORIZED: ['Slack ไม่รับ bot token', 'ตรวจ `CHAT_SLACK_TOKEN` ว่าเป็น token ปัจจุบันของแอป'],
  CHAT_RATE_LIMITED: ['ส่งถี่เกินที่ Slack ให้', 'ใช้ `core.Retry` ซึ่งรอตามเวลาที่ Slack บอกให้เอง'],

  // AI
  LLM_DISABLED: ['เรียกโมเดลโดยไม่ได้ตั้งค่า provider', 'ตั้ง `AI_PROVIDER` กับ `AI_API_KEY` ส่วนใน test ใช้ `core.NewMemoryLLM()`'],
  LLM_INVALID_REQUEST: ['request ไม่ครบหรือขัดกันเอง ตรวจพบก่อนส่งไปหาโมเดล', 'อ่าน message แล้วปรับ request ตามนั้น'],
  LLM_UNSUPPORTED: ['โมเดลที่ตั้งไว้ไม่มีความสามารถที่ขอ เช่น tool หรือรูปภาพ', 'ดู `Capabilities()` ก่อนเรียก หรือเปลี่ยนโมเดล'],
  LLM_ATTACHMENT_TOO_LARGE: ['ไฟล์แนบรวมกันเกิน `core.LLMMaxAttachmentBytes`', 'ย่อรูปหรือแบ่งส่ง'],
  LLM_UNAUTHORIZED: ['ผู้ให้บริการไม่รับ API key', 'ตรวจ `AI_API_KEY` และสิทธิ์ของ key กับโมเดลนั้น'],
  LLM_MODEL_NOT_FOUND: ['ไม่มีโมเดลชื่อนี้ หรือ key นี้ใช้ไม่ได้', 'ตรวจ `AI_MODEL`'],
  LLM_RATE_LIMITED: ['เกินโควตาของผู้ให้บริการ', 'ลดจำนวนที่เรียกพร้อมกัน หรือย้ายไปทำใน job ที่ retry ได้'],
  LLM_PROVIDER_ERROR: ['ผู้ให้บริการมีปัญหาฝั่งเขา', 'ลองใหม่ภายหลัง'],
  LLM_ERROR: ['ต่อผู้ให้บริการไม่ได้ หรือคำตอบอ่านไม่ออก', 'ลองใหม่ ถ้ายังเจอให้ตรวจ `AI_BASE_URL`'],
  LLM_MEMORY_EXHAUSTED: ['test เรียกโมเดลมากครั้งกว่าคำตอบที่เตรียมไว้', 'เพิ่มคำตอบด้วย `core.QueueLLMReply`'],
  EMBED_DISABLED: ['ทำ embedding โดยไม่ได้ตั้งโมเดล', 'ตั้ง `AI_EMBED_MODEL`'],

  // ประกอบ service
  DUPLICATE_MODULE: ['ใส่ module ชื่อเดียวกันสองครั้ง', 'ตั้งชื่อให้ต่างกัน'],
  INVALID_MODULE: ['module เป็น nil หรือชื่อมีตัวอักษรที่ใช้ไม่ได้', 'ใช้ตัวเล็ก ตัวเลข `-` และ `_` เท่านั้น'],
  CSV_INVALID_TYPE: ['แถวไม่ใช่ struct หรือมี field ชนิดที่แปลงเป็นข้อความไม่ได้', 'ใช้ชนิดพื้นฐาน `time.Time` หรือชนิดที่มี `encoding.TextMarshaler` และใส่ `csv:"-"` ให้ field ที่ไม่ต้องการ'],
  APIDOCS_UNPROTECTED: ['เปิดหน้าเอกสารนอก dev โดยไม่มีการป้องกัน', 'ตั้ง `APP_APIDOCS_PASSWORD` หรือส่ง `Options.Auth`'],
  DEVTOOLS_UNPROTECTED: ['เปิด devtools นอก dev โดยไม่มีการป้องกัน', 'ตั้ง `APP_DEVTOOLS_PASSWORD` หรือส่ง `Options.Auth`'],
  DEVTOOLS_READ_ONLY: ['สั่งงานผ่าน devtools ที่เปิดแบบอ่านอย่างเดียว', 'ตั้ง `Options.AllowWrite` ถ้าต้องการให้สั่งงานได้'],

  // เฉพาะ code ที่คำนวณตอนรัน
  VALIDATION_ERROR: ['กฎที่ต้องถามฐานข้อมูล (`Unique`, `Exists`, `Check`) ทำงานไม่สำเร็จ ไม่ได้แปลว่าค่าผิด', 'ดู cause ใน log เหมือน `DATABASE_ERROR`'],
}

/**
 * code ที่ source ไม่ได้เขียนไว้ตรงๆ ในจุดที่สร้าง error (`site` คือไฟล์#ฟังก์ชันของจุดนั้น)
 * build เทียบสองทาง: จุดใหม่ที่ไม่มีในนี้ และ `literal` ที่หายไปจาก source ทำให้ไม่ผ่านทั้งคู่
 */
const COMPUTED = [
  {site: 'llm/goai/goai.go#llm.mapError', codes: [
    {code: 'LLM_UNAUTHORIZED', status: [401, 403]},
    {code: 'LLM_MODEL_NOT_FOUND', status: [404]},
    {code: 'LLM_RATE_LIMITED', status: [429]},
    {code: 'LLM_PROVIDER_ERROR', status: ['5xx']},
    {code: 'LLM_REQUEST_REJECTED', status: ['4xx อื่น']},
    // embed.go เปลี่ยน LLM_ เป็น EMBED_ ให้ code ชุดเดียวกัน
    {code: 'EMBED_UNAUTHORIZED', status: [401, 403], literal: 'EMBED_'},
    {code: 'EMBED_MODEL_NOT_FOUND', status: [404], literal: 'EMBED_'},
    {code: 'EMBED_RATE_LIMITED', status: [429], literal: 'EMBED_'},
    {code: 'EMBED_REQUEST_REJECTED', status: ['4xx อื่น'], literal: 'EMBED_'},
    {code: 'EMBED_ERROR', status: [502], literal: 'EMBED_'},
  ]},
  {site: 'devtools/api.go#errNoJobs', codes: [
    {code: 'DEVTOOLS_NO_JOB_REGISTRY', status: [404], literal: 'DEVTOOLS_NO_JOB_'},
    {code: 'DEVTOOLS_NO_JOB_STORE', status: [404], literal: 'DEVTOOLS_NO_JOB_'},
  ]},
  // valid.Errors บอก code ผ่าน method ไม่ได้สร้างด้วย core.New
  {file: 'valid/valid.go', codes: [
    {code: 'INVALID_PARAMS', status: [400], message: 'Invalid parameters'},
    {code: 'VALIDATION_ERROR', status: [500], message: 'validation could not be completed'},
  ]},
  // ส่งต่อ code ของ error ที่รับมา ไม่มี code ใหม่
  {site: 'error.go#wrap', codes: []},
  {site: 'job_lost.go#lostVerdict', codes: []},
  {site: 'requester.go#restyError', codes: [{code: 'HTTP_ERROR', status: []}]},
  // <KEY>_NOT_FOUND เขียนอธิบายไว้ในหน้าแทน
  {site: 'errmsgs/general.go#NotFoundCustomError', codes: []},
]

/** ชื่อที่ใช้เริ่มกฎของแต่ละ type ใน package valid */
const BUILDERS = {
  StringField: 'Str', NumberField: 'Int / Float', BoolField: 'Bool',
  TimeField: 'Time', ArrayField: 'Arr', AnyField: 'Field',
}

const cell = (md) => md.replace(/\s+/g, ' ').replace(/(?<!\\)\|/g, '\\|').trim()
const code = (text) => (text.includes('`') ? `\`\` ${text} \`\`` : `\`${text}\``)

const collect = ({api, pageOfFile, pages}) => {
  const known = new Set(COMPUTED.map((c) => c.site))
  // llmtest เป็นชุด test ส่วน errorForSpan บันทึกลง trace อย่างเดียว ไม่มีใครได้รับเป็นคำตอบ
  const isPublic = (site) => pageOfFile(site.file) && site.pkg !== 'llmtest' && site.func !== 'errorForSpan'

  const strays = api.dynamicErrors.filter((s) => isPublic(s) && !known.has(`${s.file}#${s.func}`))
  if (strays.length) {
    throw new Error(
      `error ที่ code คำนวณตอนรันและยังไม่มีคำบอกว่าเป็นอะไรได้บ้าง:\n  ${strays.map((s) => `${s.file}:${s.line} ${s.code}`).join('\n  ')}\n` +
        'เพิ่มใน COMPUTED ของ scripts/v2-error-codes.mjs',
    )
  }

  const sites = api.errors.filter(isPublic).map((s) => ({...s, statuses: s.status ? [s.status] : []}))
  for (const entry of COMPUTED) {
    for (const c of entry.codes) {
      if (!api.codeLiterals.includes(c.literal ?? c.code)) {
        throw new Error(`${c.code} ไม่มีใน source แล้ว — แก้ COMPUTED ใน scripts/v2-error-codes.mjs`)
      }
      sites.push({code: c.code, statuses: c.status, message: c.message, file: entry.file ?? entry.site.split('#')[0]})
    }
  }

  const codes = new Map()
  for (const s of sites) {
    const c = codes.get(s.code) ?? {code: s.code, statuses: [], messages: [], sentinels: [], pages: []}
    codes.set(s.code, c)
    const add = (list, value) => value && !list.includes(value) && list.push(value)
    s.statuses.forEach((x) => add(c.statuses, x))
    add(c.messages, s.message)
    add(c.sentinels, s.sentinel)
    add(c.pages, pageOfFile(s.file))
  }

  const unknown = Object.keys(EXPLAIN).filter((c) => !codes.has(c))
  if (unknown.length) throw new Error(`คำอธิบายของ code ที่ไม่มีใน source แล้ว: ${unknown.join(', ')} — แก้ EXPLAIN ใน scripts/v2-error-codes.mjs`)

  for (const c of codes.values()) {
    c.pages.sort((a, b) => pages.indexOf(a) - pages.indexOf(b))
    // code ที่หลายเรื่องใช้ร่วมกันอยู่ในหมวดแรก ที่เหลือบอกในคอลัมน์ "มาจาก"
    const shared = c.sentinels.some((s) => s.startsWith('errmsgs.')) || c.pages[0].slug === 'errors'
    c.group = shared ? 'ใช้ร่วมกันทุกส่วน' : c.pages[0].title
    c.shared = shared
  }
  // ตามลำดับที่เขียนคำอธิบายไว้ (เจอบ่อยก่อน) ที่เหลือตามลำดับใน source
  const explained = Object.keys(EXPLAIN)
  const rank = (c) => (explained.includes(c.code) ? explained.indexOf(c.code) : explained.length)
  return [...codes.values()].sort((a, b) => rank(a) - rank(b))
}

const row = (c) => {
  const [cause, fix] = EXPLAIN[c.code] ?? []
  const shown = c.messages.slice(0, 3).map(code)
  const rest = c.messages.slice(3).map(code)
  const lines = [
    shown.join('<br>'),
    // code ที่มีข้อความเป็นสิบแบบ เก็บส่วนที่เหลือไว้ให้กดดู ตารางจะได้อ่านไล่ลงมาได้
    rest.length ? `<details><summary>ข้อความอื่นอีก ${rest.length} แบบ</summary>${rest.join('<br>')}</details>` : '',
    cause ?? '',
    fix ? `**แก้:** ${fix}` : '',
    c.sentinels.length ? `เทียบด้วย ${c.sentinels.map((s) => code(`errors.Is(err, ${s})`)).join(' หรือ ')}` : '',
  ].filter(Boolean)
  const from = c.pages.map((p) => `[${p.title}](./api/${p.slug}.md)`).join(', ')
  const status = c.statuses.length ? c.statuses.join(', ') : c.code === 'SKIPPED' ? 'ไม่มี' : 'ตามจริง'
  return `| <a id="${c.code}" href="#${c.code}">\`${c.code}\`</a> | ${status} | ${cell(lines.join('<br>').replace('<br><details>', '<details>').replace('</details><br>', '</details>'))} | ${from} |`
}

const table = (codes) => `| Code | Status | ความหมายและวิธีแก้ | มาจาก |\n|---|---|---|---|\n${codes.map(row).join('\n')}`

export const errorCodesPage = ({api, pageOfFile, pages, link}) => {
  const codes = collect({api, pageOfFile, pages})
  const taken = new Set(codes.map((c) => c.code))
  const groups = ['ใช้ร่วมกันทุกส่วน', ...pages.map((p) => p.title)]
    .map((title) => ({title, codes: codes.filter((c) => c.group === title)}))
    .filter((g) => g.codes.length)

  const rule = (name) => {
    const [type, method] = name.split('.')
    const to = link('valid', name)
    const text = type === 'Validator' ? method : `${BUILDERS[type]}: ${method}`
    return to ? `[${text}](./api/${to.slice(2)})` : text
  }
  // REQUIRED ขึ้นได้จากทุก builder เขียนรวมเป็นคำเดียวอ่านง่ายกว่าไล่หกชื่อ
  const rules = (r) => {
    if (!r.rules.length) return 'ใช้เองกับ `Must`'
    const methods = new Set(r.rules.map((n) => n.split('.')[1]))
    return methods.size === 1 && r.rules.length > 3 ? `${[...methods][0]} ของทุกชนิด` : r.rules.map(rule).join(', ')
  }

  return `---
editLink: false
lastUpdated: false
---

# Error codes

ทุก code ที่ framework ตอบได้เอง สร้างจาก source จึงตรงกับรุ่นนี้เสมอ ข้อความที่มี … คือจุดที่ใส่ค่าจริงตอนตอบ
ส่วน code ที่ service ของคุณประกาศเองด้วย \`core.New\` ไม่อยู่ในหน้านี้

\`\`\`json
{
  "code": "INVALID_PARAMS",
  "message": "Invalid parameters",
  "fields": {
    "email": {"code": "INVALID_EMAIL", "message": "The email field must be a valid email address", "in": "body"}
  }
}
\`\`\`

\`code\` ชั้นนอกดูได้จากตารางของแต่ละส่วน ส่วน \`code\` ใน \`fields\` ดูที่ [ค่าไม่ผ่าน validation](#validation)
วิธีคืน error จาก service เองอยู่ใน [Error Handling](./error-handling.md)

::: tip ใน dev จะเห็นข้อความไม่เหมือนตาราง
เมื่อ \`APP_ENV=dev\` และ error มีต้นเหตุอยู่ข้างใน framework จะตอบข้อความของต้นเหตุแทน เพื่อให้แก้ได้เร็ว ส่วน code กับ status เหมือนกันทุก environment
:::

${groups.map((g) => {
  const id = `group-${g.title === 'ใช้ร่วมกันทุกส่วน' ? 'common' : pages.find((p) => p.title === g.title).slug}`
  const note = g.title === 'ใช้ร่วมกันทุกส่วน'
    ? '\n\nอยู่ใน package `errmsgs` ให้ service คืนหรือเทียบได้ ถ้าอยากบอกว่าอะไรไม่พบ ใช้ `errmsgs.NotFoundCustomError("order")` ซึ่งให้ code `ORDER_NOT_FOUND`'
    : ''
  return `## ${g.title} {#${id}}${note}\n\n${table(g.codes)}`
}).join('\n\n')}

## ค่าไม่ผ่าน validation {#validation}

code ของแต่ละ field ใน \`fields\` ของ \`INVALID_PARAMS\` ข้อความเปลี่ยนได้ด้วย \`valid.SetMessage\` หรือ \`Message\` ต่อท้ายกฎ
คำอธิบายกฎทั้งหมดอยู่ใน [Validation](./validation.md)

| Code | ข้อความ | มาจากกฎ |
|---|---|---|
${api.validationRules.map((r) => {
  // บาง code มีทั้งความหมายระดับ response และระดับ field
  const id = taken.has(r.code) ? `field-${r.code}` : r.code
  return `| <a id="${id}" href="#${id}">\`${r.code}\`</a> | ${cell(code(r.message))} | ${cell(rules(r))} |`
}).join('\n')}
`
}
