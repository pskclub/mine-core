package valid_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pskclub/mine-core/v2/valid"
)

type address struct {
	City *string `json:"city"`
}

func TestValid_fieldRequired(t *testing.T) {
	ctx := newCtx(t)

	for name, tc := range map[string]struct {
		value   any
		present bool
	}{
		"a nil pointer to a struct":  {(*address)(nil), false},
		"a pointer to a struct":      {&address{}, true},
		"a nil *string":              {(*string)(nil), false},
		"an empty string is sent":    {ptr(""), true},
		"a nil map":                  {map[string]any(nil), false},
		"an empty map is sent":       {map[string]any{}, true},
		"a nil slice":                {[]string(nil), false},
		"an empty slice is sent":     {[]string{}, true},
		"untyped nil":                {nil, false},
		"a nil pointer to a pointer": {(**string)(nil), false},
		"a pointer to a nil pointer": {new(*string), true},
	} {
		t.Run(name, func(t *testing.T) {
			v := valid.New(ctx)
			v.Field("payload", tc.value).Required()

			if tc.present {
				assert.Nil(t, v.Error())
				return
			}
			assert.Equal(t, map[string]string{"payload": "REQUIRED"}, fieldCodes(t, v.Error()))
			assert.Equal(t, "The payload field is required", fieldMessages(t, v.Error())["payload"])
		})
	}
}

func TestValid_fieldMessageAndCustom(t *testing.T) {
	ctx := newCtx(t)

	v := valid.New(ctx)
	v.Field("check_in_at", (*string)(nil)).Required().Message("check_in_at must be sent")
	v.Field("address", &address{}).Required().Custom("NO_CITY", false).Message("address needs a city")
	v.Field("filters", map[string]any(nil)).Custom("NEVER", false)

	assert.Equal(t, map[string]string{"check_in_at": "REQUIRED", "address": "NO_CITY"}, fieldCodes(t, v.Error()),
		"an absent field skips Custom: absence is Required's to report")
	assert.Equal(t, "check_in_at must be sent", fieldMessages(t, v.Error())["check_in_at"])
	assert.Equal(t, "address needs a city", fieldMessages(t, v.Error())["address"])
}

func TestValid_fieldFirstViolationWins(t *testing.T) {
	ctx := newCtx(t)

	v := valid.New(ctx)
	v.Field("payload", (*address)(nil)).Required()
	v.Str("payload", nil).Required().Message("never shown")

	assert.Equal(t, "The payload field is required", fieldMessages(t, v.Error())["payload"])
}

// A Required that can never fail would let through exactly the request it was
// written to refuse, and no test of the happy path would notice.
func TestValid_fieldRefusesAValueThatIsNeverNil(t *testing.T) {
	ctx := newCtx(t)

	for name, value := range map[string]any{
		"a string": "x",
		"an int":   1,
		"a struct": address{},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Panics(t, func() { valid.New(ctx).Field("x", value) })
		})
	}
}
