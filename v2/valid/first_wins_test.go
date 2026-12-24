package valid_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/valid"
)

// Rules on one builder stop at the first failure; the same must hold across
// builders and Must, or the order a field's rules are written in stops
// deciding what the client is told.
func TestValid_firstViolationOfAFieldWins(t *testing.T) {
	ctx := newCtx(t)

	t.Run("two builders for one field", func(t *testing.T) {
		v := valid.New(ctx)
		v.Str("email", ptr("")).Required()
		v.Str("email", ptr("")).Custom("LATER", false)
		v.Str("email", ptr("x")).Email()

		assert.Equal(t, map[string]string{"email": "REQUIRED"}, fieldCodes(t, v.Error()))
	})

	t.Run("a Must after a failed builder", func(t *testing.T) {
		v := valid.New(ctx)
		v.Str("email", nil).Required()
		v.Must("email", "TAKEN", false).Message("never shown")

		assert.Equal(t, map[string]string{"email": "REQUIRED"}, fieldCodes(t, v.Error()))
		assert.Equal(t, "The email field is required", fieldMessages(t, v.Error())["email"],
			"the Message belonged to a Must that recorded nothing")
	})

	t.Run("a builder after a failed Must", func(t *testing.T) {
		v := valid.New(ctx)
		v.Must("payload", "REQUIRED", false)
		v.Str("payload", nil).Required().Message("never shown")

		assert.Equal(t, "The payload field is required", fieldMessages(t, v.Error())["payload"])
	})

	t.Run("fields of nested items are told apart by their prefix", func(t *testing.T) {
		v := valid.New(ctx)
		v.Each("items", 2, func(iv *valid.Validator, i int) {
			iv.Str("name", nil).Required()
		})

		assert.Equal(t, map[string]string{"items.0.name": "REQUIRED", "items.1.name": "REQUIRED"}, fieldCodes(t, v.Error()))
	})
}

// A Must's message comes from the catalog unless the call site words it.
func TestValid_mustMessage(t *testing.T) {
	ctx := newCtx(t)

	t.Run("rewords the violation the Must recorded", func(t *testing.T) {
		v := valid.New(ctx)
		v.Must("redirect_url", "REQUIRED", false).Message("redirect_url is required when fail_redirect_url is set")

		assert.Equal(t, "REQUIRED", fieldCodes(t, v.Error())["redirect_url"], "the code stays the machine's")
		assert.Equal(t, "redirect_url is required when fail_redirect_url is set", fieldMessages(t, v.Error())["redirect_url"])
	})

	t.Run("is a no-op after a Must that held", func(t *testing.T) {
		v := valid.New(ctx)
		v.Must("a", "X", false)
		v.Must("b", "Y", true).Message("would land on a")

		assert.Equal(t, "The a field is invalid", fieldMessages(t, v.Error())["a"])
		assert.NotContains(t, fieldMessages(t, v.Error()), "b")
	})

	t.Run("binds only to the Must straight before it", func(t *testing.T) {
		v := valid.New(ctx)
		v.Must("a", "X", false).Message("for a")
		v.Message("for nobody")

		assert.Equal(t, "for a", fieldMessages(t, v.Error())["a"])
	})
}

func TestValid_arrayIn(t *testing.T) {
	ctx := newCtx(t)
	allowed := []string{"pid", "name", "address"}

	for name, tc := range map[string]struct {
		value any
		want  string
	}{
		"every element allowed":        {[]string{"pid", "name"}, ""},
		"an element outside the list":  {[]string{"pid", "openid"}, "INVALID_VALUE_NOT_IN_LIST"},
		"an empty list is Required's":  {[]string{}, ""},
		"absent":                       {nil, ""},
		"pointers to strings":          {[]*string{ptr("pid")}, ""},
		"a nil element":                {[]*string{nil}, "INVALID_VALUE_NOT_IN_LIST"},
		"elements that are not string": {[]int{1}, "INVALID_VALUE_NOT_IN_LIST"},
		"not a list at all":            {"pid", "INVALID_VALUE_NOT_IN_LIST"},
	} {
		t.Run(name, func(t *testing.T) {
			v := valid.New(ctx)
			v.Arr("scope", tc.value).In(allowed...)

			if tc.want == "" {
				assert.Nil(t, v.Error())
				return
			}
			assert.Equal(t, tc.want, fieldCodes(t, v.Error())["scope"])
			assert.Equal(t, "The scope field must be one of pid, name, address", fieldMessages(t, v.Error())["scope"])
		})
	}

	t.Run("after Required, which reports an empty list first", func(t *testing.T) {
		v := valid.New(ctx)
		v.Arr("scope", []string{}).Required().In(allowed...)

		assert.Equal(t, "REQUIRED", fieldCodes(t, v.Error())["scope"])
	})
}

func TestValid_arrayCustom(t *testing.T) {
	ctx := newCtx(t)

	v := valid.New(ctx)
	v.Arr("ids", []string{"a", "a"}).Min(1).Custom("DUPLICATE", false).Message("ids must not repeat")
	v.Arr("tags", nil).Custom("NEVER", false)

	assert.Equal(t, map[string]string{"ids": "DUPLICATE"}, fieldCodes(t, v.Error()), "an absent list skips Custom")
	assert.Equal(t, "ids must not repeat", fieldMessages(t, v.Error())["ids"])
}

// A service's own error raised inside a check is the answer, not a 500: the
// check is how a request asks the service, and the service already decided.
func TestValid_checkThatFailsWithAnIError(t *testing.T) {
	ctx := newCtx(t)
	notFound := core.New(http.StatusNotFound, "COMPANY_NOT_FOUND", "company not found")

	v := valid.New(ctx)
	v.Str("name", ptr("")).Required()
	v.Str("company_id", ptr("c1")).Check("NOT_YOURS", func(core.IContext, string) (bool, error) {
		return false, notFound
	})

	err := v.Error()
	require.NotNil(t, err)
	assert.Equal(t, http.StatusNotFound, err.GetStatus())
	assert.Equal(t, "COMPANY_NOT_FOUND", err.GetCode())

	t.Run("CheckDB too", func(t *testing.T) {
		v := valid.New(ctx)
		v.CheckDB("company_id", "X", func(core.IContext) (bool, error) { return false, notFound })

		assert.Equal(t, "COMPANY_NOT_FOUND", v.Error().GetCode())
	})

	t.Run("an error that is not an IError is still a 500", func(t *testing.T) {
		v := valid.New(ctx)
		v.Str("x", ptr("x")).Check("X", func(core.IContext, string) (bool, error) { return true, assertAnError() })

		assert.Equal(t, http.StatusInternalServerError, v.Error().GetStatus())
		assert.Equal(t, "VALIDATION_ERROR", v.Error().GetCode())
	})
}
