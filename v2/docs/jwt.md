# JWT

helper บางๆ ที่ครอบ [golang-jwt v5](https://github.com/golang-jwt/jwt) สำหรับ sign/verify
แบบ HS256 โดยใช้ claim ที่มี type

## Claims

embed `jwt.RegisteredClaims` เพื่อให้ได้ field มาตรฐานเรื่องเวลา:

```go
import "github.com/golang-jwt/jwt/v5"

type AppClaims struct {
    UserID string `json:"user_id"`
    Role   string `json:"role"`
    jwt.RegisteredClaims
}
```

## Sign

```go
token, err := core.JWTSign(&AppClaims{
    UserID: "u-1",
    Role:   "admin",
    RegisteredClaims: jwt.RegisteredClaims{
        ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
        IssuedAt:  jwt.NewNumericDate(time.Now()),
    },
}, secret)
```

## Verify

ส่ง pointer ของ claims เข้าไป ถ้าผ่านจะมีค่าใส่กลับมาให้ การ verify ตรวจทั้ง signature แบบ HMAC
**และ** claim เรื่องเวลาคือ `exp` กับ `nbf` เมื่อ token มีสองตัวนี้ติดมา:

```go
var claims AppClaims
if err := core.JWTVerify(token, secret, &claims); err != nil {
    return err // IError, code INVALID_JWT (401)
}
useUserID(claims.UserID)
```

## API

```go
func JWTSign(claims jwt.Claims, secret string) (string, IError)
func JWTVerify(tokenString string, secret string, dest jwt.Claims) IError
```

- **ไม่ตรวจ `iat`** token ที่ `iat` อยู่ในอนาคตยังผ่าน ถ้าต้องใช้ (เช่น ปฏิเสธ token ที่ออกก่อนเปลี่ยน
  รหัสผ่าน) ให้อ่าน `claims.IssuedAt` มาเทียบเอง
- **ไม่บังคับให้มี `exp`** token ที่ไม่มี `exp` ใช้ได้ตลอดไป ตั้ง `ExpiresAt` ทุกครั้งที่ sign
  หรือใช้ [`auth.SignToken`](./auth.md#issuing-jwts-login) ที่รับ ttl
- รับเฉพาะการ sign ด้วยวิธีในกลุ่ม HMAC (algorithm ไม่ตรงจะถูกปฏิเสธ)
- secret ผิด, token หมดอายุ หรือ payload ถูกแก้ จะคืน 401 `INVALID_JWT`
