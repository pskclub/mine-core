package core

import (
	"reflect"
)

// Provide attaches value to app under its type, for code that has the App but
// must not import whoever made the value: a middleware package and the module
// that owns the table it reads, say.
//
//	type PermissionLookup func(ctx context.Context, userID, permission string) (bool, error)
//
//	core.Provide[PermissionLookup](app, accounts.HasPermission)   // composition root
//	lookup, ok := core.Resolve[PermissionLookup](e.App())         // middleware
//
// The type is the key, so declare one for each thing provided. Providing the
// same type again replaces the value, which is how a test swaps one.
//
// It replaces a package-level sync.Map keyed by *App: that map is global state,
// and it keeps every App a test ever built alive. It is for wiring at startup,
// not a second way to pass a service its dependencies: those still go through
// its constructor, where the compiler checks them.
func Provide[T any](app *App, value T) {
	app.provided.Store(reflect.TypeFor[T](), value)
}

// Resolve returns what was provided as T. ok is false when nothing was, and also
// for a nil function or pointer: one that cannot be used is as good as missing,
// and the caller finds out at startup instead of in a request.
//
// A guard with nothing to call should refuse; see App.NotConfigured.
func Resolve[T any](app *App) (value T, ok bool) {
	stored, _ := app.provided.Load(reflect.TypeFor[T]())
	value, ok = stored.(T)
	if !ok {
		return value, false
	}
	switch v := reflect.ValueOf(stored); v.Kind() {
	case reflect.Func, reflect.Pointer:
		return value, !v.IsNil()
	}
	return value, true
}
