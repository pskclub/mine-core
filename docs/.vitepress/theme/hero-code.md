```go
func (h UserHandler) Create(c core.IHTTPContext) error {
    input := &UserCreate{}
    if err := c.BindWithValidate(input); err != nil {
        return err // 400 พร้อมชื่อ field ที่ผิด
    }

    user := User{Email: *input.Email, Name: *input.Name}
    users := repository.New[User](c)
    if err := users.Create(&user); err != nil {
        return err
    }

    return c.JSON(http.StatusCreated, user)
}
```
