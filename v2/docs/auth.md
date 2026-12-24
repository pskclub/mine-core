# Authentication

`core.Auth` คือการยืนยันตัวตนด้วย bearer token พร้อม middleware ของ echo token จะถูกตรวจด้วยกลยุทธ์
**`TokenVerifier`** แปลงเป็น `ContextUser` แล้วแนบไว้ให้ handler อ่านผ่าน `c.GetUser()`
กลยุทธ์ที่มีมาให้ครอบคลุม **JWT** และ **opaque/hashed token** (API key, token แบบ sha256
ที่ไปค้นใน store) และ **ต่อกันเป็น chain** ได้

## Setup

```go
// JWT (HS256)
auth := core.NewJWTAuth(env.Config().JWTSecret)

// opaque token (see "Opaque tokens" below)
auth := core.NewAuth(core.HashedTokenVerifier(lookup))

// accept either
auth := core.NewAuth(core.ChainVerifiers(
    core.JWTVerifier(secret),
    core.HashedTokenVerifier(lookup),
))
```

<a id="protecting-routes"></a>

## ป้องกัน route

ใส่ `auth.Middleware()` เป็นราย route หรือราย group ถ้าไม่มี token, token ไม่ถูกต้อง หรือหมดอายุ
จะตอบ `401 UNAUTHORIZED` (ออกมาเป็น error body มาตรฐาน):

```go
e := core.NewHTTPServer(app, nil)

// per route
e.GET("/me", Me, auth.Middleware())

// per group — everything under /api requires auth
api := e.Group("/api", auth.Middleware())
api.GET("/projects", ListProjects)
```

ใน handler ที่ป้องกันไว้ อ่าน user ได้เลย:

```go
func Me(c core.IHTTPContext) error {
    user := c.GetUser()      // *core.ContextUser (never nil in a protected route)
    return c.JSON(200, user) // user.ID, user.Email, user.Segment (role), user.Token, ...
}
```

<a id="a-token-that-could-not-be-checked"></a>

### เมื่อตรวจ token ไม่ได้

401 ทำให้ client ทิ้ง token ของตัวเอง จึงใช้เฉพาะกับ token ที่ตรวจแล้วและไม่ผ่านเท่านั้น:

| verifier คืนอะไร | client ได้อะไร |
|---|---|
| `IError` (รวมถึงที่อยู่หลัง `%w`) | status และ code ของ error นั้น |
| connection ถูกปฏิเสธหรือหลุด, timeout | `503 AUTH_UNAVAILABLE` |
| `context.Canceled` (client ออกไปแล้ว) | `499 REQUEST_CANCELED` |
| error อื่นๆ หรือ user เป็น nil | `401 UNAUTHORIZED` |

ใน chain ผลของกลยุทธ์ที่ตรวจไม่ได้ชนะกลยุทธ์ที่ตรวจแล้วไม่ผ่าน

::: warning
**verifier ที่ค้นด้วย `repository` ต้องแปลง error เอง** เพราะ repository คืน `IError` ซึ่งถูกใช้เป็นคำตอบตรงๆ:
ไม่เจอ token กลายเป็น **404 `NOT_FOUND`** ไม่ใช่ 401 และ database ล่มกลายเป็น 500 `DATABASE_ERROR` ไม่ใช่ 503
ใช้ `*gorm.DB` ตรงๆ แบบ[ตัวอย่างข้างล่าง](#opaque-tokens-sha256-api-keys) หรือแปลงให้ชัด:

```go
if errors.Is(err, errmsgs.NotFound) {
    return nil, errmsgs.Unauthorized
}
```
:::

<a id="named-auth"></a>

## หลาย guard ใน service เดียว

ตั้งชื่อให้ `Auth` แล้วลงทะเบียนไว้กับ App ตอนประกอบ module จากนั้นหยิบมาใช้บน route ด้วยชื่อ:

```go
// cmd/modules.go
app.RegisterAuth("default", core.NewAuth(core.HashedTokenVerifier(customers.FindCaller)))
app.RegisterAuth("admin", core.NewAuth(core.HashedTokenVerifier(staff.FindCaller)))
```

```go
e.GET("/notes", c.List, e.App().Auth().Middleware())
e.GET("/admin/users", c.Users, e.App().Auth("admin").Middleware())
```

สองชื่อบน token คนละตารางคือกุญแจคนละดอก token ของลูกค้าเปิด route ของ staff ไม่ได้ แม้จะลืมเช็ก role

ชื่อที่ไม่มีใครลงทะเบียนจะถูก log เป็น error ตอนประกอบ route และตอบ 500 ทุก request
รวมถึง route ที่ใช้ `Optional()` เพราะ guard ที่หายไปต้องไม่กลายเป็นประตูที่เปิดอยู่

service ส่วนใหญ่ห่อไว้ใน package `middlewares` ให้ route อ่านง่าย ซึ่งเหลือบรรทัดเดียว:

```go
func AuthRequire(e *core.Server) echo.MiddlewareFunc { return e.App().Auth().Middleware() }
func AdminRequire(e *core.Server) echo.MiddlewareFunc { return e.App().Auth("admin").Middleware() }
```

แบบนี้ใช้แทน `sync.Map` ระดับ package ที่ใช้ `*core.App` เป็น key

## Optional auth

ถ้ามี token ให้ตรวจ แต่ยอมให้ request ที่ไม่ระบุตัวตนผ่านได้ (request เหล่านั้น `c.GetUser()` เป็น
`nil`):

```go
e.GET("/feed", Feed, auth.Optional())
```

token ที่ตรวจไม่ผ่านหรือหมดอายุก็ให้บริการแบบไม่ระบุตัวตนเช่นกัน แต่ token ที่ **ตรวจไม่ได้**
จะเป็น 503 ไม่อย่างนั้นผู้ใช้ที่ login อยู่จะเห็นหน้าแบบยังไม่ login ทุกครั้งที่ค้น token ไม่สำเร็จ

| verifier คืนอะไร | `Middleware()` | `Optional()` |
|---|---|---|
| ไม่มี token มาเลย (ไม่เรียก verifier) | 401 | ผ่าน, `GetUser()` เป็น `nil` |
| JWT หมดอายุ หรือลายเซ็นผิด | 401 `INVALID_JWT` | ผ่าน, `GetUser()` เป็น `nil` |
| `IError` ที่ status ต่ำกว่า 500 (401, 403, …) | status และ code ของมัน | ผ่าน, `GetUser()` เป็น `nil` |
| error ธรรมดา เช่น `errors.New("unknown token")` หรือ user เป็น nil | 401 `UNAUTHORIZED` | ผ่าน, `GetUser()` เป็น `nil` |
| connection หลุด, timeout | 503 `AUTH_UNAVAILABLE` | 503 `AUTH_UNAVAILABLE` |
| `IError` ที่ status 500 ขึ้นไป | status และ code ของมัน | status และ code ของมัน |
| `context.Canceled` | 499 | 499 |

ก่อน v2.5.0 `Optional()` ปล่อยผ่านทุกแถวในตารางนี้ รวมถึงตอนระบบตรวจ token ล่ม
ถ้า route ต้องบอกผู้ใช้ว่า "session หมดอายุ" ให้ใช้ `Middleware()` เพราะ `Optional()` แยกให้ไม่ได้
ว่าไม่มี token หรือ token หมดอายุ

## Role guard

ต่อ `RequireRole` หลัง `Middleware` โดยมันจะเช็ก `ContextUser.Segment`:

```go
admin := e.Group("/admin", auth.Middleware(), auth.RequireRole("admin"))
admin.DELETE("/users/:id", DeleteUser) // 403 FORBIDDEN for non-admins
```

<a id="several-roles-per-user"></a>

### ผู้ใช้หนึ่งคนมีหลาย role

`RequireRole("admin", "staff")` แปลว่า "role เดียวของผู้ใช้เป็นตัวใดตัวหนึ่งในนี้" มันเทียบกับ `Segment`
ซึ่งเป็น string ตัวเดียว ถ้า token มี `roles` เป็น array claim นั้น**ไม่ถูกอ่านให้** (default อ่านเฉพาะ `role`
ที่เป็น string) ให้เก็บลง `Data` ด้วย resolver แล้วเขียน guard สั้นๆ ของตัวเอง:

```go
auth := core.NewJWTAuth(secret, core.WithUserResolver(func(claims jwt.MapClaims) (*core.ContextUser, error) {
    id, _ := claims["sub"].(string)
    if id == "" {
        return nil, errmsgs.Unauthorized
    }

    var roles []string
    if raw, ok := claims["roles"].([]any); ok {    // JSON array มาเป็น []any เสมอ
        for _, r := range raw {
            if s, ok := r.(string); ok {
                roles = append(roles, s)
            }
        }
    }
    return &core.ContextUser{
        ID:   id,
        Data: map[string]string{"roles": strings.Join(roles, ",")},
    }, nil
}))

// RequireAnyRole ใช้แทน auth.RequireRole และต้องต่อหลัง auth.Middleware() เหมือนกัน
func RequireAnyRole(want ...string) echo.MiddlewareFunc {
    return func(next echo.HandlerFunc) echo.HandlerFunc {
        return func(ec *echo.Context) error {
            user := core.ContextUserOf(ec)
            if user == nil {
                return errmsgs.Unauthorized
            }
            have := strings.Split(user.Data["roles"], ",")
            for _, r := range want {
                if slices.Contains(have, r) {
                    return next(ec)
                }
            }
            return errmsgs.Forbidden
        }
    }
}
```

```go
e.GET("/reports", ListReports, auth.Middleware(), RequireAnyRole("admin", "accounting"))
```

ถ้าสิทธิ์ถอนได้ทันทีมีความสำคัญ อย่าเชื่อ role ใน JWT ซึ่งอยู่จนหมดอายุ ให้อ่านจาก database ใน verifier

<a id="custom-rule"></a>

## กฎของตัวเอง

`Require` ยืนยันตัวตนแล้วให้ฟังก์ชันของคุณตัดสินต่อ คืน `nil` เพื่อให้ผ่าน หรือ error ที่ต้องการตอบ:

```go
func RequirePermission(e *core.Server, permission string) echo.MiddlewareFunc {
    app := e.App()
    allowed, ok := core.Resolve[PermissionLookup](app)
    if !ok {
        return app.NotConfigured("permission lookup")
    }
    return app.Auth("admin").Require(func(ec *echo.Context, u *core.ContextUser) error {
        yes, err := allowed(ec.Request().Context(), u.ID, permission)
        if err != nil {
            return err
        }
        if !yes {
            return emsgs.PermissionDenied
        }
        return nil
    })
}
```

```go
e.DELETE("/invoices/:id", c.Delete, middlewares.RequirePermission(e, "invoice.delete"))
```

`Require` ยืนยันตัวตนเอง **ไม่ต้องต่อหลัง `Middleware()`** ถ้าต่อจะค้น token สองรอบ
ตรงข้ามกับ `RequireRole` ที่เช็ก role อย่างเดียวและต้องต่อหลัง `Middleware()` เสมอ

`core.Resolve` หยิบสิ่งที่ module อื่นฝากไว้กับ App ดู
[ฝากของไว้กับ App](./lifecycle.md#provide-and-resolve)

## Opaque tokens (sha256 / API keys)

token ที่ไม่ใช่ JWT — คือ string แบบสุ่มหรือ opaque ที่ client ส่งมา — ตรวจด้วยการไปค้นใน store
ให้เก็บเฉพาะ **hash แบบ sha256** ถ้า database หลุดจะได้ไม่มี token ที่เอาไปใช้ได้
`HashedTokenVerifier` จะ hash token ที่เข้ามา แล้วส่ง hex digest มาให้:

```go
auth := core.NewAuth(core.HashedTokenVerifier(
    func(ctx context.Context, tokenHash string) (*core.ContextUser, error) {
        var t models.AccessToken
        if err := db.WithContext(ctx).Where("token_hash = ?", tokenHash).First(&t).Error; err != nil {
            return nil, err // error ดิบของ GORM: not found → 401, database unreachable → 503
        }
        return &core.ContextUser{ID: t.UserID, Segment: t.Role}, nil
    },
))
```

การออก token แบบนี้ (ทำตอนสร้าง):

```go
raw := utils.NewUUID()                 // give this to the client (shown once)
hash := utils.SHA256(raw)              // store only this
db.Create(&models.AccessToken{UserID: u.ID, TokenHash: hash})
return c.JSON(200, map[string]string{"token": raw})
```

<a id="accept-jwt-and-opaque-tokens"></a>

## รับทั้ง JWT *และ* opaque token

```go
auth := core.NewAuth(core.ChainVerifiers(
    core.JWTVerifier(secret),                 // tries JWT first
    core.HashedTokenVerifier(lookupAPIKey),   // then opaque API key
))
```

กลยุทธ์แรกที่หา user เจอเป็นตัวชนะ ถ้าไม่มีตัวไหนเจอ → 401 หรือ 503 ถ้ามีตัวใดตัวหนึ่ง
[ตรวจไม่ได้](#a-token-that-could-not-be-checked)

<a id="issuing-jwts-login"></a>

## ออก JWT (login)

```go
func Login(c core.IHTTPContext) error {
    // ... verify credentials ...
    token, err := auth.SignToken(jwt.MapClaims{ // requires NewJWTAuth
        "sub":   user.ID,
        "email": user.Email,
        "role":  user.Role,
    }, 24*time.Hour) // ttl; iat/exp are set automatically (ttl<=0 → no expiry)
    if err != nil {
        return err
    }
    return c.JSON(200, map[string]string{"token": token})
}
```

มี `core.SignJWT(secret, claims, ttl)` เป็น helper แยกให้เรียกใช้เดี่ยวๆ ด้วย

## Claim mapping

โดย default ชื่อ claim เหล่านี้จะถูกใส่ลงใน `ContextUser`:

| Claim | field ของ ContextUser |
|---|---|
| `sub` (หรือ `id`) | `ID` |
| `email` | `Email` |
| `username` | `Username` |
| `name` | `Name` |
| `role` | `Segment` |

token ดิบเก็บไว้ใน `user.Token` ถ้าจะเปลี่ยน mapping ทั้งหมดให้ใช้
`WithUserResolver`:

```go
auth := core.NewJWTAuth(secret, core.WithUserResolver(func(claims jwt.MapClaims) (*core.ContextUser, error) {
    id, _ := claims["sub"].(string)
    if id == "" {
        return nil, errmsgs.Unauthorized    // token ถูกต้อง แต่ไม่บอกว่าเป็นใคร
    }
    tier, _ := claims["tier"].(string)
    org, _ := claims["org"].(string)

    return &core.ContextUser{
        ID:      id,
        Segment: tier,
        Data:    map[string]string{"org": org},
    }, nil
}))
```

- ใช้ `v, _ :=` เสมอ `claims["sub"].(string)` ตรงๆ จะ panic เมื่อ token ไม่มี claim นั้น และ client ได้ 500
- mapping แบบ default **ไม่ปฏิเสธ token ที่ไม่มีทั้ง `sub` และ `id`** request ผ่าน `Middleware()` ไปโดย `GetUser().ID` เป็น `""`
  ถ้ามีระบบอื่นออก token ด้วย secret เดียวกัน ให้ใช้ resolver ที่ตรวจแบบข้างบน

ถ้าต้องดึง token ด้วยวิธีอื่น (เช่นจาก cookie หรือ header ตัวอื่น) ให้ใช้
`WithTokenLookup(func(ec *echo.Context) string { ... })`

## API

```go
// constructors
func NewJWTAuth(secret string, opts ...AuthOption) *Auth
func NewAuth(verify TokenVerifier, opts ...AuthOption) *Auth

// verifier strategies
type TokenVerifier func(ctx context.Context, token string) (*ContextUser, error)
func JWTVerifier(secret string, resolver ...UserResolver) TokenVerifier
func HashedTokenVerifier(lookup func(ctx context.Context, tokenHash string) (*ContextUser, error)) TokenVerifier
func ChainVerifiers(verifiers ...TokenVerifier) TokenVerifier

// options
func WithUserResolver(r UserResolver) AuthOption            // JWT claim mapping
func WithTokenLookup(fn func(ec *echo.Context) string) AuthOption

// tokens
func SignJWT(secret string, claims jwt.MapClaims, ttl time.Duration) (string, IError)
func (a *Auth) SignToken(claims jwt.MapClaims, ttl time.Duration) (string, IError) // NewJWTAuth only

// middleware
func (a *Auth) Middleware() echo.MiddlewareFunc      // required
func (a *Auth) Optional() echo.MiddlewareFunc        // anonymous allowed
func (a *Auth) RequireRole(roles ...string) echo.MiddlewareFunc
func (a *Auth) Require(check func(ec *echo.Context, user *ContextUser) error) echo.MiddlewareFunc

// named, per App
func (a *App) RegisterAuth(name string, auth *Auth)
func (a *App) Auth(name ...string) *Auth                    // "default" without a name; never nil
func (a *App) NotConfigured(what string) echo.MiddlewareFunc // logs now, answers 500
```

งาน token ที่ลงลึกกว่านี้ (struct ของ claim ที่กำหนดเอง, การตรวจนอก HTTP) ให้ใช้
[JWT helper](./jwt.md) โดยตรง
