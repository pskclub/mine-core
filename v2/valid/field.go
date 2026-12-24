package valid

import (
	"fmt"
	"reflect"
)

// AnyField chains the rules that hold for a value of any type: whether it was
// sent at all. It is for what the typed builders cannot take — a nested object
// (*AddressRequest), a map — and for a field that must be sent but may be sent
// empty, which Str's Required, reading "" as missing, does not allow.
type AnyField struct {
	v        *Validator
	name     string
	value    reflect.Value
	failed   bool
	idx      int
	msgArmed bool
}

// Field starts a rule chain for a value of any type that can be nil: a pointer,
// a map, a slice, an interface or a func.
//
//	v.Field("address", r.Address).Required()        // a nested object
//	v.Field("check_in_at", r.CheckInAt).Required()  // must be sent; "" is accepted
//
// Required on it asks only whether the value is nil. For a string that must
// hold something use Str(...).Required(); for a list that must hold an element,
// Arr(...).Required().
//
// A value that can never be nil — a string, a number, a struct — panics: a
// Required on it would never fail, and the request it was meant to refuse would
// pass every test. Pass a pointer to the field instead.
func (v *Validator) Field(name string, value any) *AnyField {
	rv := reflect.ValueOf(value)
	if value != nil && !nilable(rv.Kind()) {
		panic(fmt.Sprintf("valid: Field(%q) takes a pointer, map, slice, interface or func, not a %s — a %s is never nil, so Required could never fail", name, rv.Type(), rv.Type()))
	}
	return &AnyField{v: v, name: name, value: rv}
}

func nilable(kind reflect.Kind) bool {
	switch kind {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface, reflect.Func, reflect.Chan:
		return true
	}
	return false
}

// absent reports whether the value is nil, typed or not: a nil *T passed as any
// is not == nil, which is the trap this builder exists to avoid.
func (f *AnyField) absent() bool {
	return !f.value.IsValid() || f.value.IsNil()
}

func (f *AnyField) fail(code string, data any) *AnyField {
	if f.failed {
		return f
	}
	f.failed = true
	f.idx = f.v.add(f.name, code, data)
	f.msgArmed = true
	return f
}

// Required fails when the value is nil. An empty map, slice or string behind a
// pointer is present, and passes.
func (f *AnyField) Required() *AnyField {
	f.msgArmed = false
	if f.absent() {
		return f.fail("REQUIRED", nil)
	}
	return f
}

// Custom records code when ok is false, unless the field already failed or is
// absent.
func (f *AnyField) Custom(code string, ok bool) *AnyField {
	f.msgArmed = false
	if f.failed || f.absent() {
		return f
	}
	if !ok {
		return f.fail(code, nil)
	}
	return f
}

// Message overrides the message of the rule immediately before it, when that
// rule is the one that failed.
func (f *AnyField) Message(msg string) *AnyField {
	if f.msgArmed {
		f.v.overrideMessage(f.idx, msg)
		f.msgArmed = false
	}
	return f
}
