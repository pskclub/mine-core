package service

import "io"

type UploadPayload struct {
	Name        string
	ContentType string
	Size        int64
	Content     io.Reader
}

type Link struct {
	URL              string `json:"url"`
	ExpiresInSeconds int    `json:"expires_in_seconds"`
}
