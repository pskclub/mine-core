package handler

import "example.com/fixture/requests"

// The request lives in the module, alongside the handler that binds it — the
// layout the project uses. It covers the generator resolving a request type from
// the same package as the controller rather than from a shared one.
type CreateRequest struct {
	Title  *string      `json:"title"`
	Body   *string      `json:"body"`
	Pinned *bool        `json:"pinned"`
	Folder *FolderInput `json:"folder"`
}

// FolderInput covers a nested object made required with Field, which no typed
// builder can open.
type FolderInput struct {
	Name *string `json:"name"`
}

func (r *CreateRequest) Valid(v *requests.Validator) {
	v.Str("title", r.Title).Required().Length(1, 120)
	v.Str("body", r.Body).Required().Length(1, 10000)
	v.Field("folder", r.Folder).Required()
}

// DraftRequest has no Valid: it is bound with BindOnly, so the only thing the
// generator can read about its body is the struct itself.
type DraftRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}
